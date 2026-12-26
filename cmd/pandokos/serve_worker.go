package main

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/buildinfo"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/lifecycle"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/orgjob"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/ledger"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/reports"
)

// workerParts are the components of the worker role: the jobs that keep the installation's rows in order. A
// worker has no listener. Everything here uses the worker role's database pool.
type workerParts struct {
	partitioner   *ledger.Partitioner
	rollup        *reports.Rollup
	rewrapper     *vault.Rewrapper
	organizations *orgjob.Job
	authorities   *authn.AuthorityWatch
	deleter       *lifecycle.Deleter
	retention     *reports.Retention
	eventRelay    *outbox.Relay
	eventJanitor  *outbox.Janitor
	orgRelay      *outbox.OrganizationRelay
	refresher     *catalog.Refresher // nil while pricing.refresh.enabled is false
	loadServer    *limits.LoadServer // nil with limits.store.kind memory
	relayKeys     *vault.Keyring     // the relay's keyring when it is not p.keys (the key service is Transit)
}

// setupWorker builds the worker's components. It runs after the counter store, which the reconciler reads.
func (p *process) setupWorker() error {
	cfg, logger, db := p.cfg, p.logger, p.workerDB
	w := &workerParts{}
	p.wk = w
	reconcilerOpts := limits.ReconcilerOptions{
		Store: limits.Local(p.memory), Ledger: &limits.OwnerLedger{Tenant: limits.NewLedger(db), Organization: limits.NewOrganizationLedger(db), Known: limits.OrganizationKnown(db)},
		Pending: p.pending, Horizon: p.horizon,
		Interval: time.Duration(cfg.Limits.ReconcileInterval), Logger: logger,
	}
	if p.counters != nil {
		reconcilerOpts.Store, reconcilerOpts.MinSafe = limits.PeriodStore(p.counters.shared), p.counters.shared.MinSafe
		if p.counters.fallback != nil {
			reconcilerOpts.Store = p.counters.fallback
		}
	}
	var err error
	if p.reconciler, err = limits.NewReconciler(reconcilerOpts); err != nil {
		return err
	}
	w.partitioner = &ledger.Partitioner{DB: db, Logger: logger}
	w.rollup = &reports.Rollup{DB: db, Interval: time.Duration(cfg.Reports.RollupInterval), Logger: logger}
	w.rewrapper = &vault.Rewrapper{DB: db, Keyring: p.keys, Logger: logger}
	w.organizations = &orgjob.Job{DB: db, AuditMonths: cfg.Retention.AuditMonths, Logger: logger, Invalidate: p.invalidateOrganization,
		AfterErasures: func(ctx context.Context) error {
			_, nerr := p.keys.CheckOrganizationKeyNames(ctx)
			_, err := p.keys.DestroyOrganizationTransitKeys(ctx, 50)
			return errors.Join(nerr, err)
		}}
	w.authorities = &authn.AuthorityWatch{DB: db, Logger: logger}
	w.deleter = &lifecycle.Deleter{DB: db, Interval: time.Duration(cfg.TenantDeletion.Interval), Logger: logger, Erasers: erasers(p.modules)}
	w.retention = &reports.Retention{DB: db, UsageMonths: cfg.Retention.UsageMonths, AuditMonths: cfg.Retention.AuditMonths, Unset: cfg.Retention.Unset, Logger: logger}
	relayKeys := p.keys
	if p.tp != nil {
		// The relay opens the same secrets again and again: through a cache of unwrapped keys.
		cache, err := vault.NewUnwrapCache(p.kp, time.Duration(cfg.Cache.DataKeyTTL), nil)
		if err != nil {
			return err
		}
		if relayKeys, err = vault.NewKeyring(vault.KeyringOptions{Provider: cache, DB: db, TTL: time.Duration(cfg.Cache.DataKeyTTL), Logger: logger, OnUpgradeComplete: p.onUpgradeComplete, OrganizationKeys: p.tp.OrganizationKeys()}); err != nil {
			return err
		}
		w.relayKeys = relayKeys
	}
	w.eventRelay = &outbox.Relay{
		DB: db, Keyring: relayKeys, Source: cfg.Events.Source,
		Deliverer: &outbox.Deliverer{
			Transport: p.guard.Transport, PrivateHosts: cfg.Events.Webhook.PrivateHosts,
			Timeout: time.Duration(cfg.Events.Delivery.Timeout), UserAgent: "pandokos/" + buildinfo.Version,
		},
		Interval: time.Duration(cfg.Events.Relay.Interval), Workers: cfg.Events.Relay.Workers, BatchSize: cfg.Events.Relay.BatchSize,
		MaxAttempts: cfg.Events.Delivery.MaxAttempts, BackoffMax: time.Duration(cfg.Events.Delivery.BackoffMax),
		Logger: logger,
	}
	w.orgRelay = &outbox.OrganizationRelay{
		DB: db, Keys: relayKeys, Deliver: w.eventRelay.Deliverer, Source: cfg.Events.Source,
		MaxAttempts: cfg.Events.Delivery.MaxAttempts, MaxBackoff: time.Duration(cfg.Events.Delivery.BackoffMax),
		Lease: w.eventRelay.Lease(), Batch: cfg.Events.Relay.BatchSize, Workers: cfg.Events.Relay.Workers,
		Interval: time.Duration(cfg.Events.Relay.Interval), Log: logger,
	}
	w.eventJanitor = &outbox.Janitor{DB: db, Retention: time.Duration(cfg.Events.Retention), UsageMonths: cfg.Retention.UsageMonths, Logger: logger}
	if cfg.Pricing.Refresh.Enabled {
		w.refresher = &catalog.Refresher{
			DB: db, Logger: logger, URL: cfg.Pricing.Refresh.ParsedURL.String(),
			Interval: time.Duration(cfg.Pricing.Refresh.Interval), FirstDelay: refreshStartDelay(p.environ),
			Fetch: p.fetchPrices,
		}
	}
	if p.counters != nil {
		popper, ok := limitsadapter.Scripter(p.counters.client).(limits.BlockingPopper)
		if !ok {
			return errors.New("the adapter of the counter store cannot pop a list")
		}
		if w.loadServer, err = limits.NewLoadServer(limits.LoadServerOptions{
			Store: p.counters.shared, Queue: popper, Reconciler: p.reconciler, Logger: logger, Observe: p.counters.observer.LoadServed,
		}); err != nil {
			return err
		}
	}
	p.sources.Events = eventsSource(w.eventRelay, w.eventJanitor)
	p.sources.Lifecycle = lifecycleSource(w.deleter, w.rewrapper)
	p.sources.IssuerAuthorities = issuerAuthoritiesSource(w.authorities)
	return nil
}

