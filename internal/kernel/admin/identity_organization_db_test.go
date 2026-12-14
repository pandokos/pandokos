package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// tenantAccount makes a service account in the tenant with its owner's key and returns its ID.
func tenantAccount(t *testing.T, api *apitest.API, tid string, roles ...string) string {
	t.Helper()
	if len(roles) == 0 {
		roles = []string{"inference"}
	}
	m := object(t, "tenant account", api.Owner(t, tid).Do(t, http.MethodPost, "/v1/tenants/"+tid+"/service-accounts",
		map[string]any{"name": apitest.UniqueName("sa"), "roles": roles}, nil), http.StatusCreated)
	return text(m, "id")
}

// T-1492 is the third exit test: an identity mapped in tenant A is refused in tenant B of the same organization and on
// an organization account (409 identity_already_mapped), and accepted in another organization under that
// organization's issuer.
func TestIdentityIsMappedOnce(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationIssuer", "createOrganizationSubjectMapping", "createOrganizationServiceAccount")
	api, org := apitest.NewOrganization(t)
	a, _ := org.Tenant(t, "a")
	b, _ := org.Tenant(t, "b")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	apitest.NewSubjectMapping(t, a, issuer, "workload", tenantAccount(t, api, a))

	mapIn := func(tid, account string) *apitest.Response {
		return api.Owner(t, tid).Do(t, http.MethodPost, "/v1/tenants/"+tid+"/subject-mappings",
			map[string]any{"issuer": issuer.ID, "subject": "workload", "service_account": account}, nil)
	}
	status(t, "the same identity in tenant B", mapIn(b, tenantAccount(t, api, b)), http.StatusConflict, "identity_already_mapped")
	status(t, "the same identity in tenant A again", mapIn(a, tenantAccount(t, api, a)), http.StatusConflict, "identity_already_mapped")
	acct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	status(t, "the same identity on an organization account", org.Do(t, http.MethodPost, "/subject-mappings",
		map[string]any{"issuer": issuer.ID, "subject": "workload", "service_account": acct.ID}, newIdem()), http.StatusConflict, "identity_already_mapped")

	other := api.Organization(t, apitest.UniqueName("org"), 5)
	otherTenant, _ := other.Tenant(t, "c")
	otherIssuer := apitest.NewOrganizationIssuer(t, other, apitest.IssuerOptions{})
	apitest.NewSubjectMapping(t, otherTenant, otherIssuer, "workload", tenantAccount(t, api, otherTenant))
}

