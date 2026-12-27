package cbadmin_test

// Connections of an application, starting and revoking a consent (sprint 15.3, sections 5.4, 5.5 and 5.13):
// T-1768 to T-1775 (second half), T-1771, T-1772 and T-1832.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func authScheme(app string) obj { return obj{"type": "oauth2_authorization_code", "application": app} }

func (w *orgWorld) connect(t *testing.T, name, app string) oauthJSON {
	t.Helper()
	return w.oauth(t, "POST", w.path(), obj{"name": name, "scheme": authScheme(app)}, 201)
}

// consented writes what a completed consent leaves, as of the connection's and the application's versions.
func (w *orgWorld) consented(t *testing.T, id string, refresh bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := w.api.Super(t).Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version,
		refresh_id, refresh_sealed, access_id, access_sealed, access_obtained_at, access_expires_at, consented_at)
		SELECT c.tenant_id, c.id, c.settings_version, a.version, 1, CASE WHEN $2 THEN pandokos.uuid_v7() END, CASE WHEN $2 THEN '\x01'::bytea END,
		pandokos.uuid_v7(), '\x02'::bytea, now(), now() + interval '1 hour', now()
		FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id WHERE c.id = $1::uuid`, id, refresh); err != nil {
		t.Fatal(err)
	}
}

type startJSON struct {
	AuthorizationURL string    `json:"authorization_url"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// T-1768, T-1769, T-1773 and T-1774, second half: a connection of an application, its members, status and view,
