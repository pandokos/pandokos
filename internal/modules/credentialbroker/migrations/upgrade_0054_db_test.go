package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestMigration0054: a started consent of before the migration whose time has passed goes with the next pass of the
// worker's job, called as the worker of the schema before calls it. The function keeps its rights and its result, and the
// file rolls from schema 48.
func TestMigration0054(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 53)
	if _, err := d.Super(t).Exec(ctxOf(t), `INSERT INTO pandokos.kek_version (id, provider, state) VALUES ('local-1111111111111111', 'local', 'active')`); err != nil {
		t.Fatal(err)
	}
	w := newAppWorldOn(t, d)
	w.must(t, consentSQL, w.conn, "past", -1)
	const facts = `SELECT prosecdef::text || ' ' || proacl::text || ' ' || proconfig::text || ' ' || pg_get_function_result(oid)
		FROM pg_proc WHERE proname = 'connection_hygiene' AND pronamespace = 'pandokos'::regnamespace`
	pass := func() {
		t.Helper()
		var revocations, grants int64
		if err := w.commit(t, "worker", tenant.ID{}, []any{&revocations, &grants}, `SELECT t.revocations::bigint, t.grants::bigint FROM pandokos.connection_hygiene() t`); err != nil {
			t.Fatal(err)
		}
	}
	var before, after string
	d.SuperQueryRow(t, facts, &before)
	pass()
	if w.count(t, consents, "true") != 1 {
		t.Fatal("the consent is gone before the migration")
	}
	d.MigrateTo(t, 54)
	d.SuperQueryRow(t, facts, &after)
	if before == "" || after != before {
		t.Errorf("the function was %q and is %q", before, after)
	}
	pass()
	if n := w.count(t, consents, "true"); n != 0 {
		t.Errorf("%d started consents past their time are left", n)
	}

	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	var earlier []string
	for _, e := range all[:53] {
		earlier = append(earlier, e.SQL)
	}
	if all[53].CompatibleFrom != 48 {
		t.Errorf("0054 declares compatible-from %d, want 48", all[53].CompatibleFrom)
	}
	for _, f := range isolation.LintRollingMigration(54, all[53].CompatibleFrom, all[53].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
