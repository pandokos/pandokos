package egress_test

// The transport that reaches the listed private networks only (sprint 15.2, T-1729).

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/test/testutil"
)

func prefixes(list ...string) (p []netip.Prefix) {
	for _, s := range list {
		p = append(p, netip.MustParsePrefix(s))
	}
	return p
}

func roundTrip(t *testing.T, rt http.RoundTripper, target string) (string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func blockedFor(err error) string {
	var b *egress.BlockedError
	if errors.As(err, &b) {
		return b.Reason
	}
	return ""
}

// counted is a server on loopback that counts its connections.
func counted(t *testing.T) (s *httptest.Server, accepted, closed *atomic.Int64) {
	t.Helper()
	accepted, closed = &atomic.Int64{}, &atomic.Int64{}
	s = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "inside") }))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			accepted.Add(1)
		case http.StateClosed:
			closed.Add(1)
		}
	}
	s.Start()
	t.Cleanup(s.Close)
	return s, accepted, closed
}

// T-1729
func TestWithin(t *testing.T) {
	t.Parallel()
	s, accepted, closed := counted(t)
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	// A proxy that must never be asked.
	var proxied atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	g := newGuard(t, egress.Options{Proxy: proxyURL})

	t.Run("inside a network passes, over http and without the proxy", func(t *testing.T) {
		rt := g.Within(prefixes("127.0.0.0/8", "::1/128"))
		for _, target := range []string{s.URL, "http://localhost:" + port} {
			body, err := roundTrip(t, rt, target)
			if err != nil || body != "inside" {
				t.Errorf("%s: %q %v", target, body, err)
			}
		}
		if proxied.Load() != 0 {
			t.Error("the proxy was asked")
		}
	})

	t.Run("refusals, for names and literals", func(t *testing.T) {
		before := accepted.Load()
		ten := g.Within(prefixes("10.0.0.0/8", "169.254.0.0/16"))
		narrow := g.Within(prefixes("10.0.0.0/8"))
		for _, c := range []struct {
			name, target, reason string
			rt                   http.RoundTripper
		}{
			{"private outside, a literal", s.URL, egress.BlockNetworkNotAllowed, narrow},
			{"private outside, a name", "http://localhost:" + port, egress.BlockNetworkNotAllowed, narrow},
			{"private outside, IPv4-mapped", "http://[::ffff:127.0.0.1]:" + port, egress.BlockNetworkNotAllowed, narrow},
			{"private outside, over https", "https://192.168.1.1/", egress.BlockNetworkNotAllowed, narrow},
			{"public", "http://8.8.8.8/", egress.BlockNetworkNotAllowed, ten},
			{"public IPv4-mapped", "http://[::ffff:8.8.8.8]/", egress.BlockNetworkNotAllowed, narrow},
			{"forbidden, though a prefix holds it", "http://169.254.169.254/", egress.BlockForbiddenAddress, ten},
			{"forbidden IPv4-mapped", "http://[::ffff:169.254.169.254]/", egress.BlockForbiddenAddress, ten},
			{"an empty list reaches nothing", s.URL, egress.BlockNetworkNotAllowed, g.Within(nil)},
			{"an empty list reaches nothing by name", "http://localhost:" + port, egress.BlockNetworkNotAllowed, g.Within(nil)},
		} {
			_, err := roundTrip(t, c.rt, c.target)
			if blockedFor(err) != c.reason {
				t.Errorf("%s: %v, want %s", c.name, err, c.reason)
			}
		}
		if accepted.Load() != before {
			t.Error("a refused request connected")
		}
	})

	t.Run("its pool is its own and CloseIdleConnections closes it", func(t *testing.T) {
		g := newGuard(t, egress.Options{})
		// The private transport leaves an idle connection to the server.
		if _, err := roundTrip(t, g.Transport(true), s.URL); err != nil {
			t.Fatal(err)
		}
		before := accepted.Load()
		if _, err := roundTrip(t, g.Within(nil), s.URL); blockedFor(err) != egress.BlockNetworkNotAllowed {
			t.Errorf("a connection of the private transport's pool was reused: %v", err)
		}
		rt := g.Within(prefixes("127.0.0.0/8"))
		if _, err := roundTrip(t, rt, s.URL); err != nil {
			t.Fatal(err)
		}
		if accepted.Load() != before+1 {
			t.Errorf("%d connections accepted, want 1 new one", accepted.Load()-before)
		}
		gone := closed.Load()
		g.CloseIdleConnections()
		testutil.Eventually(t, 2*time.Second, "the idle connections to be closed", func() bool { return closed.Load() >= gone+2 })
	})

	t.Run("the reasons and the counters are seven", func(t *testing.T) {
		if len(egress.BlockReasons) != 7 || !slices.Contains(egress.BlockReasons, egress.BlockNetworkNotAllowed) {
			t.Errorf("BlockReasons %v", egress.BlockReasons)
		}
		if n := len(g.Stats().Blocked); n != 7 {
			t.Errorf("Stats has %d reasons", n)
		}
	})
}
