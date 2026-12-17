//go:build sprint134

package tenantmove_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/topology"
)

// orgSet is an organization of a cell with its tenants.
type orgSet struct {
	ID      organization.ID
	Name    string
	Tenants []*topology.Tenant
	User    dbtest.Person
	Issuer  dbtest.OrganizationIssuerSeed
	Key     string
}

func (o *orgSet) tenantIDs() []tenant.ID {
	var ids []tenant.ID
	for _, tn := range o.Tenants {
		ids = append(ids, tn.UUID)
	}
	return ids
}

// organization makes an organization of the cell with a tenant per name, through its administration process
// (stopped again so that no job writes while a test runs), after the upgrade is complete so that the keys are those
// of the organization. Each tenant has an event destination and a row in every other table of the inventory; the
// tenants and the organization are suspended as a move asks.
func (c *cell) organization(t *testing.T, names ...string) *orgSet {
	t.Helper()
	c.w.DB.CompleteUpgrade(t)
	p := c.w.Start("admin")
	if c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.model WHERE name = $1`, topology.Models[0]) == 0 {
		c.w.Catalogue()
	}
	set := &orgSet{}
	for i, name := range names {
		var tn *topology.Tenant
		if i == 0 {
			tn = c.w.AddTenant(name)
			set.Name = tn.Organization
		} else {
			tn = c.w.AddTenantIn(set.Tenants[0], name)
		}
		c.w.CLI(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", "http://localhost:9/hook", "hook")
		c.w.CLI(tn.Admin, "limit", "create", "--tenant", tn.ID, "--metric", "requests_per_day", "--limit", "100")
		c.w.DB.PopulateTenant(t, tn.UUID, false)
		c.w.CLI(c.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
		set.Tenants = append(set.Tenants, tn)
	}
	var id string
	c.w.DB.QueryRow(t, `SELECT id::text FROM pandokos.organization WHERE name = $1`, &id, set.Name)
	var err error
	if set.ID, err = organization.ParseID(id); err != nil {
		t.Fatal(err)
	}
	set.Key = c.w.DB.SeedOrganizationKey(t, set.ID)
	set.Issuer = c.w.DB.SeedOrganizationIssuer(t, set.ID)
	c.w.DB.SeedTenantIdentityMapping(t, set.ID, set.Issuer.ID, set.Tenants[0].UUID, set.Tenants[0].SA, "subject-"+names[0])
	set.User = c.w.DB.SeedOrganizationUser(t, set.ID, "user-"+set.Name)
	c.w.CLI(c.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", set.Name)
	c.w.Stop(p)
	return set
}

func (c *cell) exportOptions(org *orgSet, dir string) tenantmove.ExportOptions {
	return tenantmove.ExportOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}), Organization: org.ID, OutDir: dir, Version: "test"}
}

// exportOrganization exports the organization into a new bundle directory and returns it.
func (c *cell) exportOrganization(t *testing.T, org *orgSet) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := tenantmove.Export(context.Background(), c.exportOptions(org, dir)); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// importOrganization imports the bundle into the cell, with the cell's provider, pinned as given.
func (c *cell) importOrganization(t *testing.T, dir string, pin tenant.Pin) (*tenantmove.ImportReport, error) {
	t.Helper()
	return tenantmove.Import(context.Background(), tenantmove.ImportOptions{Parts: moveParts(), Target: c.target("destination", pin),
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

func (c *cell) releaseOrganization(t *testing.T, dir, confirm string, discard bool) (*tenantmove.ReleaseReport, error) {
	t.Helper()
	return tenantmove.Release(context.Background(), tenantmove.ReleaseOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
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
