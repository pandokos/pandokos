package limits

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// sharedOn returns a Shared of instance inst on srv with the clock of clk for both clocks (nil clk: the
// real clock for the instance and the server's own, no override).
func sharedOn(t *testing.T, srv *valkeytest.Server, clk *clock, inst string) *Shared {
	t.Helper()
	s, _, stop := newSharedOn(t, srv, newClock(), inst, nil)
	t.Cleanup(stop)
	if clk == nil {
		SetSharedClocks(s, time.Now, nil)
	} else {
		SetSharedClocks(s, clk.now, clk.now)
	}
	return s
}

var utc = time.UTC

func dayOf(now time.Time) Period {
	s := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, utc)
	return Period{Start: s, End: s.AddDate(0, 0, 1)}
}

// installEmpty loads the period counters of ls with no usage and a cut a minute behind the clock.
func installEmpty(t *testing.T, s PeriodStore, tn [16]byte, ls []Limit, cut time.Time) {
	t.Helper()
	var loads []PeriodLoad
	seen := map[Period]bool{}
	for _, l := range ls {
		if _, ok := l.Metric.Period(); ok && !seen[l.Period] {
			seen[l.Period] = true
			loads = append(loads, PeriodLoad{Period: l.Period, Limits: ls})
		}
	}
	if err := s.Install(context.Background(), tn, cut, loads); err != nil {
		t.Fatalf("install: %v", err)
	}
}

func sameRefusal(a, b *Refusal) string {
	switch {
	case (a == nil) != (b == nil):
		return fmt.Sprintf("memory %v, shared %v", a, b)
	case a == nil:
		return ""
	case a.Limit.Metric != b.Limit.Metric || a.Limit.ID != b.Limit.ID || a.Remaining != b.Remaining || a.RetryAfter != b.RetryAfter ||
		a.Reset != b.Reset || a.OverLimit != b.OverLimit:
		return fmt.Sprintf("memory %+v, shared %+v", *a, *b)
	}
	return ""
}

