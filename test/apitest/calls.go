package apitest

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	mrand "math/rand"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/fixtures"
)

// Params names the resources a call is made on.
type Params struct {
	Tenant            string // {tenant}
	Organization      string // {organization}, an ID or a name; NoOrganization when empty
	ServiceAccount    string // {service_account}, and the service_account_id of a new key
	VirtualKey        string // {key} of a virtual key
	OrganizationKey   string // {key} of an organization key; NoOrganizationKey when empty
	PlatformKey       string // {key} of a platform key
	Credential        string // {credential}
	Provider          string // {provider} (a name)
	Endpoint          string // {endpoint} (a name), and the endpoint of {provider}
	Model             string // {model} (an identifier), and the model of a new price override
	PriceVersion      string // {price_version}
	PriceImport       string // {price_import}
	TokenIssuer       string // {issuer} of a tenant-bound trusted issuer, and the issuer of a new mapping
	SubjectMapping    string // {mapping}
	PlatformIssuer    string // {issuer} of a platform-level issuer
	LimitRule         string // {rule} of a limit rule of the tenant
	PlatformLimit     string // {rule} of a platform limit rule
	OrganizationLimit string // {rule} of a ceiling of an organization (sprint 13.3)
	TenantPrice       string // {price} of a scheduled price version of the tenant's price lists
	User              string // {user}; NoUser when empty
	Session           string // {session}; NoUser when empty
	Role              string // {role}, a custom role name; NoRole when empty
	SupportAction     string // {action}; NoUser when empty (a well-formed identifier that no row has)
	Destination       string // {destination} of an event destination; NoUser when empty

	Connection string // {connection} of the credential broker, a name; NoConnection when empty

	// The identities of sprint 13.2; each is NoUser when empty.
	PlatformAccount string // {service_account} of /v1/platform-service-accounts
	PlatformMapping string // {mapping} of /v1/platform-subject-mappings
	// PlatformMappingIssuer is the issuer of a new platform mapping: one that lists no tenant; PlatformIssuer when empty.
	PlatformMappingIssuer string
	OrganizationAccount   string // {service_account} of an organization, and the service_account of a new key or mapping
	OrganizationIssuer    string // {issuer} of an organization's issuer, and the issuer of a new mapping
	OrganizationMapping   string // {mapping} of an organization
	OrganizationUser      string // {user} of an organization

	PseudonymizationScope  string // the scope of an erasure and of a retirement, in the body; "a-scope" when empty
	PseudonymizationPolicy string // {policy}; "a-policy" when empty
}

// NoOrganization is the {organization} of a call whose Params name none: a well-formed name that no organization has.
const NoOrganization = "no-such-organization"

// NoOrganizationKey is the {key} of a call on an organization's keys whose Params name none: a well-formed key ID that
// no organization has.
const NoOrganizationKey = "oaaaaaaaaaaaaaaaa"

// NoConnection is the {connection} of a call whose Params name none: a well-formed name that no connection has.
const NoConnection = "no-such-connection"

// NoApplication is the {name} of an OAuth application in a call: a well-formed name that no application has.
const NoApplication = "no-such-application"

// NoRole is the {role} of a call whose Params name none: a well-formed name that no role has.
const NoRole = "no-such-role"

// NoUser is the {user} and {session} of a call whose Params name none: a well-formed identifier
// that no row has.
const NoUser = "0192f0f0-0000-7000-8000-00000000000b"

