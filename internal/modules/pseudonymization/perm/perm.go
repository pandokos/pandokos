package perm

import (
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// The permissions of pseudonymization. Only protecting has a built-in role of its own: restoring a value and
// erasing or configuring are given by the tenant, with a custom role.
const (
	Protect = "pseudonymization:protect"
	Restore = "pseudonymization:restore"
	Manage  = "pseudonymization:manage"
)

// Owner is the name of the module that declares the permissions.
const Owner = "pseudonymization"

// RoleUser is the built-in role that lets a program use the module.
const RoleUser = "pseudonymization-user"

var all = []authz.Permission{
	{Name: Protect, Description: "Protecting texts, checking the tokens in them, registering and removing people", Scope: authz.ScopeTenant, Rank: 1240, Roles: []string{RoleUser}},
	{Name: Restore, Description: "Restoring the personal values behind the tokens in texts", Scope: authz.ScopeTenant, Rank: 1250},
	{Name: Manage, Description: "Erasing values and people, retiring, reading and configuring scopes, and the settings of pseudonymization", Scope: authz.ScopeTenant, Rank: 1260},
}

func init() {
	authz.DeclareRoles(Owner, authz.RoleDecl{Name: RoleUser, Scope: authz.ScopeTenant, Members: false, Order: 150, Description: "Protects texts and registers the people in them; reads no value back"})
	authz.Declare(Owner, all...)
}

// All returns the permissions of the module, as declared to the catalogue.
func All() []authz.Permission {
	out := make([]authz.Permission, len(all))
	for i, p := range all {
		p.Owner = Owner
		p.Roles = slices.Clone(p.Roles)
		out[i] = p
	}
	return out
}
