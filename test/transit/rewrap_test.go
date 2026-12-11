package transit

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	tenantpkg "github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// transitCell is a World whose key-encryption key is a transit key of the target (mount and key made for it),
// or the World's own local key when mount is empty.
type transitCell struct {
	w          *topology.World
	mount, key string
	token      string
	env        []string
	file       string // the configuration file of the cell
}

func newTransitCell(t *testing.T, target Target, useTransit bool) *transitCell {
	t.Helper()
	c := &transitCell{w: topology.New(t)}
	c.file = c.w.ConfigFile()
	if !useTransit {
		return c
	}
	c.mount, c.key = NewKey(t, target)
	c.token = PolicyToken(t, target, c.mount, c.key, "")
	tokenFile := testutil.WriteSecret(t, "transit-token", c.token)
	c.w.Inst.Canaries.Add(c.token)
	c.env = []string{"PANDOKOS_VAULT_KEK_PROVIDER=transit", "PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS=" + target.Address(),
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT=" + c.mount, "PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME=" + c.key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=token", "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE=" + tokenFile,
		"PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="}
	// The configuration file of the World names its local key: the cell's own has the transit key instead.
	raw, err := os.ReadFile(c.w.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "vault")
	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c.file = filepath.Join(t.TempDir(), "transit.yaml")
	if err := os.WriteFile(c.file, out, 0o600); err != nil {
		t.Fatal(err)
	}
	// The cell starts with no key-encryption key version: the process registers the transit key's.
	if _, err := c.w.DB.Super(t).Exec(context.Background(), `DELETE FROM pandokos.kek_version`); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *transitCell) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(config.Source{File: c.file, Environ: c.w.Env(c.env...), Purpose: config.PurposeServe})
	if err != nil {
		t.Fatalf("the cell's configuration: %v", err)
	}
	return cfg
}

// provider is the provider that unwraps the cell's data keys.
func (c *transitCell) provider(t *testing.T, target Target) vault.KeyProvider {
	t.Helper()
	if c.mount == "" {
		p, err := vault.NewLocalProvider(secret.New(fixture.ReadTrim(c.w.DB.KEKFile(t))))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	return Started(t, target, &Options{Mount: c.mount, Key: c.key, Token: c.token})
}

// tenant makes a tenant through an administration process that holds the cell's key.
func (c *transitCell) tenant(t *testing.T, name string) *topology.Tenant {
	t.Helper()
	p := c.w.Start("admin", c.env...)
	c.w.Catalogue()
	tn := c.w.AddTenant(name)
	c.w.CLI(c.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	c.w.Stop(p)
	return tn
}

func wrappedKeys(t *testing.T, dir string) (versions []string, wrapped [][]byte, vers []int32) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "tables", "tenant_data_key.copy"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		n, _ := strconv.Atoi(fields[2])
		vers = append(vers, int32(n))
		versions = append(versions, fields[3])
		for _, f := range fields {
			if strings.HasPrefix(f, `\\x`) {
				raw, err := hex.DecodeString(strings.TrimPrefix(f, `\\x`))
				if err != nil {
					t.Fatal(err)
				}
				wrapped = append(wrapped, raw)
			}
		}
	}
	return versions, wrapped, vers
}

// TestRewrapAcrossKeyServices is T-1303: a bundle exported from a cell whose key is local is re-wrapped for a
// cell whose key is a transit key, and one exported from a transit key of a mount is re-wrapped for another
// mount: each data key unwraps at the destination's provider to the key the source's provider unwraps, and
// the version it is wrapped under is the destination's.
func TestRewrapAcrossKeyServices(t *testing.T) {
	for name, fromTransit := range map[string]bool{"local to transit": false, "transit to transit, two mounts": true} {
		t.Run(name, func(t *testing.T) {
			target := newDoubleTarget(t)
			src := newTransitCell(t, target, fromTransit)
			dst := newTransitCell(t, target, true)
			tn := src.tenant(t, "across")

			user, pwFile := dbtest.TransferUser(t, src.w.DB)
			dir := filepath.Join(t.TempDir(), "bundle")
			conn := store.ConnOptions{Host: src.w.DB.Host, Port: src.w.DB.Port, Database: src.w.DB.Name, User: user,
				Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}
			if _, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{
				Target: tenantmove.Target{Conn: conn, CellName: "source", Pin: tenantpkg.Pin{}}, Tenant: tn.UUID, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			_, srcWrapped, srcVers := wrappedKeys(t, dir)
			if len(srcWrapped) == 0 {
				t.Fatal("no data key in the bundle")
			}
			rep, err := tenantmove.Rewrap(context.Background(), tenantmove.RewrapOptions{From: src.config(t), To: dst.config(t),
				FromCell: "source", ToCell: "destination", BundleDir: dir})
			if err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			if !rep.Changed || rep.DataKeys != len(srcWrapped) {
				t.Errorf("the report: %+v", rep)
			}
			versions, wrapped, vers := wrappedKeys(t, dir)
			sp, dp := src.provider(t, target), dst.provider(t, target)
			for i := range wrapped {
				// The source's own wrapping is gone from the bundle: the original is what the source cell holds.
				var orig []byte
				var origVersion string
				if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT wrapped_key, kek_version FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid AND version = $2`,
					tn.ID, srcVers[i]).Scan(&orig, &origVersion); err != nil {
					t.Fatal(err)
				}
				want, err := sp.Unwrap(context.Background(), origVersion, orig, vault.DataAAD(tn.UUID, srcVers[i]))
				if err != nil {
					t.Fatalf("the source's provider does not open its own key: %v", err)
				}
				got, err := dp.Unwrap(context.Background(), versions[i], wrapped[i], vault.DataAAD(tn.UUID, vers[i]))
				if err != nil {
					t.Fatalf("the destination's provider does not open the re-wrapped key: %v", err)
				}
				if string(got) != string(want) {
					t.Error("the re-wrapped data key is another key")
				}
				if versions[i] == origVersion {
					t.Errorf("the key is still wrapped under the source's version %s", origVersion)
				}
			}
		})
	}
}
