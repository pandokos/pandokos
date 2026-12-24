package admin_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// organizationOperations13_1 are the operations of sprint 13.1 that TestOrganizationOperationsAreIsolated (T-1453)
// walks with its own table of bodies.
var organizationOperations13_1 = map[string]bool{
	"getOwnOrganization": true, "updateOrganization": true, "listOrganizationTenants": true, "createOrganizationTenant": true,
	"getOrganizationTenant": true, "updateOrganizationTenant": true, "suspendOrganizationTenant": true, "reactivateOrganizationTenant": true,
	"requestOrganizationTenantDeletion": true, "cancelOrganizationTenantDeletion": true, "getOrganizationTenantDeletion": true,
	"listOrganizationKeys": true, "createOrganizationKey": true, "revokeOrganizationKey": true, "listOrganizationAuditEvents": true,
	"getOrganizationAuditHead": true, "exportOrganizationAudit": true, "getOrganization": true, "suspendOrganization": true,
	"reactivateOrganization": true, "requestOrganizationDeletion": true, "createOrganizationAdministratorKey": true,
	"rotateOrganizationKey": true, "listOrganizationKeyVersions": true,
}

// organizationOperations13_2 are the operations under /v1/organizations/{organization} that sprint 13.2 adds (§5.10).
var organizationOperations13_2 = []string{
	"listOrganizationServiceAccounts", "getOrganizationServiceAccount", "createOrganizationServiceAccount", "updateOrganizationServiceAccount",
	"disableOrganizationServiceAccount", "enableOrganizationServiceAccount", "listOrganizationIssuers", "getOrganizationIssuer",
	"createOrganizationIssuer", "updateOrganizationIssuer", "deleteOrganizationIssuer", "listOrganizationSubjectMappings",
	"getOrganizationSubjectMapping", "createOrganizationSubjectMapping", "deleteOrganizationSubjectMapping", "listOrganizationUsers",
	"getOrganizationUser", "getOrganizationUserMembership", "createOrganizationUser", "updateOrganizationUser", "disableOrganizationUser",
	"enableOrganizationUser", "unlockOrganizationUser", "resetOrganizationUserPassword", "revokeOrganizationUserSessions",
	"putOrganizationUserMembership", "deleteOrganizationUserMembership", "listOrganizationSupportActions", "getOrganizationSupportAction",
	"openOrganizationSupportAction", "closeOrganizationSupportAction", "listOrganizationTenantCredentials", "getOrganizationTenantCredential",
	"disableOrganizationTenantCredential", "revokeOrganizationTenantCredential", "createOrganizationAdministrator",
}

// organizationOperations13_4 are the operations under /v1/organizations/{organization} that sprint 13.4 adds: T-1626 walks them.
var organizationOperations13_4 = []string{
	"getOrganizationSigninProvider",
	"putOrganizationSigninProvider",
	"deleteOrganizationSigninProvider",
}

// organizationOperations15_3 are the operations under /v1/organizations/{organization} that sprint 15.3 adds: T-1453 walks
// them across organizations and T-1820 the role matrix.
var organizationOperations15_3 = []string{
	"listOrganizationOAuthApplications", "getOrganizationOAuthApplication", "putOrganizationOAuthApplication", "deleteOrganizationOAuthApplication",
}

// organizationOperations15_4 are the operations under /v1/organizations/{organization} that sprint 15.4 adds: T-1453
// walks them, and T-1846 and T-1848 of the module.
var organizationOperations15_4 = []string{
	"listOrganizationTenantConnections", "getOrganizationTenantConnection", "disableOrganizationTenantConnection",
	"revokeOrganizationTenantConnection", "listOrganizationOAuthApplicationConnections",
}

// organizationOperations13_3 are the operations under /v1/organizations/{organization} that sprint 13.3 adds: T-1575 walks them.
var organizationOperations13_3 = []string{
	"listOrganizationModelGrants",
	"grantOrganizationModel",
	"revokeOrganizationModel",
	"getOrganizationLimitTimeZone",
	"setOrganizationLimitTimeZone",
	"listOrganizationPlatformLimits",
	"listOrganizationLimits",
	"createOrganizationLimit",
	"getOrganizationLimit",
	"updateOrganizationLimit",
	"deleteOrganizationLimit",
	"getOrganizationUsageReport",
	"exportOrganizationUsage",
	"getOrganizationEventWebhook",
	"putOrganizationEventWebhook",
	"deleteOrganizationEventWebhook",
	"rotateOrganizationEventWebhookSecret",
	"exportOrganizationEvents",
}

// organizationExportOperations are the destination of the text export of an organization: their paths name nothing
// but the organization, and TestOrganizationOperationsAreIsolated walks them.
var organizationExportOperations = []string{"getOrganizationPseudonymizationExport", "putOrganizationPseudonymizationExport",
	"deleteOrganizationPseudonymizationExport"}

// identityWorld is what one organization has: an account, an issuer, a mapping, a user, a support action, a credential.
type identityWorld struct {
	org                                          *apitest.Organization
	tenant                                       string
	account, issuer, mapping, user, action, cred string
	key                                          string
}

