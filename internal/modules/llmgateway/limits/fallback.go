package limits

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Ensurer makes sure the period counters of limits are loaded from the ledger (the Reconciler).
type Ensurer interface {
	Ensure(ctx context.Context, t tenant.ID, ls []Limit) error
}

// FallbackOptions configure a Fallback.
type FallbackOptions struct {
	Shared  *Shared
	Logger  *slog.Logger
	Now     func() time.Time
	Events  EventSink
	Horizon time.Duration
	// Allow is limits.on_store_failure: allow. With it a request is served from this instance's own
	// counters while the shared store is unreachable; without it the request is refused.
	Allow bool
	// Reconciler loads the period counters from the ledger into the shared store: Ensure goes through it while
	// the store is reachable. Nil: Ensure has nothing to load.
	Reconciler Ensurer
}

// The bounds of sprint 8.1, section 5.12.
const (
	maxLastCounted = 100_000 // period counters whose last shared value an instance keeps
	maxDeferred    = 10_000  // settles and releases kept for the recovery
	localPrefix    = "L#"    // the ID of a reservation taken from this instance's own counters
)

// Fallback wraps a Shared and, when the store is unreachable and the policy allows, a Memory created when the
// first call fails (sprint 8.1, section 5.12). A reservation settles in the store that took it; a settle or
// release the shared store could not be told of is kept and sent at recovery; nothing counted locally is ever
// written to the shared store.
type Fallback struct {
	o   FallbackOptions
	sh  *Shared
	log *slog.Logger
	now func() time.Time

	mu          sync.Mutex
	local       *Memory                      // this instance's own counters while the store is down; nil otherwise
	last        map[counterKey]*list.Element // the last value read from the shared store for a period counter
	lru         *list.List                   // of *lastValue, most recently used first
	queue       *list.List                   // of deferred, in the order they were deferred
	dropped     int64                        // deferred calls dropped since the last recovery
	expiredBase int64                        // reservations of the local counters that expired, before the ones now held
	draining    atomic.Bool                  // a drain is running
	waiting     atomic.Int64                 // the length of queue, for the cheap check of kick

	sent, droppedTotal atomic.Int64
}

var _ PeriodStore = (*Fallback)(nil)

type lastValue struct {
	key     counterKey
	limit   Limit
	counted Amount
}

// deferred is the end of a reservation of the shared store that could not be sent: kept until the reservation
// expires, sent in order when the store is back.
type deferred struct {
	res    Reservation
	mode   string // "s" settle, "r" release
	actual Amounts
}

// NewFallback returns a Fallback.
func NewFallback(o FallbackOptions) (*Fallback, error) {
	switch {
	case o.Shared == nil:
		return nil, errors.New("limits: the fallback store needs a shared store")
	case o.Logger == nil:
		return nil, errors.New("limits: the fallback store needs a logger")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	// The warnings of the deferred settles go through the log of the shared store they are about.
	f := &Fallback{o: o, sh: o.Shared, log: o.Shared.o.Logger, now: o.Now,
		last: map[counterKey]*list.Element{}, lru: list.New(), queue: list.New()}
	o.Shared.onMode(f.modeChanged)
	o.Shared.onHealthy(f.kick)
	o.Shared.deferredLen = func() int { return int(f.waiting.Load()) }
	return f, nil
}

// told counts a deferred settle that was sent or dropped for the metrics.
func (f *Fallback) told(result string) {
	if f.sh.o.Observer != nil {
		f.sh.o.Observer.StoreDeferred(result)
	}
}

// skewNotReady is the clock skew at which the instance is not ready although the store is reachable: half the
// margin of the horizon, so that a request is not counted in the wrong minute (sprint 8.1, section 5.6).
const skewNotReady = time.Minute

// Ready is the readiness check "counter-store" (sprint 8.1, section 5.13): it fails while the store is
// unreachable and the policy is to refuse, so that a load balancer moves traffic to an instance that still
// reaches it, and, in both behaviours, at a clock skew of 60 s or more: one the last heartbeat that decided it
// (Beat) found beyond 60 s whatever the true skew within half its round trip.
func (f *Fallback) Ready(context.Context) error {
	if !f.o.Allow && !f.sh.br.allow() {
		return errors.New("the counter store is unreachable")
	}
	if f.sh.skewFar.Load() {
		return errors.New("the clock differs from the counter store's by a minute or more")
	}
	return nil
}

// Run sweeps the expired reservations of this instance's own counters every second until ctx is done; the
// shared store is swept by Shared.Run, under its lease.
func (f *Fallback) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.sweepLocal(f.now())
		}
	}
}

// sweepLocal sweeps the local counters, when there are any, and drops them once nothing is left of them.
func (f *Fallback) sweepLocal(now time.Time) int {
	f.mu.Lock()
	m := f.local
	f.mu.Unlock()
	if m == nil {
		return 0
	}
	n := m.Sweep(now)
	f.maybeDropLocal()
	return n
}

