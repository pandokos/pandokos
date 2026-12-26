//go:build failures

package failures

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestCollectorSlow: the collector takes seconds for each export while 100 calls a second arrive. Every call is
// served; the spans that do not fit the queue are dropped and counted.
func TestCollectorSlow(t *testing.T) {
	t.Parallel()
	const (
		rate  = 100
		calls = 25 * rate
	)
	w := newWorld(t)
	collector := otlptest.New(t)
	proxy := valkeytest.NewProxy(t, collector.URL().Host)
	p := w.serve("PANDOKOS_TELEMETRY_OTLP_ENDPOINT=http://" + proxy.Addr())
	defer p.Stop(t)
	client := newClient()
	before := len(w.provider.Requests())
	spans := func(state string) float64 { return w.counter(p, "pandokos_telemetry_spans_total", state) }
	first := call(client, p, "plain", w.first.Key)
	expect(t, "before the failure", first, http.StatusOK, "", "", 5*time.Second)
	served := []string{first.requestID}

	proxy.Set(valkeytest.Delay(3 * time.Second))
	answers := make(chan answer, calls)
	var wg sync.WaitGroup
	tick := time.NewTicker(time.Second / rate)
	defer tick.Stop()
	for range calls {
		<-tick.C
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers <- call(client, p, "plain", w.first.Key)
		}()
	}
	wg.Wait()
	close(answers)
	// No limit on the time of a call: it depends on the machine. That no call fails and that the spans which do not
	// fit are dropped and counted is the proof; the time of the slowest is logged.
	slowest := time.Duration(0)
	for a := range answers {
		slowest = max(slowest, a.took)
		if a.err != nil || a.status != http.StatusOK {
			t.Fatalf("a call: status %d %q, %v", a.status, a.code, a.err)
		}
		served = append(served, a.requestID)
	}
	t.Logf("%d calls served, the slowest in %v", calls, slowest)

	// The collector answers again: the queue empties, and what is neither exported nor failed was dropped.
	proxy.Set(valkeytest.Pass)
	var ended, done float64
	stable := time.Now()
	testutil.Eventually(t, 60*time.Second, "the queue of spans to empty", func() bool {
		e, d := spans(`pandokos_telemetry_state="ended"`), spans(`pandokos_telemetry_state="exported"`)+spans(`pandokos_telemetry_state="failed"`)
		if e != ended || d != done {
			ended, done, stable = e, d, time.Now()
		}
		return time.Since(stable) > 8*time.Second // longer than a batch waits and the next one is sent
	})
	t.Logf("spans: %v ended, %v exported or failed, %v dropped", ended, done, ended-done)
	if done == 0 || ended <= done {
		t.Errorf("no span was dropped: %v ended, %v exported or failed", ended, done)
	}
	w.forwardedAsServed(t, before, served)
}
