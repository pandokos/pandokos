package lookup_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/boundtest"
)

// The reads of a stage share Timeout; the time between them is not counted; a cancellation stays one; a
// context with no stage is not bounded; a stage that replaces another starts anew.
func TestStage(t *testing.T) {
	t.Parallel()
	left := func(t *testing.T, ctx context.Context) time.Duration {
		t.Helper()
		d, ok := ctx.Deadline()
		if !ok {
			t.Fatal("no deadline")
		}
		return time.Until(d)
	}
	t.Run("the reads share the time", func(t *testing.T) {
		t.Parallel()
		ctx := lookup.Start(context.Background())
		_, done := lookup.Bound(ctx)
		time.Sleep(time.Second)
		done()
		done() // counted once
		time.Sleep(time.Second)
		lctx, done := lookup.Bound(ctx)
		defer done()
		if d := left(t, lctx); d > lookup.Timeout-time.Second || d < lookup.Timeout-1500*time.Millisecond {
			t.Errorf("%v left, want about %v", d, lookup.Timeout-time.Second)
		}
		again, done2 := lookup.Bound(lookup.Start(ctx))
		defer done2()
		if d := left(t, again); d < lookup.Timeout-100*time.Millisecond {
			t.Errorf("a new stage has %v left", d)
		}
	})
	t.Run("a cancellation stays a cancellation", func(t *testing.T) {
		t.Parallel()
		parent, cancel := context.WithCancel(lookup.Start(context.Background()))
		lctx, done := lookup.Bound(parent)
		defer done()
		cancel()
		<-lctx.Done()
		if !errors.Is(lctx.Err(), context.Canceled) {
			t.Errorf("%v", lctx.Err())
		}
	})
	t.Run("no stage, no bound", func(t *testing.T) {
		t.Parallel()
		lctx, done := lookup.Bound(context.Background())
		defer done()
		if _, ok := lctx.Deadline(); ok {
			t.Error("a deadline")
		}
	})
}

// The wait for a connection of the pool is in the bound.
func TestBoundHoldsTheWaitForThePool(t *testing.T) {
	t.Parallel()
	db := boundtest.SilentStore(t, store.RoleGateway, 1)
	holder, cancel := context.WithTimeout(context.Background(), 2*lookup.Timeout)
	held := make(chan struct{})
	go func() {
		defer close(held)
		_ = db.Unscoped(holder, func(context.Context, store.Tx) error { return nil })
	}()
	defer func() {
		cancel()
		<-held
	}()
	time.Sleep(200 * time.Millisecond) // the one connection is being made for the holder
	err := boundtest.Bounded(t, "the wait for the pool", func(ctx context.Context) error {
		lctx, done := lookup.Bound(ctx)
		defer done()
		return db.Unscoped(lctx, func(context.Context, store.Tx) error { return nil })
	})
	if !errors.Is(err, context.DeadlineExceeded) || !store.IsUnavailable(err) {
		t.Errorf("%v", err)
	}
}
