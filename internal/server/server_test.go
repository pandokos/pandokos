package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// testKey is generated when the tests start; the static authenticator knows it.
var testKey = func() string {
	k, _, _, err := authn.Generate(authn.KindTenant)
	if err != nil {
		panic(err)
	}
	return k.Reveal()
}()

// fakeAdmin is the Admin handler of the tests: it counts its requests, answers GET /v1/me and
// answers everything else with a not_found problem, as the real handler does.
type fakeAdmin struct{ n atomic.Int64 }

func (f *fakeAdmin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.n.Add(1)
	if r.Method == http.MethodGet && r.URL.Path == "/v1/me" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"admin":true}`))
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"code":"not_found"}`))
}

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Listeners.Inference.Address = "127.0.0.1:0"
	cfg.Listeners.Admin.Address = "127.0.0.1:0"
	return cfg
}

// catalogueFor serves the models of the fake provider as provider "openai", private targets.
func catalogueFor(up *fakeprovider.Server) *testutil.Catalogue {
	targets := map[string]gateway.Target{}
	for _, m := range []string{fakeprovider.ModelBasic, fakeprovider.ModelGatedStream, fakeprovider.ModelHang} {
		targets["openai/"+m] = testutil.TargetFor(up, "openai", m)
	}
	return testutil.StaticCatalogue(map[string]string{"openai": "openai"}, targets)
}

func newOptions(t *testing.T, up *fakeprovider.Server, cfg *config.Config, logs io.Writer, admin http.Handler) Options {
	t.Helper()
	principal := testutil.InferencePrincipal()
	return Options{
		Config: cfg, Logger: telemetry.NewLogger(logs, "debug"), Admin: admin,
		Authenticator: testutil.StaticAuthenticator(map[string]authz.Principal{testKey: principal}),
		Catalogue:     catalogueFor(up),
		Credentials:   testutil.StaticCredentials(map[string]string{"openai": fixtures.CanaryProviderKey}),
		Egress:        testutil.TestGuard(t),
		Recorder:      &testutil.MemoryRecorder{},
		Tracer:        tracenoop.NewTracerProvider(),
		Pseudonymizer: testutil.NoPseudonymizer{},
	}
}

func startServer(t *testing.T, mutate func(*config.Config)) (*Server, *fakeprovider.Server, *testutil.LogBuffer, func(), <-chan error) {
	t.Helper()
	srv, up, logs, cancel, done, _ := startServerWithAdmin(t, mutate)
	return srv, up, logs, cancel, done
}

func startServerWithAdmin(t *testing.T, mutate func(*config.Config)) (*Server, *fakeprovider.Server, *testutil.LogBuffer, func(), <-chan error, *fakeAdmin) {
	t.Helper()
	return startServerOpts(t, mutate, nil)
}

