//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// The identity mappings of a moved tenant are deleted at the source by the release, not re-homed: the archive carries
// them in the form of v0.4, the destination's conversion makes them again in the organization the tenant is adopted
// into, and the source's organization keeps its issuer.
func TestReleaseDeletesTheIdentityMappings(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "released-mappings")
	d := src.w.DB
	var orgID string
	d.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tn.ID)
	org, err := organization.ParseID(orgID)
	if err != nil {
		t.Fatal(err)
	}
	issuer := d.SeedOrganizationIssuer(t, org)
	moving := d.SeedTenantIdentityMapping(t, org, issuer.ID, tn.UUID, d.SeedServiceAccount(t, tn.UUID, "mover"), "moving-subject")
	dir := moved(t, src, dst, tn)
	src.release(t, dir, tn)

	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE id = $1::uuid OR tenant_id = $2::uuid`, moving, tn.ID); n != 0 {
		t.Errorf("%d identity mappings of the released tenant are left at the source", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid AND organization_id = $2::uuid`, issuer.ID, orgID); n != 1 {
		t.Errorf("the source's organization has %d issuers after the release, want it to keep its own", n)
	}
}
