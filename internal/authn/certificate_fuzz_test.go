package authn

import (
	"crypto/x509"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// The check constraints of migration 0019 that an accepted identity must satisfy (certificate_mapping_
// identity_format, and the form of a scope's pattern for an exact identity).
var (
	identityFormat = regexp.MustCompile(`^[^[:space:][:cntrl:]]+$`)
	uriForm        = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[a-z0-9]([a-z0-9.-]{0,253}[a-z0-9])?(/[^?#]*)?$`)
	dnsForm        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
)

// FuzzCertificateIdentity is T-1317: never a panic, and an accepted identity satisfies the table's check
// constraint (the same expressions as migration 0019 uses for a mapping's identity and a scope's pattern).
func FuzzCertificateIdentity(f *testing.F) {
	for _, s := range [][3]string{
		{"spiffe://example.org/ns/a/sa/b", "", ""},
		{"SPIFFE://EXAMPLE.org/Path", "", ""},
		{"spiffe://u@example.org/a", "", ""},
		{"spiffe://example.org:80/a", "", ""},
		{"spiffe://example.org/a?q#f", "", ""},
		{"", "svc.example.com", ""},
		{"", "Svc.Example.COM.", ""},
		{"", "*.example.com", ""},
		{"spiffe://a/b", "x.example.com", "spiffe://a/c"},
		{"", "", ""},
		{"urn:isbn:1", "", ""},
		{"spiffe://exa mple.org/a", "", ""},
		{"spiffe://example.org/\x00", "", ""},
		{"", "a\tb.example.com", ""},
		{"", "xn--bcher-kva.example", ""},
	} {
		f.Add(s[0], s[1], s[2])
	}
	f.Fuzz(func(t *testing.T, uri1, dns1, uri2 string) {
		leaf := &x509.Certificate{}
		for _, s := range []string{uri1, uri2} {
			if s == "" {
				continue
			}
			u, err := url.Parse(s)
			if err != nil {
				continue
			}
			leaf.URIs = append(leaf.URIs, u)
		}
		if dns1 != "" {
			leaf.DNSNames = []string{dns1}
		}
		kind, identity, err := CertificateIdentity(leaf)
		if err != nil {
			var fl *Failure
			if !errors.As(err, &fl) {
				t.Fatalf("a refusal that is not a *Failure: %v", err)
			}
			if kind != "" || identity != "" {
				t.Fatalf("a refusal returned (%q, %q)", kind, identity)
			}
			return
		}
		if !identityFormat.MatchString(identity) || len(identity) > 2048 {
			t.Fatalf("accepted %q, which the mapping's check constraint refuses", identity)
		}
		switch kind {
		case "uri":
			if !uriForm.MatchString(identity) {
				t.Fatalf("accepted the URI %q, which is not of the form of a scope's pattern", identity)
			}
			u, err := url.Parse(identity)
			if err != nil || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.Scheme != strings.ToLower(u.Scheme) || u.Host != strings.ToLower(u.Host) {
				t.Fatalf("accepted the URI %q, which is not normalised (%v)", identity, err)
			}
		case "dns":
			if !dnsForm.MatchString(identity) || strings.HasSuffix(identity, ".") || strings.Contains(identity, "*") {
				t.Fatalf("accepted the DNS name %q", identity)
			}
		default:
			t.Fatalf("kind %q", kind)
		}
	})
}
