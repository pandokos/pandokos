// Package destination is the rule of the address of a text export: what may be written, how the connection to it
// is made and where the traces go on it. The write of the settings and the exporter both take it from here.
package destination

import (
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
)

// listed says whether the installation names the host as one that may be at a private address.
func listed(host string, private []string) bool {
	return slices.ContainsFunc(private, func(h string) bool { return strings.EqualFold(h, name(host)) })
}

// Allowed applies to a destination the rules of the other outgoing destinations: https to a public host, and http
// or a private address only for a host of private. A secret has no place in the address, which is shown and
// exported: no user information and no query.
func Allowed(raw string, private []string) bool {
	if outbox.ValidateURL(raw, private) != nil {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.ForceQuery {
		return false
	}
	// A client maps a host in other than ASCII to another one, which can be of this machine: none is taken.
	if strings.ContainsFunc(u.Hostname(), func(r rune) bool { return r > 0x7f }) {
		return false
	}
	host := name(u.Hostname())
	if host == "" {
		return false
	}
	// The check of the address above reads an address only in its full form, and a name with dots at its end not
	// at all: both are decided here on the host without them.
	if a, err := netip.ParseAddr(host); err == nil {
		c := egress.Classify(a.Unmap().WithZone(""))
		return c != egress.AddrForbidden && (c != egress.AddrPrivate || listed(host, private))
	}
	// A resolver reads a number, or a short or hexadecimal form, as an address: none of them is a name.
	if numeric(host[strings.LastIndexByte(host, '.')+1:]) {
		return false
	}
	return (host != "localhost" && !strings.HasSuffix(host, ".localhost")) || listed(host, private)
}

// name is the host in lower case, without the dots that may end it.
func name(host string) string { return strings.ToLower(strings.TrimRight(host, ".")) }

// numeric says whether the last label of a host is a number, decimal or hexadecimal.
func numeric(label string) bool {
	if hex, ok := strings.CutPrefix(label, "0x"); ok {
		return strings.Trim(hex, "0123456789abcdef") == ""
	}
	return label != "" && strings.Trim(label, "0123456789") == ""
}

// Transport takes each request to the round tripper of the class of its host, of those of the egress guard, which
// checks the address at each connection: a host of private may be at a private address, no other.
func Transport(of func(private bool) http.RoundTripper, private []string) http.RoundTripper {
	return byHost{of: of, private: private}
}

type byHost struct {
	of      func(private bool) http.RoundTripper
	private []string
}

func (t byHost) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.of(listed(r.URL.Hostname(), t.private)).RoundTrip(r)
}

// Traces is where traces go on a destination: the endpoint is a base address, as that of any OTLP exporter, and one
// that already names the path of traces is taken as it is.
func Traces(u *url.URL) *url.URL {
	if strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/v1/traces") {
		return u
	}
	return u.JoinPath("v1/traces")
}
