package limits_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/test/dbtest"
)

// orgWorld is an organization of two tenants with usage of today in their ledgers, the ledger of the counters of
// either owner, and the period limits the platform's ceilings on the organization make: the organization's requests
// and tokens of the day, level platform, owned by the organization.
type orgWorld struct {
	d       *dbtest.Database
	org     tenant.ID
	tenants [2]tenant.ID
	ledger  *limits.OwnerLedger
	ls      []limits.Limit
}

func newOrgWorld(t *testing.T, d *dbtest.Database, now time.Time, name string) *orgWorld {
	t.Helper()
	org := dbtest.NewOrganization(t, d)
	w := &orgWorld{d: d, org: tenant.ID(org)}
	w.tenants[0] = d.SeedOrganizationTenant(t, org, name+"-a")
	w.tenants[1] = d.SeedOrganizationTenant(t, org, name+"-b")
	d.SeedUsage(t, w.tenants[0],
		dbtest.UsageRow{StartedAt: now.Add(-3 * time.Hour), PrincipalID: saID(1), InputTokens: 100, OutputTokens: 20},
		dbtest.UsageRow{StartedAt: now.Add(-40 * time.Minute), PrincipalID: saID(1), InputTokens: 40})
	d.SeedUsage(t, w.tenants[1], dbtest.UsageRow{StartedAt: now.Add(-2 * time.Hour), PrincipalID: saID(2), InputTokens: 7})
	worker := d.Open(t, store.RoleWorker)
	w.ledger = &limits.OwnerLedger{Tenant: limits.NewLedger(worker), Organization: limits.NewOrganizationLedger(worker), Known: limits.OrganizationKnown(worker)}
	day := mustCal(t, "UTC").Of(limits.PerDay, now)
	for _, m := range []limits.Metric{limits.RequestsPerDay, limits.TokensPerDay} {
		w.ls = append(w.ls, limits.Limit{Tenant: w.org, Subject: limits.SubjectTenant, Metric: m, Max: 1_000_000,
			Level: limits.LevelPlatform, RuleID: "00000000-0000-4000-8000-000000000015", Period: day})
	}
	return w
}

// more adds a request of the second tenant to the ledger, at a time the next fold covers (between the cut and the next
// one: the counters take what the ledger holds behind the cut, and in front of it what they reserved themselves).
func (w *orgWorld) more(t *testing.T, at time.Time) {
	t.Helper()
	w.d.SeedUsage(t, w.tenants[1], dbtest.UsageRow{StartedAt: at, PrincipalID: saID(2), InputTokens: 3})
}

// sum is what the ledgers of the organization's tenants hold, summed, for the counter of l; and what the ledger of
// the tenant owner of the same identifier holds, which is nothing.
func (w *orgWorld) sum(t *testing.T, l limits.Limit) limits.Amount {
	t.Helper()
	rows, err := w.ledger.Usage(context.Background(), l.Tenant, l.Period.Start, l.Period.End, l.Period.End)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	return limits.Sum(l, rows)
}

// equal fails the test for a counter of the organization that is not loaded or differs from the sum of the ledgers.
func (w *orgWorld) equal(t *testing.T, st interface {
	Counted(context.Context, limits.Limit) (limits.Amount, bool, error)
}, when string) {
	t.Helper()
	for _, l := range w.ls {
		got, ok, err := st.Counted(context.Background(), l)
		if err != nil || !ok {
			t.Errorf("%s: the organization's counter %s: loaded %v, %v", when, l.Metric, ok, err)
			continue
		}
		want := w.sum(t, l)
		if want.N == 0 {
			t.Fatalf("%s: the ledgers of the organization's tenants hold nothing for %s: the test proves nothing", when, l.Metric)
		}
		if !sameAmount(got, want) {
			t.Errorf("%s: the organization's counter %s counts %s, the sum of its tenants' ledgers is %s", when, l.Metric, amountString(got), amountString(want))
		}
	}
}

// tenantIndexOnly is the store as a worker of v0.4.1 sees it: the index of owners to fold it reads is the index of
// tenants (P:pt) and nothing else.
type tenantIndexOnly struct {
	*limits.Shared
	conn limits.Scripter
	key  string
}

