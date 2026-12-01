package limits

import (
	"context"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
)

// MinSafe returns the earliest safe point of the other live members, from the last heartbeat (sprint 8.1,
// section 5.9). The reconciler takes it as one more bound of the cut.
func (s *Shared) MinSafe() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.minSafe, !s.minSafe.IsZero()
}

// PeriodTenants returns the tenants this instance served a period limit for and whose state the store still
// holds: an instance folds what it serves, and a tenant nobody serves needs no fold (section 5.8). A tenant
// leaves the set when the store says it has no state of this generation (the state expires an hour after the
// last use, as a tenant idle for an hour leaves Memory); a reserve brings it back.
func (s *Shared) PeriodTenants(context.Context) ([]tenant.ID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]tenant.ID, 0, len(s.touched))
	for t := range s.touched {
		out = append(out, t)
	}
	return out, nil
}

// forgetTenant drops a tenant the store holds no state for.
func (s *Shared) forgetTenant(t tenant.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.touched, t)
	delete(s.cutSeen, t)
}

// touch remembers that a request with period limits was served for the tenant of ls, admitted or refused: an
// instance folds the tenants it serves, and a tenant whose limit is exhausted is served all the same.
func (s *Shared) touch(ls []Limit) {
	if len(ls) == 0 || !slices.ContainsFunc(ls, func(l Limit) bool { return isPeriod(l.Metric) }) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touchLocked(ls[0].Tenant)
}

func (s *Shared) touchLocked(t tenant.ID) {
	if _, known := s.touched[t]; known || len(s.touched) < maxLoaded {
		s.touched[t] = struct{}{}
	}
}

// noteCut remembers the cut of a tenant this instance read or reached, in Unix seconds: the cut a rebase is
// made on. The memory is bounded: past the bound it is forgotten and a rebase reads the cut again.
func (s *Shared) noteCut(t tenant.ID, cut int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cutSeen[t]; !ok && len(s.cutSeen) >= maxLoaded {
		clear(s.cutSeen)
	}
	s.cutSeen[t] = cut
}

// beater is a store that can refresh what it knows of the other instances before a reconciliation pass: the
// shared store sends a heartbeat, which brings the members' safe points.
type beater interface {
	Beat(ctx context.Context) error
}
