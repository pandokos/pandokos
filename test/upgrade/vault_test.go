//go:build upgrade

package upgrade

import (
	"strings"
	"testing"
)

// TestUpgradeNoCollidingRole is T-1929: a tenant of the previous release cannot take the name of the built-in role of
// pseudonymization, so the upgrade finds no custom role to report. (That a custom role with the name of a built-in
// role is reported and holds back "upgrade complete" is TestUpgradeCommandsCollidingRole in cmd/pandokos, for
// connection-user and pseudonymization-user.)
func TestUpgradeNoCollidingRole(t *testing.T) {
	t.Parallel()
	w := newWorldOf(t, []string{"a"})
	a := w.tenants["a"]
	const role = "pseudonymization-user"
	if code, out, errs := w.proc.CLI(t, a.Admin, "role", "create", "--tenant", a.ID, "--permission", "audit:read", role); code == 0 {
		t.Fatalf("the previous release created a custom role with the name of a built-in role\n%s%s", out, errs)
	}

	p, _, _ := quietUpgrade(t, w)
	code, out, errs := p.New.WithCanaries(p.Canaries).Run(t, p.Env, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("upgrade status: exit %d, want no role reported\n%s%s", code, out, errs)
	}
}
