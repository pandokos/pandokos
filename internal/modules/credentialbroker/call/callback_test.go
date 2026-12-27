package call_test

// The return of a consent (sprint 15.3, section 5.6): T-1793 to T-1795, T-1797 to T-1799. The fake provider plays
// the person's browser; the consent is started by writing its row, as the administration does.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
)

const returnAddress = "https://app.example.test/done?session=abc"

type outcomes struct {
	mu   sync.Mutex
	seen []string
}

func (o *outcomes) Consent(_ context.Context, outcome string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = append(o.seen, outcome)
}

func (o *outcomes) last() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.seen) == 0 {
		return ""
	}
	return o.seen[len(o.seen)-1]
}

func (w *appWorld) callback(t *testing.T, m *outcomes, mutate ...func(*call.CallbackOptions)) http.Handler {
	t.Helper()
	observe := func(context.Context, string, string, int, time.Duration) oauth.Report { return nil }
	o := call.CallbackOptions{DB: w.gw, Unsealer: w.unsealer, Sealer: w.sealer, Applications: organizationSecrets{w.gwKeys},
		OAuth:  oauth.NewClient(w.public.Transport(false), w.public.Within(loopback), 5*time.Second, observe),
		Logger: slog.New(slog.DiscardHandler), Metrics: m, Invalidate: func(tenant.ID) {}}
	for _, f := range mutate {
		f(&o)
	}
	return call.NewCallback(o)
}

type started struct {
	state, verifier string
	query           url.Values // what the provider sent the browser back with
}

// stateOf is a state of the tenant as the administration makes one: the identifier and 32 random bytes.
func stateOf(tid tenant.ID) string {
	b := make([]byte, 48)
	copy(b, tid[:])
	_, _ = rand.Read(b[16:])
	return base64.RawURLEncoding.EncodeToString(b)
}

// start writes a started consent of the connection, valid for the seconds given, and lets the person consent.
func (w *appWorld) start(t *testing.T, tid tenant.ID, conn, returnURL string, seconds int) started {
	t.Helper()
	w.idp.RegisterRedirectURI(appRedirect)
	random := func() string {
		var b [32]byte
		_, _ = rand.Read(b[:])
		return base64.RawURLEncoding.EncodeToString(b[:])
	}
	s := started{state: stateOf(tid), verifier: random()}
	record, sealed := w.seal(t, tid, s.verifier)
	hash := sha256.Sum256([]byte(s.state))
	w.exec(t, `DELETE FROM pandokos.connection_consent WHERE connection_id = $1::uuid`, conn)
	w.exec(t, `INSERT INTO pandokos.connection_consent (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version, verifier_sealed,
		redirect_uri, return_url, expires_at)
		SELECT c.tenant_id, c.id, $3::uuid, c.settings_version, a.version, $4, $5, $6, $7, $8, now() + make_interval(secs => $9)
		FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id WHERE c.id = $2::uuid AND c.tenant_id = $1::uuid`,
		tid.String(), conn, record, hash[:], sealed.KeyVersion, sealed.Secret, appRedirect, returnURL, seconds)
	challenge := sha256.Sum256([]byte(s.verifier))
	s.query, _ = w.idp.Authorize(w.idp.AuthorizeURL() + "?" + url.Values{"response_type": {"code"}, "client_id": {w.idp.ClientID()}, "redirect_uri": {appRedirect},
		"scope": {"read"}, "state": {s.state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}.Encode())
	return s
}

func comeBack(h http.Handler, rawQuery string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/-/oauth/callback?"+rawQuery, nil))
	return rec
}

// returned demands the redirect to the return address with the outcome ("" for connected).
func returned(t *testing.T, what string, rec *httptest.ResponseRecorder, failure string) {
	t.Helper()
	u, err := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusSeeOther || err != nil {
		t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		return
	}
	q := u.Query()
	want := url.Values{"session": {"abc"}, "consent": {"connected"}}
	if failure != "" {
		want.Set("consent", "failed")
		want.Set("error", failure)
	}
	if u.Host != "app.example.test" || u.Path != "/done" || q.Encode() != want.Encode() {
		t.Errorf("%s: redirected with %v, want %v", what, q, want)
	}
}

func hardened(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for name, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'"} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%d answer: %s is %q, want %q", rec.Code, name, got, want)
		}
	}
}

