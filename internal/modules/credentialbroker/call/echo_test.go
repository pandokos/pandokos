package call

// What T-1707 and T-1708 do not reach: the secret recovered from what was injected, and echoes in other places.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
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

// A secret that an answer gives back percent-encoded, as a path or a query writes it and with either case of the
// hexadecimal digits, is an echo too.
func TestEchoEncoded(t *testing.T) {
	for _, v := range []string{value() + " a+b/c=d&e:f", "k +/"} { // the second is shorter than the substring rule
		password := v
		for _, c := range []struct {
			scheme connection.Scheme
			forms  []string
		}{
			{bearer, []string{password}},
			{basicAuth, []string{password, base64.StdEncoding.EncodeToString([]byte("józsef:" + password))}},
		} {
			injected := inject(http.Header{}, c.scheme, secret.New(password))
			h := http.Header{"X-Kept": {"a%20b"}}
			n := 0
			for _, form := range c.forms {
				for _, e := range []string{url.PathEscape(form), url.QueryEscape(form)} {
					if e == form {
						continue
					}
					for _, echo := range []string{e, lowerHex(e)} {
						if len(password) >= minEchoSubstring {
							echo = "https://api.example.test/cb?v=" + echo + "&x=1"
						}
						h["X-Echo-"+strconv.Itoa(n)] = []string{echo}
						n++
					}
				}
			}
			if got := filterResponse(h, password, injected); n == 0 || got != n || len(h) != 1 {
				t.Errorf("%s, %d bytes: %d of %d encoded echoes removed, %v left", c.scheme.Type, len(password), got, n, h)
			}
		}
	}
}

// An echo is found whichever bytes its writer escaped, and with whatever digits: encoders differ in both.
func TestEchoByAnyEncoder(t *testing.T) {
	const password = "tok/en +with$chars 55d0"
	every := ""
	for i := range len(password) {
		every += fmt.Sprintf("%%%02x", password[i])
	}
	for what, echo := range map[string]string{
		"only the space, as in an address": "tok/en%20+with$chars%2055d0",
		"all but the slash":                "tok/en%20%2Bwith%24chars%2055d0",
		"a form":                           "tok%2Fen+%2Bwith%24chars+55d0",
		"digits of either case":            "tok%2fen%20%2Bwith%24chars%2055d0",
		"a letter too":                     "%74ok%2Fen%20%2Bwith%24chars%2055d0",
		"every byte":                       every,
	} {
		h := http.Header{"X-Echo": {"clean", "https://api.example.test/cb?v=" + echo + "&x=100%"}, "X-Kept": {"100%", "a%2", "a%zz%20b"}}
		if got := filterResponse(h, password, "Bearer "+password); got != 1 || len(h) != 1 {
			t.Errorf("%s: %d removed, %v left", what, got, h)
		}
	}
	h := http.Header{"X-Tok%2fen%20%2bwith%24chars%2055d0": {"1"}}
	if got := filterResponse(h, password, "Bearer "+password); got != 1 {
		t.Errorf("a name: %v left", h)
	}
	// A short one is found as the whole value, escaped or not, and not inside another.
	for echo, removed := range map[string]int{"%6b9q": 1, "Bearer%20k9q": 1, "k9q": 1, "key=k9q": 0, "key%3Dk9q": 0} {
		if got := filterResponse(http.Header{"X-Echo": {echo}}, "k9q", "Bearer k9q"); got != removed {
			t.Errorf("%s: %d removed, want %d", echo, got, removed)
		}
	}
}

// lowerHex writes the hexadecimal digits of the escapes in lower case.
func lowerHex(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' {
			copy(b[i+1:i+3], strings.ToLower(s[i+1:i+3]))
		}
	}
	return string(b)
}

// A server of the CGI kind reads "_" as "-": a removed name is removed in that spelling too.
func TestRequestHeadersUnderscore(t *testing.T) {
	in := http.Header{}
	for _, name := range []string{"X_Api_Key", "x_api-key", "X_Forwarded_For", "Proxy_Authorization", "X_Pandokos_Request_Id",
		"X_Real_Ip", "Content_Length", "Transfer_Encoding", "X_Hop_One", "X-Hop_Two"} {
		in[name] = []string{"x"}
	}
	in["Connection"] = []string{"x-hop-one, X_Hop_Two"}
	in["X_Kept"] = []string{"1"}
	in["User-Agent"] = []string{"adapter/1.0"}
	s := value()
	got := sent(outgoing(in, keyHeader, secret.New(s)))
	want := http.Header{textproto.CanonicalMIMEHeaderKey("X_Kept"): {"1"}, "User-Agent": {"adapter/1.0"}, "X-Api-Key": {s}}
	if !equalHeaders(got, want) {
		t.Errorf("the outgoing header is\n%v\nwant\n%v", got, want)
	}
	// The connection's header spelled with "_" removes the caller's "-" spelling too.
	got = sent(outgoing(http.Header{"Api-Key": {"callers"}}, connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "api_key"}, secret.New(s)))
	if len(got) != 1 {
		t.Errorf("with the header api_key the outgoing header is %v", got)
	}
}
