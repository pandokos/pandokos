// Package gwmove is the gateway's part of the move of a tenant between cells (sprint 14.3, section 5.10): its
// tables, the refusals of their dependencies, the usage partitions, the secrets of a bundle without their
// plaintext, and the credentials that arrive revoked.
package gwmove

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// Owner is the name of the module.
const Owner = "llm-gateway"

// credentialDomain is the key domain of the sealed provider credentials of a bundle.
var credentialDomain = func() vault.Domain {
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		panic(err)
	}
	return d
}()

// The columns of provider_credential the move reads by position, in the order of the schema. The export and
// the import check them against the catalogue, so that a migration that changes the table cannot slip past
// the offline step.
var columnsCredential = []string{"tenant_id", "id", "provider", "label", "description", "state", "is_default", "key_version", "secret",
	"fingerprint", "hint", "expires_at", "validated_at", "rotated_at", "state_changed_at", "state_changed_by", "state_reason", "created_at", "updated_at"}

// columnsGrant are the columns of model_tenant_grant, which the move reads by position: the model is the first.
var columnsGrant = []string{"model_id", "tenant_id", "created_at"}

// grantDropped is why the import drops a grant of the tenant: in a cell whose governance is converted, a tenant holds
// only the models its organization holds, and at the import the tenant has no organization there yet.
const grantDropped = "the tenant's organization in this cell does not hold the model (the platform grants a model to the organization, the organization to its tenants)"

// maskRevoked is what the comparison leaves out of the credentials of a bundle imported without its secrets:
// they arrive revoked.
var maskRevoked = []string{"secret", "state", "state_changed_at", "state_changed_by", "state_reason", "updated_at"}

const (
	// The first and the last month of the tenant's usage.
	sqlUsageRange = "SELECT to_char(min(started_at AT TIME ZONE 'UTC'), 'YYYY-MM'), to_char(max(started_at AT TIME ZONE 'UTC'), 'YYYY-MM')" +
		" FROM pandokos.usage_record WHERE " + byTenant

	// sqlOwnerRole makes the partitions the owner's, as the migrations' own are: the transfer user is a member
	// of the role, and a table it owned would keep it from being dropped when the move is over.
	sqlOwnerRole        = "SET LOCAL ROLE pandokos_owner"
	sqlEnsurePartitions = "SELECT pandokos.ensure_usage_partitions_range($1::date, $2::date)"

	// The preflight of the import: what the destination already holds.
	sqlProviderClash = "SELECT id::text, name FROM pandokos.provider WHERE id = $1::uuid OR name = $2"
	sqlEndpointClash = "SELECT id::text, provider_id::text, name FROM pandokos.provider_endpoint" +
		" WHERE id = $1::uuid OR (provider_id = $2::uuid AND name = $3)"
	sqlModelClash = "SELECT id::text, provider_id::text, name, upstream_id FROM pandokos.model" +
		" WHERE id = $1::uuid OR (provider_id = $2::uuid AND (name = $3 OR upstream_id = $4))"

	// After a dependency was inserted: it is there, by identifier.
	sqlProviderThere = "SELECT count(*) FROM pandokos.provider WHERE id = $1::uuid AND name = $2"
	sqlEndpointThere = "SELECT count(*) FROM pandokos.provider_endpoint WHERE id = $1::uuid AND provider_id = $2::uuid AND name = $3"
	sqlModelThere    = "SELECT count(*) FROM pandokos.model WHERE id = $1::uuid AND provider_id = $2::uuid AND name = $3 AND upstream_id = $4"

	// --without-secrets: the credentials arrive revoked, with no secret.
	// sqlGrantKept says whether the cell keeps a grant of the tenant: it does while its governance is not converted
	// (the conversion mirrors every grant of a tenant to its organization), and afterwards only for a model the
	// tenant's organization holds.
	sqlGrantKept = "SELECT NOT EXISTS (SELECT 1 FROM pandokos.governance_state s WHERE s.converted_at IS NOT NULL)" +
		" OR EXISTS (SELECT 1 FROM pandokos.model_organization_grant g" +
		" JOIN pandokos.organization_tenant l ON l.organization_id = g.organization_id" +
		" WHERE l." + byTenant + " AND g.model_id = $1::uuid)"

	sqlRevokeCredentials = "UPDATE pandokos.provider_credential SET state = 'revoked', secret = NULL, state_changed_at = now()," +
		" state_changed_by = 'platform', state_reason = 'moved without its secret', updated_at = now()" +
		" WHERE " + byTenant + " AND state <> 'revoked'"
)

