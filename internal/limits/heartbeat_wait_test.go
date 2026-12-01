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

// skewRig is a Shared on a fake clock with a Fallback over it, whose heartbeats take a set time and answer a
// set server time, for the rule of the clock skew (sprint 8.1, section 5.6).
type skewRig struct {
	t    *testing.T
	c    *ctxScripter
	s    *Shared
	fb   *Fallback
	logs *logBuffer
	mu   sync.Mutex
	clk  time.Time
}

func newSkewRig(t *testing.T) *skewRig {
	t.Helper()
	r := &skewRig{t: t, c: &ctxScripter{}, clk: time.Unix(1_800_000_000, 0)}
	r.s, r.logs = newWaitShared(t, r.c, 300*time.Millisecond, 30*time.Second)
	r.s.now = func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.clk }
	fb, err := NewFallback(FallbackOptions{Shared: r.s, Logger: quietLogger(), Now: r.s.now, Horizon: testHorizon, Allow: true})
	if err != nil {
		t.Fatal(err)
	}
	r.fb = fb
	return r
}

// beat sends one successful heartbeat that takes d and whose server time makes the estimate e: the server's
// time is taken to be read half way through the call, so the true skew may be anywhere in e plus or minus d/2.
func (r *skewRig) beat(d, e time.Duration) {
	r.t.Helper()
	r.c.setBeat(func(context.Context) (Reply, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		start := r.clk
		r.clk = r.clk.Add(d)
		return replyOf(0, "gen", 0, start.Add(d/2).Add(-e).UnixMilli(), 1, 0, 1), nil
	})
	if err := r.s.Beat(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// atEnd is the estimate of a beat of d against a server whose clock is off ahead of the instance's and that
// reads its time at the end of the call, as one that had to dial does.
func atEnd(d, off time.Duration) time.Duration { return -d/2 - off }

func (r *skewRig) warned() bool {
	return strings.Contains(r.logs.String(), "clock differs from the counter store")
}

func (r *skewRig) ready() bool { return r.fb.Ready(context.Background()) == nil }

func (r *skewRig) gauge(what string, want time.Duration) {
	r.t.Helper()
	if got := r.s.Stats().ClockSkew; got != want {
		r.t.Errorf("%s: skew gauge %v, want the estimate %v", what, got, want)
	}
}

// TestSlowBeatEqualClocks: a beat that had to dial reads the server's time at the end of a long round trip.
// With the server's clock equal to the instance's, a first contact and a probe after a failure that each take
// 6 s give an estimate of -3 s whose uncertainty, 3 s, covers both sides of the 2 s threshold: no warning,
// ready, and the gauge shows the estimate. A quick beat then measures precisely.
func TestSlowBeatEqualClocks(t *testing.T) {
	t.Parallel()
	r := newSkewRig(t)
	r.beat(6*time.Second, atEnd(6*time.Second, 0))
	r.gauge("slow first contact", -3*time.Second)
	if r.warned() || !r.ready() {
		t.Errorf("slow first contact with equal clocks: warned %v, ready %v; want no warning, ready:\n%s", r.warned(), r.ready(), r.logs.String())
	}
	r.c.setBeat(failNow)
	if err := r.s.Beat(context.Background()); err == nil {
		t.Fatal("a failing beat succeeded")
	}
	r.beat(6*time.Second, atEnd(6*time.Second, 0))
	r.gauge("slow probe", -3*time.Second)
	if r.warned() || !r.ready() {
		t.Errorf("slow probe with equal clocks: warned %v, ready %v; want no warning, ready:\n%s", r.warned(), r.ready(), r.logs.String())
	}
	r.beat(0, 10*time.Second)
	r.gauge("quick beat", 10*time.Second)
}

// TestSlowBeatFarClock: a slow first contact with a server 5 minutes ahead is beyond both thresholds whatever
// the true skew within the round trip: a warning and not ready.
func TestSlowBeatFarClock(t *testing.T) {
	t.Parallel()
	r := newSkewRig(t)
	e := atEnd(6*time.Second, 5*time.Minute)
	r.beat(6*time.Second, e)
	r.gauge("slow first contact", e)
	if !r.warned() {
		t.Errorf("a slow first contact 5 min off wrote no warning:\n%s", r.logs.String())
	}
	if r.ready() {
		t.Error("a slow first contact 5 min off left the instance ready")
	}
}

// TestPersistentSlowBeats: against a store that always takes 5 s to answer, an instance 5 minutes off is not
// ready at every beat, and ready again once its clock is fixed, without any quick beat.
func TestPersistentSlowBeats(t *testing.T) {
	t.Parallel()
	r := newSkewRig(t)
	d := 5 * time.Second
	for i := range 3 {
		r.beat(d, atEnd(d, 5*time.Minute))
		if r.ready() {
			t.Fatalf("beat %d of 5 s, 5 min off: ready", i)
		}
	}
	for i := range 3 {
		r.beat(d, atEnd(d, 0))
		r.gauge("slow beat after the fix", -d/2)
		if !r.ready() {
			t.Fatalf("beat %d of 5 s after the clock was fixed: not ready", i)
		}
	}
}

// TestStraddlingBeatKeepsDecision: a beat whose interval, estimate plus or minus half the round trip, covers a
// threshold keeps the previous decision for it; one wholly on a side decides.
func TestStraddlingBeatKeepsDecision(t *testing.T) {
	t.Parallel()
	r := newSkewRig(t)
	r.beat(0, 61*time.Second)
	if r.ready() {
		t.Fatal("a quick beat 61 s off: ready")
	}
	r.beat(6*time.Second, 60*time.Second) // 57 s to 63 s
	r.gauge("straddling beat", 60*time.Second)
	if r.ready() {
		t.Error("a straddling beat made ready an instance that was not")
	}
	r.beat(6*time.Second, 56*time.Second) // 53 s to 59 s: within for certain
	if !r.ready() {
		t.Error("a beat wholly within 60 s left the instance not ready")
	}
	r.beat(6*time.Second, -60*time.Second) // -63 s to -57 s
	if !r.ready() {
		t.Error("a straddling beat made not ready an instance that was ready")
	}
	r.beat(2*time.Second, -62*time.Second) // -63 s to -61 s: beyond for certain
	if r.ready() {
		t.Error("a beat wholly beyond 60 s left the instance ready")
	}
}

// TestStraddlingBeatWarning: the warning follows the same rule with its 2 s threshold.
func TestStraddlingBeatWarning(t *testing.T) {
	t.Parallel()
	r := newSkewRig(t)
	r.beat(0, time.Second)
	r.beat(2*time.Second, 2*time.Second) // 1 s to 3 s
	if r.warned() {
		t.Errorf("a straddling beat after a precise 1 s warned:\n%s", r.logs.String())
	}
	r.beat(2*time.Second, 3500*time.Millisecond) // 2.5 s to 4.5 s: beyond for certain
	if !r.warned() {
		t.Error("a beat wholly beyond 2 s did not warn")
	}
}
