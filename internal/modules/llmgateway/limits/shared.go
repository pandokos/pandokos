package limits

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// SharedOptions configure a Shared.
type SharedOptions struct {
	Conn     Scripter // required
	Prefix   string   // "pandokos:1"
	Instance string   // the process's service.instance.id
	// Roles are the roles of the process as letters: "g" (gateway), "w" (worker), "gw"; empty is "gw", a process
	// with the roles that serve requests and read the ledger (sprint 8.2, section 5.6). The heartbeat publishes
	// them; only a process with "w" sweeps, and only one with "w" is counted as a worker.
	Roles   string
	Logger  *slog.Logger
	Events  EventSink
	Horizon time.Duration
	// Timeout is the wait of reserve, settle and release; background calls get max(1 s, 10 x Timeout).
	Timeout time.Duration
	// ConnectTimeout bounds the first contact: every heartbeat until one has succeeded, which may have to dial
	// (dial, TLS, AUTH, the script and the reads that follow it, under one deadline). After a success, a
	// heartbeat that follows a failed one or runs while the breaker is open (it may have to dial again) waits
	// max(background wait, ConnectTimeout); one whose predecessor succeeded waits the background wait. Zero: the
	// background wait alone.
	ConnectTimeout time.Duration
	// Info is the version and the settings fingerprint, published with the heartbeat.
	Info string
	// Pending returns the start of the ledger writer's oldest pending record.
	Pending func() (time.Time, bool)
	// Observer is told of every call, mode change, generation change and deferred settle: the metrics of the
	// counter store, which carry no tenant and no key. Nil: nobody.
	Observer StoreObserver
	// OnStoreFailure is limits.on_store_failure, for the line that tells the breaker opened.
	OnStoreFailure string
	// Topology ("standalone" or "sentinel") and TLS are what the line "counter store ready" says.
	Topology string
	TLS      bool
}

// StoreObserver receives what happens to the counter store, for the metrics (sprint 8.1, section 5.19). The
// operation is one of reserve, settle, release, load, fold, rebase, heartbeat, sweep; the result one of ok,
// timeout, unavailable, error; the mode one of shared, unreachable; a deferred result one of sent, dropped.
// Nothing here names a tenant or a key.
type StoreObserver interface {
	StoreCall(operation, result string, d time.Duration)
	StoreMode(to string)
	StoreGeneration()
	StoreDeferred(result string)
}

// Shared is the counter store over a Valkey that every instance of an installation shares: the same
// decisions as Memory for all of them (sprint 8.1, section 5.8).
type Shared struct {
	o       SharedOptions
	keys    keyspace
	scripts map[string]Script
	br      *breaker
	seq     atomic.Uint64

	// now is the instance's clock (the safe point, the heartbeat's skew); time.Now when nil.
	now func() time.Time
	// serverClock overrides the server's clock: when set, ARGV[1] of every script carries its value in
	// milliseconds. Set from _test.go files of package limits only (T-R105); nil in production.
	serverClock func() time.Time

	modeMu      sync.Mutex
	modeHooks   []func(open bool, outage time.Duration)
	healthHooks []func()
	modeChanges atomic.Int64 // changes of the breaker's mode
	lastClass   atomic.Value // string: the class of the last failure that counted towards the breaker
	deferredLen func() int   // how many settles wait for the store (set by the Fallback), for the line at recovery
	selfInfo    memberInfo   // this instance's own member info, when o.Info has the layout of EncodeMemberInfo
	selfKnown   bool
	roles       string       // the roles of the process as the heartbeat publishes them: g, w or gw
	worker      bool         // the process has the worker role
	gatewayRole bool         // the process has the gateway role
	workers     atomic.Int64 // live workers at the last heartbeat
	workerSeen  atomic.Int32 // 0 before the first heartbeat, 1 when the last saw a worker, 2 when it saw none
	mismatch    atomic.Int64 // installation settings that differ from another live instance

	expired   atomic.Int64
	changes   atomic.Int64 // generation changes seen
	members   atomic.Int64 // live members at the last heartbeat
	skew      atomic.Int64 // the instance's clock minus the server's, in ns: the last heartbeat's estimate, within half its round trip
	skewFar   atomic.Bool  // the skew is 60 s or more: the readiness check fails (section 5.6)
	everBeat  atomic.Bool  // a heartbeat has succeeded, once
	beatLost  atomic.Bool  // the last heartbeat failed by timeout or connection: the next may have to dial again
	heartbeat atomic.Int32 // 0 before the first heartbeat, 1 when the last succeeded, 2 when it failed

	mu         sync.Mutex
	gen        string                  // the generation the last heartbeat saw; "" before the first
	minSafe    time.Time               // the earliest safe point of the other members, from the last heartbeat
	digests    int                     // how many different settings digests the members publish
	missing    map[counterKey]struct{} // period counters the store said were not loaded
	loaded     map[counterKey]struct{} // period counters this instance knows the store holds, in this generation
	offered    map[offerKey]struct{}   // the events this instance offered: not offered again
	noState    map[tenant.ID]struct{}  // tenants the last reserve found without a state: Cut says so without asking
	skewWarned time.Time               // the last warning about the clock
	skewOff    bool                    // the skew is above the warning threshold: the heartbeat warns
	contacted  bool                    // the first heartbeat succeeded: "counter store ready" was written
	policyRead bool                    // INFO memory answered (or is being read): the eviction policy is known
	checked    bool                    // the settings of the members were compared once
	differing  string                  // the difference set last warned about; "" when there is none
	cutSeen    map[tenant.ID]int64     // the cut of a tenant this instance last read or reached (Unix s): a rebase is made on it
	orgOwners  map[tenant.ID]struct{}  // the owners of the index of organizations, as the last read of the indexes or an install found them
}

