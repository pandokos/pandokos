package queries_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/test/dbtest"
)

const (
	planMonths   = 6    // full months of ledger before the current one
	planPerMonth = 4000 // records of each of them
)

// planLedger writes planPerMonth records, evenly spread, in each of the planMonths months before
// the current one, rolls all of them up and analyzes the tables. It returns the first instant of
// the current month.
func planLedger(t *testing.T, d *dbtest.Database, id tenant.ID) time.Time {
	t.Helper()
	c := planContext(t)
	now := time.Now().UTC()
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	// The partition of the month before this one exists; those of the older months are made here.
	for i := 2; i <= planMonths; i++ {
		d.OldPartition(t, this.AddDate(0, -i, 0))
	}
	tx, err := d.SharedSuper(t).Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	// No trigger: the records write no event.
	if _, err := tx.Exec(c, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= planMonths; i++ {
		from := this.AddDate(0, -i, 0)
		step := this.AddDate(0, -i+1, 0).Sub(from) / planPerMonth
		if _, err := tx.Exec(c, `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, recorded_at, request_id,
				principal_kind, principal_id, provider, api_family, operation, model, outcome, duration_ms,
				input_source, output_source, input_tokens, output_tokens, cost_status)
			SELECT $1::uuid, pandokos.uuid_v7(), a.at, a.at + interval '1 second', md5(g::text), 'service_account',
				md5('account-' || (g % 5))::uuid::text, 'openai', 'openai', 'chat.completions', 'model-' || (g % 3), 'ok', 1,
				'provider', 'provider', 10, 5, 'none'
			FROM generate_series(0, $2::int - 1) g,
				LATERAL (SELECT $3::timestamptz + g * make_interval(secs => $4) AS at) a`,
			id.String(), planPerMonth, from, step.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(c); err != nil {
		t.Fatal(err)
	}
	roll := &reports.Rollup{DB: d.Open(t, store.RoleWorker), Interval: time.Minute, Logger: slog.New(slog.DiscardHandler)}
	for range 10 {
		if err := roll.Pass(c); err != nil {
			t.Fatal(err)
		}
		if roll.Stats().Lag <= 2*time.Minute {
			break
		}
	}
	if lag := roll.Stats().Lag; lag > 2*time.Minute {
		t.Fatalf("the rollup is %v behind", lag)
	}
	if _, err := d.SharedSuper(t).Exec(c, `ANALYZE pandokos.usage_record, pandokos.usage_rollup, pandokos.usage_rollup_state`); err != nil {
		t.Fatal(err)
	}
	return this
}

type planNode struct {
	Relation      string     `json:"Relation Name"`
	Loops         float64    `json:"Actual Loops"`
	Rows          float64    `json:"Actual Rows"`
	ByFilter      float64    `json:"Rows Removed by Filter"`
	ByJoinFilter  float64    `json:"Rows Removed by Join Filter"`
	ByIndexReread float64    `json:"Rows Removed by Index Recheck"`
	Plans         []planNode `json:"Plans"`
}

// ledgerReads adds to read the rows that the nodes on partitions of the ledger read, by partition,
// for the partitions that ran.
func ledgerReads(n planNode, read map[string]float64) {
	if strings.HasPrefix(n.Relation, "usage_record_") && n.Loops > 0 {
		read[n.Relation] += (n.Rows + n.ByFilter + n.ByJoinFilter + n.ByIndexReread) * n.Loops
	}
	for _, p := range n.Plans {
		ledgerReads(p, read)
	}
}

// explainingTx runs the report's statement under EXPLAIN ANALYZE, as a custom plan or, prepared, as
// the generic plan that a connection may keep after some executions.
type explainingTx struct {
	store.Tx
	generic bool
	out     *[]byte
}

var errPlanTaken = fmt.Errorf("plan taken")

func (e explainingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	const explain = "EXPLAIN (ANALYZE, FORMAT JSON) "
	if !e.generic {
		if err := e.QueryRow(ctx, explain+sql, args...).Scan(e.out); err != nil {
			return nil, err
		}
		return nil, errPlanTaken
	}
	lits := make([]string, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case []time.Time:
			s := make([]string, len(v))
			for j, b := range v {
				s[j] = `"` + b.UTC().Format("2006-01-02 15:04:05.999999Z07:00") + `"`
			}
			lits[i] = "'{" + strings.Join(s, ",") + "}'"
		case string:
			lits[i] = "'" + v + "'" // the test passes no quote
		default:
			lits[i] = fmt.Sprint(v)
		}
	}
	for _, q := range []string{"SET LOCAL plan_cache_mode = force_generic_plan", "PREPARE usage_report_plan AS " + sql} {
		if _, err := e.Exec(ctx, q); err != nil {
			return nil, err
		}
	}
	if err := e.QueryRow(ctx, explain+"EXECUTE usage_report_plan("+strings.Join(lits, ", ")+")").Scan(e.out); err != nil {
		return nil, err
	}
	if _, err := e.Exec(ctx, "DEALLOCATE usage_report_plan"); err != nil {
		return nil, err
	}
	return nil, errPlanTaken
}

// TestUsageReportReadsOnlyItsPeriod: with a ledger of several months, all of it in the rollup, the
// report of one month reads no record of the ledger and runs no partition of an earlier month; a
// period that cuts hours reads the records of those hours only. The later partitions are searched
// by the index of the time of recording, for records that the rollup does not hold yet.
func TestUsageReportReadsOnlyItsPeriod(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	tid := d.SeedTenant(t, "plan")
	c := planContext(t)
	this := planLedger(t, d, tid)
	admin := d.Open(t, store.RoleAdmin)
	from, to := this.AddDate(0, -3, 0), this.AddDate(0, -2, 0)
	partition := fmt.Sprintf("usage_record_y%04dm%02d", from.Year(), int(from.Month()))
	perHour := float64(planPerMonth)/to.Sub(from).Hours() + 1

	for _, tc := range []struct {
		name    string
		bounds  []time.Time
		maxRead float64
	}{
		{"a month", []time.Time{from, to}, 0},
		{"a month by two halves", []time.Time{from, from.AddDate(0, 0, 14), to}, 0},
		// Three cut hours: the first, the one of the middle boundary and the last.
		{"a month with cut hours", []time.Time{from.Add(30 * time.Minute), from.AddDate(0, 0, 14).Add(30 * time.Minute), to.Add(-30 * time.Minute)}, 3 * perHour},
		{"inside one hour", []time.Time{from.Add(10 * time.Minute), from.Add(40 * time.Minute)}, perHour},
	} {
		for _, generic := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, generic plan %v", tc.name, generic), func(t *testing.T) {
				var out []byte
				err := admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
					_, err := queries.New(explainingTx{tx, generic, &out}).UsageReport(c, queries.UsageReportParams{ByModel: true, MaxRows: 1000, Bounds: tc.bounds})
					return err
				})
				if err != errPlanTaken { //nolint:errorlint // WithTenant returns the error of the function
					t.Fatal(err)
				}
				var plans []struct{ Plan planNode }
				if err := json.Unmarshal(out, &plans); err != nil || len(plans) != 1 {
					t.Fatalf("plan: %v\n%s", err, out)
				}
				read := map[string]float64{}
				ledgerReads(plans[0].Plan, read)
				total := 0.0
				for p, n := range read {
					total += n
					// The names of the monthly partitions are in the order of their months.
					if p != partition && (n > 0 || p < partition && p != "usage_record_default") {
						t.Errorf("the partition %s, outside the period, was read (%.0f rows)", p, n)
					}
				}
				if total > tc.maxRead {
					t.Errorf("%.0f rows of the ledger were read, want at most %.0f", total, tc.maxRead)
				}
				if t.Failed() {
					t.Logf("plan:\n%s", out)
				}
			})
		}
	}
}
