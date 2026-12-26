package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

const (
	settingTenant = "app.tenant_id"
	settingScope  = "app.scope"
	scopePlatform = "platform"

	settingOrganization = "app.organization_id"
	scopeOrganization   = "organization"

	// restoreTimeout bounds the restore of the tenant of a transaction after InTenant's function.
	restoreTimeout = 5 * time.Second
)

// Tx is what code running inside a transaction may do. It cannot commit, roll back, or reach
// the connection.
type Tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row

	// pinCheck is the pin of the pool the transaction belongs to, so that InTenant can refuse another tenant.
	// Unexported: only this package makes a Tx.
	pinCheck(ctx context.Context, id tenant.ID) error
}

// The errors of the transaction helpers.
var (
	ErrNoTenant        = errors.New("store: tenant context required")
	ErrNoPlatformScope = errors.New("store: this role has no platform scope")
	ErrNotAdmin        = errors.New("store: only the admin role provisions tenants")
	// ErrNoOrganization is an organization transaction asked for with the zero ID.
	ErrNoOrganization = errors.New("store: organization context required")
	// ErrNoOrganizationScope is the organization scope asked of a role that has none: the gateway.
	ErrNoOrganizationScope = errors.New("store: this role has no organization scope")
	// ErrNotInOrganization is a tenant that does not belong to the organization of the transaction.
	ErrNotInOrganization = errors.New("store: the tenant does not belong to the organization")
	// ErrTenantAlreadyBound is a second BindOrganizationTenant in one transaction.
	ErrTenantAlreadyBound = errors.New("store: the transaction already has a tenant")
	// ErrSupportActionGone is a support action of an organization that is no longer open in the work transaction: it
	// was closed, it expired or the tenant ended it after the request was authorized.
	ErrSupportActionGone = errors.New("store: the support action is no longer open")
	// ErrNoRows is what a :one query returns when there is no row.
	ErrNoRows = pgx.ErrNoRows
)

type setting struct{ name, value string }

type tx struct {
	t  pgx.Tx
	db *DB
}

// pinCheck asks the database on the transaction that is already held: a second pool connection would not see a
// tenant this transaction created and has not committed, and would hold two connections at once. The answer of
// an organization pin is not remembered here: the transaction may still roll back.
func (x tx) pinCheck(ctx context.Context, id tenant.ID) error {
	ok, err := x.db.pinAllowsOn(ctx, x.db.pin, id, x)
	if err != nil {
		return err
	}
	if !ok {
		x.db.refuse()
		return ErrTenantNotPinned
	}
	return nil
}

func (x tx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return x.t.Exec(ctx, sql, args...)
}

func (x tx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return x.t.Query(ctx, sql, args...)
}

func (x tx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return x.t.QueryRow(ctx, sql, args...)
}

// WithTenant runs fn in one transaction whose tenant is id. It commits when fn returns nil and
// rolls back when fn returns an error or panics. A zero id is ErrNoTenant.
//
// A context that carries a SupportAction (WithSupportAction) is the request of an organization acting under one of
// its support actions: the work then runs in the organization's transaction with the tenant bound, never in a plain
// tenant session, and the action is read again, locked against a concurrent close, before fn runs.
func (db *DB) WithTenant(ctx context.Context, id tenant.ID, fn func(ctx context.Context, tx Tx) error) error {
	if id.IsZero() {
		return ErrNoTenant
	}
	if err := db.checkPin(ctx, id); err != nil {
		return err
	}
	if a, ok := supportActionOf(ctx); ok {
		return db.withSupportAction(ctx, id, a, fn)
	}
	return db.inTx(ctx, []setting{{settingTenant, id.String()}}, fn)
}

// SupportAction is the support action of an organization that a request runs under.
type SupportAction struct {
	ID             string
	OrganizationID organization.ID
	TenantID       tenant.ID
	// ActorType and ActorID are the actor that opened the action, as the support_action row names it.
	ActorType, ActorID string
}

type supportActionKey struct{}

// WithSupportAction returns a context whose tenant sessions (WithTenant) are the organization's, as WithTenant says.
func WithSupportAction(ctx context.Context, a SupportAction) context.Context {
	return context.WithValue(ctx, supportActionKey{}, a)
}

// WithoutSupportAction returns a context that carries no support action: its tenant sessions are plain ones again. It is
// for the work that is the tenant's own and not work under the action (the idempotency claim of a request).
func WithoutSupportAction(ctx context.Context) context.Context {
	return context.WithValue(ctx, supportActionKey{}, nil)
}

func supportActionOf(ctx context.Context) (SupportAction, bool) {
	a, ok := ctx.Value(supportActionKey{}).(SupportAction)
	return a, ok
}

