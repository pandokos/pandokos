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

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// peerAuth is an authenticator that records what the gateway hands it: the presented credential and the
// certificates of the connection. It authenticates the credentials of its map. It also has the method that the
// authenticators of sprint 8.3 had for a certificate: nothing may call it any more.
type peerAuth struct {
	mu         sync.Mutex
	principals map[string]authz.Principal
	calls      []peerCall
	legacy     int
}

type peerCall struct {
	presented string
	peer      []*x509.Certificate
}

func (a *peerAuth) Authenticate(_ context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, peerCall{presented, peer})
	if p, ok := a.principals[presented]; ok {
		return p, nil
	}
	return authz.Principal{}, &peerFailure{reason: "unknown_key"}
}

// AuthenticateCertificate is the certificate credential of sprint 8.3: a request must never reach it.
func (a *peerAuth) AuthenticateCertificate(_ context.Context, _ *x509.Certificate) (authz.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.legacy++
	for _, p := range a.principals {
		return p, nil
	}
	return authz.Principal{}, &peerFailure{reason: "unknown_key"}
}

func (a *peerAuth) seen() []peerCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]peerCall(nil), a.calls...)
}

type peerFailure struct{ reason string }

func (f *peerFailure) Error() string { return "peerFailure: " + f.reason }
func (f *peerFailure) Unwrap() error { return authz.ErrUnauthenticated }
func (f *peerFailure) Detail() struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string } {
	return struct{ Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string }{Reason: f.reason}
}

