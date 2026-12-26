package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// A call of the request path reads in its turn (lookup.Gate): its first transaction takes the place, the ones after
// it read with the same place, and a call that cannot have a place is refused before it asks the pool for a
// connection. A context that entered no gate, as those of the administration and of the workers, reads as before.
func TestACallReadsInItsTurn(t *testing.T) {
	t.Parallel()
	db := dbtest.NewMigrated(t).Open(t, store.RoleGateway)
	reads := map[string]func(context.Context) error{
		"a transaction": func(c context.Context) error {
			return db.Unscoped(c, func(c context.Context, tx store.Tx) error { _, err := tx.Exec(c, "SELECT 1"); return err })
		},
		"a transaction of one statement": func(c context.Context) error {
			return db.UnscopedStatement(c, func(c context.Context, q store.Statement) error { _, err := q.Exec(c, "SELECT 1"); return err })
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := lookup.NewGate(1)
			first, leave := g.Enter(lookup.Start(ctx(t)))
			defer leave()
			for range 2 {
				if err := read(first); err != nil {
					t.Fatal(err)
				}
			}
			// The place is taken: another call does not read, and one that entered no gate does.
			late, leaveLate := g.Enter(lookup.Start(ctx(t)))
			defer leaveLate()
			bounded, cancel := context.WithTimeout(late, 50*time.Millisecond)
			defer cancel()
			if err := read(bounded); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("a call without a place: %v, want the deadline", err)
			}
			if n := g.Refused(); n != 1 {
				t.Errorf("%d calls refused, want 1", n)
			}
			if err := read(ctx(t)); err != nil {
				t.Errorf("a read that entered no gate: %v", err)
			}
			leave()
			other, leaveOther := g.Enter(lookup.Start(ctx(t)))
			defer leaveOther()
			if err := read(other); err != nil {
				t.Errorf("after the first call left: %v", err)
			}
		})
	}
}