var _ PeriodStore = (*Shared)(nil)

// SharedStats is a snapshot of the calls of a Shared: calls and durations by operation, members, clock
// skew, generation changes, expired reservations.
type SharedStats struct {
	Members           int
	ClockSkew         time.Duration
	GenerationChanges int64
	Expired           int64
	Unreachable       bool  // the breaker is open: no request waits for the store
	ModeChanges       int64 // changes of the breaker's mode
	SettingsMismatch  int   // installation settings that differ from another live instance
}

// errBeforeCut is the answer to a request that started before the cut of its tenant: a valid answer of the
// store that changed nothing, not a failure of the store.
var errBeforeCut = errors.New("limits: the request started before the cut of its tenant")

// maxMissing bounds the memory of the counters the store said were not loaded: past it the memory is
// forgotten, and the next request that needs a counter learns it again.
const maxMissing = 4096

// NewShared returns a Shared.
func NewShared(o SharedOptions) (*Shared, error) {
	switch {
	case o.Conn == nil:
		return nil, errors.New("limits: the shared store needs a connection")
	case o.Logger == nil:
		return nil, errors.New("limits: the shared store needs a logger")
	case o.Prefix == "":
		return nil, errors.New("limits: the shared store needs a key prefix")
	case o.Instance == "":
		return nil, errors.New("limits: the shared store needs an instance ID")
	}
	roles, err := normalizeRoles(o.Roles)
	if err != nil {
		return nil, err
	}
	o.Roles = roles
	if o.Horizon <= 0 {
		o.Horizon = 12*time.Minute + 30*time.Second
	}
	if o.Timeout <= 0 {
		o.Timeout = 100 * time.Millisecond
	}
	s := &Shared{o: o, roles: roles, worker: strings.Contains(roles, "w"), gatewayRole: strings.Contains(roles, "g"), keys: keyspace{prefix: o.Prefix}, scripts: map[string]Script{}, missing: map[counterKey]struct{}{},
		loaded: map[counterKey]struct{}{}, offered: map[offerKey]struct{}{}, noState: map[tenant.ID]struct{}{}, cutSeen: map[tenant.ID]int64{}, orgOwners: map[tenant.ID]struct{}{}}
	for _, name := range ScriptNames() {
		body, ok := ScriptSource(name)
		if !ok {
			return nil, fmt.Errorf("limits: the script %s is not embedded", name)
		}
		s.scripts[name] = Script{Name: name, Body: body}
	}
	if mi, err := decodeMemberInfo(o.Info); err == nil {
		s.selfInfo, s.selfKnown = mi, true
	}
	s.br = newBreaker(s.clock, s.modeChanged)
	return s, nil
}

// clock is the instance's clock.
func (s *Shared) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// clockArg is ARGV[1] of every script: the server's clock override in milliseconds, empty in production.
func (s *Shared) clockArg() string {
	if s.serverClock != nil {
		return strconv.FormatInt(s.serverClock().UnixMilli(), 10)
	}
	return ""
}

// run sends the named script, within the timeout of a request. An error reply of the script (a violated
// contract) and a failure of the connection are returned as they are, wrapped with the script's name; no call
// is ever repeated here. While the breaker is open nothing is sent: the answer is ErrStoreUnavailable at once.
func (s *Shared) run(ctx context.Context, name string, keys, args []string) (Reply, error) {
	return s.runOp(ctx, s.o.Timeout, scriptOperation(name), name, keys, args)
}

// runWithin is run with the wait d: a request waits Timeout, a background call (the sweep, a load) waits
// background().
func (s *Shared) runWithin(ctx context.Context, d time.Duration, name string, keys, args []string) (Reply, error) {
	return s.runOp(ctx, d, scriptOperation(name), name, keys, args)
}

