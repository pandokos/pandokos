//go:build upgrade

package upgrade

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// The directories of migrations, from the root of a build, of the kernel and of the gateway.
var (
	kernelMigrations  = filepath.Join("internal", "kernel", "store", "migrations", "sql")
	gatewayMigrations = filepath.Join("internal", "modules", "llmgateway", "migrations", "sql")
)

// TestNextBinary is T-1261: the three next-schema builds exist, need the tree's schema version plus one, and the
// header of the probe is what the target wrote: the tree's version for the compatible build, the probe's own
// for the incompatible one, and the module's build holds the probe in the gateway's directory, not in the kernel's.
// The body of the probe is test/upgrade/next/probe.sql.
func TestNextBinary(t *testing.T) {
	root := testutil.RepoRoot(t)
	tree := len(treeMigrations(t))
	probe, err := os.ReadFile(filepath.Join(root, "test", "upgrade", "next", "probe.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if got := instance.NeededSchema(t, instance.Build(t), dbtest.New(t).Env(t)); got != tree {
		t.Fatalf("this tree's binary needs schema %d, its migration files number %d", got, tree)
	}
	for _, c := range []struct {
		name, dir, owner string
		bin              func(testing.TB) instance.Binary
		from             int
	}{
		{"compatible", "next", kernelMigrations, instance.Next, tree},
		{"incompatible", "next-incompatible", kernelMigrations, instance.NextIncompatible, tree + 1},
		{"module", "next-module", gatewayMigrations, instance.NextModule, tree},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := c.bin(t)
			if got := instance.NeededSchema(t, bin, dbtest.New(t).Env(t)); got != tree+1 {
				t.Errorf("the %s build needs schema %d, want %d (the tree's plus one)", c.name, got, tree+1)
			}
			file := filepath.Join(root, "local", c.dir, "src", c.owner, fmt.Sprintf("%04d_next_probe.sql", tree+1))
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("the probe of the %s build: %v", c.name, err)
			}
			header, body, _ := strings.Cut(string(b), "\n")
			if want := fmt.Sprintf("-- pandokos:compatible-from %d", c.from); header != want {
				t.Errorf("the header of the %s probe is %q, want %q", c.name, header, want)
			}
			if body != string(probe) {
				t.Errorf("the body of the %s probe differs from test/upgrade/next/probe.sql", c.name)
			}
		})
	}
}
