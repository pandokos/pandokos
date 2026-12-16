package limits

import (
	"context"
	"strconv"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// MinSafe returns the earliest safe point of the other live members, from the last heartbeat (sprint 8.1,
// section 5.9). The reconciler takes it as one more bound of the cut.
func (s *Shared) MinSafe() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.minSafe, !s.minSafe.IsZero()
}

// periodTenantsPage is how many tenants of the index one read returns.
const periodTenantsPage = 1000

// PeriodTenants returns the owners of the indexes of owners to fold, which every install adds to (sprint 8.2,
// section 5.6): the index of tenants, then the index of organizations (sprint 13.3), which a worker of v0.4 does not
// read. A worker folds every owner that has period counters, whichever process loaded them. An owner leaves its index
// when a fold finds that the store holds no state of it (the state expires an hour after the last use, as a tenant
// idle for an hour leaves Memory); a load brings it back. The indexes are read in pages; what the index of
// organizations held is remembered, for the fold to name it.
func (s *Shared) PeriodTenants(ctx context.Context) ([]tenant.ID, error) {
	out, err := s.periodIndex(ctx, s.keys.periodTenants())
	if err != nil {
		return nil, err
	}
	orgs, err := s.periodIndex(ctx, s.keys.periodOrganizations())
	if err != nil {
		return nil, err
	}
	known := make(map[tenant.ID]struct{}, len(orgs))
	for _, o := range orgs {
		known[o] = struct{}{}
	}
	s.mu.Lock()
	s.orgOwners = known
	s.mu.Unlock()
	return append(out, orgs...), nil
}

// periodIndex reads one index of owners to fold.
func (s *Shared) periodIndex(ctx context.Context, key string) ([]tenant.ID, error) {
	var out []tenant.ID
	for from := 0; ; from += periodTenantsPage {
		r, err := s.doOp(ctx, "load", "ZRANGE", key, strconv.Itoa(from), strconv.Itoa(from+periodTenantsPage-1))
		if err != nil {
			return nil, err
		}
		if r.Kind != ReplyArray {
			return nil, malformed("period tenants", "not an array")
		}
		for _, m := range r.Array {
			if m.Kind != ReplyString {
				return nil, malformed("period tenants", "a member that is not text")
			}
			t, err := tenant.ParseID(m.Str)
			if err != nil {
				continue // not a tenant ID: nobody here wrote it
			}
			out = append(out, t)
		}
		if len(r.Array) < periodTenantsPage {
			return out, nil
		}
	}
}

// noteOrganization remembers that the owner is an organization: its install put it in the index of organizations.
func (s *Shared) noteOrganization(t tenant.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orgOwners[t] = struct{}{}
}

// isOrganization reports whether the owner is in the index of organizations, as this instance last saw it.
func (s *Shared) isOrganization(t tenant.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.orgOwners[t]
	return ok
}

// forgetTenant drops a tenant the store holds no state for.
func (s *Shared) forgetTenant(t tenant.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cutSeen, t)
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
