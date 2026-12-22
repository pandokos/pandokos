// Package authz is the authorization core: the catalogue of permissions, the built-in roles, the
// principal that every authentication mechanism produces, and the one decision function that
// every route calls (ADR 0007). The default is deny.
package authz

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Scope says where a permission applies.
type Scope string

// The scopes of a permission.
const (
	ScopePlatform Scope = "platform" // the installation; held by platform principals only
	ScopeTenant   Scope = "tenant"   // one tenant; held by principals of that tenant only
	ScopeSelf     Scope = "self"     // the caller itself
	// ScopeOrganization is one organization, the level above tenants; held by principals of that organization only.
	ScopeOrganization Scope = "organization"
)

// Permission is one resource:action pair of the catalogue.
type Permission struct {
	Name        string // "resource:action"
	Scope       Scope
	Description string
	InTenant    bool // a platform permission whose operations read or change one tenant
	Support     bool // a tenant permission that a support action may carry
	// Owner is "kernel" or the name of the module whose operations check the permission. It is not part
	// of what an installation shows: the catalogue's JSON and the generated reference leave it out.
	Owner string `json:"-"`
	// Rank is the place of the permission in the catalogue, which is sorted by rank when it is first read.
	// Ranks are unique; a module takes numbers that no other owner uses, or is added after the others.
	Rank int `json:"-"`
	// Roles names the built-in roles that hold the permission, besides the four that derive their
	// permissions from scope and name (owner, tenant-admin, read-only, platform-admin).
	Roles []string `json:"-"`
}

// The permissions of the kernel. Those of a module are declared by the module (Declare).
const (
	IdentityRead        = "identity:read"
	TenantRead          = "tenant:read"
	TenantSuspend       = "tenant:suspend"
	TenantDelete        = "tenant:delete"
	KEKRead             = "kek:read"
	PlatformKeyRead     = "platform_key:read"
	PlatformKeyWrite    = "platform_key:write"
	PlatformKeyRevoke   = "platform_key:revoke"
	MetricsRead         = "metrics:read"
	ServiceAccountRead  = "service_account:read"
	ServiceAccountWrite = "service_account:write"
	VirtualKeyRead      = "virtual_key:read"
	VirtualKeyWrite     = "virtual_key:write"
	VirtualKeyRevoke    = "virtual_key:revoke"

	TokenIssuerRead      = "token_issuer:read" //nolint:gosec // a permission name, not a credential
	SubjectMappingRead   = "subject_mapping:read"
	SubjectMappingWrite  = "subject_mapping:write"
	SubjectMappingDelete = "subject_mapping:delete"
	PlatformIssuerRead   = "platform_issuer:read"
	PlatformIssuerWrite  = "platform_issuer:write"
	PlatformIssuerDelete = "platform_issuer:delete"

	AuditRead         = "audit:read"
	PlatformAuditRead = "platform_audit:read"

	EventDestinationRead   = "event_destination:read"
	EventDestinationWrite  = "event_destination:write"
	EventDestinationDelete = "event_destination:delete"
	EventRead              = "event:read"
	PlatformEventRead      = "platform_event:read"

	UserRead    = "user:read"
	UserWrite   = "user:write"
	MemberRead  = "member:read"
	MemberWrite = "member:write"
	SessionSelf = "session:self"

	RoleRead          = "role:read"
	RoleWrite         = "role:write"
	RoleDelete        = "role:delete"
	SupportActionRead = "support_action:read"
	SupportActionEnd  = "support_action:end"
	TenantSupportOpen = "tenant_support:open"
	TenantSupportRead = "tenant_support:read"

	OrganizationRead          = "organization:read"
	OrganizationTenantRead    = "organization_tenant:read"
	OrganizationTenantWrite   = "organization_tenant:write"
	OrganizationTenantSuspend = "organization_tenant:suspend"
	OrganizationTenantDelete  = "organization_tenant:delete"
	OrganizationKeyRead       = "organization_key:read"
	OrganizationKeyWrite      = "organization_key:write"
	OrganizationKeyRevoke     = "organization_key:revoke"
	OrganizationAuditRead     = "organization_audit:read"
	PlatformOrganizationRead  = "platform_organization:read"
	OrganizationWrite         = "organization:write"
	OrganizationSuspend       = "organization:suspend"
	OrganizationDelete        = "organization:delete"
	KEKRotate                 = "kek:rotate"

	PlatformServiceAccountRead   = "platform_service_account:read"
	PlatformServiceAccountWrite  = "platform_service_account:write"
	PlatformSubjectMappingRead   = "platform_subject_mapping:read"
	PlatformSubjectMappingWrite  = "platform_subject_mapping:write"
	PlatformSubjectMappingDelete = "platform_subject_mapping:delete"

	OrganizationServiceAccountRead   = "organization_service_account:read"
	OrganizationServiceAccountWrite  = "organization_service_account:write"
	OrganizationIssuerRead           = "organization_issuer:read"
	OrganizationIssuerWrite          = "organization_issuer:write"
	OrganizationIssuerDelete         = "organization_issuer:delete"
	OrganizationSubjectMappingRead   = "organization_subject_mapping:read"
	OrganizationSubjectMappingWrite  = "organization_subject_mapping:write"
	OrganizationSubjectMappingDelete = "organization_subject_mapping:delete"
	OrganizationUserRead             = "organization_user:read"
	OrganizationUserWrite            = "organization_user:write"
	OrganizationSupportRead          = "organization_support:read"
	OrganizationSupportOpen          = "organization_support:open"
	OrganizationEventRead            = "organization_event:read"
	OrganizationEventWrite           = "organization_event:write"
	OrganizationSigninProviderRead   = "organization_signin_provider:read"
	OrganizationSigninProviderWrite  = "organization_signin_provider:write"
)