// SetReconciler gives the Fallback the reconciler that loads period counters into the shared store.
func (f *Fallback) SetReconciler(e Ensurer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.o.Reconciler = e
}

// Degraded reports whether requests are being served from this instance's own counters: the shared store is
// unreachable and the policy allows it. An admission in this state is unverified.
func (f *Fallback) Degraded() bool { return f.o.Allow && !f.sh.br.allow() }

// FallbackStats is a snapshot of a Fallback.
type FallbackStats struct {
	Degraded      bool
	Deferred      int   // settles and releases waiting for the store
	DeferredSent  int64 // sent at recovery
	DeferredLost  int64 // dropped: the queue was full, or the reservation had expired
	LocalHeld     int   // reservations taken from the instance's own counters and not ended
	LocalCounters int   // counters of the instance's own, held while the store is unreachable
	LocalExpired  int64 // reservations of the instance's own counters that expired
}

// Stats returns the counters.
func (f *Fallback) Stats() FallbackStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := FallbackStats{Degraded: f.Degraded(), Deferred: f.queue.Len(), DeferredSent: f.sent.Load(), DeferredLost: f.droppedTotal.Load(), LocalExpired: f.expiredBase}
	if f.local != nil {
		st.LocalHeld, st.LocalCounters, st.LocalExpired = f.local.Outstanding(), f.local.Counters(), st.LocalExpired+f.local.Stats().Expired
	}
	return st
}

func (f *Fallback) unavailable(err error) error {
	return fmt.Errorf("limits: %w (%s)", ErrStoreUnavailable, sharedClass(err))
}

// Reserve takes the request's amounts from the shared store, or from this instance's own counters.
func (f *Fallback) Reserve(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	if len(r.Limits) == 0 {
		return f.sh.Reserve(ctx, r) // takes nothing and never calls the store
	}
	if f.sh.br.allow() {
		res, ref, counted, err := f.sh.reserve(ctx, r)
		switch {
		case err == nil:
			f.remember(r.Limits, counted)
			f.maybeDropLocal()
			f.kick()
			if ref != nil {
				return Reservation{}, ref, nil
			}
			return res, nil, nil
		case !storeFailure(err):
			return Reservation{}, nil, err
		}
		if errors.Is(err, context.DeadlineExceeded) && res.ID != "" && ctx.Err() == nil {
			f.enqueue(res, "r", Amounts{}) // the answer was lost: the store may hold the reservation
		}
		if !f.o.Allow {
			return Reservation{}, nil, f.unavailable(err)
		}
		return f.reserveLocal(ctx, r)
	}
	if !f.o.Allow {
		return Reservation{}, nil, f.unavailable(ErrStoreUnavailable)
	}
	return f.reserveLocal(ctx, r)
}

// reserveLocal takes the request from this instance's own counters.
func (f *Fallback) reserveLocal(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	m := f.localMemory()
	if err := f.seedLocal(m, r.Limits); err != nil {
		return Reservation{}, nil, err
	}
	res, ref, err := m.Reserve(ctx, r)
	if err != nil || ref != nil {
		return Reservation{}, ref, err
	}
	res.ID = localPrefix + res.ID
	res.Degraded = true
	return res, nil, nil
}

// localMemory is the Memory of this instance's own counters, created when first needed.
func (f *Fallback) localMemory() *Memory {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.local == nil {
		m, err := NewMemory(MemoryOptions{Logger: f.o.Logger, Now: f.now, Events: f.o.Events, Horizon: f.o.Horizon})
		if err != nil { // only a missing logger: Fallback has one
			panic(err)
		}
		f.local = m
	}
	return f.local
}

// seedLocal gives the local counters what this instance last read from the shared store for each period
// counter of ls that it does not hold yet. A period limit for which it has no value cannot be verified: the
// answer is ErrNotLoaded, which the resolver's existing path turns into a request without that limit. The cut
// is the earliest instant: the local counters are never folded, so what lies before the outage is already in
// the value read.
func (f *Fallback) seedLocal(m *Memory, ls []Limit) error {
	var seeds []Seed
	missing := false
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		if _, ok := m.Counted(l); ok {
			continue
		}
		v := f.lastOf(keyOf(l))
		if v == nil {
			missing = true
			continue
		}
		seeds = append(seeds, Seed{Limit: l, Counted: v.counted})
	}
	if len(seeds) > 0 {
		m.Seed(ls[0].Tenant, time.Unix(0, 0).UTC(), seeds)
	}
	if missing {
		return ErrNotLoaded
	}
	return nil
}

