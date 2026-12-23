-- What the broker obtains for a connection: the lease of its renewal, the sealed tokens, the record of a failure, a
-- consent that was started and the queue of revocations. Every statement runs in a tenant session, except those
-- that call a function said to need none.

-- name: DeleteStaleGrant :exec
-- The gateway role, before it takes the lease and in the same transaction: a row of other settings, or of another
-- version of the application, holds nothing that is read.
DELETE FROM pandokos.connection_grant g USING pandokos.connection c
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND c.id = g.connection_id
   AND (g.settings_version <> c.settings_version
        OR g.application_version IS DISTINCT FROM
           (SELECT a.version FROM pandokos.tenant_oauth_application(c.application_id) a));

-- name: TakeGrantLease :one
-- No row when another holder has the lease or the backoff is running.
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version,
                                       lease_token, lease_until)
SELECT c.tenant_id, c.id, c.settings_version,
       (SELECT a.version FROM pandokos.tenant_oauth_application(c.application_id) a),
       sqlc.arg(lease)::uuid, now() + sqlc.arg(hold)::interval
  FROM pandokos.connection c WHERE c.id = sqlc.arg(connection_id)::uuid
ON CONFLICT (tenant_id, connection_id) DO UPDATE
   SET lease_token = EXCLUDED.lease_token, lease_until = EXCLUDED.lease_until, updated_at = now()
 WHERE (pandokos.connection_grant.lease_until IS NULL OR pandokos.connection_grant.lease_until <= now())
   AND (pandokos.connection_grant.retry_at IS NULL OR pandokos.connection_grant.retry_at <= now())
RETURNING settings_version, key_version, access_id, failures, application_version, refresh_id, refresh_sealed;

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
-- The fences are the records that were used, the settings version and the version of the application, which must
-- still be the application's, not the lease.
-- A first token used none, and an empty record names nothing: the caller's lease fences it too. The client secret of
-- a client-credentials connection must still be the stored one; the secret of an application is replaced under the
-- same record and keeps the consents. A lifetime that is null is one the provider did not give; a scope or a refresh
-- token that is null keeps the stored one.
UPDATE pandokos.connection_grant g
   SET key_version = sqlc.arg(key_version)::integer, access_id = sqlc.arg(access_id)::uuid,
       access_sealed = sqlc.arg(access_sealed)::bytea,
       access_obtained_at = now(), access_expires_at = now() + sqlc.narg(lifetime)::interval,
       refresh_id = COALESCE(sqlc.narg(refresh_id)::uuid, g.refresh_id),
       refresh_sealed = COALESCE(sqlc.narg(refresh_sealed)::bytea, g.refresh_sealed),
       scope = COALESCE(sqlc.narg(scope)::text, g.scope),
       failure = '', failed_at = NULL, failures = 0, retry_at = NULL, lease_token = NULL, lease_until = NULL,
       updated_at = now()
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid
   AND g.settings_version = sqlc.arg(settings_version)::integer
   AND g.application_version IS NOT DISTINCT FROM sqlc.narg(application_version)::integer
   AND g.application_version IS NOT DISTINCT FROM
       (SELECT a.version
         FROM pandokos.connection c, pandokos.tenant_oauth_application(c.application_id) a
        WHERE c.id = g.connection_id)
   AND g.access_id IS NOT DISTINCT FROM sqlc.narg(used_access_id)::uuid
   AND g.refresh_id IS NOT DISTINCT FROM sqlc.narg(used_refresh_id)::uuid
   AND (sqlc.narg(used_access_id)::uuid IS NOT NULL OR sqlc.narg(used_refresh_id)::uuid IS NOT NULL
        OR g.lease_token = sqlc.arg(lease)::uuid)
   AND (g.application_version IS NOT NULL OR EXISTS (SELECT 1 FROM pandokos.connection_credential k
         WHERE k.connection_id = g.connection_id AND k.id = sqlc.narg(credential_id)::uuid));

