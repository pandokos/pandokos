package cbadmin_test

// The client-credentials connection over the administration API (sprint 15.3): T-1768, T-1769, T-1770, T-1773 and
// T-1774.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const tokenAddress = "https://auth.example.test/oauth/token"

type schemeJSON struct {
	Type       string   `json:"type"`
	HeaderName *string  `json:"header_name"`
	Username   *string  `json:"username"`
	TokenURL   string   `json:"token_url"`
	ClientID   string   `json:"client_id"`
	ClientAuth string   `json:"client_auth"`
	Scopes     []string `json:"scopes"`
}

type grantJSON struct {
	Scopes               []string   `json:"scopes"`
	Renewable            *bool      `json:"renewable"`
	RenewedAt            *time.Time `json:"renewed_at"`
	AccessTokenExpiresAt *time.Time `json:"access_token_expires_at"`
	ConsentedAt          *time.Time `json:"consented_at"`
	Failure              *struct {
		Class   string     `json:"class"`
		At      time.Time  `json:"at"`
		RetryAt *time.Time `json:"retry_at"`
	} `json:"failure"`
}

type oauthJSON struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"`
	Scheme     schemeJSON `json:"scheme"`
	Credential *struct{}  `json:"credential"`
	Grant      *grantJSON `json:"grant"`
}

// ccScheme is a client-credentials scheme that is accepted, with the members of extra over it; a nil member is
// left out.
func ccScheme(extra ...obj) obj {
	s := obj{"type": "oauth2_client_credentials", "token_url": tokenAddress, "client_id": "client-1", "scopes": []string{"read", "write"}}
	for _, e := range extra {
		for k, v := range e {
			if v == nil {
				delete(s, k)
			} else {
				s[k] = v
			}
		}
	}
	return s
}

func (w *world) oauth(t testing.TB, method, path string, b any, status int) oauthJSON {
	t.Helper()
	r := w.do(t, method, path, b)
	if r.Status != status {
		t.Fatalf("%s %s: %d, want %d\n%s", method, path, r.Status, status, r.Body)
	}
	var c oauthJSON
	r.JSON(t, &c)
	return c
}

// obtained writes the row the gateway keeps after a token request, as of the connection's current settings.
func (w *world) obtained(t *testing.T, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := w.api.Super(t).Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id,
		access_sealed, access_obtained_at, access_expires_at)
		SELECT tenant_id, id, settings_version, 1, pandokos.uuid_v7(), '\x00'::bytea, now(), now() + interval '1 hour'
		FROM pandokos.connection WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
}

