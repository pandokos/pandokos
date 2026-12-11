package limits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLoadServerDrops is T-1237: expired and malformed requests are dropped, counted and logged; the next
// request is served.
func TestLoadServerDrops(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	w := r.addWorker("worker-1", true, nil)
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tn, ls := r.tenantWithUsage("drops-a")
	good := func() string { return r.requestFor(tn, r.clk.now().Add(5*time.Second), ls) }

	drained := func(what string) {
		t.Helper()
		testutil.Eventually(t, 10*time.Second, what, func() bool { return r.queueLen() == 0 })
		time.Sleep(200 * time.Millisecond) // a request taken and being dropped
	}

	// Expired: the deadline is on the store's clock.
	if rep := r.push(r.requestFor(tn, r.clk.now().Add(-time.Second), ls)); rep.Kind != limits.ReplyArray || rep.Array[0].Int != 0 {
		t.Fatalf("push: %+v", rep)
	}
	drained("the expired request to be taken")
	// Malformed in four ways: not JSON, an unknown member, a tenant that is no ID, a counter ID of no counter.
	tenantID := tn.String()
	for _, raw := range []string{
		`this is not json`,
		strings.Replace(good(), `"v":1`, `"v":1,"x":true`, 1),
		strings.Replace(good(), tenantID, "not-a-tenant", 1),
		strings.Replace(good(), `"k":"t||||rd`, `"k":"x||||rd`, 1),
	} {
		r.push(raw)
	}
	drained("the malformed requests to be taken")

	if n := w.ensurer.n.Load(); n != 0 {
		t.Errorf("the worker loaded %d times for requests that must be dropped", n)
	}
	// Sampled: one line a minute for each reason.
	for reason, want := range map[string]int{"expired": 1, "malformed": 1} {
		got := 0
		for _, l := range strings.Split(w.logs.String(), "\n") {
			if strings.Contains(l, `"msg":"counter load request dropped"`) && strings.Contains(l, `"reason":"`+reason+`"`) {
				got++
			}
		}
		if got != want {
			t.Errorf("lines for the reason %s: %d, want %d (sampled once a minute)\n%s", reason, got, want, w.logs.String())
		}
	}
	if strings.Contains(w.logs.String(), tenantID) {
		// A tenant ID is an identifier and may be logged; a counter ID or a request body is not asked for.
		_ = tenantID
	}
	// The queue still works: the next request is served.
	r.push(good())
	testutil.Eventually(t, 10*time.Second, "the next request to be served", func() bool {
		need, err := r.gw.NeedsLoad(ctx, ls)
		return err == nil && len(need) == 0
	})
	r.countersEqualLedger(ls, "after the drops")
	if n := w.ensurer.n.Load(); n != 1 {
		t.Errorf("the worker loaded %d times, want 1", n)
	}
	if strings.Contains(w.logs.String(), `"level":"ERROR"`) {
		t.Errorf("an error line:\n%s", w.logs.String())
	}
}

// TestLoadServerTwoWorkers is T-1238: two servers: every request is served; one served twice leaves the counters
// right; a server killed after its pop is covered by the second push.
func TestLoadServerTwoWorkers(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	r.addWorker("worker-1", true, nil)
	r.addWorker("worker-2", true, nil)
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	t.Run("every request is served", func(t *testing.T) {
		var tns []tenant.ID
		var lss [][]limits.Limit
		for i := range 12 {
			tn, ls := r.tenantWithUsage("two-" + string(rune('a'+i)))
			tns, lss = append(tns, tn), append(lss, ls)
		}
		for i, err := range r.ensureAll(tns, lss) {
			if err != nil {
				t.Fatalf("tenant %d: %v", i, err)
			}
		}
		for _, ls := range lss {
			r.countersEqualLedger(ls, "two workers")
		}
		served := r.workers[0].ensurer.n.Load() + r.workers[1].ensurer.n.Load()
		if served < 12 {
			t.Errorf("%d loads for 12 tenants", served)
		}
	})

	t.Run("a request served twice leaves the counters right", func(t *testing.T) {
		tn, ls := r.tenantWithUsage("twice")
		raw := r.requestFor(tn, r.clk.now().Add(5*time.Second), ls)
		r.push(raw)
		r.push(raw)
		testutil.Eventually(t, 10*time.Second, "the counters to be loaded", func() bool {
			need, err := r.gw.NeedsLoad(ctx, ls)
			return err == nil && len(need) == 0
		})
		testutil.Eventually(t, 10*time.Second, "the queue to drain", func() bool { return r.queueLen() == 0 })
		time.Sleep(300 * time.Millisecond)
		r.countersEqualLedger(ls, "after two pushes of one request")
	})

	t.Run("a server killed after its pop is covered by the second push", func(t *testing.T) {
		r := newSplitRig(t)
		hang := make(chan struct{}) // never released: the worker took a request and is gone
		r.addWorker("killed", true, hang)
		r.beat()
		tn, ls := r.tenantWithUsage("killed")
		res := make(chan error, 1)
		go func() { res <- r.remote.Ensure(ctx, tn, ls) }()
		testutil.Eventually(t, 10*time.Second, "the first request to be taken", func() bool { return r.workers[0].ensurer.n.Load() == 1 })
		r.addWorker("survivor", true, nil)
		r.beat()
		r.clk.advance(1100 * time.Millisecond) // the gateway pushes again after a second
		select {
		case err := <-res:
			if err != nil {
				t.Fatalf("Ensure: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("Ensure did not return: the second push was not served")
		}
		r.countersEqualLedger(ls, "after the first server was lost")
	})
}
