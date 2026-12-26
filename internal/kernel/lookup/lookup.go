// Package lookup bounds what a call of the request path waits for what it reads before it is forwarded. It is a
// leaf: the gateway, which does not reach the store, imports it.
package lookup

import (
	"context"
	"sync"
	"time"
)

// Timeout bounds what a caller of the request path waits for the reads of one stage of its call: the ones
// that decide whether it is admitted, and then the ones that open its credential. A database that accepts and never
// answers would otherwise hold the call for as long as its caller does.
const Timeout = 5 * time.Second

type allowanceKey struct{}

// allowance is what is left of Timeout for the reads of one stage. The time between two reads is not
// counted: the body of the request is read between them.
type allowance struct {
	mu   sync.Mutex
	left time.Duration
}

func (a *allowance) remaining() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.left
}

func (a *allowance) spend(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.left -= d
}

// Start starts a stage: the reads made with a context derived from the returned one, each through
// Bound, take Timeout in all. It replaces the stage of ctx, if it has one.
func Start(ctx context.Context) context.Context {
	return context.WithValue(ctx, allowanceKey{}, &allowance{left: Timeout})
}

// Bound returns the context of one read, or of one wait for a read that others share: it ends when what is left of
// the stage of ctx is spent, and its error is then context.DeadlineExceeded. The caller calls done when the read
// has returned. The end of ctx keeps its own error. A ctx without a stage is returned as it is. The administration
// starts no stage, so its reads have no bound of this kind, with one exception: the load of a data key that callers
// share starts a stage of its own (vault.Unsealer), for every user of the Unsealer, the administration included.
func Bound(ctx context.Context) (context.Context, context.CancelFunc) {
	a, ok := ctx.Value(allowanceKey{}).(*allowance)
	if !ok {
		return ctx, func() {}
	}
	start := time.Now()
	lctx, cancel := context.WithDeadline(ctx, start.Add(a.remaining()))
	return lctx, sync.OnceFunc(func() {
		cancel()
		a.spend(time.Since(start))
	})
}
