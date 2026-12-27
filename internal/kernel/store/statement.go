package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Statement runs the one statement of a one-statement transaction. A Tx is also a Statement, so that a helper of one
// statement can take either.
type Statement interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ErrSecondStatement is a second statement asked of a one-statement transaction, or one asked after its end. It was
// not sent.
var ErrSecondStatement = errors.New("store: a one-statement transaction took a second statement")

var (
	errNotIdle  = errors.New("store: begin: the connection is in a transaction")
	errNotEnded = errors.New("store: commit: the transaction did not end")
	errExecMode = errors.New("store: begin: the driver does not send a transaction of one statement in one write")
)

// TenantStatement is WithTenant for a transaction of one statement: the setting of the tenant and the statement go to
// the database in one round trip instead of four. fn uses q once; a second use is ErrSecondStatement.
//
// Nothing in the write begins a transaction: PostgreSQL runs what comes before one Sync message as one transaction,
// commits it at the Sync, and skips the rest of it after an error. The setting comes first, so the statement never
// runs without it, and it ends with the transaction.
//
// Two things differ from WithTenant:
//
//   - The commit travels with the statement: an error that fn returns after the statement does not undo it. A write
//     that depends on what it returned needs WithTenant.
//   - An error for which IsUnavailable is true says that the answer was lost, whatever the statement: a write may be
//     committed. An error with an SQLSTATE of another class still says that nothing was written. Any other error may
//     come after the commit: when the row that a write returns cannot be scanned, the caller gets an error with no
//     SQLSTATE, for which IsUnavailable is false, and the row is there.
//
// What fn read holds only when the function returns nil or ErrNoRows: the end of the transaction is read after the rows.
//
// Under the support action of an organization (WithSupportAction) the work is the transaction of WithTenant, of
// several round trips, with the same limit of one statement. There a second statement, or an error that fn returns,
// rolls the first one back; without an action the first one is committed already.
func (db *DB) TenantStatement(ctx context.Context, id tenant.ID, fn func(ctx context.Context, q Statement) error) error {
	return db.tenantStatement(ctx, id, fn)
}

// TenantStatementLockWait is TenantStatement with a bound on each wait for a lock: after wait, rounded to milliseconds and
// at least one, the statement fails with SQLSTATE 55P03 and nothing is written. The bound ends with the transaction. The
// work of a support action has none.
func (db *DB) TenantStatementLockWait(ctx context.Context, id tenant.ID, wait time.Duration, fn func(ctx context.Context, q Statement) error) error {
	return db.tenantStatement(ctx, id, fn, setting{"lock_timeout", strconv.FormatInt(max(wait.Milliseconds(), 1), 10) + "ms"})
}

func (db *DB) tenantStatement(ctx context.Context, id tenant.ID, fn func(ctx context.Context, q Statement) error, more ...setting) error {
	if id.IsZero() {
		return ErrNoTenant
	}
	if err := db.checkPin(ctx, id); err != nil {
		return err
	}
	if a, ok := supportActionOf(ctx); ok {
		return db.withSupportAction(ctx, id, a, func(ctx context.Context, t Tx) error {
			q := &once{t: t}
			err := fn(ctx, q)
			if q.second {
				return ErrSecondStatement
			}
			return err
		})
	}
	return db.inStatement(ctx, append([]setting{{settingTenant, id.String()}}, more...), fn)
}

// UnscopedStatement is Unscoped for a transaction of one statement, as TenantStatement says.
func (db *DB) UnscopedStatement(ctx context.Context, fn func(ctx context.Context, q Statement) error) error {
	return db.inStatement(ctx, nil, fn)
}

// PlatformStatement is Platform for a transaction of one statement, as TenantStatement says.
func (db *DB) PlatformStatement(ctx context.Context, fn func(ctx context.Context, q Statement) error) error {
	if db.role == RoleGateway {
		return ErrNoPlatformScope
	}
	return db.inStatement(ctx, []setting{{settingScope, scopePlatform}}, fn)
}

// OrganizationStatement is WithOrganization for a transaction of one statement, as TenantStatement says.
func (db *DB) OrganizationStatement(ctx context.Context, org organization.ID, fn func(ctx context.Context, q Statement) error) error {
	if err := db.checkOrganization(org); err != nil {
		return err
	}
	return db.inStatement(ctx, []setting{{settingScope, scopeOrganization}, {settingOrganization, org.String()}}, fn)
}

func (db *DB) inStatement(ctx context.Context, settings []setting, fn func(ctx context.Context, q Statement) error) error {
	s := &statement{db: db, settings: settings}
	defer s.finish() // fn panicked: the panic goes on
	err := fn(ctx, s)
	s.finish()
	switch {
	case s.second:
		return ErrSecondStatement
	case err != nil && !errors.Is(err, ErrNoRows):
		return err
	case s.err != nil: // also when fn dropped the error, or found no row in an answer that was cut
		return s.err
	}
	return err
}

// statement is the Statement of a one-statement transaction. It holds a connection from the call that sends the
// statement until finish.
type statement struct {
	db       *DB
	settings []setting

	taken  bool // the statement was sent, could not be sent, or can no longer be
	second bool // another one was asked for

	conn   *pgxpool.Conn // nil before the statement is sent and after finish
	br     pgx.BatchResults
	rows   pgx.Rows // the driver's, when Query gave them out
	failed bool     // the statement failed: the end of the batch only repeats it
	err    error    // why the transaction is not committed, or not known to be
}

