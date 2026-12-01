package main

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/limits"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// nullEvents drops the events: the test looks at the store, not at the ledger.
type nullEvents struct{}

func (nullEvents) Offer(limits.Event) bool { return true }

// serveCounterStore builds the counter store the way serve does, from the default configuration (request
// timeout 100 ms, connect timeout 2 s), towards the address addr of the test Valkey.
func serveCounterStore(t *testing.T, srv *valkeytest.Server, addr string) *counterStore {
	t.Helper()
	return serveCounterStoreTimeout(t, srv, addr, 0)
}

// serveCounterStoreTimeout is serveCounterStore with the request timeout set (zero: the default).
func serveCounterStoreTimeout(t *testing.T, srv *valkeytest.Server, addr string, timeout time.Duration) *counterStore {
	t.Helper()
	cfg := config.Defaults()
	v := &cfg.Limits.Store.Valkey
	if timeout > 0 {
		v.Timeout = config.Duration(timeout)
	}
	v.Addresses = []string{addr}
	v.Username = srv.Options().Username
	v.Password = srv.Options().Password
	v.TLS.Mode, v.TLS.CAFile = "verify-full", os.Getenv(valkeytest.EnvCAFile)
	v.KeyPrefix = srv.Prefix()
	cfg.Limits.OnStoreFailure = "refuse"
	cs, err := newCounterStore(counterStoreOptions{
		Config: cfg, Logger: slog.New(slog.DiscardHandler), Events: nullEvents{}, Instance: "t-slow",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cs.client.Close)
	return cs
}

// TestCounterStoreSlowBackgroundCalls: with the production wiring the request timeout (100 ms) bounds the
// requests only. The first contact is bounded by connect_timeout and a heartbeat by max(1 s, 10 x timeout):
// one that the network delays by ~300 ms leaves the breaker closed (sprint 8.1, sections 5.8 and 5.13).
func TestCounterStoreSlowBackgroundCalls(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	cs := serveCounterStore(t, srv, proxy.Addr())

	// A slow connection (dial, TLS, AUTH: several round trips) is bounded by connect_timeout.
	proxy.Set(valkeytest.Delay(60 * time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cs.connectOnce(ctx)
	if cs.shared.Stats().Unreachable {
		t.Fatal("a connection that took longer than the request timeout opened the breaker")
	}

	// A heartbeat whose every round trip takes ~150 ms (a chunk of 75 ms each way), well over the request timeout.
	proxy.Set(valkeytest.Delay(75 * time.Millisecond))
	start := time.Now()
	if err := cs.shared.Beat(ctx); err != nil {
		t.Fatalf("a heartbeat of %v failed: %v", time.Since(start), err)
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Fatalf("the proxy did not delay the heartbeat (%v)", time.Since(start))
	}
	if cs.shared.Stats().Unreachable {
		t.Fatal("a heartbeat slower than the request timeout opened the breaker")
	}
}

// TestCounterStoreFirstContactBoundedByConnectTimeout: the first contact (dial, TLS, AUTH and the script) is
// bounded by connect_timeout (2 s by default), not by the 1 s of a background call: a connection that the
// network slows to between 1 s and connect_timeout leaves the breaker closed and serve ready.
func TestCounterStoreFirstContactBoundedByConnectTimeout(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	cs := serveCounterStore(t, srv, proxy.Addr())

	proxy.Set(valkeytest.Delay(220 * time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	cs.connectOnce(ctx)
	took := time.Since(start)
	if took < time.Second {
		t.Fatalf("the proxy did not slow the first contact beyond 1 s (%v)", took)
	}
	if cs.shared.Stats().Unreachable {
		t.Fatalf("a first contact of %v, within connect_timeout (%v), opened the breaker", took, cs.connect)
	}
}

// TestCounterStoreSilentStoreOpensBreakerAtStartup: a store that accepts the connection and never answers
// opens the breaker after the one attempt of connectOnce, bounded by connect_timeout: the heartbeat's own
// deadline expires the call, so it is a failure (a log, a metric), not a caller that gave up (section 5.13).
// The second case has a request timeout whose background wait (10 x 500 ms) exceeds connect_timeout.
func TestCounterStoreSilentStoreOpensBreakerAtStartup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
	}{{"default timeout", 0}, {"timeout 500ms", 500 * time.Millisecond}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := valkeytest.New(t)
			proxy := valkeytest.NewProxy(t, srv.Addr())
			cs := serveCounterStoreTimeout(t, srv, proxy.Addr(), tc.timeout)
			proxy.Set(valkeytest.Delay(30 * time.Second))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			start := time.Now()
			cs.connectOnce(ctx)
			took := time.Since(start)
			if !cs.shared.Stats().Unreachable {
				t.Fatalf("a silent store left the breaker closed after %v", took)
			}
			if took < cs.connect-200*time.Millisecond || took > cs.connect+time.Second {
				t.Fatalf("the attempt took %v, want about connect_timeout (%v)", took, cs.connect)
			}
		})
	}
}

// TestCounterStoreSlowStoreFirstContactBoundedByConnectTimeout: a store that answers, but so slowly that the
// first heartbeat (dial, TLS, AUTH and the script) takes ~4.5 s, is cut at connect_timeout even when the
// background wait (10 x 500 ms = 5 s) is longer: the one attempt of connectOnce is bounded by connect_timeout
// and its expiry opens the breaker (section 5.13).
func TestCounterStoreSlowStoreFirstContactBoundedByConnectTimeout(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	cs := serveCounterStoreTimeout(t, srv, proxy.Addr(), 500*time.Millisecond)
	proxy.Set(valkeytest.Delay(500 * time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	cs.connectOnce(ctx)
	took := time.Since(start)
	if took < cs.connect-200*time.Millisecond || took > cs.connect+time.Second {
		t.Fatalf("the attempt took %v, want about connect_timeout (%v)", took, cs.connect)
	}
	if !cs.shared.Stats().Unreachable {
		t.Fatalf("a first contact cut at connect_timeout (%v) left the breaker closed", took)
	}
}
