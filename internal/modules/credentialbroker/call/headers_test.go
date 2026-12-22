package call

// The two lists of headers, the injection and the echo (sprint 15.2, section 5.4): T-1705 to T-1708. No I/O.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// value is a value made at run time, long enough for the echo rule.
func value() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "v-" + hex.EncodeToString(b)
}

var (
	bearer    = connection.Scheme{Type: connection.SchemeBearer}
	keyHeader = connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key"}
	basicAuth = connection.Scheme{Type: connection.SchemeBasic, Username: "józsef"}
)

// sent is a header of the outgoing request as it goes on the wire: an entry with no value or an empty User-Agent
// sends nothing.
func sent(h http.Header) http.Header {
	out := http.Header{}
	for k, v := range h {
		if len(v) == 0 || k == "User-Agent" && len(v) == 1 && v[0] == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func equalHeaders(a, b http.Header) bool { return maps.EqualFunc(a, b, slices.Equal[[]string]) }

// T-1705: every name and prefix of the list is removed, in any case, with the headers that Connection names;
// everything else passes with its values and order; nothing is added and no User-Agent is invented.
func TestRequestHeaders(t *testing.T) {
	removed := []string{
		"Authorization", "Cookie", "Proxy-Authorization", "Proxy-Connection", "Proxy-Anything",
		"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Expect",
		"Forwarded", "Via", "X-Real-Ip", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Anything",
		"X-Pandokos-Request-Id", "X-Pandokos-Error", "Traceparent", "Tracestate", "Baggage", "Host", "Content-Length",
	}
	passed := http.Header{
		"Accept": {"application/json", "text/xml"}, "Accept-Encoding": {"gzip, br"}, "Content-Type": {"application/json"},
		"If-Match": {`"abc"`}, "If-None-Match": {`W/"1"`}, "X-Request-Id": {"caller-1"}, "X-Api-Version": {"2024-01-01"},
		"X-Forward": {"not of the list"}, "Proxy": {"not of the prefix"}, "Idempotency-Key": {"k-1"}, "Repeated": {"b", "a", "b"},
		"User-Agent": {"adapter/1.0"}, "Api-Token": {"an ordinary header"},
	}
	in := passed.Clone()
	for _, name := range removed {
		in[name] = []string{"x"}
	}
	// A name that is not in canonical form is the same name.
	in["x-forwarded-server"], in["cOOkie"], in["PROXY-authorization"] = []string{"x"}, []string{"x"}, []string{"x"}
	// What Connection names is hop by hop, in any case and in any of its values.
	in["Connection"] = []string{"close, x-hop-one", "X-Hop-Two"}
	in["X-Hop-One"], in["X-Hop-Two"] = []string{"1"}, []string{"2"}

	s := value()
	was := in.Clone()
	got := sent(outgoing(in, bearer, secret.New(s)))
	want := passed.Clone()
	want["Authorization"] = []string{"Bearer " + s}
	if !equalHeaders(got, want) {
		t.Errorf("the outgoing header is\n%v\nwant\n%v", got, want)
	}
	if !equalHeaders(in, was) {
		t.Error("the header of the caller was changed")
	}

	empty := sent(outgoing(http.Header{}, bearer, secret.New(s)))
	if !equalHeaders(empty, http.Header{"Authorization": {"Bearer " + s}}) {
		t.Errorf("from an empty header: %v", empty)
	}
}

// T-1706: each scheme injects exactly one value, and the caller's header of the same name is gone.
func TestInjection(t *testing.T) {
	password, s := "pàss word-"+value(), value()
	for _, c := range []struct {
		name, header, want, secret string
		scheme                     connection.Scheme
	}{
		{"api_key_header", "X-Api-Key", s, s, keyHeader},
		{"api_key_header named authorization", "Authorization", "Token " + s, "Token " + s, connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "authorization"}},
		{"bearer", "Authorization", "Bearer " + s, s, bearer},
		{"basic", "Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte("józsef:"+password)), password, basicAuth},
	} {
		in := http.Header{}
		in["Authorization"] = []string{"Bearer callers"}
		in["X-Api-Key"] = []string{"callers", "callers-too"}
		got := sent(outgoing(in, c.scheme, secret.New(c.secret)))
		if v := got[c.header]; !slices.Equal(v, []string{c.want}) {
			t.Errorf("%s: %s is %q, want one value, the connection's", c.name, c.header, v)
		}
		for name, values := range got {
			for _, v := range values {
				if strings.Contains(v, "callers") && (name == "Authorization" || name == c.header) {
					t.Errorf("%s: the caller's %s reaches the API", c.name, name)
				}
			}
		}
		h := http.Header{c.header: {"callers"}}
		if injected := inject(h, c.scheme, secret.New(c.secret)); injected == "" || !strings.Contains(h.Get(c.header), injected) {
			t.Errorf("%s: inject returns %q, not what it wrote", c.name, injected)
		}
		if v := h[c.header]; !slices.Equal(v, []string{c.want}) {
			t.Errorf("%s: inject leaves %s as %q", c.name, c.header, v)
		}
	}
}

// T-1707 (the lists; the trailers and the request ID are in pipe_test.go): the headers of the list and the ones
// Connection names are removed; everything else is returned unchanged.
func TestResponseHeaders(t *testing.T) {
	passed := http.Header{
		"Content-Type": {"application/json"}, "Content-Length": {"2"}, "Content-Encoding": {"gzip"}, "Etag": {`"v1"`},
		"Retry-After": {"30"}, "Location": {"https://elsewhere.example.test/a?b=1"}, "Link": {`<a>; rel="next"`, `<b>; rel="last"`},
		"Www-Authenticate": {`Bearer realm="api"`}, "X-Request-Id": {"upstream-1"}, "X-Ratelimit-Remaining": {"3"},
		"Cache-Control": {"max-age=60"}, "Vary": {"Accept", "Origin"}, "Date": {"Tue, 22 Dec 2026 10:00:00 GMT"},
	}
	h := passed.Clone()
	for _, name := range []string{
		"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Proxy-Authenticate", "Proxy-Anything",
		"Set-Cookie", "Set-Cookie2", "Authentication-Info", "Alt-Svc", "X-Pandokos-Error", "X-Pandokos-Request-Id", "X-Pandokos-Anything",
	} {
		h[name] = []string{"x"}
	}
	h["Connection"] = []string{"X-Hop"}
	h["X-Hop"] = []string{"x"}
	if n := filterResponse(h, value(), "Bearer "+value()); n != 0 {
		t.Errorf("%d echoes counted where there is none", n)
	}
	if !equalHeaders(h, passed) {
		t.Errorf("the returned header is\n%v\nwant\n%v", h, passed)
	}
}

// T-1708: a header that holds the secret or what was injected is removed and counted; a short secret removes only a
// header equal to it; other headers stay.
func TestEcho(t *testing.T) {
	password := "p-" + value()
	s := value()
	for _, c := range []struct {
		name, secret string
		scheme       connection.Scheme
		// presented is what the API received.
		presented []string
	}{
		{"api_key_header", s, keyHeader, []string{s}},
		{"bearer", s, bearer, []string{s, "Bearer " + s}},
		{"basic", password, basicAuth, []string{password,
			base64.StdEncoding.EncodeToString([]byte("józsef:" + password)),
			"Basic " + base64.StdEncoding.EncodeToString([]byte("józsef:"+password))}},
	} {
		injected := inject(http.Header{}, c.scheme, secret.New(c.secret))
		for _, echo := range c.presented {
			h := http.Header{
				"X-Echo":    {"before " + echo + " after"},
				"X-Second":  {"clean", echo},
				"Location":  {"https://api.example.test/cb?v=" + echo},
				"X-Kept":    {"clean", "also clean"},
				"X-Partial": {echo[:len(echo)-1]},
			}
			if strings.Contains(echo[:len(echo)-1], c.secret) {
				delete(h, "X-Partial")
			}
			kept := h.Clone()
			delete(kept, "X-Echo")
			delete(kept, "X-Second")
			delete(kept, "Location")
			if n := filterResponse(h, c.secret, injected); n != 3 {
				t.Errorf("%s: %d echoes, want 3", c.name, n)
			}
			if !equalHeaders(h, kept) {
				t.Errorf("%s: the headers left are %v, want %v", c.name, slices.Sorted(maps.Keys(h)), slices.Sorted(maps.Keys(kept)))
			}
		}
	}

	// A secret shorter than 8 bytes: a header equal to it is removed, a header that holds it is not.
	const short = "k9q"
	h := http.Header{"X-Equal": {short}, "X-Holds": {"ab-" + short + "-cd"}, "X-Other": {"k9"}}
	if n := filterResponse(h, short, inject(http.Header{}, keyHeader, secret.New(short))); n != 1 {
		t.Errorf("a short secret: %d echoes, want 1", n)
	}
	if !equalHeaders(h, http.Header{"X-Holds": {"ab-" + short + "-cd"}, "X-Other": {"k9"}}) {
		t.Errorf("a short secret leaves %v", h)
	}
}
