package authn

import (
	"crypto/x509"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func leafWith(t testing.TB, uris []string, dns []string) *x509.Certificate {
	t.Helper()
	c := &x509.Certificate{DNSNames: dns}
	for _, s := range uris {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatalf("url %q: %v", s, err)
		}
		c.URIs = append(c.URIs, u)
	}
	return c
}

// TestCertificateIdentity is T-1316: the table of section 5.10. SPIFFE and other URIs, normalisation, each
// refusal, the DNS fallback, and the subject's common name is never an identity.
func TestCertificateIdentity(t *testing.T) {
	long := "spiffe://example.org/" + strings.Repeat("a", 2048)
	rows := []struct {
		name     string
		uris     []string
		dns      []string
		cn       string
		kind     string
		identity string
		reason   string // the refusal, empty: accepted
	}{
		{name: "a SPIFFE ID", uris: []string{"spiffe://example.org/ns/payments/sa/batch"}, kind: "uri", identity: "spiffe://example.org/ns/payments/sa/batch"},
		{name: "scheme and host in lower case, the path as it is", uris: []string{"spiffe://Example.ORG/ns/Payments/SA/Batch"}, kind: "uri", identity: "spiffe://example.org/ns/Payments/SA/Batch"},
		{name: "another URI scheme", uris: []string{"https://Service.Example.com/workloads/a"}, kind: "uri", identity: "https://service.example.com/workloads/a"},
		{name: "a trust domain alone", uris: []string{"spiffe://example.org"}, kind: "uri", identity: "spiffe://example.org"},
		{name: "a trailing slash is kept", uris: []string{"spiffe://example.org/ns/"}, kind: "uri", identity: "spiffe://example.org/ns/"},
		{name: "the URI wins over a DNS name", uris: []string{"spiffe://example.org/a"}, dns: []string{"svc.example.org"}, kind: "uri", identity: "spiffe://example.org/a"},
		{name: "two URIs", uris: []string{"spiffe://example.org/a", "spiffe://example.org/b"}, reason: ReasonAmbiguousIdentity},
		{name: "two URIs and one DNS name", uris: []string{"spiffe://example.org/a", "spiffe://example.org/b"}, dns: []string{"svc.example.org"}, reason: ReasonAmbiguousIdentity},
		{name: "user information", uris: []string{"spiffe://user@example.org/a"}, reason: ReasonIdentityNotAcceptable},
		{name: "user information with a password", uris: []string{"spiffe://user:pw@example.org/a"}, reason: ReasonIdentityNotAcceptable},
		{name: "a port", uris: []string{"spiffe://example.org:8443/a"}, reason: ReasonIdentityNotAcceptable},
		{name: "a query", uris: []string{"spiffe://example.org/a?x=1"}, reason: ReasonIdentityNotAcceptable},
		{name: "a fragment", uris: []string{"spiffe://example.org/a#f"}, reason: ReasonIdentityNotAcceptable},
		{name: "longer than 2048 bytes", uris: []string{long}, reason: ReasonIdentityNotAcceptable},
		{name: "one DNS name", dns: []string{"svc.example.com"}, kind: "dns", identity: "svc.example.com"},
		{name: "a DNS name in lower case without the trailing dot", dns: []string{"Svc.Example.COM."}, kind: "dns", identity: "svc.example.com"},
		{name: "two DNS names", dns: []string{"a.example.com", "b.example.com"}, reason: ReasonAmbiguousIdentity},
		{name: "a wildcard DNS name", dns: []string{"*.example.com"}, reason: ReasonIdentityNotAcceptable},
		{name: "no name at all", reason: ReasonNoIdentity},
		{name: "the common name is not an identity", cn: "svc.example.com", reason: ReasonNoIdentity},
		{name: "a common name that looks like a SPIFFE ID", cn: "spiffe://example.org/a", reason: ReasonNoIdentity},
		{name: "the common name does not break a tie", dns: []string{"a.example.com", "b.example.com"}, cn: "a.example.com", reason: ReasonAmbiguousIdentity},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			leaf := leafWith(t, r.uris, r.dns)
			leaf.Subject.CommonName = r.cn
			kind, identity, err := CertificateIdentity(leaf)
			if r.reason == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if kind != r.kind || identity != r.identity {
					t.Fatalf("got (%q, %q), want (%q, %q)", kind, identity, r.kind, r.identity)
				}
				return
			}
			if err == nil {
				t.Fatalf("accepted as (%q, %q), want %s", kind, identity, r.reason)
			}
			var f *Failure
			if !errors.As(err, &f) || f.Reason != r.reason {
				t.Fatalf("error %v, want a *Failure with reason %s", err, r.reason)
			}
			if kind != "" || identity != "" {
				t.Errorf("a refusal returned (%q, %q)", kind, identity)
			}
			// A failure is logged with its reason and nothing else: the identity is not in the error.
			for _, s := range append(append([]string{}, r.uris...), r.dns...) {
				if len(s) < 200 && strings.Contains(err.Error(), s) {
					t.Errorf("the error carries the identity %q: %v", s, err)
				}
			}
		})
	}

	t.Run("the reasons are in the closed list", func(t *testing.T) {
		in := map[string]bool{}
		for _, r := range Reasons {
			in[r] = true
		}
		for _, r := range []string{ReasonTenantNotPinned, ReasonCertificateExpired, ReasonAmbiguousIdentity, ReasonIdentityNotAcceptable,
			ReasonNoIdentity, ReasonScopeUnknown, ReasonIdentityNotMapped, ReasonNoCertificate, ReasonLifetimeTooLong} {
			if !in[r] {
				t.Errorf("%s is not in Reasons, so not in the documented list", r)
			}
		}
	})
	t.Run("the kind certificate has its own letter", func(t *testing.T) {
		if KindCertificate == KindTenant || KindCertificate == KindPlatform {
			t.Error("KindCertificate collides with another kind")
		}
		if CertificatePlaceholder != "client-certificate" {
			t.Errorf("placeholder %q", CertificatePlaceholder)
		}
	})
}
