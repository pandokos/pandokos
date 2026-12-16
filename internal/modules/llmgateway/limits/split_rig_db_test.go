package limits_test

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

// The rig of the tests of the load through the worker (sprint 8.2, section 5.6): one gateway store with a Remote,
// and any number of worker stores, each with a Reconciler and a LoadServer, on one Valkey prefix and one database
// ledger, with one clock that the test moves.

type countingEnsurer struct {
	inner limits.Ensurer
	n     atomic.Int64
	block chan struct{} // when not nil a call waits for it, or for its context
}

func (c *countingEnsurer) Ensure(ctx context.Context, t tenant.ID, ls []limits.Limit) error {
	c.n.Add(1)
	if c.block != nil {
		select {
		case <-c.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return c.inner.Ensure(ctx, t, ls)
}

type splitWorker struct {
	name    string
	sh      *limits.Shared
	spy     *spyConn
	rec     *limits.Reconciler
	ensurer *countingEnsurer
	logs    *safeBuf
	cancel  context.CancelFunc
	done    chan struct{}
}

type splitRig struct {
	t       *testing.T
	srv     *valkeytest.Server
	clk     *fakeNow
	d       *dbtest.Database
	watched *watchedLedger
	gw      *limits.Shared
	gwSpy   *spyConn
	gwLogs  *safeBuf
	remote  *limits.Remote
	workers []*splitWorker
}

func newSplitRig(t *testing.T) *splitRig {
	t.Helper()
	d := dbtest.NewMigrated(t)
	r := &splitRig{t: t, srv: valkeytest.New(t), clk: newFakeNow(utc(2026, 11, 17, 12, 0, 0)), d: d}
	r.watched = &watchedLedger{inner: limits.NewLedger(d.Open(t, store.RoleWorker))}
	c := r.client()
	r.gwSpy = &spyConn{inner: limitsadapter.Scripter(c)}
	r.gwLogs = &safeBuf{}
	var err error
	r.gw, err = limits.NewShared(limits.SharedOptions{Conn: r.gwSpy, Prefix: r.prefix(), Instance: "gateway-1", Roles: "g",
		Logger: debugLogger(r.gwLogs), Horizon: testHorizon, Timeout: 5 * time.Second, Info: "1 test"})
	if err != nil {
		t.Fatalf("NewShared: %v", err)
	}
	limits.SetSharedClocks(r.gw, r.clk.now, r.clk.now)
	r.remote, err = limits.NewRemote(limits.RemoteOptions{Store: r.gw, Logger: debugLogger(r.gwLogs)})
	if err != nil {
		t.Fatalf("NewRemote: %v", err)
	}
	return r
}

func debugLogger(w *safeBuf) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func (r *splitRig) prefix() string { return r.srv.Prefix() + ":1" }

func (r *splitRig) client() *valkey.Client {
	r.t.Helper()
	c, err := valkey.New(r.srv.Options())
	if err != nil {
		r.t.Fatalf("a client of the test Valkey: %v", err)
	}
	r.t.Cleanup(c.Close)
	return c
}

// addWorker adds a worker store; with serve it runs a LoadServer too. block, when not nil, makes the worker's
// load wait for it (a worker that took a request and does not finish).
func (r *splitRig) addWorker(name string, serve bool, block chan struct{}) *splitWorker {
	r.t.Helper()
	return r.addWorkerLedger(name, serve, block, r.watched)
}

// addWorkerLedger is addWorker with the ledger the worker's reconciler reads.
func (r *splitRig) addWorkerLedger(name string, serve bool, block chan struct{}, ledger limits.Ledger) *splitWorker {
	r.t.Helper()
	w := &splitWorker{name: name, logs: &safeBuf{}, done: make(chan struct{})}
	w.spy = &spyConn{inner: limitsadapter.Scripter(r.client())}
	var err error
	w.sh, err = limits.NewShared(limits.SharedOptions{Conn: w.spy, Prefix: r.prefix(), Instance: name, Roles: "w",
		Logger: debugLogger(w.logs), Horizon: testHorizon, Timeout: 5 * time.Second, Info: "1 test"})
	if err != nil {
		r.t.Fatalf("NewShared: %v", err)
	}
	limits.SetSharedClocks(w.sh, r.clk.now, r.clk.now)
	w.rec, err = limits.NewReconciler(limits.ReconcilerOptions{Store: w.sh, Ledger: ledger, Horizon: testHorizon, Interval: testInterval,
		Logger: debugLogger(w.logs), Now: r.clk.now, Pending: func() (time.Time, bool) { return time.Time{}, false }})
	if err != nil {
		r.t.Fatal(err)
	}
	w.ensurer = &countingEnsurer{inner: w.rec, block: block}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	if serve {
		popper, ok := limitsadapter.Scripter(r.client()).(limits.BlockingPopper)
		if !ok {
			r.t.Fatal("the adapter of the counter store is not a BlockingPopper")
		}
		ls, err := limits.NewLoadServer(limits.LoadServerOptions{Store: w.sh, Queue: popper, Reconciler: w.ensurer, Logger: debugLogger(w.logs), Now: r.clk.now})
		if err != nil {
			r.t.Fatalf("NewLoadServer: %v", err)
		}
		go func() { defer close(w.done); ls.Run(ctx) }()
	} else {
		close(w.done)
	}
	r.t.Cleanup(func() {
		cancel()
		select {
		case <-w.done:
		case <-time.After(10 * time.Second):
			r.t.Errorf("the load server of %s did not stop", name)
		}
	})
	r.workers = append(r.workers, w)
	return w
}

// beat sends a heartbeat for every store: the workers first, so that the gateway sees them.
func (r *splitRig) beat() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, w := range r.workers {
		if err := w.sh.Beat(ctx); err != nil {
			r.t.Fatalf("heartbeat of %s: %v", w.name, err)
		}
	}
	if err := r.gw.Beat(ctx); err != nil {
		r.t.Fatalf("heartbeat of the gateway: %v", err)
	}
}

// tenantWithUsage seeds a tenant with usage records of today and returns it with the period limits a request of
// its key meets: the tenant's requests and tokens of the day and the key's tokens of the day.
func (r *splitRig) tenantWithUsage(name string) (tenant.ID, []limits.Limit) {
	r.t.Helper()
	tn := r.d.SeedTenant(r.t, name)
	key := dbtest.NewKeyID(r.t)
	rows := []dbtest.UsageRow{
		{StartedAt: r.clk.now().Add(-3 * time.Hour), PrincipalID: saID(1), KeyID: key, InputTokens: 100, OutputTokens: 20},
		{StartedAt: r.clk.now().Add(-90 * time.Minute), PrincipalID: saID(1), KeyID: key, InputTokens: 40},
		{StartedAt: r.clk.now().Add(-30 * time.Minute), PrincipalID: saID(2), KeyID: dbtest.NewKeyID(r.t), InputTokens: 7},
	}
	r.d.SeedUsage(r.t, tn, rows...)
	return tn, r.limitsOf(tn, key)
}

func (r *splitRig) day() limits.Period { return mustCal(r.t, "UTC").Of(limits.PerDay, r.clk.now()) }

func (r *splitRig) limitsOf(tn tenant.ID, key string) []limits.Limit {
	day := r.day()
	mk := func(kind limits.SubjectKind, id string, m limits.Metric, max int64) limits.Limit {
		return limits.Limit{Tenant: tn, Subject: kind, ID: id, Metric: m, Max: max, Level: limits.LevelTenant, RuleID: "00000000-0000-4000-8000-000000000001", Period: day}
	}
	return []limits.Limit{
		mk(limits.SubjectTenant, "", limits.RequestsPerDay, 1000),
		mk(limits.SubjectTenant, "", limits.TokensPerDay, 100_000),
		mk(limits.SubjectKey, key, limits.TokensPerDay, 50_000),
	}
}

// ledgerSum is what the ledger holds for the counter of l.
func (r *splitRig) ledgerSum(l limits.Limit) limits.Amount {
	r.t.Helper()
	rows, err := r.watched.inner.Usage(context.Background(), l.Tenant, l.Period.Start, l.Period.End, l.Period.End)
	if err != nil {
		r.t.Fatalf("ledger: %v", err)
	}
	return limits.Sum(l, rows)
}

// countersEqualLedger fails the test for a counter of ls that is not loaded or differs from limits.Sum.
func (r *splitRig) countersEqualLedger(ls []limits.Limit, when string) {
	r.t.Helper()
	for _, l := range ls {
		got, ok, err := r.gw.Counted(context.Background(), l)
		if err != nil || !ok {
			r.t.Errorf("%s: counter %s/%s: loaded %v, %v", when, l.Subject, l.Metric, ok, err)
			continue
		}
		if want := r.ledgerSum(l); !sameAmount(got, want) {
			r.t.Errorf("%s: counter %s/%s counts %s, limits.Sum over the ledger is %s", when, l.Subject, l.Metric, amountString(got), amountString(want))
		}
	}
}

// push puts a raw request on the load queue, as the loadreq script does.
func (r *splitRig) push(raw string) limits.Reply {
	r.t.Helper()
	body, ok := limits.ScriptSource("loadreq")
	if !ok {
		r.t.Fatal("the script loadreq is not embedded")
	}
	rep, err := limitsadapter.Scripter(r.client()).Run(context.Background(), limits.Script{Name: "loadreq", Body: body},
		[]string{r.prefix() + ":lq"}, []string{raw, "1024", "60000"})
	if err != nil {
		r.t.Fatalf("loadreq: %v", err)
	}
	return rep
}

func (r *splitRig) queueLen() int {
	r.t.Helper()
	rep, err := limitsadapter.Scripter(r.client()).Do(context.Background(), "LLEN", r.prefix()+":lq")
	if err != nil {
		r.t.Fatalf("LLEN: %v", err)
	}
	return int(rep.Int)
}

// requestFor writes the wire form of a load request for the tenant's counters of today.
func (r *splitRig) requestFor(tn tenant.ID, deadline time.Time, ls []limits.Limit) string {
	var cs []string
	for _, l := range ls {
		code := map[limits.Metric]string{limits.RequestsPerDay: "rd", limits.TokensPerDay: "td"}[l.Metric]
		kind := map[limits.SubjectKind]string{limits.SubjectTenant: "t", limits.SubjectKey: "k", limits.SubjectServiceAccount: "s"}[l.Subject]
		cs = append(cs, fmt.Sprintf(`{"k":"%s|%s|||%s||%d","e":%d}`, kind, l.ID, code, l.Period.Start.Unix(), l.Period.End.Unix()))
	}
	return fmt.Sprintf(`{"v":1,"t":"%s","d":%d,"c":[%s]}`, tn, deadline.UnixMilli(), strings.Join(cs, ","))
}

// ensureAll runs Remote.Ensure for every tenant at once and returns the errors.
func (r *splitRig) ensureAll(tns []tenant.ID, lss [][]limits.Limit) []error {
	errs := make([]error, len(tns))
	var wg sync.WaitGroup
	for i := range tns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			errs[i] = r.remote.Ensure(ctx, tns[i], lss[i])
		}()
	}
	wg.Wait()
	return errs
}

var _ = strconv.Itoa
