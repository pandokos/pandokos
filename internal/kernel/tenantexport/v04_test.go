package tenantexport_test

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/tenant-export from the code of v0.4")

var createdAt = regexp.MustCompile(`"created_at": "[^"]*"`)

// TestTenantExportOfV04 is T-1392 as sprint 14.3 part A writes it: over the fake of the writer tests
// and a fixed clock, the manifest (its created_at replaced by a constant) and every file of the
// export equal test/fixtures/v0.4/tenant-export, and nothing else is written. The fixtures are
// written from the code of v0.4 with -update and never again.
func TestTenantExportOfV04(t *testing.T) {
	const fixtures = "../../../test/fixtures/v0.4/tenant-export"
	f := newFakeAPI(t)
	dir := filepath.Join(t.TempDir(), "export")
	if _, err := export(t, f, dir, fixedNow.AddDate(0, 0, -70)); err != nil {
		t.Fatal(err)
	}
	read := func(root string) map[string]string {
		t.Helper()
		out := map[string]string{}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("the fixtures are missing (run with -update on the code of v0.4): %v", err)
		}
		for _, e := range entries {
			b, err := os.ReadFile(filepath.Join(root, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = string(b)
		}
		return out
	}
	got := read(dir)
	got["manifest.json"] = createdAt.ReplaceAllString(got["manifest.json"], `"created_at": "`+time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)+`"`)
	if *update {
		if err := os.RemoveAll(fixtures); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(fixtures, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, content := range got {
			if err := os.WriteFile(filepath.Join(fixtures, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := read(fixtures)
	for name, content := range want {
		g, ok := got[name]
		switch {
		case !ok:
			t.Errorf("%s is no longer written", name)
		case g != content:
			t.Errorf("%s differs from the fixture of v0.4:\n%s\nwant:\n%s", name, g, content)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is written and is not in the fixtures", name)
		}
	}
}
