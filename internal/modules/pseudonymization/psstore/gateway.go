package psstore

// The rows of the audit log that the gateway writes, each through a function of the module.

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
)

// The bounds of one row of a restoration: the tokens the function takes, and their bytes, which leave the detail of
// the row within the 8192 bytes of the table.
const (
	restorationTokens = 200
	restorationBytes  = 6000
)

// Restoration is what a call restored: the tokens, never a value.
type Restoration struct {
	RequestID, Account, Operation string
	Scope                         string // its identifier; "" for tokens of one call
	Tokens                        []string
}

// rowsOf cuts the tokens into those of each row, none cut.
func rowsOf(tokens []string) (out [][]string) {
	start, size := 0, 0
	for i, t := range tokens {
		if i > start && (i-start == restorationTokens || size+len(t) > restorationBytes) {
			out, start, size = append(out, tokens[start:i]), i, 0
		}
		size += len(t)
	}
	if start < len(tokens) {
		out = append(out, tokens[start:])
	}
	return out
}

// RestorationRows is how many rows RecordRestoration writes for these tokens.
func RestorationRows(tokens []string) int { return len(rowsOf(tokens)) }

// RecordRestoration writes the rows of a restoration in one transaction; with no token it writes none.
func (s *Store) RecordRestoration(ctx context.Context, t tenant.ID, r Restoration) error {
	rows := rowsOf(r.Tokens)
	if len(rows) == 0 {
		return nil
	}
	return translate(s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		for _, tokens := range rows {
			if err := q.RecordRestoration(ctx, queries.RecordRestorationParams{TenantID: uuidOf(t.String()), RequestID: r.RequestID,
				Account: r.Account, ScopeID: uuidOf(r.Scope), Operation: r.Operation, Tokens: tokens}); err != nil {
				return err
			}
		}
		return nil
	}))
}

// RecordExemptTraffic writes the row that says that an account sent unprotected text to an exempt model on a day,
// once for the day; written is false when the row was there.
func (s *Store) RecordExemptTraffic(ctx context.Context, t tenant.ID, account, provider, model string, day time.Time) (written bool, err error) {
	err = s.db.TenantStatement(ctx, t, func(ctx context.Context, q store.Statement) (err error) {
		written, err = queries.New(q).RecordExemptTraffic(ctx, queries.RecordExemptTrafficParams{TenantID: uuidOf(t.String()),
			Account: account, Provider: provider, Model: model, Day: day})
		return err
	})
	return written, translate(err)
}
