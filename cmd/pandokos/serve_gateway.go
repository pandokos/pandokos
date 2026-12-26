package main

import (
	"context"
	"crypto/x509"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/composition/protection"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/ledger"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// gatewayParts are the components of the gateway role: the inference listener's authentication, the four
// caches and the notification listener that invalidates them, the writers of the records the process makes,
// and the limits of a request. Everything here uses the gateway role's database pool.
type gatewayParts struct {
	auth      *authn.Authenticator
	opener    *credentials.Opener
	catalog   *catalog.Cache
	rules     *limits.RuleCache
	events    *limits.EventWriter
	listener  *store.Listener
	writer    *ledger.Writer
	unlimited *resolver.UnlimitedAuditor
	limits    *resolver.Limits
	// gate gives a turn to the calls that read what is not cached: as many at once as the pool has connections.
	gate   *lookup.Gate
	broker *call.Resolver // nil while brokered calls are off
	// brokerMeter is where token requests are measured, set once the metrics exist.
	brokerMeter *telemetry.Metrics
	// revoker sends the queued revocations of consents; nil while brokered calls are off.
	revoker *call.Revoker
	// brokerParts are what the return of a consent and the revoker share with the resolver.
	brokerParts brokerParts
}

// setupGateway builds what the limits and the counter store need of the gateway role: the caches, the opener,
// the writers. The limits themselves are built by finishGateway, once the counters exist.
func (p *process) setupGateway() error {
	cfg, logger, db := p.cfg, p.logger, p.gatewayDB
	g := &gatewayParts{gate: lookup.NewGate(db.MaxConns())}
	p.gw = g
	p.sources.FirstReads = g.gate.Refused
	var err error
	opener, err := credentials.NewOpener(credentials.OpenerOptions{
		DB: db, Keyring: p.keys, Logger: logger,
		CredentialTTL: time.Duration(cfg.Cache.CredentialTTL), DataKeyTTL: time.Duration(cfg.Cache.DataKeyTTL),
	})
	if err != nil {
		return err
	}
	g.opener = opener
	if err := p.setupBroker(); err != nil {
		return err
	}
	authOpts := authn.Options{DB: db, Logger: logger, Kinds: []authn.Kind{authn.KindTenant}, CacheTTL: time.Duration(cfg.Cache.PrincipalTTL), Pin: db.Pin(), OnPinRefusal: p.cell.refused}
	if cfg.Tokens.Enabled {
		authOpts.Kinds = append(authOpts.Kinds, authn.KindToken)
		authOpts.Tokens = p.tokens
		authOpts.Tokens.Listener = authn.ListenerInference
	}
	if g.auth, err = authn.New(authOpts); err != nil {
		return err
	}
	if g.catalog, err = catalog.NewCache(catalog.CacheOptions{DB: db, Logger: logger, TTL: time.Duration(cfg.Cache.CatalogTTL), DefaultCurrency: cfg.Pricing.DefaultCurrency}); err != nil {
		return err
	}
	if g.rules, err = limits.NewRuleCache(limits.RuleCacheOptions{DB: db, Logger: logger, TTL: time.Duration(cfg.Cache.LimitsTTL), Zones: p.zones, DefaultCurrency: cfg.Pricing.DefaultCurrency}); err != nil {
		return err
	}
	if g.events, err = limits.NewEventWriter(limits.EventWriterOptions{DB: db, Logger: logger}); err != nil {
		return err
	}
	p.eventSink = g.events
	listenConn := connOptions(cfg, cfg.Database.Gateway.User, cfg.Database.Gateway.Password)
	listenConn.Host, listenConn.Port = cfg.Database.DirectHost, cfg.Database.DirectPort
	g.listener, err = store.NewListener(store.ListenerOptions{
		Conn: listenConn, Role: store.RoleGateway, Logger: logger, Direct: cfg.Database.DirectAddress != "",
		OnNotify: func(name string) {
			g.auth.Invalidate(name)
			g.opener.Invalidate(name)
			if id, ok := strings.CutPrefix(name, "organization:"); ok {
				if org, err := organization.ParseID(id); err == nil {
					p.invalidateOrganization(org)
				}
			}
			g.catalog.Invalidate(name)
			g.rules.Invalidate(name)
			if g.broker != nil {
				g.broker.Invalidate(name)
			}
			for _, m := range p.cachingModules() {
				m.Invalidate(name)
			}
		},
		OnReset: func() {
			g.auth.Flush()
			g.opener.Flush()
			p.keys.Flush()
			g.catalog.Flush()
			g.rules.Flush()
			if g.broker != nil {
				g.broker.Flush()
			}
			for _, m := range p.cachingModules() {
				m.Flush()
			}
		},
	})
	if err != nil {
		return err
	}
	g.writer, err = ledger.New(ledger.Options{
		DB: db, Logger: logger, BufferSize: cfg.Ledger.BufferSize, BatchSize: cfg.Ledger.BatchSize,
		FlushInterval: time.Duration(cfg.Ledger.FlushInterval),
	})
	if err != nil {
		return err
	}
	p.pending = g.writer.OldestPendingStart
	p.sources.Ledger, p.sources.LedgerLimit = ledgerSource(g.writer), cfg.Ledger.BufferSize
	if p.sources.Authn == nil {
		p.sources.Authn = map[string]func() telemetry.AuthnStats{}
	}
	p.sources.Authn["inference"] = authnSource(g.auth)
	g.unlimited = resolver.NewUnlimitedAuditor(db, logger, nil)
	return nil
}

// finishGateway builds the limits of a request, which need the counters and, with the worker role, the
// reconciler that loads them.
func (p *process) finishGateway() error {
	cfg, logger, g := p.cfg, p.logger, p.gw
	limitsOpts := resolver.LimitsOptions{
		Rules: g.rules, Store: p.limitsStore, Logger: logger,
		TTL:            time.Duration(cfg.Limits.MaxRequestDuration) + time.Minute,
		Unlimited:      g.unlimited,
		OnUnknownPrice: cfg.Limits.OnUnknownPrice, OnStoreFailure: cfg.Limits.OnStoreFailure,
	}
	if p.reconciler != nil {
		limitsOpts.Reconciler = p.reconciler
	}
	if p.counters != nil {
		// The loader loads into the shared store through the fallback, which serves from this instance's own
		// counters, with what it last read, while the store is unreachable and the policy allows it. With the
		// worker role it is the reconciler; without, it asks a worker through the counter store (section 5.6).
		if p.reconciler != nil {
			p.counters.fallback.SetReconciler(p.reconciler)
		} else {
			remote, err := limits.NewRemote(limits.RemoteOptions{Store: p.counters.shared, Logger: logger, Observe: p.counters.observer.LoadWait})
			if err != nil {
				return err
			}
			p.counters.fallback.SetReconciler(remote)
		}
		limitsOpts.Reconciler, limitsOpts.Degraded = p.counters.fallback, p.counters.fallback.Degraded
	}
	var err error
	if g.limits, err = resolver.NewLimits(limitsOpts); err != nil {
		return err
	}
	logger.Info("limits ready", "time_zone", cfg.Limits.TimeZone,
		"on_unknown_price", cfg.Limits.OnUnknownPrice, "on_store_failure", cfg.Limits.OnStoreFailure,
		"store", cfg.Limits.Store.Kind)
	p.sources.Resolver = resolverSource(g.limits, g.unlimited)
	return nil
}

// gatewayOptions fills the parts of the server's options that the inference listener needs.
func (p *process) gatewayOptions(o *server.Options, m *telemetry.Metrics, tracer trace.TracerProvider) {
	g := p.gw
	o.Authenticator = gatewayAuth{g.auth}
	o.Catalogue = resolver.NewCatalogue(g.catalog, p.logger)
	o.Credentials = resolver.NewCredentials(g.opener)
	o.Pseudonymizer = protection.New(p.setupProtection(m))
	o.Exporter = textExport{p.protection.out}
	o.Failures = resolver.NewFailureAuditor(p.gatewayDB, p.logger, nil)
	o.Egress = p.guard
	o.Recorder = g.writer
	o.Tracer = tracer
	o.Limits = g.limits
	o.Metrics = gatewayMetrics{m}
	o.Gate = g.gate
}

// startGateway starts the jobs of the gateway role.
func (p *process) startGateway() {
	g := p.gw
	p.run(jobGateway, "Notification listener", g.listener.Run)
	p.run(jobGateway, "Ledger writer", g.writer.Run)
	p.run(jobGateway, "Limit events", g.events.Run)
	p.run(jobGateway, "Unlimited-traffic audit", g.unlimited.Run)
	if g.revoker != nil {
		p.run(jobGateway, "Connection revocations", g.revoker.Run)
	}
	if p.memory != nil {
		p.run(jobGateway, "In-process counters", p.memory.Run)
	}
	if p.counters != nil {
		p.run(jobGateway, "Counter store fallback", p.counters.fallback.Run)
	}
}

// flushGateway writes what the gateway role has queued: the ledger first, together with the spans and the
// metrics (done by the caller in the same step), then the limit events and the unlimited-traffic recorder with
// what is left of the flush deadline (at least one second).
func (p *process) flushGateway(ctx context.Context, deadline time.Time) {
	left := max(time.Until(deadline), time.Second)
	flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), left)
	defer cancel()
	p.stop("Limit events")
	if n := p.gw.events.Close(flushCtx); n > 0 {
		p.logger.Warn("limit events not recorded", "unwritten", n)
	}
	p.stop("Unlimited-traffic audit")
	p.gw.unlimited.Close(flushCtx)
}

// gatewayAuth adapts the authenticator to the gateway's: the certificates of the connection go to
// AuthenticateOn (sprint 8.4, section 5.5).
type gatewayAuth struct{ *authn.Authenticator }

// Authenticate implements gateway.Authenticator.
func (a gatewayAuth) Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error) {
	return a.AuthenticateOn(ctx, presented, peer)
}
