package limits

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

const (
	defaultHorizon  = 12*time.Minute + 30*time.Second
	defaultInterval = 5 * time.Minute
	rebaseEvery     = time.Hour
	ensureTimeout   = 5 * time.Second
	foldAttempts    = 4 // reads of the pieces before a fold that keeps meeting new counters gives up until the next tick
	loadAttempts    = 4 // reads of the ledger before a load whose cut keeps being passed by folds gives up (the request retries)
)

var errFoldRaced = errors.New("limits: counters kept appearing inside the pieces of the fold")

// errCutMoved is the answer of an Install whose cut is behind the tenant's cut in the store (another instance
// folded since the cut was read, or the instance chose one of its own): nothing was installed, and the load reads
// the ledger again up to the cut in force.
var errCutMoved = errors.New("limits: the tenant's cut moved past the cut of the load")

// ReconcilerOptions configure a Reconciler.
type ReconcilerOptions struct {
	Store  PeriodStore
	Ledger Ledger
	// Pending returns the start time of the oldest usage record handed to the ledger writer and
	// not yet committed; false when there is none.
	Pending func() (time.Time, bool)
	// MinSafe returns the earliest safe point of the other instances that share the store; false when
	// there is none (or the store is not shared). The cut never passes it (sprint 8.1, section 5.9).
	MinSafe  func() (time.Time, bool)
	Horizon  time.Duration
	Interval time.Duration
	Logger   *slog.Logger
	Now      func() time.Time
}

// Reconciler loads period counters from the ledger and folds them into it.
type Reconciler struct {
	o ReconcilerOptions

	locks sync.Map // tenant.ID -> chan struct{}: the mutex of a tenant, which waiting can give up

	mu      sync.Mutex
	rebased map[tenant.ID]time.Time // the last rebase of a tenant; the load counts as the first

	ok, failed   atomic.Int64
	lastDuration atomic.Int64 // nanoseconds of the last Tick
	lastCut      atomic.Int64 // unix nanoseconds of the last cut reached; 0 before the first
}

// ReconcilerStats is a snapshot of the runs of a Reconciler: one run for each tenant reconciled in a pass.
type ReconcilerStats struct {
	OK, Failed   int64
	LastDuration time.Duration // of the last pass
	LastCut      time.Time     // the latest cut a pass reached; zero before the first
}

// Stats returns the counters.
func (r *Reconciler) Stats() ReconcilerStats {
	st := ReconcilerStats{OK: r.ok.Load(), Failed: r.failed.Load(), LastDuration: time.Duration(r.lastDuration.Load())}
	if n := r.lastCut.Load(); n != 0 {
		st.LastCut = time.Unix(0, n).UTC()
	}
	return st
}

