package repo

import (
	"reflect"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// contractModule is what the repository tests of the contract read from a module of the binary's list.
type contractModule struct {
	Name, Package    string
	Tables           []string
	PermissionOwners []string // the Owner of each permission the module returns
}

// contractModules is the list of the binary: a module is built with its zero options and nothing runs.
func contractModules() []contractModule {
	var out []contractModule
	for _, m := range composition.Declared() {
		c := contractModule{Name: m.Name(), Tables: slices.Clone(m.Tables())}
		path := reflect.Indirect(reflect.ValueOf(m)).Type().PkgPath()
		c.Package = path[strings.LastIndex(path, "/")+1:]
		for _, p := range m.Permissions() {
			c.PermissionOwners = append(c.PermissionOwners, p.Owner)
		}
		out = append(out, c)
	}
	return out
}

// contractPermissionOwners maps each permission of the catalogue to its owner.
func contractPermissionOwners() map[string]string {
	out := map[string]string{}
	for _, p := range authz.Catalogue() {
		out[p.Name] = p.Owner
	}
	return out
}

// binaryMoveParts are the parts that the modules of the binary bring to the move of a tenant.
func binaryMoveParts() (out []move.Part) {
	for _, m := range composition.Declared() {
		if part := m.Lifecycle().Move; part.Owner != "" {
			out = append(out, part)
		}
	}
	return out
}

// binaryExportKinds are the export kinds of the modules of the binary.
func binaryExportKinds() (out []tenantexport.Kind) {
	for _, m := range composition.Declared() {
		out = append(out, m.ExportKinds()...)
	}
	return out
}
