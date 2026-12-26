package lookup

import (
	"context"
	"sync"
)

// Shared makes the callers that need the same answer at the same time wait for one read of it. It keeps no answer:
// the cache of its user does. What outdates the answers of the cache must be part of K, a counter that each
// invalidation changes: then a caller that arrives after an invalidation never waits for a read begun before it.
// The zero value is ready. It is safe for concurrent use and holds one entry for each read in progress.
type Shared[K comparable, V any] struct {
	mu      sync.Mutex
	flights map[K]*flight[V]
}

// flight is one read in progress. val, err and the panic are written before done is closed, and not after.
type flight[V any] struct {
	done     chan struct{}
	unstaged chan struct{} // closed when the read says EndStage
	cancel   context.CancelFunc
	waiting  int // guarded by Shared.mu

	val      V
	err      error
	panicked any
}

type endStageKey struct{}

// EndStage is called by a read that Shared runs, when what is left of it is no read of the stage: the call to a key
// service that opens what was read has a bound of its own. From then on the callers wait for as long as their own
// contexts last. Anywhere else it does nothing.
func EndStage(ctx context.Context) {
	if end, ok := ctx.Value(endStageKey{}).(func()); ok {
		end()
	}
}

// Do returns the answer of read for key: of the one in progress when there is one, else of one it starts. The answer
// is shared by the callers and must not be changed.
//
// The read has a stage of its own (Start) and does not end with the caller that started it: it is cancelled when
// nobody waits for it any more. It needs no place of a Gate: each caller takes its own before it waits (Take), and
// gives it back when the read says EndStage. A caller waits until its context ends or what is left of its stage is spent (Bound),
// and gets the error of its context then. A panic of read is one of each caller.
//
// read looks in the cache again before it reads, since the read before it may have ended after the caller's own look,
// and puts its answer in the cache before it returns, unless its context has ended.
func (s *Shared[K, V]) Do(ctx context.Context, key K, read func(ctx context.Context) (V, error)) (V, error) {
	var none V
	if err := ctx.Err(); err != nil {
		return none, err
	}
	// The caller takes its place before a read is started for it: a call that is refused starts none.
	wctx, done := Bound(ctx)
	defer done()
	if err := Take(wctx); err != nil {
		return none, err
	}
	s.mu.Lock()
	f := s.flights[key]
	if f == nil {
		f = &flight[V]{done: make(chan struct{}), unstaged: make(chan struct{})}
		rctx := context.WithValue(Start(WithoutPlace(context.WithoutCancel(ctx))), endStageKey{}, sync.OnceFunc(func() { close(f.unstaged) }))
		rctx, f.cancel = context.WithCancel(rctx)
		if s.flights == nil {
			s.flights = map[K]*flight[V]{}
		}
		s.flights[key] = f
		go s.run(rctx, key, f, read)
	}
	f.waiting++
	s.mu.Unlock()

	select {
	case <-f.done:
	case <-wctx.Done():
		s.leave(key, f)
		return none, wctx.Err()
	case <-f.unstaged:
		done()
		Pause(ctx) // what is left is no read of the database
		select {
		case <-f.done:
		case <-ctx.Done():
			s.leave(key, f)
			return none, ctx.Err()
		}
	}
	if f.panicked != nil {
		panic(f.panicked)
	}
	return f.val, f.err
}

func (s *Shared[K, V]) run(ctx context.Context, key K, f *flight[V], read func(ctx context.Context) (V, error)) {
	defer func() {
		f.panicked = recover()
		f.cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.forget(key, f)
		close(f.done)
	}()
	f.val, f.err = read(ctx)
}

// leave takes a caller away from a read, and ends the read that nobody waits for.
func (s *Shared[K, V]) leave(key K, f *flight[V]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.waiting--; f.waiting == 0 {
		s.forget(key, f) // nobody can join a read that is being ended
		f.cancel()
	}
}

func (s *Shared[K, V]) forget(key K, f *flight[V]) {
	if s.flights[key] == f {
		delete(s.flights, key)
	}
}

// Waiting is how many callers wait for a read in progress.
func (s *Shared[K, V]) Waiting() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.flights {
		n += f.waiting
	}
	return n
}
