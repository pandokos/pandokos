package topology

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestSplitStop is T-1252 (section 5.4, OPS-12): a gateway answers 503 on /readyz for the delay, drains the
// stream in flight and leaves the store; a worker is out within 10 s and gone from the registry; a streamed
// export in flight at the admin process ends.
func TestSplitStop(t *testing.T) {
	t.Parallel()
	path, token := tokenFile(t, "stop")
	env := []string{"PANDOKOS_SHUTDOWN_READINESS_DELAY=2s", tokenEnv(path)}
	w := New(t)
	adm := w.Start("admin", env...)
	w.Catalogue()
	// A worker has no traffic to wait for: the readiness delay, here longer than the 10 s a worker may take, must
	// not hold it (section 5.4).
	wk := w.Start("worker", append(slices.Clone(env), "PANDOKOS_SHUTDOWN_READINESS_DELAY=12s")...)
	gw := w.Start("gateway", env...)
	tn := w.AddTenant("stop")
	for range 20 {
		mustDo(t, gw, tn, fakeprovider.ModelBasic)
	}

	t.Run("worker", func(t *testing.T) {
		start := time.Now()
		code := w.Stop(wk)
		if code != 0 {
			t.Errorf("the worker exited %d", code)
		}
		if took := time.Since(start); took > 8*time.Second {
			t.Errorf("the worker took %v to stop with a readiness delay of 12 s, want well within 10 s", took)
		}
		for _, l := range fixture.CompleteLines(wk.Stdout.String(), "shutdown complete") {
			if l["forced"] == true {
				t.Errorf("the worker's shutdown was forced")
			}
		}
		// Gone from the registry: the gateway counts no live worker within a heartbeat or two.
		testutil.Eventually(t, 10*time.Second, "the gateway to count no worker", func() bool {
			v, ok := gauge(metrics(t, gw, token), "pandokos_limits_workers")
			return ok && v == 0
		})
	})

	t.Run("gateway", func(t *testing.T) {
		held := stream(t, gw, tn.Key, fakeprovider.ModelGatedStream)
		if held.StatusCode != http.StatusOK {
			t.Fatalf("stream: %d", held.StatusCode)
		}
		done := make(chan int, 1)
		go func() { done <- w.Stop(gw) }()
		testutil.Eventually(t, 5*time.Second, "readiness to turn 503 during the delay", func() bool {
			r, err := get("http://"+gw.Health+"/readyz", "")
			return err == nil && r.Status == http.StatusServiceUnavailable
		})
		// The stream in flight is drained, not cut: release the provider and read to the end.
		w.Provider.Release()
		b, _ := io.ReadAll(held.Body)
		_ = held.Body.Close()
		if !strings.Contains(string(b), "[DONE]") {
			t.Errorf("the stream in flight was cut: %.200s", b)
		}
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("the gateway exited %d", code)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the gateway did not stop")
		}
		if len(fixture.CompleteLines(gw.Stdout.String(), "ledger flushed")) == 0 {
			t.Error("the gateway did not flush its ledger before it left")
		}
	})

	t.Run("admin", func(t *testing.T) {
		// A streamed export in flight when the signal comes ends: the response completes or is closed, and the
		// process exits within the drain timeout.
		url := "http://" + adm.Admin + "/v1/tenants/" + tn.ID + "/usage-records/export"
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+fixture.ReadTrim(tn.Admin))
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan int, 1)
		go func() { done <- w.Stop(adm) }()
		_, _ = io.Copy(io.Discard, resp.Body) // ends, whole or cut
		_ = resp.Body.Close()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("the admin process exited %d", code)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the admin process did not stop")
		}
	})
}
