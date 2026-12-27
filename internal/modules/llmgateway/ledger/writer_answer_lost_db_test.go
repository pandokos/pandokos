package ledger

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestWriterLostAnswerWritesOnce: the database commits the records of two tenants and the answers never arrive. The
// writer keeps the records and sends them again; each is in the ledger once, and has one event.
func TestWriterLostAnswerWritesOnce(t *testing.T) {
	useFastBackoff(t)
	const records = 40
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		tids := []tenant.ID{d.SeedTenant(t, "lost-one"), d.SeedTenant(t, "lost-two")}
		proxy := valkeytest.NewProxy(t, net.JoinHostPort(d.Host, strconv.Itoa(d.Port)))
		o := d.ConnOptions("gateway")
		host, port, err := net.SplitHostPort(proxy.Addr())
		if err != nil {
			t.Fatal(err)
		}
		o.Host = host
		if o.Port, err = strconv.Atoi(port); err != nil {
			t.Fatal(err)
		}
		through := *d
		through.Host, through.Port = o.Host, o.Port
		db := through.OpenSized(t, store.RoleGateway, 4)
		// One connection for each tenant is open before the answers are held: the start of one is an answer too.
		both := make(chan struct{}, len(tids))
		for range tids {
			go func() {
				_ = db.Unscoped(ctx30(t), func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, "SELECT pg_catalog.pg_sleep(0.2)")
					return err
				})
				both <- struct{}{}
			}()
		}
		for range tids {
			<-both
		}
		time.Sleep(20 * time.Millisecond)

		logs := &testutil.LogBuffer{}
		w, err := New(Options{DB: db, Logger: telemetry.NewLogger(logs, "debug"), BufferSize: 100, BatchSize: 100, FlushInterval: 5 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		for i := range records {
			if w.Admit(tids[i%len(tids)]) != nil {
				t.Fatal("Admit refused")
			}
			w.Record(testutil.ValidRecord(tids[i%len(tids)]))
		}
		super := d.Super(t)
		count := func(query string) (n int) {
			t.Helper()
			if err := super.QueryRow(ctx30(t), query).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		const stored = "SELECT count(*) FROM pandokos.usage_record"
		const events = "FROM pandokos.outbox_event WHERE type = 'io.pandokos.usage.recorded.v1'"
		proxy.Set(valkeytest.Hold(-1, 0))
		go w.Run(context.Background())
		t.Cleanup(func() {
			proxy.Set(valkeytest.Pass)
			cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			w.Close(cctx)
		})
		testutil.Eventually(t, 10*time.Second, "the records are committed", func() bool { return count(stored) == records })
		if st := w.Stats(); st.Written != 0 || st.Queued != records {
			t.Errorf("before any answer: %+v", st)
		}
		proxy.Set(valkeytest.Cut)
		testutil.Eventually(t, 10*time.Second, "`ledger write failing` is logged", func() bool { return len(logs.Find(t, "ledger write failing")) >= 1 })
		if st := w.Stats(); st.Written != 0 || st.Queued != records || st.Rejected != 0 {
			t.Errorf("after the answers were lost: %+v", st)
		}
		proxy.Set(valkeytest.Pass)
		testutil.Eventually(t, 20*time.Second, "the writer has its answers", func() bool { return w.Stats().Written == records })
		if n, distinct := count(stored), count("SELECT count(DISTINCT id) FROM pandokos.usage_record"); n != records || distinct != records {
			t.Errorf("%d rows, %d records, want %d of each", n, distinct, records)
		}
		if n, distinct := count("SELECT count(*) "+events), count("SELECT count(DISTINCT id) "+events); n != records || distinct != records {
			t.Errorf("%d events of %d records, want %d of each", n, distinct, records)
		}
	})
}
