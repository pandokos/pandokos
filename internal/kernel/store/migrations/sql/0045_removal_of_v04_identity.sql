-- pandokos:compatible-from 45
-- The removal of the identity of v0.4 (ADR 0108): the first migration that does not roll. It refuses, changing
-- nothing, an installation that the previous release has not finished converting.

-- 1. Nothing changes under the checks.
LOCK TABLE pandokos.tenant, pandokos.organization_tenant, pandokos.trusted_issuer, pandokos.subject_mapping,
           pandokos.platform_issuer, pandokos.platform_issuer_tenant, pandokos.organization_issuer,
           pandokos.identity_mapping, pandokos.membership, pandokos.app_user, pandokos.organization_user,
           pandokos.platform_key, pandokos.platform_key_account, pandokos.upgrade_completed
    IN SHARE ROW EXCLUSIVE MODE;

-- 2. The conversions that only add, once more; then the checks. A refusal rolls both back.
SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pg_catalog.set_config('pandokos.erasure', 'on', true);
SELECT pandokos.platform_keys_adopt();

DO $$
DECLARE
    v_empty boolean := NOT EXISTS (SELECT 1 FROM pandokos.tenant) AND NOT EXISTS (SELECT 1 FROM pandokos.organization);
    v_items text[] := ARRAY[]::text[];
    v_n     bigint;
    v_left  integer := 0;
    r       record;
BEGIN
    IF NOT v_empty AND NOT EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 44) THEN
        v_items := v_items || 'the upgrade to v0.7 is not complete: "pandokos upgrade complete" of v0.7 is not recorded (schema version 44)'::text;
    ELSE
        PERFORM pandokos.identity_convert();
    END IF;
    FOR r IN SELECT t.id, t.name FROM pandokos.tenant t
              WHERE t.state <> 'deleted'
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)
              ORDER BY t.name LIMIT 20 LOOP
        v_items := v_items || pg_catalog.format('tenant %s (%s) has no organization', r.name, r.id);
    END LOOP;
    FOR r IN SELECT l.kind, l.issuer_id, l.issuer_name, l.subject, l.tenants, l.reason FROM pandokos.identity_legacy() l
              WHERE l.kind IN ('platform_issuer', 'identity') OR (l.kind = 'tenant_issuer' AND l.reason <> 'tenant_closing')
              LIMIT 40 LOOP
        v_items := v_items || CASE r.kind
            WHEN 'platform_issuer' THEN pg_catalog.format('platform issuer %s (%s) lists %s tenants: %s', r.issuer_name, r.issuer_id, r.tenants, r.reason)
            WHEN 'tenant_issuer' THEN pg_catalog.format('tenant issuer %s (%s) is not converted: %s', r.issuer_name, r.issuer_id, r.reason)
            ELSE pg_catalog.format('subject %s of issuer %s (%s): %s', r.subject, r.issuer_name, r.issuer_id, r.reason) END;
    END LOOP;
    FOR r IN SELECT DISTINCT au.id, au.sign_in, COALESCE(a.username, au.email, '') AS who
               FROM pandokos.membership_directory d
               JOIN pandokos.app_user au ON au.id = d.user_id
               LEFT JOIN pandokos.local_account a ON a.user_id = au.id
              WHERE au.tenant_id IS NULL
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id)
              ORDER BY 3, 1 LIMIT 20 LOOP
        v_items := v_items || pg_catalog.format('platform user %s (%s, sign-in %s) is a member of a tenant', r.who, r.id, r.sign_in);
    END LOOP;
    SELECT pg_catalog.count(*) INTO v_n FROM pandokos.organization_issuer i
     WHERE i.legacy_source IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = i.legacy_tenant_id);
    IF v_n > 0 THEN
        v_items := v_items || pg_catalog.format('%s issuers of organizations still mirror an issuer of v0.4', v_n);
    END IF;
    -- The last guard, whatever the reasons above: no row of v0.4 of a tenant that is not being deleted.
    FOR r IN SELECT t.id, t.name FROM pandokos.tenant t
              WHERE NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = t.id) ORDER BY t.name LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', r.id::text, true);
        v_n := (SELECT pg_catalog.count(*) FROM pandokos.trusted_issuer) + (SELECT pg_catalog.count(*) FROM pandokos.subject_mapping)
             + (SELECT pg_catalog.count(*) FROM pandokos.platform_issuer_tenant pt WHERE pt.tenant_id = r.id);
        IF v_n > 0 THEN
            v_left := v_left + 1;
            IF v_left <= 20 THEN
                v_items := v_items || pg_catalog.format('tenant %s (%s) still has %s rows of v0.4 issuers and mappings', r.name, r.id, v_n);
            END IF;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', '', true);
    IF pg_catalog.cardinality(v_items) > 0 THEN
        RAISE EXCEPTION 'this installation is not ready for v1.0.0: % item(s) of v0.4 are left', pg_catalog.cardinality(v_items)
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'removal_preflight',
                  DETAIL = pg_catalog.array_to_string(v_items, E'\n'),
                  HINT = 'Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, "Before v1.0.0"), run "pandokos upgrade complete", then migrate.';
    END IF;
