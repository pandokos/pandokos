package oauth

// The authorization code grant (RFC 6749, section 4.1) with PKCE (RFC 7636), the refresh of what it gave and the
// revocation of a token (RFC 7009).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// reState is the form of a state and of a verifier: 32 bytes in unpadded base64url.
var reState = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewState returns the state of a consent, 43 characters of base64url, and its SHA-256.
func NewState() (state string, hash [32]byte, err error) {
	if state, err = random(); err != nil {
		return "", hash, err
	}
	return state, sha256.Sum256([]byte(state)), nil
}

// HashState returns the SHA-256 of a state that has the form of one.
func HashState(state string) (hash [32]byte, ok bool) {
	if !reState.MatchString(state) {
		return hash, false
	}
	return sha256.Sum256([]byte(state)), true
}

// NewVerifier returns a code verifier, 43 characters of base64url.
func NewVerifier() (secret.Secret, error) {
	v, err := random()
	if err != nil {
		return secret.Secret{}, err
	}
	return secret.New(v), nil
}

// Challenge is the S256 code challenge of a verifier.
func Challenge(verifier secret.Secret) string {
	sum := sha256.Sum256([]byte(verifier.Reveal()))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthorizeRequest is what an authorization address is built from.
type AuthorizeRequest struct {
	AuthorizationURL, ClientID, RedirectURI, State, Challenge string

	Scopes []string
	Params map[string]string
}

// AuthorizeURL is the address that the person's browser opens to consent: the parameters of the grant, then those of
// the application in the order of their names. The authorization address holds no query of its own.
func AuthorizeURL(r AuthorizeRequest) string {
	var b strings.Builder
	b.WriteString(r.AuthorizationURL)
	sep := byte('?')
	add := func(name, value string) {
		b.WriteByte(sep)
		sep = '&'
		b.WriteString(url.QueryEscape(name) + "=" + url.QueryEscape(value))
	}
	add("response_type", "code")
	add("client_id", r.ClientID)
	add("redirect_uri", r.RedirectURI)
	if len(r.Scopes) > 0 {
		add("scope", strings.Join(r.Scopes, " "))
	}
	add("state", r.State)
	add("code_challenge", r.Challenge)
	add("code_challenge_method", "S256")
	for _, name := range slices.Sorted(maps.Keys(r.Params)) {
		add(name, r.Params[name])
	}
	return b.String()
}

// Exchange asks for the tokens of a code. An error is an *Error.
func (c *Client) Exchange(ctx context.Context, e Endpoint, code, redirectURI string, verifier secret.Secret) (Tokens, error) {
	form := url.Values{"grant_type": {GrantAuthorizationCode}, "code": {code}, "redirect_uri": {redirectURI},
		"code_verifier": {verifier.Reveal()}}
	return c.do(ctx, GrantAuthorizationCode, e, form, parseAnswer)
}

// Refresh asks for a new access token with a refresh token, at the scopes first granted. Tokens.Refresh is empty
// when the answer has no refresh token or the one that was sent. An error is an *Error.
func (c *Client) Refresh(ctx context.Context, e Endpoint, refresh secret.Secret) (Tokens, error) {
	form := url.Values{"grant_type": {GrantRefreshToken}, "refresh_token": {refresh.Reveal()}}
	got, err := c.do(ctx, GrantRefreshToken, e, form, parseAnswer)
	if refresh.Equal(got.Refresh.Reveal()) {
		got.Refresh = secret.Secret{}
	}
	return got, err
}

// Revoke tells the service at revocationURL that the token is revoked; refresh says which token it is. Of the
// answer only the status is read: nil is a 200, whose report goes to e.Revoked. An error is an *Error, which holds
// its report.
func (c *Client) Revoke(ctx context.Context, e Endpoint, revocationURL string, token secret.Secret, refresh bool) error {
	hint := "access_token"
	if refresh {
		hint = GrantRefreshToken
	}
	form := url.Values{"token": {token.Reveal()}, "token_type_hint": {hint}}
	e.TokenURL = revocationURL
	got, err := c.do(ctx, GrantRevocation, e, form, parseRevocation)
	if err == nil && got.Report != nil && e.Revoked != nil {
		e.Revoked(got.Report)
	}
	return err
}

// parseRevocation classes the answer of a revocation endpoint by its status alone.
func parseRevocation(status int, _ []byte) (Tokens, error) {
	switch {
	case status == http.StatusOK:
		return Tokens{}, nil
	case status == http.StatusUnauthorized:
		return Tokens{}, &Error{Class: ClassInvalidClient, Status: status}
	case status == http.StatusTooManyRequests || status >= 500:
		return Tokens{}, &Error{Class: ClassStatus, Status: status}
	}
	return Tokens{}, &Error{Class: ClassRefused, Status: status}
}
