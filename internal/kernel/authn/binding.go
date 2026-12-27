package authn

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// maxPresentedIntermediates is the most intermediate certificates of a connection that a chain may use.
const maxPresentedIntermediates = 8

// confirmation reads the cnf claim of a verified payload (sprint 8.4, section 5.5). A token without cnf, or whose
// cnf has no x5t#S256, is not bound by a certificate (ok, not bound); a well-formed x5t#S256 binds the token to
// that thumbprint; anything else that looks like a confirmation and is not one is not ok: a bound-looking token
// never degrades to an unbound one. Other members of cnf are ignored.
func confirmation(claims map[string]json.RawMessage) (thumbprint [32]byte, bound, ok bool) {
	raw, present := claims["cnf"]
	if !present {
		return thumbprint, false, true
	}
	cnf, err := decodeObject(raw)
	if err != nil {
		return [32]byte{}, false, false
	}
	member, present := cnf["x5t#S256"]
	if !present {
		return thumbprint, false, true
	}
	s, isString := asString(member)
	if !isString || len(s) != base64.RawURLEncoding.EncodedLen(len(thumbprint)) {
		return [32]byte{}, false, false
	}
	sum, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || len(sum) != len(thumbprint) {
		return [32]byte{}, false, false
	}
	copy(thumbprint[:], sum)
	return thumbprint, true, true
}

// verifyClientCertificate reports whether leaf chains to one of roots at now, for client authentication.
// roots is the pool of one registration and is never nil: the caller refuses an empty bundle first, because a
// nil Roots would make crypto/x509 use the system's trust store. presented are the intermediate certificates of
// the connection, at most eight. The error of crypto/x509 quotes names and times of the certificate and is never
// logged: the caller maps any error to one reason.
func verifyClientCertificate(leaf *x509.Certificate, presented []*x509.Certificate, roots *x509.CertPool, now time.Time) error {
	if leaf == nil || roots == nil {
		return errors.New("no certificate or no authority")
	}
	if len(presented) > maxPresentedIntermediates {
		return errors.New("too many intermediate certificates")
	}
	inter := x509.NewCertPool()
	for _, c := range presented {
		if c == nil {
			return errors.New("an empty certificate")
		}
		inter.AddCert(c)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	return err
}

// binding is step 15 of the token path (section 5.5): the outcome of the confirmation claim against the
// certificate of the connection, last, so that every refusal names the tenant, the registration and the subject.
// It reports whether the token was bound and proven. peer is unverified and is never kept or described.
func (a *Authenticator) binding(r registration, v verified, peer []*x509.Certificate, tid tenant.ID) (bool, error) {
	fail := func(reason string) error {
		return &Failure{Reason: reason, IssuerID: r.ID, IssuerScope: r.Scope, OrganizationID: r.OrganizationID, TenantID: tid, Subject: v.Subject}
	}
	if !v.Bound {
		if r.RequireBinding {
			return false, fail(ReasonCertificateBindingRequired)
		}
		return false, nil
	}
	if len(peer) == 0 || peer[0] == nil {
		return false, fail(ReasonCertificateMissing)
	}
	leaf := peer[0]
	sum := sha256.Sum256(leaf.Raw)
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(v.Thumbprint)) != 1 {
		return false, fail(ReasonCertificateMismatch)
	}
	now := a.now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return false, fail(ReasonCertificateExpired)
	}
	// A registration without an authority trusts nothing; it never reaches the verification, whose nil roots
	// would stand for the system's trust store.
	if r.authorities == nil || verifyClientCertificate(leaf, peer[1:], r.authorities, now) != nil {
		return false, fail(ReasonCertificateUntrusted)
	}
	return true, nil
}