// send sends the settings and the statement in one write and reads the answers to the settings. When it returns an
// error, the connection is released already.
func (s *statement) send(ctx context.Context, sql string, args []any) error {
	if s.taken {
		s.second = true
		return ErrSecondStatement
	}
	s.taken = true
	if !s.db.oneSync {
		return s.fail(errExecMode)
	}
	if err := lookup.Take(ctx); err != nil { // a call of the request path reads in its turn
		return s.fail(fmt.Errorf("store: begin: %w", err))
	}
	conn, err := s.db.pool.Acquire(ctx)
	if err != nil {
		return s.fail(fmt.Errorf("store: begin: %w", err))
	}
	s.conn = conn
	pc := conn.Conn().PgConn()
	// In a transaction that someone left open the Sync would not commit, and its settings would still hold.
	if pc.TxStatus() != 'I' {
		return s.fail(errNotIdle)
	}
	batch := &pgx.Batch{}
	for _, st := range s.settings {
		batch.Queue("SELECT pg_catalog.set_config($1, $2, true)", st.name, st.value)
	}
	batch.Queue(sql, args...)
	s.br = conn.Conn().SendBatch(ctx, batch)
	if !pc.IsBusy() { // no answer will come: a value that has no text form, a context that has ended, a failed write
		s.failed = true
		return s.fail(s.br.Close())
	}
	for range s.settings {
		if _, err := s.br.Exec(); err != nil {
			return s.fail(fmt.Errorf("store: set the transaction context: %w", err))
		}
	}
	return nil
}

func (s *statement) fail(err error) error {
	s.err = err
	s.finish()
	return err
}

// finish reads what is left of the answers, up to the end of the transaction, and releases the connection: to the
// pool when it is idle, else closed. Only its first call after a send does something.
func (s *statement) finish() {
	s.taken = true
	if s.conn == nil {
		return
	}
	conn := s.conn
	s.conn = nil
	defer conn.Release()
	if s.br == nil {
		return
	}
	if s.rows != nil {
		s.rows.Close()
		s.failed = s.failed || s.rows.Err() != nil
	}
	err := s.br.Close()
	switch {
	case s.err != nil:
	case err != nil && s.failed:
		s.err = err
	case err != nil:
		s.err = fmt.Errorf("store: commit: %w", err)
	case conn.Conn().PgConn().TxStatus() != 'I':
		s.err = errNotEnded
	}
}

func (s *statement) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := s.send(ctx, sql, args); err != nil {
		return pgconn.CommandTag{}, err
	}
	tag, err := s.br.Exec()
	s.failed = err != nil
	s.finish()
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	if s.err != nil {
		return pgconn.CommandTag{}, s.err
	}
	return tag, nil
}

// Query returns no rows with an error, unlike a Tx: its callers are generated and look at the error first.
func (s *statement) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := s.send(ctx, sql, args); err != nil {
		return nil, err
	}
	rows, err := s.br.Query()
	if err != nil {
		s.failed = true
		s.finish()
		return nil, err
	}
	s.rows = rows
	return &statementRows{Rows: rows, s: s}, nil
}

func (s *statement) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := s.send(ctx, sql, args); err != nil {
		return failedRow{err}
	}
	return &statementRow{row: s.br.QueryRow(), s: s}
}

// errRowsEnded is a read of rows whose connection may already serve someone else.
var errRowsEnded = errors.New("store: the rows were read to their end")

// statementRows are the rows of a statement; their end is the end of the transaction. After it nothing here touches
// what the driver keeps on the connection.
type statementRows struct {
	pgx.Rows
	s *statement
}

func (r *statementRows) Next() bool {
	if r.s.conn != nil && r.Rows.Next() {
		return true
	}
	r.s.finish()
	return false
}

func (r *statementRows) Close() { r.s.finish() }

func (r *statementRows) Err() error {
	if err := r.Rows.Err(); err != nil {
		return err
	}
	return r.s.err
}

func (r *statementRows) Scan(dest ...any) error {
	if r.s.conn == nil {
		return errRowsEnded
	}
	return r.Rows.Scan(dest...)
}

func (r *statementRows) FieldDescriptions() []pgconn.FieldDescription {
	if r.s.conn == nil {
		return nil
	}
	return r.Rows.FieldDescriptions()
}

// Conn is nil: a statement does not give its connection.
func (r *statementRows) Conn() *pgx.Conn { return nil }

// statementRow is the row of a statement; reading it ends the transaction.
type statementRow struct {
	row pgx.Row
	s   *statement
}

func (r *statementRow) Scan(dest ...any) error {
	if r.s.conn == nil {
		return errRowsEnded
	}
	err := r.row.Scan(dest...)
	r.s.failed = err != nil && !errors.Is(err, ErrNoRows)
	r.s.finish()
	if !r.s.failed && r.s.err != nil {
		return r.s.err
	}
	return err
}

type failedRow struct{ err error }

func (r failedRow) Scan(...any) error { return r.err }

// once lets one statement through to a transaction.
type once struct {
	t             Tx
	taken, second bool
}

func (o *once) take() error {
	if o.taken {
		o.second = true
		return ErrSecondStatement
	}
	o.taken = true
	return nil
}

func (o *once) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := o.take(); err != nil {
		return pgconn.CommandTag{}, err
	}
	return o.t.Exec(ctx, sql, args...)
}

func (o *once) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := o.take(); err != nil {
		return nil, err
	}
	return o.t.Query(ctx, sql, args...)
}

func (o *once) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := o.take(); err != nil {
		return failedRow{err}
	}
	return o.t.QueryRow(ctx, sql, args...)
}
