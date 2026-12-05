package replicas

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// TestRollingRestartWithTraffic is T-1188: three replicas restarted one by one with the readiness delay under
// closed-loop traffic that follows /readyz: no request fails, streams in flight end within the drain, and the
// rate limit holds throughout.
func TestRollingRestartWithTraffic(t *testing.T) {
	t.Parallel()
	w := New(t)
	// The wait for the counter store is 1 s here, not the 100 ms of the default: a reservation that waits longer is
	// refused (on_store_failure refuse) and answers 503, which on a host loaded by other suites is not what this
	// test is about.
	env := []string{"PANDOKOS_SHUTDOWN_READINESS_DELAY=2s", "PANDOKOS_LIMITS_STORE_VALKEY_TIMEOUT=1s"}
	w.Boot(env...)
	limited, free := w.AddTenant("rolling-limited"), w.AddTenant("rolling-free")
	const perMinute = 120
	w.SetLimit(limited, "requests_per_minute", perMinute)

	var mu sync.Mutex
	ready := [Count]bool{true, true, true}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	// The load balancer: /readyz of every replica every 500 ms.
	wg.Add(1)
	go func() {
		defer wg.Done()
		c := &http.Client{Timeout: time.Second}
		for {
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Millisecond):
			}
			for i := range Count {
				ok := false
				if p := w.procAt(i); p != nil {
					if resp, err := c.Get(p.Scheme + "://" + p.Inference + "/readyz"); err == nil {
						ok = resp.StatusCode == http.StatusOK
						resp.Body.Close()
					}
				}
				mu.Lock()
				ready[i] = ok
				mu.Unlock()
			}
		}
	}()
	var admitted, refused, failed atomic.Int64
	var failures sync.Map
	client := func(n int) {
		defer wg.Done()
		for k := 0; ; k++ {
			select {
			case <-stop:
				return
			default:
			}
			mu.Lock()
			var up []int
			for i, ok := range ready {
				if ok {
					up = append(up, i)
				}
			}
			mu.Unlock()
			if len(up) == 0 {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			i := up[(n+k)%len(up)]
			tn := limited
			if k%3 == 0 {
				tn = free
			}
			model := fakeprovider.ModelBasic
			if k%5 == 0 {
				model = fakeprovider.ModelTimed
			}
			r, err := w.Do(i, tn, model)
			switch {
			case err != nil:
				failed.Add(1)
				failures.Store(err.Error(), true)
			case r.Status == http.StatusOK && tn == limited:
				admitted.Add(1)
			case r.Status == http.StatusTooManyRequests && tn == limited:
				refused.Add(1)
			case r.Status != http.StatusOK:
				failed.Add(1)
				failures.Store(r.Status, true)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	for n := range 6 {
		wg.Add(1)
		go client(n)
	}
	started := time.Now()

	for i := range Count {
		var stream *http.Response
		if i == 0 {
			stream = w.Stream(0, free.Key, fakeprovider.ModelGatedStream)
		}
		done := make(chan int, 1)
		go func() { done <- w.Stop(i) }()
		if stream != nil {
			time.Sleep(3 * time.Second) // past the readiness delay: the listener is closed, the drain runs
			w.Provider.Release()
			b, err := io.ReadAll(stream.Body)
			stream.Body.Close()
			if err != nil || !strings.HasSuffix(string(b), "data: [DONE]\n\n") {
				t.Errorf("the stream in flight on replica 0 did not end within the drain: %v %q", err, b)
			}
		}
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("replica %d exited %d", i, code)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("replica %d did not stop within 30 s", i)
		}
		w.Start(i, CommonEnv(env...)...)
	}
	time.Sleep(2 * time.Second)
	close(stop)
	wg.Wait()
	if elapsed := time.Since(started); elapsed > time.Minute {
		t.Logf("the run lasted %v: the window assertion below covers the first minute only", elapsed)
	}

	if n := failed.Load(); n != 0 {
		var what []any
		failures.Range(func(k, _ any) bool { what = append(what, k); return true })
		t.Errorf("%d requests failed during the rolling restart (%v): none may, when clients follow /readyz and the readiness delay is longer than the check interval", n, what)
	}
	if a := admitted.Load(); a > perMinute+int64(time.Since(started)/time.Minute)*perMinute {
		t.Errorf("%d requests admitted against a limit of %d a minute over %v: the rate limit must hold across the restarts", a, perMinute, time.Since(started))
	}
	if admitted.Load() == 0 || refused.Load() == 0 {
		t.Errorf("%d admitted and %d refused: the traffic did not exercise the limit", admitted.Load(), refused.Load())
	}
}
