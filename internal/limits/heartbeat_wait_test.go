package limits

import (
	"context"
	"sync"
	"testing"
	"time"
)

// ctxScripter is a Scripter whose answers take time and that honours the context of each call, as the client
// does: a call whose context ends first fails with the context's error.
type ctxScripter struct {
	mu    sync.Mutex
	beat  func(ctx context.Context) (Reply, error)
	do    func(ctx context.Context, cmd []string) (Reply, error)
	calls []string // the scripts and commands sent, in order
}

func (c *ctxScripter) Run(ctx context.Context, s Script, _, _ []string) (Reply, error) {
	c.mu.Lock()
	c.calls = append(c.calls, s.Name)
	h := c.beat
	c.mu.Unlock()
	if s.Name != "beat" || h == nil {
		return ints(0), nil
	}
	return h(ctx)
}

func (c *ctxScripter) Do(ctx context.Context, cmd ...string) (Reply, error) {
	c.mu.Lock()
	c.calls = append(c.calls, cmd[0])
	h := c.do
	c.mu.Unlock()
	if h == nil {
		return Reply{}, nil
	}
	return h(ctx, cmd)
}

func (c *ctxScripter) setBeat(h func(ctx context.Context) (Reply, error)) {
	c.mu.Lock()
	c.beat = h
	c.mu.Unlock()
}

func (c *ctxScripter) setDo(h func(ctx context.Context, cmd []string) (Reply, error)) {
	c.mu.Lock()
	c.do = h
	c.mu.Unlock()
}

func (c *ctxScripter) count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.calls {
		if s == name {
			n++
		}
	}
	return n
}

// beatAfter answers the beat script after d, unless the context of the call ends first; members and digests
// are what the answer reports.
func beatAfter(d time.Duration, members, digests int) func(ctx context.Context) (Reply, error) {
	return func(ctx context.Context) (Reply, error) {
		select {
		case <-time.After(d):
			return replyOf(0, "gen", 0, time.Now().UnixMilli(), members, 0, digests), nil
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		}
	}
}

// failNow is a connection that fails at once.
func failNow(context.Context) (Reply, error) { return Reply{}, context.DeadlineExceeded }

