-- pandokos:compatible-from 48
-- The retention of the audit logs removes the oldest rows of a chain and stops before the first row that is not old. A
-- chain is ordered by its numbers; the times of its rows come from the clock of the database, which can have been wrong.
-- A row whose time is out of order so stops the removal, until the rows before it are old too: it never takes with it a
-- row that is to be kept. The four functions keep their signature, their rights, their arguments and what they record.
--
-- Three of them also remove usage records and name the tables that they named before (ADR 0088, decision 13).

CREATE OR REPLACE FUNCTION pandokos.platform_retention(p_usage_months integer, p_audit_months integer,
                                           OUT partitions_dropped integer, OUT audit_rows bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_month date := pg_catalog.date_trunc('month', pg_catalog.timezone('UTC', pg_catalog.now()))::date;
    v_cut   date;
    v_names text[] := '{}';
    v_name  text;
    v_last  bigint;
    v_first bigint;
    v_hash  bytea;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_retention needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_usage_months IS NULL OR (p_usage_months <> 0 AND p_usage_months NOT BETWEEN 2 AND 120)
       OR p_audit_months IS NULL OR (p_audit_months <> 0 AND p_audit_months NOT BETWEEN 1 AND 1200) THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('lock_timeout', '5s', true);
    partitions_dropped := 0;
    audit_rows := 0;
    IF p_usage_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_usage_months))::date;
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.usage_record.partitions', 0));
        FOR v_name IN
            SELECT c.relname::text
              FROM pg_catalog.pg_inherits i
              JOIN pg_catalog.pg_class c ON c.oid = i.inhrelid
             WHERE i.inhparent = 'pandokos.usage_record'::pg_catalog.regclass
               AND c.relname ~ '^usage_record_y[0-9]{4}m[0-9]{2}$'
               AND (pg_catalog.to_date(pg_catalog.substr(c.relname, 14), '"y"YYYY"m"MM')
                    + pg_catalog.make_interval(months => 1))::date <= v_cut
             ORDER BY 1
        LOOP
            EXECUTE pg_catalog.format('DROP TABLE pandokos.%I', v_name);
            v_names := v_names || v_name;
        END LOOP;
        partitions_dropped := pg_catalog.cardinality(v_names);
        IF partitions_dropped > 0 THEN
            INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES ('platform', 'retention', 'usage.retention', 'usage_record', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_usage_months, 'partitions', pg_catalog.to_jsonb(v_names)));
        END IF;
    END IF;
    IF p_audit_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_audit_months))::date;
        PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
        SELECT c.anchor_seq INTO v_first FROM pandokos.platform_audit_chain c WHERE c.id = 1 FOR UPDATE;
        v_last := COALESCE(
            (SELECT e.seq - 1 FROM pandokos.platform_audit_event e
              WHERE e.occurred_at >= (v_cut::timestamp AT TIME ZONE 'UTC') ORDER BY e.seq LIMIT 1),
            (SELECT pg_catalog.max(e.seq) FROM pandokos.platform_audit_event e));
        IF v_last IS NOT NULL AND v_last >= v_first THEN
            SELECT e.hash INTO v_hash FROM pandokos.platform_audit_event e WHERE e.seq = v_last;
            DELETE FROM pandokos.platform_audit_event e WHERE e.seq <= v_last;
            GET DIAGNOSTICS audit_rows = ROW_COUNT;
            UPDATE pandokos.platform_audit_chain SET anchor_seq = v_last + 1, anchor_hash = v_hash WHERE id = 1;
        END IF;
        PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
        IF audit_rows > 0 THEN
            INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES ('platform', 'retention', 'audit.retention', 'platform_audit_event', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_audit_months, 'deleted', audit_rows,
                                                  'first_seq', v_first, 'last_seq', v_last,
                                                  'last_hash', pg_catalog.encode(v_hash, 'hex')));
        END IF;
    END IF;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.tenant_retention(p_usage_months integer, p_audit_months integer,
                                         OUT usage_rows bigint, OUT rollup_rows bigint, OUT audit_rows bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    t       uuid := pandokos.current_tenant_id();
    v_month date := pg_catalog.date_trunc('month', pg_catalog.timezone('UTC', pg_catalog.now()))::date;
    v_cut   date;
    v_at    timestamptz;
    v_last  bigint;
    v_first bigint;
    v_hash  bytea;
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION 'tenant_retention needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_usage_months IS NULL OR (p_usage_months <> 0 AND p_usage_months NOT BETWEEN 2 AND 120)
       OR p_audit_months IS NULL OR (p_audit_months <> 0 AND p_audit_months NOT BETWEEN 1 AND 1200) THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    usage_rows := 0;
    rollup_rows := 0;
    audit_rows := 0;
    IF p_usage_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_usage_months))::date;
        v_at := v_cut::timestamp AT TIME ZONE 'UTC';
        DELETE FROM pandokos.usage_rollup r WHERE r.hour < v_at;
        GET DIAGNOSTICS rollup_rows = ROW_COUNT;
        PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
        DELETE FROM pandokos.usage_record_default u WHERE u.started_at < v_at;
        GET DIAGNOSTICS usage_rows = ROW_COUNT;
        PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
        IF usage_rows > 0 THEN
            INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES (t, 'platform', 'retention', 'usage.retention', 'usage_record', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_usage_months, 'deleted', usage_rows));
        END IF;
    END IF;
    IF p_audit_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_audit_months))::date;
        INSERT INTO pandokos.audit_chain (tenant_id) VALUES (t) ON CONFLICT (tenant_id) DO NOTHING;
        SELECT c.anchor_seq INTO v_first FROM pandokos.audit_chain c WHERE c.tenant_id = t FOR UPDATE;
        v_last := COALESCE(
            (SELECT e.seq - 1 FROM pandokos.audit_event e
              WHERE e.occurred_at >= (v_cut::timestamp AT TIME ZONE 'UTC') ORDER BY e.seq LIMIT 1),
            (SELECT pg_catalog.max(e.seq) FROM pandokos.audit_event e));
        IF v_last IS NOT NULL AND v_last >= v_first THEN
            SELECT e.hash INTO v_hash FROM pandokos.audit_event e WHERE e.seq = v_last;
            PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
            DELETE FROM pandokos.audit_event e WHERE e.seq <= v_last;
            GET DIAGNOSTICS audit_rows = ROW_COUNT;
            PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
            UPDATE pandokos.audit_chain SET anchor_seq = v_last + 1, anchor_hash = v_hash WHERE tenant_id = t;
            INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES (t, 'platform', 'retention', 'audit.retention', 'audit_event', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_audit_months, 'deleted', audit_rows,
                                                  'first_seq', v_first, 'last_seq', v_last,
                                                  'last_hash', pg_catalog.encode(v_hash, 'hex')));
        END IF;
    END IF;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.deleted_tenant_retention(p_usage_months integer, p_audit_months integer,
                                                 OUT usage_rows bigint, OUT audit_rows bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    t       uuid := pandokos.current_tenant_id();
    v_month date := pg_catalog.date_trunc('month', pg_catalog.timezone('UTC', pg_catalog.now()))::date;
    v_cut   date;
    v_last  bigint;
    v_first bigint;
    v_hash  bytea;
BEGIN
    IF t IS NULL OR NOT EXISTS (SELECT 1 FROM pandokos.tenant_deletion x WHERE x.tenant_id = t AND x.state = 'completed') THEN
        RAISE EXCEPTION 'deleted_tenant_retention needs the session of a deleted tenant' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_usage_months IS NULL OR (p_usage_months <> 0 AND p_usage_months NOT BETWEEN 2 AND 120)
       OR p_audit_months IS NULL OR (p_audit_months <> 0 AND p_audit_months NOT BETWEEN 1 AND 1200) THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    usage_rows := 0;
    audit_rows := 0;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    IF p_usage_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_usage_months))::date;
        DELETE FROM pandokos.usage_record_default u WHERE u.started_at < (v_cut::timestamp AT TIME ZONE 'UTC');
        GET DIAGNOSTICS usage_rows = ROW_COUNT;
    END IF;
    IF p_audit_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_audit_months))::date;
        SELECT c.anchor_seq INTO v_first FROM pandokos.audit_chain c WHERE c.tenant_id = t FOR UPDATE;
        v_last := COALESCE(
            (SELECT e.seq - 1 FROM pandokos.audit_event e
              WHERE e.occurred_at >= (v_cut::timestamp AT TIME ZONE 'UTC') ORDER BY e.seq LIMIT 1),
            (SELECT pg_catalog.max(e.seq) FROM pandokos.audit_event e));
        IF v_last IS NOT NULL AND v_last >= v_first THEN
            SELECT e.hash INTO v_hash FROM pandokos.audit_event e WHERE e.seq = v_last;
            DELETE FROM pandokos.audit_event e WHERE e.seq <= v_last;
            GET DIAGNOSTICS audit_rows = ROW_COUNT;
            UPDATE pandokos.audit_chain SET anchor_seq = v_last + 1, anchor_hash = v_hash WHERE tenant_id = t;
        END IF;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    IF audit_rows > 0 THEN
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'retention', 'tenant.records_retention', 'tenant', t::text, 'success',
                pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'), 'months', p_audit_months,
                                              'audit_events', audit_rows, 'first_seq', v_first, 'last_seq', v_last,
                                              'last_hash', pg_catalog.encode(v_hash, 'hex')));
    END IF;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.organization_retention(p_audit_months integer) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o       uuid := pandokos.current_organization_id();
    v_month date := pg_catalog.date_trunc('month', pg_catalog.timezone('UTC', pg_catalog.now()))::date;
    v_cut   date;
    v_last  bigint;
    v_first bigint;
    v_hash  bytea;
    n       bigint := 0;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_retention needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_audit_months IS NULL OR (p_audit_months <> 0 AND p_audit_months NOT BETWEEN 1 AND 1200) THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    IF p_audit_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_audit_months))::date;
        INSERT INTO pandokos.organization_audit_chain (organization_id) VALUES (o) ON CONFLICT (organization_id) DO NOTHING;
        SELECT c.anchor_seq INTO v_first FROM pandokos.organization_audit_chain c WHERE c.organization_id = o FOR UPDATE;
        v_last := COALESCE(
            (SELECT e.seq - 1 FROM pandokos.organization_audit_event e
              WHERE e.occurred_at >= (v_cut::timestamp AT TIME ZONE 'UTC') AND e.organization_id = o ORDER BY e.seq LIMIT 1),
            (SELECT pg_catalog.max(e.seq) FROM pandokos.organization_audit_event e WHERE e.organization_id = o));
        IF v_last IS NOT NULL AND v_last >= v_first THEN
            SELECT e.hash INTO v_hash FROM pandokos.organization_audit_event e WHERE e.organization_id = o AND e.seq = v_last;
            PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
            DELETE FROM pandokos.organization_audit_event e WHERE e.organization_id = o AND e.seq <= v_last;
            GET DIAGNOSTICS n = ROW_COUNT;
            PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
            UPDATE pandokos.organization_audit_chain SET anchor_seq = v_last + 1, anchor_hash = v_hash WHERE organization_id = o;
            INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES (o, 'platform', 'retention', 'audit.retention', 'audit_event', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_audit_months, 'deleted', n,
                                                  'first_seq', v_first, 'last_seq', v_last,
                                                  'last_hash', pg_catalog.encode(v_hash, 'hex')));
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
