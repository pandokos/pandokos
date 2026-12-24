package testutil

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
)

// NoPseudonymizer is the port of a gateway that is tested alone: no call is looked at. A gateway must be given
// one, so a test that builds a gateway names it.
type NoPseudonymizer struct{}

// Begin implements gateway.Pseudonymizer.
func (NoPseudonymizer) Begin(context.Context, gateway.ProtectedCall) (gateway.Protection, error) {
	return notProtected{}, nil
}

// MayProtect implements gateway.Pseudonymizer.
func (NoPseudonymizer) MayProtect(context.Context, authz.Principal) bool { return false }

type notProtected struct{}

func (notProtected) State() gateway.ProtectionState                    { return gateway.ProtectionNone }
func (notProtected) Texts() []string                                   { return nil }
func (notProtected) NewText(family.TextKind, bool) family.TextRestorer { return nil }
func (notProtected) Report() gateway.ProtectionReport                  { return gateway.ProtectionReport{} }
func (notProtected) End(context.Context, bool) error                   { return nil }
