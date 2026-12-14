//go:build upgrade

package upgrade

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/ownership"
	"github.com/pandokos/pandokos/test/testutil"
)

// crossing is the schema step of the upgrade under test: from the schema the previous release needs to
// the schema this tree needs, and the migrations in between. Nothing here is a constant of one
// release pair: with a patch release, or a minor without a migration, Crossed is empty.
type crossing struct {
	Previous int      // the schema version the previous binary needs
	This     int      // the schema version this tree needs
	Crossed  []string // the ids ("0017_events") of the migrations after Previous up to This, in order
}

// None is true when the previous release and this tree have the same schema.
func (c crossing) None() bool { return len(c.Crossed) == 0 }

// Rolls is true when the previous release reads the compatibility header (migration 0018, sprint 8.2) and every
// migration the upgrade crosses declares that it allows that release: such an upgrade is the rolling one, and the
// previous binary keeps serving on the new schema. headers reads the first line of a migration.
func (c crossing) Rolls(headers func(id string) int) bool {
	if c.Previous < 18 {
		return false
	}
	for _, id := range c.Crossed {
		if k := headers(id); k == 0 || k > c.Previous {
			return false
		}
	}
	return true
}

// Crosses is true when the migration with this id is one of those the upgrade applies.
func (c crossing) Crosses(id string) bool { return slices.Contains(c.Crossed, id) }

// String names the step for messages.
func (c crossing) String() string {
	if c.None() {
		return "schema " + strconv.Itoa(c.Previous) + " (no migration crossed)"
	}
	return "schema " + strconv.Itoa(c.Previous) + " to " + strconv.Itoa(c.This) + " (" + strings.Join(c.Crossed, ", ") + ")"
}

// migrationDirs is the directories of migration files of this tree, the kernel's and each module's.
func migrationDirs(tb testing.TB) []string {
	tb.Helper()
	root := testutil.RepoRoot(tb)
	rel, err := ownership.MigrationDirs(root)
	if err != nil {
		tb.Fatal(err)
	}
	var dirs []string
	for _, d := range rel {
		dirs = append(dirs, filepath.Join(root, filepath.FromSlash(d)))
	}
	return dirs
}

// treeMigrations is the ids of the migrations of this tree, in order of version, read from the migration
// files of every owner (0017_events.sql is the migration 0017_events, version 17).
func treeMigrations(tb testing.TB) []string {
	tb.Helper()
	var ids []string
	for _, dir := range migrationDirs(tb) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			tb.Fatal(err)
		}
		for _, e := range entries {
			if id, ok := strings.CutSuffix(e.Name(), ".sql"); ok {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// migrationVersion is the version of a migration id: its leading number.
func migrationVersion(tb testing.TB, id string) int {
	tb.Helper()
	n, _, _ := strings.Cut(id, "_")
	v, err := strconv.Atoi(n)
	if err != nil {
		tb.Fatalf("the migration %q has no version number", id)
	}
	return v
}

// neededVersion is the schema version a binary says it needs (see instance.NeededSchema).
func neededVersion(tb testing.TB, bin instance.Binary) int {
	tb.Helper()
	return instance.NeededSchema(tb, bin, dbtest.New(tb).Env(tb)) // an empty database
}

// schemaCrossing derives the crossing of the upgrade from the previous binary to this tree: the
// previous version from the previous binary, this version from the migration files of the tree, and the
// migrations crossed from the names of the files.
func schemaCrossing(tb testing.TB) crossing {
	tb.Helper()
	ids := treeMigrations(tb)
	if len(ids) == 0 {
		tb.Fatal("this tree has no migrations")
	}
	c := crossing{Previous: neededVersion(tb, instance.Previous(tb)), This: migrationVersion(tb, ids[len(ids)-1])}
	if c.This != len(ids) {
		tb.Fatalf("this tree has %d migrations and the newest is version %d: versions are not 1..N", len(ids), c.This)
	}
	if c.Previous > c.This {
		tb.Fatalf("the previous release needs schema %d, newer than this tree's %d", c.Previous, c.This)
	}
	for _, id := range ids {
		if migrationVersion(tb, id) > c.Previous {
			c.Crossed = append(c.Crossed, id)
		}
	}
	return c
}