// runOp is runWithin for the operation the metrics count the call as.
func (s *Shared) runOp(ctx context.Context, d time.Duration, op, name string, keys, args []string) (Reply, error) {
	return s.call(ctx, d, false, op, name, func(ctx context.Context) (Reply, error) {
		return s.o.Conn.Run(ctx, s.scripts[name], keys, args)
	})
}

// scriptOperation is the operation of the metrics (a closed list) a script belongs to.
func scriptOperation(name string) string {
	switch name {
	case "reserve", "settle", "rebase":
		return name
	case "foldbegin", "foldend", "foldapply":
		return "fold"
	case "beat", "leave":
		return "heartbeat"
	}
	return "load"
}

// callResult is the result of the metrics (a closed list) of a call that ended with err.
func callResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case storeFailure(err):
		var c interface{ Class() string }
		if errors.As(err, &c) && c.Class() == "timeout" {
			return "timeout"
		}
		return "unavailable"
	}
	return "error"
}

// call is the one place every call to the store goes through: it refuses at once while the breaker is open
// (unless the call is a probe: the heartbeat and the leave), bounds the wait, tells the breaker how the call
// went and the observer what it took. Only a timeout or a connection failure is a failure: a refusal, a status
// or a malformed answer is the store working.
func (s *Shared) call(ctx context.Context, d time.Duration, probe bool, op, name string, f func(context.Context) (Reply, error)) (Reply, error) {
	if !probe && !s.br.allow() {
		return Reply{}, fmt.Errorf("limits: counter store: %s: %w", name, ErrStoreUnavailable)
	}
	cctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	began := time.Now()
	r, err := f(cctx)
	if err != nil {
		// A call the caller gave up on (its context ended first) says nothing about the store.
		if ctx.Err() == nil {
			s.observe(op, callResult(err), time.Since(began))
			if storeFailure(err) {
				s.lastClass.Store(sharedClass(err))
				if probe {
					s.br.heartbeatFailed()
				} else {
					s.br.failed()
				}
			}
		}
		return Reply{}, fmt.Errorf("limits: counter store: %s: %w", name, err)
	}
	s.observe(op, "ok", time.Since(began))
	if probe {
		s.br.ok()
	} else {
		s.br.callOK()
	}
	return r, nil
}

func (s *Shared) observe(op, result string, d time.Duration) {
	if s.o.Observer != nil {
		s.o.Observer.StoreCall(op, result, d)
	}
}

// modeChanged is told by the breaker, once per change of mode: the log line, the count, and whoever asked to be
// told (the Fallback, which sends what it deferred at recovery).
func (s *Shared) modeChanged(to breakerState) {
	s.modeChanges.Add(1)
	open := to == breakerOpen
	var outage time.Duration
	if open {
		class, _ := s.lastClass.Load().(string)
		if class == "" {
			class = "unavailable"
		}
		s.o.Logger.Error("counter store unreachable", "error_class", class, "on_store_failure", s.o.OnStoreFailure)
		s.noteMode("unreachable")
	} else {
		outage = s.br.lastOutage()
		queued := 0
		if s.deferredLen != nil {
			queued = s.deferredLen()
		}
		s.o.Logger.Info("counter store reachable", "outage_ms", outage.Milliseconds(), "deferred", queued)
		s.noteMode("shared")
	}
	s.modeMu.Lock()
	hooks := slices.Clone(s.modeHooks)
	s.modeMu.Unlock()
	for _, h := range hooks {
		h(open, outage)
	}
}

func (s *Shared) noteMode(to string) {
	if s.o.Observer != nil {
		s.o.Observer.StoreMode(to)
	}
}

// onHealthy registers a function called after every heartbeat that succeeded.
func (s *Shared) onHealthy(f func()) {
	s.modeMu.Lock()
	s.healthHooks = append(s.healthHooks, f)
	s.modeMu.Unlock()
}

// onMode registers a function called at every change of the breaker's mode, with the length of the outage when
// it closes.
func (s *Shared) onMode(f func(open bool, outage time.Duration)) {
	s.modeMu.Lock()
	s.modeHooks = append(s.modeHooks, f)
	s.modeMu.Unlock()
}

// heartbeatEvery is how often Run sends the heartbeat and sweeps (sprint 8.1, section 5.7); while the breaker
// is open Run probes with a heartbeat at most once a second instead. A probe waits what beatWait says (the
// first contact connect_timeout, a probe after a failure max(background wait, connect_timeout)), so against a
// store that accepts but does not answer each probe takes that long and the probes are slower than one a second.
const heartbeatEvery = 5 * time.Second

