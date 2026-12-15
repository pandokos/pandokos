# Sprint 13.3 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points, R-numbers its risks.
- Each part is self-contained: an agent needs sprint.md and that part only. **Each is one commit** (C3 is
  two: the document with generated code and stubs, then nothing else touches generated files). The tree
  builds after each and the commands under "Done when" pass.
- **Order and parallel work.** A → B → C1 → C3 in sequence. Then, in parallel worktrees, each owning its
  files: **C2** (needs A), **C4** (A, C1, C3), **C5** (A), **C6** (A, C1, C3), **C7** (A, C1, C3). Then
  **C8** (after C7), **C9** (after C4, C6, C7), D, E, F.
- Conflict hot-spots have one owner: the two migrations, `migrations.sum`, sqlc output, `test/isolation`
  Spec, `ownership.yaml` → A; the permission registries → C1; `admin.v1.yaml`, `adminapi.gen.go`, generated
  clients, `docs/reference/permissions.md` → C3; `internal/modules/llmgateway/module.go` → C5 (others ask);
  `internal/cli/` and `cmd/pandokos/` → C9 (C5 owns `cmd/pandokos/upgrade.go`).
- **Risk marks.** A second reviewer before the next part starts: **A** (migrations and conversion), **C2**
  (admission path), **C4** (who may write grants and ceilings), **C8** (signed delivery, the secret).
- **Open points that block:** O-1, O-2, O-3, O-4 before A; O-5 before C4; O-6, O-7 before C3; O-8 before
  anything; O-9 before C1. If the maintainer decides against a recommendation, stop: the part as written
  does not apply.
- Sizes: sprint.md and this plan are about 173 KB together, above the 150 KB target, because the two
  migrations are given in full (about 78 KB) except four replaced function bodies and one constraint list,
  which are verbatim copies of text in the repository with the insertions written out here.

## Rules for the implementer

