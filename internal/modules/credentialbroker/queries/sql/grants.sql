-- What the broker obtains for a client-credentials connection: the lease of its renewal, the sealed access token
-- and the record of a failure. Every statement runs in a tenant session.

-- name: DeleteStaleGrant :exec
-- The gateway role, before it takes the lease and in the same transaction: a row of other settings holds nothing
-- that is read.
DELETE FROM pandokos.connection_grant g USING pandokos.connection c
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND c.id = g.connection_id
   AND g.settings_version <> c.settings_version;

-- name: TakeGrantLease :one
-- No row when another holder has the lease or the backoff is running.
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
SELECT c.tenant_id, c.id, c.settings_version, sqlc.arg(lease)::uuid, now() + sqlc.arg(hold)::interval
  FROM pandokos.connection c WHERE c.id = sqlc.arg(connection_id)::uuid
ON CONFLICT (tenant_id, connection_id) DO UPDATE
   SET lease_token = EXCLUDED.lease_token, lease_until = EXCLUDED.lease_until, updated_at = now()
 WHERE (pandokos.connection_grant.lease_until IS NULL OR pandokos.connection_grant.lease_until <= now())
   AND (pandokos.connection_grant.retry_at IS NULL OR pandokos.connection_grant.retry_at <= now())
RETURNING settings_version, key_version, access_id, failures;

-- name: LockGrant :exec
-- The gateway role, before it stores a result and in the same transaction: a write or a revocation of the client
-- secret that is under way ends first, so the statement that follows reads the secret that is stored then.
SELECT 1 FROM pandokos.connection_grant WHERE connection_id = sqlc.arg(connection_id)::uuid FOR UPDATE;

-- name: ReleaseGrantLease :exec
-- A holder that ends with nothing to store or record gives the lease back.
UPDATE pandokos.connection_grant
   SET lease_token = NULL, lease_until = NULL, updated_at = now()
 WHERE connection_id = sqlc.arg(connection_id)::uuid AND lease_token = sqlc.arg(lease)::uuid;

-- name: SettleGrant :execrows
-- The fence is the access record that was used and the settings version, not the lease. A first token used none,
-- and an empty record names nothing: the caller's lease fences it too. The client secret that was used must still
-- be the stored one. A lifetime that is null is one the provider did not give; a scope that is null keeps the stored
-- one.
UPDATE pandokos.connection_grant g
   SET key_version = sqlc.arg(key_version)::integer, access_id = sqlc.arg(access_id)::uuid,
       access_sealed = sqlc.arg(access_sealed)::bytea,
       access_obtained_at = now(), access_expires_at = now() + sqlc.narg(lifetime)::interval,
       scope = COALESCE(sqlc.narg(scope)::text, g.scope),
       failure = '', failed_at = NULL, failures = 0, retry_at = NULL, lease_token = NULL, lease_until = NULL,
       updated_at = now()
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid
   AND g.settings_version = sqlc.arg(settings_version)::integer
   AND g.access_id IS NOT DISTINCT FROM sqlc.narg(used_access_id)::uuid
   AND (sqlc.narg(used_access_id)::uuid IS NOT NULL OR g.lease_token = sqlc.arg(lease)::uuid)
   AND EXISTS (SELECT 1 FROM pandokos.connection_credential k
                WHERE k.connection_id = g.connection_id AND k.id = sqlc.arg(credential_id)::uuid);

-- name: FailGrant :execrows
-- Only for the holder of the lease, and while the client secret that was used is the stored one: a failure of a
-- secret that was replaced says nothing of its successor.
UPDATE pandokos.connection_grant g
   SET failure = sqlc.arg(failure)::text, failed_at = now(), failures = failures + 1,
       retry_at = now() + sqlc.arg(backoff)::interval, lease_token = NULL, lease_until = NULL, updated_at = now()
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND g.lease_token = sqlc.arg(lease)::uuid
   AND EXISTS (SELECT 1 FROM pandokos.connection_credential k
                WHERE k.connection_id = g.connection_id AND k.id = sqlc.arg(credential_id)::uuid);

-- name: RefuseGrantToken :execrows
-- The API refused the token: it is renewed at the next call, unless it was obtained less than a minute ago or
-- another one is already stored.
UPDATE pandokos.connection_grant
   SET access_expires_at = now(), updated_at = now()
 WHERE connection_id = sqlc.arg(connection_id)::uuid AND access_id = sqlc.arg(access_id)::uuid
   AND access_obtained_at <= now() - interval '60 seconds';

-- name: IsCurrentGrantToken :one
-- Whether the access token presented is still the stored one and not marked.
SELECT EXISTS (SELECT 1 FROM pandokos.connection_grant
                WHERE connection_id = sqlc.arg(connection_id)::uuid AND access_id = sqlc.arg(access_id)::uuid
                  AND (access_expires_at IS NULL OR access_expires_at > now()))::boolean AS is_current;

-- name: DeleteConnectionGrant :execrows
-- The administration, when the client secret is revoked.
DELETE FROM pandokos.connection_grant WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: ClearGrantFailure :execrows
-- The administration, when the client secret is written.
UPDATE pandokos.connection_grant
   SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL
 WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: GetConnectionGrantView :one
-- What the administration shows of a grant: none of the sealed columns, at the settings of the connection.
SELECT g.access_id, g.access_obtained_at, g.access_expires_at, g.scope, g.failure, g.failed_at, g.retry_at,
       now()::timestamptz AS db_now
  FROM pandokos.connection_grant g
  JOIN pandokos.connection c ON c.id = g.connection_id AND c.settings_version = g.settings_version
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid;

-- name: ListConnectionGrantViewsOf :many
SELECT g.connection_id, g.access_id, g.access_obtained_at, g.access_expires_at, g.scope, g.failure, g.failed_at,
       g.retry_at
  FROM pandokos.connection_grant g
  JOIN pandokos.connection c ON c.id = g.connection_id AND c.settings_version = g.settings_version
 WHERE g.connection_id = ANY(sqlc.arg(connection_ids)::uuid[]);