func (w *world) set(t *testing.T, sql, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := w.api.Super(t).Exec(ctx, `UPDATE pandokos.connection_grant SET `+sql+` WHERE connection_id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
}

func (w *world) grantRows(t *testing.T, id string) int {
	t.Helper()
	return w.count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, id)
}

// T-1768: create, get and update of a client-credentials connection: canonical members, the default of
// client_auth and the status; each refusal is 400 with its field and writes nothing.
func TestClientCredentialsConnection(t *testing.T) {
	t.Parallel()
	w := newWorld(t, privateNetworks(t, "10.0.0.0/8"))
	got := w.oauth(t, "POST", w.path(), body("crm", obj{"scheme": ccScheme(obj{"token_url": "HTTPS://Auth.Example.TEST/oauth/Token/"})}), 201)
	check := func(what string, c oauthJSON, want schemeJSON, status string) {
		t.Helper()
		s := c.Scheme
		if s.Type != "oauth2_client_credentials" || s.TokenURL != want.TokenURL || s.ClientID != want.ClientID || s.ClientAuth != want.ClientAuth ||
			!slices.Equal(s.Scopes, want.Scopes) || s.HeaderName != nil || s.Username != nil {
			t.Errorf("%s: scheme %+v, want %+v", what, s, want)
		}
		if c.Status != status || c.Grant != nil {
			t.Errorf("%s: status %q, grant %+v; want %q and no grant", what, c.Status, c.Grant, status)
		}
	}
	want := schemeJSON{TokenURL: "https://auth.example.test/oauth/Token/", ClientID: "client-1", ClientAuth: "basic", Scopes: []string{"read", "write"}}
	check("created", got, want, "no_credential")
	check("read", w.oauth(t, "GET", w.path("crm"), nil, 200), want, "no_credential")
	check("with its client secret", w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": "client-value-of-the-test"}, 200), want, "ready")
	want = schemeJSON{TokenURL: tokenAddress, ClientID: "client-2", ClientAuth: "post", Scopes: []string{}}
	updated := w.oauth(t, "PATCH", w.path("crm"), obj{"scheme": obj{"type": "oauth2_client_credentials", "token_url": tokenAddress,
		"client_id": "client-2", "client_auth": "post"}}, 200)
	check("updated", updated, want, "no_credential")
	private := w.oauth(t, "POST", w.path(), body("inner", obj{"private": true, "base_url": "http://inner.example.test",
		"scheme": ccScheme(obj{"token_url": "http://auth.inner.example.test/token", "scopes": nil})}), 201)
	if private.Scheme.TokenURL != "http://auth.inner.example.test/token" || len(private.Scheme.Scopes) != 0 {
		t.Errorf("a private connection: %+v", private.Scheme)
	}

	many := make([]string, 65)
	for i := range many {
		many[i] = "s" + strconv.Itoa(i)
	}
	cases := []struct {
		name, field string
		change      obj
	}{
		{"no token address", "token_url", obj{"scheme": ccScheme(obj{"token_url": nil})}},
		{"no client identifier", "client_id", obj{"scheme": ccScheme(obj{"client_id": nil})}},
		{"an empty client identifier", "client_id", obj{"scheme": ccScheme(obj{"client_id": ""})}},
		{"a long client identifier", "client_id", obj{"scheme": ccScheme(obj{"client_id": strings.Repeat("c", 513)})}},
		{"a newline in the client identifier", "client_id", obj{"scheme": ccScheme(obj{"client_id": "a\nb"})}},
		{"an unknown client_auth", "client_auth", obj{"scheme": ccScheme(obj{"client_auth": "none"})}},
		{"http that is not private", "token_url", obj{"scheme": ccScheme(obj{"token_url": "http://auth.example.test/token"})}},
		{"a query", "token_url", obj{"scheme": ccScheme(obj{"token_url": tokenAddress + "?a=1"})}},
		{"user information", "token_url", obj{"scheme": ccScheme(obj{"token_url": "https://user@auth.example.test/token"})}},
		{"a forbidden literal", "token_url", obj{"scheme": ccScheme(obj{"token_url": "https://169.254.169.254/token"})}},
		{"a space in a scope", "scopes", obj{"scheme": ccScheme(obj{"scopes": []string{"a b"}})}},
		{"a repeated scope", "scopes", obj{"scheme": ccScheme(obj{"scopes": []string{"a", "a"}})}},
		{"65 scopes", "scopes", obj{"scheme": ccScheme(obj{"scopes": many})}},
		{"with a header", "header_name", obj{"scheme": ccScheme(obj{"header_name": "x-a"})}},
		{"with a username", "username", obj{"scheme": ccScheme(obj{"username": "alice"})}},
		{"bearer with a token address", "token_url", obj{"scheme": obj{"type": "bearer", "token_url": tokenAddress}}},
		{"bearer with a client identifier", "client_id", obj{"scheme": obj{"type": "bearer", "client_id": "c"}}},
		{"bearer with client_auth", "client_auth", obj{"scheme": obj{"type": "bearer", "client_auth": "basic"}}},
		{"bearer with scopes", "scopes", obj{"scheme": obj{"type": "bearer", "scopes": []string{"a"}}}},
	}
	before := w.api.SnapshotTenant(t, w.tid)
	for _, c := range cases {
		for op, r := range map[string]func() (string, string, any){
			"create": func() (string, string, any) { return "POST", w.path(), body("refused", c.change) },
			"update": func() (string, string, any) { return "PATCH", w.path("crm"), c.change },
		} {
			method, path, b := r()
			answer := w.do(t, method, path, b)
			refused(t, op+", "+c.name, answer, 400, "invalid_request")
			if !strings.Contains(strings.Join(fields(answer), " "), c.field) {
				t.Errorf("%s, %s: the fields are %v, want %s", op, c.name, fields(answer), c.field)
			}
			if strings.Contains(string(answer.Body), "user@") || strings.Contains(string(answer.Body), "169.254") {
				t.Errorf("%s, %s: the answer quotes the address", op, c.name)
			}
		}
	}
	if after := w.api.SnapshotTenant(t, w.tid); after != before {
		t.Error("a refused request wrote something")
	}
}

// T-1769: each member of the destination removes the grant and the client secret, scopes removes the grant only,
// the other members remove nothing; answer and audit say which.
func TestDiscardThroughTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t, privateNetworks(t, "10.0.0.0/8"))
	w.serviceAccount(t, "caller")
	cases := []struct {
		name          string
		change        obj
		secret, grant bool // discarded
	}{
		{"base-url", obj{"base_url": "https://api.example.test/v2"}, true, true},
		{"private", obj{"private": true}, true, true},
		{"token-url", obj{"scheme": ccScheme(obj{"token_url": tokenAddress + "2"})}, true, true},
		{"client-id", obj{"scheme": ccScheme(obj{"client_id": "client-2"})}, true, true},
		{"client-auth", obj{"scheme": ccScheme(obj{"client_auth": "post"})}, true, true},
		{"scheme-type", obj{"scheme": obj{"type": "bearer"}}, true, true},
		{"scopes", obj{"scheme": ccScheme(obj{"scopes": []string{"write"}})}, false, true},
		{"scopes-order", obj{"scheme": ccScheme(obj{"scopes": []string{"write", "read"}})}, false, false},
		{"description", obj{"description": "changed"}, false, false},
		{"enabled", obj{"enabled": false}, false, false},
		{"access", obj{"access": obj{"all": false, "service_accounts": []string{"caller"}}}, false, false},
		{"the-same-scheme", obj{"scheme": ccScheme(obj{"client_auth": "basic"})}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := w.oauth(t, "POST", w.path(), body(c.name, obj{"scheme": ccScheme()}), 201).ID
			w.oauth(t, "PUT", w.path(c.name, "credential"), obj{"secret": "client-value-of-the-test"}, 200)
			w.obtained(t, id)
			n := len(w.audit(t))
			got := w.oauth(t, "PATCH", w.path(c.name), c.change, 200)
			if (got.Credential == nil) != c.secret {
				t.Errorf("the client secret is gone: %v, want %v", got.Credential == nil, c.secret)
			}
			if rows := w.grantRows(t, id); (rows == 0) != c.grant {
				t.Errorf("%d grants, discarded want %v", rows, c.grant)
			}
			if (got.Grant == nil) != c.grant {
				t.Errorf("the view's grant: %+v", got.Grant)
			}
			rows := w.audit(t)[n:]
			if c.name == "the-same-scheme" || c.name == "scopes-order" { // an update that changes nothing writes no audit row
				if len(rows) != 0 {
					t.Errorf("an update that changes nothing wrote %v", actions(rows))
				}
				return
			}
			if len(rows) != 1 || rows[0].Action != "connection.update" {
				t.Fatalf("audit: %v", actions(rows))
			}
			d := rows[0].Detail
			if (d["credential_discarded"] == true) != c.secret || (d["grant_discarded"] == true) != c.grant {
				t.Errorf("audit detail %v; want credential_discarded %v, grant_discarded %v", d, c.secret, c.grant)
			}
		})
	}
	t.Run("nothing obtained", func(t *testing.T) {
		w.oauth(t, "POST", w.path(), body("fresh", obj{"scheme": ccScheme()}), 201)
		n := len(w.audit(t))
		w.oauth(t, "PATCH", w.path("fresh"), obj{"scheme": ccScheme(obj{"client_id": "client-2"})}, 200)
		if rows := w.audit(t)[n:]; len(rows) != 1 || rows[0].Detail["grant_discarded"] == true {
			t.Errorf("there was no grant and the audit says it was discarded: %v", rows)
		}
	})
}

// T-1770: writing the client secret keeps the grant and clears a failure; revoking it removes the grant.
func TestClientSecretAndGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	id := w.oauth(t, "POST", w.path(), body("crm", obj{"scheme": ccScheme()}), 201).ID
	w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": "client-value-of-the-test"}, 200)
	w.obtained(t, id)
	w.set(t, `failure = 'invalid_client', failed_at = now(), failures = 3, retry_at = now() + interval '1 minute'`, id)
	if got := w.oauth(t, "GET", w.path("crm"), nil, 200); got.Status != "renewal_failing" {
		t.Errorf("with a refused client: status %q", got.Status)
	}
	written := w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": "another-value-of-the-test"}, 200)
	if written.Status != "ready" || written.Grant == nil || written.Grant.Failure != nil {
		t.Errorf("after a new secret: status %q, grant %+v", written.Status, written.Grant)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid AND failure = '' AND failed_at IS NULL
		AND failures = 0 AND retry_at IS NULL AND access_id IS NOT NULL`, id); n != 1 {
		t.Error("the grant is not kept with its failure cleared")
	}
	revoked := w.oauth(t, "DELETE", w.path("crm", "credential"), nil, 200)
	if revoked.Status != "no_credential" || revoked.Grant != nil || w.grantRows(t, id) != 0 {
		t.Errorf("after the revocation: status %q, grant %+v, %d rows", revoked.Status, revoked.Grant, w.grantRows(t, id))
	}
}

