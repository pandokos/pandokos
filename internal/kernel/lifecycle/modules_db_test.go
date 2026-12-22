package lifecycle_test

// Sprint 14.3, part B: T-1393 and T-1380. They build once part C1 adds the probe module and dbtest.WithModules
// and part C5 adds lifecycle.Eraser and Deleter.Erasers.

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/lifecycle"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/probe"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// hookProxy is the recording proxy of the helpers of this package with a function called before a statement
// is forwarded: a test can then change the database between two calls of the deleter.
type hookProxy struct {
	addr string
	mu   sync.Mutex
	sqls []string
	hook func(sql string)
}

func newHookProxy(t *testing.T, target string, hook func(sql string)) *hookProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &hookProxy{addr: l.Addr().String(), hook: hook}
	var wg sync.WaitGroup
	t.Cleanup(func() { _ = l.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() { defer wg.Done(); p.serve(c, target) }()
		}
	}()
	return p
}

func (p *hookProxy) serve(client net.Conn, target string) {
	defer client.Close()
	server, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer server.Close()
	go func() { _, _ = io.Copy(client, server) }()
	r := bufio.NewReader(client)
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return
	}
	rest := make([]byte, binary.BigEndian.Uint32(head[:])-4)
	if _, err := io.ReadFull(r, rest); err != nil {
		return
	}
	if _, err := server.Write(append(head[:], rest...)); err != nil {
		return
	}
	for {
		typ, err := r.ReadByte()
		if err != nil {
			return
		}
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head[:])-4)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var sql string
		switch typ {
		case 'Q':
			sql = string(body[:max(0, len(body)-1)])
		case 'P':
			if _, q, ok := strings.Cut(string(body), "\x00"); ok {
				sql, _, _ = strings.Cut(q, "\x00")
			}
		}
		if sql != "" {
			p.mu.Lock()
			p.sqls = append(p.sqls, sql)
			p.mu.Unlock()
			if p.hook != nil {
				p.hook(sql)
			}
		}
		if _, err := server.Write(append(append([]byte{typ}, head[:]...), body...)); err != nil {
			return
		}
	}
}

func (p *hookProxy) statements() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.sqls...)
}

// eraserWorld is a database with the gateway and the probe module (with its eraser), a deleter whose worker
// pool goes through a hook proxy, and an eraser that wraps the probe's.
type eraserWorld struct {
	d     *dbtest.Database
	job   *lifecycle.Deleter
	logs  *testutil.LogBuffer
	clk   *clock
	proxy *hookProxy
	// calls counts the calls of the eraser and batches records what each was given; override, when set, replaces
	// what the probe's eraser answers after it ran.
	calls    atomic.Int32
	mu       sync.Mutex
	batches  []int
	override func(left int64, err error) (int64, error)
	// size, when set, is the batch the probe's eraser is run with; onCall, when set, runs at each of its calls.
	size   int
	onCall func()
}

func newEraserWorld(t *testing.T, hook func(w *eraserWorld, sql string)) *eraserWorld {
	t.Helper()
	p := probe.New(probe.Options{Eraser: true})
	w := &eraserWorld{logs: &testutil.LogBuffer{}, clk: newClock()}
	w.d = dbtest.NewMigrated(t, dbtest.WithModules(probe.List(probe.Options{Eraser: true})...))
	w.proxy = newHookProxy(t, fmt.Sprintf("%s:%d", w.d.Host, w.d.Port), func(sql string) {
		if hook != nil {
			hook(w, sql)
		}
	})
	db := workerVia(t, w.d, w.proxy.addr)
	erase := p.Lifecycle().Erase
	if erase == nil {
		t.Fatal("the probe module has no eraser")
	}
	w.job = &lifecycle.Deleter{DB: db, Interval: time.Minute, Logger: telemetry.NewLogger(w.logs, "debug"), Now: w.clk.Now,
		Erasers: []lifecycle.Eraser{{Owner: p.Name(), Erase: func(ctx context.Context, tx store.Tx, batch int) (int64, error) {
			w.calls.Add(1)
			w.mu.Lock()
			w.batches = append(w.batches, batch)
			over, size, onCall := w.override, w.size, w.onCall
			w.mu.Unlock()
			if onCall != nil {
				onCall()
			}
			if size > 0 {
				batch = size
			}
			left, err := erase(ctx, tx, batch)
			if over != nil {
				return over(left, err)
			}
			return left, err
		}}}}
	return w
}

