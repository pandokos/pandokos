package authn_test

import (
	"context"
	"crypto/x509"
	"errors"
	"os"
	osexec "os/exec"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestTokenBinding is T-1343: step 15 of the token path (section 5.5) for a tenant-bound and for a platform-level
// registration: each outcome with its reason and CertificateBound; the authorities of another registration are
// no help (TM-71); validity at the time of the request; every refusal is in the tenant's audit log with the
// registration and the subject and without anything of the certificate; an unmapped subject is refused before
// the binding is looked at; a key ignores the certificate.
func TestTokenBinding(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	for _, platform := range []bool{false, true} {
		name := map[bool]string{false: "tenant-bound registration", true: "platform-level registration"}[platform]
		t.Run(name, func(t *testing.T) {
			dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
				r := newTokenRig(t, d, 0)
				w := newBoundWorld(t, r, d, platform)
				ca, other := newAuthority(t), newAuthority(t)
				scope, rowScope := "organization", "organization"
				if platform {
					scope, rowScope = "platform", "platform"
				}

				// refused authenticates and checks the refusal: reason, the registration and the subject named,
				// the audit row, and nothing of the certificate anywhere in it.
				refused := func(t *testing.T, what, tok string, peer []*x509.Certificate, reason string, c *clientCert) {
					t.Helper()
					p, err := r.auth.AuthenticateOn(ctx(t), tok, peer)
					if err == nil {
						t.Errorf("%s: accepted (%+v), want %s", what, p, reason)
						return
					}
					fl := failed(t, what, err, reason)
					det := fl.Detail()
					if det.TenantID != w.f.tenant.String() || det.IssuerID == "" || det.IssuerScope != scope || det.Subject != "workload-1" {
						t.Errorf("%s: the failure does not name the tenant, the registration and the subject: %+v", what, det)
					}
					rows := audited(t, d, fl)
					if len(rows) != 1 {
						t.Fatalf("%s: %d audit rows", what, len(rows))
					}
					row := rows[0]
					if row.ResourceType != "token_issuer" || row.ResourceID != det.IssuerID || row.Outcome != "failure" || row.Detail["reason"] != reason ||
						row.Detail["subject"] != "workload-1" || row.Detail["issuer_scope"] != rowScope || row.Detail["listener"] != "inference" {
						t.Errorf("%s: the audit row: %+v", what, row)
					}
					if c != nil {
						for _, canary := range c.canaries() {
							if strings.Contains(row.Raw, canary) || strings.Contains(fl.Error(), canary) {
								t.Errorf("%s: the audit row or the error holds %q", what, canary)
							}
						}
					}
				}
				accepted := func(t *testing.T, what, tok string, peer []*x509.Certificate, wantBound bool) authz.Principal {
					t.Helper()
					p, err := r.auth.AuthenticateOn(ctx(t), tok, peer)
					if err != nil {
						t.Fatalf("%s: refused: %v", what, err)
					}
					if p.CertificateBound != wantBound || p.ID != w.f.sa || p.TenantID != w.f.tenant || p.Subject != "workload-1" {
						t.Errorf("%s: principal %+v (CertificateBound want %v)", what, p, wantBound)
					}
					return p
				}

				t.Run("an unbound token of a registration that does not require binding", func(t *testing.T) {
					aud, _ := w.reg(t, false, "")
					accepted(t, "no certificate", w.token(aud, "workload-1", nil), nil, false)
					c := issueClient(t, r.clk, ca)
					accepted(t, "a certificate on the connection that the token does not mention", w.token(aud, "workload-1", nil), c.peer(), false)
				})
				t.Run("an unbound token of a registration that requires binding", func(t *testing.T) {
					aud, _ := w.reg(t, true, bundleOf(ca))
					c := issueClient(t, r.clk, ca)
					refused(t, "no certificate", w.token(aud, "workload-1", nil), nil, authn.ReasonCertificateBindingRequired, &c)
					refused(t, "a good certificate on the connection", w.token(aud, "workload-1", nil), c.peer(), authn.ReasonCertificateBindingRequired, &c)
				})
				t.Run("a token with cnf and no x5t#S256 is unbound", func(t *testing.T) {
					aud, _ := w.reg(t, true, bundleOf(ca))
					c := r.idp.StandardAt(r.clk.now(), "workload-1", aud, 10*time.Minute).With("cnf", map[string]any{"jkt": "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"})
					if platform {
						c = c.With("org", "org-"+aud)
					}
					refused(t, "a jkt-only cnf under the flag", r.idp.Sign("ES256", c), nil, authn.ReasonCertificateBindingRequired, nil)
					aud2, _ := w.reg(t, false, "")
					c2 := r.idp.StandardAt(r.clk.now(), "workload-1", aud2, 10*time.Minute).With("cnf", map[string]any{"jkt": "x"})
					if platform {
						c2 = c2.With("org", "org-"+aud2)
					}
					accepted(t, "a jkt-only cnf without the flag", r.idp.Sign("ES256", c2), nil, false)
				})
				t.Run("a malformed cnf is refused as malformed", func(t *testing.T) {
					aud, _ := w.reg(t, false, "")
					c := r.idp.StandardAt(r.clk.now(), "workload-1", aud, 10*time.Minute).With("cnf", map[string]any{"x5t#S256": "too-short"})
					if platform {
						c = c.With("org", "org-"+aud)
					}
					_, err := r.auth.AuthenticateOn(ctx(t), r.idp.Sign("ES256", c), nil)
					_ = failed(t, "a malformed thumbprint", err, authn.ReasonMalformed)
				})

				t.Run("a bound token", func(t *testing.T) {
					good := issueClient(t, r.clk, ca)
					sibling := issueClient(t, r.clk, ca)
					stranger := issueClient(t, r.clk, other)
					now := r.clk.now()
					expired := issueClient(t, r.clk, ca, testcert.WithValidity(now.Add(-2*time.Hour), now.Add(-time.Hour)))
					notYet := issueClient(t, r.clk, ca, testcert.WithValidity(now.Add(time.Hour), now.Add(2*time.Hour)))
					strangerExpired := issueClient(t, r.clk, other, testcert.WithValidity(now.Add(-2*time.Hour), now.Add(-time.Hour)))
					noClientUsage := issueClient(t, r.clk, ca, testcert.WithoutClientAuth())

					aud, _ := w.reg(t, false, bundleOf(ca))
					accepted(t, "the right certificate", w.token(aud, "workload-1", &good), good.peer(), true)
					refused(t, "no certificate", w.token(aud, "workload-1", &good), nil, authn.ReasonCertificateMissing, &good)
					refused(t, "an empty peer list", w.token(aud, "workload-1", &good), []*x509.Certificate{}, authn.ReasonCertificateMissing, &good)
					refused(t, "another certificate of the same authority", w.token(aud, "workload-1", &good), sibling.peer(), authn.ReasonCertificateMismatch, &sibling)
					refused(t, "the certificate of another authority", w.token(aud, "workload-1", &good), stranger.peer(), authn.ReasonCertificateMismatch, &stranger)
					refused(t, "a certificate of another authority that the token is bound to", w.token(aud, "workload-1", &stranger), stranger.peer(), authn.ReasonCertificateUntrusted, &stranger)
					refused(t, "an expired certificate", w.token(aud, "workload-1", &expired), expired.peer(), authn.ReasonCertificateExpired, &expired)
					refused(t, "a certificate not yet valid", w.token(aud, "workload-1", &notYet), notYet.peer(), authn.ReasonCertificateExpired, &notYet)
					refused(t, "validity is checked before the authority", w.token(aud, "workload-1", &strangerExpired), strangerExpired.peer(), authn.ReasonCertificateExpired, &strangerExpired)
					refused(t, "a certificate for servers only", w.token(aud, "workload-1", &noClientUsage), noClientUsage.peer(), authn.ReasonCertificateUntrusted, &noClientUsage)
					// the thumbprint is of the leaf alone: the chain behind it does not change the outcome
					accepted(t, "the leaf with an unrelated certificate behind it", w.token(aud, "workload-1", &good), good.peer(stranger.leaf), true)
				})
				t.Run("the intermediate comes with the leaf", func(t *testing.T) {
					inter, err := ca.IssueIntermediateAt(r.clk.now())
					if err != nil {
						t.Fatal(err)
					}
					c := issueClient(t, r.clk, inter)
					interPEM := parseClient(t, inter.CertPEM())
					aud, _ := w.reg(t, false, bundleOf(ca))
					accepted(t, "the chain sent", w.token(aud, "workload-1", &c), c.peer(interPEM.leaf), true)
					refused(t, "the intermediate missing", w.token(aud, "workload-1", &c), c.peer(), authn.ReasonCertificateUntrusted, &c)
					aud2, _ := w.reg(t, false, bundleOf(inter))
					accepted(t, "the intermediate registered", w.token(aud2, "workload-1", &c), c.peer(), true)
				})
				t.Run("a registration with no authority trusts nothing", func(t *testing.T) {
					aud, _ := w.reg(t, false, "")
					c := issueClient(t, r.clk, ca)
					refused(t, "a bound token", w.token(aud, "workload-1", &c), c.peer(), authn.ReasonCertificateUntrusted, &c)
				})
				t.Run("the authorities of another registration are no help (TM-71)", func(t *testing.T) {
					audA, _ := w.reg(t, false, bundleOf(ca))
					audB, _ := w.reg(t, false, bundleOf(other))
					forB := issueClient(t, r.clk, other)
					accepted(t, "B's own authority on B", w.token(audB, "workload-1", &forB), forB.peer(), true)
					refused(t, "B's authority on A: a matching certificate", w.token(audA, "workload-1", &forB), forB.peer(), authn.ReasonCertificateUntrusted, &forB)
					// a tenant of another kind registering the same authority does not change that either
					forA := issueClient(t, r.clk, ca)
					refused(t, "A's authority on B", w.token(audB, "workload-1", &forA), forA.peer(), authn.ReasonCertificateUntrusted, &forA)
				})
				t.Run("two authorities during a rotation", func(t *testing.T) {
					aud, _ := w.reg(t, true, bundleOf(ca, other))
					a, b := issueClient(t, r.clk, ca), issueClient(t, r.clk, other)
					accepted(t, "the first", w.token(aud, "workload-1", &a), a.peer(), true)
					accepted(t, "the second", w.token(aud, "workload-1", &b), b.peer(), true)
				})
				t.Run("a bound token is verified whether or not the flag is set", func(t *testing.T) {
					for _, flag := range []bool{false, true} {
						aud, _ := w.reg(t, flag, bundleOf(ca))
						c := issueClient(t, r.clk, ca)
						accepted(t, "flag "+map[bool]string{false: "off", true: "on"}[flag], w.token(aud, "workload-1", &c), c.peer(), true)
						refused(t, "flag "+map[bool]string{false: "off", true: "on"}[flag]+", no certificate", w.token(aud, "workload-1", &c), nil, authn.ReasonCertificateMissing, &c)
					}
				})
				t.Run("an unmapped subject with a wrong certificate is subject_not_mapped", func(t *testing.T) {
					aud, _ := w.reg(t, true, bundleOf(ca))
					c := issueClient(t, r.clk, other)
					_, err := r.auth.AuthenticateOn(ctx(t), w.token(aud, "stranger", &c), c.peer())
					_ = failed(t, "an unmapped subject", err, "subject_not_mapped")
					_, err = r.auth.AuthenticateOn(ctx(t), w.token(aud, "stranger", nil), nil)
					_ = failed(t, "an unmapped subject without a token binding", err, "subject_not_mapped")
				})
				t.Run("a disabled service account is refused before the binding", func(t *testing.T) {
					g := newFixture(t, d, "bind-disabled-"+scope)
					var aud string
					if platform {
						aud = "pandokos-bind-disabled"
						iss := newPlatformIssuer(t, d, r.idp, aud, "org", map[tenant.ID]string{g.tenant: "org-" + aud})
						mapSubject(t, d, g.tenant, iss, true, "workload-1", g.sa)
						setBinding(t, d, true, iss, true, bundleOf(ca))
					} else {
						aud = "pandokos-bind-disabled"
						iss := newTrustedIssuer(t, d, g.tenant, r.idp, aud)
						mapSubject(t, d, g.tenant, iss, false, "workload-1", g.sa)
						setBinding(t, d, false, iss, true, bundleOf(ca))
					}
					g.exec(t, "UPDATE pandokos.service_account SET state = 'disabled' WHERE id = $1::uuid", g.sa)
					c := r.idp.StandardAt(r.clk.now(), "workload-1", aud, 10*time.Minute)
					if platform {
						c = c.With("org", "org-"+aud)
					}
					_, err := r.auth.AuthenticateOn(ctx(t), r.idp.Sign("ES256", c), nil)
					_ = failed(t, "disabled, unbound under the flag", err, authn.ReasonServiceAccountDisabled)
				})
				t.Run("validity at the time of the request on a kept connection", func(t *testing.T) {
					aud, _ := w.reg(t, false, bundleOf(ca))
					c := issueClient(t, r.clk, ca) // valid for an hour
					peer := c.peer()
					accepted(t, "now", w.token(aud, "workload-1", &c), peer, true)
					r.clk.advance(30 * time.Minute)
					accepted(t, "half an hour later, a new token on the same connection", w.token(aud, "workload-1", &c), peer, true)
					r.clk.advance(45 * time.Minute)
					refused(t, "after NotAfter, a new token on the same connection", w.token(aud, "workload-1", &c), peer, authn.ReasonCertificateExpired, &c)
					r.clk.advance(-75 * time.Minute)
				})
				t.Run("a key with any certificate authenticates as without", func(t *testing.T) {
					key, keyID := w.f.key(t, nil, nil, "")
					c := issueClient(t, r.clk, other)
					without, err := r.auth.AuthenticateOn(ctx(t), key, nil)
					if err != nil {
						t.Fatal(err)
					}
					with, err := r.auth.AuthenticateOn(ctx(t), key, c.peer())
					if err != nil {
						t.Fatalf("a key with a certificate on the connection: %v", err)
					}
					if with.CertificateBound || without.CertificateBound || with.KeyID != keyID || with.ID != without.ID || with.TenantID != without.TenantID {
						t.Errorf("with %+v, without %+v", with, without)
					}
					// and a bad key stays bad, with or without a certificate
					_, err = r.auth.AuthenticateOn(ctx(t), strings.Replace(key, key[len(key)-3:], "AAA", 1), c.peer())
					if err == nil {
						t.Error("a bad key was accepted with a certificate")
					}
				})
				t.Run("the outcome is counted: bound or not", func(t *testing.T) {
					aud, _ := w.reg(t, false, bundleOf(ca))
					c := issueClient(t, r.clk, ca)
					bound := authn.Attempt{Kind: "token", Result: "ok", Binding: "certificate"}
					none := authn.Attempt{Kind: "token", Result: "ok", Binding: "none"}
					b0, n0 := r.auth.Stats().Attempts[bound], r.auth.Stats().Attempts[none]
					accepted(t, "bound", w.token(aud, "workload-1", &c), c.peer(), true)
					accepted(t, "unbound", w.token(aud, "workload-1", nil), nil, false)
					if got := r.auth.Stats().Attempts[bound] - b0; got != 1 {
						t.Errorf("bound attempts: +%d, want +1: %v", got, r.auth.Stats().Attempts)
					}
					if got := r.auth.Stats().Attempts[none] - n0; got != 1 {
						t.Errorf("unbound attempts: +%d, want +1: %v", got, r.auth.Stats().Attempts)
					}
					if got := r.auth.Stats().Attempts[authn.Attempt{Kind: "token", Result: "ok"}]; got != 0 {
						t.Errorf("an accepted token counted without its binding: %v", r.auth.Stats().Attempts)
					}
					refusedBefore := r.auth.Stats().Attempts[authn.Attempt{Kind: "token", Result: "failed", Reason: authn.ReasonCertificateMissing}]
					_, _ = r.auth.AuthenticateOn(ctx(t), w.token(aud, "workload-1", &c), nil)
					if r.auth.Stats().Attempts[authn.Attempt{Kind: "token", Result: "failed", Reason: authn.ReasonCertificateMissing}] != refusedBefore+1 {
						t.Errorf("a refusal is counted with its reason and no binding: %v", r.auth.Stats().Attempts)
					}
				})
			})
		})
	}
}

