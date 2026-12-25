package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SetLedgerCheck replaces the function Ready uses to judge a longer ledger, for the tests that make it fail.
func (db *DB) SetLedgerCheck(f func(ctx context.Context) (int, error)) { db.ledgerCheck = f }

// OpenWith is Open with a change of the configuration of the pool, for the tests that watch its connections or
// prepare them badly.
func OpenWith(o Options, edit func(*pgxpool.Config)) (*DB, error) {
	pc, err := poolConfig(o)
	if err != nil {
		return nil, err
	}
	edit(pc)
	return openPool(o, pc)
}

// StatementWithSettings is a one-statement transaction with any settings, each a name and a value, for the tests that
// make one of them fail.
func (db *DB) StatementWithSettings(ctx context.Context, pairs [][2]string, fn func(ctx context.Context, q Statement) error) error {
	settings := make([]setting, len(pairs))
	for i, p := range pairs {
		settings[i] = setting{p[0], p[1]}
	}
	return db.inStatement(ctx, settings, fn)
}