// probeRows is how many rows the probe table holds for the tenant.
func probeRows(t *testing.T, d *dbtest.Database, id tenant.ID) int {
	t.Helper()
	return d.Count(t, `SELECT count(*)::int FROM pandokos.probe_item WHERE tenant_id = $1::uuid`, id.String())
}

// addProbeRows writes n rows of the tenant, as a session that bypasses the triggers does (a row that a late
// transaction wrote).
func addProbeRows(t *testing.T, d *dbtest.Database, id tenant.ID, n int) {
	t.Helper()
	d.SuperExecReplica(t, "probe rows", `INSERT INTO pandokos.probe_item (tenant_id, note) SELECT $1::uuid, 'row ' || g FROM generate_series(1, $2::int) g`, id.String(), n)
}

var (
	reProbeDelete = regexp.MustCompile(`(?i)\bDELETE\s+FROM\s+pandokos\.probe_item\b`)
	reErasureStep = regexp.MustCompile(`tenant_erasure_step\(`)
)

// TestDeleterCallsTheModules is T-1393: with the probe module and its eraser, during the grace period the
// eraser is never called and the rows stay; after the start it is called in the transaction of each step and
// the rows go; an eraser that reports rows at the end holds the deletion at complete, counted as failed with the
// class module_residue, and the next pass completes it; rows written late are gone at the end; an eraser's error
// rolls the step back. The block "with no eraser" is TestDeleterWithNoEraser; the last block is the rule that
// makes a missing eraser safe.
func TestDeleterCallsTheModules(t *testing.T) {
	t.Parallel()

	t.Run("during the grace period the eraser is never called", func(t *testing.T) {
		t.Parallel()
		// A deletion that is not due is not even listed.
		w := newEraserWorld(t, nil)
		later := w.d.SeedTenant(t, "later")
		addProbeRows(t, w.d, later, 3)
		w.d.RequestDeletion(t, later, time.Now().Add(24*time.Hour))
		_ = w.job.Pass(ctx(t))
		if n := w.calls.Load(); n != 0 || probeRows(t, w.d, later) != 3 {
			t.Errorf("a deletion that is not due: %d calls of the eraser, %d rows left, want none and 3", n, probeRows(t, w.d, later))
		}

		// A deletion that the step function answers "scheduled" for: it was rescheduled between the list and the
		// step. No eraser is called and the rows stay.
		var once sync.Once
		var rescheduled tenant.ID
		w2 := newEraserWorld(t, func(w *eraserWorld, sql string) {
			if reErasureStep.MatchString(sql) {
				once.Do(func() {
					w.d.SuperExecReplica(t, "reschedule", `UPDATE pandokos.tenant_deletion SET not_before = now() + interval '1 hour' WHERE tenant_id = $1::uuid`, rescheduled.String())
				})
			}
		})
		rescheduled = w2.d.SeedTenant(t, "rescheduled")
		addProbeRows(t, w2.d, rescheduled, 3)
		w2.d.RequestDeletion(t, rescheduled, time.Now().Add(-time.Minute))
		if err := w2.job.Pass(ctx(t)); err != nil {
			t.Fatalf("Pass: %v", err)
		}
		if got := stepOf(t, w2.d, rescheduled); got != "scheduled/begin" {
			t.Fatalf("the deletion is %s, want scheduled/begin (the step answered scheduled)", got)
		}
		if n := w2.calls.Load(); n != 0 || probeRows(t, w2.d, rescheduled) != 3 {
			t.Errorf("an answer of scheduled: %d calls of the eraser, %d rows left, want none and 3", n, probeRows(t, w2.d, rescheduled))
		}
		for _, sql := range w2.proxy.statements() {
			if reProbeDelete.MatchString(sql) {
				t.Errorf("a statement of the eraser was sent before the deletion began: %s", sql)
			}
		}
	})

	t.Run("after the start it is called in the transaction of each step and the rows go", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "started")
		bystander := w.d.SeedTenant(t, "bystander")
		addProbeRows(t, w.d, id, 3)
		addProbeRows(t, w.d, bystander, 2)
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t)) // as far as the settling time
		if got := stepOf(t, w.d, id); got != "running/complete" {
			t.Fatalf("the deletion is %s after the first pass, want running/complete", got)
		}
		if n := probeRows(t, w.d, id); n != 0 {
			t.Errorf("%d rows of the probe table are left after the steps", n)
		}
		if n := probeRows(t, w.d, bystander); n != 2 {
			t.Errorf("a tenant that is not deleted holds %d rows, want 2", n)
		}
		// Every call of the step function is followed, in its transaction, by the statement of the eraser, and
		// the transaction commits after it.
		sqls := w.proxy.statements()
		steps, withEraser := 0, 0
		for i, sql := range sqls {
			if !reErasureStep.MatchString(sql) {
				continue
			}
			steps++
			for _, next := range sqls[i+1:] {
				if reProbeDelete.MatchString(next) {
					withEraser++
					break
				}
				if reTxControl.MatchString(next) { // the transaction ended without the eraser
					break
				}
			}
		}
		if steps == 0 || steps != withEraser {
			t.Errorf("%d calls of the step function, %d of them followed by the eraser in the same transaction", steps, withEraser)
		}
		if got, want := int(w.calls.Load()), steps; got != want {
			t.Errorf("%d calls of the eraser for %d steps", got, want)
		}
		w.mu.Lock()
		for _, b := range w.batches {
			if b != lifecycle.Batch {
				t.Errorf("the eraser was given a batch of %d, want %d", b, lifecycle.Batch)
			}
		}
		w.mu.Unlock()
	})

	t.Run("an eraser that reports rows at the end holds the deletion at complete", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "residue")
		addProbeRows(t, w.d, id, 3)
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t))
		w.mu.Lock()
		w.override = func(left int64, err error) (int64, error) { return left + 1, err } // always one row left
		w.mu.Unlock()
		w.d.AgeDeletion(t, id)
		w.clk.Advance(30 * time.Second)
		if err := w.job.Pass(ctx(t)); err == nil {
			t.Fatal("a deletion completed while an eraser reported rows")
		}
		if got := stepOf(t, w.d, id); got != "running/complete" {
			t.Errorf("the deletion is %s, want running/complete: the last step was rolled back", got)
		}
		failing := logsOf(t, w.logs, "tenant deletion failing")
		if len(failing) != 1 || failing[0]["step"] != "complete" || failing[0]["error_class"] != "module_residue" {
			t.Errorf("the lines tenant deletion failing: %v, want one for the step complete with the class module_residue", failing)
		}
		if got := w.job.Stats().Steps[[2]string{"complete", "failed"}]; got != 1 {
			t.Errorf("M47 counts %d failed steps of complete, want 1", got)
		}
		if n := len(logsOf(t, w.logs, "tenant deletion completed")); n != 0 {
			t.Errorf("%d lines tenant deletion completed while rows were left", n)
		}
		// The next pass, with the rows gone, completes it.
		w.mu.Lock()
		w.override = nil
		w.mu.Unlock()
		w.clk.Advance(2 * time.Minute)
		if err := w.job.Pass(ctx(t)); err != nil {
			t.Fatalf("the next pass: %v", err)
		}
		if got := stepOf(t, w.d, id); got != "completed/done" {
			t.Errorf("the deletion is %s after the next pass, want completed/done", got)
		}
	})

	t.Run("more rows than one batch at the end are removed in transactions of their own", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "huge")
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t))
		addProbeRows(t, w.d, id, 250)
		w.mu.Lock()
		w.size = 10 // more than twenty batches
		w.mu.Unlock()
		w.d.AgeDeletion(t, id)
		w.clk.Advance(30 * time.Second)
		if err := w.job.Pass(ctx(t)); err != nil {
			t.Fatalf("the last pass: %v", err)
		}
		if got := stepOf(t, w.d, id); got != "completed/done" {
			t.Errorf("the deletion is %s, want completed/done", got)
		}
		if n := probeRows(t, w.d, id); n != 0 {
			t.Errorf("%d rows are left when the deletion is done", n)
		}
		if failing := logsOf(t, w.logs, "tenant deletion failing"); len(failing) != 0 {
			t.Errorf("lines tenant deletion failing: %v", failing)
		}
	})

	t.Run("a budget spent keeps what was erased and the next pass goes on", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		ids := []tenant.ID{w.d.SeedTenant(t, "huge-one"), w.d.SeedTenant(t, "huge-two")}
		for _, id := range ids {
			w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		}
		_ = w.job.Pass(ctx(t))
		for _, id := range ids {
			addProbeRows(t, w.d, id, 100)
			w.d.AgeDeletion(t, id)
		}
		w.clk.Advance(30 * time.Second)
		w.mu.Lock()
		w.size, w.onCall = 10, func() { w.clk.Advance(10 * time.Second) } // three calls spend the budget
		w.mu.Unlock()
		if err := w.job.Pass(ctx(t)); err == nil {
			t.Fatal("rows are left and the pass reports nothing")
		}
		left := map[tenant.ID]int{}
		for _, id := range ids {
			if got := stepOf(t, w.d, id); got != "running/complete" {
				t.Errorf("the deletion is %s, want running/complete", got)
			}
			// Each tenant had its own budget, and what it erased is committed.
			if left[id] = probeRows(t, w.d, id); left[id] >= 100 || left[id] < 60 {
				t.Errorf("%d rows left of 100 after one budget, want fewer than 100 and at least 60", left[id])
			}
		}
		failing := logsOf(t, w.logs, "tenant deletion failing")
		if len(failing) != 1 || failing[0]["error_class"] != "module_residue" {
			t.Errorf("the lines tenant deletion failing: %v, want one with the class module_residue", failing)
		}
		_ = w.job.Pass(ctx(t))
		for _, id := range ids {
			if n := probeRows(t, w.d, id); n >= left[id] {
				t.Errorf("%d rows left after the next pass, %d before it: no progress", n, left[id])
			}
		}
		for range 10 {
			_ = w.job.Pass(ctx(t))
		}
		for _, id := range ids {
			if got := stepOf(t, w.d, id); got != "completed/done" || probeRows(t, w.d, id) != 0 {
				t.Errorf("the deletion is %s with %d rows, want completed/done with none", got, probeRows(t, w.d, id))
			}
		}
	})

	t.Run("an eraser that never gets to zero does not hold the pass", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "stuck")
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t))
		w.d.AgeDeletion(t, id)
		w.clk.Advance(30 * time.Second)
		w.mu.Lock()
		w.override = func(left int64, err error) (int64, error) { return left + 1, err }
		w.mu.Unlock()
		// With a clock that stands still the calls are bounded all the same.
		before := w.calls.Load()
		if err := w.job.Pass(ctx(t)); err == nil {
			t.Fatal("a deletion completed while an eraser reported rows")
		}
		if n := w.calls.Load() - before; n < 2 || n > 1100 {
			t.Errorf("%d calls of the eraser in one pass, want more than one and a bounded number", n)
		}
		// With a clock that runs, the budget ends the pass.
		w.mu.Lock()
		w.onCall = func() { w.clk.Advance(10 * time.Second) }
		w.mu.Unlock()
		before = w.calls.Load()
		if err := w.job.Pass(ctx(t)); err == nil {
			t.Fatal("a deletion completed while an eraser reported rows")
		}
		if n := w.calls.Load() - before; n > 4 {
			t.Errorf("%d calls of the eraser within the budget, want at most 4", n)
		}
		if got := stepOf(t, w.d, id); got != "running/complete" {
			t.Errorf("the deletion is %s, want running/complete", got)
		}
		if got := w.job.Stats().Steps[[2]string{"complete", "failed"}]; got != 2 {
			t.Errorf("M47 counts %d failed steps of complete, want 2", got)
		}
	})

	t.Run("the cancellation of the context ends the erasing", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "cancelled")
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t))
		addProbeRows(t, w.d, id, 100)
		w.d.AgeDeletion(t, id)
		w.clk.Advance(30 * time.Second)
		c, cancel := context.WithCancel(ctx(t))
		defer cancel()
		var calls atomic.Int32
		w.mu.Lock()
		w.size, w.onCall = 10, func() {
			if calls.Add(1) == 4 {
				cancel()
			}
		}
		w.mu.Unlock()
		if err := w.job.Pass(c); !errors.Is(err, context.Canceled) {
			t.Fatalf("Pass: %v, want context.Canceled", err)
		}
		if n := calls.Load(); n != 4 {
			t.Errorf("%d calls of the eraser, want none after the cancellation", n)
		}
		// The step is rolled back; the two batches erased before are committed.
		if n := probeRows(t, w.d, id); n != 80 {
			t.Errorf("%d rows left, want 80", n)
		}
		if failing := logsOf(t, w.logs, "tenant deletion failing"); len(failing) != 0 {
			t.Errorf("a cancellation is not a failure: %v", failing)
		}
	})

	t.Run("rows written late are gone at the end", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "late")
		addProbeRows(t, w.d, id, 1)
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		_ = w.job.Pass(ctx(t))
		addProbeRows(t, w.d, id, 4) // a transaction that began before the deletion commits now
		if n := probeRows(t, w.d, id); n != 4 {
			t.Fatalf("the late rows are not there: %d", n)
		}
		w.d.AgeDeletion(t, id)
		w.clk.Advance(30 * time.Second)
		if err := w.job.Pass(ctx(t)); err != nil {
			t.Fatalf("the last pass: %v", err)
		}
		if got := stepOf(t, w.d, id); got != "completed/done" {
			t.Errorf("the deletion is %s, want completed/done", got)
		}
		if n := probeRows(t, w.d, id); n != 0 {
			t.Errorf("%d late rows are left when the deletion is done", n)
		}
	})

	t.Run("an error of the eraser rolls the step back", func(t *testing.T) {
		t.Parallel()
		w := newEraserWorld(t, nil)
		id := w.d.SeedTenant(t, "failing")
		addProbeRows(t, w.d, id, 3)
		w.d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
		boom := errors.New("the eraser of the probe failed")
		w.override = func(left int64, _ error) (int64, error) { return left, boom }
		if err := w.job.Pass(ctx(t)); err == nil {
			t.Fatal("an error of the eraser was not returned")
		}
		if got := stepOf(t, w.d, id); got != "scheduled/begin" {
			t.Errorf("the deletion is %s, want scheduled/begin: the step that called the eraser is rolled back", got)
		}
		if n := probeRows(t, w.d, id); n != 3 {
			t.Errorf("%d rows left, want 3: the delete of the eraser is rolled back with the step", n)
		}
		if got := w.job.Stats().Steps[[2]string{"begin", "failed"}]; got != 1 {
			t.Errorf("M47 counts %d failed steps of begin, want 1", got)
		}
		if state := text(t, w.d, `SELECT state FROM pandokos.tenant WHERE id = $1::uuid`, id.String()); state != "suspended" {
			t.Errorf("the tenant is %s, want suspended: the start of the deletion is rolled back", state)
		}
	})

	t.Run("every table of a module that holds a tenant is residue or has an eraser", func(t *testing.T) {
		t.Parallel()
		withEraser := probe.New(probe.Options{Eraser: true})
		d := dbtest.NewMigrated(t, dbtest.WithModules(append(composition.Declared(), withEraser)...))
		def := text(t, d, `SELECT pg_get_functiondef('pandokos.tenant_residue()'::regprocedure)`)
		// The ledger of the gateway is kept, pseudonymized, by the usage steps of the erasure (its rows keep their
		// tenant_id by design): it is neither residue nor erased.
		pseudonymized := map[string]bool{"usage_record": true, "usage_record_default": true}
		for _, m := range append(composition.Declared(), withEraser) {
			for _, table := range m.Tables() {
				if pseudonymized[table] {
					continue
				}
				has := d.Count(t, `SELECT count(*)::int FROM information_schema.columns WHERE table_schema = 'pandokos' AND table_name = $1 AND column_name = 'tenant_id'`, table)
				if has == 0 {
					continue
				}
				named := regexp.MustCompile(`\b` + regexp.QuoteMeta(table) + `\b`).MatchString(def)
				if !named && m.Lifecycle().Erase == nil {
					t.Errorf("the table %s of %s has a tenant_id, is not named by tenant_residue() and the module has no eraser: a deletion leaves its rows", table, m.Name())
				}
			}
		}
	})
}

