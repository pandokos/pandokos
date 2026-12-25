package governance_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/governance"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The worker job waits for the upgrade, adopts the tenant that holds a ceiling without an organization, converts
// once and records it once in the platform log.
func TestJobConverts(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	d.SeedProvider(t, "gov-job")
	model := d.SeedSelectedModel(t, "gov-job", "m")
	loose := d.SeedTenantBare(t, "gov-job-loose")
	var granted string
	d.SuperQueryRow(t, `INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid) RETURNING model_id::text`, &granted, model, loose.String())
	job := &governance.Job{DB: worker}
	converted := func() bool {
		t.Helper()
		ok, err := governance.Converted(context.Background(), worker)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := job.Pass(context.Background()); err != nil || converted() {
		t.Fatalf("before the upgrade is complete: %v, converted %v", err, converted())
	}
	d.CompleteUpgrade(t)
	for range 2 {
		if err := job.Pass(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if !converted() {
		t.Fatal("the job did not complete the conversion")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.model_organization_grant WHERE organization_id = pandokos.organization_of_tenant($1::uuid)`, loose.String()); n != 1 {
		t.Errorf("the grant of the adopted tenant is not on its organization: %d", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = $1`, governance.ActionConvert); n != 1 {
		t.Errorf("%d conversion events in the platform log, want 1", n)
	}
	n, err := governance.CurrencyMismatches(context.Background(), d.Open(t, store.RoleAdmin))
	if err != nil || n != 0 {
		t.Errorf("currency mismatches: %d, %v", n, err)
	}
}
