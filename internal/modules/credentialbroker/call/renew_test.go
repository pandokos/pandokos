package call_test

// Renewal on demand in the resolver (sprint 15.3, section 5.7): T-1777, T-1778, T-1780, T-1781, T-1783 to T-1786
// and T-1788. The provider is test/fakeidp, reached through a real egress guard.

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

type renewWorld struct {
	*dbWorld
	idp    *fakeidp.Server
	guard  *egress.Guard
	tid    tenant.ID
	caller string
	base   string // the base address of the connections
}

func newRenewWorld(t *testing.T) *renewWorld {
	t.Helper()
	w := &renewWorld{dbWorld: newDBWorld(t), idp: fakeidp.Start(t, fakeidp.Options{}), base: "https://api.example.test/v1"}
	pool := x509.NewCertPool()
	ca, err := os.ReadFile(w.idp.CAFile())
	if err != nil || !pool.AppendCertsFromPEM(ca) {
		t.Fatalf("the authority of the provider: %v", err)
	}
	w.guard = testutil.TestGuard(t, func(e *egress.Options) { e.RootCAs = pool })
	w.tid = w.d.SeedTenant(t, "renew-a")
	w.caller = w.d.SeedServiceAccount(t, w.tid, "caller")
	return w
}

// connection inserts a client-credentials connection of the provider with its client secret. A private one reaches
// the provider on loopback; one that is not private may not.
func (w *renewWorld) connection(t *testing.T, name, tokenURL string, private bool) string {
	t.Helper()
	if tokenURL == "" {
		tokenURL = w.idp.LoopbackTokenURL()
	}
	var id string
	err := w.d.Super(t).QueryRow(dbCtx(t), `INSERT INTO pandokos.connection (tenant_id, name, base_url, private, scheme, token_url, client_id, client_auth, scopes, use_all)
		VALUES ($1::uuid, $2, $6, $3, 'oauth2_client_credentials', $4, $5, 'basic', '{read}', true) RETURNING id::text`,
		w.tid.String(), name, private, tokenURL, w.idp.ClientID(), w.base).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	w.write(t, w.tid, id, w.idp.ClientSecret())
	return id
}

// renewing returns a resolver that makes token requests.
func (w *renewWorld) renewing(t *testing.T, mutate ...func(*call.ResolverOptions)) *call.Resolver {
	t.Helper()
	observe := func(context.Context, string, string, int, time.Duration) oauth.Report { return nil }
	return w.resolver(t, append([]func(*call.ResolverOptions){func(o *call.ResolverOptions) {
		o.OAuth = oauth.NewClient(w.guard.Transport(false), w.guard.Within(loopback), 5*time.Second, observe)
		o.Sealer, o.TokenTimeout = w.sealer, 5*time.Second
	}}, mutate...)...)
}

// token demands a ready bearer connection and returns it.
func (w *renewWorld) token(t *testing.T, r *call.Resolver, name string) call.Resolved {
	t.Helper()
	got, err := resolve(t, r, principalOf(w.tid, w.caller), name)
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	if got.Scheme.Type != connection.SchemeBearer || got.Secret.Reveal() == "" {
		t.Fatalf("%s: scheme %q, token present %v", name, got.Scheme.Type, got.Secret.Reveal() != "")
	}
	return got
}

// failed demands a RenewalError of the class.
func (w *renewWorld) failed(t *testing.T, r *call.Resolver, name, class string) *call.RenewalError {
	t.Helper()
	_, err := resolve(t, r, principalOf(w.tid, w.caller), name)
	var re *call.RenewalError
	if !errors.As(err, &re) || re.Class != class {
		t.Fatalf("resolve %s: %v, want a renewal failed with %s", name, err, class)
	}
	return re
}

type result struct {
	got call.Resolved
	err error
}

// async resolves in a goroutine.
func (w *renewWorld) async(ctx context.Context, r *call.Resolver, name string) <-chan result {
	ch := make(chan result, 1)
	p := principalOf(w.tid, w.caller)
	go func() {
		got, err := r.Resolve(ctx, p, strings.Repeat("b", 32), name)
		ch <- result{got, err}
	}()
	return ch
}

