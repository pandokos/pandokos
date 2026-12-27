package call_test

// The helpers of the pipeline's tests: a fake external API that records what it receives, and a broker over it with
// a real guard, fake ports behind the interfaces of the handler and a real HTTP server in front. No database.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/test/testutil"
)

// long is the longest a test waits for an event before it fails; no test waits for it when it passes.
const long = 10 * time.Second

// random is a value made at run time.
func random(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

// await receives from ch or fails.
func await[T any](t testing.TB, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(long):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// received is one request as the external API got it.
type received struct {
	Line   string // the request line as on the wire: method, target and protocol
	Method string
	Host   string
	Header http.Header
	Body   []byte // what the handler of the API read
}

// fakeAPI is the external API.
type fakeAPI struct {
	srv *httptest.Server

	mu     sync.Mutex
	reqs   []*received
	handle func(w http.ResponseWriter, r *http.Request)
}

// newAPI starts a plain external API on loopback.
func newAPI(t testing.TB) *fakeAPI { return startAPI(t, false) }

// newTLSAPI starts an external API with the certificate of the test server, for example.com and 127.0.0.1.
func newTLSAPI(t testing.TB) *fakeAPI { return startAPI(t, true) }

func startAPI(t testing.TB, tls bool) *fakeAPI {
	t.Helper()
	a := &fakeAPI{}
	a.srv = httptest.NewUnstartedServer(http.HandlerFunc(a.serve))
	a.srv.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError)
	if tls {
		a.srv.StartTLS()
	} else {
		a.srv.Start()
	}
	t.Cleanup(a.srv.Close)
	return a
}

type teeBody struct {
	io.ReadCloser
	a   *fakeAPI
	rec *received
}

func (b teeBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.a.mu.Lock()
	defer b.a.mu.Unlock()
	if len(b.rec.Body) < 1<<20 {
		b.rec.Body = append(b.rec.Body, p[:n]...)
	}
	return n, err
}

func (a *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	rec := &received{Line: r.Method + " " + r.RequestURI + " " + r.Proto, Method: r.Method, Host: r.Host, Header: r.Header.Clone()}
	a.mu.Lock()
	a.reqs = append(a.reqs, rec)
	h := a.handle
	a.mu.Unlock()
	r.Body = teeBody{r.Body, a, rec}
	if h == nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "ok")
		return
	}
	h(w, r)
}

// script sets what the API does with the next requests.
func (a *fakeAPI) script(h func(w http.ResponseWriter, r *http.Request)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.handle = h
}

// reply makes the API answer the next requests with the status, the header and the body.
func (a *fakeAPI) reply(status int, header http.Header, body string) {
	a.script(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		for k, v := range header {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func (a *fakeAPI) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.reqs)
}

// last returns a copy of the last request received.
func (a *fakeAPI) last(t testing.TB) received {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.reqs) == 0 {
		t.Fatal("the API received nothing")
	}
	r := *a.reqs[len(a.reqs)-1]
	r.Body = slices.Clone(r.Body)
	return r
}

// base is the address of a connection to the API under /base.
func (a *fakeAPI) base() *url.URL {
	u, err := url.Parse(a.srv.URL + "/base")
	if err != nil {
		panic(err)
	}
	return u
}

// fakeAuth accepts the presented values of its map.
type fakeAuth struct {
	mu         sync.Mutex
	principals map[string]authz.Principal
	err        error // when set, the answer to every value
}

type failureDetail = struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string }

type authFailure struct{ d failureDetail }

func (f *authFailure) Error() string         { return "test: refused" }
func (f *authFailure) Unwrap() error         { return authz.ErrUnauthenticated }
func (f *authFailure) Detail() failureDetail { return f.d }

func (a *fakeAuth) Authenticate(_ context.Context, presented string, _ []*x509.Certificate) (authz.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return authz.Principal{}, a.err
	}
	p, ok := a.principals[presented]
	if !ok {
		return authz.Principal{}, &authFailure{failureDetail{Reason: "unknown_key", KeyID: "kid-unknown", TenantID: tenantA.String()}}
	}
	return p, nil
}

func (a *fakeAuth) set(presented string, p authz.Principal) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.principals[presented] = p
}

var tenantA = func() tenant.ID {
	id, err := tenant.ParseID("0192f0f0-0000-7000-8000-00000000000a")
	if err != nil {
		panic(err)
	}
	return id
}()

// caller is a service account of tenant A that holds connection:use.
func caller() authz.Principal {
	return authz.Principal{Kind: authz.KindServiceAccount, ID: "0192f0f0-0000-7000-8000-0000000000a1", Name: "adapter",
		KeyID: "kid-adapter", TenantID: tenantA, TenantName: "tenant-a", TenantState: "active", Roles: []string{perm.RoleUser}}
}

type conn struct {
	resolved call.Resolved
	err      error
}

