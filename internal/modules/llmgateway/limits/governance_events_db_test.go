package limits_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

func organizationLog(t *testing.T, d *dbtest.Database, org organization.ID, typ string) int {
	t.Helper()
	var n int
	d.SuperQueryRow(t, `SELECT count(*) FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND type = $2`, &n, org.String(), typ)
	return n
}

// T-1556 is the events of the levels: a limit of the organization level writes a limit_event of the tenant and the entry of the
// organization's log; a limit of the platform level on the organization, seen by two gateway instances, is one event of the
// organization and none of any tenant's log.
func TestEventsOfTheOrganizationLevels(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	org := dbtest.NewOrganization(t, d)
	a := d.SeedOrganizationTenant(t, org, "events-level-a")
	nov := utc(2026, 11, 1, 0, 0, 0)
	start := func(t *testing.T) *limits.EventWriter {
		t.Helper()
		w, err := limits.NewEventWriter(limits.EventWriterOptions{DB: d.Open(t, store.RoleGateway), Now: time.Now})
		if err != nil {
			t.Fatal(err)
		}
		rctx, stop := context.WithCancel(ctx)
		go w.Run(rctx)
		t.Cleanup(stop)
		return w
	}
	one, two := start(t), start(t)

	t.Run("the organization level", func(t *testing.T) {
		e := eventFor(a, ruleUUID(11), 0, nov)
		e.Level = "organization"
		if !one.Offer(e) {
			t.Fatal("refused")
		}
		testutil.Eventually(t, 10*time.Second, "the tenant's event", func() bool { return countEvents(t, d, a) >= 1 })
		testutil.Eventually(t, 10*time.Second, "the organization's entry", func() bool {
			return organizationLog(t, d, org, "io.pandokos.organization.limit_exhausted.v1") >= 1
		})
	})

	t.Run("the platform level, from two gateways, once", func(t *testing.T) {
		before := countEvents(t, d, a)
		ceiling := d.SeedOrganizationCeiling(t, &org, "cost_per_month", 250_500_000, dbtest.LimitOptions{Currency: "EUR"})
		e := eventFor(tenant.ID(org), ceiling, 80, nov)
		e.Level, e.Subject, e.SubjectID = limits.LevelPlatform, limits.SubjectTenant, ""
		e.Provider, e.Model = "", ""
		if !one.Offer(e) || !two.Offer(e) {
			t.Fatal("refused")
		}
		testutil.Eventually(t, 10*time.Second, "the organization's entry", func() bool {
			return organizationLog(t, d, org, "io.pandokos.organization.limit_threshold_reached.v1") >= 1
		})
		time.Sleep(300 * time.Millisecond)
		if n := organizationLog(t, d, org, "io.pandokos.organization.limit_threshold_reached.v1"); n != 1 {
			t.Errorf("%d entries from two gateways, want 1", n)
		}
		if got := countEvents(t, d, a); got != before {
			t.Errorf("a tenant's limit_event log grew from %d to %d for the platform's ceiling on the organization", before, got)
		}
	})
}
