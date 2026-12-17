//go:build sprint134 || legacytenantmove

package transit

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/vault"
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
