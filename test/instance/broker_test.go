package instance_test

// The brokered call on the composed binary (sprint 15.2): T-1738, T-1739, T-1741, T-1743 and T-1748.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const audience = "pandokos-broker"

var (
	reID    = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`)
	reHex32 = regexp.MustCompile(`[0-9a-f]{32}`)
)

func random() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// seen is a request the external API received, as one text.
type externalAPI struct {
	srv     *httptest.Server
	mu      sync.Mutex
	seen    []string
	headers []http.Header
	stalled chan struct{} // one value for each call that stalls
	release chan struct{}
}

// newExternalAPI is the API behind the connections. The last segment of the path says what it does: echo returns
// the credential it received in headers, unauthorized does it with 401, body returns it in the body, stall does not
// answer.
func newExternalAPI(t *testing.T) *externalAPI {
	a := &externalAPI{stalled: make(chan struct{}, 64), release: make(chan struct{})}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.seen = append(a.seen, fmt.Sprintf("%s %s %v %s", r.Method, r.RequestURI, r.Header, body))
		a.headers = append(a.headers, r.Header.Clone())
		a.mu.Unlock()
		credential := r.Header.Get("Authorization") + r.Header.Get("X-Api-Key")
		switch r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:] {
		case "echo":
			w.Header().Set("X-Echo", credential)
			w.Header().Set("Authorization", r.Header.Get("Authorization"))
			w.Header().Set("Location", "https://api.example.test/?k="+credential)
		case "unauthorized":
			w.Header().Set("Www-Authenticate", "Bearer got="+credential)
			w.WriteHeader(http.StatusUnauthorized)
		case "body":
			_, _ = io.WriteString(w, credential)
		case "stall":
			a.stalled <- struct{}{}
			select {
			case <-a.release:
			case <-r.Context().Done():
			}
		default:
			_, _ = io.WriteString(w, "external")
		}
	}))
	t.Cleanup(a.srv.Close)
	t.Cleanup(func() { close(a.release) })
	return a
}

// awaitStall waits until a call stalls at the external API.
func (a *externalAPI) awaitStall(t *testing.T) {
	t.Helper()
	select {
	case <-a.stalled:
	case <-time.After(20 * time.Second):
		t.Fatal("no call reached the external API")
	}
}

func (a *externalAPI) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.seen)
}

func (a *externalAPI) last(t *testing.T) http.Header {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.headers) == 0 {
		t.Fatal("the external API received nothing")
	}
	return a.headers[len(a.headers)-1]
}

// bench is an installation with the broker on, TLS on both listeners and a certificate of the client asked for.
type bench struct {
	t      *testing.T
	db     *dbtest.Database
	env    []string
	inst   *instance.Installation
	proc   *instance.Process
	idp    *fakeidp.Server
	api    *externalAPI
	ca     *testcert.CA
	pool   *x509.CertPool
	caFile string
	admin  string // the key file of the platform
}

func writeFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func newBench(t *testing.T, extra ...string) *bench {
	t.Helper()
	b := &bench{t: t, db: dbtest.New(t), idp: fakeidp.Start(t, fakeidp.Options{}), api: newExternalAPI(t)}
	var err error
	if b.ca, err = testcert.NewCA(2 * time.Hour); err != nil {
		t.Fatal(err)
	}
	cert, key, err := b.ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := writeFile(t, "server.pem", cert), writeFile(t, "server.key", key)
	b.caFile = writeFile(t, "authority.pem", b.ca.CertPEM())
	b.pool = x509.NewCertPool()
	b.pool.AppendCertsFromPEM(b.ca.CertPEM())
	b.env = append(append(b.db.Env(t), instance.VerboseEnv()...), "PANDOKOS_SHUTDOWN_DRAIN_TIMEOUT=2s",
		"PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost", "PANDOKOS_UPSTREAM_TLS_CA_FILE="+b.idp.CAFile(),
		"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+certFile, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+keyFile,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE=true",
		"PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+certFile, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+keyFile)
	b.env = append(b.env, instance.BrokerEnv()...)
	b.env = append(b.env, extra...)
	b.inst = instance.NewInstallation(instance.Build(t), b.env)
	if code, out, errs := b.inst.Run(t, nil, "migrate"); code != 0 {
		t.Fatalf("migrate: exit %d\n%s%s", code, out, errs)
	}
	b.admin = b.inst.Init(t)
	b.proc = b.serve()
	return b
}

// client is a client of a listener, with a certificate when one is given.
func (b *bench) client(certificate ...tls.Certificate) *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: b.pool, Certificates: certificate}}
	b.t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Timeout: 20 * time.Second, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// serve starts a server with the environment of the installation and the extra variables, and waits for it.
func (b *bench) serve(extra ...string) *instance.Process {
	b.t.Helper()
	p := b.inst.Serve(b.t, extra...)
	p.Scheme, p.Client, p.CAFile = "https", b.client(), b.caFile
	p.Ready(b.t)
	return p
}

func (b *bench) cli(keyFile string, args ...string) string {
	b.t.Helper()
	code, out, errs := b.proc.CLI(b.t, keyFile, args...)
	if code != 0 {
		b.t.Fatalf("%s: exit %d\n%s%s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

func (b *bench) id(out string) string {
	b.t.Helper()
	m := reID.FindStringSubmatch(out)
	if m == nil {
		b.t.Fatalf("no ID in:\n%s", out)
	}
	return m[1]
}

func (b *bench) secretOf(file string) string {
	b.t.Helper()
	v, err := os.ReadFile(file)
	if err != nil {
		b.t.Fatal(err)
	}
	s := strings.TrimSpace(string(v))
	b.inst.Canaries.Add(s)
	return s
}

// organization is a tenant with its organization and the key files of both administrators.
type organization struct{ name, orgKey, tenant, admin string }

func (b *bench) organization(name string) organization {
	b.t.Helper()
	dir := b.t.TempDir()
	o := organization{name: "org-" + name, orgKey: filepath.Join(dir, "organization.key"), admin: filepath.Join(dir, "tenant.key")}
	b.cli(b.admin, "organization", "create", "--max-tenants", "5", "--administrator-key-out", o.orgKey, o.name)
	o.tenant = b.id(b.cli(o.orgKey, "tenant", "create", "--organization", o.name, "--admin-key-out", o.admin, "tenant-"+name))
	b.secretOf(o.orgKey)
	b.secretOf(o.admin)
	return o
}

// account creates a service account with the role and returns its ID and its key.
func (b *bench) account(o organization, name, role string) (id, key string) {
	b.t.Helper()
	id = b.id(b.cli(o.admin, "service-account", "create", "--tenant", o.tenant, "--role", role, name))
	file := filepath.Join(b.t.TempDir(), name+".key")
	b.cli(o.admin, "key", "create", "--tenant", o.tenant, "--service-account", id, "--key-out", file)
	return id, b.secretOf(file)
}

// connection creates a connection and, when value is not empty, writes its credential.
func (b *bench) connection(o organization, name, value string, flags ...string) {
	b.t.Helper()
	b.cli(o.admin, append(append([]string{"connection", "create", "--tenant", o.tenant}, flags...), name)...)
	if value != "" {
		b.cli(o.admin, "connection", "set-credential", "--tenant", o.tenant, "--secret-file", writeFile(b.t, "secret", []byte(value)), name)
	}
}

// answer is what a caller got.
type answer struct {
	status int
	header http.Header
	body   string
}

func (b *bench) call(c *http.Client, p *instance.Process, method, path, presented, body string) answer {
	b.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, "https://"+p.Inference+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if presented != "" {
		req.Header.Set("Authorization", "Bearer "+presented)
	}
	resp, err := c.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	return answer{resp.StatusCode, resp.Header, string(got)}
}

func (b *bench) get(path, presented string) answer {
	b.t.Helper()
	return b.call(b.proc.Client, b.proc, http.MethodGet, path, presented, "")
}

func expect(t *testing.T, what string, a answer, status int, code string) {
	t.Helper()
	if a.status != status || a.header.Get("X-Pandokos-Error") != code {
		t.Errorf("%s: %d %q, want %d %q\n%s", what, a.status, a.header.Get("X-Pandokos-Error"), status, code, a.body)
	}
}

// T-1738: a connection made through the administration API, its credential written, an account admitted; calls with a
// key and with a token of an issuer arrive with the credential; who may not call is refused.
func TestBrokeredCallEndToEnd(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	o, other := b.organization("a"), b.organization("b")
	account, key := b.account(o, "adapter", "connection-user")
	_, otherKey := b.account(other, "adapter", "connection-user")
	value := "upstream-" + random()
	b.inst.Canaries.Add(value)
	b.connection(o, "crm", value, "--base-url", b.api.srv.URL+"/api", "--private", "--scheme", "bearer", "--service-account", "adapter")
	_ = account

	a := b.get("/-/connections/crm/items?page=2", key)
	expect(t, "a key", a, 200, "")
	if a.body != "external" || len(a.header.Get("X-Pandokos-Request-Id")) != 32 {
		t.Errorf("a key: %q %v", a.body, a.header)
	}
	if got := b.api.last(t).Get("Authorization"); got != "Bearer "+value {
		t.Error("the external API did not get the connection's credential")
	}

	authorities := writeFile(t, "clients.pem", b.ca.CertPEM())
	issuer := b.id(b.cli(o.orgKey, "organization-issuer", "create", "--organization", o.name, "--name", "idp", "--issuer", b.idp.Issuer(),
		"--audience", audience, "--client-ca-file", authorities))
	b.cli(o.admin, "subject-mapping", "create", "--tenant", o.tenant, "--issuer", issuer, "--subject", "workload", "--service-account", account)
	claims := b.idp.Standard("workload", audience, 10*time.Minute)
	token := b.idp.Sign("ES256", claims)
	b.inst.Canaries.Add(token)
	before := b.api.count()
	expect(t, "a token of the issuer", b.get("/-/connections/crm", token), 200, "")
	if b.api.count() != before+1 || b.api.last(t).Get("Authorization") != "Bearer "+value {
		t.Error("the call with a token did not arrive with the credential")
	}

	certPEM, keyPEM, err := b.ca.IssueClient([]string{"spiffe://cluster.example.test/ns/a/sa/adapter"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	thumbprint, err := testcert.Thumbprint(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	bound := b.idp.Sign("ES256", b.idp.Standard("workload", audience, 10*time.Minute).WithConfirmation(thumbprint))
	b.inst.Canaries.Add(bound)
	expect(t, "a bound token with its certificate", b.call(b.client(pair), b.proc, "GET", "/-/connections/crm", bound, ""), 200, "")
	before = b.api.count()
	expect(t, "a bound token without it", b.get("/-/connections/crm", bound), 401, "unauthenticated")

	expect(t, "an organization key", b.get("/-/connections/crm", b.secretOf(o.orgKey)), 401, "unauthenticated")
	expect(t, "a platform key", b.get("/-/connections/crm", b.secretOf(b.admin)), 401, "unauthenticated")
	expect(t, "another tenant's key", b.get("/-/connections/crm", otherKey), 404, "connection_not_found")
	if b.api.count() != before {
		t.Error("a refused call reached the external API")
	}
}

// The two methods by which a CalDAV calendar is read, on the composed binary: the request and the 207 pass intact, and
// the record in the database, the line and the exported metric name the method.
func TestBrokerCalendarMethods(t *testing.T) {
	t.Parallel()
	const answered = `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/home/</d:href></d:response></d:multistatus>`
	type arrived struct{ method, depth, authorization, body string }
	requests := make(chan arrived, 8)
	calendar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- arrived{r.Method, r.Header.Get("Depth"), r.Header.Get("Authorization"), string(body)}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, answered)
	}))
	t.Cleanup(calendar.Close)
	collector := otlptest.New(t)
	b := newBench(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	value := "calendar-" + random()
	b.inst.Canaries.Add(value)
	b.connection(o, "calendar", value, "--base-url", calendar.URL, "--private", "--scheme", "bearer", "--all-service-accounts")

	bodies := map[string]string{
		"PROPFIND": `<d:propfind xmlns:d="DAV:"><d:prop><d:displayname/></d:prop></d:propfind>`,
		"REPORT":   `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"><c:filter/></c:calendar-query>`,
	}
	for method, body := range bodies {
		req, err := http.NewRequestWithContext(context.Background(), method, "https://"+b.proc.Inference+"/-/connections/calendar/home/", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Depth", "1")
		resp, err := b.proc.Client.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusMultiStatus || string(got) != answered {
			t.Fatalf("%s: %d %q %v, want 207 as the API sent it", method, resp.StatusCode, got, err)
		}
		if n := len(requests); n != 1 {
			t.Fatalf("%s: the external API received %d requests, want 1", method, n)
		}
		if r := <-requests; r != (arrived{method, "1", "Bearer " + value, body}) {
			t.Errorf("%s: the request did not arrive as sent with the credential of the connection: %s, Depth %q, %q", method, r.method, r.depth, r.body)
		}
		if n := b.db.Count(t, `SELECT count(*)::int FROM pandokos.connection_call WHERE method = $1 AND request_id = $2`, method,
			resp.Header.Get("X-Pandokos-Request-Id")); n != 1 {
			t.Errorf("%s: %d records of the call, want 1", method, n)
		}
	}

	if code := b.proc.Stop(t); code != 0 {
		t.Errorf("serve exited %d", code)
	}
	logged := map[any]int{}
	for _, l := range b.proc.Stdout.Find(t, "brokered call") {
		logged[l["method"]]++
	}
	var metrics strings.Builder
	for _, m := range collector.Metrics() {
		if text := m.String(); strings.Contains(text, "pandokos.broker.call.duration") {
			metrics.WriteString(text)
		}
	}
	for method := range bodies {
		if logged[method] != 1 {
			t.Errorf("%s: the lines of the calls by method are %v", method, logged)
		}
		if !strings.Contains(metrics.String(), `"`+method+`"`) {
			t.Errorf("%s is not in the exported metric", method)
		}
	}
}