// TestSharedMatchesMemory is T-1162: random operations, with one clock, on a Memory and a Shared give equal
// decisions, refusals (limit, remaining, retry, reset, over), counts, outstanding reservations and expiries.
func TestSharedMatchesMemory(t *testing.T) {
	t.Parallel()
	seed := seedOf(t)
	seeds, ops := 20, 2000
	if testing.Short() {
		seeds, ops = 4, 500
	}
	for sd := range seeds {
		rng := rngOf(seed, sd)
		clk := newClock()
		mem, _ := newMemory(t, clk)
		ms := Local(mem)
		ss, stop := sharedFactory(t, clk)
		t.Cleanup(stop)
		ctx := context.Background()
		tenants := []Limit{lim(tid(1), SubjectTenant, "", RequestsPerMinute, 1), lim(tid(2), SubjectTenant, "", RequestsPerMinute, 1)}
		type pair struct {
			m, s Reservation
			ls   []Limit
			ttl  time.Duration
			at   time.Time
		}
		var open []pair
		trace := []string{}
		failf := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d schedule %d: %s\n  trace (last 15): %s", seed, sd, fmt.Sprintf(format, args...), strings.Join(trace[max(0, len(trace)-15):], " | "))
		}
		limitSet := func(tn int) []Limit {
			tt := tenants[tn].Tenant
			var out []Limit
			for range rng.IntN(7) {
				switch rng.IntN(8) {
				case 0, 1:
					out = append(out, lim(tt, SubjectTenant, "", ConcurrentRequests, int64(1+rng.IntN(4))))
				case 2:
					out = append(out, lim(tt, SubjectKey, "k"+strconv.Itoa(rng.IntN(2)), ConcurrentRequests, int64(1+rng.IntN(3))))
				case 3, 4:
					out = append(out, lim(tt, SubjectServiceAccount, "s"+strconv.Itoa(rng.IntN(2)), RequestsPerMinute, int64(2+rng.IntN(12))))
				case 5:
					out = append(out, lim(tt, SubjectTenant, "", TokensPerMinute, int64(100+rng.IntN(1500))))
				case 6:
					out = append(out, perLimit(tt, SubjectTenant, "", RequestsPerDay, int64(3+rng.IntN(25)), dayOf(clk.now())))
				default:
					out = append(out, perLimit(tt, SubjectTenant, "", TokensPerDay, int64(500+rng.IntN(5000)), dayOf(clk.now())))
				}
			}
			// One counter, one limit: a request does not repeat a counter.
			uniq := out[:0]
			for _, l := range out {
				if !slices.ContainsFunc(uniq, func(u Limit) bool { return keyOf(u) == keyOf(l) }) {
					uniq = append(uniq, l)
				}
			}
			return uniq
		}
		// Memory drops a period counter that nothing touched for an hour (idlePeriodCounter) and loads it again
		// from the ledger at its next use; the store keeps it while its tenant's state is in use. The test has no
		// ledger: held is what Memory's counters counted at the last step, and reload is what the ledger holds
		// of a counter Memory dropped (every reservation of it had ended), which its next load reads.
		held, reload := map[counterKey]Amount{}, map[counterKey]Amount{}
		ensure := func(ls []Limit) {
			for _, st := range []PeriodStore{ms, ss} {
				miss, err := st.NeedsLoad(ctx, ls)
				if err != nil {
					failf("needs load: %v", err)
				}
				cut := clk.now().Add(-time.Hour).Truncate(time.Minute)
				if st == ms {
					miss = slices.DeleteFunc(miss, func(l Limit) bool {
						a, ok := reload[keyOf(l)]
						if !ok {
							return false
						}
						delete(reload, keyOf(l))
						row := UsageGroup{Requests: a.N} // Minute 0: before the cut
						if l.Metric == TokensPerDay {
							row = UsageGroup{Tokens: a.N}
						}
						if err := st.Install(ctx, l.Tenant, cut, []PeriodLoad{{Period: l.Period, Limits: []Limit{l}, Rows: []UsageGroup{row}}}); err != nil {
							failf("install: %v", err)
						}
						return true
					})
				}
				if len(miss) > 0 {
					installEmpty(t, st, ls[0].Tenant, miss, cut)
				}
			}
		}
		for step := range ops {
			if step%100 == 0 {
				// A schedule can last longer than the generation's 15 s on a loaded machine: it is renewed as a
				// running instance would.
				if err := ss.(*Shared).Beat(ctx); err != nil {
					failf("heartbeat: %v", err)
				}
			}
			switch k := rng.IntN(100); {
			case k < 50:
				ls := limitSet(rng.IntN(2))
				if len(ls) == 0 {
					continue
				}
				ensure(ls)
				ttl := time.Duration(5+rng.IntN(100)) * time.Second
				req := Request{ID: "r" + strconv.Itoa(step), Limits: ls, Start: clk.now(), Estimate: Amounts{Tokens: int64(rng.IntN(300))}, TTL: ttl}
				rm, fm, em := ms.Reserve(ctx, req)
				rs, fs, es := ss.Reserve(ctx, req)
				trace = append(trace, fmt.Sprintf("reserve(%d limits, %d tokens)", len(ls), req.Estimate.Tokens))
				if (em != nil) != (es != nil) {
					failf("reserve errors differ: memory %v, shared %v", em, es)
				}
				if d := sameRefusal(fm, fs); d != "" {
					failf("reserve decisions differ: %s", d)
				}
				if em == nil && fm == nil {
					if !rm.Expires.Equal(rs.Expires.Truncate(time.Millisecond)) && rs.Expires.Sub(rm.Expires).Abs() > time.Millisecond {
						failf("expiry differs: memory %v, shared %v", rm.Expires, rs.Expires)
					}
					open = append(open, pair{rm, rs, ls, ttl, clk.now()})
				}
			case k < 75:
				if len(open) == 0 {
					continue
				}
				i := rng.IntN(len(open))
				p := open[i]
				open = slices.Delete(open, i, i+1)
				var em, es error
				switch mode := rng.IntN(4); mode {
				case 0:
					em, es = ms.Release(ctx, p.m), ss.Release(ctx, p.s)
					trace = append(trace, "release")
				default:
					est := p.m.Amounts.Tokens
					act := Amounts{Tokens: est} // at
					switch mode {
					case 2:
						act.Tokens = int64(rng.IntN(int(est) + 1)) // below
					case 3:
						act.Tokens = est + int64(rng.IntN(200)) // above
					}
					em, es = ms.Settle(ctx, p.m, act), ss.Settle(ctx, p.s, act)
					trace = append(trace, fmt.Sprintf("settle(%d of %d)", act.Tokens, est))
				}
				if errors.Is(em, ErrNotOutstanding) != errors.Is(es, ErrNotOutstanding) || (em == nil) != (es == nil) {
					failf("close results differ: memory %v, shared %v", em, es)
				}
			case k < 92:
				var d time.Duration
				switch rng.IntN(10) {
				case 0:
				case 1, 2, 3:
					d = time.Duration(1+rng.IntN(999)) * time.Millisecond
				case 9:
					d = time.Duration(100+rng.IntN(100)) * time.Second // past a lifetime
				default:
					d = time.Duration(1+rng.IntN(90)) * time.Second
				}
				clk.advance(d)
				trace = append(trace, "advance("+d.String()+")")
				// By design (5.4, T-1166) the shared store frees a concurrency slot at its expiry and Memory
				// frees it at the sweep: both are swept before the next operation.
				nm, ns := mem.Sweep(clk.now()), sweepOf(t, ss, clk.now())
				trace = append(trace, "sweep")
				if nm != ns {
					failf("sweep after the advance released %d in memory and %d in shared", nm, ns)
				}
			default:
				nm, ns := mem.Sweep(clk.now()), sweepOf(t, ss, clk.now())
				trace = append(trace, "sweep")
				if nm != ns {
					failf("sweep released %d in memory and %d in shared", nm, ns)
				}
			}
			om, os := mem.Outstanding(), outstandingOf(t, ss)
			if om != os {
				failf("outstanding: memory %d, shared %d", om, os)
			}
			for _, tn := range tenants {
				for _, l := range []Limit{perLimit(tn.Tenant, SubjectTenant, "", RequestsPerDay, 1, dayOf(clk.now())), perLimit(tn.Tenant, SubjectTenant, "", TokensPerDay, 1, dayOf(clk.now()))} {
					cm, okm := mem.Counted(l)
					cs, oks, err := ss.Counted(ctx, l)
					if err != nil {
						failf("counted: %v", err)
					}
					k := keyOf(l)
					if prev, had := held[k]; had && !okm && oks {
						reload[k] = prev // dropped by this step's sweep
					}
					delete(held, k)
					if okm {
						held[k] = cm
					}
					if a, dropped := reload[k]; dropped && !okm {
						// Memory loads it again at its next use; until then the store counts what the ledger holds.
						cm, okm = a, true
					}
					if okm != oks || (okm && cm.N != cs.N) {
						failf("counted %s: memory %v %v, shared %v %v", l.Metric, cm.N, okm, cs.N, oks)
					}
				}
			}
		}
	}
}

