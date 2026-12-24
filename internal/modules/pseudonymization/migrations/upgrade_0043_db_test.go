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

// TestUpgrade0043 is T-2061: the migration of the gateway's protection applies alone on the schema of the
// release before, roll from it, and what that release writes and reads, a policy and a usage record with no new
// column, is taken as before.
func TestUpgrade0043(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 43 {
		t.Fatalf("there are %d migrations, want 0043", len(all))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	d := dbtest.New(t)
	d.MigrateTo(t, 42)
	tenant := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up43-tenant")
	super := d.Super(t)
	policy := func(name string) {
		t.Helper()
		if _, err := super.Exec(ctx, `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES ($1::uuid, $2, '{email}')`,
			tenant.String(), name); err != nil {
			t.Fatalf("the insert of a policy of the release before: %v", err)
		}
	}
	policy("before")
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:43], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 43 {
		t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
	}
	policy("after")
	var n int
	if err := super.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.pseudonymization_policy
		WHERE "analyse" = 'all' AND NOT scope_required`).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d policies have the defaults, %v", n, err)
	}
	if err := super.QueryRow(ctx, `SELECT count(*)::int FROM information_schema.columns WHERE table_schema = 'pandokos'
		AND table_name = 'usage_record' AND is_nullable = 'YES' AND column_default IS NULL AND column_name = ANY($1)`,
		[]string{"protection", "values_protected", "tokens_restored", "tokens_not_restored", "restoration_audited"}).Scan(&n); err != nil || n != 5 {
		t.Errorf("%d of the five columns of the usage record are nullable with no default, %v", n, err)
	}
	for _, k := range []int{39, 42} { // the columns of the usage record (0040) and the gateway's part (0043)
		var earlier []string
		for _, m := range all[:k] {
			earlier = append(earlier, m.SQL)
		}
		if from := all[k].CompatibleFrom; from > 38 {
			t.Errorf("%04d declares compatible-from %d, which the release before does not reach", k+1, from)
		}
		for _, f := range isolation.LintRollingMigration(k+1, all[k].CompatibleFrom, all[k].SQL, earlier) {
			t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
		}
	}
}
