// Package connection holds the rules of a connection of the credential broker (ADR 0098): names, the base
// address, the presentation schemes, the private mark and the status. No database.
package connection

import (
	"errors"
	"net/netip"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Error is a rule that a member of a connection breaks; Field is the name of the member in the API.
type Error struct{ Field, Message string }

// Error returns the field and the message.
func (e *Error) Error() string { return e.Field + ": " + e.Message }

// SchemeType is how a credential is presented to the external API.
type SchemeType string

// The presentation schemes.
const (
	SchemeAPIKeyHeader SchemeType = "api_key_header" //nolint:gosec // the name of a scheme, not a credential
	SchemeBearer       SchemeType = "bearer"
	SchemeBasic        SchemeType = "basic"
)

// Scheme is a presentation scheme with its members.
type Scheme struct {
	Type       SchemeType
	HeaderName string
	Username   string
}

// errNotImplemented is what the rules answer until they are written (sprint 15.1, part C3).
var errNotImplemented = errors.New("connection: not implemented")

// CheckName checks the name of a connection.
func CheckName(string) error { return errNotImplemented }

// CheckDescription checks the description of a connection.
func CheckDescription(string) error { return errNotImplemented }

// CanonicalBaseURL returns the canonical form of a base address.
func CanonicalBaseURL(string, bool) (string, error) { return "", errNotImplemented }

// CheckAddress applies the rules of the private mark to a canonical base address.
func CheckAddress(string, bool, []netip.Prefix) error { return errNotImplemented }

// Canonical returns the scheme with its header name in lower case, or the rule it breaks.
func (s Scheme) Canonical() (Scheme, error) { return s, errNotImplemented }

// CheckSecret checks the secret for the scheme. It never quotes the value.
func (s Scheme) CheckSecret(secret.Secret) error { return errNotImplemented }

// Status is what a consumer reads to know whether a connection is usable.
func Status(_, _ bool) string { return "" }
