package audit

import (
	"sync"
	"time"
)

// The bounds of a FailureLimiter: how many rows at once and each second, in all and for one share, and how many places
// of all are kept for those that have used less than their share.
const (
	failuresAtOnce    = 60
	failuresPerSecond = 1.0
	shareAtOnce       = failuresAtOnce / 4
	sharePerSecond    = failuresPerSecond / 4
	failuresKept      = failuresAtOnce / 4
	maxShares         = 256 // shares remembered before those that are whole again are forgotten
)

// FailureLimiter bounds how many authentication failures are written to the audit logs: whoever reaches a listener can
// cause them. It is a token bucket with a share for each of those the failures are about. One that has used its share is
// still written while more than the kept places are free, so nothing is lost where nobody else fails, and a flood about
// one leaves room to the others.
type FailureLimiter struct {
	now func() time.Time

	mu     sync.Mutex
	all    failureBucket
	shares map[string]*failureBucket
}

type failureBucket struct {
	tokens float64
	last   time.Time
}

// refill adds what came back since the last time, up to most.
func (b *failureBucket) refill(t time.Time, perSecond, most float64) {
	if d := t.Sub(b.last).Seconds(); d > 0 {
		b.tokens = min(b.tokens+d*perSecond, most)
		b.last = t
	}
}

// NewFailureLimiter returns a limiter with every place free.
func NewFailureLimiter(now func() time.Time) *FailureLimiter {
	return &FailureLimiter{now: now, all: failureBucket{tokens: failuresAtOnce, last: now()}, shares: map[string]*failureBucket{}}
}

// Allow takes a place for a failure about who, and is false when there is none for it. An empty who has no share: it can
// take every place.
func (l *FailureLimiter) Allow(who string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	l.all.refill(t, failuresPerSecond, failuresAtOnce)
	if l.all.tokens < 1 {
		return false
	}
	if who != "" {
		share := l.share(who, t)
		switch {
		case share.tokens >= 1:
			share.tokens--
		case l.all.tokens-1 < failuresKept:
			return false
		}
	}
	l.all.tokens--
	return true
}

// share returns the share of who, refilled. A new one takes a place at once, so there are never many that are not whole.
func (l *FailureLimiter) share(who string, t time.Time) *failureBucket {
	b := l.shares[who]
	if b == nil {
		if len(l.shares) >= maxShares {
			for k, s := range l.shares {
				if s.refill(t, sharePerSecond, shareAtOnce); s.tokens >= shareAtOnce {
					delete(l.shares, k)
				}
			}
		}
		b = &failureBucket{tokens: shareAtOnce, last: t}
		l.shares[who] = b
	}
	b.refill(t, sharePerSecond, shareAtOnce)
	return b
}
