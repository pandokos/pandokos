package e2e

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	boundAudience = "pandokos-e2e-bound"
	boundSubject  = "workload-bound"
)

// boundCert is a client certificate with its key, its thumbprint and what telemetry must never carry of it.
type boundCert struct {
	pair       tls.Certificate
	thumbprint string
	leaf       *x509.Certificate
	keyPEM     []byte
}

func newBoundCert(t *testing.T, ca *testcert.CA, spiffe string) boundCert {
	t.Helper()
	certPEM, keyPEM, err := ca.IssueClient([]string{spiffe}, nil, testcert.WithCommonName("cn-"+strings.ReplaceAll(spiffe[len(spiffe)-6:], "/", "")))
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := testcert.Thumbprint(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return boundCert{pair: pair, thumbprint: tp, leaf: leaf, keyPEM: keyPEM}
}

// needles are the strings of the certificate no telemetry may hold: the thumbprint in both encodings, the subject,
// the SPIFFE name and the serial number.
func (c boundCert) needles() []string {
	sum := sha256.Sum256(c.leaf.Raw)
	out := []string{c.thumbprint, base64.StdEncoding.EncodeToString(sum[:]), hex.EncodeToString(sum[:]), strings.ToUpper(hex.EncodeToString(sum[:])),
		c.leaf.Subject.CommonName, c.leaf.Subject.String()}
	for _, u := range c.leaf.URIs {
		out = append(out, u.String())
	}
	if s := c.leaf.SerialNumber.Text(16); len(s) >= 8 {
		out = append(out, s)
	}
	if s := c.leaf.SerialNumber.String(); len(s) >= 8 {
		out = append(out, s)
	}
	return out
}

func authorityNeedles(ca *testcert.CA) []string {
	block, _ := pem.Decode(ca.CertPEM())
	sum := sha256.Sum256(block.Bytes)
	return []string{hex.EncodeToString(sum[:]), base64.RawURLEncoding.EncodeToString(sum[:]), base64.StdEncoding.EncodeToString(sum[:])}
}

// boundRig is the binary with a fake issuer registered for a tenant, with one authority and optionally the flag,
// and the certificates of the tests: good and sibling are of the registered authority, stranger of another.
type boundRig struct {
	*tokenProc
	tn                   tokenTenant
	authority, otherAuth *testcert.CA
	good, sibling        boundCert
	stranger             boundCert
	issuer, mapping      string
	pool                 *x509.CertPool
}

func startBoundRig(t *testing.T, o opts, keyOn, requireFlag bool, withAuthority bool) *boundRig {
	t.Helper()
	idp := fakeidp.Start(t, fakeidp.Options{})
	var err error
	r := &boundRig{}
	if r.authority, err = testcert.NewCA(2 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if r.otherAuth, err = testcert.NewCA(2 * time.Hour); err != nil {
		t.Fatal(err)
	}
	r.good = newBoundCert(t, r.authority, "spiffe://cluster.example.test/ns/bound/sa/good")
	r.sibling = newBoundCert(t, r.authority, "spiffe://cluster.example.test/ns/bound/sa/sibling")
	r.stranger = newBoundCert(t, r.otherAuth, "spiffe://elsewhere.example.test/ns/bound/sa/stranger")
	o.tls = true
	if keyOn {
		o.env = append(o.env, "PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE=true")
	}
	if o.level == "" {
		o.level = "debug"
	}
	r.tokenProc = startTokenProc(t, idp, o)
	r.useAnthropic(t)
	r.tn = r.tenant(t, "bound")
	caFile := filepath.Join(t.TempDir(), "authority.pem")
	if err := os.WriteFile(caFile, r.authority.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	var extra []string
	if withAuthority {
		extra = append(extra, "--client-ca-file", caFile)
	}
	if requireFlag {
		extra = append(extra, "--require-certificate-binding")
	}
	r.issuer = r.registration(t, r.tn, "idp", boundAudience, extra...)
	r.mapping = r.mappingFor(t, boundSubject)
	r.pool = x509.NewCertPool()
	serverCA, err := os.ReadFile(r.caFile)
	if err != nil {
		t.Fatal(err)
	}
	r.pool.AppendCertsFromPEM(serverCA)
	return r
}

func (r *boundRig) mappingFor(t *testing.T, subject string) string {
	t.Helper()
	return r.tokenProc.mapping(t, r.tn, r.issuer, subject, false)
}

// token is a token of the registration bound to the thumbprint ("" for none).
func (r *boundRig) token(thumbprint string, claims ...func(fakeidp.Claims) fakeidp.Claims) string {
	return r.sign("ES256", boundSubject, boundAudience, append([]func(fakeidp.Claims) fakeidp.Claims{func(c fakeidp.Claims) fakeidp.Claims {
		if thumbprint == "" {
			return c
		}
		return c.WithConfirmation(thumbprint)
	}}, claims...)...)
}

// client is an HTTP client of the connection: with the certificate (nil: none), over HTTP/2 or HTTP/1.1.
func (r *boundRig) client(c *boundCert, h2 bool) *http.Client {
	cfg := &tls.Config{RootCAs: r.pool}
	if c != nil {
		cfg.Certificates = []tls.Certificate{c.pair}
	}
	tr := &http.Transport{TLSClientConfig: cfg}
	if h2 {
		tr.ForceAttemptHTTP2 = true
	} else {
		cfg.NextProtos = []string{"http/1.1"}
		tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	t := &http.Client{Timeout: 20 * time.Second, Transport: tr}
	return t
}

type boundResponse struct {
	status int
	proto  int
	header http.Header
	body   string
	reused bool
}

var hex32 = regexp.MustCompile(`[0-9a-f]{32}`)

// normalised is the body with the request identifier masked, to compare two refusals.
func (b boundResponse) normalised() string { return hex32.ReplaceAllString(b.body, "<id>") }

func (r *boundRig) call(t *testing.T, client *http.Client, family, token string, stream bool) boundResponse {
	t.Helper()
	var path string
	var hdr http.Header
	var body []byte
	if family == "openai" {
		path, hdr, body = openaiPath, authHeader(token), chatBody("fake-basic", stream, fixtures.CanaryPrompt)
	} else {
		path, hdr, body = anthropicPath, anthropicHeader(token, true), messagesBody(fakeprovider.ModelBasic, stream)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out := boundResponse{}
	trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { out.reused = i.Reused }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, r.url(path), strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = hdr
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out.status, out.proto, out.header, out.body = resp.StatusCode, resp.ProtoMajor, resp.Header, string(b)
	return out
}

func (r *boundRig) logged(reason string) bool {
	re := regexp.MustCompile(`reason"?[=:] ?"?` + reason + `\b`)
	return re.MatchString(r.stdout.String()) || re.MatchString(r.stderr.String())
}

// TestCertificateBoundToken is T-1356: the real binary with the key set. Chat and stream in both families,
// over HTTP/1.1 and HTTP/2, with a bound token and its certificate succeed and the usage record says bound.
// The four refusals (no certificate, another certificate of the same authority, a certificate of another
// authority, an unbound token under the flag) are 401 with a body equal to that of a wrong token, and their reasons
// are in the log. A kept connection serves two tokens. The private key of the client is nowhere in the output.
func TestCertificateBoundToken(t *testing.T) {
	t.Parallel()
	r := startBoundRig(t, opts{level: "debug"}, true, true, true)

	t.Run("the start line", func(t *testing.T) {
		if !strings.Contains(r.stdout.String()+r.stderr.String(), "client certificates requested") {
			t.Error("the process did not log that the inference listener requests client certificates")
		}
	})

	t.Run("a bound token and its certificate", func(t *testing.T) {
		want := 0
		for _, h2 := range []bool{false, true} {
			cl := r.client(&r.good, h2)
			for _, family := range []string{"openai", "anthropic"} {
				for _, stream := range []bool{false, true} {
					got := r.call(t, cl, family, r.token(r.good.thumbprint), stream)
					if got.status != 200 {
						t.Errorf("%s, stream %v, h2 %v: status %d\n%s", family, stream, h2, got.status, got.body)
						continue
					}
					if wantProto := map[bool]int{false: 1, true: 2}[h2]; got.proto != wantProto {
						t.Errorf("the request used HTTP/%d, the case is for HTTP/%d", got.proto, wantProto)
					}
					if stream && !strings.Contains(got.body, "data:") && !strings.Contains(got.body, "event:") {
						t.Errorf("%s: no stream in %.200s", family, got.body)
					}
					want++
				}
			}
		}
		rows := waitRows(t, r.db, r.tn.id, want)
		for _, row := range rows {
			if row["certificate_bound"] != true || row["principal_kind"] != "token" {
				t.Errorf("a usage record of a bound token: certificate_bound = %v, principal_kind = %v", row["certificate_bound"], row["principal_kind"])
			}
		}
	})

	t.Run("the four refusals are the refusal of a wrong token", func(t *testing.T) {
		wrong := r.call(t, r.client(&r.good, true), "openai", r.sign("ES256", "nobody-mapped", boundAudience), false)
		if wrong.status != 401 {
			t.Fatalf("a wrong token: status %d", wrong.status)
		}
		before := len(r.up.Requests())
		for _, c := range []struct {
			name, reason string
			cert         *boundCert
			token        string
		}{
			{"no certificate", "certificate_missing", nil, r.token(r.good.thumbprint)},
			{"another certificate of the same authority", "certificate_mismatch", &r.sibling, r.token(r.good.thumbprint)},
			{"a certificate of another authority", "certificate_untrusted", &r.stranger, r.token(r.stranger.thumbprint)},
			{"an unbound token under the flag", "certificate_binding_required", &r.good, r.token("")},
		} {
			for _, family := range []string{"openai", "anthropic"} {
				for _, h2 := range []bool{false, true} {
					got := r.call(t, r.client(c.cert, h2), family, c.token, false)
					if got.status != 401 {
						t.Errorf("%s (%s, h2 %v): status %d, want 401\n%s", c.name, family, h2, got.status, got.body)
						continue
					}
					if family == "openai" && got.normalised() != wrong.normalised() {
						t.Errorf("%s: the body differs from that of a wrong token:\n%s\nwrong token:\n%s", c.name, got.body, wrong.body)
					}
					for _, h := range []string{"X-Pandokos-Error", "Content-Type", "WWW-Authenticate"} {
						if family == "openai" && got.header.Get(h) != wrong.header.Get(h) {
							t.Errorf("%s: the header %s is %q, that of a wrong token is %q", c.name, h, got.header.Get(h), wrong.header.Get(h))
						}
					}
					if strings.Contains(got.body, "certificate") || strings.Contains(got.body, c.reason) {
						t.Errorf("%s: the body says why: %s", c.name, got.body)
					}
				}
			}
			testutil.Eventually(t, 5*time.Second, "the reason "+c.reason+" in the log", func() bool { return r.logged(c.reason) })
		}
		if n := len(r.up.Requests()) - before; n != 0 {
			t.Errorf("%d refused requests reached the provider", n)
		}
	})

	t.Run("a kept connection serves two tokens", func(t *testing.T) {
		cl := r.client(&r.good, false)
		a := r.call(t, cl, "openai", r.token(r.good.thumbprint), false)
		b := r.call(t, cl, "openai", r.token(r.good.thumbprint, func(c fakeidp.Claims) fakeidp.Claims { return c.With("jti", "second") }), false)
		if a.status != 200 || b.status != 200 {
			t.Fatalf("two tokens on one connection: %d and %d", a.status, b.status)
		}
		if !b.reused {
			t.Error("the second request did not reuse the connection: the case does not test a kept connection")
		}
		// The certificate belongs to the connection, the token to the request: a token bound to another
		// certificate, on the same connection, is refused, and the connection serves the next good one.
		c := r.call(t, cl, "openai", r.token(r.sibling.thumbprint), false)
		d := r.call(t, cl, "openai", r.token(r.good.thumbprint), false)
		if c.status != 401 || d.status != 200 || !d.reused {
			t.Errorf("a token of another certificate: %d; the next good one: %d (reused %v)", c.status, d.status, d.reused)
		}
	})

	t.Run("the private key of the client is nowhere", func(t *testing.T) {
		for _, c := range []boundCert{r.good, r.sibling, r.stranger} {
			line := firstKeyLine(c.keyPEM)
			if strings.Contains(r.stdout.String(), line) || strings.Contains(r.stderr.String(), line) {
				t.Error("a private key of a client is in the output of the process")
			}
			if strings.Contains(r.db.AllAuditText(t), line) {
				t.Error("a private key of a client is in an audit log")
			}
		}
		testutil.AssertNoCanary(t, "process output", r.stdout.String()+r.stderr.String())
	})

	t.Run("the audit rows of the refusals hold no certificate", func(t *testing.T) {
		text := r.db.AllAuditText(t)
		for _, c := range []boundCert{r.good, r.sibling, r.stranger} {
			for _, n := range c.needles() {
				if strings.Contains(text, n) {
					t.Errorf("an audit row holds %q of a client certificate", n)
				}
			}
		}
	})
}

// TestNoCertificateDataInTelemetry is T-1357: after accepted and refused bound requests no log line, metric or
// span holds a thumbprint (base64url or hexadecimal), a subject, a SPIFFE name or a serial number of a client
// certificate, or the fingerprint of an authority.
func TestNoCertificateDataInTelemetry(t *testing.T) {
	t.Parallel()
	col := otlptest.New(t)
	r := startBoundRig(t, opts{level: "debug", collector: col, otlpEndpoint: col.URL().String(), metricsPrometheus: true, exportInterval: metricsInterval, otlpTimeout: "5s"}, true, true, true)

	cl := r.client(&r.good, true)
	for i := 0; i < 3; i++ {
		if got := r.call(t, cl, "openai", r.token(r.good.thumbprint), false); got.status != 200 {
			t.Fatalf("an accepted request: %d\n%s", got.status, got.body)
		}
	}
	refusals := 0
	for _, c := range []struct {
		cert  *boundCert
		token string
	}{
		{nil, r.token(r.good.thumbprint)},
		{&r.sibling, r.token(r.good.thumbprint)},
		{&r.stranger, r.token(r.stranger.thumbprint)},
		{&r.good, r.token("")},
	} {
		if got := r.call(t, r.client(c.cert, true), "openai", c.token, false); got.status != 401 {
			t.Errorf("a refused request: %d", got.status)
		}
		refusals++
	}
	key, err := os.ReadFile(r.platformFile)
	if err != nil {
		t.Fatal(err)
	}
	scrape := func() string {
		code, text := r.scrapeAs(t, http.MethodGet, strings.TrimSpace(string(key)))
		if code != 200 {
			t.Fatalf("the scrape: status %d", code)
		}
		return text
	}
	testutil.Eventually(t, 30*time.Second, "spans and metrics at the collector", func() bool {
		return len(col.Spans()) > 0 && len(col.Metrics()) > 0
	})
	haystacks := map[string]string{"stdout": r.stdout.String(), "stderr": r.stderr.String(), "the scrape": scrape()}
	for _, s := range col.Spans() {
		b, _ := json.Marshal(s)
		haystacks["a span"] += string(b)
	}
	for _, rm := range col.Metrics() {
		b, _ := json.Marshal(rm)
		haystacks["the exported metrics"] += string(b)
	}
	var needles []string
	for _, c := range []boundCert{r.good, r.sibling, r.stranger} {
		needles = append(needles, c.needles()...)
	}
	needles = append(needles, authorityNeedles(r.authority)...)
	needles = append(needles, authorityNeedles(r.otherAuth)...)
	for where, text := range haystacks {
		for _, n := range needles {
			if n != "" && strings.Contains(text, n) {
				t.Errorf("%s carries %q of a client certificate", where, n)
			}
		}
	}
	if !strings.Contains(haystacks["stdout"], "authentication failed") {
		t.Error("the log has no authentication failure: the test looked at nothing")
	}
	if refusals != 4 {
		t.Fatal("the cases changed")
	}
	// The attempts of accepted tokens say whether they were bound, with no certificate in the value.
	if !regexp.MustCompile(`authn_binding="certificate"`).MatchString(haystacks["the scrape"]) {
		t.Errorf("the scrape has no authentication count with the binding certificate")
	}
}

// TestBoundTokenWithTheKeyOff is T-1358: with the key unset the listener never asks (the registration holds no
// authority here, so that the test depends on the key and not on the flags of the CLI): keys and unbound tokens
// work, a bound token is 401 with certificate_missing in the log, and there is no start line about client
// certificates.
func TestBoundTokenWithTheKeyOff(t *testing.T) {
	t.Parallel()
	r := startBoundRig(t, opts{level: "debug"}, false, false, false)

	if got := r.call(t, r.client(&r.good, true), "openai", r.token(""), false); got.status != 200 {
		t.Errorf("an unbound token: status %d\n%s", got.status, got.body)
	}
	_, key := r.newInferenceKey(t, r.tn.admin, r.tn.id)
	if got := r.call(t, r.client(&r.good, true), "openai", key, false); got.status != 200 {
		t.Errorf("a key: status %d\n%s", got.status, got.body)
	}
	// A bound token is refused whatever the client holds: the listener never asked, so no certificate came.
	for _, c := range []*boundCert{nil, &r.good} {
		got := r.call(t, r.client(c, true), "openai", r.token(r.good.thumbprint), false)
		if got.status != 401 {
			t.Errorf("a bound token with the key off: status %d, want 401\n%s", got.status, got.body)
		}
	}
	testutil.Eventually(t, 5*time.Second, "certificate_missing in the log", func() bool { return r.logged("certificate_missing") })
	for _, text := range []string{r.stdout.String(), r.stderr.String()} {
		if strings.Contains(text, "client certificates requested") {
			t.Error("the process logged the start line about client certificates with the key unset")
		}
	}
}

// firstKeyLine is the first line of the body of a PEM block: a line of the private key that no output may hold.
func firstKeyLine(pem []byte) string {
	lines := strings.Split(strings.TrimSpace(string(pem)), "\n")
	if len(lines) < 3 {
		return string(pem)
	}
	return lines[1]
}