// T-1739: off, /-/ answers what the gateway answers for a path it has not; on, a process without the gateway role
// serves nothing of the broker.
func TestBrokerSwitch(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	enabled := func(p *instance.Process) int { return len(p.Stdout.Find(t, "brokered calls enabled")) }
	if n := enabled(b.proc); n != 1 {
		t.Errorf("on: %d lines of brokered calls enabled, want 1", n)
	}
	expect(t, "on", b.get("/-/connections/x", ""), 401, "unauthenticated")

	off := b.serve("PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=false")
	mask := func(a answer) string {
		return fmt.Sprint(a.status, a.header.Get("X-Pandokos-Error"), a.header.Get("Content-Type"), reHex32.ReplaceAllString(a.body, "-"))
	}
	unknown := b.call(off.Client, off, "GET", "/no-such-path", "", "")
	got := b.call(off.Client, off, "GET", "/-/connections/x", "", "")
	if got.status != 404 || mask(got) != mask(unknown) {
		t.Errorf("off: %s, the gateway's 404 is %s", mask(got), mask(unknown))
	}
	if enabled(off) != 0 {
		t.Error("off: the broker was built")
	}

	admin := b.inst.Bin.Serve(t, b.env, "--role", "admin")
	admin.Scheme, admin.Client, admin.CAFile = "https", b.client(), b.caFile
	admin.Ready(t)
	if enabled(admin) != 0 {
		t.Error("without the gateway role the broker was built")
	}
	req, _ := http.NewRequestWithContext(context.Background(), "GET", "https://"+admin.Admin+"/-/connections/x", nil)
	resp, err := admin.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 && resp.StatusCode != 401 {
		t.Errorf("the administration listener answers %d on /-/", resp.StatusCode)
	}
}

