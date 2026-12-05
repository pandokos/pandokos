package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// leafAuth authenticates the one certificate whose DNS name it knows, and any key that is testKey.
type leafAuth struct {
	mu     sync.Mutex
	leaves []*x509.Certificate
	inner  *testutil.Static
	p      authz.Principal
}

func (a *leafAuth) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	return a.inner.Authenticate(ctx, presented, peer)
}

func (a *leafAuth) AuthenticateCertificate(_ context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	a.mu.Lock()
	a.leaves = append(a.leaves, leaf)
	a.mu.Unlock()
	if len(leaf.DNSNames) == 1 && leaf.DNSNames[0] == "workload.example.test" {
		return a.p, nil
	}
	return authz.Principal{}, authz.ErrUnauthenticated
}

func (a *leafAuth) seen() int { a.mu.Lock(); defer a.mu.Unlock(); return len(a.leaves) }

// clientWith returns a client that presents the certificate when the server asks for one, and counts the
// asks: the callback of a client is called only when the server sends a CertificateRequest.
func clientWith(pool *x509.CertPool, certPEM, keyPEM []byte, asked *atomic.Int64) *http.Client {
	var cert *tls.Certificate
	if certPEM != nil {
		c, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			panic(err)
		}
		cert = &c
	}
	return tlsClient(pool, func(c *tls.Config) {
		c.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			asked.Add(1)
			if cert == nil {
				return &tls.Certificate{}, nil
			}
			return cert, nil
		}
	})
}

func pemPool(t *testing.T, pems ...[]byte) *x509.CertPool {
	t.Helper()
	pool := x509.NewCertPool()
	for _, p := range pems {
		if b, _ := pem.Decode(p); b == nil {
			t.Fatal("not PEM")
		}
		pool.AppendCertsFromPEM(p)
	}
	return pool
}