func init() {
	DeclareRoles(kernelOwner,
		RoleDecl{Name: RoleOwner, Scope: ScopeTenant, Members: true, Order: 10, Description: "Holds every permission of the tenant, now and when permissions are added"},
		RoleDecl{Name: RoleTenantAdmin, Scope: ScopeTenant, Members: true, Order: 20, Description: "Administers one tenant day to day: everything but what is kept for owners"},
		RoleDecl{Name: RoleCredentialManager, Scope: ScopeTenant, Members: true, Order: 30, Description: "Manages the provider credentials of the tenant"},
		RoleDecl{Name: RoleUsageViewer, Scope: ScopeTenant, Members: true, Order: 40, Description: "Reads usage, prices and limits"},
		RoleDecl{Name: RoleAuditor, Scope: ScopeTenant, Members: true, Order: 50, Description: "Reads how the tenant is configured, who may do what, what the platform did in it, and the tenant's audit log"},
		RoleDecl{Name: RoleDeveloper, Scope: ScopeTenant, Members: true, Order: 60, Description: "Issues virtual keys and calls models"},
		RoleDecl{Name: RoleInference, Scope: ScopeTenant, Members: false, Order: 70, Description: "Calls models through the inference listener"},
		RoleDecl{Name: RoleReadOnly, Scope: ScopeTenant, Members: true, Order: 80, Description: "Reads everything of the tenant that can be read"},
		RoleDecl{Name: RolePlatformAdmin, Scope: ScopePlatform, Members: true, Order: 90, Description: "Administers the installation: tenants and platform keys"},
		RoleDecl{Name: RolePlatformAuditor, Scope: ScopePlatform, Members: true, Order: 100, Description: "Reads the installation: tenants, keys, catalogue, issuers, limits, users, support actions and the platform's audit log"},
		RoleDecl{Name: RoleOrganizationAdmin, Scope: ScopeOrganization, Members: false, Order: 110, Description: "Administers one organization: its tenants, its keys and its audit log"},
		RoleDecl{Name: RoleOrganizationAuditor, Scope: ScopeOrganization, Members: false, Order: 120, Description: "Reads everything of the organization that can be read"},
		RoleDecl{Name: RoleOrganizationBilling, Scope: ScopeOrganization, Members: false, Order: 130, Description: "Reads the organization's usage totals and grants; sets the ceilings of its tenants"},
	)
	Declare(kernelOwner,
		Permission{Name: IdentityRead, Description: "Reading one's own identity, roles and permissions", Scope: ScopeSelf, Rank: 10},
		Permission{Name: TenantRead, Description: "Reading and listing tenants, with their time zone, their active currency and their deletion", Scope: ScopePlatform, Rank: 20, Roles: []string{RolePlatformAuditor}},
		Permission{Name: TenantSuspend, Description: "Suspending and reactivating a tenant", Scope: ScopePlatform, Rank: 40},
		Permission{Name: PlatformKeyRead, Description: "Reading and listing the keys of platform service accounts (metadata)", Scope: ScopePlatform, Rank: 50, Roles: []string{RolePlatformAuditor}},
		Permission{Name: PlatformKeyWrite, Description: "Issuing a key of a platform service account", Scope: ScopePlatform, Rank: 60},
		Permission{Name: PlatformKeyRevoke, Description: "Revoking a key of a platform service account", Scope: ScopePlatform, Rank: 70},
		Permission{Name: MetricsRead, Description: "Reading the installation's metrics on the scrape endpoint", Scope: ScopePlatform, Rank: 80, Roles: []string{RolePlatformAuditor}},
		Permission{Name: ServiceAccountRead, Description: "Reading and listing service accounts and their roles", Scope: ScopeTenant, Rank: 90, Support: true, Roles: []string{RoleAuditor, RoleDeveloper}},
		Permission{Name: ServiceAccountWrite, Description: "Creating, changing, disabling and enabling service accounts; assigning roles", Scope: ScopeTenant, Rank: 100, Support: true},
		Permission{Name: VirtualKeyRead, Description: "Reading and listing virtual keys (metadata)", Scope: ScopeTenant, Rank: 110, Support: true, Roles: []string{RoleAuditor, RoleDeveloper}},
		Permission{Name: VirtualKeyWrite, Description: "Issuing a virtual key", Scope: ScopeTenant, Rank: 120, Support: true, Roles: []string{RoleDeveloper}},
		Permission{Name: VirtualKeyRevoke, Description: "Revoking a virtual key", Scope: ScopeTenant, Rank: 130, Support: true, Roles: []string{RoleDeveloper}},
		Permission{Name: TokenIssuerRead, Description: "Reading and listing the token issuers of the tenant's organization", Scope: ScopeTenant, Rank: 280, Roles: []string{RoleAuditor}},
		Permission{Name: SubjectMappingRead, Description: "Reading and listing the mappings of identities onto the tenant's service accounts", Scope: ScopeTenant, Rank: 310, Roles: []string{RoleAuditor}},
		Permission{Name: SubjectMappingWrite, Description: "Letting an identity of an issuer of the organization act as a service account of the tenant, with all its roles", Scope: ScopeTenant, Rank: 320},
		Permission{Name: SubjectMappingDelete, Description: "Deleting the mapping of an identity onto a service account of the tenant", Scope: ScopeTenant, Rank: 330},
		Permission{Name: PlatformIssuerRead, Description: "Reading and listing the token issuers of the platform's programs and the legacy ones that list tenants", Scope: ScopePlatform, Rank: 340, Roles: []string{RolePlatformAuditor}},
		Permission{Name: PlatformIssuerWrite, Description: "Registering and changing a token issuer of the platform's programs; converting a legacy one", Scope: ScopePlatform, Rank: 350},
		Permission{Name: PlatformIssuerDelete, Description: "Deleting a token issuer of the platform's programs with its mappings", Scope: ScopePlatform, Rank: 360},
		Permission{Name: UserRead, Description: "Reading and listing the users that the platform manages, with their platform roles", Scope: ScopePlatform, Rank: 460, Roles: []string{RolePlatformAuditor}},
		Permission{Name: UserWrite, Description: "Creating and changing such users; disabling and enabling them; resetting their password; unlocking them; ending their sessions; assigning platform roles", Scope: ScopePlatform, Rank: 470},
		Permission{Name: MemberRead, Description: "Reading and listing the members of the tenant and their roles", Scope: ScopeTenant, Rank: 480, Support: true, Roles: []string{RoleAuditor}},
		Permission{Name: MemberWrite, Description: "Adding and removing members and setting their roles; creating local accounts that the tenant manages, and for those: disabling, enabling, resetting the password, unlocking, ending sessions", Scope: ScopeTenant, Rank: 490, Support: true},
		Permission{Name: SessionSelf, Description: "Signing out, changing one's own password, listing and ending one's own sessions", Scope: ScopeSelf, Rank: 500},
		Permission{Name: RoleRead, Description: "Reading and listing the custom roles of the tenant", Scope: ScopeTenant, Rank: 510, Support: true, Roles: []string{RoleAuditor}},
		Permission{Name: RoleWrite, Description: "Defining and changing a custom role; deactivating and activating it", Scope: ScopeTenant, Rank: 520, Support: true},
		Permission{Name: RoleDelete, Description: "Deleting a custom role that nobody holds", Scope: ScopeTenant, Rank: 530, Support: true},
		Permission{Name: SupportActionRead, Description: "Reading the support actions that the platform opened in the tenant", Scope: ScopeTenant, Rank: 540, Support: true, Roles: []string{RoleAuditor}},
		Permission{Name: SupportActionEnd, Description: "Ending a support action of the platform in the tenant", Scope: ScopeTenant, Rank: 550},
		Permission{Name: TenantSupportOpen, Description: "Opening a support action in a tenant, with a reason, and closing support actions", Scope: ScopePlatform, Rank: 570, InTenant: true},
		Permission{Name: TenantSupportRead, Description: "Reading and listing the support actions of a tenant", Scope: ScopePlatform, Rank: 580, InTenant: true, Roles: []string{RolePlatformAuditor}},
		Permission{Name: AuditRead, Description: "Reading the tenant's audit log, the head of its chain and its export", Scope: ScopeTenant, Rank: 590, Roles: []string{RoleAuditor}},
		Permission{Name: PlatformAuditRead, Description: "Reading the platform's audit log, the head of its chain and its export", Scope: ScopePlatform, Rank: 600, Roles: []string{RolePlatformAuditor}},
		Permission{Name: EventDestinationRead, Description: "Reading and listing the tenant's event destinations, their delivery state and their dead letters", Scope: ScopeTenant, Rank: 610, Support: true, Roles: []string{RoleAuditor}},
		Permission{Name: EventDestinationWrite, Description: "Creating and changing an event destination; enabling and disabling it; rotating its signing secret; sending a test event; rewinding it and replaying its dead letters", Scope: ScopeTenant, Rank: 620},
		Permission{Name: EventDestinationDelete, Description: "Deleting an event destination with its dead letters", Scope: ScopeTenant, Rank: 630},
		Permission{Name: EventRead, Description: "Exporting the tenant's events (usage data)", Scope: ScopeTenant, Rank: 640, Roles: []string{RoleUsageViewer}},
		Permission{Name: PlatformEventRead, Description: "Exporting the platform's events", Scope: ScopePlatform, Rank: 650, Roles: []string{RolePlatformAuditor}},
		Permission{Name: TenantDelete, Description: "Requesting and cancelling the deletion of a tenant, with a reason", Scope: ScopePlatform, Rank: 660},
		Permission{Name: KEKRead, Description: "Reading the versions of the key-encryption key and their state", Scope: ScopePlatform, Rank: 670, Roles: []string{RolePlatformAuditor}},
		Permission{Name: OrganizationRead, Description: "Reading the organization of the caller", Scope: ScopeOrganization, Rank: 680},
		Permission{Name: OrganizationTenantRead, Description: "Reading and listing the tenants of the organization, with their deletion", Scope: ScopeOrganization, Rank: 690},
		Permission{Name: OrganizationTenantWrite, Description: "Creating a tenant of the organization with its first administrator; changing its name, display name, time zone and external reference", Scope: ScopeOrganization, Rank: 700},
		Permission{Name: OrganizationTenantSuspend, Description: "Suspending and reactivating a tenant of the organization", Scope: ScopeOrganization, Rank: 710},
		Permission{Name: OrganizationTenantDelete, Description: "Requesting and cancelling the deletion of a tenant of the organization, with a reason", Scope: ScopeOrganization, Rank: 720},
		Permission{Name: OrganizationKeyRead, Description: "Reading and listing the keys of the organization's service accounts (metadata)", Scope: ScopeOrganization, Rank: 730},
		Permission{Name: OrganizationKeyWrite, Description: "Issuing a key of a service account of the organization", Scope: ScopeOrganization, Rank: 740},
		Permission{Name: OrganizationKeyRevoke, Description: "Revoking a key of a service account of the organization", Scope: ScopeOrganization, Rank: 750},
		Permission{Name: OrganizationAuditRead, Description: "Reading the organization's audit log, the head of its chain and its export", Scope: ScopeOrganization, Rank: 760},
		Permission{Name: PlatformOrganizationRead, Description: "Reading and listing organizations", Scope: ScopePlatform, Rank: 770, Roles: []string{RolePlatformAuditor}},
		Permission{Name: OrganizationWrite, Description: "Creating an organization with its first administrator key; changing it; issuing a further administrator key", Scope: ScopePlatform, Rank: 780},
		Permission{Name: OrganizationSuspend, Description: "Suspending and reactivating an organization", Scope: ScopePlatform, Rank: 790},
		Permission{Name: OrganizationDelete, Description: "Requesting the deletion of an organization, with a reason", Scope: ScopePlatform, Rank: 800},
		Permission{Name: KEKRotate, Description: "Rotating the key-encryption key of an organization", Scope: ScopePlatform, Rank: 810},
		Permission{Name: PlatformServiceAccountRead, Description: "Reading and listing the service accounts of the platform and their roles", Scope: ScopePlatform, Rank: 820, Roles: []string{RolePlatformAuditor}},
		Permission{Name: PlatformServiceAccountWrite, Description: "Creating, changing, disabling and enabling service accounts of the platform; assigning platform roles", Scope: ScopePlatform, Rank: 830},
		Permission{Name: PlatformSubjectMappingRead, Description: "Reading and listing the mappings of identities onto service accounts of the platform", Scope: ScopePlatform, Rank: 840, Roles: []string{RolePlatformAuditor}},
		Permission{Name: PlatformSubjectMappingWrite, Description: "Letting an identity of a platform issuer act as a service account of the platform, with all its roles", Scope: ScopePlatform, Rank: 850},
		Permission{Name: PlatformSubjectMappingDelete, Description: "Deleting the mapping of an identity onto a service account of the platform", Scope: ScopePlatform, Rank: 860},
		Permission{Name: OrganizationServiceAccountRead, Description: "Reading and listing the service accounts of the organization and their roles", Scope: ScopeOrganization, Rank: 870},
		Permission{Name: OrganizationServiceAccountWrite, Description: "Creating, changing, disabling and enabling service accounts of the organization; assigning organization roles", Scope: ScopeOrganization, Rank: 880},
		Permission{Name: OrganizationIssuerRead, Description: "Reading and listing the token issuers of the organization", Scope: ScopeOrganization, Rank: 890},
		Permission{Name: OrganizationIssuerWrite, Description: "Registering and changing a token issuer of the organization; disabling and enabling it", Scope: ScopeOrganization, Rank: 900},
		Permission{Name: OrganizationIssuerDelete, Description: "Deleting a token issuer of the organization with its mappings", Scope: ScopeOrganization, Rank: 910},
		Permission{Name: OrganizationSubjectMappingRead, Description: "Reading and listing the mappings of identities onto service accounts of the organization", Scope: ScopeOrganization, Rank: 920},
		Permission{Name: OrganizationSubjectMappingWrite, Description: "Letting an identity of an issuer of the organization act as a service account of the organization, with all its roles", Scope: ScopeOrganization, Rank: 930},
		Permission{Name: OrganizationSubjectMappingDelete, Description: "Deleting the mapping of an identity onto a service account of the organization", Scope: ScopeOrganization, Rank: 940},
		Permission{Name: OrganizationUserRead, Description: "Reading and listing the users of the organization with their roles and memberships", Scope: ScopeOrganization, Rank: 950},
		Permission{Name: OrganizationUserWrite, Description: "Creating and changing users of the organization; disabling and enabling them; resetting their password; unlocking them; ending their sessions; assigning organization roles and memberships in its tenants", Scope: ScopeOrganization, Rank: 960},
		Permission{Name: OrganizationSupportRead, Description: "Reading and listing the support actions the organization opened in its tenants", Scope: ScopeOrganization, Rank: 970},
		Permission{Name: OrganizationSupportOpen, Description: "Opening a support action in a tenant of the organization, with a reason, and closing it", Scope: ScopeOrganization, Rank: 980},
		Permission{Name: OrganizationEventRead, Description: "Reading the organization's event webhook and exporting the organization's events", Scope: ScopeOrganization, Rank: 1080},
		Permission{Name: OrganizationEventWrite, Description: "Setting, rotating the secret of and deleting the organization's event webhook", Scope: ScopeOrganization, Rank: 1090},
		Permission{Name: OrganizationSigninProviderRead, Description: "Reading the sign-in provider of the organization", Scope: ScopeOrganization, Rank: 1100},
		Permission{Name: OrganizationSigninProviderWrite, Description: "Registering, replacing and deleting the sign-in provider of the organization", Scope: ScopeOrganization, Rank: 1110},
	)
}

