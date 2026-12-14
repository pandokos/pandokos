package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

func signIn(t *testing.T, api *apitest.API, organization, username, password string) (*apitest.Browser, *apitest.Response) {
	t.Helper()
	b := api.NewBrowser()
	body := map[string]any{"username": username, "password": password}
	if organization != "" {
		body["organization"] = organization
	}
	return b, b.Do(t, http.MethodPost, "/v1/auth/sign-in", body, nil)
}

// T-1515 is the users of an organization: create (the generated password once), list, get, update, disable (the
// sessions end), enable, unlock, reset the password, revoke the sessions; no escalation of organization roles.
func TestOrganizationUsers(t *testing.T) {
	apitest.Need(t, "P1", "createOrganizationUser", "listOrganizationUsers", "getOrganizationUser", "updateOrganizationUser",
		"disableOrganizationUser", "enableOrganizationUser", "unlockOrganizationUser", "resetOrganizationUserPassword", "revokeOrganizationUserSessions")
	api, org := apitest.NewOrganization(t)
	api.DB.CompleteUpgrade(t) // an organization user is made once the upgrade is complete
	username := apitest.UniqueName("person")
	out := object(t, "create", org.Do(t, http.MethodPost, "/users", map[string]any{"username": username, "display_name": "A Person", "email": "person@example.test", "roles": []string{"organization-auditor"}}, newIdem()), http.StatusCreated)
	user := member(out, "user")
	id := text(user, "id")
	pw := text(out, "initial_password")
	if id == "" || pw == "" || user["must_change_password"] != true {
		t.Fatalf("created user: %v", out)
	}
	list := org.Do(t, http.MethodGet, "/users", nil, nil)
	noSecret(t, "list", list, pw)
	if !hasItem(items(t, "list", list), "username", username) {
		t.Error("the list does not hold the user")
	}
	for _, ref := range []string{id, username} {
		got := org.Do(t, http.MethodGet, "/users/"+ref, nil, nil)
		noSecret(t, "get", got, pw)
		status(t, "get "+ref, got, http.StatusOK)
	}
	status(t, "the same username again", org.Do(t, http.MethodPost, "/users", map[string]any{"username": username, "roles": []string{"organization-auditor"}}, newIdem()), http.StatusConflict)
	object(t, "update", org.Do(t, http.MethodPatch, "/users/"+id, map[string]any{"display_name": "Renamed", "roles": []string{"organization-admin"}}, nil), http.StatusOK)

	b, r := signIn(t, api, org.Name, username, pw)
	status(t, "sign-in", r, http.StatusOK)
	status(t, "the session works", b.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusOK)
	object(t, "disable", org.Do(t, http.MethodPost, "/users/"+id+"/disable", map[string]any{}, nil), http.StatusOK)
	status(t, "the session ended", b.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusUnauthorized)
	_, r = signIn(t, api, org.Name, username, pw)
	status(t, "sign-in of a disabled user", r, http.StatusUnauthorized)
	object(t, "enable", org.Do(t, http.MethodPost, "/users/"+id+"/enable", map[string]any{}, nil), http.StatusOK)

	// Lock the account with failures, then unlock it.
	for i := 0; i < 12; i++ {
		signIn(t, api, org.Name, username, dbtest.NewPassword(t))
	}
	object(t, "unlock", org.Do(t, http.MethodPost, "/users/"+id+"/unlock", map[string]any{}, nil), http.StatusOK)
	b, r = signIn(t, api, org.Name, username, pw)
	status(t, "sign-in after the unlock", r, http.StatusOK)
	reset := object(t, "reset", org.Do(t, http.MethodPost, "/users/"+id+"/reset-password", map[string]any{}, nil), http.StatusOK)
	if text(reset, "initial_password") == "" || text(reset, "initial_password") == pw {
		t.Errorf("reset: %v", reset)
	}
	status(t, "the session after the reset", b.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusUnauthorized)
	b, r = signIn(t, api, org.Name, username, text(reset, "initial_password"))
	status(t, "sign-in with the new password", r, http.StatusOK)
	object(t, "revoke sessions", org.Do(t, http.MethodPost, "/users/"+id+"/revoke-sessions", map[string]any{}, nil), http.StatusOK)
	status(t, "the session after the revoke", b.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusUnauthorized)

	// No escalation: an auditor user changes no user and gives no role.
	_, auditor := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	status(t, "auditor reads", auditor.Do(t, http.MethodGet, org.Path("/users"), nil, nil), http.StatusOK)
	status(t, "auditor creates", auditor.Do(t, http.MethodPost, org.Path("/users"), map[string]any{"username": apitest.UniqueName("person"), "roles": []string{"organization-admin"}}, newIdem()), http.StatusForbidden)
	status(t, "a tenant role in the roles", org.Do(t, http.MethodPost, "/users", map[string]any{"username": apitest.UniqueName("person"), "roles": []string{"tenant-admin"}}, newIdem()), http.StatusBadRequest, "invalid_request")
}

