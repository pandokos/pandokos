package resolver_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/limitstest"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// The service accounts of the rig: the ledger takes only UUIDs as principal IDs.
const (
	rigSA1 = "00000000-0000-4000-8000-000000001001"
	rigSA2 = "00000000-0000-4000-8000-000000001002"
)

// rig is n instances of the gateway's limits (each with its own Shared store, and a Fallback over it) on one
// test Valkey prefix, one database, and one proxy that every store connects through.
type rig struct {
	t     *testing.T
	d     *dbtest.Database
	srv   *valkeytest.Server
	proxy *valkeytest.Proxy
	tn    tenant.ID
	other tenant.ID // a tenant with no rule
	reals []*limitstest.Real
	logs  []*logSink
	led   limits.Ledger
}

type rigOpts struct {
	failure                       string // on_store_failure
	rules                         []limits.Rule
	n                             int
	ttl, horizon, interval, timeo time.Duration
}

func newRig(t *testing.T, o rigOpts) *rig {
	t.Helper()
	if o.n == 0 {
		o.n = 1
	}
	if o.horizon == 0 {
		o.horizon, o.interval = 3*time.Second, time.Second
	}
	r := &rig{t: t, d: dbtest.NewMigrated(t), srv: valkeytest.New(t)}
	r.proxy = valkeytest.NewProxy(t, r.srv.Addr())
	r.tn, r.other = r.d.SeedTenant(t, "store-a"), r.d.SeedTenant(t, "store-b")
	r.led = limits.NewLedger(r.d.Open(t, store.RoleWorker))
	for i := range o.n {
		sink := &logSink{}
		r.logs = append(r.logs, sink)
		r.reals = append(r.reals, limitstest.NewWith(t, limitstest.Options{
			Rules:  map[tenant.ID][]limits.Rule{r.tn: o.rules},
			Ledger: r.led, Logs: sink, OnStoreFailure: o.failure, Horizon: o.horizon, Interval: o.interval,
			Shared: r.srv, Proxy: r.proxy, Instance: "rig-" + strconv.Itoa(i), TTL: o.ttl, Timeout: o.timeo,
		}))
	}
	// The rig reads the tenant's counter of the current day (counter): a test that ran across midnight would
	// read the new day's, which no request created. Near the end of the day, the rig starts in the next one.
	if left := time.Until(r.counter().Period.End); left < 3*time.Minute {
		time.Sleep(left + time.Second)
	}
	return r
}

func (r *rig) estimate(id string) gateway.LimitEstimate {
	return gateway.LimitEstimate{RequestID: id, InputTokens: 10, OutputTokens: 10, Start: time.Now()}
}

// reserve sends one request of the tenant with rules to instance i.
func (r *rig) reserve(i int, id string) (gateway.Reservation, *gateway.LimitRefusal, gateway.LimitState, error) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return r.reals[i].Reserve(ctx, limitPrincipal(r.tn, rigSA1, "key-1", ""), r.estimate(id))
}

// reserveOther sends one request of the tenant without a rule.
func (r *rig) reserveOther(i int, id string) (gateway.Reservation, *gateway.LimitRefusal, gateway.LimitState, error) {
	r.t.Helper()
	return r.reals[i].Reserve(context.Background(), limitPrincipal(r.other, rigSA2, "key-2", ""), r.estimate(id))
}

// served makes one request and its record: reserve, settle, and a usage row in the ledger.
func (r *rig) served(i int, id string) bool {
	r.t.Helper()
	ok, _ := r.serve(i, id)
	return ok
}

// serve is served that also returns the state of the admission.
func (r *rig) serve(i int, id string) (bool, gateway.LimitState) {
	r.t.Helper()
	res, ref, state, err := r.reserve(i, id)
	if err != nil || ref != nil {
		return false, state
	}
	res.Settle(gateway.LimitUsage{Tokens: 20})
	r.d.SeedUsage(r.t, r.tn, dbtest.UsageRow{StartedAt: time.Now().Add(-time.Millisecond), PrincipalID: rigSA1, KeyID: "key-1", InputTokens: 20})
	return true, state
}

