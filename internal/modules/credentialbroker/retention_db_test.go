package credentialbroker_test

// The worker's removal of old records of calls (sprint 15.4, section 5.3): T-1838. The job is run as the worker
// runs it: registered by the module with the pools of the roles of a process, started and cancelled.

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

const retentionJob = "Connection call retention"

type jobs struct {
	names []string
	roles []module.Role
	run   []func(context.Context)
}

func (j *jobs) Admin(admin.Part) {}
func (j *jobs) Job(role module.Role, name string, run func(context.Context)) {
	j.names, j.roles, j.run = append(j.names, name), append(j.roles, role), append(j.run, run)
}

// retentionOf registers the module for the roles whose pools are given and returns the retention job, or nil.
func retentionOf(t *testing.T, keep time.Duration, pools map[module.Role]*store.DB) func(context.Context) {
	t.Helper()
	m := credentialbroker.New(credentialbroker.Options{CallRecordRetention: keep})
	j := &jobs{}
	if err := m.Register(module.Kernel{Logger: slog.New(slog.DiscardHandler), DB: pools}, j); err != nil {
		t.Fatal(err)
	}
	i := slices.Index(j.names, retentionJob)
	if i < 0 {
		return nil
	}
	if j.roles[i] != module.RoleWorker {
		t.Errorf("the job is of the role %v", j.roles[i])
	}
	return j.run[i]
}

// startJobs runs the jobs until the test ends.
func startJobs(t *testing.T, run ...func(context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, r := range run {
		wg.Go(func() { r(ctx) })
	}
	t.Cleanup(func() { cancel(); wg.Wait() })
}

// aged writes n records of the tenant that began age ago by the database's clock.
func aged(t *testing.T, d *dbtest.Database, id tenant.ID, n int, age time.Duration) {
	t.Helper()
	(&world{d: d, tid: id}).must(t, `INSERT INTO pandokos.connection_call (tenant_id, started_at, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
		SELECT $1::uuid, now() - make_interval(secs => $3), md5(random()::text), pandokos.uuid_v7(), 'crm', 'account', 'caller', 'key', 'GET' FROM generate_series(1, $2::int)`,
		id.String(), n, age.Seconds())
}

func TestCallRetention(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	calls := func(id tenant.ID) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.connection_call WHERE tenant_id = $1::uuid`, id.String())
	}
	active, suspended, failing, last := d.SeedTenant(t, "retained-active"), d.SeedTenant(t, "retained-suspended"),
		d.SeedTenant(t, "retained-failing"), d.SeedTenant(t, "retained-last")
	// More than one batch of 5000 in one tenant.
	aged(t, d, active, 12_000, 49*time.Hour)
	aged(t, d, active, 7, 47*time.Hour)
	aged(t, d, suspended, 3, 72*time.Hour)
	aged(t, d, suspended, 2, time.Hour)
	aged(t, d, failing, 4, 72*time.Hour)
	aged(t, d, last, 5, 72*time.Hour)
	d.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, suspended.String())
	// The deletion of the failing tenant's records is refused by the database.
	(&world{d: d}).must(t, `CREATE FUNCTION pandokos.test_refuse_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF OLD.tenant_id = '`+failing.String()+`'::uuid THEN RAISE EXCEPTION 'refused by the test'; END IF; RETURN OLD; END $$`)
	(&world{d: d}).must(t, `CREATE TRIGGER test_refuse_delete BEFORE DELETE ON pandokos.connection_call FOR EACH ROW EXECUTE FUNCTION pandokos.test_refuse_delete()`)

	pools := map[module.Role]*store.DB{module.RoleWorker: worker}
	// Two passes at once: each record is removed once and neither fails.
	first, second := retentionOf(t, 48*time.Hour, pools), retentionOf(t, 48*time.Hour, pools)
	if first == nil || second == nil {
		t.Fatalf("the worker has no job %q", retentionJob)
	}
	startJobs(t, first, second)
	testutil.Eventually(t, 60*time.Second, "the old records are gone", func() bool {
		return calls(active) == 7 && calls(suspended) == 2 && calls(last) == 0
	})
	if n := calls(failing); n != 4 {
		t.Errorf("the tenant whose deletion fails has %d records, want 4", n)
	}
}

// A process without the worker role removes nothing.
func TestCallRetentionIsTheWorkers(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	for role, db := range map[module.Role]*store.DB{module.RoleGateway: d.Open(t, store.RoleGateway), module.RoleAdmin: d.Open(t, store.RoleAdmin)} {
		if retentionOf(t, time.Hour, map[module.Role]*store.DB{role: db}) != nil {
			t.Errorf("the role %v registers %q", role, retentionJob)
		}
	}
	if retentionOf(t, time.Hour, map[module.Role]*store.DB{module.RoleWorker: d.Open(t, store.RoleWorker)}) == nil {
		t.Errorf("the worker has no job %q", retentionJob)
	}
}
