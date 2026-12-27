package call_test

// Failures, cancellation, the cap, no retry and the two classes of destination (sprint 15.2, sections 5.6 and 5.7):
// T-1721 to T-1726.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/test/testutil"
)

// noTransportText demands that nothing of an error of the transport is in an answer of Pandokos.
func noTransportText(t *testing.T, what string, a answer) {
	t.Helper()
	for _, w := range []string{"127.0.0.1", "localhost", "x509", "certificate", "refused", "dial", "context", "EOF", "http://", "https://"} {
		if strings.Contains(string(a.Body), w) {
			t.Errorf("%s: the answer says %q: %s", what, w, a.Body)
		}
	}
	// Why the guard refused a destination is told to nobody, in the body or in a header.
	told := fmt.Sprint(a.Header, string(a.Body))
	for _, reason := range egress.BlockReasons {
		if strings.Contains(told, reason) {
			t.Errorf("%s: the answer tells the cause: %s", what, told)
		}
	}
}

// T-1721: a silent API, a stalled one, an unreachable one and an untrusted one.
func TestUpstreamFailures(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	api.script(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/stalls") {
			_, _ = io.WriteString(w, "some")
			_ = http.NewResponseController(w).Flush()
		}
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	})

	t.Run("a silent API is 504", func(t *testing.T) {
		b := newBroker(t, api, func(o *call.Options) { o.Timeout = 50 * time.Millisecond })
		a := b.get(t, "/silent")
		ownAnswer(t, "silent", a, 504, call.CodeUpstreamTimeout)
		noTransportText(t, "silent", a)
		if l := b.line(t); l["upstream_error"] != "timeout" || l["outcome"] != "pandokos_error" {
			t.Errorf("the line %v", l)
		}
	})
	t.Run("max_duration before the headers is 504", func(t *testing.T) {
		b := newBroker(t, api, func(o *call.Options) { o.Timeout, o.MaxDuration = 50*time.Millisecond, 50*time.Millisecond })
		ownAnswer(t, "max", b.get(t, "/silent"), 504, call.CodeUpstreamTimeout)
	})
	t.Run("an API that stalls after its headers is cut", func(t *testing.T) {
		b := newBroker(t, api, func(o *call.Options) { o.Timeout, o.MaxDuration = 500*time.Millisecond, 500*time.Millisecond })
		a := b.get(t, "/stalls")
		apiAnswer(t, "stalls", a, 200)
		if a.Err == nil {
			t.Errorf("the caller read %q whole", a.Body)
		}
		if l := b.line(t); l["outcome"] != "timeout" {
			t.Errorf("the line %v", l)
		}
	})
	for name, base := range map[string]func() *url.URL{
		"a refused connection": func() *url.URL { return &url.URL{Scheme: "http", Host: reservedAddr(t), Path: "/base"} },
		"an untrusted certificate": func() *url.URL {
			s := newTLSAPI(t)
			return s.base()
		},
	} {
		t.Run(name+" is 502", func(t *testing.T) {
			b := newBroker(t, api)
			b.connect(base(), true)
			a := b.get(t, "")
			ownAnswer(t, name, a, 502, call.CodeUpstreamUnreachable)
			noTransportText(t, name, a)
			if l := b.line(t); l["upstream_error"] != "connect" {
				t.Errorf("the line %v", l)
			}
		})
	}
}

