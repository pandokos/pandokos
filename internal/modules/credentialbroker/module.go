package credentialbroker

import (
	"io/fs"
	"net/netip"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/migrations"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
)

// Name is the name of the module: the owner of its permissions, tables and packages in the ownership map.
const Name = "credential-broker"

// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// PrivateNetworks are credential-broker.private_networks: the networks a private connection may reach.
	PrivateNetworks []netip.Prefix
}

type broker struct{ o Options }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &broker{o: o} }

func (*broker) Name() string                    { return Name }
func (*broker) Permissions() []authz.Permission { return perm.All() }
func (*broker) Migrations() fs.FS               { return migrations.FS() }
func (*broker) Tables() []string {
	return []string{"connection", "connection_credential", "connection_service_account"}
}
func (*broker) EventTypes() []outbox.EventType   { return nil }
func (*broker) Sections() []declare.Section      { return nil }
func (*broker) ExportKinds() []tenantexport.Kind { return nil }
func (*broker) Lifecycle() module.Lifecycle      { return module.Lifecycle{} }

// Register registers nothing yet: the module has no operation and no job.
func (*broker) Register(module.Kernel, module.Registrar) error { return nil }
