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

// TestUpgrade0044: the migration of the text export applies alone, rolls from the release before, and the
// settings that release writes, with no new column, are taken with the export off.
func TestUpgrade0044(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 44 {
		t.Fatalf("there are %d migrations, want 0044", len(all))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	d := dbtest.New(t)
	d.MigrateTo(t, 43)
	org := dbtest.NewOrganization(t, d)
	before := d.SeedOrganizationTenant(t, org, "up44-before")
	after := d.SeedOrganizationTenant(t, org, "up44-after")
	super := d.Super(t)
	settings := func(tenant string) {
		t.Helper()
		if _, err := super.Exec(ctx, `INSERT INTO pandokos.pseudonymization_settings (tenant_id) VALUES ($1::uuid)`, tenant); err != nil {
			t.Fatalf("the insert of settings of the release before: %v", err)
		}
	}
	settings(before.String())
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:44], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 44 {
		t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
	}
	settings(after.String())
	var n int
	if err := super.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.pseudonymization_settings
		WHERE NOT export_enabled AND export_endpoint IS NULL AND export_headers IS NULL`).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d rows of settings have the export off, %v", n, err)
	}
	var earlier []string
	for _, m := range all[:43] {
		earlier = append(earlier, m.SQL)
	}
	if from := all[43].CompatibleFrom; from > 38 {
		t.Errorf("0044 declares compatible-from %d, which the release before does not reach", from)
	}
	for _, f := range isolation.LintRollingMigration(44, all[43].CompatibleFrom, all[43].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
