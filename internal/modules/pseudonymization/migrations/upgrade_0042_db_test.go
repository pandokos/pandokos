package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0042 is the upgrade part of T-1993 for the tables: migration 0042 applies alone on the schema of the
// one before it, with a tenant already there, and the file rolls from the previous release.
func TestUpgrade0042(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	d := dbtest.New(t)
	d.MigrateTo(t, 41)
	d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up41-tenant")
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:42], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 42 {
		t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
	}

	var earlier []string
	for _, m := range all[:41] {
		earlier = append(earlier, m.SQL)
	}
	if k := all[41].CompatibleFrom; k != 38 {
		t.Errorf("0042 declares compatible-from %d, want 38", k)
	}
	for _, f := range isolation.LintRollingMigration(42, all[41].CompatibleFrom, all[41].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
