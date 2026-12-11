package limits_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// saID is the ID of the n-th service account of the model: the ledger accepts only UUIDs as principals.
func saID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", 1000+n) }

// ---- a model of traffic for the tests of the shared store against the ledger ----------------

type modelTenant struct {
	id  tenant.ID
	cal limits.TenantCalendar
}

// calendarOf returns the zone the tenant had at t.
func (m modelTenant) at(t time.Time) *limits.Calendar { return m.cal.At(t) }

// served is the interval of request starts in which the requests of the tenant meet the counters of the zone in
// force at start: the whole time without a zone change; before the change, or from it, with one. A zero bound
// is no bound. A counter of the zone no longer (or not yet) in force is not reserved against by the requests of
// the rest of its period: it receives them from the ledger at the folds (sprint 5.3, ADR 0051 point 1).
func (m modelTenant) served(start time.Time) servedSpan {
	switch {
	case m.cal.Previous == nil:
		return servedSpan{}
	case start.Before(m.cal.From):
		return servedSpan{to: m.cal.From}
	default:
		return servedSpan{from: m.cal.From}
	}
}

// servedSpan is an interval of request starts, [from, to); a zero bound is no bound.
type servedSpan struct{ from, to time.Time }

// union is the smallest span that holds both.
func (a servedSpan) union(b servedSpan) servedSpan {
	if b.from.IsZero() || (!a.from.IsZero() && b.from.Before(a.from)) {
		a.from = b.from
	}
	if b.to.IsZero() || (!a.to.IsZero() && b.to.After(a.to)) {
		a.to = b.to
	}
	return a
}

func mustCal(t *testing.T, zone string) *limits.Calendar {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	c, err := limits.NewCalendar(loc)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// limitsOf returns the period limits a request of the tenant meets: the tenant's requests and tokens of the
// day, its budget in the request's currency, the service account's tokens of the day and the key's tokens of
// the month (as the resolver leaves out a budget in another currency).
func (m modelTenant) limitsOf(start time.Time, sa, key, cur string, scale int64) []limits.Limit {
	cal := m.at(start)
	day, month := cal.Of(limits.PerDay, start), cal.Of(limits.PerMonth, start)
	mk := func(kind limits.SubjectKind, id string, metric limits.Metric, max int64, p limits.Period) limits.Limit {
		return limits.Limit{Tenant: m.id, Subject: kind, ID: id, Metric: metric, Max: max, Level: limits.LevelTenant, RuleID: "00000000-0000-4000-8000-000000000001", Period: p}
	}
	out := []limits.Limit{
		mk(limits.SubjectTenant, "", limits.RequestsPerDay, 700*scale, day),
		mk(limits.SubjectTenant, "", limits.TokensPerDay, 90_000*scale, day),
		mk(limits.SubjectServiceAccount, sa, limits.TokensPerDay, 12_000*scale, day),
		mk(limits.SubjectKey, key, limits.TokensPerMonth, 400_000*scale, month),
	}
	b := mk(limits.SubjectTenant, "", limits.CostPerDay, 60_000_000*scale, day) // 60 units
	b.Currency = cur
	return append(out, b)
}

// trafficReq is one request of the model.
type trafficReq struct {
	tn                   modelTenant
	sa, key, cur         string
	estTokens, actTokens int64
	estCost, actCost     pricing.Decimal
	instance             int
	commitDelay          time.Duration
	scale                int64
	onlyRelease          bool
}

// issue sends the request to its instance: ensure, reserve, settle, and hand the record to the writer. It
// returns whether it was admitted and the limits it was reserved against.
func (w *world) issue(ctx context.Context, r trafficReq) (bool, []limits.Limit) {
	w.t.Helper()
	in := w.inst[r.instance]
	start := in.now()
	ls := r.tn.limitsOf(start, r.sa, r.key, r.cur, r.scale)
	req := limits.Request{ID: "q", Limits: ls, Start: start, Estimate: limits.Amounts{Tokens: r.estTokens, Cost: pricing.Cost{Known: true, Amount: r.estCost, Currency: r.cur}}, TTL: 2 * time.Minute}
	res, ref, err := in.reserve(ctx, req)
	if err != nil {
		w.t.Fatalf("reserve on instance %d: %v", r.instance, err)
	}
	if ref != nil {
		return false, ls
	}
	if r.onlyRelease {
		if err := in.sh.Release(ctx, res); err != nil {
			w.t.Fatalf("release: %v", err)
		}
		return true, ls
	}
	if err := in.sh.Settle(ctx, res, limits.Amounts{Tokens: r.actTokens, Cost: pricing.Cost{Known: true, Amount: r.actCost, Currency: r.cur}}); err != nil {
		w.t.Fatalf("settle: %v", err)
	}
	in.hand(r.tn.id, dbtest.UsageRow{StartedAt: start, PrincipalID: r.sa, KeyID: r.key, InputTokens: r.actTokens, Cost: r.actCost.String(), Currency: r.cur}, start.Add(r.commitDelay))
	return true, ls
}

// ledgerSum is what the ledger holds for the counter of l: every record of its period, committed at the
// time of the call.
func (w *world) ledgerSum(ctx context.Context, l limits.Limit) limits.Amount {
	w.t.Helper()
	rows, err := w.ledger.inner.Usage(ctx, l.Tenant, l.Period.Start, l.Period.End, l.Period.End)
	if err != nil {
		w.t.Fatalf("ledger: %v", err)
	}
	return limits.Sum(l, rows)
}

// ledgerServed is what the ledger holds for the counter of l from the requests that were reserved against it:
// the records of its period that started within sp, committed at the time of the call.
func (w *world) ledgerServed(ctx context.Context, l limits.Limit, sp servedSpan) limits.Amount {
	w.t.Helper()
	from, to := l.Period.Start, l.Period.End
	if sp.from.After(from) {
		from = sp.from
	}
	if !sp.to.IsZero() && sp.to.Before(to) {
		to = sp.to
	}
	if !to.After(from) {
		return limits.Amount{}
	}
	rows, err := w.ledger.inner.Usage(ctx, l.Tenant, from, to, to)
	if err != nil {
		w.t.Fatalf("ledger: %v", err)
	}
	return limits.Sum(l, rows)
}

func limitKey(l limits.Limit) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s/%d", l.Tenant, l.Subject, l.ID, l.Metric, l.Currency, l.Period.Start.Unix())
}

