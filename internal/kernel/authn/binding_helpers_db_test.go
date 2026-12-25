package authn_test

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// newAuthority makes a certificate authority of the test.
func newAuthority(t testing.TB) *testcert.CA {
	t.Helper()
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

// clientCert is a client certificate as the connection presents it: the PEM, the parsed leaf, and the x5t#S256
// value a token is bound with.
type clientCert struct {
	pem        []byte
	leaf       *x509.Certificate
	thumbprint string
}

// issueClient issues a client certificate valid, by default, from a minute before the rig's clock for an hour.
// The rig's clock does not follow the real one, so a certificate of real time would not yet be valid for it
// once the test has run for more than a minute.
func issueClient(t testing.TB, clk *stepClock, ca *testcert.CA, opts ...testcert.ClientOption) clientCert {
	t.Helper()
	now := clk.now()
	opts = append([]testcert.ClientOption{testcert.WithCommonName("bound-canary-cn"), testcert.WithValidity(now.Add(-time.Minute), now.Add(time.Hour))}, opts...)
	certPEM, _, err := ca.IssueClient([]string{"spiffe://canary.example/bound/workload"}, nil, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return parseClient(t, certPEM)
}

func parseClient(t testing.TB, certPEM []byte) clientCert {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := testcert.Thumbprint(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	return clientCert{pem: certPEM, leaf: leaf, thumbprint: tp}
}

func (c clientCert) peer(chain ...*x509.Certificate) []*x509.Certificate {
	return append([]*x509.Certificate{c.leaf}, chain...)
}

// canaries are the strings of a client certificate that no log line, metric, span, audit row or error text may
// hold: the thumbprint in each encoding, the common name and the SPIFFE name.
func (c clientCert) canaries() []string {
	sum, _ := base64.RawURLEncoding.DecodeString(c.thumbprint)
	hx := hex.EncodeToString(sum)
	return []string{c.thumbprint, c.thumbprint + "=", strings.ToUpper(hx), hx, "bound-canary-cn", "spiffe://canary.example/bound/workload"}
}

// bundleOf is the stored form of a bundle of authorities.
func bundleOf(cas ...*testcert.CA) string {
	var b strings.Builder
	for _, ca := range cas {
		b.Write(ca.CertPEM())
	}
	return b.String()
}

// setBinding writes the two members of a registration as the owner does.
func setBinding(t *testing.T, d *dbtest.Database, platform bool, id string, require bool, authorities string) {
	t.Helper()
	dbtest.Need0020(t)
	table := "organization_issuer"
	if platform {
		table = "platform_issuer"
	}
	if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.`+table+` SET require_certificate_binding = $2, client_certificate_authorities = $3 WHERE id = $1::uuid`, id, require, authorities); err != nil {
		t.Fatalf("binding of %s %s: %v", table, id, err)
	}
}

// boundWorld creates registrations of one kind, each with the mapping "workload-1", and mints tokens for them: of an
// issuer of a tenant's organization onto the tenant's service account, served on the inference listener; of an issuer
// of the platform onto a platform service account, served on the administration listener.
type boundWorld struct {
	r        *tokenRig
	d        *dbtest.Database
	f        fixture
	platform bool
	auth     *authn.Authenticator // of the listener that serves the tokens of this kind
	account  string               // the account that "workload-1" is
}

// tenantID is the tenant that a principal and a failure of the world's tokens name: none for the platform's.
func (w *boundWorld) tenantID() tenant.ID {
	if w.platform {
		return tenant.ID{}
	}
	return w.f.tenant
}

// bindSeq numbers the audiences of every world of the process: an issuer and audience pair is unique in the
// database, and a tenant-bound and a platform-level world share the database.
var bindSeq atomic.Int64

func newBoundWorld(t *testing.T, r *tokenRig, d *dbtest.Database, platform bool) *boundWorld {
	t.Helper()
	dbtest.Need0020(t)
	name := "bind-tenant"
	if platform {
		name = "bind-platform"
	}
	w := &boundWorld{r: r, d: d, f: newFixture(t, d, name+"-"+strconv.FormatInt(bindSeq.Add(1), 10)), platform: platform, auth: r.auth}
	w.account = w.f.sa
	if platform {
		var err error
		w.auth, err = authn.New(authn.Options{
			DB: d.Open(t, store.RoleAdmin), Logger: newLogger(&testutil.LogBuffer{}), Kinds: []authn.Kind{authn.KindTenant, authn.KindToken},
			CacheTTL: r.ttl, Now: r.clk.now,
			Tokens: authn.TokenOptions{Keys: r.keys, MaxBytes: 8192, ClockSkew: 60 * time.Second, MaxLifetime: 24 * time.Hour, Listener: authn.ListenerAdmin},
		})
		if err != nil {
			t.Fatal(err)
		}
		w.account = d.SeedPlatformServiceAccount(t, "bind-ops-"+strconv.FormatInt(bindSeq.Add(1), 10), "platform-auditor")
	}
	return w
}

// reg registers the fake issuer with a fresh audience and the binding members, and maps the subject.
func (w *boundWorld) reg(t *testing.T, require bool, authorities string) (aud, issuerID string) {
	t.Helper()
	aud = "pandokos-bind-" + strconv.FormatInt(bindSeq.Add(1), 10)
	return aud, w.regAt(t, aud, require, authorities)
}

// regAt is reg for the audience aud.
func (w *boundWorld) regAt(t *testing.T, aud string, require bool, authorities string) (issuerID string) {
	t.Helper()
	if w.platform {
		issuerID = newPlatformIssuer(t, w.d, w.r.idp, aud)
		mapPlatformSubject(t, w.d, issuerID, "workload-1", w.account)
	} else {
		issuerID = newTenantIssuer(t, w.d, w.f.tenant, w.r.idp, aud)
		mapSubject(t, w.d, w.f.tenant, issuerID, "workload-1", w.account)
	}
	setBinding(t, w.d, w.platform, issuerID, require, authorities)
	return issuerID
}

// token signs a token for the registration at the clock of the rig; bound is the certificate the token is bound
// to (nil: an unbound token).
func (w *boundWorld) token(aud, subject string, bound *clientCert) string {
	c := w.r.idp.StandardAt(w.r.clk.now(), subject, aud, 10*time.Minute)
	if bound != nil {
		c = c.WithConfirmation(bound.thumbprint)
	}
	return w.r.idp.Sign("ES256", c)
}

var requestSeq atomic.Int64

// audited records a refusal the way the listener does and returns the rows of the log for it: the tenant's, or the
// platform's for a token of a platform issuer.
func audited(t *testing.T, d *dbtest.Database, fl *authn.Failure) []dbtest.AuditRow {
	t.Helper()
	det := fl.Detail()
	id := strconv.FormatInt(requestSeq.Add(1), 16)
	id = strings.Repeat("0", 32-len(id)) + id
	var rows []dbtest.AuditRow
	if det.IssuerScope == "platform" {
		if det.TenantID != "" || !authz.FailureAuditable(det.TenantID, det.IssuerID, det.IssuerScope, det.Subject, det.Reason) {
			t.Fatalf("a refusal of a platform issuer names a tenant or is not audited: %+v", det)
		}
		written := false
		if err := d.Open(t, store.RoleAdmin).Unscoped(ctx(t), func(ctx context.Context, tx store.Tx) error {
			var err error
			written, err = audit.RecordIssuerTokenFailure(ctx, tx, det.IssuerID, det.Reason, det.Subject, "admin", id)
			return err
		}); err != nil || !written {
			t.Fatalf("the refusal was not written to the audit log: %+v %v", det, err)
		}
		rows = d.FailureRows(t, tenant.ID{})
	} else {
		au := resolver.NewFailureAuditor(d.Open(t, store.RoleGateway), telemetry.NewLogger(&discard{}, "debug"), nil)
		if det.TenantID == "" {
			t.Fatalf("a refusal of the binding names no tenant: %+v", det)
		}
		if !au.Record(ctx(t), gateway.AuthFailure{RequestID: id, Reason: det.Reason, TenantID: det.TenantID, IssuerID: det.IssuerID, IssuerScope: det.IssuerScope, Subject: det.Subject}) {
			t.Fatalf("the refusal was not written to the audit log: %+v", det)
		}
		rows = d.FailureRows(t, tenantOf(t, det.TenantID))
	}
	var out []dbtest.AuditRow
	for _, r := range rows {
		if r.RequestID == id {
			out = append(out, r)
		}
	}
	return out
}

type discard struct{}

func (*discard) Write(p []byte) (int, error) { return len(p), nil }

func tenantOf(t *testing.T, s string) tenant.ID {
	t.Helper()
	id, err := tenant.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
