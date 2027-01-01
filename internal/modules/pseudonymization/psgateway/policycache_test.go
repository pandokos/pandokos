package psgateway

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// policySource gives the version of a policy that is in force; it holds the first reads after they have taken it.
type policySource struct {
	Store
	mu      sync.Mutex
	version int64
	err     error
	reads   map[accountKey]int
	held    int // the reads that wait for release
	taken   chan struct{}
	release chan struct{}
}

func (s *policySource) AppliedPolicy(ctx context.Context, t tenant.ID, account string) (psstore.Applied, error) {
	s.mu.Lock()
	s.reads[accountKey{t, account}]++
	version, err, hold := s.version, s.err, s.held > 0
	s.held--
	s.mu.Unlock()
	if hold {
		s.taken <- struct{}{}
		select {
		case <-s.release:
		case <-ctx.Done():
			return psstore.Applied{}, ctx.Err()
		}
	}
	return psstore.Applied{Source: sourceNone, ID: t.String() + account, Version: version}, err
}

func (s *policySource) set(version int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version, s.err = version, err
}

// count is how often the policy of an account was read, also while the read of another account goes on.
func (s *policySource) count(key accountKey) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads[key]
}

func newPolicies(held int) (*Gateway, *policySource) {
	s := &policySource{version: 1, reads: map[accountKey]int{}, held: held, taken: make(chan struct{}, 10), release: make(chan struct{})}
	return New(Options{Store: s, PolicyTTL: time.Hour}), s
}

type policyAnswer struct {
	k   known
	err error
}

func askPolicy(ctx context.Context, g *Gateway, t tenant.ID, account string) chan policyAnswer {
	out := make(chan policyAnswer, 1)
	go func() {
		k, err := g.policies.get(ctx, t, account)
		out <- policyAnswer{k, err}
	}()
	return out
}

func waitForPolicies(t *testing.T, g *Gateway, n int) {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); g.policies.reads.Waiting() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d calls wait for a policy, want %d", g.policies.reads.Waiting(), n)
		}
	}
}

// Calls that need the policy of the same account at once, when it is not held, share one read of it.
func TestPolicyReadIsShared(t *testing.T) {
	t.Parallel()
	bg := lookup.Start(context.Background()) // so that a call that waits for a read it should not share ends
	one, two := tenant.ID{1}, tenant.ID{2}

	t.Run("one read for each account of each tenant", func(t *testing.T) {
		t.Parallel()
		g, s := newPolicies(3)
		accounts := []accountKey{{one, "a"}, {one, "b"}, {two, "a"}}
		asked := map[accountKey][]chan policyAnswer{}
		for range 40 {
			for _, key := range accounts {
				asked[key] = append(asked[key], askPolicy(bg, g, key.tenant, key.account))
			}
		}
		waitForPolicies(t, g, 120)
		close(s.release)
		for key, list := range asked {
			for _, c := range append(list, askPolicy(bg, g, key.tenant, key.account)) {
				if a := <-c; a.err != nil || a.k.applied.ID != key.tenant.String()+key.account {
					t.Errorf("%v: %+v, %v", key, a.k.applied, a.err)
				}
			}
			if n := s.count(key); n != 1 {
				t.Errorf("%v: %d reads, want 1", key, n)
			}
		}
	})

	t.Run("the call that began the read is cancelled", func(t *testing.T) {
		t.Parallel()
		g, s := newPolicies(1)
		ctx, cancel := context.WithCancel(bg)
		leaving := askPolicy(ctx, g, one, "a")
		<-s.taken
		staying := askPolicy(bg, g, one, "a")
		waitForPolicies(t, g, 2)
		cancel()
		if a := <-leaving; !errors.Is(a.err, context.Canceled) {
			t.Errorf("the call that left: %v", a.err)
		}
		close(s.release)
		if a := <-staying; a.err != nil {
			t.Errorf("the call that stayed: %v", a.err)
		}
		if n := s.count(accountKey{one, "a"}); n != 1 {
			t.Errorf("%d reads, want 1", n)
		}
	})

	t.Run("a failure is of every call and is not kept", func(t *testing.T) {
		t.Parallel()
		g, s := newPolicies(1)
		down := errors.New("down")
		s.set(1, down)
		asked := []chan policyAnswer{askPolicy(bg, g, one, "a"), askPolicy(bg, g, one, "a")}
		waitForPolicies(t, g, 2)
		close(s.release)
		for _, c := range asked {
			if a := <-c; !errors.Is(a.err, down) {
				t.Errorf("%+v, %v", a.k, a.err)
			}
		}
		s.set(1, nil)
		if a := <-askPolicy(bg, g, one, "a"); a.err != nil {
			t.Error(a.err)
		}
	})

	for name, invalidate := range map[string]func(g *Gateway){
		"the notification of a policy": func(g *Gateway) { g.Invalidate("pseudonymization:" + one.String()) },
		"the notification of a tenant": func(g *Gateway) { g.Invalidate("tenant:" + one.String()) },
		"a flush":                      func(g *Gateway) { g.Flush() },
	} {
		t.Run("a policy changed during the read: "+name, func(t *testing.T) {
			t.Parallel()
			g, s := newPolicies(1)
			before := askPolicy(bg, g, one, "a")
			<-s.taken
			s.set(2, nil)
			invalidate(g)
			if a := <-askPolicy(bg, g, one, "a"); a.err != nil || a.k.applied.Version != 2 {
				t.Errorf("the call after the change: version %d, %v", a.k.applied.Version, a.err)
			}
			close(s.release)
			if a := <-before; a.err != nil || a.k.applied.Version != 1 {
				t.Errorf("the call before it: version %d, %v", a.k.applied.Version, a.err)
			}
			if a := <-askPolicy(bg, g, one, "a"); a.k.applied.Version != 2 {
				t.Errorf("version %d is held", a.k.applied.Version)
			}
		})
	}
}
