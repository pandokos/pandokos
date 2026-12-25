//go:build failures

package failures

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestCounterStoreSilentAndSlow: the counter store is slow under its timeout, slow over it, and silent. A call
// of a tenant with a limit ends at the timeout with 503, at once when the breaker has opened; a tenant with no
// limit is served; recovery needs nothing.
func TestCounterStoreSilentAndSlow(t *testing.T) {
	t.Parallel()
	const timeout = 500 * time.Millisecond
	// bound is the timeout and what a loaded machine takes for the rest of a call.
	const bound = timeout + 2*time.Second
	w := newWorld(t)
	store := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, store.Addr())
	p := w.serve(append(store.Env(proxy.Addr()), "PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT="+timeout.String())...)
	defer p.Stop(t)
	client := newClient()
	before := len(w.provider.Requests())
	var served []string
	limited := func() answer { return call(client, p, "limited", w.first.Key) }
	free := func() answer { return call(client, p, "free", w.second.Key) }
	ok := func(what string, a answer) answer {
		t.Helper()
		expect(t, what, a, http.StatusOK, "", "", bound)
		if a.status == http.StatusOK {
			served = append(served, a.requestID)
		}
		return a
	}
	recovered := func() {
		t.Helper()
		proxy.Set(valkeytest.Pass)
		testutil.Eventually(t, 30*time.Second, "a call with limits served again", func() bool {
			a := limited()
			if a.status == http.StatusOK {
				served = append(served, a.requestID)
			}
			return a.status == http.StatusOK
		})
		testutil.Eventually(t, 30*time.Second, "readiness after the failure", func() bool {
			code, _ := w.health(p, "/readyz")
			return code == http.StatusOK
		})
	}

	ok("before the failure", limited())
	ok("before the failure, no limit", free())

	// Slow, under the timeout: served, later.
	const under = 80 * time.Millisecond // each way
	proxy.Set(valkeytest.Delay(under))
	for range 3 {
		if a := ok("slow under the timeout", limited()); a.took < under {
			t.Errorf("the call did not ask the store: it took %v", a.took)
		}
	}
	recovered()

	for name, mode := range map[string]valkeytest.Mode{"slow over the timeout": valkeytest.Delay(2 * timeout), "silent": valkeytest.Stall} {
		timeouts := w.counter(p, "pandokos_limits_store_calls_total", "timeout")
		proxy.Set(mode)
		first := limited()
		expect(t, name, first, http.StatusServiceUnavailable, "unavailable", first.retryAfter, bound)
		if first.retryAfter == "" {
			t.Errorf("%s: no Retry-After", name)
		}
		ok(name+", no limit", free())
		// The breaker opens after five failures in a row: then no call waits for the store.
		testutil.Eventually(t, 20*time.Second, "a refusal at once", func() bool {
			a := limited()
			expect(t, name, a, http.StatusServiceUnavailable, "unavailable", "", bound)
			return a.took < timeout
		})
		if code, _ := w.health(p, "/readyz"); code != http.StatusServiceUnavailable {
			t.Errorf("%s: /readyz %d, want 503 while the breaker is open", name, code)
		}
		if after := w.counter(p, "pandokos_limits_store_calls_total", "timeout"); after <= timeouts {
			t.Errorf("%s: the count of store calls that timed out did not move: %v then %v", name, timeouts, after)
		}
		recovered()
	}
	requireLog(t, p, "counter store unreachable")
	requireLog(t, p, "counter store reachable")
	w.forwardedAsServed(t, before, served)
}
