package vault

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// gatedSource holds the first read of a data key until release is closed; every other read goes
// straight through. It is the caller that stays long between its cache miss and its unwrap, for
// instance queued on the database pool.
type gatedSource struct {
	*ukSource
	first   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (g *gatedSource) DataKey(ctx context.Context, id tenant.ID, version int32) (DataKeyRow, error) {
	if g.first.CompareAndSwap(false, true) {
		close(g.entered)
		<-g.release
	}
	return g.ukSource.DataKey(ctx, id, version)
}

// flightWorld is an Unsealer over the gated source and the counting provider (the unwraps of
// ukProvider), with one tenant that has a wrapped data key and one sealed value.
type flightWorld struct {
	*ukWorld
	src    *gatedSource
	tid    tenant.ID
	cuid   string
	sealed []byte
}

func newFlightWorld(t *testing.T) *flightWorld {
	t.Helper()
	w := newUKWorld(t)
	tid := ukTenant(1)
	w.addTenant(tid)
	cuid := ukCred(1)
	sealed := w.seal(tid, cuid, "synthetic-secret")
	gs := &gatedSource{ukSource: w.src, entered: make(chan struct{}), release: make(chan struct{})}
	u, err := NewUnsealer(UnsealerOptions{Domain: gatewayDomain(t), Source: gs, Keyring: InstallationKeyring(w.prov), Logger: telemetry.NewLogger(w.logs, "debug"), Now: w.clk.now, DataKeyTTL: ukTTL})
	if err != nil {
		t.Fatal(err)
	}
	w.u = u
	return &flightWorld{ukWorld: w, src: gs, tid: tid, cuid: cuid, sealed: sealed}
}

// flightRefs returns the callers that wait for the load of the data key of the tenant.
func (w *flightWorld) flightRefs() int {
	w.u.fmu.Lock()
	defer w.u.fmu.Unlock()
	n := 0
	for k, f := range w.u.dekFlights {
		if k.tid == w.tid {
			n += f.refs
		}
	}
	return n
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

type openResult struct {
	got string
	err error
}

func (w *flightWorld) openAsync(ctx context.Context) chan openResult {
	ch := make(chan openResult, 1)
	go func() {
		got, err := w.u.Unseal(ctx, w.tid, w.cuid, 1, w.sealed)
		ch <- openResult{got.Reveal(), err}
	}()
	return ch
}

// TestUnsealerDataKeyFlight: concurrent first calls of a tenant share one load of the data key,
// even when one of them reaches the unwrap after the load of another has ended.
func TestUnsealerDataKeyFlight(t *testing.T) {
	t.Parallel()

	t.Run("a caller held between its cache miss and the unwrap makes no second unwrap", func(t *testing.T) {
		w := newFlightWorld(t)
		held := w.openAsync(context.Background()) // misses the cache, then waits at the database
		<-w.src.entered
		late := w.openAsync(context.Background())
		// Without the flight, the second call completes and caches the key while the first waits;
		// with it, the second call joins the load of the first.
		waitFor(t, "the second call to finish or to join the load", func() bool {
			select {
			case r := <-late:
				late <- r
				return true
			default:
				return w.flightRefs() == 2
			}
		})
		close(w.src.release)
		for name, ch := range map[string]chan openResult{"held": held, "late": late} {
			if r := <-ch; r.err != nil || r.got != "synthetic-secret" {
				t.Errorf("%s call: %q %v", name, r.got, r.err)
			}
		}
		if n := w.prov.unwraps.Load(); n != 1 {
			t.Errorf("%d unwraps for two concurrent first calls, want 1", n)
		}
	})

	t.Run("a waiter that leaves does not cancel the load for the others", func(t *testing.T) {
		w := newFlightWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		leaving := w.openAsync(ctx)
		<-w.src.entered
		staying := w.openAsync(context.Background())
		waitFor(t, "two waiters", func() bool { return w.flightRefs() == 2 })
		cancel()
		r := <-leaving
		if !errors.Is(r.err, ErrUnavailable) || !errors.Is(r.err, context.Canceled) {
			t.Errorf("the waiter that left: %v, want ErrUnavailable wrapping context.Canceled", r.err)
		}
		close(w.src.release)
		if r := <-staying; r.err != nil || r.got != "synthetic-secret" {
			t.Errorf("the waiter that stayed: %q %v", r.got, r.err)
		}
		if n := w.prov.unwraps.Load(); n != 1 {
			t.Errorf("%d unwraps, want 1", n)
		}
	})

	t.Run("a load nobody waits for is cancelled and leaves no flight", func(t *testing.T) {
		w := newFlightWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		only := w.openAsync(ctx)
		<-w.src.entered
		cancel()
		if r := <-only; !errors.Is(r.err, ErrUnavailable) {
			t.Errorf("Unseal: %v, want ErrUnavailable", r.err)
		}
		close(w.src.release)
		// The flight leaves dekFlights as soon as its last waiter does, while its goroutine is
		// still held at the read: wait for the goroutine itself, or the check below races it (#98).
		w.u.loads.Wait()
		w.u.fmu.Lock()
		flights := len(w.u.dekFlights)
		w.u.fmu.Unlock()
		if flights != 0 {
			t.Errorf("%d flights left", flights)
		}
		if _, ok := w.u.cachedDataKey(w.tid, 1); ok {
			t.Error("the data key was cached by a load that was cancelled")
		}
		// The next call starts a fresh load and succeeds.
		if r := <-w.openAsync(context.Background()); r.err != nil || r.got != "synthetic-secret" {
			t.Errorf("the next call: %q %v", r.got, r.err)
		}
	})

	t.Run("a load that started before a flush is not joined by a call after it", func(t *testing.T) {
		w := newFlightWorld(t)
		before := w.openAsync(context.Background())
		<-w.src.entered
		w.u.Flush()
		after := w.openAsync(context.Background())
		if r := <-after; r.err != nil || r.got != "synthetic-secret" {
			t.Fatalf("the call after the flush: %q %v", r.got, r.err)
		}
		if n := w.prov.unwraps.Load(); n != 1 {
			t.Errorf("%d unwraps before the older load is released, want 1: the call after the flush loads on its own", n)
		}
		close(w.src.release)
		if r := <-before; r.err != nil || r.got != "synthetic-secret" {
			t.Errorf("the call before the flush: %q %v", r.got, r.err)
		}
	})

	t.Run("every waiter gets the same mapped error", func(t *testing.T) {
		w := newFlightWorld(t)
		w.src.setErr(errors.New("database down"))
		var wg sync.WaitGroup
		errs := make([]error, 5)
		first := w.openAsync(context.Background())
		<-w.src.entered
		for i := 1; i < len(errs); i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = w.u.Unseal(context.Background(), w.tid, w.cuid, 1, w.sealed)
			}()
		}
		waitFor(t, "all waiters", func() bool { return w.flightRefs() == len(errs) })
		close(w.src.release)
		wg.Wait()
		errs[0] = (<-first).err
		for i, err := range errs {
			if !errors.Is(err, ErrUnavailable) {
				t.Errorf("call %d: %v, want ErrUnavailable", i, err)
			}
		}
		if n := w.prov.unwraps.Load(); n != 0 {
			t.Errorf("%d unwraps with the database down", n)
		}
	})
}
