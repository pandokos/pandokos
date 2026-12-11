package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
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
	return serveCounterStoreEdit(t, srv, addr, "t-slow", func(v *config.LimitsStoreValkey) {
		if timeout > 0 {
			v.Timeout = config.Duration(timeout)
		}
	})
}

// serveCounterStoreEdit is serveCounterStore for the instance given, with the settings of the store edited by edit.
func serveCounterStoreEdit(t *testing.T, srv *valkeytest.Server, addr, instance string, edit func(v *config.LimitsStoreValkey)) *counterStore {
	t.Helper()
	return serveCounterStoreLog(t, srv, addr, instance, edit, slog.New(slog.DiscardHandler))
}

// onMessage is a log handler that runs f, on the logging goroutine, for each record with the message msg.
type onMessage struct {
	slog.Handler
	msg string
	f   func()
}

func (h onMessage) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == h.msg {
		h.f()
	}
	return h.Handler.Handle(ctx, r)
}

// serveCounterStoreLog is serveCounterStoreEdit with the given logger.
func serveCounterStoreLog(t *testing.T, srv *valkeytest.Server, addr, instance string, edit func(v *config.LimitsStoreValkey), logger *slog.Logger) *counterStore {
	t.Helper()
	cfg := config.Defaults()
	v := &cfg.Limits.Store.Valkey
	edit(v)
	v.Addresses = []string{addr}
	v.Username = srv.Options().Username
	v.Password = srv.Options().Password
	v.TLS.Mode, v.TLS.CAFile = "verify-full", os.Getenv(valkeytest.EnvCAFile)
	v.KeyPrefix = srv.Prefix()
	cfg.Limits.OnStoreFailure = "refuse"
	cs, err := newCounterStore(counterStoreOptions{
		Config: cfg, Logger: logger, Events: nullEvents{}, Instance: instance,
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
// bounded by connect_timeout, not by the 1 s of a background call: a beat that the network slows beyond 1 s,
// within connect_timeout, leaves the breaker closed and serve ready.
func TestCounterStoreFirstContactBoundedByConnectTimeout(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	cs, beat := serveSlowFirstContact(t, srv, proxy)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	firstContactOverSlowLink(ctx, t, cs, proxy, beat)
}

// slowLinkConnectTimeout is the connect_timeout of the tests whose first contact or reconnection crosses the
// slow link of firstContactOverSlowLink. A connection over that link takes ~1.8 s on an idle machine (eight
// round trips or so of 220 ms each): the default 2 s left a loaded runner no margin, and a beat that ran over
// it opened the breaker as it should. 5 s keeps the background wait at 1 s (the default request timeout).
const slowLinkConnectTimeout = 5 * time.Second

// serveSlowFirstContact builds the counter store with connect_timeout slowLinkConnectTimeout; beat receives
// the time at which its first beat succeeded ("counter store ready", written right after it, before the reads).
func serveSlowFirstContact(t *testing.T, srv *valkeytest.Server, proxy *valkeytest.Proxy) (*counterStore, <-chan time.Time) {
	t.Helper()
	beat := make(chan time.Time, 1)
	logger := slog.New(onMessage{Handler: slog.NewTextHandler(io.Discard, nil), msg: "counter store ready", f: func() {
		select {
		case beat <- time.Now():
		default:
		}
	}})
	cs := serveCounterStoreLog(t, srv, proxy.Addr(), "t-slow", func(v *config.LimitsStoreValkey) {
		v.ConnectTimeout = config.Duration(slowLinkConnectTimeout)
	}, logger)
	return cs, beat
}

// firstContactOverSlowLink makes the first contact of cs over a link that delays each chunk by 220 ms and
// requires its beat to have taken longer than the background wait (1 s), whatever the speed of the machine
// (the delay is a floor), and to have succeeded with the breaker closed.
func firstContactOverSlowLink(ctx context.Context, t *testing.T, cs *counterStore, proxy *valkeytest.Proxy, beat <-chan time.Time) {
	t.Helper()
	proxy.Set(valkeytest.Delay(220 * time.Millisecond))
	start := time.Now()
	cs.connectOnce(ctx)
	took := time.Since(start)
	if cs.shared.Stats().Unreachable {
		t.Fatalf("a first contact of %v, within connect_timeout (%v), opened the breaker", took, cs.connect)
	}
	select {
	case at := <-beat:
		if d := at.Sub(start); d < time.Second {
			t.Fatalf("the proxy did not slow the beat of the first contact beyond the background wait of 1 s (%v)", d)
		}
	default:
		t.Fatal("the first contact did not write \"counter store ready\"")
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

// TestCounterStoreReconnectsSlowerThanBackgroundWait: after a first contact that succeeded, a network cut and
// then a link so slow that connecting again (dial, TLS, AUTH and the script) takes longer than the background
// wait (1 s) but less than connect_timeout (slowLinkConnectTimeout): the probes that follow a failed heartbeat wait
// connect_timeout, so one of them connects and the breaker closes again within seconds (sprint 8.1, section
// 5.12). A probe bounded by the background wait would cancel its own dial, every second, for ever.
func TestCounterStoreReconnectsSlowerThanBackgroundWait(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	cs, beat := serveSlowFirstContact(t, srv, proxy)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// The first contact over the slow link shows that connecting over it takes longer than the background wait.
	firstContactOverSlowLink(ctx, t, cs, proxy, beat)

	rctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); cs.shared.Run(rctx) }()
	defer func() { stop(); <-done }()

	proxy.Set(valkeytest.Cut)
	waitFor(t, 15*time.Second, "the breaker to open after the cut", func() bool { return cs.shared.Stats().Unreachable })

	proxy.Set(valkeytest.Delay(220 * time.Millisecond))
	waitFor(t, 15*time.Second, "the breaker to close again over the slow link", func() bool { return !cs.shared.Stats().Unreachable })
}

// waitFor polls cond every 50 ms until it holds, and fails the test after d.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("waited %v for %s", d, what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestCounterStoreFirstContactWithinConnectTimeout: over a link slow enough that the beat (dial, TLS, AUTH and
// the script) and the reads that follow it (INFO memory, the members' settings) take longer together than
// connect_timeout, the one attempt of connectOnce still returns within about connect_timeout (sprint 8.1,
// section 5.13), with the beat succeeded and the breaker closed: the reads that ran out of time are sent again
// with a later heartbeat.
func TestCounterStoreFirstContactWithinConnectTimeout(t *testing.T) {
	srv := valkeytest.New(t)
	proxy := valkeytest.NewProxy(t, srv.Addr())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Another member, whose settings differ (its address): the first contact reads the members' settings too.
	serveCounterStoreEdit(t, srv, srv.Addr(), "t-other", func(*config.LimitsStoreValkey) {}).connectOnce(ctx)
	// The beat crosses the proxy at once and succeeds (a fraction of the 1.2 s of connect_timeout whatever the
	// load). Once the members are counted the link slows to 3 s a chunk: INFO memory and the members' settings
	// then each wait the background wait (1 s) and, together with the beat, would run over connect_timeout
	// when each had a wait of its own (2 s at least); under the one deadline the attempt ends at connect_timeout.
	// The bound below leaves half a second for a loaded machine and still stays under the 2 s of the old code.
	// "counter store ready" is written by the beat's goroutine after the beat succeeded and before the reads.
	slow := slog.New(onMessage{Handler: slog.NewTextHandler(io.Discard, nil), msg: "counter store ready", f: func() { proxy.Set(valkeytest.Delay(3 * time.Second)) }})
	cs := serveCounterStoreLog(t, srv, proxy.Addr(), "t-slow", func(v *config.LimitsStoreValkey) {
		v.ConnectTimeout = config.Duration(1200 * time.Millisecond)
	}, slow)
	start := time.Now()
	cs.connectOnce(ctx)
	took := time.Since(start)
	if took < cs.connect-200*time.Millisecond || took > cs.connect+500*time.Millisecond {
		t.Fatalf("the attempt took %v, want about connect_timeout (%v)", took, cs.connect)
	}
	if cs.shared.Stats().Unreachable {
		t.Fatalf("a first contact whose beat succeeded within connect_timeout (%v) opened the breaker", took)
	}
}
