package gateway_test

import (
	"context"
	"crypto/x509"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// onAuth adapts the authenticator to the gateway's, which takes the client certificates of the connection
// (sprint 8.4, section 5.5).
type onAuth struct{ *authn.Authenticator }

// Authenticate implements gateway.Authenticator.
func (a onAuth) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	return a.AuthenticateOn(ctx, presented, peer)
}