// Run sends the heartbeat every 5 s, and sweeps expired reservations when the process has the worker role, until ctx is done; while the breaker is open
// it sends the heartbeat as a probe, at most once a second, each bounded by the wait of beatWait.
func (s *Shared) Run(ctx context.Context) {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	var last time.Time // the real time of the last heartbeat of the normal rhythm
	for {
		if s.br.state() == breakerOpen {
			if s.br.probeDue() {
				s.beatOnce(ctx)
			}
		} else if now := time.Now(); last.IsZero() || now.Sub(last) >= heartbeatEvery {
			last = now
			s.beatOnce(ctx)
			if ctx.Err() != nil {
				return
			}
			if s.worker && s.br.allow() {
				if _, err := s.Sweep(ctx, s.serverNow()); err != nil && ctx.Err() == nil && !errors.Is(err, ErrStoreUnavailable) {
					s.o.Logger.Warn("limit reservations could not be swept", "error_class", sharedClass(err))
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}

// beatOnce sends one heartbeat and logs a failure once, and the recovery.
func (s *Shared) beatOnce(ctx context.Context) {
	err := s.Beat(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		if s.heartbeat.Swap(2) != 2 {
			s.o.Logger.Warn("counter store heartbeat failed", "error_class", sharedClass(err))
		}
	case err == nil:
		if s.heartbeat.Swap(1) == 2 {
			s.o.Logger.Info("counter store heartbeat succeeded again")
		}
		s.modeMu.Lock()
		hooks := slices.Clone(s.healthHooks)
		s.modeMu.Unlock()
		for _, h := range hooks {
			h()
		}
	}
}

// serverNow is the server's clock where the instance cannot read it: the override of the tests, else the
// instance's own clock corrected by the skew the last heartbeat estimated (within half its round trip). The
// deadline of a load request is compared on this clock, by the gateway that writes it and the worker that reads it.
func (s *Shared) serverNow() time.Time {
	if s.serverClock != nil {
		return s.serverClock()
	}
	if s.everBeat.Load() {
		return s.clock().Add(-time.Duration(s.skew.Load()))
	}
	return s.clock()
}

// pushLoad puts a load request on the queue of the workers (the script loadreq): the queue of the owners that are
// organizations when org is true, which only workers of v0.5 or later serve (ADR 0092 point 12). ErrLoadQueueFull
// when the queue holds loadQueueMax requests.
func (s *Shared) pushLoad(ctx context.Context, raw []byte, org bool) error {
	queue := s.keys.loadQueue()
	if org {
		queue = s.keys.organizationLoadQueue()
	}
	rep, err := s.runWithin(ctx, s.background(), "loadreq", []string{queue},
		[]string{string(raw), strconv.Itoa(loadQueueMax), strconv.FormatInt(loadQueueLife.Milliseconds(), 10)})
	if err != nil {
		return err
	}
	full, err := decodeLoadPush(rep)
	if err != nil {
		return err
	}
	if full {
		return ErrLoadQueueFull
	}
	return nil
}

// The queue of load requests holds at most loadQueueMax requests, and the list lives loadQueueLife after the
// last push (sprint 8.2, section 5.6).
const (
	loadQueueMax  = 1024
	loadQueueLife = time.Minute
)

// sharedClass is the class of an error of the store for a log line: never the text of the error.
func sharedClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errMalformed):
		return "malformed"
	case storeFailure(err):
		return "unavailable"
	}
	return "other"
}

// safePoint is what this instance publishes with its heartbeat: every request it started before this instant
// has ended and its record is committed, rejected or lost (sprint 8.1, section 5.9).
func (s *Shared) safePoint() time.Time {
	p := s.clock().Add(-s.o.Horizon)
	if s.o.Pending != nil {
		if old, ok := s.o.Pending(); ok && old.Before(p) {
			p = old
		}
	}
	return p
}

// skewWarning is the skew above which the heartbeat warns (at most once a minute). Like skewNotReady, it is
// decided on the interval of the estimate (Beat).
const skewWarning = 2 * time.Second

// beatWait is the wait of a heartbeat (sprint 8.1, section 5.12). While no heartbeat has ever succeeded on
// this Shared it is the first contact, which may have to dial (TLS and AUTH included): connect_timeout, which
// Beat makes the deadline of the whole first contact. After a success, a heartbeat that follows a failed one,
// or runs while the breaker is open (it may have to dial again), waits max(background wait, connect_timeout):
// bounded by the background wait alone, a store that takes longer to connect than that would never be reached
// again. A heartbeat whose predecessor succeeded waits the background wait, max(1 s, 10 x timeout), so that a
// store that stops answering opens the breaker as fast as ever. Shared owns the deadline, so its expiry is a
// heartbeat failure: a log, a metric, the breaker open.
func (s *Shared) beatWait() time.Duration {
	switch {
	case !s.everBeat.Load() && s.o.ConnectTimeout > 0:
		return s.o.ConnectTimeout
	case s.beatLost.Load() || s.br.state() == breakerOpen:
		return max(s.background(), s.o.ConnectTimeout)
	}
	return s.background()
}

// Beat sends one heartbeat now: the generation, this instance's safe point and info, and the members' safe
// points (MinSafe). Run sends one every 5 s; the reconciler's pass sends one just before it.
//
// The first contact (no heartbeat has succeeded yet) is one attempt under one deadline, connect_timeout (sprint
// 8.1, section 5.13): the beat script and the reads that follow it (INFO memory, the members' settings). The
// beat's own expiry is a heartbeat failure. A beat that succeeded is a success whatever its reads do: a read
// that runs out of the deadline was not answered in time by a store that did answer the beat, so it is not
// counted as a failure of the store, and it is sent again with the next heartbeat.
func (s *Shared) Beat(ctx context.Context) error {
	sent := s.clock()
	wait := s.beatWait()
	reads := ctx // the context of the reads that follow the beat
	if !s.everBeat.Load() {
		var cancel context.CancelFunc
		reads, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	keys := []string{s.keys.gen(), s.keys.memSeen(), s.keys.memSafe(), s.keys.memInfo(), s.keys.memRole()}
	args := []string{s.clockArg(), s.o.Instance, strconv.FormatInt(s.safePoint().Unix(), 10), s.o.Info, strconv.FormatInt(s.o.Horizon.Milliseconds(), 10), s.roles}
	rep, err := s.call(ctx, wait, true, "heartbeat", "beat", func(ctx context.Context) (Reply, error) {
		return s.o.Conn.Run(ctx, s.scripts["beat"], keys, args)
	})
	if err != nil {
		if ctx.Err() == nil && storeFailure(err) {
			s.beatLost.Store(true)
		}
		return err
	}
	s.beatLost.Store(false)
	b, err := decodeBeat(rep)
	if err != nil {
		return err
	}
	s.everBeat.Store(true)
	// The server read its time somewhere within the call (a beat that had to dial reads it near the end): the
	// estimate takes the middle of the round trip, so the true skew lies within half the round trip of it. The
	// gauge shows the estimate. Each decision, the warning and the readiness, changes only when the whole
	// interval is on one side of its threshold; an interval that straddles it keeps the previous decision (on
	// first contact there is none: within). So a slow beat still decides when the skew is far from a threshold.
	received := s.clock()
	rtt := received.Sub(sent)
	skew := sent.Add(rtt / 2).Sub(b.server)
	s.skew.Store(int64(skew))
	lo, hi := skew.Abs()-rtt/2, skew.Abs()+rtt/2
	switch {
	case lo >= skewNotReady:
		s.skewFar.Store(true)
	case hi < skewNotReady:
		s.skewFar.Store(false)
	}
	s.mu.Lock()
	switch {
	case lo > skewWarning:
		s.skewOff = true
	case hi <= skewWarning:
		s.skewOff = false
	}
	warn := s.skewOff && received.Sub(s.skewWarned) >= time.Minute
	if warn {
		s.skewWarned = received
	}
	s.mu.Unlock()
	if warn {
		s.o.Logger.Warn("clock differs from the counter store", "skew_ms", skew.Milliseconds())
	}
	s.members.Store(int64(b.members))
	s.noteWorkers(b.workers)
	s.mu.Lock()
	s.minSafe, s.digests = b.minSafe, b.digests
	// A different generation, or one the store created while this instance already counted on counters it
	// holds, is a store that lost its data: what this instance knew loaded is not.
	changed := s.gen != "" && s.gen != b.generation || s.gen == "" && b.created && len(s.loaded) > 0
	s.gen = b.generation
	if changed {
		clear(s.loaded)
		clear(s.missing)
		clear(s.offered)
		clear(s.noState)
	}
	first := !s.contacted
	s.contacted = true
	readPolicy := !s.policyRead
	s.policyRead = true // claimed: a concurrent heartbeat does not read it too
	recheck := s.selfKnown && (!s.checked || b.digests > 1 || s.differing != "")
	s.checked = true
	s.mu.Unlock()
	if changed {
		s.changes.Add(1)
		if s.o.Observer != nil {
			s.o.Observer.StoreGeneration()
		}
		s.o.Logger.Warn("counter store restarted")
	}
	if first {
		s.o.Logger.Info("counter store ready", "topology", s.o.Topology, "tls", s.o.TLS, "members", b.members)
	}
	if readPolicy {
		s.checkEviction(reads)
	}
	if recheck {
		s.checkSettings(reads, b.digests)
	}
	return nil
}

// checkEviction reads the eviction policy once the store was reached, and warns when it may evict keys: counters
// that are evicted are counters that are lost (sprint 8.1, section 5.2). A read that the store did not answer
// (a timeout, a connection, an open breaker, the deadline of the first contact) is made again with the next
// heartbeat; any answer, an error reply included, ends it.
func (s *Shared) checkEviction(ctx context.Context) {
	// INFO memory, which the ACL of the guide grants; CONFIG GET it does not.
	r, err := s.doOp(ctx, "heartbeat", "INFO", "memory")
	if err != nil && (storeFailure(err) || ctx.Err() != nil) {
		s.mu.Lock()
		s.policyRead = false
		s.mu.Unlock()
		return
	}
	if err != nil || r.Kind != ReplyString {
		return // nothing is said when the store does not tell
	}
	for line := range strings.Lines(r.Str) {
		p, ok := strings.CutPrefix(strings.TrimSpace(line), "maxmemory_policy:")
		if ok && p != "noeviction" && len(p) <= 32 && !strings.ContainsFunc(p, func(c rune) bool { return c != '-' && c != '_' && (c < 'a' || c > 'z') }) {
			s.o.Logger.Warn("counter store may evict keys", "policy", p)
		}
	}
}

// checkSettings compares the installation settings the other members published with this instance's own
// (sprint 8.1, section 5.14). It warns, once for each difference set, with the names of the keys and the
// number of members that differ, never a value; the gauge is the number of keys. Only the keys both members
// publish are compared. It never refuses anything.
// A read that is not answered leaves things as they were: while the digests differ, every heartbeat reads again.
func (s *Shared) checkSettings(ctx context.Context, digests int) {
	var names []string
	differ := 0
	if digests > 1 {
		r, err := s.doOp(ctx, "heartbeat", "HGETALL", s.keys.memInfo())
		if err != nil || r.Kind != ReplyArray {
			return
		}
		set := map[string]struct{}{}
		for i := 0; i+1 < len(r.Array); i += 2 {
			if r.Array[i].Kind != ReplyString || r.Array[i+1].Kind != ReplyString || r.Array[i].Str == s.o.Instance {
				continue
			}
			other, err := decodeMemberInfo(r.Array[i+1].Str)
			if err != nil {
				continue // another layout: nothing to compare
			}
			// Only the keys both members publish are compared: a member of another minor version publishes a
			// different set, and a rolling upgrade must not warn for a key one side does not know (sprint 8.2, D-10).
			diff := false
			for k, v := range s.selfInfo.fingerprint {
				if ov, ok := other.fingerprint[k]; ok && ov != v {
					set[k], diff = struct{}{}, true
				}
			}
			if diff {
				differ++
			}
		}
		for k := range set {
			names = append(names, k)
		}
		slices.Sort(names)
	}
	s.mismatch.Store(int64(len(names)))
	sig := strings.Join(names, ",")
	s.mu.Lock()
	warn := sig != s.differing && len(names) > 0
	s.differing = sig
	s.mu.Unlock()
	if warn {
		s.o.Logger.Warn("installation settings differ", "keys", names, "members", differ)
	}
}

// Leave removes this instance from the members, at shutdown, after the ledger is flushed.
func (s *Shared) Leave(ctx context.Context) error {
	keys := []string{s.keys.gen(), s.keys.memSeen(), s.keys.memSafe(), s.keys.memInfo(), s.keys.memRole()}
	args := []string{s.clockArg(), s.o.Instance}
	rep, err := s.call(ctx, s.background(), true, "heartbeat", "leave", func(ctx context.Context) (Reply, error) {
		return s.o.Conn.Run(ctx, s.scripts["leave"], keys, args)
	})
	if err != nil {
		return err
	}
	return decodeLeave(rep)
}

// Ready is the check of a process that has the store without a Fallback (a worker alone): it fails at a clock
// skew of 60 s or more, as the Fallback's does.
func (s *Shared) Ready(context.Context) error {
	if s.skewFar.Load() {
		return errors.New("the clock differs from the counter store's by a minute or more")
	}
	return nil
}

// Stats returns the counters.
func (s *Shared) Stats() SharedStats {
	return SharedStats{
		Members:           int(s.members.Load()),
		ClockSkew:         time.Duration(s.skew.Load()),
		GenerationChanges: s.changes.Load(),
		Expired:           s.expired.Load(),
		Unreachable:       !s.br.allow(),
		ModeChanges:       s.modeChanges.Load(),
		SettingsMismatch:  int(s.mismatch.Load()),
	}
}

// Reserve takes the request's amounts against every limit, or nothing.
func (s *Shared) Reserve(ctx context.Context, r Request) (Reservation, *Refusal, error) {
	res, ref, _, err := s.reserve(ctx, r)
	if err != nil || ref != nil {
		return Reservation{}, ref, err
	}
	return res, nil, nil
}

// reserve is Reserve for a caller that wants more of the answer: what each period limit counted now (in the
// order of the period limits of the request), and, when the call failed after the request was sent, the
// reservation the store may hold although the answer was lost (its ID, limits and expiry, which is the latest
// the store can have set).
func (s *Shared) reserve(ctx context.Context, r Request) (Reservation, *Refusal, []amt, error) {
	if err := validate(r); err != nil {
		return Reservation{}, nil, nil, err
	}
	id := reservationID(r.ID, s.o.Instance, s.seq.Add(1))
	res := Reservation{ID: id, Amounts: r.Estimate}
	if len(r.Limits) == 0 {
		now := s.clock()
		res.At, res.Expires = now, now.Add(r.TTL)
		return res, nil, nil, nil
	}
	res.Limits = append([]Limit(nil), r.Limits...)
	tn := r.Limits[0].Tenant

	keys := make([]string, 0, 4+len(res.Limits))
	keys = append(keys, s.keys.gen(), s.keys.exp(), s.keys.state(tn), s.keys.record(tn, id))
	args := make([]string, 0, 8+limitFields*len(res.Limits))
	args = append(args, s.clockArg(), s.keys.entry(tn, id), r.ID, strconv.FormatInt(r.TTL.Milliseconds(), 10),
		strconv.FormatInt(r.Start.Unix(), 10), digest(res.Limits), strconv.FormatInt(r.Estimate.Tokens, 10),
		strconv.Itoa(len(res.Limits)))
	for _, l := range res.Limits {
		la, err := limitArgs(l, r.Estimate)
		if err != nil {
			return Reservation{}, nil, nil, err // nothing is sent: the limits cannot be verified
		}
		keys = append(keys, s.keys.limitKey(l))
		args = append(args, la...)
	}

	rep, err := s.run(ctx, "reserve", keys, args)
	if err != nil {
		// The store may have taken the reservation although the answer did not come back.
		res.At = s.clock()
		res.Expires = res.At.Add(r.TTL)
		return res, nil, nil, err
	}
	out, err := decodeReserve(rep, res.Limits)
	if err != nil {
		return Reservation{}, nil, nil, err
	}
	switch out.status {
	case statusDone:
		s.noteLoaded(res.Limits)
		res.At, res.Expires = out.at, out.expires
		return res, nil, out.counted, nil
	case statusRefused:
		l := res.Limits[out.first]
		s.offerExhausted(res.Limits, out)
		return Reservation{}, &Refusal{Limit: l, Remaining: out.remaining, RetryAfter: out.retry, Reset: out.reset, OverLimit: out.over}, nil, nil
	case statusNotLoaded:
		s.noteMissing(res.Limits, out.missing)
		return Reservation{}, nil, nil, ErrNotLoaded
	}
	return Reservation{}, nil, nil, errBeforeCut
}

// maxLoaded bounds the memory of the period counters known loaded, as maxMissing bounds the other: past it the
// memory is forgotten and the script, which is the authority, teaches it again.
const maxLoaded = 65536

// noteMissing remembers the period counters the store said were not loaded.
func (s *Shared) noteMissing(ls []Limit, idx []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) > maxMissing {
		clear(s.missing)
	}
	periods := 0
	for _, l := range ls {
		if isPeriod(l.Metric) {
			periods++
		}
	}
	for _, i := range idx {
		k := keyOf(ls[i])
		s.missing[k] = struct{}{}
		delete(s.loaded, k)
	}
	if len(idx) == periods && len(s.noState) < maxMissing {
		// Every period counter was named: the tenant has no state of this generation (or none of its counters).
		// The load that follows gives the tenant the cut it chooses without asking the store for one; when the
		// tenant has a state with a later cut after all, install answers so and the load reads again up to it.
		s.noState[ls[0].Tenant] = struct{}{}
	}
}

// markMissing remembers the period counters of ls as not loaded after a load for them failed, so that Missing
// returns them and the request goes on without those limits only (sprint 8.2, section 5.6 point 4).
func (s *Shared) markMissing(ls []Limit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) > maxMissing {
		clear(s.missing)
	}
	for _, l := range ls {
		if isPeriod(l.Metric) {
			k := keyOf(l)
			s.missing[k] = struct{}{}
			delete(s.loaded, k)
		}
	}
}

