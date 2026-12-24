-- Statements of the declared people and of what holds a word or a value to them.

-- name: ListPeople :many
SELECT p.id, p.external_id, p.number, p.active
  FROM pandokos.pseudonymization_person p
 WHERE p.scope_id = sqlc.arg(scope_id);

-- name: ListLinks :many
SELECT l.person_id, l.form, l.position, l.entry_id
  FROM pandokos.pseudonymization_person p
  JOIN pandokos.pseudonymization_person_entry l ON l.tenant_id = p.tenant_id AND l.person_id = p.id
 WHERE p.scope_id = sqlc.arg(scope_id);

-- name: InsertPeople :exec
INSERT INTO pandokos.pseudonymization_person (tenant_id, id, scope_id, external_id, number, active)
SELECT sqlc.arg(tenant_id), unnest(sqlc.arg(id)::uuid[]), sqlc.arg(scope_id), unnest(sqlc.arg(external_id)::text[]),
       unnest(sqlc.arg(number)::integer[]), unnest(sqlc.arg(active)::boolean[]);

-- name: SetPeopleActive :exec
UPDATE pandokos.pseudonymization_person SET active = sqlc.arg(active)::boolean
 WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: DeletePeople :execrows
DELETE FROM pandokos.pseudonymization_person WHERE id = ANY(sqlc.arg(id)::uuid[]);

-- name: DeleteScopePeople :exec
DELETE FROM pandokos.pseudonymization_person WHERE scope_id = sqlc.arg(scope_id);

-- name: InsertLinks :exec
INSERT INTO pandokos.pseudonymization_person_entry (tenant_id, person_id, form, position, entry_id)
SELECT sqlc.arg(tenant_id), unnest(sqlc.arg(person_id)::uuid[]), unnest(sqlc.arg(form)::smallint[]),
       unnest(sqlc.arg(position)::smallint[]), unnest(sqlc.arg(entry_id)::uuid[]);

-- name: DeleteLinks :exec
DELETE FROM pandokos.pseudonymization_person_entry l
 USING (SELECT unnest(sqlc.arg(person_id)::uuid[]) AS person_id, unnest(sqlc.arg(form)::smallint[]) AS form,
               unnest(sqlc.arg(position)::smallint[]) AS position) d
 WHERE l.person_id = d.person_id AND l.form = d.form AND l.position = d.position;

-- name: DeletePeopleLinks :exec
DELETE FROM pandokos.pseudonymization_person_entry WHERE person_id = ANY(sqlc.arg(person_id)::uuid[]);

-- name: DeleteScopeLinks :exec
DELETE FROM pandokos.pseudonymization_person_entry l
 USING pandokos.pseudonymization_person p
 WHERE p.tenant_id = l.tenant_id AND p.id = l.person_id AND p.scope_id = sqlc.arg(scope_id);

-- name: MoveLink :exec
-- A word of a declared name that is one no longer becomes a value of its person.
UPDATE pandokos.pseudonymization_person_entry SET form = 0, position = sqlc.arg(new_position)::smallint
 WHERE person_id = sqlc.arg(person_id) AND form = sqlc.arg(form)::smallint AND position = sqlc.arg(position)::smallint;

-- name: ListHolders :many
-- The declared people that hold one of these entries, each once for an entry.
SELECT DISTINCT l.entry_id, p.external_id, p.number, p.active
  FROM pandokos.pseudonymization_person p
  JOIN pandokos.pseudonymization_person_entry l ON l.tenant_id = p.tenant_id AND l.person_id = p.id
 WHERE p.scope_id = sqlc.arg(scope_id) AND l.entry_id = ANY(sqlc.arg(entry_id)::uuid[])
 ORDER BY l.entry_id, p.number;
