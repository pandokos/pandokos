package move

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
	// Manifest fills the members of the manifest that are the owner's for one tenant, in the export's snapshot, with
	// the tenant set (the months of the usage).
	Manifest func(ctx context.Context, tx pgx.Tx, t *TenantFiles) error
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
	// CheckSecrets opens, in memory, the sealed secrets of the owner's files of one tenant in the bundle at dir and
	// returns how many opened. open gives the data key of a key version in the domain asked for.
	CheckSecrets func(dir, tenantID string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error)
	// Released lists the tables of the owner that name the tenant and are not in the inventory: release deletes the
	// rows of each with its Delete and counts the rest with its Count, and they are not carried. The gateway has none
	// since its organization tables travel.
	Released []Table
	// ExportWarnings returns what the owner holds that the bundle does not carry, one line each. Nil for none.
	ExportWarnings func(ctx context.Context, tx pgx.Tx) ([]string, error)
	// OrganizationTables are the owner's tables of an organization, keyed by ByOrganization (the rows that name
	// the organization), in the files of the organization.
	OrganizationTables []Table
	// OrganizationDependencies are the platform rows the organization's rows and its tenants' rows point at: the
	// union over the organization, in the files of the organization; inserted when absent, never changed.
	OrganizationDependencies []Table
}

// The tenant filters. The tenant is the one the transaction set with set_config('app.tenant_id', $1, true):
// a transaction that did not set it matches nothing.
const (
	// ByTenant and ByTenantID are the filters of a table that has the tenant's identifier in tenant_id, or is
	// the tenant's own row: a part's statements are made of them, as constants.
	ByTenant      = "tenant_id = (SELECT pandokos.current_tenant_id())"
	ByTenantID    = "id = (SELECT pandokos.current_tenant_id())"
	usersOfTenant = "(SELECT u.id FROM pandokos.app_user u WHERE u.tenant_id = (SELECT pandokos.current_tenant_id()))"

	// ByOrganization and ByOrganizationID are the filters of a table that has the organization's identifier in
	// organization_id, or is the organization's own row. The organization is the one the transaction set with
	// set_config('app.organization_id', $1, true).
	ByOrganization        = "organization_id = (SELECT pandokos.current_organization_id())"
	ByOrganizationID      = "id = (SELECT pandokos.current_organization_id())"
	tenantsOfOrganization = "(SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l." + ByOrganization + ")"
	usersOfOrganization   = "(SELECT ou.user_id FROM pandokos.organization_user ou WHERE ou." + ByOrganization + ")"

	issuersOfTenant = "SELECT i.id FROM pandokos.platform_issuer i WHERE i.id IN (SELECT t.issuer_id FROM pandokos.platform_issuer_tenant t WHERE t." + ByTenant + ")" +
		" OR i.id IN (SELECT s.platform_issuer_id FROM pandokos.subject_mapping s WHERE s.platform_issuer_id IS NOT NULL AND s." + ByTenant + ")"
)

// Inventory lists the tables of a tenant in import order: the kernel's and those of the parts, sorted by Order.
// Today's order is records, state, dependencies, the rebuilt directories and the tables that stay with the cell.
// Release deletes in the reverse order. T-1593 holds that every table of the schema that has a tenant_id or an
// organization_id column, or a foreign key that leads to one, is in this inventory or in the organization's.
func Inventory(parts []Part) []Table {
	all := slices.Clone(kernelTables)
	for _, p := range parts {
		all = append(all, p.Tables...)
	}
	slices.SortStableFunc(all, func(a, b Table) int { return a.Order - b.Order })
	return all
}

// OrganizationInventory lists the tables of an organization (section 5.2) in import order: the kernel's, and the
// organization tables and the organization dependencies of the parts, sorted by Order. The organization's tables
// are in the files of the organization; the tenants' are those of Inventory.
func OrganizationInventory(parts []Part) []Table {
	all := slices.Clone(kernelOrganizationTables)
	for _, p := range parts {
		all = append(all, p.OrganizationTables...)
		all = append(all, p.OrganizationDependencies...)
	}
	slices.SortStableFunc(all, func(a, b Table) int { return a.Order - b.Order })
	return all
}

