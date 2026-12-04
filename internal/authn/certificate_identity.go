package authn

import (
	"crypto/x509"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The forms an identity must have to be mappable. They are the check constraints of migration 0019: a URI
// identity matches certificate_scope_pattern_format for kind 'uri', a DNS identity the same constraint for
// kind 'dns' (without the optional leading dot of a suffix pattern), and both certificate_mapping_identity_
// format. FuzzCertificateIdentity (T-1317) compares CertificateIdentity with the same expressions; if a
// constraint changes, change them here and there in the same commit.
var (
	identityChars   = regexp.MustCompile(`^[^[:space:][:cntrl:]]+$`)
	identityURIForm = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[a-z0-9]([a-z0-9.-]{0,253}[a-z0-9])?(/[^?#]*)?$`)
	identityDNSForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
)

const (
	maxIdentityBytes    = 2048 // certificate_mapping_identity_format
	maxDNSIdentityBytes = 254  // certificate_scope_pattern_format, kind 'dns'
)

// CertificateIdentity returns the identity of a client certificate and its kind ("uri" or "dns") by the rule
// of sprint 8.3, section 5.10: the single URI name, else the single DNS name; never the common name and never
// a fingerprint, so that an identity survives the renewal of the certificate. A refusal is a *Failure whose
// reason is ReasonAmbiguousIdentity, ReasonIdentityNotAcceptable or ReasonNoIdentity; it carries nothing of
// the certificate, and kind and identity are empty.
func CertificateIdentity(leaf *x509.Certificate) (kind, identity string, err error) {
	switch {
	case leaf == nil:
		return "", "", &Failure{Reason: ReasonNoIdentity}
	case len(leaf.URIs) > 1:
		return "", "", &Failure{Reason: ReasonAmbiguousIdentity}
	case len(leaf.URIs) == 1:
		id, ok := uriIdentity(leaf.URIs[0])
		if !ok {
			return "", "", &Failure{Reason: ReasonIdentityNotAcceptable}
		}
		return "uri", id, nil
	case len(leaf.DNSNames) > 1:
		return "", "", &Failure{Reason: ReasonAmbiguousIdentity}
	case len(leaf.DNSNames) == 1:
		id, ok := dnsIdentity(leaf.DNSNames[0])
		if !ok {
			return "", "", &Failure{Reason: ReasonIdentityNotAcceptable}
		}
		return "dns", id, nil
	}
	return "", "", &Failure{Reason: ReasonNoIdentity}
}

// uriIdentity normalises a URI name: scheme and host in lower case, the path as it is. User information, a
// port, a query, a fragment, an opaque form, an identity longer than 2048 bytes or one the table would not
// hold are not acceptable.
func uriIdentity(u *url.URL) (string, bool) {
	if u == nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		u.Host == "" || u.Port() != "" || strings.Contains(u.Host, ":") {
		return "", false
	}
	id := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + u.EscapedPath()
	if len(id) > maxIdentityBytes || !utf8.ValidString(id) || !identityChars.MatchString(id) || !identityURIForm.MatchString(id) {
		return "", false
	}
	return id, true
}

// dnsIdentity normalises a DNS name: lower case, without a trailing dot; a wildcard is not acceptable.
func dnsIdentity(name string) (string, bool) {
	id := strings.ToLower(strings.TrimSuffix(name, "."))
	if strings.Contains(id, "*") || len(id) > maxDNSIdentityBytes || !utf8.ValidString(id) ||
		!identityChars.MatchString(id) || !identityDNSForm.MatchString(id) {
		return "", false
	}
	return id, true
}