// T-1773: the grant of the view after a renewal and after each failure class; absent for the static types and
// after a discard; the status filter of the list.
func TestGrantView(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	id := w.oauth(t, "POST", w.path(), body("crm", obj{"scheme": ccScheme()}), 201).ID
	w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": "client-value-of-the-test"}, 200)
	get := func() oauthJSON {
		t.Helper()
		return w.oauth(t, "GET", w.path("crm"), nil, 200)
	}
	if got := get(); got.Grant != nil || got.Status != "ready" {
		t.Errorf("never called: status %q, grant %+v", got.Status, got.Grant)
	}
	w.obtained(t, id)
	g := get().Grant
	if g == nil {
		t.Fatal("no grant after a renewal")
	}
	if g.Renewable == nil || !*g.Renewable || g.RenewedAt == nil || g.AccessTokenExpiresAt == nil || g.Failure != nil || g.ConsentedAt != nil ||
		!slices.Equal(g.Scopes, []string{"read", "write"}) {
		t.Errorf("the provider named no scope: %+v", g)
	}
	w.set(t, `scope = 'read extra'`, id)
	if g := get().Grant; g == nil || !slices.Equal(g.Scopes, []string{"read", "extra"}) {
		t.Errorf("the scopes the provider granted: %+v", g)
	}
	w.set(t, `access_expires_at = NULL`, id)
	if g := get().Grant; g == nil || g.AccessTokenExpiresAt != nil {
		t.Errorf("without a lifetime: %+v", g)
	}
	listed := func(status string) []string {
		t.Helper()
		var page struct {
			Items []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"items"`
		}
		r := w.do(t, "GET", w.path()+"?status="+status, nil)
		if r.Status != 200 {
			t.Fatalf("list with status %s: %d %s", status, r.Status, r.Body)
		}
		r.JSON(t, &page)
		var out []string
		for _, i := range page.Items {
			if i.Status != status {
				t.Errorf("status %s lists %s with %s", status, i.Name, i.Status)
			}
			out = append(out, i.Name)
		}
		return out
	}
	for _, class := range []string{"invalid_client", "refused", "status", "unreachable", "answer", "egress"} {
		w.set(t, `failure = '`+class+`', failed_at = now(), failures = 1, retry_at = now() + interval '5 seconds'`, id)
		got := get()
		if got.Status != "renewal_failing" || got.Grant == nil || got.Grant.Failure == nil {
			t.Errorf("%s: status %q, grant %+v", class, got.Status, got.Grant)
			continue
		}
		if f := got.Grant.Failure; f.Class != class || f.At.IsZero() || f.RetryAt == nil {
			t.Errorf("%s: the failure is %+v", class, f)
		}
		if names := listed("renewal_failing"); !slices.Equal(names, []string{"crm"}) {
			t.Errorf("%s: the filter lists %v", class, names)
		}
		if names := listed("ready"); len(names) != 0 {
			t.Errorf("%s: the filter ready lists %v", class, names)
		}
	}
	if got := w.oauth(t, "PATCH", w.path("crm"), obj{"enabled": false}, 200); got.Status != "disabled" {
		t.Errorf("disabled and failing: %q", got.Status)
	}
	w.oauth(t, "PATCH", w.path("crm"), obj{"enabled": true}, 200)
	if got := w.oauth(t, "PATCH", w.path("crm"), obj{"scheme": ccScheme(obj{"scopes": []string{"read"}})}, 200); got.Grant != nil || got.Status != "ready" {
		t.Errorf("after a discard: status %q, grant %+v", got.Status, got.Grant)
	}
	static := w.oauth(t, "POST", w.path(), body("static"), 201)
	written := w.oauth(t, "PUT", w.path("static", "credential"), obj{"secret": "value-of-a-static-type"}, 200)
	if static.Grant != nil || written.Grant != nil {
		t.Error("a static type has a grant")
	}
}

// T-1774: the audit rows of the changes say grant_discarded when a grant was discarded; reads and refusals write
// none; no row holds the client secret.
func TestGrantAudit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const value = "client-value-of-the-audit-test"
	id := w.oauth(t, "POST", w.path(), body("crm", obj{"scheme": ccScheme()}), 201).ID
	w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": value}, 200)
	w.obtained(t, id)
	step := func(what, action string, discarded bool, run func()) {
		t.Helper()
		n := len(w.audit(t))
		run()
		rows := w.audit(t)[n:]
		if action == "" {
			if len(rows) != 0 {
				t.Errorf("%s wrote %v", what, actions(rows))
			}
			return
		}
		if len(rows) != 1 || rows[0].Action != action || rows[0].ResourceType != "connection" {
			t.Errorf("%s: %v, want one %s of a connection", what, actions(rows), action)
			return
		}
		if (rows[0].Detail["grant_discarded"] == true) != discarded {
			t.Errorf("%s: detail %v, want grant_discarded %v", what, rows[0].Detail, discarded)
		}
	}
	step("a read", "", false, func() { w.oauth(t, "GET", w.path("crm"), nil, 200) })
	step("a refusal", "", false, func() { w.do(t, "PATCH", w.path("crm"), obj{"scheme": ccScheme(obj{"client_auth": "none"})}) })
	step("a write of the secret", "connection_credential.write", false, func() { w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": value}, 200) })
	step("a revocation", "connection_credential.revoke", true, func() { w.oauth(t, "DELETE", w.path("crm", "credential"), nil, 200) })
	w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": value}, 200)
	step("a revocation with nothing obtained", "connection_credential.revoke", false, func() { w.oauth(t, "DELETE", w.path("crm", "credential"), nil, 200) })
	w.oauth(t, "PUT", w.path("crm", "credential"), obj{"secret": value}, 200)
	w.obtained(t, id)
	step("a deletion", "connection.delete", true, func() { w.oauth(t, "DELETE", w.path("crm"), nil, 200) })
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND detail::text LIKE '%' || $2 || '%'`, w.tid, value); n != 0 {
		t.Errorf("%d audit rows hold the client secret", n)
	}
}
