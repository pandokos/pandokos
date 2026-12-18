package signin

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestPutSigninProvider is T-1625: what registering a provider needs and refuses, what it answers and writes.
func TestPutSigninProvider(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	base := func(extra map[string]any) map[string]any {
		b := map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "client_secret": idp.ClientSecret()}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}

	t.Run("a new provider needs the secret", func(t *testing.T) {
		b := base(nil)
		delete(b, "client_secret")
		status(t, "no secret", w.Put(t, org, b), 400, "invalid_request")
		status(t, "nothing registered", org.Admin.Do(t, "GET", Path(org), nil, nil), 404)
	})

	var setAt string
	t.Run("create answers the provider without the secret", func(t *testing.T) {
		r := w.Put(t, org, base(map[string]any{"display_name": "Acme sign-on", "group_rules": rules, "auto_provision": true}))
		got := object(t, "create", r, 200)
		if strings.Contains(string(r.Body), idp.ClientSecret()) || got["client_secret"] != nil {
			t.Errorf("the answer holds the secret: %s", r.Body)
		}
		if got["issuer"] != idp.Issuer() || got["client_id"] != idp.ClientID() || got["client_auth"] != "basic" || got["display_name"] != "Acme sign-on" ||
			got["auto_provision"] != true || got["enabled"] != true || got["redirect_uri"] != apitest.PublicOrigin+"/v1/auth/oidc/callback" {
			t.Errorf("provider %v", got)
		}
		if !equal(strs(got["scopes"]), []string{"openid", "profile", "email"}) || !equal(strs(got["algorithms"]), []string{"RS256", "ES256"}) ||
			got["name_claim"] != "name" || got["email_claim"] != "email" || got["groups_claim"] != "groups" || !equal(strs(got["group_rules"]), rules) {
			t.Errorf("defaults or rules: %v", got)
		}
		setAt, _ = got["client_secret_set_at"].(string)
		if setAt == "" || got["created_at"] == nil || got["updated_at"] == nil {
			t.Errorf("times: %v", got)
		}
		read := object(t, "get", org.Admin.Do(t, "GET", Path(org), nil, nil), 200)
		if read["client_secret_set_at"] != setAt || strings.Contains(fmt.Sprint(read), idp.ClientSecret()) {
			t.Errorf("get: %v", read)
		}
	})

	t.Run("replace keeps the secret and replaces the rest", func(t *testing.T) {
		got := object(t, "replace", w.Put(t, org, map[string]any{"issuer": idp.Issuer(), "client_id": "another-client", "client_auth": "post", "scopes": []string{"openid", "email"},
			"algorithms": []string{"ES256"}, "name_claim": "nick", "email_claim": "mail", "groups_claim": "roles", "display_name": "Second", "enabled": false}), 200)
		if got["client_id"] != "another-client" || got["client_auth"] != "post" || got["enabled"] != false || got["display_name"] != "Second" ||
			!equal(strs(got["scopes"]), []string{"openid", "email"}) || !equal(strs(got["algorithms"]), []string{"ES256"}) ||
			got["name_claim"] != "nick" || got["groups_claim"] != "roles" || len(strs(got["group_rules"])) != 0 || got["auto_provision"] != false {
			t.Errorf("replace: %v", got)
		}
		if got["client_secret_set_at"] != setAt {
			t.Errorf("the time of the secret moved to %v from %s although no secret was given", got["client_secret_set_at"], setAt)
		}
		// With a secret, the time of the secret moves.
		again := object(t, "replace with a secret", w.Put(t, org, map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "client_secret": idp.ClientSecret() + "x"}), 200)
		if again["client_secret_set_at"] == setAt {
			t.Error("the time of the secret did not move with a new secret")
		}
		if again["client_auth"] != "basic" || again["enabled"] != true {
			t.Errorf("a replace is complete: absent members take their defaults: %v", again)
		}
	})

	t.Run("a new issuer needs the secret again", func(t *testing.T) {
		// The kept secret would be posted to the token endpoint of the new issuer.
		r := w.Put(t, org, map[string]any{"issuer": "https://other-idp.example.test", "client_id": idp.ClientID()})
		status(t, "issuer changed, no secret", r, 400, "invalid_request")
		if !strings.Contains(string(r.Body), "client_secret") {
			t.Errorf("the detail does not name client_secret: %s", r.Body)
		}
		if got := object(t, "get", org.Admin.Do(t, "GET", Path(org), nil, nil), 200); got["issuer"] != idp.Issuer() {
			t.Errorf("the refused put changed the issuer: %v", got)
		}
		if got := object(t, "issuer changed with a secret", w.Put(t, org, map[string]any{"issuer": "https://other-idp.example.test", "client_id": idp.ClientID(), "client_secret": idp.ClientSecret()}), 200); got["issuer"] != "https://other-idp.example.test" {
			t.Errorf("issuer changed with a secret: %v", got)
		}
		// Back to the issuer of the test with its secret, for the cases that follow.
		object(t, "restore", w.Put(t, org, map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "client_secret": idp.ClientSecret()}), 200)
	})

	t.Run("validation", func(t *testing.T) {
		long := "https://" + strings.Repeat("a", 250) + ".example"
		many := make([]string, 201)
		for i := range many {
			many[i] = fmt.Sprintf("organization:organization-auditor=g%d", i)
		}
		for name, extra := range map[string]map[string]any{
			"an http issuer":            {"issuer": "http://idp.example"},
			"an issuer with a query":    {"issuer": "https://idp.example/?a=b"},
			"an issuer with a fragment": {"issuer": "https://idp.example/#a"},
			"an issuer with a user":     {"issuer": "https://user@idp.example"},
			"an issuer too long":        {"issuer": long},
			"no issuer":                 {"issuer": ""},
			"an empty client":           {"client_id": ""},
			"an unknown client auth":    {"client_auth": "none"},
			"no openid scope":           {"scopes": []string{"profile"}},
			"too many scopes":           {"scopes": append(make([]string, 0, 21), "openid", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t")},
			"a symmetric algorithm":     {"algorithms": []string{"HS256"}},
			"the algorithm none":        {"algorithms": []string{"none"}},
			"no algorithm":              {"algorithms": []string{}},
			"a bad claim name":          {"groups_claim": "has space"},
			"a platform rule":           {"group_rules": []string{"platform:platform-admin=admins"}},
			"a malformed rule":          {"group_rules": []string{"organization:organization-admin"}},
			"an unknown role":           {"group_rules": []string{"organization:no-such-role=admins"}},
			"too many rules":            {"group_rules": many},
			"provisioning without rule": {"auto_provision": true, "group_rules": []string{}},
			"an unknown member":         {"client_secret_file": "/x"},
			"a secret too long":         {"client_secret": strings.Repeat("s", 1025)},
		} {
			status(t, name, w.Put(t, org, base(extra)), 400, "invalid_request")
		}
		// Nothing of the refused bodies is kept: the provider is still the one of the last good put.
		if got := object(t, "get", org.Admin.Do(t, "GET", Path(org), nil, nil), 200); got["client_id"] != idp.ClientID() {
			t.Errorf("a refused put changed the provider: %v", got)
		}
	})

	t.Run("a private address is refused unless the host is listed", func(t *testing.T) {
		const private = "https://10.1.2.3/realm"
		status(t, "private address", w.Put(t, org, base(map[string]any{"issuer": private})), 400, "invalid_request")
		status(t, "link-local address", w.Put(t, org, base(map[string]any{"issuer": "https://169.254.169.254/"})), 400, "invalid_request")

		listed := NewWorld(t, Config{PrivateHosts: []string{"10.1.2.3", "localhost"}}, idp)
		lorg := listed.Organization(t)
		if got := object(t, "listed host", listed.Put(t, lorg, base(map[string]any{"issuer": private})), 200); got["issuer"] != private {
			t.Errorf("listed host: %v", got)
		}
	})

	t.Run("the upgrade must be complete", func(t *testing.T) {
		pending := NewWorld(t, Config{UpgradePending: true}, idp)
		porg := pending.Organization(t)
		status(t, "put", pending.Put(t, porg, base(nil)), 409, "upgrade_pending")
		if n := pending.DB.Count(t, "SELECT count(*) FROM pandokos.organization_signin_provider"); n != 0 {
			t.Errorf("%d providers written before the completion", n)
		}
	})

	t.Run("the installation may disable it", func(t *testing.T) {
		off := NewWorld(t, Config{Disabled: true}, idp)
		oorg := off.Organization(t)
		status(t, "put", off.Put(t, oorg, base(nil)), 409, "conflict")
	})

	t.Run("audit and delete", func(t *testing.T) {
		puts := rowsOf(t, w, org.ID, "organization_signin_provider.put")
		if len(puts) < 3 {
			t.Fatalf("%d put rows, want one for each accepted put", len(puts))
		}
		first := puts[0]
		if first.Outcome != "success" || first.Detail["client_id"] != idp.ClientID() || first.Detail["enabled"] != true {
			t.Errorf("first put row %+v", first)
		}
		// The names of the other members of the detail are the design's words: the host of the issuer, the number of
		// rules, whether the secret changed.
		if h := pick(first.Detail, "host"); h == nil || !strings.Contains(fmt.Sprint(h), "localhost") || strings.Contains(fmt.Sprint(h), "https://") {
			t.Errorf("the detail has no host of the issuer: %v", first.Detail)
		}
		if n := pick(first.Detail, "rule"); n != float64(len(rules)) {
			t.Errorf("rules in the detail: %v, want %d", n, len(rules))
		}
		if pick(first.Detail, "secret") != true || pick(puts[1].Detail, "secret") != false {
			t.Errorf("the secret changed: first %v, second %v", pick(first.Detail, "secret"), pick(puts[1].Detail, "secret"))
		}
		for _, r := range w.DB.OrganizationAuditRows(t, org.ID) {
			if strings.Contains(r.Raw, idp.ClientSecret()) {
				t.Errorf("an audit row holds the secret: %s", r.Action)
			}
		}

		was := object(t, "get before delete", org.Admin.Do(t, "GET", Path(org), nil, nil), 200)
		gone := object(t, "delete", org.Admin.Do(t, http.MethodDelete, Path(org), nil, nil), 200)
		if gone["client_id"] != was["client_id"] || gone["issuer"] != was["issuer"] || gone["client_secret_set_at"] != was["client_secret_set_at"] {
			t.Errorf("delete answered %v, want the provider as it was %v", gone, was)
		}
		status(t, "get after delete", org.Admin.Do(t, "GET", Path(org), nil, nil), 404)
		status(t, "second delete", org.Admin.Do(t, http.MethodDelete, Path(org), nil, nil), 404)
		if rows := rowsOf(t, w, org.ID, "organization_signin_provider.delete"); len(rows) != 1 || rows[0].Outcome != "success" {
			t.Errorf("delete rows %+v", rows)
		}
	})
}

// TestSigninProviderPermissions is T-1626, the half that needs the API: who may read and write, and the isolation
// between organizations. (The golden of the role matrix is the registry's: internal/kernel/authz.)
func TestSigninProviderPermissions(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	a, b := w.Organization(t), w.Organization(t)
	w.Seed(t, a, idp)
	body := map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID()}

	auditor, billing := a.CallerWith(t, "organization-auditor"), a.CallerWith(t, "organization-billing")
	for _, c := range []struct {
		who    *apitest.Caller
		method string
		want   int
	}{
		{a.Admin, "GET", 200}, {a.Admin, "PUT", 200}, {auditor, "GET", 200}, {auditor, "PUT", 403}, {auditor, "DELETE", 403},
		{billing, "GET", 403}, {billing, "PUT", 403}, {billing, "DELETE", 403},
	} {
		var payload any
		if c.method == "PUT" {
			payload = body
		}
		if r := c.who.Do(t, c.method, Path(a), payload, nil); r.Status != c.want {
			t.Errorf("%s %s: %d %s, want %d", c.who.Name, c.method, r.Status, r.Body, c.want)
		}
	}

	t.Run("another organization", func(t *testing.T) {
		for _, m := range []string{"GET", "PUT", "DELETE"} {
			var payload any
			if m == "PUT" {
				payload = body
			}
			status(t, "b's administrator at a's route: "+m, b.Admin.Do(t, m, Path(a), payload, nil), 404)
		}
		// B's own route answers B's provider: none.
		status(t, "b's provider", b.Admin.Do(t, "GET", Path(b), nil, nil), 404)
	})

	t.Run("a platform principal has no route", func(t *testing.T) {
		for _, m := range []string{"GET", "PUT", "DELETE"} {
			var payload any
			if m == "PUT" {
				payload = body
			}
			r := w.API.PlatformCaller().Do(t, m, Path(a), payload, nil)
			if r.Status != 403 && r.Status != 404 {
				t.Errorf("platform %s: %d %s, want a refusal", m, r.Status, r.Body)
			}
		}
	})

	t.Run("a tenant key", func(t *testing.T) {
		_, key := a.Tenant(t, "tenant-of-a")
		if r := w.API.Do(t, "GET", Path(a), key, nil, nil); r.Status != 403 && r.Status != 404 {
			t.Errorf("tenant key: %d %s", r.Status, r.Body)
		}
	})

	// The escalation of a rule that gives a role the caller does not hold (403 escalation_refused) cannot be reached by
	// a caller of this build: the administrator, the only holder of the write permission, holds every permission of the
	// organization roles, and a key of an organization has no scopes. The check is the one of CanGrant, tested in
	// internal/kernel/authz.
}

