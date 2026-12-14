package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

const accounts = "/v1/platform-service-accounts"

// T-1500 is the platform service accounts: create, list, get, update the roles, disable and enable; an auditor changes
// none; no escalation; the audit rows of the platform; disabling before the completion of the upgrade is
// 409 upgrade_pending.
func TestPlatformServiceAccounts(t *testing.T) {
	apitest.Need(t, "C4", "createPlatformServiceAccount", "listPlatformServiceAccounts", "getPlatformServiceAccount",
		"updatePlatformServiceAccount", "disablePlatformServiceAccount", "enablePlatformServiceAccount")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	name := apitest.UniqueName("pa")
	acct := object(t, "create", admin.Do(t, http.MethodPost, accounts, map[string]any{"name": name, "roles": []string{"platform-auditor"}, "description": "ci"}, newIdem()), http.StatusCreated)
	id := text(acct, "id")
	if id == "" || text(acct, "name") != name || text(acct, "state") != "active" {
		t.Fatalf("created account: %v", acct)
	}
	if !hasItem(items(t, "list", admin.Do(t, http.MethodGet, accounts, nil, nil)), "id", id) {
		t.Error("the list does not hold the new account")
	}
	for _, ref := range []string{id, name} {
		if got := object(t, "get "+ref, admin.Do(t, http.MethodGet, accounts+"/"+ref, nil, nil), http.StatusOK); text(got, "id") != id {
			t.Errorf("get by %s: %v", ref, got)
		}
	}
	status(t, "unknown account", admin.Do(t, http.MethodGet, accounts+"/"+apitest.RandomUUID(), nil, nil), http.StatusNotFound)
	got := object(t, "update", admin.Do(t, http.MethodPatch, accounts+"/"+id, map[string]any{"roles": []string{"platform-admin"}, "description": "changed"}, nil), http.StatusOK)
	if text(got, "description") != "changed" {
		t.Errorf("update: %v", got)
	}

	// An auditor reads and changes nothing; its own account cannot grant what it does not hold.
	_, auditor := api.NewPlatformServiceAccount(t, "platform-auditor")
	status(t, "auditor lists", auditor.Do(t, http.MethodGet, accounts, nil, nil), http.StatusOK)
	status(t, "auditor creates", auditor.Do(t, http.MethodPost, accounts, map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-admin"}}, newIdem()), http.StatusForbidden)
	status(t, "auditor updates", auditor.Do(t, http.MethodPatch, accounts+"/"+id, map[string]any{"description": "x"}, nil), http.StatusForbidden)
	status(t, "auditor disables", auditor.Do(t, http.MethodPost, accounts+"/"+id+"/disable", map[string]any{}, nil), http.StatusForbidden)
	status(t, "a role that does not exist", admin.Do(t, http.MethodPost, accounts, map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"nobody"}}, newIdem()), http.StatusBadRequest, "invalid_request")

	// Before the completion a v0.4 instance would not follow a disabled account.
	status(t, "disable before the completion", admin.Do(t, http.MethodPost, accounts+"/"+id+"/disable", map[string]any{}, nil), http.StatusConflict, "upgrade_pending")
	api.DB.CompleteUpgrade(t)
	object(t, "disable", admin.Do(t, http.MethodPost, accounts+"/"+id+"/disable", map[string]any{}, nil), http.StatusOK)
	if got := object(t, "get", admin.Do(t, http.MethodGet, accounts+"/"+id, nil, nil), http.StatusOK); text(got, "state") != "disabled" {
		t.Errorf("state after disable: %v", got)
	}
	object(t, "enable", admin.Do(t, http.MethodPost, accounts+"/"+id+"/enable", map[string]any{}, nil), http.StatusOK)

	var created, disabled bool
	for _, row := range api.DB.PlatformAuditRows(t) {
		if strings.Contains(row.Raw, id) && strings.Contains(row.Action, "service_account") {
			created = created || strings.Contains(row.Action, "creat")
			disabled = disabled || strings.Contains(row.Action, "disabl")
		}
	}
	if !created || !disabled {
		t.Errorf("platform audit rows: created %v, disabled %v", created, disabled)
	}
}

