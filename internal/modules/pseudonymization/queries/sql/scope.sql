-- Statements of the scope rows and of their counters. The scope row is the one that is locked before a write.

-- name: FindScopes :many
-- By the clear name or, for a scope that was erased whole, by the fingerprint of its name.
SELECT s.id, s.name, s.restore, s.similar_words, s.retired_into, r.name AS successor, s.version, s.entries,
       s.people, s.created_at, s.erased_at, CURRENT_DATE::date AS today
  FROM pandokos.pseudonymization_scope s
  LEFT JOIN pandokos.pseudonymization_scope r ON r.tenant_id = s.tenant_id AND r.id = s.retired_into
 WHERE s.name = sqlc.arg(name)::text OR s.name_lookup = sqlc.narg(lookup)::bytea;

-- name: GetScope :one
SELECT s.id, s.name, s.restore, s.similar_words, s.retired_into, r.name AS successor, s.version, s.entries,
       s.people, s.created_at, s.erased_at, CURRENT_DATE::date AS today
  FROM pandokos.pseudonymization_scope s
  LEFT JOIN pandokos.pseudonymization_scope r ON r.tenant_id = s.tenant_id AND r.id = s.retired_into
 WHERE s.id = sqlc.arg(id);

-- name: ListScopes :many
SELECT s.id, s.name, s.restore, s.similar_words, s.retired_into, r.name AS successor, s.version, s.entries,
       s.people, s.created_at, s.erased_at
  FROM pandokos.pseudonymization_scope s
  LEFT JOIN pandokos.pseudonymization_scope r ON r.tenant_id = s.tenant_id AND r.id = s.retired_into
 WHERE sqlc.narg(after)::uuid IS NULL OR s.id > sqlc.narg(after)::uuid
 ORDER BY s.id
 LIMIT sqlc.arg(page_size)::integer;

-- name: ScopeVersion :one
SELECT s.version FROM pandokos.pseudonymization_scope s WHERE s.id = sqlc.arg(id);

-- name: LockScope :one
SELECT s.id FROM pandokos.pseudonymization_scope s WHERE s.id = sqlc.arg(id) FOR UPDATE;

-- name: LockScopes :many
-- In the order of id, which every transaction that locks more than one scope follows.
SELECT s.id FROM pandokos.pseudonymization_scope s
 WHERE s.id = ANY(sqlc.arg(id)::uuid[]) ORDER BY s.id FOR UPDATE;

-- name: ScopeGroup :many
-- The scopes named and those retired into one of them.
SELECT s.id, s.retired_into FROM pandokos.pseudonymization_scope s
 WHERE s.id = ANY(sqlc.arg(id)::uuid[]) OR s.retired_into = ANY(sqlc.arg(id)::uuid[])
 ORDER BY s.id;

-- name: InsertScope :one
INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore, similar_words)
VALUES (sqlc.arg(tenant_id), sqlc.arg(name)::text, sqlc.arg(restore)::text, sqlc.arg(similar_words)::boolean)
RETURNING id;

-- name: ScopeWritten :exec
-- A write raises the version, moves the counts and puts the clear name back on a scope that was erased whole.
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1,
       entries = entries + sqlc.arg(entries)::integer,
       people = people + sqlc.arg(people)::integer,
       name = sqlc.arg(name)::text, name_lookup = NULL
 WHERE id = sqlc.arg(id);

-- name: ScopeExpired :exec
-- What the retention changes: the worker may write no other column.
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, entries = entries - sqlc.arg(entries)::integer
 WHERE id = sqlc.arg(id);

-- name: ConfigureScope :exec
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, restore = sqlc.arg(restore)::text, similar_words = sqlc.arg(similar_words)::boolean
 WHERE id = sqlc.arg(id);

-- name: RetireScopes :exec
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, retired_into = sqlc.arg(retired_into)
 WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: LeaveGroup :exec
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, retired_into = NULL
 WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: NameScope :exec
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, name = sqlc.arg(name)::text, name_lookup = NULL
 WHERE id = sqlc.arg(id);

-- name: RaiseScopeVersion :exec
UPDATE pandokos.pseudonymization_scope SET version = version + 1 WHERE id = sqlc.arg(id);

-- name: EraseScope :exec
-- The fingerprint takes the place of the name; a scope erased before keeps the one it has.
UPDATE pandokos.pseudonymization_scope
   SET version = version + 1, name = NULL, name_lookup = coalesce(sqlc.narg(lookup)::bytea, name_lookup),
       erased_at = now(), entries = 0, people = 0
 WHERE id = sqlc.arg(id);

-- name: DeleteScope :exec
DELETE FROM pandokos.pseudonymization_scope WHERE id = sqlc.arg(id);

-- name: HasCounter :one
SELECT EXISTS (SELECT 1 FROM pandokos.pseudonymization_counter c WHERE c.scope_id = sqlc.arg(scope_id));

-- name: ListCounters :many
SELECT c.series, c.last FROM pandokos.pseudonymization_counter c WHERE c.scope_id = sqlc.arg(scope_id);

-- name: RaiseCounters :exec
-- The trigger of the table refuses a number that goes down.
INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last)
SELECT sqlc.arg(tenant_id), sqlc.arg(scope_id), unnest(sqlc.arg(series)::text[]), unnest(sqlc.arg(last)::integer[])
    ON CONFLICT (tenant_id, scope_id, series) DO UPDATE SET last = EXCLUDED.last;

-- name: TenantState :one
-- A tenant reads its own row: the export of the vault asks it before each piece.
SELECT t.state FROM pandokos.tenant t WHERE t.id = sqlc.arg(id)::uuid;
