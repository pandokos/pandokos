package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// hreply is what a request to a listener got.
type hreply struct {
	code   int
	body   string
	header http.Header
}

// call sends one request to addr and returns the hreply; a nil address is a failure of the test, not a panic.
func call(t *testing.T, addr net.Addr, method, path string, header map[string]string) hreply {
	t.Helper()
	if addr == nil {
		t.Fatalf("%s %s: the listener has no address", method, path)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+addr.String()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return hreply{resp.StatusCode, string(b), resp.Header}
}

func tryCall(addr net.Addr, path string) (int, error) {
	if addr == nil {
		return 0, errors.New("no address")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+path, nil)
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode, nil
}

func withHealth(c *config.Config) { c.Listeners.Health.Address = "127.0.0.1:0" }

// TestHealthListener is T-1220: the two paths, GET and HEAD; 404 for anything else; readiness follows the checks.
func TestHealthListener(t *testing.T) {
	var failing atomic.Bool
	srv, _, logs, _, _, admin := startServerOpts(t, withHealth, func(*Options, *fakeprovider.Server) {})
	srv.Health().AddCheck("test", func(context.Context) error {
		if failing.Load() {
			return errors.New("down")
		}
		return nil
	})
	h := srv.HealthAddr()
	if h == nil {
		t.Fatal("no health listener with listeners.health.address set")
	}
	if lines := logs.Find(t, "listening"); len(lines) != 3 || lines[2]["listener"] != "health" || lines[2]["address"] != h.String() || lines[2]["tls"] != false {
		t.Fatalf("listening lines: %v", lines)
	}
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return call(t, h, "GET", "/readyz", nil).code == 200 })

	for _, m := range []string{http.MethodGet, http.MethodHead} {
		for _, p := range []string{"/healthz", "/readyz"} {
			if a := call(t, h, m, p, nil); a.code != 200 {
				t.Errorf("%s %s = %d", m, p, a.code)
			}
		}
	}
	for _, c := range []struct{ m, p string }{
		{"GET", "/"}, {"GET", "/metrics"}, {"GET", "/v1/me"}, {"GET", "/healthz/"}, {"GET", "/openai/v1/models"},
		{"POST", "/healthz"}, {"POST", "/readyz"}, {"PUT", "/healthz"}, {"DELETE", "/readyz"}, {"OPTIONS", "/healthz"},
	} {
		if a := call(t, h, c.m, c.p, nil); a.code != 404 {
			t.Errorf("%s %s = %d, want 404", c.m, c.p, a.code)
		}
	}
	if n := admin.n.Load(); n != 0 {
		t.Errorf("the health listener passed %d requests to the administration handler", n)
	}

	// Readiness follows the checks; liveness does not.
	failing.Store(true)
	if a := call(t, h, "GET", "/readyz", nil); a.code != 503 {
		t.Errorf("/readyz with a failing check = %d, want 503", a.code)
	}
	if a := call(t, h, "HEAD", "/readyz", nil); a.code != 503 {
		t.Errorf("HEAD /readyz with a failing check = %d, want 503", a.code)
	}
	if a := call(t, h, "GET", "/healthz", nil); a.code != 200 {
		t.Errorf("/healthz with a failing check = %d, want 200", a.code)
	}
	failing.Store(false)
	if a := call(t, h, "GET", "/readyz", nil); a.code != 200 {
		t.Errorf("/readyz after the check recovered = %d", a.code)
	}
	// The inference listener's answers are the same state.
	failing.Store(true)
	if got := get(t, srv, "/readyz"); got != 503 {
		t.Errorf("the inference listener's /readyz = %d with the same failing check", got)
	}
}

// TestHealthListenerLimits is the proof of TB-10 that the threat model review of December 2026 added: the health
// listener bounds the wait for headers, their size and the idle time of a keep-alive connection. net/http holds
// an idle connection for ever when IdleTimeout and ReadTimeout are both zero.
func TestHealthListenerLimits(t *testing.T) {
	t.Parallel()
	l := (&Server{}).newHealthListener(nil)
	if l.tls != nil {
		t.Error("the health listener has TLS")
	}
	srv := l.srv
	if srv.ReadHeaderTimeout != 10*time.Second || srv.MaxHeaderBytes != 8<<10 {
		t.Errorf("header timeout %v, header bytes %d: want 10s and 8 KiB", srv.ReadHeaderTimeout, srv.MaxHeaderBytes)
	}
	if srv.IdleTimeout <= 0 || srv.IdleTimeout > 120*time.Second {
		t.Errorf("idle timeout %v: want a bound of at most 120s (ReadTimeout %v)", srv.IdleTimeout, srv.ReadTimeout)
	}
}