// lastOf returns the last value read for a counter, and marks it as used.
func (f *Fallback) lastOf(k counterKey) *lastValue {
	f.mu.Lock()
	defer f.mu.Unlock()
	el, ok := f.last[k]
	if !ok {
		return nil
	}
	f.lru.MoveToFront(el)
	v := *el.Value.(*lastValue)
	return &v
}

// remember keeps what each period counter counted in the answer of a reserve.
func (f *Fallback) remember(ls []Limit, counted []amt) {
	if len(counted) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	j := 0
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		if j >= len(counted) {
			return
		}
		a := Amount{N: counted[j].n, Cost: counted[j].c}
		j++
		k := keyOf(l)
		if el, ok := f.last[k]; ok {
			v := el.Value.(*lastValue)
			v.limit, v.counted = l, a
			f.lru.MoveToFront(el)
			continue
		}
		f.last[k] = f.lru.PushFront(&lastValue{key: k, limit: l, counted: a})
		if f.lru.Len() > maxLastCounted {
			old := f.lru.Back()
			f.lru.Remove(old)
			delete(f.last, old.Value.(*lastValue).key)
		}
	}
}

// Settle settles in the store that took the reservation. A settle the shared store cannot be told of is kept
// for the recovery: it is not lost and it is not an error.
func (f *Fallback) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	if id, ok := strings.CutPrefix(res.ID, localPrefix); ok {
		res.ID = id
		return f.endLocal(func(m *Memory) error { return m.Settle(ctx, res, actual) })
	}
	actual.Tokens = max(actual.Tokens, 0)
	err := f.sh.Settle(ctx, res, actual)
	if storeFailure(err) && ctx.Err() == nil {
		f.enqueue(res, "s", actual)
		return nil
	}
	if err == nil {
		f.kick()
	}
	return err
}

// Release releases in the store that took the reservation, as Settle does.
func (f *Fallback) Release(ctx context.Context, res Reservation) error {
	if id, ok := strings.CutPrefix(res.ID, localPrefix); ok {
		res.ID = id
		return f.endLocal(func(m *Memory) error { return m.Release(ctx, res) })
	}
	err := f.sh.Release(ctx, res)
	if storeFailure(err) && ctx.Err() == nil {
		f.enqueue(res, "r", Amounts{})
		return nil
	}
	if err == nil {
		f.kick()
	}
	return err
}

// endLocal ends a reservation of the local counters and drops them when nothing is left of them.
func (f *Fallback) endLocal(end func(*Memory) error) error {
	f.mu.Lock()
	m := f.local
	f.mu.Unlock()
	if m == nil {
		return ErrNotOutstanding
	}
	err := end(m)
	f.maybeDropLocal()
	return err
}

// maybeDropLocal drops the local counters once the store is reachable again and no reservation of theirs is
// outstanding: what they counted is in the ledger, and nothing is pushed to the shared store.
func (f *Fallback) maybeDropLocal() {
	if !f.sh.br.allow() {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.local != nil && f.local.Outstanding() == 0 {
		f.expiredBase += f.local.Stats().Expired
		f.local = nil
	}
}

// enqueue keeps the end of a reservation until the store is back, at most maxDeferred of them, each until its
// reservation expires.
func (f *Fallback) enqueue(res Reservation, mode string, actual Amounts) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.queue.Len() >= maxDeferred {
		f.dropped++
		f.droppedTotal.Add(1)
		f.told("dropped")
		return
	}
	f.queue.PushBack(deferred{res: res, mode: mode, actual: actual})
	f.waiting.Store(int64(f.queue.Len()))
}

// modeChanged is told by the breaker; at recovery it sends what was deferred.
func (f *Fallback) modeChanged(open bool, _ time.Duration) {
	if !open {
		f.kick()
	}
}

// kick starts the sending of what was deferred, unless it is running or nothing waits. The shared store calls it
// at recovery and after every heartbeat that succeeded, and the Fallback after every call that did: a blip too
// short to open the breaker leaves a settle deferred all the same.
func (f *Fallback) kick() {
	if f.waiting.Load() > 0 && f.draining.CompareAndSwap(false, true) {
		go f.drain()
	}
}

