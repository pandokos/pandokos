-- The brokered call of the credential broker: what the gateway role reads of a connection and writes of a call, and
-- the erasure of the records. Every statement runs in a tenant session.

-- name: GetConnectionForCall :one
-- The gateway role, in the session of the caller's tenant: the connection with its sealed credential or its
-- application, if any, what was obtained for it at their current versions, and the database's clock, which decides
-- when a token is renewed. A connection of an application has the base address of the application.
SELECT c.id, c.name, COALESCE(c.base_url, a.base_url, '')::text AS base_url, c.private, c.scheme, c.header_name, c.username, c.enabled, c.use_all,
       c.token_url, c.client_id, c.client_auth, c.scopes, c.settings_version,
       k.id AS credential_id, k.key_version, k.sealed,
       g.settings_version AS grant_settings_version, g.key_version AS grant_key_version, g.access_id, g.access_sealed,
       g.access_obtained_at, g.access_expires_at, g.scope AS grant_scope, g.failure, g.failed_at, g.failures,
       g.retry_at, g.lease_until, g.refresh_id, g.refresh_sealed, now()::timestamptz AS db_now,
       COALESCE(a.id::text, '')::text AS application_id, COALESCE(a.name, '')::text AS application_name,
       COALESCE(a.enabled, false)::boolean AS application_enabled,
       COALESCE(a.version, 0)::integer AS application_version,
       COALESCE(a.secret_version, 0)::integer AS application_secret_version,
       COALESCE(a.token_url, '')::text AS application_token_url,
       COALESCE(a.client_id, '')::text AS application_client_id,
       COALESCE(a.client_auth, '')::text AS application_client_auth,
       COALESCE(a.client_refused, false)::boolean AS application_client_refused,
       COALESCE(CASE WHEN a.id IS NOT NULL THEN pandokos.tenant_organization_id() END::text, '')::text AS application_organization_id
  FROM pandokos.connection c
  LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true
  LEFT JOIN pandokos.connection_credential k ON k.connection_id = c.id
  LEFT JOIN pandokos.connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version
   AND g.application_version IS NOT DISTINCT FROM a.version
 WHERE c.name = sqlc.arg(name)::text;

-- name: GetConnectionForConsent :one
-- The gateway role, at the return of a consent: the same read, of the connection at the version the consent was
-- started at.
SELECT c.id, c.name, COALESCE(c.base_url, a.base_url, '')::text AS base_url, c.private, c.scheme, c.header_name, c.username, c.enabled, c.use_all,
       c.token_url, c.client_id, c.client_auth, c.scopes, c.settings_version,
       k.id AS credential_id, k.key_version, k.sealed,
       g.settings_version AS grant_settings_version, g.key_version AS grant_key_version, g.access_id, g.access_sealed,
       g.access_obtained_at, g.access_expires_at, g.scope AS grant_scope, g.failure, g.failed_at, g.failures,
       g.retry_at, g.lease_until, g.refresh_id, g.refresh_sealed, now()::timestamptz AS db_now,
       COALESCE(a.id::text, '')::text AS application_id, COALESCE(a.name, '')::text AS application_name,
       COALESCE(a.enabled, false)::boolean AS application_enabled,
       COALESCE(a.version, 0)::integer AS application_version,
       COALESCE(a.secret_version, 0)::integer AS application_secret_version,
       COALESCE(a.token_url, '')::text AS application_token_url,
       COALESCE(a.client_id, '')::text AS application_client_id,
       COALESCE(a.client_auth, '')::text AS application_client_auth,
       COALESCE(a.client_refused, false)::boolean AS application_client_refused,
       COALESCE(CASE WHEN a.id IS NOT NULL THEN pandokos.tenant_organization_id() END::text, '')::text AS application_organization_id
  FROM pandokos.connection c
  LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true
  LEFT JOIN pandokos.connection_credential k ON k.connection_id = c.id
  LEFT JOIN pandokos.connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version
   AND g.application_version IS NOT DISTINCT FROM a.version
 WHERE c.id = sqlc.arg(connection_id)::uuid AND c.settings_version = sqlc.arg(settings_version)::integer;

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