// TestSharedServerClock is T-1163: without the override two stores whose clocks differ by 30 s either way
// share one window and decide alike; a server second that goes back is treated as the newest.
func TestSharedServerClock(t *testing.T) {
	t.Parallel()
	srv := valkeytest.New(t)
	ahead, behind := newClock(), newClock()
	ahead.advance(30 * time.Second)
	behind.advance(-30 * time.Second)
	a, b := sharedOn(t, srv, nil, "a"), sharedOn(t, srv, nil, "b")
	SetSharedClocks(a, ahead.now, nil)
	SetSharedClocks(b, behind.now, nil)
	l := lim(tid(1), SubjectTenant, "", RequestsPerMinute, 5)
	ctx := context.Background()
	admitted := 0
	for i := range 8 {
		st := a
		if i%2 == 1 {
			st = b
		}
		_, ref, err := st.Reserve(ctx, request("r"+strconv.Itoa(i), time.Minute, 0, l))
		if err != nil {
			t.Fatal(err)
		}
		if ref == nil {
			admitted++
		}
	}
	if admitted != 5 {
		t.Errorf("%d admitted across two stores whose clocks differ by a minute, want exactly the limit 5: the window is the server's", admitted)
	}

	t.Run("a server second that goes back", func(t *testing.T) {
		srv := valkeytest.New(t)
		c := newClock()
		s := sharedOn(t, srv, c, "a")
		one := lim(tid(1), SubjectTenant, "", RequestsPerMinute, 1)
		if _, ref, err := s.Reserve(ctx, request("first", time.Minute, 0, one)); err != nil || ref != nil {
			t.Fatalf("first: %v %v", ref, err)
		}
		c.advance(61 * time.Second)
		if _, ref, err := s.Reserve(ctx, request("second", time.Minute, 0, one)); err != nil || ref != nil {
			t.Fatalf("second, a window later: %v %v", ref, err)
		}
		c.advance(-51 * time.Second) // the server's clock is now 10 s after the first, 51 s before the second
		_, ref, err := s.Reserve(ctx, request("third", time.Minute, 0, one))
		if err != nil || ref == nil {
			t.Fatalf("third: refusal %v, error %v: the second is still counted", ref, err)
		}
		if ref.RetryAfter > 61*time.Second || ref.RetryAfter < time.Second {
			t.Errorf("retry after %v with the clock gone back: it is the newest second that counts, so at most 61 s", ref.RetryAfter)
		}
	})
}

// TestSharedReserveAtomic is T-1164: a refused reserve leaves every key as it was; 3 stores x 32 goroutines
// against a limit of R admit exactly R; all the limits of a request or none.
func TestSharedReserveAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("a refused reserve changes nothing", func(t *testing.T) {
		srv := valkeytest.New(t)
		clk := newClock()
		s := sharedOn(t, srv, clk, "a")
		a := tid(1)
		conc := lim(a, SubjectTenant, "", ConcurrentRequests, 1)
		win := lim(a, SubjectTenant, "", RequestsPerMinute, 100)
		tok := lim(a, SubjectTenant, "", TokensPerMinute, 10_000)
		if _, ref, err := s.Reserve(ctx, request("holder", time.Hour, 10, win, conc, tok)); err != nil || ref != nil {
			t.Fatalf("holder: %v %v", ref, err)
		}
		before := srv.Keys(t)
		for i := range 5 {
			_, ref, err := s.Reserve(ctx, request("refused"+strconv.Itoa(i), time.Hour, 10, win, tok, conc))
			if err != nil || ref == nil || ref.Limit.Metric != ConcurrentRequests {
				t.Fatalf("refused %d: %v %v", i, ref, err)
			}
		}
		after := srv.Keys(t)
		if len(before) != len(after) {
			t.Errorf("%d keys before and %d after refusals", len(before), len(after))
		}
		for k, v := range before {
			if after[k] != v {
				t.Errorf("key %s changed by a refused reserve:\n  before %s\n  after  %s", k, v, after[k])
			}
		}
	})

	t.Run("exactly R across stores, all or none", func(t *testing.T) {
		srv := valkeytest.New(t)
		stores := []*Shared{sharedOn(t, srv, nil, "a"), sharedOn(t, srv, nil, "b"), sharedOn(t, srv, nil, "c")}
		a := tid(1)
		wide := lim(a, SubjectTenant, "", RequestsPerMinute, 500)
		narrow := lim(a, SubjectKey, "k1", RequestsPerMinute, 17)
		conc := lim(a, SubjectTenant, "", ConcurrentRequests, 11)
		var admitted atomic.Int64
		var wg sync.WaitGroup
		for si, s := range stores {
			for g := range 32 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := range 4 {
						_, ref, err := s.Reserve(ctx, request(fmt.Sprintf("s%dg%di%d", si, g, i), time.Hour, 0, wide, narrow, conc))
						if err != nil {
							t.Errorf("reserve: %v", err)
							return
						}
						if ref == nil {
							admitted.Add(1)
						}
					}
				}()
			}
		}
		wg.Wait()
		if got := admitted.Load(); got != 11 {
			t.Errorf("%d admitted, want exactly the concurrency limit 11 (the tightest of the three)", got)
		}
		keys := srv.Keys(t)
		var counts []int64
		for k, v := range keys {
			if strings.Contains(k, ":w:") {
				var total int64
				for _, e := range strings.Fields(strings.TrimPrefix(v, "hash ")) {
					if f, x, ok := strings.Cut(e, "="); ok && f != "n" {
						n, _ := strconv.ParseInt(x, 10, 64)
						total += n
					}
				}
				counts = append(counts, total)
			}
		}
		if len(counts) != 2 || counts[0] != 11 || counts[1] != 11 {
			t.Errorf("the two windows count %v, want 11 each: a refused request counted against a limit it did not pass", counts)
		}
	})
}