1. Work on the branch the orchestrator names. Every commit is signed off in the maintainer's name
   (`git commit -s`; the identity is the repository's git configuration, never changed) and keeps the
   signature the configuration asks for. No co-author line, no attribution line, no tool footer, no link to
   a session and no mention of an assistant or of a model in any commit message, pull request, comment or
   file.
2. **Tests first.** Part B writes the tests of §9; a later part makes its tests pass and does not weaken an
   assertion. If an assertion seems wrong, stop and ask. Use the exact routes, operation IDs, member names
   and CLI words of §5.11, §5.12 and part C3.
3. **The migrations are part A's text.** A later part that needs a change asks; the owner of A changes the
   file, regenerates `migrations.sum`, re-runs T-1532 to T-1548 and says so. No part adds a migration.
4. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/history/`,
   `test/fixtures/v0.4/`, a migration `0001` to `0022`, or the text of `0023_limit_identity.sql` (it is
   renamed, not edited).
5. **No secret anywhere.** Secrets in tests are generated in the test. No committed line that gitleaks
   reports, fixtures included: no member or variable whose name contains `key`, `secret`, `token`, `auth`,
   `api`, `credential` or `password` next to a hex or base64 literal (fixtures use names such as
   `wrapped_dek` or `sealed_bytes` and compute values at run time). Never add an allowlist entry.
   `make secrets` prints `no leaks found` before every commit.
6. **Canaries.** Wherever a part handles the webhook's secret, its tests plant a recognisable value and
   search logs, errors, problem bodies, audit details, metrics, notifications and exports for it (T-1573).
7. **A changed or removed operation changes everywhere in the same part**: handler, CLI, SDK suites,
   documents, compose and chart scripts, tests. `grep -rn` the operation ID and the route before committing.
8. A module's SQL (statements and migration) names no table of the kernel except the four that T-R139
   allows in statements; it calls the kernel's functions (§6). The kernel's Go may be imported as ADR 0088
   allows.
9. Repository content in English, in the style present. No obvious comments. KISS.

## Environment

Go through `GOTOOLCHAIN`; PostgreSQL 16 from `make db-up` (`local/testdb/env`), Valkey from `make valkey-up`
(`local/testvalkey/env`): `set -a; . local/testdb/env; . local/testvalkey/env; set +a`. The previous binary:
`make previous-binary` (`local/previous/pandokos`, schema `local/previous/schema-version`). Useful:
`make check`, `make generate`, `make generate-check`, `make migrations-sum`, `make test-upgrade`,
`make secrets`. Versions of tools and images are those the repository pins; to read one, use the command
the Makefile uses (for example `go list -m -f '{{.Version}}' <module>`), never a value from memory.

## Part A — Migrations, harness, statements ⚠ second review (commit: `feat(store): governance: organization grants, ceilings by level, usage totals, the organization event log`)

Files: `internal/kernel/store/migrations/sql/0023_organization_events.sql` and
`internal/modules/llmgateway/migrations/sql/0025_governance.sql` (texts below);
`git mv internal/modules/llmgateway/migrations/sql/0023_limit_identity.sql …/0024_limit_identity.sql` and
`git mv test/probe/sql/0024_probe.sql test/probe/sql/0026_probe.sql`, with every test, README and
`migrations.sum` line that names them (`grep -rn "0023_limit_identity\|upgrade_0023\|0024_probe\|0024_k"`);
`test/isolation/spec.go`; `docs/architecture/ownership.yaml`; `internal/modules/llmgateway/module.go`
(the `tables` list only: ask C5's owner if C5 has started); the statement files and sqlc output.

1. **Harness.** `Spec.Organization` gains the seven tables (fixtures for two organizations, each with two
   tenants; `platform_organization_limit` with a default row; `organization_limit_rule` with a default and
   a tenant row). Access matrix as the grants below say. `Spec.Global`: `governance_state` ("one row: the
   record of the conversion"). `Spec.SecurityDefiner` gains: `tenant_organization`, `organization_time_zones`,
   `organization_known`, `organization_outbox_sequence`, `organization_outbox_retention`,
   `organization_tenant_outbox`, `organization_tenant_event`, `organization_webhooks_due`,
   `organization_session_kek`, `platform_grant_revoke`, `organization_grant_set`, `organization_tenant_grants`,
   `organization_usage_for_limits`, `organization_usage_report`, `platform_usage_report`,
   `organization_ceiling_event`, `governance_convert`, `governance_purge`. `Spec.AppendOnly` does **not**
   list `organization_outbox_event` (its guard is its own; L-17 expects `append_only()`): add the table to
   the list L-17 skips with the reason "numbered once by the owner", and cover it with T-1543. If L-13, L-25
   or L-26 reports the tenant-session policies of the three ceiling tables, stop and ask: they are meant.
2. **Ownership.** Kernel: `organization_event_webhook`, `organization_outbox_event`,
   `organization_outbox_stream`. Gateway: `governance_state`, `model_organization_grant`,
   `organization_limit_rule`, `organization_limit_setting`, `platform_organization_limit`.
3. **Statements (sqlc).** Kernel, `organization_events.sql`: `SequenceOrganizationEvents`,
   `ListOrganizationEvents(after, limit)`, `GetOrganizationEventWebhook` (admin: no sealed column),
   `GetOrganizationEventWebhookForDelivery` (worker), `PutOrganizationEventWebhook`,
   `RotateOrganizationEventWebhookSecret`, `DeleteOrganizationEventWebhook`, `LeaseOrganizationEventWebhook`,
   `SettleOrganizationEventWebhook`, `ResealOrganizationEventWebhook`, `ListOrganizationWebhooksDue`,
   `GetOrganizationSessionKEK`, `RetainOrganizationEvents`, `GetTenantOrganization`, `OrganizationKnown`,
   `UpgradeIsComplete`. Gateway, `governance.sql`: `GovernanceConverted`, `ConvertGovernance`,
   `PurgeGovernance`; `ListModelOrganizationGrants`, `GrantModelToOrganization`, `RevokeModelFromOrganization`,
   `ListOrganizationModelGrants`, `ListOrganizationTenantGrants`, `SetOrganizationGrant`;
   CRUD of `platform_organization_limit` and `organization_limit_rule`; `GetOrganizationLimitTimeZone`,
   `SetOrganizationLimitTimeZone`; `ListTenantOrganizationLimits`; `LoadOrganizationCeilings` (tenant
   session: `platform_organization_limit` and `organization_limit_setting` rows visible to the tenant) and
   the changed `LoadRules` statements (`organization_limit_rule` instead of `platform_limit_rule`);
   `AggregateOrganizationUsageForLimits`; `OrganizationUsageReport`, `PlatformUsageReport`;
   `RecordOrganizationCeilingEvent`; `DeleteOrganizationLimitsOfTenant` (erasure). The statements on
   `platform_limit_rule` are deleted with their callers in C2 and C4.
4. Constraint names map to errors: `organization_limit_rule_tenant_owned`, `organization_tenant_unknown`
   → not found; `model_organization_grant_missing` → `model_not_granted`; `organization_limit_rule_limit`,
   `organization_limit_rule_key`, `platform_organization_limit_key` → conflict.

Done when: `make migrations-sum generate && go test ./test/isolation/... ./test/repo/... ./internal/kernel/store/... ./internal/modules/llmgateway/migrations/...`
pass with T-1532 to T-1548 and T-R146 (written in B; this part may write them first and hand them over);
`make generate-check secrets`.

### `0023_organization_events.sql` (kernel)

```sql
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
    CONSTRAINT organization_outbox_event_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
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

```

**Copy 1 — `tenant_guard`.** `CREATE OR REPLACE FUNCTION pandokos.tenant_guard() RETURNS trigger` with the
header and the body of migration 0001 verbatim (same language, same `SET search_path`, not a definer), under
the comment `-- The body of migration 0001, with the event of a suspension and of a reactivation.`, and one
insertion: directly after the statement `NEW.state_changed_at := now();` inside `IF NEW.state <> OLD.state THEN`:

```sql
        IF (OLD.state, NEW.state) IN (('active', 'suspended'), ('suspended', 'active')) THEN
            PERFORM pandokos.organization_tenant_event(NEW.id, NEW.state, NEW.name, NEW.external_reference);
        END IF;
```


**Copy 2 — `tenant_deletion_outbox`.** `CREATE OR REPLACE` with the header and body of migration 0017
verbatim, under the comment `-- The body of migration 0017, with the same three facts in the log of the
tenant's organization.`, and these insertions. In `DECLARE`, after `v_settings`:

```sql
    v_tenant   uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END;
    v_org      uuid;
```

As the first statement after `BEGIN`:

```sql
    SELECT l.organization_id INTO v_org FROM pandokos.organization_tenant l WHERE l.tenant_id = v_tenant;
```

After the `platform_outbox_append` call of each branch (insert, delete, completed), in this order:

```sql
        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deletion_requested.v1', NEW.tenant_id,
            NEW.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at), 'not_before', pandokos.rfc3339(NEW.not_before)));

        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deletion_cancelled.v1', OLD.tenant_id,
            OLD.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', OLD.tenant_id, 'external_reference', NULLIF(OLD.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(OLD.requested_at)));

        PERFORM pandokos.organization_outbox_append(v_org, 'io.pandokos.organization.tenant_deleted.v1', NEW.tenant_id,
            NEW.tenant_id::text, NULL, '',
            pg_catalog.jsonb_build_object('tenant_id', NEW.tenant_id, 'external_reference', NULLIF(NEW.external_reference, ''),
                                          'requested_at', pandokos.rfc3339(NEW.requested_at),
                                          'completed_at', pandokos.rfc3339(NEW.completed_at)));
```

```sql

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
-- the administration cannot write: the trigger then leaves the four columns as the statement gives them.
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

```

**Copy 3 — `organization_kek_retire`.** `CREATE OR REPLACE` with the header and body of migration 0021
verbatim, under the comment `-- The body of migration 0021: a retiring version that still seals a secret of
the organization's webhook is not retired; the worker seals the secret again under the active version first.`,
and one insertion in the loop, after the `IF EXISTS (… organization_kek_usage …) THEN CONTINUE; END IF;`:

```sql
        IF EXISTS (SELECT 1 FROM pandokos.organization_event_webhook w
                    WHERE w.organization_id = p_organization
                      AND (w.secret_key_version = r.version OR w.previous_secret_key_version = r.version)) THEN
            CONTINUE;
        END IF;
```


**Copy 4 — `organization_erase`.** `CREATE OR REPLACE` with the header and body of migration 0022 (its
section 9) verbatim, under the comment `-- The body of migration 0022, with the webhook and the event log
of the organization: both go before its keys are destroyed.`, and one insertion: after the
`PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);` that follows the `RETURN 'pending'` block,
before `SELECT COALESCE(pg_catalog.array_agg(DISTINCT k.kek_version …`:

```sql
    DELETE FROM pandokos.organization_event_webhook WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'on', true);
    DELETE FROM pandokos.organization_outbox_event WHERE organization_id = p_organization;
    PERFORM pg_catalog.set_config('pandokos.retention', 'off', true);
    DELETE FROM pandokos.organization_outbox_stream WHERE organization_id = p_organization;
```

This is the end of the file.

### `0025_governance.sql` (gateway)

```sql
-- pandokos:compatible-from 20
-- 0025_governance: what sprint 13.3 adds to the gateway (ADR 0092 and 0093). The grant of a model to an
-- organization; the ceilings of the platform on organizations and of an organization on its tenants; the
-- usage totals each level reads of the level below it; the conversion of the grants and ceilings of v0.4.
-- Additive: a binary built for schema 20 keeps reading model_tenant_grant and platform_limit_rule, which
-- stay (ADR 0082). Runs in one transaction as pandokos_owner. Every name is schema-qualified. No function
-- here names a table of the kernel: each asks the kernel through a function of migration 0023 (ADR 0088).

-- 1. The record of the conversion (global table, one row). converted_at is set by governance_convert when
--    it runs after the upgrade is declared complete: from then on platform_limit_rule is no longer read.

CREATE TABLE pandokos.governance_state (
    id           smallint    NOT NULL DEFAULT 1,
    converted_at timestamptz,
    CONSTRAINT governance_state_pkey PRIMARY KEY (id),
    CONSTRAINT governance_state_one CHECK (id = 1)
);
INSERT INTO pandokos.governance_state (id) VALUES (1);
ALTER TABLE pandokos.governance_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.governance_state FORCE ROW LEVEL SECURITY;
CREATE POLICY governance_state_owner ON pandokos.governance_state FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY governance_state_select ON pandokos.governance_state
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker USING (true);
GRANT SELECT ON pandokos.governance_state TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 2. Models the platform grants to an organization (organization-scoped table that the platform writes).
--    A model of availability 'selected' reaches a tenant when its organization holds this grant and the
--    tenant holds a row of model_tenant_grant, which from this sprint is the grant of the organization to
--    its tenant. The gateway keeps reading model_tenant_grant alone: a row there implies a row here.

CREATE TABLE pandokos.model_organization_grant (
    model_id        uuid        NOT NULL,
    organization_id uuid        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT model_organization_grant_pkey PRIMARY KEY (model_id, organization_id),
    CONSTRAINT model_organization_grant_model_fkey FOREIGN KEY (model_id) REFERENCES pandokos.model (id) ON DELETE CASCADE,
    CONSTRAINT model_organization_grant_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id)
);
CREATE INDEX model_organization_grant_organization_idx ON pandokos.model_organization_grant (organization_id);

ALTER TABLE pandokos.model_organization_grant ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.model_organization_grant FORCE ROW LEVEL SECURITY;
CREATE POLICY model_organization_grant_owner ON pandokos.model_organization_grant
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.model_organization_grant
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY model_organization_grant_platform_select ON pandokos.model_organization_grant
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY model_organization_grant_platform_insert ON pandokos.model_organization_grant
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.model_organization_grant TO pandokos_admin;
GRANT INSERT (model_id, organization_id) ON pandokos.model_organization_grant TO pandokos_admin;

-- 3. Ceilings the platform sets on organizations (organization-scoped table that the platform writes). A
--    row without organization is the default for every organization; a row with one replaces the default of
--    the same provider, model, metric and currency. The session of a tenant reads the defaults and the rows
--    of its organization: the gateway enforces them on the counters of the organization.

CREATE TABLE pandokos.platform_organization_limit (
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    organization_id uuid,
    provider_id     uuid,
    model_id        uuid,
    metric          text        NOT NULL,
    limit_value     bigint      NOT NULL,
    currency        text        NOT NULL DEFAULT '',
    enforce         boolean     NOT NULL DEFAULT true,
    thresholds      smallint[]  NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_organization_limit_pkey PRIMARY KEY (id),
    CONSTRAINT platform_organization_limit_key UNIQUE NULLS NOT DISTINCT (organization_id, provider_id, model_id, metric, currency),
    CONSTRAINT platform_organization_limit_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT platform_organization_limit_provider_fkey FOREIGN KEY (provider_id) REFERENCES pandokos.provider (id) ON DELETE RESTRICT,
    CONSTRAINT platform_organization_limit_model_fkey FOREIGN KEY (provider_id, model_id)
        REFERENCES pandokos.model (provider_id, id) ON DELETE RESTRICT,
    CONSTRAINT platform_organization_limit_scope_valid CHECK (model_id IS NULL OR provider_id IS NOT NULL),
    CONSTRAINT platform_organization_limit_metric_valid CHECK (metric IN (
        'requests_per_minute', 'tokens_per_minute', 'concurrent_requests', 'requests_per_day', 'requests_per_month',
        'tokens_per_day', 'tokens_per_month', 'cost_per_day', 'cost_per_month')),
    CONSTRAINT platform_organization_limit_limit_value_range CHECK (limit_value BETWEEN 1 AND
        CASE WHEN metric IN ('cost_per_day', 'cost_per_month') THEN 1000000000000000 ELSE 1000000000000 END),
    CONSTRAINT platform_organization_limit_currency_by_metric CHECK (
        (metric IN ('cost_per_day', 'cost_per_month') AND currency ~ '^[A-Z]{3}$')
        OR (metric NOT IN ('cost_per_day', 'cost_per_month') AND currency = '')),
    CONSTRAINT platform_organization_limit_thresholds_valid CHECK (
        cardinality(thresholds) <= 4 AND array_position(thresholds, NULL) IS NULL
        AND 1 <= ALL (thresholds) AND 100 >= ALL (thresholds)),
    CONSTRAINT platform_organization_limit_soft_by_metric CHECK (
        (enforce OR cardinality(thresholds) >= 1)
        AND (metric NOT IN ('requests_per_minute', 'tokens_per_minute', 'concurrent_requests')
             OR (enforce AND cardinality(thresholds) = 0)))
);
CREATE TRIGGER platform_organization_limit_guard BEFORE INSERT OR UPDATE ON pandokos.platform_organization_limit
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER platform_organization_limit_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.platform_organization_limit
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();

ALTER TABLE pandokos.platform_organization_limit ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.platform_organization_limit FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_organization_limit_owner ON pandokos.platform_organization_limit
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY platform_organization_limit_default ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id IS NULL);
CREATE POLICY platform_organization_limit_tenant ON pandokos.platform_organization_limit
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.current_tenant_id()) IS NOT NULL
           AND (organization_id IS NULL OR organization_id = (SELECT pandokos.tenant_organization_id())));
CREATE POLICY platform_organization_limit_platform ON pandokos.platform_organization_limit
    FOR ALL TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.platform_organization_limit TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
    ON pandokos.platform_organization_limit TO pandokos_admin;
GRANT UPDATE (limit_value, enforce, thresholds) ON pandokos.platform_organization_limit TO pandokos_admin;
GRANT DELETE ON pandokos.platform_organization_limit TO pandokos_admin;

-- The time zone of the days and months of an organization's counters; no row is UTC. Set by the platform.
CREATE TABLE pandokos.organization_limit_setting (
    organization_id uuid        NOT NULL,
    time_zone       text        NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_limit_setting_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_limit_setting_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_limit_setting_time_zone_length CHECK (char_length(time_zone) BETWEEN 1 AND 64)
);
CREATE TRIGGER organization_limit_setting_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_limit_setting
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();
ALTER TABLE pandokos.organization_limit_setting ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_limit_setting FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_limit_setting_owner ON pandokos.organization_limit_setting
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_limit_setting
    FOR SELECT TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_limit_setting_tenant ON pandokos.organization_limit_setting
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.current_tenant_id()) IS NOT NULL
           AND organization_id = (SELECT pandokos.tenant_organization_id()));
CREATE POLICY organization_limit_setting_platform ON pandokos.organization_limit_setting
    FOR ALL TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.organization_limit_setting TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, time_zone), UPDATE (time_zone, updated_at), DELETE ON pandokos.organization_limit_setting TO pandokos_admin;

-- 4. Ceilings an organization sets on its tenants (organization-scoped table). A row without tenant is the
--    default for every tenant of the organization; a row with one replaces the default of the same
--    provider, model, metric and currency. The session of a tenant reads the defaults of its organization
--    and its own rows: the gateway enforces them on the counters of the tenant, as level 'organization'.

CREATE TABLE pandokos.organization_limit_rule (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    tenant_id       uuid,
    provider_id     uuid,
    model_id        uuid,
    metric          text        NOT NULL,
    limit_value     bigint      NOT NULL,
    currency        text        NOT NULL DEFAULT '',
    enforce         boolean     NOT NULL DEFAULT true,
    thresholds      smallint[]  NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_limit_rule_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_limit_rule_id_key UNIQUE (id),
    CONSTRAINT organization_limit_rule_key UNIQUE NULLS NOT DISTINCT (organization_id, tenant_id, provider_id, model_id, metric, currency),
    CONSTRAINT organization_limit_rule_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_limit_rule_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT organization_limit_rule_provider_fkey FOREIGN KEY (provider_id) REFERENCES pandokos.provider (id) ON DELETE RESTRICT,
    CONSTRAINT organization_limit_rule_model_fkey FOREIGN KEY (provider_id, model_id)
        REFERENCES pandokos.model (provider_id, id) ON DELETE RESTRICT,
    -- COPY: the six CHECK constraints of platform_organization_limit above, from _scope_valid to _soft_by_metric,
    -- verbatim, each renamed with the prefix organization_limit_rule_ (the last one ends the list, without a comma)
);
CREATE INDEX organization_limit_rule_tenant_idx ON pandokos.organization_limit_rule (tenant_id);

-- A rule names a tenant of the organization of the session; at most 200 rules per organization.
CREATE FUNCTION pandokos.organization_limit_rule_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.tenant_id IS DISTINCT FROM OLD.tenant_id THEN
        RAISE EXCEPTION 'the tenant of a ceiling is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NEW.tenant_id IS NOT NULL AND NOT pandokos.organization_owns_tenant(NEW.tenant_id) THEN
            RAISE EXCEPTION 'the tenant is not a tenant of the organization'
                USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'organization_limit_rule_tenant_owned';
        END IF;
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.organization_limit_rule:' || NEW.organization_id::text, 0));
        IF (SELECT pg_catalog.count(*) FROM pandokos.organization_limit_rule r WHERE r.organization_id = NEW.organization_id) >= 200 THEN
            RAISE EXCEPTION 'an organization has at most 200 ceilings' USING ERRCODE = 'check_violation', CONSTRAINT = 'organization_limit_rule_limit';
        END IF;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_limit_rule_guard() FROM PUBLIC;
CREATE TRIGGER organization_limit_rule_row_guard BEFORE INSERT OR UPDATE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER organization_limit_rule_guard BEFORE INSERT OR UPDATE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_limit_rule_guard();
CREATE TRIGGER organization_limit_rule_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_limit_rule
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_limits();

ALTER TABLE pandokos.organization_limit_rule ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_limit_rule FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_limit_rule_owner ON pandokos.organization_limit_rule
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_limit_rule
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
CREATE POLICY organization_limit_rule_tenant ON pandokos.organization_limit_rule
    FOR SELECT TO pandokos_gateway, pandokos_admin, pandokos_worker
    USING (organization_id = (SELECT pandokos.tenant_organization_id())
           AND (tenant_id IS NULL OR tenant_id = (SELECT pandokos.current_tenant_id())));
-- The erasure of a tenant removes the ceilings that name it, in the tenant's session.
CREATE POLICY organization_limit_rule_tenant_erase ON pandokos.organization_limit_rule
    FOR DELETE TO pandokos_worker
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));
GRANT SELECT ON pandokos.organization_limit_rule TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, tenant_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
    ON pandokos.organization_limit_rule TO pandokos_admin;
GRANT UPDATE (limit_value, enforce, thresholds) ON pandokos.organization_limit_rule TO pandokos_admin;
GRANT DELETE ON pandokos.organization_limit_rule TO pandokos_admin, pandokos_worker;

-- A limit event of a tenant may name a ceiling of its organization: the same constraint with one more value.
ALTER TABLE pandokos.limit_event
    DROP CONSTRAINT limit_event_rule_level_valid,
    ADD CONSTRAINT limit_event_rule_level_valid CHECK (rule_level IN ('tenant', 'platform', 'organization'));

-- 5. Grants: what the platform takes back, and what an organization gives its tenants.

-- The owner reads and writes the grants of tenants, and reads the ceilings of v0.4, inside the functions
-- of this migration (as migration 0022 gave it the tables it converts).
CREATE POLICY model_tenant_grant_governance ON pandokos.model_tenant_grant
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_limit_rule_governance ON pandokos.platform_limit_rule
    FOR SELECT TO pandokos_owner USING (true);

-- In platform scope: takes a model back from an organization, and with it from every tenant of the
-- organization. Returns the number of grants of tenants removed, or NULL if the organization held none.
CREATE FUNCTION pandokos.platform_grant_revoke(p_model uuid, p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_grant_revoke needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    DELETE FROM pandokos.model_organization_grant g WHERE g.model_id = p_model AND g.organization_id = p_organization;
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NULL;
    END IF;
    DELETE FROM pandokos.model_tenant_grant g
     WHERE g.model_id = p_model
       AND g.tenant_id IN (SELECT l.tenant_id FROM pandokos.organization_tenant_links(p_organization) l);
    GET DIAGNOSTICS n = ROW_COUNT;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_grant_revoke(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_grant_revoke(uuid, uuid) TO pandokos_admin;

-- In the session of an organization: gives one of its tenants a model the organization holds (p_granted),
-- or takes it back. Returns whether a row changed. A tenant of another organization is one that does not
-- exist; a model the organization does not hold is refused.
CREATE FUNCTION pandokos.organization_grant_set(p_model uuid, p_tenant uuid, p_granted boolean) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
    v_changed  boolean;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_grant_set needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NOT pandokos.organization_owns_tenant(p_tenant) THEN
        RAISE EXCEPTION 'no such tenant' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_tenant_unknown';
    END IF;
    IF p_granted THEN
        PERFORM 1 FROM pandokos.model_organization_grant g WHERE g.model_id = p_model AND g.organization_id = o FOR KEY SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'the organization does not hold the model' USING ERRCODE = 'no_data_found', CONSTRAINT = 'model_organization_grant_missing';
        END IF;
        INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES (p_model, p_tenant) ON CONFLICT DO NOTHING;
    ELSE
        DELETE FROM pandokos.model_tenant_grant g WHERE g.model_id = p_model AND g.tenant_id = p_tenant;
    END IF;
    v_changed := FOUND;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_changed;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_grant_set(uuid, uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_grant_set(uuid, uuid, boolean) TO pandokos_admin;

-- In the session of an organization: the grants of its tenants.
CREATE FUNCTION pandokos.organization_tenant_grants()
    RETURNS TABLE (model_id uuid, tenant_id uuid, created_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_tenant_grants needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT g.model_id, g.tenant_id, g.created_at FROM pandokos.model_tenant_grant g
         WHERE g.tenant_id IN (SELECT l.tenant_id FROM pandokos.organization_tenant_links(o) l)
         ORDER BY g.model_id, g.tenant_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_tenant_grants() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_tenant_grants() TO pandokos_admin;

-- 6. Usage of the tenants of an organization, for the counters and for the totals. The tables of usage are
--    tenant-scoped: the owner reads them one tenant at a time, in that tenant's session.

-- One tenant's usage for the counters of its organization, as AggregateUsageForLimits computes it for the
-- tenant, without the principal and the key. Called by the owner only.
CREATE FUNCTION pandokos.tenant_usage_for_limits(p_tenant uuid, p_from timestamptz, p_live_from timestamptz, p_to timestamptz)
    RETURNS TABLE (minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_prev text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant::text, true);
    RETURN QUERY
        WITH p AS (
            SELECT p_from AS f, p_live_from AS l, p_to AS t,
                   COALESCE((SELECT s.watermark FROM pandokos.usage_rollup_state s), '-infinity'::timestamptz) AS wm
        ), w AS (
            SELECT p.*, CASE WHEN b.hi > b.lo THEN b.lo ELSE p.f END AS lo, CASE WHEN b.hi > b.lo THEN b.hi ELSE p.f END AS hi
              FROM p, LATERAL (
                SELECT CASE WHEN date_bin('1 hour', p.f, '2000-01-01 00:00:00+00') = p.f THEN p.f
                            ELSE date_bin('1 hour', p.f, '2000-01-01 00:00:00+00') + interval '1 hour' END AS lo,
                       date_bin('1 hour', LEAST(p.l, p.t), '2000-01-01 00:00:00+00') AS hi) b
        ), parts AS (
            SELECT 0::bigint AS minute, r.provider, r.model_id, r.currency, r.requests,
                   (r.input_tokens + r.estimated_input_tokens + r.output_tokens + r.estimated_output_tokens)::numeric AS tokens,
                   r.cost
              FROM pandokos.usage_rollup r, w
             WHERE r.credential AND r.hour >= w.lo AND r.hour < w.hi
            UNION ALL
            SELECT CASE WHEN u.started_at >= w.l THEN floor(extract(epoch FROM u.started_at) / 60)::bigint ELSE 0 END,
                   u.provider, COALESCE(u.model_id::text, ''), COALESCE(u.currency, ''), 1,
                   (COALESCE(u.input_tokens, u.estimated_input_tokens, 0) + COALESCE(u.output_tokens, u.estimated_output_tokens, 0))::numeric,
                   COALESCE(u.cost, 0)
              FROM pandokos.usage_record u, w
             WHERE u.credential_id IS NOT NULL
               AND ((u.started_at >= w.f AND u.started_at < w.lo)
                    OR (u.started_at >= w.hi AND u.started_at < w.t)
                    OR (u.recorded_at >= w.wm AND u.started_at >= w.lo AND u.started_at < w.hi))
        )
        SELECT x.minute::bigint, COALESCE(pr.id::text, '')::text, x.model_id::text, x.currency::text,
               sum(x.requests)::bigint, sum(x.tokens)::numeric, sum(x.cost)::numeric
          FROM parts x LEFT JOIN pandokos.provider pr ON pr.name = x.provider
         GROUP BY x.minute, pr.id, x.model_id, x.currency;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_usage_for_limits(uuid, timestamptz, timestamptz, timestamptz) FROM PUBLIC;

-- In the session of an organization, by the worker: what the ledgers of its tenants hold for the requests
-- that started in [p_from, p_to), by minute, provider, model and currency. The counters of the organization
-- are loaded and rebased from it (ADR 0092).
CREATE FUNCTION pandokos.organization_usage_for_limits(p_from timestamptz, p_live_from timestamptz, p_to timestamptz)
    RETURNS TABLE (minute bigint, provider_id text, model_id text, currency text, requests bigint, tokens numeric, cost numeric)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_usage_for_limits needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN QUERY
        SELECT x.minute, x.provider_id, x.model_id, x.currency,
               sum(x.requests)::bigint, sum(x.tokens)::numeric, sum(x.cost)::numeric
          FROM pandokos.organization_tenant_links(o) l,
               LATERAL pandokos.tenant_usage_for_limits(l.tenant_id, p_from, p_live_from, p_to) x
         GROUP BY x.minute, x.provider_id, x.model_id, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_usage_for_limits(timestamptz, timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_usage_for_limits(timestamptz, timestamptz, timestamptz) TO pandokos_worker;

-- One tenant's totals from its hourly rollup, by period (hour, day or month in UTC, or total), provider,
-- model and currency, with the time up to which the rollup is complete. Called by the owner only.
CREATE FUNCTION pandokos.tenant_usage_totals(p_tenant uuid, p_from timestamptz, p_to timestamptz, p_period text)
    RETURNS TABLE (period_start timestamptz, provider text, model text, currency text, requests bigint, input_tokens bigint,
                   output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_prev text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant::text, true);
    RETURN QUERY
        SELECT CASE WHEN p_period = 'total' THEN p_from ELSE pg_catalog.date_trunc(p_period, r.hour, 'UTC') END,
               r.provider, r.model, r.currency, sum(r.requests)::bigint,
               sum(r.input_tokens + r.estimated_input_tokens)::bigint, sum(r.output_tokens + r.estimated_output_tokens)::bigint,
               sum(r.cost)::numeric, sum(r.cost_unknown)::bigint,
               (SELECT s.watermark FROM pandokos.usage_rollup_state s)
          FROM pandokos.usage_rollup r
         WHERE r.hour >= p_from AND r.hour < p_to
         GROUP BY 1, r.provider, r.model, r.currency;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_usage_totals(uuid, timestamptz, timestamptz, text) FROM PUBLIC;

-- In the session of an organization: the totals of its tenants, one row per tenant, period, provider, model
-- and currency (ORG-22). Totals only: no principal, no key, no request.
CREATE FUNCTION pandokos.organization_usage_report(p_from timestamptz, p_to timestamptz, p_period text)
    RETURNS TABLE (tenant_id uuid, period_start timestamptz, provider text, model text, currency text, requests bigint,
                   input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    o          uuid := pandokos.current_organization_id();
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_usage_report needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > interval '400 days'
       OR p_period IS NULL OR p_period NOT IN ('hour', 'day', 'month', 'total') THEN
        RAISE EXCEPTION 'invalid range or period' USING ERRCODE = 'check_violation';
    END IF;
    RETURN QUERY
        SELECT l.tenant_id, x.period_start, x.provider, x.model, x.currency, x.requests, x.input_tokens, x.output_tokens,
               x.cost, x.unpriced_requests, min(x.complete_until) OVER ()
          FROM pandokos.organization_tenant_links(o) l,
               LATERAL pandokos.tenant_usage_totals(l.tenant_id, p_from, p_to, p_period) x
         ORDER BY l.tenant_id, x.period_start, x.provider, x.model, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_usage_report(timestamptz, timestamptz, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_usage_report(timestamptz, timestamptz, text) TO pandokos_admin;

-- In platform scope: the totals of organizations, one row per organization, period, provider, model and
-- currency (USE-06): the sum over the organization's tenants, never a row of one tenant. p_organization
-- selects one organization; NULL is all of them.
CREATE FUNCTION pandokos.platform_usage_report(p_from timestamptz, p_to timestamptz, p_period text, p_organization uuid)
    RETURNS TABLE (organization_id uuid, period_start timestamptz, provider text, model text, currency text, requests bigint,
                   input_tokens bigint, output_tokens bigint, cost numeric, unpriced_requests bigint, complete_until timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_usage_report needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF p_from IS NULL OR p_to IS NULL OR p_from >= p_to OR p_to - p_from > interval '400 days'
       OR p_period IS NULL OR p_period NOT IN ('hour', 'day', 'month', 'total') THEN
        RAISE EXCEPTION 'invalid range or period' USING ERRCODE = 'check_violation';
    END IF;
    RETURN QUERY
        SELECT l.organization_id, x.period_start, x.provider, x.model, x.currency, sum(x.requests)::bigint,
               sum(x.input_tokens)::bigint, sum(x.output_tokens)::bigint, sum(x.cost)::numeric,
               sum(x.unpriced_requests)::bigint, min(min(x.complete_until)) OVER ()
          FROM pandokos.organization_tenant_links(p_organization) l,
               LATERAL pandokos.tenant_usage_totals(l.tenant_id, p_from, p_to, p_period) x
         GROUP BY l.organization_id, x.period_start, x.provider, x.model, x.currency
         ORDER BY l.organization_id, x.period_start, x.provider, x.model, x.currency;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_usage_report(timestamptz, timestamptz, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_usage_report(timestamptz, timestamptz, text, uuid) TO pandokos_admin;

-- 7. A ceiling of the platform reached by an organization: the event in the organization's log. Called by
--    the gateway and the worker when the counter of the organization crosses a threshold or is exhausted;
--    the rule must be one that applies to the organization, and the same fact is written once.
CREATE FUNCTION pandokos.organization_ceiling_event(p_organization uuid, p_kind text, p_rule_id uuid, p_period_start timestamptz,
                                                    p_period_end timestamptz, p_percent smallint, p_observed numeric) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    v_cost     boolean;
    v_written  boolean;
BEGIN
    IF p_kind IS NULL OR p_kind NOT IN ('threshold_reached', 'exhausted') OR p_period_start IS NULL OR p_period_end IS NULL
       OR p_period_end <= p_period_start OR p_percent IS NULL OR p_percent NOT BETWEEN 0 AND 100 OR p_observed IS NULL OR p_observed < 0 THEN
        RAISE EXCEPTION 'invalid ceiling event' USING ERRCODE = 'check_violation';
    END IF;
    SELECT c.metric, c.limit_value, c.currency,
           COALESCE((SELECT p.name FROM pandokos.provider p WHERE p.id = c.provider_id), '') AS provider,
           COALESCE((SELECT m.name FROM pandokos.model m WHERE m.id = c.model_id), '') AS model
      INTO r FROM pandokos.platform_organization_limit c
     WHERE c.id = p_rule_id AND (c.organization_id IS NULL OR c.organization_id = p_organization);
    IF NOT FOUND THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    v_cost := r.metric IN ('cost_per_day', 'cost_per_month');
    v_written := pandokos.organization_limit_event_append(p_organization, p_kind, p_rule_id::text,
        p_kind || ':' || p_rule_id::text || ':' || extract(epoch FROM p_period_start)::bigint::text || ':' || p_percent::text,
        pg_catalog.jsonb_build_object(
            'level', 'platform', 'rule_id', p_rule_id, 'provider', NULLIF(r.provider, ''), 'model', NULLIF(r.model, ''),
            'metric', r.metric, 'currency', NULLIF(r.currency, ''),
            'period', pg_catalog.jsonb_build_object('start', pandokos.rfc3339(p_period_start), 'end', pandokos.rfc3339(p_period_end)),
            'percent', CASE WHEN p_kind = 'threshold_reached' THEN p_percent END,
            'limit', CASE WHEN NOT v_cost THEN r.limit_value END,
            'amount', CASE WHEN v_cost THEN pg_catalog.trim_scale(r.limit_value::numeric / 1000000)::text END,
            'observed', pg_catalog.trim_scale(p_observed)::text));
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_written;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_ceiling_event(uuid, text, uuid, timestamptz, timestamptz, smallint, numeric) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_ceiling_event(uuid, text, uuid, timestamptz, timestamptz, smallint, numeric)
    TO pandokos_gateway, pandokos_worker;

-- 8. The conversion of v0.4 (ADR 0092). In platform scope. Until it has run after the upgrade is declared
--    complete, the new tables mirror the old ones, which a binary built for schema 20 still writes: an
--    organization holds every model one of its tenants holds; the ceiling of the platform on a tenant is the
--    ceiling on the tenant's organization, with the identifier of the rule it converts (the lowest when an
--    organization has several tenants with the same rule); the default for tenants is the default for
--    organizations; an organization counts its days in the time zone of its first tenant. Afterwards it does
--    nothing. Returns what it did.
CREATE FUNCTION pandokos.governance_wanted()
    RETURNS TABLE (id uuid, organization_id uuid, provider_id uuid, model_id uuid, metric text, limit_value bigint,
                   currency text, enforce boolean, thresholds smallint[])
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    BEGIN ATOMIC
        SELECT DISTINCT ON (w.organization_id, w.provider_id, w.model_id, w.metric, w.currency)
               w.id, w.organization_id, w.provider_id, w.model_id, w.metric, w.limit_value, w.currency, w.enforce, w.thresholds
          FROM (SELECT r.id, CASE WHEN r.tenant_id IS NOT NULL THEN pandokos.organization_of_tenant(r.tenant_id) END AS organization_id,
                       r.provider_id, r.model_id, r.metric, r.limit_value, r.currency, r.enforce, r.thresholds
                  FROM pandokos.platform_limit_rule r
                 WHERE r.tenant_id IS NULL OR pandokos.organization_of_tenant(r.tenant_id) IS NOT NULL) w
         ORDER BY w.organization_id, w.provider_id, w.model_id, w.metric, w.currency, w.limit_value, w.id;
    END;
REVOKE ALL ON FUNCTION pandokos.governance_wanted() FROM PUBLIC;

CREATE FUNCTION pandokos.governance_convert() RETURNS jsonb
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_grants   integer := 0;
    v_limits   integer := 0;
    v_zones    integer := 0;
    v_complete boolean;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'governance_convert needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.governance_convert', 0));
    IF (SELECT s.converted_at IS NOT NULL FROM pandokos.governance_state s WHERE s.id = 1) THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN pg_catalog.jsonb_build_object('complete', true, 'grants', 0, 'limits', 0, 'time_zones', 0);
    END IF;

    INSERT INTO pandokos.model_organization_grant (model_id, organization_id)
    SELECT DISTINCT g.model_id, pandokos.organization_of_tenant(g.tenant_id) FROM pandokos.model_tenant_grant g
     WHERE pandokos.organization_of_tenant(g.tenant_id) IS NOT NULL
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_grants = ROW_COUNT;

    INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone)
    SELECT z.organization_id, z.time_zone FROM pandokos.organization_time_zones() z WHERE z.time_zone <> ''
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS v_zones = ROW_COUNT;

    IF EXISTS ((SELECT w.* FROM pandokos.governance_wanted() w
                EXCEPT
                SELECT c.id, c.organization_id, c.provider_id, c.model_id, c.metric, c.limit_value, c.currency, c.enforce, c.thresholds
                  FROM pandokos.platform_organization_limit c)
               UNION ALL
               (SELECT c.id, c.organization_id, c.provider_id, c.model_id, c.metric, c.limit_value, c.currency, c.enforce, c.thresholds
                  FROM pandokos.platform_organization_limit c
                EXCEPT
                SELECT w.* FROM pandokos.governance_wanted() w)) THEN
        DELETE FROM pandokos.platform_organization_limit;
        INSERT INTO pandokos.platform_organization_limit (id, organization_id, provider_id, model_id, metric, limit_value, currency, enforce, thresholds)
        SELECT w.* FROM pandokos.governance_wanted() w;
        GET DIAGNOSTICS v_limits = ROW_COUNT;
    END IF;

    v_complete := pandokos.upgrade_is_complete();
    IF v_complete THEN
        UPDATE pandokos.governance_state SET converted_at = pg_catalog.now() WHERE id = 1;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN pg_catalog.jsonb_build_object('complete', v_complete, 'grants', v_grants, 'limits', v_limits, 'time_zones', v_zones);
END
$$;
REVOKE ALL ON FUNCTION pandokos.governance_convert() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.governance_convert() TO pandokos_admin, pandokos_worker;

-- In platform scope, by the worker: removes the grants, ceilings and settings of organizations that are
-- deleted. Returns the number of rows removed.
CREATE FUNCTION pandokos.governance_purge() RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint := 0;
    k          bigint;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'governance_purge needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    DELETE FROM pandokos.model_organization_grant g WHERE pandokos.organization_state(g.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.platform_organization_limit c WHERE pandokos.organization_state(c.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.organization_limit_rule r WHERE pandokos.organization_state(r.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    DELETE FROM pandokos.organization_limit_setting s WHERE pandokos.organization_state(s.organization_id) = 'deleted';
    GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.governance_purge() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.governance_purge() TO pandokos_worker;

-- 9. What exists is converted now.

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.governance_convert();
SELECT pg_catalog.set_config('app.scope', '', true);
```

## Part B — Tests first (commit: `test: sprint 13.3 tests of governance`)

Files: tests only, next to the code they test, plus `test/dbtest` helpers of §7. Write T-1532 to T-1579,
T-1582, T-R146, T-R147 as §9 states them (T-1580 and T-1581 belong to D). Tests of code that does not exist
yet compile against the signatures of the parts below and are skipped with `t.Skip("sprint 13.3 part Cn")`
only where the package would not build; each part removes its skips. Seed v0.4 shapes with the existing
legacy helpers (`platform_limit_rule` and `model_tenant_grant` rows written as the admin role in platform
scope). T-1575 walks `admin.v1.yaml`: every path under `/v1/organizations/{organization}` must have a row
in its table, so C3 extends the table when it adds paths. T-1548 takes its statements from the queries of
the previous release (`git show $(cat test/upgrade/PREVIOUS):internal/store/queries/sql/…`; if the path
differs in that tag, find it with `git ls-tree -r --name-only`), not from memory.

Done when: `go vet ./...` passes; the database tests of part A pass; the others fail or skip for the reason
named.

## Part C1 — Permissions and roles (commit: `feat(authz): permissions of governance; organization-billing holds its permissions`)

Files: `internal/kernel/authz/authz.go`, `roles.go`; `internal/modules/llmgateway/perm/perm.go`; goldens.

- Kernel constants `OrganizationEventRead = "organization_event:read"` (rank 1080, roles
  organization-auditor), `OrganizationEventWrite = "organization_event:write"` (rank 1090).
- Gateway constants `OrganizationGrantRead|Write`, `OrganizationLimitRead|Write|Delete`,
  `OrganizationUsageRead`, `PlatformUsageRead` with the ranks, scopes and roles of §5.10; none `InTenant`.
- `RoleOrganizationBilling` is declared through `Roles:` of the permissions (the kernel's role table takes
  `heldBy(RoleOrganizationBilling)`); its description: "Reads the organization's usage totals and grants;
  sets the ceilings of its tenants". Descriptions of `platform_limit:*` and `catalog:write` say
  "organizations".

Done when: T-1576 passes; `go test ./internal/kernel/authz/... ./internal/modules/llmgateway/perm/...`.

## Part C2 — Admission at three levels ⚠ second review (commit: `feat(limits): ceilings of the organization and of the platform on the organization's counters`)

Files: `internal/modules/llmgateway/limits/` (`rules.go`, `load.go`, `events.go`, new `hierarchy.go`),
`resolver/limits.go`, `gateway` (refusal rendering), worker wiring of the ledger. Needs A.

```go
// package limits
const LevelOrganization = "organization" // beside LevelPlatform, LevelTenant

// Ceilings is what the platform sets on the organization of a tenant.
type Ceilings struct {
    Organization organization.ID
    Zone         *time.Location // organization_limit_setting; UTC without a row
    Default, Own []Rule         // platform_organization_limit: organization_id NULL, = Organization
}

// NewHierarchyRuleSet replaces NewScopedRuleSet. orgDefault and orgTenant are the organization's rules
// (organization_limit_rule: tenant_id NULL, = t); they take the slot the platform's rules on a tenant had,
// with level LevelOrganization. c may be the zero value (tenant without organization).
func NewHierarchyRuleSet(t tenant.ID, c Ceilings, orgDefault, orgTenant, rules []Rule) *RuleSet

// Parent is the rule set of the organization: its limits have Tenant = tenant.ID(c.Organization) (the
// owner of the counters), the tenant subject, level LevelPlatform and periods in c.Zone. nil when the
// organization has no ceiling.
func (s *RuleSet) Parent() *RuleSet

// OwnerLedger answers Ledger.Usage for a counter owner of either kind.
type OwnerLedger struct {
    Tenant       Ledger                                       // the ledger of today
    Organization Ledger                                       // organization_usage_for_limits, organization session
    Known        func(ctx context.Context, id tenant.ID) (bool, error) // organization_known; cached forever per id
}
func (l *OwnerLedger) Usage(ctx context.Context, owner tenant.ID, from, liveFrom, to time.Time) ([]UsageRow, error)
```

1. `LoadRules` (tenant session, one transaction): the tenant's rules as today; `organization_limit_rule`
   rows visible to the session (default, own); `LoadOrganizationCeilings`; the organization identifier from
   `pandokos.tenant_organization_id()`. It reads `platform_limit_rule` no more.
2. `resolver/limits.go`: extract the body of `reserve` into `reserveOwner(ctx, set *RuleSet, q Query) (Reservation, *gateway.LimitRefusal, error)`.
   `reserve` calls it for `set.Parent()` when not nil, then for `set`; on a refusal or an error of the
   second it calls `store.Release` on the first reservation before returning. The reservation the request
   carries holds both; settle and release walk both, parent last. A refusal of the parent is rewritten:
   `Level = LevelPlatform`, `Limit` and `Remaining` unset (the renderer omits unset members and the two
   headers), `Scope`, `Metric`, `RetryAfter`, `Reset` kept.
3. `EventWriter`: a limit of level `platform` → `RecordOrganizationCeilingEvent(owner, kind, rule, period,
   percent, observed)` outside any session; other levels → `limit_event` as today with the level of the
   rule that set the maximum.
4. Worker: `Reconciler` and `LoadServer` get `&OwnerLedger{…}`; the organization ledger runs
   `db.WithOrganization(ctx, organization.ID(owner), …)` on the worker pool. Nothing else in `Reconciler`,
   `Store`, `PeriodStore`, the Lua scripts or the load queue changes; if a change there seems needed, stop
   and ask.
5. Metrics: the `level` label takes `organization`; add nothing else.

Done when: T-1549 to T-1558 pass with `-race` on both stores; the limit tests of earlier sprints pass with
the changes of §9; `go test ./internal/modules/llmgateway/...`.

## Part C3 — The document, generated code, stubs (commits: `feat(adminapi): governance in the document`, then none)

Files: `api/openapi/admin.v1.yaml`, generated server and clients (`make generate`), stubs that answer
`501` in the owners' packages, `docs/reference/permissions.md` (generated), the table of T-1575.

- Tags (with owner): `organization-grants`, `organization-limits`, `organization-usage`, `platform-usage`
  → `llm-gateway`; `organization-events` → `kernel`. Changed operations keep their tags.
- Operations, paths, permissions: §5.11. Lists page with `Limit` and `Cursor` as existing lists. Exports:
  query `format: ndjson|csv` (default `ndjson`), as `exportUsageRecords`.
- Parameters: `Organization` (existing), `Model`, `Tenant`, `Rule` (existing); usage: `from`, `to`
  (RFC 3339, required, whole hours, `to - from` ≤ 400 days), `period: hour|day|month|total` (default `day`),
  platform only: `organization` (name or identifier, optional). Events export: `after` (integer ≥ 0,
  default 0), `limit` (1 to 1000, default 100).
- Schemas (all `additionalProperties: false`):

```yaml
ModelOrganizationGrant:   {organization_id, organization_name, created_at}
OrganizationModelGrant:   {model_id, provider, model, tenants: [{tenant_id, tenant_name, created_at}]}
PlatformLimit:            # changed: `tenant` removed
  {id, organization_id?: uuid (absent: default for every organization), organization_name?, provider?, model?,
   metric, limit? | amount?, currency?, enforce, thresholds, created_at, updated_at}
PlatformLimitCreate:      {organization?: name or id, provider?, model?, metric, limit? | amount?, currency?, enforce?, thresholds?}
OrganizationLimit:        {id, tenant_id?: uuid (absent: default for every tenant), tenant_name?, …as PlatformLimit}
OrganizationLimitCreate:  {tenant?: name or id, …as PlatformLimitCreate}
LimitUpdate:              existing schema of updatePlatformLimit (limit | amount, enforce, thresholds)
AppliedCeiling:           {id, level: organization|platform, default: boolean, provider?, model?, metric, limit? | amount?, currency?, enforce, thresholds}
OrganizationLimitTimeZone: {time_zone: IANA name}
UsageTotal:               {period_start, provider, model, currency, billing_currency: boolean, requests, input_tokens,
                           output_tokens, cost: decimal string, unpriced_requests}
OrganizationUsageRow:     UsageTotal + {tenant_id, tenant_name}
PlatformUsageRow:         UsageTotal + {organization_id, organization_name}
OrganizationUsageReport:  {from, to, period, complete_until?: date-time, rows: [OrganizationUsageRow]}
PlatformUsageReport:      {from, to, period, complete_until?: date-time, rows: [PlatformUsageRow]}
OrganizationEventWebhook: {url, enabled, secret_created_at, previous_secret_expires_at?, cursor_seq, failures, failing_since?,
                           next_attempt_at, last_success_at?, last_failure_at?, last_error?, last_status?, skipped_events,
                           last_skipped_seq?, created_at, updated_at}
OrganizationEventWebhookPut:     {url, enabled?: boolean (default true)}
OrganizationEventWebhookCreated: OrganizationEventWebhook + {secret: string (whsec_…, shown once)}   # 201 on creation; 200 without secret on change
OrganizationEventWebhookRotate:  {previous_valid_for_seconds?: integer 0..604800 (default 86400)}    # answer: OrganizationEventWebhookCreated
OrganizationEvent:        the CloudEvents JSON of ADR 0072 (specversion, id, source, type, time, subject?, organizationid,
                           tenantid?, sequence, data)
Me (changed):             + organization?: {id, name, display_name}, usage_totals_read_by?: "organization"   # tenant principals
Organization (own, changed): + usage_totals_read_by: "platform"
ProblemCode:              + model_not_granted
```

  Names of tenants and organizations in rows are read through the kernel's queries in the handler
  (organization session: `organization_tenants`; platform scope: the organization table), never by the
  definer functions of usage. Cost ceilings use `amount` and `currency` as tenant limits do.
- Responses: `200`/`201`/`204` as the twin tenant operations; `400 invalid_request`, `401`, `403`, `404`,
  `409 conflict | upgrade_pending | model_not_granted`, `429`, `500`, `503` by reference.
- Removed: `listTenantPlatformLimits` and its schema; the `Tenant` path parameter of model grants.

Done when: `make generate generate-check` pass; the document tests (owner tags, permissions, T-1575's
table) pass; the tree builds with stubs.

## Part C4 — Grants and ceilings in the administration API ⚠ second review (commit: `feat(admin): grants in cascade; ceilings of the platform on organizations and of organizations on tenants`)

Files: `internal/modules/llmgateway/admin/grants.go`, `platform_limits.go`, new `organization_limits.go`,
their registration. Needs A, C1, C3.

- **The gate.** `governance.Converted(ctx, db) (bool, error)` reads `governance_state` (unscoped), caches
  `true` forever. Every write handler of this part calls it first: `false` → `409 upgrade_pending`
  (the kernel's existing problem).
- Platform handlers run in platform scope; the organization is resolved by name or identifier with the
  kernel's query (unknown → 404). `revokeModelGrant` calls `RevokeModelFromOrganization` (NULL → 404) and
  audits `tenant_grants_removed`. `grantModel` refuses a model of availability `all` as today.
- Organization handlers run `db.WithOrganization`; the tenant of the path is resolved by the kernel's
  `organization_tenants` (unknown or foreign → 404) before `SetOrganizationGrant`.
- Ceilings: validation as tenant limits (metric, range, thresholds, soft rules); a cost metric needs
  `currency` equal to the organization's billing currency (`invalid_request`, field `currency`; for a
  default of the platform, any ISO currency is accepted and applies to organizations that bill in it);
  provider and model resolved as today.
- Audit rows of §5.11 at both levels in the transaction of the write (the lower level's row through the
  kernel's existing function for "what a higher level does": `organization_audit_event` from platform scope;
  the tenant's audit row through `db.WithOrganization` + the tenant session helper 13.1 uses for
  `organization_tenant_*`).
- `listTenantOrganizationLimits` (tenant session) and `listOrganizationPlatformLimits` (organization
  session) return `AppliedCeiling`; a row of the tenant or organization hides the default of the same
  provider, model, metric and currency.

Done when: T-1559 to T-1565 pass; `grep -rn "listTenantPlatformLimits\|ListTenantPlatformLimits"` finds
nothing outside history and release notes.

## Part C5 — Conversion, purge, lifecycle (commit: `feat(worker): the conversion of grants and ceilings; rows of deleted organizations are purged`)

Files: new `internal/modules/llmgateway/governance/` (`convert.go`, `job.go`), `module.go`,
`internal/kernel/module/module.go`, `cmd/pandokos/upgrade.go`, `internal/modules/llmgateway/gwmove/`. Needs A.

```go
// package module — Module gains:
// Convert runs the module's conversion of the previous release's data in platform scope; done says that
// nothing is left to convert. The zero value converts nothing.
Convert func(ctx context.Context, tx store.Tx) (summary string, done bool, err error)

// package governance
type Conversion struct{ Complete bool; Grants, Limits, TimeZones int }
func Convert(ctx context.Context, tx store.Tx) (Conversion, error) // SELECT pandokos.governance_convert()
func Converted(ctx context.Context, db *store.DB) (bool, error)
```

- Worker job `governance` (`Registrar.Job("worker", "governance", run)`, every pass): `Convert` until
  `Complete`; then `PurgeGovernance`. Log `governance converted` when a count is not zero or `Complete`
  turns true. Audit `governance.convert` (platform log) once, when it completes, with the counts.
- `pandokos upgrade complete`: after the kernel's conversion, each module's `Convert`; prints
  `governance: <grants> organization grants, <limits> ceilings, <time_zones> time zones` or
  `governance: nothing left to convert`. `upgrade status` prints `governance: mirrored|converted` and the
  number of converted cost ceilings whose currency is not the organization's billing currency (R-9).
- `Lifecycle.Erase`: `DeleteOrganizationLimitsOfTenant` in the tenant's session, in the existing batch loop.
- `gwmove`: the export's report gains the warning `organization ceilings are not carried` with their count.
- `tables` in `module.go`: the five gateway tables of A.

Done when: T-1538 (through Go), T-1547, T-1565, T-1582 pass.

## Part C6 — Usage totals and transparency (commit: `feat(admin): usage totals of an organization per tenant and of the platform per organization`)

Files: new `internal/modules/llmgateway/admin/usage_totals.go`; kernel `internal/kernel/admin` (`getMe`,
`getOwnOrganization`). Needs A, C1, C3.

- Report: one call of the function, rows mapped to the schema, names joined in Go, `billing_currency` set
  by comparing with the organization's billing currency; `complete_until` from the first row (absent when
  there is none). Export: the same rows streamed (`ndjson`: one row per line; `csv`: header row, members in
  schema order), audit `organization_usage.export` / `platform_usage.export` with the range and the row
  count. Cost as a decimal string with the scale the tenant report uses.
