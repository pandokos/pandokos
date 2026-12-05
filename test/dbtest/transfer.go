package dbtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/store/migrations"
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
		if _, err := conn.Exec(c, "REVOKE SET ON PARAMETER session_replication_role FROM "+ident(user)); err != nil {
			tb.Logf("cleanup: revoke: %v", err)
		}
		if _, err := conn.Exec(c, "DROP ROLE IF EXISTS "+ident(user)); err != nil {
			tb.Logf("cleanup: drop role: %v", err)
		}
	})
	if transfer {
		if _, err := admin.Exec(ctx, "GRANT SET ON PARAMETER session_replication_role TO "+ident(user)); err != nil {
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

// Need0019 fails the test, naming the reason, while the migrations the binary embeds stop at schema 18: the
// tests of the tables of certificate scopes and mappings, of cell_other_tenants and of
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
