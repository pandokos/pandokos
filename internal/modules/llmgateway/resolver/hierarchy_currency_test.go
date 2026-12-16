// Tests of the organization's cost ceilings against the tenant's active currency, of the unpriced count and of the release of
// the organization's reservation on a panic (review of part C2, sprint 13.3).
package resolver_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
)

// currencyAdapter builds the resolver of a tenant whose active currency is active (empty: no currency), under an
// organization with the given ceilings, with period calendars on both sets.
func currencyAdapter(t *testing.T, active string, c limits.Ceilings, rules []limits.Rule, unknownPrice string, st limits.Store) *resolver.Limits {
	t.Helper()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cal, err := limits.NewCalendar(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := limits.NewRuleCacheFunc(func(_ context.Context, tn tenant.ID) (limits.RuleSet, error) {
		set := limits.NewHierarchyRuleSet(tn, c, nil, nil, rules)
		set.Calendar = limits.TenantCalendar{Current: cal}
		if active != "" {
			set.Currency = pricing.Active{Current: active}
		}
		return *set, nil
	}, limits.RuleCacheOptions{Logger: quiet, TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	l, err := resolver.NewLimits(resolver.LimitsOptions{Rules: cache, Store: st, TTL: 7 * time.Minute, Logger: quiet, OnUnknownPrice: unknownPrice})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func costEstimate(t *testing.T, currency string) gateway.LimitEstimate {
	return gateway.LimitEstimate{RequestID: "r", InputTokens: 1, OutputTokens: 1, Start: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC),
		Cost: pricing.Cost{Known: true, Amount: dec(t, "0.5"), Currency: currency, VersionID: "v1"}}
}

// A cost ceiling of the organization counts only the tenants whose active currency is that one (D-8): a tenant in another
// currency is not counted and not refused.
func TestHierarchyCostCeilingByCurrency(t *testing.T) {
	t.Parallel()
	tn := limitTenantID(21)
	org := tenant.ID(organization.ID{0xA0, 21})
	ceilings := limits.Ceilings{Organization: organization.ID(org), Default: []limits.Rule{periodRule("pc", limits.CostPerMonth, 1_000_000_000, "", "", "EUR")}}
	ask := func(active, price string) (*ownerStore, gateway.Reservation, *gateway.LimitRefusal) {
		st := &ownerStore{}
		l := currencyAdapter(t, active, ceilings, []limits.Rule{perMinute("tr", 50)}, "refuse", st)
		res, ref, _, err := l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), costEstimate(t, price))
		if err != nil {
			t.Fatal(err)
		}
		return st, res, ref
	}

	t.Run("a tenant in another currency is not counted nor refused", func(t *testing.T) {
		st, res, ref := ask("USD", "USD")
		if ref != nil {
			t.Fatalf("refused: %+v", ref)
		}
		if got := st.log(); len(got) != 1 || got[0] != "reserve "+tn.String() {
			t.Errorf("calls %v, want the tenant's reservation only", got)
		}
		if m, ok := res.(interface{ Unpriced() bool }); ok && m.Unpriced() {
			t.Error("marked unpriced")
		}
	})
	t.Run("a tenant in the ceiling's currency is counted", func(t *testing.T) {
		st, _, ref := ask("EUR", "EUR")
		if ref != nil {
			t.Fatalf("refused: %+v", ref)
		}
		if got := st.log(); len(got) != 2 || got[0] != "reserve "+org.String() {
			t.Errorf("calls %v, want the organization first", got)
		}
	})
	t.Run("a tenant without an active currency keeps the ceiling", func(t *testing.T) {
		if _, _, ref := ask("", "USD"); ref == nil || ref.Code != "no_price" {
			t.Errorf("refusal %+v, want no_price", ref)
		}
	})
}

// A request unpriced at both owners is one admission without a price.
func TestHierarchyUnpricedCountedOnce(t *testing.T) {
	t.Parallel()
	tn := limitTenantID(22)
	ceilings := limits.Ceilings{Organization: organization.ID{0xA0, 22}, Default: []limits.Rule{periodRule("pc", limits.CostPerMonth, 1_000_000_000, "", "", "EUR")}}
	l := currencyAdapter(t, "", ceilings, []limits.Rule{periodRule("tb", limits.CostPerMonth, 1_000_000_000, "", "", "EUR")}, "allow", &ownerStore{})
	if _, ref, _, err := l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), costEstimate(t, "USD")); err != nil || ref != nil {
		t.Fatalf("reserve: %v %v", ref, err)
	}
	if got := l.Stats().AdmittedUnpriced; got != 1 {
		t.Errorf("admitted unpriced %d, want 1", got)
	}
}

// A panic in the tenant's admission gives back the organization's reservation.
func TestHierarchyPanicReleasesParent(t *testing.T) {
	t.Parallel()
	tn := limitTenantID(23)
	org := tenant.ID(organization.ID{0xA0, 23})
	st := &ownerStore{panicOn: tn}
	l := hierarchyAdapter(t, limits.Ceilings{Organization: organization.ID(org), Default: []limits.Rule{perMinute("pc", 100)}}, nil, []limits.Rule{perMinute("tr", 50)}, st)
	func() {
		defer func() { _ = recover() }()
		_, _, _, _ = l.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), gateway.LimitEstimate{RequestID: "r", InputTokens: 1, OutputTokens: 1})
	}()
	if got := st.log(); got[len(got)-1] != "release "+org.String() {
		t.Errorf("calls %v, want the organization's reservation released", got)
	}
}
