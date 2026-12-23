-- pandokos:compatible-from 27
-- 0033_organization_secrets: the secrets of an organization that a module owns, sealed under the organization's
-- key (ADR 0090), and their place in the retirement of a key version and in the erasure of an organization.
-- The kernel names this one table and no module; the purpose of a row says whose it is. Additive: a binary built
-- for schema 27 keeps working (ADR 0082); such a binary never writes a row. Runs in one transaction as
-- pandokos_owner. Every name is schema-qualified.

-- 1. The secrets (organization-scoped table). sealed is under version key_version of the organization's key; the
--    associated data name the purpose and the record, so a value does not open as another's.
CREATE TABLE pandokos.organization_secret (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL,
    purpose         text        NOT NULL,
    sealed          bytea       NOT NULL,
    key_version     integer     NOT NULL,
    set_at          timestamptz NOT NULL DEFAULT now(),
    resealed_at     timestamptz,
    CONSTRAINT organization_secret_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_secret_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_secret_key_fkey FOREIGN KEY (organization_id, key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_secret_purpose_format CHECK (purpose ~ '^[a-z][a-z0-9-]{0,39}/[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT organization_secret_sealed_length CHECK (octet_length(sealed) BETWEEN 34 AND 8300)
);

-- A record keeps its organization, identifier and purpose, which its sealed value is bound to. set_at follows the
-- secret; when the worker seals the same secret again it says so with resealed_at, which the administration cannot
-- write, and nothing else moves.
CREATE FUNCTION pandokos.organization_secret_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.set_at := pg_catalog.now();
        NEW.resealed_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.organization_id <> OLD.organization_id OR NEW.id <> OLD.id OR NEW.purpose <> OLD.purpose THEN
        RAISE EXCEPTION 'organization_id, id and purpose are immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.resealed_at IS NOT DISTINCT FROM OLD.resealed_at AND NEW.sealed IS DISTINCT FROM OLD.sealed THEN
        NEW.set_at := pg_catalog.now();
    ELSE
        NEW.set_at := OLD.set_at;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_secret_guard() FROM PUBLIC;
CREATE TRIGGER organization_secret_guard BEFORE INSERT OR UPDATE ON pandokos.organization_secret
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_secret_guard();

ALTER TABLE pandokos.organization_secret ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_secret FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_secret_owner ON pandokos.organization_secret
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_secret
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

-- The administration writes a secret and never reads it; the worker seals it again. The gateway role holds nothing
-- on the table: it reads one record of its tenant's organization through the function below.
GRANT SELECT (organization_id, id, purpose, key_version, set_at, resealed_at) ON pandokos.organization_secret TO pandokos_admin;
GRANT INSERT (organization_id, id, purpose, sealed, key_version) ON pandokos.organization_secret TO pandokos_admin;
GRANT UPDATE (sealed, key_version) ON pandokos.organization_secret TO pandokos_admin;
GRANT DELETE ON pandokos.organization_secret TO pandokos_admin;
GRANT SELECT ON pandokos.organization_secret TO pandokos_worker;
GRANT UPDATE (sealed, key_version, resealed_at) ON pandokos.organization_secret TO pandokos_worker;

-- The worker records in the organization's log that it sealed a secret again.
CREATE POLICY organization_audit_event_secret_reseal_insert ON pandokos.organization_audit_event
    FOR INSERT TO pandokos_worker
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id())
                AND action = 'organization_secret.reseal');

