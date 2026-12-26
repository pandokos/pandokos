-- pandokos:compatible-from 47
-- What the worker needs to say that the certificate authority of an issuer is about to expire: the authorities, and
-- not whose they are. The file adds one function and changes nothing that exists.

-- In platform scope: for each enabled issuer that names certificate authorities, its scope ('platform' or
-- 'organization') and its bundle of certificates, which are public. No identifier, name or address of an issuer or
-- of an organization leaves the function, so what is made of it can be counted and not attributed.
CREATE FUNCTION pandokos.issuer_authority_bundles()
    RETURNS TABLE (scope text, bundle text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'issuer_authority_bundles needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT 'platform'::text, p.client_certificate_authorities
          FROM pandokos.platform_issuer p WHERE p.enabled AND p.client_certificate_authorities <> ''
        UNION ALL
        SELECT 'organization'::text, o.client_certificate_authorities
          FROM pandokos.organization_issuer o WHERE o.enabled AND o.client_certificate_authorities <> '';
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.issuer_authority_bundles() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.issuer_authority_bundles() TO pandokos_worker;