- `getMe`: for a tenant principal, `GetTenantOrganization` in the tenant's session.
- Measure `platform_usage_report` on 2 000 tenants with 30 days of rollups (a benchmark, not a test);
  report the time; above 5 s is a finding for the orchestrator (R-6).

Done when: T-1539 (through Go), T-1566 to T-1569 pass.

## Part C7 — The organization's secret, webhook and export (commit: `feat(admin): the event webhook of an organization and the export of its events`)

Files: new `internal/kernel/vault/orgsecret.go`, `internal/kernel/admin/organization_events.go`,
`internal/kernel/outbox/schema/` (eight schemas, registered in the kernel's `EventTypes`). Needs A, C1, C3.

```go
// package vault
const formatOrganizationSecret = 0x04
// SealOrganizationSecret seals plaintext under the active key version of the organization of the
// transaction (organization session): 0x04 | version (4 bytes, big endian) | nonce | ciphertext | tag,
// AES-256-GCM, additional data "pandokos/osec/v1" 0x00 organization (16 bytes) purpose 0x00 version.
func (k *Keyring) SealOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose string, plaintext secret.Secret) (sealed []byte, version int32, err error)
func (k *Keyring) OpenOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose string, version int32, sealed []byte) (secret.Secret, error)
```

  Both read the key row with `GetOrganizationSessionKEK` and unwrap it through the keyring's existing
  cache (`organizationKey`). The purpose of the webhook is `event-webhook`. An organization without an
  active key version gets one as 13.1 creates it for a first tenant (`CreateOrganizationKey` in platform
  scope) before the webhook is written; if that is not reachable from an organization request, stop and ask.
- Handlers: `put` creates (generates 32 random bytes, `whsec_` + base64, seals, returns the secret once)
  or changes address and `enabled` (enabling clears back-off and lease); `rotate` seals a new secret and
  sets `previous_secret_expires_at`; `get`; `delete`. Address checks: the functions tenant destinations use.
  Audit actions of §5.11, details `{url_host, enabled}` only.
- `exportOrganizationEvents`: `SequenceOrganizationEvents`, then `ListOrganizationEvents`, each rendered by
  `outbox.Render` with `Envelope{Source, OrganizationID, TenantID}`; NDJSON; audit `organization_event.export`.
- `outbox.Envelope` gains `OrganizationID organization.ID` → extension attribute `organizationid`.

Done when: T-1570, T-1572, T-1573 (API half), T-1579 pass.

## Part C8 — Delivery ⚠ second review (commit: `feat(worker): signed delivery of an organization's events; the secret follows the organization's key`)

Files: new `internal/kernel/outbox/organization.go`, worker wiring, `internal/kernel/vault` rewrap. Needs C7.

```go
// package outbox
type OrganizationRelay struct {
    DB *store.DB; Keys *vault.Keyring; Deliver *Deliverer; Source string
    MaxAttempts int; MaxBackoff, Lease time.Duration; Batch int; Log *slog.Logger; Now func() time.Time
}
// Pass delivers what is due once and returns the number of events settled.
func (r *OrganizationRelay) Pass(ctx context.Context) (int, error)
```

- `Pass`: `ListOrganizationWebhooksDue(Batch)` in platform scope; per organization, in its session:
  sequence; lease (`lease_token`, `lease_until = now + Lease`, only if free: a second worker gets no row);
  read up to `Batch` events after `cursor_seq` in order; open the secret (and the previous one while not
  expired); for each event `Sign` + `Deliverer.Send` with headers of ADR 0071; on success move the cursor;
  on failure stop the batch, `failures + 1`, `next_attempt_at = now + Backoff(failures, MaxBackoff, rnd)`;
  when `failures` reaches `MaxAttempts` for the head event: skip it (cursor + 1, `skipped_events + 1`,
  `last_skipped_seq`, failures reset), log `organization event skipped`, count M82 `skipped`. Release the
  lease in the settling statement. Configuration: `events.delivery.*` and `events.relay.*` as the tenant
  relay reads them.
- Retention: the worker's retention job calls `RetainOrganizationEvents(now - events.retention)`.
- Rewrap: in `Rewrapper.Pass`, for an organization with a retiring key version, in its session: if the
  webhook's `secret_key_version` or `previous_secret_key_version` is not the active version, open and seal
  again, `ResealOrganizationEventWebhook` (sets `resealed_at`), log `organization webhook secret resealed`;
  then `organization_kek_retire` as today.
- M82 registered in the kernel's metrics; documented in E.

Done when: T-1571, T-1573, T-1574 pass; the tenant relay's tests pass unchanged.

## Part C9 — Documents and CLI (commit: `feat(cli): governance of an organization; documents by level`)

Files: `internal/modules/llmgateway` sections, kernel organization sections, `internal/cli/`,
`cmd/pandokos/main.go`, SDK suites. Needs C4, C6, C7.

- Sections: gateway `model_grants` and `platform_limits` (KindPlatform) name `organization`; new
  `organization_limit_time_zones` (KindPlatform); new `model_grants` and `limits` (KindOrganization);
  kernel `event_webhook` (KindOrganization: `url`, `enabled`; creating one through a document prints the
  secret once on the command's output and never writes it to the plan file).
- CLI words: `organization grants list|grant|revoke`, `organization limits list|create|update|delete`,
  `organization platform-limits list`, `organization usage report|export`, `organization events export`,
  `organization webhook show|set|rotate-secret|delete`, `platform usage report|export`,
  `platform-limit … --organization`, `platform-limit time-zone show|set`, `model grant|revoke --organization`.

Done when: T-1577, T-1578 pass; `make test-sdk`.

## Part D — Suites and scripts (commit: `build: sprint 13.3 the upgrade suite and the compose scenario on governance`)

- `test/upgrade`: the v0.4.1 world of §7; T-1580 (mixed fleet: one gateway of each binary on the same
  database and Valkey; a per-day platform ceiling is refused by both at the same total; a v0.4.1 write of
  a platform limit is followed within one worker pass; `upgrade complete`; identifiers and day boundaries
  compared before and after).
- `test/compose`: T-1581. Steps that run the previous image keep its commands.
- `grep -rn "platform-limits\|grants/" test/compose test/container test/kind test/drill test/cells deploy docs`
  and fix every use of a changed operation. `deploy/postgres/recover-lost-kek.sql` and any script that lists
  tables: the eight new tables; the webhook's sealed secret is lost with the organization's key (say so).
- `.github/workflows/ci.yml` only if a suite needs a new step; never the release workflows.

Done when: `make test-upgrade` passes locally; CI-only suites are listed in the report as run in CI or not.

## Part E — Documentation and decision records (commit: `docs: sprint 13.3 governance; ADR 0092, 0093, 0094`)

- **ADR 0092 — Ceilings by level and the counters of an organization.** Context (§7 of the proposal,
  ORG-18 to ORG-20). Decisions D-2 to D-9, D-20 to D-22: three levels and two owners; the organization's
  identifier as counter owner; order and compensation of the two reservations and the bound it gives; the
  organization's ledger; the refusal of level `platform`; currency; time zone; the mirror and its end;
  grants in cascade with an unchanged hot path. Consequences: R-1, R-3, R-4, R-5. Alternatives: one atomic
  script over both owners (two hash slots: impossible in a cluster, needless for the bound); a ceiling
  enforced as the sum of tenant counters (a read of N counters per request); two rule paths until
  completion; a grant lookup at two levels per request. Status `proposed`.
- **ADR 0093 — Usage totals by level.** Decisions D-10, D-11 and the rule. **Amendment of ADR 0054**, to be
  added to it as a dated History line and this replacement of its point on who reads usage: "Usage data is
  the tenant's. Its records, principals, keys, metadata, limit events and price lists are read by roles of
  the tenant only. From v0.5 each level above reads the totals of the level directly below it and nothing
  further down: an organization reads, per tenant, provider, model, currency and period, the number of
  requests, the token sums and the cost of its tenants; the platform reads the same per organization and
  nothing per tenant. Totals come from the hourly rollups through functions of the database that return
  sums only. The tenant can read which organization it belongs to and that the organization reads its
  totals; the organization can read that the platform reads its totals. Operational telemetry still carries
  no cost and no token count per tenant or organization." Alternatives: a view per level (a view cannot
  cross the tenant policy without owning the rows); totals pushed by the tenant (trust); reading records
  and summing in Go (the detail would leave the tenant's scope). Status `proposed`.
- **ADR 0094 — The event log and the webhook of an organization.** Decisions D-12 to D-16: sequencer
  instead of a writer lock and why (three levels of writers, audit chains); types and who names them; one
  webhook, skip and export; the secret under the organization's key, reseal, retirement, erasure.
  Alternatives: reuse `outbox_event` with a pseudo-tenant; a platform-held secret; dead letters now.
  Status `proposed`.
- **Amendments** (a History line and the changed point): ADR 0049 (level `organization`; the upper rule of
  a tenant's counter is the organization's), 0051 and 0078 (the owner of a counter is a tenant or an
  organization; nothing else in the store changes), 0071 and 0072 (the organization's webhook; the eight
  types; the attribute `organizationid`), 0088 (functions the kernel offers to modules' migrations; event
  type literals), 0090 (the organization's key seals the organization's own secrets, form `0x04`), 0082
  (nothing: note that 0023 to 0025 follow it).
- **Living documents:** `docs/requirements/README.md` (status of ORG-18 to ORG-22, ORG-24; ORG-21's "price
  lists" unchanged), glossary (ceiling, level, owner of a counter, totals), `docs/architecture` (limits,
  isolation tables, events), `docs/operations` (limits at three levels with the refusal bodies; usage
  totals and `complete_until`; the organization's webhook: verifying signatures, rotation, skipped events
  and the export; upgrade: the mirror, R-1, R-3, what `upgrade complete` converts), `docs/reference`
  (API, permissions generated, events: types and schemas, metrics M82 and the `level` label, audit actions,
  problem code `model_not_granted`, logs by message), the threat model review (new outbound channel; totals
  across tenants), the draft release notes of v0.5 (changed and removed operations, the conversion).
- **Planning:** `planning/roadmap.md` and the epic file (status of 13.3); sprint.md §13 "As built" at closing.

Done when: the documentation checks of `make check` pass; every relative link resolves; T-R147 passes.

## Part F — Verification (no commit unless something is found)

By an agent that wrote none of the parts. Each probe is made, seen to fail the named test, and removed:

1. Reserve the tenant before the organization, or drop the release on a tenant refusal → T-1551, T-1552.
2. Return `limit` and `remaining` in a refusal of level `platform` → T-1553.
3. Let `platform_usage_report` group by tenant, or return a tenant column → T-1539, T-1567.
4. Add a policy for the organization scope on `usage_record` → the harness (L-09) and T-1568.
5. Remove `organization_owns_tenant` from `organization_grant_set` or from the guard of
   `organization_limit_rule` → T-1535, T-1537, T-1560.
6. Drop the `tenant_id` conjunct of `organization_limit_rule_tenant` → T-1534.
7. Give `seq` in `organization_outbox_append` from the stream row (a lock in the writer) → T-1542 (the case
   "two writers in open transactions do not wait for each other").
8. Grant `SELECT (secret)` on the webhook to the admin role → T-1546; log the secret at creation → T-1573.
9. Let `organization_kek_retire` ignore the webhook → T-1547, T-1574.
10. Make `governance_convert` skip the completion check → T-1538, T-1565.
11. Write `'io.pandokos.organization.x.v1'` in a function of `0025_governance.sql` → T-R146.
12. Add a route under `/v1/organizations/{organization}` without a row in T-1575's table → T-1575.

Then: `make check test-upgrade generate-check secrets`; the definition of done of §10, line by line;
`git diff --stat origin/main -- .github/workflows/release*.yml test/upgrade/PREVIOUS test/fixtures/v0.4
internal/kernel/store/migrations/sql/00{01..22}_*.sql` is empty; `git diff -M --stat origin/main --
internal/modules/llmgateway/migrations/sql/` shows `0023_limit_identity.sql` renamed with no change.

## What the implementer does not do

- Change a Lua script, the key layout, the load queue's messages or the methods of `Store` and `PeriodStore`.
- Read `usage_record` for a report, or return a principal, a key or a tenant where §5.7 says totals.
- Add a configuration key, a dead-letter table, a replay, a filter by type, or a second webhook.
- Drop or rename anything of schema 20; write to `platform_limit_rule` from v0.5 code.
- Add an allowlist entry to `.gitleaks.toml`, a secret to a fixture, or an attribution of any kind.
- Decide an open point: the orchestrator brings the maintainer's answer.
