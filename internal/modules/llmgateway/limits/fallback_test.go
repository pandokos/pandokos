package limits

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// outage makes every call of the fake fail as a timeout, and healthy makes the store answer again with
// the status of a taken reservation (counted is what the period counters of a reserve report: one integer
// per request or token limit, two (micro, rem) per cost limit, in request order).
func outage(f *fakeScripter) {
	f.setHandle(func(fakeCall) (Reply, error) { return Reply{}, context.DeadlineExceeded })
}

func healthy(clk *clock, counted ...int64) func(fakeCall) (Reply, error) {
	return func(c fakeCall) (Reply, error) {
		now := clk.now().UnixMilli()
		switch c.script {
		case "reserve":
			// The answer carries what each period counter counts, and nothing for a request without one.
			periods := 0
			if n, err := strconv.Atoi(c.args[7]); err == nil {
				for i := range n {
					if k := c.args[8+6*i]; k == "p" || k == "c" { // the kind of the limit
						periods++
					}
				}
			}
			return ints(append([]int64{0, now, now + 60_000}, counted[:min(periods, len(counted))]...)...), nil
		case "settle":
			// [0, at, used...]: one integer per period limit (two for a cost) of what the counter counts.
			out := []int64{0, now}
			if n, err := strconv.Atoi(c.args[5]); err == nil {
				for i := range n {
					switch c.args[6+5*i] { // the kind of the limit
					case "p":
						out = append(out, 0)
					case "c":
						out = append(out, 0, 0)
					}
				}
			}
			return ints(out...), nil
		case "beat":
			return replyOf(0, "gen", 0, now, 1, 0, 1), nil
		}
		return ints(0), nil
	}
}

func newFallback(t *testing.T, clk *clock, allow bool) (*Fallback, *Shared, *fakeScripter, *logBuffer) {
	t.Helper()
	s, f, buf := newFakeShared(t, clk, nil)
	fb, err := NewFallback(FallbackOptions{Shared: s, Logger: quietLogger(), Now: clk.now, Horizon: testHorizon, Allow: allow})
	if err != nil {
		t.Fatalf("NewFallback: %v", err)
	}
	return fb, s, f, buf
}

// recoverStore makes the fake healthy again and drives the heartbeat loop with the clock moving until the
// breaker has closed again (three probes and 2 s) or the time is up.
func recoverStore(t *testing.T, s *Shared, f *fakeScripter, clk *clock, h func(fakeCall) (Reply, error)) {
	t.Helper()
	f.setHandle(h)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(20 * time.Second)
	for s.br.state() != breakerClosed {
		if time.Now().After(deadline) {
			t.Fatal("the breaker did not close within 20 s of the store answering again")
		}
		clk.advance(500 * time.Millisecond)
		time.Sleep(200 * time.Millisecond)
	}
}

// classedError is an error of the client of the store with its class, as internal/valkey returns it.
type classedError struct{ msg, class string }

func (e classedError) Error() string { return e.msg }
func (e classedError) Class() string { return e.class }

// TestFallbackStoreFull is the proof of TM-64 that the threat model review of December 2026 added. A store
// that is full under maxmemory-policy noeviction answers a write with an error reply (OOM), which the client
// classes "other": the store answered, so it is not a failure to reach it. With either value of
// limits.on_store_failure the request is refused with an error (the gateway answers 503) and nothing is admitted
// unverified; the breaker stays closed, and the instance does not fall back on its own counters.
func TestFallbackStoreFull(t *testing.T) {
	t.Parallel()
	for _, allow := range []bool{true, false} {
		t.Run(map[bool]string{true: "allow", false: "refuse"}[allow], func(t *testing.T) {
			clk := newClock()
			fb, s, f, _ := newFallback(t, clk, allow)
			f.setHandle(func(fakeCall) (Reply, error) {
				return Reply{}, classedError{msg: "OOM command not allowed when used memory > 'maxmemory'.", class: "other"}
			})
			a := tid(1)
			ls := []Limit{lim(a, SubjectTenant, "", RequestsPerMinute, 100), lim(a, SubjectTenant, "", ConcurrentRequests, 10)}
			for i := range 8 { // more than the five failures that would open the breaker
				res, ref, err := fb.Reserve(context.Background(), periodReq("full-"+strconv.Itoa(i), clk.now(), time.Minute, 0, noCost(), ls...))
				if err == nil || ref != nil || res.ID != "" || res.Degraded {
					t.Fatalf("request %d on a full store: reservation %q (degraded %v), refusal %v, error %v: want an error and nothing admitted", i, res.ID, res.Degraded, ref, err)
				}
				if storeFailure(err) {
					t.Fatalf("request %d: a full store was taken for a store that cannot be reached: %v", i, err)
				}
			}
			if s.br.state() != breakerClosed {
				t.Error("the breaker opened on the answers of a full store")
			}
			if n := len(f.named("reserve")); n != 8 {
				t.Errorf("%d reserve calls reached the store, want 8: each request asks it", n)
			}
		})
	}
}

