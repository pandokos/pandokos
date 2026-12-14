//go:build sprint131c3 && transit

// The test T-1435 needs the keyring and the rewrap of parts C2 and C3 of sprint 13.1, which delete the build
// constraint above (keeping transit) and adapt the names they choose.
package transit

import "testing"

// T-1435 is T-1427, T-1430 and T-1431 with the transit provider: the form after completion, the rotation of an
// organization key and the rotation of the installation key, secrets opening throughout.
func TestOrganizationKeysWithTransit(t *testing.T) {
	c := newTransitCell(t, targetFor(t), true)
	org := c.w.DB.NewOrganization(t)
	tid := c.w.DB.SeedOrganizationTenant(t, org, "transit")
	c.w.DB.CompleteUpgrade(t)
	secrets := c.sealIn(t, tid)
	c.requireOpen(t, secrets, "after completion")
	c.rotateOrganizationKey(t, org)
	c.requireOpen(t, secrets, "after the rotation of the organization key")
	c.rotateInstallationKey(t)
	c.requireOpen(t, secrets, "after the rotation of the installation key")
}
