package llmgateway

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/governance"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwmove"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/migrations"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// Name is the name of the module: the owner of its permissions, tables and packages in the ownership map.
const Name = "llm-gateway"

// tables are the tables of the module, sorted: the ones the ownership map gives to llm-gateway.
var tables = []string{
	"governance_state",
	"limit_event",
	"limit_rule",
	"metadata_key_policy",
	"model",
	"model_organization_grant",
	"model_tenant_grant",
	"organization_limit_rule",
	"organization_limit_setting",
	"platform_limit_rule",
	"platform_organization_limit",
	"price_import",
	"price_rate",
	"price_version",
	"provider",
	"provider_credential",
	"provider_endpoint",
	"tenant_model_restriction",
	"tenant_price_rate",
	"tenant_price_version",
	"usage_record",
	"usage_record_default",
	"usage_rollup",
	"usage_rollup_state",
}

// Options are what the module takes from the process that builds it: plain values and the module's own
// components, never a configuration. Later parts of sprint 14.3 give it fields.
type Options struct {
	// Snapshot is the embedded price dataset (genaiprices.Snapshot), the source of a price import with
	// source embedded.
	Snapshot []byte
	// Refresh configures the download of the price dataset.
	Refresh gwadmin.RefreshOptions
	// OnUnknownPrice is limits.on_unknown_price: "refuse", the default, or "allow".
	OnUnknownPrice string
	// Zones gives the calendar of each tenant's zone.
	Zones *limits.Zones
	// Ledger reads the usage of the current periods for the capability check: the composition root builds it
	// over the admin role's pool (required when the process has the admin role).
	Ledger limits.Ledger
	// OrganizationLedger reads the sum of the usage of the tenants of an organization for the capability check
	// (required when the process has the admin role).
	OrganizationLedger limits.Ledger
}

// validationTimeout bounds the presentation of a credential to its provider for validate: true.
const validationTimeout = 10 * time.Second

// credentialDomain is the key domain of the provider credentials the module seals.
var credentialDomain = func() vault.Domain {
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		panic(err)
	}
	return d
}()

type gateway struct{ o Options }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &gateway{o: o} }

func (*gateway) Name() string                     { return Name }
func (*gateway) Permissions() []authz.Permission  { return perm.All() }
func (*gateway) Roles() []authz.Role              { return authz.RolesOf(Name) }
func (*gateway) Migrations() fs.FS                { return migrations.FS() }
func (*gateway) Tables() []string                 { return append([]string(nil), tables...) }
func (*gateway) EventTypes() []outbox.EventType   { return events.Types() }
func (*gateway) Sections() []declare.Section      { return gwdeclare.Sections() }
func (*gateway) ExportKinds() []tenantexport.Kind { return slices.Clone(exportKinds) }
func (*gateway) Lifecycle() module.Lifecycle {
	return module.Lifecycle{Erase: eraseOrganizationLimits, Move: gwmove.Part(), Convert: convertGovernance}
}

// eraseOrganizationLimits removes the ceilings of an organization that name the tenant of the session: the shared
// history of the erasure does not know the table, and a tenant has a handful of them.
func eraseOrganizationLimits(ctx context.Context, tx store.Tx, _ int) (int64, error) {
	_, err := queries.New(tx).DeleteOrganizationLimitsOfTenant(ctx)
	return 0, err
}

// convertGovernance is the module's conversion of v0.4 grants and ceilings.
func convertGovernance(ctx context.Context, tx store.Tx) (string, bool, error) {
	c, err := governance.Convert(ctx, tx)
	return c.Summary(), c.Complete, err
}

// Register builds the module's administration part when the process has the admin role: its handlers over
// the kit, a sealer in the module's key domain, a validator over the egress guard, and a ledger over the
// admin pool.
func (g *gateway) Register(k module.Kernel, r module.Registrar) error {
	if db := k.DB[module.RoleWorker]; db != nil {
		job := &governance.Job{DB: db, Log: k.Logger}
		r.Job(module.RoleWorker, "governance", job.Run)
	}
	if k.Admin == nil {
		return nil
	}
	sealer, err := vault.NewSealer(k.Keys, credentialDomain)
	if err != nil {
		return err
	}
	h, err := gwadmin.New(gwadmin.Options{
		Base: k.Admin, Sealer: sealer,
		Validator: credentials.NewValidator(k.Egress.Transport(false), k.Egress.Transport(true), validationTimeout),
		Snapshot:  g.o.Snapshot, Refresh: g.o.Refresh, OnUnknownPrice: g.o.OnUnknownPrice, Zones: g.o.Zones,
		Ledger: g.o.Ledger, OrganizationLedger: g.o.OrganizationLedger,
	})
	if err != nil {
		return fmt.Errorf("administration: %w", err)
	}
	r.Admin(h.Part())
	return nil
}