// T-1504 is createOrganization with a service account (the key once) and with a user (the password once, to be
// changed), createOrganizationAdministrator for an adopted organization, and the logs of both.
func TestOrganizationAdministrators(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationAdministrator", "listOrganizationServiceAccounts")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()

	name := apitest.UniqueName("org")
	out := object(t, "with a service account", admin.Do(t, http.MethodPost, "/v1/organizations", map[string]any{"name": name, "max_tenants": 3,
		"administrator": map[string]any{"kind": "service_account", "name": "admin"}}, newIdem()), http.StatusCreated)
	key := member(out, "administrator_key")
	secret := text(key, "key")
	if secret == "" || out["administrator_user"] != nil {
		t.Fatalf("the administrator of an organization: %v", out)
	}
	api.Track(secret)
	orgID := text(member(out, "organization"), "id")
	asAdmin := &apitest.Caller{API: api, Key: secret, Name: "organization-admin"}
	accts := items(t, "accounts", asAdmin.Do(t, http.MethodGet, "/v1/organizations/"+orgID+"/service-accounts", nil, nil))
	if !hasItem(accts, "name", "admin") {
		t.Errorf("the organization has no account named admin: %v", accts)
	}

	// An organization user is an app_user with no tenant, which an instance of v0.4.1 reads as a platform-managed user:
	// none is made before the upgrade is complete.
	status(t, "an administrator user before the completion", admin.Do(t, http.MethodPost, "/v1/organizations", map[string]any{"name": apitest.UniqueName("org"), "max_tenants": 3,
		"administrator": map[string]any{"kind": "user", "username": "early"}}, newIdem()), http.StatusConflict, "upgrade_pending")
	status(t, "another administrator user before the completion", admin.Do(t, http.MethodPost, "/v1/organizations/"+orgID+"/administrators",
		map[string]any{"kind": "user", "username": "early"}, newIdem()), http.StatusConflict, "upgrade_pending")
	status(t, "an organization user before the completion", asAdmin.Do(t, http.MethodPost, "/v1/organizations/"+orgID+"/users",
		map[string]any{"username": "early", "roles": []string{"organization-auditor"}}, newIdem()), http.StatusConflict, "upgrade_pending")
	api.DB.CompleteUpgrade(t)

	userOrg := object(t, "with a user", admin.Do(t, http.MethodPost, "/v1/organizations", map[string]any{"name": apitest.UniqueName("org"), "max_tenants": 3,
		"administrator": map[string]any{"kind": "user", "username": "boss", "display_name": "The Boss"}}, newIdem()), http.StatusCreated)
	user := member(userOrg, "administrator_user")
	pw := text(user, "password")
	if text(user, "username") != "boss" || pw == "" || userOrg["administrator_key"] != nil {
		t.Fatalf("the administrator user: %v", userOrg)
	}
	orgName := text(member(userOrg, "organization"), "name")
	b := api.NewBrowser()
	if r := b.Do(t, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": orgName, "username": "boss", "password": pw}, nil); r.Status != 200 {
		t.Fatalf("sign-in of the administrator user: %d %s", r.Status, r.Body)
	}
	if got := object(t, "me", b.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusOK); got["must_change_password"] != true {
		t.Errorf("the generated password must be changed: %v", got)
	}

	// An organization that was adopted from a tenant has no administrator until one is created.
	tid := api.DB.SeedTenant(t, apitest.UniqueName("adopted"))
	api.DB.AdoptTenants(t)
	var adopted string
	api.DB.SuperQueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &adopted, tid.String())
	key2 := object(t, "administrator of an adopted organization", admin.Do(t, http.MethodPost, "/v1/organizations/"+adopted+"/administrators", map[string]any{}, newIdem()), http.StatusCreated)
	if text(member(key2, "administrator_key"), "key") == "" {
		t.Errorf("no key: %v", key2)
	}
	status(t, "an organization key creates one", asAdmin.Do(t, http.MethodPost, "/v1/organizations/"+orgID+"/administrators", map[string]any{}, newIdem()), http.StatusForbidden)

	var inPlatform, inOrganization bool
	for _, row := range api.DB.PlatformAuditRows(t) {
		inPlatform = inPlatform || strings.Contains(row.Raw, orgID) || strings.Contains(row.Raw, adopted)
	}
	for _, row := range api.DB.OrganizationAuditRows(t, adopted) {
		inOrganization = inOrganization || strings.Contains(row.Action, "administrator")
	}
	if !inPlatform || !inOrganization {
		t.Errorf("logs: platform %v, organization %v", inPlatform, inOrganization)
	}
	if strings.Contains(api.DB.AllAuditText(t), secret) || strings.Contains(api.DB.AllAuditText(t), pw) {
		t.Error("a secret is in an audit log")
	}
}