type grantRow struct {
	access              string
	sealed              []byte
	keyVersion          int
	failure             string
	failures            int
	leased, hasExpiry   bool
	backoff             float64 // retry_at - failed_at in seconds, 0 without a failure
	version             int
	obtained, expiresIn float64 // seconds since access_obtained_at and until access_expires_at
}

func (w *renewWorld) grant(t *testing.T, conn string) grantRow {
	t.Helper()
	var g grantRow
	err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT COALESCE(access_id::text, ''), access_sealed, COALESCE(key_version, 0), failure, failures,
		lease_token IS NOT NULL, access_expires_at IS NOT NULL, COALESCE(extract(epoch FROM retry_at - failed_at), 0)::float8, settings_version,
		COALESCE(extract(epoch FROM now() - access_obtained_at), 0)::float8, COALESCE(extract(epoch FROM access_expires_at - now()), 0)::float8
		FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn).Scan(&g.access, &g.sealed, &g.keyVersion, &g.failure, &g.failures,
		&g.leased, &g.hasExpiry, &g.backoff, &g.version, &g.obtained, &g.expiresIn)
	if err != nil {
		t.Fatalf("the grant: %v", err)
	}
	return g
}

// move sets when the token was obtained and when it expires, in seconds from now.
func (w *renewWorld) move(t *testing.T, conn string, obtained, expires int) {
	t.Helper()
	w.exec(t, `UPDATE pandokos.connection_grant SET access_obtained_at = now() + make_interval(secs => $2), access_expires_at = now() + make_interval(secs => $3)
		WHERE connection_id = $1::uuid`, conn, obtained, expires)
}

// requests demands the number of token requests the provider received.
func (w *renewWorld) requests(t *testing.T, what string, want int) {
	t.Helper()
	if got := w.idp.TokenRequests(); got != want {
		t.Errorf("%s: %d token requests, want %d", what, got, want)
	}
}

// T-1777: the first resolve makes one token request, stores the token sealed and returns a bearer connection; the
// second makes none, nor does another resolver on the same database.
func TestClientCredentialsResolve(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	got := w.token(t, r, "crm")
	w.requests(t, "the first call", 1)
	issued := w.idp.Issued()
	if len(issued) != 1 || got.Secret.Reveal() != issued[0] {
		t.Fatalf("the connection does not carry the token issued")
	}
	g := w.grant(t, conn)
	if got.GrantID == "" || got.GrantID != g.access || !got.Renewable || got.ID != conn || !got.Private {
		t.Errorf("resolved: grant %q of record %q, renewable %v", got.GrantID, g.access, got.Renewable)
	}
	if len(g.sealed) == 0 || strings.Contains(string(g.sealed), issued[0]) || g.leased || g.failure != "" || g.expiresIn < 3500 || g.expiresIn > 3600 {
		t.Errorf("the row: %+v", g)
	}
	if f := w.idp.TokenForms()[0]; f.Get("grant_type") != "client_credentials" || f.Get("scope") != "read" || f.Get("Authorization") == "" || f.Get("client_secret") != "" {
		t.Errorf("the request's members: %d", len(f))
	}
	if again := w.token(t, r, "crm"); again.Secret.Reveal() != issued[0] {
		t.Error("the second call got another token")
	}
	if other := w.token(t, w.renewing(t), "crm"); other.Secret.Reveal() != issued[0] || other.GrantID != g.access {
		t.Error("another resolver got another token")
	}
	w.requests(t, "after three calls", 1)
}

// T-1778: no renewal before the margin, one inside it; half the lifetime for a short token; none by time without a
// lifetime; a lifetime given as a string, and none.
func TestWhenRenewed(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	w.token(t, r, "crm")
	want := 1
	for _, c := range []struct {
		what              string
		obtained, expires int
		renews            bool
	}{
		{"ninety seconds left", -3600, 90, false},
		{"thirty seconds left", -3600, 30, true},
		{"a short token before half its life", -10, 30, false},
		{"a short token after half its life", -30, 10, true},
		{"expired", -3600, -1, true},
	} {
		w.move(t, conn, c.obtained, c.expires)
		r.Flush()
		got := w.token(t, r, "crm")
		if c.renews {
			want++
		}
		w.requests(t, c.what, want)
		if issued := w.idp.Issued(); got.Secret.Reveal() != issued[len(issued)-1] {
			t.Errorf("%s: not the newest token", c.what)
		}
	}
	w.exec(t, `UPDATE pandokos.connection_grant SET access_obtained_at = now() - interval '100 hours', access_expires_at = NULL WHERE connection_id = $1::uuid`, conn)
	r.Flush()
	w.token(t, r, "crm")
	w.requests(t, "without a lifetime", want)

	for _, c := range []struct {
		name     string
		lifetime any
		stored   bool
	}{{"as-text", "120", true}, {"none", nil, false}, {"unusable", "soon", false}} {
		id := w.connection(t, c.name, "", true)
		w.idp.SetExpiresIn(c.lifetime)
		w.token(t, r, c.name)
		if g := w.grant(t, id); g.hasExpiry != c.stored || c.stored && (g.expiresIn < 110 || g.expiresIn > 120) {
			t.Errorf("lifetime %v: expiry stored %v, in %v s", c.lifetime, g.hasExpiry, g.expiresIn)
		}
	}
}

