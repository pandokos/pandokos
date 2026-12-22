-- pandokos:compatible-from 27
-- OAuth applications of an organization, the consent of a person and the queue of revocations (sprint 15.3).
-- Additive: a binary of the previous release knows no connection of the new type and ignores the new tables.

-- One application is one external API with one set of scopes, registered by the organization and used by every
-- tenant of it. Its client secret is a secret of the organization (organization_secret) under the same id: the
-- deletion of that record deletes the application.
CREATE TABLE pandokos.organization_oauth_application (
    organization_id      uuid        NOT NULL,
    id                   uuid        NOT NULL,
    name                 text        NOT NULL,
    description          text        NOT NULL DEFAULT '',
    base_url             text        NOT NULL,
    authorization_url    text        NOT NULL,
    token_url            text        NOT NULL,
    revocation_url       text,
    client_id            text        NOT NULL,
    client_auth          text        NOT NULL DEFAULT 'basic',
    scopes               text[]      NOT NULL DEFAULT '{}',
    authorization_params jsonb       NOT NULL DEFAULT '{}',
    enabled              boolean     NOT NULL DEFAULT true,
    version              integer     NOT NULL DEFAULT 1,
    client_refused_at    timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_oauth_application_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_oauth_application_id_key UNIQUE (id),
    CONSTRAINT organization_oauth_application_name_key UNIQUE (organization_id, name),
    CONSTRAINT organization_oauth_application_organization_fkey FOREIGN KEY (organization_id)
        REFERENCES pandokos.organization (id),
    CONSTRAINT organization_oauth_application_secret_fkey FOREIGN KEY (organization_id, id)
        REFERENCES pandokos.organization_secret (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT organization_oauth_application_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT organization_oauth_application_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT organization_oauth_application_base_url_format CHECK (char_length(base_url) <= 2048
        AND base_url ~ '^https?://[a-z0-9._:\[\]-]+(/[A-Za-z0-9._~-]+)*$' AND base_url LIKE 'https://%'),
    CONSTRAINT organization_oauth_application_addresses CHECK (
        octet_length(authorization_url) <= 2048 AND authorization_url ~ '^https://[^?#@\s]+$'
        AND octet_length(token_url) <= 2048 AND token_url ~ '^https://[^?#@\s]+$'
        AND (revocation_url IS NULL
             OR (octet_length(revocation_url) <= 2048 AND revocation_url ~ '^https://[^?#@\s]+$'))),
    CONSTRAINT organization_oauth_application_client CHECK (client_auth IN ('basic', 'post')
        AND octet_length(client_id) BETWEEN 1 AND 512 AND client_id ~ '^[\x20-\x7e]+$'),
    CONSTRAINT organization_oauth_application_scopes CHECK (cardinality(scopes) <= 64
        AND array_position(scopes, NULL) IS NULL),
    CONSTRAINT organization_oauth_application_params CHECK (jsonb_typeof(authorization_params) = 'object'
        AND octet_length(authorization_params::text) <= 8192)
);

-- The version, which no role writes, grows with every change of who asks, where, or for what; the scopes are a
-- set. A consent given at another version is not read. The mark of a refused client is written by
-- oauth_application_client alone, which runs as the owner, and is not a change of the definition.
CREATE FUNCTION pandokos.organization_oauth_application_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.organization_id <> OLD.organization_id OR NEW.id <> OLD.id OR NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'the organization, id and name of an application are immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF CURRENT_USER = 'pandokos_owner' AND NEW.client_refused_at IS DISTINCT FROM OLD.client_refused_at THEN
        NEW.version := OLD.version;
        NEW.updated_at := OLD.updated_at;
        RETURN NEW;
    END IF;
    NEW.client_refused_at := OLD.client_refused_at;
    NEW.version := OLD.version + ((NEW.base_url, NEW.authorization_url, NEW.token_url, NEW.revocation_url, NEW.client_id)
            IS DISTINCT FROM (OLD.base_url, OLD.authorization_url, OLD.token_url, OLD.revocation_url, OLD.client_id)
        OR NOT (NEW.scopes <@ OLD.scopes AND NEW.scopes @> OLD.scopes))::integer;
    NEW.updated_at := pg_catalog.now();
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_oauth_application_guard() FROM PUBLIC;
CREATE TRIGGER organization_oauth_application_guard BEFORE UPDATE ON pandokos.organization_oauth_application
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_oauth_application_guard();

ALTER TABLE pandokos.organization_oauth_application ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_oauth_application FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_oauth_application_owner ON pandokos.organization_oauth_application
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_oauth_application
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope())
           AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope())
                AND organization_id = (SELECT pandokos.current_organization_id()));

