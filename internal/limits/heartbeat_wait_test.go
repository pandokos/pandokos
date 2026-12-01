package limits

import (
	"context"
	"strings"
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

// blockUntilDone is a command that never answers: it fails when the context of the call ends.
func blockUntilDone(ctx context.Context, _ []string) (Reply, error) {
	<-ctx.Done()
	return Reply{}, ctx.Err()
}

// callResults records the results the observer is told of, by operation.
type callResults struct {
	mu  sync.Mutex
	got []string
}

func (r *callResults) StoreCall(op, result string, _ time.Duration) {
	r.mu.Lock()
	r.got = append(r.got, op+"/"+result)
	r.mu.Unlock()
}
func (r *callResults) StoreMode(string)     {}
func (r *callResults) StoreGeneration()     {}
func (r *callResults) StoreDeferred(string) {}

func (r *callResults) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.got...)
}

// TestFirstContactOneDeadline: the whole first contact (the beat script and the reads that follow it, INFO
// memory and the members' settings) runs under one deadline, connect_timeout, however long the background wait
// (sprint 8.1, section 5.13): serve listens within about connect_timeout of starting the attempt. The beat
// succeeded, so the store answered: the reads that ran out of time are not failures of the store, they are
// sent again with the next heartbeat, and the warnings they carry are written then.
func TestFirstContactOneDeadline(t *testing.T) {
	t.Parallel()
	c := &ctxScripter{}
	obs := &callResults{}
	l, logs := newLogger()
	s, err := NewShared(SharedOptions{
		Conn: c, Prefix: "pk:1", Instance: "i1", Logger: l, Horizon: testHorizon, Observer: obs,
		Timeout: 300 * time.Millisecond, ConnectTimeout: 400 * time.Millisecond, // background wait 3 s
		Info: EncodeMemberInfo("v1", "d1", map[string]string{"limits.on_store_failure": "refuse"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Two members publish different settings: the first contact reads them (HGETALL) after INFO memory.
	c.setBeat(beatAfter(150*time.Millisecond, 2, 2))
	c.setDo(blockUntilDone)
	took, err := timedBeat(s)
	if err != nil {
		t.Fatalf("a first contact whose beat succeeded failed after %v: %v", took, err)
	}
	if took > 400*time.Millisecond+200*time.Millisecond {
		t.Fatalf("the first contact took %v, want at most about connect_timeout (400 ms)", took)
	}
	if s.Stats().Unreachable {
		t.Fatal("a first contact whose beat succeeded opened the breaker")
	}
	if !strings.Contains(logs.String(), "counter store ready") {
		t.Errorf("no \"counter store ready\" after a beat that succeeded:\n%s", logs.String())
	}
	for _, r := range obs.all() {
		if r != "heartbeat/ok" {
			t.Errorf("a read cut by the deadline of the first contact was counted as %s", r)
		}
	}

	// The store answers the reads now: the next heartbeat sends them again and writes their warnings.
	other := EncodeMemberInfo("v1", "d2", map[string]string{"limits.on_store_failure": "allow"})
	c.setBeat(beatAfter(0, 2, 2))
	c.setDo(func(_ context.Context, cmd []string) (Reply, error) {
		switch cmd[0] {
		case "INFO":
			return Reply{Kind: ReplyString, Str: "# Memory\r\nmaxmemory_policy:allkeys-lru\r\n"}, nil
		case "HGETALL":
			return replyOf("i1", EncodeMemberInfo("v1", "d1", map[string]string{"limits.on_store_failure": "refuse"}), "i2", other), nil
		}
		return Reply{}, nil
	})
	if _, err := timedBeat(s); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if !strings.Contains(out, "counter store may evict keys") {
		t.Errorf("INFO memory was not read again after the first contact ran out of time:\n%s", out)
	}
	if !strings.Contains(out, "installation settings differ") {
		t.Errorf("the members' settings were not read again after the first contact ran out of time:\n%s", out)
	}
	if strings.Count(out, "counter store ready") != 1 {
		t.Errorf("\"counter store ready\" was written %d times, want once:\n%s", strings.Count(out, "counter store ready"), out)
	}
	// INFO memory answered: it is not sent again.
	n := c.count("INFO")
	if _, err := timedBeat(s); err != nil {
		t.Fatal(err)
	}
	if c.count("INFO") != n {
		t.Errorf("INFO memory was sent again after it answered")
	}
}

// TestFirstContactBeatOutOfTime: a beat that alone takes longer than connect_timeout is a failed first contact,
// and nothing follows it.
func TestFirstContactBeatOutOfTime(t *testing.T) {
	t.Parallel()
	c := &ctxScripter{}
	s, logs := newWaitShared(t, c, 300*time.Millisecond, 400*time.Millisecond)
	c.setBeat(beatAfter(time.Second, 2, 2))
	took, err := timedBeat(s)
	if err == nil || took > 400*time.Millisecond+200*time.Millisecond {
		t.Fatalf("a beat of 1 s: err %v after %v, want a failure after about connect_timeout (400 ms)", err, took)
	}
	if !s.Stats().Unreachable {
		t.Fatal("a first contact cut at connect_timeout left the breaker closed")
	}
	if c.count("INFO") != 0 || c.count("HGETALL") != 0 || strings.Contains(logs.String(), "counter store ready") {
		t.Errorf("a failed first contact went on with its reads:\n%s", logs.String())
	}
}

// TestSlowBeatDoesNotMeasureSkew: a beat that had to dial reads the server's time at the end of a long round
// trip, so it cannot bound the skew. With the server's clock equal to the instance's, a first contact and a
// probe after a failure that each take 6 s write no warning and leave the gauge at its previous value; a
// beat that is quick measures again.
func TestSlowBeatDoesNotMeasureSkew(t *testing.T) {
	t.Parallel()
	c := &ctxScripter{}
	s, logs := newWaitShared(t, c, 300*time.Millisecond, 30*time.Second)
	var mu sync.Mutex
	clk := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clk }
	// The server answers with its time read at the end of a call that took d: the same clock as the instance's.
	beat := func(d time.Duration) func(context.Context) (Reply, error) {
		return func(context.Context) (Reply, error) {
			mu.Lock()
			defer mu.Unlock()
			clk = clk.Add(d)
			return replyOf(0, "gen", 0, clk.UnixMilli(), 1, 0, 1), nil
		}
	}
	check := func(what string) {
		t.Helper()
		if got := s.Stats().ClockSkew; got != 0 {
			t.Errorf("%s: skew gauge %v, want 0 (the previous value)", what, got)
		}
		if strings.Contains(logs.String(), "clock differs from the counter store") {
			t.Errorf("%s: spurious clock warning:\n%s", what, logs.String())
		}
	}
	c.setBeat(beat(6 * time.Second))
	if err := s.Beat(context.Background()); err != nil {
		t.Fatal(err)
	}
	check("slow first contact")
	c.setBeat(failNow)
	if err := s.Beat(context.Background()); err == nil {
		t.Fatal("a failing beat succeeded")
	}
	c.setBeat(beat(6 * time.Second))
	if err := s.Beat(context.Background()); err != nil {
		t.Fatal(err)
	}
	check("slow probe")
	// A quick beat measures: the server is 10 s behind.
	c.setBeat(func(context.Context) (Reply, error) {
		mu.Lock()
		defer mu.Unlock()
		return replyOf(0, "gen", 0, clk.Add(-10*time.Second).UnixMilli(), 1, 0, 1), nil
	})
	if err := s.Beat(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.Stats().ClockSkew; got != 10*time.Second {
		t.Errorf("quick beat: skew %v, want 10s", got)
	}
}
