-- Statements of the policies of a tenant and of the bindings of its service accounts. The content of a policy is
-- sealed: no statement takes a term, an allow value or an expression.

-- name: LockPolicies :exec
-- The one lock of the writes of a tenant's policies and bindings, held until the transaction ends: what one change
-- weakens is judged on what the change before it committed, rows that did not exist yet included.
SELECT pg_catalog.pg_advisory_xact_lock(
    pg_catalog.hashtextextended('pandokos.pseudonymization_policy:' || (sqlc.arg(tenant_id)::uuid)::text, 0));

-- name: AppliedPolicy :one
-- The policy of an account in one statement: its binding, the policy it names or the default, and why; with the
-- language and the country of the tenant, which apply also where no policy does.
SELECT (b.service_account_id IS NOT NULL)::boolean AS bound, coalesce(b.exempt, false)::boolean AS exempt,
       s.language, s.country, p.*
  FROM (SELECT sqlc.narg(account)::uuid AS account) a
  LEFT JOIN pandokos.pseudonymization_binding b ON b.service_account_id = a.account
  LEFT JOIN pandokos.pseudonymization_policy p
         ON p.id = b.policy_id OR (b.service_account_id IS NULL AND p.is_default)
  LEFT JOIN pandokos.pseudonymization_settings s ON true; -- at most the row of the tenant

-- name: GetPolicy :one
SELECT sqlc.embed(p),
       (SELECT count(*) FROM pandokos.pseudonymization_binding b WHERE b.policy_id = p.id)::integer AS bound_accounts
  FROM pandokos.pseudonymization_policy p WHERE p.name = sqlc.arg(name)::text;

-- name: ListPolicies :many
-- Every policy of the tenant without its content: a tenant holds few.
SELECT p.id, p.name, p.description, p.is_default, p.kinds, p.unreadable, p.exempt_models,
       p."analyse", p.scope_required, p.patterns, p.terms, p.allowed, p.content_lost, p.version, p.created_at, p.updated_at,
       (SELECT count(*) FROM pandokos.pseudonymization_binding b WHERE b.policy_id = p.id)::integer AS bound_accounts
  FROM pandokos.pseudonymization_policy p ORDER BY p.name COLLATE "C";

-- name: GetSealed :one
SELECT p.key_version, p.sealed, p.content_lost FROM pandokos.pseudonymization_policy p WHERE p.id = sqlc.arg(id)::uuid;

-- name: InsertPolicy :one
INSERT INTO pandokos.pseudonymization_policy (tenant_id, id, name, description, is_default, kinds, unreadable, exempt_models, "analyse", scope_required, patterns, terms, allowed, key_version, sealed)
VALUES (sqlc.arg(tenant_id), sqlc.arg(id), sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(is_default),
       sqlc.arg(kinds)::text[], sqlc.arg(unreadable)::text,
       sqlc.arg(exempt_models)::text[], sqlc.arg(analysis)::text, sqlc.arg(scope_required), sqlc.arg(patterns), sqlc.arg(terms), sqlc.arg(allowed),
       sqlc.narg(key_version), sqlc.narg(sealed))
RETURNING version;

-- name: UpdatePolicy :one
UPDATE pandokos.pseudonymization_policy
   SET description = sqlc.arg(description)::text, is_default = sqlc.arg(is_default), kinds = sqlc.arg(kinds)::text[],
       unreadable = sqlc.arg(unreadable)::text, exempt_models = sqlc.arg(exempt_models)::text[],
       "analyse" = sqlc.arg(analysis)::text, scope_required = sqlc.arg(scope_required),
       patterns = sqlc.arg(patterns), terms = sqlc.arg(terms), allowed = sqlc.arg(allowed),
       key_version = sqlc.narg(key_version), sealed = sqlc.narg(sealed), content_lost = false,
       version = version + 1, updated_at = now()
 WHERE id = sqlc.arg(id)
RETURNING version;

-- name: ClearDefault :exec
UPDATE pandokos.pseudonymization_policy SET is_default = false, version = version + 1, updated_at = now()
 WHERE id = sqlc.arg(id)::uuid;

-- name: DeletePolicy :exec
DELETE FROM pandokos.pseudonymization_policy WHERE id = sqlc.arg(id)::uuid;

-- name: GetBinding :one
SELECT b.policy_id, b.exempt FROM pandokos.pseudonymization_binding b
 WHERE b.service_account_id = sqlc.arg(account)::uuid;

-- name: UpsertBinding :exec
INSERT INTO pandokos.pseudonymization_binding AS b (tenant_id, service_account_id, policy_id, exempt)
VALUES (sqlc.arg(tenant_id), sqlc.arg(account), sqlc.narg(policy_id), sqlc.arg(exempt))
    ON CONFLICT (tenant_id, service_account_id)
    DO UPDATE SET policy_id = excluded.policy_id, exempt = excluded.exempt, updated_at = now();

-- name: DeleteBinding :exec
DELETE FROM pandokos.pseudonymization_binding WHERE service_account_id = sqlc.arg(account)::uuid;

-- name: ListBindings :many
SELECT b.service_account_id, p.name AS policy_name, b.exempt, b.updated_at
  FROM pandokos.pseudonymization_binding b
  LEFT JOIN pandokos.pseudonymization_policy p ON p.id = b.policy_id
 WHERE sqlc.narg(after)::uuid IS NULL OR b.service_account_id > sqlc.narg(after)::uuid
 ORDER BY b.service_account_id
 LIMIT sqlc.arg(page_size)::integer;
