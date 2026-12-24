-- pandokos:compatible-from 38
-- The gateway protects calls: two settings of a policy, a notification of every change of a policy or a binding,
-- what the role of the gateway may reach of the module, and the two functions that write its rows of the audit
-- log. Additive: a binary of an earlier release knows none of these tables and leaves the new columns at their
-- defaults.

-- "analyse" is a reserved word of PostgreSQL: a statement that names the column quotes it.
ALTER TABLE pandokos.pseudonymization_policy
    ADD COLUMN "analyse" text NOT NULL DEFAULT 'all'
        CONSTRAINT pseudonymization_policy_analyse_valid CHECK ("analyse" IN ('all', 'marked')),
    ADD COLUMN scope_required boolean NOT NULL DEFAULT false;

GRANT UPDATE ("analyse", scope_required) ON pandokos.pseudonymization_policy TO pandokos_admin;
GRANT SELECT ("analyse", scope_required) ON pandokos.pseudonymization_policy TO pandokos_worker;

-- A gateway keeps the policy of an account for a time: every change of a policy or a binding tells the processes.
CREATE FUNCTION pandokos.pseudonymization_policy_changed() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'pseudonymization:' || OLD.tenant_id::text);
    ELSE
        PERFORM pg_catalog.pg_notify('pandokos_cache', 'pseudonymization:' || NEW.tenant_id::text);
    END IF;
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_policy_changed() FROM PUBLIC;

CREATE TRIGGER pseudonymization_policy_changed AFTER INSERT OR UPDATE OR DELETE ON pandokos.pseudonymization_policy
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_policy_changed();
CREATE TRIGGER pseudonymization_binding_changed AFTER INSERT OR UPDATE OR DELETE ON pandokos.pseudonymization_binding
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_policy_changed();

-- The days on which an account sent unprotected text to a model that its policy exempts, one row for each. It says
-- whether the row of the audit log for that day is written.
CREATE TABLE pandokos.pseudonymization_exempt_day (
    tenant_id uuid NOT NULL,
    account   text NOT NULL,
    provider  text NOT NULL,
    model     text NOT NULL,
    day       date NOT NULL,
    CONSTRAINT pseudonymization_exempt_day_pkey PRIMARY KEY (tenant_id, account, provider, model, day),
    CONSTRAINT pseudonymization_exempt_day_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id)
);

CREATE TRIGGER pseudonymization_exempt_day_tenant_open BEFORE INSERT ON pandokos.pseudonymization_exempt_day
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.pseudonymization_exempt_day ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_exempt_day FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_exempt_day
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT, DELETE ON pandokos.pseudonymization_exempt_day TO pandokos_worker;

-- The role of the gateway reads the policies, the bindings and the vault of its tenant, and writes what protecting a
-- call writes: the settings row and the count of scopes, a new scope, its version and counts, the counters, the new
-- entries, what an entry is taken for and the day of its last use.
GRANT SELECT ON pandokos.pseudonymization_policy TO pandokos_gateway;
GRANT SELECT ON pandokos.pseudonymization_binding TO pandokos_gateway;
GRANT SELECT, INSERT ON pandokos.pseudonymization_settings TO pandokos_gateway;
GRANT UPDATE (scopes, updated_at) ON pandokos.pseudonymization_settings TO pandokos_gateway;
GRANT SELECT, INSERT ON pandokos.pseudonymization_scope TO pandokos_gateway;
GRANT UPDATE (name, name_lookup, version, entries, people) ON pandokos.pseudonymization_scope TO pandokos_gateway;
GRANT SELECT, INSERT ON pandokos.pseudonymization_counter TO pandokos_gateway;
GRANT UPDATE (last) ON pandokos.pseudonymization_counter TO pandokos_gateway;
GRANT SELECT, INSERT ON pandokos.pseudonymization_entry TO pandokos_gateway;
GRANT UPDATE (alias_of, last_used_on) ON pandokos.pseudonymization_entry TO pandokos_gateway;
-- The one deletion of the gateway: past their bound, the entries of token-shaped input give way to newer ones.
-- Row security keeps it to the tenant of the session, and this policy to that kind.
GRANT DELETE ON pandokos.pseudonymization_entry TO pandokos_gateway;
CREATE POLICY pseudonymization_entry_gateway_delete ON pandokos.pseudonymization_entry
    AS RESTRICTIVE FOR DELETE TO pandokos_gateway
    USING (kind = 'text');
