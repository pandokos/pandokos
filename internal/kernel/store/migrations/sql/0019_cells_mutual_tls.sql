-- pandokos:compatible-from 18
-- 0019_cells_mutual_tls: certificate scopes and certificate mappings (ADR 0086), the lookup and the audit
-- function the gateway role may execute, their place in a tenant's erasure, the count a pinned cell asks at
-- start (ADR 0084) and the monthly partitions of a range for the import of a moved tenant (ADR 0085).
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified. Additive: a binary built for
-- schema 18 runs on it.

-- 1. Certificate scopes (global table with explicit policies: it describes tenants). The platform says
--    which certificate identities belong to a tenant: one exact identity, every URI under a prefix that
--    ends in '/', or every DNS name under a suffix that starts with '.'. No two scopes overlap, whatever
--    their tenants, so an identity selects at most one.

-- Whether a scope pattern covers a value (an identity, or another pattern when overlap is asked).
CREATE FUNCTION pandokos.certificate_pattern_covers(p_kind text, p_pattern text, p_value text) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    SET search_path = pg_catalog, pg_temp
    RETURN p_pattern = p_value
        OR (p_kind = 'uri' AND pg_catalog.right(p_pattern, 1) = '/' AND pg_catalog.starts_with(p_value, p_pattern))
        OR (p_kind = 'dns' AND pg_catalog.left(p_pattern, 1) = '.'
            AND pg_catalog.right(p_value, pg_catalog.length(p_pattern)) = p_pattern);

CREATE TABLE pandokos.certificate_scope (
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    tenant_id   uuid        NOT NULL,
    kind        text        NOT NULL,
    pattern     text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    enabled     boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT certificate_scope_pkey PRIMARY KEY (id),
    CONSTRAINT certificate_scope_tenant_key UNIQUE (id, tenant_id),
    CONSTRAINT certificate_scope_pattern_key UNIQUE (kind, pattern),
    CONSTRAINT certificate_scope_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT certificate_scope_kind_valid CHECK (kind IN ('uri', 'dns')),
    CONSTRAINT certificate_scope_pattern_format CHECK (
        octet_length(pattern) <= 2048 AND pattern !~ '[[:space:][:cntrl:]]'
        AND CASE kind
            WHEN 'uri' THEN pattern ~ '^[a-z][a-z0-9+.-]*://[a-z0-9]([a-z0-9.-]{0,253}[a-z0-9])?(/[^?#]*)?$'
            ELSE pattern ~ '^\.?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
                 AND octet_length(pattern) <= 254
        END),
    CONSTRAINT certificate_scope_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX certificate_scope_tenant_idx ON pandokos.certificate_scope (tenant_id);

-- Kind, pattern and tenant never change; a new scope overlaps no other. The advisory lock makes two
-- concurrent inserts see each other. The inserting session is the platform's and sees every row.
CREATE FUNCTION pandokos.certificate_scope_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.kind <> OLD.kind OR NEW.pattern <> OLD.pattern OR NEW.tenant_id <> OLD.tenant_id THEN
            RAISE EXCEPTION 'kind, pattern and tenant of a certificate scope are immutable' USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.certificate_scope', 0));
    IF EXISTS (SELECT 1 FROM pandokos.certificate_scope s
                WHERE s.kind = NEW.kind
                  AND (pandokos.certificate_pattern_covers(s.kind, s.pattern, NEW.pattern)
                       OR pandokos.certificate_pattern_covers(s.kind, NEW.pattern, s.pattern))) THEN
        RAISE EXCEPTION 'the certificate scope overlaps another scope'
            USING ERRCODE = 'unique_violation', CONSTRAINT = 'certificate_scope_overlap';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER certificate_scope_row_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER certificate_scope_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.certificate_scope_guard();
CREATE TRIGGER certificate_scope_tenant_open BEFORE INSERT ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.tenant_open_row();
CREATE TRIGGER certificate_scope_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.certificate_scope
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.notify_issuers();

ALTER TABLE pandokos.certificate_scope ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.certificate_scope FORCE ROW LEVEL SECURITY;

CREATE POLICY certificate_scope_self ON pandokos.certificate_scope
    FOR SELECT TO pandokos_gateway, pandokos_admin
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));
CREATE POLICY certificate_scope_platform_select ON pandokos.certificate_scope
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_insert ON pandokos.certificate_scope
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_update ON pandokos.certificate_scope
    FOR UPDATE TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_delete ON pandokos.certificate_scope
    FOR DELETE TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
