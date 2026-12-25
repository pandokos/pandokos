//go:build failures

package failures

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// write is a change that an administrator makes: of a tenant, or of an organization.
type write struct {
	keyFile string
	args    func(name string) []string
	// table and column of the object the change makes, and the audit log that says it was made.
	table, log string
}

func (w *world) writes() map[string]write {
	return map[string]write{
		"of a tenant": {keyFile: w.first.Admin, table: "service_account", log: "audit_event", args: func(name string) []string {
			return []string{"service-account", "create", "--tenant", w.first.ID, "--role", "inference", name}
		}},
		"of an organization": {keyFile: w.first.OrgKey, table: "tenant", log: "organization_audit_event", args: func(name string) []string {
			return []string{"tenant", "create", "--organization", w.first.Organization, "--admin-key-out", w.tb.TempDir() + "/" + name + ".key", name}
		}},
	}
}

// made reports whether the object of the change named name exists, and whether its audit log has it.
func (w *world) made(wr write, name string) (object, audited bool) {
	w.tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	//nolint:gosec // the names of the tables are constants of this file
	err := w.db.Super(w.tb).QueryRow(ctx, `SELECT count(*) > 0, COALESCE(bool_or(EXISTS (SELECT 1 FROM pandokos.`+wr.log+` a WHERE a.resource_id = o.id::text)), false)
		FROM pandokos.`+wr.table+` o WHERE o.name = $1`, name).Scan(&object, &audited)
	if err != nil {
		w.tb.Fatal(err)
	}
	return object, audited
}

// verifyLogs runs "audit verify" on the log of the tenant and on the log of its organization.
func (w *world) verifyLogs(t *testing.T, p *instance.Process) {
	t.Helper()
	for name, args := range map[string][]string{"of the tenant": {w.first.Admin, "audit", "verify", "--tenant", w.first.ID}, "of the organization": {w.first.OrgKey, "audit", "verify"}} {
		if code, out, errs := p.CLI(t, args[0], args[1:]...); code != 0 {
			t.Errorf("the audit chain %s: exit %d\n%s%s", name, code, out, errs)
		}
	}
}

// TestDatabaseRefusedAdministration: with the database refused, from the start of a change or in the middle of it,
// an administrator is told that the service is unavailable, nothing is half done, and the audit chains verify.
func TestDatabaseRefusedAdministration(t *testing.T) {
	w := newWorld(t)
	p := w.serve()
	defer p.Stop(t)
	defer w.postgres.Set(valkeytest.Pass)
	ready := func() {
		w.postgres.Set(valkeytest.Pass)
		testutil.Eventually(t, 30*time.Second, "readiness after the failure", func() bool {
			code, _ := w.health(p, "/readyz")
			return code == 200
		})
	}
	for kind, wr := range w.writes() {
		t.Run(kind, func(t *testing.T) {
			w.postgres.Set(valkeytest.Refuse)
			start := time.Now()
			code, _, errs := p.CLI(t, wr.keyFile, wr.args("failures-refused")...)
			if code == 0 || !strings.Contains(errs, "unavailable") {
				t.Errorf("exit %d, %s", code, errs)
			}
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("the refusal took %v", took)
			}
			ready()
			if object, _ := w.made(wr, "failures-refused"); object {
				t.Error("the refused change was made")
			}

			// In the middle: the database is slow, so that the change takes a while, and is refused at a moment of it.
			outcomes := map[bool]int{}
			for i, after := range []time.Duration{100, 300, 500, 700, 900, 1200, 1600, 2500} {
				name := "failures-cut-" + strconv.Itoa(i)
				w.postgres.Set(valkeytest.Delay(50 * time.Millisecond))
				done := make(chan int, 1)
				go func() {
					code, _, _ := p.CLI(t, wr.keyFile, wr.args(name)...)
					done <- code
				}()
				time.Sleep(after * time.Millisecond)
				w.postgres.Set(valkeytest.Refuse)
				code := <-done
				ready()
				object, audited := w.made(wr, name)
				if object != audited {
					t.Errorf("cut after %v: the object exists %t, its audit event %t", after*time.Millisecond, object, audited)
				}
				if code == 0 && !object {
					t.Errorf("cut after %v: the change was answered as made and is not", after*time.Millisecond)
				}
				outcomes[object]++
			}
			t.Logf("changes cut in the middle: %d made whole, %d not made", outcomes[true], outcomes[false])
			if outcomes[false] == 0 {
				t.Error("no change was cut before it was made")
			}
			w.verifyLogs(t, p)
		})
	}
}
