// Package migrations holds the schema migrations of Pandokos, embedded in the binary.
package migrations

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
)

//go:embed sql/*.sql
var files embed.FS

// Load returns the kernel's embedded migrations, in order. It is the kernel's alone: a release may number a
// kernel file above a module's, so the list can have gaps, and the schema of a binary is Merge.
func Load() ([]migrate.Migration, error) { return migrate.Read(files, "sql") }

// SharedHistory is the number of the last migration of the shared history: the files 0001 to 0020 that every
// installation has applied. A module file is numbered above it.
const SharedHistory = 20

// Owner is a module's migrations for Merge: its name and its files at the root of the file system.
type Owner struct {
	Name string
	FS   fs.FS // nil when the module has no migration
}

// Merge returns the kernel's migrations and each owner's as one list by version (sprint 14.3, section
// 5.12). The ledger is one sequence: the number in a file name is the schema version, whichever directory
// the file is in. It refuses a module file numbered like the shared history or lower, then a version used
// twice (naming both files) and a gap in the merged list. An owner with no migration files adds nothing.
func Merge(owners []Owner) ([]migrate.Migration, error) { return merge(files, owners) }

// merge is Merge over the kernel's files in kernelFS, in its directory sql.
func merge(kernelFS fs.FS, owners []Owner) ([]migrate.Migration, error) {
	type file struct {
		m     migrate.Migration
		owner string
	}
	kernel, err := migrate.Read(kernelFS, "sql")
	if err != nil {
		return nil, err
	}
	all := make([]file, 0, len(kernel))
	for _, m := range kernel {
		all = append(all, file{m, "kernel"})
	}
	for _, o := range owners {
		if o.FS == nil {
			continue
		}
		list, err := migrate.Read(o.FS, ".")
		if err != nil {
			return nil, fmt.Errorf("module: %q: %w", o.Name, err)
		}
		for _, m := range list {
			if m.Version <= SharedHistory {
				return nil, fmt.Errorf("module: %q: migration file %s.sql is numbered %d: the numbers up to %d belong to the shared history", o.Name, m.ID(), m.Version, SharedHistory)
			}
			all = append(all, file{m, o.Name})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].m.Version < all[j].m.Version })
	out := make([]migrate.Migration, 0, len(all))
	for i, f := range all {
		if i > 0 && f.m.Version == all[i-1].m.Version {
			p := all[i-1]
			return nil, fmt.Errorf("module: version %d is used by %s.sql of module %q and by %s.sql of module %q", f.m.Version, p.m.ID(), p.owner, f.m.ID(), f.owner)
		}
		if f.m.Version != i+1 {
			return nil, fmt.Errorf("module: %q: gap in the versions: %s.sql follows version %d", f.owner, f.m.ID(), i)
		}
		out = append(out, f.m)
	}
	return out, nil
}
