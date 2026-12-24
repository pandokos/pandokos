-- pandokos:compatible-from 38
-- The policies of pseudonymization: what a tenant protects, and which of its service accounts follow which policy.
-- Additive: a binary of the previous release ignores these tables.

CREATE TABLE pandokos.pseudonymization_policy (
    tenant_id      uuid        NOT NULL,
    id             uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name           text        NOT NULL,
    description    text        NOT NULL DEFAULT '',
    is_default     boolean     NOT NULL DEFAULT false,
    kinds          text[]      NOT NULL,
    ordinary_words text        NOT NULL DEFAULT 'second_sign',
    labels         text        NOT NULL DEFAULT 'en',
    unreadable     text        NOT NULL DEFAULT 'refuse',
    exempt_models  text[]      NOT NULL DEFAULT '{}',
    patterns       integer     NOT NULL DEFAULT 0,
    terms          integer     NOT NULL DEFAULT 0,
    allowed        integer     NOT NULL DEFAULT 0,
    key_version    integer,
    sealed         bytea,
    content_lost   boolean     NOT NULL DEFAULT false,
    version        bigint      NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_policy_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_policy_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_policy_name_key UNIQUE (tenant_id, name),
    CONSTRAINT pseudonymization_policy_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT pseudonymization_policy_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY['email', 'phone', 'tax_code', 'iban',
        'card', 'vat', 'name', 'address']::text[]),
    CONSTRAINT pseudonymization_policy_ordinary_valid CHECK (ordinary_words IN ('second_sign', 'always')),
    CONSTRAINT pseudonymization_policy_labels_valid CHECK (labels IN ('en', 'it')),
    CONSTRAINT pseudonymization_policy_unreadable_valid CHECK (unreadable IN ('refuse', 'allow')),
    CONSTRAINT pseudonymization_policy_models_count CHECK (cardinality(exempt_models) <= 50),
    CONSTRAINT pseudonymization_policy_counts CHECK (patterns BETWEEN 0 AND 20 AND terms BETWEEN 0 AND 2000
        AND allowed BETWEEN 0 AND 200),
    CONSTRAINT pseudonymization_policy_sealed_whole CHECK ((sealed IS NULL) = (key_version IS NULL)),
    CONSTRAINT pseudonymization_policy_sealed_length CHECK (sealed IS NULL OR octet_length(sealed) BETWEEN 30 AND 786432),
    CONSTRAINT pseudonymization_policy_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT pseudonymization_policy_lost CHECK (NOT content_lost OR sealed IS NULL),
    CONSTRAINT pseudonymization_policy_content CHECK (patterns + terms + allowed = 0 OR sealed IS NOT NULL OR content_lost)
);
CREATE UNIQUE INDEX pseudonymization_policy_default ON pandokos.pseudonymization_policy (tenant_id) WHERE is_default;

CREATE TABLE pandokos.pseudonymization_binding (
    tenant_id          uuid        NOT NULL,
    service_account_id uuid        NOT NULL,
    policy_id          uuid,
    exempt             boolean     NOT NULL DEFAULT false,
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_binding_pkey PRIMARY KEY (tenant_id, service_account_id),
    CONSTRAINT pseudonymization_binding_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_binding_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_binding_policy_fkey FOREIGN KEY (tenant_id, policy_id)
        REFERENCES pandokos.pseudonymization_policy (tenant_id, id),
    CONSTRAINT pseudonymization_binding_one CHECK ((policy_id IS NULL) = exempt)
);
CREATE INDEX pseudonymization_binding_policy ON pandokos.pseudonymization_binding (tenant_id, policy_id)
    WHERE policy_id IS NOT NULL;

-- A policy keeps its identifier and its name, which an audit row and a binding name, and its version only grows.
CREATE FUNCTION pandokos.pseudonymization_policy_fixed() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'the identifier and the name of a policy are immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.version < OLD.version THEN
        RAISE EXCEPTION 'the version of a policy never goes down' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.pseudonymization_policy_fixed() FROM PUBLIC;

CREATE TRIGGER pseudonymization_policy_fixed BEFORE UPDATE ON pandokos.pseudonymization_policy
    FOR EACH ROW EXECUTE FUNCTION pandokos.pseudonymization_policy_fixed();
CREATE TRIGGER pseudonymization_policy_tenant_open BEFORE INSERT ON pandokos.pseudonymization_policy
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER pseudonymization_binding_tenant_open BEFORE INSERT ON pandokos.pseudonymization_binding
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.pseudonymization_policy ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_policy FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_policy
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
ALTER TABLE pandokos.pseudonymization_binding ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_binding FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.pseudonymization_binding
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

-- The administration writes the policies and the bindings. The worker erases them and never reads a sealed
-- content. The gateway has no privilege.
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_policy TO pandokos_admin;
GRANT UPDATE (description, is_default, kinds, ordinary_words, labels, unreadable, exempt_models, patterns, terms,
    allowed, key_version, sealed, content_lost, version, updated_at) ON pandokos.pseudonymization_policy TO pandokos_admin;
GRANT SELECT (tenant_id, id, name, description, is_default, kinds, ordinary_words, labels, unreadable, exempt_models,
    patterns, terms, allowed, key_version, content_lost, version, created_at, updated_at)
    ON pandokos.pseudonymization_policy TO pandokos_worker;
GRANT DELETE ON pandokos.pseudonymization_policy TO pandokos_worker;
GRANT SELECT, INSERT, DELETE ON pandokos.pseudonymization_binding TO pandokos_admin;
GRANT UPDATE (policy_id, exempt, updated_at) ON pandokos.pseudonymization_binding TO pandokos_admin;
GRANT SELECT, DELETE ON pandokos.pseudonymization_binding TO pandokos_worker;
