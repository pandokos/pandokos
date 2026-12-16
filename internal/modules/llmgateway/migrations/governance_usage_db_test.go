package migrations_test

import (
	"context"
	"io"
	"log/slog"
	"math/big"
	"sort"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/dbtest"
)

// usageWorld is a world whose tenants have a rolled-up ledger: a and b of the organization, c of the other one.
func usageWorld(t *testing.T) (*world, time.Time) {
	t.Helper()
	w := newWorld(t)
	d := w.d
	d.SeedModel(t, "openai", "gov-usage-1")
	d.SeedModel(t, "openai", "gov-usage-2")
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-48 * time.Hour)
	seed := func(tn tenant.ID, rows ...dbtest.UsageRow) {
		for i := range rows {
			rows[i].RecordedAt = time.Now().Add(-30 * time.Minute)
		}
		d.SeedUsage(t, tn, rows...)
	}
	seed(w.a,
		dbtest.UsageRow{StartedAt: day.Add(10*time.Hour + 5*time.Minute), Model: "gov-usage-1", InputTokens: 100, OutputTokens: 10, Cost: "0.50", Currency: "EUR"},
		dbtest.UsageRow{StartedAt: day.Add(10*time.Hour + 20*time.Minute), Model: "gov-usage-1", InputTokens: 200, OutputTokens: 20, Cost: "1.00", Currency: "EUR"},
		dbtest.UsageRow{StartedAt: day.Add(14 * time.Hour), Model: "gov-usage-2", InputTokens: 7, OutputTokens: 3},
		dbtest.UsageRow{StartedAt: day.Add(26 * time.Hour), Model: "gov-usage-1", InputTokens: 1, OutputTokens: 1, Cost: "0.25", Currency: "EUR"})
	seed(w.b,
		dbtest.UsageRow{StartedAt: day.Add(10*time.Hour + 30*time.Minute), Model: "gov-usage-1", InputTokens: 300, OutputTokens: 30, Cost: "2.00", Currency: "EUR"},
		dbtest.UsageRow{StartedAt: day.Add(11 * time.Hour), Model: "gov-usage-1", InputTokens: 5, OutputTokens: 5, Cost: "3.00", Currency: "USD"})
	seed(w.c,
		dbtest.UsageRow{StartedAt: day.Add(10 * time.Hour), Model: "gov-usage-1", InputTokens: 1000, OutputTokens: 100, Cost: "9.00", Currency: "EUR"})
	roll := &reports.Rollup{DB: w.worker, Interval: time.Minute, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := roll.Pass(gctx(t)); err != nil {
		t.Fatal(err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.usage_rollup`); n == 0 {
		t.Fatal("the rollup holds no row: the test would prove nothing")
	}
	return w, day
}

type totalRow struct {
	Owner, Period, Provider, Model, Currency string
	Requests, Input, Output, Unpriced        int64
	Cost                                     string
	CompleteUntil                            *time.Time
}

func readTotals(c context.Context, t *testing.T, tx store.Tx, sql string, args ...any) ([]totalRow, []string) {
	t.Helper()
	rows, err := tx.Query(c, sql, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	defer rows.Close()
	var cols []string
	for _, f := range rows.FieldDescriptions() {
		cols = append(cols, f.Name)
	}
	var out []totalRow
	for rows.Next() {
		var r totalRow
		var period time.Time
		if err := rows.Scan(&r.Owner, &period, &r.Provider, &r.Model, &r.Currency, &r.Requests, &r.Input, &r.Output, &r.Cost, &r.Unpriced, &r.CompleteUntil); err != nil {
			t.Fatal(err)
		}
		r.Period = period.UTC().Format(time.RFC3339)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out, cols
}

const orgReport = `SELECT tenant_id::text, period_start, provider, model, currency, requests, input_tokens, output_tokens, cost::text, unpriced_requests, complete_until
	FROM pandokos.organization_usage_report($1, $2, $3) ORDER BY 1, 2, 3, 4, 5`
const platformReport = `SELECT organization_id::text, period_start, provider, model, currency, requests, input_tokens, output_tokens, cost::text, unpriced_requests, complete_until
	FROM pandokos.platform_usage_report($1, $2, $3, $4::uuid) ORDER BY 1, 2, 3, 4, 5`

// T-1539 is the totals of usage: an organization's rows are per own tenant, the platform's are per organization with two
// tenants summed into one, the filter, the periods, complete_until, the refusals of scope, the tenant setting that the
// functions restore, and the inner functions that nobody executes.
func TestUsageTotals(t *testing.T) {
	t.Parallel()
	w, day := usageWorld(t)
	from, to := day, day.Add(72*time.Hour)

	t.Run("an organization reads one row per own tenant", func(t *testing.T) {
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			rows, cols := readTotals(c, t, tx, orgReport, from, to, "day")
			for _, col := range cols {
				if col == "principal_id" || col == "key_id" || col == "organization_id" {
					t.Errorf("the report has the column %s", col)
				}
			}
			byKey := map[string]totalRow{}
			for _, r := range rows {
				if r.Owner == w.c.String() {
					t.Errorf("a row of a tenant of another organization: %+v", r)
				}
				byKey[r.Owner+"|"+r.Period+"|"+r.Model+"|"+r.Currency] = r
			}
			d1 := day.Format(time.RFC3339)
			if r := byKey[w.a.String()+"|"+d1+"|gov-usage-1|EUR"]; r.Requests != 2 || r.Input != 300 || r.Output != 30 || !decimalIs(r.Cost, "1.5") {
				t.Errorf("tenant a, day 1, model 1: %+v", r)
			}
			if r := byKey[w.a.String()+"|"+d1+"|gov-usage-2|"]; r.Requests != 1 || r.Input != 7 {
				t.Errorf("tenant a, day 1, model 2: %+v", r)
			}
			if r := byKey[w.b.String()+"|"+d1+"|gov-usage-1|USD"]; r.Requests != 1 {
				t.Errorf("tenant b keeps its own currency on its own row: %+v", r)
			}
			if len(rows) != 5 {
				t.Errorf("%d rows, want 5: %+v", len(rows), rows)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("the platform reads one row per organization and no tenant", func(t *testing.T) {
		err := w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			rows, cols := readTotals(c, t, tx, platformReport, from, to, "day", nil)
			for _, col := range cols {
				if col == "tenant_id" || col == "principal_id" || col == "key_id" {
					t.Errorf("the platform's report has the column %s", col)
				}
			}
			var orgEUR *totalRow
			orgs := map[string]bool{}
			for i, r := range rows {
				orgs[r.Owner] = true
				if r.Owner == w.org.String() && r.Model == "gov-usage-1" && r.Currency == "EUR" && r.Period == day.Format(time.RFC3339) {
					orgEUR = &rows[i]
				}
			}
			if len(orgs) != 2 || orgs[w.a.String()] || orgs[w.b.String()] || orgs[w.c.String()] {
				t.Errorf("owners of the rows: %v, want the two organizations", orgs)
			}
			if orgEUR == nil || orgEUR.Requests != 3 || orgEUR.Input != 600 || orgEUR.Output != 60 {
				t.Errorf("the two tenants of the organization are not summed into one row: %+v", orgEUR)
			}
			filtered, _ := readTotals(c, t, tx, platformReport, from, to, "day", w.other.String())
			for _, r := range filtered {
				if r.Owner != w.other.String() {
					t.Errorf("the filter lets %s through", r.Owner)
				}
			}
			if len(filtered) != 1 {
				t.Errorf("%d rows for the other organization, want 1", len(filtered))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("periods", func(t *testing.T) {
		count := func(period string) int {
			var n int
			err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
				rows, _ := readTotals(c, t, tx, orgReport, from, to, period)
				n = len(rows)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if h, dd, m, tot := count("hour"), count("day"), count("month"), count("total"); h < dd || dd < m || m < tot || tot == 0 {
			t.Errorf("rows by hour %d, day %d, month %d, total %d: each coarser period has no more rows", h, dd, m, tot)
		}
		for what, args := range map[string][]any{
			"a range of more than 400 days": {from, from.Add(401 * 24 * time.Hour), "day"},
			"an empty range":                {to, from, "day"},
			"an unknown period":             {from, to, "week"},
			"no period":                     {from, to, nil},
		} {
			err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
				var n int
				return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_usage_report($1, $2, $3)`, args...).Scan(&n)
			})
			wantState(t, what, err, "23514", "")
		}
	})

	t.Run("complete_until is the lowest watermark of the tenants read", func(t *testing.T) {
		early := time.Now().UTC().Truncate(time.Hour).Add(-10 * time.Hour)
		w.d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(c, `UPDATE pandokos.usage_rollup_state SET watermark = $2 WHERE tenant_id = $1::uuid`, w.b.String(), early); err != nil {
				t.Fatal(err)
			}
		})
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			rows, _ := readTotals(c, t, tx, orgReport, from, to, "day")
			for _, r := range rows {
				if r.CompleteUntil == nil || !r.CompleteUntil.Equal(early) {
					t.Errorf("complete_until %v, want %v", r.CompleteUntil, early)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("the scopes", func(t *testing.T) {
		err := w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_usage_report($1, $2, 'day')`, from, to).Scan(&n)
		})
		wantState(t, "organization report in platform scope", err, "42501", "")
		err = w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.platform_usage_report($1, $2, 'day', NULL)`, from, to).Scan(&n)
		})
		wantState(t, "platform report in an organization session", err, "42501", "")
		err = w.inTenant(w.admin, w.a, func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.platform_usage_report($1, $2, 'day', NULL)`, from, to).Scan(&n)
		})
		wantState(t, "platform report in a tenant session", err, "42501", "")
		err = w.inTenant(w.gateway, w.a, func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_usage_report($1, $2, 'day')`, from, to).Scan(&n)
		})
		wantState(t, "organization report for the gateway role", err, "42501", "")
	})

	t.Run("the tenant setting is restored and the inner functions are not executable", func(t *testing.T) {
		err := w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			var before, after *string
			if err := tx.QueryRow(c, `SELECT NULLIF(pg_catalog.current_setting('app.tenant_id', true), '')`).Scan(&before); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.platform_usage_report($1, $2, 'day', NULL)`, from, to).Scan(&n); err != nil {
				return err
			}
			if err := tx.QueryRow(c, `SELECT NULLIF(pg_catalog.current_setting('app.tenant_id', true), '')`).Scan(&after); err != nil {
				return err
			}
			if (before == nil) != (after == nil) || (before != nil && *before != *after) {
				t.Errorf("app.tenant_id was %v before the report and %v after", before, after)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, db := range []*store.DB{w.admin, w.worker, w.gateway} {
			for _, sql := range []string{
				`SELECT count(*)::int FROM pandokos.tenant_usage_totals($1::uuid, now() - interval '1 day', now(), 'day')`,
				`SELECT count(*)::int FROM pandokos.tenant_usage_for_limits($1::uuid, now() - interval '1 day', now(), now())`,
			} {
				err := db.WithTenant(gctx(t), w.a, func(c context.Context, tx store.Tx) error {
					var n int
					return tx.QueryRow(c, sql, w.a.String()).Scan(&n)
				})
				wantState(t, string(db.Role())+": "+sql, err, "42501", "")
			}
		}
	})
}

// T-1540 is organization_usage_for_limits: it equals the sum of the tenants' ledger query across the rollup watermark,
// by minute, provider, model and currency, without principal and key; and only the worker and the admin role (the capability
// check), in an organization session, may call it.
func TestOrganizationUsageForLimits(t *testing.T) {
	t.Parallel()
	w, day := usageWorld(t)
	now := time.Now().UTC()
	// Records that arrived after the last pass of the rollup: they lie beyond the watermark.
	var wm time.Time
	w.d.SuperQueryRow(t, `SELECT min(watermark) FROM pandokos.usage_rollup_state`, &wm)
	w.d.SeedUsage(t, w.a, dbtest.UsageRow{StartedAt: day.Add(10*time.Hour + 40*time.Minute), RecordedAt: wm, Model: "gov-usage-1", InputTokens: 11, OutputTokens: 1, Cost: "0.10", Currency: "EUR"})
	w.d.SeedUsage(t, w.b, dbtest.UsageRow{StartedAt: now.Add(-5 * time.Minute), Model: "gov-usage-2", InputTokens: 4, OutputTokens: 4, Cost: "0.40", Currency: "EUR"})
	from, liveFrom, to := day.Add(-2*time.Hour), now.Add(-12*time.Minute), now.Add(time.Minute)

	type key struct {
		minute                    int64
		provider, model, currency string
	}
	type sum struct{ requests, tokens, cost *big.Rat }
	add := func(m map[key]*sum, k key, requests int64, tokens, cost string) {
		s := m[k]
		if s == nil {
			s = &sum{new(big.Rat), new(big.Rat), new(big.Rat)}
			m[k] = s
		}
		s.requests.Add(s.requests, new(big.Rat).SetInt64(requests))
		for dst, text := range map[*big.Rat]string{s.tokens: tokens, s.cost: cost} {
			v, ok := new(big.Rat).SetString(text)
			if !ok {
				t.Fatalf("not a number: %q", text)
			}
			dst.Add(dst, v)
		}
	}
	want := map[key]*sum{}
	for _, tn := range []tenant.ID{w.a, w.b} {
		var ref []queries.AggregateUsageForLimitsFromLedgerRow
		err := w.worker.WithTenant(gctx(t), tn, func(c context.Context, tx store.Tx) error {
			var err error
			ref, err = queries.New(tx).AggregateUsageForLimitsFromLedger(c, queries.AggregateUsageForLimitsFromLedgerParams{FromTime: from, LiveFrom: liveFrom, ToTime: to})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range ref {
			add(want, key{r.Minute, r.ProviderID, r.ModelID, r.Currency}, r.Requests, r.Tokens, r.Cost)
		}
	}
	got := map[key]*sum{}
	err := w.inOrgOn(w.worker, w.org, func(c context.Context, tx store.Tx) error {
		rows, err := tx.Query(c, `SELECT minute, provider_id, model_id, currency, requests, tokens::text, cost::text FROM pandokos.organization_usage_for_limits($1, $2, $3)`, from, liveFrom, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k key
			var requests int64
			var tokens, cost string
			if err := rows.Scan(&k.minute, &k.provider, &k.model, &k.currency, &requests, &tokens, &cost); err != nil {
				return err
			}
			add(got, k, requests, tokens, cost)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	var keys []key
	for k := range want {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].minute < keys[j].minute })
	if len(want) == 0 || len(got) != len(want) {
		t.Fatalf("%d groups, the ledgers of the tenants give %d", len(got), len(want))
	}
	for _, k := range keys {
		g := got[k]
		if g == nil || g.requests.Cmp(want[k].requests) != 0 || g.tokens.Cmp(want[k].tokens) != 0 || g.cost.Cmp(want[k].cost) != 0 {
			t.Errorf("group %+v: %v, the tenants' ledgers give %v", k, g, want[k])
		}
	}

	call := func(what string, db *store.DB, scope string, code string) {
		t.Helper()
		run := func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_usage_for_limits($1, $2, $3)`, from, liveFrom, to).Scan(&n)
		}
		var err error
		switch scope {
		case "organization":
			err = w.inOrgOn(db, w.org, run)
		case "platform":
			err = w.inPlatform(db, run)
		case "tenant":
			err = w.inTenant(db, w.a, run)
		}
		if code == "" {
			if err != nil {
				t.Errorf("%s: %v, want it to succeed", what, err)
			}
			return
		}
		wantState(t, what, err, code, "")
	}
	call("the admin role in an organization session", w.admin, "organization", "")
	call("the admin role in a tenant session", w.admin, "tenant", "42501")
	call("the admin role in platform scope", w.admin, "platform", "42501")
	call("the gateway role", w.gateway, "tenant", "42501")
	call("the worker in platform scope", w.worker, "platform", "42501")
	call("the worker in a tenant session", w.worker, "tenant", "42501")
}

func (w *world) inOrgOn(db *store.DB, org interface{ String() string }, fn func(c context.Context, tx store.Tx) error) error {
	w.t.Helper()
	id := w.org
	if org.String() == w.other.String() {
		id = w.other
	}
	return db.WithOrganization(gctx(w.t), id, fn)
}

func decimalIs(got, want string) bool {
	g, ok1 := new(big.Rat).SetString(got)
	w, ok2 := new(big.Rat).SetString(want)
	return ok1 && ok2 && g.Cmp(w) == 0
}
