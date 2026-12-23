package perm

import "github.com/pandokos/pandokos/internal/kernel/authz"

// The permissions of the llm-gateway module.
const (
	ModelInvoke                  = "model:invoke"
	CredentialRead               = "credential:read"                //nolint:gosec // a permission name, not a credential
	CredentialWrite              = "credential:write"               //nolint:gosec // a permission name, not a credential
	CredentialRotate             = "credential:rotate"              //nolint:gosec // a permission name, not a credential
	CredentialDelete             = "credential:delete"              //nolint:gosec // a permission name, not a credential
	CredentialUse                = "credential:use"                 //nolint:gosec // a permission name, not a credential
	TenantCredentialRead         = "tenant_credential:read"         //nolint:gosec // a permission name, not a credential
	TenantCredentialRevoke       = "tenant_credential:revoke"       //nolint:gosec // a permission name, not a credential
	OrganizationCredentialRead   = "organization_credential:read"   //nolint:gosec // a permission name, not a credential
	OrganizationCredentialRevoke = "organization_credential:revoke" //nolint:gosec // a permission name, not a credential
	CatalogRead                  = "catalog:read"
	CatalogWrite                 = "catalog:write"
	CatalogPrice                 = "catalog:price"
	ModelRead                    = "model:read"
	ModelRestrict                = "model:restrict"
	UsageRead                    = "usage:read"
	LimitRead                    = "limit:read"
	LimitWrite                   = "limit:write"
	LimitDelete                  = "limit:delete"
	PlatformLimitRead            = "platform_limit:read"
	PlatformLimitWrite           = "platform_limit:write"
	PlatformLimitDelete          = "platform_limit:delete"
	PriceListRead                = "price_list:read"
	PriceListWrite               = "price_list:write"
	PriceListDelete              = "price_list:delete"
	TenantSettingWrite           = "tenant_setting:write"
	OrganizationGrantRead        = "organization_grant:read"
	OrganizationGrantWrite       = "organization_grant:write"
	OrganizationLimitRead        = "organization_limit:read"
	OrganizationLimitWrite       = "organization_limit:write"
	OrganizationLimitDelete      = "organization_limit:delete"
	OrganizationUsageRead        = "organization_usage:read"
	PlatformUsageRead            = "platform_usage:read"
)