// kernelOwner is the owner of what the kernel declares.
const kernelOwner = "kernel"

var (
	declMu        sync.Mutex
	declared      []Permission
	declaredRoles []declaredRole
	readDone      bool // set by the first read of the catalogue or of the roles; declarations are refused from then on
)

// derived are the roles that take their permissions from scope and name, so a permission may not name them.
var derived = []string{RoleOwner, RoleTenantAdmin, RoleReadOnly, RolePlatformAdmin, RoleOrganizationAdmin, RoleOrganizationAuditor}

// Declare adds the permissions of an owner to the catalogue: "kernel" or the name of a module. It is
// called from the init function of the package that defines them, and panics when the catalogue was
// already read, or a name or a rank is declared twice. The roles that a permission names are checked at the
// first read.
func Declare(owner string, ps ...Permission) {
	declMu.Lock()
	defer declMu.Unlock()
	if readDone {
		panic("authz: Declare after the catalogue was already read")
	}
	if owner == "" {
		panic("authz: Declare without an owner")
	}
	for _, p := range ps {
		for _, q := range declared {
			if q.Name == p.Name {
				panic(fmt.Sprintf("authz: permission %q declared twice (%s and %s)", p.Name, q.Owner, owner))
			}
			if q.Rank == p.Rank {
				panic(fmt.Sprintf("authz: rank %d declared twice (%s and %s)", p.Rank, q.Name, p.Name))
			}
		}
		p.Owner = owner
		p.Roles = slices.Clone(p.Roles)
		declared = append(declared, p)
	}
}