GRANT SELECT ON pandokos.organization_oauth_application TO pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, id, name, description, base_url, authorization_url, token_url, revocation_url,
              client_id, client_auth, scopes, authorization_params, enabled)
    ON pandokos.organization_oauth_application TO pandokos_admin;
GRANT UPDATE (description, base_url, authorization_url, token_url, revocation_url, client_id, client_auth, scopes,
              authorization_params, enabled)
    ON pandokos.organization_oauth_application TO pandokos_admin;
GRANT DELETE ON pandokos.organization_oauth_application TO pandokos_admin;

-- The gateways drop what they hold of the organization when an application stops, changes or goes.
CREATE TRIGGER organization_oauth_application_changed AFTER UPDATE ON pandokos.organization_oauth_application
    FOR EACH ROW WHEN (NEW.enabled <> OLD.enabled OR NEW.version <> OLD.version)
    EXECUTE FUNCTION pandokos.notify_organization('organization_id');
CREATE TRIGGER organization_oauth_application_deleted AFTER DELETE ON pandokos.organization_oauth_application
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_organization('organization_id');

-- A connection of the new type names an application and has no destination of its own.
ALTER TABLE pandokos.connection
    ADD COLUMN application_id uuid,
    ADD CONSTRAINT connection_application_fkey FOREIGN KEY (application_id)
        REFERENCES pandokos.organization_oauth_application (id),
    ALTER COLUMN base_url DROP NOT NULL,
    DROP CONSTRAINT connection_scheme_valid,
    ADD CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic',
        'oauth2_client_credentials', 'oauth2_authorization_code')),
    ADD CONSTRAINT connection_application_members CHECK (
        (scheme = 'oauth2_authorization_code') = (application_id IS NOT NULL)
        AND (scheme = 'oauth2_authorization_code') = (base_url IS NULL)
        AND (scheme <> 'oauth2_authorization_code' OR NOT private));
GRANT INSERT (application_id), UPDATE (application_id) ON pandokos.connection TO pandokos_admin;

-- A connection names an application of the organization of its tenant only. The foreign key does not see the
-- organization. A session without a tenant writes no connection (row-level security), except a superuser's.
CREATE FUNCTION pandokos.connection_application_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.application_id IS NOT NULL AND pandokos.current_tenant_id() IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_oauth_applications() a WHERE a.id = NEW.application_id) THEN
        RAISE EXCEPTION 'the organization has no such application'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_application_unknown';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_application_guard() FROM PUBLIC;
CREATE TRIGGER connection_application BEFORE INSERT OR UPDATE OF application_id ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.connection_application_guard();

-- The body of migration 0032; another application is another grant.
CREATE OR REPLACE FUNCTION pandokos.connection_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_secret boolean := (NEW.base_url, NEW.private, NEW.scheme, NEW.header_name, NEW.username, NEW.token_url,
                         NEW.client_id, NEW.client_auth)
        IS DISTINCT FROM (OLD.base_url, OLD.private, OLD.scheme, OLD.header_name, OLD.username, OLD.token_url,
                          OLD.client_id, OLD.client_auth);
    v_grant  boolean := v_secret OR NEW.application_id IS DISTINCT FROM OLD.application_id
        OR NOT (NEW.scopes <@ OLD.scopes AND NEW.scopes @> OLD.scopes);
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

-- What the broker obtained for a connection of an application carries the version of the application too.
ALTER TABLE pandokos.connection_grant
    ADD COLUMN application_version integer, ADD COLUMN refresh_id uuid, ADD COLUMN refresh_sealed bytea,
    ADD COLUMN consented_at timestamptz,
    ADD CONSTRAINT connection_grant_refresh CHECK ((refresh_id IS NULL) = (refresh_sealed IS NULL)),
    DROP CONSTRAINT connection_grant_key,
    ADD CONSTRAINT connection_grant_key CHECK ((key_version IS NOT NULL)
        = (refresh_id IS NOT NULL OR access_id IS NOT NULL)),
    DROP CONSTRAINT connection_grant_failure,
    ADD CONSTRAINT connection_grant_failure CHECK (failure IN ('', 'invalid_client', 'refused', 'status',
        'unreachable', 'answer', 'egress', 'invalid_grant', 'expired')
        AND (failure = '') = (failed_at IS NULL) AND failures >= 0);
