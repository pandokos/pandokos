// The tests of the three levels of ceilings (T-1549, T-1550, T-1554, sprint 13.3). They use the signatures of part C2
// (NewHierarchyRuleSet, Ceilings, Parent, OwnerLedger, LevelOrganization).
package limits

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

func orgOwner(n byte) organization.ID { return organization.ID{0xA0, n} }

func tenantRule(id string, m Metric, v int64) Rule {
	r := Rule{ID: id, SubjectKind: SubjectTenant, Metric: m, Value: v, Enforce: true}
	if m.Cost() {
		r.Currency = "EUR"
	}
	return r
}

func hierarchySet(t tenant.ID, c Ceilings, orgDefault, orgTenant, rules []Rule) *RuleSet {
	set := NewHierarchyRuleSet(t, c, orgDefault, orgTenant, rules)
	set.Calendar = TenantCalendar{Current: utcCal}
	return set
}

var queryAt = Query{Start: at(2026, 11, 17, 12, 0, 0)}

// T-1549 is the counter that an organization's ceiling shares with the tenant's rule: the lower wins, a tie goes to the
// organization, a row of the tenant replaces the default, and the parent set is the organization's.
func TestOrganizationCeilingSharesTheCounter(t *testing.T) {
	t.Parallel()
	tn := tid(1)
	one := func(ls []Limit) Limit {
		t.Helper()
		if len(ls) != 1 {
			t.Fatalf("%d limits, want one: %+v", len(ls), ls)
		}
		return ls[0]
	}
	t.Run("the lower wins", func(t *testing.T) {
		l := one(hierarchySet(tn, Ceilings{}, []Rule{tenantRule("od", RequestsPerDay, 50)}, nil, []Rule{tenantRule("tr", RequestsPerDay, 80)}).For(queryAt))
		if l.Max != 50 || l.Level != LevelOrganization || l.RuleID != "od" || l.Tenant != tn {
			t.Errorf("limit %+v, want the organization's 50 on the tenant's counter", l)
		}
		l = one(hierarchySet(tn, Ceilings{}, []Rule{tenantRule("od", RequestsPerDay, 90)}, nil, []Rule{tenantRule("tr", RequestsPerDay, 80)}).For(queryAt))
		if l.Max != 80 || l.Level != LevelTenant {
			t.Errorf("limit %+v, want the tenant's 80", l)
		}
	})
	t.Run("a tie goes to the organization", func(t *testing.T) {
		l := one(hierarchySet(tn, Ceilings{}, []Rule{tenantRule("od", RequestsPerDay, 80)}, nil, []Rule{tenantRule("tr", RequestsPerDay, 80)}).For(queryAt))
		if l.Level != LevelOrganization || l.RuleID != "od" {
			t.Errorf("limit %+v, want the organization's", l)
		}
	})
	t.Run("a row of the tenant replaces the default", func(t *testing.T) {
		l := one(hierarchySet(tn, Ceilings{}, []Rule{tenantRule("od", RequestsPerDay, 500)}, []Rule{tenantRule("ot", RequestsPerDay, 20)}, nil).For(queryAt))
		if l.Max != 20 || l.RuleID != "ot" {
			t.Errorf("limit %+v, want the tenant's row of the organization", l)
		}
	})
	t.Run("the parent is the organization's set", func(t *testing.T) {
		org := orgOwner(7)
		zone, err := time.LoadLocation("Europe/Rome")
		if err != nil {
			t.Fatal(err)
		}
		c := Ceilings{Organization: org, Zone: zone, Default: []Rule{tenantRule("pd", RequestsPerDay, 1000)}, Own: []Rule{tenantRule("po", RequestsPerDay, 700)}}
		set := hierarchySet(tn, c, nil, nil, nil)
		parent := set.Parent()
		if parent == nil {
			t.Fatal("no parent set")
		}
		l := one(parent.For(queryAt))
		if l.Tenant != tenant.ID(org) || l.Level != LevelPlatform || l.Max != 700 || l.Subject != SubjectTenant {
			t.Errorf("parent limit %+v, want the platform's own 700 on the organization's counter", l)
		}
		if got := parent.Calendar.At(queryAt.Start); got == nil || got.Zone() != "Europe/Rome" {
			t.Errorf("the parent's calendar is not the organization's zone")
		}
		if hierarchySet(tn, Ceilings{}, nil, nil, nil).Parent() != nil {
			t.Error("a set without ceilings has a parent")
		}
		if hierarchySet(tn, Ceilings{Organization: org}, nil, nil, nil).Parent() != nil {
			t.Error("a set whose organization has no ceiling has a parent")
		}
	})
}

