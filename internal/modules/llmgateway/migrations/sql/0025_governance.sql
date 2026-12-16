-- pandokos:compatible-from 20
-- 0025_governance: what sprint 13.3 adds to the gateway (ADR 0092 and 0093). The grant of a model to an
-- organization; the ceilings of the platform on organizations and of an organization on its tenants; the
-- usage totals each level reads of the level below it; the conversion of the grants and ceilings of v0.4.
-- Additive: a binary built for schema 20 keeps reading model_tenant_grant and platform_limit_rule, which
-- stay (ADR 0082). Runs in one transaction as pandokos_owner. Every name is schema-qualified. No function
-- here names a table of the kernel: each asks the kernel through a function of migration 0023 (ADR 0088).

-- 1. The record of the conversion (global table, one row). converted_at is set by governance_convert when
--    it runs after the upgrade is declared complete: from then on platform_limit_rule is no longer read.

CREATE TABLE pandokos.governance_state (
    id           smallint    NOT NULL DEFAULT 1,
    converted_at timestamptz,
    CONSTRAINT governance_state_pkey PRIMARY KEY (id),
    CONSTRAINT governance_state_one CHECK (id = 1)
);
INSERT INTO pandokos.governance_state (id) VALUES (1);
ALTER TABLE pandokos.governance_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.governance_state FORCE ROW LEVEL SECURITY;
CREATE POLICY governance_state_owner ON pandokos.governance_state FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY governance_state_select ON pandokos.governance_state
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker USING (true);
GRANT SELECT ON pandokos.governance_state TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 2. Models the platform grants to an organization (organization-scoped table that the platform writes).
--    A model of availability 'selected' reaches a tenant when its organization holds this grant and the
--    tenant holds a row of model_tenant_grant, which from this sprint is the grant of the organization to
--    its tenant. The gateway keeps reading model_tenant_grant alone: a row there implies a row here.

CREATE TABLE pandokos.model_organization_grant (
    model_id        uuid        NOT NULL,
    organization_id uuid        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT model_organization_grant_pkey PRIMARY KEY (model_id, organization_id),
    CONSTRAINT model_organization_grant_model_fkey FOREIGN KEY (model_id) REFERENCES pandokos.model (id) ON DELETE CASCADE,
    CONSTRAINT model_organization_grant_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id)
);
CREATE INDEX model_organization_grant_organization_idx ON pandokos.model_organization_grant (organization_id);

ALTER TABLE pandokos.model_organization_grant ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.model_organization_grant FORCE ROW LEVEL SECURITY;
CREATE POLICY model_organization_grant_owner ON pandokos.model_organization_grant
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.model_organization_grant
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY model_organization_grant_platform_select ON pandokos.model_organization_grant
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY model_organization_grant_platform_insert ON pandokos.model_organization_grant
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.model_organization_grant TO pandokos_admin;
GRANT INSERT (model_id, organization_id) ON pandokos.model_organization_grant TO pandokos_admin;

-- 3. Ceilings the platform sets on organizations (organization-scoped table that the platform writes). A
--    row without organization is the default for every organization; a row with one replaces the default of
--    the same provider, model, metric and currency. The session of a tenant reads the defaults and the rows
--    of its organization: the gateway enforces them on the counters of the organization.

