package oauth

// The authorization code grant (RFC 6749, section 4.1) with PKCE (RFC 7636), the refresh of what it gave and the
// revocation of a token (RFC 7009).

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

var errNotImplemented = errors.New("oauth: not implemented")

// NewState returns the state of a consent, 43 characters of base64url, and its SHA-256.
func NewState() (state string, hash [32]byte, err error) { return "", hash, errNotImplemented }

// HashState returns the SHA-256 of a state that has the form of one.
func HashState(string) (hash [32]byte, ok bool) { return hash, false }

// NewVerifier returns a code verifier, 43 characters of base64url.
func NewVerifier() (secret.Secret, error) { return secret.Secret{}, errNotImplemented }

// Challenge is the S256 code challenge of a verifier.
func Challenge(secret.Secret) string { return "" }

// AuthorizeRequest is what an authorization address is built from.
type AuthorizeRequest struct {
	AuthorizationURL, ClientID, RedirectURI, State, Challenge string

	Scopes []string
	Params map[string]string
}

// AuthorizeURL is the address that the person's browser opens to consent.
func AuthorizeURL(AuthorizeRequest) string { return "" }

// Exchange asks for the tokens of a code. An error is an *Error.
func (c *Client) Exchange(context.Context, Endpoint, string, string, secret.Secret) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

// Refresh asks for a new access token with a refresh token. An error is an *Error.
func (c *Client) Refresh(context.Context, Endpoint, secret.Secret) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

// Revoke tells the service at revocationURL that the token is revoked; refresh says which token it is. An error
// is an *Error.
func (c *Client) Revoke(context.Context, Endpoint, string, secret.Secret, bool) error {
	return errNotImplemented
}