const scrapeToken = "scrape-token-0123456789abcdef0123456789abcdef"

// TestHealthMetricsToken is T-1221: without a token file /metrics is 404; with none or a wrong token 401 and the
// line; with the right token the handler; the token is in no line.
func TestHealthMetricsToken(t *testing.T) {
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "# the metrics\n")
	})
	withToken := func(c *config.Config) {
		withHealth(c)
		c.Listeners.Health.MetricsTokenFile = "/run/pandokos/secrets/scrape/token"
		c.Listeners.Health.MetricsToken = secret.New(scrapeToken)
	}

	t.Run("without a token file the path is 404, whatever the handler", func(t *testing.T) {
		srv, _, logs, _, _, _ := startServerOpts(t, withHealth, func(o *Options, _ *fakeprovider.Server) { o.HealthMetricsHandler = metrics })
		h := srv.HealthAddr()
		for _, hdr := range []map[string]string{nil, {"Authorization": "Bearer " + scrapeToken}, {"Authorization": "Bearer x"}} {
			if a := call(t, h, "GET", "/metrics", hdr); a.code != 404 || strings.Contains(a.body, "the metrics") {
				t.Errorf("/metrics without a token file, header %v = %d %q", hdr, a.code, a.body)
			}
		}
		if n := len(logs.Find(t, "authentication failed")); n != 0 {
			t.Errorf("%d authentication failures logged for a path that does not exist", n)
		}
	})

	t.Run("with a token file but no handler the path is 404", func(t *testing.T) {
		srv, _, _, _, _, _ := startServerOpts(t, withToken, nil)
		if a := call(t, srv.HealthAddr(), "GET", "/metrics", map[string]string{"Authorization": "Bearer " + scrapeToken}); a.code != 404 {
			t.Errorf("/metrics without a handler = %d", a.code)
		}
	})

	t.Run("none, malformed and wrong tokens are 401 with the line; the right one gets the handler", func(t *testing.T) {
		srv, _, logs, _, _, _ := startServerOpts(t, withToken, func(o *Options, _ *fakeprovider.Server) { o.HealthMetricsHandler = metrics })
		h := srv.HealthAddr()
		for _, tc := range []struct {
			name   string
			hdr    map[string]string
			reason string
		}{
			{"no header", nil, "malformed"},
			{"not a bearer", map[string]string{"Authorization": "Basic dXNlcjpwYXNz"}, "malformed"},
			{"empty bearer", map[string]string{"Authorization": "Bearer "}, "malformed"},
			{"wrong token", map[string]string{"Authorization": "Bearer " + strings.Repeat("x", len(scrapeToken))}, "unauthenticated"},
			{"a prefix of the token", map[string]string{"Authorization": "Bearer " + scrapeToken[:20]}, "unauthenticated"},
			{"the token and more", map[string]string{"Authorization": "Bearer " + scrapeToken + "x"}, "unauthenticated"},
		} {
			before := len(logs.Find(t, "authentication failed"))
			a := call(t, h, "GET", "/metrics", tc.hdr)
			if a.code != 401 || a.header.Get("WWW-Authenticate") != "Bearer" || strings.Contains(a.body, "the metrics") {
				t.Errorf("%s: %d, WWW-Authenticate %q", tc.name, a.code, a.header.Get("WWW-Authenticate"))
			}
			lines := logs.Find(t, "authentication failed")
			if len(lines) != before+1 {
				t.Errorf("%s: %d lines, want %d", tc.name, len(lines), before+1)
				continue
			}
			if l := lines[len(lines)-1]; l["listener"] != "health" || l["reason"] != tc.reason {
				t.Errorf("%s: line %v, want listener health and reason %s", tc.name, l, tc.reason)
			}
		}
		a := call(t, h, "GET", "/metrics", map[string]string{"Authorization": "Bearer " + scrapeToken})
		if a.code != 200 || !strings.Contains(a.body, "the metrics") {
			t.Errorf("the right token: %d %q", a.code, a.body)
		}
		if a := call(t, h, "POST", "/metrics", map[string]string{"Authorization": "Bearer " + scrapeToken}); a.code != 404 {
			t.Errorf("POST /metrics = %d, want 404", a.code)
		}
		// The token opens /metrics and nothing else.
		if a := call(t, h, "GET", "/v1/me", map[string]string{"Authorization": "Bearer " + scrapeToken}); a.code != 404 {
			t.Errorf("/v1/me with the token = %d, want 404", a.code)
		}
		testutil.AssertAbsent(t, "the log", logs.String(), scrapeToken, scrapeToken[:20])
	})
}