// TestSharedSettleIdempotent is T-1165: settle twice, release after settle, settle after expiry are
// ErrNotOutstanding and change nothing; a digest that differs is an error.
func TestSharedSettleIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := valkeytest.New(t)
	clk := newClock()
	s := sharedOn(t, srv, clk, "a")
	a := tid(1)
	ls := []Limit{lim(a, SubjectTenant, "", ConcurrentRequests, 3), lim(a, SubjectTenant, "", TokensPerMinute, 5000)}
	res := mustReserve(t, s, request("r1", time.Minute, 100, ls...))
	if err := s.Settle(ctx, res, Amounts{Tokens: 80}); err != nil {
		t.Fatal(err)
	}
	snap := srv.Keys(t)
	unchanged := func(what string) {
		t.Helper()
		now := srv.Keys(t)
		for k, v := range snap {
			if now[k] != v {
				t.Errorf("%s changed %s:\n  before %s\n  after  %s", what, k, v, now[k])
			}
		}
		if len(now) != len(snap) {
			t.Errorf("%s: %d keys before, %d after", what, len(snap), len(now))
		}
	}
	if err := s.Settle(ctx, res, Amounts{Tokens: 80}); !errors.Is(err, ErrNotOutstanding) {
		t.Errorf("settle twice: %v, want ErrNotOutstanding", err)
	}
	unchanged("a second settle")
	if err := s.Release(ctx, res); !errors.Is(err, ErrNotOutstanding) {
		t.Errorf("release after settle: %v, want ErrNotOutstanding", err)
	}
	unchanged("a release after a settle")

	res2 := mustReserve(t, s, request("r2", 10*time.Second, 100, ls...))
	clk.advance(11 * time.Second)
	sweepOf(t, s, clk.now())
	snap = srv.Keys(t)
	if err := s.Settle(ctx, res2, Amounts{Tokens: 90}); !errors.Is(err, ErrNotOutstanding) {
		t.Errorf("settle after expiry: %v, want ErrNotOutstanding", err)
	}
	unchanged("a settle after expiry")

	res3 := mustReserve(t, s, request("r3", time.Minute, 100, ls...))
	snap = srv.Keys(t)
	bad := res3
	bad.Limits = ls[:1] // not the limits the reservation was taken with: the digest differs
	err := s.Settle(ctx, bad, Amounts{Tokens: 10})
	if err == nil || errors.Is(err, ErrNotOutstanding) {
		t.Errorf("settle with other limits: %v, want an error that is not ErrNotOutstanding", err)
	}
	unchanged("a settle with another digest")
	if err := s.Settle(ctx, res3, Amounts{Tokens: 10}); err != nil {
		t.Errorf("the right settle after a refused one: %v", err)
	}
}

// TestSharedExpiry is T-1166: a slot is free at its expiry with no sweeper; the sweeper returns tokens and
// period estimates; one sweeper under the lease with two contenders; the count.
func TestSharedExpiry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := tid(1)

	t.Run("a slot is free at its expiry", func(t *testing.T) {
		srv := valkeytest.New(t)
		clk := newClock()
		s := sharedOn(t, srv, clk, "a")
		conc := lim(a, SubjectTenant, "", ConcurrentRequests, 1)
		mustReserve(t, s, request("held", 30*time.Second, 0, conc))
		clk.advance(29900 * time.Millisecond)
		mustRefuse(t, s, request("early", time.Minute, 0, conc))
		clk.advance(100 * time.Millisecond)
		mustReserve(t, s, request("at expiry", time.Minute, 0, conc))
	})

	t.Run("the sweeper returns tokens and period estimates", func(t *testing.T) {
		srv := valkeytest.New(t)
		clk := newClock()
		s := sharedOn(t, srv, clk, "a")
		tok := lim(a, SubjectTenant, "", TokensPerMinute, 1000)
		per := perLimit(a, SubjectTenant, "", TokensPerDay, 10_000, dayOf(clk.now()))
		installEmpty(t, s, a, []Limit{per}, clk.now().Add(-time.Hour).Truncate(time.Minute))
		r := periodReq("held", clk.now(), 20*time.Second, 800, pricing.Cost{}, tok, per)
		if _, ref, err := s.Reserve(ctx, r); err != nil || ref != nil {
			t.Fatalf("held: %v %v", ref, err)
		}
		clk.advance(25 * time.Second)
		mustRefuse(t, s, request("no room", time.Minute, 500, tok))
		if c, ok := countedOf(t, s, per); !ok || c.N != 800 {
			t.Fatalf("period counter %v %v before the sweep, want the estimate 800", c, ok)
		}
		if n := sweepOf(t, s, clk.now()); n != 1 {
			t.Fatalf("the sweep returned %d, want 1", n)
		}
		mustReserve(t, s, request("room again", time.Minute, 500, tok))
		if c, _ := countedOf(t, s, per); c.N != 0 {
			t.Errorf("period counter %d after the sweep, want the estimate returned", c.N)
		}
		if s.Stats().Expired != 1 {
			t.Errorf("expired %d, want 1", s.Stats().Expired)
		}
	})

	t.Run("one sweeper under the lease", func(t *testing.T) {
		srv := valkeytest.New(t)
		clk := newClock()
		s1, s2 := sharedOn(t, srv, clk, "a"), sharedOn(t, srv, clk, "b")
		tok := lim(a, SubjectTenant, "", TokensPerMinute, 100_000)
		const n = 40
		for i := range n {
			mustReserve(t, s1, request("r"+strconv.Itoa(i), 10*time.Second, 10, tok))
		}
		clk.advance(15 * time.Second)
		var wg sync.WaitGroup
		var total atomic.Int64
		for _, s := range []*Shared{s1, s2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got, err := s.Sweep(ctx, clk.now())
				if err != nil {
					t.Errorf("sweep: %v", err)
				}
				total.Add(int64(got))
			}()
		}
		wg.Wait()
		if total.Load() != n {
			t.Errorf("two contenders released %d reservations in all, want %d: each exactly once", total.Load(), n)
		}
		if o := outstandingOf(t, s1); o != 0 {
			t.Errorf("%d outstanding after the sweep", o)
		}
		if s1.Stats().Expired+s2.Stats().Expired != n {
			t.Errorf("the stores count %d expired in all, want %d", s1.Stats().Expired+s2.Stats().Expired, n)
		}
	})
}