// noteLoaded remembers that the store holds the period counters of ls: a reservation was just counted in them.
func (s *Shared) noteLoaded(ls []Limit) {
	period := false
	for _, l := range ls {
		period = period || isPeriod(l.Metric)
	}
	if !period {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.loaded) > maxLoaded {
		clear(s.loaded)
	}
	for _, l := range ls {
		if isPeriod(l.Metric) {
			k := keyOf(l)
			delete(s.missing, k)
			s.loaded[k] = struct{}{}
		}
	}
}

// Settle replaces the reservation by actual and frees the slot.
func (s *Shared) Settle(ctx context.Context, res Reservation, actual Amounts) error {
	actual.Tokens = max(actual.Tokens, 0)
	return s.finish(ctx, "s", res, actual)
}

// Release returns everything the reservation took.
func (s *Shared) Release(ctx context.Context, res Reservation) error {
	return s.finish(ctx, "r", res, Amounts{})
}

// finish sends settle in mode "s" (settle) or "r" (release).
func (s *Shared) finish(ctx context.Context, mode string, res Reservation, actual Amounts) error {
	if len(res.Limits) == 0 {
		return nil
	}
	tn := res.Limits[0].Tenant
	keys := make([]string, 0, 4+len(res.Limits))
	keys = append(keys, s.keys.gen(), s.keys.exp(), s.keys.state(tn), s.keys.record(tn, res.ID))
	args := make([]string, 0, 6+settleFields*len(res.Limits))
	args = append(args, s.clockArg(), mode, s.keys.entry(tn, res.ID), digest(res.Limits), strconv.FormatInt(actual.Tokens, 10), strconv.Itoa(len(res.Limits)))
	for _, l := range res.Limits {
		sa, err := settleArgs(l, actual)
		if err != nil {
			// What was reserved was verified; an amount that cannot be written is settled as nothing, and the
			// ledger holds the truth.
			sa, _ = settleArgs(l, Amounts{})
		}
		keys = append(keys, s.keys.limitKey(l))
		args = append(args, sa...)
	}
	op := "settle"
	if mode == "r" {
		op = "release"
	}
	rep, err := s.runOp(ctx, s.o.Timeout, op, "settle", keys, args)
	if err != nil {
		return err
	}
	out, ok, err := decodeSettle(rep, res.Limits)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotOutstanding
	}
	if mode == "s" {
		s.testMarks(res.Limits, out.used)
	}
	return nil
}

