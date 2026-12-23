package call

// The fuzz target of the request target (sprint 15.2, T-1704).

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// decodeOnce decodes every %XX that is well formed and leaves the rest as it is, as a lenient server would.
func decodeOnce(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// hasDotSegment reports whether a path has a dot segment, with / and \ as separators and a parameter after ;, a query
// after ? or a fragment after #.
func hasDotSegment(p string) bool {
	for _, piece := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if i := strings.IndexAny(piece, ";?#"); i >= 0 {
			piece = piece[:i]
		}
		if piece == "." || piece == ".." {
			return true
		}
	}
	return false
}

// T-1704: for an accepted target the outgoing path starts with the base path, has no dot segment after it under one,
// two and three decodings, and the host is the base's.
func FuzzTarget(f *testing.F) {
	if _, err := parseTarget("/-/connections/crm/a"); err != nil {
		f.Fatalf("a plain target is refused: %v", err)
	}
	for _, rest := range acceptedRests {
		f.Add("/-/connections/crm" + rest)
	}
	for _, rest := range refusedRests {
		f.Add("/-/connections/crm" + rest)
	}
	f.Add("/-/connections/crm/a?b=%2e%2e/..")
	base, err := url.Parse("https://api.example.test/v1/base")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		tg, err := parseTarget(raw)
		if err != nil {
			return
		}
		u, err := join(base, tg)
		if err != nil {
			t.Fatalf("%q: accepted and not joined: %v", raw, err)
		}
		if u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil {
			t.Fatalf("%q: the outgoing address is %s://%s", raw, u.Scheme, u.Host)
		}
		path := u.EscapedPath()
		rest, ok := strings.CutPrefix(path, "/v1/base")
		if !ok || rest != "" && rest[0] != '/' {
			t.Fatalf("%q: the outgoing path %q leaves the base path", raw, path)
		}
		for i := range 3 {
			rest = decodeOnce(rest)
			if hasDotSegment(rest) {
				t.Fatalf("%q: a dot segment after %d decodings: %q", raw, i+1, rest)
			}
		}
	})
}
