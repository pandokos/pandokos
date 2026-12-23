// Package perm declares the permissions of the credential broker to the kernel's catalogue.
package perm

import (
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// The permissions of the credential broker.
const (
	Read   = "connection:read"
	Write  = "connection:write"
	Rotate = "connection:rotate"
	Delete = "connection:delete"
	Use    = "connection:use"
)

// The permissions of the organization scope, over the OAuth applications of an organization.
const (
	OAuthApplicationRead  = "organization_oauth_application:read"
	OAuthApplicationWrite = "organization_oauth_application:write"
)

// The permissions over the records of calls and over the connections of the tenants of others (oversight).
const (
	CallRead                     = "connection_call:read"
	TenantConnectionRead         = "tenant_connection:read"
	TenantConnectionRevoke       = "tenant_connection:revoke"
	OrganizationConnectionRead   = "organization_connection:read"
	OrganizationConnectionRevoke = "organization_connection:revoke"
)

// Owner is the name of the module that declares the permissions.
const Owner = "credential-broker"

var all = []authz.Permission{
	{Name: Read, Description: "Reading and listing connections, with the metadata of their credentials", Scope: authz.ScopeTenant, Rank: 1120, Roles: []string{authz.RoleCredentialManager, authz.RoleAuditor, authz.RoleDeveloper}},
	{Name: Write, Description: "Creating and changing a connection; enabling and disabling it", Scope: authz.ScopeTenant, Rank: 1130, Roles: []string{authz.RoleCredentialManager}},
	{Name: Rotate, Description: "Writing and replacing the credential of a connection", Scope: authz.ScopeTenant, Rank: 1140, Roles: []string{authz.RoleCredentialManager}},
	{Name: Delete, Description: "Revoking the credential of a connection; deleting a connection", Scope: authz.ScopeTenant, Rank: 1150, Roles: []string{authz.RoleCredentialManager}},
	{Name: Use, Description: "Calling an external API through a connection that admits the account", Scope: authz.ScopeTenant, Rank: 1160, Roles: []string{RoleUser}},
	{Name: OAuthApplicationRead, Description: "Reading and listing the OAuth applications of an organization", Scope: authz.ScopeOrganization, Rank: 1170},
	{Name: OAuthApplicationWrite, Description: "Creating, changing and deleting an OAuth application of an organization", Scope: authz.ScopeOrganization, Rank: 1180},
	{Name: CallRead, Description: "Reading and listing the records of the calls made through the tenant's connections", Scope: authz.ScopeTenant, Rank: 1190, Roles: []string{authz.RoleAuditor, authz.RoleCredentialManager}},
	{Name: TenantConnectionRead, Description: "Reading and listing the connections of a tenant (metadata)", Scope: authz.ScopePlatform, Rank: 1200, InTenant: true, Roles: []string{authz.RolePlatformAuditor}},
	{Name: TenantConnectionRevoke, Description: "Disabling a connection of a tenant or revoking its credential, with a reason", Scope: authz.ScopePlatform, Rank: 1210, InTenant: true},
	{Name: OrganizationConnectionRead, Description: "Reading and listing the connections of the tenants of the organization (metadata), and the connections that use an application", Scope: authz.ScopeOrganization, Rank: 1220},
	{Name: OrganizationConnectionRevoke, Description: "Disabling a connection of a tenant of the organization or revoking its credential, with a reason", Scope: authz.ScopeOrganization, Rank: 1230},
}

// RoleUser is the built-in role that lets a program use the module: what enables a service account to call
// through a connection that admits it.
const RoleUser = "connection-user"

func init() {
	authz.DeclareRoles(Owner, authz.RoleDecl{Name: RoleUser, Scope: authz.ScopeTenant, Members: false, Order: 140, Description: "Calls external APIs through the connections that admit the account"})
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
