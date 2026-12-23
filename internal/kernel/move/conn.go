package move

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// connect opens the connection of the transfer user and closes it when the returned function is called.
func connect(ctx context.Context, t Target) (*pgx.Conn, func(), error) {
	conn, err := store.ConnectDirect(ctx, t.Conn, "pandokos-organization-move")
	if err != nil {
		return nil, nil, err
	}
	return conn, func() { _ = conn.Close(context.WithoutCancel(ctx)) }, nil
}

// checkRights returns the refusals of a user that lacks one of the two rights of the move, each with the
// statement that grants it.
func checkRights(ctx context.Context, conn *pgx.Conn) ([]string, error) {
	var bypass, canSet bool
	var user string
	if err := conn.QueryRow(ctx, sqlRights).Scan(&bypass, &canSet, &user); err != nil {
		return nil, fmt.Errorf("cannot read the rights of the user: %w", err)
	}
	var out []string
	if !bypass {
		out = append(out, fmt.Sprintf("the user %s cannot bypass row-level security: run ALTER ROLE %s BYPASSRLS", user, quoteIdent(user)))
	}
	if !canSet {
		out = append(out, fmt.Sprintf(textCannotReplicaRole, user, quoteIdent(user)))
	}
	return out, nil
}

// quoteIdent quotes a role name for the statement a refusal shows. It is for display only: no statement
// of the tool is built from it.
func quoteIdent(s string) string {
	out := []byte{'"'}
	for _, c := range []byte(s) {
		if c == '"' {
			out = append(out, '"')
		}
		out = append(out, c)
	}
	return string(append(out, '"'))
}

// The settings every transaction of the tool fixes, so that the text COPY writes does not depend on the
// server's or the role's defaults: a bundle exported on one cell and compared on another is the same text.
var sessionSettings = [][2]string{
	{"TimeZone", "UTC"}, {"DateStyle", "ISO, MDY"}, {"IntervalStyle", "postgres"},
	{"bytea_output", "hex"}, {"extra_float_digits", "1"}, {"client_encoding", "UTF8"},
}

// settle fixes the settings of the transaction and names its organization. The organization reaches every statement
// of its inventory through this setting; the tenant, which reaches those of the tenant's, is set by setTenant.
func settle(ctx context.Context, tx pgx.Tx, id organization.ID) error {
	for _, kv := range sessionSettings {
		if _, err := tx.Exec(ctx, sqlSetConfig, kv[0], kv[1]); err != nil {
			return fmt.Errorf("cannot set %s: %w", kv[0], err)
		}
	}
	return setOrganization(ctx, tx, id)
}

// setOrganization makes id the organization of the transaction.
func setOrganization(ctx context.Context, tx pgx.Tx, id organization.ID) error {
	if id.IsZero() {
		return errors.New("move: no organization")
	}
	if _, err := tx.Exec(ctx, sqlSetConfig, "app.organization_id", id.String()); err != nil {
		return fmt.Errorf("cannot set the organization: %w", err)
	}
	var got string
	if err := tx.QueryRow(ctx, sqlCurrentOrganization).Scan(&got); err != nil || got != id.String() {
		return errors.New("move: the transaction's organization is not the one asked for")
	}
	return nil
}

// setTenant makes id the tenant of the transaction.
func setTenant(ctx context.Context, tx pgx.Tx, id tenant.ID) error {
	if id.IsZero() {
		return errors.New("move: no tenant")
	}
	if _, err := tx.Exec(ctx, sqlSetConfig, "app.tenant_id", id.String()); err != nil {
		return fmt.Errorf("cannot set the tenant: %w", err)
	}
	var got string
	if err := tx.QueryRow(ctx, sqlCurrentTenant).Scan(&got); err != nil || got != id.String() {
		return errors.New("move: the transaction's tenant is not the one asked for")
	}
	return nil
}

