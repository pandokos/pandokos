-- pandokos:compatible-from 20
-- 0026_organization_cells: what sprint 13.4 adds for cells (ADR 0095) and for the transit key of an
-- organization (ADR 0097). The three questions a cell pinned to an organization asks the database, and the
-- record of the key an organization has in the key service. Additive: a binary built for schema 20 keeps
-- working (ADR 0082). Runs in one transaction as pandokos_owner. Every name is schema-qualified.

-- 1. The pin of a cell to an organization. The functions run with no tenant and no scope
--    (store.DB.Unscoped) and return an identifier, a boolean or a number, never a row.

-- The organization of a tenant, for a cell still configured with the tenant of v0.4; NULL for a tenant that
-- is not here or has no organization.
CREATE FUNCTION pandokos.cell_organization_of(p_tenant uuid) RETURNS uuid
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
BEGIN
    IF p_tenant IS NULL THEN
        RAISE EXCEPTION 'cell_organization_of needs the tenant' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    SELECT l.organization_id INTO v_org FROM pandokos.organization_tenant l WHERE l.tenant_id = p_tenant;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_org;
END
$$;

-- Whether the tenant belongs to the organization the cell is pinned to.
CREATE FUNCTION pandokos.cell_organization_holds(p_organization uuid, p_tenant uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_holds    boolean;
BEGIN
    IF p_organization IS NULL OR p_tenant IS NULL THEN
        RAISE EXCEPTION 'cell_organization_holds needs the organization and the tenant' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    v_holds := EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                        WHERE l.organization_id = p_organization AND l.tenant_id = p_tenant);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_holds;
END
$$;

-- What the database holds outside the pinned organization, in any state: the tenants that are not its own
-- (a tenant without organization included) and the other organizations. A deleted organization keeps its row
-- and its audit log, and a deleted tenant its kept records: another customer's data at rest (ADR 0084 point 3).
CREATE FUNCTION pandokos.cell_outside_organization(p_organization uuid) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
    m          bigint;
BEGIN
    IF p_organization IS NULL THEN
        RAISE EXCEPTION 'cell_outside_organization needs the pinned organization' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT pg_catalog.count(*) INTO n FROM pandokos.tenant t
     WHERE NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                        WHERE l.tenant_id = t.id AND l.organization_id = p_organization);
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    SELECT pg_catalog.count(*) INTO m FROM pandokos.organization o WHERE o.id <> p_organization;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n + m;
END
$$;

REVOKE ALL ON FUNCTION pandokos.cell_organization_of(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.cell_organization_holds(uuid, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.cell_outside_organization(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.cell_organization_of(uuid) TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT EXECUTE ON FUNCTION pandokos.cell_organization_holds(uuid, uuid) TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT EXECUTE ON FUNCTION pandokos.cell_outside_organization(uuid) TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 2. The key an organization has in the key service (platform scope only: the platform holds the keys).
--    One row per organization that was given one: its name there, and when it was destroyed. The key itself
--    is never here.

CREATE TABLE pandokos.organization_transit_key (
    organization_id uuid        NOT NULL,
    name            text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    destroyed_at    timestamptz,
    CONSTRAINT organization_transit_key_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_transit_key_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_transit_key_name_key UNIQUE (name),
    CONSTRAINT organization_transit_key_name_format CHECK (name ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,89}$')
);

-- A row is written once, for an organization that may still get a key (organization_kek_open holds its row
-- against an erasure); its name never changes; destroyed_at is set once; no row is deleted.
CREATE FUNCTION pandokos.organization_transit_key_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'the record of a transit key is never deleted' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        PERFORM pandokos.organization_kek_open(NEW.organization_id);
        NEW.created_at := pg_catalog.now();
        NEW.destroyed_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.organization_id <> OLD.organization_id OR NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'organization_id and name are immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    IF OLD.destroyed_at IS NOT NULL THEN
        NEW.destroyed_at := OLD.destroyed_at;
    ELSIF NEW.destroyed_at IS NOT NULL THEN
        NEW.destroyed_at := pg_catalog.now();
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_transit_key_guard() FROM PUBLIC;

CREATE TRIGGER organization_transit_key_guard BEFORE INSERT OR UPDATE OR DELETE ON pandokos.organization_transit_key
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_transit_key_guard();
CREATE TRIGGER organization_transit_key_no_truncate BEFORE TRUNCATE ON pandokos.organization_transit_key
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.append_only();

ALTER TABLE pandokos.organization_transit_key ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_transit_key FORCE ROW LEVEL SECURITY;

CREATE POLICY organization_transit_key_owner ON pandokos.organization_transit_key
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_transit_key_platform ON pandokos.organization_transit_key
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.platform_scope()))
    WITH CHECK ((SELECT pandokos.platform_scope()));

GRANT SELECT ON pandokos.organization_transit_key TO pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, name) ON pandokos.organization_transit_key TO pandokos_admin, pandokos_worker;
GRANT UPDATE (destroyed_at) ON pandokos.organization_transit_key TO pandokos_worker;
