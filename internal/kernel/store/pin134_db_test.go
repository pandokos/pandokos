package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestOrganizationPin is T-1588: a store pinned to an organization refuses a tenant of another organization, a tenant
// with none and another organization before a transaction opens, on every entry point, and counts the refusal; a
// tenant the organization creates after the start is allowed at once; a refusal that is not an answer (the database
// failed to say) is an error and is not counted.
func TestOrganizationPin(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	orgA, orgB := d.NewOrganization(t), d.NewOrganization(t)
	a := d.SeedOrganizationTenant(t, orgA, "pin-a")
	b := d.SeedOrganizationTenant(t, orgB, "pin-b")
	loose := d.SeedTenantBare(t, "pin-loose")

	var mu sync.Mutex
	var guards []string
	refused := func(g string) { mu.Lock(); guards = append(guards, g); mu.Unlock() }
	refusals := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), guards...) }
	reset := func() { mu.Lock(); guards = nil; mu.Unlock() }
	open := func(t *testing.T, role store.Role, org organization.ID) *store.DB {
		t.Helper()
		return openPinned(t, d, role, tenant.PinToOrganization(org), refused)
	}
	noop := func(context.Context, store.Tx) error { return nil }
	wantRefused := func(t *testing.T, what string, err error, called bool) {
		t.Helper()
		if !errors.Is(err, store.ErrTenantNotPinned) || called {
			t.Errorf("%s: err %v, called %v; want ErrTenantNotPinned and no call", what, err, called)
		}
		if g := refusals(); len(g) != 1 || g[0] != "store" {
			t.Errorf("%s: OnPinRefusal calls %v, want one with the guard store", what, g)
		}
		reset()
	}

	for _, role := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		role := role
		t.Run(string(role)+"/WithTenant", func(t *testing.T) {
			db := open(t, role, orgA)
			reset()
			for name, id := range map[string]tenant.ID{"a tenant of another organization": b, "a tenant with no organization": loose} {
				called := false
				err := db.WithTenant(ctx(t), id, func(context.Context, store.Tx) error { called = true; return nil })
				wantRefused(t, name, err, called)
			}
			if err := db.WithTenant(ctx(t), a, noop); err != nil {
				t.Errorf("the organization's tenant: %v", err)
			}
			if err := db.WithTenant(ctx(t), a, noop); err != nil {
				t.Errorf("the organization's tenant again (from the memory of positive answers): %v", err)
			}
			if g := refusals(); len(g) != 0 {
				t.Errorf("a tenant of the organization counted as a refusal: %v", g)
			}
		})
	}

	t.Run("ActInTenant", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgA)
		reset()
		called := false
		err := db.ActInTenant(ctx(t), b, func(context.Context, store.Tx) error { called = true; return nil })
		wantRefused(t, "ActInTenant", err, called)
		if err := db.ActInTenant(ctx(t), a, noop); err != nil {
			t.Errorf("the organization's tenant: %v", err)
		}
	})

	t.Run("InTenant", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgA)
		reset()
		err := db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			called := false
			err := store.InTenant(c, tx, b, func(context.Context) error { called = true; return nil })
			wantRefused(t, "InTenant", err, called)
			return store.InTenant(c, tx, a, func(context.Context) error { return nil })
		})
		if err != nil {
			t.Errorf("InTenant for the organization's tenant: %v", err)
		}
	})

	t.Run("Provision's bind", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgA)
		reset()
		err := db.Provision(ctx(t), func(c context.Context, _ store.Tx, bind func(context.Context, tenant.ID) error) error {
			return bind(c, b)
		})
		wantRefused(t, "Provision", err, false)
		if err := db.Provision(ctx(t), func(c context.Context, _ store.Tx, bind func(context.Context, tenant.ID) error) error {
			return bind(c, a)
		}); err != nil {
			t.Errorf("bind of the organization's tenant: %v", err)
		}
	})

	for _, role := range []store.Role{store.RoleAdmin, store.RoleWorker} {
		role := role
		t.Run(string(role)+"/WithOrganization and BindOrganizationTenant", func(t *testing.T) {
			db := open(t, role, orgA)
			reset()
			called := false
			err := db.WithOrganization(ctx(t), orgB, func(context.Context, store.Tx) error { called = true; return nil })
			wantRefused(t, "another organization", err, called)
			err = db.WithOrganization(ctx(t), orgA, func(c context.Context, tx store.Tx) error {
				berr := store.BindOrganizationTenant(c, tx, b)
				if !errors.Is(berr, store.ErrTenantNotPinned) && !errors.Is(berr, store.ErrNotInOrganization) {
					t.Errorf("bind of a tenant of another organization: %v", berr)
				}
				return store.BindOrganizationTenant(c, tx, a)
			})
			if err != nil {
				t.Errorf("the pinned organization and its tenant: %v", err)
			}
		})
	}

	t.Run("the other organization's pin refuses the first one's", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgB)
		reset()
		err := db.WithTenant(ctx(t), a, noop)
		wantRefused(t, "the organization pinned is B", err, false)
		if err := db.WithTenant(ctx(t), b, noop); err != nil {
			t.Errorf("B's own tenant: %v", err)
		}
	})

	t.Run("a tenant created after the start is allowed at once, a refusal is not remembered", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgA)
		reset()
		late := d.SeedTenantBare(t, "pin-late")
		err := db.WithTenant(ctx(t), late, noop)
		wantRefused(t, "a tenant with no organization yet", err, false)
		d.SuperExecReplica(t, "link the late tenant", `INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES ($1::uuid, $2::uuid)`, late.String(), orgA.String())
		if err := db.WithTenant(ctx(t), late, noop); err != nil {
			t.Errorf("the tenant once it belongs to the organization: %v (a refusal was remembered)", err)
		}
		fresh := d.SeedOrganizationTenant(t, orgA, "pin-fresh")
		if err := db.WithTenant(ctx(t), fresh, noop); err != nil {
			t.Errorf("a tenant the organization created after the start: %v", err)
		}
	})

	t.Run("a tenant created and bound in the same transaction is allowed, and a rollback leaves nothing remembered", func(t *testing.T) {
		db := openPinned(t, d, store.RoleAdmin, tenant.PinToOrganization(orgA), refused)
		reset()
		var created tenant.ID
		create := func(c context.Context, tx store.Tx, name string) (tenant.ID, error) {
			text, err := queries.New(tx).CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: name})
			if err != nil {
				return tenant.ID{}, err
			}
			return tenant.ParseID(text)
		}
		errRollBack := errors.New("roll back")
		err := db.WithOrganization(ctx(t), orgA, func(c context.Context, tx store.Tx) error {
			id, err := create(c, tx, "pin-uncommitted")
			if err != nil {
				return err
			}
			created = id
			if err := store.BindOrganizationTenant(c, tx, id); err != nil {
				return err
			}
			return errRollBack
		})
		if !errors.Is(err, errRollBack) {
			t.Fatalf("a tenant created and bound in one transaction: %v, want the rollback", err)
		}
		if ok, err := db.PinAllowsTenant(ctx(t), created); err != nil || ok {
			t.Errorf("the tenant of a rolled back transaction: %v, %v; want false", ok, err)
		}
		if g := refusals(); len(g) != 0 {
			t.Errorf("the creation was counted as a refusal: %v", g)
		}
		// Within one connection: a pool of one cannot serve a second transaction while this one is open.
		one, err := store.Open(store.Options{Conn: d.ConnOptions(string(store.RoleAdmin)), Role: store.RoleAdmin, MaxConns: 1, Migrations: realSet(t), Pin: tenant.PinToOrganization(orgA)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(one.Close)
		c, stop := context.WithTimeout(ctx(t), 10*time.Second)
		defer stop()
		if err := one.WithOrganization(c, orgA, func(c context.Context, tx store.Tx) error {
			id, err := create(c, tx, "pin-one-connection")
			if err != nil {
				return err
			}
			return store.BindOrganizationTenant(c, tx, id)
		}); err != nil {
			t.Errorf("a pool of one connection creates and binds a tenant: %v", err)
		}
	})

	t.Run("a check that cannot be answered is an error, not a refusal, and nothing is counted", func(t *testing.T) {
		db := open(t, store.RoleAdmin, orgA)
		reset()
		fresh := d.SeedOrganizationTenant(t, orgA, "pin-unasked")
		tight, stop := context.WithTimeout(context.Background(), time.Nanosecond)
		defer stop()
		<-tight.Done()
		err := db.WithTenant(tight, fresh, noop)
		if err == nil || errors.Is(err, store.ErrTenantNotPinned) {
			t.Errorf("a tenant not asked yet, with a context that is over: %v, want the failure of the check", err)
		}
		if g := refusals(); len(g) != 0 {
			t.Errorf("a failed check was counted as a refusal: %v", g)
		}
		allowed, perr := db.PinAllowsTenant(tight, fresh)
		if allowed || perr == nil {
			t.Errorf("PinAllowsTenant with a context that is over: %v, %v; want false and an error", allowed, perr)
		}
	})

	t.Run("a pool cell and a tenant pin are unchanged", func(t *testing.T) {
		pool := openPinned(t, d, store.RoleAdmin, tenant.Pin{}, refused)
		for _, id := range []tenant.ID{a, b, loose} {
			if err := pool.WithTenant(ctx(t), id, noop); err != nil {
				t.Errorf("a pool: %v", err)
			}
		}
	})
}

