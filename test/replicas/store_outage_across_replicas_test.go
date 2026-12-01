package replicas

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

func readyz(w *World, i int) int {
	p := w.Replica(i)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(p.Scheme + "://" + p.Inference + "/readyz")
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

// TestStoreOutageAcrossReplicas is T-1189: with the proxies cut for all replicas, refuse gives 503 and not
// ready everywhere and allow serves with unverified records; with one replica cut it is not ready (refuse) and
// the others enforce; then recovery.
func TestStoreOutageAcrossReplicas(t *testing.T) {
	t.Parallel()
	t.Run("refuse", func(t *testing.T) {
		t.Parallel()
		w := New(t)
		w.Boot("PANDOKOS_LIMITS_ON_STORE_FAILURE=refuse", "PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT=200ms")
		limited, free := w.AddTenant("out-limited"), w.AddTenant("out-free")
		w.SetLimit(limited, "requests_per_minute", 5)
		_ = free

		// One replica cut: it refuses and is not ready, the others enforce exactly.
		w.Proxy(1).Set(valkeytest.Cut)
		testutil.Eventually(t, 30*time.Second, "replica 1 to be not ready", func() bool { return readyz(w, 1) != http.StatusOK })
		if r := w.MustDo(1, limited, fakeprovider.ModelBasic); r.Status != http.StatusServiceUnavailable {
			t.Errorf("the cut replica answered %d to a request with limits, want 503", r.Status)
		}
		ok := 0
		for i := range 8 {
			if w.MustDo([]int{0, 2}[i%2], limited, fakeprovider.ModelBasic).Status == http.StatusOK {
				ok++
			}
		}
		if ok != 5 {
			t.Errorf("the two replicas that reach the store admitted %d of 8, want exactly 5", ok)
		}
		for _, i := range []int{0, 2} {
			if c := readyz(w, i); c != http.StatusOK {
				t.Errorf("replica %d is %d while only replica 1 is cut", i, c)
			}
		}

		// Everyone cut.
		for i := range Count {
			w.Proxy(i).Set(valkeytest.Refuse)
		}
		for i := range Count {
			testutil.Eventually(t, 30*time.Second, "not ready", func() bool { return readyz(w, i) != http.StatusOK })
			if r := w.MustDo(i, limited, fakeprovider.ModelBasic); r.Status != http.StatusServiceUnavailable {
				t.Errorf("replica %d: %d with the store down and refuse, want 503", i, r.Status)
			}
		}
		// Recovery.
		for i := range Count {
			w.Proxy(i).Set(valkeytest.Pass)
		}
		for i := range Count {
			testutil.Eventually(t, 60*time.Second, "ready again", func() bool { return readyz(w, i) == http.StatusOK })
		}
		// The first use of a connection that went stale in the outage can fail once (docs/reference/
		// failure-behaviour.md, "Back after an outage"): a few requests, not a continuing failure.
		last := 0
		testutil.Eventually(t, 15*time.Second, "requests with limits to be served again after recovery", func() bool {
			last = w.MustDo(0, limited, fakeprovider.ModelBasic).Status
			return last == http.StatusOK || last == http.StatusTooManyRequests
		})
	})

	t.Run("allow", func(t *testing.T) {
		t.Parallel()
		w := New(t)
		w.Boot("PANDOKOS_LIMITS_ON_STORE_FAILURE=allow", "PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT=200ms")
		limited := w.AddTenant("out-allow")
		w.SetLimit(limited, "requests_per_minute", 5)
		for i := range Count {
			w.Proxy(i).Set(valkeytest.Refuse)
		}
		time.Sleep(3 * time.Second)
		for i := range Count {
			if c := readyz(w, i); c != http.StatusOK {
				t.Errorf("replica %d is %d with allow: the instance serves by design, so it is ready", i, c)
			}
			if r := w.MustDo(i, limited, fakeprovider.ModelBasic); r.Status != http.StatusOK {
				t.Errorf("replica %d: %d with the store down and allow, want served", i, r.Status)
			}
		}
		testutil.Eventually(t, 30*time.Second, "the unverified records", func() bool {
			out := w.AdminGet(0, readTrim(limited.Admin), "/v1/tenants/"+limited.ID+"/usage-records?limit_state=unverified")
			return strings.Contains(out, "unverified")
		})
		for i := range Count {
			w.Proxy(i).Set(valkeytest.Pass)
		}
		testutil.Eventually(t, 60*time.Second, "the store to enforce again", func() bool {
			for range 6 {
				if w.MustDo(0, limited, fakeprovider.ModelBasic).Status == http.StatusTooManyRequests {
					return true
				}
			}
			return false
		})
	})
}
