//go:build sprint134

// The helpers of the tests of parts C4 to C6: untagged with the first of them.

package move_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func (o *orgSet) tenantIDs() []tenant.ID {
	var ids []tenant.ID
	for _, tn := range o.Tenants {
		ids = append(ids, tn.UUID)
	}
	return ids
}

// exportOrganization exports the organization into a new bundle directory and returns it.
func (c *cell) exportOrganization(t *testing.T, org *orgSet) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := move.Export(context.Background(), c.exportOptions(org, dir)); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// importOrganization imports the bundle into the cell, with the cell's provider, pinned as given.
func (c *cell) importOrganization(t *testing.T, dir string, pin tenant.Pin) (*move.ImportReport, error) {
	t.Helper()
	return move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: c.target("destination", pin),
		BundleDir: dir, Version: "test"})
}

// movedOrganization exports, re-wraps and imports: the whole way to a destination cell, and returns the bundle.
func movedOrganization(t *testing.T, src, dst *cell, org *orgSet) string {
	t.Helper()
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	return dir
}

func (c *cell) releaseOrganization(t *testing.T, dir, confirm string, discard bool) (*move.ReleaseReport, error) {
	t.Helper()
	return move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
		BundleDir: dir, Confirm: confirm, DiscardPlatformEvents: discard})
}

// rowsOf counts the rows of the organization and of its tenants in the cell: the organization, its link rows, its
// tenants and their service accounts, virtual keys and audit rows.
func (c *cell) rowsOf(t *testing.T, org *orgSet) int {
	t.Helper()
	n := c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, org.ID.String()) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid`, org.ID.String()) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid`, org.ID.String())
	for _, tn := range org.Tenants {
		n += holds(t, c, tn)
	}
	return n
}
