-- Governance (sprint 13.3, ADR 0092 and 0093): the grants of models to organizations and by organizations to their
-- tenants, the ceilings of the platform on organizations and of an organization on its tenants, the totals of usage, the
-- ceiling events of an organization and the conversion of v0.4. The scope each statement runs in is in its header; none
-- names an organization or a tenant in a WHERE clause but by the policies, but for the platform scope, which names
-- the organization it acts on.

-- The conversion of v0.4. Platform scope, admin or worker pool.

-- name: GovernanceConverted :one
SELECT (s.converted_at IS NOT NULL)::boolean AS converted FROM pandokos.governance_state s WHERE s.id = 1;

-- name: ConvertGovernance :one
SELECT pandokos.governance_convert()::jsonb AS result;

-- Platform scope, worker pool: removes what belongs to organizations that are deleted.

-- name: PurgeGovernance :one
SELECT pandokos.governance_purge()::bigint AS removed;

-- The grants of a model to organizations. Platform scope, admin pool.

-- name: ListModelOrganizationGrants :many
SELECT g.organization_id, g.created_at
  FROM pandokos.model_organization_grant g
 WHERE g.model_id = sqlc.arg(model_id)::uuid
   AND (NOT sqlc.arg(after)::boolean OR g.organization_id > sqlc.arg(after_id)::uuid)
 ORDER BY g.organization_id
 LIMIT sqlc.arg(page_size)::integer;

-- name: GetModelOrganizationGrant :one
SELECT g.organization_id, g.created_at
  FROM pandokos.model_organization_grant g
 WHERE g.model_id = sqlc.arg(model_id)::uuid AND g.organization_id = sqlc.arg(organization_id)::uuid;

-- name: GrantModelToOrganization :execrows
INSERT INTO pandokos.model_organization_grant (model_id, organization_id)
VALUES (sqlc.arg(model_id)::uuid, sqlc.arg(organization_id)::uuid)
ON CONFLICT DO NOTHING;

-- The number of grants of tenants removed with it, or -1 when the organization held no grant of the model.

-- name: RevokeModelFromOrganization :one
SELECT COALESCE(pandokos.platform_grant_revoke(sqlc.arg(model_id)::uuid, sqlc.arg(organization_id)::uuid), -1)::integer AS tenant_grants_removed;

-- The models an organization holds. Organization session, admin pool.

-- name: ListOrganizationModelGrants :many
SELECT g.model_id, p.name AS provider, m.name AS model, g.created_at
  FROM pandokos.model_organization_grant g
  JOIN pandokos.model m ON m.id = g.model_id
  JOIN pandokos.provider p ON p.id = m.provider_id
 WHERE (NOT sqlc.arg(after)::boolean OR g.model_id > sqlc.arg(after_id)::uuid)
 ORDER BY g.model_id
 LIMIT sqlc.arg(page_size)::integer;

-- Whether a model is one the organization can give its tenants: available to all, or held. Organization session, admin pool.

-- name: OrganizationCanSeeModel :one
SELECT EXISTS (SELECT 1 FROM pandokos.model m
                WHERE m.id = sqlc.arg(model_id)::uuid
                  AND (m.availability = 'all' OR EXISTS (SELECT 1 FROM pandokos.model_organization_grant g WHERE g.model_id = m.id)))::boolean AS visible;

-- The grants of its tenants for the models given, and for one tenant when tenant_id is set. Organization session, admin pool.

-- name: ListOrganizationTenantGrantsOf :many
SELECT r.model_id::uuid AS model_id, r.tenant_id::uuid AS tenant_id, r.created_at::timestamptz AS created_at
  FROM pandokos.organization_tenant_grants() r
 WHERE r.model_id = ANY(sqlc.arg(model_ids)::uuid[])
   AND (sqlc.narg(tenant_id)::uuid IS NULL OR r.tenant_id = sqlc.narg(tenant_id)::uuid);

-- Gives a tenant of the organization a model the organization holds, or takes it back; changed is false when nothing
-- changed.

-- name: SetOrganizationGrant :one
SELECT pandokos.organization_grant_set(sqlc.arg(model_id)::uuid, sqlc.arg(tenant_id)::uuid, sqlc.arg(granted)::boolean)::boolean AS changed;