func (s tenantIndexOnly) PeriodTenants(ctx context.Context) ([]tenant.ID, error) {
	r, err := s.conn.Do(ctx, "ZRANGE", s.key, "0", "-1")
	if err != nil {
		return nil, err
	}
	var out []tenant.ID
	for _, m := range r.Array {
		if id, err := tenant.ParseID(m.Str); err == nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// oldWorker is a worker of v0.4.1 on the same store: its reconciler reads the ledger of the tenant whatever the
// identifier (store.WithTenant does not check that the tenant exists), it folds what the index of tenants lists, and
// its load server takes the requests of the load queue of v0.4 (P:lq). What it pops is recorded.
type oldWorker struct {
	rec    *limits.Reconciler
	mu     sync.Mutex
	popped []string
}

func (r *splitRig) addOldWorker(name string, ledger limits.Ledger) *oldWorker {
	r.t.Helper()
	sh, err := limits.NewShared(limits.SharedOptions{Conn: limitsadapter.Scripter(r.client()), Prefix: r.prefix(), Instance: name, Roles: "w",
		Logger: slog.New(slog.DiscardHandler), Horizon: testHorizon, Timeout: 5 * time.Second, Info: "1 test"})
	if err != nil {
		r.t.Fatalf("NewShared: %v", err)
	}
	limits.SetSharedClocks(sh, r.clk.now, r.clk.now)
	o := &oldWorker{}
	view := tenantIndexOnly{Shared: sh, conn: limitsadapter.Scripter(r.client()), key: r.prefix() + ":pt"}
	if o.rec, err = limits.NewReconciler(limits.ReconcilerOptions{Store: view, Ledger: ledger, Horizon: testHorizon, Interval: testInterval,
		Now: r.clk.now, Pending: func() (time.Time, bool) { return time.Time{}, false }}); err != nil {
		r.t.Fatal(err)
	}
	c := r.client()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			_, v, ok, err := c.BlockingPop(ctx, 200*time.Millisecond, r.prefix()+":lq")
			if err == nil && ok {
				o.mu.Lock()
				o.popped = append(o.popped, v)
				o.mu.Unlock()
			}
		}
	}()
	r.t.Cleanup(func() { cancel(); <-done })
	r.workers = append(r.workers, &splitWorker{name: name, sh: sh, done: done})
	return o
}

func (o *oldWorker) pops() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.popped...)
}

// TestOrganizationCountersOutOfReachOfOldWorkers is T-1580 at the level of the store: in a mixed fleet a gateway of
// v0.5 asks for the load of an organization's counters, and a worker of v0.4.1 runs beside a worker of v0.5. The
// worker of v0.4.1 never gets the request nor finds the organization among the owners it folds, so it never loads,
// folds or rebases the organization's counters from the tenant's ledger of the organization's identifier (which is
// empty): the counters stay the sum of the tenants' ledgers across loads, folds and rebases.
func TestOrganizationCountersOutOfReachOfOldWorkers(t *testing.T) {
	t.Parallel()
	r := newSplitRig(t)
	w := newOrgWorld(t, r.d, r.clk.now(), "mixed")
	current := r.addWorkerLedger("worker-v05", true, nil, w.ledger)
	old := r.addOldWorker("worker-v041", w.ledger.Tenant)
	r.beat()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var mu sync.Mutex
	var queues []string
	r.gwSpy.setBefore(func(script string, keys, _ []string) error {
		if script == "loadreq" {
			mu.Lock()
			queues = append(queues, keys[0])
			mu.Unlock()
		}
		return nil
	})
	if err := r.remote.Ensure(ctx, w.org, w.ls); err != nil {
		t.Fatalf("the load of the organization's counters through a worker: %v", err)
	}
	r.gwSpy.setBefore(nil)
	w.equal(t, r.gw, "after the load")
	mu.Lock()
	for _, q := range queues {
		if q == r.prefix()+":lq" {
			t.Errorf("the gateway put the load request of the organization on %s, the queue a worker of v0.4.1 serves", q)
		}
	}
	if len(queues) == 0 {
		t.Error("the gateway pushed no load request")
	}
	mu.Unlock()
	if got := old.pops(); len(got) != 0 {
		t.Errorf("the worker of v0.4.1 took %d load requests of the organization from the queue it reads: %v", len(got), got)
	}
	if owners, err := (tenantIndexOnly{conn: limitsadapter.Scripter(r.client()), key: r.prefix() + ":pt"}).PeriodTenants(ctx); err != nil {
		t.Fatal(err)
	} else {
		for _, o := range owners {
			if o == w.org {
				t.Error("the organization is in the index of owners a worker of v0.4.1 folds")
			}
		}
	}
	if owners, err := current.sh.PeriodTenants(ctx); err != nil {
		t.Fatal(err)
	} else if !containsID(owners, w.org) {
		t.Errorf("the worker of v0.5 does not fold the organization: owners %v", owners)
	}

	// Folds: the old worker first, then the current one, at every step; a request of a tenant lands in between.
	for range 3 {
		w.more(t, r.clk.now().Add(-12*time.Minute))
		r.clk.advance(6 * time.Minute)
		r.beat()
		old.rec.Tick(ctx)
		current.rec.Tick(ctx)
		w.equal(t, r.gw, "after a fold")
	}
	// The rebase, an hour after the load: the old worker's would replace the counters with nothing.
	r.clk.advance(61 * time.Minute)
	r.beat()
	old.rec.Tick(ctx)
	w.equal(t, r.gw, "after the old worker's pass an hour later")
	current.rec.Tick(ctx)
	w.equal(t, r.gw, "after the rebase")
}

