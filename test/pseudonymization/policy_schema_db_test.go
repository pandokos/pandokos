package pseudonymization_test

// The tables of the policies (sprint.md §6.2): T-1992 and T-1993.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

var policyTables = []string{"pseudonymization_policy", "pseudonymization_binding"}

// The privileges of the roles, as vaultGrants: the gateway reads and writes nothing.
var policyGrants = map[string]map[string]struct {
	table  string
	update string
	hidden string
}{
	"pseudonymization_policy": {
		"gateway": {table: "S"},
		"admin": {table: "SID", update: "allowed analyse content_lost description exempt_models is_default key_version kinds labels " +
			"ordinary_words patterns scope_required sealed terms unreadable updated_at version"},
		"worker": {table: "SD", hidden: "sealed"},
	},
	"pseudonymization_binding": {
		"gateway": {table: "S"},
		"admin":   {table: "SID", update: "exempt policy_id updated_at"},
		"worker":  {table: "SD"},
	},
}

// seededPolicies are the rows of a tenant that the tests of the schema write with SQL: a default policy with a
// content, a policy that an account is bound to and an account exempted.
type seededPolicies struct {
	tid, main, bound, account, exempt, free string
}

func seedPolicies(t testing.TB, d *dbtest.Database, name string) seededPolicies {
	t.Helper()
	tid := d.SeedTenant(t, name)
	s := seededPolicies{tid: tid.String()}
	s.account = d.SeedServiceAccount(t, tid, "bound")
	s.exempt = d.SeedServiceAccount(t, tid, "exempt")
	s.free = d.SeedServiceAccount(t, tid, "free")
	ctx := ctxFor(t)
	super := d.SharedSuper(t)
	one := func(sql string, args ...any) (id string) {
		if err := super.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
		return id
	}
	s.main = one(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, is_default, kinds, terms, key_version, sealed)
		VALUES ($1::uuid, 'main', true, '{email,name}', 1, 1, decode(repeat('00', 61), 'hex')) RETURNING id::text`, s.tid)
	s.bound = one(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds)
		VALUES ($1::uuid, 'second', '{email}') RETURNING id::text`, s.tid)
	one(`INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, policy_id)
		VALUES ($1::uuid, $2::uuid, $3::uuid) RETURNING service_account_id::text`, s.tid, s.account, s.bound)
	one(`INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, exempt)
		VALUES ($1::uuid, $2::uuid, true) RETURNING service_account_id::text`, s.tid, s.exempt)
	return s
}