// counter is the daily request counter of the tenant as the stores see it.
func (r *rig) counter() limits.Limit {
	real := r.reals[0]
	return limits.Limit{Tenant: r.tn, Subject: limits.SubjectTenant, Metric: limits.RequestsPerDay, Max: 1000, Level: limits.LevelTenant,
		Period: real.Calendar.Of(limits.PerDay, real.Now())}
}

func (r *rig) counted(i int) int64 {
	r.t.Helper()
	a, ok, err := r.reals[i].Store.Counted(context.Background(), r.counter())
	if err != nil || !ok {
		r.t.Fatalf("instance %d: counted: %v %v", i, ok, err)
	}
	return a.N
}

// storeEmpty reports whether the store answered and holds no reservation. Unlike Real.Outstanding, which
// reads 0 when the store cannot be reached, an unreachable store (the breaker still open after a cut) is
// not empty: the check must not pass before the store is in use again.
func (r *rig) storeEmpty() bool {
	n, err := r.reals[0].Store.Outstanding(context.Background())
	return err == nil && n == 0
}

func (r *rig) ledgerCount() int64 {
	r.t.Helper()
	l := r.counter()
	rows, err := r.led.Usage(context.Background(), r.tn, l.Period.Start, l.Period.End, l.Period.End)
	if err != nil {
		r.t.Fatal(err)
	}
	return limits.Sum(l, rows).N
}

