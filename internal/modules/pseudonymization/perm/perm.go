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

// Export reads a whole vault in clear, for the export of a tenant. No built-in role names it, so owner and
// tenant-admin alone hold it.
const Export = "pseudonymization:export"

// The permissions of the policies. Writing is not enough for a change that lowers a protection, which needs
// PolicyWeaken too; alone, PolicyWeaken allows nothing.
const (
	PolicyRead   = "pseudonymization_policy:read"
	PolicyWrite  = "pseudonymization_policy:write"
	PolicyWeaken = "pseudonymization_policy:weaken"
)

// ExportDestination is the permission of an organization over the destination of the text export of its tenants.
const ExportDestination = "organization_pseudonymization:manage"

// Owner is the name of the module that declares the permissions.
const Owner = "pseudonymization"

// RoleUser is the built-in role that lets a program use the module.
const RoleUser = "pseudonymization-user"

var all = []authz.Permission{
	{Name: Protect, Description: "Protecting texts, checking the tokens in them, registering and removing people", Scope: authz.ScopeTenant, Rank: 1240, Roles: []string{RoleUser}},
	{Name: Restore, Description: "Restoring the personal values behind the tokens in texts", Scope: authz.ScopeTenant, Rank: 1250},
	{Name: Manage, Description: "Erasing values and people, retiring, reading and configuring scopes, and the settings of pseudonymization", Scope: authz.ScopeTenant, Rank: 1260},
	{Name: PolicyRead, Description: "Reading the policies of pseudonymization, without their content, and which account follows which", Scope: authz.ScopeTenant, Rank: 1270, Roles: []string{authz.RoleAuditor}},
	{Name: PolicyWrite, Description: "Writing and deleting policies of pseudonymization and their bindings where nothing is weakened, and reading a content", Scope: authz.ScopeTenant, Rank: 1280},
	{Name: PolicyWeaken, Description: "With the permission to write, changes that lower or remove a protection of pseudonymization", Scope: authz.ScopeTenant, Rank: 1290},
	{Name: Export, Description: "Reading every value of the vault of a tenant in clear, for its export", Scope: authz.ScopeTenant, Rank: 1300},
	{Name: ExportDestination, Description: "Setting where the tenants of the organization export the text of their protected calls", Scope: authz.ScopeOrganization, Rank: 1310},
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