// Part is the gateway's part of the move.
func Part() tenantmove.Part {
	return tenantmove.Part{
		Owner:          Owner,
		Tables:         append([]tenantmove.Table(nil), tables...),
		Columns:        map[string][]string{"provider_credential": columnsCredential, "model_tenant_grant": columnsGrant},
		Keep:           map[string]func(context.Context, pgx.Tx, tenantmove.Row) (string, error){"model_tenant_grant": keepGrant},
		Manifest:       manifest,
		BeforeImport:   ensurePartitions,
		Preflight:      preflight,
		AfterImport:    revokeCredentials,
		CheckImported:  dependenciesThere,
		CheckSecrets:   CheckSecrets,
		Masked:         masked,
		Released:       released,
		ExportWarnings: exportWarnings,
	}
}

// keepGrant keeps a grant of the tenant the cell allows, and gives the reason it drops one it does not.
func keepGrant(ctx context.Context, tx pgx.Tx, r tenantmove.Row) (string, error) {
	if len(r) != len(columnsGrant) {
		return "", fmt.Errorf("gwmove: a grant of %d fields, want %d", len(r), len(columnsGrant))
	}
	var kept bool
	if err := tx.QueryRow(ctx, sqlGrantKept, string(r[0])).Scan(&kept); err != nil {
		return "", fmt.Errorf("gwmove: cannot check a grant: %w", err)
	}
	if kept {
		return "", nil
	}
	return grantDropped, nil
}

// manifest writes the first and the last month of the tenant's usage in the manifest; a tenant with none keeps
// the month the kernel put there.
func manifest(ctx context.Context, tx pgx.Tx, m *tenantmove.Manifest) error {
	var first, last *string
	if err := tx.QueryRow(ctx, sqlUsageRange).Scan(&first, &last); err != nil {
		return fmt.Errorf("cannot read the range of the usage: %w", err)
	}
	if first != nil && last != nil {
		m.Usage = tenantmove.UsageRange{FirstMonth: *first, LastMonth: *last}
	}
	return nil
}

// exportWarnings says how many ceilings of the tenant's organization name the tenant: they are not carried.
func exportWarnings(ctx context.Context, tx pgx.Tx) ([]string, error) {
	var n int64
	if err := tx.QueryRow(ctx, released[0].Count).Scan(&n); err != nil {
		return nil, fmt.Errorf("cannot count the ceilings of the organization: %w", err)
	}
	if n == 0 {
		return nil, nil
	}
	return []string{fmt.Sprintf("organization ceilings are not carried: %d", n)}, nil
}

// ensurePartitions creates the monthly partitions of the usage range of the bundle.
func ensurePartitions(ctx context.Context, conn *pgx.Conn, m *tenantmove.Manifest) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, sqlOwnerRole); err != nil {
		return fmt.Errorf("cannot act as the owner role: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlEnsurePartitions, m.Usage.FirstMonth+"-01", m.Usage.LastMonth+"-01"); err != nil {
		return fmt.Errorf("cannot make the usage partitions: %w", err)
	}
	return tx.Commit(ctx)
}

