//go:build compose && sprint134

package compose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// TestBridgeRoutesTwoOrganizations is T-R148: the unit a bridge routes is the organization. hosts.map of the
// reference maps an inference host and an administration host for each of two organizations, one that lives in a pool
// cell and one in a silo cell, each pair to the backend of its cell; the pinned HAProxy reads the map and routes
// every host of it (the whole of TestBridgeEdgeConfig runs on the same files).
func TestBridgeRoutesTwoOrganizations(t *testing.T) {
	bridge := filepath.Join(testutil.RepoRoot(t), "deploy", "compose", "bridge")
	text, err := os.ReadFile(filepath.Join(bridge, "hosts.map"))
	if err != nil {
		t.Fatal(err)
	}
	cells := map[string]map[string]string{} // organization -> "inference" or "admin" -> backend
	for _, line := range strings.Split(string(text), "\n") {
		f := strings.Fields(strings.SplitN(line, "#", 2)[0])
		if len(f) != 2 {
			continue
		}
		label, rest, _ := strings.Cut(f[0], ".")
		kind := "inference"
		if after, ok := strings.CutPrefix(rest, "admin."); ok {
			kind, rest = "admin", after
		}
		if rest == "" {
			continue
		}
		if cells[label] == nil {
			cells[label] = map[string]string{}
		}
		cells[label][kind] = f[1]
	}
	var pool, silo []string
	for org, c := range cells {
		if c["inference"] == "" || c["admin"] == "" || c["inference"] != c["admin"] {
			t.Errorf("the organization %s has no inference host and administration host that go to one cell: %v", org, c)
			continue
		}
		if c["inference"] == "pool" {
			pool = append(pool, org)
		} else if strings.HasPrefix(c["inference"], "silo-") {
			silo = append(silo, org)
		}
	}
	if len(pool) == 0 || len(silo) == 0 {
		t.Fatalf("hosts.map routes %d organizations of a pool cell and %d of a silo cell, want at least one of each: %v", len(pool), len(silo), cells)
	}
	if !strings.Contains(strings.ToLower(string(text)), "organization") {
		t.Error("hosts.map does not say that the unit it maps is the organization")
	}
	t.Run("the pinned HAProxy reads the map and routes", TestBridgeEdgeConfig)
}
