package isolation_test

// A dump of the schema, restored and dumped again, must give the same text.

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestSchemaTextIsStable makes a copy of every trigger, check constraint, policy and index of the schema from the text
// that PostgreSQL gives for it, which is what a dump holds, and compares the text of the copy. PostgreSQL does not keep
// every expression as written: one that reads back in another form makes the dump of a restored database differ from
// that of its source. The other constraints hold no expression. A check written with BETWEEN inside an AND reads back
// with other parentheses, which the drill allows for and so does this test.
func TestSchemaTextIsStable(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	ctx := t.Context()
	super := d.Super(t)
	objects := map[string]string{
		"trigger": `SELECT t.tgname, format('%s', c.oid::regclass), pg_get_triggerdef(t.oid) FROM pg_trigger t
			JOIN pg_class c ON c.oid = t.tgrelid WHERE c.relnamespace = 'pandokos'::regnamespace AND NOT t.tgisinternal
			AND t.tgparentid = 0`,
		"constraint": `SELECT o.conname, format('%s', c.oid::regclass), pg_get_constraintdef(o.oid) FROM pg_constraint o
			JOIN pg_class c ON c.oid = o.conrelid WHERE c.relnamespace = 'pandokos'::regnamespace AND o.contype = 'c'
			AND o.conparentid = 0 AND o.coninhcount = 0`,
		"policy": `SELECT policyname, format('%I.%I', schemaname, tablename),
			coalesce('USING (' || qual || ')', '') || coalesce(' WITH CHECK (' || with_check || ')', '')
			FROM pg_policies WHERE schemaname = 'pandokos'`,
		"index": `SELECT i.indexrelid::regclass::text, format('%s', c.oid::regclass), pg_get_indexdef(i.indexrelid)
			FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid WHERE c.relnamespace = 'pandokos'::regnamespace
			AND NOT EXISTS (SELECT 1 FROM pg_constraint o WHERE o.conindid = i.indexrelid)
			AND NOT EXISTS (SELECT 1 FROM pg_inherits h WHERE h.inhrelid = i.indexrelid)`,
	}
	for kind, query := range objects {
		type object struct{ name, table, def string }
		var all []object
		rows, err := super.Query(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var o object
			if err := rows.Scan(&o.name, &o.table, &o.def); err != nil {
				t.Fatal(err)
			}
			all = append(all, o)
		}
		if err := rows.Err(); err != nil || len(all) == 0 {
			t.Fatalf("%d objects of kind %s: %v", len(all), kind, err)
		}
		for _, o := range all {
			const copied = "text_copy"
			var create, read string
			switch kind {
			case "trigger":
				create = strings.Replace(o.def, " TRIGGER "+o.name+" ", " TRIGGER "+copied+" ", 1)
				read = `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgname = 'text_copy' AND tgrelid = $1::regclass`
			case "constraint":
				create = "ALTER TABLE " + o.table + " ADD CONSTRAINT " + copied + " " + strings.TrimSuffix(o.def, " NOT VALID") + " NOT VALID"
				read = `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'text_copy' AND conrelid = $1::regclass`
				o.def = strings.TrimSuffix(o.def, " NOT VALID") + " NOT VALID"
			case "policy":
				create = "CREATE POLICY " + copied + " ON " + o.table + " " + o.def
				read = `SELECT coalesce('USING (' || pg_get_expr(polqual, polrelid) || ')', '') ||
					coalesce(' WITH CHECK (' || pg_get_expr(polwithcheck, polrelid) || ')', '')
					FROM pg_policy WHERE polname = 'text_copy' AND polrelid = $1::regclass`
			case "index":
				name := o.name[strings.LastIndexByte(o.name, '.')+1:]
				create = strings.Replace(o.def, " INDEX "+name+" ", " INDEX "+copied+" ", 1)
				read = `SELECT pg_get_indexdef(i.indexrelid) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
					WHERE c.relname = 'text_copy' AND i.indrelid = $1::regclass`
			}
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var again string
			// The search path of a dump is empty, so that every name in the text is a full one.
			_, err = tx.Exec(ctx, create)
			if err == nil {
				err = tx.QueryRow(ctx, read, o.table).Scan(&again)
			}
			if rerr := tx.Rollback(ctx); rerr != nil {
				t.Fatal(rerr)
			}
			if err != nil {
				t.Errorf("%s %s of %s cannot be made again from its text: %v", kind, o.name, o.table, err)
				continue
			}
			back := strings.Replace(again, " "+copied+" ", " "+o.name[strings.LastIndexByte(o.name, '.')+1:]+" ", 1)
			plain := func(s string) string {
				if kind != "constraint" {
					return s
				}
				return strings.NewReplacer("(", "", ")", "").Replace(s)
			}
			if plain(back) != plain(o.def) {
				t.Errorf("%s %s of %s reads back in another form:\n%s\n%s", kind, o.name, o.table, o.def, back)
			}
		}
	}
}
