package pseudonymization_test

// The tables of the module (design 5.2): T-1928 and T-1929.

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
)

// sqlError returns the SQLSTATE and the constraint of a database error, empty for none. By method and by name, so
// that the test does not import the driver.
func sqlError(err error) (state, constraint string) {
	var pe interface {
		error
		SQLState() string
	}
	if errors.As(err, &pe) {
		return pe.SQLState(), reflect.ValueOf(pe).Elem().FieldByName("ConstraintName").String()
	}
	return "", ""
}

// The privileges of the three roles: S select, I insert, D delete on the table; the columns that UPDATE
// covers; the columns that SELECT leaves out.
var vaultGrants = map[string]map[string]struct {
	table  string
	update string
	hidden string
}{
	"pseudonymization_settings": {
		"gateway": {table: "SI", update: "scopes updated_at"},
		// the headers of the text export are written by the administration, which does not read them back
		"admin": {table: "SI", update: "country default_restore default_similar_words export_enabled export_endpoint export_headers " +
			"export_headers_key_version language name_key_version scopes unused_retention_days updated_at", hidden: "export_headers"},
		// the worker reads the defaults and the retention, nothing of the text export
		"worker": {table: "SD", hidden: "country export_enabled export_endpoint export_headers export_headers_key_version language updated_at"},
	},
	"pseudonymization_scope": {
		"gateway": {table: "SI", update: "entries name name_lookup people version"},
		"admin":   {table: "SID", update: "entries erased_at name name_lookup people restore retired_into similar_words version"},
		"worker":  {table: "SD", update: "entries version"},
	},
	"pseudonymization_counter": {
		"gateway": {table: "SI", update: "last"},
		"admin":   {table: "SI", update: "last"},
		"worker":  {table: "SD"},
	},
	"pseudonymization_entry": {
		"gateway": {table: "SID", update: "alias_of last_used_on"},
		"admin":   {table: "SID", update: "alias_of last_used_on role"},
		"worker":  {table: "SD", update: "last_used_on", hidden: "sealed"},
	},
	"pseudonymization_person": {
		"gateway": {table: "S"},
		"admin":   {table: "SID", update: "active"},
		"worker":  {table: "SD"},
	},
	"pseudonymization_person_entry": {
		"gateway": {table: "S"},
		"admin":   {table: "SID", update: "form position"},
		"worker":  {table: "SD", update: "form position"},
	},
}

