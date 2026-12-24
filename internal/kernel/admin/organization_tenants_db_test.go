package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1448 is the creation of a tenant by an organization (tenant, first key once) and T-1449 the limit of tenants
// (tenant_limit_reached).
func TestOrganizationCreatesTenant(t *testing.T) {
	api := apitest.New(t)
	org := api.Organization(t, apitest.UniqueName("org"), 1)
	id, key := org.Tenant(t, "first")
	if id == "" || key == "" {
		t.Fatal("no tenant or key")
	}
	r := org.Do(t, "POST", "/tenants", map[string]any{"name": "second"}, nil)
	if r.Status != http.StatusConflict || orgCode(t, r) != "tenant_limit_reached" {
		t.Errorf("over the limit: %d %s", r.Status, r.Body)
	}
}

// T-1448 is also the list and the read of the tenants of the organization; a tenant of another organization or
// of none is not listed.
func TestOrganizationListsItsTenants(t *testing.T) {
	api, a := apitest.NewOrganization(t)
	b := api.Organization(t, apitest.UniqueName("org"), 5)
	ida, _ := a.Tenant(t, "a")
	idb, _ := b.Tenant(t, "b")
	r := a.Do(t, "GET", "/tenants", nil, nil)
	if r.Status != http.StatusOK || !strings.Contains(string(r.Body), ida) || strings.Contains(string(r.Body), idb) {
		t.Errorf("list of A: %d %s", r.Status, r.Body)
	}
}

// T-1450 is the suspension of a tenant by the organization and its reactivation.
func TestOrganizationSuspendsTenant(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	id, key := org.Tenant(t, "t")
	hdr := orgReason
	ok(t, org.Do(t, "POST", "/tenants/"+id+"/suspend", hdr, nil), http.StatusOK, nil)
	r := org.API.Do(t, "GET", "/v1/tenants/"+id+"/service-accounts", key, nil, nil)
	if r.Status != http.StatusForbidden || orgCode(t, r) != "tenant_suspended" {
		t.Errorf("suspended tenant key: %d %s", r.Status, r.Body)
	}
	ok(t, org.Do(t, "POST", "/tenants/"+id+"/reactivate", hdr, nil), http.StatusOK, nil)
}

// T-1450 is also the refusal to reactivate a tenant the platform suspended (suspended_by_platform).
func TestOrganizationCannotReactivatePlatformSuspension(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	hdr := orgReason
	if _, err := api.SuspendTenant(t, api.PlatformKey(), id); err != nil {
		t.Fatal(err)
	}
	r := org.Do(t, "POST", "/tenants/"+id+"/reactivate", hdr, nil)
	if r.Status != http.StatusConflict || orgCode(t, r) != "suspended_by_platform" {
		t.Errorf("reactivate: %d %s", r.Status, r.Body)
	}
}

// T-1451 is the request, read and cancel of the deletion of a tenant by the organization.
func TestOrganizationDeletesTenant(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	deletion := map[string]any{"reason": "test", "confirm_name": "t"}
	ok(t, org.Do(t, "POST", "/tenants/"+id+"/deletion", deletion, nil), http.StatusOK, nil)
	ok(t, org.Do(t, "GET", "/tenants/"+id+"/deletion", nil, nil), http.StatusOK, nil)
	ok(t, org.Do(t, "DELETE", "/tenants/"+id+"/deletion", nil, nil), http.StatusOK, nil)
}

// The organization cancels only the deletion it requested: one that a platform user (a session, not a platform key)
// requested is refused with suspended_by_platform and stays.
func TestOrganizationCannotCancelPlatformDeletion(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	_, user := api.PlatformAs(t, authz.RolePlatformAdmin)
	body := map[string]any{"reason": apitest.Reason("close"), "confirm_name": "t"}
	if r := user.Do(t, "POST", "/v1/tenants/"+id+"/deletion", body, nil); r.Status != http.StatusOK {
		t.Fatalf("platform request: %d %s", r.Status, r.Body)
	}
	r := org.Do(t, "DELETE", "/tenants/"+id+"/deletion", nil, nil)
	if r.Status != http.StatusConflict || orgCode(t, r) != "suspended_by_platform" {
		t.Errorf("cancel: %d %s", r.Status, r.Body)
	}
	if n := api.DB.Count(t, "SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = '"+id+"'"); n != 1 {
		t.Errorf("the platform's request was removed: %d rows", n)
	}
}

