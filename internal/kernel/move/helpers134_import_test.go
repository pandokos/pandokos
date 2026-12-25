package move_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/topology"
)

// manifestDigest is the digest of the bundle's manifest as it is now: what the command before printed.
func manifestDigest(t *testing.T, dir string) string {
	t.Helper()
	_, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// rewrapTo re-wraps the bundle for the cell.
func (c *cell) rewrapTo(t *testing.T, from *cell, dir string) {
	t.Helper()
	if _, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: from.config(t), To: c.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir, ManifestSHA256: manifestDigest(t, dir)}); err != nil {
		t.Fatalf("rewrap: %v", err)
	}
}

func monthsAgo(n int) time.Time { return time.Now().UTC().AddDate(0, -n, 0) }

// holds is the number of rows any table of the destination holds for the tenant.
func holds(t *testing.T, c *cell, tn *topology.Tenant) int {
	t.Helper()
	return c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.service_account WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID)
}

func (o *orgSet) tenantIDs() []tenant.ID {
	var ids []tenant.ID
	for _, tn := range o.Tenants {
		ids = append(ids, tn.UUID)
	}
	return ids
}

// importOrganization imports the bundle into the cell, with the cell's provider, pinned as given.
func (c *cell) importOrganization(t *testing.T, dir string, pin tenant.Pin) (*move.ImportReport, error) {
	t.Helper()
	return move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: c.target("destination", pin),
		BundleDir: dir, ManifestSHA256: manifestDigest(t, dir), Version: "test", Config: c.config(t)})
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