type declarations struct {
	perms []Permission // sorted by rank
	roles []Role       // in order
}

// built is what was declared, checked and put together once; the first call closes the declarations.
var built = sync.OnceValue(func() declarations {
	declMu.Lock()
	defer declMu.Unlock()
	readDone = true
	perms := slices.Clone(declared)
	slices.SortFunc(perms, func(a, b Permission) int { return cmp.Compare(a.Rank, b.Rank) })
	return declarations{perms: perms, roles: buildRoles(perms, slices.Clone(declaredRoles))}
})

func catalogue() []Permission { return built().perms }

// Catalogue returns the permissions, in the order of their ranks.
func Catalogue() []Permission {
	out := slices.Clone(catalogue())
	for i := range out {
		out[i].Roles = slices.Clone(out[i].Roles)
	}
	return out
}

// Lookup returns the permission with the given name.
func Lookup(name string) (Permission, bool) {
	p, ok := byName()[name]
	return p, ok
}

// byName indexes the catalogue by name, built once.
var byName = sync.OnceValue(func() map[string]Permission {
	m := make(map[string]Permission, len(catalogue()))
	for _, p := range catalogue() {
		m[p.Name] = p
	}
	return m
})

// Kind is the kind of a principal.
type Kind string

// The kinds of principal.
const (
	KindPlatform       Kind = "platform"
	KindServiceAccount Kind = "service_account"
	KindUser           Kind = "user"
)

