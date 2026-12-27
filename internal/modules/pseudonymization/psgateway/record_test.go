package psgateway

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// deadlineStore notes how long the record of a restoration may take.
type deadlineStore struct {
	Store
	until  time.Time
	tokens int
}

func (d *deadlineStore) RecordRestoration(ctx context.Context, _ tenant.ID, _, _, _, _ string, tokens []string) error {
	d.until, _ = ctx.Deadline()
	d.tokens = len(tokens)
	return ctx.Err()
}

// TestTimeOfARecord: a record of more rows has more time, up to a bound, also when the call has ended.
func TestTimeOfARecord(t *testing.T) {
	for _, c := range []struct {
		tokens int
		want   time.Duration
	}{
		{1, 5 * time.Second}, {200, 5 * time.Second}, {201, 5500 * time.Millisecond}, {2000, 9500 * time.Millisecond},
		{10_000, 29500 * time.Millisecond}, {10_200, 30 * time.Second}, {40_000, 30 * time.Second},
	} {
		store := &deadlineStore{}
		s := newSession(nil)
		s.record = &record{store: store}
		for i := range c.tokens {
			s.written = append(s.written, fmt.Sprintf("<NAME_%d>", i+1))
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		before := time.Now()
		if err := s.End(ctx, true); err != nil || store.tokens != c.tokens {
			t.Fatalf("%d tokens: %d recorded, %v", c.tokens, store.tokens, err)
		}
		// Whatever the machine took, the time began between the two readings of the clock.
		if from := store.until.Add(-c.want); from.Before(before) || from.After(time.Now()) {
			t.Errorf("%d tokens have %v, want %v", c.tokens, store.until.Sub(before), c.want)
		}
	}
}