// TestSharedCostArithmetic is T-1167: the script's add, subtract and compare agree with pricing.Decimal on
// 10 000 random amounts; the boundary of section 5.5: equal to the limit admits, 10^-18 above refuses.
func TestSharedCostArithmetic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := tid(1)
	clk := newClock()
	srv := valkeytest.New(t)
	s := sharedOn(t, srv, clk, "a")
	day := dayOf(clk.now())

	t.Run("random amounts", func(t *testing.T) {
		rng := rngOf(seedOf(t), 1)
		const maxMicro = 50_000_000_000 // 50 000 units
		l := costLimit(a, CostPerDay, "EUR", maxMicro, day)
		installEmpty(t, s, a, []Limit{l}, clk.now().Add(-time.Hour).Truncate(time.Minute))
		limit := micro(maxMicro)
		total := pricing.Decimal{}
		type heldCost struct {
			res Reservation
			est pricing.Decimal
		}
		var open []heldCost
		randAmount := func() pricing.Decimal {
			var sb strings.Builder
			sb.WriteString("0.")
			for range 1 + rng.IntN(18) {
				sb.WriteByte(byte('0' + rng.IntN(10)))
			}
			d, err := pricing.ParseDecimal(sb.String())
			if err != nil {
				t.Fatal(err)
			}
			return d.MulInt(int64(1 + rng.IntN(40)))
		}
		closeOne := func(i int) {
			h := open[i]
			open = slices.Delete(open, i, i+1)
			if rng.IntN(4) == 0 {
				if err := s.Release(ctx, h.res); err != nil {
					t.Fatal(err)
				}
				total = total.Add(h.est.MulInt(-1))
				return
			}
			actual := h.est.MulInt(int64(rng.IntN(3))) // below (0), at, above the estimate
			if rng.IntN(3) == 0 {
				actual = h.est
			}
			if err := s.Settle(ctx, h.res, Amounts{Cost: known("EUR", actual)}); err != nil {
				t.Fatalf("settle: %v", err)
			}
			total = total.Add(h.est.MulInt(-1)).Add(actual)
		}
		admitted := 0
		for i := range 10_000 {
			if i%100 == 0 {
				// The run lasts longer than the generation's 15 s: it is renewed as a running instance would.
				if err := s.Beat(ctx); err != nil {
					t.Fatalf("heartbeat: %v", err)
				}
			}
			est := randAmount()
			room := total.Add(est).Cmp(limit) <= 0
			res, ref, err := s.Reserve(ctx, periodReq("c"+strconv.Itoa(i), clk.now(), time.Hour, 0, known("EUR", est), l))
			if err != nil {
				t.Fatalf("op %d: %v", i, err)
			}
			if (ref == nil) != room {
				t.Fatalf("op %d: counted %s + %s against %s: the script admitted %v, decimal arithmetic says %v", i, total, est, limit, ref == nil, room)
			}
			if ref == nil {
				admitted++
				total = total.Add(est)
				open = append(open, heldCost{res, est})
			}
			if len(open) > 0 && (ref != nil || rng.IntN(3) == 0) {
				closeOne(rng.IntN(len(open)))
			}
			if got, _ := countedOf(t, s, l); got.Cost.Cmp(total) != 0 {
				t.Fatalf("op %d: the counter holds %s, decimal arithmetic gives %s", i, got.Cost, total)
			}
		}
		t.Logf("%d of 10 000 amounts admitted", admitted)
		if admitted < 1000 {
			t.Errorf("only %d of 10 000 amounts were admitted: the test did not exercise the arithmetic", admitted)
		}
	})

	t.Run("the boundary", func(t *testing.T) {
		l := costLimit(tid(2), CostPerDay, "EUR", 1_234_567, day)
		installEmpty(t, s, tid(2), []Limit{l}, clk.now().Add(-time.Hour).Truncate(time.Minute))
		exact := micro(1_234_567)
		over := dec(t, "1.234567000000000001")
		if _, ref, err := s.Reserve(ctx, periodReq("above", clk.now(), time.Minute, 0, known("EUR", over), l)); err != nil || ref == nil {
			t.Errorf("10^-18 above the limit: refusal %v, error %v, want a refusal", ref, err)
		}
		res, ref, err := s.Reserve(ctx, periodReq("equal", clk.now(), time.Minute, 0, known("EUR", exact), l))
		if err != nil || ref != nil {
			t.Fatalf("equal to the limit: refusal %v, error %v, want admitted", ref, err)
		}
		if c, _ := countedOf(t, s, l); c.Cost.Cmp(exact) != 0 {
			t.Errorf("counted %s, want %s", c.Cost, exact)
		}
		_ = s.Release(ctx, res)
	})

	t.Run("a carry that lands the remainder on zero", func(t *testing.T) {
		// 0.0000025 is 2 millionths and a remainder of half a millionth: two of them in one minute carry the
		// remainder into a whole millionth and leave none, which must not keep the remainder of the first.
		l := costLimit(tid(3), CostPerDay, "EUR", 50_000_000, day)
		installEmpty(t, s, tid(3), []Limit{l}, clk.now().Add(-time.Hour).Truncate(time.Minute))
		est := dec(t, "0.0000025")
		var held []Reservation
		for _, id := range []string{"carry-1", "carry-2"} {
			res, ref, err := s.Reserve(ctx, periodReq(id, clk.now(), time.Hour, 0, known("EUR", est), l))
			if err != nil || ref != nil {
				t.Fatalf("%s: refusal %v, error %v", id, ref, err)
			}
			held = append(held, res)
		}
		if c, _ := countedOf(t, s, l); c.Cost.Cmp(dec(t, "0.000005")) != 0 {
			t.Errorf("two reservations of %s count %s, want 0.000005", est, c.Cost)
		}
		for _, res := range held {
			if err := s.Release(ctx, res); err != nil {
				t.Fatal(err)
			}
		}
		if c, _ := countedOf(t, s, l); c.Cost.Sign() != 0 {
			t.Errorf("after both releases the counter counts %s, want 0", c.Cost)
		}
	})
}

