package lifecycle_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// deletionRecord is what a finished deletion leaves, without identifiers.
func deletionRecord(t *testing.T, d *dbtest.Database, id tenant.ID) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, sql := range map[string]string{
		"removed":         `SELECT removed::text FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`,
		"audit rows":      `SELECT audit ->> 'rows' FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`,
		"ledger rows":     `SELECT count(*)::text FROM pandokos.usage_record WHERE tenant_id = $1::uuid`,
		"audit rows kept": `SELECT count(*)::text FROM pandokos.audit_event WHERE tenant_id = $1::uuid`,
		"residue":         `SELECT detail - 'name' - 'requested_at' - 'started_at' - 'audit' ->> 'residue' FROM pandokos.platform_audit_event WHERE action = 'tenant.delete_complete' AND resource_id = $1`,
		"state":           `SELECT state || '/' || step FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`,
	} {
		out[name] = text(t, d, sql, id.String())
	}
	return out
}

// TestDeleterTwoInstances is T-1197: two deleters on one database, passes run together, run every step once:
// the tenant is gone, the record is the one a single deleter leaves, and no pass fails.
func TestDeleterTwoInstances(t *testing.T) {
	t.Parallel()
	one, two := dbtest.NewMigrated(t), dbtest.NewMigrated(t)
	tenants := map[*dbtest.Database]tenant.ID{}
	for _, d := range []*dbtest.Database{one, two} {
		id := d.PopulatedTenant(t)
		seedLedger(t, d, id, 11000)
		d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		tenants[d] = id
	}
	clk := newClock()
	logs := &testutil.LogBuffer{}

	single := deleter(one.Open(t, store.RoleWorker), logs, clk)
	for i := 0; i < 40 && stepOf(t, one, tenants[one]) != "running/complete"; i++ {
		if err := single.Pass(ctx(t)); err != nil {
			t.Fatalf("one deleter: %v", err)
		}
	}
	one.AgeDeletion(t, tenants[one])
	if err := single.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}

	a, b := deleter(two.Open(t, store.RoleWorker), logs, clk), deleter(two.Open(t, store.RoleWorker), logs, clk)
	var errs []error
	for i := 0; i < 40 && stepOf(t, two, tenants[two]) != "running/complete"; i++ {
		errs = append(errs, testutil.Concurrently(t, 1, func(int) error { return a.Pass(ctx(t)) }, func(int) error { return b.Pass(ctx(t)) })...)
	}
	two.AgeDeletion(t, tenants[two])
	errs = append(errs, testutil.Concurrently(t, 3, func(int) error { return a.Pass(ctx(t)) }, func(int) error { return b.Pass(ctx(t)) })...)
	if len(errs) != 0 {
		t.Errorf("%d passes failed, the first: %v: every step runs once, and the other instance's pass finds it done or waits, without an error", len(errs), errs[0])
	}
	if got := stepOf(t, two, tenants[two]); got != "completed/done" {
		t.Fatalf("the deletion by two deleters is %s", got)
	}
	if x, y := deletionRecord(t, one, tenants[one]), deletionRecord(t, two, tenants[two]); fmt.Sprint(x) != fmt.Sprint(y) {
		t.Errorf("two deleters left\n%v\nwhere one leaves\n%v", y, x)
	}
	res, head := two.VerifyAuditChain(t, "tenant:"+tenants[two].String())
	if len(res.Breaks) != 0 || res.Last != head.Seq {
		t.Errorf("the kept log does not verify: %+v", res)
	}
}
