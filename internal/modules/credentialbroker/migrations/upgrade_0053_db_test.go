package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestMigration0053: on a database at 52 with queued revocations, one of them taken, migration 0053 applies with
// compatible-from 48 and a clean rolling lint, and leaves the function its signature, its rights and its settings. The
// take then gives an organization two rows in flight, the one of before counted, through whatever tenants; the rows of
// another organization are given all the same, and a row whose lease ended is no longer in flight.
func TestMigration0053(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 53 {
		t.Fatalf("the binary has %d migrations, want 0053", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 52)
	if _, err := d.Super(t).Exec(ctxOf(t), `INSERT INTO pandokos.kek_version (id, provider, state) VALUES ('local-1111111111111111', 'local', 'active')`); err != nil {
		t.Fatal(err)
	}
	w := newAppWorldOn(t, d)
	tenants := []tenant.ID{w.tid}
	for _, name := range []string{"apps-c", "apps-d", "apps-e"} {
		tenants = append(tenants, d.SeedOrganizationTenant(t, w.org, name))
	}
	for _, tid := range tenants {
		w.must(t, revocationSQL, tid.String(), w.conn, w.app)
	}
	take := func() (tid string) {
		t.Helper()
		if err := w.commit(t, "gateway", tenant.ID{}, []any{&tid}, `SELECT COALESCE((SELECT r.tenant_id::text FROM pandokos.connection_revocation_take() r), '')`); err != nil {
			t.Fatal(err)
		}
		return tid
	}
	const facts = `SELECT prosecdef::text || ' ' || proacl::text || ' ' || proconfig::text || ' ' || pg_get_function_result(oid)
		FROM pg_proc WHERE proname = 'connection_revocation_take' AND pronamespace = 'pandokos'::regnamespace`
	var before, after, row string
	d.SuperQueryRow(t, facts, &before)
	if take() == "" {
		t.Fatal("nothing is taken at 52")
	}

	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:53], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 53 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 53`, &row)
	if row != "revocations_by_organization:48" {
		t.Errorf("row 53 is %q", row)
	}
	d.SuperQueryRow(t, facts, &after)
	if before == "" || after != before {
		t.Errorf("the function was %q and is %q", before, after)
	}

	if take() == "" {
		t.Error("the second row of the organization is not taken")
	}
	if got := take(); got != "" {
		t.Errorf("a third row of the organization is taken, of tenant %s", got)
	}
	w.must(t, revocationSQL, w.other.String(), w.conn, w.otherApp)
	if got := take(); got != w.other.String() {
		t.Errorf("the row of another organization: %q is taken, want one of tenant %s", got, w.other)
	}
	w.must(t, `UPDATE `+revocations+` SET lease_until = now() - interval '1 second' WHERE id = (SELECT id FROM `+revocations+`
		WHERE lease_until IS NOT NULL AND application_id = $1::uuid LIMIT 1)`, w.app)
	if take() == "" || take() != "" {
		t.Error("after the end of a lease, one row of the organization can be taken")
	}
	w.must(t, `UPDATE `+revocations+` SET lease_until = NULL`)
	w.must(t, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = ANY(SELECT DISTINCT tenant_id FROM `+revocations+`)`)
	if got := take(); got != "" {
		t.Errorf("a row of the suspended tenant %s is taken", got)
	}

	var earlier []string
	for _, e := range all[:52] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(53, all[52].CompatibleFrom, all[52].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
