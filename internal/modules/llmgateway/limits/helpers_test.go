package limits

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	_ "time/tzdata" // the zones of the tests come from the embedded database

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// clock is a fake clock safe for concurrent use.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)} }

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// logBuffer collects log output; it is safe for concurrent use.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newLogger() (*slog.Logger, *logBuffer) {
	b := &logBuffer{}
	return slog.New(slog.NewJSONHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})), b
}

func newMemory(tb testing.TB, clk *clock) (*Memory, *logBuffer) {
	tb.Helper()
	l, b := newLogger()
	m, err := NewMemory(MemoryOptions{Logger: l, Now: clk.now})
	if err != nil {
		tb.Fatal(err)
	}
	return m, b
}

// tid returns a tenant ID that differs per n.
func tid(n byte) tenant.ID {
	var id tenant.ID
	id[0], id[15] = 0xAB, n
	return id
}

func lim(t tenant.ID, kind SubjectKind, id string, m Metric, max int64) Limit {
	return Limit{Tenant: t, Subject: kind, ID: id, Metric: m, Max: max, Level: LevelTenant}
}

// nineLimits returns the nine limits of a request in the order of resolution, with the same
// maxima for every subject.
func nineLimits(t tenant.ID, conc, reqs, toks int64) []Limit {
	var out []Limit
	for _, k := range SubjectKinds() {
		id := ""
		switch k {
		case SubjectServiceAccount:
			id = "sa-1"
		case SubjectKey:
			id = "key-1"
		}
		out = append(out,
			lim(t, k, id, ConcurrentRequests, conc),
			lim(t, k, id, RequestsPerMinute, reqs),
			lim(t, k, id, TokensPerMinute, toks))
	}
	return out
}

func request(id string, ttl time.Duration, tokens int64, limits ...Limit) Request {
	return Request{ID: id, Limits: limits, Estimate: Amounts{Tokens: tokens}, TTL: ttl}
}

// mustReserve reserves and fails the test unless the request was admitted.
func mustReserve(tb testing.TB, s Store, r Request) Reservation {
	tb.Helper()
	res, ref, err := s.Reserve(context.Background(), r)
	if err != nil {
		tb.Fatalf("reserve %s: %v", r.ID, err)
	}
	if ref != nil {
		tb.Fatalf("reserve %s refused: %+v", r.ID, *ref)
	}
	return res
}

// mustRefuse reserves and fails the test unless the request was refused.
func mustRefuse(tb testing.TB, s Store, r Request) *Refusal {
	tb.Helper()
	_, ref, err := s.Reserve(context.Background(), r)
	if err != nil {
		tb.Fatalf("reserve %s: %v", r.ID, err)
	}
	if ref == nil {
		tb.Fatalf("reserve %s was admitted, want a refusal", r.ID)
	}
	return ref
}

// headroom returns how much a limit has left, without changing anything: for tokens the
// remaining amount reported by the refusal of an estimate that cannot fit; for requests and
// concurrency the number of reservations that fit, taken and given back.
func headroom(tb testing.TB, s Store, l Limit) int64 {
	tb.Helper()
	ctx := context.Background()
	if l.Metric == TokensPerMinute {
		_, ref, err := s.Reserve(ctx, request("probe", time.Hour, l.Max+1, l))
		if err != nil || ref == nil {
			tb.Fatalf("probe of %s: refusal %v, error %v", l.Metric, ref, err)
		}
		return ref.Remaining
	}
	var held []Reservation
	for {
		res, ref, err := s.Reserve(ctx, request("probe", time.Hour, 0, l))
		if err != nil {
			tb.Fatalf("probe of %s: %v", l.Metric, err)
		}
		if ref != nil {
			break
		}
		held = append(held, res)
		if int64(len(held)) > l.Max {
			tb.Fatalf("probe of %s: more reservations than the limit %d", l.Metric, l.Max)
		}
	}
	for _, r := range held {
		if err := s.Release(ctx, r); err != nil {
			tb.Fatalf("probe release: %v", err)
		}
	}
	return int64(len(held))
}

