package authn

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"time"
)

// confirmation reads the cnf claim of a verified payload (sprint 8.4, section 5.5). Scaffolding: it reports
// every token as not bound until the binding is implemented.
//
//nolint:unused // scaffolding of sprint 8.4: used by the token validation (part C)
func confirmation(claims map[string]json.RawMessage) (thumbprint [32]byte, bound, ok bool) {
	_ = claims
	return thumbprint, false, true
}

// verifyClientCertificate reports whether leaf chains to one of roots at now, for client authentication.
// roots is the pool of one registration and is never nil: the caller refuses an empty bundle first, because a
// nil Roots would make crypto/x509 use the system's trust store. Scaffolding: it always fails.
//
//nolint:unused // scaffolding of sprint 8.4: used by the binding check (part C)
func verifyClientCertificate(leaf *x509.Certificate, presented []*x509.Certificate, roots *x509.CertPool, now time.Time) error {
	_, _, _, _ = leaf, presented, roots, now
	return errors.New("not implemented")
}