// fakeConns holds the connections of the broker by name.
type fakeConns struct {
	mu    sync.Mutex
	conns map[string]conn
	calls int
	panic any
	marks []call.Resolved // what Refused was called with
}

func (c *fakeConns) Resolve(_ context.Context, _ authz.Principal, _, name string) (call.Resolved, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.panic != nil {
		panic(c.panic)
	}
	e, ok := c.conns[name]
	if !ok {
		return call.Resolved{}, call.ErrNotFound
	}
	return e.resolved, e.err
}

func (c *fakeConns) Refused(_ context.Context, tid tenant.ID, _ string, v call.Resolved) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if tid == tenantA {
		c.marks = append(c.marks, v)
	}
}

func (c *fakeConns) refused() []call.Resolved {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.marks)
}

func (c *fakeConns) set(name string, e conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conns[name] = e
}

func (c *fakeConns) resolves() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// fakeRecorder keeps the records of calls.
type fakeRecorder struct {
	mu       sync.Mutex
	calls    []call.Call
	err      error
	panic    any
	onRecord func()
}

func (r *fakeRecorder) Record(_ context.Context, c call.Call) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.onRecord != nil {
		r.onRecord()
	}
	if r.panic != nil {
		panic(r.panic)
	}
	if r.err != nil {
		return r.err
	}
	r.calls = append(r.calls, c)
	return nil
}

func (r *fakeRecorder) set(err error, p any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err, r.panic = err, p
}

func (r *fakeRecorder) records() []call.Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

type fakeFailures struct {
	mu  sync.Mutex
	got []call.AuthFailure
}

func (f *fakeFailures) Record(_ context.Context, a call.AuthFailure) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, a)
	return true
}

type fakeMetrics struct {
	mu     sync.Mutex
	got    []call.Observation
	active int64
}

func (m *fakeMetrics) Observe(o call.Observation) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got = append(m.got, o)
}

func (m *fakeMetrics) Active(d int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active += d
}

func (m *fakeMetrics) snapshot() ([]call.Observation, int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.got), m.active
}

// broker is a handler behind a real server, with everything it talks to.
type broker struct {
	srv      *httptest.Server
	api      *fakeAPI
	auth     *fakeAuth
	conns    *fakeConns
	rec      *fakeRecorder
	failures *fakeFailures
	metrics  *fakeMetrics
	logs     *testutil.LogBuffer
	spans    *tracetest.SpanRecorder
	tracer   *sdktrace.TracerProvider
	guard    *egress.Guard

	key, secret string // the caller's Pandokos credential and the credential of the connection "crm"
	done        chan struct{}
}

var loopback = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}

// newBroker builds a broker whose connection "crm" is private, at api.base(), with the scheme bearer. mutate
// changes the options of the handler.
func newBroker(t testing.TB, api *fakeAPI, mutate ...func(*call.Options)) *broker {
	t.Helper()
	b := &broker{api: api, auth: &fakeAuth{principals: map[string]authz.Principal{}}, conns: &fakeConns{conns: map[string]conn{}},
		rec: &fakeRecorder{}, failures: &fakeFailures{}, metrics: &fakeMetrics{}, logs: &testutil.LogBuffer{},
		key: random("caller"), secret: random("upstream"), done: make(chan struct{}, 8192)}
	b.tracer, b.spans = testutil.SpanRecorder(t)
	b.guard = testutil.TestGuard(t)
	b.auth.set(b.key, caller())
	b.conns.set("crm", conn{resolved: b.resolved("crm", connection.Scheme{Type: connection.SchemeBearer}, b.secret)})
	o := call.Options{
		Logger: slog.New(slog.NewJSONHandler(b.logs, &slog.HandlerOptions{Level: slog.LevelDebug})), Authenticator: b.auth, Failures: b.failures,
		Connections: b.conns, Recorder: b.rec, Public: b.guard.Transport(false), Private: b.guard.Within(loopback),
		Timeout: 5 * time.Second, MaxDuration: 30 * time.Second, MaxRequestBodyBytes: 1 << 20, MaxConcurrent: 128, MaxConcurrentPerTenant: 128,
		Tracer: b.tracer, Metrics: b.metrics,
	}
	for _, m := range mutate {
		m(&o)
	}
	h, err := call.New(o)
	if err != nil {
		t.Fatalf("call.New: %v", err)
	}
	b.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { b.done <- struct{}{} }()
		h.ServeHTTP(w, r)
	}))
	b.srv.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError)
	b.srv.Start()
	t.Cleanup(b.srv.Close)
	return b
}

func (b *broker) resolved(name string, s connection.Scheme, value string) call.Resolved {
	return call.Resolved{ID: "0192f0f0-0000-7000-8000-0000000000c1", Name: name, Base: b.api.base(), Private: true, Scheme: s, Secret: secret.New(value)}
}

