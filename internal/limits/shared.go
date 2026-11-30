package limits

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
)

// errSharedNotImplemented is what the scaffolding of the shared store returns (sprint 8.1).
var errSharedNotImplemented = errors.New("limits: the shared store is not implemented")

// SharedOptions configure a Shared.
type SharedOptions struct {
	Conn     Scripter // required
	Prefix   string   // "pandokos:1"
	Instance string   // the process's service.instance.id
	Logger   *slog.Logger
	Events   EventSink
	Horizon  time.Duration
	// Timeout is the wait of reserve, settle and release; background calls get max(1 s, 10 x Timeout).
	Timeout time.Duration
	// Info is the version and the settings fingerprint, published with the heartbeat.
	Info string
	// Pending returns the start of the ledger writer's oldest pending record.
	Pending func() (time.Time, bool)
}

// Shared is the counter store over a Valkey that every instance of an installation shares: the same
// decisions as Memory for all of them (sprint 8.1, section 5.8).
type Shared struct {
	o       SharedOptions
	keys    keyspace
	scripts map[string]Script
	br      *breaker //nolint:unused // scaffolding: used by the failing store of sprint 8.1, part C6
	seq     atomic.Uint64

	// now is the instance's clock (the safe point, the heartbeat's skew); time.Now when nil.
	now func() time.Time
	// serverClock overrides the server's clock: when set, ARGV[1] of every script carries its value in
	// milliseconds. Set from _test.go files of package limits only (T-R105); nil in production.
	serverClock func() time.Time

	expired   atomic.Int64
	changes   atomic.Int64 // generation changes seen
	members   atomic.Int64 // live members at the last heartbeat
	skew      atomic.Int64 // the instance's clock minus the server's, in ns, at the last heartbeat
	heartbeat atomic.Int32 // 0 before the first heartbeat, 1 when the last succeeded, 2 when it failed

	mu         sync.Mutex
	gen        string                  // the generation the last heartbeat saw; "" before the first
	minSafe    time.Time               // the earliest safe point of the other members, from the last heartbeat
	digests    int                     // how many different settings digests the members publish
	missing    map[counterKey]struct{} // period counters the store said were not loaded
	loaded     map[counterKey]struct{} // period counters this instance knows the store holds, in this generation
	offered    map[offerKey]struct{}   // the events this instance offered: not offered again
	touched    map[tenant.ID]time.Time // tenants a period limit was reserved for: those this instance folds
	noState    map[tenant.ID]struct{}  // tenants the last reserve found without a state: Cut says so without asking
	skewWarned time.Time               // the last warning about the clock
}

var _ PeriodStore = (*Shared)(nil)

// SharedStats is a snapshot of the calls of a Shared: calls and durations by operation, members, clock
// skew, generation changes, expired reservations.
type SharedStats struct {
	Members           int
	ClockSkew         time.Duration
	GenerationChanges int64
	Expired           int64
}

// errBeforeCut is the answer to a request that started before the cut of its tenant: a valid answer of the
// store that changed nothing, not a failure of the store.
var errBeforeCut = errors.New("limits: the request started before the cut of its tenant")

// maxMissing bounds the memory of the counters the store said were not loaded: past it the memory is
// forgotten, and the next request that needs a counter learns it again.
const maxMissing = 4096

// NewShared returns a Shared.
func NewShared(o SharedOptions) (*Shared, error) {
	switch {
	case o.Conn == nil:
		return nil, errors.New("limits: the shared store needs a connection")
	case o.Logger == nil:
		return nil, errors.New("limits: the shared store needs a logger")
	case o.Prefix == "":
		return nil, errors.New("limits: the shared store needs a key prefix")
	case o.Instance == "":
		return nil, errors.New("limits: the shared store needs an instance ID")
	}
	if o.Horizon <= 0 {
		o.Horizon = 12*time.Minute + 30*time.Second
	}
	if o.Timeout <= 0 {
		o.Timeout = 100 * time.Millisecond
	}
	s := &Shared{o: o, keys: keyspace{prefix: o.Prefix}, scripts: map[string]Script{}, missing: map[counterKey]struct{}{},
		loaded: map[counterKey]struct{}{}, offered: map[offerKey]struct{}{}, touched: map[tenant.ID]time.Time{}, noState: map[tenant.ID]struct{}{}}
	for _, name := range ScriptNames() {
		body, ok := ScriptSource(name)
		if !ok {
			return nil, fmt.Errorf("limits: the script %s is not embedded", name)
		}
		s.scripts[name] = Script{Name: name, Body: body}
	}
	s.br = newBreaker(s.clock, nil)
	return s, nil
}

