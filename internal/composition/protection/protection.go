// Package protection joins the two modules of a protected call: it is the gateway's port over the gateway part of
// pseudonymization, and neither module imports the other. The command builds its gateway with it, and so do the
// suites that run the gateway in process.
package protection

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
)

// New is the gateway's port over the module.
func New(gw *psgateway.Gateway) gateway.Pseudonymizer { return port{gw} }

// port is the gateway's port over the module.
type port struct{ gw *psgateway.Gateway }

// Begin implements gateway.Pseudonymizer.
func (a port) Begin(ctx context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	call := psgateway.Call{
		Tenant: c.Principal.TenantID, RequestID: c.RequestID, Provider: c.Provider, Model: c.Model,
		Operation: c.Operation, Scope: c.Scope, Marker: c.Marker, Language: c.Language, Country: c.Country,
		Unreadable:     c.Unreadable,
		KeptAtProvider: c.KeptAtProvider, Reasoning: c.Reasoning, Searched: c.Searched, Metadata: c.Metadata,
		Fallbacks: c.Fallbacks, Unprotectable: c.Unprotectable,
		Texts: make([]psgateway.Input, len(c.Texts)), Identifiers: make([]psgateway.Identifier, len(c.Identifiers)),
	}
	call.Account = accountOf(c.Principal)
	for i, t := range c.Texts {
		call.Texts[i] = psgateway.Input{Value: t.Value}
	}
	for i, id := range c.Identifiers {
		call.Identifiers[i] = psgateway.Identifier{Member: id.Member, Value: id.Value}
	}
	s, err := a.gw.Begin(ctx, call)
	if err != nil {
		var refusal *psgateway.Refusal
		if errors.As(err, &refusal) {
			return nil, &gateway.ProtectionRefusal{Code: family.ErrorCode(refusal.Code), Reason: refusal.Reason, Member: refusal.Member}
		}
		return nil, err
	}
	return protectedSession{s}, nil
}

// MayProtect implements gateway.Pseudonymizer.
func (a port) MayProtect(ctx context.Context, p authz.Principal) bool {
	return a.gw.MayProtect(ctx, p.TenantID, accountOf(p))
}

// accountOf is the account a binding can name: bindings are of service accounts, as in the direct API.
func accountOf(p authz.Principal) string {
	if p.Kind == authz.KindServiceAccount {
		return p.ID
	}
	return ""
}

// protectedSession is the gateway's view of one call of the module.
type protectedSession struct{ s *psgateway.Session }

func (s protectedSession) State() gateway.ProtectionState {
	return gateway.ProtectionState(s.s.State())
}

func (s protectedSession) Texts() []string {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.Texts()
}

func (s protectedSession) NewText(_ family.TextKind, echo bool) family.TextRestorer {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.NewText(echo)
}

func (s protectedSession) Report() gateway.ProtectionReport {
	r := s.s.Report()
	return gateway.ProtectionReport{
		ValuesProtected: r.ValuesProtected, TokensRestored: r.Restored + r.Bare,
		TokensNotRestored: r.Unknown + r.Incomplete, NotRestored: r.NotRestored, Held: r.Held,
	}
}

func (s protectedSession) End(ctx context.Context, delivered bool) error {
	return s.s.End(ctx, delivered)
}
