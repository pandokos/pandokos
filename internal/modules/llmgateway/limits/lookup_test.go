package limits

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/boundtest"
)

// A caller of the request path waits for the load of the rules only as long as its stage lasts; the load goes on.
func TestWaitForRulesIsBounded(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	c, err := newRuleCache(func(ctx context.Context, _ tenant.ID) (RuleSet, error) {
		select {
		case <-release:
			return RuleSet{}, nil
		case <-ctx.Done():
			return RuleSet{}, ctx.Err()
		}
	}, RuleCacheOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	id, err := tenant.ParseID("0192f0f0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if err := boundtest.Bounded(t, "the rules", func(ctx context.Context) error { _, err := c.Rules(ctx, id); return err }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v, want the deadline", err)
	}
	close(release)
	if _, err := c.Rules(context.Background(), id); err != nil {
		t.Errorf("after the load: %v", err)
	}
}

// A call that has no turn among those that read (lookup.Gate) starts no load of the rules of its tenant.
func TestACallWithoutItsTurnStartsNoLoad(t *testing.T) {
	t.Parallel()
	c, l, _ := newTestRuleCache(t, time.Minute)
	l.gate = make(chan struct{}) // a load that began would still be there
	defer close(l.gate)
	ctx, leave := lookup.NewGate(1).Enter(lookup.Start(context.Background()))
	defer leave()
	ctx, cancel := context.WithDeadline(ctx, time.Now()) // it cannot wait for its turn
	defer cancel()
	if _, err := c.Rules(ctx, tid(1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v, want the deadline", err)
	}
	c.mu.Lock()
	loads := len(c.flights)
	c.mu.Unlock()
	if loads != 0 {
		t.Errorf("%d loads were started for a call that was refused", loads)
	}
}
