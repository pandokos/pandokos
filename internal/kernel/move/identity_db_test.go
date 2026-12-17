//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1524 is the tenant move with mappings: the export holds the issuer of the tenant's organization and the tenant's
// mappings in the form of v0.4 (trusted_issuer, subject_mapping), the archive has no table of the new model, and after
// the import and a pass of the conversion at the destination the mapping is in the organization the tenant was
// adopted into, while the organization at the source keeps its issuer.
func TestMoveWithMappings(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "moved-mappings")
	d := src.w.DB
	var orgID string
	d.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tn.ID)
	org, err := organization.ParseID(orgID)
	if err != nil {
		t.Fatal(err)
	}
	issuer := d.SeedOrganizationIssuer(t, org)
	account := d.SeedServiceAccount(t, tn.UUID, "mover")
	mapping := d.SeedTenantIdentityMapping(t, org, issuer.ID, tn.UUID, account, "moved-subject")

	dir := src.exportTo(t, tn)
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"trusted_issuer", "subject_mapping"} {
		f, ok := fileOf(m, table)
		if !ok || f.Rows == 0 {
			t.Errorf("the archive has no rows of %s: the mappings travel in the form of v0.4", table)
		}
	}
	for _, table := range []string{"identity_mapping", "organization_issuer", "organization_service_account"} {
		if _, ok := fileOf(m, table); ok {
			t.Errorf("the archive holds the table %s of the new model", table)
		}
	}

	dst.rewrapTo(t, src, dir)
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("import: %v", err)
	}
	dd := dst.w.DB
	if n := dd.Count(t, `SELECT count(*)::int FROM pandokos.trusted_issuer WHERE id = $1::uuid AND tenant_id = $2::uuid`, issuer.ID, tn.ID); n != 1 {
		t.Errorf("the destination holds %d registrations of v0.4 for the issuer, want 1", n)
	}
	if n := dd.AdoptTenants(t); n != 1 {
		t.Errorf("the destination adopted %d tenants, want 1", n)
	}
	dd.CompleteUpgrade(t)
	conv, err := dd.Open(t, store.RoleWorker).ConvertIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if conv.TenantIssuers < 1 {
		t.Errorf("the pass at the destination converted %+v", conv)
	}
	var destOrg string
	dd.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &destOrg, tn.ID)
	if n := dd.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE organization_id = $1::uuid AND tenant_id = $2::uuid AND subject = 'moved-subject' AND NOT legacy`, destOrg, tn.ID); n != 1 {
		t.Errorf("%d mappings of the tenant in its organization at the destination, want 1", n)
	}
	if destOrg == orgID {
		t.Log("the destination organization has the identifier of the source's: the cells share nothing, this is a coincidence")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid AND organization_id = $2::uuid`, issuer.ID, orgID); n != 1 {
		t.Errorf("the source's organization has %d issuers, want it to keep its own", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE id = $1::uuid`, mapping); n != 1 {
		t.Error("the mapping was removed at the source by the export")
	}
}

// T-1524 continued: the release of a tenant removes the issuers that mirror its issuers of v0.4 in its organization
// (with their mappings), and nothing else of the organization.
func TestReleaseRemovesTheMirror(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "released-mirror")
	d := src.w.DB
	account := d.SeedServiceAccount(t, tn.UUID, "mirrored")
	li := d.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, tn.UUID)
	d.SeedLegacyMapping(t, li, tn.UUID, account, "mirrored-subject")
	var orgID string
	d.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tn.ID)
	org, err := organization.ParseID(orgID)
	if err != nil {
		t.Fatal(err)
	}
	own := d.SeedOrganizationIssuer(t, org)
	if _, err := d.Open(t, store.RoleWorker).ConvertIdentity(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid AND legacy_tenant_id = $2::uuid`, li.ID, tn.ID); n != 1 {
		t.Fatalf("the issuer of v0.4 is not mirrored at the source: %d rows", n)
	}
	dir := moved(t, src, dst, tn)
	src.release(t, dir, tn)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid OR legacy_tenant_id = $2::uuid`, li.ID, tn.ID); n != 0 {
		t.Errorf("%d mirrored issuers of the released tenant are left at the source", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE id = $1::uuid`, own.ID); n != 1 {
		t.Error("the release removed an issuer of the organization")
	}
}