// T-1505 is the organization service accounts and keys: accounts as T-1500, a key needs an account, the list names
// it, a key is revoked; an auditor changes nothing.
func TestOrganizationServiceAccounts(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationServiceAccount", "listOrganizationServiceAccounts", "getOrganizationServiceAccount",
		"updateOrganizationServiceAccount", "disableOrganizationServiceAccount", "enableOrganizationServiceAccount")
	_, org := apitest.NewOrganization(t)
	name := apitest.UniqueName("oa")
	acct := object(t, "create", org.Do(t, http.MethodPost, "/service-accounts", map[string]any{"name": name, "roles": []string{"organization-auditor"}}, newIdem()), http.StatusCreated)
	id := text(acct, "id")
	if !hasItem(items(t, "list", org.Do(t, http.MethodGet, "/service-accounts", nil, nil)), "id", id) {
		t.Error("the list does not hold the account")
	}
	for _, ref := range []string{id, name} {
		object(t, "get "+ref, org.Do(t, http.MethodGet, "/service-accounts/"+ref, nil, nil), http.StatusOK)
	}
	status(t, "duplicate name", org.Do(t, http.MethodPost, "/service-accounts", map[string]any{"name": name, "roles": []string{"organization-auditor"}}, newIdem()), http.StatusConflict)
	status(t, "a tenant role", org.Do(t, http.MethodPost, "/service-accounts", map[string]any{"name": apitest.UniqueName("oa"), "roles": []string{"tenant-admin"}}, newIdem()), http.StatusBadRequest)
	object(t, "update", org.Do(t, http.MethodPatch, "/service-accounts/"+id, map[string]any{"roles": []string{"organization-admin"}}, nil), http.StatusOK)

	// A key needs an account.
	status(t, "a key with no account", org.Do(t, http.MethodPost, "/keys", map[string]any{"description": "x"}, newIdem()), http.StatusBadRequest)
	key := object(t, "a key of the account", org.Do(t, http.MethodPost, "/keys", map[string]any{"service_account": name, "description": "ci"}, newIdem()), http.StatusCreated)
	secret := text(key, "key")
	org.API.Track(secret)
	list := org.Do(t, http.MethodGet, "/keys", nil, nil)
	noSecret(t, "list of keys", list, secret)
	if !strings.Contains(string(list.Body), name) {
		t.Errorf("the list of keys does not name the account: %s", list.Body)
	}
	holder := &apitest.Caller{API: org.API, Key: secret}
	status(t, "the key of an administrator account", holder.Do(t, http.MethodGet, org.Path("/service-accounts"), nil, nil), http.StatusOK)
	object(t, "disable", org.Do(t, http.MethodPost, "/service-accounts/"+id+"/disable", map[string]any{}, nil), http.StatusOK)
	status(t, "the key of a disabled account", holder.Do(t, http.MethodGet, org.Path("/service-accounts"), nil, nil), http.StatusUnauthorized)
	object(t, "enable", org.Do(t, http.MethodPost, "/service-accounts/"+id+"/enable", map[string]any{}, nil), http.StatusOK)
	status(t, "revoke", org.Do(t, http.MethodPost, "/keys/"+secret[len("pdk_"):len("pdk_")+17]+"/revoke", map[string]any{}, nil), http.StatusOK)

	_, auditor := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	status(t, "auditor reads", auditor.Do(t, http.MethodGet, org.Path("/service-accounts"), nil, nil), http.StatusOK)
	status(t, "auditor writes", auditor.Do(t, http.MethodPost, org.Path("/service-accounts"), map[string]any{"name": apitest.UniqueName("oa"), "roles": []string{"organization-admin"}}, newIdem()), http.StatusForbidden)
	status(t, "auditor makes a key", auditor.Do(t, http.MethodPost, org.Path("/keys"), map[string]any{"service_account": name}, newIdem()), http.StatusForbidden)
}