END
$$;

-- 3. The mirrors of what is left: rows of tenants whose deletion has begun.
DELETE FROM pandokos.identity_mapping m WHERE m.legacy;
DELETE FROM pandokos.organization_issuer i WHERE i.legacy_source IS NOT NULL;
DELETE FROM pandokos.issuer_directory d WHERE d.scope = 'tenant';
SELECT pg_catalog.set_config('pandokos.erasure', '', true);
SELECT pg_catalog.set_config('app.scope', '', true);

-- 4. Functions of v0.4 and of the conversion.
DROP FUNCTION pandokos.identity_convert();
DROP FUNCTION pandokos.identity_legacy();
DROP FUNCTION pandokos.identity_split_pending();
DROP FUNCTION pandokos.platform_issuer_convert(uuid);
DROP FUNCTION pandokos.platform_issuer_move(uuid);
DROP FUNCTION pandokos.platform_issuer_mapping_count(uuid, uuid[]);
DROP FUNCTION pandokos.platform_issuer_tenant_lookup(uuid, text);
DROP FUNCTION pandokos.delete_platform_issuer_limit_rules(uuid, uuid[], text, text, text, text);
DROP FUNCTION pandokos.issuer_lookup(text, text[]);
DROP FUNCTION pandokos.platform_keys_adopt();
DROP FUNCTION pandokos.organization_adopt_tenants();
DROP TRIGGER platform_key_account_sync ON pandokos.platform_key_account;
DROP TRIGGER platform_service_account_sync ON pandokos.platform_service_account;
DROP FUNCTION pandokos.platform_key_account_sync();
-- Without a caller since the statements above and since createMember takes no existing account.
DROP FUNCTION pandokos.platform_key_role(text[]);
DROP FUNCTION pandokos.platform_user_lookup(uuid, text);

-- 5. Tables and columns. One DROP TABLE per statement (test/ownership reads them so).
DROP TABLE pandokos.subject_mapping;
DROP TABLE pandokos.platform_issuer_tenant;
DROP TABLE pandokos.trusted_issuer;

ALTER TABLE pandokos.platform_issuer DROP COLUMN tenant_claim;
DROP POLICY platform_key_identity_select ON pandokos.platform_key;
DROP POLICY platform_key_identity_update ON pandokos.platform_key;
ALTER TABLE pandokos.platform_key DROP COLUMN role;

DROP POLICY platform_issuer_identity ON pandokos.platform_issuer;
CREATE POLICY platform_issuer_owner_read ON pandokos.platform_issuer FOR SELECT TO pandokos_owner USING (true);

DROP POLICY organization_issuer_mirror ON pandokos.organization_issuer;
DROP POLICY organization_isolation ON pandokos.organization_issuer;
ALTER TABLE pandokos.organization_issuer DROP COLUMN legacy_source, DROP COLUMN legacy_tenant_id;
CREATE POLICY organization_isolation ON pandokos.organization_issuer FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

DROP POLICY identity_mapping_mirror ON pandokos.identity_mapping;
DROP POLICY identity_mapping_tenant ON pandokos.identity_mapping;
ALTER TABLE pandokos.identity_mapping DROP CONSTRAINT identity_mapping_one_account;
ALTER TABLE pandokos.identity_mapping DROP COLUMN legacy;
ALTER TABLE pandokos.identity_mapping ADD CONSTRAINT identity_mapping_one_account CHECK (
    (tenant_id IS NOT NULL AND service_account_id IS NOT NULL AND organization_service_account_id IS NULL)
    OR (tenant_id IS NULL AND service_account_id IS NULL AND organization_service_account_id IS NOT NULL));
CREATE POLICY identity_mapping_tenant ON pandokos.identity_mapping FOR ALL TO pandokos_admin
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

ALTER TABLE pandokos.issuer_directory DROP CONSTRAINT issuer_directory_scope_tenant, DROP CONSTRAINT issuer_directory_scope_valid;
ALTER TABLE pandokos.issuer_directory DROP COLUMN tenant_id;
ALTER TABLE pandokos.issuer_directory ADD CONSTRAINT issuer_directory_scope_valid CHECK (scope IN ('platform', 'organization'));

-- 6. The owner writes to the platform's log only what its functions still write.
DROP POLICY platform_audit_event_identity_insert ON pandokos.platform_audit_event;
CREATE POLICY platform_audit_event_identity_insert ON pandokos.platform_audit_event FOR INSERT TO pandokos_owner
    WITH CHECK (action = 'auth.failure');
ALTER POLICY platform_audit_event_organization_insert ON pandokos.platform_audit_event
    WITH CHECK (action IN ('organization.delete_complete', 'organization_kek.retire', 'upgrade.complete'));

