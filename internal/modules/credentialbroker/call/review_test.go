package call_test

// What the review of the consent asked to hold (sprint 15.3, sections 5.5 to 5.7).

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

// T-1794: a revocation that commits after the consent was taken and before anything else is read stores nothing: the
// grant it is compared with is the one of the take.
func TestConsentRevokedAfterTheTake(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	h := w.callback(t, &outcomes{})
	s := w.start(t, w.tid, conn, returnAddress, 600)
	ctx := dbCtx(t)
	tx, err := w.d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// The take does not touch the connection; every read after it does, and waits here.
	if _, err := tx.Exec(ctx, `LOCK TABLE pandokos.connection IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- comeBack(h, s.query.Encode()) }()
	testutil.Eventually(t, 10*time.Second, "the consent is taken", func() bool {
		return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_consent`) == 0
	})
	if _, err := tx.Exec(ctx, `DELETE FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	returned(t, "revoked after the take", await(t, done, "the return"), "connection_changed")
	if w.grants(t, conn) != 0 {
		t.Error("the revoked connection has a grant again")
	}
}

// hungUnsealer is an unsealer whose key service never answers an unwrap.
func (w *appWorld) hungUnsealer(t *testing.T) *vault.Unsealer {
	t.Helper()
	var hang atomic.Bool
	hang.Store(true)
	keys, err := vault.NewKeyring(vault.KeyringOptions{DB: w.gw, Provider: hangingProvider{w.prov, &hang}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: connection.CredentialDomain(), DB: w.gw, Keyring: keys,
		Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A key service that does not answer ends a return and a pass of the sender: what they open has a time of its own.
func TestConsentOpeningIsBounded(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	hung := w.hungUnsealer(t)

	s := w.start(t, w.tid, conn, returnAddress, 600)
	done := make(chan *httptest.ResponseRecorder, 1)
	h := w.callback(t, &outcomes{}, func(o *call.CallbackOptions) { o.Unsealer = hung })
	go func() { done <- comeBack(h, s.query.Encode()) }()
	select {
	case rec := <-done:
		returned(t, "a return", rec, "unavailable")
	case <-time.After(20 * time.Second):
		t.Fatal("the return does not end")
	}

	w.revoke(t, w.tid, conn, "queued")
	r := w.sender(t, func(o *call.RevokerOptions) { o.Unsealer = hung })
	passed := make(chan int, 1)
	go func() { n, _ := r.Pass(context.Background()); passed <- n }()
	select {
	case n := <-passed:
		if n != 1 || w.d.Count(t, `SELECT attempts FROM pandokos.connection_revocation`) != 1 {
			t.Errorf("the pass took %d rows, or the attempt is not counted", n)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the pass does not end")
	}
}

// namingSealer fails as the keyring does: its error names the organization of the key.
type namingSealer struct{ organization string }

func (s namingSealer) Seal(context.Context, store.Tx, tenant.ID, string, secret.Secret) (vault.Sealed, error) {
	return vault.Sealed{}, fmt.Errorf("%w: the key of organization %s", vault.ErrUnavailable, s.organization)
}

// T-1805: a consent that cannot be sealed is logged without the text of the error, which names the organization. The
// state is spent: the answer asks for no retry and says to start again.
func TestConsentNotStored(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, _ := w.connected(t, "crm")
	logs := &testutil.LogBuffer{}
	h := w.callback(t, &outcomes{}, func(o *call.CallbackOptions) {
		o.Sealer, o.Logger = namingSealer{w.org.String()}, slog.New(slog.NewJSONHandler(logs, nil))
	})
	rec := comeBack(h, w.start(t, w.tid, conn, "", 600).query.Encode())
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "" || !strings.Contains(rec.Body.String(), "start the consent again") {
		t.Errorf("%d, Retry-After %q, %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if strings.Contains(logs.String(), w.org.String()) || !strings.Contains(logs.String(), "a consent cannot be stored") {
		t.Errorf("the log: %s", logs.String())
	}
}

// The return address keeps the caller's query as it was given: its order and its encoding.
func TestConsentReturnQueryKept(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn := w.consented(t, w.tid, "crm", w.app)
	h := w.callback(t, &outcomes{})
	const given = "z=%2f+a&session=abc&flag&a=1&a=2"
	rec := comeBack(h, w.start(t, w.tid, conn, "https://app.example.test/done?"+given+"&consent=old&error=old", 600).query.Encode())
	if want := "https://app.example.test/done?" + given + "&consent=connected"; rec.Header().Get("Location") != want {
		t.Errorf("Location %q, want %q", rec.Header().Get("Location"), want)
	}
}

// A consent that replaces a working one leaves the caches of the other instances: they drop the earlier token.
func TestReplacedConsentReachesOthers(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, p := w.connected(t, "crm")
	other := w.resolving(t, func(o *call.ResolverOptions) { o.CredentialTTL = time.Minute })
	w.listen(t, other)
	ready(t, other, principalOf(w.tid, w.caller), "crm", p.access)
	returned(t, "the new consent", comeBack(w.callback(t, &outcomes{}), w.start(t, w.tid, conn, returnAddress, 600).query.Encode()), "")
	testutil.Eventually(t, 3*time.Second, "the new token reaches the other instance", func() bool {
		got, err := other.Resolve(dbCtx(t), principalOf(w.tid, w.caller), strings.Repeat("d", 32), "crm")
		return err == nil && got.Secret.Reveal() != p.access
	})
}

// rotateSecret replaces the client secret of the application as the administration does.
func (w *appWorld) rotateSecret(t *testing.T) {
	t.Helper()
	if err := w.admin.WithOrganization(dbCtx(t), w.org, func(ctx context.Context, tx store.Tx) error {
		if err := w.adminKeys.PutOrganizationSecret(ctx, tx, w.org, application.Purpose, w.app, secret.New(w.idp.ClientSecret())); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE pandokos.organization_oauth_application SET secret_version = secret_version + 1 WHERE id = $1::uuid`, w.app)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (w *appWorld) refusedMarks(t *testing.T) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_oauth_application WHERE client_refused_at IS NOT NULL`)
}

// A refusal of a request made with a client secret that was replaced meanwhile says nothing of its successor: it is
// recorded neither on the grant nor on the application, at a renewal, at an exchange and at a revocation.
func TestRefusalAfterSecretRotation(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	const refusal = `{"error":"invalid_client"}`
	conn, _ := w.connected(t, "crm")
	w.expire(t, conn)

	w.idp.SetTokenError(401, refusal)
	arrived, release := w.idp.HoldNextAnswer()
	renewal := w.async(dbCtx(t), w.resolving(t), "crm")
	await(t, arrived, "the refresh")
	w.idp.SetTokenError(0, "")
	w.rotateSecret(t)
	release()
	if got := await(t, renewal, "the call"); got.err != nil {
		t.Errorf("after the rotation: %v", got.err)
	}
	if g := w.row(t, conn); g.failure != "" || w.refusedMarks(t) != 0 {
		t.Errorf("the refusal was recorded: %q, %d marks", g.failure, w.refusedMarks(t))
	}

	h := w.callback(t, &outcomes{})
	s := w.start(t, w.tid, conn, returnAddress, 600)
	w.idp.SetTokenError(401, refusal)
	arrived, release = w.idp.HoldNextAnswer()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- comeBack(h, s.query.Encode()) }()
	await(t, arrived, "the exchange")
	w.idp.SetTokenError(0, "")
	w.rotateSecret(t)
	release()
	returned(t, "the exchange", await(t, done, "the return"), "exchange_failed")
	if w.refusedMarks(t) != 0 {
		t.Error("the exchange marked the application")
	}

	w.revoke(t, w.tid, conn, "queued")
	w.idp.SetRevokeStatus(401)
	w.idp.SetRevokeDelay(time.Second)
	sender := w.sender(t)
	passed := make(chan error, 1)
	go func() { _, err := sender.Pass(context.Background()); passed <- err }()
	testutil.Eventually(t, 5*time.Second, "the revocation is sent", func() bool { return len(w.idp.RevokeRequests()) == 1 })
	w.rotateSecret(t)
	if err := await(t, passed, "the pass"); err != nil {
		t.Fatal(err)
	}
	if w.refusedMarks(t) != 0 || w.ended(t, "refused", 1) != 1 {
		t.Error("the revocation marked the application, or did not end")
	}
}

// reports collects what the sender says of each request.
type reports struct {
	ch chan bool
}

func (r reports) observe(context.Context, string, string, int, time.Duration) oauth.Report {
	return func(_ string, settled bool, _ ...bool) { r.ch <- settled }
}

// T-1831: a sender that stalled past its lease neither counts nor finishes for the one that took the row over, and
// does not report its attempt as settled.
func TestRevocationStalledSender(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	for name, c := range map[string]struct {
		stalled, holder int // the statuses of the provider
		left, attempts  int
	}{
		"a retry":  {503, 503, 1, 1},
		"a finish": {200, 503, 1, 1},
		"gave up":  {503, 200, 0, 1},
	} {
		conn, _ := w.connected(t, strings.ReplaceAll(name, " ", "-"))
		w.revoke(t, w.tid, conn, "queued")
		said := reports{make(chan bool, 8)}
		stalled := w.sender(t, func(o *call.RevokerOptions) {
			o.OAuth = oauth.NewClient(w.public.Transport(false), w.public.Within(loopback), 30*time.Second, said.observe)
			// It does not look at the queue again while its request is in flight: it would take back the row whose lease
			// is made to end here before the other sender does.
			o.Every = time.Minute
		})
		sent := len(w.idp.RevokeRequests())
		w.idp.SetRevokeStatus(c.stalled)
		w.idp.SetRevokeDelay(2 * time.Second)
		done := make(chan struct{})
		go func() { defer close(done); _, _ = stalled.Pass(context.Background()) }()
		testutil.Eventually(t, 5*time.Second, "the first request", func() bool { return len(w.idp.RevokeRequests()) == sent+1 })
		w.idp.SetRevokeDelay(0)
		w.idp.SetRevokeStatus(c.holder)
		w.exec(t, `UPDATE pandokos.connection_revocation SET lease_until = now() - interval '1 second'`)
		pass(t, w.sender(t), 1)
		await(t, done, name)
		if w.queued(t) != c.left {
			t.Errorf("%s: %d rows are left, want %d", name, w.queued(t), c.left)
		}
		if c.left == 1 && w.d.Count(t, `SELECT attempts FROM pandokos.connection_revocation`) != c.attempts {
			t.Errorf("%s: the stalled sender counted", name)
		}
		if await(t, said.ch, "the report") {
			t.Errorf("%s: the stalled sender says it settled", name)
		}
		w.exec(t, `DELETE FROM pandokos.connection_revocation`)
		w.idp.SetRevokeStatus(0)
	}
}
