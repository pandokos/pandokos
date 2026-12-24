package live

// The pace of the calls of one provider, so that a run stays under its rate limits.

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Clock is the time as the pace reads it.
type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

// VirtualClock is a clock that does not wait: Sleep adds to the time. A run against the fake provider uses it.
type VirtualClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now is the time the clock has come to.
func (c *VirtualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Sleep moves the clock on and returns at once.
func (c *VirtualClock) Sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Limits is what may be used in any minute. A zero is no limit. Anthropic counts the tokens of input and of
// output apart; OpenAI counts them together and takes the whole limit of output of a call as used.
type Limits struct{ Requests, Input, Output, Total int }

const (
	minute = time.Minute
	// A few answers of a limit one after the other stop the run, so do some more over the whole run, and so does a
	// wait longer than longestWait. Those that answer calls under way at one moment count as one.
	mostInRow   = 4
	mostInAll   = 10
	longestWait = 5 * time.Minute
	// firstWait is the wait after a limit that does not say how long; it doubles each time.
	firstWait = 5 * time.Second
)

// Slot is the room that one call holds in the pace.
type Slot struct {
	start, end        time.Time
	open              bool
	input, out, total int
}

// Pacer says when the next call of a provider may start: no minute holds more than the limits, and the calls
// are spread over the minute.
type Pacer struct {
	clock  Clock
	jitter func() float64

	mu         sync.Mutex
	limits     Limits
	slots      []*Slot
	next, held time.Time // the earliest start by the spread and by what the provider asked
	inRow      int
	limitedAt  time.Time // when the last limit that counted came back
	counted    int       // the limits (429) that counted, over the whole run
	limited    int
	overloaded int
}

// NewPacer makes a pace; jitter gives a number from 0 to 1.
func NewPacer(limits Limits, clock Clock, jitter func() float64) *Pacer {
	return &Pacer{clock: clock, limits: limits, jitter: jitter}
}

// share is the time of a minute that used takes of limit.
func share(used, limit int) time.Duration {
	if limit <= 0 {
		return 0
	}
	return time.Duration(int64(minute) * int64(used) / int64(limit))
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// Acquire waits until a call of this size may start; output is the most tokens its answer may have.
func (p *Pacer) Acquire(input, output int) *Slot {
	for {
		p.mu.Lock()
		now := p.clock.Now()
		at := p.earliest(now, input, output)
		if !at.After(now) {
			s := &Slot{start: now, open: true, input: input, out: output, total: input + output}
			p.slots = append(p.slots, s)
			p.next = p.after(s)
			p.mu.Unlock()
			return s
		}
		p.mu.Unlock()
		p.clock.Sleep(at.Sub(now))
	}
}

// after is when the call after this one may start: once what it holds has had its time, so that no few seconds
// take more of a limit than their part of the minute.
func (p *Pacer) after(s *Slot) time.Time {
	return s.start.Add(max(share(1, p.limits.Requests), share(s.input, p.limits.Input), share(s.out, p.limits.Output),
		share(s.total, p.limits.Total)))
}

// earliest is when the call may start as things are now; a time that is not after now means now.
func (p *Pacer) earliest(now time.Time, input, output int) time.Time {
	// A slot leaves the count a minute after its call ended.
	p.slots = slices.DeleteFunc(p.slots, func(s *Slot) bool { return !s.open && now.Sub(s.end) >= minute })
	at := later(p.next, p.held)
	var starts []time.Time
	var in, out, total int
	var ends []time.Time
	for _, s := range p.slots {
		if now.Sub(s.start) < minute {
			starts = append(starts, s.start)
		}
		in, out, total = in+s.input, out+s.out, total+s.total
		if !s.open {
			ends = append(ends, s.end)
		}
	}
	if n := p.limits.Requests; n > 0 && len(starts) >= n {
		slices.SortFunc(starts, time.Time.Compare)
		at = later(at, starts[len(starts)-n].Add(minute))
	}
	over := func(used, more, limit int) bool { return limit > 0 && used > 0 && used+more > limit }
	// A call that is larger than a limit on its own goes alone in its minute.
	if over(in, input, p.limits.Input) || over(out, output, p.limits.Output) || over(total, input+output, p.limits.Total) {
		if len(ends) == 0 { // every slot is of a call under way
			return later(at, now.Add(time.Second))
		}
		at = later(at, slices.MinFunc(ends, time.Time.Compare).Add(minute))
	}
	return at
}

// Done records what a call used. Zeros mean that nobody knows, and the room held for it stays held.
func (p *Pacer) Done(s *Slot, input, output int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.open, s.end = false, p.clock.Now()
	if input == 0 && output == 0 {
		return
	}
	s.input, s.out, s.total = input, output, max(s.total, input+output)
	// The last call to start says when the next one may; one that used less than it held gives the time back.
	if p.slots[len(p.slots)-1] == s {
		p.next = p.after(s)
	} else {
		p.next = later(p.next, p.after(s))
	}
}

// Hold keeps every call of the provider waiting for that long.
func (p *Pacer) Hold(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.held = later(p.held, p.clock.Now().Add(d))
}

// retryAfter is the wait a provider asks for, 0 when it asks for none.
func retryAfter(h http.Header, now time.Time) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("Retry-After-Ms"), 64); err == nil && ms > 0 {
		return time.Duration(ms * float64(time.Millisecond))
	}
	v := h.Get("Retry-After")
	if s, err := strconv.ParseFloat(v, 64); err == nil && s > 0 {
		return time.Duration(s * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, t.Sub(now))
	}
	return 0
}