CREATE TABLE pandokos.platform_organization_limit (
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    organization_id uuid,
    provider_id     uuid,
    model_id        uuid,
    metric          text        NOT NULL,
    limit_value     bigint      NOT NULL,
    currency        text        NOT NULL DEFAULT '',
    enforce         boolean     NOT NULL DEFAULT true,
    thresholds      smallint[]  NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_organization_limit_pkey PRIMARY KEY (id),
    CONSTRAINT platform_organization_limit_key UNIQUE NULLS NOT DISTINCT (organization_id, provider_id, model_id, metric, currency),
    CONSTRAINT platform_organization_limit_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT platform_organization_limit_provider_fkey FOREIGN KEY (provider_id) REFERENCES pandokos.provider (id) ON DELETE RESTRICT,
    CONSTRAINT platform_organization_limit_model_fkey FOREIGN KEY (provider_id, model_id)
        REFERENCES pandokos.model (provider_id, id) ON DELETE RESTRICT,
    CONSTRAINT platform_organization_limit_scope_valid CHECK (model_id IS NULL OR provider_id IS NOT NULL),
    CONSTRAINT platform_organization_limit_metric_valid CHECK (metric IN (
        'requests_per_minute', 'tokens_per_minute', 'concurrent_requests', 'requests_per_day', 'requests_per_month',
        'tokens_per_day', 'tokens_per_month', 'cost_per_day', 'cost_per_month')),
    CONSTRAINT platform_organization_limit_limit_value_range CHECK (limit_value BETWEEN 1 AND
        CASE WHEN metric IN ('cost_per_day', 'cost_per_month') THEN 1000000000000000 ELSE 1000000000000 END),
    CONSTRAINT platform_organization_limit_currency_by_metric CHECK (
        (metric IN ('cost_per_day', 'cost_per_month') AND currency ~ '^[A-Z]{3}$')
        OR (metric NOT IN ('cost_per_day', 'cost_per_month') AND currency = '')),
    CONSTRAINT platform_organization_limit_thresholds_valid CHECK (
        cardinality(thresholds) <= 4 AND array_position(thresholds, NULL) IS NULL
        AND 1 <= ALL (thresholds) AND 100 >= ALL (thresholds)),
    CONSTRAINT platform_organization_limit_soft_by_metric CHECK (
        (enforce OR cardinality(thresholds) >= 1)
        AND (metric NOT IN ('requests_per_minute', 'tokens_per_minute', 'concurrent_requests')
             OR (enforce AND cardinality(thresholds) = 0)))
);
CREATE TRIGGER platform_organization_limit_guard BEFORE INSERT OR UPDATE ON pandokos.platform_organization_limit
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER platform_organization_limit_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.platform_organization_limit
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();

ALTER TABLE pandokos.platform_organization_limit ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.platform_organization_limit FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_organization_limit_owner ON pandokos.platform_organization_limit
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY platform_organization_limit_default ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id IS NULL);
CREATE POLICY platform_organization_limit_tenant ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.current_tenant_id()) IS NOT NULL
           AND (organization_id IS NULL OR organization_id = (SELECT pandokos.tenant_organization_id())));
CREATE POLICY platform_organization_limit_platform ON pandokos.platform_organization_limit
    FOR ALL TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.platform_organization_limit TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
    ON pandokos.platform_organization_limit TO pandokos_admin;
GRANT UPDATE (limit_value, enforce, thresholds) ON pandokos.platform_organization_limit TO pandokos_admin;
GRANT DELETE ON pandokos.platform_organization_limit TO pandokos_admin;

-- The time zone of the days and months of an organization's counters; no row is UTC. Set by the platform.
CREATE TABLE pandokos.organization_limit_setting (
    organization_id uuid        NOT NULL,
    time_zone       text        NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_limit_setting_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_limit_setting_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_limit_setting_time_zone_length CHECK (char_length(time_zone) BETWEEN 1 AND 64)
);
CREATE TRIGGER organization_limit_setting_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_limit_setting
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();
ALTER TABLE pandokos.organization_limit_setting ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_limit_setting FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_limit_setting_owner ON pandokos.organization_limit_setting
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_limit_setting
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_limit_setting_tenant ON pandokos.organization_limit_setting
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.current_tenant_id()) IS NOT NULL
           AND organization_id = (SELECT pandokos.tenant_organization_id()));
CREATE POLICY organization_limit_setting_platform ON pandokos.organization_limit_setting
    FOR ALL TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.organization_limit_setting TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, time_zone), UPDATE (time_zone, updated_at), DELETE ON pandokos.organization_limit_setting TO pandokos_admin;

-- 4. Ceilings an organization sets on its tenants (organization-scoped table). A row without tenant is the
--    default for every tenant of the organization; a row with one replaces the default of the same
--    provider, model, metric and currency. The session of a tenant reads the defaults of its organization
--    and its own rows: the gateway enforces them on the counters of the tenant, as level 'organization'.