// T-1928: migrations 0039 and 0041: each constraint with the write it refuses; forced row-level security; the
// triggers; the grants column by column as each role; no foreign key cascades. Every
// migration of the module, with the schema version it declares itself compatible from.
func TestSchema(t *testing.T) {
	t.Parallel()
	compatibleFrom := map[string]string{
		"0041_pseudonymization.sql":          "38",
		"0042_pseudonymization_policies.sql": "38",
		"0043_pseudonymization_gateway.sql":  "38",
		"0044_pseudonymization_export.sql":   "38",
		"0055_restoration_tokens.sql":        "48",
		"0056_recognition_kinds.sql":         "56",
		"0057_no_data_of_0x.sql":             "57",
	}
	var files []string
	for _, m := range composition.Declared() {
		if m.Name() == moduleName && m.Migrations() != nil {
			entries, err := fs.ReadDir(m.Migrations(), ".")
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if !strings.HasSuffix(e.Name(), ".sql") {
					continue
				}
				files = append(files, e.Name())
				b, err := fs.ReadFile(m.Migrations(), e.Name())
				if err != nil {
					t.Fatal(err)
				}
				if want := "-- pandokos:compatible-from " + compatibleFrom[e.Name()]; !slices.Contains(strings.Split(string(b), "\n"), want) {
					t.Errorf("%s does not declare %q", e.Name(), want)
				}
			}
		}
	}
	if !slices.Equal(files, slices.Sorted(maps.Keys(compatibleFrom))) {
		t.Fatalf("the module's migrations are %v", files)
	}
	d := newDB(t)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.schema_migration WHERE version IN (39, 41)`); n != 2 {
		t.Fatalf("%d of the migrations 39 and 41 are applied", n)
	}
	tid := d.SeedTenant(t, "schema-a").String()
	s := seedVault(t, d, tid)
	ctx := ctxFor(t)
	super := d.SharedSuper(t)

	for _, tbl := range vaultTables {
		if n := d.Count(t, `SELECT count(*)::int FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'pandokos' AND c.relname = $1 AND c.relrowsecurity AND c.relforcerowsecurity
			AND EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')`, tbl); n != 1 {
			t.Errorf("%s has no forced row-level security with tenant_isolation", tbl)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pg_trigger WHERE tgrelid = ('pandokos.' || $1)::regclass AND NOT tgisinternal AND tgname LIKE '%tenant_open%'`, tbl); n == 0 {
			t.Errorf("%s has no trigger tenant_open", tbl)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pg_constraint WHERE conrelid = ('pandokos.' || $1)::regclass AND contype = 'f' AND confdeltype <> 'a'`, tbl); n != 0 {
			t.Errorf("%s has %d foreign keys that act on a deletion", tbl, n)
		}
	}

	const (
		scope   = `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, name_lookup, restore, similar_words, retired_into, entries, people) VALUES ($1::uuid, `
		entry   = `INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, label, number, role, as_number, part, alias_of, lookup, key_version, sealed) VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, `
		sealed  = `decode(repeat('00', 61), 'hex'))`
		other   = `decode(md5('other'), 'hex'), 1, ` + sealed
		who     = `INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number) VALUES ($1::uuid, $2::uuid, `
		counter = `INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last) VALUES ($1::uuid, $2::uuid, `
		setting = `UPDATE pandokos.pseudonymization_settings SET `
	)
	sc := []any{tid}
	in := []any{tid, s.scope}
	for _, c := range []struct {
		constraint, sql string
		args            []any
	}{
		{"pseudonymization_settings_restore_valid", setting + `default_restore = 'other' WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_similar_normalized", setting + `default_restore = 'exact', default_similar_words = true WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_retention_range", setting + `unused_retention_days = 3651 WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_scopes_range", setting + `scopes = 1000001 WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_name_key_version_positive", setting + `name_key_version = 0 WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_language_format", setting + `language = 'IT' WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_settings_country_format", setting + `country = 'it' WHERE tenant_id = $1::uuid`, sc},
		{"pseudonymization_scope_name_key", scope + `'contact-1', NULL, 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_lookup_key", scope + `NULL, decode(md5('erased'), 'hex'), 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_one", scope + `'x', decode(md5('x'), 'hex'), 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_one", scope + `NULL, NULL, 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_format", scope + `'a b', NULL, 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_format", scope + `'a@b', NULL, 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_name_lookup_length", scope + `NULL, decode('00', 'hex'), 'normalized', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_restore_valid", scope + `'x', NULL, 'other', false, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_similar_normalized", scope + `'x', NULL, 'exact', true, NULL, 0, 0)`, sc},
		{"pseudonymization_scope_retired_fkey", scope + `'x', NULL, 'normalized', false, pandokos.uuid_v7(), 0, 0)`, sc},
		{"pseudonymization_scope_counts", scope + `'x', NULL, 'normalized', false, NULL, 11001, 0)`, sc},
		{"pseudonymization_scope_counts", scope + `'x', NULL, 'normalized', false, NULL, 0, 1001)`, sc},
		{"pseudonymization_counter_series_format", counter + `'other:x', 1)`, in},
		{"pseudonymization_counter_last_range", counter + `'email', 0)`, in},
		{"pseudonymization_counter_last_range", counter + `'email', 1000000)`, in},
		{"pseudonymization_entry_lookup_key", entry + `'name', '', 9, 'given', false, false, NULL, decode(md5('1'), 'hex'), 1, ` + sealed, in},
		{"pseudonymization_entry_number_key", entry + `'name', '', 1, 'given', false, false, NULL, ` + other, in},
		{"pseudonymization_entry_kind_valid", entry + `'word', '', 9, NULL, false, false, NULL, ` + other, in},
		{"pseudonymization_entry_label", entry + `'other', '', 9, NULL, false, false, NULL, ` + other, in},
		{"pseudonymization_entry_label", entry + `'email', 'ABC', 9, NULL, false, false, NULL, ` + other, in},
		{"pseudonymization_entry_number_range", entry + `'email', '', 1000000, NULL, false, false, NULL, ` + other, in},
		{"pseudonymization_entry_role", entry + `'name', '', 9, NULL, false, false, NULL, ` + other, in},
		{"pseudonymization_entry_role", entry + `'email', '', 9, 'given', false, false, NULL, ` + other, in},
		{"pseudonymization_entry_alias_name", entry + `'email', '', 9, NULL, false, false, (SELECT id FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid LIMIT 1), ` + other, in},
		{"pseudonymization_entry_marks", entry + `'name', '', 9, 'given', true, false, NULL, ` + other, in},
		{"pseudonymization_entry_lookup_length", entry + `'email', '', 9, NULL, false, false, NULL, decode('00', 'hex'), 1, ` + sealed, in},
		{"pseudonymization_entry_key_version_positive", entry + `'email', '', 9, NULL, false, false, NULL, decode(md5('other'), 'hex'), 0, ` + sealed, in},
		{"pseudonymization_entry_sealed_length", entry + `'email', '', 9, NULL, false, false, NULL, decode(md5('other'), 'hex'), 1, decode(repeat('00', 29), 'hex'))`, in},
		{"pseudonymization_entry_sealed_length", entry + `'email', '', 9, NULL, false, false, NULL, decode(md5('other'), 'hex'), 1, decode(repeat('00', 641), 'hex'))`, in},
		{"pseudonymization_person_external_key", who + `'person-1', 9)`, in},
		{"pseudonymization_person_number_key", who + `'person-2', 4)`, in},
		{"pseudonymization_person_external_format", who + `'a@b', 9)`, in},
		{"pseudonymization_person_number_range", who + `'person-2', 0)`, in},
		{"pseudonymization_person_entry_form_range", `INSERT INTO pandokos.pseudonymization_person_entry VALUES ($1::uuid, $2::uuid, 17, 0, $3::uuid)`, []any{tid, s.who, s.given}},
		{"pseudonymization_person_entry_position_range", `INSERT INTO pandokos.pseudonymization_person_entry VALUES ($1::uuid, $2::uuid, 2, 256, $3::uuid)`, []any{tid, s.who, s.given}},
		{"pseudonymization_person_entry_entry_fkey", `DELETE FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND id = $2::uuid`, []any{tid, s.family}},
		{"pseudonymization_entry_alias_fkey", `DELETE FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND id = $2::uuid`, []any{tid, s.given}},
		{"", `UPDATE pandokos.pseudonymization_counter SET last = last - 1 WHERE tenant_id = $1::uuid AND scope_id = $2::uuid AND series = 'name'`, in},
		{"", `UPDATE pandokos.pseudonymization_scope SET id = pandokos.uuid_v7() WHERE tenant_id = $1::uuid AND id = $2::uuid`, []any{tid, s.erased}},
		{"", `UPDATE pandokos.pseudonymization_scope SET restore = 'exact' WHERE tenant_id = $1::uuid AND id = $2::uuid`, in},
	} {
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, c.sql, c.args...)
		_ = tx.Rollback(ctx)
		state, got := sqlError(err)
		// Two constraints of the person's keys can both be broken by one row; which speaks is not asserted then.
		if state == "" || (c.constraint != "" && got != c.constraint && (c.constraint != "pseudonymization_entry_alias_fkey" || got != "pseudonymization_person_entry_entry_fkey")) {
			t.Errorf("the write against %q gave SQLSTATE %q of %q", c.constraint, state, got)
		}
	}
	// A scope with no entry and no person takes another restore mode.
	if _, err := super.Exec(ctx, `UPDATE pandokos.pseudonymization_scope SET restore = 'exact' WHERE tenant_id = $1::uuid AND id = $2::uuid`, tid, s.retired); err != nil {
		t.Errorf("restore of an empty scope: %v", err)
	}

	// The grants, column by column.
	for _, tbl := range vaultTables {
		for _, role := range []string{"gateway", "admin", "worker"} {
			want := vaultGrants[tbl][role]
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
				if wantSel := strings.Contains(want.table, "S") && !slices.Contains(strings.Fields(want.hidden), col); sel != wantSel {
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
	// As each role: the worker cannot read a sealed value, and locks an entry and a scope.
	as := func(role, sql string) error {
		conn := d.Connect(t, role)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tid); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, sql)
		return err
	}
	if state, _ := sqlError(as("worker", `SELECT sealed FROM pandokos.pseudonymization_entry`)); state != "42501" {
		t.Errorf("the worker reads sealed: SQLSTATE %q", state)
	}
	for role, sql := range map[string]string{
		"worker": `SELECT id FROM pandokos.pseudonymization_entry ORDER BY id FOR UPDATE`,
		"admin":  `SELECT id FROM pandokos.pseudonymization_entry ORDER BY id FOR UPDATE`,
	} {
		if err := as(role, sql); err != nil {
			t.Errorf("%s: %q: %v", role, sql, err)
		}
		if err := as(role, `SELECT id FROM pandokos.pseudonymization_scope FOR UPDATE`); err != nil {
			t.Errorf("%s cannot lock a scope: %v", role, err)
		}
	}
	// Of entries the gateway deletes those of token-shaped input alone, which TestGatewayRoleIsolation holds.
	for _, tbl := range vaultTables {
		if tbl == "pseudonymization_entry" {
			continue
		}
		if state, _ := sqlError(as("gateway", `DELETE FROM pandokos.`+tbl)); state != "42501" {
			t.Errorf("the gateway deletes from %s: SQLSTATE %q", tbl, state)
		}
	}
}

