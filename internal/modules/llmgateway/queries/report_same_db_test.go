package queries_test

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// oneRangeReport is the report's statement as it was when it read the ledger with one condition
// that joins the ranges with OR: the reference of the property below.
const oneRangeReport = `WITH w0 AS (
    SELECT $8::timestamptz[] AS bounds,
           COALESCE((SELECT s.watermark FROM pandokos.usage_rollup_state s), '-infinity'::timestamptz) AS wm
), w1 AS (
    SELECT w0.bounds, w0.wm, w0.bounds[1] AS f, w0.bounds[cardinality(w0.bounds)] AS t,
           CASE WHEN date_bin('1 hour', w0.bounds[1], '2000-01-01 00:00:00+00') = w0.bounds[1] THEN w0.bounds[1]
                ELSE date_bin('1 hour', w0.bounds[1], '2000-01-01 00:00:00+00') + interval '1 hour' END AS lo0,
           date_bin('1 hour', w0.bounds[cardinality(w0.bounds)], '2000-01-01 00:00:00+00') AS hi0
      FROM w0
), w AS (
    SELECT w1.bounds, w1.wm, w1.f, w1.t,
           CASE WHEN w1.hi0 > w1.lo0 THEN w1.lo0 ELSE w1.f END AS lo,
           CASE WHEN w1.hi0 > w1.lo0 THEN w1.hi0 ELSE w1.f END AS hi
      FROM w1
), d AS (
    SELECT COALESCE(array_agg(DISTINCT date_bin('1 hour', b, '2000-01-01 00:00:00+00')), '{}')::timestamptz[] AS dirty
      FROM w, unnest(w.bounds) AS b
     WHERE date_bin('1 hour', b, '2000-01-01 00:00:00+00') <> b
       AND date_bin('1 hour', b, '2000-01-01 00:00:00+00') >= w.lo
       AND date_bin('1 hour', b, '2000-01-01 00:00:00+00') < w.hi
), parts AS (
    SELECT r.hour AS at, r.provider, r.model, r.model_id, r.principal_kind, r.principal_id, r.key_id, r.currency,
           r.price_source, r.outcome, r.requests, r.input_tokens, r.output_tokens, r.cache_read_tokens,
           r.cache_write_tokens, r.reasoning_tokens, r.estimated_input_tokens, r.estimated_output_tokens, r.cost,
           r.cost_known, r.cost_unknown
      FROM pandokos.usage_rollup r, w, d
     WHERE r.hour >= w.lo AND r.hour < w.hi AND r.hour <> ALL (d.dirty)
    UNION ALL
    SELECT u.started_at, u.provider, u.model, COALESCE(u.model_id::text, ''), u.principal_kind, u.principal_id,
           u.key_id, COALESCE(u.currency, ''),
           COALESCE(u.price_source, CASE WHEN u.price_version_id IS NOT NULL THEN 'catalogue' END, ''), u.outcome, 1,
           COALESCE(u.input_tokens, 0), COALESCE(u.output_tokens, 0), COALESCE(u.cache_read_tokens, 0),
           COALESCE(u.cache_write_tokens, 0), COALESCE(u.reasoning_tokens, 0), COALESCE(u.estimated_input_tokens, 0),
           COALESCE(u.estimated_output_tokens, 0), COALESCE(u.cost, 0), (u.cost IS NOT NULL)::integer,
           (u.cost_status = 'unknown')::integer
      FROM pandokos.usage_record u, w, d
     WHERE (u.started_at >= w.f AND u.started_at < w.lo)
        OR (u.started_at >= w.hi AND u.started_at < w.t)
        OR (u.started_at >= w.lo AND u.started_at < w.hi
            AND (u.recorded_at >= w.wm OR date_bin('1 hour', u.started_at, '2000-01-01 00:00:00+00') = ANY (d.dirty)))
)
SELECT width_bucket(p.at, w.bounds)::integer AS period,
       (CASE WHEN $1::boolean THEN p.provider ELSE '' END)::text AS provider,
       (CASE WHEN $2::boolean THEN p.model ELSE '' END)::text AS model,
       (CASE WHEN $2::boolean THEN p.model_id ELSE '' END)::text AS model_id,
       (CASE WHEN $3::boolean THEN p.principal_kind ELSE '' END)::text AS principal_kind,
       (CASE WHEN $3::boolean THEN p.principal_id ELSE '' END)::text AS principal_id,
       (CASE WHEN $4::boolean THEN p.key_id ELSE '' END)::text AS key_id,
       p.currency, p.price_source,
       COALESCE(sum(p.requests) FILTER (WHERE p.outcome <> 'rejected_limit'), 0)::bigint AS requests,
       COALESCE(sum(p.requests) FILTER (WHERE p.outcome = 'ok'), 0)::bigint AS requests_ok,
       COALESCE(sum(p.requests) FILTER (WHERE p.outcome = 'rejected_limit'), 0)::bigint AS rejected_limit,
       sum(p.input_tokens)::bigint AS input_tokens, sum(p.output_tokens)::bigint AS output_tokens,
       sum(p.cache_read_tokens)::bigint AS cache_read_tokens, sum(p.cache_write_tokens)::bigint AS cache_write_tokens,
       sum(p.reasoning_tokens)::bigint AS reasoning_tokens,
       sum(p.estimated_input_tokens)::bigint AS estimated_input_tokens,
       sum(p.estimated_output_tokens)::bigint AS estimated_output_tokens,
       sum(p.cost)::numeric AS cost, sum(p.cost_known)::bigint AS cost_known, sum(p.cost_unknown)::bigint AS cost_unknown
  FROM parts p, w
 WHERE ($5::text = '' OR p.provider = $5::text)
   AND ($6::text = '' OR p.model = $6::text)
 GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9
 ORDER BY 1, 2, 3, 4, 5, 6, 7, 8, 9
 LIMIT $7::integer + 1
`

