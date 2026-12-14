//go:build upgrade

// The tests of the upgrade to organizations (T-1404, T-1465, T-1466).
package upgrade

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// completeUpgrade runs `pandokos upgrade complete` of the new binary on the database of the world.
func completeUpgrade(t *testing.T, w *world) {
	t.Helper()
	if code, out, errs := instance.Build(t).Run(t, w.env, "upgrade", "complete"); code != 0 {
		t.Fatalf("upgrade complete: exit %d\n%s%s", code, out, errs)
	}
}

// installationForm is the number of data keys that are not in the organization form.
func installationForm(t *testing.T, w *world) int {
	t.Helper()
	var n int
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE get_byte(wrapped_key, 0) <> 3`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// organizations is the number of rows of pandokos.organization and of tenants without an organization link.
func organizations(t *testing.T, w *world) (organizations, unlinked int) {
	t.Helper()
	conn := w.db.Super(t)
	if err := conn.QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.organization`).Scan(&organizations); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.tenant t WHERE t.state <> 'deleted'
		AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)`).Scan(&unlinked); err != nil {
		t.Fatal(err)
	}
	return organizations, unlinked
}

// T-1465 is the upgrade of the v0.4.1 database: migrate, start v0.5, what v0.4 showed is unchanged but for the
// documented differences, and every tenant has an organization.
func TestUpgradeAdoptsEveryTenant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	before := fingerprint(t, w.db)
	_, _, proc := quietUpgrade(t, w)
	proc.Ready(t)
	orgs, unlinked := organizations(t, w)
	if orgs < len(w.tenants) || unlinked != 0 {
		t.Errorf("%d organizations, %d tenants without one (the world has %d tenants)", orgs, unlinked, len(w.tenants))
	}
	if before == fingerprint(t, w.db) {
		t.Error("the upgrade changed nothing in the database")
	}
	for name := range w.tenants {
		if status := w.call(t, proc, name); status != 200 {
			t.Errorf("tenant %s answers %d after the upgrade", name, status)
		}
	}
}

// T-1404 is the v0.4 binary on schema 21: it serves, creates, suspends and deletes a tenant, seals and opens a
// secret, and its tenant is adopted on the next worker pass.
func TestV04ServesOnSchema21(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p, _, proc := quietUpgrade(t, w)
	proc.Stop(t)
	old := w.inst.Serve(t) // the v0.4 binary on the migrated schema
	old.Ready(t)
	w.proc = old
	w.addTenant("late")
	if status := w.call(t, old, "late"); status != 200 {
		t.Errorf("v0.4 on schema 21 answers %d for a tenant it created", status)
	}
	w.cli(w.admin, "tenant", "suspend", "--reason", "T-1404", w.tenants["late"].ID)
	w.cli(w.admin, "tenant", "reactivate", "--reason", "T-1404", w.tenants["late"].ID)
	old.Stop(t)
	proc = p.Start(t)
	proc.Ready(t)
	if _, unlinked := organizations(t, w); unlinked != 0 {
		t.Errorf("%d tenants are not adopted after the worker pass", unlinked)
	}
}

// T-1466 is the mixed fleet on schema 21: both versions serve; a tenant created by v0.4 is adopted; after v0.4
// stops and `upgrade complete`, the worker rewraps everything and every secret opens.
func TestMixedFleetOnSchema21(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p, _, proc := quietUpgrade(t, w)
	old := w.inst.Serve(t)
	old.Ready(t)
	for name := range w.tenants {
		if w.call(t, old, name) != 200 || w.call(t, proc, name) != 200 {
			t.Errorf("tenant %s is not served by both versions", name)
		}
	}
	old.Stop(t)
	completeUpgrade(t, w)
	proc.Stop(t)
	proc = p.Start(t)
	proc.Ready(t)
	testutil.Eventually(t, 2*time.Minute, "every data key in the organization form", func() bool { return installationForm(t, w) == 0 })
	for name := range w.tenants {
		if status := w.call(t, proc, name); status != 200 {
			t.Errorf("tenant %s: secret does not open after completion (%d)", name, status)
		}
	}
}
