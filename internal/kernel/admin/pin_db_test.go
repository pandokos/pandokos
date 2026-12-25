package admin_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestPinnedCellAdministration is T-1289: on a cell pinned to the organization of A, the routes of another tenant are 404 for
// a platform key, a tenant key and a support action, exactly as for a tenant that does not exist;
// createOrganization is 409 cell_pinned; the pinned tenant's routes work.
func TestPinnedCellAdministration(t *testing.T) {
	t.Parallel()
	// Two tenants made while the cell was a pool, as in a database that holds another tenant by mistake.
	base := apitest.New(t)
	plat := base.PlatformKey()
	a, ka := base.Tenant(t, "pin-a")
	elsewhere := base.Organization(t, "pin-elsewhere", 5)
	bID, kb := elsewhere.Tenant(t, "pin-b")
	b := struct{ ID string }{bID}
	actionB := apitest.OpenSupport(t, base.PlatformCaller(), b.ID, authz.MemberRead, authz.RoleRead)
	if actionB == "" {
		t.Fatal("no support action")
	}

	var mu sync.Mutex
	var guards []string
	aID, err := tenant.ParseID(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	api := apitest.NewOn(t, base.DB, apitest.WithBase(func(o *admin.BaseOptions) {
		o.Pin = tenant.PinToOrganization(base.DB.OrganizationOf(t, aID))
		o.OnPinRefusal = func(g string) { mu.Lock(); guards = append(guards, g); mu.Unlock() }
	}))
	missing := "0192f0f0-0000-7000-8000-0000000000ff"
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

	// The collection routes of a tenant, found in the document, not listed here.
	var collections []string
	for _, op := range adminapi.Operations {
		if op.Method == http.MethodGet && len(op.PathParams) == 1 && op.PathParams[0].Name == "tenant" && !op.Public {
			collections = append(collections, strings.Replace(op.Path, "{tenant}", "%s", 1))
		}
	}
	if len(collections) < 10 {
		t.Fatalf("only %d tenant routes found in the API document", len(collections))
	}

	t.Run("another tenant's routes are 404, as if it did not exist", func(t *testing.T) {
		before := count("admin")
		for name, key := range map[string]string{"a platform key": plat, "the tenant's own administrator": kb} {
			for _, route := range collections {
				path := strings.Replace(route, "%s", b.ID, 1)
				got := api.Do(t, "GET", path, key, nil, nil)
				if got.Status != 404 || got.Problem() != "not_found" {
					t.Errorf("%s: GET %s: %d %s, want 404 not_found", name, path, got.Status, got.Body)
					continue
				}
				absent := api.Do(t, "GET", strings.Replace(route, "%s", missing, 1), key, nil, nil)
				if name == "a platform key" {
					sameProblem(t, "GET "+path+" against an absent tenant", got, absent)
				}
			}
		}
		if count("admin") <= before {
			t.Error("the refusals were not counted with the guard admin")
		}
		// A write is refused and does nothing.
		sus := api.Do(t, "POST", "/v1/tenants/"+b.ID+"/suspend", plat, map[string]any{"reason": apitest.Reason("pin")}, nil)
		if sus.Status != 404 {
			t.Errorf("suspending another tenant: %d %s", sus.Status, sus.Body)
		}
		mk := api.Do(t, "POST", "/v1/tenants/"+b.ID+"/service-accounts", plat, map[string]any{"name": "intruder", "roles": []string{"inference"}}, nil)
		if mk.Status != 404 {
			t.Errorf("creating a service account in another tenant: %d %s", mk.Status, mk.Body)
		}
		var n int
		if err := api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.service_account WHERE tenant_id = $1::uuid AND name = 'intruder'`, b.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("a refused write left %d rows (%v)", n, err)
		}
		var state string
		if err := api.Super(t).QueryRow(ctx(t), `SELECT state FROM pandokos.tenant WHERE id = $1::uuid`, b.ID).Scan(&state); err != nil || state != "active" {
			t.Errorf("the other tenant's state is %q (%v)", state, err)
		}
	})

	t.Run("a support action in another tenant", func(t *testing.T) {
		// Opening one is refused; one that was opened before the pin gives nothing.
		if r := api.Do(t, "POST", "/v1/tenant-support/"+b.ID+"/actions", plat, map[string]any{"reason": apitest.Reason("pin"), "permissions": []string{authz.MemberRead}}, nil); r.Status != 404 {
			t.Errorf("opening an action in another tenant: %d %s, want 404", r.Status, r.Body)
		}
		if r := api.Do(t, "GET", "/v1/tenants/"+b.ID+"/members", plat, nil, nil); r.Status != 404 {
			t.Errorf("reading another tenant's members under an action opened before the pin: %d %s, want 404", r.Status, r.Body)
		}
		if r := api.Do(t, "GET", "/v1/tenant-support/"+b.ID+"/actions/"+actionB, plat, nil, nil); r.Status != 404 {
			t.Errorf("reading that action: %d %s, want 404", r.Status, r.Body)
		}
	})

	t.Run("createOrganization is 409 cell_pinned", func(t *testing.T) {
		before := count("create")
		r := api.Do(t, "POST", "/v1/organizations", plat, map[string]any{"name": "a-second-organization", "max_tenants": 1}, nil)
		if r.Status != 409 || r.Problem() != "cell_pinned" {
			t.Fatalf("createOrganization: %d %s, want 409 cell_pinned", r.Status, r.Body)
		}
		if p := problem(t, r); !strings.Contains(p.Detail, "this cell serves one organization only") {
			t.Errorf("detail %q", p.Detail)
		}
		var n int
		if err := api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization WHERE name = 'a-second-organization'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the refused creation left %d rows (%v)", n, err)
		}
		if count("create") != before+1 {
			t.Errorf("guard create counted %d times, want %d", count("create")-before, 1)
		}
		// A body that would be invalid is still the pin's answer: it comes before the validation.
		if r := api.Do(t, "POST", "/v1/organizations", plat, map[string]any{"name": ""}, nil); r.Status != 409 || r.Problem() != "cell_pinned" {
			t.Errorf("createOrganization with a bad body: %d %s", r.Status, r.Body)
		}
	})

	t.Run("the pinned tenant's routes work", func(t *testing.T) {
		for name, key := range map[string]string{"a platform key": plat, "the tenant's administrator": ka} {
			for _, route := range collections {
				path := strings.Replace(route, "%s", a.ID, 1)
				got := api.Do(t, "GET", path, key, nil, nil)
				if got.Status == 404 && got.Problem() == "not_found" && !strings.Contains(path, "/exports") {
					absent := api.Do(t, "GET", strings.Replace(route, "%s", missing, 1), key, nil, nil)
					if got.Status == absent.Status && string(got.Body) == string(absent.Body) {
						t.Errorf("%s: GET %s answers as for a tenant that does not exist", name, path)
					}
				}
			}
		}
		// A platform key holds no tenant permission without a support action (also in a pool cell): the tenant's own
		// administrator creates the service account.
		sa := api.Do(t, "POST", "/v1/tenants/"+a.ID+"/service-accounts", ka, map[string]any{"name": "worker", "roles": []string{"inference"}}, nil)
		if sa.Status != 201 {
			t.Errorf("creating a service account in the pinned tenant: %d %s", sa.Status, sa.Body)
		}
		if got := api.Do(t, "GET", "/v1/tenants/"+a.ID, plat, nil, nil); got.Status != 200 {
			t.Errorf("getTenant for the pinned tenant: %d %s", got.Status, got.Body)
		}
		if r := api.Do(t, "GET", "/v1/tenants", plat, nil, nil); r.Status != 200 {
			t.Errorf("listTenants: %d %s", r.Status, r.Body)
		}
		if r := api.Do(t, "GET", "/v1/me", plat, nil, nil); r.Status != 200 {
			t.Errorf("a platform key on /v1/me: %d", r.Status)
		}
		act := apitest.OpenSupport(t, apiDoer{api, plat}, a.ID, authz.MemberRead)
		if act == "" {
			t.Error("no support action in the pinned tenant")
		}
	})
}

// apiDoer makes the calls of one key through an API.
type apiDoer struct {
	api *apitest.API
	key string
}

func (d apiDoer) Do(tb testing.TB, method, path string, body any, hdr http.Header) *apitest.Response {
	tb.Helper()
	return d.api.Do(tb, method, path, d.key, body, hdr)
}
