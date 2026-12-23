-- pandokos:compatible-from 27
-- 0037_application_connections: the list of the connections that use an OAuth application of an organization counts a
-- consent whose access token has no expiry as usable, as the tenant's own view and its calls do (finding F-44). It
-- replaces the body of one function of 0035, with the same signature and grants, and nothing else.

CREATE OR REPLACE FUNCTION pandokos.organization_oauth_application_connections(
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
                                            OR (g.access_id IS NOT NULL
                                                AND (g.access_expires_at IS NULL
                                                     OR g.access_expires_at > pg_catalog.now())))) AS consented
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
