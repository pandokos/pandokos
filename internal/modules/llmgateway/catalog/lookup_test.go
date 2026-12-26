package catalog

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

// heldLoader loads when it is released.
type heldLoader struct{ release chan struct{} }

func (l heldLoader) snapshot(ctx context.Context) (*Snapshot, error) {
	select {
	case <-l.release:
		return synthetic(), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l heldLoader) access(ctx context.Context, _ tenant.ID) (TenantAccess, error) {
	select {
	case <-l.release:
		return TenantAccess{}, nil
	case <-ctx.Done():
		return TenantAccess{}, ctx.Err()
	}
}

// A caller of the request path waits for a shared load only as long as its stage lasts; the load goes on, and the
// next caller finds it done. A caller that is cancelled stays cancelled.
func TestWaitForALoadIsBounded(t *testing.T) {
	t.Parallel()
	for name, wait := range map[string]func(context.Context, *Cache) error{
		"the catalogue": func(ctx context.Context, c *Cache) error { _, err := c.Snapshot(ctx); return err },
		"the access":    func(ctx context.Context, c *Cache) error { _, err := c.Access(ctx, tid(1)); return err },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := heldLoader{release: make(chan struct{})}
			c, err := newCache(l, CacheOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), TTL: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			cancelled, cancel := context.WithCancel(lookup.Start(context.Background()))
			cancel()
			if err := wait(cancelled, c); !errors.Is(err, context.Canceled) {
				t.Errorf("a caller that left: %v", err)
			}
			if err := boundtest.Bounded(t, name, func(ctx context.Context) error { return wait(ctx, c) }); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%v, want the deadline", err)
			}
			close(l.release)
			if err := wait(context.Background(), c); err != nil {
				t.Errorf("after the load: %v", err)
			}
		})
	}
}

// A call that has no turn among those that read (lookup.Gate) starts no load of the access of its tenant. The
// catalogue itself is loaded for any call: the ones that read nothing else wait for it too.
func TestACallWithoutItsTurnStartsNoLoad(t *testing.T) {
	t.Parallel()
	l := heldLoader{release: make(chan struct{})}
	c, err := newCache(l, CacheOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ctx, leave := lookup.NewGate(1).Enter(lookup.Start(context.Background()))
	defer leave()
	ctx, cancel := context.WithDeadline(ctx, time.Now()) // it cannot wait for its turn
	defer cancel()
	if _, err := c.Access(ctx, tid(1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the access: %v, want the deadline", err)
	}
	c.mu.Lock()
	loads := len(c.flights)
	c.mu.Unlock()
	if loads != 0 {
		t.Errorf("%d loads of the access were started for a call that was refused", loads)
	}
	close(l.release)
	if _, err := c.Snapshot(context.WithoutCancel(ctx)); err != nil {
		t.Errorf("the catalogue: %v", err)
	}
}