// all is the module's part of the catalogue, with the ranks of the places the permissions had in v0.4.
var all = []authz.Permission{
	{Name: ModelInvoke, Description: "Calling a model through the inference listener", Scope: authz.ScopeTenant, Rank: 140, Roles: []string{authz.RoleDeveloper, RoleInference}},
	{Name: CredentialRead, Description: "Reading and listing provider credentials (metadata)", Scope: authz.ScopeTenant, Rank: 150, Roles: []string{authz.RoleCredentialManager, authz.RoleAuditor, authz.RoleDeveloper}},
	{Name: CredentialWrite, Description: "Registering a credential; changing its label, description and expiry; disabling and enabling it; choosing the default", Scope: authz.ScopeTenant, Rank: 160, Roles: []string{authz.RoleCredentialManager}},
	{Name: CredentialRotate, Description: "Replacing the secret of a credential", Scope: authz.ScopeTenant, Rank: 170, Roles: []string{authz.RoleCredentialManager}},
	{Name: CredentialDelete, Description: "Revoking and deleting a credential", Scope: authz.ScopeTenant, Rank: 180, Roles: []string{authz.RoleCredentialManager}},
	{Name: CredentialUse, Description: "Having one's model calls authenticated to the provider with a credential of the tenant", Scope: authz.ScopeTenant, Rank: 190, Roles: []string{authz.RoleDeveloper, RoleInference}},
	{Name: TenantCredentialRead, Description: "Reading and listing the credentials of a tenant (metadata)", Scope: authz.ScopePlatform, Rank: 200, InTenant: true},
	{Name: TenantCredentialRevoke, Description: "Disabling or revoking a credential of a tenant, with a reason", Scope: authz.ScopePlatform, Rank: 210, InTenant: true},
	{Name: CatalogRead, Description: "Reading providers, endpoints, models, model grants, price versions and price imports", Scope: authz.ScopePlatform, Rank: 220, Roles: []string{authz.RolePlatformAuditor}},
	{Name: CatalogWrite, Description: "Creating, changing and deleting providers, endpoints and models; granting models to organizations and revoking grants", Scope: authz.ScopePlatform, Rank: 230},
	{Name: CatalogPrice, Description: "Setting and removing price overrides; running a price import", Scope: authz.ScopePlatform, Rank: 240},
	{Name: ModelRead, Description: "Listing the models available to the tenant, with the prices that apply to it; reading the tenant's model restriction", Scope: authz.ScopeTenant, Rank: 250, Roles: []string{authz.RoleCredentialManager, RoleUsageViewer, authz.RoleAuditor, authz.RoleDeveloper}},
	{Name: ModelRestrict, Description: "Setting and clearing the tenant's model restriction", Scope: authz.ScopeTenant, Rank: 260},
	{Name: UsageRead, Description: "Listing the tenant's usage records", Scope: authz.ScopeTenant, Rank: 270, Roles: []string{RoleUsageViewer, authz.RoleDeveloper}},
	{Name: LimitRead, Description: "Reading and listing the tenant's limit rules, the platform ceilings that apply to it, its limit events and the tenant's time zone", Scope: authz.ScopeTenant, Rank: 370, Roles: []string{RoleUsageViewer, authz.RoleAuditor, authz.RoleDeveloper}},
	{Name: LimitWrite, Description: "Creating and changing a limit rule of the tenant", Scope: authz.ScopeTenant, Rank: 380},
	{Name: LimitDelete, Description: "Deleting a limit rule of the tenant", Scope: authz.ScopeTenant, Rank: 390},
	{Name: PlatformLimitRead, Description: "Reading and listing the ceilings the platform sets for organizations", Scope: authz.ScopePlatform, Rank: 400, Roles: []string{authz.RolePlatformAuditor}},
	{Name: PlatformLimitWrite, Description: "Creating and changing the ceilings the platform sets for organizations", Scope: authz.ScopePlatform, Rank: 410},
	{Name: PlatformLimitDelete, Description: "Deleting a ceiling the platform sets for organizations", Scope: authz.ScopePlatform, Rank: 420},
	{Name: PriceListRead, Description: "Reading the tenant's price lists and their versions, and the tenant's active currency", Scope: authz.ScopeTenant, Rank: 430, Roles: []string{RoleUsageViewer}},
	{Name: PriceListWrite, Description: "Adding a price version to one of the tenant's price lists", Scope: authz.ScopeTenant, Rank: 440},
	{Name: PriceListDelete, Description: "Removing a price version of the tenant's lists that has not started", Scope: authz.ScopeTenant, Rank: 450},
	{Name: TenantSettingWrite, Description: "Setting the tenant's time zone, its active currency and the metadata keys it accepts", Scope: authz.ScopeTenant, Rank: 560},
	{Name: OrganizationCredentialRead, Description: "Reading and listing the credentials of the tenants of the organization (metadata)", Scope: authz.ScopeOrganization, Rank: 990},
	{Name: OrganizationCredentialRevoke, Description: "Disabling or revoking a credential of a tenant of the organization, with a reason", Scope: authz.ScopeOrganization, Rank: 1000},
	{Name: OrganizationGrantRead, Description: "Reading the models the organization holds and the tenants that were granted them", Scope: authz.ScopeOrganization, Rank: 1010, Roles: []string{authz.RoleOrganizationBilling}},
	{Name: OrganizationGrantWrite, Description: "Granting a model of the organization to a tenant and revoking the grant", Scope: authz.ScopeOrganization, Rank: 1020},
	{Name: OrganizationLimitRead, Description: "Reading and listing the ceilings the organization sets for its tenants and the ceilings the platform sets for the organization", Scope: authz.ScopeOrganization, Rank: 1030, Roles: []string{authz.RoleOrganizationBilling}},
	{Name: OrganizationLimitWrite, Description: "Creating and changing a ceiling the organization sets for its tenants", Scope: authz.ScopeOrganization, Rank: 1040, Roles: []string{authz.RoleOrganizationBilling}},
	{Name: OrganizationLimitDelete, Description: "Deleting a ceiling the organization sets for its tenants", Scope: authz.ScopeOrganization, Rank: 1050, Roles: []string{authz.RoleOrganizationBilling}},
	{Name: OrganizationUsageRead, Description: "Reading and exporting the usage totals of the organization per tenant", Scope: authz.ScopeOrganization, Rank: 1060, Roles: []string{authz.RoleOrganizationBilling}},
	{Name: PlatformUsageRead, Description: "Reading and exporting the usage totals of the installation per organization", Scope: authz.ScopePlatform, Rank: 1070, Roles: []string{authz.RolePlatformAuditor}}}

// The built-in roles of the module.
const (
	RoleInference   = "inference"
	RoleUsageViewer = "usage-viewer"
)

func init() {
	authz.DeclareRoles(Owner,
		// event:read is a permission of the kernel: the role of the module takes it here, the kernel names no role of
		// a module.
		authz.RoleDecl{Name: RoleUsageViewer, Scope: authz.ScopeTenant, Members: true, Order: 40, Also: []string{authz.EventRead}, Description: "Reads usage, prices and limits"},
		authz.RoleDecl{Name: RoleInference, Scope: authz.ScopeTenant, Members: false, Order: 70, Description: "Calls models through the inference listener"},
	)
	authz.Declare(Owner, all...)
}

// Owner is the name of the module that declares the permissions.
const Owner = "llm-gateway"

// All returns the permissions of the module, as declared to the catalogue.
func All() []authz.Permission {
	out := make([]authz.Permission, len(all))
	for i, p := range all {
		p.Owner = Owner
		out[i] = p
	}
	return out
}
