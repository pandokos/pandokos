//nolint:unused // scaffolding: the breaker is written and used by the failing store of sprint 8.1, part C6
package limits

import "sync"

// breakerState is the mode of the breaker: closed (the store is used) or open (no request waits for it).
type breakerState int

const (
	breakerClosed breakerState = iota
	breakerOpen
)

// breaker keeps the mode of a process towards the counter store from changing per request (sprint 8.1,
// section 5.12). Scaffolding: it stays closed.
type breaker struct {
	mu   sync.Mutex
	mode breakerState
}

// allow reports whether a call may go to the store.
func (b *breaker) allow() bool { return b.state() == breakerClosed }

// ok records a call or a probe that succeeded.
func (b *breaker) ok() {}

// failed records a call that failed by timeout or connection, or a heartbeat that failed.
func (b *breaker) failed() {}

// state returns the current mode.
func (b *breaker) state() breakerState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.mode
}
