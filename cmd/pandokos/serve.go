package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/jwks"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/ledger"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
	"github.com/pandokos/pandokos/internal/server"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// warnBootstrap logs "bootstrap key active" at once and then every hour while a bootstrap key is
// usable (IAM-14). A failure of the query is logged at debug and tried again at the next hour.
func warnBootstrap(ctx context.Context, logger *slog.Logger, db *store.DB) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		keys, err := admin.ActiveBootstrapKeys(qctx, db)
		cancel()
		if err != nil {
			logger.Debug("bootstrap key check failed", "error", err.Error())
		}
		for _, k := range keys {
			logger.Warn("bootstrap key active", "key_id", k.KeyID, "expires_at", k.ExpiresAt.Format(time.RFC3339))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// warnNoAdministrator logs, once at start, that local sign-in is on and no active user holds a platform
// role (section 5.15). The query failing is logged at debug: the warning is a hint, not a gate.
func warnNoAdministrator(ctx context.Context, logger *slog.Logger, cfg *config.Config, db *store.DB) {
	if !cfg.Auth.Local.Enabled {
		return
	}
	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	has, err := account.HasAdministrator(qctx, db)
	if err != nil {
		logger.Debug("administrator check failed", "error", err.Error())
		return
	}
	if !has {
		logger.Warn("no user with a platform role exists", "hint", `create the first administrator with "pandokos init --admin-username NAME"`)
	}
}

// ensurePartitions creates the partitions at start; a variable so that a test can make it fail.
var ensurePartitions = func(ctx context.Context, p *ledger.Partitioner) error { return p.Ensure(ctx) }

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("config", "", "configuration file")
	roleArg := addRoleFlag(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	path := *file
	if path == "" {
		path = config.FileFromEnviron(environ)
	}

	cfg, warnings, err := config.Load(config.Source{File: path, Environ: environ, Roles: roleArg.roles})
	if err != nil {
		boot := telemetry.NewLogger(stdout, "info")
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			for _, p := range ve.Problems {
				boot.Error("configuration error", "key", p.Key, "problem", p.Message)
			}
		} else {
			boot.Error("startup failed", "error", err.Error())
		}
		return 1
	}

	logger := telemetry.NewLogger(stdout, cfg.Log.Level)
	roles := roleArg.roles
	logger.Info("starting", "version", buildinfo.Version, "commit", buildinfo.Commit, "go_version", runtime.Version(), "roles", roles.String())
	for _, w := range warnings {
		logger.Warn("configuration warning", "key", w.Key, "warning", w.Message)
	}

	p := newProcess(roles)
	p.cfg, p.logger, p.environ = cfg, logger, environ
	p.modules = composition.Declared()
	if err := module.Check(p.modules); err != nil {
		return p.fail(err)
	}
	defer p.closePools()
	return p.serve(ctx)
}

// fail logs the reason the process did not start and gives the exit code.
func (p *process) fail(err error) int {
	p.logger.Error("startup failed", "error", err.Error())
	return 1
}