GRANT SELECT (application_version, refresh_id, consented_at) ON pandokos.connection_grant TO pandokos_admin;

CREATE OR REPLACE FUNCTION pandokos.connection_grant_event() RETURNS trigger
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
           pg_catalog.jsonb_strip_nulls(pg_catalog.jsonb_build_object(
               'connection_id', c.id,
               'connection_name', c.name,
               'application', a.name,
               'grant', CASE c.scheme WHEN 'oauth2_authorization_code' THEN 'authorization_code'
                                      ELSE 'client_credentials' END,
               'reason', NEW.failure,
               'consent_required', c.scheme = 'oauth2_authorization_code'
                                   AND NEW.failure IN ('invalid_grant', 'expired'),
               'failed_at', pandokos.rfc3339(NEW.failed_at)))
      FROM pandokos.connection c
      LEFT JOIN pandokos.organization_oauth_application a ON a.id = c.application_id
     WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.connection_id;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
CREATE OR REPLACE TRIGGER connection_grant_event AFTER UPDATE OF failure ON pandokos.connection_grant
    FOR EACH ROW WHEN (NEW.failure IN ('invalid_client', 'refused', 'invalid_grant', 'expired')
                       AND NEW.failure IS DISTINCT FROM OLD.failure)
    EXECUTE FUNCTION pandokos.connection_grant_event();

-- A grant whose access token is dropped leaves the caches of every instance, as a deleted one does.
CREATE TRIGGER connection_grant_dropped AFTER UPDATE OF access_id ON pandokos.connection_grant
    FOR EACH ROW WHEN (NEW.access_id IS NULL AND OLD.access_id IS NOT NULL)
    EXECUTE FUNCTION pandokos.notify_vault();

-- A consent that was started and has not come back: at most one per connection. The state is kept hashed, the
-- PKCE verifier sealed.
CREATE TABLE pandokos.connection_consent (
    tenant_id           uuid        NOT NULL,
    connection_id       uuid        NOT NULL,
    id                  uuid        NOT NULL,
    settings_version    integer     NOT NULL,
    application_version integer     NOT NULL,
    state_hash          bytea       NOT NULL,
    key_version         integer     NOT NULL,
    verifier_sealed     bytea       NOT NULL,
    redirect_uri        text        NOT NULL,
    return_url          text        NOT NULL DEFAULT '',
    expires_at          timestamptz NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_consent_pkey PRIMARY KEY (tenant_id, connection_id),
    CONSTRAINT connection_consent_state_key UNIQUE (state_hash),
    CONSTRAINT connection_consent_id_key UNIQUE (id),
    CONSTRAINT connection_consent_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_consent_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_consent_state_length CHECK (octet_length(state_hash) = 32),
    CONSTRAINT connection_consent_addresses CHECK (octet_length(redirect_uri) <= 2048
        AND octet_length(return_url) <= 2048)
);

-- A revoked token still to be told to the service. It outlives its connection, not its application.
CREATE TABLE pandokos.connection_revocation (
    tenant_id           uuid        NOT NULL,
    id                  uuid        NOT NULL,
    connection_id       uuid        NOT NULL,
    connection_name     text        NOT NULL,
    application_id      uuid        NOT NULL,
    application_version integer     NOT NULL,
    key_version         integer     NOT NULL,
    token_id            uuid        NOT NULL,
    token_sealed        bytea       NOT NULL,
    refresh             boolean     NOT NULL,
    attempts            integer     NOT NULL DEFAULT 0,
    next_at             timestamptz NOT NULL DEFAULT now(),
    lease_until         timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_revocation_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_revocation_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_revocation_application_fkey FOREIGN KEY (application_id)
        REFERENCES pandokos.organization_oauth_application (id) ON DELETE CASCADE,
    CONSTRAINT connection_revocation_attempts CHECK (attempts BETWEEN 0 AND 3)
);
CREATE INDEX connection_revocation_next_idx ON pandokos.connection_revocation (next_at);

CREATE TRIGGER connection_consent_tenant_open BEFORE INSERT ON pandokos.connection_consent
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER connection_revocation_tenant_open BEFORE INSERT ON pandokos.connection_revocation
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.connection_consent ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_consent FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_consent
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.connection_revocation ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_revocation FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_revocation
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version,
              redirect_uri, return_url, expires_at, created_at)
    ON pandokos.connection_consent TO pandokos_admin;
GRANT INSERT (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version,
              verifier_sealed, redirect_uri, return_url, expires_at)
    ON pandokos.connection_consent TO pandokos_admin;