// NewReconciler returns a Reconciler.
func NewReconciler(o ReconcilerOptions) (*Reconciler, error) {
	if o.Store == nil || o.Ledger == nil {
		return nil, errors.New("limits: the reconciler needs a store and a ledger")
	}
	if o.Horizon <= 0 {
		o.Horizon = defaultHorizon
	}
	if o.Interval <= 0 {
		o.Interval = defaultInterval
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Reconciler{o: o, rebased: map[tenant.ID]time.Time{}}, nil
}

// lock takes the mutex of a tenant; waiting gives up with ctx. A channel that forget removed
// while it was being taken is an orphan: the lock is given back and taken again on the current one.
func (r *Reconciler) lock(ctx context.Context, t tenant.ID) (unlock func(), err error) {
	for {
		v, _ := r.locks.LoadOrStore(t, make(chan struct{}, 1))
		ch := v.(chan struct{})
		select {
		case ch <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if cur, ok := r.locks.Load(t); ok && cur.(chan struct{}) == ch {
			return func() { <-ch }, nil
		}
		<-ch
	}
}

// cut is the cut at now: now minus the horizon or the start of the oldest record not yet
// committed, whichever is earlier, to the minute.
func (r *Reconciler) cut(now time.Time) time.Time {
	c := now.Add(-r.o.Horizon)
	if r.o.Pending != nil {
		if p, ok := r.o.Pending(); ok && p.Before(c) {
			c = p
		}
	}
	if r.o.MinSafe != nil {
		if p, ok := r.o.MinSafe(); ok && p.Before(c) {
			c = p
		}
	}
	return c.Truncate(time.Minute)
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// Ensure makes sure the period counters of ls are loaded. When there is nothing to load it
// takes no lock of its own.
func (r *Reconciler) Ensure(ctx context.Context, t tenant.ID, ls []Limit) error {
	needs, err := r.o.Store.NeedsLoad(ctx, ls)
	if err != nil {
		return err
	}
	if len(needs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, ensureTimeout)
	defer cancel()
	unlock, err := r.lock(ctx, t)
	if err != nil {
		return err
	}
	defer unlock()
	for attempt := 0; ; attempt++ {
		err := r.load(ctx, t, ls)
		if !errors.Is(err, errCutMoved) || attempt+1 >= loadAttempts {
			return err
		}
	}
}

// load reads the ledger for the period counters of ls that need it, up to the tenant's cut, and installs them
// with that cut; errCutMoved when the store's cut of the tenant passed it meanwhile (nothing was installed).
func (r *Reconciler) load(ctx context.Context, t tenant.ID, ls []Limit) error {
	missing, err := r.o.Store.NeedsLoad(ctx, ls)
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	now := r.o.Now()
	cut, has, err := r.o.Store.Cut(ctx, t)
	if err != nil {
		return err
	}
	if !has {
		cut = r.cut(now)
	}
	var loads []PeriodLoad
next:
	for _, l := range missing {
		for i := range loads {
			if samePeriod(loads[i].Period, l.Period) {
				loads[i].Limits = append(loads[i].Limits, l)
				continue next
			}
		}
		loads = append(loads, PeriodLoad{Period: l.Period, Limits: []Limit{l}})
	}
	for i := range loads {
		rows, err := r.o.Ledger.Usage(ctx, t, loads[i].Period.Start, cut, earlier(now, loads[i].Period.End))
		if err != nil {
			return err
		}
		loads[i].Rows = rows
	}
	// Nothing was changed until every query succeeded; the cut and the counters appear together.
	if err := r.o.Store.Install(ctx, t, cut, loads); err != nil {
		return err
	}
	r.mu.Lock()
	if _, ok := r.rebased[t]; !ok {
		r.rebased[t] = now
	}
	r.mu.Unlock()
	return nil
}

// foldLeaser is a store whose fold lease the reconciler takes before it reads the ledger (the shared store).
type foldLeaser interface {
	leaseFold(ctx context.Context, t tenant.ID) (release func(), proceed bool, err error)
}

// Run folds and rebases every Interval until ctx is done.
func (r *Reconciler) Run(ctx context.Context) {
	tk := time.NewTicker(r.o.Interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			r.Tick(ctx)
		}
	}
}

// Tick is one pass of Run, for tests.
func (r *Reconciler) Tick(ctx context.Context) {
	began := r.o.Now()
	defer func() { r.lastDuration.Store(int64(r.o.Now().Sub(began))) }()
	if b, ok := r.o.Store.(beater); ok {
		// The members' safe points are those of the last heartbeat: refresh them, so that the cut of this pass
		// is not held back by a member that has since moved on (a failure leaves the last ones, which are older).
		if err := b.Beat(ctx); err != nil && ctx.Err() == nil {
			r.o.Logger.Warn("limit reconciliation could not refresh the members", slog.String("error_class", errorClass(err)))
		}
	}
	tenants, err := r.o.Store.PeriodTenants(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.failed.Add(1)
			r.o.Logger.Warn("limit reconciliation failed", slog.String("error_class", errorClass(err)))
		}
		return
	}
	r.forget(tenants)
	for _, t := range tenants {
		if ctx.Err() != nil {
			return
		}
		err := r.reconcile(ctx, t)
		switch {
		case err == nil:
			r.ok.Add(1)
			if cut, ok, err := r.o.Store.Cut(ctx, t); err == nil && ok && cut.UnixNano() > r.lastCut.Load() {
				r.lastCut.Store(cut.UnixNano())
			}
		case ctx.Err() == nil:
			r.failed.Add(1)
			r.o.Logger.Warn("limit reconciliation failed", slog.String("error_class", errorClass(err)))
		}
	}
}

// forget drops the lock and the last rebase of every tenant the store no longer follows; a
// lock somebody holds stays.
func (r *Reconciler) forget(live []tenant.ID) {
	keep := make(map[tenant.ID]struct{}, len(live))
	for _, t := range live {
		keep[t] = struct{}{}
	}
	r.locks.Range(func(k, v any) bool {
		if _, ok := keep[k.(tenant.ID)]; ok {
			return true
		}
		// Delete only while holding the lock, so nobody holds the channel being removed.
		ch := v.(chan struct{})
		select {
		case ch <- struct{}{}:
			r.locks.CompareAndDelete(k, v)
			<-ch
		default:
		}
		return true
	})
	r.mu.Lock()
	for t := range r.rebased {
		if _, ok := keep[t]; !ok {
			delete(r.rebased, t)
		}
	}
	r.mu.Unlock()
}

// reconcile folds the tenant to the new cut and rebases it when an hour has passed; every query
// comes before the first change, so a failure leaves the tenant as it was.
func (r *Reconciler) reconcile(ctx context.Context, t tenant.ID) error {
	unlock, err := r.lock(ctx, t)
	if err != nil {
		return err
	}
	defer unlock()
	if l, ok := r.o.Store.(foldLeaser); ok {
		release, proceed, err := l.leaseFold(ctx, t)
		if err != nil || !proceed {
			return err // held by another worker: it folds this interval; or the tenant has no state
		}
		defer release()
	}
	cut, ok, err := r.o.Store.Cut(ctx, t)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	now := r.o.Now()
	if next := r.cut(now); next.After(cut) {
		// Pieces are cut at every start and end of a period the store holds for the tenant, so that a
		// piece lies inside every counter it is added to, whatever zones the tenant had (sprint 5.3).
		// A counter created while the ledger is read (by a Reserve) can have a boundary inside a piece:
		// Fold then refuses, atomically, and the pieces are read again with that boundary.
		folded := false
		for attempt := 0; attempt < foldAttempts && !folded; attempt++ {
			var pieces []Piece
			start, points, err := r.cutPoints(ctx, t, cut, next)
			if err != nil {
				return err
			}
			for from := start; from.Before(next); {
				to := next
				if len(points) > 0 {
					to, points = points[0], points[1:]
				}
				rows, err := r.o.Ledger.Usage(ctx, t, from, to, to)
				if err != nil {
					return err
				}
				pieces = append(pieces, Piece{From: from, To: to, Rows: rows})
				from = to
			}
			folded, err = r.o.Store.Fold(ctx, t, pieces, next)
			if err != nil {
				return err
			}
			if !folded {
				// Another instance may have moved the cut since it was read: the pieces start where it is now.
				c, ok, err := r.o.Store.Cut(ctx, t)
				if err != nil {
					return err
				}
				if ok && c.After(cut) {
					cut = c
				}
			}
		}
		if !folded {
			return errFoldRaced
		}
		// The cut the store holds now: next when this instance folded, or when another did, whatever that one
		// reached (an instance that did not get the lease folded nothing). A rebase reads the ledger up to it.
		c, ok, err := r.o.Store.Cut(ctx, t)
		if err != nil {
			return err
		}
		cut = next
		if ok {
			cut = c
		}
	}
	r.mu.Lock()
	last, seen := r.rebased[t]
	if !seen {
		r.rebased[t] = now
		last = now
	}
	r.mu.Unlock()
	if now.Sub(last) < rebaseEvery {
		return nil
	}
	// A period that ended before the cut is read up to its end, not up to the cut.
	periods, err := r.o.Store.Periods(ctx, t)
	if err != nil {
		return err
	}
	for _, p := range periods {
		end := earlier(cut, p.End)
		if !end.After(p.Start) {
			continue
		}
		rows, err := r.o.Ledger.Usage(ctx, t, p.Start, end, end)
		if err != nil {
			return err
		}
		if err := r.o.Store.Rebase(ctx, t, p, rows); err != nil {
			return err
		}
	}
	r.mu.Lock()
	r.rebased[t] = now
	r.mu.Unlock()
	return nil
}

// cutPoints returns where the pieces start and the points they are cut at. They start at from, the tenant's
// cut, or at the cut of a counter behind it (one created at the cut in force while another instance folded
// the tenant: it is brought forward from its own cut). The points are, ascending and without duplicates, the
// starts and ends of the periods the store holds for t, the cuts of its counters that differ from the
// tenant's, and the tenant's cut itself when the pieces start before it, that lie strictly inside (start, to).
func (r *Reconciler) cutPoints(ctx context.Context, t tenant.ID, from, to time.Time) (time.Time, []time.Time, error) {
	periods, err := r.o.Store.Periods(ctx, t)
	if err != nil {
		return time.Time{}, nil, err
	}
	cuts, err := r.o.Store.CutPoints(ctx, t)
	if err != nil {
		return time.Time{}, nil, err
	}
	start := from
	for _, x := range cuts {
		start = earlier(start, x)
	}
	var pts []time.Time
	if start.Before(from) && from.Before(to) {
		pts = append(pts, from) // the counters at the tenant's cut take the pieces from there on
	}
	for _, p := range periods {
		for _, x := range [2]time.Time{p.Start, p.End} {
			if x.After(start) && x.Before(to) {
				pts = append(pts, x)
			}
		}
	}
	for _, x := range cuts {
		if x.After(start) && x.Before(to) {
			pts = append(pts, x)
		}
	}
	slices.SortFunc(pts, func(a, b time.Time) int { return a.Compare(b) })
	return start, slices.CompactFunc(pts, func(a, b time.Time) bool { return a.Equal(b) }), nil
}

// errorClass names the kind of an error without its text.
func errorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case store.IsUnavailable(err), storeFailure(err):
		return "unavailable"
	case store.SQLState(err) != "":
		return "database"
	default:
		return "other"
	}
}
