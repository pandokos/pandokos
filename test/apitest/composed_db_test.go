//go:build contract

package apitest_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestComposedHandler is T-1388: the handler built as cmd/pandokos builds it (apitest.New composes the
// kernel's routes and the gateway's part) matches a route for every operation of the document; admin.New
// with the gateway's part missing fails with an error that names the first operation without a route.
//
// A request without a credential is answered 401 by a matched operation, whatever its resources, and 404
// by a path that no operation matches: the test tells the two apart by that, and by nothing else.
func TestComposedHandler(t *testing.T) {
	t.Parallel()
	var built admin.Options
	a := apitest.New(t, func(o *admin.Options) { built = *o })

	t.Run("every operation has a route", func(t *testing.T) {
		tn, _ := a.Tenant(t, "composed")
		for _, op := range adminapi.Operations {
			if op.Public {
				continue
			}
			call := apitest.CallFor(t, op, apitest.Params{Tenant: tn.ID})
			r := a.Do(t, call.Method, call.Path, "", nil, nil)
			if r.Status != http.StatusUnauthorized {
				t.Errorf("%s %s (%s, owner %s): status %d, want 401 from a matched operation", call.Method, call.Path, op.ID, op.Owner, r.Status)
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
