package authn

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/internal/certbundle"
)

// The rules of a bundle of client certificate authorities (sprint 8.4, section 5.3), by the words the
// administration API maps to its messages.
const (
	RuleShape     = certbundle.RuleShape
	RuleCount     = certbundle.RuleCount
	RuleParse     = "parse"
	RuleAuthority = "authority"
	RuleKey       = "key"
	RuleExpired   = "expired"
	RuleDuplicate = "duplicate"
)

// AuthorityError is the refusal of a bundle of client certificate authorities: the rule that failed and, for a
// rule about one certificate, its position counted from 1 (0 for a rule about the bundle). It never holds a
// value of the bundle.
type AuthorityError struct {
	Index int
	Rule  string
}

func (e *AuthorityError) Error() string {
	return fmt.Sprintf("client certificate authorities: %s (certificate %d)", e.Rule, e.Index)
}

// ParseAuthorities parses a bundle of PEM certificates and applies the rules of section 5.3, expiry judged at
// the present time. It is the one parser: the administration API validates with it.
func ParseAuthorities(bundle string) ([]*x509.Certificate, error) {
	return ParseAuthoritiesAt(bundle, time.Now())
}

// ParseAuthoritiesAt is ParseAuthorities with the time the expiry is judged at.
func ParseAuthoritiesAt(bundle string, now time.Time) ([]*x509.Certificate, error) {
	return parseAuthorities(bundle, &now)
}

// LoadAuthorities is the reading of a stored bundle, by the administration API to describe it and by the gateway
// to build a pool: the rules without the expiry, which the chain verification judges on every request.
func LoadAuthorities(bundle string) ([]*x509.Certificate, error) {
	return parseAuthorities(bundle, nil)
}

func parseAuthorities(bundle string, now *time.Time) ([]*x509.Certificate, error) {
	ders, rule := certbundle.Split(bundle)
	if rule != "" {
		return nil, &AuthorityError{Rule: rule}
	}
	certs := make([]*x509.Certificate, 0, len(ders))
	for i, der := range ders {
		n := i + 1
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, &AuthorityError{Index: n, Rule: RuleParse}
		}
		if !c.BasicConstraintsValid || !c.IsCA || (c.KeyUsage != 0 && c.KeyUsage&x509.KeyUsageCertSign == 0) {
			return nil, &AuthorityError{Index: n, Rule: RuleAuthority}
		}
		if !acceptedKey(c.PublicKey) {
			return nil, &AuthorityError{Index: n, Rule: RuleKey}
		}
		if now != nil && !now.Before(c.NotAfter) {
			return nil, &AuthorityError{Index: n, Rule: RuleExpired}
		}
		for _, prev := range certs {
			if bytes.Equal(prev.Raw, c.Raw) {
				return nil, &AuthorityError{Index: n, Rule: RuleDuplicate}
			}
		}
		certs = append(certs, c)
	}
	return certs, nil
}

func acceptedKey(k any) bool {
	switch k := k.(type) {
	case *rsa.PublicKey:
		return k.N.BitLen() >= 2048
	case *ecdsa.PublicKey:
		return k.Curve == elliptic.P256() || k.Curve == elliptic.P384() || k.Curve == elliptic.P521()
	case ed25519.PublicKey:
		return true
	}
	return false
}

// CanonicalAuthorities writes the stored form of a bundle: each certificate re-encoded from its DER, in order.
func CanonicalAuthorities(certs []*x509.Certificate) string {
	ders := make([][]byte, len(certs))
	for i, c := range certs {
		ders[i] = c.Raw
	}
	return certbundle.Canonical(ders)
}
