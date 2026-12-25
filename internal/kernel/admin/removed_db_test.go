package admin_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// removedMembers returns the paths of the members of an answer that v1.0.0 removes.
func removedMembers(t *testing.T, what string, r *apitest.Response) []string {
	t.Helper()
	var v any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		t.Fatalf("%s: %d %s: %v", what, r.Status, r.Body, err)
	}
	var out []string
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if k == "legacy" || k == "role" || k == "tenant_claim" {
					out = append(out, path+"."+k)
				}
				walk(path+"."+k, e)
			}
		case []any:
			for _, e := range x {
				walk(path+"[]", e)
			}
		}
	}
	walk(what, v)
	slices.Sort(out)
	return slices.Compact(out)
}

// refusesMember expects a 400 invalid_request that names the member.
func refusesMember(t *testing.T, what string, r *apitest.Response, member string) {
	t.Helper()
	if r.Status != http.StatusBadRequest {
		t.Errorf("%s: status %d, want 400 naming %s\n%s", what, r.Status, member, r.Body)
		return
	}
	invalidOn(t, what, r, member)
}

// TestRemovedFromTheAPI is T-2107: one case for each row of the table of what the administration API loses.
func TestRemovedFromTheAPI(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	admin := api.PlatformCaller()
	tid, _ := api.TenantsOrganization(t).Tenant(t, apitest.UniqueName("removed"))

	issuerBody := func() map[string]any {
		name := apitest.UniqueName("pi")
		return map[string]any{"name": name, "issuer": "https://" + name + ".example.test", "audience": apitest.UniqueName("aud")}
	}
	createdIssuer := admin.Do(t, http.MethodPost, "/v1/platform-issuers", issuerBody(), newIdem())
	issuer := text(object(t, "create a platform issuer", createdIssuer, http.StatusCreated), "id")

	t.Run("the operations answer not found", func(t *testing.T) {
		for _, op := range []struct{ id, method, path string }{
			{"convertPlatformIssuer", http.MethodPost, "/v1/platform-issuers/" + issuer + "/convert"},
			{"listLegacyIdentities", http.MethodGet, "/v1/identity/legacy"},
			{"listTenantPlatformIssuers", http.MethodGet, "/v1/tenants/" + tid + "/platform-issuers"},
			{"listPlatformIssuerTenants", http.MethodGet, "/v1/platform-issuers/" + issuer + "/tenants"},
			{"deletePlatformIssuerTenant", http.MethodDelete, "/v1/platform-issuers/" + issuer + "/tenants/" + tid},
		} {
			var body any
			if op.method == http.MethodPost {
				body = map[string]any{}
			}
			status(t, op.id, admin.Do(t, op.method, op.path, body, nil), http.StatusNotFound, "not_found")
		}
	})

	t.Run("a removed member of a body is refused by name", func(t *testing.T) {
		refusesMember(t, "a platform key with a role", admin.Do(t, http.MethodPost, "/v1/platform-keys",
			map[string]any{"description": "removed", "role": "platform-admin"}, newIdem()), "role")
		body := issuerBody()
		body["tenant_claim"] = "org"
		refusesMember(t, "create a platform issuer with tenant_claim",
			admin.Do(t, http.MethodPost, "/v1/platform-issuers", body, newIdem()), "tenant_claim")
		refusesMember(t, "update a platform issuer with tenant_claim",
			admin.Do(t, http.MethodPatch, "/v1/platform-issuers/"+issuer, map[string]any{"tenant_claim": "org"}, nil), "tenant_claim")
	})

	t.Run("no answer holds a removed member", func(t *testing.T) {
		acct := object(t, "platform account", admin.Do(t, http.MethodPost, accounts,
			map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-auditor"}}, newIdem()), http.StatusCreated)
		made := admin.Do(t, http.MethodPost, "/v1/platform-keys", map[string]any{"service_account": text(acct, "id")}, newIdem())
		status(t, "create a platform key", made, http.StatusCreated)
		mapping := admin.Do(t, http.MethodPost, "/v1/platform-subject-mappings",
			map[string]any{"issuer": issuer, "subject": "operator", "service_account": text(acct, "id")}, newIdem())
		status(t, "create a platform mapping", mapping, http.StatusCreated)
		for _, a := range []struct {
			what string
			r    *apitest.Response
		}{
			{"platform key created", made},
			{"platform keys", admin.Do(t, http.MethodGet, "/v1/platform-keys", nil, nil)},
			{"platform issuer created", createdIssuer},
			{"platform issuer", admin.Do(t, http.MethodGet, "/v1/platform-issuers/"+issuer, nil, nil)},
			{"platform issuers", admin.Do(t, http.MethodGet, "/v1/platform-issuers", nil, nil)},
			{"platform mapping created", mapping},
			{"platform mappings", admin.Do(t, http.MethodGet, "/v1/platform-subject-mappings", nil, nil)},
		} {
			if got := removedMembers(t, a.what, a.r); len(got) > 0 {
				t.Errorf("the answer holds %s", strings.Join(got, ", "))
			}
		}
	})

	t.Run("an existing account is not added as a member", func(t *testing.T) {
		owner := api.Owner(t, tid)
		person := api.DB.PlatformUser(t, apitest.UniqueName("operator"), nil)
		for what, body := range map[string]map[string]any{
			"the mode existing by ID":       {"account": "existing", "user_id": person.ID},
			"the mode existing by username": {"account": "existing", "username": person.Username},
			"the member user_id":            {"account": "new", "username": "with.id", "user_id": person.ID},
		} {
			body["roles"] = []string{"read-only"}
			status(t, what, owner.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/members", body, newIdem()), http.StatusBadRequest, "invalid_request")
		}
		// The names of the people of an organization are a directory of their own: a tenant learns nothing of it.
		_, org := apitest.NewOrganization(t)
		theirs, _ := apitest.NewOrganizationUser(t, org, "organization-auditor")
		status(t, "a username that only another directory holds", owner.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/members",
			map[string]any{"account": "new", "username": theirs.Username, "roles": []string{"read-only"}}, newIdem()), http.StatusCreated)
	})
}