-- The ceilings of the platform on organizations. Platform scope, admin pool. A row without organization is the default.

-- name: CreatePlatformOrganizationLimit :one
WITH r AS (
    INSERT INTO pandokos.platform_organization_limit (organization_id, provider_id, model_id, metric, limit_value, currency,
                                                      enforce, thresholds)
    VALUES (sqlc.narg(organization_id)::uuid, sqlc.narg(provider_id)::uuid, sqlc.narg(model_id)::uuid,
            sqlc.arg(metric)::text, sqlc.arg(limit_value)::bigint, sqlc.arg(currency)::text,
            sqlc.arg(enforce)::boolean, sqlc.arg(thresholds)::smallint[])
    RETURNING *
)
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- name: GetPlatformOrganizationLimit :one
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.platform_organization_limit r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE r.id = sqlc.arg(id)::uuid;

-- name: LockPlatformOrganizationLimit :one
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.platform_organization_limit r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE r.id = sqlc.arg(id)::uuid
   FOR UPDATE OF r;

-- applies_to: '' every row, 'default' the rows without organization, otherwise an organization ID.

-- name: ListPlatformOrganizationLimitsPage :many
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.platform_organization_limit r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE (sqlc.arg(applies_to)::text = ''
        OR (sqlc.arg(applies_to)::text = 'default' AND r.organization_id IS NULL)
        OR r.organization_id::text = sqlc.arg(applies_to)::text)
   AND (sqlc.arg(metric)::text = '' OR r.metric = sqlc.arg(metric)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN r.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN r.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN r.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN r.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdatePlatformOrganizationLimit :one
WITH r AS (
    UPDATE pandokos.platform_organization_limit
       SET limit_value = sqlc.arg(limit_value)::bigint,
           enforce     = sqlc.arg(enforce)::boolean,
           thresholds  = sqlc.arg(thresholds)::smallint[]
     WHERE id = sqlc.arg(id)::uuid
    RETURNING *
)
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- name: DeletePlatformOrganizationLimit :one
WITH r AS (
    DELETE FROM pandokos.platform_organization_limit
     WHERE id = sqlc.arg(id)::uuid
    RETURNING *
)
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- The time zone of the days and months of the counters of an organization; '' is UTC. Platform scope, admin pool.

-- name: GetOrganizationLimitTimeZone :one
SELECT COALESCE((SELECT s.time_zone FROM pandokos.organization_limit_setting s WHERE s.organization_id = sqlc.arg(organization_id)::uuid), '')::text AS time_zone;

-- name: SetOrganizationLimitTimeZone :exec
INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone)
VALUES (sqlc.arg(organization_id)::uuid, sqlc.arg(time_zone)::text)
ON CONFLICT (organization_id) DO UPDATE SET time_zone = EXCLUDED.time_zone, updated_at = now();

-- The ceilings of an organization on its tenants. Organization session, admin pool. A row without tenant is the default.

-- name: CreateOrganizationLimitRule :one
WITH r AS (
    INSERT INTO pandokos.organization_limit_rule (organization_id, tenant_id, provider_id, model_id, metric, limit_value, currency,
                                                  enforce, thresholds)
    VALUES (pandokos.current_organization_id(), sqlc.narg(tenant_id)::uuid, sqlc.narg(provider_id)::uuid, sqlc.narg(model_id)::uuid,
            sqlc.arg(metric)::text, sqlc.arg(limit_value)::bigint, sqlc.arg(currency)::text,
            sqlc.arg(enforce)::boolean, sqlc.arg(thresholds)::smallint[])
    RETURNING *
)
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- name: GetOrganizationLimitRule :one
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.organization_limit_rule r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE r.id = sqlc.arg(id)::uuid;

-- name: LockOrganizationLimitRule :one
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.organization_limit_rule r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE r.id = sqlc.arg(id)::uuid
   FOR UPDATE OF r;

-- applies_to: '' every row, 'default' the rows without tenant, otherwise a tenant ID.

