package move_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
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

func (c *cell) exportOptions(org *orgSet, dir string) move.ExportOptions {
	return move.ExportOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}), Organization: org.ID, OutDir: dir, Version: "test"}
}
