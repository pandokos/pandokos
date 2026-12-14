//go:build sprint132c2

// Part C2 removes the tag: these tests set TokenOptions.Listener, which that part adds.

package authn_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

func adminTokenAuth(t *testing.T, d *dbtest.Database, idp *fakeidp.Server, clk *stepClock, kinds ...authn.Kind) *authn.Authenticator {
	t.Helper()
	a, err := authn.New(authn.Options{
		DB: d.Open(t, store.RoleAdmin), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), Kinds: kinds, Now: clk.now, CacheTTL: time.Minute,
		Tokens: authn.TokenOptions{Keys: newIDPKeys(idp), MaxBytes: 8192, ClockSkew: 60 * time.Second, MaxLifetime: 24 * time.Hour, Listener: "admin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// T-1494 is a token on the administration listener: an organization account gives an organization principal, a
// platform issuer gives a platform principal, an unmapped subject, a disabled account and a listener with
// tokens.admin_listener off do not authenticate.
func TestTokenOnAdminListenerOfAccounts(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	idp := fakeidp.Start(t, fakeidp.Options{})
	clk := newStepClock()
	auth := adminTokenAuth(t, d, idp, clk, authn.KindPlatform, authn.KindOrganization, authn.KindToken)
	tok := func(sub, aud string) string {
		return idp.Sign("ES256", idp.StandardAt(clk.now(), sub, aud, 10*time.Minute))
	}

	org := d.NewOrganizationNamed(t, "admin-token-org", 5)
	issuerID := newOrganizationIssuer(t, d, org, idp, "aud-org")
	account := d.SeedOrganizationServiceAccount(t, org, "ops", "organization-auditor")
	mapping := d.SeedOrganizationIdentityMapping(t, org, issuerID, account, "ops-subject")
	p, err := auth.Authenticate(ctx(t), tok("ops-subject", "aud-org"))
	if err != nil {
		t.Fatalf("an organization account: %v", err)
	}
	if p.Kind != authz.KindServiceAccount || p.OrganizationID != org || !p.TenantID.IsZero() || p.ID != account || p.KeyID != mapping ||
		p.IssuerID != issuerID || p.Subject != "ops-subject" || strings.Join(p.Roles, ",") != "organization-auditor" {
		t.Errorf("principal of an organization account: %+v", p)
	}
	if _, err := auth.Authenticate(ctx(t), tok("stranger", "aud-org")); failure(t, err).Reason != authn.ReasonSubjectNotMapped {
		t.Errorf("an unmapped subject: %v", err)
	}

	pissuer := newPlatformIssuer(t, d, idp, "aud-platform", "", nil)
	pa := d.SeedPlatformServiceAccount(t, "platform-ops", "platform-auditor")
	exec(t, d, `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, 'platform-subject', $2::uuid)`, pissuer, pa)
	p, err = auth.Authenticate(ctx(t), tok("platform-subject", "aud-platform"))
	if err != nil {
		t.Fatalf("a platform account: %v", err)
	}
	if p.Kind != authz.KindPlatform || p.ID != pa || p.IssuerID != pissuer || strings.Join(p.Roles, ",") != "platform-auditor" || !p.OrganizationID.IsZero() {
		t.Errorf("principal of a platform account: %+v", p)
	}

	exec(t, d, `UPDATE pandokos.organization_service_account SET state = 'disabled' WHERE id = $1::uuid`, account)
	exec(t, d, `UPDATE pandokos.platform_service_account SET state = 'disabled' WHERE id = $1::uuid`, pa)
	auth.Flush()
	for _, c := range []struct{ sub, aud string }{{"ops-subject", "aud-org"}, {"platform-subject", "aud-platform"}} {
		if _, err := auth.Authenticate(ctx(t), tok(c.sub, c.aud)); failure(t, err).Reason != authn.ReasonServiceAccountDisabled {
			t.Errorf("a disabled account (%s): %v", c.sub, err)
		}
	}

	// tokens.admin_listener off: the administration listener does not accept the kind.
	off := adminTokenAuth(t, d, idp, clk, authn.KindPlatform, authn.KindOrganization)
	if _, err := off.Authenticate(ctx(t), tok("ops-subject", "aud-org")); failure(t, err).Reason != authn.ReasonKindNotAccepted {
		t.Errorf("tokens.admin_listener off: %v", err)
	}
}

// T-1496 is the caches: a mapping that is created, a mapping that is deleted, an account that is disabled and an
// issuer that is disabled take effect on a second instance within the notification.
func TestIdentityCachesFollowNotifications(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	idp := fakeidp.Start(t, fakeidp.Options{})
	clk := newStepClock()
	logs := &testutil.LogBuffer{}
	second := adminTokenAuth(t, d, idp, clk, authn.KindPlatform, authn.KindOrganization, authn.KindToken)
	l, err := store.NewListener(store.ListenerOptions{
		Conn: d.ConnOptions("admin"), Role: store.RoleAdmin, Logger: telemetry.NewLogger(logs, "debug"),
		OnNotify: second.Invalidate, OnReset: second.Flush,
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

	org := d.NewOrganizationNamed(t, "cache-org", 5)
	tid := d.SeedOrganizationTenant(t, org, "cache-tenant")
	issuerID := newOrganizationIssuer(t, d, org, idp, "aud-cache")
	tenantAccount := newServiceAccount(t, d, tid, "cache-bot", "inference")
	account := d.SeedOrganizationServiceAccount(t, org, "cache-ops", "organization-admin")
	tok := func(sub string) string {
		return idp.Sign("ES256", idp.StandardAt(clk.now(), sub, "aud-cache", 10*time.Minute))
	}
	reason := func(sub string) string {
		_, err := second.Authenticate(ctx(t), tok(sub))
		var f *authn.Failure
		if errors.As(err, &f) {
			return f.Reason
		}
		if err != nil {
			return err.Error()
		}
		return ""
	}
	eventually := func(what, want, sub string) {
		t.Helper()
		testutil.Eventually(t, 2*time.Second, what, func() bool { return reason(sub) == want })
	}

	if got := reason("s1"); got != authn.ReasonSubjectNotMapped {
		t.Fatalf("before the mapping: %q", got)
	}
	mapping := d.SeedOrganizationIdentityMapping(t, org, issuerID, account, "s1")
	eventually("a mapping that is created", "", "s1")
	exec(t, d, `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, mapping)
	eventually("a mapping that is deleted", authn.ReasonSubjectNotMapped, "s1")

	d.SeedTenantIdentityMapping(t, org, issuerID, tid, tenantAccount, "s2")
	eventually("a tenant mapping that is created", "", "s2")

	d.SeedOrganizationIdentityMapping(t, org, issuerID, account, "s3")
	eventually("the mapping on the account", "", "s3")
	exec(t, d, `UPDATE pandokos.organization_service_account SET state = 'disabled' WHERE id = $1::uuid`, account)
	eventually("an account that is disabled", authn.ReasonServiceAccountDisabled, "s3")

	exec(t, d, `UPDATE pandokos.organization_issuer SET enabled = false WHERE id = $1::uuid`, issuerID)
	eventually("an issuer that is disabled", authn.ReasonIssuerDisabled, "s2")
}

// T-1498 (the database half) is a bound token on the administration listener: with the certificate of its binding it is
// accepted, without a certificate refused, an issuer that requires binding refuses a bearer token, and a request with
// a certificate and no token is refused as before.
func TestBoundTokenOnAdminListener(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	idp := fakeidp.Start(t, fakeidp.Options{})
	clk := newStepClock()
	auth := adminTokenAuth(t, d, idp, clk, authn.KindPlatform, authn.KindOrganization, authn.KindToken)
	ca := newAuthority(t)
	cert := issueClient(t, clk, ca)

	org := d.NewOrganizationNamed(t, "bound-admin", 5)
	issuerID := newOrganizationIssuer(t, d, org, idp, "aud-bound")
	exec(t, d, `UPDATE pandokos.organization_issuer SET require_certificate_binding = true, client_certificate_authorities = $2 WHERE id = $1::uuid`, issuerID, bundleOf(ca))
	account := d.SeedOrganizationServiceAccount(t, org, "bound-ops", "organization-admin")
	d.SeedOrganizationIdentityMapping(t, org, issuerID, account, "bound-subject")
	bound := idp.Sign("ES256", idp.StandardAt(clk.now(), "bound-subject", "aud-bound", 10*time.Minute).WithConfirmation(cert.thumbprint))
	bearer := idp.Sign("ES256", idp.StandardAt(clk.now(), "bound-subject", "aud-bound", 10*time.Minute))

	p, err := auth.AuthenticateOn(ctx(t), bound, cert.peer())
	if err != nil || !p.CertificateBound || p.ID != account || p.OrganizationID != org {
		t.Fatalf("a bound token with its certificate: %+v %v", p, err)
	}
	if _, err := auth.AuthenticateOn(ctx(t), bound, nil); failure(t, err).Reason != authn.ReasonCertificateMissing {
		t.Errorf("a bound token with no certificate: %v", err)
	}
	if _, err := auth.AuthenticateOn(ctx(t), bound, issueClient(t, clk, ca).peer()); failure(t, err).Reason != authn.ReasonCertificateMismatch {
		t.Errorf("a bound token with another certificate: %v", err)
	}
	if _, err := auth.AuthenticateOn(ctx(t), bearer, cert.peer()); failure(t, err).Reason != authn.ReasonCertificateBindingRequired {
		t.Errorf("a bearer token for an issuer that requires binding: %v", err)
	}
	if _, err := auth.AuthenticateOn(ctx(t), "", cert.peer()); err == nil {
		t.Error("a certificate with no credential authenticated")
	}
}

// newOrganizationIssuer registers the fake issuer for the organization, as the organization's own issuer.
func newOrganizationIssuer(t *testing.T, d *dbtest.Database, org organization.ID, srv *fakeidp.Server, audience string) string {
	t.Helper()
	var id string
	if err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, $2, $3, $4) RETURNING id::text`,
		org.String(), "org-"+strings.ToLower(audience), srv.Issuer(), audience).Scan(&id); err != nil {
		t.Fatalf("organization issuer: %v", err)
	}
	return id
}
