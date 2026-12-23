package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestMigration0038: on a database at 37 that holds the record of a call, migration 0038 applies with compatible-from
// 27 and a clean rolling lint, keeps the record and admits PROPFIND and REPORT, which were refused; no other method.
func TestMigration0038(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 38 {
		t.Fatalf("the binary has %d migrations, want 0038", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 37)
	tid, super := d.SeedTenant(t, "up38-tenant"), d.Super(t)
	record := func(method string) error {
		_, err := super.Exec(ctxOf(t), `INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id,
			actor_name, key_id, method) VALUES ($1::uuid, repeat('0a', 16), pandokos.uuid_v7(), 'crm', 'account', 'caller', 'key', $2)`, tid.String(), method)
		return err
	}
	refused := func(when, method string) {
		t.Helper()
		if _, constraint := sqlError(record(method)); constraint != "connection_call_method_valid" {
			t.Errorf("%s: %s was not refused by connection_call_method_valid but by %q", when, method, constraint)
		}
	}
	if err := record("GET"); err != nil {
		t.Fatal(err)
	}
	refused("before", "PROPFIND")
	refused("before", "REPORT")

	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:38], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 38 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 38`, &row)
	if row != "connection_call_methods:27" {
		t.Errorf("row 38 is %q", row)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.connection_call WHERE method = 'GET'`); n != 1 {
		t.Errorf("%d records from before, want 1", n)
	}
	for _, method := range []string{"GET", "PROPFIND", "REPORT"} {
		if err := record(method); err != nil {
			t.Errorf("after: %s: %v", method, err)
		}
	}
	for _, method := range []string{"TRACE", "PROPPATCH", "MKCALENDAR", "report"} {
		refused("after", method)
	}
	var earlier []string
	for _, e := range all[:37] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(38, all[37].CompatibleFrom, all[37].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