// withSupportAction runs fn in the organization's transaction with the tenant bound after the database confirmed that
// the tenant is still the organization's (ErrNotInOrganization otherwise) and the action is still open
// (ErrSupportActionGone otherwise). The action is read with FOR SHARE: a close of it waits for this transaction, and a
// close committed before is seen. A tenant other than the action's is not reachable.
func (db *DB) withSupportAction(ctx context.Context, id tenant.ID, a SupportAction, fn func(ctx context.Context, tx Tx) error) error {
	if id != a.TenantID {
		return ErrNotInOrganization
	}
	return db.WithOrganization(ctx, a.OrganizationID, func(ctx context.Context, t Tx) error {
		if err := BindOrganizationTenant(ctx, t, id); err != nil {
			return err
		}
		_, err := queries.New(t).GetOpenOrganizationSupportAction(ctx, queries.GetOpenOrganizationSupportActionParams{
			ID: a.ID, TenantID: id.String(), OrganizationID: a.OrganizationID.String(), ActorType: a.ActorType, ActorID: a.ActorID,
		})
		if errors.Is(err, ErrNoRows) {
			return ErrSupportActionGone
		}
		if err != nil {
			return err
		}
		return fn(ctx, t)
	})
}

// Platform runs fn in one transaction in platform scope, with no tenant: tenant-scoped tables
// show no rows. The gateway role has no platform scope: ErrNoPlatformScope.
func (db *DB) Platform(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	if db.role == RoleGateway {
		return ErrNoPlatformScope
	}
	return db.inTx(ctx, []setting{{settingScope, scopePlatform}}, fn)
}

// WithOrganization runs fn in one transaction in the organization scope of org: the organization's own rows
// are visible, no tenant-scoped table shows a row until BindOrganizationTenant. The gateway role has no
// organization scope (ErrNoOrganizationScope), a zero ID is ErrNoOrganization, both before any statement. In
// a cell pinned to an organization only that organization is served, in a cell pinned to a tenant only the
// organization of that tenant; any other is ErrTenantNotPinned.
func (db *DB) WithOrganization(ctx context.Context, org organization.ID, fn func(ctx context.Context, tx Tx) error) error {
	if err := db.checkOrganization(org); err != nil {
		return err
	}
	return db.inTx(ctx, []setting{{settingScope, scopeOrganization}, {settingOrganization, org.String()}}, fn)
}

// checkOrganization is what an organization transaction checks before any statement.
func (db *DB) checkOrganization(org organization.ID) error {
	if org.IsZero() {
		return ErrNoOrganization
	}
	if db.role == RoleGateway {
		return ErrNoOrganizationScope
	}
	if !db.pin.AllowsOrganization(org) {
		db.refuse()
		return ErrTenantNotPinned
	}
	return nil
}

// BindOrganizationTenant sets the tenant of t, a transaction in the organization scope, after the database
// confirmed that the tenant belongs to the organization of the transaction. Otherwise it is
// ErrNotInOrganization and the transaction is unchanged; a transaction that is not in the organization scope
// is ErrNoOrganization; a transaction that has a tenant already is ErrTenantAlreadyBound. The binding lasts
// until the transaction ends.
func BindOrganizationTenant(ctx context.Context, t Tx, id tenant.ID) error {
	if id.IsZero() {
		return ErrNoTenant
	}
	if err := t.pinCheck(ctx, id); err != nil {
		return err
	}
	var scope, bound string
	if err := t.QueryRow(ctx, "SELECT COALESCE(pg_catalog.current_setting($1, true), ''), COALESCE(pg_catalog.current_setting($2, true), '')",
		settingScope, settingTenant).Scan(&scope, &bound); err != nil {
		return fmt.Errorf("store: read the transaction context: %w", err)
	}
	if scope != scopeOrganization {
		return ErrNoOrganization
	}
	if bound != "" {
		return ErrTenantAlreadyBound
	}
	var owns bool
	if err := t.QueryRow(ctx, "SELECT pandokos.organization_owns_tenant($1::uuid)", id.String()).Scan(&owns); err != nil {
		return fmt.Errorf("store: check the tenant of the organization: %w", err)
	}
	if !owns {
		return ErrNotInOrganization
	}
	if _, err := t.Exec(ctx, "SELECT pg_catalog.set_config($1, $2, true)", settingTenant, id.String()); err != nil {
		return fmt.Errorf("store: set the transaction context: %w", err)
	}
	return nil
}

// WithoutJIT turns the just-in-time compilation of PostgreSQL off until t ends. The statements that sum the ledger or its
// rollup call it first: they reach many partitions with many expressions, and compiling those takes much longer than
// it saves. It is a setting of the transaction because a pooler in transaction mode shares the server connections and
// refuses startup parameters it does not know. It is a round trip of its own: the reads of every call do without it.
func WithoutJIT(ctx context.Context, t Tx) error {
	if _, err := t.Exec(ctx, "SET LOCAL jit = off"); err != nil {
		return fmt.Errorf("store: turn the just-in-time compilation off: %w", err)
	}
	return nil
}

func (db *DB) inTx(ctx context.Context, settings []setting, fn func(ctx context.Context, tx Tx) error) (err error) {
	return db.run(ctx, settings, func(ctx context.Context, t pgx.Tx) error {
		return fn(ctx, tx{t: t, db: db})
	})
}