// TestAuthMethods is T-1628: what an anonymous caller is told about an organization's sign-in.
func TestAuthMethods(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	with, disabled, without := w.Organization(t), w.Organization(t), w.Organization(t)
	w.Seed(t, with, idp, dbtest.WithProviderName("Acme sign-on"))
	w.Seed(t, disabled, idp, dbtest.WithDisabledProvider())
	methods := func(q string) map[string]any {
		return object(t, "methods"+q, w.API.NewBrowser().Do(t, "GET", "/v1/auth/methods"+q, nil, nil), 200)
	}
	oidc := func(m map[string]any) map[string]any { o, _ := m["oidc"].(map[string]any); return o }

	m := methods("?organization=" + with.Name)
	if o := oidc(m); o["enabled"] != true || o["display_name"] != "Acme sign-on" || o["start_path"] != "/v1/auth/oidc/start?organization="+with.Name {
		t.Errorf("with a provider: %v", m)
	}
	if l, _ := m["local"].(map[string]any); l["enabled"] != true {
		t.Errorf("local sign-in is not told: %v", m)
	}
	for name, q := range map[string]string{"disabled": disabled.Name, "none": without.Name, "unknown": "no-such-organization"} {
		if o := oidc(methods("?organization=" + q)); o["enabled"] == true {
			t.Errorf("%s: the provider is announced: %v", name, o)
		}
	}
	// The answers that tell nothing are alike.
	if a, b := fmt.Sprint(methods("?organization="+without.Name)), fmt.Sprint(methods("?organization=no-such-organization")); a != b {
		t.Errorf("an organization without a provider and an unknown one differ: %s / %s", a, b)
	}
	// No organization: the platform's provider, which this installation has none of.
	if o := oidc(methods("")); o["enabled"] == true {
		t.Errorf("without an organization: %v", o)
	}
	// The installation switches it off.
	off := NewWorld(t, Config{Disabled: true}, idp)
	oorg := off.Organization(t)
	off.Seed(t, oorg, idp)
	if o := oidc(object(t, "off", off.API.NewBrowser().Do(t, "GET", "/v1/auth/methods?organization="+oorg.Name, nil, nil), 200)); o["enabled"] == true {
		t.Errorf("organization sign-in is off for the installation: %v", o)
	}
}

// pick returns the member of the detail whose name contains the word.
func pick(detail map[string]any, word string) any {
	for k, v := range detail {
		if strings.Contains(k, word) {
			return v
		}
	}
	return nil
}