// TestFallbackAllow is T-1153: section 5.12 with allow and a failing fake. Windows and slots start empty;
// a period counter starts from the last value read; a limit with no value is missing; a reservation settles
// where it was taken; on recovery the local store is dropped and nothing is written to the shared one.
func TestFallbackAllow(t *testing.T) {
	t.Parallel()
	clk := newClock()
	fb, s, f, _ := newFallback(t, clk, true)
	a, b := tid(1), tid(2)
	day := Period{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	daily := perLimit(a, SubjectTenant, "", RequestsPerDay, 5, day)
	rate := lim(a, SubjectTenant, "", RequestsPerMinute, 2)
	conc := lim(a, SubjectTenant, "", ConcurrentRequests, 1)
	ctx := context.Background()

	// The store answers: the request counted 3 of the day (its own included) and is settled.
	f.setHandle(healthy(clk, 3))
	first, ref, err := fb.Reserve(ctx, periodReq("first", day.Start.Add(time.Hour), time.Minute, 0, noCost(), daily))
	if err != nil || ref != nil {
		t.Fatalf("a healthy store: refusal %v, error %v", ref, err)
	}
	if err := fb.Settle(ctx, first, Amounts{}); err != nil {
		t.Fatal(err)
	}
	inShared := len(f.named("reserve"))

	// The store goes away.
	outage(f)
	var local []Reservation
	reserve := func(id string, ls ...Limit) (Reservation, *Refusal, error) {
		return fb.Reserve(ctx, periodReq(id, day.Start.Add(time.Hour), time.Minute, 0, noCost(), ls...))
	}
	for i := range 6 { // the breaker opens after five failures; the sixth is served without waiting
		res, ref, err := reserve("rate-"+string(rune('a'+i)), rate)
		switch {
		case i < 2:
			if err != nil || ref != nil {
				t.Fatalf("rate window, request %d, with the store down: refusal %v, error %v: a window starts empty and has room for 2", i, ref, err)
			}
			local = append(local, res)
		default:
			if err != nil || ref == nil || ref.Limit.Metric != RequestsPerMinute {
				t.Fatalf("rate window, request %d: refusal %v, error %v, want the local window's refusal", i, ref, err)
			}
		}
	}
	if s.br.state() != breakerOpen {
		t.Error("the breaker is still closed after 5 failed calls")
	}
	// Slots start empty: one is free although the shared store held none of them.
	res, ref, err := reserve("slot-1", conc)
	if err != nil || ref != nil {
		t.Fatalf("slot: refusal %v, error %v", ref, err)
	}
	local = append(local, res)
	if _, ref, _ := reserve("slot-2", conc); ref == nil {
		t.Error("a second request got the only slot of a concurrency limit of 1")
	}
	// The period counter counts on from the last value read (3): two more are admitted, then the limit of 5.
	for i := range 2 {
		res, ref, err := reserve("day-"+string(rune('a'+i)), daily)
		if err != nil || ref != nil {
			t.Fatalf("period counter, request %d: refusal %v, error %v: it started from 3 of 5", i, ref, err)
		}
		local = append(local, res)
	}
	if _, ref, err := reserve("day-c", daily); err != nil || ref == nil || ref.Limit.Metric != RequestsPerDay {
		t.Errorf("a third request: refusal %v, error %v, want the limit of the day (3 + 2 = 5)", ref, err)
	}
	// A limit this instance never read a value for is not verified: missing.
	other := perLimit(b, SubjectTenant, "", RequestsPerDay, 5, day)
	if miss := fb.Missing([]Limit{daily, other}); len(miss) != 1 || miss[0].Tenant != b {
		t.Errorf("missing %v, want the limit of the tenant never read", miss)
	}
	if _, _, err := reserve("never", other); !errors.Is(err, ErrNotLoaded) {
		t.Errorf("a period limit with no value: error %v, want ErrNotLoaded (the existing path leaves it out)", err)
	}

	// The store is back. A reservation taken locally settles locally: the shared store is not asked.
	recoverStore(t, s, f, clk, healthy(clk, 9))
	for _, res := range local {
		if err := fb.Settle(ctx, res, Amounts{}); err != nil {
			t.Errorf("settle of a local reservation after recovery: %v", err)
		}
	}
	for _, c := range f.taken() {
		if c.script == "settle" && len(c.args) > 2 && strings.Contains(c.args[2], "slot-1") {
			t.Error("a reservation taken locally was settled in the shared store")
		}
	}
	// Nothing was pushed: the shared store saw only what the instance asks of it as an instance.
	for _, c := range f.taken() {
		switch c.script {
		case "install", "foldapply", "foldend", "foldbegin", "rebase":
			t.Errorf("the script %q was called during the outage or after it: local counts must not be sent", c.script)
		}
	}
	// The local store is dropped: the next request is the shared store's (its answer, not the local count).
	res, ref, err = fb.Reserve(ctx, periodReq("after", day.Start.Add(time.Hour), time.Minute, 0, noCost(), rate))
	if err != nil || ref != nil {
		t.Fatalf("after recovery: refusal %v, error %v: the local window of 2 must be gone", ref, err)
	}
	if n := len(f.named("reserve")); n <= inShared+5 {
		t.Errorf("the request after recovery did not go to the shared store (%d reserve calls)", n)
	}
	_ = fb.Release(ctx, res)
}

// TestDeferredSettles is T-1154: a settle or release that cannot reach the store is kept (at most 10 000,
// each until its reservation expires), sent in order at recovery, dropped and counted at the expiry; "not
// outstanding" is ignored; a reserve whose answer was lost queues a release.
func TestDeferredSettles(t *testing.T) {
	t.Parallel()
	a := tid(1)
	rate := lim(a, SubjectTenant, "", RequestsPerMinute, 1_000_000)
	ctx := context.Background()
	held := func(id string, clk *clock) Reservation {
		return Reservation{ID: id, Limits: []Limit{rate}, Amounts: Amounts{Tokens: 1}, At: clk.now(), Expires: clk.now().Add(time.Minute)}
	}
	settlesOf := func(f *fakeScripter) []fakeCall { return f.named("settle") }

	t.Run("kept and sent in order at recovery", func(t *testing.T) {
		clk := newClock()
		fb, s, f, _ := newFallback(t, clk, false)
		outage(f)
		const n = 50
		for i := range n {
			if err := fb.Settle(ctx, held("req#i1#"+itoa(i), clk), Amounts{Tokens: 1}); err != nil {
				t.Fatalf("a settle that cannot reach the store must be deferred, not fail: %v", err)
			}
		}
		before := len(settlesOf(f))
		recoverStore(t, s, f, clk, healthy(clk))
		deadline := time.Now().Add(5 * time.Second)
		for len(settlesOf(f)) < before+n && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		got := settlesOf(f)[before:]
		if len(got) != n {
			t.Fatalf("%d settles sent at recovery, want %d", len(got), n)
		}
		for i, c := range got {
			if want := "req#i1#" + itoa(i); reservationOf(c) != want {
				t.Fatalf("settle %d is for %q, want %q: they go in the order they were deferred", i, reservationOf(c), want)
			}
		}
	})

	t.Run("bounded, the rest counted and warned once", func(t *testing.T) {
		clk := newClock()
		fb, s, f, buf := newFallback(t, clk, false)
		outage(f)
		for i := range 10_500 {
			_ = fb.Release(ctx, held("req#i1#"+itoa(i), clk))
		}
		before := len(settlesOf(f))
		recoverStore(t, s, f, clk, healthy(clk))
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) && len(settlesOf(f))-before < 10_000 {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		if got := len(settlesOf(f)) - before; got != 10_000 {
			t.Errorf("%d deferred calls sent, want exactly the 10 000 the queue holds", got)
		}
		if n := strings.Count(buf.String(), "limit settles dropped"); n != 1 {
			t.Errorf("the warning \"limit settles dropped\" appeared %d times, want once per recovery", n)
		}
	})

	t.Run("dropped at the reservation's expiry", func(t *testing.T) {
		clk := newClock()
		fb, s, f, buf := newFallback(t, clk, false)
		outage(f)
		_ = fb.Settle(ctx, held("req#i1#gone", clk), Amounts{Tokens: 1})
		clk.advance(2 * time.Minute) // past the reservation's expiry, still down
		_ = fb.Settle(ctx, held("req#i1#kept", clk), Amounts{Tokens: 1})
		before := len(settlesOf(f))
		recoverStore(t, s, f, clk, healthy(clk))
		time.Sleep(300 * time.Millisecond)
		for _, c := range settlesOf(f)[before:] {
			if reservationOf(c) == "req#i1#gone" {
				t.Error("a settle was sent for a reservation that had expired")
			}
		}
		if !strings.Contains(buf.String(), "limit settles dropped") {
			t.Error("the dropped settle was not warned about")
		}
	})

	t.Run("not outstanding is ignored", func(t *testing.T) {
		clk := newClock()
		fb, s, f, buf := newFallback(t, clk, false)
		outage(f)
		_ = fb.Settle(ctx, held("req#i1#1", clk), Amounts{Tokens: 1})
		recoverStore(t, s, f, clk, func(c fakeCall) (Reply, error) {
			if c.script == "settle" {
				return ints(3), nil
			}
			return healthy(clk)(c)
		})
		time.Sleep(300 * time.Millisecond)
		if strings.Contains(buf.String(), `"level":"ERROR"`) || strings.Contains(buf.String(), "limit settle failed") {
			t.Errorf("\"not outstanding\" at a deferred settle was logged as a failure:\n%s", buf.String())
		}
		if n := len(settlesOf(f)); n > 2 {
			t.Errorf("a settle answered \"not outstanding\" was retried (%d calls)", n)
		}
	})

	t.Run("a reserve with a lost answer queues a release", func(t *testing.T) {
		clk := newClock()
		fb, s, f, _ := newFallback(t, clk, false)
		outage(f)
		_, _, err := fb.Reserve(ctx, request("lost", time.Minute, 1, rate))
		if err == nil {
			t.Fatal("a reserve that timed out under refuse was admitted")
		}
		reserved := f.named("reserve")
		if len(reserved) == 0 {
			t.Fatal("no reserve was attempted")
		}
		id := reserved[0].args[1] // ARGV[2]: the reservation ID, counting ARGV from 0 here
		recoverStore(t, s, f, clk, healthy(clk))
		deadline := time.Now().Add(5 * time.Second)
		found := false
		for time.Now().Before(deadline) && !found {
			for _, c := range settlesOf(f) {
				if len(c.args) > 2 && c.args[1] == "r" && c.args[2] == id {
					found = true
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !found {
			t.Errorf("no release of %q was sent at recovery: a reserve whose answer was lost may hold a slot", id)
		}
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

// reservationOf is the reservation ID a call of settle is for: ARGV[3] of settle is the entry
// "<tenant>/<reservation ID>" of the exp set (section 5.4), and the ID is what follows the first slash.
func reservationOf(c fakeCall) string {
	_, id, _ := strings.Cut(c.args[2], "/")
	return id
}

func noCost() pricing.Cost { return pricing.Cost{} }
