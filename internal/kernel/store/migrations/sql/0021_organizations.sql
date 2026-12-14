-- pandokos:compatible-from 20
-- 0021_organizations: the organization level (sprint 13.1, ADR 0089 and 0090). Organizations and the link of
-- every tenant to one; the organization scope of a session; the organization's keys, audit log and
-- key-encryption key; the functions through which an organization administers its tenants; the record that an
-- upgrade is complete. Additive: a binary built for schema 20 keeps working (ADR 0082). Runs in one
-- transaction as pandokos_owner. Every name is schema-qualified.

-- 1. The organization scope of a transaction: app.scope = 'organization' and app.organization_id.

-- The organization of the current transaction, or NULL. An empty setting is NULL.
CREATE FUNCTION pandokos.current_organization_id() RETURNS uuid
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN NULLIF(current_setting('app.organization_id', true), '')::uuid;

-- True only in a transaction that declared the organization scope and names an organization. The scope is one
-- setting: a transaction is never in the platform scope and in the organization scope.
CREATE FUNCTION pandokos.organization_scope() RETURNS boolean
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN COALESCE(current_setting('app.scope', true) = 'organization', false)
           AND NULLIF(current_setting('app.organization_id', true), '') IS NOT NULL;

REVOKE ALL ON FUNCTION pandokos.current_organization_id() FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_scope() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.current_organization_id(), pandokos.organization_scope()
    TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 2. Organizations (global table with explicit policies) and the link of a tenant to its organization.

CREATE TABLE pandokos.organization (
    id               uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name             text        NOT NULL,
    display_name     text        NOT NULL DEFAULT '',
    state            text        NOT NULL DEFAULT 'active',
    max_tenants      integer     NOT NULL,
    billing_currency text        NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    state_changed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_pkey PRIMARY KEY (id),
    CONSTRAINT organization_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT organization_display_name_length CHECK (char_length(display_name) <= 200),
    CONSTRAINT organization_state_valid CHECK (state IN ('active', 'suspended', 'deleting', 'deleted')),
    CONSTRAINT organization_max_tenants_range CHECK (max_tenants BETWEEN 0 AND 100000),
    CONSTRAINT organization_billing_currency_format CHECK (billing_currency ~ '^([A-Z]{3})?$')
);
CREATE UNIQUE INDEX organization_name_key ON pandokos.organization (name) WHERE state <> 'deleted';

-- Lifecycle and immutability of organization rows. The state changes through organization_set_state and
-- organization_erase only (no runtime role may update the column).
CREATE FUNCTION pandokos.organization_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'organization rows are never deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'active' THEN
            RAISE EXCEPTION 'an organization is created active' USING ERRCODE = 'check_violation';
        END IF;
        NEW.created_at := now();
        NEW.updated_at := now();
        NEW.state_changed_at := now();
        RETURN NEW;
    END IF;
    IF NEW.id <> OLD.id THEN
        RAISE EXCEPTION 'the organization id is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.state = 'deleted' THEN
        RAISE EXCEPTION 'a deleted organization cannot be changed' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    NEW.updated_at := now();
    NEW.state_changed_at := OLD.state_changed_at;
    IF NEW.state <> OLD.state THEN
        IF (OLD.state, NEW.state) NOT IN (('active', 'suspended'), ('suspended', 'active'), ('active', 'deleting'),
                                          ('suspended', 'deleting'), ('deleting', 'deleted')) THEN
            RAISE EXCEPTION 'invalid organization state transition from % to %', OLD.state, NEW.state
                USING ERRCODE = 'check_violation';
        END IF;
        NEW.state_changed_at := now();
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_guard() FROM PUBLIC;

CREATE TRIGGER organization_guard BEFORE INSERT OR UPDATE OR DELETE ON pandokos.organization
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_guard();

-- Tells the instances that what they cache of an organization changed (its state, its keys, its
-- key-encryption key). The payload names an organization, never a key. TG_ARGV[0] is the column that holds
-- the organization's id.
CREATE FUNCTION pandokos.notify_organization() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    rec jsonb;
BEGIN
    IF TG_OP = 'DELETE' THEN
        rec := to_jsonb(OLD);
    ELSE
        rec := to_jsonb(NEW);
    END IF;
    PERFORM pg_catalog.pg_notify('pandokos_cache', 'organization:' || (rec ->> TG_ARGV[0]));
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.notify_organization() FROM PUBLIC;

CREATE TRIGGER organization_notify AFTER UPDATE ON pandokos.organization
    FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state OR OLD.name IS DISTINCT FROM NEW.name)
    EXECUTE FUNCTION pandokos.notify_organization('id');

ALTER TABLE pandokos.organization ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_owner ON pandokos.organization
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_platform_select ON pandokos.organization
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_platform_insert ON pandokos.organization
    FOR INSERT TO pandokos_admin
    WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_platform_update ON pandokos.organization
    FOR UPDATE TO pandokos_admin
    USING ((SELECT pandokos.platform_scope()))
    WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_self ON pandokos.organization
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND id = (SELECT pandokos.current_organization_id()));

GRANT SELECT ON pandokos.organization TO pandokos_admin, pandokos_worker;
GRANT INSERT (name, display_name, max_tenants, billing_currency) ON pandokos.organization TO pandokos_admin;
GRANT UPDATE (name, display_name, max_tenants, billing_currency) ON pandokos.organization TO pandokos_admin;

-- The organization of a tenant (organization-scoped table). A row is written once, by the functions of this
-- migration, and its two identifiers never change: a tenant never changes organization (ORG-04).
-- organization_suspended_at is the time of the suspension in force when the organization itself suspended
-- the tenant: it equals tenant.state_changed_at exactly while that suspension lasts.
CREATE TABLE pandokos.organization_tenant (
    tenant_id                 uuid        NOT NULL,
    organization_id           uuid        NOT NULL,
    organization_suspended_at timestamptz,
    created_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_tenant_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT organization_tenant_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT organization_tenant_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id)
);
CREATE INDEX organization_tenant_organization_idx ON pandokos.organization_tenant (organization_id, tenant_id);

CREATE FUNCTION pandokos.organization_tenant_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'a tenant never leaves its organization' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := now();
        NEW.organization_suspended_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.tenant_id <> OLD.tenant_id OR NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'a tenant never changes organization' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'organization_tenant_immutable';
    END IF;
    NEW.created_at := OLD.created_at;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_guard() FROM PUBLIC;

CREATE TRIGGER organization_tenant_guard BEFORE INSERT OR UPDATE OR DELETE ON pandokos.organization_tenant
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_tenant_guard();
CREATE TRIGGER organization_tenant_no_truncate BEFORE TRUNCATE ON pandokos.organization_tenant
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.append_only();