-- The lookup function below runs as the owner, which the forced policies would otherwise leave without
-- any row; the erasure removes the scopes of the tenant of its session.
CREATE POLICY certificate_scope_owner ON pandokos.certificate_scope
    FOR SELECT TO pandokos_owner USING (true);
CREATE POLICY certificate_scope_erasure ON pandokos.certificate_scope FOR DELETE TO pandokos_owner
    USING (tenant_id = (SELECT pandokos.current_tenant_id()) AND pg_catalog.current_setting('pandokos.erasure', true) = 'on');

GRANT SELECT ON pandokos.certificate_scope TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, kind, pattern, description, enabled) ON pandokos.certificate_scope TO pandokos_admin;
GRANT UPDATE (description, enabled) ON pandokos.certificate_scope TO pandokos_admin;
GRANT DELETE ON pandokos.certificate_scope TO pandokos_admin;

-- The enabled scope that covers an identity, with its tenant: the one path from a certificate to a
-- tenant. Exact values in, at most one row out (scopes do not overlap); it cannot list.
CREATE FUNCTION pandokos.certificate_scope_lookup(p_kind text, p_identity text)
    RETURNS TABLE (scope_id uuid, tenant_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
    SELECT s.id, s.tenant_id
      FROM pandokos.certificate_scope s
     WHERE s.enabled AND s.kind = p_kind AND p_identity IS NOT NULL
       AND pandokos.certificate_pattern_covers(s.kind, s.pattern, p_identity);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

REVOKE ALL ON FUNCTION pandokos.certificate_pattern_covers(text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.certificate_pattern_covers(text, text, text) TO pandokos_gateway, pandokos_admin;
REVOKE ALL ON FUNCTION pandokos.certificate_scope_lookup(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.certificate_scope_lookup(text, text) TO pandokos_gateway;

-- 2. Certificate mappings (tenant-scoped table): one identity of one scope of the tenant acts as one
--    service account. A row never changes; it is deleted and created again.

CREATE TABLE pandokos.certificate_mapping (
    tenant_id          uuid        NOT NULL,
    id                 uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    scope_id           uuid        NOT NULL,
    identity           text        NOT NULL,
    service_account_id uuid        NOT NULL,
    description        text        NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT certificate_mapping_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT certificate_mapping_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT certificate_mapping_scope_fkey FOREIGN KEY (scope_id, tenant_id)
        REFERENCES pandokos.certificate_scope (id, tenant_id),
    CONSTRAINT certificate_mapping_service_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id),
    CONSTRAINT certificate_mapping_identity_key UNIQUE (tenant_id, scope_id, identity),
    CONSTRAINT certificate_mapping_identity_format CHECK (octet_length(identity) BETWEEN 1 AND 2048
                                                          AND identity !~ '[[:space:][:cntrl:]]'),
    CONSTRAINT certificate_mapping_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX certificate_mapping_service_account_idx ON pandokos.certificate_mapping (tenant_id, service_account_id);

-- The identity of a mapping is covered by its scope, which the tenant's session sees.
CREATE FUNCTION pandokos.certificate_mapping_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pandokos.certificate_scope s
                    WHERE s.id = NEW.scope_id AND s.tenant_id = NEW.tenant_id
                      AND pandokos.certificate_pattern_covers(s.kind, s.pattern, NEW.identity)) THEN
        RAISE EXCEPTION 'the identity is not in the certificate scope'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'certificate_mapping_identity_in_scope';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER certificate_mapping_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.row_guard();
CREATE TRIGGER certificate_mapping_scope_guard BEFORE INSERT ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.certificate_mapping_guard();
CREATE TRIGGER certificate_mapping_tenant_open BEFORE INSERT ON pandokos.certificate_mapping
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER certificate_mapping_notify AFTER INSERT OR DELETE ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_cache('scoped');

ALTER TABLE pandokos.certificate_mapping ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.certificate_mapping FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON pandokos.certificate_mapping
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT ON pandokos.certificate_mapping TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, scope_id, identity, service_account_id, description) ON pandokos.certificate_mapping TO pandokos_admin;
GRANT DELETE ON pandokos.certificate_mapping TO pandokos_admin;

-- The gateway records a refused certificate in the audit log of the tenant of the session, as
-- record_token_auth_failure does for a token: one kind of row, fixed columns.
CREATE FUNCTION pandokos.record_certificate_auth_failure(p_scope_id uuid, p_reason text, p_identity text,
                                                         p_request_id text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_scope_id IS NULL OR p_reason IS NULL OR p_reason !~ '^[a-z_]{1,40}$'
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$'
       OR p_identity IS NULL OR pg_catalog.octet_length(p_identity) > 2048 OR p_identity ~ '[[:space:][:cntrl:]]' THEN
        RAISE EXCEPTION 'invalid authentication failure record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES ((SELECT pandokos.current_tenant_id()), 'anonymous', 'auth.failure', 'certificate_scope', p_scope_id::text,
            'failure', p_request_id,
            pg_catalog.jsonb_build_object('reason', p_reason, 'listener', 'inference', 'identity', p_identity));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

REVOKE ALL ON FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text) TO pandokos_gateway;

