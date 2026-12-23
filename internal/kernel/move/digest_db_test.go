package move_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// alterOrganization changes the display of the organization's row in the bundle and makes the manifest agree with it: what
// whoever can write the bundle can do.
func alterOrganization(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(move.OrganizationTablePath("organization")))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	altered := strings.Replace(string(b), m.OrganizationName, m.OrganizationName+"x", 1)
	if altered == string(b) {
		t.Fatalf("%s does not hold the name of the organization", path)
	}
	if err := os.WriteFile(path, []byte(altered), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(altered))
	for i := range m.Organization.Files {
		if m.Organization.Files[i].Table == "organization" {
			m.Organization.Files[i].SHA256 = hex.EncodeToString(sum[:])
		}
	}
	if _, err := move.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

// TestManifestDigestGiven (F-42, F-30): rewrap and import take the digest that the command before printed, and refuse a
// bundle whose files and manifest were changed together, before a key or a database is opened; without a digest
// neither runs. A bundle that is re-wrapped again is named by the digest of the last rewrap.
func TestManifestDigestGiven(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "dg-a")
	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	exported := manifestDigest(t, dir)
	refused := func(what string, err error) {
		t.Helper()
		var r *move.Refusal
		if !errors.As(err, &r) || !strings.Contains(joined(r), "digest") {
			t.Errorf("%s: %v, want a refusal that names the digest", what, err)
		}
	}
	// No configuration and an address where nothing listens: a refusal that comes first needs neither.
	nowhere := move.Target{Conn: store.ConnOptions{Host: "127.0.0.1", Port: 1, Database: "none", User: "none", TLSMode: "disable"}, CellName: "destination"}
	ctx := context.Background()

	altered := copyDir(t, dir)
	alterOrganization(t, altered)
	before := bundleText(t, altered)
	_, err := move.Rewrap(ctx, move.RewrapOptions{Parts: moveParts(), ToCell: "destination", BundleDir: altered, ManifestSHA256: exported})
	refused("the re-wrap of an altered bundle", err)
	if _, err := move.Rewrap(ctx, move.RewrapOptions{Parts: moveParts(), ToCell: "destination", BundleDir: altered}); err == nil {
		t.Error("the re-wrap without a digest was accepted")
	}
	after := bundleText(t, altered)
	for name, text := range before {
		if after[name] != text {
			t.Errorf("a refused re-wrap changed %s", name)
		}
	}

	rep, err := dst.rewrapOrganization(t, src, dir)
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	_, err = move.Rewrap(ctx, move.RewrapOptions{Parts: moveParts(), From: src.config(t), To: dst.config(t), FromCell: "source", ToCell: "destination",
		BundleDir: dir, ManifestSHA256: exported})
	refused("a second re-wrap with the digest of the export", err)
	again, err := move.Rewrap(ctx, move.RewrapOptions{Parts: moveParts(), From: src.config(t), To: dst.config(t), FromCell: "source", ToCell: "destination",
		BundleDir: dir, ManifestSHA256: rep.ManifestSHA256})
	if err != nil || again.Changed || again.ManifestSHA256 != rep.ManifestSHA256 {
		t.Errorf("a second re-wrap with the digest of the first: %+v %v", again, err)
	}

	altered = copyDir(t, dir)
	alterOrganization(t, altered)
	for what, o := range map[string]move.ImportOptions{
		"the import of an altered bundle":            {BundleDir: altered, ManifestSHA256: rep.ManifestSHA256},
		"the import with the digest of the export":   {BundleDir: dir, ManifestSHA256: exported},
		"the import with a digest of something else": {BundleDir: dir, ManifestSHA256: strings.Repeat("0", 64)},
	} {
		o.Parts, o.Target, o.Version = moveParts(), nowhere, "test"
		_, err := move.Import(ctx, o)
		refused(what, err)
	}
	if _, err := move.Import(ctx, move.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: altered, Version: "test"}); err == nil {
		t.Error("the import without a digest was accepted")
	}
	if n := dst.rowsOf(t, org); n != 0 {
		t.Errorf("the refused imports left %d rows", n)
	}
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Errorf("the import with the digest of the re-wrap: %v", err)
	}
}

// TestFileReplacedDuringImport (F-42): the bytes that are copied are the ones the manifest names. A file replaced after the
// first check of the bundle, while the import runs, is refused and nothing is left.
func TestFileReplacedDuringImport(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "rp-a")
	dst.w.DB.CompleteUpgrade(t)
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	m, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The wrapped keys are the columns that the comparison with the bundle leaves out: nothing else notices them.
	path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(m.Tenants[0].TenantID, "tenant_data_key")))
	replaced := false
	_, err = move.Import(context.Background(), move.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir,
		ManifestSHA256: sum, Version: "test", Hooks: &move.Hooks{AfterTable: func(string) error {
			if replaced {
				return nil
			}
			replaced = true
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fields := strings.Split(string(b), "\t")
			last := "0"
			if strings.HasSuffix(fields[4], "0") {
				last = "1"
			}
			fields[4] = fields[4][:len(fields[4])-1] + last
			return os.WriteFile(path, []byte(strings.Join(fields, "\t")), 0o600)
		}}})
	if err == nil || !strings.Contains(err.Error(), "does not have the digest") {
		t.Errorf("the import of a bundle with a file replaced meanwhile: %v", err)
	}
	if n := dst.rowsOf(t, org); n != 0 {
		t.Errorf("the refused import left %d rows", n)
	}
}