// T-1992: migration 0042: each constraint with the write it refuses; forced row-level security; the triggers; the
// grants column by column as each role; the cascade from an account and none from a policy; compatible-from 38.
func TestPolicySchema(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.schema_migration WHERE version = 42`); n != 1 {
		t.Fatalf("migration 42 is not applied")
	}
	s := seedPolicies(t, d, "policy-schema-a")
	other := seedPolicies(t, d, "policy-schema-b")
	ctx := ctxFor(t)
	super := d.SharedSuper(t)

	for _, tbl := range policyTables {
		if n := d.Count(t, `SELECT count(*)::int FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'pandokos' AND c.relname = $1 AND c.relrowsecurity AND c.relforcerowsecurity
			AND EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')`, tbl); n != 1 {
			t.Errorf("%s has no forced row-level security with tenant_isolation", tbl)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pg_trigger WHERE tgrelid = ('pandokos.' || $1)::regclass AND NOT tgisinternal AND tgname LIKE '%tenant_open%'`, tbl); n == 0 {
			t.Errorf("%s has no trigger tenant_open", tbl)
		}
	}
	// One foreign key acts on a deletion: the one to the account.
	var cascades []string
	rows, err := super.Query(ctx, `SELECT conname::text FROM pg_constraint WHERE contype = 'f' AND confdeltype <> 'a'
		AND conrelid IN ('pandokos.pseudonymization_policy'::regclass, 'pandokos.pseudonymization_binding'::regclass)`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cascades = append(cascades, c)
	}
	rows.Close()
	if !slices.Equal(cascades, []string{"pseudonymization_binding_account_fkey"}) {
		t.Errorf("the foreign keys that act on a deletion are %v", cascades)
	}

	const (
		policy  = `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES ($1::uuid, `
		set     = `UPDATE pandokos.pseudonymization_policy SET `
		where   = ` WHERE tenant_id = $1::uuid AND id = $2::uuid`
		binding = `INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, policy_id, exempt) VALUES ($1::uuid, $2::uuid, `
		sealed  = `decode(repeat('00', 61), 'hex')`
	)
	main := []any{s.tid, s.main}
	free := []any{s.tid, s.free}
	for _, c := range []struct {
		constraint, sql string
		args            []any
	}{
		{"pseudonymization_policy_pkey", `INSERT INTO pandokos.pseudonymization_policy (tenant_id, id, name, kinds) VALUES ($1::uuid, $2::uuid, 'x', '{}')`, main},
		{"pseudonymization_policy_tenant_fkey", `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES (pandokos.uuid_v7(), 'x', '{}')`, nil},
		{"pseudonymization_policy_name_key", policy + `'main', '{}')`, []any{s.tid}},
		{"pseudonymization_policy_name_format", policy + `'Main', '{}')`, []any{s.tid}},
		{"pseudonymization_policy_name_format", policy + `'-a', '{}')`, []any{s.tid}},
		{"pseudonymization_policy_name_format", policy + `repeat('a', 64), '{}')`, []any{s.tid}},
		{"pseudonymization_policy_description_length", set + `description = repeat('a', 501)` + where, main},
		{"pseudonymization_policy_kinds_valid", set + `kinds = '{email,other}'` + where, main},
		{"pseudonymization_policy_kinds_valid", set + `kinds = '{text}'` + where, main},
		{"pseudonymization_policy_ordinary_valid", set + `ordinary_words = 'never'` + where, main},
		{"pseudonymization_policy_labels_valid", set + `labels = 'fr'` + where, main},
		{"pseudonymization_policy_unreadable_valid", set + `unreadable = 'analyse'` + where, main},
		{"pseudonymization_policy_models_count", set + `exempt_models = array_fill('p/m'::text, ARRAY[51])` + where, main},
		{"pseudonymization_policy_counts", set + `patterns = 21` + where, main},
		{"pseudonymization_policy_counts", set + `terms = 2001` + where, main},
		{"pseudonymization_policy_counts", set + `allowed = 201` + where, main},
		{"pseudonymization_policy_counts", set + `patterns = -1` + where, main},
		{"pseudonymization_policy_sealed_whole", set + `key_version = NULL` + where, main},
		{"pseudonymization_policy_sealed_whole", set + `sealed = NULL, terms = 0` + where, main},
		{"pseudonymization_policy_sealed_length", set + `sealed = decode(repeat('00', 29), 'hex')` + where, main},
		{"pseudonymization_policy_sealed_length", set + `sealed = decode(repeat('00', 786433), 'hex')` + where, main},
		{"pseudonymization_policy_key_version_positive", set + `key_version = 0` + where, main},
		{"pseudonymization_policy_lost", set + `content_lost = true` + where, main},
		{"pseudonymization_policy_content", set + `sealed = NULL, key_version = NULL` + where, main},
		{"pseudonymization_policy_default", `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, is_default, kinds) VALUES ($1::uuid, 'x', true, '{}')`, []any{s.tid}},

		{"pseudonymization_binding_pkey", binding + `NULL, true)`, []any{s.tid, s.exempt}},
		{"pseudonymization_binding_tenant_fkey", `INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, exempt) VALUES (pandokos.uuid_v7(), $1::uuid, true)`, []any{s.free}},
		{"pseudonymization_binding_account_fkey", binding + `NULL, true)`, []any{s.tid, other.free}},
		{"pseudonymization_binding_policy_fkey", binding + `$3::uuid, false)`, []any{s.tid, s.free, other.main}},
		{"pseudonymization_binding_policy_fkey", `DELETE FROM pandokos.pseudonymization_policy` + where, []any{s.tid, s.bound}},
		{"pseudonymization_binding_one", binding + `NULL, false)`, free},
		{"pseudonymization_binding_one", binding + `$3::uuid, true)`, []any{s.tid, s.free, s.main}},

		// The trigger names no constraint.
		{"", set + `name = 'renamed'` + where, main},
		{"", set + `id = pandokos.uuid_v7()` + where, main},
		{"", set + `version = version - 1` + where, main},
	} {
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, c.sql, c.args...)
		_ = tx.Rollback(ctx)
		state, got := sqlError(err)
		if state == "" || got != c.constraint || c.constraint == "" && state != "23514" {
			t.Errorf("the write against %q gave SQLSTATE %q of %q", c.constraint, state, got)
		}
	}
	// The limits themselves are taken, and a version may grow.
	for _, sql := range []string{
		`description = repeat('a', 500)`, `exempt_models = array_fill('p/m'::text, ARRAY[50])`, `patterns = 20, terms = 2000, allowed = 200`,
		`sealed = decode(repeat('00', 30), 'hex')`, `sealed = decode(repeat('00', 786432), 'hex')`,
		`kinds = '{email,phone,tax_code,iban,card,vat,name,address}'`, `version = version + 1`,
		`sealed = NULL, key_version = NULL, content_lost = true`,
	} {
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `UPDATE pandokos.pseudonymization_policy SET `+sql+` WHERE tenant_id = $1::uuid AND id = $2::uuid`, main...)
		_ = tx.Rollback(ctx)
		if err != nil {
			state, got := sqlError(err)
			t.Errorf("%q is refused: SQLSTATE %q of %q", sql, state, got)
		}
	}

	// The grants, column by column.
	for _, tbl := range policyTables {
		for _, role := range []string{"gateway", "admin", "worker"} {
			want := policyGrants[tbl][role]
			r, err := super.Query(ctx, `SELECT a.attname,
					has_column_privilege('pandokos_' || $1, c.oid, a.attnum, 'SELECT'), has_column_privilege('pandokos_' || $1, c.oid, a.attnum, 'INSERT'),
					has_column_privilege('pandokos_' || $1, c.oid, a.attnum, 'UPDATE'), has_table_privilege('pandokos_' || $1, c.oid, 'DELETE')
				FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
				WHERE c.oid = ('pandokos.' || $2)::regclass ORDER BY a.attname`, role, tbl)
			if err != nil {
				t.Fatal(err)
			}
			var update []string
			for r.Next() {
				var col string
				var sel, ins, upd, del bool
				if err := r.Scan(&col, &sel, &ins, &upd, &del); err != nil {
					t.Fatal(err)
				}
				if wantSel := strings.Contains(want.table, "S") && col != want.hidden; sel != wantSel {
					t.Errorf("%s may select %s.%s: %v, want %v", role, tbl, col, sel, wantSel)
				}
				if ins != strings.Contains(want.table, "I") || del != strings.Contains(want.table, "D") {
					t.Errorf("%s on %s.%s: insert %v, delete %v, want %q", role, tbl, col, ins, del, want.table)
				}
				if upd {
					update = append(update, col)
				}
			}
			r.Close()
			if wantUpdate := strings.Fields(want.update); !slices.Equal(update, wantUpdate) {
				t.Errorf("%s may update %v of %s, want %v", role, update, tbl, wantUpdate)
			}
		}
	}

	as := func(role, sql string) error {
		conn := d.Connect(t, role)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, s.tid); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, sql)
		return err
	}
	if state, _ := sqlError(as("worker", `SELECT sealed FROM pandokos.pseudonymization_policy`)); state != "42501" {
		t.Errorf("the worker reads sealed: SQLSTATE %q", state)
	}
	for _, tbl := range policyTables {
		for _, sql := range []string{`INSERT INTO pandokos.` + tbl + ` (tenant_id) VALUES (NULL)`,
			`UPDATE pandokos.` + tbl + ` SET updated_at = now()`, `DELETE FROM pandokos.` + tbl} {
			if state, _ := sqlError(as("gateway", sql)); state != "42501" {
				t.Errorf("the gateway may run %q: SQLSTATE %q", sql, state)
			}
		}
	}
	if err := as("worker", `DELETE FROM pandokos.pseudonymization_binding`); err != nil {
		t.Errorf("the worker cannot delete bindings: %v", err)
	}

	// An account takes its binding with it.
	if _, err := super.Exec(ctx, `DELETE FROM pandokos.service_account WHERE tenant_id = $1::uuid AND id = $2::uuid`, s.tid, s.account); err != nil {
		t.Fatalf("delete an account that has a binding: %v", err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_binding WHERE tenant_id = $1::uuid`, s.tid); n != 1 {
		t.Errorf("%d bindings are left, want the exemption alone", n)
	}
}

