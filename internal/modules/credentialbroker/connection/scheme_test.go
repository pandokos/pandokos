package connection_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// forbiddenHeaders and forbiddenPrefixes are the names of section 5.3 that a header scheme refuses.
var (
	forbiddenHeaders = []string{"host", "content-length", "content-type", "content-encoding", "transfer-encoding", "connection", "keep-alive", "te",
		"trailer", "upgrade", "expect", "cookie", "set-cookie", "forwarded", "via"}
	forbiddenPrefixes = []string{"proxy-", "sec-", "x-forwarded-", "x-pandokos-"}
)

// T-1648: the closed list of four schemes; the pattern of header_name, its lower-casing and every forbidden name and
// prefix; the rules of username; a member of another scheme is refused.
func TestScheme(t *testing.T) {
	apiKey := func(h string) connection.Scheme {
		return connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: h}
	}
	basic := func(u string) connection.Scheme { return connection.Scheme{Type: connection.SchemeBasic, Username: u} }
	accept := func(s, want connection.Scheme) {
		t.Helper()
		got, err := s.Canonical(false)
		if err != nil || !got.Equal(want) {
			t.Errorf("Canonical(%+v) = %+v, %v; want %+v", s, got, err, want)
		}
	}
	refuse := func(s connection.Scheme, field string) {
		t.Helper()
		if _, err := s.Canonical(false); err == nil || fieldOf(err) != field {
			t.Errorf("Canonical(%+v) = %v, want an error on %s", s, err, field)
		}
	}

	if connection.SchemeAPIKeyHeader != "api_key_header" || connection.SchemeBearer != "bearer" || connection.SchemeBasic != "basic" {
		t.Error("the schemes are not api_key_header, bearer and basic")
	}
	if want := []string{"api_key_header", "bearer", "basic", "oauth2_client_credentials", "oauth2_authorization_code"}; !slices.Equal(connection.Types, want) {
		t.Errorf("Types = %v, want %v", connection.Types, want)
	}
	bearer := connection.Scheme{Type: connection.SchemeBearer}
	accept(bearer, bearer)
	for _, typ := range []connection.SchemeType{"", "api_key", "oauth2", "Bearer", "BASIC", "query"} {
		refuse(connection.Scheme{Type: typ}, "scheme.type")
	}

	accept(apiKey("x-api-key"), apiKey("x-api-key"))
	accept(apiKey("X-API-Key"), apiKey("x-api-key"))
	accept(apiKey("Authorization"), apiKey("authorization"))
	accept(apiKey("a"), apiKey("a"))
	accept(apiKey("x-"+strings.Repeat("a", 62)), apiKey("x-"+strings.Repeat("a", 62)))
	accept(apiKey("proxy"), apiKey("proxy"))
	accept(apiKey("sec"), apiKey("sec"))
	for _, h := range []string{"", "-x", "x api", "x_api", "x:api", "x.api", "x-api\n", "é", strings.Repeat("a", 65)} {
		refuse(apiKey(h), "scheme.header_name")
	}
	for _, h := range forbiddenHeaders {
		refuse(apiKey(h), "scheme.header_name")
		refuse(apiKey(strings.ToUpper(h)), "scheme.header_name")
	}
	for _, p := range forbiddenPrefixes {
		refuse(apiKey(p+"anything"), "scheme.header_name")
		refuse(apiKey(strings.ToUpper(p)+"Anything"), "scheme.header_name")
	}

	accept(basic("alice"), basic("alice"))
	accept(basic("Alice Smith@example.test"), basic("Alice Smith@example.test"))
	accept(basic(strings.Repeat("u", 255)), basic(strings.Repeat("u", 255)))
	accept(basic(strings.Repeat("é", 255)), basic(strings.Repeat("é", 255)))
	for _, u := range []string{"", "a:b", "a\nb", "a\x00", "a\x7f", "a\tb", strings.Repeat("u", 256)} {
		refuse(basic(u), "scheme.username")
	}

	// A member that does not belong to the scheme is refused, not ignored.
	refuse(connection.Scheme{Type: connection.SchemeBearer, Username: "alice"}, "scheme.username")
	refuse(connection.Scheme{Type: connection.SchemeBearer, HeaderName: "x-api-key"}, "scheme.header_name")
	refuse(connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key", Username: "alice"}, "scheme.username")
	refuse(connection.Scheme{Type: connection.SchemeBasic, Username: "alice", HeaderName: "x-api-key"}, "scheme.header_name")
}