// kernelOrganizationTables are the kernel's tables of an organization. The organization's users are the rows of
// app_user that organization_user names, which is why organization_user is deleted after them.
var kernelOrganizationTables = []Table{
	{Name: "organization", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization WHERE " + ByOrganizationID + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.organization FROM STDIN",
		Delete: "DELETE FROM pandokos.organization WHERE " + ByOrganizationID,
		Count:  "SELECT count(*) FROM pandokos.organization WHERE " + ByOrganizationID,
		Order:  600},
	{Name: "organization_kek", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_kek WHERE " + ByOrganization + " ORDER BY organization_id, version) TO STDOUT",
		Import: "COPY pandokos.organization_kek FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_kek WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_kek WHERE " + ByOrganization,
		Order:  610},
	{Name: "organization_tenant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_tenant WHERE " + ByOrganization + " ORDER BY organization_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.organization_tenant FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_tenant WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_tenant WHERE " + ByOrganization,
		Order:  620},
	{Name: "organization_service_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_service_account WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_service_account FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_service_account WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_service_account WHERE " + ByOrganization,
		Order:  630},
	{Name: "organization_key", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_key WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_key FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_key WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_key WHERE " + ByOrganization,
		Order:  640},
	{Name: "organization_issuer", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_issuer WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_issuer FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_issuer WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_issuer WHERE " + ByOrganization,
		Order:  650},
	{Name: "identity_mapping", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.identity_mapping WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.identity_mapping FROM STDIN",
		Delete: "DELETE FROM pandokos.identity_mapping WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.identity_mapping WHERE " + ByOrganization,
		Order:  660},
	{Name: "organization_user", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_user WHERE " + ByOrganization + " ORDER BY organization_id, user_id) TO STDOUT",
		Import: "COPY pandokos.organization_user FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_user WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_user WHERE " + ByOrganization,
		Order:  670},
	{Name: "app_user", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.app_user WHERE id IN " + usersOfOrganization + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.app_user FROM STDIN",
		Delete: "DELETE FROM pandokos.app_user WHERE id IN " + usersOfOrganization,
		Count:  "SELECT count(*) FROM pandokos.app_user WHERE id IN " + usersOfOrganization,
		Order:  680},
	{Name: "organization_local_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_local_account WHERE " + ByOrganization + " ORDER BY organization_id, user_id) TO STDOUT",
		Import: "COPY pandokos.organization_local_account FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_local_account WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_local_account WHERE " + ByOrganization,
		Order:  690},
	{Name: "organization_user_identity", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_user_identity WHERE " + ByOrganization + " ORDER BY organization_id, user_id) TO STDOUT",
		Import: "COPY pandokos.organization_user_identity FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_user_identity WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_user_identity WHERE " + ByOrganization,
		Order:  700},
	{Name: "organization_signin_provider", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_signin_provider WHERE " + ByOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.organization_signin_provider FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_signin_provider WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_signin_provider WHERE " + ByOrganization,
		Order:  710},
	{Name: "organization_audit_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_audit_event WHERE " + ByOrganization + " ORDER BY organization_id, seq) TO STDOUT",
		Import: "COPY pandokos.organization_audit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_audit_event WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_audit_event WHERE " + ByOrganization,
		Order:  720},
	{Name: "organization_audit_chain", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_audit_chain WHERE " + ByOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.organization_audit_chain FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_audit_chain WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_audit_chain WHERE " + ByOrganization,
		Order:  730},
	{Name: "organization_outbox_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_outbox_event WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_outbox_event FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_outbox_event WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_outbox_event WHERE " + ByOrganization,
		Order:  740},

	// State: the cursor and the lease of the webhook move after the export.
	{Name: "organization_outbox_stream", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.organization_outbox_stream WHERE " + ByOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.organization_outbox_stream FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_outbox_stream WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_outbox_stream WHERE " + ByOrganization,
		Order:  750},
	{Name: "organization_event_webhook", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.organization_event_webhook WHERE " + ByOrganization + " ORDER BY organization_id) TO STDOUT",
		Import: "COPY pandokos.organization_event_webhook FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_event_webhook WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_event_webhook WHERE " + ByOrganization,
		Order:  760},

	// Excluded: they stay with the cell. The key of an organization in the key service is the cell's record of it,
	// and a new cell makes its own.
	// The secrets that modules own, after the organization's keys, which seal them, and before the tables of the
	// parts that name a record.
	{Name: "organization_secret", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.organization_secret WHERE " + ByOrganization + " ORDER BY organization_id, id) TO STDOUT",
		Import: "COPY pandokos.organization_secret FROM STDIN",
		Delete: "DELETE FROM pandokos.organization_secret WHERE " + ByOrganization,
		Count:  "SELECT count(*) FROM pandokos.organization_secret WHERE " + ByOrganization,
		Order:  765},
	{Name: "organization_transit_key", Class: ClassExcluded, Order: 790},
}

