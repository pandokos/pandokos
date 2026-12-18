package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Role is a process role. Each has its own database user and privileges.
type Role string

// The three process roles that connect to the database.
const (
	RoleGateway Role = "gateway"
	RoleAdmin   Role = "admin"
	RoleWorker  Role = "worker"
)

// DatabaseRole returns the privilege role of r: "pandokos_gateway", "pandokos_admin", ...
func (r Role) DatabaseRole() string { return "pandokos_" + string(r) }

// ConnOptions says how to reach the database as one user.
type ConnOptions struct {
	Host           string
	Port           int
	Database       string
	User           string
	Password       secret.Secret
	TLSMode        string // "verify-full" or "disable"
	TLSCAFile      string // optional, PEM
	ConnectTimeout time.Duration
}

// Options configure the pool of one process role.
type Options struct {
	Conn       ConnOptions
	Role       Role
	MaxConns   int
	Migrations []migrate.Migration // what the schema must match; required
	// OnSchemaAhead, when set, is called each time Check or Ready finds the database further ahead of the
	// binary's schema than it last was (and not at all when it is not ahead): ahead is how many versions, binary
	// the binary's own. The store has no logger; the process logs "schema ahead of this binary" from here.
	OnSchemaAhead func(ahead, binary int)
	// Pin is the tenant a silo cell serves; the zero value is a pool cell (sprint 8.3, section 5.1). Every
	// transaction for a tenant checks it first.
	Pin tenant.Pin
	// OnPinRefusal, when set, is called with the guard ("store") each time the pin refuses a tenant.
	OnPinRefusal func(guard string)
}

// DB is the database as seen by one process role. It does not expose its pool: WithTenant,
// Platform and the checks are the only way to run SQL (ADR 0004).
type DB struct {
	pool       *pgxpool.Pool
	role       Role
	migrations []migrate.Migration

	// ahead is the schema versions the database has beyond the binary's, as the last check or readiness
	// probe saw them (sprint 8.2, section 5.9); readyMu guards the memory of Ready.
	ahead   atomic.Int64
	onAhead func(ahead, binary int)
	readyMu sync.Mutex
	readyN  int64 // the ledger length Ready last judged, and what it found
	readyOK bool
	// ledgerCheck judges a longer ledger; nil: migrate.Check on the pool. A test replaces it.
	ledgerCheck func(ctx context.Context) (int, error)

	pin          tenant.Pin
	onPinRefusal func(guard string)
	// allowed holds the tenants an organization pin found in its organization (a pinKey each); a refusal is
	// never kept, a tenant can join the organization later.
	allowed sync.Map
}

// SchemaAhead returns how many schema versions the database had beyond this binary's at the last Check or
// Ready: zero when it is not ahead (the source of the gauge pandokos.database.schema.versions_ahead).
func (db *DB) SchemaAhead() int { return int(db.ahead.Load()) }

// setAhead records what a check found and tells the process when the schema is further ahead than it was.
func (db *DB) setAhead(ahead int) {
	if prev := db.ahead.Swap(int64(ahead)); ahead > 0 && int64(ahead) != prev && db.onAhead != nil {
		db.onAhead(ahead, len(db.migrations))
	}
}

func validate(o Options) error {
	switch o.Role {
	case RoleGateway, RoleAdmin, RoleWorker:
	default:
		return errors.New("store: unknown role")
	}
	switch {
	case o.Conn.Host == "":
		return errors.New("store: the host must not be empty")
	case o.Conn.Port < 1 || o.Conn.Port > 65535:
		return errors.New("store: the port must be between 1 and 65535")
	case o.Conn.Database == "":
		return errors.New("store: the database name must not be empty")
	case o.Conn.User == "":
		return errors.New("store: the user must not be empty")
	case o.Conn.Password.IsZero():
		return errors.New("store: the password must not be empty")
	case o.Conn.TLSMode != "verify-full" && o.Conn.TLSMode != "disable":
		return errors.New("store: the TLS mode must be verify-full or disable")
	case o.Conn.ConnectTimeout <= 0:
		return errors.New("store: the connect timeout must be greater than zero")
	case o.MaxConns < 1 || o.MaxConns > 1000:
		return errors.New("store: MaxConns must be between 1 and 1000")
	case len(o.Migrations) == 0:
		return errors.New("store: the migrations of the binary are required")
	}
	return nil
}

