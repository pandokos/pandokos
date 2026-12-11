package main

import (
	"fmt"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// modules returns the modules of the binary, in the order that fixes the order of their migrations. It is the
// composition root: the one place of the product that names llmgateway.New (T-R138).
func modules(o llmgateway.Options) []module.Module { return []module.Module{llmgateway.New(o)} }

// moduleEventTypes returns the event types that the modules declare: those a tenant's destinations can
// subscribe to.
func moduleEventTypes(ms []module.Module) []outbox.EventType {
	var out []outbox.EventType
	for _, m := range ms {
		out = append(out, m.EventTypes()...)
	}
	return out
}

// loadMigrations returns the kernel's migrations and the modules' as the one list of this binary. The commands
// that open the database without serving build the list with the zero options: they read declarations only.
func loadMigrations() ([]migrate.Migration, error) {
	return module.Migrations(modules(llmgateway.Options{}))
}

// registerModules calls Register on each module, in the order of the list, after the pools are open and the
// key providers and the egress guard exist, and before the administration handler is built.
func (p *process) registerModules() error {
	p.reg = newRegistrar(p)
	k := module.Kernel{
		Logger: p.logger, Now: time.Now, Keys: p.kp, Egress: p.guard,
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
		base, err := admin.NewBase(admin.BaseOptions{Logger: p.logger, DB: p.adminDB, Now: time.Now})
		if err != nil {
			return err
		}
		k.Admin = base
	}
	for _, m := range p.modules {
		if err := m.Register(k, p.reg); err != nil {
			return fmt.Errorf("module %q: %w", m.Name(), err)
		}
	}
	return nil
}
