package store_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestCellOutsideEveryState is T-1287: the count of a pinned cell includes tenants in every state but those of the pin
// (each with its organization), and each runtime role may ask; the function counts what is outside the organization,
// reads no row of the tenant table, and leaves the erasure setting as it was before.
func TestCellOutsideEveryState(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	pinned := d.SeedTenant(t, "pinned")
	count := func(t *testing.T, role store.Role, id tenant.ID) int64 {
		t.Helper()
		n, err := d.OpenPinned(t, role, tenant.PinToOrganization(d.OrganizationOf(t, id)), nil).CellOutside(ctx(t))
		if err != nil {
			t.Fatalf("%s: CellOutside: %v", role, err)
		}
		return n
	}
	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		if n := count(t, role, pinned); n != 0 {
			t.Errorf("%s: only the pinned tenant: %d, want 0", role, n)
		}
	}

	active := d.SeedTenant(t, "other-active")
	suspended := d.SeedTenant(t, "other-suspended")
	mustExec(t, d, "UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid", suspended.String())
	deleting := d.SeedTenant(t, "other-deleting")
	d.BeginDeletion(t, deleting)
	closed := d.SeedTenant(t, "other-closed")
	d.CompleteDeletion(t, closed)
	_ = active

	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		if n := count(t, role, pinned); n != 8 {
			t.Errorf("%s: active, suspended, deleting and closed, each with its organization: %d, want 8", role, n)
		}
	}
	// The pinned tenant is not counted whatever its state, and another pin counts the first as other.
	other := d.SeedTenant(t, "yet-another")
	if n := count(t, store.RoleWorker, other); n != 10 {
		t.Errorf("pinned to %v: %d, want 10", other, n)
	}
	mustExec(t, d, "UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid", pinned.String())
	// Five tenants besides the pinned one, each with its organization: active, suspended, deleting, closed and the
	// last one.
	if n := count(t, store.RoleWorker, pinned); n != 10 {
		t.Errorf("a suspended tenant of the pinned organization changed the count: %d, want 10", n)
	}

	// Reads no row, and leaves the erasure setting as it found it: the function sets it around its one
	// statement, inside its own definer scope, and not beyond it.
	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		db := d.Open(t, role)
		err := db.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			var before, after *string
			if err := tx.QueryRow(c, "SELECT pg_catalog.current_setting('pandokos.erasure', true)").Scan(&before); err != nil {
				return err
			}
			var n int64
			if err := tx.QueryRow(c, "SELECT pandokos.cell_outside_organization($1::uuid)", d.OrganizationOf(t, pinned).String()).Scan(&n); err != nil {
				return err
			}
			if err := tx.QueryRow(c, "SELECT pg_catalog.current_setting('pandokos.erasure', true)").Scan(&after); err != nil {
				return err
			}
			// Once a function has set a transaction-local setting it reads "off" or empty, never absent again in
			// that transaction: what matters is that it is not left on.
			if before != nil && after != nil && *before != *after && *after != "off" && *after != "" {
				t.Errorf("%s: erasure setting before %v, after %v", role, before, after)
			}
			if after != nil && *after == "on" {
				t.Errorf("%s: the erasure setting is left on", role)
			}
			if n2 := scalarInt(c, t, tx, "SELECT count(*) FROM pandokos.tenant"); n2 != 0 {
				t.Errorf("%s: after the call %d tenant rows are visible", role, n2)
			}
			if n != 10 {
				t.Errorf("%s: raw call counted %d", role, n)
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s: %v", role, err)
		}
	}
	// A null pin is refused by the function itself.
	err := d.Open(t, store.RoleGateway).Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
		var n int64
		return tx.QueryRow(c, "SELECT pandokos.cell_outside_organization(NULL::uuid)").Scan(&n)
	})
	if err == nil {
		t.Error("cell_outside_organization(NULL) was accepted")
	}
}

func mustExec(t *testing.T, d *dbtest.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Super(t).Exec(ctx(t), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
