package topology

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestNoWorkerRunning is T-1246 (section 5.6, "No worker running"): with the worker stopped a loaded tenant's
// quota stays exact; a tenant with a quota whose counters are not loaded gets 503 in under 200 ms once the
// gauge of workers is 0 (refuse) or an unverified record (allow); a tenant with rate limits only is served; with
// the worker back it loads, and after the reconciliation the counters equal the ledger.
func TestNoWorkerRunning(t *testing.T) {
	t.Parallel()
	for _, policy := range []string{"refuse", "allow"} {
		t.Run(policy, func(t *testing.T) {
			t.Parallel()
			path, token := tokenFile(t, policy)
			env := []string{"PANDOKOS_LIMITS_ON_STORE_FAILURE=" + policy, tokenEnv(path), "PANDOKOS_LIMITS_RECONCILE_INTERVAL=10s"}
			w := New(t)
			w.Start("admin", env...)
			w.Catalogue()
			wk := w.Start("worker", env...)
			gw := w.Start("gateway", env...)

			loaded, unloaded, rate := w.AddTenant("loaded"), w.AddTenant("unloaded"), w.AddTenant("rate")
			w.SetLimit(loaded, "requests_per_day", 10)
			w.SetLimit(unloaded, "requests_per_day", 10)
			w.SetLimit(rate, "requests_per_minute", 1000)
			for i := range 4 {
				if r := mustDo(t, gw, loaded, fakeprovider.ModelBasic); r.Status != http.StatusOK {
					t.Fatalf("call %d of the loaded tenant: %d %s", i, r.Status, r.Body)
				}
			}
			w.Stop(wk)

			t.Run("a loaded tenant's quota stays exact", func(t *testing.T) {
				ok := 4
				for range 12 {
					if mustDo(t, gw, loaded, fakeprovider.ModelBasic).Status == http.StatusOK {
						ok++
					}
				}
				if ok != 10 {
					t.Errorf("%d requests admitted against a quota of 10 with no worker running", ok)
				}
			})

			// Before the gauge reads 0 the gateway only has to answer within 6 s.
			start := time.Now()
			first := mustDo(t, gw, unloaded, fakeprovider.ModelBasic)
			if time.Since(start) > 6*time.Second+time.Second {
				t.Errorf("the first call without a worker took %v, want under 6 s", time.Since(start))
			}
			if policy == "refuse" && first.Status != http.StatusServiceUnavailable {
				t.Errorf("the first call of an unloaded tenant without a worker: %d, want 503", first.Status)
			}
			testutil.Eventually(t, 40*time.Second, "the gauge of workers to read 0", func() bool {
				v, ok := gauge(metrics(t, gw, token), "pandokos_limits_workers")
				return ok && v == 0
			})

			t.Run("an unloaded tenant", func(t *testing.T) {
				r := mustDo(t, gw, unloaded, fakeprovider.ModelBasic)
				switch policy {
				case "refuse":
					if r.Status != http.StatusServiceUnavailable {
						t.Errorf("status %d, want 503: %s", r.Status, r.Body)
					}
					if r.Took > 200*time.Millisecond {
						t.Errorf("the 503 took %v, want under 200 ms once the gauge reads 0", r.Took)
					}
				case "allow":
					if r.Status != http.StatusOK {
						t.Errorf("status %d, want 200 (admitted without the period limits): %s", r.Status, r.Body)
					}
					testutil.Eventually(t, 30*time.Second, "an unverified record", func() bool {
						out := w.CLI(unloaded.Admin, "usage", "list", "--tenant", unloaded.ID, "--limit-state", "unverified", "-o", "json")
						return strings.Contains(out, "unverified")
					})
				}
			})

			t.Run("a tenant with rate limits only is served", func(t *testing.T) {
				if r := mustDo(t, gw, rate, fakeprovider.ModelBasic); r.Status != http.StatusOK {
					t.Errorf("status %d: %s", r.Status, r.Body)
				}
			})

			t.Run("the worker is back", func(t *testing.T) {
				w.Start("worker", env...)
				testutil.Eventually(t, 30*time.Second, "a request of the unloaded tenant to be admitted and counted", func() bool {
					return mustDo(t, gw, unloaded, fakeprovider.ModelBasic).Status == http.StatusOK
				})
				if policy == "refuse" {
					// The ledger holds the records of the requests that were served.
					testutil.Eventually(t, 30*time.Second, "the ledger", func() bool { return w.Requests(unloaded) > 0 })
				}
				testutil.Eventually(t, 5*time.Minute, "the counters to equal the ledger after the reconciliation", func() bool {
					return CountersEqualLedger(t, w, loaded, 10)
				})
			})
		})
	}
}