// TestResolvePin is the store half of T-1592: a tenant pin resolves to the organization of the tenant once, before the pool
// serves; a tenant with no organization stays a tenant pin and behaves as in v0.4.
func TestResolvePin(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := d.NewOrganization(t)
	a := d.SeedOrganizationTenant(t, org, "resolve-a")
	sibling := d.SeedOrganizationTenant(t, org, "resolve-sibling")
	loose := d.SeedTenantBare(t, "resolve-loose")
	other := d.SeedOrganizationTenant(t, d.NewOrganization(t), "resolve-other")

	db := openPinned(t, d, store.RoleAdmin, tenant.PinTo(a), nil)
	if err := db.ResolvePin(ctx(t)); err != nil {
		t.Fatalf("ResolvePin: %v", err)
	}
	if p := db.Pin(); p.Kind() != tenant.PinOrganization || p.Organization() != org {
		t.Fatalf("the resolved pin: kind %v, organization %v; want the organization of the tenant", p.Kind(), p.Organization())
	}
	if err := db.WithTenant(ctx(t), sibling, func(context.Context, store.Tx) error { return nil }); err != nil {
		t.Errorf("a second tenant of the organization after the resolution: %v", err)
	}
	if err := db.WithTenant(ctx(t), other, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
		t.Errorf("a tenant of another organization: %v", err)
	}

	unresolved := openPinned(t, d, store.RoleAdmin, tenant.PinTo(loose), nil)
	if err := unresolved.ResolvePin(ctx(t)); err != nil {
		t.Fatalf("ResolvePin of a tenant with no organization: %v", err)
	}
	if p := unresolved.Pin(); p.Kind() != tenant.PinTenant || p.ID() != loose {
		t.Errorf("a tenant with no organization: kind %v; want the tenant pin of v0.4", p.Kind())
	}
	if err := unresolved.WithTenant(ctx(t), sibling, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
		t.Errorf("an unresolved pin serves nothing else: %v", err)
	}
}

// TestCellOutside is T-1588's count and T-1587's use: CellOutside counts by the kind of the pin.
func TestCellOutside(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := d.NewOrganization(t)
	d.SeedOrganizationTenant(t, org, "outside-own")
	pinned := openPinned(t, d, store.RoleGateway, tenant.PinToOrganization(org), nil)
	if n, err := pinned.CellOutside(ctx(t)); err != nil || n != 0 {
		t.Fatalf("a cell that holds the organization only: %d %v, want 0", n, err)
	}
	d.SeedTenantBare(t, "outside-stranger")
	d.NewOrganization(t)
	if n, err := pinned.CellOutside(ctx(t)); err != nil || n != 2 {
		t.Errorf("a tenant with no organization and another organization: %d %v, want 2", n, err)
	}
	pool := openPinned(t, d, store.RoleGateway, tenant.Pin{}, nil)
	if n, err := pool.CellOutside(ctx(t)); err != nil || n != 0 {
		t.Errorf("a pool cell: %d %v, want 0", n, err)
	}
}