func (r *rig) waitFor(d time.Duration, what string, f func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(d)
	for !f() {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out after %v waiting for %s", d, what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (r *rig) tick() {
	for _, real := range r.reals {
		real.Tick(context.Background())
	}
}

func behaviours(t *testing.T, f func(t *testing.T, failure string)) {
	for _, failure := range []string{"refuse", "allow"} {
		t.Run(failure, func(t *testing.T) { t.Parallel(); f(t, failure) })
	}
}

var concurrency1 = periodRule("r-conc", limits.ConcurrentRequests, 2, "", "", "")
var perDay = periodRule("r-day", limits.RequestsPerDay, 1000, "", "", "")

// TestStoreDownBeforeReserve is T-1178: section 5.12, row 1, in both behaviours: unreachable before the
// reserve. A tenant without rules is served in both.
func TestStoreDownBeforeReserve(t *testing.T) {
	t.Parallel()
	behaviours(t, func(t *testing.T, failure string) {
		// A store that is down refuses at once: the timeout is only for the healthy one, on a machine at work.
		r := newRig(t, rigOpts{failure: failure, rules: []limits.Rule{concurrency1, perDay}, timeo: 2 * time.Second})
		if !r.served(0, "warm") {
			t.Fatal("a healthy store did not admit")
		}
		r.proxy.Set(valkeytest.Refuse)
		var held []gateway.Reservation
		for i := range 6 {
			start := time.Now()
			res, ref, state, err := r.reserve(0, "down-"+strconv.Itoa(i))
			if d := time.Since(start); i >= 3 && d > 100*time.Millisecond {
				t.Errorf("%s: request %d took %v with the breaker open: it must fail fast", failure, i, d)
			}
			if failure == "refuse" {
				if err == nil || res != nil {
					t.Fatalf("refuse, request %d: reservation %v, error %v: a request with limits is refused (503) while the store is down", i, res, err)
				}
				if state != gateway.LimitStateUnverified {
					t.Errorf("refuse: state %v, want unverified", state)
				}
				continue
			}
			// allow: this instance's own counters, unverified; its concurrency limit of 2 holds.
			switch {
			case i < 2:
				if err != nil || ref != nil || state != gateway.LimitStateUnverified {
					t.Fatalf("allow, request %d: refusal %v, state %v, error %v: want admitted, unverified", i, ref, state, err)
				}
				held = append(held, res)
			default:
				if err != nil || ref == nil || ref.Metric != string(limits.ConcurrentRequests) {
					t.Errorf("allow, request %d: reservation %v, refusal %v, error %v: the local concurrency limit of 2 must refuse", i, res, ref, err)
				}
			}
		}
		for _, h := range held {
			h.Release()
		}
		// A tenant without rules never touches the store.
		for i := range 3 {
			res, ref, state, err := r.reserveOther(0, "other-"+strconv.Itoa(i))
			if err != nil || ref != nil || res == nil || state != gateway.LimitStateUnlimited {
				t.Fatalf("%s: a tenant without rules: %v %v %v %v", failure, res, ref, state, err)
			}
			res.Settle(gateway.LimitUsage{Tokens: 1})
		}
	})
}

// TestStoreDownBeforeSettle is T-1179: row 2: the slot is free at recovery, not at its expiry; the request is
// settled once; an outage longer than the lifetime ends in expiry and no double count.
func TestStoreDownBeforeSettle(t *testing.T) {
	t.Parallel()
	behaviours(t, func(t *testing.T, failure string) {
		t.Run("settled at recovery", func(t *testing.T) {
			r := newRig(t, rigOpts{failure: failure, rules: []limits.Rule{periodRule("r-conc", limits.ConcurrentRequests, 1, "", "", ""), perDay}, ttl: time.Hour, timeo: 200 * time.Millisecond})
			res, ref, _, err := r.reserve(0, "held")
			if err != nil || ref != nil {
				t.Fatalf("held: %v %v", ref, err)
			}
			r.proxy.Set(valkeytest.Cut)
			res.Settle(gateway.LimitUsage{Tokens: 20}) // the store cannot be reached: deferred
			if strings.Contains(r.logs[0].String(), "limit settle failed") {
				t.Error("a settle that could not reach the store was reported as a failure: it is deferred")
			}
			r.proxy.Set(valkeytest.Pass)
			// The lifetime is an hour: only the deferred settle can free the slot, and it does at recovery.
			r.waitFor(20*time.Second, "the slot to be free again at recovery", func() bool {
				res2, ref2, _, err2 := r.reserve(0, "next")
				if err2 == nil && ref2 == nil {
					res2.Release()
					return true
				}
				return false
			})
			r.waitFor(30*time.Second, "the store to answer and hold no reservation", r.storeEmpty)
			r.d.SeedUsage(t, r.tn, dbtest.UsageRow{StartedAt: time.Now().Add(-time.Second), PrincipalID: rigSA1, KeyID: "key-1", InputTokens: 20})
			if n := r.counted(0); n != 1 {
				t.Errorf("the request counts %d in the period counter, want it settled once (1)", n)
			}
		})

		t.Run("an outage longer than the generation's lifetime", func(t *testing.T) {
			// Nobody renews the generation while the store cannot be reached: after 15 s it lapses and the data
			// stays. The deferred settle is "not outstanding" (the ledger holds the request), and still frees the
			// slot at recovery, not at the reservation's expiry an hour later.
			r := newRig(t, rigOpts{failure: failure, rules: []limits.Rule{periodRule("r-conc", limits.ConcurrentRequests, 1, "", "", ""), perDay}, ttl: time.Hour, timeo: 200 * time.Millisecond})
			res, ref, _, err := r.reserve(0, "held")
			if err != nil || ref != nil {
				t.Fatalf("held: %v %v", ref, err)
			}
			r.proxy.Set(valkeytest.Cut)
			res.Settle(gateway.LimitUsage{Tokens: 20}) // deferred
			time.Sleep(17 * time.Second)               // longer than the generation's lifetime of 15 s
			r.proxy.Set(valkeytest.Pass)
			r.waitFor(20*time.Second, "the slot to be free again at recovery", func() bool {
				res2, ref2, _, err2 := r.reserve(0, "next")
				if err2 == nil && ref2 == nil {
					res2.Release()
					return true
				}
				return false
			})
			r.waitFor(30*time.Second, "the store to answer and hold no reservation", r.storeEmpty)
			// The new generation has no counter until a request loads it (under allow the next request may have
			// been admitted locally): when there is one, it never counts the request twice.
			if a, ok, err := r.reals[0].Store.Counted(context.Background(), r.counter()); err != nil || (ok && a.N > 1) {
				t.Errorf("the period counter holds %d (%v): never a double count", a.N, err)
			}
		})

		t.Run("an outage longer than the lifetime", func(t *testing.T) {
			r := newRig(t, rigOpts{failure: failure, rules: []limits.Rule{periodRule("r-conc", limits.ConcurrentRequests, 1, "", "", ""), perDay}, ttl: 2 * time.Second, timeo: 200 * time.Millisecond})
			res, ref, _, err := r.reserve(0, "held")
			if err != nil || ref != nil {
				t.Fatalf("held: %v %v", ref, err)
			}
			r.proxy.Set(valkeytest.Cut)
			res.Settle(gateway.LimitUsage{Tokens: 20})
			time.Sleep(3 * time.Second) // past the reservation's expiry
			r.proxy.Set(valkeytest.Pass)
			r.waitFor(20*time.Second, "the slot to be free by expiry", func() bool {
				res2, ref2, _, err2 := r.reserve(0, "next")
				if err2 == nil && ref2 == nil {
					res2.Release()
					return true
				}
				return false
			})
			// A sweep while the breaker is still open reaches nothing: sweep again until the store answers.
			r.waitFor(15*time.Second, "the expired reservation to be released", func() bool { r.reals[0].Sweep(); return r.storeEmpty() })
			if n := r.counted(0); n != 0 {
				t.Errorf("the period counter holds %d after an expiry with no settle: nothing was recorded, so 0; never a double count", n)
			}
		})
	})
}

// TestStoreSlow is T-1180: row 3: the call returns within the timeout plus 50 ms; the breaker opens; the
// reserve whose answer was lost is released.
func TestStoreSlow(t *testing.T) {
	// Not parallel: it asserts wall-clock bounds, and the other tests of the package, which keep the CPU
	// busy under -race, do not run while a test that is not parallel does.
	const timeout = 200 * time.Millisecond
	r := newRig(t, rigOpts{failure: "refuse", rules: []limits.Rule{periodRule("r-conc", limits.ConcurrentRequests, 1, "", "", "")}, ttl: time.Hour, timeo: timeout})
	if res, ref, _, err := r.reserve(0, "warm"); err != nil || ref != nil {
		t.Fatalf("warm: %v %v", ref, err)
	} else {
		res.Release()
	}
	// The server answers, but later than the timeout: the reserve took effect and its answer is lost.
	r.proxy.Set(valkeytest.Delay(timeout * 3))
	start := time.Now()
	res, _, _, err := r.reserve(0, "slow")
	if d := time.Since(start); d > timeout+50*time.Millisecond {
		t.Errorf("a slow store held the call for %v, want at most the timeout plus 50 ms (%v)", d, timeout+50*time.Millisecond)
	}
	if err == nil || res != nil {
		t.Fatalf("a call past the timeout: reservation %v, error %v", res, err)
	}
	// More calls fail until the breaker opens. Five consecutive failures open it, but the queued release of
	// the lost reserve is a background call, which waits ten times longer and may succeed against a store
	// that answers late: that ends a run of failures, so the number of calls it takes is not fixed.
	r.waitFor(30*time.Second, "the breaker to open", func() bool {
		_, _, _, _ = r.reserve(0, "slow-again")
		return r.reals[0].Shared.Stats().Unreachable
	})
	start = time.Now()
	if _, _, _, err := r.reserve(0, "fast-fail"); err == nil || time.Since(start) > 30*time.Millisecond {
		t.Errorf("with the breaker open the call took %v, error %v: it must fail fast", time.Since(start), err)
	}
	r.proxy.Set(valkeytest.Pass)
	// The slot the lost reserve took is returned by the release queued for it, long before its lifetime of an hour.
	r.waitFor(30*time.Second, "the lost reserve to be released", func() bool { return r.reals[0].Outstanding() == 0 })
	r.waitFor(30*time.Second, "the store to be used again", func() bool {
		res, ref, _, err := r.reserve(0, "after")
		if err == nil && ref == nil {
			res.Release()
			return true
		}
		return false
	})
}

// TestStoreRestartedEmpty is T-1181: row 4: the store restarted empty (and the generation lost), in both
// behaviours, with the bounds of section 5.7: windows and slots start empty, period counters are loaded from
// the ledger.
func TestStoreRestartedEmpty(t *testing.T) {
	t.Parallel()
	behaviours(t, func(t *testing.T, failure string) {
		rate := periodRule("r-rate", limits.RequestsPerMinute, 2, "", "", "")
		slot := periodRule("r-conc", limits.ConcurrentRequests, 1, "", "", "")
		day := periodRule("r-day", limits.RequestsPerDay, 7, "", "", "")
		r := newRig(t, rigOpts{failure: failure, rules: []limits.Rule{rate, slot, day}, ttl: time.Hour})
		now := time.Now()
		// Five requests of the day are in the ledger: all after the start of the day (UTC, the zone of the rig),
		// also in the first minutes after midnight, when "five minutes ago" is the day before.
		sinceMidnight := now.Sub(now.UTC().Truncate(24 * time.Hour))
		for i := range 5 {
			r.d.SeedUsage(t, r.tn, dbtest.UsageRow{StartedAt: now.Add(-min(time.Duration(i+1)*time.Minute, sinceMidnight*time.Duration(i+1)/6)), PrincipalID: rigSA1, KeyID: "key-1", InputTokens: 1})
		}
		first, ref, _, err := r.reserve(0, "first")
		if err != nil || ref != nil {
			t.Fatalf("first: %v %v", ref, err)
		}
		second, ref, _, err := r.reserve(0, "second") // the slot is taken
		if ref == nil || err != nil {
			t.Fatalf("second: the slot of 1 must be taken: %v %v", ref, err)
		}
		_ = second

		for _, how := range []string{"wiped", "generation lost"} {
			t.Run(how, func(t *testing.T) {
				if how == "wiped" {
					r.srv.Wipe(t)
				} else {
					r.srv.DropGeneration(t)
				}
				r.waitFor(15*time.Second, "the new generation", func() bool { return r.reals[0].Shared.Stats().GenerationChanges >= 1 })
				// The slot of the first request is not counted any more: up to twice the limit while it is in flight.
				res, ref, _, err := r.reserve(0, "after-"+how)
				if err != nil || ref != nil {
					t.Fatalf("the slot taken before the loss counts no more, so a request is admitted: %v %v", ref, err)
				}
				res.Release()
				// The period counter is reloaded from the ledger: 5 rows, and the limit of 7 holds.
				if n := r.counted(0); n < 5 || n > 6 {
					t.Errorf("the period counter after the reload holds %d, want the 5 of the ledger (plus what is in flight)", n)
				}
			})
		}
		// The settle of a reservation taken before the loss changes nothing: it is not outstanding.
		first.Settle(gateway.LimitUsage{Tokens: 1})
		if n := r.counted(0); n > 6 {
			t.Errorf("a settle in flight when the store lost its data changed the counter to %d", n)
		}
	})
}

// TestStoreRecoveryNoDoubleCount is T-1182: row 5: traffic on three stores through an outage with allow;
// after recovery, the horizon and an interval every counter equals the ledger; meanwhile the undercount is at
// most what the outage admitted; and the key space shows no write of a local count.
func TestStoreRecoveryNoDoubleCount(t *testing.T) {
	t.Parallel()
	r := newRig(t, rigOpts{failure: "allow", rules: []limits.Rule{perDay}, n: 3, timeo: 200 * time.Millisecond})
	// Healthy: 30 requests, made together so that the one pipelined connection of the store's client has calls
	// in flight when the outage cuts it.
	var wg sync.WaitGroup
	var refused atomic.Int32
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := r.serve(i%3, "pre-"+strconv.Itoa(i)); !ok {
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := refused.Load(); n != 0 {
		t.Fatalf("%d of 30 requests were not admitted by a healthy store", n)
	}
	before := r.counted(0) // what the shared counter holds before the outage: the 30 requests
	r.proxy.Set(valkeytest.Cut)
	// The outage must be shorter than the store's generation (15 s without a heartbeat): longer, the store
	// has lost its data as far as the instances can tell, and they rebuild the counters from the ledger (T-1183).
	// The requests are made together so that a loaded machine does not make it long.
	var admitted atomic.Int32
	for i := range 45 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := r.serve(i%3, "out-"+strconv.Itoa(i)); ok {
				admitted.Add(1)
			}
		}()
	}
	wg.Wait()
	outage := int(admitted.Load())
	if outage != 45 {
		t.Fatalf("%d of 45 requests were admitted during the outage, want all: allow serves from the instance's own counters", outage)
	}
	r.proxy.Set(valkeytest.Pass)
	// The breakers close on their own: from then on the store enforces at once, with no request spent finding
	// out that a connection is stale.
	r.waitFor(30*time.Second, "the three breakers to close", func() bool {
		for _, real := range r.reals {
			if real.Shared.Stats().Unreachable {
				return false
			}
		}
		return true
	})
	// Back after an outage the store enforces at once (sprint 8.1, section 5.12): no request fails on a
	// connection the outage left stale, and every request is reserved in the shared store, verified.
	for i := range 20 {
		ok, state := r.serve(i%3, "post-"+strconv.Itoa(i))
		if !ok {
			t.Fatalf("request %d was not admitted after recovery", i)
		}
		if state != gateway.LimitStateLimited {
			t.Fatalf("request %d after recovery: state %v, want limited (verified in the shared store)", i, state)
		}
	}
	// Meanwhile: nothing counted locally was written to the store, so the counter holds what it held plus what
	// was reserved since it came back; and so it is never above the ledger, and below it by at most what the
	// outage admitted.
	for _, i := range []int{0, 1, 2} {
		if n := r.counted(i); n != before+20 {
			t.Errorf("right after recovery instance %d counts %d, want %d (before the outage) + 20 (after): a local count must never be pushed", i, n, before)
		}
		if n, want := r.counted(i), r.ledgerCount(); n > want || n < want-int64(outage) {
			t.Errorf("right after recovery instance %d counts %d, the ledger holds %d: the undercount may be at most the %d admitted during the outage", i, n, want, outage)
		}
	}
	// After the horizon and an interval, with the cut past the last request, every counter is the ledger. The
	// cut is floored to the minute: it passes the last request at most a minute, the horizon and an interval
	// after it.
	r.waitFor(2*time.Minute, "every counter to equal the ledger", func() bool {
		r.tick()
		want := r.ledgerCount()
		for i := range 3 {
			if r.counted(i) != want {
				return false
			}
		}
		return true
	})
}