-- 3. The erasure of a tenant removes its mappings and its scopes with the access. The bodies are those of
--    migration 0017 with the two tables: the mappings go before the service accounts they point to, the
--    scopes after the mappings that point to them.

CREATE OR REPLACE FUNCTION pandokos.tenant_residue() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
    tab text;
BEGIN
    FOREACH tab IN ARRAY ARRAY['limit_rule', 'subject_mapping', 'certificate_mapping', 'certificate_scope', 'trusted_issuer', 'issuer_directory', 'platform_issuer_tenant',
                               'virtual_key', 'virtual_key_directory', 'role_assignment', 'idempotency_key', 'support_action',
                               'membership_role', 'membership', 'membership_directory', 'app_user', 'service_account',
                               'tenant_role', 'outbox_dead_letter', 'event_destination', 'event_destination_directory',
                               'tenant_data_key', 'provider_credential', 'platform_limit_rule',
                               'model_tenant_grant', 'tenant_model_restriction', 'metadata_key_policy', 'tenant_price_rate',
                               'tenant_price_version', 'limit_event', 'usage_rollup', 'usage_rollup_state',
                               'outbox_event', 'outbox_stream'] LOOP
        EXECUTE pg_catalog.format('SELECT pg_catalog.count(*) FROM pandokos.%I x WHERE x.tenant_id = $1', tab) INTO n USING t;
        IF n > 0 THEN
            out := out || pg_catalog.jsonb_build_object(tab, n);
        END IF;
    END LOOP;
    RETURN out;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.tenant_erasure_access() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
