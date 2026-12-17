package admin_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestOrganizationPinnedCellAdministration is T-1590: on a cell pinned to organization A, the routes of organization B and
// of its tenants are 404 as for an organization that does not exist, whoever asks; createOrganization is 409
// cell_pinned; the pinned organization creates a tenant, which is served at once, and the tenants of the
// organization are served through their own routes.
func TestOrganizationPinnedCellAdministration(t *testing.T) {
	t.Parallel()
	base, orgA := apitest.NewOrganization(t)
	orgB := base.Organization(t, apitest.UniqueName("org"), 5)
	plat := base.PlatformKey()
	tenantA, keyA := orgA.Tenant(t, "opin-a")
	tenantB, keyB := orgB.Tenant(t, "opin-b")

	var mu sync.Mutex
	var guards []string
	id, err := organization.ParseID(orgA.ID)
	if err != nil {
		t.Fatal(err)
	}
	api := apitest.NewOn(t, base.DB, apitest.WithBase(func(o *admin.BaseOptions) {
		o.Pin = tenant.PinToOrganization(id)
		// The store of the server is pinned too, as the one of a cell is: the tenant that the organization creates
		// after the start is checked on the transaction that creates it, before it is committed.
		o.DB = base.DB.OpenPinned(t, store.RoleAdmin, tenant.PinToOrganization(id), nil)
		o.OnPinRefusal = func(g string) { mu.Lock(); guards = append(guards, g); mu.Unlock() }
	}))
	count := func(guard string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, g := range guards {
			if g == guard {
				n++
			}
		}
		return n
	}
	missing := "0192f0f0-0000-7000-8000-0000000000ff"

	var orgRoutes, tenantRoutes []string
	for _, op := range adminapi.Operations {
		if op.Method != http.MethodGet || op.Public || len(op.PathParams) != 1 {
			continue
		}
		switch op.PathParams[0].Name {
		case "organization":
			orgRoutes = append(orgRoutes, strings.Replace(op.Path, "{organization}", "%s", 1))
		case "tenant":
			tenantRoutes = append(tenantRoutes, strings.Replace(op.Path, "{tenant}", "%s", 1))
		}
	}
	if len(orgRoutes) < 8 || len(tenantRoutes) < 10 {
		t.Fatalf("found %d organization routes and %d tenant routes in the document", len(orgRoutes), len(tenantRoutes))
	}

	t.Run("another organization's routes are 404, as if it did not exist", func(t *testing.T) {
		before := count("admin")
		for name, key := range map[string]string{"a platform key": plat, "the organization's own administrator": orgB.AdminKey} {
			for _, route := range orgRoutes {
				path := strings.Replace(route, "%s", orgB.ID, 1)
				if pool := base.Do(t, "GET", path, key, nil, nil); pool.Status == http.StatusForbidden {
					continue // this key has no permission on the route in a pool cell either
				}
				got := api.Do(t, "GET", path, key, nil, nil)
				if got.Status != 404 || got.Problem() != "not_found" {
					t.Errorf("%s: GET %s: %d %s, want 404 not_found", name, path, got.Status, got.Body)
					continue
				}
				absent := api.Do(t, "GET", strings.Replace(route, "%s", missing, 1), key, nil, nil)
				if name == "a platform key" {
					sameProblem(t, "GET "+path+" against an organization that does not exist", got, absent)
				}
			}
		}
		if count("admin") <= before {
			t.Error("the refusals were not counted with the guard admin")
		}
		r := api.Do(t, "POST", "/v1/organizations/"+orgB.ID+"/tenants", orgB.AdminKey, map[string]any{"name": "intruder"}, nil)
		if r.Status != 404 {
			t.Errorf("creating a tenant in another organization: %d %s, want 404", r.Status, r.Body)
		}
		var n int
		if err := api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.tenant WHERE name = 'intruder'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the refused write left %d rows (%v)", n, err)
		}
	})

	t.Run("the tenants of another organization are 404", func(t *testing.T) {
		for name, key := range map[string]string{"a platform key": plat, "the tenant's own administrator": keyB} {
			for _, route := range tenantRoutes {
				path := strings.Replace(route, "%s", tenantB, 1)
				if pool := base.Do(t, "GET", path, key, nil, nil); pool.Status == http.StatusForbidden {
					continue
				}
				if got := api.Do(t, "GET", path, key, nil, nil); got.Status != 404 || got.Problem() != "not_found" {
					t.Errorf("%s: GET %s: %d %s, want 404 not_found", name, path, got.Status, got.Body)
				}
			}
		}
		if r := api.Do(t, "POST", "/v1/tenants/"+tenantB+"/suspend", plat, map[string]any{"reason": apitest.Reason("pin")}, nil); r.Status != 404 {
			t.Errorf("suspending a tenant of another organization: %d %s", r.Status, r.Body)
		}
	})

	t.Run("createOrganization is 409 cell_pinned", func(t *testing.T) {
		before := count("create")
		r := api.Do(t, "POST", "/v1/organizations", plat, map[string]any{"name": "a-second-organization", "max_tenants": 1}, nil)
		if r.Status != 409 || r.Problem() != "cell_pinned" {
			t.Fatalf("createOrganization: %d %s, want 409 cell_pinned", r.Status, r.Body)
		}
		if p := problem(t, r); !strings.Contains(p.Detail, "organization") {
			t.Errorf("detail %q does not name the organization the cell serves", p.Detail)
		}
		if count("create") != before+1 {
			t.Errorf("guard create counted %d times, want 1", count("create")-before)
		}
		var n int
		if err := api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization WHERE name = 'a-second-organization'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the refused creation left %d rows (%v)", n, err)
		}
	})

	t.Run("the pinned organization's routes work and it creates a tenant that is served", func(t *testing.T) {
		for _, route := range orgRoutes {
			path := strings.Replace(route, "%s", orgA.ID, 1)
			got := api.Do(t, "GET", path, orgA.AdminKey, nil, nil)
			absent := api.Do(t, "GET", strings.Replace(route, "%s", missing, 1), orgA.AdminKey, nil, nil)
			if got.Status == absent.Status && string(got.Body) == string(absent.Body) && got.Status == 404 {
				t.Errorf("GET %s answers as for an organization that does not exist", path)
			}
		}
		r := api.Do(t, "POST", "/v1/organizations/"+orgA.ID+"/tenants", orgA.AdminKey, map[string]any{"name": "opin-created-here"}, nil)
		if r.Status != 201 {
			t.Fatalf("the pinned organization creates a tenant: %d %s", r.Status, r.Body)
		}
		var out struct {
			Tenant   struct{ ID string }     `json:"tenant"`
			AdminKey struct{ Secret string } `json:"admin_key"`
		}
		r.JSON(t, &out)
		api.Track(out.AdminKey.Secret)
		if got := api.Do(t, "GET", "/v1/tenants/"+out.Tenant.ID+"/credentials", out.AdminKey.Secret, nil, nil); got.Status != 200 {
			t.Errorf("the tenant just created, through its own key: %d %s", got.Status, got.Body)
		}
		if got := api.Do(t, "GET", "/v1/tenants/"+tenantA+"/credentials", keyA, nil, nil); got.Status != 200 {
			t.Errorf("the organization's existing tenant: %d %s", got.Status, got.Body)
		}
		if got := api.Do(t, "GET", "/v1/me", plat, nil, nil); got.Status != 200 {
			t.Errorf("a platform key on /v1/me: %d", got.Status)
		}
	})
}
