package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/adminapi"
	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

type mappingJSON struct {
	ID               string `json:"id"`
	ScopeID          string `json:"scope_id"`
	Identity         string `json:"identity"`
	ServiceAccountID string `json:"service_account_id"`
	Description      string `json:"description"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type mappingList struct {
	Items []mappingJSON `json:"items"`
}

// TestCertificateMappings is T-1327: the four operations of the tenant's mappings: permissions, another
// tenant's scope is 404, an identity outside the scope is 400, the escalation rule of subject mappings,
// audit, and the cross-tenant negatives.
func TestCertificateMappings(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	w := newIW(t)
	scopeA := w.scope(t, w.a.ID, "uri", "spiffe://map.example/a/")
	scopeB := w.scope(t, w.b.ID, "uri", "spiffe://map.example/b/")
	pathA := "/v1/tenants/" + w.a.ID + "/certificate-mappings"
	pathB := "/v1/tenants/" + w.b.ID + "/certificate-mappings"
	create := func(key, path string, body map[string]any) *apitest.Response { return w.do(t, key, "POST", path, body) }

	t.Run("create, get, list, filters, delete", func(t *testing.T) {
		m := decodeInto[mappingJSON](t, create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/batch", "service_account_id": w.saA.ID, "description": "nightly"}), 201)
		if m.ScopeID != scopeA.ID || m.Identity != "spiffe://map.example/a/batch" || m.ServiceAccountID != w.saA.ID || m.Description != "nightly" || len(m.ID) != 36 || m.CreatedAt == "" {
			t.Errorf("created: %+v", m)
		}
		if got := decodeInto[mappingJSON](t, w.do(t, w.ka, "GET", pathA+"/"+m.ID, nil), 200); got != m {
			t.Errorf("get: %+v, created %+v", got, m)
		}
		for _, q := range []string{"?scope=" + scopeA.ID, "?service_account=" + w.saA.ID, "?identity=" + m.Identity} {
			l := decodeInto[mappingList](t, w.do(t, w.ka, "GET", pathA+q, nil), 200)
			if len(l.Items) != 1 || l.Items[0].ID != m.ID {
				t.Errorf("filter %s: %+v", q, l.Items)
			}
		}
		if l := decodeInto[mappingList](t, w.do(t, w.ka, "GET", pathA+"?identity=spiffe://map.example/a/other", nil), 200); len(l.Items) != 0 {
			t.Errorf("a filter that matches nothing: %+v", l.Items)
		}
		// One mapping per (scope, identity).
		expect(t, create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": m.Identity, "service_account_id": w.saA.ID}), 409, adminapi.ProblemCodeConflict)
		if r := w.do(t, w.ka, "DELETE", pathA+"/"+m.ID, nil); r.Status != 204 {
			t.Errorf("delete: %d %s", r.Status, r.Body)
		}
		if r := w.do(t, w.ka, "GET", pathA+"/"+m.ID, nil); r.Status != 404 {
			t.Errorf("get after delete: %d", r.Status)
		}
		// It can be made again (a mapping is deleted and created, never changed).
		if r := create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": m.Identity, "service_account_id": w.saA.ID}); r.Status != 201 {
			t.Errorf("created again: %d %s", r.Status, r.Body)
		}
		if r := w.do(t, w.ka, "PATCH", pathA+"/"+m.ID, map[string]any{"description": "x"}); r.Status != 404 && r.Status != 405 {
			t.Errorf("a mapping is never changed: PATCH %d", r.Status)
		}
	})

	t.Run("an identity outside the scope is 400, a scope of another tenant is 404", func(t *testing.T) {
		for _, id := range []string{"spiffe://map.example/b/batch", "spiffe://map.example/a", "spiffe://other.example/a/x", "dns.example.org", ""} {
			r := create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": id, "service_account_id": w.saA.ID})
			if r.Status != 400 || r.Problem() != "invalid_request" {
				t.Errorf("identity %q: %d %s, want 400 invalid_request", id, r.Status, r.Body)
			} else if !namesMember(problem(t, r), "identity") {
				t.Errorf("identity %q: the problem does not name identity: %s", id, r.Body)
			}
		}
		// A's administrator names B's scope: 404, as for a scope that does not exist.
		other := create(w.ka, pathA, map[string]any{"scope_id": scopeB.ID, "identity": "spiffe://map.example/b/batch", "service_account_id": w.saA.ID})
		missing := create(w.ka, pathA, map[string]any{"scope_id": "0192f0f0-0000-7000-8000-0000000000ff", "identity": "spiffe://map.example/b/batch", "service_account_id": w.saA.ID})
		expect(t, other, 404, adminapi.ProblemCodeNotFound)
		sameProblem(t, "a scope of another tenant", other, missing)
		// A service account of another tenant: the same.
		sa := create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/x", "service_account_id": w.saB.ID})
		expect(t, sa, 404, adminapi.ProblemCodeNotFound)
		// A malformed body.
		for what, body := range map[string]map[string]any{
			"no scope":                        {"identity": "spiffe://map.example/a/x", "service_account_id": w.saA.ID},
			"no account":                      {"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/x"},
			"a description of 201 characters": {"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/x", "service_account_id": w.saA.ID, "description": strings.Repeat("d", 201)},
			"a space in the identity":         {"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/x y", "service_account_id": w.saA.ID},
			"an unknown member":               {"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/x", "service_account_id": w.saA.ID, "kind": "uri"},
		} {
			if r := create(w.ka, pathA, body); r.Status != 400 {
				t.Errorf("%s: %d %s", what, r.Status, r.Body)
			}
		}
	})

	t.Run("a disabled scope still holds mappings, and a tenant can map in its own scope only", func(t *testing.T) {
		w.do(t, w.plat, "PATCH", "/v1/certificate-scopes/"+scopeB.ID, map[string]any{"enabled": false})
		if r := create(w.kb, pathB, map[string]any{"scope_id": scopeB.ID, "identity": "spiffe://map.example/b/late", "service_account_id": w.saB.ID}); r.Status != 201 {
			t.Errorf("mapping in a disabled scope: %d %s", r.Status, r.Body)
		}
		w.do(t, w.plat, "PATCH", "/v1/certificate-scopes/"+scopeB.ID, map[string]any{"enabled": true})
	})

	t.Run("permissions", func(t *testing.T) {
		m := decodeInto[mappingJSON](t, create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/perm", "service_account_id": w.saA.ID}), 201)
		// The platform key holds the tenant's permissions only under a support action.
		if r := w.do(t, w.plat, "GET", pathA, nil); r.Status != 403 {
			t.Errorf("a platform key without an action: %d", r.Status)
		}
		for _, role := range []string{authz.RoleReadOnly, authz.RoleAuditor, authz.RoleUsageViewer, authz.RoleDeveloper, authz.RoleTenantAdmin, authz.RoleOwner, authz.RoleInference} {
			c := w.api.AsRole(t, w.a.ID, role)
			for what, op := range map[string]struct {
				method, path string
				body         any
				perm         string
			}{
				"list":   {"GET", pathA, nil, "certificate_mapping:read"},
				"get":    {"GET", pathA + "/" + m.ID, nil, "certificate_mapping:read"},
				"create": {"POST", pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/" + role, "service_account_id": w.saA.ID}, "certificate_mapping:write"},
				"delete": {"DELETE", pathA + "/0192f0f0-0000-7000-8000-0000000000ff", nil, "certificate_mapping:delete"},
			} {
				got := c.Do(t, op.method, op.path, op.body, nil)
				holds := false
				for _, r := range rolesHolding(op.perm, authz.ScopeTenant) {
					holds = holds || r == role
				}
				switch {
				case !holds && got.Status != 403:
					t.Errorf("role %s, %s without %s: %d %s", role, what, op.perm, got.Status, got.Body)
				case holds && (got.Status == 403 || got.Status == 401):
					t.Errorf("role %s, %s with %s: refused %d %s", role, what, op.perm, got.Status, got.Body)
				}
			}
		}
	})

	t.Run("the escalation rule of subject mappings applies", func(t *testing.T) {
		rwld := newRW(t)
		rwld.role(t, "cert-manager", "certificate_mapping:read", "certificate_mapping:write", "certificate_mapping:delete", authz.RoleRead)
		rwld.role(t, "strong", authz.RoleRead, authz.UsageRead)
		weakSA, _ := rwld.sa(t, "cert-manager")
		strongSA, _ := rwld.sa(t, "strong")
		_, key := rwld.sa(t, "cert-manager")
		k := &apitest.Caller{API: rwld.api, Key: key, Name: "cert-manager"}
		scope := rwld.api.PlatformCaller()
		made := decodeInto[scopeJSON](t, scope.Do(t, "POST", "/v1/certificate-scopes", map[string]any{"tenant_id": rwld.tenant.ID, "kind": "uri", "pattern": "spiffe://esc.example/"}, nil), 201)
		body := func(sa, id string) map[string]any {
			return map[string]any{"scope_id": made.ID, "identity": "spiffe://esc.example/" + id, "service_account_id": sa}
		}
		escalation(t, "a certificate mapped to a stronger account", k.Do(t, "POST", rwld.tp("/certificate-mappings"), body(strongSA, "strong"), nil))
		if r := k.Do(t, "POST", rwld.tp("/certificate-mappings"), body(weakSA, "weak"), nil); r.Status != 201 {
			t.Errorf("a certificate mapped to an account the caller may equal: %d %s", r.Status, r.Body)
		}
	})

	t.Run("audit: one row each, in the tenant's log", func(t *testing.T) {
		seen := seenIDs(t, w.api)
		m := decodeInto[mappingJSON](t, create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/a/audited", "service_account_id": w.saA.ID}), 201)
		rows := newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Log != "tenant" || rows[0].TenantID != w.a.ID || rows[0].Action != "certificate_mapping.create" || rows[0].ResourceType != "certificate_mapping" ||
			rows[0].ResourceID != m.ID || rows[0].Outcome != "success" {
			t.Fatalf("create: %+v", rows)
		}
		if !containsValue(rows[0].Detail, "spiffe://map.example/a/audited") {
			t.Errorf("the detail does not name the identity: %v", rows[0].Detail)
		}
		w.do(t, w.ka, "DELETE", pathA+"/"+m.ID, nil)
		rows = newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Log != "tenant" || rows[0].Action != "certificate_mapping.delete" || rows[0].ResourceID != m.ID {
			t.Fatalf("delete: %+v", rows)
		}
		// Refused: nothing is written.
		create(w.ka, pathA, map[string]any{"scope_id": scopeB.ID, "identity": "spiffe://map.example/b/x", "service_account_id": w.saA.ID})
		create(w.ka, pathA, map[string]any{"scope_id": scopeA.ID, "identity": "spiffe://map.example/b/x", "service_account_id": w.saA.ID})
		for _, r := range newRows(t, w.api, seen) {
			if strings.HasPrefix(r.Action, "certificate_mapping.") && r.Outcome == "success" {
				t.Errorf("a refused change wrote %+v", r)
			}
		}
	})

	t.Run("cross-tenant negatives: A names B's mapping and its tenant", func(t *testing.T) {
		mb := decodeInto[mappingJSON](t, create(w.kb, pathB, map[string]any{"scope_id": scopeB.ID, "identity": "spiffe://map.example/b/own", "service_account_id": w.saB.ID}), 201)
		for what, r := range map[string]*apitest.Response{
			"list B's mappings with A's key":    w.do(t, w.ka, "GET", pathB, nil),
			"get B's mapping with A's key":      w.do(t, w.ka, "GET", pathB+"/"+mb.ID, nil),
			"delete B's mapping with A's key":   w.do(t, w.ka, "DELETE", pathB+"/"+mb.ID, nil),
			"B's mapping under A's path":        w.do(t, w.ka, "GET", pathA+"/"+mb.ID, nil),
			"delete B's mapping under A's path": w.do(t, w.ka, "DELETE", pathA+"/"+mb.ID, nil),
			"create in B with A's key":          create(w.ka, pathB, map[string]any{"scope_id": scopeB.ID, "identity": "spiffe://map.example/b/x2", "service_account_id": w.saB.ID}),
		} {
			if r.Status != 404 {
				t.Errorf("%s: %d %s, want 404", what, r.Status, r.Body)
			}
		}
		if got := decodeInto[mappingJSON](t, w.do(t, w.kb, "GET", pathB+"/"+mb.ID, nil), 200); got.ID != mb.ID {
			t.Error("B's own mapping was lost")
		}
		// A's list never holds B's mappings.
		for _, it := range decodeInto[mappingList](t, w.do(t, w.ka, "GET", pathA, nil), 200).Items {
			if it.ID == mb.ID || it.ScopeID == scopeB.ID {
				t.Error("A's list holds B's mapping")
			}
		}
		_ = http.StatusOK
	})
}
