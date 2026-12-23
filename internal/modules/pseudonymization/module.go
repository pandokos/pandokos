package pseudonymization

import (
	"io/fs"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/migrations"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/perm"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// Name is the name of the module: the owner of its packages in the ownership map.
const Name = "pseudonymization"

// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// Recognizer is the client of the installation's recognizer; nil when there is none.
	Recognizer *recognizer.Client
}

type pseudonymization struct{ recognizer *recognizer.Client }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &pseudonymization{recognizer: o.Recognizer} }

func (*pseudonymization) Name() string                    { return Name }
func (*pseudonymization) Permissions() []authz.Permission { return perm.All() }
func (*pseudonymization) Roles() []authz.Role             { return authz.RolesOf(Name) }
func (*pseudonymization) Migrations() fs.FS               { return migrations.FS() }
func (*pseudonymization) Tables() []string {
	return []string{"pseudonymization_counter", "pseudonymization_entry", "pseudonymization_person",
		"pseudonymization_person_entry", "pseudonymization_scope", "pseudonymization_settings"}
}
func (*pseudonymization) EventTypes() []outbox.EventType   { return nil }
func (*pseudonymization) Sections() []declare.Section      { return nil }
func (*pseudonymization) ExportKinds() []tenantexport.Kind { return nil }
func (*pseudonymization) Lifecycle() module.Lifecycle      { return module.Lifecycle{} }

// Register gives the administration API the operations of the module. Until a store of the vault is given to them
// they answer that they are unavailable.
func (m *pseudonymization) Register(k module.Kernel, r module.Registrar) error {
	if k.Admin == nil {
		return nil
	}
	db := k.Admin.DB()
	r.Admin(psadmin.New(psadmin.Options{Logger: k.Admin.Logger(), Recognizer: m.recognizer, Lists: names.Load(),
		Upgraded: db.UpgradeCompleted, InTenant: db.WithTenant}).Part())
	return nil
}
