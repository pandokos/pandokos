package tenantmove

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// Class says how a table travels (sprint 8.3, section 5.5).
type Class string

// The classes of the inventory.
const (
	ClassRecord     Class = "record"     // moved as it is; equal at release
	ClassState      Class = "state"      // moved; may change at the source after the export
	ClassDependency Class = "dependency" // platform rows the tenant's rows point at
	ClassRebuilt    Class = "rebuilt"    // derived: rebuilt at the destination, not in the bundle
	ClassExcluded   Class = "excluded"   // stays with the cell
)

// Table is one row of the inventory. Every statement is a string constant: no statement is built from a
// table name, a column name or a value at run time, and the tenant reaches a statement through the
// cell's tenant setting of the transaction (app.tenant_id, set with a bound parameter) or a bound
// parameter.
type Table struct {
	Name   string
	Class  Class
	Export string // COPY (SELECT ...) TO STDOUT
	Import string // COPY pandokos.<t> FROM STDIN
	Delete string // DELETE ... WHERE <tenant filter>, used by release
	Count  string // SELECT count(*) ..., the zero count of release and the fixture's row count
	// Order is the place of the table in the import order, unique across owners (sprint 14.3, D-3).
	Order int
}

// Part is what one owner brings to the move (sprint 14.3, section 5.10). Every member but Owner may be nil.
type Part struct {
	Owner string
	// Tables are the owner's tables; each has its Order in the import order, unique across owners.
	Tables []Table
	// Columns names the tables whose columns the move reads by position, with the columns it expects.
	Columns map[string][]string
	// Manifest fills the members of the manifest that are the owner's, in the export's snapshot.
	Manifest func(ctx context.Context, tx pgx.Tx, m *Manifest) error
	// BeforeImport runs before the import's transaction, on the connection, in a transaction of its own (the
	// partitions of the usage).
	BeforeImport func(ctx context.Context, conn *pgx.Conn, m *Manifest) error
	// Preflight adds the owner's refusals to the import's, and the rows of its dependencies the cell lacks.
	Preflight func(ctx context.Context, p *Preflight) error
	// AfterImport writes in the import's transaction once the files are copied and the directories rebuilt,
	// before the comparison with the manifest, with the triggers still off: the proof covers what it wrote.
	AfterImport func(ctx context.Context, tx pgx.Tx, o ImportOptions, rep *ImportReport) error
	// CheckImported reads, after the comparison, what the import must have left in the cell (the dependencies
	// of the bundle); it writes nothing.
	CheckImported func(ctx context.Context, tx pgx.Tx, o ImportOptions) error
	// CheckSecrets opens, in memory, the sealed secrets of the owner's files in the bundle at dir and returns
	// how many opened. open gives the data key of a key version in the domain asked for.
	CheckSecrets func(dir string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error)
	// Released lists the tables of the owner that name the tenant and are not in the inventory (the inventory of
	// v0.4 is fixed): release deletes the rows of each with its Delete and counts the rest with its Count, and
	// they are not carried.
	Released []Table
	// ExportWarnings returns what the owner holds of the tenant that the bundle does not carry, one line each;
	// the export's report lists them. Nil for none.
	ExportWarnings func(ctx context.Context, tx pgx.Tx) ([]string, error)
	// Masked returns the columns of a table that the comparison leaves out (nil for none).
	Masked func(table string, withoutSecrets bool) []string
	// Keep says, for the tables of the owner it names, whether the cell keeps a row of the bundle: drop is "" to
	// keep it, else the reason the row is dropped. The import copies the rows kept only and reports the others
	// ("<table>: <n> rows dropped: <reason>"), and the comparison expects the rows kept only. A table it does not
	// name keeps every row.
	Keep map[string]func(ctx context.Context, tx pgx.Tx, r Row) (drop string, err error)
}