// TestSharedGeneration is T-1168: keys deleted together with the generation are "not loaded" and then
// installed from the ledger; the generation deleted alone leaves stale counters that are never read; a settle
// in flight is "not outstanding"; heartbeats renew the generation and silence loses it.
func TestSharedGeneration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := tid(1)
	clk := newClock()
	day := dayOf(clk.now())
	per := perLimit(a, SubjectTenant, "", RequestsPerDay, 100, day)
	rows := func(n int64) []UsageGroup { return []UsageGroup{{Requests: n}} }
	load := func(s PeriodStore, n int64) {
		t.Helper()
		if err := s.Install(ctx, a, clk.now().Add(-time.Hour).Truncate(time.Minute), []PeriodLoad{{Period: day, Limits: []Limit{per}, Rows: rows(n)}}); err != nil {
			t.Fatalf("install: %v", err)
		}
	}
	notLoaded := func(s *Shared, what string) {
		t.Helper()
		_, _, err := s.Reserve(ctx, periodReq("probe", clk.now(), time.Minute, 0, pricing.Cost{}, per))
		if !errors.Is(err, ErrNotLoaded) {
			t.Fatalf("%s: reserve error %v, want ErrNotLoaded", what, err)
		}
		if miss := s.Missing([]Limit{per}); len(miss) != 1 {
			t.Fatalf("%s: missing %v, want the limit", what, miss)
		}
	}
	for _, drop := range []string{"wipe", "generation alone"} {
		t.Run(drop, func(t *testing.T) {
			srv := valkeytest.New(t)
			s := sharedOn(t, srv, clk, "a")
			load(s, 7)
			if c, _ := countedOf(t, s, per); c.N != 7 {
				t.Fatalf("counted %d after the load, want 7", c.N)
			}
			held := mustReserve(t, s, request("inflight", time.Minute, 0, lim(a, SubjectTenant, "", ConcurrentRequests, 5)))
			if drop == "wipe" {
				srv.Wipe(t)
			} else {
				srv.DropGeneration(t)
			}
			ctx2, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); s.Run(ctx2) }() // the heartbeat creates the new generation
			defer func() { cancel(); <-done }()
			deadline := time.Now().Add(10 * time.Second)
			for s.Stats().GenerationChanges == 0 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if s.Stats().GenerationChanges != 1 {
				t.Fatalf("generation changes %d, want 1", s.Stats().GenerationChanges)
			}
			notLoaded(s, "after "+drop)
			if err := s.Settle(ctx, held, Amounts{}); !errors.Is(err, ErrNotOutstanding) {
				t.Errorf("a settle in flight when the generation changed: %v, want ErrNotOutstanding", err)
			}
			load(s, 3)
			if c, ok := countedOf(t, s, per); !ok || c.N != 3 {
				t.Errorf("counted %v %v after the new install, want 3 from the ledger and nothing of the old 7", c.N, ok)
			}
		})
	}

	t.Run("heartbeats renew it and silence loses it", func(t *testing.T) {
		srv := valkeytest.New(t)
		s := sharedOn(t, srv, nil, "a")
		ctx2, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); s.Run(ctx2) }()
		hasGen := func() bool {
			for k := range srv.Keys(t) {
				if strings.HasSuffix(k, ":gen") {
					return true
				}
			}
			return false
		}
		time.Sleep(1500 * time.Millisecond)
		if !hasGen() {
			t.Fatal("no generation after the first heartbeat")
		}
		time.Sleep(17 * time.Second) // longer than the lifetime of the key: only the heartbeat keeps it
		if !hasGen() {
			t.Fatal("the generation expired although heartbeats were running")
		}
		cancel()
		<-done
		time.Sleep(17 * time.Second)
		if hasGen() {
			t.Error("the generation outlived 15 s of silence")
		}
	})
}

// TestSharedGenerationLapseFreesSlot (T-1168): when the generation lapsed with the data kept, a settle of a
// reservation taken in the earlier generation is still "not outstanding" and leaves what it counted in windows
// and period counters alone (the ledger holds the request), but the request has ended: its concurrency slot,
// its record and its entry in the expiry set are freed then, not at the reservation's expiry.
func TestSharedGenerationLapseFreesSlot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := tid(1)
	clk := newClock()
	srv := valkeytest.New(t)
	s := sharedOn(t, srv, clk, "a")
	day := dayOf(clk.now())
	conc := lim(a, SubjectTenant, "", ConcurrentRequests, 1)
	win := lim(a, SubjectTenant, "", RequestsPerMinute, 1)
	per := perLimit(a, SubjectTenant, "", RequestsPerDay, 100, day)
	installEmpty(t, s, a, []Limit{per}, clk.now().Add(-time.Hour).Truncate(time.Minute))
	for _, mode := range []string{"settle", "release"} {
		t.Run(mode, func(t *testing.T) {
			res, ref, err := s.Reserve(ctx, periodReq("held-"+mode, clk.now(), 11*time.Minute, 0, pricing.Cost{}, conc, win, per))
			if err != nil || ref != nil {
				t.Fatalf("reserve: refusal %v, error %v", ref, err)
			}
			before, err := s.do(ctx, "HGETALL", s.keys.limitKey(per))
			if err != nil {
				t.Fatal(err)
			}
			srv.DropGeneration(t) // nobody renewed it for 15 s; the data is still there
			if err := s.Beat(ctx); err != nil {
				t.Fatal(err)
			}
			if mode == "settle" {
				err = s.Settle(ctx, res, Amounts{})
			} else {
				err = s.Release(ctx, res)
			}
			if !errors.Is(err, ErrNotOutstanding) {
				t.Errorf("%s after the lapse: %v, want ErrNotOutstanding", mode, err)
			}
			if _, ref, err := s.Reserve(ctx, periodReq("next-"+mode, clk.now(), time.Minute, 0, pricing.Cost{}, conc)); err != nil || ref != nil {
				t.Errorf("the next request on the concurrency limit: refusal %v, error %v; the slot of the request that ended is still taken", ref, err)
			}
			if rec, err := s.do(ctx, "EXISTS", s.keys.record(a, res.ID)); err != nil || rec.Int != 0 {
				t.Errorf("the record of the request that ended is still there (%v, %v)", rec.Int, err)
			}
			if exp, err := s.do(ctx, "ZSCORE", s.keys.exp(), s.keys.entry(a, res.ID)); err != nil || exp.Kind != ReplyNil {
				t.Errorf("the request that ended is still in the expiry set (%v, %v)", exp, err)
			}
			if _, ref, err := s.Reserve(ctx, periodReq("window-"+mode, clk.now(), time.Minute, 0, pricing.Cost{}, win)); err != nil || ref == nil {
				t.Errorf("the request window after the lapse: refusal %v, error %v; want it still counting the request (left alone)", ref, err)
			}
			after, err := s.do(ctx, "HGETALL", s.keys.limitKey(per))
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(hashOf(before), hashOf(after)) {
				t.Errorf("the period counter changed: %v, then %v", hashOf(before), hashOf(after))
			}
			srv.Wipe(t) // the next mode starts from an empty store
			if err := s.Beat(ctx); err != nil {
				t.Fatal(err)
			}
			installEmpty(t, s, a, []Limit{per}, clk.now().Add(-time.Hour).Truncate(time.Minute))
		})
	}
}

