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
	"github.com/pandokos/pandokos/test/limitstest"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// usedLedger is a ledger that holds a number of requests, by the owner of the counters.
type usedLedger map[tenant.ID]int64

func (l usedLedger) Usage(_ context.Context, owner tenant.ID, _, _, _ time.Time) ([]limits.UsageGroup, error) {
	if n := l[owner]; n > 0 {
		return []limits.UsageGroup{{Requests: n}}, nil
	}
	return nil, nil
}

// TestHierarchyOnTheSharedStore is the two owners on the counter store of the instances, with the ledger of each: the
// organization's counter is loaded from the ledger of its tenants before the first reservation, a refusal of a tenant gives
// back what the organization reserved, and a refusal of the organization is the platform's.
func TestHierarchyOnTheSharedStore(t *testing.T) {
	t.Parallel()
	org := organization.ID{0xA0, 3}
	t1, t2, t3 := limitTenantID(11), limitTenantID(12), limitTenantID(13)
	cal, err := limits.NewCalendar(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	perDay := func(id string, v int64) limits.Rule {
		return limits.Rule{ID: id, SubjectKind: limits.SubjectTenant, Metric: limits.RequestsPerDay, Value: v, Enforce: true}
	}
	rule := func(tn tenant.ID, v int64) limits.Rule { return perDay("r-"+tn.String(), v) }
	cache, err := limits.NewRuleCacheFunc(func(_ context.Context, tn tenant.ID) (limits.RuleSet, error) {
		own := map[tenant.ID]int64{t1: 1000, t2: 1, t3: 1000}[tn]
		set := limits.NewHierarchyRuleSet(tn, limits.Ceilings{Organization: org, Default: []limits.Rule{perDay("pc", 5)}}, nil, nil, []limits.Rule{rule(tn, own)})
		set.Calendar = limits.TenantCalendar{Current: cal}
		return *set, nil
	}, limits.RuleCacheOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	real := limitstest.NewWith(t, limitstest.Options{Shared: valkeytest.New(t), Cache: cache, Timeout: 2 * time.Second,
		Ledger: usedLedger{tenant.ID(org): 2}}) // two requests of its tenants are in the ledger already
	ask := func(tn tenant.ID) *gateway.LimitRefusal {
		t.Helper()
		res, ref, _, err := real.Reserve(context.Background(), limitPrincipal(tn, "sa", "k", ""), gateway.LimitEstimate{RequestID: "r", InputTokens: 1, OutputTokens: 1, Start: time.Now()})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if ref == nil {
			res.Settle(gateway.LimitUsage{Tokens: 2})
		}
		return ref
	}

	if ref := ask(t2); ref != nil { // the organization's counter starts at 2 and holds 3
		t.Fatalf("first request of the tenant with a ceiling of one: %+v", ref)
	}
	if ref := ask(t2); ref == nil || ref.Level != limits.LevelTenant {
		t.Fatalf("second request of that tenant: %+v, want the tenant's refusal", ref)
	}
	// The second request reserved at the organization before the tenant refused it: nothing is held for it.
	if ref := ask(t3); ref != nil { // 4
		t.Fatalf("request of the other tenant: %+v", ref)
	}
	if ref := ask(t1); ref != nil { // 5
		t.Fatalf("request of a third tenant: %+v", ref)
	}
	ref := ask(t3)
	if ref == nil || ref.Level != limits.LevelPlatform || ref.Limit != 0 || ref.Remaining != 0 || ref.Code != "quota_exceeded" {
		t.Fatalf("request over the organization's ceiling: %+v, want the platform's refusal without limit or remaining", ref)
	}
}
