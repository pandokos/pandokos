-- pandokos:compatible-from 48
-- The worker's job also deletes the started consents past their time, with their sealed verifier: their return is that of
-- an unknown state already. The function keeps its signature and its rights, and does not count them.
CREATE OR REPLACE FUNCTION pandokos.connection_hygiene() RETURNS TABLE (revocations bigint, grants bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_count    bigint;
    t          uuid;
BEGIN
    revocations := 0;
    grants := 0;
    FOR t IN SELECT x FROM pandokos.oauth_application_tenants() x LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        DELETE FROM pandokos.connection_revocation r WHERE r.created_at < pg_catalog.now() - interval '15 minutes';
        GET DIAGNOSTICS v_count = ROW_COUNT;
        revocations := revocations + v_count;
        DELETE FROM pandokos.connection_consent s WHERE s.expires_at < pg_catalog.now();
        DELETE FROM pandokos.connection_grant g USING pandokos.connection c, pandokos.organization_oauth_application a
         WHERE c.tenant_id = g.tenant_id AND c.id = g.connection_id AND a.id = c.application_id
           AND g.application_version IS DISTINCT FROM a.version;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        grants := grants + v_count;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEXT;
END
$$;
