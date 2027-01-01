package migrations_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// The kinds of a policy and of a stored value after 0057.
var (
	policyKinds = []string{"person", "address", "place", "email", "phone", "card", "bank_account", "tax_code", "vat",
		"identity_document", "id_code", "date", "organization", "account", "secret", "network_address", "url",
		"coordinates", "vehicle"}
	entryKinds = append([]string{"name", "text", "other"}, policyKinds[1:]...)
)

// at56 is a database at schema 56, on which 0057 is applied alone.
type at56 struct {
	t   *testing.T
	ctx context.Context
	d   *dbtest.Database
}

func newAt56(t *testing.T) *at56 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	d := dbtest.New(t)
	d.MigrateTo(t, 56)
	return &at56{t: t, ctx: ctx, d: d}
}

func (a *at56) tenant(name string) tenant.ID {
	a.t.Helper()
	return a.d.SeedOrganizationTenant(a.t, dbtest.NewOrganization(a.t, a.d), name)
}

func (a *at56) exec(sql string, args ...any) error {
	_, err := a.d.Super(a.t).Exec(a.ctx, sql, args...)
	return err
}

func (a *at56) must(sql string, args ...any) {
	a.t.Helper()
	if err := a.exec(sql, args...); err != nil {
		a.t.Fatal(err)
	}
}