// TestBindingIsNotCached is part of T-1343: the principal cache holds what a token's subject maps to, never the
// outcome of the binding, so a second request on a connection without the certificate is refused although the
// first, with it, was accepted and cached.
func TestBindingIsNotCached(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	d := dbtest.NewMigrated(t)
	r := newTokenRig(t, d, time.Minute)
	ca := newAuthority(t)
	for _, platform := range []bool{false, true} {
		w := newBoundWorld(t, r, d, platform)
		aud, _ := w.reg(t, false, bundleOf(ca))
		c := issueClient(t, r.clk, ca)
		tok := w.token(aud, "workload-1", &c)
		for i := 0; i < 2; i++ {
			if p, err := r.auth.AuthenticateOn(ctx(t), tok, c.peer()); err != nil || !p.CertificateBound {
				t.Fatalf("platform=%v request %d: %+v %v", platform, i, p, err)
			}
		}
		_, err := r.auth.AuthenticateOn(ctx(t), tok, nil)
		_ = failed(t, "the same token without the certificate, cache warm", err, authn.ReasonCertificateMissing)
		other := issueClient(t, r.clk, ca)
		_, err = r.auth.AuthenticateOn(ctx(t), tok, other.peer())
		_ = failed(t, "the same token with another certificate, cache warm", err, authn.ReasonCertificateMismatch)
	}
}