func sameAmount(a, b limits.Amount) bool { return a.N == b.N && a.Cost.Cmp(b.Cost) == 0 }

func amountString(a limits.Amount) string { return fmt.Sprintf("%d / %s", a.N, a.Cost) }

func randDecimal(t *testing.T, rng *rand.Rand, units int) pricing.Decimal {
	t.Helper()
	d, err := pricing.ParseDecimal(fmt.Sprintf("%d.%06d%012d", rng.IntN(units), rng.IntN(1_000_000), rng.IntN(1_000_000_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// smallDecimal is a random cost below 0.1 with 18 fraction digits: requests cheap enough that a budget of 60
// units admits most of the run.
func smallDecimal(t *testing.T, rng *rand.Rand) pricing.Decimal {
	t.Helper()
	d, err := pricing.ParseDecimal(fmt.Sprintf("0.0%06d%011d", rng.IntN(1_000_000), rng.IntN(100_000_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// compareCounters checks every counter in seen against the ledger: exactly (exact), or counted >= what the
// ledger holds of the requests reserved against the counter (w.served: by default every request of its period).
// Before the cut passes them, the records of requests reserved against another counter (of the other zone around
// a zone change) reach a counter only through the folds: they are no lower bound.
func (w *world) compareCounters(ctx context.Context, seen map[string]limits.Limit, exact bool, st limits.PeriodStore, when string) (compared int) {
	w.t.Helper()
	for key, l := range seen {
		got, ok, err := st.Counted(ctx, l)
		if err != nil {
			w.t.Fatalf("%s: counted: %v", when, err)
		}
		if !ok {
			continue
		}
		want := w.ledgerSum(ctx, l)
		if !exact {
			want = w.ledgerServed(ctx, l, w.served[key])
		}
		switch {
		case exact && !sameAmount(got, want):
			w.t.Errorf("%s: counter %s counts %s, the ledger holds %s", when, key, amountString(got), amountString(want))
		case !exact && (got.N < want.N || got.Cost.Cmp(want.Cost) < 0):
			w.t.Errorf("%s: counter %s counts %s, less than the ledger's %s: a record was lost", when, key, amountString(got), amountString(want))
		}
		compared++
	}
	return compared
}

// TestSharedEqualsLedger is T-1173, the exit test for quotas and budgets: three stores, reconcilers and
// writers; random traffic over a day boundary, two currencies, two zones and a zone change pending; clocks
// offset by 0, +700 ms and -700 ms. Before the cut has passed every counter counts at least the ledger's records
// of the requests reserved against it (around the zone change, those that started while its zone was in force);
// once it has, every counter equals limits.Sum over the ledger exactly, decimal for decimal.
func TestSharedEqualsLedger(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 3, worldOpts{offsets: []time.Duration{0, 700 * time.Millisecond, -700 * time.Millisecond}})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	utcCal, rome := mustCal(t, "UTC"), mustCal(t, "Europe/Rome")
	tenants := []modelTenant{
		{id: w.d.SeedTenant(t, "eq-a"), cal: limits.TenantCalendar{Current: utcCal}},
		{id: w.d.SeedTenant(t, "eq-b"), cal: limits.TenantCalendar{Current: rome}},
		{id: w.d.SeedTenant(t, "eq-c"), cal: limits.TenantCalendar{Current: rome, Previous: utcCal, From: w.now().Add(20 * time.Hour)}},
	}
	rng := rand.New(rand.NewPCG(1173, 1))
	total := 3000
	// The cost of a request: in the full run cheap, so that the requests of the day run out before the budget;
	// in the short run, with a fifth of the requests, about one unit, so that budgets run out: both refuse.
	cost := smallDecimal
	if testing.Short() {
		total = 600
		cost = func(t *testing.T, rng *rand.Rand) pricing.Decimal { return randDecimal(t, rng, 2) }
	}
	seen := map[string]limits.Limit{}
	admitted, refused := 0, 0
	lastTick := w.now()
	var lastStart time.Time
	currencies := []string{"EUR", "USD"}
	for n := range total {
		w.clk.advance(time.Duration(rng.IntN(61)) * time.Second * 1500 / time.Duration(max(1, total/60)) / 25)
		if w.now().Sub(lastTick) >= testInterval {
			lastTick = w.now()
			w.tickAll()
		}
		est := int64(10 + rng.IntN(190))
		r := trafficReq{tn: tenants[rng.IntN(3)], sa: saID(rng.IntN(2)), key: "key-" + strconv.Itoa(rng.IntN(2)),
			cur: currencies[rng.IntN(2)], estTokens: est, actTokens: int64(rng.IntN(int(est*3/2) + 1)),
			estCost: cost(t, rng), instance: rng.IntN(3), commitDelay: time.Duration(rng.IntN(91)) * time.Second, scale: 1}
		r.actCost = r.estCost.MulInt(int64(rng.IntN(3))).DivPow10(0)
		ok, ls := w.issue(ctx, r)
		if ok {
			admitted++
			lastStart = w.inst[r.instance].now()
			sp := r.tn.served(lastStart)
			for _, l := range ls {
				k, span := limitKey(l), sp
				if old, ok := w.served[k]; ok {
					span = old.union(sp)
				}
				seen[k], w.served[k] = l, span
			}
		} else {
			refused++
		}
		if (n+1)%(total/3) == 0 {
			w.compareCounters(ctx, seen, false, w.inst[n%3].sh, "mid-run")
		}
	}
	t.Logf("%d admitted, %d refused of %d", admitted, refused, total)
	if admitted < total/2 || refused == 0 {
		t.Errorf("%d admitted and %d refused of %d: the traffic must have both", admitted, refused, total)
	}
	// Stop. Every record is committed; the cut passes the last request after a horizon and an interval.
	for range 40 {
		w.clk.advance(testInterval)
		w.tickAll()
		done := true
		for _, in := range w.inst {
			if in.rec.Stats().LastCut.Before(lastStart.Add(time.Minute)) {
				done = false
			}
		}
		if done {
			break
		}
	}
	w.clk.advance(testInterval)
	w.tickAll()
	for i, in := range w.inst {
		if cut := in.rec.Stats().LastCut; cut.Before(lastStart) {
			t.Fatalf("instance %d: the cut %v has not passed the last request %v", i, cut, lastStart)
		}
		if n := w.compareCounters(ctx, seen, true, in.sh, "after the cut, instance "+strconv.Itoa(i)); n == 0 {
			t.Errorf("instance %d: no counter was left to compare", i)
		}
	}
	if o, _ := w.inst[0].sh.Outstanding(ctx); o != 0 {
		t.Errorf("%d reservations outstanding at the end", o)
	}
}

// TestSharedInstallRace is T-1169: two stores load one tenant at once with different cuts; every counter is
// consistent and counts the ledger plus the live minutes.
func TestSharedInstallRace(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 2, worldOpts{})
	ctx := context.Background()
	utcCal := mustCal(t, "UTC")
	for round := range 12 {
		// The rounds can outlast the generation's 15 s of real time on a loaded machine: it is renewed as the
		// running instances' heartbeats would (every 5 s), before the round holds instance 0's cut back.
		for _, in := range w.inst {
			if err := in.sh.Beat(ctx); err != nil {
				t.Fatalf("round %d: heartbeat of instance %d: %v", round, in.idx, err)
			}
		}
		tn := modelTenant{id: w.d.SeedTenant(t, "race-"+strconv.Itoa(round)), cal: limits.TenantCalendar{Current: utcCal}}
		now := w.now()
		var rows []dbtest.UsageRow
		for k := range 40 {
			rows = append(rows, dbtest.UsageRow{StartedAt: now.Add(-time.Duration(k*17) * time.Minute).Add(-time.Duration(k+1) * time.Second), PrincipalID: saID(0), KeyID: "key-0", InputTokens: int64(10 + k), Cost: "0.000000000000000" + strconv.Itoa(1+k%9), Currency: "EUR"})
		}
		w.d.SeedUsage(t, tn.id, rows...)
		ls := tn.limitsOf(now, saID(0), "key-0", "EUR", 1)
		old := now.Add(-45 * time.Minute)
		w.inst[0].mu.Lock()
		w.inst[0].pending = append(w.inst[0].pending, pendingRec{tn: tn.id, start: old, commitAt: now.Add(time.Hour)}) // holds its cut back
		w.inst[0].mu.Unlock()
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		start := make(chan struct{})
		for _, in := range w.inst {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- in.rec.Ensure(ctx, tn.id, ls)
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: ensure: %v", round, err)
			}
		}
		w.inst[0].mu.Lock()
		w.inst[0].pending = nil
		w.inst[0].mu.Unlock()
		for _, in := range w.inst {
			for _, l := range ls {
				got, ok, err := in.sh.Counted(ctx, l)
				if err != nil || !ok {
					t.Fatalf("round %d: counted %s: %v %v", round, l.Metric, ok, err)
				}
				if want := w.ledgerSum(ctx, l); !sameAmount(got, want) {
					t.Errorf("round %d: instance %d counts %s for %s, the ledger plus the live minutes hold %s", round, in.idx, amountString(got), l.Metric, amountString(want))
				}
			}
		}
	}
}

// TestSharedRoundTrips is T-1170: one command for a reserve and one for a settle in steady state, and no
// database query on either; the first use of a period counter is the sequence of section 5.1.
func TestSharedRoundTrips(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 1, worldOpts{})
	ctx := context.Background()
	in := w.inst[0]
	tn := modelTenant{id: w.d.SeedTenant(t, "trips"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	w.d.SeedUsage(t, tn.id, dbtest.UsageRow{StartedAt: w.now().Add(-time.Hour), PrincipalID: saID(0), KeyID: "key-0", InputTokens: 5})
	ls := tn.limitsOf(w.now(), saID(0), "key-0", "EUR", 1)
	req := limits.Request{ID: "trips", Limits: ls, Start: w.now(), Estimate: limits.Amounts{Tokens: 10, Cost: pricing.Cost{Known: true, Amount: pricing.Decimal{}, Currency: "EUR"}}, TTL: time.Minute}

	// First use: reserve answers "not loaded"; the load reads the ledger once; install; reserve.
	if _, _, err := in.sh.Reserve(ctx, req); !errors.Is(err, limits.ErrNotLoaded) {
		t.Fatalf("the first reserve: %v, want ErrNotLoaded", err)
	}
	if err := in.rec.Ensure(ctx, tn.id, ls); err != nil {
		t.Fatal(err)
	}
	res, ref, err := in.sh.Reserve(ctx, req)
	if err != nil || ref != nil {
		t.Fatalf("the reserve after the load: %v %v", ref, err)
	}
	var got []string
	for _, c := range in.spy.taken() {
		got = append(got, c.script)
	}
	if want := "reserve install reserve"; strings.Join(got, " ") != want {
		t.Errorf("the first use sent %q, want %q (section 5.1)", strings.Join(got, " "), want)
	}
	// The load is the ledger aggregate of today's first use: one query per distinct period of the request.
	periods := map[[2]int64]bool{}
	for _, l := range ls {
		if !l.Period.Start.IsZero() {
			periods[[2]int64{l.Period.Start.UnixNano(), l.Period.End.UnixNano()}] = true
		}
	}
	if n := w.ledger.n(); n != len(periods) || n == 0 {
		t.Errorf("%d ledger queries for the first use, want %d (one per distinct period)", n, len(periods))
	}
	if err := in.sh.Settle(ctx, res, limits.Amounts{Tokens: 10}); err != nil {
		t.Fatal(err)
	}

	// Steady state.
	before, queries := len(in.spy.taken()), w.ledger.n()
	for range 20 {
		if err := in.rec.Ensure(ctx, tn.id, ls); err != nil {
			t.Fatal(err)
		}
		r, ref, err := in.sh.Reserve(ctx, req)
		if err != nil || ref != nil {
			t.Fatalf("steady reserve: %v %v", ref, err)
		}
		if err := in.sh.Settle(ctx, r, limits.Amounts{Tokens: 10}); err != nil {
			t.Fatal(err)
		}
	}
	calls := in.spy.taken()[before:]
	if len(calls) != 40 {
		t.Errorf("%d commands for 20 reserves and 20 settles, want 40 (one each)", len(calls))
	}
	for i, c := range calls {
		if want := []string{"reserve", "settle"}[i%2]; c.script != want {
			t.Errorf("command %d is %q, want %q", i, c.script, want)
			break
		}
	}
	if n := w.ledger.n() - queries; n != 0 {
		t.Errorf("%d database queries in steady state, want none", n)
	}
}

// TestSharedCanary is T-1172: after a mixed run, no secret canary in any key or value of the prefix and none
// in the log; the keys hold identifiers only.
func TestSharedCanary(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 2, worldOpts{})
	ctx := context.Background()
	tn := modelTenant{id: w.d.SeedTenant(t, "canary"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	const nameCanary, keyCanary = "CANARY-MODEL-NAME-7c1f", "CANARY-KEY-MATERIAL-9a2e"
	for i := range 30 {
		ls := tn.limitsOf(w.now(), saID(0), "key-0", "EUR", 1)
		for j := range ls {
			ls[j].Provider, ls[j].Model = nameCanary, nameCanary // names never reach the store
		}
		in := w.inst[i%2]
		req := limits.Request{ID: "req-" + keyCanary[:0] + strconv.Itoa(i), Limits: ls, Start: in.now(), Estimate: limits.Amounts{Tokens: 20, Cost: pricing.Cost{Known: true, Amount: dec(t, "0.5"), Currency: "EUR"}}, TTL: time.Minute}
		res, ref, err := in.reserve(ctx, req)
		if err != nil || ref != nil {
			t.Fatalf("reserve %d: %v %v", i, ref, err)
		}
		if i%3 == 0 {
			_ = in.sh.Release(ctx, res)
		} else {
			_ = in.sh.Settle(ctx, res, limits.Amounts{Tokens: 15, Cost: pricing.Cost{Known: true, Amount: dec(t, "0.25"), Currency: "EUR"}})
		}
	}
	w.clk.advance(testInterval)
	w.tickAll()
	pw := readSecretFile(t, "PANDOKOS_TEST_VALKEY_PASSWORD_FILE")
	dbpw := w.d.Env(t)
	keys := w.srv.Keys(t)
	if len(keys) == 0 {
		t.Fatal("no key in the prefix")
	}
	for k, v := range keys {
		for _, canary := range []string{nameCanary, keyCanary, pw} {
			if canary != "" && (strings.Contains(k, canary) || strings.Contains(v, canary)) {
				t.Errorf("a secret or a name reached the key %s", k)
			}
		}
		if strings.Contains(v, "gpt-") || strings.Contains(k, "gpt-") {
			t.Errorf("a model name in %s", k)
		}
	}
	for _, in := range w.inst {
		out := in.logs.String()
		for _, canary := range []string{nameCanary, keyCanary, pw, tn.id.String()} {
			if canary != "" && strings.Contains(out, canary) {
				t.Errorf("instance %d logged %q", in.idx, canary)
			}
		}
		for _, kv := range dbpw {
			if _, v, ok := strings.Cut(kv, "="); ok && len(v) > 12 && strings.Contains(out, v) {
				t.Errorf("instance %d logged a value of the database environment", in.idx)
			}
		}
	}
}

func dec(t *testing.T, s string) pricing.Decimal {
	t.Helper()
	d, err := pricing.ParseDecimal(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestSharedFoldOnce is T-1174: three reconcilers ticking together for 100 rounds add no interval twice;
// the holder of the lease makes the others skip the tenant; a fold killed half-way is completed by the next
// pass.
func TestSharedFoldOnce(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 3, worldOpts{})
	ctx := context.Background()
	tn := modelTenant{id: w.d.SeedTenant(t, "fold"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	rng := rand.New(rand.NewPCG(1174, 1))
	seen := map[string]limits.Limit{}
	round := func(_ int, tick bool) {
		for range 6 {
			w.clk.advance(time.Duration(10+rng.IntN(50)) * time.Second)
			r := trafficReq{tn: tn, sa: saID(0), key: "key-0", cur: "EUR", estTokens: 50, actTokens: int64(rng.IntN(60)), estCost: randDecimal(t, rng, 1), instance: rng.IntN(3), scale: 100}
			r.actCost = r.estCost
			if ok, ls := w.issue(ctx, r); ok {
				for _, l := range ls {
					seen[limitKey(l)] = l
				}
			}
		}
		if tick {
			w.tickAll()
		}
	}
	// The lease: the first holder waits at its foldapply until both others have been told to skip.
	round(0, false)
	// An instance folds the tenants it serves: each of the three serves this one.
	for i := range w.inst {
		r := trafficReq{tn: tn, sa: saID(0), key: "key-0", cur: "EUR", estTokens: 50, actTokens: 40, estCost: randDecimal(t, rng, 1), instance: i, scale: 100}
		r.actCost = r.estCost
		if ok, ls := w.issue(ctx, r); ok {
			for _, l := range ls {
				seen[limitKey(l)] = l
			}
		}
	}
	for _, in := range w.inst {
		in.commit()
	}
	w.clk.advance(testHorizon + 2*time.Minute)
	toldHeld := func() int {
		n := 0
		for _, in := range w.inst {
			n += in.spy.count("foldbegin", 6)
		}
		return n
	}
	// Whichever instance gets the lease waits at its foldapply until the other two have been told to skip.
	for _, in := range w.inst {
		in.spy.setBefore(func(script string, _, _ []string) error {
			if script == "foldapply" {
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) && toldHeld() < 2 {
					time.Sleep(10 * time.Millisecond)
				}
			}
			return nil
		})
	}
	w.tickAll()
	for _, in := range w.inst {
		in.spy.setBefore(nil)
	}
	if n := toldHeld(); n != 2 {
		t.Errorf("%d instances were told the lease is held, want the 2 that did not hold it", n)
	}
	for r := range 100 {
		round(r, false)
		for _, in := range w.inst {
			in.commit()
		}
		w.clk.advance(testInterval)
		w.tickAll()
		for _, in := range w.inst {
			in.commit()
		}
		if r%10 == 9 {
			// Every record is committed and every reservation settled: a counter counts the ledger, never more.
			w.compareCounters(ctx, seen, true, w.inst[r%3].sh, "round "+strconv.Itoa(r))
		}
	}
	// A fold that dies after applying its counters and before giving the lease back.
	round(0, false)
	for _, in := range w.inst {
		in.commit()
	}
	w.clk.advance(testHorizon + 2*time.Minute)
	killed := false
	w.inst[0].spy.setBefore(func(script string, _, _ []string) error {
		if script == "foldend" && !killed {
			killed = true
			return errors.New("the process died here")
		}
		return nil
	})
	w.tick(0)
	w.inst[0].spy.setBefore(nil)
	if !killed {
		t.Fatal("the fold of instance 0 never reached foldend")
	}
	w.clk.advance(testInterval)
	w.tick(0) // the next pass reads the pieces from the counters' own cuts and completes the fold
	w.compareCounters(ctx, seen, true, w.inst[0].sh, "after a fold killed half-way")
	w.clk.advance(testInterval)
	w.tickAll()
	w.compareCounters(ctx, seen, true, w.inst[1].sh, "after the next round")
}

// TestSharedCutHeldByMember is T-1175: a member with an old pending record holds the cut; a silent member
// holds it for one horizon and is then forgotten; leave frees it at once; the cut never moves back.
func TestSharedCutHeldByMember(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 3, worldOpts{})
	ctx := context.Background()
	tn := modelTenant{id: w.d.SeedTenant(t, "cut"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	var last time.Time
	cutOf := func(i int) time.Time {
		t.Helper()
		c := w.inst[i].rec.Stats().LastCut
		if c.Before(last) {
			t.Fatalf("the cut went back from %v to %v", last, c)
		}
		last = c
		return c
	}
	traffic := func() {
		r := trafficReq{tn: tn, sa: saID(0), key: "key-0", cur: "EUR", estTokens: 10, actTokens: 10, instance: 0, scale: 100}
		r.estCost = dec(t, "0.1")
		r.actCost = r.estCost
		w.issue(ctx, r)
	}
	traffic()
	w.inst[0].commit()
	w.clk.advance(testHorizon + time.Minute)
	for i := range 3 {
		w.tick(i)
	}
	base := cutOf(0)
	if base.IsZero() {
		t.Fatal("the cut did not advance with every member current")
	}

	// A member with an old pending record holds the cut at its start.
	stuck := w.now().Add(-5 * time.Minute)
	w.inst[1].mu.Lock()
	w.inst[1].pending = append(w.inst[1].pending, pendingRec{tn: tn.id, start: stuck, commitAt: w.now().Add(24 * time.Hour)})
	w.inst[1].mu.Unlock()
	w.clk.advance(testInterval)
	for i := range 3 {
		w.tick(i)
	}
	if c := cutOf(0); c.After(stuck) {
		t.Errorf("the cut %v passed the old pending record of a member (%v)", c, stuck)
	}
	// Its record commits: the cut is free to move.
	w.inst[1].mu.Lock()
	w.inst[1].pending = nil
	w.inst[1].mu.Unlock()
	for range 2 { // the safe point a member published is the one of its last heartbeat: one round old
		w.clk.advance(testInterval)
		for i := range 3 {
			w.tick(i)
		}
	}
	if c := cutOf(0); !c.After(stuck) {
		t.Errorf("the cut %v did not move once the record was committed", c)
	}

	// A member that falls silent holds the cut for one horizon and is then forgotten.
	w.inst[2].mu.Lock()
	w.inst[2].pending = append(w.inst[2].pending, pendingRec{tn: tn.id, start: w.now(), commitAt: w.now().Add(24 * time.Hour)})
	w.inst[2].mu.Unlock()
	w.tick(2)
	w.crash(2)
	silentAt := w.now()
	for range 3 {
		w.clk.advance(testInterval)
		w.tick(0)
		w.tick(1)
		if w.now().Sub(silentAt) < testHorizon-time.Minute {
			if c := cutOf(0); c.After(silentAt.Truncate(time.Minute)) {
				t.Fatalf("at %v after the member's last heartbeat the cut is %v: a silent member holds it for a horizon", w.now().Sub(silentAt), c)
			}
		}
	}
	w.clk.advance(testHorizon)
	w.tick(0)
	w.tick(1)
	if c := cutOf(0); !c.After(silentAt) {
		t.Errorf("the cut %v is still held by a member silent for more than a horizon (%v)", c, silentAt)
	}

	// leave frees the cut at once.
	w.inst[1].mu.Lock()
	w.inst[1].pending = append(w.inst[1].pending, pendingRec{tn: tn.id, start: w.now(), commitAt: w.now().Add(24 * time.Hour)})
	w.inst[1].mu.Unlock()
	w.tick(1)
	w.clk.advance(testInterval)
	w.tick(0)
	held := cutOf(0)
	w.inst[1].mu.Lock()
	w.inst[1].pending, w.inst[1].dead = nil, true
	w.inst[1].mu.Unlock()
	if err := w.inst[1].sh.Leave(ctx); err != nil {
		t.Fatal(err)
	}
	w.clk.advance(testInterval)
	w.tick(0)
	if c := cutOf(0); !c.After(held) {
		t.Errorf("the cut %v did not move after the member left (was %v)", c, held)
	}
}

// TestSharedRebase is T-1176: a base made wrong by hand is right after the hourly rebase; a rebase whose cut
// is stale changes nothing.
func TestSharedRebase(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 2, worldOpts{})
	ctx := context.Background()
	tn := modelTenant{id: w.d.SeedTenant(t, "rebase"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	rng := rand.New(rand.NewPCG(1176, 1))
	seen := map[string]limits.Limit{}
	for range 20 {
		w.clk.advance(30 * time.Second)
		r := trafficReq{tn: tn, sa: saID(0), key: "key-0", cur: "EUR", estTokens: 30, actTokens: 25, estCost: randDecimal(t, rng, 1), instance: rng.IntN(2), scale: 100}
		r.actCost = r.estCost
		if ok, ls := w.issue(ctx, r); ok {
			for _, l := range ls {
				seen[limitKey(l)] = l
			}
		}
	}
	for _, in := range w.inst {
		in.commit()
	}
	w.clk.advance(testHorizon + 2*time.Minute)
	w.tickAll()
	w.compareCounters(ctx, seen, true, w.inst[0].sh, "before the tampering")

	// Break every base by hand.
	admin := w.srv.Admin(t)
	broken := 0
	for k, v := range w.srv.Keys(t) {
		if strings.Contains(k, ":p:") && strings.HasPrefix(v, "hash ") {
			if _, err := admin.Do(ctx, "HSET", k, "b", "123456789"); err != nil {
				t.Fatal(err)
			}
			broken++
		}
	}
	if broken == 0 {
		t.Fatal("no period counter to break")
	}
	// A rebase whose cut is stale: instance 0 starts one while instance 1 folds, so the counters' cut is no
	// longer the one it expected. It changes nothing (the wrong base it was given, a negative one, never lands).
	var stale sync.Once
	w.inst[0].spy.setBefore(func(script string, _, _ []string) error {
		if script == "rebase" {
			stale.Do(func() {
				w.clk.advance(testInterval)
				w.inst[1].commit()
				w.inst[1].rec.Tick(ctx)
			})
		}
		return nil
	})
	w.clk.advance(time.Hour + time.Minute) // the rebase is due
	w.tick(0)
	w.inst[0].spy.setBefore(nil)
	// After the hourly rebase by either instance, the bases are the ledger's.
	for range 3 {
		w.clk.advance(time.Hour + time.Minute)
		w.tickAll()
	}
	if n := w.compareCounters(ctx, seen, true, w.inst[1].sh, "after the hourly rebase"); n == 0 {
		t.Error("no counter left to compare after the rebase")
	}
}

// TestSharedEvents is T-1177: with three stores a threshold and an exhausted limit are one row each per
// period, with the observed value.
func TestSharedEvents(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newInstances(t, 3, worldOpts{events: func(d *dbtest.Database, _ int) limits.EventSink {
		wr, err := limits.NewEventWriter(limits.EventWriterOptions{DB: d.Open(t, store.RoleGateway), Logger: slog.New(slog.DiscardHandler), Now: time.Now})
		if err != nil {
			t.Fatal(err)
		}
		go wr.Run(ctx)
		return wr
	}})
	tn := modelTenant{id: w.d.SeedTenant(t, "events"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	rule := ruleUUID(77)
	mkLimit := func(start time.Time) limits.Limit {
		l := tn.limitsOf(start, saID(0), "key-0", "EUR", 1)[0] // tenant requests per day
		l.Max, l.RuleID = 10, rule
		l.Marks = []limits.Mark{{At: 5, Percent: 50, RuleID: rule, Level: limits.LevelTenant, Value: 10}}
		return l
	}
	for i := range 14 { // the limit is 10: four are refused, from any instance
		in := w.inst[i%3]
		l := mkLimit(in.now())
		res, ref, err := in.reserve(ctx, limits.Request{ID: "e" + strconv.Itoa(i), Limits: []limits.Limit{l}, Start: in.now(), TTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		if ref != nil {
			continue
		}
		if err := in.sh.Settle(ctx, res, limits.Amounts{}); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Eventually(t, 15*time.Second, "the event rows", func() bool { return countEvents(t, w.d, tn.id) >= 2 })
	time.Sleep(500 * time.Millisecond)
	if n := countEvents(t, w.d, tn.id); n != 2 {
		t.Fatalf("%d event rows for 3 instances, want one threshold and one exhausted", n)
	}
	rows := map[string]string{}
	err := w.d.Open(t, store.RoleAdmin).WithTenant(ctx, tn.id, func(ctx context.Context, tx store.Tx) error {
		r, err := tx.Query(ctx, `SELECT kind || ':' || percent::text, observed::text FROM pandokos.limit_event`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var k, o string
			if err := r.Scan(&k, &o); err != nil {
				return err
			}
			rows[k] = o
		}
		return r.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := rows["threshold_reached:50"]; !ok || !observedBetween(o, 5, 10) {
		t.Errorf("threshold row %v: observed must be what the counter held when the mark was crossed (5 to 10)", rows)
	}
	if o, ok := rows["exhausted:0"]; !ok || !observedBetween(o, 10, 10) {
		t.Errorf("exhausted row %v: observed must be the limit, 10", rows)
	}
}

func observedBetween(s string, lo, hi int64) bool {
	d, err := pricing.ParseDecimal(s)
	if err != nil {
		return false
	}
	return d.Cmp(pricing.Decimal{}.Add(decOf(lo))) >= 0 && d.Cmp(decOf(hi)) <= 0
}

func decOf(n int64) pricing.Decimal {
	d, _ := pricing.ParseDecimal(strconv.FormatInt(n, 10))
	return d
}

func readSecretFile(t *testing.T, env string) string {
	t.Helper()
	p := os.Getenv(env)
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}
