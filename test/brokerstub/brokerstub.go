// Package brokerstub is what the connections of a test installation call: an external API, the authorization
// server that issues the tokens (test/fakeidp) and the proxy through which the public addresses of an application
// are reached. The restore drill (test/drill) and the upgrade suite (test/upgrade) use it, so it has no build tag.
package brokerstub

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// Origin is the public origin of the installation, at which the return of a consent is registered.
const Origin = "https://broker.example.test"

// Stub is the running doubles.
type Stub struct {
	IdP     *fakeidp.Server
	Private string // the external API on loopback, for the connections marked private
	Public  string // the same API with TLS, for an application
	CAFile  string // the authorities of the provider and of the API with TLS

	proxy string

	mu   sync.Mutex
	seen map[string]string // the credential each call arrived with, by its path
}

// Start starts the doubles; they stop with tb. The file of the authorities is written into dir.
func Start(tb testing.TB, dir string) *Stub {
	tb.Helper()
	s := &Stub{IdP: fakeidp.Start(tb, fakeidp.Options{}), seen: map[string]string{}}
	s.IdP.RegisterRedirectURI(Origin + "/-/oauth/callback")
	s.IdP.SignInAs("person")
	proxy, _ := testutil.ConnectProxy(tb)
	s.proxy = proxy.String()

	api := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen[r.URL.Path] = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Unlock()
		_, _ = io.WriteString(rw, "ok")
	})
	plain := httptest.NewServer(api)
	tb.Cleanup(plain.Close)
	s.Private = plain.URL

	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		tb.Fatal(err)
	}
	cert, key, err := ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(24*time.Hour))
	if err != nil {
		tb.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		tb.Fatal(err)
	}
	secure := httptest.NewUnstartedServer(api)
	secure.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	secure.StartTLS()
	tb.Cleanup(secure.Close)
	u, err := url.Parse(secure.URL)
	if err != nil {
		tb.Fatal(err)
	}
	s.Public = "https://localhost:" + u.Port()

	bundle, err := os.ReadFile(s.IdP.CAFile())
	if err != nil {
		tb.Fatal(err)
	}
	s.CAFile = filepath.Join(dir, "upstream-ca.pem")
	if err := os.WriteFile(s.CAFile, append(bundle, ca.CertPEM()...), 0o600); err != nil {
		tb.Fatal(err)
	}
	return s
}

// Env is the configuration an installation needs to call the doubles.
func (s *Stub) Env() []string {
	return append(instance.BrokerEnv(), "PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN="+Origin,
		"PANDOKOS_UPSTREAM_PROXY_URL="+s.proxy, "PANDOKOS_UPSTREAM_TLS_CA_FILE="+s.CAFile)
}

// Received is the credential (the Authorization header without "Bearer ") that the API received with the call of
// the path, and whether it received that call at all.
func (s *Stub) Received(path string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	got, ok := s.seen[path]
	return got, ok
}

// ApplicationArgs is the command that writes the OAuth application of an organization on the provider and the API
// with TLS, with the client secret in secretFile.
func (s *Stub) ApplicationArgs(organization, name, secretFile string) []string {
	return []string{"organization", "oauth-application", "set", "--base-url", s.Public, "--authorization-url", s.IdP.AuthorizeURL(),
		"--token-url", s.IdP.TokenURL(), "--revocation-url", s.IdP.RevocationURL(), "--client-id", s.IdP.ClientID(), "--scope", "read",
		"--client-secret-file", secretFile, organization, name}
}

// Consent plays the person at the provider for the address of a consent that was started, and returns the path and
// query of the return to the inference listener.
func (s *Stub) Consent(tb testing.TB, authorizationURL string) string {
	tb.Helper()
	_, location := s.IdP.Authorize(authorizationURL)
	back, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, Origin+"/-/oauth/callback?") {
		tb.Fatalf("the provider did not send the person back to Pandokos")
	}
	return back.RequestURI()
}
