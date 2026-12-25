package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// NewOrganization inserts an organization through Super (maximum of 100 tenants, no tenant, no key, no log
// row) under a new name and returns its ID. It is the organization-level counterpart of SeedTenant.
func NewOrganization(tb testing.TB, d *Database) organization.ID {
	tb.Helper()
	return d.NewOrganizationNamed(tb, "org-"+randHex(tb, 6), 100)
}

// NewOrganizationNamed inserts an organization with the given name and maximum of tenants through Super.
func (d *Database) NewOrganizationNamed(tb testing.TB, name string, maxTenants int) organization.ID {
	tb.Helper()
	id := d.seedScalar(tb, "seed organization", `INSERT INTO pandokos.organization (name, max_tenants) VALUES ($1, $2) RETURNING id::text`, name, maxTenants)
	org, err := organization.ParseID(id)
	if err != nil {
		tb.Fatal(err)
	}
	return org
}

// SeedOrganizationTenant inserts an active tenant that belongs to the organization (a row of the link table), as
// the adoption and the functions of an organization leave it, and returns its ID. The tenant has no data key.
func (d *Database) SeedOrganizationTenant(tb testing.TB, org organization.ID, name string) tenant.ID {
	tb.Helper()
	return d.seedActiveTenant(tb, name, `WITH t AS (INSERT INTO pandokos.tenant (name) VALUES ($1) RETURNING id),
		l AS (INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, $2::uuid FROM t)
		SELECT id::text FROM t`, name, org.String())
}

// OrganizationOf returns the organization of a tenant, for the tests that need the one SeedTenant made.
func (d *Database) OrganizationOf(tb testing.TB, tid tenant.ID) organization.ID {
	tb.Helper()
	id := d.seedScalar(tb, "read the tenant's organization", `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tid.String())
	org, err := organization.ParseID(id)
	if err != nil {
		tb.Fatal(err)
	}
	return org
}

// SeedOrganizationKEK inserts version 1 of the key-encryption key of the organization as the active one, wrapped
// under the active installation version with random-looking bytes that no provider produced: it is a row, not a
// working key. Tests of the keyring create real versions through it.
func (d *Database) SeedOrganizationKEK(tb testing.TB, org organization.ID) {
	tb.Helper()
	d.seedExec(tb, "seed organization key version", `INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
		SELECT $1::uuid, COALESCE((SELECT max(k.version) FROM pandokos.organization_kek k WHERE k.organization_id = $1::uuid), 0) + 1, v.id, decode(repeat('ab', 61), 'hex')
		  FROM pandokos.kek_version v WHERE v.state = 'active'`, org.String())
}

// CompleteUpgrade records, through the function of the database and in platform scope, that the upgrade to the
// schema of the tree is complete (what `pandokos upgrade complete` does), and returns its answer.
func (d *Database) CompleteUpgrade(tb testing.TB) string {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	var out string
	err := pgx.BeginFunc(ctx, d.Super(tb), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT pandokos.upgrade_complete((SELECT max(version) FROM pandokos.schema_migration), 'test')`).Scan(&out)
	})
	if err != nil {
		tb.Fatalf("complete the upgrade: %v", err)
	}
	return out
}

// MirrorLegacyIdentity adopts the tenants and runs one pass of the conversion in platform scope, as the worker does: the issuers of tenants
// and the mappings that a v0.4 instance wrote become the organization's mirrors under the same identifiers, which is
// what a v0.5 instance authenticates with before the upgrade is complete.
func (d *Database) MirrorLegacyIdentity(tb testing.TB) {
	tb.Helper()
	d.AdoptTenants(tb)
	ctx, cancel := ctx30()
	defer cancel()
	err := pgx.BeginFunc(ctx, d.Super(tb), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `SELECT * FROM pandokos.identity_convert()`)
		return err
	})
	if err != nil {
		tb.Fatalf("mirror the identity of v0.4: %v", err)
	}
}

// InOrganization runs fn in an organization transaction of the role, as the product does (store.DB.WithOrganization).
func (d *Database) InOrganization(tb testing.TB, role store.Role, org organization.ID, fn func(ctx context.Context, tx store.Tx) error) error {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	return d.Open(tb, role).WithOrganization(ctx, org, fn)
}

// SealedOrganizationRow writes one row of an organization's audit log with the time given, in the place the chain
// gives it, with the hash the chain gives it (SealedRow for the log of an organization). It returns the number of
// the row. For tests of retention and of the verifier; never for a test of the seal itself.
func (d *Database) SealedOrganizationRow(tb testing.TB, org organization.ID, occurredAt time.Time, action string) int64 {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	tx, err := d.Super(tb).Begin(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	exec := func(sql string, args ...any) {
		tb.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			tb.Fatalf("sealed organization row: %v\n%s", err, sql)
		}
	}
	exec(`ALTER TABLE pandokos.organization_audit_event DISABLE TRIGGER organization_audit_event_seal`)
	exec(`INSERT INTO pandokos.organization_audit_chain (organization_id) VALUES ($1::uuid) ON CONFLICT (organization_id) DO NOTHING`, org.String())
	var head int64
	var prev []byte
	if err := tx.QueryRow(ctx, `SELECT seq, hash FROM pandokos.organization_audit_chain WHERE organization_id = $1::uuid FOR UPDATE`, org.String()).Scan(&head, &prev); err != nil {
		tb.Fatal(err)
	}
	seq := head + 1
	exec(`INSERT INTO pandokos.organization_audit_event (organization_id, id, occurred_at, seq, prev_hash, hash, actor_type, actor_id, actor_name, key_id, action,
			resource_type, resource_id, outcome, request_id, reason, detail)
		SELECT $1::uuid, i.id, $2, $3, $4, pandokos.audit_row_hash('organization:' || $1::text, $3, i.id, $2, 'platform', '', 'sealed-row', '', $5,
			'test', '', 'success', '', '', NULL, '{}'::jsonb, $4), 'platform', '', 'sealed-row', '', $5, 'test', '', 'success', '', '', '{}'::jsonb
		FROM (SELECT pandokos.uuid_v7() AS id) i`, org.String(), occurredAt.UTC(), seq, prev, action)
	exec(`UPDATE pandokos.organization_audit_chain c SET seq = e.seq, hash = e.hash FROM pandokos.organization_audit_event e
		WHERE c.organization_id = $1::uuid AND e.organization_id = c.organization_id AND e.seq = $2`, org.String(), seq)
	exec(`ALTER TABLE pandokos.organization_audit_event ENABLE TRIGGER organization_audit_event_seal`)
	if err := tx.Commit(ctx); err != nil {
		tb.Fatal(err)
	}
	return seq
}

