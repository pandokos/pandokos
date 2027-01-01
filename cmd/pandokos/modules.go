package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/lifecycle"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing/genaiprices"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
)

// moduleEventTypes returns the event types that the modules declare: those a tenant's destinations can
// subscribe to.
func moduleEventTypes(ms []module.Module) []outbox.EventType {
	var out []outbox.EventType
	for _, m := range ms {
		out = append(out, m.EventTypes()...)
	}
	return out
}

// moveParts returns the parts that the modules bring to the move of a tenant between cells, in the order of the
// list.
func moveParts(ms []module.Module) []move.Part {
	var out []move.Part
	for _, m := range ms {
		if part := m.Lifecycle().Move; part.Owner != "" {
			out = append(out, part)
		}
	}
	return out
}

// erasers returns the erasers that the modules bring to the deletion of a tenant, in the reverse order of the
// list: a module's rows may point at the rows of those before it.
func erasers(ms []module.Module) []lifecycle.Eraser {
	var out []lifecycle.Eraser
	for _, m := range slices.Backward(ms) {
		if erase := m.Lifecycle().Erase; erase != nil {
			out = append(out, lifecycle.Eraser{Owner: m.Name(), Erase: erase})
		}
	}
	return out
}

// loadMigrations returns the kernel's migrations and the modules' as the one list of this binary. The commands
// that open the database without serving build the list with the zero options: they read declarations only.
func loadMigrations() ([]migrate.Migration, error) {
	return module.Migrations(composition.Declared())
}

// moduleOptions are the modules' settings, read from the configuration and the components of the process.
func (p *process) moduleOptions() composition.Options {
	cfg := p.cfg
	o := llmgateway.Options{Snapshot: genaiprices.Snapshot(), OnUnknownPrice: cfg.Limits.OnUnknownPrice, Zones: p.zones}
	if p.roles.Has(config.RoleAdmin) {
		// The capability check reads the ledger with the admin role's own grant, in every topology (design D-4).
		o.Ledger = limits.NewLedger(p.adminDB)
		o.OrganizationLedger = limits.NewOrganizationLedger(p.adminDB)
	}
	if cfg.Pricing.Refresh.Enabled {
		o.Refresh = gwadmin.RefreshOptions{Enabled: true, URL: cfg.Pricing.Refresh.ParsedURL.String(), Fetch: p.fetchPrices}
	}
	ps := pseudonymization.Options{DataKeyTTL: time.Duration(cfg.Cache.DataKeyTTL)}
	// A destination of the text export may be private where one of an event may.
	ps.ExportPrivateHosts = cfg.Events.Webhook.PrivateHosts
	if p.recognizer != nil {
		ps.Recognizer, ps.Catalogues = p.recognizer.client, p.recognizer.client
	}
	return composition.Options{Pseudonymization: ps, Gateway: o, Broker: credentialbroker.Options{PrivateNetworks: cfg.CredentialBroker.PrivateNetworks, RedirectURI: cfg.CredentialBroker.RedirectURI(),
		CallRecordRetention: time.Duration(cfg.CredentialBroker.Call.RecordRetention)}}
}

// registerModules calls Register on each module, in the order of the list, after the pools are open and the
// key providers and the egress guard exist, and before the administration handler is built.
func (p *process) registerModules() error {
	// The list declared the same at start; this one has the settings that the components of the process give.
	p.modules = composition.Modules(p.moduleOptions())
	p.reg = newRegistrar(p)
	k := module.Kernel{
		Logger: p.logger, Now: time.Now, Keys: p.keys, Egress: p.guard, Telemetry: p.telemetry,
		DB: map[module.Role]*store.DB{},
	}
	for _, r := range []struct {
		role module.Role
		cfg  config.Role
		db   *store.DB
	}{
		{module.RoleGateway, config.RoleGateway, p.gatewayDB},
		{module.RoleAdmin, config.RoleAdmin, p.adminDB},
		{module.RoleWorker, config.RoleWorker, p.workerDB},
	} {
		if p.roles.Has(r.cfg) {
			k.Roles = append(k.Roles, r.role)
			k.DB[r.role] = r.db
		}
	}
	if p.roles.Has(config.RoleAdmin) {
		base, err := admin.NewBase(admin.BaseOptions{
			Logger: p.logger, DB: p.adminDB, Now: time.Now, Pin: p.adminDB.Pin(), OnPinRefusal: p.cell.refused,
			DefaultCurrency: p.cfg.Pricing.DefaultCurrency, Zones: gwadmin.Zones(p.zones), PriceDetailRead: perm.PriceListRead,
		})
		if err != nil {
			return err
		}
		p.base, k.Admin = base, base
	}
	for _, m := range p.modules {
		if err := m.Register(k, p.reg); err != nil {
			return fmt.Errorf("module %q: %w", m.Name(), err)
		}
	}
	return nil
}

// moduleCache is a module that keeps in memory what a notification of the database can make stale.
type moduleCache interface {
	Invalidate(payload string)
	Flush()
}

// cachingModules are the registered modules the notification listener reaches, and the caches of the protection of
// calls.
func (p *process) cachingModules() (out []moduleCache) {
	if p.protection != nil {
		out = append(out, p.protection.gw, p.protection.store, p.protection.out)
	}
	for _, m := range p.modules {
		if c, ok := m.(moduleCache); ok {
			out = append(out, c)
		}
	}
	return out
}
