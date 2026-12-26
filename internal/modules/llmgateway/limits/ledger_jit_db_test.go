package limits_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The counters of a tenant and of an organization are loaded from the ledger with just-in-time compilation off.
func TestLedgerReadsWithoutJIT(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	org := dbtest.NewOrganization(t, d)
	tid := d.SeedOrganizationTenant(t, org, "without-jit")
	now := time.Now().UTC()
	d.SeedUsage(t, tid, dbtest.UsageRow{StartedAt: now.Add(-time.Hour), InputTokens: 10})
	d.RefuseJIT(t)
	worker := d.Open(t, store.RoleWorker)
	for name, l := range map[string]struct {
		ledger limits.Ledger
		owner  tenant.ID
	}{
		"a tenant":        {limits.NewLedger(worker), tid},
		"an organization": {limits.NewOrganizationLedger(worker), tenant.ID(org)},
	} {
		rows, err := l.ledger.Usage(ctx, l.owner, now.Add(-2*time.Hour), now, now)
		if err != nil || len(rows) != 1 || rows[0].Tokens != 10 {
			t.Errorf("%s: %+v, %v", name, rows, err)
		}
	}
}
