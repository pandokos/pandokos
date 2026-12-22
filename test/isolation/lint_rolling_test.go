package isolation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/testutil"
)

// earlierSQL is what the migrations before the one under test created.
var earlierSQL = []string{`
CREATE TABLE pandokos.widget (id uuid NOT NULL, tenant_id uuid NOT NULL, label text, size integer, CONSTRAINT widget_pkey PRIMARY KEY (tenant_id, id));
CREATE INDEX widget_label_idx ON pandokos.widget (label);
CREATE VIEW pandokos.widget_names AS SELECT label FROM pandokos.widget;
CREATE TYPE pandokos.widget_kind AS ENUM ('a', 'b');
CREATE FUNCTION pandokos.widget_count(p integer) RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;
CREATE POLICY widget_isolation ON pandokos.widget USING (true);
CREATE TRIGGER widget_guard BEFORE INSERT OR UPDATE OF label ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_guard();
`}

// TestLintRollingMigration is T-1260: rule L-24. Each forbidden class is found in a migration that declares
// compatibility with an older schema and ignored in one that declares its own version; what is allowed passes,
// the probe of the next-schema build among it.
func TestLintRollingMigration(t *testing.T) {
	t.Parallel()
	const version = 19
	forbidden := map[string]string{
		"drop table":          `DROP TABLE pandokos.widget;`,
		"drop column":         `ALTER TABLE pandokos.widget DROP COLUMN label;`,
		"drop function":       `DROP FUNCTION pandokos.widget_count(integer);`,
		"drop view":           `DROP VIEW pandokos.widget_names;`,
		"drop policy":         `DROP POLICY widget_isolation ON pandokos.widget;`,
		"drop type":           `DROP TYPE pandokos.widget_kind;`,
		"drop constraint":     `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_pkey;`,
		"drop index":          `DROP INDEX pandokos.widget_label_idx;`,
		"rename table":        `ALTER TABLE pandokos.widget RENAME TO gadget;`,
		"rename column":       `ALTER TABLE pandokos.widget RENAME COLUMN label TO title;`,
		"alter column type":   `ALTER TABLE pandokos.widget ALTER COLUMN size TYPE bigint;`,
		"set not null":        `ALTER TABLE pandokos.widget ALTER COLUMN label SET NOT NULL;`,
		"drop default":        `ALTER TABLE pandokos.widget ALTER COLUMN size DROP DEFAULT;`,
		"add column not null": `ALTER TABLE pandokos.widget ADD COLUMN weight integer NOT NULL;`,
		"new check":           `ALTER TABLE pandokos.widget ADD CONSTRAINT widget_size_check CHECK (size > 0);`,
		"new unique":          `ALTER TABLE pandokos.widget ADD CONSTRAINT widget_label_key UNIQUE (label);`,
		"new foreign key":     `ALTER TABLE pandokos.widget ADD CONSTRAINT widget_fk FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id);`,
		"new trigger":         `CREATE TRIGGER widget_t BEFORE INSERT ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_trigger();`,
		"replace a trigger with another function":  `CREATE OR REPLACE TRIGGER widget_guard BEFORE INSERT OR UPDATE OF label ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_other();`,
		"replace a trigger with another timing":    `CREATE OR REPLACE TRIGGER widget_guard AFTER INSERT OR UPDATE OF label ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_guard();`,
		"replace a trigger that no migration made": `CREATE OR REPLACE TRIGGER widget_new BEFORE INSERT ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_guard();`,
		"revoke":                            `REVOKE SELECT ON pandokos.widget FROM pandokos_gateway;`,
		"replace a function, new signature": `CREATE OR REPLACE FUNCTION pandokos.widget_count(p integer, q integer) RETURNS integer LANGUAGE sql AS $$ SELECT 2 $$;`,
		"delete rows":                       `DELETE FROM pandokos.widget WHERE size = 0;`,
		"update rows":                       `UPDATE pandokos.widget SET size = 0;`,
		"truncate":                          `TRUNCATE pandokos.widget;`,
	}
	allowed := map[string]string{
		"add a nullable column":              `ALTER TABLE pandokos.widget ADD COLUMN note text;`,
		"add a column not null with default": `ALTER TABLE pandokos.widget ADD COLUMN weight integer NOT NULL DEFAULT 0;`,
		"a new table with its constraints": `CREATE TABLE pandokos.gizmo (id uuid NOT NULL, n integer CHECK (n > 0), CONSTRAINT gizmo_pkey PRIMARY KEY (id), CONSTRAINT gizmo_u UNIQUE (n));
			ALTER TABLE pandokos.gizmo ENABLE ROW LEVEL SECURITY;
			CREATE POLICY gizmo_isolation ON pandokos.gizmo USING (true);
			CREATE TRIGGER gizmo_t BEFORE INSERT ON pandokos.gizmo FOR EACH STATEMENT EXECUTE FUNCTION pandokos.widget_trigger();`,
		"replace a trigger, same function, more columns": `CREATE OR REPLACE TRIGGER widget_guard BEFORE INSERT OR UPDATE OF label, size ON pandokos.widget FOR EACH ROW EXECUTE FUNCTION pandokos.widget_guard();`,
		"a new index":                           `CREATE INDEX widget_size_idx ON pandokos.widget (size);`,
		"a grant":                               `GRANT SELECT ON pandokos.widget TO pandokos_admin;`,
		"a new function":                        `CREATE FUNCTION pandokos.gadget_count() RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;`,
		"replace a function, same signature":    `CREATE OR REPLACE FUNCTION pandokos.widget_count(p integer) RETURNS integer LANGUAGE sql AS $$ SELECT 3 $$;`,
		"drop what this migration created":      `CREATE TABLE pandokos.temp (i integer); DROP TABLE pandokos.temp;`,
		"drop a column of a table created here": `CREATE TABLE pandokos.temp2 (i integer, j integer); ALTER TABLE pandokos.temp2 DROP COLUMN j;`,
		"rows of a table created here":          `CREATE TABLE pandokos.temp3 (i integer); INSERT INTO pandokos.temp3 VALUES (1); DELETE FROM pandokos.temp3;`,
		"a comment and an insert":               `COMMENT ON TABLE pandokos.widget IS 'x'; INSERT INTO pandokos.widget_names_log VALUES (1);`,
	}
	lint := func(k int, sql string) []Finding {
		return LintRollingMigration(version, k, "-- pandokos:compatible-from "+fmt.Sprint(k)+"\n"+sql, earlierSQL)
	}
	for name, sql := range forbidden {
		t.Run("found: "+name, func(t *testing.T) {
			t.Parallel()
			fs := lint(version-1, sql)
			if len(fs) == 0 {
				t.Fatalf("%q declares compatibility with schema %d and no finding was made", sql, version-1)
			}
			for _, f := range fs {
				if f.Rule != "L-24" {
					t.Errorf("finding %+v is of rule %q, want L-24", f, f.Rule)
				}
			}
		})
		t.Run("ignored when the migration does not roll: "+name, func(t *testing.T) {
			t.Parallel()
			if fs := lint(version, sql); len(fs) != 0 {
				t.Errorf("a migration that declares its own version has findings: %+v", fs)
			}
		})
	}
	for name, sql := range allowed {
		t.Run("passes: "+name, func(t *testing.T) {
			t.Parallel()
			if fs := lint(version-1, sql); len(fs) != 0 {
				t.Errorf("%q: %+v", sql, fs)
			}
		})
	}
	t.Run("a statement is found among others, and each is named", func(t *testing.T) {
		t.Parallel()
		fs := lint(version-1, `ALTER TABLE pandokos.widget ADD COLUMN note text; DROP TABLE pandokos.widget; REVOKE ALL ON pandokos.widget FROM pandokos_worker;`)
		if len(fs) != 2 {
			t.Errorf("%d findings, want 2 (the drop and the revoke): %+v", len(fs), fs)
		}
	})
	t.Run("the probe of the next-schema build passes", func(t *testing.T) {
		t.Parallel()
		b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "upgrade", "next", "probe.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if fs := lint(version-1, string(b)); len(fs) != 0 {
			t.Errorf("the probe has findings: %+v", fs)
		}
		if !strings.Contains(string(b), "ADD COLUMN") {
			t.Error("the probe does not touch an existing table")
		}
	})
	t.Run("every real migration from 0018 on passes", func(t *testing.T) {
		t.Parallel()
		ms := embedded(t)
		if len(ms) < 18 {
			t.Fatalf("the tree has %d migrations: 0018 is missing", len(ms))
		}
		var earlier []string
		for _, m := range ms {
			if m.Version >= 18 {
				if m.CompatibleFrom == 0 {
					t.Errorf("%s has no header", m.ID())
				}
				if fs := LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("%s: %+v", m.ID(), fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}

// embedded returns the migrations of the binary: the kernel's and those of the composed modules, merged.
func embedded(t *testing.T) []migrate.Migration {
	t.Helper()
	ms, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// TestLintWidenedCheck is T-1403: rule L-24 as amended by sprint 13.1 (D-23). In a rolling migration a check
// that lists values is replaced by one that lists every old value and more, in one statement; every other
// change of an existing constraint stays a finding. The migration 0021 passes (the real files are linted by
// TestLintRollingMigration and by the upgrade test of 0021).
func TestLintWidenedCheck(t *testing.T) {
	t.Parallel()
	earlier := []string{`
CREATE TABLE pandokos.widget (id uuid NOT NULL, kind text NOT NULL, mode text NOT NULL,
    CONSTRAINT widget_kind_valid CHECK (kind IN ('a', 'b')),
    CONSTRAINT widget_mode_valid CHECK (mode IN ('x', 'y')));
`}
	lint := func(sql string) []Finding {
		return LintRollingMigration(22, 21, "-- pandokos:compatible-from 21\n"+sql, earlier)
	}
	passes := map[string]string{
		"a superset in one statement": `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('a', 'b', 'c'));`,
		"the same list":               `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('b', 'a'));`,
		"schema-qualified, quoted":    `ALTER TABLE pandokos.widget DROP CONSTRAINT "widget_mode_valid", ADD CONSTRAINT "widget_mode_valid" CHECK (mode IN ('x', 'y', 'z'));`,
	}
	for name, sql := range passes {
		t.Run("passes: "+name, func(t *testing.T) {
			t.Parallel()
			if fs := lint(sql); len(fs) != 0 {
				t.Errorf("%+v", fs)
			}
		})
	}
	fails := map[string]string{
		"a narrower list":            `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('a'));`,
		"a disjoint list":            `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('c', 'd'));`,
		"another column":             `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (mode IN ('a', 'b', 'c'));`,
		"another constraint name":    `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_other CHECK (kind IN ('a', 'b', 'c'));`,
		"a different shape":          `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind <> 'z');`,
		"a unique constraint":        `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid UNIQUE (kind);`,
		"a constraint of no earlier": `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_new, ADD CONSTRAINT widget_new CHECK (kind IN ('a', 'b', 'c'));`,
		"two statements":             `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid; ALTER TABLE pandokos.widget ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('a', 'b', 'c'));`,
		"a drop alone":               `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid;`,
		"an add alone":               `ALTER TABLE pandokos.widget ADD CONSTRAINT widget_kind_wide CHECK (kind IN ('a', 'b', 'c'));`,
		"a drop with another action": `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_kind_valid, ADD CONSTRAINT widget_kind_valid CHECK (kind IN ('a', 'b', 'c')), ADD COLUMN note text NOT NULL;`,
	}
	for name, sql := range fails {
		t.Run("found: "+name, func(t *testing.T) {
			t.Parallel()
			fs := lint(sql)
			if len(fs) == 0 {
				t.Fatalf("no finding for %q", sql)
			}
			for _, f := range fs {
				if f.Rule != "L-24" {
					t.Errorf("finding %+v is of rule %q, want L-24", f, f.Rule)
				}
			}
		})
	}
	t.Run("migration 0021 passes", func(t *testing.T) {
		t.Parallel()
		var earlier []string
		found := false
		for _, m := range embedded(t) {
			if m.Version == 21 {
				found = true
				if fs := LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("%+v", fs)
				}
				if !strings.Contains(m.SQL, "DROP CONSTRAINT tenant_deletion_requested_by_type_valid") {
					t.Error("0021 no longer widens the check of tenant_deletion: this test does not cover the amendment")
				}
			}
			earlier = append(earlier, m.SQL)
		}
		if !found {
			t.Fatal("migration 0021 is not embedded")
		}
	})
}

// TestLintAfterDeclaredVersion is T-1470: rule L-24 as amended by sprint 13.2 (D-2). What a migration after the
// declared version created is not known to the binary of that version, so a rolling migration may change it in
// place; the same change to a table of the declared version is a finding; and migration 0022 passes.
func TestLintAfterDeclaredVersion(t *testing.T) {
	t.Parallel()
	earlier := []string{
		`CREATE TABLE pandokos.old_thing (id uuid NOT NULL, kind text NOT NULL, CONSTRAINT old_thing_pkey PRIMARY KEY (id),
    CONSTRAINT old_thing_kind CHECK (kind <> ''));
CREATE TABLE pandokos.old_ref (id uuid NOT NULL, thing_id uuid,
    CONSTRAINT old_ref_thing_fkey FOREIGN KEY (thing_id) REFERENCES pandokos.old_thing (id));
CREATE FUNCTION pandokos.old_fn() RETURNS integer LANGUAGE sql RETURN 1;`,
		`CREATE TABLE pandokos.young_thing (id uuid NOT NULL, kind text NOT NULL, roles text[] NOT NULL);
CREATE OR REPLACE FUNCTION pandokos.old_fn() RETURNS integer LANGUAGE sql RETURN 2;
CREATE FUNCTION pandokos.young_fn() RETURNS integer LANGUAGE sql RETURN 3;`,
	}
	// The declared version is 1: the first migration is the one a binary of that version knows.
	lint := func(sql string) []Finding {
		return LintRollingMigration(3, 1, "-- pandokos:compatible-from 1\n"+sql, earlier)
	}
	passes := map[string]string{
		"a column dropped from a table created after":      `ALTER TABLE pandokos.young_thing DROP COLUMN roles;`,
		"a NOT NULL column added to a table created after": `ALTER TABLE pandokos.young_thing ADD COLUMN owner_id uuid NOT NULL;`,
		"a check added to a table created after":           `ALTER TABLE pandokos.young_thing ADD CONSTRAINT young_kind CHECK (kind <> '');`,
		"rows of a table created after":                    `UPDATE pandokos.young_thing SET kind = 'x';`,
		"a function created after dropped":                 `DROP FUNCTION pandokos.young_fn();`,
		"a foreign key replaced by constraint triggers of its name": `ALTER TABLE pandokos.old_ref DROP CONSTRAINT old_ref_thing_fkey;
CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER INSERT OR UPDATE ON pandokos.old_ref FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();
CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER DELETE ON pandokos.old_thing DEFERRABLE FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();`,
	}
	for name, sql := range passes {
		t.Run("passes: "+name, func(t *testing.T) {
			t.Parallel()
			if fs := lint(sql); len(fs) != 0 {
				t.Errorf("%+v", fs)
			}
		})
	}
	fails := map[string]string{
		"a column dropped from a table of the declared version":      `ALTER TABLE pandokos.old_thing DROP COLUMN kind;`,
		"a NOT NULL column added to a table of the declared version": `ALTER TABLE pandokos.old_thing ADD COLUMN owner_id uuid NOT NULL;`,
		"a check added to a table of the declared version":           `ALTER TABLE pandokos.old_thing ADD CONSTRAINT old_kind CHECK (kind <> '');`,
		"rows of a table of the declared version":                    `DELETE FROM pandokos.old_thing;`,
		// A function of the declared version that a migration after it replaced is still the declared version's.
		"a function of the declared version replaced after it, dropped": `DROP FUNCTION pandokos.old_fn();`,
		"a foreign key dropped and not replaced":                        `ALTER TABLE pandokos.old_ref DROP CONSTRAINT old_ref_thing_fkey;`,
		"a foreign key replaced on the referencing table only": `ALTER TABLE pandokos.old_ref DROP CONSTRAINT old_ref_thing_fkey;
CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER INSERT OR UPDATE ON pandokos.old_ref FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();`,
		"a foreign key replaced, the delete side on another table": `ALTER TABLE pandokos.old_ref DROP CONSTRAINT old_ref_thing_fkey;
CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER INSERT OR UPDATE ON pandokos.old_ref FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();
CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER DELETE ON pandokos.young_thing DEFERRABLE FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();`,
		"a trigger named after a foreign key that stays": `CREATE CONSTRAINT TRIGGER old_ref_thing_fkey AFTER DELETE ON pandokos.old_thing FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();`,
		"a check replaced by a trigger of its name": `ALTER TABLE pandokos.old_thing DROP CONSTRAINT old_thing_kind;
CREATE CONSTRAINT TRIGGER old_thing_kind AFTER INSERT ON pandokos.old_thing FOR EACH ROW EXECUTE FUNCTION pandokos.old_fn();`,
	}
	for name, sql := range fails {
		t.Run("fails: "+name, func(t *testing.T) {
			t.Parallel()
			if fs := lint(sql); len(fs) == 0 {
				t.Error("no finding")
			}
		})
	}
	t.Run("migration 0022 passes", func(t *testing.T) {
		var before []string
		found := false
		for _, m := range embedded(t) {
			if m.Version == 22 {
				found = true
				if m.CompatibleFrom != 20 {
					t.Errorf("0022 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, before); len(fs) != 0 {
					t.Errorf("%+v", fs)
				}
			}
			before = append(before, m.SQL)
		}
		if !found {
			t.Fatal("migration 0022 is not embedded")
		}
	})
}

// TestLintReservedNames is the cases of L-24 as amended by sprint 15.1 (T-1696): the check of the reserved role
// names is replaced by one with a wider list, NOT VALID, in one statement; everything else is a finding.
func TestLintReservedNames(t *testing.T) {
	t.Parallel()
	earlier := []string{`
CREATE TABLE pandokos.tenant_role (name text NOT NULL,
    CONSTRAINT tenant_role_name_not_builtin CHECK (
        name NOT IN ('owner', 'inference')
        AND name !~ '^(platform|pandokos)-'));
CREATE TABLE pandokos.widget (name text NOT NULL, CONSTRAINT widget_name_reserved CHECK (name NOT IN ('owner')));
`}
	lint := func(sql string) []Finding {
		return LintRollingMigration(29, 27, "-- pandokos:compatible-from 27\n"+sql, earlier)
	}
	const table = `ALTER TABLE pandokos.tenant_role `
	const drop = `DROP CONSTRAINT tenant_role_name_not_builtin`
	add := func(list, rest, suffix string) string {
		return `ADD CONSTRAINT tenant_role_name_not_builtin CHECK (name NOT IN (` + list + `)` + rest + `)` + suffix
	}
	const wider, prefixes = `'owner', 'inference', 'connection-user'`, ` AND name !~ '^(platform|pandokos)-'`
	if fs := lint(table + drop + ", " + add(wider, prefixes, " NOT VALID") + ";"); len(fs) != 0 {
		t.Errorf("the allowed replacement: %+v", fs)
	}
	for name, sql := range map[string]string{
		"a value removed":    table + drop + ", " + add(`'owner', 'connection-user'`, prefixes, " NOT VALID") + ";",
		"the rest changed":   table + drop + ", " + add(wider, "", " NOT VALID") + ";",
		"another column":     table + drop + `, ADD CONSTRAINT tenant_role_name_not_builtin CHECK (other NOT IN (` + wider + `)` + prefixes + `) NOT VALID;`,
		"without NOT VALID":  table + drop + ", " + add(wider, prefixes, "") + ";",
		"two statements":     table + drop + "; " + table + add(wider, prefixes, " NOT VALID") + ";",
		"a third action":     table + drop + ", " + add(wider, prefixes, " NOT VALID") + ", ADD COLUMN note text NOT NULL;",
		"another constraint": `ALTER TABLE pandokos.widget DROP CONSTRAINT widget_name_reserved, ADD CONSTRAINT widget_name_reserved CHECK (name NOT IN ('owner', 'x')) NOT VALID;`,
	} {
		fs := lint(sql)
		if len(fs) == 0 {
			t.Errorf("%s: no finding for %q", name, sql)
		}
		for _, f := range fs {
			if f.Rule != "L-24" {
				t.Errorf("%s: finding %+v, want rule L-24", name, f)
			}
		}
	}
}

// TestLintEventTypes is T-1767 for the fourth amendment of L-24 (sprint 15.3): the closed list of event types of a
// destination is replaced by a check of its form, in one statement, with the bound; the same replacement of another
// constraint, in two statements, without the bound or with a list is a finding.
func TestLintEventTypes(t *testing.T) {
	t.Parallel()
	earlier := []string{`
CREATE TABLE pandokos.event_destination (event_types text[] NOT NULL,
    CONSTRAINT event_destination_event_types_valid CHECK (cardinality(event_types) <= 16 AND event_types <@ ARRAY['a']::text[]));
CREATE TABLE pandokos.widget (event_types text[] NOT NULL,
    CONSTRAINT widget_types_valid CHECK (cardinality(event_types) <= 16 AND event_types <@ ARRAY['a']::text[]));
`}
	lint := func(sql string) []Finding {
		return LintRollingMigration(31, 27, "-- pandokos:compatible-from 27\n"+sql, earlier)
	}
	const table, constraint = `ALTER TABLE pandokos.event_destination `, `event_destination_event_types_valid`
	form := `cardinality(event_types) <= 16 AND array_position(event_types, NULL) IS NULL
        AND array_to_string(event_types, ' ') ~ '^(io\.pandokos\.[a-z][a-z_]*(\.[a-z][a-z_]*)+\.v[1-9][0-9]?( |$))*$'`
	replace := func(name, check string) string {
		return `DROP CONSTRAINT ` + name + `, ADD CONSTRAINT ` + name + ` CHECK (` + check + `)`
	}
	if fs := lint(table + replace(constraint, form) + ";"); len(fs) != 0 {
		t.Errorf("the allowed replacement: %+v", fs)
	}
	for name, sql := range map[string]string{
		"another constraint": `ALTER TABLE pandokos.widget ` + replace("widget_types_valid", form) + ";",
		"two statements":     table + `DROP CONSTRAINT ` + constraint + `; ` + table + `ADD CONSTRAINT ` + constraint + ` CHECK (` + form + `);`,
		"without the bound":  table + replace(constraint, `array_position(event_types, NULL) IS NULL`) + ";",
		"a narrower list":    table + replace(constraint, `cardinality(event_types) <= 16 AND event_types <@ ARRAY[]::text[]`) + ";",
		"another action":     table + replace(constraint, form) + `, ADD COLUMN note text NOT NULL;`,
	} {
		if fs := lint(sql); len(fs) == 0 {
			t.Errorf("%s: no finding", name)
		}
	}
}