-- name: ListOrganizationLimitRulesPage :many
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.organization_limit_rule r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE (sqlc.arg(applies_to)::text = ''
        OR (sqlc.arg(applies_to)::text = 'default' AND r.tenant_id IS NULL)
        OR r.tenant_id::text = sqlc.arg(applies_to)::text)
   AND (sqlc.arg(metric)::text = '' OR r.metric = sqlc.arg(metric)::text)
   AND (NOT sqlc.arg(after)::boolean OR CASE sqlc.arg(sort)::text
            WHEN 'created_at'  THEN r.id > sqlc.arg(after_id)::uuid
            WHEN '-created_at' THEN r.id < sqlc.arg(after_id)::uuid
            ELSE false END)
 ORDER BY CASE WHEN sqlc.arg(sort)::text = 'created_at'  THEN r.id END ASC,
          CASE WHEN sqlc.arg(sort)::text = '-created_at' THEN r.id END DESC
 LIMIT sqlc.arg(page_size)::integer;

-- name: UpdateOrganizationLimitRule :one
WITH r AS (
    UPDATE pandokos.organization_limit_rule
       SET limit_value = sqlc.arg(limit_value)::bigint,
           enforce     = sqlc.arg(enforce)::boolean,
           thresholds  = sqlc.arg(thresholds)::smallint[]
     WHERE id = sqlc.arg(id)::uuid
    RETURNING *
)
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- name: DeleteOrganizationLimitRule :one
WITH r AS (
    DELETE FROM pandokos.organization_limit_rule
     WHERE id = sqlc.arg(id)::uuid
    RETURNING *
)
SELECT r.id, r.tenant_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id;

-- The ceilings of the organization that apply to the tenant of the session: the defaults and its own rows. Gateway pool
-- (the loader of the rules) or admin pool (the page the tenant reads).

-- name: ListOrganizationLimitRules :many
SELECT r.id, (r.tenant_id IS NULL)::boolean AS is_default,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds
  FROM pandokos.organization_limit_rule r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 ORDER BY r.tenant_id NULLS FIRST, r.id;

-- name: ListTenantOrganizationLimits :many
SELECT r.id, (r.tenant_id IS NULL)::boolean AS is_default,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.organization_limit_rule r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE (NOT sqlc.arg(after)::boolean OR r.id > sqlc.arg(after_id)::uuid)
   AND NOT (r.tenant_id IS NULL AND EXISTS (
            SELECT 1 FROM pandokos.organization_limit_rule o
             WHERE o.tenant_id IS NOT NULL
               AND o.provider_id IS NOT DISTINCT FROM r.provider_id AND o.model_id IS NOT DISTINCT FROM r.model_id
               AND o.metric = r.metric AND o.currency = r.currency))
 ORDER BY r.id
 LIMIT sqlc.arg(page_size)::integer;

-- The ceilings of the platform on the organization of the session, as the organization reads them: its own rows and the defaults
-- that none of its rows replaces (same provider, model, metric and currency), the cost defaults only in its billing currency.
-- Organization session.

-- name: ListOrganizationPlatformCeilings :many
SELECT r.id, r.organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds, r.created_at, r.updated_at
  FROM pandokos.platform_organization_limit r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE (NOT sqlc.arg(after)::boolean OR r.id > sqlc.arg(after_id)::uuid)
   AND (r.organization_id IS NOT NULL OR (
            (r.currency = '' OR r.currency = sqlc.arg(billing_currency)::text)
            AND NOT EXISTS (
                SELECT 1 FROM pandokos.platform_organization_limit o
                 WHERE o.organization_id IS NOT NULL
                   AND o.provider_id IS NOT DISTINCT FROM r.provider_id AND o.model_id IS NOT DISTINCT FROM r.model_id
                   AND o.metric = r.metric AND o.currency = r.currency)))
 ORDER BY r.id
 LIMIT sqlc.arg(page_size)::integer;

-- The ceilings of the platform that apply to the organization of the tenant of the session (the defaults and its own
-- rows), each with the organization's time zone and identifier ('' without an organization: no row either). A default
-- cost ceiling applies only in the organization's billing currency, as the organization sees the defaults
-- (ListOrganizationPlatformCeilings); a row of its own in another currency (converted from v0.4) applies. Gateway or
-- worker pool, in the session of the tenant.

