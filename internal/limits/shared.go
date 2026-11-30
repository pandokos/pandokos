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

	mu      sync.Mutex
	missing map[counterKey]struct{} // period counters the store said were not loaded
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
	s := &Shared{o: o, keys: keyspace{prefix: o.Prefix}, scripts: map[string]Script{}, missing: map[counterKey]struct{}{}}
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
	if s.serverClock == nil {
		return ""
	}
	return strconv.FormatInt(s.serverClock().UnixMilli(), 10)
}

// run sends the named script, within the timeout of a request. An error reply of the script (a violated
// contract) and a failure of the connection are returned as they are, wrapped with the script's name; no call
// is ever repeated here.
func (s *Shared) run(ctx context.Context, name string, keys, args []string) (Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, s.o.Timeout)
	defer cancel()
	r, err := s.o.Conn.Run(ctx, s.scripts[name], keys, args)
	if err != nil {
		return Reply{}, fmt.Errorf("limits: counter store: %s: %w", name, err)
	}
	return r, nil
}

// Run sends the heartbeat and sweeps expired reservations every 5 s until ctx is done.
func (s *Shared) Run(ctx context.Context) { _, _ = s, ctx }

// Beat sends one heartbeat now: the generation, this instance's safe point and info, and the members' safe
// points (MinSafe). Run sends one every 5 s; the reconciler's pass sends one just before it.
func (s *Shared) Beat(ctx context.Context) error {
	_, _ = s, ctx
	return errSharedNotImplemented
}

// Leave removes this instance from the members, at shutdown, after the ledger is flushed.
func (s *Shared) Leave(ctx context.Context) error {
	_, _ = s, ctx
	return errSharedNotImplemented
}

// MinSafe returns the earliest safe point of the other live members, from the last heartbeat.
func (s *Shared) MinSafe() (time.Time, bool) { return time.Time{}, false }

// Stats returns the counters.
func (s *Shared) Stats() SharedStats { return SharedStats{} }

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
	args = append(args, s.clockArg(), id, r.ID, strconv.FormatInt(r.TTL.Milliseconds(), 10),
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
		return Reservation{}, &Refusal{Limit: l, Remaining: out.remaining, RetryAfter: out.retry, Reset: out.reset, OverLimit: out.over}, nil
	case statusNotLoaded:
		s.noteMissing(res.Limits, out.missing)
		return Reservation{}, nil, ErrNotLoaded
	}
	return Reservation{}, nil, errBeforeCut
}

// noteMissing remembers the period counters the store said were not loaded.
func (s *Shared) noteMissing(ls []Limit, idx []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) > maxMissing {
		clear(s.missing)
	}
	for _, i := range idx {
		s.missing[keyOf(ls[i])] = struct{}{}
	}
}

// noteLoaded forgets the period counters of ls: the store has them.
func (s *Shared) noteLoaded(ls []Limit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) == 0 {
		return
	}
	for _, l := range ls {
		if isPeriod(l.Metric) {
			delete(s.missing, keyOf(l))
		}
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
	args = append(args, s.clockArg(), mode, res.ID, digest(res.Limits), strconv.FormatInt(actual.Tokens, 10), strconv.Itoa(len(res.Limits)))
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
	_, ok, err := decodeSettle(rep, res.Limits)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotOutstanding
	}
	return nil
}

// Cut returns the tenant's cut.
func (s *Shared) Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error) {
	_, _, _ = s, ctx, t
	return time.Time{}, false, errSharedNotImplemented
}

// NeedsLoad returns the period limits of ls whose counters this instance has not seen in this generation.
func (s *Shared) NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error) {
	_, _, _ = s, ctx, ls
	return nil, errSharedNotImplemented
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

// Install gives the tenant its cut and creates the counters of every load.
func (s *Shared) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	_, _, _, _, _ = s, ctx, t, cut, loads
	return errSharedNotImplemented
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

// Periods returns the distinct periods of the period counters of t, earliest first.
func (s *Shared) Periods(ctx context.Context, t tenant.ID) ([]Period, error) {
	_, _, _ = s, ctx, t
	return nil, errSharedNotImplemented
}

// CutPoints returns the cuts of the counters of t that differ from the tenant's.
func (s *Shared) CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error) {
	_, _, _ = s, ctx, t
	return nil, errSharedNotImplemented
}

// Counted returns what the period counter of l counts (base plus live).
func (s *Shared) Counted(ctx context.Context, l Limit) (Amount, bool, error) {
	_, _, _ = s, ctx, l
	return Amount{}, false, errSharedNotImplemented
}

// Outstanding returns the number of reservations in the store that are not settled, released or expired.
func (s *Shared) Outstanding(ctx context.Context) (int, error) {
	_, _ = s, ctx
	return 0, errSharedNotImplemented
}

// Sweep releases the expired reservations and returns how many.
func (s *Shared) Sweep(ctx context.Context, now time.Time) (int, error) {
	_, _, _ = s, ctx, now
	return 0, errSharedNotImplemented
}
