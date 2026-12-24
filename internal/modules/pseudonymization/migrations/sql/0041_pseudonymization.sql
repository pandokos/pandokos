-- pandokos:compatible-from 38
-- The vault of pseudonymization: the scopes of a tenant, the values they hold, sealed, with their numbers, and the
-- people declared in them. Additive: a binary of the previous release ignores these tables. No foreign key acts on
-- a deletion: the code deletes in a fixed order.

CREATE TABLE pandokos.pseudonymization_settings (
    tenant_id             uuid        NOT NULL,
    default_restore       text        NOT NULL DEFAULT 'normalized',
    default_similar_words boolean     NOT NULL DEFAULT false,
    unused_retention_days integer,
    scopes                integer     NOT NULL DEFAULT 0,
    name_key_version      integer,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_settings_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT pseudonymization_settings_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_settings_restore_valid CHECK (default_restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_settings_similar_normalized CHECK (default_restore <> 'exact' OR NOT default_similar_words),
    CONSTRAINT pseudonymization_settings_retention_range CHECK (unused_retention_days BETWEEN 1 AND 3650),
    CONSTRAINT pseudonymization_settings_scopes_range CHECK (scopes BETWEEN 0 AND 1000000),
    CONSTRAINT pseudonymization_settings_name_key_version_positive CHECK (name_key_version >= 1)
);

CREATE TABLE pandokos.pseudonymization_scope (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name          text,
    name_lookup   bytea,
    restore       text        NOT NULL,
    similar_words boolean     NOT NULL DEFAULT false,
    retired_into  uuid,
    version       bigint      NOT NULL DEFAULT 0,
    entries       integer     NOT NULL DEFAULT 0,
    people        integer     NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    erased_at     timestamptz,
    CONSTRAINT pseudonymization_scope_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_scope_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_scope_name_key UNIQUE (tenant_id, name),
    CONSTRAINT pseudonymization_scope_name_lookup_key UNIQUE (tenant_id, name_lookup),
    CONSTRAINT pseudonymization_scope_name_one CHECK ((name IS NULL) <> (name_lookup IS NULL)),
    CONSTRAINT pseudonymization_scope_name_format CHECK (name IS NULL OR name ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    CONSTRAINT pseudonymization_scope_name_lookup_length CHECK (name_lookup IS NULL OR octet_length(name_lookup) = 16),
    CONSTRAINT pseudonymization_scope_restore_valid CHECK (restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_scope_similar_normalized CHECK (restore <> 'exact' OR NOT similar_words),
    CONSTRAINT pseudonymization_scope_retired_fkey FOREIGN KEY (tenant_id, retired_into)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_scope_retired_other CHECK (retired_into IS NULL OR retired_into <> id),
    CONSTRAINT pseudonymization_scope_counts CHECK (entries BETWEEN 0 AND 11000 AND people BETWEEN 0 AND 1000)
);
CREATE INDEX pseudonymization_scope_retired ON pandokos.pseudonymization_scope (tenant_id, retired_into)
    WHERE retired_into IS NOT NULL;

CREATE TABLE pandokos.pseudonymization_counter (
    tenant_id uuid    NOT NULL,
    scope_id  uuid    NOT NULL,
    series    text    NOT NULL,
    last      integer NOT NULL,
    CONSTRAINT pseudonymization_counter_pkey PRIMARY KEY (tenant_id, scope_id, series),
    CONSTRAINT pseudonymization_counter_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_counter_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_counter_series_format CHECK (series ~ '^([a-z_]{2,16}|other:[A-Z]{2,16})$'),
    CONSTRAINT pseudonymization_counter_last_range CHECK (last BETWEEN 1 AND 999999)
);

CREATE TABLE pandokos.pseudonymization_entry (
    tenant_id    uuid        NOT NULL,
    id           uuid        NOT NULL,
    scope_id     uuid        NOT NULL,
    kind         text        NOT NULL,
    label        text        NOT NULL DEFAULT '',
    number       integer     NOT NULL,
    role         text,
    as_number    boolean     NOT NULL DEFAULT false,
    part         boolean     NOT NULL DEFAULT false,
    alias_of     uuid,
    lookup       bytea       NOT NULL,
    key_version  integer     NOT NULL,
    sealed       bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_on date        NOT NULL DEFAULT CURRENT_DATE,
    CONSTRAINT pseudonymization_entry_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_entry_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_entry_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_entry_lookup_key UNIQUE (tenant_id, scope_id, kind, lookup),
    CONSTRAINT pseudonymization_entry_number_key UNIQUE (tenant_id, scope_id, kind, label, number),
    CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN ('name', 'address', 'email', 'phone', 'tax_code',
        'iban', 'card', 'vat', 'text', 'other')),
    CONSTRAINT pseudonymization_entry_label CHECK ((kind = 'other') = (label <> '') AND label ~ '^([A-Z]{2,16})?$'),
    CONSTRAINT pseudonymization_entry_number_range CHECK (number BETWEEN 1 AND 999999),
    CONSTRAINT pseudonymization_entry_role CHECK ((kind = 'name') = (role IS NOT NULL)
        AND (role IS NULL OR role IN ('given', 'family'))),
    CONSTRAINT pseudonymization_entry_alias_fkey FOREIGN KEY (tenant_id, alias_of)
        REFERENCES pandokos.pseudonymization_entry (tenant_id, id),
    CONSTRAINT pseudonymization_entry_alias_name CHECK (alias_of IS NULL OR (kind = 'name' AND alias_of <> id)),
    CONSTRAINT pseudonymization_entry_marks CHECK (NOT (as_number OR part) OR kind NOT IN ('name', 'text')),
    CONSTRAINT pseudonymization_entry_lookup_length CHECK (octet_length(lookup) = 16),
    CONSTRAINT pseudonymization_entry_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT pseudonymization_entry_sealed_length CHECK (octet_length(sealed) BETWEEN 30 AND 640)
);
CREATE INDEX pseudonymization_entry_unused ON pandokos.pseudonymization_entry (tenant_id, last_used_on);
CREATE INDEX pseudonymization_entry_alias ON pandokos.pseudonymization_entry (tenant_id, alias_of) WHERE alias_of IS NOT NULL;

CREATE TABLE pandokos.pseudonymization_person (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    scope_id    uuid        NOT NULL,
    external_id text        NOT NULL,
    number      integer     NOT NULL,
    active      boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_person_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_person_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_person_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_person_external_key UNIQUE (tenant_id, scope_id, external_id),
    CONSTRAINT pseudonymization_person_number_key UNIQUE (tenant_id, scope_id, number),
    CONSTRAINT pseudonymization_person_external_format CHECK (external_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    CONSTRAINT pseudonymization_person_number_range CHECK (number BETWEEN 1 AND 999999)
);

CREATE TABLE pandokos.pseudonymization_person_entry (
    tenant_id uuid     NOT NULL,
    person_id uuid     NOT NULL,
    form      smallint NOT NULL,
    position  smallint NOT NULL,
    entry_id  uuid     NOT NULL,
    CONSTRAINT pseudonymization_person_entry_pkey PRIMARY KEY (tenant_id, person_id, form, position),
    CONSTRAINT pseudonymization_person_entry_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_person_entry_person_fkey FOREIGN KEY (tenant_id, person_id)
        REFERENCES pandokos.pseudonymization_person (tenant_id, id),
    CONSTRAINT pseudonymization_person_entry_entry_fkey FOREIGN KEY (tenant_id, entry_id)
        REFERENCES pandokos.pseudonymization_entry (tenant_id, id),
    CONSTRAINT pseudonymization_person_entry_form_range CHECK (form BETWEEN 0 AND 16),
    CONSTRAINT pseudonymization_person_entry_position_range CHECK (position BETWEEN 0 AND 255)
);
CREATE INDEX pseudonymization_person_entry_entry ON pandokos.pseudonymization_person_entry (tenant_id, entry_id);

-- A number is never issued twice: the last one issued in a series of a scope never goes down.
CREATE FUNCTION pandokos.pseudonymization_counter_monotonic() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.last < OLD.last THEN
        RAISE EXCEPTION 'the last number of a series never goes down' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_counter_monotonic() FROM PUBLIC;

-- A scope keeps its identifier, to which its blind indexes are bound, and its restore mode once it holds a value
-- or a person.
CREATE FUNCTION pandokos.pseudonymization_scope_fixed() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.id <> OLD.id THEN
        RAISE EXCEPTION 'the identifier of a scope is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.restore <> OLD.restore AND (OLD.entries <> 0 OR OLD.people <> 0) THEN
        RAISE EXCEPTION 'the restore mode of a scope that holds a value or a person is immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_scope_fixed() FROM PUBLIC;

CREATE TRIGGER pseudonymization_counter_monotonic BEFORE UPDATE ON pandokos.pseudonymization_counter
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_counter_monotonic();
CREATE TRIGGER pseudonymization_scope_fixed BEFORE UPDATE ON pandokos.pseudonymization_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_scope_fixed();
CREATE TRIGGER pseudonymization_settings_tenant_open BEFORE INSERT ON pandokos.pseudonymization_settings
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_scope_tenant_open BEFORE INSERT ON pandokos.pseudonymization_scope
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_counter_tenant_open BEFORE INSERT ON pandokos.pseudonymization_counter
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_entry_tenant_open BEFORE INSERT ON pandokos.pseudonymization_entry
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_person_tenant_open BEFORE INSERT ON pandokos.pseudonymization_person
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_person_entry_tenant_open BEFORE INSERT ON pandokos.pseudonymization_person_entry
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.pseudonymization_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_settings
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_scope ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_scope FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_scope
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_counter ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_counter FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_counter
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_entry ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_entry FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_entry
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_person ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_person FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_person
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_person_entry ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_person_entry FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_person_entry
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

-- The administration reads and writes the vault. The worker erases it, locks what it deletes and rewrites the
-- declarations that held a deleted value; it never reads a sealed value. The gateway has no privilege.
GRANT SELECT, INSERT ON pandokos.pseudonymization_settings TO pandokos_admin;
GRANT UPDATE (default_restore, default_similar_words, unused_retention_days, scopes, name_key_version, updated_at) ON pandokos.pseudonymization_settings TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_settings TO pandokos_worker;
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_scope TO pandokos_admin;
GRANT UPDATE (name, name_lookup, restore, similar_words, retired_into, version, entries, people, erased_at) ON pandokos.pseudonymization_scope TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_scope TO pandokos_worker;
GRANT UPDATE (version, entries) ON pandokos.pseudonymization_scope TO pandokos_worker;
GRANT SELECT, INSERT ON pandokos.pseudonymization_counter TO pandokos_admin;
GRANT UPDATE (last) ON pandokos.pseudonymization_counter TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_counter TO pandokos_worker;
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_entry TO pandokos_admin;
GRANT UPDATE (role, alias_of, last_used_on) ON pandokos.pseudonymization_entry TO pandokos_admin;
GRANT SELECT (tenant_id, id, scope_id, kind, label, number, role, as_number, part, alias_of, lookup, key_version,
    created_at, last_used_on) ON pandokos.pseudonymization_entry TO pandokos_worker;
GRANT UPDATE (last_used_on) ON pandokos.pseudonymization_entry TO pandokos_worker;
GRANT DELETE ON pandokos.pseudonymization_entry TO pandokos_worker;
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_person TO pandokos_admin;
GRANT UPDATE (active) ON pandokos.pseudonymization_person TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_person TO pandokos_worker;
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_person_entry TO pandokos_admin;
GRANT UPDATE (form, position) ON pandokos.pseudonymization_person_entry TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_person_entry TO pandokos_worker;
GRANT UPDATE (form, position) ON pandokos.pseudonymization_person_entry TO pandokos_worker;
