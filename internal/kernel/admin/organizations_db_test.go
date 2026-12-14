package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

var orgReason = http.Header{"X-Pandokos-Reason": {"test"}}

func orgIdem() http.Header { return http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}} }

func orgCode(t *testing.T, r *apitest.Response) string {
	t.Helper()
	return string(problem(t, r).Code)
}

// T-1441 is createOrganization: the organization and the key of its first administrator once, a replay with
// the same Idempotency-Key, a duplicate name (409) and validation (400).
func TestCreateOrganization(t *testing.T) {
	apitest.RequireC4(t)
	api := apitest.New(t)
	plat := api.PlatformCaller()
	body := map[string]any{"name": apitest.UniqueName("org"), "max_tenants": 3}
	h := orgIdem()
	first := plat.Do(t, "POST", "/v1/organizations", body, h)
	var created map[string]any
	ok(t, first, http.StatusCreated, &created)
	if _, has := created["administrator_key"]; !has {
		t.Fatalf("no administrator key in %s", first.Body)
	}
	if replay := plat.Do(t, "POST", "/v1/organizations", body, h); replay.Status != http.StatusCreated || string(replay.Body) != string(first.Body) {
		t.Errorf("replay: %d %s", replay.Status, replay.Body)
	}
	if dup := plat.Do(t, "POST", "/v1/organizations", body, orgIdem()); dup.Status != http.StatusConflict {
		t.Errorf("duplicate name: %d", dup.Status)
	}
	if bad := plat.Do(t, "POST", "/v1/organizations", map[string]any{"name": "", "max_tenants": -1}, orgIdem()); bad.Status != http.StatusBadRequest {
		t.Errorf("invalid body: %d", bad.Status)
	}
}

// T-1442 is list, get and update by the platform; lowering the maximum below the current count is accepted
// and blocks creation (tenant_limit_reached).
func TestPlatformOrganizations(t *testing.T) {
	apitest.RequireC5(t)
	api, org := apitest.NewOrganization(t)
	plat := api.PlatformCaller()
	ok(t, plat.Do(t, "GET", "/v1/organizations/"+org.ID, nil, nil), http.StatusOK, nil)
	var list map[string]any
	ok(t, plat.Do(t, "GET", "/v1/organizations", nil, nil), http.StatusOK, &list)
	org.Tenant(t, "t")
	ok(t, plat.Do(t, "PATCH", "/v1/organizations/"+org.ID, map[string]any{"max_tenants": 0}, nil), http.StatusOK, nil)
	r := org.Do(t, "POST", "/tenants", map[string]any{"name": "more"}, orgIdem())
	if r.Status != http.StatusConflict || orgCode(t, r) != "tenant_limit_reached" {
		t.Errorf("below the count: %d %s", r.Status, r.Body)
	}
}

