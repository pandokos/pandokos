package migrate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// readLedger reports whether the ledger table exists and returns its rows by version.
func readLedger(ctx context.Context, q Querier) (exists bool, rows []Applied, err error) {
	// A catalogue query and not to_regclass: to_regclass can answer from a stale negative cache
	// entry in a transaction that waited for the lock while another migrator created the table.
	const existsQuery = `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	 WHERE n.nspname = 'pandokos' AND c.relname = 'schema_migration' AND c.relkind = 'r')`
	if err := q.QueryRow(ctx, existsQuery).Scan(&exists); err != nil {
		return false, nil, fmt.Errorf("read the migration ledger: %w", err)
	}
	if !exists {
		return false, nil, nil
	}
	// to_jsonb and not the column: the ledger of a schema at version 17 has no compatible_from.
	r, err := q.Query(ctx, "SELECT m.version, m.name, m.checksum, m.applied_at, (pg_catalog.to_jsonb(m) ->> 'compatible_from')::integer FROM pandokos.schema_migration m ORDER BY m.version")
	if err != nil {
		return false, nil, fmt.Errorf("read the migration ledger: %w", err)
	}
	rows, err = pgx.CollectRows(r, func(row pgx.CollectableRow) (Applied, error) {
		var a Applied
		var k *int
		err := row.Scan(&a.Version, &a.Name, &a.Checksum, &a.AppliedAt, &k)
		if k != nil {
			a.CompatibleFrom = *k
		}
		return a, err
	})
	if err != nil {
		return false, nil, fmt.Errorf("read the migration ledger: %w", err)
	}
	return true, rows, nil
}

// ReadStatus reads the ledger and compares it with ms. It fails with ErrSchemaNewer,
// ErrChecksum or ErrLedger when the ledger is not a prefix of ms; a newer schema that allows this binary
// (section 5.9) is accepted and Ahead says by how much.
func ReadStatus(ctx context.Context, q Querier, ms []Migration) (Status, error) {
	_, applied, err := readLedger(ctx, q)
	if err != nil {
		return Status{}, err
	}
	pending, ahead, err := compareAccepting(applied, ms)
	if err != nil {
		return Status{}, err
	}
	return Status{Applied: applied, Pending: pending, Version: len(applied), Want: len(ms), Ahead: ahead}, nil
}

// Check returns a nil error only when the ledger equals ms exactly: same versions, names, checksums.
// Otherwise ErrNoSchema, ErrSchemaOlder, ErrSchemaNewer, ErrChecksum or ErrLedger, wrapped with
// the detail of sprint 1.2, section 5.8. A schema newer than the binary's is accepted when every migration
// beyond it declares that this binary may run on it (sprint 8.2, section 5.9); ahead is the number of schema
// versions the database has beyond the binary's, zero otherwise. Apply stays strict.
func Check(ctx context.Context, q Querier, ms []Migration) (ahead int, err error) {
	exists, applied, err := readLedger(ctx, q)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, fmt.Errorf("%w; run \"pandokos migrate\"", ErrNoSchema)
	}
	pending, ahead, err := compareAccepting(applied, ms)
	if err != nil {
		return 0, err
	}
	if len(pending) > 0 {
		return 0, fmt.Errorf("%w: schema version %d, this binary needs version %d; run \"pandokos migrate\"", ErrSchemaOlder, len(applied), len(ms))
	}
	return ahead, nil
}

// preflight checks the server and the roles before any migration runs.
func preflight(ctx context.Context, q Querier, owner string, runtime []string) error {
	var num int
	var version string
	if err := q.QueryRow(ctx, "SELECT pg_catalog.current_setting('server_version_num')::integer, pg_catalog.current_setting('server_version')").Scan(&num, &version); err != nil {
		return fmt.Errorf("preflight: %w", err)
	}
	if num < 160000 {
		return fmt.Errorf("%w: the server reports %s", ErrServerVersion, version)
	}

	names := append([]string{owner}, runtime...)
	rows, err := q.Query(ctx, "SELECT r.rolname, r.rolsuper OR r.rolbypassrls FROM pg_catalog.pg_roles r WHERE r.rolname = ANY($1)", names)
	if err != nil {
		return fmt.Errorf("preflight: %w", err)
	}
	privileged := map[string]bool{}
	for rows.Next() {
		var name string
		var p bool
		if err := rows.Scan(&name, &p); err != nil {
			return fmt.Errorf("preflight: %w", err)
		}
		privileged[name] = p
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("preflight: %w", err)
	}
	for _, n := range names {
		if _, ok := privileged[n]; !ok {
			return fmt.Errorf("%w: %s; create the roles first (docs/operations/database.md)", ErrRoleMissing, n)
		}
	}
	for _, n := range names {
		if privileged[n] {
			return fmt.Errorf("%w: %s is a superuser or has BYPASSRLS", ErrRolePrivileged, n)
		}
	}

	var user string
	var canAct bool
	if err := q.QueryRow(ctx, "SELECT session_user::text, COALESCE((SELECT rolsuper FROM pg_catalog.pg_roles WHERE rolname = session_user), false) OR pg_catalog.pg_has_role(session_user, $1::text, 'SET')", owner).Scan(&user, &canAct); err != nil {
		return fmt.Errorf("preflight: %w", err)
	}
	if !canAct {
		return fmt.Errorf("%w: grant %s to %q", ErrNotOwner, owner, user)
	}
	return nil
}