// T-1501 is the platform keys: with service_account; without it (the body of v0.4) an administrator account
// key-<key id> is created; the key of a disabled account is refused.
func TestPlatformKeysOfAccounts(t *testing.T) {
	apitest.Need(t, "C4", "createPlatformServiceAccount", "createPlatformKey")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	acct := object(t, "create account", admin.Do(t, http.MethodPost, accounts, map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-auditor"}}, newIdem()), http.StatusCreated)
	key := object(t, "key of the account", admin.Do(t, http.MethodPost, "/v1/platform-keys", map[string]any{"service_account": text(acct, "id"), "description": "ci"}, newIdem()), http.StatusCreated)
	secret := text(key, "secret")
	if secret == "" {
		t.Fatalf("no secret in %v", key)
	}
	api.Track(secret)
	asAccount := &apitest.Caller{API: api, Key: secret, Name: "platform-auditor"}
	status(t, "the auditor's key reads", asAccount.Do(t, http.MethodGet, accounts, nil, nil), http.StatusOK)
	status(t, "the auditor's key writes", asAccount.Do(t, http.MethodPost, accounts, map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-auditor"}}, newIdem()), http.StatusForbidden)
	list := admin.Do(t, http.MethodGet, "/v1/platform-keys", nil, nil)
	noSecret(t, "list of keys", list, secret)
	if !strings.Contains(string(list.Body), text(acct, "id")) && !strings.Contains(string(list.Body), text(acct, "name")) {
		t.Error("the list of keys does not name the account of the key")
	}

	// The body of v0.4: no service_account.
	old := object(t, "a key as v0.4 asks for it", admin.Do(t, http.MethodPost, "/v1/platform-keys", map[string]any{"description": "v0.4 client"}, newIdem()), http.StatusCreated)
	if text(old, "secret") == "" {
		t.Fatalf("no secret in %v", old)
	}
	api.Track(text(old, "secret"))
	var generated bool
	for _, a := range items(t, "accounts", admin.Do(t, http.MethodGet, accounts, nil, nil)) {
		if strings.HasPrefix(text(a, "name"), "key-") {
			generated = true
			if roles, _ := a["roles"].([]any); len(roles) != 1 || roles[0] != "platform-admin" {
				t.Errorf("the account of a key with no account holds %v, want platform-admin", a["roles"])
			}
		}
	}
	if !generated {
		t.Error("no account key-<key id> was created")
	}

	api.DB.CompleteUpgrade(t)
	object(t, "disable", admin.Do(t, http.MethodPost, accounts+"/"+text(acct, "id")+"/disable", map[string]any{}, nil), http.StatusOK)
	status(t, "the key of a disabled account", asAccount.Do(t, http.MethodGet, accounts, nil, nil), http.StatusUnauthorized)
}

// T-1502 is the platform subject mappings: create, list, get, delete; a second mapping of one identity is 409
// identity_already_mapped; a mapping on a legacy issuer is 409 issuer_legacy.
func TestPlatformSubjectMappings(t *testing.T) {
	apitest.Need(t, "C4", "createPlatformSubjectMapping", "listPlatformSubjectMappings", "getPlatformSubjectMapping", "deletePlatformSubjectMapping")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	acct, _ := api.NewPlatformServiceAccount(t, "platform-auditor")
	issuer := object(t, "issuer", admin.Do(t, http.MethodPost, "/v1/platform-issuers", map[string]any{"name": apitest.UniqueName("pi"),
		"issuer": "https://" + apitest.UniqueName("pi") + ".example.test", "audience": apitest.UniqueName("aud")}, newIdem()), http.StatusCreated)
	body := map[string]any{"issuer": text(issuer, "id"), "subject": "workload-1", "service_account": acct.ID}
	m := object(t, "create", admin.Do(t, http.MethodPost, "/v1/platform-subject-mappings", body, newIdem()), http.StatusCreated)
	id := text(m, "id")
	if !hasItem(items(t, "list", admin.Do(t, http.MethodGet, "/v1/platform-subject-mappings", nil, nil)), "id", id) {
		t.Error("the list does not hold the mapping")
	}
	object(t, "get", admin.Do(t, http.MethodGet, "/v1/platform-subject-mappings/"+id, nil, nil), http.StatusOK)
	status(t, "the same identity again", admin.Do(t, http.MethodPost, "/v1/platform-subject-mappings", body, newIdem()), http.StatusConflict, "identity_already_mapped")
	status(t, "delete", admin.Do(t, http.MethodDelete, "/v1/platform-subject-mappings/"+id, nil, nil), http.StatusNoContent)
	status(t, "get after delete", admin.Do(t, http.MethodGet, "/v1/platform-subject-mappings/"+id, nil, nil), http.StatusNotFound)

	// A legacy platform issuer (one that lists a tenant) takes no mapping of the new kind.
	tid, _ := api.TenantsOrganization(t).Tenant(t, apitest.UniqueName("legacy"))
	legacy := api.DB.SeedPlatformIssuer(t, apitest.UniqueName("legacy"), mustTenantID(t, tid))
	status(t, "a mapping on a legacy issuer", admin.Do(t, http.MethodPost, "/v1/platform-subject-mappings",
		map[string]any{"issuer": legacy, "subject": "x", "service_account": acct.ID}, newIdem()), http.StatusConflict, "issuer_legacy")
}

// T-1503 is the platform issuers: created without tenant_claim; putPlatformIssuerTenant is gone;
// convertPlatformIssuer answers each reason; listLegacyIdentities lists what stays.
func TestPlatformIssuersOfPrograms(t *testing.T) {
	apitest.Need(t, "C4", "convertPlatformIssuer", "listLegacyIdentities")
	apitest.Gone(t, "putPlatformIssuerTenant")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	created := admin.Do(t, http.MethodPost, "/v1/platform-issuers", map[string]any{"name": apitest.UniqueName("pi"),
		"issuer": "https://" + apitest.UniqueName("pi") + ".example.test", "audience": apitest.UniqueName("aud")}, newIdem())
	status(t, "an issuer with no tenant_claim", created, http.StatusCreated)
	if got := admin.Do(t, http.MethodPut, "/v1/platform-issuers/"+text(object(t, "again", created, http.StatusCreated), "id")+"/tenants/"+apitest.RandomUUID(), map[string]any{}, nil); got.Status != http.StatusNotFound && got.Status != http.StatusMethodNotAllowed {
		t.Errorf("putPlatformIssuerTenant: %d, want it gone", got.Status)
	}

	w := api.DB.SeedLegacyWorld(t)
	before := items(t, "legacy before", admin.Do(t, http.MethodGet, "/v1/identity/legacy", nil, nil))
	if !hasItem(before, "reason", "pending") {
		t.Errorf("before the completion the issuer of one tenant is pending: %v", before)
	}
	status(t, "convert before the completion", admin.Do(t, http.MethodPost, "/v1/platform-issuers/"+w.OneTenant.ID+"/convert", map[string]any{}, nil), http.StatusConflict, "upgrade_pending")
	api.DB.CompleteUpgrade(t)
	rowsBefore := len(api.DB.PlatformAuditRows(t))
	conv := admin.Do(t, http.MethodPost, "/v1/platform-issuers/"+w.OneTenant.ID+"/convert", map[string]any{}, nil)
	status(t, "convert after the completion", conv, http.StatusOK)
	convRequest := conv.Header.Get("X-Pandokos-Request-Id")
	var convertAudit *dbtest.AuditRow
	for _, a := range api.DB.PlatformAuditRows(t)[rowsBefore:] {
		if a.Action == "platform_issuer.convert" {
			convertAudit = &a
		}
	}
	if convertAudit == nil {
		t.Fatal("the conversion writes no platform_issuer.convert row for the caller")
	}
	if convertAudit.ActorType == "host" || convertAudit.ActorType == "" || convertAudit.ResourceID != w.OneTenant.ID || convertAudit.RequestID != convRequest {
		t.Errorf("the row of the conversion: %+v, request %q", *convertAudit, convRequest)
	}
	for _, k := range []string{"issuer", "organization"} {
		if text(convertAudit.Detail, k) == "" {
			t.Errorf("the detail of the conversion has no %s: %v", k, convertAudit.Detail)
		}
	}
	if _, err := api.DB.Open(t, store.RoleWorker).ConvertIdentity(t.Context()); err != nil {
		t.Fatal(err)
	}
	for id, reason := range map[string]string{
		w.TwoOrgs.ID: "several_organizations", w.SameIdentity.ID: "identity_in_several_tenants",
	} {
		r := admin.Do(t, http.MethodPost, "/v1/platform-issuers/"+id+"/convert", map[string]any{}, nil)
		status(t, "convert "+reason, r, http.StatusConflict, "issuer_not_convertible")
		if got := string(r.Body); !strings.Contains(got, reason) {
			t.Errorf("the problem of %s does not carry the reason: %s", reason, got)
		}
	}
	legacy := items(t, "legacy after", admin.Do(t, http.MethodGet, "/v1/identity/legacy", nil, nil))
	for _, kind := range []string{"platform_issuer", "identity", "federated_users"} {
		if !hasItem(legacy, "kind", kind) {
			t.Errorf("the list of what stays has no %s: %v", kind, legacy)
		}
	}
	status(t, "the auditor lists", func() *apitest.Response {
		_, aud := api.NewPlatformServiceAccount(t, "platform-auditor")
		return aud.Do(t, http.MethodGet, "/v1/identity/legacy", nil, nil)
	}(), http.StatusOK)
}

// A platform issuer holds no tenant claim as the sentinel "-" in the database; the API never takes it as a claim, and
// an empty tenant_claim in a PATCH clears the claim.
func TestPlatformIssuerTenantClaimSentinel(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	body := func(claim any) map[string]any {
		return map[string]any{"name": apitest.UniqueName("pi"), "issuer": "https://" + apitest.UniqueName("pi") + ".example.test",
			"audience": apitest.UniqueName("aud"), "tenant_claim": claim}
	}
	rejected := admin.Do(t, http.MethodPost, "/v1/platform-issuers", body("-"), newIdem())
	status(t, "create with the sentinel", rejected, http.StatusBadRequest, "invalid_request")
	if !strings.Contains(string(rejected.Body), "tenant_claim") {
		t.Errorf("the problem does not name tenant_claim: %s", rejected.Body)
	}
	created := object(t, "create", admin.Do(t, http.MethodPost, "/v1/platform-issuers", body("org"), newIdem()), http.StatusCreated)
	id := text(created, "id")
	status(t, "patch with the sentinel", admin.Do(t, http.MethodPatch, "/v1/platform-issuers/"+id, map[string]any{"tenant_claim": "-"}, nil), http.StatusBadRequest, "invalid_request")
	cleared := object(t, "clear", admin.Do(t, http.MethodPatch, "/v1/platform-issuers/"+id, map[string]any{"tenant_claim": ""}, nil), http.StatusOK)
	if got := text(cleared, "tenant_claim"); got != "" {
		t.Errorf("tenant_claim after the clearing: %q", got)
	}
	var stored string
	if err := api.DB.Super(t).QueryRow(t.Context(), `SELECT tenant_claim FROM pandokos.platform_issuer WHERE id = $1::uuid`, id).Scan(&stored); err != nil || stored != "-" {
		t.Errorf("the stored claim: %q, %v; want the sentinel", stored, err)
	}

	// An issuer that still lists tenants selects them by the claim: it cannot be cleared.
	tid, _ := api.TenantsOrganization(t).Tenant(t, apitest.UniqueName("legacy"))
	legacy := api.DB.SeedPlatformIssuer(t, apitest.UniqueName("legacy"), mustTenantID(t, tid))
	status(t, "clear on a legacy issuer", admin.Do(t, http.MethodPatch, "/v1/platform-issuers/"+legacy, map[string]any{"tenant_claim": ""}, nil), http.StatusConflict, "issuer_legacy")
}
