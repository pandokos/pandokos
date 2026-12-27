package ledger

import (
	"context"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// The tests of this file are about the groups of one batch, one for each tenant: they are written
// at the same time, at most four of them, and the queue is left as if they had been written one
// after the other.

// held is a call of the sink that waits for its answer.
type held struct {
	tenant tenant.ID
	answer chan error
}

// holdingSink hands each call to the test and waits for the answer it gives.
type holdingSink struct{ calls chan held }

func (s holdingSink) insert(ctx context.Context, t tenant.ID, _ []usage.Record) error {
	c := held{tenant: t, answer: make(chan error, 1)}
	select {
	case s.calls <- c:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-c.answer:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// funcSink is a sink made of a function.
type funcSink func(ctx context.Context, t tenant.ID, recs []usage.Record) error

func (f funcSink) insert(ctx context.Context, t tenant.ID, recs []usage.Record) error {
	return f(ctx, t, recs)
}

// idle returns a writer over s whose loop does not run, so that a test calls flush itself.
func idle(t *testing.T, batch int, s sink) (*Writer, *testutil.LogBuffer) {
	t.Helper()
	o, logs := opts(1000, batch, time.Hour)
	w, err := newWriter(o, s)
	if err != nil {
		t.Fatal(err)
	}
	return w, logs
}

// queueOne admits and records one record of each tenant given, in that order; each starts one
// second after the one before it.
func queueOne(t *testing.T, w *Writer, base time.Time, tids ...tenant.ID) []usage.Record {
	t.Helper()
	recs := make([]usage.Record, len(tids))
	for i, tid := range tids {
		if w.Admit(tid) != nil {
			t.Fatal("Admit refused")
		}
		recs[i] = testutil.ValidRecord(tid)
		recs[i].StartedAt = base.Add(time.Duration(i) * time.Second)
		recs[i].ID = usage.NewID(recs[i].StartedAt)
		w.Record(recs[i])
	}
	return recs
}

func queuedIDs(w *Writer) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for i := range w.queue {
		out = append(out, w.queue[i].ID)
	}
	return out
}

// heldIDs is what queuedIDs is for a tenant that waits for a lock.
func heldIDs(w *Writer, tid tenant.ID) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	if h := w.holds[tid]; h != nil {
		for i := range h.records {
			out = append(out, h.records[i].ID)
		}
	}
	return out
}

func tenantIDs(t *testing.T, n int) []tenant.ID {
	t.Helper()
	out := make([]tenant.ID, n)
	for i := range out {
		out[i] = tenantID(t)
	}
	return out
}

func nextCall(t *testing.T, s holdingSink) held {
	t.Helper()
	select {
	case c := <-s.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("no further group is being written")
		return held{}
	}
}

func noCall(t *testing.T, s holdingSink, why string) {
	t.Helper()
	select {
	case <-s.calls:
		t.Fatal(why)
	case <-time.After(100 * time.Millisecond):
	}
}

func flushInBackground(w *Writer) <-chan bool {
	done := make(chan bool, 1)
	l := &loop{w: w, wait: w.backoffInitial}
	go func() { done <- l.flush(context.Background()) }()
	return done
}

func result(t *testing.T, done <-chan bool) bool {
	t.Helper()
	select {
	case retry := <-done:
		return retry
	case <-time.After(2 * time.Second):
		t.Fatal("flush did not return")
		return false
	}
}

// TestFourGroupsAtOnce: four groups of a batch are written at the same time, never five, and
// flush returns when all are written.
func TestFourGroupsAtOnce(t *testing.T) {
	s := holdingSink{calls: make(chan held)}
	w, _ := idle(t, 100, s)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	queueOne(t, w, base, tenantIDs(t, 10)...)
	done := flushInBackground(w)

	var under []held
	for range 4 {
		under = append(under, nextCall(t, s))
	}
	noCall(t, s, "a fifth group is being written")
	for range 6 { // one ends, one begins
		under[0].answer <- nil
		under = append(under[1:], nextCall(t, s))
		noCall(t, s, "a fifth group is being written")
	}
	if oldest, ok := w.OldestPendingStart(); !ok || !oldest.Equal(base) {
		t.Errorf("oldest pending %v while the batch is being written, want %v", oldest, base)
	}
	for _, c := range under {
		select {
		case <-done:
			t.Fatal("flush returned with a group still being written")
		default:
		}
		c.answer <- nil
	}
	if result(t, done) {
		t.Error("flush asks for a retry")
	}
	if st := w.Stats(); st.Written != 10 || st.Queued != 0 || st.InUse != 0 {
		t.Errorf("%+v", st)
	}
}

// TestNoNewGroupWithoutDatabase: a group finds no database: no other group is started, those
// under way end and what they wrote is settled; the rest stays queued in order.
func TestNoNewGroupWithoutDatabase(t *testing.T) {
	s := holdingSink{calls: make(chan held)}
	w, _ := idle(t, 100, s)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	tids := tenantIDs(t, 10)
	recs := queueOne(t, w, base, tids...)
	done := flushInBackground(w)

	under := map[tenant.ID]held{}
	for range 4 {
		c := nextCall(t, s)
		under[c.tenant] = c
	}
	under[tids[1]].answer <- errGone
	noCall(t, s, "a group was started after one found no database")
	for _, i := range []int{0, 2, 3} {
		under[tids[i]].answer <- nil
		noCall(t, s, "a group was started after one found no database")
	}
	if !result(t, done) {
		t.Error("flush does not ask for a retry")
	}
	want := []string{recs[1].ID}
	for _, r := range recs[4:] {
		want = append(want, r.ID)
	}
	if got := queuedIDs(w); !slices.Equal(got, want) {
		t.Errorf("queued %v, want %v", got, want)
	}
	if st := w.Stats(); st.Written != 3 || st.Rejected != 0 || st.InUse != 7 {
		t.Errorf("%+v", st)
	}
	if oldest, ok := w.OldestPendingStart(); !ok || !oldest.Equal(recs[1].StartedAt) {
		t.Errorf("oldest pending %v, want %v", oldest, recs[1].StartedAt)
	}
}

// TestOneGroupStaysOnTheLoop: a batch of one tenant is written by the goroutine of the caller.
func TestOneGroupStaysOnTheLoop(t *testing.T) {
	var stack string
	w, _ := idle(t, 100, funcSink(func(context.Context, tenant.ID, []usage.Record) error {
		stack = string(debug.Stack())
		return nil
	}))
	tid := tenantID(t)
	queueOne(t, w, time.Now().UTC(), tid, tid, tid)
	l := loop{w: w, wait: w.backoffInitial}
	l.flush(context.Background())
	if !strings.Contains(stack, "(*loop).flush") {
		t.Errorf("the group was written by another goroutine:\n%s", stack)
	}
}

// TestWaitGrowsWhileOneGroupFindsNoDatabase: while the first group of the batches finds no
// database, the wait grows and one line says so, although the groups after it are written.
func TestWaitGrowsWhileOneGroupFindsNoDatabase(t *testing.T) {
	stuck, fine := tenantID(t), tenantID(t)
	w, logs := idle(t, 100, funcSink(func(_ context.Context, tid tenant.ID, _ []usage.Record) error {
		if tid == stuck {
			time.Sleep(20 * time.Millisecond) // the other group has begun
			return errGone
		}
		return nil
	}))
	queueOne(t, w, time.Now().UTC(), stuck, fine)
	l := loop{w: w, wait: w.backoffInitial}
	for attempt := 1; attempt <= 3; attempt++ {
		if !l.flush(context.Background()) {
			t.Fatal("flush does not ask for a retry")
		}
		if l.failures != attempt {
			t.Errorf("attempt %d: %d failures", attempt, l.failures)
		}
		l.wait *= 2 // what backoff does between two attempts
		queueOne(t, w, time.Now().UTC(), fine)
	}
	if l.wait != 8*w.backoffInitial {
		t.Errorf("wait %s: it was reset", l.wait)
	}
	if st := w.Stats(); st.Written != 3 {
		t.Errorf("%+v", st)
	}
	if a, b := len(logs.Find(t, "ledger write failing")), len(logs.Find(t, "ledger write recovered")); a != 1 || b != 0 {
		t.Errorf("%d `failing` and %d `recovered` lines", a, b)
	}
}

// TestCloseEndsTheGroupsUnderWay: at the deadline of Close the writes under way are cancelled,
// nothing is rejected, every record is counted as unwritten and no goroutine is left.
func TestCloseEndsTheGroupsUnderWay(t *testing.T) {
	baseline := runtime.NumGoroutine()
	s := holdingSink{calls: make(chan held, 100)}
	o, logs := opts(100, 100, time.Millisecond)
	w, err := newWriter(o, s)
	if err != nil {
		t.Fatal(err)
	}
	queueOne(t, w, time.Now().UTC(), tenantIDs(t, 8)...)
	runDone := make(chan struct{})
	go func() { w.Run(context.Background()); close(runDone) }()
	for range 4 {
		nextCall(t, s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if n := w.Close(ctx); n != 8 {
		t.Errorf("Close returned %d, want 8", n)
	}
	<-runDone
	if n := len(logs.Find(t, "usage record rejected")); n != 0 {
		t.Errorf("%d records rejected", n)
	}
	testutil.Eventually(t, 2*time.Second, "no goroutine is left", func() bool { return runtime.NumGoroutine() <= baseline })
}

// plan is how the sink of the model answers for one tenant.
type plan struct {
	gone   error           // every call finds no database, or a lock
	bad    map[string]bool // records that the database refuses
	goneAt string          // alone, this record finds no database, or a lock; with others, the group is refused
	atErr  error           // what goneAt finds
}

func (p plan) answer(ids []string) error {
	if p.gone != nil {
		return p.gone
	}
	if len(ids) == 1 && ids[0] == p.goneAt {
		return p.atErr
	}
	for _, id := range ids {
		if p.bad[id] || id == p.goneAt {
			return errRefused
		}
	}
	return nil
}

// outcome is what a group written alone leaves: the calls it makes, the records written and
// rejected, and whether it found no database or a lock. It is the model the writer is compared with.
type outcome struct {
	calls             [][]string
	written, rejected []string
	gone, locked      bool
}

func (p plan) model(ids []string) (o outcome) {
	call := func(c []string) error {
		o.calls = append(o.calls, c)
		return p.answer(c)
	}
	switch err := call(ids); {
	case err == nil:
		o.written = ids
	case isLocked(err):
		o.locked = true
	case retryable(err):
		o.gone = true
	case len(ids) == 1:
		o.rejected = ids
	default:
		for i := range ids {
			switch err := call(ids[i : i+1]); {
			case err == nil:
				o.written = append(o.written, ids[i])
			case isLocked(err):
				o.locked = true
				return o
			case retryable(err):
				o.gone = true
				return o
			default:
				o.rejected = append(o.rejected, ids[i])
			}
		}
	}
	return o
}

// TestGroupsAgainstModel: random batches and random answers of the sink. Each group that is
// written does what it would do alone; the queue holds the rest, in order, without the tenants that met a lock.
func TestGroupsAgainstModel(t *testing.T) {
	seed := rand.Uint64()
	rng := rand.New(rand.NewPCG(seed, 1))
	t.Logf("seed %d", seed)
	all := tenantIDs(t, 12)
	most := 0
	for trial := range 300 {
		var mu sync.Mutex
		var w *Writer
		plans := map[tenant.ID]plan{}
		calls := map[tenant.ID][][]string{}
		running := 0
		s := funcSink(func(_ context.Context, tid tenant.ID, recs []usage.Record) error {
			var ids []string
			oldest, ok := w.OldestPendingStart()
			for _, r := range recs {
				ids = append(ids, r.ID)
				if !ok || oldest.After(r.StartedAt) {
					t.Errorf("oldest pending %v passes a record being written", oldest)
				}
			}
			mu.Lock()
			running++
			most = max(most, running)
			calls[tid] = append(calls[tid], ids)
			p, pause := plans[tid], time.Duration(rng.IntN(100))*time.Microsecond
			mu.Unlock()
			time.Sleep(pause)
			mu.Lock()
			running--
			mu.Unlock()
			return p.answer(ids)
		})
		batch := 1 + rng.IntN(40)
		var logs *testutil.LogBuffer
		w, logs = idle(t, batch, s)
		tids := make([]tenant.ID, 1+rng.IntN(40))
		spread := 1 + rng.IntN(len(all))
		for i := range tids {
			tids[i] = all[rng.IntN(spread)]
		}
		recs := queueOne(t, w, time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond), tids...)
		request := map[string]string{}
		for _, r := range recs {
			request[r.ID] = r.RequestID
		}

		var order []tenant.ID
		ids := map[tenant.ID][]string{}
		for _, r := range recs[:min(batch, len(recs))] {
			if ids[r.TenantID] == nil {
				order = append(order, r.TenantID)
			}
			ids[r.TenantID] = append(ids[r.TenantID], r.ID)
		}
		gone := []error{errGone, dbtest.StateError("40001"), dbtest.StateError("55P03")}
		for _, tid := range order {
			p := plan{bad: map[string]bool{}}
			pick := func() string { return ids[tid][rng.IntN(len(ids[tid]))] }
			switch rng.IntN(10) {
			case 0:
				p.gone = gone[rng.IntN(len(gone))]
			case 1, 2:
				p.bad[pick()], p.bad[pick()] = true, true
			case 3:
				p.goneAt, p.atErr = pick(), gone[rng.IntN(len(gone))]
				p.bad[pick()] = true
			}
			plans[tid] = p
		}

		l := loop{w: w, wait: w.backoffInitial}
		retry := l.flush(context.Background())

		// The groups written are the first ones in the order of the batch; all of them unless one
		// found no database.
		settled, locked := map[string]bool{}, map[tenant.ID]bool{}
		var written, rejected int
		var refused []string
		wantRetry, skipped := false, false
		for _, tid := range order {
			if calls[tid] == nil {
				skipped = true
				continue
			}
			if skipped {
				t.Fatalf("trial %d: a group was written and an earlier one was not", trial)
			}
			o := plans[tid].model(ids[tid])
			if !slices.EqualFunc(calls[tid], o.calls, slices.Equal) {
				t.Fatalf("trial %d: calls %v, want %v", trial, calls[tid], o.calls)
			}
			for _, id := range o.written {
				settled[id] = true
			}
			for _, id := range o.rejected {
				settled[id] = true
				refused = append(refused, request[id])
			}
			written += len(o.written)
			rejected += len(o.rejected)
			wantRetry = wantRetry || o.gone
			locked[tid] = o.locked
		}
		if skipped && !wantRetry {
			t.Fatalf("trial %d: a group was not written and the database answered", trial)
		}
		var want []string
		wantHeld, left := map[tenant.ID][]string{}, 0
		for _, r := range recs {
			switch {
			case settled[r.ID]:
				continue
			case locked[r.TenantID]:
				wantHeld[r.TenantID] = append(wantHeld[r.TenantID], r.ID)
			default:
				want = append(want, r.ID)
			}
			left++
		}
		for _, tid := range all {
			if got := heldIDs(w, tid); !slices.Equal(got, wantHeld[tid]) {
				t.Fatalf("trial %d: held %v, want %v", trial, got, wantHeld[tid])
			}
		}
		if got := queuedIDs(w); !slices.Equal(got, want) {
			t.Fatalf("trial %d: queued %v, want %v", trial, got, want)
		}
		if retry != wantRetry {
			t.Fatalf("trial %d: retry %v, want %v", trial, retry, wantRetry)
		}
		st := w.Stats()
		if st.Written != int64(written) || st.Rejected != int64(rejected) || st.Queued != left || st.InUse != left {
			t.Fatalf("trial %d: %+v, want written %d, rejected %d, %d left", trial, st, written, rejected, left)
		}
		var lines []string
		for _, line := range logs.Find(t, "usage record rejected") {
			lines = append(lines, line["request_id"].(string))
		}
		if !slices.Equal(lines, refused) {
			t.Fatalf("trial %d: rejections logged %v, want %v", trial, lines, refused)
		}
		if t.Failed() {
			return
		}
	}
	if most != 4 {
		t.Errorf("at most %d groups at once, want 4", most)
	}
}
