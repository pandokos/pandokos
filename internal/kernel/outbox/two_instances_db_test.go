package outbox

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// janitorWorld is a database with events of three tenants, aged, and one enabled destination.
func janitorWorld(t *testing.T) (d *dbtest.Database, tenants []string, dest string) {
	t.Helper()
	d = dbtest.NewMigrated(t)
	a, b, c := d.SeedTenant(t, "jan2-a"), d.SeedTenant(t, "jan2-b"), d.SeedTenant(t, "jan2-c")
	dest = dbText(t, d, `INSERT INTO pandokos.event_destination (tenant_id, name, url, secret, secret_key_version)
		VALUES ($1::uuid, 'enabled', 'https://hooks.example.test/in', decode(repeat('ab', 40), 'hex'), 1) RETURNING id::text`, a.String())
	d.SeedUsageRecords(t, a, 5200)
	d.SeedUsageRecords(t, b, 300)
	d.SeedUsageRecords(t, c, 40)
	d.AgeOutbox(t, a, 200*time.Hour)
	d.AgeOutbox(t, b, 200*time.Hour)
	return d, []string{a.String(), b.String(), c.String()}, dest
}

func janitorTables(t *testing.T, d *dbtest.Database, tenants []string, dest string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for i, id := range tenants {
		out[fmt.Sprintf("outbox_event/%d", i)] = dbNumber(t, d, `SELECT count(*) FROM pandokos.outbox_event WHERE tenant_id = $1::uuid`, id)
	}
	out["cursor_seq"] = dbNumber(t, d, `SELECT cursor_seq FROM pandokos.event_destination WHERE id = $1::uuid`, dest)
	out["expired_events"] = dbNumber(t, d, `SELECT expired_events FROM pandokos.event_destination WHERE id = $1::uuid`, dest)
	return out
}

// TestJanitorTwoInstances is T-1199: two janitors on one database, passes run together, remove the rows one
// pass removes and leave the cursors where one janitor leaves them.
func TestJanitorTwoInstances(t *testing.T) {
	d1, tenants1, dest1 := janitorWorld(t)
	d2, tenants2, dest2 := janitorWorld(t)
	quiet := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mk := func(d *dbtest.Database) *Janitor {
		return &Janitor{DB: d.Open(t, store.RoleWorker), Retention: 168 * time.Hour, UsageMonths: 2, Logger: quiet}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	single := mk(d1)
	if errs := testutil.Concurrently(t, 20, func(int) error { return single.Pass(ctx) }); len(errs) != 0 {
		t.Fatalf("one janitor: %v", errs)
	}
	a, b := mk(d2), mk(d2)
	errs := testutil.Concurrently(t, 20, func(int) error { return a.Pass(ctx) }, func(int) error { return b.Pass(ctx) })
	if len(errs) != 0 {
		t.Errorf("%d passes failed, the first: %v", len(errs), errs[0])
	}
	want, got := janitorTables(t, d1, tenants1, dest1), janitorTables(t, d2, tenants2, dest2)
	if !reflect.DeepEqual(want, got) {
		t.Errorf("two janitors left\n  %v\nwhere one leaves\n  %v", got, want)
	}
	if total := a.Stats().Events + b.Stats().Events; total != single.Stats().Events {
		t.Errorf("the two janitors removed %d events in all, one removes %d: a row is removed once", total, single.Stats().Events)
	}
	if got["cursor_seq"] < 5200 {
		t.Errorf("the cursor %d did not move past the removed events", got["cursor_seq"])
	}
}