// T-1516 is sign-in with an organization: the same username in two organizations and at the platform are three
// accounts; an unknown organization answers as an unknown user does; failures are throttled per organization; the
// must-change flow.
func TestSignInPerOrganization(t *testing.T) {
	apitest.Need(t, "P2", "createOrganizationUser")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	a, b := api.Organization(t, apitest.UniqueName("org"), 5), api.Organization(t, apitest.UniqueName("org"), 5)
	const username = "same.name"
	api.DB.CompleteUpgrade(t) // an organization user is made once the upgrade is complete
	mk := func(o *apitest.Organization) string {
		out := object(t, "create", o.Do(t, http.MethodPost, "/users", map[string]any{"username": username, "roles": []string{"organization-auditor"}}, newIdem()), http.StatusCreated)
		return text(out, "initial_password")
	}
	pa, pb := mk(a), mk(b)
	platform := api.DB.PlatformUser(t, username, []string{"platform-auditor"})
	if pa == pb || pa == platform.Password {
		t.Fatal("two accounts were given one password")
	}
	for name, c := range map[string]struct{ org, pw string }{"A": {a.Name, pa}, "B": {b.Name, pb}, "the platform": {"", platform.Password}} {
		if _, r := signIn(t, api, c.org, username, c.pw); r.Status != http.StatusOK {
			t.Errorf("sign-in of %s: %d %s", name, r.Status, r.Body)
		}
	}
	if _, r := signIn(t, api, a.Name, username, pb); r.Status != http.StatusUnauthorized {
		t.Errorf("the password of B in A: %d", r.Status)
	}
	if _, r := signIn(t, api, "", username, pa); r.Status != http.StatusUnauthorized {
		t.Errorf("the password of A at the platform: %d", r.Status)
	}

	// An unknown organization is an unknown user: the same status and the same body.
	_, unknownOrg := signIn(t, api, apitest.UniqueName("nobody"), username, pa)
	_, unknownUser := signIn(t, api, a.Name, apitest.UniqueName("nobody"), pa)
	_, wrongPassword := signIn(t, api, a.Name, username, dbtest.NewPassword(t))
	for name, r := range map[string]*apitest.Response{"unknown user": unknownUser, "wrong password": wrongPassword} {
		if r.Status != unknownOrg.Status || r.Problem() != unknownOrg.Problem() || string(stripIDs(r.Body)) != string(stripIDs(unknownOrg.Body)) {
			t.Errorf("an unknown organization answers %d %s, %s answers %d %s", unknownOrg.Status, unknownOrg.Body, name, r.Status, r.Body)
		}
	}
	// The methods of an organization the same.
	if r := api.Do(t, http.MethodGet, "/v1/auth/methods?organization="+apitest.UniqueName("nobody"), "", nil, nil); r.Status != http.StatusOK {
		t.Errorf("methods of an unknown organization: %d", r.Status)
	} else if known := api.Do(t, http.MethodGet, "/v1/auth/methods?organization="+a.Name, "", nil, nil); string(known.Body) != string(r.Body) {
		t.Errorf("the methods of an unknown organization differ from a known one's:\n%s\n%s", r.Body, known.Body)
	}

	// Throttling is per organization: failures in A do not lock the same name in B.
	for i := 0; i < 15; i++ {
		signIn(t, api, a.Name, username, dbtest.NewPassword(t))
	}
	if _, r := signIn(t, api, a.Name, username, pa); r.Status == http.StatusOK {
		t.Error("the account of A signed in after fifteen failures")
	}
	if _, r := signIn(t, api, b.Name, username, pb); r.Status != http.StatusOK {
		t.Errorf("the account of B is locked by the failures in A: %d %s", r.Status, r.Body)
	}

	// The generated password must be changed first.
	br, r := signIn(t, api, b.Name, username, pb)
	status(t, "sign-in", r, http.StatusOK)
	status(t, "an operation before the change", br.Do(t, http.MethodGet, "/v1/auth/sessions", nil, nil), http.StatusForbidden, "password_change_required")
	next := dbtest.NewPassword(t)
	status(t, "the change", br.Do(t, http.MethodPost, "/v1/auth/password", map[string]any{"current_password": pb, "new_password": next}, nil), http.StatusOK)
	status(t, "an operation after the change", br.Do(t, http.MethodGet, "/v1/auth/sessions", nil, nil), http.StatusOK)
}

