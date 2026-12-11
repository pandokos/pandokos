package migrate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ---- T-1254: the header ----

// tree returns the files of a migration directory of n files: plain ones up to 0017 and the given tail from
// 0018 on (index 0 is 0018).
func tree(n int, tail ...string) map[string]string {
	files := map[string]string{}
	for v := 1; v <= n; v++ {
		body := fmt.Sprintf("SELECT %d;\n", v)
		if v >= 18 && v-18 < len(tail) {
			body = tail[v-18]
		}
		files[fmt.Sprintf("sql/%04d_m%d.sql", v, v)] = body
	}
	return files
}

// TestCompatibleFromHeader is T-1254: the header "-- pandokos:compatible-from K" is read from the first line
// from 0018 on; a missing one from 18 on, a zero, a value above the version of the file or a malformed one is a
// load error that names the file; a file before 0018 may have none.
func TestCompatibleFromHeader(t *testing.T) {
	t.Parallel()
	t.Run("parsed from the first line", func(t *testing.T) {
		ms, err := Load(fsOf(tree(20, "-- pandokos:compatible-from 18\nSELECT 18;\n", "-- pandokos:compatible-from 17\nSELECT 19;\n", "-- pandokos:compatible-from 20\n-- a note\nSELECT 20;\n")), "sql")
		if err != nil {
			t.Fatal(err)
		}
		for v, want := range map[int]int{1: 0, 17: 0, 18: 18, 19: 17, 20: 20} {
			if got := ms[v-1].CompatibleFrom; got != want {
				t.Errorf("migration %d: CompatibleFrom = %d, want %d", v, got, want)
			}
		}
	})
	t.Run("a file before 0018 needs no header and one it has is read", func(t *testing.T) {
		files := tree(18, "-- pandokos:compatible-from 18\nSELECT 18;\n")
		files["sql/0005_m5.sql"] = "-- pandokos:compatible-from 3\nSELECT 5;\n"
		ms, err := Load(fsOf(files), "sql")
		if err != nil {
			t.Fatal(err)
		}
		if ms[4].CompatibleFrom != 3 {
			t.Errorf("migration 5: CompatibleFrom = %d, want 3", ms[4].CompatibleFrom)
		}
	})
	bad := []struct{ name, body string }{
		{"missing", "SELECT 18;\n"},
		{"not on the first line", "SELECT 1;\n-- pandokos:compatible-from 18\n"},
		{"zero", "-- pandokos:compatible-from 0\nSELECT 18;\n"},
		{"above the version", "-- pandokos:compatible-from 19\nSELECT 18;\n"},
		{"negative", "-- pandokos:compatible-from -1\nSELECT 18;\n"},
		{"not a number", "-- pandokos:compatible-from eighteen\nSELECT 18;\n"},
		{"no value", "-- pandokos:compatible-from\nSELECT 18;\n"},
		{"two values", "-- pandokos:compatible-from 17 18\nSELECT 18;\n"},
		{"a misspelled word", "-- pandokos:compatible_from 18\nSELECT 18;\n"},
		{"too large", "-- pandokos:compatible-from 99999999999999999999\nSELECT 18;\n"},
	}
	for _, c := range bad {
		t.Run("refused: "+c.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load(fsOf(tree(18, c.body)), "sql")
			if err == nil {
				t.Fatalf("a migration with %q was loaded", c.body)
			}
			if !strings.Contains(err.Error(), "0018_m18.sql") {
				t.Errorf("the error does not name the file: %v", err)
			}
		})
	}
}

// ---- T-1255: the acceptance of a newer schema ----

// ledgerQuerier answers the two queries of the ledger reader from a list of rows.
type ledgerQuerier struct {
	rows []Applied
}

func (q ledgerQuerier) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("the fake ledger does not execute")
}

func (q ledgerQuerier) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &fakeRows{rows: q.rows, at: -1}, nil
}

func (q ledgerQuerier) QueryRow(context.Context, string, ...any) pgx.Row { return trueRow{} }

type trueRow struct{}

func (trueRow) Scan(dest ...any) error { assign(dest[0], true); return nil }

type fakeRows struct {
	rows []Applied
	at   int
}

func (r *fakeRows) Close()                                       {}
func (r *fakeRows) Err() error                                   { return nil }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Next() bool                                   { r.at++; return r.at < len(r.rows) }
func (r *fakeRows) Values() ([]any, error)                       { return nil, errors.New("not used") }
func (r *fakeRows) RawValues() [][]byte                          { return nil }
func (r *fakeRows) Conn() *pgx.Conn                              { return nil }
func (r *fakeRows) TypeMap() *pgtype.Map                         { return nil }

// Scan fills the destinations in the order of the columns: version, name, checksum, applied_at and, when the
// reader asks for it, the compatible_from of the ledger (NULL when zero).
func (r *fakeRows) Scan(dest ...any) error {
	a := r.rows[r.at]
	vals := []any{a.Version, a.Name, a.Checksum, a.AppliedAt}
	if len(dest) > 4 {
		if a.CompatibleFrom == 0 {
			vals = append(vals, nil)
		} else {
			vals = append(vals, a.CompatibleFrom)
		}
	}
	if len(dest) != len(vals) {
		return fmt.Errorf("the reader scans %d columns, the ledger has %d", len(dest), len(vals))
	}
	for i := range dest {
		assign(dest[i], vals[i])
	}
	return nil
}