func containsID(ids []tenant.ID, id tenant.ID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// TestOrganizationOwnerReconciler is T-1554 with the reconciler and the ledger of either owner, on Memory and on the
// shared store: a cold load of an organization's counters equals the sum of its tenants' ledgers, the fold and the
// rebase keep it equal as the ledgers grow, and a store that lost its data loads it again from the ledgers.
func TestOrganizationOwnerReconciler(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)

	t.Run("memory", func(t *testing.T) {
		t.Parallel()
		clk := newFakeNow(utc(2026, 11, 17, 12, 0, 0))
		w := newOrgWorld(t, d, clk.now(), "rec-mem")
		newRec := func() (limits.PeriodStore, *limits.Reconciler) {
			m, err := limits.NewMemory(limits.MemoryOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: clk.now})
			if err != nil {
				t.Fatal(err)
			}
			st := limits.Local(m)
			rec, err := limits.NewReconciler(limits.ReconcilerOptions{Store: st, Ledger: w.ledger, Horizon: testHorizon, Interval: testInterval,
				Now: clk.now, Pending: func() (time.Time, bool) { return time.Time{}, false }})
			if err != nil {
				t.Fatal(err)
			}
			return st, rec
		}
		st, rec := newRec()
		ownerReconcilerSteps(t, w, clk, st, rec, func() (limits.PeriodStore, *limits.Reconciler) { return newRec() })
	})

	t.Run("valkey", func(t *testing.T) {
		t.Parallel()
		r := newSplitRig(t)
		w := newOrgWorld(t, d, r.clk.now(), "rec-vk")
		wk := r.addWorkerLedger("worker", false, nil, w.ledger)
		r.beat()
		ownerReconcilerSteps(t, w, r.clk, wk.sh, wk.rec, func() (limits.PeriodStore, *limits.Reconciler) {
			r.srv.Wipe(t)
			return wk.sh, wk.rec
		})
	})
}

// ownerReconcilerSteps runs the steps of TestOrganizationOwnerReconciler on one store; lose returns the store after
// the loss of its data, with its reconciler.
func ownerReconcilerSteps(t *testing.T, w *orgWorld, clk *fakeNow, st limits.PeriodStore, rec *limits.Reconciler, lose func() (limits.PeriodStore, *limits.Reconciler)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := rec.Ensure(ctx, w.org, w.ls); err != nil {
		t.Fatalf("cold load: %v", err)
	}
	w.equal(t, st, "after the cold load")
	for range 3 {
		w.more(t, clk.now().Add(-12*time.Minute))
		clk.advance(6 * time.Minute)
		rec.Tick(ctx)
	}
	w.equal(t, st, "after the folds")
	w.more(t, clk.now().Add(-12*time.Minute))
	clk.advance(61 * time.Minute)
	rec.Tick(ctx)
	w.equal(t, st, "after the rebase")

	st, rec = lose()
	if missing, err := st.NeedsLoad(ctx, w.ls); err != nil || len(missing) != len(w.ls) {
		// The shared store learns of the loss from a reservation that finds no counter.
		_, _, rerr := st.Reserve(ctx, limits.Request{ID: "after-loss", Limits: w.ls, Start: clk.now(), TTL: time.Minute})
		if !errors.Is(rerr, limits.ErrNotLoaded) {
			t.Fatalf("a reservation on a store that lost its data: %v, want ErrNotLoaded", rerr)
		}
	}
	if err := rec.Ensure(ctx, w.org, w.ls); err != nil {
		t.Fatalf("the load after the loss: %v", err)
	}
	w.equal(t, st, "after the loss of the store's data")
}
