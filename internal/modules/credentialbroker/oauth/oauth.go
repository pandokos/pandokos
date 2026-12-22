package oauth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// The grants of a token request.
const (
	GrantAuthorizationCode = "authorization_code"
	GrantRefreshToken      = "refresh_token"
	GrantClientCredentials = "client_credentials" //nolint:gosec // the name of a grant, not a credential
)

// The classes of a failed token request.
const (
	ClassInvalidGrant  = "invalid_grant"
	ClassInvalidClient = "invalid_client"
	ClassRefused       = "refused"
	ClassStatus        = "status"
	ClassUnreachable   = "unreachable"
	ClassAnswer        = "answer"
	ClassEgress        = "egress"
)

// Classes are the seven classes.
var Classes []string

// MaxAnswer is the most that is read of an answer of a token endpoint.
const MaxAnswer = 64 << 10

var errNotImplemented = errors.New("not implemented")

// NewState returns a state of a consent and its hash.
func NewState() (state string, hash [32]byte, err error) { return "", hash, errNotImplemented }

// HashState returns the hash of a state; ok says whether it has the form of one.
func HashState(string) (hash [32]byte, ok bool) { return hash, false }

// NewVerifier returns a code verifier.
func NewVerifier() (secret.Secret, error) { return secret.Secret{}, errNotImplemented }

// Challenge is the S256 code challenge of a verifier.
func Challenge(secret.Secret) string { return "" }

// AuthorizeRequest is what an authorization address is made of.
type AuthorizeRequest struct {
	AuthorizationURL, ClientID, RedirectURI, State, Challenge string
	Scopes                                                    []string
	Params                                                    map[string]string
}

// AuthorizeURL returns the authorization address.
func AuthorizeURL(AuthorizeRequest) string { return "" }

// Endpoint is a token endpoint with the client that asks it.
type Endpoint struct {
	TokenURL, ClientID, ClientAuth string
	Secret                         secret.Secret
	Private                        bool
}

// Tokens is what an answer gives.
type Tokens struct {
	Access, Refresh secret.Secret
	Lifetime        time.Duration // 0: unknown
	Scope           string
	HasScope        bool
}

// Error is a failed token request.
type Error struct {
	Class  string
	Status int
}

// Error names the class and nothing of the answer.
func (e *Error) Error() string { return "not implemented" }

// Client sends token requests.
type Client struct {
	Public, Private http.RoundTripper
	Timeout         time.Duration
	Observe         func(grant, outcome string, status int, d time.Duration)
}

// NewClient returns a client over the transports of the two classes of connection.
func NewClient(public, private http.RoundTripper, timeout time.Duration, observe func(string, string, int, time.Duration)) *Client {
	return &Client{Public: public, Private: private, Timeout: timeout, Observe: observe}
}

// Exchange sends the authorization code of a consent.
func (c *Client) Exchange(context.Context, Endpoint, string, string, secret.Secret) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

// Refresh sends a refresh token.
func (c *Client) Refresh(context.Context, Endpoint, secret.Secret) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

// ClientCredentials asks for a token with the client's own credentials.
func (c *Client) ClientCredentials(context.Context, Endpoint, []string) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

func parseAnswer(int, []byte) (Tokens, error) { return Tokens{}, errNotImplemented }

var _ = parseAnswer // used by the requests
