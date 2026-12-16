//go:build governance

// The tests of admission at three levels (T-1551, T-1552, T-1558, sprint 13.3). They use the signatures of part C2 and do
// not compile before it; part C2 removes the build tag.
package resolver_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
)

// ownerStore is a limits.Store that admits, refuses or fails by the owner of the counters of a request, and records the order
// of what reached it.
type ownerStore struct {
	mu       sync.Mutex
	calls    []string // "reserve <owner>", "settle <owner>", "release <owner>"
	refuse   map[tenant.ID]*limits.Refusal
	fail     map[tenant.ID]error
	reserved int
}

func ownerOf(ls []limits.Limit) tenant.ID {
	if len(ls) == 0 {
		return tenant.ID{}
	}
	return ls[0].Tenant
}

func (s *ownerStore) note(verb string, owner tenant.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, verb+" "+owner.String())
}

func (s *ownerStore) Reserve(_ context.Context, r limits.Request) (limits.Reservation, *limits.Refusal, error) {
	owner := ownerOf(r.Limits)
	s.note("reserve", owner)
	if err := s.fail[owner]; err != nil {
		return limits.Reservation{}, nil, err
	}
	if ref := s.refuse[owner]; ref != nil {
		return limits.Reservation{}, ref, nil
	}
	s.mu.Lock()
	s.reserved++
	s.mu.Unlock()
	return limits.Reservation{ID: "res-" + owner.String(), Limits: r.Limits, Amounts: r.Estimate}, nil, nil
}

func (s *ownerStore) Settle(_ context.Context, r limits.Reservation, _ limits.Amounts) error {
	s.note("settle", ownerOf(r.Limits))
	return nil
}

func (s *ownerStore) Release(_ context.Context, r limits.Reservation) error {
	s.note("release", ownerOf(r.Limits))
	return nil
}

