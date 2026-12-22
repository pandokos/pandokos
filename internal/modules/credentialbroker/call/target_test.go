package call

// The request target of a brokered call (sprint 15.2, section 5.3): T-1701 to T-1703. No I/O.

import (
	"errors"
	"net/url"
	"testing"
)

// T-1701: the literal prefix, the name, and the split of the rest and the query; a target that is not of this
// form is refused.
func TestTargetForm(t *testing.T) {
	long := "a" + repeated("b", 61) + "c" // 63 characters, the longest name
	for _, c := range []struct {
		raw, name, rest, query string
		hasQuery               bool
	}{
		{raw: "/-/connections/crm", name: "crm"},
		{raw: "/-/connections/crm/", name: "crm", rest: "/"},
		{raw: "/-/connections/c", name: "c"},
		{raw: "/-/connections/crm-2/a/b", name: "crm-2", rest: "/a/b"},
		{raw: "/-/connections/" + long + "/x", name: long, rest: "/x"},
		{raw: "/-/connections/crm?q=1", name: "crm", query: "q=1", hasQuery: true},
		{raw: "/-/connections/crm/a?q=1&q=2", name: "crm", rest: "/a", query: "q=1&q=2", hasQuery: true},
		{raw: "/-/connections/crm/a?", name: "crm", rest: "/a", hasQuery: true},
		{raw: "/-/connections/crm/a??x", name: "crm", rest: "/a", query: "?x", hasQuery: true},
		{raw: "/-/connections/crm/a?p=../%2e%2e&x=+", name: "crm", rest: "/a", query: "p=../%2e%2e&x=+", hasQuery: true},
	} {
		got, err := parseTarget(c.raw)
		if err != nil {
			t.Errorf("%q: %v", c.raw, err)
			continue
		}
		if want := (target{name: c.name, rest: c.rest, query: c.query, hasQuery: c.hasQuery}); got != want {
			t.Errorf("%q: %+v, want %+v", c.raw, got, want)
		}
	}

	for _, c := range []struct {
		raw  string
		want error // nil: any refusal (the handler never gets such a target, and answers 400 when it does)
	}{
		{"*", nil},
		{"", nil},
		{"http://gateway.example.test/-/connections/crm", nil},
		{"gateway.example.test:443", nil},
		{"/%2D/connections/crm", nil},
		{"/-%2Fconnections/crm", nil},
		{"/openai/v1/models", nil},
		{"/-/", errNotConnection},
		{"/-/connections", errNotConnection},
		{"/-/connectionsx/crm", errNotConnection},
		{"/-/other/crm", errNotConnection},
		{"/-/%63onnections/crm", errNotConnection},
		{"/-/connections/", errNoSuchName},
		{"/-/connections//x", errNoSuchName},
		{"/-/connections/CRM", errNoSuchName},
		{"/-/connections/crm_1", errNoSuchName},
		{"/-/connections/-crm", errNoSuchName},
		{"/-/connections/crm-", errNoSuchName},
		{"/-/connections/c%72m", errNoSuchName},
		{"/-/connections/%2e%2e/x", errNoSuchName},
		{"/-/connections/..", errNoSuchName},
		{"/-/connections/" + long + "d", errNoSuchName},
		{"/-/connections/crm;v=1/x", errNoSuchName},
	} {
		got, err := parseTarget(c.raw)
		switch {
		case err == nil:
			t.Errorf("%q: accepted as %+v", c.raw, got)
		case c.want != nil && !errors.Is(err, c.want):
			t.Errorf("%q: %v, want %v", c.raw, err, c.want)
		}
	}
}

func repeated(s string, n int) (out string) {
	for range n {
		out += s
	}
	return out
}