// A tenant's limit rule on an identity of the issuer keeps the issuer: deleting it answers 409 issuer_in_use and
// removes nothing, and once the rule is gone the delete goes through.
func TestOrganizationIssuerInUse(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationIssuer", "deleteOrganizationIssuer")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "in-use")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	mapping := apitest.NewSubjectMapping(t, tid, issuer, "workload", tenantAccount(t, api, tid))
	var rule string
	if err := api.Super(t).QueryRow(t.Context(), `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, subject_mapping_id, metric, limit_value)
		VALUES ($1::uuid, 'key', $2::uuid, 'tokens_per_day', 1000) RETURNING id::text`, tid, mapping.ID).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	status(t, "delete while a rule names an identity", org.Do(t, http.MethodDelete, "/token-issuers/"+issuer.ID, nil, nil), http.StatusConflict, "issuer_in_use")
	object(t, "the issuer is still there", org.Do(t, http.MethodGet, "/token-issuers/"+issuer.ID, nil, nil), http.StatusOK)
	if n := api.DB.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE issuer_id = $1::uuid`, issuer.ID); n != 1 {
		t.Errorf("%d mappings after the refused delete, want 1", n)
	}
	if _, err := api.Super(t).Exec(t.Context(), `DELETE FROM pandokos.limit_rule WHERE id = $1::uuid`, rule); err != nil {
		t.Fatal(err)
	}
	status(t, "delete once the rule is gone", org.Do(t, http.MethodDelete, "/token-issuers/"+issuer.ID, nil, nil), http.StatusNoContent)
}

// T-1506 is the issuers of an organization: create, list, get, update, disable, delete with the count of its mappings;
// a duplicate pair is 409; the binding fields are validated as ADR 0087 says.
func TestOrganizationIssuers(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationIssuer", "listOrganizationIssuers", "getOrganizationIssuer", "updateOrganizationIssuer", "deleteOrganizationIssuer")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "issuers")
	body := map[string]any{"name": apitest.UniqueName("idp"), "issuer": "https://" + apitest.UniqueName("idp") + ".example.test", "audience": "aud-1"}
	created := object(t, "create", org.Do(t, http.MethodPost, "/token-issuers", body, newIdem()), http.StatusCreated)
	id := text(created, "id")
	if created["enabled"] != true || created["legacy"] == true {
		t.Errorf("created: %v", created)
	}
	if !hasItem(items(t, "list", org.Do(t, http.MethodGet, "/token-issuers", nil, nil)), "id", id) {
		t.Error("the list does not hold the issuer")
	}
	object(t, "get", org.Do(t, http.MethodGet, "/token-issuers/"+id, nil, nil), http.StatusOK)
	status(t, "the pair again", org.Do(t, http.MethodPost, "/token-issuers", map[string]any{"name": apitest.UniqueName("idp"), "issuer": body["issuer"], "audience": "aud-1"}, newIdem()), http.StatusConflict)
	other := api.Organization(t, apitest.UniqueName("org"), 5)
	status(t, "the pair in another organization", other.Do(t, http.MethodPost, "/token-issuers", map[string]any{"name": apitest.UniqueName("idp"), "issuer": body["issuer"], "audience": "aud-1"}, newIdem()), http.StatusConflict)

	// The binding fields: ADR 0087.
	status(t, "binding with no authorities", org.Do(t, http.MethodPatch, "/token-issuers/"+id, map[string]any{"require_certificate_binding": true}, nil), http.StatusBadRequest)
	status(t, "authorities that are not certificates", org.Do(t, http.MethodPatch, "/token-issuers/"+id, map[string]any{"client_certificate_authorities": "not a certificate"}, nil), http.StatusBadRequest)
	status(t, "an algorithm that is not allowed", org.Do(t, http.MethodPatch, "/token-issuers/"+id, map[string]any{"algorithms": []string{"none"}}, nil), http.StatusBadRequest)
	got := object(t, "disable", org.Do(t, http.MethodPatch, "/token-issuers/"+id, map[string]any{"enabled": false, "description": "off"}, nil), http.StatusOK)
	if got["enabled"] != false {
		t.Errorf("disabled: %v", got)
	}

	acct := tenantAccount(t, api, tid)
	issuer := apitest.Issuer{API: api, Org: org, ID: id, Name: text(created, "name"), Issuer: text(body, "issuer"), Audience: "aud-1"}
	apitest.NewSubjectMapping(t, tid, issuer, "someone", acct)
	if got := object(t, "get with a mapping", org.Do(t, http.MethodGet, "/token-issuers/"+id, nil, nil), http.StatusOK); got["mappings"] != float64(0) {
		t.Errorf("the count of the organization's own mappings: %v (a tenant's mapping is not counted)", got["mappings"])
	}
	status(t, "delete", org.Do(t, http.MethodDelete, "/token-issuers/"+id, nil, nil), http.StatusNoContent)
	status(t, "get after delete", org.Do(t, http.MethodGet, "/token-issuers/"+id, nil, nil), http.StatusNotFound)
	if n := api.DB.Count(t, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE issuer_id = $1::uuid`, id); n != 0 {
		t.Errorf("%d mappings left after the issuer was deleted", n)
	}
	status(t, "an auditor creates", func() *apitest.Response {
		_, c := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
		return c.Do(t, http.MethodPost, org.Path("/token-issuers"), body, newIdem())
	}(), http.StatusForbidden)
}

