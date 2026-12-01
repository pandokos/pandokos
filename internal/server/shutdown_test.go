package server

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

func listenerOpen(srv *Server) bool {
	c, err := net.DialTimeout("tcp", srv.InferenceAddr().String(), 200*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func readyzStatus(srv *Server) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+srv.InferenceAddr().String()+"/readyz", nil)
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode, nil
}

// TestReadinessDelay is T-1159: with shutdown.readiness_delay the listeners keep accepting for that long
// after the signal while /readyz answers 503, then the listener closes and the drain runs as before; with 0
// the listener closes at once, as it always did.
func TestReadinessDelay(t *testing.T) {
	t.Run("with a delay", func(t *testing.T) {
		const delay = 1500 * time.Millisecond
		srv, up, logs, cancel, done := startServer(t, func(c *config.Config) {
			c.Shutdown.ReadinessDelay = config.Duration(delay)
		})
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
		resp, err := postStream(t, srv, fakeprovider.ModelGatedStream)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		br := bufio.NewReader(resp.Body)
		if _, err := testutil.ReadEvent(br); err != nil {
			t.Fatal(err)
		}

		signalled := time.Now()
		cancel()
		// The signal reaches Serve through ctx, so readiness goes down when its goroutine runs, not at the
		// instant of cancel: allow a bounded scheduling window for the flip (the delay is counted from it,
		// so the listener still closes only after readiness is down).
		const flip = 250 * time.Millisecond
		for {
			code, err := readyzStatus(srv)
			if err != nil {
				t.Fatalf("%v after the signal: the listener must keep accepting for %v (%v)", time.Since(signalled), delay, err)
			}
			if code == http.StatusServiceUnavailable {
				break
			}
			if code != http.StatusOK || time.Since(signalled) > flip {
				t.Fatalf("/readyz = %d %v after the signal, want 503 within %v", code, time.Since(signalled), flip)
			}
			time.Sleep(time.Millisecond)
		}
		// For the rest of the delay: not ready, and new connections are served.
		for time.Since(signalled) < delay-500*time.Millisecond {
			code, err := readyzStatus(srv)
			if err != nil {
				t.Fatalf("%v after the signal: the listener must keep accepting for %v (%v)", time.Since(signalled), delay, err)
			}
			if code != http.StatusServiceUnavailable {
				t.Fatalf("/readyz = %d %v after the signal, want 503", code, time.Since(signalled))
			}
			if got := get(t, srv, "/healthz"); got != 200 {
				t.Fatalf("/healthz = %d during the delay, want 200: the process is alive and serving", got)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if srv.Health().Ready(context.Background()) {
			t.Error("the health state says ready after the signal")
		}
		// Then the listener closes.
		testutil.Eventually(t, 5*time.Second, "the listener to close", func() bool { return !listenerOpen(srv) })
		if closedAfter := time.Since(signalled); closedAfter < delay-150*time.Millisecond {
			t.Errorf("the listener closed %v after the signal, before the delay of %v", closedAfter, delay)
		}
		if l := logs.Find(t, "shutdown started"); len(l) != 1 {
			t.Errorf("shutdown started: %v", l)
		}
		// The drain runs: the stream in flight ends whole, and Serve returns when it has.
		select {
		case <-done:
			t.Fatal("Serve returned with a stream in flight")
		case <-time.After(200 * time.Millisecond):
		}
		up.Release()
		rest, err := io.ReadAll(br)
		if err != nil || !bytes.HasSuffix(rest, []byte("data: [DONE]\n\n")) {
			t.Fatalf("the stream did not complete: %v %q", err, rest)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Serve returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return")
		}
		if l := logs.Find(t, "shutdown complete"); len(l) != 1 || l[0]["forced"] != false {
			t.Errorf("shutdown complete: %v", l)
		}
	})

	t.Run("with 0 the listener closes at once", func(t *testing.T) {
		srv, _, _, cancel, done := startServer(t, nil)
		testutil.Eventually(t, 5*time.Second, "readiness", func() bool { return get(t, srv, "/readyz") == 200 })
		start := time.Now()
		cancel()
		testutil.Eventually(t, 5*time.Second, "the listener to close", func() bool { return !listenerOpen(srv) })
		if d := time.Since(start); d > time.Second {
			t.Errorf("the listener closed %v after the signal with no delay configured", d)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return")
		}
	})
}