// TestServeWithoutTrafficListeners is T-1222: with no inference and no administration listener Serve waits for
// the signal; /readyz answers 503 at once when it comes and stays 503; Serve does not wait for the readiness delay
// (there is no traffic to keep accepting), and the health listener closes last, when the caller closes it.
func TestServeWithoutTrafficListeners(t *testing.T) {
	const delay = 1200 * time.Millisecond
	srv, _, logs, cancel, done, _ := startServerOpts(t,
		func(c *config.Config) { withHealth(c); c.Shutdown.ReadinessDelay = config.Duration(delay) },
		func(o *Options, _ *fakeprovider.Server) {
			o.NoInference, o.NoAdmin, o.CallerClosesHealth = true, true, true
			o.Authenticator, o.Catalogue, o.Credentials, o.Recorder, o.Tracer, o.Admin, o.Egress = nil, nil, nil, nil, nil, nil, nil
		})
	h := srv.HealthAddr()
	if h == nil {
		t.Fatal("no health listener")
	}
	if srv.InferenceAddr() != nil || srv.AdminAddr() != nil {
		t.Errorf("listeners that were left out are bound: %v %v", srv.InferenceAddr(), srv.AdminAddr())
	}
	for _, l := range logs.Find(t, "listening") {
		if l["listener"] != "health" {
			t.Errorf("a listener other than the health listener: %v", l)
		}
	}
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return call(t, h, "GET", "/readyz", nil).code == 200 })
	select {
	case err := <-done:
		t.Fatalf("Serve returned %v without a signal", err)
	case <-time.After(300 * time.Millisecond):
	}

	signalled := time.Now()
	cancel()
	for {
		code, err := tryCall(h, "/readyz")
		if err != nil {
			t.Fatalf("the health listener closed %v after the signal, before the delay", time.Since(signalled))
		}
		if code == 503 {
			break
		}
		if time.Since(signalled) > 250*time.Millisecond {
			t.Fatalf("/readyz = %d %v after the signal, want 503 at once", code, time.Since(signalled))
		}
		time.Sleep(time.Millisecond)
	}
	if code, err := tryCall(h, "/healthz"); err != nil || code != 200 {
		t.Errorf("/healthz during the stop = %d %v, want 200", code, err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve returned %v", err)
		}
		if took := time.Since(signalled); took > delay/2 {
			t.Errorf("Serve returned %v after the signal, want well before the readiness delay of %v: no traffic listener to keep accepting", took, delay)
		}
	case <-time.After(delay):
		t.Fatalf("Serve did not return within the readiness delay of %v: a process without a traffic listener waits for nothing", delay)
	}
	if code, err := tryCall(h, "/readyz"); err != nil || code != 503 {
		t.Errorf("/readyz after Serve returned = %d %v, want 503 until the caller closes the health listener", code, err)
	}
	if _, err := tryCall(h, "/healthz"); err != nil {
		t.Errorf("the health listener closed with Serve: %v", err)
	}
	srv.CloseHealth()
	if _, err := tryCall(h, "/healthz"); err == nil {
		t.Error("the health listener is open after CloseHealth")
	}
	if len(logs.Find(t, "shutdown complete")) != 1 {
		t.Errorf("shutdown complete: %v", logs.Find(t, "shutdown complete"))
	}
}

