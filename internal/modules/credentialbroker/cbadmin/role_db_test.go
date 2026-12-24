package cbadmin_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// T-1691: a service account is given connection-user and its principal holds connection:use; a member is refused
// it; listRoles shows it last, not for people; a custom role cannot take its name and may hold connection:use.
func TestConnectionUserOverTheAPI(t *testing.T) {
	t.Parallel()
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	w := worldOn(t, api)
	base := "/v1/tenants/" + w.tid

	// The role alone holds no permission of the administration: getMe is refused. Beside read-only, which does
	// not hold connection:use, the principal shows it.
	refused(t, "getMe of connection-user alone", api.AsRole(t, w.tid, "connection-user").Do(t, "GET", "/v1/me", nil, nil), 403, "forbidden")
	var sa struct {
		ID    string   `json:"id"`
		Roles []string `json:"roles"`
	}
	r := w.do(t, "POST", base+"/service-accounts", obj{"name": "program", "roles": []string{"connection-user", "read-only"}})
	if r.Status != 201 {
		t.Fatalf("a service account with connection-user: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &sa)
	if !slices.Contains(sa.Roles, "connection-user") {
		t.Errorf("the roles of the account: %v", sa.Roles)
	}
	var key struct {
		Secret string `json:"secret"`
	}
	r = w.do(t, "POST", base+"/virtual-keys", obj{"service_account_id": sa.ID})
	if r.Status != 201 {
		t.Fatalf("a key: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &key)
	var me struct {
		Permissions []string `json:"permissions"`
	}
	r = api.Do(t, "GET", "/v1/me", key.Secret, nil, nil)
	if r.Status != 200 {
		t.Fatalf("getMe: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &me)
	if !slices.Contains(me.Permissions, "connection:use") {
		t.Errorf("the principal holds %v, want connection:use among them", me.Permissions)
	}

	r = w.do(t, "POST", base+"/members", obj{"account": "new", "username": "connection.person", "roles": []string{"connection-user"}})
	refused(t, "a member with connection-user", r, 400, "invalid_request")
	if !slices.Contains(fields(r), "roles") {
		t.Errorf("the fields of the refusal: %v", fields(r))
	}

	r = w.do(t, "GET", "/v1/roles", nil)
	var list struct {
		Items []struct {
			Name    string `json:"name"`
			Members bool   `json:"members"`
		} `json:"items"`
	}
	if r.Status != 200 {
		t.Fatalf("listRoles: %d %s", r.Status, r.Body)
	}
	if err := json.Unmarshal(r.Body, &list); err != nil || len(list.Items) == 0 {
		t.Fatalf("listRoles: %v %s", err, r.Body)
	}
	// pseudonymization-user, of a later module, comes after it.
	if n := len(list.Items); n < 2 || list.Items[n-2].Name != "connection-user" || list.Items[n-2].Members || list.Items[n-1].Name != "pseudonymization-user" {
		t.Errorf("the last roles of listRoles are %+v", list.Items)
	}

	r = w.do(t, "POST", base+"/roles", obj{"name": "connection-user", "permissions": []string{"connection:read"}})
	refused(t, "a custom role named connection-user", r, 400, "invalid_request")
	if !slices.Contains(fields(r), "name") {
		t.Errorf("the fields of the refusal: %v", fields(r))
	}
	if r := w.do(t, "POST", base+"/roles", obj{"name": "caller", "permissions": []string{"connection:use"}}); r.Status != 201 {
		t.Errorf("a custom role with connection:use: %d %s", r.Status, r.Body)
	}
}
