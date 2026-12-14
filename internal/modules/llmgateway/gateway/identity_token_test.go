package gateway_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// newOrganizationTokenSetup is a tokenSetup whose tenant belongs to an organization and whose issuer is the
// organization's own: the tenant's account is mapped to "workload" with no claim to select the tenant.
func newOrganizationTokenSetup(t *testing.T) (*tokenSetup, organization.ID) {
	t.Helper()
	s := &tokenSetup{d: dbtest.NewMigrated(t), idp: fakeidp.Start(t, fakeidp.Options{}), audience: "pandokos-org-tokens", logs: &testutil.LogBuffer{}}
	s.keys = &switchKeys{idp: s.idp}
	org := s.d.NewOrganizationNamed(t, "token-org", 5)
	s.tid = s.d.SeedOrganizationTenant(t, org, "token-gateway")
	s.sa = s.d.SeedServiceAccount(t, s.tid, "bot")
	if _, err := s.d.Super(t).Exec(ctx5(t), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, 'inference')`, s.tid.String(), s.sa); err != nil {
		t.Fatal(err)
	}
	if err := s.d.Super(t).QueryRow(ctx5(t), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'idp', $2, $3) RETURNING id::text`,
		org.String(), s.idp.Issuer(), s.audience).Scan(&s.issuerID); err != nil {
		t.Fatal(err)
	}
	s.mappingID = s.d.SeedTenantIdentityMapping(t, org, s.issuerID, s.tid, s.sa, workload)
	var err error
	s.auth, err = authn.New(authn.Options{
		DB: s.d.Open(t, store.RoleGateway), Logger: telemetry.NewLogger(s.logs, "debug"), Kinds: []authn.Kind{authn.KindTenant, authn.KindToken},
		Tokens: authn.TokenOptions{Keys: s.keys, MaxBytes: 8192, ClockSkew: 60 * time.Second, MaxLifetime: 24 * time.Hour},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, org
}

// TestOrganizationIssuerToken is T-1490, the first exit test of the epic: a token of an organization issuer with no
// tenant claim authenticates a tenant's service account and calls a model on both families, and the same token after
// the mapping is deleted is refused.
func TestOrganizationIssuerToken(t *testing.T) {
	t.Parallel()
	s, _ := newOrganizationTokenSetup(t)
	h := s.gateway(t, nil)
	tok := s.token("ES256", workload)
	if got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(tok)); got.status != 200 {
		t.Fatalf("a token of an organization issuer: %d\n%s", got.status, got.body)
	}
	if got := h.send(t, http.MethodPost, anthropicRoute, messages("fake-basic", false), anthropicBearer(tok)); got.status != 200 {
		t.Errorf("on the anthropic route: %d\n%s", got.status, got.body)
	}
	recs := h.records(t, 2)
	for _, r := range recs {
		if r.TenantID != s.tid {
			t.Errorf("a record of tenant %s, want %s", r.TenantID, s.tid)
		}
	}
	// A claim that names another tenant is not read: the token still selects the mapped account.
	wrong := s.token("ES256", workload, func(c fakeidp.Claims) fakeidp.Claims { return c.With("pandokos_org", "another-tenant") })
	if got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(wrong)); got.status != 200 {
		t.Errorf("a token with a claim that is not read: %d\n%s", got.status, got.body)
	}
	if _, err := s.d.Super(t).Exec(ctx5(t), `DELETE FROM pandokos.identity_mapping WHERE id = $1::uuid`, s.mappingID); err != nil {
		t.Fatal(err)
	}
	s.auth.Flush()
	if got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(tok)); got.status != 401 {
		t.Errorf("the same token after the mapping is deleted: %d\n%s", got.status, got.body)
	}
}