// serve is the one sequence of every set of roles (sprint 8.2, section 5.4): the pools of the roles, the egress
// guard, the key providers and the vault's start, the components of each role, the counter store's first
// contact, the listeners, the jobs; then, on the signal, the stop. A step that concerns one role is that role's
// file; a step that concerns two is here.
func (p *process) serve(ctx context.Context) int {
	cfg, logger, roles := p.cfg, p.logger, p.roles
	p.cell = newCellPin(cfg, logger, p.environ)
	if err := p.openPools(ctx); err != nil {
		return p.fail(err)
	}
	// A pinned cell that holds another tenant does not start (sprint 8.3, section 5.2): after the schema check,
	// before anything listens or runs.
	switch ok, err := p.cell.start(ctx, p.firstDB()); {
	case err != nil:
		return p.fail(err)
	case !ok:
		return 1
	}
	guard, err := newGuard(cfg)
	if err != nil {
		return p.fail(err)
	}
	p.guard = guard
	defer guard.CloseIdleConnections()
	var keyMetrics atomic.Pointer[telemetry.Metrics]
	providers, err := buildKeyProviders(cfg, guard, logger, func(op string, d time.Duration) {
		if m := keyMetrics.Load(); m != nil {
			m.ObserveKeyProviderRequest(op, d)
		}
	})
	if err != nil {
		return p.fail(err)
	}
	p.kp, p.tp = providers.Provider, providers.Transit
	p.onUpgradeComplete = func() {
		if m := keyMetrics.Load(); m != nil {
			m.UpgradePending(false)
		}
	}
	if p.keys, err = vault.NewKeyring(vault.KeyringOptions{
		Provider: p.kp, DB: p.firstDB(), TTL: time.Duration(cfg.Cache.DataKeyTTL), Logger: logger,
		OnUpgradeComplete: p.onUpgradeComplete, OrganizationKeys: p.tp.OrganizationKeys(),
	}); err != nil {
		return p.fail(err)
	}
	// Nothing listens before the key service answers (sprint 12.1, section 5.10).
	kekVersion, kekActivation, err := startVault(ctx, startVaultOptions{
		Transit: p.tp, Provider: p.kp, Gateway: p.gatewayDB, Admin: p.adminDB, Worker: p.workerDB, Logger: logger,
		StartTimeout: time.Duration(cfg.Vault.KEK.Transit.StartTimeout),
	})
	if err != nil {
		return p.fail(err)
	}
	unwrapVersions := 0
	if providers.Local != nil {
		unwrapVersions = len(providers.Local.Versions())
		if cfg.Vault.KEK.Provider == "local" {
			unwrapVersions--
		}
	}
	if p.tp != nil && cfg.Vault.KEK.Provider == "local" {
		unwrapVersions += p.tp.Info().Newest - p.tp.Info().Oldest + 1
	}
	logger.Info("vault ready", "kek_provider", p.kp.Name(), "kek_version", kekVersion, "kek_activation", kekActivation,
		"kek_unwrap_versions", unwrapVersions, "kek_unwrap_provider", providers.UnwrapOnly)
	if providers.UnwrapOnly != "" {
		pctx, pcancel := context.WithTimeout(ctx, 30*time.Second)
		inUse, perr := vault.ProvidersInUse(pctx, p.firstDB())
		pcancel()
		if perr == nil && !inUse[providers.UnwrapOnly] {
			logger.Info("key provider no longer needed", "kek_provider", providers.UnwrapOnly)
		}
	}
	if p.zones, err = limits.NewZones(cfg.Limits.Location); err != nil {
		return p.fail(err)
	}
	// The horizon is longer than any request lives from its start to the hand-over of its record.
	p.horizon = time.Duration(cfg.Limits.RequestBodyReadTimeout) + time.Duration(cfg.Limits.MaxRequestDuration) + 2*time.Minute
	p.fetchPrices = func(ctx context.Context, u string) ([]byte, error) {
		return catalog.Fetch(ctx, u, catalog.FetchOptions{Transport: guard.Transport(false)})
	}
	if err := p.setupTokens(); err != nil {
		return p.fail(err)
	}
	// One resource for every signal of this process (one service.instance.id), with the roles it has.
	attrs := maps.Clone(cfg.Telemetry.ResourceAttributes)
	if attrs == nil {
		attrs = map[string]string{}
	}
	attrs["pandokos.process.roles"] = roles.String()
	p.resource, err = telemetry.NewResource(attrs, buildinfo.Version)
	if err != nil {
		return p.fail(err)
	}
	if err := p.setupRecognizer(func() *telemetry.Metrics { return keyMetrics.Load() }); err != nil {
		return p.fail(err)
	}
	if err := p.registerModules(); err != nil {
		return p.fail(err)
	}
	if roles.Has(config.RoleGateway) {
		if err := p.setupGateway(); err != nil {
			return p.fail(err)
		}
	}
	if roles.Has(config.RoleAdmin) {
		if err := p.setupAdmin(); err != nil {
			return p.fail(err)
		}
	}
	// Traces: the collector's headers are secrets, revealed here and nowhere else.
	tracesOpts := telemetry.TracesOptions{
		Endpoint:    cfg.Telemetry.OTLP.ParsedEndpoint,
		Timeout:     time.Duration(cfg.Telemetry.OTLP.Timeout),
		SampleRatio: cfg.Telemetry.Traces.SampleRatio,
		Resource:    p.resource,
		Logger:      logger,
	}
	if cfg.Telemetry.OTLP.ParsedEndpoint != nil {
		tracesOpts.Transport = guard.Transport(true)
		tracesOpts.Headers = collectorHeaders(cfg)
	}
	traces, err := telemetry.NewTraces(tracesOpts)
	if err != nil {
		return p.fail(err)
	}
	if err := p.setupCounters(); err != nil {
		return p.fail(err)
	}
	if p.counters != nil {
		defer p.counters.client.Close() // a second Close after leave is harmless
	}
	if roles.Has(config.RoleWorker) {
		if err := p.setupWorker(); err != nil {
			return p.fail(err)
		}
	}
	if roles.Has(config.RoleGateway) {
		if err := p.finishGateway(); err != nil {
			return p.fail(err)
		}
	}
	p.registerSources()
	// Metrics: the sources read the components' snapshots at each collection.
	metricsOpts := telemetry.MetricsOptions{
		Resource:       p.resource,
		Endpoint:       cfg.Telemetry.OTLP.ParsedEndpoint,
		OTLP:           cfg.Telemetry.Metrics.OTLP,
		Timeout:        time.Duration(cfg.Telemetry.OTLP.Timeout),
		Interval:       time.Duration(cfg.Telemetry.Metrics.ExportInterval),
		Prometheus:     cfg.Telemetry.Metrics.Prometheus,
		ServiceVersion: buildinfo.Version,
		Logger:         logger,
		Sources:        p.sources,
	}
	if cfg.Telemetry.OTLP.ParsedEndpoint != nil {
		metricsOpts.Transport = guard.Transport(true)
		metricsOpts.Headers = collectorHeaders(cfg)
	}
	metrics, err := telemetry.NewMetrics(metricsOpts)
	if err != nil {
		return p.fail(err)
	}
	if p.wk != nil {
		p.wk.eventRelay.OnDelivery = metrics.ObserveEventDelivery
		p.wk.orgRelay.OnEvent = metrics.OrganizationEvent
		p.wk.rewrapper.OnInstallationKeys = func(n int64) {
			metrics.UpgradePending(false) // the pass only counts after the upgrade is complete
			metrics.InstallationDataKeys(n)
		}
		p.wk.rewrapper.OnOrganizationKeysPending = metrics.OrganizationKeysPending
	}
	pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
	if complete, err := p.keys.UpgradeComplete(pctx); err == nil { // a database that does not answer leaves M78 absent
		metrics.UpgradePending(!complete)
	}
	pcancel()
	keyMetrics.Store(metrics)
	p.signals.Store(&processSignals{metrics: metrics, tracer: traces.Provider()})
	p.cell.metrics.Store(metrics)
	if p.counters != nil {
		p.counters.observer.m.Store(metrics)
	}

	so := server.Options{
		Config: cfg, Logger: logger,
		NoInference: !roles.Has(config.RoleGateway), NoAdmin: !roles.Has(config.RoleAdmin),
		HealthMetricsHandler: metrics.Handler(),
		// The health listener closes last: after the flush below (sprint 8.2, section 5.3).
		CallerClosesHealth: true,
	}
	if p.gw != nil {
		p.gatewayOptions(&so, metrics, traces.Provider())
		if err := p.brokerOptions(&so, metrics, traces.Provider()); err != nil {
			return p.fail(err)
		}
	}
	if p.adm != nil {
		so.Admin = p.adm.handler
		so.MetricsHandler, so.MetricsAuth = metrics.Handler(), gatewayAuth{p.adm.auth}
	}
	srv, err := server.New(so)
	if err != nil {
		return p.fail(err)
	}
	p.server.Store(srv)
	for _, db := range p.pools {
		srv.Health().AddCheck("database-"+string(db.Role()), db.Ready)
	}
	if p.cell.pinned() {
		srv.Health().AddCheck("cell", p.cell.ready)
	}
	if p.gw != nil {
		srv.Health().AddCheck("ledger", p.gw.writer.Ready)
	}
	if p.counters != nil {
		srv.Health().AddCheck("counter-store", p.counters.ready())
		if gate := p.loaderGate(); gate != nil {
			srv.Health().AddCheck("counter-loader", gate)
		}
		// One attempt (the first heartbeat and its reads), bounded by connect_timeout as a whole, before anything
		// listens: an unreachable store does not stop the start, the breaker is open and the rules of
		// limits.on_store_failure apply (sprint 8.1, section 5.13).
		p.counters.connectOnce(ctx)
	}
	if p.wk != nil {
		p.prepareWorker(ctx)
		p.importPrices(ctx)
	}
	if err := srv.Listen(); err != nil {
		return p.fail(err)
	}
	defer srv.CloseHealth()

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A second signal terminates the process with the Go default behaviour.
	context.AfterFunc(sigCtx, stop)

	// The jobs stop with the process, except those the flush needs, which stop after it. A process with no
	// traffic listener has nothing to drain: its jobs end with the signal (section 5.4).
	jobsParent := ctx
	if !roles.Has(config.RoleGateway) && !roles.Has(config.RoleAdmin) {
		jobsParent = sigCtx
	}
	background, stopBackground := context.WithCancel(jobsParent)
	defer stopBackground()
	p.bind(background, context.WithoutCancel(ctx))
	p.reg.start()
	p.run(jobEvery, "Schema watch", p.watchSchema)
	if p.cell.pinned() {
		p.run(jobEvery, "cell-pin-check", p.cell.run(p.firstDB()))
	}
	p.survivesSignal("Ledger writer", "Limit events", "Unlimited-traffic audit")
	defer p.stopSurvivors()
	if p.tp != nil {
		p.run(jobEvery, "Key service token renewal", p.tp.Run)
	}
	if p.recognizer != nil {
		p.run(jobEvery, "Recognizer probe", p.recognizer.probe)
	}
	if p.adm != nil {
		p.startAdmin(ctx)
	}
	if p.gw != nil {
		p.startGateway()
	}
	if p.wk != nil {
		p.startWorker()
	}
	if p.counters != nil {
		if roles.Has(config.RoleGateway) {
			p.run(jobGateway, "Counter store heartbeat", p.counters.shared.Run)
		} else {
			p.run(jobWorker, "Counter store heartbeat", p.counters.shared.Run)
		}
	}

	serveErr := srv.Serve(sigCtx)

	// Every handler has recorded: write what is queued and flush the spans, together, within
	// ledger.shutdown_flush_timeout (OPS-12).
	flushDeadline := time.Now().Add(time.Duration(cfg.Ledger.ShutdownFlushTimeout))
	flushCtx, flushCancel := context.WithDeadline(context.WithoutCancel(ctx), flushDeadline)
	var unwritten int
	steps := []func(){
		func() { _ = traces.Shutdown(flushCtx) },
		func() { _ = metrics.Shutdown(flushCtx) },
	}
	if p.gw != nil {
		steps = append(steps, func() { unwritten = p.gw.writer.Close(flushCtx) })
		if p.protection != nil {
			// What is queued of the text of calls is sent while the flush lasts; what is left is lost.
			steps = append(steps, func() { p.protection.out.Close(flushCtx) })
		}
	}
	p.parallel(steps...)
	if p.gw != nil {
		// Then the limit events, with what is left of the flush deadline (at least one second).
		p.flushGateway(ctx, flushDeadline)
	}
	flushCancel()
	if p.gw != nil {
		logger.Info("ledger flushed", "unwritten", unwritten)
	}
	// The loops stop first, or a heartbeat would register this instance again; then the instance leaves the
	// members, with one second (the member lifetime removes one that could not). A process that only runs jobs
	// leaves within 10 seconds: what has not returned by then is left behind, and said so.
	stopBackground()
	if !roles.Has(config.RoleGateway) && !roles.Has(config.RoleAdmin) {
		if !p.waitFor(workerStopTimeout) {
			logger.Warn("shutdown complete", "forced", true, "duration_ms", workerStopTimeout.Milliseconds())
		}
	} else {
		p.waitJobs()
	}
	if p.counters != nil {
		p.counters.leave(ctx)
	}

	if serveErr != nil {
		return p.fail(serveErr)
	}
	return 0
}