func (w *appWorld) audited(t *testing.T, tid tenant.ID, outcome string) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'connection_consent.complete' AND detail->>'outcome' = $2`, tid.String(), outcome)
}

func (w *appWorld) grants(t *testing.T, conn string) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn)
}

// T-1793: a consent end to end.
func TestConsentReturn(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn := w.consented(t, w.tid, "crm", w.app)
	m := &outcomes{}
	h := w.callback(t, m)
	s := w.start(t, w.tid, conn, returnAddress, 600)
	rec := comeBack(h, s.query.Encode())
	returned(t, "a consent", rec, "")
	hardened(t, rec)
	forms := w.idp.TokenForms()
	if len(forms) != 1 {
		t.Fatalf("%d token requests", len(forms))
	}
	f := forms[0]
	if f.Get("grant_type") != "authorization_code" || f.Get("code") != s.query.Get("code") || f.Get("redirect_uri") != appRedirect ||
		f.Get("code_verifier") != s.verifier || f.Get("Authorization") == "" || f.Has("client_secret") {
		t.Errorf("the exchange has the wrong members: %d", len(f))
	}
	g := w.row(t, conn)
	issued := w.idp.IssuedRefresh()
	if len(issued) != 1 || w.opened(t, w.tid, g.refreshID, g.keyVersion, g.refresh) != issued[0] || g.appVersion != 1 || g.failure != "" {
		t.Errorf("the grant: version %d", g.appVersion)
	}
	access := w.opened(t, w.tid, g.accessID, g.keyVersion, g.access)
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid AND settings_version = 1 AND scope = 'read' AND consented_at IS NOT NULL`, conn); n != 1 {
		t.Error("the grant has not the settings version, the scope and the time of the consent")
	}
	if w.audited(t, w.tid, "connected") != 1 || m.last() != "connected" {
		t.Errorf("the audit row and the count: %q", m.last())
	}
	got := w.token(t, w.resolving(t), "crm")
	if got.Secret.Reveal() != access || got.Base.String() != appBase {
		t.Error("a call does not carry the token to the application's base address")
	}

	s = w.start(t, w.tid, conn, "", 600)
	rec = comeBack(h, s.query.Encode())
	var body map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body) != 1 || body["status"] != "connected" || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("without a return address: %d %s", rec.Code, rec.Body)
	}
	hardened(t, rec)
}

