package tenantmove_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// T-1582 is the move of a tenant between cells (the v0.4 tool): the ceilings its organization set on it are not carried,
// and the release reports them. The organization keeps its default and its ceilings on other tenants.
func TestMoveReportsTheOrganizationCeilingsItDoesNotCarry(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "ceilinged")
	d := src.w.DB
	var orgID string
	d.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &orgID, tn.ID)
	org, err := organization.ParseID(orgID)
	if err != nil {
		t.Fatal(err)
	}
	sibling := d.SeedOrganizationTenant(t, org, "ceilinged-sibling")
	d.SeedOrganizationLimit(t, org, &tn.UUID, "requests_per_day", 100)
	d.SeedOrganizationLimit(t, org, &tn.UUID, "tokens_per_day", 1000)
	d.SeedOrganizationLimit(t, org, &sibling, "requests_per_day", 50)
	def := d.SeedOrganizationLimit(t, org, nil, "requests_per_minute", 10)

	dir := src.exportTo(t, tn)
	for name := range bundleText(t, dir) {
		if strings.Contains(name, "organization_limit_rule") {
			t.Errorf("the bundle carries %s", name)
		}
	}
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("import: %v", err)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d ceilings of the organization reached the destination", n)
	}
	rep, err := src.releaseOf(t, dir, tn.Name)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	var reported int64
	for _, r := range rep.Removed {
		if r.Table == "organization_limit_rule" {
			reported = r.Rows
		}
	}
	if reported != 2 {
		t.Errorf("the release reports %d ceilings of the organization removed, want 2: %+v", reported, rep.Removed)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d ceilings on the released tenant are left at the source", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE id = $1::uuid OR tenant_id = $2::uuid`, def, sibling.String()); n != 2 {
		t.Errorf("the organization keeps %d of its default and its ceiling on the other tenant, want 2", n)
	}
}