// A person of the organization cancels the deletion that a person or a key of the organization requested, a key the one
// that a person requested; the platform user's stays (issue 198).
func TestOrganizationUsersCancelDeletion(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	_, first := apitest.NewOrganizationUser(t, org)
	_, second := apitest.NewOrganizationUser(t, org)
	_, platform := api.PlatformAs(t, authz.RolePlatformAdmin)
	type caller interface {
		Do(tb testing.TB, method, path string, body any, hdr http.Header) *apitest.Response
	}
	for name, c := range map[string]struct{ request, cancel caller }{
		"the-same-person": {first, first}, "another-person": {first, second}, "a-key": {first, org.Admin}, "of-a-key": {org.Admin, first},
	} {
		id, _ := org.Tenant(t, name)
		path := org.Path("/tenants/" + id)
		ok(t, c.request.Do(t, "POST", path+"/deletion", map[string]any{"reason": "test", "confirm_name": name}, nil), http.StatusOK, nil)
		var out adminapi.OrganizationTenant
		ok(t, c.cancel.Do(t, "DELETE", path+"/deletion", nil, nil), http.StatusOK, &out)
		if out.State != "suspended" || out.Deletion != nil {
			t.Errorf("%s: %+v, want suspended without a deletion", name, out)
		}
		ok(t, c.cancel.Do(t, "POST", path+"/reactivate", orgReason, nil), http.StatusOK, nil)
	}
	id, _ := org.Tenant(t, "platforms")
	ok(t, platform.Do(t, "POST", "/v1/tenants/"+id+"/deletion", map[string]any{"reason": apitest.Reason("close"), "confirm_name": "platforms"}, nil), http.StatusOK, nil)
	expect(t, first.Do(t, "DELETE", org.Path("/tenants/"+id+"/deletion"), nil, nil), http.StatusConflict, adminapi.ProblemCodeSuspendedByPlatform)
}

// Operations that hold the row of the organization run together with others that write its audit log, and none is ended
// by a deadlock (issue 199).
func TestOrganizationOperationsDoNotDeadlock(t *testing.T) {
	t.Parallel()
	type call func(t *testing.T, org *apitest.Organization, round int) *apitest.Response
	for name, first := range map[string]call{
		"the creation of a tenant": func(t *testing.T, org *apitest.Organization, round int) *apitest.Response {
			return org.Do(t, "POST", "/tenants", map[string]any{"name": fmt.Sprintf("round-%d", round)}, nil)
		},
		"a rotation of the key": func(t *testing.T, org *apitest.Organization, _ int) *apitest.Response {
			return org.API.Do(t, "POST", org.Path("/key-versions"), org.API.PlatformKey(), nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api, org := apitest.NewOrganization(t)
			api.DB.CompleteUpgrade(t)
			var accounts []string
			for range 4 {
				a, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
				accounts = append(accounts, a.ID)
			}
			for round := range 8 {
				verb := []string{"disable", "enable"}[round%2]
				start := make(chan struct{})
				var wg sync.WaitGroup
				run := func(what string, f func() *apitest.Response) {
					wg.Go(func() {
						<-start
						if r := f(); r.Status >= 300 {
							t.Errorf("round %d, %s: %d %s", round, what, r.Status, r.Body)
						}
					})
				}
				run(name, func() *apitest.Response { return first(t, org, round) })
				for _, id := range accounts {
					run(verb, func() *apitest.Response {
						return org.Do(t, "POST", "/service-accounts/"+id+"/"+verb, orgReason, nil)
					})
				}
				close(start)
				wg.Wait()
			}
			if strings.Contains(api.Logs.String(), "40P01") {
				t.Error("the database resolved a deadlock")
			}
		})
	}
}

// T-1448 is also the update of a tenant by the organization.
func TestOrganizationRenamesTenant(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	ok(t, org.Do(t, "PATCH", "/tenants/"+id, map[string]any{"name": "renamed"}, nil), http.StatusOK, nil)
}

// T-1447 is also the refusal of the organization's keys on the tenant's own routes and of the tenant's keys on
// the organization's routes.
func TestOrganizationAndTenantKeysDoNotCross(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	id, tenantKey := org.Tenant(t, "t")
	if r := api.Do(t, "GET", "/v1/organizations/"+org.ID+"/tenants", tenantKey, nil, nil); r.Status < 400 {
		t.Errorf("tenant key on the organization route: %d", r.Status)
	}
	if r := api.Do(t, "GET", "/v1/tenants/"+id+"/service-accounts", org.AdminKey, nil, nil); r.Status < 400 {
		t.Errorf("organization key on the tenant route: %d", r.Status)
	}
}

