package psgateway

import (
	"context"
	"slices"
	"sync"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// turnQueue lets a number of requests be at the recognizer at once. Of the tenants that wait, the next turn is of
// the one whose last turn is the oldest, one that never had one first: the tenants take turns, and a tenant that
// comes to ask waits for no more than the requests that are out and those of tenants that waited longer. The calls
// of one tenant are served in the order in which they came. It starts no goroutine.
type turnQueue struct {
	mu      sync.Mutex
	free    int
	waiting map[tenant.ID][]*waiter // no tenant has an empty list
	// last is the number of the last turn of each tenant, turns and came count the turns and the waiters.
	last        map[tenant.ID]uint64
	turns, came uint64
}

type waiter struct {
	came uint64
	turn chan struct{} // closed when the turn is given
}

func newTurnQueue(n int) *turnQueue {
	return &turnQueue{free: n, waiting: map[tenant.ID][]*waiter{}, last: map[tenant.ID]uint64{}}
}

// take waits for a turn of the tenant. On a nil error the caller has it and must call give; else ctx has ended.
func (q *turnQueue) take(ctx context.Context, id tenant.ID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	q.came++
	w := &waiter{came: q.came, turn: make(chan struct{})}
	q.waiting[id] = append(q.waiting[id], w)
	q.grant()
	q.mu.Unlock()
	select {
	case <-w.turn:
	case <-ctx.Done():
	}
	err := ctx.Err()
	if err == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if i := slices.Index(q.waiting[id], w); i >= 0 {
		q.remove(id, i)
	} else { // the turn was given meanwhile: it goes back
		q.free++
		q.grant()
	}
	return err
}

// give ends a turn.
func (q *turnQueue) give() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.free++
	q.grant()
}

func (q *turnQueue) remove(id tenant.ID, i int) {
	if q.waiting[id] = slices.Delete(q.waiting[id], i, i+1); len(q.waiting[id]) == 0 {
		delete(q.waiting, id)
	}
}

// grant gives the free turns. The lock is held.
func (q *turnQueue) grant() {
	for q.free > 0 && len(q.waiting) > 0 {
		var next tenant.ID
		var first *waiter
		for id, list := range q.waiting {
			w := list[0]
			if first == nil || q.last[id] < q.last[next] || q.last[id] == q.last[next] && w.came < first.came {
				next, first = id, w
			}
		}
		q.remove(next, 0)
		q.free--
		q.turns++
		q.last[next] = q.turns
		close(first.turn)
	}
}