func (a *at56) policy(tid tenant.ID, name string, kinds []string) error {
	return a.exec(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES ($1::uuid, $2, $3)`,
		tid.String(), name, kinds)
}

func (a *at56) scope(tid tenant.ID) string {
	a.t.Helper()
	var id string
	if err := a.d.Super(a.t).QueryRow(a.ctx, `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
		VALUES ($1::uuid, 's', 'normalized') RETURNING id::text`, tid.String()).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

func (a *at56) entry(tid tenant.ID, scope, kind string, number int) error {
	var label string
	var role *string
	switch kind {
	case "other":
		label = "BADGE"
	case "name":
		given := "given"
		role = &given
	}
	return a.exec(`INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, label, number, role, lookup, key_version, sealed)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, $3, $4, $5, $6, decode(lpad(to_hex($5::int), 32, '0'), 'hex'), 1,
			decode(repeat('00', 40), 'hex'))`, tid.String(), scope, kind, label, number, role)
}

// lines are the rows of a query of one text column.
func (a *at56) lines(sql string) []string {
	a.t.Helper()
	rows, err := a.d.Super(a.t).Query(a.ctx, sql)
	if err != nil {
		a.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			a.t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		a.t.Fatal(err)
	}
	return out
}

// catalogue is every column, constraint, policy, row security and trigger state of the schema, one a line.
func (a *at56) catalogue() []string {
	a.t.Helper()
	out := a.lines(`
		SELECT 'column ' || table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable
		  FROM information_schema.columns WHERE table_schema = 'pandokos'
		UNION ALL SELECT 'constraint ' || conrelid::regclass::text || ' ' || conname || ' ' || pg_get_constraintdef(oid)
		  -- From PostgreSQL 18 a NOT NULL is a constraint too: the columns above say it already.
		  FROM pg_constraint WHERE connamespace = 'pandokos'::regnamespace AND contype <> 'n'
		UNION ALL SELECT 'policy ' || tablename || ' ' || policyname || ' ' || cmd || ' ' || roles::text || ' ' || coalesce(qual, '') || ' ' || coalesce(with_check, '')
		  FROM pg_policies WHERE schemaname = 'pandokos'
		UNION ALL SELECT 'security ' || relname || ' ' || relrowsecurity::text || ' ' || relforcerowsecurity::text
		  FROM pg_class WHERE relnamespace = 'pandokos'::regnamespace AND relkind IN ('r', 'p')
		UNION ALL SELECT 'trigger ' || t.tgrelid::regclass::text || ' ' || t.tgname || ' ' || t.tgenabled::text
		  FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
		 WHERE c.relnamespace = 'pandokos'::regnamespace AND NOT t.tgisinternal`)
	slices.Sort(out)
	return out
}

// rows is a digest of the rows of the tenants and of every table of the module.
func (a *at56) rows() string {
	a.t.Helper()
	tables := a.lines(`SELECT table_name::text FROM information_schema.tables WHERE table_schema = 'pandokos'
		AND (table_name = 'tenant' OR table_name LIKE 'pseudonymization%') ORDER BY 1`)
	var all strings.Builder
	for _, tbl := range tables {
		all.WriteString(tbl + " " + a.lines(`SELECT count(*)::text || ' ' || coalesce(md5(string_agg(x::text, E'\n' ORDER BY x::text)), '')
			FROM pandokos.` + tbl + ` x`)[0] + "\n")
	}
	return all.String()
}

func (a *at56) version() string {
	a.t.Helper()
	return a.lines(`SELECT max(version)::text FROM pandokos.schema_migration`)[0]
}

// apply applies 0057 alone.
func (a *at56) apply() error {
	a.t.Helper()
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		a.t.Fatal(err)
	}
	if len(all) < 57 {
		a.t.Fatalf("there are %d migrations, want 0057", len(all))
	}
	res, err := migrate.Apply(a.ctx, a.d.Connect(a.t, "owner"), all[:57], "v-test")
	if err == nil && (len(res.Applied) != 1 || res.Applied[0].Version != 57) {
		a.t.Fatalf("applied %d migrations, version %d", len(res.Applied), res.Version)
	}
	return err
}

// stops applies 0057 where it must stop and change nothing, and returns the detail of the error.
func (a *at56) stops(tenants int) string {
	a.t.Helper()
	catalogue, rows := a.catalogue(), a.rows()
	err := a.apply()
	if err == nil {
		a.t.Fatal("0057 did not stop")
	}
	want := fmt.Sprintf("v1.0.0 does not read the pseudonymization data of release 0.x: %d tenant(s) hold some", tenants)
	code, constraint, message := store.SQLState(err), store.ErrorConstraint(err), store.ErrorMessage(err)
	if code != "55000" || constraint != "pseudonymization_of_0x" || message != want {
		a.t.Errorf("stopped with %s, constraint %q: %s", code, constraint, message)
	}
	detail, hint := store.DetailAndHint(err)
	if !strings.Contains(hint, "restore the backup") || !strings.Contains(hint, `docs/operations/upgrade.md, "Pseudonymization data of 0.x"`) {
		a.t.Errorf("the hint: %s", hint)
	}
	if v := a.version(); v != "56" {
		a.t.Errorf("the schema is at %s after a stop", v)
	}
	if got := a.catalogue(); !slices.Equal(got, catalogue) {
		a.t.Error("a stop changed the schema")
	}
	if got := a.rows(); got != rows {
		a.t.Errorf("a stop changed rows:\n%s\nwere\n%s", got, rows)
	}
	return detail
}

// TestUpgrade0057 is T-2822: release 1.0 reads no pseudonymization data of release 0.x, so 0057 stops, changing
// nothing, on a database that holds a policy or a stored value, and takes out of the schema of any other what only
// 0.x used.
func TestUpgrade0057(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		a := newAt56(t)
		before := a.catalogue()
		if err := a.apply(); err != nil {
			t.Fatal(err)
		}
		after := a.catalogue()
		// changed are the lines of one side that the other does not have, without the definition of a check.
		changed := func(side, other []string) []string {
			var out []string
			for _, l := range side {
				if !slices.Contains(other, l) {
					l, _, _ = strings.Cut(l, " CHECK ")
					out = append(out, l)
				}
			}
			return out
		}
		const table = "pandokos.pseudonymization_policy"
		gone := []string{
			"column pseudonymization_policy.labels text NO", "column pseudonymization_policy.ordinary_words text NO",
			"constraint pandokos.pseudonymization_entry pseudonymization_entry_kind_valid",
			"constraint " + table + " pseudonymization_policy_kinds_valid",
			"constraint " + table + " pseudonymization_policy_labels_valid",
			"constraint " + table + " pseudonymization_policy_ordinary_valid",
		}
		// The names of the tables are qualified when the search path of the reader does not hold the schema.
		plain := func(s []string) []string {
			for i := range s {
				s[i] = strings.ReplaceAll(s[i], "pandokos.", "")
			}
			slices.Sort(s)
			return s
		}
		if got := plain(changed(before, after)); !slices.Equal(got, plain(slices.Clone(gone))) {
			t.Errorf("gone or changed:\n%s", strings.Join(got, "\n"))
		}
		if got := plain(changed(after, before)); !slices.Equal(got, plain(slices.Clone(gone[2:4]))) {
			t.Errorf("new or changed:\n%s", strings.Join(got, "\n"))
		}
		for _, tbl := range []string{"tenant", "pseudonymization_policy", "pseudonymization_entry", "pseudonymization_counter"} {
			if !slices.Contains(after, "security "+tbl+" true true") {
				t.Errorf("row security of %s is not forced", tbl)
			}
		}

		tid := a.tenant("up57-empty")
		scope := a.scope(tid)
		violates := func(err error) bool { return store.SQLState(err) == "23514" }
		for i, k := range policyKinds {
			if err := a.policy(tid, fmt.Sprintf("p%d", i), []string{k}); err != nil {
				t.Errorf("a policy with the kind %s: %v", k, err)
			}
		}
		for _, k := range []string{"name", "iban", "text", "other"} {
			if err := a.policy(tid, "old-"+k, []string{k}); !violates(err) {
				t.Errorf("a policy with the kind %s: %v, want a check violation", k, err)
			}
		}
		for i, k := range entryKinds {
			if err := a.entry(tid, scope, k, i+1); err != nil {
				t.Errorf("a value of the kind %s: %v", k, err)
			}
		}
		for _, k := range []string{"iban", "person"} {
			if err := a.entry(tid, scope, k, 100); !violates(err) {
				t.Errorf("a value of the kind %s: %v, want a check violation", k, err)
			}
		}

		all, err := module.Migrations(composition.Declared())
		if err != nil {
			t.Fatal(err)
		}
		var earlier []string
		for _, m := range all[:56] {
			earlier = append(earlier, m.SQL)
		}
		if k := all[56].CompatibleFrom; k != 57 {
			t.Errorf("0057 declares compatible-from %d, want 57: a column is dropped", k)
		}
		if f := isolation.LintRollingMigration(57, all[56].CompatibleFrom, all[56].SQL, earlier); len(f) != 0 {
			t.Errorf("the lint finds %v in a migration that does not roll", f)
		}
	})

	for _, with := range []struct {
		name  string
		seed  func(a *at56, tid tenant.ID)
		items string
	}{
		{"a policy with the kinds of 0.7", func(a *at56, tid tenant.ID) {
			if err := a.policy(tid, "standard", []string{"email", "phone", "tax_code", "iban", "card", "vat", "name", "address"}); err != nil {
				a.t.Fatal(err)
			}
		}, "1 policies, 0 stored values"},
		{"a policy with no kind", func(a *at56, tid tenant.ID) {
			if err := a.policy(tid, "standard", []string{}); err != nil {
				a.t.Fatal(err)
			}
		}, "1 policies, 0 stored values"},
		{"a policy of a tenant being deleted", func(a *at56, tid tenant.ID) {
			if err := a.policy(tid, "standard", []string{"email"}); err != nil {
				a.t.Fatal(err)
			}
			a.d.SuperExecReplica(a.t, "deleting", `UPDATE pandokos.tenant SET state = 'deleting' WHERE id = $1::uuid`, tid.String())
			a.d.SuperExecReplica(a.t, "closed", `INSERT INTO pandokos.tenant_closed (tenant_id) VALUES ($1::uuid)`, tid.String())
		}, "1 policies, 0 stored values"},
		{"a stored value and no policy", func(a *at56, tid tenant.ID) {
			if err := a.entry(tid, a.scope(tid), "email", 1); err != nil {
				a.t.Fatal(err)
			}
		}, "0 policies, 1 stored values"},
	} {
		t.Run(with.name, func(t *testing.T) {
			t.Parallel()
			a := newAt56(t)
			tid := a.tenant("up57-data")
			a.tenant("up57-without")
			with.seed(a, tid)
			detail := a.stops(1)
			if want := "tenant up57-data (" + tid.String() + "): " + with.items; detail != want {
				t.Errorf("the detail is %q, want %q", detail, want)
			}
		})
	}

	t.Run("rows that mean the same in 1.0", func(t *testing.T) {
		t.Parallel()
		a := newAt56(t)
		tid := a.tenant("up57-plain")
		id := tid.String()
		a.must(`INSERT INTO pandokos.pseudonymization_settings (tenant_id, language, country) VALUES ($1::uuid, 'it', 'IT')`, id)
		scope := a.scope(tid)
		a.must(`INSERT INTO pandokos.pseudonymization_scope (tenant_id, name_lookup, restore, erased_at)
			VALUES ($1::uuid, decode(repeat('11', 16), 'hex'), 'normalized', now())`, id)
		a.must(`INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number) VALUES ($1::uuid, $2::uuid, 'person-1', 1)`, id, scope)
		account := a.d.SeedServiceAccount(t, tid, "exempt")
		a.must(`INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, exempt) VALUES ($1::uuid, $2::uuid, true)`, id, account)
		a.d.SeedExemptDay(t, id, account)
		rows := a.rows()
		if err := a.apply(); err != nil {
			t.Fatal(err)
		}
		if got := a.rows(); got != rows {
			t.Errorf("the rows changed:\n%s\nwere\n%s", got, rows)
		}
	})

	t.Run("no number of 0.x is issued again", func(t *testing.T) {
		t.Parallel()
		a := newAt56(t)
		tid := a.tenant("up57-numbers")
		// A scope is kept by its row, also when it was erased or retired into another.
		var old string
		scope := func(columns, values string, args ...any) (id string) {
			t.Helper()
			if err := a.d.Super(t).QueryRow(a.ctx, `INSERT INTO pandokos.pseudonymization_scope (tenant_id, restore, `+columns+`)
				VALUES ($1::uuid, 'normalized', `+values+`) RETURNING id::text`, append([]any{tid.String()}, args...)...).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		}
		old = scope("name", "'old'")
		// The label DATE was free in 0.x and is that of a kind in 1.0; IBAN was that of a kind and is free. Only a scope
		// that used one of them can meet a token of 0.x again.
		counters := map[string]map[string]int{
			old:                      {"name": 2, "iban": 3, "other:DATE": 5, "other:BADGE": 1},
			scope("name", "'dates'"): {"email": 2, "other:DATE": 4},
			scope("name", "'banks'"): {"email": 1, "iban": 3},
			scope("name", "'plain'"): {"name": 2, "email": 4},
			scope("name_lookup, erased_at", "decode(repeat('11', 16), 'hex'), now()"): {"email": 2, "iban": 7},
			scope("name, retired_into", "'retired', $2::uuid", old):                   {"name": 1, "other:DATE": 6},
		}
		scope("name", "'never-used'")
		var want []string
		for id, series := range counters {
			var highest int
			moved := false
			for s, last := range series {
				a.must(`INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last) VALUES ($1::uuid, $2::uuid, $3, $4)`,
					tid.String(), id, s, last)
				highest = max(highest, last)
				moved = moved || s == "iban" || strings.HasPrefix(s, "other:")
			}
			after := maps.Clone(series)
			if moved {
				after["other:IBAN"] = highest
				for _, k := range entryKinds {
					if k != "other" {
						after[k] = highest
					}
				}
				for s := range series {
					after[s] = highest
				}
			}
			for s, last := range after {
				want = append(want, fmt.Sprintf("%s %s %d", id, s, last))
			}
		}
		if err := a.apply(); err != nil {
			t.Fatal(err)
		}
		slices.Sort(want)
		got := a.lines(`SELECT scope_id::text || ' ' || series || ' ' || last FROM pandokos.pseudonymization_counter`)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("the last numbers are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})

	t.Run("twenty-one tenants", func(t *testing.T) {
		t.Parallel()
		a := newAt56(t)
		for i := range 21 {
			if err := a.policy(a.tenant(fmt.Sprintf("up57-%02d", i)), "standard", []string{"email"}); err != nil {
				t.Fatal(err)
			}
		}
		lines := strings.Split(a.stops(21), "\n")
		if len(lines) != 20 || !strings.HasPrefix(lines[0], "tenant up57-00 (") || !strings.HasPrefix(lines[19], "tenant up57-19 (") {
			t.Errorf("%d lines:\n%s", len(lines), strings.Join(lines, "\n"))
		}
	})
}