// Principal is who a request acts as. Every authentication mechanism produces one (ADR 0005).
type Principal struct {
	Kind Kind
	ID   string // the service account ID; for a platform or organization key of v0.4 with no account, the key ID
	Name string // service account name, or the description of the key
	// ServiceAccountID is the account behind the credential of a program of the platform or of an organization (D-5),
	// equal for its key and its token; empty for a platform key that has no account yet and for any other principal.
	ServiceAccountID string
	KeyID            string // key ID of the virtual, platform or organization key in use; for a token, the ID of the subject mapping
	Bootstrap        bool   // the credential is the bootstrap key
	// IssuerID is the ID of the registration (trusted or platform-level token issuer) that
	// accepted the token the request carried; empty for a key.
	IssuerID string
	// Subject is the verified subject of that token; empty for a key.
	Subject string
	// CertificateBound is true when the token of the request was bound to the client certificate of the
	// connection and that certificate was verified (sprint 8.4); false for any other credential.
	CertificateBound bool
	// SessionID is the session of a user's request; empty for any other credential.
	SessionID string
	// MustChangePassword is true for a session whose account has to change its password first.
	MustChangePassword bool
	TenantID           tenant.ID
	TenantName         string
	TenantState        tenant.State
	// OrganizationID, OrganizationName and OrganizationState are set for the principal of an organization key
	// (Kind service_account, no tenant); zero for any other principal.
	OrganizationID    organization.ID
	OrganizationName  string
	OrganizationState organization.State
	Roles             []string
	Scopes            []string // nil: no restriction; otherwise the permissions the key is limited to
	// CredentialID is the provider credential the key in use is pinned to; empty for none.
	CredentialID string
	// Models is the allow-list of the key in use, as model references (provider/name); nil: the
	// key has no list. An empty, non-nil list allows nothing.
	Models []string
	// Granted holds the permissions that come from data: those of the active custom roles of the
	// principal, or, for a platform principal under a support action, those of the action. It
	// has no effect until Effective reads it.
	Granted []string
	// SupportActionID is the support action the request runs under; empty otherwise.
	SupportActionID string
	// SupportOrganizationID is the organization that opened the support action the request runs under; zero for the
	// platform's actions and for any other request. It is not an organization right: OrganizationID stays zero, and
	// no decision or role check reads this field. It tells the transaction helpers to run the work in the
	// organization's transaction with the tenant bound, and to read the action again there.
	SupportOrganizationID organization.ID
}

