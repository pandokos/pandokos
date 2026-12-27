package call_test

// The sender of revocations (sprint 15.3, section 5.5): T-1829 to T-1831 and T-1833.

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/test/testutil"
)

func (w *appWorld) sender(t *testing.T, mutate ...func(*call.RevokerOptions)) *call.Revoker {
	t.Helper()
	observe := func(context.Context, string, string, int, time.Duration) oauth.Report { return nil }
	o := call.RevokerOptions{DB: w.gw, Unsealer: w.unsealer, Applications: organizationSecrets{w.gwKeys},
		OAuth:  oauth.NewClient(w.public.Transport(false), w.public.Within(loopback), 3*time.Second, observe),
		Logger: slog.New(slog.DiscardHandler), Every: 100 * time.Millisecond}
	for _, f := range mutate {
		f(&o)
	}
	return call.NewRevoker(o)
}

// revoke revokes the consent of the connection as the administration does.
func (w *appWorld) revoke(t *testing.T, tid tenant.ID, conn, want string) {
	t.Helper()
	var out string
	if err := w.admin.WithTenant(dbCtx(t), tid, func(ctx context.Context, tx store.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(pandokos.connection_grant_revoke($1::uuid), '')`, conn).Scan(&out)
	}); err != nil || out != want {
		t.Fatalf("revoke: %q %v, want %q", out, err, want)
	}
}

func pass(t *testing.T, r *call.Revoker, want int) {
	t.Helper()
	got, err := r.Pass(dbCtx(t))
	if err != nil || got != want {
		t.Errorf("a pass took %d rows, %v; want %d", got, err, want)
	}
}

func (w *appWorld) queued(t *testing.T) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_revocation`)
}

func (w *appWorld) ended(t *testing.T, outcome string, attempts int) int {
	t.Helper()
	return w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE action = 'connection_consent.revoke_service' AND detail->>'outcome' = $1
		AND (detail->>'attempts')::int = $2 AND (outcome = 'success') = ($1 = 'revoked') AND actor_type = 'host'`, outcome, attempts)
}

// T-1829: the token, its hint and the client's authentication go to the revocation address; a 200 deletes the row
// and writes "revoked"; the provider then refuses the token; a disabled application still sends.
func TestRevocationSent(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	conn, p := w.connected(t, "crm")
	w.revoke(t, w.tid, conn, "queued")
	refusedWith(t, w.resolving(t), principalOf(w.tid, w.caller), "crm", call.ErrConsentRequired)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = false`)
	before := len(w.proxied())
	pass(t, w.sender(t), 1)
	got := w.idp.RevokeRequests()
	if len(got) != 1 || got[0].Get("token") != p.refresh || got[0].Get("token_type_hint") != "refresh_token" || got[0].Get("Authorization") == "" {
		t.Fatalf("%d requests, or wrong members", len(got))
	}
	if len(w.proxied()) <= before {
		t.Error("the revocation did not use the public transport")
	}
	if w.queued(t) != 0 || w.ended(t, "revoked", 1) != 1 {
		t.Error("the row stayed, or no audit row")
	}
	if seen := w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE action = 'connection_consent.revoke_service' AND detail->>'name' = 'crm' AND resource_id = $1`, conn); seen != 1 {
		t.Error("the row does not name the connection")
	}
	pass(t, w.sender(t), 0)

	// Without a refresh token, the access token.
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET enabled = true`)
	q := w.signIn(t)
	q.refresh = ""
	other := w.consented(t, w.tid, "other", w.app)
	w.store(t, w.tid, other, q, 3600)
	w.revoke(t, w.tid, other, "queued")
	pass(t, w.sender(t), 1)
	got = w.idp.RevokeRequests()
	if last := got[len(got)-1]; last.Get("token") != q.access || last.Get("token_type_hint") != "access_token" {
		t.Error("the access token was not sent with its hint")
	}
}

