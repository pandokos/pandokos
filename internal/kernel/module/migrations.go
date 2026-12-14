package module

import (
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/migrations"
)

// Migrations returns the kernel's migrations and each module's as one list by version (sprint 14.3,
// section 5.12): migrations.Merge over the modules' file systems. The kernel's list is the first twenty-one;
// a module with a nil file system adds nothing.
func Migrations(ms []Module) ([]migrate.Migration, error) {
	owners := make([]migrations.Owner, len(ms))
	for i, m := range ms {
		owners[i] = migrations.Owner{Name: m.Name(), FS: m.Migrations()}
	}
	return migrations.Merge(owners)
}
