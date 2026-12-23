package psadmin

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Store is what the handlers ask of the storage of the vault. A method that takes a transaction runs in it; the
// others open their own. No error of it holds a text of a request or of the vault.
type Store interface {
	// Read gives a consistent state of a scope, values opened. For a scope that does not exist the state is empty,
	// with the options of the tenant's settings, and Meta.Exists is false.
	Read(ctx context.Context, t tenant.ID, name string) (*scope.State, Meta, error)

	// Write makes the change of plan under the lock of the scope. plan is called with the state under the lock
	// (the one read, when the version did not move) and its last answer is what is written. create are the options
	// of a scope that is created; nil creates none. audit runs in the transaction, after the change.
	Write(ctx context.Context, t tenant.ID, name string, read Meta, create *scope.Options,
		plan func(*scope.State, Meta) (scope.Plan, error),
		audit func(store.Tx, Meta, scope.Plan) error) (scope.Plan, Meta, error)

	// TouchUsed records the day of use of the entries an answer used, when nothing else is written. ErrChanged
	// when one of them is gone.
	TouchUsed(ctx context.Context, t tenant.ID, name string, read Meta, used []scope.Ref) error

	// ByNumber reads in one statement the entries that have these numbers; sealed asks for what Open needs. Meta
	// carries the labels of the scope's other values. No ref gives Meta alone.
	ByNumber(ctx context.Context, tx store.Tx, name string, refs []scope.Ref, sealed bool) (Meta, []Row, error)
	// Touch records the day of use of rows ByNumber gave. ErrChanged when fewer rows are there.
	Touch(ctx context.Context, tx store.Tx, ids []string) error
	// Open opens the values of rows, after the commit.
	Open(ctx context.Context, t tenant.ID, rows []Row) (map[scope.Ref]scope.Shown, error)

	// Group runs fn in a transaction that holds the locks of the whole group of the scopes named; with settings
	// the settings row is locked first. The first Metas are those of the names, in order, with Exists false for a
	// name that has no scope; the rest of the group follows.
	Group(ctx context.Context, t tenant.ID, names []string, settings bool, fn func(store.Tx, []Meta) error) error
	// Load, Save, EraseNames and Retire run in the transaction of Group.
	Load(ctx context.Context, tx store.Tx, t tenant.ID, m Meta) (*scope.State, error)
	Save(ctx context.Context, tx store.Tx, t tenant.ID, m Meta, p scope.Plan) error
	// EraseNames ends scopes erased whole: the clear name goes, a scope that never issued a number is deleted
	// unless it stays retired, and a group erased with its successor is taken apart.
	EraseNames(ctx context.Context, tx store.Tx, t tenant.ID, scopes []Meta) error
	// Retire retires from into another scope, putting back the clear name of an erased one, and says how many
	// scopes already retired into from were pointed at it.
	Retire(ctx context.Context, tx store.Tx, t tenant.ID, from, into Meta) (moved int, err error)

	// Configure creates the scope if it is absent and sets the options that change gives for those it has (the
	// tenant's defaults for a new one), under its lock. Equal options on an existing scope write nothing. audit
	// runs when something is written.
	Configure(ctx context.Context, t tenant.ID, name string,
		change func(Meta, scope.Options) (scope.Options, error),
		audit func(tx store.Tx, m Meta, before, after scope.Options, created bool) error) (Info, error)
	// Describe gives a scope; ErrNotFound when there is none.
	Describe(ctx context.Context, t tenant.ID, name string) (Info, error)
	// List gives at most limit scopes in the order of their identifiers, those after the given one.
	List(ctx context.Context, t tenant.ID, after string, limit int) ([]Info, error)

	// Settings gives the settings of a tenant, the defaults when it has none.
	Settings(ctx context.Context, t tenant.ID) (Settings, error)
	// UpdateSettings writes what change gives under the lock of the settings row; audit runs when it differs.
	UpdateSettings(ctx context.Context, t tenant.ID, change func(Settings) (Settings, error),
		audit func(tx store.Tx, before, after Settings) error) (Settings, error)
}

// Meta is what of a scope is known in clear.
type Meta struct {
	ID string
	// Name is empty for a scope erased whole.
	Name            string
	Version         int64
	Exists, Erased  bool
	RetiredInto     string // the identifier of the successor, empty when not retired
	Successor       string // its name
	Entries, People int
	Labels          []string // the labels of the values of the kind "other"; given by ByNumber
}

// Row is a stored entry that a token names.
type Row struct {
	ID  string
	Ref scope.Ref
}

// Info is a scope as it is described.
type Info struct {
	ID, Name        string
	Options         scope.Options
	RetiredInto     string // a name
	Entries, People int
	CreatedAt       time.Time
	ErasedAt        *time.Time
}

// Settings are those of a tenant. UnusedRetentionDays is 0 for never.
type Settings struct {
	Defaults            scope.Options
	UnusedRetentionDays int
}