func headrooms(tb testing.TB, s Store, ls []Limit) []int64 {
	tb.Helper()
	out := make([]int64, len(ls))
	for i, l := range ls {
		out[i] = headroom(tb, s, l)
	}
	return out
}

func equalInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// seedOf returns the seed of a property test, from PANDOKOS_TEST_SEED or the clock, and logs it.
func seedOf(tb testing.TB) uint64 {
	tb.Helper()
	seed := uint64(time.Now().UnixNano())
	if s := os.Getenv("PANDOKOS_TEST_SEED"); s != "" {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			tb.Fatalf("PANDOKOS_TEST_SEED: %v", err)
		}
		seed = n
	}
	tb.Logf("seed %d (set PANDOKOS_TEST_SEED to reproduce)", seed)
	return seed
}

func rngOf(seed uint64, n int) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(n)+0x9E3779B97F4A7C15))
}

// schedules returns the number of schedules of a property test.
func schedules() int {
	if testing.Short() {
		return 200
	}
	return 2000
}

// ---- sprint 5.2 helpers -------------------------------------------------------------------

// dec parses a decimal.
func dec(tb testing.TB, s string) pricing.Decimal {
	tb.Helper()
	d, err := pricing.ParseDecimal(s)
	if err != nil {
		tb.Fatalf("decimal %q: %v", s, err)
	}
	return d
}

// micro returns n millionths as a decimal.
func micro(n int64) pricing.Decimal {
	d, err := pricing.ParseDecimal(strconv.FormatInt(n, 10))
	if err != nil {
		panic(err)
	}
	return d.DivPow10(6)
}

// known is a known cost in a currency.
func known(cur string, d pricing.Decimal) pricing.Cost {
	return pricing.Cost{Known: true, Amount: d, Currency: cur}
}

// perLimit is a limit of a period metric whose period is p.
func perLimit(t tenant.ID, kind SubjectKind, id string, m Metric, max int64, p Period) Limit {
	l := lim(t, kind, id, m, max)
	l.Period = p
	return l
}

// costLimit is a budget in a currency; max is in millionths.
func costLimit(t tenant.ID, m Metric, cur string, max int64, p Period) Limit {
	l := perLimit(t, SubjectTenant, "", m, max, p)
	l.Currency = cur
	return l
}

// periodReq is a request of period limits that started at start.
func periodReq(id string, start time.Time, ttl time.Duration, tokens int64, cost pricing.Cost, ls ...Limit) Request {
	return Request{ID: id, Limits: ls, Start: start, Estimate: Amounts{Tokens: tokens, Cost: cost}, TTL: ttl}
}

// recordingSink collects the events offered to it; refuse makes it refuse every offer.
type recordingSink struct {
	mu      sync.Mutex
	events  []Event
	offers  int
	refuse  bool
	refused int
}

func (s *recordingSink) Offer(e Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offers++
	if s.refuse {
		s.refused++
		return false
	}
	s.events = append(s.events, e)
	return true
}

func (s *recordingSink) setRefuse(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = v
}

func (s *recordingSink) taken() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.events...)
}

func (s *recordingSink) count(kind string, percent int) int {
	n := 0
	for _, e := range s.taken() {
		if e.Kind == kind && e.Percent == percent {
			n++
		}
	}
	return n
}

