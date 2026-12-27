-- pandokos:compatible-from 48
-- A change of the ceilings or of the time zone of an organization is told to the caches of its tenants, 'limits:<id>' for
-- each. A change of what holds for every tenant of the installation stays 'limits', and one of a tenant 'limits:<id>'. The
-- function reads the tenants of the organization as its owner: the session that changes a ceiling need not see them.
CREATE OR REPLACE FUNCTION pandokos.notify_limits() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    rec        jsonb;
BEGIN
    IF TG_OP = 'DELETE' THEN
        rec := to_jsonb(OLD);
    ELSE
        rec := to_jsonb(NEW);
    END IF;
    IF rec ->> 'tenant_id' IS NOT NULL THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'limits:' || (rec ->> 'tenant_id'));
    ELSIF rec ->> 'organization_id' IS NOT NULL THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'limits:' || l.tenant_id::text)
           FROM pandokos.organization_tenant_links((rec ->> 'organization_id')::uuid) l;
    ELSE
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'limits');
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