// T-1722: the caller leaves, before the answer and during it: the API sees its request cancelled.
func TestCallerLeaves(t *testing.T) {
	t.Parallel()
	for _, during := range []bool{false, true} {
		name := map[bool]string{false: "before the answer", true: "during the answer"}[during]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := newAPI(t)
			arrived, cancelled, stop := make(chan struct{}, 2), make(chan time.Time, 2), make(chan struct{})
			t.Cleanup(func() { close(stop) })
			api.script(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					return
				}
				if during {
					_, _ = io.WriteString(w, "some")
					_ = http.NewResponseController(w).Flush()
				}
				arrived <- struct{}{}
				select {
				case <-r.Context().Done():
					cancelled <- time.Now()
				case <-stop:
				}
			})
			b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent = 1 })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			got := make(chan struct{}, 1)
			go func() {
				resp, err := client.Do(b.request(ctx, t, "GET", "/-/connections/crm", nil))
				if err == nil {
					_, _ = io.ReadFull(resp.Body, make([]byte, 4))
					got <- struct{}{}
					_, _ = io.ReadAll(resp.Body)
					resp.Body.Close()
					return
				}
				got <- struct{}{}
			}()
			await(t, arrived, "the call to reach the API")
			if during {
				await(t, got, "the first piece")
			}
			left := time.Now()
			cancel()
			if at := await(t, cancelled, "the API to see the cancellation"); at.Sub(left) > time.Second {
				t.Errorf("cancelled after %v", at.Sub(left))
			}
			b.finished(t, 1)
			if l := b.line(t); l["outcome"] != "client_cancelled" {
				t.Errorf("the line %v", l)
			}
			// The slot is free.
			apiAnswer(t, "after", b.do(t, "POST", "/-/connections/crm", ""), 200)
		})
	}
}

// T-1723: at most max_concurrent calls are in flight; one more is refused at once; every way out frees the slot.
func TestCap(t *testing.T) {
	t.Parallel()
	const n = 3
	api := newAPI(t)
	held, release := make(chan struct{}, n), make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	defer free()
	api.script(func(_ http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/held") {
			held <- struct{}{}
			<-release
		}
	})
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent = n })
	answers := make(chan answer, n)
	for range n {
		go func() {
			resp, err := client.Do(b.request(context.Background(), t, "GET", "/-/connections/crm/held", nil))
			if err != nil {
				answers <- answer{Err: err}
				return
			}
			answers <- read(resp)
		}()
	}
	for range n {
		await(t, held, "the held calls")
	}
	// The next one is refused while the others are still held: it is not queued.
	a := b.get(t, "")
	ownAnswer(t, "over the cap", a, 503, call.CodeUnavailable)
	if a.Header.Get("Retry-After") != "1" {
		t.Errorf("Retry-After %q", a.Header.Get("Retry-After"))
	}
	if len(answers) != 0 {
		t.Error("a held call ended")
	}
	free()
	for range n {
		apiAnswer(t, "held", await(t, answers, "the held answers"), 200)
	}
	b.finished(t, n)
	apiAnswer(t, "after the release", b.get(t, ""), 200)

	// Every way out gives the slot back: with one slot, a call still passes after each.
	one := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent = 1 })
	one.conns.set("off", conn{err: call.ErrDisabled})
	refused := func() { one.connect(&url.URL{Scheme: "http", Host: reservedAddr(t)}, true) }
	restore := func() { one.connect(api.base(), true); one.rec.set(nil, nil) }
	for name, leave := range map[string]func(){
		"a refusal": func() {
			ownAnswer(t, "disabled", one.do(t, "GET", "/-/connections/off", ""), 409, call.CodeConnectionDisabled)
		},
		"a failure": func() { refused(); ownAnswer(t, "refused", one.get(t, ""), 502, call.CodeUpstreamUnreachable) },
		"a panic":   func() { one.rec.set(nil, "boom"); ownAnswer(t, "panic", one.get(t, ""), 500, call.CodeInternal) },
		"a cancellation": func() {
			ctx, cancel := context.WithCancel(context.Background())
			arrived := make(chan struct{}, 1)
			stall := newAPI(t)
			stall.script(func(_ http.ResponseWriter, r *http.Request) { arrived <- struct{}{}; <-r.Context().Done() })
			one.connect(stall.base(), true)
			go func() {
				resp, err := client.Do(one.request(ctx, t, "GET", "/-/connections/crm", nil))
				if err == nil {
					resp.Body.Close()
				}
			}()
			await(t, arrived, "the call to cancel")
			cancel()
			one.finished(t, 1)
		},
	} {
		leave()
		restore()
		apiAnswer(t, "after "+name, one.get(t, ""), 200)
	}
	if _, active := one.metrics.snapshot(); active != 0 {
		t.Errorf("%d calls in flight after all of them ended", active)
	}
}