// preflight refuses a provider, an endpoint or a model of the bundle that clashes with one of the cell, and
// keeps the rows the cell lacks.
func preflight(_ context.Context, p *tenantmove.Preflight) error {
	name := func(r tenantmove.BundleRow) string { return r["name"] }
	for _, d := range []tenantmove.Dependency{
		{Table: "provider", Clash: sqlProviderClash,
			Args:  func(r tenantmove.BundleRow) []any { return []any{r["id"], r["name"]} },
			Equal: func(g []string, r tenantmove.BundleRow) bool { return g[0] == r["id"] && g[1] == r["name"] }, Label: name},
		{Table: "provider_endpoint", Clash: sqlEndpointClash,
			Args: func(r tenantmove.BundleRow) []any { return []any{r["id"], r["provider_id"], r["name"]} },
			Equal: func(g []string, r tenantmove.BundleRow) bool {
				return g[0] == r["id"] && g[1] == r["provider_id"] && g[2] == r["name"]
			}, Label: name},
		{Table: "model", Clash: sqlModelClash,
			Args: func(r tenantmove.BundleRow) []any {
				return []any{r["id"], r["provider_id"], r["name"], r["upstream_id"]}
			},
			Equal: func(g []string, r tenantmove.BundleRow) bool {
				return g[0] == r["id"] && g[1] == r["provider_id"] && g[2] == r["name"] && g[3] == r["upstream_id"]
			}, Label: name},
	} {
		if err := p.Dependency(d); err != nil {
			return err
		}
	}
	return nil
}

// dependenciesThere checks that the dependencies of the bundle are in the cell once the import is proved.
func dependenciesThere(ctx context.Context, tx pgx.Tx, o tenantmove.ImportOptions) error {
	for _, d := range []struct {
		table, sql string
		cols       []string
	}{
		{"provider", sqlProviderThere, []string{"id", "name"}},
		{"provider_endpoint", sqlEndpointThere, []string{"id", "provider_id", "name"}},
		{"model", sqlModelThere, []string{"id", "provider_id", "name", "upstream_id"}},
	} {
		if err := tenantmove.CheckThere(ctx, tx, o.BundleDir, d.table, d.sql, d.cols...); err != nil {
			return err
		}
	}
	return nil
}

// revokeCredentials revokes the credentials of an import without secrets, before the comparison: it leaves out
// the columns that changes (masked).
func revokeCredentials(ctx context.Context, tx pgx.Tx, o tenantmove.ImportOptions, rep *tenantmove.ImportReport) error {
	if !o.WithoutSecrets {
		return nil
	}
	tag, err := tx.Exec(ctx, sqlRevokeCredentials)
	if err != nil {
		return fmt.Errorf("cannot revoke the credentials: %w", err)
	}
	rep.LeftBehind = append(rep.LeftBehind, fmt.Sprintf("provider_credential: %d credentials arrived revoked, with no secret: create them again", tag.RowsAffected()))
	return nil
}

// masked is what the comparison leaves out of a table of the gateway.
func masked(table string, withoutSecrets bool) []string {
	if table == "provider_credential" && withoutSecrets {
		return maskRevoked
	}
	return nil
}

// CheckSecrets opens every sealed credential of the bundle in dir with the data keys, in memory, and compares
// its fingerprint. It returns how many credentials opened. It is the one place where module code touches a
// data key: the move runs offline on the text of a bundle, where there is no database for an unsealer, and
// the keys are the kernel's: open gives the one of a key version in the domain asked for.
func CheckSecrets(dir string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error) {
	lines, err := tenantmove.ReadRows(dir, "provider_credential")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range lines {
		if f.Len() < len(columnsCredential) {
			return 0, errors.New("a row of provider_credential.copy has too few fields")
		}
		sealed, err := f.Field(8)
		if err != nil {
			return 0, err
		}
		if sealed.Null {
			continue // revoked: no secret
		}
		raw, err := sealed.Bytea()
		if err != nil {
			return 0, errors.New("a sealed credential is not a bytea")
		}
		credID, err := f.Field(1)
		if err != nil {
			return 0, err
		}
		kv, err := f.Field(7)
		if err != nil {
			return 0, err
		}
		dk, err := open(credentialDomain, string(kv.Text))
		if err != nil {
			return 0, fmt.Errorf("a sealed credential %w", err)
		}
		plain, err := dk.Open(string(credID.Text), raw)
		if err != nil {
			return 0, errors.New("a sealed credential of the bundle does not open with its data key")
		}
		got, ferr := dk.Fingerprint(plain)
		clear(plain)
		if ferr != nil {
			return 0, errors.New("a sealed credential of the bundle cannot be fingerprinted")
		}
		fp, err := f.Field(9)
		if err != nil || !bytes.Equal([]byte(got), fp.Text) {
			return 0, errors.New("a sealed credential of the bundle does not match its fingerprint")
		}
		n++
	}
	return n, nil
}
