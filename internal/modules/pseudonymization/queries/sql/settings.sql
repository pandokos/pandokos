-- Statements of the settings of a tenant: the defaults of its scopes, the retention, the count of its scopes and the
-- version of the key that made the fingerprints of erased names.

-- name: GetSettings :one
SELECT s.default_restore, s.default_similar_words, s.unused_retention_days, s.scopes, s.name_key_version,
       s.language, s.country
  FROM pandokos.pseudonymization_settings s;

-- name: GetRetention :one
-- What the worker reads: it has no right on the other columns.
SELECT s.unused_retention_days FROM pandokos.pseudonymization_settings s;

-- name: LockSettings :one
-- Creates the row when the tenant has none and locks it until the transaction ends.
INSERT INTO pandokos.pseudonymization_settings AS s (tenant_id)
VALUES (sqlc.arg(tenant_id))
    ON CONFLICT (tenant_id) DO UPDATE SET updated_at = s.updated_at
RETURNING s.default_restore, s.default_similar_words, s.unused_retention_days, s.scopes, s.name_key_version,
          s.language, s.country;

-- name: CountScope :execrows
-- No row is changed when the tenant holds its maximum number of scopes.
UPDATE pandokos.pseudonymization_settings SET scopes = scopes + 1 WHERE scopes < sqlc.arg(maximum)::integer;

-- name: UncountScope :exec
UPDATE pandokos.pseudonymization_settings SET scopes = greatest(scopes - 1, 0);

-- name: SetNameKeyVersion :exec
UPDATE pandokos.pseudonymization_settings SET name_key_version = sqlc.arg(name_key_version)::integer, updated_at = now();

-- name: UpdateSettings :exec
UPDATE pandokos.pseudonymization_settings
   SET default_restore = sqlc.arg(default_restore)::text,
       default_similar_words = sqlc.arg(default_similar_words)::boolean,
       unused_retention_days = sqlc.narg(unused_retention_days)::integer,
       language = sqlc.narg(language)::text,
       country = sqlc.narg(country)::text,
       updated_at = now();

-- name: SetLockTimeout :exec
-- The wait for a row lock of the transaction: two seconds.
SELECT set_config('lock_timeout', '2s', true);
