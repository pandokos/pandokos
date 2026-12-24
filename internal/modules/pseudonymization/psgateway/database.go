package psgateway

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// Database is the Store of the tables of the module, for the role of the gateway.
func Database(s *psstore.Store) Store { return database{s} }

type database struct{ *psstore.Store }

func (d database) RecordRestoration(ctx context.Context, t tenant.ID, requestID, account, scopeID, operation string,
	tokens []string) error {
	return d.Store.RecordRestoration(ctx, t, psstore.Restoration{RequestID: requestID, Account: account,
		Operation: operation, Scope: scopeID, Tokens: tokens})
}

// RecordExemptTraffic writes the row of today, in UTC.
func (d database) RecordExemptTraffic(ctx context.Context, t tenant.ID, account, provider, model string) error {
	_, err := d.Store.RecordExemptTraffic(ctx, t, account, provider, model, time.Now().UTC())
	return err
}
