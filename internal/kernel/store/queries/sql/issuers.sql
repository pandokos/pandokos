-- Platform-level token issuers. GetPlatformIssuerForAuth and RecordTokenAuthFailure run without a tenant session
-- (db.Unscoped): nothing is known of the token yet. The administration statements run in platform scope.

-- name: GetPlatformIssuerForAuth :one
SELECT i.id, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim, i.required_claims, i.enabled,
       i.require_certificate_binding, i.client_certificate_authorities
  FROM pandokos.platform_issuer i
 WHERE i.id = sqlc.arg(id)::uuid;

-- name: RecordTokenAuthFailure :exec
SELECT pandokos.record_token_auth_failure(sqlc.arg(scope)::text, sqlc.arg(issuer_id)::uuid, sqlc.arg(reason)::text,
                                          sqlc.arg(subject)::text, sqlc.arg(request_id)::text);

-- Platform-level registrations. Platform session.

-- name: CreatePlatformIssuer :one
WITH i AS (
    INSERT INTO pandokos.platform_issuer (name, description, issuer, audience, jwks_uri, algorithms, subject_claim,
                                          required_claims, enabled,
                                          require_certificate_binding, client_certificate_authorities)
    VALUES (sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(issuer)::text, sqlc.arg(audience)::text,
            sqlc.arg(jwks_uri)::text, sqlc.arg(algorithms)::text[], sqlc.arg(subject_claim)::text,
            sqlc.arg(required_claims)::jsonb, sqlc.arg(enabled)::boolean,
            sqlc.arg(require_certificate_binding)::boolean, sqlc.arg(client_certificate_authorities)::text)
    RETURNING id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim,
              required_claims, enabled, require_certificate_binding, client_certificate_authorities,
              created_at, updated_at
)
SELECT i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.created_at, i.updated_at
  FROM i;

-- name: GetPlatformIssuer :one
SELECT i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.created_at, i.updated_at
  FROM pandokos.platform_issuer i
 WHERE i.id = sqlc.arg(id)::uuid;

-- name: LockPlatformIssuer :one
SELECT i.id
  FROM pandokos.platform_issuer i
 WHERE i.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListPlatformIssuers :many
SELECT i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.created_at, i.updated_at
  FROM pandokos.platform_issuer i
 WHERE (sqlc.arg(name)::text = '' OR i.name = sqlc.arg(name)::text)
   AND (sqlc.arg(enabled)::text = '' OR i.enabled = (sqlc.arg(enabled)::text = 'true'))
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN i.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN i.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (i.name, i.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (i.name, i.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN i.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN i.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN i.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN i.name END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN i.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN i.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdatePlatformIssuer :one
WITH i AS (
    UPDATE pandokos.platform_issuer
       SET name            = COALESCE(sqlc.narg(name)::text, name),
           description     = COALESCE(sqlc.narg(description)::text, description),
           issuer          = COALESCE(sqlc.narg(issuer)::text, issuer),
           audience        = COALESCE(sqlc.narg(audience)::text, audience),
           jwks_uri        = COALESCE(sqlc.narg(jwks_uri)::text, jwks_uri),
           algorithms      = COALESCE(sqlc.narg(algorithms)::text[], algorithms),
           subject_claim   = COALESCE(sqlc.narg(subject_claim)::text, subject_claim),
           required_claims = COALESCE(sqlc.narg(required_claims)::text::jsonb, required_claims),
           enabled         = COALESCE(sqlc.narg(enabled)::boolean, enabled),
           require_certificate_binding    = COALESCE(sqlc.narg(require_certificate_binding)::boolean, require_certificate_binding),
           client_certificate_authorities = COALESCE(sqlc.narg(client_certificate_authorities)::text, client_certificate_authorities)
     WHERE id = sqlc.arg(id)::uuid
    RETURNING id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim,
              required_claims, enabled, require_certificate_binding, client_certificate_authorities,
              created_at, updated_at
)
SELECT i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.created_at, i.updated_at
  FROM i;

-- name: DeletePlatformIssuer :one
WITH i AS (
    DELETE FROM pandokos.platform_issuer
     WHERE id = sqlc.arg(id)::uuid
    RETURNING id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim,
              required_claims, enabled, require_certificate_binding, client_certificate_authorities,
              created_at, updated_at
)
SELECT i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.created_at, i.updated_at
  FROM i;

-- name: ListIssuerAuthorityBundles :many
-- The worker, in platform scope: the certificate authorities of each enabled issuer that has any, with its scope and
-- without its name.
SELECT b.scope::text AS scope, b.bundle::text AS bundle FROM pandokos.issuer_authority_bundles() b;
