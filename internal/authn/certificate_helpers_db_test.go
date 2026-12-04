package authn_test

import (
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/authn"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// newScope writes a certificate scope of the tenant as the owner does and returns its ID.
func newScope(t *testing.T, d *dbtest.Database, tid tenant.ID, kind, pattern string) string {
	t.Helper()
	dbtest.Need0019(t)
	var id string
	err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, $2, $3) RETURNING id::text`,
		tid.String(), kind, pattern).Scan(&id)
	if err != nil {
		t.Fatalf("certificate scope: %v", err)
	}
	return id
}

// newMapping maps an identity of the scope to the service account and returns the ID of the mapping.
func newMapping(t *testing.T, d *dbtest.Database, tid tenant.ID, scopeID, identity, serviceAccountID string) string {
	t.Helper()
	var id string
	err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.certificate_mapping (tenant_id, scope_id, identity, service_account_id) VALUES ($1::uuid, $2::uuid, $3, $4::uuid) RETURNING id::text`,
		tid.String(), scopeID, identity, serviceAccountID).Scan(&id)
	if err != nil {
		t.Fatalf("certificate mapping: %v", err)
	}
	return id
}

// leaf issues a client certificate of the authority and returns it parsed.
func leaf(t *testing.T, ca *testcert.CA, uris, dns []string, opts ...testcert.ClientOption) *x509.Certificate {
	t.Helper()
	certPEM, _, err := ca.IssueClient(uris, dns, opts...)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newCA(t *testing.T) *testcert.CA {
	t.Helper()
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

// certAuth is an authenticator of the gateway role that accepts certificates, with the options the test
// changes.
func certAuth(t *testing.T, db *store.DB, mutate func(*authn.Options)) (*authn.Authenticator, *testutil.LogBuffer) {
	t.Helper()
	logs := &testutil.LogBuffer{}
	o := authn.Options{DB: db, Logger: telemetry.NewLogger(logs, "debug"), Kinds: []authn.Kind{authn.KindTenant, authn.KindCertificate}}
	if mutate != nil {
		mutate(&o)
	}
	a, err := authn.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return a, logs
}
