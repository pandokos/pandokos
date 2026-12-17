//go:build sprint134

package transit

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	tenantpkg "github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// withOrganizationKeys gives the cell's token the policy file of the organizations' keys and turns the setting on.
func (c *transitCell) withOrganizationKeys(t *testing.T, target Target) {
	t.Helper()
	c.token = orgToken(t, target, c.mount, c.key, "pandokos-organization-keys-policy.hcl")
	c.w.Inst.Canaries.Add(c.token)
	for _, e := range c.env {
		if path, ok := strings.CutPrefix(e, "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="); ok {
			if err := os.WriteFile(path, []byte(c.token+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	c.env = append(c.env, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true")
}

// organization makes an organization of one tenant in a cell whose process holds the key, after the completion of
// the upgrade, and suspends both as a move asks.
func (c *transitCell) organization(t *testing.T, name string) (organization.ID, string) {
	t.Helper()
	p := c.w.Start("admin", c.env...)
	c.w.DB.CompleteUpgrade(t)
	if c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.model WHERE name = $1`, topology.Models[0]) == 0 {
		c.w.Catalogue()
	}
	tn := c.w.AddTenant(name)
	c.w.CLI(c.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	c.w.CLI(c.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", tn.Organization)
	c.w.Stop(p)
	var id string
	c.w.DB.QueryRow(t, `SELECT id::text FROM pandokos.organization WHERE name = $1`, &id, tn.Organization)
	org, err := organization.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	return org, tn.Organization
}

func (c *transitCell) firstBytes(t *testing.T, org organization.ID) []int {
	t.Helper()
	rows, err := c.w.DB.Super(t).Query(context.Background(), `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND wrapped_key IS NOT NULL ORDER BY version`, org.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var b int
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

// TestOrganizationRewrapAcrossKeyServices is T-1598: the organization keys of a bundle are re-wrapped from a local key to
// the transit key of another cell, from a transit key to a local key, and from the transit key of the organization
// itself (form 0x05) to the installation key of the destination; each opens at the destination with the associated
// data of the organization.
func TestOrganizationRewrapAcrossKeyServices(t *testing.T) {
	cases := []struct {
		name                   string
		fromTransit, toTransit bool
		ownKey                 bool
	}{
		{"local to transit", false, true, false},
		{"transit to local", true, false, false},
		{"the organization's own transit key to the installation key", true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := newDoubleTarget(t)
			src := newTransitCell(t, target, tc.fromTransit)
			dst := newTransitCell(t, target, tc.toTransit)
			if tc.ownKey {
				src.withOrganizationKeys(t, target)
			}
			org, _ := src.organization(t, "across")
			if got := src.firstBytes(t, org); tc.ownKey && (len(got) == 0 || got[0] != 0x05) {
				t.Fatalf("the organization key at the source starts with %v, want 0x05", got)
			}

			user, pwFile := dbtest.TransferUser(t, src.w.DB)
			dir := filepath.Join(t.TempDir(), "bundle")
			conn := store.ConnOptions{Host: src.w.DB.Host, Port: src.w.DB.Port, Database: src.w.DB.Name, User: user,
				Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}
			if _, err := tenantmove.Export(context.Background(), tenantmove.ExportOptions{
				Target: tenantmove.Target{Conn: conn, CellName: "source", Pin: tenantpkg.Pin{}}, Organization: org, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			rep, err := tenantmove.Rewrap(context.Background(), tenantmove.RewrapOptions{From: src.config(t), To: dst.config(t),
				FromCell: "source", ToCell: "destination", BundleDir: dir})
			if err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			if !rep.Changed {
				t.Errorf("the report: %+v", rep)
			}
			m, _, err := tenantmove.ReadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			wantKeys := "installation"
			if tc.ownKey {
				wantKeys = "transit"
			}
			if m.Keys.OrganizationKeys != wantKeys {
				t.Errorf("the manifest says the organization keys were kept in %q, want %q (as exported)", m.Keys.OrganizationKeys, wantKeys)
			}
			dp := dst.provider(t, target)
			b, err := os.ReadFile(filepath.Join(dir, "organization", "tables", "organization_kek.copy"))
			if err != nil {
				t.Fatal(err)
			}
			opened := 0
			for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
				f := strings.Split(line, "\t")
				if f[2] == "retired" {
					continue
				}
				version, _ := strconv.Atoi(f[1])
				raw, err := hex.DecodeString(strings.TrimPrefix(f[4], `\\x`))
				if err != nil {
					t.Fatal(err)
				}
				if len(raw) == 0 || raw[0] == 0x05 {
					t.Errorf("version %d is still wrapped by a key of the organization: %x", version, raw[:1])
				}
				if _, err := dp.Unwrap(context.Background(), f[3], raw, vault.OrganizationKeyAAD(org, int32(version))); err != nil {
					t.Errorf("the destination's provider does not open version %d: %v", version, err)
				}
				opened++
			}
			if opened == 0 {
				t.Error("no organization key in the bundle")
			}
		})
	}
}

// TestReleaseDestroysTheTransitKey is T-1607: release with --destroy-transit-key destroys the key of the organization in
// the source's key service; without it the report names the key and the key exists.
func TestReleaseDestroysTheTransitKey(t *testing.T) {
	target := newDoubleTarget(t)
	src := newTransitCell(t, target, true)
	src.withOrganizationKeys(t, target)
	dst := newTransitCell(t, target, false)
	dst.w.DB.CompleteUpgrade(t)

	for _, destroy := range []bool{false, true} {
		name := "without the flag"
		if destroy {
			name = "with the flag"
		}
		t.Run(name, func(t *testing.T) {
			org, orgName := src.organization(t, "rel-"+strings.ReplaceAll(name, " ", "-"))
			keyName := orgPrefix + org.String()
			if status, _ := target.Admin(t, "GET", src.mount+"/keys/"+keyName, nil); status != 200 {
				t.Fatalf("the organization's key is not in the service before the move: status %d", status)
			}
			user, pwFile := dbtest.TransferUser(t, src.w.DB)
			duser, dpwFile := dbtest.TransferUser(t, dst.w.DB)
			dir := filepath.Join(t.TempDir(), "bundle")
			srcTarget := tenantmove.Target{Conn: store.ConnOptions{Host: src.w.DB.Host, Port: src.w.DB.Port, Database: src.w.DB.Name, User: user,
				Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}, CellName: "source"}
			dstTarget := tenantmove.Target{Conn: store.ConnOptions{Host: dst.w.DB.Host, Port: dst.w.DB.Port, Database: dst.w.DB.Name, User: duser,
				Password: secret.New(fixture.ReadTrim(dpwFile)), TLSMode: "disable"}, CellName: "destination"}
			ctx := context.Background()
			if _, err := tenantmove.Export(ctx, tenantmove.ExportOptions{Target: srcTarget, Organization: org, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			if _, err := tenantmove.Rewrap(ctx, tenantmove.RewrapOptions{From: src.config(t), To: dst.config(t), FromCell: "source", ToCell: "destination", BundleDir: dir}); err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			if _, err := tenantmove.Import(ctx, tenantmove.ImportOptions{Target: dstTarget, BundleDir: dir, Version: "test"}); err != nil {
				t.Fatalf("import: %v", err)
			}
			rep, err := tenantmove.Release(ctx, tenantmove.ReleaseOptions{Target: srcTarget, BundleDir: dir, Confirm: orgName, Config: src.config(t), DestroyTransitKey: destroy})
			if err != nil {
				t.Fatalf("release: %v", err)
			}
			if rep.TransitKey == nil || rep.TransitKey.Name != keyName || rep.TransitKey.Destroyed != destroy {
				t.Fatalf("the report says %+v, want the key %s, destroyed: %v", rep.TransitKey, keyName, destroy)
			}
			status, _ := target.Admin(t, "GET", src.mount+"/keys/"+keyName, nil)
			if destroy && status != 404 {
				t.Errorf("the key after a release with the flag: status %d, want 404", status)
			}
			if !destroy && status != 200 {
				t.Errorf("the key after a release without the flag: status %d, want 200: the report only names it", status)
			}
			if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.String()); n != 0 {
				t.Errorf("%d rows of organization_transit_key remain at the source", n)
			}
		})
	}
}
