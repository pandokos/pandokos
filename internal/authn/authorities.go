package authn

import (
	"crypto/x509"
	"errors"
	"fmt"
)

// AuthorityError is the refusal of a bundle of client certificate authorities: the rule that failed and, for a
// rule about one certificate, its position counted from 1 (0 for a rule about the bundle).
type AuthorityError struct {
	Index int
	Rule  string
}

func (e *AuthorityError) Error() string {
	return fmt.Sprintf("client certificate authorities: %s (certificate %d)", e.Rule, e.Index)
}

// ParseAuthorities parses a bundle of PEM certificates (sprint 8.4, section 5.3). Scaffolding.
func ParseAuthorities(bundle string) ([]*x509.Certificate, error) {
	_ = bundle
	return nil, errors.New("not implemented")
}

// CanonicalAuthorities writes the stored form of a bundle: each certificate re-encoded from its DER, in order.
// Scaffolding: it writes nothing yet.
func CanonicalAuthorities(certs []*x509.Certificate) string {
	_ = certs
	return ""
}
