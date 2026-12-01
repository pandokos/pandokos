package limits

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// TestBreaker is T-1152: the breaker opens after 5 consecutive failures or one failed heartbeat; while
// open nothing waits for the store; a probe is due once a second; it closes after 3 successes and at
// least 2 s open; one callback per change; and a refusal or a script status is not a failure.
func TestBreaker(t *testing.T) {
	t.Parallel()
	newB := func() (*breaker, *clock, *[]breakerState) {
		clk := newClock()
		var changes []breakerState
		return newBreaker(clk.now, func(to breakerState) { changes = append(changes, to) }), clk, &changes
	}

	t.Run("five consecutive failures open it", func(t *testing.T) {
		b, _, changes := newB()
		for i := range 4 {
			if !b.allow() {
				t.Fatalf("closed breaker refused a call after %d failures", i)
			}
			b.failed()
		}
		if b.state() != breakerClosed {
			t.Fatal("open after 4 failures")
		}
		b.ok() // a success breaks the run
		for range 4 {
			b.failed()
		}
		if b.state() != breakerClosed {
			t.Fatal("a success in the middle did not reset the run of failures")
		}
		b.failed()
		if b.state() != breakerOpen || b.allow() {
			t.Fatal("not open after 5 consecutive failures")
		}
		if len(*changes) != 1 || (*changes)[0] != breakerOpen {
			t.Errorf("callbacks %v, want exactly one, to open", *changes)
		}
		b.failed()
		b.failed()
		if len(*changes) != 1 {
			t.Errorf("more failures while open called back again: %v", *changes)
		}
	})

	t.Run("a failed heartbeat opens it at once", func(t *testing.T) {
		b, _, changes := newB()
		b.heartbeatFailed()
		if b.state() != breakerOpen || b.allow() || len(*changes) != 1 {
			t.Errorf("state %v, allow %v, %d callbacks after one failed heartbeat", b.state(), b.allow(), len(*changes))
		}
	})

	t.Run("probes each second", func(t *testing.T) {
		b, clk, _ := newB()
		if b.probeDue() {
			t.Error("a probe is due while the breaker is closed")
		}
		b.heartbeatFailed()
		clk.advance(100 * time.Millisecond)
		first, second := b.probeDue(), b.probeDue()
		if first && second {
			t.Error("two probes within the same instant")
		}
		clk.advance(time.Second)
		if !b.probeDue() {
			t.Error("no probe due a second after the last")
		}
		if b.probeDue() {
			t.Error("a second probe due at once")
		}
		clk.advance(time.Second)
		if !b.probeDue() {
			t.Error("no probe due a second later")
		}
	})

	t.Run("closes after three successes and two seconds", func(t *testing.T) {
		b, clk, changes := newB()
		b.heartbeatFailed()
		clk.advance(500 * time.Millisecond)
		b.ok()
		b.ok()
		b.ok()
		if b.state() != breakerOpen {
			t.Fatal("closed after 3 successes in 0.5 s: it must stay open at least 2 s")
		}
		clk.advance(1700 * time.Millisecond)
		b.ok()
		if b.state() != breakerClosed || !b.allow() {
			t.Fatalf("not closed after 3 successes and 2.2 s: state %v", b.state())
		}
		if len(*changes) != 2 || (*changes)[1] != breakerClosed {
			t.Errorf("callbacks %v, want open then closed", *changes)
		}
	})

	t.Run("a failure while open restarts the successes", func(t *testing.T) {
		b, clk, _ := newB()
		b.heartbeatFailed()
		clk.advance(3 * time.Second)
		b.ok()
		b.ok()
		b.failed()
		b.ok()
		if b.state() != breakerOpen {
			t.Fatal("closed with only one success since the last failure")
		}
		b.ok()
		b.ok()
		if b.state() != breakerClosed {
			t.Fatal("not closed after three successes since the last failure")
		}
	})

	t.Run("flapping gives at most one change per 2 s", func(t *testing.T) {
		b, clk, changes := newB()
		for range 100 {
			b.heartbeatFailed()
			clk.advance(200 * time.Millisecond)
			b.ok()
			b.ok()
			b.ok()
		}
		if got, limit := len(*changes), int(100*200*time.Millisecond/(2*time.Second))*2+2; got > limit {
			t.Errorf("%d changes in 20 s of flapping, at most %d", got, limit)
		}
	})
}

// TestBreakerSeesOnlyFailures is the second half of T-1152: through a Shared, a refusal and a script
// status are not failures however many come, a timeout or a connection error is.
func TestBreakerSeesOnlyFailures(t *testing.T) {
	t.Parallel()
	ls := []Limit{lim(tid(1), SubjectTenant, "", RequestsPerMinute, 30)}
	req := request("r", time.Minute, 1, ls...)

	t.Run("refusals and statuses", func(t *testing.T) {
		s, f, _ := newFakeShared(t, newClock(), nil)
		replies := []Reply{replyOf(1, 1_800_000_000_000, 0, 0, 1000, 1000, 0, 1, 0), replyOf(5), replyOf(2, 1, 0)}
		i := 0
		f.setHandle(func(fakeCall) (Reply, error) { i++; return replies[i%len(replies)], nil })
		for range 30 {
			_, _, _ = s.Reserve(context.Background(), req)
		}
		if s.br.state() != breakerClosed {
			t.Error("the breaker opened on refusals and statuses")
		}
	})

	t.Run("timeouts and connection errors", func(t *testing.T) {
		for name, failure := range map[string]error{
			"timeout":    context.DeadlineExceeded,
			"connection": &net.OpError{Op: "dial", Err: errors.New("connection refused")},
		} {
			s, f, _ := newFakeShared(t, newClock(), nil)
			f.setHandle(func(fakeCall) (Reply, error) { return Reply{}, failure })
			for range 5 {
				_, _, _ = s.Reserve(context.Background(), req)
			}
			if s.br.state() != breakerOpen {
				t.Errorf("%s: the breaker is still closed after 5 failures", name)
			}
			_, _, err := s.Reserve(context.Background(), req)
			if err == nil {
				t.Errorf("%s: a request was served while the breaker is open", name)
			}
			if len(f.named("reserve")) != 5 {
				t.Errorf("%s: a request waited for the store while the breaker is open", name)
			}
		}
	})
}
