//go:build sprint131c3

// The test of the job of the worker for organizations (T-1464) needs the package of part C3 of sprint 13.1, which
// deletes the build constraint above and adapts the names it chooses.
package orgjob_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1464 is the job organizations: it adopts a tenant without an organization, runs the retention with
// retention.audit_months, completes the deletion of an organization with no tenant, and two workers at once
// do each once.
func TestJob(t *testing.T) {
	d := dbtest.NewMigrated(t)
	admin := d.Open(t, store.RoleAdmin)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	loose := d.SeedTenant(t, "loose") // a tenant of v0.4: no organization
	d.SuperExecReplica(t, "the tenant has no link", `DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1`, loose.String())
	empty := d.NewOrganization(t)
	d.RequestOrganizationDeletion(t, empty)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- (&orgjob.Job{DB: admin, AuditMonths: 12}).Pass(ctx)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	var linked, erased int
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1`, &linked, loose.String())
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1 AND state = 'deleted'`, &erased, empty.String())
	if linked != 1 {
		t.Errorf("the tenant has %d links after the job, want 1", linked)
	}
	if erased != 1 {
		t.Error("the organization with no tenant is not deleted")
	}
}