// startServerOpts also lets the test change the options of the server.
func startServerOpts(t *testing.T, mutate func(*config.Config), mutateOpts func(*Options, *fakeprovider.Server)) (*Server, *fakeprovider.Server, *testutil.LogBuffer, func(), <-chan error, *fakeAdmin) {
	t.Helper()
	up := fakeprovider.New(t)
	cfg := testConfig(t)
	if mutate != nil {
		mutate(cfg)
	}
	logs := &testutil.LogBuffer{}
	admin := &fakeAdmin{}
	opts := newOptions(t, up, cfg, logs, admin)
	if mutateOpts != nil {
		mutateOpts(&opts, up)
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
		close(done) // a second receive, in the cleanup, returns at once
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return srv, up, logs, cancel, done, admin
}

func get(t *testing.T, srv *Server, path string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+srv.InferenceAddr().String()+path, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

func postStream(t *testing.T, srv *Server, model string) (*http.Response, error) {
	t.Helper()
	body := `{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"` + fixtures.CanaryPrompt + `"}]}`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+srv.InferenceAddr().String()+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testKey)
	req.Header.Set("Content-Type", "application/json")
	return (&http.Client{Transport: &http.Transport{}}).Do(req)
}

func TestHealthOnInferenceListener(t *testing.T) {
	srv, _, logs, _, _ := startServer(t, nil)
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	if got := get(t, srv, "/healthz"); got != 200 {
		t.Errorf("/healthz = %d", got)
	}
	lines := logs.Find(t, "listening")
	if len(lines) != 2 || lines[0]["listener"] != "inference" || lines[0]["address"] != srv.InferenceAddr().String() || lines[0]["tls"] != false {
		t.Fatalf("listening lines: %v", lines)
	}
	if strings.HasSuffix(srv.InferenceAddr().String(), ":0") {
		t.Error("the logged address must be the bound one")
	}
	if got := get(t, srv, "/nope"); got != 404 {
		t.Errorf("/nope = %d", got)
	}
}

func TestGracefulShutdownDrains(t *testing.T) {
	srv, up, logs, cancel, done := startServer(t, nil)
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	resp, err := postStream(t, srv, fakeprovider.ModelGatedStream)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	if _, err := testutil.ReadEvent(br); err != nil {
		t.Fatal(err)
	}
	cancel()
	testutil.Eventually(t, 5*time.Second, "the listener to close", func() bool {
		c, err := net.DialTimeout("tcp", srv.InferenceAddr().String(), 200*time.Millisecond)
		if err == nil {
			c.Close()
			return false
		}
		return true
	})
	if srv.Health().Ready(context.Background()) {
		t.Error("readiness must be false while draining")
	}
	up.Release()
	rest, err := io.ReadAll(br)
	if err != nil || !bytes.HasSuffix(rest, []byte("data: [DONE]\n\n")) {
		t.Fatalf("the stream did not complete: %v %q", err, rest)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
	if l := logs.Find(t, "shutdown started"); len(l) != 1 {
		t.Errorf("shutdown started: %v", l)
	}
	l := logs.Find(t, "shutdown complete")
	if len(l) != 1 || l[0]["forced"] != false {
		t.Fatalf("shutdown complete: %v", l)
	}
	if _, ok := l[0]["duration_ms"].(float64); !ok {
		t.Error("duration_ms missing")
	}
}

func TestShutdownDeadlineForces(t *testing.T) {
	srv, up, logs, cancel, done := startServer(t, func(c *config.Config) {
		c.Shutdown.DrainTimeout = config.Duration(200 * time.Millisecond)
	})
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	resp, err := postStream(t, srv, fakeprovider.ModelGatedStream)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	if _, err := testutil.ReadEvent(br); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not return within 3 s")
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Error("Serve returned before the drain deadline")
	}
	if !up.WaitCancelled(2 * time.Second) {
		t.Fatal("the provider request was not cancelled")
	}
	if _, err := io.ReadAll(br); err == nil {
		t.Error("the stream must be cut")
	}
	l := logs.Find(t, "shutdown complete")
	if len(l) != 1 || l[0]["forced"] != true || l[0]["level"] != "WARN" {
		t.Fatalf("shutdown complete: %v", l)
	}
	testutil.Eventually(t, 5*time.Second, "shutdown_aborted outcome", func() bool {
		for _, r := range logs.Find(t, "request") {
			if r["outcome"] == "shutdown_aborted" {
				return true
			}
		}
		return false
	})
}

func TestListenFailure(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	up := fakeprovider.New(t)
	cfg := testConfig(t)
	cfg.Listeners.Inference.Address = busy.Addr().String()
	srv, err := New(newOptions(t, up, cfg, io.Discard, &fakeAdmin{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err == nil {
		t.Fatal("expected a listen error")
	}
	// If the second listener fails, the first is closed.
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	inference := free.Addr().String()
	free.Close()
	cfg = testConfig(t)
	cfg.Listeners.Inference.Address = inference
	cfg.Listeners.Admin.Address = busy.Addr().String()
	srv, err = New(newOptions(t, up, cfg, io.Discard, &fakeAdmin{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err == nil {
		t.Fatal("expected a listen error on the admin address")
	}
	ln, err := net.Listen("tcp", inference)
	if err != nil {
		t.Fatalf("the inference listener was not closed after the admin listener failed: %v", err)
	}
	ln.Close()
}

func TestNewValidatesOptions(t *testing.T) {
	up := fakeprovider.New(t)
	good := func() Options { return newOptions(t, up, testConfig(t), io.Discard, &fakeAdmin{}) }
	if _, err := New(good()); err != nil {
		t.Fatal(err)
	}
	o := good()
	o.Failures = nil // optional
	if _, err := New(o); err != nil {
		t.Fatalf("Failures is optional: %v", err)
	}
	for name, mutate := range map[string]func(*Options){
		"config":        func(o *Options) { o.Config = nil },
		"logger":        func(o *Options) { o.Logger = nil },
		"authenticator": func(o *Options) { o.Authenticator = nil },
		"admin":         func(o *Options) { o.Admin = nil },
		"catalogue":     func(o *Options) { o.Catalogue = nil },
		"credentials":   func(o *Options) { o.Credentials = nil },
		"egress":        func(o *Options) { o.Egress = nil },
		"recorder":      func(o *Options) { o.Recorder = nil },
		"tracer":        func(o *Options) { o.Tracer = nil },
	} {
		o := good()
		mutate(&o)
		if _, err := New(o); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestHealthRequestLogUsesFixedRoute(t *testing.T) {
	srv, _, logs, _, _ := startServer(t, nil)
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	for _, c := range []struct{ method, path, route string }{
		{"GET", "/healthz", "GET /healthz"},
		{"HEAD", "/healthz", "GET /healthz"},
		{"HEAD", "/readyz", "GET /readyz"},
	} {
		req, _ := http.NewRequest(c.method, "http://"+srv.InferenceAddr().String()+c.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		found := false
		for _, l := range logs.Find(t, "request") {
			if l["route"] == c.route && l["method"] == c.method && l["level"] == "DEBUG" && l["status"] == float64(200) {
				found = true
			}
			if r, _ := l["route"].(string); r == "HEAD /healthz" || r == "HEAD /readyz" {
				t.Errorf("route label %q is not a fixed label", r)
			}
		}
		if !found {
			t.Errorf("no debug request line for %s %s with route %q", c.method, c.path, c.route)
		}
	}
}

func getFrom(t *testing.T, client *http.Client, base, path string) (*http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	resp.Body = io.NopCloser(bytes.NewReader(b))
	return resp, nil
}

func bodyOf(resp *http.Response) string {
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// TestListenersAreSeparate is T-240.
func TestListenersAreSeparate(t *testing.T) {
	srv, _, logs, cancel, done, admin := startServerWithAdmin(t, nil)
	if srv.InferenceAddr().String() == srv.AdminAddr().String() {
		t.Fatal("the two listeners share an address")
	}
	inf, adm := "http://"+srv.InferenceAddr().String(), "http://"+srv.AdminAddr().String()
	c := http.DefaultClient
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool {
		r, err := getFrom(t, c, adm, "/readyz")
		return err == nil && r.StatusCode == 200
	})
	for _, base := range []string{inf, adm} {
		for _, p := range []string{"/healthz", "/readyz"} {
			if r, err := getFrom(t, c, base, p); err != nil || r.StatusCode != 200 {
				t.Errorf("%s%s: %v %v", base, p, r, err)
			}
		}
	}
	// An admin path on the inference listener is 404 in the OpenAI shape.
	r, err := getFrom(t, c, inf, "/v1/me")
	if err != nil || r.StatusCode != 404 || r.Header.Get("X-Pandokos-Error") != "endpoint_not_supported" || !strings.Contains(bodyOf(r), `"error"`) {
		t.Errorf("/v1/me on the inference listener: %v %v", r, err)
	}
	if admin.n.Load() != 0 {
		t.Error("the admin handler saw an inference request")
	}
	// The inference path on the admin listener is 404 not_found, from the admin handler.
	req, _ := http.NewRequest(http.MethodPost, adm+"/openai/v1/chat/completions", strings.NewReader("{}"))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 404 || !strings.Contains(string(b), `"not_found"`) || resp.Header.Get("X-Pandokos-Error") != "" {
		t.Errorf("the inference path on the admin listener: %d %s", resp.StatusCode, b)
	}
	// An admin request reaches the admin handler.
	if r, err := getFrom(t, c, adm, "/v1/me"); err != nil || r.StatusCode != 200 || bodyOf(r) != `{"admin":true}` {
		t.Errorf("/v1/me on the admin listener: %v %v", r, err)
	}
	// The health paths are the server's, not the handler's.
	before := admin.n.Load()
	_, _ = getFrom(t, c, adm, "/healthz")
	if admin.n.Load() != before {
		t.Error("a health request reached the admin handler")
	}
	if l := logs.Find(t, "listening"); len(l) != 2 || l[1]["listener"] != "admin" || l[1]["address"] != srv.AdminAddr().String() {
		t.Errorf("listening lines: %v", l)
	}
	debug := false
	for _, l := range logs.Find(t, "admin request") {
		if l["operation"] == "healthz" && l["level"] == "DEBUG" {
			debug = true
		}
	}
	if !debug {
		t.Error("no debug admin request line for the health path")
	}

	// Closing the context drains both listeners.
	cancel()
	testutil.Eventually(t, 5*time.Second, "both listeners to close", func() bool {
		for _, a := range []net.Addr{srv.InferenceAddr(), srv.AdminAddr()} {
			if c, err := net.DialTimeout("tcp", a.String(), 200*time.Millisecond); err == nil {
				c.Close()
				return false
			}
		}
		return true
	})
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
	if l := logs.Find(t, "shutdown complete"); len(l) != 1 || l[0]["forced"] != false {
		t.Errorf("shutdown complete: %v", l)
	}
}

// tlsFiles returns a certificate for localhost and 127.0.0.1, the authority's pool, and a
// config with both listeners set to use it when their entries are set.
func tlsFor(t *testing.T) (*tls.Certificate, *x509.CertPool) {
	t.Helper()
	caFile, certFile, keyFile := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	return &cert, pool
}

func tlsClient(pool *x509.CertPool, mutate func(*tls.Config)) *http.Client {
	c := &tls.Config{RootCAs: pool}
	if mutate != nil {
		mutate(c)
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: c, ForceAttemptHTTP2: true}}
}

// TestTLSOnBothListeners is T-241.
func TestTLSOnBothListeners(t *testing.T) {
	cert, pool := tlsFor(t)
	srv, up, logs, _, _, admin := startServerWithAdmin(t, func(c *config.Config) {
		c.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
		c.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
	})
	good := tlsClient(pool, nil)
	for name, addr := range map[string]net.Addr{"inference": srv.InferenceAddr(), "admin": srv.AdminAddr()} {
		base := "https://" + addr.String()
		testutil.Eventually(t, 5*time.Second, name+" readiness", func() bool {
			r, err := getFrom(t, good, base, "/readyz")
			return err == nil && r.StatusCode == 200
		})
		r, err := getFrom(t, good, base, "/healthz")
		if err != nil || r.StatusCode != 200 || r.ProtoMajor != 2 || r.TLS == nil {
			t.Errorf("%s: %v %v (HTTP/2 must be negotiated)", name, r, err)
		}
		// A client that does not trust the authority fails the handshake.
		if _, err := getFrom(t, tlsClient(x509.NewCertPool(), nil), base, "/healthz"); err == nil {
			t.Errorf("%s: a client that does not trust the authority connected", name)
		}
		// A plain HTTP request reaches no handler.
		plain, err := http.Get("http://" + addr.String() + "/v1/me")
		if err == nil {
			defer plain.Body.Close()
			if plain.StatusCode != 400 {
				t.Errorf("%s: a plain request to a TLS listener got %d", name, plain.StatusCode)
			}
		}
	}
	if admin.n.Load() != 0 {
		t.Errorf("the admin handler saw %d plain requests", admin.n.Load())
	}
	if n := len(up.Requests()); n != 0 {
		t.Errorf("the provider saw %d requests", n)
	}
	for _, l := range logs.Find(t, "listening") {
		if l["tls"] != true {
			t.Errorf("listening line: %v", l)
		}
	}
	// The gateway works through TLS.
	req, _ := http.NewRequest(http.MethodPost, "https://"+srv.InferenceAddr().String()+"/openai/v1/chat/completions",
		strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"`+fixtures.CanaryPrompt+`"}]}`))
	req.Header.Set("Authorization", "Bearer "+testKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := good.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("inference over TLS: %d", resp.StatusCode)
	}
}

// TestTLSMinimumVersion is T-242.
func TestTLSMinimumVersion(t *testing.T) {
	cert, pool := tlsFor(t)
	for _, c := range []struct {
		name    string
		min     string
		client  func(*tls.Config)
		wantErr bool
	}{
		{"default refuses TLS 1.1", "TLS1.2", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS10, tls.VersionTLS11 }, true},
		{"default accepts TLS 1.2", "TLS1.2", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 }, false},
		{"default accepts TLS 1.3", "TLS1.2", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS13, tls.VersionTLS13 }, false},
		{"TLS1.3 refuses TLS 1.2", "TLS1.3", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 }, true},
		{"TLS1.3 accepts TLS 1.3", "TLS1.3", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS13, tls.VersionTLS13 }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, _, _, _, _, _ := startServerWithAdmin(t, func(cfg *config.Config) {
				cfg.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: c.min, Certificate: cert}
				cfg.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: c.min, Certificate: cert}
			})
			for _, addr := range []net.Addr{srv.InferenceAddr(), srv.AdminAddr()} {
				_, err := getFrom(t, tlsClient(pool, c.client), "https://"+addr.String(), "/healthz")
				if (err != nil) != c.wantErr {
					t.Errorf("%s: error %v, want error %v", addr, err, c.wantErr)
				}
			}
		})
	}
}

// TestMixedListeners is T-243.
func TestMixedListeners(t *testing.T) {
	cert, pool := tlsFor(t)
	for _, c := range []struct {
		name                       string
		tlsOnInference, tlsOnAdmin bool
	}{{"TLS on the administration API only", false, true}, {"TLS on the inference API only", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			srv, _, logs, _, _, _ := startServerWithAdmin(t, func(cfg *config.Config) {
				if c.tlsOnInference {
					cfg.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
				}
				if c.tlsOnAdmin {
					cfg.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
				}
			})
			scheme := func(on bool) string {
				if on {
					return "https://"
				}
				return "http://"
			}
			client := tlsClient(pool, nil)
			for _, l := range []struct {
				addr net.Addr
				on   bool
			}{{srv.InferenceAddr(), c.tlsOnInference}, {srv.AdminAddr(), c.tlsOnAdmin}} {
				testutil.Eventually(t, 5*time.Second, "readiness of "+l.addr.String(), func() bool {
					r, err := getFrom(t, client, scheme(l.on)+l.addr.String(), "/readyz")
					return err == nil && r.StatusCode == 200
				})
			}
			lines := logs.Find(t, "listening")
			if len(lines) != 2 || lines[0]["tls"] != c.tlsOnInference || lines[1]["tls"] != c.tlsOnAdmin {
				t.Errorf("listening lines: %v", lines)
			}
		})
	}
}

// TestShutdownDuringResolution is T-450: a request that waits in the catalogue when shutdown
// starts completes when it is released within the deadline, and is not forwarded when it is not.
func TestShutdownDuringResolution(t *testing.T) {
	post := func(t *testing.T, srv *Server) <-chan *http.Response {
		t.Helper()
		out := make(chan *http.Response, 1)
		go func() {
			body := `{"model":"fake-basic","messages":[{"role":"user","content":"` + fixtures.CanaryPrompt + `"}]}`
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+srv.InferenceAddr().String()+"/openai/v1/chat/completions", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+testKey)
			req.Header.Set("Content-Type", "application/json")
			resp, err := (&http.Client{Transport: &http.Transport{}}).Do(req)
			if err != nil {
				out <- nil
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			out <- resp
		}()
		return out
	}
	block := func(cat *testutil.Catalogue) { cat.Block = make(chan struct{}) }

	t.Run("released within the deadline", func(t *testing.T) {
		var cat *testutil.Catalogue
		srv, up, logs, cancel, done, _ := startServerOpts(t, nil, func(o *Options, up *fakeprovider.Server) {
			cat = catalogueFor(up)
			block(cat)
			o.Catalogue = cat
		})
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
		resp := post(t, srv)
		testutil.Eventually(t, 5*time.Second, "the request to wait in Resolve", func() bool { return cat.Resolves.Load() == 1 })
		cancel()
		testutil.Eventually(t, 5*time.Second, "readiness to go down", func() bool { return !srv.Health().Ready(context.Background()) })
		close(cat.Block)
		select {
		case r := <-resp:
			if r == nil || r.StatusCode != 200 {
				t.Fatalf("the released request did not complete: %v", r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the request did not complete")
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Serve returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return")
		}
		if n := len(up.Requests()); n != 1 {
			t.Errorf("the provider received %d requests, want 1", n)
		}
		if l := logs.Find(t, "shutdown complete"); len(l) != 1 || l[0]["forced"] != false {
			t.Errorf("shutdown complete: %v", l)
		}
	})

	t.Run("not released: forced, nothing forwarded", func(t *testing.T) {
		var cat *testutil.Catalogue
		srv, up, logs, cancel, done, _ := startServerOpts(t, func(c *config.Config) {
			c.Shutdown.DrainTimeout = config.Duration(200 * time.Millisecond)
		}, func(o *Options, up *fakeprovider.Server) {
			cat = catalogueFor(up)
			block(cat)
			o.Catalogue = cat
		})
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
		resp := post(t, srv)
		testutil.Eventually(t, 5*time.Second, "the request to wait in Resolve", func() bool { return cat.Resolves.Load() == 1 })
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Serve returned %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Serve did not return within 3 s")
		}
		select {
		case r := <-resp:
			// An aborted request ends the connection: no answer, never an empty 200.
			if r != nil && r.StatusCode/100 == 2 {
				t.Errorf("the caller of an aborted request got %d", r.StatusCode)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the request did not end")
		}
		testutil.Eventually(t, 5*time.Second, "the shutdown_aborted outcome", func() bool {
			for _, r := range logs.Find(t, "request") {
				if r["outcome"] == "shutdown_aborted" {
					return true
				}
			}
			return false
		})
		if n := len(up.Requests()); n != 0 {
			t.Errorf("the provider received %d requests: a request that never got past resolution was forwarded", n)
		}
		if l := logs.Find(t, "shutdown complete"); len(l) != 1 || l[0]["forced"] != true {
			t.Errorf("shutdown complete: %v", l)
		}
	})
}

// TestReadinessFollowsTheLedger is T-506: /readyz is 503 while the recorder's readiness check
// fails and 200 when it passes, and the failing check is named in the log.
func TestReadinessFollowsTheLedger(t *testing.T) {
	var failing atomic.Bool
	up := fakeprovider.New(t)
	logs := &testutil.LogBuffer{}
	srv, err := New(newOptions(t, up, testConfig(t), logs, &fakeAdmin{}))
	if err != nil {
		t.Fatal(err)
	}
	srv.Health().AddCheck("ledger", func(context.Context) error {
		if failing.Load() {
			return errors.New("ledger: buffer full")
		}
		return nil
	})
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})

	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	failing.Store(true)
	if got := get(t, srv, "/readyz"); got != 503 {
		t.Errorf("/readyz = %d while the check fails, want 503", got)
	}
	lines := logs.Find(t, "readiness check failed")
	if len(lines) == 0 || lines[len(lines)-1]["check"] != "ledger" || !strings.Contains(lines[len(lines)-1]["error"].(string), "ledger: buffer full") {
		t.Errorf("the log: %v", lines)
	}
	if got := get(t, srv, "/healthz"); got != 200 {
		t.Errorf("/healthz = %d: liveness does not follow the ledger", got)
	}
	failing.Store(false)
	if got := get(t, srv, "/readyz"); got != 200 {
		t.Errorf("/readyz = %d after the check passes, want 200", got)
	}
}

// TestShutdownRecordsEverything is T-507: streams in flight at the signal that finish within the
// drain have a record ok; those cut by the deadline have a record cancelled; Serve returns only
// after every handler recorded.
func TestShutdownRecordsEverything(t *testing.T) {
	rec := &testutil.MemoryRecorder{}
	srv, up, logs, cancel, done, _ := startServerOpts(t, func(c *config.Config) {
		c.Shutdown.DrainTimeout = config.Duration(700 * time.Millisecond)
	}, func(o *Options, _ *fakeprovider.Server) { o.Recorder = rec })
	up.GateEachEvent()
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })

	// The stream that will finish: one event read, the rest held by the provider.
	resp, err := postStream(t, srv, fakeprovider.ModelBasic)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	if _, err := testutil.ReadEvent(br); err != nil {
		t.Fatal(err)
	}
	// The call that will be cut: the provider does not answer.
	hung := make(chan error, 1)
	go func() {
		resp, err := postStream(t, srv, fakeprovider.ModelHang)
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		hung <- err
	}()
	testutil.Eventually(t, 5*time.Second, "both calls in flight", func() bool { return up.InFlight() == 2 })

	cancel() // the signal
	testutil.Eventually(t, 5*time.Second, "readiness to go down", func() bool { return !srv.Health().Ready(context.Background()) })
	for i := 0; i < 10; i++ {
		up.Advance() // the first stream may finish within the drain
	}
	rest, err := io.ReadAll(br)
	if err != nil || !bytes.HasSuffix(rest, []byte("data: [DONE]\n\n")) {
		t.Fatalf("the first stream did not complete: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
	// No waiting: Serve returned, so every handler has recorded.
	recs := rec.Records()
	if rec.Admits() != 2 || len(recs) != 2 {
		t.Fatalf("%d admissions and %d records when Serve returned, want 2 and 2", rec.Admits(), len(recs))
	}
	byOutcome := map[usage.Outcome]int{}
	for _, r := range recs {
		byOutcome[r.Outcome]++
	}
	if byOutcome[usage.OutcomeOK] != 1 || byOutcome[usage.OutcomeCancelled] != 1 {
		t.Errorf("outcomes %v, want one ok and one cancelled", byOutcome)
	}
	if l := logs.Find(t, "shutdown complete"); len(l) != 1 || l[0]["forced"] != true {
		t.Errorf("shutdown complete: %v", l)
	}
	<-hung
}

// TestLimitsWiring is T-642: Options.Limits and limits.default_output_tokens reach the gateway.
func TestLimitsWiring(t *testing.T) {
	post := func(t *testing.T, srv *Server) (int, string, string) {
		t.Helper()
		body := `{"model":"` + fakeprovider.ModelBasic + `","messages":[{"role":"user","content":"` + fixtures.CanaryPrompt + `"}]}`
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+srv.InferenceAddr().String()+"/openai/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("X-Pandokos-Error"), string(b)
	}

	t.Run("a server built with a refusing Limits answers 429", func(t *testing.T) {
		lim := testutil.NewStaticLimits().Refuse(gateway.LimitRefusal{
			Level: "tenant", Subject: "tenant", Metric: "requests_per_minute", Limit: 5, RetryAfter: 7 * time.Second, Reset: 7 * time.Second,
		})
		srv, up, _, _, _, _ := startServerOpts(t, nil, func(o *Options, _ *fakeprovider.Server) { o.Limits = lim })
		status, code, _ := post(t, srv)
		if status != http.StatusTooManyRequests || code != "rate_limited" {
			t.Fatalf("status %d, X-Pandokos-Error %q, want 429 rate_limited", status, code)
		}
		if n := len(lim.Of("reserve")); n != 1 {
			t.Errorf("%d reserves", n)
		}
		if n := len(up.Requests()); n != 0 {
			t.Errorf("the provider received %d requests", n)
		}
	})

	t.Run("one built without Limits answers as before", func(t *testing.T) {
		srv, up, _, _, _, _ := startServerOpts(t, nil, nil)
		if status, code, _ := post(t, srv); status != 200 || code != "" {
			t.Fatalf("status %d, X-Pandokos-Error %q", status, code)
		}
		if n := len(up.Requests()); n != 1 {
			t.Errorf("the provider received %d requests", n)
		}
	})

	t.Run("limits.default_output_tokens is the output reserved for a request without a limit", func(t *testing.T) {
		lim := testutil.NewStaticLimits()
		srv, _, _, _, _, _ := startServerOpts(t, func(c *config.Config) { c.Limits.DefaultOutputTokens = 1234 },
			func(o *Options, _ *fakeprovider.Server) { o.Limits = lim })
		if status, _, _ := post(t, srv); status != 200 {
			t.Fatalf("status %d", status)
		}
		rs := lim.Of("reserve")
		if len(rs) != 1 || rs[0].Estimate.OutputTokens != 1234 {
			t.Fatalf("reserves %+v, want one with an output estimate of 1234", rs)
		}
	})
}

// The scrape endpoint of the administration listener answers a key of each platform role that holds metrics:read, and
// refuses one of a role that does not.
func TestScrapeByRole(t *testing.T) {
	t.Parallel()
	principals, want := map[string]authz.Principal{}, map[string]int{}
	for _, r := range authz.Roles() {
		principals["scrape-"+r.Name] = authz.Principal{Kind: authz.KindPlatform, ID: r.Name, Roles: []string{r.Name}}
		want["scrape-"+r.Name] = http.StatusForbidden
	}
	for _, role := range []string{authz.RolePlatformAdmin, authz.RolePlatformAuditor, authz.RolePlatformMetrics} {
		want["scrape-"+role] = http.StatusOK
	}
	srv, _, _, _, _, _ := startServerOpts(t, nil, func(o *Options, _ *fakeprovider.Server) {
		o.MetricsAuth = testutil.StaticAuthenticator(principals)
		o.MetricsHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "# the metrics\n") })
	})
	for presented, code := range want {
		if a := call(t, srv.AdminAddr(), "GET", "/metrics", map[string]string{"Authorization": "Bearer " + presented}); a.code != code || strings.Contains(a.body, "the metrics") != (code == http.StatusOK) {
			t.Errorf("%s: %d %q, want %d", presented, a.code, a.body, code)
		}
	}
}
