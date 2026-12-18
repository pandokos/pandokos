# Sprint 13.1 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1, C2, C3, C4, C5, C6, C7, D, E, F. **Each is one commit** (C4 and C5 may each be two: the document
  and generated code, then the handlers); the tree builds after each and the commands under "Done when"
  pass.
- **Risk marks.** Five parts get a second reviewer before the next part starts: **A** (the migration),
  **C1** (the scope and the principals), **C2** (the keyring: the form of stored keys), **C3** (the rewrap
  of existing data keys) and **C5** (the organization's routes into tenants).
- Suggested grouping: A alone; B one agent (may be two: database tests, then API tests); C1 alone; C2 with
  C3; C4 alone; C5 alone; C6 with C7 and D; E one agent; F one agent that did none of the others.
- **Open points that block:** O-1, O-2 and O-10 before A; O-4, O-9 before C1; O-3 before C2; O-5, O-6, O-8
  before A; O-7, O-11 before C4. If the maintainer decides against a recommendation, stop: the part as
  written does not apply.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for (`commit.gpgsign`, SSH): never disable it.
   No co-author line, no attribution line, no tool footer, no link to a session and no mention of an
   assistant or of a model in any commit message, pull request title or description, comment, review,
   release text or file.
2. **Tests first.** Part B writes the tests of §9; a C part makes its tests pass and does not weaken an
   assertion. If an assertion seems wrong, stop and ask.
3. **The migration is part A's text.** A later part that needs a change to `0021_organizations.sql` changes
   that file (it is not released yet), regenerates `migrations.sum`, re-runs T-1401 to T-1425 and says so in
   its report. No part adds a file `0022`.
4. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/history/`,
   `test/fixtures/vault/v0.4-sealed.json`, `test/fixtures/v0.4/`, or a migration `0001` to `0020`. A v0.4
   fixture that stops matching means behaviour changed: fix the code, or, for a difference §5 states, list
   it in the test where sprint 14.3 keeps its documented differences.
5. **No secret anywhere.** Keys in tests are generated in the test or are the published sequence of T-301.
   No committed line that gitleaks reports, fixtures included: do not put a field or variable whose name
   contains `key`, `secret`, `token`, `auth`, `api`, `credential` or `password` next to a hex or base64
   literal; name it `wrapped_dek`, `sealed` or the like and map it in the test. Never add an allowlist
   entry to `.gitleaks.toml`. `make secrets` prints `no leaks found` before every commit.
6. **Canaries.** Wherever a part handles key material or a key's secret, its tests plant a recognisable
   value and search logs, errors, problem bodies, audit details, metrics and notifications for it (T-1434).
7. **Isolation.** No Go code but `internal/kernel/store` sets `app.scope`, `app.organization_id` or
   `app.tenant_id`. No statement reads a tenant-scoped table in an organization transaction before
   `BindOrganizationTenant`. A new table or definer function is added to the harness in the same commit.
8. Never invent a digest, a commit ID or a version: where one is needed, run the command the part names
   and paste its output.
9. English, in the style of the surrounding files. KISS: no option, layer or abstraction the design does
   not name.

## Environment

```sh
make db-up valkey-up                 # or a local PostgreSQL 16; see local/testdb/env
go build ./... && go vet ./... && make test-nodb     # "the short loop"
make test                            # everything of the root module
make generate && make generate-check # apigen, permdoc, event schemas, sqlc
make migrations-sum                  # after any change to a migration
make secrets                         # gitleaks, with the fixtures
make previous-binary && make test-upgrade            # parts A, C3, D, F
make transit-up && make test-transit                 # parts C2, C3, F
make test-sdk                                        # parts C4, C5, F
PATH="$PWD/local/tools:$PATH" make lint
```

If a container image cannot be pulled, say so in the report of the part; the suite then runs in CI only.

## Part A — Migration, scope and harness ⚠ second review (commit: `feat(store): organizations, the organization scope and the adoption of existing tenants (migration 0021)`)

Files:

- `internal/kernel/store/migrations/sql/0021_organizations.sql`: the text below, unchanged; then
  `make migrations-sum`.
- `test/isolation/lint.go`:
  - **L-24 amended** (D-23, O-10): in a rolling migration, `ALTER TABLE t DROP CONSTRAINT c, ADD CONSTRAINT c
    CHECK (col IN (…))` in **one statement** is accepted when `c` exists in an earlier migration as
    `CHECK (col IN (…))` on the same column and the new list contains every value of the old one. Anything
    else about `DROP CONSTRAINT` and `ADD CONSTRAINT` on an existing table stays refused.
  - **L-25**: every table of `Spec.Organization` has `FORCE ROW LEVEL SECURITY` and a policy named
    `organization_isolation` whose expressions contain `organization_scope()` and
    `organization_id = (SELECT pandokos.current_organization_id())`; a table with a column
    `organization_id` that is in no list of the harness fails. Listed exception with its reason:
    `organization_kek` (no organization policy at all: the rule checks that it has none).
  - **L-26**: no policy on a tenant-scoped table of the harness mentions `organization_scope()` or
    `current_organization_id()`. `organization_tenant` is an organization table, not a tenant one. Listed
    exception, if the harness lists the table as tenant-scoped: `idempotency_key`
    (`idempotency_key_organization`, which requires `tenant_id IS NULL`).
- `test/isolation/spec.go`: `Spec.Organization []OrganizationTable` (table, fixture for two organizations,
  expected access per role and scope from the table of §5.2); `upgrade_completed` and `organization` in
  `Global`; `organization_audit_event` in `AppendOnly`; the definer functions of 0021 in `SecurityDefiner`
  with their callers.
- `internal/kernel/organization/organization.go`: `ID`, `State` and the name rule (§5.3).
- `internal/kernel/store/tx.go`: `WithOrganization`, `BindOrganizationTenant`, `ErrNoOrganization`,
  `ErrNotInOrganization`; the pin rule of §5.3. `WithOrganization` sets `app.scope` and
  `app.organization_id` with `set_config(…, true)` exactly as `Platform` and `WithTenant` set theirs.
- `internal/kernel/store/queries/sql/organizations.sql` (sqlc, then `make generate`): one statement per
  function of §5.2 and per read or write the handlers of C4 and C5 need (`CreateOrganization`,
  `GetOrganization`, `GetOrganizationByName`, `ListOrganizations`, `UpdateOrganization`,
  `SetOrganizationState`, `EraseOrganization`, `AdoptTenants`, `OrganizationOwnsTenant`,
  `OrganizationOfTenant`, `CreateOrganizationTenant`, `UpdateOrganizationTenant`,
  `SetOrganizationTenantState`, `RequestOrganizationTenantDeletion`, `CancelOrganizationTenantDeletion`,
  `ListOrganizationTenants`, `ClearOrganizationSuspension`, `InsertOrganizationKey`,
  `GetOrganizationKeyByKeyID`, `ListOrganizationKeys`, `RevokeOrganizationKey`, `LookupOrganizationKey`,
  `RecordOrganizationAuthFailure`, `InsertOrganizationAuditEvent`, `ListOrganizationAuditEvents`,
  `GetOrganizationAuditHead`, `OrganizationRetention`, `ListOrganizationKEKs`, `InsertOrganizationKEK`,
  `SetOrganizationKEKState`, `RewrapOrganizationKEK`, `TenantOrganizationKEK`, `OrganizationKEKUsage`,
  `RetireOrganizationKEKs`, `UpgradeCompleted`, `CompleteUpgrade`). No statement selects
  `organization_key.secret_hash` but `GetOrganizationKeyByKeyID`.
- `docs/architecture/ownership.yaml`: the package `internal/kernel/organization` and the seven tables,
  owner `kernel`.
- `cmd/pandokos/migrate.go`: when the table `schema_migration` did not exist before the run, call
  `upgrade_complete(<last version>, 'migrate')` in platform scope after the last migration (D-4).

Done when: `go build ./...`; `make migrations-sum` leaves no diff; `go test ./test/isolation/... -run
'Lint|Spec'`; the existing suite still passes (`make test`): nothing uses the new objects yet;
`make test-upgrade` (the v0.4 binary on schema 21 still serves); `make secrets`.

### `0021_organizations.sql`

```sql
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
```

## Part B — Tests first (commit: `test: sprint 13.1 tests of organizations, the organization scope and the organization key`)

Write every test of §9 "New tests", each named with its ID in a comment (`// T-1405`), in the package of
the code it tests:

- `test/isolation`: T-1403, T-1405 to T-1408, T-1425; the matrix is generated from `Spec.Organization` and
  from the harness's list of tenant-scoped tables (T-1406), so that a table added later is covered or the
  suite fails.
- `internal/kernel/store` (`*_db_test.go`): T-1401, T-1402, T-1409 to T-1424.
- `internal/kernel/vault`: T-1426 to T-1434, T-1436; `test/transit`: T-1435. T-1428 uses
  `test/fixtures/vault/v0.4-sealed.json` unchanged and a hook that stops the rewrap after n keys.
- `internal/kernel/authz`: T-1437 to T-1440.
- `internal/kernel/admin` and `test/apitest`: T-1441 to T-1460. **T-1453 is generated**: it walks
  `adminapi`'s operation table, takes every operation whose path starts with `/v1/organizations/{organization}`
  and whose permission is of the organization scope, builds the request from a table `operation ID → body`
  kept in the test, and fails for an operation missing from that table. For each it sends organization B's
  key with A's identifiers, and A's key with a tenant and a key of B, and compares status and body with the
  answer for a random unknown UUID.
- `internal/kernel/declare`: T-1461, T-1462. `internal/cli`, `cmd/pandokos`: T-1463. `internal/kernel/orgjob`:
  T-1464. `test/upgrade`: T-1404, T-1465, T-1466. `internal/kernel/tenantmove`: T-1467. Metrics: T-1468.
  `test/ownership`: T-1469.
- Helpers: `test/dbtest.NewOrganization(t, db) organization.ID`, `test/apitest.NewOrganization(t)` (returns
  the organization and a client holding its administrator key), and `NewTenant` re-implemented on them.
  Until C4 and C5 exist the API helpers are compiled but the tests that need the routes skip with
  `t.Skip("13.1 part C4")` or `C5`; each C part removes its skips (a `grep -rn 't.Skip("13.1' ` that returns
  nothing is part of F).

Tests that need code not yet written are guarded the same way and listed in the report. Database tests of
part A's objects (T-1401 to T-1425) must pass now.

Done when: the short loop; `go test ./test/isolation/... ./internal/kernel/store/...` pass; `make secrets`.

## Part C1 — Scope, permissions and organization principals ⚠ second review (commit: `feat(authz): the organization scope, its permissions and roles; organization keys authenticate`)

- `internal/kernel/authz`: `ScopeOrganization`; the fourteen permissions with the ranks and roles of §5.4
  (`Owner: "kernel"`); `tenant:write` removed with its constant; roles `organization-admin` and
  `organization-auditor` derived as `tenant-admin` and `read-only` are, `organization-billing` by an empty
  list; `Principal.OrganizationID`, `OrganizationName`, `OrganizationState`; `Target.OrganizationID`;
  `DenyOrganizationState`; the rules of §5.4 in `Decide`; `CanGrant` unchanged (test only).
- `internal/kernel/authn`: `Pattern` accepts `pdk_o`; a key of kind `o` is verified on the admin listener
  only: `LookupOrganizationKey` (no scope) → `WithOrganization` → `GetOrganizationKeyByKeyID` and the
  organization's own row → constant-time comparison of the hash as for platform keys → expiry, revocation,
  organization state (`deleted`: as an unknown key). A failure calls `RecordOrganizationAuthFailure`. The
  principal has `Kind: service_account`, the key's roles, `KeyID`, the organization. The gateway listener
  refuses the kind as an invalid key without a database call.
- `internal/kernel/admin` (kit): the mapping of `DenyOrganizationState`, `ErrNotInOrganization`,
  `ErrNoOrganization` and of the constraint names of 0021 to problems (§5.5); the audit writer for the
  organization log (`InsertOrganizationAuditEvent`) with the same redaction as the tenant writer.
- `make generate` (the permission document).

Done when: T-1437 to T-1440, T-1446 pass; the short loop; `make generate-check`.

## Part C2 — The keyring ⚠ second review (commit: `feat(vault): a key-encryption key per organization; the keyring wraps data keys`)

- `internal/kernel/vault/orgkey.go`: the two formats and their associated data exactly as §5.8; constants
  for the labels; parsing refuses any other first byte or a wrong length.
- `internal/kernel/vault/keyring.go`: the API of §5.8. `UnwrapDataKey` reads the first byte: `0x01`, `0x02`
  → the provider, as today; `0x03` → the organization key row through `TenantOrganizationKEK(version)` in
  the given transaction, unwrapped by the provider (associated data of the organization key), cached per
  (organization, version). `WrapDataKey`: when `UpgradeComplete` and the tenant has a link, the organization
  form under the active version (creating version 1 is **not** done here: see C3 and `createOrganization`);
  when the organization has no active key yet, the v0.4 form. Plaintext buffers are zeroed after use and on
  eviction. No method returns or logs key bytes; errors name the organization, the version and the step.
- `sealer.go`, `unsealer.go`, `envelope.go` (`OpenNamed`), `rewrap.go` (types only here), `module/module.go`
  (`Kernel.Keys *vault.Keyring`), the composition root (`cmd/pandokos/vaultstart.go`), the listener callback
  (`organization:<id>` → `Keyring.Invalidate`), `tenantmove` and the tests' constructors
  (`InstallationKeyring`). The source check of 14.3 on module files: also no call of `UnwrapDataKey`,
  `CreateOrganizationKey`, `RewrapOrganizationKey`.
- `cmd/pandokos/upgrade.go`: `pandokos upgrade status` and `pandokos upgrade complete` (connects as the
  admin role, platform scope, `CompleteUpgrade(<binary's schema version>, "cli")`; prints what it did; exit
  code 0 for `completed` and `unchanged`).
- Metric M78.

Done when: T-1424, T-1426, T-1427, T-1429, T-1434 (vault part), T-1436 pass; T-1373, T-1374 and T-301 pass
with unchanged fixtures; `go test -race ./internal/kernel/vault/...`; `make test-transit` (T-1435 partly).

## Part C3 — Rewrap, rotation and the worker job ⚠ second review (commit: `feat(worker): data keys move under organization keys; adoption, retention and deletion of organizations`)

- `internal/kernel/vault/rewrap.go`: the order of §5.9. Per organization, in a platform transaction:
  `CreateOrganizationKey` if none is active; `RewrapOrganizationKey` for rows whose `kek_version` is not the
  active installation version (unwrap with the version named, wrap, unwrap and compare, update). Per tenant,
  in the tenant's transaction, for each data key locked as today: unwrap with the keyring; if it is not in
  the organization form under the active organization version, wrap, unwrap and compare, update
  `kek_version` and `wrapped_key`; if only the label is old, update `kek_version`. Then
  `RetireOrganizationKEKs` and the existing `kek_retire()`. A tenant without a link is skipped (it is
  adopted first by the job below). Nothing of this before `UpgradeComplete`. Metric M79; the existing
  rewrap statistics count organization keys too.
- `internal/kernel/orgjob` (new, in `ownership.yaml`): `Job{DB, AuditMonths, Interval, Logger}`,
  `Run(ctx)`, `Pass(ctx) error` as §5.9; registered in `cmd/pandokos/serve_worker.go` next to the lifecycle
  jobs; `serve_admin.go` calls `AdoptTenants` once at start (failure is logged, not fatal).
- `internal/kernel/admin/organization_kek.go`: `listOrganizationKeyVersions` (version, state, installation
  version, data keys per version from `OrganizationKEKUsage`, timestamps; never `wrapped_key`),
  `rotateOrganizationKey` (`upgrade_pending` before completion; previous active → `retiring`,
  `CreateOrganizationKey`; rows in both logs). The OpenAPI entries come with C4; if C3 is committed first,
  keep the handlers unrouted and say so.

Done when: T-1428, T-1430 to T-1433, T-1435, T-1464 pass; `go test -race ./internal/kernel/vault/...
./internal/kernel/orgjob/...`; `make test-upgrade`.

## Part C4 — Platform operations on organizations; the platform stops creating tenants (commits: `feat(adminapi): organizations in the document`, then `feat(admin): the platform creates, suspends and deletes organizations`)

OpenAPI (`api/openapi/admin.v1.yaml`, then `make generate`):

- Tags `organizations`, `organization-tenants`, `organization-keys`, `organization-audit`, each
  `x-pandokos-owner: kernel`. Parameter `Organization` (path, ID or name, as `Tenant`), `OrganizationKey`
  (path, UUID).
- Schemas: `Organization` {`id`, `name`, `display_name`, `state` enum active/suspended/deleting/deleted,
  `max_tenants`, `billing_currency`, `tenants` (count of not deleted), `created_at`, `updated_at`,
  `state_changed_at`}; `OrganizationCreate` {`name`*, `display_name`, `max_tenants`*, `billing_currency`,
  `administrator` {`description`, `expires_at`}}; `OrganizationCreated` {`organization`, `administrator_key`
  {`id`, `key_id`, `key`}}; `OrganizationUpdate`; `OrganizationDeletionRequest` {`confirm_name`*, `reason`*};
  `OrganizationKeyVersion` {`version`, `state`, `installation_version`, `data_keys`, `created_at`,
  `retired_at`}; `OrganizationTenant` {the columns of `organization_tenants`, `suspended_by` enum
  organization/platform, `deletion` {`state`, `execute_after`}}; `OrganizationTenantCreate` {`name`*,
  `display_name`, `time_zone`, `external_reference`}; `OrganizationTenantCreated` {`tenant`, the first key
  object exactly as `createTenant` returned it}; `OrganizationTenantUpdate`; `OrganizationAPIKey` {`id`,
  `key_id`, `description`, `roles`, `expires_at`, `revoked_at`, `created_at`}; `OrganizationAPIKeyCreate`
  {`description`, `roles`*, `expires_at`}; `OrganizationAPIKeyCreated` (adds `key`, once);
  `OrganizationAuditEvent`, `OrganizationAuditHead` (the shapes of the tenant ones without support fields).
  `Tenant` gains `organization_id` (nullable until adoption).
- Operations and permissions exactly as the two tables of §5.5, with `IdempotencyKey` on the three creates,
  list operations paginated as `listTenants` is, reasons required where the tenant operations require them.
- `ProblemCode` gains `organization_suspended`, `tenant_limit_reached`, `suspended_by_platform`,
  `organization_has_tenants`, `organization_state`, `upgrade_pending`.
- Removed: `createTenant`, `updateTenant`, `TenantCreate`, `TenantUpdate` if nothing else uses them.

Handlers (`internal/kernel/admin/organizations.go`), all in `db.Platform`:

- `createOrganization`: §5.5; the key is generated as platform keys are (`pdk_o` + key ID + secret), hashed
  as they are; `CreateOrganizationKey` only when `UpgradeComplete`.
- `updateOrganization`, `listOrganizations`, `getOrganization`.
- `suspendOrganization`, `reactivateOrganization`: `SetOrganizationState`; rows in both logs with the reason
  and the number of tenants changed.
- `requestOrganizationDeletion`: `confirm_name` must equal the name; `SetOrganizationState(…, 'deleting')`.
- `createOrganizationAdministratorKey`.
- The platform's tenant handlers (`tenants.go`, `tenant_deletion.go`): `suspendTenant` also calls
  `ClearOrganizationSuspension`; `suspendTenant`, `reactivateTenant`, `requestTenantDeletion`,
  `cancelTenantDeletion` also write the row in the organization's log when the tenant has one;
  `cancelTenantDeletion` refuses with `organization_state` when the organization is `deleting`;
  `listTenants`/`getTenant` return `organization_id`. `CreateTenant`, `UpdateTenant` and `db.Provision`'s
  platform entry are removed; the provisioning statements move to a function C5 calls.
- `internal/cli`: `organization list|get|create|update|suspend|reactivate|delete|administrator-key`,
  `kek list|rotate --organization`; `tenant create|update` are rewritten in C5.
- Test helpers switch to `NewOrganization`; remove the `C4` skips.

Done when: T-1441 to T-1445, T-1452, T-1454 (platform half), T-1457, T-1459, T-1460 pass;
`make generate-check`; `make test`; `make test-sdk` (the SDK fixtures that created tenants as the platform
are updated in the same commit).

## Part C5 — Organization operations: tenants, keys, audit ⚠ second review (commits: `feat(admin): an organization creates and administers its tenants`, then `feat(admin): keys and audit log of an organization`)

Every handler runs in `db.WithOrganization(principal.OrganizationID, …)` after the router resolved
`{organization}` **against the principal** (the path value must be the principal's organization ID or name;
anything else is `404` before any query on the named organization).

- `organization_tenants.go`:
  - `getOwnOrganization`.
  - `createOrganizationTenant`: `CreateOrganizationTenant` → `BindOrganizationTenant` → the provisioning
    statements moved in C4 (data key through `Sealer.EnsureDataKey`, service account `admin` with role
    `owner`, its key, the tenant's audit rows with the organization principal as actor) →
    `SetOrganizationTenantState(…, 'active')` → `tenant.create` in the organization's log. Maps
    `organization_max_tenants` → `tenant_limit_reached`, the unique violation of the name → `409 conflict`.
  - `listOrganizationTenants`, `getOrganizationTenant`, `getOrganizationTenantDeletion`:
    `ListOrganizationTenants` only; no statement on `tenant`.
  - `updateOrganizationTenant`: the function; then, when `time_zone` is given, `BindOrganizationTenant` and
    the existing time-zone statement.
  - `suspend…`, `reactivate…` (reason required), `request…Deletion` (`confirm_name`, reason; the grace of the
    existing configuration), `cancel…Deletion`.
- `organization_keys.go`: list; create (`CanGrant` over the roles asked; secret once); revoke (idempotent;
  a key may revoke itself).
- `organization_audit.go`: the three operations, reusing the list, head and export code of the tenant log
  with the organization statements and the export kind `organization`; the offline verifier accepts the
  scope `organization:<id>`.
- `internal/cli`: `tenant list|get|create|update|suspend|reactivate|delete --organization` use the
  organization routes when the configured key is an organization key and the platform routes otherwise
  (`create` and `update` exist for an organization key only; with a platform key they print where the
  operation went); `organization key list|create|revoke`, `organization audit list|head|export`.
- Extend the request table of T-1453 with every operation; remove the `C5` skips.

Done when: T-1447 to T-1451, T-1453 to T-1456, T-1458 pass; `go test -race ./internal/kernel/admin/...`;
`make test`; `make test-sdk`.

## Part C6 — Declarative documents (commit: `feat(declare): the organization document; tenants move to it`)

`internal/kernel/declare`: kind `organization` (`document.go`), applied in `WithOrganization` for the
principal's organization; section `tenants` with `Kind: organization` (reads through
`ListOrganizationTenants`, writes through `UpdateOrganizationTenant`); section `organizations` with
`Kind: platform`, `Order` right after where `tenants` was; the refusal of `tenants` in a platform document
(§5.10). Permissions: the organization document needs `organization_tenant:write` to apply and
`organization_tenant:read` to export, the section `organizations` needs `organization:write` /
`platform_organization:read`. `docs/operations/declarative.md` is part E.

Done when: T-1461, T-1462 pass; the golden exports of 14.3 differ only by the moved section (listed in the
test).

## Part C7 — Tenant move (commit: `feat(tenantmove): data keys under an organization key move through the installation form`)

§5.11: `export` adds `organization_kek` rows of the tenant's organization (table entry owned by `kernel`,
verbatim copy, platform scope); `rewrap` builds a keyring over the archive's rows (`--from` configuration)
and writes each data key in the v0.4 form under `--to`; `import` refuses a `wrapped_key` starting with
`0x03` with a message that names `rewrap`; the archive's `organization_kek` rows are not imported. The
manifest version is raised if the manifest lists tables.

