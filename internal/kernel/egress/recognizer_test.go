package egress_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// plainOn is an http server on host that counts what reaches it.
func plainOn(t *testing.T, host string) (address string, reached *atomic.Int64) {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Skipf("cannot listen on %s: %v", host, err)
	}
	reached = &atomic.Int64{}
	s := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) })}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return l.Addr().String(), reached
}

func clientCertificate(t *testing.T) (*testcert.CA, *tls.Certificate) {
	t.Helper()
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueClient(nil, []string{"pandokos.example"})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return ca, &cert
}

func recognizerTransport(t *testing.T, g *egress.Guard, o egress.RecognizerOptions) http.RoundTripper {
	t.Helper()
	rt, err := g.Recognizer(o)
	if err != nil {
		t.Fatalf("Recognizer: %v (step C5 writes it)", err)
	}
	return rt
}

// TestRecognizerTransport is T-1880: the transport of Guard.Recognizer.
func TestRecognizerTransport(t *testing.T) {
	t.Run("http to loopback, by address and by name, with no network listed", func(t *testing.T) {
		address, reached := plainOn(t, "127.0.0.1")
		rt := recognizerTransport(t, newGuard(t, egress.Options{}), egress.RecognizerOptions{})
		_, port, _ := net.SplitHostPort(address)
		for _, host := range []string{"127.0.0.1", "localhost"} {
			if status, _, err := do(t, rt, "GET", "http://"+net.JoinHostPort(host, port)+"/", nil); err != nil || status != 200 {
				t.Errorf("%s: %d %v", host, status, err)
			}
		}
		if reached.Load() != 2 {
			t.Errorf("%d requests reached", reached.Load())
		}
	})

	t.Run("http to a private address needs its network", func(t *testing.T) {
		host, ok := privateHost(t)
		if !ok {
			t.Skip("this machine has no private address")
		}
		address, reached := plainOn(t, host)
		g := newGuard(t, egress.Options{})
		elsewhere := netip.MustParsePrefix("192.0.2.0/24")
		for _, networks := range [][]netip.Prefix{nil, {elsewhere}} {
			_, _, err := do(t, recognizerTransport(t, g, egress.RecognizerOptions{LocalNetworks: networks}), "GET", "http://"+address+"/", nil)
			var be *egress.BlockedError
			if !errors.As(err, &be) || be.Reason != egress.BlockNetworkNotAllowed {
				t.Errorf("networks %v: %v, want network_not_allowed", networks, err)
			}
		}
		if reached.Load() != 0 || g.Stats().Blocked[egress.BlockNetworkNotAllowed] < 2 {
			t.Errorf("%d reached, %v", reached.Load(), g.Stats().Blocked)
		}
		own := netip.PrefixFrom(netip.MustParseAddr(host), 32)
		rt := recognizerTransport(t, g, egress.RecognizerOptions{LocalNetworks: []netip.Prefix{elsewhere, own}})
		if status, _, err := do(t, rt, "GET", "http://"+address+"/", nil); err != nil || status != 200 {
			t.Errorf("inside a listed network: %d %v", status, err)
		}
	})

	t.Run("the check is on the address dialled", func(t *testing.T) {
		name, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		addrs, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", name)
		if err != nil || len(addrs) == 0 || addrs[0].IsLoopback() {
			t.Skip("the name of this machine does not resolve to an address that is not loopback")
		}
		rt := recognizerTransport(t, newGuard(t, egress.Options{}), egress.RecognizerOptions{})
		_, _, err = do(t, rt, "GET", "http://"+net.JoinHostPort(name, "9")+"/", nil)
		var be *egress.BlockedError
		if !errors.As(err, &be) || be.Reason != egress.BlockNetworkNotAllowed {
			t.Errorf("a name that resolves outside the networks: %v", err)
		}
	})

	t.Run("a forbidden address, listed or not", func(t *testing.T) {
		rt := recognizerTransport(t, newGuard(t, egress.Options{}), egress.RecognizerOptions{
			LocalNetworks: []netip.Prefix{netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("0.0.0.0/0")}, Certificate: func() *tls.Certificate { _, c := clientCertificate(t); return c }()})
		for _, address := range []string{"http://169.254.169.254/", "https://169.254.169.254/", "http://0.0.0.0:8090/", "https://[fd00:ec2::254]/"} {
			_, _, err := do(t, rt, "GET", address, nil)
			var be *egress.BlockedError
			if !errors.As(err, &be) || be.Reason != egress.BlockForbiddenAddress {
				t.Errorf("%s: %v, want a forbidden address", address, err)
			}
		}
	})

	t.Run("https", func(t *testing.T) {
		clients, cert := clientCertificate(t)
		var peers atomic.Int64
		mutual := func(o srvOpts) srvOpts {
			o.tls = func(c *tls.Config) {
				pool := x509.NewCertPool()
				pool.AppendCertsFromPEM(clients.CertPEM())
				c.ClientCAs, c.ClientAuth = pool, tls.RequireAndVerifyClientCert
			}
			o.handler = func(_ http.ResponseWriter, r *http.Request) {
				peers.Store(int64(len(r.TLS.PeerCertificates)))
			}
			return o
		}
		s := startTLS(t, mutual(srvOpts{}))
		g := newGuard(t, egress.Options{})
		rt := recognizerTransport(t, g, egress.RecognizerOptions{Roots: s.pool(), Certificate: cert})
		if status, _, err := do(t, rt, "GET", hostURL("127.0.0.1", s, "/"), nil); err != nil || status != 200 || peers.Load() == 0 {
			t.Errorf("with the client certificate: %d %v, %d certificates", status, err, peers.Load())
		}
		// A private address needs no listed network with https.
		if h, ok := privateHost(t); ok {
			p := startTLS(t, mutual(srvOpts{host: h, ips: []net.IP{net.ParseIP(h)}}))
			rt := recognizerTransport(t, g, egress.RecognizerOptions{Roots: p.pool(), Certificate: cert})
			if status, _, err := do(t, rt, "GET", hostURL(h, p, "/"), nil); err != nil || status != 200 {
				t.Errorf("https to %s: %d %v", h, status, err)
			}
		}
		without, err := g.Recognizer(egress.RecognizerOptions{Roots: s.pool()})
		if err == nil {
			// The transport may still serve http: an https request without a certificate must not leave.
			before := s.accepted.Load()
			if _, _, err := do(t, without, "GET", hostURL("127.0.0.1", s, "/"), nil); err == nil || s.accepted.Load() != before {
				t.Errorf("https without a client certificate: %v", err)
			}
		}
		// Only the authorities given are trusted.
		other := startTLS(t, mutual(srvOpts{}))
		trusting := newGuard(t, egress.Options{RootCAs: other.pool()})
		_, _, err = do(t, recognizerTransport(t, trusting, egress.RecognizerOptions{Roots: s.pool(), Certificate: cert}), "GET", hostURL("127.0.0.1", other, "/"), nil)
		var cve *tls.CertificateVerificationError
		if !errors.As(err, &cve) {
			t.Errorf("another authority: %v", err)
		}
		if status, _, err := do(t, recognizerTransport(t, trusting, egress.RecognizerOptions{Certificate: cert}), "GET", hostURL("127.0.0.1", other, "/"), nil); err != nil || status != 200 {
			t.Errorf("without roots, those of the guard: %d %v", status, err)
		}
		old := startTLS(t, srvOpts{tls: func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS10, tls.VersionTLS11 }})
		if _, _, err := do(t, recognizerTransport(t, g, egress.RecognizerOptions{Roots: old.pool(), Certificate: cert}), "GET", hostURL("127.0.0.1", old, "/"), nil); err == nil {
			t.Error("a TLS 1.1 server was accepted")
		}
	})

	t.Run("no redirect, no proxy, a pool of its own", func(t *testing.T) {
		target, followed := plainOn(t, "127.0.0.1")
		redirect := httptest.NewServer(http.RedirectHandler("http://"+target+"/", http.StatusTemporaryRedirect))
		t.Cleanup(redirect.Close)
		proxyAddress, proxied := plainOn(t, "127.0.0.1")
		for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY"} {
			t.Setenv(k, "http://"+proxyAddress)
		}
		pu, err := url.Parse("http://" + proxyAddress)
		if err != nil {
			t.Fatal(err)
		}
		g := newGuard(t, egress.Options{Proxy: pu})
		rt := recognizerTransport(t, g, egress.RecognizerOptions{})
		if rt == g.Transport(true) || rt == g.Transport(false) {
			t.Error("the transport of another consumer")
		}
		status, header, err := do(t, rt, "GET", redirect.URL+"/", nil)
		if err != nil || status != http.StatusTemporaryRedirect || header.Get("Location") == "" || followed.Load() != 0 {
			t.Errorf("a redirect: %d %v, followed %d times", status, err, followed.Load())
		}
		if host := testutil.NonLoopbackHost(); host != "" { // Go applies no proxy to loopback
			address, reached := plainOn(t, host)
			own := netip.PrefixFrom(netip.MustParseAddr(host), netip.MustParseAddr(host).BitLen())
			rt := recognizerTransport(t, g, egress.RecognizerOptions{LocalNetworks: []netip.Prefix{own}})
			if _, _, err := do(t, rt, "GET", "http://"+address+"/", nil); err != nil || reached.Load() != 1 {
				t.Errorf("with a proxy configured: %v, %d reached", err, reached.Load())
			}
		}
		if proxied.Load() != 0 {
			t.Errorf("a proxy was contacted %d times", proxied.Load())
		}
	})
}