// hashOf turns the reply of HGETALL into a map.
func hashOf(r Reply) map[string]string {
	h := map[string]string{}
	for i := 0; i+1 < len(r.Array); i += 2 {
		h[r.Array[i].Str] = r.Array[i+1].Str
	}
	return h
}

// TestSharedACL is T-1171: every script and every read runs as a user that has the commands of the guide
// and the keys of the prefix only; a key outside the prefix is denied.
func TestSharedACL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := valkeytest.New(t)
	c := srv.ScopedClient(t)
	clk := newClock()
	l, _ := newLogger()
	s, err := NewShared(SharedOptions{Conn: scripterOf(c), Prefix: srv.Prefix() + ":1", Instance: "acl", Logger: l, Horizon: testHorizon, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	SetSharedClocks(s, clk.now, clk.now)
	a := tid(1)
	day := dayOf(clk.now())
	per := perLimit(a, SubjectTenant, "", RequestsPerDay, 100, day)
	cost := costLimit(a, CostPerDay, "EUR", 5_000_000, day)
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.Run(run) }()
	time.Sleep(1500 * time.Millisecond) // the heartbeat, as the user
	cancel()
	<-done
	installEmpty(t, s, a, []Limit{per, cost}, clk.now().Add(-time.Hour).Truncate(time.Minute))
	ls := []Limit{lim(a, SubjectTenant, "", ConcurrentRequests, 3), lim(a, SubjectTenant, "", RequestsPerMinute, 10), lim(a, SubjectTenant, "", TokensPerMinute, 1000), per, cost}
	res, ref, err := s.Reserve(ctx, periodReq("acl", clk.now(), time.Minute, 10, known("EUR", micro(1000)), ls...))
	if err != nil || ref != nil {
		t.Fatalf("reserve as the scoped user: %v %v", ref, err)
	}
	if err := s.Settle(ctx, res, Amounts{Tokens: 5, Cost: known("EUR", micro(500))}); err != nil {
		t.Errorf("settle: %v", err)
	}
	cut := clk.now().Add(-time.Hour).Truncate(time.Minute)
	piece := []Piece{{From: cut, To: cut.Add(time.Minute), Rows: []UsageGroup{{Requests: 1}}}}
	if _, err := s.Fold(ctx, a, piece, cut.Add(time.Minute)); err != nil {
		t.Errorf("fold: %v", err)
	}
	if err := s.Rebase(ctx, a, day, []UsageGroup{{Requests: 2}}); err != nil {
		t.Errorf("rebase: %v", err)
	}
	if _, err := s.Sweep(ctx, clk.now()); err != nil {
		t.Errorf("sweep: %v", err)
	}
	if _, err := s.PeriodTenants(ctx); err != nil {
		t.Errorf("period tenants: %v", err)
	}
	if _, err := s.Periods(ctx, a); err != nil {
		t.Errorf("periods: %v", err)
	}
	if _, err := s.CutPoints(ctx, a); err != nil {
		t.Errorf("cut points: %v", err)
	}
	if _, _, err := s.Counted(ctx, per); err != nil {
		t.Errorf("counted: %v", err)
	}
	if _, err := s.Outstanding(ctx); err != nil {
		t.Errorf("outstanding: %v", err)
	}
	if err := s.Leave(ctx); err != nil {
		t.Errorf("leave: %v", err)
	}
	if _, err := c.Do(ctx, "SET", "outside-the-prefix", "x"); err == nil {
		t.Error("a key outside the prefix was written by the scoped user")
	}
	if _, err := c.Do(ctx, "GET", "outside-the-prefix"); err == nil {
		t.Error("a key outside the prefix was read by the scoped user")
	}
	if _, err := c.Do(ctx, "FLUSHALL"); err == nil {
		t.Error("FLUSHALL was allowed to the scoped user")
	}
}