-- name: FailGrant :execrows
-- Only for the holder of the lease, at the version of the application, and while the client secret that was used is
-- the stored one (its record, or for an application its serial): a failure of a secret that was replaced says nothing
-- of its successor.
UPDATE pandokos.connection_grant g
   SET failure = sqlc.arg(failure)::text, failed_at = now(), failures = failures + 1,
       retry_at = now() + sqlc.arg(backoff)::interval, lease_token = NULL, lease_until = NULL, updated_at = now()
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND g.lease_token = sqlc.arg(lease)::uuid
   AND g.application_version IS NOT DISTINCT FROM sqlc.narg(application_version)::integer
   AND g.application_version IS NOT DISTINCT FROM
       (SELECT a.version
         FROM pandokos.connection c, pandokos.tenant_oauth_application(c.application_id) a
        WHERE c.id = g.connection_id)
   AND sqlc.narg(secret_version)::integer IS NOT DISTINCT FROM
       (SELECT a.secret_version
         FROM pandokos.connection c, pandokos.tenant_oauth_application(c.application_id) a
        WHERE c.id = g.connection_id)
   AND (g.application_version IS NOT NULL OR EXISTS (SELECT 1 FROM pandokos.connection_credential k
         WHERE k.connection_id = g.connection_id AND k.id = sqlc.narg(credential_id)::uuid));

-- name: DropGrantTokens :execrows
-- The provider ended the consent that the refresh token stood for: nothing of it is kept. A grant that a change of
-- the application voided meanwhile is left: it says nothing of a consent.
UPDATE pandokos.connection_grant g
   SET failure = 'invalid_grant', failed_at = now(), key_version = NULL, access_id = NULL, access_sealed = NULL,
       access_obtained_at = NULL, access_expires_at = NULL, refresh_id = NULL, refresh_sealed = NULL,
       retry_at = NULL, lease_token = NULL, lease_until = NULL, updated_at = now()
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND g.refresh_id = sqlc.arg(refresh_id)::uuid
   AND g.application_version IS NOT DISTINCT FROM
       (SELECT a.version
         FROM pandokos.connection c, pandokos.tenant_oauth_application(c.application_id) a
        WHERE c.id = g.connection_id);

-- name: ExpireGrant :execrows
-- An access token that ended and has no refresh token.
UPDATE pandokos.connection_grant
   SET failure = 'expired', failed_at = now(), key_version = NULL, access_id = NULL, access_sealed = NULL,
       access_obtained_at = NULL, access_expires_at = NULL, updated_at = now()
 WHERE connection_id = sqlc.arg(connection_id)::uuid AND access_id = sqlc.arg(access_id)::uuid
   AND refresh_id IS NULL;

-- name: GetGrantConsent :one
-- The gateway role, before it stores the tokens of an exchange: a grant that was revoked, or one that another
-- consent wrote since the started consent was taken, is not replaced by the older answer. No row without a grant.
SELECT consented_at FROM pandokos.connection_grant WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: StoreConsentGrant :execrows
-- The tokens of a completed consent replace the grant and any lease on it, where the connection is still at the
-- version the consent was started at and is not stopped from outside the tenant.
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version,
                                       access_id, access_sealed, access_obtained_at, access_expires_at,
                                       refresh_id, refresh_sealed, scope, consented_at)
SELECT c.tenant_id, c.id, c.settings_version, sqlc.arg(application_version)::integer, sqlc.arg(key_version)::integer,
       sqlc.arg(access_id)::uuid, sqlc.arg(access_sealed)::bytea, now(), now() + sqlc.narg(lifetime)::interval,
       sqlc.narg(refresh_id)::uuid, sqlc.narg(refresh_sealed)::bytea, sqlc.arg(scope)::text, now()
  FROM pandokos.connection c
 WHERE c.id = sqlc.arg(connection_id)::uuid AND c.settings_version = sqlc.arg(settings_version)::integer
   AND c.stopped_by IS NULL