// TestListenersByRole is T-1223: gateway only has no administration listener; admin only has no inference
// listener; each stops as it does today, the health listener last.
func TestListenersByRole(t *testing.T) {
	t.Run("gateway only", func(t *testing.T) {
		srv, up, logs, cancel, done, admin := startServerOpts(t,
			func(c *config.Config) {
				withHealth(c)
				c.Shutdown.ReadinessDelay = config.Duration(600 * time.Millisecond)
			},
			func(o *Options, _ *fakeprovider.Server) { o.NoAdmin = true; o.Admin = nil })
		if srv.InferenceAddr() == nil || srv.HealthAddr() == nil {
			t.Fatal("the inference and the health listeners are expected")
		}
		if srv.AdminAddr() != nil {
			t.Errorf("an administration listener is bound at %v", srv.AdminAddr())
		}
		for _, l := range logs.Find(t, "listening") {
			if l["listener"] == "admin" {
				t.Errorf("a listening line for the administration listener: %v", l)
			}
		}
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
		resp, err := postStream(t, srv, fakeprovider.ModelGatedStream)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		cancel()
		testutil.Eventually(t, 3*time.Second, "readiness to fall on the health listener", func() bool {
			code, err := tryCall(srv.HealthAddr(), "/readyz")
			return err == nil && code == 503
		})
		// The drain waits for the stream; the health listener is still there.
		select {
		case <-done:
			t.Fatal("Serve returned with a stream in flight")
		case <-time.After(900 * time.Millisecond):
		}
		if code, err := tryCall(srv.HealthAddr(), "/healthz"); err != nil || code != 200 {
			t.Errorf("/healthz while draining = %d %v", code, err)
		}
		up.Release()
		_, _ = io.Copy(io.Discard, resp.Body)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return")
		}
		if _, err := tryCall(srv.HealthAddr(), "/healthz"); err == nil {
			t.Error("the health listener is open after Serve returned")
		}
		if n := admin.n.Load(); n != 0 {
			t.Errorf("%d requests reached an administration handler that is not mounted", n)
		}
	})

	t.Run("admin only", func(t *testing.T) {
		srv, _, logs, cancel, done, admin := startServerOpts(t,
			func(c *config.Config) { withHealth(c) },
			func(o *Options, _ *fakeprovider.Server) {
				o.NoInference = true
				o.Authenticator, o.Catalogue, o.Credentials, o.Recorder, o.Tracer = nil, nil, nil, nil, nil
			})
		if srv.AdminAddr() == nil || srv.HealthAddr() == nil {
			t.Fatal("the administration and the health listeners are expected")
		}
		if srv.InferenceAddr() != nil {
			t.Errorf("an inference listener is bound at %v", srv.InferenceAddr())
		}
		for _, l := range logs.Find(t, "listening") {
			if l["listener"] == "inference" {
				t.Errorf("a listening line for the inference listener: %v", l)
			}
		}
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return call(t, srv.AdminAddr(), "GET", "/readyz", nil).code == 200 })
		if a := call(t, srv.AdminAddr(), "GET", "/v1/me", nil); a.code != 200 || admin.n.Load() == 0 {
			t.Errorf("the administration API: %d", a.code)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return")
		}
		if _, err := tryCall(srv.AdminAddr(), "/healthz"); err == nil {
			t.Error("the administration listener is open after Serve returned")
		}
		if _, err := tryCall(srv.HealthAddr(), "/healthz"); err == nil {
			t.Error("the health listener is open after Serve returned")
		}
		if len(logs.Find(t, "shutdown complete")) != 1 {
			t.Errorf("shutdown complete: %v", logs.Find(t, "shutdown complete"))
		}
	})

	t.Run("every role keeps the two listeners and has the health one when set", func(t *testing.T) {
		srv, _, _, _, _, _ := startServerOpts(t, withHealth, nil)
		if srv.InferenceAddr() == nil || srv.AdminAddr() == nil || srv.HealthAddr() == nil {
			t.Errorf("listeners: %v %v %v", srv.InferenceAddr(), srv.AdminAddr(), srv.HealthAddr())
		}
		srv2, _, _, _, _, _ := startServerOpts(t, nil, nil)
		if srv2.HealthAddr() != nil {
			t.Errorf("a health listener without an address: %v", srv2.HealthAddr())
		}
	})
}
