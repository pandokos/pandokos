//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/fixture"
)

// provider is the local key provider of the cell's key-encryption key.
func (c *cell) provider(t *testing.T) *vault.LocalProvider {
	t.Helper()
	p, err := vault.NewLocalProvider(secret.New(fixture.ReadTrim(c.w.DB.KEKFile(t))))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// dataKeys parses tables/tenant_data_key.copy of the bundle: version, kek_version and the wrapped key of each row.
type wrappedKey struct {
	version    int32
	kekVersion string
	wrapped    []byte
}

func dataKeys(t *testing.T, dir string) []wrappedKey {
	t.Helper()
	b, err := os.ReadFile(tableFile(dir, "tenant_data_key"))
	if err != nil {
		t.Fatal(err)
	}
	var out []wrappedKey
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if line == "" {
			continue
		}
		var k wrappedKey
		fields := strings.Split(line, "\t")
		for i, f := range fields {
			switch {
			case strings.HasPrefix(f, `\\x`):
				raw, err := hex.DecodeString(strings.TrimPrefix(f, `\\x`))
				if err != nil {
					t.Fatalf("the wrapped key: %v", err)
				}
				k.wrapped = raw
			case i == 2:
				n, err := strconv.Atoi(f)
				if err != nil {
					t.Fatalf("the version %q: %v", f, err)
				}
				k.version = int32(n)
			case i == 3:
				k.kekVersion = f
			}
		}
		out = append(out, k)
	}
	return out
}

func snapshot(t *testing.T, dir string) map[string]string { t.Helper(); return bundleText(t, dir) }

// TestRewrap is T-1302: with two local key-encryption keys, every data key of the bundle unwraps under the
// second after the command (and to the same key as under the first), the manifest names the destination and
// keeps the digest it had, the sealed secrets are checked against their fingerprints; a source configuration
// that holds another key, and a fingerprint that does not match, leave the bundle as it was; a second run
// changes nothing; no key-encryption key is in the bundle or in the report.
func TestRewrap(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	src.w.Inst.Canaries.Add(fixture.ReadTrim(dst.w.DB.KEKFile(t)))
	dst.w.Inst.Canaries.Add(fixture.ReadTrim(src.w.DB.KEKFile(t)))
	tn := src.tenant(t, "rewrap")

	t.Run("a key held by neither source nor destination changes nothing", func(t *testing.T) {
		dir := src.exportTo(t, tn)
		before := snapshot(t, dir)
		third := newCell(t)
		_, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: third.config(t), To: dst.config(t),
			FromCell: "source", ToCell: "destination", BundleDir: dir})
		if err == nil {
			t.Fatal("a re-wrap with the wrong source key succeeded")
		}
		if !reflect.DeepEqual(before, snapshot(t, dir)) {
			t.Error("a refused re-wrap changed the bundle")
		}
	})

	t.Run("a fingerprint that does not match", func(t *testing.T) {
		dir := src.exportTo(t, tn)
		var fp string
		if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT fingerprint FROM pandokos.provider_credential WHERE tenant_id = $1::uuid LIMIT 1`, tn.ID).Scan(&fp); err != nil {
			t.Fatal(err)
		}
		path := tableFile(dir, "provider_credential")
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), fp) {
			t.Fatalf("the fingerprint %s is not in the file", fp)
		}
		tampered := strings.Replace(string(b), fp, strings.Repeat("0", 32), 1)
		if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
			t.Fatal(err)
		}
		// The manifest is made to agree with the file, so that the fingerprint is what is refused.
		m, _, err := move.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		for i := range m.Files {
			if m.Files[i].Table == "provider_credential" {
				m.Files[i].SHA256 = sha256Hex(tampered)
			}
		}
		if _, err := move.WriteManifest(dir, m); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, dir)
		_, err = move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: src.config(t), To: dst.config(t),
			FromCell: "source", ToCell: "destination", BundleDir: dir})
		if err == nil {
			t.Fatal("a bundle whose secrets do not match their fingerprints was re-wrapped")
		}
		if !reflect.DeepEqual(before, snapshot(t, dir)) {
			t.Error("a refused re-wrap changed the bundle")
		}
	})

	dir := src.exportTo(t, tn)
	_, original, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := dataKeys(t, dir)
	if len(before) == 0 {
		t.Fatal("the bundle has no data key")
	}
	rep, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir})
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	if !rep.Changed || rep.DataKeys != len(before) || rep.SecretsChecked == 0 {
		t.Errorf("the report: %+v (%d data keys in the bundle)", rep, len(before))
	}
	after := dataKeys(t, dir)
	if len(after) != len(before) {
		t.Fatalf("%d data keys after, %d before", len(after), len(before))
	}
	for i := range after {
		if after[i].kekVersion != dst.w.DB.KEKVersion(t) {
			t.Errorf("the data key is wrapped under %s, want the destination's %s", after[i].kekVersion, dst.w.DB.KEKVersion(t))
		}
		want, err := src.provider(t).Unwrap(context.Background(), before[i].kekVersion, before[i].wrapped, vault.DataAAD(tn.UUID, before[i].version))
		if err != nil {
			t.Fatalf("the source key does not open the original: %v", err)
		}
		got, err := dst.provider(t).Unwrap(context.Background(), after[i].kekVersion, after[i].wrapped, vault.DataAAD(tn.UUID, after[i].version))
		if err != nil {
			t.Fatalf("the destination's key does not open the re-wrapped key: %v", err)
		}
		if string(got) != string(want) {
			t.Error("the re-wrapped data key is another key")
		}
	}
	m, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sum != rep.ManifestSHA256 || sum == original {
		t.Errorf("digests: report %s, manifest %s, original %s", rep.ManifestSHA256, sum, original)
	}
	if m.DataKeys.SourceSHA256 != original {
		t.Errorf("source_sha256 is %q, want the digest of the manifest as exported (%s)", m.DataKeys.SourceSHA256, original)
	}
	if m.DataKeys.RewrappedFor == nil || m.DataKeys.RewrappedFor.CellName != "destination" || m.DataKeys.RewrappedFor.KEKVersion != dst.w.DB.KEKVersion(t) || m.DataKeys.RewrappedAt == nil {
		t.Errorf("the manifest does not name the destination: %+v", m.DataKeys)
	}
	for _, f := range m.Files {
		if got := sha256Hex(snapshot(t, dir)[f.File]); got != f.SHA256 {
			t.Errorf("%s: the manifest's digest is stale after the re-wrap", f.Table)
		}
	}

	files := snapshot(t, dir)
	again, err := move.Rewrap(context.Background(), move.RewrapOptions{Parts: moveParts(), From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir})
	if err != nil {
		t.Fatalf("the second rewrap: %v", err)
	}
	if again.Changed || again.ManifestSHA256 != sum {
		t.Errorf("a second run changed the bundle: %+v", again)
	}
	if !reflect.DeepEqual(files, snapshot(t, dir)) {
		t.Error("a second run rewrote files")
	}

	out, _ := json.Marshal(rep)
	src.w.Inst.Canaries.Scan(t, "the report and the bundle", append(bundleBytes(files), out)...)
	dst.w.Inst.Canaries.Scan(t, "the report and the bundle (destination canaries)", append(bundleBytes(files), out)...)
	_ = tenant.ID{}
}
