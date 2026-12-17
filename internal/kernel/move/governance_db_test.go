//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// T-1582 is the move of a tenant between cells (the v0.4 tool): the ceilings its organization set on it are not carried,
// and the release reports them. The organization keeps its default and its ceilings on other tenants. At a destination
// whose governance is converted, the tenant's grants of models its organization there does not hold (it has none: it is
// adopted into a new one) are dropped at the import, which reports them, and the comparisons expect them dropped.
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
	grants := d.Count(t, `SELECT count(*)::int FROM pandokos.model_tenant_grant WHERE tenant_id = $1::uuid`, tn.ID)
	if grants == 0 {
		t.Fatal("the tenant holds no grant at the source: the test proves nothing about grants")
	}
	dst.w.DB.CompleteUpgrade(t)
	dst.w.DB.ConvertGovernance(t)
	dst.rewrapTo(t, src, dir)
	rep, err := dst.importFrom(t, dir, false)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d ceilings of the organization reached the destination", n)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.model_tenant_grant WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d grants of models the tenant's organization does not hold at the destination were imported", n)
	}
	reportedGrants := false
	for _, l := range rep.LeftBehind {
		reportedGrants = reportedGrants || strings.HasPrefix(l, fmt.Sprintf("model_tenant_grant: %d rows dropped", grants))
	}
	if !reportedGrants {
		t.Errorf("the import does not report the %d grants it dropped: %q", grants, rep.LeftBehind)
	}
	if vr, err := move.Verify(context.Background(), move.VerifyOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir, Version: "test"}); err != nil || len(vr.Differences) != 0 {
		t.Errorf("verify at the destination: %+v %v", vr, err)
	}
	rel, err := src.releaseOf(t, dir, tn.Name)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	var reported int64
	for _, r := range rel.Removed {
		if r.Table == "organization_limit_rule" {
			reported = r.Rows
		}
	}
	if reported != 2 {
		t.Errorf("the release reports %d ceilings of the organization removed, want 2: %+v", reported, rel.Removed)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d ceilings on the released tenant are left at the source", n)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE id = $1::uuid OR tenant_id = $2::uuid`, def, sibling.String()); n != 2 {
		t.Errorf("the organization keeps %d of its default and its ceiling on the other tenant, want 2", n)
	}
}
