package pseudonymization

import (
	"io/fs"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// Name is the name of the module: the owner of its packages in the ownership map.
const Name = "pseudonymization"

// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// Recognizer is the client of the installation's recognizer; nil when there is none. Nothing calls it yet.
	Recognizer *recognizer.Client
}

type pseudonymization struct{ recognizer *recognizer.Client }

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &pseudonymization{recognizer: o.Recognizer} }

func (*pseudonymization) Name() string                                   { return Name }
func (*pseudonymization) Permissions() []authz.Permission                { return nil }
func (*pseudonymization) Roles() []authz.Role                            { return nil }
func (*pseudonymization) Migrations() fs.FS                              { return nil }
func (*pseudonymization) Tables() []string                               { return nil }
func (*pseudonymization) EventTypes() []outbox.EventType                 { return nil }
func (*pseudonymization) Sections() []declare.Section                    { return nil }
func (*pseudonymization) ExportKinds() []tenantexport.Kind               { return nil }
func (*pseudonymization) Lifecycle() module.Lifecycle                    { return module.Lifecycle{} }
func (*pseudonymization) Register(module.Kernel, module.Registrar) error { return nil }
