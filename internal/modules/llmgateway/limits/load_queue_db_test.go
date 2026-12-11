package limits_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestLoadQueue is T-1233: push, order, full at 1024 with its status, the lifetime of the list.
func TestLoadQueue(t *testing.T) {
	t.Parallel()
	srv := valkeytest.New(t)
	c := srv.Client(t)
	conn := limitsadapter.Scripter(c)
	key := srv.Prefix() + ":1:lq"
	body, ok := limits.ScriptSource("loadreq")
	if !ok {
		t.Fatal("the script loadreq is not embedded")
	}
	sc := limits.Script{Name: "loadreq", Body: body}
	ctx := context.Background()
	push := func(v string) (status, length int64) {
		t.Helper()
		rep, err := conn.Run(ctx, sc, []string{key}, []string{v, "1024", "60000"})
		if err != nil {
			t.Fatalf("loadreq: %v", err)
		}
		if rep.Kind != limits.ReplyArray || len(rep.Array) != 2 {
			t.Fatalf("loadreq answered %+v, want [status, length]", rep)
		}
		return rep.Array[0].Int, rep.Array[1].Int
	}
	do := func(cmd ...string) limits.Reply {
		t.Helper()
		rep, err := conn.Do(ctx, cmd...)
		if err != nil {
			t.Fatalf("%v: %v", cmd, err)
		}
		return rep
	}

	t.Run("push and order", func(t *testing.T) {
		for i := 1; i <= 3; i++ {
			if st, n := push(fmt.Sprintf("request-%d", i)); st != 0 || n != int64(i) {
				t.Fatalf("push %d: status %d, length %d", i, st, n)
			}
		}
		for i := 1; i <= 3; i++ {
			if got := do("LPOP", key); got.Str != fmt.Sprintf("request-%d", i) {
				t.Errorf("pop %d: %q: the queue is first in, first out", i, got.Str)
			}
		}
		if do("LLEN", key).Int != 0 {
			t.Error("the queue is not empty")
		}
	})

	t.Run("lifetime of the list", func(t *testing.T) {
		push("alive")
		if ttl := do("PTTL", key).Int; ttl <= 59_000 || ttl > 60_000 {
			t.Errorf("the lifetime of the list is %d ms, want 60000", ttl)
		}
		do("PEXPIRE", key, "5000")
		push("renewed")
		if ttl := do("PTTL", key).Int; ttl <= 59_000 || ttl > 60_000 {
			t.Errorf("the lifetime after a push is %d ms: a push renews it", ttl)
		}
		do("DEL", key)
	})

	t.Run("full at 1024, with its status", func(t *testing.T) {
		for i := 1; i <= 1024; i++ {
			if st, n := push("r"); st != 0 || n != int64(i) {
				t.Fatalf("push %d: status %d, length %d", i, st, n)
			}
		}
		st, n := push("one too many")
		if st == 0 || n != 1024 {
			t.Errorf("the 1025th push: status %d, length %d, want a status of its own and length 1024", st, n)
		}
		if st != 7 {
			t.Errorf("the status of a full queue is %d, want 7: the next free code after 0 to 6", st)
		}
		if do("LLEN", key).Int != 1024 {
			t.Errorf("the queue grew past 1024: %d", do("LLEN", key).Int)
		}
		do("LPOP", key)
		if st, _ := push("room again"); st != 0 {
			t.Errorf("a push after a pop: status %d", st)
		}
		do("DEL", key)
	})
}

// TestPeriodTenantIndex is T-1239: install adds the tenant to the index; a worker that never served it folds it;
// three workers fold an interval once; a tenant without state leaves the index.
func TestPeriodTenantIndex(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	for _, n := range []string{"worker-1", "worker-2", "worker-3"} {
		r.addWorker(n, n == "worker-1", nil)
	}
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tn, ls := r.tenantWithUsage("index-a")
	other, otherLs := r.tenantWithUsage("index-b")

	has := func(w *splitWorker, id tenant.ID) bool {
		t.Helper()
		ids, err := w.sh.PeriodTenants(ctx)
		if err != nil {
			t.Fatalf("PeriodTenants: %v", err)
		}
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	}
	if has(r.workers[1], tn) {
		t.Fatal("a tenant nobody loaded is in the index")
	}
	if err := r.remote.Ensure(ctx, tn, ls); err != nil {
		t.Fatal(err)
	}
	for _, w := range r.workers {
		if !has(w, tn) {
			t.Errorf("%s does not see the tenant in the index: a worker that never served it must fold it", w.name)
		}
	}

	t.Run("three workers fold an interval once", func(t *testing.T) {
		if err := r.remote.Ensure(ctx, other, otherLs); err != nil {
			t.Fatal(err)
		}
		// One worker alone, for the cost of folding one tenant's interval.
		r.clk.advance(6 * time.Minute)
		r.beat()
		before := r.watched.n()
		r.workers[0].rec.Tick(ctx)
		alone := r.watched.n() - before
		if alone == 0 {
			t.Fatal("a fold of two tenants did not read the ledger")
		}
		// Now all three, at once, for the next interval.
		r.clk.advance(6 * time.Minute)
		r.beat()
		before = r.watched.n()
		var wg sync.WaitGroup
		for _, w := range r.workers {
			wg.Add(1)
			go func() { defer wg.Done(); w.rec.Tick(ctx) }()
		}
		wg.Wait()
		if got := r.watched.n() - before; got != alone {
			t.Errorf("three workers read the ledger %d times for an interval that one worker reads %d times for: the interval is folded once", got, alone)
		}
		r.countersEqualLedger(ls, "after the folds")
		r.countersEqualLedger(otherLs, "after the folds")
	})

	t.Run("a tenant without state leaves the index", func(t *testing.T) {
		stateKey := r.prefix() + ":{" + tn.String() + "}:m"
		if rep, err := limitsadapter.Scripter(r.client()).Do(ctx, "DEL", stateKey); err != nil || rep.Int != 1 {
			t.Fatalf("DEL of the state: %+v, %v", rep, err)
		}
		r.clk.advance(6 * time.Minute)
		r.beat()
		r.workers[1].rec.Tick(ctx)
		for _, w := range r.workers {
			if has(w, tn) {
				t.Errorf("%s still has a tenant whose state is gone in the index", w.name)
			}
		}
		if !has(r.workers[0], other) {
			t.Error("a tenant with state left the index")
		}
	})
	_ = limits.ErrNoWorker
}
