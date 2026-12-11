package migrations

import (
	"os"
	"strings"
	"testing"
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
// and checksums are the fixture's), migrations.sum says the same, and the gateway owns no migration.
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
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			t.Errorf("the gateway's directory holds %s: the gateway has no migration of its own in this sprint", e.Name())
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