func newMemoryWith(tb testing.TB, clk *clock, sink EventSink) *Memory {
	tb.Helper()
	l, _ := newLogger()
	m, err := NewMemory(MemoryOptions{Logger: l, Now: clk.now, Events: sink})
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// counted returns what the store counts for a limit, failing when there is no counter.
func counted(tb testing.TB, m *Memory, l Limit) Amount {
	tb.Helper()
	a, ok := m.Counted(l)
	if !ok {
		tb.Fatalf("no counter for %s %s", l.Metric, l.Period.Start)
	}
	return a
}

// ---- the reference model of the property tests (sprint.md section 7) ------------------------

type refEnd int

const (
	refOpen refEnd = iota
	refSettled
	refReleased
	refExpired
)

// refCurrency is the currency of every model of the reference.
const refCurrency = "EUR"

// refReq is one request of the reference model: its start, admission, limits, reserved amounts,
// the way it ended, and when its usage record was committed (never: lost or rejected).
type refReq struct {
	id               int
	tn               tenant.ID
	sa, key          string
	provider, model  string
	start, admit     time.Time
	admitSeq, endSeq int // order of events in the schedule: the time alone does not order them
	estTokens        int64
	estCost          int64 // millionths
	end              refEnd
	endAt            time.Time
	actTokens        int64
	actCost          int64 // millionths; -1: unknown
	commitAt         time.Time
	lost             bool
	other            bool      // a record of another writer: the store never held it
	admitted         bool      // the store took the reservation; false while pending or when refused
	resolveAt        time.Time // when the record leaves the writer's queue: committed, rejected or lost
	limits           []Limit
	res              Reservation
	cur              string // the currency its cost is in (sprint 5.4); refCurrency when empty
}

// currency is the currency the cost of the request is in.
func (q *refReq) currency() string {
	if q.cur == "" {
		return refCurrency
	}
	return q.cur
}

func (q *refReq) matches(l Limit) bool {
	if q.tn != l.Tenant {
		return false
	}
	// A cost limit counts only the requests whose cost is in its currency (sprint 5.4): the costs
	// recorded in another currency are not its own.
	if l.Metric.Cost() && l.Currency != q.currency() {
		return false
	}
	switch l.Subject {
	case SubjectServiceAccount:
		if l.ID != q.sa {
			return false
		}
	case SubjectKey:
		if l.ID != q.key {
			return false
		}
	}
	return (l.ProviderID == "" || l.ProviderID == q.provider) && (l.ModelID == "" || l.ModelID == q.model)
}

// amount is what the request counts against a metric: reserved while it is open, actual once
// settled, nothing when released or expired.
func (q *refReq) amount(m Metric) (n int64, cost int64) {
	if !q.admitted {
		return 0, 0
	}
	switch q.end {
	case refOpen:
		switch {
		case m.Cost():
			return 0, q.estCost
		case m == TokensPerDay || m == TokensPerMonth:
			return q.estTokens, 0
		}
		return 1, 0
	case refSettled:
		switch {
		case m.Cost():
			return 0, max(q.actCost, 0)
		case m == TokensPerDay || m == TokensPerMonth:
			return q.actTokens, 0
		}
		return 1, 0
	}
	return 0, 0
}

// inLedger reports whether the usage record of the request is, at asOf, in the ledger.
func (q *refReq) inLedger(asOf time.Time) bool {
	if (q.end != refSettled && !q.other) || q.lost || q.commitAt.IsZero() {
		return false
	}
	return !q.commitAt.After(asOf)
}

// refModel keeps every request and computes the ledger and the bound independently of the store.
type refModel struct {
	mu   sync.Mutex
	reqs []*refReq
	seq  int
}

// tick returns the next number of the order of events.
func (r *refModel) tick() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return r.seq
}

// update changes requests of the model under its lock: the LoadServer of a split store reads them (the
// ledger, the pending records) from its own goroutine, and the shared store gives no happens-before edge.
// f must not call another method of the model.
func (r *refModel) update(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *refModel) add(q *refReq) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q.id = len(r.reqs)
	r.reqs = append(r.reqs, q)
}

// sum is what the store should count for l from the requests of the model: the amounts of the
// requests that match l and started in its period.
func (r *refModel) sum(l Limit, include func(*refReq) bool) Amount {
	r.mu.Lock()
	defer r.mu.Unlock()
	var a Amount
	var c int64
	for _, q := range r.reqs {
		if !q.matches(l) || q.start.Before(l.Period.Start) || !q.start.Before(l.Period.End) || !include(q) {
			continue
		}
		n, cost := q.amount(l.Metric)
		a.N += n
		c += cost
	}
	a.Cost = micro(c)
	return a
}

