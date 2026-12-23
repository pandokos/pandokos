// Package application holds the rules of an OAuth application of an organization: the members that a tenant does
// not choose, and which of their changes end the consents given through it. No database and no vault.
package application

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// Purpose names the sealed client secret of an application among the secrets of an organization.
const Purpose = "credential-broker/oauth-application"

// RefusedParams are the names, in lower case, that the extra parameters of an authorization address may not use:
// those Pandokos sets and those that would move the answer or carry a secret.
var RefusedParams = []string{"response_type", "client_id", "redirect_uri", "scope", "state", "code_challenge", "code_challenge_method",
	"response_mode", "request", "request_uri", "nonce", "client_secret", "code", "code_verifier", "grant_type", "refresh_token"}

const (
	maxParams     = 16
	maxParamValue = 255
	maxClientID   = 512
	maxSecret     = 8192
)

var reParamName = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// Application is what an organization says of an OAuth application, without its secret.
type Application struct {
	Name, Description, BaseURL, AuthorizationURL, TokenURL, RevocationURL, ClientID, ClientAuth string

	Scopes              []string
	AuthorizationParams map[string]string
	Enabled             bool
}

func invalid(field, message string) error { return &connection.Error{Field: field, Message: message} }

// printable reports whether s holds bytes 0x20 to 0x7E only.
func printable(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r > 0x7e })
}

// renamed gives a fault of a rule of a connection the name of the member of an application.
func renamed(field string, err error) error {
	var e *connection.Error
	if !errors.As(err, &e) {
		return err
	}
	return invalid(field, e.Message)
}

// endpoint is the canonical form of an address of the authorization server, always https.
func endpoint(field, raw string) (string, error) {
	out, err := connection.CanonicalEndpointURL(raw, false)
	return out, renamed(field, err)
}

// public refuses a canonical address that Pandokos dials and that is not a public one by its name.
func public(field, canonical string) error {
	return renamed(field, connection.CheckAddress(canonical, false, nil))
}

// Canonical returns the application with its addresses in canonical form and the default of client_auth, or a
// *connection.Error with the field of the rule it breaks. The authorization address is opened by a browser and not
// dialled, so it may name any host.
func (a Application) Canonical() (Application, error) {
	var err error
	if err = connection.CheckName(a.Name); err != nil {
		return a, err
	}
	if err = connection.CheckDescription(a.Description); err != nil {
		return a, err
	}
	if a.BaseURL, err = connection.CanonicalBaseURL(a.BaseURL, false); err != nil {
		return a, err
	}
	if err = public("base_url", a.BaseURL); err != nil {
		return a, err
	}
	if a.AuthorizationURL, err = endpoint("authorization_url", a.AuthorizationURL); err != nil {
		return a, err
	}
	if a.TokenURL, err = endpoint("token_url", a.TokenURL); err != nil {
		return a, err
	}
	if err = public("token_url", a.TokenURL); err != nil {
		return a, err
	}
	if a.RevocationURL != "" {
		if a.RevocationURL, err = endpoint("revocation_url", a.RevocationURL); err != nil {
			return a, err
		}
		if err = public("revocation_url", a.RevocationURL); err != nil {
			return a, err
		}
	}
	if a.ClientID == "" || len(a.ClientID) > maxClientID || !printable(a.ClientID) {
		return a, invalid("client_id", "must be 1 to 512 printable ASCII characters")
	}
	if a.ClientAuth == "" {
		a.ClientAuth = "basic"
	}
	if a.ClientAuth != "basic" && a.ClientAuth != "post" {
		return a, invalid("client_auth", "must be basic or post")
	}
	if err = connection.CheckScopes(a.Scopes); err != nil {
		var e *connection.Error
		if errors.As(err, &e) {
			return a, invalid(strings.TrimPrefix(e.Field, "scheme."), e.Message)
		}
		return a, err
	}
	return a, checkParams(a.AuthorizationParams)
}

func checkParams(params map[string]string) error {
	const field = "authorization_params"
	if len(params) > maxParams {
		return invalid(field, "must have at most "+strconv.Itoa(maxParams)+" members")
	}
	for _, name := range slices.Sorted(maps.Keys(params)) {
		switch value := params[name]; {
		case slices.Contains(RefusedParams, strings.ToLower(name)):
			return invalid(field, "must not set a parameter that Pandokos sets, or one that moves the answer or carries a secret")
		case !reParamName.MatchString(name):
			return invalid(field, "a name must be a lower-case letter and at most 63 lower-case letters, digits, underscores and dots")
		case value == "" || len(value) > maxParamValue || !printable(value):
			return invalid(field, "a value must be 1 to 255 printable ASCII characters")
		}
	}
	return nil
}

// CheckClientSecret checks a client secret as it is sent to the authorization server.
func CheckClientSecret(secret string) error {
	if secret == "" || len(secret) > maxSecret || !printable(secret) || strings.TrimSpace(secret) != secret {
		return invalid("client_secret", "must be 1 to 8192 printable ASCII characters with no space at either end")
	}
	return nil
}

// VersionChanged reports whether o differs from a in a member that voids the consents: the application is then
// another client, another destination, or asks something a person did not consent to. Scopes are a set.
func (a Application) VersionChanged(o Application) bool {
	return a.BaseURL != o.BaseURL || a.AuthorizationURL != o.AuthorizationURL || a.SecretMoved(o) || !sameSet(a.Scopes, o.Scopes)
}

// SecretMoved reports whether o differs from a in a member that says where the secret is sent, or whose it is.
func (a Application) SecretMoved(o Application) bool {
	return a.TokenURL != o.TokenURL || a.RevocationURL != o.RevocationURL || a.ClientID != o.ClientID
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(a))), slices.Compact(slices.Sorted(slices.Values(b))))
}