// T-1794: binding.
func TestConsentBinding(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn := w.consented(t, w.tid, "crm", w.app)
	h := w.callback(t, &outcomes{})
	unknown := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != 400 || rec.Header().Get("Location") != "" || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	s := w.start(t, w.tid, conn, returnAddress, 600)
	returned(t, "the first return", comeBack(h, s.query.Encode()), "")
	unknown("the same return again", comeBack(h, s.query.Encode()))

	s = w.start(t, w.tid, conn, returnAddress, 600)
	sent := w.idp.TokenRequests()
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = comeBack(h, s.query.Encode()).Code }()
	}
	wg.Wait()
	if codes[0]+codes[1] != 303+400 {
		t.Errorf("twice at once: %v", codes)
	}
	w.requests(t, "twice at once", sent+1)

	replaced := w.start(t, w.tid, conn, returnAddress, 600)
	w.start(t, w.tid, conn, returnAddress, 600)
	unknown("a replaced start", comeBack(h, replaced.query.Encode()))

	w.exec(t, `DELETE FROM pandokos.connection_grant`)
	sent = w.idp.TokenRequests()
	ends := func(what, outcome string, s started, tid tenant.ID, c string) {
		t.Helper()
		before := w.audited(t, tid, outcome)
		returned(t, what, comeBack(h, s.query.Encode()), outcome)
		if w.grants(t, c) != 0 || w.audited(t, tid, outcome) != before+1 {
			t.Errorf("%s: a grant was stored, or no audit row", what)
		}
	}
	for _, denied := range []bool{false, true} {
		past := w.start(t, w.tid, conn, returnAddress, -1).query
		if denied {
			past.Del("code")
			past.Set("error", "access_denied")
		}
		unknown("a start whose time has passed", comeBack(h, past.Encode()))
	}
	s = w.start(t, w.tid, conn, returnAddress, 600)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET scopes = '{read,write}'`)
	ends("a changed application", "connection_changed", s, w.tid, conn)
	s = w.start(t, w.tid, conn, returnAddress, 600)
	w.exec(t, `UPDATE pandokos.connection_consent SET settings_version = settings_version + 1`)
	ends("changed settings", "connection_changed", s, w.tid, conn)
	s = w.start(t, w.tid, conn, returnAddress, 600)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = false`)
	ends("a disabled application", "connection_changed", s, w.tid, conn)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = true`)
	s = w.start(t, w.tid, conn, returnAddress, 600)
	w.exec(t, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, w.tid.String())
	unknown("a suspended tenant", comeBack(h, s.query.Encode()))
	w.exec(t, `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, w.tid.String())
	w.requests(t, "none of them asked the provider", sent)

	other, _ := w.tenantOfOrganization(t, "second")
	second := w.consented(t, other, "crm", w.app)
	// The state names its tenant: with another tenant's identifier, or one that does not exist, it is unknown, and the
	// consent is still there for the state as it was.
	s = w.start(t, w.tid, conn, returnAddress, 600)
	sent = w.idp.TokenRequests()
	original := s.query.Get("state")
	for what, tid := range map[string]tenant.ID{"another tenant": other, "no tenant": {1, 2, 3}} {
		raw, err := base64.RawURLEncoding.DecodeString(original)
		if err != nil {
			t.Fatal(err)
		}
		copy(raw, tid[:])
		s.query.Set("state", base64.RawURLEncoding.EncodeToString(raw))
		unknown(what, comeBack(h, s.query.Encode()))
	}
	w.requests(t, "a state with another tenant", sent)
	s.query.Set("state", original)
	returned(t, "the state as it was", comeBack(h, s.query.Encode()), "")
	w.exec(t, `DELETE FROM pandokos.connection_grant`)
	s = w.start(t, other, second, returnAddress, 600)
	returned(t, "the other tenant", comeBack(h, s.query.Encode()), "")
	if w.grants(t, second) != 1 || w.grants(t, conn) != 0 {
		t.Error("the two tenants crossed")
	}
	s = w.start(t, w.tid, conn, returnAddress, 600)
	w.exec(t, `DELETE FROM pandokos.connection WHERE id = $1::uuid`, conn)
	unknown("a deleted connection", comeBack(h, s.query.Encode()))
}

