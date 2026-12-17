//go:build upgrade && sprint134

// The tests of the upgrade for cells (T-1641, T-1642).
package upgrade

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	pinnedTenantEnv       = "PANDOKOS_TENANCY_PINNED_TENANT="
	pinnedOrganizationEnv = "PANDOKOS_TENANCY_PINNED_ORGANIZATION="
)

// T-1641 is the silo of v0.4.1 that is pinned to a tenant: it upgrades with the setting in place, serves its tenant
// throughout, warns that tenancy.pinned_tenant is deprecated without quoting the value, and after the restart with
// tenancy.pinned_organization (the organization its tenant was adopted into) serves the same tenant.
func TestPinnedSiloUpgrades(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.tenants["a"]
	pinned := append(append([]string{}, w.env...), pinnedTenantEnv+a.ID)

	w.proc.Stop(t)
	old := w.inst.Bin.WithCanaries(w.inst.Canaries).Serve(t, pinned)
	old.Ready(t)
	w.proc = old
	if status := w.call(t, old, "a"); status != http.StatusOK {
		t.Fatalf("v0.4 pinned to a tenant answers %d for it", status)
	}

	p := &Procedure{Old: w.inst.Bin, New: instance.Build(t), DB: w.db, Env: pinned, Canaries: w.inst.Canaries}
	p.Check(t)
	p.Stop(t, old)
	p.Migrate(t)
	proc := p.Start(t)
	if status := w.call(t, proc, "a"); status != http.StatusOK {
		t.Errorf("v0.5 pinned to a tenant answers %d for it", status)
	}
	log := proc.Stdout.String() + proc.Stderr.String()
	if !strings.Contains(log, "tenancy.pinned_tenant") || !strings.Contains(strings.ToLower(log), "deprecated") {
		t.Error("v0.5 started with tenancy.pinned_tenant and did not warn that it is deprecated")
	}
	if strings.Contains(log, a.ID) && strings.Contains(log, pinnedTenantEnv+a.ID) {
		t.Error("the warning quotes the value of the setting")
	}

	testutil.Eventually(t, time.Minute, "the pinned tenant adopted", func() bool {
		_, unlinked := organizations(t, w)
		return unlinked == 0
	})
	organization := w.organizationOf(t, a.ID)
	var id string
	if err := w.db.Super(t).QueryRow(testCtx(), `SELECT o.id::text FROM pandokos.organization o JOIN pandokos.organization_tenant l ON l.organization_id = o.id WHERE l.tenant_id = $1::uuid`, a.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	proc.Stop(t)

	p.Env = append(append([]string{}, w.env...), pinnedOrganizationEnv+id)
	proc = p.Start(t)
	if status := w.call(t, proc, "a"); status != http.StatusOK {
		t.Errorf("v0.5 pinned to the organization %s answers %d for its tenant", organization, status)
	}
	if log := proc.Stdout.String() + proc.Stderr.String(); strings.Contains(strings.ToLower(log), "pinned_tenant") {
		t.Error("v0.5 pinned to an organization still warns about tenancy.pinned_tenant")
	}
}

// T-1642 is the exit of the epic on the upgraded world: every tenant has an organization of its name; the keys that
// were issued, the revoked one, the ceilings and the refusals, the data keys (in the organization form once the
// upgrade is complete) and the stored credentials behave as before, with a mixed fleet running until completion.
func TestUpgradedWorldBehavesAsBefore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p, _, proc := quietUpgrade(t, w)
	old := w.inst.Serve(t)
	old.Ready(t)
	for name := range w.tenants {
		if w.call(t, old, name) != http.StatusOK || w.call(t, proc, name) != http.StatusOK {
			t.Errorf("tenant %s is not served by both versions of the mixed fleet", name)
		}
	}
	old.Stop(t)
	completeUpgrade(t, w)
	proc.Stop(t)
	proc = p.Start(t)
	testutil.Eventually(t, 2*time.Minute, "every data key in the organization form", func() bool { return installationForm(t, w) == 0 })

	orgs, unlinked := organizations(t, w)
	if orgs < len(w.tenants) || unlinked != 0 {
		t.Errorf("%d organizations, %d tenants without one", orgs, unlinked)
	}
	for name, tn := range w.tenants {
		if got := w.organizationOf(t, tn.ID); got != tn.Name {
			t.Errorf("tenant %s is in the organization %q, want one of its name", name, got)
		}
		if status := w.call(t, proc, name); status != http.StatusOK {
			t.Errorf("tenant %s: its key and its stored credential answer %d after completion", name, status)
		}
	}
	if status, _ := proc.Call(t, w.revokedKey, fakeprovider.ModelBasic); status != http.StatusUnauthorized {
		t.Errorf("the revoked key answers %d after completion, want 401", status)
	}
	for _, name := range []string{"a", "b"} {
		tn := w.tenants[name]
		out := old2cli(t, proc, tn.Admin, "limit", "list", "--tenant", tn.ID)
		if !strings.Contains(out, "requests_per_day") {
			t.Errorf("the ceiling of tenant %s is gone after completion:\n%s", name, out)
		}
	}
	if status, _ := proc.Call(t, "not-a-key", fakeprovider.ModelBasic); status != http.StatusUnauthorized {
		t.Errorf("a key that does not exist answers %d, want 401", status)
	}
}
