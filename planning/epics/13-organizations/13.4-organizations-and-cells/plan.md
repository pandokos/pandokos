# Sprint 13.4 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points, R-numbers its risks.
- Each part is self-contained: an agent needs sprint.md and that part only. **Each is one commit** (C7 is two:
  the document with generated code and stubs, then nothing else touches generated files). The tree builds after
  each and the commands under "Done when" pass.
- **Two pull requests** (O-1). **13.4a, cells and keys:** A1 → B (its half) → C1, C2, C3 in parallel worktrees →
  C4 → C5 → C6 → D (its half) → E (its half) → F. **13.4b, the sign-in provider:** A2 → B (its half) → C7 → C8 →
  C9 → C10 → D, E (the rest) → F (the epic's exit). If the maintainer asks for one pull request the order is A1,
  A2, B, then the same.
- Conflict hot-spots have one owner: the migrations, `migrations.sum`, sqlc output, `test/isolation` Spec,
  `ownership.yaml` → A1 and A2; `internal/kernel/store/{db,tx,cells}.go` → C1; `internal/kernel/vault/` → C2 (C8
  adds `orgsignin.go` and one call in `rewrap.go`); `internal/kernel/move/` → C3 to C6 in sequence; the permission
  registries, `admin.v1.yaml`, `adminapi.gen.go`, `docs/reference/permissions.md` → C7; `internal/cli/` and
  `cmd/pandokos/` → C6 (move), C10 (the rest; C1 owns `cellpin.go`, C2 `kek.go`).
- **Risk marks.** A second reviewer before the next part starts: **A1**, **A2** (migrations), **C2** (the key
  service), **C5** (import), **C6** (release), **C8** (the sealed secret), **C9** (sign-in).
- **Open points that block:** O-1 before anything; O-2, O-6 before A1 and C2; O-3, O-4, O-8 before C3; O-5, O-9
  before C7; O-7, O-10 before D and E. If the maintainer decides against a recommendation, stop: the part as
  written does not apply.

## Rules for the implementer

1. Work on the branch the orchestrator names. Every commit is signed off in the maintainer's name
   (`git commit -s`; the identity is the repository's git configuration, never changed) and keeps the signature
   the configuration asks for. No co-author line, no attribution line, no tool footer, no link to a session and
   no mention of an assistant or of a model in any commit message, pull request, comment or file.
2. **Tests first.** Part B writes the tests of §9; a later part makes its tests pass and does not weaken an
   assertion. If an assertion seems wrong, stop and ask. Use the exact routes, operation IDs, member names, key
   names and CLI words of §5 and of the parts.
3. **The migrations are part A's text.** A later part that needs a change asks; the owner of A changes the file,
   regenerates `migrations.sum`, re-runs its tests and says so. No other part adds a migration.
4. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/history/`,
   `test/fixtures/v0.4/`, or a migration `0001` to `0025`.
5. **No secret anywhere.** Secrets in tests are generated in the test. No committed line that gitleaks reports,
   fixtures included: no member or variable whose name contains `key`, `secret`, `token`, `auth`, `api`,
   `credential` or `password` next to a hex or base64 literal (fixtures use names such as `wrapped_dek` or
   `sealed_bytes` and compute values at run time). Never add an allowlist entry. `make secrets` prints
   `no leaks found` before every commit.
6. **Canaries.** Wherever a part handles the client secret of a provider, an organization key or a transit token,
   its tests plant a recognisable value and search logs, errors, problem bodies, audit details, metrics,
   notifications, exports and reports for it (T-1627).
7. **A changed or removed operation or command changes everywhere in the same part**: handler, CLI, SDK suites,
   documents, compose and chart scripts, tests. `grep -rn` the name before committing.
8. A module's SQL names no table of the kernel except those T-R139 allows; the kernel's Go is imported as ADR
   0088 allows.
9. Never write a version, a digest or a commit from memory: read it with the command the Makefile or the lock
   file uses (`go list -m -f '{{.Version}}' <module>`, `cat test/kind/tools.lock`, `cat test/upgrade/PREVIOUS`).
10. Repository content in English, in the style present. No obvious comments. KISS.

## Environment

Go through `GOTOOLCHAIN`; PostgreSQL from `make db-up` (`local/testdb/env`), Valkey from `make valkey-up`:
`set -a; . local/testdb/env; . local/testvalkey/env; set +a`. The previous binary: `make previous-binary`. The
key service: `make transit-up VENDOR=openbao|vault`, `make test-transit`. Identity providers: `make idp-up`,
`make test-idp`. Chart: `make chart-tools chart-lint`. Useful: `make check`, `make generate`,
`make generate-check`, `make migrations-sum`, `make test-upgrade`, `make secrets`.

---

## Part A1 — Migration 0026, harness, statements ⚠ second review (commit: `feat(store): the pin of a cell to an organization; the record of an organization's transit key`)

**Files:** `internal/kernel/store/migrations/sql/0026_organization_cells.sql` (new), `migrations.sum` (`make
migrations-sum`), `test/probe/sql/0026_probe.sql` → `0027_probe.sql` (renamed, not edited; A2 renames it again),
`internal/kernel/store/queries/` sources and generated code (`make generate`), `docs/architecture/ownership.yaml`
(`organization_transit_key`: kernel), `test/isolation` (the table: platform scope only),
`internal/kernel/store/migrations/upgrade_0026_db_test.go`.

**Statements (sqlc, kernel):** `CellOrganizationOf(tenant) :one`, `CellOrganizationHolds(organization, tenant) :one`,
`CellOutsideOrganization(organization) :one` (each `SELECT pandokos.<function>(…)`, run with `store.DB.Unscoped`);
`CreateOrganizationTransitKey(organization, name) :exec` (`ON CONFLICT (organization_id) DO NOTHING`),
`GetOrganizationTransitKey(organization) :one`, `ListOrganizationTransitKeysToDestroy(limit) :many` (join
`organization` where `state = 'deleted'` and `destroyed_at IS NULL`, order by organization),
`MarkOrganizationTransitKeyDestroyed(organization) :execrows`, `ListOrganizationTransitKeys() :many`,
`CountOrganizationKEKsByForm() :many` (the first byte of `wrapped_key` of rows not `retired`, with a count).

### `0026_organization_cells.sql` (kernel)

```sql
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
```

Notes for A1: `organization_kek_open` is executable by the admin and worker roles (0021) and the guard is not a
definer, so the insert runs it as the caller; check it with T-1614's database half. If `append_only()` refuses
`TRUNCATE` only through its `TG_OP` branch, keep the trigger as the other organization tables have it
(`organization_tenant_no_truncate`).

**Tests made to pass:** T-1583 (0026 half), T-1584 (0026 half), T-1587, the isolation matrix line of
`organization_transit_key`, `upgrade_0026_db_test.go` (a database of schema 25 with two organizations migrates; the
functions answer; a v0.4.1-shaped `cell_other_tenants` call still answers).

**Done when:** `make migrations-sum generate generate-check` clean; `go test ./internal/kernel/store/... ./test/isolation/...
./test/repo/...` pass; `make next-binary` builds (the probe's number).

---

## Part A2 — Migration 0027 ⚠ second review (commit: `feat(store): the sign-in provider of an organization and the identities of its users`)

**Files:** `internal/kernel/store/migrations/sql/0027_organization_signin.sql` (new), `migrations.sum`,
`test/probe/sql/0027_probe.sql` → `0028_probe.sql`, sqlc sources and output, `ownership.yaml` (two tables: kernel),
`test/isolation` (both in `Spec.Organization`), `upgrade_0027_db_test.go`.

**Statements (sqlc, kernel):** in an organization session: `GetOrganizationSigninProvider :one` (every column but
`client_secret`), `GetOrganizationSigninProviderSecret :one` (`issuer`, `client_secret`,
`client_secret_key_version`, `client_secret_set_at`), `UpsertOrganizationSigninProvider :one` (insert, or update of
every column; `client_secret` and its version only when given), `DeleteOrganizationSigninProvider :one`,
`ResealOrganizationSigninProvider :execrows` (guarded by `client_secret_set_at`, sets `resealed_at = now()`),
`OrganizationSigninUser :one` and `OrganizationSigninAdoptUsers :one` (the functions). In platform scope:
`CreateOidcLogin` gains `organization_id` (nullable), `TakeOidcLogin` returns it.

### `0027_organization_signin.sql` (kernel)

```sql
-- pandokos:compatible-from 20
-- 0027_organization_signin: the sign-in provider an organization registers for its people (ADR 0096). The
-- provider with its sealed client secret, the identities of the organization's federated users, the
-- organization of a sign-in transaction, and their place in the retirement of a key version and in the
-- erasure of an organization. Additive: a binary built for schema 20 keeps working (ADR 0082); such a binary
-- never sees a row of these tables, because a provider is registered only after the upgrade is complete.
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified.

-- 1. The provider (organization-scoped table, one row per organization). client_secret is sealed under the
--    organization's key version client_secret_key_version (ADR 0090, purpose signin-provider).

CREATE TABLE pandokos.organization_signin_provider (
    organization_id           uuid        NOT NULL,
    issuer                    text        NOT NULL,
    client_id                 text        NOT NULL,
    client_auth               text        NOT NULL DEFAULT 'basic',
    client_secret             bytea       NOT NULL,
    client_secret_key_version integer     NOT NULL,
    client_secret_set_at      timestamptz NOT NULL DEFAULT now(),
    resealed_at               timestamptz,
    scopes                    text[]      NOT NULL DEFAULT ARRAY['openid', 'profile', 'email']::text[],
    algorithms                text[]      NOT NULL DEFAULT ARRAY['RS256', 'ES256']::text[],
    name_claim                text        NOT NULL DEFAULT 'name',
    email_claim               text        NOT NULL DEFAULT 'email',
    groups_claim              text        NOT NULL DEFAULT 'groups',
    group_rules               text[]      NOT NULL DEFAULT '{}'::text[],
    auto_provision            boolean     NOT NULL DEFAULT false,
    display_name              text        NOT NULL DEFAULT '',
    enabled                   boolean     NOT NULL DEFAULT true,
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_signin_provider_pkey PRIMARY KEY (organization_id),
    CONSTRAINT organization_signin_provider_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_signin_provider_key_fkey FOREIGN KEY (organization_id, client_secret_key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_signin_provider_issuer_format CHECK (
        issuer ~ '^https://[^[:space:][:cntrl:]?#@]+$' AND octet_length(issuer) <= 255),
    CONSTRAINT organization_signin_provider_client_id_format CHECK (
        char_length(client_id) BETWEEN 1 AND 255 AND client_id !~ '[[:space:][:cntrl:]]'),
    CONSTRAINT organization_signin_provider_client_auth_valid CHECK (client_auth IN ('basic', 'post')),
    CONSTRAINT organization_signin_provider_secret_length CHECK (octet_length(client_secret) BETWEEN 34 AND 1100),
    CONSTRAINT organization_signin_provider_scopes_valid CHECK (
        pg_catalog.cardinality(scopes) BETWEEN 1 AND 20 AND 'openid' = ANY (scopes)
        AND octet_length(pg_catalog.array_to_string(scopes, ' ')) <= 512
        AND pg_catalog.array_to_string(scopes, '') !~ '[[:space:][:cntrl:]"\\]'),
    CONSTRAINT organization_signin_provider_algorithms_valid CHECK (
        pg_catalog.cardinality(algorithms) BETWEEN 1 AND 8
        AND algorithms <@ ARRAY['RS256', 'RS384', 'RS512', 'PS256', 'PS384', 'PS512', 'ES256', 'ES384', 'ES512', 'EdDSA']::text[]),
    CONSTRAINT organization_signin_provider_claims_format CHECK (
        name_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$' AND email_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$'
        AND groups_claim ~ '^[A-Za-z0-9_.:/-]{1,128}$'),
    CONSTRAINT organization_signin_provider_rules_valid CHECK (
        pg_catalog.cardinality(group_rules) <= 200
        AND octet_length(pg_catalog.array_to_string(group_rules, E'\n')) <= 65536
        AND pg_catalog.array_to_string(group_rules, '') !~ '[[:cntrl:]]'),
    CONSTRAINT organization_signin_provider_display_name_length CHECK (
        char_length(display_name) <= 100 AND display_name !~ '[[:cntrl:]]')
);

-- The time of the secret follows the secret. When the worker seals the same secret again under another key
-- version it says so with resealed_at, which the administration cannot write: nothing else moves then.
CREATE FUNCTION pandokos.organization_signin_provider_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := pg_catalog.now();
        NEW.updated_at := NEW.created_at;
        NEW.client_secret_set_at := NEW.created_at;
        NEW.resealed_at := NULL;
        RETURN NEW;
    END IF;
    IF NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'organization_id is immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    IF NEW.resealed_at IS DISTINCT FROM OLD.resealed_at THEN
        NEW.client_secret_set_at := OLD.client_secret_set_at;
        NEW.updated_at := OLD.updated_at;
        RETURN NEW;
    END IF;
    NEW.updated_at := pg_catalog.now();
    IF NEW.client_secret IS DISTINCT FROM OLD.client_secret THEN
        NEW.client_secret_set_at := pg_catalog.now();
    ELSE
        NEW.client_secret_set_at := OLD.client_secret_set_at;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_provider_guard() FROM PUBLIC;
CREATE TRIGGER organization_signin_provider_guard BEFORE INSERT OR UPDATE ON pandokos.organization_signin_provider
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_signin_provider_guard();

ALTER TABLE pandokos.organization_signin_provider ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_signin_provider FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_signin_provider_owner ON pandokos.organization_signin_provider
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_signin_provider
    FOR ALL TO pandokos_admin, pandokos_worker
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

-- The administration redeems the code and so reads the sealed secret; the worker seals it again.
GRANT SELECT ON pandokos.organization_signin_provider TO pandokos_admin, pandokos_worker;
GRANT INSERT (organization_id, issuer, client_id, client_auth, client_secret, client_secret_key_version, scopes,
              algorithms, name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled)
    ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT UPDATE (issuer, client_id, client_auth, client_secret, client_secret_key_version, scopes, algorithms,
              name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled)
    ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT DELETE ON pandokos.organization_signin_provider TO pandokos_admin;
GRANT UPDATE (client_secret, client_secret_key_version, resealed_at) ON pandokos.organization_signin_provider TO pandokos_worker;

-- 2. The identities of the organization's federated users (organization-scoped table). The pair of issuer
--    and subject is unique within the organization: the same person in two organizations is two users.

CREATE TABLE pandokos.organization_user_identity (
    organization_id uuid        NOT NULL,
    user_id         uuid        NOT NULL,
    issuer          text        NOT NULL,
    subject         text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_user_identity_pkey PRIMARY KEY (user_id),
    CONSTRAINT organization_user_identity_user_fkey FOREIGN KEY (organization_id, user_id)
        REFERENCES pandokos.organization_user (organization_id, user_id) ON DELETE CASCADE,
    CONSTRAINT organization_user_identity_subject_key UNIQUE (organization_id, issuer, subject),
    CONSTRAINT organization_user_identity_issuer_format CHECK (
        issuer ~ '^https://[^[:space:][:cntrl:]?#@]+$' AND octet_length(issuer) <= 255),
    CONSTRAINT organization_user_identity_subject_format CHECK (
        char_length(subject) BETWEEN 1 AND 255 AND subject !~ '[[:cntrl:]]')
);

ALTER TABLE pandokos.organization_user_identity ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_user_identity FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_user_identity_owner ON pandokos.organization_user_identity
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_user_identity
    FOR SELECT TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
GRANT SELECT ON pandokos.organization_user_identity TO pandokos_admin;

-- 3. A sign-in transaction started for an organization names it; NULL is the platform's provider, the only
--    kind a binary of v0.4 writes. The column has no foreign key (rule L-24 refuses one in a rolling migration):
--    a transaction lives an hour at most and the erasure of the organization removes what names it.
ALTER TABLE pandokos.oidc_login ADD COLUMN organization_id uuid;
GRANT INSERT (organization_id) ON pandokos.oidc_login TO pandokos_admin;

-- The functions below move an identity of the platform's provider; user_identity has no such policy for the owner.
CREATE POLICY user_identity_signin ON pandokos.user_identity FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
-- The adoption writes its action in the platform's log, as the owner, inside its function.
CREATE POLICY platform_audit_event_signin_insert ON pandokos.platform_audit_event
    FOR INSERT TO pandokos_owner
    WITH CHECK (action = 'identity.federated_adopt');

-- 4. The user of a sign-in, in the session of the organization. It finds the identity, or makes the user when
--    p_provision says so (the caller decided that the rules give a role); it follows the display attributes;
--    with p_reconcile the organization roles become p_roles. One row, or none for an unknown identity that is
--    not provisioned. A user that is not active is returned unchanged. Audit rows are the caller's.
CREATE FUNCTION pandokos.organization_signin_user(p_issuer text, p_subject text, p_display_name text, p_email text,
                                                  p_roles text[], p_provision boolean, p_reconcile boolean)
    RETURNS TABLE (o_user_id uuid, o_state text, o_created boolean, o_previous_roles text[])
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.current_organization_id();
    v_user     uuid;
    v_state    text;
    v_roles    text[];
BEGIN
    IF NOT pandokos.organization_scope() OR v_org IS NULL THEN
        RAISE EXCEPTION 'organization_signin_user needs an organization session' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM 1 FROM pandokos.organization o WHERE o.id = v_org AND o.state = 'active' FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the organization is not active' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_active';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pandokos.organization_signin_provider p
                    WHERE p.organization_id = v_org AND p.enabled AND p.issuer = p_issuer) THEN
        RAISE EXCEPTION 'the organization has no enabled provider of this issuer'
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'organization_signin_provider_enabled';
    END IF;
    IF COALESCE(p_provision, false) THEN
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.signin_user:' || v_org::text || p_issuer || p_subject, 0));
    END IF;
    SELECT i.user_id, u.state, ou.roles INTO v_user, v_state, v_roles
      FROM pandokos.organization_user_identity i
      JOIN pandokos.organization_user ou ON ou.organization_id = i.organization_id AND ou.user_id = i.user_id
      JOIN pandokos.app_user u ON u.id = i.user_id
     WHERE i.organization_id = v_org AND i.issuer = p_issuer AND i.subject = p_subject
       FOR UPDATE OF ou;
    IF NOT FOUND THEN
        IF NOT COALESCE(p_provision, false) THEN
            PERFORM pandokos.definer_settings_restore(v_settings);
            RETURN;
        END IF;
        INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name, email)
        VALUES ('oidc', NULL, COALESCE(p_display_name, ''), COALESCE(p_email, '')) RETURNING id INTO v_user;
        INSERT INTO pandokos.organization_user (organization_id, user_id, roles) VALUES (v_org, v_user, COALESCE(p_roles, '{}'));
        INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject)
        VALUES (v_org, v_user, p_issuer, p_subject);
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN QUERY SELECT v_user, 'active'::text, true, '{}'::text[];
        RETURN;
    END IF;
    IF v_state = 'active' THEN
        UPDATE pandokos.app_user u SET display_name = COALESCE(p_display_name, u.display_name), email = COALESCE(p_email, u.email)
         WHERE u.id = v_user
           AND (u.display_name IS DISTINCT FROM COALESCE(p_display_name, u.display_name)
                OR u.email IS DISTINCT FROM COALESCE(p_email, u.email));
        IF COALESCE(p_reconcile, false) AND NOT (v_roles @> COALESCE(p_roles, '{}') AND v_roles <@ COALESCE(p_roles, '{}')) THEN
            UPDATE pandokos.organization_user ou SET roles = COALESCE(p_roles, '{}')
             WHERE ou.organization_id = v_org AND ou.user_id = v_user;
        END IF;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN QUERY SELECT v_user, v_state, false, v_roles;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_user(text, text, text, text, text[], boolean, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_signin_user(text, text, text, text, text[], boolean, boolean) TO pandokos_admin;

-- 5. Federated users of the platform's provider that are, in fact, people of one organization (the legacy
--    reason platform_provider of migration 0022). When the organization's provider has the issuer of their
--    identity, a user that holds no platform role and whose memberships are all in tenants of the organization
--    becomes its user: same app_user, same memberships, the identity moved, the sessions ended. In the
--    organization's session, or in platform scope with p_organization. Returns how many.
CREATE FUNCTION pandokos.organization_signin_adopt_users(p_organization uuid) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(p_organization);
    v_issuer   text;
    r          record;
    n          integer := 0;
BEGIN
    SELECT p.issuer INTO v_issuer FROM pandokos.organization_signin_provider p
      JOIN pandokos.organization o ON o.id = p.organization_id
     WHERE p.organization_id = v_org AND p.enabled AND o.state = 'active';
    IF NOT FOUND OR NOT pandokos.upgrade_is_complete() THEN
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN 0;
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.identity_convert', 0));
    FOR r IN
        SELECT u.id, i.subject FROM pandokos.app_user u
          JOIN pandokos.user_identity i ON i.user_id = u.id
         WHERE u.tenant_id IS NULL AND u.sign_in = 'oidc' AND i.issuer = v_issuer
           AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = u.id)
           AND NOT EXISTS (SELECT 1 FROM pandokos.platform_role_assignment a WHERE a.user_id = u.id)
           AND EXISTS (SELECT 1 FROM pandokos.membership_directory d WHERE d.user_id = u.id)
           AND NOT EXISTS (SELECT 1 FROM pandokos.membership_directory d
                            WHERE d.user_id = u.id
                              AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                               WHERE l.tenant_id = d.tenant_id AND l.organization_id = v_org))
           AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user_identity x
                            WHERE x.organization_id = v_org AND x.issuer = i.issuer AND x.subject = i.subject)
         ORDER BY u.id FOR UPDATE OF u
    LOOP
        INSERT INTO pandokos.organization_user (organization_id, user_id, roles) VALUES (v_org, r.id, '{}');
        INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject)
        VALUES (v_org, r.id, v_issuer, r.subject);
        DELETE FROM pandokos.user_identity i WHERE i.user_id = r.id;
        DELETE FROM pandokos.user_session s WHERE s.user_id = r.id;
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES (v_org, 'platform', 'upgrade', 'identity.federated_adopt', 'user', r.id::text, 'success', '{}'::jsonb);
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
        VALUES ('platform', 'upgrade', 'identity.federated_adopt', 'user', r.id::text, 'success',
                pg_catalog.jsonb_build_object('organization_id', v_org));
        n := n + 1;
    END LOOP;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_signin_adopt_users(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_signin_adopt_users(uuid) TO pandokos_admin, pandokos_worker;

-- 6. The listing of an organization's users says how each signs in. The body of migration 0022 with one column.
DROP FUNCTION pandokos.organization_users(uuid, uuid, integer);
CREATE FUNCTION pandokos.organization_users(p_user uuid, p_after uuid, p_limit integer)
    RETURNS TABLE (id uuid, display_name text, email text, state text, state_changed_at timestamptz, roles text[],
                   username text, must_change boolean, password_expires_at timestamptz, split boolean,
                   created_at timestamptz, updated_at timestamptz, sign_in text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
BEGIN
    RETURN QUERY
    SELECT u.id, u.display_name, u.email, u.state, u.state_changed_at, ou.roles, a.username, a.must_change,
           a.password_expires_at, ou.split_from IS NOT NULL, u.created_at, GREATEST(u.updated_at, ou.updated_at), u.sign_in
      FROM pandokos.organization_user ou
      JOIN pandokos.app_user u ON u.id = ou.user_id
      LEFT JOIN pandokos.organization_local_account a ON a.user_id = ou.user_id
     WHERE ou.organization_id = v_org AND (p_user IS NULL OR u.id = p_user) AND (p_after IS NULL OR u.id > p_after)
     ORDER BY u.id LIMIT LEAST(GREATEST(COALESCE(p_limit, 50), 1), 200);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_users(uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_users(uuid, uuid, integer) TO pandokos_admin;
```

**7. Three replaced bodies** (`CREATE OR REPLACE`, verbatim copies of the text of
`0023_organization_events.sql` with the insertions written out here; they end the file):

- `pandokos.organization_kek_retire(uuid)`: after the `IF EXISTS (… organization_event_webhook …) THEN CONTINUE;
  END IF;` block, insert

  ```sql
        IF EXISTS (SELECT 1 FROM pandokos.organization_signin_provider p
                    WHERE p.organization_id = p_organization AND p.client_secret_key_version = r.version) THEN
            CONTINUE;
        END IF;
  ```

- `pandokos.identity_legacy()`: body of `0022_identity.sql`, with `AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou
  WHERE ou.user_id = au.id)` added to the count of the `federated_users` row: a federated user that is a user of an
  organization is no longer legacy (it ends the file).

- `pandokos.organization_erase(uuid)`: after `DELETE FROM pandokos.organization_event_webhook WHERE
  organization_id = p_organization;` insert
  `DELETE FROM pandokos.organization_signin_provider WHERE organization_id = p_organization;` and
  `DELETE FROM pandokos.oidc_login WHERE organization_id = p_organization;`; before `DELETE FROM
  pandokos.organization_local_account …` insert
  `DELETE FROM pandokos.organization_user_identity WHERE organization_id = p_organization;`. The owner deletes
  from `oidc_login`: add `CREATE POLICY oidc_login_signin ON pandokos.oidc_login FOR ALL TO pandokos_owner USING
  (true) WITH CHECK (true);` before the function.

Notes for A2. (1) Check in the schema that nothing ties `app_user.sign_in = 'oidc'` to a row of `user_identity`
(0013 has only the foreign key from `user_identity`); if something does, stop and ask. (2) `organization_users`
is dropped and created again because its result gains a column: L-24 allows it for a function created above the
declared version (13.2 "As built"); the sqlc statement and its callers change with it in this part. (3) The
header of each replaced body says which migration's body it copies, as 0023 does.

**Tests made to pass:** T-1583 and T-1584 (0027 halves), T-1619 to T-1623, the isolation matrix for the two
tables, `upgrade_0027_db_test.go`.

**Done when:** as A1, plus `go test ./internal/kernel/admin/... -run 'OrganizationUsers'` (the listing still
answers).

---

## Part B — Tests first (commits: `test: sprint 13.4 tests of cells and keys`, `test: sprint 13.4 tests of the sign-in provider`)

Write every test of §9 against the contracts of §5 and of the parts below, failing or skipped by build tag
`sprint134` until its part removes the tag from it. Helpers of §7 are written here.

**Facts to establish first (R-6), against the double and both real services, and to record in the conformance
suite before C2 starts** (`test/transit`): the request and capability that create a named key with a type; whether
`deletion_allowed` must be set through `keys/<name>/config` before a delete; the status of deleting a missing key;
that a policy path with a trailing `*` after a prefix bounds every request the provider sends; that `encrypt` with
`update` only does not create a key. Extend `transittest` to behave as the real services do. A difference between
the two services stops the part: report it.

**Files:** tests named by the T-numbers next to the code they test (`internal/kernel/…`, `internal/modules/llmgateway/gwmove`,
`cmd/pandokos`, `internal/cli`, `test/cells`, `test/upgrade`, `test/idp`, `test/transit`, `test/chart`, `test/repo`),
`test/dbtest`, `test/isolation`, `internal/kernel/vault/transittest`.

**Done when:** `go vet ./...` and `go build ./...` pass with and without the tag; `go test -tags sprint134 ./...`
fails only in tests of parts not yet written; `make secrets` clean.

---

## Part C1 — The pin (commit: `feat(cells): a cell is pinned to an organization; the pin of a tenant is deprecated`)

**Files:** `internal/kernel/tenant/pin.go`, `internal/config/tenancy.go` (and `config.go` for the member),
`internal/kernel/store/{db.go,tx.go,cells.go}`, `internal/kernel/authn/authn.go` and the callers of `allows`,
`internal/kernel/admin/{admin.go,kit.go,organizations.go}`, `cmd/pandokos/{cellpin.go,serve.go,configcheck.go}` and
every `store.Open(… Pin: cfg.Pin() …)`, `docs/reference` configuration table (generated or by hand, as 13.2 found it).

**Contracts.**

```go
// package tenant
type PinKind int
const ( PinNone PinKind = iota; PinOrganization; PinTenant )
func PinTo(id ID) Pin                                  // unchanged: the pin of v0.4
func PinToOrganization(id organization.ID) Pin
func (p Pin) Kind() PinKind
func (p Pin) Organization() organization.ID            // zero unless PinOrganization
func (p Pin) Pinned() bool                             // unchanged
func (p Pin) ID() ID                                   // the tenant of PinTenant, else zero
func (p Pin) Allows(id ID) bool                        // PinNone: true; PinTenant: as today; PinOrganization: false (fails closed) — callers ask the store
func (p Pin) AllowsOrganization(id organization.ID) (allowed, decided bool) // decided is false for PinTenant (the store resolves it, as today)

// package config
func (c *Config) Pin() tenant.Pin                      // from the two keys, unresolved

// package store
func (db *DB) ResolvePin(ctx context.Context) error                                        // once, before the pool is used: PinTenant → PinOrganization when cell_organization_of answers
func (db *DB) Pin() tenant.Pin                                                             // the resolved pin
func (db *DB) PinAllowsTenant(ctx context.Context, id tenant.ID) (bool, error)             // the one check of every guard
func (db *DB) CellOutside(ctx context.Context) (int64, error)                               // replaces CellOtherTenants; by kind
```

- `validateTenancy`: `tenancy.pinned_organization` is the canonical text of a non-zero organization ID; both keys
  set → a `Problem` on `tenancy.pinned_tenant` ("set tenancy.pinned_organization only"). `Config.Warnings()` (or
  the place where `config check` collects warnings today) gains the deprecation line.
- `store.DB` keeps `allowed sync.Map` (tenant ID → struct{}) for `PinOrganization`. `checkPin(id)` becomes
  `checkPin(ctx, id)`: hit → nil; miss → one `Unscoped` statement `CellOrganizationHolds`; true → store and nil;
  false → count the refusal, `ErrTenantNotPinned`; an error → the error wrapped, no refusal counted. The
  transaction-level `tx.pinCheck` gets the same through the `DB` it was made by. `WithOrganization` decides by
  `AllowsOrganization` and falls back to `checkPinnedOrganization` only when not decided.
- `authn`: `a.allows(id)` calls `db.PinAllowsTenant`; an organization key or token of another organization is
  refused by `AllowsOrganization` (or by the store's fallback) with the same `Failure`. `admin.pinnedAway` asks the
  same for `params["tenant"]` and `params["organization"]`. `createOrganization` answers `cell_pinned` for any
  pinned kind; `createOrganizationTenant` no longer does when the organization is allowed.
- `cmd/pandokos`: every command that opens the store calls `db.ResolvePin` before anything else uses the pool (a
  failure ends the command), and the authenticators and the administration server take `db.Pin()`, not
  `cfg.Pin()`. `ResolvePin` is not safe once the pool serves; nothing calls it later. The move resolves
  `move.Target.Pin` the same way on its own connection. `cellPin`
  writes the deprecation line once at start with the organization when resolved, or `pinned tenant has no
  organization in this database` when not; `count` uses `CellOutside`; the error text of readiness becomes "the
  database holds tenants or organizations outside the pin". `printTier` prints `tier: silo (cell NAME,
  organization ID)` or `(…, tenant ID, deprecated)`.

**Tests made to pass:** T-1585, T-1586, T-1588 to T-1592; the changed tests of T-1459 and of 8.3.

**Done when:** `go test ./internal/config/... ./internal/kernel/tenant/... ./internal/kernel/store/... ./internal/kernel/authn/...
./internal/kernel/admin/... ./cmd/pandokos/... -run 'Pin|Cell|Tenancy'` pass; `grep -rn 'CellOtherTenants' --include=*.go .`
finds only generated code kept for v0.4's statement test and nothing that calls it.

---

## Part C2 — A transit key per organization ⚠ second review (commit: `feat(vault): a key of its own in the key service for each organization`)

**Files:** `internal/kernel/vault/transit_orgkeys.go` (new), `transit.go`, `transit_client.go`, `orgkey.go`,
`keyring.go`, `rewrap.go`, `providers.go`, `check.go`, `internal/config/transit.go`, `cmd/pandokos/{kek.go,vaultstart.go,serve_worker.go}`,
`internal/telemetry` (M83, the four operation names), `deploy/transit/pandokos-organization-keys-policy.hcl`,
`deploy/transit/pandokos-organization-keys-gateway-policy.hcl`, `deploy/helm/pandokos` (pass-through of the two
keys through `config`; nothing else), `docs/reference` configuration and metrics tables.

**Configuration.** `vault.kek.transit.organization_keys.enabled` (boolean, `false`),
`vault.kek.transit.organization_keys.prefix` (name, `pandokos-org-`, `^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`). Problems:
enabled without `vault.kek.provider: transit`; a prefix that equals `vault.kek.transit.key_name` or of which the
key name is a continuation.

**Contracts.**

```go
// package vault
const formatOrganizationTransit byte = 0x05

// OrganizationKeyService is what the transit provider offers for keys named after organizations.
type OrganizationKeyService interface {
    KeyName(org organization.ID) string                       // prefix + canonical ID
    EnsureKey(ctx context.Context, name string) (created bool, err error)
    WrapWith(ctx context.Context, name string, plaintext, aad []byte) (wrapped []byte, err error)   // 0x05 ‖ version ‖ payload
    UnwrapWith(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error)
    DestroyKey(ctx context.Context, name string) error        // a missing key is success
}
func (p *TransitProvider) OrganizationKeys() OrganizationKeyService   // nil when not enabled

type KeyringOptions struct { /* existing */ OrganizationKeys OrganizationKeyService }
func (k *Keyring) organizationKeyForm() byte                          // 0x05 when a service is set, else the installation's
func (k *Keyring) DestroyOrganizationTransitKeys(ctx context.Context, limit int) (destroyed int, err error) // worker
func CheckOrganizationKeys(ctx context.Context, s OrganizationKeyService) error                           // kek check
```

- **Requests** go through the provider's existing `do`/`exchange` (deadline, gate, classes, slots, no body kept)
  with operations `key_create`, `organization_encrypt`, `organization_decrypt`, `key_destroy`. `EnsureKey` creates
  with type `aes256-gcm96`, then describes and applies `checkKey` (ADR 0073 point 3 and its amendment); an existing
  key that fails the requirements is an error, never replaced. Paths are built with `escapePath`.
- **Wrapping an organization key** (`CreateOrganizationKey`, `RewrapOrganizationKey`): with a service set,
  `EnsureKey` (first time: insert `organization_transit_key`, audit `organization_kek.transit_create` in the platform
  log, in the caller's transaction; the key is created in the service before the row is committed, and a row that
  fails to commit leaves a key the next call finds), then `WrapWith`; `kek_version` is the installation's active
  version as today. **Opening** (`organizationKey`): the first byte of `wrapped_key` chooses `UnwrapWith` (name from
  `KeyName(row.org)`) or the installation provider; a row of form `0x05` with no service configured is
  `ErrKeyVersionUnknown` with the step `unwrap`.
- **Stale** for the rewrap pass: `kek_version` not the active one (as today) **or** the first byte not
  `organizationKeyForm()`. `Rewrapper.organizations` selects both; `organization_kek_stale` of 0021 keeps its
  meaning and the form is checked in Go on the rows the pass already reads.
- **Destroy.** `serve_worker` calls `DestroyOrganizationTransitKeys(ctx, 50)` in the organization job's pass, after
  erasures: for each row of `ListOrganizationTransitKeysToDestroy`, `DestroyKey`, then
  `MarkOrganizationTransitKeyDestroyed` and the platform audit row `organization_kek.transit_destroy` in one
  transaction. A failure logs `organization transit key not destroyed` (no name) and is retried next pass.
- **M83** `pandokos_vault_organization_keys_pending` from `CountOrganizationKEKsByForm`, published by the pass.
- **`pandokos kek check --organization-keys`**: `CheckOrganizationKeys` ensures `<prefix>check-<16 random hex>`,
  wraps a random value, unwraps it, unwraps with other associated data and requires `ErrUnwrap`, destroys the key,
  and prints one line per step. `pandokos kek list --organization ORG` adds the key's name and state
  (`in use`, `unused`, `destroyed`).
- **Policy files** (the mount `transit` and the default prefix, as `pandokos-policy.hcl` does for its names):

  ```hcl
  # pandokos-organization-keys-policy.hcl — administration and worker, next to pandokos-policy.hcl
  path "transit/keys/pandokos-org-*"        { capabilities = ["create", "update", "read", "delete"] }
  path "transit/keys/pandokos-org-*/config" { capabilities = ["update"] }
  path "transit/encrypt/pandokos-org-*"     { capabilities = ["update"] }
  path "transit/decrypt/pandokos-org-*"     { capabilities = ["update"] }
  ```

  ```hcl
  # pandokos-organization-keys-gateway-policy.hcl — the gateway, next to pandokos-policy.hcl
  path "transit/decrypt/pandokos-org-*"     { capabilities = ["update"] }
  ```

  If part B's facts show another capability is needed, the file follows the fact and T-1613 states it.

**Tests made to pass:** T-1611 to T-1618 (T-1616's database-copy half with `test/drill` helpers).

**Done when:** `go test ./internal/kernel/vault/... ./internal/config/... ./cmd/pandokos/... -run 'Transit|Organization|Kek'`
pass; `make transit-up VENDOR=openbao && make test-transit && make transit-down`, then the same with
`VENDOR=vault`; with the setting off, `go test ./internal/kernel/vault/...` shows no request of the four new
operations (the double's counter).

---

## Part C3 — The move: the package, the inventory, the export (commit: `refactor(move): the unit of a move is an organization; export`)

**Files:** `git mv internal/kernel/tenantmove internal/kernel/move` (package `move`; imports updated everywhere),
`inventory.go`, `bundle.go`, `options.go`, `export.go`, `conn.go`, `internal/modules/llmgateway/gwmove/{tables.go,part.go}`,
`internal/kernel/module` (the `Part` type's place, if it is re-exported there), `test/repo` (T-R151).

**Contracts.**

```go
const ( ManifestFormat = "pandokos-organization-move"; ManifestVersion = 1 )

type Manifest struct {
    Format           string            `json:"format"`
    Version          int               `json:"version"`
    OrganizationID   string            `json:"organization_id"`
    OrganizationName string            `json:"organization_name"`
    CreatedAt        time.Time         `json:"created_at"`
    Source           Source            `json:"source"`
    Organization     OrganizationFiles `json:"organization"`
    Tenants          []TenantFiles     `json:"tenants"`       // ordered by tenant ID
    Keys             Keys              `json:"keys"`
}
type OrganizationFiles struct { Files []File `json:"files"`; AuditHead AuditHead `json:"audit_head"`; EventHead int64 `json:"event_head"` }
type TenantFiles struct { TenantID, TenantName, State string; Files []File; AuditHead AuditHead; Usage UsageRange } // JSON names in snake case
type Keys struct {
    Provider         string        `json:"provider"`            // local | transit
    OrganizationKeys string        `json:"organization_keys"`   // installation | transit
    KEKVersions      []string      `json:"kek_versions"`
    KeyVersions      []int32       `json:"organization_key_versions"`
    RewrappedAt      *time.Time    `json:"rewrapped_at,omitempty"`
    RewrappedFor     *RewrappedFor `json:"rewrapped_for,omitempty"`
    SourceSHA256     string        `json:"source_sha256,omitempty"`
}

type Part struct { /* existing members, per tenant */
    OrganizationTables []Table            // the owner's organization tables, keyed by ByOrganization
    OrganizationDependencies []Table      // platform rows the organization's rows point at
}
const ByOrganization   = "organization_id = (SELECT pandokos.current_organization_id())"
const ByOrganizationID = "id = (SELECT pandokos.current_organization_id())"
func OrganizationInventory(parts []Part) []Table
func Export(ctx context.Context, o ExportOptions) (*ExportReport, error)   // ExportOptions.Organization organization.ID
```

- File paths accepted by the manifest: `^organization/tables/[a-z_]+\.copy$` and
  `^tenants/[0-9a-f-]{36}/tables/[a-z_]+\.copy$`. A manifest whose format is `pandokos-tenant-move` is refused with
  "a bundle of tenant-move: move the organization with organization-move".
- **Kernel organization tables** (§5.2), every statement a constant: `Export` = `COPY (SELECT * FROM pandokos.<t>
  WHERE <filter> ORDER BY <key>) TO STDOUT`, `Import`, `Delete`, `Count` as the tenant tables have them. Filters:
  `ByOrganizationID` for `organization`; `ByOrganization` for the others; `app_user`, of the organization's users
  only (`id IN (SELECT ou.user_id FROM pandokos.organization_user ou WHERE ou.` + ByOrganization + `)`);
  `organization_local_account` and `organization_user_identity` by their `organization_id`; `identity_mapping` by
  `organization_id` (organization and tenant rows alike). Orders 600 to 790, above the tenant tables; with triggers
  off the order is for readers, the comparison is the proof.
- **Tenant inventory.** `tenant_deletion` and `tenant_closed` become `ClassRecord` with export, import, delete and
  count statements. `trusted_issuer` and `subject_mapping` export plainly (`SELECT *` by tenant); the constants
  `sqlExportTrustedIssuers`, `sqlExportSubjectMappings`, `sqlOrganizationKEKs`, `sqlDeleteOrganizationLink`,
  `sqlDeleteMirroredIssuers`, `organizationKEKTable` and `ManifestVersionOrganizations` are deleted with their
  uses. The tenant's own `app_user` filter is unchanged (users managed by the tenant).
- **Gateway part.** `OrganizationTables`: `model_organization_grant`, `platform_organization_limit` (rows with the
  organization's ID only), `organization_limit_setting`, `organization_limit_rule`. `OrganizationDependencies`:
  `provider`, `provider_endpoint`, `model`, as the union over the organization's grants and every row of its
  tenants that names one (constants keyed by `ByOrganization` through `organization_tenant_links` or a join on
  `organization_tenant`; a module's Go statements of the move run as the transfer user and may name those tables
  as the part does today). `released`, `Keep` for grants, `grantDropped` and `exportWarnings` are deleted.
- **Export.** One `REPEATABLE READ READ ONLY` transaction: preflight (§5.2 preconditions, all reasons); the
  organization's files with `app.organization_id` set; then, for each tenant of `organization_tenant` ordered by
  ID, `app.tenant_id` set and the tenant inventory copied into its directory; manifests of parts; `Keys` from
  `organization_kek` and `kek_version`. Written as `DIR.partial`, renamed. Platform audit
  `organization.export_for_move` (detail: manifest digest, tenant count, cell name) in its own transaction after.
  `settle`/`setTenant` gain `setOrganization`.

**Tests made to pass:** T-1593 to T-1596, T-1610, T-R151; the moved suite's export tests.

**Done when:** `go build ./... && go test ./internal/kernel/move/... ./internal/modules/llmgateway/gwmove/... ./test/repo/...
-run 'Inventory|Manifest|Export|Imports|Ownership'` pass; `grep -rn 'kernel/tenantmove' --include=*.go .` is empty.

---

## Part C4 — The move: rewrap (commit: `feat(move): the organization's keys cross two cells`)

**Files:** `internal/kernel/move/rewrap.go`, `internal/kernel/vault/move.go` (the offline helpers:
`ArchivedOrganizationKey` and what opens and wraps it), `conn.go` (the columns read by position:
`organization_kek`, `tenant_data_key`).

- `Rewrap(ctx, RewrapOptions)` reads `organization/tables/organization_kek.copy`. For each row not `retired`:
  open with the source (`0x05` → the source's `OrganizationKeyService`; else the source's installation provider by
  `kek_version`), wrap with the destination's **installation** provider (`Wrap` with `OrganizationKeyAAD`), write
  the row with the destination's active version. Then rewrite `kek_version` of every row of each tenant's
  `tenant_data_key.copy` to that version. A data key not in form `0x03` is an error (the export refuses it; the
  bundle is not trusted).
- **Check in memory, before anything is written:** every organization key version opens again with the
  destination; every data key of every tenant opens with its organization key version; each part's `CheckSecrets`
  runs per tenant as today; the organization's secrets (`organization_event_webhook.secret`, its previous secret,
  `organization_signin_provider.client_secret`) open under their versions. Report: key versions, data keys and
  secrets checked. No plaintext leaves the function; buffers are cleared.
- Files are rewritten through a temporary file and renamed; digests and the manifest are updated last;
  `Keys.SourceSHA256` keeps the exported digest; a second run for the same destination changes nothing
  (`Changed: false`).

**Tests made to pass:** T-1597, T-1598.

**Done when:** `go test ./internal/kernel/move/... ./internal/kernel/vault/... -run 'Rewrap|Move'` pass, with
`make transit-up` for T-1598.

---

## Part C5 — The move: import and verify ⚠ second review (commit: `feat(move): import and verification of an organization`)

**Files:** `internal/kernel/move/{import.go,verify.go}`, `gwmove/part.go` (preflight and checks of its
organization tables).

- **Preflight** (§5.3, all reasons at once; nothing written): the existing checks per tenant, plus: the pin
  (`Target.Pin`: `PinOrganization` must be the bundle's organization; `PinTenant` must be one of its tenants;
  `PinNone` allows); `upgrade_completed` at the destination; `Keys.RewrappedFor` names this cell's active version;
  clashes of the organization (ID, name) with rows in any state, of tenants (ID, name among tenants not `deleted`),
  of issuers (`issuer_directory` pairs), of organization key identifiers and service account identifiers, of users
  (ID); the keys open (`ImportOptions.Provider`, as C4's check, with one data key per tenant).
- **The transaction**: `session_replication_role = replica` for itself; organization files; each tenant's files in
  inventory order (`BeforeImport` of parts per tenant for the usage partitions, before the transaction, as today);
  missing dependencies; the rebuilt directories for every tenant and `issuer_directory` for the organization's
  issuers; `AfterImport` of parts; the audit rows (`organization.move_in` in the organization's chain,
  `tenant.move_in` in each tenant's, `organization.move_in` in the platform's; details: manifest digest, source
  digest, source cell, tenant count); the comparison: export again inside the transaction with the same
  statements and compare each file's digest with the manifest, masking nothing but what the parts mask today and
  the three state tables' moving columns. Commit, then the receipt.
- The adoption of a tenant at import and the `Keep` filter of users that are organization users are removed:
  memberships of the organization's users arrive with their users; memberships of platform users are dropped and
  reported, as today.
- **Verify**: `compareBundle` over the organization's and every tenant's files; the lost receipt is written again
  only when the platform's log holds `organization.move_in` of this manifest.

**Tests made to pass:** T-1599 to T-1604, T-1609.

**Done when:** `go test ./internal/kernel/move/... -run 'Import|Verify'` pass under `-race`; the hook test
(T-1601) covers every table of both inventories.

---

## Part C6 — The move: release, the command, the removal of `tenant-move` ⚠ second review (commit: `feat(cli): organization-move; tenant-move is removed`)

**Files:** `internal/kernel/move/release.go`, `cmd/pandokos/tenantmove.go` → `organizationmove.go` (and its tests),
`cmd/pandokos/main.go`, `test/cells/{move.go,pair.go,pair_test.go,silo_test.go}`, `deploy/compose` scripts that
call the command, `test/repo/move_test.go`.

- **Release**: preflight (receipt present and for this manifest; the organization exists, is `suspended`, its name
  equals `--confirm`; the digests of every record file equal a fresh export of the records; platform events as
  the flag says). One transaction with triggers off: save the tail of every chain (the organization's and each
  tenant's) to `DIR/tail`; delete each tenant's rows in reverse inventory order, the parts' `Released` tables,
  `oidc_login` and `idempotency_key` rows of the organization, then the organization's rows in reverse order;
  `zeroCount` over every table of both inventories for the organization and each tenant; the platform row
  `organization.move_out`. After the commit, with `--destroy-transit-key` and a source that gives organizations
  transit keys: `DestroyKey(KeyName(org))`; the report carries `transit_key: {name, destroyed}` in either case
  (the row of `organization_transit_key` went with the organization).
- **Command**: subcommands and flags of §5.4; `--organization` takes an ID; the report in text and JSON.
  `pandokos tenant-move` (any arguments) prints `tenant-move was replaced by organization-move: a tenant moves
  with its organization` on standard error and exits 2.
- **`test/cells`**: the pair moves an organization of two tenants into a cell started with
  `tenancy.pinned_organization`; T-1644 and T-1608.

**Tests made to pass:** T-1605 to T-1608, T-1644, T-R149 (command half).

**Done when:** `go test ./internal/kernel/move/... ./cmd/pandokos/... ./test/cells/... ./test/repo/... -run
'Release|Move|Silo|Pair'` pass; `grep -rn '"tenant-move"' --include=*.go cmd internal` finds the pointer only.

---

## Part C7 — Sign-in: permissions, the document, generated code, stubs (commits: `feat(authz): permissions of the sign-in provider of an organization`, `feat(adminapi): the sign-in provider of an organization in the document`)

**Files:** `internal/kernel/authz/{authz.go,roles.go}` and its golden files, `api/openapi/admin.v1.yaml`,
`internal/kernel/adminapi/adminapi.gen.go` and the export schema (`make generate`), `docs/reference/permissions.md`
(generated), `internal/kernel/admin/organization_signin_provider.go` (handlers that answer `500` until C8).

**Permissions** (scope `organization`): `organization_signin_provider:read` (roles `organization-admin`,
`organization-auditor`), `organization_signin_provider:write` (`organization-admin`).

**OpenAPI** (the shapes; responses reuse the shared ones as `event-webhook` does):

```yaml
  /v1/organizations/{organization}/signin-provider:
    parameters:
      - {$ref: '#/components/parameters/Organization'}
    get:
      operationId: getOrganizationSigninProvider
      tags: [organization-users]
      summary: Read the sign-in provider of the organization
      x-pandokos-permission: organization_signin_provider:read
      responses: {"200": {$ref: '#/components/responses/OrganizationSigninProvider'}, "401": …, "403": …, "404": …, "500": …, "503": …}
    put:
      operationId: putOrganizationSigninProvider
      tags: [organization-users]
      summary: Register or replace the sign-in provider of the organization
      description: >-
        client_secret is required when the provider is created and optional afterwards; it is never returned.
      x-pandokos-permission: organization_signin_provider:write
      requestBody: {required: true, content: {application/json: {schema: {$ref: '#/components/schemas/OrganizationSigninProviderPut'}}}}
      responses: {"200": {$ref: '#/components/responses/OrganizationSigninProvider'}, "400": …, "401": …, "403": …, "404": …, "409": …, "413": …, "415": …, "500": …, "503": …}
    delete:
      operationId: deleteOrganizationSigninProvider
      tags: [organization-users]
      summary: Delete the sign-in provider of the organization
      description: >-
        The response is the provider as it was. Federated users stay and cannot sign in until a provider of the same issuer exists.
      x-pandokos-permission: organization_signin_provider:write
      responses: {"200": {$ref: '#/components/responses/OrganizationSigninProvider'}, "401": …, "403": …, "404": …, "500": …, "503": …}

components:
  schemas:
    OrganizationSigninProviderPut:
      type: object
      additionalProperties: false
      required: [issuer, client_id]
      properties:
        issuer: {type: string, format: uri, maxLength: 255}
        client_id: {type: string, minLength: 1, maxLength: 255}
        client_secret: {type: string, minLength: 1, maxLength: 1024, writeOnly: true}
        client_auth: {type: string, enum: [basic, post], default: basic}
        scopes: {type: array, maxItems: 20, items: {type: string}, default: [openid, profile, email]}
        algorithms: {type: array, minItems: 1, maxItems: 8, items: {type: string}, default: [RS256, ES256]}
        name_claim: {type: string, default: name}
        email_claim: {type: string, default: email}
        groups_claim: {type: string, default: groups}
        group_rules: {type: array, maxItems: 200, items: {type: string, maxLength: 600}, description: 'organization:<role>=<group> or tenant:<tenant name>:<role>=<group>'}
        auto_provision: {type: boolean, default: false}
        display_name: {type: string, maxLength: 100}
        enabled: {type: boolean, default: true}
    OrganizationSigninProvider:
      type: object
      required: [issuer, client_id, client_auth, scopes, algorithms, name_claim, email_claim, groups_claim, group_rules, auto_provision, display_name, enabled, client_secret_set_at, redirect_uri, created_at, updated_at]
      properties: # the members of the Put schema without client_secret, plus:
        client_secret_set_at: {type: string, format: date-time}
        redirect_uri: {type: string, description: 'The address to register at the provider.'}
        created_at: {type: string, format: date-time}
        updated_at: {type: string, format: date-time}
```

Changed: `getAuthMethods` describes `organization` ("with it, the methods of that organization: its provider when
it has an enabled one"); `OidcAuthMethod.start_path` description becomes "Navigate the browser here"; the
operation `startOidcSignIn` gains the query parameter `organization` (the organization's name; pattern of an
organization name); `OrganizationUser` gains `sign_in` (`local`, `oidc`) and `username` becomes absent for `oidc`.
The marked member `x-pandokos-…` tags follow the neighbours (`kernel`).

**Tests made to pass:** T-1626 (the matrix and golden half), the routes and subset tests of `adminapi`.

**Done when:** `make generate generate-check` clean; `go test ./internal/kernel/authz/... ./internal/kernel/adminapi/... ./test/repo/...`.

---

## Part C8 — Sign-in: the provider and its sealed secret ⚠ second review (commit: `feat(admin): an organization registers its sign-in provider`)

**Files:** `internal/kernel/vault/orgsignin.go` (new), `internal/kernel/vault/rewrap.go` (one call),
`internal/kernel/admin/organization_signin_provider.go`, `internal/kernel/oidc/groups.go`, `internal/config/auth.go`,
`internal/kernel/admin/kit.go` (options), `cmd/pandokos/serve_admin.go`.

```go
// package vault
const PurposeSigninProvider = "signin-provider"
func (k *Keyring) ResealOrganizationSigninProvider(ctx context.Context, tx store.Tx, org organization.ID) (resealed bool, version int32, err error)

// package oidc
type OrganizationRule struct { Organization bool; Tenant, Role, Group string }
func ParseOrganizationRules(rules []string) ([]OrganizationRule, error)   // refuses platform:, more than 200, an empty group
func OrganizationGrants(rules []OrganizationRule, groups []string) (organizationRoles []string, tenantRoles map[string][]string)
```

- **Configuration:** `auth.organization_oidc.enabled` (boolean, `true`), `auth.organization_oidc.private_hosts`
  (list, empty; the format of `auth.oidc.private_hosts`). Enabled needs `auth.public_origin`; without it the key
  reads as disabled and `config check` says so.
- **`putOrganizationSigninProvider`** in the organization's session: refuse `409 upgrade_pending` before the
  completion and `409 conflict` when disabled; validate (issuer `https`, no query, fragment or user; host not an
  address of a forbidden range by name — resolution happens at sign-in; algorithms within the set of
  `auth.oidc.algorithms`' allowed values; scopes contain `openid`; rules parse; organization roles are built-in;
  each organization role named passes `Principal.CanGrant`, else `403 escalation_refused`; `auto_provision` needs
  at least one rule); `EnsureOrganizationKey`; seal a given secret with `SealOrganizationSecret(…,
  PurposeSigninProvider, …)`; upsert; `OrganizationSigninAdoptUsers`; audit `organization_signin_provider.put`
  (§5.7 detail). `get` and `delete` are plain; `delete` audits.
- **Reseal**: `Rewrapper.rewrapOrganization` calls `ResealOrganizationSigninProvider` next to `resealWebhook`; log
  `organization signin secret resealed`; audit `organization_signin_provider.reseal` in both logs.
- The response is built from `GetOrganizationSigninProvider` (no secret column is read for it); `redirect_uri` is
  `auth.public_origin` + `/v1/auth/oidc/callback`.

**Tests made to pass:** T-1624, T-1625, T-1626, T-1627 (the administration half), T-1635, T-1618 (the sign-in keys).

**Done when:** `go test ./internal/kernel/admin/... ./internal/kernel/vault/... ./internal/kernel/oidc/... ./internal/config/...
-run 'Signin|Rules|Reseal'` pass.

---

## Part C9 — Sign-in: the flow and the users ⚠ second review (commit: `feat(auth): people of an organization sign in through its provider`)

**Files:** `internal/kernel/admin/auth.go`, `internal/kernel/account/federated_organization.go` (new),
`internal/kernel/admin/organization_users.go`, `internal/kernel/orgjob/job.go` (the adoption in the identity
pass), `cmd/pandokos/{serve_admin.go,upgrade.go}`, `internal/kernel/jwks` (only if the cache must take the private
hosts per call).

```go
// package account
type OrganizationFederatedInput struct {
    Organization                         organization.ID
    Issuer, Subject, DisplayName, Email  string
    AutoProvision, Reconcile             bool                 // Reconcile: the provider has organization rules
    OrganizationRoles                    []string
    TenantRoles                          map[string][]string  // by tenant ID, tenants of the organization that exist
    ReconcileTenants                     bool                 // the provider has tenant rules
    Presented                            string
    Assignable func(ctx context.Context, q *queries.Queries, tid tenant.ID, roles []string) ([]string, error)
}
func (s *Service) SignInOrganizationFederated(ctx context.Context, in OrganizationFederatedInput) (SignInResult, error)
```

- **`getAuthMethods`**: with `organization`, resolve the name in platform scope; if found, active, the
  installation allows it and the upgrade is complete, read the provider in `WithOrganization`; enabled → the
  method with the provider's display name and `start_path` carrying the query-escaped name.
- **`startOidcSignIn`**: with `organization`, the same resolution; build `oidc.New` from the row (the client and
  cache made at start for organization providers: the egress transport with `auth.organization_oidc.private_hosts`,
  the limits of the platform's); `Start`; `CreateOidcLogin` with the organization. Every failure answers
  `oidcUnavailable`'s redirect (§5.8) and, where the organization is known, an audit row in its log (`auth.signin`,
  failure, reason).
- **`completeOidcSignIn`**: `TakeOidcLogin` returns the organization; nil → today's path, unchanged. Otherwise, in
  `WithOrganization`: read the provider and the sealed secret (`GetOrganizationSigninProviderSecret`), open it,
  `Complete`, compute the grants (`OrganizationGrants`; tenant names resolved among the organization's tenants),
  then `SignInOrganizationFederated`: `OrganizationSigninUser` (provision = `AutoProvision` and some role granted);
  refusals `unmapped_subject`, `user_disabled`; audit `user.create` (source `idp`) and role changes
  (`organization_user.roles`, from `o_previous_roles`) in the organization's log; tenant memberships of source
  `idp` reconciled per tenant through `BindOrganizationTenant`, as `SignInFederated` does for platform users (share
  the helper; do not copy it); the session of an organization user. Stats: the existing `oidc` counters, no
  organization attribute.
- **`updateOrganizationUser`**: for a user with `sign_in = 'oidc'`, a body with `roles` while the provider has an
  organization rule answers `409 conflict` ("roles follow the provider's group rules"). A federated user has no
  password operations (`409 conflict`, as a federated platform user).
- **Adoption**: `orgjob` calls `OrganizationSigninAdoptUsers` for each organization with an enabled provider in its
  identity pass; `pandokos upgrade status` prints `N federated members` as before (the count falls as users are
  adopted). The start line `auth.oidc.group_mappings holds tenant rules: deprecated, removed in v1.0.0` is written
  when a rule starts with `tenant:`.

**Tests made to pass:** T-1627 (the flow half), T-1628 to T-1634, T-1636, T-1643 (with D).

**Done when:** `go test ./internal/kernel/admin/... ./internal/kernel/account/... ./internal/kernel/oidc/... ./internal/kernel/orgjob/...
-run 'Oidc|Signin|Federated|AuthMethods'` pass under `-race`.

---

## Part C10 — Documents and CLI (commit: `feat(cli): the sign-in provider of an organization; documents`)

**Files:** `internal/kernel/declare/{document.go,declare.go}` and the export schema, `internal/cli/{organization.go,commands.go}`.

- **Organization document**: optional section `signin_provider` with the members of `OrganizationSigninProviderPut`
  except `client_secret`. Export writes it when a provider exists. Apply updates an existing provider (the secret
  kept); a provider in the document and none in the cell is a plan conflict ("register it with its client secret
  first"); a provider in the cell and none in the document is left alone (the section is not managed when absent).
- **CLI**: `pandokos organization signin-provider show ORG`, `… set ORG --issuer URL --client-id ID
  [--client-secret-file FILE] [--client-auth basic|post] [--scope S]… [--algorithm A]… [--name-claim C]
  [--email-claim C] [--groups-claim C] [--rule RULE]… [--auto-provision] [--display-name N] [--disabled]`,
  `… delete ORG`. The secret is read from the file only; `-` reads standard input.

**Tests made to pass:** T-1637, T-1627 (the document half).

**Done when:** `go test ./internal/cli/... ./internal/kernel/declare/...`; `make generate-check`.

---

## Part D — Chart, bridge, suites (commits: `build: sprint 13.4 the autoscaler of the gateway; the bridge by organization`, `build: sprint 13.4 suites of the sign-in provider`)

**Files:** `deploy/helm/pandokos/{values.yaml,values.schema.json,templates/hpa.yaml,templates/deployment.yaml,templates/pdb.yaml,templates/_helpers.tpl,README.md,ci/}`,
`deploy/compose/bridge/` (the map and its comments), `test/chart`, `test/repo/{cells_test.go,chart_test.go}`,
`test/upgrade` (the world and T-1641 to T-1643), `test/idp/{keycloak-realm.json.tmpl,authentik-blueprint.yaml,people_test.go}`,
`test/compose` scenario (an organization with a provider of `test/fakeidp`, if the scenario has one today).

- **Values**

  ```yaml
  gateway:
    # Horizontal autoscaling of the gateway (topology split only). Needs a metrics API in the cluster and a
    # CPU request on the gateway. When enabled, gateway.replicas is not used.
    autoscaling:
      enabled: false
      minReplicas: 2
      maxReplicas: 6
      targetCPUUtilizationPercentage: 70
      # targetMemoryUtilizationPercentage: 80
      behavior: {}
  ```

- **`templates/hpa.yaml`**: `autoscaling/v2`, `scaleTargetRef` the gateway deployment by the helper's name, the
  chart's labels, one or two `Resource` metrics, `behavior` passed through. `fail` messages: "gateway.autoscaling
  needs topology split", "gateway.autoscaling.minReplicas must be between 1 and maxReplicas",
  "gateway.autoscaling with a CPU target needs gateway.resources.requests.cpu". The deployment omits `replicas`
  when enabled; `pandokos.components` reports `minReplicas` as the gateway's replicas for the disruption budget.
  `values.schema.json`: the object with `additionalProperties: false`, integers with their bounds.
- **Bridge**: the example map lists `acme.api.example` and `acme.admin.example` to the pool cell and
  `globex.api.example`, `globex.admin.example` to the silo; comments as §5.9. The supported Kubernetes versions
  and the pinned HAProxy are not changed.
- **Upgrade suite**: the v0.4.1 world gains a second database started as a silo (`tenancy.pinned_tenant`) and a
  federated platform user (the suite's fake provider) with two memberships in one tenant's organization.

**Tests made to pass:** T-1638 to T-1643, T-R148.

**Done when:** `make chart-tools chart-lint`; `go test ./test/chart/... ./test/repo/...`; `make previous-binary
test-upgrade`; `make idp-up test-idp idp-down`; the kind suite is CI's.

---

## Part E — Documentation and decision records (commits: `docs: sprint 13.4 cells and keys; ADR 0095, 0097`, `docs: sprint 13.4 the sign-in provider; ADR 0096`)

**Guides** (§5.10): `docs/operations/cells.md` (rewritten sections 1 to 5 by organization; new "Scaling a cell"),
`organization-move.md` (new, the structure of `tenant-move.md`: when, what you need, the procedure, the five
commands, exit codes, what moves, what it means for the organization and its tenants, the keys, audit rows, going
back), `tenant-move.md` (reduced to a pointer and "in v0.4.x"), `sign-in.md` (§9b; §13 loses the item),
`external-key.md` (§13, and §7, §8, §10 where they say "planned"), `kubernetes.md` (autoscaling; §12 "a cell is a
release" by organization), `organizations.md` (§9), `upgrade.md` ("Deprecated in v0.5" with the two lists of
§5.10; the line of federated members), `configuration.md`, `telemetry.md` (M77's description, M83), reference of
audit actions, permissions and CLI; `docs/architecture/{overview.md,data-model.md,security-model.md}` (the pin, the
three new tables, the form `0x05`, the provider); `docs/requirements/README.md` (ORG-17, ORG-25, ORG-26, ORG-27,
OPS-06, OPS-07: "Delivered in sprint 13.4" with the ADR; UC-14 and UC-20); `docs/releases/v0.5.0-draft.md` (the
section of 13.4; "Not delivered" removed; the deprecation list linked); `planning/roadmap.md` and the epic file
(status of 13.4). No guide keeps "until sprint 13.4" or "planned for sprint 13.4"
(`grep -rn 'sprint 13.4' docs/operations docs/architecture` shows history lines only).

**ADR 0095 — Cells belong to organizations: the pin and the move of an organization** (status `proposed`).
Decisions: (1) the pin names an organization; kinds and resolution (D-1); (2) the four places of ADR 0084 stand, the
store asks the database and remembers positive answers (D-2); (3) what a pinned cell counts (D-3) and what it
creates (D-4); (4) the unit of a move is the organization, with the guarantees of ADR 0085 (D-5, D-6); (5) keys
cross wrapped, only organization keys are re-wrapped (D-7); (6) kept records move, release leaves the platform's
log (D-8, D-9); (7) `tenant-move` is removed, no import without secrets (D-10); (8) the bridge stays host routing
by organization (D-25). Amends ADR 0016 (the silo's unit), 0067 point 6 (kept records count for the pin and move
with their organization), 0084 (points 1, 3, 5), 0085 (points 5, 6, 7 and the unit throughout). Alternatives: a pin
by a list of tenants; asking the database on every request without memory; moving tenants one by one inside an
organization; re-wrapping every data key as v0.4 did.

**ADR 0096 — The sign-in provider of an organization** (status `proposed`). Decisions D-15 to D-22: one row, the
sealed secret and its purpose; one callback, the organization in the stored transaction; identities per
organization; roles under rules; what discovery discloses; the permissions; the completion gate, the installation
switch and the egress rule; the adoption of federated platform users. Extends ADR 0058 (the relying party is built
per provider), 0091 (people of an organization may be federated), 0090 (a second purpose). Alternatives: providers
in configuration; a callback address per organization; reusing `user_identity`; several providers per
organization.

**ADR 0097 — A transit key per organization** (status `proposed`). Decisions D-11 to D-14: opt-in; what Pandokos
does in the service and under which policy; the form `0x05` and why no HMAC identifier; conversion by the rewrap
pass; destruction after erasure, recorded and retried; release destroys only when asked. **Reverses decision 6 of
ADR 0073 for keys under the prefix**; the installation's key is still never created, rotated, configured or
deleted. Completes ADR 0090 ("What is not decided"). Consequences: a token with create and delete under a prefix;
one more object per organization in the service's backup; erasure in backups at once. Alternatives: the operator
creates each key; data keys wrapped directly by the service (a request per tenant and lifetime on the data plane,
and a new form of data key); a derived key (no erasure).

**Amendments** (a paragraph under "Amendment (sprint 13.4)" and a history line each): ADR 0073 (decision 6, the
policy files, the four operations), 0083 (the autoscaler values; the chart still installs no metrics server), 0084
and 0085 (pointer to ADR 0095), 0090 (the form `0x05`; the purpose `signin-provider`; point 8 replaced by ADR 0095),
0091 (federated platform users: adopted or legacy), 0094 (point 7: the event log keeps `events.retention`, O-7).
`docs/adr/README.md` lists the three records.

**Tests made to pass:** T-R149, T-R150; the documentation tests of `test/repo`.

**Done when:** `go test ./test/repo/...`; `make secrets`; links checked by the repository's documentation test.

---

## Part F — Verification (no commit unless something is found)

Done by an agent that wrote none of the parts.

1. `make check`, `make generate-check`, `make secrets`, `make previous-binary test-upgrade`, `make chart-lint`,
   `make test-transit` on both vendors, `make test-idp`; the CI-only suites on the pull request.
2. **Probes** (each must be caught by a test; if not, add the test at the lowest level that catches it): remove
   the pin check from one store entry point; cache a negative answer of `PinAllowsTenant`; make
   `cell_outside_organization` ignore deleted organizations; drop one table from the organization inventory; skip
   the zero count of one table in release; release without comparing digests; let `rewrap` leave one key version
   under the source's key; return the client secret in `get`; log the redeemed form body; take the organization of
   a callback from the query; reconcile roles without rules; let the gateway's policy encrypt; skip the associated
   data in `WrapWith`; destroy a transit key before the erasure commits; render the autoscaler in `single`.
3. **Rolling upgrade by hand** with the previous binary: v0.4.1 and v0.5 together on schema 27 (sign-in through
   the platform provider on both, a silo with `pinned_tenant`), completion, then a provider registered, a key
   converted to transit, an organization moved to a pinned cell.
4. **The epic's exit**: the table of §9 "Epic exit" line by line, naming for each line the test run and its
   result; the R5 paragraph of the requirements re-read against it.
5. Report: what was run, what was not possible locally, every finding with its severity.

## What the implementer does not do

- No migration besides 0026 and 0027; no drop of anything of v0.4; no change to `test/upgrade/PREVIOUS` or to the
  release workflows.
- No route, listener or runtime grant for the move.
- No request to the key service outside the provider's client; no key operation on the installation's key beyond
  ADR 0073.
- No fetch of a customer's provider at registration; no organization attribute in telemetry.
- No allowlist entry for a secret; no secret in a fixture.
