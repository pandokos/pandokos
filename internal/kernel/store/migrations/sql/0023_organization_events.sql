-- pandokos:compatible-from 20
-- 0023_organization_events: what sprint 13.3 adds to the organization level in the kernel (ADR 0094). The
-- event log of an organization and its one webhook; the events of its tenants' lifecycle and of its
-- ceilings; the functions through which a module reads the organization of a tenant without naming a
-- table of the kernel. Additive: a binary built for schema 20 keeps working (ADR 0082). Runs in one
-- transaction as pandokos_owner. Every name is schema-qualified.

-- 1. What a module's functions and policies ask the kernel about organizations. A function is not a table:
--    migrations of a module call these and name no table of the kernel (ADR 0088).

-- The organization of the tenant of the transaction, read through organization_tenant_self; NULL outside a
-- tenant session and for a tenant that has no organization yet.
CREATE FUNCTION pandokos.tenant_organization_id() RETURNS uuid
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    RETURN (SELECT l.organization_id FROM pandokos.organization_tenant l
             WHERE l.tenant_id = (SELECT pandokos.current_tenant_id()));
REVOKE ALL ON FUNCTION pandokos.tenant_organization_id() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_organization_id() TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- In the session of a tenant: its organization, as the tenant may know it (ORG-21): the id, the names and
-- the billing currency. One row, or none for a tenant without an organization.
CREATE FUNCTION pandokos.tenant_organization()
    RETURNS TABLE (id uuid, name text, display_name text, billing_currency text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    t          uuid := pandokos.current_tenant_id();
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION 'tenant_organization needs a tenant session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT o.id, o.name, o.display_name, o.billing_currency
          FROM pandokos.organization_tenant l JOIN pandokos.organization o ON o.id = l.organization_id
         WHERE l.tenant_id = t;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_organization() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_organization() TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- For the definer functions of a module, which run as the owner: the organization of a tenant, the tenants
-- of an organization, the state of an organization and the time zone of its first tenant. No runtime role
-- executes them.
CREATE FUNCTION pandokos.organization_of_tenant(p_tenant uuid) RETURNS uuid
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    RETURN (SELECT l.organization_id FROM pandokos.organization_tenant l WHERE l.tenant_id = p_tenant);
REVOKE ALL ON FUNCTION pandokos.organization_of_tenant(uuid) FROM PUBLIC;

-- The links of one organization, or of all (NULL).
CREATE FUNCTION pandokos.organization_tenant_links(p_organization uuid)
    RETURNS TABLE (organization_id uuid, tenant_id uuid)
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    BEGIN ATOMIC
        SELECT l.organization_id, l.tenant_id FROM pandokos.organization_tenant l
         WHERE p_organization IS NULL OR l.organization_id = p_organization;
    END;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_links(uuid) FROM PUBLIC;

CREATE FUNCTION pandokos.organization_state(p_organization uuid) RETURNS text
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    RETURN (SELECT o.state FROM pandokos.organization o WHERE o.id = p_organization);
REVOKE ALL ON FUNCTION pandokos.organization_state(uuid) FROM PUBLIC;

-- The time zone of the first tenant (by id) of every organization that has a tenant with one.
CREATE FUNCTION pandokos.organization_time_zones()
    RETURNS TABLE (organization_id uuid, time_zone text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    RETURN QUERY
        SELECT DISTINCT ON (l.organization_id) l.organization_id, t.time_zone
          FROM pandokos.organization_tenant l JOIN pandokos.tenant t ON t.id = l.tenant_id
         WHERE t.time_zone <> '' AND t.state <> 'deleted'
         ORDER BY l.organization_id, t.id;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_time_zones() FROM PUBLIC;

-- Whether a tenant is being deleted or is deleted (ORG-06, ADR 0090): a module's guard on a row that names a tenant
-- refuses it for a closed tenant, as the guards of the kernel do, without naming tenant_closed. It answers only for
-- a tenant of the organization of the transaction, the tenant of the session, or in platform scope: false for any
-- other tenant, as for one that does not exist.
CREATE FUNCTION pandokos.tenant_is_closed(p_tenant uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_closed   boolean;
BEGIN
    v_closed := (pandokos.platform_scope() OR pandokos.organization_owns_tenant(p_tenant) OR p_tenant IS NOT DISTINCT FROM pandokos.current_tenant_id())
                AND EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = p_tenant);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_closed;
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_is_closed(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_is_closed(uuid) TO pandokos_admin;

CREATE FUNCTION pandokos.upgrade_is_complete() RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    RETURN EXISTS (SELECT 1 FROM pandokos.upgrade_completed c
                    WHERE c.schema_version >= (SELECT pg_catalog.max(m.version) FROM pandokos.schema_migration m));
REVOKE ALL ON FUNCTION pandokos.upgrade_is_complete() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.upgrade_is_complete() TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- Whether an id is the id of an organization: the worker asks it once per id to tell the counters of an
-- organization from the counters of a tenant (ADR 0092). It answers nothing else.
CREATE FUNCTION pandokos.organization_known(p_id uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_found    boolean;
BEGIN
    v_found := EXISTS (SELECT 1 FROM pandokos.organization o WHERE o.id = p_id);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_found;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_known(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_known(uuid) TO pandokos_gateway, pandokos_worker;

-- 2. The event log of an organization (organization-scoped table). A row is an event: appended in the
--    transaction that records the fact, by the functions and triggers below and by nothing else. A writer
--    takes no lock that another writer waits for: seq is NULL until organization_outbox_sequence gives the
--    committed rows their numbers, under the lock of the organization's stream. A reader that asks for
--    "seq > n" after a call of the sequencer never misses a row. dedup_key makes an append idempotent.

CREATE TABLE pandokos.organization_outbox_stream (
    organization_id uuid   NOT NULL,
    last_seq        bigint NOT NULL DEFAULT 0,
    CONSTRAINT organization_outbox_stream_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_outbox_stream_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_outbox_stream_last_seq_valid CHECK (last_seq >= 0)
);

CREATE TABLE pandokos.organization_outbox_event (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    seq             bigint,
    type            text        NOT NULL,
    subject         text        NOT NULL DEFAULT '',
    tenant_id       uuid,
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    recorded_at     timestamptz NOT NULL DEFAULT now(),
    dedup_key       text        NOT NULL DEFAULT '',
    data            jsonb       NOT NULL,
    CONSTRAINT organization_outbox_event_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_outbox_event_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_outbox_event_seq_valid CHECK (seq IS NULL OR seq >= 1),
    CONSTRAINT organization_outbox_event_type_format CHECK (type ~ '^io\.pandokos\.organization\.[a-z][a-z_]*\.v[1-9][0-9]?$'),
    CONSTRAINT organization_outbox_event_subject_length CHECK (char_length(subject) <= 255),
    CONSTRAINT organization_outbox_event_dedup_key_length CHECK (char_length(dedup_key) <= 200),
    CONSTRAINT organization_outbox_event_data_object CHECK (jsonb_typeof(data) = 'object')
);
CREATE UNIQUE INDEX organization_outbox_event_seq_key ON pandokos.organization_outbox_event (organization_id, seq) WHERE seq IS NOT NULL;
CREATE INDEX organization_outbox_event_pending_idx ON pandokos.organization_outbox_event (organization_id, recorded_at, id) WHERE seq IS NULL;
CREATE UNIQUE INDEX organization_outbox_event_dedup_key ON pandokos.organization_outbox_event (organization_id, dedup_key) WHERE dedup_key <> '';
CREATE INDEX organization_outbox_event_recorded_idx ON pandokos.organization_outbox_event (recorded_at);

-- An event gets its number once, from the owner, and is otherwise never changed; it is removed by the
-- owner under pandokos.retention (retention, and the erasure of its organization).
CREATE FUNCTION pandokos.organization_outbox_event_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF current_user = 'pandokos_owner' AND pg_catalog.current_setting('pandokos.retention', true) = 'on' THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION 'events of an organization are removed by retention only' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF current_user = 'pandokos_owner' AND OLD.seq IS NULL AND NEW.seq IS NOT NULL
       AND (pg_catalog.to_jsonb(NEW) - 'seq') = (pg_catalog.to_jsonb(OLD) - 'seq') THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'events of an organization are append-only' USING ERRCODE = 'insufficient_privilege';
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_outbox_event_guard() FROM PUBLIC;
CREATE TRIGGER organization_outbox_event_guard BEFORE UPDATE OR DELETE ON pandokos.organization_outbox_event
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_outbox_event_guard();
CREATE TRIGGER organization_outbox_event_no_truncate BEFORE TRUNCATE ON pandokos.organization_outbox_event
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.append_only();

ALTER TABLE pandokos.organization_outbox_stream ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_outbox_stream FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_outbox_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_outbox_event FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_outbox_stream_owner ON pandokos.organization_outbox_stream
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_outbox_stream
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_outbox_event_owner ON pandokos.organization_outbox_event
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_outbox_event
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
GRANT SELECT ON pandokos.organization_outbox_stream, pandokos.organization_outbox_event TO pandokos_admin, pandokos_worker;

-- Appends an event of an organization; nothing for a tenant that has no organization yet (p_organization
-- NULL). With a dedup key, a second append of the same key is nothing. Returns whether a row was written.
-- Called by the functions of the owner only.
CREATE FUNCTION pandokos.organization_outbox_append(p_organization uuid, p_type text, p_tenant uuid, p_subject text,
                                                    p_occurred_at timestamptz, p_dedup_key text, p_data jsonb) RETURNS boolean
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    n integer;
BEGIN
    IF p_organization IS NULL THEN
        RETURN false;
    END IF;
    INSERT INTO pandokos.organization_outbox_event (organization_id, type, subject, tenant_id, occurred_at, dedup_key, data)
    VALUES (p_organization, p_type, COALESCE(p_subject, ''), p_tenant, COALESCE(p_occurred_at, pg_catalog.now()),
            COALESCE(p_dedup_key, ''), pg_catalog.jsonb_strip_nulls(p_data))
    ON CONFLICT (organization_id, dedup_key) WHERE dedup_key <> '' DO NOTHING;
    GET DIAGNOSTICS n = ROW_COUNT;
    RETURN n = 1;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_outbox_append(uuid, text, uuid, text, timestamptz, text, jsonb) FROM PUBLIC;

-- For the functions of a module that record a ceiling reached by an organization: the kernel names the
-- type (p_kind is 'threshold_reached' or 'exhausted'). Called by the functions of the owner only.
CREATE FUNCTION pandokos.organization_limit_event_append(p_organization uuid, p_kind text, p_subject text, p_dedup_key text,
                                                         p_data jsonb) RETURNS boolean
    LANGUAGE sql
    SET search_path = pg_catalog, pg_temp
    RETURN pandokos.organization_outbox_append(p_organization, 'io.pandokos.organization.limit_' || p_kind || '.v1', NULL,
                                               p_subject, NULL, p_dedup_key, p_data);
REVOKE ALL ON FUNCTION pandokos.organization_limit_event_append(uuid, text, text, text, jsonb) FROM PUBLIC;

-- In the session of an organization: numbers the committed events that have no number yet, in the order
-- they were recorded, and returns the last number of the stream.
CREATE FUNCTION pandokos.organization_outbox_sequence() RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
    v_last     bigint;
    n          bigint;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_outbox_sequence needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    INSERT INTO pandokos.organization_outbox_stream (organization_id) VALUES (o) ON CONFLICT (organization_id) DO NOTHING;
    SELECT s.last_seq INTO v_last FROM pandokos.organization_outbox_stream s WHERE s.organization_id = o FOR UPDATE;
    WITH pending AS (
        SELECT e.id, pg_catalog.row_number() OVER (ORDER BY e.recorded_at, e.id) AS n
          FROM pandokos.organization_outbox_event e WHERE e.organization_id = o AND e.seq IS NULL
    ), numbered AS (
        UPDATE pandokos.organization_outbox_event e SET seq = v_last + p.n
          FROM pending p WHERE e.organization_id = o AND e.id = p.id
        RETURNING 1
    )
    SELECT pg_catalog.count(*) INTO n FROM numbered;
    IF n > 0 THEN
        UPDATE pandokos.organization_outbox_stream SET last_seq = v_last + n WHERE organization_id = o;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_last + n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_outbox_sequence() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_outbox_sequence() TO pandokos_admin, pandokos_worker;

-- In platform scope, by the worker: removes the events of every organization recorded before p_before.
-- Returns the number of rows removed.
CREATE FUNCTION pandokos.organization_outbox_retention(p_before timestamptz) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_outbox_retention needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_before IS NULL OR p_before > pg_catalog.now() THEN
        RAISE EXCEPTION 'invalid retention' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.organization_outbox_event e WHERE e.recorded_at < p_before;
    GET DIAGNOSTICS n = ROW_COUNT;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_outbox_retention(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_outbox_retention(timestamptz) TO pandokos_worker;

-- 3. The events of the lifecycle of an organization's tenants.

-- A tenant joins an organization: io.pandokos.organization.tenant_created.v1.
CREATE FUNCTION pandokos.organization_tenant_outbox() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_name     text;
    v_ref      text;
BEGIN
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT t.name, t.external_reference INTO v_name, v_ref FROM pandokos.tenant t WHERE t.id = NEW.tenant_id;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.organization_outbox_append(NEW.organization_id, 'io.pandokos.organization.tenant_created.v1',
        NEW.tenant_id, NEW.tenant_id::text, NULL, '',
        pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'name', v_name, 'external_reference', NULLIF(v_ref, '')));
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_outbox() FROM PUBLIC;
CREATE TRIGGER organization_tenant_outbox AFTER INSERT ON pandokos.organization_tenant
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_tenant_outbox();

-- A tenant is suspended or reactivated, by whoever: called by tenant_guard, and by a trigger only (a role
-- that may change the state of a tenant may execute it, and cannot write an event with it).
CREATE FUNCTION pandokos.organization_tenant_event(p_tenant uuid, p_state text, p_name text, p_external_reference text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF pg_catalog.pg_trigger_depth() = 0 OR p_state NOT IN ('active', 'suspended') THEN
        RAISE EXCEPTION 'organization_tenant_event is called by the guard of the tenant table' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pandokos.organization_outbox_append(
        (SELECT l.organization_id FROM pandokos.organization_tenant l WHERE l.tenant_id = p_tenant),
        CASE p_state WHEN 'suspended' THEN 'io.pandokos.organization.tenant_suspended.v1'
                     ELSE 'io.pandokos.organization.tenant_reactivated.v1' END,
        p_tenant, p_tenant::text, NULL, '',
        pg_catalog.jsonb_build_object('tenant_id', p_tenant, 'name', p_name, 'external_reference', NULLIF(p_external_reference, '')));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_event(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_tenant_event(uuid, text, text, text) TO pandokos_admin, pandokos_worker;


-- The body of migration 0001, with the event of a suspension and of a reactivation.
CREATE OR REPLACE FUNCTION pandokos.tenant_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'tenant rows are never deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.state <> 'provisioning' THEN
            RAISE EXCEPTION 'a tenant is created in state provisioning' USING ERRCODE = 'check_violation';
        END IF;
        NEW.created_at := now();
        NEW.updated_at := now();
        NEW.state_changed_at := now();
        RETURN NEW;
    END IF;
    IF NEW.id <> OLD.id THEN
        RAISE EXCEPTION 'the tenant id is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.state = 'deleted' THEN
        RAISE EXCEPTION 'a deleted tenant cannot be changed' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    NEW.updated_at := now();
    NEW.state_changed_at := OLD.state_changed_at;
    IF NEW.state <> OLD.state THEN
        IF (OLD.state, NEW.state) NOT IN (
            ('provisioning', 'active'),
            ('provisioning', 'deleting'),
            ('active', 'suspended'),
            ('active', 'deleting'),
            ('suspended', 'active'),
            ('suspended', 'deleting'),
            ('deleting', 'deleted')
        ) THEN
            RAISE EXCEPTION 'invalid tenant state transition from % to %', OLD.state, NEW.state
                USING ERRCODE = 'check_violation';
        END IF;
        NEW.state_changed_at := now();
        IF (OLD.state, NEW.state) IN (('active', 'suspended'), ('suspended', 'active')) THEN
            PERFORM pandokos.organization_tenant_event(NEW.id, NEW.state, NEW.name, NEW.external_reference);
        END IF;
    END IF;
    RETURN NEW;
END
$$;

-- The body of migration 0017, with the same three facts in the log of the tenant's organization.
CREATE OR REPLACE FUNCTION pandokos.tenant_deletion_outbox() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_tenant   uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END;
    v_org      uuid;
BEGIN
    SELECT l.organization_id INTO v_org FROM pandokos.organization_tenant l WHERE l.tenant_id = v_tenant;
    IF TG_OP = 'INSERT' THEN
        PERFORM pandokos.platform_outbox_append('io.pandokos.tenant.deletion_requested.v1', NEW.tenant_id, NEW.tenant_id::text,
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at), 'not_before', pandokos.rfc3339(NEW.not_before)));

        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deletion_requested.v1', NEW.tenant_id,
            NEW.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at), 'not_before', pandokos.rfc3339(NEW.not_before)));
    ELSIF TG_OP = 'DELETE' THEN
        PERFORM pandokos.platform_outbox_append('io.pandokos.tenant.deletion_cancelled.v1', OLD.tenant_id, OLD.tenant_id::text,
            pg_catalog.jsonb_build_object('tenant_id', OLD.tenant_id, 'external_reference', NULLIF(OLD.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(OLD.requested_at)));

        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deletion_cancelled.v1', OLD.tenant_id,
            OLD.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', OLD.tenant_id, 'external_reference', NULLIF(OLD.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(OLD.requested_at)));
    ELSIF NEW.state = 'completed' AND OLD.state <> 'completed' THEN
        PERFORM pandokos.platform_outbox_append('io.pandokos.tenant.deleted.v1', NEW.tenant_id, NEW.tenant_id::text,
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at), 'started_at', pandokos.rfc3339(NEW.started_at),
                                          'completed_at', pandokos.rfc3339(NEW.completed_at),
                                          'kek_versions', pg_catalog.to_jsonb(NEW.kek_versions),
                                          'completion_seq', NEW.completion_seq));

        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deleted.v1', NEW.tenant_id,
            NEW.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at),
                                          'completed_at', pandokos.rfc3339(NEW.completed_at)));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;

