package migrate_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// extended returns the embedded migrations from disk and, after them, one file per entry whose header declares
// compatible-from k.
func extended(t *testing.T, ks ...int) []migrate.Migration {
	t.Helper()
	dir := filepath.Join(testutil.RepoRoot(t), "internal", "kernel", "store", "migrations", "sql")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		fsys["sql/"+e.Name()] = &fstest.MapFile{Data: b}
	}
	n := len(entries)
	for i, k := range ks {
		fsys[fmt.Sprintf("sql/%04d_later%d.sql", n+i+1, i+1)] = &fstest.MapFile{Data: []byte(fmt.Sprintf("-- pandokos:compatible-from %d\nCREATE TABLE pandokos.zz_later%d (i integer);\n", k, i+1))}
	}
	ms, err := migrate.Load(fsys, "sql")
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// TestLedgerRecordsCompatibility is T-1256: the rows of the ledger from 0018 on carry the value of the header of
// their file, the earlier rows carry NULL, and the reader of the ledger works on a schema at 17, which has no
// such column.
func TestLedgerRecordsCompatibility(t *testing.T) {
	t.Parallel()
	t.Run("the rows carry the header", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		ms := realSet(t)
		if len(ms) < 18 {
			t.Fatalf("the tree has %d migrations, want 18 or more: 0018 is missing", len(ms))
		}
		rows, err := d.Super(t).Query(ctx(t), `SELECT version, compatible_from FROM pandokos.schema_migration ORDER BY version`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		i := 0
		for rows.Next() {
			var v int
			var k *int
			if err := rows.Scan(&v, &k); err != nil {
				t.Fatal(err)
			}
			switch {
			case v < 18 && k != nil:
				t.Errorf("migration %d: compatible_from = %d, want NULL", v, *k)
			case v >= 18 && (k == nil || *k != ms[v-1].CompatibleFrom || *k == 0):
				t.Errorf("migration %d: compatible_from = %v, want the header's %d", v, k, ms[v-1].CompatibleFrom)
			}
			i++
		}
		if i != len(ms) {
			t.Errorf("the ledger has %d rows, want %d", i, len(ms))
		}
		st, err := migrate.ReadStatus(ctx(t), d.Connect(t, "owner"), ms)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range st.Applied {
			if want := ms[a.Version-1].CompatibleFrom; a.CompatibleFrom != want {
				t.Errorf("Applied %d: CompatibleFrom = %d, want %d", a.Version, a.CompatibleFrom, want)
			}
		}
	})

	t.Run("the ledger of a schema at 17 is read", func(t *testing.T) {
		t.Parallel()
		d := dbtest.New(t)
		d.MigrateTo(t, 17)
		st, err := migrate.ReadStatus(ctx(t), d.Connect(t, "owner"), realSet(t))
		if err != nil {
			t.Fatal(err)
		}
		if st.Version != 17 || len(st.Applied) != 17 || len(st.Pending) == 0 {
			t.Fatalf("status %+v, want 17 applied and the rest pending", st)
		}
		for _, a := range st.Applied {
			if a.CompatibleFrom != 0 {
				t.Errorf("migration %d: CompatibleFrom = %d on a schema that has no column", a.Version, a.CompatibleFrom)
			}
		}
	})
}

// TestAcceptNewerSchemaOnDatabase is the part of T-1255 that needs a database: a schema one version ahead,
// applied by a longer binary, is accepted by the binary as it is when the extra migration allows it (Check says
// how far ahead), refused with ErrSchemaNewer when it does not, and Apply never migrates a newer schema.
func TestAcceptNewerSchemaOnDatabase(t *testing.T) {
	t.Parallel()
	ms := realSet(t)
	n := len(ms)
	cases := []struct {
		name  string
		extra []int
		want  error
		ahead int
	}{
		{"compatible", []int{n}, nil, 1},
		{"compatible from lower", []int{3}, nil, 1},
		{"two, both compatible", []int{n, n}, nil, 2},
		{"only for its own binaries", []int{n + 1}, migrate.ErrSchemaNewer, 0},
		{"the second only for its own binaries", []int{n, n + 2}, migrate.ErrSchemaNewer, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			conn := d.Connect(t, "owner")
			if _, err := migrate.Apply(ctx(t), conn, extended(t, c.extra...), "v-next"); err != nil {
				t.Fatal(err)
			}
			ahead, err := migrate.Check(ctx(t), conn, ms)
			if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Fatalf("Check: %v, want %v", err, c.want)
			}
			if ahead != c.ahead {
				t.Errorf("Check: ahead = %d, want %d", ahead, c.ahead)
			}
			if st, err := migrate.ReadStatus(ctx(t), conn, ms); c.want == nil && (err != nil || st.Ahead != c.ahead) {
				t.Errorf("ReadStatus: %+v %v, want Ahead %d", st, err, c.ahead)
			}
			if _, err := migrate.Apply(ctx(t), conn, ms, "v"); !errors.Is(err, migrate.ErrSchemaNewer) {
				t.Errorf("Apply on a newer schema: %v, want ErrSchemaNewer: a binary never migrates a schema newer than its own", err)
			}
		})
	}
}