// T-1453 is generated: every operation under /v1/organizations/{organization}, with the key of organization A:
// a tenant or a key of B in A's own path answers as a random one that names nothing, and B's organization in the
// path answers as an organization that does not exist. An operation with a body and no entry in the table fails.
func TestOrganizationOperationsAreIsolated(t *testing.T) {
	api, a := apitest.NewOrganization(t)
	b := api.Organization(t, apitest.UniqueName("org"), 5)
	tb, _ := b.Tenant(t, "b")
	reason := map[string]any{"reason": "test"}
	bodies := map[string]any{
		"createOrganizationTenant":              map[string]any{"name": "x"},
		"updateOrganizationTenant":              map[string]any{"name": "x"},
		"updateOrganization":                    map[string]any{"name": "x"},
		"createOrganizationKey":                 map[string]any{"roles": []string{"organization-auditor"}},
		"revokeOrganizationKey":                 map[string]any{},
		"suspendOrganizationTenant":             reason,
		"disableOrganizationTenantConnection":   reason,
		"revokeOrganizationTenantConnection":    reason,
		"reactivateOrganizationTenant":          reason,
		"requestOrganizationTenantDeletion":     map[string]any{"reason": "test", "confirm_name": "b"},
		"suspendOrganization":                   reason,
		"reactivateOrganization":                reason,
		"requestOrganizationDeletion":           map[string]any{"reason": "test", "confirm_name": b.Name},
		"createOrganizationAdministratorKey":    map[string]any{},
		"putOrganizationPseudonymizationExport": map[string]any{"endpoint": "https://collector.example.test"},
		"putOrganizationOAuthApplication": map[string]any{"base_url": "https://api.example.test", "authorization_url": "https://auth.example.test/authorize",
			"token_url": "https://auth.example.test/token", "client_id": "pandokos", "client_secret": "a-client-value"},
	}
	prefix := "/v1/organizations/{organization}"
	n, compared := 0, 0
	for _, op := range adminapi.Operations {
		if !strings.HasPrefix(op.Path, prefix) || slices.Contains(organizationOperations13_2, op.ID) || slices.Contains(organizationOperations13_3, op.ID) || slices.Contains(organizationOperations13_4, op.ID) {
			continue // the operations of sprint 13.2 are walked by TestIdentityOperationsAreIsolated (T-1513), those of 13.3 by T-1575, those of 13.4 by T-1626
		}
		if _, known := bodies[op.ID]; !known && op.HasBody {
			t.Errorf("operation %s has a body and no entry in the table of T-1453", op.ID)
			continue
		}
		n++
		fill := func(org, tenant, key string) string {
			p := strings.ReplaceAll(op.Path, "{organization}", org)
			p = strings.ReplaceAll(p, "{tenant}", tenant)
			p = strings.ReplaceAll(p, "{name}", apitest.NoApplication)
			return strings.ReplaceAll(p, "{key}", key)
		}
		call := func(org, tenant, key string) *apitest.Response {
			return api.Do(t, op.Method, fill(org, tenant, key), a.AdminKey, bodies[op.ID], nil)
		}
		same := func(what string, x, y *apitest.Response) {
			t.Helper()
			if x.Status != y.Status || x.Problem() != y.Problem() {
				t.Errorf("%s: %s answers %d %s, an unknown one %d %s", op.ID, what, x.Status, x.Problem(), y.Status, y.Problem())
			}
		}
		foreign := call(a.ID, tb, b.AdminKeyID)
		unknown := call(a.ID, apitest.RandomUUID(), apitest.NoOrganizationKey)
		if strings.Contains(op.Path, "{tenant}") || strings.Contains(op.Path, "{key}") {
			compared++
			same("a tenant or a key of B", foreign, unknown)
			if foreign.Status != http.StatusNotFound {
				t.Errorf("%s: a tenant or a key of B answers %d", op.ID, foreign.Status)
			}
		}
		wrongOrg := call(b.ID, tb, b.AdminKeyID)
		noOrg := call(apitest.RandomUUID(), tb, b.AdminKeyID)
		same("B's organization", wrongOrg, noOrg)
		if wrongOrg.Status != http.StatusNotFound && wrongOrg.Status != http.StatusForbidden {
			t.Errorf("%s: A's key on B's path answers %d", op.ID, wrongOrg.Status)
		}
	}
	if n == 0 || compared == 0 {
		t.Fatalf("%d operations of the organization walked, %d with a tenant or a key", n, compared)
	}
}