func newIdentityWorld(t *testing.T, api *apitest.API, org *apitest.Organization) identityWorld {
	t.Helper()
	w := identityWorld{org: org}
	var ownerKey string
	w.tenant, ownerKey = org.Tenant(t, apitest.UniqueName("t"))
	acct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	w.account = acct.ID
	iss := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	w.issuer = iss.ID
	m := object(t, "mapping", org.Do(t, http.MethodPost, "/subject-mappings", map[string]any{"issuer": iss.ID, "subject": "someone", "service_account": acct.ID}, newIdem()), http.StatusCreated)
	w.mapping = text(m, "id")
	u, _ := apitest.NewOrganizationUser(t, org, "organization-auditor")
	w.user = u.ID
	a := object(t, "support action", org.Do(t, http.MethodPost, "/tenants/"+w.tenant+"/support-actions", map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
	w.action = text(a, "id")
	cat := api.Catalog(t)
	w.cred = api.Credential(t, w.tenant, ownerKey, cat.Provider.Name, apitest.UniqueName("cred")).ID
	w.key = org.AdminKeyID
	return w
}

// T-1513 is the cross-organization test generated from the document (T-1453 extended): every operation under
// /v1/organizations/{organization} that sprint 13.2 adds is called with B's credentials on A's identifiers and with A's
// on B's, and answers 404 equal to the answer for an identifier that nothing has; the test fails for an operation it
// has no call for, and for one of §5.10 that the document does not have.
func TestIdentityOperationsAreIsolated(t *testing.T) {
	apitest.Need(t, "C3", organizationOperations13_2...)
	api, a := apitest.NewOrganization(t)
	b := api.Organization(t, apitest.UniqueName("org"), 5)
	api.DB.CompleteUpgrade(t) // an organization user is made once the upgrade is complete
	wa, wb := newIdentityWorld(t, api, a), newIdentityWorld(t, api, b)

	known := map[string]bool{}
	for _, id := range organizationOperations13_2 {
		known[id] = true
	}
	for _, id := range organizationOperations13_2 {
		if !apitest.Has(id) {
			t.Errorf("the document has no operation %s", id)
		}
	}
	paramsOf := func(org *apitest.Organization, w identityWorld) apitest.Params {
		return apitest.Params{Organization: org.ID, Tenant: w.tenant, OrganizationAccount: w.account, OrganizationIssuer: w.issuer,
			OrganizationMapping: w.mapping, OrganizationUser: w.user, SupportAction: w.action, Credential: w.cred, OrganizationKey: w.key}
	}
	nothing := func(org *apitest.Organization) apitest.Params {
		return apitest.Params{Organization: org.ID, Tenant: apitest.RandomUUID(), OrganizationAccount: apitest.RandomUUID(), OrganizationIssuer: apitest.RandomUUID(),
			OrganizationMapping: apitest.RandomUUID(), OrganizationUser: apitest.RandomUUID(), SupportAction: apitest.RandomUUID(), Credential: apitest.RandomUUID(),
			OrganizationKey: apitest.NoOrganizationKey}
	}
	prefix := "/v1/organizations/{organization}"
	walked := 0
	for _, op := range adminapi.Operations {
		if !strings.HasPrefix(op.Path, prefix) || organizationOperations13_1[op.ID] || slices.Contains(organizationOperations13_3, op.ID) || slices.Contains(organizationOperations13_4, op.ID) || slices.Contains(organizationOperations15_3, op.ID) || slices.Contains(organizationOperations15_4, op.ID) || slices.Contains(organizationExportOperations, op.ID) {
			continue
		}
		if !known[op.ID] {
			t.Errorf("operation %s under %s has no entry in the test of T-1513", op.ID, prefix)
			continue
		}
		walked++
		same := func(what string, x, y *apitest.Response) {
			t.Helper()
			if x.Status != y.Status || x.Problem() != y.Problem() {
				t.Errorf("%s: %s answers %d %s, an unknown one %d %s", op.ID, what, x.Status, x.Problem(), y.Status, y.Problem())
			}
		}
		// A's credential, B's identifiers.
		fp := paramsOf(b, wb)
		fp.Organization = a.ID
		foreign := apitest.CallFor(t, op, fp)
		unknown := apitest.CallFor(t, op, nothing(a))
		fr := a.Admin.Do(t, foreign.Method, foreign.Path, foreign.Body, newIdem())
		ur := a.Admin.Do(t, unknown.Method, unknown.Path, unknown.Body, newIdem())
		same("B's identifiers", fr, ur)
		if strings.Contains(op.Path, "{") && strings.Count(op.Path, "{") > 1 && fr.Status != http.StatusNotFound {
			t.Errorf("%s: B's identifiers on A's path answer %d", op.ID, fr.Status)
		}
		// A's credential on B's path equals an organization that does not exist.
		wrong := apitest.CallFor(t, op, paramsOf(b, wb))
		noOrg := nothing(b)
		noOrg.Organization = apitest.RandomUUID()
		none := apitest.CallFor(t, op, noOrg)
		same("B's organization", a.Admin.Do(t, wrong.Method, wrong.Path, wrong.Body, newIdem()), a.Admin.Do(t, none.Method, none.Path, none.Body, newIdem()))
		// B's credential on A's identifiers.
		back := apitest.CallFor(t, op, paramsOf(a, wa))
		same("B's credential on A's identifiers", b.Admin.Do(t, back.Method, back.Path, back.Body, newIdem()), b.Admin.Do(t, none.Method, none.Path, none.Body, newIdem()))
	}
	if walked != len(organizationOperations13_2) {
		t.Errorf("%d operations walked, %d expected", walked, len(organizationOperations13_2))
	}
}
