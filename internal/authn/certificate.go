package authn

import (
	"context"
	"crypto/x509"

	"github.com/pandokos/pandokos/internal/authz"
)

// KindCertificate is the kind of a credential that is a verified client certificate of the inference
// listener. Migration 0020 dropped the tables behind it; this path only refuses until it is deleted.
const KindCertificate Kind = 'c'

// CertificatePlaceholder is the literal a caller puts where a provider SDK insists on an API key to ask
// for authentication by its client certificate.
const CertificatePlaceholder = "client-certificate"

// certificateScopeIssuer is the IssuerScope of a Failure of the certificate path.
const certificateScopeIssuer = "certificate"

// scopeEntry is what the scope cache held for an identity.
type scopeEntry struct{ scopeID, tenantID string }

// certificatePrincipal is what the principal cache held for an identity.
type certificatePrincipal struct{}

// AcceptsCertificates reports whether this authenticator accepts client certificates.
func (a *Authenticator) AcceptsCertificates() bool { return a.kinds[KindCertificate] }

// AuthenticateCertificate refuses: the certificate scopes and mappings no longer exist.
func (a *Authenticator) AuthenticateCertificate(_ context.Context, _ *x509.Certificate) (authz.Principal, error) {
	err := &Failure{Reason: ReasonKindNotAccepted}
	a.count("certificate", err)
	return authz.Principal{}, err
}
