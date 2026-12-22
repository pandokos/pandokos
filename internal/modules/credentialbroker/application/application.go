// Package application holds the rules of an OAuth application of an organization: the members that a tenant does
// not choose, and which of their changes end the consents given through it. No database and no vault.
package application

import "errors"

// Purpose names the sealed client secret of an application among the secrets of an organization.
const Purpose = "credential-broker/oauth-application"

// RefusedParams are the names, in lower case, that the extra parameters of an authorization address may not use:
// those Pandokos sets and those that would move the answer or carry a secret.
var RefusedParams []string

var errNotImplemented = errors.New("application: not implemented")

// Application is what an organization says of an OAuth application, without its secret.
type Application struct {
	Name, Description, BaseURL, AuthorizationURL, TokenURL, RevocationURL, ClientID, ClientAuth string

	Scopes              []string
	AuthorizationParams map[string]string
	Enabled             bool
}

// Canonical returns the application with its addresses in canonical form and the default of client_auth, or a
// *connection.Error with the field of the rule it breaks.
func (a Application) Canonical() (Application, error) { return a, errNotImplemented }

// VersionChanged reports whether o differs from a in a member that voids the consents.
func (a Application) VersionChanged(Application) bool { return false }

// SecretMoved reports whether o differs from a in a member that says where the secret is sent, or whose it is.
func (a Application) SecretMoved(Application) bool { return false }
