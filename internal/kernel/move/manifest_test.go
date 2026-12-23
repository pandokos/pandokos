package move

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestBundleFileDigests is T-1299: checkFiles, which import, verify, re-wrap and release run before anything else,
// refuses a bundle whose table file does not have the digest the manifest gives it, lacks a file of the manifest, or
// holds a file the manifest does not name, in the organization's directory or in a tenant's, or a directory of a
// tenant the manifest does not name. It holds the files to the manifest only: the manifest is held by
// the digest the operator carries (TM-86, TestManifestDigestGiven).
func TestBundleFileDigests(t *testing.T) {
	t.Parallel()
	bundle := func(t *testing.T) (string, *Manifest) {
		t.Helper()
		dir := t.TempDir()
		m := sampleOrganizationManifest()
		m.Organization.Files = append(m.Organization.Files, File{Table: "organization_kek", Class: ClassRecord, File: OrganizationTablePath("organization_kek"), Rows: 2, SHA256: strings.Repeat("b", 64)})
		write := func(files []File) {
			for i, f := range files {
				path := filepath.Join(dir, filepath.FromSlash(f.File))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				body := []byte(strings.Repeat(f.Table+"\trow\n", int(f.Rows)))
				if err := os.WriteFile(path, body, 0o600); err != nil {
					t.Fatal(err)
				}
				files[i].SHA256 = sumHex(body)
			}
		}
		write(m.Organization.Files)
		write(m.Tenants[0].Files)
		return dir, m
	}
	dir, m := bundle(t)
	if err := checkFiles(dir, m); err != nil {
		t.Fatalf("an intact bundle: %v", err)
	}
	t.Run("a file changed", func(t *testing.T) {
		for _, f := range []func(m *Manifest) File{
			func(m *Manifest) File { return m.Organization.Files[1] },
			func(m *Manifest) File { return m.Tenants[0].Files[0] },
		} {
			dir, m := bundle(t)
			path := filepath.Join(dir, filepath.FromSlash(f(m).File))
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			b[0] ^= 1
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := checkFiles(dir, m); err == nil || !strings.Contains(err.Error(), "does not have the digest") {
				t.Errorf("a changed file: %v", err)
			}
		}
	})
	t.Run("a file missing", func(t *testing.T) {
		dir, m := bundle(t)
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(m.Tenants[0].Files[0].File))); err != nil {
			t.Fatal(err)
		}
		if err := checkFiles(dir, m); err == nil {
			t.Error("a missing file was accepted")
		}
	})
	t.Run("a file the manifest does not name", func(t *testing.T) {
		for _, path := range []string{"organization/tables/membership.copy", "tenants/" + tenantSampleID + "/tables/membership.copy"} {
			dir, m := bundle(t)
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(path)), []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := checkFiles(dir, m); err == nil || !strings.Contains(err.Error(), "is not in the manifest") {
				t.Errorf("an extra file %s: %v", path, err)
			}
		}
	})
	t.Run("a tenant the manifest does not name", func(t *testing.T) {
		dir, m := bundle(t)
		if err := os.MkdirAll(filepath.Join(dir, "tenants", orgSampleID, "tables"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := checkFiles(dir, m); err == nil || !strings.Contains(err.Error(), "is not in the manifest") {
			t.Errorf("a directory of another tenant: %v", err)
		}
	})
}

// FuzzReadManifest is T-1298: ReadManifest never panics, and a manifest it accepts is written back by
// WriteManifest and read again equal.
func FuzzReadManifest(f *testing.F) {
	b, _ := json.Marshal(sampleOrganizationManifest())
	valid := string(b)
	f.Add(valid)
	f.Add("{}")
	f.Add(`{"format":"pandokos-tenant-move","version":1,"files":[{"file":"../x"}]}`)
	f.Add(`{"format":"pandokos-organization-move","version":1,"tenants":[{"files":[{"file":"../x"}]}]}`)
	f.Add("")
	f.Fuzz(func(t *testing.T, text string) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(text), 0o600); err != nil {
			t.Skip()
		}
		m, _, err := ReadManifest(dir)
		if err != nil {
			if text == valid {
				t.Fatalf("the valid manifest is refused: %v", err)
			}
			return
		}
		out := t.TempDir()
		if _, err := WriteManifest(out, m); err != nil {
			t.Fatalf("an accepted manifest cannot be written: %v", err)
		}
		again, _, err := ReadManifest(out)
		if err != nil {
			t.Fatalf("what was written is refused: %v", err)
		}
		if !reflect.DeepEqual(m, again) {
			t.Errorf("round trip changed the manifest:\n%+v\n%+v", m, again)
		}
		files := append([]File(nil), m.Organization.Files...)
		for _, tf := range m.Tenants {
			files = append(files, tf.Files...)
		}
		for _, f := range files {
			if filepath.IsAbs(f.File) || strings.Contains(f.File, "..") {
				t.Errorf("an accepted path leaves the bundle: %q", f.File)
			}
		}
	})
}

// TestManifestMatchesInventories is T-1594's second half: checkInventory, which import runs, accepts a manifest whose
// files are exactly those of the organization's inventory and of the tenants', with their classes, and refuses a file
// missing, a file the inventories do not move and a class that differs.
func TestManifestMatchesInventories(t *testing.T) {
	t.Parallel()
	filesOf := func(inventory []Table, pathOf func(string) string) []File {
		files := []File{}
		for _, tb := range inventory {
			if movesTable(tb) {
				files = append(files, File{Table: tb.Name, Class: tb.Class, File: pathOf(tb.Name), SHA256: strings.Repeat("a", 64)})
			}
		}
		return files
	}
	manifest := func() *Manifest {
		m := sampleOrganizationManifest()
		m.Organization.Files = filesOf(OrganizationInventory(nil), OrganizationTablePath)
		m.Tenants[0].Files = filesOf(Inventory(nil), func(table string) string { return TenantTablePath(tenantSampleID, table) })
		return m
	}
	if err := manifest().checkInventory(nil); err != nil {
		t.Fatalf("a manifest of the inventories: %v", err)
	}
	for name, f := range map[string]func(m *Manifest){
		"an organization file missing": func(m *Manifest) { m.Organization.Files = m.Organization.Files[1:] },
		"a tenant file missing":        func(m *Manifest) { m.Tenants[0].Files = m.Tenants[0].Files[1:] },
		"a file that is not moved": func(m *Manifest) {
			m.Tenants[0].Files = append(m.Tenants[0].Files, File{Table: "idempotency_key", Class: ClassRecord, File: TenantTablePath(tenantSampleID, "idempotency_key"), SHA256: strings.Repeat("a", 64)})
		},
		"another class": func(m *Manifest) { m.Organization.Files[0].Class = ClassState },
	} {
		m := manifest()
		f(m)
		if err := m.checkInventory(nil); err == nil {
			t.Errorf("%s: the manifest was accepted", name)
		}
	}
}
