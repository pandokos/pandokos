package gateway_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
)

// unrecorded protects a call and cannot write the record of what it restored.
type unrecorded struct{}

func (unrecorded) Begin(ctx context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	p, err := protecting().Begin(ctx, c)
	return unwritten{p}, err
}

func (unrecorded) MayProtect(context.Context, authz.Principal) bool { return true }

type unwritten struct{ gateway.Protection }

func (unwritten) End(context.Context, bool) error { return errors.New("not written") }

// protectionScenarios raises each code of a protected call, for the two sweeps of the error contract: the first
// four are refusals before the provider, the last an answer that is not delivered.
func protectionScenarios(build func(*testing.T, func(*gateway.Options)) *harness,
	send func(*testing.T, *harness) captured) (out []scenario) {
	for _, code := range []family.ErrorCode{family.CodeScopeRequired, family.CodeContentNotProtectable,
		family.CodeProtectionLimit, family.CodeProtectionUnavailable, family.CodeRestorationFailed} {
		out = append(out, scenario{code, func(t *testing.T) (captured, *harness) {
			var port gateway.Pseudonymizer = unrecorded{}
			if code != family.CodeRestorationFailed {
				refusing := protecting()
				refusing.refusal = &gateway.ProtectionRefusal{Code: code, Reason: "test"}
				port = refusing
			}
			h := build(t, func(o *gateway.Options) { o.Pseudonymizer = port })
			return send(t, h), h
		}})
	}
	return out
}
