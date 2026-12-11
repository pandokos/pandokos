package limits

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// PeriodStore is a Store whose period counters follow the ledger: the interface the Reconciler and the
// resolver use, implemented by Local (the counters of this process, over a Memory) and by Shared (the
// counters of every instance, over a Scripter). Sprint 8.1, section 5.8.
type PeriodStore interface {
	Store
	// Cut returns the tenant's cut: the instant before which the ledger is the truth of its period counters.
	Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error)
	// NeedsLoad returns the period limits of ls whose counters must be loaded from the ledger.
	NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error)
	// Missing returns the period limits the last Reserve or NeedsLoad could not serve; it does no I/O.
	Missing(ls []Limit) []Limit
	// Install gives the tenant its cut and creates the counters of every load.
	Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error
	// Fold adds the pieces to the counters of t and moves the cut. It answers done false, changing nothing
	// more, when a counter has a period boundary or a cut strictly inside a piece.
	Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (done bool, err error)
	// Rebase replaces the base of every counter of t with period p by the sum of rows.
	Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error
	// PeriodTenants returns the tenants this store folds.
	PeriodTenants(ctx context.Context) ([]tenant.ID, error)
	// Periods returns the distinct periods of the period counters of t, earliest first.
	Periods(ctx context.Context, t tenant.ID) ([]Period, error)
	// CutPoints returns the cuts of the counters of t that differ from the tenant's.
	CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error)
	// Counted returns what the period counter of l counts (base plus live).
	Counted(ctx context.Context, l Limit) (Amount, bool, error)
	// Outstanding returns the number of reservations not yet settled, released or expired.
	Outstanding(ctx context.Context) (int, error)
	// Sweep releases expired reservations and returns how many.
	Sweep(ctx context.Context, now time.Time) (int, error)
}

// Script is a Lua script of the shared store: a constant embedded in the binary (lua/*.lua), never built
// from a value of a caller. Name is for logs and metrics.
type Script struct{ Name, Body string }

// ReplyKind is the type of a Reply.
type ReplyKind int

// The kinds of a Reply.
const (
	ReplyNil ReplyKind = iota
	ReplyInt
	ReplyString
	ReplyArray
)

// Reply is what the counter store answered: a tree of integers, strings and arrays.
type Reply struct {
	Kind  ReplyKind
	Int   int64
	Str   string
	Array []Reply
}

// Scripter is what Shared needs of the connection to the counter store. internal/modules/llmgateway/limits does not import
// the client: cmd/pandokos passes an adapter over internal/valkey.
type Scripter interface {
	// Run sends the script with keys and args.
	Run(ctx context.Context, s Script, keys, args []string) (Reply, error)
	// Do sends one plain command.
	Do(ctx context.Context, cmd ...string) (Reply, error)
}

// The first element of the answer of every script (sprint 8.1, section 5.4).
const (
	statusDone           = 0 // done
	statusRefused        = 1 // refused
	statusNotLoaded      = 2 // a period counter is not loaded
	statusNotOutstanding = 3 // the reservation is not outstanding
	statusStale          = 4 // a compare-and-set did not match
	statusBeforeCut      = 5 // the request starts before the cut
	statusLeaseHeld      = 6 // the lease is held by another instance
	statusQueueFull      = 7 // the queue of load requests is full (loadreq)
)

// Local adapts the in-process counters to PeriodStore: no call fails, and no counter has a cut of its own.
func Local(m *Memory) PeriodStore { return local{m: m} }

type local struct{ m *Memory }

func (l local) Reserve(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	return l.m.Reserve(ctx, r)
}

func (l local) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	return l.m.Settle(ctx, res, actual)
}

func (l local) Release(ctx context.Context, res Reservation) error { return l.m.Release(ctx, res) }

func (l local) Cut(_ context.Context, t tenant.ID) (time.Time, bool, error) {
	c, ok := l.m.Cut(t)
	return c, ok, nil
}

func (l local) NeedsLoad(_ context.Context, ls []Limit) ([]Limit, error) {
	return l.m.NeedsLoad(ls), nil
}

func (l local) Missing(ls []Limit) []Limit { return l.m.Missing(ls) }

func (l local) Install(_ context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	l.m.Install(t, cut, loads)
	return nil
}

func (l local) Fold(_ context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	return l.m.Fold(t, pieces, cut), nil
}

func (l local) Rebase(_ context.Context, t tenant.ID, p Period, rows []UsageGroup) error {
	l.m.Rebase(t, p, rows)
	return nil
}

func (l local) PeriodTenants(context.Context) ([]tenant.ID, error) { return l.m.PeriodTenants(), nil }

func (l local) Periods(_ context.Context, t tenant.ID) ([]Period, error) {
	return l.m.Periods(t), nil
}

func (l local) CutPoints(context.Context, tenant.ID) ([]time.Time, error) { return nil, nil }

func (l local) Counted(_ context.Context, lim Limit) (Amount, bool, error) {
	a, ok := l.m.Counted(lim)
	return a, ok, nil
}

func (l local) Outstanding(context.Context) (int, error) { return l.m.Outstanding(), nil }

func (l local) Sweep(_ context.Context, now time.Time) (int, error) { return l.m.Sweep(now), nil }

// ErrStoreUnavailable is the answer of a store that cannot be used now: the counter store is unreachable or too
// slow and the breaker is open, or the policy is to refuse (sprint 8.1, section 5.12). It is a valid answer, not
// a defect: nothing was counted, and the request is refused with 503.
var ErrStoreUnavailable = errors.New("limits: the counter store is unavailable")

// storeFailure reports whether err says that the counter store could not be reached in time: a timeout, a
// connection that failed or was lost, a store that is loading or has no master, or the breaker being open. A
// refusal, a status, a malformed answer and an error reply of a script are the store working, and are not.
func storeFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrStoreUnavailable) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var c interface{ Class() string }
	if errors.As(err, &c) {
		switch c.Class() {
		case "timeout", "unavailable":
			return true
		}
		return false
	}
	var ne net.Error
	return errors.As(err, &ne)
}