// T-1456 is the audit of the organization: events of its actions, none of another organization.
func TestOrganizationAuditLog(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	org.Tenant(t, "t")
	r := org.Do(t, "GET", "/audit/events", nil, nil)
	if r.Status != http.StatusOK || !strings.Contains(string(r.Body), "tenant") {
		t.Errorf("audit log: %d %s", r.Status, r.Body)
	}
}

// T-1455 is the keys of the organization: create, list; the secret is shown once.
func TestOrganizationKeys(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	c := org.CallerWith(t, "organization-auditor")
	if !apitest.ReKey.MatchString(c.Key) {
		t.Errorf("key %q has not the format of an organization key", c.Key)
	}
	r := org.Do(t, "GET", "/keys", nil, nil)
	if r.Status != http.StatusOK || strings.Contains(string(r.Body), c.Key) {
		t.Errorf("list of keys: %d (the secret must not show)", r.Status)
	}
}

// T-1455 is also the roles: an auditor key reads and changes nothing.
func TestOrganizationRoles(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	reader := org.CallerWith(t, "organization-auditor")
	r := reader.Do(t, "POST", org.Path("/tenants"), map[string]any{"name": "x"}, nil)
	if r.Status != http.StatusForbidden {
		t.Errorf("a reader creates a tenant: %d", r.Status)
	}
}

// T-1455 is also the no-escalation of the keys: only the roles of the organization are asked, an auditor key creates
// and revokes nothing, a revocation is idempotent and a key may revoke itself.
func TestOrganizationKeyRoles(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	for _, role := range []string{"owner", "platform-admin", "no-such-role"} {
		r := org.Do(t, "POST", "/service-accounts", map[string]any{"name": apitest.UniqueName("oa"), "roles": []string{role}}, nil)
		if r.Status != http.StatusBadRequest {
			t.Errorf("an account with the role %s: %d %s, want 400", role, r.Status, r.Body)
		}
	}
	reader := org.CallerWith(t, "organization-auditor")
	if r := reader.Do(t, "POST", org.Path("/keys"), map[string]any{"description": "x", "service_account": "admin"}, nil); r.Status != http.StatusForbidden {
		t.Errorf("an auditor creates a key: %d", r.Status)
	}
	var made struct {
		KeyID string `json:"key_id"`
		Key   string `json:"key"`
	}
	org.API.Do(t, "POST", org.Path("/keys"), org.AdminKey, map[string]any{"description": "self", "service_account": "admin"}, nil).JSON(t, &made)
	if r := reader.Do(t, "POST", org.Path("/keys/"+made.KeyID+"/revoke"), nil, nil); r.Status != http.StatusForbidden {
		t.Errorf("an auditor revokes a key: %d", r.Status)
	}
	self := &apitest.Caller{API: org.API, Key: made.Key, Name: "self"}
	if r := self.Do(t, "POST", org.Path("/keys/"+made.KeyID+"/revoke"), nil, nil); r.Status != http.StatusOK {
		t.Errorf("a key revokes itself: %d %s", r.Status, r.Body)
	}
	if r := org.Do(t, "POST", "/keys/"+made.KeyID+"/revoke", nil, nil); r.Status != http.StatusOK {
		t.Errorf("a second revocation: %d %s, want 200", r.Status, r.Body)
	}
	if r := self.Do(t, "GET", org.Path("/keys"), nil, nil); r.Status != http.StatusUnauthorized {
		t.Errorf("a revoked key lists the keys: %d, want 401", r.Status)
	}
}

// T-1446 is also the failures of authentication of an organization key.
func TestOrganizationAuthFailures(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	bad := org.AdminKeyID + strings.Repeat("a", 43)
	bad = "pdk_" + strings.TrimPrefix(bad, "pdk_")
	for i := 0; i < 3; i++ {
		if r := api.Do(t, "GET", org.Path("/tenants"), bad, nil, nil); r.Status != http.StatusUnauthorized {
			t.Fatalf("wrong secret: %d", r.Status)
		}
	}
}