CREATE TABLE pandokos.organization_limit_rule (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    tenant_id       uuid,
    provider_id     uuid,
    model_id        uuid,
    metric          text        NOT NULL,
    limit_value     bigint      NOT NULL,
    currency        text        NOT NULL DEFAULT '',
    enforce         boolean     NOT NULL DEFAULT true,
    thresholds      smallint[]  NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_limit_rule_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_limit_rule_id_key UNIQUE (id),
    CONSTRAINT organization_limit_rule_key UNIQUE NULLS NOT DISTINCT (organization_id, tenant_id, provider_id, model_id, metric, currency),
    CONSTRAINT organization_limit_rule_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_limit_rule_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT organization_limit_rule_provider_fkey FOREIGN KEY (provider_id) REFERENCES pandokos.provider (id) ON DELETE RESTRICT,
    CONSTRAINT organization_limit_rule_model_fkey FOREIGN KEY (provider_id, model_id)
        REFERENCES pandokos.model (provider_id, id) ON DELETE RESTRICT,
    CONSTRAINT organization_limit_rule_scope_valid CHECK (model_id IS NULL OR provider_id IS NOT NULL),
    CONSTRAINT organization_limit_rule_metric_valid CHECK (metric IN (
        'requests_per_minute', 'tokens_per_minute', 'concurrent_requests', 'requests_per_day', 'requests_per_month',
        'tokens_per_day', 'tokens_per_month', 'cost_per_day', 'cost_per_month')),
    CONSTRAINT organization_limit_rule_limit_value_range CHECK (limit_value BETWEEN 1 AND
        CASE WHEN metric IN ('cost_per_day', 'cost_per_month') THEN 1000000000000000 ELSE 1000000000000 END),
    CONSTRAINT organization_limit_rule_currency_by_metric CHECK (
        (metric IN ('cost_per_day', 'cost_per_month') AND currency ~ '^[A-Z]{3}$')
        OR (metric NOT IN ('cost_per_day', 'cost_per_month') AND currency = '')),
    CONSTRAINT organization_limit_rule_thresholds_valid CHECK (
        cardinality(thresholds) <= 4 AND array_position(thresholds, NULL) IS NULL
        AND 1 <= ALL (thresholds) AND 100 >= ALL (thresholds)),
    CONSTRAINT organization_limit_rule_soft_by_metric CHECK (
        (enforce OR cardinality(thresholds) >= 1)
        AND (metric NOT IN ('requests_per_minute', 'tokens_per_minute', 'concurrent_requests')
             OR (enforce AND cardinality(thresholds) = 0)))
);
CREATE INDEX organization_limit_rule_tenant_idx ON pandokos.organization_limit_rule (tenant_id);

-- A rule names a tenant of the organization of the session that is not being deleted; at most 200 rules per
-- organization.
CREATE FUNCTION pandokos.organization_limit_rule_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.tenant_id IS DISTINCT FROM OLD.tenant_id THEN
        RAISE EXCEPTION 'the tenant of a ceiling is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.tenant_id IS NOT NULL AND pandokos.tenant_is_closed(NEW.tenant_id) THEN
            RAISE EXCEPTION 'the tenant is being deleted or is deleted' USING ERRCODE = 'restrict_violation', CONSTRAINT = 'tenant_open';
        END IF;
        IF NEW.tenant_id IS NOT NULL AND NOT pandokos.organization_owns_tenant(NEW.tenant_id) THEN
            RAISE EXCEPTION 'the tenant is not a tenant of the organization'
                USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'organization_limit_rule_tenant_owned';
        END IF;
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.organization_limit_rule:' || NEW.organization_id::text, 0));
        IF (SELECT pg_catalog.count(*) FROM pandokos.organization_limit_rule r WHERE r.organization_id = NEW.organization_id) >= 200 THEN
            RAISE EXCEPTION 'an organization has at most 200 ceilings' USING ERRCODE = 'check_violation', CONSTRAINT = 'organization_limit_rule_limit';
        END IF;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_limit_rule_guard() FROM PUBLIC;
CREATE TRIGGER organization_limit_rule_row_guard BEFORE INSERT OR UPDATE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER organization_limit_rule_guard BEFORE INSERT OR UPDATE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_limit_rule_guard();
CREATE TRIGGER organization_limit_rule_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();

ALTER TABLE pandokos.organization_limit_rule ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_limit_rule FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_limit_rule_owner ON pandokos.organization_limit_rule
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_limit_rule
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_limit_rule_tenant ON pandokos.organization_limit_rule
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING (organization_id = (SELECT pandokos.tenant_organization_id())
           AND (tenant_id IS NULL OR tenant_id = (SELECT pandokos.current_tenant_id())));
