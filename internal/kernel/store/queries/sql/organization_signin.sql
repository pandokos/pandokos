-- The sign-in provider of an organization (sprint 13.4, ADR 0096). An organization session unless said otherwise.

-- name: GetOrganizationSigninProvider :one
-- Every column but the sealed secret.
SELECT organization_id, issuer, client_id, client_auth, client_secret_key_version, client_secret_set_at, resealed_at,
       scopes, algorithms, name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled,
       created_at, updated_at
  FROM pandokos.organization_signin_provider
 WHERE organization_id = sqlc.arg(organization)::uuid;

-- name: GetOrganizationSigninProviderSecret :one
-- The administration redeems the code and so reads the sealed secret; the worker seals it again.
SELECT issuer, client_secret, client_secret_key_version, client_secret_set_at
  FROM pandokos.organization_signin_provider
 WHERE organization_id = sqlc.arg(organization)::uuid;

-- name: UpsertOrganizationSigninProvider :one
-- Insert, or update of every column; the sealed secret and its version are written on update only when set_secret is true.
-- With set_secret false a well-formed secret and key version must still be passed (the constraints of the insert run before
-- the conflict is resolved): pass the ones read with GetOrganizationSigninProviderSecret.
INSERT INTO pandokos.organization_signin_provider (organization_id, issuer, client_id, client_auth, client_secret,
       client_secret_key_version, scopes, algorithms, name_claim, email_claim, groups_claim, group_rules,
       auto_provision, display_name, enabled)
VALUES (sqlc.arg(organization)::uuid, sqlc.arg(issuer)::text, sqlc.arg(client_id)::text, sqlc.arg(client_auth)::text,
        sqlc.arg(client_secret)::bytea, sqlc.arg(client_secret_key_version)::integer, sqlc.arg(scopes)::text[],
        sqlc.arg(algorithms)::text[], sqlc.arg(name_claim)::text, sqlc.arg(email_claim)::text, sqlc.arg(groups_claim)::text,
        sqlc.arg(group_rules)::text[], sqlc.arg(auto_provision)::boolean, sqlc.arg(display_name)::text, sqlc.arg(enabled)::boolean)
ON CONFLICT (organization_id) DO UPDATE SET
       issuer = EXCLUDED.issuer, client_id = EXCLUDED.client_id, client_auth = EXCLUDED.client_auth,
       client_secret = CASE WHEN sqlc.arg(set_secret)::boolean THEN EXCLUDED.client_secret ELSE pandokos.organization_signin_provider.client_secret END,
       client_secret_key_version = CASE WHEN sqlc.arg(set_secret)::boolean THEN EXCLUDED.client_secret_key_version ELSE pandokos.organization_signin_provider.client_secret_key_version END,
       scopes = EXCLUDED.scopes, algorithms = EXCLUDED.algorithms, name_claim = EXCLUDED.name_claim,
       email_claim = EXCLUDED.email_claim, groups_claim = EXCLUDED.groups_claim, group_rules = EXCLUDED.group_rules,
       auto_provision = EXCLUDED.auto_provision, display_name = EXCLUDED.display_name, enabled = EXCLUDED.enabled
RETURNING organization_id, issuer, client_id, client_auth, client_secret_key_version, client_secret_set_at, resealed_at,
          scopes, algorithms, name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled,
          created_at, updated_at;

-- name: DeleteOrganizationSigninProvider :one
-- The issuer of the provider that was removed.
DELETE FROM pandokos.organization_signin_provider
 WHERE organization_id = sqlc.arg(organization)::uuid
RETURNING issuer;

-- name: ResealOrganizationSigninProvider :execrows
-- Worker role. The same secret sealed again under another key version, guarded by the time the secret was set: a
-- secret replaced meanwhile is left as it is.
UPDATE pandokos.organization_signin_provider
   SET client_secret = sqlc.arg(client_secret)::bytea, client_secret_key_version = sqlc.arg(client_secret_key_version)::integer,
       resealed_at = now()
 WHERE organization_id = sqlc.arg(organization)::uuid AND client_secret_set_at = sqlc.arg(client_secret_set_at)::timestamptz;

-- name: OrganizationSigninUser :one
-- The user of a sign-in, in the session of the organization; no row for an unknown identity that is not provisioned.
SELECT u.o_user_id::uuid AS user_id, u.o_state::text AS state, u.o_created::boolean AS created, u.o_previous_roles::text[] AS previous_roles
  FROM pandokos.organization_signin_user(sqlc.arg(issuer)::text, sqlc.arg(subject)::text, sqlc.narg(display_name)::text,
                                         sqlc.narg(email)::text, sqlc.narg(roles)::text[], sqlc.arg(provision)::boolean,
                                         sqlc.arg(reconcile)::boolean) u;

-- name: OrganizationSigninAdoptUsers :one
-- The federated users of the platform's provider that are people of the organization; how many were adopted.
SELECT pandokos.organization_signin_adopt_users(sqlc.arg(organization)::uuid)::integer AS adopted;
