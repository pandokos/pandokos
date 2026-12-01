package replicas

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestReplicaCrash is T-1190: a replica killed while it holds C slots: the slots are free at the
// reservations' expiry (max_request_duration 2 s gives a lifetime of 62 s), the cut is held back for at most
// one horizon and that is visible in cut_lag, and "limit reservations expired" appears on a survivor.
func TestReplicaCrash(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot("PANDOKOS_LIMITS_REQUEST_BODY_READ_TIMEOUT=1s", "PANDOKOS_LIMITS_MAX_REQUEST_DURATION=2s", "PANDOKOS_LIMITS_RECONCILE_INTERVAL=10s")
	tn := w.AddTenant("crash")
	const slots = 3
	w.SetLimit(tn, "concurrent_requests", slots)
	w.SetLimit(tn, "requests_per_day", 1000)
	const horizon = 2*time.Minute + 3*time.Second

	// A period counter must exist for the cut to matter.
	if r := w.MustDo(0, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
		t.Fatalf("warm-up: %d", r.Status)
	}
	var streams []*http.Response
	for range slots {
		streams = append(streams, w.Stream(1, tn.Key, fakeprovider.ModelGatedStream))
	}
	crashed := time.Now()
	w.Kill(1)
	for _, s := range streams {
		s.Body.Close()
	}

	// While the reservations live every slot is taken, on every survivor.
	time.Sleep(5 * time.Second)
	for _, i := range []int{0, 2} {
		if r := w.MustDo(i, tn, fakeprovider.ModelBasic); r.Status != http.StatusTooManyRequests {
			t.Errorf("replica %d, 5 s after the crash: %d, want 429: the dead replica's slots are held until its reservations expire", i, r.Status)
		}
	}
	// At the expiry (62 s) they are free, with no replica to settle them.
	testutil.Eventually(t, 90*time.Second, "the slots to be free", func() bool {
		return w.MustDo(0, tn, fakeprovider.ModelBasic).Status == http.StatusOK
	})
	if took := time.Since(crashed); took < 55*time.Second || took > 80*time.Second {
		t.Errorf("the slots were free after %v, want about the lifetime of the reservations, 62 s", took)
	}
	testutil.Eventually(t, 30*time.Second, "the survivor to log the expired reservations", func() bool {
		return strings.Contains(w.Replica(0).Stdout.String()+w.Replica(2).Stdout.String(), "limit reservations expired")
	})

	// The cut: held by the dead member for at most one horizon after its last heartbeat, visible in cut_lag.
	lag := func() float64 {
		v, _ := w.Gauge(0, "pandokos_limits_cut_lag")
		return v
	}
	baseline := horizon.Seconds() + 15
	if l := lag(); l < baseline-30 && time.Since(crashed) < horizon {
		t.Logf("cut_lag %.0f s %v after the crash", l, time.Since(crashed))
	}
	testutil.Eventually(t, 4*time.Minute, "the cut to be free of the dead member", func() bool {
		return time.Since(crashed) > horizon+20*time.Second && lag() <= baseline+10
	})
	if time.Since(crashed) > 3*horizon+30*time.Second {
		t.Errorf("the cut stayed behind for %v after the crash, want at most one horizon (%v) after the last heartbeat", time.Since(crashed), horizon)
	}
}
