//go:build upgrade

// The tests of the upgrade to organizations (T-1404, T-1465, T-1466).
package upgrade

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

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
	w.db.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		if err := c.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE get_byte(wrapped_key, 0) <> 3`).Scan(&n); err != nil {
			t.Fatal(err)
		}
	})
	return n
}

// organizations is the number of rows of pandokos.organization and of tenants without an organization link.
func organizations(t *testing.T, w *world) (organizations, unlinked int) {
	t.Helper()
	w.db.WithSuper(t, func(ctx context.Context, c *pgx.Conn) { // a connection per call: the tests poll
		if err := c.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.organization`).Scan(&organizations); err != nil {
			t.Fatal(err)
		}
		if err := c.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.tenant t WHERE t.state <> 'deleted'
			AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)`).Scan(&unlinked); err != nil {
			t.Fatal(err)
		}
	})
	return organizations, unlinked
}

// tenantJSON is what `tenant get` of the process prints for a tenant, without the members that 13.1 adds.
func tenantJSON(t *testing.T, p *instance.Process, w *world, id string) map[string]any {
	t.Helper()
	code, out, errs := p.CLI(t, w.admin, "tenant", "get", "-o", "json", id)
	if code != 0 {
		t.Fatalf("tenant get %s: exit %d\n%s%s", id, code, out, errs)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("tenant get %s: %v\n%s", id, err, out)
	}
	delete(m, "organization_id") // the one documented difference of the tenant resource (listTenants and getTenant gain it)
	return m
}

// T-1465 is the upgrade of the v0.4.1 database: migrate, start v0.5, what v0.4 showed is unchanged but for the
// documented differences (the tenants as `tenant get` shows them, the head of each tenant's log; the platform's log
// gains the adoptions) and every tenant has an organization.
func TestUpgradeAdoptsEveryTenant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	before := fingerprint(t, w.db)
	shown := map[string]map[string]any{}
	for name, tn := range w.tenants {
		shown[name] = tenantJSON(t, w.proc, w, tn.ID)
	}
	_, _, proc := quietUpgrade(t, w)
	proc.Ready(t)
	orgs, unlinked := organizations(t, w)
	if orgs < len(w.tenants) || unlinked != 0 {
		t.Errorf("%d organizations, %d tenants without one (the world has %d tenants)", orgs, unlinked, len(w.tenants))
	}
	if before == fingerprint(t, w.db) {
		t.Error("the upgrade changed nothing in the database")
	}
	for name, tn := range w.tenants {
		if got := tenantJSON(t, proc, w, tn.ID); !reflect.DeepEqual(got, shown[name]) {
			t.Errorf("tenant %s: v0.4 showed %v, v0.5 shows %v", name, shown[name], got)
		}
		code, out, errs := proc.CLI(t, tn.Admin, "audit", "head", "--tenant", tn.ID, "-o", "json")
		var h struct {
			Seq  int    `json:"seq"`
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal([]byte(out), &h); code != 0 || err != nil {
			t.Fatalf("audit head of %s: exit %d %v\n%s%s", name, code, err, out, errs)
		}
		if kept := w.heads[tn.ID]; h.Seq != kept.Seq || h.Hash != kept.Hash {
			t.Errorf("the log of tenant %s changed by the upgrade: head %d %s, was %d %s", name, h.Seq, h.Hash, kept.Seq, kept.Hash)
		}
	}
	for name := range w.tenants { // traffic writes to the logs, so it comes after
		if status := w.call(t, proc, name); status != 200 {
			t.Errorf("tenant %s answers %d after the upgrade", name, status)
		}
	}
}

// T-1404 is the v0.4 binary on schema 21: it serves, creates, suspends and deletes a tenant (the request for its
// deletion and the cancel), and its tenant is adopted on the next worker pass.
func TestV04ServesOnSchema21(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p, _, proc := quietUpgrade(t, w)
	proc.Stop(t)
	old := w.inst.Serve(t) // the v0.4 binary on the migrated schema
	old.Ready(t)
	w.proc = old
	w.addTenant("late")
	late := w.tenants["late"]
	if status := w.call(t, old, "late"); status != 200 {
		t.Errorf("v0.4 on schema 21 answers %d for a tenant it created", status)
	}
	w.cli(w.admin, "tenant", "suspend", "--reason", "T-1404", late.ID)
	w.cli(w.admin, "tenant", "reactivate", "--reason", "T-1404", late.ID)
	w.cli(w.admin, "tenant", "delete", "--reason", "T-1404", "--confirm-name", late.Name, late.ID)
	var requested int
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`, late.ID).Scan(&requested); err != nil || requested != 1 {
		t.Errorf("the deletion v0.4 requested on schema 21: %d rows, %v", requested, err)
	}
	if status := w.call(t, old, "late"); status == 200 {
		t.Error("a tenant with a deletion requested still serves")
	}
	w.cli(w.admin, "tenant", "deletion", "cancel", "--reason", "T-1404", late.ID)
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`, late.ID).Scan(&requested); err != nil || requested != 0 {
		t.Errorf("the deletion v0.4 cancelled on schema 21: %d rows, %v", requested, err)
	}
	w.cli(w.admin, "tenant", "reactivate", "--reason", "T-1404", late.ID)
	if status := w.call(t, old, "late"); status != 200 {
		t.Errorf("v0.4 answers %d for a tenant whose deletion it cancelled", status)
	}
	old.Stop(t)
	proc = p.Start(t)
	proc.Ready(t)
	testutil.Eventually(t, time.Minute, "the tenant of v0.4 adopted", func() bool {
		_, unlinked := organizations(t, w)
		return unlinked == 0
	})
}

// T-1466 is the mixed fleet on schema 21: both versions serve; a secret sealed by v0.5 opens on v0.4 (before
// completion v0.5 wraps in the v0.4 form); a tenant created by v0.4 is adopted; after v0.4 stops and
// `upgrade complete`, the worker rewraps everything, every secret opens on v0.5, and a v0.4 instance started
// afterwards fails closed on the organization form.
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

	// A tenant of an organization, its credential and its key made by v0.5 are opened by v0.4.
	w.addOrganizationTenant(proc, "fresh")
	if status := w.call(t, old, "fresh"); status != 200 {
		t.Errorf("a secret sealed by v0.5 does not open on v0.4: %d", status)
	}
	if status := w.call(t, proc, "fresh"); status != 200 {
		t.Errorf("v0.5 answers %d for its own tenant", status)
	}
	if n := installationForm(t, w); n == 0 {
		t.Error("v0.5 wrapped a data key in the organization form before the upgrade is complete")
	}

	// A tenant created by v0.4 has no organization until the worker adopts it.
	w.proc = old
	w.addTenant("late")
	testutil.Eventually(t, time.Minute, "the tenant of v0.4 adopted", func() bool {
		_, unlinked := organizations(t, w)
		return unlinked == 0
	})
	if status := w.call(t, proc, "late"); status != 200 {
		t.Errorf("v0.5 answers %d for the tenant v0.4 created", status)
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

	// The point of no return: v0.4 started now cannot open what v0.5 wrapped, and fails closed.
	stray := w.inst.Serve(t)
	stray.Ready(t)
	for name := range w.tenants {
		if status := w.call(t, stray, name); status != http.StatusServiceUnavailable { // the unknown form is unavailable, never served
			t.Errorf("v0.4 after completion answers %d for tenant %s, want 503", status, name)
		}
	}
}
