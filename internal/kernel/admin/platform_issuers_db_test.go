package admin_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// TestPlatformIssuers is T-589 (the platform-level registrations): the same rules as for a registration of an
// organization, the conflicts and delete with its mappings.
func TestPlatformIssuers(t *testing.T) {
	t.Parallel()
	w := newIW(t)
	const base = "/v1/platform-issuers"
	create := func(extra map[string]any) adminapi.PlatformIssuer {
		t.Helper()
		body := uniqueIssuer(nil)
		for k, v := range extra {
			body[k] = v
		}
		return decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "POST", base, body), 201)
	}

	t.Run("creation with the defaults and with every member", func(t *testing.T) {
		body := uniqueIssuer(nil)
		p := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "POST", base, body), 201)
		if p.Name != body["name"] || p.Issuer != body["issuer"] || p.Audience != body["audience"] || p.Description != "" || p.JwksUri != "" ||
			!reflect.DeepEqual(p.Algorithms, defaultAlgorithms) || p.SubjectClaim != "sub" || p.RequiredClaims == nil || len(p.RequiredClaims) != 0 || !p.Enabled || p.TenantCount != 0 ||
			len(p.ID) != 36 || p.CreatedAt.IsZero() {
			t.Errorf("created: %+v", p)
		}
		if got := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "GET", base+"/"+p.ID, nil), 200); !reflect.DeepEqual(got, p) {
			t.Errorf("get after create:\n%+v\n%+v", got, p)
		}
		full := create(map[string]any{"description": "shared", "jwks_uri": "https://keys.example.test/jwks", "algorithms": []string{"PS256"}, "subject_claim": "azp",
			"required_claims": map[string]string{"tier": "gold"}, "enabled": false})
		if full.Enabled || full.SubjectClaim != "azp" || !reflect.DeepEqual(full.Algorithms, []string{"PS256"}) || full.RequiredClaims["tier"] != "gold" {
			t.Errorf("created: %+v", full)
		}
	})

	t.Run("each rule, with its field", func(t *testing.T) {
		for _, c := range registrationValidation() {
			r := w.do(t, w.plat, "POST", base, uniqueIssuer(map[string]any{c.member: c.value}))
			if r.Status != 400 {
				t.Errorf("%s: status %d, want 400 on %s\n%s", c.what, r.Status, c.member, r.Body)
				continue
			}
			if p := problem(t, r); !namesMember(p, c.field) {
				t.Errorf("%s: %+v does not name %s", c.what, p, c.field)
			}
		}
	})

	t.Run("a name or a pair that is taken is a 409 with the same body, across both kinds", func(t *testing.T) {
		first := create(nil)
		byName := w.do(t, w.plat, "POST", base, uniqueIssuer(map[string]any{"name": first.Name}))
		byPair := w.do(t, w.plat, "POST", base, uniqueIssuer(map[string]any{"issuer": first.Issuer, "audience": first.Audience}))
		expect(t, byName, 409, adminapi.ProblemCodeConflict)
		expect(t, byPair, 409, adminapi.ProblemCodeConflict)
		sameProblem(t, "a taken pair and a taken name", byName, byPair)
		// A tenant-bound registration of v0.4 holds a pair: the platform cannot take it.
		held := w.api.SeedTokenIssuer(t, w.a.ID)
		var heldIssuer, heldAudience string
		if err := w.api.Super(t).QueryRow(t.Context(), `SELECT issuer, audience FROM pandokos.trusted_issuer WHERE id = $1::uuid`, held).Scan(&heldIssuer, &heldAudience); err != nil {
			t.Fatal(err)
		}
		cross := w.do(t, w.plat, "POST", base, uniqueIssuer(map[string]any{"issuer": heldIssuer, "audience": heldAudience}))
		expect(t, cross, 409, adminapi.ProblemCodeConflict)
		sameProblem(t, "a pair held by a tenant", byName, cross)
		if strings.Contains(string(cross.Body), w.a.ID) || strings.Contains(string(cross.Body), held) {
			t.Errorf("the conflict tells which tenant holds the pair: %s", cross.Body)
		}
	})

	t.Run("pagination, sorting and filters", func(t *testing.T) {
		pw := newIW(t)
		for _, n := range []string{"delta", "alpha", "echo", "bravo", "charlie"} {
			decodeInto[adminapi.PlatformIssuer](t, pw.do(t, pw.plat, "POST", base, uniqueIssuer(map[string]any{"name": "pg-" + n + "-" + pw.a.Name, "enabled": n != "echo"})), 201)
		}
		suffix := "-" + pw.a.Name
		list := func(q string) []string {
			var out []string
			cursor := ""
			for pages := 0; pages < 20; pages++ {
				sep := "?"
				if strings.Contains(q, "?") {
					sep = "&"
				}
				l := decodeInto[adminapi.PlatformIssuerList](t, pw.do(t, pw.plat, "GET", base+q+sep+"limit=2"+cursor, nil), 200)
				if len(l.Items) > 2 {
					t.Fatalf("a page of %d items", len(l.Items))
				}
				for _, i := range l.Items {
					if strings.HasSuffix(i.Name, suffix) {
						out = append(out, strings.TrimSuffix(strings.TrimPrefix(i.Name, "pg-"), suffix))
					}
				}
				if l.NextCursor == "" {
					return out
				}
				cursor = "&cursor=" + l.NextCursor
			}
			t.Fatal("too many pages")
			return nil
		}
		join := func(s []string) string { return strings.Join(s, ",") }
		if got := join(list("")); got != "delta,alpha,echo,bravo,charlie" {
			t.Errorf("default: %s", got)
		}
		if got := join(list("?sort=-created_at")); got != "charlie,bravo,echo,alpha,delta" {
			t.Errorf("-created_at: %s", got)
		}
		if got := join(list("?sort=name")); got != "alpha,bravo,charlie,delta,echo" {
			t.Errorf("name: %s", got)
		}
		if got := join(list("?sort=-name")); got != "echo,delta,charlie,bravo,alpha" {
			t.Errorf("-name: %s", got)
		}
		if got := join(list("?name=pg-bravo" + suffix)); got != "bravo" {
			t.Errorf("name filter: %s", got)
		}
		if got := join(list("?enabled=false")); !strings.Contains(got, "echo") || strings.Contains(got, "alpha") {
			t.Errorf("enabled=false: %s", got)
		}
		if got := join(list("?enabled=true&sort=name")); strings.Contains(got, "echo") || !strings.Contains(got, "alpha") {
			t.Errorf("enabled=true: %s", got)
		}
		for _, q := range []string{"?enabled=yes", "?sort=issuer", "?limit=0", "?cursor=garbage"} {
			if r := pw.do(t, pw.plat, "GET", base+q, nil); r.Status != 400 {
				t.Errorf("%s: %d", q, r.Status)
			}
		}
	})

	t.Run("update", func(t *testing.T) {
		p := create(map[string]any{"description": "first", "required_claims": map[string]string{"a": "b"}})
		path := base + "/" + p.ID
		up := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "PATCH", path, map[string]any{"enabled": false, "audience": "changed"}), 200)
		want := p
		want.Enabled, want.Audience, want.UpdatedAt = false, "changed", up.UpdatedAt
		if !reflect.DeepEqual(up, want) {
			t.Errorf("updated:\n%+v\nwant\n%+v", up, want)
		}
		up = decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "PATCH", path, map[string]any{"required_claims": map[string]string{}, "algorithms": []string{"EdDSA"}, "description": "", "enabled": true}), 200)
		if len(up.RequiredClaims) != 0 || !reflect.DeepEqual(up.Algorithms, []string{"EdDSA"}) || up.Description != "" || !up.Enabled {
			t.Errorf("updated: %+v", up)
		}
		for _, c := range registrationValidation() {
			if c.member == "name" && c.value == "" {
				continue
			}
			r := w.do(t, w.plat, "PATCH", path, map[string]any{c.member: c.value})
			if r.Status != 400 {
				t.Errorf("update, %s: status %d\n%s", c.what, r.Status, r.Body)
			}
		}
		other := create(nil)
		expect(t, w.do(t, w.plat, "PATCH", path, map[string]any{"issuer": other.Issuer, "audience": other.Audience}), 409, adminapi.ProblemCodeConflict)
		expect(t, w.do(t, w.plat, "PATCH", path, map[string]any{"name": other.Name}), 409, adminapi.ProblemCodeConflict)
		expect(t, w.do(t, w.plat, "PATCH", base+"/0192f0f0-0000-7000-8000-0000000000ee", map[string]any{"description": "x"}), 404, adminapi.ProblemCodeNotFound)
	})

	t.Run("delete takes the mappings", func(t *testing.T) {
		p := create(nil)
		acct := decodeInto[adminapi.PlatformServiceAccount](t, w.do(t, w.plat, "POST", "/v1/platform-service-accounts",
			map[string]any{"name": "sa-" + w.a.Name, "roles": []string{"platform-auditor"}}), 201)
		m := decodeInto[adminapi.PlatformSubjectMapping](t, w.do(t, w.plat, "POST", "/v1/platform-subject-mappings",
			map[string]any{"issuer": p.ID, "subject": "w", "service_account": acct.ID}), 201)
		gone := decodeInto[adminapi.PlatformIssuer](t, w.do(t, w.plat, "DELETE", base+"/"+p.ID, nil), 200)
		if gone.ID != p.ID || gone.Name != p.Name || gone.Issuer != p.Issuer {
			t.Errorf("delete returned %+v", gone)
		}
		expect(t, w.do(t, w.plat, "GET", base+"/"+p.ID, nil), 404, adminapi.ProblemCodeNotFound)
		expect(t, w.do(t, w.plat, "DELETE", base+"/"+p.ID, nil), 404, adminapi.ProblemCodeNotFound)
		expect(t, w.do(t, w.plat, "GET", "/v1/platform-subject-mappings/"+m.ID, nil), 404, adminapi.ProblemCodeNotFound)
		// The pair is free again.
		if r := w.do(t, w.plat, "POST", base, map[string]any{"name": p.Name, "issuer": p.Issuer, "audience": p.Audience}); r.Status != 201 {
			t.Errorf("the pair of a deleted registration: %d\n%s", r.Status, r.Body)
		}
	})

	t.Run("the permissions", func(t *testing.T) {
		p := create(nil)
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"GET", base, nil}, {"POST", base, uniqueIssuer(nil)}, {"GET", base + "/" + p.ID, nil}, {"PATCH", base + "/" + p.ID, map[string]any{"description": "x"}},
			{"DELETE", base + "/" + p.ID, nil},
		} {
			expect(t, w.do(t, w.ka, c.method, c.path, c.body), 403, adminapi.ProblemCodeForbidden)
			if r := w.do(t, "", c.method, c.path, c.body); r.Status != 401 {
				t.Errorf("%s %s without a credential: %d", c.method, c.path, r.Status)
			}
		}
	})
}
