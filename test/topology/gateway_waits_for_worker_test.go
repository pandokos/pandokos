package topology

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestGatewayWaitsForWorker is T-1245 (section 5.4, the check counter-loader): with on_store_failure refuse a
// gateway alone is not ready and logs the wait; it is ready when a worker joins and still ready when the worker
// stops. With allow it is ready at once.
func TestGatewayWaitsForWorker(t *testing.T) {
	t.Parallel()

	t.Run("refuse", func(t *testing.T) {
		t.Parallel()
		w := New(t)
		gw := w.startUnready("gateway", "PANDOKOS_LIMITS_ON_STORE_FAILURE=refuse")
		for range 6 {
			if ready(gw, gw.Inference) {
				t.Fatal("a gateway with no worker running is ready")
			}
			time.Sleep(500 * time.Millisecond)
		}
		if ready(gw, gw.Health) {
			t.Error("the health listener of a gateway with no worker answers ready")
		}
		testutil.Eventually(t, 60*time.Second, "the line waiting for a worker", func() bool {
			for _, l := range fixture.CompleteLines(gw.Stdout.String(), "waiting for a worker") {
				if _, ok := l["waited_seconds"]; ok && l["level"] == "WARN" {
					return true
				}
			}
			return false
		})
		w.Start("admin")
		wk := w.Start("worker")
		testutil.Eventually(t, 30*time.Second, "the gateway to be ready once a worker is there", func() bool { return ready(gw, gw.Inference) })
		w.Stop(wk)
		for range 8 {
			if !ready(gw, gw.Inference) {
				t.Fatal("the gateway turned not ready when the worker stopped: the gate is at start, not a standing condition")
			}
			time.Sleep(time.Second)
		}
	})

	t.Run("allow", func(t *testing.T) {
		t.Parallel()
		w := New(t)
		gw := w.Start("gateway", "PANDOKOS_LIMITS_ON_STORE_FAILURE=allow") // Start waits for /readyz
		if !ready(gw, gw.Inference) {
			t.Error("a gateway with allow and no worker is not ready")
		}
		if n := len(fixture.CompleteLines(gw.Stdout.String(), "waiting for a worker")); n != 0 {
			t.Errorf("a gateway with allow logged %d times that it waits for a worker", n)
		}
	})
}
