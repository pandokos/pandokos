package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

func openPinned(t *testing.T, d *dbtest.Database, role store.Role, pin tenant.Pin, refused func(string)) *store.DB {
	t.Helper()
	db, err := store.Open(store.Options{Conn: d.ConnOptions(string(role)), Role: role, MaxConns: 2, Migrations: realSet(t),
		Pin: pin, OnPinRefusal: refused})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// TestPinnedTransactions is T-1286: on a pinned cell WithTenant, ActInTenant, Provision's bind and InTenant
// return ErrTenantNotPinned for another tenant before a connection is taken or a statement is sent, and pass
// for the pinned one; Platform and Unscoped are not tenants and pass.
func TestPinnedTransactions(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	a, b := seed(t, d)
	var mu sync.Mutex
	var guards []string
	refused := func(g string) { mu.Lock(); guards = append(guards, g); mu.Unlock() }
	refusals := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), guards...) }
	reset := func() { mu.Lock(); guards = nil; mu.Unlock() }
	pin := tenant.PinTo(a)

	// A context that is already cancelled: a transaction that takes a connection or sends a statement fails
	// with the context's error. A refusal by the pin comes first, so it is what the caller gets.
	dead, cancel := context.WithCancel(context.Background())
	cancel()

	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		role := role
		t.Run(string(role)+"/WithTenant", func(t *testing.T) {
			db := openPinned(t, d, role, pin, refused)
			reset()
			called := false
			err := db.WithTenant(ctx(t), b, func(context.Context, store.Tx) error { called = true; return nil })
			if !errors.Is(err, store.ErrTenantNotPinned) || called {
				t.Fatalf("another tenant: err %v, called %v", err, called)
			}
			if g := refusals(); len(g) != 1 || g[0] != "store" {
				t.Errorf("OnPinRefusal calls: %v, want one with guard store", g)
			}
			if err := db.WithTenant(dead, b, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
				t.Errorf("with a dead context the pin must answer first, got %v (a connection was taken or a statement sent)", err)
			}
			if err := db.WithTenant(dead, a, func(context.Context, store.Tx) error { return nil }); errors.Is(err, store.ErrTenantNotPinned) || err == nil {
				t.Errorf("the pinned tenant with a dead context: %v, want the context's error", err)
			}
			reset()
			err = db.WithTenant(ctx(t), a, func(c context.Context, tx store.Tx) error {
				// The worker role has no privilege on service_account: it reads its own tenant row instead.
				table, want := "pandokos.service_account", 2
				if role == store.RoleWorker {
					table, want = "pandokos.tenant", 1
				}
				if n := scalarInt(c, t, tx, "SELECT count(*) FROM "+table); n != want {
					t.Errorf("the pinned tenant sees %d rows of %s, want %d", n, table, want)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("the pinned tenant: %v", err)
			}
			if g := refusals(); len(g) != 0 {
				t.Errorf("a pinned tenant was counted as a refusal: %v", g)
			}
		})
	}

	t.Run("ActInTenant", func(t *testing.T) {
		db := openPinned(t, d, store.RoleAdmin, pin, refused)
		reset()
		called := false
		err := db.ActInTenant(ctx(t), b, func(context.Context, store.Tx) error { called = true; return nil })
		if !errors.Is(err, store.ErrTenantNotPinned) || called {
			t.Fatalf("another tenant: err %v, called %v", err, called)
		}
		if g := refusals(); len(g) != 1 || g[0] != "store" {
			t.Errorf("OnPinRefusal calls: %v", g)
		}
		if err := db.ActInTenant(dead, b, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
			t.Errorf("dead context: %v", err)
		}
		if err := db.ActInTenant(ctx(t), a, func(c context.Context, tx store.Tx) error {
			if n := scalarInt(c, t, tx, "SELECT count(*) FROM pandokos.service_account"); n != 2 {
				t.Errorf("%d rows", n)
			}
			return nil
		}); err != nil {
			t.Fatalf("the pinned tenant: %v", err)
		}
	})

	t.Run("Provision's bind", func(t *testing.T) {
		db := openPinned(t, d, store.RoleAdmin, pin, refused)
		reset()
		err := db.Provision(ctx(t), func(c context.Context, _ store.Tx, bind func(context.Context, tenant.ID) error) error {
			return bind(c, b)
		})
		if !errors.Is(err, store.ErrTenantNotPinned) {
			t.Fatalf("bind of another tenant: %v", err)
		}
		if g := refusals(); len(g) != 1 || g[0] != "store" {
			t.Errorf("OnPinRefusal calls: %v", g)
		}
		// A tenant created inside the transaction is another tenant: the transaction cannot become its session.
		err = db.Provision(ctx(t), func(c context.Context, tx store.Tx, bind func(context.Context, tenant.ID) error) error {
			var text string
			if err := tx.QueryRow(c, "INSERT INTO pandokos.tenant (name) VALUES ('made-in-a-silo') RETURNING id::text").Scan(&text); err != nil {
				return err
			}
			id, err := tenant.ParseID(text)
			if err != nil {
				return err
			}
			return bind(c, id)
		})
		if !errors.Is(err, store.ErrTenantNotPinned) {
			t.Fatalf("bind of a tenant just created: %v", err)
		}
		if n := d.Count(t, "SELECT count(*)::int FROM pandokos.tenant WHERE name = 'made-in-a-silo'"); n != 0 {
			t.Errorf("the refused provision left %d tenant rows", n)
		}
		if err := db.Provision(ctx(t), func(c context.Context, _ store.Tx, bind func(context.Context, tenant.ID) error) error {
			return bind(c, a)
		}); err != nil {
			t.Errorf("bind of the pinned tenant: %v", err)
		}
	})

	t.Run("InTenant", func(t *testing.T) {
		db := openPinned(t, d, store.RoleAdmin, pin, refused)
		reset()
		err := db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			called := false
			err := store.InTenant(c, tx, b, func(context.Context) error { called = true; return nil })
			if !errors.Is(err, store.ErrTenantNotPinned) || called {
				t.Errorf("another tenant: err %v, called %v", err, called)
			}
			// The transaction is still usable and still has no tenant: the refusal changed nothing.
			if n := scalarInt(c, t, tx, "SELECT count(*) FROM pandokos.service_account"); n != 0 {
				t.Errorf("after the refusal the transaction sees %d rows of a tenant", n)
			}
			err = store.InTenant(c, tx, a, func(c context.Context) error {
				if n := scalarInt(c, t, tx, "SELECT count(*) FROM pandokos.service_account"); n != 2 {
					t.Errorf("pinned tenant: %d rows", n)
				}
				return nil
			})
			if err != nil {
				t.Errorf("the pinned tenant: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if g := refusals(); len(g) != 1 || g[0] != "store" {
			t.Errorf("OnPinRefusal calls: %v", g)
		}
		// A transaction of an unpinned DB carries no pin: InTenant for any tenant passes.
		pool := d.Open(t, store.RoleAdmin)
		if err := pool.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			return store.InTenant(c, tx, b, func(context.Context) error { return nil })
		}); err != nil {
			t.Errorf("a pool cell: %v", err)
		}
	})

	t.Run("Platform and Unscoped pass", func(t *testing.T) {
		db := openPinned(t, d, store.RoleAdmin, pin, refused)
		reset()
		if err := db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			if n := scalarInt(c, t, tx, "SELECT count(*) FROM pandokos.tenant"); n < 2 {
				t.Errorf("platform scope sees %d tenants", n)
			}
			return nil
		}); err != nil {
			t.Errorf("Platform: %v", err)
		}
		if err := db.Unscoped(ctx(t), func(_ context.Context, _ store.Tx) error { return nil }); err != nil {
			t.Errorf("Unscoped: %v", err)
		}
		if g := refusals(); len(g) != 0 {
			t.Errorf("platform scope or unscoped counted as refusals: %v", g)
		}
	})

	t.Run("a pool cell allows every tenant, with no callback needed", func(t *testing.T) {
		db := openPinned(t, d, store.RoleGateway, tenant.Pin{}, nil)
		for _, id := range []tenant.ID{a, b} {
			if err := db.WithTenant(ctx(t), id, func(context.Context, store.Tx) error { return nil }); err != nil {
				t.Errorf("%v: %v", id, err)
			}
		}
	})

	t.Run("a pinned cell with no callback still refuses", func(t *testing.T) {
		db := openPinned(t, d, store.RoleGateway, pin, nil)
		if err := db.WithTenant(ctx(t), b, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
			t.Errorf("got %v", err)
		}
	})
}
