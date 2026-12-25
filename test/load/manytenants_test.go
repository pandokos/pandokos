//go:build load

package load_test

// The usage ledger under the calls of many tenants: a batch of records is written in one transaction for each tenant of
// it, so how many tenants call decides how many records a second are written. It is run with the database near and
// with the database one delay away, and its table has the same columns from run to run, to compare two writers.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/load/report"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// linkDelay is what the proxy holds each chunk of data for, in each direction, in the second setup.
const linkDelay = time.Millisecond

func manyTenants(t *testing.T, x *experiment) {
	for _, delay := range []time.Duration{0, linkDelay} {
		database := "database near"
		if delay > 0 {
			database = "database behind a delay of " + delay.String() + " each way"
		}
		t.Run(database, func(t *testing.T) { ledgerUnderLoad(t, x, database, delay) })
	}
}

func ledgerUnderLoad(t *testing.T, x *experiment, database string, delay time.Duration) {
	n := 1000
	if x.short {
		n = 100
	}
	w := x.world(t, worldOptions{env: []string{metricsEnv}})
	tenants := w.seed(t, n, w.localKeys(t))
	address := net.JoinHostPort(w.db.Host, strconv.Itoa(w.db.Port))
	direct := roundTrip(t, address)
	through := direct
	if delay > 0 {
		proxy := valkeytest.NewProxy(t, address)
		proxy.Set(valkeytest.Delay(delay))
		through = roundTrip(t, proxy.Addr())
		w.inst.Env = append(w.inst.Env, "PANDOKOS_DATABASE_ADDRESS="+proxy.Addr())
		w.restart(t)
	}
	x.table(t, "database", []string{"Setup", "Round trip to the database, direct (ms, median)", "Round trip as Pandokos has it (ms, median)", "Tenants"},
		[]string{database, msText(direct), msText(through), strconv.Itoa(n)})
	body := chat(text2KB, false)
	all := seededCallers(body, tenants, w.through())
	if r := burst(t, nil, all, 16); r.failed() > 0 {
		t.Fatalf("the first call of each tenant: %v", r.failures)
	}
	rates := []float64{200, 500, 1000, 2000}
	if x.short {
		rates = rates[:2]
	}
	for _, rate := range rates {
		duration := 30 * time.Second
		if rate == 500 {
			duration = time.Minute
		}
		sh := calls(rate, duration)
		sh.warmup = 5 * time.Second
		scaled := w.scaled(sh)
		var s *ledgerSampler
		w.measure(t, sh, setup{variant: database, expect: []string{"status 503"}, config: map[string]string{"telemetry.metrics.prometheus": "true"},
			callers: same(seededCallers(body, tenants, w.through())),
			before: func() {
				w.drained(t)
				s = w.sampleLedger(t)
			},
			after: func(run int, reports []string) { w.ledgerRows(t, x, s, scaled, database, run, reports) }})
	}
}

// roundTrip is the median time of an empty statement to the server at the address, as the superuser.
func roundTrip(t *testing.T, address string) time.Duration {
	t.Helper()
	cfg, err := pgx.ParseConfig(os.Getenv(dbtest.EnvDatabaseURL))
	if err != nil {
		t.Fatal("no database URL")
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host, cfg.Port = host, uint16(p)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx) //nolint:errcheck // a connection of a measure
	times := make([]time.Duration, 200)
	for i := range times {
		began := time.Now()
		if _, err := conn.Exec(ctx, "SELECT 1", pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatal(err)
		}
		times[i] = time.Since(began)
	}
	slices.Sort(times)
	return times[len(times)/2]
}

type ledgerSample struct {
	at                             time.Time
	written, queued, inUse, limits float64
}

type ledgerSampler struct {
	start   time.Time
	stop    chan struct{}
	done    chan struct{}
	samples []ledgerSample
}

func (w *world) ledger() (ledgerSample, error) {
	m, err := w.metrics(w.proc)
	if err != nil {
		return ledgerSample{}, err
	}
	return ledgerSample{at: time.Now(),
		written: series(m, "pandokos_ledger_records_total", `"written"`),
		queued:  series(m, "pandokos_ledger_buffer_usage", `"queued"`),
		inUse:   series(m, "pandokos_ledger_buffer_usage", `"in_use"`),
		limits:  series(m, "pandokos_ledger_buffer_limit")}, nil
}

