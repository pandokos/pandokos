package call_test

// Load and leaks (sprint 15.2, T-1747). Serial: it counts the goroutines of the process.

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/test/testutil"
)

// T-1747: two thousand calls, sixty-four at a time, of every outcome: the goroutines return to the baseline, no call
// is in flight and the idle connections are bounded.
func TestLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("two thousand calls")
	}
	const total, parallel = 2000, 64
	// The server is started here: its ConnState is read by the goroutine that accepts, so it is set before the start.
	api := &fakeAPI{}
	api.srv = httptest.NewUnstartedServer(http.HandlerFunc(api.serve))
	api.srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	var open atomic.Int64
	api.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	api.srv.Start()
	t.Cleanup(api.srv.Close)
	api.script(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/fail"):
			w.WriteHeader(500)
		case strings.HasSuffix(r.URL.Path, "/abort"):
			w.Header().Set("Content-Length", "10")
			_, _ = io.WriteString(w, "a")
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		case strings.HasSuffix(r.URL.Path, "/stall"):
			_, _ = io.WriteString(w, "a")
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		default:
			_, _ = io.Copy(w, r.Body)
		}
	})
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent = parallel })
	b.conns.set("off", conn{err: call.ErrDisabled})
	unreachable := b.resolved("unreachable", b.conns.conns["crm"].resolved.Scheme, b.secret)
	unreachable.Base = &url.URL{Scheme: "http", Host: reservedAddr(t)}
	b.conns.set("unreachable", conn{resolved: unreachable})
	b.done = make(chan struct{}, total+1)

	local := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: parallel}}
	apiAnswer(t, "warm", b.get(t, ""), 200)
	baseline := runtime.NumGoroutine()

	var wg sync.WaitGroup
	jobs := make(chan int)
	var wrong atomic.Int64
	for range parallel {
		wg.Go(func() {
			for i := range jobs {
				kind := i % 8
				target := []string{"/-/connections/crm", "/-/connections/crm/fail", "/-/connections/crm/abort", "/-/connections/absent",
					"/-/connections/off", "/-/connections/unreachable", "/-/connections/crm/stall", "/-/connections/crm"}[kind]
				ctx, cancel := context.WithCancel(context.Background())
				req, _ := http.NewRequestWithContext(ctx, "POST", b.srv.URL+target, strings.NewReader("body"))
				if kind != 7 { // 7: no credential
					req.Header.Set("Authorization", "Bearer "+b.key)
				}
				resp, err := local.Do(req)
				if err != nil {
					wrong.Add(1)
					cancel()
					continue
				}
				want := []int{200, 500, 200, 404, 409, 502, 200, 401}[kind]
				if resp.StatusCode != want {
					wrong.Add(1)
				}
				if kind == 6 { // the caller leaves during the answer
					_, _ = io.ReadFull(resp.Body, make([]byte, 1))
					cancel()
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				cancel()
			}
		})
	}
	for i := range total {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	b.finished(t, total)
	if n := wrong.Load(); n != 0 {
		t.Errorf("%d calls of %d did not answer as expected", n, total)
	}
	if _, active := b.metrics.snapshot(); active != 0 {
		t.Errorf("%d calls in flight", active)
	}
	if n := open.Load(); n > 2*parallel {
		t.Errorf("%d connections to the API are open", n)
	}
	local.CloseIdleConnections()
	client.CloseIdleConnections()
	b.guard.CloseIdleConnections()
	testutil.Eventually(t, long, "the goroutines to return to the baseline", func() bool { return runtime.NumGoroutine() <= baseline })
	apiAnswer(t, "after the load", b.get(t, ""), 200)
}
