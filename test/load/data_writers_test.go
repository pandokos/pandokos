//go:build load

package load_test

// one-tenant-writers: several sessions that write the ledger of one tenant at once, by the ledger writer of the
// product, with and without an event destination.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/ledger"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/report"
)

const (
	// writerRows is the records of all the setups together.
	writerRows   = 600_000
	writerBatch  = 500
	writersLimit = 5 * time.Minute
)

// receiver is a webhook receiver of this host that accepts every delivery; the path "/slow" answers after a time.
type receiver struct {
	url   string
	fast  atomic.Int64
	delay time.Duration
}

func newReceiver(t *testing.T, delay time.Duration) *receiver {
	t.Helper()
	r := &receiver{delay: delay}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		if req.URL.Path == "/slow" {
			select {
			case <-req.Context().Done():
			case <-time.After(r.delay):
			}
		} else {
			r.fast.Add(1)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(s.Close)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Pandokos is told that localhost is a private host that it may deliver to.
	r.url = "http://localhost:" + u.Port()
	return r
}

const receiverEnv = "PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost"

// usageRecord is a record of a call that was served, as the gateway hands one to the writer.
func usageRecord(t *testing.T, id tenant.ID, account string) usage.Record {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	return usage.Record{ID: usage.NewID(now), TenantID: id, StartedAt: now, RequestID: hex.EncodeToString(b), PrincipalKind: "service_account",
		PrincipalID: account, Provider: "openai", APIFamily: "openai", Operation: "chat.completions", Model: model,
		Outcome: usage.OutcomeOK, Duration: time.Millisecond, InputSource: usage.SourceNone, OutputSource: usage.SourceNone, CostStatus: "none"}
}

// writer is the ledger writer of the product on a pool of one connection of the role of the gateway.
func (w *world) writer(t *testing.T, db *store.DB, buffer, batch int, every time.Duration) *ledger.Writer {
	t.Helper()
	wr, err := ledger.New(ledger.Options{DB: db, Logger: slog.New(slog.DiscardHandler), BufferSize: buffer, BatchSize: batch, FlushInterval: every})
	if err != nil {
		t.Fatal(err)
	}
	return wr
}

func oneTenantWriters(t *testing.T, x *experiment) {
	total := x.rows(t, writerRows)
	ctx := limit(t, writersLimit)
	rcv := newReceiver(t, 0)
	w := x.world(t, worldOptions{env: []string{receiverEnv}})
	tn := w.tenants.Add("writers")
	conn := w.db.Super(t)
	sessions := []int{1, 4, 8}
	per := total / (2 * len(sessions))
	for _, destination := range []bool{false, true} {
		for _, n := range sessions {
			variant := fmt.Sprintf("%d sessions, no destination", n)
			var id string
			if destination {
				variant = fmt.Sprintf("%d sessions, a destination", n)
				// Made for this setup, so that it starts at the head of the log.
				id = fixture.IDOf(t, w.cli(t, tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", rcv.url+"/fast", fmt.Sprintf("load-%d", n)))
			}
			rec := x.record(t, variant, fmt.Sprintf("%d records in batches of %d", per, writerBatch), nil, report.Named{Name: "pandokos", PID: w.proc.Pid()})
			delivered := rcv.fast.Load()
			done := writeAtOnce(ctx, t, w, conn, rec, tn, n, per)
			if destination {
				rec.figure("events delivered during the run", float64(rcv.fast.Load()-delivered), "events")
				w.cli(t, tn.Admin, "event-destination", "delete", "--tenant", tn.ID, id)
			}
			rec.done(t)
			if !done {
				return
			}
		}
	}
}

// writeAtOnce writes per records of the tenant by n writers and samples the writers that wait for a lock, which here
// is the lock of the stream of the tenant's events.
func writeAtOnce(ctx context.Context, t *testing.T, w *world, conn *pgx.Conn, rec *record, tn *fixture.Tenant, n, per int) bool {
	t.Helper()
	writers := make([]*ledger.Writer, n)
	for i := range writers {
		share := per / n
		if i == 0 {
			share += per % n
		}
		writers[i] = w.writer(t, w.db.OpenSized(t, store.RoleGateway, 1), 2*share+1, writerBatch, 10*time.Millisecond)
		// Queued before the writer runs, so that every batch is full.
		for range share {
			if writers[i].Admit(tn.UUID) != nil {
				t.Fatal("the writer refused a record")
			}
			writers[i].Record(usageRecord(t, tn.UUID, tn.SA))
		}
	}
	begun := time.Now()
	for _, wr := range writers {
		go wr.Run(ctx)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, wr := range writers {
			wr.Close(c)
		}
	}()
	var samples, blocked, waiting int
	for {
		var written, rejected int64
		for _, wr := range writers {
			s := wr.Stats()
			written, rejected = written+s.Written, rejected+s.Rejected
		}
		if rejected > 0 {
			rec.check(ctx, t, "writing", writersLimit, fmt.Errorf("the database refused %d records", rejected))
		}
		if written >= int64(per) {
			break
		}
		var locked int
		err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND state = 'active'
			AND query LIKE '%InsertUsageRecords%' AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&locked)
		if !rec.check(ctx, t, "writing", writersLimit, err) {
			rec.figure("records written before the limit", float64(written), "rows")
			return false
		}
		samples++
		waiting += locked
		if locked > 0 {
			blocked++
		}
		sleep(ctx, 20*time.Millisecond)
	}
	rec.figure("records a second", float64(per)/time.Since(begun).Seconds(), "rows/s")
	if samples > 0 {
		rec.figure("samples with a writer waiting for a lock", 100*float64(blocked)/float64(samples), "%")
		rec.figure("writers waiting for a lock, mean of the samples", float64(waiting)/float64(samples), "writers")
	}
	return true
}
