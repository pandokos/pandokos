package limits_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/valkeytest"
)

const (
	testHorizon  = 12*time.Minute + 30*time.Second
	testInterval = 5 * time.Minute
)

// callRecord is one call of an instance to the counter store, with the status of the answer.
type callRecord struct {
	script string
	status int64
}

// spyConn wraps a Scripter: it records the scripts called and the status of their answers, and runs a hook
// before a script is sent (a test that wants to do something at that moment) or makes it fail.
type spyConn struct {
	inner limits.Scripter
	mu    sync.Mutex
	calls []callRecord
	// before runs before a script is sent; an error it returns is the call's result.
	before func(script string, keys, args []string) error
}

func (s *spyConn) Run(ctx context.Context, sc limits.Script, keys, args []string) (limits.Reply, error) {
	s.mu.Lock()
	hook := s.before
	s.mu.Unlock()
	if hook != nil {
		if err := hook(sc.Name, keys, args); err != nil {
			s.record(sc.Name, -1)
			return limits.Reply{}, err
		}
	}
	r, err := s.inner.Run(ctx, sc, keys, args)
	st := int64(-1)
	if err == nil && r.Kind == limits.ReplyArray && len(r.Array) > 0 {
		st = r.Array[0].Int
	}
	s.record(sc.Name, st)
	return r, err
}

func (s *spyConn) Do(ctx context.Context, cmd ...string) (limits.Reply, error) {
	s.record("do", 0)
	return s.inner.Do(ctx, cmd...)
}

func (s *spyConn) record(name string, st int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, callRecord{name, st})
}

func (s *spyConn) setBefore(h func(string, []string, []string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = h
}

func (s *spyConn) taken() []callRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]callRecord(nil), s.calls...)
}

func (s *spyConn) count(script string, status int64) int {
	n := 0
	for _, c := range s.taken() {
		if c.script == script && (status < 0 || c.status == status) {
			n++
		}
	}
	return n
}

// pendingRec is a record an instance's ledger writer holds and has not committed.
type pendingRec struct {
	tn       tenant.ID
	row      dbtest.UsageRow
	start    time.Time
	commitAt time.Time
}

// instance is one replica of the tests of this package: a Shared, a Reconciler and a ledger writer (a queue
// of records committed on tick) with a clock of its own.
type instance struct {
	idx    int
	sh     *limits.Shared
	rec    *limits.Reconciler
	spy    *spyConn
	offset time.Duration
	logs   *safeBuf
	w      *world

	mu      sync.Mutex
	pending []pendingRec
	dead    bool
}

// world is n instances on one prefix, one Valkey and one database. The server's clock and the instances'
// are the clock of the world (the override of the scripts) plus an offset per instance.
type world struct {
	t      *testing.T
	d      *dbtest.Database
	srv    *valkeytest.Server
	clk    *fakeNow
	ledger *watchedLedger
	inst   []*instance
	// served: the request starts in which requests were reserved against a counter (by limitKey), when not
	// every request of its period was (a zone change); compareCounters bounds the counter below by them.
	served map[string]servedSpan
}

func (w *world) now() time.Time { return w.clk.now() }

type worldOpts struct {
	offsets []time.Duration
	horizon time.Duration
	events  func(d *dbtest.Database, i int) limits.EventSink
}