// assign stores v in the pointer dest, whatever it points to: a value, a pointer to one, or a nullable struct.
func assign(dest, v any) {
	d := reflect.ValueOf(dest).Elem()
	if v == nil {
		d.Set(reflect.Zero(d.Type()))
		return
	}
	val := reflect.ValueOf(v)
	switch {
	case val.Type().AssignableTo(d.Type()):
		d.Set(val)
	case d.Kind() == reflect.Ptr:
		p := reflect.New(d.Type().Elem())
		p.Elem().Set(val.Convert(d.Type().Elem()))
		d.Set(p)
	case d.Kind() == reflect.Struct: // pgtype.Int4, sql.NullInt32 and the like
		for _, f := range []string{"Int32", "Int64", "Int"} {
			if fv := d.FieldByName(f); fv.IsValid() {
				fv.Set(val.Convert(fv.Type()))
			}
		}
		d.FieldByName("Valid").SetBool(true)
	default:
		d.Set(val.Convert(d.Type()))
	}
}

// ledgerOf returns the ledger of a database that applied the first k migrations of ms (the rows beyond the
// binary's are made up, with the given compatible_from) and with which each row of ms is the binary's own.
func ledgerOf(ms []Migration, k int, beyond func(version int) int) []Applied {
	var out []Applied
	for v := 1; v <= k; v++ {
		a := Applied{Version: v, AppliedAt: time.Unix(int64(v), 0)}
		if v <= len(ms) {
			a.Name, a.Checksum, a.CompatibleFrom = ms[v-1].Name, ms[v-1].Checksum, ms[v-1].CompatibleFrom
		} else {
			a.Name, a.Checksum, a.CompatibleFrom = fmt.Sprintf("later%d", v), fmt.Sprintf("%064x", v), beyond(v)
		}
		out = append(out, a)
	}
	return out
}

// TestAcceptNewerSchema is T-1255: the table of section 5.9. With n migrations in the binary and k rows in the
// ledger: k < n is older; k = n is equal; k > n is accepted, with Ahead = k - n, when every row beyond the
// binary's has 0 < K <= n, and is ErrSchemaNewer when one has NULL or a higher K; the rows of the binary are
// still compared first.
func TestAcceptNewerSchema(t *testing.T) {
	t.Parallel()
	ms, err := Load(fsOf(tree(18, "-- pandokos:compatible-from 18\nSELECT 18;\n")), "sql")
	if err != nil {
		t.Fatal(err)
	}
	n := len(ms)
	own := func(int) int { return n } // a later migration that every binary of schema n may run on
	cases := []struct {
		name   string
		k      int
		beyond func(int) int
		edit   func([]Applied)
		want   error
		ahead  int
	}{
		{name: "equal", k: n, beyond: own},
		{name: "older", k: n - 1, beyond: own, want: ErrSchemaOlder},
		{name: "one ahead, compatible", k: n + 1, beyond: own, ahead: 1},
		{name: "three ahead, each compatible", k: n + 3, beyond: own, ahead: 3},
		{name: "one ahead, compatible from a lower version", k: n + 1, beyond: func(int) int { return 3 }, ahead: 1},
		{name: "one ahead, NULL", k: n + 1, beyond: func(int) int { return 0 }, want: ErrSchemaNewer},
		{name: "one ahead, K above the binary's schema", k: n + 1, beyond: func(v int) int { return v }, want: ErrSchemaNewer},
		{name: "two ahead, the second only for its own binaries", k: n + 2, beyond: func(v int) int {
			if v == n+2 {
				return v
			}
			return n
		}, want: ErrSchemaNewer},
		{name: "two ahead, the first only for its own binaries", k: n + 2, beyond: func(v int) int {
			if v == n+1 {
				return v
			}
			return n
		}, want: ErrSchemaNewer},
		{name: "ahead and an own row changed", k: n + 1, beyond: own, edit: func(a []Applied) { a[3].Checksum = strings.Repeat("0", 64) }, want: ErrChecksum},
		{name: "ahead and an own row renamed", k: n + 1, beyond: own, edit: func(a []Applied) { a[3].Name = "other" }, want: ErrChecksum},
		{name: "ahead and a gap", k: n + 2, beyond: own, edit: func(a []Applied) { a[n].Version++ }, want: ErrLedger},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rows := ledgerOf(ms, c.k, c.beyond)
			if c.edit != nil {
				c.edit(rows)
			}
			ahead, err := Check(context.Background(), ledgerQuerier{rows}, ms)
			if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Fatalf("Check: err = %v, want %v", err, c.want)
			}
			if err == nil && ahead != c.ahead {
				t.Errorf("Check: ahead = %d, want %d", ahead, c.ahead)
			}
			if err != nil && ahead != 0 {
				t.Errorf("Check: ahead = %d with an error, want 0", ahead)
			}
			st, serr := ReadStatus(context.Background(), ledgerQuerier{rows}, ms)
			if c.want == nil || errors.Is(c.want, ErrSchemaOlder) {
				if serr != nil {
					t.Fatalf("ReadStatus: %v", serr)
				}
				if st.Ahead != c.ahead || st.Version != c.k || st.Want != n {
					t.Errorf("ReadStatus: %+v, want Ahead %d, Version %d, Want %d", st, c.ahead, c.k, n)
				}
			} else if !errors.Is(serr, c.want) {
				t.Errorf("ReadStatus: err = %v, want %v", serr, c.want)
			}
		})
	}
	t.Run("the message of a newer schema is the one of today", func(t *testing.T) {
		_, err := Check(context.Background(), ledgerQuerier{ledgerOf(ms, n+1, func(int) int { return 0 })}, ms)
		if err == nil || !strings.Contains(err.Error(), "upgrade Pandokos") {
			t.Errorf("the refusal does not say to upgrade: %v", err)
		}
	})
}
