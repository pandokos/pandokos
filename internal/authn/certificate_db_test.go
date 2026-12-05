package authn_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/authn"
	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
)

// TestCertificateAuthentication is T-1321: the path of section 5.10 step by step with each reason, the
// state of the scope, the mapping, the account and the tenant, the expiry at the time of the request, the
// longest lifetime, the audit function the gateway records a refusal with, and the caches with their
// invalidation.
func TestCertificateAuthentication(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	d := dbtest.NewMigrated(t)
	f := newFixture(t, d, "certs")
	other := newFixture(t, d, "certs-other")
	ca := newCA(t)
	const prefix = "spiffe://corp.test/ns/pay/"
	scope := newScope(t, d, f.tenant, "uri", prefix)
	mapping := newMapping(t, d, f.tenant, scope, prefix+"batch", f.sa)
	gw := d.Open(t, store.RoleGateway)
	clk := newStepClock()
	auth, _ := certAuth(t, gw, func(o *authn.Options) { o.Now = clk.now })

	t.Run("the principal is the service account's, with the mapping's ID where a key's ID would be", func(t *testing.T) {
		p, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil))
		if err != nil {
			t.Fatal(err)
		}
		if p.Kind != authz.KindServiceAccount || p.ID != f.sa || p.Name != "bot" || p.KeyID != mapping || p.TenantID != f.tenant ||
			p.TenantName != "certs" || p.TenantState != tenant.StateActive || p.Bootstrap || strings.Join(p.Roles, ",") != "inference,tenant-admin" {
			t.Errorf("principal %+v", p)
		}
		if p.Scopes != nil || p.Models != nil || p.CredentialID != "" {
			t.Errorf("a certificate principal has no scopes, models or pinned credential: %+v", p)
		}
		if authz.Decide(p, authz.ModelInvoke, authz.Target{TenantID: p.TenantID}) != authz.Allow {
			t.Error("the principal may not invoke a model")
		}
		if st := auth.Stats().Attempts[authn.Attempt{Kind: "certificate", Result: "ok"}]; st != 1 {
			t.Errorf("attempts of kind certificate: %v", auth.Stats().Attempts)
		}
	})

	t.Run("the common name is ignored, the identity decides", func(t *testing.T) {
		if _, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithCommonName("someone-else"))); err != nil {
			t.Errorf("another common name: %v", err)
		}
		_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, nil, nil, testcert.WithCommonName(prefix+"batch")))
		_ = failed(t, "a common name and no name", err, authn.ReasonNoIdentity)
	})

	t.Run("refusals before a tenant is known name no tenant", func(t *testing.T) {
		before := len(d.FailureRows(t, f.tenant))
		for name, c := range map[string]struct {
			uris, dns []string
			reason    string
		}{
			"two URIs":                           {[]string{prefix + "a", prefix + "b"}, nil, authn.ReasonAmbiguousIdentity},
			"a URI with a port":                  {[]string{"spiffe://corp.test:8443/ns/pay/batch"}, nil, authn.ReasonIdentityNotAcceptable},
			"no name":                            {nil, nil, authn.ReasonNoIdentity},
			"outside every scope":                {[]string{"spiffe://elsewhere.test/ns/pay/batch"}, nil, authn.ReasonScopeUnknown},
			"a DNS name outside every scope":     {nil, []string{"svc.elsewhere.test"}, authn.ReasonScopeUnknown},
			"the prefix without its final slash": {[]string{"spiffe://corp.test/ns/pay"}, nil, authn.ReasonScopeUnknown},
		} {
			_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, c.uris, c.dns))
			fl := failed(t, name, err, c.reason)
			if !fl.TenantID.IsZero() {
				t.Errorf("%s: the failure names tenant %v", name, fl.TenantID)
			}
		}
		if after := len(d.FailureRows(t, f.tenant)); after != before {
			t.Errorf("a refusal before the tenant is known wrote %d audit rows", after-before)
		}
	})

	t.Run("validity is checked at every request", func(t *testing.T) {
		now := time.Now()
		for name, c := range map[string]struct{ from, to time.Time }{
			"expired":   {now.Add(-2 * time.Hour), now.Add(-time.Hour)},
			"not yet":   {now.Add(time.Hour), now.Add(2 * time.Hour)},
			"just over": {now.Add(-2 * time.Hour), now.Add(-time.Second)},
		} {
			_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithValidity(c.from, c.to)))
			fl := failed(t, name, err, authn.ReasonCertificateExpired)
			if !fl.TenantID.IsZero() {
				t.Errorf("%s: names a tenant before anything was looked up", name)
			}
		}
		// A connection kept open past NotAfter stops authenticating, even with a warm cache.
		cached, _ := certAuth(t, gw, func(o *authn.Options) { o.Now = clk.now; o.CacheTTL = 3 * time.Hour })
		lf := leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithValidity(now.Add(-time.Minute), now.Add(time.Hour)))
		for i := 0; i < 2; i++ {
			if _, err := cached.AuthenticateCertificate(ctx(t), lf); err != nil {
				t.Fatalf("request %d: %v", i, err)
			}
		}
		clk.advance(90 * time.Minute)
		_, err := cached.AuthenticateCertificate(ctx(t), lf)
		_ = failed(t, "past NotAfter with a warm cache", err, authn.ReasonCertificateExpired)
		clk.advance(-90 * time.Minute)
	})

	t.Run("the maximum lifetime", func(t *testing.T) {
		limited, _ := certAuth(t, gw, func(o *authn.Options) { o.Now = clk.now; o.CertificateMaxLifetime = 30 * time.Minute })
		now := time.Now()
		_, err := limited.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithValidity(now.Add(-time.Minute), now.Add(2*time.Hour))))
		_ = failed(t, "a two hour certificate", err, authn.ReasonLifetimeTooLong)
		if _, err := limited.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithValidity(now.Add(-time.Minute), now.Add(20*time.Minute)))); err != nil {
			t.Errorf("a twenty minute certificate: %v", err)
		}
		// Off by default: the certificate of two hours passes the authenticator with no bound.
		if _, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil, testcert.WithValidity(now.Add(-time.Minute), now.Add(2*time.Hour)))); err != nil {
			t.Errorf("no bound: %v", err)
		}
	})

	t.Run("the kind is not accepted without the authorities", func(t *testing.T) {
		keysOnly, _ := newAuth(t, gw, 0, authn.KindTenant)
		_, err := keysOnly.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "batch"}, nil))
		_ = failed(t, "kind not accepted", err, authn.ReasonKindNotAccepted)
	})

	t.Run("failures from the mapping on name the tenant and the audit function records them", func(t *testing.T) {
		_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{prefix + "stranger"}, nil))
		fl := failed(t, "an identity in the scope with no mapping", err, authn.ReasonIdentityNotMapped)
		if fl.TenantID != f.tenant {
			t.Errorf("the failure names %v, want %v", fl.TenantID, f.tenant)
		}
		// The gateway records it with record_certificate_auth_failure in the tenant's session.
		const reqID = "0123456789abcdef0123456789abcdef"
		record := func(scopeID, reason, identity, request string) error {
			return gw.WithTenant(ctx(t), f.tenant, func(c context.Context, tx store.Tx) error {
				_, err := tx.Exec(c, "SELECT pandokos.record_certificate_auth_failure($1::uuid, $2, $3, $4)", scopeID, reason, identity, request)
				return err
			})
		}
		if err := record(scope, authn.ReasonIdentityNotMapped, prefix+"stranger", reqID); err != nil {
			t.Fatalf("record: %v", err)
		}
		rows := d.FailureRows(t, f.tenant)
		if len(rows) != 1 {
			t.Fatalf("%d failure rows, want 1", len(rows))
		}
		r := rows[0]
		if r.ResourceType != "certificate_scope" || r.ResourceID != scope || r.Outcome != "failure" || r.ActorType != "anonymous" || r.RequestID != reqID ||
			r.Detail["reason"] != authn.ReasonIdentityNotMapped || r.Detail["listener"] != "inference" || r.Detail["identity"] != prefix+"stranger" {
			t.Errorf("the row: %+v", r)
		}
		if rows := d.FailureRows(t, other.tenant); len(rows) != 0 {
			t.Errorf("another tenant has %d failure rows", len(rows))
		}
		for name, args := range map[string][4]string{
			"a bad reason":             {scope, "Not A Reason", prefix, reqID},
			"a bad request ID":         {scope, "x", prefix, "nope"},
			"an identity with a space": {scope, "x", "spiffe://a b", reqID},
			"no scope":                 {"", "x", prefix, reqID},
			"a long identity":          {scope, "x", "spiffe://" + strings.Repeat("a", 2100), reqID},
		} {
			if err := record(args[0], args[1], args[2], args[3]); err == nil {
				t.Errorf("%s was accepted", name)
			}
		}
		// A scope of another tenant is no excuse to write in this tenant's log under its name: the function
		// writes in the tenant of the session, so the other tenant's log gains nothing.
		if len(d.FailureRows(t, other.tenant)) != 0 {
			t.Error("a row appeared in another tenant's log")
		}
	})

	t.Run("the service account and the tenant", func(t *testing.T) {
		g := newFixture(t, d, "certs-account")
		s := newScope(t, d, g.tenant, "dns", ".account.test")
		m := newMapping(t, d, g.tenant, s, "w.account.test", g.sa)
		_ = m
		call := func() (authz.Principal, error) {
			return auth.AuthenticateCertificate(ctx(t), leaf(t, ca, nil, []string{"w.account.test"}))
		}
		if _, err := call(); err != nil {
			t.Fatalf("baseline: %v", err)
		}
		g.exec(t, "UPDATE pandokos.service_account SET state = 'disabled' WHERE id = $1::uuid", g.sa)
		_, err := call()
		if fl := failed(t, "a disabled account", err, authn.ReasonServiceAccountDisabled); fl.TenantID != g.tenant {
			t.Errorf("tenant %v", fl.TenantID)
		}
		g.exec(t, "UPDATE pandokos.service_account SET state = 'active', valid_from = now() + interval '1 hour' WHERE id = $1::uuid", g.sa)
		_, err = call()
		_ = failed(t, "not valid yet", err, authn.ReasonServiceAccountNotValid)
		g.exec(t, "UPDATE pandokos.service_account SET valid_from = NULL, valid_until = now() - interval '1 hour' WHERE id = $1::uuid", g.sa)
		_, err = call()
		_ = failed(t, "not valid any more", err, authn.ReasonServiceAccountNotValid)
		g.exec(t, "UPDATE pandokos.service_account SET valid_until = NULL WHERE id = $1::uuid", g.sa)
		// A suspended tenant authenticates and is refused by the decision, as a key's principal is.
		g.exec(t, "UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid", g.tenant.String())
		p, err := call()
		if err != nil {
			t.Fatalf("a suspended tenant: %v", err)
		}
		if p.TenantState != tenant.StateSuspended || authz.Decide(p, authz.ModelInvoke, authz.Target{TenantID: p.TenantID}) != authz.DenyTenantState {
			t.Errorf("state %v, decision %v", p.TenantState, authz.Decide(p, authz.ModelInvoke, authz.Target{TenantID: p.TenantID}))
		}
		// A deleted mapping.
		g.exec(t, "DELETE FROM pandokos.certificate_mapping WHERE id = $1::uuid", m)
		_, err = call()
		_ = failed(t, "a deleted mapping", err, authn.ReasonIdentityNotMapped)
	})

	t.Run("the scope's state", func(t *testing.T) {
		g := newFixture(t, d, "certs-scope")
		s := newScope(t, d, g.tenant, "uri", "spiffe://scope.test/")
		newMapping(t, d, g.tenant, s, "spiffe://scope.test/w", g.sa)
		call := func() error {
			_, err := auth.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{"spiffe://scope.test/w"}, nil))
			return err
		}
		if err := call(); err != nil {
			t.Fatal(err)
		}
		g.exec(t, "UPDATE pandokos.certificate_scope SET enabled = false WHERE id = $1::uuid", s)
		_ = failed(t, "a disabled scope", call(), authn.ReasonScopeUnknown)
		g.exec(t, "UPDATE pandokos.certificate_scope SET enabled = true WHERE id = $1::uuid", s)
		if err := call(); err != nil {
			t.Errorf("enabled again: %v", err)
		}
	})

	t.Run("the caches and their invalidation", func(t *testing.T) {
		w := newFixture(t, d, "certs-cache")
		s := newScope(t, d, w.tenant, "uri", "spiffe://cache.test/")
		m := newMapping(t, d, w.tenant, s, "spiffe://cache.test/w", w.sa)
		cclk := newStepClock()
		cached, _ := certAuth(t, gw, func(o *authn.Options) { o.Now = cclk.now; o.CacheTTL = 5 * time.Minute })
		call := func() error {
			_, err := cached.AuthenticateCertificate(ctx(t), leaf(t, ca, []string{"spiffe://cache.test/w"}, nil))
			return err
		}
		if err := call(); err != nil {
			t.Fatal(err)
		}
		// A deleted mapping is not seen while the entry lives...
		w.exec(t, "DELETE FROM pandokos.certificate_mapping WHERE id = $1::uuid", m)
		if err := call(); err != nil {
			t.Errorf("the cache did not hold the principal: %v", err)
		}
		// ...an unrelated tenant's notification leaves it...
		cached.Invalidate("tenant:" + other.tenant.String())
		if err := call(); err != nil {
			t.Errorf("another tenant's notification dropped the entry: %v", err)
		}
		// ...the tenant's notification drops it...
		cached.Invalidate("tenant:" + w.tenant.String())
		_ = failed(t, "after the tenant's notification", call(), authn.ReasonIdentityNotMapped)
		// ...and a mapping made again is seen after the notification, not before (the refusal is cached too).
		m = newMapping(t, d, w.tenant, s, "spiffe://cache.test/w", w.sa)
		cached.Invalidate("tenant:" + w.tenant.String())
		if err := call(); err != nil {
			t.Fatalf("after a new mapping and the notification: %v", err)
		}
		// A disabled scope is seen after the notification of the issuers, which drops the scopes.
		w.exec(t, "UPDATE pandokos.certificate_scope SET enabled = false WHERE id = $1::uuid", s)
		if err := call(); err != nil {
			t.Errorf("the cache did not hold the scope: %v", err)
		}
		cached.Invalidate("issuers")
		_ = failed(t, "after the notification of the issuers", call(), authn.ReasonScopeUnknown)
		w.exec(t, "UPDATE pandokos.certificate_scope SET enabled = true WHERE id = $1::uuid", s)
		cached.Flush()
		if err := call(); err != nil {
			t.Fatalf("after a flush: %v", err)
		}
		// The lifetime of an entry bounds a change nobody was told of.
		w.exec(t, "DELETE FROM pandokos.certificate_mapping WHERE id = $1::uuid", m)
		cclk.advance(6 * time.Minute)
		_ = failed(t, "after the cache lifetime", call(), authn.ReasonIdentityNotMapped)
	})
}