// T-1447 is also the pinning of an organization key to its own routes.
func TestOrganizationKeyPinnedToItsRoutes(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	for _, p := range []string{"/v1/tenants", "/v1/keys", "/v1/models"} {
		if r := api.Do(t, "GET", p, org.AdminKey, nil, nil); r.Status < 400 {
			t.Errorf("GET %s with an organization key: %d", p, r.Status)
		}
	}
}

// T-1457 is the key versions: the list (kek:read) and the rotation (kek:rotate) with rows in both logs; before the
// upgrade is complete the rotation is answered upgrade_pending.
func TestOrganizationKeyVersions(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	api.DB.CompleteUpgrade(t) // an organization holds a key once the upgrade is complete
	org := api.Organization(t, apitest.UniqueName("org"), 10)
	plat := api.PlatformCaller()
	route := "/v1/organizations/" + org.ID + "/key-versions"
	var list struct {
		Items []struct {
			Version, DataKeys int
			State             string
		} `json:"items"`
	}
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].Version != 1 || list.Items[0].State != "active" {
		t.Fatalf("the versions of a new organization: %+v", list.Items)
	}
	ok(t, plat.Do(t, "POST", route, nil, nil), http.StatusOK, nil)
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	if len(list.Items) != 2 || list.Items[0].State != "retiring" || list.Items[1].State != "active" || list.Items[1].Version != 2 {
		t.Errorf("after the rotation: %+v", list.Items)
	}
	for _, r := range []*apitest.Response{api.Do(t, "GET", route, org.AdminKey, nil, nil), api.Do(t, "POST", route, org.AdminKey, nil, nil)} {
		if r.Status != http.StatusForbidden {
			t.Errorf("an organization key on the key versions: %d", r.Status)
		}
	}
	var rows []string
	for _, row := range api.DB.PlatformAuditRows(t) {
		rows = append(rows, row.Action)
	}
	if !strings.Contains(strings.Join(rows, " "), "organization_kek.rotate") {
		t.Errorf("no row of the rotation in the platform log: %v", rows)
	}
	var orgRows []string
	for _, row := range api.DB.OrganizationAuditRows(t, org.ID) {
		if row.Action == "organization_kek.rotate" {
			orgRows = append(orgRows, row.Action)
			if row.Detail["from_version"] != float64(1) || row.Detail["to_version"] != float64(2) {
				t.Errorf("the row of the rotation in the organization's log: %v", row.Detail)
			}
		}
	}
	if len(orgRows) != 1 {
		t.Errorf("%d rows of the rotation in the organization's log, want 1", len(orgRows))
	}
}

// Two rotations of the key of an organization at once run one after the other: both answer 200 and one version
// is active.
func TestOrganizationKeyRotationsDoNotCollide(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	api.DB.CompleteUpgrade(t)
	org := api.Organization(t, apitest.UniqueName("org"), 10)
	plat := api.PlatformCaller()
	route := "/v1/organizations/" + org.ID + "/key-versions"
	const n = 4
	status := make(chan int, n)
	for i := 0; i < n; i++ {
		go func() { status <- plat.Do(t, "POST", route, nil, nil).Status }()
	}
	for i := 0; i < n; i++ {
		if got := <-status; got != http.StatusOK {
			t.Errorf("concurrent rotation: %d", got)
		}
	}
	var list struct {
		Items []struct{ State string } `json:"items"`
	}
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	active := 0
	for _, v := range list.Items {
		if v.State == "active" {
			active++
		}
	}
	if len(list.Items) != n+1 || active != 1 {
		t.Errorf("%d versions, %d active, want %d and 1", len(list.Items), active, n+1)
	}
}

// T-1457, the gate: before the upgrade is complete an organization holds no key, and rotating it is upgrade_pending.
func TestOrganizationUpgradePending(t *testing.T) {
	api := apitest.New(t)
	api.DB.SuperExecReplica(t, "the upgrade is pending", `DELETE FROM pandokos.upgrade_completed`)
	plat := api.PlatformCaller()
	org := api.Organization(t, apitest.UniqueName("org"), 1)
	if r := plat.Do(t, "POST", "/v1/organizations/"+org.ID+"/key-versions", nil, nil); r.Status != http.StatusConflict || orgCode(t, r) != "upgrade_pending" {
		t.Errorf("upgrade pending: %d %s", r.Status, r.Body)
	}
	var list struct {
		Items []any `json:"items"`
	}
	ok(t, plat.Do(t, "GET", "/v1/organizations/"+org.ID+"/key-versions", nil, nil), http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Errorf("versions before the upgrade is complete: %v", list.Items)
	}
}

