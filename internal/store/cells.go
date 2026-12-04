package store

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/tenant"
)

// CellOtherTenants returns how many tenants the database holds besides the pinned one, in any state: a
// number, never a row (sprint 8.3, section 5.2). Every runtime role may call it. Not implemented yet.
func (db *DB) CellOtherTenants(ctx context.Context, pinned tenant.ID) (int64, error) {
	_, _, _ = db, ctx, pinned
	return 0, errors.New("store: not implemented")
}
