package ledger

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLockedTenantRow: another session holds the row of one tenant, as the release of an organization's move does. The
// records of another tenant are written all the while, several buffers of them, and those of the locked one wait and are
// written once, in order, when it is let go.
func TestLockedTenantRow(t *testing.T) {
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		stuck, other := d.SeedTenant(t, "lock-stuck"), d.SeedTenant(t, "lock-other")
		hold, err := d.Super(t).Begin(ctx30(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(context.WithoutCancel(t.Context())) }()
		if tag, err := hold.Exec(ctx30(t), `SELECT 1 FROM pandokos.tenant WHERE id = $1::uuid FOR UPDATE`, stuck.String()); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%v: %v", tag, err)
		}

		const buffer, share, records = 50, 45, 150
		logs := &testutil.LogBuffer{}
		w, err := New(Options{DB: d.OpenSized(t, store.RoleGateway, 4), Logger: telemetry.NewLogger(logs, "debug"), BufferSize: buffer, BatchSize: 20, FlushInterval: 5 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		go w.Run(context.Background())
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			w.Close(ctx)
		})
		started := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
		record := func(tid tenant.ID) string {
			rec := testutil.ValidRecord(tid)
			started = started.Add(time.Millisecond)
			rec.StartedAt, rec.ID = started, usage.NewID(started)
			w.Record(rec)
			return rec.ID
		}
		var want []string
		for range share {
			if err := w.Admit(stuck); err != nil {
				t.Fatal(err)
			}
			want = append(want, record(stuck))
		}
		if err := w.Admit(stuck); !errors.Is(err, usage.ErrTenantShare) {
			t.Errorf("the locked tenant beyond its share: %v, want ErrTenantShare", err)
		}
		// The slots that the locked tenant leaves are enough for the other one, because they come back.
		for i := range records {
			testutil.Eventually(t, 10*time.Second, "a slot for the other tenant", func() bool { return w.Admit(other) == nil })
			record(other)
			if t.Failed() {
				t.Fatalf("after %d records", i)
			}
		}
		super := d.Super(t)
		count := func(tid tenant.ID) (n int) {
			t.Helper()
			if err := super.QueryRow(ctx30(t), `SELECT count(*) FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tid.String()).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		testutil.Eventually(t, 20*time.Second, "the other tenant's records are written", func() bool { return count(other) == records })
		if n := count(stuck); n != 0 {
			t.Errorf("%d records of the locked tenant", n)
		}
		if n := len(logs.Find(t, "ledger write failing")); n != 0 {
			t.Errorf("%d `ledger write failing` lines for the lock of one tenant", n)
		}

		if err := hold.Rollback(ctx30(t)); err != nil {
			t.Fatal(err)
		}
		testutil.Eventually(t, 20*time.Second, "the records of the tenant are written", func() bool { return w.Stats().InUse == 0 })
		rows, err := super.Query(ctx30(t), `SELECT data->>'record_id' FROM pandokos.outbox_event WHERE tenant_id = $1::uuid AND type = 'io.pandokos.usage.recorded.v1' ORDER BY seq`, stuck.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got = append(got, id)
		}
		if rows.Err() != nil || !slices.Equal(got, want) || count(stuck) != share {
			t.Errorf("%d rows; events in order %v (%v), want %v", count(stuck), got, rows.Err(), want)
		}
		if st := w.Stats(); st.Rejected != 0 || st.Written != share+records {
			t.Errorf("%+v", st)
		}
	})
}