// Ledger answers what the usage_record table holds at asOf for the requests of tenant t that
// started in [from, to), grouped as the query groups them.
func (r *refModel) Ledger(asOf time.Time, t tenant.ID, from, liveFrom, to time.Time) []UsageGroup {
	r.mu.Lock()
	defer r.mu.Unlock()
	type key struct {
		minute                                int64
		principal, key, provider, model, curr string
	}
	groups := map[key]*UsageGroup{}
	for _, q := range r.reqs {
		if q.tn != t || !q.inLedger(asOf) || q.start.Before(from) || !q.start.Before(to) {
			continue
		}
		k := key{principal: q.sa, key: q.key, provider: q.provider, model: q.model}
		if !q.start.Before(liveFrom) {
			k.minute = q.start.Unix() / 60
		}
		if q.actCost >= 0 {
			k.curr = q.currency()
		}
		g := groups[k]
		if g == nil {
			g = &UsageGroup{Minute: k.minute, PrincipalID: q.sa, KeyID: q.key, ProviderID: q.provider, ModelID: q.model, Currency: k.curr}
			groups[k] = g
		}
		g.Requests++
		g.Tokens += q.actTokens
		if q.actCost > 0 {
			g.Cost = g.Cost.Add(micro(q.actCost))
		}
	}
	out := make([]UsageGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Minute != b.Minute {
			return a.Minute < b.Minute
		}
		return a.PrincipalID+a.KeyID+a.ProviderID+a.ModelID+a.Currency < b.PrincipalID+b.KeyID+b.ProviderID+b.ModelID+b.Currency
	})
	return out
}

// Bound returns, for the counter l (whose Period is I), what the settled requests spent, the
// right-hand side of the inequality of sprint.md section 5.5 (the maximum plus the excess over
// their reservation of the requests in flight at the last admission of I) and that excess.
func (r *refModel) Bound(l Limit) (spent, bound, excess int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	last := 0
	for _, q := range r.reqs {
		if q.matches(l) && !q.start.Before(l.Period.Start) && q.start.Before(l.Period.End) && q.admitSeq > last && !q.other && q.admitted {
			last = q.admitSeq
		}
	}
	for _, q := range r.reqs {
		if q.other || !q.admitted || !q.matches(l) || q.start.Before(l.Period.Start) || !q.start.Before(l.Period.End) {
			continue
		}
		inFlight := q.end == refSettled && q.admitSeq <= last && q.endSeq > last
		switch l.Metric {
		case TokensPerDay, TokensPerMonth:
			if q.end == refSettled {
				spent += q.actTokens
			}
			if inFlight {
				excess += max(0, q.actTokens-q.estTokens)
			}
		case CostPerDay, CostPerMonth:
			if q.end == refSettled {
				spent += max(q.actCost, 0)
			}
			if inFlight {
				excess += max(0, max(q.actCost, 0)-q.estCost)
			}
		default:
			if q.end == refSettled {
				spent++
			}
		}
	}
	return spent, l.Max + excess, excess
}

// fakeLedger is a Ledger over the reference, with an injectable error and a call log.
type fakeLedger struct {
	model *refModel
	clk   *clock
	mu    sync.Mutex
	err   error
	calls []ledgerCall
	// onUsage, when set, runs at the start of every Usage call with its index (from 0), outside the lock.
	onUsage func(n int)
}

type ledgerCall struct {
	tenant             tenant.ID
	from, liveFrom, to time.Time
}

func (f *fakeLedger) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeLedger) callLog() []ledgerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ledgerCall(nil), f.calls...)
}

func (f *fakeLedger) Usage(_ context.Context, t tenant.ID, from, liveFrom, to time.Time) ([]UsageGroup, error) {
	f.mu.Lock()
	n := len(f.calls)
	f.calls = append(f.calls, ledgerCall{t, from, liveFrom, to})
	err := f.err
	hook := f.onUsage
	f.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	if err != nil {
		return nil, err
	}
	return f.model.Ledger(f.clk.now(), t, from, liveFrom, to), nil
}

func quietLogger() *slog.Logger {
	l, _ := newLogger()
	return l
}

