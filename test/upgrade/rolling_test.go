//go:build upgrade

package upgrade

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
	"github.com/pandokos/pandokos/test/traffic"
)

// balancer is the load balancer of the rolling tests (section 5.9): each second it asks /readyz of every
// gateway, and the traffic goes to one of those that answered 200, in turn.
type balancer struct {
	mu    sync.Mutex
	ready []string
	next  int
	stop  chan struct{}
	done  chan struct{}
	pool  func() []*instance.Process
}

func newBalancer(pool func() []*instance.Process) *balancer {
	b := &balancer{pool: pool, stop: make(chan struct{}), done: make(chan struct{})}
	b.poll()
	go func() {
		defer close(b.done)
		for {
			select {
			case <-b.stop:
				return
			case <-time.After(time.Second):
				b.poll()
			}
		}
	}()
	return b
}

func (b *balancer) poll() {
	var ready []string
	for _, p := range b.pool() {
		resp, err := http.Get("http://" + p.Inference + "/readyz")
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				ready = append(ready, p.Inference)
			}
			resp.Body.Close()
		}
	}
	b.mu.Lock()
	b.ready = ready
	b.mu.Unlock()
}

// url is where the next call goes; with none ready, an address that refuses.
func (b *balancer) url() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.ready) == 0 {
		return "http://127.0.0.1:1"
	}
	b.next++
	return "http://" + b.ready[b.next%len(b.ready)]
}

func (b *balancer) close() { close(b.stop); <-b.done }

// replace starts a process with the roles of the new binary, waits for it to be ready, and stops the old one.
func replace(t *testing.T, w *topology.World, newer instance.Binary, old *instance.Process, roles string, env ...string) *instance.Process {
	t.Helper()
	fresh := w.StartBin(newer, roles, env...)
	if code := w.Stop(old); code != 0 {
		t.Errorf("the old %s process exited %d", roles, code)
	}
	return fresh
}

// TestRollingUpgradeWithTraffic is T-1263 (section 5.9): two gateways, an admin and a worker under traffic with
// streams that last seconds; the newer binary's "migrate --rolling-only" runs while the old processes serve,
// then each process is replaced. Every call is complete or a quota refusal, a quota admits exactly its value
// across the upgrade, the old processes logged the schema ahead (when they know the mechanism), the counters
// equal the ledger, and one gateway rolled back serves. The test is the load balancer: it sends only to a
// gateway whose /readyz answers 200, checked every second.
func TestRollingUpgradeWithTraffic(t *testing.T) {
	for _, p := range pairs(t) {
		t.Run(p.name, func(t *testing.T) {
			// The quota is one of requests per day: a zone in which it is mid-day keeps the start of the day, and
			// a fresh counter, out of the test whatever the hour at which it runs (zoneNoMidnight).
			zone := zoneNoMidnight(time.Now())
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			env := append([]string{"PANDOKOS_SHUTDOWN_READINESS_DELAY=3s", "PANDOKOS_SHUTDOWN_DRAIN_TIMEOUT=25s", "PANDOKOS_LIMITS_TIME_ZONE=" + zone}, jobEnv...)
			w := topology.NewMigratedBy(t, p.old(t))
			w.Zone = loc
			oldAdmin := w.Start("admin", env...)
			w.Catalogue()
			oldWorker := w.Start("worker", env...)
			oldGws := []*instance.Process{w.Start("gateway", env...), w.Start("gateway", env...)}
			newer := p.new(t)

			const quota = 150
			qt, free := w.AddTenant("roll-quota"), w.AddTenant("roll-free")
			w.SetLimit(qt, "requests_per_day", quota)
			w.SetLimit(free, "requests_per_minute", 100000)

			lb := newBalancer(func() []*instance.Process { return w.Gateways() })
			tr := traffic.NewTraffic(lb.url)
			tr.Start(
				traffic.Client{Tenant: "quota", Key: qt.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 2, Think: 100 * time.Millisecond},
				traffic.Client{Tenant: "free", Key: free.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 2, Think: 50 * time.Millisecond},
			)
			time.Sleep(10 * time.Second)

			code, out, errs := newer.WithCanaries(w.Inst.Canaries).Run(t, w.Inst.Env, "migrate", "--rolling-only")
			if code != 0 {
				t.Fatalf("migrate --rolling-only under traffic: exit %d\n%s%s", code, out, errs)
			}
			time.Sleep(3 * time.Second)

			var fresh []*instance.Process
			fresh = append(fresh, replace(t, w, newer, oldAdmin, "admin", env...))
			fresh = append(fresh, replace(t, w, newer, oldWorker, "worker", env...))
			var newGws []*instance.Process
			for _, g := range oldGws {
				newGws = append(newGws, replace(t, w, newer, g, "gateway", env...))
			}
			time.Sleep(10 * time.Second)

			// One gateway rolled back serves.
			back := replace(t, w, p.old(t), newGws[0], "gateway", env...)
			testutil.Eventually(t, 30*time.Second, "the gateway rolled back to serve", func() bool {
				st, whole, err := call("http://"+back.Inference, free.Key, fakeprovider.ModelBasic, false)
				return err == nil && st == http.StatusOK && whole
			})

			lb.close()
			outcomes := tr.Stop()
			if len(outcomes) < 50 {
				t.Fatalf("only %d calls were made", len(outcomes))
			}
			okQuota := 0
			for _, o := range outcomes {
				switch o.Class {
				case traffic.Complete:
					if o.Tenant == "quota" {
						okQuota++
					}
				case traffic.Quota:
				default:
					t.Errorf("a %s call of %s: class %s status %d error %q: complete or a quota refusal expected", o.Kind, o.Tenant, o.Class, o.Status, o.Error)
				}
			}
			if okQuota != quota {
				t.Errorf("the quota of %d admitted %d calls across the upgrade", quota, okQuota)
			}
			if p.name == "synthetic" {
				for name, proc := range map[string]*instance.Process{"admin": oldAdmin, "worker": oldWorker, "gateway": oldGws[0]} {
					if !strings.Contains(proc.Stdout.String(), `"msg":"schema ahead of this binary"`) {
						t.Errorf("the old %s process did not log that the schema is ahead of it", name)
					}
				}
			}
			_ = fresh
			testutil.Eventually(t, 5*time.Minute, "the counters to equal the ledger", func() bool { return topology.CountersEqualLedger(t, w, qt, quota) })
		})
	}
}

