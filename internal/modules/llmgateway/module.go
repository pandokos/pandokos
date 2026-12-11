package llmgateway

import (
	"io/fs"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// Name is the name of the module: the owner of its permissions, tables and packages in the ownership map.
const Name = "llm-gateway"

// tables are the tables of the module, sorted: the ones the ownership map gives to llm-gateway.
var tables = []string{
	"limit_event",
	"limit_rule",
	"metadata_key_policy",
	"model",
	"model_tenant_grant",
	"platform_limit_rule",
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
type Options struct{}

type gateway struct{ o Options }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &gateway{o: o} }

func (*gateway) Name() string                                   { return Name }
func (*gateway) Permissions() []authz.Permission                { return perm.All() }
func (*gateway) Migrations() fs.FS                              { return nil }
func (*gateway) Tables() []string                               { return append([]string(nil), tables...) }
func (*gateway) EventTypes() []outbox.EventType                 { return events.Types() }
func (*gateway) Sections() []declare.Section                    { return nil }
func (*gateway) ExportKinds() []tenantexport.Kind               { return nil }
func (*gateway) Lifecycle() module.Lifecycle                    { return module.Lifecycle{} }
func (*gateway) Register(module.Kernel, module.Registrar) error { return nil }