GRANT SELECT ON pandokos.pseudonymization_person TO pandokos_gateway;
GRANT SELECT ON pandokos.pseudonymization_person_entry TO pandokos_gateway;

-- The role of the gateway cannot write the audit log. The two functions below write one row of the chain of a tenant
-- with the rights of their owner, as the record of a failed authentication does. The tenant given must be that of the
-- session (the setting that row security reads), and no other check of the tenant is made: a session of a tenant
-- writes rows of that tenant only. They take no value of a person: tokens have the form of a token.
CREATE FUNCTION pandokos.pseudonymization_record_gateway_restoration(p_tenant uuid, p_request_id text, p_account text,
                                                                     p_scope uuid, p_operation text, p_tokens text[])
    RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_tenant IS NULL OR p_tenant IS DISTINCT FROM pandokos.current_tenant_id()
       OR p_request_id IS NULL OR p_request_id !~ '^[A-Za-z0-9._-]{1,128}$'
       OR p_account IS NULL OR p_account !~ '^[A-Za-z0-9._:-]{1,128}$'
       OR p_operation IS NULL OR p_operation !~ '^[a-z][a-z_.]{0,63}$'
       OR p_tokens IS NULL OR pg_catalog.cardinality(p_tokens) NOT BETWEEN 1 AND 200
       OR EXISTS (SELECT 1 FROM pg_catalog.unnest(p_tokens) AS t(token)
                   WHERE t.token IS NULL OR pg_catalog.length(t.token) > 120
                      OR t.token !~ '^<[A-Z]{2,16}_[1-9][0-9]{0,5}(:[A-Z]{2,16}_[1-9][0-9]{0,5})?( [A-Z]{2,16}_[1-9][0-9]{0,5}){0,7}>$') THEN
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
REVOKE ALL ON FUNCTION pandokos.pseudonymization_record_gateway_restoration(uuid, text, text, uuid, text, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.pseudonymization_record_gateway_restoration(uuid, text, text, uuid, text, text[]) TO pandokos_gateway;

-- True when this call wrote the row of the day; the row of the day and that of the log are written together.
CREATE FUNCTION pandokos.pseudonymization_record_exempt_traffic(p_tenant uuid, p_account text, p_provider text,
                                                                p_model text, p_day date)
    RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
BEGIN
    IF p_tenant IS NULL OR p_tenant IS DISTINCT FROM pandokos.current_tenant_id()
       OR p_account IS NULL OR p_account !~ '^[A-Za-z0-9._:-]{1,128}$'
       OR p_provider IS NULL OR p_provider !~ '^[a-z][a-z0-9-]{0,62}$'
       OR p_model IS NULL OR p_model !~ '^[A-Za-z0-9][A-Za-z0-9._:@/+-]{0,127}$'
       OR p_day IS NULL
       OR p_day NOT BETWEEN (pg_catalog.timezone('UTC', pg_catalog.now()))::date - 2
                        AND (pg_catalog.timezone('UTC', pg_catalog.now()))::date + 2 THEN
        RAISE EXCEPTION 'invalid exempt traffic record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.pseudonymization_exempt_day (tenant_id, account, provider, model, day)
    VALUES (p_tenant, p_account, p_provider, p_model, p_day)
        ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n > 0 THEN
        INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_id, action, resource_type, resource_id,
                                          outcome, detail)
        VALUES (p_tenant, 'service_account', p_account, 'pseudonymization.exempt_traffic', 'service_account', p_account,
                'success', pg_catalog.jsonb_build_object('provider', p_provider, 'model', p_model,
                                                         'day', pg_catalog.to_char(p_day, 'YYYY-MM-DD')));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n > 0;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_record_exempt_traffic(uuid, text, text, text, date) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.pseudonymization_record_exempt_traffic(uuid, text, text, text, date) TO pandokos_gateway;
