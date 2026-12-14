-- Identity by level (sprint 13.2): service accounts of the platform and of an organization, organization
-- issuers, the mapping of one identity onto one account, and the conversion of what v0.4 holds.
--
-- Where each statement runs. ResolveIssuers, GetOrganizationIssuerRegistration, LookupIdentity and
-- RecordOrganizationTokenFailure run without a scope (db.Unscoped): nothing is known of the token yet.
-- GetIdentityPrincipal runs in the session of the tenant that LookupIdentity returned,
-- GetOrganizationAccountPrincipal in the organization session, GetPlatformAccountPrincipal and
-- GetPlatformKeyAccount in platform scope. The statements of the platform's entities run in platform scope,
-- those of the organization's in an organization session (the platform inserts the first administrator's
-- account), the tenant's mappings in a tenant session. The tenant statements do not name the tenant in a WHERE
-- clause on purpose: the policy does (TEN-04).

-- Platform service accounts. Platform scope.

-- name: CreatePlatformServiceAccount :one
INSERT INTO pandokos.platform_service_account (name, description, roles)
VALUES (sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(roles)::text[])
RETURNING id, name, description, roles, state, created_at, updated_at;

-- name: GetPlatformServiceAccount :one
SELECT a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.platform_service_account a
 WHERE a.id = sqlc.arg(id)::uuid;

-- name: GetPlatformServiceAccountByName :one
SELECT a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.platform_service_account a
 WHERE a.name = sqlc.arg(name)::text;

-- name: LockPlatformServiceAccount :one
SELECT a.id, a.state
  FROM pandokos.platform_service_account a
 WHERE a.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListPlatformServiceAccounts :many
