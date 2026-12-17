//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/move from the code of v0.4 (needs the test database)")

// moveFixtures is where what v0.4 shows is kept (test/fixtures/v0.4/README.md).
const moveFixtures = "../../../test/fixtures/v0.4/move"

func moveFixture(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(moveFixtures, name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the fixture of v0.4:\n%s\nwant:\n%s", name, got, want)
	}
}

// constantManifest is the manifest of a bundle with what changes from one run to the next replaced by
// constants: its times, its digests, the tenant's identifier, the names of the cells and of the key
// versions, the audit hash and the months of usage. The lists of files, their classes and their row
// counts, the ledger of the source up to the last migration of v0.4 and the other fields stay: the rows of the
// later migrations are a documented difference (0021 of sprint 13.1) and are left out.
func constantManifest(t *testing.T, raw []byte) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["created_at"] = "2000-01-01T00:00:00Z"
	m["tenant_id"] = "00000000-0000-7000-8000-000000000000"
	files, _ := m["files"].([]any)
	for _, f := range files {
		f.(map[string]any)["sha256"] = strings.Repeat("0", 64)
	}
	if h, ok := m["audit_head"].(map[string]any); ok {
		h["hash"] = strings.Repeat("0", 64)
	}
	if k, ok := m["data_keys"].(map[string]any); ok {
		if v, ok := k["kek_versions"].([]any); ok {
			for i := range v {
				v[i] = "kek-version"
			}
		}
	}
	if src, ok := m["source"].(map[string]any); ok {
		if ledger, ok := src["schema"].([]any); ok {
			var v04 []any
			for _, r := range ledger {
				if n, _ := r.(map[string]any)["version"].(float64); n <= 20 {
					v04 = append(v04, r)
				}
			}
			src["schema"] = v04
		}
	}
	if u, ok := m["usage"].(map[string]any); ok {
		for k := range u {
			u[k] = "0000-00"
		}
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

// TestMoveOfV04 is T-1394 as sprint 14.3 part A writes it: the inventory of the move has the names and
// classes of test/fixtures/v0.4/move/inventory.txt in that order, and the bundle that the fixture
// tenant of the tests exports has the manifest of test/fixtures/v0.4/move/manifest.json (see
// constantManifest). The fixtures are written from the code of v0.4 with -update and never again.
func TestMoveOfV04(t *testing.T) {
	t.Run("the inventory", func(t *testing.T) {
		var b strings.Builder
		for _, tb := range move.Inventory(moveParts()) {
			b.WriteString(tb.Name + " " + string(tb.Class) + "\n")
		}
		moveFixture(t, "inventory.txt", b.String())
	})

	t.Run("the manifest of the fixture tenant", func(t *testing.T) {
		c := newCell(t)
		tn := c.tenant(t, "v04-fixture")
		dir := c.exportTo(t, tn)
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		moveFixture(t, "manifest.json", constantManifest(t, raw))
	})
}