-- The body of migration 0017, with the event of a ceiling of the organization (rule_level 'organization')
-- in the log of the organization as well: the tenant's own consumption against the ceiling its organization
-- set on it.
CREATE OR REPLACE FUNCTION pandokos.limit_event_outbox() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_cost     boolean := NEW.metric IN ('cost_per_day', 'cost_per_month');
    v_data     jsonb;
BEGIN
    v_data := pg_catalog.jsonb_strip_nulls(pg_catalog.jsonb_build_object(
                'limit_event_id', NEW.id,
                'rule_id', NEW.rule_id,
                'rule_level', NEW.rule_level,
                'subject', pg_catalog.jsonb_build_object('kind', NEW.subject_kind, 'id', NULLIF(NEW.subject_id, '')),
                'provider', NULLIF(NEW.provider, ''),
                'model', NULLIF(NEW.model, ''),
                'metric', NEW.metric,
                'currency', NULLIF(NEW.currency, ''),
                'period', pg_catalog.jsonb_build_object('start', pandokos.rfc3339(NEW.period_start), 'end', pandokos.rfc3339(NEW.period_end)),
                'percent', CASE WHEN NEW.kind = 'threshold_reached' THEN NEW.percent END,
                'limit', CASE WHEN NOT v_cost THEN NEW.limit_value END,
                'amount', CASE WHEN v_cost THEN pg_catalog.trim_scale(NEW.limit_value::numeric / 1000000)::text END,
                'observed', pg_catalog.trim_scale(NEW.observed)::text));
    PERFORM pg_catalog.set_config('app.tenant_id', NEW.tenant_id::text, true);
    INSERT INTO pandokos.outbox_event (tenant_id, seq, id, type, subject, occurred_at, data)
    VALUES (NEW.tenant_id, pandokos.outbox_seq_reserve(NEW.tenant_id, 1) + 1, NEW.id,
            'io.pandokos.limit.' || NEW.kind || '.v1', NEW.rule_id::text, NEW.occurred_at, v_data);
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    IF NEW.rule_level = 'organization' THEN
        PERFORM pandokos.organization_outbox_append(
            (SELECT l.organization_id FROM pandokos.organization_tenant l WHERE l.tenant_id = NEW.tenant_id),
            'io.pandokos.organization.limit_' || NEW.kind || '.v1', NEW.tenant_id, NEW.rule_id::text, NEW.occurred_at, '',
            (v_data - 'subject' - 'rule_level') || pg_catalog.jsonb_build_object('level', 'organization', 'tenant_id', NEW.tenant_id));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;