// T-1724: a request is sent once.
func TestNoRetry(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	// A first call leaves a connection that the next one reuses.
	apiAnswer(t, "warm", b.get(t, ""), 200)
	api.script(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		c, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = c.Close()
		}
	})
	before := api.count()
	ownAnswer(t, "closed", b.do(t, "POST", "/-/connections/crm", "a body"), 502, call.CodeUpstreamUnreachable)
	if n := api.count() - before; n != 1 {
		t.Errorf("the API received %d requests, want 1", n)
	}
}

// T-1725: a connection that is not private reaches public addresses only; a private one the listed networks only.
func TestClasses(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	tlsAPI := newTLSAPI(t)
	named := func(a *fakeAPI, scheme string) *url.URL {
		_, port, _ := net.SplitHostPort(a.srv.Listener.Addr().String())
		return &url.URL{Scheme: scheme, Host: "localhost:" + port, Path: "/base"}
	}
	for name, c := range map[string]struct {
		base     *url.URL
		private  bool
		networks []netip.Prefix
		reason   string // "": the call passes
	}{
		"not private, a name of loopback": {named(tlsAPI, "https"), false, loopback, egress.BlockPrivateAddress},
		"not private, a literal":          {tlsAPI.base(), false, loopback, egress.BlockPrivateAddress},
		"private inside a network":        {api.base(), true, loopback, ""},
		"private, a name inside":          {named(api, "http"), true, loopback, ""},
		"private outside the networks":    {api.base(), true, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, egress.BlockNetworkNotAllowed},
		"private, a name outside":         {named(api, "http"), true, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, egress.BlockNetworkNotAllowed},
		"private with no network":         {api.base(), true, nil, egress.BlockNetworkNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBroker(t, api, func(o *call.Options) { o.Private = testutil.TestGuard(t).Within(c.networks) })
			b.connect(c.base, c.private)
			before := api.count() + tlsAPI.count()
			a := b.get(t, "")
			if c.reason == "" {
				apiAnswer(t, name, a, 200)
				return
			}
			ownAnswer(t, name, a, 403, call.CodeDestinationNotAllowed)
			noTransportText(t, name, a)
			if api.count()+tlsAPI.count() != before {
				t.Error("something reached the API")
			}
			blocked := b.logs.Find(t, "egress blocked")
			if len(blocked) != 1 || blocked[0]["reason"] != c.reason || blocked[0]["request_id"] != a.Header.Get(call.HeaderRequestID) {
				t.Errorf("egress blocked: %v", blocked)
			}
			if l := b.line(t); l["upstream_error"] != "egress" || l["egress_reason"] != c.reason {
				t.Errorf("the line %v", l)
			}
		})
	}
}

// T-1726: behind a proxy, a public connection leaves through CONNECT and a private one never does.
func TestProxy(t *testing.T) {
	t.Parallel()
	api, public := newAPI(t), newTLSAPI(t)
	// The proxy joins every CONNECT to the TLS API, whatever name it is asked for: example.com is a name of its
	// certificate.
	var mu sync.Mutex
	var connects []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		connects = append(connects, r.Method+" "+r.Host)
		mu.Unlock()
		upstream, err := net.DialTimeout("tcp", public.srv.Listener.Addr().String(), long)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer upstream.Close()
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(upstream, c); done <- struct{}{} }()
		go func() { _, _ = io.Copy(c, upstream); done <- struct{}{} }()
		<-done
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	guard := testutil.TestGuard(t, func(o *egress.Options) {
		o.Proxy = proxyURL
		o.RootCAs = public.srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	})
	b := newBroker(t, api, func(o *call.Options) { o.Public, o.Private = guard.Transport(false), guard.Within(loopback) })

	b.connect(&url.URL{Scheme: "https", Host: "example.com", Path: "/base"}, false)
	apiAnswer(t, "public", b.get(t, "/x"), 200)
	mu.Lock()
	seen := append([]string(nil), connects...)
	mu.Unlock()
	if len(seen) != 1 || seen[0] != "CONNECT example.com:443" || public.count() != 1 {
		t.Errorf("the proxy saw %v, the API %d requests", seen, public.count())
	}

	b.connect(api.base(), true)
	apiAnswer(t, "private", b.get(t, "/x"), 200)
	mu.Lock()
	defer mu.Unlock()
	if len(connects) != 1 || api.count() != 1 {
		t.Errorf("a private connection went through the proxy: %v", connects)
	}
}
