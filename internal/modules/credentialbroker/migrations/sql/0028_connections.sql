-- pandokos:compatible-from 27
-- Connections of the credential broker (sprint 15.1): the definition of a connection to an external API, its
-- sealed credential and the service accounts it admits. Additive: a binary of the previous release ignores them.

CREATE TABLE pandokos.connection (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    base_url    text        NOT NULL,
    private     boolean     NOT NULL DEFAULT false,
    scheme      text        NOT NULL,
    header_name text,
    username    text,
    enabled     boolean     NOT NULL DEFAULT true,
    use_all     boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_name_key UNIQUE (tenant_id, name),
    CONSTRAINT connection_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT connection_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT connection_base_url_format CHECK (char_length(base_url) <= 2048
        AND base_url ~ '^https?://[a-z0-9._:\[\]-]+(/[A-Za-z0-9._~-]+)*$'),
    CONSTRAINT connection_plain_http_private CHECK (base_url LIKE 'https://%' OR private),
    CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic')),
    CONSTRAINT connection_scheme_members CHECK ((header_name IS NOT NULL) = (scheme = 'api_key_header')
        AND (username IS NOT NULL) = (scheme = 'basic')),
    CONSTRAINT connection_header_name_format CHECK (header_name IS NULL OR header_name ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    CONSTRAINT connection_username_format CHECK (username IS NULL
        OR (char_length(username) BETWEEN 1 AND 255 AND username !~ '[:[:cntrl:]]'))
);

CREATE TABLE pandokos.connection_credential (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL,
    connection_id uuid        NOT NULL,
    key_version   integer     NOT NULL,
    sealed        bytea       NOT NULL,
    fingerprint   text        NOT NULL,
    hint          text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_credential_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_credential_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_credential_connection_key UNIQUE (tenant_id, connection_id),
    CONSTRAINT connection_credential_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_credential_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT connection_credential_sealed_length CHECK (octet_length(sealed) BETWEEN 30 AND 8221),
    CONSTRAINT connection_credential_fingerprint_format CHECK (fingerprint ~ '^[0-9a-f]{32}$'),
    CONSTRAINT connection_credential_hint_length CHECK (char_length(hint) <= 4)
);

CREATE TABLE pandokos.connection_service_account (
    tenant_id          uuid        NOT NULL,
    connection_id      uuid        NOT NULL,
    service_account_id uuid        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_service_account_pkey PRIMARY KEY (tenant_id, connection_id, service_account_id),
    CONSTRAINT connection_service_account_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_service_account_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_service_account_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX connection_service_account_account_idx
    ON pandokos.connection_service_account (tenant_id, service_account_id);

-- A stored credential belongs to the destination and the presentation it was written for: neither changes
-- while it exists. The name of a connection never changes.
CREATE FUNCTION pandokos.connection_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'the name of a connection is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF (NEW.base_url <> OLD.base_url OR NEW.private <> OLD.private OR NEW.scheme <> OLD.scheme
        OR NEW.header_name IS DISTINCT FROM OLD.header_name OR NEW.username IS DISTINCT FROM OLD.username)
       AND EXISTS (SELECT 1 FROM pandokos.connection_credential c
                   WHERE c.tenant_id = OLD.tenant_id AND c.connection_id = OLD.id) THEN
        RAISE EXCEPTION 'the destination of a connection cannot change while its credential is stored'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_credential_bound';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_guard() FROM PUBLIC;

-- The guard above does not see a credential that another transaction is inserting. The insert therefore locks
-- its connection, so that a change of the destination waits and then sees the credential; an insert that waited
-- for such a change is refused, because what it holds was sealed for the destination that was there before.
CREATE FUNCTION pandokos.connection_credential_parent() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    seen record;
    held record;
BEGIN
    SELECT base_url, private, scheme, header_name, username INTO seen FROM pandokos.connection
     WHERE tenant_id = NEW.tenant_id AND id = NEW.connection_id;
    SELECT base_url, private, scheme, header_name, username INTO held FROM pandokos.connection
     WHERE tenant_id = NEW.tenant_id AND id = NEW.connection_id
       FOR NO KEY UPDATE;
    IF held IS DISTINCT FROM seen THEN
        RAISE EXCEPTION 'the destination of the connection changed while its credential was written'
            USING ERRCODE = 'serialization_failure';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_credential_parent() FROM PUBLIC;

CREATE TRIGGER connection_guard BEFORE INSERT OR UPDATE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.row_guard();
CREATE TRIGGER connection_destination BEFORE UPDATE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.connection_guard();
CREATE TRIGGER connection_credential_parent BEFORE INSERT ON pandokos.connection_credential
    FOR EACH ROW EXECUTE FUNCTION pandokos.connection_credential_parent();
CREATE TRIGGER connection_tenant_open BEFORE INSERT ON pandokos.connection
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER connection_credential_tenant_open BEFORE INSERT ON pandokos.connection_credential
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER connection_service_account_tenant_open BEFORE INSERT ON pandokos.connection_service_account
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.connection ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.connection_credential ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_credential FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_credential
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.connection_service_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_service_account FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_service_account
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT ON pandokos.connection TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (tenant_id, name, description, base_url, private, scheme, header_name, username, enabled, use_all)
    ON pandokos.connection TO pandokos_admin;
GRANT UPDATE (description, base_url, private, scheme, header_name, username, enabled, use_all)
    ON pandokos.connection TO pandokos_admin;
GRANT DELETE ON pandokos.connection TO pandokos_admin, pandokos_worker;

GRANT SELECT ON pandokos.connection_credential TO pandokos_gateway;
GRANT SELECT (tenant_id, id, connection_id, key_version, fingerprint, hint, created_at)
    ON pandokos.connection_credential TO pandokos_admin;
GRANT INSERT (tenant_id, id, connection_id, key_version, sealed, fingerprint, hint)
    ON pandokos.connection_credential TO pandokos_admin;
GRANT DELETE ON pandokos.connection_credential TO pandokos_admin;

GRANT SELECT ON pandokos.connection_service_account TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, connection_id, service_account_id) ON pandokos.connection_service_account TO pandokos_admin;
GRANT DELETE ON pandokos.connection_service_account TO pandokos_admin;
