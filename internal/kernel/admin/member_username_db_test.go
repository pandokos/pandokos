package admin_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// T-2570 and T-2571: a member that an organization manages is listed with the username of its account there,
// and the filter by username finds it, also next to a member that the tenant manages under the same name.
func TestMemberUsernameOfAnOrganizationUser(t *testing.T) {
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	d := api.DB
	ta, keyA := api.Tenant(t, "tenant-a")
	tid := mustTenantID(t, ta.ID)
	org := d.OrganizationOf(t, tid)
	base := "/v1/tenants/" + ta.ID + "/members"

	ofOrg := d.SeedOrganizationUser(t, org, "same.name")
	d.Member(t, tid, ofOrg.ID, []string{"tenant-admin"})
	ofTenant := d.TenantUser(t, tid, "same.name", []string{"tenant-admin"})
	// A user of the organization that signs in through its provider has no local account.
	var federated string
	if err := d.Super(t).QueryRow(context.Background(), `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id)
		INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id::text`,
		org.String()).Scan(&federated); err != nil {
		t.Fatal(err)
	}
	d.Member(t, tid, federated, []string{"tenant-admin"})

	check := func(what string, m map[string]any, username string) {
		t.Helper()
		if text(m, "username") != username || text(m, "managed_by") != "organization" {
			t.Errorf("%s: %v, want the username %q and managed_by organization", what, m, username)
		}
		for _, field := range []string{"must_change_password", "locked_until"} {
			if _, ok := m[field]; ok {
				t.Errorf("%s holds %s: %v", what, field, m)
			}
		}
	}
	listed := map[string]map[string]any{}
	for _, m := range items(t, "list", api.Do(t, http.MethodGet, base, keyA, nil, nil)) {
		listed[text(m, "user_id")] = m
	}
	check("the list", listed[ofOrg.ID], "same.name")
	check("the list, through the provider", listed[federated], "")
	check("the member", object(t, "get", api.Do(t, http.MethodGet, base+"/"+ofOrg.ID, keyA, nil, nil), http.StatusOK), "same.name")
	check("the member, through the provider", object(t, "get", api.Do(t, http.MethodGet, base+"/"+federated, keyA, nil, nil), http.StatusOK), "")

	found := func(query string) []string {
		t.Helper()
		var ids []string
		for _, m := range items(t, query, api.Do(t, http.MethodGet, base+query, keyA, nil, nil)) {
			ids = append(ids, text(m, "user_id"))
		}
		slices.Sort(ids)
		return ids
	}
	both := []string{ofOrg.ID, ofTenant.ID}
	slices.Sort(both)
	if got := found("?username=same.name"); !slices.Equal(got, both) {
		t.Errorf("the members named same.name are %v, want %v", got, both)
	}
	// A page of one, then the rest.
	first := object(t, "page", api.Do(t, http.MethodGet, base+"?username=same.name&limit=1", keyA, nil, nil), http.StatusOK)
	cursor := text(first, "next_cursor")
	if cursor == "" {
		t.Fatalf("the first of two members has no next page: %v", first)
	}
	if got := found("?username=same.name&limit=1&cursor=" + cursor); len(got) != 1 {
		t.Errorf("the second page: %v", got)
	}

	removed := object(t, "remove", api.Do(t, http.MethodDelete, base+"/"+ofOrg.ID, keyA, nil, nil), http.StatusOK)
	check("the removed member", removed, "same.name")
	if got := found("?username=same.name"); !slices.Equal(got, []string{ofTenant.ID}) {
		t.Errorf("after the removal: %v", got)
	}
	if r := api.Do(t, http.MethodGet, base+"/"+ofOrg.ID, keyA, nil, nil); r.Status != http.StatusNotFound || strings.Contains(string(r.Body), "same.name") {
		t.Errorf("a user that is no member any more: %d %s", r.Status, r.Body)
	}
}
