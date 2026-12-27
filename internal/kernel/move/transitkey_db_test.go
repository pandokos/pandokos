package move_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

const sourcePrefix = "pandokos-org-"

// destinationConfig is the configuration of a cell with the setting and the prefix of the organizations' keys. Nothing
// reaches a key service with it: import and verify only compute a name from it.
func (c *cell) destinationConfig(t *testing.T, enabled bool, prefix string) *config.Config {
	t.Helper()
	cfg := c.config(t)
	cfg.Vault.KEK.Transit.OrganizationKeys.Enabled = enabled
	cfg.Vault.KEK.Transit.OrganizationKeys.Prefix = prefix
	return cfg
}

// importedWith exports, re-wraps and imports with the destination's configuration, and returns the bundle.
func importedWith(t *testing.T, src, dst *cell, org *orgSet, cfg *config.Config) string {
	t.Helper()
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}),
		BundleDir: dir, ManifestSHA256: manifestDigest(t, dir), Version: "test", Config: cfg}); err != nil {
		t.Fatalf("import: %v", err)
	}
	return dir
}

// receiptMember is destination.transit_key of receipt.json as written, nil when it is absent.
func receiptMember(t *testing.T, dir string) map[string]any {
	t.Helper()
	var r struct {
		Destination struct {
			TransitKey map[string]any `json:"transit_key"`
		} `json:"destination"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "receipt.json"))), &r); err != nil {
		t.Fatal(err)
	}
	return r.Destination.TransitKey
}

func wantMember(t *testing.T, dir string, enabled bool, name string) {
	t.Helper()
	if m := receiptMember(t, dir); m == nil || m["organization_keys"] != enabled || m["name"] != name || len(m) != 2 {
		t.Errorf("the receipt says %v, want organization_keys %v and name %s", m, enabled, name)
	}
}

// withMember is a copy of the bundle whose receipt has the value as destination.transit_key, or none for nil.
func withMember(t *testing.T, dir string, value any) string {
	t.Helper()
	to := copyDir(t, dir)
	var r map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(to, "receipt.json"))), &r); err != nil {
		t.Fatal(err)
	}
	d := r["destination"].(map[string]any)
	if delete(d, "transit_key"); value != nil {
		d["transit_key"] = value
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(to, "receipt.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestReceiptSaysWhatTheDestinationCallsTheTransitKey(t *testing.T) {
	src := newCell(t)
	long := strings.Repeat("p", 40)
	for name, c := range map[string]struct {
		enabled bool
		prefix  string
		written bool
	}{
		"on":                         {true, "dst-org-", true},
		"on, the longest prefix":     {true, long, true},
		"off":                        {false, sourcePrefix, true},
		"off, a prefix not for keys": {false, "not a name/", false},
	} {
		t.Run(name, func(t *testing.T) {
			dst := newCell(t)
			dst.w.DB.CompleteUpgrade(t)
			org := src.organization(t, "tkr-"+strings.NewReplacer(" ", "", ",", "").Replace(name))
			cfg := dst.destinationConfig(t, c.enabled, c.prefix)
			dir := importedWith(t, src, dst, org, cfg)
			check := func() {
				t.Helper()
				if c.written {
					wantMember(t, dir, c.enabled, c.prefix+org.ID.String())
				} else if m := receiptMember(t, dir); m != nil {
					t.Errorf("the receipt says %v, want nothing", m)
				}
				if _, err := move.ReadReceipt(dir); err != nil {
					t.Errorf("the receipt does not read back: %v", err)
				}
			}
			check()

			// A receipt that was lost is written again with the same member.
			if err := os.Remove(filepath.Join(dir, "receipt.json")); err != nil {
				t.Fatal(err)
			}
			rep, err := move.Verify(context.Background(), move.VerifyOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}),
				BundleDir: dir, Version: "test", Config: cfg})
			if err != nil || !rep.ReceiptWritten {
				t.Fatalf("verify: %+v %v", rep, err)
			}
			check()
		})
	}
}

// TestReleaseAndTheDestinationsTransitKey: release destroys the source's key only when the receipt says the
// destination calls it otherwise.
func TestReleaseAndTheDestinationsTransitKey(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	dst.w.DB.CompleteUpgrade(t)
	s := transittest.New(t)
	f := vaulttest.Transit(t, s, vaulttest.TransitSetup{OrganizationKeys: sourcePrefix})

	// The source's configuration reaches the key service.
	cfg, _, err := config.Load(config.Source{File: src.w.ConfigFile(), Purpose: config.PurposeServe, Environ: src.w.Env(
		"PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS="+s.URL(),
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT="+f.Mount, "PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME="+f.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=token", "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="+f.TokenFile)})
	if err != nil {
		t.Fatal(err)
	}
	// The setting alone: the cell of the test wraps with its local key, and release asks the service only to destroy.
	cfg.Vault.KEK.Transit.OrganizationKeys.Enabled = true

	// moved is an organization with a key in the service, imported by a destination with the prefix.
	moved := func(name string, enabled bool, prefix string) (*orgSet, string, string) {
		t.Helper()
		org := src.organization(t, name)
		key := sourcePrefix + org.ID.String()
		s.Namespace("").CreateKey(f.Mount, key, transittest.KeyOptions{})
		src.w.DB.SuperExecReplica(t, "a key in the service", `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, $2)`, org.ID.String(), key)
		return org, key, importedWith(t, src, dst, org, dst.destinationConfig(t, enabled, prefix))
	}
	release := func(org *orgSet, dir string, destroy bool) (*move.ReleaseReport, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return move.Release(ctx, move.ReleaseOptions{Parts: moveParts(), Target: src.target("source", tenant.Pin{}), BundleDir: dir, ReceiptSHA256: receiptDigest(t, dir),
			Confirm: org.Name, Config: cfg, DestroyTransitKey: destroy})
	}
	kept := func(what string, org *orgSet, key string, before map[string]string) {
		t.Helper()
		if !equalDigests(before, src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())) {
			t.Errorf("%s: a refused release changed the source", what)
		}
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, org.ID.String()); n != 1 {
			t.Errorf("%s: the organization is gone", what)
		}
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.ID.String()); n != 1 {
			t.Errorf("%s: the record of the key is gone", what)
		}
		if !s.Namespace("").HasKey(f.Mount, key) {
			t.Errorf("%s: the key is gone from the service", what)
		}
	}

	org, key, dir := moved("tk-same", true, sourcePrefix)
	wantMember(t, dir, true, key)
	before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
	const same = "the destination names the organization's key the same, so it may be using it; nothing was changed. Release without --destroy-transit-key, and delete the key in the source's key service by hand only after checking that the destination does not use it"
	const unsaid = "the receipt does not say which key the destination uses: release without --destroy-transit-key"
	for what, c := range map[string]struct{ bundle, reason string }{
		"the same name":                    {dir, same},
		"the same name with the key off":   {withMember(t, dir, map[string]any{"organization_keys": false, "name": key}), same},
		"a receipt that does not say":      {withMember(t, dir, nil), unsaid},
		"an empty name":                    {withMember(t, dir, map[string]any{"organization_keys": true, "name": ""}), "the receipt of the bundle is not valid"},
		"no name":                          {withMember(t, dir, map[string]any{"organization_keys": true}), "the receipt of the bundle is not valid"},
		"a name that no key can have":      {withMember(t, dir, map[string]any{"organization_keys": true, "name": "a/b"}), "the receipt of the bundle is not valid"},
		"a name longer than a key's":       {withMember(t, dir, map[string]any{"organization_keys": true, "name": strings.Repeat("a", 91)}), "the receipt of the bundle is not valid"},
		"a member with something else too": {withMember(t, dir, map[string]any{"organization_keys": true, "name": "x", "other": 1}), "the receipt of the bundle is not valid"},
	} {
		s.Reset()
		_, err := release(org, c.bundle, true)
		if err == nil {
			t.Fatalf("%s: release succeeded", what)
		}
		if got := refusal(t, err).Reasons; len(got) != 1 || got[0] != c.reason {
			t.Errorf("%s: refused for %q, want %q", what, got, c.reason)
		}
		kept(what, org, key, before)
		if n := s.Count(transittest.OpKeyDelete); n != 0 {
			t.Errorf("%s: %d requests to delete a key", what, n)
		}
	}
	// Without the flag nothing is asked of the receipt, and the key stays.
	rep, err := release(org, dir, false)
	if err != nil || rep.TransitKey == nil || rep.TransitKey.Destroyed || !s.Namespace("").HasKey(f.Mount, key) {
		t.Fatalf("release without the flag, same name: %+v %v", rep, err)
	}

	old, oldKey, oldDir := moved("tk-old", false, sourcePrefix)
	rep, err = release(old, withMember(t, oldDir, nil), false)
	if err != nil || rep.TransitKey == nil || rep.TransitKey.Destroyed || !s.Namespace("").HasKey(f.Mount, oldKey) {
		t.Fatalf("release without the flag, a receipt that does not say: %+v %v", rep, err)
	}

	other, otherKey, otherDir := moved("tk-other", true, "dst-org-")
	rep, err = release(other, otherDir, true)
	if err != nil || rep.TransitKey == nil || !rep.TransitKey.Destroyed || rep.TransitKey.Name != otherKey {
		t.Fatalf("release with different names: %+v %v", rep, err)
	}
	if s.Namespace("").HasKey(f.Mount, otherKey) {
		t.Error("the key is still in the service")
	}
}