// operationCalls are the twelve operations, each with a body that is of its schema.
func operationCalls(scope string) []struct {
	name, method, sub string
	body              any
} {
	texts := []obj{{"text": "Ciao."}}
	return []struct {
		name, method, sub string
		body              any
	}{
		{"protectTexts", "POST", "/protect", obj{"scope": scope, "texts": texts}},
		{"restoreTexts", "POST", "/restore", obj{"scope": scope, "texts": []string{"<NAME_1>"}}},
		{"checkTexts", "POST", "/check", obj{"scope": scope, "texts": []string{"<NAME_1>"}}},
		{"registerPeople", "POST", "/people/register", obj{"scope": scope, "people": []obj{person("person-1", "Mario Rossi")}}},
		{"removePeople", "POST", "/people/remove", obj{"scope": scope, "people": []string{"person-1"}}},
		{"eraseValues", "POST", "/erase", obj{"scope": scope, "all": true}},
		{"retireScope", "POST", "/scopes/retire", obj{"scope": scope, "into": scope + "-next"}},
		{"configureScope", "POST", "/scopes/configure", obj{"scope": scope, "similar_words": false}},
		{"describeScope", "POST", "/scopes/describe", obj{"scope": scope}},
		{"listScopes", "GET", "/scopes", nil},
		{"getPseudonymizationSettings", "GET", "/settings", nil},
		{"updatePseudonymizationSettings", "PATCH", "/settings", obj{"default_similar_words": false}},
		{"exportVaultValues", "POST", "/values/export", obj{"scopes": []string{scope}}},
	}
}

