//go:build load

package load_test

// audit-chain: administration calls that each write one row of an audit log, at once on one tenant and on many, and the
// sealing again of a long log, which the deletion of a tenant does in one transaction.

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/report"
)

const (
	auditTenants = 32
	auditRows    = 100_000
	auditFor     = 30 * time.Second
	auditLimit   = 8 * time.Minute
)

// auditCalls changes a setting of the tenants from several callers at once until ctx or the time ends. Each call is
// one row of the tenant's log. Each caller takes a tenant of its own, as far as there are tenants.
func auditCalls(ctx context.Context, w *world, tenants []plainTenant, callers int, length time.Duration, failures map[string]int64) (*hist.Hist, time.Duration) {
	var mu sync.Mutex
	all := &hist.Hist{}
	var wg sync.WaitGroup
	begun := time.Now()
	for c := range callers {
		tn := tenants[c%len(tenants)]
		key := fixture.ReadTrim(tn.keyFile)
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := &hist.Hist{}
			for i := 0; time.Since(begun) < length && ctx.Err() == nil; i++ {
				start := time.Now()
				status, _, err := w.send(ctx, http.MethodPut, "http://"+w.proc.Admin+"/v1/tenants/"+tn.id+"/metadata-keys", key,
					fmt.Sprintf(`{"keys":["team-%d-%d"]}`, c, i))
				switch {
				case ctx.Err() != nil:
				case err != nil:
					mu.Lock()
					failures["connection"]++
					mu.Unlock()
				case status != http.StatusOK:
					mu.Lock()
					failures[fmt.Sprintf("status %d", status)]++
					mu.Unlock()
				default:
					h.Record(time.Since(start))
				}
			}
			mu.Lock()
			all.Merge(h)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return all, time.Since(begun)
}

func rowsOfLogs(ctx context.Context, conn *pgx.Conn) (float64, error) {
	return number(ctx, conn, "SELECT count(*) FROM pandokos.audit_event")
}

func auditChain(t *testing.T, x *experiment) {
	rows := x.rows(t, auditRows)
	ctx := limit(t, auditLimit)
	w := x.world(t, worldOptions{env: deletionEnv()})
	tenants := w.plainTenants(t, "audit", auditTenants)
	sealed := w.plainTenants(t, "sealed", 1)[0]
	conn := w.db.Super(t)
	pandokos := report.Named{Name: "pandokos", PID: w.proc.Pid()}
	duration := auditFor
	if x.short {
		duration = 5 * time.Second
	}
	for _, spread := range []int{1, auditTenants} {
		for _, callers := range []int{1, 8, auditTenants} {
			rec := x.record(t, fmt.Sprintf("%d at once on %d tenants", callers, spread), fmt.Sprintf("%v of calls", duration), nil, pandokos)
			before, err := rowsOfLogs(ctx, conn)
			if !rec.check(ctx, t, "calls", auditLimit, err) {
				rec.done(t)
				return
			}
			h, took := auditCalls(ctx, w, tenants[:spread], callers, duration, rec.r.Failures)
			after, err := rowsOfLogs(ctx, conn)
			if !rec.check(ctx, t, "calls", auditLimit, err) {
				rec.done(t)
				return
			}
			// A call that writes no row, or two, is not the call this experiment is about.
			if after-before != float64(h.Count()) && len(rec.r.Failures) == 0 {
				t.Errorf("%d calls made %.0f rows of the audit log", h.Count(), after-before)
			}
			rec.latency("call", h)
			rec.figure("calls a second", float64(h.Count())/took.Seconds(), "calls/s")
			rec.figure("call, p95", float64(h.Quantile(0.95))/float64(time.Millisecond), "ms")
			rec.done(t)
		}
	}
	sealAgain(ctx, t, x, w, conn, sealed, tenants[0], rows, pandokos)
}

// sealAgain deletes a tenant with a long log: the step "audit" of the deletion changes every row and seals the chain
// again in one transaction (pandokos.tenant_erasure_reseal). Calls on another tenant are made while it runs.
func sealAgain(ctx context.Context, t *testing.T, x *experiment, w *world, conn *pgx.Conn, tn, other plainTenant, rows int, pandokos report.Named) {
	t.Helper()
	rec := x.record(t, "sealing the log again", fmt.Sprintf("%d rows", rows), map[string]string{"tenant_deletion.grace_period": "0s", "tenant_deletion.interval": "10s"}, pandokos)
	defer rec.done(t)
	err := x.seed(ctx, t, conn, "audit_log.sql", rows, 10_000, []any{tn.id})
	if !rec.check(ctx, t, "seed", auditLimit, err) {
		return
	}
	quiet, _ := auditCalls(ctx, w, []plainTenant{other}, 1, 5*time.Second, rec.r.Failures)
	rec.figure("call on another tenant before, highest", float64(quiet.Max())/float64(time.Millisecond), "ms")
	w.deletion(t, tn.id, tn.name)
	var began time.Time
	var took time.Duration
	during := &hist.Hist{}
	waiting := 0
	stop, stopped := context.WithCancel(ctx)
	calls := make(chan struct{})
	watch := func() error {
		for {
			step, err := deletionStep(ctx, conn, tn.id)
			if err != nil {
				return err
			}
			switch step {
			case "audit":
				if began.IsZero() {
					began = time.Now()
					go func() {
						defer close(calls)
						key := fixture.ReadTrim(other.keyFile)
						for i := 0; stop.Err() == nil; i++ {
							start := time.Now()
							status, _, err := w.send(stop, http.MethodPut, "http://"+w.proc.Admin+"/v1/tenants/"+other.id+"/metadata-keys", key, fmt.Sprintf(`{"keys":["during-%d"]}`, i))
							if err == nil && status == http.StatusOK {
								during.Record(time.Since(start))
							}
						}
					}()
				}
				var n int
				if err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&n); err != nil {
					return err
				}
				waiting = max(waiting, n)
			case "complete", "done":
				if !began.IsZero() {
					took = time.Since(began)
				}
				return nil
			}
			sleep(ctx, 50*time.Millisecond)
		}
	}
	err = watch()
	stopped()
	if !began.IsZero() {
		<-calls
	}
	if !rec.check(ctx, t, "sealing", auditLimit, err) {
		return
	}
	if began.IsZero() {
		t.Error("the step that seals the log was over before it was seen: its time is not known")
		return
	}
	rec.figure("time of the step that seals the log", took.Seconds(), "s")
	rec.figure("rows a second", float64(rows)/took.Seconds(), "rows/s")
	rec.figure("sessions waiting for a lock, highest seen", float64(waiting), "sessions")
	rec.latency("call on another tenant while the log is sealed", during)
	rec.figure("call on another tenant while the log is sealed, highest", float64(during.Max())/float64(time.Millisecond), "ms")
}
