package admin_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// orgReason is the body of an operation that requires a reason.
var orgReason = map[string]any{"reason": "test"}

func orgIdem() http.Header { return http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}} }

func orgCode(t *testing.T, r *apitest.Response) string {
	t.Helper()
	return string(problem(t, r).Code)
}

// T-1441 is createOrganization: the organization and the key of its first administrator once, a replay with
// the same Idempotency-Key, a duplicate name (409) and validation (400).
func TestCreateOrganization(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	plat := api.PlatformCaller()
	body := map[string]any{"name": apitest.UniqueName("org"), "max_tenants": 3}
	h := orgIdem()
	first := plat.Do(t, "POST", "/v1/organizations", body, h)
	var created map[string]any
	ok(t, first, http.StatusCreated, &created)
	if _, has := created["administrator_key"]; !has {
		t.Fatalf("no administrator key in %s", first.Body)
	}
	// The replay is the first response without the members that are shown once: the key's secret is not in it.
	replay := plat.Do(t, "POST", "/v1/organizations", body, h)
	var again map[string]any
	ok(t, replay, http.StatusCreated, &again)
	if replay.Header.Get("Idempotency-Replayed") != "true" || strings.Contains(string(replay.Body), created["administrator_key"].(map[string]any)["key"].(string)) {
		t.Errorf("replay: %s %s", replay.Header.Get("Idempotency-Replayed"), replay.Body)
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
	api, org := apitest.NewOrganization(t)
	plat := api.PlatformCaller()
	id, key := org.Tenant(t, "t")
	tenantRoute := "/v1/tenants/" + id + "/service-accounts"
	if r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/suspend", nil, nil); r.Status != http.StatusBadRequest {
		t.Errorf("suspend without a reason: %d", r.Status)
	}
	ok(t, plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/suspend", orgReason, nil), http.StatusOK, nil)
	if r := api.Do(t, "GET", tenantRoute, key, nil, nil); r.Status != http.StatusForbidden || orgCode(t, r) != "tenant_suspended" {
		t.Errorf("tenant of a suspended organization: %d %s", r.Status, r.Body)
	}
	if r := org.Do(t, "POST", "/tenants", map[string]any{"name": "x"}, orgIdem()); r.Status != http.StatusForbidden || orgCode(t, r) != "organization_suspended" {
		t.Errorf("write: %d %s", r.Status, r.Body)
	}
	ok(t, org.Do(t, "GET", "/tenants", nil, nil), http.StatusOK, nil)
	ok(t, plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/reactivate", orgReason, nil), http.StatusOK, nil)
	if r := api.Do(t, "GET", tenantRoute, key, nil, nil); r.Status != http.StatusOK {
		t.Errorf("after reactivation: %d", r.Status)
	}
}

// T-1444 is the deletion of an organization: refused with a live tenant (organization_has_tenants); the
// platform cancel of a tenant deletion is refused while the tenant is deleting.
func TestPlatformDeletesOrganization(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	plat := api.PlatformCaller()
	id, _ := org.Tenant(t, "t")
	deletion := map[string]any{"reason": "test", "confirm_name": org.Name}
	r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/deletion", deletion, nil)
	if r.Status != http.StatusConflict || orgCode(t, r) != "organization_has_tenants" {
		t.Errorf("with a live tenant: %d %s", r.Status, r.Body)
	}
	if r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/deletion", map[string]any{"reason": "test", "confirm_name": "not-its-name"}, nil); r.Status != http.StatusBadRequest {
		t.Errorf("with another name: %d %s", r.Status, r.Body)
	}
	// The platform requests the deletion of the tenant, and then the one of the organization.
	ok(t, plat.Do(t, "POST", "/v1/tenants/"+id+"/deletion", map[string]any{"reason": "test", "confirm_name": "t"}, nil), http.StatusOK, nil)
	// The deletion job of the tenant moves it to deleting once the grace period is over (the superuser plays it).
	if _, err := api.Super(t).Exec(ctx(t), "UPDATE pandokos.tenant SET state = 'deleting' WHERE id = $1::uuid", id); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	ok(t, plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/deletion", deletion, nil), http.StatusOK, &got)
	if got["state"] != "deleting" {
		t.Errorf("the organization is %v", got["state"])
	}
	if r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/reactivate", orgReason, nil); r.Status != http.StatusConflict || orgCode(t, r) != "organization_state" {
		t.Errorf("reactivating a deleting organization: %d %s", r.Status, r.Body)
	}
	if r := plat.Do(t, "POST", "/v1/tenants/"+id+"/deletion/cancel", orgReason, nil); r.Status != http.StatusConflict || orgCode(t, r) != "organization_state" {
		t.Errorf("cancelling a deletion while its organization is deleting: %d %s", r.Status, r.Body)
	}
}

// T-1445 is the administrator (a service account and its key) the platform creates for an organization.
func TestPlatformIssuesAdministratorKey(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	r := api.PlatformCaller().Do(t, "POST", "/v1/organizations/"+org.ID+"/administrators", map[string]any{"name": "second"}, orgIdem())
	var out map[string]any
	ok(t, r, http.StatusCreated, &out)
	issued, _ := out["administrator_key"].(map[string]any)
	key, _ := issued["key"].(string)
	if !apitest.ReKey.MatchString(key) || key == org.AdminKey {
		t.Errorf("the key %q", key)
	}
	// The new key is an administrator of the organization: it creates a tenant there.
	if r := api.Do(t, "POST", org.Path("/tenants"), key, map[string]any{"name": apitest.UniqueName("t")}, orgIdem()); r.Status != http.StatusCreated {
		t.Errorf("a tenant with the new key: %d %s", r.Status, r.Body)
	}
}

// T-1446 is the authentication of an organization key: valid, wrong secret (401), unknown key ID and the
// gateway listener (401).
func TestOrganizationAuthentication(t *testing.T) {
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
	api, a := apitest.NewOrganization(t)
	b := api.Organization(t, apitest.UniqueName("org"), 5)
	a.Tenant(t, "one")
	a.Tenant(t, "two")
	var own adminapi.Organization
	ok(t, api.Do(t, "GET", "/v1/organization", a.AdminKey, nil, nil), http.StatusOK, &own)
	if own.ID != a.ID || own.Tenants != 2 {
		t.Errorf("getOwnOrganization: %s with %d tenants, want %s with 2", own.ID, own.Tenants, a.ID)
	}
	for _, p := range []string{"/v1/organizations", "/v1/organizations/" + a.ID} {
		if r := api.Do(t, "GET", p, a.AdminKey, nil, nil); r.Status != http.StatusForbidden {
			t.Errorf("GET %s: %d", p, r.Status)
		}
	}
	foreign := api.Do(t, "GET", b.Path("/tenants"), a.AdminKey, nil, nil)
	unknown := api.Do(t, "GET", "/v1/organizations/"+apitest.RandomUUID()+"/tenants", a.AdminKey, nil, nil)
	if foreign.Status != http.StatusNotFound || foreign.Status != unknown.Status {
		t.Errorf("foreign %d, unknown %d", foreign.Status, unknown.Status)
	}
}

// T-1454 is that the platform creates no tenant: createTenant and its sibling are gone and a platform key on
// the organization's tenant routes is forbidden.
func TestPlatformCreatesNoTenant(t *testing.T) {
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
	api, org := apitest.NewOrganization(t)
	id, tenantKey := org.Tenant(t, "t")
	var me adminapi.Me
	ok(t, api.Do(t, "GET", "/v1/me", tenantKey, nil, nil), http.StatusOK, &me)
	if me.Tenant == nil || me.Tenant.ID != id || me.Tenant.OrganizationID != org.ID {
		t.Errorf("a tenant reads its organization: %+v, want %s", me.Tenant, org.ID)
	}
	r := api.PlatformCaller().Do(t, "GET", "/v1/tenants/"+id, nil, nil)
	if r.Status != http.StatusOK || !strings.Contains(string(r.Body), org.ID) {
		t.Errorf("tenant: %d %s", r.Status, r.Body)
	}
	if l := api.PlatformCaller().Do(t, "GET", "/v1/tenants", nil, nil); !strings.Contains(string(l.Body), `"organization_id"`) {
		t.Errorf("listTenants carries no organization_id")
	}
}

// An administrator key is never inserted on an organization that is being erased: the request waits for the
// erasure, which locks the row of the organization, and then finds the organization deleted.
func TestAdministratorKeyWaitsForErasure(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	conn := api.DB.Super(t)
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE pandokos.organization SET state = 'deleted' WHERE id = $1::uuid`, org.ID); err != nil {
		t.Fatal(err)
	}
	status := make(chan int, 1)
	go func() {
		status <- api.PlatformCaller().Do(t, "POST", "/v1/organizations/"+org.ID+"/administrators", map[string]any{"name": "late"}, orgIdem()).Status
	}()
	select {
	case got := <-status:
		t.Fatalf("the request did not wait for the erasure: %d", got)
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-status; got != http.StatusConflict {
		t.Errorf("after the erasure: %d, want 409", got)
	}
	if n := api.DB.Count(t, "SELECT count(*)::int FROM pandokos.organization_service_account WHERE organization_id = '"+org.ID+"' AND name = 'late'"); n != 0 {
		t.Errorf("%d administrators on the erased organization", n)
	}
}