GRANT DELETE ON pandokos.connection_consent TO pandokos_admin;

GRANT SELECT (tenant_id, id, connection_id, application_id) ON pandokos.connection_revocation TO pandokos_admin;
GRANT DELETE ON pandokos.connection_revocation TO pandokos_admin, pandokos_worker;
GRANT SELECT, DELETE ON pandokos.connection_revocation TO pandokos_gateway;
GRANT UPDATE (attempts, next_at, lease_until) ON pandokos.connection_revocation TO pandokos_gateway;

-- The body of migration 0032; a started consent is void with the grant.
CREATE OR REPLACE FUNCTION pandokos.connection_settings_changed() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    DELETE FROM pandokos.connection_grant WHERE tenant_id = NEW.tenant_id AND connection_id = NEW.id;
    DELETE FROM pandokos.connection_consent WHERE tenant_id = NEW.tenant_id AND connection_id = NEW.id;
    RETURN NULL;
END
$$;

-- What a tenant's session reads of the applications of its organization: these two functions, nothing else.
CREATE FUNCTION pandokos.tenant_oauth_applications()
    RETURNS TABLE (id uuid, name text, description text, base_url text, scopes text[], enabled boolean)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF pandokos.current_tenant_id() IS NULL THEN
        RAISE EXCEPTION 'tenant_oauth_applications needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT a.id, a.name, a.description, a.base_url, a.scopes, a.enabled
          FROM pandokos.organization_oauth_application a
         WHERE a.organization_id = pandokos.tenant_organization_id()
         ORDER BY a.name;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_oauth_applications() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_oauth_applications() TO pandokos_admin;

