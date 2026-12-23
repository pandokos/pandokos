-- pandokos:compatible-from 27
-- Renewing credentials (sprint 15.3): the members of a client-credentials connection, what the broker obtains for
-- it and the event of a renewal that failed. Additive: a binary of the previous release reads and writes the
-- static types as before, and ignores the new table.

ALTER TABLE pandokos.connection
    ADD COLUMN token_url text, ADD COLUMN client_id text, ADD COLUMN client_auth text,
    ADD COLUMN scopes text[] NOT NULL DEFAULT '{}',
    ADD COLUMN settings_version integer NOT NULL DEFAULT 1,
    DROP CONSTRAINT connection_scheme_valid,
    ADD CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic',
        'oauth2_client_credentials')),
    DROP CONSTRAINT connection_scheme_members,
    ADD CONSTRAINT connection_scheme_members CHECK (
        (header_name IS NOT NULL) = (scheme = 'api_key_header') AND (username IS NOT NULL) = (scheme = 'basic')
        AND (token_url IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (client_id IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (client_auth IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (scheme = 'oauth2_client_credentials' OR cardinality(scopes) = 0)),
    ADD CONSTRAINT connection_oauth_valid CHECK (
        (client_auth IS NULL OR client_auth IN ('basic', 'post'))
        AND (client_id IS NULL OR (octet_length(client_id) BETWEEN 1 AND 512 AND client_id ~ '^[\x20-\x7e]+$'))
        AND (token_url IS NULL OR (octet_length(token_url) <= 2048 AND token_url ~ '^https?://[^?#@\s]+$'
                                   AND (private OR token_url LIKE 'https://%')))
        AND cardinality(scopes) <= 64 AND array_position(scopes, NULL) IS NULL);
GRANT INSERT (token_url, client_id, client_auth, scopes), UPDATE (token_url, client_id, client_auth, scopes)
    ON pandokos.connection TO pandokos_admin;

-- What a stored client secret belongs to never changes while it exists. The settings version, which no role
-- writes, grows with every change of what a token is obtained for: the destination, the presentation, the client
-- and the scopes, which are a set: their order alone changes nothing.
CREATE OR REPLACE FUNCTION pandokos.connection_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_secret boolean := (NEW.base_url, NEW.private, NEW.scheme, NEW.header_name, NEW.username, NEW.token_url,
                         NEW.client_id, NEW.client_auth)
        IS DISTINCT FROM (OLD.base_url, OLD.private, OLD.scheme, OLD.header_name, OLD.username, OLD.token_url,
                          OLD.client_id, OLD.client_auth);
    v_grant  boolean := v_secret OR NOT (NEW.scopes <@ OLD.scopes AND NEW.scopes @> OLD.scopes);
BEGIN
    IF NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'the name of a connection is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF v_secret AND EXISTS (SELECT 1 FROM pandokos.connection_credential c
                             WHERE c.tenant_id = OLD.tenant_id AND c.connection_id = OLD.id) THEN
        RAISE EXCEPTION 'the destination of a connection cannot change while its credential is stored'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_credential_bound';
    END IF;
    NEW.settings_version := OLD.settings_version + v_grant::integer;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.connection_credential_parent() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    seen record;
    held record;
BEGIN
    SELECT base_url, private, scheme, header_name, username, token_url, client_id, client_auth INTO seen
      FROM pandokos.connection WHERE tenant_id = NEW.tenant_id AND id = NEW.connection_id;
    SELECT base_url, private, scheme, header_name, username, token_url, client_id, client_auth INTO held
      FROM pandokos.connection WHERE tenant_id = NEW.tenant_id AND id = NEW.connection_id
       FOR NO KEY UPDATE;
    IF held IS DISTINCT FROM seen THEN
        RAISE EXCEPTION 'the destination of the connection changed while its credential was written'
            USING ERRCODE = 'serialization_failure';
    END IF;
    RETURN NEW;
END
$$;

-- What the broker obtained for a connection, for one version of its settings: the sealed access token, the last
-- failure, and the lease of the instance that is renewing it.
CREATE TABLE pandokos.connection_grant (
    tenant_id          uuid        NOT NULL,
    connection_id      uuid        NOT NULL,
    settings_version   integer     NOT NULL,
    key_version        integer,
    access_id          uuid,
    access_sealed      bytea,
    access_obtained_at timestamptz,
    access_expires_at  timestamptz,
    scope              text        NOT NULL DEFAULT '',
    failure            text        NOT NULL DEFAULT '',
    failed_at          timestamptz,
    failures           integer     NOT NULL DEFAULT 0,
    retry_at           timestamptz,
    lease_token        uuid,
    lease_until        timestamptz,
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_grant_pkey PRIMARY KEY (tenant_id, connection_id),
    CONSTRAINT connection_grant_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_grant_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_grant_access CHECK ((access_id IS NULL) = (access_sealed IS NULL)
        AND (access_id IS NULL) = (access_obtained_at IS NULL)
        AND (access_id IS NOT NULL OR access_expires_at IS NULL)),
    CONSTRAINT connection_grant_key CHECK ((key_version IS NOT NULL) = (access_id IS NOT NULL)),
    CONSTRAINT connection_grant_failure CHECK (failure IN ('', 'invalid_client', 'refused', 'status',
        'unreachable', 'answer', 'egress') AND (failure = '') = (failed_at IS NULL) AND failures >= 0),
    CONSTRAINT connection_grant_lease CHECK ((lease_token IS NULL) = (lease_until IS NULL)),
    CONSTRAINT connection_grant_scope CHECK (octet_length(scope) <= 16384)
);

CREATE TRIGGER connection_grant_tenant_open BEFORE INSERT ON pandokos.connection_grant
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.connection_grant ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_grant FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_grant
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT, INSERT, UPDATE, DELETE ON pandokos.connection_grant TO pandokos_gateway;
GRANT SELECT (tenant_id, connection_id, settings_version, key_version, access_id, access_obtained_at,
              access_expires_at, scope, failure, failed_at, failures, retry_at, lease_token, lease_until, updated_at)
    ON pandokos.connection_grant TO pandokos_admin;
GRANT UPDATE (failure, failed_at, failures, retry_at) ON pandokos.connection_grant TO pandokos_admin;
GRANT DELETE ON pandokos.connection_grant TO pandokos_admin;

-- A grant obtained for other settings is discarded with the change. Only the administration updates a
-- connection, and it holds delete on the grant.
CREATE FUNCTION pandokos.connection_settings_changed() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    DELETE FROM pandokos.connection_grant WHERE tenant_id = NEW.tenant_id AND connection_id = NEW.id;
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_settings_changed() FROM PUBLIC;
CREATE TRIGGER connection_settings_changed AFTER UPDATE ON pandokos.connection
    FOR EACH ROW WHEN (NEW.settings_version <> OLD.settings_version)
    EXECUTE FUNCTION pandokos.connection_settings_changed();

-- A client that the provider refuses is an event of the tenant, written once for each passage to that reason. The
-- function writes the log as its owner, for the tenant of the row only.
CREATE FUNCTION pandokos.connection_grant_event() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', NEW.tenant_id::text, true);
    INSERT INTO pandokos.outbox_event (tenant_id, seq, id, type, subject, occurred_at, data)
    SELECT NEW.tenant_id, pandokos.outbox_seq_reserve(NEW.tenant_id, 1) + 1, pandokos.uuid_v7(),
           'io.pandokos.connection.renewal_failed.v1', c.id::text, NEW.failed_at,
           pg_catalog.jsonb_build_object(
               'connection_id', c.id,
               'connection_name', c.name,
               'grant', 'client_credentials',
               'reason', NEW.failure,
               'failed_at', pandokos.rfc3339(NEW.failed_at))
      FROM pandokos.connection c
     WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.connection_id;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_grant_event() FROM PUBLIC;
CREATE TRIGGER connection_grant_event AFTER UPDATE OF failure ON pandokos.connection_grant
    FOR EACH ROW WHEN (NEW.failure IN ('invalid_client', 'refused') AND NEW.failure IS DISTINCT FROM OLD.failure)
    EXECUTE FUNCTION pandokos.connection_grant_event();

-- A grant that is deleted leaves the caches of every instance; a renewal notifies nothing.
CREATE TRIGGER connection_grant_notify AFTER DELETE ON pandokos.connection_grant
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