// T-1780: one renewal at a time. Not parallel: the last check counts the goroutines of every resolver.
func TestOneRenewalAtATime(t *testing.T) {
	w := newRenewWorld(t)
	r, other := w.renewing(t), w.renewing(t)

	held := func(what, name string, resolvers []*call.Resolver, calls int) {
		t.Helper()
		before := w.idp.TokenRequests()
		arrived, release := w.idp.HoldTokens()
		var results []<-chan result
		for i := range calls {
			results = append(results, w.async(dbCtx(t), resolvers[i%len(resolvers)], name))
		}
		await(t, arrived, "a token request")
		time.Sleep(300 * time.Millisecond) // time for a second request, which must not come
		w.requests(t, what+", while held", before+1)
		release()
		var token string
		for _, ch := range results {
			res := await(t, ch, "a call")
			if res.err != nil {
				t.Fatalf("%s: %v", what, res.err)
			}
			if token == "" {
				token = res.got.Secret.Reveal()
			} else if res.got.Secret.Reveal() != token {
				t.Fatalf("%s: two tokens", what)
			}
		}
		w.requests(t, what, before+1)
	}
	w.connection(t, "fifty", "", true)
	held("fifty calls", "fifty", []*call.Resolver{r}, 50)
	w.connection(t, "two", "", true)
	held("two resolvers", "two", []*call.Resolver{r, other}, 2)

	// Inside the margin every call but the renewer's gets the stored token at once.
	conn := w.connection(t, "margin", "", true)
	old := w.token(t, r, "margin").Secret.Reveal()
	w.move(t, conn, -3600, 30)
	r.Flush()
	other.Flush()
	before := w.idp.TokenRequests()
	arrived, release := w.idp.HoldTokens()
	renewer := w.async(dbCtx(t), r, "margin")
	await(t, arrived, "the renewal")
	for _, res := range []<-chan result{w.async(dbCtx(t), r, "margin"), w.async(dbCtx(t), r, "margin"), w.async(dbCtx(t), other, "margin")} {
		select {
		case got := <-res:
			if got.err != nil || got.got.Secret.Reveal() != old {
				t.Errorf("a call beside the renewer: %v", got.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a call waited for the renewal with a valid token stored")
		}
	}
	release()
	if res := await(t, renewer, "the renewer"); res.err != nil {
		t.Errorf("the renewer: %v", res.err)
	}
	w.requests(t, "inside the margin", before+1)

	// A held provider holds no database connection.
	w.connection(t, "narrow", "", true)
	narrow := w.d.OpenSized(t, store.RoleGateway, 1)
	one := w.renewing(t, func(o *call.ResolverOptions) { o.DB = narrow })
	arrived, release = w.idp.HoldTokens()
	waiting := w.async(dbCtx(t), one, "narrow")
	await(t, arrived, "the request over the narrow pool")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := narrow.WithTenant(ctx, w.tid, func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, `SELECT 1`)
		return err
	}); err != nil {
		t.Errorf("no statement runs while the provider is slow: %v", err)
	}
	release()
	if res := await(t, waiting, "the call over the narrow pool"); res.err != nil {
		t.Errorf("over one connection: %v", res.err)
	}

	testutil.Eventually(t, 10*time.Second, "no goroutine of the resolver is left", func() bool {
		buf := make([]byte, 1<<20)
		return !strings.Contains(string(buf[:runtime.Stack(buf, true)]), "credentialbroker/call.(*Resolver)")
	})
}