// connect sets the connection "crm" to a base address and a class.
func (b *broker) connect(base *url.URL, private bool) {
	r := b.resolved("crm", connection.Scheme{Type: connection.SchemeBearer}, b.secret)
	r.Base, r.Private = base, private
	b.conns.set("crm", conn{resolved: r})
}

// finished waits for n handlers to return: after it their lines, spans and observations are written.
func (b *broker) finished(t testing.TB, n int) {
	t.Helper()
	for range n {
		await(t, b.done, "the handler to return")
	}
}

// answer is what the caller got.
type answer struct {
	Status  int
	Header  http.Header
	Trailer http.Header
	Body    []byte
	Err     error // the body could not be read whole
}

// problem returns the members of the problem of an answer of Pandokos.
func (a answer) problem(t testing.TB) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(a.Body, &m); err != nil {
		t.Fatalf("status %d: the body is not a problem: %q", a.Status, a.Body)
	}
	return m
}

var client = &http.Client{
	Transport: &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 128},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// request is a request of the caller to the broker, with its Pandokos credential.
func (b *broker) request(ctx context.Context, t testing.TB, method, target string, body io.Reader, header ...http.Header) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, b.srv.URL+target, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+b.key)
	req.Header.Set("User-Agent", "adapter/1.0")
	for _, h := range header {
		for k, v := range h {
			req.Header[k] = v
		}
	}
	return req
}

// send performs a request and waits for the handler to return.
func (b *broker) send(t testing.TB, req *http.Request) answer {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	a := read(resp)
	b.finished(t, 1)
	return a
}

func read(resp *http.Response) answer {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return answer{Status: resp.StatusCode, Header: resp.Header, Trailer: resp.Trailer, Body: body, Err: err}
}

// do is send of a request built from its parts.
func (b *broker) do(t testing.TB, method, target, body string, header ...http.Header) answer {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	return b.send(t, b.request(context.Background(), t, method, target, r, header...))
}

// get is a GET of a path under the connection crm.
func (b *broker) get(t testing.TB, rest string) answer {
	t.Helper()
	return b.do(t, http.MethodGet, "/-/connections/crm"+rest, "")
}

// wire is a connection of the caller to the broker on which a request is written byte by byte.
type wire struct {
	net.Conn
	r *bufio.Reader
}

func (b *broker) dial(t testing.TB) *wire {
	t.Helper()
	c, err := net.DialTimeout("tcp", b.srv.Listener.Addr().String(), long)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(long))
	return &wire{c, bufio.NewReader(c)}
}

func (w *wire) send(t testing.TB, s string) {
	t.Helper()
	if _, err := io.WriteString(w.Conn, s); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func (w *wire) response(t testing.TB, method string) answer {
	t.Helper()
	resp, err := http.ReadResponse(w.r, &http.Request{Method: method})
	if err != nil {
		t.Fatalf("read the answer: %v", err)
	}
	return read(resp)
}

// raw sends a request whose target is written as it is, with the header lines given, and waits for the handler.
func (b *broker) raw(t testing.TB, method, target string, lines ...string) answer {
	t.Helper()
	w := b.dial(t)
	host := "gateway.example.test"
	head := method + " " + target + " HTTP/1.1\r\n"
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Host:") }) {
		head += "Host: " + host + "\r\n"
	}
	head += "Authorization: Bearer " + b.key + "\r\nConnection: close\r\n"
	for _, l := range lines {
		head += l + "\r\n"
	}
	w.send(t, head+"\r\n")
	a := w.response(t, method)
	b.finished(t, 1)
	return a
}

// ownAnswer demands an answer made by Pandokos, with the status and the code.
func ownAnswer(t testing.TB, what string, a answer, status int, code string) {
	t.Helper()
	if a.Status != status || a.Header.Get(call.HeaderError) != code {
		t.Errorf("%s: %d %q, want %d %q\n%s", what, a.Status, a.Header.Get(call.HeaderError), status, code, a.Body)
	}
}

// apiAnswer demands an answer of the external API.
func apiAnswer(t testing.TB, what string, a answer, status int) {
	t.Helper()
	if a.Status != status || a.Header.Get(call.HeaderError) != "" {
		t.Errorf("%s: %d %q, want %d of the API\n%s", what, a.Status, a.Header.Get(call.HeaderError), status, a.Body)
	}
}

// line returns the only line "brokered call" written since the logs were last emptied.
func (b *broker) line(t testing.TB) map[string]any {
	t.Helper()
	lines := b.logs.Find(t, "brokered call")
	if len(lines) != 1 {
		t.Fatalf("%d lines \"brokered call\", want 1:\n%s", len(lines), b.logs.String())
	}
	return lines[0]
}

// reservedAddr is an address of loopback where nothing listens and nothing can while the test runs.
func reservedAddr(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	release, err := testutil.ReservePort(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return addr
}

var errStore = errors.New("test: the store is away")
