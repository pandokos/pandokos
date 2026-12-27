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

// counting counts the inserts that have begun and not ended, and keeps the highest count.
type counting struct {
	inner sink
	now   atomic.Int32
	peak  atomic.Int32
}

func (c *counting) insert(ctx context.Context, t tenant.ID, recs []usage.Record) error {
	n := c.now.Add(1)
	defer c.now.Add(-1)
	for p := c.peak.Load(); n > p && !c.peak.CompareAndSwap(p, n); p = c.peak.Load() {
	}
	return c.inner.insert(ctx, t, recs)
}

// TestWriterLeavesConnectionsToReaders: the writer takes at most half of its pool, whatever its size, and four
// connections at most. While its writes are stuck on a lock, a reader gets a connection, unless the pool has only one.
func TestWriterLeavesConnectionsToReaders(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ pool, atOnce int }{{1, 1}, {2, 1}, {4, 2}, {10, 4}} {
		t.Run(fmt.Sprintf("a pool of %d", c.pool), func(t *testing.T) {
			t.Parallel()
			d := dbtest.NewMigrated(t)
			db := d.OpenSized(t, store.RoleGateway, c.pool)
			w, err := New(Options{DB: db, Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), BufferSize: 100, BatchSize: 100, FlushInterval: 5 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			s := &counting{inner: w.sink}
			w.sink = s
			const tenants = 8
			for i := range tenants {
				tid := d.SeedTenant(t, fmt.Sprintf("pool-%d", i))
				if w.Admit(tid) != nil {
					t.Fatal("Admit refused")
				}
				w.Record(testutil.ValidRecord(tid))
			}
			lock, err := d.Super(t).Begin(ctx30(t))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Rollback(context.Background()) }()
			if _, err := lock.Exec(ctx30(t), "LOCK TABLE pandokos.usage_record IN EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			go w.Run(context.Background())
			t.Cleanup(func() {
				cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				w.Close(cctx)
			})
			testutil.Eventually(t, 4*time.Second, fmt.Sprintf("%d writes to begin", c.atOnce), func() bool { return int(s.now.Load()) >= c.atOnce })
			if c.pool >= 2 {
				rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				if err := db.UnscopedStatement(rctx, func(ctx context.Context, q store.Statement) error {
					_, err := q.Exec(ctx, "SELECT 1")
					return err
				}); err != nil {
					t.Errorf("a reader while the writer is stuck: %v", err)
				}
			}
			if err := lock.Rollback(ctx30(t)); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, 20*time.Second, "every record is written", func() bool { return w.Stats().Written == tenants })
			if n := int(s.peak.Load()); n != c.atOnce {
				t.Errorf("%d tenants were written at once, want %d", n, c.atOnce)
			}
		})
	}
}