BEGIN
    DELETE FROM pandokos.limit_rule;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('limit_rule', n);
    DELETE FROM pandokos.subject_mapping;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('subject_mapping', n);
    DELETE FROM pandokos.certificate_mapping;                               GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('certificate_mapping', n);
    DELETE FROM pandokos.certificate_scope s WHERE s.tenant_id = t;         GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('certificate_scope', n);
    DELETE FROM pandokos.trusted_issuer;                                    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('trusted_issuer', n);
    DELETE FROM pandokos.issuer_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.platform_issuer_tenant p WHERE p.tenant_id = t;    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('platform_issuer_tenant', n);
    DELETE FROM pandokos.virtual_key;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('virtual_key', n);
    DELETE FROM pandokos.virtual_key_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.role_assignment;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('role_assignment', n);
    DELETE FROM pandokos.idempotency_key k WHERE k.tenant_id = t;           GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('idempotency_key', n);
    DELETE FROM pandokos.support_action a WHERE a.tenant_id = t;            GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('support_action', n);
    DELETE FROM pandokos.membership_role;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership_role', n);
    DELETE FROM pandokos.membership;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership', n);
    DELETE FROM pandokos.membership_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.user_session s USING pandokos.app_user u WHERE u.id = s.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.local_account a USING pandokos.app_user u WHERE u.id = a.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.user_identity i USING pandokos.app_user u WHERE u.id = i.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.app_user u WHERE u.tenant_id = t;                  GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('app_user', n);
    DELETE FROM pandokos.service_account;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('service_account', n);
    DELETE FROM pandokos.tenant_role;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('tenant_role', n);
    DELETE FROM pandokos.outbox_dead_letter;
    DELETE FROM pandokos.event_destination;                                 GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('event_destination', n);
    DELETE FROM pandokos.event_destination_directory d WHERE d.tenant_id = t;
    RETURN out;
END
$$;

-- 4. A pinned cell asks, at start and while it runs, how many tenants the database holds besides its
--    own, in any state: a number, never a row. The owner reads the tenant table under the erasure
--    setting only (migration 0016), so the function sets it around its one statement.
CREATE FUNCTION pandokos.cell_other_tenants(p_pinned uuid) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
BEGIN
    IF p_pinned IS NULL THEN
        RAISE EXCEPTION 'cell_other_tenants needs the pinned tenant' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT pg_catalog.count(*) INTO n FROM pandokos.tenant t WHERE t.id <> p_pinned;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

REVOKE ALL ON FUNCTION pandokos.cell_other_tenants(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.cell_other_tenants(uuid) TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 5. The monthly partitions (UTC) of the ledger from the month of p_first to the month of p_last, for
--    the import of a moved tenant whose history is older than this database. Same names, same protection
--    and same lock as ensure_usage_partitions; a month whose rows are already in the default partition is
--    skipped. Only the owner executes it.
CREATE FUNCTION pandokos.ensure_usage_partitions_range(p_first date, p_last date) RETURNS integer
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_month date;
    v_name  text;
    v_made  integer := 0;
BEGIN
    IF p_first IS NULL OR p_last IS NULL OR p_last < p_first
       OR p_last > p_first + pg_catalog.make_interval(years => 20) THEN
        RAISE EXCEPTION 'the range must be ordered and at most twenty years long' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('lock_timeout', '5s', true);
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.usage_record.partitions', 0));
    v_month := pg_catalog.date_trunc('month', p_first::timestamp)::date;
    WHILE v_month <= p_last LOOP
        v_name := 'usage_record_' || pg_catalog.to_char(v_month, '"y"YYYY"m"MM');
        IF pg_catalog.to_regclass('pandokos.' || pg_catalog.quote_ident(v_name)) IS NULL THEN
            BEGIN
                EXECUTE pg_catalog.format(
                    'CREATE TABLE pandokos.%I PARTITION OF pandokos.usage_record FOR VALUES FROM (%L) TO (%L)',
                    v_name,
                    pg_catalog.to_char(v_month, 'YYYY-MM-DD') || ' 00:00:00+00',
                    pg_catalog.to_char((v_month + pg_catalog.make_interval(months => 1))::date, 'YYYY-MM-DD')
                        || ' 00:00:00+00');
                PERFORM pandokos.protect_usage_partition(v_name);
                v_made := v_made + 1;
            EXCEPTION WHEN check_violation THEN
                NULL;
            END;
        END IF;
        v_month := (v_month + pg_catalog.make_interval(months => 1))::date;
    END LOOP;
    RETURN v_made;
END
$$;

REVOKE ALL ON FUNCTION pandokos.ensure_usage_partitions_range(date, date) FROM PUBLIC;
