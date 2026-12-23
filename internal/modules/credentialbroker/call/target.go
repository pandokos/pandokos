package call

// The request target of a brokered call (sprint 15.2, section 5.3). It is read raw, never decoded: what passes is
// kept byte for byte, and what could be read as leaving the base address is refused rather than repaired.

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// Prefix is the raw prefix of a brokered call on the data-plane listener.
const Prefix = "/-/connections/"

// target is a request target that passed the rules: the name of the connection, and the rest of the path and the
// query as the caller sent them.
type target struct {
	name, rest, query string
	hasQuery          bool
}

var (
	errNotConnection = errors.New("call: the path is not a connection")
	errNoSuchName    = errors.New("call: no connection can have this name")
	errPath          = errors.New("call: the path breaks a rule")
	errJoin          = errors.New("call: the outgoing path is not the base path followed by the rest")
)

// maxDecodings is how many times a segment is percent-decoded before a text that still changes is refused.
const maxDecodings = 3

// pathByte holds the bytes a path may have as they are: the path characters of RFC 3986, "/" and "%".
var pathByte = func() (set [256]bool) {
	for _, c := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~!$&'()*+,;=:@[]/%") {
		set[c] = true
	}
	return set
}()

// parseTarget reads the raw target of a request (r.RequestURI). errNotConnection: under "/-/" but not a
// connection; errNoSuchName: a name no connection can have; errPath: the rest breaks a rule, or the target is not
// one the broker serves at all.
func parseTarget(raw string) (target, error) {
	after, ok := strings.CutPrefix(raw, Prefix)
	if !ok {
		if strings.HasPrefix(raw, "/-/") {
			return target{}, errNotConnection
		}
		return target{}, errPath
	}
	path, query, hasQuery := strings.Cut(after, "?")
	name, rest := path, ""
	if i := strings.IndexByte(path, '/'); i >= 0 {
		name, rest = path[:i], path[i:]
	}
	if connection.CheckName(name) != nil {
		return target{}, errNoSuchName
	}
	// A space or a control byte would break the request line that is sent; no query has one on the wire.
	if !checkRest(rest) || strings.ContainsFunc(query, func(r rune) bool { return r <= 0x20 || r == 0x7f }) {
		return target{}, errPath
	}
	return target{name: name, rest: rest, query: query, hasQuery: hasQuery}, nil
}

// checkRest reports whether the rest of a path, empty or starting with "/", may be sent as it is.
func checkRest(rest string) bool {
	if rest == "" {
		return true
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !pathByte[c] {
			return false
		}
		if _, ok := escapeAt(rest, i); c == '%' && !ok {
			return false
		}
	}
	segments := strings.Split(rest[1:], "/")
	for i, s := range segments {
		if s == "" && i < len(segments)-1 || !checkSegment(s) {
			return false
		}
	}
	return true
}

// checkSegment reports whether no reading of a segment has a dot segment or a control byte: the text as it is and
// after each decoding, split at "/" and "\", each piece cut at its first ";", "?" or "#" (a server that decodes before
// it splits would read a parameter, a query or a fragment there).
func checkSegment(s string) bool {
	for range maxDecodings + 1 {
		for i := 0; i < len(s); i++ {
			if s[i] < 0x20 || s[i] == 0x7f {
				return false
			}
		}
		for piece := range strings.SplitSeq(strings.ReplaceAll(s, `\`, "/"), "/") {
			if i := strings.IndexAny(piece, ";?#"); i >= 0 {
				piece = piece[:i]
			}
			if piece == "." || piece == ".." {
				return false
			}
		}
		next := decode(s)
		if next == s {
			return true
		}
		s = next
	}
	return false
}

// escapeAt returns the byte of the %XX that starts at s[i], when a well formed one does.
func escapeAt(s string, i int) (byte, bool) {
	if i+2 >= len(s) || s[i] != '%' {
		return 0, false
	}
	v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
	return byte(v), err == nil
}

// decode decodes every well formed %XX once and leaves the rest as it is.
func decode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if v, ok := escapeAt(s, i); ok {
			b = append(b, v)
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return string(b)
}

// join returns the URL of the outgoing request, or an error when what it built is not base path + rest.
func join(base *url.URL, t target) (*url.URL, error) {
	prefix := base.EscapedPath()
	if strings.HasSuffix(prefix, "/") {
		return nil, errJoin // a base address has no trailing slash: with one, the rest would start a segment too late
	}
	raw := prefix + t.rest
	if raw == "" {
		raw = "/"
	}
	u := *base
	path, err := url.PathUnescape(raw)
	if err != nil {
		return nil, errJoin
	}
	u.Path, u.RawPath = path, raw
	u.RawQuery, u.ForceQuery = t.query, t.hasQuery && t.query == ""
	u.Fragment, u.RawFragment = "", ""
	if u.EscapedPath() != raw {
		return nil, errJoin
	}
	return &u, nil
}
