package call_test

// A connection of an organization's application in the resolver (sprint 15.3, sections 5.3, 5.7 and 5.8): T-1779,
// T-1782, T-1783, T-1785 to T-1787, T-1800 and T-1823 to T-1827, the second half. The application's addresses are
// public: they are reached through a CONNECT proxy.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	appBase     = "https://api.example.test/v1"
	appRedirect = "https://broker.example.test/-/oauth/callback"
)

type appWorld struct {
	*renewWorld
	org          organization.ID
	gwKeys       *vault.Keyring
	adminKeys    *vault.Keyring
	app          string
	proxied      func() []*http.Request
	public       *egress.Guard
	unsealer     *vault.Unsealer
	proxyAddress *url.URL
}

// organizationSecrets opens the client secret of an application as the module does.
type organizationSecrets struct{ keys *vault.Keyring }

func (s organizationSecrets) ClientSecret(ctx context.Context, tx store.Tx, id string) (secret.Secret, error) {
	return s.keys.OpenTenantOrganizationSecret(ctx, tx, application.Purpose, id)
}

func newAppWorld(t *testing.T) *appWorld {
	t.Helper()
	w := &appWorld{renewWorld: newRenewWorld(t)}
	w.d.CompleteUpgrade(t)
	w.org = w.d.OrganizationOf(t, w.tid)
	keys := func(db *store.DB) *vault.Keyring {
		k, err := vault.NewKeyring(vault.KeyringOptions{DB: db, Provider: w.prov})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	w.adminKeys, w.gwKeys = keys(w.admin), keys(w.gw)
	if err := w.adminKeys.EnsureOrganizationKey(dbCtx(t), w.org); err != nil {
		t.Fatalf("the organization's key: %v", err)
	}
	var err error
	if w.sealer, err = vault.NewSealer(w.adminKeys, connection.CredentialDomain()); err != nil {
		t.Fatal(err)
	}
	if w.unsealer, err = vault.NewUnsealer(vault.UnsealerOptions{Domain: connection.CredentialDomain(), DB: w.gw, Keyring: w.gwKeys,
		Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	proxy, seen := testutil.ConnectProxy(t)
	ca, err := os.ReadFile(w.idp.CAFile())
	pool := x509.NewCertPool()
	if err != nil || !pool.AppendCertsFromPEM(ca) {
		t.Fatalf("the authority of the provider: %v", err)
	}
	w.proxyAddress, w.proxied = proxy, seen
	w.public = testutil.TestGuard(t, func(e *egress.Options) { e.RootCAs, e.Proxy = pool, proxy })
	w.app = w.newApplication(t, "crm-app")
	return w
}

// newApplication inserts an application of the organization with its sealed secret.
func (w *appWorld) newApplication(t *testing.T, name string) string {
	t.Helper()
	var id string
	w.d.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &id)
	if err := w.admin.WithOrganization(dbCtx(t), w.org, func(ctx context.Context, tx store.Tx) error {
		return w.adminKeys.PutOrganizationSecret(ctx, tx, w.org, application.Purpose, id, secret.New(w.idp.ClientSecret()))
	}); err != nil {
		t.Fatalf("the application's secret: %v", err)
	}
	w.exec(t, `INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, revocation_url, client_id, scopes)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, '{read}')`, w.org.String(), id, name, appBase, w.idp.AuthorizeURL(), w.idp.TokenURL(), w.idp.RevocationURL(), w.idp.ClientID())
	return id
}

// tenantOfOrganization adds a second tenant of the organization with its caller.
func (w *appWorld) tenantOfOrganization(t *testing.T, name string) (tenant.ID, string) {
	t.Helper()
	tid := w.d.SeedOrganizationTenant(t, w.org, name)
	return tid, w.d.SeedServiceAccount(t, tid, "caller")
}

func (w *appWorld) consented(t *testing.T, tid tenant.ID, name, app string) (id string) {
	t.Helper()
	w.d.SuperQueryRow(t, `INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id, use_all)
		VALUES ($1::uuid, $2, 'oauth2_authorization_code', $3::uuid, true) RETURNING id::text`, &id, tid.String(), name, app)
	return id
}

type pair struct{ refresh, access string }

// signIn runs the authorization code flow against the provider without the product: a person who consents.
func (w *appWorld) signIn(t *testing.T) pair {
	t.Helper()
	w.idp.RegisterRedirectURI(appRedirect)
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	query, _ := w.idp.Authorize(w.idp.AuthorizeURL() + "?" + url.Values{"response_type": {"code"}, "client_id": {w.idp.ClientID()}, "redirect_uri": {appRedirect},
		"scope": {"read"}, "state": {"s"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}.Encode())
	form := url.Values{"grant_type": {"authorization_code"}, "code": {query.Get("code")}, "redirect_uri": {appRedirect}, "code_verifier": {verifier}}
	return w.atProvider(t, form)
}

// atProvider posts a token request to the provider with the client's authentication.
func (w *appWorld) atProvider(t *testing.T, form url.Values) pair {
	t.Helper()
	req, err := http.NewRequestWithContext(dbCtx(t), http.MethodPost, w.idp.TokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(w.idp.ClientID()), url.QueryEscape(w.idp.ClientSecret()))
	resp, err := (&http.Client{Transport: w.idp.Transport()}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil || resp.StatusCode != 200 || out.Access == "" {
		t.Fatalf("the provider answered %d: %v", resp.StatusCode, err)
	}
	return pair{out.Refresh, out.Access}
}

func (w *appWorld) seal(t *testing.T, tid tenant.ID, value string) (record string, s vault.Sealed) {
	t.Helper()
	w.d.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &record)
	if err := w.admin.WithTenant(dbCtx(t), tid, func(ctx context.Context, tx store.Tx) (err error) {
		s, err = w.sealer.Seal(ctx, tx, tid, record, secret.New(value))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return record, s
}

// store writes the grant of a completed consent, the access token expiring in the seconds given.
func (w *appWorld) store(t *testing.T, tid tenant.ID, conn string, p pair, expires int) {
	t.Helper()
	var refreshID, accessID any
	var refresh, access []byte
	var version int32
	if p.refresh != "" {
		id, s := w.seal(t, tid, p.refresh)
		refreshID, refresh = id, s.Secret
	}
	id, s := w.seal(t, tid, p.access)
	accessID, access, version = id, s.Secret, s.KeyVersion
	w.exec(t, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version, refresh_id, refresh_sealed,
		access_id, access_sealed, access_obtained_at, access_expires_at, consented_at)
		SELECT c.tenant_id, c.id, c.settings_version, a.version, $3, $4::uuid, $5, $6::uuid, $7, now() - interval '1 hour', now() + make_interval(secs => $8), now()
		FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id WHERE c.id = $2::uuid AND c.tenant_id = $1::uuid`,
		tid.String(), conn, version, refreshID, refresh, accessID, access, expires)
}

// resolving returns a resolver that renews grants of applications.
func (w *appWorld) resolving(t *testing.T, mutate ...func(*call.ResolverOptions)) *call.Resolver {
	t.Helper()
	observe := func(context.Context, string, string, int, time.Duration) oauth.Report { return nil }
	return w.resolver(t, append([]func(*call.ResolverOptions){func(o *call.ResolverOptions) {
		o.OAuth = oauth.NewClient(w.public.Transport(false), w.public.Within(loopback), 5*time.Second, observe)
		o.Keyring, o.Sealer, o.TokenTimeout = w.gwKeys, w.sealer, 5*time.Second
		o.Applications = organizationSecrets{w.gwKeys}
	}}, mutate...)...)
}

type appGrant struct {
	failure                string
	failedAt               string
	refreshID, accessID    string
	refresh, access        []byte
	keyVersion, appVersion int
}

func (w *appWorld) row(t *testing.T, conn string) (g appGrant) {
	t.Helper()
	if err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT failure, COALESCE(failed_at::text, ''), COALESCE(refresh_id::text, ''), COALESCE(access_id::text, ''),
		refresh_sealed, access_sealed, COALESCE(key_version, 0), COALESCE(application_version, 0) FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn).
		Scan(&g.failure, &g.failedAt, &g.refreshID, &g.accessID, &g.refresh, &g.access, &g.keyVersion, &g.appVersion); err != nil {
		t.Fatalf("the grant: %v", err)
	}
	return g
}

func (w *appWorld) opened(t *testing.T, tid tenant.ID, record string, version int, sealed []byte) string {
	t.Helper()
	v, err := w.unsealer.Unseal(dbCtx(t), tid, record, int32(version), sealed)
	if err != nil {
		t.Errorf("the record %s does not open: %v", record, err)
		return ""
	}
	return v.Reveal()
}

// expire ends the access token of the connection.
func (w *appWorld) expire(t *testing.T, conn string) {
	t.Helper()
	w.exec(t, `UPDATE pandokos.connection_grant SET access_expires_at = now() - interval '1 second' WHERE connection_id = $1::uuid`, conn)
}

// ready is a connection of the application with a consent stored.
func (w *appWorld) connected(t *testing.T, name string) (conn string, p pair) {
	t.Helper()
	conn = w.consented(t, w.tid, name, w.app)
	p = w.signIn(t)
	w.store(t, w.tid, conn, p, 3600)
	return conn, p
}

// T-1779: the refresh goes to the application's token address with its client and the stored refresh token; a
// replaced one is stored under a new record with the access token; without one in the answer the stored one stays.
func TestRefresh(t *testing.T) {
	t.Parallel()
	for name, rotate := range map[string]bool{"kept": false, "replaced": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newAppWorld(t)
			conn, p := w.connected(t, "crm")
			r := w.resolving(t)
			got := w.token(t, r, "crm")
			if got.Secret.Reveal() != p.access || got.Base == nil || got.Base.String() != appBase || got.Private || !got.Renewable {
				t.Errorf("the stored token and the application's base address: base %v, renewable %v", got.Base, got.Renewable)
			}
			before, sent := w.row(t, conn), w.idp.TokenRequests()
			w.idp.SetRotateRefresh(rotate)
			w.expire(t, conn)
			next := w.token(t, w.resolving(t), "crm")
			w.requests(t, "one refresh", sent+1)
			forms := w.idp.TokenForms()
			f := forms[len(forms)-1]
			if f.Get("grant_type") != "refresh_token" || f.Get("refresh_token") != p.refresh || f.Has("scope") || f.Get("Authorization") == "" {
				t.Errorf("the request's members are wrong: %d", len(f))
			}
			after := w.row(t, conn)
			if next.Secret.Reveal() == p.access || next.GrantID != after.accessID || w.opened(t, w.tid, after.accessID, after.keyVersion, after.access) != next.Secret.Reveal() {
				t.Error("the new access token is not the stored one")
			}
			stored := w.opened(t, w.tid, after.refreshID, after.keyVersion, after.refresh)
			if rotate {
				issued := w.idp.IssuedRefresh()
				if after.refreshID == before.refreshID || stored != issued[len(issued)-1] || stored == p.refresh {
					t.Error("the replaced refresh token is not stored under a new record")
				}
			} else if stored != p.refresh {
				t.Error("the refresh token did not stay")
			}
		})
	}
}

// T-1782, the fence: a holder back after its lease with a replaced refresh token stores it, and the replica that
// took over and was refused changes nothing.
func TestRefreshLate(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.idp.SetRotateRefresh(true)
	conn, p := w.connected(t, "crm")
	w.expire(t, conn)
	sent := w.idp.TokenRequests()
	arrived, release := w.idp.HoldNextAnswer()
	holder := w.async(dbCtx(t), w.resolving(t), "crm")
	select {
	case <-arrived: // the provider has replaced the refresh token
	case got := <-holder:
		t.Fatalf("no refresh was sent: %v", got.err)
	}
	w.exec(t, `UPDATE pandokos.connection_grant SET lease_until = now() - interval '1 second' WHERE connection_id = $1::uuid`, conn)
	arrived, releaseOther := w.idp.HoldNextAnswer()
	other := w.async(dbCtx(t), w.resolving(t), "crm")
	select {
	case <-arrived: // and refused the replaced one
	case got := <-other:
		t.Fatalf("the second instance sent no refresh: %v", got.err)
	}
	release()
	first := <-holder
	releaseOther()
	second := <-other
	if first.err != nil || second.err != nil {
		t.Fatalf("the holder: %v; the second instance: %v", first.err, second.err)
	}
	w.requests(t, "two instances", sent+2)
	issued := w.idp.IssuedRefresh()
	g := w.row(t, conn)
	stored := w.opened(t, w.tid, g.refreshID, g.keyVersion, g.refresh)
	if len(issued) != 2 || stored != issued[1] || stored == p.refresh || g.failure != "" {
		t.Errorf("the grant does not hold the replaced refresh token: failure %q", g.failure)
	}
	if first.got.GrantID != g.accessID || second.got.GrantID != g.accessID {
		t.Error("the two instances do not serve the stored token")
	}
	if events := w.d.OutboxEvents(t, w.tid); len(events) != 0 {
		t.Errorf("%d events", len(events))
	}
}

// T-1782, the residual: a result that was never stored leaves the old refresh token; without grace at the provider
// the next renewal is invalid_grant and the connection needs a consent.
func TestRefreshLost(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	w.idp.SetRotateRefresh(true)
	conn, p := w.connected(t, "crm")
	w.atProvider(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {p.refresh}}) // rotated at the provider, stored nowhere
	w.expire(t, conn)
	refusedWith(t, w.resolving(t), principalOf(w.tid, w.caller), "crm", call.ErrConsentRequired)
	if g := w.row(t, conn); g.failure != "invalid_grant" || g.refresh != nil || g.access != nil {
		t.Errorf("the grant keeps tokens: failure %q", g.failure)
	}
}

// T-1783 and T-1826's event: invalid_grant on a refresh deletes both tokens, and no request follows.
func TestGrantRevokedAtProvider(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	w.idp.RevokeGrants()
	w.expire(t, conn)
	r := w.resolving(t)
	p := principalOf(w.tid, w.caller)
	refusedWith(t, r, p, "crm", call.ErrConsentRequired)
	sent := w.idp.TokenRequests()
	if g := w.row(t, conn); g.failure != "invalid_grant" || g.failedAt == "" || g.refresh != nil || g.access != nil || g.refreshID != "" {
		t.Errorf("the grant after invalid_grant: failure %q", g.failure)
	}
	refusedWith(t, r, p, "crm", call.ErrConsentRequired)
	refusedWith(t, w.resolving(t), p, "crm", call.ErrConsentRequired)
	w.requests(t, "after the refusal", sent)
}

// T-1785, second half: the mark of a token that cannot be renewed changes nothing stored, and leaves the cache of
// an instance that kept it.
func TestRefusedNotRenewable(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn := w.consented(t, w.tid, "crm", w.app)
	p := w.signIn(t)
	p.refresh = ""
	w.store(t, w.tid, conn, p, 3600)
	r := w.resolving(t)
	kept := w.token(t, r, "crm")
	if kept.Renewable {
		t.Error("a grant without a refresh token is renewable")
	}
	before := w.row(t, conn)
	// Another consent replaced the token; this instance has not heard.
	record, s := w.seal(t, w.tid, "replacement-value")
	w.exec(t, `UPDATE pandokos.connection_grant SET access_id = $2::uuid, access_sealed = $3 WHERE connection_id = $1::uuid`, conn, record, s.Secret)
	if got := w.token(t, r, "crm"); got.GrantID != before.accessID {
		t.Error("the token was not kept: the mark is not what follows")
	}
	r.Refused(dbCtx(t), w.tid, "request-1", kept)
	if got := w.token(t, r, "crm"); got.GrantID != record {
		t.Error("the refused token stayed in the cache")
	}
}

// T-1786, second half: a revoked consent and tokens dropped by invalid_grant reach another instance within two
// seconds.
func TestGrantGoneReachesOthers(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	long := func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute }
	revoked, _ := w.connected(t, "revoked")
	dropped, _ := w.connected(t, "dropped")
	other := w.resolving(t, long)
	w.listen(t, other)
	w.token(t, other, "revoked")
	w.token(t, other, "dropped")
	p := principalOf(w.tid, w.caller)
	gone := func(name string) {
		t.Helper()
		testutil.Eventually(t, 2*time.Second, name+" reaches the other instance", func() bool {
			_, err := other.Resolve(dbCtx(t), p, strings.Repeat("c", 32), name)
			return err != nil
		})
		refusedWith(t, other, p, name, call.ErrConsentRequired)
	}
	if err := w.admin.WithTenant(dbCtx(t), w.tid, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pandokos.connection_grant_revoke($1::uuid)`, revoked)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	gone("revoked")
	w.idp.RevokeGrants()
	w.exec(t, `UPDATE pandokos.connection_grant SET failure = 'invalid_grant', failed_at = now(), access_id = NULL, access_sealed = NULL, access_obtained_at = NULL,
		access_expires_at = NULL, refresh_id = NULL, refresh_sealed = NULL, key_version = NULL WHERE connection_id = $1::uuid`, dropped)
	gone("dropped")
}

// T-1787: without a refresh token an expired access token needs a consent; "expired" is recorded once; nothing is
// asked of the provider. A connection that never consented needs one too.
func TestGrantExpired(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn := w.consented(t, w.tid, "crm", w.app)
	p := w.signIn(t)
	p.refresh = ""
	w.store(t, w.tid, conn, p, -1)
	w.consented(t, w.tid, "never", w.app)
	r := w.resolving(t)
	who, sent := principalOf(w.tid, w.caller), w.idp.TokenRequests()
	refusedWith(t, r, who, "never", call.ErrConsentRequired)
	refusedWith(t, r, who, "crm", call.ErrConsentRequired)
	first := w.row(t, conn)
	if first.failure != "expired" || first.access != nil || first.accessID != "" {
		t.Errorf("after the expiry: failure %q", first.failure)
	}
	refusedWith(t, w.resolving(t), who, "crm", call.ErrConsentRequired)
	if again := w.row(t, conn); again.failedAt != first.failedAt {
		t.Error("the expiry was recorded twice")
	}
	w.requests(t, "an expired grant", sent)
}

// T-1800, second half: the application's token address is dialled by the public transport: through the proxy when
// there is one, and never to loopback without it.
func TestApplicationAddresses(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	w.expire(t, conn)
	sent := w.idp.TokenRequests()
	direct := w.resolving(t, func(o *call.ResolverOptions) {
		o.OAuth = oauth.NewClient(w.guard.Transport(false), w.guard.Within(loopback), time.Second,
			func(context.Context, string, string, int, time.Duration) oauth.Report { return nil })
	})
	_ = w.failed(t, direct, "crm", oauth.ClassEgress)
	w.requests(t, "a public address on loopback", sent)
	w.exec(t, `UPDATE pandokos.connection_grant SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL`)
	before := len(w.proxied())
	w.token(t, w.resolving(t), "crm")
	seen := w.proxied()
	if len(seen) <= before || seen[len(seen)-1].Method != http.MethodConnect || seen[len(seen)-1].Host != w.idp.Host() {
		t.Error("the token request did not go through the proxy")
	}
}

// T-1823: each member of the application's version makes the grants of every tenant read as absent with no row of a
// tenant written; a new secret, the client authentication and the parameters keep them.
func TestApplicationVersion(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	other, account := w.tenantOfOrganization(t, "second")
	conn, _ := w.connected(t, "crm")
	second := w.consented(t, other, "crm", w.app)
	w.store(t, other, second, w.signIn(t), 3600)
	who := []struct {
		conn string
		p    func() (tenant.ID, string)
	}{{conn, func() (tenant.ID, string) { return w.tid, w.caller }}, {second, func() (tenant.ID, string) { return other, account }}}
	written := func() (s string) {
		w.d.SuperQueryRow(t, `SELECT string_agg(g::text, '|' ORDER BY connection_id) FROM pandokos.connection_grant g`, &s)
		return s
	}
	ready := func(what string, want error) {
		t.Helper()
		for _, c := range who {
			tid, acc := c.p()
			_, err := resolve(t, w.resolving(t), principalOf(tid, acc), "crm")
			if (want == nil) != (err == nil) || want != nil && !strings.Contains(err.Error(), want.Error()) {
				t.Errorf("%s: %v, want %v", what, err, want)
			}
		}
	}
	for _, keep := range []string{"client_auth = 'post'", "authorization_params = '{\"prompt\":\"consent\"}'", "description = 'd'"} {
		w.exec(t, `UPDATE pandokos.organization_oauth_application SET `+keep)
		ready(keep, nil)
	}
	before := written()
	for _, set := range []string{"base_url = 'https://other.example.test'", "authorization_url = authorization_url || '2'", "token_url = token_url || '2'",
		"revocation_url = NULL", "client_id = 'client-2'", "scopes = '{read,write}'"} {
		w.exec(t, `UPDATE pandokos.organization_oauth_application SET `+set)
		ready(set, call.ErrConsentRequired)
	}
	if written() != before {
		t.Error("a change of the application wrote a row of a tenant")
	}
}

// T-1823: a renewal in flight while the version grows stores nothing that is read.
func TestApplicationVersionInFlight(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	w.expire(t, conn)
	arrived, release := w.idp.HoldTokens()
	done := w.async(dbCtx(t), w.resolving(t), "crm")
	select {
	case <-arrived:
	case got := <-done:
		t.Fatalf("no refresh was sent: %v", got.err)
	}
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET scopes = '{read,write}'`)
	release()
	if got := <-done; got.err == nil {
		t.Error("a token of the old version was returned")
	}
	if g := w.row(t, conn); g.appVersion != 1 {
		t.Errorf("the row took the version %d", g.appVersion)
	}
}

// T-1824: a disabled application gets no token request and its connections are refused, on a second instance within
// two seconds; enabling restores them with their grants.
func TestApplicationDisabled(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	_, p := w.connected(t, "crm")
	other := w.resolving(t, func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute })
	w.listen(t, other)
	w.token(t, other, "crm")
	who, sent := principalOf(w.tid, w.caller), w.idp.TokenRequests()
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = false`)
	testutil.Eventually(t, 2*time.Second, "the disabling reaches the other instance", func() bool {
		_, err := other.Resolve(dbCtx(t), who, strings.Repeat("c", 32), "crm")
		return err != nil
	})
	refusedWith(t, w.resolving(t), who, "crm", call.ErrNoCredential)
	w.requests(t, "while disabled", sent)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = true`)
	if got := w.token(t, w.resolving(t), "crm"); got.Secret.Reveal() != p.access {
		t.Error("enabling did not restore the grant")
	}
}

// A notification about an organization drops the connections of that organization's applications, and no other: not
// those of another organization, and not the tenant's connections that name no application.
func TestApplicationNotificationIsOfOneOrganization(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	_, p := w.connected(t, "crm")
	plain, value := w.create(t, w.tid, spec{name: "plain", all: true}), random("value")
	w.write(t, w.tid, plain, value)
	another := w.d.OrganizationOf(t, w.d.SeedTenant(t, "another"))
	r := w.resolving(t, func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute })
	who := principalOf(w.tid, w.caller)
	ready(t, r, who, "crm", p.access)
	ready(t, r, who, "plain", value)
	// Changes that send no notification: only a payload can make them seen.
	w.d.SuperExecReplica(t, "disable the application", `UPDATE pandokos.organization_oauth_application SET enabled = false`)
	w.d.SuperExecReplica(t, "disable the connection", `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, plain)
	r.Invalidate("organization:" + another.String())
	ready(t, r, who, "crm", p.access)
	r.Invalidate("organization:" + w.org.String())
	refusedWith(t, r, who, "crm", call.ErrNoCredential)
	ready(t, r, who, "plain", value)
	r.Invalidate("something-else")
	refusedWith(t, r, who, "plain", call.ErrDisabled)
}

// T-1826: invalid_client on a renewal marks the application once, the event has the reason and the application's
// name, the next success clears the mark.
func TestApplicationRefused(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	w.expire(t, conn)
	mark := func() (s string) {
		w.d.SuperQueryRow(t, `SELECT COALESCE(client_refused_at::text, '') FROM pandokos.organization_oauth_application WHERE id = $1::uuid`, &s, w.app)
		return s
	}
	w.idp.SetTokenError(401, `{"error":"invalid_client"}`)
	r := w.resolving(t)
	_ = w.failed(t, r, "crm", oauth.ClassInvalidClient)
	first := mark()
	if first == "" {
		t.Fatal("the application is not marked")
	}
	w.exec(t, `UPDATE pandokos.connection_grant SET retry_at = now()`)
	_ = w.failed(t, w.resolving(t), "crm", oauth.ClassInvalidClient)
	if mark() != first {
		t.Error("the mark was set twice")
	}
	events := w.d.OutboxEvents(t, w.tid)
	if len(events) != 1 || !strings.Contains(string(events[0].Data), `"crm-app"`) || !strings.Contains(string(events[0].Data), `"invalid_client"`) {
		t.Errorf("%d events", len(events))
	}
	w.idp.SetTokenError(0, "")
	w.exec(t, `UPDATE pandokos.connection_grant SET retry_at = now()`)
	w.token(t, w.resolving(t), "crm")
	if mark() != "" {
		t.Error("a success did not clear the mark")
	}
}

// T-1827: two tenants on one application consent with different accounts: each call carries its own token, and
// dropping one changes nothing of the other.
func TestTwoTenantsOneApplication(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	other, account := w.tenantOfOrganization(t, "second")
	conn, p := w.connected(t, "crm")
	second := w.consented(t, other, "crm", w.app)
	q := w.signIn(t)
	w.store(t, other, second, q, 3600)
	r := w.resolving(t)
	mine, theirs := principalOf(w.tid, w.caller), principalOf(other, account)
	ready(t, r, mine, "crm", p.access)
	ready(t, r, theirs, "crm", q.access)
	before := w.row(t, second)
	w.expire(t, conn)
	w.idp.SetTokenError(400, `{"error":"invalid_grant"}`)
	refusedWith(t, w.resolving(t), mine, "crm", call.ErrConsentRequired)
	if after := w.row(t, second); after.accessID != before.accessID || after.refreshID != before.refreshID || after.failure != "" {
		t.Error("the other tenant's grant changed")
	}
	ready(t, w.resolving(t), theirs, "crm", q.access)
}