// T-1507 is the subject mappings of an organization: onto its own accounts; a tenant's account cannot be named; the list
// holds no tenant mapping.
func TestOrganizationSubjectMappings(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationSubjectMapping", "listOrganizationSubjectMappings", "getOrganizationSubjectMapping", "deleteOrganizationSubjectMapping")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "mappings")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	acct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	body := map[string]any{"issuer": issuer.ID, "subject": "ops", "service_account": acct.ID}
	m := object(t, "create", org.Do(t, http.MethodPost, "/subject-mappings", body, newIdem()), http.StatusCreated)
	id := text(m, "id")
	object(t, "get", org.Do(t, http.MethodGet, "/subject-mappings/"+id, nil, nil), http.StatusOK)
	status(t, "the same identity again", org.Do(t, http.MethodPost, "/subject-mappings", body, newIdem()), http.StatusConflict, "identity_already_mapped")

	tenantAcct := tenantAccount(t, api, tid)
	r := org.Do(t, http.MethodPost, "/subject-mappings", map[string]any{"issuer": issuer.ID, "subject": "x", "service_account": tenantAcct}, newIdem())
	if r.Status != http.StatusNotFound && r.Status != http.StatusUnprocessableEntity {
		t.Errorf("an account of a tenant: %d %s", r.Status, r.Body)
	}
	tm := apitest.NewSubjectMapping(t, tid, issuer, "tenant-subject", tenantAcct)
	list := items(t, "list", org.Do(t, http.MethodGet, "/subject-mappings", nil, nil))
	if !hasItem(list, "id", id) || hasItem(list, "id", tm.ID) {
		t.Errorf("the list holds the tenant's mapping or lacks the organization's: %v", list)
	}
	status(t, "the tenant's mapping by the organization", org.Do(t, http.MethodGet, "/subject-mappings/"+tm.ID, nil, nil), http.StatusNotFound)
	status(t, "delete", org.Do(t, http.MethodDelete, "/subject-mappings/"+id, nil, nil), http.StatusNoContent)
	status(t, "delete again", org.Do(t, http.MethodDelete, "/subject-mappings/"+id, nil, nil), http.StatusNotFound)
}