// workerStopTimeout is how long a process with no traffic listener waits for its jobs after the signal.
const workerStopTimeout = 10 * time.Second

// collectorHeaders reveals the headers of the collector: the one place they are read.
func collectorHeaders(cfg *config.Config) map[string]string {
	h := make(map[string]string, len(cfg.Telemetry.OTLP.Headers))
	for name, v := range cfg.Telemetry.OTLP.Headers {
		h[name] = v.Reveal()
	}
	return h
}

// openPools opens the pool of each role of the process, in the order gateway, admin, worker, and checks each.
func (p *process) openPools(ctx context.Context) error {
	cfg := p.cfg
	ms, err := module.Migrations(p.modules)
	if err != nil {
		return err
	}
	for _, r := range []struct {
		role store.Role
		r    config.Role
		c    config.DatabaseRole
		dst  **store.DB
	}{
		{store.RoleGateway, config.RoleGateway, cfg.Database.Gateway, &p.gatewayDB},
		{store.RoleAdmin, config.RoleAdmin, cfg.Database.Admin, &p.adminDB},
		{store.RoleWorker, config.RoleWorker, cfg.Database.Worker, &p.workerDB},
	} {
		if !p.roles.Has(r.r) {
			continue
		}
		db, err := store.Open(store.Options{
			Conn: connOptions(cfg, r.c.User, r.c.Password), Role: r.role,
			MaxConns: r.c.MaxConnections, Migrations: ms, Pin: cfg.Pin(), OnPinRefusal: p.cell.refused,
			// A newer schema that declares this binary may run on it (section 5.9): a roll-out is under way.
			OnSchemaAhead: func(ahead, binary int) {
				p.logger.Info("schema ahead of this binary", "role", string(r.role), "schema_version", binary+ahead, "binary_schema_version", binary)
			},
		})
		if err != nil {
			return err
		}
		p.pools = append(p.pools, db)
		*r.dst = db
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = db.Check(cctx)
		cancel()
		if err != nil {
			return err
		}
		p.logger.Info("database ready", "role", string(r.role), "schema_version", len(ms)+db.SchemaAhead())
	}
	return nil
}

