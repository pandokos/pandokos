package psgateway

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func waiters(q *turnQueue) (n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, w := range q.waiting {
		n += len(w)
	}
	return n
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never")
		}
	}
}

// line takes a turn for each tenant, one after the other, and tells the order in which they are had.
func line(t *testing.T, q *turnQueue, tenants ...tenant.ID) []tenant.ID {
	t.Helper()
	var mu sync.Mutex
	var order []tenant.ID
	var wg sync.WaitGroup
	for _, id := range tenants {
		n := waiters(q)
		wg.Go(func() {
			if err := q.take(context.Background(), id); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, id)
			mu.Unlock()
			q.give()
		})
		until(t, func() bool { return waiters(q) == n+1 })
	}
	q.give()
	wg.Wait()
	return order
}

func TestTurnsInTurn(t *testing.T) {
	a, b, c := tenant.ID{1}, tenant.ID{2}, tenant.ID{3}
	q := newTurnQueue(1)
	if err := q.take(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	// a has had a turn: whoever has had none goes first, then the tenants take one each.
	got := line(t, q, a, a, a, c, c, b)
	if want := []tenant.ID{c, b, a, c, a, a}; !slices.Equal(got, want) {
		t.Errorf("order %v", got)
	}
}

// A tenant that has had no turn waits for the batches that are out alone, however many wait before it.
func TestTurnsNewTenantGoesFirst(t *testing.T) {
	q := newTurnQueue(1)
	var busy []tenant.ID
	for i := range byte(5) {
		id := tenant.ID{i + 1}
		if err := q.take(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		q.give()
		busy = append(busy, id, id)
	}
	if err := q.take(context.Background(), busy[0]); err != nil {
		t.Fatal(err)
	}
	fresh := tenant.ID{9}
	if got := line(t, q, append(busy, fresh)...); got[0] != fresh {
		t.Errorf("order %v", got)
	}
}

func TestTurnsCallerGoesAway(t *testing.T) {
	a, b := tenant.ID{1}, tenant.ID{2}
	q := newTurnQueue(1)
	if err := q.take(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- q.take(ctx, b) }()
	until(t, func() bool { return waiters(q) == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	q.give()
	if q.free != 1 || len(q.waiting) != 0 {
		t.Errorf("%d free, %d tenants waiting", q.free, len(q.waiting))
	}
	if err := q.take(ctx, a); err == nil || q.free != 1 {
		t.Error("a caller that is gone takes a turn")
	}
}

// Many callers that go away while turns are given: no turn is lost. Run with -race.
func TestTurnsRace(t *testing.T) {
	q := newTurnQueue(2)
	var mu sync.Mutex
	out, most := 0, 0
	var wg sync.WaitGroup
	for i := range 400 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%7)*100*time.Microsecond)
			defer cancel()
			if q.take(ctx, tenant.ID{byte(i % 5)}) != nil {
				return
			}
			mu.Lock()
			out++
			most = max(most, out)
			mu.Unlock()
			time.Sleep(50 * time.Microsecond)
			mu.Lock()
			out--
			mu.Unlock()
			q.give()
		})
	}
	wg.Wait()
	if most > 2 || q.free != 2 || len(q.waiting) != 0 {
		t.Errorf("%d at once, %d free, %d tenants waiting", most, q.free, len(q.waiting))
	}
}
