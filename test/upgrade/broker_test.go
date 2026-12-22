//go:build upgrade

package upgrade

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestPreviousReleaseAndConnections is T-1749: the previous release on schema 30. Its gateway and its
// administration work while this release creates, changes and deletes connections, whose notifications it receives.
func TestPreviousReleaseAndConnections(t *testing.T) {
	t.Parallel()
	cross := schemaCrossing(t)
	if cross.None() || !cross.Rolls(func(id string) int { return compatibleFrom(t, id) }) {
		t.Skipf("the upgrade crosses %s: there is no rolling window", cross)
	}
	w := newWorld(t)
	c := w.tenants["c"]
	this := instance.Build(t)
	code, out, errs := this.Run(t, w.env, "migrate", "--rolling-only")
	if code != 0 || !strings.Contains(out, "applied 0030_connection_calls") {
		t.Fatalf("migrate --rolling-only: exit %d, want 0030_connection_calls applied\n%s%s", code, out, errs)
	}
	// This release refuses to create a connection (upgrade_pending) until the upgrade is declared complete. The
	// processes of the previous release keep running here, so that they hear what such changes send.
	if code, out, errs := this.Run(t, w.env, "upgrade", "complete"); code != 0 {
		t.Fatalf("upgrade complete: exit %d\n%s%s", code, out, errs)
	}
	admin := this.WithCanaries(w.inst.Canaries).Serve(t, w.env, "--role", "admin")
	admin.Ready(t)
	cli := func(args ...string) {
		t.Helper()
		if code, out, errs := admin.CLI(t, c.Admin, args...); code != 0 {
			t.Fatalf("%s: exit %d\n%s%s", strings.Join(args, " "), code, out, errs)
		}
	}
	value := "synthetic-upgrade-connection-5c0e91f3"
	w.inst.Canaries.Add(value)
	secretFile := testutil.WriteSecret(t, "connection-secret", value)
	works := func(when string) {
		t.Helper()
		if status, body := w.proc.Call(t, c.InferenceKey, fakeprovider.ModelBasic); status != http.StatusOK {
			t.Errorf("%s: a call on the previous release: %d %s", when, status, body)
		}
		w.cli(c.Admin, "service-account", "list", "--tenant", c.ID)
	}
	works("before")
	cli("connection", "create", "--tenant", c.ID, "--base-url", "https://api.example.test", "--scheme", "bearer", "--all-service-accounts", "crm")
	works("a connection created")
	cli("connection", "set-credential", "--tenant", c.ID, "--secret-file", secretFile, "crm")
	works("its credential written")
	cli("connection", "update", "--tenant", c.ID, "--disabled", "crm")
	works("disabled")
	cli("connection", "delete", "--tenant", c.ID, "crm")
	works("deleted")

	// A credential file of the previous release still opens after all of them.
	keyFile := filepath.Join(t.TempDir(), "after.key")
	w.cli(c.Admin, "key", "create", "--tenant", c.ID, "--service-account", c.SA, "--key-out", keyFile)
	if status, _ := w.proc.Call(t, readFile(t, keyFile), fakeprovider.ModelBasic); status != http.StatusOK {
		t.Errorf("a new key on the previous release: %d", status)
	}
	if errors := w.proc.Stdout.String() + w.proc.Stderr.String(); strings.Contains(errors, `"level":"ERROR"`) {
		for line := range strings.SplitSeq(errors, "\n") {
			if strings.Contains(line, `"level":"ERROR"`) {
				t.Errorf("the previous release logs: %s", line)
			}
		}
	}
}