// T-1795: the provider's side; an earlier grant is untouched by each failure.
func TestConsentFailures(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	before := w.row(t, conn)
	m := &outcomes{}
	h := w.callback(t, m)
	check := func(what, outcome string, change func(q url.Values), requests int) {
		t.Helper()
		s := w.start(t, w.tid, conn, returnAddress, 600)
		change(s.query)
		sent, rows := w.idp.TokenRequests(), w.audited(t, w.tid, outcome)
		returned(t, what, comeBack(h, s.query.Encode()), outcome)
		w.requests(t, what, sent+requests)
		if after := w.row(t, conn); after.accessID != before.accessID || after.refreshID != before.refreshID || after.failure != "" {
			t.Errorf("%s: the earlier grant changed", what)
		}
		if w.audited(t, w.tid, outcome) != rows+1 || m.last() != outcome {
			t.Errorf("%s: no audit row, or counted as %q", what, m.last())
		}
	}
	refusal := func(e string) func(url.Values) {
		return func(q url.Values) {
			q.Del("code")
			q.Set("error", e)
			q.Set("error_description", "zzmark-description")
		}
	}
	check("denied", "denied", refusal("access_denied"), 0)
	check("another error", "provider_error", refusal("server_error"), 0)
	check("no code", "provider_error", func(q url.Values) { q.Del("code") }, 0)
	check("a wrong code", "exchange_failed", func(q url.Values) { q.Set("code", "wrong") }, 1)
	w.idp.SetTokenError(500, "zzmark")
	check("a failing token address", "exchange_failed", func(url.Values) {}, 1)
	w.idp.SetTokenError(200, "not json")
	check("an unusable answer", "exchange_failed", func(url.Values) {}, 1)
	w.idp.SetTokenError(401, `{"error":"invalid_client"}`)
	check("a refused client", "exchange_failed", func(url.Values) {}, 1)
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_oauth_application WHERE id = $1::uuid AND client_refused_at IS NOT NULL`, w.app); n != 1 {
		t.Error("invalid_client did not mark the application")
	}
}

// T-1797: the exchanges of one organization, through any of its tenants, hold at most its share of the places. One
// more return of it is 503 at once and keeps its state, and a person of another organization completes a consent
// meanwhile.
func TestConsentShare(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	m := &outcomes{}
	h := w.callback(t, m)
	second, _ := w.tenantOfOrganization(t, "second")
	var queries []string
	for i := range 5 {
		tid := w.tid
		if i%2 == 1 {
			tid = second
		}
		name := "crm-" + string(rune('a'+i))
		queries = append(queries, w.start(t, tid, w.consented(t, tid, name, w.app), returnAddress, 600).query.Encode())
	}
	elsewhere := w.d.SeedTenant(t, "elsewhere")
	own := w.org
	w.org = w.d.OrganizationOf(t, elsewhere)
	if w.org == own {
		t.Fatal("the two tenants are of one organization")
	}
	if err := w.adminKeys.EnsureOrganizationKey(dbCtx(t), w.org); err != nil {
		t.Fatal(err)
	}
	app := w.newApplication(t, "elsewhere-app")
	w.org = own
	other := w.consented(t, elsewhere, "crm", app)

	arrived, release := w.idp.HoldTokens()
	reached := func(what string, done <-chan int) {
		t.Helper()
		select {
		case <-arrived:
		case code := <-done:
			t.Fatalf("%s ended with %d", what, code)
		case <-time.After(20 * time.Second):
			t.Fatalf("%s did not reach the provider", what)
		}
	}
	done, met := make(chan int, 4), make(chan int, 1)
	for _, q := range queries[:4] {
		go func() { done <- comeBack(h, q).Code }()
	}
	for range 4 {
		reached("a held return", done)
	}
	start := time.Now()
	rec := comeBack(h, queries[4])
	if rec.Code != 503 || rec.Header().Get("Retry-After") != "1" || rec.Header().Get("Location") != "" ||
		!strings.Contains(rec.Body.String(), `"unavailable"`) || m.last() != "unavailable" || time.Since(start) > time.Second {
		t.Errorf("one more of the organization: %d %s", rec.Code, rec.Body)
	}
	q := w.start(t, elsewhere, other, returnAddress, 600).query.Encode()
	go func() { met <- comeBack(h, q).Code }()
	reached("the return of another organization", met)
	release()
	for range 4 {
		if code := <-done; code != 303 {
			t.Errorf("a held return: %d", code)
		}
	}
	if code := <-met; code != 303 || w.grants(t, other) != 1 {
		t.Errorf("the return of another organization: %d", code)
	}
	returned(t, "the refused return, sent again", comeBack(h, queries[4]), "")
}

// The returns that are read at once are bounded in the process: while the database keeps sixteen waiting, one more is
// 503 at once.
func TestConsentsReadAtOnce(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	h := w.callback(t, &outcomes{})
	tx, err := w.d.Super(t).Begin(dbCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(dbCtx(t), `LOCK TABLE pandokos.connection_consent IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 17)
	for range 17 {
		go func() { done <- comeBack(h, "state="+stateOf(w.tid)+"&code=c").Code }()
	}
	if code := <-done; code != 503 {
		t.Errorf("one more than sixteen: %d", code)
	}
	if err := tx.Rollback(dbCtx(t)); err != nil {
		t.Fatal(err)
	}
	for range 16 {
		if code := <-done; code != 400 {
			t.Errorf("an unknown state: %d", code)
		}
	}
}

