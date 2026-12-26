package reports_test

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The rollup sums the ledger with just-in-time compilation off.
func TestRollupWithoutJIT(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	tid := d.SeedTenant(t, "rollup-jit")
	now := time.Now().UTC()
	insertRecords(t, d, tid, aged(3, now.Add(-time.Hour), now.Add(-10*time.Minute))...)
	d.RefuseJIT(t)
	roll := &reports.Rollup{DB: d.Open(t, store.RoleWorker), Interval: time.Minute, Logger: quietLogger()}
	if err := roll.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if s := roll.Stats(); s.Failed != 0 {
		t.Errorf("%d tenants failed", s.Failed)
	}
	if requests, _, _ := rollupTotals(t, d, tid); requests != 3 {
		t.Errorf("%d requests in the rollup, want 3", requests)
	}
}