// sameGrid is the step of the times of the property: starts, times of recording, watermarks and
// boundaries are drawn from one grid, so that they are often equal.
const sameGrid = 10 * time.Minute

// TestUsageReportSameAsOneRange: for random ledgers, rollups, watermarks (none, -infinity, inside
// and outside the period), boundaries (on the hour or not, inside one hour, equal), dimensions and
// filters, the report gives the rows of the statement that read the ledger with one condition. The
// rollup need not agree with the ledger here: both statements read the same.
func TestUsageReportSameAsOneRange(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	rng := sameRand(t)
	admin := d.Open(t, store.RoleAdmin)
	now := time.Now().UTC()
	// Three days around the first instant of this month, so that two partitions are read.
	base := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Add(-36 * time.Hour)
	at := func() time.Time {
		v := base.Add(time.Duration(rng.Intn(int(72*time.Hour/sameGrid))) * sameGrid)
		switch rng.Intn(12) {
		case 0:
			v = v.Add(time.Microsecond)
		case 1:
			v = v.Add(-time.Microsecond)
		case 2, 3:
			v = v.Truncate(time.Hour)
		}
		return v
	}
	total, nonEmpty := 0, 0
	for round := range 6 {
		tid := d.SeedTenant(t, fmt.Sprintf("same-%d", round))
		recs := sameLedger(t, d, tid, rng, at)
		for i := range 80 {
			bounds := []time.Time{at()}
			switch rng.Intn(5) {
			case 0: // inside one hour
				from := bounds[0].Truncate(time.Hour).Add(time.Duration(rng.Intn(30)) * time.Minute)
				bounds = []time.Time{from, from.Add(time.Duration(rng.Intn(30)) * time.Minute)}
			default:
				for range 1 + rng.Intn(5) {
					bounds = append(bounds, at())
				}
				slices.SortFunc(bounds, time.Time.Compare)
			}
			wm := sameWatermark(t, d, tid, rng, at, recs, bounds)
			p := queries.UsageReportParams{ByProvider: rng.Intn(2) == 0, ByModel: rng.Intn(2) == 0, ByCaller: rng.Intn(2) == 0, ByKey: rng.Intn(2) == 0,
				MaxRows: 100000, Bounds: bounds}
			if rng.Intn(4) == 0 {
				p.Provider = []string{"openai", "anthropic"}[rng.Intn(2)]
			}
			if rng.Intn(4) == 0 {
				p.Model = fmt.Sprintf("model-%d", rng.Intn(3))
			}
			var got, want []queries.UsageReportRow
			if err := admin.WithTenant(planContext(t), tid, func(c context.Context, tx store.Tx) error {
				var err error
				if got, err = queries.New(tx).UsageReport(c, p); err != nil {
					return err
				}
				rows, err := tx.Query(c, oneRangeReport, p.ByProvider, p.ByModel, p.ByCaller, p.ByKey, p.Provider, p.Model, p.MaxRows, p.Bounds)
				if err != nil {
					return err
				}
				want, err = pgx.CollectRows(rows, pgx.RowToStructByPos[queries.UsageReportRow])
				return err
			}); err != nil {
				t.Fatal(err)
			}
			total++
			if len(want) > 0 {
				nonEmpty++
			}
			if g, w := fmt.Sprintf("%+v", got), fmt.Sprintf("%+v", want); g != w {
				t.Fatalf("round %d run %d, watermark %s, %+v:\n got %s\nwant %s", round, i, wm, p, g, w)
			}
		}
	}
	if nonEmpty < total/2 {
		t.Errorf("only %d of %d reports had rows: the property compares too little", nonEmpty, total)
	}
}