// TestDestroyedDataKeyErasesEveryDomain is T-1380: values sealed for one tenant in three domains (two new, one of
// v0.4), kept in rows of the probe table and of provider_credential, cannot be opened once the deletion has run to
// done: the data key is gone, and every Unseal fails with the cause data_key_missing, with a fresh unsealer and
// with one that held the key and was invalidated.
func TestDestroyedDataKeyErasesEveryDomain(t *testing.T) {
	t.Parallel()
	p := probe.New(probe.Options{Eraser: true})
	d := dbtest.NewMigrated(t, dbtest.WithModules(probe.List(probe.Options{Eraser: true})...))
	prov := vaulttest.ProviderFor(t, d)
	admin, gw := d.Open(t, store.RoleAdmin), d.Open(t, store.RoleGateway)
	tid := d.SeedTenant(t, "three-domains")

	mk := func(module, purpose string) vault.Domain {
		t.Helper()
		dom, err := vault.NewDomain(module, purpose)
		if err != nil {
			t.Fatal(err)
		}
		return dom
	}
	domains := []vault.Domain{mk("llm-gateway", "provider-credentials"), mk("orbit", "ledger-notes"), mk("harbor", "ledger-tags")}

	type kept struct {
		domain vault.Domain
		record string
		sealed []byte
		plain  string
	}
	var values []kept
	for i, dom := range domains {
		sealer, err := vault.NewSealer(vault.InstallationKeyring(prov), dom)
		if err != nil {
			t.Fatal(err)
		}
		record := text(t, d, `SELECT pandokos.uuid_v7()::text`)
		plain := fmt.Sprintf("synthetic-domain-canary-%04d", i)
		var sealed vault.Sealed
		if err := admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			var err error
			sealed, err = sealer.Seal(c, tx, tid, record, secret.New(plain))
			return err
		}); err != nil {
			t.Fatalf("seal in %v: %v", dom, err)
		}
		if i == 0 {
			d.SuperExecReplica(t, "credential row", `INSERT INTO pandokos.provider_credential (tenant_id, id, provider, label, key_version, secret, fingerprint)
				VALUES ($1::uuid, $2::uuid, 'openai', 'kept', $3, $4, $5)`, tid.String(), record, sealed.KeyVersion, sealed.Secret, sealed.Fingerprint)
		} else {
			d.SuperExecReplica(t, "probe row", `INSERT INTO pandokos.probe_item (tenant_id, id, note, sealed, key_version) VALUES ($1::uuid, $2::uuid, 'kept', $3, $4)`,
				tid.String(), record, sealed.Secret, sealed.KeyVersion)
		}
		values = append(values, kept{dom, record, sealed.Secret, plain})
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); n != 1 {
		t.Fatalf("%d data keys before the deletion, want 1 for the three domains", n)
	}
	newUnsealer := func(dom vault.Domain) *vault.Unsealer {
		t.Helper()
		u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: gw, Keyring: vault.InstallationKeyring(prov), Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute, Domain: dom})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	held := map[string]*vault.Unsealer{}
	for _, v := range values {
		u := newUnsealer(v.domain)
		got, err := u.Unseal(ctx(t), tid, v.record, 1, v.sealed)
		if err != nil || got.Reveal() != v.plain {
			t.Fatalf("a value of %v does not open before the deletion: %v", v.domain, err)
		}
		held[v.domain.String()] = u
	}

	d.RequestDeletion(t, tid, time.Now().Add(-time.Minute))
	proxy := newRecordingProxy(t, fmt.Sprintf("%s:%d", d.Host, d.Port))
	clk := newClock()
	job := &lifecycle.Deleter{DB: workerVia(t, d, proxy.addr), Interval: time.Minute, Logger: slog.New(slog.DiscardHandler), Now: clk.Now,
		Erasers: []lifecycle.Eraser{{Owner: p.Name(), Erase: p.Lifecycle().Erase}}}
	_ = job.Pass(ctx(t))
	d.AgeDeletion(t, tid)
	clk.Advance(30 * time.Second)
	if err := job.Pass(ctx(t)); err != nil {
		t.Fatalf("the last pass: %v", err)
	}
	if got := stepOf(t, d, tid); got != "completed/done" {
		t.Fatalf("the deletion is %s, want completed/done", got)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); n != 0 {
		t.Errorf("%d data keys are left after the deletion", n)
	}
	for _, v := range values {
		for name, u := range map[string]*vault.Unsealer{"fresh": newUnsealer(v.domain), "invalidated": held[v.domain.String()]} {
			if name == "invalidated" {
				u.Invalidate(tid)
			}
			_, err := u.Unseal(ctx(t), tid, v.record, 1, v.sealed)
			var ue *vault.UnsealError
			if !errors.Is(err, vault.ErrUndecryptable) || !errors.As(err, &ue) || ue.Cause != "data_key_missing" {
				t.Errorf("%s unsealer of %v: %v, want ErrUndecryptable with cause data_key_missing", name, v.domain, err)
			}
		}
	}
}