// holdsRole reports whether a role of the given scope counts for p: a platform role for a
// principal without a tenant that is not a service account, a tenant role for a principal with a
// tenant that is not a platform key.
func (p Principal) holdsRole(scope Scope) bool {
	if !p.OrganizationID.IsZero() {
		return scope == ScopeOrganization
	}
	switch p.Kind {
	case KindPlatform:
		return scope == ScopePlatform
	case KindServiceAccount:
		return scope == ScopeTenant
	case KindUser:
		if p.TenantID.IsZero() {
			return scope == ScopePlatform
		}
		return scope == ScopeTenant
	}
	return false
}

// Effective returns the permissions p holds, sorted, in four steps: the permissions of the built-in
// roles among Roles whose scope counts for p; for a principal that holds tenant roles, the names
// of Granted that are tenant permissions of the catalogue (anything else is dropped); for a user,
// identity:read and session:self; all intersected with Scopes when Scopes is not nil. A principal
// that runs under a support action has instead the permissions of the action that carry the
// attribute Support (sprint 4.3, sections 5.3 and 5.6).
func (p Principal) Effective() []string {
	set := map[string]bool{}
	if p.SupportActionID != "" {
		for _, name := range p.Granted {
			if perm, ok := Lookup(name); ok && perm.Scope == ScopeTenant && perm.Support {
				set[name] = true
			}
		}
	} else {
		for _, name := range p.Roles {
			if r, ok := RoleByName(name); ok && p.holdsRole(r.Scope) {
				for _, perm := range r.Permissions {
					set[perm] = true
				}
			}
		}
		if len(p.Roles) > 0 && p.holdsRole(ScopeTenant) {
			for _, name := range p.Granted {
				if perm, ok := Lookup(name); ok && perm.Scope == ScopeTenant {
					set[name] = true
				}
			}
		}
	}
	if p.Kind == KindUser {
		// A user holds the two self permissions whatever its roles. A key or a token has no
		// session, so session:self is never in the roles and never held by them.
		set[IdentityRead] = true
		set[SessionSelf] = true
	} else if p.Kind == KindServiceAccount && !p.OrganizationID.IsZero() {
		// A service account of an organization reads its own identity, as the users of it do.
		set[IdentityRead] = true
	}
	if p.Scopes != nil {
		allowed := map[string]bool{}
		for _, s := range p.Scopes {
			allowed[s] = true
		}
		for perm := range set {
			if !allowed[perm] {
				delete(set, perm)
			}
		}
	}
	out := make([]string, 0, len(set))
	for perm := range set {
		out = append(out, perm)
	}
	sort.Strings(out)
	return out
}

