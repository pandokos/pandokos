package outbox

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// claims records the claims of a slots under the clock of a synctest bubble.
type claims struct {
	at   []time.Duration // when, since the start
	free []int           // for how many slots
}

func (c *claims) note(start time.Time, free int) int {
	c.at, c.free = append(c.at, time.Since(start)), append(c.free, free)
	return len(c.at)
}

// With nothing due there is one claim for each interval, and a round that ends while others wait for nothing is no
// reason for one more.
func TestSlotsClaimOncePerIntervalWhenNothingIsDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var c claims
		sleeps := func(d time.Duration) round {
			return func(context.Context) (bool, error) { time.Sleep(d); return false, nil }
		}
		s := slots{n: 4, interval: time.Second, over: func(error, bool) {}, claim: func(_ context.Context, free int) ([]round, bool, error) {
			if c.note(start, free) == 1 { // three of the four asked for; they end at different times
				return []round{sleeps(100 * time.Millisecond), sleeps(200 * time.Millisecond), sleeps(5500 * time.Millisecond)}, false, nil
			}
			return nil, false, nil
		}}
		ctx, cancel := context.WithTimeout(t.Context(), 10500*time.Millisecond)
		defer cancel()
		s.run(ctx)
		if len(c.at) != 11 {
			t.Fatalf("%d claims in 10.5 s, at %v, want one at the start and one for each second", len(c.at), c.at)
		}
		for i, at := range c.at {
			if at != time.Duration(i)*time.Second {
				t.Errorf("claim %d at %v", i, at)
			}
		}
		if c.free[1] != 3 || c.free[10] != 4 {
			t.Errorf("the claims asked for %v, want the free slots", c.free)
		}
	})
}

// A slot that frees up is used at once while there is more work, and a failed claim waits for the interval.
func TestSlotsClaimAtOnceWhileThereIsWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var c claims
		var failures []error
		var oldest []bool
		broken := errors.New("broken")
		sleeps := func(d time.Duration, left bool) round {
			return func(context.Context) (bool, error) { time.Sleep(d); return left, nil }
		}
		s := slots{n: 2, interval: time.Hour, claim: func(_ context.Context, free int) ([]round, bool, error) {
			switch c.note(start, free) {
			case 1:
				return []round{sleeps(time.Minute, false), sleeps(time.Second, false)}, true, nil
			case 2: // the slot of the short round; the long one is still open
				return []round{sleeps(time.Second, true)}, false, nil // it leaves work
			default:
				return nil, false, broken
			}
		}, over: func(err error, first bool) { failures, oldest = append(failures, err), append(oldest, first) }}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
		defer cancel()
		s.run(ctx)
		want := []time.Duration{0, time.Second, 2 * time.Second}
		if len(c.at) != len(want) {
			t.Fatalf("claims at %v, want %v", c.at, want)
		}
		for i := range want {
			if c.at[i] != want[i] || i > 0 && c.free[i] != 1 {
				t.Errorf("claim %d at %v for %d slots, want %v for 1", i+1, c.at[i], c.free[i], want[i])
			}
		}
		// The second and the third pass are over before the first, which holds the long round.
		if len(failures) != 3 || failures[0] != nil || !errors.Is(failures[1], broken) || failures[2] != nil || oldest[0] || oldest[1] || !oldest[2] {
			t.Errorf("the passes ended with %v, oldest %v", failures, oldest)
		}
	})
}
