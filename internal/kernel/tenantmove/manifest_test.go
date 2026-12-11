package tenantmove

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sampleManifest() *Manifest {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return &Manifest{
		Format: ManifestFormat, Version: ManifestVersion,
		TenantID: "01a24268-d6f1-71d6-a088-33ad3ed67193", TenantName: "acme",
		CreatedAt: at,
		Source: Source{CellName: "pool", PandokosVersion: "0.8.0",
			Schema: []LedgerRow{{Version: 18, Name: "0018_x", Checksum: strings.Repeat("a", 64)}}},
		Files: []File{
			{Table: "tenant", Class: ClassRecord, File: "tables/tenant.copy", Rows: 1, SHA256: strings.Repeat("b", 64)},
			{Table: "usage_record", Class: ClassRecord, File: "tables/usage_record.copy", Rows: 3, SHA256: strings.Repeat("c", 64)},
		},
		AuditHead: AuditHead{Seq: 7, Hash: strings.Repeat("d", 64), AnchorSeq: 1},
		DataKeys:  DataKeys{Provider: "local", KEKVersions: []string{"local-0123456789abcdef"}},
		Usage:     UsageRange{FirstMonth: "2026-09", LastMonth: "2026-11"},
	}
}

// write writes the manifest text as the file of a bundle directory and returns the directory.
func write(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// edited returns the sample manifest as a JSON object that f has changed.
func edited(t *testing.T, f func(m map[string]any)) string {
	t.Helper()
	b, err := json.Marshal(sampleManifest())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestManifest is T-1297: a manifest written reads back equal, with the digest of the file it wrote; an
// unknown format, an unknown version, an unknown field, a digest that is not 64 hex digits and a path that
// leaves the bundle are refused.
func TestManifest(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		dir := t.TempDir()
		want := sampleManifest()
		sum, err := WriteManifest(dir, want)
		if err != nil {
			t.Fatalf("WriteManifest: %v", err)
		}
		info, err := os.Stat(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", info.Mode().Perm())
		}
		got, sum2, err := ReadManifest(dir)
		if err != nil {
			t.Fatalf("ReadManifest: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("read back %+v, want %+v", got, want)
		}
		if sum != sum2 || len(sum) != 64 {
			t.Errorf("digests %q and %q: want the same 64 hex digits", sum, sum2)
		}
	})

	refused := map[string]func(m map[string]any){
		"another format":              func(m map[string]any) { m["format"] = "something-else" },
		"another version":             func(m map[string]any) { m["version"] = 2 },
		"version zero":                func(m map[string]any) { m["version"] = 0 },
		"an unknown field":            func(m map[string]any) { m["extra"] = true },
		"an unknown member":           func(m map[string]any) { m["audit_head"].(map[string]any)["extra"] = 1 },
		"a short digest":              func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["sha256"] = "abc" },
		"a non-hex digest":            func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["sha256"] = strings.Repeat("z", 64) },
		"an absolute path":            func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["file"] = "/etc/passwd" },
		"a path out":                  func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["file"] = "../tables/tenant.copy" },
		"a path out, nested":          func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["file"] = "tables/../../x" },
		"a path off tables":           func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["file"] = "manifest.json" },
		"an unknown class":            func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["class"] = "other" },
		"a negative count":            func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["rows"] = -1 },
		"no tenant ID":                func(m map[string]any) { m["tenant_id"] = "" },
		"a tenant ID that is not one": func(m map[string]any) { m["tenant_id"] = "acme" },
		"a month that is not one":     func(m map[string]any) { m["usage"].(map[string]any)["first_month"] = "2026-13" },
		"a table twice": func(m map[string]any) {
			f := m["files"].([]any)
			m["files"] = append(f, f[0])
		},
	}
	for name, f := range refused {
		t.Run("refuses "+name, func(t *testing.T) {
			if _, _, err := ReadManifest(write(t, edited(t, f))); err == nil {
				t.Error("the manifest was accepted")
			}
		})
	}
	for name, text := range map[string]string{"empty": "", "not JSON": "{", "trailing data": edited(t, func(map[string]any) {}) + "{}"} {
		t.Run("refuses "+name, func(t *testing.T) {
			if _, _, err := ReadManifest(write(t, text)); err == nil {
				t.Error("the manifest was accepted")
			}
		})
	}
	t.Run("no file", func(t *testing.T) {
		if _, _, err := ReadManifest(t.TempDir()); err == nil {
			t.Error("a directory without manifest.json was accepted")
		}
	})
	t.Run("the digest is of the bytes of the file", func(t *testing.T) {
		text := edited(t, func(map[string]any) {})
		_, a, err := ReadManifest(write(t, text))
		if err != nil {
			t.Fatal(err)
		}
		_, b, err := ReadManifest(write(t, text+"\n"))
		if err != nil {
			t.Skip("trailing newline refused")
		}
		if a == b {
			t.Error("two different files have the same digest")
		}
	})
}

// TestBundleFileDigests is the proof of TM-86 that the threat model review of December 2026 added: checkFiles,
// which import, verify, re-wrap and release run before anything else, refuses a bundle whose table file does not
// have the digest the manifest gives it, lacks a file of the manifest, or holds a file the manifest does not
// name. It holds the files to the manifest only: the manifest itself is not authenticated (TM-86).
func TestBundleFileDigests(t *testing.T) {
	t.Parallel()
	bundle := func(t *testing.T) (string, *Manifest) {
		t.Helper()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, tablesDir), 0o700); err != nil {
			t.Fatal(err)
		}
		m := sampleManifest()
		for i, f := range m.Files {
			body := []byte(strings.Repeat(f.Table+"\trow\n", int(f.Rows)))
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.File)), body, 0o600); err != nil {
				t.Fatal(err)
			}
			m.Files[i].SHA256 = sumHex(body)
		}
		return dir, m
	}
	dir, m := bundle(t)
	if err := checkFiles(dir, m); err != nil {
		t.Fatalf("an intact bundle: %v", err)
	}
	t.Run("a file changed", func(t *testing.T) {
		dir, m := bundle(t)
		path := filepath.Join(dir, "tables", "usage_record.copy")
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
	})
	t.Run("a file missing", func(t *testing.T) {
		dir, m := bundle(t)
		if err := os.Remove(filepath.Join(dir, "tables", "tenant.copy")); err != nil {
			t.Fatal(err)
		}
		if err := checkFiles(dir, m); err == nil {
			t.Error("a missing file was accepted")
		}
	})
	t.Run("a file the manifest does not name", func(t *testing.T) {
		dir, m := bundle(t)
		if err := os.WriteFile(filepath.Join(dir, "tables", "membership.copy"), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkFiles(dir, m); err == nil || !strings.Contains(err.Error(), "is not in the manifest") {
			t.Errorf("an extra file: %v", err)
		}
	})
}

// FuzzReadManifest is T-1298: ReadManifest never panics, and a manifest it accepts is written back by
// WriteManifest and read again equal.
func FuzzReadManifest(f *testing.F) {
	b, _ := json.Marshal(sampleManifest())
	valid := string(b)
	f.Add(valid)
	f.Add("{}")
	f.Add(`{"format":"pandokos-tenant-move","version":1,"files":[{"file":"../x"}]}`)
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
		for _, f := range m.Files {
			if filepath.IsAbs(f.File) || strings.Contains(f.File, "..") {
				t.Errorf("an accepted path leaves the bundle: %q", f.File)
			}
		}
	})
}
