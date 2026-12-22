package store_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// upgradeCompleter is the method of store.DB under test, by interface so that this file builds before it exists
// (sprint 15.1, part C1).
type upgradeCompleter interface {
	UpgradeCompleted(ctx context.Context, version int) (bool, error)
}

// T-1663: UpgradeCompleted is false before and true after a completion at that version or a later one, for the
// three roles.
func TestUpgradeCompleted(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	dbs := map[store.Role]upgradeCompleter{}
	for _, r := range []store.Role{store.RoleGateway, store.RoleAdmin, store.RoleWorker} {
		c, ok := any(d.Open(t, r)).(upgradeCompleter)
		if !ok {
			t.Fatal("store.DB has no UpgradeCompleted(ctx, version) (bool, error)")
		}
		dbs[r] = c
	}
	var top int
	if err := d.Super(t).QueryRow(ctx(t), `SELECT max(version) FROM pandokos.schema_migration`).Scan(&top); err != nil {
		t.Fatal(err)
	}
	check := func(what string, version int, want bool) {
		t.Helper()
		for role, db := range dbs {
			got, err := db.UpgradeCompleted(ctx(t), version)
			if err != nil || got != want {
				t.Errorf("%s: %v, UpgradeCompleted(%d) = %v, %v; want %v", what, role, version, got, err, want)
			}
		}
	}
	check("before", top, false)
	check("before", 22, false)
	d.CompleteUpgrade(t)
	check("after", top, true)
	check("an earlier version, once a later one is complete", 22, true)
	check("a later version", top+1, false)
}