// TestNoSystemTrustFallback is the part of T-1342 about TM-84: a registration with no authority refuses a bound
// token before crypto/x509 is called, so that no public or system authority is ever implied. The test runs a
// child process whose system trust store (SSL_CERT_FILE) holds the test authority; it first shows that
// crypto/x509 would accept the certificate with no pool of its own, then that the registration refuses it.
func TestNoSystemTrustFallback(t *testing.T) {
	if os.Getenv("PANDOKOS_TEST_SYSTEM_TRUST_CHILD") == "1" {
		systemTrustChild(t)
		return
	}
	dbtest.Need0020(t)
	ca := newAuthority(t)
	file := t.TempDir() + "/system-roots.pem"
	if err := os.WriteFile(file, ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueClient(nil, []string{"workload.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/leaf.pem", certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = keyPEM
	cmd := osexec.Command(os.Args[0], "-test.run=^TestNoSystemTrustFallback$", "-test.v")
	cmd.Env = append(os.Environ(), "PANDOKOS_TEST_SYSTEM_TRUST_CHILD=1", "SSL_CERT_FILE="+file, "SSL_CERT_DIR=/nonexistent", "PANDOKOS_TEST_LEAF_FILE="+dir+"/leaf.pem")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: TestNoSystemTrustFallback") {
		t.Fatalf("the child did not run the case:\n%s", out)
	}
}

func systemTrustChild(t *testing.T) {
	dbtest.Need0020(t)
	leafPEM, err := os.ReadFile(os.Getenv("PANDOKOS_TEST_LEAF_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	c := parseClient(t, leafPEM)
	// The control: the system store of this process holds the authority, so a verification with no pool of its
	// own succeeds. If it did not, the case below would prove nothing.
	if _, err := c.leaf.Verify(verifyOptionsSystem()); err != nil {
		t.Fatalf("the control: the system store does not trust the test authority: %v", err)
	}
	d := dbtest.NewMigrated(t)
	r := newTokenRig(t, d, 0)
	for _, platform := range []bool{false, true} {
		w := newBoundWorld(t, r, d, platform)
		aud, _ := w.reg(t, false, "")
		_, err := r.auth.AuthenticateOn(ctx(t), w.token(aud, "workload-1", &c), c.peer())
		_ = failed(t, "a registration with no authority", err, authn.ReasonCertificateUntrusted)
		aud2, _ := w.reg(t, true, bundleOf(newAuthority(t)))
		_, err = r.auth.AuthenticateOn(ctx(t), w.token(aud2, "workload-1", &c), c.peer())
		_ = failed(t, "a registration with another authority, the system trusts this one", err, authn.ReasonCertificateUntrusted)
	}
}

// TestBindingFollowsTheRegistration is T-1344: the flag, the authorities, and their removal take effect at once
// after the notification, and within the cache lifetime without it; a stored bundle that does not parse is
// unavailable, never accepted.
func TestBindingFollowsTheRegistration(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	for _, platform := range []bool{false, true} {
		name := map[bool]string{false: "tenant-bound", true: "platform-level"}[platform]
		t.Run(name, func(t *testing.T) {
			d := dbtest.NewMigrated(t)
			logs := &testutil.LogBuffer{}
			r := newTokenRig(t, d, time.Minute)
			w := newBoundWorld(t, r, d, platform)
			l, err := store.NewListener(store.ListenerOptions{
				Conn: d.ConnOptions("gateway"), Role: store.RoleGateway, Logger: newLogger(logs),
				OnNotify: func(p string) { r.auth.Invalidate(p) }, OnReset: r.auth.Flush,
			})
			if err != nil {
				t.Fatal(err)
			}
			lctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { l.Run(lctx); close(done) }()
			t.Cleanup(func() { cancel(); <-done })
			testutil.Eventually(t, 10*time.Second, "the cache listener to connect", func() bool {
				return strings.Contains(logs.String(), `"msg":"cache listener connected"`)
			})
			ca, other := newAuthority(t), newAuthority(t)
			c, o := issueClient(t, r.clk, ca), issueClient(t, r.clk, other)

			try := func(_ string, tok string, peer []*x509.Certificate) error {
				_, err := r.auth.AuthenticateOn(ctx(t), tok, peer)
				return err
			}
			reason := func(err error) string {
				var f *authn.Failure
				if errors.As(err, &f) {
					return f.Reason
				}
				return ""
			}
			// untilRefused polls for the reason within the bound of a notification.
			untilReason := func(what string, tok string, peer []*x509.Certificate, want string) {
				t.Helper()
				testutil.Eventually(t, 3*time.Second, what, func() bool {
					err := try("", tok, peer)
					return reason(err) == want
				})
			}
			untilAccepted := func(what string, tok string, peer []*x509.Certificate) {
				t.Helper()
				testutil.Eventually(t, 3*time.Second, what, func() bool { return try("", tok, peer) == nil })
			}

			t.Run("the flag, with the notification", func(t *testing.T) {
				aud, id := w.reg(t, false, bundleOf(ca))
				plain := w.token(aud, "workload-1", nil)
				if err := try(aud, plain, nil); err != nil {
					t.Fatalf("unbound token, flag off: %v", err)
				}
				setBinding(t, d, platform, id, true, bundleOf(ca))
				untilReason("the flag to be seen", plain, nil, authn.ReasonCertificateBindingRequired)
				setBinding(t, d, platform, id, false, bundleOf(ca))
				untilAccepted("the flag to be cleared", plain, nil)
			})
			t.Run("an authority removed", func(t *testing.T) {
				aud, id := w.reg(t, false, bundleOf(ca))
				tok := w.token(aud, "workload-1", &c)
				if err := try(aud, tok, c.peer()); err != nil {
					t.Fatalf("before: %v", err)
				}
				setBinding(t, d, platform, id, false, "")
				untilReason("the removal of the authority", tok, c.peer(), authn.ReasonCertificateUntrusted)
			})
			t.Run("an authority replaced", func(t *testing.T) {
				aud, id := w.reg(t, false, bundleOf(ca))
				tok, tokO := w.token(aud, "workload-1", &c), w.token(aud, "workload-1", &o)
				if err := try(aud, tok, c.peer()); err != nil {
					t.Fatalf("before: %v", err)
				}
				if reason(try(aud, tokO, o.peer())) != authn.ReasonCertificateUntrusted {
					t.Fatal("the other authority was trusted before it was registered")
				}
				setBinding(t, d, platform, id, false, bundleOf(other))
				untilReason("the old authority to go", tok, c.peer(), authn.ReasonCertificateUntrusted)
				untilAccepted("the new authority to count", tokO, o.peer())
			})
			t.Run("without the notification, within the cache lifetime", func(t *testing.T) {
				aud, id := w.reg(t, false, bundleOf(ca))
				tok := w.token(aud, "workload-1", &c)
				if err := try(aud, tok, c.peer()); err != nil {
					t.Fatalf("before: %v", err)
				}
				// the listener is not told: stop it by cancelling, then change the row
				cancel()
				<-done
				// The notification of the registration may have dropped the entry before the listener stopped:
				// fill the cache again now that nothing can drop it.
				if err := try(aud, tok, c.peer()); err != nil {
					t.Fatalf("before, the listener stopped: %v", err)
				}
				setBinding(t, d, platform, id, false, "")
				if err := try(aud, tok, c.peer()); err != nil {
					t.Fatalf("the cache was dropped without a notification: %v", err)
				}
				r.clk.advance(2 * time.Minute) // past cache.principal_ttl (the rig's one minute)
				tok2 := w.token(aud, "workload-1", &c)
				if got := reason(try(aud, tok2, c.peer())); got != authn.ReasonCertificateUntrusted {
					t.Errorf("after the cache lifetime: reason %q, want %s", got, authn.ReasonCertificateUntrusted)
				}
			})
		})
	}

	t.Run("a stored bundle that does not parse is unavailable", func(t *testing.T) {
		d := dbtest.NewMigrated(t)
		r := newTokenRig(t, d, 0)
		for _, platform := range []bool{false, true} {
			w := newBoundWorld(t, r, d, platform)
			// It satisfies the column's shape and is not a certificate: it cannot be written through the API.
			aud, _ := w.reg(t, false, "----"+"-BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n")
			c := issueClient(t, r.clk, newAuthority(t))
			for what, tok := range map[string]string{"a bound token": w.token(aud, "workload-1", &c), "an unbound token": w.token(aud, "workload-1", nil)} {
				p, err := r.auth.AuthenticateOn(ctx(t), tok, c.peer())
				if err == nil {
					t.Errorf("platform=%v %s: accepted (%+v)", platform, what, p)
					continue
				}
				if !errors.Is(err, authz.ErrUnavailable) || errors.Is(err, authz.ErrUnauthenticated) {
					t.Errorf("platform=%v %s: %v, want authz.ErrUnavailable", platform, what, err)
				}
			}
		}
	})
}

// TestBoundTokenWithoutConnection is T-1345: Authenticate, the path of the administration listener, has no
// client certificate: a bound token is certificate_missing, an unbound token of a registration that requires
// binding is certificate_binding_required, an unbound token of another registration passes.
func TestBoundTokenWithoutConnection(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	d := dbtest.NewMigrated(t)
	r := newTokenRig(t, d, 0)
	ca := newAuthority(t)
	c := issueClient(t, r.clk, ca)
	admin := d.Open(t, store.RoleAdmin)
	auth, err := authn.New(authn.Options{
		DB: admin, Logger: newLogger(&testutil.LogBuffer{}), Kinds: []authn.Kind{authn.KindTenant, authn.KindPlatform, authn.KindToken}, Now: r.clk.now,
		Tokens: authn.TokenOptions{Keys: r.keys, MaxBytes: 8192, ClockSkew: 60 * time.Second, MaxLifetime: 24 * time.Hour},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []bool{false, true} {
		w := newBoundWorld(t, r, d, platform)
		audReq, _ := w.reg(t, true, bundleOf(ca))
		audOpen, _ := w.reg(t, false, bundleOf(ca))

		_, err := auth.Authenticate(ctx(t), w.token(audReq, "workload-1", &c))
		_ = failed(t, "a bound token of a registration that requires binding", err, authn.ReasonCertificateMissing)
		_, err = auth.Authenticate(ctx(t), w.token(audOpen, "workload-1", &c))
		_ = failed(t, "a bound token of a registration that does not", err, authn.ReasonCertificateMissing)
		_, err = auth.Authenticate(ctx(t), w.token(audReq, "workload-1", nil))
		_ = failed(t, "an unbound token of a registration that requires binding", err, authn.ReasonCertificateBindingRequired)
		p, err := auth.Authenticate(ctx(t), w.token(audOpen, "workload-1", nil))
		if err != nil || p.CertificateBound || p.ID != w.f.sa {
			t.Errorf("an unbound token of another registration: %+v %v", p, err)
		}
		// the same through AuthenticateOn with no peer
		_, err = auth.AuthenticateOn(ctx(t), w.token(audOpen, "workload-1", &c), nil)
		_ = failed(t, "AuthenticateOn with no peer", err, authn.ReasonCertificateMissing)
	}
}

func verifyOptionsSystem() x509.VerifyOptions {
	return x509.VerifyOptions{KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
}
