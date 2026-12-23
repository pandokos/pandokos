-- pandokos:compatible-from 27
-- The brokered call (sprint 15.2): the record of each call, and the notifications that let every instance forget
-- a connection that changed. Additive: a binary of the previous release ignores the table and knows the payload.

CREATE TABLE pandokos.connection_call (
    tenant_id       uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    started_at      timestamptz NOT NULL DEFAULT now(),
    request_id      text        NOT NULL,
    connection_id   uuid        NOT NULL,
    connection_name text        NOT NULL,
    actor_id        text        NOT NULL,
    actor_name      text        NOT NULL,
    key_id          text        NOT NULL,
    method          text        NOT NULL,
    CONSTRAINT connection_call_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_call_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_call_request_id_format CHECK (request_id ~ '^[0-9a-f]{32}$'),
    CONSTRAINT connection_call_method_valid
        CHECK (method IN ('GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS')),
    CONSTRAINT connection_call_text_lengths CHECK (char_length(connection_name) BETWEEN 1 AND 63
        AND char_length(actor_id) BETWEEN 1 AND 128 AND char_length(actor_name) <= 255
        AND char_length(key_id) <= 128)
);
CREATE INDEX connection_call_request_idx ON pandokos.connection_call (tenant_id, request_id);

CREATE TRIGGER connection_call_tenant_open BEFORE INSERT ON pandokos.connection_call
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.connection_call ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_call FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_call
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT INSERT (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
    ON pandokos.connection_call TO pandokos_gateway;
GRANT SELECT ON pandokos.connection_call TO pandokos_admin, pandokos_worker;
GRANT DELETE ON pandokos.connection_call TO pandokos_worker;

-- Every change of a connection, of its credential or of its access tells the instances that vault data of the
-- tenant changed: the payload the caches of every release know.
CREATE TRIGGER connection_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
CREATE TRIGGER connection_credential_notify AFTER INSERT OR DELETE ON pandokos.connection_credential
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
CREATE TRIGGER connection_service_account_notify AFTER INSERT OR DELETE ON pandokos.connection_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
