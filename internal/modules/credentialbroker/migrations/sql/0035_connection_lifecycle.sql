-- pandokos:compatible-from 27
-- Records of calls read by time; a stop of a connection from outside the tenant; the connections of the
-- tenants of an organization that use one of its OAuth applications.

CREATE INDEX connection_call_started_idx ON pandokos.connection_call (tenant_id, started_at, id);

ALTER TABLE pandokos.connection
    ADD COLUMN stopped_by text,
    ADD COLUMN stopped_reason text,
    ADD COLUMN stopped_at timestamptz,
    ADD CONSTRAINT connection_stopped CHECK (
        (stopped_by IS NULL) = (stopped_reason IS NULL)
        AND (stopped_by IS NULL) = (stopped_at IS NULL)
        AND (stopped_by IS NULL OR (NOT enabled
                                    AND stopped_by IN ('platform', 'organization')
                                    AND char_length(stopped_reason) BETWEEN 1 AND 500)));
GRANT UPDATE (stopped_by, stopped_reason, stopped_at) ON pandokos.connection TO pandokos_admin;

CREATE FUNCTION pandokos.organization_oauth_application_connections(
        p_application_id uuid, p_after_tenant uuid, p_after_connection uuid, p_limit integer)
    RETURNS TABLE (tenant_id uuid, connection_id uuid, connection_name text, enabled boolean, consented boolean)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_org      uuid;
    v_version  integer;
    v_left     integer := LEAST(GREATEST(COALESCE(p_limit, 0), 0), 201);
    t          uuid;
    r          record;
BEGIN
    IF (SELECT pandokos.organization_scope()) THEN
        v_org := pandokos.current_organization_id();
        SELECT a.version INTO v_version FROM pandokos.organization_oauth_application a
         WHERE a.id = p_application_id AND a.organization_id = v_org;
    END IF;
    IF v_version IS NOT NULL THEN
        FOR t IN SELECT l.tenant_id FROM pandokos.organization_tenant_links(v_org) l
                  WHERE p_after_tenant IS NULL OR l.tenant_id >= p_after_tenant
                  ORDER BY l.tenant_id LOOP
            EXIT WHEN v_left <= 0;
            PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
            FOR r IN SELECT c.id, c.name, c.enabled,
                            EXISTS (SELECT 1 FROM pandokos.connection_grant g
                                     WHERE g.tenant_id = c.tenant_id AND g.connection_id = c.id
                                       AND g.settings_version = c.settings_version
                                       AND g.application_version = v_version
                                       AND (g.refresh_id IS NOT NULL
                                            OR (g.access_id IS NOT NULL AND g.access_expires_at > pg_catalog.now()))) AS consented
                       FROM pandokos.connection c
                      WHERE c.tenant_id = t AND c.application_id = p_application_id
                        AND (p_after_tenant IS NULL OR t > p_after_tenant
                             OR p_after_connection IS NULL OR c.id > p_after_connection)
                      ORDER BY c.id LIMIT v_left LOOP
                tenant_id := t; connection_id := r.id; connection_name := r.name;
                enabled := r.enabled; consented := r.consented;
                RETURN NEXT;
                v_left := v_left - 1;
            END LOOP;
        END LOOP;
    END IF;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_oauth_application_connections(uuid, uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_oauth_application_connections(uuid, uuid, uuid, integer)
    TO pandokos_admin;
