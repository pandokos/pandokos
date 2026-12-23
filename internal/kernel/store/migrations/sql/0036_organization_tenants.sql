-- pandokos:compatible-from 27
-- 0036_organization_tenants: two corrections of the functions by which an organization administers its tenants
-- (issues 198 and 199). It replaces the bodies of three functions of 0021 and nothing else: a binary built for
-- schema 27 calls them as before (ADR 0082). Runs in one transaction as pandokos_owner. Every name is
-- schema-qualified.
--
-- The lock of the organization's row. Whoever writes a row of the organization's audit log holds the head of its
-- chain (audit_seal_organization) and then asks for the row of the organization FOR KEY SHARE, by the foreign key
-- of the row. A transaction that holds the organization FOR UPDATE and writes its own audit row at the end waits
-- for the head, while the other waits for it: a deadlock. FOR NO KEY UPDATE conflicts with itself and with FOR
-- SHARE, so what has to run one at a time still does, and lets FOR KEY SHARE through.

-- 1. The creation of a tenant.
CREATE OR REPLACE FUNCTION pandokos.organization_tenant_create(p_name text, p_display_name text, p_time_zone text,
                                                    p_external_reference text) RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
    v_max      integer;
    v_count    bigint;
    v_tenant   uuid;
BEGIN
    -- The row of the organization is locked first, before the check can lock it for share: two creations at once
    -- queue here instead of each holding a share lock and waiting for the other. NO KEY: see the head of the file.
    SELECT o.max_tenants INTO v_max FROM pandokos.organization o WHERE o.id = pandokos.current_organization_id()
       FOR NO KEY UPDATE;
    v_org := pandokos.organization_tenant_check(NULL);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT pg_catalog.count(*) INTO v_count FROM pandokos.organization_tenant l
      JOIN pandokos.tenant t ON t.id = l.tenant_id
     WHERE l.organization_id = v_org AND t.state <> 'deleted';
    IF v_count >= v_max THEN
        RAISE EXCEPTION 'the organization has its maximum number of tenants' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'organization_max_tenants';
    END IF;
    INSERT INTO pandokos.tenant (name, display_name, time_zone, external_reference)
    VALUES (p_name, p_display_name, p_time_zone, p_external_reference) RETURNING id INTO v_tenant;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES (v_tenant, v_org);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_tenant;
END
$$;

-- 2. The change of state of an organization.
CREATE OR REPLACE FUNCTION pandokos.organization_set_state(p_organization uuid, p_to text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_at       timestamptz;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_set_state needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state, o.state_changed_at INTO v_state, v_at FROM pandokos.organization o WHERE o.id = p_organization
       FOR NO KEY UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such organization' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_unknown';
    END IF;
    IF v_state = p_to THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 0;
    END IF;
    IF (v_state, p_to) NOT IN (('active', 'suspended'), ('suspended', 'active'), ('active', 'deleting'), ('suspended', 'deleting')) THEN
        RAISE EXCEPTION 'invalid organization state transition from % to %', v_state, p_to
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_state';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    IF p_to = 'deleting' AND EXISTS (SELECT 1 FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
                                      WHERE l.organization_id = p_organization AND t.state NOT IN ('deleting', 'deleted')) THEN
        RAISE EXCEPTION 'the organization has tenants that are not being deleted'
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_has_tenants';
    END IF;
    UPDATE pandokos.organization SET state = p_to WHERE id = p_organization;
    IF p_to = 'suspended' THEN
        UPDATE pandokos.tenant t SET state = 'suspended'
         WHERE t.state = 'active'
           AND t.id IN (SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization);
        GET DIAGNOSTICS n = ROW_COUNT;
    ELSIF p_to = 'active' THEN
        UPDATE pandokos.tenant t SET state = 'active'
         WHERE t.state = 'suspended' AND t.state_changed_at = v_at
           AND t.id IN (SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization)
           AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_deletion d WHERE d.tenant_id = t.id);
        GET DIAGNOSTICS n = ROW_COUNT;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

-- 3. Cancels the deletion of a tenant of the organization that has not started; the tenant stays suspended.
--    Answers whether there was a request; a deletion that started is not cancelled, and neither is one that the
--    organization did not request (tenant_suspended_by_platform). The organization's request is the one of a key of
--    the organization, recorded as a service account, or of a person who was a user of the organization when it was
--    made. A user of the platform is recorded with the same type and is none; one that became a user of the
--    organization later (organization_signin_convert) was not one yet.
CREATE OR REPLACE FUNCTION pandokos.organization_tenant_cancel_deletion(p_tenant uuid) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
    v_state    text;
    v_own      boolean;
BEGIN
    v_org := pandokos.organization_tenant_check(p_tenant);
    SELECT d.state,
           d.requested_by_type = 'service_account'
           OR (d.requested_by_type = 'user'
               AND EXISTS (SELECT 1 FROM pandokos.organization_user u
                            WHERE u.organization_id = v_org AND u.user_id::text = d.requested_by_id
                              AND u.created_at <= d.requested_at))
      INTO v_state, v_own FROM pandokos.tenant_deletion d WHERE d.tenant_id = p_tenant FOR UPDATE OF d;
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    IF NOT v_own THEN
        RAISE EXCEPTION 'the deletion of the tenant was requested by the platform' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'tenant_suspended_by_platform';
    END IF;
    IF v_state <> 'scheduled' THEN
        RAISE EXCEPTION 'the deletion of the tenant has started' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_tenant_state';
    END IF;
    DELETE FROM pandokos.tenant_deletion d WHERE d.tenant_id = p_tenant;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN true;
END
$$;