// drained waits until the ledger holds no record, so that a run does not start on what the one before left.
func (w *world) drained(t *testing.T) {
	t.Helper()
	// A writer that is slow behind a delay takes minutes for a full buffer.
	deadline := time.Now().Add(15 * time.Minute)
	for {
		s, err := w.ledger()
		if err == nil && s.limits == 0 {
			t.Fatal("the metrics of the ledger are not those that the experiment reads")
		}
		if err == nil && s.inUse == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the ledger did not empty within 15 minutes: %.0f slots in use, %v", s.inUse, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// sampleLedger reads the metrics of the ledger each second until it is stopped.
func (w *world) sampleLedger(t *testing.T) *ledgerSampler {
	t.Helper()
	first, err := w.ledger()
	if err != nil {
		t.Fatal(err)
	}
	s := &ledgerSampler{start: first.at, stop: make(chan struct{}), done: make(chan struct{}), samples: []ledgerSample{first}}
	go func() {
		defer close(s.done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-tick.C:
				if v, err := w.ledger(); err == nil {
					s.samples = append(s.samples, v)
				}
			}
		}
	}()
	return s
}

// ledgerRows ends the sampling of a run when the ledger has emptied and writes what the run showed.
func (w *world) ledgerRows(t *testing.T, x *experiment, s *ledgerSampler, sh shape, database string, run int, reports []string) {
	t.Helper()
	loadEnd := s.start.Add(sh.warmup + sh.duration)
	w.drained(t)
	empty := time.Since(loadEnd)
	close(s.stop)
	<-s.done
	if len(reports) != 1 {
		return // the driver failed, and said so
	}
	r, err := report.Read(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	var unavailable, other int64
	for kind, n := range r.Failures {
		if strings.HasPrefix(kind, "status 503") {
			unavailable += n
		} else {
			other += n
		}
	}
	ages := w.oldestUnwritten(t, s.start)
	from := s.start.Add(sh.warmup)
	var first, last, atEnd ledgerSample
	var inUse, queued, age, ageEnd float64
	series := "second\twritten\tqueued\tslots in use\toldest unwritten record (s)\n"
	for i, v := range s.samples {
		second := int(v.at.Sub(s.start).Round(time.Second) / time.Second)
		old := 0.0
		if second < len(ages) {
			old = ages[second]
		}
		series += fmt.Sprintf("%d\t%.0f\t%.0f\t%.0f\t%.2f\n", second, v.written-s.samples[0].written, v.queued, v.inUse, old)
		inUse, queued = max(inUse, v.inUse), max(queued, v.queued)
		if !v.at.Before(from) && !v.at.After(loadEnd) {
			if first.at.IsZero() {
				first = s.samples[i]
			}
			last, atEnd = v, v
			ageEnd = old
		}
	}
	for _, v := range ages {
		age = max(age, v)
	}
	name := fmt.Sprintf("%s-%s-%g-%d.tsv", x.name, strings.ReplaceAll(database, " ", "_"), sh.rate, run+1)
	if err := os.WriteFile(filepath.Join(x.out, name), []byte(series), 0o600); err != nil {
		t.Fatal(err)
	}
	perSecond := 0.0
	if d := last.at.Sub(first.at).Seconds(); d > 0 {
		perSecond = (last.written - first.written) / d
	}
	var failed int64
	for _, n := range r.Failures {
		failed += n
	}
	x.table(t, "ledger", []string{"Setup", "Offered calls/s", "Run", "Sent", "Answered 200", "503", "Other failures", "Records written a second",
		"Oldest unwritten record, highest (s)", "At the end of the load (s)", "Slots in use, highest", "Queued, highest", "Queued at the end of the load",
		"Ledger empty after the load (s)"},
		[]string{database, fmt.Sprint(sh.rate), strconv.Itoa(run + 1), strconv.FormatInt(r.Calls.Sent, 10), strconv.FormatInt(r.Calls.Sent-failed, 10),
			strconv.FormatInt(unavailable, 10), strconv.FormatInt(other, 10), fmt.Sprintf("%.0f", perSecond), fmt.Sprintf("%.2f", age),
			fmt.Sprintf("%.2f", ageEnd), fmt.Sprintf("%.0f", inUse), fmt.Sprintf("%.0f", queued), fmt.Sprintf("%.0f", atEnd.queued),
			fmt.Sprintf("%.1f", empty.Seconds())})
}

// oldestUnwritten is, for each second from the start, how long the oldest record had waited that had ended and was not
// yet written: from the end of its call to the transaction that wrote it, as the ledger itself has them.
func (w *world) oldestUnwritten(t *testing.T, start time.Time) []float64 {
	t.Helper()
	var out []float64
	w.db.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
		rows, err := c.Query(ctx, `WITH r AS MATERIALIZED (SELECT started_at + duration_ms * interval '1 millisecond' AS done, recorded_at
				  FROM pandokos.usage_record WHERE started_at >= $1::timestamptz - interval '1 minute')
			SELECT COALESCE(EXTRACT(EPOCH FROM s.at - min(r.done)), 0)::float8
			  FROM generate_series($1::timestamptz, (SELECT max(recorded_at) FROM r) + interval '1 second', interval '1 second') AS s(at)
			  LEFT JOIN r ON r.done <= s.at AND r.recorded_at > s.at
			 GROUP BY s.at ORDER BY s.at`, start)
		if err != nil {
			t.Fatal(err)
		}
		if out, err = pgx.CollectRows(rows, pgx.RowTo[float64]); err != nil {
			t.Fatal(err)
		}
	})
	return out
}