// T-1741: a cell pinned to one organization refuses the key of another on a brokered path as it does on inference.
func TestBrokerPinnedCell(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	b.connection(o, "crm", "value-"+random(), "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	// The cell starts while the database holds its tenant only; the other one comes after.
	tid, err := tenant.ParseID(o.tenant)
	if err != nil {
		t.Fatal(err)
	}
	cell := b.serve("PANDOKOS_TENANCY_PINNED_ORGANIZATION=" + b.db.OrganizationOf(t, tid).String())
	other := b.organization("b")
	_, otherKey := b.account(other, "adapter", "connection-user")
	b.connection(other, "crm", "value-"+random(), "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	expect(t, "not pinned", b.get("/-/connections/crm", otherKey), 200, "")

	expect(t, "the tenant of the cell", b.call(cell.Client, cell, "GET", "/-/connections/crm", key, ""), 200, "")
	before := b.api.count()
	inference := b.call(cell.Client, cell, "POST", "/openai/v1/chat/completions", otherKey, `{"model":"openai/x","messages":[]}`)
	brokered := b.call(cell.Client, cell, "GET", "/-/connections/crm", otherKey, "")
	if inference.status < 400 || brokered.status != inference.status || brokered.header.Get("X-Pandokos-Error") != inference.header.Get("X-Pandokos-Error") {
		t.Errorf("another tenant: brokered %d %q, inference %d %q", brokered.status, brokered.header.Get("X-Pandokos-Error"),
			inference.status, inference.header.Get("X-Pandokos-Error"))
	}
	if b.api.count() != before {
		t.Error("the refused call reached the external API")
	}
}

// tables is the text of every row of every table of the schema.
func (b *bench) tables() string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	super := b.db.Super(b.t)
	// A text kept in a bytea column is written as text, not as hexadecimal digits that hide it.
	if _, err := super.Exec(ctx, `SET bytea_output = 'escape'`); err != nil {
		b.t.Fatal(err)
	}
	var names string
	if err := super.QueryRow(ctx, `SELECT string_agg(table_name::text, ',' ORDER BY table_name) FROM information_schema.tables
		WHERE table_schema = 'pandokos' AND table_type = 'BASE TABLE'`).Scan(&names); err != nil {
		b.t.Fatal(err)
	}
	var out strings.Builder
	for name := range strings.SplitSeq(names, ",") {
		var rows string
		if err := super.QueryRow(ctx, `SELECT coalesce(string_agg(to_jsonb(t)::text, ' '), '') FROM pandokos."`+name+`" t`).Scan(&rows); err != nil {
			b.t.Fatalf("%s: %v", name, err)
		}
		out.WriteString(name + ": " + rows + "\n")
	}
	return out.String()
}

// T-1743: a canary credential of each scheme and the callers' keys through successes and failures: the credential is
// in no header returned, no body Pandokos made, no log line, span, metric or row; the Pandokos key is in nothing the
// external API received, nor in those outputs. A body of the external API that echoes the credential returns it:
// the residual of the design.
func TestBrokerCanary(t *testing.T) {
	t.Parallel()
	collector := otlptest.New(t)
	b := newBench(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s", "PANDOKOS_CREDENTIAL_BROKER_CALL_TIMEOUT=2s",
		"PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT=1", "PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_REQUEST_BODY_BYTES=1024")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	_, powerless := b.account(o, "powerless", "inference")

	var values, returned []string // the canaries; what the caller was given that must hold none
	record := func(what string, a answer, status int, code string) {
		t.Helper()
		expect(t, what, a, status, code)
		returned = append(returned, fmt.Sprint(a.header))
		if a.header.Get("X-Pandokos-Error") != "" {
			returned = append(returned, a.body)
		}
	}
	// An answer is sent before the call gives back its place, the only one here: on a loaded machine the next call can
	// come in between.
	settled := func(do func() answer) answer {
		got := do()
		for end := time.Now().Add(10 * time.Second); got.status == 503 && time.Now().Before(end); got = do() {
			time.Sleep(50 * time.Millisecond)
		}
		return got
	}
	for name, flags := range map[string][]string{
		"header": {"--scheme", "api_key_header", "--header-name", "x-api-key"},
		"bearer": {"--scheme", "bearer"},
		"basic":  {"--scheme", "basic", "--username", "alice"},
	} {
		value := "canary-" + name + "-" + random()
		b.inst.Canaries.Add(value)
		b.inst.Canaries.Add(base64.StdEncoding.EncodeToString([]byte("alice:" + value)))
		values = append(values, value, base64.StdEncoding.EncodeToString([]byte("alice:"+value)))
		b.connection(o, name, value, append([]string{"--base-url", b.api.srv.URL, "--private", "--all-service-accounts"}, flags...)...)
		path := "/-/connections/" + name
		record(name+" success", b.get(path+"/x", key), 200, "")
		record(name+" echoed in a header", b.get(path+"/echo", key), 200, "")
		record(name+" 401 of the API", b.get(path+"/unauthorized", key), 401, "")
		echoed := b.get(path+"/body", key)
		if !strings.Contains(echoed.body, value) && !strings.Contains(echoed.body, base64.StdEncoding.EncodeToString([]byte("alice:"+value))) {
			t.Errorf("%s: a body of the API is not returned as it is", name)
		}
		record(name+" timeout", b.get(path+"/stall", key), 504, "upstream_timeout")
		b.api.awaitStall(t)

		done := make(chan struct{})
		go func() {
			defer close(done)
			req, _ := http.NewRequest("GET", "https://"+b.proc.Inference+path+"/stall", nil)
			req.Header.Set("Authorization", "Bearer "+key)
			if resp, err := b.proc.Client.Do(req); err == nil {
				resp.Body.Close()
			}
		}()
		b.api.awaitStall(t)
		record(name+" no room", b.get(path, key), 503, "unavailable")
		<-done

		record(name+" unauthenticated", b.get(path, key+"x"), 401, "unauthenticated")
		record(name+" invalid", b.get(path+"/%2e%2e", key), 400, "invalid_request")
		record(name+" method", b.call(b.proc.Client, b.proc, "PROPPATCH", path, key, ""), 405, "invalid_request")
		record(name+" forbidden", b.get(path, powerless), 403, "forbidden")
		record(name+" too large", settled(func() answer {
			return b.call(b.proc.Client, b.proc, "POST", path, key, strings.Repeat("a", 2048))
		}), 413, "request_too_large")
	}
	record("not a connection", b.get("/-/other", key), 404, "not_found")
	record("absent", settled(func() answer { return b.get("/-/connections/absent", key) }), 404, "connection_not_found")
	b.connection(o, "bare", "", "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	record("no credential", b.get("/-/connections/bare", key), 409, "no_credential")
	other := "canary-other-" + random()
	b.inst.Canaries.Add(other)
	values = append(values, other)
	b.connection(o, "off", other, "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts", "--disabled")
	record("disabled", b.get("/-/connections/off", key), 409, "connection_disabled")
	b.connection(o, "inside", other, "--base-url", "https://localhost:9", "--scheme", "bearer", "--all-service-accounts")
	record("destination", b.get("/-/connections/inside", key), 403, "destination_not_allowed")
	nobody, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := nobody.Addr().String()
	_ = nobody.Close()
	release, err := testutil.ReservePort(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	b.connection(o, "gone", other, "--base-url", "http://"+address, "--private", "--scheme", "bearer", "--all-service-accounts")
	record("unreachable", b.get("/-/connections/gone", key), 502, "upstream_unreachable")
	b.cli(b.admin, "tenant", "suspend", "--reason", "canary", o.tenant)
	testutil.Eventually(t, 10*time.Second, "the suspension", func() bool { return b.get("/-/connections/bearer", key).status == 403 })
	record("suspended", b.get("/-/connections/bearer", key), 403, "tenant_suspended")

	if code := b.proc.Stop(t); code != 0 {
		t.Errorf("serve exited %d", code)
	}
	var spans, metrics strings.Builder
	for _, s := range collector.Spans() {
		fmt.Fprintln(&spans, s.String())
	}
	for _, m := range collector.Metrics() {
		fmt.Fprintln(&metrics, m.String())
	}
	if !strings.Contains(spans.String(), "/-/connections") || !strings.Contains(metrics.String(), "pandokos.broker.call.duration") {
		t.Error("no span or no metric of a brokered call was exported")
	}
	if len(b.proc.Stdout.Find(t, "brokered call")) == 0 {
		t.Error("no line of a brokered call")
	}
	outputs := map[string]string{
		"what the caller was given": strings.Join(returned, "\n"),
		"the log":                   b.proc.Stdout.String() + b.proc.Stderr.String(),
		"the spans":                 spans.String(),
		"the metrics":               metrics.String(),
		"the tables":                b.tables(),
	}
	for place, text := range outputs {
		for i, v := range values {
			if strings.Contains(text, v) {
				t.Errorf("%s holds the canary credential %d", place, i)
			}
		}
		if strings.Contains(text, key) || strings.Contains(text, powerless) {
			t.Errorf("%s holds a Pandokos key", place)
		}
	}
	b.api.mu.Lock()
	defer b.api.mu.Unlock()
	for _, got := range b.api.seen {
		if strings.Contains(got, key) {
			t.Error("the external API received the Pandokos key")
		}
	}
}

// TestBrokerTenantShare (F-43): a tenant whose calls hold its share of the places gets 503, and another tenant's call
// through its own connection is served by the same instance.
func TestBrokerTenantShare(t *testing.T) {
	t.Parallel()
	const share = 2
	b := newBench(t, "PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT=4", "PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT_PER_TENANT=2")
	busy, neighbour := b.organization("busy"), b.organization("neighbour")
	keys := map[string]string{}
	for _, o := range []organization{busy, neighbour} {
		_, keys[o.name] = b.account(o, "adapter", "connection-user")
		b.connection(o, "crm", "value-"+random(), "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	}
	for range share {
		req, _ := http.NewRequest("GET", "https://"+b.proc.Inference+"/-/connections/crm/stall", nil)
		req.Header.Set("Authorization", "Bearer "+keys[busy.name])
		client := b.client()
		go func() {
			if resp, err := client.Do(req); err == nil {
				resp.Body.Close()
			}
		}()
		b.api.awaitStall(t)
	}
	expect(t, "over the share of the tenant", b.get("/-/connections/crm", keys[busy.name]), 503, "unavailable")
	if a := b.get("/-/connections/crm", keys[neighbour.name]); a.status != 200 || a.body != "external" {
		t.Errorf("the neighbour: %d %s", a.status, a.body)
	}
}

// T-1748: with every slot held by a stalled API, inference on the same listener is answered and no connection of the
// database pool is held.
func TestBrokerStarvation(t *testing.T) {
	t.Parallel()
	const slots = 8
	b := newBench(t, "PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT=8", "PANDOKOS_DATABASE_GATEWAY_MAX_CONNECTIONS=2")
	up := fakeprovider.New(t)
	b.cli(b.admin, "endpoint", "update", "--base-url", up.URL(), "--private", "openai", "default")
	b.cli(b.admin, "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelBasic)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	_, inference := b.account(o, "workload", "inference")
	credential := "synthetic-starvation-" + random()
	b.inst.Canaries.Add(credential)
	up.Accept(credential)
	b.cli(o.admin, "credential", "create", "--tenant", o.tenant, "--provider", "openai", "--secret-file", writeFile(t, "provider", []byte(credential)), "main")
	b.connection(o, "crm", "value-"+random(), "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")

	for range slots {
		req, _ := http.NewRequest("GET", "https://"+b.proc.Inference+"/-/connections/crm/stall", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		client := b.client()
		go func() {
			if resp, err := client.Do(req); err == nil {
				resp.Body.Close()
			}
		}()
	}
	for i := range slots {
		select {
		case <-b.api.stalled:
		case <-time.After(20 * time.Second):
			t.Fatalf("%d calls of %d reached the external API", i, slots)
		}
	}
	expect(t, "one more", b.get("/-/connections/crm", key), 503, "unavailable")
	for range 5 {
		if status, body := b.proc.Call(t, inference, fakeprovider.ModelBasic); status != 200 {
			t.Fatalf("inference while every slot is held: %d %s", status, body)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	super := b.db.Super(t)
	testutil.Eventually(t, 10*time.Second, "no connection of the gateway role to be busy", func() bool {
		var busy int
		err := super.QueryRow(ctx, `SELECT count(*)::int FROM pg_catalog.pg_stat_activity
			WHERE datname = current_database() AND usename = $1 AND state <> 'idle'`, b.db.User("gateway")).Scan(&busy)
		return err == nil && busy == 0
	})
}