// forCal resolves the limits of q for a rule set that has the calendar cal for every instant; a nil
// calendar leaves the set without one (no period limit).
func (s RuleSet) forCal(q Query, cal *Calendar) []Limit {
	s.Calendar = TenantCalendar{Current: cal}
	return s.For(q)
}

// ---- sprint 8.1: the stores of the property tests -------------------------------------------

// storeFactory makes the PeriodStore a property schedule runs against, on the clock of the schedule, and
// the function that releases what it holds. The property files take a factory and nothing else of the
// store (T-R105): memoryFactory is what they have always run on, sharedFactory is the twin of T-1161.
type storeFactory func(t *testing.T, clk *clock) (PeriodStore, func())

func memoryFactory(t *testing.T, clk *clock) (PeriodStore, func()) {
	t.Helper()
	m, _ := newMemory(t, clk)
	registerCounters(Local(m), m.Counters)
	return Local(m), func() {}
}

var sharedInstances atomic.Int64

// sharedFactory returns a Shared on a prefix of its own on the test Valkey, whose server clock and
// instance clock are the clock of the schedule (the clock override of the scripts, ARGV[1]).
func sharedFactory(t *testing.T, clk *clock) (PeriodStore, func()) {
	t.Helper()
	s, srv, stop := newSharedOn(t, valkeytest.New(t), clk, fmt.Sprintf("i%d", sharedInstances.Add(1)), nil)
	registerCounters(s, func() int { return liveCounters(t, srv, clk.now()) })
	return s, stop
}

// newSharedOn makes a Shared of instance inst on srv's prefix with the clock of clk; o, when not nil,
// is changed by the caller before the store is made.
func newSharedOn(t *testing.T, srv *valkeytest.Server, clk *clock, inst string, edit func(*SharedOptions)) (*Shared, *valkeytest.Server, func()) {
	t.Helper()
	c, err := valkey.New(srv.Options())
	if err != nil {
		t.Fatalf("cannot make a client of the test Valkey: %v", err)
	}
	l, _ := newLogger()
	o := SharedOptions{Conn: scripterOf(c), Prefix: srv.Prefix() + ":1", Instance: inst, Logger: l, Horizon: testHorizon, Timeout: 2 * time.Second}
	if edit != nil {
		edit(&o)
	}
	s, err := NewShared(o)
	if err != nil {
		c.Close()
		t.Fatalf("NewShared: %v", err)
	}
	SetSharedClocks(s, clk.now, clk.now)
	return s, srv, c.Close
}

// scripterOf is the adapter of internal/valkey.limitsadapter, written again here because a test of
// package limits cannot import a package that imports limits.
func scripterOf(c *valkey.Client) Scripter {
	return &testScripter{c: c, scripts: map[string]*valkey.Script{}}
}

type testScripter struct {
	c       *valkey.Client
	mu      sync.Mutex
	scripts map[string]*valkey.Script
}

func (s *testScripter) Run(ctx context.Context, ls Script, keys, args []string) (Reply, error) {
	s.mu.Lock()
	sc, ok := s.scripts[ls.Name]
	if !ok {
		sc = valkey.NewScript(ls.Name, ls.Body)
		s.scripts[ls.Name] = sc
	}
	s.mu.Unlock()
	r, err := s.c.Run(ctx, sc, keys, args)
	return convertReply(r), err
}

func (s *testScripter) Do(ctx context.Context, cmd ...string) (Reply, error) {
	r, err := s.c.Do(ctx, cmd...)
	return convertReply(r), err
}

func convertReply(r valkey.Reply) Reply {
	out := Reply{Int: r.Int, Str: r.Str}
	switch r.Kind {
	case valkey.KindInt:
		out.Kind = ReplyInt
	case valkey.KindString:
		out.Kind = ReplyString
	case valkey.KindArray:
		out.Kind = ReplyArray
		for _, e := range r.Array {
			out.Array = append(out.Array, convertReply(e))
		}
	}
	return out
}

// EnvFullSchedules, set to 1, makes the property tests on the shared store run every schedule that Memory runs
// (T-1161): the scheduled workflow sets it. Without it each operation is a round trip to Valkey, so a run
// takes fewer schedules from the same seeds (sprint 8.1, section 13).
const EnvFullSchedules = "PANDOKOS_TEST_FULL_SCHEDULES"

