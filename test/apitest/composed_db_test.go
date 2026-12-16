package apitest_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestComposedHandler is T-1388: the handler built as cmd/pandokos builds it (apitest.New composes the
// kernel's routes and the gateway's part) matches a route for every operation of the document; admin.New
// with the gateway's part missing fails with an error that names the first operation without a route.
//
// A request without a credential is answered 401 by a matched operation, whatever its resources, and 404
// by a path that no operation matches: the test tells the two apart by that, and by nothing else. It cannot
// tell which server answers, since the Before hook is the same for all: a second subtest reads, with a
// platform key, every resource-less read of both owners and wants the handler's own 200.
func TestComposedHandler(t *testing.T) {
	t.Parallel()
	var built admin.Options
	a := apitest.New(t, func(o *admin.Options) { built = *o })

	t.Run("every operation has a route", func(t *testing.T) {
		tn, _ := a.Tenant(t, "composed")
		// Every parameter of a path is set to a value of its pattern: a malformed one is the same as an unknown
		// resource (404), whatever the path routes to.
		candidates := []string{"01a26585-fb92-7b66-88b4-da6927b72534", "tabcdefghijklmnop", "pabcdefghijklmnop", "oabcdefghijklmnop", "a-name"}
		for _, op := range adminapi.Operations {
			if op.Public {
				continue
			}
			call := apitest.CallFor(t, op, apitest.Params{Tenant: tn.ID})
			path := op.Path
			for _, pp := range op.PathParams {
				v := ""
				for _, c := range candidates {
					if pp.Pattern.MatchString(c) {
						v = c
						break
					}
				}
				if v == "" {
					t.Fatalf("%s: no candidate value for {%s} (%s)", op.ID, pp.Name, pp.Pattern)
				}
				path = strings.ReplaceAll(path, "{"+pp.Name+"}", v)
			}
			r := a.Do(t, call.Method, path, "", nil, nil)
			if r.Status != http.StatusUnauthorized {
				t.Errorf("%s %s (%s, owner %s): status %d, want 401 from a matched operation", call.Method, path, op.ID, op.Owner, r.Status)
			}
		}
	})
	t.Run("every owner's server answers", func(t *testing.T) {
		// The 401 above comes from the Before hook, which every operation shares. With a platform key the
		// request goes on to the owner's handler: a read of the platform with no resource of its own answers
		// 200, and that answer proves that the route leads to a server that has the handler.
		reached := map[string]int{}
		org := a.Organization(t, apitest.UniqueName("composed"), 1)
		for _, op := range adminapi.Operations {
			// session:self is for the person's own session: a key is refused it.
			if op.Method != http.MethodGet || op.Public || len(op.PathParams) > 0 || op.Permission == "session:self" {
				continue
			}
			key := a.PlatformKey()
			if perm, _ := authz.Lookup(op.Permission); perm.Scope == authz.ScopeOrganization {
				key = org.AdminKey // the reads of an organization's own are made with its administrator's key
			}
			path := op.Path
			if op.ID == "getPlatformUsageReport" || op.ID == "exportPlatformUsage" {
				path += "?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z" // the window is required
			}
			r := a.Do(t, http.MethodGet, path, key, nil, nil)
			if r.Status != http.StatusOK {
				t.Errorf("GET %s (%s, owner %s) with a platform key: status %d, want 200 from its handler: %s", op.Path, op.ID, op.Owner, r.Status, r.Body)
				continue
			}
			reached[op.Owner]++
		}
		for _, owner := range []string{"kernel", "llm-gateway"} {
			if reached[owner] == 0 {
				t.Errorf("no read of owner %s answered 200", owner)
			}
		}
	})
	t.Run("the gateway's part missing", func(t *testing.T) {
		o := built
		var kept []admin.Part
		for _, p := range built.Parts {
			if p.Owner != "llm-gateway" {
				kept = append(kept, p)
			}
		}
		if len(kept) == len(built.Parts) {
			t.Fatalf("the composed options hold no part of llm-gateway: %d parts", len(built.Parts))
		}
		o.Parts = kept
		first := ""
		for _, op := range adminapi.Operations {
			if op.Owner == "llm-gateway" {
				first = op.ID
				break
			}
		}
		_, err := admin.New(o)
		if err == nil || !strings.Contains(err.Error(), first) {
			t.Fatalf("admin.New without the gateway's part gave %v, want an error that names %s", err, first)
		}
	})
}
