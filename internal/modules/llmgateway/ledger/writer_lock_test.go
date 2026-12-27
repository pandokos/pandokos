package ledger

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The tests of this file are about a tenant whose rows are locked by another transaction: its records wait for the lock
// and those of the other tenants do not.

// lockable is a fake store in which chosen tenants are locked.
type lockable struct {
	*fakeStore
	mu     sync.Mutex
	locked map[tenant.ID]bool
}

func newLockable(tids ...tenant.ID) *lockable {
	s := &lockable{fakeStore: &fakeStore{}, locked: map[tenant.ID]bool{}}
	for _, t := range tids {
		s.locked[t] = true
	}
	s.setFail(func(t tenant.ID, _ []usage.Record) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.locked[t] {
			return dbtest.StateError("55P03")
		}
		return nil
	})
	return s
}

func (s *lockable) unlock(t tenant.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.locked, t)
}

// attempts is how many times the records of t were sent.
func (s *lockable) attempts(t tenant.ID) (n int) {
	for _, c := range s.allCalls() {
		if c.tenant == t {
			n++
		}
	}
	return n
}

func (s *lockable) storedOf(t tenant.ID) (ids []string) {
	for _, r := range s.committed() {
		if r.TenantID == t {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// TestLockedTenantHoldsOnlyItself: while one tenant is locked it fills its own share, the others are written, and nothing
// says that the database is away. When the lock ends its records are written once, in the order of their arrival.
func TestLockedTenantHoldsOnlyItself(t *testing.T) {
	useFastBackoff(t)
	stuck, other := tenantID(t), tenantID(t)
	s := newLockable(stuck)
	r := start(t, 20, 4, time.Millisecond, s.fakeStore)

	var want []string
	for range 18 {
		want = append(want, r.admitRecord(t, stuck).ID)
	}
	if err := r.w.Admit(stuck); !errors.Is(err, usage.ErrTenantShare) {
		t.Errorf("the locked tenant beyond its share: %v, want ErrTenantShare", err)
	}
	// More records of the other tenant than the buffer has slots: each batch of them must be written.
	for i := range 30 {
		r.admitRecord(t, other)
		r.wait(t, "a record of the other tenant is written", func() bool { return len(s.storedOf(other)) == i+1 })
	}
	r.wait(t, "the locked tenant is tried again", func() bool { return s.attempts(stuck) >= 3 })
	if err := r.w.Ready(context.Background()); err != nil {
		t.Errorf("Ready with one tenant locked: %v", err)
	}
	if st := r.w.Stats(); st.Queued != 18 || st.InUse != 18 || st.Rejected != 0 {
		t.Errorf("while the tenant is locked: %+v", st)
	}
	if n := len(r.logs.Find(t, "ledger write failing")); n != 0 {
		t.Errorf("%d `ledger write failing` lines for the lock of one tenant", n)
	}
	s.unlock(stuck)
	r.wait(t, "the records of the tenant are written", func() bool { return r.w.Stats().InUse == 0 })
	if got := s.storedOf(stuck); !slices.Equal(got, want) {
		t.Errorf("written %v, want %v", got, want)
	}
}

// TestLockedTenantWaitsLonger: the tries of a tenant that stays locked become rare.
func TestLockedTenantWaitsLonger(t *testing.T) {
	useFastBackoff(t) // 20 ms, doubled to 100 ms
	stuck := tenantID(t)
	s := newLockable(stuck)
	r := start(t, 20, 4, time.Millisecond, s.fakeStore)
	r.admitRecord(t, stuck)
	r.wait(t, "six tries", func() bool { return s.attempts(stuck) >= 6 })
	calls := s.allCalls()
	for i, least := range []time.Duration{20, 40, 80, 100, 100} {
		if got := calls[i+1].at.Sub(calls[i].at); got < least*time.Millisecond {
			t.Errorf("try %d came %s after the one before it, want at least %d ms", i+2, got, least)
		}
	}
}

// TestCloseWithLockedTenant: Close writes the others, tries the locked tenant until its deadline and counts what is left.
func TestCloseWithLockedTenant(t *testing.T) {
	for _, ends := range []bool{false, true} {
		stuck, other := tenantID(t), tenantID(t)
		s := newLockable(stuck)
		r := start(t, 20, 4, time.Hour, s.fakeStore)
		var want []string
		for range 6 {
			want = append(want, r.admitRecord(t, stuck).ID)
			r.admitRecord(t, other)
		}
		r.wait(t, "the lock is met", func() bool { return s.attempts(stuck) > 0 })
		deadline := 500 * time.Millisecond
		if ends {
			deadline = 10 * time.Second
			time.AfterFunc(50*time.Millisecond, func() { s.unlock(stuck) })
		}
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		n := r.w.Close(ctx)
		cancel()
		if got := len(s.storedOf(other)); got != 6 {
			t.Errorf("%d records of the other tenant written, want 6", got)
		}
		lost := r.logs.Find(t, "ledger closed with records lost")
		if ends {
			if n != 0 || len(lost) != 0 || !slices.Equal(s.storedOf(stuck), want) {
				t.Errorf("the lock ended before the deadline: %d unwritten, %v lost, %v written, want %v", n, lost, s.storedOf(stuck), want)
			}
			continue
		}
		if n != 6 || len(lost) != 1 || lost[0]["unwritten"] != float64(6) {
			t.Errorf("the lock outlived the deadline: %d unwritten, lines %v, want 6 and one line", n, lost)
		}
		if tries := s.attempts(stuck); tries > 20 {
			t.Errorf("%d tries of the locked tenant in half a second", tries)
		}
	}
}

// TestDatabaseAwayWithLockedTenant: a locked tenant does not hide a database that is away.
func TestDatabaseAwayWithLockedTenant(t *testing.T) {
	useFastBackoff(t)
	stuck, other := tenantID(t), tenantID(t)
	s := newLockable(stuck)
	r := start(t, 20, 4, time.Millisecond, s.fakeStore)
	r.admitRecord(t, stuck)
	r.wait(t, "the lock is met", func() bool { return s.attempts(stuck) > 0 })
	s.setFail(func(tenant.ID, []usage.Record) error { return errGone })
	r.admitRecord(t, other)
	r.wait(t, "the state is logged", func() bool { return len(r.logs.Find(t, "ledger write failing")) == 1 })
	s.setFail(nil)
	r.wait(t, "both are written", func() bool { return len(s.committed()) == 2 })
	r.wait(t, "the recovery is logged", func() bool { return len(r.logs.Find(t, "ledger write recovered")) == 1 })
}

// TestLongLockIsLogged: a tenant that stays locked is said once a minute at most, without its name, and so is its end.
func TestLongLockIsLogged(t *testing.T) {
	useFastBackoff(t)
	old := heldWarnAfter
	heldWarnAfter = 60 * time.Millisecond
	t.Cleanup(func() { heldWarnAfter = old })
	stuck := tenantID(t)
	s := newLockable(stuck)
	r := start(t, 20, 4, time.Millisecond, s.fakeStore)
	r.admitRecord(t, stuck)
	r.wait(t, "a line", func() bool { return len(r.logs.Find(t, "ledger records held")) == 1 })
	tries := s.attempts(stuck)
	r.wait(t, "two more tries", func() bool { return s.attempts(stuck) >= tries+2 })
	lines := r.logs.Find(t, "ledger records held")
	if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["tenants"] != float64(1) || lines[0]["queued"] != float64(1) || len(lines[0]) != 5 {
		t.Errorf("lines %v", lines)
	}
	s.unlock(stuck)
	r.wait(t, "the end is logged", func() bool { return len(r.logs.Find(t, "ledger records released")) == 1 })
}
