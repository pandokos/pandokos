-- pandokos:compatible-from 38
-- The export of the text of protected calls: where a tenant sends it, and the destination that an organization
-- gives its tenants. Off until a tenant turns it on. Additive: a binary of an earlier release exports nothing and
-- leaves the new columns at their defaults.

-- The headers are secrets. Those of a tenant are sealed under its data key, in a domain of their own; the
-- administration writes them and does not read them back, and the worker does not read them.
ALTER TABLE pandokos.pseudonymization_settings
    ADD COLUMN export_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN export_endpoint text,
    ADD COLUMN export_headers bytea,
    ADD COLUMN export_headers_key_version integer,
    ADD CONSTRAINT pseudonymization_settings_export_endpoint_length CHECK (octet_length(export_endpoint) BETWEEN 1 AND 2048),
    ADD CONSTRAINT pseudonymization_settings_export_headers_whole
        CHECK ((export_headers IS NULL) = (export_headers_key_version IS NULL)),
    ADD CONSTRAINT pseudonymization_settings_export_headers_endpoint
        CHECK (export_headers IS NULL OR export_endpoint IS NOT NULL);

REVOKE SELECT ON pandokos.pseudonymization_settings FROM pandokos_admin;
GRANT SELECT (tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version,
              updated_at, export_enabled, export_endpoint, export_headers_key_version)
    ON pandokos.pseudonymization_settings TO pandokos_admin;
-- The worker reads the retention of a tenant and removes the row with the tenant.
REVOKE SELECT ON pandokos.pseudonymization_settings FROM pandokos_worker;
GRANT SELECT (tenant_id, default_restore, default_similar_words, unused_retention_days, scopes, name_key_version)
    ON pandokos.pseudonymization_settings TO pandokos_worker;
GRANT UPDATE (export_enabled, export_endpoint, export_headers, export_headers_key_version)
    ON pandokos.pseudonymization_settings TO pandokos_admin;

-- A change of the export tells the processes, with the notification of a change of a policy. The count of scopes,
-- which the gateway writes in this row, tells nothing.
CREATE TRIGGER pseudonymization_export_inserted AFTER INSERT ON pandokos.pseudonymization_settings
    FOR EACH ROW WHEN (NEW.export_enabled)
    EXECUTE FUNCTION pandokos.pseudonymization_policy_changed();
CREATE TRIGGER pseudonymization_export_updated AFTER UPDATE ON pandokos.pseudonymization_settings
    -- Written as three conditions: PostgreSQL turns a comparison of two rows into nested ones, which a dump writes in
    -- a form that reads back flat, and the dump of a restored database then differs from that of its source.
    FOR EACH ROW WHEN (OLD.export_enabled IS DISTINCT FROM NEW.export_enabled
                       OR OLD.export_endpoint IS DISTINCT FROM NEW.export_endpoint
                       OR OLD.export_headers IS DISTINCT FROM NEW.export_headers)
    EXECUTE FUNCTION pandokos.pseudonymization_policy_changed();
CREATE TRIGGER pseudonymization_export_deleted AFTER DELETE ON pandokos.pseudonymization_settings
    FOR EACH ROW WHEN (OLD.export_enabled)
    EXECUTE FUNCTION pandokos.pseudonymization_policy_changed();

-- The destination of an organization. Its headers are the record of the same identifier among the secrets of the
-- organization, sealed under the organization's key: the deletion of the record, and so the erasure of the
-- organization, removes this row.
CREATE TABLE pandokos.pseudonymization_organization_export (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL,
    endpoint        text        NOT NULL,
    headers_set     boolean     NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_organization_export_pkey PRIMARY KEY (organization_id),
    CONSTRAINT pseudonymization_organization_export_organization_fkey FOREIGN KEY (organization_id)
        REFERENCES pandokos.organization (id),
    CONSTRAINT pseudonymization_organization_export_secret_fkey FOREIGN KEY (organization_id, id)
        REFERENCES pandokos.organization_secret (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_organization_export_endpoint_length CHECK (octet_length(endpoint) BETWEEN 1 AND 2048)
);

ALTER TABLE pandokos.pseudonymization_organization_export ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_organization_export FORCE ROW LEVEL SECURITY;
CREATE POLICY pseudonymization_organization_export_owner ON pandokos.pseudonymization_organization_export
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.pseudonymization_organization_export
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope())
           AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope())
                AND organization_id = (SELECT pandokos.current_organization_id()));
-- A tenant reads the destination of its own organization.
CREATE POLICY tenant_reads ON pandokos.pseudonymization_organization_export
    FOR SELECT TO pandokos_gateway, pandokos_admin
    USING (organization_id = (SELECT pandokos.tenant_organization_id()));

GRANT SELECT ON pandokos.pseudonymization_organization_export TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, id, endpoint, headers_set), UPDATE (endpoint, headers_set, updated_at), DELETE
    ON pandokos.pseudonymization_organization_export TO pandokos_admin;

-- A change of the destination of an organization tells the processes about each of its tenants.
CREATE FUNCTION pandokos.pseudonymization_organization_export_changed() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_org := OLD.organization_id;
    ELSE
        v_org := NEW.organization_id;
    END IF;
    PERFORM pg_catalog.pg_notify('pandokos_cache', 'pseudonymization:' || l.tenant_id::text)
       FROM pandokos.organization_tenant_links(v_org) l;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_organization_export_changed() FROM PUBLIC;
CREATE TRIGGER pseudonymization_organization_export_changed
    AFTER INSERT OR UPDATE OR DELETE ON pandokos.pseudonymization_organization_export
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_organization_export_changed();