// T-1798: an exchange without a refresh token is connected, not renewable, and needs a consent once the access
// token expired; a second such consent replaces the first.
func TestConsentWithoutRefresh(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.idp.SetNoRefresh(true)
	conn := w.consented(t, w.tid, "crm", w.app)
	h := w.callback(t, &outcomes{})
	returned(t, "the first", comeBack(h, w.start(t, w.tid, conn, returnAddress, 600).query.Encode()), "")
	first := w.row(t, conn)
	if first.refreshID != "" || first.refresh != nil || first.accessID == "" {
		t.Error("a refresh token was stored")
	}
	if got := w.token(t, w.resolving(t), "crm"); got.Renewable {
		t.Error("renewable without a refresh token")
	}
	returned(t, "the second", comeBack(h, w.start(t, w.tid, conn, returnAddress, 600).query.Encode()), "")
	if w.row(t, conn).accessID == first.accessID {
		t.Error("the second consent did not replace the first")
	}
	w.expire(t, conn)
	refusedWith(t, w.resolving(t), principalOf(w.tid, w.caller), "crm", call.ErrConsentRequired)
}

// T-1799: a new consent replaces a working grant and revokes nothing; it deletes the tenant's queued revocations
// for the application and no other; a renewal in flight discards its result. (The start's deletion is the
// administration's: T-1771.)
func TestConsentReplaces(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	other, _ := w.tenantOfOrganization(t, "second")
	conn, _ := w.connected(t, "crm")
	mail := w.newApplication(t, "mail-app")
	queue := func(tid tenant.ID, app string) {
		w.exec(t, `INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version, key_version,
			token_id, token_sealed, refresh) VALUES ($1::uuid, pandokos.uuid_v7(), pandokos.uuid_v7(), 'gone', $2::uuid, 1, 1, pandokos.uuid_v7(), '\x01', true)`, tid.String(), app)
	}
	queue(w.tid, w.app)
	queue(w.tid, mail)
	queue(other, w.app)
	h := w.callback(t, &outcomes{})
	s := w.start(t, w.tid, conn, returnAddress, 600)
	w.expire(t, conn)
	arrived, release := w.idp.HoldTokens()
	renewal := w.async(dbCtx(t), w.resolving(t), "crm")
	select {
	case <-arrived:
	case got := <-renewal:
		t.Fatalf("no refresh was sent: %v", got.err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- comeBack(h, s.query.Encode()) }()
	select {
	case <-arrived:
	case rec := <-done:
		t.Fatalf("the return ended without an exchange: %d", rec.Code)
	}
	release()
	returned(t, "the new consent", <-done, "")
	<-renewal
	g := w.row(t, conn)
	issued := w.idp.IssuedRefresh()
	stored := w.opened(t, w.tid, g.refreshID, g.keyVersion, g.refresh)
	if len(issued) == 0 || stored != issued[len(issued)-1] && stored == issued[0] {
		t.Error("the grant is not the new consent's")
	}
	if n := len(w.idp.RevokeRequests()); n != 0 {
		t.Errorf("%d revocation requests", n)
	}
	left := func(tid tenant.ID, app string) int {
		return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_revocation WHERE tenant_id = $1::uuid AND application_id = $2::uuid`, tid.String(), app)
	}
	if left(w.tid, w.app) != 0 || left(w.tid, mail) != 1 || left(other, w.app) != 1 {
		t.Errorf("queued: %d, %d, %d; want 0, 1, 1", left(w.tid, w.app), left(w.tid, mail), left(other, w.app))
	}
}

// A revocation, or another consent, that completes while the provider is waited for is not undone by the older
// exchange: it stores nothing.
func TestConsentOvertaken(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	m := &outcomes{}
	h := w.callback(t, m)
	for name, meanwhile := range map[string]func(conn string){
		"revoked": func(conn string) { w.revoke(t, w.tid, conn, "queued") },
		"reconsent": func(conn string) {
			returned(t, "the newer consent", comeBack(h, w.start(t, w.tid, conn, returnAddress, 600).query.Encode()), "")
		},
	} {
		conn, _ := w.connected(t, name)
		older := w.start(t, w.tid, conn, returnAddress, 600)
		arrived, release := w.idp.HoldNextAnswer()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- comeBack(h, older.query.Encode()) }()
		select {
		case <-arrived:
		case rec := <-done:
			t.Fatalf("%s: the return ended without an exchange: %d", name, rec.Code)
		}
		meanwhile(conn)
		var kept string
		if w.grants(t, conn) == 1 {
			kept = w.row(t, conn).accessID
		}
		release()
		returned(t, name, <-done, "connection_changed")
		if kept == "" && w.grants(t, conn) != 0 || kept != "" && w.row(t, conn).accessID != kept {
			t.Errorf("%s: the older exchange wrote the grant", name)
		}
	}
	if w.audited(t, w.tid, "connection_changed") != 2 {
		t.Errorf("%d audit rows", w.audited(t, w.tid, "connection_changed"))
	}
}

// T-1845, the return in flight under the oversight (sprint 15.4, section 5.5): a stop and a revocation from outside
// that commit while the provider is waited for leave the connection without a grant, with an earlier grant and at
// the first consent. The statements are those the oversight runs.
func TestConsentOvertakenByOversight(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	h := w.callback(t, &outcomes{})
	const stop = `UPDATE pandokos.connection SET enabled = false, stopped_by = 'platform', stopped_reason = 'test', stopped_at = now() WHERE id = $1::uuid`
	for name, earlier := range map[string]bool{"first": false, "again": true} {
		var conn string
		if earlier {
			conn, _ = w.connected(t, name)
		} else {
			conn = w.consented(t, w.tid, name, w.app)
		}
		older := w.start(t, w.tid, conn, returnAddress, 600)
		arrived, release := w.idp.HoldNextAnswer()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- comeBack(h, older.query.Encode()) }()
		select {
		case <-arrived:
		case rec := <-done:
			t.Fatalf("%s: the return ended without an exchange: %d", name, rec.Code)
		}
		w.exec(t, stop, conn)
		if earlier {
			w.revoke(t, w.tid, conn, "queued")
		}
		release()
		returned(t, name, <-done, "connection_changed")
		if w.grants(t, conn) != 0 {
			t.Errorf("%s: the connection has a grant after the oversight", name)
		}
	}
}

// A stop that holds the connection's row while the return inserts the first grant: the statement that stores it read
// the row before the stop committed, so the return reads it again and stores nothing.
func TestConsentOvertakenWhileStoring(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	h := w.callback(t, &outcomes{})
	conn := w.consented(t, w.tid, "held", w.app)
	started := w.start(t, w.tid, conn, returnAddress, 600)
	arrived, release := w.idp.HoldNextAnswer()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- comeBack(h, started.query.Encode()) }()
	select {
	case <-arrived:
	case rec := <-done:
		t.Fatalf("the return ended without an exchange: %d", rec.Code)
	}
	ctx := dbCtx(t)
	tx, err := w.d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	for _, q := range []string{
		`SELECT 1 FROM pandokos.connection WHERE id = $1::uuid FOR UPDATE`,
		`UPDATE pandokos.connection SET enabled = false, stopped_by = 'platform', stopped_reason = 'test', stopped_at = now() WHERE id = $1::uuid`,
	} {
		if _, err := tx.Exec(ctx, q, conn); err != nil {
			t.Fatal(err)
		}
	}
	release()
	// Until the return waits for the row: the insert checks its reference to the connection.
	watch := w.d.Super(t)
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := watch.QueryRow(ctx, `SELECT count(*)::int FROM pg_catalog.pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatalf("the return never waited: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	returned(t, "held", <-done, "connection_changed")
	if w.grants(t, conn) != 0 {
		t.Error("the stopped connection has a grant")
	}
}
