package oauth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// GrantClientCredentials is the grant of a token request.
const GrantClientCredentials = "client_credentials" //nolint:gosec // the name of a grant, not a credential

// The classes of a failed token request.
const (
	ClassInvalidClient = "invalid_client"
	ClassRefused       = "refused"
	ClassStatus        = "status"
	ClassUnreachable   = "unreachable"
	ClassAnswer        = "answer"
	ClassEgress        = "egress"
)

// Classes are the six classes.
var Classes []string

// MaxAnswer is the most that is read of an answer of a token endpoint.
const MaxAnswer = 64 << 10

var errNotImplemented = errors.New("not implemented")

// Endpoint is a token endpoint with the client that asks it.
type Endpoint struct {
	TokenURL, ClientID, ClientAuth string
	Secret                         secret.Secret
	Private                        bool
}

// Tokens is what an answer gives.
type Tokens struct {
	Access   secret.Secret
	Lifetime time.Duration // 0: unknown
	Scope    string
	HasScope bool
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

// ClientCredentials asks for a token with the client's own credentials.
func (c *Client) ClientCredentials(context.Context, Endpoint, []string) (Tokens, error) {
	return Tokens{}, errNotImplemented
}

func parseAnswer(int, []byte) (Tokens, error) { return Tokens{}, errNotImplemented }

var _ = parseAnswer // used by the requests
