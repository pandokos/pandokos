package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	spiffeTrust    = "spiffe://cluster.example.test/"
	spiffePrefix   = spiffeTrust + "ns/payments/"
	spiffeIdentity = spiffePrefix + "sa/checkout"
)

// mtls is a process with a client authority, a tenant with a service account that a certificate maps to, and
// the client that holds the certificate.
type mtls struct {
	p          *proc
	admin      string
	tenant     string
	sa         string
	mappingID  string
	privateKey []byte // the PEM of the client's private key: a canary
	client     *http.Client
	up         *fakeprovider.Server
	ca         *testcert.CA
}

func newMTLS(t *testing.T, o opts) *mtls {
	t.Helper()
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(t.TempDir(), "client-ca.pem")
	if err := os.WriteFile(caFile, ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	o.tls = true
	o.up = fakeprovider.New(t)
	o.env = append(o.env, "PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_CA_FILE="+caFile, "PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_MAX_LIFETIME=2h")
	m := &mtls{up: o.up, ca: ca}
	m.p = startBinary(t, o)
	platform := m.p.bootstrap(t)
	m.tenant, m.admin = m.p.newTenant(t, platform, "mtls-tenant")
	m.p.prepareTenant(t, m.admin)
	m.sa = m.createServiceAccount(t)
	scope := m.api(t, platform, http.MethodPost, "/v1/certificate-scopes", map[string]any{"tenant_id": m.tenant, "kind": "uri", "pattern": spiffePrefix}, 201)
	mapping := m.api(t, m.admin, http.MethodPost, "/v1/tenants/"+m.tenant+"/certificate-mappings",
		map[string]any{"scope_id": scope["id"], "identity": spiffeIdentity, "service_account_id": m.sa}, 201)
	m.mappingID, _ = mapping["id"].(string)
	m.p.track(m.mappingID)
	m.p.track(spiffeIdentity, spiffePrefix)

	certPEM, keyPEM, err := ca.IssueClient([]string{spiffeIdentity}, nil, testcert.WithCommonName("a-common-name-that-is-no-identity"))
	if err != nil {
		t.Fatal(err)
	}
	m.privateKey = keyPEM
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	serverCA, err := os.ReadFile(m.p.caFile)
	if err != nil {
		t.Fatal(err)
	}
	pool.AppendCertsFromPEM(serverCA)
	m.client = &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{cert}}, ForceAttemptHTTP2: true}}
	return m
}

func (m *mtls) createServiceAccount(t *testing.T) string {
	t.Helper()
	out := m.p.mustCLI(t, m.admin, "service-account", "create", "--tenant", m.tenant, "--role", "inference", "mtls-caller")
	match := reID.FindStringSubmatch(out)
	if match == nil {
		t.Fatalf("no service account ID in %s", out)
	}
	m.p.track(match[1])
	return match[1]
}

