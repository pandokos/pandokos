package limits

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The errors of a load that goes through the counter store to a worker (sprint 8.2, section 5.6). The resolver
// treats each as a failure of the store for the request: 503 under refuse, unverified under allow.
var (
	// ErrNoWorker: no live worker is known to this instance.
	ErrNoWorker = errors.New("limits: no worker is running")
	// ErrLoadTimeout: the worker did not install the counters within the bound of a load.
	ErrLoadTimeout = errors.New("limits: the counters were not loaded in time")
	// ErrLoadQueueFull: the queue of load requests is full.
	ErrLoadQueueFull = errors.New("limits: the load queue is full")
)

// repushEvery is how long a request waits before it is pushed again: a worker that took it may have died.
const repushEvery = time.Second

// pollSteps are the waits before the first checks of the store after a push; every later wait is pollLater.
var pollSteps = [...]time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond}

const pollLater = 100 * time.Millisecond

// RemoteOptions configure a Remote.
type RemoteOptions struct {
	Store  *Shared // required
	Logger *slog.Logger
	// Observe is told how each wait ended: result is one of loaded, no_worker, timeout, queue_full, error. Nil:
	// nobody.
	Observe func(result string, d time.Duration)
}

// Remote is the Ensurer of a process without the worker role: it asks a worker, through the counter store,
// to load the period counters from the ledger.
type Remote struct {
	o RemoteOptions

	mu      sync.Mutex
	flights map[tenant.ID]*flight
}

// flight is the load one request of a tenant runs for all that need the same: the others wait for it.
type flight struct {
	done chan struct{}
	err  error
}

// NewRemote returns a Remote.
func NewRemote(o RemoteOptions) (*Remote, error) {
	if o.Store == nil {
		return nil, errors.New("limits: the remote loader needs a store")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	return &Remote{o: o, flights: map[tenant.ID]*flight{}}, nil
}

// Ensure makes sure the period counters of ls are loaded, by asking a worker. Nothing to load: it returns at
// once. No live worker: ErrNoWorker at once. Otherwise one request of a tenant is in flight at a time in this
// process; the others of the tenant wait for it and, when their own counters are still missing, ask in turn.
func (r *Remote) Ensure(ctx context.Context, t tenant.ID, ls []Limit) (rerr error) {
	began := time.Now()
	result := "loaded"
	defer func() {
		if r.o.Observe != nil && result != "" {
			r.o.Observe(result, time.Since(began))
		}
	}()
	needs, err := r.o.Store.NeedsLoad(ctx, ls)
	if err != nil {
		result = ""
		return err
	}
	if len(needs) == 0 {
		result = "" // nothing was asked of a worker
		return nil
	}
	asked := needs
	defer func() {
		// A load that failed leaves the counters missing: the caller drops those period limits for its request
		// (Missing) and enforces the rest, and asks no second time.
		if rerr != nil {
			r.o.Store.markMissing(asked)
		}
	}()
	for {
		f, leader := r.join(t)
		if leader {
			err = r.load(ctx, t, needs)
			r.leave(t, f, err)
			result = resultOf(err)
			return err
		}
		select {
		case <-f.done:
		case <-ctx.Done():
			result = "error"
			return ctx.Err()
		}
		if f.err != nil && !errors.Is(f.err, context.Canceled) && !errors.Is(f.err, context.DeadlineExceeded) {
			result = resultOf(f.err)
			return f.err // the leader's failure is the failure of everyone who waited for it
		}
		if needs, err = r.o.Store.NeedsLoad(ctx, needs); err != nil {
			result = "error"
			return err
		}
		if len(needs) == 0 {
			return nil
		}
	}
}

func resultOf(err error) string {
	switch {
	case err == nil:
		return "loaded"
	case errors.Is(err, ErrNoWorker):
		return "no_worker"
	case errors.Is(err, ErrLoadTimeout):
		return "timeout"
	case errors.Is(err, ErrLoadQueueFull):
		return "queue_full"
	}
	return "error"
}

func (r *Remote) join(t tenant.ID) (*flight, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.flights[t]; ok {
		return f, false
	}
	f := &flight{done: make(chan struct{})}
	r.flights[t] = f
	return f, true
}

func (r *Remote) leave(t tenant.ID, f *flight, err error) {
	r.mu.Lock()
	delete(r.flights, t)
	r.mu.Unlock()
	f.err = err
	close(f.done)
}

// load is the leader's work: push, then ask the store again until nothing is missing, the bound of a load
// (ensureTimeout) is reached, or ctx ends. Time is the instance's clock, as everywhere in the store.
func (r *Remote) load(ctx context.Context, t tenant.ID, needs []Limit) error {
	st := r.o.Store
	if st.Workers() == 0 {
		return ErrNoWorker
	}
	cs := make([]loadCounter, len(needs))
	for i, l := range needs {
		cs[i] = loadCounter{ID: counterID(keyOf(l)), PeriodEnd: l.Period.End.Unix()}
	}
	start := st.clock()
	reqs := splitLoadRequests(t.String(), st.serverNow().Add(ensureTimeout).UnixMilli(), cs)
	raws := make([][]byte, len(reqs))
	for i, q := range reqs {
		b, err := encodeLoadRequest(q)
		if err != nil {
			return err
		}
		raws[i] = b
	}
	org := organizationOwned(needs)
	push := func() error {
		for _, b := range raws {
			if err := st.pushLoad(ctx, b, org); err != nil {
				return err
			}
		}
		return nil
	}
	if err := push(); err != nil {
		return err
	}
	pushed, pushedAt := st.clock(), time.Now()
	began := pushedAt
	for step := 0; ; step++ {
		wait := pollLater
		if step < len(pollSteps) {
			wait = pollSteps[step]
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		var err error
		if needs, err = st.Recheck(ctx, needs); err != nil {
			return err
		}
		if len(needs) == 0 {
			return nil
		}
		now := st.clock()
		switch {
		case now.Sub(start) >= ensureTimeout || time.Since(began) >= ensureTimeout:
			// The store's clock bounds a load; this process's own clock bounds it too, so that a load never waits longer.
			return ErrLoadTimeout
		case now.Sub(pushed) >= repushEvery || time.Since(pushedAt) >= repushEvery:
			// A second of the store's clock or of this process's: a worker that took the request may be gone.
			if err := push(); err != nil {
				return err
			}
			pushed, pushedAt = now, time.Now()
		}
	}
}