// T-1929: before the upgrade is complete every operation is 409 upgrade_pending and writes nothing; after it the
// module works. A custom role that has the built-in role's name survives the migration, and no new one is made.
// The report of such a role by "upgrade status" and the upgrade from the previous release are test/upgrade's.
func TestGateOfTheUpgrade(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	for _, op := range operationCalls("contact-1") {
		refused(t, op.name+" before the completion", w.send(t, op.method, op.sub, op.body), http.StatusConflict, "upgrade_pending")
	}
	// An organization's destination has no gate before the export's: a tenant's settings are behind an earlier one too.
	refused(t, "an organization's text export before the completion", w.api.TenantsOrganization(t).Do(t, http.MethodPut,
		"/pseudonymization/export", obj{"endpoint": organizationAt}, nil), http.StatusConflict, "upgrade_pending")
	if t.Failed() {
		t.FailNow()
	}
	for tbl, n := range rows(t, d, w.tid) {
		if n != 0 {
			t.Errorf("%s holds %d rows written before the completion", tbl, n)
		}
	}
	d.CompleteUpgrade(t)
	w.protect(t, "contact-1", "Ciao.")
	r := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/roles", w.owner, obj{"name": "pseudonymization-user", "permissions": []string{"audit:read"}}, nil)
	if r.Status < 400 || r.Status >= 500 {
		t.Errorf("a custom role takes the name of the built-in role: %d %q", r.Status, r.Problem())
	}
}

// The name is reserved by the kernel's migration without rewriting what a tenant already has.
func TestReservedRoleNameKeepsAnOldRole(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	if n := d.Count(t, `SELECT count(*)::int FROM pg_constraint WHERE conname = 'tenant_role_name_not_builtin'
		AND pg_get_constraintdef(oid) LIKE '%pseudonymization-user%' AND NOT convalidated`); n != 1 {
		t.Error("tenant_role_name_not_builtin does not reserve pseudonymization-user, not validated")
	}
}
