package outbox

import (
	"context"
	"slices"
	"time"
)

// roundShare is how long a round may start requests. It bounds how long a slow receiver keeps a slot: this share and
// the requests in flight at its end, which last the delivery timeout at most. It does not grow with that timeout: the
// first requests of a round start at once, so a round makes progress however slow the receiver is, and a longer share
// would only let slow receivers hold the slots for longer. What a round did not send stays after the cursor.
const roundShare = 10 * time.Second

// slots runs rounds, each in a slot of its own, and claims work for the slots that are free: a slow round delays no
// other. One goroutine, the caller of run, claims and counts; every round has its own.
type slots struct {
	n        int
	interval time.Duration // from a claim that found less than it asked for to the next one
	once     bool          // run ends when nothing more was found and the rounds are over
	// claim takes work for up to free slots and returns the rounds to start now. more says that it found all it asked
	// for, so that there may be work left.
	claim func(ctx context.Context, free int) (rounds []round, more bool, err error)
	// over is called when a pass is over: a claim that ended and the rounds it started. err is the first failure of
	// them. oldest says that no pass that began before it is still open.
	over func(err error, oldest bool)
}

// round delivers to one receiver. left says that it left work that is due now.
type round func(ctx context.Context) (left bool, err error)

type pass struct {
	rounds int // still open
	err    error
}

type roundEnd struct {
	pass *pass
	left bool
	err  error
}

// run claims and starts rounds until ctx ends (or, with once, until there is no more work). It returns when every round
// is over.
//
// It claims when a slot is free and there may be work: the last claim found all it asked for, or a round left work, or
// the interval has passed. A slot that frees up is otherwise no reason to claim.
func (s *slots) run(ctx context.Context) {
	var (
		free  = s.n
		ended = make(chan roundEnd, s.n)
		open  []*pass // in the order of their claims
		look  = true
		done  = ctx.Done()
		timer = time.NewTimer(s.interval)
	)
	defer timer.Stop()
	finish := func(p *pass) {
		i := slices.Index(open, p)
		open = slices.Delete(open, i, i+1)
		s.over(p.err, i == 0)
	}
	take := func(e roundEnd) {
		free++
		look = look || e.left && !s.once
		if e.pass.err == nil {
			e.pass.err = e.err
		}
		if e.pass.rounds--; e.pass.rounds == 0 {
			finish(e.pass)
		}
	}
	for {
		if look && free > 0 && ctx.Err() == nil {
			rounds, more, err := s.claim(ctx, free)
			look = more && err == nil
			timer.Reset(s.interval)
			p := &pass{rounds: len(rounds), err: err}
			open = append(open, p)
			free -= len(rounds)
			for _, r := range rounds {
				go func() {
					left, err := r(ctx)
					ended <- roundEnd{pass: p, left: left, err: err}
				}()
			}
			if len(rounds) == 0 {
				finish(p)
			}
		}
		if free == s.n && (s.once || ctx.Err() != nil) {
			return
		}
		select {
		case e := <-ended:
			take(e)
			for len(ended) > 0 { // one claim for all the slots that are free now
				take(<-ended)
			}
		case <-timer.C:
			look = look || !s.once
		case <-done:
			done = nil // the rounds end by themselves: their context is the same
		}
	}
}