// supportsTenant is true for a platform key that runs under a support action: it is treated as a
// principal of the tenant of the action.
func (p Principal) supportsTenant() bool {
	return p.Kind == KindPlatform && p.SupportActionID != ""
}

func (p Principal) holds(permission string) bool {
	for _, e := range p.Effective() {
		if e == permission {
			return true
		}
	}
	return false
}

// Target is what a request acts on. TenantID is set for a tenant permission and OrganizationID for a permission
// of the organization scope, zero otherwise.
type Target struct {
	TenantID       tenant.ID
	OrganizationID organization.ID
}

// Decision is the outcome of Decide.
type Decision int

// The decisions.
const (
	Deny Decision = iota // 403 forbidden; the zero value
	Allow
	DenyNotFound    // 404 not_found: the target is another tenant
	DenyTenantState // 403 tenant_suspended
	// DenyOrganizationState is a change in an organization that is not active: 403 organization_suspended.
	DenyOrganizationState
)

// Decide applies the rules of ADR 0007 in order; the first that applies wins.
func Decide(p Principal, permission string, t Target) Decision {
	perm, ok := Lookup(permission)
	if !ok {
		return Deny
	}
	if perm.Scope == ScopeOrganization {
		return decideOrganization(p, perm, t)
	}
	if perm.Scope == ScopePlatform {
		// Only a principal without a tenant and without an organization: a platform key without a support
		// action, or a user without a tenant.
		if !p.holds(permission) || (p.Kind != KindPlatform && p.Kind != KindUser) || !p.TenantID.IsZero() || !p.OrganizationID.IsZero() {
			return Deny
		}
		return Allow
	}
	if !p.OrganizationID.IsZero() && (p.Kind == KindPlatform || perm.Scope != ScopeSelf) {
		// An organization holds no permission of a tenant or of the caller itself; a user or a service account of
		// it holds the self permissions that it can use.
		return Deny
	}
	if (p.Kind == KindServiceAccount && p.OrganizationID.IsZero()) || (p.Kind == KindUser && !p.TenantID.IsZero()) || p.supportsTenant() {
		if p.TenantID.IsZero() {
			return Deny
		}
		if p.TenantState != tenant.StateActive {
			return DenyTenantState
		}
	}
	if perm.Scope == ScopeTenant {
		switch {
		case p.Kind == KindPlatform && p.SupportActionID == "", t.TenantID.IsZero():
			return Deny
		case t.TenantID != p.TenantID:
			return DenyNotFound
		}
	}
	if p.holds(permission) {
		return Allow
	}
	return Deny
}

