package store

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// CellOtherTenants returns how many tenants the database holds besides the pinned one, in any state: a
// number, never a row (sprint 8.3, section 5.2). Every runtime role may call it: it runs with no tenant and no
// scope, through the function pandokos.cell_other_tenants of migration 0019. The pin of the pool is not
// consulted: the caller names the tenant it counts against.
func (db *DB) CellOtherTenants(ctx context.Context, pinned tenant.ID) (int64, error) {
	if pinned.IsZero() {
		return 0, ErrNoTenant
	}
	var n int64
	err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		n, err = queries.New(tx).CellOtherTenants(ctx, pinned.String())
		return err
	})
	return n, err
}
