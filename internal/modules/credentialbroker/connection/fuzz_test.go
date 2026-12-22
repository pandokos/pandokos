package connection_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// T-1651: an accepted base address canonicalizes to a fixed point with no user information, query or fragment.
func FuzzCanonicalBaseURL(f *testing.F) {
	for _, s := range []string{"https://api.example.test", "HTTPS://API.Example.test:8443/v1/", "http://10.0.0.1/a", "https://[2001:db8::1]:1/x",
		"https://u:p@host.example.test", "https://host.example.test/a/../b", "https://host.example.test/a?b#c", "https://host.example.test/%2e", "https://", ""} {
		f.Add(s, false)
		f.Add(s, true)
	}
	// The seeds are not vacuous: a plain address is accepted.
	if _, err := connection.CanonicalBaseURL("https://api.example.test", false); err != nil {
		f.Fatalf("a plain address is refused: %v", err)
	}
	f.Fuzz(func(t *testing.T, raw string, private bool) {
		got, err := connection.CanonicalBaseURL(raw, private)
		if err != nil {
			return
		}
		again, err := connection.CanonicalBaseURL(got, private)
		if err != nil || again != got {
			t.Fatalf("%q canonicalizes to %q and then to %q, %v", raw, got, again, err)
		}
		u, err := url.Parse(got)
		if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Host == "" || strings.ContainsAny(got, "#?@%") {
			t.Fatalf("%q canonicalizes to %q", raw, got)
		}
	})
}

// T-1651: an accepted header name is never forbidden in another case.
func FuzzHeaderName(f *testing.F) {
	for _, s := range append(append([]string{"x-api-key", "Authorization", "X-Proxy", "secx", ""}, forbiddenHeaders...), "Proxy-Authorization", "SEC-Fetch", "X-Forwarded-For", "X-Pandokos-Tenant") {
		f.Add(s)
	}
	if _, err := (connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key"}).Canonical(); err != nil {
		f.Fatalf("a plain header name is refused: %v", err)
	}
	f.Fuzz(func(t *testing.T, name string) {
		s, err := (connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: name}).Canonical()
		if err != nil {
			return
		}
		got := s.HeaderName
		if got != strings.ToLower(got) || !strings.EqualFold(got, name) {
			t.Fatalf("%q canonicalizes to %q", name, got)
		}
		for _, h := range forbiddenHeaders {
			if strings.EqualFold(got, h) {
				t.Fatalf("%q is accepted and is the forbidden %s", name, h)
			}
		}
		for _, p := range forbiddenPrefixes {
			if strings.HasPrefix(strings.ToLower(got), p) {
				t.Fatalf("%q is accepted and has the forbidden prefix %s", name, p)
			}
		}
	})
}
