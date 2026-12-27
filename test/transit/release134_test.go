package transit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
)

// manifestDigest is the digest of the bundle's manifest as it is now: what the command before printed.
func manifestDigest(t *testing.T, dir string) string {
	t.Helper()
	_, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// TestReleaseDestroysTheTransitKey is T-1607: release with --destroy-transit-key destroys the key of the organization in
// the source's key service; without it the report names the key and the key exists.
func TestReleaseDestroysTheTransitKey(t *testing.T) {
	target := newDoubleTarget(t)
	var parts []move.Part
	for _, m := range composition.Declared() {
		if part := m.Lifecycle().Move; part.Owner != "" {
			parts = append(parts, part)
		}
	}
	src := newTransitCell(t, target, true)
	src.withOrganizationKeys(t, target)
	dst := newTransitCell(t, target, false)
	dst.w.DB.CompleteUpgrade(t)
	// The destination names the organization's key otherwise: with the source's prefix the release with the flag is
	// refused.
	dst.env = append(dst.env, "PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_PREFIX=other-org-")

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
			srcTarget := move.Target{Conn: store.ConnOptions{Host: src.w.DB.Host, Port: src.w.DB.Port, Database: src.w.DB.Name, User: user,
				Password: secret.New(fixture.ReadTrim(pwFile)), TLSMode: "disable"}, CellName: "source"}
			dstTarget := move.Target{Conn: store.ConnOptions{Host: dst.w.DB.Host, Port: dst.w.DB.Port, Database: dst.w.DB.Name, User: duser,
				Password: secret.New(fixture.ReadTrim(dpwFile)), TLSMode: "disable"}, CellName: "destination"}
			ctx := context.Background()
			if _, err := move.Export(ctx, move.ExportOptions{Parts: parts, Target: srcTarget, Organization: org, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			if _, err := move.Rewrap(ctx, move.RewrapOptions{Parts: parts, From: src.config(t), To: dst.config(t), FromCell: "source", ToCell: "destination", BundleDir: dir, ManifestSHA256: manifestDigest(t, dir)}); err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			imported, err := move.Import(ctx, move.ImportOptions{Parts: parts, Target: dstTarget, BundleDir: dir, ManifestSHA256: manifestDigest(t, dir), Version: "test", Config: dst.config(t)})
			if err != nil {
				t.Fatalf("import: %v", err)
			}
			rep, err := move.Release(ctx, move.ReleaseOptions{Parts: parts, Target: srcTarget, BundleDir: dir, ReceiptSHA256: imported.ReceiptSHA256, Confirm: orgName, Config: src.config(t), DestroyTransitKey: destroy})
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
