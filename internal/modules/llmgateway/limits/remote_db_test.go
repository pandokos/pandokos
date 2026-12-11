package limits_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestRemoteEnsure is T-1234: a gateway store with a Remote and a worker's LoadServer: Ensure returns when the
// counters are installed, they equal limits.Sum over the ledger, and fifty concurrent requests of one tenant
// cause one push and one ledger read.
func TestRemoteEnsure(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	r.addWorker("worker-1", true, nil)
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	tn, ls := r.tenantWithUsage("remote-a")
	need, err := r.gw.NeedsLoad(ctx, ls)
	if err != nil || len(need) != len(ls) {
		t.Fatalf("before the load: %d counters need one, %v", len(need), err)
	}
	reads := r.watched.n()
	pushes := r.gwSpy.count("loadreq", -1)
	if err := r.remote.Ensure(ctx, tn, ls); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	readsOne, pushesOne := r.watched.n()-reads, r.gwSpy.count("loadreq", -1)-pushes
	if need, err := r.gw.NeedsLoad(ctx, ls); err != nil || len(need) != 0 {
		t.Errorf("after Ensure: %d counters still need a load, %v", len(need), err)
	}
	r.countersEqualLedger(ls, "after Ensure")
	if readsOne < 1 {
		t.Errorf("a load read the ledger %d times", readsOne)
	}
	if pushesOne != 1 {
		t.Errorf("a load pushed %d requests, want 1", pushesOne)
	}
	if n := r.workers[0].ensurer.n.Load(); n != 1 {
		t.Errorf("the worker served %d loads, want 1", n)
	}
	// Ensure of what is loaded returns at once and pushes nothing.
	pushes = r.gwSpy.count("loadreq", -1)
	if err := r.remote.Ensure(ctx, tn, ls); err != nil || r.gwSpy.count("loadreq", -1) != pushes {
		t.Errorf("Ensure of loaded counters: %v, %d new pushes", err, r.gwSpy.count("loadreq", -1)-pushes)
	}

	t.Run("fifty concurrent requests of one tenant", func(t *testing.T) {
		tn2, ls2 := r.tenantWithUsage("remote-b")
		reads, pushes := r.watched.n(), r.gwSpy.count("loadreq", -1)
		var wg sync.WaitGroup
		errs := make([]error, 50)
		for i := range errs {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = r.remote.Ensure(ctx, tn2, ls2) }()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("request %d: %v", i, err)
			}
		}
		if got := r.gwSpy.count("loadreq", -1) - pushes; got != 1 {
			t.Errorf("fifty requests pushed %d times, want 1: one flight per tenant", got)
		}
		if got := r.watched.n() - reads; got != readsOne {
			t.Errorf("fifty requests read the ledger %d times, one load reads it %d times", got, readsOne)
		}
		r.countersEqualLedger(ls2, "after fifty requests")
	})

	t.Run("a tenant's counters are loaded by their request, not ahead", func(t *testing.T) {
		tn3, ls3 := r.tenantWithUsage("remote-c")
		if need, _ := r.gw.NeedsLoad(ctx, ls3); len(need) != len(ls3) {
			t.Errorf("a tenant nobody asked for has %d of %d counters to load", len(need), len(ls3))
		}
		_ = tn3
	})
}

// TestRemoteEnsureNoWorker is T-1235: with no worker known Ensure answers ErrNoWorker in under 50 ms with
// nothing pushed; with a worker back the next call loads.
func TestRemoteEnsureNoWorker(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tn, ls := r.tenantWithUsage("noworker-a")
	if err := r.gw.Beat(ctx); err != nil {
		t.Fatal(err)
	}
	if r.gw.Workers() != 0 {
		t.Fatalf("workers: %d", r.gw.Workers())
	}
	start := time.Now()
	err := r.remote.Ensure(ctx, tn, ls)
	took := time.Since(start)
	if !errors.Is(err, limits.ErrNoWorker) {
		t.Fatalf("Ensure with no worker: %v, want ErrNoWorker", err)
	}
	if took > 50*time.Millisecond {
		t.Errorf("ErrNoWorker took %v, want under 50 ms: nothing to wait for", took)
	}
	if n := r.gwSpy.count("loadreq", -1); n != 0 {
		t.Errorf("%d requests were pushed although no worker is running", n)
	}
	if r.queueLen() != 0 {
		t.Errorf("the queue holds %d requests", r.queueLen())
	}

	r.addWorker("worker-1", true, nil)
	r.beat()
	if r.gw.Workers() != 1 {
		t.Fatalf("workers after one joined: %d", r.gw.Workers())
	}
	if err := r.remote.Ensure(ctx, tn, ls); err != nil {
		t.Fatalf("Ensure with a worker back: %v", err)
	}
	r.countersEqualLedger(ls, "with the worker back")
}

// TestRemoteEnsureTimeout is T-1236: a worker that is a member and does not serve: ErrLoadTimeout at 5 s, the
// request pushed again each second; an install that comes late is harmless. The test moves the clock.
func TestRemoteEnsureTimeout(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	r.addWorker("worker-1", false, nil) // a heartbeat, and no LoadServer
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tn, ls := r.tenantWithUsage("timeout-a")

	res := make(chan error, 1)
	start := time.Now()
	go func() { res <- r.remote.Ensure(ctx, tn, ls) }()
	testutil.Eventually(t, 5*time.Second, "the first push", func() bool { return r.gwSpy.count("loadreq", -1) >= 1 })
	for i := 1; i <= 4; i++ {
		select {
		case err := <-res:
			t.Fatalf("Ensure returned %v after %d s of the clock, before 5 s", err, i-1)
		default:
		}
		r.clk.advance(time.Second)
		testutil.Eventually(t, 5*time.Second, "the request to be pushed again", func() bool { return r.gwSpy.count("loadreq", -1) >= i+1 })
	}
	r.clk.advance(1500 * time.Millisecond)
	select {
	case err := <-res:
		if !errors.Is(err, limits.ErrLoadTimeout) {
			t.Fatalf("Ensure after 5.5 s: %v, want ErrLoadTimeout", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Ensure did not return after 5 s of the clock")
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the test slept %v of real time: the clock is moved, not waited", took)
	}
	if n := r.gwSpy.count("loadreq", -1); n < 5 || n > 8 {
		t.Errorf("%d pushes in 5 s, want one first and one each second", n)
	}

	// A worker that comes late and serves what is left in the queue, and a second install: harmless.
	r.addWorker("worker-2", true, nil)
	r.beat()
	testutil.Eventually(t, 10*time.Second, "the queue to drain", func() bool { return r.queueLen() == 0 })
	if err := r.remote.Ensure(ctx, tn, ls); err != nil {
		t.Fatalf("Ensure once a worker serves: %v", err)
	}
	r.countersEqualLedger(ls, "after a late install")
}