// T-1452 is the platform's emergency controls on a tenant of an organization: suspend and reactivate; the
// platform's suspension cannot be undone by the organization (T-1450).
func TestPlatformEmergencyControlsOnOrganizationTenant(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "t")
	plat := api.PlatformCaller()
	ok(t, plat.Do(t, "POST", "/v1/tenants/"+id+"/suspend", orgReason, nil), http.StatusOK, nil)
	ok(t, plat.Do(t, "POST", "/v1/tenants/"+id+"/reactivate", orgReason, nil), http.StatusOK, nil)
	_, user := api.PlatformAs(t, authz.RolePlatformAdmin)
	ok(t, user.Do(t, "POST", "/v1/tenants/"+id+"/deletion", map[string]any{"reason": apitest.Reason("close"), "confirm_name": "t"}, nil), http.StatusOK, nil)
	if n := api.DB.Count(t, "SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = '"+id+"'"); n != 1 {
		t.Errorf("the deletion request of the platform: %d rows", n)
	}
	actions := func(rows []dbtest.AuditRow) string {
		var a []string
		for _, r := range rows {
			if r.ResourceID == id {
				a = append(a, r.Action)
			}
		}
		return strings.Join(a, " ")
	}
	for name, log := range map[string]string{"platform": actions(api.DB.PlatformAuditRows(t)), "organization": actions(api.DB.OrganizationAuditRows(t, org.ID))} {
		for _, want := range []string{"tenant.suspend", "tenant.reactivate", "tenant.delete_request"} {
			if !strings.Contains(log, want) {
				t.Errorf("the %s log of the tenant has %q, want %s", name, log, want)
			}
		}
	}
}

// T-1458 is the idempotency of createOrganizationTenant and createOrganizationKey: the same Idempotency-Key
// answers the same body and creates once.
func TestOrganizationIdempotency(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	for _, c := range []struct {
		path string
		body map[string]any
	}{
		{"/tenants", map[string]any{"name": "idem"}},
		{"/keys", map[string]any{"service_account": "admin"}},
	} {
		h := orgIdem()
		first := org.Do(t, "POST", c.path, c.body, h)
		second := org.Do(t, "POST", c.path, c.body, h)
		// The replay is the first response without what is shown once (T-819 compares the bodies).
		if c.path == "/tenants" {
			if n := org.API.DB.Count(t, "SELECT count(*)::int FROM pandokos.idempotency_key WHERE key = '"+h.Get("Idempotency-Key")+"' AND resource_type = 'tenant'"); n != 1 {
				t.Errorf("the idempotency row of the tenant does not record the tenant: %d", n)
			}
		}
		if first.Status != http.StatusCreated || second.Status != first.Status || second.Header.Get("Idempotency-Replayed") != "true" {
			t.Errorf("%s: %d %d\n%s\n%s", c.path, first.Status, second.Status, first.Body, second.Body)
		}
	}
}