ON CONFLICT (tenant_id, connection_id) DO UPDATE
   SET settings_version = EXCLUDED.settings_version, application_version = EXCLUDED.application_version,
       key_version = EXCLUDED.key_version, access_id = EXCLUDED.access_id, access_sealed = EXCLUDED.access_sealed,
       access_obtained_at = EXCLUDED.access_obtained_at, access_expires_at = EXCLUDED.access_expires_at,
       refresh_id = EXCLUDED.refresh_id, refresh_sealed = EXCLUDED.refresh_sealed, scope = EXCLUDED.scope,
       consented_at = EXCLUDED.consented_at, failure = '', failed_at = NULL, failures = 0, retry_at = NULL,
       lease_token = NULL, lease_until = NULL, updated_at = now();

-- name: IsConnectionStopped :one
-- The gateway role, after it stored the tokens of a consent: a stop that committed while the statement that stores
-- them waited for the connection's row is seen by this one.
SELECT (stopped_by IS NOT NULL)::boolean AS stopped FROM pandokos.connection WHERE id = sqlc.arg(connection_id)::uuid;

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

-- name: DiscardConnectionGrant :one
-- The administration, in a tenant where nothing is told to the service: the row as it was deleted says whether it held
-- a token. No row means that there was no grant.
DELETE FROM pandokos.connection_grant WHERE connection_id = sqlc.arg(connection_id)::uuid
RETURNING (access_id IS NOT NULL OR refresh_id IS NOT NULL)::boolean AS held_token;

-- name: ClearGrantFailure :execrows
-- The administration, when the client secret is written.
UPDATE pandokos.connection_grant
   SET failure = '', failed_at = NULL, failures = 0, retry_at = NULL
 WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: GetConnectionGrantView :one
-- What the administration shows of a grant: none of the sealed columns, at the settings of the connection and the
-- version of its application.
SELECT g.access_id, g.access_obtained_at, g.access_expires_at, g.scope, g.failure, g.failed_at, g.retry_at,
       g.refresh_id, g.consented_at, now()::timestamptz AS db_now
  FROM pandokos.connection_grant g
  JOIN pandokos.connection c ON c.id = g.connection_id AND c.settings_version = g.settings_version
  LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND g.application_version IS NOT DISTINCT FROM a.version;

-- name: ListConnectionGrantViewsOf :many
SELECT g.connection_id, g.access_id, g.access_obtained_at, g.access_expires_at, g.scope, g.failure, g.failed_at,
       g.retry_at, g.refresh_id, g.consented_at, now()::timestamptz AS db_now
  FROM pandokos.connection_grant g
  JOIN pandokos.connection c ON c.id = g.connection_id AND c.settings_version = g.settings_version
  LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true
 WHERE g.connection_id = ANY(sqlc.arg(connection_ids)::uuid[]) AND g.application_version IS NOT DISTINCT FROM a.version;

-- name: InsertConnectionConsent :one
-- The administration, when a consent starts; the earlier one of the connection is deleted first. The end of its life
-- is on the clock it is read with.
INSERT INTO pandokos.connection_consent (tenant_id, connection_id, id, settings_version, application_version,
                                         state_hash, key_version, verifier_sealed, redirect_uri, return_url, expires_at)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(connection_id)::uuid, sqlc.arg(id)::uuid,
        sqlc.arg(settings_version)::integer, sqlc.arg(application_version)::integer, sqlc.arg(state_hash)::bytea,
        sqlc.arg(key_version)::integer, sqlc.arg(verifier_sealed)::bytea, sqlc.arg(redirect_uri)::text,
        sqlc.arg(return_url)::text, now() + sqlc.arg(lifetime)::interval)
RETURNING expires_at;

