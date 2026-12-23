package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestMigration0037 (F-44): on a database at 36, migration 0037 applies with compatible-from 27 and a clean rolling
// lint, and leaves the function a definer that only the administration executes. What it answers is
// cbadmin.TestApplicationConnections.
func TestMigration0037(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 37 {
		t.Fatalf("the binary has %d migrations, want 0037", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 36)
	const facts = `SELECT prosecdef::text || ' ' || proacl::text || ' ' || proconfig::text || ' ' || pg_get_function_result(oid)
		FROM pg_proc WHERE proname = '` + lifecycleFunction + `' AND pronamespace = 'pandokos'::regnamespace`
	var before, after string
	d.SuperQueryRow(t, facts, &before)
	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:37], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 37 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 37`, &row)
	if row != "application_connections:27" {
		t.Errorf("row 37 is %q", row)
	}
	d.SuperQueryRow(t, facts, &after)
	if before == "" || after != before {
		t.Errorf("the function was %q and is %q", before, after)
	}
	var earlier []string
	for _, e := range all[:36] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(37, all[36].CompatibleFrom, all[36].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