// SeedOrganizationKey inserts a key of the organization with the given roles (organization-admin when none) through
// Super, with a service account of its own named key-<key id> as the conversion and the API leave it, and returns its
// key ID. The hash is of no secret: the key authenticates nobody.
func (d *Database) SeedOrganizationKey(tb testing.TB, org organization.ID, roles ...string) string {
	tb.Helper()
	keyID := newOrganizationKeyID(tb)
	account := d.SeedOrganizationServiceAccount(tb, org, "key-"+keyID, roles...)
	d.SeedOrganizationKeyOf(tb, org, account, keyID)
	return keyID
}

// SeedOrganizationKeyOf inserts a key of the service account of the organization under the key ID (a new one when
// empty) and returns the key ID. The hash is of no secret.
func (d *Database) SeedOrganizationKeyOf(tb testing.TB, org organization.ID, serviceAccountID, keyID string) string {
	tb.Helper()
	if keyID == "" {
		keyID = newOrganizationKeyID(tb)
	}
	d.seedExec(tb, "seed organization key", `INSERT INTO pandokos.organization_key (organization_id, key_id, service_account_id, secret_hash)
		VALUES ($1::uuid, $2, $3::uuid, sha256(convert_to($2::text, 'UTF8')))`, org.String(), keyID, serviceAccountID)
	return keyID
}

func newOrganizationKeyID(tb testing.TB) string {
	tb.Helper()
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		tb.Fatal(err)
	}
	return "o" + strings.ToLower(base32.StdEncoding.EncodeToString(raw)) // 16 characters of a-z and 2-7
}

// NewOrganization is the function NewOrganization as a method.
func (d *Database) NewOrganization(tb testing.TB) organization.ID {
	tb.Helper()
	return NewOrganization(tb, d)
}

// SuperQueryRow runs a query that returns one row as the superuser and scans it into dest (a pointer to the one
// column, or one pointer for each column).
func (d *Database) SuperQueryRow(tb testing.TB, sql string, dest any, args ...any) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	if err := d.Super(tb).QueryRow(ctx, sql, args...).Scan(dest); err != nil {
		tb.Fatalf("query: %v\n%s", err, sql)
	}
}

// QueryRow is SuperQueryRow, in the argument order of the tests that read what a worker wrote.
func (d *Database) QueryRow(tb testing.TB, sql string, dest any, args ...any) {
	tb.Helper()
	d.SuperQueryRow(tb, sql, dest, args...)
}

// AdoptTenants gives every tenant that has no organization one, as the admin role in platform scope (the call
// the admin listener makes at start); it returns the number of organizations created.
func (d *Database) AdoptTenants(tb testing.TB) int {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	var n int32
	err := d.admin(tb).Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		n, err = queries.New(tx).AdoptTenants(c)
		return err
	})
	if err != nil {
		tb.Fatalf("adopt the tenants: %v", err)
	}
	return int(n)
}

// RequestOrganizationDeletion moves an organization that has no tenant that is still alive to deleting, as the
// admin role in platform scope.
func (d *Database) RequestOrganizationDeletion(tb testing.TB, org organization.ID) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	err := d.admin(tb).Platform(ctx, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: string(organization.StateDeleting)})
		return err
	})
	if err != nil {
		tb.Fatalf("request the deletion of an organization: %v", err)
	}
}

// EraseOrganization requests the deletion of an organization that has no tenant and completes it, as the worker
// role does: its keys are destroyed and its state is deleted.
func (d *Database) EraseOrganization(tb testing.TB, org organization.ID) {
	tb.Helper()
	d.RequestOrganizationDeletion(tb, org)
	ctx, cancel := ctx30()
	defer cancel()
	err := d.Open(tb, store.RoleWorker).Platform(ctx, func(c context.Context, tx store.Tx) error {
		res, err := queries.New(tx).EraseOrganization(c, org.String())
		if err == nil && res != "erased" {
			err = fmt.Errorf("the erasure answered %q", res)
		}
		return err
	})
	if err != nil {
		tb.Fatalf("erase an organization: %v", err)
	}
}

// SeedDataKey inserts version 1 of the data key of the tenant, wrapped under the active installation version with
// bytes that no provider produced: a row, not a working key.
func (d *Database) SeedDataKey(tb testing.TB, tenantID string) {
	tb.Helper()
	d.seedExec(tb, "seed data key", `INSERT INTO pandokos.tenant_data_key (tenant_id, version, kek_version, wrapped_key)
		SELECT $1::uuid, 1, v.id, decode(repeat('cd', 61), 'hex') FROM pandokos.kek_version v WHERE v.state = 'active'`, tenantID)
}
