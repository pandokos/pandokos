package store

import (
	"context"
)

// SetLedgerCheck replaces the function Ready uses to judge a longer ledger, for the tests that make it fail.
func (db *DB) SetLedgerCheck(f func(ctx context.Context) (int, error)) { db.ledgerCheck = f }
