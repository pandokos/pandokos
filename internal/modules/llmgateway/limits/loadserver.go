package limits

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// BlockingPopper is what LoadServer needs of the counter store's connection beyond Scripter: a pop that waits.
// The adapter of cmd/pandokos returns a Scripter that also implements it; internal/modules/llmgateway/limits imports neither
// the client library nor internal/valkey.
type BlockingPopper interface {
	// BlockingPop removes and returns the head of the first of the lists at keys that is not empty, in the order
	// given, waiting up to wait for one; key is the list it came from.
	BlockingPop(ctx context.Context, wait time.Duration, keys ...string) (key, value string, ok bool, err error)
}

// LoadServerOptions configure a LoadServer.
type LoadServerOptions struct {
	Store      *Shared        // required: the queue's key, the store's clock
	Queue      BlockingPopper // required: the connection the pop waits on
	Reconciler Ensurer        // required: the code of today that reads the ledger and installs
	Logger     *slog.Logger
	// Now is the clock the sampling of the log lines reads; time.Now when nil. The deadline of a request is
	// compared with the store's clock as the Store estimates it.
	Now func() time.Time
	// Observe is told how each request ended: loaded, expired, malformed or error. Nil: nobody.
	Observe func(result string)
}

// maxConcurrentLoads is how many loads a worker runs at a time.
const maxConcurrentLoads = 4

// popWait is how long one pop of the queue waits for a request.
const popWait = time.Second

// LoadServer is the worker's side of the load: it takes requests from the queue and serves them.
type LoadServer struct {
	o LoadServerOptions

	mu     sync.Mutex
	logged map[string]time.Time // the last line for each reason of a drop
}

// NewLoadServer returns a LoadServer.
func NewLoadServer(o LoadServerOptions) (*LoadServer, error) {
	switch {
	case o.Store == nil:
		return nil, errors.New("limits: the load server needs a store")
	case o.Queue == nil:
		return nil, errors.New("limits: the load server needs a connection for the queue")
	case o.Reconciler == nil:
		return nil, errors.New("limits: the load server needs a reconciler")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &LoadServer{o: o, logged: map[string]time.Time{}}, nil
}

// Run serves requests until ctx ends: it pops with a wait of one second on the connection it was given, from the
// queue of tenants and the queue of organizations (whose order it swaps at every pop, so that neither waits behind
// the other), and hands each request to one of four goroutines; it pops no more while four are busy. A request that is past
// its deadline, or malformed, is dropped and counted. A request served twice (two workers, or the gateway's
// second push) is harmless: install leaves an existing counter alone.
func (s *LoadServer) Run(ctx context.Context) {
	sem := make(chan struct{}, maxConcurrentLoads)
	var wg sync.WaitGroup
	defer wg.Wait()
	queues := []string{s.o.Store.keys.loadQueue(), s.o.Store.keys.organizationLoadQueue()}
	for ctx.Err() == nil {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		queues[0], queues[1] = queues[1], queues[0]
		queue, raw, ok, err := s.o.Queue.BlockingPop(ctx, popWait, queues...)
		if err != nil || !ok {
			<-sem
			if err != nil && ctx.Err() == nil {
				select { // the store is not answering: the breaker and the heartbeat say so; this waits and asks again
				case <-time.After(popWait):
				case <-ctx.Done():
				}
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			s.serve(ctx, raw, queue == s.o.Store.keys.organizationLoadQueue())
		}()
	}
}

// serve loads the counters of one request; org is true for a request of the queue of organizations, whose limits
// are the organization's (level platform: Install puts the owner in the index of organizations).
func (s *LoadServer) serve(ctx context.Context, raw string, org bool) {
	req, err := decodeLoadRequest([]byte(raw))
	if err != nil {
		s.drop("malformed")
		return
	}
	if s.o.Store.serverNow().After(time.UnixMilli(req.Deadline)) {
		s.drop("expired")
		return
	}
	t, err := tenant.ParseID(req.Tenant)
	if err != nil {
		s.drop("malformed")
		return
	}
	ls := make([]Limit, len(req.Counters))
	for i, c := range req.Counters {
		k, err := parseCounterID(c.ID)
		if err != nil {
			s.drop("malformed")
			return
		}
		ls[i] = Limit{Tenant: t, Subject: k.kind, ID: k.id, ProviderID: k.provider, ModelID: k.model, Metric: k.metric, Currency: k.currency,
			Period: Period{Start: time.Unix(k.periodStart, 0).UTC(), End: time.Unix(c.PeriodEnd, 0).UTC()}}
		if org {
			ls[i].Level = LevelPlatform
		}
	}
	s.o.Store.forgetLoaded(ls) // ask the store, not this worker's memory of what it installed
	result := "loaded"
	if err := s.o.Reconciler.Ensure(ctx, t, ls); err != nil && ctx.Err() == nil {
		result = "error"
	}
	if s.o.Observe != nil && ctx.Err() == nil {
		s.o.Observe(result)
	}
}

// drop counts a request that was not served and writes one line a minute for each reason.
func (s *LoadServer) drop(reason string) {
	if s.o.Observe != nil {
		s.o.Observe(reason)
	}
	now := s.o.Now()
	s.mu.Lock()
	last, seen := s.logged[reason]
	write := !seen || now.Sub(last) >= time.Minute
	if write {
		s.logged[reason] = now
	}
	s.mu.Unlock()
	if write {
		s.o.Logger.Warn("counter load request dropped", "reason", reason)
	}
}