// closePools closes the pools that were opened.
func (p *process) closePools() {
	for _, db := range p.pools {
		db.Close()
	}
}

// firstDB is a pool for what any role may read: the admin's, else the worker's, else the gateway's.
func (p *process) firstDB() *store.DB {
	for _, db := range []*store.DB{p.adminDB, p.workerDB, p.gatewayDB} {
		if db != nil {
			return db
		}
	}
	return nil
}

// setupTokens builds the cache of issuer keys for the roles that authenticate tokens: the gateway always, the
// administration listener when tokens.admin_listener is set. With both roles it is one cache.
func (p *process) setupTokens() error {
	cfg := p.cfg
	adminTokens := p.roles.Has(config.RoleAdmin) && cfg.Tokens.AdminListener
	if !cfg.Tokens.Enabled || (!p.roles.Has(config.RoleGateway) && !adminTokens) {
		return nil
	}
	// Keys of token issuers are fetched here and nowhere else, through the egress guard.
	keys, err := jwks.New(jwks.Options{
		Transport:          p.guard.Transport,
		PrivateHosts:       cfg.Tokens.PrivateHosts,
		FetchTimeout:       time.Duration(cfg.Tokens.JWKS.FetchTimeout),
		RefreshInterval:    time.Duration(cfg.Tokens.JWKS.RefreshInterval),
		MinRefetchInterval: time.Duration(cfg.Tokens.JWKS.MinRefetchInterval),
		MaxStale:           time.Duration(cfg.Tokens.JWKS.MaxStale),
		Logger:             p.logger,
	})
	if err != nil {
		return err
	}
	p.keyCache = keys
	p.tokens = authn.TokenOptions{
		Keys: keys, MaxBytes: cfg.Tokens.MaxTokenBytes,
		ClockSkew: time.Duration(cfg.Tokens.ClockSkew), MaxLifetime: time.Duration(cfg.Tokens.MaxLifetime),
	}
	return nil
}

