//go:build load

package load_test

// year-of-usage: one tenant with the records of a year, its rollup, its reports, the counters of the month and its
// deletion, beside the calls of another tenant.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/report"
)

const (
	usageRows = 10_000_000
	// bytesPerRecord is what a record takes with its indexes (a probe: 578 MB for a million).
	bytesPerRecord = 600
	usageLimit     = 20 * time.Minute
	removalLimit   = 20 * time.Minute
	reportRuns     = 20
)

const usageSize = "SELECT COALESCE(sum(pg_total_relation_size(c.oid)), 0) FROM pg_class c WHERE c.relkind = 'r' AND c.relname LIKE 'usage\\_record%'"

func yearOfUsage(t *testing.T, x *experiment) {
	rows := x.rows(t, usageRows)
	// The deletion writes every record again and the log of the database may grow to 8 GB.
	need := int64(rows) * bytesPerRecord
	if free := x.freeBytes(t); free < 3*need {
		t.Fatalf("year-of-usage: %d records take about %.1f GB with their indexes, and the deletion writes them again: "+
			"three times that, %.1f GB, must be free on the disk of the database, and %.1f GB are. Nothing was made. "+
			"Free the disk or set ROWS lower.", rows, float64(need)/1e9, float64(3*need)/1e9, float64(free)/1e9)
	}
	ctx := limit(t, usageLimit)
	w := x.world(t, worldOptions{env: append(deletionEnv(), "PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s")})
	year := w.tenants.Add("year")
	beside := w.tenants.Add("beside")
	w.ready(t, beside.Key)
	config := map[string]string{"reports.rollup_interval": "10s", "tenant_deletion.grace_period": "0s", "tenant_deletion.interval": "10s"}
	size := fmt.Sprintf("%d records", rows)
	conn := w.db.Super(t)

	// The records are made while Pandokos is stopped, so that its rollup starts from the oldest of them.
	w.proc.Stop(t)
	w.proc = nil
	rec := x.record(t, "seed", size, config)
	ok := rec.check(ctx, t, "records made", usageLimit, seedUsage(ctx, t, x, conn, year, rows))
	if ok {
		rec.figure("records a second, made in SQL", float64(rows)/time.Since(rec.begun).Seconds(), "rows/s")
		bytes, err := number(ctx, conn, usageSize)
		if rec.check(ctx, t, "size of the ledger", usageLimit, err) {
			rec.figure("size of the ledger with its indexes", bytes/(1<<20), "MiB")
		}
	}
	rec.done(t)
	if !ok {
		return
	}
	w.serve(t)
	rollupAndReports(ctx, t, x, w, conn, year, beside, rows, size, config)
	// The deletion has a limit of its own and runs also when the first limit passed. A statement that was stopped at
	// that limit closed its connection.
	removal(t, x, w, w.db.Super(t), year, beside, size, config)
}

// rollupAndReports is what comes before the deletion, under one limit.
func rollupAndReports(ctx context.Context, t *testing.T, x *experiment, w *world, conn *pgx.Conn, year, beside *fixture.Tenant, rows int, size string, config map[string]string) {
	t.Helper()
	pandokos := report.Named{Name: "pandokos", PID: w.proc.Pid()}
	rec := x.record(t, "rollup from nothing", size, config, pandokos)
	err := awaitRollup(ctx, conn, year.ID, rows)
	ok := rec.check(ctx, t, "rollup", usageLimit, err)
	if ok {
		rec.figure("records a second", float64(rows)/time.Since(rec.begun).Seconds(), "rows/s")
		rec.figure("time", time.Since(rec.begun).Seconds(), "s")
		n, err := number(ctx, conn, "SELECT count(*) FROM pandokos.usage_rollup WHERE tenant_id = $1::uuid", year.ID)
		if rec.check(ctx, t, "rows of the rollup", usageLimit, err) {
			rec.figure("rows of the rollup", n, "rows")
		}
	}
	rec.done(t)
	if !ok {
		return
	}
	rec = x.record(t, "reports after the rollup", size, config, pandokos)
	reports(ctx, t, x, w, rec, year, rows)
	rec.done(t)
	if ctx.Err() == nil {
		monthCounters(ctx, t, x, w, conn, year, beside, size, config)
	}
}

// seedUsage makes the partitions of the last year by the product's function, and the records in chunks.
func seedUsage(ctx context.Context, t *testing.T, x *experiment, conn *pgx.Conn, tn *fixture.Tenant, rows int) error {
	t.Helper()
	for _, q := range []string{
		"SET ROLE pandokos_owner",
		"SELECT pandokos.ensure_usage_partitions_range((now() - interval '12 months')::date, now()::date)",
		"RESET ROLE",
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			return err
		}
	}
	triggersOff(ctx, t, conn)
	// The rollup of the tenant has not begun.
	for _, q := range []string{"DELETE FROM pandokos.usage_rollup_state WHERE tenant_id = $1::uuid", "DELETE FROM pandokos.usage_rollup WHERE tenant_id = $1::uuid"} {
		if _, err := conn.Exec(ctx, q, tn.ID); err != nil {
			return err
		}
	}
	if err := x.seed(ctx, t, conn, "usage_year.sql", rows, 100_000, []any{tn.ID}, rows); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, "ANALYZE pandokos.usage_record")
	return err
}