// planContext bounds the statements of the tests of the report's statement.
func planContext(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

// sameRecord is what the watermarks of the property need of a record of the ledger.
type sameRecord struct{ started, recorded time.Time }

// sameRand is the random source of the property; PANDOKOS_TEST_SEED replays a run.
func sameRand(t *testing.T) *rand.Rand {
	t.Helper()
	n := time.Now().UnixNano()
	if v, err := strconv.ParseInt(os.Getenv("PANDOKOS_TEST_SEED"), 10, 64); err == nil {
		n = v
	}
	t.Logf("seed %d (PANDOKOS_TEST_SEED replays it)", n)
	return rand.New(rand.NewSource(n))
}

func sameID(n int) string { return fmt.Sprintf("0192f0f0-0000-7000-8000-%012d", n) }

// sameLedger writes a random ledger and a random rollup of the tenant.
func sameLedger(t *testing.T, d *dbtest.Database, id tenant.ID, rng *rand.Rand, at func() time.Time) []sameRecord {
	t.Helper()
	pick := func(v ...string) string { return v[rng.Intn(len(v))] }
	recs := make([]sameRecord, 150)
	for i := range recs {
		recs[i] = sameRecord{started: at(), recorded: at()}
		var cost, currency, version any
		status := "none"
		if rng.Intn(2) == 0 {
			status, cost, currency, version = "known", fmt.Sprintf("%d.%06d", rng.Intn(9), rng.Intn(1000000)), pick("EUR", "USD"), sameID(9)
		}
		if _, err := d.SharedSuper(t).Exec(planContext(t), `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, recorded_at, request_id,
				principal_kind, principal_id, key_id, provider, api_family, operation, model, outcome, duration_ms, input_source, output_source,
				input_tokens, estimated_output_tokens, cost_status, cost, currency, price_version_id)
			VALUES ($1::uuid, pandokos.uuid_v7(), $2, $3, md5($4::text), 'service_account', $5, $6, $7, $7, 'chat.completions', $8, $9, 1,
				'provider', 'estimated', $10, $11, $12, $13::numeric, $14, $15::uuid)`,
			id.String(), recs[i].started, recs[i].recorded, strconv.Itoa(i), sameID(rng.Intn(2)), pick("", "tkeyaaaaaaaaaaaaa"),
			pick("openai", "anthropic"), pick("model-0", "model-1", "model-2"), pick("ok", "upstream_error", "rejected_limit"),
			rng.Intn(100), rng.Intn(100), status, cost, currency, version); err != nil {
			t.Fatal(err)
		}
	}
	for range 60 {
		if _, err := d.SharedSuper(t).Exec(planContext(t), `INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model,
				model_id, currency, price_source, outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
				reasoning_tokens, estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
			VALUES ($1::uuid, $2, 'service_account', $3, '', 'openai', $4, '', '', '', 'ok', true, $5, $6, 1, 0, 0, 0, 0, 0, 0, 0, 0)
			ON CONFLICT DO NOTHING`, id.String(), at().Truncate(time.Hour), sameID(rng.Intn(2)), fmt.Sprintf("model-%d", rng.Intn(3)),
			1+rng.Intn(1000), rng.Intn(1000)); err != nil {
			t.Fatal(err)
		}
	}
	return recs
}

// sameWatermark gives the tenant no rollup state, or a watermark, and says which.
func sameWatermark(t *testing.T, d *dbtest.Database, id tenant.ID, rng *rand.Rand, at func() time.Time, recs []sameRecord, bounds []time.Time) string {
	t.Helper()
	// The times of recording of the records of the hours of the boundaries: a watermark equal to one
	// of them tells the two sides of it apart.
	var cut []time.Time
	for _, r := range recs {
		for _, b := range bounds {
			if r.started.Truncate(time.Hour).Equal(b.Truncate(time.Hour)) {
				cut = append(cut, r.recorded)
			}
		}
	}
	conn := d.SharedSuper(t)
	if _, err := conn.Exec(planContext(t), `DELETE FROM pandokos.usage_rollup_state WHERE tenant_id = $1::uuid`, id.String()); err != nil {
		t.Fatal(err)
	}
	var wm string
	switch rng.Intn(8) {
	case 0:
		return "none (no state)"
	case 1:
		wm = "-infinity"
	case 2:
		wm = "infinity"
	case 3, 4, 5:
		if len(cut) > 0 {
			wm = cut[rng.Intn(len(cut))].Format(time.RFC3339Nano)
			break
		}
		fallthrough
	default:
		wm = at().Format(time.RFC3339Nano)
	}
	if _, err := conn.Exec(planContext(t), `INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) VALUES ($1::uuid, $2::text::timestamptz)`, id.String(), wm); err != nil {
		t.Fatal(err)
	}
	return wm
}