// stripIDs removes the request identifier of a problem body, which differs for every answer.
func stripIDs(body []byte) []byte {
	var out []string
	for _, l := range strings.Split(string(body), ",") {
		if !strings.Contains(l, "request_id") && !strings.Contains(l, "instance") {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, ","))
}

// T-1517 is the session of a user of an organization: the organization permissions follow the role; the memberships
// the organization sets give tenant roles in its tenants only; another organization's tenant is 404.
func TestOrganizationUserSession(t *testing.T) {
	apitest.Need(t, "P1", "createOrganizationUser", "putOrganizationUserMembership", "deleteOrganizationUserMembership", "getOrganizationUserMembership")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "session")
	other, _ := org.Tenant(t, "session-other")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	foreignTenant, _ := foreign.Tenant(t, "foreign")

	_, auditor := apitest.NewOrganizationUser(t, org, "organization-auditor")
	status(t, "an auditor user reads the tenants", auditor.Do(t, http.MethodGet, org.Path("/tenants"), nil, nil), http.StatusOK)
	status(t, "an auditor user creates a tenant", auditor.Do(t, http.MethodPost, org.Path("/tenants"), map[string]any{"name": apitest.UniqueName("t")}, newIdem()), http.StatusForbidden)
	status(t, "another organization's routes", auditor.Do(t, http.MethodGet, foreign.Path("/tenants"), nil, nil), http.StatusNotFound)
	admin, adminBrowser := apitest.NewOrganizationUser(t, org, "organization-admin")
	status(t, "an administrator user creates a tenant", adminBrowser.Do(t, http.MethodPost, org.Path("/tenants"), map[string]any{"name": apitest.UniqueName("t")}, newIdem()), http.StatusCreated)

	// No membership: no tenant role.
	status(t, "a tenant without a membership", adminBrowser.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/service-accounts", nil, nil), http.StatusForbidden)
	put := org.Do(t, http.MethodPut, "/users/"+admin.ID+"/tenants/"+tid, map[string]any{"roles": []string{"tenant-admin"}}, nil)
	status(t, "set the membership", put, http.StatusOK)
	status(t, "the tenant role in its tenant", adminBrowser.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/service-accounts", nil, nil), http.StatusOK)
	status(t, "the same tenant role in another tenant", adminBrowser.Do(t, http.MethodGet, "/v1/tenants/"+other+"/service-accounts", nil, nil), http.StatusForbidden)
	status(t, "another organization's tenant", org.Do(t, http.MethodPut, "/users/"+admin.ID+"/tenants/"+foreignTenant, map[string]any{"roles": []string{"tenant-admin"}}, nil), http.StatusNotFound)
	status(t, "a role that does not exist in a tenant", org.Do(t, http.MethodPut, "/users/"+admin.ID+"/tenants/"+tid, map[string]any{"roles": []string{"nonexistent"}}, nil), http.StatusBadRequest, "invalid_request")
	got := object(t, "membership", org.Do(t, http.MethodGet, "/users/"+admin.ID+"/tenants/"+tid, nil, nil), http.StatusOK)
	if member(got, "tenant")["id"] != tid {
		t.Errorf("membership: %v", got)
	}
	status(t, "remove the membership", org.Do(t, http.MethodDelete, "/users/"+admin.ID+"/tenants/"+tid, nil, nil), http.StatusNoContent)
	status(t, "the tenant role after the removal", adminBrowser.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/service-accounts", nil, nil), http.StatusForbidden)
}

// T-1518 is the members seen by a tenant: an organization user appears and can be removed, cannot be added by the
// tenant, and a platform-managed local user can no longer be added (400).
func TestTenantMembersOfAnOrganization(t *testing.T) {
	apitest.Need(t, "P1", "createOrganizationUser", "putOrganizationUserMembership")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "members")
	owner := api.Owner(t, tid)
	u, _ := apitest.NewOrganizationUser(t, org, "organization-auditor")
	status(t, "set the membership", org.Do(t, http.MethodPut, "/users/"+u.ID+"/tenants/"+tid, map[string]any{"roles": []string{"read-only"}}, nil), http.StatusOK)
	members := items(t, "members", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members", nil, nil))
	if !hasItem(members, "id", u.ID) && !hasItem(members, "user_id", u.ID) {
		t.Errorf("the tenant does not see the organization user: %v", members)
	}
	for _, m := range members {
		if m["user_id"] == u.ID && m["managed_by"] != "organization" {
			t.Errorf("an organization user is managed by %v", m["managed_by"])
		}
	}
	// The tenant cannot add a user of its own organization (400), and another organization's user is not found.
	other, _ := org.Tenant(t, "members-other")
	add := api.Owner(t, other).Do(t, http.MethodPost, "/v1/tenants/"+other+"/members", map[string]any{"account": "existing", "user_id": u.ID, "roles": []string{"read-only"}}, newIdem())
	status(t, "a tenant adds a user of its organization", add, http.StatusBadRequest, "invalid_request")
	foreign := api.Organization(t, apitest.UniqueName("org"), 5)
	stranger, _ := apitest.NewOrganizationUser(t, foreign, "organization-auditor")
	add = api.Owner(t, other).Do(t, http.MethodPost, "/v1/tenants/"+other+"/members", map[string]any{"account": "existing", "user_id": stranger.ID, "roles": []string{"read-only"}}, newIdem())
	status(t, "a tenant adds a user of another organization", add, http.StatusNotFound)
	// The roles are the organization's to set; the tenant removes the membership all the same.
	one := object(t, "member", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/members/"+u.ID, nil, nil), http.StatusOK)
	if one["managed_by"] != "organization" {
		t.Errorf("the member of an organization user is managed by %v", one["managed_by"])
	}
	status(t, "the tenant changes the roles", owner.Do(t, http.MethodPatch, "/v1/tenants/"+tid+"/members/"+u.ID, map[string]any{"roles": []string{"tenant-admin"}}, nil), http.StatusConflict)
	// A platform-managed local user is added until the upgrade is complete (the epic 4 tests); after it the split of
	// the people (T-1519, part P2) leaves none to add.
	status(t, "remove the organization user", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/members/"+u.ID, nil, nil), http.StatusOK)
	status(t, "the membership is gone", org.Do(t, http.MethodGet, "/users/"+u.ID+"/tenants/"+tid, nil, nil), http.StatusNotFound)
}

// T-1519 is the split of a platform-managed local user at completion: the person signs in with the organization and
// the old password and holds the old tenant roles; the platform account without a platform role is disabled.
func TestSignInAfterTheSplit(t *testing.T) {
	apitest.Need(t, "P2", "createOrganizationUser")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "split")
	person := api.DB.PlatformUser(t, apitest.UniqueName("split"), nil)
	api.DB.Member(t, mustTenantID(t, tid), person.ID, []string{"tenant-admin"})
	keeper := api.DB.PlatformUser(t, apitest.UniqueName("keeper"), []string{"platform-auditor"})
	api.DB.Member(t, mustTenantID(t, tid), keeper.ID, []string{"read-only"})
	if _, r := signIn(t, api, "", person.Username, person.Password); r.Status != http.StatusOK {
		t.Fatalf("sign-in before the split: %d %s", r.Status, r.Body)
	}
	api.DB.CompleteUpgrade(t)
	if _, err := api.DB.Open(t, store.RoleWorker).ConvertIdentity(t.Context()); err != nil {
		t.Fatal(err)
	}
	b, r := signIn(t, api, org.Name, person.Username, person.Password)
	status(t, "sign-in with the organization", r, http.StatusOK)
	status(t, "the old tenant role", b.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/service-accounts", nil, nil), http.StatusOK)
	if _, r := signIn(t, api, "", person.Username, person.Password); r.Status != http.StatusUnauthorized {
		t.Errorf("sign-in at the platform after the split: %d", r.Status)
	}
	// A platform-managed local user is no longer added by a tenant: the one that was disabled by the split and the
	// one that is kept because it holds a platform role.
	other, _ := org.Tenant(t, "split-other")
	for _, u := range []dbtest.Person{person, keeper} {
		for _, by := range []map[string]any{{"user_id": u.ID}, {"username": u.Username}} {
			body := map[string]any{"account": "existing", "roles": []string{"read-only"}}
			for k, v := range by {
				body[k] = v
			}
			status(t, "a tenant adds the platform-managed user "+u.Username, api.Owner(t, other).Do(t, http.MethodPost, "/v1/tenants/"+other+"/members", body, newIdem()), http.StatusBadRequest, "invalid_request")
		}
	}
}
