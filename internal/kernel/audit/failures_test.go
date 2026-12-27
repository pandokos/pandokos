package audit

import (
	"strconv"
	"testing"
	"time"
)

func TestFailureLimiter(t *testing.T) {
	t.Parallel()
	fresh := func() (*FailureLimiter, *time.Time) {
		now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
		return NewFailureLimiter(func() time.Time { return now }), &now
	}
	taken := func(l *FailureLimiter, n int, who string) (got int) {
		for range n {
			if l.Allow(who) {
				got++
			}
		}
		return got
	}

	t.Run("without a name", func(t *testing.T) {
		l, now := fresh()
		if n := taken(l, 100, ""); n != 60 {
			t.Errorf("%d at once, want 60", n)
		}
		*now = now.Add(3 * time.Second)
		if n := taken(l, 100, ""); n != 3 {
			t.Errorf("%d after three seconds, want 3", n)
		}
	})
	t.Run("one leaves room to the others", func(t *testing.T) {
		l, now := fresh()
		if n := taken(l, 100, "a"); n != 45 {
			t.Errorf("%d of one at once, want 45", n)
		}
		if n := taken(l, 100, "b"); n != 15 {
			t.Errorf("%d of another after it, want 15", n)
		}
		// One that does not stop has the seconds the others do not use, and never the room that is kept.
		*now = now.Add(time.Minute)
		one, other := 0, 0
		for s := range 600 {
			*now = now.Add(time.Second)
			one += taken(l, 5, "a")
			if s%10 == 0 {
				other += taken(l, 1, "b")
			}
		}
		if other != 60 {
			t.Errorf("%d of 60 of the other while one does not stop", other)
		}
		if one < 500 {
			t.Errorf("%d in ten minutes of the one that does not stop, want what the other leaves", one)
		}
	})
	t.Run("alone it has every second", func(t *testing.T) {
		l, now := fresh()
		for s := range 300 {
			*now = now.Add(time.Second)
			if !l.Allow("a") {
				t.Fatalf("second %d", s)
			}
		}
	})
	t.Run("the shares that are whole are forgotten", func(t *testing.T) {
		l, now := fresh()
		for i := range 5000 {
			*now = now.Add(time.Second)
			if !l.Allow(strconv.Itoa(i)) {
				t.Fatalf("name %d", i)
			}
		}
		if n := len(l.shares); n > maxShares {
			t.Errorf("%d shares are remembered", n)
		}
	})
}