var errTooManyLimits = errors.New("too many answers of a limit in a row")

// Limited records an answer of a limit (429) or of an overload (529) and holds the whole provider: for what the
// provider asks, or else for a wait that grows, with some chance in it. A call that started before the last limit
// came back was under way with the one that brought it: it is obeyed and not counted again. A limit that counts
// halves the pace. An error means that the run stops.
func (p *Pacer) Limited(s *Slot, status int, h http.Header) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if status == http.StatusTooManyRequests {
		p.limited++
	} else {
		p.overloaded++
	}
	now := p.clock.Now()
	counts := s.start.After(p.limitedAt)
	if counts {
		p.limitedAt = now
		p.inRow++
		if status == http.StatusTooManyRequests {
			p.counted++
			p.halve()
		}
	}
	wait := retryAfter(h, now)
	switch {
	case h.Get("X-Should-Retry") == "false":
		return errors.New("the provider says not to retry")
	case wait > longestWait:
		return fmt.Errorf("the provider asks to wait %v", wait)
	case p.inRow >= mostInRow:
		return fmt.Errorf("%w: %d", errTooManyLimits, p.inRow)
	case p.counted >= mostInAll:
		return fmt.Errorf("%w or in one run: %d in all", errTooManyLimits, p.counted)
	case wait == 0 && !counts:
		return nil // the hold of the one that counted stands
	case wait == 0:
		wait = time.Duration(float64(firstWait<<(p.inRow-1)) * (1 + p.jitter()))
	}
	p.held = later(p.held, now.Add(wait))
	return nil
}

// halve takes the pace to half, but not under one request a minute and the room of one call.
func (p *Pacer) halve() {
	half := func(limit, least int) int { return max(limit/2, min(limit, least)) } // no limit stays none
	p.limits = Limits{Requests: half(p.limits.Requests, 1), Input: half(p.limits.Input, 10000),
		Output: half(p.limits.Output, outputLimit), Total: half(p.limits.Total, 10000)}
}

// Served records an answer that was not of a limit: the count of limits in a row starts again.
func (p *Pacer) Served() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inRow = 0
}

// Observe reads the headers of a limit that the provider sends with an answer, before any limit is reached: a
// provider that allows less than four times the pace lowers it to a quarter of what it says, and one with less than
// a fifth left holds the calls until it has refilled, a minute at most.
func (p *Pacer) Observe(h http.Header) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock.Now()
	read := func(limit *int, limitName, leftName, resetName string) {
		most, err := strconv.Atoi(h.Get(limitName))
		if err != nil || most <= 0 {
			return
		}
		if lower := max(1, most/4); *limit == 0 || lower < *limit {
			*limit = lower
		}
		left, err := strconv.Atoi(h.Get(leftName))
		if err != nil || left >= most/5 {
			return
		}
		var reset time.Duration
		if t, err := time.Parse(time.RFC3339, h.Get(resetName)); err == nil {
			reset = t.Sub(now)
		} else if reset, err = time.ParseDuration(h.Get(resetName)); err != nil {
			reset = minute
		}
		p.held = later(p.held, now.Add(min(reset, minute)))
	}
	for _, d := range []struct {
		limit *int
		name  string
	}{{&p.limits.Requests, "Requests"}, {&p.limits.Input, "Input-Tokens"}, {&p.limits.Output, "Output-Tokens"}} {
		prefix := "Anthropic-Ratelimit-" + d.name + "-"
		read(d.limit, prefix+"Limit", prefix+"Remaining", prefix+"Reset")
	}
	for _, d := range []struct {
		limit *int
		name  string
	}{{&p.limits.Requests, "Requests"}, {&p.limits.Total, "Tokens"}} {
		read(d.limit, "X-Ratelimit-Limit-"+d.name, "X-Ratelimit-Remaining-"+d.name, "X-Ratelimit-Reset-"+d.name)
	}
}

// Limits is the pace as it is now.
func (p *Pacer) Limits() Limits {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limits
}

// Seen is how many answers of a limit and of an overload came back.
func (p *Pacer) Seen() (limited, overloaded int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limited, p.overloaded
}

// wallClock is the time of the machine.
type wallClock struct{}

func (wallClock) Now() time.Time        { return time.Now() }
func (wallClock) Sleep(d time.Duration) { time.Sleep(d) }