// T-1550 is the currency: an organization's ceiling in another currency than the tenant's is not applied; the platform's
// counts by its own currency, and a cost ceiling of the platform in a currency that no tenant uses still counts.
func TestOrganizationCeilingCurrency(t *testing.T) {
	t.Parallel()
	tn := tid(2)
	cost := func(id, cur string, v int64) Rule {
		r := tenantRule(id, CostPerDay, v)
		r.Currency = cur
		return r
	}
	set := hierarchySet(tn, Ceilings{}, []Rule{cost("oe", "EUR", 100)}, nil, []Rule{cost("tu", "USD", 300)})
	set.Currency = pricing.Active{Current: "USD"}
	ls := set.For(queryAt)
	for _, l := range ls {
		if l.Level == LevelOrganization {
			t.Errorf("the organization's EUR ceiling is applied to a tenant in USD: %+v", l)
		}
	}
	if len(ls) != 1 || ls[0].Currency != "USD" {
		t.Errorf("limits %+v, want the tenant's USD one only", ls)
	}

	org := orgOwner(8)
	parent := hierarchySet(tn, Ceilings{Organization: org, Default: []Rule{cost("pe", "EUR", 1000)}}, nil, nil, nil).Parent()
	parent.Currency = pricing.Active{}
	pl := parent.For(queryAt)
	if len(pl) != 1 || pl[0].Currency != "EUR" || pl[0].Tenant != tenant.ID(org) {
		t.Errorf("parent limits %+v, want one in EUR on the organization's counter", pl)
	}
}

// ownerLedger records what each ledger was asked.
type ownerLedger struct {
	owners []tenant.ID
	rows   []UsageGroup
}

func (l *ownerLedger) Usage(_ context.Context, owner tenant.ID, _, _, _ time.Time) ([]UsageGroup, error) {
	l.owners = append(l.owners, owner)
	return l.rows, nil
}

// T-1554 is the ledger of the counters of either owner: Known is asked once per identifier, the tenant ledger answers a tenant
// and the organization ledger an organization.
func TestOwnerLedger(t *testing.T) {
	t.Parallel()
	tenantSide, orgSide := &ownerLedger{}, &ownerLedger{}
	org, tn := tenant.ID(orgOwner(9)), tid(3)
	asked := map[tenant.ID]int{}
	l := &OwnerLedger{Tenant: tenantSide, Organization: orgSide, Known: func(_ context.Context, id tenant.ID) (bool, error) {
		asked[id]++
		return id == org, nil
	}}
	now := at(2026, 11, 17, 12, 0, 0)
	for i := 0; i < 3; i++ {
		for _, owner := range []tenant.ID{org, tn} {
			if _, err := l.Usage(context.Background(), owner, now.Add(-time.Hour), now, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	if asked[org] != 1 || asked[tn] != 1 {
		t.Errorf("Known was asked %v, want once per identifier", asked)
	}
	if len(orgSide.owners) != 3 || len(tenantSide.owners) != 3 {
		t.Errorf("the organization ledger was asked %d times and the tenant's %d, want 3 and 3", len(orgSide.owners), len(tenantSide.owners))
	}
	for _, o := range orgSide.owners {
		if o != org {
			t.Errorf("the organization ledger was asked for %v", o)
		}
	}
}

// T-1554 also is the counters of an organization in the store: a cold or flushed store loads them through the ledger, and the
// fold, the rebase and the generation of the reconciler work for an owner that is an organization.
func TestOrganizationOwnerCounters(t *testing.T) {
	t.Parallel()
	org := tenant.ID(orgOwner(10))
	clk := newClock()
	m, _ := newMemory(t, clk)
	l := perLimit(org, SubjectTenant, "", RequestsPerDay, 5, utcCal.Of(PerDay, clk.now()))
	l.Level = LevelPlatform
	m.Install(org, time.Time{}, []PeriodLoad{{Period: l.Period, Limits: []Limit{l}}}) // what a reconciler does on a cold store
	for i := 0; i < 5; i++ {
		mustReserve(t, m, request("r"+string(rune('a'+i)), time.Minute, 0, l))
	}
	if _, ref, err := m.Reserve(context.Background(), request("over", time.Minute, 0, l)); err != nil || ref == nil {
		t.Fatalf("the sixth request on the organization's counter: %v %v, want a refusal", ref, err)
	}
	if got := headroom(t, m, l); got != 0 {
		t.Errorf("headroom %d after five of five", got)
	}
}
