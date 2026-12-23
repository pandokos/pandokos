package call_test

// What happens around a renewal (sprint 15.3, section 5.7): the client secret written again, or out of reach of the
// key service, while a token is renewed; a token that expires meanwhile; a lease held elsewhere.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/test/testutil"
)

const clearFailure = `UPDATE pandokos.connection_grant SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL WHERE connection_id = $1::uuid`

// rewrite does what the administration does to write the client secret again.
func (w *renewWorld) rewrite(t *testing.T, conn string) {
	t.Helper()
	w.write(t, w.tid, conn, w.idp.ClientSecret())
	w.exec(t, clearFailure, conn)
}

func (w *renewWorld) events(t *testing.T) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.outbox_event WHERE type = 'io.pandokos.connection.renewal_failed.v1'`)
}

// A result obtained with a client secret that was replaced meanwhile is neither recorded nor stored: the connection
// is resolved again, with the new secret.
func TestSecretWrittenDuringRenewal(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	r := w.renewing(t)
	for _, c := range []struct {
		name    string
		refused bool // the request made with the old secret is refused
		renewal bool // a token is already stored
	}{
		{"late-failure", true, false},
		{"late-first-token", false, false},
		{"late-token", false, true},
	} {
		conn := w.connection(t, c.name, "", true)
		if c.renewal {
			w.token(t, r, c.name)
			w.move(t, conn, -3600, -1)
			r.Flush()
		}
		w.idp.Reset()
		issued := len(w.idp.Issued())
		if c.refused {
			w.idp.SetTokenError(401, `{"error":"invalid_client"}`)
		}
		arrived, release := w.idp.HoldTokens()
		waiting := w.async(dbCtx(t), r, c.name)
		await(t, arrived, "the request with the old secret")
		w.rewrite(t, conn)
		w.idp.SetTokenError(0, "")
		release()
		res := await(t, waiting, "the call")
		if res.err != nil {
			t.Fatalf("%s: %v", c.name, res.err)
		}
		w.requests(t, c.name, 2)
		all := w.idp.Issued()[issued:]
		if res.got.Secret.Reveal() != all[len(all)-1] {
			t.Errorf("%s: the call got the token of the old secret", c.name)
		}
		if g := w.grant(t, conn); g.failure != "" || g.failures != 0 || g.leased || g.access != res.got.GrantID {
			t.Errorf("%s: the row %+v", c.name, g)
		}
	}
	if n := w.events(t); n != 0 {
		t.Errorf("%d events of a failure that a new secret cleared", n)
	}
}

// The failure of a request made with the old secret does not slip in while the new one is being written.
func TestSecretBeingWrittenWhileARequestFails(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	var record string
	if err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT pandokos.uuid_v7()::text`).Scan(&record); err != nil {
		t.Fatal(err)
	}
	var sealed vault.Sealed
	if err := w.admin.WithTenant(dbCtx(t), w.tid, func(ctx context.Context, tx store.Tx) (err error) {
		sealed, err = w.sealer.Seal(ctx, tx, w.tid, record, secret.New(w.idp.ClientSecret()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.idp.SetTokenError(401, `{"error":"invalid_client"}`)
	arrived, release := w.idp.HoldTokens()
	waiting := w.async(dbCtx(t), r, "crm")
	await(t, arrived, "the request with the old secret")

	tx, err := w.d.Super(t).Begin(dbCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, []any{conn}},
		{`INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)`, []any{w.tid.String(), record, conn, sealed.KeyVersion, sealed.Secret, sealed.Fingerprint}},
		{clearFailure, []any{conn}},
	} {
		if _, err := tx.Exec(dbCtx(t), s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	w.idp.SetTokenError(0, "")
	release()
	testutil.Eventually(t, 10*time.Second, "the holder waits for the row", func() bool {
		return w.d.Count(t, `SELECT count(*)::int FROM pg_catalog.pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	})
	if err := tx.Commit(dbCtx(t)); err != nil {
		t.Fatal(err)
	}
	if res := await(t, waiting, "the call"); res.err != nil {
		t.Fatalf("the call: %v", res.err)
	}
	if g := w.grant(t, conn); g.failure != "" || g.access == "" || g.leased {
		t.Errorf("the row: %+v", g)
	}
	if n := w.events(t); n != 0 {
		t.Errorf("%d events", n)
	}
}

// A key service that does not open the client secret fails the call as it fails any other: nothing is recorded
// against the connection, no backoff runs and the lease is given back.
func TestKeyOutageDuringRenewal(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	w.prov.down.Store(true)
	_, err := resolve(t, r, principalOf(w.tid, w.caller), "crm")
	var re *call.RenewalError
	if !errors.Is(err, vault.ErrUnavailable) || errors.As(err, &re) {
		t.Errorf("with the key service away: %v, want unavailable", err)
	}
	w.requests(t, "with the key service away", 0)
	if g := w.grant(t, conn); g.failure != "" || g.failures != 0 || g.backoff != 0 || g.leased {
		t.Errorf("the row: %+v", g)
	}
	w.prov.down.Store(false)
	w.token(t, r, "crm")
	w.requests(t, "with the key service back", 1)
}

// A renewal that fails serves the stored token only while that token is valid: one that expired while the provider
// was waited for is not presented.
func TestTokenExpiredWhileRenewing(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	w.token(t, r, "crm")
	w.move(t, conn, -3600, 2)
	r.Flush()
	w.idp.SetTokenError(503, "")
	arrived, release := w.idp.HoldTokens()
	waiting := w.async(dbCtx(t), r, "crm")
	await(t, arrived, "the renewal")
	time.Sleep(2500 * time.Millisecond)
	release()
	res := await(t, waiting, "the call")
	var re *call.RenewalError
	if !errors.As(res.err, &re) || re.Class != "status" || res.got.Secret.Reveal() != "" {
		t.Errorf("after the token expired: %v, token present %v", res.err, res.got.Secret.Reveal() != "")
	}
}

// A resolver that cannot renew takes no lease, and one is built with all that renewal needs or with none of it.
func TestIncompleteRenewer(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	client := oauth.NewClient(w.guard.Transport(false), w.guard.Within(loopback), time.Second,
		func(context.Context, string, string, int, time.Duration) oauth.Report { return nil })
	for what, set := range map[string]func(*call.ResolverOptions){
		"the client alone":  func(o *call.ResolverOptions) { o.OAuth = client },
		"the sealer alone":  func(o *call.ResolverOptions) { o.Sealer = w.sealer },
		"the timeout alone": func(o *call.ResolverOptions) { o.TokenTimeout = time.Second },
		"no timeout":        func(o *call.ResolverOptions) { o.OAuth, o.Sealer = client, w.sealer },
	} {
		o := call.ResolverOptions{DB: w.gw, Keyring: vault.InstallationKeyring(w.prov), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			CredentialTTL: time.Second, DataKeyTTL: time.Minute}
		set(&o)
		if _, err := call.NewResolver(o); err == nil {
			t.Errorf("%s: a resolver is built", what)
		}
	}
	_, err := resolve(t, w.resolver(t), principalOf(w.tid, w.caller), "crm")
	if !errors.Is(err, vault.ErrUnavailable) {
		t.Errorf("a resolver without renewal: %v", err)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid`, conn); n != 0 {
		t.Errorf("it took a lease")
	}
}

// With a valid token stored and the lease held elsewhere, a call takes the token and does not try for the lease: it
// waits for no write of the row.
func TestLeaseHeldElsewhereIsNotTried(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	r := w.renewing(t)
	old := w.token(t, r, "crm").Secret.Reveal()
	w.move(t, conn, -3600, 30)
	w.exec(t, `UPDATE pandokos.connection_grant SET lease_token = pandokos.uuid_v7(), lease_until = now() + interval '1 hour' WHERE connection_id = $1::uuid`, conn)
	r.Flush()
	tx, err := w.d.Super(t).Begin(dbCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(dbCtx(t), `SELECT 1 FROM pandokos.connection_grant WHERE connection_id = $1::uuid FOR UPDATE`, conn); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res := await(t, w.async(ctx, r, "crm"), "the call")
	if res.err != nil || res.got.Secret.Reveal() != old {
		t.Errorf("beside a holder: %v", res.err)
	}
	w.requests(t, "beside a holder", 1)
}

// hangingProvider does not answer an unwrap while hang is set, until the caller gives it up.
type hangingProvider struct {
	vault.KeyProvider
	hang *atomic.Bool
}

func (p hangingProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if p.hang.Load() {
		<-ctx.Done()
		return nil, vault.ErrProviderUnavailable
	}
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

// The renewal runs apart from its callers, so what it reads for them has a time of its own: a key service that does
// not answer ends the renewal.
func TestStoredTokenReadIsBounded(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	w.token(t, w.renewing(t), "crm")
	w.exec(t, `UPDATE pandokos.connection_grant SET access_expires_at = now() - interval '1 second',
		lease_token = pandokos.uuid_v7(), lease_until = now() + interval '1 hour' WHERE connection_id = $1::uuid`, conn)
	var hang atomic.Bool
	hang.Store(true)
	r := w.renewing(t, func(o *call.ResolverOptions) {
		o.Keyring = vault.InstallationKeyring(hangingProvider{w.prov, &hang})
	})
	waiting := w.async(dbCtx(t), r, "crm")
	time.Sleep(time.Second) // the call reads an expired token and waits for the holder
	w.exec(t, `UPDATE pandokos.connection_grant SET access_expires_at = now() + interval '1 hour' WHERE connection_id = $1::uuid`, conn)
	select {
	case res := <-waiting:
		if !errors.Is(res.err, vault.ErrUnavailable) {
			t.Errorf("a key service that does not answer: %v", res.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the renewal does not end")
	}
}

// The mark of a refusal drops what is kept only when it marked the row: an API that answers 401 for its own reasons
// does not cost a read at every call. A mark that fails is logged with the request.
func TestRefusedKeepsWhatItDidNotMark(t *testing.T) {
	t.Parallel()
	w := newRenewWorld(t)
	conn := w.connection(t, "crm", "", true)
	logs := &testutil.LogBuffer{}
	r := w.renewing(t, func(o *call.ResolverOptions) { o.Logger = slog.New(slog.NewJSONHandler(logs, nil)) })
	young := w.token(t, r, "crm")
	r.Refused(dbCtx(t), w.tid, "request-young", young)
	// A change that notifies nobody here: only a resolver that reads again sees it.
	w.exec(t, `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn)
	w.token(t, r, "crm")

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	r.Refused(gone, w.tid, "request-failed", young)
	lines := logs.Find(t, "a refused access token cannot be marked")
	if len(lines) != 1 || lines[0]["request_id"] != "request-failed" {
		t.Errorf("the warning: %v", lines)
	}
}