// newInstances starts n instances (offsets give each its clock offset from the world's).
func newInstances(t *testing.T, n int, o worldOpts) *world {
	t.Helper()
	d := dbtest.NewMigrated(t)
	w := &world{t: t, d: d, srv: valkeytest.New(t), clk: newFakeNow(utc(2026, 11, 17, 12, 0, 0)), served: map[string]servedSpan{}}
	w.ledger = &watchedLedger{inner: limits.NewLedger(d.Open(t, store.RoleWorker))}
	if o.horizon == 0 {
		o.horizon = testHorizon
	}
	for i := range n {
		in := &instance{idx: i, w: w, logs: &safeBuf{}}
		if i < len(o.offsets) {
			in.offset = o.offsets[i]
		}
		c, err := valkey.New(w.srv.Options())
		if err != nil {
			t.Fatalf("a client of the test Valkey: %v", err)
		}
		t.Cleanup(c.Close)
		in.spy = &spyConn{inner: limitsadapter.Scripter(c)}
		log := slog.New(slog.NewJSONHandler(in.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		var sink limits.EventSink
		if o.events != nil {
			sink = o.events(d, i)
		}
		in.sh, err = limits.NewShared(limits.SharedOptions{Conn: in.spy, Prefix: w.srv.Prefix() + ":1", Instance: fmt.Sprintf("inst-%d", i),
			Logger: log, Events: sink, Horizon: o.horizon, Timeout: 5 * time.Second, Info: "1 test",
			Pending: in.oldestPending})
		if err != nil {
			t.Fatalf("NewShared: %v", err)
		}
		limits.SetSharedClocks(in.sh, in.now, w.now)
		in.rec, err = limits.NewReconciler(limits.ReconcilerOptions{Store: in.sh, Ledger: w.ledger, Pending: in.oldestPending, MinSafe: in.sh.MinSafe,
			Horizon: o.horizon, Interval: testInterval, Logger: log, Now: in.now})
		if err != nil {
			t.Fatal(err)
		}
		w.inst = append(w.inst, in)
	}
	return w
}

func (in *instance) now() time.Time { return in.w.now().Add(in.offset) }

func (in *instance) oldestPending() (time.Time, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	var oldest time.Time
	for _, p := range in.pending {
		if oldest.IsZero() || p.start.Before(oldest) {
			oldest = p.start
		}
	}
	return oldest, !oldest.IsZero()
}

// hand gives a record to the instance's writer: it is committed at commitAt (on a tick after it).
func (in *instance) hand(tn tenant.ID, row dbtest.UsageRow, commitAt time.Time) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.pending = append(in.pending, pendingRec{tn: tn, row: row, start: row.StartedAt, commitAt: commitAt})
}

// commit writes the records whose time has come to the ledger.
func (in *instance) commit() {
	in.mu.Lock()
	var due, keep []pendingRec
	for _, p := range in.pending {
		if !p.commitAt.After(in.w.now()) {
			due = append(due, p)
		} else {
			keep = append(keep, p)
		}
	}
	in.pending = keep
	in.mu.Unlock()
	byTenant := map[tenant.ID][]dbtest.UsageRow{}
	for _, p := range due {
		byTenant[p.tn] = append(byTenant[p.tn], p.row)
	}
	for tn, rows := range byTenant {
		in.w.d.SeedUsage(in.w.t, tn, rows...)
	}
}

// tick is what the worker of instance i does on its interval: commit what is due, heartbeat, reconcile.
func (w *world) tick(i int) {
	w.t.Helper()
	in := w.inst[i]
	if in.dead {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	in.commit()
	if err := in.sh.Beat(ctx); err != nil {
		w.t.Fatalf("instance %d: heartbeat: %v", i, err)
	}
	in.rec.Tick(ctx)
}

// tickAll ticks every instance at once.
func (w *world) tickAll() {
	w.t.Helper()
	var wg sync.WaitGroup
	for i := range w.inst {
		wg.Add(1)
		go func() { defer wg.Done(); w.tick(i) }()
	}
	wg.Wait()
}

// crash stops instance i with nothing flushed, nothing given back: its pending records are lost.
func (w *world) crash(i int) {
	in := w.inst[i]
	in.mu.Lock()
	in.dead, in.pending = true, nil
	in.mu.Unlock()
}

// ensureAndReserve is what the resolver does for a request with period limits.
func (in *instance) reserve(ctx context.Context, r limits.Request) (limits.Reservation, *limits.Refusal, error) {
	if err := in.rec.Ensure(ctx, r.Limits[0].Tenant, r.Limits); err != nil {
		return limits.Reservation{}, nil, err
	}
	return in.sh.Reserve(ctx, r)
}
