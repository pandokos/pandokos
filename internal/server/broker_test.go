package server

// The dispatch of brokered calls on the inference listener (sprint 15.2, section 5.1): T-1740.

import (
	"bufio"
	"context"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"testing"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	brokercall "github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// rawStatus sends a request line as written and returns the status of the answer.
func rawStatus(t *testing.T, srv *Server, method, target string) int {
	t.Helper()
	c, err := net.DialTimeout("tcp", srv.InferenceAddr().String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, method+" "+target+" HTTP/1.1\r\nHost: g\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestBrokerDispatch(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv, _, _, _, _, _ := startServerOpts(t, nil, func(o *Options, _ *fakeprovider.Server) {
		o.Broker = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen = append(seen, r.Method+" "+r.RequestURI)
			mu.Unlock()
			w.WriteHeader(http.StatusTeapot)
		})
	})
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })

	broker := []struct{ method, target string }{
		{"GET", "/-/connections/crm"}, {"POST", "/-/connections/crm/a%2Fb?x=1"}, {"GET", "/-/"},
		{"GET", "/-/healthz"}, {"DELETE", "/-/connections/crm/../../healthz"}, {"TRACE", "/-/x"},
	}
	for _, c := range broker {
		if got := rawStatus(t, srv, c.method, c.target); got != http.StatusTeapot {
			t.Errorf("%s %s: %d, want the broker", c.method, c.target, got)
		}
	}
	mu.Lock()
	if len(seen) != len(broker) {
		t.Errorf("the broker saw %q", seen)
	}
	for i := range min(len(seen), len(broker)) {
		if want := broker[i].method + " " + broker[i].target; seen[i] != want {
			t.Errorf("the broker saw %q, want %q", seen[i], want)
		}
	}
	before := len(seen)
	mu.Unlock()

	for _, target := range []string{"/%2D/connections/crm", "/-", "/-connections", "//-/connections/crm", "/openai/-/x",
		"http://g/-/connections/crm", "/healthz", "/readyz", "/nope"} {
		if got := rawStatus(t, srv, "GET", target); got == http.StatusTeapot {
			t.Errorf("%s went to the broker", target)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != before {
		t.Errorf("the broker saw %q", seen[before:])
	}
	if got := rawStatus(t, srv, "HEAD", "/healthz"); got != 200 {
		t.Errorf("HEAD /healthz: %d", got)
	}
}

type brokerAuth struct{ p authz.Principal }

func (a brokerAuth) Authenticate(context.Context, string, []*x509.Certificate) (authz.Principal, error) {
	return a.p, nil
}

type brokerConnections struct{ resolved brokercall.Resolved }

func (c brokerConnections) Resolve(context.Context, authz.Principal, string, string) (brokercall.Resolved, error) {
	return c.resolved, nil
}

func (c brokerConnections) Refused(context.Context, tenant.ID, string, brokercall.Resolved) {}

type brokerRecorder struct{}

func (brokerRecorder) Record(context.Context, brokercall.Call) error { return nil }

// A brokered call in flight counts for the shutdown, and the forced close ends it as shutdown_aborted.
func TestBrokerForcedShutdown(t *testing.T) {
	arrived := make(chan struct{}, 1)
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-r.Context().Done()
	}))
	t.Cleanup(api.Close)
	base, err := url.Parse(api.URL)
	if err != nil {
		t.Fatal(err)
	}
	tid, err := tenant.ParseID("0192f0f0-0000-7000-8000-00000000000a")
	if err != nil {
		t.Fatal(err)
	}
	logs := &testutil.LogBuffer{}
	returned := make(chan struct{})
	srv, _, _, cancel, done, _ := startServerOpts(t, func(c *config.Config) { c.Shutdown.DrainTimeout = config.Duration(100 * time.Millisecond) },
		func(o *Options, _ *fakeprovider.Server) {
			guard := testutil.TestGuard(t)
			h, err := brokercall.New(brokercall.Options{
				Logger: slog.New(slog.NewJSONHandler(logs, nil)),
				Authenticator: brokerAuth{authz.Principal{Kind: authz.KindServiceAccount, ID: "0192f0f0-0000-7000-8000-0000000000a1",
					TenantID: tid, TenantState: "active", Roles: []string{perm.RoleUser}}},
				Connections: brokerConnections{brokercall.Resolved{ID: "0192f0f0-0000-7000-8000-0000000000c1", Name: "crm", Base: base, Private: true,
					Scheme: connection.Scheme{Type: connection.SchemeBearer}, Secret: secret.New("value")}},
				Recorder: brokerRecorder{}, Public: guard.Transport(false), Private: guard.Within([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}),
				Timeout: time.Minute, MaxDuration: time.Minute, MaxRequestBodyBytes: 1024, MaxConcurrent: 1, MaxConcurrentPerTenant: 1, Tracer: tracenoop.NewTracerProvider(),
			})
			if err != nil {
				t.Fatal(err)
			}
			o.Broker = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(returned)
				h.ServeHTTP(w, r)
			})
		})
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
	go func() {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+srv.InferenceAddr().String()+"/-/connections/crm", nil)
		req.Header.Set("Authorization", "Bearer value")
		resp, err := (&http.Client{Transport: &http.Transport{}}).Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the call did not reach the API")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop")
	}
	select {
	case <-returned:
	default:
		t.Error("Serve returned before the brokered handler")
	}
	lines := logs.Find(t, "brokered call")
	if len(lines) != 1 || lines[0]["outcome"] != "shutdown_aborted" {
		t.Errorf("the lines of the call: %v", lines)
	}
}