// and the discard when it names another one.
func TestAuthorizationCodeConnection(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	w.put(t, "mail-app", appBody())
	got := w.connect(t, "crm", "crm-app")
	if got.Status != "consent_required" || got.Grant != nil || got.Credential != nil {
		t.Errorf("created: %+v", got)
	}
	r := w.do(t, "GET", w.path("crm"), nil)
	if !strings.Contains(string(r.Body), `"base_url":"https://api.example.test/v1"`) || !strings.Contains(string(r.Body), `"application":"crm-app"`) {
		t.Errorf("the view: %s", r.Body)
	}
	refuse := func(what, field string, body obj) {
		t.Helper()
		r := w.do(t, "POST", w.path(), body)
		if r.Status != 400 || !slices.Contains(fields(r), field) {
			t.Errorf("%s: %d %v, want 400 on %s", what, r.Status, fields(r), field)
		}
	}
	refuse("no application", "scheme.application", obj{"name": "x", "scheme": obj{"type": "oauth2_authorization_code"}})
	refuse("an unknown application", "scheme.application", obj{"name": "x", "scheme": authScheme("nothing")})
	refuse("a base address", "base_url", obj{"name": "x", "base_url": "https://api.example.test", "scheme": authScheme("crm-app")})
	refuse("private", "private", obj{"name": "x", "private": true, "scheme": authScheme("crm-app")})
	refuse("a client", "scheme.client_id", obj{"name": "x", "scheme": obj{"type": "oauth2_authorization_code", "application": "crm-app", "client_id": "c"}})
	refused(t, "a credential written", w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": "value"}), 409, "invalid_state")
	refused(t, "a credential revoked", w.do(t, "DELETE", w.path("crm", "credential"), nil), 409, "invalid_state")

	w.consented(t, got.ID, false)
	view := w.oauth(t, "GET", w.path("crm"), nil, 200)
	if view.Status != "ready" || view.Grant == nil || view.Grant.ConsentedAt == nil || view.Grant.Renewable == nil || *view.Grant.Renewable {
		t.Errorf("after a consent without a refresh token: %+v", view)
	}
	w.put(t, "crm-app", appBody(obj{"scopes": []string{"read"}}))
	if view := w.oauth(t, "GET", w.path("crm"), nil, 200); view.Status != "consent_required" || view.Grant != nil {
		t.Errorf("after a change of the application's version: %+v", view)
	}
	w.put(t, "crm-app", appBody(obj{"enabled": false}))
	if view := w.oauth(t, "GET", w.path("crm"), nil, 200); view.Status != "no_credential" {
		t.Errorf("a disabled application: %s", view.Status)
	}
	other := w.oauth(t, "PATCH", w.path("crm"), obj{"scheme": authScheme("mail-app")}, 200)
	if other.Status != "consent_required" || w.grantRows(t, got.ID) != 0 {
		t.Errorf("another application: %+v", other)
	}
	for _, row := range w.api.DB.AuditRows(t, tenantOf(t, w.tid)) {
		if row.Action == "connection.update" && row.Detail["grant_discarded"] == true {
			return
		}
	}
	t.Error("no connection.update says grant_discarded")
}

// T-1771: the start of a consent.
func TestStartConsent(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody(obj{"authorization_params": obj{"prompt": "consent"}}))
	conn := w.connect(t, "crm", "crm-app")
	start := func(body any) (startJSON, url.Values) {
		t.Helper()
		r := w.do(t, "POST", w.path("crm", "consent"), body)
		if r.Status != 200 || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("start: %d %q %s", r.Status, r.Header.Get("Cache-Control"), r.Body)
		}
		var s startJSON
		r.JSON(t, &s)
		u, err := url.Parse(s.AuthorizationURL)
		if err != nil || u.Host != "auth.example.test" || u.Path != "/authorize" {
			t.Fatalf("the address: %v", err)
		}
		return s, u.Query()
	}
	s, q := start(obj{"return_url": "https://app.example.test/done?x=1"})
	for name, want := range map[string]string{"response_type": "code", "client_id": "client-1", "redirect_uri": redirectAddress, "scope": "read write",
		"code_challenge_method": "S256", "prompt": "consent"} {
		if q.Get(name) != want {
			t.Errorf("%s = %q, want %q", name, q.Get(name), want)
		}
	}
	if left := time.Until(s.ExpiresAt); left < 9*time.Minute || left > 10*time.Minute+10*time.Second {
		t.Errorf("expires in %v", left)
	}
	hash := sha256.Sum256([]byte(q.Get("state")))
	const row = `SELECT count(*)::int FROM pandokos.connection_consent WHERE connection_id = $1::uuid AND state_hash = $2 AND settings_version = 1
		AND application_version = 1 AND redirect_uri = $3 AND octet_length(verifier_sealed) > 43`
	if len(q.Get("state")) != 64 || !stateNames(q.Get("state"), tenantOf(t, w.tid)) || len(q.Get("code_challenge")) != 43 || w.count(t, row, conn.ID, hash[:], redirectAddress) != 1 {
		t.Error("the row has not the state's hash, the versions, the redirect address and a sealed verifier")
	}
	_, again := start(nil)
	if again.Get("state") == q.Get("state") || w.count(t, row, conn.ID, hash[:], redirectAddress) != 0 ||
		w.count(t, `SELECT count(*)::int FROM pandokos.connection_consent`) != 1 {
		t.Error("a second start did not void the first")
	}
	var starts int
	for _, row := range w.api.DB.AuditRows(t, tenantOf(t, w.tid)) {
		if row.Action == "connection_consent.start" {
			starts++
			if row.Detail["application"] != "crm-app" || row.Detail["name"] != "crm" || strings.Contains(row.Raw, "/done") || strings.Contains(row.Raw, q.Get("state")) || strings.Contains(row.Raw, again.Get("state")) {
				t.Errorf("the audit row: %s", row.Raw)
			}
		}
	}
	if starts != 2 {
		t.Errorf("%d audit rows of starts, want 2", starts)
	}

	// The state is the tenant followed by 256 random bits: no byte of those is the same from start to start.
	const stateBytes, tenantBytes = 48, 16
	var seen [stateBytes]map[byte]bool
	for range 12 {
		_, q := start(nil)
		raw, err := base64.RawURLEncoding.DecodeString(q.Get("state"))
		if err != nil || len(raw) != stateBytes {
			t.Fatalf("the state: %d bytes, %v", len(raw), err)
		}
		for i, v := range raw {
			if seen[i] == nil {
				seen[i] = map[byte]bool{}
			}
			seen[i][v] = true
		}
	}
	for i := tenantBytes; i < stateBytes; i++ {
		if len(seen[i]) < 2 {
			t.Errorf("byte %d of the state is the same in 12 starts", i)
		}
	}

	w.exec(t, `DELETE FROM pandokos.connection_consent`)
	nothing := func() {
		t.Helper()
		if w.count(t, `SELECT count(*)::int FROM pandokos.connection_consent`) != 0 {
			t.Error("a refused start wrote a row")
		}
	}
	for _, bad := range []string{"http://app.example.test/done", "https://u@app.example.test/done", "https://app.example.test/done#x", "app.example.test",
		"https://app.example.test/" + strings.Repeat("a", 2048)} {
		if r := w.do(t, "POST", w.path("crm", "consent"), obj{"return_url": bad}); r.Status != 400 || !slices.Contains(fields(r), "return_url") {
			t.Errorf("return_url %.40s: %d %s", bad, r.Status, r.Body)
		}
	}
	nothing()
	w.create(t, body("static"))
	refused(t, "a static type", w.do(t, "POST", w.path("static", "consent"), nil), 409, "invalid_state")
	w.put(t, "crm-app", appBody(obj{"enabled": false, "authorization_params": obj{"prompt": "consent"}}))
	refused(t, "a disabled application", w.do(t, "POST", w.path("crm", "consent"), nil), 409, "invalid_state")
	nothing()
}