// The tenant filters. The tenant is the one the transaction set with set_config('app.tenant_id', $1, true):
// a transaction that did not set it matches nothing.
const (
	// ByTenant and ByTenantID are the filters of a table that has the tenant's identifier in tenant_id, or is
	// the tenant's own row: a part's statements are made of them, as constants.
	ByTenant      = "tenant_id = (SELECT pandokos.current_tenant_id())"
	ByTenantID    = "id = (SELECT pandokos.current_tenant_id())"
	usersOfTenant = "(SELECT u.id FROM pandokos.app_user u WHERE u.tenant_id = (SELECT pandokos.current_tenant_id()))"

	issuersOfTenant = "SELECT i.id FROM pandokos.platform_issuer i WHERE i.id IN (SELECT t.issuer_id FROM pandokos.platform_issuer_tenant t WHERE t." + ByTenant + ")" +
		" OR i.id IN (SELECT s.platform_issuer_id FROM pandokos.subject_mapping s WHERE s.platform_issuer_id IS NOT NULL AND s." + ByTenant + ")"
)

// Inventory lists the tables of section 5.5 in import order: the kernel's and those of the parts, sorted by
// Order. Today's order is records, state, dependencies, the rebuilt directories and the tables that stay with
// the cell. Release deletes in the reverse order. T-1296 holds that every table of the schema that has a
// tenant_id column, or a foreign key that leads to one, is here.
func Inventory(parts []Part) []Table {
	all := slices.Clone(kernelTables)
	for _, p := range parts {
		all = append(all, p.Tables...)
	}
	slices.SortStableFunc(all, func(a, b Table) int { return a.Order - b.Order })
	return all
}

