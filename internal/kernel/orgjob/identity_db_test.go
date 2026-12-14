package orgjob_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// T-1523 is the job organizations for identity: each pass adopts the platform keys, mirrors the tenants' issuers,
// after the completion converts what can be converted, and logs one warning line when something stays legacy; two
// workers at once do each once.
func TestJobConvertsIdentity(t *testing.T) {
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logs := &testutil.LogBuffer{}
	job := func() *orgjob.Job {
		return &orgjob.Job{DB: worker, AuditMonths: 12, Logger: telemetry.NewLogger(logs, "debug")}
	}
	w := d.SeedLegacyWorld(t)
	d.SuperExecReplica(t, "a platform key of v0.4", `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('pjobadoptaaaaaaaa', 'v0.4', 'platform-admin', sha256('x'::bytea))`)

	pass := func() {
		t.Helper()
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- job().Pass(ctx) }()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
	}
	pass()
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_key_account l JOIN pandokos.platform_key k ON k.id = l.key_id WHERE k.key_id = 'pjobadoptaaaaaaaa'`); n != 1 {
		t.Errorf("the platform key has %d accounts after two workers, want 1", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid AND legacy_source = 'tenant'`, w.TenantIssuer.ID); n != 1 {
		t.Errorf("the tenant issuer is mirrored %d times, want 1", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, w.OneTenant.ID); n != 1 {
		t.Error("a platform issuer was converted before the completion")
	}

	d.CompleteUpgrade(t)
	logs.Reset()
	pass()
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_issuer WHERE id = $1::uuid`, w.OneTenant.ID); n != 0 {
		t.Error("the platform issuer of one tenant was not converted by the pass")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.trusted_issuer`); n != 0 {
		t.Errorf("%d issuers of v0.4 are left after the pass", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_user WHERE split_from IS NOT NULL`); n == 0 {
		t.Error("no user was split by the pass")
	}

	// What stays is warned about, once for each pass that finds it.
	logs.Reset()
	if err := job().Pass(ctx); err != nil {
		t.Fatal(err)
	}
	warned := 0
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, "legacy") {
			warned++
		}
	}
	if warned != 1 {
		t.Errorf("%d warning lines about what stays legacy in one pass, want 1:\n%s", warned, logs.String())
	}
}

// TestJobWarnsOnChange: the line about what stays legacy is written by the first pass of a job and when a count
// changes, not by every pass.
func TestJobWarnsOnChange(t *testing.T) {
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logs := &testutil.LogBuffer{}
	job := &orgjob.Job{DB: worker, AuditMonths: 12, Logger: telemetry.NewLogger(logs, "debug")}
	w := d.SeedLegacyWorld(t)
	d.CompleteUpgrade(t)
	warns := func() int {
		n := 0
		for _, line := range strings.Split(logs.String(), "\n") {
			if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, "legacy identity remains") {
				n++
			}
		}
		return n
	}
	pass := func() {
		t.Helper()
		if err := job.Pass(ctx); err != nil {
			t.Fatal(err)
		}
	}
	pass()
	pass()
	pass()
	if n := warns(); n != 1 {
		t.Fatalf("%d lines after three passes with the same counts, want 1:\n%s", n, logs.String())
	}
	d.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer, w.A1, w.B1)
	pass()
	pass()
	if n := warns(); n != 2 {
		t.Errorf("%d lines after a count changed, want 2:\n%s", n, logs.String())
	}
}