// failingSealer fails as many times as left says.
type failingSealer struct {
	call.Sealer
	left, calls *atomic.Int64
}

func (s failingSealer) Seal(ctx context.Context, tx store.Tx, id tenant.ID, record string, plaintext secret.Secret) (vault.Sealed, error) {
	s.calls.Add(1)
	if s.left.Add(-1) >= 0 {
		return vault.Sealed{}, errors.New("test: the token cannot be sealed now")
	}
	return s.Sealer.Seal(ctx, tx, id, record, plaintext)
}

// The result of a holder whose lease was taken over does not replace what its successor stored.
func TestLateResultIsNotStored(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	for name, renewal := range map[string]bool{"late-first": false, "late-next": true} {
		conn := w.connection(t, name, "", true)
		if renewal {
			w.token(t, w.renewing(t), name)
			w.move(t, conn, -3600, -1)
		}
		arrived, release := w.idp.HoldNextAnswer()
		first := w.async(dbCtx(t), w.renewing(t), name)
		await(t, arrived, "the first request")
		w.exec(t, `UPDATE pandokos.connection_grant SET lease_until = now() - interval '1 second' WHERE connection_id = $1::uuid`, conn)
		w.token(t, w.renewing(t), name)
		stored := w.grant(t, conn).access
		release()
		res := await(t, first, "the first call")
		if g := w.grant(t, conn); stored == "" || g.access != stored || res.err != nil || res.got.GrantID != stored {
			t.Errorf("%s: the late result replaced the stored one: %v", name, res.err)
		}
	}
}

// T-1781: a holder that never settles is replaced after lease_until; a failed settle is tried again; a caller's
// context ending does not stop the settle; a lease held elsewhere without a token answers after the wait.
func TestLease(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)

	conn := w.connection(t, "held", "", true)
	arrived, release := w.idp.HoldTokens()
	first := w.async(dbCtx(t), w.renewing(t), "held")
	await(t, arrived, "the first request")
	w.exec(t, `UPDATE pandokos.connection_grant SET lease_until = now() - interval '1 second' WHERE connection_id = $1::uuid`, conn)
	second := w.async(dbCtx(t), w.renewing(t), "held")
	await(t, arrived, "the request of the replica that took over")
	release()
	for _, ch := range []<-chan result{first, second} {
		if res := await(t, ch, "a call"); res.err != nil {
			t.Errorf("after a taken lease: %v", res.err)
		}
	}
	w.requests(t, "a taken lease", 2)
	if g := w.grant(t, conn); g.access == "" || g.leased {
		t.Errorf("the row after a taken lease: %+v", g)
	}

	w.idp.Reset()
	settle := w.connection(t, "settle", "", true)
	var left, calls atomic.Int64
	left.Store(2)
	r := w.renewing(t, func(o *call.ResolverOptions) { o.Sealer = failingSealer{w.sealer, &left, &calls} })
	got := w.token(t, r, "settle")
	w.requests(t, "a settle tried again", 1)
	if g := w.grant(t, settle); g.access != got.GrantID || g.leased || calls.Load() != 3 {
		t.Errorf("after two failures: %d seals, row %+v", calls.Load(), g)
	}

	w.idp.Reset()
	gone := w.connection(t, "gone", "", true)
	arrived, release = w.idp.HoldTokens()
	ctx, cancel := context.WithCancel(context.Background())
	waiting := w.async(ctx, w.renewing(t), "gone")
	await(t, arrived, "the request")
	cancel()
	release()
	await(t, waiting, "the call that left")
	testutil.Eventually(t, 10*time.Second, "the settle after the caller left", func() bool {
		return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid AND access_id IS NOT NULL AND lease_token IS NULL`, gone) == 1
	})

	w.idp.Reset()
	foreign := w.connection(t, "foreign", "", true)
	w.exec(t, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
		VALUES ($1::uuid, $2::uuid, 1, gen_random_uuid(), now() + interval '1 hour')`, w.tid.String(), foreign)
	short := w.renewing(t, func(o *call.ResolverOptions) { o.TokenTimeout = time.Second })
	start := time.Now()
	_, err := resolve(t, short, principalOf(w.tid, w.caller), "foreign")
	var re *call.RenewalError
	if !errors.As(err, &re) || re.RetryAfter != time.Second {
		t.Errorf("a lease held elsewhere: %v, want a renewal failed with one second", err)
	}
	if waited := time.Since(start); waited < 5*time.Second || waited > 15*time.Second {
		t.Errorf("waited %v, want the token timeout and five seconds", waited)
	}
	w.requests(t, "a lease held elsewhere", 0)
}