// refusedRests are rests that no reading of a path may let through.
var refusedRests = []string{
	// dot segments, in each spelling
	"/.", "/..", "/a/..", "/../a", "/a/./b", "/%2e", "/%2e%2e", "/%2E%2E", "/.%2E", "/%2e.", "/a/%2e%2e/b",
	"/%252e%252e", "/%25%32%65%25%32%65", "/%25252e%25252e", "/%2525252e%2525252e",
	"/..;x", "/.;x", "/%2e%2e;x", "/..%3Bx", "/a%2F..%2Fb", "/a%2f%2e%2e", "/..%2Fa", "/a%5C..", "/a%5c%2e%2e", "/..%5C",
	"/a%252F..%252Fb",
	// a decoded ? or # ends a piece, as ; does: a server that decodes before it splits the query would read a dot segment
	"/..%3F", "/..%23", "/%2e%2e%3Fx=1", "/a/..%23b", "/.%3f", "/..%253F", "/a%2F..%3F",
	// empty segments
	"//", "//a", "/a//b", "/a//",
	// bad escapes
	"/%", "/%2", "/%zz", "/a%g0", "/a%",
	// control bytes, encoded once and twice
	"/%00", "/a%0A", "/a%0d%0a", "/%1f", "/%7f", "/a%2F%00", "/%250a", "/%2500",
	// bytes outside the set
	"/a b", "/a\"b", "/a<b", "/a>b", "/a{b}", "/a|b", "/a^b", "/a`b", `/a\b`, `/..\a`, "/é", "/a\tb", "/a\x00b", "/a\x7fb", "/a#b",
}

// acceptedRests are rests that are kept byte for byte.
var acceptedRests = []string{
	"", "/", "/a", "/a/", "/a/b.c", "/group%2Fproject", "/items;v=2", "/items;v=2/x", "/a:b@c", "/!$&'()*+,;=:@[]-._~",
	"/..a", "/a..", "/...", "/.well-known/x", "/%20", "/a%20b", "/%E2%82%AC", "/x%3Fy", "/a%23", "/%2541", "/a%2E", "/%2e%2ex",
}

// T-1702: every refusal of section 5.3 point 3 in each spelling; the accepted forms are kept byte for byte.
func TestTargetPathSafety(t *testing.T) {
	for _, rest := range refusedRests {
		got, err := parseTarget("/-/connections/crm" + rest)
		if !errors.Is(err, errPath) {
			t.Errorf("%q: %+v %v, want the refusal of the path", rest, got, err)
		}
	}
	for _, rest := range acceptedRests {
		got, err := parseTarget("/-/connections/crm" + rest)
		if err != nil {
			t.Errorf("%q: %v", rest, err)
			continue
		}
		if got.rest != rest || got.hasQuery {
			t.Errorf("%q: kept %q (query %v)", rest, got.rest, got.hasQuery)
		}
	}
}

// T-1703: the outgoing URL has the scheme and the host of the base address, the escaped path is the base path
// followed by the rest, and the query is kept raw.
func TestTargetJoin(t *testing.T) {
	queries := []struct {
		query    string
		hasQuery bool
	}{
		{"", false}, {"", true}, {"a=1&a=2", true}, {"q=a+b&r=%2F%20&s", true}, {"?x", true},
	}
	for _, address := range []string{
		"https://api.example.test", "https://api.example.test/v1", "https://h.example.test:8443/a/b", "http://127.0.0.1:8080/base",
	} {
		base, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		was := *base
		for _, rest := range acceptedRests {
			for _, q := range queries {
				u, err := join(base, target{name: "crm", rest: rest, query: q.query, hasQuery: q.hasQuery})
				if err != nil {
					t.Fatalf("%s + %q: %v", address, rest, err)
				}
				want := base.EscapedPath() + rest
				if want == "" {
					want = "/"
				}
				if u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil || u.Fragment != "" || u.Opaque != "" {
					t.Errorf("%s + %q: %+v", address, rest, u)
				}
				if got := u.EscapedPath(); got != want {
					t.Errorf("%s + %q: the path is %q, want %q", address, rest, got, want)
				}
				wantURI := want
				if q.hasQuery {
					wantURI += "?" + q.query
				}
				if got := u.RequestURI(); got != wantURI {
					t.Errorf("%s + %q ?%q: the request target is %q, want %q", address, rest, q.query, got, wantURI)
				}
			}
		}
		if *base != was {
			t.Errorf("%s: the base address was changed to %v", address, base)
		}
	}

	// The request line is what was checked or nothing is sent: a rest that the URL would escape is an error.
	base, _ := url.Parse("https://api.example.test/v1")
	for _, rest := range []string{"/a b", "/é"} {
		if u, err := join(base, target{name: "crm", rest: rest}); err == nil {
			t.Errorf("%q: joined to %q", rest, u.EscapedPath())
		}
	}
}
