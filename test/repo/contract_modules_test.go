//go:build contract

package repo

import (
	"reflect"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// contractModule is what the repository tests of the contract read from a module of the binary's list.
type contractModule struct {
	Name, Package    string
	Tables           []string
	PermissionOwners []string // the Owner of each permission the module returns
}

// contractModules is the list of the binary: a module is built with its zero options and nothing runs.
// This file is the real one; contract_nomodules_test.go is the stand-in until the packages exist (part C1
// removes the stand-in and this file's tag).
func contractModules() []contractModule {
	var out []contractModule
	for _, m := range []module.Module{llmgateway.New(llmgateway.Options{})} {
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

// contractOperationOwners maps each operation of adminapi.Operations to its owner.
func contractOperationOwners() map[string]string {
	out := map[string]string{}
	for _, op := range adminapi.Operations {
		out[op.ID] = op.Owner
	}
	return out
}
