//go:build load

package load_test

// A cold start with many tenants calling at once, and a burst of calls on one key that no cache holds. The lookups are
// counted by the database, in pg_stat_statements. The product exposes no figure of the waits for a connection of its
// pools, so none is printed.

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/load/hist"
)

const (
	// The lookups that find the tenant of a key, one for each call that does not find the key in the cache.
	keyLookup = "LookupVirtualKeyTenant"
	// Over both, one lookup at a time for a key is worth proposing.
	manyLookups = 20
	slowCall    = 100_000_000 // ns
)

func coldStart(t *testing.T, x *experiment) {
	n, together, runs := 500, 200, runsPerSetup
	if x.short {
		n, together, runs = 50, 40, 1
	}
	w := x.world(t, worldOptions{})
	tenants := w.seed(t, n+1, w.localKeys(t))
	warm, tenants := tenants[n], tenants[:n]
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		if _, err := c.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
			t.Fatal(err)
		}
	})
	body := chat(text2KB, false)

	for _, one := range []bool{false, true} {
		name := strconv.Itoa(n) + " tenants at once, after a start"
		if one {
			name = strconv.Itoa(together) + " calls at once on one key that is not cached"
		}
		times := &hist.Hist{}
		lookups := map[string]int64{}
		var most, failed int64
		for range runs {
			w.restart(t)
			callers := seededCallers(body, tenants, w.through())
			if one {
				// The catalogue is loaded by the call of another tenant; the key of the burst is not.
				w.awaitStatus(t, w.through(), warm.key)
				callers = slices.Repeat(callers[:1], together)
			}
			w.resetStatements(t)
			r := burst(t, nil, callers, 0)
			times.Merge(r.times)
			failed += r.failed()
			for statement, calls := range w.statements(t) {
				lookups[statement] += calls
				if statement == keyLookup {
					most = max(most, calls)
				}
			}
		}
		p99 := times.Quantile(0.99)
		verdict := "no"
		if one && most > manyLookups && p99 > slowCall {
			verdict = "yes"
		}
		if !one {
			verdict = "-"
		}
		x.table(t, "calls", []string{"Case", "Runs", "Calls", "Failed", "p50 (ms)", "p99 (ms)", "Highest (ms)", "Lookups of a key, most in a run", "Over 20 lookups for one key and p99 over 100 ms"},
			[]string{name, strconv.Itoa(runs), strconv.FormatInt(times.Count()+failed, 10), strconv.FormatInt(failed, 10), msText(times.Quantile(0.5)),
				msText(p99), msText(times.Max()), strconv.FormatInt(most, 10), verdict})
		var names []string
		for statement := range lookups {
			names = append(names, statement)
		}
		slices.Sort(names)
		for _, statement := range names {
			x.table(t, "statements", []string{"Case", "Statement", "Calls of the database in all runs"}, []string{name, statement, strconv.FormatInt(lookups[statement], 10)})
		}
		if failed > 0 {
			t.Errorf("%s: %d calls failed", name, failed)
		}
	}
}

func (w *world) resetStatements(t *testing.T) {
	t.Helper()
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		if _, err := c.Exec(ctx, "SELECT pg_stat_statements_reset(0, (SELECT oid FROM pg_database WHERE datname = current_database()), 0)"); err != nil {
			t.Fatal(err)
		}
	})
}

// statements is how many times each named query of the product ran in the database of the installation since the reset.
func (w *world) statements(t *testing.T) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		rows, err := c.Query(ctx, `SELECT substring(query from '-- name: (\w+)'), sum(calls)::bigint FROM pg_stat_statements
			WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND query LIKE '%-- name: %' GROUP BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var calls int64
			if err := rows.Scan(&name, &calls); err != nil {
				t.Fatal(err)
			}
			out[name] = calls
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	})
	return out
}
