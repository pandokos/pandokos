package dbtest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store/migrations"
)

// The users of the move of a tenant (sprint 8.3, section 5.4). They are members of pandokos_owner like the
// operator's transfer user is, and are created by the test cluster's superuser. A privilege role is
// cluster-wide, so each user has a random name and is dropped at cleanup, after the parameter privilege is
// revoked (a role that holds one cannot be dropped).

// TransferUser creates a login "pandokos_transfer_<random>" that is a member of pandokos_owner, with
// BYPASSRLS and the privilege to SET session_replication_role, as the database administrator makes it for a
// move. It returns the user name and the path of a file (mode 0600) that holds its password. The password
// is returned by Passwords, so that suites register it with their canary set. The user is removed at
// cleanup.
func TransferUser(tb testing.TB, db *Database) (user, passwordFile string) {
	tb.Helper()
	return db.moveUser(tb, true)
}

// PlainOwnerMember creates a login that is a member of pandokos_owner without the two rights of
// TransferUser (no BYPASSRLS, no privilege on session_replication_role): the user a move must refuse. It
// returns the user name and the path of its password file, and is removed at cleanup.
func PlainOwnerMember(tb testing.TB, db *Database) (user, passwordFile string) {
	tb.Helper()
	return db.moveUser(tb, false)
}

func (d *Database) moveUser(tb testing.TB, transfer bool) (user, passwordFile string) {
	tb.Helper()
	user = "pandokos_transfer_" + randHex(tb, 6)
	attrs := "NOBYPASSRLS"
	if transfer {
		attrs = "BYPASSRLS"
	} else {
		user = "pandokos_transfer_plain_" + randHex(tb, 6)
	}
	pw := randHex(tb, 16)
	ctx, cancel := ctx30()
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, d.s.admin)
	if err != nil {
		tb.Fatalf("cannot reach the test database: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	var create string
	if err := admin.QueryRow(ctx,
		`SELECT format('CREATE ROLE %I LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION '||$3::text||' PASSWORD %L IN ROLE pandokos_owner', $1::text, $2::text)`,
		user, pw, attrs).Scan(&create); err != nil {
		tb.Fatalf("building the CREATE ROLE statement: %v", err)
	}
	if _, err := admin.Exec(ctx, create); err != nil {
		tb.Fatalf("creating the transfer user: %v", err)
	}
	// The cleanup is registered before the grant, so that a failed grant still drops the role.
	tb.Cleanup(func() {
		c, cancel := ctx30()
		defer cancel()
		conn, err := pgx.ConnectConfig(c, d.s.admin)
		if err != nil {
			tb.Logf("cleanup: transfer user: %v", err)
			return
		}
		defer func() { _ = conn.Close(c) }()
		if err := parameterPrivilege(c, conn, false, user); err != nil {
			tb.Logf("cleanup: revoke: %v", err)
		}
		if _, err := conn.Exec(c, "DROP ROLE IF EXISTS "+ident(user)); err != nil {
			tb.Logf("cleanup: drop role: %v", err)
		}
	})
	if transfer {
		if err := parameterPrivilege(ctx, admin, true, user); err != nil {
			tb.Fatalf("granting the parameter privilege: %v", err)
		}
	}
	d.s.mu.Lock()
	d.s.moveSecrets = append(d.s.moveSecrets, pw)
	d.s.mu.Unlock()
	passwordFile = filepath.Join(tb.TempDir(), "transfer.password")
	if err := os.WriteFile(passwordFile, []byte(pw+"\n"), 0o600); err != nil {
		tb.Fatal(err)
	}
	if err := os.Chmod(passwordFile, 0o600); err != nil {
		tb.Fatal(err)
	}
	return user, passwordFile
}

// ReplicationRolePrivilege grants the user the privilege to SET session_replication_role, as the database
// administrator does for a move, and revokes it at cleanup (a role that holds it cannot be dropped).
func (d *Database) ReplicationRolePrivilege(tb testing.TB, user string) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, d.s.admin)
	if err != nil {
		tb.Fatalf("cannot reach the test database: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	tb.Cleanup(func() {
		c, cancel := ctx30()
		defer cancel()
		conn, err := pgx.ConnectConfig(c, d.s.admin)
		if err != nil {
			tb.Logf("cleanup: parameter privilege: %v", err)
			return
		}
		defer func() { _ = conn.Close(c) }()
		if err := parameterPrivilege(c, conn, false, user); err != nil {
			tb.Logf("cleanup: revoke: %v", err)
		}
	})
	if err := parameterPrivilege(ctx, admin, true, user); err != nil {
		tb.Fatalf("granting the parameter privilege: %v", err)
	}
}

// parameterLock is the key of the advisory lock that serializes the grants and revocations of
// session_replication_role.
const parameterLock = 0x70646b5f70616361 // "pdk_paca"

// parameterPrivilege grants or revokes SET ON PARAMETER session_replication_role, one at a time across every
// test process of the cluster. The privileges of a parameter are one row of pg_parameter_acl, a catalog shared
// by the whole cluster, and PostgreSQL updates it without a lock: two tests that grant or revoke at the same
// moment, in any database, fail with "tuple concurrently updated" or "tuple concurrently deleted" (the
// revocation of the last holder deletes the row). conn is a connection to the maintenance database, which every
// test process uses, so that the advisory lock is the same for all of them.
func parameterPrivilege(ctx context.Context, conn *pgx.Conn, grant bool, user string) error {
	stmt := "REVOKE SET ON PARAMETER session_replication_role FROM " + ident(user)
	if grant {
		stmt = "GRANT SET ON PARAMETER session_replication_role TO " + ident(user)
	}
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(parameterLock)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, stmt)
		return err
	})
}

// Need0019 fails the test, naming the reason, while the migrations the binary embeds stop at schema 18: the
// tests of cell_other_tenants and of
// ensure_usage_partitions_range (sprint 8.3, section 5.11) need migration 0019, and a missing file must be
// the reason they fail, not an obscure SQL error.
func Need0019(tb testing.TB) {
	tb.Helper()
	ms, err := migrations.Load()
	if err != nil {
		tb.Fatal(err)
	}
	if n := len(ms); n < 19 {
		tb.Fatalf("schema %d: migration 0019_cells_mutual_tls.sql is not there yet", n)
	}
}

// Need0020 fails the test with a clear reason when migration 0020 (certificate-bound tokens: the binding members
// of the issuer registrations and certificate_bound of the ledger) is not in the build, so that the tests of
// sprint 8.4 fail for the missing migration and not for an obscure SQL error.
func Need0020(tb testing.TB) {
	tb.Helper()
	ms, err := migrations.Load()
	if err != nil {
		tb.Fatal(err)
	}
	if n := len(ms); n < 20 {
		tb.Fatalf("schema %d: migration 0020_certificate_bound_tokens.sql is not there yet", n)
	}
}