// Options are the choices of one run of ApplyWith.
type Options struct {
	// RollingOnly applies nothing when a pending migration does not allow the binaries that run on the
	// schema now: it needs a binary of its own schema version or later (sprint 8.2, section 5.9).
	RollingOnly bool
}

// ErrNotRolling is the cause of a *NotRollingError.
var ErrNotRolling = errors.New("a pending migration does not run alongside binaries of the current schema")

// NotRollingError is what a run with RollingOnly returns, with nothing applied, for the first pending
// migration whose compatible-from is above the schema version of the database.
type NotRollingError struct {
	Migration      Migration
	CompatibleFrom int // the header's value; the migration's own version when it has none
	SchemaVersion  int // the schema version of the database
}

func (e *NotRollingError) Error() string {
	return fmt.Sprintf("%v: migration %s declares compatible-from %d and the schema is at version %d", ErrNotRolling, e.Migration.ID(), e.CompatibleFrom, e.SchemaVersion)
}

// Is makes errors.Is(err, ErrNotRolling) true.
func (e *NotRollingError) Is(target error) bool { return target == ErrNotRolling }

// Apply applies the pending migrations of ms. pandokosVersion is recorded in the ledger. It is strict: a
// ledger with a row the binary does not have is ErrSchemaNewer however it was written.
func Apply(ctx context.Context, conn *pgx.Conn, ms []Migration, pandokosVersion string) (Result, error) {
	return ApplyWith(ctx, conn, ms, pandokosVersion, Options{})
}

// ApplyWith is Apply with options.
func ApplyWith(ctx context.Context, conn *pgx.Conn, ms []Migration, pandokosVersion string, o Options) (Result, error) {
	if err := preflight(ctx, conn, OwnerRole, RuntimeRoles); err != nil {
		return Result{}, err
	}
	_, applied, err := readLedger(ctx, conn)
	if err != nil {
		return Result{}, err
	}
	pending, err := compare(applied, ms)
	if err != nil {
		return Result{}, err
	}
	res := Result{Version: len(applied)}
	if o.RollingOnly && len(applied) > 0 {
		for _, m := range pending {
			k := m.CompatibleFrom
			if k == 0 {
				k = m.Version
			}
			if k > len(applied) {
				return res, &NotRollingError{Migration: m, CompatibleFrom: k, SchemaVersion: len(applied)}
			}
		}
	}
	for _, m := range pending {
		did, err := applyOne(ctx, conn, m, pandokosVersion)
		if err != nil {
			return res, fmt.Errorf("migration %s: %w", m.ID(), err)
		}
		if did {
			res.Applied = append(res.Applied, m)
		}
		res.Version = m.Version
	}
	return res, nil
}

// applyOne applies one migration in one transaction. Nothing in it is session state: the role and
// the timeout are transaction-local and the lock is a transaction-level lock, so that it works
// through a transaction-mode pooler. It reports false when a concurrent migrator already did it.
func applyOne(ctx context.Context, conn *pgx.Conn, m Migration, pandokosVersion string) (bool, error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rctx) // an error after Commit is expected and irrelevant
	}()
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{OwnerRole}.Sanitize()); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "SELECT pg_catalog.pg_advisory_xact_lock($1)", LockKey); err != nil {
		return false, err
	}
	_, rows, err := readLedger(ctx, tx)
	if err != nil {
		return false, err
	}
	if len(rows) >= m.Version {
		if r := rows[m.Version-1]; r.Name != m.Name || r.Checksum != m.Checksum {
			return false, fmt.Errorf("%w: %s", ErrChecksum, m.ID())
		}
		return false, tx.Commit(ctx)
	}
	if len(rows) != m.Version-1 {
		return false, fmt.Errorf("%w: expected version %d, found %d", ErrLedger, m.Version-1, len(rows))
	}
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '10s'"); err != nil {
		return false, err
	}
	// No arguments: the driver uses the simple protocol and the file may hold many statements.
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return false, err
	}
	if m.Version >= headerFrom {
		_, err = tx.Exec(ctx, "INSERT INTO pandokos.schema_migration (version, name, checksum, pandokos_version, compatible_from) VALUES ($1, $2, $3, $4, NULLIF($5, 0))",
			m.Version, m.Name, m.Checksum, pandokosVersion, m.CompatibleFrom)
	} else {
		_, err = tx.Exec(ctx, "INSERT INTO pandokos.schema_migration (version, name, checksum, pandokos_version) VALUES ($1, $2, $3, $4)",
			m.Version, m.Name, m.Checksum, pandokosVersion)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
