// The test of the job of the worker for organizations (T-1464).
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

// While the clock of the database and the worker's are too far apart no log is cut, and the rest of the pass is done.
func TestJobWithClocksThatDiffer(t *testing.T) {
	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	leaving, aged := d.NewOrganization(t), d.NewOrganization(t)
	d.RequestOrganizationDeletion(t, leaving)
	d.SealedOrganizationRow(t, aged, time.Now().AddDate(-2, 0, 0), "old.row")
	old := func() int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'old.row'`, aged.String())
	}
	job := &orgjob.Job{DB: d.Open(t, store.RoleWorker), AuditMonths: 12, Now: func() time.Time { return time.Now().AddDate(-3, 0, 0) }}
	if err := job.Pass(ctx); err != nil {
		t.Fatal(err)
	}
	if old() != 1 {
		t.Error("the old row was removed")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid AND state = 'deleted'`, leaving.String()); n != 1 {
		t.Error("the organization that leaves is not deleted")
	}
	job.Now = nil
	if err := job.Pass(ctx); err != nil {
		t.Fatal(err)
	}
	if old() != 0 {
		t.Error("the old row stays although the clocks agree")
	}
}

// T-1464 is the job organizations: it runs the retention with
// retention.audit_months, completes the deletion of an organization with no tenant, and two workers at once
// do each once.
func TestJob(t *testing.T) {
	d := dbtest.NewMigrated(t)
	admin := d.Open(t, store.RoleWorker) // the functions of retention and erasure are granted to the worker role
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	empty := d.NewOrganization(t)
	d.RequestOrganizationDeletion(t, empty)
	aged := d.NewOrganization(t) // a row of its log older than retention.audit_months, and one that is not
	d.SealedOrganizationRow(t, aged, time.Now().AddDate(-2, 0, 0), "old.row")
	d.SealedOrganizationRow(t, aged, time.Now().AddDate(0, -1, 0), "recent.row")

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
	var erased int
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1 AND state = 'deleted'`, &erased, empty.String())
	if erased != 1 {
		t.Error("the organization with no tenant is not deleted")
	}
	var old, recent, retention int
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1 AND action = 'old.row'`, &old, aged.String())
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1 AND action = 'recent.row'`, &recent, aged.String())
	d.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1 AND action = 'audit.retention'`, &retention, aged.String())
	if old != 0 || recent != 1 || retention != 1 {
		t.Errorf("retention of 12 months: %d old rows, %d recent rows, %d rows of the retention, want 0, 1 and 1 (two workers ran)", old, recent, retention)
	}
}
