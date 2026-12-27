package ledger

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// cutting holds the writes that begin after the first `after` until resume is closed, so that the
// database can be taken away in the middle of a batch.
type cutting struct {
	inner   sink
	after   int32
	calls   atomic.Int32
	reached chan struct{}
	resume  chan struct{}
}

func (c *cutting) insert(ctx context.Context, t tenant.ID, recs []usage.Record) error {
	if n := c.calls.Add(1); n > c.after {
		if n == c.after+1 {
			close(c.reached)
		}
		select {
		case <-c.resume:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return c.inner.insert(ctx, t, recs)
}

// TestDatabaseDownAcrossTenants: 200 tenants and 5,000 records, a database that goes away in the
// middle of them: every record is stored once.
func TestDatabaseDownAcrossTenants(t *testing.T) {
	useFastBackoff(t)
	const tenants, records = 200, 5000
	d := dbtest.NewMigrated(t)
	tids := make([]tenant.ID, tenants)
	for i := range tids {
		tids[i] = d.SeedTenant(t, fmt.Sprintf("ledger-many-%d", i))
	}
	s := &cutting{inner: newDBSink(d.OpenSized(t, store.RoleGateway, 10)), after: 250,
		reached: make(chan struct{}), resume: make(chan struct{})}
	logs := &testutil.LogBuffer{}
	w, err := newWriter(Options{Logger: telemetry.NewLogger(logs, "debug"), BufferSize: records, BatchSize: 500, FlushInterval: 10 * time.Millisecond}, s)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for i := range records {
		if w.Admit(tids[i%tenants]) != nil {
			t.Fatal("Admit refused")
		}
		rec := testutil.ValidRecord(tids[i%tenants])
		ids[rec.ID] = true
		w.Record(rec)
	}
	go w.Run(context.Background())
	t.Cleanup(func() {
		d.SetAcceptingConnections(t, true)
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		w.Close(cctx)
	})

	select {
	case <-s.reached:
	case <-time.After(30 * time.Second):
		t.Fatal("the writer did not reach the middle")
	}
	d.SetAcceptingConnections(t, false)
	close(s.resume)
	testutil.Eventually(t, 15*time.Second, "`ledger write failing` is logged", func() bool { return len(logs.Find(t, "ledger write failing")) >= 1 })
	if st := w.Stats(); st.Written == 0 || st.Written >= records || st.Rejected != 0 || int(st.Written)+st.Queued != records {
		t.Errorf("stats while the database is away: %+v", st)
	}
	d.SetAcceptingConnections(t, true)
	testutil.Eventually(t, 60*time.Second, "every record is written", func() bool { return w.Stats().Written == records })
	if st := w.Stats(); st.Rejected != 0 || st.Queued != 0 || st.InUse != 0 {
		t.Errorf("%+v", st)
	}

	rows, err := d.Super(t).Query(ctx30(t), `SELECT tenant_id::text, id::text FROM pandokos.usage_record`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]int{}
	total := 0
	for rows.Next() {
		var tid, id string
		if err := rows.Scan(&tid, &id); err != nil {
			t.Fatal(err)
		}
		seen[id]++
		total++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if total != records || len(seen) != records {
		t.Errorf("%d rows, %d distinct, want %d", total, len(seen), records)
	}
	for id := range ids {
		if seen[id] != 1 {
			t.Fatalf("record %s is stored %d times", id, seen[id])
		}
	}
}