// A first token replaces no record, so the lease fences it: a holder that stalls while the client secret is revoked
// and written again, and another holder takes the lease, stores nothing when it comes back, and serves nothing.
func TestLateFirstToken(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	arrived, release := w.idp.HoldTokens()
	short := w.renewing(t, func(o *call.ResolverOptions) { o.TokenTimeout = 3 * time.Second }) // the wait for the other holder ends sooner
	first := w.async(dbCtx(t), short, "crm")
	await(t, arrived, "the first request")
	// What the administration does to revoke the client secret, then to write it again.
	w.exec(t, `DELETE FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn)
	w.write(t, w.tid, conn, w.idp.ClientSecret())
	var lease string
	if err := w.d.Super(t).QueryRow(dbCtx(t), `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
		VALUES ($1::uuid, $2::uuid, 1, pandokos.uuid_v7(), now() + interval '1 hour') RETURNING lease_token::text`, w.tid.String(), conn).Scan(&lease); err != nil {
		t.Fatal(err)
	}
	release()
	res := await(t, first, "the holder that stalled")
	var re *call.RenewalError
	if !errors.As(res.err, &re) || res.got.Secret.Reveal() != "" {
		t.Errorf("the holder that stalled: %v, token present %v, want a renewal failed", res.err, res.got.Secret.Reveal() != "")
	}
	if w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid AND access_id IS NULL AND lease_token = $2::uuid`, conn, lease) != 1 {
		t.Errorf("the late settle changed the row of the other holder")
	}
}

// T-1783: each class keeps the token, fails the call with the time left once none is valid, follows the backoff to
// its cap; within it no resolver sends a request; a success clears the record.
func TestRenewalFailures(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	r, other := w.renewing(t), w.renewing(t)
	answers := []struct {
		class, body string
		status      int
		tokenURL    string
		private     bool
		requests    int // the requests the provider sees for the first call
	}{
		{"invalid_client", `{"error":"invalid_client","error_description":"not read"}`, 401, "", true, 1},
		{"refused", `{"error":"invalid_scope"}`, 400, "", true, 1},
		{"status", ``, 503, "", true, 1},
		{"answer", `not json`, 200, "", true, 1},
		{"unreachable", ``, 0, "https://" + reservedAddr(t) + "/token", true, 0},
		{"egress", ``, 0, "", false, 0},
	}
	for _, a := range answers {
		name := strings.ReplaceAll(a.class, "_", "-") // a name holds no underscore
		conn := w.connection(t, name, a.tokenURL, a.private)
		w.idp.Reset()
		w.idp.SetTokenError(a.status, a.body)
		re := w.failed(t, r, name, a.class)
		if re.RetryAfter <= 0 || re.RetryAfter > 5*time.Second {
			t.Errorf("%s: retry after %v, want at most 5s", a.class, re.RetryAfter)
		}
		_ = w.failed(t, r, name, a.class)
		_ = w.failed(t, other, name, a.class)
		w.requests(t, a.class+", within the backoff", a.requests)
		if g := w.grant(t, conn); g.failure != a.class || g.failures != 1 || g.leased || g.backoff < 4.5 || g.backoff > 5.5 {
			t.Errorf("%s: the row %+v", a.class, g)
		}
	}

	w.idp.Reset()
	conn := w.connection(t, "kept", "", true)
	old := w.token(t, r, "kept").Secret.Reveal()
	w.move(t, conn, -3600, 30)
	r.Flush()
	w.idp.SetTokenError(503, "")
	if got := w.token(t, r, "kept"); got.Secret.Reveal() != old {
		t.Error("a failed renewal inside the margin does not return the stored token")
	}
	if g := w.grant(t, conn); g.failure != "status" || g.access == "" || len(g.sealed) == 0 {
		t.Errorf("the token is not kept beside the failure: %+v", g)
	}
	w.move(t, conn, -3600, -1)
	r.Flush()
	_ = w.failed(t, r, "kept", "status")
	w.requests(t, "expired, within the backoff", 2)

	due := `UPDATE pandokos.connection_grant SET retry_at = now() - interval '1 second' WHERE connection_id = $1::uuid`
	for i, want := range []float64{10, 20, 40, 80, 160, 300, 300} {
		w.exec(t, due, conn)
		r.Flush()
		_ = w.failed(t, r, "kept", "status")
		if g := w.grant(t, conn); g.failures != i+2 || g.backoff < want-0.5 || g.backoff > want+0.5 {
			t.Errorf("after %d failures: backoff %v s, want %v", g.failures, g.backoff, want)
		}
	}
	w.idp.SetTokenError(0, "")
	w.exec(t, due, conn)
	r.Flush()
	if got := w.token(t, r, "kept"); got.Secret.Reveal() == old {
		t.Error("the success returns the old token")
	}
	if g := w.grant(t, conn); g.failure != "" || g.failures != 0 || g.backoff != 0 || g.leased {
		t.Errorf("after a success: %+v", g)
	}
}

