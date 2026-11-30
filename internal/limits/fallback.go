package limits

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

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
}

// Fallback wraps a Shared and, when the store is unreachable and the policy allows, a Memory created at
// the moment the breaker opens (sprint 8.1, section 5.12).
type Fallback struct {
	o FallbackOptions //nolint:unused // scaffolding: read by the implementation of sprint 8.1, part C6
}

var _ Store = (*Fallback)(nil)

// NewFallback returns a Fallback. Scaffolding: it fails.
func NewFallback(o FallbackOptions) (*Fallback, error) {
	_ = o
	return nil, errors.New("limits: the fallback store is not implemented")
}

// Reserve takes the request's amounts from the shared store, or from this instance's own counters.
func (f *Fallback) Reserve(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	_, _, _ = f, ctx, r
	return Reservation{}, nil, errSharedNotImplemented
}

// Settle settles in the store that took the reservation.
func (f *Fallback) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	_, _, _, _ = f, ctx, res, actual
	return errSharedNotImplemented
}

// Release releases in the store that took the reservation.
func (f *Fallback) Release(ctx context.Context, res Reservation) error {
	_, _, _ = f, ctx, res
	return errSharedNotImplemented
}

// Missing returns the period limits of ls this instance has no value for while it counts alone: they are
// admitted without being verified (sprint 8.1, section 5.12).
func (f *Fallback) Missing(ls []Limit) []Limit {
	_, _ = f, ls
	return nil
}