-- name: LoadOrganizationCeilings :many
SELECT r.id, (r.organization_id IS NULL)::boolean AS is_default,
       COALESCE(pandokos.tenant_organization_id()::text, '')::text AS organization_id,
       COALESCE(r.provider_id::text, '')::text AS provider_id, COALESCE(r.model_id::text, '')::text AS model_id,
       COALESCE(p.name, '')::text AS provider, COALESCE(m.name, '')::text AS model,
       r.metric, r.limit_value, r.currency, r.enforce, r.thresholds,
       COALESCE((SELECT s.time_zone FROM pandokos.organization_limit_setting s), '')::text AS time_zone
  FROM pandokos.platform_organization_limit r
  LEFT JOIN pandokos.provider p ON p.id = r.provider_id
  LEFT JOIN pandokos.model m ON m.id = r.model_id
 WHERE pandokos.tenant_organization_id() IS NOT NULL
   AND (r.organization_id IS NOT NULL OR r.currency = ''
        OR r.currency = (SELECT o.billing_currency FROM pandokos.tenant_organization() o))
 ORDER BY r.organization_id NULLS FIRST, r.id;

-- Worker pool, session of an organization: what the ledgers of its tenants hold for the requests that started in
-- [from_time, to_time), by minute, provider, model and currency, as AggregateUsageForLimits computes it for a tenant
-- without the principal and the key.

-- name: AggregateOrganizationUsageForLimits :many
SELECT r.minute::bigint AS minute, r.provider_id::text AS provider_id, r.model_id::text AS model_id, r.currency::text AS currency,
       r.requests::bigint AS requests, r.tokens::numeric AS tokens, r.cost::numeric AS cost
  FROM pandokos.organization_usage_for_limits(sqlc.arg(from_time)::timestamptz, sqlc.arg(live_from)::timestamptz,
                                              sqlc.arg(to_time)::timestamptz) r;

-- The totals of the tenants of an organization, one row per tenant, period, provider, model and currency. Organization
-- session, admin pool. period is hour, day, month or total.

-- name: OrganizationUsageReport :many
SELECT r.tenant_id::uuid AS tenant_id, r.period_start::timestamptz AS period_start, r.provider::text AS provider, r.model::text AS model,
       r.currency::text AS currency, r.requests::bigint AS requests, r.input_tokens::bigint AS input_tokens,
       r.output_tokens::bigint AS output_tokens, r.cost::numeric AS cost, r.unpriced_requests::bigint AS unpriced_requests,
       r.complete_until::timestamptz AS complete_until
  FROM pandokos.organization_usage_report(sqlc.arg(from_time)::timestamptz, sqlc.arg(to_time)::timestamptz, sqlc.arg(period)::text) r;

-- The totals of organizations, one row per organization, period, provider, model and currency: never a row of a tenant.
-- Platform scope, admin pool. organization_id is NULL for all.

-- name: PlatformUsageReport :many
SELECT r.organization_id::uuid AS organization_id, r.period_start::timestamptz AS period_start, r.provider::text AS provider, r.model::text AS model,
       r.currency::text AS currency, r.requests::bigint AS requests, r.input_tokens::bigint AS input_tokens,
       r.output_tokens::bigint AS output_tokens, r.cost::numeric AS cost, r.unpriced_requests::bigint AS unpriced_requests,
       r.complete_until::timestamptz AS complete_until
  FROM pandokos.platform_usage_report(sqlc.arg(from_time)::timestamptz, sqlc.arg(to_time)::timestamptz, sqlc.arg(period)::text,
                                      sqlc.narg(organization_id)::uuid) r;

-- The ceiling of the platform reached by an organization, as an event in its log; written is false when the fact was
-- written already or the rule does not apply to the organization. Gateway or worker pool, outside any session.

-- name: RecordOrganizationCeilingEvent :one
SELECT pandokos.organization_ceiling_event(sqlc.arg(organization_id)::uuid, sqlc.arg(kind)::text, sqlc.arg(rule_id)::uuid,
                                           sqlc.arg(period_start)::timestamptz, sqlc.arg(period_end)::timestamptz,
                                           sqlc.arg(percent)::smallint, sqlc.arg(observed)::numeric)::boolean AS written;

-- The erasure of a tenant removes the ceilings that name it. Worker pool, session of the tenant.

-- name: DeleteOrganizationLimitsOfTenant :execrows
DELETE FROM pandokos.organization_limit_rule WHERE tenant_id = pandokos.current_tenant_id();
