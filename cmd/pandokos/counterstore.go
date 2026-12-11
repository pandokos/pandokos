package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/internal/valkey"
)

// counterStore is the shared counter store of an instance with limits.store.kind valkey (sprint 8.1): the
// client, the store every instance shares, and the wrapper that serves from this instance's own counters when
// the store is unreachable and the policy allows it.
type counterStore struct {
	client   *valkey.Client
	shared   *limits.Shared
	fallback *limits.Fallback // nil in a process without the gateway role
	observer *storeObserver
	connect  time.Duration
}

// storeObserver gives what happens to the counter store to the metrics, which are built after the store (their
// sources read it): until they are set, nothing is recorded.
type storeObserver struct {
	m atomic.Pointer[telemetry.Metrics]
}

var _ limits.StoreObserver = (*storeObserver)(nil)

func (o *storeObserver) StoreCall(operation, result string, d time.Duration) {
	o.m.Load().ObserveStoreCall(operation, result, d)
}

// LoadWait and LoadServed record the load across processes (M72, M73).
func (o *storeObserver) LoadWait(result string, d time.Duration) {
	o.m.Load().ObserveLoadWait(result, d)
}
func (o *storeObserver) LoadServed(result string) { o.m.Load().ObserveLoadServed(result) }

func (o *storeObserver) StoreMode(to string)         { o.m.Load().ObserveStoreMode(to) }
func (o *storeObserver) StoreGeneration()            { o.m.Load().ObserveStoreGeneration() }
func (o *storeObserver) StoreDeferred(result string) { o.m.Load().ObserveStoreDeferred(result) }

// counterStoreOptions are what newCounterStore takes from serve.
type counterStoreOptions struct {
	Config   *config.Config
	Logger   *slog.Logger
	Events   limits.EventSink
	Horizon  time.Duration
	Pending  func() (time.Time, bool)
	Instance string // the resource's service.instance.id
	Roles    config.Roles
}

// newCounterStore builds the client, the shared store and the fallback. It does not dial: the first call does.
func newCounterStore(o counterStoreOptions) (*counterStore, error) {
	v := o.Config.Limits.Store.Valkey
	tlsConfig, err := valkeyTLS(v)
	if err != nil {
		return nil, err
	}
	client, err := valkey.New(valkey.Options{
		Addresses: v.Addresses, SentinelMaster: v.Sentinel.MasterName, Username: v.Username,
		Password: v.Password, SentinelPassword: v.SentinelPassword, TLS: tlsConfig,
		// No Timeout: the client must not cap every call at the request timeout. Shared bounds each call (the
		// request path by limits.store.valkey.timeout, the background calls by max(1 s, 10 x timeout), the whole
		// first contact by connect_timeout, a heartbeat after a failure by the larger of the two) and the dial by
		// the connect timeout of the dialer.
		ConnectTimeout: time.Duration(v.ConnectTimeout), Logger: o.Logger,
	})
	if err != nil {
		return nil, err
	}
	fingerprint := config.Fingerprint(o.Config)
	topology := "standalone"
	if v.Sentinel.MasterName != "" {
		topology = "sentinel"
	}
	obs := &storeObserver{}
	shared, err := limits.NewShared(limits.SharedOptions{
		Conn: limitsadapter.Scripter(client), Prefix: v.KeyPrefix + ":1", Instance: o.Instance,
		Roles:  roleLetters(o.Config, o.Roles),
		Logger: o.Logger, Events: o.Events, Horizon: o.Horizon, Timeout: time.Duration(v.Timeout), ConnectTimeout: time.Duration(v.ConnectTimeout),
		Info:    limits.EncodeMemberInfo(buildinfo.Version, config.FingerprintDigest(fingerprint), fingerprint),
		Pending: o.Pending, Observer: obs, OnStoreFailure: o.Config.Limits.OnStoreFailure,
		Topology: topology, TLS: tlsConfig != nil,
	})
	if err != nil {
		client.Close()
		return nil, err
	}
	cs := &counterStore{client: client, shared: shared, observer: obs, connect: time.Duration(v.ConnectTimeout)}
	if !o.Roles.Has(config.RoleGateway) {
		// A worker alone serves no request: it has no per-instance counters to fall back on, and with the store
		// unreachable its loops wait (sprint 8.2, section 5.6).
		return cs, nil
	}
	cs.fallback, err = limits.NewFallback(limits.FallbackOptions{
		Shared: shared, Logger: o.Logger, Events: o.Events, Horizon: o.Horizon, Allow: o.Config.Limits.OnStoreFailure == "allow",
	})
	if err != nil {
		client.Close()
		return nil, err
	}
	return cs, nil
}