// setupCounters builds the counters a request is held against: in this process, or, with limits.store.kind
// valkey, in the store every instance shares. Only the roles that use them (gateway, worker) have them.
func (p *process) setupCounters() error {
	cfg := p.cfg
	if !p.roles.Has(config.RoleGateway) && !p.roles.Has(config.RoleWorker) {
		return nil
	}
	if cfg.Limits.Store.Kind != "valkey" {
		memory, err := limits.NewMemory(limits.MemoryOptions{Logger: p.logger, Events: p.eventSink, Horizon: p.horizon})
		if err != nil {
			return err
		}
		p.memory, p.limitsStore = memory, memory
		return nil
	}
	counters, err := newCounterStore(counterStoreOptions{
		Config: cfg, Logger: p.logger, Events: p.eventSink, Horizon: p.horizon,
		Pending: p.pending, Instance: telemetry.InstanceID(p.resource), Roles: p.roles,
	})
	if err != nil {
		return err
	}
	p.counters = counters
	if counters.fallback != nil {
		p.limitsStore = counters.fallback
	}
	return nil
}

// registerSources registers the metric sources that belong to no one role, or to two: the roles' own were
// registered by their files. A source of a role the process does not have stays nil, and telemetry omits it.
func (p *process) registerSources() {
	s := &p.sources
	s.Egress = egressSource(p.guard)
	if l := &p.cfg.Listeners; l.Inference.TLS.Certificate != nil || l.Admin.TLS.Certificate != nil {
		s.ListenerCertificates = listenerCertificatesSource(&p.server)
	}
	if p.counters != nil {
		s.Store = p.counters.source()
	}
	s.Schema = p.schemaSource()
	s.Cell = p.cell.source()
	if p.tp != nil {
		s.KeyProvider = keyProviderSource(p.tp)
	}
	if p.keyCache != nil {
		s.JWKS = jwksSource(p.keyCache)
	}
	var rules *limits.RuleCache
	var events *limits.EventWriter
	if p.gw != nil {
		rules, events = p.gw.rules, p.gw.events
	}
	if p.gw != nil || p.wk != nil {
		s.Limits = limitsSource(p.counters.view(p.memory), p.reconciler, events, rules)
	}
	var rollup *reports.Rollup
	var retention *reports.Retention
	var janitor *outbox.Janitor
	if p.wk != nil {
		rollup, retention, janitor = p.wk.rollup, p.wk.retention, p.wk.eventJanitor
	}
	var handler *admin.Handler
	if p.adm != nil {
		handler = p.adm.handler
	}
	if p.wk != nil || p.adm != nil {
		s.Reports = reportsSource(rollup, retention, janitor, handler)
	}
}

