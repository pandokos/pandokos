package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
)

// The waits of the loop after the database could not be reached: the first, doubling up to the
// second. Variables so that tests can shorten them; a Writer reads them once, in newWriter.
var (
	backoffInitial = 100 * time.Millisecond
	backoffMax     = 5 * time.Second
)

// lockWait is how long an insert waits for a lock. The instances that write one tenant take turns at the row of its event
// stream, each for the time of an insert: the wait is long enough for several full batches, and shorter than the second
// after which PostgreSQL looks for a deadlock. A lock that lasts longer is waited for outside the batches. heldWarnAfter
// is how long before a line says so.
// Variables so that tests can change them; a Writer reads them once, in newWriter.
var (
	lockWait      = 500 * time.Millisecond
	heldWarnAfter = 5 * time.Second
)

const (
	writeTimeout    = 5 * time.Second // one insert
	failingLogEvery = time.Minute     // how often `ledger write failing` and `ledger records held` repeat while the state lasts
)

// maxGroupsAtOnce is how many groups of a batch are written at the same time at most.
const maxGroupsAtOnce = 4

// groupsAtOnceOf is how many groups are written at the same time on a pool of conns connections.
// Each write holds one, and the pool serves the requests under way too: the writer takes no more
// than half of it. A pool of one connection has nothing to leave, and writes one group at a time.
func groupsAtOnceOf(conns int) int { return min(maxGroupsAtOnce, max(1, conns/2)) }

// shareOf is how many slots of a buffer one tenant can take: all but a tenth. The tenth is kept for the others whether they
// ask or not: a slot cannot be taken back from a request in flight. In a buffer of less than ten slots nothing is kept.
func shareOf(buffer int) int { return buffer - buffer/10 }

// Options configure a Writer.
type Options struct {
	DB            *store.DB     // the gateway role; required
	Logger        *slog.Logger  // required
	BufferSize    int           // records admitted and not yet written; > 0
	BatchSize     int           // records per flush; > 0
	FlushInterval time.Duration // how long a record waits for company; > 0
}

// Stats is a snapshot of the counters of a Writer.
type Stats struct {
	InUse     int   // slots taken
	Queued    int   // records waiting to be written
	Written   int64 // rows committed
	Rejected  int64 // records the database refused
	Unwritten int64 // records declared lost at shutdown
	Refused   int64 // admissions refused: a full buffer, a tenant with its share or a closing writer
}

// sink is the store seam: it inserts the records of one tenant in one transaction of that tenant.
type sink interface {
	insert(ctx context.Context, t tenant.ID, records []usage.Record) error
}

// dbSink is the sink of the database.
type dbSink struct {
	db       *store.DB
	lockWait time.Duration
}

func newDBSink(db *store.DB) sink { return dbSink{db: db, lockWait: lockWait} }

func (s dbSink) insert(ctx context.Context, t tenant.ID, records []usage.Record) error {
	rows := make([]row, len(records))
	for i := range records {
		rows[i] = rowOf(&records[i])
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("ledger: encode records: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return s.db.TenantStatementLockWait(ctx, t, s.lockWait, func(ctx context.Context, q store.Statement) error {
		_, err := queries.New(q).InsertUsageRecords(ctx, string(payload))
		return err
	})
}

// Writer is the usage ledger writer; it implements gateway.Recorder.
type Writer struct {
	sink                       sink
	log                        *slog.Logger
	bufferSize, batchSize      int
	share                      int // the slots that one tenant can take
	groupsAtOnce               int // groups of a batch written at the same time
	flushInterval              time.Duration
	backoffInitial, backoffMax time.Duration
	heldWarnAfter              time.Duration

	wake      chan struct{} // capacity 1: a record arrived or Close began
	closeCh   chan struct{} // closed when Close begins
	drained   chan struct{} // closed when closing and no slot is in use
	stop      chan struct{} // closed when Close is done: Run returns
	closeDone chan struct{} // closed when the first Close has returned
	runDone   chan struct{} // closed when Run has returned

	mu         sync.Mutex
	inUse      int
	byTenant   map[tenant.ID]int // the slots in use by tenant, of those that have one
	queue      []usage.Record
	holds      map[tenant.ID]*hold // the tenants behind a lock; none of them has a record in queue
	holding    int                 // the records in holds
	saturated  bool
	closing    bool
	closed     bool // Close has taken the queue: a later record is written off at once
	running    bool
	cancelRun  context.CancelFunc
	warnedFree bool // `usage record without admission` was logged
	written    int64
	rejected   int64
	unwritten  int64
	refused    int64
	closeCount int
}

