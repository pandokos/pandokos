-- The brokered call of the credential broker: what the gateway role reads of a connection and writes of a call, and
-- the erasure of the records. Every statement runs in a tenant session.

-- name: GetConnectionForCall :one
-- The gateway role, in the session of the caller's tenant: the connection with its sealed credential, if any, what
-- was obtained for it at its current settings, and the database's clock, which decides when a token is renewed.
SELECT c.id, c.name, c.base_url, c.private, c.scheme, c.header_name, c.username, c.enabled, c.use_all,
       c.token_url, c.client_id, c.client_auth, c.scopes, c.settings_version,
       k.id AS credential_id, k.key_version, k.sealed,
       g.settings_version AS grant_settings_version, g.key_version AS grant_key_version, g.access_id, g.access_sealed,
       g.access_obtained_at, g.access_expires_at, g.scope AS grant_scope, g.failure, g.failed_at, g.failures,
       g.retry_at, g.lease_until, now()::timestamptz AS db_now
  FROM pandokos.connection c
  LEFT JOIN pandokos.connection_credential k ON k.connection_id = c.id
  LEFT JOIN pandokos.connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version
 WHERE c.name = sqlc.arg(name)::text;

-- name: ListConnectionAccountsForCall :many
SELECT a.service_account_id FROM pandokos.connection_service_account a
 WHERE a.connection_id = sqlc.arg(connection_id)::uuid ORDER BY a.service_account_id;

-- name: InsertConnectionCall :exec
INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name,
                                      key_id, method)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(request_id)::text, sqlc.arg(connection_id)::uuid,
        sqlc.arg(connection_name)::text, sqlc.arg(actor_id)::text, sqlc.arg(actor_name)::text,
        sqlc.arg(key_id)::text, sqlc.arg(method)::text);

-- name: EraseTenantConnectionCalls :execrows
DELETE FROM pandokos.connection_call c
 WHERE c.id IN (SELECT d.id FROM pandokos.connection_call d ORDER BY d.id LIMIT sqlc.arg(batch)::integer);

-- name: CountConnectionCallsUpTo :one
SELECT count(*) FROM (SELECT 1 FROM pandokos.connection_call LIMIT sqlc.arg(batch)::integer) s;
