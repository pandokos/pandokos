package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
)

const userCheck = `SELECT current_user::text,
       r.rolsuper,
       r.rolbypassrls,
       pg_catalog.pg_has_role(current_user, $1::text, 'USAGE'),
       pg_catalog.pg_has_role(current_user, 'pandokos_owner', 'MEMBER'),
       pg_catalog.pg_has_role(current_user, $2::text, 'MEMBER'),
       pg_catalog.pg_has_role(current_user, $3::text, 'MEMBER'),
       (SELECT count(*) FROM pg_catalog.pg_class c
          JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
         WHERE n.nspname = 'pandokos' AND c.relowner = r.oid)
  FROM pg_catalog.pg_roles r
 WHERE r.rolname = current_user`

// Check connects and verifies the database user and the schema (sprint 1.2, section 5.8). Every
// error is prefixed "database (<role>): ".
func (db *DB) Check(ctx context.Context) error {
	if err := db.check(ctx); err != nil {
		return fmt.Errorf("database (%s): %w", db.role, err)
	}
	return nil
}

func (db *DB) check(ctx context.Context) error {
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("cannot connect: %w", err)
	}
	defer conn.Release()

	var others []string
	for _, r := range migrate.RuntimeRoles {
		if r != db.role.DatabaseRole() {
			others = append(others, r)
		}
	}
	var (
		user                           string
		super, bypass, member, isOwner bool
		inOther1, inOther2             bool
		owned                          int64
	)
	if err := conn.QueryRow(ctx, userCheck, db.role.DatabaseRole(), others[0], others[1]).
		Scan(&user, &super, &bypass, &member, &isOwner, &inOther1, &inOther2, &owned); err != nil {
		return fmt.Errorf("cannot check the database user: %w", err)
	}
	// A superuser is a member of everything, so it is tested first; the first failure wins.
	switch {
	case super:
		return fmt.Errorf("user %q is a superuser; a runtime role must not be", user)
	case bypass:
		return fmt.Errorf("user %q has BYPASSRLS; a runtime role must not", user)
	case !member:
		return fmt.Errorf("user %q is not a member of %s", user, db.role.DatabaseRole())
	case isOwner:
		return fmt.Errorf("user %q is a member of pandokos_owner; a runtime role must not own the schema", user)
	case inOther1:
		return fmt.Errorf("user %q is also a member of %s; each role needs its own database user", user, others[0])
	case inOther2:
		return fmt.Errorf("user %q is also a member of %s; each role needs its own database user", user, others[1])
	case owned > 0:
		return fmt.Errorf("user %q owns objects in schema pandokos; a runtime role must own nothing", user)
	}
	ahead, err := migrate.Check(ctx, conn, db.migrations)
	if err == nil {
		db.setAhead(ahead)
	}
	return err
}

// Ready is the readiness check: the database answers and the schema still matches the binary: the ledger is the
// binary's, or longer by migrations that all declare that this binary may run on them (sprint 8.2, section 5.9).
// The ledger is read in full only when its length changes.
func (db *DB) Ready(ctx context.Context) error {
	var n, highest int64
	if err := db.pool.QueryRow(ctx, "SELECT count(*), COALESCE(max(version), 0) FROM pandokos.schema_migration").Scan(&n, &highest); err != nil {
		return fmt.Errorf("database (%s): %w", db.role, err)
	}
	want := int64(len(db.migrations))
	if n == want && highest == want {
		db.setAhead(0)
		return nil
	}
	if n != highest || n < want {
		db.setAhead(0)
		return db.schemaChanged(highest, want)
	}
	db.readyMu.Lock()
	defer db.readyMu.Unlock()
	if db.readyN == n {
		if !db.readyOK {
			return db.schemaChanged(highest, want)
		}
		return nil
	}
	check := db.ledgerCheck
	if check == nil {
		check = func(ctx context.Context) (int, error) { return migrate.Check(ctx, db.pool, db.migrations) }
	}
	ahead, err := check(ctx)
	if err != nil && !isVerdict(err) {
		// A failure to read the ledger (a dropped connection, a timeout) says nothing of the schema: it is
		// returned as it is and not remembered, so that the next probe judges again.
		return fmt.Errorf("database (%s): %w", db.role, err)
	}
	db.readyN, db.readyOK = n, err == nil
	db.setAhead(ahead)
	if err != nil {
		return db.schemaChanged(highest, want)
	}
	return nil
}

// isVerdict reports whether err is the migrator's judgement of the ledger, and not a failure to read it.
func isVerdict(err error) bool {
	return errors.Is(err, migrate.ErrSchemaNewer) || errors.Is(err, migrate.ErrChecksum) || errors.Is(err, migrate.ErrLedger)
}

func (db *DB) schemaChanged(highest, want int64) error {
	return fmt.Errorf("database (%s): the schema changed: version %d, this binary needs version %d", db.role, highest, want)
}
