package authn

import (
	"context"
	"crypto/x509"
	"errors"

	"github.com/pandokos/pandokos/internal/authz"
)

// KindCertificate is the kind of a credential that is a verified client certificate of the inference
// listener (sprint 8.3, section 5.10). It is accepted when listeners.inference.tls.client_ca_file is set.
const KindCertificate Kind = 'c'

// CertificatePlaceholder is the literal a caller puts where a provider SDK insists on an API key to ask
// for authentication by its client certificate.
const CertificatePlaceholder = "client-certificate"

// errNotImplemented marks the parts of sprint 8.3 that are scaffolding only.
var errNotImplemented = errors.New("authn: not implemented")

// CertificateIdentity returns the identity of a client certificate and its kind ("uri" or "dns"). Not
// implemented yet.
func CertificateIdentity(leaf *x509.Certificate) (kind, identity string, err error) {
	_ = leaf
	return "", "", errNotImplemented
}

// AuthenticateCertificate turns the verified leaf certificate of a connection into a principal. A refusal
// is a *Failure. Not implemented yet.
func (a *Authenticator) AuthenticateCertificate(ctx context.Context, leaf *x509.Certificate) (authz.Principal, error) {
	_, _, _ = a, ctx, leaf
	return authz.Principal{}, errNotImplemented
}