// T-1830: three attempts at one and four minutes, then gave_up; a 400 or 401 is refused at once; what cannot be
// sent is gave_up; after each ending the row does not exist.
func TestRevocationAttempts(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	queue := func(name string) {
		conn, _ := w.connected(t, name)
		w.revoke(t, w.tid, conn, "queued")
	}
	due := func() {
		w.exec(t, `UPDATE pandokos.connection_revocation SET next_at = now() - interval '1 second', lease_until = NULL`)
	}
	wait := func(want float64) {
		t.Helper()
		var got float64
		w.d.SuperQueryRow(t, `SELECT extract(epoch FROM next_at - now())::float8 FROM pandokos.connection_revocation`, &got)
		if got < want-10 || got > want+1 {
			t.Errorf("tried again in %v s, want %v", got, want)
		}
	}
	r := w.sender(t)
	for _, status := range []int{503, 429} {
		w.idp.SetRevokeStatus(status)
		queue("retry-" + string(rune('a'+status%26)))
		sent, gave := len(w.idp.RevokeRequests()), w.ended(t, "gave_up", 3)
		pass(t, r, 1)
		wait(60)
		pass(t, r, 0)
		due()
		pass(t, r, 1)
		wait(240)
		due()
		pass(t, r, 1)
		if w.queued(t) != 0 || w.ended(t, "gave_up", 3) != gave+1 || len(w.idp.RevokeRequests()) != sent+3 {
			t.Errorf("after %d three times: %d rows, %d requests", status, w.queued(t), len(w.idp.RevokeRequests())-sent)
		}
	}
	queue("unreachable")
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET revocation_url = 'https://localhost:1/revoke'`)
	w.exec(t, `UPDATE pandokos.connection_revocation r SET application_version = a.version FROM pandokos.organization_oauth_application a WHERE a.id = r.application_id`)
	pass(t, r, 1)
	wait(60)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET revocation_url = $1`, w.idp.RevocationURL())
	w.exec(t, `DELETE FROM pandokos.connection_revocation`)

	for _, status := range []int{400, 401} {
		w.idp.SetRevokeStatus(status)
		queue("refused-" + string(rune('a'+status%26)))
		before := w.ended(t, "refused", 1)
		pass(t, r, 1)
		if w.queued(t) != 0 || w.ended(t, "refused", 1) != before+1 {
			t.Errorf("after %d: not refused at once", status)
		}
	}
	w.idp.SetRevokeStatus(0)
	w.exec(t, `UPDATE pandokos.organization_oauth_application SET client_refused_at = NULL`)

	for what, change := range map[string]string{
		"a token that does not open": `UPDATE pandokos.connection_revocation SET token_sealed = set_byte(token_sealed, length(token_sealed) - 1, get_byte(token_sealed, length(token_sealed) - 1) # 1)`,
		"a changed application":      `UPDATE pandokos.organization_oauth_application SET scopes = scopes || ARRAY['more']`,
		"no revocation address":      `UPDATE pandokos.organization_oauth_application SET revocation_url = NULL`,
	} {
		w.exec(t, `UPDATE pandokos.organization_oauth_application SET revocation_url = $1`, w.idp.RevocationURL())
		queue(strings.ReplaceAll(what, " ", "-"))
		w.exec(t, change)
		sent, before := len(w.idp.RevokeRequests()), w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE action = 'connection_consent.revoke_service' AND detail->>'outcome' = 'gave_up'`)
		pass(t, r, 1)
		after := w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE action = 'connection_consent.revoke_service' AND detail->>'outcome' = 'gave_up'`)
		if w.queued(t) != 0 || after != before+1 || len(w.idp.RevokeRequests()) != sent {
			t.Errorf("%s: %d rows left, %d gave_up", what, w.queued(t), after-before)
		}
	}
}

