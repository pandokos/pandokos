-- Statements of the deletion of a tenant, in the order in which no key of the module is left pointing at nothing.
-- Each deletes at most a batch of the rows of the session's tenant.

-- name: EraseBindings :execrows
DELETE FROM pandokos.pseudonymization_binding
 WHERE (tenant_id, service_account_id) IN (SELECT b.tenant_id, b.service_account_id
       FROM pandokos.pseudonymization_binding b LIMIT sqlc.arg(batch)::integer);

-- name: ErasePolicies :execrows
DELETE FROM pandokos.pseudonymization_policy
 WHERE (tenant_id, id) IN (SELECT p.tenant_id, p.id FROM pandokos.pseudonymization_policy p
       LIMIT sqlc.arg(batch)::integer);

-- name: EraseExemptDays :execrows
DELETE FROM pandokos.pseudonymization_exempt_day
 WHERE (tenant_id, account, provider, model, day) IN (SELECT d.tenant_id, d.account, d.provider, d.model, d.day
       FROM pandokos.pseudonymization_exempt_day d LIMIT sqlc.arg(batch)::integer);

-- name: EraseLinks :execrows
DELETE FROM pandokos.pseudonymization_person_entry
 WHERE (tenant_id, person_id, form, position) IN (SELECT l.tenant_id, l.person_id, l.form, l.position
       FROM pandokos.pseudonymization_person_entry l LIMIT sqlc.arg(batch)::integer);

-- name: EraseAliases :execrows
DELETE FROM pandokos.pseudonymization_entry
 WHERE (tenant_id, id) IN (SELECT e.tenant_id, e.id FROM pandokos.pseudonymization_entry e
       WHERE e.alias_of IS NOT NULL LIMIT sqlc.arg(batch)::integer);

-- name: EraseEntries :execrows
DELETE FROM pandokos.pseudonymization_entry
 WHERE (tenant_id, id) IN (SELECT e.tenant_id, e.id FROM pandokos.pseudonymization_entry e
       LIMIT sqlc.arg(batch)::integer);

-- name: ErasePeople :execrows
DELETE FROM pandokos.pseudonymization_person
 WHERE (tenant_id, id) IN (SELECT p.tenant_id, p.id FROM pandokos.pseudonymization_person p
       LIMIT sqlc.arg(batch)::integer);

-- name: EraseCounters :execrows
DELETE FROM pandokos.pseudonymization_counter
 WHERE (tenant_id, scope_id, series) IN (SELECT c.tenant_id, c.scope_id, c.series
       FROM pandokos.pseudonymization_counter c LIMIT sqlc.arg(batch)::integer);

-- name: EraseRetiredScopes :execrows
DELETE FROM pandokos.pseudonymization_scope
 WHERE (tenant_id, id) IN (SELECT s.tenant_id, s.id FROM pandokos.pseudonymization_scope s
       WHERE s.retired_into IS NOT NULL LIMIT sqlc.arg(batch)::integer);

-- name: EraseScopes :execrows
DELETE FROM pandokos.pseudonymization_scope
 WHERE (tenant_id, id) IN (SELECT s.tenant_id, s.id FROM pandokos.pseudonymization_scope s
       LIMIT sqlc.arg(batch)::integer);

-- name: EraseSettings :execrows
DELETE FROM pandokos.pseudonymization_settings;

-- name: CountVaultUpTo :one
-- The rows left, counted no further than the batch in each table.
SELECT ((SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_person_entry LIMIT sqlc.arg(batch)::integer) a)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_entry LIMIT sqlc.arg(batch)::integer) b)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_person LIMIT sqlc.arg(batch)::integer) c)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_counter LIMIT sqlc.arg(batch)::integer) d)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_scope LIMIT sqlc.arg(batch)::integer) e)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_settings LIMIT sqlc.arg(batch)::integer) f)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_binding LIMIT sqlc.arg(batch)::integer) g)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_policy LIMIT sqlc.arg(batch)::integer) h)
      + (SELECT count(*) FROM (SELECT 1 FROM pandokos.pseudonymization_exempt_day LIMIT sqlc.arg(batch)::integer) i))::bigint AS left_rows;