// T-1459 is the pinned cell: the organization of the pinned tenant reads its tenants; the creation of a tenant and
// of an organization answer cell_pinned, before the body is looked at.
func TestOrganizationPinnedCell(t *testing.T) {
	base, org := apitest.NewOrganization(t)
	id, _ := org.Tenant(t, "pinned")
	tid, err := tenant.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	api := apitest.NewOn(t, base.DB, apitest.WithBase(func(o *admin.BaseOptions) { o.Pin = tenant.PinTo(tid) }))
	if r := api.Do(t, "GET", org.Path("/tenants"), org.AdminKey, nil, nil); r.Status != http.StatusOK || !strings.Contains(string(r.Body), id) {
		t.Errorf("the organization of the pinned tenant: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", org.Path("/tenants"), org.AdminKey, map[string]any{"name": ""}, orgIdem()); r.Status != http.StatusConflict || orgCode(t, r) != "cell_pinned" {
		t.Errorf("createOrganizationTenant: %d %s", r.Status, r.Body)
	}
	if r := api.Do(t, "POST", "/v1/organizations", base.PlatformKey(), map[string]any{"name": apitest.UniqueName("org"), "max_tenants": 1}, orgIdem()); r.Status != http.StatusConflict || orgCode(t, r) != "cell_pinned" {
		t.Errorf("createOrganization: %d %s", r.Status, r.Body)
	}
}

// A name is unique among the tenants that are not deleted: after a tenant is deleted and another is created
// with its name, the name resolves to the new tenant; the ID of the deleted one still resolves to it.
func TestOrganizationTenantNameSkipsDeleted(t *testing.T) {
	api, org := apitest.NewOrganization(t)
	old, _ := org.Tenant(t, "again")
	api.DB.SuperExecReplica(t, "delete", `UPDATE pandokos.tenant SET state = 'deleted' WHERE id = $1::uuid`, old)
	fresh, _ := org.Tenant(t, "again")
	oid, err := organization.ParseID(org.ID)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(ref string) (string, error) {
		var id string
		err := api.Admin.WithOrganization(context.Background(), oid, func(ctx context.Context, tx store.Tx) error {
			var err error
			id, err = admin.OrganizationTenantID(ctx, queries.New(tx), ref)
			return err
		})
		return id, err
	}
	if id, err := resolve("again"); err != nil || id != fresh {
		t.Errorf("the name resolved to %q (%v), want %s (the tenant that is not deleted)", id, err, fresh)
	}
	if id, err := resolve(old); err != nil || id != old {
		t.Errorf("the ID of the deleted tenant resolved to %q (%v), want %s", id, err, old)
	}
}

// T-1448 is also the options of the first administrator: the name of its service account and the expiry of its
// key, as createTenant had them; an expiry that is not in the future is refused.
func TestOrganizationTenantFirstAdministratorOptions(t *testing.T) {
	_, org := apitest.NewOrganization(t)
	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	var got adminapi.OrganizationTenantCreated
	ok(t, org.Do(t, "POST", "/tenants", map[string]any{"name": "opts", "admin_service_account_name": "root", "admin_key_expires_at": exp.Format(time.RFC3339)}, nil), http.StatusCreated, &got)
	if got.AdminServiceAccount.Name != "root" {
		t.Errorf("the administrator is %q, want root", got.AdminServiceAccount.Name)
	}
	if got.AdminKey == nil || got.AdminKey.Key.ExpiresAt == nil || !got.AdminKey.Key.ExpiresAt.Equal(exp) {
		t.Errorf("the key expires at %+v, want %s", got.AdminKey, exp)
	}
	var def adminapi.OrganizationTenantCreated
	ok(t, org.Do(t, "POST", "/tenants", map[string]any{"name": "defaults"}, nil), http.StatusCreated, &def)
	if def.AdminServiceAccount.Name != "admin" || def.AdminKey.Key.ExpiresAt != nil {
		t.Errorf("defaults: %q, expiry %v", def.AdminServiceAccount.Name, def.AdminKey.Key.ExpiresAt)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if r := org.Do(t, "POST", "/tenants", map[string]any{"name": "past", "admin_key_expires_at": past}, nil); r.Status != http.StatusBadRequest {
		t.Errorf("an expiry in the past: %d %s", r.Status, r.Body)
	}
}

// The list of key versions names the transit key of the organization and its state (sprint 13.4): absent when none was
// made, unused while no live version is wrapped by it, destroyed after the worker destroyed it.
func TestOrganizationKeyVersionsTransitKey(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	api.DB.CompleteUpgrade(t)
	org := api.Organization(t, apitest.UniqueName("org"), 10)
	plat := api.PlatformCaller()
	route := "/v1/organizations/" + org.ID + "/key-versions"
	var list adminapi.OrganizationKeyVersionList
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	if list.TransitKey != nil {
		t.Fatalf("a transit key before any was made: %+v", list.TransitKey)
	}
	name := "pandokos-org-" + org.ID
	if _, err := api.DB.Super(t).Exec(ctx(t), `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, $2)`, org.ID, name); err != nil {
		t.Fatal(err)
	}
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	if k := list.TransitKey; k == nil || k.Name != name || k.State != adminapi.OrganizationTransitKeyStateUnused {
		t.Errorf("the transit key of a key wrapped by the installation's: %+v", k)
	}
	if _, err := api.DB.Super(t).Exec(ctx(t), `UPDATE pandokos.organization_transit_key SET destroyed_at = now() WHERE organization_id = $1::uuid`, org.ID); err != nil {
		t.Fatal(err)
	}
	ok(t, plat.Do(t, "GET", route, nil, nil), http.StatusOK, &list)
	if k := list.TransitKey; k == nil || k.State != adminapi.OrganizationTransitKeyStateDestroyed {
		t.Errorf("the transit key after its destruction: %+v", k)
	}
}
