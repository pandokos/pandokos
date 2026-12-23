-- The OAuth applications of an organization. The statements of the table run in an organization session; a tenant
-- session reads through the functions, which answer for the organization of its tenant only.

-- name: ListOrganizationOAuthApplications :many
SELECT * FROM pandokos.organization_oauth_application ORDER BY name;

-- name: GetOrganizationOAuthApplication :one
SELECT * FROM pandokos.organization_oauth_application WHERE name = sqlc.arg(name)::text;

-- name: LockOrganizationOAuthApplication :one
SELECT * FROM pandokos.organization_oauth_application WHERE name = sqlc.arg(name)::text FOR UPDATE;

-- name: InsertOrganizationOAuthApplication :one
INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, description, base_url,
        authorization_url, token_url, revocation_url, client_id, client_auth, scopes, authorization_params, enabled)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(id)::uuid, sqlc.arg(name)::text, sqlc.arg(description)::text,
        sqlc.arg(base_url)::text, sqlc.arg(authorization_url)::text, sqlc.arg(token_url)::text,
        sqlc.narg(revocation_url)::text, sqlc.arg(client_id)::text, sqlc.arg(client_auth)::text,
        sqlc.arg(scopes)::text[], sqlc.arg(authorization_params)::jsonb, sqlc.arg(enabled)::boolean)
RETURNING *;

-- name: UpdateOrganizationOAuthApplication :one
UPDATE pandokos.organization_oauth_application
   SET description = sqlc.arg(description)::text, base_url = sqlc.arg(base_url)::text,
       authorization_url = sqlc.arg(authorization_url)::text, token_url = sqlc.arg(token_url)::text,
       revocation_url = sqlc.narg(revocation_url)::text, client_id = sqlc.arg(client_id)::text,
       client_auth = sqlc.arg(client_auth)::text, scopes = sqlc.arg(scopes)::text[],
       authorization_params = sqlc.arg(authorization_params)::jsonb, enabled = sqlc.arg(enabled)::boolean,
       secret_version = secret_version + sqlc.arg(secret_written)::boolean::integer
 WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: ListTenantOAuthApplications :many
SELECT t.id::uuid AS id, t.name::text AS name, t.description::text AS description, t.base_url::text AS base_url,
       t.scopes::text[] AS scopes, t.enabled::boolean AS enabled
  FROM pandokos.tenant_oauth_applications() t;

-- name: GetTenantOAuthApplication :one
SELECT t.id::uuid AS id, t.name::text AS name, t.enabled::boolean AS enabled, t.version::integer AS version,
       t.secret_version::integer AS secret_version, t.base_url::text AS base_url, t.authorization_url::text AS authorization_url, t.token_url::text AS token_url,
       COALESCE(t.revocation_url, '')::text AS revocation_url, t.client_id::text AS client_id, t.client_auth::text AS client_auth,
       t.scopes::text[] AS scopes, t.authorization_params::jsonb AS authorization_params,
       t.client_refused::boolean AS client_refused
  FROM pandokos.tenant_oauth_application(sqlc.arg(id)::uuid) t;

-- name: SetOAuthApplicationClient :exec
-- The gateway role: marks or clears an application whose client the provider refuses.
SELECT pandokos.oauth_application_client(sqlc.arg(id)::uuid, sqlc.arg(refused)::boolean,
                                        sqlc.arg(secret_version)::integer);
