package call

// What T-1707 and T-1708 do not reach: the secret recovered from what was injected, and echoes in other places.

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// The handler gives the echo filter the secret without opening the credential again: it comes out of what was
// injected, for every scheme.
func TestSecretInInjected(t *testing.T) {
	for _, s := range []connection.Scheme{bearer, keyHeader, basicAuth} {
		for _, v := range []string{value(), "k9q", "Bearer " + value(), "pass:with:colons"} {
			if got := secretIn(s, inject(http.Header{}, s, secret.New(v))); got != v {
				t.Errorf("%s: recovered %d bytes, want the %d of the secret", s.Type, len(got), len(v))
			}
		}
	}
	h := http.Header{}
	for _, s := range []connection.Scheme{{}, {Type: "digest"}, {Type: connection.SchemeAPIKeyHeader}} {
		if got := inject(h, s, secret.New(value())); got != "" || len(h) != 0 {
			t.Errorf("%q: a scheme that cannot be presented wrote a header", s.Type)
		}
	}
}

// An echo in the name of a header, in any case, and a short secret behind its scheme word.
func TestEchoElsewhere(t *testing.T) {
	v := value()
	h := http.Header{}
	h.Set("X-Echo-"+v, "1")
	h.Set("X-Kept", "1")
	if n := filterResponse(h, v, "Bearer "+v); n != 1 || len(h) != 1 || h.Get("X-Kept") != "1" {
		t.Errorf("an echo in a name: %d removed, %d left", n, len(h))
	}
	h = http.Header{"X-Echo": {"Bearer k9q"}, "X-Empty": {""}}
	if n := filterResponse(h, "k9q", "Bearer k9q"); n != 1 || h.Get("X-Echo") != "" || len(h) != 1 {
		t.Errorf("a short secret behind its scheme: %d removed, %v", n, h)
	}
	h = http.Header{"X-Empty": {""}}
	if n := filterResponse(h, "", ""); n != 0 || len(h) != 1 {
		t.Errorf("no credential: %d removed", n)
	}
}

// A query that would break the request line is refused: HTTP/2 can carry what HTTP/1.1 cannot.
func TestTargetQueryBytes(t *testing.T) {
	for _, q := range []string{"a b", "a\r\nX: y", "a\x00", "a\x7f", "a\tb"} {
		if _, err := parseTarget("/-/connections/crm/x?" + q); !errors.Is(err, errPath) {
			t.Errorf("%q: %v", q, err)
		}
	}
	base, _ := url.Parse("https://api.example.test/v1/")
	if _, err := join(base, target{name: "crm", rest: "/a"}); err == nil {
		t.Error("a base path with a trailing slash was joined")
	}
}