// Open validates o and creates the pool. It does not connect.
func Open(o Options) (*DB, error) {
	if err := validate(o); err != nil {
		return nil, err
	}
	pc, err := poolConfig(o)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		return nil, errors.New("store: cannot create the pool")
	}
	return &DB{pool: pool, role: o.Role, migrations: o.Migrations, onAhead: o.OnSchemaAhead, pin: o.Pin, onPinRefusal: o.OnPinRefusal}, nil
}

// Pin returns the pin of the pool: the one it was opened with, or the one ResolvePin made of it.
func (db *DB) Pin() tenant.Pin { return db.pin }

// ResolvePin turns the pin of v0.4 into the pin of the organization of its tenant when the database knows one; any
// other pin, and a tenant that has no organization here, is left as it is. It runs once, before the pool serves
// anything: it is not safe beside requests.
func (db *DB) ResolvePin(ctx context.Context) error {
	if db.pin.Kind() != tenant.PinTenant {
		return nil
	}
	var text string
	err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		text, err = queries.New(tx).CellOrganizationOf(ctx, db.pin.ID().String())
		return err
	})
	if err != nil {
		return fmt.Errorf("store: resolve the pin: %w", err)
	}
	if text == "" {
		return nil
	}
	id, err := organization.ParseID(text)
	if err != nil {
		return errors.New("store: resolve the pin: the database answered with an invalid organization")
	}
	db.pin = tenant.PinToOrganization(id)
	return nil
}

// PinAllowsTenant reports whether the pin of the pool lets the tenant id through. A pool cell and a tenant pin
// answer from the pin; an organization pin asks the database once for each tenant and remembers the answers
// yes. An error is a question that could not be answered, never a refusal.
func (db *DB) PinAllowsTenant(ctx context.Context, id tenant.ID) (bool, error) {
	return db.PinAllowsTenantFor(ctx, db.pin, id)
}

// PinAllowsTenantFor is PinAllowsTenant for a pin the caller holds: the authenticator and the administration
// server carry their own copy of the pin of the pool.
func (db *DB) PinAllowsTenantFor(ctx context.Context, pin tenant.Pin, id tenant.ID) (bool, error) {
	return db.pinAllowsOn(ctx, pin, id, nil)
}

// pinAllowsOn answers PinAllowsTenantFor. With a transaction t it asks the database on t and remembers nothing; with
// none it asks on a transaction of its own, which has ended when the answer is known, and remembers a yes.
func (db *DB) pinAllowsOn(ctx context.Context, pin tenant.Pin, id tenant.ID, t Tx) (bool, error) {
	if pin.Kind() != tenant.PinOrganization {
		return pin.Allows(id), nil
	}
	if id.IsZero() {
		return false, nil
	}
	key := pinKey{organization: pin.Organization(), tenant: id}
	if _, ok := db.allowed.Load(key); ok {
		return true, nil
	}
	ask := func(ctx context.Context, q Tx) (bool, error) {
		return queries.New(q).CellOrganizationHolds(ctx, queries.CellOrganizationHoldsParams{Organization: pin.Organization().String(), Tenant: id.String()})
	}
	var holds bool
	var err error
	if t != nil {
		holds, err = ask(ctx, t)
	} else {
		err = db.Unscoped(ctx, func(ctx context.Context, tx Tx) error {
			var err error
			holds, err = ask(ctx, tx)
			return err
		})
		if err == nil && holds {
			db.allowed.Store(key, struct{}{})
		}
	}
	if err != nil {
		return false, fmt.Errorf("store: check the pin: %w", err)
	}
	return holds, nil
}

// pinKey is a tenant that the organization of a pin holds.
type pinKey struct {
	organization organization.ID
	tenant       tenant.ID
}

// checkPin returns ErrTenantNotPinned, and counts the refusal, when the cell is not pinned to the tenant; a
// check that cannot be answered is its error, and is not counted.
func (db *DB) checkPin(ctx context.Context, id tenant.ID) error {
	ok, err := db.PinAllowsTenant(ctx, id)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	db.refuse()
	return ErrTenantNotPinned
}

func (db *DB) refuse() {
	if db.onPinRefusal != nil {
		db.onPinRefusal("store")
	}
}

// Role returns the process role of the pool.
func (db *DB) Role() Role { return db.role }

// Close closes the pool and waits for connections in use to be released.
func (db *DB) Close() { db.pool.Close() }