-- name: DeleteConnectionConsent :execrows
DELETE FROM pandokos.connection_consent WHERE connection_id = sqlc.arg(connection_id)::uuid;

-- name: TakeConnectionConsent :one
-- The gateway role, in the session of the tenant that the state names: the started consent with this hash of the
-- state is deleted by the statement that finds it, through the unique index of the hash. The grant of the connection
-- is read by the same statement: what revokes it from here on is seen when the tokens are stored.
WITH gone AS (
    DELETE FROM pandokos.connection_consent WHERE state_hash = sqlc.arg(state_hash)::bytea
    RETURNING tenant_id, connection_id, id, settings_version, application_version, key_version, verifier_sealed,
              redirect_uri, return_url, expires_at)
SELECT o.connection_id, o.id, o.settings_version, o.application_version, o.key_version, o.verifier_sealed,
       o.redirect_uri, o.return_url, (o.expires_at <= now())::boolean AS expired,
       (g.connection_id IS NOT NULL)::boolean AS granted, g.consented_at
  FROM gone o
  LEFT JOIN pandokos.connection_grant g ON g.tenant_id = o.tenant_id AND g.connection_id = o.connection_id;

-- name: RecordConnectionConsent :exec
SELECT pandokos.connection_consent_record(sqlc.arg(connection_id)::uuid, sqlc.arg(request_id)::text,
                                          sqlc.arg(outcome)::text, sqlc.arg(renewable)::boolean,
                                          sqlc.arg(scope)::text);

-- name: DeleteApplicationRevocations :execrows
-- A late revocation must not end a consent given again through the same application.
DELETE FROM pandokos.connection_revocation WHERE application_id = sqlc.arg(application_id)::uuid;

-- name: RevokeConnectionGrant :one
-- The administration: empty when there was neither a grant nor a started consent.
SELECT COALESCE(pandokos.connection_grant_revoke(sqlc.arg(connection_id)::uuid), '')::text AS service_revocation;

-- name: TakeConnectionRevocation :one
-- The gateway role, without a session: one due row, leased.
SELECT t.tenant_id::uuid AS tenant_id, t.id::uuid AS id, t.lease_until::timestamptz AS lease_until
  FROM pandokos.connection_revocation_take() t;

-- name: GetConnectionRevocation :one
SELECT * FROM pandokos.connection_revocation WHERE id = sqlc.arg(id)::uuid;

-- name: HoldConnectionRevocation :one
-- Before a row is finished without another attempt: it is still the one this sender took.
SELECT id FROM pandokos.connection_revocation
 WHERE id = sqlc.arg(id)::uuid AND lease_until = sqlc.arg(lease_until)::timestamptz
   FOR UPDATE;

-- name: RetryConnectionRevocation :execrows
-- One more attempt was made, by the sender that holds the lease it took: one that stalled past it counts nothing for
-- the sender that replaced it. The next is due no sooner than wait from now, and no sooner than since_queued after
-- the revocation was queued.
UPDATE pandokos.connection_revocation
   SET attempts = attempts + 1,
       next_at = GREATEST(now() + sqlc.arg(wait)::interval, created_at + sqlc.arg(since_queued)::interval),
       lease_until = NULL
 WHERE id = sqlc.arg(id)::uuid AND lease_until = sqlc.arg(lease_until)::timestamptz;

-- name: FinishConnectionRevocation :exec
SELECT pandokos.connection_revocation_finish(sqlc.arg(id)::uuid, sqlc.arg(request_id)::text, sqlc.arg(outcome)::text);

-- name: EraseTenantConnectionRevocations :execrows
-- The worker, in the erasure of a tenant: the session's tenant is the filter; nothing is sent.
DELETE FROM pandokos.connection_revocation;

-- name: ConnectionHygiene :one
-- The worker, without a session.
SELECT t.revocations::bigint AS revocations, t.grants::bigint AS grants FROM pandokos.connection_hygiene() t;