// kernelTables are the kernel's tables of a tenant.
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
		Export: "COPY (SELECT * FROM pandokos.trusted_issuer WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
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
		Export: "COPY (SELECT * FROM pandokos.subject_mapping WHERE " + ByTenant + " ORDER BY tenant_id, id) TO STDOUT",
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
	// platform's events about it).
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
	// The kept records of a deleted tenant are its organization's history: they travel with it.
	{Name: "tenant_deletion", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_deletion WHERE " + ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.tenant_deletion FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_deletion WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_deletion WHERE " + ByTenant,
		Order:  470},
	{Name: "tenant_closed", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_closed WHERE " + ByTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.tenant_closed FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_closed WHERE " + ByTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_closed WHERE " + ByTenant,
		Order:  480},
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
	sqlSetConfig           = "SELECT set_config($1, $2, true)"
	sqlSetReplica          = "SET LOCAL session_replication_role = replica"
	sqlSetOrigin           = "SET LOCAL session_replication_role = DEFAULT"
	sqlLockTenant          = "SELECT 1 FROM pandokos.tenant WHERE " + ByTenantID + " FOR UPDATE"
	sqlCurrentTenant       = "SELECT (SELECT pandokos.current_tenant_id())::text"
	sqlCurrentOrganization = "SELECT (SELECT pandokos.current_organization_id())::text"

	// The two rights of the transfer user.
	sqlRights = "SELECT r.rolbypassrls, has_parameter_privilege(current_user, 'session_replication_role', 'SET'), current_user::text" +
		" FROM pg_catalog.pg_roles r WHERE r.rolname = current_user"

	// What the cell says about the tenant.
	sqlOrganizationRow = "SELECT name, state FROM pandokos.organization WHERE id = $1::uuid"
	sqlTenantRow       = "SELECT name, state FROM pandokos.tenant WHERE id = $1::uuid"
	sqlTenantDeletion  = "SELECT count(*) FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid"
	sqlTenantClosed    = "SELECT count(*) FROM pandokos.tenant_closed WHERE tenant_id = $1::uuid"
	sqlNameTaken       = "SELECT count(*) FROM pandokos.tenant WHERE name = $1 AND state <> 'deleted' AND id <> $2::uuid"

	// What the cell says about the organization, for the preconditions of an export: the tenants it links, whether
	// the upgrade is complete, a key version that retires, a data key of a tenant in a form of v0.4 (the organization
	// form is 0x03), a lease on the organization's webhook.
	sqlOrganizationTenants = "SELECT t.id::text, t.name, t.state, EXISTS (SELECT 1 FROM pandokos.tenant_deletion d WHERE d.tenant_id = t.id)" +
		" FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id" +
		" WHERE l." + ByOrganization + " ORDER BY t.id"
	sqlUpgradeComplete   = "SELECT count(*) FROM pandokos.upgrade_completed"
	sqlRetiringKeys      = "SELECT count(*) FROM pandokos.organization_kek WHERE " + ByOrganization + " AND state = 'retiring'"
	sqlOldFormDataKeys   = "SELECT count(*) FROM pandokos.tenant_data_key d WHERE get_byte(d.wrapped_key, 0) <> 3 AND d.tenant_id IN " + tenantsOfOrganization
	sqlWebhookLeaseTaken = "SELECT count(*) FROM pandokos.organization_event_webhook WHERE " + ByOrganization + " AND lease_until > now()"

	// The ledger, the key versions, the head, the range of the usage.
	sqlLedger    = "SELECT version, name, checksum FROM pandokos.schema_migration ORDER BY version"
	sqlActiveKEK = "SELECT id FROM pandokos.kek_version WHERE state = 'active'"
	// The keys of the organization: the versions of the installation key its keys and its tenants' data keys name, the
	// live versions of its keys, and whether any is wrapped by the organization's own key in the key service (the form 0x05).
	sqlKEKVersions = "SELECT x.v FROM (SELECT k.kek_version AS v FROM pandokos.organization_kek k WHERE k." + ByOrganization +
		" UNION SELECT d.kek_version FROM pandokos.tenant_data_key d WHERE d.tenant_id IN " + tenantsOfOrganization + ") x WHERE x.v IS NOT NULL ORDER BY 1"
	sqlKeyVersions           = "SELECT version FROM pandokos.organization_kek WHERE " + ByOrganization + " AND state <> 'retired' ORDER BY version"
	sqlTransitKeys           = "SELECT count(*) FROM pandokos.organization_kek WHERE " + ByOrganization + " AND state <> 'retired' AND get_byte(wrapped_key, 0) = $1"
	sqlKEKProvider           = "SELECT provider FROM pandokos.kek_version WHERE id = $1"
	sqlAuditHead             = "SELECT seq, hash, anchor_seq FROM pandokos.audit_chain WHERE " + ByTenant
	sqlOrganizationAuditHead = "SELECT seq, hash, anchor_seq FROM pandokos.organization_audit_chain WHERE " + ByOrganization
	sqlOrganizationEventHead = "SELECT COALESCE(max(seq), 0) FROM pandokos.organization_outbox_event WHERE " + ByOrganization
	sqlColumns               = "SELECT a.attname::text FROM pg_catalog.pg_attribute a WHERE a.attrelid = to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum"

	// The prefix of an audit log and of an outbox: the rows up to the head of the manifest (pandokos_move.head and
	// pandokos_move.outbox_head are set with set_config). A row of a log written after the export, or the one the import
	// writes, comes after it.
	sqlAuditPrefix = "COPY (SELECT * FROM pandokos.audit_event WHERE " + ByTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"
	sqlOutboxPrefix = "COPY (SELECT * FROM pandokos.outbox_event WHERE " + ByTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.outbox_head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"
	sqlOrganizationAuditPrefix = "COPY (SELECT * FROM pandokos.organization_audit_event WHERE " + ByOrganization +
		" AND seq <= (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY organization_id, seq) TO STDOUT"

	// The preflight of the import: what the destination already holds.
	sqlTenantRowCount     = "SELECT count(*) FROM pandokos.tenant WHERE id = $1::uuid"
	sqlOrganizationByID   = "SELECT count(*) FROM pandokos.organization WHERE id = $1::uuid"
	sqlOrganizationByName = "SELECT count(*) FROM pandokos.organization WHERE name = $1"
	sqlOrgIssuerClash     = "SELECT count(*) FROM pandokos.organization_issuer WHERE id = $1::uuid OR (issuer = $2 AND audience = $3)"
	sqlOrgKeyClash        = "SELECT count(*) FROM pandokos.organization_key WHERE key_id = $1"
	sqlOrgServiceAccount  = "SELECT count(*) FROM pandokos.organization_service_account WHERE id = $1::uuid"
	sqlIssuerClash        = "SELECT id::text, name, CASE WHEN require_certificate_binding THEN 't' ELSE 'f' END, client_certificate_authorities" +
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

	// The directories are rebuilt from the rows imported, in the meaning of the triggers that keep them: those of a
	// tenant, the issuers of the organization (the mirrors of v0.4 have no row), and the row of a platform issuer that
	// was inserted with the dependencies.
	sqlRebuildVirtualKeys = "INSERT INTO pandokos.virtual_key_directory (key_id, tenant_id)" +
		" SELECT key_id, tenant_id FROM pandokos.virtual_key WHERE " + ByTenant
	sqlRebuildIssuers = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT issuer, audience, 'tenant', tenant_id, id FROM pandokos.trusted_issuer WHERE " + ByTenant
	sqlRebuildMemberships = "INSERT INTO pandokos.membership_directory (user_id, tenant_id)" +
		" SELECT user_id, tenant_id FROM pandokos.membership WHERE " + ByTenant
	sqlRebuildDestinations = "INSERT INTO pandokos.event_destination_directory (destination_id, tenant_id)" +
		" SELECT id, tenant_id FROM pandokos.event_destination WHERE " + ByTenant
	sqlRebuildOrganizationIssuers = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT issuer, audience, 'organization', NULL, id FROM pandokos.organization_issuer WHERE " + ByOrganization + " AND legacy_source IS NULL"
	sqlRebuildPlatformIssuer = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT i.issuer, i.audience, 'platform', NULL, i.id FROM pandokos.platform_issuer i" +
		" WHERE i.id = $1::uuid AND NOT EXISTS (SELECT 1 FROM pandokos.issuer_directory d WHERE d.issuer_id = i.id)"

	// The rows of the organization's and the tenants' audit logs the move writes, with the triggers on: the seal gives
	// each its place in the chain.
	sqlOrganizationAudit = "INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_id, actor_name, key_id, action," +
		" resource_type, resource_id, outcome, request_id, reason, detail)" +
		" VALUES ($1::uuid, 'host', '', 'organization-move', '', $2, 'organization', $3, 'success', '', '', $4::text::jsonb)"
	sqlTenantAudit = "INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_id, actor_name, key_id, action, resource_type," +
		" resource_id, outcome, request_id, reason, detail)" +
		" VALUES ($1::uuid, 'host', '', 'organization-move', '', $2, 'tenant', $3, 'success', '', '', $4::text::jsonb)"
	// What a receipt that was lost is written again from: the row organization.move_in of the platform's log that names
	// a manifest, and the row of the organization's log with its place in the chain.
	sqlMoveInPlatform = "SELECT occurred_at, COALESCE(detail->>'destination_cell', '') FROM pandokos.platform_audit_event" +
		" WHERE action = 'organization.move_in' AND resource_id = $1 AND detail->>'manifest_sha256' = $2 ORDER BY occurred_at DESC LIMIT 1"
	sqlMoveInOrganization = "SELECT e.seq, encode(e.hash, 'hex'), (SELECT c.anchor_seq FROM pandokos.organization_audit_chain c WHERE c." + ByOrganization + ")" +
		" FROM pandokos.organization_audit_event e WHERE e." + ByOrganization + " AND e.action = 'organization.move_in' AND e.detail->>'manifest_sha256' = $1" +
		" ORDER BY e.seq DESC LIMIT 1"
	sqlNotifyTenant       = "SELECT pg_notify('pandokos_cache', 'tenant:' || $1::text)"
	sqlNotifyOrganization = "SELECT pg_notify('pandokos_cache', 'organization:' || $1::text)"
	// The cached scopes of the token issuers and of the platform issuers: the issuers arrive with an import and go
	// with a release, and the notice of the organization alone does not drop them.
	sqlNotifyIssuers = "SELECT pg_notify('pandokos_cache', 'issuers')"

	// textCannotReplicaRole is the refusal for a user that may not turn the triggers off for a transaction; it
	// names the statement that grants it.
	textCannotReplicaRole = "the user %s cannot set session_replication_role: run GRANT SET ON PARAMETER session_replication_role TO %s"

	// The row of the platform's audit log the move writes, with the triggers on: the seal gives it its place in
	// the chain.
	sqlPlatformAudit = "INSERT INTO pandokos.platform_audit_event (actor_type, actor_id, actor_name, key_id, action, resource_type," +
		" resource_id, outcome, request_id, reason, detail)" +
		" VALUES ('host', '', 'organization-move', '', $1, 'organization', $2, 'success', '', '', $3::text::jsonb)"
)