// drain sends the deferred settles and releases in the order they were deferred. "Not outstanding" is the
// store having ended it already: it is ignored. A call that fails again stops the drain: the rest waits for the
// next recovery. Once the queue is empty the number dropped is warned about, once.
func (f *Fallback) drain() {
	defer f.draining.Store(false)
	for {
		f.mu.Lock()
		el := f.queue.Front()
		if el == nil {
			n := f.dropped
			f.dropped = 0
			f.waiting.Store(0)
			f.mu.Unlock()
			if n > 0 {
				f.log.Warn("limit settles dropped", "count", n)
			}
			return
		}
		d := f.queue.Remove(el).(deferred)
		f.waiting.Store(int64(f.queue.Len()))
		f.mu.Unlock()
		if !f.now().Before(d.res.Expires) {
			f.mu.Lock()
			f.dropped++
			f.droppedTotal.Add(1)
			f.told("dropped")
			f.mu.Unlock()
			continue
		}
		err := f.sh.finish(context.Background(), d.mode, d.res, d.actual)
		switch {
		case err == nil || errors.Is(err, ErrNotOutstanding):
			f.sent.Add(1)
			f.told("sent")
		case storeFailure(err):
			f.mu.Lock()
			f.queue.PushFront(d)
			f.waiting.Store(int64(f.queue.Len()))
			f.mu.Unlock()
			return
		default:
			f.log.Warn("limit settle could not be sent", "error_class", sharedClass(err))
			f.mu.Lock()
			f.dropped++
			f.droppedTotal.Add(1)
			f.told("dropped")
			f.mu.Unlock()
		}
	}
}

// Missing returns the period limits of ls this instance cannot serve: those the shared store said were not
// loaded, or, while it counts alone, those it holds no value for. They are admitted without being verified
// (sprint 8.1, section 5.12).
func (f *Fallback) Missing(ls []Limit) []Limit {
	if f.sh.br.allow() {
		return f.sh.Missing(ls)
	}
	f.mu.Lock()
	m := f.local
	f.mu.Unlock()
	var out []Limit
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		if m != nil {
			if _, ok := m.Counted(l); ok {
				continue
			}
		}
		f.mu.Lock()
		_, known := f.last[keyOf(l)]
		f.mu.Unlock()
		if !known {
			out = append(out, l)
		}
	}
	return out
}

// Ensure makes sure the period counters of ls are loaded: through the reconciler while the store is reachable;
// while it is not, a request is refused (without allow) at once, or served from what this instance last read,
// and ErrNotLoaded says which limits it has no value for.
func (f *Fallback) Ensure(ctx context.Context, t tenant.ID, ls []Limit) error {
	if f.sh.br.allow() {
		f.mu.Lock()
		e := f.o.Reconciler
		f.mu.Unlock()
		if e == nil {
			return nil
		}
		return e.Ensure(ctx, t, ls)
	}
	if !f.o.Allow {
		return f.unavailable(ErrStoreUnavailable)
	}
	return f.seedLocal(f.localMemory(), ls)
}

// The rest of PeriodStore is the shared store's: the reconciler works on it directly, and a call that cannot
// reach it fails at once while the breaker is open.

// Cut returns the tenant's cut.
func (f *Fallback) Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error) {
	return f.sh.Cut(ctx, t)
}

// NeedsLoad returns the period limits of ls whose counters must be loaded.
func (f *Fallback) NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error) {
	return f.sh.NeedsLoad(ctx, ls)
}

// Install gives the tenant its cut and creates the counters of every load.
func (f *Fallback) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	return f.sh.Install(ctx, t, cut, loads)
}

// Fold adds the pieces to the counters of t and moves the cut.
func (f *Fallback) Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	return f.sh.Fold(ctx, t, pieces, cut)
}

// Rebase replaces the base of the counters of t with period p by the sum of rows.
func (f *Fallback) Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error {
	return f.sh.Rebase(ctx, t, p, rows)
}

// leaseFold takes the fold lease of the tenant before the reconciler reads the ledger: the shared store's.
func (f *Fallback) leaseFold(ctx context.Context, t tenant.ID) (func(), bool, error) {
	return f.sh.leaseFold(ctx, t)
}

// PeriodTenants returns the tenants of the index of tenants to fold.
func (f *Fallback) PeriodTenants(ctx context.Context) ([]tenant.ID, error) {
	return f.sh.PeriodTenants(ctx)
}

// Periods returns the distinct periods of the period counters of t.
func (f *Fallback) Periods(ctx context.Context, t tenant.ID) ([]Period, error) {
	return f.sh.Periods(ctx, t)
}

// CutPoints returns the cuts of the counters of t that differ from the tenant's.
func (f *Fallback) CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error) {
	return f.sh.CutPoints(ctx, t)
}

// Counted returns what the period counter of l counts.
func (f *Fallback) Counted(ctx context.Context, l Limit) (Amount, bool, error) {
	return f.sh.Counted(ctx, l)
}

// Outstanding returns the number of reservations the shared store holds.
func (f *Fallback) Outstanding(ctx context.Context) (int, error) { return f.sh.Outstanding(ctx) }

// Sweep releases the expired reservations of the shared store and of this instance's own counters.
func (f *Fallback) Sweep(ctx context.Context, now time.Time) (int, error) {
	n := f.sweepLocal(now)
	k, err := f.sh.Sweep(ctx, now)
	if errors.Is(err, ErrStoreUnavailable) {
		err = nil
	}
	return n + k, err
}
