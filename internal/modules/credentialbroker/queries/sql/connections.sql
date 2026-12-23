-- Connections of the credential broker. Every statement runs in a tenant session. The admin role cannot read the
-- sealed secret: the statements of a credential name metadata columns only.

-- name: CreateConnection :one
INSERT INTO pandokos.connection (tenant_id, name, description, base_url, private, scheme, header_name, username,
                                 token_url, client_id, client_auth, scopes, enabled, use_all, application_id)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.narg(base_url)::text,
        sqlc.arg(private)::boolean, sqlc.arg(scheme)::text, sqlc.narg(header_name)::text, sqlc.narg(username)::text,
        sqlc.narg(token_url)::text, sqlc.narg(client_id)::text, sqlc.narg(client_auth)::text, sqlc.arg(scopes)::text[],
        sqlc.arg(enabled)::boolean, sqlc.arg(use_all)::boolean, sqlc.narg(application_id)::uuid)
RETURNING *;

-- name: GetConnectionByName :one
SELECT * FROM pandokos.connection c WHERE c.name = sqlc.arg(name)::text;

-- name: LockConnectionByName :one
-- Every write of a connection, of its credential and of its access list takes this lock first.
SELECT * FROM pandokos.connection c WHERE c.name = sqlc.arg(name)::text FOR UPDATE;

-- name: ListConnections :many
SELECT c.* FROM pandokos.connection c
  LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true
  LEFT JOIN pandokos.connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version
        AND g.application_version IS NOT DISTINCT FROM a.version
 WHERE (sqlc.arg(status)::text = '' OR sqlc.arg(status)::text = CASE
            WHEN NOT c.enabled THEN 'disabled'
            WHEN c.application_id IS NOT NULL THEN CASE
                WHEN NOT COALESCE(a.enabled, false) THEN 'no_credential'
                WHEN g.refresh_id IS NULL AND NOT (g.access_id IS NOT NULL
                        AND (g.access_expires_at IS NULL OR g.access_expires_at > now())) THEN 'consent_required'
                WHEN g.failure <> '' THEN 'renewal_failing'
                ELSE 'ready' END
            WHEN NOT EXISTS (SELECT 1 FROM pandokos.connection_credential k WHERE k.connection_id = c.id)
                THEN 'no_credential'
            WHEN g.failure <> '' THEN 'renewal_failing'
            ELSE 'ready' END)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN c.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN c.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (c.name, c.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (c.name, c.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN c.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN c.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN c.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN c.name END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateConnection :one
-- The members that do not change keep their value; the database refuses a new destination while a credential
-- is stored. Enabling a connection removes the stop of the platform or of the organization.
UPDATE pandokos.connection
   SET description = sqlc.arg(description)::text,
       base_url    = sqlc.narg(base_url)::text,
       private     = sqlc.arg(private)::boolean,
       scheme      = sqlc.arg(scheme)::text,
       header_name = sqlc.narg(header_name)::text,
       username    = sqlc.narg(username)::text,
       token_url   = sqlc.narg(token_url)::text,
       client_id   = sqlc.narg(client_id)::text,
       client_auth = sqlc.narg(client_auth)::text,
       scopes      = sqlc.arg(scopes)::text[],
       enabled     = sqlc.arg(enabled)::boolean,
       use_all     = sqlc.arg(use_all)::boolean,
       application_id = sqlc.narg(application_id)::uuid,
       stopped_by     = CASE WHEN sqlc.arg(enabled)::boolean THEN NULL ELSE stopped_by END,
       stopped_reason = CASE WHEN sqlc.arg(enabled)::boolean THEN NULL ELSE stopped_reason END,
       stopped_at     = CASE WHEN sqlc.arg(enabled)::boolean THEN NULL ELSE stopped_at END
 WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: DeleteConnection :execrows
DELETE FROM pandokos.connection WHERE id = sqlc.arg(id)::uuid;

-- name: NewConnectionCredentialID :one
SELECT pandokos.uuid_v7()::uuid AS id;

-- name: GetConnectionCredential :one
SELECT k.connection_id, k.key_version, k.fingerprint, k.hint, k.created_at
  FROM pandokos.connection_credential k
 WHERE k.connection_id = sqlc.arg(connection_id)::uuid;

-- name: ListConnectionCredentialsOf :many
SELECT k.connection_id, k.key_version, k.fingerprint, k.hint, k.created_at
  FROM pandokos.connection_credential k
 WHERE k.connection_id = ANY(sqlc.arg(connection_ids)::uuid[]);

-- name: InsertConnectionCredential :one
INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint, hint)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(id)::uuid, sqlc.arg(connection_id)::uuid, sqlc.arg(key_version)::integer,
        sqlc.arg(sealed)::bytea, sqlc.arg(fingerprint)::text, sqlc.arg(hint)::text)
RETURNING connection_id, key_version, fingerprint, hint, created_at;

-- name: DeleteConnectionCredential :one
DELETE FROM pandokos.connection_credential WHERE connection_id = sqlc.arg(connection_id)::uuid
RETURNING connection_id, key_version, fingerprint, hint, created_at;

-- name: ListConnectionAccess :many
SELECT a.service_account_id FROM pandokos.connection_service_account a
 WHERE a.connection_id = sqlc.arg(connection_id)::uuid
 ORDER BY a.service_account_id;

-- name: ListConnectionAccessOf :many
SELECT a.connection_id, a.service_account_id FROM pandokos.connection_service_account a
 WHERE a.connection_id = ANY(sqlc.arg(connection_ids)::uuid[]);

-- name: DeleteConnectionAccess :exec
DELETE FROM pandokos.connection_service_account WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: InsertConnectionAccess :exec
INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id)
SELECT sqlc.arg(tenant_id)::uuid, sqlc.arg(connection_id)::uuid, unnest(sqlc.arg(service_account_ids)::uuid[]);

-- name: EraseTenantConnections :execrows
-- The session's tenant is the filter; credentials and access lists go by their foreign keys.
DELETE FROM pandokos.connection;
