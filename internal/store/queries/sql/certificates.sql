-- Certificate scopes and certificate mappings (sprint 8.3, ADR 0086).
--
-- CertificateScopeLookup runs without a tenant session (db.Unscoped): the tenant is not known yet, and the
-- function is the one path from a certificate identity to a tenant. CertificatePrincipal and
-- RecordCertificateAuthFailure run in the session of the tenant the lookup returned. Scopes are written in
-- platform scope; the statements on certificate_mapping run in a tenant session and do not name the tenant
-- in a WHERE clause on purpose: the policy does (TEN-04). tenant_id appears only where a row is inserted.

-- name: CertificateScopeLookup :many
SELECT l.scope_id::text AS scope_id, l.tenant_id::text AS tenant_id
  FROM pandokos.certificate_scope_lookup(sqlc.arg(kind)::text, sqlc.arg(identity)::text) l;

-- name: CertificatePrincipal :one
SELECT m.id AS mapping_id,
       s.id AS service_account_id, s.name AS service_account_name, s.state AS service_account_state,
       s.valid_from, s.valid_until,
       t.id AS tenant_id, t.name AS tenant_name, t.state AS tenant_state,
       COALESCE((SELECT array_agg(r.role ORDER BY r.role) FROM pandokos.role_assignment r
                  WHERE r.service_account_id = m.service_account_id), '{}')::text[] AS roles,
       COALESCE((SELECT array_agg(DISTINCT p ORDER BY p)
                   FROM pandokos.role_assignment r
                   JOIN pandokos.tenant_role c
                     ON c.tenant_id = r.tenant_id AND c.name = r.role AND c.state = 'active'
                  CROSS JOIN LATERAL unnest(c.permissions) AS p
                  WHERE r.service_account_id = m.service_account_id), '{}')::text[] AS granted
  FROM pandokos.certificate_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
  JOIN pandokos.tenant t ON t.id = m.tenant_id
 WHERE m.scope_id = sqlc.arg(scope_id)::uuid
   AND m.identity = sqlc.arg(identity)::text;

-- name: RecordCertificateAuthFailure :exec
SELECT pandokos.record_certificate_auth_failure(sqlc.arg(scope_id)::uuid, sqlc.arg(reason)::text,
                                                sqlc.arg(identity)::text, sqlc.arg(request_id)::text);

-- Certificate scopes. Platform session, except the two reads a tenant session makes of its own rows (the
-- policy certificate_scope_self narrows them).

-- name: CreateCertificateScope :one
INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern, description, enabled)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(kind)::text, sqlc.arg(pattern)::text, sqlc.arg(description)::text,
        sqlc.arg(enabled)::boolean)
RETURNING id, tenant_id, kind, pattern, description, enabled, created_at, updated_at;

-- name: GetCertificateScope :one
SELECT s.id, s.tenant_id, s.kind, s.pattern, s.description, s.enabled, s.created_at, s.updated_at
  FROM pandokos.certificate_scope s
 WHERE s.id = sqlc.arg(id)::uuid;

-- name: LockCertificateScope :one
SELECT s.id
  FROM pandokos.certificate_scope s
 WHERE s.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListCertificateScopes :many
SELECT s.id, s.tenant_id, s.kind, s.pattern, s.description, s.enabled, s.created_at, s.updated_at
  FROM pandokos.certificate_scope s
 WHERE (sqlc.arg(tenant_id)::text = '' OR s.tenant_id::text = sqlc.arg(tenant_id)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN s.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN s.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN s.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN s.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateCertificateScope :one
UPDATE pandokos.certificate_scope
   SET description = COALESCE(sqlc.narg(description)::text, description),
       enabled     = COALESCE(sqlc.narg(enabled)::boolean, enabled)
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, tenant_id, kind, pattern, description, enabled, created_at, updated_at;

-- name: DeleteCertificateScope :one
DELETE FROM pandokos.certificate_scope
 WHERE id = sqlc.arg(id)::uuid
RETURNING id, tenant_id, kind, pattern, description, enabled, created_at, updated_at;

-- Certificate mappings. Tenant session. Every row carries the pattern of its scope and the name of its
-- service account.

-- name: CreateCertificateMapping :one
WITH m AS (
    INSERT INTO pandokos.certificate_mapping (tenant_id, scope_id, identity, service_account_id, description)
    VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(scope_id)::uuid, sqlc.arg(identity)::text,
            sqlc.arg(service_account_id)::uuid, sqlc.arg(description)::text)
    RETURNING id, tenant_id, scope_id, identity, service_account_id, description, created_at, updated_at
)
SELECT m.id, m.tenant_id, m.scope_id, m.identity, m.service_account_id, s.name AS service_account_name,
       m.description, m.created_at, m.updated_at
  FROM m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id;

-- name: GetCertificateMapping :one
SELECT m.id, m.tenant_id, m.scope_id, m.identity, m.service_account_id, s.name AS service_account_name,
       m.description, m.created_at, m.updated_at
  FROM pandokos.certificate_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
 WHERE m.id = sqlc.arg(id)::uuid;

-- name: ListCertificateMappings :many
SELECT m.id, m.tenant_id, m.scope_id, m.identity, m.service_account_id, s.name AS service_account_name,
       m.description, m.created_at, m.updated_at
  FROM pandokos.certificate_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
 WHERE (sqlc.arg(scope_id)::text = '' OR m.scope_id::text = sqlc.arg(scope_id)::text)
   AND (sqlc.arg(service_account_id)::text = '' OR m.service_account_id::text = sqlc.arg(service_account_id)::text)
   AND (sqlc.arg(identity)::text = '' OR m.identity = sqlc.arg(identity)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN m.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN m.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN m.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN m.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: DeleteCertificateMapping :one
WITH m AS (
    DELETE FROM pandokos.certificate_mapping
     WHERE id = sqlc.arg(id)::uuid
    RETURNING id, tenant_id, scope_id, identity, service_account_id, description, created_at, updated_at
)
SELECT m.id, m.tenant_id, m.scope_id, m.identity, m.service_account_id, s.name AS service_account_name,
       m.description, m.created_at, m.updated_at
  FROM m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id;