-- 4. The webhook of an organization (organization-scoped table): one address that receives every event of
--    its log, signed. The administration writes the configuration, the worker the state of the delivery;
--    column grants keep them apart, and the admin role cannot read a sealed secret. The secret is sealed
--    under the organization's key version secret_key_version. cursor_seq is the event up to which
--    everything is settled: delivered, skipped after the last attempt, or removed by retention.

CREATE TABLE pandokos.organization_event_webhook (
    organization_id             uuid        NOT NULL,
    url                         text        NOT NULL,
    enabled                     boolean     NOT NULL DEFAULT true,
    secret                      bytea       NOT NULL,
    secret_key_version          integer     NOT NULL,
    secret_created_at           timestamptz NOT NULL DEFAULT now(),
    previous_secret             bytea,
    previous_secret_key_version integer,
    previous_secret_expires_at  timestamptz,
    resealed_at                 timestamptz,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now(),
    cursor_seq                  bigint      NOT NULL DEFAULT 0,
    failures                    integer     NOT NULL DEFAULT 0,
    failing_since               timestamptz,
    next_attempt_at             timestamptz NOT NULL DEFAULT now(),
    lease_token                 uuid,
    lease_until                 timestamptz,
    last_success_at             timestamptz,
    last_failure_at             timestamptz,
    last_error                  text        NOT NULL DEFAULT '',
    last_status                 integer,
    skipped_events              bigint      NOT NULL DEFAULT 0,
    last_skipped_seq            bigint,
    CONSTRAINT organization_event_webhook_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_event_webhook_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_event_webhook_key_fkey FOREIGN KEY (organization_id, secret_key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_event_webhook_previous_key_fkey FOREIGN KEY (organization_id, previous_secret_key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_event_webhook_url_format CHECK (char_length(url) <= 2048 AND url ~ '^https?://[^[:space:][:cntrl:]]+$'),
    CONSTRAINT organization_event_webhook_secret_length CHECK (octet_length(secret) BETWEEN 30 AND 512),
    CONSTRAINT organization_event_webhook_previous_secret CHECK (
        (previous_secret IS NULL) = (previous_secret_key_version IS NULL)
        AND (previous_secret IS NULL) = (previous_secret_expires_at IS NULL)
        AND (previous_secret IS NULL OR octet_length(previous_secret) BETWEEN 30 AND 512)),
    CONSTRAINT organization_event_webhook_state_valid CHECK (
        cursor_seq >= 0 AND failures >= 0 AND skipped_events >= 0
        AND (failures = 0) = (failing_since IS NULL)
        AND (lease_token IS NULL) = (lease_until IS NULL)
        AND last_error ~ '^[a-z_]{0,40}$'
        AND (last_status IS NULL OR last_status BETWEEN 100 AND 599))
);

-- The webhook starts at the head of the log. When the administration replaces the secret, the trigger keeps
-- the replaced one as the previous secret if the statement gives it an expiry, and drops it otherwise. When
-- the worker seals the same secrets again under another key version it says so with resealed_at, a column
-- the administration cannot write: the trigger then leaves the four columns as the statement gives them, except
-- that a previous secret whose expiry has passed is removed.
CREATE FUNCTION pandokos.organization_event_webhook_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := pg_catalog.now();
        NEW.updated_at := NEW.created_at;
        NEW.secret_created_at := NEW.created_at;
        NEW.resealed_at := NULL;
        IF pandokos.organization_scope() AND NEW.organization_id = pandokos.current_organization_id() THEN
            PERFORM pandokos.organization_outbox_sequence(); -- the events recorded so far are behind the cursor
        END IF;
        NEW.cursor_seq := COALESCE((SELECT s.last_seq FROM pandokos.organization_outbox_stream s
                                     WHERE s.organization_id = NEW.organization_id), 0);
        NEW.failures := 0;
        NEW.failing_since := NULL;
        NEW.next_attempt_at := NEW.created_at;
        NEW.lease_token := NULL;
        NEW.lease_until := NULL;
        NEW.skipped_events := 0;
        NEW.last_skipped_seq := NULL;
        RETURN NEW;
    END IF;
    IF NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'organization_id is immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    IF NEW.resealed_at IS DISTINCT FROM OLD.resealed_at THEN
        NEW.secret_created_at := OLD.secret_created_at;
        NEW.previous_secret_expires_at := OLD.previous_secret_expires_at;
        IF NEW.previous_secret_expires_at <= pg_catalog.now() THEN -- the end of the previous secret
            NEW.previous_secret := NULL;
            NEW.previous_secret_key_version := NULL;
            NEW.previous_secret_expires_at := NULL;
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.secret IS DISTINCT FROM OLD.secret THEN
        NEW.secret_created_at := pg_catalog.now();
        IF NEW.previous_secret_expires_at IS NOT NULL THEN
            NEW.previous_secret := OLD.secret;
            NEW.previous_secret_key_version := OLD.secret_key_version;
        END IF;
    END IF;
    IF NEW.previous_secret_expires_at IS NULL THEN
        NEW.previous_secret := NULL;
        NEW.previous_secret_key_version := NULL;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_event_webhook_guard() FROM PUBLIC;
CREATE TRIGGER organization_event_webhook_guard BEFORE INSERT OR UPDATE ON pandokos.organization_event_webhook
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_event_webhook_guard();

ALTER TABLE pandokos.organization_event_webhook ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_event_webhook FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_event_webhook_owner ON pandokos.organization_event_webhook
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_event_webhook
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

GRANT SELECT ON pandokos.organization_event_webhook TO pandokos_worker;
GRANT SELECT (organization_id, url, enabled, secret_key_version, secret_created_at, previous_secret_key_version,
              previous_secret_expires_at, resealed_at, created_at, updated_at, cursor_seq, failures, failing_since,
              next_attempt_at, lease_token, lease_until, last_success_at, last_failure_at, last_error, last_status,
              skipped_events, last_skipped_seq)
    ON pandokos.organization_event_webhook TO pandokos_admin;
GRANT INSERT (organization_id, url, enabled, secret, secret_key_version) ON pandokos.organization_event_webhook TO pandokos_admin;
GRANT UPDATE (url, enabled, secret, secret_key_version, previous_secret_expires_at, updated_at, failures, failing_since,
              next_attempt_at, lease_token, lease_until)
    ON pandokos.organization_event_webhook TO pandokos_admin;
GRANT DELETE ON pandokos.organization_event_webhook TO pandokos_admin;
GRANT UPDATE (cursor_seq, failures, failing_since, next_attempt_at, lease_token, lease_until, last_success_at,
              last_failure_at, last_error, last_status, skipped_events, last_skipped_seq,
              secret, secret_key_version, previous_secret, previous_secret_key_version, resealed_at)
    ON pandokos.organization_event_webhook TO pandokos_worker;

-- In platform scope, by the worker: the organizations whose webhook has something to send now. Ids only.
CREATE FUNCTION pandokos.organization_webhooks_due(p_limit integer) RETURNS SETOF uuid
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'organization_webhooks_due needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_limit IS NULL OR p_limit NOT BETWEEN 1 AND 1000 THEN
        RAISE EXCEPTION 'invalid limit' USING ERRCODE = 'check_violation';
    END IF;
    RETURN QUERY
        SELECT w.organization_id FROM pandokos.organization_event_webhook w
         WHERE w.enabled AND w.next_attempt_at <= pg_catalog.now()
           AND (w.lease_until IS NULL OR w.lease_until < pg_catalog.now())
           AND EXISTS (SELECT 1 FROM pandokos.organization_outbox_event e
                        WHERE e.organization_id = w.organization_id AND (e.seq IS NULL OR e.seq > w.cursor_seq))
         ORDER BY w.next_attempt_at LIMIT p_limit;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_webhooks_due(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_webhooks_due(integer) TO pandokos_worker;

-- In the session of an organization: one version of its key (p_version), or the active one (NULL), for the
-- secrets the organization itself owns. One organization, one version.
CREATE FUNCTION pandokos.organization_session_kek(p_version integer)
    RETURNS TABLE (organization_id uuid, version integer, state text, kek_version text, wrapped_key bytea)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_session_kek needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT k.organization_id, k.version, k.state, k.kek_version, k.wrapped_key
          FROM pandokos.organization_kek k
         WHERE k.organization_id = o AND (k.version = p_version OR (p_version IS NULL AND k.state = 'active'));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_session_kek(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_session_kek(integer) TO pandokos_admin, pandokos_worker;


-- The body of migration 0021: a retiring version that still seals a secret of the organization's webhook is
-- not retired; the worker seals the secret again under the active version first.
CREATE OR REPLACE FUNCTION pandokos.organization_kek_retire(p_organization uuid) RETURNS integer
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
        IF EXISTS (SELECT 1 FROM pandokos.organization_event_webhook w
                    WHERE w.organization_id = p_organization
                      AND (w.secret_key_version = r.version OR w.previous_secret_key_version = r.version)) THEN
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

-- The body of migration 0022, with the webhook and the event log of the organization: both go before its keys
-- are destroyed.
CREATE OR REPLACE FUNCTION pandokos.organization_erase(p_organization uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_state    text;
    v_versions text[];
    v_keks     integer;
    v_keys     integer;
    v_users    integer;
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
    DELETE FROM pandokos.organization_event_webhook WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.organization_outbox_event WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    DELETE FROM pandokos.organization_outbox_stream WHERE organization_id = p_organization;
    SELECT COALESCE(pg_catalog.array_agg(DISTINCT k.kek_version ORDER BY k.kek_version), '{}') INTO v_versions
      FROM pandokos.organization_kek k WHERE k.organization_id = p_organization AND k.kek_version IS NOT NULL;
    UPDATE pandokos.organization_kek SET state = 'retired' WHERE organization_id = p_organization AND state <> 'retired';
    GET DIAGNOSTICS v_keks = ROW_COUNT;
    DELETE FROM pandokos.identity_mapping WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_issuer WHERE organization_id = p_organization;
    DELETE FROM pandokos.organization_key WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_keys = ROW_COUNT;
    DELETE FROM pandokos.organization_service_account WHERE organization_id = p_organization;
    UPDATE pandokos.app_user u SET state = 'disabled', display_name = '', email = ''
      FROM pandokos.organization_user ou WHERE ou.organization_id = p_organization AND ou.user_id = u.id;
    DELETE FROM pandokos.user_session s USING pandokos.organization_user ou
     WHERE ou.organization_id = p_organization AND ou.user_id = s.user_id;
    DELETE FROM pandokos.organization_local_account WHERE organization_id = p_organization;
    GET DIAGNOSTICS v_users = ROW_COUNT;
    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES (p_organization, 'platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('platform', 'deletion', 'organization.delete_complete', 'organization', p_organization::text, 'success',
            pg_catalog.jsonb_build_object('key_versions_destroyed', v_keks, 'keys_removed', v_keys, 'accounts_removed', v_users,
                                          'kek_versions', pg_catalog.to_jsonb(v_versions)));
    UPDATE pandokos.organization SET state = 'deleted' WHERE id = p_organization;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN 'erased';
END
$$;
