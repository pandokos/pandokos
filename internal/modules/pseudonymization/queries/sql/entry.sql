-- Statements of the entries. Rows are locked in the order of id wherever more than one is locked.

-- name: ListEntries :many
SELECT e.id, e.kind, e.label, e.number, e.role, e.as_number, e.part, e.alias_of, e.key_version, e.sealed,
       e.last_used_on
  FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id);

-- name: ListEntryShapes :many
-- What the retention reads: no column of a sealed value, which the worker has no privilege on.
SELECT e.id, e.kind, e.label, e.number, e.as_number, e.part, e.alias_of
  FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id);

-- name: ListEntriesAfter :many
-- A piece of a scope for the export of the vault: the entries after one, in the order of their numbers by kind,
-- sealed, with what the export says of each.
SELECT e.id, e.kind, e.label, e.number, e.role, e.as_number, e.part, e.key_version, e.sealed, e.created_at,
       e.last_used_on
  FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id)
   AND (e.kind, e.label, e.number) > (sqlc.arg(kind)::text, sqlc.arg(label)::text, sqlc.arg(number)::integer)
 ORDER BY e.kind, e.label, e.number
 LIMIT sqlc.arg(page_size)::integer;

-- name: FindTokens :many
-- The one statement of restore and check: the scope and its entries with the numbers asked for, sealed. A scope with
-- no such entry answers with one row without an entry. labels are those of the scope's values of the kind "other":
-- they say what is nearly a token. The CTE is materialized so that they are read once, not once for each row.
WITH scope AS MATERIALIZED (
    SELECT s.tenant_id, s.id, s.version, s.retired_into,
           ARRAY(SELECT DISTINCT o.label FROM pandokos.pseudonymization_entry o
                  WHERE o.tenant_id = s.tenant_id AND o.scope_id = s.id AND o.kind = 'other')::text[] AS labels
      FROM pandokos.pseudonymization_scope s
     WHERE s.name = sqlc.arg(name)::text OR s.name_lookup = sqlc.narg(lookup)::bytea
), asked AS (
    SELECT unnest(sqlc.arg(kind)::text[]) AS kind, unnest(sqlc.arg(label)::text[]) AS label,
           unnest(sqlc.arg(number)::integer[]) AS number
)
SELECT s.id AS scope_id, s.retired_into, CURRENT_DATE::date AS today, s.labels,
       f.id, coalesce(f.kind, '')::text AS kind, coalesce(f.label, '')::text AS label,
       coalesce(f.number, 0)::integer AS number, coalesce(f.as_number, false)::boolean AS as_number,
       coalesce(f.part, false)::boolean AS part, coalesce(f.key_version, 0)::integer AS key_version, f.sealed,
       coalesce(f.last_used_on, CURRENT_DATE)::date AS last_used_on
  FROM scope s
  LEFT JOIN LATERAL (
        SELECT e.id, e.kind, e.label, e.number, e.as_number, e.part, e.key_version, e.sealed, e.last_used_on
          FROM asked a
          JOIN pandokos.pseudonymization_entry e
            ON e.tenant_id = s.tenant_id AND e.scope_id = s.id AND e.kind = a.kind AND e.label = a.label
           AND e.number = a.number
       ) f ON true;

-- name: NewIDs :many
SELECT pandokos.uuid_v7()::uuid AS id FROM generate_series(1, sqlc.arg(count)::integer);

-- name: InsertEntries :exec
INSERT INTO pandokos.pseudonymization_entry
       (tenant_id, id, scope_id, kind, label, number, role, as_number, part, lookup, key_version, sealed)
SELECT sqlc.arg(tenant_id), unnest(sqlc.arg(id)::uuid[]), sqlc.arg(scope_id), unnest(sqlc.arg(kind)::text[]),
       unnest(sqlc.arg(label)::text[]), unnest(sqlc.arg(number)::integer[]),
       nullif(unnest(sqlc.arg(role)::text[]), ''), unnest(sqlc.arg(as_number)::boolean[]),
       unnest(sqlc.arg(part)::boolean[]), unnest(sqlc.arg(lookup)::bytea[]), sqlc.arg(key_version)::integer,
       unnest(sqlc.arg(sealed)::bytea[]);

-- name: SetAliases :exec
UPDATE pandokos.pseudonymization_entry e SET alias_of = a.target
  FROM (SELECT unnest(sqlc.arg(id)::uuid[]) AS id, unnest(sqlc.arg(target)::uuid[]) AS target) a
 WHERE e.id = a.id;

-- name: ClearAliases :exec
UPDATE pandokos.pseudonymization_entry SET alias_of = NULL WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: SetRoles :exec
UPDATE pandokos.pseudonymization_entry e SET role = r.role
  FROM (SELECT unnest(sqlc.arg(id)::uuid[]) AS id, unnest(sqlc.arg(role)::text[]) AS role) r
 WHERE e.id = r.id;

-- name: LockEntries :many
SELECT e.id FROM pandokos.pseudonymization_entry e
 WHERE e.id = ANY(sqlc.arg(id)::uuid[]) ORDER BY e.id FOR UPDATE;

-- name: LockScopeEntries :many
SELECT e.id FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id) ORDER BY e.id FOR UPDATE;

-- name: TouchEntries :exec
-- An entry is written at most once a day.
UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE
 WHERE id = ANY(sqlc.arg(id)::uuid[]) AND last_used_on < CURRENT_DATE;

-- name: DeleteEntries :execrows
DELETE FROM pandokos.pseudonymization_entry WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: DeleteExpiredEntries :execrows
-- What the retention deletes, locked before. The date is asked again here, so that an entry that was used is kept
-- whatever was read before. A word taken for another goes with that word, whenever it was used.
DELETE FROM pandokos.pseudonymization_entry e
 WHERE e.id = ANY(sqlc.arg(id)::uuid[])
   AND (e.last_used_on < CURRENT_DATE - sqlc.arg(days)::integer OR e.alias_of = ANY(sqlc.arg(id)::uuid[]));

-- name: DeleteScopeEntries :exec
DELETE FROM pandokos.pseudonymization_entry WHERE scope_id = sqlc.arg(scope_id);

-- name: ListUnusedScopes :many
SELECT DISTINCT e.scope_id FROM pandokos.pseudonymization_entry e
 WHERE e.last_used_on < CURRENT_DATE - sqlc.arg(days)::integer
 ORDER BY e.scope_id;

-- name: ListUnusedEntries :many
SELECT e.id FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id) AND e.last_used_on < CURRENT_DATE - sqlc.arg(days)::integer
 ORDER BY e.id LIMIT sqlc.arg(batch)::integer;

-- name: LockExpiring :many
-- The unused entries and the words taken for one of them, locked together in the order of id. unused is read after
-- the lock: an entry that was touched meanwhile is kept.
SELECT e.id, (e.last_used_on < CURRENT_DATE - sqlc.arg(days)::integer)::boolean AS unused
  FROM pandokos.pseudonymization_entry e
 WHERE e.scope_id = sqlc.arg(scope_id)
   AND (e.id = ANY(sqlc.arg(id)::uuid[]) OR e.alias_of = ANY(sqlc.arg(id)::uuid[]))
 ORDER BY e.id FOR UPDATE;