// TestSharedKeysExpire is the proof of TM-64 that the threat model review of December 2026 added: after every
// script has run (a heartbeat of a gateway and worker, an install, reserves of each kind of limit with one left
// outstanding, a settle, a fold, a rebase, a sweep and a load request on each queue), every key of the prefix has
// a lifetime but the indexes of the installation, P:exp, P:pt and P:po, whose entries are removed by the scripts
// (section 5.3 of sprint 8.1, section 5.6 of sprint 8.2, sprint 13.3): an entry of P:exp by the settle or the release
// of its reservation (or the sweep), an entry of P:pt or P:po by the fold that finds the owner's state gone. A key
// without either would stay until the store is flushed: a store that fills.
func TestSharedKeysExpire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := valkeytest.New(t)
	c := srv.Client(t)
	clk := newClock()
	l, _ := newLogger()
	s, err := NewShared(SharedOptions{Conn: scripterOf(c), Prefix: srv.Prefix() + ":1", Instance: "ttl", Roles: "gw", Logger: l, Horizon: testHorizon, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	SetSharedClocks(s, clk.now, clk.now)
	if err := s.Beat(ctx); err != nil {
		t.Fatalf("beat: %v", err)
	}
	a := tid(1)
	day := dayOf(clk.now())
	per := perLimit(a, SubjectTenant, "", RequestsPerDay, 100, day)
	cost := costLimit(a, CostPerDay, "EUR", 5_000_000, day)
	installEmpty(t, s, a, []Limit{per, cost}, clk.now().Add(-time.Hour).Truncate(time.Minute))
	org := tid(2) // an owner that is an organization: the platform's ceiling on it
	orgPer := perLimit(org, SubjectTenant, "", RequestsPerDay, 100, day)
	orgPer.Level = LevelPlatform
	installEmpty(t, s, org, []Limit{orgPer}, clk.now().Add(-time.Hour).Truncate(time.Minute))
	ls := []Limit{lim(a, SubjectTenant, "", ConcurrentRequests, 3), lim(a, SubjectTenant, "", RequestsPerMinute, 10), lim(a, SubjectTenant, "", TokensPerMinute, 1000), per, cost}
	settled, ref, err := s.Reserve(ctx, periodReq("ttl-1", clk.now(), time.Minute, 10, known("EUR", micro(1000)), ls...))
	if err != nil || ref != nil {
		t.Fatalf("reserve: %v %v", ref, err)
	}
	outstanding, ref, err := s.Reserve(ctx, periodReq("ttl-2", clk.now(), time.Minute, 10, known("EUR", micro(1000)), ls...))
	if err != nil || ref != nil {
		t.Fatalf("reserve (left outstanding): %v %v", ref, err)
	}
	if err := s.Settle(ctx, settled, Amounts{Tokens: 5, Cost: known("EUR", micro(500))}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	cut := clk.now().Add(-time.Hour).Truncate(time.Minute)
	if _, err := s.Fold(ctx, a, []Piece{{From: cut, To: cut.Add(time.Minute), Rows: []UsageGroup{{Requests: 1}}}}, cut.Add(time.Minute)); err != nil {
		t.Fatalf("fold: %v", err)
	}
	if err := s.Rebase(ctx, a, day, []UsageGroup{{Requests: 2}}); err != nil {
		t.Fatalf("rebase: %v", err)
	}
	if _, err := s.Sweep(ctx, clk.now()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	raw, err := encodeLoadRequest(validLoadRequest(2))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.pushLoad(ctx, raw, false); err != nil {
		t.Fatalf("a load request: %v", err)
	}
	if err := s.pushLoad(ctx, raw, true); err != nil {
		t.Fatalf("a load request of an organization: %v", err)
	}

	keys := srv.Keys(t)
	if len(keys) < 6 {
		t.Fatalf("%d keys in the prefix after every script: the test exercised too little", len(keys))
	}
	admin := srv.Admin(t)
	indexes := map[string]bool{s.keys.exp(): true, s.keys.periodTenants(): true, s.keys.periodOrganizations(): true}
	for k := range keys {
		r, err := admin.Do(ctx, "PTTL", k)
		if err != nil {
			t.Fatalf("PTTL %s: %v", k, err)
		}
		switch {
		case r.Int == -1 && indexes[k]:
			// an index of the installation: its entries go, below
		case r.Int == -1:
			t.Errorf("the key %s has no lifetime", k)
		case r.Int == -2:
			// expired between the scan and the question: it had a lifetime
		case r.Int <= 0:
			t.Errorf("the key %s: PTTL %d", k, r.Int)
		}
	}
	exists := func(k string) bool {
		t.Helper()
		r, err := admin.Do(ctx, "EXISTS", k)
		if err != nil {
			t.Fatalf("EXISTS %s: %v", k, err)
		}
		return r.Int == 1
	}
	for k := range indexes {
		if !exists(k) {
			t.Fatalf("the index %s does not exist: the test does not show that its entries go", k)
		}
	}
	// The last reservation released, the expiry index is empty, and an empty sorted set is no key.
	if err := s.Release(ctx, outstanding); err != nil {
		t.Fatalf("release: %v", err)
	}
	if exists(s.keys.exp()) {
		t.Errorf("%s still exists with no reservation outstanding", s.keys.exp())
	}
	// The tenant's state gone (its lifetime ended), the next fold removes the tenant from the index of tenants.
	if _, err := admin.Do(ctx, "DEL", s.keys.state(a)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Fold(ctx, a, nil, clk.now().Truncate(time.Minute)); err != nil {
		t.Fatalf("fold of a tenant without state: %v", err)
	}
	if exists(s.keys.periodTenants()) {
		t.Errorf("%s still exists after the fold of the only tenant, whose state is gone", s.keys.periodTenants())
	}
	// The same for the organization, from the index of organizations, once the reconciler's read of the indexes has
	// named it.
	if _, err := admin.Do(ctx, "DEL", s.keys.state(org)); err != nil {
		t.Fatal(err)
	}
	if owners, err := s.PeriodTenants(ctx); err != nil || len(owners) != 1 || owners[0] != org {
		t.Fatalf("the owners to fold: %v, %v, want the organization alone", owners, err)
	}
	if _, err := s.Fold(ctx, org, nil, clk.now().Truncate(time.Minute)); err != nil {
		t.Fatalf("fold of an organization without state: %v", err)
	}
	if exists(s.keys.periodOrganizations()) {
		t.Errorf("%s still exists after the fold of the only organization, whose state is gone", s.keys.periodOrganizations())
	}
}

// TestSharedWarnsOfEviction: the first contact reads maxmemory_policy from INFO memory, which the ACL of the
// guide grants (CONFIG GET it does not), and warns when the store may evict keys (sprint 8.1, section 5.2).
func TestSharedWarnsOfEviction(t *testing.T) {
	ctx := context.Background()
	srv := valkeytest.New(t)
	admin := srv.Admin(t)
	prev, err := admin.Do(ctx, "CONFIG", "GET", "maxmemory-policy")
	if err != nil || len(prev.Array) < 2 {
		t.Fatalf("cannot read the policy of the test Valkey: %v", err)
	}
	if _, err := admin.Do(ctx, "CONFIG", "SET", "maxmemory-policy", "allkeys-lru"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Do(context.Background(), "CONFIG", "SET", "maxmemory-policy", prev.Array[1].Str) })

	c := srv.ScopedClient(t)
	if _, err := c.Do(ctx, "CONFIG", "GET", "maxmemory-policy"); err == nil {
		t.Fatal("the scoped user may read the configuration: the test does not stand for the ACL of the guide")
	}
	l, logs := newLogger()
	s, err := NewShared(SharedOptions{Conn: scripterOf(c), Prefix: srv.Prefix() + ":1", Instance: "evict", Logger: l, Horizon: testHorizon, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Beat(ctx); err != nil {
		t.Fatalf("heartbeat as the scoped user: %v", err)
	}
	if out := logs.String(); !strings.Contains(out, "counter store may evict keys") || !strings.Contains(out, "allkeys-lru") {
		t.Errorf("no eviction warning with the policy allkeys-lru as the ACL user:\n%s", out)
	}
}
