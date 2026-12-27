package authn_test

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// heldReads makes one read of the authentication of a token stop when it has its answer and before it returns it.
type heldReads struct {
	t       *testing.T
	count   func() int // how many reads are held
	release func()
}

// holdReads holds the read that calls the function, or that reads the rows of the table as the role, whichever is
// named. The answer of a held read is of the moment it began: what is changed while it is held is not in it.
func holdReads(t *testing.T, d *dbtest.Database, function, table, role string) *heldReads {
	t.Helper()
	super, gate := d.Super(t), d.Super(t)
	do := func(sql string) {
		t.Helper()
		if _, err := super.Exec(ctx(t), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	lock := func(sql string) {
		t.Helper()
		if _, err := gate.Exec(ctx(t), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	do(`GRANT USAGE ON SCHEMA public TO PUBLIC`)
	if function != "" {
		var args, result string
		if err := super.QueryRow(ctx(t), `SELECT pg_get_function_identity_arguments(p.oid), pg_get_function_result(p.oid)
			FROM pg_proc p WHERE p.pronamespace = 'pandokos'::regnamespace AND p.proname = $1`, function).Scan(&args, &result); err != nil {
			t.Fatal(err)
		}
		values := "$1"
		if function != "organization_issuer_registration" { // the only one with a single argument
			values = "$1, $2"
		}
		do(fmt.Sprintf(`ALTER FUNCTION pandokos.%s(%s) RENAME TO %s_unheld`, function, args, function))
		do(fmt.Sprintf(`CREATE FUNCTION pandokos.%[1]s(%[2]s) RETURNS %[3]s LANGUAGE plpgsql VOLATILE AS $f$ BEGIN
			RETURN QUERY SELECT * FROM pandokos.%[1]s_unheld(%[4]s);
			PERFORM pg_advisory_xact_lock_shared(1010); END $f$`, function, args, result, values))
	} else {
		do(`CREATE FUNCTION public.held() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $f$ BEGIN PERFORM pg_advisory_xact_lock_shared(1010); RETURN true; END $f$`)
		var secured bool
		if err := super.QueryRow(ctx(t), `SELECT relrowsecurity FROM pg_class WHERE oid = ('pandokos.' || $1)::regclass`, table).Scan(&secured); err != nil {
			t.Fatal(err)
		}
		if !secured {
			do(`ALTER TABLE pandokos.` + table + ` ENABLE ROW LEVEL SECURITY`)
			do(`CREATE POLICY everything ON pandokos.` + table + ` USING (true)`)
		}
		do(`CREATE POLICY held ON pandokos.` + table + ` AS RESTRICTIVE FOR SELECT TO ` + role + ` USING (public.held())`)
	}
	lock(`SELECT pg_advisory_lock(1010)`)
	return &heldReads{t: t, release: func() { lock(`SELECT pg_advisory_unlock(1010)`) }, count: func() (held int) {
		t.Helper()
		if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pg_locks l JOIN pg_database b ON b.oid = l.database
			WHERE b.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted`).Scan(&held); err != nil {
			t.Fatal(err)
		}
		return held
	}}
}

// wait waits until so many reads are held.
func (h *heldReads) wait(n int) {
	h.t.Helper()
	for deadline := time.Now().Add(4 * time.Second); ; runtime.Gosched() {
		held := h.count()
		if held == n {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%d reads are held, want %d", held, n)
		}
	}
}

// notifications runs the change and returns the payloads the database sends for it to the caches.
func notifications(t *testing.T, d *dbtest.Database, change func()) []string {
	t.Helper()
	conn := d.Super(t)
	if _, err := conn.Exec(ctx(t), `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	change()
	exec(t, d, `SELECT pg_notify('pandokos_cache', 'probe:end')`)
	var got []string
	for {
		n, err := conn.WaitForNotification(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if n.Payload == "probe:end" {
			return got
		}
		got = append(got, n.Payload)
	}
}

// tokenWorld is what a case of a held read changes.
type tokenWorld struct {
	d                               *dbtest.Database
	idp                             *fakeidp.Server
	organization                    organization.ID
	tenant                          tenant.ID
	issuer, organizationAccount     string // of the organization
	mapping, account                string // of the tenant
	platformIssuer, platformAccount string
	mapSubject                      func(t *testing.T) // maps the subject onto the account of the tenant
}

// A change that is committed and notified while a read of the token path runs: the caller that comes after the
// notification does not get the answer of that read, and no cache keeps it, be it an acceptance or a refusal.
func TestChangeDuringAReadOfTheTokenPath(t *testing.T) {
	t.Parallel()
	const (
		audience = "aud-held"
		tenants  = "tenant"
		ofOrg    = "organization"
		platform = "platform"
	)
	disableIssuer := func(t *testing.T, w *tokenWorld) {
		execInOrganization(t, w.d, w.organization, `UPDATE pandokos.organization_issuer SET enabled = false WHERE id = $1::uuid`, w.issuer)
	}
	disableAccount := func(t *testing.T, w *tokenWorld) {
		exec(t, w.d, `UPDATE pandokos.service_account SET state = 'disabled' WHERE id = $1::uuid`, w.account)
	}
	unmap := func(t *testing.T, w *tokenWorld) {
		execInTenant(t, w.d, w.tenant, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, w.mapping)
	}
	for name, c := range map[string]struct {
		subject         string // whose account the token is: tenants, ofOrg or platform
		function, table string // the read that is held
		without         string // what does not exist before the change: "issuer" or "mapping"
		change          func(t *testing.T, w *tokenWorld)
		tell            func(a *authn.Authenticator) // instead of what the database sends
		before, after   string                       // the reasons; "" is accepted
		unheld          bool                         // a caller that comes after the change does not come to the read that is held
	}{
		"an issuer that is registered": {subject: tenants, function: "issuer_resolve", without: "issuer",
			change: func(t *testing.T, w *tokenWorld) {
				w.issuer = newOrganizationIssuer(t, w.d, w.organization, w.idp, audience)
				w.mapSubject(t)
			}, before: authn.ReasonUnknownIssuer},
		"an issuer that is disabled": {subject: tenants, function: "organization_issuer_registration", change: disableIssuer,
			before: authn.ReasonSubjectNotMapped, after: authn.ReasonIssuerDisabled},
		"an issuer whose trust is narrowed": {subject: tenants, function: "organization_issuer_registration",
			change: func(t *testing.T, w *tokenWorld) {
				execInOrganization(t, w.d, w.organization, `UPDATE pandokos.organization_issuer SET required_claims = '{"env":"prod"}' WHERE id = $1::uuid`, w.issuer)
			}, after: authn.ReasonRequiredClaimMissing},
		"an identity that is mapped": {subject: tenants, function: "identity_lookup", without: "mapping",
			change: func(t *testing.T, w *tokenWorld) { w.mapSubject(t) }, before: authn.ReasonSubjectNotMapped},
		"an identity that is unmapped": {subject: tenants, table: "identity_mapping", change: unmap, unheld: true,
			after: authn.ReasonSubjectNotMapped},
		"an account that is disabled": {subject: tenants, table: "service_account", change: disableAccount,
			after: authn.ReasonServiceAccountDisabled},
		"a payload nobody knows": {subject: tenants, table: "service_account", change: disableAccount,
			tell: func(a *authn.Authenticator) { a.Invalidate("something-else") }, after: authn.ReasonServiceAccountDisabled},
		"a flush, the account": {subject: tenants, table: "service_account", change: disableAccount,
			tell: (*authn.Authenticator).Flush, after: authn.ReasonServiceAccountDisabled},
		"a flush, the issuer": {subject: tenants, function: "organization_issuer_registration", change: disableIssuer,
			tell: (*authn.Authenticator).Flush, before: authn.ReasonSubjectNotMapped, after: authn.ReasonIssuerDisabled},
		"an account of the organization that is disabled": {subject: ofOrg, table: "organization", // read after the account
			change: func(t *testing.T, w *tokenWorld) {
				exec(t, w.d, `UPDATE pandokos.organization_service_account SET state = 'disabled' WHERE id = $1::uuid`, w.organizationAccount)
			}, after: authn.ReasonServiceAccountDisabled},
		"an issuer of the platform that is disabled": {subject: platform, table: "platform_issuer",
			change: func(t *testing.T, w *tokenWorld) {
				exec(t, w.d, `UPDATE pandokos.platform_issuer SET enabled = false WHERE id = $1::uuid`, w.platformIssuer)
			}, before: authn.ReasonSubjectNotMapped, after: authn.ReasonIssuerDisabled},
		"an account of the platform that is disabled": {subject: platform, table: "platform_service_account",
			change: func(t *testing.T, w *tokenWorld) {
				exec(t, w.d, `UPDATE pandokos.platform_service_account SET state = 'disabled' WHERE id = $1::uuid`, w.platformAccount)
			}, after: authn.ReasonServiceAccountDisabled},
	} {
		for _, another := range []bool{true, false} {
			title := name
			if !another {
				title += ", nobody comes while the read runs"
			}
			t.Run(title, func(t *testing.T) {
				t.Parallel()
				d := dbtest.NewMigrated(t)
				f := newFixture(t, d, "acme")
				r := newTokenRig(t, d, time.Minute)
				w := &tokenWorld{d: d, idp: r.idp, organization: d.OrganizationOf(t, f.tenant), tenant: f.tenant, account: f.sa}
				w.mapSubject = func(t *testing.T) { w.mapping = mapSubject(t, d, f.tenant, w.issuer, "someone", f.sa) }
				a, role, aud := r.auth, "pandokos_gateway", audience
				if c.subject != tenants {
					a, role = adminTokenAuth(t, d, r.idp, r.clk, authn.KindToken), "pandokos_admin"
				}
				switch {
				case c.subject == platform:
					aud = "aud-platform"
					w.platformIssuer = newPlatformIssuer(t, d, r.idp, aud)
					w.platformAccount = d.SeedPlatformServiceAccount(t, "held-ops", "platform-auditor")
					mapPlatformSubject(t, d, w.platformIssuer, "someone", w.platformAccount)
				case c.without != "issuer":
					w.issuer = newOrganizationIssuer(t, d, w.organization, r.idp, aud)
					switch {
					case c.subject == ofOrg:
						w.organizationAccount = d.SeedOrganizationServiceAccount(t, w.organization, "held-ops", "organization-admin")
						d.SeedOrganizationIdentityMapping(t, w.organization, w.issuer, w.organizationAccount, "someone")
					case c.without != "mapping":
						w.mapSubject(t)
					}
				}
				token := r.token(t, "ES256", "someone", aud)
				reason := func(got authenticated) string {
					if got.err == nil {
						return ""
					}
					return failure(t, got.err).Reason
				}

				h := holdReads(t, d, c.function, c.table, role)
				before := authenticateAsync(ctx(t), a, token)
				h.wait(1)
				told := notifications(t, d, func() { c.change(t, w) })
				if c.tell != nil {
					c.tell(a)
				} else {
					if len(told) == 0 {
						t.Fatal("the database sent nothing for the change")
					}
					if c.subject != platform && slices.Contains(told, "issuers") {
						t.Errorf("the database told everybody of a change of one organization: %q", told)
					}
					for _, p := range told {
						a.Invalidate(p)
					}
				}
				var after chan authenticated
				if another {
					after = authenticateAsync(ctx(t), a, token)
					if c.unheld { // it ends while the other read still runs
						after <- <-after
					} else {
						h.wait(2)
					}
				}
				h.release()
				if got := reason(<-before); got != c.before {
					t.Errorf("the caller that came before the change: %q, want %q; the test proves nothing if its read saw it", got, c.before)
				}
				if another {
					if got := reason(<-after); got != c.after {
						t.Errorf("the caller that came after it: %q, want %q", got, c.after)
					}
				}
				p, err := a.Authenticate(ctx(t), token)
				if got := reason(authenticated{p, err}); got != c.after {
					t.Errorf("the cache: %q, want %q", got, c.after)
				}
			})
		}
	}
}

// Callers that present tokens of one issuer, or of one identity, at once, when nothing of it is cached, share the
// read and nothing else: each token is judged for itself.
func TestReadsOfTheTokenPathAreShared(t *testing.T) {
	t.Parallel()
	const callers = 20
	for name, c := range map[string]struct {
		function string
		waiting  func(a *authn.Authenticator) int
		expired  bool // an expired token waits for the read too
	}{
		"the registration": {"issuer_resolve", func(a *authn.Authenticator) int { n, _ := authn.WaitingForTokens(a); return n }, true},
		"the account":      {"identity_lookup", func(a *authn.Authenticator) int { _, n := authn.WaitingForTokens(a); return n }, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			f := newFixture(t, d, "acme")
			r := newTokenRig(t, d, time.Minute)
			mapSubject(t, d, f.tenant, newTenantIssuer(t, d, f.tenant, r.idp, "aud-shared"), "someone", f.sa)
			old := r.idp.Sign("ES256", r.idp.StandardAt(r.clk.now().Add(-time.Hour), "someone", "aud-shared", 10*time.Minute))

			h := holdReads(t, d, c.function, "", "")
			var good []chan authenticated
			for range callers {
				good = append(good, authenticateAsync(ctx(t), r.auth, r.token(t, "ES256", "someone", "aud-shared")))
			}
			want := callers
			var expired chan authenticated
			if c.expired {
				expired = authenticateAsync(ctx(t), r.auth, old)
				want++
			}
			for deadline := time.Now().Add(4 * time.Second); c.waiting(r.auth) != want; runtime.Gosched() {
				if time.Now().After(deadline) {
					t.Fatalf("%d callers wait for the read, want %d", c.waiting(r.auth), want)
				}
			}
			h.wait(1)
			h.release()
			for _, g := range good {
				if got := <-g; got.err != nil || got.p.TenantID != f.tenant || got.p.ID != f.sa {
					t.Errorf("%+v, %v", got.p, got.err)
				}
			}
			if c.expired {
				if got := <-expired; failure(t, got.err).Reason != authn.ReasonExpired {
					t.Errorf("the expired token: %v", got.err)
				}
			}
		})
	}
}

// TestIgnoredPayloadDuringAReadOfTheTokenPath: a notification that says nothing of what the token path keeps, arriving
// while it reads, leaves the result cached; one about the issuers does not. Without a lifetime nothing is cached.
func TestIgnoredPayloadDuringAReadOfTheTokenPath(t *testing.T) {
	for _, held := range []string{"issuer_resolve", "identity_lookup"} {
		for _, ttl := range []time.Duration{time.Minute, 0} {
			for _, payload := range []string{"catalog", "limits:x", "vault:x", "pseudonymization:x", "probe:x", "issuers"} {
				t.Run(fmt.Sprintf("%s, %s, %s", held, ttl, payload), func(t *testing.T) {
					t.Parallel()
					d := dbtest.NewMigrated(t)
					f := newFixture(t, d, "acme")
					r := newTokenRig(t, d, ttl)
					issuer := newTenantIssuer(t, d, f.tenant, r.idp, "aud-x")
					mapping := mapSubject(t, d, f.tenant, issuer, "someone", f.sa)
					token := r.token(t, "ES256", "someone", "aud-x")
					h := holdReads(t, d, held, "", "")
					first := authenticateAsync(ctx(t), r.auth, token)
					h.wait(1)
					r.auth.Invalidate(payload)
					h.release()
					if got := <-first; got.err != nil {
						t.Fatal(got.err)
					}
					// Nobody tells the authenticator of this change: only a cached result still accepts the token.
					if held == "issuer_resolve" {
						exec(t, d, "UPDATE pandokos.organization_issuer SET enabled = false WHERE id = $1::uuid", issuer)
					} else {
						exec(t, d, "DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid", mapping)
					}
					_, err := r.auth.Authenticate(ctx(t), token)
					if cached := ttl > 0 && payload != "issuers"; (err == nil) != cached {
						t.Errorf("the next call: %v; cached: %v", err, cached)
					}
				})
			}
		}
	}
}