// prepareWorker does what the worker does before the process listens: the partitions, and the price import.
// A failure to create the partitions is a warning: the keeper retries, and rows whose month has no partition
// land in the default one.
func (p *process) prepareWorker(ctx context.Context) {
	if err := ensurePartitions(ctx, p.wk.partitioner); err != nil {
		p.wk.partitioner.Warn(err)
	}
}

// importPrices is the import at start (pricing.import_at_start).
func (p *process) importPrices(ctx context.Context) {
	if !p.cfg.Pricing.ImportAtStart {
		return
	}
	ictx, icancel := context.WithTimeout(ctx, 60*time.Second)
	catalog.ImportAtStart(ictx, p.workerDB, p.logger)
	icancel()
}

// startWorker starts the jobs of the worker role.
func (p *process) startWorker() {
	w, cfg, logger := p.wk, p.cfg, p.logger
	p.run(jobWorker, "Partitions", w.partitioner.Run)
	p.run(jobWorker, "Usage rollup", w.rollup.Run)
	p.run(jobWorker, "Retention", w.retention.Run)
	p.run(jobWorker, "Re-wrap", w.rewrapper.Run)
	p.run(jobWorker, "Organizations", w.organizations.Run)
	p.run(jobWorker, "Issuer authorities", w.authorities.Run)
	logger.Info("event relay ready", "interval", time.Duration(cfg.Events.Relay.Interval).String(), "workers", cfg.Events.Relay.Workers,
		"batch_size", cfg.Events.Relay.BatchSize, "max_attempts", cfg.Events.Delivery.MaxAttempts, "retention", time.Duration(cfg.Events.Retention).String())
	p.run(jobWorker, "Event relay", w.eventRelay.Run)
	p.run(jobWorker, "Organization event relay", w.orgRelay.Run)
	p.run(jobWorker, "Event retention", w.eventJanitor.Run)
	logger.Info("tenant deletion ready", "grace_period", time.Duration(cfg.TenantDeletion.GracePeriod).String(), "interval", time.Duration(cfg.TenantDeletion.Interval).String())
	p.run(jobWorker, "Tenant deletion", w.deleter.Run)
	p.run(jobWorker, "Limit reconciler", p.reconciler.Run)
	if w.loadServer != nil {
		p.run(jobWorker, "Counter load server", w.loadServer.Run)
	}
	if w.refresher != nil {
		p.run(jobWorker, "Price refresh", w.refresher.Run)
	}
}

// invalidateOrganization makes the keyrings of this process forget the keys of an organization: the keyring of
// the seals and the one of the event relay. A process that runs neither the gateway nor the worker role has no
// listener to call it: it relies on the lifetime of its cache (cache.data_key_ttl) and on the check of the retired
// row, which no cached key survives.
func (p *process) invalidateOrganization(org organization.ID) {
	p.keys.Invalidate(org)
	if p.wk != nil && p.wk.relayKeys != nil {
		p.wk.relayKeys.Invalidate(org)
	}
}
