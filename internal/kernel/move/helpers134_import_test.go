//go:build sprint134 || legacytenantmove

// The helpers of the import tests of part C5 and of the release tests of part C6, and of the tenant-move tests they
// port: untagged with the part that uses them.

package move_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// tenant makes a real tenant in the cell (through its administration process, which is stopped again so that
// no job writes while a test runs), gives it an event destination and a row in every other table of the
// inventory, suspends it as a move asks, and returns it.
func (c *cell) tenant(t *testing.T, name string) *topology.Tenant {
	t.Helper()
	p := c.w.Start("admin")
	c.w.Catalogue()
	tn := c.w.AddTenant(name)
	c.w.CLI(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", "http://localhost:9/hook", "hook")
	c.w.CLI(tn.Admin, "limit", "create", "--tenant", tn.ID, "--metric", "requests_per_day", "--limit", "100")
	c.w.DB.PopulateTenant(t, tn.UUID, false)
	c.w.CLI(c.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	c.w.Stop(p)
	return tn
}

// rewrapTo re-wraps the bundle for the cell.
func (c *cell) rewrapTo(t *testing.T, from *cell, dir string) {
	t.Helper()
	if _, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: from.config(t), To: c.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir}); err != nil {
		t.Fatalf("rewrap: %v", err)
	}
}

// importFrom imports the bundle into the cell.
func (c *cell) importFrom(t *testing.T, dir string, without bool) (*move.ImportReport, error) {
	t.Helper()
	return move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: c.target("destination", tenant.Pin{}),
		BundleDir: dir, WithoutSecrets: without, Version: "test"})
}

func tableFile(dir, table string) string { return filepath.Join(dir, "tables", table+".copy") }

func contains(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}

func fixtureRead(path string) string { return fixture.ReadTrim(path) }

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
