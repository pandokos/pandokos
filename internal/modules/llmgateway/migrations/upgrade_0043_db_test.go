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

// TestUpgrade0043 is the upgrade test of the columns of protection of a usage record: the migration applies alone,
// the gateway may insert the five columns and still read none, and it rolls from the release before.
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
	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:43], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 43 {
		t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
	}
	var insert, read int
	if err := d.Super(t).QueryRow(ctx, `SELECT count(*) FILTER (WHERE has_column_privilege('pandokos_gateway', 'pandokos.usage_record', c, 'INSERT'))::int,
			count(*) FILTER (WHERE has_column_privilege('pandokos_gateway', 'pandokos.usage_record', c, 'SELECT'))::int
		FROM unnest(ARRAY['protection', 'values_protected', 'tokens_restored', 'tokens_not_restored', 'restoration_audited']) AS c`).
		Scan(&insert, &read); err != nil || insert != 5 || read != 0 {
		t.Errorf("the gateway may insert %d and read %d of the five columns, %v", insert, read, err)
	}
	var earlier []string
	for _, m := range all[:42] {
		earlier = append(earlier, m.SQL)
	}
	for _, f := range isolation.LintRollingMigration(43, all[42].CompatibleFrom, all[42].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
