-- Organizations (migration 0021, sprint 13.1). The organization row, its tenants, keys, audit log and
-- key-encryption keys, and the record of the completed upgrade. A statement says which scope it runs in:
-- "platform" is store.DB.Platform, "organization" is store.DB.WithOrganization (the admin or the worker role).
-- No statement selects organization_key.secret_hash but GetOrganizationKeyByKeyID.

-- name: CreateOrganization :one
-- Platform scope, admin role.
INSERT INTO pandokos.organization (name, display_name, max_tenants, billing_currency)
VALUES (sqlc.arg(name)::text, sqlc.arg(display_name)::text, sqlc.arg(max_tenants)::integer, sqlc.arg(billing_currency)::text)
RETURNING id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at;

-- name: GetOrganization :one
-- Platform scope, or the organization scope of the same organization.
SELECT id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at
  FROM pandokos.organization
 WHERE id = sqlc.arg(id)::uuid;

-- name: LockOrganizationShared :one
-- Platform scope: reads an organization and holds its row against its erasure and against a state change until
-- the transaction ends (organization_erase locks the row for update).
SELECT id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at
  FROM pandokos.organization
 WHERE id = sqlc.arg(id)::uuid
   FOR SHARE;

-- name: LockOrganization :one
-- Platform scope: reads an organization and locks its row until the transaction ends, so that two changes of the
-- organization (a rotation of its key) run one after the other. NO KEY: a writer of the organization's audit log
-- holds the head of the chain and asks for this row FOR KEY SHARE; FOR UPDATE would deadlock with it.
SELECT id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at
  FROM pandokos.organization
 WHERE id = sqlc.arg(id)::uuid
   FOR NO KEY UPDATE;

-- name: GetOrganizationByName :one
-- Platform scope. The name is unique among organizations that are not deleted.
SELECT id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at
  FROM pandokos.organization
 WHERE name = sqlc.arg(name)::text AND state <> 'deleted';