func (db *DB) run(ctx context.Context, settings []setting, fn func(ctx context.Context, t pgx.Tx) error) (err error) {
	if err := lookup.Take(ctx); err != nil { // a call of the request path reads in its turn
		return fmt.Errorf("store: begin: %w", err)
	}
	t, err := db.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	rollback := func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = t.Rollback(rctx)
	}
	defer func() {
		if p := recover(); p != nil {
			rollback()
			panic(p)
		}
		if err != nil {
			rollback()
		}
	}()
	for _, st := range settings {
		if _, err = t.Exec(ctx, "SELECT pg_catalog.set_config($1, $2, true)", st.name, st.value); err != nil {
			return fmt.Errorf("store: set the transaction context: %w", err)
		}
	}
	if err = fn(ctx, t); err != nil {
		return err
	}
	if err = t.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

// Unscoped runs fn in one transaction with neither a tenant nor the platform scope: every
// protected table shows no row. It exists for the key lookup function.
func (db *DB) Unscoped(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	return db.inTx(ctx, nil, fn)
}

// Provision runs fn in one transaction in platform scope. fn may call bind once, with the ID of
// the tenant it has just created; from then on the transaction is also that tenant's session.
// Admin role only (ErrNotAdmin). It exists for creating a tenant with its first rows.
func (db *DB) Provision(ctx context.Context, fn func(ctx context.Context, tx Tx, bind func(ctx context.Context, id tenant.ID) error) error) error {
	if db.role != RoleAdmin {
		return ErrNotAdmin
	}
	return db.run(ctx, []setting{{settingScope, scopePlatform}}, func(ctx context.Context, t pgx.Tx) error {
		bound := false
		bind := func(ctx context.Context, id tenant.ID) error {
			if id.IsZero() {
				return ErrNoTenant
			}
			if err := (tx{t: t, db: db}).pinCheck(ctx, id); err != nil {
				return err
			}
			if bound {
				return errors.New("store: bind was already called")
			}
			bound = true
			if _, err := t.Exec(ctx, "SELECT pg_catalog.set_config($1, $2, true)", settingTenant, id.String()); err != nil {
				return fmt.Errorf("store: set the transaction context: %w", err)
			}
			return nil
		}
		return fn(ctx, tx{t: t, db: db}, bind)
	})
}

// ActInTenant runs fn in one transaction in platform scope that is also the session of tenant id.
// Admin role only (ErrNotAdmin). It exists for what the platform does inside a tenant.
func (db *DB) ActInTenant(ctx context.Context, id tenant.ID, fn func(ctx context.Context, tx Tx) error) error {
	if db.role != RoleAdmin {
		return ErrNotAdmin
	}
	if id.IsZero() {
		return ErrNoTenant
	}
	if err := db.checkPin(ctx, id); err != nil {
		return err
	}
	return db.inTx(ctx, []setting{{settingScope, scopePlatform}, {settingTenant, id.String()}}, fn)
}

// InTenant runs fn on t, a transaction in platform scope, with the tenant of the transaction set
// to id: what ActInTenant gives, on the transaction and the connection that are already held. The
// tenant the transaction had is restored on every exit of fn: a return, an error, a cancelled
// context (the restore runs on a context that is not cancelled, with a short timeout) and a panic
// (restored, then the panic continues). If the restore fails its error is always returned, joined
// with fn's error, so a caller never goes on with the tenant still set; otherwise fn's error is
// returned. A transaction without the platform scope is ErrNoPlatformScope, a zero id ErrNoTenant.
func InTenant(ctx context.Context, t Tx, id tenant.ID, fn func(ctx context.Context) error) (err error) {
	if id.IsZero() {
		return ErrNoTenant
	}
	if err := t.pinCheck(ctx, id); err != nil {
		return err
	}
	var scope, prev string
	if err := t.QueryRow(ctx, "SELECT COALESCE(pg_catalog.current_setting($1, true), ''), COALESCE(pg_catalog.current_setting($2, true), '')",
		settingScope, settingTenant).Scan(&scope, &prev); err != nil {
		return fmt.Errorf("store: read the transaction context: %w", err)
	}
	if scope != scopePlatform {
		return ErrNoPlatformScope
	}
	if _, err := t.Exec(ctx, "SELECT pg_catalog.set_config($1, $2, true)", settingTenant, id.String()); err != nil {
		return fmt.Errorf("store: set the transaction context: %w", err)
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
		defer cancel()
		if _, rerr := t.Exec(rctx, "SELECT pg_catalog.set_config($1, $2, true)", settingTenant, prev); rerr != nil {
			err = errors.Join(err, fmt.Errorf("store: restore the transaction context: %w", rerr))
		}
	}()
	return fn(ctx)
}

// Interval returns d as the value of an interval parameter of a query.
func Interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}

// InSavepoint runs fn inside a savepoint of the transaction: when fn fails, the savepoint is rolled back, so that the
// transaction stays usable and the caller can read again and write once more.
func InSavepoint(ctx context.Context, tx Tx, fn func() error) error {
	if _, err := tx.Exec(ctx, "SAVEPOINT in_savepoint"); err != nil {
		return err
	}
	if err := fn(); err != nil {
		if _, rerr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT in_savepoint"); rerr != nil {
			return rerr
		}
		return err
	}
	_, err := tx.Exec(ctx, "RELEASE SAVEPOINT in_savepoint")
	return err
}