// T-1508 is the tenant's side: it reads the issuers of its organization, the three removed operations are gone and no
// tenant role holds their permissions, it creates, lists and deletes mappings that name an organization issuer, and
// another organization's issuer is unknown.
func TestTenantOfAnOrganizationMapsIdentities(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationIssuer", "listTokenIssuers")
	for _, id := range []string{"createTokenIssuer", "updateTokenIssuer", "deleteTokenIssuer"} {
		apitest.Gone(t, id)
	}
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "tenant-side")
	owner := api.Owner(t, tid)
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	if !hasItem(items(t, "issuers of the organization", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/token-issuers", nil, nil)), "id", issuer.ID) {
		t.Error("the tenant does not read the issuer of its organization")
	}
	object(t, "get", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/token-issuers/"+issuer.ID, nil, nil), http.StatusOK)
	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
		path := "/v1/tenants/" + tid + "/token-issuers"
		if method != http.MethodPost {
			path += "/" + issuer.ID
		}
		if r := owner.Do(t, method, path, map[string]any{"name": "x", "issuer": "https://x.example.test", "audience": "x"}, nil); r.Status != http.StatusMethodNotAllowed && r.Status != http.StatusNotFound {
			t.Errorf("%s on the tenant's issuers: %d, want the operation gone", method, r.Status)
		}
	}
	perms := owner.Do(t, http.MethodGet, "/v1/permissions", nil, nil)
	for _, gone := range []string{"token_issuer:write", "token_issuer:delete"} {
		if strings.Contains(string(perms.Body), gone) {
			t.Errorf("%s is still a permission", gone)
		}
	}

	acct := tenantAccount(t, api, tid)
	m := apitest.NewSubjectMapping(t, tid, issuer, "tenant-subject", acct)
	if !hasItem(items(t, "mappings", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/subject-mappings", nil, nil)), "id", m.ID) {
		t.Error("the tenant's list lacks its mapping")
	}
	status(t, "delete", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/subject-mappings/"+m.ID, nil, nil), http.StatusOK)

	other := api.Organization(t, apitest.UniqueName("org"), 5)
	foreign := apitest.NewOrganizationIssuer(t, other, apitest.IssuerOptions{})
	unknown := owner.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": apitest.RandomUUID(), "subject": "s", "service_account": acct}, nil)
	foreignR := owner.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/subject-mappings", map[string]any{"issuer": foreign.ID, "subject": "s", "service_account": acct}, nil)
	if foreignR.Status != unknown.Status || foreignR.Problem() != unknown.Problem() || foreignR.Status < 400 {
		t.Errorf("another organization's issuer answers %d %s, an unknown one %d %s", foreignR.Status, foreignR.Problem(), unknown.Status, unknown.Problem())
	}
	status(t, "the foreign issuer is not readable", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/token-issuers/"+foreign.ID, nil, nil), http.StatusNotFound)
}

// T-1509 is the mirrored rows: before the completion they are read with legacy: true and refuse changes with
// 409 upgrade_pending; after it they change.
func TestMirroredRowsBeforeCompletion(t *testing.T) {
	apitest.Need(t, "C5", "listOrganizationIssuers", "updateOrganizationIssuer", "deleteOrganizationIssuer")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "mirrored")
	mine := mustTenantID(t, tid)
	li := api.DB.SeedLegacyIssuer(t, dbtest.LegacyTenantIssuer, mine)
	acct := tenantAccount(t, api, tid)
	lm := api.DB.SeedLegacyMapping(t, li, mine, acct, "legacy-subject")
	if _, err := api.DB.Open(t, store.RoleWorker).ConvertIdentity(t.Context()); err != nil {
		t.Fatal(err)
	}

	got := object(t, "get", org.Do(t, http.MethodGet, "/token-issuers/"+li.ID, nil, nil), http.StatusOK)
	if got["legacy"] != true {
		t.Errorf("a mirrored issuer is read with legacy: true: %v", got)
	}
	owner := api.Owner(t, tid)
	if !hasItem(items(t, "mappings", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/subject-mappings", nil, nil)), "id", lm) {
		t.Error("the mirrored mapping is not listed in the tenant")
	}
	status(t, "update", org.Do(t, http.MethodPatch, "/token-issuers/"+li.ID, map[string]any{"description": "mine"}, nil), http.StatusConflict, "upgrade_pending")
	status(t, "delete", org.Do(t, http.MethodDelete, "/token-issuers/"+li.ID, nil, nil), http.StatusConflict, "upgrade_pending")
	status(t, "delete the mapping", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/subject-mappings/"+lm, nil, nil), http.StatusConflict, "upgrade_pending")

	api.DB.CompleteUpgrade(t)
	if _, err := api.DB.Open(t, store.RoleWorker).ConvertIdentity(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := object(t, "get after completion", org.Do(t, http.MethodGet, "/token-issuers/"+li.ID, nil, nil), http.StatusOK); got["legacy"] == true {
		t.Errorf("legacy after the completion: %v", got)
	}
	object(t, "update after completion", org.Do(t, http.MethodPatch, "/token-issuers/"+li.ID, map[string]any{"description": "mine"}, nil), http.StatusOK)
	status(t, "delete the mapping after completion", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/subject-mappings/"+lm, nil, nil), http.StatusOK)
}

// supportHeader is the header that carries the support action of an organization on a tenant's routes; the name is an
// assumption of the tests until part C7 fixes it.
const supportHeader = "X-Pandokos-Support-Action"

// T-1510 is the support actions of an organization: open, list, get, close; the organization acts in the tenant with
// the header and only with the carried permissions; the rows are in the tenant's log; the tenant ends an action; the
// platform reads it.
func TestOrganizationSupportActions(t *testing.T) {
	apitest.Need(t, "C7", "openOrganizationSupportAction", "listOrganizationSupportActions", "getOrganizationSupportAction", "closeOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "support")
	other, _ := org.Tenant(t, "other-support")
	base := "/tenants/" + tid + "/support-actions"
	act := object(t, "open", org.Do(t, http.MethodPost, base, map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
	id := text(act, "id")
	if text(act, "organization_id") != org.ID {
		t.Errorf("the action does not name the organization: %v", act)
	}
	if !hasItem(items(t, "list", org.Do(t, http.MethodGet, base, nil, nil)), "id", id) {
		t.Error("the list does not hold the action")
	}
	object(t, "get", org.Do(t, http.MethodGet, base+"/"+id, nil, nil), http.StatusOK)
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "foreign")
	status(t, "open in another organization's tenant", org.Do(t, http.MethodPost, "/tenants/"+foreignTenant+"/support-actions",
		map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusNotFound)

	hdr := http.Header{supportHeader: {id}}
	status(t, "a read with the carried permission", org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members", nil, hdr), http.StatusOK)
	status(t, "a write that was not carried", org.Admin.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/service-accounts", map[string]any{"name": apitest.UniqueName("sa"), "roles": []string{"inference"}}, hdr), http.StatusForbidden)
	status(t, "another tenant of the organization", org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+other+"/members", nil, hdr), http.StatusForbidden)
	var inTenantLog bool
	for _, row := range api.DB.AuditRows(t, mustTenantID(t, tid)) {
		inTenantLog = inTenantLog || row.SupportActionID == id
	}
	if !inTenantLog {
		t.Error("no row of the tenant's log carries the action")
	}
	status(t, "the tenant reads it", api.Owner(t, tid).Do(t, http.MethodGet, "/v1/tenants/"+tid+"/support-actions/"+id, nil, nil), http.StatusOK)
	status(t, "the platform reads it", api.PlatformCaller().Do(t, http.MethodGet, "/v1/tenant-support/"+tid+"/actions/"+id, nil, nil), http.StatusOK)

	closed := object(t, "close", org.Do(t, http.MethodPost, base+"/"+id+"/close", map[string]any{}, nil), http.StatusOK)
	if closed["closed_at"] == nil {
		t.Errorf("closed: %v", closed)
	}
	status(t, "a read after the close", org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members", nil, hdr), http.StatusForbidden)

	second := object(t, "open again", org.Do(t, http.MethodPost, base, map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
	status(t, "the tenant ends it", api.Owner(t, tid).Do(t, http.MethodPost, "/v1/tenants/"+tid+"/support-actions/"+text(second, "id")+"/end", map[string]any{}, nil), http.StatusOK)

	_, auditor := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	status(t, "an auditor reads", auditor.Do(t, http.MethodGet, org.Path(base), nil, nil), http.StatusOK)
	status(t, "an auditor opens", auditor.Do(t, http.MethodPost, org.Path(base), map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusForbidden)
}

// T-1511 is the credential oversight of an organization in its tenants: list, get, disable and revoke with a reason; no
// secret in any answer; the audit rows are in the tenant's log.
func TestOrganizationCredentialOversight(t *testing.T) {
	apitest.Need(t, "C7", "listOrganizationTenantCredentials", "getOrganizationTenantCredential", "disableOrganizationTenantCredential", "revokeOrganizationTenantCredential")
	api, org := apitest.NewOrganization(t)
	tid, key := org.Tenant(t, "credentials")
	cat := api.Catalog(t)
	cred := api.Credential(t, tid, key, cat.Provider.Name, apitest.UniqueName("cred"))
	base := "/tenants/" + tid + "/credentials"

	list := org.Do(t, http.MethodGet, base, nil, nil)
	noSecret(t, "list", list, "sk-")
	if !hasItem(items(t, "list", list), "id", cred.ID) {
		t.Errorf("the list does not hold the credential: %s", list.Body)
	}
	one := org.Do(t, http.MethodGet, base+"/"+cred.ID, nil, nil)
	status(t, "get", one, http.StatusOK)
	noSecret(t, "get", one, "sk-")
	status(t, "a reason is required", org.Do(t, http.MethodPost, base+"/"+cred.ID+"/disable", map[string]any{}, nil), http.StatusBadRequest)
	reason := apitest.Reason("disable")
	status(t, "disable", org.Do(t, http.MethodPost, base+"/"+cred.ID+"/disable", map[string]any{"reason": reason}, nil), http.StatusOK)
	status(t, "revoke", org.Do(t, http.MethodPost, base+"/"+cred.ID+"/revoke", map[string]any{"reason": apitest.Reason("revoke")}, nil), http.StatusOK)
	var rows int
	for _, row := range api.DB.AuditRows(t, mustTenantID(t, tid)) {
		if row.ResourceID == cred.ID && (strings.Contains(row.Action, "disable") || strings.Contains(row.Action, "revoke")) && row.ActorType != "" {
			rows++
		}
	}
	if rows < 2 {
		t.Errorf("%d audit rows of the tenant for the disable and the revoke, want 2", rows)
	}
	other := api.Organization(t, apitest.UniqueName("org"), 5)
	status(t, "another organization", other.Do(t, http.MethodGet, base+"/"+cred.ID, nil, nil), http.StatusNotFound)
	_, auditor := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	status(t, "an auditor reads", auditor.Do(t, http.MethodGet, org.Path(base), nil, nil), http.StatusOK)
	status(t, "an auditor revokes", auditor.Do(t, http.MethodPost, org.Path(base+"/"+cred.ID+"/revoke"), map[string]any{"reason": "x"}, nil), http.StatusForbidden)
}

// T-1514 is idempotency: a create of the new operations answers the same twice with one key and does not create twice;
// another body under the same key is 422 idempotency_key_reused.
func TestIdentityCreatesAreIdempotent(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationServiceAccount", "createOrganizationIssuer", "createOrganizationSubjectMapping", "createPlatformServiceAccount", "createPlatformSubjectMapping")
	api, org := apitest.NewOrganization(t)
	acct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	n := apitest.UniqueName("n")
	cases := []struct {
		name string
		do   func(h http.Header, body map[string]any) *apitest.Response
		body map[string]any
		diff map[string]any
		rows string
	}{
		{"organization account", func(h http.Header, b map[string]any) *apitest.Response {
			return org.Do(t, http.MethodPost, "/service-accounts", b, h)
		},
			map[string]any{"name": n + "-a", "roles": []string{"organization-auditor"}}, map[string]any{"name": n + "-b", "roles": []string{"organization-auditor"}},
			`SELECT count(*)::int FROM pandokos.organization_service_account WHERE name = '` + n + `-a'`},
		{"organization issuer", func(h http.Header, b map[string]any) *apitest.Response {
			return org.Do(t, http.MethodPost, "/token-issuers", b, h)
		},
			map[string]any{"name": n + "-i", "issuer": "https://" + n + ".example.test", "audience": "a"}, map[string]any{"name": n + "-j", "issuer": "https://" + n + "-2.example.test", "audience": "a"},
			`SELECT count(*)::int FROM pandokos.organization_issuer WHERE name = '` + n + `-i'`},
		{"organization mapping", func(h http.Header, b map[string]any) *apitest.Response {
			return org.Do(t, http.MethodPost, "/subject-mappings", b, h)
		},
			map[string]any{"issuer": issuer.ID, "subject": n, "service_account": acct.ID}, map[string]any{"issuer": issuer.ID, "subject": n + "-2", "service_account": acct.ID},
			`SELECT count(*)::int FROM pandokos.identity_mapping WHERE subject = '` + n + `'`},
		{"platform account", func(h http.Header, b map[string]any) *apitest.Response {
			return api.PlatformCaller().Do(t, http.MethodPost, accounts, b, h)
		},
			map[string]any{"name": n + "-p", "roles": []string{"platform-auditor"}}, map[string]any{"name": n + "-q", "roles": []string{"platform-auditor"}},
			`SELECT count(*)::int FROM pandokos.platform_service_account WHERE name = '` + n + `-p'`},
	}
	for _, c := range cases {
		h := http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}}
		first := c.do(h, c.body)
		status(t, c.name+" first", first, http.StatusCreated)
		second := c.do(h, c.body)
		status(t, c.name+" replay", second, http.StatusCreated)
		if string(first.Body) != string(second.Body) && !strings.Contains(string(second.Body), text(mustObject(t, first), "id")) {
			t.Errorf("%s: the replay answers another body", c.name)
		}
		if got := api.DB.Count(t, c.rows); got != 1 {
			t.Errorf("%s: %d rows after a replay, want 1", c.name, got)
		}
		status(t, c.name+" with another body", c.do(h, c.diff), http.StatusUnprocessableEntity, "idempotency_key_reused")
	}
}

func mustObject(t *testing.T, r *apitest.Response) map[string]any {
	t.Helper()
	var m map[string]any
	r.JSON(t, &m)
	return m
}
