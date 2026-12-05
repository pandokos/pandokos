package tenantmove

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
}

// The tenant filters. The tenant is the one the transaction set with set_config('app.tenant_id', $1, true):
// a transaction that did not set it matches nothing.
const (
	byTenant      = "tenant_id = (SELECT pandokos.current_tenant_id())"
	byTenantID    = "id = (SELECT pandokos.current_tenant_id())"
	usersOfTenant = "(SELECT u.id FROM pandokos.app_user u WHERE u.tenant_id = (SELECT pandokos.current_tenant_id()))"

	// The platform rows a tenant's rows point at (dependencies). A model is the tenant's when the
	// resolver shows it (availability all, or selected and granted to the tenant) or when a row of the
	// tenant names it; a provider when one of those models, a credential, a limit rule or a rule of the
	// platform for the tenant names it. The visible predicate is that of ListVisibleModels.
	modelsOfTenant = "SELECT m.id FROM pandokos.model m WHERE m.availability = 'all'" +
		" OR EXISTS (SELECT 1 FROM pandokos.model_tenant_grant g WHERE g.model_id = m.id AND g." + byTenant + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.limit_rule r WHERE r.model_id IS NOT NULL AND r." + byTenant + ")" +
		" OR m.id IN (SELECT r.model_id FROM pandokos.platform_limit_rule r WHERE r.model_id IS NOT NULL AND r." + byTenant + ")" +
		" OR m.id IN (SELECT v.model_id FROM pandokos.tenant_price_version v WHERE v." + byTenant + ")"
	providersOfTenant = "SELECT p.id FROM pandokos.provider p WHERE p.id IN (SELECT m.provider_id FROM pandokos.model m WHERE m.id IN (" + modelsOfTenant + "))" +
		" OR p.name IN (SELECT c.provider FROM pandokos.provider_credential c WHERE c." + byTenant + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.limit_rule r WHERE r.provider_id IS NOT NULL AND r." + byTenant + ")" +
		" OR p.id IN (SELECT r.provider_id FROM pandokos.platform_limit_rule r WHERE r.provider_id IS NOT NULL AND r." + byTenant + ")"
	issuersOfTenant = "SELECT i.id FROM pandokos.platform_issuer i WHERE i.id IN (SELECT t.issuer_id FROM pandokos.platform_issuer_tenant t WHERE t." + byTenant + ")" +
		" OR i.id IN (SELECT s.platform_issuer_id FROM pandokos.subject_mapping s WHERE s.platform_issuer_id IS NOT NULL AND s." + byTenant + ")"
)