ALTER TABLE pandokos.organization_tenant ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_tenant FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_tenant_owner ON pandokos.organization_tenant
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_tenant_platform_select ON pandokos.organization_tenant
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.platform_scope()));
-- The platform's suspension of a tenant takes the suspension over from the organization.
CREATE POLICY organization_tenant_platform_update ON pandokos.organization_tenant
    FOR UPDATE TO pandokos_admin
    USING ((SELECT pandokos.platform_scope()))
    WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_isolation ON pandokos.organization_tenant
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_tenant_self ON pandokos.organization_tenant
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT ON pandokos.organization_tenant TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT UPDATE (organization_suspended_at) ON pandokos.organization_tenant TO pandokos_admin;

-- The database's answer to "does this tenant belong to the organization of this transaction?". The
-- administration API sets the tenant of an organization's transaction only after a true answer (ORG-06).
CREATE FUNCTION pandokos.organization_owns_tenant(p_tenant uuid) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    RETURN (SELECT pandokos.organization_scope())
           AND EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                        WHERE l.tenant_id = p_tenant AND l.organization_id = pandokos.current_organization_id());
REVOKE ALL ON FUNCTION pandokos.organization_owns_tenant(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_owns_tenant(uuid) TO pandokos_admin, pandokos_worker;

-- The owner creates the row of a tenant inside organization_tenant_create only (as it reads and updates one
-- inside the erasure functions, migration 0016).
CREATE POLICY tenant_organization_insert ON pandokos.tenant
    FOR INSERT TO pandokos_owner
    WITH CHECK (pg_catalog.current_setting('pandokos.erasure', true) = 'on');

-- 3. The organization's audit log and its chain (ADR 0065 applied a third time).

CREATE TABLE pandokos.organization_audit_event (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    actor_type      text        NOT NULL,
    actor_id        text        NOT NULL DEFAULT '',
    actor_name      text        NOT NULL DEFAULT '',
    key_id          text        NOT NULL DEFAULT '',
    action          text        NOT NULL,
    resource_type   text        NOT NULL,
    resource_id     text        NOT NULL DEFAULT '',
    outcome         text        NOT NULL,
    request_id      text        NOT NULL DEFAULT '',
    reason          text        NOT NULL DEFAULT '',
    detail          jsonb       NOT NULL DEFAULT '{}'::jsonb,
    seq             bigint      NOT NULL,
    prev_hash       bytea       NOT NULL,
    hash            bytea       NOT NULL,
    CONSTRAINT organization_audit_event_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_audit_event_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_audit_event_seq_key UNIQUE (organization_id, seq),
    CONSTRAINT organization_audit_event_actor_type_valid CHECK (actor_type IN ('platform', 'service_account', 'user', 'anonymous', 'host')),
    CONSTRAINT organization_audit_event_action_format CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
    CONSTRAINT organization_audit_event_resource_type_format CHECK (resource_type ~ '^[a-z_]+$'),
    CONSTRAINT organization_audit_event_outcome_valid CHECK (outcome IN ('success', 'failure')),
    CONSTRAINT organization_audit_event_reason_length CHECK (char_length(reason) <= 500),
    CONSTRAINT organization_audit_event_detail_object CHECK (jsonb_typeof(detail) = 'object' AND pg_column_size(detail) <= 8192),
    CONSTRAINT organization_audit_event_chain_valid CHECK (seq >= 1 AND octet_length(prev_hash) = 32 AND octet_length(hash) = 32)
);
CREATE INDEX organization_audit_event_time_idx ON pandokos.organization_audit_event (organization_id, occurred_at, id);

-- The head and the anchor of an organization's chain; written by the seal and retention functions only.
CREATE TABLE pandokos.organization_audit_chain (
    organization_id uuid   NOT NULL,
    seq             bigint NOT NULL DEFAULT 0,
    hash            bytea  NOT NULL DEFAULT pg_catalog.decode(pg_catalog.repeat('00', 32), 'hex'),
    anchor_seq      bigint NOT NULL DEFAULT 1,
    anchor_hash     bytea  NOT NULL DEFAULT pg_catalog.decode(pg_catalog.repeat('00', 32), 'hex'),
    CONSTRAINT organization_audit_chain_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_audit_chain_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_audit_chain_valid CHECK (seq >= 0 AND anchor_seq BETWEEN 1 AND seq + 1
                                                     AND octet_length(hash) = 32 AND octet_length(anchor_hash) = 32)
);

-- Every row is sealed by the database, whoever writes it: its id, its time, its place in the chain and its
-- hash. The scope of the hash is 'organization:<id>'; a row has no support action.
CREATE FUNCTION pandokos.audit_seal_organization() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    h_seq  bigint;
    h_hash bytea;
BEGIN
    NEW.id := pandokos.uuid_v7();
    NEW.occurred_at := pg_catalog.now();
    INSERT INTO pandokos.organization_audit_chain (organization_id) VALUES (NEW.organization_id)
        ON CONFLICT (organization_id) DO NOTHING;
    SELECT c.seq, c.hash INTO h_seq, h_hash FROM pandokos.organization_audit_chain c
     WHERE c.organization_id = NEW.organization_id FOR UPDATE;
    NEW.seq := h_seq + 1;
    NEW.prev_hash := h_hash;
    NEW.hash := pandokos.audit_row_hash('organization:' || NEW.organization_id::text, NEW.seq, NEW.id, NEW.occurred_at,
                                        NEW.actor_type, NEW.actor_id, NEW.actor_name, NEW.key_id, NEW.action,
                                        NEW.resource_type, NEW.resource_id, NEW.outcome, NEW.request_id, NEW.reason,
                                        NULL, NEW.detail, NEW.prev_hash);
    UPDATE pandokos.organization_audit_chain SET seq = NEW.seq, hash = NEW.hash WHERE organization_id = NEW.organization_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.audit_seal_organization() FROM PUBLIC;

CREATE TRIGGER organization_audit_event_seal BEFORE INSERT ON pandokos.organization_audit_event
    FOR EACH ROW EXECUTE FUNCTION pandokos.audit_seal_organization();
CREATE TRIGGER organization_audit_event_append_only BEFORE UPDATE OR DELETE ON pandokos.organization_audit_event
    FOR EACH ROW EXECUTE FUNCTION pandokos.append_only();
CREATE TRIGGER organization_audit_event_no_truncate BEFORE TRUNCATE ON pandokos.organization_audit_event
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.append_only();

ALTER TABLE pandokos.organization_audit_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_audit_event FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_audit_chain ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_audit_chain FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_audit_event_owner ON pandokos.organization_audit_event
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_audit_event
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_isolation_insert ON pandokos.organization_audit_event
    FOR INSERT TO pandokos_admin
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
-- What the platform does to an organization is in both logs: the platform scope writes a row, and reads none.
CREATE POLICY organization_audit_event_platform_insert ON pandokos.organization_audit_event
    FOR INSERT TO pandokos_admin
    WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_audit_chain_owner ON pandokos.organization_audit_chain
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_audit_chain
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

GRANT SELECT ON pandokos.organization_audit_event TO pandokos_admin;
GRANT INSERT (organization_id, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome, request_id, reason, detail)
    ON pandokos.organization_audit_event TO pandokos_admin;
GRANT SELECT ON pandokos.organization_audit_chain TO pandokos_admin;

-- In the session of an organization, by the worker: removes the rows of its log older than p_audit_months
-- whole months (0: nothing), moves the anchor and records what it did as the first row after it. Returns
-- the number of rows removed.
CREATE FUNCTION pandokos.organization_retention(p_audit_months integer) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o       uuid := pandokos.current_organization_id();
    v_month date := pg_catalog.date_trunc('month', pg_catalog.timezone('UTC', pg_catalog.now()))::date;
    v_cut   date;
    v_last  bigint;
    v_first bigint;
    v_hash  bytea;
    n       bigint := 0;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_retention needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_audit_months IS NULL OR (p_audit_months <> 0 AND p_audit_months NOT BETWEEN 1 AND 1200) THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    IF p_audit_months > 0 THEN
        v_cut := (v_month - pg_catalog.make_interval(months => p_audit_months))::date;
        INSERT INTO pandokos.organization_audit_chain (organization_id) VALUES (o) ON CONFLICT (organization_id) DO NOTHING;
        SELECT c.anchor_seq INTO v_first FROM pandokos.organization_audit_chain c WHERE c.organization_id = o FOR UPDATE;
        SELECT pg_catalog.max(e.seq) INTO v_last FROM pandokos.organization_audit_event e
         WHERE e.organization_id = o AND e.occurred_at < (v_cut::timestamp AT TIME ZONE 'UTC');
        IF v_last IS NOT NULL AND v_last >= v_first THEN
            SELECT e.hash INTO v_hash FROM pandokos.organization_audit_event e WHERE e.organization_id = o AND e.seq = v_last;
            PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
            DELETE FROM pandokos.organization_audit_event e WHERE e.organization_id = o AND e.seq <= v_last;
            GET DIAGNOSTICS n = ROW_COUNT;
            PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
            UPDATE pandokos.organization_audit_chain SET anchor_seq = v_last + 1, anchor_hash = v_hash WHERE organization_id = o;
            INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, outcome, detail)
            VALUES (o, 'platform', 'retention', 'audit.retention', 'audit_event', 'success',
                    pg_catalog.jsonb_build_object('before', pg_catalog.to_char(v_cut, 'YYYY-MM-DD'),
                                                  'months', p_audit_months, 'deleted', n,
                                                  'first_seq', v_first, 'last_seq', v_last,
                                                  'last_hash', pg_catalog.encode(v_hash, 'hex')));
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_retention(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_retention(integer) TO pandokos_worker;

-- The owner writes the actions of this migration in the platform's log, inside its functions.
CREATE POLICY platform_audit_event_organization_insert ON pandokos.platform_audit_event
    FOR INSERT TO pandokos_owner
    WITH CHECK (action IN ('organization.adopt', 'organization.delete_complete', 'organization_kek.retire', 'upgrade.complete'));

-- 4. Keys of an organization (organization-scoped table): the credentials of its administrators. A key
--    holds organization roles itself until organization service accounts exist (sprint 13.2).

CREATE TABLE pandokos.organization_key (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    key_id          text        NOT NULL,
    description     text        NOT NULL DEFAULT '',
    roles           text[]      NOT NULL,
    secret_hash     bytea       NOT NULL,
    expires_at      timestamptz,
    revoked_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_key_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_key_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_key_key_id_key UNIQUE (key_id),
    CONSTRAINT organization_key_key_id_format CHECK (key_id ~ '^o[a-z2-7]{16}$'),
    CONSTRAINT organization_key_description_length CHECK (char_length(description) <= 200),
    CONSTRAINT organization_key_roles_valid CHECK (
        pg_catalog.cardinality(roles) BETWEEN 1 AND 3
        AND roles <@ ARRAY['organization-admin', 'organization-auditor', 'organization-billing']::text[]),
    CONSTRAINT organization_key_secret_hash_length CHECK (octet_length(secret_hash) = 32)
);

-- Timestamps and immutable identity of rows of organization-scoped tables.
CREATE FUNCTION pandokos.organization_row_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := now();
        NEW.updated_at := now();
        RETURN NEW;
    END IF;
    IF NEW.id <> OLD.id OR NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'id and organization_id are immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    NEW.updated_at := now();
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_row_guard() FROM PUBLIC;

CREATE TRIGGER organization_key_guard BEFORE INSERT OR UPDATE ON pandokos.organization_key
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER organization_key_key_guard BEFORE UPDATE ON pandokos.organization_key
    FOR EACH ROW EXECUTE FUNCTION pandokos.key_guard();
CREATE TRIGGER organization_key_notify AFTER UPDATE OR DELETE ON pandokos.organization_key
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_organization('organization_id');

ALTER TABLE pandokos.organization_key ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_key FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_key_owner ON pandokos.organization_key
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_key
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
-- The platform issues the key of an administrator of an organization (ORG-05) and reads back what it wrote.
CREATE POLICY organization_key_platform_select ON pandokos.organization_key
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_key_platform_insert ON pandokos.organization_key
    FOR INSERT TO pandokos_admin
    WITH CHECK ((SELECT pandokos.platform_scope()));

GRANT SELECT ON pandokos.organization_key TO pandokos_admin;
GRANT INSERT (organization_id, key_id, description, roles, secret_hash, expires_at) ON pandokos.organization_key TO pandokos_admin;
GRANT UPDATE (revoked_at) ON pandokos.organization_key TO pandokos_admin;

-- The organization of a key ID, or NULL. It takes one key ID, returns one organization ID, and cannot list.
CREATE FUNCTION pandokos.organization_key_lookup(p_key_id text) RETURNS uuid
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
BEGIN
    v_org := (SELECT k.organization_id FROM pandokos.organization_key k WHERE k.key_id = p_key_id);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_org;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_key_lookup(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_key_lookup(text) TO pandokos_admin;

-- A failed authentication with a key ID of an organization, in that organization's log. An unknown key ID, or
-- one of a deleted organization, writes nothing and answers false.
CREATE FUNCTION pandokos.record_organization_auth_failure(p_key_id text, p_reason text, p_request_id text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
BEGIN
    IF p_key_id !~ '^o[a-z2-7]{16}$' OR p_reason !~ '^[a-z_]{1,40}$' OR p_request_id !~ '^[0-9a-f]{32}$' THEN
        RAISE EXCEPTION 'invalid authentication failure record' USING ERRCODE = 'check_violation';
    END IF;
    v_org := (SELECT k.organization_id FROM pandokos.organization_key k JOIN pandokos.organization o ON o.id = k.organization_id
               WHERE k.key_id = p_key_id AND o.state <> 'deleted');
    IF v_org IS NOT NULL THEN
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, key_id, action, resource_type, resource_id,
                                                       outcome, request_id, detail)
        VALUES (v_org, 'anonymous', p_key_id, 'auth.failure', 'organization_key', p_key_id,
                'failure', p_request_id, pg_catalog.jsonb_build_object('reason', p_reason, 'listener', 'admin'));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_org IS NOT NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.record_organization_auth_failure(text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.record_organization_auth_failure(text, text, text) TO pandokos_admin;

-- 5. The key-encryption key of an organization (organization-scoped table that no organization session
--    reads: the platform holds the key). wrapped_key is the key encrypted by the installation's key version
--    kek_version; both are destroyed when the version is retired.

CREATE TABLE pandokos.organization_kek (
    organization_id uuid        NOT NULL,
    version         integer     NOT NULL,
    state           text        NOT NULL DEFAULT 'active',
    kek_version     text,
    wrapped_key     bytea,
    created_at      timestamptz NOT NULL DEFAULT now(),
    retired_at      timestamptz,
    CONSTRAINT organization_kek_pkey PRIMARY KEY (organization_id, version),
    CONSTRAINT organization_kek_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_kek_kek_version_fkey FOREIGN KEY (kek_version) REFERENCES pandokos.kek_version (id),
    CONSTRAINT organization_kek_version_positive CHECK (version >= 1),
    CONSTRAINT organization_kek_state_valid CHECK (state IN ('active', 'retiring', 'retired')),
    CONSTRAINT organization_kek_retired CHECK ((state = 'retired') = (wrapped_key IS NULL) AND (state = 'retired') = (kek_version IS NULL)
                                               AND (state = 'retired') = (retired_at IS NOT NULL)),
    CONSTRAINT organization_kek_wrapped_key_length CHECK (wrapped_key IS NULL OR octet_length(wrapped_key) BETWEEN 32 AND 1024)
);
CREATE UNIQUE INDEX organization_kek_active_key ON pandokos.organization_kek (organization_id) WHERE state = 'active';
CREATE INDEX organization_kek_kek_version_idx ON pandokos.organization_kek (kek_version);

-- Called by the guard of organization_kek on an insert: the organization is neither deleting nor deleted. Its row
-- stays share-locked until the transaction ends, so organization_erase (which locks it for update) waits for the
-- insert, or the insert sees the erasure: an erased organization never gets a key.
CREATE FUNCTION pandokos.organization_kek_open(p_organization uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
BEGIN
    SELECT o.state INTO v_state FROM pandokos.organization o WHERE o.id = p_organization FOR SHARE;
    IF NOT FOUND OR v_state IN ('deleting', 'deleted') THEN
        RAISE EXCEPTION 'an organization that is being deleted or is deleted gets no key'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'organization_kek_organization_state';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_open(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_kek_open(uuid) TO pandokos_admin, pandokos_worker;

-- A version is created active, with the next number, under the installation's active key version; it becomes
-- retiring, then retired, and never comes back. It is wrapped again under the installation's active version
-- only. A retired version has lost its key.
CREATE FUNCTION pandokos.organization_kek_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'organization key versions are never deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'active' OR NEW.wrapped_key IS NULL OR NEW.kek_version IS NULL THEN
            RAISE EXCEPTION 'an organization key version is created active and wrapped' USING ERRCODE = 'check_violation';
        END IF;
        PERFORM pandokos.organization_kek_open(NEW.organization_id);
        IF NEW.version <> (SELECT COALESCE(pg_catalog.max(k.version), 0) + 1 FROM pandokos.organization_kek k
                            WHERE k.organization_id = NEW.organization_id) THEN
            RAISE EXCEPTION 'organization key versions are numbered in order' USING ERRCODE = 'check_violation',
                CONSTRAINT = 'organization_kek_version_order';
        END IF;
        NEW.created_at := now();
        NEW.retired_at := NULL;
    ELSE
        IF NEW.organization_id <> OLD.organization_id OR NEW.version <> OLD.version THEN
            RAISE EXCEPTION 'organization_id and version are immutable' USING ERRCODE = 'check_violation';
        END IF;
        NEW.created_at := OLD.created_at;
        IF NEW.state <> OLD.state THEN
            IF (OLD.state, NEW.state) NOT IN (('active', 'retiring'), ('retiring', 'retired'), ('active', 'retired')) THEN
                RAISE EXCEPTION 'invalid organization key state transition from % to %', OLD.state, NEW.state
                    USING ERRCODE = 'check_violation';
            END IF;
        END IF;
        IF NEW.state = 'retired' THEN
            NEW.wrapped_key := NULL;
            NEW.kek_version := NULL;
            NEW.retired_at := COALESCE(OLD.retired_at, now());
            RETURN NEW;
        END IF;
        IF NEW.kek_version IS NOT DISTINCT FROM OLD.kek_version AND NEW.wrapped_key IS NOT DISTINCT FROM OLD.wrapped_key THEN
            RETURN NEW;
        END IF;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pandokos.kek_version v WHERE v.id = NEW.kek_version AND v.state = 'active') THEN
        RAISE EXCEPTION 'an organization key is wrapped by the active key-encryption key version only'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'organization_kek_kek_active';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_guard() FROM PUBLIC;

CREATE TRIGGER organization_kek_guard BEFORE INSERT OR UPDATE OR DELETE ON pandokos.organization_kek
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_kek_guard();
CREATE TRIGGER organization_kek_notify AFTER UPDATE ON pandokos.organization_kek
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_organization('organization_id');

ALTER TABLE pandokos.organization_kek ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_kek FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_kek_owner ON pandokos.organization_kek
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_kek_platform ON pandokos.organization_kek
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.platform_scope()))
    WITH CHECK ((SELECT pandokos.platform_scope()));

GRANT SELECT ON pandokos.organization_kek TO pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, version, kek_version, wrapped_key) ON pandokos.organization_kek TO pandokos_admin, pandokos_worker;
GRANT UPDATE (state, kek_version, wrapped_key) ON pandokos.organization_kek TO pandokos_admin, pandokos_worker;

-- The organization key version that a wrapped data key names: 0x03, then the version as four big-endian
-- bytes (ADR 0090). NULL for a data key wrapped by the installation's key (formats 0x01 and 0x02).
CREATE FUNCTION pandokos.data_key_organization_version(p_wrapped bytea) RETURNS integer
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    SET search_path = pg_catalog, pg_temp
    RETURN CASE WHEN pg_catalog.octet_length(p_wrapped) >= 5 AND pg_catalog.get_byte(p_wrapped, 0) = 3
                THEN (pg_catalog.get_byte(p_wrapped, 1) << 24) | (pg_catalog.get_byte(p_wrapped, 2) << 16)
                     | (pg_catalog.get_byte(p_wrapped, 3) << 8) | pg_catalog.get_byte(p_wrapped, 4)
           END;
REVOKE ALL ON FUNCTION pandokos.data_key_organization_version(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.data_key_organization_version(bytea) TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- In the session of a tenant: one version of the key of the tenant's organization (p_version), or the active
-- one (NULL). One organization, one version: it cannot list, and it returns nothing of another organization.
CREATE FUNCTION pandokos.tenant_organization_kek(p_version integer)
    RETURNS TABLE (organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    t          uuid := pandokos.current_tenant_id();
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION 'tenant_organization_kek needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT k.organization_id, k.version, k.state, k.kek_version, k.wrapped_key
          FROM pandokos.organization_tenant l
          JOIN pandokos.organization_kek k ON k.organization_id = l.organization_id
         WHERE l.tenant_id = t
           AND (k.version = p_version OR (p_version IS NULL AND k.state = 'active'));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_organization_kek(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_organization_kek(integer) TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- Called by the guard of tenant_data_key: the organization key version that a data key is being wrapped
-- under is the active one of the tenant's organization and is wrapped by the installation version the row
-- names. The version's row stays locked until the transaction ends, so it is not replaced or retired under
-- a wrap in flight.
CREATE FUNCTION pandokos.organization_kek_hold(p_tenant uuid, p_version integer, p_kek_version text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_kek      text;
BEGIN
    IF p_tenant IS DISTINCT FROM pandokos.current_tenant_id() THEN
        RAISE EXCEPTION 'organization_kek_hold needs the session of the tenant' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT k.state, k.kek_version INTO v_state, v_kek
      FROM pandokos.organization_tenant l
      JOIN pandokos.organization_kek k ON k.organization_id = l.organization_id
     WHERE l.tenant_id = p_tenant AND k.version = p_version
       FOR SHARE OF k;
    IF NOT FOUND OR v_state <> 'active' OR v_kek IS DISTINCT FROM p_kek_version THEN
        RAISE EXCEPTION 'a data key is wrapped by the active key version of its organization only'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'tenant_data_key_organization_kek_active';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_hold(uuid, integer, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_kek_hold(uuid, integer, text) TO pandokos_admin, pandokos_worker;

-- The guard of migration 0016, with one more rule: a data key in the organization form names the active key
-- version of its organization. Same signature; a data key in the v0.4 form is judged as before.
CREATE OR REPLACE FUNCTION pandokos.tenant_data_key_kek_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pandokos.kek_version v WHERE v.id = NEW.kek_version AND v.state = 'active') THEN
        RAISE EXCEPTION 'a data key is wrapped by the active key-encryption key version only'
            USING ERRCODE = 'restrict_violation', CONSTRAINT = 'tenant_data_key_kek_active';
    END IF;
    IF pandokos.data_key_organization_version(NEW.wrapped_key) IS NOT NULL THEN
        PERFORM pandokos.organization_kek_hold(NEW.tenant_id, pandokos.data_key_organization_version(NEW.wrapped_key), NEW.kek_version);
    END IF;
    RETURN NEW;
END
$$;

-- The trigger of migration 0016 fired on a change of kek_version only; the hold applies to a change of
-- wrapped_key as well. Same name, table, timing and function: a binary built for schema 20 changes both
-- columns together and is judged as before.
CREATE OR REPLACE TRIGGER tenant_data_key_kek_guard BEFORE INSERT OR UPDATE OF kek_version, wrapped_key ON pandokos.tenant_data_key
    FOR EACH ROW EXECUTE FUNCTION pandokos.tenant_data_key_kek_guard();

-- In platform scope: how many data keys of the tenants of an organization each of its key versions wraps;
-- version 0 counts the data keys still wrapped by the installation's key. Numbers only.
CREATE FUNCTION pandokos.organization_kek_usage(p_organization uuid)
    RETURNS TABLE (version integer, data_keys bigint)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_counts   jsonb := '{}'::jsonb;
    t          uuid;
    r          record;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_kek_usage needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR t IN SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization ORDER BY 1 LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        FOR r IN SELECT COALESCE(pandokos.data_key_organization_version(k.wrapped_key), 0) AS v, pg_catalog.count(*) AS n
                   FROM pandokos.tenant_data_key k WHERE k.tenant_id = t GROUP BY 1 LOOP
            v_counts := pg_catalog.jsonb_set(v_counts, ARRAY[r.v::text],
                                             pg_catalog.to_jsonb(COALESCE((v_counts ->> r.v::text)::bigint, 0) + r.n));
        END LOOP;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN QUERY SELECT e.key::integer, e.value::bigint FROM pg_catalog.jsonb_each_text(v_counts) e ORDER BY 1;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_usage(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_kek_usage(uuid) TO pandokos_admin, pandokos_worker;

-- In platform scope: how many data keys of the tenants of an organization are not wrapped under p_version of
-- the organization's key with the label p_kek_version: what the re-wrap pass still has to move or relabel.
CREATE FUNCTION pandokos.organization_kek_stale(p_organization uuid, p_version integer, p_kek_version text) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    n          bigint := 0;
    t          uuid;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_kek_stale needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR t IN SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization ORDER BY 1 LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        n := n + (SELECT pg_catalog.count(*) FROM pandokos.tenant_data_key k
                   WHERE k.tenant_id = t
                     AND (pandokos.data_key_organization_version(k.wrapped_key) IS DISTINCT FROM p_version
                          OR k.kek_version <> p_kek_version));
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_stale(uuid, integer, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_kek_stale(uuid, integer, text) TO pandokos_worker;

-- In platform scope, by the worker: retires every retiring key version of an organization that wraps no
-- data key, destroying its wrapped key. A retiring version never gains a data key (organization_kek_hold), so
-- a count of zero stays zero. Returns the number of versions retired.
CREATE FUNCTION pandokos.organization_kek_retire(p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_kek_retire needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR r IN SELECT k.version FROM pandokos.organization_kek k
              WHERE k.organization_id = p_organization AND k.state = 'retiring' ORDER BY k.version FOR UPDATE LOOP
        IF EXISTS (SELECT 1 FROM pandokos.organization_kek_usage(p_organization) u WHERE u.version = r.version AND u.data_keys > 0) THEN
            CONTINUE;
        END IF;
        UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND version = r.version;
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (p_organization, 'platform', 'rewrap', 'organization_kek.retire', 'organization_kek', p_organization::text, 'success',
                pg_catalog.jsonb_build_object('version', r.version));
        n := n + 1;
    END LOOP;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_kek_retire(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_kek_retire(uuid) TO pandokos_worker;

-- 6. Every tenant gets an organization of its own (ORG-03): at this migration, and afterwards for a tenant
--    that a binary built for schema 20 creates while the upgrade rolls, or that a move imports.

-- In platform scope: gives every tenant that has no organization and is not deleted an organization with the
-- tenant's name and display name, a maximum of one tenant and the tenant's active currency. A name already
-- taken by another organization gets the last eight characters of the tenant's id appended. Returns the
-- number of organizations created. Idempotent; one call at a time.
CREATE FUNCTION pandokos.organization_adopt_tenants() RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    v_org      uuid;
    v_name     text;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_adopt_tenants needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.organization_adopt_tenants', 0));
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    FOR r IN SELECT t.id, t.name, t.display_name, t.active_currency FROM pandokos.tenant t
              WHERE t.state <> 'deleted'
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)
              ORDER BY t.id LOOP
        v_name := r.name;
        IF EXISTS (SELECT 1 FROM pandokos.organization o WHERE o.name = v_name AND o.state <> 'deleted') THEN
            v_name := pg_catalog.left(r.name, 54) || '-' || pg_catalog.right(r.id::text, 8);
        END IF;
        INSERT INTO pandokos.organization (name, display_name, max_tenants, billing_currency)
        VALUES (v_name, r.display_name, 1, r.active_currency) RETURNING id INTO v_org;
        INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES (r.id, v_org);
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (v_org, 'host', 'upgrade', 'organization.adopt', 'organization', v_org::text, 'success',
                pg_catalog.jsonb_build_object('name', v_name, 'tenant_id', r.id::text));
        n := n + 1;
    END LOOP;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    IF n > 0 THEN
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome, detail)
        VALUES ('host', 'upgrade', 'organization.adopt', 'organization', 'success', pg_catalog.jsonb_build_object('organizations', n));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_adopt_tenants() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_adopt_tenants() TO pandokos_admin, pandokos_worker;

-- 7. What an organization does to its tenants. Each function runs in the organization scope, refuses a
--    tenant that is not the organization's as one that does not exist, and writes the row of the tenant as
--    the platform scope does: the organization scope itself has no policy on the tenant table.

-- Owner only: the organization of the transaction when it is active and owns p_tenant; otherwise an error.
CREATE FUNCTION pandokos.organization_tenant_check(p_tenant uuid) RETURNS uuid
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_org   uuid := pandokos.current_organization_id();
    v_state text;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'the organization scope is required' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state INTO v_state FROM pandokos.organization o WHERE o.id = v_org FOR SHARE;
    IF NOT FOUND OR v_state <> 'active' THEN
        RAISE EXCEPTION 'the organization is not active' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_active';
    END IF;
    IF p_tenant IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                             WHERE l.tenant_id = p_tenant AND l.organization_id = v_org) THEN
        RAISE EXCEPTION 'the organization has no such tenant' USING ERRCODE = 'no_data_found',
            CONSTRAINT = 'organization_tenant_unknown';
    END IF;
    RETURN v_org;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_check(uuid) FROM PUBLIC;

-- Creates a tenant of the organization, in state provisioning, within the organization's maximum (tenants
-- that are not deleted count). Returns its id.
CREATE FUNCTION pandokos.organization_tenant_create(p_name text, p_display_name text, p_time_zone text,
                                                    p_external_reference text) RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
    v_max      integer;
    v_count    bigint;
    v_tenant   uuid;
BEGIN
    -- The row of the organization is locked for update first, before the check can lock it for share: two
    -- creations at once queue here instead of each holding a share lock and waiting for the other.
    SELECT o.max_tenants INTO v_max FROM pandokos.organization o WHERE o.id = pandokos.current_organization_id() FOR UPDATE;
    v_org := pandokos.organization_tenant_check(NULL);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT pg_catalog.count(*) INTO v_count FROM pandokos.organization_tenant l
      JOIN pandokos.tenant t ON t.id = l.tenant_id
     WHERE l.organization_id = v_org AND t.state <> 'deleted';
    IF v_count >= v_max THEN
        RAISE EXCEPTION 'the organization has its maximum number of tenants' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'organization_max_tenants';
    END IF;
    INSERT INTO pandokos.tenant (name, display_name, time_zone, external_reference)
    VALUES (p_name, p_display_name, p_time_zone, p_external_reference) RETURNING id INTO v_tenant;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES (v_tenant, v_org);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_tenant;
END
$$;

-- Changes the name, the display name and the external reference of a tenant of the organization; a NULL
-- argument leaves the value alone.
CREATE FUNCTION pandokos.organization_tenant_update(p_tenant uuid, p_name text, p_display_name text,
                                                    p_external_reference text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_scope    text := pg_catalog.current_setting('app.scope', true);
BEGIN
    PERFORM pandokos.organization_tenant_check(p_tenant);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    PERFORM pg_catalog.set_config('app.scope', 'platform', true);
    UPDATE pandokos.tenant
       SET name = COALESCE(p_name, name), display_name = COALESCE(p_display_name, display_name),
           external_reference = COALESCE(p_external_reference, external_reference)
     WHERE id = p_tenant;
    PERFORM pg_catalog.set_config('app.scope', v_scope, true);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

-- Moves a tenant of the organization to p_to: 'active' from provisioning (the end of its creation) or from
-- a suspension that the organization itself made; 'suspended' from active. A tenant that the platform
-- suspended is not reactivated (ORG-09). Returns the state the tenant had; a tenant already in p_to is left
-- as it is.
CREATE FUNCTION pandokos.organization_tenant_set_state(p_tenant uuid, p_to text) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_scope    text := pg_catalog.current_setting('app.scope', true);
    v_state    text;
    v_changed  timestamptz;
    v_own      timestamptz;
BEGIN
    PERFORM pandokos.organization_tenant_check(p_tenant);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT t.state, t.state_changed_at INTO v_state, v_changed FROM pandokos.tenant t WHERE t.id = p_tenant FOR UPDATE;
    SELECT l.organization_suspended_at INTO v_own FROM pandokos.organization_tenant l WHERE l.tenant_id = p_tenant FOR UPDATE;
    IF v_state = p_to THEN
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN v_state;
    END IF;
    IF v_state = 'suspended' AND p_to = 'active' AND v_own IS DISTINCT FROM v_changed THEN
        RAISE EXCEPTION 'the tenant was suspended by the platform' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'tenant_suspended_by_platform';
    END IF;
    IF (v_state, p_to) NOT IN (('provisioning', 'active'), ('active', 'suspended'), ('suspended', 'active')) THEN
        RAISE EXCEPTION 'invalid tenant state transition from % to %', v_state, p_to
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_tenant_state';
    END IF;
    PERFORM pg_catalog.set_config('app.scope', 'platform', true);
    UPDATE pandokos.tenant SET state = p_to WHERE id = p_tenant RETURNING state_changed_at INTO v_changed;
    PERFORM pg_catalog.set_config('app.scope', v_scope, true);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    UPDATE pandokos.organization_tenant
       SET organization_suspended_at = CASE WHEN p_to = 'suspended' THEN v_changed END
     WHERE tenant_id = p_tenant;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_state;
END
$$;

-- Requests the deletion of a tenant of the organization, as the platform's request does: an active tenant is
-- suspended first (a suspension of the organization's own), and the request is written with its grace.
-- Returns the time before which the deletion does not start; a tenant with a request keeps it.
CREATE FUNCTION pandokos.organization_tenant_request_deletion(p_tenant uuid, p_reason text, p_by_type text, p_by_id text,
                                                              p_by_name text, p_request_id text, p_grace interval)
    RETURNS timestamptz
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_scope    text := pg_catalog.current_setting('app.scope', true);
    v_state    text;
    v_changed  timestamptz;
    v_not      timestamptz;
BEGIN
    PERFORM pandokos.organization_tenant_check(p_tenant);
    IF p_grace IS NULL OR p_grace < interval '0' THEN
        RAISE EXCEPTION 'invalid grace' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT t.state INTO v_state FROM pandokos.tenant t WHERE t.id = p_tenant FOR UPDATE;
    SELECT d.not_before INTO v_not FROM pandokos.tenant_deletion d WHERE d.tenant_id = p_tenant;
    IF v_not IS NULL THEN
        IF v_state NOT IN ('active', 'suspended') THEN
            RAISE EXCEPTION 'the deletion of a tenant is requested when it is active or suspended'
                USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_tenant_state';
        END IF;
        IF v_state = 'active' THEN
            PERFORM pg_catalog.set_config('app.scope', 'platform', true);
            UPDATE pandokos.tenant SET state = 'suspended' WHERE id = p_tenant RETURNING state_changed_at INTO v_changed;
            PERFORM pg_catalog.set_config('app.scope', v_scope, true);
            UPDATE pandokos.organization_tenant SET organization_suspended_at = v_changed WHERE tenant_id = p_tenant;
        END IF;
        INSERT INTO pandokos.tenant_deletion (tenant_id, reason, requested_by_type, requested_by_id, requested_by_name,
                                              request_id, not_before)
        VALUES (p_tenant, p_reason, p_by_type, p_by_id, p_by_name, p_request_id, pg_catalog.now() + p_grace)
        RETURNING not_before INTO v_not;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_not;
END
$$;

-- Cancels the deletion of a tenant of the organization that has not started; the tenant stays suspended.
-- Answers whether there was a request; a deletion that started is not cancelled, and neither is one that the
-- organization did not request (tenant_suspended_by_platform): the organization's request is the one of a key
-- of the organization, recorded as a service account; the platform's, of a key or of a user, is not.
CREATE FUNCTION pandokos.organization_tenant_cancel_deletion(p_tenant uuid) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_by       text;
BEGIN
    PERFORM pandokos.organization_tenant_check(p_tenant);
    SELECT d.state, d.requested_by_type INTO v_state, v_by FROM pandokos.tenant_deletion d WHERE d.tenant_id = p_tenant FOR UPDATE;
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    IF v_by <> 'service_account' THEN
        RAISE EXCEPTION 'the deletion of the tenant was requested by the platform' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'tenant_suspended_by_platform';
    END IF;
    IF v_state <> 'scheduled' THEN
        RAISE EXCEPTION 'the deletion of the tenant has started' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_tenant_state';
    END IF;
    DELETE FROM pandokos.tenant_deletion d WHERE d.tenant_id = p_tenant;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN true;
END
$$;

-- The tenants of the organization of the transaction: metadata of the tenant table and of the deletion
-- request, never a row of a tenant's own tables. p_tenant selects one; p_after and p_limit page by id.
CREATE FUNCTION pandokos.organization_tenants(p_tenant uuid, p_after uuid, p_limit integer)
    RETURNS TABLE (id uuid, name text, display_name text, state text, external_reference text, time_zone text,
                   created_at timestamptz, updated_at timestamptz, state_changed_at timestamptz,
                   suspended_by text, deletion_state text, deletion_not_before timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'the organization scope is required' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_limit IS NULL OR p_limit NOT BETWEEN 1 AND 1000 THEN
        RAISE EXCEPTION 'invalid limit' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    RETURN QUERY
        SELECT t.id, t.name, t.display_name, t.state, t.external_reference, t.time_zone,
               t.created_at, t.updated_at, t.state_changed_at,
               CASE WHEN t.state <> 'suspended' THEN ''
                    WHEN l.organization_suspended_at = t.state_changed_at THEN 'organization'
                    ELSE 'platform' END,
               COALESCE(d.state, ''), d.not_before
          FROM pandokos.organization_tenant l
          JOIN pandokos.tenant t ON t.id = l.tenant_id
          LEFT JOIN pandokos.tenant_deletion d ON d.tenant_id = t.id
         WHERE l.organization_id = v_org
           AND (p_tenant IS NULL OR t.id = p_tenant)
           AND (p_after IS NULL OR t.id > p_after)
         ORDER BY t.id
         LIMIT p_limit;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

REVOKE ALL ON FUNCTION pandokos.organization_tenant_create(text, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_update(uuid, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_set_state(uuid, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_request_deletion(uuid, text, text, text, text, text, interval) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_cancel_deletion(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_tenants(uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_tenant_create(text, text, text, text),
                          pandokos.organization_tenant_update(uuid, text, text, text),
                          pandokos.organization_tenant_set_state(uuid, text),
                          pandokos.organization_tenant_request_deletion(uuid, text, text, text, text, text, interval),
                          pandokos.organization_tenant_cancel_deletion(uuid),
                          pandokos.organization_tenants(uuid, uuid, integer)
    TO pandokos_admin;

-- A key of an organization requests the deletion of a tenant: the request names a service account. The same
-- constraint with one more value (the one change of an existing constraint that ADR 0082, as amended by this
-- sprint, lets a rolling migration make).
ALTER TABLE pandokos.tenant_deletion
    DROP CONSTRAINT tenant_deletion_requested_by_type_valid,
    ADD CONSTRAINT tenant_deletion_requested_by_type_valid CHECK (requested_by_type IN ('platform', 'user', 'service_account'));

-- 8. What the platform does to an organization.

-- In platform scope: moves an organization to p_to and takes its tenants with it. 'suspended' suspends its
-- active tenants in the same transaction, as a suspension of the platform; 'active' reactivates the tenants
-- that this suspension suspended and that have no deletion request; 'deleting' is refused while a tenant is
-- neither being deleted nor deleted. Returns the number of tenants whose state changed; an organization
-- already in p_to is left as it is.
CREATE FUNCTION pandokos.organization_set_state(p_organization uuid, p_to text) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_at       timestamptz;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_set_state needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state, o.state_changed_at INTO v_state, v_at FROM pandokos.organization o WHERE o.id = p_organization FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such organization' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_unknown';
    END IF;
    IF v_state = p_to THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 0;
    END IF;
    IF (v_state, p_to) NOT IN (('active', 'suspended'), ('suspended', 'active'), ('active', 'deleting'), ('suspended', 'deleting')) THEN
        RAISE EXCEPTION 'invalid organization state transition from % to %', v_state, p_to
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_state';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    IF p_to = 'deleting' AND EXISTS (SELECT 1 FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
                                      WHERE l.organization_id = p_organization AND t.state NOT IN ('deleting', 'deleted')) THEN
        RAISE EXCEPTION 'the organization has tenants that are not being deleted'
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_has_tenants';
    END IF;
    UPDATE pandokos.organization SET state = p_to WHERE id = p_organization;
    IF p_to = 'suspended' THEN
        UPDATE pandokos.tenant t SET state = 'suspended'
         WHERE t.state = 'active'
           AND t.id IN (SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization);
        GET DIAGNOSTICS n = ROW_COUNT;
    ELSIF p_to = 'active' THEN
        UPDATE pandokos.tenant t SET state = 'active'
         WHERE t.state = 'suspended' AND t.state_changed_at = v_at
           AND t.id IN (SELECT l.tenant_id FROM pandokos.organization_tenant l WHERE l.organization_id = p_organization)
           AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_deletion d WHERE d.tenant_id = t.id);
        GET DIAGNOSTICS n = ROW_COUNT;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_set_state(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_set_state(uuid, text) TO pandokos_admin;

-- In platform scope, by the worker: completes the deletion of an organization once every tenant of it is
-- deleted. It destroys the organization's key versions (ORG-25), removes its keys, writes the completion in
-- both logs with the installation key versions that wrapped its keys, and marks it deleted. Answers
-- 'pending' while a tenant is left, 'erased' when it completed, otherwise the state of the organization.
CREATE FUNCTION pandokos.organization_erase(p_organization uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_versions text[];
    v_keks     integer;
    v_keys     integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_erase needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT o.state INTO v_state FROM pandokos.organization o WHERE o.id = p_organization FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such organization' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_unknown';
    END IF;
    IF v_state <> 'deleting' THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN v_state;
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    IF EXISTS (SELECT 1 FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
                WHERE l.organization_id = p_organization AND t.state <> 'deleted') THEN
        PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 'pending';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    SELECT COALESCE(pg_catalog.array_agg(DISTINCT k.kek_version ORDER BY k.kek_version), '{}') INTO v_versions
      FROM pandokos.organization_kek k WHERE k.organization_id = p_organization AND k.kek_version IS NOT NULL;
    UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND state <> 'retired';
    GET DIAGNOSTICS v_keks = ROW_COUNT;
    DELETE FROM pandokos.organization_key WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_keys = ROW_COUNT;
    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES (p_organization, 'platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'kek_versions', pg_catalog.to_jsonb(v_versions)));
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'kek_versions', pg_catalog.to_jsonb(v_versions)));
    UPDATE pandokos.organization SET state = 'deleted' WHERE id = p_organization;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN 'erased';
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_erase(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_erase(uuid) TO pandokos_worker;

-- 9. Idempotency keys of an organization's create operations: a row of an organization has no tenant and
--    names the organization.

ALTER TABLE pandokos.idempotency_key ADD COLUMN organization_id uuid;
CREATE POLICY idempotency_key_organization ON pandokos.idempotency_key
    FOR ALL TO pandokos_admin
    USING (tenant_id IS NULL AND organization_id IS NOT NULL AND (SELECT pandokos.organization_scope())
           AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK (tenant_id IS NULL AND organization_id IS NOT NULL AND (SELECT pandokos.organization_scope())
                AND organization_id = (SELECT pandokos.current_organization_id()));
GRANT INSERT (organization_id) ON pandokos.idempotency_key TO pandokos_admin;

-- 10. The record that an upgrade is complete: no binary built for an older schema runs any more. Until the
--     row of schema 21 exists, data keys stay wrapped by the installation's key, which such a binary opens.

CREATE TABLE pandokos.upgrade_completed (
    schema_version integer     NOT NULL,
    completed_at   timestamptz NOT NULL DEFAULT now(),
    completed_by   text        NOT NULL DEFAULT session_user,
    CONSTRAINT upgrade_completed_pkey PRIMARY KEY (schema_version),
    CONSTRAINT upgrade_completed_version_positive CHECK (schema_version > 0)
);
GRANT SELECT ON pandokos.upgrade_completed TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- In platform scope: records that the upgrade to schema p_schema_version is complete. The version is the
-- schema's own: a binary declares complete only the schema it was built for. Returns 'completed' or
-- 'unchanged'. There is no way back.
CREATE FUNCTION pandokos.upgrade_complete(p_schema_version integer, p_actor text) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_schema   integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'upgrade_complete needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_actor IS NULL OR p_actor !~ '^[a-z][a-z0-9_-]{0,62}$' THEN
        RAISE EXCEPTION 'invalid actor' USING ERRCODE = 'check_violation';
    END IF;
    LOCK TABLE pandokos.upgrade_completed IN SHARE ROW EXCLUSIVE MODE;
    SELECT pg_catalog.max(m.version) INTO v_schema FROM pandokos.schema_migration m;
    IF p_schema_version IS DISTINCT FROM v_schema THEN
        RAISE EXCEPTION 'the schema is at version %, not %', v_schema, p_schema_version
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'upgrade_completed_schema';
    END IF;
    IF EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= p_schema_version) THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 'unchanged';
    END IF;
    INSERT INTO pandokos.upgrade_completed (schema_version) VALUES (p_schema_version);
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('host', p_actor, 'upgrade.complete', 'schema', p_schema_version::text, 'success', '{}'::jsonb);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN 'completed';
END
$$;
REVOKE ALL ON FUNCTION pandokos.upgrade_complete(integer, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.upgrade_complete(integer, text) TO pandokos_admin;

-- 11. The tenants that exist get their organizations now.

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.organization_adopt_tenants();
SELECT pg_catalog.set_config('app.scope', '', true);