func (s *ownerStore) log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func hierarchyAdapter(t *testing.T, c limits.Ceilings, orgDefault, rules []limits.Rule, st limits.Store) *resolver.Limits {
	t.Helper()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cache, err := limits.NewRuleCacheFunc(func(_ context.Context, tn tenant.ID) (limits.RuleSet, error) {
		return *limits.NewHierarchyRuleSet(tn, c, orgDefault, nil, rules), nil
	}, limits.RuleCacheOptions{Logger: quiet, TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	l, err := resolver.NewLimits(resolver.LimitsOptions{Rules: cache, Store: st, TTL: 7 * time.Minute, Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func perMinute(id string, v int64) limits.Rule {
	return limits.Rule{ID: id, SubjectKind: limits.SubjectTenant, Metric: limits.RequestsPerMinute, Value: v, Enforce: true}
}

// T-1551 is the order and the compensation: the organization first and then the tenant; a refusal or an error of the tenant
// releases what the organization reserved; a refusal of the organization reserves nothing for the tenant and names the
// level platform without a limit or a remaining; settle and release reach both, the parent last.
func TestHierarchyOrderAndCompensation(t *testing.T) {
	t.Parallel()
	tn := limitTenantID(1)
	org := tenant.ID(organization.ID{0xA0, 1})
	ceilings := limits.Ceilings{Organization: organization.ID(org), Default: []limits.Rule{perMinute("pc", 100)}}
	est := gateway.LimitEstimate{RequestID: "req-1", InputTokens: 10, OutputTokens: 10}
	reserve := func(st *ownerStore) (gateway.Reservation, *gateway.LimitRefusal, error) {
		l := hierarchyAdapter(t, ceilings, nil, []limits.Rule{perMinute("tr", 50)}, st)
		res, ref, _, err := l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), est)
		return res, ref, err
	}

	t.Run("organization then tenant, settle and release walk both with the parent last", func(t *testing.T) {
		st := &ownerStore{}
		res, ref, err := reserve(st)
		if err != nil || ref != nil {
			t.Fatalf("reserve: %v %v", ref, err)
		}
		want := []string{"reserve " + org.String(), "reserve " + tn.String()}
		if got := st.log(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("calls %v, want %v", got, want)
		}
		res.Settle(gateway.LimitUsage{Tokens: 10})
		got := st.log()[2:]
		if len(got) != 2 || got[0] != "settle "+tn.String() || got[1] != "settle "+org.String() {
			t.Errorf("settle calls %v, want the tenant then the organization", got)
		}
	})
	t.Run("a tenant refusal releases the organization's reservation", func(t *testing.T) {
		st := &ownerStore{refuse: map[tenant.ID]*limits.Refusal{tn: {Limit: limits.Limit{Metric: limits.RequestsPerMinute, Level: limits.LevelTenant, Tenant: tn}}}}
		if _, ref, err := reserve(st); err != nil || ref == nil || ref.Level != limits.LevelTenant {
			t.Fatalf("reserve: %+v %v, want the tenant's refusal", ref, err)
		}
		if got := st.log(); got[len(got)-1] != "release "+org.String() {
			t.Errorf("calls %v, want the organization's reservation released", got)
		}
	})
	t.Run("a store error of the tenant releases it too", func(t *testing.T) {
		st := &ownerStore{fail: map[tenant.ID]error{tn: errors.New("store down")}}
		if _, _, err := reserve(st); err == nil {
			t.Fatal("no error")
		}
		if got := st.log(); got[len(got)-1] != "release "+org.String() {
			t.Errorf("calls %v, want the organization's reservation released", got)
		}
	})
	t.Run("an organization refusal reserves nothing for the tenant and has level platform", func(t *testing.T) {
		st := &ownerStore{refuse: map[tenant.ID]*limits.Refusal{org: {Limit: limits.Limit{Metric: limits.RequestsPerMinute, Level: limits.LevelPlatform, Tenant: org, Max: 100}, Remaining: 3}}}
		_, ref, err := reserve(st)
		if err != nil || ref == nil {
			t.Fatalf("reserve: %v %v", ref, err)
		}
		if ref.Level != "platform" || ref.Limit != 0 || ref.Remaining != 0 || ref.Metric != string(limits.RequestsPerMinute) {
			t.Errorf("refusal %+v, want level platform, no limit, no remaining, the metric kept", ref)
		}
		if got := st.log(); len(got) != 1 {
			t.Errorf("calls %v, want the organization's only", got)
		}
	})
}

// T-1552 is the race: two tenants of one organization under concurrency admit, together, no more than the platform's ceiling,
// though the tenants' ceilings sum above it. Run it with -race.
func TestHierarchyUnderConcurrency(t *testing.T) {
	t.Parallel()
	const ceiling, perTenant, callers = 10, 8, 30
	org := organization.ID{0xA0, 2}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := limits.NewMemory(limits.MemoryOptions{Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	c := limits.Ceilings{Organization: org, Default: []limits.Rule{perMinute("pc", ceiling)}}
	var admitted atomic.Int64
	var wg sync.WaitGroup
	for _, tn := range []tenant.ID{limitTenantID(1), limitTenantID(2)} {
		l := hierarchyAdapter(t, c, nil, []limits.Rule{perMinute("tr", perTenant)}, store)
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, ref, _, err := l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), gateway.LimitEstimate{RequestID: "r", InputTokens: 1, OutputTokens: 1})
				if err == nil && ref == nil {
					admitted.Add(1)
				}
			}()
		}
	}
	wg.Wait()
	if got := admitted.Load(); got > ceiling || got < ceiling-1 {
		t.Errorf("%d admitted, want the platform's ceiling %d, though the tenants' ceilings sum to %d", got, ceiling, 2*perTenant)
	}
}

// T-1558 is the tenant whose organization has no ceiling: it makes exactly the store calls of v0.4, one reserve and one
// settle on its own counters.
func TestHierarchyWithoutCeilingIsV04(t *testing.T) {
	t.Parallel()
	tn := limitTenantID(3)
	st := &ownerStore{}
	l := hierarchyAdapter(t, limits.Ceilings{}, nil, []limits.Rule{perMinute("tr", 50)}, st)
	res, ref, _, err := l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), gateway.LimitEstimate{RequestID: "r", InputTokens: 1, OutputTokens: 1})
	if err != nil || ref != nil {
		t.Fatalf("reserve: %v %v", ref, err)
	}
	res.Settle(gateway.LimitUsage{Tokens: 2})
	want := []string{"reserve " + tn.String(), "settle " + tn.String()}
	if got := st.log(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("calls %v, want %v", got, want)
	}
}
