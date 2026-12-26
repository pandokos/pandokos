package gwadmin_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/topology"
)

// T-1697: after the move of the gateway's roles to the module, an account with inference invokes a model, a
// member with usage-viewer reads usage and exports events and nothing more, and listRoles of a tenant is the
// list of v0.5 and one role more.
func TestRolesOfTheGatewayAfterTheMove(t *testing.T) {
	t.Parallel()
	t.Run("inference invokes a model", func(t *testing.T) {
		t.Parallel()
		w := topology.New(t)
		p := w.Start("gateway,admin,worker")
		w.Catalogue()
		tn := w.AddTenant("moved") // its program's account holds inference
		if status, _ := p.Call(t, tn.Key, fakeprovider.ModelBasic); status != http.StatusOK {
			t.Errorf("a call of an account with inference: %d", status)
		}
	})
	t.Run("usage-viewer reads usage and events, and listRoles", func(t *testing.T) {
		t.Parallel()
		api := apitest.NewPeople(t, apitest.PeopleConfig{})
		tn, key := api.Tenant(t, apitest.UniqueName("moved"))
		base := "/v1/tenants/" + tn.ID
		viewer := api.MemberAs(t, tn.ID, "usage-viewer")
		for path, want := range map[string]int{"/usage-records": 200, "/events/export": 200, "/credentials": 403, "/members": 403} {
			if r := viewer.Do(t, "GET", base+path, nil, nil); r.Status != want {
				t.Errorf("usage-viewer GET %s: %d, want %d\n%s", path, r.Status, want, r.Body)
			}
		}
		r := viewer.Do(t, "GET", "/v1/me", nil, nil)
		var me adminapi.Me
		if r.Status != 200 {
			t.Fatalf("getMe: %d %s", r.Status, r.Body)
		}
		r.JSON(t, &me)
		want := []string{"event:read", "identity:read", "limit:read", "model:read", "price_list:read", "session:self", "usage:read"}
		if len(me.Memberships) != 1 || !slices.Equal(me.Memberships[0].Permissions, want) {
			t.Errorf("usage-viewer holds %+v, want %v", me.Memberships, want)
		}

		r = api.Do(t, "GET", "/v1/roles", key, nil, nil)
		var roles adminapi.BuiltinRoleList
		if r.Status != 200 {
			t.Fatalf("listRoles: %d %s", r.Status, r.Body)
		}
		r.JSON(t, &roles)
		var names []string
		for _, role := range roles.Items {
			names = append(names, role.Name)
		}
		wantNames := []string{"owner", "tenant-admin", "credential-manager", "usage-viewer", "auditor", "developer", "inference", "read-only",
			"platform-admin", "platform-auditor", "platform-metrics", "organization-admin", "organization-auditor", "organization-billing", "connection-user", "pseudonymization-user"}
		if !slices.Equal(names, wantNames) {
			t.Errorf("listRoles is %v, want %v", names, wantNames)
		}
	})
}