-- 2. One record of one purpose, of the organization of the session's tenant and of no other: the session says the
--    tenant, never the caller.
CREATE FUNCTION pandokos.tenant_organization_secret(p_id uuid, p_purpose text)
    RETURNS TABLE (organization_id uuid, key_version integer, sealed bytea)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    t          uuid := pandokos.current_tenant_id();
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION 'tenant_organization_secret needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT s.organization_id, s.key_version, s.sealed
          FROM pandokos.organization_tenant l
          JOIN pandokos.organization_secret s ON s.organization_id = l.organization_id
         WHERE l.tenant_id = t AND s.id = p_id AND s.purpose = p_purpose;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_organization_secret(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_organization_secret(uuid, text) TO pandokos_gateway;

-- 3. Two replaced bodies. The body of migration 0027 of pandokos.organization_kek_retire with one more condition:
--    a retiring version that still seals a module's secret is not retired either.
CREATE OR REPLACE FUNCTION pandokos.organization_kek_retire(p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_kek_retire needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR r IN SELECT k.version FROM pandokos.organization_kek k
              WHERE k.organization_id = p_organization AND k.state = 'retiring' ORDER BY k.version FOR UPDATE LOOP
        IF EXISTS (SELECT 1 FROM pandokos.organization_kek_usage(p_organization) u WHERE u.version = r.version AND u.data_keys > 0) THEN
            CONTINUE;
        END IF;
        IF EXISTS (SELECT 1 FROM pandokos.organization_event_webhook w
                    WHERE w.organization_id = p_organization
                      AND (w.secret_key_version = r.version OR w.previous_secret_key_version = r.version)) THEN
            CONTINUE;
        END IF;
        IF EXISTS (SELECT 1 FROM pandokos.organization_signin_provider p
                    WHERE p.organization_id = p_organization AND p.client_secret_key_version = r.version) THEN
            CONTINUE;
        END IF;
        IF EXISTS (SELECT 1 FROM pandokos.organization_secret s
                    WHERE s.organization_id = p_organization AND s.key_version = r.version) THEN
            CONTINUE;
        END IF;
        UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND version = r.version;
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (p_organization, 'platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        n := n + 1;
    END LOOP;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

-- The body of migration 0027 of pandokos.organization_erase with one more delete: the secrets that modules own go
-- with the other two, before the keys are destroyed. What names them goes by its cascade.
CREATE OR REPLACE FUNCTION pandokos.organization_erase(p_organization uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_versions text[];
    v_keks     integer;
    v_keys     integer;
    v_users    integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_erase needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state INTO v_state FROM pandokos.organization o WHERE o.id = p_organization FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such organization' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_unknown';
    END IF;
    IF v_state <> 'deleting' THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN v_state;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    IF EXISTS (SELECT 1 FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
                WHERE l.organization_id = p_organization AND t.state <> 'deleted') THEN
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 'pending';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    DELETE FROM pandokos.organization_event_webhook WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_signin_provider WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_secret WHERE organization_id = p_organization;
    DELETE FROM pandokos.oidc_login WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.organization_outbox_event WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    DELETE FROM pandokos.organization_outbox_stream WHERE organization_id = p_organization;
    SELECT COALESCE(pg_catalog.array_agg(DISTINCT k.kek_version ORDER BY k.kek_version), '{}') INTO v_versions
      FROM pandokos.organization_kek k WHERE k.organization_id = p_organization AND k.kek_version IS NOT NULL;
    UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND state <> 'retired';
    GET DIAGNOSTICS v_keks = ROW_COUNT;
    DELETE FROM pandokos.identity_mapping WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_issuer WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_key WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_keys = ROW_COUNT;
    DELETE FROM pandokos.organization_service_account WHERE organization_id = p_organization;
    UPDATE pandokos.app_user u SET state = 'disabled', display_name = '', email = ''
      FROM pandokos.organization_user ou WHERE ou.organization_id = p_organization AND ou.user_id = u.id;
    DELETE FROM pandokos.user_session s USING pandokos.organization_user ou
     WHERE ou.organization_id = p_organization AND ou.user_id = s.user_id;
    DELETE FROM pandokos.organization_user_identity WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_local_account WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_users = ROW_COUNT;
    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES (p_organization, 'platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    UPDATE pandokos.organization SET state = 'deleted' WHERE id = p_organization;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN 'erased';
END
$$;
