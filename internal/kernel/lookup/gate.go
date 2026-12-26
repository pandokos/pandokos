package lookup

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Gate bounds how many calls of a process read at the same time what they did not find cached. A call that reads
// takes a place, and keeps it until it has read all it needs: the calls that hold a place end their reads quickly,
// one after the other, and the others wait for a place and have done no work yet. Without it, more calls than the
// database can serve all go forward together, each waits for a connection before every read, and they reach the end
// of their stage (Timeout) when most of their reads are done and lost.
//
// A call that would wait too long for its first place is refused at once, before it reads anything. A call that
// only reads what is cached never asks for a place.
type Gate struct {
	places int

	mu    sync.Mutex
	held  int
	again []*waiter     // calls that gave their place back and need one again: they go first
	first []*waiter     // calls that wait for their first place, the oldest first
	hold  time.Duration // how long a call holds a place in all, smoothed

	refused atomic.Int64
}

type waiter struct {
	granted chan struct{} // closed when the place is given
}

// NewGate returns a gate of so many places. With no place, nil is returned: a nil gate bounds nothing.
func NewGate(places int) *Gate {
	if places <= 0 {
		return nil
	}
	return &Gate{places: places}
}

// Refused is how many calls the gate did not let read: those refused at once, and those whose stage ended while
// they waited for a place. A call whose caller went away while it waited is not one.
func (g *Gate) Refused() int64 {
	if g == nil {
		return 0
	}
	return g.refused.Load()
}

type turnKey struct{}

// turn is the place of one call: none yet, one that is held, or none any more.
type turn struct {
	g *Gate

	mu      sync.Mutex
	state   turnState
	since   time.Time     // when the place that is held was given
	total   time.Duration // how long the call has held places before this one
	was     bool          // it has held a place
	refused bool
}

type turnState int

const (
	turnNone turnState = iota // no place: the next read asks for one
	turnHeld
	turnLeft // the call reads without a place from now on
)

// Enter returns the context of a call that needs a place of the gate for what it reads from the database, and what
// gives the place back for good. The place is taken at the first read, or wait for a read that others share, that is
// made with the returned context or one derived from it. After leave the call needs no place any more: what it reads
// later is not held back. leave must be called, and may be called more than once.
func (g *Gate) Enter(ctx context.Context) (entered context.Context, leave func()) {
	if g == nil {
		return ctx, func() {}
	}
	t := &turn{g: g}
	return context.WithValue(ctx, turnKey{}, t), func() { t.release(turnLeft) }
}

// WithoutPlace returns a context whose reads need no place: the one of a read that several calls share. The calls
// that wait for it hold their own places, so the read can never wait for a place that one of them holds.
func WithoutPlace(ctx context.Context) context.Context {
	if ctx.Value(turnKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, turnKey{}, (*turn)(nil))
}

// Take takes the place of the call of ctx, if it has entered a gate and holds none. It waits for a place for as long
// as ctx lasts. A call that is refused, at once or after a wait, gets context.DeadlineExceeded, or the error of ctx
// if ctx has ended: it must not read. The answer of a refused call stays a refusal.
func Take(ctx context.Context) error {
	t, _ := ctx.Value(turnKey{}).(*turn)
	if t == nil {
		return nil
	}
	return t.take(ctx)
}

// Admit is Take within what is left of the stage of ctx (Bound): for a call that is about to start a read that
// others may share, or to wait for one.
func Admit(ctx context.Context) error {
	ctx, done := Bound(ctx)
	defer done()
	return Take(ctx)
}

// Pause gives back the place of the call of ctx until its next read, which takes one before the calls that wait for
// their first: a call does so before it waits for something that is not the database, the body of its request or a
// key service.
func Pause(ctx context.Context) {
	if t, _ := ctx.Value(turnKey{}).(*turn); t != nil {
		t.release(turnNone)
	}
}

func (t *turn) take(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.state != turnNone:
		return nil
	case t.refused:
		return context.DeadlineExceeded
	}
	if err := t.g.acquire(ctx, t.was); err != nil {
		t.refused = true
		if errors.Is(err, context.DeadlineExceeded) { // not a caller that went away: the gate refused nothing then
			t.g.refused.Add(1)
		}
		return err
	}
	t.state, t.since, t.was = turnHeld, time.Now(), true
	return nil
}

func (t *turn) release(to turnState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state == turnHeld {
		t.total += time.Since(t.since)
		t.g.release()
	}
	if t.state != turnLeft {
		t.state = to
	}
	if to == turnLeft && t.total > 0 {
		t.g.held1(t.total)
		t.total = 0
	}
}

// acquire takes a place, at once or when one is given back.
func (g *Gate) acquire(ctx context.Context, again bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	if g.held < g.places { // nobody waits: a place that is given back goes to the first that waits
		g.held++
		g.mu.Unlock()
		return nil
	}
	if !again && !g.worthWaiting(ctx) {
		g.mu.Unlock()
		return context.DeadlineExceeded
	}
	w := &waiter{granted: make(chan struct{})}
	if again {
		g.again = append(g.again, w)
	} else {
		g.first = append(g.first, w)
	}
	g.mu.Unlock()

	select {
	case <-w.granted:
		return nil
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-w.granted: // given while the call was leaving: it goes to the next
		g.releaseLocked()
	default:
		g.again, g.first = without(g.again, w), without(g.first, w)
	}
	return ctx.Err()
}

// worthWaiting reports whether a call that joins the queue now is likely to have its place within half of what is
// left of its stage: the other half is for its reads. The calls before it each hold a place for about as long as the
// last ones did. A context without a deadline waits.
func (g *Gate) worthWaiting(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	if !ok {
		return true
	}
	wait := time.Duration(len(g.first)+1) * g.hold / time.Duration(g.places)
	return wait <= time.Until(deadline)/2
}

func (g *Gate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.releaseLocked()
}

// releaseLocked gives a place to the call that waits longest, one that held a place before first, or frees it.
func (g *Gate) releaseLocked() {
	for _, q := range []*[]*waiter{&g.again, &g.first} {
		if len(*q) > 0 {
			w := (*q)[0]
			(*q)[0] = nil
			*q = (*q)[1:]
			close(w.granted)
			return
		}
	}
	g.held--
}

// held1 counts how long one call held its places.
func (g *Gate) held1(d time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hold == 0 {
		g.hold = d
		return
	}
	g.hold += (d - g.hold) / 8
}

func without(q []*waiter, w *waiter) []*waiter {
	for i := range q {
		if q[i] == w {
			return append(q[:i], q[i+1:]...)
		}
	}
	return q
}