Done when: T-1467 and the existing move tests pass.

## Part D — Build, CI files, upgrade suite, chart (commit: `build: sprint 13.1 the upgrade suite runs a mixed fleet; organizations in compose and chart examples`)

- `test/upgrade`: T-1404, T-1465, T-1466 wired into `make test-upgrade`; `PREVIOUS` unchanged.
- `deploy/` examples and `test/compose`, `test/kind`, `test/drill`: scripts that created a tenant as the
  platform create an organization first. The chart gains no hook (O-2); `values.yaml` is unchanged.
- CI workflows other than release: only if a script name changed.

Done when: `make test-compose`, `make chart-lint`, `make test-upgrade`; `make test-kind` and `make
test-drill` where the environment allows, else reported as CI-only.

## Part E — Documentation and decision records (commit: `docs: sprint 13.1 organizations: scope, key per organization, upgrade; ADR 0089, ADR 0090, ADR 0082 amended`)

Check the next free number first: `ls docs/adr | tail -3` (0089 and 0090 are free at design time).

### E1. ADR 0089 — Organizations: the third scope of isolation and authorization

Status accepted. Context: ORG-01 to ORG-09; ADR 0002 and 0060. Decisions to record: (1) the topology and
the link table, why not a column (D-1, D-2); (2) the session scope and the rule "one scope setting, tenant
bound only after the database confirmed membership" (D-5); (3) no organization policy on tenant tables,
definer functions return metadata only (D-12); (4) not found for another organization; (5) permissions,
ranks and roles of §5.4, `tenant:write` removed (D-8 to D-10); (6) organization keys as interim principals
and what 13.2 changes (D-6, D-7); (7) who suspended (D-13), cascade (D-14), deletion (D-15); (8) the audit
log as a third chain (D-20); (9) adoption (D-3). Consequences: lint L-25, L-26; the generated negative
test; tenant names installation-wide for now. Alternatives rejected: column on `tenant` with a
stop-migrate-start release; an organization policy on tenant tables; reusing platform permissions.