-- name: ListOrganizations :many
-- Platform scope.
SELECT o.id, o.name, o.display_name, o.state, o.max_tenants, o.billing_currency, o.created_at, o.updated_at, o.state_changed_at
  FROM pandokos.organization o
 WHERE (sqlc.arg(state)::text = '' OR o.state = sqlc.arg(state)::text)
   AND (sqlc.arg(name)::text = '' OR o.name = sqlc.arg(name)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN o.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN o.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (o.name, o.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (o.name, o.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN o.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN o.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN o.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN o.name END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN o.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN o.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateOrganization :one
-- Platform scope, admin role. The state changes through SetOrganizationState only.
UPDATE pandokos.organization
   SET name             = CASE WHEN sqlc.arg(set_name)::boolean THEN sqlc.arg(name)::text ELSE name END,
       display_name     = CASE WHEN sqlc.arg(set_display_name)::boolean THEN sqlc.arg(display_name)::text ELSE display_name END,
       max_tenants      = CASE WHEN sqlc.arg(set_max_tenants)::boolean THEN sqlc.arg(max_tenants)::integer ELSE max_tenants END,
       billing_currency = CASE WHEN sqlc.arg(set_billing_currency)::boolean THEN sqlc.arg(billing_currency)::text ELSE billing_currency END
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, name, display_name, state, max_tenants, billing_currency, created_at, updated_at, state_changed_at;

-- name: SetOrganizationState :one
-- Platform scope, admin role. Returns the number of tenants whose state changed with it.
SELECT pandokos.organization_set_state(sqlc.arg(organization)::uuid, sqlc.arg(to_state)::text)::integer AS changed;

-- name: EraseOrganization :one
-- Platform scope, worker role. Returns 'pending' or 'erased'.
SELECT pandokos.organization_erase(sqlc.arg(organization)::uuid)::text AS result;

-- name: AdoptTenants :one
-- Platform scope, admin and worker roles. Returns the number of organizations created.
SELECT pandokos.organization_adopt_tenants()::integer AS adopted;

-- name: OrganizationOwnsTenant :one
-- Organization scope: the database's answer, before the tenant of the transaction is set.
SELECT pandokos.organization_owns_tenant(sqlc.arg(tenant)::uuid)::boolean AS owns;

-- name: OrganizationOfTenant :one
-- Platform scope, or the session of the tenant itself.
SELECT organization_id
  FROM pandokos.organization_tenant
 WHERE tenant_id = sqlc.arg(tenant)::uuid;

-- name: CreateOrganizationTenant :one
-- Organization scope, admin role. Returns the id of the new tenant.
SELECT pandokos.organization_tenant_create(sqlc.arg(name)::text, sqlc.arg(display_name)::text,
                                           sqlc.arg(time_zone)::text, sqlc.arg(external_reference)::text)::uuid AS id;

-- name: UpdateOrganizationTenant :exec
-- Organization scope, admin role.
SELECT pandokos.organization_tenant_update(sqlc.arg(tenant)::uuid, sqlc.narg(name)::text, sqlc.narg(display_name)::text,
                                           sqlc.narg(external_reference)::text);

-- name: SetOrganizationTenantState :one
-- Organization scope, admin role. Returns the previous state.
SELECT pandokos.organization_tenant_set_state(sqlc.arg(tenant)::uuid, sqlc.arg(to_state)::text)::text AS previous;

-- name: RequestOrganizationTenantDeletion :one
-- Organization scope, admin role. Returns the time before which the deletion does not start.
SELECT pandokos.organization_tenant_request_deletion(sqlc.arg(tenant)::uuid, sqlc.arg(reason)::text,
                                                     sqlc.arg(by_type)::text, sqlc.arg(by_id)::text,
                                                     sqlc.arg(by_name)::text, sqlc.arg(request_id)::text,
                                                     sqlc.arg(grace)::interval)::timestamptz AS not_before;

-- name: CancelOrganizationTenantDeletion :one
-- Organization scope, admin role.
SELECT pandokos.organization_tenant_cancel_deletion(sqlc.arg(tenant)::uuid)::boolean AS cancelled;

-- name: ListOrganizationTenants :many
-- Organization scope: metadata only. tenant and after are optional. deletion_not_before is the epoch while
-- deletion_state is empty.
SELECT t.id::uuid AS id, t.name::text AS name, t.display_name::text AS display_name, t.state::text AS state,
       t.external_reference::text AS external_reference, t.time_zone::text AS time_zone,
       t.created_at::timestamptz AS created_at, t.updated_at::timestamptz AS updated_at,
       t.state_changed_at::timestamptz AS state_changed_at, t.suspended_by::text AS suspended_by,
       t.deletion_state::text AS deletion_state, COALESCE(t.deletion_not_before::timestamptz, 'epoch'::timestamptz)::timestamptz AS deletion_not_before
  FROM pandokos.organization_tenants(sqlc.narg(tenant)::uuid, sqlc.narg(after_id)::uuid, sqlc.arg(page_size)::integer) t;

-- name: ClearOrganizationSuspension :execrows
-- Platform scope, admin role: the platform's suspension of a tenant takes the suspension over.
UPDATE pandokos.organization_tenant
   SET organization_suspended_at = NULL
 WHERE tenant_id = sqlc.arg(tenant)::uuid AND organization_suspended_at IS NOT NULL;

-- name: InsertOrganizationKey :one
-- Organization scope, or platform scope for the first administrator. The key belongs to an account of the
-- organization, which holds the roles.
WITH k AS (
    INSERT INTO pandokos.organization_key (organization_id, key_id, description, service_account_id, secret_hash, expires_at)
    VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(key_id)::text, sqlc.arg(description)::text, sqlc.arg(service_account_id)::uuid,
            sqlc.arg(secret_hash)::bytea, sqlc.narg(expires_at)::timestamptz)
    RETURNING id, organization_id, key_id, description, service_account_id, expires_at, revoked_at, created_at
)
SELECT k.id, k.organization_id, k.key_id, k.description, k.service_account_id, a.name AS service_account_name, a.roles, k.expires_at, k.revoked_at, k.created_at,
       (CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked' WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END)::text AS state
  FROM k
  JOIN pandokos.organization_service_account a ON a.organization_id = k.organization_id AND a.id = k.service_account_id;

-- name: GetOrganizationKeyByKeyID :one
-- Organization scope: the one statement that reads the hash of a key's secret. The roles are the account's:
-- GetOrganizationAccountPrincipal reads them.
SELECT k.id, k.organization_id, k.key_id, k.description, k.service_account_id, k.secret_hash, k.expires_at, k.revoked_at, k.created_at,
       (CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked' WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END)::text AS state
  FROM pandokos.organization_key k
 WHERE k.key_id = sqlc.arg(key_id)::text;

-- name: ListOrganizationKeys :many
-- Organization scope.
SELECT k.id, k.organization_id, k.key_id, k.description, k.service_account_id, a.name AS service_account_name, a.roles, k.expires_at, k.revoked_at, k.created_at,
       (CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked' WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END)::text AS state
  FROM pandokos.organization_key k
  JOIN pandokos.organization_service_account a ON a.organization_id = k.organization_id AND a.id = k.service_account_id
 WHERE (sqlc.arg(state)::text = ''
        OR (CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked' WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END) = sqlc.arg(state)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN k.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN k.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN k.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN k.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: GetOrganizationKey :one
-- Organization scope: the metadata of one key of the organization, never the hash of its secret.
SELECT k.id, k.organization_id, k.key_id, k.description, k.service_account_id, a.name AS service_account_name, a.roles, k.expires_at, k.revoked_at, k.created_at,
       (CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked' WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END)::text AS state
  FROM pandokos.organization_key k
  JOIN pandokos.organization_service_account a ON a.organization_id = k.organization_id AND a.id = k.service_account_id
 WHERE k.key_id = sqlc.arg(key_id)::text;

-- name: RevokeOrganizationKey :execrows
-- Organization scope.
UPDATE pandokos.organization_key
   SET revoked_at = now()
 WHERE key_id = sqlc.arg(key_id)::text
   AND revoked_at IS NULL;

-- name: LookupOrganizationKey :one
-- No scope: the organization of a key ID, or the empty string.
SELECT COALESCE(pandokos.organization_key_lookup(sqlc.arg(key_id)::text)::text, '')::text AS organization_id;

-- name: RecordOrganizationAuthFailure :one
-- No scope.
SELECT pandokos.record_organization_auth_failure(sqlc.arg(key_id)::text, sqlc.arg(reason)::text,
                                                 sqlc.arg(request_id)::text)::boolean AS recorded;

-- name: InsertOrganizationAuditEvent :exec
-- Organization scope, or platform scope for what the platform does to an organization. detail is JSON text.
INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_id, actor_name, key_id, action,
                                               resource_type, resource_id, outcome, request_id, reason, detail)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(actor_type)::text, sqlc.arg(actor_id)::text, sqlc.arg(actor_name)::text,
        sqlc.arg(key_id)::text, sqlc.arg(action)::text, sqlc.arg(resource_type)::text, sqlc.arg(resource_id)::text,
        sqlc.arg(outcome)::text, sqlc.arg(request_id)::text, sqlc.arg(reason)::text, sqlc.arg(detail)::text::jsonb);

-- name: ListOrganizationAuditEvents :many
-- Organization scope.
SELECT e.seq, e.id, e.occurred_at, e.actor_type, e.actor_id, e.actor_name, e.key_id, e.action, e.resource_type,
       e.resource_id, e.outcome, e.request_id, e.reason, e.detail::text AS detail, e.prev_hash, e.hash
  FROM pandokos.organization_audit_event e
 WHERE e.seq < sqlc.arg(before_seq)::bigint
   AND (sqlc.narg(from_at)::timestamptz IS NULL OR e.occurred_at >= sqlc.narg(from_at)::timestamptz)
   AND (sqlc.narg(to_at)::timestamptz IS NULL OR e.occurred_at < sqlc.narg(to_at)::timestamptz)
   AND (sqlc.arg(action)::text = '' OR e.action = sqlc.arg(action)::text
        OR (right(sqlc.arg(action)::text, 1) = '.' AND starts_with(e.action, sqlc.arg(action)::text)))
   AND (sqlc.arg(resource_type)::text = '' OR e.resource_type = sqlc.arg(resource_type)::text)
   AND (sqlc.arg(resource_id)::text = '' OR e.resource_id = sqlc.arg(resource_id)::text)
   AND (sqlc.arg(actor_type)::text = '' OR e.actor_type = sqlc.arg(actor_type)::text)
   AND (sqlc.arg(actor_id)::text = '' OR e.actor_id = sqlc.arg(actor_id)::text)
   AND (sqlc.arg(outcome)::text = '' OR e.outcome = sqlc.arg(outcome)::text)
   AND (sqlc.arg(request_id)::text = '' OR e.request_id = sqlc.arg(request_id)::text)
 ORDER BY e.seq DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: ExportOrganizationAuditEvents :many
-- Organization scope.
SELECT e.seq, e.id, e.occurred_at, e.actor_type, e.actor_id, e.actor_name, e.key_id, e.action, e.resource_type,
       e.resource_id, e.outcome, e.request_id, e.reason, e.detail::text AS detail, e.prev_hash, e.hash
  FROM pandokos.organization_audit_event e
 WHERE e.seq > sqlc.arg(after_seq)::bigint AND e.seq <= sqlc.arg(to_seq)::bigint
 ORDER BY e.seq
 LIMIT sqlc.arg(page_size)::integer;

-- name: GetOrganizationAuditHead :one
-- Organization scope.
SELECT c.seq, c.hash, c.anchor_seq, c.anchor_hash FROM pandokos.organization_audit_chain c
 WHERE c.organization_id = pandokos.current_organization_id();

-- name: OrganizationRetention :one
-- Organization scope, worker role. Returns the number of rows removed.
SELECT pandokos.organization_retention(sqlc.arg(audit_months)::integer)::bigint AS removed;

-- name: ListOrganizationKEKs :many
-- Platform scope, admin and worker roles. The wrapped key is the installation's ciphertext, never plaintext.
SELECT organization_id, version, state, kek_version, wrapped_key, created_at, retired_at
  FROM pandokos.organization_kek
 WHERE (sqlc.narg(organization_id)::uuid IS NULL OR organization_id = sqlc.narg(organization_id)::uuid)
 ORDER BY organization_id, version;

-- name: InsertOrganizationKEK :execrows
-- Platform scope. The guard of the table numbers the version and names the active installation version.
INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(version)::integer, sqlc.arg(kek_version)::text, sqlc.arg(wrapped_key)::bytea);

-- name: SetOrganizationKEKState :execrows
-- Platform scope.
UPDATE pandokos.organization_kek
   SET state = sqlc.arg(state)::text
 WHERE organization_id = sqlc.arg(organization_id)::uuid AND version = sqlc.arg(version)::integer;

-- name: RewrapOrganizationKEK :execrows
-- Platform scope: the same key, wrapped again under the installation's active key version.
UPDATE pandokos.organization_kek
   SET kek_version = sqlc.arg(kek_version)::text, wrapped_key = sqlc.arg(wrapped_key)::bytea
 WHERE organization_id = sqlc.arg(organization_id)::uuid AND version = sqlc.arg(version)::integer
   AND state <> 'retired';

-- name: TenantOrganizationKEK :many
-- Tenant session, every role: the key version of the tenant's own organization; the active one when version is NULL.
-- A retired version answers with an empty kek_version and wrapped_key: its key is destroyed.
SELECT k.organization_id::uuid AS organization_id, k.version::integer AS version, k.state::text AS state,
       COALESCE(k.kek_version, '')::text AS kek_version, COALESCE(k.wrapped_key, ''::bytea)::bytea AS wrapped_key
  FROM pandokos.tenant_organization_kek(sqlc.narg(version)::integer) k;

-- name: OrganizationKEKUsage :many
-- Platform scope: the number of data keys wrapped under each version of an organization's key.
SELECT u.version::integer AS version, u.data_keys::bigint AS data_keys FROM pandokos.organization_kek_usage(sqlc.arg(organization)::uuid) u;

-- name: RetireOrganizationKEKs :one
-- Platform scope, worker role. Returns the number of versions retired.
SELECT pandokos.organization_kek_retire(sqlc.arg(organization)::uuid)::integer AS retired;

-- name: UpgradeCompleted :one
-- Any role, no scope: the schema version declared complete, 0 before any.
SELECT COALESCE(max(schema_version), 0)::integer AS schema_version FROM pandokos.upgrade_completed;

-- name: CompleteUpgrade :one
-- Platform scope, admin role. Returns 'completed' or 'unchanged'.
SELECT pandokos.upgrade_complete(sqlc.arg(schema_version)::integer, sqlc.arg(actor)::text)::text AS result;

-- name: ListOrganizationStates :many
-- Platform scope, worker role: every organization and its state, for the jobs that visit each.
SELECT id, state FROM pandokos.organization ORDER BY id;

-- name: ListOrganizationTenantsForRewrap :many
-- Platform scope, worker role: the tenants of an organization that are not deleted.
SELECT l.tenant_id::uuid AS tenant_id
  FROM pandokos.organization_tenant l
  JOIN pandokos.tenant t ON t.id = l.tenant_id
 WHERE l.organization_id = sqlc.arg(organization)::uuid AND t.state <> 'deleted'
 ORDER BY l.tenant_id;

-- name: ListUnlinkedTenantsForRewrap :many
-- Platform scope, worker role: the tenants that are not deleted and have no organization yet.
SELECT t.id::uuid AS id
  FROM pandokos.tenant t
 WHERE t.state <> 'deleted'
   AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)
 ORDER BY t.id;

-- name: OrganizationTenantCounts :many
-- Platform scope: the number of tenants that are not deleted, for each of the organizations.
SELECT l.organization_id::uuid AS organization_id, count(*)::integer AS tenants
  FROM pandokos.organization_tenant l
  JOIN pandokos.tenant t ON t.id = l.tenant_id
 WHERE l.organization_id = ANY(sqlc.arg(organizations)::uuid[]) AND t.state <> 'deleted'
 GROUP BY l.organization_id;

-- name: OrganizationsOfTenants :many
-- Platform scope: the organization of each of the tenants that has one.
SELECT l.tenant_id::uuid AS tenant_id, l.organization_id::uuid AS organization_id
  FROM pandokos.organization_tenant l
 WHERE l.tenant_id = ANY(sqlc.arg(tenants)::uuid[]);

-- name: CreateOrganizationTransitKey :exec
-- Platform scope, admin and worker roles. The name of the key an organization has in the key service; written once.
INSERT INTO pandokos.organization_transit_key (organization_id, name)
VALUES (sqlc.arg(organization)::uuid, sqlc.arg(name)::text)
ON CONFLICT (organization_id) DO NOTHING;

-- name: GetOrganizationTransitKey :one
-- Platform scope.
SELECT organization_id, name, created_at, destroyed_at
  FROM pandokos.organization_transit_key
 WHERE organization_id = sqlc.arg(organization)::uuid;

-- name: OrganizationTransitKeyState :one
-- Platform scope: the name of the transit key of an organization, whether it is destroyed and whether a live version
-- of the organization's key is wrapped by it (the first byte of wrapped_key is 0x05).
SELECT k.name, (k.destroyed_at IS NOT NULL)::boolean AS destroyed,
       EXISTS (SELECT 1 FROM pandokos.organization_kek e
                WHERE e.organization_id = k.organization_id AND e.state <> 'retired' AND get_byte(e.wrapped_key, 0) = 5)::boolean AS in_use
  FROM pandokos.organization_transit_key k
 WHERE k.organization_id = sqlc.arg(organization)::uuid;

-- name: ListOrganizationTransitKeysToDestroy :many
-- Platform scope, worker role: the keys of the organizations that are deleted and whose key is not yet destroyed.
SELECT k.organization_id, k.name, k.created_at, k.destroyed_at
  FROM pandokos.organization_transit_key k
  JOIN pandokos.organization o ON o.id = k.organization_id
 WHERE o.state = 'deleted' AND k.destroyed_at IS NULL
 ORDER BY k.organization_id
 LIMIT sqlc.arg(max_rows)::integer;

-- name: MarkOrganizationTransitKeyDestroyed :execrows
-- Platform scope, worker role.
UPDATE pandokos.organization_transit_key
   SET destroyed_at = now()
 WHERE organization_id = sqlc.arg(organization)::uuid AND destroyed_at IS NULL;

-- name: ListOrganizationTransitKeys :many
-- Platform scope.
SELECT organization_id, name, created_at, destroyed_at
  FROM pandokos.organization_transit_key
 ORDER BY organization_id;

-- name: CountOrganizationKEKsByForm :many
-- Platform scope: the first byte of the wrapped key (its form) of the versions not retired, with a count.
SELECT get_byte(wrapped_key, 0)::integer AS form, count(*)::bigint AS versions
  FROM pandokos.organization_kek
 WHERE state <> 'retired'
 GROUP BY 1
 ORDER BY 1;

-- name: PutOrganizationSecretRecord :execrows
-- Organization scope, the administration: a record of a module's secret, inserted or replaced. A record of another
-- purpose is left alone.
INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
VALUES (sqlc.arg(organization)::uuid, sqlc.arg(id)::uuid, sqlc.arg(purpose)::text, sqlc.arg(sealed)::bytea,
        sqlc.arg(key_version)::integer)
ON CONFLICT (organization_id, id) DO UPDATE SET sealed = sqlc.arg(sealed)::bytea, key_version = sqlc.arg(key_version)::integer
 WHERE organization_secret.purpose = sqlc.arg(purpose)::text;

-- name: TenantOrganizationSecret :many
-- Tenant session, the gateway role: one record of one purpose of the tenant's own organization.
SELECT s.organization_id::uuid AS organization_id, s.key_version::integer AS key_version, s.sealed::bytea AS sealed
  FROM pandokos.tenant_organization_secret(sqlc.arg(id)::uuid, sqlc.arg(purpose)::text) s;

-- name: ListStaleOrganizationSecrets :many
-- Organization scope, the worker: the records sealed under another version than the active one.
SELECT id, purpose, sealed, key_version, set_at FROM pandokos.organization_secret
 WHERE organization_id = sqlc.arg(organization)::uuid AND key_version <> sqlc.arg(key_version)::integer
 ORDER BY id;

-- name: ResealOrganizationSecretRecord :execrows
-- Organization scope, the worker: the same secret under another version, unless it was replaced meanwhile.
UPDATE pandokos.organization_secret SET sealed = sqlc.arg(sealed)::bytea, key_version = sqlc.arg(key_version)::integer, resealed_at = now()
 WHERE organization_id = sqlc.arg(organization)::uuid AND id = sqlc.arg(id)::uuid AND set_at = sqlc.arg(set_at)::timestamptz;

-- name: ListOrganizationSecretTimes :many
-- Organization scope, the administration: when each record of one purpose was last written.
SELECT id, set_at FROM pandokos.organization_secret
 WHERE organization_id = sqlc.arg(organization)::uuid AND purpose = sqlc.arg(purpose)::text;

-- name: DeleteOrganizationSecretRecord :execrows
-- Organization scope, the administration: a record of a module's secret, with the rows that cascade from it.
DELETE FROM pandokos.organization_secret
 WHERE organization_id = sqlc.arg(organization)::uuid AND id = sqlc.arg(id)::uuid AND purpose = sqlc.arg(purpose)::text;