// The statements of the release that are not a table's own.
const (
	sqlLockOrganization = "SELECT 1 FROM pandokos.organization WHERE " + ByOrganizationID + " FOR UPDATE"

	sqlOrganizationAuditTail = "COPY (SELECT * FROM pandokos.organization_audit_event WHERE " + ByOrganization +
		" AND seq > (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY organization_id, seq) TO STDOUT"
	sqlAuditTail = "COPY (SELECT * FROM pandokos.audit_event WHERE " + ByTenant +
		" AND seq > (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"
	sqlPlatformEvents     = "SELECT count(*), COALESCE(min(seq), 0), COALESCE(max(seq), 0) FROM pandokos.platform_outbox_event WHERE " + ByTenant
	sqlPlatformEventsTail = "COPY (SELECT * FROM pandokos.platform_outbox_event WHERE " + ByTenant + " ORDER BY seq) TO STDOUT"

	// The tables of the schema that name an organization or a tenant, from the catalogue: partitions are their
	// parent's.
	sqlScopedTables = "SELECT c.relname::text," +
		" EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'organization_id' AND a.attnum > 0 AND NOT a.attisdropped)," +
		" EXISTS (SELECT 1 FROM pg_catalog.pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND a.attnum > 0 AND NOT a.attisdropped)" +
		" FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace" +
		" WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') AND NOT c.relispartition ORDER BY 1"

	sqlTransitKeyName = "SELECT name FROM pandokos.organization_transit_key WHERE " + ByOrganization + " AND destroyed_at IS NULL"
)

