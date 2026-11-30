package limits

import (
	"context"
	"errors"
	"log/slog"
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
	o  SharedOptions //nolint:unused // scaffolding: read by the implementation of sprint 8.1, part C
	br *breaker      //nolint:unused // scaffolding, as o

	// now is the instance's clock (the safe point, the heartbeat's skew); time.Now when nil.
	now func() time.Time //nolint:unused // scaffolding, as o
	// serverClock overrides the server's clock: when set, ARGV[1] of every script carries its value in
	// milliseconds. Set from _test.go files of package limits only (T-R105); nil in production.
	serverClock func() time.Time //nolint:unused // scaffolding, as o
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

// NewShared returns a Shared. Scaffolding: it fails.
func NewShared(o SharedOptions) (*Shared, error) {
	_ = o
	return nil, errSharedNotImplemented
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
	_, _, _ = s, ctx, r
	return Reservation{}, nil, errSharedNotImplemented
}

// Settle replaces the reservation by actual and frees the slot.
func (s *Shared) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	_, _, _, _ = s, ctx, res, actual
	return errSharedNotImplemented
}

// Release returns everything the reservation took.
func (s *Shared) Release(ctx context.Context, res Reservation) error {
	_, _, _ = s, ctx, res
	return errSharedNotImplemented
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
func (s *Shared) Missing(ls []Limit) []Limit { _, _ = s, ls; return nil }

// Install gives the tenant its cut and creates the counters of every load.
func (s *Shared) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	_, _, _, _, _ = s, ctx, t, cut, loads
	return errSharedNotImplemented
}

// Fold adds the pieces to the counters of t under the tenant's lease and moves the cut.
func (s *Shared) Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	_, _, _, _, _ = s, ctx, t, pieces, cut
	return false, errSharedNotImplemented
}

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
