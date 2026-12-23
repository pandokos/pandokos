package egress

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/netip"
)

// RecognizerOptions describe the one recognizer of an installation.
type RecognizerOptions struct {
	Roots         *x509.CertPool   // nil: the roots of the guard
	Certificate   *tls.Certificate // required for https
	LocalNetworks []netip.Prefix   // where http is accepted besides loopback
}

// Recognizer returns the transport of the recognizer. Not implemented.
func (g *Guard) Recognizer(RecognizerOptions) (http.RoundTripper, error) {
	return nil, errors.New("not implemented")
}
