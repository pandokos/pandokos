// Package connection holds the rules of a connection of the credential broker (ADR 0098): names, the base
// address, the presentation schemes, the private mark and the status. No database.
package connection

import (
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Error is a rule that a member of a connection breaks; Field is the name of the member in the API.
type Error struct{ Field, Message string }

// Error returns the field and the message.
func (e *Error) Error() string { return e.Field + ": " + e.Message }

// SchemeType is how a credential is presented to the external API.
type SchemeType string

// The presentation schemes.
const (
	SchemeAPIKeyHeader SchemeType = "api_key_header" //nolint:gosec // the name of a scheme, not a credential
	SchemeBearer       SchemeType = "bearer"
	SchemeBasic        SchemeType = "basic"
)

// The scheme types whose credential expires and is renewed (OAuth 2.0).
const (
	TypeOAuth2ClientCredentials = "oauth2_client_credentials" //nolint:gosec // the name of a scheme, not a credential
	TypeOAuth2AuthorizationCode = "oauth2_authorization_code" //nolint:gosec // the name of a scheme, not a credential
)

// Types are the scheme types, in the order of the API document.
var Types = []string{string(SchemeAPIKeyHeader), string(SchemeBearer), string(SchemeBasic)}

// RefusedParams are the names that authorization_params never takes, in lower case.
var RefusedParams []string

// Scheme is a presentation scheme with its members.
type Scheme struct {
	Type       SchemeType
	HeaderName string
	Username   string

	TokenURL, AuthorizationURL, ClientID, ClientAuth string
	Scopes                                           []string
	AuthorizationParams                              map[string]string
}

var errNotImplemented = errors.New("not implemented")

// OAuth reports whether the credential of the scheme is obtained and renewed by the broker.
func (s Scheme) OAuth() bool { return false }

// Equal reports whether two schemes say the same.
func (s Scheme) Equal(o Scheme) bool {
	return s.Type == o.Type && s.HeaderName == o.HeaderName && s.Username == o.Username
}

// CanonicalEndpointURL returns the canonical form of a token or authorization address.
func CanonicalEndpointURL(string, bool) (string, error) { return "", errNotImplemented }

// CheckScopes checks the scopes of a connection.
func CheckScopes([]string) error { return errNotImplemented }

// CheckAuthorizationParams checks the extra parameters of an authorization address.
func CheckAuthorizationParams(map[string]string) error { return errNotImplemented }

// CheckToken checks a token that a provider returned.
func CheckToken([]byte) error { return errNotImplemented }

// Discard says what a change of a connection discards.
type Discard struct{ Credential, Grant bool }

// DiscardOf compares the settings of a connection before and after a change.
func DiscardOf(string, bool, Scheme, string, bool, Scheme) Discard { return Discard{} }

// Grant is what the administration reads of what the broker obtained for a connection.
type Grant struct {
	Present, HasRefresh, HasAccess                             bool
	AccessExpiresAt, ConsentedAt, RenewedAt, FailedAt, RetryAt *time.Time
	Failure, Scope                                             string
}

// StatusOf is what a consumer reads to know whether a connection is usable.
func StatusOf(bool, bool, string, Grant, time.Time) string { return "" }

// Limits of the members of a connection.
const (
	maxDescription = 500
	maxBaseURL     = 2048
	maxUsername    = 255
	maxSecretBytes = 8192
)

var (
	reName       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	reHeaderName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
	reHost       = regexp.MustCompile(`^[a-z0-9._-]+$`)
	reNumber     = regexp.MustCompile(`^([0-9]+|0x.*)$`)
	reSegment    = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
)

// The header names that a header scheme never takes: those that frame the request, belong to the connection or to
// the proxies on the way, or carry cookies.
var (
	forbiddenHeaders = []string{"host", "content-length", "content-type", "content-encoding", "transfer-encoding", "connection", "keep-alive", "te",
		"trailer", "upgrade", "expect", "cookie", "set-cookie", "forwarded", "via"}
	forbiddenHeaderPrefixes = []string{"proxy-", "sec-", "x-forwarded-", "x-pandokos-"}
)

func invalid(field, message string) error { return &Error{Field: field, Message: message} }

// CheckName checks the name of a connection.
func CheckName(name string) error {
	if !reName.MatchString(name) {
		return invalid("name", "must be 1 to 63 lower-case letters, digits and hyphens, with no hyphen at either end")
	}
	return nil
}

// CheckDescription checks the description of a connection.
func CheckDescription(d string) error {
	if utf8.RuneCountInString(d) > maxDescription || strings.ContainsRune(d, 0) {
		return invalid("description", "must have at most 500 characters and no NUL character")
	}
	return nil
}

// CanonicalBaseURL returns the canonical form of a base address, https://host[:port][/path]: scheme and host in
// lower case and no trailing slash. http is accepted only when the connection is private. No name is resolved, and
// no error quotes the address.
func CanonicalBaseURL(raw string, private bool) (string, error) {
	const field = "base_url"
	if len(raw) > maxBaseURL {
		return "", invalid(field, "must have at most 2048 characters")
	}
	// Printable ASCII, without what starts a query or a fragment, an encoded byte or another spelling of a slash.
	if strings.ContainsFunc(raw, func(r rune) bool { return r < 0x21 || r > 0x7e || strings.ContainsRune(`?#%\`, r) }) {
		return "", invalid(field, "must be printable ASCII without a query, a fragment, a space, a backslash or percent-encoding")
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	scheme = strings.ToLower(scheme)
	if !ok || (scheme != "https" && scheme != "http") {
		return "", invalid(field, "must be an https URL (http only for a private connection)")
	}
	if scheme == "http" && !private {
		return "", invalid(field, "must use https (http only for a private connection)")
	}
	authority, path, slash := strings.Cut(rest, "/")
	authority = strings.ToLower(authority)
	if !validAuthority(authority) {
		return "", invalid(field, "must name a host, with an optional port and no user information")
	}
	out := scheme + "://" + authority
	if slash {
		path = strings.TrimSuffix(path, "/")
		if path == "" {
			return out, nil
		}
		for segment := range strings.SplitSeq(path, "/") {
			if segment == "." || segment == ".." || !reSegment.MatchString(segment) {
				return "", invalid(field, "the path may hold only letters, digits and . _ ~ - in its segments, none of them empty, . or ..")
			}
		}
		out += "/" + path
	}
	return out, nil
}

// validAuthority reports whether a is a host name, an IPv4 address or an IPv6 address in brackets, with an
// optional port.
func validAuthority(a string) bool {
	if inner, after, bracketed := strings.Cut(a, "]"); bracketed {
		literal, ok := strings.CutPrefix(inner, "[")
		addr, err := netip.ParseAddr(literal)
		if !ok || err != nil || !addr.Is6() {
			return false
		}
		port, withPort := strings.CutPrefix(after, ":")
		return after == "" || withPort && validPort(port)
	}
	host, port, withPort := strings.Cut(a, ":")
	return validHost(host) && (!withPort || validPort(port))
}

// validHost reports whether host is an IPv4 address or a name of labels, none empty or with a hyphen at either end.
// A name whose last label is a number is refused: resolvers read such spellings (127.1, 0x7f000001, 010.0.0.1) as
// addresses, which the rules of the private mark would not see.
func validHost(host string) bool {
	if !reHost.MatchString(host) {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if l == "" || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return false
		}
	}
	return !reNumber.MatchString(labels[len(labels)-1])
}

func validPort(p string) bool {
	n, err := strconv.ParseUint(p, 10, 16)
	return err == nil && n > 0 && p[0] != '0'
}

// CheckAddress applies the rules of the private mark to a canonical base address, when its host is an address
// literal: a forbidden address is never accepted, a private one needs the mark, and a private connection reaches
// only the networks that the operator listed, none by default. A host name is accepted: the address that is
// dialled is checked by the caller of the external API.
func CheckAddress(canonical string, private bool, nets []netip.Prefix) error {
	_, rest, _ := strings.Cut(canonical, "://")
	host, _, _ := strings.Cut(rest, "/")
	if inner, _, bracketed := strings.Cut(host, "]"); bracketed {
		host = strings.TrimPrefix(inner, "[")
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	addr, err := netip.ParseAddr(host)
	literal := err == nil
	if literal {
		switch class := egress.Classify(addr); {
		case class == egress.AddrForbidden:
			return invalid("base_url", "names an address that no connection may reach")
		case class == egress.AddrPrivate && !private:
			return invalid("private", "must be true for a private address")
		}
	}
	if !private {
		return nil
	}
	if len(nets) == 0 {
		return invalid("private", "private connections are not enabled in this installation")
	}
	if literal && !slices.ContainsFunc(nets, func(p netip.Prefix) bool { return p.Contains(addr.Unmap()) }) {
		return invalid("base_url", "names an address outside the private networks of this installation")
	}
	return nil
}

// Canonical returns the scheme with its header name in lower case, or the rule it breaks. A member that does not
// belong to the scheme is refused.
func (s Scheme) Canonical(_ bool) (Scheme, error) {
	switch s.Type {
	case SchemeAPIKeyHeader, SchemeBearer, SchemeBasic:
	default:
		return s, invalid("scheme.type", "must be api_key_header, bearer or basic")
	}
	if s.HeaderName != "" && s.Type != SchemeAPIKeyHeader {
		return s, invalid("scheme.header_name", "belongs to the scheme api_key_header only")
	}
	if s.Username != "" && s.Type != SchemeBasic {
		return s, invalid("scheme.username", "belongs to the scheme basic only")
	}
	switch s.Type {
	case SchemeAPIKeyHeader:
		if !reHeaderName.MatchString(s.HeaderName) {
			return s, invalid("scheme.header_name", "must be 1 to 64 letters, digits and hyphens, not starting with a hyphen")
		}
		name := strings.ToLower(s.HeaderName)
		if slices.Contains(forbiddenHeaders, name) || slices.ContainsFunc(forbiddenHeaderPrefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			return s, invalid("scheme.header_name", "names a header that cannot carry a credential")
		}
		s.HeaderName = name
	case SchemeBasic:
		if n := utf8.RuneCountInString(s.Username); n < 1 || n > maxUsername || !utf8.ValidString(s.Username) ||
			strings.ContainsFunc(s.Username, func(r rune) bool { return r == ':' || unicode.IsControl(r) }) {
			return s, invalid("scheme.username", "must be 1 to 255 characters without a colon or a control character")
		}
	}
	return s, nil
}

// CheckSecret checks the secret for the scheme. It is the one function of the module that reads the value of a
// secret, and no error it returns holds any of it.
func (s Scheme) CheckSecret(v secret.Secret) error {
	const field = "secret"
	value := v.Reveal()
	if len(value) < 1 || len(value) > maxSecretBytes {
		return invalid(field, "must have 1 to 8192 bytes")
	}
	switch s.Type {
	case SchemeAPIKeyHeader, SchemeBearer:
		// The value goes in a header as it is: nothing in it can end the line.
		if strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 || r > 0x7e }) ||
			strings.HasPrefix(value, " ") || strings.HasSuffix(value, " ") {
			return invalid(field, "must be printable ASCII with no space at either end")
		}
	case SchemeBasic:
		if !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
			return invalid(field, "must be UTF-8 without control characters")
		}
	default:
		return invalid("scheme.type", "must be api_key_header, bearer or basic")
	}
	return nil
}

// Status is what a consumer reads to know whether a connection is usable.
func Status(enabled, hasCredential bool) string {
	switch {
	case !enabled:
		return "disabled"
	case !hasCredential:
		return "no_credential"
	}
	return "ready"
}