// TestClientCertificateHandshake is T-1323: a listener that has client authorities requests a certificate and
// does not require one. No certificate: the connection is made and the request reaches the handler. A
// certificate of an unknown authority, one whose extended key usage lacks client authentication and one that
// has expired fail the handshake. A good certificate reaches the handler as the connection's peer. The
// administration and health listeners never request a certificate, whatever the configuration of the other.
func TestClientCertificateHandshake(t *testing.T) {
	cert, serverPool := tlsFor(t)
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	clientPool := pemPool(t, ca.CertPEM())

	auth := &leafAuth{inner: testutil.StaticAuthenticator(map[string]authz.Principal{testKey: testutil.InferencePrincipal()}), p: testutil.InferencePrincipal()}
	srv, _, _, _, _, _ := startServerOpts(t, func(c *config.Config) {
		c.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert, ClientCAs: clientPool}
		c.Listeners.Admin.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
		c.Listeners.Health.Address = "127.0.0.1:0"
	}, func(o *Options, _ *fakeprovider.Server) { o.Authenticator = auth })

	inference := "https://" + srv.InferenceAddr().String()
	goodCert, goodPriv, err := ca.IssueClient(nil, []string{"workload.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	stranger, strangerKey, _ := other.IssueClient(nil, []string{"workload.example.test"})
	noUsage, noUsageKey, _ := ca.IssueClient(nil, []string{"workload.example.test"}, testcert.WithoutClientAuth())
	now := time.Now()
	expired, expiredKey, _ := ca.IssueClient(nil, []string{"workload.example.test"}, testcert.WithValidity(now.Add(-2*time.Hour), now.Add(-time.Hour)))

	ready := func(cl *http.Client) bool {
		r, err := getFrom(t, cl, inference, "/readyz")
		return err == nil && r.StatusCode == 200
	}
	var asked atomic.Int64
	testutil.Eventually(t, 5*time.Second, "the inference listener", func() bool { return ready(clientWith(serverPool, nil, nil, &asked)) })

	t.Run("no certificate: the connection is made", func(t *testing.T) {
		cl := tlsClient(serverPool, nil) // no certificate configured at all
		if !ready(cl) {
			t.Fatal("a client with no certificate did not connect")
		}
		// And a request with a key reaches the handler and is served.
		req, _ := http.NewRequest(http.MethodPost, inference+"/openai/v1/chat/completions",
			strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"hello"}]}`))
		req.Header.Set("Authorization", "Bearer "+testKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("a key without a certificate: status %d", resp.StatusCode)
		}
	})

	t.Run("a certificate that the handshake refuses", func(t *testing.T) {
		for name, c := range map[string]struct{ cert, key []byte }{
			"an unknown authority":   {stranger, strangerKey},
			"no client-auth usage":   {noUsage, noUsageKey},
			"an expired certificate": {expired, expiredKey},
		} {
			var n atomic.Int64
			cl := clientWith(serverPool, c.cert, c.key, &n)
			if _, err := getFrom(t, cl, inference, "/readyz"); err == nil {
				t.Errorf("%s: the handshake succeeded", name)
			}
			if n.Load() == 0 {
				t.Errorf("%s: the server did not request a certificate", name)
			}
		}
	})

	t.Run("a good certificate reaches the handler", func(t *testing.T) {
		var n atomic.Int64
		cl := clientWith(serverPool, goodCert, goodPriv, &n)
		req, _ := http.NewRequest(http.MethodPost, inference+"/openai/v1/chat/completions",
			strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"hello"}]}`))
		req.Header.Set("Authorization", "Bearer client-certificate")
		req.Header.Set("Content-Type", "application/json")
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatalf("a good certificate: %v", err)
		}
		resp.Body.Close()
		if n.Load() == 0 {
			t.Error("the server did not request a certificate")
		}
		if auth.seen() == 0 {
			t.Error("the leaf did not reach the authenticator: the gateway must take it from the connection")
		}
		if resp.StatusCode != 200 {
			t.Errorf("a request authenticated by a certificate: status %d", resp.StatusCode)
		}
	})

	t.Run("a resumed session still carries the leaf", func(t *testing.T) {
		// Each request is a new connection (no keep-alive) and the client keeps its session tickets, so the
		// second handshake resumes the first. The server must still hand the leaf to the authenticator: a
		// resumed session that arrived with no peer certificate would be a request with no identity.
		var n atomic.Int64
		cl := clientWith(serverPool, goodCert, goodPriv, &n)
		tr := cl.Transport.(*http.Transport)
		tr.DisableKeepAlives = true
		tr.TLSClientConfig.ClientSessionCache = tls.NewLRUClientSessionCache(4)
		before := auth.seen()
		resumed := false
		for i := 0; i < 3; i++ {
			req, _ := http.NewRequest(http.MethodPost, inference+"/openai/v1/chat/completions",
				strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"hello"}]}`))
			req.Header.Set("Authorization", "Bearer client-certificate")
			req.Header.Set("Content-Type", "application/json")
			resp, err := cl.Do(req)
			if err != nil {
				t.Fatalf("request %d: %v", i, err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Errorf("request %d: status %d", i, resp.StatusCode)
			}
			if i > 0 && resp.TLS != nil && resp.TLS.DidResume {
				resumed = true
			}
		}
		if !resumed {
			t.Fatal("no connection resumed a session: the case does not test resumption")
		}
		if got := auth.seen() - before; got != 3 {
			t.Errorf("the authenticator saw %d leaves for 3 requests: a resumed session lost its peer certificate", got)
		}
	})

	t.Run("the other listeners never request one", func(t *testing.T) {
		for name, addr := range map[string]net.Addr{"admin": srv.AdminAddr()} {
			var n atomic.Int64
			cl := clientWith(serverPool, goodCert, goodPriv, &n)
			if _, err := getFrom(t, cl, "https://"+addr.String(), "/healthz"); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if n.Load() != 0 {
				t.Errorf("%s: the listener requested a client certificate", name)
			}
		}
		var n atomic.Int64
		health := srv.HealthAddr()
		if health != nil {
			cl := clientWith(serverPool, goodCert, goodPriv, &n)
			if r, err := getFrom(t, cl, "http://"+health.String(), "/healthz"); err != nil || r.StatusCode != 200 {
				t.Errorf("health: %v %v", r, err)
			}
			if n.Load() != 0 {
				t.Error("health: requested a client certificate")
			}
		}
	})
}