func clientLeaf(t *testing.T, ca *testcert.CA) *x509.Certificate {
	t.Helper()
	certPEM, _, err := ca.IssueClient(nil, []string{"workload.example.test"})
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

// connection is the TLS state of a request: what a listener that requests, and does not verify, client
// certificates leaves in it (VerifiedChains empty).
type connection struct {
	tls   bool
	peers []*x509.Certificate
	// verified fills VerifiedChains, as the listener of sprint 8.3 did: nothing may be trusted from it.
	verified bool
}

func serveOn(h *harness, method, path string, body []byte, hdr http.Header, c connection) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range hdr {
		req.Header[k] = v
	}
	if c.tls {
		req.TLS = &tls.ConnectionState{HandshakeComplete: true, PeerCertificates: c.peers}
		if c.verified && len(c.peers) > 0 {
			req.TLS.VerifiedChains = [][]*x509.Certificate{c.peers}
		}
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

type familyCase struct {
	name, path string
	body       []byte
	header     func(value string) http.Header // the family's native credential header; "" for none
}

func familyCases() []familyCase {
	return []familyCase{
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
}

// TestPeerCertificates is T-1346: the handler hands the authenticator the peer certificates of the connection it
// terminated, and nil without TLS; a request with no credential header is malformed with or without a
// certificate; the string client-certificate is an ordinary credential; no header is read as a certificate
// and none is sent to the provider, in every family.
func TestPeerCertificates(t *testing.T) {
	t.Parallel()
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	inter, err := ca.IssueIntermediate()
	if err != nil {
		t.Fatal(err)
	}
	leaf, middle := clientLeaf(t, inter), clientLeaf(t, ca) // the second stands for an intermediate: any further certificate
	forwarded := []string{"Client-Cert", "Client-Cert-Chain", "X-Forwarded-Client-Cert", "X-SSL-Client-Cert", "X-Client-Cert", "X-Ssl-Cert"}

	for _, f := range familyCases() {
		t.Run(f.name, func(t *testing.T) {
			principal := testutil.InferencePrincipal()
			newAuth := func() *peerAuth {
				return &peerAuth{principals: map[string]authz.Principal{testKey: principal}}
			}
			build := func(a *peerAuth) *harness {
				return newFamilies(t, func(o *gateway.Options) { o.Authenticator = a })
			}

			t.Run("the connection's certificates reach the authenticator, leaf first", func(t *testing.T) {
				a := newAuth()
				h := build(a)
				for name, c := range map[string]connection{
					"unverified": {tls: true, peers: []*x509.Certificate{leaf, middle}},
					"verified":   {tls: true, peers: []*x509.Certificate{leaf, middle}, verified: true},
				} {
					before := len(a.seen())
					rec := serveOn(h, http.MethodPost, f.path, f.body, f.header(testKey), c)
					if rec.Code != 200 {
						t.Fatalf("%s: status %d\n%s", name, rec.Code, rec.Body.String())
					}
					got := a.seen()
					if len(got) != before+1 {
						t.Fatalf("%s: %d calls to Authenticate, want 1", name, len(got)-before)
					}
					call := got[len(got)-1]
					if call.presented != testKey {
						t.Errorf("%s: presented %q", name, call.presented)
					}
					if len(call.peer) != 2 || !call.peer[0].Equal(leaf) || !call.peer[1].Equal(middle) {
						t.Errorf("%s: peer = %d certificates, want the leaf and the second, in order", name, len(call.peer))
					}
				}
			})
			t.Run("without TLS the peer is nil, with TLS and no certificate it is empty", func(t *testing.T) {
				a := newAuth()
				h := build(a)
				for name, c := range map[string]connection{"no TLS": {}, "TLS, no certificate": {tls: true}} {
					if rec := serveOn(h, http.MethodPost, f.path, f.body, f.header(testKey), c); rec.Code != 200 {
						t.Fatalf("%s: status %d", name, rec.Code)
					}
				}
				got := a.seen()
				if len(got) != 2 || got[0].peer != nil || len(got[1].peer) != 0 {
					t.Errorf("peers: %+v", got)
				}
			})
			t.Run("no credential header is malformed, with or without a certificate", func(t *testing.T) {
				for name, c := range map[string]connection{
					"no TLS":                       {},
					"TLS, no certificate":          {tls: true},
					"a certificate":                {tls: true, peers: []*x509.Certificate{leaf}},
					"a certificate with its chain": {tls: true, peers: []*x509.Certificate{leaf}, verified: true},
				} {
					a := newAuth()
					h := build(a)
					rec := serveOn(h, http.MethodPost, f.path, f.body, f.header(""), c)
					if rec.Code != 401 {
						t.Errorf("%s: status %d, want 401: a certificate is not a credential", name, rec.Code)
					}
					if !strings.Contains(h.logs.String(), `"reason":"malformed"`) {
						t.Errorf("%s: the log does not say malformed:\n%s", name, h.logs.String())
					}
					if len(a.seen()) != 0 || a.legacy != 0 {
						t.Errorf("%s: an authenticator was asked (%d calls, %d by certificate)", name, len(a.seen()), a.legacy)
					}
				}
			})
			t.Run("client-certificate is an ordinary credential", func(t *testing.T) {
				for name, c := range map[string]connection{
					"no certificate": {tls: true},
					"a certificate":  {tls: true, peers: []*x509.Certificate{leaf}, verified: true},
				} {
					a := newAuth()
					h := build(a)
					rec := serveOn(h, http.MethodPost, f.path, f.body, f.header("client-certificate"), c)
					if rec.Code != 401 {
						t.Errorf("%s: status %d, want 401", name, rec.Code)
					}
					got := a.seen()
					if len(got) != 1 || got[0].presented != "client-certificate" {
						t.Errorf("%s: the string was not handed to Authenticate as any other credential: %+v", name, got)
					}
					if !strings.Contains(h.logs.String(), `"reason":"unknown_key"`) || strings.Contains(h.logs.String(), `"reason":"no_certificate"`) {
						t.Errorf("%s: the log:\n%s", name, h.logs.String())
					}
					if a.legacy != 0 {
						t.Errorf("%s: the certificate credential was used", name)
					}
				}
			})
			t.Run("a key with a certificate is the key alone", func(t *testing.T) {
				a := newAuth()
				h := build(a)
				if rec := serveOn(h, http.MethodPost, f.path, f.body, f.header("pdk_wrong"), connection{tls: true, peers: []*x509.Certificate{leaf}, verified: true}); rec.Code != 401 {
					t.Errorf("a wrong key and a certificate: status %d", rec.Code)
				}
				if a.legacy != 0 {
					t.Error("a certificate was a fallback for a wrong key")
				}
			})
			t.Run("a header that carries a certificate is not a certificate and goes nowhere", func(t *testing.T) {
				a := newAuth()
				h := build(a)
				hdr := f.header("")
				for _, name := range forwarded {
					hdr.Set(name, "MIIBfake%2Bcertificate;Subject=workload.example.test;URI=spiffe://x/y")
				}
				if rec := serveOn(h, http.MethodPost, f.path, f.body, hdr, connection{}); rec.Code != 401 {
					t.Errorf("status %d, want 401: a forwarded certificate must not authenticate", rec.Code)
				}
				if len(a.seen()) != 0 || a.legacy != 0 {
					t.Errorf("a forwarded header reached an authenticator: %d calls, %d by certificate", len(a.seen()), a.legacy)
				}
				// With a key the same headers authenticate nothing, change nothing the authenticator sees, and
				// reach no provider.
				a2 := newAuth()
				h2 := build(a2)
				hdr = f.header(testKey)
				for _, name := range forwarded {
					hdr.Set(name, "MIIBfake%2Bcertificate")
				}
				rec := serveOn(h2, http.MethodPost, f.path, f.body, hdr, connection{})
				if rec.Code != 200 {
					t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
				}
				if got := a2.seen(); len(got) != 1 || got[0].peer != nil {
					t.Errorf("a forwarded header became a peer certificate: %+v", got)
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

// TestLedgerRecordsBinding is T-1347: the usage record of a bound token says certificate_bound true, of an
// unbound token false, of a key nothing. (The attribute of M17 is held by telemetry.TestBindingInTheReference for the instrument and authn.TestTokenBinding for the attempt.)
func TestLedgerRecordsBinding(t *testing.T) {
	t.Parallel()
	keyP := testutil.InferencePrincipal()
	unbound := testutil.InferencePrincipal()
	unbound.IssuerID, unbound.Subject = "0192f0f0-0000-7000-8000-0000000000a1", "workload-1"
	bound := unbound
	bound.CertificateBound = true
	a := &peerAuth{principals: map[string]authz.Principal{"key": keyP, "unbound-token": unbound, "bound-token": bound}}
	for _, f := range familyCases() {
		t.Run(f.name, func(t *testing.T) {
			for name, c := range map[string]struct {
				cred string
				want *bool
			}{
				"a key":            {"key", nil},
				"an unbound token": {"unbound-token", ptr(false)},
				"a bound token":    {"bound-token", ptr(true)},
			} {
				h := newFamilies(t, func(o *gateway.Options) { o.Authenticator = a })
				rec := serveOn(h, http.MethodPost, f.path, f.body, f.header(c.cred), connection{})
				if rec.Code != 200 {
					t.Fatalf("%s: status %d\n%s", name, rec.Code, rec.Body.String())
				}
				r := h.oneRecord(t)
				switch {
				case c.want == nil && r.CertificateBound != nil:
					t.Errorf("%s: certificate_bound = %v, want none", name, *r.CertificateBound)
				case c.want != nil && r.CertificateBound == nil:
					t.Errorf("%s: certificate_bound is none, want %v", name, *c.want)
				case c.want != nil && *r.CertificateBound != *c.want:
					t.Errorf("%s: certificate_bound = %v, want %v", name, *r.CertificateBound, *c.want)
				}
				if c.want != nil && r.PrincipalKind != "token" || c.want == nil && r.PrincipalKind != "service_account" {
					t.Errorf("%s: principal_kind %q", name, r.PrincipalKind)
				}
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