// Missing returns the period limits the last Reserve or NeedsLoad said were not loaded; it does no I/O.
func (s *Shared) Missing(ls []Limit) []Limit {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Limit
	for _, l := range ls {
		if _, ok := s.missing[keyOf(l)]; ok && isPeriod(l.Metric) {
			out = append(out, l)
		}
	}
	return out
}

// Workers is the number of live workers the last heartbeat reported: the members whose roles have the worker
// role and that beat within three heartbeats, the caller included. Zero before the first heartbeat, and while
// the last heartbeat Run sent has failed.
func (s *Shared) Workers() int {
	if s.heartbeat.Load() == 2 {
		return 0
	}
	return int(s.workers.Load())
}

// normalizeRoles returns the letters of the roles in the order the store publishes them, "gw" for none.
func normalizeRoles(r string) (string, error) {
	if r == "" {
		return "gw", nil
	}
	var g, w bool
	for _, c := range r {
		switch c {
		case 'g':
			g = true
		case 'w':
			w = true
		default:
			return "", fmt.Errorf("limits: the roles of the shared store are g, w or gw, not %q", r)
		}
	}
	switch {
	case g && w:
		return "gw", nil
	case g:
		return "g", nil
	}
	return "w", nil
}

// noteWorkers records the workers the heartbeat counted and, on a gateway, writes the line at each change:
// once when none is running, once when one is seen again (sprint 8.2, section 5.6).
func (s *Shared) noteWorkers(n int) {
	s.workers.Store(int64(n))
	if !s.gatewayRole || s.worker {
		return
	}
	next := int32(1)
	if n == 0 {
		next = 2
	}
	prev := s.workerSeen.Swap(next)
	switch {
	case next == 2 && prev != 2:
		s.o.Logger.Warn("no worker is running", "workers", 0)
	case next == 1 && prev == 2:
		s.o.Logger.Info("worker seen", "workers", n)
	}
}

// Recheck asks the store again which of the period limits still need a load, ignoring this instance's memo
// of the counters it found missing: a worker may have installed them since.
func (s *Shared) Recheck(ctx context.Context, ls []Limit) ([]Limit, error) {
	s.mu.Lock()
	for _, l := range ls {
		delete(s.missing, keyOf(l))
	}
	s.mu.Unlock()
	return s.NeedsLoad(ctx, ls)
}

// forgetLoaded drops what this instance remembers of the counters of ls being loaded, so that the next
// NeedsLoad asks the store: a worker serving a request does not trust its own memory of what it installed, which
// the store may have lost (a state that expired) without the worker being told.
func (s *Shared) forgetLoaded(ls []Limit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range ls {
		delete(s.loaded, keyOf(l))
	}
}
