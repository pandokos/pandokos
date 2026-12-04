package dbtest

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestTransferUserHoldsTheTwoRights(t *testing.T) {
	d := NewMigrated(t)
	user, pwFile := TransferUser(t, d)
	raw, err := os.ReadFile(pwFile)
	if err != nil {
		t.Fatal(err)
	}
	pw := strings.TrimSpace(string(raw))
	if info, err := os.Stat(pwFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("password file: %v, %v", info, err)
	}
	found := false
	for _, p := range d.Passwords() {
		found = found || p == pw
	}
	if !found {
		t.Error("the password of the transfer user is not in Passwords")
	}
	conn := d.ConnectWith(t, d.options(user, pw))
	var bypass, canSet bool
	if err := conn.QueryRow(t.Context(),
		`SELECT rolbypassrls, has_parameter_privilege(current_user, 'session_replication_role', 'SET')
		   FROM pg_roles WHERE rolname = current_user`).Scan(&bypass, &canSet); err != nil {
		t.Fatal(err)
	}
	if !bypass || !canSet {
		t.Errorf("bypassrls %v, set privilege %v", bypass, canSet)
	}
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
		t.Errorf("SET LOCAL session_replication_role: %v", err)
	}
	_ = tx.Rollback(t.Context())
}

func TestPlainOwnerMemberLacksTheTwoRights(t *testing.T) {
	d := NewMigrated(t)
	user, pwFile := PlainOwnerMember(t, d)
	raw, err := os.ReadFile(pwFile)
	if err != nil {
		t.Fatal(err)
	}
	conn := d.ConnectWith(t, d.options(user, strings.TrimSpace(string(raw))))
	var bypass, canSet, member bool
	if err := conn.QueryRow(t.Context(),
		`SELECT rolbypassrls, has_parameter_privilege(current_user, 'session_replication_role', 'SET'),
		        pg_has_role(current_user, 'pandokos_owner', 'MEMBER')
		   FROM pg_roles WHERE rolname = current_user`).Scan(&bypass, &canSet, &member); err != nil {
		t.Fatal(err)
	}
	if bypass || canSet || !member {
		t.Errorf("bypassrls %v, set privilege %v, member %v", bypass, canSet, member)
	}
}

func TestMoveUsersAreDroppedAtCleanup(t *testing.T) {
	var names []string
	t.Run("make", func(t *testing.T) {
		d := NewMigrated(t)
		a, _ := TransferUser(t, d)
		b, _ := PlainOwnerMember(t, d)
		names = []string{a, b}
	})
	d := NewMigrated(t)
	d.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		for _, n := range names {
			var count int
			if err := c.QueryRow(ctx, "SELECT count(*) FROM pg_roles WHERE rolname = $1", n).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Errorf("role %s survived the test", n)
			}
		}
	})
}