// stopSurvivors stops the jobs that outlive the signal, last started first.
func (p *process) stopSurvivors() {
	for _, n := range []string{"Unlimited-traffic audit", "Limit events", "Ledger writer"} {
		p.stop(n)
	}
}

// refreshStartDelay is the wait before the first price refresh: one minute, or the value of the
// test-only variable PANDOKOS_TEST_REFRESH_DELAY (a Go duration). The variable is not a
// configuration key; it shortens that one wait and nothing else.
func refreshStartDelay(environ []string) time.Duration {
	for i := len(environ) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(environ[i], "PANDOKOS_TEST_REFRESH_DELAY="); ok {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				return d
			}
			break
		}
	}
	return time.Minute
}

// schemaWatchEvery is how often a process looks at the ledger by itself; the readiness probe does it too, but a
// process whose health listener nobody probes must still see a schema that moves ahead of it (section 5.9).
const schemaWatchEvery = 5 * time.Second

// watchSchema runs each pool's readiness check until ctx ends: it is what logs "schema ahead of this binary"
// in a process that was running when a compatible migration was applied.
func (p *process) watchSchema(ctx context.Context) {
	t := time.NewTicker(schemaWatchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, db := range p.pools {
				qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_ = db.Ready(qctx) // the verdict is /readyz's; the side effect is the line and the gauge
				cancel()
			}
		}
	}
}