// Inventory lists the tables of section 5.5 in import order: records, state, dependencies, the rebuilt
// directories and the tables that stay with the cell. Release deletes in the reverse order. T-1296 holds
// that every table of the schema that has a tenant_id column, or a foreign key that leads to one, is here.
var Inventory = []Table{
	// Records: byte for byte, every column.
	{Name: "tenant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant WHERE " + byTenantID + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.tenant FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant WHERE " + byTenantID,
		Count:  "SELECT count(*) FROM pandokos.tenant WHERE " + byTenantID},
	{Name: "tenant_data_key", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_data_key WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_data_key FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_data_key WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_data_key WHERE " + byTenant},
	{Name: "service_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.service_account WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.service_account FROM STDIN",
		Delete: "DELETE FROM pandokos.service_account WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.service_account WHERE " + byTenant},
	{Name: "tenant_role", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_role WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_role FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_role WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_role WHERE " + byTenant},
	{Name: "role_assignment", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.role_assignment WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.role_assignment FROM STDIN",
		Delete: "DELETE FROM pandokos.role_assignment WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.role_assignment WHERE " + byTenant},
	{Name: "provider_credential", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.provider_credential WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.provider_credential FROM STDIN",
		Delete: "DELETE FROM pandokos.provider_credential WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.provider_credential WHERE " + byTenant},
	{Name: "virtual_key", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.virtual_key WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.virtual_key FROM STDIN",
		Delete: "DELETE FROM pandokos.virtual_key WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.virtual_key WHERE " + byTenant},
	{Name: "trusted_issuer", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.trusted_issuer WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.trusted_issuer FROM STDIN",
		Delete: "DELETE FROM pandokos.trusted_issuer WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.trusted_issuer WHERE " + byTenant},
	{Name: "certificate_scope", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.certificate_scope WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.certificate_scope FROM STDIN",
		Delete: "DELETE FROM pandokos.certificate_scope WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.certificate_scope WHERE " + byTenant},
	{Name: "certificate_mapping", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.certificate_mapping WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.certificate_mapping FROM STDIN",
		Delete: "DELETE FROM pandokos.certificate_mapping WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.certificate_mapping WHERE " + byTenant},
	{Name: "platform_issuer_tenant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_issuer_tenant WHERE " + byTenant + " ORDER BY issuer_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.platform_issuer_tenant FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_issuer_tenant WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_issuer_tenant WHERE " + byTenant},
	{Name: "subject_mapping", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.subject_mapping WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.subject_mapping FROM STDIN",
		Delete: "DELETE FROM pandokos.subject_mapping WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.subject_mapping WHERE " + byTenant},
	{Name: "limit_rule", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_rule WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_rule WHERE " + byTenant},
	{Name: "platform_limit_rule", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.platform_limit_rule WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_limit_rule FROM STDIN",
		Delete: "DELETE FROM pandokos.platform_limit_rule WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_limit_rule WHERE " + byTenant},
	{Name: "model_tenant_grant", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.model_tenant_grant WHERE " + byTenant + " ORDER BY model_id, tenant_id) TO STDOUT",
		Import: "COPY pandokos.model_tenant_grant FROM STDIN",
		Delete: "DELETE FROM pandokos.model_tenant_grant WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.model_tenant_grant WHERE " + byTenant},
	{Name: "tenant_model_restriction", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_model_restriction WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_model_restriction FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_model_restriction WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_model_restriction WHERE " + byTenant},
	{Name: "metadata_key_policy", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.metadata_key_policy WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.metadata_key_policy FROM STDIN",
		Delete: "DELETE FROM pandokos.metadata_key_policy WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.metadata_key_policy WHERE " + byTenant},
	{Name: "tenant_price_version", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_version WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.tenant_price_version FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_version WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_version WHERE " + byTenant},
	{Name: "tenant_price_rate", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.tenant_price_rate WHERE " + byTenant + " ORDER BY tenant_id, price_version_id, category COLLATE \"C\", threshold) TO STDOUT",
		Import: "COPY pandokos.tenant_price_rate FROM STDIN",
		Delete: "DELETE FROM pandokos.tenant_price_rate WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.tenant_price_rate WHERE " + byTenant},
	{Name: "app_user", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.app_user WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.app_user FROM STDIN",
		Delete: "DELETE FROM pandokos.app_user WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.app_user WHERE " + byTenant},
	{Name: "local_account", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.local_account WHERE user_id IN " + usersOfTenant + " ORDER BY user_id) TO STDOUT",
		Import: "COPY pandokos.local_account FROM STDIN",
		Delete: "DELETE FROM pandokos.local_account WHERE user_id IN " + usersOfTenant,
		Count:  "SELECT count(*) FROM pandokos.local_account WHERE user_id IN " + usersOfTenant},
	{Name: "user_identity", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant + " ORDER BY user_id) TO STDOUT",
		Import: "COPY pandokos.user_identity FROM STDIN",
		Delete: "DELETE FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant,
		Count:  "SELECT count(*) FROM pandokos.user_identity WHERE user_id IN " + usersOfTenant},
	{Name: "membership", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.membership WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.membership FROM STDIN",
		Delete: "DELETE FROM pandokos.membership WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.membership WHERE " + byTenant},
	{Name: "membership_role", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.membership_role WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.membership_role FROM STDIN",
		Delete: "DELETE FROM pandokos.membership_role WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.membership_role WHERE " + byTenant},
	{Name: "support_action", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.support_action WHERE " + byTenant + " ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.support_action FROM STDIN",
		Delete: "DELETE FROM pandokos.support_action WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.support_action WHERE " + byTenant},
	{Name: "outbox_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.outbox_event WHERE " + byTenant + " ORDER BY tenant_id, seq) TO STDOUT",
		Import: "COPY pandokos.outbox_event FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_event WHERE " + byTenant},
	{Name: "usage_record", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.usage_record WHERE " + byTenant + " ORDER BY tenant_id, started_at, id) TO STDOUT",
		Import: "COPY pandokos.usage_record FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_record WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_record WHERE " + byTenant},
	{Name: "limit_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.limit_event WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.limit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.limit_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.limit_event WHERE " + byTenant},
	// The audit log is compared as a prefix (rows up to the head of the manifest) after the import and at
	// release: the cell may write more rows of its own, and the chain's head moves with them.
	{Name: "audit_event", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.audit_event WHERE " + byTenant + " ORDER BY tenant_id, seq) TO STDOUT",
		Import: "COPY pandokos.audit_event FROM STDIN",
		Delete: "DELETE FROM pandokos.audit_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.audit_event WHERE " + byTenant},
	{Name: "audit_chain", Class: ClassRecord,
		Export: "COPY (SELECT * FROM pandokos.audit_chain WHERE " + byTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.audit_chain FROM STDIN",
		Delete: "DELETE FROM pandokos.audit_chain WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.audit_chain WHERE " + byTenant},

	// State: moved, but the worker of the source may still change it after the export.
	{Name: "event_destination", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.event_destination WHERE " + byTenant + " ORDER BY tenant_id, id) TO STDOUT",
		Import: "COPY pandokos.event_destination FROM STDIN",
		Delete: "DELETE FROM pandokos.event_destination WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.event_destination WHERE " + byTenant},
	{Name: "outbox_stream", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.outbox_stream WHERE " + byTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.outbox_stream FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_stream WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_stream WHERE " + byTenant},
	{Name: "outbox_dead_letter", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.outbox_dead_letter WHERE " + byTenant + " ORDER BY tenant_id, destination_id, seq) TO STDOUT",
		Import: "COPY pandokos.outbox_dead_letter FROM STDIN",
		Delete: "DELETE FROM pandokos.outbox_dead_letter WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.outbox_dead_letter WHERE " + byTenant},
	{Name: "usage_rollup", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup WHERE " + byTenant + " ORDER BY tenant_id, hour, principal_kind COLLATE \"C\", principal_id COLLATE \"C\"," +
			" key_id COLLATE \"C\", provider COLLATE \"C\", model COLLATE \"C\", model_id COLLATE \"C\", currency COLLATE \"C\", price_source COLLATE \"C\"," +
			" outcome COLLATE \"C\", credential) TO STDOUT",
		Import: "COPY pandokos.usage_rollup FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup WHERE " + byTenant},
	{Name: "usage_rollup_state", Class: ClassState,
		Export: "COPY (SELECT * FROM pandokos.usage_rollup_state WHERE " + byTenant + " ORDER BY tenant_id) TO STDOUT",
		Import: "COPY pandokos.usage_rollup_state FROM STDIN",
		Delete: "DELETE FROM pandokos.usage_rollup_state WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.usage_rollup_state WHERE " + byTenant},

	// Dependencies: platform rows the tenant's rows point at. Inserted when absent, left alone when equal,
	// a conflict stops the import. Never deleted.
	{Name: "provider", Class: ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider WHERE id IN (" + providersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider FROM STDIN"},
	{Name: "provider_endpoint", Class: ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.provider_endpoint WHERE provider_id IN (" + providersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.provider_endpoint FROM STDIN"},
	{Name: "model", Class: ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.model WHERE id IN (" + modelsOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.model FROM STDIN"},
	{Name: "platform_issuer", Class: ClassDependency,
		Export: "COPY (SELECT * FROM pandokos.platform_issuer WHERE id IN (" + issuersOfTenant + ") ORDER BY id) TO STDOUT",
		Import: "COPY pandokos.platform_issuer FROM STDIN"},

	// Rebuilt: derived, not in the bundle. The destination builds them from the rows it imported; release
	// deletes the tenant's.
	{Name: "virtual_key_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.virtual_key_directory WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.virtual_key_directory WHERE " + byTenant},
	{Name: "issuer_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.issuer_directory WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.issuer_directory WHERE " + byTenant},
	{Name: "membership_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.membership_directory WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.membership_directory WHERE " + byTenant},
	{Name: "event_destination_directory", Class: ClassRebuilt,
		Delete: "DELETE FROM pandokos.event_destination_directory WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.event_destination_directory WHERE " + byTenant},

	// Excluded: they stay with the cell. The rows of these tables that name the tenant, and nothing
	// else, are removed at release (the tenant's idempotency keys, the sessions of its users, the
	// platform's events about it); a row of tenant_deletion or tenant_closed makes the tenant unmovable
	// and release counts them.
	{Name: "idempotency_key", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.idempotency_key WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.idempotency_key WHERE " + byTenant},
	{Name: "user_session", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.user_session WHERE user_id IN " + usersOfTenant},
	{Name: "signin_throttle", Class: ClassExcluded},
	{Name: "oidc_login", Class: ClassExcluded},
	{Name: "platform_role_assignment", Class: ClassExcluded},
	{Name: "tenant_deletion", Class: ClassExcluded,
		Count: "SELECT count(*) FROM pandokos.tenant_deletion WHERE " + byTenant},
	{Name: "tenant_closed", Class: ClassExcluded,
		Count: "SELECT count(*) FROM pandokos.tenant_closed WHERE " + byTenant},
	{Name: "price_version", Class: ClassExcluded},
	{Name: "price_rate", Class: ClassExcluded},
	{Name: "price_import", Class: ClassExcluded},
	{Name: "platform_key", Class: ClassExcluded},
	{Name: "kek_version", Class: ClassExcluded},
	{Name: "platform_audit_chain", Class: ClassExcluded},
	{Name: "platform_audit_event", Class: ClassExcluded},
	{Name: "platform_outbox_stream", Class: ClassExcluded},
	{Name: "platform_outbox_event", Class: ClassExcluded,
		Delete: "DELETE FROM pandokos.platform_outbox_event WHERE " + byTenant,
		Count:  "SELECT count(*) FROM pandokos.platform_outbox_event WHERE " + byTenant},
}

// The statements that are not a table's own. Every one is a constant: what varies reaches it as a bound
// parameter, or through the tenant setting of the transaction.
const (
	// Session and transaction.
	sqlSetConfig     = "SELECT set_config($1, $2, true)"
	sqlSetReplica    = "SET LOCAL session_replication_role = replica"
	sqlSetOrigin     = "SET LOCAL session_replication_role = DEFAULT"
	sqlLockTenant    = "SELECT 1 FROM pandokos.tenant WHERE " + byTenantID + " FOR UPDATE"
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
	sqlLedger      = "SELECT version, name, checksum FROM pandokos.schema_migration ORDER BY version"
	sqlActiveKEK   = "SELECT id FROM pandokos.kek_version WHERE state = 'active'"
	sqlKEKVersions = "SELECT DISTINCT kek_version FROM pandokos.tenant_data_key WHERE " + byTenant + " ORDER BY 1"
	sqlKEKProvider = "SELECT provider FROM pandokos.kek_version WHERE id = $1"
	sqlAuditHead   = "SELECT seq, hash, anchor_seq FROM pandokos.audit_chain WHERE " + byTenant
	sqlUsageRange  = "SELECT to_char(min(started_at AT TIME ZONE 'UTC'), 'YYYY-MM'), to_char(max(started_at AT TIME ZONE 'UTC'), 'YYYY-MM')" +
		" FROM pandokos.usage_record WHERE " + byTenant
	sqlColumns = "SELECT a.attname::text FROM pg_catalog.pg_attribute a WHERE a.attrelid = to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum"
	// sqlOwnerRole makes the partitions the owner's, as the migrations' own are: the transfer user is a member
	// of the role, and a table it owned would keep it from being dropped when the move is over.
	sqlOwnerRole        = "SET LOCAL ROLE pandokos_owner"
	sqlEnsurePartitions = "SELECT pandokos.ensure_usage_partitions_range($1::date, $2::date)"

	// textCannotReplicaRole is the refusal for a user that may not turn the triggers off for a transaction; it
	// names the statement that grants it.
	textCannotReplicaRole = "the user %s cannot set session_replication_role: run GRANT SET ON PARAMETER session_replication_role TO %s"

	// The prefix of the outbox: its events up to the last of the bundle (pandokos_move.outbox_head). A row of
	// the audit log written after the export, or the one the import writes, makes an event after it.
	sqlOutboxPrefix = "COPY (SELECT * FROM pandokos.outbox_event WHERE " + byTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.outbox_head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"

	// The prefix of the audit log: rows up to the head of the manifest (pandokos_move.head is set with
	// set_config), and the tail after it, which release saves.
	sqlAuditPrefix = "COPY (SELECT * FROM pandokos.audit_event WHERE " + byTenant +
		" AND seq <= (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"
	// The platform's events that name the tenant: how many and the range of their sequence numbers; and their rows.
	sqlPlatformEvents     = "SELECT count(*), COALESCE(min(seq), 0), COALESCE(max(seq), 0) FROM pandokos.platform_outbox_event WHERE " + byTenant
	sqlPlatformEventsTail = "COPY (SELECT * FROM pandokos.platform_outbox_event WHERE " + byTenant + " ORDER BY seq) TO STDOUT"
	sqlAuditTail          = "COPY (SELECT * FROM pandokos.audit_event WHERE " + byTenant +
		" AND seq > (SELECT current_setting('pandokos_move.head')::bigint) ORDER BY tenant_id, seq) TO STDOUT"

	// The preflight of the import: what the destination already holds.
	sqlProviderClash = "SELECT id::text, name FROM pandokos.provider WHERE id = $1::uuid OR name = $2"
	sqlEndpointClash = "SELECT id::text, provider_id::text, name FROM pandokos.provider_endpoint" +
		" WHERE id = $1::uuid OR (provider_id = $2::uuid AND name = $3)"
	sqlModelClash = "SELECT id::text, provider_id::text, name, upstream_id FROM pandokos.model" +
		" WHERE id = $1::uuid OR (provider_id = $2::uuid AND (name = $3 OR upstream_id = $4))"
	sqlIssuerClash    = "SELECT id::text, name FROM pandokos.platform_issuer WHERE id = $1::uuid OR name = $2"
	sqlDirectoryClash = "SELECT issuer_id::text, scope FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2"
	sqlDirectoryCount = "SELECT count(*) FROM pandokos.issuer_directory WHERE issuer = $1 AND audience = $2"
	sqlScopeOverlap   = "SELECT count(*) FROM pandokos.certificate_scope s WHERE s.kind = $1" +
		" AND (pandokos.certificate_pattern_covers(s.kind, s.pattern, $2) OR pandokos.certificate_pattern_covers(s.kind, $2, s.pattern))"
	sqlIssuerClaimClash = "SELECT count(*) FROM pandokos.platform_issuer_tenant WHERE issuer_id = $1::uuid AND claim_value = $2 AND tenant_id <> $3::uuid"
	sqlKeyIDClash       = "SELECT count(*) FROM pandokos.virtual_key_directory WHERE key_id = $1"
	sqlUserByID         = "SELECT count(*) FROM pandokos.app_user WHERE id = $1::uuid"
	sqlUserByName       = "SELECT count(*) FROM pandokos.local_account WHERE username = $1"
	sqlIdentityClash    = "SELECT count(*) FROM pandokos.user_identity WHERE issuer = $1 AND subject = $2"
	sqlDestinationID    = "SELECT count(*) FROM pandokos.event_destination_directory WHERE destination_id = $1::uuid"

	// After a dependency was inserted: it is there, by identifier.
	sqlProviderThere = "SELECT count(*) FROM pandokos.provider WHERE id = $1::uuid AND name = $2"
	sqlEndpointThere = "SELECT count(*) FROM pandokos.provider_endpoint WHERE id = $1::uuid AND provider_id = $2::uuid AND name = $3"
	sqlModelThere    = "SELECT count(*) FROM pandokos.model WHERE id = $1::uuid AND provider_id = $2::uuid AND name = $3 AND upstream_id = $4"
	sqlIssuerThere   = "SELECT count(*) FROM pandokos.platform_issuer WHERE id = $1::uuid AND name = $2"

	// The directories of the tenant are rebuilt from its rows, in the meaning of the triggers that keep
	// them; the directory row of a platform issuer that was inserted with the dependencies is made by the
	// last statement.
	sqlRebuildVirtualKeys = "INSERT INTO pandokos.virtual_key_directory (key_id, tenant_id)" +
		" SELECT key_id, tenant_id FROM pandokos.virtual_key WHERE " + byTenant
	sqlRebuildIssuers = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT issuer, audience, 'tenant', tenant_id, id FROM pandokos.trusted_issuer WHERE " + byTenant
	sqlRebuildMemberships = "INSERT INTO pandokos.membership_directory (user_id, tenant_id)" +
		" SELECT user_id, tenant_id FROM pandokos.membership WHERE " + byTenant
	sqlRebuildDestinations = "INSERT INTO pandokos.event_destination_directory (destination_id, tenant_id)" +
		" SELECT id, tenant_id FROM pandokos.event_destination WHERE " + byTenant
	sqlRebuildPlatformIssuer = "INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)" +
		" SELECT i.issuer, i.audience, 'platform', NULL, i.id FROM pandokos.platform_issuer i" +
		" WHERE i.id = $1::uuid AND NOT EXISTS (SELECT 1 FROM pandokos.issuer_directory d WHERE d.issuer_id = i.id)"

	// --without-secrets: the credentials arrive revoked, with no secret.
	sqlRevokeCredentials = "UPDATE pandokos.provider_credential SET state = 'revoked', secret = NULL, state_changed_at = now()," +
		" state_changed_by = 'platform', state_reason = 'moved without its secret', updated_at = now()" +
		" WHERE " + byTenant + " AND state <> 'revoked'"

	// The rows of the platform's and the tenant's audit logs the move writes, with the triggers on: the
	// seal gives each its place in the chain.
	sqlPlatformAudit = "INSERT INTO pandokos.platform_audit_event (actor_type, actor_id, actor_name, key_id, action, resource_type," +
		" resource_id, outcome, request_id, reason, detail)" +
		" VALUES ('host', '', 'tenant-move', '', $1, 'tenant', $2, 'success', '', '', $3::text::jsonb)"
	// The row tenant.move_in of the tenant's log that names a manifest, and the chain's anchor: what a receipt
	// that was lost is written again from.
	sqlMoveIn = "SELECT e.seq, encode(e.hash, 'hex'), e.occurred_at, COALESCE(e.detail->>'destination_cell', ''), COALESCE(e.detail->>'without_secrets', 'false')," +
		" (SELECT c.anchor_seq FROM pandokos.audit_chain c WHERE c." + byTenant + ")" +
		" FROM pandokos.audit_event e WHERE e." + byTenant + " AND e.action = 'tenant.move_in' AND e.detail->>'manifest_sha256' = $1" +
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