// api calls the administration API with the key file and returns the decoded object.
func (m *mtls) api(t *testing.T, keyFile, method, path string, body any, want int) map[string]any {
	t.Helper()
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(context.Background(), method, m.p.adminURL(path), rd)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, want, b)
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// chat sends a chat completion with the credential header ("" for none) and returns the status and the body.
func (m *mtls) chat(t *testing.T, client *http.Client, authorization string, stream bool) (int, string) {
	t.Helper()
	body := `{"model":"` + fakeprovider.ModelBasic + `","messages":[{"role":"user","content":"hello"}]`
	if stream {
		body += `,"stream":true`
	}
	req, _ := http.NewRequest(http.MethodPost, m.p.url("/openai/v1/chat/completions"), strings.NewReader(body+"}"))
	req.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// TestMutualTLS is T-1324: a certificate with a SPIFFE identity, through the real binary, authenticates a chat and
// a stream, with no header and with the literal client-certificate; a key still wins and a wrong key is refused
// with the certificate on the connection; the usage is recorded with the service account as the principal and
// the mapping's ID as the key; the private key of the client is nowhere in the process's output.
func TestMutualTLS(t *testing.T) {
	m := newMTLS(t, opts{level: "info"})
	for name, auth := range map[string]string{"no header": "", "the literal": "Bearer client-certificate"} {
		if code, body := m.chat(t, m.client, auth, false); code != 200 {
			t.Errorf("a chat with %s: status %d\n%s", name, code, body)
		}
		code, body := m.chat(t, m.client, auth, true)
		if code != 200 || !strings.Contains(body, "data:") {
			t.Errorf("a stream with %s: status %d\n%s", name, code, body)
		}
	}
	// An explicit credential wins over the certificate: a wrong key is refused, the certificate is no fallback.
	if code, _ := m.chat(t, m.client, "Bearer pdk_wrong", false); code != 401 {
		t.Errorf("a wrong key with a certificate on the connection: status %d, want 401", code)
	}
	// Without a certificate, the literal is refused.
	plain := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: m.client.Transport.(*http.Transport).TLSClientConfig.RootCAs}}}
	if code, _ := m.chat(t, plain, "Bearer client-certificate", false); code != 401 {
		t.Errorf("the literal without a certificate: status %d, want 401", code)
	}
	if code, _ := m.chat(t, plain, "", false); code != 401 {
		t.Errorf("no credential and no certificate: status %d, want 401", code)
	}

	// The ledger: the service account and the mapping's ID.
	testutil.Eventually(t, 20*time.Second, "four usage records", func() bool {
		return m.p.db.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, m.tenant) >= 4
	})
	for _, col := range []string{"principal_kind", "principal_id", "key_id"} {
		var got string
		rows := m.p.db.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid AND `+map[string]string{
			"principal_kind": "principal_kind = 'service_account'", "principal_id": "principal_id = '" + m.sa + "'", "key_id": "key_id = '" + m.mappingID + "'"}[col], m.tenant)
		total := m.p.db.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, m.tenant)
		if rows != total || total == 0 {
			t.Errorf("%s: %d of %d records are as expected%s", col, rows, total, got)
		}
	}
	reqs := m.up.Requests()
	if len(reqs) == 0 {
		t.Fatal("the provider was not called")
	}
	for _, r := range reqs {
		for _, h := range []string{"Client-Cert", "X-Forwarded-Client-Cert"} {
			if r.Header.Get(h) != "" {
				t.Errorf("the provider received %s", h)
			}
		}
	}
	// The private key: not in the output of the process, nor in the audit log.
	canary := firstKeyLine(m.privateKey)
	if strings.Contains(m.p.stdout.String(), canary) || strings.Contains(m.p.stderr.String(), canary) {
		t.Error("the private key of the client is in the output of the process")
	}
	if strings.Contains(m.p.db.AllAuditText(t), canary) {
		t.Error("the private key of the client is in an audit log")
	}
}

func firstKeyLine(pem []byte) string {
	lines := strings.Split(strings.TrimSpace(string(pem)), "\n")
	if len(lines) < 3 {
		return string(pem)
	}
	return lines[1]
}

// TestNoIdentityInTelemetry is T-1333: after requests authenticated by a certificate and requests refused for
// one (an identity that is not mapped), no log line, no metric of the scrape and the export, and no span
// carries a certificate identity, a scope pattern or a mapping's ID.
func TestNoIdentityInTelemetry(t *testing.T) {
	col := otlptest.New(t)
	m := newMTLS(t, opts{level: "debug", collector: col, otlpEndpoint: col.URL().String(), metricsPrometheus: true, exportInterval: metricsInterval, otlpTimeout: "5s"})
	for i := 0; i < 3; i++ {
		if code, body := m.chat(t, m.client, "", false); code != 200 {
			t.Fatalf("status %d\n%s", code, body)
		}
	}
	scrape := func() string {
		code, text := m.p.scrapeAs(t, http.MethodGet, strings.TrimSpace(readFile(t, m.p.platformFile)))
		if code != 200 {
			t.Fatalf("the scrape: status %d", code)
		}
		return text
	}
	testutil.Eventually(t, 30*time.Second, "spans and metrics at the collector", func() bool {
		return len(m.spans(t)) > 0 && len(col.Metrics()) > 0
	})
	// A certificate of the same authority with an identity that is in the scope but has no mapping is refused;
	// the refusal is logged without the identity.
	const unmapped = spiffePrefix + "sa/unmapped-workload"
	certPEM, keyPEM, err := m.ca.IssueClient([]string{unmapped}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: m.client.Transport.(*http.Transport).TLSClientConfig.RootCAs, Certificates: []tls.Certificate{cert}}}}
	if code, _ := m.chat(t, other, "", false); code != 401 {
		t.Errorf("a certificate whose identity is not mapped: status %d, want 401", code)
	}
	needles := []string{unmapped, spiffeIdentity, spiffePrefix, "cluster.example.test", m.mappingID}
	var haystacks = map[string]string{"stdout": m.p.stdout.String(), "stderr": m.p.stderr.String(), "the scrape": scrape()}
	for _, s := range m.spans(t) {
		b, _ := json.Marshal(s)
		haystacks["a span"] += string(b)
	}
	for _, rm := range col.Metrics() {
		b, _ := json.Marshal(rm)
		haystacks["the exported metrics"] += string(b)
	}
	for where, text := range haystacks {
		for _, n := range needles {
			if strings.Contains(text, n) {
				t.Errorf("%s carries %q", where, n)
			}
		}
	}
	// The authentication instrument has the value "certificate" (M-ref: T-1334) and no identity label.
	if text := haystacks["the scrape"]; !strings.Contains(text, `authn_kind="certificate"`) {
		t.Error(`the scrape has no authentication count with the kind certificate`)
	}
}

func (m *mtls) spans(t *testing.T) []any {
	var out []any
	for _, s := range m.p.collector(t).Spans() {
		out = append(out, s)
	}
	return out
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
