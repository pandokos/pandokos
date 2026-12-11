package ledger

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestPartitionerTwoInstances is T-1200: two partitioners at once, with partitions missing, create the
// partitions one creates, and no pass fails.
func TestPartitionerTwoInstances(t *testing.T) {
	t.Parallel()
	quiet := slog.New(slog.NewJSONHandler(io.Discard, nil))
	missing := []string{partitionName(1), partitionName(2), partitionName(3)}
	exists := func(d *dbtest.Database, name string) bool {
		var ok bool
		if err := d.Super(t).QueryRow(ctx30(t), `SELECT to_regclass('pandokos.' || $1) IS NOT NULL`, name).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	partitions := func(d *dbtest.Database) int {
		var n int
		if err := d.Super(t).QueryRow(ctx30(t), `SELECT count(*) FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent WHERE p.relname = 'usage_record'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// IF EXISTS: a template database migrated before a month boundary has the partitions of its own date.
	prepare := func() *dbtest.Database {
		d := dbtest.NewMigrated(t)
		for _, name := range missing {
			if _, err := d.Super(t).Exec(ctx30(t), "DROP TABLE IF EXISTS pandokos."+name); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	one, two := prepare(), prepare()
	mk := func(d *dbtest.Database) *Partitioner {
		return &Partitioner{DB: d.Open(t, store.RoleWorker), Logger: quiet, Interval: time.Hour, Ahead: 3}
	}
	single := mk(one)
	if err := single.Ensure(ctx30(t)); err != nil {
		t.Fatal(err)
	}
	for round := range 10 { // each round starts with the partitions gone again, so that both instances meet the same gap
		a, b := mk(two), mk(two)
		errs := testutil.Concurrently(t, 2, func(int) error { return a.Ensure(ctx30(t)) }, func(int) error { return b.Ensure(ctx30(t)) })
		if len(errs) != 0 {
			t.Fatalf("round %d: %d passes failed, the first: %v", round, len(errs), errs[0])
		}
		if round < 9 {
			for _, name := range missing {
				if _, err := two.Super(t).Exec(ctx30(t), "DROP TABLE IF EXISTS pandokos."+name); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, name := range missing {
		if !exists(two, name) {
			t.Errorf("%s was not created by two partitioners", name)
		}
	}
	if x, y := partitions(one), partitions(two); x != y {
		t.Errorf("two partitioners leave %d partitions, one leaves %d", y, x)
	}
}