// New validates the options and returns a Writer.
func New(o Options) (*Writer, error) {
	if o.DB == nil {
		return nil, errors.New("ledger: no database")
	}
	w, err := newWriter(o, newDBSink(o.DB))
	if err != nil {
		return nil, err
	}
	w.groupsAtOnce = groupsAtOnceOf(o.DB.MaxConns())
	return w, nil
}

func newWriter(o Options, s sink) (*Writer, error) {
	switch {
	case o.Logger == nil:
		return nil, errors.New("ledger: no logger")
	case o.BufferSize <= 0:
		return nil, errors.New("ledger: buffer size must be positive")
	case o.BatchSize <= 0:
		return nil, errors.New("ledger: batch size must be positive")
	case o.FlushInterval <= 0:
		return nil, errors.New("ledger: flush interval must be positive")
	case s == nil:
		return nil, errors.New("ledger: no sink")
	}
	return &Writer{
		sink: s, log: o.Logger,
		bufferSize: o.BufferSize, share: shareOf(o.BufferSize), byTenant: map[tenant.ID]int{}, batchSize: o.BatchSize, flushInterval: o.FlushInterval,
		groupsAtOnce:   maxGroupsAtOnce,
		backoffInitial: backoffInitial, backoffMax: backoffMax,
		holds: map[tenant.ID]*hold{}, heldWarnAfter: heldWarnAfter,
		wake: make(chan struct{}, 1), closeCh: make(chan struct{}), drained: make(chan struct{}),
		stop: make(chan struct{}), closeDone: make(chan struct{}), runDone: make(chan struct{}),
	}, nil
}

// hold is the records of one tenant that wait, in arrival order, because another transaction holds a row that their insert
// needs. The other tenants do not wait with it.
type hold struct {
	records []usage.Record
	since   time.Time
	wait    time.Duration // from the last attempt to the next
	due     time.Time     // when the next attempt can be made
}

// holdsAtOnce is how many held tenants are tried with a batch: no more than half of the writes at the same time, because
// each can take lockWait.
func (w *Writer) holdsAtOnce() int { return max(1, w.groupsAtOnce/2) }

// waiting is how many records are neither written nor refused, under mu.
func (w *Writer) waiting() int { return len(w.queue) + w.holding }

// nextHold returns when the first held tenant can be tried, under mu; false when none is held.
func (w *Writer) nextHold() (due time.Time, ok bool) {
	for _, h := range w.holds {
		if !ok || h.due.Before(due) {
			due, ok = h.due, true
		}
	}
	return due, ok
}

// dueHolds returns the held tenants to try now, those that are due for longest first, under mu.
func (w *Writer) dueHolds(now time.Time) []tenant.ID {
	var due []tenant.ID
	for t, h := range w.holds {
		if !h.due.After(now) {
			due = append(due, t)
		}
	}
	slices.SortFunc(due, func(a, b tenant.ID) int { return w.holds[a].due.Compare(w.holds[b].due) })
	return due[:min(len(due), w.holdsAtOnce())]
}

func (w *Writer) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Admit takes a slot for one request of a tenant or says why there is none: usage.ErrTenantShare when the tenant holds its
// share, which is no state of the instance, else usage.ErrBufferFull.
func (w *Writer) Admit(t tenant.ID) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closing {
		w.refused++
		return usage.ErrBufferFull
	}
	if w.byTenant[t] >= w.share && w.share < w.bufferSize {
		w.refused++
		return usage.ErrTenantShare
	}
	if w.inUse >= w.bufferSize {
		w.saturated = true
		w.refused++
		return usage.ErrBufferFull
	}
	w.take(t)
	return nil
}

// take and free count a slot of a tenant, under mu.
func (w *Writer) take(t tenant.ID) {
	w.inUse++
	w.byTenant[t]++
}

func (w *Writer) free(t tenant.ID) {
	w.inUse--
	if n := w.byTenant[t]; n > 1 {
		w.byTenant[t] = n - 1
	} else {
		delete(w.byTenant, t)
	}
}