func fullSchedules() bool { return os.Getenv(EnvFullSchedules) == "1" }

// sharedSchedules is the number of schedules of a property test on the shared store: every schedule of Memory
// with EnvFullSchedules, otherwise fewer, from the same seeds.
func sharedSchedules() int {
	switch {
	case fullSchedules():
		return schedules()
	case testing.Short():
		return 10
	}
	return 60
}

// sharedRaceOps is the number of operations of each worker of the race test on the shared store (300 for
// Memory).
func sharedRaceOps() int {
	if fullSchedules() {
		return 300
	}
	return 40
}

var counterRegistry sync.Map // PeriodStore -> func() int

func registerCounters(s PeriodStore, f func() int) { counterRegistry.Store(s, f) }

// countersOf is the number of counters of rate windows and slots that still count something: what
// Memory.Counters returns, and for Shared the keys of windows and slot sets with a live entry.
func countersOf(s PeriodStore) int {
	f, ok := counterRegistry.Load(s)
	if !ok {
		return 0
	}
	return f.(func() int)()
}

// liveCounters counts the windows and slot sets of srv that hold an entry still counted at now.
func liveCounters(t *testing.T, srv *valkeytest.Server, now time.Time) int {
	t.Helper()
	n := 0
	for k, v := range srv.Keys(t) {
		i := strings.Index(k, "}:")
		if i < 0 {
			continue
		}
		switch {
		case strings.HasPrefix(k[i+2:], "g:"):
			for _, e := range strings.Fields(strings.TrimPrefix(v, "zset ")) {
				if _, sc, ok := strings.Cut(e, "@"); ok {
					if ms, err := strconv.ParseInt(sc, 10, 64); err == nil && ms > now.UnixMilli() {
						n++
						break
					}
				}
			}
		case strings.HasPrefix(k[i+2:], "w:"):
			for _, e := range strings.Fields(strings.TrimPrefix(v, "hash ")) {
				if f, a, ok := strings.Cut(e, "="); ok && f != "n" {
					sec, err1 := strconv.ParseInt(f, 10, 64)
					amt, err2 := strconv.ParseInt(a, 10, 64)
					if err1 == nil && err2 == nil && amt > 0 && sec > now.Unix()-61 {
						n++
						break
					}
				}
			}
		}
	}
	return n
}

func sweepOf(tb testing.TB, s PeriodStore, now time.Time) int {
	tb.Helper()
	n, err := s.Sweep(context.Background(), now)
	if err != nil {
		tb.Fatalf("sweep: %v", err)
	}
	return n
}

func outstandingOf(tb testing.TB, s PeriodStore) int {
	tb.Helper()
	n, err := s.Outstanding(context.Background())
	if err != nil {
		tb.Fatalf("outstanding: %v", err)
	}
	return n
}

func countedOf(tb testing.TB, s PeriodStore, l Limit) (Amount, bool) {
	tb.Helper()
	a, ok, err := s.Counted(context.Background(), l)
	if err != nil {
		tb.Fatalf("counted: %v", err)
	}
	return a, ok
}

// ---- the store pair of sprint 8.2: a gateway with a Remote, a worker with a LoadServer ----

// BlockingPop makes the test scripter a BlockingPopper, as the adapter of cmd/pandokos is.
func (s *testScripter) BlockingPop(ctx context.Context, wait time.Duration, keys ...string) (key, value string, ok bool, err error) {
	return s.c.BlockingPop(ctx, wait, keys...)
}