// T-1784: nothing obtained for the old settings is ever returned; a lease row left at another version is removed by
// the next renewal.
func TestSettingsChangedDuringRenewal(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	arrived, release := w.idp.HoldTokens()
	waiting := w.async(dbCtx(t), r, "crm")
	await(t, arrived, "the request for the old settings")
	w.exec(t, `UPDATE pandokos.connection SET scopes = '{other}' WHERE id = $1::uuid`, conn)
	release()
	res := await(t, waiting, "the call")
	issued := w.idp.Issued()
	if len(issued) == 0 {
		t.Fatal("no token was issued")
	}
	old := issued[0]
	if res.err == nil && res.got.Secret.Reveal() == old {
		t.Error("the call got the token of the old scopes")
	}
	r.Flush()
	if got := w.token(t, r, "crm"); got.Secret.Reveal() == old {
		t.Error("the token of the old scopes was stored")
	}
	if f := w.idp.TokenForms(); f[len(f)-1].Get("scope") != "other" {
		t.Errorf("the last request asked %q", f[len(f)-1].Get("scope"))
	}

	left := w.connection(t, "left", "", true)
	w.exec(t, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
		VALUES ($1::uuid, $2::uuid, 7, gen_random_uuid(), now() + interval '1 hour')`, w.tid.String(), left)
	w.token(t, r, "left")
	if g := w.grant(t, left); g.version != 1 || g.access == "" || g.leased {
		t.Errorf("the row left at another version: %+v", g)
	}
}

// T-1785: Refused on a token obtained 60 s ago or more makes the next call renew; a younger one and one already
// replaced are left alone.
func TestRefused(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	young := w.token(t, r, "crm")
	w.move(t, conn, -30, 3600)
	r.Refused(dbCtx(t), w.tid, "request-1", young)
	if g := w.grant(t, conn); g.expiresIn < 3000 {
		t.Errorf("a token of thirty seconds was marked: expires in %v s", g.expiresIn)
	}
	w.token(t, r, "crm")
	w.requests(t, "a young token", 1)

	w.move(t, conn, -61, 3600)
	r.Flush()
	aged := w.token(t, r, "crm")
	r.Refused(dbCtx(t), w.tid, "request-1", aged)
	if g := w.grant(t, conn); g.expiresIn > 0 {
		t.Errorf("an aged token was not marked: expires in %v s", g.expiresIn)
	}
	renewed := w.token(t, r, "crm") // without a flush: the mark drops what is kept
	w.requests(t, "after the mark", 2)
	if renewed.GrantID == aged.GrantID {
		t.Fatal("the next call did not renew")
	}

	w.move(t, conn, -61, 3600)
	r.Refused(dbCtx(t), w.tid, "request-1", aged)
	if g := w.grant(t, conn); g.expiresIn < 3000 {
		t.Errorf("the mark of a replaced token touched its successor: expires in %v s", g.expiresIn)
	}

	// Another instance renewed: this one still keeps the token that was replaced, and a refusal of it drops it.
	other := w.renewing(t)
	kept := w.token(t, other, "crm")
	r.Refused(dbCtx(t), w.tid, "request-1", kept)
	latest := w.token(t, r, "crm")
	w.requests(t, "the renewal of one instance", 3)
	other.Refused(dbCtx(t), w.tid, "request-1", kept)
	if got := w.token(t, other, "crm"); got.GrantID != latest.GrantID {
		t.Error("the other instance presents a refused and replaced token again")
	}
	w.requests(t, "the other instance", 3)
}

// T-1786: an entry ends at the earlier of the lifetime and the renewal time; a lease and a renewal notify nothing; a
// revoked client secret reaches another instance within two seconds.
func TestRenewalCache(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	listener := w.d.Connect(t, "gateway")
	if _, err := listener.Exec(dbCtx(t), `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	var offset atomic.Int64
	start := time.Now()
	r := w.renewing(t, func(o *call.ResolverOptions) {
		o.Now = func() time.Time { return start.Add(time.Duration(offset.Load())) }
	})
	w.idp.SetExpiresIn(40) // renewed after 20 s, before the 30 s of the cache
	first := w.token(t, r, "crm")
	w.move(t, conn, -25, 15)
	offset.Store(int64(15 * time.Second))
	if got := w.token(t, r, "crm"); got.GrantID != first.GrantID {
		t.Error("the entry ended before the renewal time")
	}
	w.requests(t, "before the renewal time", 1)
	offset.Store(int64(21 * time.Second))
	if got := w.token(t, r, "crm"); got.GrantID == first.GrantID {
		t.Error("the entry outlived the renewal time")
	}
	w.requests(t, "at the renewal time", 2)

	w.exec(t, `SELECT pg_catalog.pg_notify('pandokos_cache', 'marker')`)
	var payloads []string
	for {
		n, err := listener.WaitForNotification(dbCtx(t))
		if err != nil {
			t.Fatal(err)
		}
		if n.Payload == "marker" {
			break
		}
		payloads = append(payloads, n.Payload)
	}
	if slices.Contains(payloads, "vault:"+w.tid.String()) {
		t.Errorf("a lease or a renewal notified: %q", payloads)
	}

	long60 := func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute }
	one, two := w.renewing(t, long60), w.renewing(t, long60)
	w.listen(t, one)
	w.listen(t, two)
	w.token(t, one, "crm")
	w.token(t, two, "crm")
	// What the administration does to revoke the client secret.
	w.exec(t, `DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, conn)
	w.exec(t, `DELETE FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn)
	testutil.Eventually(t, 2*time.Second, "the revocation reaches both instances", func() bool {
		for _, r := range []*call.Resolver{one, two} {
			if _, err := resolve(t, r, principalOf(w.tid, w.caller), "crm"); !errors.Is(err, call.ErrNoCredential) {
				return false
			}
		}
		return true
	})
}