// copyOut runs a COPY ... TO STDOUT statement of the inventory into w and returns the rows it wrote.
func copyOut(ctx context.Context, tx pgx.Tx, w io.Writer, sql string) (int64, error) {
	tag, err := tx.Conn().PgConn().CopyTo(ctx, w, sql)
	if err != nil {
		return 0, fmt.Errorf("copy out failed: %w", err)
	}
	return tag.RowsAffected(), nil
}

// copyIn runs a COPY ... FROM STDIN statement of the inventory with the rows of r and returns how many it wrote.
func copyIn(ctx context.Context, tx pgx.Tx, r io.Reader, sql string) (int64, error) {
	tag, err := tx.Conn().PgConn().CopyFrom(ctx, r, sql)
	if err != nil {
		return 0, fmt.Errorf("copy in failed: %w", err)
	}
	return tag.RowsAffected(), nil
}

// columns returns the columns of a table of the schema, in order, from the catalogue of the cell.
func columns(ctx context.Context, tx pgx.Tx, table string) ([]string, error) {
	rs, err := tx.Query(ctx, sqlColumns, "pandokos."+table)
	if err != nil {
		return nil, fmt.Errorf("cannot read the columns of %s: %w", table, err)
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var c string
		if err := rs.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rs.Err()
}

// The positions in columnsOrganizationSecret that the purpose of a row is made of.
const (
	columnOrganizationSecretID      = 1
	columnOrganizationSecretPurpose = 2
)

// The columns that the re-wrap of a bundle reads and writes by position, in the order of the schema. The
// export and the import check them against the catalogue, so that a migration that changes these tables
// cannot slip past the offline step.
var (
	columnsTenantDataKey   = []string{"tenant_id", "id", "version", "kek_version", "wrapped_key", "created_at", "updated_at"}
	columnsOrganizationKEK = []string{"organization_id", "version", "state", "kek_version", "wrapped_key", "created_at", "retired_at"}
	// The organization's secrets: the webhook's (and the previous one), up to the version of the previous secret, and the
	// sign-in provider's, up to the version of its secret.
	columnsOrganizationWebhook = []string{"organization_id", "url", "enabled", "secret", "secret_key_version", "secret_created_at", "previous_secret", "previous_secret_key_version"}
	columnsOrganizationSignin  = []string{"organization_id", "issuer", "client_id", "client_auth", "client_secret", "client_secret_key_version"}
	// A module's secret: its record and purpose, which the sealed value is bound to, the value and the key version.
	columnsOrganizationSecret = []string{"organization_id", "id", "purpose", "sealed", "key_version"}
	columnsDestination        = []string{"tenant_id", "id", "name", "description", "url", "event_types", "enabled", "secret", "secret_key_version",
		"secret_created_at", "previous_secret", "previous_secret_key_version", "previous_secret_expires_at", "created_at", "updated_at"}
)

// checkColumns compares the tables the re-wrap reads, the kernel's two and those the parts name, with the
// positions the tool relies on.
func checkColumns(ctx context.Context, tx pgx.Tx, parts []Part) error {
	read := map[string][]string{"tenant_data_key": columnsTenantDataKey, "event_destination": columnsDestination, "organization_kek": columnsOrganizationKEK,
		"organization_event_webhook": columnsOrganizationWebhook, "organization_signin_provider": columnsOrganizationSignin,
		"organization_secret": columnsOrganizationSecret}
	for _, p := range parts {
		maps.Copy(read, p.Columns)
	}
	for table, want := range read {
		got, err := columns(ctx, tx, table)
		if err != nil {
			return err
		}
		if len(got) < len(want) {
			return fmt.Errorf("move: %s does not have the columns this version moves", table)
		}
		for i := range want {
			if got[i] != want[i] {
				return fmt.Errorf("move: column %d of %s is %s, this version expects %s", i+1, table, got[i], want[i])
			}
		}
	}
	return nil
}