-- The erasure of a tenant removes the ceilings that name it, in the tenant's session.
CREATE POLICY organization_limit_rule_tenant_erase ON pandokos.organization_limit_rule
    FOR DELETE TO pandokos_worker
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));
GRANT SELECT ON pandokos.organization_limit_rule TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, tenant_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
    ON pandokos.organization_limit_rule TO pandokos_admin;
GRANT UPDATE (limit_value, enforce, thresholds) ON pandokos.organization_limit_rule TO pandokos_admin;
GRANT DELETE ON pandokos.organization_limit_rule TO pandokos_admin, pandokos_worker;

-- A limit event of a tenant may name a ceiling of its organization: the same constraint with one more value.
ALTER TABLE pandokos.limit_event
    DROP CONSTRAINT limit_event_rule_level_valid,
    ADD CONSTRAINT limit_event_rule_level_valid CHECK (rule_level IN ('tenant', 'platform', 'organization'));

-- 5. Grants: what the platform takes back, and what an organization gives its tenants.

-- The owner reads and writes the grants of tenants, and reads the ceilings of v0.4, inside the functions
-- of this migration (as migration 0022 gave it the tables it converts).
CREATE POLICY model_tenant_grant_governance ON pandokos.model_tenant_grant
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_limit_rule_governance ON pandokos.platform_limit_rule
    FOR SELECT TO pandokos_owner USING (true);

