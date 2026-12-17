//go:build legacytenantmove

// The helpers of the tests of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// exportTo exports the tenant of the cell into a new bundle directory and returns it.
func (c *cell) exportTo(t *testing.T, tn *topology.Tenant) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := move.Export(context.Background(), move.ExportOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
		Tenant: tn.UUID, OutDir: dir, Version: "test"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// moved exports, re-wraps and imports: the whole way to a destination cell, and returns the bundle.
func moved(t *testing.T, src, dst *cell, tn *topology.Tenant) string {
	t.Helper()
	dir := src.exportTo(t, tn)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("import: %v", err)
	}
	return dir
}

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