CREATE FUNCTION pandokos.tenant_oauth_application(p_id uuid)
    RETURNS TABLE (id uuid, name text, enabled boolean, version integer, base_url text, authorization_url text,
                   token_url text, revocation_url text, client_id text, client_auth text, scopes text[],
                   authorization_params jsonb, client_refused boolean)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF pandokos.current_tenant_id() IS NULL THEN
        RAISE EXCEPTION 'tenant_oauth_application needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT a.id, a.name, a.enabled, a.version, a.base_url, a.authorization_url, a.token_url, a.revocation_url,
               a.client_id, a.client_auth, a.scopes, a.authorization_params, a.client_refused_at IS NOT NULL
          FROM pandokos.organization_oauth_application a
         WHERE a.id = p_id AND a.organization_id = pandokos.tenant_organization_id();
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_oauth_application(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_oauth_application(uuid) TO pandokos_admin, pandokos_gateway;

CREATE FUNCTION pandokos.oauth_application_client(p_id uuid, p_refused boolean) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF pandokos.current_tenant_id() IS NULL OR p_id IS NULL OR p_refused IS NULL THEN
        RAISE EXCEPTION 'oauth_application_client needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    UPDATE pandokos.organization_oauth_application a
       SET client_refused_at = CASE WHEN p_refused THEN pg_catalog.now() END
     WHERE a.id = p_id AND a.organization_id = pandokos.tenant_organization_id()
       AND (a.client_refused_at IS NULL) = p_refused;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.oauth_application_client(uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.oauth_application_client(uuid, boolean) TO pandokos_gateway;

-- The tenants that can hold a consent or a queued revocation: those of an organization with an application. The
-- functions that work without a session visit them one by one, in the session of each, so that the two tables
-- keep the one policy of a tenant table.
CREATE FUNCTION pandokos.oauth_application_tenants() RETURNS SETOF uuid
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
AS $$
    SELECT l.tenant_id
      FROM (SELECT DISTINCT a.organization_id FROM pandokos.organization_oauth_application a) o
     CROSS JOIN LATERAL pandokos.organization_tenant_links(o.organization_id) l
$$;
REVOKE ALL ON FUNCTION pandokos.oauth_application_tenants() FROM PUBLIC;

-- The return of a consent arrives with a state and nothing else. The row is found and deleted by one statement.
CREATE FUNCTION pandokos.connection_consent_take(p_state_hash bytea)
    RETURNS TABLE (tenant_id uuid, connection_id uuid, id uuid, settings_version integer, application_version integer,
                   key_version integer, verifier_sealed bytea, redirect_uri text, return_url text, expired boolean,
                   tenant_active boolean)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    t          uuid;
    v_row      pandokos.connection_consent;
BEGIN
    IF p_state_hash IS NULL OR pg_catalog.octet_length(p_state_hash) <> 32 THEN
        RAISE EXCEPTION 'invalid state hash' USING ERRCODE = 'check_violation';
    END IF;
    FOR t IN SELECT x FROM pandokos.oauth_application_tenants() x LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        DELETE FROM pandokos.connection_consent c WHERE c.state_hash = p_state_hash RETURNING c.* INTO v_row;
        CONTINUE WHEN NOT FOUND;
        tenant_id := v_row.tenant_id;
        connection_id := v_row.connection_id;
        id := v_row.id;
        settings_version := v_row.settings_version;
        application_version := v_row.application_version;
        key_version := v_row.key_version;
        verifier_sealed := v_row.verifier_sealed;
        redirect_uri := v_row.redirect_uri;
        return_url := v_row.return_url;
        expired := v_row.expires_at <= pg_catalog.now();
        PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
        tenant_active := EXISTS (SELECT 1 FROM pandokos.tenant x WHERE x.id = t AND x.state = 'active');
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        RETURN NEXT;
        EXIT;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_consent_take(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_consent_take(bytea) TO pandokos_gateway;

-- The row of a completed consent in the tenant's log: the actor is whoever came back with the state.
CREATE FUNCTION pandokos.connection_consent_record(p_connection_id uuid, p_request_id text, p_outcome text,
                                                   p_renewable boolean, p_scope text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_name     text;
BEGIN
    IF p_outcome IS NULL OR p_outcome NOT IN ('connected', 'denied', 'provider_error', 'expired', 'connection_changed',
                                              'exchange_failed', 'unavailable')
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$'
       OR pg_catalog.octet_length(COALESCE(p_scope, '')) > 16384 THEN
        RAISE EXCEPTION 'invalid consent record' USING ERRCODE = 'check_violation';
    END IF;
    SELECT c.name INTO v_name FROM pandokos.connection c
     WHERE c.tenant_id = pandokos.current_tenant_id() AND c.id = p_connection_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such connection' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES ((SELECT pandokos.current_tenant_id()), 'anonymous', 'connection_consent.complete', 'connection',
            p_connection_id::text, CASE p_outcome WHEN 'connected' THEN 'success' ELSE 'failure' END, p_request_id,
            pg_catalog.jsonb_strip_nulls(pg_catalog.jsonb_build_object(
                'name', v_name, 'outcome', p_outcome,
                'renewable', CASE WHEN p_outcome = 'connected' THEN p_renewable END,
                'scopes', CASE WHEN p_outcome = 'connected'
                               THEN pg_catalog.to_jsonb(pg_catalog.string_to_array(NULLIF(p_scope, ''), ' ')) END)));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_consent_record(uuid, text, text, boolean, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_consent_record(uuid, text, text, boolean, text) TO pandokos_gateway;

-- Revoking: the grant and the started consent are deleted, and the sealed token moves to the queue, because the
-- administration cannot open it. NULL when there was neither, or the connection names no application.
CREATE FUNCTION pandokos.connection_grant_revoke(p_connection_id uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings   text[] := pandokos.definer_settings_off();
    v_connection pandokos.connection;
    v_grant      pandokos.connection_grant;
    v_app        record;
    v_consent    bigint;
    v_out        text := 'nothing_to_revoke';
BEGIN
    IF pandokos.current_tenant_id() IS NULL THEN
        RAISE EXCEPTION 'connection_grant_revoke needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT c.* INTO v_connection FROM pandokos.connection c
     WHERE c.tenant_id = pandokos.current_tenant_id() AND c.id = p_connection_id;
    IF v_connection.application_id IS NULL THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NULL;
    END IF;
    SELECT g.* INTO v_grant FROM pandokos.connection_grant g
     WHERE g.tenant_id = v_connection.tenant_id AND g.connection_id = v_connection.id FOR UPDATE;
    DELETE FROM pandokos.connection_grant g
     WHERE g.tenant_id = v_connection.tenant_id AND g.connection_id = v_connection.id;
    DELETE FROM pandokos.connection_consent c
     WHERE c.tenant_id = v_connection.tenant_id AND c.connection_id = v_connection.id;
    GET DIAGNOSTICS v_consent = ROW_COUNT;
    IF v_grant.connection_id IS NULL AND v_consent = 0 THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NULL;
    END IF;
    SELECT a.version, a.revocation_url INTO v_app FROM pandokos.organization_oauth_application a
     WHERE a.id = v_connection.application_id;
    IF v_grant.settings_version = v_connection.settings_version AND v_grant.application_version = v_app.version
       AND (v_grant.refresh_id IS NOT NULL OR v_grant.access_id IS NOT NULL) THEN
        IF v_app.revocation_url IS NULL THEN
            v_out := 'not_configured';
        ELSE
            INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id,
                                                        application_version, key_version, token_id, token_sealed, refresh)
            VALUES (v_connection.tenant_id, pandokos.uuid_v7(), v_connection.id, v_connection.name,
                    v_connection.application_id, v_app.version, v_grant.key_version,
                    COALESCE(v_grant.refresh_id, v_grant.access_id),
                    COALESCE(v_grant.refresh_sealed, v_grant.access_sealed), v_grant.refresh_id IS NOT NULL);
            v_out := 'queued';
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_out;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_grant_revoke(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_grant_revoke(uuid) TO pandokos_admin;

-- One due row of an active tenant, leased for longer than the longest request. The tenants are visited in random
-- order, so that none keeps the others waiting.
CREATE FUNCTION pandokos.connection_revocation_take() RETURNS TABLE (tenant_id uuid, id uuid)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_active   boolean;
    v_id       uuid;
    t          uuid;
BEGIN
    FOR t IN SELECT x FROM pandokos.oauth_application_tenants() x ORDER BY pg_catalog.random() LOOP
        PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
        v_active := EXISTS (SELECT 1 FROM pandokos.tenant x WHERE x.id = t AND x.state = 'active');
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        CONTINUE WHEN NOT v_active;
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        UPDATE pandokos.connection_revocation u SET lease_until = pg_catalog.now() + interval '90 seconds'
         WHERE u.id = (SELECT r.id FROM pandokos.connection_revocation r
                        WHERE r.next_at <= pg_catalog.now()
                          AND (r.lease_until IS NULL OR r.lease_until <= pg_catalog.now())
                        ORDER BY r.next_at LIMIT 1 FOR UPDATE SKIP LOCKED)
        RETURNING u.id INTO v_id;
        IF v_id IS NOT NULL THEN
            tenant_id := t;
            id := v_id;
            RETURN NEXT;
            EXIT;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_revocation_take() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_revocation_take() TO pandokos_gateway;

-- Every ending of a queued revocation that a sender reaches: the row goes and the log says how it ended. The
-- attempts of the row are those the sender counted.
CREATE FUNCTION pandokos.connection_revocation_finish(p_id uuid, p_request_id text, p_outcome text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_outcome IS NULL OR p_outcome NOT IN ('revoked', 'refused', 'gave_up')
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$' THEN
        RAISE EXCEPTION 'invalid revocation record' USING ERRCODE = 'check_violation';
    END IF;
    WITH gone AS (
        DELETE FROM pandokos.connection_revocation r
         WHERE r.tenant_id = pandokos.current_tenant_id() AND r.id = p_id
        RETURNING r.tenant_id, r.connection_id, r.connection_name, r.attempts)
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    SELECT g.tenant_id, 'host', 'connection_consent.revoke_service', 'connection', g.connection_id::text,
           CASE p_outcome WHEN 'revoked' THEN 'success' ELSE 'failure' END, p_request_id,
           pg_catalog.jsonb_build_object('name', g.connection_name, 'outcome', p_outcome, 'attempts', g.attempts)
      FROM gone g;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_revocation_finish(uuid, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_revocation_finish(uuid, text, text) TO pandokos_gateway;

-- The worker's job: no queued revocation older than fifteen minutes, whatever the state of its tenant, and no
-- grant of another version of its application. It sends nothing and writes no audit row.
CREATE FUNCTION pandokos.connection_hygiene() RETURNS TABLE (revocations bigint, grants bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_count    bigint;
    t          uuid;
BEGIN
    revocations := 0;
    grants := 0;
    FOR t IN SELECT x FROM pandokos.oauth_application_tenants() x LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        DELETE FROM pandokos.connection_revocation r WHERE r.created_at < pg_catalog.now() - interval '15 minutes';
        GET DIAGNOSTICS v_count = ROW_COUNT;
        revocations := revocations + v_count;
        DELETE FROM pandokos.connection_grant g USING pandokos.connection c, pandokos.organization_oauth_application a
         WHERE c.tenant_id = g.tenant_id AND c.id = g.connection_id AND a.id = c.application_id
           AND g.application_version IS DISTINCT FROM a.version;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        grants := grants + v_count;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEXT;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_hygiene() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.connection_hygiene() TO pandokos_worker;