// kernelTables are the kernel's 39 tables.
var kernelTables = []Table{
	// Records: byte for byte, every column.
	{Name: "tenant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant WHERE " + ByTenantID + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.tenant FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant WHERE " + ByTenantID,
		Count:  "SELECT count(*) FROM pandokos.tenant WHERE " + ByTenantID,
		Order:  10},
	{Name: "tenant_data_key", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_data_key WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_data_key FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_data_key WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_data_key WHERE " + ByTenant,
		Order:  20},
	{Name: "service_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.service_account WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.service_account FROM STDIN",
		Delete: "DELETE FROM pandokos.service_account WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.service_account WHERE " + ByTenant,
		Order:  30},
	{Name: "tenant_role", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_role WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_role FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_role WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_role WHERE " + ByTenant,
		Order:  40},
	{Name: "role_assignment", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.role_assignment WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.role_assignment FROM STDIN",
		Delete: "DELETE FROM pandokos.role_assignment WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.role_assignment WHERE " + ByTenant,
		Order:  50},
	{Name: "virtual_key", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.virtual_key WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.virtual_key FROM STDIN",
		Delete: "DELETE FROM pandokos.virtual_key WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.virtual_key WHERE " + ByTenant,
		Order:  70},
	{Name: "trusted_issuer", Class: ClassRecord,
		Export: sqlExportTrustedIssuers,
		Import: "COPY pandokos.trusted_issuer FROM STDIN",
		Delete: "DELETE FROM pandokos.trusted_issuer WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.trusted_issuer WHERE " + ByTenant,
		Order:  80},
	{Name: "platform_issuer_tenant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_issuer_tenant WHERE " + ByTenant + " ORDER BY issuer_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.platform_issuer_tenant FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_issuer_tenant WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_issuer_tenant WHERE " + ByTenant,
		Order:  90},
	{Name: "subject_mapping", Class: ClassRecord,
		Export: sqlExportSubjectMappings,
		Import: "COPY pandokos.subject_mapping FROM STDIN",
		Delete: "DELETE FROM pandokos.subject_mapping WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.subject_mapping WHERE " + ByTenant,
		Order:  100},
	{Name: "app_user", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.app_user WHERE " + ByTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.app_user FROM STDIN",
		Delete: "DELETE FROM pandokos.app_user WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.app_user WHERE " + ByTenant,
		Order:  180},
	{Name: "local_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.local_account WHERE user_id IN " + usersOfTenant + " ORDER BY user_id) TO STDOUT",
		Import: "COPY pandokos.local_account FROM STDIN",
		Delete: "DELETE FROM pandokos.local_account WHERE user_id IN " + usersOfTenant,
		Count:  "SELECT count(*) FROM pandokos.local_account WHERE user_id IN " + usersOfTenant,
		Order:  190},
	{Name: "user_identity", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant + " ORDER BY user_id) TO STDOUT",
		Import: "COPY pandokos.user_identity FROM STDIN",
		Delete: "DELETE FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant,
		Count:  "SELECT count(*) FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant,
		Order:  200},
	{Name: "membership", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.membership WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.membership FROM STDIN",
		Delete: "DELETE FROM pandokos.membership WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.membership WHERE " + ByTenant,
		Order:  210},
	{Name: "membership_role", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.membership_role WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.membership_role FROM STDIN",
		Delete: "DELETE FROM pandokos.membership_role WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.membership_role WHERE " + ByTenant,
		Order:  220},
	{Name: "support_action", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.support_action WHERE " + ByTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.support_action FROM STDIN",
		Delete: "DELETE FROM pandokos.support_action WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.support_action WHERE " + ByTenant,
		Order:  230},
	{Name: "outbox_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.outbox_event WHERE " + ByTenant + " ORDER BY tenant_id, seq) TO STDOUT",
		Import: "COPY pandokos.outbox_event FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_event WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_event WHERE " + ByTenant,
		Order:  240},
	// The audit log is compared as a prefix (rows up to the head of the manifest) after the import and at
	// release: the cell may write more rows of its own, and the chain's head moves with them.
	{Name: "audit_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.audit_event WHERE " + ByTenant + " ORDER BY tenant_id, seq) TO STDOUT",
		Import: "COPY pandokos.audit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.audit_event WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.audit_event WHERE " + ByTenant,
		Order:  270},
	{Name: "audit_chain", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.audit_chain WHERE " + ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.audit_chain FROM STDIN",
		Delete: "DELETE FROM pandokos.audit_chain WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.audit_chain WHERE " + ByTenant,
		Order:  280},

	// State: moved, but the worker of the source may still change it after the export.
	{Name: "event_destination", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.event_destination WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.event_destination FROM STDIN",
		Delete: "DELETE FROM pandokos.event_destination WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.event_destination WHERE " + ByTenant,
		Order:  290},
	{Name: "outbox_stream", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.outbox_stream WHERE " + ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.outbox_stream FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_stream WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_stream WHERE " + ByTenant,
		Order:  300},
	{Name: "outbox_dead_letter", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.outbox_dead_letter WHERE " + ByTenant + " ORDER BY tenant_id, destination_id, seq) TO STDOUT",
		Import: "COPY pandokos.outbox_dead_letter FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_dead_letter WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_dead_letter WHERE " + ByTenant,
		Order:  310},
	// Dependencies: platform rows the tenant's rows point at. Inserted when absent, left alone when equal,
	// a conflict stops the import. Never deleted.
	{Name: "platform_issuer", Class: ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.platform_issuer WHERE id IN (" + issuersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_issuer FROM STDIN",
		Order:  370},

	// Rebuilt: derived, not in the bundle. The destination builds them from the rows it imported; release
	// deletes the tenant's.
	{Name: "virtual_key_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.virtual_key_directory WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.virtual_key_directory WHERE " + ByTenant,
		Order:  380},
	{Name: "issuer_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.issuer_directory WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.issuer_directory WHERE " + ByTenant,
		Order:  390},
	{Name: "membership_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.membership_directory WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.membership_directory WHERE " + ByTenant,
		Order:  400},
	{Name: "event_destination_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.event_destination_directory WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.event_destination_directory WHERE " + ByTenant,
		Order:  410},

	// Excluded: they stay with the cell. The rows of these tables that name the tenant, and nothing
	// else, are removed at release (the tenant's idempotency keys, the sessions of its users, the
	// platform's events about it); a row of tenant_deletion or tenant_closed makes the tenant unmovable
	// and release counts them.
	{Name: "idempotency_key", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.idempotency_key WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.idempotency_key WHERE " + ByTenant,
		Order:  420},
	{Name: "user_session", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.user_session WHERE user_id IN " + usersOfTenant,
		Order:  430},
	{Name: "signin_throttle", Class: ClassExcluded, Order: 440},
	{Name: "oidc_login", Class: ClassExcluded, Order: 450},
	{Name: "platform_role_assignment", Class: ClassExcluded, Order: 460},
	{Name: "tenant_deletion", Class: ClassExcluded,
		Count: "SELECT count(*) FROM pandokos.tenant_deletion WHERE " + ByTenant,
		Order: 470},
	{Name: "tenant_closed", Class: ClassExcluded,
		Count: "SELECT count(*) FROM pandokos.tenant_closed WHERE " + ByTenant,
		Order: 480},
	{Name: "platform_key", Class: ClassExcluded, Order: 520},
	{Name: "kek_version", Class: ClassExcluded, Order: 530},
	{Name: "platform_audit_chain", Class: ClassExcluded, Order: 540},
	{Name: "platform_audit_event", Class: ClassExcluded, Order: 550},
	{Name: "platform_outbox_stream", Class: ClassExcluded, Order: 560},
	{Name: "platform_outbox_event", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.platform_outbox_event WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_outbox_event WHERE " + ByTenant,
		Order:  570},
}