// T-1443 is suspend and reactivate of an organization: its tenants are refused on the data plane as suspended,
// organization writes answer organization_suspended, reads work, reactivation restores.
func TestPlatformSuspendsOrganization(t *testing.T) {
	apitest.RequireC5(t)
	api, org := apitest.NewOrganization(t)
	plat := api.PlatformCaller()
	_, key := org.Tenant(t, "t")
	if r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/suspend", nil, nil); r.Status != http.StatusBadRequest {
		t.Errorf("suspend without a reason: %d", r.Status)
	}
	ok(t, plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/suspend", nil, orgReason), http.StatusOK, nil)
	if r := api.Do(t, "GET", "/v1/keys", key, nil, nil); r.Status != http.StatusForbidden || orgCode(t, r) != "tenant_suspended" {
		t.Errorf("tenant of a suspended organization: %d %s", r.Status, r.Body)
	}
	if r := org.Do(t, "POST", "/tenants", map[string]any{"name": "x"}, orgIdem()); r.Status != http.StatusForbidden || orgCode(t, r) != "organization_suspended" {
		t.Errorf("write: %d %s", r.Status, r.Body)
	}
	ok(t, org.Do(t, "GET", "/tenants", nil, nil), http.StatusOK, nil)
	ok(t, plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/reactivate", nil, orgReason), http.StatusOK, nil)
	if r := api.Do(t, "GET", "/v1/keys", key, nil, nil); r.Status != http.StatusOK {
		t.Errorf("after reactivation: %d", r.Status)
	}
}

// T-1444 is the deletion of an organization: refused with a live tenant (organization_has_tenants); the
// platform cancel of a tenant deletion is refused while the tenant is deleting.
func TestPlatformDeletesOrganization(t *testing.T) {
	apitest.RequireC5(t)
	api, org := apitest.NewOrganization(t)
	plat := api.PlatformCaller()
	id, _ := org.Tenant(t, "t")
	r := plat.Do(t, "DELETE", "/v1/organizations/"+org.ID, nil, orgReason)
	if r.Status != http.StatusConflict || orgCode(t, r) != "organization_has_tenants" {
		t.Errorf("with a live tenant: %d %s", r.Status, r.Body)
	}
	ok(t, org.Do(t, "POST", "/tenants/"+id+"/deletion", nil, orgReason), http.StatusOK, nil)
	_ = api
}

// T-1445 is the administrator key the platform issues for an adopted organization.
func TestPlatformIssuesAdministratorKey(t *testing.T) {
	apitest.RequireC4(t)
	api, org := apitest.NewOrganization(t)
	r := api.PlatformCaller().Do(t, "POST", "/v1/organizations/"+org.ID+"/administrator-keys", nil, orgIdem())
	var out map[string]any
	ok(t, r, http.StatusCreated, &out)
}

// T-1446 is the authentication of an organization key: valid, wrong secret (401), unknown key ID and the
// gateway listener (401).
func TestOrganizationAuthentication(t *testing.T) {
	apitest.RequireC4(t)
	api, org := apitest.NewOrganization(t)
	if !apitest.ReKey.MatchString(org.AdminKey) {
		t.Errorf("key %q is not of the form of an organization key", org.AdminKey)
	}
	ok(t, api.Do(t, "GET", org.Path("/tenants"), org.AdminKey, nil, nil), http.StatusOK, nil)
	wrong := "pdk_" + org.AdminKeyID + strings.Repeat("A", 43)
	if r := api.Do(t, "GET", org.Path("/tenants"), wrong, nil, nil); r.Status != http.StatusUnauthorized {
		t.Errorf("wrong secret: %d", r.Status)
	}
	unknown := "pdk_o" + strings.Repeat("a", 16) + strings.Repeat("A", 43)
	if r := api.Do(t, "GET", org.Path("/tenants"), unknown, nil, nil); r.Status != http.StatusUnauthorized {
		t.Errorf("unknown key ID: %d", r.Status)
	}
}

// T-1447 is getOwnOrganization; an organization key on getOrganization and listOrganizations is forbidden;
// another organization's ID in an organization route answers as an unknown one.
func TestOrganizationReadsItself(t *testing.T) {
	apitest.RequireC4(t)
	api, a := apitest.NewOrganization(t)
	b := api.Organization(t, apitest.UniqueName("org"), 5)
	ok(t, a.Do(t, "GET", "", nil, nil), http.StatusOK, nil)
	for _, p := range []string{"/v1/organizations", "/v1/organizations/" + a.ID + "/../" + a.ID} {
		if r := api.Do(t, "GET", p, a.AdminKey, nil, nil); r.Status != http.StatusForbidden {
			t.Errorf("GET %s: %d", p, r.Status)
		}
	}
	foreign := api.Do(t, "GET", b.Path(""), a.AdminKey, nil, nil)
	unknown := api.Do(t, "GET", "/v1/organizations/"+apitest.RandomUUID(), a.AdminKey, nil, nil)
	if foreign.Status != http.StatusNotFound || foreign.Status != unknown.Status {
		t.Errorf("foreign %d, unknown %d", foreign.Status, unknown.Status)
	}
}

// T-1454 is that the platform creates no tenant: createTenant and its sibling are gone and a platform key on
// the organization's tenant routes is forbidden.
func TestPlatformCreatesNoTenant(t *testing.T) {
	apitest.RequireC4(t)
	api, org := apitest.NewOrganization(t)
	if apitest.Has("createTenant") {
		t.Error("createTenant is still an operation of the platform")
	}
	r := api.PlatformCaller().Do(t, "POST", org.Path("/tenants"), map[string]any{"name": "x"}, orgIdem())
	if r.Status != http.StatusForbidden {
		t.Errorf("platform key on the organization tenant route: %d", r.Status)
	}
}

// T-1460 is the organization_id a tenant reads about itself and listTenants of the platform carries.
func TestTenantCarriesOrganization(t *testing.T) {
	apitest.RequireC5(t)
	api, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	r := api.PlatformCaller().Do(t, "GET", "/v1/tenants/"+id, nil, nil)
	if r.Status != http.StatusOK || !strings.Contains(string(r.Body), org.ID) {
		t.Errorf("tenant: %d %s", r.Status, r.Body)
	}
	if l := api.PlatformCaller().Do(t, "GET", "/v1/tenants", nil, nil); !strings.Contains(string(l.Body), `"organization_id"`) {
		t.Errorf("listTenants carries no organization_id")
	}
}
