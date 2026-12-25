package apitest

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// SeedPlatformIssuer inserts an issuer of the platform, as superuser, and returns its ID.
func (a *API) SeedPlatformIssuer(tb testing.TB) string {
	tb.Helper()
	n := unique.Add(1)
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim)
		VALUES ($1, $2, $3, '-') RETURNING id::text`,
		fmt.Sprintf("seed-platform-%d", n), fmt.Sprintf("https://platform-idp-%d.example.test", n), fmt.Sprintf("platform-aud-%d", n)).Scan(&id)
	if err != nil {
		tb.Fatalf("seed platform issuer: %v", err)
	}
	return id
}

func seedCtx(tb testing.TB) context.Context {
	tb.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	tb.Cleanup(cancel)
	return c
}

// SeedLimitRule inserts a limit rule of the tenant, as superuser, and returns its ID: a daily
// tokens quota of the tenant itself, which needs no subject row (a rule names a service account,
// a key or a mapping by a foreign key, and creating one would change the counts of other tests).
// A tenant has one such rule: the call is made once per tenant.
func (a *API) SeedLimitRule(tb testing.TB, tenantID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, metric, limit_value)
		VALUES ($1::uuid, 'tenant', 'tokens_per_day', 1000000) RETURNING id::text`, tenantID).Scan(&id)
	if err != nil {
		tb.Fatalf("seed limit rule: %v", err)
	}
	return id
}

// SeedExtraLimitRule inserts another limit rule of the tenant, as superuser, and returns its ID: a
// daily budget in a currency that is unique in the process, for a test whose operation removes the
// rule it is given (the rule of SeedLimitRule is the one the other operations name).
func (a *API) SeedExtraLimitRule(tb testing.TB, tenantID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, metric, limit_value, currency)
		VALUES ($1::uuid, 'tenant', 'cost_per_day', 1000000, $2) RETURNING id::text`, tenantID, seedCurrency()).Scan(&id)
	if err != nil {
		tb.Fatalf("seed extra limit rule: %v", err)
	}
	return id
}

// seedCurrency is a currency code that is unique in the process and is none of the real codes the
// tests name: the counter is shared with every other seed, and a run that reached EUR gave a test's
// platform limit the currency the test then made active.
func seedCurrency() string {
	for {
		n := int(unique.Add(1))
		code := string([]byte{byte('A' + n/676%26), byte('A' + n/26%26), byte('A' + n%26)})
		switch code {
		case "CHF", "EUR", "GBP", "USD":
			continue
		}
		return code
	}
}

// SeedPlatformOrganizationLimit inserts a ceiling of the platform on an organization (sprint 13.3), as superuser, and returns its
// ID: a daily count of tokens, which has no currency to match.
func (a *API) SeedPlatformOrganizationLimit(tb testing.TB, organizationID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.platform_organization_limit (organization_id, metric, limit_value)
		VALUES ($1::uuid, 'tokens_per_day', 1000000) RETURNING id::text`, organizationID).Scan(&id)
	if err != nil {
		tb.Fatalf("seed platform ceiling on an organization: %v", err)
	}
	return id
}

// SeedOrganizationLimit inserts a ceiling of an organization for every one of its tenants (sprint 13.3), as superuser, and
// returns its ID.
func (a *API) SeedOrganizationLimit(tb testing.TB, organizationID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value)
		VALUES ($1::uuid, 'tokens_per_day', 1000000) RETURNING id::text`, organizationID).Scan(&id)
	if err != nil {
		tb.Fatalf("seed organization ceiling: %v", err)
	}
	return id
}

// SeedEventDestination inserts an event destination of the tenant, as superuser, and returns its
// ID. The sealed secret is a placeholder: the destination is there to be named, not to deliver
// (sprint 6.4; a test that delivers uses dbtest.SeedEventDestination).
func (a *API) SeedEventDestination(tb testing.TB, tenantID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.event_destination (tenant_id, name, url, secret, secret_key_version)
		VALUES ($1::uuid, 'seeded-' || substr(md5(random()::text), 1, 12), 'https://hooks.example.test/in', decode(repeat('ab', 40), 'hex'), 1) RETURNING id::text`, tenantID).Scan(&id)
	if err != nil {
		tb.Fatalf("seed event destination: %v", err)
	}
	return id
}

// SeedIssuerOfTenant inserts an enabled issuer of the organization that the tenant belongs to, as superuser, and
// returns its ID: the registration that the tenants of an organization map identities of (sprint 13.2). The issuer
// URL and the audience are unique in the process.
func (a *API) SeedIssuerOfTenant(tb testing.TB, tenantID string) string {
	tb.Helper()
	n := unique.Add(1)
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
		SELECT organization_id, $2, $3, $4 FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid RETURNING id::text`,
		tenantID, fmt.Sprintf("seed-org-issuer-%d", n), fmt.Sprintf("https://org-idp-%d.example.test", n), fmt.Sprintf("org-aud-%d", n)).Scan(&id)
	if err != nil {
		tb.Fatalf("seed organization issuer: %v", err)
	}
	return id
}

// SeedTenantMapping inserts a mapping of a subject that is unique in the process, of the organization issuer onto the
// service account of the tenant, as superuser, and returns its ID.
func (a *API) SeedTenantMapping(tb testing.TB, tenantID, issuerID, serviceAccountID string) string {
	tb.Helper()
	var id string
	err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id)
		SELECT organization_id, $2::uuid, $3, $1::uuid, $4::uuid FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid RETURNING id::text`,
		tenantID, issuerID, fmt.Sprintf("subject-%d", unique.Add(1)), serviceAccountID).Scan(&id)
	if err != nil {
		tb.Fatalf("seed tenant mapping: %v", err)
	}
	return id
}