SELECT a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.platform_service_account a
 WHERE (sqlc.arg(state)::text = '' OR a.state = sqlc.arg(state)::text)
   AND (sqlc.arg(name)::text = '' OR a.name = sqlc.arg(name)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN a.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN a.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (a.name, a.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (a.name, a.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN a.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN a.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN a.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN a.name END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN a.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN a.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdatePlatformServiceAccount :execrows
UPDATE pandokos.platform_service_account
   SET description = CASE WHEN sqlc.arg(set_description)::boolean THEN sqlc.arg(description)::text ELSE description END,
       roles       = CASE WHEN sqlc.arg(set_roles)::boolean THEN sqlc.arg(roles)::text[] ELSE roles END
 WHERE id = sqlc.arg(id)::uuid;

-- name: SetPlatformServiceAccountState :execrows
UPDATE pandokos.platform_service_account
   SET state = sqlc.arg(state)::text
 WHERE id = sqlc.arg(id)::uuid;

-- name: CountPlatformServiceAccountKeys :one
SELECT count(*)::bigint AS keys
  FROM pandokos.platform_key_account l
 WHERE l.service_account_id = sqlc.arg(service_account_id)::uuid;

-- name: CreatePlatformKeyAccount :exec
-- The account a platform key belongs to; the trigger sets the role of the key from the account's roles.
INSERT INTO pandokos.platform_key_account (key_id, service_account_id)
VALUES (sqlc.arg(key_id)::uuid, sqlc.arg(service_account_id)::uuid);

-- name: GetPlatformKeyAccount :one
-- The account of a platform key (by its key ID), read after the key itself: the roles are the account's.
SELECT k.id AS key_row_id, a.id AS service_account_id, a.name AS service_account_name, a.roles, a.state AS service_account_state
  FROM pandokos.platform_key k
  JOIN pandokos.platform_key_account l ON l.key_id = k.id
  JOIN pandokos.platform_service_account a ON a.id = l.service_account_id
 WHERE k.key_id = sqlc.arg(key_id)::text;

-- name: GetPlatformAccountPrincipal :one
-- The account a token of a platform issuer is, through its platform mapping.
SELECT m.id AS mapping_id, a.id AS service_account_id, a.name AS service_account_name, a.roles,
       a.state AS service_account_state
  FROM pandokos.platform_subject_mapping m
  JOIN pandokos.platform_service_account a ON a.id = m.service_account_id
  JOIN pandokos.platform_issuer i ON i.id = m.issuer_id AND i.enabled
 WHERE m.issuer_id = sqlc.arg(issuer_id)::uuid AND m.subject = sqlc.arg(subject)::text;

-- name: AdoptPlatformKeys :one
-- Platform scope: every platform key without an account gets one; the number of keys adopted.
SELECT pandokos.platform_keys_adopt()::integer AS adopted;

-- Platform subject mappings. Platform scope.

-- name: CreatePlatformSubjectMapping :one
WITH m AS (
    INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id, description)
    VALUES (sqlc.arg(issuer_id)::uuid, sqlc.arg(subject)::text, sqlc.arg(service_account_id)::uuid, sqlc.arg(description)::text)
    RETURNING id, issuer_id, subject, service_account_id, description, created_at
)
SELECT m.id, m.issuer_id, i.name AS issuer_name, m.subject, m.service_account_id, a.name AS service_account_name,
       m.description, m.created_at
  FROM m
  JOIN pandokos.platform_issuer i ON i.id = m.issuer_id
  JOIN pandokos.platform_service_account a ON a.id = m.service_account_id;

-- name: GetPlatformSubjectMapping :one
SELECT m.id, m.issuer_id, i.name AS issuer_name, m.subject, m.service_account_id, a.name AS service_account_name,
       m.description, m.created_at
  FROM pandokos.platform_subject_mapping m
  JOIN pandokos.platform_issuer i ON i.id = m.issuer_id
  JOIN pandokos.platform_service_account a ON a.id = m.service_account_id
 WHERE m.id = sqlc.arg(id)::uuid;

-- name: ListPlatformSubjectMappings :many
SELECT m.id, m.issuer_id, i.name AS issuer_name, m.subject, m.service_account_id, a.name AS service_account_name,
       m.description, m.created_at
  FROM pandokos.platform_subject_mapping m
  JOIN pandokos.platform_issuer i ON i.id = m.issuer_id
  JOIN pandokos.platform_service_account a ON a.id = m.service_account_id
 WHERE (sqlc.arg(issuer_id)::text = '' OR m.issuer_id = sqlc.arg(issuer_id)::text::uuid)
   AND (sqlc.arg(service_account_id)::text = '' OR m.service_account_id = sqlc.arg(service_account_id)::text::uuid)
   AND (sqlc.arg(subject)::text = '' OR m.subject = sqlc.arg(subject)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN m.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN m.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN m.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN m.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: DeletePlatformSubjectMapping :execrows
DELETE FROM pandokos.platform_subject_mapping WHERE id = sqlc.arg(id)::uuid;

-- Service accounts of an organization. Organization session; the platform inserts the first administrator's.

-- name: CreateOrganizationServiceAccount :one
INSERT INTO pandokos.organization_service_account (organization_id, name, description, roles)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(roles)::text[])
RETURNING organization_id, id, name, description, roles, state, created_at, updated_at;

-- name: GetOrganizationServiceAccount :one
SELECT a.organization_id, a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.organization_service_account a
 WHERE a.id = sqlc.arg(id)::uuid;

-- name: GetOrganizationServiceAccountByName :one
SELECT a.organization_id, a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.organization_service_account a
 WHERE a.name = sqlc.arg(name)::text;

-- name: LockOrganizationServiceAccount :one
SELECT a.id, a.state
  FROM pandokos.organization_service_account a
 WHERE a.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListOrganizationServiceAccounts :many
SELECT a.organization_id, a.id, a.name, a.description, a.roles, a.state, a.created_at, a.updated_at
  FROM pandokos.organization_service_account a
 WHERE (sqlc.arg(state)::text = '' OR a.state = sqlc.arg(state)::text)
   AND (sqlc.arg(name)::text = '' OR a.name = sqlc.arg(name)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN a.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN a.id < sqlc.arg(after_id)::uuid
            WHEN 'name'        THEN (a.name, a.id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            WHEN '-name'       THEN (a.name, a.id) < (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN a.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN a.id END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN a.name END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN a.name END DESC,
          CASE WHEN sqlc.arg(sort)::text = 'name'        THEN a.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-name'       THEN a.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateOrganizationServiceAccount :execrows
UPDATE pandokos.organization_service_account
   SET description = CASE WHEN sqlc.arg(set_description)::boolean THEN sqlc.arg(description)::text ELSE description END,
       roles       = CASE WHEN sqlc.arg(set_roles)::boolean THEN sqlc.arg(roles)::text[] ELSE roles END
 WHERE id = sqlc.arg(id)::uuid;

-- name: SetOrganizationServiceAccountState :execrows
UPDATE pandokos.organization_service_account
   SET state = sqlc.arg(state)::text
 WHERE id = sqlc.arg(id)::uuid;

-- name: GetOrganizationAccountPrincipal :one
-- Organization session: the account an organization key or a mapping of an organization issuer is.
SELECT a.id AS service_account_id, a.name AS service_account_name, a.roles, a.state AS service_account_state
  FROM pandokos.organization_service_account a
 WHERE a.id = sqlc.arg(service_account_id)::uuid;

-- Organization issuers. Organization session.

-- name: CreateOrganizationIssuer :one
INSERT INTO pandokos.organization_issuer (organization_id, name, description, issuer, audience, jwks_uri, algorithms,
                                          subject_claim, required_claims, enabled,
                                          require_certificate_binding, client_certificate_authorities)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(name)::text, sqlc.arg(description)::text, sqlc.arg(issuer)::text,
        sqlc.arg(audience)::text, sqlc.arg(jwks_uri)::text, sqlc.arg(algorithms)::text[],
        sqlc.arg(subject_claim)::text, sqlc.arg(required_claims)::jsonb, sqlc.arg(enabled)::boolean,
        sqlc.arg(require_certificate_binding)::boolean, sqlc.arg(client_certificate_authorities)::text)
RETURNING organization_id, id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim, required_claims,
          enabled, require_certificate_binding, client_certificate_authorities, legacy_source, legacy_tenant_id,
          created_at, updated_at;

-- name: GetOrganizationIssuer :one
SELECT i.organization_id, i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.legacy_source, i.legacy_tenant_id, i.created_at, i.updated_at
  FROM pandokos.organization_issuer i
 WHERE i.id = sqlc.arg(id)::uuid;

-- name: GetOrganizationIssuerByName :one
SELECT i.organization_id, i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.legacy_source, i.legacy_tenant_id, i.created_at, i.updated_at
  FROM pandokos.organization_issuer i
 WHERE i.name = sqlc.arg(name)::text;

-- name: LockOrganizationIssuer :one
SELECT i.id, i.legacy_source
  FROM pandokos.organization_issuer i
 WHERE i.id = sqlc.arg(id)::uuid
   FOR UPDATE;

-- name: ListOrganizationIssuers :many
SELECT i.organization_id, i.id, i.name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms, i.subject_claim,
       i.required_claims, i.enabled, i.require_certificate_binding, i.client_certificate_authorities,
       i.legacy_source, i.legacy_tenant_id, i.created_at, i.updated_at
  FROM pandokos.organization_issuer i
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

-- name: UpdateOrganizationIssuer :one
UPDATE pandokos.organization_issuer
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
RETURNING organization_id, id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim, required_claims,
          enabled, require_certificate_binding, client_certificate_authorities, legacy_source, legacy_tenant_id,
          created_at, updated_at;

-- name: DeleteOrganizationIssuer :one
DELETE FROM pandokos.organization_issuer
 WHERE id = sqlc.arg(id)::uuid
RETURNING organization_id, id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim, required_claims,
          enabled, require_certificate_binding, client_certificate_authorities, legacy_source, legacy_tenant_id,
          created_at, updated_at;

-- name: CountIdentityMappingsOfIssuer :one
-- Organization scope: every mapping of the issuer, the tenants' included, which the organization does not read.
SELECT pandokos.organization_issuer_mapping_count(sqlc.arg(issuer_id)::uuid)::bigint AS mappings;

-- name: ListTenantOrganizationIssuers :many
-- Tenant session: metadata of the issuers of the tenant's organization (token_issuer:read).
SELECT l.id::uuid AS id, l.name::text AS name, l.description::text AS description, l.issuer::text AS issuer,
       l.audience::text AS audience, l.subject_claim::text AS subject_claim, l.enabled::boolean AS enabled,
       l.require_certificate_binding::boolean AS require_certificate_binding,
       l.created_at::timestamptz AS created_at, l.updated_at::timestamptz AS updated_at
  FROM pandokos.tenant_organization_issuers() l;

-- Authentication: which registration a token is of, and which account its identity is.

-- name: ResolveIssuers :many
-- No scope: the registrations that an issuer and the audiences of a token select (organization and platform).
SELECT r.scope::text AS scope, COALESCE(r.organization_id::text, '')::text AS organization_id,
       r.issuer_id::text AS issuer_id, r.legacy::boolean AS legacy
  FROM pandokos.issuer_resolve(sqlc.arg(issuer)::text, sqlc.arg(audiences)::text[]) r;

-- name: GetOrganizationIssuerRegistration :one
-- No scope: what validates a token of an organization issuer.
SELECT r.organization_id::uuid AS organization_id, r.id::uuid AS id, r.name::text AS name, r.issuer::text AS issuer,
       r.audience::text AS audience, r.jwks_uri::text AS jwks_uri, r.algorithms::text[] AS algorithms,
       r.subject_claim::text AS subject_claim, r.required_claims::jsonb AS required_claims, r.enabled::boolean AS enabled,
       r.require_certificate_binding::boolean AS require_certificate_binding,
       r.client_certificate_authorities::text AS client_certificate_authorities
  FROM pandokos.organization_issuer_registration(sqlc.arg(id)::uuid) r;

-- name: LookupIdentity :one
-- No scope: the organization, the tenant (empty for an account of the organization) and the mapping of an
-- identity of an organization issuer. No row: the identity is not mapped.
SELECT l.organization_id::text AS organization_id, COALESCE(l.tenant_id::text, '')::text AS tenant_id,
       l.mapping_id::text AS mapping_id
  FROM pandokos.identity_lookup(sqlc.arg(issuer_id)::uuid, sqlc.arg(subject)::text) l;

-- name: GetIdentityPrincipal :one
-- Tenant session, as GetTokenPrincipal: the account of the tenant an identity of an organization issuer is.
SELECT m.id AS mapping_id,
       s.id AS service_account_id, s.name AS service_account_name, s.state AS service_account_state,
       s.valid_from, s.valid_until,
       t.id AS tenant_id, t.name AS tenant_name, t.state AS tenant_state,
       COALESCE((SELECT array_agg(r.role ORDER BY r.role) FROM pandokos.role_assignment r
                  WHERE r.service_account_id = m.service_account_id), '{}')::text[] AS roles,
       COALESCE((SELECT array_agg(DISTINCT p ORDER BY p)
                   FROM pandokos.role_assignment r
                   JOIN pandokos.tenant_role c
                     ON c.tenant_id = r.tenant_id AND c.name = r.role AND c.state = 'active'
                  CROSS JOIN LATERAL unnest(c.permissions) AS p
                  WHERE r.service_account_id = m.service_account_id), '{}')::text[] AS granted
  FROM pandokos.identity_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
  JOIN pandokos.tenant t ON t.id = m.tenant_id
 WHERE m.issuer_id = sqlc.arg(issuer_id)::uuid
   AND m.subject = sqlc.arg(subject)::text
   AND EXISTS (SELECT 1 FROM pandokos.organization_issuer_registration(m.issuer_id) i WHERE i.enabled::boolean)
   -- A row that mirrors a mapping of v0.4 holds while the mapping and an enabled issuer of v0.4 exist, so that
   -- deleting or disabling them takes effect at once, not at the next pass of the conversion.
   AND (NOT m.legacy
        OR (EXISTS (SELECT 1 FROM pandokos.subject_mapping sm
                     WHERE sm.id = m.id AND sm.tenant_id = m.tenant_id AND sm.trusted_issuer_id = m.issuer_id)
            AND EXISTS (SELECT 1 FROM pandokos.trusted_issuer ti
                         WHERE ti.id = m.issuer_id AND ti.tenant_id = m.tenant_id AND ti.enabled)));

-- name: RecordOrganizationTokenFailure :one
-- No scope.
SELECT pandokos.record_organization_token_failure(sqlc.arg(issuer_id)::uuid, sqlc.arg(reason)::text,
                                                  sqlc.arg(subject)::text, sqlc.arg(listener)::text,
                                                  sqlc.arg(request_id)::text)::boolean AS recorded;

-- Identity mappings of an organization. Organization session: the rows of the organization's own accounts.

-- name: CreateOrganizationIdentityMapping :one
WITH m AS (
    INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id, description)
    VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(issuer_id)::uuid, sqlc.arg(subject)::text,
            sqlc.arg(service_account_id)::uuid, sqlc.arg(description)::text)
    RETURNING organization_id, id, issuer_id, subject, organization_service_account_id, description, legacy, created_at
)
SELECT m.organization_id, m.id, m.issuer_id, i.name AS issuer_name, m.subject,
       m.organization_service_account_id AS service_account_id, a.name AS service_account_name,
       m.description, m.legacy, m.created_at
  FROM m
  JOIN pandokos.organization_issuer i ON i.organization_id = m.organization_id AND i.id = m.issuer_id
  JOIN pandokos.organization_service_account a ON a.organization_id = m.organization_id AND a.id = m.organization_service_account_id;

-- name: GetOrganizationIdentityMapping :one
SELECT m.organization_id, m.id, m.issuer_id, i.name AS issuer_name, m.subject,
       m.organization_service_account_id AS service_account_id, a.name AS service_account_name,
       m.description, m.legacy, m.created_at
  FROM pandokos.identity_mapping m
  JOIN pandokos.organization_issuer i ON i.organization_id = m.organization_id AND i.id = m.issuer_id
  JOIN pandokos.organization_service_account a ON a.organization_id = m.organization_id AND a.id = m.organization_service_account_id
 WHERE m.id = sqlc.arg(id)::uuid;

-- name: ListOrganizationIdentityMappings :many
SELECT m.organization_id, m.id, m.issuer_id, i.name AS issuer_name, m.subject,
       m.organization_service_account_id AS service_account_id, a.name AS service_account_name,
       m.description, m.legacy, m.created_at
  FROM pandokos.identity_mapping m
  JOIN pandokos.organization_issuer i ON i.organization_id = m.organization_id AND i.id = m.issuer_id
  JOIN pandokos.organization_service_account a ON a.organization_id = m.organization_id AND a.id = m.organization_service_account_id
 WHERE (sqlc.arg(issuer_id)::text = '' OR m.issuer_id = sqlc.arg(issuer_id)::text::uuid)
   AND (sqlc.arg(service_account_id)::text = '' OR m.organization_service_account_id = sqlc.arg(service_account_id)::text::uuid)
   AND (sqlc.arg(subject)::text = '' OR m.subject = sqlc.arg(subject)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN m.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN m.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN m.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN m.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: CountOrganizationIdentityMappingsByIssuer :many
-- Organization session: the mappings onto the organization's own accounts, counted per issuer of the list.
SELECT m.issuer_id, count(*)::bigint AS mappings
  FROM pandokos.identity_mapping m
  JOIN pandokos.organization_service_account a ON a.organization_id = m.organization_id AND a.id = m.organization_service_account_id
 WHERE m.issuer_id = ANY(sqlc.arg(issuer_ids)::uuid[])
 GROUP BY m.issuer_id;

-- name: DeleteOrganizationIdentityMapping :execrows
DELETE FROM pandokos.identity_mapping WHERE id = sqlc.arg(id)::uuid;

-- Identity mappings of a tenant. Tenant session: the rows of the tenant, onto its own accounts. The tenant sees the
-- issuers of its organization through tenant_organization_issuers only.

-- name: CreateTenantIdentityMapping :one
WITH m AS (
    INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, tenant_id, service_account_id, description)
    SELECT l.organization_id, sqlc.arg(issuer_id)::uuid, sqlc.arg(subject)::text, sqlc.arg(tenant_id)::uuid,
           sqlc.arg(service_account_id)::uuid, sqlc.arg(description)::text
      FROM pandokos.organization_tenant l WHERE l.tenant_id = sqlc.arg(tenant_id)::uuid
    RETURNING id, tenant_id, issuer_id, subject, service_account_id, description, legacy, created_at
)
SELECT m.id, m.tenant_id, m.issuer_id, (SELECT i.name::text FROM pandokos.tenant_organization_issuers() i WHERE i.id::uuid = m.issuer_id)::text AS issuer_name, m.subject, m.service_account_id,
       s.name AS service_account_name, m.description, m.legacy, m.created_at
  FROM m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id;

-- name: GetTenantIdentityMapping :one
SELECT m.id, m.tenant_id, m.issuer_id, (SELECT i.name::text FROM pandokos.tenant_organization_issuers() i WHERE i.id::uuid = m.issuer_id)::text AS issuer_name, m.subject, m.service_account_id,
       s.name AS service_account_name, m.description, m.legacy, m.created_at
  FROM pandokos.identity_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
 WHERE m.id = sqlc.arg(id)::uuid AND m.tenant_id = sqlc.arg(tenant_id)::uuid;

-- name: ListTenantIdentityMappings :many
SELECT m.id, m.tenant_id, m.issuer_id, (SELECT i.name::text FROM pandokos.tenant_organization_issuers() i WHERE i.id::uuid = m.issuer_id)::text AS issuer_name, m.subject, m.service_account_id,
       s.name AS service_account_name, m.description, m.legacy, m.created_at
  FROM pandokos.identity_mapping m
  JOIN pandokos.service_account s ON s.tenant_id = m.tenant_id AND s.id = m.service_account_id
 WHERE (sqlc.arg(issuer_id)::text = '' OR m.issuer_id = sqlc.arg(issuer_id)::text::uuid)
   AND (sqlc.arg(service_account_id)::text = '' OR m.service_account_id = sqlc.arg(service_account_id)::text::uuid)
   AND (sqlc.arg(subject)::text = '' OR m.subject = sqlc.arg(subject)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN m.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN m.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN m.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN m.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: DeleteTenantIdentityMapping :execrows
DELETE FROM pandokos.identity_mapping WHERE id = sqlc.arg(id)::uuid AND tenant_id = sqlc.arg(tenant_id)::uuid;

-- Support actions an organization opens in its tenants. Organization session.

-- name: OpenOrganizationSupportAction :one
SELECT pandokos.organization_support_open(sqlc.arg(tenant_id)::uuid, sqlc.arg(actor_type)::text, sqlc.arg(actor_id)::text,
                                          sqlc.arg(actor_name)::text, sqlc.arg(key_id)::text, sqlc.arg(reason)::text,
                                          sqlc.arg(permissions)::text[], sqlc.arg(request_id)::text,
                                          sqlc.arg(expires_at)::timestamptz)::uuid AS id;

-- The conversion of what v0.4 holds. Platform scope.

-- name: ConvertIdentity :one
-- Idempotent. complete is false before the upgrade is declared complete: then only the mirror is kept.
SELECT c.complete::boolean AS complete, c.tenant_issuers::integer AS tenant_issuers,
       c.platform_issuers::integer AS platform_issuers, c.users::integer AS users,
       c.failed_tenants::integer AS failed_tenants
  FROM jsonb_to_record(pandokos.identity_convert()) AS c(complete boolean, tenant_issuers integer, platform_issuers integer, users integer, failed_tenants integer);

-- name: ListLegacyIdentities :many
-- What stays of the model of v0.4, for the operator.
SELECT l.kind::text AS kind, COALESCE(l.issuer_id::text, '')::text AS issuer_id, l.issuer_name::text AS issuer_name,
       l.subject::text AS subject, COALESCE(l.tenants, 0)::bigint AS tenants, COALESCE(l.organizations, 0)::bigint AS organizations,
       l.reason::text AS reason
  FROM pandokos.identity_legacy() l;

-- name: ConvertPlatformIssuer :one
-- The platform issuer becomes the issuer of its organization, or the answer says why it stays.
SELECT pandokos.platform_issuer_convert(sqlc.arg(issuer_id)::uuid)::text AS result;

-- name: IdentityComplete :one
SELECT EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 22)::boolean AS complete;