// policyUpgradeVault is every row of the vault as a digest for each table: what an upgrade must leave as it was.
func policyUpgradeVault(t testing.TB, d *dbtest.Database) string {
	t.Helper()
	var all strings.Builder
	for _, tbl := range vaultTables {
		var digest string
		if err := d.SharedSuper(t).QueryRow(ctxFor(t), `SELECT COALESCE(md5(string_agg(x::text, E'\n' ORDER BY x::text)), '') FROM pandokos.`+tbl+` x`).Scan(&digest); err != nil {
			t.Fatal(err)
		}
		all.WriteString(tbl + "=" + digest + "\n")
	}
	return all.String()
}

// T-1993, the migration: from the schema of the previous release and from schema 41 with a vault, 0042 applies,
// the file rolls, and the vault is as it was.
func TestPolicyUpgrade(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 42 || all[41].Version != 42 {
		t.Fatalf("there are %d migrations", len(all))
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

	for _, from := range []struct {
		name    string
		version int
		applied int
	}{{"previous release", 38, 4}, {"schema 41 with a vault", 41, 1}} {
		t.Run(from.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			d := dbtest.New(t)
			d.MigrateTo(t, from.version)
			tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up41-tenant")
			before := ""
			if from.version == 41 {
				seedVault(t, d, tn.String())
				before = policyUpgradeVault(t, d)
			}
			res, err := migrate.Apply(ctx, d.Connect(t, "owner"), all[:42], "v-test")
			if err != nil || len(res.Applied) != from.applied || res.Version != 42 {
				t.Fatalf("applied %d migrations, version %d, err %v", len(res.Applied), res.Version, err)
			}
			if before != "" && policyUpgradeVault(t, d) != before {
				t.Error("the upgrade changed the vault")
			}
			for _, tbl := range policyTables {
				if n := d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl); n != 0 {
					t.Errorf("%s holds %d rows after the upgrade", tbl, n)
				}
			}
		})
	}
}