// roleLetters are the roles of the process as the member registry of the counter store knows them.
func roleLetters(_ *config.Config, r config.Roles) string {
	s := ""
	if r.Has(config.RoleGateway) {
		s += "g"
	}
	if r.Has(config.RoleWorker) {
		s += "w"
	}
	return s
}

// connectOnce makes the one attempt that serve makes before it listens, bounded by connect_timeout: the first
// heartbeat and the reads that follow it, under the one deadline Beat sets for the first contact. It registers
// this instance and writes "counter store ready"; a store that does not answer opens the breaker (and writes
// "counter store unreachable"), and serve starts all the same (sprint 8.1, section 5.13).
func (c *counterStore) connectOnce(ctx context.Context) {
	// No deadline of its own: Beat bounds the first contact by connect_timeout itself, and it is that deadline,
	// not the caller's, that must expire the call for the failure to count (a caller's deadline reads as "gave up").
	_ = c.shared.Beat(ctx) // a failure opened the breaker and was logged
}

// leave removes this instance from the members and closes the connection: the last thing serve does with the
// store, after the ledger is flushed.
func (c *counterStore) leave(ctx context.Context) {
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_ = c.shared.Leave(lctx) // the member lifetime removes an instance that could not say goodbye
	c.client.Close()
}

// source is the instruments of the store that are read at collection (M65, M68, M69, M71, M74).
func (c *counterStore) source() func() telemetry.StoreStats {
	return func() telemetry.StoreStats {
		st := c.shared.Stats()
		return telemetry.StoreStats{Degraded: st.Unreachable, Members: int64(st.Members), ClockSkew: st.ClockSkew, SettingsMismatch: int64(st.SettingsMismatch), Workers: int64(c.shared.Workers())}
	}
}

// valkeyTLS is the TLS configuration of the connection to the counter store: nil with mode disable; with
// verify-full the system roots, or the authority of the CA file alone, as for the database.
func valkeyTLS(v config.LimitsStoreValkey) (*tls.Config, error) {
	switch v.TLS.Mode {
	case "disable":
		return nil, nil
	case "verify-full":
		c := &tls.Config{MinVersion: tls.VersionTLS12}
		if v.TLS.CAFile != "" {
			pem, err := os.ReadFile(v.TLS.CAFile)
			if err != nil {
				return nil, fmt.Errorf("counter store: read the CA file: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New("counter store: the CA file contains no PEM certificate")
			}
			c.RootCAs = pool
		}
		return c, nil
	}
	return nil, errors.New("counter store: the TLS mode must be verify-full or disable")
}

// ready is the readiness check "counter-store": the fallback's, or, in a process that has none, the store's.
func (c *counterStore) ready() func(context.Context) error {
	if c.fallback != nil {
		return c.fallback.Ready
	}
	return c.shared.Ready
}

// loaderGate is the check "counter-loader" (sprint 8.2, section 5.4): a gateway without the worker role, whose
// policy is refuse, is not ready until it has seen a worker; once it has, the check holds. It is a gate at
// start, not a standing condition: a worker outage must not take the inference API from the tenants it does not
// concern. Waiting writes "waiting for a worker" every 30 s. Nil when the process needs no gate: it has the
// worker role, or the policy is allow, which admits what it cannot load.
func (p *process) loaderGate() func(context.Context) error {
	if p.counters == nil || !p.roles.Has(config.RoleGateway) || p.roles.Has(config.RoleWorker) || p.cfg.Limits.OnStoreFailure != "refuse" {
		return nil
	}
	var (
		mu     sync.Mutex
		seen   bool
		logged time.Time
	)
	began := time.Now()
	return func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if seen {
			return nil
		}
		if p.counters.shared.Workers() > 0 {
			seen = true
			return nil
		}
		if now := time.Now(); logged.IsZero() || now.Sub(logged) >= 30*time.Second {
			logged = now
			p.logger.Warn("waiting for a worker", "waited_seconds", int64(now.Sub(began).Seconds()))
		}
		return errors.New("no worker has been seen yet")
	}
}
