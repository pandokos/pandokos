ALTER TABLE pandokos.usage_record ADD COLUMN next_probe text;
ALTER TABLE pandokos.tenant ADD COLUMN next_probe_flag boolean NOT NULL DEFAULT false;
CREATE TABLE pandokos.next_probe (
    tenant_id uuid NOT NULL,
    id        uuid NOT NULL DEFAULT pandokos.uuid_v7(),
    note      text NOT NULL,
    CONSTRAINT next_probe_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT next_probe_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id)
);
ALTER TABLE pandokos.next_probe ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.next_probe FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.next_probe
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
CREATE TRIGGER next_probe_tenant_open BEFORE INSERT ON pandokos.next_probe
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
GRANT SELECT ON pandokos.next_probe TO pandokos_admin;
