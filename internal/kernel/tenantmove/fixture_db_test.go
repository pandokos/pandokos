package tenantmove_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/topology"
)

// cell is one cell of a move: a migrated database with its own key-encryption key, a transfer user, and the
// World that makes real tenants in it (wrapped data keys and sealed secrets only a real key provider makes).
type cell struct {
	w        *topology.World
	user, pw string
	pwFile   string
}

// newCell makes a cell of the bin shared by the tests of the package. No process runs.
func newCell(t *testing.T) *cell {
	t.Helper()
	w := topology.New(t)
	c := &cell{w: w}
	var file string
	c.user, file = dbtest.TransferUser(t, w.DB)
	c.pwFile, c.pw = file, fixture.ReadTrim(file)
	w.Inst.Canaries.Add(c.pw)
	return c
}

// target is the Target of the cell for the transfer user.
func (c *cell) target(name string, pin tenant.Pin) tenantmove.Target {
	return tenantmove.Target{
		Conn: store.ConnOptions{Host: c.w.DB.Host, Port: c.w.DB.Port, Database: c.w.DB.Name, User: c.user,
			Password: secret.New(c.pw), TLSMode: "disable"},
		CellName: name, Pin: pin,
	}
}

// config is the configuration of the cell, as the commands load it.
func (c *cell) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(config.Source{File: c.w.ConfigFile(), Environ: c.w.Env(), Purpose: config.PurposeServe})
	if err != nil {
		t.Fatalf("the cell's configuration: %v", err)
	}
	return cfg
}

// tenant makes a real tenant in the cell (through its administration process, which is stopped again so that
// no job writes while a test runs), gives it an event destination and a row in every other table of the
// inventory, suspends it as a move asks, and returns it.
func (c *cell) tenant(t *testing.T, name string) *topology.Tenant {
	t.Helper()
	p := c.w.Start("admin")
	c.w.Catalogue()
	tn := c.w.AddTenant(name)
	c.w.DB.Unlink(t, tn.UUID) // a tenant of an organization leaves through part C7 of sprint 13.1; this one is in the form of v0.4
	c.w.CLI(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", "http://localhost:9/hook", "hook")
	c.w.CLI(tn.Admin, "limit", "create", "--tenant", tn.ID, "--metric", "requests_per_day", "--limit", "100")
	c.w.DB.PopulateTenant(t, tn.UUID, false)
	c.w.CLI(c.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	c.w.Stop(p)
	return tn
}

// exportTo exports the tenant of the cell into a new bundle directory and returns it.
func (c *cell) exportTo(t *testing.T, tn *topology.Tenant) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if _, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
		Tenant: tn.UUID, OutDir: dir, Version: "test"}); err != nil {
		t.Fatalf("export: %v", err)
	}
	return dir
}

// rewrapTo re-wraps the bundle for the cell.
func (c *cell) rewrapTo(t *testing.T, from *cell, dir string) {
	t.Helper()
	if _, err := tenantmove.Rewrap(context.Background(), tenantmove.RewrapOptions{Parts: moveParts(), From: from.config(t), To: c.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir}); err != nil {
		t.Fatalf("rewrap: %v", err)
	}
}

// importFrom imports the bundle into the cell.
func (c *cell) importFrom(t *testing.T, dir string, without bool) (*tenantmove.ImportReport, error) {
	t.Helper()
	return tenantmove.Import(context.Background(), tenantmove.ImportOptions{Parts: moveParts(), Target: c.target("destination", tenant.Pin{}),
		BundleDir: dir, WithoutSecrets: without, Version: "test"})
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

// bundleText is every file of the bundle as text.
func bundleText(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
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

var _ = instance.Build

func fixtureRead(path string) string { return fixture.ReadTrim(path) }

func bundleBytes(files map[string]string) [][]byte {
	var out [][]byte
	for _, b := range files {
		out = append(out, []byte(b))
	}
	return out
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func monthsAgo(n int) time.Time { return time.Now().UTC().AddDate(0, -n, 0) }
