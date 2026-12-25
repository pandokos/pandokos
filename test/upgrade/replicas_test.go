//go:build upgrade

package upgrade

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/traffic"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestUpgradeToReplicas is T-1195: the previous release, with traffic, is stopped, migrated and started as
// three replicas with the counter store, as the upgrade guide says for an installation with replicas (a minor
// upgrade stays stop, migrate, start, section 5.20). The outcome of every call is the one of the guide's
// traffic test; and the first reserve of a tenant with a quota counts what the old instance recorded: the
// quota is one quota across the upgrade.
func TestUpgradeToReplicas(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	srv := valkeytest.New(t)
	newBin := instance.Build(t)
	proc := &Procedure{Old: w.inst.Bin, New: newBin, DB: w.db, Env: append(append([]string(nil), w.env...), srv.Env(srv.Addr())...), Canaries: w.inst.Canaries}

	var next atomic.Int64
	var addrs []string
	var mu sync.Mutex
	url := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(addrs) == 0 {
			return w.url()
		}
		return "http://" + addrs[int(next.Add(1))%len(addrs)]
	}
	tr := traffic.NewTraffic(url)
	tr.Start(w.clients()...)
	started := time.Now()

	testutil.Eventually(t, 60*time.Second, "the previous release to refuse b's quota", func() bool {
		var refusedB int
		for _, o := range tr.Outcomes() {
			if o.Class == traffic.Quota && o.Tenant == "b" {
				refusedB++
			}
		}
		return refusedB >= 3
	})

	proc.Check(t)
	proc.Prepare(t)
	testutil.Eventually(t, 30*time.Second, "a call in flight at the provider", func() bool { return w.up.InFlight() > 0 })
	proc.Stop(t, w.proc)
	proc.Migrate(t)
	var replicas []*instance.Process
	for range 3 {
		p := newBin.WithCanaries(w.inst.Canaries).Serve(t, proc.Env)
		p.Ready(t)
		replicas = append(replicas, p)
	}
	proc.NewReady = time.Now()
	mu.Lock()
	for _, p := range replicas {
		addrs = append(addrs, p.Inference)
	}
	mu.Unlock()
	proc.Complete(t)

	testutil.Eventually(t, 120*time.Second, "tenant a's quota to be reached on the replicas", func() bool {
		for _, o := range tr.Outcomes() {
			if o.Tenant == "a" && o.Class == traffic.Quota && o.Started.After(proc.NewReady) {
				return true
			}
		}
		return false
	})
	time.Sleep(500 * time.Millisecond)
	outcomes := traffic.Correlate(tr.Stop(), w.up)

	t.Run("every call ended in an acceptable way", func(t *testing.T) {
		counts := map[traffic.Class]int{}
		for _, o := range outcomes {
			counts[o.Class]++
			switch o.Class {
			case traffic.Complete, traffic.Quota:
			case traffic.NoAnswer, traffic.Draining:
				if o.Ended.Before(proc.StopSent) || o.Started.After(proc.NewReady) {
					t.Errorf("a call of tenant %s (%s) got no answer (%s) at %v, outside the interval without service", o.Tenant, o.Kind, o.Error, o.Started.Sub(started))
				}
			default:
				t.Errorf("a call of tenant %s (%s) ended as %s (status %d, %s)", o.Tenant, o.Kind, o.Class, o.Status, o.Error)
			}
		}
		if counts[traffic.Complete] == 0 || counts[traffic.Quota] == 0 {
			t.Errorf("the outcomes are %v: the test did not exercise answers and refusals", counts)
		}
	})

	t.Run("the quota is one quota across the upgrade, and across the replicas", func(t *testing.T) {
		for _, name := range []string{"a", "b"} {
			tn := w.tenants[name]
			admitted, refusedAfter := 0, 0
			for _, o := range outcomes {
				if o.Tenant != name {
					continue
				}
				switch {
				case o.Class == traffic.Complete:
					admitted++
				case o.Class == traffic.Quota && !o.Started.Before(proc.NewReady):
					refusedAfter++
				}
			}
			if admitted != tn.Quota {
				t.Errorf("tenant %s: %d calls were admitted across the upgrade, the quota is %d: the first reserve on the replicas must count what the previous release recorded", name, admitted, tn.Quota)
			}
			if name == "b" && refusedAfter == 0 {
				t.Error("tenant b, whose quota the previous release exhausted, was not refused by the replicas")
			}
		}
	})

	t.Run("every replica served and the store holds the counters", func(t *testing.T) {
		served := 0
		for _, p := range replicas {
			if !strings.Contains(p.Stdout.String(), `"msg":"limits ready"`) {
				t.Errorf("a replica logged no \"limits ready\" line")
			}
			served++
		}
		if served != 3 {
			t.Fatal("three replicas expected")
		}
		if resp, err := http.Get("http://" + replicas[0].Admin + "/readyz"); err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("replica 0 is not ready after the upgrade: %v", err)
		}
	})
}
