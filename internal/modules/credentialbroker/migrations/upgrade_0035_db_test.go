package migrations_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

const (
	lifecycleFunction = "organization_oauth_application_connections"
	statePrivilege    = "42501"
)

// T-1835: on a database at 34 that holds a connection, migration 0035 applies with compatible-from 27 and a clean
// rolling lint; the index, the three columns of a stop with every case of their constraint, the grant of the
// administration role and of no other, and the definer function that only the administration executes.
func TestMigration0035(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 35 {
		t.Fatalf("the binary has %d migrations, want 0035", len(all))
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 34)
	w := &renewingWorld{d: d, tid: d.SeedTenant(t, "up35")}
	conn := w.connection(t, "kept", nil)
	res, err := migrate.Apply(ctxOf(t), d.Connect(t, "owner"), all[:35], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 35 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}
	var row string
	d.SuperQueryRow(t, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 35`, &row)
	if row != "connection_lifecycle:27" {
		t.Errorf("row 35 is %q", row)
	}
	var earlier []string
	for _, e := range all[:34] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(35, all[34].CompatibleFrom, all[34].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
	var index string
	d.SuperQueryRow(t, `SELECT pg_get_indexdef(oid) FROM pg_class WHERE oid = to_regclass('pandokos.connection_call_started_idx')`, &index)
	if index != "CREATE INDEX connection_call_started_idx ON pandokos.connection_call USING btree (tenant_id, started_at, id)" {
		t.Errorf("the index: %s", index)
	}

	set := `UPDATE pandokos.connection SET enabled = $2, stopped_by = $3, stopped_reason = $4, stopped_at = CASE WHEN $5 THEN now() END WHERE id = $1::uuid`
	for what, c := range map[string]struct {
		enabled    bool
		by, reason any
		at, ok     bool
	}{
		"no stop":                    {true, nil, nil, false, true},
		"a stop":                     {false, "platform", "r", true, true},
		"a stop of an organization":  {false, "organization", "r", true, true},
		"a reason of 500 characters": {false, "platform", stringOfLength(500), true, true},
		"a stop on an enabled one":   {true, "platform", "r", true, false},
		"by without the others":      {false, "platform", nil, false, false},
		"reason without the others":  {false, nil, "r", false, false},
		"at without the others":      {false, nil, nil, true, false},
		"without the time":           {false, "platform", "r", false, false},
		"another actor":              {false, "tenant", "r", true, false},
		"an empty reason":            {false, "platform", "", true, false},
		"a reason too long":          {false, "platform", stringOfLength(501), true, false},
	} {
		err := w.exec(t, set, conn, c.enabled, c.by, c.reason, c.at)
		if c.ok {
			if err != nil {
				t.Errorf("%s: %v", what, err)
			}
			continue
		}
		if state, got := sqlError(err); state != stateCheck || got != "connection_stopped" {
			t.Errorf("%s: %q %q, want the check connection_stopped", what, state, got)
		}
	}

	w.must(t, `UPDATE pandokos.connection SET enabled = false WHERE id = $1::uuid`, conn)
	const stop = `UPDATE pandokos.connection SET stopped_by = 'platform', stopped_reason = 'r', stopped_at = now() WHERE id = $1::uuid`
	for role, allowed := range map[string]bool{"admin": true, "gateway": false, "worker": false} {
		_, err := w.as(t, role, w.tid, stop, conn)
		if state, _ := sqlError(err); (err == nil) != allowed || (!allowed && state != statePrivilege) {
			t.Errorf("the role %s writes the stop: %v", role, err)
		}
	}

	var definer bool
	d.SuperQueryRow(t, `SELECT coalesce(bool_and(prosecdef), false) FROM pg_proc WHERE proname = '`+lifecycleFunction+`' AND pronamespace = 'pandokos'::regnamespace`, &definer)
	if !definer {
		t.Errorf("%s is not a definer function", lifecycleFunction)
	}
	var holders string
	d.SuperQueryRow(t, `SELECT coalesce(string_agg(r, ',' ORDER BY r), '') FROM unnest(ARRAY['pandokos_admin','pandokos_gateway','pandokos_worker','public']) r
		WHERE has_function_privilege(r, (SELECT oid FROM pg_proc WHERE proname = '`+lifecycleFunction+`'), 'EXECUTE')`, &holders)
	if holders != "pandokos_admin" {
		t.Errorf("EXECUTE is held by %q", holders)
	}
}

func stringOfLength(n int) string { return strings.Repeat("x", n) }
