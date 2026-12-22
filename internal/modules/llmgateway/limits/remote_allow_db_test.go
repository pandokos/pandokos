package limits_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
)

// TestAllowEnforcesRateAndConcurrencyWhenTheLoadFails: with on_store_failure allow, a request whose period
// counters cannot be loaded through a worker is admitted unverified without the period limits that could not be
// loaded, but its rate and concurrency limits are enforced, and the wait is bounded by one load (sprint 8.2,
// section 5.6 point 4). The real Shared and Remote, through the resolver adapter.
func TestAllowEnforcesRateAndConcurrencyWhenTheLoadFails(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"no worker", "load timeout"} {
		for _, metric := range []limits.Metric{limits.RequestsPerMinute, limits.ConcurrentRequests} {
			t.Run(fail+"/"+string(metric), func(t *testing.T) {
				t.Parallel()
				r := newSplitRig(t)
				if fail == "load timeout" {
					r.addWorker("worker-1", false, nil) // a member that serves nothing
				}
				r.beat()
				tn := r.d.SeedTenant(t, "allow-"+strings.NewReplacer(" ", "-", "_", "-").Replace(fail+"-"+string(metric)))
				ens := &countEnsurer{inner: r.remote}
				ad := allowAdapter(t, tn, r.gw, ens, r.clk.now, []limits.Rule{
					{ID: "rate", SubjectKind: limits.SubjectTenant, Metric: metric, Value: 1, Enforce: true},
					{ID: "day", SubjectKind: limits.SubjectTenant, Metric: limits.RequestsPerDay, Value: 1000, Enforce: true},
				})
				stop := make(chan struct{})
				defer close(stop)
				if fail == "load timeout" {
					go func() { // the store's clock runs faster than the test waits
						for {
							select {
							case <-stop:
								return
							case <-time.After(10 * time.Millisecond):
								r.clk.advance(500 * time.Millisecond)
							}
						}
					}()
				}
				p := authz.Principal{Kind: authz.KindServiceAccount, ID: "sa-1", KeyID: "key-1", TenantID: tn, TenantState: tenant.StateActive, Roles: []string{perm.RoleInference}}
				est := func(id string) gateway.LimitEstimate {
					return gateway.LimitEstimate{RequestID: id, InputTokens: 10, OutputTokens: 10, Start: r.clk.now()}
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()

				began := time.Now()
				res, ref, state, err := ad.Reserve(ctx, p, est("req-1"))
				if err != nil || ref != nil {
					t.Fatalf("first request: refusal %v, error %v; want it admitted", ref, err)
				}
				if state != gateway.LimitStateUnverified {
					t.Errorf("first request state %v, want unverified: the period limits were not verified", state)
				}
				if took := time.Since(began); took > 7*time.Second {
					t.Errorf("the first request waited %v, want one load of at most 5 s", took)
				}
				if n := ens.n.Load(); n != 1 {
					t.Errorf("%d loads for one request, want 1", n)
				}
				_, ref, _, err = ad.Reserve(ctx, p, est("req-2"))
				if err != nil {
					t.Fatalf("second request: %v", err)
				}
				if ref == nil {
					t.Fatalf("second request admitted: the %s limit of 1 was not enforced while the period counters could not be loaded", metric)
				}
				if ref.Metric != string(metric) {
					t.Errorf("second request refused by %q, want %q", ref.Metric, metric)
				}
				if res != nil {
					res.Release()
				}
			})
		}
	}
}

type countEnsurer struct {
	inner limits.Ensurer
	n     atomic.Int64
}

func (c *countEnsurer) Ensure(ctx context.Context, t tenant.ID, ls []limits.Limit) error {
	c.n.Add(1)
	return c.inner.Ensure(ctx, t, ls)
}

func allowAdapter(t *testing.T, tn tenant.ID, st limits.Store, ens resolver.Ensurer, now func() time.Time, rules []limits.Rule) *resolver.Limits {
	t.Helper()
	cal, err := limits.NewCalendar(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cache, err := limits.NewRuleCacheFunc(func(_ context.Context, id tenant.ID) (limits.RuleSet, error) {
		rs := limits.NewScopedRuleSet(id, nil, nil, rules)
		rs.Calendar = limits.TenantCalendar{Current: cal}
		return rs, nil
	}, limits.RuleCacheOptions{Logger: quiet, TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	l, err := resolver.NewLimits(resolver.LimitsOptions{Rules: cache, Store: st, TTL: 7 * time.Minute, Logger: quiet,
		Reconciler: ens, OnStoreFailure: "allow"})
	if err != nil {
		t.Fatal(err)
	}
	_ = tn
	_ = now
	return l
}
