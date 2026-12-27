-- pandokos:compatible-from 48
-- A change of an issuer of an organization, or of an identity that it maps, is told to the caches of the tenant or of the
-- organization that it is about: 'tenant:<id>' or 'organization:<id>'. The triggers are of statements and see no row, but
-- the session says whose rows they are: row-level security lets a session change those of its own tenant or organization
-- and no other. A change made in neither, and any change of the platform's issuers and mappings, stays 'issuers', which
-- is about everybody (ADR 0030).
CREATE OR REPLACE FUNCTION pandokos.notify_issuers() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_tenant       uuid;
    v_organization uuid;
BEGIN
    IF TG_TABLE_NAME = 'identity_mapping' THEN
        v_tenant := pandokos.current_tenant_id();
    END IF;
    IF TG_TABLE_NAME IN ('identity_mapping', 'organization_issuer') AND pandokos.organization_scope() THEN
        v_organization := pandokos.current_organization_id();
    END IF;
    IF v_tenant IS NOT NULL THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'tenant:' || v_tenant::text);
    END IF;
    IF v_organization IS NOT NULL THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'organization:' || v_organization::text);
    END IF;
    IF v_tenant IS NULL AND v_organization IS NULL THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'issuers');
    END IF;
    RETURN NULL;
END
$$;