// extra is what release removes and counts that no table of an inventory carries: the rows of the cell's own tables
// that name the organization or one of its tenants, which a move does not carry. A statement may be empty.
type extra struct{ name, delete, count string }

// organizationExtras are the organization's, in the order they are deleted, before the organization's tables: the
// sessions of its users go before the users, and its issuers' directory rows before the issuers.
var organizationExtras = []extra{
	{"issuer_directory", "DELETE FROM pandokos.issuer_directory WHERE scope = 'organization' AND issuer_id IN" +
		" (SELECT i.id FROM pandokos.organization_issuer i WHERE i." + ByOrganization + ")", ""},
	{"user_session", "DELETE FROM pandokos.user_session WHERE user_id IN " + usersOfOrganization, ""},
	{"idempotency_key", "DELETE FROM pandokos.idempotency_key WHERE " + ByOrganization,
		"SELECT count(*) FROM pandokos.idempotency_key WHERE " + ByOrganization},
	{"oidc_login", "DELETE FROM pandokos.oidc_login WHERE " + ByOrganization,
		"SELECT count(*) FROM pandokos.oidc_login WHERE " + ByOrganization},
	{"organization_transit_key", "DELETE FROM pandokos.organization_transit_key WHERE " + ByOrganization,
		"SELECT count(*) FROM pandokos.organization_transit_key WHERE " + ByOrganization},
	{"support_action", "", "SELECT count(*) FROM pandokos.support_action WHERE " + ByOrganization},
}
