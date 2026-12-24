package psgateway

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Store is what a protected call reads and writes: the policy of an account, the scope of a call, and the two rows
// of the audit log.
type Store interface {
	AppliedPolicy(ctx context.Context, t tenant.ID, account string) (psstore.Applied, error)
	Read(ctx context.Context, t tenant.ID, name string) (*scope.State, psstore.Meta, error)
	Write(ctx context.Context, t tenant.ID, name string, read psstore.Meta, create bool, plan psstore.Plan,
		audit psstore.Audit) (scope.Plan, psstore.Meta, error)
	TouchUsed(ctx context.Context, t tenant.ID, read psstore.Meta, used []scope.Ref) error
	// RecordRestoration writes the audit row of the tokens that a call restored; scopeID is "" for tokens of one
	// call.
	RecordRestoration(ctx context.Context, t tenant.ID, requestID, account, scopeID, operation string, tokens []string) error
	// RecordExemptTraffic writes, once a day, the audit row that says that an account sent unprotected text to a
	// model.
	RecordExemptTraffic(ctx context.Context, t tenant.ID, account, provider, model string) error
}