// stateNames reports whether a state begins with the tenant's identifier.
func stateNames(state string, tid tenant.ID) bool {
	raw, err := base64.RawURLEncoding.DecodeString(state)
	return err == nil && len(raw) == 48 && bytes.Equal(raw[:16], tid[:])
}

// exec runs a statement as the superuser.
func (w *orgWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := w.api.Super(t).Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

// T-1770, second half: revoking a consent.
func TestRevokeConsent(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	conn := w.connect(t, "crm", "crm-app")
	revoke := func(want string) {
		t.Helper()
		r := w.do(t, "DELETE", w.path("crm", "consent"), nil)
		var out map[string]any
		if r.Status != 200 {
			t.Fatalf("revoke: %d %s", r.Status, r.Body)
		}
		r.JSON(t, &out)
		if out["service_revocation"] != want {
			t.Errorf("service_revocation %v, want %s", out["service_revocation"], want)
		}
		if w.grantRows(t, conn.ID) != 0 || w.count(t, `SELECT count(*)::int FROM pandokos.connection_consent`) != 0 {
			t.Error("the grant or the started consent stayed")
		}
	}
	refused(t, "with neither", w.do(t, "DELETE", w.path("crm", "consent"), nil), 409, "invalid_state")
	w.consented(t, conn.ID, true)
	revoke("queued")
	if r := w.do(t, "POST", w.path("crm", "consent"), nil); r.Status != 200 {
		t.Fatalf("start: %d %s", r.Status, r.Body)
	}
	if w.count(t, `SELECT count(*)::int FROM pandokos.connection_revocation`) != 0 {
		t.Error("a start kept the queued revocations of the application")
	}
	revoke("nothing_to_revoke")
	w.put(t, "crm-app", appBody(obj{"revocation_url": nil}))
	w.consented(t, conn.ID, true)
	revoke("not_configured")
	w.create(t, body("static"))
	refused(t, "a static type", w.do(t, "DELETE", w.path("static", "consent"), nil), 409, "invalid_state")
	var said []string
	for _, row := range w.api.DB.AuditRows(t, tenantOf(t, w.tid)) {
		if row.Action == "connection_consent.revoke" {
			s, _ := row.Detail["service_revocation"].(string)
			said = append(said, s)
		}
	}
	if !slices.Equal(said, []string{"queued", "nothing_to_revoke", "not_configured"}) {
		t.Errorf("the audit rows say %v", said)
	}
}

// T-1832: deleting a connection with a consent queues the revocation with its name; one without a grant queues
// nothing.
func TestDeleteWithConsent(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	with := w.connect(t, "crm", "crm-app")
	w.connect(t, "bare", "crm-app")
	w.create(t, body("static"))
	w.consented(t, with.ID, true)
	for _, name := range []string{"crm", "bare", "static"} {
		if r := w.do(t, "DELETE", w.path(name), nil); r.Status != 200 {
			t.Fatalf("delete %s: %d %s", name, r.Status, r.Body)
		}
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.connection_revocation WHERE connection_id = $1::uuid AND connection_name = 'crm'`, with.ID); n != 1 {
		t.Errorf("%d queued revocations of the connection", n)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.connection_revocation`); n != 1 {
		t.Errorf("%d queued revocations, want 1", n)
	}
	for _, row := range w.api.DB.AuditRows(t, tenantOf(t, w.tid)) {
		if row.Action == "connection.delete" && row.ResourceID == with.ID && (row.Detail["service_revocation"] != "queued" || row.Detail["grant_discarded"] != true) {
			t.Errorf("the audit row of the deletion: %v", row.Detail)
		}
	}
}

// T-1772: the consent operations and the tenant's list of applications: roles, another tenant, a suspended one.
func TestConsentAccess(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	w.connect(t, "crm", "crm-app")
	list, consent := "/v1/tenants/"+w.tid+"/oauth-applications", w.path("crm", "consent")
	operations := []struct{ method, path string }{{"GET", list}, {"POST", consent}, {"DELETE", consent}}
	other := w.api.Organization(t, "other-organization", 10)
	_, foreign := other.Tenant(t, "other-tenant")
	for _, op := range operations {
		if status := w.api.Do(t, op.method, op.path, foreign, nil, nil).Status; status != 404 {
			t.Errorf("another tenant: %s %s is %d, want 404", op.method, op.path, status)
		}
		for who, key := range map[string]string{"the organization's key": w.org.AdminKey, "the platform's key": w.api.PlatformKey()} {
			if status := w.api.Do(t, op.method, op.path, key, nil, nil).Status; status != 403 && status != 404 {
				t.Errorf("%s: %s %s is %d", who, op.method, op.path, status)
			}
		}
	}
	for role, want := range map[string][]bool{ // list, start, revoke
		"read-only": {true, false, false}, "developer": {true, false, false}, "auditor": {true, false, false},
		"credential-manager": {true, true, true}, "tenant-admin": {true, true, true}, "connection-user": {false, false, false},
	} {
		var sa struct {
			ID string `json:"id"`
		}
		r := w.do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": "sa-" + role, "roles": []string{role}})
		if r.Status != 201 {
			t.Fatalf("an account with %s: %d %s", role, r.Status, r.Body)
		}
		r.JSON(t, &sa)
		var k struct {
			Secret string `json:"secret"`
		}
		r = w.do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", obj{"service_account_id": sa.ID})
		if r.Status != 201 {
			t.Fatalf("a key: %d %s", r.Status, r.Body)
		}
		r.JSON(t, &k)
		key := k.Secret
		for i, op := range operations {
			status := w.api.Do(t, op.method, op.path, key, nil, nil).Status
			if (status == 403) == want[i] {
				t.Errorf("%s: %s %s is %d", role, op.method, op.path, status)
			}
		}
	}
	if r := w.org.Do(t, "POST", "/tenants/"+w.tid+"/suspend", obj{"reason": "test"}, nil); r.Status >= 300 {
		t.Fatalf("suspend: %d %s", r.Status, r.Body)
	}
	if status := w.do(t, "POST", consent, nil).Status; status != 403 && status != 409 {
		t.Errorf("a suspended tenant starts a consent: %d", status)
	}
}

func tenantOf(t *testing.T, id string) tenant.ID {
	t.Helper()
	tid, err := tenant.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	return tid
}
