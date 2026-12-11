package limits

import (
	"context"
	"testing"
	"time"
)

// firstBeat starts the heartbeat of s and returns the first beat call the fake saw.
func firstBeat(t *testing.T, s *Shared, f *fakeScripter) fakeCall {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if c := f.named("beat"); len(c) > 0 {
			return c[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no heartbeat within 5 s of Run")
	return fakeCall{}
}

// TestCutAcrossMembers is T-1155: the cut is the minimum of the folding instance's own safe point and the
// safe points of the live members, truncated to the minute; a safe point uses the instance's own horizon.
func TestCutAcrossMembers(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 17, 12, 7, 33, 0, time.UTC)

	t.Run("the reconciler's cut", func(t *testing.T) {
		cases := []struct {
			name     string
			pending  *time.Time
			minSafe  *time.Time
			horizon  time.Duration
			wantCut  time.Time
			wantNote string
		}{
			{"alone", nil, nil, 12*time.Minute + 30*time.Second, time.Date(2026, 11, 17, 11, 55, 0, 0, time.UTC), "now minus the horizon, to the minute"},
			{"a member behind", nil, ptr(now.Add(-20*time.Minute + 17*time.Second)), 12*time.Minute + 30*time.Second, time.Date(2026, 11, 17, 11, 47, 0, 0, time.UTC), "the member's safe point, truncated"},
			{"a member ahead", nil, ptr(now.Add(-time.Minute)), 12*time.Minute + 30*time.Second, time.Date(2026, 11, 17, 11, 55, 0, 0, time.UTC), "the own safe point"},
			{"own pending behind the member", ptr(now.Add(-30 * time.Minute)), ptr(now.Add(-20 * time.Minute)), 12*time.Minute + 30*time.Second, time.Date(2026, 11, 17, 11, 37, 0, 0, time.UTC), "the oldest of the three"},
			{"the horizon is the instance's own", nil, nil, 2*time.Minute + 3*time.Second, time.Date(2026, 11, 17, 12, 5, 0, 0, time.UTC), "a short horizon of this instance"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				r, err := NewReconciler(ReconcilerOptions{
					Store: Local(newMemoryWith(t, newClock(), nil)), Ledger: &fakeLedger{model: &refModel{}, clk: newClock()},
					Horizon: c.horizon, Interval: testInterval, Logger: quietLogger(), Now: func() time.Time { return now },
					Pending: func() (time.Time, bool) {
						if c.pending == nil {
							return time.Time{}, false
						}
						return *c.pending, true
					},
					MinSafe: func() (time.Time, bool) {
						if c.minSafe == nil {
							return time.Time{}, false
						}
						return *c.minSafe, true
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				if got := r.cut(now); !got.Equal(c.wantCut) {
					t.Errorf("cut %v, want %v (%s)", got, c.wantCut, c.wantNote)
				}
			})
		}
	})

	t.Run("the safe point an instance publishes", func(t *testing.T) {
		clk := newClock()
		clk.t = now
		var pending *time.Time
		s, f, _ := newFakeShared(t, clk, func(o *SharedOptions) {
			o.Horizon = 3*time.Minute + 20*time.Second
			o.Pending = func() (time.Time, bool) {
				if pending == nil {
					return time.Time{}, false
				}
				return *pending, true
			}
		})
		f.setHandle(healthy(clk))
		c := firstBeat(t, s, f)
		// ARGV[3] is the safe point in Unix seconds: min(now - own horizon, the oldest pending start).
		if want := now.Add(-(3*time.Minute + 20*time.Second)).Unix(); c.args[2] != itoa(int(want)) {
			t.Errorf("safe point %s, want now minus this instance's horizon %d", c.args[2], want)
		}

		clk2 := newClock()
		clk2.t = now
		old := now.Add(-40 * time.Minute)
		s2, f2, _ := newFakeShared(t, clk2, func(o *SharedOptions) {
			o.Horizon = 3*time.Minute + 20*time.Second
			o.Pending = func() (time.Time, bool) { return old, true }
		})
		f2.setHandle(healthy(clk2))
		c2 := firstBeat(t, s2, f2)
		if c2.args[2] != itoa(int(old.Unix())) {
			t.Errorf("safe point %s, want the start of the oldest pending record %d", c2.args[2], old.Unix())
		}
	})

	t.Run("MinSafe is what the last heartbeat saw", func(t *testing.T) {
		clk := newClock()
		clk.t = now
		s, f, _ := newFakeShared(t, clk, nil)
		if _, ok := s.MinSafe(); ok {
			t.Error("MinSafe before any heartbeat")
		}
		safe := now.Add(-25 * time.Minute).Unix()
		f.setHandle(func(c fakeCall) (Reply, error) {
			if c.script == "beat" {
				return replyOf(0, "gen", 0, clk.now().UnixMilli(), 2, safe, 1), nil
			}
			return ints(0), nil
		})
		firstBeat(t, s, f)
		deadline := time.Now().Add(2 * time.Second)
		var got time.Time
		var ok bool
		for time.Now().Before(deadline) {
			if got, ok = s.MinSafe(); ok {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !ok || !got.Equal(time.Unix(safe, 0)) {
			t.Errorf("MinSafe %v %v, want %v", got, ok, time.Unix(safe, 0))
		}
	})
}

func ptr[T any](v T) *T { return &v }
