//go:build sprint134 || legacytenantmove

// The helpers of the tests of parts C4 to C6 and of the tenant-move tests they port: untagged with the first of them.

package move_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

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

func bundleBytes(files map[string]string) [][]byte {
	var out [][]byte
	for _, b := range files {
		out = append(out, []byte(b))
	}
	return out
}

func monthsAgo(n int) time.Time { return time.Now().UTC().AddDate(0, -n, 0) }

func copyDir(t *testing.T, from string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "bundle")
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// holds is the number of rows any table of the destination holds for the tenant.
func holds(t *testing.T, c *cell, tn *topology.Tenant) int {
	t.Helper()
	return c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.service_account WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID)
}