// newWaitShared returns a Shared over c with the request timeout and connect_timeout given.
func newWaitShared(t *testing.T, c *ctxScripter, timeout, connect time.Duration) (*Shared, *logBuffer) {
	t.Helper()
	l, buf := newLogger()
	s, err := NewShared(SharedOptions{
		Conn: c, Prefix: "pk:1", Instance: "i1", Logger: l, Horizon: testHorizon, Timeout: timeout, ConnectTimeout: connect,
		Info: EncodeMemberInfo("v1", "d1", map[string]string{"limits.on_store_failure": "refuse"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, buf
}

// timedBeat sends one heartbeat and returns how long it took and its error.
func timedBeat(s *Shared) (time.Duration, error) {
	start := time.Now()
	err := s.Beat(context.Background())
	return time.Since(start), err
}

// TestHeartbeatWait is the rule of the wait of a heartbeat (sprint 8.1, section 5.12): the first contact waits
// connect_timeout; after a success, a heartbeat that follows a failed one or runs while the breaker is open
// (one that may have to dial again) waits max(background wait, connect_timeout); one whose predecessor
// succeeded waits the background wait, so that the breaker opens as fast as before.
func TestHeartbeatWait(t *testing.T) {
	t.Parallel()
	const slow = 1200 * time.Millisecond // longer than the background wait (1 s), shorter than connect_timeout
	c := &ctxScripter{}
	s, _ := newWaitShared(t, c, 10*time.Millisecond, 1500*time.Millisecond) // background wait max(1 s, 100 ms)

	c.setBeat(beatAfter(slow, 1, 1))
	if took, err := timedBeat(s); err != nil {
		t.Fatalf("a first contact of %v within connect_timeout failed after %v: %v", slow, took, err)
	}

	// The predecessor succeeded: the background wait, and its expiry opens the breaker.
	if took, err := timedBeat(s); err == nil || took < 900*time.Millisecond || took > 1400*time.Millisecond {
		t.Fatalf("a heartbeat after a success: err %v after %v, want a failure after about 1 s", err, took)
	}
	if !s.Stats().Unreachable {
		t.Fatal("a heartbeat that ran out of the background wait left the breaker closed")
	}

	// The predecessor failed and the breaker is open: the probe may dial again, it waits connect_timeout.
	if took, err := timedBeat(s); err != nil {
		t.Fatalf("a probe of %v after a failure (within connect_timeout) failed after %v: %v", slow, took, err)
	}
	// The breaker is still open (three probes close it): the next probe waits connect_timeout too.
	if took, err := timedBeat(s); err != nil {
		t.Fatalf("a probe of %v while the breaker is open failed after %v: %v", slow, took, err)
	}

	// A breaker opened by failed requests while the last heartbeat succeeded: the connection may be gone.
	c2 := &ctxScripter{}
	s2, _ := newWaitShared(t, c2, 10*time.Millisecond, 1500*time.Millisecond)
	c2.setBeat(beatAfter(0, 1, 1))
	if _, err := timedBeat(s2); err != nil {
		t.Fatal(err)
	}
	for range breakerOpenAfter {
		s2.br.failed()
	}
	if !s2.Stats().Unreachable {
		t.Fatal("five failed calls left the breaker closed")
	}
	c2.setBeat(beatAfter(slow, 1, 1))
	if took, err := timedBeat(s2); err != nil {
		t.Fatalf("a probe of %v after failed requests failed after %v: %v", slow, took, err)
	}

	// A connection that fails at once, then one that is slow: the probe after the failure waits connect_timeout.
	c3 := &ctxScripter{}
	s3, _ := newWaitShared(t, c3, 10*time.Millisecond, 1500*time.Millisecond)
	c3.setBeat(beatAfter(0, 1, 1))
	if _, err := timedBeat(s3); err != nil {
		t.Fatal(err)
	}
	c3.setBeat(failNow)
	if _, err := timedBeat(s3); err == nil {
		t.Fatal("a failing connection: the heartbeat succeeded")
	}
	c3.setBeat(beatAfter(slow, 1, 1))
	if took, err := timedBeat(s3); err != nil {
		t.Fatalf("a probe of %v after a failed heartbeat failed after %v: %v", slow, took, err)
	}
}

// TestHeartbeatWaitConnectShorter: when connect_timeout is shorter than the background wait, the first contact
// is cut at connect_timeout (and opens the breaker), and a probe after a failure waits the background wait.
func TestHeartbeatWaitConnectShorter(t *testing.T) {
	t.Parallel()
	c := &ctxScripter{}
	s, _ := newWaitShared(t, c, 150*time.Millisecond, 500*time.Millisecond) // background wait 1.5 s
	c.setBeat(beatAfter(800*time.Millisecond, 1, 1))
	took, err := timedBeat(s)
	if err == nil || took < 400*time.Millisecond || took > 750*time.Millisecond {
		t.Fatalf("a first contact of 800 ms: err %v after %v, want a failure after about connect_timeout (500 ms)", err, took)
	}
	if !s.Stats().Unreachable {
		t.Fatal("a first contact cut at connect_timeout left the breaker closed")
	}
	// Still no success: the next probe is the first contact again.
	if took, err := timedBeat(s); err == nil || took > 750*time.Millisecond {
		t.Fatalf("the second attempt at the first contact: err %v after %v, want a failure after about 500 ms", err, took)
	}
	c.setBeat(beatAfter(0, 1, 1))
	if _, err := timedBeat(s); err != nil {
		t.Fatal(err)
	}
	c.setBeat(failNow)
	_, _ = timedBeat(s)
	c.setBeat(beatAfter(1200*time.Millisecond, 1, 1))
	if took, err := timedBeat(s); err != nil {
		t.Fatalf("a probe of 1.2 s after a failure, within the background wait (1.5 s), failed after %v: %v", took, err)
	}
}