// splitStore is the PeriodStore of an installation with separate roles: what a request meets (reserve, settle,
// the counters) is the gateway's store, and a load of its period counters goes through the counter store to the
// LoadServer of the worker's; the fold, the rebase, the sweep and the index of tenants are the worker's. The
// property schedules run against it unchanged.
type splitStore struct {
	*Shared // the gateway's store
	wk      *Shared
	remote  *Remote
	clk     *clock
	popper  BlockingPopper

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// bindLedger gives the worker its ledger, once the fixture has one, and starts the LoadServer.
func (s *splitStore) bindLedger(l Ledger, pending func() (time.Time, bool)) {
	rec, err := NewReconciler(ReconcilerOptions{Store: s.wk, Ledger: l, Pending: pending, Horizon: testHorizon, Interval: testInterval,
		Logger: quietLogger(), Now: s.clk.now})
	if err != nil {
		panic(err)
	}
	ls, err := NewLoadServer(LoadServerOptions{Store: s.wk, Queue: s.popper, Reconciler: rec, Logger: quietLogger(), Now: s.clk.now})
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel, s.done = cancel, make(chan struct{})
	done := s.done
	s.mu.Unlock()
	go func() { defer close(done); ls.Run(ctx) }()
}

func (s *splitStore) stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Beat sends the heartbeat of both stores: the worker's first, so that the gateway sees it.
func (s *splitStore) Beat(ctx context.Context) error {
	if err := s.wk.Beat(ctx); err != nil {
		return err
	}
	return s.Shared.Beat(ctx)
}

// NeedsLoad asks a worker to load what the request needs and then says what still is missing.
func (s *splitStore) NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error) {
	if len(ls) > 0 {
		if err := s.Beat(ctx); err != nil {
			return nil, err
		}
		if err := s.remote.Ensure(ctx, ls[0].Tenant, ls); err != nil {
			return nil, err
		}
	}
	return s.Shared.NeedsLoad(ctx, ls)
}

func (s *splitStore) Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error) {
	return s.wk.Cut(ctx, t)
}

func (s *splitStore) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	return s.wk.Install(ctx, t, cut, loads)
}

func (s *splitStore) Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	return s.wk.Fold(ctx, t, pieces, cut)
}

func (s *splitStore) Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error {
	return s.wk.Rebase(ctx, t, p, rows)
}

func (s *splitStore) PeriodTenants(ctx context.Context) ([]tenant.ID, error) {
	return s.wk.PeriodTenants(ctx)
}

func (s *splitStore) Periods(ctx context.Context, t tenant.ID) ([]Period, error) {
	return s.wk.Periods(ctx, t)
}

func (s *splitStore) CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error) {
	return s.wk.CutPoints(ctx, t)
}

func (s *splitStore) Sweep(ctx context.Context, now time.Time) (int, error) {
	return s.wk.Sweep(ctx, now)
}

// bindLedger gives a store whose worker side needs the ledger of the fixture that ledger; other stores have no
// use for it.
func bindLedger(s PeriodStore, l Ledger, pending func() (time.Time, bool)) {
	if b, ok := s.(interface {
		bindLedger(Ledger, func() (time.Time, bool))
	}); ok {
		b.bindLedger(l, pending)
	}
}

// splitFactory returns the pair on a prefix of its own on the test Valkey; the clock of the schedule is the
// clock of both stores and of the server (the override of the scripts).
func splitFactory(t *testing.T, clk *clock) (PeriodStore, func()) {
	t.Helper()
	srv := valkeytest.New(t)
	n := sharedInstances.Add(1)
	gw, _, stopG := newSharedOn(t, srv, clk, fmt.Sprintf("g%d", n), func(o *SharedOptions) { o.Roles = "g" })
	wk, _, stopW := newSharedOn(t, srv, clk, fmt.Sprintf("w%d", n), func(o *SharedOptions) { o.Roles = "w" })
	remote, err := NewRemote(RemoteOptions{Store: gw, Logger: quietLogger()})
	if err != nil {
		stopW()
		stopG()
		t.Fatalf("NewRemote: %v", err)
	}
	c, err := valkey.New(srv.Options())
	if err != nil {
		t.Fatalf("a client of the test Valkey: %v", err)
	}
	popper, _ := scripterOf(c).(BlockingPopper)
	s := &splitStore{Shared: gw, wk: wk, remote: remote, clk: clk, popper: popper}
	registerCounters(s, func() int { return liveCounters(t, srv, clk.now()) })
	return s, func() { s.stop(); c.Close(); stopW(); stopG() }
}