// decideOrganization is Decide for a permission of the organization scope: only a principal of the organization
// the target names holds it; another organization is not found; in an organization that is not active only
// reads are allowed.
func decideOrganization(p Principal, perm Permission, t Target) Decision {
	switch {
	case p.OrganizationID.IsZero() || t.OrganizationID.IsZero():
		return Deny
	case t.OrganizationID != p.OrganizationID:
		return DenyNotFound
	case p.OrganizationState != organization.StateActive && !strings.HasSuffix(perm.Name, ":read"):
		return DenyOrganizationState
	case p.holds(perm.Name):
		return Allow
	}
	return Deny
}

type principalKey struct{}

// WithPrincipal returns a context that carries p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the principal of ctx.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// The errors of authentication.
var (
	ErrUnauthenticated = errors.New("authz: unauthenticated")
	ErrUnavailable     = errors.New("authz: cannot verify the credential now")
)

// FailureAuditable tells whether the refusal of a token goes to an audit log, on either listener: it names a
// tenant, or an issuer of an organization or of the platform whose identity is not a tenant's. A platform issuer
// is audited only for a verified subject and once the tenant is known or not needed: a platform issuer that is
// still asked for the tenant (v0.4) is not audited before the tenant is known, whatever a stranger forges
// (ADR 0055). A key names no issuer and is audited by its tenant only.
func FailureAuditable(tenantID, issuerID, issuerScope, subject, reason string) bool {
	if tenantID != "" {
		return true
	}
	if issuerID == "" {
		return false
	}
	if issuerScope == "platform" {
		return subject != "" && reason != "tenant_not_listed" && reason != "tenant_claim_missing"
	}
	return true
}