-- In platform scope: takes a model back from an organization, and with it from every tenant of the
-- organization. Returns the number of grants of tenants removed, or NULL if the organization held none.
CREATE FUNCTION pandokos.platform_grant_revoke(p_model uuid, p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_grant_revoke needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    DELETE FROM pandokos.model_organization_grant g WHERE g.model_id = p_model AND g.organization_id = p_organization;
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NULL;
    END IF;
    DELETE FROM pandokos.model_tenant_grant g
     WHERE g.model_id = p_model
       AND g.tenant_id IN (SELECT l.tenant_id FROM pandokos.organization_tenant_links(p_organization) l);
    GET DIAGNOSTICS n = ROW_COUNT;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_grant_revoke(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_grant_revoke(uuid, uuid) TO pandokos_admin;

-- In the session of an organization: gives one of its tenants a model the organization holds (p_granted),
-- or takes it back. Returns whether a row changed. A tenant of another organization is one that does not
-- exist; a model the organization does not hold is refused.
CREATE FUNCTION pandokos.organization_grant_set(p_model uuid, p_tenant uuid, p_granted boolean) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
    v_changed  boolean;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_grant_set needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NOT pandokos.organization_owns_tenant(p_tenant) THEN
        RAISE EXCEPTION 'no such tenant' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_tenant_unknown';
    END IF;
    IF p_granted THEN
        PERFORM 1 FROM pandokos.model_organization_grant g WHERE g.model_id = p_model AND g.organization_id = o FOR KEY SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'the organization does not hold the model' USING ERRCODE = 'no_data_found', CONSTRAINT = 'model_organization_grant_missing';
        END IF;
        INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES (p_model, p_tenant) ON CONFLICT DO NOTHING;
    ELSE
        DELETE FROM pandokos.model_tenant_grant g WHERE g.model_id = p_model AND g.tenant_id = p_tenant;
    END IF;
    v_changed := FOUND;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_changed;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_grant_set(uuid, uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_grant_set(uuid, uuid, boolean) TO pandokos_admin;

-- In the session of an organization: the grants of its tenants.
CREATE FUNCTION pandokos.organization_tenant_grants()
    RETURNS TABLE (model_id uuid, tenant_id uuid, created_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_tenant_grants needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT g.model_id, g.tenant_id, g.created_at FROM pandokos.model_tenant_grant g
         WHERE g.tenant_id IN (SELECT l.tenant_id FROM pandokos.organization_tenant_links(o) l)
         ORDER BY g.model_id, g.tenant_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_grants() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_tenant_grants() TO pandokos_admin;

-- 6. Usage of the tenants of an organization, for the counters and for the totals. The tables of usage are
--    tenant-scoped: the owner reads them one tenant at a time, in that tenant's session.

-- One tenant's usage for the counters of its organization, as AggregateUsageForLimits computes it for the
-- tenant, without the principal and the key. Called by the owner only.
CREATE FUNCTION pandokos.tenant_usage_for_limits(p_tenant uuid, p_from timestamptz, p_live_from timestamptz, p_to timestamptz)
    RETURNS TABLE (minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_prev text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant::text, true);
    RETURN QUERY
        WITH p AS (
            SELECT p_from AS f, p_live_from AS l, p_to AS t,
                   COALESCE((SELECT s.watermark FROM pandokos.usage_rollup_state s), '-infinity'::timestamptz) AS wm
        ), w AS (
            SELECT p.*, CASE WHEN b.hi > b.lo THEN b.lo ELSE p.f END AS lo, CASE WHEN b.hi > b.lo THEN b.hi ELSE p.f END AS hi
              FROM p, LATERAL (
                SELECT CASE WHEN date_bin('1 hour', p.f, '2000-01-01 00:00:00+00') = p.f THEN p.f
                            ELSE date_bin('1 hour', p.f, '2000-01-01 00:00:00+00') + interval '1 hour' END AS lo,
                       date_bin('1 hour', LEAST(p.l, p.t), '2000-01-01 00:00:00+00') AS hi) b
        ), parts AS (
            SELECT 0::bigint AS minute, r.provider, r.model_id, r.currency, r.requests,
                   (r.input_tokens + r.estimated_input_tokens + r.output_tokens + r.estimated_output_tokens)::numeric AS tokens,
                   r.cost
              FROM pandokos.usage_rollup r, w
             WHERE r.credential AND r.hour >= w.lo AND r.hour < w.hi
            UNION ALL
            SELECT CASE WHEN u.started_at >= w.l THEN floor(extract(epoch FROM u.started_at) / 60)::bigint ELSE 0 END,
                   u.provider, COALESCE(u.model_id::text, ''), COALESCE(u.currency, ''), 1,
                   (COALESCE(u.input_tokens, u.estimated_input_tokens, 0) + COALESCE(u.output_tokens, u.estimated_output_tokens, 0))::numeric,
                   COALESCE(u.cost, 0)
              FROM pandokos.usage_record u, w
             WHERE u.credential_id IS NOT NULL
               AND ((u.started_at >= w.f AND u.started_at < w.lo)
                    OR (u.started_at >= w.hi AND u.started_at < w.t)
                    OR (u.recorded_at >= w.wm AND u.started_at >= w.lo AND u.started_at < w.hi))
        )
        SELECT x.minute::bigint, COALESCE(pr.id::text, '')::text, x.model_id::text, x.currency::text,
               sum(x.requests)::bigint, sum(x.tokens)::numeric, sum(x.cost)::numeric
          FROM parts x LEFT JOIN pandokos.provider pr ON pr.name = x.provider
         GROUP BY x.minute, pr.id, x.model_id, x.currency;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_usage_for_limits(uuid, timestamptz, timestamptz, timestamptz) FROM PUBLIC;

-- In the session of an organization, by the worker and the admin role: what the ledgers of its tenants hold for the requests
-- that started in [p_from, p_to), by minute, provider, model and currency. The counters of the organization
-- are loaded and rebased from it (ADR 0092).
CREATE FUNCTION pandokos.organization_usage_for_limits(p_from timestamptz, p_live_from timestamptz, p_to timestamptz)
    RETURNS TABLE (minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_usage_for_limits needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT x.minute, x.provider_id, x.model_id, x.currency,
               sum(x.requests)::bigint, sum(x.tokens)::numeric, sum(x.cost)::numeric
          FROM pandokos.organization_tenant_links(o) l,
               LATERAL pandokos.tenant_usage_for_limits(l.tenant_id, p_from, p_live_from, p_to) x
         GROUP BY x.minute, x.provider_id, x.model_id, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_usage_for_limits(timestamptz, timestamptz, timestamptz) FROM PUBLIC;
-- The admin role reads it too: the capability check evaluates the ceilings of the platform against the same sum.
GRANT EXECUTE ON FUNCTION pandokos.organization_usage_for_limits(timestamptz, timestamptz, timestamptz) TO pandokos_worker, pandokos_admin;

-- One tenant's totals from its hourly rollup, by period (hour, day or month in UTC, or total), provider,
-- model and currency, with the time up to which the rollup is complete. Called by the owner only.
CREATE FUNCTION pandokos.tenant_usage_totals(p_tenant uuid, p_from timestamptz, p_to timestamptz, p_period text)
    RETURNS TABLE (period_start timestamptz, provider text, model text, currency text, requests bigint, input_tokens bigint,
                   output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_prev text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant::text, true);
    RETURN QUERY
        SELECT CASE WHEN p_period = 'total' THEN p_from ELSE pg_catalog.date_trunc(p_period, r.hour, 'UTC') END,
               r.provider, r.model, r.currency, sum(r.requests)::bigint,
               sum(r.input_tokens + r.estimated_input_tokens)::bigint, sum(r.output_tokens + r.estimated_output_tokens)::bigint,
               sum(r.cost)::numeric, sum(r.cost_unknown)::bigint,
               (SELECT s.watermark FROM pandokos.usage_rollup_state s)
          FROM pandokos.usage_rollup r
         WHERE r.hour >= p_from AND r.hour < p_to
         GROUP BY 1, r.provider, r.model, r.currency;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_usage_totals(uuid, timestamptz, timestamptz, text) FROM PUBLIC;

-- In the session of an organization: the totals of its tenants, one row per tenant, period, provider, model
-- and currency (ORG-22). Totals only: no principal, no key, no request.
CREATE FUNCTION pandokos.organization_usage_report(p_from timestamptz, p_to timestamptz, p_period text)
    RETURNS TABLE (tenant_id uuid, period_start timestamptz, provider text, model text, currency text, requests bigint,
                   input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_usage_report needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > interval '400 days'
       OR p_period IS NULL OR p_period NOT IN ('hour', 'day', 'month', 'total') THEN
        RAISE EXCEPTION 'invalid range or period' USING ERRCODE = 'check_violation';
    END IF;
    RETURN QUERY
        SELECT l.tenant_id, x.period_start, x.provider, x.model, x.currency, x.requests, x.input_tokens, x.output_tokens,
               x.cost, x.unpriced_requests, min(x.complete_until) OVER ()
          FROM pandokos.organization_tenant_links(o) l,
               LATERAL pandokos.tenant_usage_totals(l.tenant_id, p_from, p_to, p_period) x
         ORDER BY l.tenant_id, x.period_start, x.provider, x.model, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_usage_report(timestamptz, timestamptz, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_usage_report(timestamptz, timestamptz, text) TO pandokos_admin;

-- In platform scope: the totals of organizations, one row per organization, period, provider, model and
-- currency (USE-06): the sum over the organization's tenants, never a row of one tenant. p_organization
-- selects one organization; NULL is all of them.
CREATE FUNCTION pandokos.platform_usage_report(p_from timestamptz, p_to timestamptz, p_period text, p_organization uuid)
    RETURNS TABLE (organization_id uuid, period_start timestamptz, provider text, model text, currency text, requests bigint,
                   input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_usage_report needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > interval '400 days'
       OR p_period IS NULL OR p_period NOT IN ('hour', 'day', 'month', 'total') THEN
        RAISE EXCEPTION 'invalid range or period' USING ERRCODE = 'check_violation';
    END IF;
    RETURN QUERY
        SELECT l.organization_id, x.period_start, x.provider, x.model, x.currency, sum(x.requests)::bigint,
               sum(x.input_tokens)::bigint, sum(x.output_tokens)::bigint, sum(x.cost)::numeric,
               sum(x.unpriced_requests)::bigint, min(min(x.complete_until)) OVER ()
          FROM pandokos.organization_tenant_links(p_organization) l,
               LATERAL pandokos.tenant_usage_totals(l.tenant_id, p_from, p_to, p_period) x
         GROUP BY l.organization_id, x.period_start, x.provider, x.model, x.currency
         ORDER BY l.organization_id, x.period_start, x.provider, x.model, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_usage_report(timestamptz, timestamptz, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_usage_report(timestamptz, timestamptz, text, uuid) TO pandokos_admin;

-- 7. A ceiling of the platform reached by an organization: the event in the organization's log. Called by
--    the gateway and the worker when the counter of the organization crosses a threshold or is exhausted;
--    the rule must be one that applies to the organization, the organization must not be going away, a tenant's
--    session writes to the log of its own organization only, and the same fact is written once.
CREATE FUNCTION pandokos.organization_ceiling_event(p_organization uuid, p_kind text, p_rule_id uuid, p_period_start timestamptz,
                                                    p_period_end timestamptz, p_percent smallint, p_observed numeric) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    v_cost     boolean;
    v_written  boolean;
BEGIN
    IF p_kind IS NULL OR p_kind NOT IN ('threshold_reached', 'exhausted') OR p_period_start IS NULL OR p_period_end IS NULL
       OR p_period_end <= p_period_start OR p_percent IS NULL OR p_percent NOT BETWEEN 0 AND 100 OR p_observed IS NULL OR p_observed < 0 THEN
        RAISE EXCEPTION 'invalid ceiling event' USING ERRCODE = 'check_violation';
    END IF;
    IF COALESCE(pandokos.organization_state(p_organization), 'deleted') NOT IN ('active', 'suspended')
       OR (pandokos.current_tenant_id() IS NOT NULL
           AND p_organization IS DISTINCT FROM pandokos.organization_of_tenant(pandokos.current_tenant_id())) THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    SELECT c.metric, c.limit_value, c.currency,
           COALESCE((SELECT p.name FROM pandokos.provider p WHERE p.id = c.provider_id), '') AS provider,
           COALESCE((SELECT m.name FROM pandokos.model m WHERE m.id = c.model_id), '') AS model
      INTO r FROM pandokos.platform_organization_limit c
     WHERE c.id = p_rule_id AND (c.organization_id IS NULL OR c.organization_id = p_organization);
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    v_cost := r.metric IN ('cost_per_day', 'cost_per_month');
    v_written := pandokos.organization_limit_event_append(p_organization, p_kind, p_rule_id::text,
        p_kind || ':' || p_rule_id::text || ':' || extract(epoch FROM p_period_start)::bigint::text || ':' || p_percent::text,
        pg_catalog.jsonb_build_object(
            'level', 'platform', 'rule_id', p_rule_id, 'provider', NULLIF(r.provider, ''), 'model', NULLIF(r.model, ''),
            'metric', r.metric, 'currency', NULLIF(r.currency, ''),
            'period', pg_catalog.jsonb_build_object('start', pandokos.rfc3339(p_period_start), 'end', pandokos.rfc3339(p_period_end)),
            'percent', CASE WHEN p_kind = 'threshold_reached' THEN p_percent END,
            'limit', CASE WHEN NOT v_cost THEN r.limit_value END,
            'amount', CASE WHEN v_cost THEN pg_catalog.trim_scale(r.limit_value::numeric / 1000000)::text END,
            'observed', pg_catalog.trim_scale(p_observed)::text));
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_written;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_ceiling_event(uuid, text, uuid, timestamptz, timestamptz, smallint, numeric) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_ceiling_event(uuid, text, uuid, timestamptz, timestamptz, smallint, numeric)
    TO pandokos_gateway, pandokos_worker;

-- 8. The conversion of v0.4 (ADR 0092). In platform scope. Until it has run after the upgrade is declared
--    complete, the new tables mirror the old ones, which a binary built for schema 20 still writes: an
--    organization holds every model one of its tenants holds, and no other; the ceiling of the platform on a tenant is the
--    ceiling on the tenant's organization, with the identifier of the rule it converts (the lowest when an
--    organization has several tenants with the same rule); the default for tenants is the default for
--    organizations; an organization counts its days in the time zone of its first tenant. Afterwards it does
--    nothing. Returns what it did.
CREATE FUNCTION pandokos.governance_wanted()
    RETURNS TABLE (id uuid, organization_id uuid, provider_id uuid, model_id uuid, metric text, limit_value bigint,
                   currency text, enforce boolean, thresholds smallint[])
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    BEGIN ATOMIC
        SELECT DISTINCT ON (w.organization_id, w.provider_id, w.model_id, w.metric, w.currency)
               w.id, w.organization_id, w.provider_id, w.model_id, w.metric, w.limit_value, w.currency, w.enforce, w.thresholds
          FROM (SELECT r.id, CASE WHEN r.tenant_id IS NOT NULL THEN pandokos.organization_of_tenant(r.tenant_id) END AS organization_id,
                       r.provider_id, r.model_id, r.metric, r.limit_value, r.currency, r.enforce, r.thresholds
                  FROM pandokos.platform_limit_rule r
                 WHERE r.tenant_id IS NULL OR pandokos.organization_of_tenant(r.tenant_id) IS NOT NULL) w
         ORDER BY w.organization_id, w.provider_id, w.model_id, w.metric, w.currency, w.limit_value, w.id;
    END;
REVOKE ALL ON FUNCTION pandokos.governance_wanted() FROM PUBLIC;

CREATE FUNCTION pandokos.governance_convert() RETURNS jsonb
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_grants   integer := 0;
    v_limits   integer := 0;
    v_zones    integer := 0;
    v_revoked  integer := 0;
    v_complete boolean;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'governance_convert needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.governance_convert', 0));
    IF (SELECT s.converted_at IS NOT NULL FROM pandokos.governance_state s WHERE s.id = 1) THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN pg_catalog.jsonb_build_object('complete', true, 'grants', 0, 'limits', 0, 'time_zones', 0);
    END IF;

    INSERT INTO pandokos.model_organization_grant (model_id, organization_id)
    SELECT DISTINCT g.model_id, pandokos.organization_of_tenant(g.tenant_id) FROM pandokos.model_tenant_grant g
     WHERE pandokos.organization_of_tenant(g.tenant_id) IS NOT NULL
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_grants = ROW_COUNT;
    -- A grant that no tenant of the organization holds any more goes: a v0.4.1 instance revoked it.
    DELETE FROM pandokos.model_organization_grant o
     WHERE NOT EXISTS (SELECT 1 FROM pandokos.model_tenant_grant g
                        WHERE g.model_id = o.model_id AND pandokos.organization_of_tenant(g.tenant_id) = o.organization_id);
    GET DIAGNOSTICS v_revoked = ROW_COUNT;
    v_grants := v_grants + v_revoked;

    INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone)
    SELECT z.organization_id, z.time_zone FROM pandokos.organization_time_zones() z WHERE z.time_zone <> ''
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_zones = ROW_COUNT;

    IF EXISTS ((SELECT w.* FROM pandokos.governance_wanted() w
                EXCEPT
                SELECT c.id, c.organization_id, c.provider_id, c.model_id, c.metric, c.limit_value, c.currency, c.enforce, c.thresholds
                  FROM pandokos.platform_organization_limit c)
               UNION ALL
               (SELECT c.id, c.organization_id, c.provider_id, c.model_id, c.metric, c.limit_value, c.currency, c.enforce, c.thresholds
                  FROM pandokos.platform_organization_limit c
                EXCEPT
                SELECT w.* FROM pandokos.governance_wanted() w)) THEN
        DELETE FROM pandokos.platform_organization_limit;
        INSERT INTO pandokos.platform_organization_limit (id, organization_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
        SELECT w.* FROM pandokos.governance_wanted() w;
        GET DIAGNOSTICS v_limits = ROW_COUNT;
    END IF;

    -- A tenant that has no organization yet (its adoption has not run) keeps the conversion open: its ceiling and
    -- its grants would be dropped otherwise.
    v_complete := pandokos.upgrade_is_complete()
        AND NOT EXISTS (SELECT 1 FROM pandokos.platform_limit_rule r
                         WHERE r.tenant_id IS NOT NULL AND pandokos.organization_of_tenant(r.tenant_id) IS NULL)
        AND NOT EXISTS (SELECT 1 FROM pandokos.model_tenant_grant g WHERE pandokos.organization_of_tenant(g.tenant_id) IS NULL);
    IF v_complete THEN
        UPDATE pandokos.governance_state SET converted_at = pg_catalog.now() WHERE id = 1;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN pg_catalog.jsonb_build_object('complete', v_complete, 'grants', v_grants, 'limits', v_limits, 'time_zones', v_zones);
END
$$;
REVOKE ALL ON FUNCTION pandokos.governance_convert() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.governance_convert() TO pandokos_admin, pandokos_worker;

-- In platform scope, by the worker: removes the grants, ceilings and settings of organizations that are
-- deleted. Returns the number of rows removed.
CREATE FUNCTION pandokos.governance_purge() RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint := 0;
    k          bigint;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'governance_purge needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    DELETE FROM pandokos.model_organization_grant g WHERE pandokos.organization_state(g.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.platform_organization_limit c WHERE pandokos.organization_state(c.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.organization_limit_rule r WHERE pandokos.organization_state(r.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.organization_limit_setting s WHERE pandokos.organization_state(s.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.governance_purge() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.governance_purge() TO pandokos_worker;

-- 9. What exists is converted now.

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.governance_convert();
SELECT pg_catalog.set_config('app.scope', '', true);