// The statements that are not a table's own. Every one is a constant: what varies reaches it as a bound
// parameter, or through the tenant setting of the transaction.
const (
	// Session and transaction.
	sqlSetConfig     = "SELECT set_config($1, $2, true)"
	sqlSetReplica    = "SET LOCAL session_replication_role = replica"
	sqlSetOrigin     = "SET LOCAL session_replication_role = DEFAULT"
	sqlLockTenant    = "SELECT 1 FROM pandokos.tenant WHERE " + ByTenantID + " FOR UPDATE"
	sqlCurrentTenant = "SELECT (SELECT pandokos.current_tenant_id())::text"

	// The two rights of the transfer user.
	sqlRights = "SELECT r.rolbypassrls, has_parameter_privilege(current_user, 'session_replication_role', 'SET'), current_user::text" +
		" FROM pg_catalog.pg_roles r WHERE r.rolname = current_user"

	// What the cell says about the tenant.
	sqlTenantRow      = "SELECT name, state FROM pandokos.tenant WHERE id = $1::uuid"
	sqlTenantDeletion = "SELECT count(*) FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid"
	sqlTenantClosed   = "SELECT count(*) FROM pandokos.tenant_closed WHERE tenant_id = $1::uuid"
	sqlNameTaken      = "SELECT count(*) FROM pandokos.tenant WHERE name = $1 AND state <> 'deleted' AND id <> $2::uuid"

	// The ledger, the key versions, the head, the range of the usage.
	sqlLedger    = "SELECT version, name, checksum FROM pandokos.schema_migration ORDER BY version"
	sqlActiveKEK = "SELECT id FROM pandokos.kek_version WHERE state = 'active'"
	// The organization of the tenant (sprint 13.1): the rows of its keys, which an export adds to the bundle, and the
	// link of the tenant to it, which a release deletes.
	sqlOrganizationKEKs = "COPY (SELECT k.* FROM pandokos.organization_kek k WHERE k.organization_id = (SELECT l.organization_id" +
		" FROM pandokos.organization_tenant l WHERE l." + ByTenant + ") ORDER BY k.version) TO STDOUT"
	// The archive keeps the form of v0.4 until 13.4 (sprint 13.2): the tenant's registrations and mappings of v0.4,
	// united with the issuers of its organization that the tenant's identities use and those identities, as
	// trusted_issuer and subject_mapping rows. A mirror of v0.4 is not repeated; the destination's conversion
	// places the rows in the organization the tenant is adopted into. An issuer whose name the tenant already
	// holds is written under a name made of its identifier.
	sqlExportTrustedIssuers = "COPY (" +
		"SELECT t.tenant_id, t.id, t.name, t.description, t.issuer, t.audience, t.jwks_uri, t.algorithms, t.subject_claim," +
		" t.required_claims, t.enabled, t.created_at, t.updated_at, t.require_certificate_binding, t.client_certificate_authorities" +
		" FROM pandokos.trusted_issuer t WHERE t." + ByTenant +
		" UNION ALL " +
		"SELECT (SELECT pandokos.current_tenant_id()), x.id," +
		" CASE WHEN EXISTS (SELECT 1 FROM pandokos.trusted_issuer o WHERE o." + ByTenant + " AND o.name = x.name)" +
		" THEN left(x.name, 54) || '-' || right(x.id::text, 8) ELSE x.name END," +
		" x.description, x.issuer, x.audience, x.jwks_uri, x.algorithms, x.subject_claim, x.required_claims, x.enabled," +
		" x.created_at, x.updated_at, x.require_certificate_binding, x.client_certificate_authorities" +
		" FROM pandokos.organization_issuer x" +
		" WHERE x.id IN (SELECT m.issuer_id FROM pandokos.identity_mapping m WHERE m." + ByTenant + ")" +
		" AND NOT EXISTS (SELECT 1 FROM pandokos.trusted_issuer s WHERE s." + ByTenant + " AND s.id = x.id)" +
		" ORDER BY 1, 2) TO STDOUT"
	sqlExportSubjectMappings = "COPY (" +
		"SELECT s.tenant_id, s.id, s.trusted_issuer_id, s.platform_issuer_id, s.subject, s.service_account_id, s.description," +
		" s.created_at, s.updated_at FROM pandokos.subject_mapping s WHERE s." + ByTenant +
		" UNION ALL " +
		"SELECT m.tenant_id, m.id, m.issuer_id, NULL::uuid, m.subject, m.service_account_id, m.description, m.created_at, m.updated_at" +
		" FROM pandokos.identity_mapping m WHERE m." + ByTenant +
		" AND NOT EXISTS (SELECT 1 FROM pandokos.subject_mapping s WHERE s." + ByTenant + " AND s.id = m.id)" +
		" ORDER BY 1, 2) TO STDOUT"
	sqlDeleteOrganizationLink = "DELETE FROM pandokos.organization_tenant WHERE " + ByTenant
	sqlDeleteIdentityMapping  = "DELETE FROM pandokos.identity_mapping WHERE " + ByTenant
	// The issuers that mirror the tenant's issuers of v0.4 in its organization until the upgrade is complete
	// (sprint 13.2): their identities are the tenant's, deleted above.
	sqlDeleteMirroredIssuers = "DELETE FROM pandokos.organization_issuer WHERE legacy_tenant_id = (SELECT pandokos.current_tenant_id())"
	sqlKEKVersions           = "SELECT DISTINCT kek_version FROM pandokos.tenant_data_key WHERE " + ByTenant + " ORDER BY 1"
	sqlKEKProvider           = "SELECT provider FROM pandokos.kek_version WHERE id = $1"
	sqlAuditHead             = "SELECT seq, hash, anchor_seq FROM pandokos.audit_chain WHERE " + ByTenant
	sqlColumns               = "SELECT a.attname::text FROM pg_catalog.pg_attribute a WHERE a.attrelid = to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum"

	// textCannotReplicaRole is the refusal for a user that may not turn the triggers off for a transaction; it
	// names the statement that grants it.
	textCannotReplicaRole = "the user %s cannot set session_replication_role: run GRANT SET ON PARAMETER session_replication_role TO %s"

	// The prefix of the outbox: its events up to the last of the bundle (pandokos_move.outbox_head). A row of
	// the audit log written after the export, or the one the import writes, makes an event after it.
	sqlOutboxPrefix = "COPY (SELECT * FROM pandokos.outbox_event WHERE " + ByTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.outbox_head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"

	// The prefix of the audit log: rows up to the head of the manifest (pandokos_move.head is set with
	// set_config), and the tail after it, which release saves.
	sqlAuditPrefix = "COPY (SELECT * FROM pandokos.audit_event WHERE " + ByTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"
	// The platform's events that name the tenant: how many and the range of their sequence numbers; and their rows.
	sqlPlatformEvents     = "SELECT count(*), COALESCE(min(seq), 0), COALESCE(max(seq), 0) FROM pandokos.platform_outbox_event WHERE " + ByTenant
	sqlPlatformEventsTail = "COPY (SELECT * FROM pandokos.platform_outbox_event WHERE " + ByTenant + " ORDER BY seq) TO STDOUT"
	sqlAuditTail          = "COPY (SELECT * FROM pandokos.audit_event WHERE " + ByTenant +
		" AND seq > (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"

	// The preflight of the import: what the destination already holds.
	sqlIssuerClash = "SELECT id::text, name, CASE WHEN require_certificate_binding THEN 't' ELSE 'f' END, client_certificate_authorities" +
		" FROM pandokos.platform_issuer WHERE id = $1::uuid OR name = $2"
	sqlDirectoryClash   = "SELECT issuer_id::text, scope FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2"
	sqlDirectoryCount   = "SELECT count(*) FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2"
	sqlIssuerClaimClash = "SELECT count(*) FROM pandokos.platform_issuer_tenant WHERE issuer_id = $1::uuid AND claim_value = $2 AND tenant_id <> $3::uuid"
	sqlKeyIDClash       = "SELECT count(*) FROM pandokos.virtual_key_directory WHERE key_id = $1"
	sqlUserByID         = "SELECT count(*) FROM pandokos.app_user WHERE id = $1::uuid"
	sqlUserByName       = "SELECT count(*) FROM pandokos.local_account WHERE username = $1"
	sqlIdentityClash    = "SELECT count(*) FROM pandokos.user_identity WHERE issuer = $1 AND subject = $2"
	sqlDestinationID    = "SELECT count(*) FROM pandokos.event_destination_directory WHERE destination_id = $1::uuid"

	// After a dependency was inserted: it is there, by identifier.
	sqlIssuerThere = "SELECT count(*) FROM pandokos.platform_issuer WHERE id = $1::uuid AND name = $2" +
		" AND require_certificate_binding = ($3 = 't') AND client_certificate_authorities = $4"

	// The directories of the tenant are rebuilt from its rows, in the meaning of the triggers that keep
	// them; the directory row of a platform issuer that was inserted with the dependencies is made by the
	// last statement.
	sqlRebuildVirtualKeys = "INSERT INTO pandokos.virtual_key_directory (key_id, tenant_id)" +
		" SELECT key_id, tenant_id FROM pandokos.virtual_key WHERE " + ByTenant
	sqlRebuildIssuers = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT issuer, audience, 'tenant', tenant_id, id FROM pandokos.trusted_issuer WHERE " + ByTenant
	sqlRebuildMemberships = "INSERT INTO pandokos.membership_directory (user_id, tenant_id)" +
		" SELECT user_id, tenant_id FROM pandokos.membership WHERE " + ByTenant
	sqlRebuildDestinations = "INSERT INTO pandokos.event_destination_directory (destination_id, tenant_id)" +
		" SELECT id, tenant_id FROM pandokos.event_destination WHERE " + ByTenant
	sqlRebuildPlatformIssuer = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT i.issuer, i.audience, 'platform', NULL, i.id FROM pandokos.platform_issuer i" +
		" WHERE i.id = $1::uuid AND NOT EXISTS (SELECT 1 FROM pandokos.issuer_directory d WHERE d.issuer_id = i.id)"

	// The rows of the platform's and the tenant's audit logs the move writes, with the triggers on: the
	// seal gives each its place in the chain.
	sqlPlatformAudit = "INSERT INTO pandokos.platform_audit_event (actor_type, actor_id, actor_name, key_id, action, resource_type," +
		" resource_id, outcome, request_id, reason, detail)" +
		" VALUES ('host', '', 'tenant-move', '', $1, 'tenant', $2, 'success', '', '', $3::text::jsonb)"
	// The row tenant.move_in of the tenant's log that names a manifest, and the chain's anchor: what a receipt
	// that was lost is written again from.
	sqlMoveIn = "SELECT e.seq, encode(e.hash, 'hex'), e.occurred_at, COALESCE(e.detail->>'destination_cell', ''), COALESCE(e.detail->>'without_secrets', 'false')," +
		" (SELECT c.anchor_seq FROM pandokos.audit_chain c WHERE c." + ByTenant + ")" +
		" FROM pandokos.audit_event e WHERE e." + ByTenant + " AND e.action = 'tenant.move_in' AND e.detail->>'manifest_sha256' = $1" +
		" ORDER BY e.seq DESC LIMIT 1"
	sqlTenantAudit = "INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_id, actor_name, key_id, action, resource_type," +
		" resource_id, outcome, request_id, reason, detail)" +
		" VALUES ($1::uuid, 'host', '', 'tenant-move', '', $2, 'tenant', $3, 'success', '', '', $4::text::jsonb)"
	sqlNotifyTenant = "SELECT pg_notify('pandokos_cache', 'tenant:' || $1::text)"
	// The cached scopes of the token issuers and of the platform issuers: the tenant's issuers arrive with an
	// import and go with a release, and the notice of the tenant alone does not drop them.
	sqlNotifyIssuers = "SELECT pg_notify('pandokos_cache', 'issuers')"

	// The tables that have a tenant_id column, from the catalogue: release counts every one of them.
	sqlTenantIDTables = "SELECT c.relname::text FROM pg_catalog.pg_class c" +
		" JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace" +
		" JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND a.attnum > 0 AND NOT a.attisdropped" +
		" WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND NOT c.relispartition ORDER BY 1"
)
