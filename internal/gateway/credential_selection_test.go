package gateway_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/gateway"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// certAuth is an Authenticator that also accepts client certificates, and records what it was asked.
type certAuth struct {
	mu        sync.Mutex
	key       string
	identity  string // the DNS name of the leaf that authenticates
	principal authz.Principal
	keys      []string
	leaves    []*x509.Certificate
}

func (c *certAuth) Authenticate(_ context.Context, presented string, _ []*x509.Certificate) (authz.Principal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys = append(c.keys, presented)
	if presented == c.key {
		return c.principal, nil
	}
	return authz.Principal{}, &failure{reason: "unknown_key"}
}

func (c *certAuth) AuthenticateCertificate(_ context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leaves = append(c.leaves, leaf)
	if len(leaf.DNSNames) == 1 && leaf.DNSNames[0] == c.identity {
		return c.principal, nil
	}
	return authz.Principal{}, &failure{reason: "scope_unknown"}
}

func (c *certAuth) calls() (keys []string, leaves int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.keys...), len(c.leaves)
}

type failure struct{ reason string }

func (f *failure) Error() string { return "failure: " + f.reason }
func (f *failure) Unwrap() error { return authz.ErrUnauthenticated }
func (f *failure) Detail() struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject string } {
	return struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject string }{Reason: f.reason}
}

