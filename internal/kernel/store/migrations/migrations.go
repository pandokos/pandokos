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

// Load returns the embedded migrations, in order.
func Load() ([]migrate.Migration, error) { return migrate.Load(files, "sql") }

// Owner is a module's migrations for Merge: its name and its files at the root of the file system.
type Owner struct {
	Name string
	FS   fs.FS // nil when the module has no migration
}

// Merge returns the kernel's migrations and each owner's as one list by version (sprint 14.3, section
// 5.12). The ledger is one sequence: the number in a file name is the schema version, whichever directory
// the file is in. It refuses a version used twice (naming both files), a gap, and a module file numbered like
// a file of the kernel's shared history or lower. An owner with no migration files adds nothing.
func Merge(owners []Owner) ([]migrate.Migration, error) {
	kernel, err := Load()
	if err != nil {
		return nil, err
	}
	type file struct {
		m     migrate.Migration
		owner string
	}
	var files []file
	for _, o := range owners {
		if o.FS == nil {
			continue
		}
		list, err := migrate.Read(o.FS, ".")
		if err != nil {
			return nil, fmt.Errorf("module: %q: %w", o.Name, err)
		}
		for _, m := range list {
			if m.Version <= len(kernel) {
				return nil, fmt.Errorf("module: %q: migration file %s.sql is numbered %d: the numbers up to %d belong to the shared history", o.Name, m.ID(), m.Version, len(kernel))
			}
			files = append(files, file{m, o.Name})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].m.Version < files[j].m.Version })
	out := kernel
	owned := make([]string, len(out)) // the owner of each migration of out, "" for the kernel
	for _, f := range files {
		last := out[len(out)-1]
		switch {
		case f.m.Version == last.Version:
			return nil, fmt.Errorf("module: version %d is used by %s.sql of module %q and by %s.sql of module %q", f.m.Version, last.ID(), owned[len(owned)-1], f.m.ID(), f.owner)
		case f.m.Version != last.Version+1:
			return nil, fmt.Errorf("module: %q: gap in the versions: %s.sql follows version %d", f.owner, f.m.ID(), last.Version)
		}
		out = append(out, f.m)
		owned = append(owned, f.owner)
	}
	return out, nil
}
