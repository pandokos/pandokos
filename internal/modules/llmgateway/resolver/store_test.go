package resolver_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
)

// TestLimitsStoreStates is T-1160: a degraded admission is unverified; with refuse an error is returned at
// once when the store cannot be used; a request without rules never calls the store.
func TestLimitsStoreStates(t *testing.T) {
	t.Parallel()
	a := limitTenantID(11)
	p := limitPrincipal(a, "sa-1", "key-1", "")
	est := gateway.LimitEstimate{RequestID: "req-1", InputTokens: 10, OutputTokens: 10, Start: time.Now()}
	rate := periodRule("r-rate", limits.RequestsPerMinute, 100, "", "", "")

	// A store that took the reservation from this instance's own counters says so.
	t.Run("a degraded admission is unverified", func(t *testing.T) {
		for _, failure := range []string{"refuse", "allow"} {
			st := &degradedStore{}
			l, _ := periodAdapter(t, []limits.Rule{rate}, st, &fakeEnsurer{}, "refuse", failure)
			res, ref, state, err := l.Reserve(context.Background(), p, est)
			if err != nil || ref != nil {
				t.Fatalf("%s: refusal %v, error %v", failure, ref, err)
			}
			if state != gateway.LimitStateUnverified {
				t.Errorf("%s: the state of a degraded admission is %v, want unverified", failure, state)
			}
			if m, ok := res.(unverifiedMark); !ok || !m.Unverified() {
				t.Errorf("%s: the reservation does not say it is unverified", failure)
			}
			res.Settle(gateway.LimitUsage{Tokens: 5})
			if st.settled != 1 {
				t.Errorf("%s: the reservation was settled %d times", failure, st.settled)
			}
		}
	})

	t.Run("refuse returns the error at once", func(t *testing.T) {
		st := &fakeStore{reserveErr: errors.New("the counter store is unreachable")}
		l, _ := periodAdapter(t, []limits.Rule{rate}, st, &fakeEnsurer{}, "refuse", "refuse")
		start := time.Now()
		res, ref, state, err := l.Reserve(context.Background(), p, est)
		if err == nil || res != nil || ref != nil {
			t.Fatalf("refuse with the store down: reservation %v, refusal %v, error %v", res, ref, err)
		}
		if state != gateway.LimitStateUnverified {
			t.Errorf("state %v, want unverified", state)
		}
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Errorf("the error took %v: nothing may wait for a store that is known to be down", d)
		}
		if len(st.reserves) != 1 {
			t.Errorf("the store was asked %d times, want once", len(st.reserves))
		}
	})

	t.Run("a request without rules never calls the store", func(t *testing.T) {
		for _, failure := range []string{"refuse", "allow"} {
			st := &fakeStore{reserveErr: errors.New("the counter store is unreachable")}
			ens := &fakeEnsurer{}
			l, _ := periodAdapter(t, nil, st, ens, "refuse", failure)
			res, ref, state, err := l.Reserve(context.Background(), p, est)
			if err != nil || ref != nil || res == nil || state != gateway.LimitStateUnlimited {
				t.Fatalf("%s: %v %v %v %v", failure, res, ref, state, err)
			}
			res.Settle(gateway.LimitUsage{Tokens: 5})
			res.Release()
			if len(st.reserves) != 0 || len(st.settles) != 0 || st.releases != 0 || ens.n() != 0 {
				t.Errorf("%s: the store was called (%d reserves, %d settles, %d releases) or the counters loaded (%d)", failure, len(st.reserves), len(st.settles), st.releases, ens.n())
			}
		}
	})
}

// degradedStore admits every request and marks the reservation as taken from the instance's own counters.
type degradedStore struct{ settled int }

func (s *degradedStore) Reserve(_ context.Context, r limits.Request) (limits.Reservation, *limits.Refusal, error) {
	return limits.Reservation{ID: "res-d", Limits: r.Limits, Amounts: r.Estimate, Degraded: true}, nil, nil
}

func (s *degradedStore) Settle(context.Context, limits.Reservation, limits.Amounts) error {
	s.settled++
	return nil
}

func (s *degradedStore) Release(context.Context, limits.Reservation) error { return nil }
