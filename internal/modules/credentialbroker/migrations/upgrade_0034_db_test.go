package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// T-1761, second half: on a database at 33 that holds a client-credentials connection, migration 0034 applies with
// compatible-from 27 and a clean rolling lint; a connection names an application for its type only, has then no
// base address and is not private.
func TestMigration0034(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 34 {
		t.Fatalf("the binary has %d migrations, want 0034", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 33)
	w := &renewingWorld{d: d, tid: d.SeedTenant(t, "up34")}
	kept := w.connection(t, "kept", nil)
	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:34], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 34 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 34`, &row)
	if row != "oauth_applications:27" {
		t.Errorf("row 34 is %q", row)
	}
	var earlier []string
	for _, e := range all[:33] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(34, all[33].CompatibleFrom, all[33].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection WHERE id = $1::uuid AND application_id IS NULL AND base_url IS NOT NULL`, kept); n != 1 {
		t.Error("the connection that existed changed")
	}

	a := newAppWorld(t)
	for what, c := range map[string]struct{ set, constraint string }{
		"no application":   {"application_id = NULL", "connection_application_members"},
		"a base address":   {"base_url = 'https://api.example.test'", "connection_application_members"},
		"the private mark": {"private = true", "connection_application_members"},
	} {
		if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET `+c.set+` WHERE id = $1::uuid`, a.conn)); state != stateCheck || got != c.constraint {
			t.Errorf("%s: %s %s, want %s", what, state, got, c.constraint)
		}
	}
	_, err = a.insert(t, "bearer-with-app", map[string]any{"scheme": "bearer", "token_url": nil, "client_id": nil, "client_auth": nil, "scopes": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET application_id = $1::uuid WHERE name = 'bearer-with-app'`, a.app)); state != stateCheck || got != "connection_application_members" {
		t.Errorf("a bearer connection with an application: %s %s", state, got)
	}
	if state, got := sqlError(a.exec(t, `UPDATE pandokos.connection SET base_url = NULL WHERE name = 'bearer-with-app'`)); state != stateCheck || got != "connection_application_members" {
		t.Errorf("a bearer connection without a base address: %s %s", state, got)
	}
}
