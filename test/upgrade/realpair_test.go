//go:build upgrade

package upgrade

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// catalog is every column, function, policy and constraint of the schema, one line each, read as the superuser.
func catalog(t *testing.T, d *dbtest.Database) string {
	t.Helper()
	var out string
	if err := d.Super(t).QueryRow(testCtx(), `
		SELECT string_agg(line, E'\n' ORDER BY line) FROM (
			SELECT 'column ' || table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable AS line
			  FROM information_schema.columns WHERE table_schema = 'pandokos'
			UNION ALL
			SELECT 'function ' || p.oid::regprocedure::text || ' ' || md5(p.prosrc)
			  FROM pg_proc p WHERE p.pronamespace = 'pandokos'::regnamespace
			UNION ALL
			SELECT 'policy ' || tablename || ' ' || policyname || ' ' || coalesce(qual, '') || ' ' || coalesce(with_check, '')
			  FROM pg_policies WHERE schemaname = 'pandokos'
			UNION ALL
			SELECT 'constraint ' || conrelid::regclass::text || ' ' || conname || ' ' || pg_get_constraintdef(oid)
			  FROM pg_constraint WHERE connamespace = 'pandokos'::regnamespace
		) x`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestRealPairDoesNotRoll is T-2112: on a world of the previous release, "migrate --rolling-only" of this tree
// refuses with exit 3, naming 0045, and changes neither the ledger nor the catalog; the migrations above the pin
// whose header is their own version are exactly 45, 46, 56 and 57, and that is why pairs() has no real pair. When a later
// release adds only rolling migrations above a new pin, the list is empty and the real pair is back: this test
// fails until someone says so.
func TestRealPairDoesNotRoll(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	(&Procedure{Old: w.inst.Bin, DB: w.db, Env: w.env, Canaries: w.inst.Canaries}).Prepare(t)
	prev := neededVersion(t, w.inst.Bin)
	if prev < 18 {
		t.Fatalf("the pinned release needs schema %d: it does not read the compatibility header", prev)
	}

	var own []int
	for _, id := range treeMigrations(t) {
		if v := migrationVersion(t, id); v > prev && compatibleFrom(t, id) == v {
			own = append(own, v)
		}
	}
	if want := []int{45, 46, 56, 57}; !slices.Equal(own, want) {
		t.Errorf("the migrations above the pin whose header is their own version are %v, want %v", own, want)
	}
	if ps := pairs(t); len(ps) != 1 || ps[0].name != "synthetic" {
		t.Errorf("%d pairs, want the synthetic one alone", len(ps))
	}

	ledgerBefore, catalogBefore := ledger(t, w.db), catalog(t, w.db)
	code, out, errs := instance.Build(t).WithCanaries(w.inst.Canaries).Run(t, w.env, "migrate", "--rolling-only")
	if code != 3 {
		t.Errorf("migrate --rolling-only: exit %d, want 3\n%s%s", code, out, errs)
	}
	if !strings.Contains(errs, "migration refused") || !strings.Contains(errs, "0045") {
		t.Errorf("the refusal does not say \"migration refused\" and name 0045\n%s%s", out, errs)
	}
	if got := ledger(t, w.db); !slices.Equal(got, ledgerBefore) {
		t.Errorf("the refusal changed the ledger:\n%s\nwas:\n%s", strings.Join(got, "\n"), strings.Join(ledgerBefore, "\n"))
	}
	if got := catalog(t, w.db); got != catalogBefore {
		t.Error("the refusal changed the catalog")
	}
}
