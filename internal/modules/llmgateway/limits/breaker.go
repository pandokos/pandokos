package limits

import (
	"sync"
	"time"
)

// breakerState is the mode of the breaker: closed (the store is used) or open (no request waits for it).
type breakerState int

const (
	breakerClosed breakerState = iota
	breakerOpen
)

// The numbers of sprint 8.1, section 5.12.
const (
	breakerOpenAfter  = 5 // consecutive failed calls that open it
	breakerCloseAfter = 3 // consecutive successful probes that close it
	breakerMinOpen    = 2 * time.Second
	breakerProbeEvery = time.Second
)

// breaker keeps the mode of a process towards the counter store from changing per request (sprint 8.1,
// section 5.12). It opens after five consecutive calls that failed by timeout or connection, or when a
// heartbeat fails; while open no request waits for the store and a probe may be sent once a second; it closes
// after three consecutive probes that succeeded and at least two seconds open, so that the mode changes at
// most once per two seconds however the store flaps.
type breaker struct {
	mu       sync.Mutex
	mode     breakerState
	now      func() time.Time
	onChange func(to breakerState)

	fails     int       // consecutive failed calls while closed
	oks       int       // consecutive successful probes while open
	openedAt  time.Time // when it last opened
	lastProbe time.Time // when a probe was last handed out, or it opened
	outage    time.Duration
}

// newBreaker returns a closed breaker that reads time from now and calls onChange once per change of mode
// (nil: nobody is told). onChange runs on the goroutine that caused the change, after the breaker's lock is
// released.
func newBreaker(now func() time.Time, onChange func(to breakerState)) *breaker {
	return &breaker{now: now, onChange: onChange}
}

// heartbeatFailed records a heartbeat that failed: the breaker opens at once.
func (b *breaker) heartbeatFailed() {
	b.mu.Lock()
	changed := false
	if b.mode == breakerClosed {
		changed = b.openLocked()
	} else {
		b.oks = 0
	}
	b.mu.Unlock()
	if changed {
		b.told(breakerOpen)
	}
}

// probeDue reports, while the breaker is open, whether a probe may be sent now: at most once a second.
func (b *breaker) probeDue() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.mode != breakerOpen {
		return false
	}
	now := b.now()
	if now.Sub(b.lastProbe) < breakerProbeEvery {
		return false
	}
	b.lastProbe = now
	return true
}

// allow reports whether a call may go to the store.
func (b *breaker) allow() bool { return b.state() == breakerClosed }

// ok records a probe that succeeded (while open, it counts towards closing), or a call that did (while
// closed, it ends a run of failures).
func (b *breaker) ok() {
	b.mu.Lock()
	changed := false
	if b.mode == breakerClosed {
		b.fails = 0
	} else {
		b.oks++
		if b.oks >= breakerCloseAfter && b.now().Sub(b.openedAt) >= breakerMinOpen {
			b.mode = breakerClosed
			b.fails, b.oks = 0, 0
			b.outage = b.now().Sub(b.openedAt)
			changed = true
		}
	}
	b.mu.Unlock()
	if changed {
		b.told(breakerClosed)
	}
}

// callOK records a call that succeeded: it ends a run of failures while closed and counts for nothing while
// open (only a probe closes the breaker).
func (b *breaker) callOK() {
	b.mu.Lock()
	if b.mode == breakerClosed {
		b.fails = 0
	}
	b.mu.Unlock()
}

// failed records a call that failed by timeout or connection.
func (b *breaker) failed() {
	b.mu.Lock()
	changed := false
	if b.mode == breakerClosed {
		b.fails++
		if b.fails >= breakerOpenAfter {
			changed = b.openLocked()
		}
	} else {
		b.oks = 0
	}
	b.mu.Unlock()
	if changed {
		b.told(breakerOpen)
	}
}

// openLocked opens the breaker; the caller holds the lock. It reports whether the mode changed.
func (b *breaker) openLocked() bool {
	if b.mode == breakerOpen {
		return false
	}
	b.mode = breakerOpen
	b.fails, b.oks = 0, 0
	b.openedAt = b.now()
	b.lastProbe = b.openedAt
	return true
}

func (b *breaker) told(to breakerState) {
	if b.onChange != nil {
		b.onChange(to)
	}
}

// state returns the current mode.
func (b *breaker) state() breakerState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.mode
}

// lastOutage is how long the breaker stayed open the last time it closed.
func (b *breaker) lastOutage() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.outage
}