// TestAccountsNotForInference is T-1491, the second exit test: an organization service account is refused on the
// inference listener by key (401) and by token (account_not_for_inference), a platform account too, and the failure
// is in the log of the organization or of the platform.
func TestAccountsNotForInference(t *testing.T) {
	t.Parallel()
	s, org := newOrganizationTokenSetup(t)
	auditor := resolver.NewFailureAuditor(s.d.Open(t, store.RoleGateway), telemetry.NewLogger(s.logs, "debug"), nil)
	h := s.gateway(t, func(o *gateway.Options) { o.Failures = auditor })

	orgAccount := s.d.SeedOrganizationServiceAccount(t, org, "ops", "organization-admin")
	s.d.SeedOrganizationIdentityMapping(t, org, s.issuerID, orgAccount, "org-ops")
	platformIssuer := ""
	if err := s.d.Super(t).QueryRow(ctx5(t), `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim) VALUES ('platform-idp', $1, 'aud-platform', 'pandokos_org') RETURNING id::text`, s.idp.Issuer()).Scan(&platformIssuer); err != nil {
		t.Fatal(err)
	}
	platformAccount := s.d.SeedPlatformServiceAccount(t, "platform-ops", "platform-admin")
	if _, err := s.d.Super(t).Exec(ctx5(t), `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, 'platform-ops', $2::uuid)`, platformIssuer, platformAccount); err != nil {
		t.Fatal(err)
	}

	// By key: the inference listener accepts keys of tenants only.
	key := organizationKeyOf(t, s.d, org)
	if got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(key)); got.status != 401 {
		t.Errorf("an organization key: %d\n%s", got.status, got.body)
	}
	pkey := platformKeyOf(t, s.d)
	if got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(pkey)); got.status != 401 {
		t.Errorf("a platform key: %d\n%s", got.status, got.body)
	}

	// By token.
	orgTok := s.token("ES256", "org-ops")
	platformTok := s.idp.Sign("ES256", s.idp.Standard("platform-ops", "aud-platform", 10*time.Minute))
	for name, tok := range map[string]string{"organization account": orgTok, "platform account": platformTok} {
		got := h.send(t, http.MethodPost, route, chat("fake-basic", false), bearer(tok))
		if got.status != 401 {
			t.Errorf("%s: %d\n%s", name, got.status, got.body)
		}
		if strings.Contains(string(got.body), "account_not_for_inference") {
			t.Errorf("%s: the answer names the reason: %s", name, got.body)
		}
	}
	var orgRows, platformRows int
	read := func(sql string, args ...any) int {
		var n int
		if err := s.d.Super(t).QueryRow(ctx5(t), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	testutil.Eventually(t, 5*time.Second, "the failures to be recorded", func() bool {
		orgRows = read(`SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'auth.failure' AND detail::text LIKE '%account_not_for_inference%'`, org.String())
		platformRows = read(`SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'auth.failure' AND detail::text LIKE '%account_not_for_inference%'`)
		return orgRows >= 1 && platformRows >= 1
	})
	if orgRows != 1 || platformRows != 1 {
		t.Errorf("%d rows in the organization's log and %d in the platform's, want one each", orgRows, platformRows)
	}
	if n := read(`SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'auth.failure' AND detail::text LIKE '%account_not_for_inference%'`, s.tid.String()); n != 0 {
		t.Errorf("%d rows of the refusal in the tenant's log", n)
	}
}

func organizationKeyOf(t *testing.T, d *dbtest.Database, org organization.ID) string {
	t.Helper()
	k, keyID, sum, err := authn.Generate(authn.KindOrganization)
	if err != nil {
		t.Fatal(err)
	}
	account := d.SeedOrganizationServiceAccount(t, org, "key-"+strings.ToLower(keyID[len(keyID)-8:]), "organization-admin")
	if _, err := d.Super(t).Exec(ctx5(t), `INSERT INTO pandokos.organization_key (organization_id, key_id, description, service_account_id, secret_hash) VALUES ($1::uuid, $2, 'ci', $3::uuid, $4)`,
		org.String(), keyID, account, sum[:]); err != nil {
		t.Fatal(err)
	}
	return k.Reveal()
}

func platformKeyOf(t *testing.T, d *dbtest.Database) string {
	t.Helper()
	k, keyID, sum, err := authn.Generate(authn.KindPlatform)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Super(t).Exec(ctx5(t), `INSERT INTO pandokos.platform_key (key_id, description, secret_hash, role) VALUES ($1, 'ci', $2, 'platform-admin')`, keyID, sum[:]); err != nil {
		t.Fatal(err)
	}
	return k.Reveal()
}
