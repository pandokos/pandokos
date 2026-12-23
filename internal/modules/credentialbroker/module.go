package credentialbroker

import (
	"io/fs"
	"net/netip"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/cbadmin"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/cbdeclare"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/events"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/migrations"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
)

// Name is the name of the module: the owner of its permissions, tables and packages in the ownership map.
const Name = "credential-broker"

// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// PrivateNetworks are credential-broker.private_networks: the networks a private connection may reach.
	PrivateNetworks []netip.Prefix
	// RedirectURI is where a consent returns (config.CredentialBroker.RedirectURI); empty, no consent can be started.
	RedirectURI string
	// CallRecordRetention is credential-broker.call.record_retention: how long the records of calls are kept.
	CallRecordRetention time.Duration
}

type broker struct{ o Options }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &broker{o: o} }

func (*broker) Name() string                    { return Name }
func (*broker) Permissions() []authz.Permission { return perm.All() }
func (*broker) Roles() []authz.Role             { return authz.RolesOf(Name) }
func (*broker) Migrations() fs.FS               { return migrations.FS() }
func (*broker) Tables() []string {
	return []string{"connection", "connection_call", "connection_consent", "connection_credential", "connection_grant",
		"connection_revocation", "connection_service_account", "organization_oauth_application"}
}
func (*broker) EventTypes() []outbox.EventType { return outbox.ReadTypes(events.FS) }
func (*broker) Sections() []declare.Section    { return cbdeclare.Sections() }
func (*broker) ExportKinds() []tenantexport.Kind {
	return append([]tenantexport.Kind(nil), exportKinds...)
}
func (*broker) Lifecycle() module.Lifecycle {
	return module.Lifecycle{Erase: erase, Move: movePart()}
}

// Register registers the hygiene of consents for the worker role and the administration of connections for the
// admin role. It never holds an unsealer: nothing that it registers opens a credential.
func (b *broker) Register(k module.Kernel, r module.Registrar) error {
	if db := k.DB[module.RoleWorker]; db != nil {
		job := hygiene{db: db, log: k.Logger}
		r.Job(module.RoleWorker, "Connection hygiene", job.run)
		records := &callRetention{db: db, log: k.Logger, keep: b.o.CallRecordRetention}
		r.Job(module.RoleWorker, "Connection call retention", records.Run)
	}
	if k.Admin == nil {
		return nil
	}
	sealer, err := vault.NewSealer(k.Keys, connection.CredentialDomain())
	if err != nil {
		return err
	}
	r.Admin(cbadmin.New(cbadmin.Options{Base: k.Admin, Sealer: sealer, PrivateNetworks: b.o.PrivateNetworks, Keys: k.Keys,
		Consent: cbadmin.ConsentOptions{RedirectURI: b.o.RedirectURI}}).Part())
	return nil
}
