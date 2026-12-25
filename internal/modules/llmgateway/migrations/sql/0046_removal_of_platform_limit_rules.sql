-- pandokos:compatible-from 46
-- The removal of the platform's limit rules of v0.4 (ADR 0108). It refuses nothing: migration 0045 has checked the
-- installation. A conversion of the previous release that only adds is run once more first.

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.governance_convert();   -- returns at once when the conversion is recorded; else converts
SELECT pg_catalog.set_config('app.scope', '', true);

DROP FUNCTION pandokos.governance_convert();
DROP FUNCTION pandokos.governance_wanted();
-- The conversion above was the only caller of this function of the kernel.
DROP FUNCTION pandokos.organization_time_zones();
DROP TABLE pandokos.platform_limit_rule;
DROP TABLE pandokos.governance_state;

DROP FUNCTION pandokos.limit_rule_identity(uuid, uuid);
CREATE FUNCTION pandokos.limit_rule_identity(p_tenant_id uuid, p_id uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text   := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_found    boolean;
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant_id::text, true);
    PERFORM 1 FROM pandokos.identity_mapping m WHERE m.tenant_id = p_tenant_id AND m.id = p_id FOR KEY SHARE;
    v_found := FOUND;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_found;
END
$$;
REVOKE ALL ON FUNCTION pandokos.limit_rule_identity(uuid, uuid) FROM PUBLIC;

-- A rule names an identity the tenant holds, and an identity that a rule names stays.
CREATE OR REPLACE FUNCTION pandokos.limit_rule_identity_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text   := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_named    boolean;
    v_found    boolean;
BEGIN
    IF TG_TABLE_NAME = 'limit_rule' THEN
        v_found := pandokos.limit_rule_identity(NEW.tenant_id, NEW.subject_mapping_id);
        PERFORM pandokos.definer_settings_restore(v_settings);
        IF NOT v_found THEN
            RAISE EXCEPTION 'insert or update on table "limit_rule" violates foreign key constraint "limit_rule_subject_mapping_fkey"'
                USING DETAIL = 'The rule names an identity that the tenant does not hold.',
                      ERRCODE = 'foreign_key_violation', CONSTRAINT = 'limit_rule_subject_mapping_fkey',
                      TABLE = 'limit_rule', SCHEMA = 'pandokos';
        END IF;
        RETURN NULL;
    END IF;
    PERFORM pg_catalog.set_config('app.tenant_id', OLD.tenant_id::text, true);
    v_named := EXISTS (SELECT 1 FROM pandokos.limit_rule r WHERE r.tenant_id = OLD.tenant_id AND r.subject_mapping_id = OLD.id);
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
    IF v_named THEN
        v_found := pandokos.limit_rule_identity(OLD.tenant_id, OLD.id);
        IF NOT v_found THEN
            PERFORM pandokos.definer_settings_restore(v_settings);
            RAISE EXCEPTION 'update or delete on table "%" violates foreign key constraint "limit_rule_subject_mapping_fkey" on table "limit_rule"',
                            TG_TABLE_NAME
                USING DETAIL = 'A limit rule names the identity.', ERRCODE = 'foreign_key_violation', CONSTRAINT = 'limit_rule_subject_mapping_fkey',
                      TABLE = TG_TABLE_NAME, SCHEMA = 'pandokos';
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.tenant_erasure_configuration() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
BEGIN
    DELETE FROM pandokos.model_tenant_grant g WHERE g.tenant_id = t;        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('model_tenant_grant', n);
    DELETE FROM pandokos.tenant_model_restriction;                          GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('tenant_model_restriction', n);
    DELETE FROM pandokos.metadata_key_policy;                               GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('metadata_key_policy', n);
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.tenant_price_version;                              GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('tenant_price_version', n);
    DELETE FROM pandokos.limit_event;
    DELETE FROM pandokos.outbox_event;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    -- A transaction that began before the deletion and has not ended holds the row of the stream:
    -- the step does not wait for it; the row and the events of that transaction are found by
    -- tenant_residue, and the second pass removes them.
    DELETE FROM pandokos.outbox_stream s
     WHERE s.tenant_id IN (SELECT x.tenant_id FROM pandokos.outbox_stream x WHERE x.tenant_id = t FOR UPDATE SKIP LOCKED);
    DELETE FROM pandokos.usage_rollup;
    DELETE FROM pandokos.usage_rollup_state;
    RETURN out;
END
$$;
