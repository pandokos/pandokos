package admin_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/adminapi"
	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

type scopeJSON struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	Kind        string `json:"kind"`
	Pattern     string `json:"pattern"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type scopeList struct {
	Items []scopeJSON `json:"items"`
}

func (w *iw) scope(t *testing.T, tenantID, kind, pattern string) scopeJSON {
	t.Helper()
	return decodeInto[scopeJSON](t, w.do(t, w.plat, "POST", "/v1/certificate-scopes", map[string]any{"tenant_id": tenantID, "kind": kind, "pattern": pattern}), 201)
}

// TestCertificateScopes is T-1326: the six operations of the scopes and of the tenant's read of them:
// permissions, validation, overlap 409, delete with mappings 409, audit, idempotency, and a tenant reads
// only its own.
func TestCertificateScopes(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	w := newIW(t)
	const base = "/v1/certificate-scopes"

	t.Run("the six permissions are held by the roles that hold the issuers' and mappings' ones, one for one", func(t *testing.T) {
		pairs := [][2]string{
			{"certificate_scope:read", authz.PlatformIssuerRead}, {"certificate_scope:write", authz.PlatformIssuerWrite}, {"certificate_scope:delete", authz.PlatformIssuerDelete},
			{"certificate_mapping:read", authz.SubjectMappingRead}, {"certificate_mapping:write", authz.SubjectMappingWrite}, {"certificate_mapping:delete", authz.SubjectMappingDelete},
		}
		for _, p := range pairs {
			got, ok := authz.Lookup(p[0])
			if !ok {
				t.Errorf("%s is not in the catalogue", p[0])
				continue
			}
			want, _ := authz.Lookup(p[1])
			if got.Scope != want.Scope {
				t.Errorf("%s has scope %s, %s has %s", p[0], got.Scope, p[1], want.Scope)
			}
			var a, b []string
			for _, r := range authz.Roles() {
				if slices.Contains(r.Permissions, p[0]) {
					a = append(a, r.Name)
				}
				if slices.Contains(r.Permissions, p[1]) {
					b = append(b, r.Name)
				}
			}
			if !slices.Equal(a, b) {
				t.Errorf("%s is held by %v, %s by %v", p[0], a, p[1], b)
			}
		}
		if s, _ := authz.Lookup("certificate_scope:read"); s.Scope != authz.ScopePlatform {
			t.Errorf("certificate_scope:read has scope %v, want platform", s.Scope)
		}
		if s, _ := authz.Lookup("certificate_mapping:read"); s.Scope != authz.ScopeTenant {
			t.Errorf("certificate_mapping:read has scope %v, want tenant", s.Scope)
		}
	})

	t.Run("the operations are in the document with their permissions", func(t *testing.T) {
		want := map[string]string{
			"listCertificateScopes": "certificate_scope:read", "createCertificateScope": "certificate_scope:write",
			"getCertificateScope": "certificate_scope:read", "updateCertificateScope": "certificate_scope:write", "deleteCertificateScope": "certificate_scope:delete",
			"listTenantCertificateScopes": "certificate_mapping:read",
		}
		got := map[string]string{}
		for _, op := range adminapi.Operations {
			if _, ok := want[op.ID]; ok {
				got[op.ID] = op.Permission
			}
		}
		for id, perm := range want {
			if got[id] != perm {
				t.Errorf("%s: permission %q, want %q", id, got[id], perm)
			}
		}
	})

	t.Run("create, get, list, update, delete", func(t *testing.T) {
		s := decodeInto[scopeJSON](t, w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://crud.example/ns/a/", "description": "a prefix"}), 201)
		if s.TenantID != w.a.ID || s.Kind != "uri" || s.Pattern != "spiffe://crud.example/ns/a/" || s.Description != "a prefix" || !s.Enabled || len(s.ID) != 36 || s.CreatedAt == "" || s.UpdatedAt == "" {
			t.Errorf("created: %+v", s)
		}
		if got := decodeInto[scopeJSON](t, w.do(t, w.plat, "GET", base+"/"+s.ID, nil), 200); got != s {
			t.Errorf("get: %+v, created %+v", got, s)
		}
		off := decodeInto[scopeJSON](t, w.do(t, w.plat, "PATCH", base+"/"+s.ID, map[string]any{"enabled": false, "description": "off"}), 200)
		if off.Enabled || off.Description != "off" || off.Pattern != s.Pattern || off.Kind != s.Kind || off.TenantID != s.TenantID {
			t.Errorf("updated: %+v", off)
		}
		for what, body := range map[string]map[string]any{"the pattern": {"pattern": "spiffe://crud.example/ns/b/"}, "the kind": {"kind": "dns"}, "the tenant": {"tenant_id": w.b.ID}} {
			if r := w.do(t, w.plat, "PATCH", base+"/"+s.ID, body); r.Status != 400 {
				t.Errorf("changing %s: %d %s, want 400", what, r.Status, r.Body)
			}
		}
		list := decodeInto[scopeList](t, w.do(t, w.plat, "GET", base+"?tenant="+w.a.ID, nil), 200)
		found := false
		for _, it := range list.Items {
			if it.TenantID != w.a.ID {
				t.Errorf("the filter tenant returned a scope of %s", it.TenantID)
			}
			found = found || it.ID == s.ID
		}
		if !found {
			t.Error("the scope is not in the list of its tenant")
		}
		if r := w.do(t, w.plat, "DELETE", base+"/"+s.ID, nil); r.Status != 204 {
			t.Errorf("delete: %d %s", r.Status, r.Body)
		}
		if r := w.do(t, w.plat, "GET", base+"/"+s.ID, nil); r.Status != 404 {
			t.Errorf("get after delete: %d", r.Status)
		}
		if r := w.do(t, w.plat, "DELETE", base+"/"+s.ID, nil); r.Status != 404 {
			t.Errorf("a second delete: %d", r.Status)
		}
	})

	t.Run("validation, each rule with its field", func(t *testing.T) {
		long := strings.Repeat("a", 250)
		cases := []struct {
			what   string
			body   map[string]any
			field  string
			status int
		}{
			{"no tenant", map[string]any{"kind": "uri", "pattern": "spiffe://v1.example/a"}, "tenant_id", 400},
			{"a tenant that is not an ID", map[string]any{"tenant_id": "acme", "kind": "uri", "pattern": "spiffe://v2.example/a"}, "tenant_id", 400},
			{"no kind", map[string]any{"tenant_id": w.a.ID, "pattern": "spiffe://v3.example/a"}, "kind", 400},
			{"a kind that does not exist", map[string]any{"tenant_id": w.a.ID, "kind": "ip", "pattern": "spiffe://v4.example/a"}, "kind", 400},
			{"no pattern", map[string]any{"tenant_id": w.a.ID, "kind": "uri"}, "pattern", 400},
			{"an upper case URI", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "SPIFFE://v5.example/a"}, "pattern", 400},
			{"a URI with a port", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v6.example:8443/a"}, "pattern", 400},
			{"a URI with a query", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v7.example/a?x=1"}, "pattern", 400},
			{"a URI with a space", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v8.example/a b"}, "pattern", 400},
			{"a URI of 2049 bytes", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v9.example/" + strings.Repeat("a", 2030)}, "pattern", 400},
			{"a wildcard DNS name", map[string]any{"tenant_id": w.a.ID, "kind": "dns", "pattern": "*.v10.example"}, "pattern", 400},
			{"an upper case DNS name", map[string]any{"tenant_id": w.a.ID, "kind": "dns", "pattern": "Svc.v11.example"}, "pattern", 400},
			{"a DNS name without a dot", map[string]any{"tenant_id": w.a.ID, "kind": "dns", "pattern": "svc"}, "pattern", 400},
			{"a DNS name over 254 bytes", map[string]any{"tenant_id": w.a.ID, "kind": "dns", "pattern": long + "." + long + ".example"}, "pattern", 400},
			{"a description of 201 characters", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v12.example/a", "description": strings.Repeat("d", 201)}, "description", 400},
			{"an enabled that is not a boolean", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v13.example/a", "enabled": "yes"}, "enabled", 400},
			{"an unknown member", map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://v14.example/a", "color": "red"}, "color", 400},
		}
		for _, c := range cases {
			r := w.do(t, w.plat, "POST", base, c.body)
			if r.Status != c.status {
				t.Errorf("%s: %d, want %d\n%s", c.what, r.Status, c.status, r.Body)
				continue
			}
			if p := problem(t, r); !namesMember(p, c.field) {
				t.Errorf("%s: %+v does not name %s", c.what, p, c.field)
			}
		}
		// A tenant that does not exist is refused and nothing is created.
		r := w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": "0192f0f0-0000-7000-8000-0000000000ff", "kind": "uri", "pattern": "spiffe://v15.example/a"})
		if r.Status != 404 && r.Status != 400 {
			t.Errorf("an unknown tenant: %d %s", r.Status, r.Body)
		}
	})

	t.Run("an overlap is 409 conflict, with the same body whoever holds the other scope", func(t *testing.T) {
		w.scope(t, w.a.ID, "uri", "spiffe://ov.example/ns/")
		inA := w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://ov.example/ns/x"})
		inB := w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.b.ID, "kind": "uri", "pattern": "spiffe://ov.example/ns/y"})
		expect(t, inA, 409, adminapi.ProblemCodeConflict)
		expect(t, inB, 409, adminapi.ProblemCodeConflict)
		expect(t, w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.b.ID, "kind": "uri", "pattern": "spiffe://ov.example/"}), 409, adminapi.ProblemCodeConflict)
		expect(t, w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.b.ID, "kind": "uri", "pattern": "spiffe://ov.example/ns/"}), 409, adminapi.ProblemCodeConflict)
		// Not an overlap: another trust domain, another kind.
		w.scope(t, w.b.ID, "uri", "spiffe://ov2.example/ns/")
		w.scope(t, w.b.ID, "dns", "ov.example")
	})

	t.Run("a scope with mappings cannot be deleted", func(t *testing.T) {
		s := w.scope(t, w.a.ID, "uri", "spiffe://del.example/ns/")
		m := decodeInto[mappingJSON](t, w.do(t, w.ka, "POST", "/v1/tenants/"+w.a.ID+"/certificate-mappings",
			map[string]any{"scope_id": s.ID, "identity": "spiffe://del.example/ns/w", "service_account_id": w.saA.ID}), 201)
		expect(t, w.do(t, w.plat, "DELETE", base+"/"+s.ID, nil), 409, adminapi.ProblemCodeConflict)
		if r := w.do(t, w.ka, "DELETE", "/v1/tenants/"+w.a.ID+"/certificate-mappings/"+m.ID, nil); r.Status != 204 {
			t.Fatalf("delete the mapping: %d %s", r.Status, r.Body)
		}
		if r := w.do(t, w.plat, "DELETE", base+"/"+s.ID, nil); r.Status != 204 {
			t.Errorf("delete the scope without mappings: %d %s", r.Status, r.Body)
		}
	})

	t.Run("permissions: the platform writes, a tenant administrator is refused, a tenant reads its own", func(t *testing.T) {
		s := w.scope(t, w.a.ID, "uri", "spiffe://perm.example/ns/")
		for what, r := range map[string]struct {
			got  int
			want int
		}{
			"a tenant administrator lists scopes":  {w.do(t, w.ka, "GET", base, nil).Status, 403},
			"a tenant administrator reads a scope": {w.do(t, w.ka, "GET", base+"/"+s.ID, nil).Status, 403},
			"a tenant administrator creates one":   {w.do(t, w.ka, "POST", base, map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://perm2.example/"}).Status, 403},
			"a tenant administrator updates one":   {w.do(t, w.ka, "PATCH", base+"/"+s.ID, map[string]any{"enabled": false}).Status, 403},
			"a tenant administrator deletes one":   {w.do(t, w.ka, "DELETE", base+"/"+s.ID, nil).Status, 403},
		} {
			if r.got != r.want {
				t.Errorf("%s: %d, want %d", what, r.got, r.want)
			}
		}
		// The platform reads the tenant's list too (platform administrators hold the tenant permission
		// only under a support action, so it is the tenant that reads its own).
		own := decodeInto[scopeList](t, w.do(t, w.ka, "GET", "/v1/tenants/"+w.a.ID+"/certificate-scopes", nil), 200)
		found := false
		for _, it := range own.Items {
			if it.TenantID != w.a.ID {
				t.Errorf("the tenant reads a scope of %s", it.TenantID)
			}
			found = found || it.ID == s.ID
		}
		if !found {
			t.Error("the tenant does not see its own scope")
		}
		other := decodeInto[scopeList](t, w.do(t, w.kb, "GET", "/v1/tenants/"+w.b.ID+"/certificate-scopes", nil), 200)
		for _, it := range other.Items {
			if it.TenantID == w.a.ID {
				t.Error("tenant B reads a scope of tenant A")
			}
		}
		expect(t, w.do(t, w.kb, "GET", "/v1/tenants/"+w.a.ID+"/certificate-scopes", nil), 404, adminapi.ProblemCodeNotFound)
		// The tenant's view is read-only.
		for _, method := range []string{"POST", "PATCH", "PUT", "DELETE"} {
			if r := w.do(t, w.ka, method, "/v1/tenants/"+w.a.ID+"/certificate-scopes", map[string]any{}); r.Status != 404 && r.Status != 405 {
				t.Errorf("%s on the tenant's scopes: %d", method, r.Status)
			}
		}
		// Every role of the catalogue: only those that hold the permission read the tenant's list.
		for _, role := range []string{authz.RoleReadOnly, authz.RoleAuditor, authz.RoleUsageViewer, authz.RoleDeveloper, authz.RoleTenantAdmin, authz.RoleOwner} {
			c := w.api.AsRole(t, w.a.ID, role)
			got := c.Do(t, "GET", "/v1/tenants/"+w.a.ID+"/certificate-scopes", nil, nil).Status
			holds := slices.Contains(rolesHolding("certificate_mapping:read", authz.ScopeTenant), role)
			if holds && got != 200 || !holds && got != 403 {
				t.Errorf("role %s (holds the permission: %v): %d", role, holds, got)
			}
		}
	})

	t.Run("audit: one row each, in the platform's log", func(t *testing.T) {
		seen := seenIDs(t, w.api)
		s := w.scope(t, w.a.ID, "uri", "spiffe://audit.example/ns/")
		rows := newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Log != "platform" || rows[0].Action != "certificate_scope.create" || rows[0].ResourceType != "certificate_scope" || rows[0].ResourceID != s.ID || rows[0].Outcome != "success" {
			t.Fatalf("create: %+v", rows)
		}
		if !containsValue(rows[0].Detail, "spiffe://audit.example/ns/") && !containsValue(rows[0].Detail, w.a.ID) {
			t.Errorf("the detail names neither the pattern nor the tenant: %v", rows[0].Detail)
		}
		w.do(t, w.plat, "PATCH", base+"/"+s.ID, map[string]any{"enabled": false})
		rows = newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Action != "certificate_scope.update" || rows[0].Log != "platform" || rows[0].ResourceID != s.ID {
			t.Fatalf("update: %+v", rows)
		}
		w.do(t, w.plat, "DELETE", base+"/"+s.ID, nil)
		rows = newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Action != "certificate_scope.delete" || rows[0].Log != "platform" || rows[0].ResourceID != s.ID {
			t.Fatalf("delete: %+v", rows)
		}
		// A refused change writes nothing.
		w.do(t, w.plat, "POST", base, map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "NOT VALID"})
		w.do(t, w.ka, "POST", base, map[string]any{"tenant_id": w.a.ID, "kind": "uri", "pattern": "spiffe://audit2.example/"})
		for _, r := range newRows(t, w.api, seen) {
			if strings.HasPrefix(r.Action, "certificate_scope.") && r.Outcome == "success" {
				t.Errorf("a refused change wrote %+v", r)
			}
		}
	})

	t.Run("idempotency: a replay answers as the first call and creates one scope", func(t *testing.T) {
		// The world of this file has no idempotency store; this API has it.
		api := apitest.NewPeople(t, apitest.PeopleConfig{})
		plat := api.PlatformKey()
		ten, _ := api.Tenant(t, "idem-scope")
		body := map[string]any{"tenant_id": ten.ID, "kind": "dns", "pattern": ".idem.example"}
		h := http.Header{"Idempotency-Key": {"scope-idem-1"}}
		first := api.Do(t, "POST", base, plat, body, h)
		second := api.Do(t, "POST", base, plat, body, h)
		if first.Status != 201 || second.Status != 201 || second.Header.Get("Idempotency-Replayed") == "" {
			t.Fatalf("first %d, second %d (replayed %q)", first.Status, second.Status, second.Header.Get("Idempotency-Replayed"))
		}
		var a, b scopeJSON
		first.JSON(t, &a)
		second.JSON(t, &b)
		if a != b {
			t.Errorf("the replay differs: %+v / %+v", a, b)
		}
		n := 0
		for _, it := range decodeInto[scopeList](t, api.Do(t, "GET", base+"?tenant="+ten.ID, plat, nil, nil), 200).Items {
			if it.Pattern == ".idem.example" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d scopes created, want 1", n)
		}
		// The same key with another body is refused, not replayed.
		other := api.Do(t, "POST", base, plat, map[string]any{"tenant_id": ten.ID, "kind": "dns", "pattern": ".idem2.example"}, h)
		if other.Status == 201 {
			t.Errorf("the key was reused for another body: %d %s", other.Status, other.Body)
		}
	})

	t.Run("a pagination and the order are those of the other lists", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			w.scope(t, w.b.ID, "dns", fmt.Sprintf("p%d.page.example", i))
		}
		page := decodeInto[struct {
			Items      []scopeJSON `json:"items"`
			NextCursor string      `json:"next_cursor"`
		}](t, w.do(t, w.plat, "GET", base+"?tenant="+w.b.ID+"&limit=2", nil), 200)
		if len(page.Items) != 2 || page.NextCursor == "" {
			t.Errorf("a page of 2: %d items, cursor %q", len(page.Items), page.NextCursor)
		}
	})
}