// clock is the instance's clock.
func (s *Shared) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// clockArg is ARGV[1] of every script: the server's clock override in milliseconds, empty in production.
func (s *Shared) clockArg() string {
	if s.serverClock != nil {
		return strconv.FormatInt(s.serverClock().UnixMilli(), 10)
	}
	return ""
}

// run sends the named script, within the timeout of a request. An error reply of the script (a violated
// contract) and a failure of the connection are returned as they are, wrapped with the script's name; no call
// is ever repeated here.
func (s *Shared) run(ctx context.Context, name string, keys, args []string) (Reply, error) {
	return s.runWithin(ctx, s.o.Timeout, name, keys, args)
}

// runWithin is run with the wait d: a request waits Timeout, a background call (the heartbeat, the sweep, a
// load) waits background().
func (s *Shared) runWithin(ctx context.Context, d time.Duration, name string, keys, args []string) (Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	r, err := s.o.Conn.Run(ctx, s.scripts[name], keys, args)
	if err != nil {
		return Reply{}, fmt.Errorf("limits: counter store: %s: %w", name, err)
	}
	return r, nil
}

// heartbeatEvery is how often Run sends the heartbeat and sweeps (sprint 8.1, section 5.7).
const heartbeatEvery = 5 * time.Second

// Run sends the heartbeat and sweeps expired reservations every 5 s until ctx is done.
func (s *Shared) Run(ctx context.Context) {
	tk := time.NewTicker(heartbeatEvery)
	defer tk.Stop()
	for {
		s.beatOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if _, err := s.Sweep(ctx, s.serverNow()); err != nil && ctx.Err() == nil {
			s.o.Logger.Warn("limit reservations could not be swept", "error_class", sharedClass(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}

// beatOnce sends one heartbeat and logs a failure once, and the recovery.
func (s *Shared) beatOnce(ctx context.Context) {
	err := s.Beat(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		if s.heartbeat.Swap(2) != 2 {
			s.o.Logger.Warn("counter store heartbeat failed", "error_class", sharedClass(err))
		}
	case err == nil:
		if s.heartbeat.Swap(1) == 2 {
			s.o.Logger.Info("counter store heartbeat succeeded again")
		}
	}
}

// serverNow is the server's clock where the instance cannot read it: the override of the tests, else the
// instance's own (the sweep tolerates a skew of seconds; the heartbeat measures it).
func (s *Shared) serverNow() time.Time {
	if s.serverClock != nil {
		return s.serverClock()
	}
	return s.clock()
}

// sharedClass is the class of an error of the store for a log line: never the text of the error.
func sharedClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errMalformed):
		return "malformed"
	}
	return "unavailable"
}

// safePoint is what this instance publishes with its heartbeat: every request it started before this instant
// has ended and its record is committed, rejected or lost (sprint 8.1, section 5.9).
func (s *Shared) safePoint() time.Time {
	p := s.clock().Add(-s.o.Horizon)
	if s.o.Pending != nil {
		if old, ok := s.o.Pending(); ok && old.Before(p) {
			p = old
		}
	}
	return p
}

// skewWarning is the skew above which the heartbeat warns (at most once a minute).
const skewWarning = 2 * time.Second

// Beat sends one heartbeat now: the generation, this instance's safe point and info, and the members' safe
// points (MinSafe). Run sends one every 5 s; the reconciler's pass sends one just before it.
func (s *Shared) Beat(ctx context.Context) error {
	sent := s.clock()
	keys := []string{s.keys.gen(), s.keys.memSeen(), s.keys.memSafe(), s.keys.memInfo()}
	args := []string{s.clockArg(), s.o.Instance, strconv.FormatInt(s.safePoint().Unix(), 10), s.o.Info, strconv.FormatInt(s.o.Horizon.Milliseconds(), 10)}
	rep, err := s.runWithin(ctx, s.background(), "beat", keys, args)
	if err != nil {
		return err
	}
	b, err := decodeBeat(rep)
	if err != nil {
		return err
	}
	// The server's time was read about half a round trip after the call began.
	received := s.clock()
	skew := sent.Add(received.Sub(sent) / 2).Sub(b.server)
	s.skew.Store(int64(skew))
	s.members.Store(int64(b.members))
	if skew.Abs() > skewWarning {
		s.mu.Lock()
		warn := received.Sub(s.skewWarned) >= time.Minute
		if warn {
			s.skewWarned = received
		}
		s.mu.Unlock()
		if warn {
			s.o.Logger.Warn("clock differs from the counter store", "skew_ms", skew.Milliseconds())
		}
	}
	s.mu.Lock()
	s.minSafe, s.digests = b.minSafe, b.digests
	// A different generation, or one the store created while this instance already counted on counters it
	// holds, is a store that lost its data: what this instance knew loaded is not.
	changed := s.gen != "" && s.gen != b.generation || s.gen == "" && b.created && len(s.loaded) > 0
	s.gen = b.generation
	if changed {
		clear(s.loaded)
		clear(s.missing)
		clear(s.offered)
		clear(s.noState)
	}
	s.mu.Unlock()
	if changed {
		s.changes.Add(1)
		s.o.Logger.Warn("counter store restarted")
	}
	return nil
}

// Leave removes this instance from the members, at shutdown, after the ledger is flushed.
func (s *Shared) Leave(ctx context.Context) error {
	keys := []string{s.keys.gen(), s.keys.memSeen(), s.keys.memSafe(), s.keys.memInfo()}
	rep, err := s.runWithin(ctx, s.background(), "leave", keys, []string{s.clockArg(), s.o.Instance})
	if err != nil {
		return err
	}
	return decodeLeave(rep)
}

// MinSafe returns the earliest safe point of the other live members, from the last heartbeat.
func (s *Shared) MinSafe() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.minSafe, !s.minSafe.IsZero()
}

