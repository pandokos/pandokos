package psgateway

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The codes of the refusals: those the gateway writes to the caller.
const (
	codeScopeRequired  = "scope_required"
	codeNotProtectable = "content_not_protectable"
	codeLimit          = "protection_limit"
	codeUnavailable    = "protection_unavailable"
	codeInvalidRequest = "invalid_request"
	codeScopeFull      = "scope_limit_reached" // of package scope
	codeScopeInvalid   = "invalid_request"     // of package scope
	reasonPanic        = "panic"
	reasonTimeout      = "timeout"
	reasonVault        = "vault"
	reasonRecognizer   = "recognizer"
	reasonScopeFull    = "scope_full"
	reasonNewValues    = "new_values"
	reasonText         = "text"
)

// Refusal is the error of Begin. Reason is a word of a closed list, for the metrics and the log; Member is the
// member of the request that holds what was found, where the table of the family names it. Neither is ever text
// of the caller.
type Refusal struct{ Code, Reason, Member string }

// Error holds no text of the call.
func (r *Refusal) Error() string { return "psgateway: " + r.Code + ": " + r.Reason }

func refuse(code, reason string) error { return &Refusal{Code: code, Reason: reason} }

// refusalOf turns an error of the rules, the recognizer or the store into the refusal of the call. An error it
// does not know is the vault's: the call is refused all the same.
func refusalOf(ctx context.Context, err error) error {
	var own *Refusal
	var found *detect.Error
	var rule *scope.Error
	switch {
	case errors.As(err, &own):
		return own
	case ctx.Err() != nil:
		return refuse(codeUnavailable, reasonTimeout)
	case errors.Is(err, detect.ErrTooMuch):
		return refuse(codeLimit, reasonText)
	case errors.As(err, &found):
		return refuse(codeUnavailable, reasonRecognizer)
	case errors.As(err, &rule) && rule.Code == codeScopeFull, errors.Is(err, psstore.ErrTenantLimit):
		return refuse(codeLimit, reasonScopeFull)
	case errors.As(err, &rule) && rule.Code == codeScopeInvalid:
		return refuse(codeNotProtectable, "value")
	case errors.Is(err, jsontext.ErrNotPreserved):
		return refuse(codeNotProtectable, "document")
	}
	return refuse(codeUnavailable, reasonVault)
}
