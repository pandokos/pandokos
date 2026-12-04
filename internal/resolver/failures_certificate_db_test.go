package resolver_test

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/gateway"
	"github.com/pandokos/pandokos/internal/resolver"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCertificateFailureAuditor is the half of T-1321 that is the recorder: a failure of the certificate path
// that names a tenant is written through the function of certificates, in that tenant's log, with its own
// suppression key; the identity is in the row and nowhere else.
func TestCertificateFailureAuditor(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	d := dbtest.NewMigrated(t)
	gw := d.Open(t, store.RoleGateway)
	a, b := d.SeedTenant(t, "tenant-a"), d.SeedTenant(t, "tenant-b")
	super := d.Super(t)
	logs := &testutil.LogBuffer{}
	clock := &fakeClock{t: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	au := resolver.NewFailureAuditor(gw, telemetry.NewLogger(logs, "debug"), clock.now)
	var scope string
	if err := super.QueryRow(ctx(t), `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, 'uri', 'spiffe://resolver.test/') RETURNING id::text`, a.String()).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	failure := func(i int, tenantID, reason, identity string) gateway.AuthFailure {
		return gateway.AuthFailure{RequestID: requestIDFor(i), Reason: reason, TenantID: tenantID, IssuerID: scope, IssuerScope: "certificate", Subject: identity}
	}
	count := func(tid string) (n int) {
		t.Helper()
		if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'auth.failure' AND resource_type = 'certificate_scope'`, tid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if !au.Record(ctx(t), failure(1, a.String(), "identity_not_mapped", "spiffe://resolver.test/w")) || count(a.String()) != 1 {
		t.Fatal("the failure was not recorded in the tenant's log")
	}
	if au.Record(ctx(t), failure(2, a.String(), "identity_not_mapped", "spiffe://resolver.test/w")) || count(a.String()) != 1 {
		t.Error("the same failure was recorded again within the suppression window")
	}
	if !au.Record(ctx(t), failure(3, a.String(), "service_account_disabled", "spiffe://resolver.test/w")) || count(a.String()) != 2 {
		t.Error("another reason was suppressed")
	}
	if !au.Record(ctx(t), failure(4, a.String(), "identity_not_mapped", "spiffe://resolver.test/other")) || count(a.String()) != 3 {
		t.Error("another identity was suppressed")
	}
	if count(b.String()) != 0 {
		t.Error("a failure reached another tenant's log")
	}
	if au.Record(ctx(t), failure(5, "", "scope_unknown", "spiffe://resolver.test/w")) {
		t.Error("a failure with no tenant was recorded")
	}
	if got := logs.String(); contains(got, "spiffe://") {
		t.Errorf("a log line carries the identity: %s", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