// TestIncompatibleNextIsRefused is T-1264: "migrate --rolling-only" with the build whose migration declares no
// compatibility exits 3 and changes nothing, the old instances stay ready; a plain "migrate" applies it, and the
// old instances turn not ready with the message of today (the schema changed under them).
func TestIncompatibleNextIsRefused(t *testing.T) {
	w := topology.New(t)
	w.Start("admin")
	w.Catalogue()
	w.Start("worker")
	gw := w.Start("gateway")
	bad := instance.NextIncompatible(t).WithCanaries(w.Inst.Canaries)
	rows := func() int {
		var n int
		if err := w.DB.Super(t).QueryRow(t.Context(), `SELECT count(*) FROM pandokos.schema_migration`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()

	code, out, errs := bad.Run(t, w.Inst.Env, "migrate", "--rolling-only")
	if code != 3 {
		t.Fatalf("--rolling-only with an incompatible migration: exit %d, want 3\n%s%s", code, out, errs)
	}
	if !strings.Contains(out+errs, "migration refused") {
		t.Errorf("no line migration refused:\n%s%s", out, errs)
	}
	if got := rows(); got != before {
		t.Errorf("the ledger has %d rows after the refusal, want %d", got, before)
	}
	time.Sleep(2 * time.Second)
	for _, addr := range []string{gw.Inference, gw.Health} {
		if !ready(addr) {
			t.Errorf("%s is not ready after a refused migration", addr)
		}
	}

	if code, out, errs := bad.Run(t, w.Inst.Env, "migrate"); code != 0 {
		t.Fatalf("a plain migrate: exit %d\n%s%s", code, out, errs)
	}
	testutil.Eventually(t, 30*time.Second, "the old gateway to turn not ready", func() bool { return !ready(gw.Inference) })
	testutil.Eventually(t, 10*time.Second, "the message of today in the log", func() bool {
		return strings.Contains(gw.Stdout.String(), "the schema changed")
	})
}

// TestModuleNextIsApplied is part D of sprint 14.3 on the module's build: the migration of "make next-binary NEXT=module" is in
// the gateway's directory, and the binary that does not know it takes it by its header as it takes the kernel's:
// "migrate --rolling-only" applies it as row 21 of the one ledger, the old instances stay ready and log that the
// schema is ahead of them.
func TestModuleNextIsApplied(t *testing.T) {
	w := topology.New(t)
	w.Start("admin")
	w.Catalogue()
	w.Start("worker")
	gw := w.Start("gateway")
	next := instance.NextModule(t).WithCanaries(w.Inst.Canaries)
	tree := len(treeMigrations(t))
	ledgerRows := func() (n int, newest string) {
		if err := w.DB.Super(t).QueryRow(t.Context(), `SELECT count(*), coalesce((SELECT version::text || '_' || name FROM pandokos.schema_migration ORDER BY version DESC LIMIT 1), '') FROM pandokos.schema_migration`).Scan(&n, &newest); err != nil {
			t.Fatal(err)
		}
		return n, newest
	}
	before, _ := ledgerRows()
	if before != tree {
		t.Fatalf("the ledger has %d rows before the migration, the tree has %d migrations", before, tree)
	}

	code, out, errs := next.Run(t, w.Inst.Env, "migrate", "--rolling-only")
	if code != 0 {
		t.Fatalf("migrate --rolling-only with the module's migration: exit %d\n%s%s", code, out, errs)
	}
	if n, newest := ledgerRows(); n != tree+1 || newest != fmt.Sprintf("%d_next_probe", tree+1) {
		t.Errorf("after the migration the ledger has %d rows, the newest %q; want %d rows, the newest %d_next_probe", n, newest, tree+1, tree+1)
	}
	time.Sleep(2 * time.Second)
	for _, addr := range []string{gw.Inference, gw.Health} {
		if !ready(addr) {
			t.Errorf("%s is not ready after the module's migration", addr)
		}
	}
	testutil.Eventually(t, 30*time.Second, "the old gateway to log that the schema is ahead of it", func() bool {
		return strings.Contains(gw.Stdout.String(), `"msg":"schema ahead of this binary"`)
	})
}

func ready(addr string) bool {
	resp, err := http.Get("http://" + addr + "/readyz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
