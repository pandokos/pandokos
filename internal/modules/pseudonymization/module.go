package pseudonymization

import (
	"context"
	"io/fs"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/migrations"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/perm"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psdeclare"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// Name is the name of the module: the owner of its packages in the ownership map.
const Name = "pseudonymization"

// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// Recognizer is the client of the installation's recognizer; nil when there is none.
	Recognizer *recognizer.Client
	// Asks is how the process asks it, shared with the gateway so that one limit and one memory serve both; nil: one
	// of Recognizer with the defaults.
	Asks *psgateway.Recognizer
	// Catalogues gives what the recognizer in use finds; nil: that of Recognizer.
	Catalogues psadmin.Catalogues
	// DataKeyTTL is how long an opened data key of the vault is kept in memory; 5 minutes when zero.
	DataKeyTTL time.Duration
	// ExportPrivateHosts are the hosts that may name a private address as a destination of the text export.
	ExportPrivateHosts []string
}

// pseudonymization is the module: what it declares, and the vault once Register made it.
type pseudonymization struct {
	o     Options
	vault *psstore.Store // nil until Register gives the administration API its operations
}

// New returns the module. It does no I/O; Register is where it starts.
func New(o Options) module.Module { return &pseudonymization{o: o} }

func (*pseudonymization) Name() string                    { return Name }
func (*pseudonymization) Permissions() []authz.Permission { return perm.All() }
func (*pseudonymization) Roles() []authz.Role             { return authz.RolesOf(Name) }
func (*pseudonymization) Migrations() fs.FS               { return migrations.FS() }
func (*pseudonymization) Tables() []string {
	return []string{"pseudonymization_binding", "pseudonymization_counter", "pseudonymization_entry", "pseudonymization_exempt_day",
		"pseudonymization_organization_export",
		"pseudonymization_person",
		"pseudonymization_person_entry", "pseudonymization_policy", "pseudonymization_scope", "pseudonymization_settings"}
}
func (*pseudonymization) EventTypes() []outbox.EventType   { return nil }
func (*pseudonymization) Sections() []declare.Section      { return psdeclare.Sections() }
func (*pseudonymization) ExportKinds() []tenantexport.Kind { return slices.Clone(exportKinds) }
func (*pseudonymization) Lifecycle() module.Lifecycle {
	return module.Lifecycle{Erase: psstore.EraseTenant, Move: movePart()}
}

// Register gives the administration API the operations of the module, over the vault, and the worker role the removal
// of unused entries, which reads no sealed value.
func (m *pseudonymization) Register(k module.Kernel, r module.Registrar) error {
	if db := k.DB[module.RoleWorker]; db != nil {
		r.Job(module.RoleWorker, "Pseudonymization retention", newRetention(k, db).run)
	}
	if k.Admin == nil {
		return nil
	}
	db, metrics := k.DB[module.RoleAdmin], metricsOf(k)
	m.vault = psstore.New(psstore.Options{DB: db, Keys: k.Keys, Logger: k.Logger, DataKeyTTL: m.o.DataKeyTTL,
		LockWait: func(_ context.Context, d time.Duration) { metrics().PseudonymizationLockWait(d) }})
	// A nil client in the interface would say that a recognizer is configured.
	catalogues := m.o.Catalogues
	if catalogues == nil && m.o.Recognizer != nil {
		catalogues = m.o.Recognizer
	}
	asks := m.o.Asks
	if asks == nil {
		asks = psgateway.NewRecognizer(psgateway.RecognizerOptions{Client: m.o.Recognizer})
	}
	r.Admin(psadmin.New(psadmin.Options{Logger: k.Logger, Store: m.vault, Recognizer: asks, Catalogues: catalogues,
		Upgraded: db.UpgradeCompleted, Metrics: metrics,
		PrivateHosts: m.o.ExportPrivateHosts}).Part())
	return nil
}

// metricsOf gives the meter of the process at the moment something is recorded: it is made after the modules are
// registered. A nil Metrics records nothing.
func metricsOf(k module.Kernel) func() *telemetry.Metrics {
	return func() *telemetry.Metrics {
		if k.Telemetry == nil {
			return nil
		}
		m, _ := k.Telemetry()
		return m
	}
}

// Invalidate forgets the keys that a notification of the database says are stale.
func (m *pseudonymization) Invalidate(payload string) {
	if m.vault != nil {
		m.vault.Invalidate(payload)
	}
}

// Flush forgets every key of the vault kept in memory.
func (m *pseudonymization) Flush() {
	if m.vault != nil {
		m.vault.Flush()
	}
}
