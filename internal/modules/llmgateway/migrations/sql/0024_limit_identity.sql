-- pandokos:compatible-from 20
-- A limit rule of kind key names an identity of the tenant: a mapping of v0.4 (subject_mapping) or, from
-- sprint 13.2, an identity of an organization issuer (identity_mapping), which takes the identifier of the
-- mapping it converts. The foreign key on subject_mapping gives way to constraint triggers of its name, which
-- accept either table (sprint 13.2, section 13). During the roll-out v0.4 keeps the behaviour of the key: a
-- mapping named by a rule is not deleted until the identity that carries its identifier is converted.
-- The triggers assume READ COMMITTED writers: under REPEATABLE READ the EXISTS of the delete side uses the
-- transaction snapshot, unlike the cross-check of a real key.

-- Whether the tenant holds the identity in each table: a mapping of v0.4, an identity of an organization issuer
-- that is no longer a mirror. A row found is locked as the key would lock it.
CREATE FUNCTION pandokos.limit_rule_identity(p_tenant_id uuid, p_id uuid, OUT mapping boolean, OUT identity boolean)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text   := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant_id::text, true);
    PERFORM 1 FROM pandokos.subject_mapping m WHERE m.tenant_id = p_tenant_id AND m.id = p_id FOR KEY SHARE;
    mapping := FOUND;
    PERFORM 1 FROM pandokos.identity_mapping m WHERE m.tenant_id = p_tenant_id AND m.id = p_id AND NOT m.legacy
        FOR KEY SHARE;
    identity := FOUND;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.limit_rule_identity(uuid, uuid) FROM PUBLIC;

-- A rule names an identity the tenant holds; a mapping goes while a rule names it only when its identity of an
-- organization issuer stays, and such an identity goes only while its mapping of v0.4 stays.
CREATE FUNCTION pandokos.limit_rule_identity_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text   := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_named    boolean;
    v          record;
BEGIN
    IF TG_TABLE_NAME = 'limit_rule' THEN
        v := pandokos.limit_rule_identity(NEW.tenant_id, NEW.subject_mapping_id);
        PERFORM pandokos.definer_settings_restore(v_settings);
        IF NOT (v.mapping OR v.identity) THEN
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
        v := pandokos.limit_rule_identity(OLD.tenant_id, OLD.id);
        IF (TG_TABLE_NAME = 'subject_mapping' AND NOT v.identity) OR (TG_TABLE_NAME = 'identity_mapping' AND NOT v.mapping) THEN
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
REVOKE ALL ON FUNCTION pandokos.limit_rule_identity_check() FROM PUBLIC;

ALTER TABLE pandokos.limit_rule DROP CONSTRAINT limit_rule_subject_mapping_fkey;
CREATE CONSTRAINT TRIGGER limit_rule_subject_mapping_fkey AFTER INSERT OR UPDATE OF subject_mapping_id ON pandokos.limit_rule
    FOR EACH ROW WHEN (NEW.subject_mapping_id IS NOT NULL) EXECUTE FUNCTION pandokos.limit_rule_identity_check();
CREATE CONSTRAINT TRIGGER limit_rule_subject_mapping_fkey AFTER DELETE ON pandokos.subject_mapping
    DEFERRABLE INITIALLY IMMEDIATE FOR EACH ROW EXECUTE FUNCTION pandokos.limit_rule_identity_check();
CREATE CONSTRAINT TRIGGER limit_rule_subject_mapping_fkey AFTER DELETE ON pandokos.identity_mapping
    DEFERRABLE INITIALLY IMMEDIATE FOR EACH ROW WHEN (OLD.tenant_id IS NOT NULL)
    EXECUTE FUNCTION pandokos.limit_rule_identity_check();