// T-1831: two senders send each row once; the lease of a sender that died is replaced; a service that never answers
// does not stop the other rows.
func TestRevocationSenders(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	for _, name := range []string{"a", "b", "c", "d"} {
		conn, _ := w.connected(t, name)
		w.revoke(t, w.tid, conn, "queued")
	}
	w.exec(t, `UPDATE pandokos.connection_revocation SET lease_until = now() + interval '90 seconds' WHERE connection_name = 'd'`)
	w.idp.SetRevokeDelay(200 * time.Millisecond)
	one, two := w.sender(t), w.sender(t)
	took := make(chan int, 2)
	for _, r := range []*call.Revoker{one, two} {
		go func() {
			n, err := r.Pass(context.Background())
			if err != nil {
				t.Error(err)
			}
			took <- n
		}()
	}
	if n := <-took + <-took; n != 3 || len(w.idp.RevokeRequests()) != 3 || w.queued(t) != 1 {
		t.Errorf("two senders took %d rows, sent %d, left %d; want 3, 3, 1", n, len(w.idp.RevokeRequests()), w.queued(t))
	}
	w.exec(t, `UPDATE pandokos.connection_revocation SET lease_until = now() - interval '1 second'`)
	pass(t, one, 1)

	conn, _ := w.connected(t, "e")
	w.revoke(t, w.tid, conn, "queued")
	conn, _ = w.connected(t, "f")
	w.idp.SetRevokeDelay(time.Minute)
	stuck := make(chan struct{})
	go func() { defer close(stuck); _, _ = one.Pass(dbCtx(t)) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(w.idp.RevokeRequests()) < 5 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	w.idp.SetRevokeDelay(0)
	w.revoke(t, w.tid, conn, "queued")
	pass(t, two, 1)
	<-stuck
}

// While a service does not answer, two revocations of its organization are in flight, through whatever tenants, and
// one of another organization that is queued then is sent. A sender that is told to stop takes nothing more and ends
// what it sent.
func TestRevocationShare(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	hold := func(tid tenant.ID, app string) (string, pair) {
		conn, p := w.consented(t, tid, "crm", app), w.signIn(t)
		w.store(t, tid, conn, p, 3600)
		return conn, p
	}
	for i := range 6 {
		tid := w.d.SeedOrganizationTenant(t, w.org, "one-"+string(rune('a'+i)))
		conn, _ := hold(tid, w.app)
		w.revoke(t, tid, conn, "queued")
	}
	other := w.d.SeedTenant(t, "elsewhere")
	w.org = w.d.OrganizationOf(t, other)
	if err := w.adminKeys.EnsureOrganizationKey(dbCtx(t), w.org); err != nil {
		t.Fatal(err)
	}
	conn, p := hold(other, w.newApplication(t, "elsewhere-app"))

	w.idp.SetRevokeDelay(6 * time.Second)
	sender := w.sender(t, func(o *call.RevokerOptions) {
		o.OAuth = oauth.NewClient(w.public.Transport(false), w.public.Within(loopback), 30*time.Second,
			func(context.Context, string, string, int, time.Duration) oauth.Report { return nil })
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	stopped := make(chan struct{})
	go func() { defer close(stopped); sender.Run(ctx) }()
	sent := func() (one, elsewhere int) {
		for _, f := range w.idp.RevokeRequests() {
			if f.Get("token") == p.refresh {
				elsewhere++
			} else {
				one++
			}
		}
		return one, elsewhere
	}
	testutil.Eventually(t, 5*time.Second, "two are sent", func() bool { one, _ := sent(); return one == 2 })
	w.revoke(t, other, conn, "queued")
	testutil.Eventually(t, 3*time.Second, "the other organization's is sent", func() bool { _, elsewhere := sent(); return elsewhere == 1 })
	stop()
	select {
	case <-stopped:
		t.Error("the sender stopped before the answers")
	case <-time.After(300 * time.Millisecond):
	}
	if one, _ := sent(); one != 2 {
		t.Errorf("%d of one organization are in flight, want 2", one)
	}
	select {
	case <-stopped:
	case <-time.After(20 * time.Second):
		t.Fatal("the sender does not stop")
	}
	if one, elsewhere := sent(); one != 2 || elsewhere != 1 || w.ended(t, "revoked", 1) != 3 || w.queued(t) != 4 {
		t.Errorf("%d and %d requests, %d ended, %d queued; want 2, 1, 3, 4", one, elsewhere, w.ended(t, "revoked", 1), w.queued(t))
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_revocation WHERE lease_until IS NOT NULL`); n != 0 {
		t.Errorf("%d rows were taken and not sent", n)
	}
}

// T-1833: what sends nothing: a change of settings, the tenant's erasure (rows deleted unsent), the application's
// deletion, invalid_grant. (A replaced and a failed consent: T-1799 and T-1795.)
func TestRevocationNothing(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	mail := w.newApplication(t, "mail-app")
	conn, _ := w.connected(t, "crm")
	w.exec(t, `UPDATE pandokos.connection SET application_id = $2::uuid WHERE id = $1::uuid`, conn, mail)
	refused, _ := w.connected(t, "refused")
	w.idp.SetTokenError(400, `{"error":"invalid_grant"}`)
	w.expire(t, refused)
	refusedWith(t, w.resolving(t), principalOf(w.tid, w.caller), "refused", call.ErrConsentRequired)
	w.idp.SetTokenError(0, "")
	if w.queued(t) != 0 {
		t.Error("a change of settings or invalid_grant queued a revocation")
	}
	deleted, _ := w.connected(t, "deleted")
	w.revoke(t, w.tid, deleted, "queued")
	audits := w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event`)
	w.exec(t, `DELETE FROM pandokos.connection WHERE tenant_id = $1::uuid AND application_id = $2::uuid`, w.tid.String(), w.app)
	w.exec(t, `DELETE FROM pandokos.organization_oauth_application WHERE id = $1::uuid`, w.app)
	if w.queued(t) != 0 || w.d.Count(t, `SELECT count(*)::int FROM pandokos.audit_event`) != audits {
		t.Error("the deletion of an application left a row or wrote the log")
	}
	pass(t, w.sender(t), 0)

	left := w.consented(t, w.tid, "left", mail)
	w.store(t, w.tid, left, w.signIn(t), 3600)
	w.revoke(t, w.tid, left, "queued")
	w.exec(t, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, w.tid.String())
	pass(t, w.sender(t), 0)
	if n := len(w.idp.RevokeRequests()); n != 0 {
		t.Errorf("%d revocation requests", n)
	}
}