// awaitRollup waits until the rollup holds every record.
func awaitRollup(ctx context.Context, conn *pgx.Conn, id string, rows int) error {
	for {
		n, err := number(ctx, conn, "SELECT COALESCE(sum(requests), 0) FROM pandokos.usage_rollup WHERE tenant_id = $1::uuid", id)
		if err != nil || n >= float64(rows) {
			return err
		}
		sleep(ctx, time.Second)
	}
}

// reports makes the reports of the last month and of the year, by model and by service account, and keeps the plan of
// the slowest.
func reports(ctx context.Context, t *testing.T, x *experiment, w *world, rec *record, tn *fixture.Tenant, rows int) {
	t.Helper()
	now := time.Now().UTC()
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	windows := []struct {
		name     string
		from, to time.Time
	}{
		{"of a month", thisMonth.AddDate(0, -1, 0), thisMonth},
		{"of a year", today.AddDate(0, 0, -365), today.AddDate(0, 0, 1)},
	}
	var slowest time.Duration
	var slowestName string
	var params queries.UsageReportParams
	admin := fixture.ReadTrim(tn.Admin)
	for _, window := range windows {
		for _, group := range []string{"model", "caller"} {
			name := "report " + window.name + " by " + group
			h := &hist.Hist{}
			url := fmt.Sprintf("http://%s/v1/tenants/%s/usage-report?from=%s&to=%s&period=month&group_by=%s",
				w.proc.Admin, tn.ID, window.from.Format(time.DateOnly), window.to.Format(time.DateOnly), group)
			var took []time.Duration
			for range reportRuns {
				begun := time.Now()
				status, body, err := w.send(ctx, http.MethodGet, url, admin, "")
				d := time.Since(begun)
				if err == nil && status != http.StatusOK {
					err = fmt.Errorf("status %d: %s", status, body)
				}
				if !rec.check(ctx, t, name, usageLimit, err) {
					return
				}
				h.Record(d)
				took = append(took, d)
				if len(took) == 1 {
					checkTotal(t, window.name, body, rows)
				}
				if d > slowest {
					slowest, slowestName = d, name
					params = queries.UsageReportParams{ByModel: group == "model", ByCaller: group == "caller", MaxRows: 10_000,
						Bounds: monthBounds(window.from, window.to)}
				}
			}
			rec.latency(name, h)
			rec.figure(name+", p50", float64(h.Quantile(0.5))/float64(time.Millisecond), "ms")
			rec.figure(name+", p95", float64(h.Quantile(0.95))/float64(time.Millisecond), "ms")
		}
	}
	plan, err := explainReport(ctx, t, w, tn.ID, params)
	if !rec.check(ctx, t, "plan", usageLimit, err) {
		return
	}
	file := filepath.Join(x.out, x.name+"-plan.txt")
	if err := os.WriteFile(file, []byte(slowestName+"\n\n"+plan+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec.note("the plan of the slowest, %s, is in %s", slowestName, filepath.Base(file))
}

// checkTotal says when the report of the year does not count every record: then its time is not that of the report
// that was asked for.
func checkTotal(t *testing.T, window string, body []byte, rows int) {
	t.Helper()
	var out struct {
		Rows []struct {
			Requests int `json:"requests"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, r := range out.Rows {
		total += r.Requests
	}
	if window == "of a year" && total != rows || total == 0 {
		t.Errorf("the report %s counts %d requests of %d records", window, total, rows)
	}
}

// monthBounds are the bounds of a report by month, as the calendar of a tenant in UTC gives them.
func monthBounds(from, to time.Time) []time.Time {
	out := []time.Time{from}
	for m := time.Date(from.Year(), from.Month()+1, 1, 0, 0, 0, 0, time.UTC); m.Before(to); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return append(out, to)
}

var errExplained = errors.New("explained")

// explainer runs the plan of a statement of the product in place of the statement.
type explainer struct {
	store.Tx
	plan *strings.Builder
}

func (e explainer) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	rows, err := e.Tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		e.plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, errExplained
}

// explainReport is the plan of the report's statement, with the role, the tenant and the settings of the API.
func explainReport(ctx context.Context, t *testing.T, w *world, id string, p queries.UsageReportParams) (string, error) {
	t.Helper()
	tid, err := tenant.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	err = w.db.Open(t, store.RoleAdmin).WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		if err := store.WithoutJIT(ctx, tx); err != nil {
			return err
		}
		_, err := queries.New(explainer{tx, &plan}).UsageReport(ctx, p)
		return err
	})
	if errors.Is(err, errExplained) {
		err = nil
	}
	return plan.String(), err
}

// monthCounters gives the tenant a budget of a month and starts Pandokos again: the first call loads the counter of the
// month from the ledger.
func monthCounters(ctx context.Context, t *testing.T, x *experiment, w *world, conn *pgx.Conn, year, beside *fixture.Tenant, size string, config map[string]string) {
	t.Helper()
	createLimit(t, w, year.Admin, []string{"limit"}, "tokens_per_month", manyTokens, "--tenant", year.ID)
	w.restart(t)
	// The catalogue and the process are warm when the counter is loaded.
	w.ready(t, beside.Key)
	rec := x.record(t, "counters of the month", size, config, report.Named{Name: "pandokos", PID: w.proc.Pid()})
	defer rec.done(t)
	n, err := number(ctx, conn, "SELECT count(*) FROM pandokos.usage_record WHERE tenant_id = $1::uuid AND started_at >= date_trunc('month', now(), 'UTC')", year.ID)
	if !rec.check(ctx, t, "records of the month", usageLimit, err) {
		return
	}
	rec.figure("records of the month", n, "rows")
	for _, call := range []string{"first call, which loads the counter", "second call"} {
		begun := time.Now()
		status, body, err := w.send(ctx, http.MethodPost, w.through(), year.Key, chat("call", false))
		took := time.Since(begun)
		if err == nil && status != http.StatusOK {
			err = fmt.Errorf("status %d: %s", status, body)
		}
		if !rec.check(ctx, t, call, usageLimit, err) {
			return
		}
		rec.figure(call, float64(took)/float64(time.Millisecond), "ms")
	}
}

// removal deletes the tenant by the API, with the worker running and calls of another tenant at 100 a second beside.
func removal(t *testing.T, x *experiment, w *world, conn *pgx.Conn, year, beside *fixture.Tenant, size string, config map[string]string) {
	t.Helper()
	ctx := limit(t, removalLimit)
	segment := calls(100, 30*time.Second)
	segment.warmup = time.Second
	segment = w.scaled(segment)
	// The machine is measured before the deletion, which is what is at work beside the calls.
	busy := w.quiet(t)
	body := chat(text2KB, false)
	run := 0
	drive := func(variant string) {
		w.finish(t, w.drive(t, variant, segment, callers(w.through(), body, beside.Key), setup{config: config}, run, busy))
		run++
	}
	drive("calls with no deletion beside")

	rec := x.record(t, "deletion", size, config, report.Named{Name: "pandokos", PID: w.proc.Pid()})
	defer rec.done(t)
	var before, wal float64
	var at string
	err := conn.QueryRow(ctx, "SELECT pg_database_size(current_database())::double precision, pg_current_wal_lsn()::text").Scan(&before, &at)
	if !rec.check(ctx, t, "size before", removalLimit, err) {
		return
	}
	w.deletion(t, year.ID, year.Name)
	begun := time.Now()
	finished := make(chan error, 1)
	type stepAt struct {
		step string
		at   time.Duration
	}
	var steps []stepAt
	go func() {
		for {
			step, err := deletionStep(ctx, conn, year.ID)
			if err == nil && (len(steps) == 0 || steps[len(steps)-1].step != step) {
				steps = append(steps, stepAt{step, time.Since(begun)})
			}
			if err != nil || step == "done" {
				finished <- err
				return
			}
			sleep(ctx, 500*time.Millisecond)
		}
	}()
	for running := true; running; {
		drive("calls beside the deletion")
		select {
		case err = <-finished:
			running = false
		default:
		}
	}
	for i := 1; i < len(steps); i++ {
		name := "step " + steps[i-1].step
		if steps[i-1].step == "complete" {
			name = "step complete, which waits two minutes after the start"
		}
		rec.figure(name, (steps[i].at - steps[i-1].at).Seconds(), "s")
	}
	if !rec.check(ctx, t, "deletion", removalLimit, err) {
		return
	}
	rec.figure("time", steps[len(steps)-1].at.Seconds(), "s")
	var after float64
	err = conn.QueryRow(ctx, "SELECT pg_database_size(current_database())::double precision, pg_wal_lsn_diff(pg_current_wal_lsn(), $1::pg_lsn)::double precision", at).Scan(&after, &wal)
	if !rec.check(ctx, t, "size after", removalLimit, err) {
		return
	}
	rec.figure("size of the database before", before/(1<<20), "MiB")
	rec.figure("size of the database after", after/(1<<20), "MiB")
	rec.figure("write-ahead log written", wal/(1<<20), "MiB")
}