// T-1993, the gate: until the upgrade is complete the four operations that write are 409 upgrade_pending and write
// nothing, and the five that read answer. After it the writes are taken.
func TestPolicyGateOfTheUpgrade(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	sa := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", w.owner, obj{"name": "program"}, nil)
	var account struct{ ID string }
	if sa.Status != http.StatusCreated {
		t.Fatalf("create an account: %d %q", sa.Status, sa.Problem())
	}
	sa.JSON(t, &account)
	writes := []struct {
		name, method, sub string
		body              any
	}{
		{"putPolicy", "PUT", "/policies/main", obj{"default": true, "kinds": []string{"email", "person", "address"}}},
		{"setAccountPolicy", "PUT", "/accounts/" + account.ID, obj{"exempt": true}},
		{"clearAccountPolicy", "DELETE", "/accounts/" + account.ID, nil},
		{"deletePolicy", "DELETE", "/policies/main", nil},
	}
	for _, op := range writes {
		refused(t, op.name+" before the completion", w.send(t, op.method, op.sub, op.body), http.StatusConflict, "upgrade_pending")
	}
	for name, sub := range map[string]string{"listPolicies": "/policies", "listPolicyBindings": "/bindings", "getAccountPolicy": "/accounts/" + account.ID} {
		if r := w.send(t, "GET", sub, nil); r.Status != http.StatusOK {
			t.Errorf("%s before the completion: %d %q", name, r.Status, r.Problem())
		}
	}
	for name, sub := range map[string]string{"getPolicy": "/policies/main", "getPolicyContent": "/policies/main/content"} {
		refused(t, name+" before the completion", w.send(t, "GET", sub, nil), http.StatusNotFound, "not_found")
	}
	if t.Failed() {
		t.FailNow()
	}
	for _, tbl := range policyTables {
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE tenant_id = $1::uuid`, w.tid); n != 0 {
			t.Errorf("%s holds %d rows written before the completion", tbl, n)
		}
	}
	d.CompleteUpgrade(t)
	for _, op := range writes {
		if r := w.send(t, op.method, op.sub, op.body); r.Status >= 300 {
			t.Errorf("%s after the completion: %d %q", op.name, r.Status, r.Problem())
		}
	}
}
