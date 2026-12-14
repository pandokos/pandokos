-- Tenants. Every statement runs in platform scope (store.DB.Platform or Provision), except
-- GetTenantSelf, which runs in the tenant's own session.

-- name: CreateTenant :one
INSERT INTO pandokos.tenant (name, display_name, time_zone, external_reference)
VALUES (sqlc.arg(name)::text, sqlc.arg(display_name)::text, sqlc.arg(time_zone)::text, sqlc.arg(external_reference)::text)
RETURNING id, name, display_name, state, created_at, updated_at, state_changed_at,
          time_zone, time_zone_previous, time_zone_effective_from,
          active_currency, active_currency_previous, active_currency_effective_from, external_reference;

-- name: GetTenant :one
SELECT id, name, display_name, state, created_at, updated_at, state_changed_at,
       time_zone, time_zone_previous, time_zone_effective_from,
       active_currency, active_currency_previous, active_currency_effective_from, external_reference
  FROM pandokos.tenant
 WHERE id = sqlc.arg(id)::uuid;

-- name: GetTenantForUpdate :one
SELECT id, name, display_name, state, created_at, updated_at, state_changed_at,
       time_zone, time_zone_previous, time_zone_effective_from,
       active_currency, active_currency_previous, active_currency_effective_from, external_reference
  FROM pandokos.tenant
 WHERE id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListTenants :many
SELECT t.id, t.name, t.display_name, t.state, t.created_at, t.updated_at, t.state_changed_at,
       t.time_zone, t.time_zone_previous, t.time_zone_effective_from,
       t.active_currency, t.active_currency_previous, t.active_currency_effective_from, external_reference
  FROM pandokos.tenant t
 WHERE (sqlc.arg(state)::text = '' OR t.state = sqlc.arg(state)::text)
   AND (sqlc.arg(name)::text = '' OR t.name = sqlc.arg(name)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN t.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN t.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (t.name, t.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (t.name, t.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN t.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN t.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN t.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN t.name END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN t.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN t.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateTenant :one
UPDATE pandokos.tenant
   SET name         = CASE WHEN sqlc.arg(set_name)::boolean THEN sqlc.arg(name)::text ELSE name END,
       display_name = CASE WHEN sqlc.arg(set_display_name)::boolean THEN sqlc.arg(display_name)::text ELSE display_name END,
       external_reference = COALESCE(sqlc.narg(external_reference)::text, external_reference)
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, name, display_name, state, created_at, updated_at, state_changed_at,
          time_zone, time_zone_previous, time_zone_effective_from,
          active_currency, active_currency_previous, active_currency_effective_from, external_reference;

-- name: SetTenantState :one
UPDATE pandokos.tenant
   SET state = sqlc.arg(state)::text
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, name, display_name, state, created_at, updated_at, state_changed_at,
          time_zone, time_zone_previous, time_zone_effective_from,
          active_currency, active_currency_previous, active_currency_effective_from, external_reference;

-- The time zone of the tenant of the session: the zone that is or will be in force, the one in
-- force until effective_from when a change is pending ('' is the default of the installation).
-- Gateway pool (with the rules), admin pool (capability check, time zone operations).

-- name: GetTenantTimeZone :one
SELECT t.time_zone, t.time_zone_previous, t.time_zone_effective_from
  FROM pandokos.tenant t
 WHERE t.id = pandokos.current_tenant_id();

-- Admin pool. The row is locked: two changes of the zone do not interleave. In a tenant session
-- the row is the tenant's own; in the platform scope the tenant is named. db_now is the time the
-- trigger of the table compares with: the instant of a change is computed from it.

-- name: LockTenantTimeZone :one
SELECT t.id, t.time_zone, t.time_zone_previous, t.time_zone_effective_from, now()::timestamptz AS db_now
  FROM pandokos.tenant t
 WHERE t.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: SetTenantTimeZone :one
UPDATE pandokos.tenant
   SET time_zone                = sqlc.arg(time_zone)::text,
       time_zone_previous       = sqlc.arg(time_zone_previous)::text,
       time_zone_effective_from = sqlc.narg(time_zone_effective_from)::timestamptz
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, time_zone, time_zone_previous, time_zone_effective_from;

-- The subject a creation names, as the identifier of its row: a service account by ID; for 'key'
-- a virtual key that is not revoked, by key ID, or a subject mapping by ID (of the old table or an
-- identity of an organization issuer). All three are empty
-- for the tenant and for a subject that is not in this tenant.

-- name: ResolveLimitSubject :one
SELECT COALESCE((SELECT s.id::text FROM pandokos.service_account s
                  WHERE sqlc.arg(subject_kind)::text = 'service_account'
                    AND s.id::text = sqlc.arg(subject_id)::text), '')::text AS service_account_id,
       COALESCE((SELECT v.id::text FROM pandokos.virtual_key v
                  WHERE sqlc.arg(subject_kind)::text = 'key' AND v.key_id = sqlc.arg(subject_id)::text
                    AND v.revoked_at IS NULL), '')::text AS virtual_key_id,
       COALESCE((SELECT sm.id::text FROM pandokos.subject_mapping sm
                  WHERE sqlc.arg(subject_kind)::text = 'key'
                    AND sm.id::text = sqlc.arg(subject_id)::text),
                (SELECT im.id::text FROM pandokos.identity_mapping im
                  WHERE sqlc.arg(subject_kind)::text = 'key' AND im.tenant_id IS NOT NULL AND NOT im.legacy
                    AND im.id::text = sqlc.arg(subject_id)::text), '')::text AS subject_mapping_id;

-- The active currency of a tenant (migration 0012) is a column of its row: these statements are the
-- kernel's, and the gateway calls them here (sprint 14.3, section 5.13).

-- The active currency of the tenant of the session: the currency that is or will be in force, the
-- one in force until effective_from when a change is pending ('' is the default of the
-- installation). Gateway pool (with the tenant's prices, and with its limit rules), admin pool.

-- name: GetTenantActiveCurrency :one
SELECT t.active_currency, t.active_currency_previous, t.active_currency_effective_from
  FROM pandokos.tenant t
 WHERE t.id = pandokos.current_tenant_id();

-- Admin pool, session of the tenant. The row is locked: two changes do not interleave. db_now is
-- the time the trigger of the table compares with; the time zone columns give the calendar the
-- instant of a change is computed in.

-- name: LockTenantActiveCurrency :one
SELECT t.id, t.active_currency, t.active_currency_previous, t.active_currency_effective_from,
       t.time_zone, t.time_zone_previous, t.time_zone_effective_from, now()::timestamptz AS db_now
  FROM pandokos.tenant t
 WHERE t.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: SetTenantActiveCurrency :one
UPDATE pandokos.tenant
   SET active_currency                = sqlc.arg(active_currency)::text,
       active_currency_previous       = sqlc.arg(active_currency_previous)::text,
       active_currency_effective_from = sqlc.narg(active_currency_effective_from)::timestamptz
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, active_currency, active_currency_previous, active_currency_effective_from;

-- The tenants a pass of the worker runs for: platform scope, identifiers only.

-- name: ListTenantsForWorker :many
SELECT t.id FROM pandokos.tenant t WHERE t.state IN ('active', 'suspended') ORDER BY t.id;
