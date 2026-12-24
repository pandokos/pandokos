package sdk

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// boundAuth stands for the authentication of a bound token: it accepts the token only on a connection whose
// client certificate has the SHA-256 the token is bound to, and the plain key on any connection. The behaviour
// of the real authentication is held by the tests of package authn; this one holds what the SDKs do with it.
type boundAuth struct {
	token, key string
	bound      [32]byte
	p          authz.Principal
}

func (a *boundAuth) Authenticate(_ context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	switch presented {
	case a.key:
		return a.p, nil
	case a.token:
		if len(peer) == 0 {
			return authz.Principal{}, authz.ErrUnauthenticated
		}
		sum := sha256.Sum256(peer[0].Raw)
		if subtle.ConstantTimeCompare(sum[:], a.bound[:]) != 1 {
			return authz.Principal{}, authz.ErrUnauthenticated
		}
		return a.p, nil
	}
	return authz.Principal{}, authz.ErrUnauthenticated
}

// boundServer is the in-process Pandokos with a TLS inference listener that requests client certificates, a
// token bound to a certificate, and the files an SDK needs to present the certificate.
type boundServer struct {
	baseURL                   string
	caFile, certFile, keyFile string
	token                     string // the bound token: the SDKs send it as their API key
}

func startBound(t *testing.T, up *fakeprovider.Server) *boundServer {
	t.Helper()
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	cert, err := tls.LoadX509KeyPair(serverCert, serverKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueClient([]string{"spiffe://cluster.example.test/ns/sdk/sa/bound"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := &boundServer{caFile: serverCA, certFile: write("client.pem", certPEM), keyFile: write("client.key", keyPEM), token: testutil.NewKey(t)}
	auth := &boundAuth{token: s.token, key: testKey, bound: sha256.Sum256(pair.Certificate[0]), p: testutil.InferencePrincipal()}
	targets := map[string]gateway.Target{
		"openai/" + fakeprovider.ModelBasic:    testutil.TargetFor(up, "openai", fakeprovider.ModelBasic),
		"anthropic/" + fakeprovider.ModelBasic: testutil.TargetForFamily(up, "anthropic", "anthropic", fakeprovider.ModelBasic),
	}
	tp, _ := testutil.SpanRecorder(t)
	cfg := config.Defaults()
	cfg.Listeners.Inference.Address = "127.0.0.1:0"
	cfg.Listeners.Admin.Address = "127.0.0.1:0"
	cfg.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: &cert, RequestClientCertificate: true}
	srv, err := server.New(server.Options{
		Config: cfg, Logger: telemetry.NewLogger(io.Discard, "info"), Admin: http.NotFoundHandler(),
		Authenticator: auth,
		Catalogue:     testutil.StaticCatalogue(map[string]string{"openai": "openai", "anthropic": "anthropic"}, targets),
		Credentials:   testutil.StaticCredentials(map[string]string{"openai": fixtures.CanaryProviderKey, "anthropic": fixtures.CanaryProviderKey}),
		Egress:        testutil.TestGuard(t),
		Pseudonymizer: testutil.NoPseudonymizer{},
		Recorder:      &testutil.MemoryRecorder{},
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

func (s *boundServer) httpClient(t *testing.T, withCertificate bool) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(s.caFile)
	if err != nil {
		t.Fatal(err)
	}
	roots.AppendCertsFromPEM(pem)
	cfg := &tls.Config{RootCAs: roots}
	if withCertificate {
		pair, err := tls.LoadX509KeyPair(s.certFile, s.keyFile)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, ForceAttemptHTTP2: true}, Timeout: 20 * time.Second}
}

// TestCertificateBoundToken is T-1360 for the Go SDK: the official OpenAI client, with a bound token as its API
// key and the certificate on its HTTP client, completes a chat and a stream; the same token without the certificate
// is the SDK's authentication error (a 401), and so is a plain wrong key. The Python and TypeScript SDKs (OpenAI
// and Anthropic) do the same in their suites, against the same kind of server.
func TestCertificateBoundToken(t *testing.T) {
	up := fakeprovider.New(t)
	s := startBound(t, up)
	client := func(key string, hc *http.Client) *openai.Client {
		c := openai.NewClient(option.WithBaseURL(s.baseURL+"/openai/v1"), option.WithAPIKey(key), option.WithHTTPClient(hc), option.WithMaxRetries(0))
		return &c
	}
	t.Run("a completion and a stream with the token and the certificate", func(t *testing.T) {
		c := client(s.token, s.httpClient(t, true))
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
	})
	t.Run("the same token without the certificate is an authentication error", func(t *testing.T) {
		_, err := client(s.token, s.httpClient(t, false)).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic))
		var apiErr *openai.Error
		if err == nil || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
			t.Errorf("the bound token without the certificate: %v, want the SDK's 401", err)
		}
	})
	t.Run("a key is still a key", func(t *testing.T) {
		for name, with := range map[string]bool{"without": false, "with": true} {
			if _, err := client(testKey, s.httpClient(t, with)).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic)); err != nil {
				t.Errorf("a key %s a certificate: %v", name, err)
			}
		}
	})
	t.Run("a wrong key is refused although the certificate is there", func(t *testing.T) {
		if _, err := client("pdk_wrong", s.httpClient(t, true)).Chat.Completions.New(ctx10(t), params(fakeprovider.ModelBasic)); err == nil {
			t.Error("a wrong key with a certificate was served")
		}
	})
}
