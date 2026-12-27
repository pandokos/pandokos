-- pandokos:compatible-from 48
-- The function that writes the record of a restoration checks the form of all its tokens with one match instead of one for
-- each: the same tokens are accepted and refused, in less than half of the time. It keeps its signature and its rights.
CREATE OR REPLACE FUNCTION pandokos.pseudonymization_record_gateway_restoration(p_tenant uuid, p_request_id text, p_account text,
                                                                     p_scope uuid, p_operation text, p_tokens text[])
    RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    -- All the tokens in one text, a line each: one match reads them, where one for each token takes most of the time of
    -- this function.
    v_lines    text := pg_catalog.array_to_string(p_tokens, E'\n');
BEGIN
    IF p_tenant IS NULL OR p_tenant IS DISTINCT FROM pandokos.current_tenant_id()
       OR p_request_id IS NULL OR p_request_id !~ '^[A-Za-z0-9._-]{1,128}$'
       OR p_account IS NULL OR p_account !~ '^[A-Za-z0-9._:-]{1,128}$'
       OR p_operation IS NULL OR p_operation !~ '^[a-z][a-z_.]{0,63}$'
       OR p_tokens IS NULL OR pg_catalog.cardinality(p_tokens) NOT BETWEEN 1 AND 200
       OR EXISTS (SELECT 1 FROM pg_catalog.unnest(p_tokens) AS t(token)
                   WHERE t.token IS NULL OR pg_catalog.length(t.token) > 120 OR pg_catalog.strpos(t.token, E'\n') > 0)
       OR v_lines !~ '^<[A-Z]{2,16}_[1-9][0-9]{0,5}(?::[A-Z]{2,16}_[1-9][0-9]{0,5})?(?: [A-Z]{2,16}_[1-9][0-9]{0,5}){0,7}>(?:\n<[A-Z]{2,16}_[1-9][0-9]{0,5}(?::[A-Z]{2,16}_[1-9][0-9]{0,5})?(?: [A-Z]{2,16}_[1-9][0-9]{0,5}){0,7}>)*$' THEN
        RAISE EXCEPTION 'invalid restoration record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_id, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES (p_tenant, 'service_account', p_account, 'pseudonymization.restore_gateway', 'pseudonymization_scope',
            coalesce(p_scope::text, ''), 'success', p_request_id,
            pg_catalog.jsonb_build_object('operation', p_operation, 'tokens', pg_catalog.to_jsonb(p_tokens)));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