// Stats returns the counters.
func (s *Shared) Stats() SharedStats {
	return SharedStats{
		Members:           int(s.members.Load()),
		ClockSkew:         time.Duration(s.skew.Load()),
		GenerationChanges: s.changes.Load(),
		Expired:           s.expired.Load(),
	}
}

// Reserve takes the request's amounts against every limit, or nothing.
func (s *Shared) Reserve(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	if err := validate(r); err != nil {
		return Reservation{}, nil, err
	}
	id := reservationID(r.ID, s.o.Instance, s.seq.Add(1))
	res := Reservation{ID: id, Amounts: r.Estimate}
	if len(r.Limits) == 0 {
		now := s.clock()
		res.At, res.Expires = now, now.Add(r.TTL)
		return res, nil, nil
	}
	res.Limits = append([]Limit(nil), r.Limits...)
	tn := r.Limits[0].Tenant

	keys := make([]string, 0, 4+len(res.Limits))
	keys = append(keys, s.keys.gen(), s.keys.exp(), s.keys.state(tn), s.keys.record(tn, id))
	args := make([]string, 0, 8+limitFields*len(res.Limits))
	args = append(args, s.clockArg(), s.keys.entry(tn, id), r.ID, strconv.FormatInt(r.TTL.Milliseconds(), 10),
		strconv.FormatInt(r.Start.Unix(), 10), digest(res.Limits), strconv.FormatInt(r.Estimate.Tokens, 10),
		strconv.Itoa(len(res.Limits)))
	for _, l := range res.Limits {
		la, err := limitArgs(l, r.Estimate)
		if err != nil {
			return Reservation{}, nil, err // nothing is sent: the limits cannot be verified
		}
		keys = append(keys, s.keys.limitKey(l))
		args = append(args, la...)
	}

	rep, err := s.run(ctx, "reserve", keys, args)
	if err != nil {
		return Reservation{}, nil, err
	}
	out, err := decodeReserve(rep, res.Limits)
	if err != nil {
		return Reservation{}, nil, err
	}
	switch out.status {
	case statusDone:
		s.noteLoaded(res.Limits)
		res.At, res.Expires = out.at, out.expires
		return res, nil, nil
	case statusRefused:
		l := res.Limits[out.first]
		s.offerExhausted(res.Limits, out)
		return Reservation{}, &Refusal{Limit: l, Remaining: out.remaining, RetryAfter: out.retry, Reset: out.reset, OverLimit: out.over}, nil
	case statusNotLoaded:
		s.noteMissing(res.Limits, out.missing)
		return Reservation{}, nil, ErrNotLoaded
	}
	return Reservation{}, nil, errBeforeCut
}

// maxLoaded bounds the memory of the period counters known loaded, as maxMissing bounds the other: past it the
// memory is forgotten and the script, which is the authority, teaches it again.
const maxLoaded = 65536

