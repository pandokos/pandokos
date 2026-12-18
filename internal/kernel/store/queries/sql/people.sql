-- People of an organization (sprint 13.2). The user functions run in an organization session, or in the platform
-- scope for the first administrator of an organization. The sign-in statements run in platform scope, as those
-- of every user.

-- name: CreateOrganizationUser :one
SELECT pandokos.organization_user_create(sqlc.narg(organization_id)::uuid, sqlc.arg(display_name)::text,
                                         sqlc.arg(email)::text, sqlc.arg(roles)::text[])::uuid AS id;

-- name: UpdateOrganizationUser :one
-- Null keeps; the answer is the state the user had.
SELECT pandokos.organization_user_update(sqlc.arg(user_id)::uuid, sqlc.narg(display_name)::text, sqlc.narg(email)::text,
                                         sqlc.narg(state)::text)::text AS previous_state;

-- name: ReleaseOrganizationUser :one
-- Ends the sessions and, with a throttle key, clears the sign-in lock; the answer is the sessions ended.
SELECT pandokos.organization_user_release(sqlc.arg(user_id)::uuid, sqlc.arg(sessions)::boolean,
                                          sqlc.narg(throttle_key)::bytea)::integer AS sessions_ended;

-- name: ListOrganizationUsers :many
-- password_expires_at is the epoch when has_password_expiry is false.
SELECT u.id::uuid AS id, u.display_name::text AS display_name, u.email::text AS email, u.state::text AS state,
       u.state_changed_at::timestamptz AS state_changed_at, u.roles::text[] AS roles, COALESCE(u.username, '')::text AS username,
       COALESCE(u.must_change, false)::boolean AS must_change, (u.password_expires_at IS NOT NULL)::boolean AS has_password_expiry,
       COALESCE(u.password_expires_at::timestamptz, 'epoch'::timestamptz)::timestamptz AS password_expires_at,
       u.split::boolean AS split, u.created_at::timestamptz AS created_at, u.updated_at::timestamptz AS updated_at,
       u.sign_in::text AS sign_in
  FROM pandokos.organization_users(sqlc.narg(user_id)::uuid, sqlc.narg(after_id)::uuid, sqlc.arg(page_size)::integer) u;

-- name: ListOrganizationUserTenants :many
SELECT t::uuid AS tenant_id FROM pandokos.organization_user_tenants(sqlc.arg(user_id)::uuid) t;

-- name: SetOrganizationUserRoles :execrows
UPDATE pandokos.organization_user
   SET roles = sqlc.arg(roles)::text[]
 WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: CreateOrganizationLocalAccount :exec
INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash, must_change, password_expires_at)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(username)::text, sqlc.arg(password_hash)::text,
        sqlc.arg(must_change)::boolean, sqlc.narg(password_expires_at)::timestamptz);

-- name: SetOrganizationLocalAccountPassword :execrows
UPDATE pandokos.organization_local_account
   SET password_hash = sqlc.arg(password_hash)::text, must_change = sqlc.arg(must_change)::boolean,
       password_changed_at = now(), password_expires_at = sqlc.narg(password_expires_at)::timestamptz
 WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: GetOrganizationAccountForSignIn :one
-- Platform scope: the local account of a user of the named organization. The organization is a name that is
-- not deleted; a user of another organization, or of none, is not found.
SELECT a.user_id, a.organization_id, a.username, a.password_hash, a.must_change, a.password_expires_at,
       u.state AS user_state, u.display_name, ou.roles
  FROM pandokos.organization o
  JOIN pandokos.organization_local_account a ON a.organization_id = o.id
  JOIN pandokos.organization_user ou ON ou.organization_id = a.organization_id AND ou.user_id = a.user_id
  JOIN pandokos.app_user u ON u.id = a.user_id
 WHERE o.name = sqlc.arg(organization)::text AND o.state <> 'deleted' AND a.username = sqlc.arg(username)::text;

-- name: GetOrganizationAccountOfUser :one
-- Platform scope: the local account of a user of an organization, by the user; no row for any other user.
SELECT a.user_id, a.organization_id, o.name AS organization_name, a.username, a.password_hash, a.must_change,
       a.password_expires_at, u.state AS user_state, u.display_name, ou.roles
  FROM pandokos.organization_local_account a
  JOIN pandokos.organization o ON o.id = a.organization_id
  JOIN pandokos.organization_user ou ON ou.organization_id = a.organization_id AND ou.user_id = a.user_id
  JOIN pandokos.app_user u ON u.id = a.user_id
 WHERE a.user_id = sqlc.arg(user_id)::uuid;

-- name: UpgradeOrganizationPasswordHash :execrows
-- Rehash with the current parameters; a concurrent change of the password wins.
UPDATE pandokos.organization_local_account SET password_hash = sqlc.arg(new_hash)::text
 WHERE user_id = sqlc.arg(user_id)::uuid AND password_hash = sqlc.arg(old_hash)::text;

-- name: GetUserDirectory :one
-- Platform scope: who manages a user, as a tenant that is asked to add it must know: organization, tenant,
-- platform_local, platform (a user of the identity provider). No row: no such user.
SELECT (CASE WHEN EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = u.id) THEN 'organization'
             WHEN u.tenant_id IS NOT NULL THEN 'tenant'
             WHEN u.sign_in = 'local' THEN 'platform_local'
             ELSE 'platform' END)::text AS directory
  FROM pandokos.app_user u
 WHERE u.id = sqlc.arg(user_id)::uuid;

-- name: LockOrganizationLocalAccount :one
-- Locks the user and its local account in an organization, in this order, and returns the state and the hash as
-- they are now: a sign-in or a change of password that verified a hash earlier checks them again.
SELECT u.state, a.password_hash
  FROM pandokos.app_user u JOIN pandokos.organization_local_account a ON a.user_id = u.id
 WHERE u.id = sqlc.arg(id)::uuid
   FOR UPDATE OF u, a;

-- name: GetOrganizationUserIDByUsername :one
-- Organization scope: the user of the organization that has the username; the policy keeps it to the organization.
SELECT a.user_id::uuid AS user_id
  FROM pandokos.organization_local_account a
 WHERE a.username = sqlc.arg(username)::text;

-- name: OrganizationUsersAmong :many
-- Platform scope: which of the users belong to an organization; a tenant's session cannot read organization_user,
-- and the rows of its members that an organization manages carry no mark of it.
SELECT ou.user_id::text AS user_id
  FROM pandokos.organization_user ou
 WHERE ou.user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: UserOfTenantOrganization :one
-- Platform scope: whether the user is one of the organization that the tenant is linked to.
SELECT EXISTS (SELECT 1 FROM pandokos.organization_user ou
                 JOIN pandokos.organization_tenant l ON l.organization_id = ou.organization_id
                WHERE ou.user_id = sqlc.arg(user_id)::uuid AND l.tenant_id = sqlc.arg(tenant_id)::uuid) AS same;