### E2. ADR 0090 — A key-encryption key per organization

Status accepted; amends ADR 0008, 0033 and 0068. Decisions: the hierarchy and the two formats with their
associated data (D-16, D-17), byte for byte as §5.8; the meaning of `tenant_data_key.kek_version`; rotation
per organization and with the installation key; erasure; held by the platform (D-19); the keyring (D-18);
the completion gate (D-4); tenant move meanwhile (D-21). State plainly what is **not** decided: a transit
key per organization (O-3) and that ADR 0073 decision 6 stands. Alternatives rejected: deriving organization
keys from the installation key (no independent rotation or erasure); wrapping data keys twice.

### E3. Amendment of ADR 0082

Add a dated section: (a) in a rolling migration a `CHECK (col IN (…))` may be replaced by a superset in one
statement (L-24 amended), with the reason (an older binary writes only old values); (b) the record
`upgrade_completed` and the command `pandokos upgrade complete`: what a migration may defer until it,
that it is a point of no return for the previous binary, that `migrate` on an empty database records it.

### E4. History lines

One dated line each, pointing to 0089 or 0090: ADR 0008, 0033, 0068 (data key now under an organization
key), 0060 (organization roles under the same rule), 0065 (third chain), 0066 (kind `organization`), 0073
(the organization key is wrapped by the installation's transit key; decision 6 unchanged), 0088
(`Kernel.Keys` is a keyring; new kernel package and tables).

### E5. Living documents

- `docs/requirements/README.md`: ORG-01 gains the state `deleted` (O-5); ORG-25 is marked as delivered
  without the transit clause if O-3 is accepted (a note, not a change of the requirement); glossary:
  organization, organization key, organization scope, organization key-encryption key, adoption, upgrade
  completion; UC-01 and UC-17 to UC-20 checked against §5.5. Change nothing else.
- `docs/architecture/data-model.md` (tables, scopes, the key hierarchy figure), `security-model.md`
  (third scope, who reads what, the negative-test rule), `overview.md` (topology), the current
  `threat-model-review-*.md` gets a section for the new boundary.
- `docs/operations/`: new `organizations.md` (create, first key, tenants, suspension, deletion, the adopted
  organizations and how to hand them over with an administrator key); `keys.md` and `external-key.md`
  (organization keys, rotation, what a backup must hold); `roles.md`; `audit.md`; `declarative.md`;
  `tenant-move.md`; `tenant-deletion.md`; `database.md` (upgrade to v0.5: rolling steps, `upgrade status`,
  back up, `upgrade complete`, point of no return); `telemetry.md` (M78, M79); `cells.md` (D-24).
- `docs/reference/` regenerated (`make generate`); release notes of v0.5 in the file the repository keeps
  for the next release: removed operations and permission, new commands, the completion step.
- `README.md` only if it shows `tenant create`.

### E6. Planning files

`sprint.md`: status and section 13 "As built"; the epic file: the line of 13.1.

Done when: the documentation tests and link checks of `make check` pass; `make generate-check`;
`make secrets`.

## Part F — Verification (no commit unless something is found)

Done by an agent that wrote none of the parts. Report each step with its command and result.

- **F1. Everything.** `make check`; `go test ./test/isolation/... ./test/e2e/...`; `make test-upgrade`;
  `make test-transit`; `make test-sdk`; `make image` and the container suite; `-race` on `store`, `vault`,
  `admin`, `authn`, `authz`, `orgjob`; `grep -rn 't.Skip("13.1' .` returns nothing; every ID T-1401 to
  T-1469 appears in a test (`for i in $(seq 1401 1469); do grep -rq "T-$i" --include=*_test.go . || echo
  missing T-$i; done`).
- **F2. What must not change.** `git diff origin/main --stat -- .github/workflows/` (no release file);
  `git diff origin/main -- test/upgrade/PREVIOUS test/fixtures/vault/v0.4-sealed.json` (empty);
  `git diff origin/main --stat -- internal/kernel/store/migrations/sql/` (one new file and the sum);
  `git log --format='%an <%ae>%n%b' origin/main..HEAD` (the maintainer's identity, sign-off, no other
  trailer); `make secrets`.
- **F3. The tests bite** (each probe is made, seen to fail, and removed):
  1. remove `AND organization_id = …` from the policy `organization_isolation` of `organization_key`
     → T-1405, L-25;
  2. add an organization policy to `service_account` → L-26, T-1406;
  3. make `BindOrganizationTenant` skip the check → T-1453, T-1448;
  4. a new operation under `/v1/organizations/{organization}` without a line in T-1453's table → T-1453;
  5. add a column `active_currency` to the result of `organization_tenants` → T-1408;
  6. let `organization_tenant_set_state` ignore `organization_suspended_at` → T-1412, T-1413, T-1450;
  7. change one byte of the associated data of the organization form → T-1426, T-1428;
  8. write the organization form before completion → T-1427, T-1466;
  9. skip the compare step of the rewrap and corrupt one wrap in the test hook → T-1432;
  10. log the organization key in `Keyring` at debug level → T-1434;
  11. give `organization-auditor` the permission `organization_key:write` → T-1437, T-1455;
  12. restore `tenant:write` on a platform role → T-1437, T-1454;
  13. drop the `DROP CONSTRAINT … ADD CONSTRAINT` to a narrower list in a scratch migration → T-1403.
- **F4. By hand, on a v0.4.1 database** (`make previous-binary`): migrate; `pandokos upgrade status`; start
  v0.5 next to v0.4; create a tenant with the v0.4 binary's API; see it adopted; stop v0.4; `upgrade
  complete`; wait for M79 to reach 0; open a v0.4 credential through the gateway; rotate one organization
  key; delete an organization with its tenant and check both logs and the nulled key rows.
- **F5. Report** what could not be run here and why.

## What the implementer does not do

- No organization users, service accounts, issuers, grants, ceilings, usage or events (13.2, 13.3).
- No transit key per organization, no change to `TransitProvider` beyond what the keyring needs to call it.
- No column, constraint or trigger on `tenant`; no second migration file; no change to migrations 0001 to
  0020.
- No new configuration key, no Helm value, no release workflow change.
- No allowlist entry for a fixture; no weakening of a lint rule beyond the amendment of L-24 as written.
- No compatibility shim for `createTenant`: the operation is removed.