// Record takes the record of an admitted request. It does not block.
func (w *Writer) Record(r usage.Record) {
	err := r.Validate()
	w.mu.Lock()
	if w.closed {
		// Close has finished: nobody reads the queue any more.
		w.unwritten++
		w.mu.Unlock()
		// Lost like the records Close counted: one line says so, with nothing of the record.
		w.log.Error("usage record not written")
		return
	}
	covered := w.inUse > w.waiting() // a slot is held for a request that has not recorded yet
	if err != nil {
		w.rejected++
		if covered {
			w.free(r.TenantID)
			w.afterFree()
		}
		warn := !covered && !w.warnedFree
		if warn {
			w.warnedFree = true
		}
		w.mu.Unlock()
		// What is logged: the request ID, when it passed its check, and the name of the column
		// that failed, never a value.
		attrs := []any{"error", err.Error()}
		if !slices.Contains(r.Failed(), "request_id") {
			attrs = append([]any{"request_id", r.RequestID}, attrs...)
		}
		w.log.Error("usage record rejected", attrs...)
		if warn {
			w.log.Error("usage record without admission")
		}
		return
	}
	warn := false
	if !covered {
		w.take(r.TenantID)
		warn = !w.warnedFree
		w.warnedFree = true
	}
	if h := w.holds[r.TenantID]; h != nil {
		h.records = append(h.records, r)
		w.holding++
	} else {
		w.queue = append(w.queue, r)
	}
	w.mu.Unlock()
	if warn {
		w.log.Error("usage record without admission")
	}
	w.poke()
}

// afterFree runs under mu after slots were freed.
func (w *Writer) afterFree() {
	if w.saturated && w.inUse <= w.bufferSize/2 {
		w.saturated = false
	}
	if w.closing && w.inUse == 0 {
		select {
		case <-w.drained:
		default:
			close(w.drained)
		}
	}
}

// Ready fails with "ledger: buffer full" from the moment an Admit is refused until the slots
// in use fall to half of BufferSize; it is a health.Check.
func (w *Writer) Ready(ctx context.Context) error {
	_ = ctx
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.saturated {
		return fmt.Errorf("ledger: buffer full (%d of %d slots in use)", w.inUse, w.bufferSize)
	}
	return nil
}

// OldestPendingStart returns the smallest StartedAt among the records handed to the writer that
// are neither committed nor rejected: the queue, which also holds the batch being written, and the held tenants. It
// returns false when there is none. Counters that follow the ledger use it to know before which
// instant the ledger is complete.
func (w *Writer) OldestPendingStart() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var oldest time.Time
	found := false
	see := func(records []usage.Record) {
		for i := range records {
			if t := records[i].StartedAt; !found || t.Before(oldest) {
				oldest, found = t, true
			}
		}
	}
	see(w.queue)
	for _, h := range w.holds {
		see(h.records)
	}
	return oldest, found
}

// Stats returns the counters.
func (w *Writer) Stats() Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Stats{InUse: w.inUse, Queued: w.waiting(), Written: w.written, Rejected: w.rejected, Unwritten: w.unwritten, Refused: w.refused}
}

