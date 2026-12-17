package store

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// CellOutside returns how many tenants and organizations the database holds outside the pin of the pool, in any
// state: a number, never a row (sprint 8.3, section 5.2; sprint 13.4). For a pin of an organization it counts the
// tenants that are not the organization's and the other organizations; for a pin of a tenant, the other tenants;
// for a pool cell it is zero. Every runtime role may call it: it runs with no tenant and no scope, through the
// functions of migrations 0019 and 0026.
func (db *DB) CellOutside(ctx context.Context) (int64, error) {
	var n int64
	switch db.pin.Kind() {
	case tenant.PinOrganization:
		err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) (err error) {
			n, err = queries.New(tx).CellOutsideOrganization(ctx, db.pin.Organization().String())
			return err
		})
		return n, err
	case tenant.PinTenant:
		err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) (err error) {
			n, err = queries.New(tx).CellOtherTenants(ctx, db.pin.ID().String())
			return err
		})
		return n, err
	}
	return 0, nil
}
