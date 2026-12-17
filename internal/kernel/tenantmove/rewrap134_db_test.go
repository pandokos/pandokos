//go:build sprint134

package tenantmove_test

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/fixture"
)

// copyRows is the rows of a table file of the bundle, split in columns.
func copyRows(t *testing.T, dir, rel string) [][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if line != "" {
			out = append(out, strings.Split(line, "\t"))
		}
	}
	return out
}

// hexOf is the bytes of the column of a COPY row that is a bytea in the text form, or nil.
func hexOf(t *testing.T, f string) []byte {
	t.Helper()
	if !strings.HasPrefix(f, `\\x`) {
		return nil
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(f, `\\x`))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (c *cell) localProvider(t *testing.T) vault.KeyProvider {
	t.Helper()
	p, err := vault.NewLocalProvider(secret.New(fixture.ReadTrim(c.w.DB.KEKFile(t))))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (c *cell) activeKEK(t *testing.T) string {
	t.Helper()
	var v string
	c.w.DB.QueryRow(t, `SELECT id FROM pandokos.kek_version WHERE state = 'active'`, &v)
	return v
}

func (c *cell) rewrapOrganization(t *testing.T, from *cell, dir string) (*tenantmove.RewrapReport, error) {
	t.Helper()
	return tenantmove.Rewrap(context.Background(), tenantmove.RewrapOptions{Parts: moveParts(), From: from.config(t), To: c.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir})
}

// TestOrganizationRewrap is T-1597: the organization keys cross from one local key to another; the versions and the
// states are kept, a retired version is not touched, kek_version is relabelled in both tables, the data keys and
// the sealed secrets cross byte for byte, a second run changes nothing and the source's digest is kept.
func TestOrganizationRewrap(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "rw-a", "rw-b")
	src.w.DB.SuperExecReplica(t, "a retired version", `INSERT INTO pandokos.organization_kek (organization_id, version, state, retired_at) VALUES ($1::uuid, 2, 'retired', now())`, org.ID.String())
	dir := src.exportOrganization(t, org)
	m0, exported, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	kekFile := "organization/tables/organization_kek.copy"
	keys0 := copyRows(t, dir, kekFile)
	var dataFiles []string
	datas := map[string][][]string{}
	for _, tf := range m0.Tenants {
		f := "tenants/" + tf.TenantID + "/tables/tenant_data_key.copy"
		dataFiles = append(dataFiles, f)
		datas[f] = copyRows(t, dir, f)
	}

	rep, err := dst.rewrapOrganization(t, src, dir)
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	if !rep.Changed || rep.DataKeys == 0 || rep.SecretsChecked < 0 {
		t.Errorf("the report: %+v", rep)
	}
	m, _, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := dst.activeKEK(t)
	if m.Keys.RewrappedFor == nil || m.Keys.RewrappedFor.CellName != "destination" || m.Keys.RewrappedFor.KEKVersion != want || m.Keys.RewrappedAt == nil {
		t.Errorf("the manifest says it is re-wrapped for %+v at %v, want the destination at %s", m.Keys.RewrappedFor, m.Keys.RewrappedAt, want)
	}
	if m.Keys.SourceSHA256 != exported {
		t.Errorf("the source digest is %q, want the digest of the manifest as exported %s", m.Keys.SourceSHA256, exported)
	}

	dp := dst.localProvider(t)
	keys1 := copyRows(t, dir, kekFile)
	if len(keys1) != len(keys0) {
		t.Fatalf("%d rows of organization keys after the re-wrap, %d before", len(keys1), len(keys0))
	}
	for i, row := range keys1 {
		before := keys0[i]
		version, _ := strconv.Atoi(row[1])
		if row[0] != before[0] || row[1] != before[1] || row[2] != before[2] || row[5] != before[5] || row[6] != before[6] {
			t.Errorf("version %d: the organization, the version, the state or the times changed: %v -> %v", version, before, row)
		}
		if row[2] == "retired" {
			if strings.Join(row, "\t") != strings.Join(before, "\t") {
				t.Errorf("the retired version %d was touched: %v -> %v", version, before, row)
			}
			continue
		}
		if row[3] != want || row[3] == before[3] {
			t.Errorf("version %d is under %s, want the destination's %s", version, row[3], want)
		}
		if _, err := dp.Unwrap(context.Background(), row[3], hexOf(t, row[4]), vault.OrganizationKeyAAD(org.ID, int32(version))); err != nil {
			t.Errorf("the destination's provider does not open version %d: %v", version, err)
		}
	}
	for _, f := range dataFiles {
		before, after := datas[f], copyRows(t, dir, f)
		if len(before) != len(after) || len(after) == 0 {
			t.Fatalf("%s: %d rows before, %d after", f, len(before), len(after))
		}
		for i := range after {
			for j := range after[i] {
				if j == 3 {
					if after[i][j] != want {
						t.Errorf("%s: a data key is under %s, want %s", f, after[i][j], want)
					}
				} else if after[i][j] != before[i][j] {
					t.Errorf("%s: column %d of row %d changed: the data key crosses byte for byte", f, j, i)
				}
			}
		}
	}

	sum1, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	again, err := dst.rewrapOrganization(t, src, dir)
	if err != nil || again.Changed {
		t.Errorf("a second run: %+v, %v, want no change", again, err)
	}
	sum2, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if string(sum1) != string(sum2) {
		t.Error("a second run changed the manifest")
	}
}

// TestOrganizationRewrapRefusals is part of T-1597: a bundle with a data key that is not in the organization form is
// not trusted, and a bundle that is not the source's cannot be opened.
func TestOrganizationRewrapRefusals(t *testing.T) {
	src, dst, stranger := newCell(t), newCell(t), newCell(t)
	org := src.organization(t, "rw-bad")
	dir := src.exportOrganization(t, org)
	m, _, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stranger.rewrapOrganization(t, dst, copyDir(t, dir)); err == nil {
		t.Error("a re-wrap with a source configuration that is not the cell's key succeeded")
	}
	bad := copyDir(t, dir)
	f := filepath.Join(bad, "tenants", m.Tenants[0].TenantID, "tables", "tenant_data_key.copy")
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(strings.Replace(string(b), `\\x03`, `\\x02`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.rewrapOrganization(t, src, bad); err == nil {
		t.Error("a data key in a form of v0.4 was re-wrapped")
	}
}
