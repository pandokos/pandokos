-- pandokos:compatible-from 20
CREATE TABLE pandokos.probe_item (
    tenant_id   uuid NOT NULL,
    id          uuid NOT NULL DEFAULT pandokos.uuid_v7(),
    note        text NOT NULL,
    sealed      bytea,
    key_version integer,
    CONSTRAINT probe_item_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT probe_item_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id)
);
ALTER TABLE pandokos.probe_item ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.probe_item FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.probe_item
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
CREATE TRIGGER probe_item_tenant_open BEFORE INSERT ON pandokos.probe_item
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
GRANT SELECT, INSERT, DELETE ON pandokos.probe_item TO pandokos_gateway, pandokos_admin, pandokos_worker;
