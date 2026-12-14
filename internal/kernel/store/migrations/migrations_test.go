package migrations

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// TestEmbeddedMatchesSumFile is T-106.
func TestEmbeddedMatchesSumFile(t *testing.T) {
	ms, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 || ms[0].Name != "init" || ms[0].Version != 1 {
		t.Fatalf("the first migration must be 0001_init: %+v", ms)
	}
	b, err := os.ReadFile("migrations.sum")
	if err != nil {
		t.Fatal(err)
	}
	type line struct{ name, sum string }
	var lines []line
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 2 || len(f[1]) != 64 {
			t.Fatalf("malformed line in migrations.sum: %q", l)
		}
		lines = append(lines, line{f[0], f[1]})
	}
	if len(lines) != len(ms) {
		t.Fatalf("migrations.sum has %d lines, there are %d migrations", len(lines), len(ms))
	}
	for i, m := range ms {
		if lines[i].name != m.ID()+".sql" {
			t.Errorf("line %d names %s, want %s", i+1, lines[i].name, m.ID()+".sql")
		}
		if lines[i].sum != m.Checksum {
			t.Errorf("%s: checksum in migrations.sum is %s, the file has %s", lines[i].name, lines[i].sum, m.Checksum)
		}
	}
}

// TestLedgerOfV04 is T-1397: the kernel's twenty files are the ones of v0.4, byte for byte (their names
// and checksums are the fixture's), migrations.sum says the same, and the gateway owns no migration among them.
func TestLedgerOfV04(t *testing.T) {
	t.Parallel()
	want := sumLines(t, "../../../../test/fixtures/v0.4/migrations.sum")
	if len(want) != 20 {
		t.Fatalf("the fixture has %d lines, want 20", len(want))
	}
	ms, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < len(want) {
		t.Fatalf("the kernel has %d migrations, v0.4 had %d", len(ms), len(want))
	}
	for i, w := range want {
		if got := ms[i].ID() + ".sql"; got != w[0] {
			t.Errorf("migration %d is %s, v0.4 had %s", i+1, got, w[0])
		}
		if ms[i].Checksum != w[1] {
			t.Errorf("%s: checksum %s, v0.4 had %s", w[0], ms[i].Checksum, w[1])
		}
	}
	have := sumLines(t, "migrations.sum")
	if len(have) < len(want) {
		t.Fatalf("migrations.sum has %d lines, v0.4 had %d", len(have), len(want))
	}
	for i, w := range want {
		if have[i] != w {
			t.Errorf("migrations.sum line %d is %v, v0.4 had %v", i+1, have[i], w)
		}
	}
	entries, err := os.ReadDir("../../../modules/llmgateway/migrations/sql")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	// The gateway's first migration is 0023 (sprint 13.2, section 13): none of its files takes a number of v0.4.
	for _, e := range entries {
		if v, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0]); strings.HasSuffix(e.Name(), ".sql") && (err != nil || v <= len(want)) {
			t.Errorf("the gateway's directory holds %s, numbered within the history of v0.4", e.Name())
		}
	}
}

// sumLines reads a migrations.sum file as [name, checksum] pairs.
func sumLines(t *testing.T, path string) [][2]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][2]string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 2 {
			t.Fatalf("%s: malformed line %q", path, l)
		}
		out = append(out, [2]string{f[0], f[1]})
	}
	return out
}

// kernelDir is a kernel file system with the shared history 0001 to 0020 and the given later files.
func kernelDir(later ...string) fstest.MapFS {
	body := &fstest.MapFile{Data: []byte("-- pandokos:compatible-from 1\nSELECT 1;\n")}
	fsys := fstest.MapFS{}
	for v := 1; v <= SharedHistory; v++ {
		fsys[fmt.Sprintf("sql/%04d_h.sql", v)] = body
	}
	for _, n := range later {
		fsys["sql/"+n] = body
	}
	return fsys
}

// TestMergeKernelFileAfterModuleFile is the case of T-1395 that the real kernel directory cannot show: a
// release adds a kernel file above a module's, so the kernel's directory alone has a gap and the merged list
// has none.
func TestMergeKernelFileAfterModuleFile(t *testing.T) {
	t.Parallel()
	mod := fstest.MapFS{"0021_m.sql": {Data: []byte("-- pandokos:compatible-from 1\nSELECT 1;\n")}}
	got, err := merge(kernelDir("0022_k.sql"), []Owner{{Name: "m", FS: mod}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 22 || got[20].Name != "m" || got[21].Name != "k" {
		t.Fatalf("the merged list has %d migrations, the last two %q and %q: want 22, m and k", len(got), got[len(got)-2].Name, got[len(got)-1].Name)
	}
	if _, err := merge(kernelDir("0023_k.sql"), []Owner{{Name: "m", FS: mod}}); err == nil || !strings.Contains(err.Error(), "gap") {
		t.Fatalf("a gap in the merged list: err = %v", err)
	}
	if _, err := merge(kernelDir("0021_k.sql"), []Owner{{Name: "m", FS: mod}}); err == nil || !strings.Contains(err.Error(), "version 21 is used by") {
		t.Fatalf("a version used by a kernel file and a module file: err = %v", err)
	}
	if _, err := merge(kernelDir(), []Owner{{Name: "m", FS: fstest.MapFS{"0020_m.sql": mod["0021_m.sql"]}}}); err == nil || !strings.Contains(err.Error(), "shared history") {
		t.Fatalf("a module file in the shared history: err = %v", err)
	}
}