// randomPassword returns a password made when the test runs; no test password is written down.
func randomPassword(tb testing.TB) string {
	tb.Helper()
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// NoLimitRule is the {rule} of a call whose Params name no limit rule: a well-formed identifier
// that no row has.
const NoLimitRule = "0192f0f0-0000-7000-8000-00000000000a"

// Call is how to make a valid call of one operation.
type Call struct {
	Method string
	Path   string
	Body   any // nil for no body
}

var unique atomic.Int64

// UniqueName returns a valid resource name that has not been returned before in this process.
func UniqueName(prefix string) string {
	n := unique.Add(1)
	s := strings.ToLower(strings.TrimSpace(prefix))
	return s + "-" + strconv.FormatInt(n, 10)
}

// CallFor returns a valid call of op on the resources in p, with a valid body where the
// operation takes one. An operation that this table does not know fails the test: the tests
// over every operation must be extended when an operation is added, never skipped.
func CallFor(tb testing.TB, op adminapi.Operation, p Params) Call {
	tb.Helper()
	var body any
	var query string
	switch op.ID {
	case "getMe", "listTenants", "getTenant", "listServiceAccounts", "getServiceAccount",
		"listVirtualKeys", "getVirtualKey", "listPlatformKeys", "getPlatformKey":
	case "listOrganizations", "getOrganization", "listOrganizationKeyVersions", "rotateOrganizationKey":
	case "getOwnOrganization", "listOrganizationTenants", "getOrganizationTenant", "getOrganizationTenantDeletion",
		"cancelOrganizationTenantDeletion", "listOrganizationKeys", "listOrganizationAuditEvents", "getOrganizationAuditHead",
		"exportOrganizationAudit":
	case "suspendOrganizationTenant", "reactivateOrganizationTenant":
		body = map[string]any{"reason": "test"}
	case "requestOrganizationTenantDeletion":
		body = map[string]any{"reason": "test", "confirm_name": "no-such-tenant"}
	case "createOrganizationKey":
		body = map[string]any{"roles": []string{"organization-auditor"}}
		if Has("listOrganizationServiceAccounts") {
			body = map[string]any{"service_account": orDefault(p.OrganizationAccount, NoUser)}
		}
	case "revokeOrganizationKey":
		body = map[string]any{}
	case "createOrganization":
		body = map[string]any{"name": UniqueName("created-org"), "max_tenants": 1}
	case "updateOrganization":
		body = map[string]any{"display_name": "changed by a test"}
	case "suspendOrganization", "reactivateOrganization":
		body = map[string]any{"reason": "test"}
	case "requestOrganizationDeletion":
		body = map[string]any{"reason": "test", "confirm_name": orDefault(p.Organization, NoOrganization)}
	case "createOrganizationAdministrator":
		body = map[string]any{"name": UniqueName("administrator")}
	case "createOrganizationTenant":
		body = map[string]any{"name": UniqueName("created")}
	case "updateOrganizationTenant":
		body = map[string]any{"display_name": "changed by a test"}
	case "disableServiceAccount", "enableServiceAccount", "revokeVirtualKey", "revokePlatformKey":
		body = map[string]any{}
	case "createServiceAccount":
		body = map[string]any{"name": UniqueName("sa"), "roles": []string{"inference"}}
	case "updateServiceAccount":
		body = map[string]any{"description": "changed by a test"}
	case "createVirtualKey":
		body = map[string]any{"service_account_id": p.ServiceAccount}
	case "createPlatformKey":
		body = map[string]any{"description": "created by a test"}
	case "listCredentials", "getCredential", "deleteCredential", "listTenantCredentials", "getTenantCredential":
	case "createCredential":
		body = map[string]any{"provider": "openai", "label": UniqueName("cred"), "secret": fixtures.CanaryCredential}
	case "replaceCredentialSecret":
		body = map[string]any{"secret": fixtures.CanaryCredential}
	case "updateCredential":
		body = map[string]any{"description": "changed by a test"}
	case "disableCredential", "enableCredential", "setDefaultCredential", "revokeCredential":
		body = map[string]any{}
	case "disableTenantCredential", "revokeTenantCredential", "suspendTenant", "reactivateTenant", "resetUserPassword", "resetMemberPassword":
		// The nine operations with a required reason (sprint 4.3): the other four are below.
		body = map[string]any{"reason": "test"}
	case "listProviders", "getProvider", "deleteProvider", "listEndpoints", "getEndpoint", "deleteEndpoint",
		"listModels", "getModel", "deleteModel", "listModelGrants", "grantModel", "revokeModelGrant",
		"listPriceVersions", "deletePriceVersion", "listPriceImports", "getPriceImport",
		"listTenantModels", "getModelRestriction", "clearModelRestriction", "listUsageRecords":
	case "getUsageReport", "exportUsageRecords", "getLimitUsage", "getMetadataKeys", "clearMetadataKeys",
		"listAuditEvents", "getAuditHead", "exportAuditEvents", "listPlatformAuditEvents", "getPlatformAuditHead", "exportPlatformAuditEvents":
	case "setMetadataKeys":
		body = map[string]any{"keys": []string{"team"}}
	case "getTenantDeletion", "listTenantDeletions", "getDeletedTenantAuditHead", "exportDeletedTenantAuditEvents", "listKEKVersions":
		// Sprint 6.3: reads of the deletion of a tenant, of the log kept for a deleted one, and of the key versions.
	case "requestTenantDeletion":
		// The name is wrong on purpose: a call that is let through ends in 400 and changes nothing,
		// so that a test that calls every operation as every role does not delete the tenant.
		body = map[string]any{"reason": "test", "confirm_name": "not-the-name-of-the-tenant"}
	case "cancelTenantDeletion":
		body = map[string]any{"reason": "test"}
	case "getCapability":
		query = "?provider=openai&model=gpt-4o-mini"
	case "createProvider":
		body = map[string]any{"name": UniqueName("synthetic"), "api_family": "openai"}
	case "createEndpoint":
		body = map[string]any{"name": UniqueName("ep"), "base_url": "https://synthetic.invalid"}
	case "createModel":
		body = map[string]any{"provider": p.Provider, "name": UniqueName("synthetic-model")}
	case "updateProvider", "updateEndpoint", "updateModel":
		body = map[string]any{"description": "changed by a test"}
	case "createPriceOverride":
		body = map[string]any{"currency": "USD", "rates": []map[string]any{{"category": "input", "threshold": 0, "rate": "1"}}}
	case "clearPriceOverride":
		body = map[string]any{}
	case "runPriceImport":
		body = map[string]any{"source": "embedded", "dry_run": true}
	case "setModelRestriction":
		body = map[string]any{"models": []string{}}
	case "listTokenIssuers", "getTokenIssuer", "listTenantPlatformIssuers", "listSubjectMappings",
		"getSubjectMapping", "deleteSubjectMapping", "listPlatformIssuers", "getPlatformIssuer", "deletePlatformIssuer",
		"listPlatformIssuerTenants", "deletePlatformIssuerTenant":
	case "updatePlatformIssuer":
		body = map[string]any{"description": "changed by a test"}
	case "createPlatformIssuer":
		n := unique.Add(1)
		body = map[string]any{"name": UniqueName("platform"), "issuer": "https://created-platform-" + strconv.FormatInt(n, 10) + ".example.test",
			"audience": "created-platform-" + strconv.FormatInt(n, 10), "tenant_claim": "org"}
	case "createSubjectMapping":
		body = map[string]any{"issuer": p.TokenIssuer, "subject": UniqueName("subject"), "service_account": p.ServiceAccount}
	case "listLimits", "getLimit", "deleteLimit", "listTenantOrganizationLimits", "listLimitEvents",
		"listPlatformLimits", "getPlatformLimit", "deletePlatformLimit":
	case "createLimit", "createPlatformLimit", "createOrganizationLimit":
		body = map[string]any{"metric": "requests_per_day", "limit": 1000}
	case "updateLimit", "updatePlatformLimit", "updateOrganizationLimit":
		body = map[string]any{"limit": 2000}
	case "listOrganizationModelGrants", "revokeOrganizationModel", "getOrganizationLimitTimeZone", "listOrganizationPlatformLimits", "listOrganizationLimits",
		"getOrganizationLimit", "deleteOrganizationLimit", "getOrganizationEventWebhook", "deleteOrganizationEventWebhook", "exportOrganizationEvents",
		"getOrganizationSigninProvider", "deleteOrganizationSigninProvider":
		// Sprint 13.3: the grants, ceilings and webhook of an organization; the reads, and the deletes that a refused call leaves alone.
	case "grantOrganizationModel", "rotateOrganizationEventWebhookSecret":
		body = map[string]any{}
	case "setOrganizationLimitTimeZone":
		body = map[string]any{"time_zone": "UTC"}
	case "putOrganizationEventWebhook":
		body = map[string]any{"url": "https://hooks.example.test/in"}
	case "putOrganizationSigninProvider":
		body = map[string]any{"issuer": "https://idp.example.test", "client_id": "pandokos"}
	case "getOrganizationUsageReport", "exportOrganizationUsage", "getPlatformUsageReport", "exportPlatformUsage":
		query = "?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z&period=total"
	case "getTenantTimeZone":
	case "setTenantTimeZone":
		body = map[string]any{"time_zone": ""}
	case "listPriceLists", "listPriceListVersions", "getPriceListVersion", "deletePriceListVersion", "getActiveCurrency":
	case "createPriceListVersion":
		// A random start: two calls with the same start in one list and model collide on the unique key.
		start := time.Now().UTC().Add(time.Hour + time.Duration(mrand.Int63n(int64(24*time.Hour*365)))).Truncate(time.Second)
		body = map[string]any{"provider": "openai", "model": "gpt-4o-mini", "currency": "EUR", "valid_from": start.Format(time.RFC3339),
			"rates": []map[string]any{{"category": "input", "threshold": 0, "rate": "1"}}}
	case "setActiveCurrency":
		// The default of the installation: always accepted, and it changes nothing.
		body = map[string]any{"currency": ""}
	case "getAuthMethods", "startOidcSignIn", "completeOidcSignIn", "signOut", "listOwnSessions", "deleteOwnSession",
		"listUsers", "getUser", "listMembers", "getMember", "deleteMember":
	case "signIn":
		body = map[string]any{"username": UniqueName("nobody"), "password": randomPassword(tb)}
	case "changePassword":
		body = map[string]any{"current_password": randomPassword(tb), "new_password": randomPassword(tb)}
	case "createUser":
		body = map[string]any{"sign_in": "local", "username": UniqueName("person")}
	case "createMember":
		body = map[string]any{"account": "new", "username": UniqueName("member"), "roles": []string{"tenant-admin"}}
	case "updateUser", "updateMember":
		body = map[string]any{"display_name": "changed by a test"}
	case "disableUser", "enableUser", "unlockUser", "revokeUserSessions",
		"disableMember", "enableMember", "unlockMember", "revokeMemberSessions":
		body = map[string]any{}
	case "listPermissions", "listBuiltinRoles", "listRoles", "getRole", "deleteRole",
		"listTenantSupportActions", "getTenantSupportAction", "listSupportActions", "getSupportAction":
	case "createRole":
		body = map[string]any{"name": UniqueName("role"), "permissions": []string{"member:read"}}
	case "updateRole":
		body = map[string]any{"description": "changed by a test"}
	case "deactivateRole", "activateRole":
		body = map[string]any{"reason": "test"}
	case "openSupportAction":
		body = map[string]any{"reason": "test", "permissions": []string{"member:read"}}
	case "closeSupportAction", "endSupportAction":
		body = map[string]any{}
	case "listEventDestinations", "getEventDestination", "deleteEventDestination", "listEventDeadLetters", "testEventDestination", "exportEvents", "exportPlatformEvents":
		// Sprint 6.4: reads and the exports, the delete, and the test request (no body).
	case "createEventDestination":
		body = map[string]any{"name": UniqueName("hook"), "url": "https://hooks.example.test/in", "enabled": true}
	case "updateEventDestination":
		body = map[string]any{"description": "changed by a test"}
	case "rotateEventDestinationSecret", "replayEventDeadLetters":
		body = map[string]any{}
	case "rewindEventDestination":
		body = map[string]any{"after": 0}
	case "listPlatformServiceAccounts", "getPlatformServiceAccount", "listPlatformSubjectMappings", "getPlatformSubjectMapping",
		"deletePlatformSubjectMapping", "listLegacyIdentities":
	case "createPlatformServiceAccount":
		body = map[string]any{"name": UniqueName("pa"), "roles": []string{"platform-auditor"}}
	case "updatePlatformServiceAccount", "updateOrganizationServiceAccount":
		body = map[string]any{"description": "changed by a test"}
	case "disablePlatformServiceAccount", "enablePlatformServiceAccount", "convertPlatformIssuer",
		"disableOrganizationServiceAccount", "enableOrganizationServiceAccount", "disableOrganizationUser", "enableOrganizationUser",
		"unlockOrganizationUser", "resetOrganizationUserPassword", "revokeOrganizationUserSessions", "closeOrganizationSupportAction":
		body = map[string]any{}
	case "createPlatformSubjectMapping":
		body = map[string]any{"issuer": orDefault(p.PlatformMappingIssuer, p.PlatformIssuer), "subject": UniqueName("subject"), "service_account": orDefault(p.PlatformAccount, NoUser)}
	case "listOrganizationServiceAccounts", "getOrganizationServiceAccount", "listOrganizationIssuers", "getOrganizationIssuer",
		"deleteOrganizationIssuer", "listOrganizationSubjectMappings", "getOrganizationSubjectMapping", "deleteOrganizationSubjectMapping",
		"listOrganizationUsers", "getOrganizationUser", "getOrganizationUserMembership", "deleteOrganizationUserMembership",
		"listOrganizationSupportActions", "getOrganizationSupportAction", "listOrganizationTenantCredentials", "getOrganizationTenantCredential":
	case "createOrganizationServiceAccount":
		body = map[string]any{"name": UniqueName("oa"), "roles": []string{"organization-auditor"}}
	case "createOrganizationIssuer":
		n := unique.Add(1)
		body = map[string]any{"name": UniqueName("issuer"), "issuer": "https://created-org-" + strconv.FormatInt(n, 10) + ".example.test", "audience": "created-org-" + strconv.FormatInt(n, 10)}
	case "updateOrganizationIssuer":
		body = map[string]any{"description": "changed by a test"}
	case "createOrganizationSubjectMapping":
		body = map[string]any{"issuer": orDefault(p.OrganizationIssuer, NoUser), "subject": UniqueName("subject"), "service_account": orDefault(p.OrganizationAccount, NoUser)}
	case "createOrganizationUser":
		body = map[string]any{"username": UniqueName("person"), "display_name": "A test", "roles": []string{"organization-auditor"}}
	case "updateOrganizationUser":
		body = map[string]any{"display_name": "changed by a test"}
	case "putOrganizationUserMembership":
		body = map[string]any{"roles": []string{"inference"}}
	case "openOrganizationSupportAction":
		body = map[string]any{"reason": "test", "permissions": []string{"member:read"}}
	case "disableOrganizationTenantCredential", "revokeOrganizationTenantCredential":
		body = map[string]any{"reason": "test"}
	case "listConnections", "getConnection", "deleteConnection", "revokeConnectionCredential":
		// Sprint 15.1: the reads and the removals of connections and of their credentials.
	case "listConnectionCalls":
		// Sprint 15.4: the records of calls.
	case "listTenantConnections", "getTenantConnection", "listOrganizationTenantConnections", "getOrganizationTenantConnection",
		"listOrganizationOAuthApplicationConnections":
		// Sprint 15.4: the reads of the oversight and the connections of an application.
	case "disableTenantConnection", "revokeTenantConnection", "disableOrganizationTenantConnection", "revokeOrganizationTenantConnection":
		body = map[string]any{"reason": "test"}
	case "listTenantOAuthApplications", "listOrganizationOAuthApplications", "getOrganizationOAuthApplication", "deleteOrganizationOAuthApplication":
		// Sprint 15.3: the reads of OAuth applications, and the removal of one that a refused call leaves alone.
	case "getOrganizationPseudonymizationExport", "deleteOrganizationPseudonymizationExport":
	case "putOrganizationPseudonymizationExport":
		body = map[string]any{"endpoint": "https://collector.example.test"}
	case "putOrganizationOAuthApplication":
		body = map[string]any{"base_url": "https://api.example.test", "authorization_url": "https://auth.example.test/authorize",
			"token_url": "https://auth.example.test/token", "client_id": "pandokos", "client_secret": fixtures.CanaryCredential}
	case "startConnectionConsent", "revokeConnectionConsent":
		// Sprint 15.3: the start of a consent takes no member; the revocation is one that a refused call leaves alone.
	// The operations of pseudonymization: the scope is a member of the body.
	case "listScopes", "getPseudonymizationSettings":
	case "protectTexts":
		body = map[string]any{"scope": "a-scope", "texts": []any{map[string]any{"text": "a text"}}, "detect": "known"}
	case "restoreTexts", "checkTexts":
		body = map[string]any{"scope": "a-scope", "texts": []any{"a text"}}
	case "registerPeople":
		body = map[string]any{"scope": "a-scope", "people": []any{map[string]any{"id": "a-person"}}}
	case "removePeople":
		body = map[string]any{"scope": "a-scope", "people": []any{"a-person"}}
	case "eraseValues":
		body = map[string]any{"scope": cmp.Or(p.PseudonymizationScope, "a-scope"), "all": true}
	case "exportVaultValues":
		body = map[string]any{"scopes": []string{cmp.Or(p.PseudonymizationScope, "a-scope")}}
	case "retireScope":
		body = map[string]any{"scope": cmp.Or(p.PseudonymizationScope, "a-scope"), "into": "another-scope"}
	case "configureScope", "describeScope":
		body = map[string]any{"scope": "a-scope"}
	case "updatePseudonymizationSettings":
		body = map[string]any{}
	// The operations on the policies and the bindings. A write that lowers no protection: no default, and no name.
	case "listPolicies", "listPolicyBindings", "getPolicy", "getPolicyContent", "deletePolicy", "getAccountPolicy", "clearAccountPolicy":
	case "putPolicy":
		body = map[string]any{"kinds": []string{"email"}}
	case "setAccountPolicy":
		body = map[string]any{"exempt": true}
	case "createConnection":
		body = map[string]any{"name": UniqueName("conn"), "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}
	case "updateConnection":
		body = map[string]any{"description": "changed by a test"}
	case "writeConnectionCredential":
		body = map[string]any{"secret": fixtures.CanaryCredential}
	default:
		tb.Fatalf("apitest.CallFor does not know the operation %s: add it", op.ID)
	}
	route := op.Path
	switch {
	case strings.HasPrefix(route, "/v1/organizations/{organization}/"):
		route = strings.ReplaceAll(route, "{service_account}", orDefault(p.OrganizationAccount, NoUser))
		route = strings.ReplaceAll(route, "{mapping}", orDefault(p.OrganizationMapping, NoUser))
		route = strings.ReplaceAll(route, "{user}", orDefault(p.OrganizationUser, NoUser))
		route = strings.ReplaceAll(route, "/token-issuers/{issuer}", "/token-issuers/"+orDefault(p.OrganizationIssuer, NoUser))
	case strings.HasPrefix(route, "/v1/platform-service-accounts"):
		route = strings.ReplaceAll(route, "{service_account}", orDefault(p.PlatformAccount, NoUser))
	case strings.HasPrefix(route, "/v1/platform-subject-mappings"):
		route = strings.ReplaceAll(route, "{mapping}", orDefault(p.PlatformMapping, NoUser))
	}
	path := strings.ReplaceAll(route, "{organization}", orDefault(p.Organization, NoOrganization))
	path = strings.ReplaceAll(path, "{tenant}", p.Tenant)
	path = strings.ReplaceAll(path, "{credential}", p.Credential)
	path = strings.ReplaceAll(path, "{connection}", orDefault(p.Connection, NoConnection))
	path = strings.ReplaceAll(path, "{name}", NoApplication)
	path = strings.ReplaceAll(path, "{service_account}", p.ServiceAccount)
	path = strings.ReplaceAll(path, "{policy}", orDefault(p.PseudonymizationPolicy, "a-policy"))
	path = strings.ReplaceAll(path, "{provider}", p.Provider)
	path = strings.ReplaceAll(path, "{endpoint}", p.Endpoint)
	path = strings.ReplaceAll(path, "{model}", p.Model)
	path = strings.ReplaceAll(path, "{price_version}", p.PriceVersion)
	path = strings.ReplaceAll(path, "{price}", p.TenantPrice)
	path = strings.ReplaceAll(path, "{price_import}", p.PriceImport)
	path = strings.ReplaceAll(path, "{mapping}", p.SubjectMapping)
	path = strings.ReplaceAll(path, "{user}", orDefault(p.User, NoUser))
	path = strings.ReplaceAll(path, "{session}", orDefault(p.Session, NoUser))
	path = strings.ReplaceAll(path, "{role}", orDefault(p.Role, NoRole))
	path = strings.ReplaceAll(path, "{action}", orDefault(p.SupportAction, NoUser))
	path = strings.ReplaceAll(path, "{destination}", orDefault(p.Destination, NoUser))
	rule := p.LimitRule
	if strings.HasPrefix(op.Path, "/v1/platform-limits/") {
		rule = p.PlatformLimit
	}
	if strings.HasPrefix(op.Path, "/v1/organizations/{organization}/limits/") {
		rule = p.OrganizationLimit
	}
	if rule == "" {
		rule = NoLimitRule
	}
	path = strings.ReplaceAll(path, "{rule}", rule)
	if strings.Contains(op.Path, "/platform-issuers/{issuer}") {
		path = strings.ReplaceAll(path, "{issuer}", p.PlatformIssuer)
	} else {
		path = strings.ReplaceAll(path, "{issuer}", p.TokenIssuer)
	}
	switch {
	case strings.HasPrefix(op.Path, "/v1/platform-keys/"):
		path = strings.ReplaceAll(path, "{key}", p.PlatformKey)
	case strings.Contains(op.Path, "/keys/{key}") && strings.HasPrefix(op.Path, "/v1/organizations/"):
		path = strings.ReplaceAll(path, "{key}", orDefault(p.OrganizationKey, NoOrganizationKey))
	default:
		path = strings.ReplaceAll(path, "{key}", p.VirtualKey)
	}
	return Call{Method: op.Method, Path: path + query, Body: body}
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
