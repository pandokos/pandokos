package sdk

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/gateway"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// certificateLiteral is the placeholder the SDKs send as their API key when the connection carries the
// credential (sprint 8.3, section 5.10).
const certificateLiteral = "client-certificate"

// workloadURI is the one identity the test's authenticator maps to the principal.
const workloadURI = "spiffe://cluster.example.test/ns/sdk/sa/workload"

// certAuth authenticates the keys of the static authenticator and the certificate whose URI is workloadURI.
type certAuth struct {
	inner *testutil.Static
	p     authz.Principal
	mu    sync.Mutex
	seen  int
}

func (a *certAuth) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	return a.inner.Authenticate(ctx, presented, peer)
}

func (a *certAuth) AuthenticateCertificate(_ context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	a.mu.Lock()
	a.seen++
	a.mu.Unlock()
	for _, u := range leaf.URIs {
		if u.String() == workloadURI {
			return a.p, nil
		}
	}
	return authz.Principal{}, authz.ErrUnauthenticated
}

func (a *certAuth) certificates() int { a.mu.Lock(); defer a.mu.Unlock(); return a.seen }

// mtlsServer is the in-process Pandokos with a TLS inference listener that requests client certificates, and the
// files an SDK needs to present one.
type mtlsServer struct {
	baseURL                   string // https://127.0.0.1:port, no provider prefix
	caFile, certFile, keyFile string // the authority of the server; the client certificate and its key
	strangerCert, strangerKey string // a client certificate of an authority the server does not trust: files
	rec                       *testutil.MemoryRecorder
	auth                      *certAuth
	principal                 authz.Principal
	up                        *fakeprovider.Server
}

// startMTLS starts the server over the fake provider up (openai and anthropic, the model of the suites).
func startMTLS(t *testing.T, up *fakeprovider.Server) *mtlsServer {
	t.Helper()
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	cert, err := tls.LoadX509KeyPair(serverCert, serverKey)
	if err != nil {
		t.Fatal(err)
	}
	clientCA, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(clientCA.CertPEM())
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	certPEM, keyPEM, err := clientCA.IssueClient([]string{workloadURI}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sCert, sKey, err := stranger.IssueClient([]string{workloadURI}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &mtlsServer{caFile: serverCA, certFile: write("client.pem", certPEM), keyFile: write("client.key", keyPEM),
		strangerCert: write("stranger.pem", sCert), strangerKey: write("stranger.key", sKey), up: up, principal: testutil.InferencePrincipal()}
	s.auth = &certAuth{inner: testutil.StaticAuthenticator(map[string]authz.Principal{testKey: s.principal}), p: s.principal}
	targets := map[string]gateway.Target{}
	for _, m := range []string{fakeprovider.ModelBasic} {
		targets["openai/"+m] = testutil.TargetFor(up, "openai", m)
		targets["anthropic/"+m] = testutil.TargetForFamily(up, "anthropic", "anthropic", m)
	}
	s.rec = &testutil.MemoryRecorder{}
	tp, _ := testutil.SpanRecorder(t)
	cfg := config.Defaults()
	cfg.Listeners.Inference.Address = "127.0.0.1:0"
	cfg.Listeners.Admin.Address = "127.0.0.1:0"
	cfg.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: &cert, ClientCAs: pool}
	srv, err := server.New(server.Options{
		Config: cfg, Logger: telemetry.NewLogger(io.Discard, "info"), Admin: http.NotFoundHandler(),
		Authenticator: s.auth,
		Catalogue:     testutil.StaticCatalogue(map[string]string{"openai": "openai", "anthropic": "anthropic"}, targets),
		Credentials:   testutil.StaticCredentials(map[string]string{"openai": fixtures.CanaryProviderKey, "anthropic": fixtures.CanaryProviderKey}),
		Egress:        testutil.TestGuard(t),
		Recorder:      s.rec,
		Tracer:        tp,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return srv.Health().Ready(context.Background()) })
	s.baseURL = "https://" + srv.InferenceAddr().String()
	return s
}

// httpClient is a client that trusts the server and presents the certificate files ("" for none).
func (s *mtlsServer) httpClient(t *testing.T, certFile, keyFile string) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(s.caFile)
	if err != nil {
		t.Fatal(err)
	}
	roots.AppendCertsFromPEM(pem)
	cfg := &tls.Config{RootCAs: roots}
	if certFile != "" {
		pair, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, ForceAttemptHTTP2: true}, Timeout: 20 * time.Second}
}

// TestClientCertificate is T-1325 for the Go SDK: the official OpenAI client, with a client certificate on its
// connection and the literal client-certificate as its API key, is served (a completion and a stream); a key that is
// a key still works on the same listener; the literal without a certificate, and with a certificate the server does
// not trust, are refused (the second at the handshake); and the usage of the certificate's request is recorded for
// the service account the certificate maps to. The Python and TypeScript SDKs do the same in their suites.
func TestClientCertificate(t *testing.T) {
	up := fakeprovider.New(t)
	s := startMTLS(t, up)
	base := s.baseURL + "/openai/v1"
	client := func(key string, hc *http.Client) *openai.Client {
		c := openai.NewClient(option.WithBaseURL(base), option.WithAPIKey(key), option.WithHTTPClient(hc), option.WithMaxRetries(0))
		return &c
	}
	good := s.httpClient(t, s.certFile, s.keyFile)

	t.Run("a completion and a stream with the certificate and the literal", func(t *testing.T) {
		c := client(certificateLiteral, good)
		completion, err := c.Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic))
		if err != nil {
			t.Fatalf("a completion: %v", err)
		}
		if len(completion.Choices) == 0 {
			t.Error("no choice")
		}
		stream := c.Chat.Completions.NewStreaming(ctx10(t), params(fakeprovider.ModelBasic))
		n := 0
		for stream.Next() {
			n++
		}
		if err := stream.Err(); err != nil || n == 0 {
			t.Errorf("the stream: %d chunks, %v", n, err)
		}
		if s.auth.certificates() == 0 {
			t.Error("the server never asked its authenticator about a certificate")
		}
	})
	t.Run("the usage is that of the mapped service account", func(t *testing.T) {
		testutil.Eventually(t, 5*time.Second, "the usage records", func() bool { return len(s.rec.Records()) >= 2 })
		for _, r := range s.rec.Records() {
			if r.PrincipalKind != "service_account" || r.PrincipalID != s.principal.ID {
				t.Errorf("a record of principal %s %s, want the service account %s", r.PrincipalKind, r.PrincipalID, s.principal.ID)
			}
		}
	})
	t.Run("a key is still a key, with or without a certificate on the connection", func(t *testing.T) {
		for name, hc := range map[string]*http.Client{"without": s.httpClient(t, "", ""), "with": good} {
			if _, err := client(testKey, hc).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic)); err != nil {
				t.Errorf("a key %s a certificate: %v", name, err)
			}
		}
	})
	t.Run("a wrong key is refused although the certificate is good", func(t *testing.T) {
		if _, err := client("pdk_wrong", good).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic)); err == nil {
			t.Error("a wrong key with a good certificate was served: the certificate is no fallback")
		}
	})
	t.Run("the literal without a certificate is refused", func(t *testing.T) {
		if _, err := client(certificateLiteral, s.httpClient(t, "", "")).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic)); err == nil {
			t.Error("the literal without a certificate was served")
		}
	})
	t.Run("a certificate of an authority the server does not trust fails the handshake", func(t *testing.T) {
		_, err := client(certificateLiteral, s.httpClient(t, s.strangerCert, s.strangerKey)).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic))
		if err == nil {
			t.Error("a certificate of a stranger was served")
		}
	})
}
