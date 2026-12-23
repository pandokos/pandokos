package admin_test

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// TestIdentityAudit is the audit step of every mutating operation that sprint 13.2 adds (the enumeration of
// TestEveryChangeIsAudited leaves them to this test): each writes the rows of section 5.11 in the logs that it
// names, and no row holds a secret that the call returned.
func TestIdentityAudit(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationAdministrator", "createOrganizationServiceAccount", "createOrganizationUser")
	api, org := apitest.NewOrganization(t)
	api.DB.CompleteUpgrade(t) // the disabling of an account and the deletion of an issuer wait for it
	plat := api.PlatformCaller()
	tid, _ := org.Tenant(t, "audited")
	tenantID := mustTenantID(t, tid)
	admin := api.PlatformCaller()
	platformAcct, _ := api.NewPlatformServiceAccount(t, "platform-auditor")
	platformIssuer := object(t, "platform issuer", admin.Do(t, http.MethodPost, "/v1/platform-issuers", map[string]any{"name": apitest.UniqueName("pi"),
		"issuer": "https://" + apitest.UniqueName("pi") + ".example.test", "audience": apitest.UniqueName("aud")}, newIdem()), http.StatusCreated)
	orgAcct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	person, _ := apitest.NewOrganizationUser(t, org, "organization-auditor")
	cred := api.Credential(t, tid, api.OwnerKey(t, tid), "openai", apitest.UniqueName("audited"))
	cred2 := api.Credential(t, tid, api.OwnerKey(t, tid), "openai", apitest.UniqueName("audited"))
	var secrets []string
	if r := api.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/connections", api.OwnerKey(t, tid), map[string]any{"name": "audited-oversight",
		"base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}}, nil); r.Status != http.StatusCreated {
		t.Fatalf("creating the connection: %d %s", r.Status, r.Body)
	}
	// Something for the revocation to destroy: one that finds nothing to do writes no row.
	if r := api.Do(t, http.MethodPut, "/v1/tenants/"+tid+"/connections/audited-oversight/credential", api.OwnerKey(t, tid),
		map[string]any{"secret": "a value of the audited connection"}, nil); r.Status != http.StatusOK {
		t.Fatalf("writing its credential: %d %s", r.Status, r.Body)
	}

	var created, mapping, userID, action, issuerToDelete string
	steps := []struct {
		op   string
		do   func() *apitest.Response
		want []string // log:action
	}{
		{"createOrganizationAdministrator", func() *apitest.Response {
			return plat.Do(t, http.MethodPost, org.Path("/administrators"), map[string]any{"name": apitest.UniqueName("adm")}, newIdem())
		}, []string{"organization:organization.administrator_create", "organization:organization_key.create", "organization:organization_service_account.create",
			"platform:organization.administrator_create", "platform:organization_key.create", "platform:organization_service_account.create"}},
		{"createPlatformServiceAccount", func() *apitest.Response {
			r := plat.Do(t, http.MethodPost, "/v1/platform-service-accounts", map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-auditor"}}, newIdem())
			created = text(object(t, "created", r, http.StatusCreated), "id")
			return r
		}, []string{"platform:platform_service_account.create"}},
		{"updatePlatformServiceAccount", func() *apitest.Response {
			return plat.Do(t, http.MethodPatch, "/v1/platform-service-accounts/"+created, map[string]any{"description": "changed"}, nil)
		}, []string{"platform:platform_service_account.update"}},
		{"disablePlatformServiceAccount", func() *apitest.Response {
			return plat.Do(t, http.MethodPost, "/v1/platform-service-accounts/"+created+"/disable", map[string]any{}, nil)
		}, []string{"platform:platform_service_account.disable"}},
		{"enablePlatformServiceAccount", func() *apitest.Response {
			return plat.Do(t, http.MethodPost, "/v1/platform-service-accounts/"+created+"/enable", map[string]any{}, nil)
		}, []string{"platform:platform_service_account.enable"}},
		{"createPlatformSubjectMapping", func() *apitest.Response {
			r := plat.Do(t, http.MethodPost, "/v1/platform-subject-mappings", map[string]any{"issuer": text(platformIssuer, "id"), "subject": "audited", "service_account": platformAcct.ID}, newIdem())
			mapping = text(object(t, "mapping", r, http.StatusCreated), "id")
			return r
		}, []string{"platform:platform_subject_mapping.create"}},
		{"deletePlatformSubjectMapping", func() *apitest.Response {
			return plat.Do(t, http.MethodDelete, "/v1/platform-subject-mappings/"+mapping, nil, nil)
		}, []string{"platform:platform_subject_mapping.delete"}},
		{"createOrganizationServiceAccount", func() *apitest.Response {
			r := org.Do(t, http.MethodPost, "/service-accounts", map[string]any{"name": apitest.UniqueName("oa"), "roles": []string{"organization-auditor"}}, newIdem())
			created = text(object(t, "created", r, http.StatusCreated), "id")
			return r
		}, []string{"organization:organization_service_account.create"}},
		{"updateOrganizationServiceAccount", func() *apitest.Response {
			return org.Do(t, http.MethodPatch, "/service-accounts/"+created, map[string]any{"description": "changed"}, nil)
		}, []string{"organization:organization_service_account.update"}},
		{"disableOrganizationServiceAccount", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/service-accounts/"+created+"/disable", map[string]any{}, nil)
		}, []string{"organization:organization_service_account.disable"}},
		{"enableOrganizationServiceAccount", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/service-accounts/"+created+"/enable", map[string]any{}, nil)
		}, []string{"organization:organization_service_account.enable"}},
		{"createOrganizationSubjectMapping", func() *apitest.Response {
			r := org.Do(t, http.MethodPost, "/subject-mappings", map[string]any{"issuer": issuer.ID, "subject": "audited", "service_account": orgAcct.ID}, newIdem())
			mapping = text(object(t, "mapping", r, http.StatusCreated), "id")
			return r
		}, []string{"organization:organization_subject_mapping.create"}},
		{"deleteOrganizationSubjectMapping", func() *apitest.Response {
			return org.Do(t, http.MethodDelete, "/subject-mappings/"+mapping, nil, nil)
		}, []string{"organization:organization_subject_mapping.delete"}},
		{"createOrganizationIssuer", func() *apitest.Response {
			n := apitest.UniqueName("idp")
			r := org.Do(t, http.MethodPost, "/token-issuers", map[string]any{"name": n, "issuer": "https://" + n + ".example.test", "audience": "aud-" + n}, newIdem())
			issuerToDelete = text(object(t, "issuer", r, http.StatusCreated), "id")
			return r
		}, []string{"organization:organization_issuer.create"}},
		{"updateOrganizationIssuer", func() *apitest.Response {
			return org.Do(t, http.MethodPatch, "/token-issuers/"+issuerToDelete, map[string]any{"description": "changed"}, nil)
		}, []string{"organization:organization_issuer.update"}},
		{"deleteOrganizationIssuer", func() *apitest.Response {
			return org.Do(t, http.MethodDelete, "/token-issuers/"+issuerToDelete, nil, nil)
		}, []string{"organization:organization_issuer.delete"}},
		{"createOrganizationUser", func() *apitest.Response {
			r := org.Do(t, http.MethodPost, "/users", map[string]any{"username": apitest.UniqueName("audited"), "roles": []string{"organization-auditor"}}, newIdem())
			out := object(t, "user", r, http.StatusCreated)
			userID = text(member(out, "user"), "id")
			secrets = append(secrets, text(out, "initial_password"))
			return r
		}, []string{"organization:organization_user.create"}},
		{"updateOrganizationUser", func() *apitest.Response {
			return org.Do(t, http.MethodPatch, "/users/"+userID, map[string]any{"display_name": "Renamed"}, nil)
		}, []string{"organization:organization_user.update"}},
		{"putOrganizationUserMembership", func() *apitest.Response {
			return org.Do(t, http.MethodPut, "/users/"+userID+"/tenants/"+tid, map[string]any{"roles": []string{"read-only"}}, nil)
		}, []string{"organization:organization_user.membership_set", "tenant:member.add"}},
		{"deleteOrganizationUserMembership", func() *apitest.Response {
			return org.Do(t, http.MethodDelete, "/users/"+userID+"/tenants/"+tid, nil, nil)
		}, []string{"organization:organization_user.membership_remove", "tenant:member.remove"}},
		{"disableOrganizationUser", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/users/"+userID+"/disable", map[string]any{}, nil)
		}, []string{"organization:organization_user.disable"}},
		{"enableOrganizationUser", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/users/"+userID+"/enable", map[string]any{}, nil)
		}, []string{"organization:organization_user.enable"}},
		{"resetOrganizationUserPassword", func() *apitest.Response {
			r := org.Do(t, http.MethodPost, "/users/"+person.ID+"/reset-password", map[string]any{"reason": "audited"}, nil)
			secrets = append(secrets, text(object(t, "reset", r, http.StatusOK), "initial_password"))
			return r
		}, []string{"organization:organization_user.password_reset"}},
		{"unlockOrganizationUser", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/users/"+person.ID+"/unlock", map[string]any{}, nil)
		}, []string{"organization:organization_user.unlock"}},
		{"revokeOrganizationUserSessions", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/users/"+person.ID+"/revoke-sessions", map[string]any{}, nil)
		}, []string{"organization:organization_user.sessions_revoke"}},
		{"openOrganizationSupportAction", func() *apitest.Response {
			r := org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions", map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem())
			action = text(object(t, "action", r, http.StatusCreated), "id")
			return r
		}, []string{"organization:support_action.open", "tenant:support_action.open"}},
		{"closeOrganizationSupportAction", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/tenants/"+tid+"/support-actions/"+action+"/close", map[string]any{"reason": "audited"}, nil)
		}, []string{"organization:support_action.close", "tenant:support_action.close"}},
		{"disableOrganizationTenantCredential", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/tenants/"+tid+"/credentials/"+cred.ID+"/disable", map[string]any{"reason": "audited"}, nil)
		}, []string{"tenant:credential.disable"}},
		{"revokeOrganizationTenantCredential", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/tenants/"+tid+"/credentials/"+cred2.ID+"/revoke", map[string]any{"reason": "audited"}, nil)
		}, []string{"tenant:credential.revoke"}},
		{"disableOrganizationTenantConnection", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/tenants/"+tid+"/connections/audited-oversight/disable", map[string]any{"reason": "audited"}, nil)
		}, []string{"tenant:connection.disable"}},
		{"revokeOrganizationTenantConnection", func() *apitest.Response {
			return org.Do(t, http.MethodPost, "/tenants/"+tid+"/connections/audited-oversight/revoke", map[string]any{"reason": "audited"}, nil)
		}, []string{"tenant:connection.revoke"}},
	}
	_ = tenantID

	rows := func() map[string]int {
		return map[string]int{
			"platform":     len(api.DB.PlatformAuditRows(t)),
			"organization": len(api.DB.OrganizationAuditRows(t, org.ID)),
			"tenant":       len(api.DB.AuditRows(t, tenantID)),
		}
	}
	covered := map[string]bool{}
	for _, s := range steps {
		covered[s.op] = true
		before := rows()
		if r := s.do(); r.Status/100 != 2 {
			t.Errorf("%s: %d %s", s.op, r.Status, r.Body)
			continue
		}
		var got []string
		for _, a := range api.DB.PlatformAuditRows(t)[before["platform"]:] {
			got = append(got, "platform:"+a.Action)
		}
		for _, a := range api.DB.OrganizationAuditRows(t, org.ID)[before["organization"]:] {
			got = append(got, "organization:"+a.Action)
		}
		for _, a := range api.DB.AuditRows(t, tenantID)[before["tenant"]:] {
			got = append(got, "tenant:"+a.Action)
		}
		sort.Strings(got)
		want := append([]string(nil), s.want...)
		sort.Strings(want)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s writes %v, want %v", s.op, got, want)
		}
	}
	logs := api.DB.AllAuditText(t)
	for _, secret := range secrets {
		if secret != "" && strings.Contains(logs, secret) {
			t.Errorf("an audit row holds a secret that a call returned")
		}
	}
	for op := range identityMutations {
		if !covered[op] && op != "convertPlatformIssuer" {
			t.Errorf("the operation %s is listed in identityMutations and has no step", op)
		}
	}
}