-- 7. The functions that named what went, created again. Each keeps its language, rights, search_path and grants.
CREATE OR REPLACE FUNCTION pandokos.issuer_directory_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        DELETE FROM pandokos.issuer_directory d WHERE d.issuer_id = OLD.id;
    END IF;
    IF TG_OP IN ('INSERT', 'UPDATE') THEN
        INSERT INTO pandokos.issuer_directory (issuer, audience, scope, issuer_id)
        VALUES (NEW.issuer, NEW.audience, TG_ARGV[0], NEW.id);
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.organization_issuer_directory() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        DELETE FROM pandokos.issuer_directory d WHERE d.issuer_id = OLD.id AND d.scope = 'organization';
    END IF;
    IF TG_OP IN ('INSERT', 'UPDATE') THEN
        INSERT INTO pandokos.issuer_directory (issuer, audience, scope, issuer_id)
        VALUES (NEW.issuer, NEW.audience, 'organization', NEW.id);
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;

DROP FUNCTION pandokos.issuer_resolve(text, text[]);
CREATE FUNCTION pandokos.issuer_resolve(p_issuer text, p_audiences text[])
    RETURNS TABLE (scope text, organization_id uuid, issuer_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
        SELECT 'organization', o.organization_id, o.id
          FROM pandokos.organization_issuer o
         WHERE o.issuer = p_issuer AND pg_catalog.cardinality(p_audiences) BETWEEN 1 AND 16 AND o.audience = ANY (p_audiences)
        UNION ALL
        SELECT 'platform', NULL::uuid, d.issuer_id
          FROM pandokos.issuer_directory d
         WHERE d.scope = 'platform' AND d.issuer = p_issuer
           AND pg_catalog.cardinality(p_audiences) BETWEEN 1 AND 16 AND d.audience = ANY (p_audiences);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.issuer_resolve(text, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.issuer_resolve(text, text[]) TO pandokos_gateway, pandokos_admin;

CREATE OR REPLACE FUNCTION pandokos.identity_mapping_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.issuer_id <> OLD.issuer_id OR NEW.subject <> OLD.subject OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id
           OR NEW.service_account_id IS DISTINCT FROM OLD.service_account_id
           OR NEW.organization_service_account_id IS DISTINCT FROM OLD.organization_service_account_id THEN
            RAISE EXCEPTION 'a mapping is immutable except for its description' USING ERRCODE = 'check_violation';
        END IF;
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NEW;
    END IF;
    IF NEW.tenant_id IS NOT NULL AND EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = NEW.tenant_id) THEN
        RAISE EXCEPTION 'the tenant is being deleted or is deleted' USING ERRCODE = 'restrict_violation', CONSTRAINT = 'tenant_open';
    END IF;
    IF NEW.tenant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                                  WHERE l.tenant_id = NEW.tenant_id AND l.organization_id = NEW.organization_id) THEN
        RAISE EXCEPTION 'the tenant is not of the organization of the issuer'
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'identity_mapping_tenant_organization';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.membership_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    home       uuid;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.user_id <> OLD.user_id THEN
            RAISE EXCEPTION 'user_id of a membership is immutable' USING ERRCODE = 'check_violation';
        END IF;
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NEW;
    END IF;
    SELECT u.tenant_id INTO home FROM pandokos.app_user u WHERE u.id = NEW.user_id;
    IF home IS NOT NULL AND home <> NEW.tenant_id THEN
        RAISE EXCEPTION 'a user managed by a tenant is a member of that tenant only' USING ERRCODE = 'check_violation';
    END IF;
    IF home IS NULL AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou
                                      JOIN pandokos.organization_tenant l ON l.organization_id = ou.organization_id
                                     WHERE ou.user_id = NEW.user_id AND l.tenant_id = NEW.tenant_id) THEN
        RAISE EXCEPTION 'a member of a tenant is a user of the tenant or of its organization'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'membership_user_of_the_organization';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEW;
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
    FOREACH tab IN ARRAY ARRAY['limit_rule', 'identity_mapping', 'virtual_key', 'virtual_key_directory',
                               'role_assignment', 'idempotency_key', 'support_action', 'membership_role',
                               'membership', 'membership_directory', 'app_user', 'service_account', 'tenant_role',
                               'outbox_dead_letter', 'event_destination', 'event_destination_directory',
                               'tenant_data_key', 'provider_credential', 'model_tenant_grant',
                               'tenant_model_restriction', 'metadata_key_policy', 'tenant_price_rate',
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

-- 8. Every tenant has an organization: checked when the transaction that creates the tenant commits.
CREATE FUNCTION pandokos.tenant_has_organization() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_linked   boolean;
BEGIN
    v_linked := EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = NEW.id);
    PERFORM pandokos.definer_settings_restore(v_settings);
    IF NOT v_linked THEN
        RAISE EXCEPTION 'a tenant belongs to an organization'
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'tenant_organization', TABLE = 'tenant', SCHEMA = 'pandokos';
    END IF;
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_has_organization() FROM PUBLIC;
CREATE CONSTRAINT TRIGGER tenant_organization AFTER INSERT ON pandokos.tenant
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION pandokos.tenant_has_organization();

-- 9. The counts of a cell pinned to one tenant: a cell is pinned to an organization.
DROP FUNCTION pandokos.cell_other_tenants(uuid);
DROP FUNCTION pandokos.cell_organization_of(uuid);
