package admin_test

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// TestOrganizationSupportActionIsNotAmbient is the guard of T-1510: the support action of an organization is used
// only when the request names it, in its tenant, by the principal that opened it; no other request gains from it.
func TestOrganizationSupportActionIsNotAmbient(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "ambient")
	other, _ := org.Tenant(t, "ambient-other")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "ambient-foreign")

	open := func(o *apitest.Organization, tenantID string) string {
		act := object(t, "open", o.Do(t, http.MethodPost, "/tenants/"+tenantID+"/support-actions",
			map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}, newIdem()), http.StatusCreated)
		return text(act, "id")
	}
	mine, theirs := open(org, tid), open(foreign, foreignTenant)
	members := "/v1/tenants/" + tid + "/members"

	status(t, "no header", org.Admin.Do(t, http.MethodGet, members, nil, nil), http.StatusForbidden)
	status(t, "the header of the action", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusOK)
	status(t, "a header that is not an identifier", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {"x"}}), http.StatusForbidden)
	status(t, "the action of another organization", org.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {theirs}}), http.StatusForbidden)
	status(t, "the action in another tenant of the organization", org.Admin.Do(t, http.MethodGet, "/v1/tenants/"+other+"/members", nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "another organization's key on the tenant", foreign.Admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "the platform with the header", api.PlatformCaller().Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {mine}}), http.StatusForbidden)
	status(t, "the tenant's own key with the header", api.Owner(t, tid).Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {theirs}}), http.StatusOK)
	status(t, "another organization's action on a route of an organization", org.Do(t, http.MethodGet, "/tenants/"+tid+"/support-actions/"+theirs, nil, nil), http.StatusNotFound)
	status(t, "close another organization's action", foreign.Do(t, http.MethodPost, "/tenants/"+foreignTenant+"/support-actions/"+mine+"/close", map[string]any{}, nil), http.StatusNotFound)
	status(t, "an organization's action read from the tenant of another", org.Do(t, http.MethodGet, "/tenants/"+other+"/support-actions/"+mine, nil, nil), http.StatusNotFound)
}

// TestOrganizationUserUsesSupportAction is the session twin of the test above: the user of an organization opens an
// action of a tenant of its organization and uses it by naming it in the header, as a key does, and only there.
func TestOrganizationUserUsesSupportAction(t *testing.T) {
	apitest.Need(t, "C8", "openOrganizationSupportAction")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "session-support")
	other, _ := org.Tenant(t, "session-support-other")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "session-support-foreign")

	_, admin := apitest.NewOrganizationUser(t, org)
	_, reader := apitest.NewOrganizationUser(t, org, "organization-auditor")
	members := "/v1/tenants/" + tid + "/members"
	body := map[string]any{"reason": apitest.Reason("open"), "permissions": []string{"member:read"}}
	open := func(b *apitest.Browser, tenantID string, want int) string {
		r := b.Do(t, http.MethodPost, "/v1/organizations/"+org.ID+"/tenants/"+tenantID+"/support-actions", body, newIdem())
		if want != http.StatusCreated {
			status(t, "open for "+tenantID, r, want)
			return ""
		}
		return text(object(t, "open", r, http.StatusCreated), "id")
	}
	status(t, "the auditor opens none", reader.Do(t, http.MethodPost, "/v1/organizations/"+org.ID+"/tenants/"+tid+"/support-actions", body, newIdem()), http.StatusForbidden)
	id := open(admin, tid, http.StatusCreated)

	status(t, "no header", admin.Do(t, http.MethodGet, members, nil, nil), http.StatusForbidden)
	status(t, "the header of the action", admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusOK)
	status(t, "beyond the permissions of the action", admin.Do(t, http.MethodPost, members, map[string]any{"username": "x", "roles": []string{"read-only"}}, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "a header that is not an identifier", admin.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {"x"}}), http.StatusForbidden)
	status(t, "another tenant of the organization", admin.Do(t, http.MethodGet, "/v1/tenants/"+other+"/members", nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "the action of another user", reader.Do(t, http.MethodGet, members, nil, http.Header{supportHeader: {id}}), http.StatusForbidden)
	status(t, "a tenant of another organization", admin.Do(t, http.MethodGet, "/v1/tenants/"+foreignTenant+"/members", nil, http.Header{supportHeader: {id}}), http.StatusNotFound)
	status(t, "a tenant of another organization, no header", admin.Do(t, http.MethodGet, "/v1/tenants/"+foreignTenant+"/members", nil, nil), http.StatusNotFound)
}