// Run is the writing loop; it returns after Close, or when ctx ends.
func (w *Writer) Run(ctx context.Context) {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return
	}
	select {
	case <-w.stop:
		w.mu.Unlock()
		return
	default:
	}
	w.running = true
	ctx, cancel := context.WithCancel(ctx)
	w.cancelRun = cancel
	w.mu.Unlock()
	defer close(w.runDone)
	defer cancel()

	l := loop{w: w, wait: w.backoffInitial}
	for {
		if !l.waitForBatch(ctx) {
			return
		}
		for l.flush(ctx) {
			if !l.backoff(ctx) {
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// loop is the state of the writing goroutine.
type loop struct {
	w        *Writer
	wait     time.Duration // the next wait after a failure
	failing  bool
	failures int
	lastWarn time.Time
	fast     bool // Close began: retry quickly

	heldSaid bool // `ledger records held` was logged and no `ledger records released` since
	lastHeld time.Time
}

// waitForBatch blocks until a batch is due: BatchSize records are waiting, or FlushInterval has
// passed since a record was first seen waiting, or Close began and a record is waiting, or a held
// tenant can be tried. It returns false when the loop must end.
func (l *loop) waitForBatch(ctx context.Context) bool {
	w := l.w
	var flushAt time.Time // zero while no record was seen waiting
	for {
		w.mu.Lock()
		n, closing := len(w.queue), w.closing
		at, timed := w.nextHold()
		w.mu.Unlock()
		select {
		case <-w.stop:
			return false
		case <-ctx.Done():
			return false
		default:
		}
		now := time.Now()
		if n >= w.batchSize || n > 0 && closing {
			return true
		}
		if n > 0 {
			if flushAt.IsZero() {
				flushAt = now.Add(w.flushInterval)
			}
			if !timed || flushAt.Before(at) {
				at, timed = flushAt, true
			}
		}
		if timed && !at.After(now) {
			return true
		}
		if !l.sleep(ctx, at, timed) {
			return false
		}
	}
}

// sleep waits for the instant, when there is one, or for a wake; it returns false when the loop must end.
func (l *loop) sleep(ctx context.Context, until time.Time, timed bool) bool {
	var fire <-chan time.Time
	if timed {
		timer := time.NewTimer(time.Until(until))
		defer timer.Stop()
		fire = timer.C
	}
	select {
	case <-l.w.wake:
	case <-fire:
	case <-l.w.stop:
		return false
	case <-ctx.Done():
		return false
	}
	return true
}

// backoff waits before a retry; it returns false when the loop must end.
func (l *loop) backoff(ctx context.Context) bool {
	w := l.w
	d := l.wait
	l.wait = min(l.wait*2, w.backoffMax)
	timer := time.NewTimer(d)
	defer timer.Stop()
	var closing <-chan struct{}
	if !l.fast {
		closing = w.closeCh
	}
	select {
	case <-timer.C:
	case <-closing: // Close began: do not sit out a long wait; the waits that follow stay short
		l.fast = true
		l.wait = min(l.wait, w.backoffInitial)
	case <-w.stop:
		return false
	case <-ctx.Done():
		return false
	}
	return ctx.Err() == nil
}

type group struct {
	tenant tenant.ID
	idx    []int // positions in the batch, in arrival order
}

// flush writes one batch: records of the queue and, after them, those of held tenants that are due.
// It returns true when the database could not be reached and the loop must wait and try again. A group
// that meets a lock is held and is no reason for the others to wait.
func (l *loop) flush(ctx context.Context) (retry bool) {
	w := l.w
	w.mu.Lock()
	n := min(len(w.queue), w.batchSize)
	batch := append([]usage.Record(nil), w.queue[:n]...)
	for _, t := range w.dueHolds(time.Now()) {
		h := w.holds[t]
		batch = append(batch, h.records[:min(len(h.records), w.batchSize)]...)
	}
	w.mu.Unlock()
	if len(batch) == 0 {
		return false
	}

	var groups []*group
	byTenant := map[tenant.ID]*group{}
	for i := range batch {
		g := byTenant[batch[i].TenantID]
		if g == nil {
			g = &group{tenant: batch[i].TenantID}
			byTenant[g.tenant] = g
			groups = append(groups, g)
		}
		g.idx = append(g.idx, i)
	}

	results := w.writeGroups(ctx, batch, groups)

	// Applied here, by the loop's goroutine alone and in the order of the groups.
	settled := make([]bool, len(batch))
	var written, rejected int
	var unavailable error
	for _, res := range results {
		for _, j := range res.written {
			settled[j] = true
		}
		written += len(res.written)
		// A write that follows, in this order, a group that found no database does not reset the
		// wait: while one group cannot be written, the wait grows and the state is logged once.
		if (len(res.written) > 0 || res.locked) && unavailable == nil {
			l.succeeded()
		}
		for _, f := range res.refused {
			w.reject(&batch[f.at], f.err)
			settled[f.at] = true
		}
		rejected += len(res.refused)
		if unavailable == nil {
			unavailable = res.unavailable
		}
	}

	w.mu.Lock()
	w.settle(batch, n, settled, groups, results)
	w.written += int64(written)
	w.rejected += int64(rejected)
	w.afterFree()
	queued, inUse := w.waiting(), w.inUse
	w.mu.Unlock()
	l.sayHeld()

	if unavailable == nil {
		return false
	}
	if ctx.Err() != nil { // Close gave up or the loop's context ended: not a state of the database
		return false
	}
	l.failures++
	if !l.failing || time.Since(l.lastWarn) >= failingLogEvery {
		l.failing = true
		l.lastWarn = time.Now()
		w.log.Warn("ledger write failing", "error", unavailable.Error(), "queued", queued, "in_use", inUse, "failures", l.failures)
	}
	return true
}

// settle applies what became of a batch, whose first n records are of the queue, under mu. The records that are done
// leave and give their slots back; a tenant that met a lock is held with everything it has in the queue, and one whose
// records were taken by the database is held no more. The order inside a tenant does not change.
func (w *Writer) settle(batch []usage.Record, n int, settled []bool, groups []*group, results []groupResult) {
	for i := range batch {
		if settled[i] {
			w.free(batch[i].TenantID)
		}
	}
	now := time.Now()
	fresh := map[tenant.ID]*hold{}
	var back []usage.Record // of tenants that are held no more
	for i, g := range groups {
		h, res := w.holds[g.tenant], results[i]
		if h == nil {
			if res.locked {
				fresh[g.tenant] = &hold{since: now, wait: w.backoffInitial, due: now.Add(w.backoffInitial)}
			}
			continue
		}
		done := len(res.written) + len(res.refused)
		if done > 0 {
			// A group of a held tenant is the first records of the hold.
			rest := make([]usage.Record, 0, len(h.records)-done)
			for k, j := range g.idx {
				if !settled[j] {
					rest = append(rest, h.records[k])
				}
			}
			h.records = append(rest, h.records[len(g.idx):]...)
			w.holding -= done
		}
		switch {
		case res.locked:
			h.wait = min(h.wait*2, w.backoffMax)
			if w.closing {
				h.wait = w.backoffInitial
			}
			h.due = now.Add(h.wait)
		case done == len(g.idx):
			back = append(back, h.records...)
			w.holding -= len(h.records)
			delete(w.holds, g.tenant)
		}
	}
	rest := make([]usage.Record, 0, len(w.queue)+len(back))
	for i := range w.queue {
		if i < n && settled[i] {
			continue
		}
		if h := fresh[w.queue[i].TenantID]; h != nil {
			h.records = append(h.records, w.queue[i])
			w.holding++
			continue
		}
		rest = append(rest, w.queue[i])
	}
	w.queue = append(rest, back...)
	for t, h := range fresh {
		w.holds[t] = h
	}
}

// sayHeld logs that records wait behind a lock for long, when that begins and once a minute, and its end.
func (l *loop) sayHeld() {
	w := l.w
	now := time.Now()
	w.mu.Lock()
	tenants, records, long := len(w.holds), w.holding, false
	for _, h := range w.holds {
		long = long || now.Sub(h.since) >= w.heldWarnAfter
	}
	w.mu.Unlock()
	switch {
	case long && (!l.heldSaid || now.Sub(l.lastHeld) >= failingLogEvery):
		l.heldSaid, l.lastHeld = true, now
		w.log.Warn("ledger records held", "tenants", tenants, "queued", records)
	case tenants == 0 && l.heldSaid:
		l.heldSaid = false
		w.log.Info("ledger records released")
	}
}

// groupResult is what the writing of one group did, as positions in the batch. It is empty for a
// group that was not started.
type groupResult struct {
	written     []int
	refused     []refusal
	unavailable error // the database could not be reached: the other positions stay queued
	locked      bool  // another transaction holds a row that the insert needs: the other positions wait for it
}

type refusal struct {
	at  int
	err error
}

// writeGroups writes the groups of a batch, at most groupsAtOnce at the same time, and returns
// when those it started have ended. After one found no database no other is started. A single
// group is written by the caller's goroutine. The batch is only read.
func (w *Writer) writeGroups(ctx context.Context, batch []usage.Record, groups []*group) []groupResult {
	results := make([]groupResult, len(groups))
	var next atomic.Int64
	var down atomic.Bool
	work := func() {
		for !down.Load() {
			i := int(next.Add(1)) - 1
			if i >= len(groups) {
				return
			}
			results[i] = w.writeGroup(ctx, batch, groups[i])
			if results[i].unavailable != nil {
				down.Store(true)
			}
		}
	}
	if len(groups) == 1 {
		work()
		return results
	}
	var wg sync.WaitGroup
	for range min(w.groupsAtOnce, len(groups)) {
		wg.Go(work)
	}
	wg.Wait()
	return results
}

// writeGroup inserts the records of one tenant in one transaction. A refusal that is not about
// the state of the database makes it insert them one by one, to find the record refused.
func (w *Writer) writeGroup(ctx context.Context, batch []usage.Record, g *group) (res groupResult) {
	records := make([]usage.Record, len(g.idx))
	for i, j := range g.idx {
		records[i] = batch[j]
	}
	err := w.sink.insert(ctx, g.tenant, records)
	switch {
	case err == nil:
		res.written = g.idx
	case isLocked(err):
		res.locked = true
	case retryable(err):
		res.unavailable = err
	case len(g.idx) == 1:
		res.refused = []refusal{{g.idx[0], err}}
	default:
		for _, j := range g.idx {
			err := w.sink.insert(ctx, g.tenant, batch[j:j+1])
			switch {
			case err == nil:
				res.written = append(res.written, j)
			case isLocked(err):
				res.locked = true
				return res
			case retryable(err):
				res.unavailable = err
				return res
			default:
				res.refused = append(res.refused, refusal{j, err})
			}
		}
	}
	return res
}

// succeeded notes that the database answered.
func (l *loop) succeeded() {
	l.wait = l.w.backoffInitial
	l.fast = false
	if l.failing {
		l.failing = false
		l.w.log.Info("ledger write recovered", "failures", l.failures)
	}
	l.failures = 0
}

// reject logs a record the database refuses; its slot is freed by the caller. The line names the
// request and carries the SQLSTATE and the constraint: never a field of the row (ADR 0055).
func (w *Writer) reject(r *usage.Record, err error) {
	_, constraint, _ := store.ConstraintViolation(err)
	w.log.Error("usage record rejected", "request_id", r.RequestID, "sqlstate", store.SQLState(err), "constraint", constraint)
}

// retryable says whether a refusal is about the state of the database and not about the record:
// the database is out of reach, or it is busy or failing over (serialization failure, deadlock,
// read-only transaction). The records stay queued and the loop backs off.
func retryable(err error) bool {
	if store.IsUnavailable(err) {
		return true
	}
	switch store.SQLState(err) {
	case "40001", "40P01", "25006":
		return true
	}
	return false
}

// isLocked says that an insert gave up its wait for a lock: a matter of the rows of its tenant and not of the database.
func isLocked(err error) bool { return store.SQLState(err) == "55P03" }

// Close flushes what it can until ctx ends and returns the number of records not written. It
// refuses further admissions; it returns when no slot is in use (every admitted request has
// recorded and every record is written) or when ctx ends, and then writes off what remains.
// Run returns before Close does. Close is idempotent.
func (w *Writer) Close(ctx context.Context) (unwritten int) {
	w.mu.Lock()
	if w.closing {
		w.mu.Unlock()
		select {
		case <-w.closeDone:
		case <-ctx.Done():
			return 0
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.closeCount
	}
	w.closing = true
	close(w.closeCh)
	for _, h := range w.holds { // do not sit out a long wait
		h.wait, h.due = w.backoffInitial, time.Time{}
	}
	w.afterFree()
	w.mu.Unlock()
	w.poke()

	select {
	case <-w.drained:
	case <-ctx.Done():
	}

	w.mu.Lock()
	running, cancel := w.running, w.cancelRun
	w.mu.Unlock()
	if ctx.Err() != nil && cancel != nil {
		cancel() // an insert in flight must not outlive the deadline
	}
	close(w.stop)
	if running {
		<-w.runDone
	}

	w.mu.Lock()
	remaining := w.queue
	for _, h := range w.holds {
		remaining = append(remaining, h.records...)
	}
	w.queue, w.holding = nil, 0
	clear(w.holds)
	missing := w.inUse - len(remaining)
	w.inUse = 0
	clear(w.byTenant)
	w.unwritten += int64(len(remaining))
	w.closeCount = len(remaining)
	w.closed = true
	w.mu.Unlock()

	if len(remaining) > 0 || missing > 0 {
		w.log.Error("ledger closed with records lost", "unwritten", len(remaining), "missing", missing)
	} else {
		w.log.Info("ledger closed", "unwritten", 0, "missing", 0)
	}
	close(w.closeDone)
	return len(remaining)
}
