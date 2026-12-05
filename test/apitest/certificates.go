package apitest

import (
	"fmt"
	"testing"
)

// hasCertificateTables reports whether the database has the tables of sprint 8.3 (schema 19). A world built
// before the migration exists has no certificate rows to name: the parameters of those operations stay empty, and
// CallFor gives them an identifier no row has.
func (a *API) hasCertificateTables(tb testing.TB) bool {
	tb.Helper()
	var n int
	if err := a.Super(tb).QueryRow(seedCtx(tb), `SELECT count(*)::int FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relname = 'certificate_mapping'`).Scan(&n); err != nil {
		tb.Fatalf("looking for the certificate tables: %v", err)
	}
	return n == 1
}

// SeedCertificateScope inserts a URI scope for the tenant, as superuser, under a prefix that is unique in the
// process, and returns its ID and its pattern; both are empty before the migration of sprint 8.3 exists.
func (a *API) SeedCertificateScope(tb testing.TB, tenantID string) (id, pattern string) {
	tb.Helper()
	if !a.hasCertificateTables(tb) {
		return "", ""
	}
	pattern = fmt.Sprintf("spiffe://seed-%d.example.test/ns/", unique.Add(1))
	if err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern, description)
		VALUES ($1::uuid, 'uri', $2, 'seeded') RETURNING id::text`, tenantID, pattern).Scan(&id); err != nil {
		tb.Fatalf("seed certificate scope: %v", err)
	}
	return id, pattern
}

// SeedCertificateMapping inserts a mapping of an identity under the scope's pattern to the service account, as
// superuser, and returns its ID; empty before the migration exists.
func (a *API) SeedCertificateMapping(tb testing.TB, tenantID, scopeID, scopePattern, serviceAccountID string) string {
	tb.Helper()
	if !a.hasCertificateTables(tb) {
		return ""
	}
	var id string
	if err := a.Super(tb).QueryRow(seedCtx(tb), `INSERT INTO pandokos.certificate_mapping (tenant_id, scope_id, identity, service_account_id)
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid) RETURNING id::text`,
		tenantID, scopeID, fmt.Sprintf("%ssa/seed-%d", scopePattern, unique.Add(1)), serviceAccountID).Scan(&id); err != nil {
		tb.Fatalf("seed certificate mapping: %v", err)
	}
	return id
}