// noteMissing remembers the period counters the store said were not loaded.
func (s *Shared) noteMissing(ls []Limit, idx []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) > maxMissing {
		clear(s.missing)
	}
	periods := 0
	for _, l := range ls {
		if isPeriod(l.Metric) {
			periods++
		}
	}
	for _, i := range idx {
		k := keyOf(ls[i])
		s.missing[k] = struct{}{}
		delete(s.loaded, k)
	}
	if len(idx) == periods && len(s.noState) < maxMissing {
		// Every period counter was named: the tenant has no state of this generation (or none of its counters).
		// The load that follows gives the tenant the cut it chooses without asking the store for one.
		s.noState[ls[0].Tenant] = struct{}{}
	}
}

// noteLoaded remembers that the store holds the period counters of ls: a reservation was just counted in them.
func (s *Shared) noteLoaded(ls []Limit) {
	period := false
	for _, l := range ls {
		period = period || isPeriod(l.Metric)
	}
	if !period {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.loaded) > maxLoaded {
		clear(s.loaded)
	}
	for _, l := range ls {
		if isPeriod(l.Metric) {
			k := keyOf(l)
			delete(s.missing, k)
			s.loaded[k] = struct{}{}
		}
	}
	if len(s.touched) < maxLoaded {
		s.touched[ls[0].Tenant] = s.clock()
	}
}

// Settle replaces the reservation by actual and frees the slot.
func (s *Shared) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	actual.Tokens = max(actual.Tokens, 0)
	return s.finish(ctx, "s", res, actual)
}

// Release returns everything the reservation took.
func (s *Shared) Release(ctx context.Context, res Reservation) error {
	return s.finish(ctx, "r", res, Amounts{})
}

// finish sends settle in mode "s" (settle) or "r" (release).
func (s *Shared) finish(ctx context.Context, mode string, res Reservation, actual Amounts) error {
	if len(res.Limits) == 0 {
		return nil
	}
	tn := res.Limits[0].Tenant
	keys := make([]string, 0, 4+len(res.Limits))
	keys = append(keys, s.keys.gen(), s.keys.exp(), s.keys.state(tn), s.keys.record(tn, res.ID))
	args := make([]string, 0, 6+settleFields*len(res.Limits))
	args = append(args, s.clockArg(), mode, s.keys.entry(tn, res.ID), digest(res.Limits), strconv.FormatInt(actual.Tokens, 10), strconv.Itoa(len(res.Limits)))
	for _, l := range res.Limits {
		sa, err := settleArgs(l, actual)
		if err != nil {
			// What was reserved was verified; an amount that cannot be written is settled as nothing, and the
			// ledger holds the truth.
			sa, _ = settleArgs(l, Amounts{})
		}
		keys = append(keys, s.keys.limitKey(l))
		args = append(args, sa...)
	}
	rep, err := s.run(ctx, "settle", keys, args)
	if err != nil {
		return err
	}
	out, ok, err := decodeSettle(rep, res.Limits)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotOutstanding
	}
	if mode == "s" {
		s.testMarks(res.Limits, out.used)
	}
	return nil
}

// Missing returns the period limits the last Reserve or NeedsLoad said were not loaded; it does no I/O.
func (s *Shared) Missing(ls []Limit) []Limit {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Limit
	for _, l := range ls {
		if _, ok := s.missing[keyOf(l)]; ok && isPeriod(l.Metric) {
			out = append(out, l)
		}
	}
	return out
}

// Fold adds the pieces to the counters of t under the tenant's lease and moves the cut.
func (s *Shared) Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	_, _ = pieces, cut
	rep, err := s.run(ctx, "foldbegin", []string{s.keys.gen(), s.keys.state(t), s.keys.lease(t)},
		[]string{s.clockArg(), s.o.Instance, strconv.FormatInt(foldLease.Milliseconds(), 10)})
	if err != nil {
		return false, err
	}
	b, err := decodeFoldBegin(rep)
	if err != nil {
		return false, err
	}
	if b.status == statusLeaseHeld {
		return true, nil // another instance folds this tenant: nothing to do
	}
	return false, errSharedNotImplemented
}

// foldLease is how long the fold lease of a tenant is held without being renewed.
const foldLease = 60 * time.Second

// Rebase replaces the base of every counter of t with period p by the sum of rows.
func (s *Shared) Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error {
	_, _, _, _, _ = s, ctx, t, p, rows
	return errSharedNotImplemented
}

// PeriodTenants returns the tenants this instance reserved a period limit for in the last hour.
func (s *Shared) PeriodTenants(ctx context.Context) ([]tenant.ID, error) {
	_, _ = s, ctx
	return nil, errSharedNotImplemented
}