// TestStoreFlapping is T-1183: row 6: a proxy that toggles every 200 ms for 20 s causes at most 10 changes of
// mode and one log line each.
func TestStoreFlapping(t *testing.T) {
	t.Parallel()
	r := newRig(t, rigOpts{failure: "refuse", rules: []limits.Rule{periodRule("r-rate", limits.RequestsPerMinute, 1_000_000, "", "", "")}, timeo: 100 * time.Millisecond})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() { // a steady trickle of requests
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				if res, ref, _, err := r.reals[0].Reserve(context.Background(), limitPrincipal(r.tn, rigSA1, "key-1", ""), r.estimate("flap-"+strconv.Itoa(i))); err == nil && ref == nil {
					res.Release()
				}
			}
		}
	}()
	for i := 0; i < 100; i++ {
		if i%2 == 0 {
			r.proxy.Set(valkeytest.Cut)
		} else {
			r.proxy.Set(valkeytest.Pass)
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.proxy.Set(valkeytest.Pass)
	close(stop)
	wg.Wait()
	logs := r.logs[0].String()
	down, up := strings.Count(logs, "counter store unreachable"), strings.Count(logs, "counter store reachable")
	if down == 0 {
		t.Fatal("the store never went unreachable: the proxy did nothing")
	}
	if down+up > 10 {
		t.Errorf("%d changes of mode in 20 s of flapping (%d down, %d up), want at most 10: one per 2 s", down+up, down, up)
	}
	if down-up > 1 || up-down > 1 {
		t.Errorf("%d unreachable lines and %d reachable lines: one line per change of mode", down, up)
	}
}
