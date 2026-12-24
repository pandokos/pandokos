package module

import (
	"context"
	"io/fs"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// Module is one vertical compiled into the binary. The contract is internal (P-2).
type Module interface {
	Name() string                         // "llm-gateway": a label, never a credential (KRN-11)
	Permissions() []authz.Permission      // what it declared to the catalogue
	Roles() []authz.Role                  // the built-in roles it declared
	Migrations() fs.FS                    // its migration files at the root of the file system; nil when it has none
	Tables() []string                     // the tables it owns, sorted
	EventTypes() []outbox.EventType       // the types it publishes, with their schemas
	Sections() []declare.Section          // its members of a declarative document
	ExportKinds() []tenantexport.Kind     // its kinds of a tenant export
	Lifecycle() Lifecycle                 // deletion and move of a tenant's data
	Register(k Kernel, r Registrar) error // its administration routes, its hooks, its jobs
}

// Lifecycle is how a module's data of one tenant is deleted and moved. The export is ExportKinds.
type Lifecycle struct {
	// Erase removes rows of the tenant of the session from the module's tables that the erasure of the
	// shared history does not know, at most batch rows a call; it returns how many are left. The deleter calls it
	// with each step, and at the end again, each call in a transaction of its own, until none is left. Nil when
	// every table of the module is erased by the shared history.
	Erase func(ctx context.Context, tx store.Tx, batch int) (left int64, err error)
	// Move is the module's part of the move between cells; the zero value moves nothing.
	Move move.Part
	// Convert runs the module's conversion of the previous release's data in platform scope; summary says
	// what the call did (empty when nothing) and done that nothing is left to convert. Nil converts nothing.
	Convert func(ctx context.Context, tx store.Tx) (summary string, done bool, err error)
}

// Role is a role of a process: the gateway, the administration plane or the worker.
type Role string

// The roles of a process.
const (
	RoleGateway Role = "gateway"
	RoleAdmin   Role = "admin"
	RoleWorker  Role = "worker"
)

// Kernel is what a module receives. Everything else of the kernel is a package function that takes a
// context or a transaction (authz, audit, tenant), and needs no field.
type Kernel struct {
	Logger *slog.Logger
	Now    func() time.Time
	Roles  []Role             // the roles of this process
	DB     map[Role]*store.DB // the pool of each role the process has
	Keys   *vault.Keyring     // passed on to vault.NewSealer and vault.NewUnsealer, never called
	Egress *egress.Guard
	Admin  *admin.Base // the kit of the administration API; nil without the admin role
	// Telemetry gives the meter and the tracer provider of the process. They are made after the modules are
	// registered: a module calls it when it records, never in Register, and gets nils before they exist. The
	// member itself is nil where nothing is recorded.
	Telemetry func() (*telemetry.Metrics, trace.TracerProvider)
}

// Registrar is what a module registers with.
type Registrar interface {
	Admin(p admin.Part)                                    // its operations and its hooks
	Job(role Role, name string, run func(context.Context)) // a background job of a role
}