// T-1788: what the gateway role stored opens with the module's unsealer under its record and no other.
func TestStoredTokenOpens(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	w.token(t, w.renewing(t), "crm")
	g := w.grant(t, conn)
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: connection.CredentialDomain(), DB: w.gw, Keyring: vault.InstallationKeyring(w.prov),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	v, err := u.Unseal(dbCtx(t), w.tid, g.access, int32(g.keyVersion), g.sealed)
	if err != nil || v.Reveal() != w.idp.Issued()[0] {
		t.Errorf("under its record: %v", err)
	}
	var another string
	if err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT pandokos.uuid_v7()::text`).Scan(&another); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Unseal(dbCtx(t), w.tid, another, int32(g.keyVersion), g.sealed); err == nil {
		t.Error("the token opens under another record")
	}
}

// T-1800, the part a resolver decides: a token address of a connection that is not private and resolves to loopback
// fails with egress, nothing is sent and the guard's refusal is logged; a private one inside the listed network is
// reached. The redirect, the slow body and the endless body are cases of the oauth package.
func TestTokenAddresses(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	w.connection(t, "public", "", false)
	w.connection(t, "inner", "", true)
	logs := &testutil.LogBuffer{}
	r := w.renewing(t, func(o *call.ResolverOptions) { o.Logger = slog.New(slog.NewJSONHandler(logs, nil)) })
	_ = w.failed(t, r, "public", "egress")
	w.requests(t, "not private", 0)
	blocked := logs.Find(t, "egress blocked")
	if len(blocked) != 1 || blocked[0]["reason"] != egress.BlockPrivateAddress {
		t.Errorf("egress blocked: %v", blocked)
	}
	w.token(t, r, "inner")
	w.requests(t, "private", 1)
}