// leaf returns a client certificate for the DNS name, issued by a throw-away authority.
func leaf(t *testing.T, name string) *x509.Certificate {
	t.Helper()
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, _, err := ca.IssueClient(nil, []string{name})
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// serve sends the request straight to the handler, as the server does after a handshake that verified the
// peer's certificate (cert nil: no certificate was presented).
func serve(h *harness, method, path string, body []byte, hdr http.Header, cert *x509.Certificate) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range hdr {
		req.Header[k] = v
	}
	if cert != nil {
		req.TLS = &tls.ConnectionState{HandshakeComplete: true, PeerCertificates: []*x509.Certificate{cert}, VerifiedChains: [][]*x509.Certificate{{cert}}}
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

// TestCredentialSelection is T-1322: the table of section 5.10 for the header of every family. A key or a
// token is authenticated alone and a wrong one is refused whether or not a certificate came with it; with no
// credential, or the literal client-certificate, a verified certificate authenticates; with neither a
// certificate nor a header the request is refused, and a header that carries a certificate is no certificate:
// it is not read, and it is not sent to the provider.
func TestCredentialSelection(t *testing.T) {
	t.Parallel()
	const literal = "client-certificate"
	type family struct {
		name, path string
		body       []byte
		header     func(value string) http.Header // the family's native credential header, "" for none
	}
	fams := []family{
		{"openai", route, chat(fakeprovider.ModelBasic, false), func(v string) http.Header {
			h := http.Header{"Content-Type": {"application/json"}}
			if v != "" {
				h.Set("Authorization", "Bearer "+v)
			}
			return h
		}},
		{"anthropic, X-Api-Key", anthropicRoute, messages(fakeprovider.ModelBasic, false), func(v string) http.Header {
			h := http.Header{"Content-Type": {"application/json"}, "Anthropic-Version": {anthropicVersion}}
			if v != "" {
				h.Set("X-Api-Key", v)
			}
			return h
		}},
		{"anthropic, bearer", anthropicRoute, messages(fakeprovider.ModelBasic, false), func(v string) http.Header {
			h := http.Header{"Content-Type": {"application/json"}, "Anthropic-Version": {anthropicVersion}}
			if v != "" {
				h.Set("Authorization", "Bearer "+v)
			}
			return h
		}},
	}
	forwarded := []string{"Client-Cert", "Client-Cert-Chain", "X-Forwarded-Client-Cert", "X-SSL-Client-Cert", "X-Client-Cert", "X-Ssl-Cert"}

	for _, f := range fams {
		t.Run(f.name, func(t *testing.T) {
			good := leaf(t, "workload.example.test")
			stranger := leaf(t, "stranger.example.test")
			newAuth := func() *certAuth {
				return &certAuth{key: testKey, identity: "workload.example.test", principal: testutil.InferencePrincipal()}
			}
			build := func(a *certAuth) *harness {
				return newFamilies(t, func(o *gateway.Options) { o.Authenticator = a })
			}
			cases := []struct {
				name       string
				value      string
				cert       *x509.Certificate
				status     int
				keys       []string // what Authenticate was given
				certTried  bool
				failReason string
			}{
				{"a key, no certificate", testKey, nil, 200, []string{testKey}, false, ""},
				{"a key and a certificate", testKey, good, 200, []string{testKey}, false, ""},
				{"a wrong key and a certificate that would authenticate", "pdk_wrong", good, 401, []string{"pdk_wrong"}, false, "unknown_key"},
				{"a wrong key, no certificate", "pdk_wrong", nil, 401, []string{"pdk_wrong"}, false, "unknown_key"},
				{"no credential, a certificate", "", good, 200, nil, true, ""},
				{"the literal, a certificate", literal, good, 200, nil, true, ""},
				{"the literal, a certificate that is not mapped", literal, stranger, 401, nil, true, "scope_unknown"},
				{"no credential, no certificate", "", nil, 401, nil, false, "malformed"},
				{"the literal, no certificate", literal, nil, 401, nil, false, "no_certificate"},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					a := newAuth()
					h := build(a)
					rec := serve(h, http.MethodPost, f.path, f.body, f.header(c.value), c.cert)
					if rec.Code != c.status {
						t.Fatalf("status %d, want %d\n%s", rec.Code, c.status, rec.Body.String())
					}
					keys, leaves := a.calls()
					if strings.Join(keys, ",") != strings.Join(c.keys, ",") {
						t.Errorf("Authenticate was called with %v, want %v", keys, c.keys)
					}
					if (leaves > 0) != c.certTried {
						t.Errorf("AuthenticateCertificate called %d times, want called: %v", leaves, c.certTried)
					}
					if c.status == 401 {
						lines := h.logs.String()
						if !strings.Contains(lines, `"reason":"`+c.failReason+`"`) {
							t.Errorf("the log does not say %q:\n%s", c.failReason, lines)
						}
						if strings.Contains(lines, "workload.example.test") || strings.Contains(lines, "stranger.example.test") {
							t.Error("a log line carries the certificate identity")
						}
					}
				})
			}

			t.Run("a header that carries a certificate is not a certificate", func(t *testing.T) {
				a := newAuth()
				h := build(a)
				hdr := f.header("")
				for _, name := range forwarded {
					hdr.Set(name, "MIIBfake%2Bcertificate;Subject=workload.example.test;URI=spiffe://x/y")
				}
				rec := serve(h, http.MethodPost, f.path, f.body, hdr, nil)
				if rec.Code != 401 {
					t.Errorf("status %d, want 401: a forwarded certificate must not authenticate", rec.Code)
				}
				if keys, leaves := a.calls(); len(keys) != 0 || leaves != 0 {
					t.Errorf("a forwarded header reached an authenticator: %v keys, %d certificates", keys, leaves)
				}
				// With a key, the same headers authenticate nothing and reach no provider.
				hdr = f.header(testKey)
				for _, name := range forwarded {
					hdr.Set(name, "MIIBfake%2Bcertificate")
				}
				h2 := build(newAuth())
				rec = serve(h2, http.MethodPost, f.path, f.body, hdr, nil)
				if rec.Code != 200 {
					t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
				}
				reqs := h2.up.Requests()
				if len(reqs) == 0 {
					t.Fatal("the provider was not called")
				}
				for _, name := range forwarded {
					if reqs[len(reqs)-1].Header.Get(name) != "" {
						t.Errorf("the header %s was forwarded to the provider", name)
					}
				}
			})
		})
	}
}
