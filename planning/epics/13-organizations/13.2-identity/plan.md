# Sprint 13.2 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part is self-contained: an agent needs sprint.md and that part only. **Each is one commit** (C3 is
  two: the document with generated code and stubs, then nothing else touches generated files). The tree
  builds after each and the commands under "Done when" pass.
- **Order and parallel work.** A → B0 → B → C1 → C2 → C3 in sequence. Then, in parallel worktrees, each
  owning its files: **C4**, **C5**, **C6**, **C7**, **C8**, **C9**, **P1**. Then P2 (after P1 and C6), D,
  E, F. Conflict hot-spots have one owner: `0022_identity.sql`, `migrations.sum` and sqlc output → A;
  `admin.v1.yaml`, `adminapi.gen.go`, the generated clients and `docs/reference/permissions.md` → C3 (the
  permission registry itself → C1); `internal/cli/` and `cmd/pandokos/main.go` → C9; `test/isolation` Spec
  → A. A parallel part that needs a change in a hot-spot asks the orchestrator; it does not edit it.
- **Risk marks.** A second reviewer before the next part starts: **A** (migration and conversion), **C1**
  and **C2** (principals, token path), **C5** (organization issuers and the tenant's mappings), **C8** (the
  organization's routes into tenants), **P1** (sign-in).
- Sizes: sprint.md and this plan are above the 150 KB target together because the migration is given in full (about 84 KB).
- Suggested grouping: A alone; B0 and B one agent (may be two: database, then API and gateway); C1 with
  C2; C3 alone; C4, C5, C6, C7, C8, C9, P1 one agent each; P2 with D; E one agent; F one agent that did none
  of the others.
- **If O-1 is decided "split":** 13.2 is A (without section 7 of the migration and the user step of
  `identity_convert`), B0, B, C1 to C9, D, E, F; 13.2b gets its own directory with P1, P2, the removed SQL
  as `0023_people.sql` (the probe becomes 0024) and tests T-1483, T-1485, T-1515 to T-1520. In 13.2
  `createOrganization` then takes a service account only.
- **Open points that block:** O-1, O-2, O-3 before A; O-4, O-5, O-8 before A; O-9 before C2; O-10 before C3;
  O-6, O-7 before P1. If the maintainer decides against a recommendation, stop: the part as written does not
  apply.

## Rules for the implementer

1. Work on the branch the orchestrator names. Every commit is signed off in the maintainer's name
   (`git commit -s`; the identity is the repository's git configuration, never changed) and keeps the
   signature the configuration asks for; never disable it. No co-author line, no attribution line, no tool
   footer, no link to a session and no mention of an assistant or of a model in any commit message, pull
   request, comment or file.
2. **Tests first.** Part B writes the tests of §9; a later part makes its tests pass and does not weaken an
   assertion. If an assertion seems wrong, stop and ask. Use the exact routes, operation IDs, field names
   and CLI words of §5.10, §5.11 and part C3: a test written against another name is a defect of the test.
3. **The migration is part A's text.** A later part that needs a change to `0022_identity.sql` asks; the
   owner of A changes the file, regenerates `migrations.sum`, re-runs T-1470 to T-1487 and says so. No part
   adds a file `0023` (unless O-1 splits).
4. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/history/`,
   `test/fixtures/v0.4/`, `test/fixtures/vault/v0.4-sealed.json`, or a migration `0001` to `0021`. A v0.4
   fixture that stops matching means behaviour changed: fix the code, or, for a difference §5 states, list
   it where sprint 14.3 keeps its documented differences.
5. **No secret anywhere.** Keys, passwords and tokens in tests are generated in the test. No committed line
   that gitleaks reports, fixtures included: no field or variable whose name contains `key`, `secret`,
   `token`, `auth`, `api`, `credential` or `password` next to a hex or base64 literal (the Argon2 hash a
   test needs is computed in the test). Never add an allowlist entry. `make secrets` prints `no leaks found`
   before every commit.
6. **Canaries.** Wherever a part handles a key's secret, a password, a hash or a token, its tests plant a
   recognisable value and search logs, errors, problem bodies, audit details, metrics, notifications and
   exports for it (T-1512).
7. **A removed operation is removed everywhere in the same part**: handler, CLI command, SDK suites,
   documents, compose and chart scripts, tests. `grep -rn` the operation ID and the route before committing.
8. Repository content in English, in the style present. No obvious comments. KISS.

## Environment

Go through `GOTOOLCHAIN`; PostgreSQL 16 from `make db-up` (settings in `local/testdb/env`); `make idp-up`
for the rig; `make previous-binary` for the upgrade suite. Useful: `make check`, `make generate`,
`make generate-check`, `make migrations-sum`, `make test-upgrade`, `make test-idp`, `make secrets`.

## Part A — Migration, lint, harness, statements ⚠ second review (commit: `feat(store): identity by level: service accounts, organization issuers, one identity one account, the conversion`)

Files: `internal/kernel/store/migrations/sql/0022_identity.sql` (text below, verbatim), `migrations.sum`;
`test/probe/sql/0022_probe.sql` → `0023_probe.sql` with the two tests that name it
(`internal/kernel/module/migrations_test.go`, `internal/kernel/store/migrations/migrations_test.go`:
`0022_k.sql` → `0023_k.sql`); `test/isolation/lint.go`; `test/isolation` Spec and definer list;
`internal/kernel/store/queries/sql/identity.sql`, `people.sql` and the changed statement files, with sqlc
output; `internal/kernel/store` helpers; `docs/architecture/ownership.yaml` (tables).

1. **L-24 (D-2).** In `LintRollingMigration(version, compatibleFrom, sql, earlier)`, every object that
   `earlier[compatibleFrom:]` creates (the migrations with a version above `compatibleFrom`) is added to
   `created` before the statements are judged; `widensCheck`, `replacesTrigger` and the function-signature
   rule keep reading all of `earlier`. T-1470.
2. **Harness.** `Spec.Organization` gains `organization_service_account`, `organization_issuer`,
   `identity_mapping`, `organization_user`, `organization_local_account` with fixtures for two organizations
   (`identity_mapping` with one row of a tenant and one of the organization each). Global tables:
   `platform_service_account`, `platform_key_account`, `platform_subject_mapping`. The definer list gains
   the definer functions of the migration; the four definer trigger functions (`platform_key_account_sync`,
   `organization_issuer_directory`, `identity_mapping_guard`, `membership_guard`) follow L-22 as written, so
   `settingInheritors` is unchanged. Rule L-25 must accept the extra conjuncts of the two
   `organization_isolation` policies (`tenant_id IS NULL`, `legacy_source IS NULL`): it tests containment
   today; if it does not, stop and ask.
3. **Statements (sqlc).** One query per use, named as the Go below expects:
   `ResolveIssuers`, `GetOrganizationIssuerRegistration`, `LookupIdentity`, `GetIdentityPrincipal` (tenant
   session: mapping, service account, roles, tenant; the shape of `GetTokenPrincipal`),
   `GetOrganizationAccountPrincipal`, `GetPlatformAccountPrincipal`, `GetPlatformKeyAccount`,
   `RecordOrganizationTokenFailure`; CRUD of the six entities of §5.10; `ListTenantOrganizationIssuers`;
   `AdoptPlatformKeys`, `ConvertIdentity`, `ListLegacyIdentities`, `ConvertPlatformIssuer`;
   `OpenOrganizationSupportAction`; the user functions; `GetOrganizationAccountForSignIn(organization,
   username)`. `GetOrganizationKeyByKeyID` returns `service_account_id` and no `roles`. The v0.4 statements
   on `trusted_issuer` and `subject_mapping` stay only where `authn/legacy.go`, `tenantmove` and
   `test/dbtest.SeedLegacyIssuer` use them.
4. **Store.**
   ```go
   // package store
   func (db *DB) AdoptPlatformKeys(ctx context.Context) (int, error)             // platform scope
   type IdentityConversion struct{ Complete bool; TenantIssuers, PlatformIssuers, Users int }
   func (db *DB) ConvertIdentity(ctx context.Context) (IdentityConversion, error) // platform scope
   func (db *DB) IdentityComplete(ctx context.Context) (bool, error)             // upgrade_completed >= 22
   ```
   Constraint names map to errors as the existing helpers do: `identity_mapping_identity_key` and
   `platform_subject_mapping_subject_key` → `ErrIdentityMapped`; `issuer_directory_pkey` and
   `organization_issuer_pair_key` → the existing duplicate-issuer error; `identity_mapping_tenant_organization`
   and `organization_user_unknown` → `ErrNoRows`; `upgrade_pending` → the error 13.1 uses.

Done when: `make migrations-sum generate && go test ./test/isolation/... ./internal/kernel/store/...` pass
with T-1470 to T-1487 (written in B; this part may write them first for its own use and hand them to B);
`make generate-check`; `make secrets`.

### `0022_identity.sql`

```sql
-- pandokos:compatible-from 20
-- Sprint 13.2: identity by level. Service accounts of the platform and of an organization, organization
-- issuers and the mapping of one identity onto one account, organization users, support actions opened by an
-- organization, and the conversion of what v0.4 holds. Runs in one transaction as pandokos_owner. Every name
-- is schema-qualified. Additive for a binary built for schema 20; organization_key, which 0021 created and
-- no release holds, is changed (L-24 as amended by this sprint).

-- 1. Platform service accounts. A platform key belongs to one through platform_key_account: platform_key is
--    a table of v0.4 and gains nothing.

CREATE TABLE pandokos.platform_service_account (
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    roles       text[]      NOT NULL,
    state       text        NOT NULL DEFAULT 'active',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_service_account_pkey PRIMARY KEY (id),
    CONSTRAINT platform_service_account_name_key UNIQUE (name),
    CONSTRAINT platform_service_account_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT platform_service_account_description_length CHECK (char_length(description) <= 200),
    CONSTRAINT platform_service_account_roles_format CHECK (
        pg_catalog.cardinality(roles) BETWEEN 1 AND 8 AND pg_catalog.array_position(roles, NULL) IS NULL
        AND pg_catalog.array_to_string(roles, ' ') ~ '^[a-z][a-z0-9-]{0,62}( [a-z][a-z0-9-]{0,62})*$'),
    CONSTRAINT platform_service_account_state_valid CHECK (state IN ('active', 'disabled'))
);
CREATE TRIGGER platform_service_account_guard BEFORE INSERT OR UPDATE ON pandokos.platform_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER platform_service_account_notify AFTER UPDATE ON pandokos.platform_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_cache('platform');
ALTER TABLE pandokos.platform_service_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.platform_service_account FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_service_account_owner ON pandokos.platform_service_account
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_service_account_platform ON pandokos.platform_service_account
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.platform_service_account TO pandokos_admin;
GRANT INSERT (name, description, roles) ON pandokos.platform_service_account TO pandokos_admin;
GRANT UPDATE (description, roles, state) ON pandokos.platform_service_account TO pandokos_admin;

CREATE TABLE pandokos.platform_key_account (
    key_id             uuid        NOT NULL,
    service_account_id uuid        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_key_account_pkey PRIMARY KEY (key_id),
    CONSTRAINT platform_key_account_key_fkey FOREIGN KEY (key_id) REFERENCES pandokos.platform_key (id) ON DELETE CASCADE,
    CONSTRAINT platform_key_account_service_account_fkey FOREIGN KEY (service_account_id)
        REFERENCES pandokos.platform_service_account (id)
);
CREATE INDEX platform_key_account_service_account_idx ON pandokos.platform_key_account (service_account_id);
ALTER TABLE pandokos.platform_key_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.platform_key_account FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_key_account_owner ON pandokos.platform_key_account
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_key_account_select ON pandokos.platform_key_account
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY platform_key_account_insert ON pandokos.platform_key_account
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.platform_key_account TO pandokos_admin;
GRANT INSERT (key_id, service_account_id) ON pandokos.platform_key_account TO pandokos_admin;

-- What the owner's functions of this migration read and write in tables of v0.4, which have no policy for the
-- owner: platform keys (their role), platform issuers (their conversion).
CREATE POLICY platform_key_identity_select ON pandokos.platform_key FOR SELECT TO pandokos_owner USING (true);
CREATE POLICY platform_key_identity_update ON pandokos.platform_key FOR UPDATE TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_issuer_identity ON pandokos.platform_issuer FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);

-- A v0.4 instance reads platform_key.role and nothing of the account. The column follows the account: the
-- administrator role when the account holds it, otherwise its first role (the auditor's).
CREATE FUNCTION pandokos.platform_key_role(p_roles text[]) RETURNS text
    LANGUAGE sql IMMUTABLE
    SET search_path = pg_catalog, pg_temp
    RETURN CASE WHEN 'platform-admin' = ANY (p_roles) THEN 'platform-admin' ELSE p_roles[1] END;
REVOKE ALL ON FUNCTION pandokos.platform_key_role(text[]) FROM PUBLIC;

CREATE FUNCTION pandokos.platform_key_account_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_TABLE_NAME = 'platform_key_account' THEN
        UPDATE pandokos.platform_key k
           SET "role" = (SELECT pandokos.platform_key_role(a.roles) FROM pandokos.platform_service_account a
                        WHERE a.id = NEW.service_account_id)
         WHERE k.id = NEW.key_id;
    ELSE
        UPDATE pandokos.platform_key k SET "role" = pandokos.platform_key_role(NEW.roles)
         WHERE k.id IN (SELECT l.key_id FROM pandokos.platform_key_account l WHERE l.service_account_id = NEW.id);
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_key_account_sync() FROM PUBLIC;
CREATE TRIGGER platform_key_account_sync AFTER INSERT ON pandokos.platform_key_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.platform_key_account_sync();
CREATE TRIGGER platform_service_account_sync AFTER UPDATE OF roles ON pandokos.platform_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.platform_key_account_sync();

-- The owner writes the actions of this migration in the platform's log, inside its functions.
CREATE POLICY platform_audit_event_identity_insert ON pandokos.platform_audit_event
    FOR INSERT TO pandokos_owner
    WITH CHECK (action IN ('platform_service_account.adopt', 'platform_issuer.convert', 'identity.convert', 'identity.split_disable', 'auth.failure'));

-- Every platform key without an account gets one of its own, with the role the key holds. Called by this
-- migration, by the worker on every pass and at the start of the administration listener: a v0.4 instance
-- still issues keys without an account.
CREATE FUNCTION pandokos.platform_keys_adopt() RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    r          record;
    v_account  uuid;
    n          integer := 0;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_keys_adopt needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.platform_keys_adopt', 0));
    FOR r IN SELECT k.id, k.key_id, k.description, k.role FROM pandokos.platform_key k
              WHERE NOT EXISTS (SELECT 1 FROM pandokos.platform_key_account l WHERE l.key_id = k.id)
              ORDER BY k.id LOOP
        INSERT INTO pandokos.platform_service_account (name, description, roles)
        VALUES ('key-' || r.key_id, r.description, ARRAY[r.role]) RETURNING id INTO v_account;
        INSERT INTO pandokos.platform_key_account (key_id, service_account_id) VALUES (r.id, v_account);
        n := n + 1;
    END LOOP;
    IF n > 0 THEN
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome, detail)
        VALUES ('host', 'upgrade', 'platform_service_account.adopt', 'platform_service_account', 'success',
                pg_catalog.jsonb_build_object('service_accounts', n));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_keys_adopt() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_keys_adopt() TO pandokos_admin, pandokos_worker;

-- Identities of a platform issuer onto platform service accounts.
CREATE TABLE pandokos.platform_subject_mapping (
    id                 uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    issuer_id          uuid        NOT NULL,
    subject            text        NOT NULL,
    service_account_id uuid        NOT NULL,
    description        text        NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_subject_mapping_pkey PRIMARY KEY (id),
    CONSTRAINT platform_subject_mapping_issuer_fkey FOREIGN KEY (issuer_id) REFERENCES pandokos.platform_issuer (id) ON DELETE CASCADE,
    CONSTRAINT platform_subject_mapping_service_account_fkey FOREIGN KEY (service_account_id)
        REFERENCES pandokos.platform_service_account (id),
    CONSTRAINT platform_subject_mapping_subject_key UNIQUE (issuer_id, subject),
    CONSTRAINT platform_subject_mapping_subject_format CHECK (char_length(subject) BETWEEN 1 AND 255 AND subject !~ '[[:cntrl:]]'),
    CONSTRAINT platform_subject_mapping_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX platform_subject_mapping_service_account_idx ON pandokos.platform_subject_mapping (service_account_id);
CREATE TRIGGER platform_subject_mapping_guard BEFORE INSERT OR UPDATE ON pandokos.platform_subject_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER platform_subject_mapping_notify AFTER INSERT OR DELETE ON pandokos.platform_subject_mapping
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.notify_issuers();
ALTER TABLE pandokos.platform_subject_mapping ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.platform_subject_mapping FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_subject_mapping_owner ON pandokos.platform_subject_mapping
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY platform_subject_mapping_platform ON pandokos.platform_subject_mapping
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT, DELETE ON pandokos.platform_subject_mapping TO pandokos_admin;
GRANT INSERT (issuer_id, subject, service_account_id, description) ON pandokos.platform_subject_mapping TO pandokos_admin;

-- 2. Organization service accounts; an organization key belongs to one.

CREATE TABLE pandokos.organization_service_account (
    organization_id uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name            text        NOT NULL,
    description     text        NOT NULL DEFAULT '',
    roles           text[]      NOT NULL,
    state           text        NOT NULL DEFAULT 'active',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_service_account_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_service_account_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_service_account_name_key UNIQUE (organization_id, name),
    CONSTRAINT organization_service_account_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT organization_service_account_description_length CHECK (char_length(description) <= 200),
    CONSTRAINT organization_service_account_roles_valid CHECK (
        pg_catalog.cardinality(roles) BETWEEN 1 AND 3
        AND roles <@ ARRAY['organization-admin', 'organization-auditor', 'organization-billing']::text[]),
    CONSTRAINT organization_service_account_state_valid CHECK (state IN ('active', 'disabled'))
);
CREATE TRIGGER organization_service_account_guard BEFORE INSERT OR UPDATE ON pandokos.organization_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER organization_service_account_notify AFTER UPDATE ON pandokos.organization_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_organization('organization_id');
ALTER TABLE pandokos.organization_service_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_service_account FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_service_account_owner ON pandokos.organization_service_account
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_service_account
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
-- The platform creates the account of an administrator of an organization (ORG-05) and reads back what it wrote.
CREATE POLICY organization_service_account_platform_select ON pandokos.organization_service_account
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_service_account_platform_insert ON pandokos.organization_service_account
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.organization_service_account TO pandokos_admin;
GRANT INSERT (organization_id, name, description, roles) ON pandokos.organization_service_account TO pandokos_admin;
GRANT UPDATE (description, roles, state) ON pandokos.organization_service_account TO pandokos_admin;

-- The keys that 13.1 issued held roles themselves: each gets an account with its identifier and its roles.
ALTER TABLE pandokos.organization_key ADD COLUMN service_account_id uuid;
INSERT INTO pandokos.organization_service_account (organization_id, id, name, description, roles)
SELECT k.organization_id, k.id, 'key-' || k.key_id, k.description, k.roles FROM pandokos.organization_key k;
UPDATE pandokos.organization_key SET service_account_id = id;
ALTER TABLE pandokos.organization_key
    ALTER COLUMN service_account_id SET NOT NULL,
    ADD CONSTRAINT organization_key_service_account_fkey FOREIGN KEY (organization_id, service_account_id)
        REFERENCES pandokos.organization_service_account (organization_id, id),
    DROP CONSTRAINT organization_key_roles_valid,
    DROP COLUMN roles;
CREATE INDEX organization_key_service_account_idx ON pandokos.organization_key (organization_id, service_account_id);
GRANT INSERT (organization_id, key_id, description, service_account_id, secret_hash, expires_at)
    ON pandokos.organization_key TO pandokos_admin;

-- 3. Organization issuers. legacy_source is set while the row mirrors a tenant issuer of v0.4 (section 7).

CREATE TABLE pandokos.organization_issuer (
    organization_id                uuid        NOT NULL,
    id                             uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name                           text        NOT NULL,
    description                    text        NOT NULL DEFAULT '',
    issuer                         text        NOT NULL,
    audience                       text        NOT NULL,
    jwks_uri                       text        NOT NULL DEFAULT '',
    algorithms                     text[]      NOT NULL DEFAULT '{RS256,ES256}'::text[],
    subject_claim                  text        NOT NULL DEFAULT 'sub',
    required_claims                jsonb       NOT NULL DEFAULT '{}'::jsonb,
    enabled                        boolean     NOT NULL DEFAULT true,
    require_certificate_binding    boolean     NOT NULL DEFAULT false,
    client_certificate_authorities text        NOT NULL DEFAULT '',
    legacy_source                  text,
    legacy_tenant_id               uuid,
    created_at                     timestamptz NOT NULL DEFAULT now(),
    updated_at                     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_issuer_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_issuer_id_key UNIQUE (id),
    CONSTRAINT organization_issuer_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_issuer_name_key UNIQUE (organization_id, name),
    CONSTRAINT organization_issuer_pair_key UNIQUE (issuer, audience),
    CONSTRAINT organization_issuer_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT organization_issuer_description_length CHECK (char_length(description) <= 200),
    CONSTRAINT organization_issuer_issuer_format CHECK (issuer ~ '^https://[^[:space:][:cntrl:]?#@]+$' AND octet_length(issuer) <= 255),
    CONSTRAINT organization_issuer_audience_format CHECK (char_length(audience) BETWEEN 1 AND 255 AND audience !~ '[[:cntrl:]]'),
    CONSTRAINT organization_issuer_jwks_uri_format CHECK (jwks_uri = '' OR (jwks_uri ~ '^https://[^[:space:][:cntrl:]#@]+$'
                                                                            AND octet_length(jwks_uri) <= 2048)),
    CONSTRAINT organization_issuer_algorithms_valid CHECK (cardinality(algorithms) BETWEEN 1 AND 10 AND algorithms <@
        ARRAY['RS256', 'RS384', 'RS512', 'PS256', 'PS384', 'PS512', 'ES256', 'ES384', 'ES512', 'EdDSA']::text[]),
    CONSTRAINT organization_issuer_subject_claim_format CHECK (subject_claim ~ '^[A-Za-z0-9_.:/-]{1,64}$'),
    CONSTRAINT organization_issuer_required_claims_object CHECK (jsonb_typeof(required_claims) = 'object'
                                                                 AND pg_column_size(required_claims) <= 4096),
    CONSTRAINT organization_issuer_authorities_length CHECK (octet_length(client_certificate_authorities) <= 65536),
    CONSTRAINT organization_issuer_binding_authorities CHECK (NOT require_certificate_binding OR client_certificate_authorities <> ''),
    CONSTRAINT organization_issuer_legacy_valid CHECK ((legacy_source IS NULL AND legacy_tenant_id IS NULL)
                                                       OR (legacy_source = 'tenant' AND legacy_tenant_id IS NOT NULL))
);
CREATE TRIGGER organization_issuer_guard BEFORE INSERT OR UPDATE ON pandokos.organization_issuer
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER organization_issuer_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_issuer
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.notify_issuers();

-- The pair (issuer, audience) is unique in the installation: issuer_directory holds it for every kind. A row
-- that mirrors a tenant issuer adds nothing: the tenant issuer holds the pair until it is removed.
ALTER TABLE pandokos.issuer_directory
    DROP CONSTRAINT issuer_directory_scope_valid,
    ADD CONSTRAINT issuer_directory_scope_valid CHECK (scope IN ('tenant', 'platform', 'organization'));

CREATE FUNCTION pandokos.organization_issuer_directory() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') AND OLD.legacy_source IS NULL THEN
        DELETE FROM pandokos.issuer_directory d WHERE d.issuer_id = OLD.id AND d.scope = 'organization';
    END IF;
    IF TG_OP IN ('INSERT', 'UPDATE') AND NEW.legacy_source IS NULL THEN
        INSERT INTO pandokos.issuer_directory (issuer, audience, scope, tenant_id, issuer_id)
        VALUES (NEW.issuer, NEW.audience, 'organization', NULL, NEW.id);
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_issuer_directory() FROM PUBLIC;
CREATE TRIGGER organization_issuer_directory AFTER INSERT OR UPDATE OR DELETE ON pandokos.organization_issuer
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_issuer_directory();

-- A v0.4 instance keeps asking issuer_lookup and knows two scopes: it is never told of the third.
CREATE OR REPLACE FUNCTION pandokos.issuer_lookup(p_issuer text, p_audiences text[])
    RETURNS TABLE (scope text, tenant_id uuid, issuer_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
    SELECT d.scope, d.tenant_id, d.issuer_id
      FROM pandokos.issuer_directory d
     WHERE d.issuer = p_issuer
       AND pg_catalog.cardinality(p_audiences) BETWEEN 1 AND 16
       AND d.audience = ANY (p_audiences)
       AND d.scope IN ('tenant', 'platform');
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

ALTER TABLE pandokos.organization_issuer ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_issuer FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_issuer_owner ON pandokos.organization_issuer
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_issuer
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id())
                AND legacy_source IS NULL);
-- A row that mirrors an issuer of v0.4 is the conversion's: no runtime role deletes it (D-8).
CREATE POLICY organization_issuer_mirror ON pandokos.organization_issuer AS RESTRICTIVE
    FOR DELETE TO pandokos_admin USING (legacy_source IS NULL);
GRANT SELECT, DELETE ON pandokos.organization_issuer TO pandokos_admin;
GRANT INSERT (organization_id, name, description, issuer, audience, jwks_uri, algorithms, subject_claim, required_claims,
              enabled, require_certificate_binding, client_certificate_authorities)
    ON pandokos.organization_issuer TO pandokos_admin;
GRANT UPDATE (name, description, issuer, audience, jwks_uri, algorithms, subject_claim, required_claims,
              enabled, require_certificate_binding, client_certificate_authorities)
    ON pandokos.organization_issuer TO pandokos_admin;

-- What v0.5 asks instead of issuer_lookup: the registrations a token may be of. An organization issuer wins
-- over the tenant issuer it mirrors (same pair, same identifier). legacy: a platform issuer that still lists
-- tenants, served as in v0.4 with its tenant claim (ORG-28).
CREATE FUNCTION pandokos.issuer_resolve(p_issuer text, p_audiences text[])
    RETURNS TABLE (scope text, organization_id uuid, issuer_id uuid, legacy boolean)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
        SELECT 'organization', o.organization_id, o.id, false
          FROM pandokos.organization_issuer o
         WHERE o.issuer = p_issuer AND pg_catalog.cardinality(p_audiences) BETWEEN 1 AND 16 AND o.audience = ANY (p_audiences)
        UNION ALL
        SELECT 'platform', NULL::uuid, d.issuer_id,
               EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant t WHERE t.issuer_id = d.issuer_id)
          FROM pandokos.issuer_directory d
         WHERE d.scope = 'platform' AND d.issuer = p_issuer
           AND pg_catalog.cardinality(p_audiences) BETWEEN 1 AND 16 AND d.audience = ANY (p_audiences);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.issuer_resolve(text, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.issuer_resolve(text, text[]) TO pandokos_gateway, pandokos_admin;

-- What validates a token of an organization issuer: public metadata of the registration, read before any
-- tenant or organization is known.
CREATE FUNCTION pandokos.organization_issuer_registration(p_issuer_id uuid)
    RETURNS TABLE (organization_id uuid, id uuid, name text, issuer text, audience text, jwks_uri text, algorithms text[],
                   subject_claim text, required_claims jsonb, enabled boolean, require_certificate_binding boolean,
                   client_certificate_authorities text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
        SELECT o.organization_id, o.id, o.name, o.issuer, o.audience, o.jwks_uri, o.algorithms, o.subject_claim,
               o.required_claims, o.enabled, o.require_certificate_binding, o.client_certificate_authorities
          FROM pandokos.organization_issuer o WHERE o.id = p_issuer_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_issuer_registration(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_issuer_registration(uuid) TO pandokos_gateway, pandokos_admin;

-- What a tenant reads of the issuers of its organization (token_issuer:read): metadata, in its own session.
CREATE FUNCTION pandokos.tenant_organization_issuers()
    RETURNS TABLE (id uuid, name text, description text, issuer text, audience text, subject_claim text, enabled boolean,
                   require_certificate_binding boolean, created_at timestamptz, updated_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
        SELECT o.id, o.name, o.description, o.issuer, o.audience, o.subject_claim, o.enabled,
               o.require_certificate_binding, o.created_at, o.updated_at
          FROM pandokos.organization_issuer o
          JOIN pandokos.organization_tenant l ON l.organization_id = o.organization_id
         WHERE l.tenant_id = pandokos.current_tenant_id()
         ORDER BY o.name;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_organization_issuers() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.tenant_organization_issuers() TO pandokos_admin;

-- 4. One identity, one account: an identity of an organization issuer is mapped at most once in the whole
--    organization, onto an account of the organization (tenant_id is null) or of one of its tenants.

CREATE TABLE pandokos.identity_mapping (
    organization_id                 uuid        NOT NULL,
    id                              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    issuer_id                       uuid        NOT NULL,
    subject                         text        NOT NULL,
    tenant_id                       uuid,
    service_account_id              uuid,
    organization_service_account_id uuid,
    description                     text        NOT NULL DEFAULT '',
    legacy                          boolean     NOT NULL DEFAULT false,
    created_at                      timestamptz NOT NULL DEFAULT now(),
    updated_at                      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT identity_mapping_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT identity_mapping_identity_key UNIQUE (issuer_id, subject),
    CONSTRAINT identity_mapping_issuer_fkey FOREIGN KEY (organization_id, issuer_id)
        REFERENCES pandokos.organization_issuer (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT identity_mapping_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT identity_mapping_service_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT identity_mapping_organization_account_fkey FOREIGN KEY (organization_id, organization_service_account_id)
        REFERENCES pandokos.organization_service_account (organization_id, id),
    CONSTRAINT identity_mapping_one_account CHECK (
        (tenant_id IS NOT NULL AND service_account_id IS NOT NULL AND organization_service_account_id IS NULL)
        OR (tenant_id IS NULL AND service_account_id IS NULL AND organization_service_account_id IS NOT NULL AND NOT legacy)),
    CONSTRAINT identity_mapping_subject_format CHECK (char_length(subject) BETWEEN 1 AND 255 AND subject !~ '[[:cntrl:]]'),
    CONSTRAINT identity_mapping_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX identity_mapping_tenant_idx ON pandokos.identity_mapping (tenant_id, service_account_id) WHERE tenant_id IS NOT NULL;
CREATE INDEX identity_mapping_tenant_id_idx ON pandokos.identity_mapping (tenant_id, id) WHERE tenant_id IS NOT NULL;
CREATE INDEX identity_mapping_organization_account_idx
    ON pandokos.identity_mapping (organization_id, organization_service_account_id) WHERE tenant_id IS NULL;

CREATE FUNCTION pandokos.identity_mapping_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.issuer_id <> OLD.issuer_id OR NEW.subject <> OLD.subject OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id
           OR NEW.service_account_id IS DISTINCT FROM OLD.service_account_id
           OR NEW.organization_service_account_id IS DISTINCT FROM OLD.organization_service_account_id THEN
            RAISE EXCEPTION 'a mapping is immutable except for its description' USING ERRCODE = 'check_violation';
        END IF;
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NEW;
    END IF;
    IF NOT NEW.legacy AND EXISTS (SELECT 1 FROM pandokos.organization_issuer i WHERE i.id = NEW.issuer_id AND i.legacy_source IS NOT NULL) THEN
        RAISE EXCEPTION 'the issuer mirrors an issuer of v0.4 until the upgrade is complete' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'identity_mapping_issuer_mirrored';
    END IF;
    IF NEW.tenant_id IS NOT NULL AND EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = NEW.tenant_id) THEN
        RAISE EXCEPTION 'the tenant is being deleted or is deleted' USING ERRCODE = 'restrict_violation', CONSTRAINT = 'tenant_open';
    END IF;
    IF NEW.tenant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                                  WHERE l.tenant_id = NEW.tenant_id AND l.organization_id = NEW.organization_id) THEN
        RAISE EXCEPTION 'the tenant is not of the organization of the issuer'
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'identity_mapping_tenant_organization';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.identity_mapping_guard() FROM PUBLIC;
CREATE TRIGGER identity_mapping_row_guard BEFORE INSERT OR UPDATE ON pandokos.identity_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_row_guard();
CREATE TRIGGER identity_mapping_guard BEFORE INSERT OR UPDATE ON pandokos.identity_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.identity_mapping_guard();
CREATE TRIGGER identity_mapping_notify AFTER INSERT OR DELETE ON pandokos.identity_mapping
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.notify_issuers();

ALTER TABLE pandokos.identity_mapping ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.identity_mapping FORCE ROW LEVEL SECURITY;
CREATE POLICY identity_mapping_owner ON pandokos.identity_mapping
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
-- The organization maps onto its own accounts and reads nothing of a tenant's mappings.
CREATE POLICY organization_isolation ON pandokos.identity_mapping
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id())
           AND tenant_id IS NULL)
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id())
                AND tenant_id IS NULL);
-- A tenant maps onto its accounts, in its own session; the gateway reads the mapping of the token it serves.
CREATE POLICY identity_mapping_tenant ON pandokos.identity_mapping
    FOR ALL TO pandokos_admin
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()) AND NOT legacy);
CREATE POLICY identity_mapping_tenant_read ON pandokos.identity_mapping
    FOR SELECT TO pandokos_gateway
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));
-- A row that mirrors a mapping of v0.4 is the conversion's: no runtime role deletes it (D-8).
CREATE POLICY identity_mapping_mirror ON pandokos.identity_mapping AS RESTRICTIVE
    FOR DELETE TO pandokos_admin USING (NOT legacy);
GRANT SELECT ON pandokos.identity_mapping TO pandokos_gateway, pandokos_admin;
GRANT INSERT (organization_id, issuer_id, subject, tenant_id, service_account_id, organization_service_account_id, description)
    ON pandokos.identity_mapping TO pandokos_admin;
GRANT UPDATE (description) ON pandokos.identity_mapping TO pandokos_admin;
GRANT DELETE ON pandokos.identity_mapping TO pandokos_admin;

-- How many identities an issuer of the organization of the session maps, the tenants' included (which the
-- organization does not read): the count only.
CREATE FUNCTION pandokos.organization_issuer_mapping_count(p_issuer uuid) RETURNS bigint
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
BEGIN
    IF NOT pandokos.organization_scope() THEN
        RAISE EXCEPTION 'organization_issuer_mapping_count needs the organization scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    n := (SELECT pg_catalog.count(*) FROM pandokos.identity_mapping m
           WHERE m.issuer_id = p_issuer AND m.organization_id = pandokos.current_organization_id());
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_issuer_mapping_count(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_issuer_mapping_count(uuid) TO pandokos_admin;

-- Which account an identity is: the tenant (null for an account of the organization) and the mapping.
CREATE FUNCTION pandokos.identity_lookup(p_issuer_id uuid, p_subject text)
    RETURNS TABLE (organization_id uuid, tenant_id uuid, mapping_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
        SELECT m.organization_id, m.tenant_id, m.id FROM pandokos.identity_mapping m
         WHERE m.issuer_id = p_issuer_id AND m.subject = p_subject;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.identity_lookup(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.identity_lookup(uuid, text) TO pandokos_gateway, pandokos_admin;

-- record_token_auth_failure (0008, 0016) accepts the scope of an issuer of an organization: the identity is a tenant's
-- and the row lands in the tenant's log, with the same issuer_scope as in the organization's.
CREATE OR REPLACE FUNCTION pandokos.record_token_auth_failure(p_scope text, p_issuer_id uuid, p_reason text, p_subject text, p_request_id text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_scope IS NULL OR p_scope NOT IN ('tenant', 'platform', 'organization') OR p_issuer_id IS NULL
       OR p_reason IS NULL OR p_reason !~ '^[a-z_]{1,40}$'
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$'
       OR p_subject IS NULL OR pg_catalog.char_length(p_subject) > 255 OR p_subject ~ '[[:cntrl:]]' THEN
        RAISE EXCEPTION 'invalid authentication failure record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES ((SELECT pandokos.current_tenant_id()), 'anonymous', 'auth.failure', 'token_issuer', p_issuer_id::text,
            'failure', p_request_id,
            pg_catalog.jsonb_strip_nulls(pg_catalog.jsonb_build_object(
                'reason', p_reason, 'listener', 'inference', 'issuer_scope', p_scope,
                'subject', NULLIF(p_subject, ''))));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

-- A token that is refused when its identity is no tenant's is recorded in the log of the issuer's organization, or
-- in the platform's for an issuer of the platform; when the identity is a tenant's, record_token_auth_failure
-- records it in the tenant's. An unknown issuer, or one of a deleted organization, writes nothing.
CREATE FUNCTION pandokos.record_organization_token_failure(p_issuer_id uuid, p_reason text, p_subject text,
                                                           p_listener text, p_request_id text) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid;
    v_detail   jsonb;
BEGIN
    IF p_issuer_id IS NULL OR p_reason IS NULL OR p_reason !~ '^[a-z_]{1,40}$'
       OR p_listener IS NULL OR p_listener NOT IN ('inference', 'admin')
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$'
       OR p_subject IS NULL OR pg_catalog.char_length(p_subject) > 255 OR p_subject ~ '[[:cntrl:]]' THEN
        RAISE EXCEPTION 'invalid authentication failure record' USING ERRCODE = 'check_violation';
    END IF;
    v_detail := pg_catalog.jsonb_strip_nulls(pg_catalog.jsonb_build_object(
                    'reason', p_reason, 'listener', p_listener, 'subject', NULLIF(p_subject, '')));
    v_org := (SELECT i.organization_id FROM pandokos.organization_issuer i JOIN pandokos.organization o ON o.id = i.organization_id
               WHERE i.id = p_issuer_id AND o.state <> 'deleted');
    IF v_org IS NOT NULL THEN
        INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, action, resource_type, resource_id,
                                                       outcome, request_id, detail)
        VALUES (v_org, 'anonymous', 'auth.failure', 'token_issuer', p_issuer_id::text, 'failure', p_request_id,
                v_detail || pg_catalog.jsonb_build_object('issuer_scope', 'organization'));
    ELSIF EXISTS (SELECT 1 FROM pandokos.platform_issuer i WHERE i.id = p_issuer_id) THEN
        INSERT INTO pandokos.platform_audit_event (actor_type, action, resource_type, resource_id, outcome, request_id, detail)
        VALUES ('anonymous', 'auth.failure', 'token_issuer', p_issuer_id::text, 'failure', p_request_id,
                v_detail || pg_catalog.jsonb_build_object('issuer_scope', 'platform'));
    ELSE
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN false;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN true;
END
$$;
REVOKE ALL ON FUNCTION pandokos.record_organization_token_failure(uuid, text, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.record_organization_token_failure(uuid, text, text, text, text)
    TO pandokos_gateway, pandokos_admin;

-- 5. Support actions opened by an organization in its tenants: the actor may be a service account, the row
--    names the organization, and "organization" closes it.

ALTER TABLE pandokos.support_action
    DROP CONSTRAINT support_action_actor_type_valid,
    ADD CONSTRAINT support_action_actor_type_valid CHECK (actor_type IN ('platform', 'user', 'service_account'));
ALTER TABLE pandokos.support_action
    DROP CONSTRAINT support_action_closed_by_valid,
    ADD CONSTRAINT support_action_closed_by_valid CHECK (closed_by IN ('', 'platform', 'tenant', 'expiry', 'organization'));
ALTER TABLE pandokos.support_action ADD COLUMN organization_id uuid;

CREATE POLICY support_action_organization_insert ON pandokos.support_action
    FOR INSERT TO pandokos_owner WITH CHECK (organization_id IS NOT NULL);
CREATE POLICY support_action_organization_select ON pandokos.support_action
    FOR SELECT TO pandokos_owner USING (organization_id IS NOT NULL);

-- Opens a support action of the organization of the session in one of its tenants. The row is read and
-- closed in the tenant's session, as the tenant itself reads and ends it.
CREATE FUNCTION pandokos.organization_support_open(p_tenant uuid, p_actor_type text, p_actor_id text, p_actor_name text,
                                                   p_key_id text, p_reason text, p_permissions text[], p_request_id text,
                                                   p_expires_at timestamptz) RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_tenant_check(p_tenant);
    v_id       uuid;
BEGIN
    IF p_actor_type IS NULL OR p_actor_type NOT IN ('user', 'service_account') THEN
        RAISE EXCEPTION 'invalid actor' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.support_action (tenant_id, organization_id, actor_type, actor_id, actor_name, key_id, reason,
                                         permissions, request_id, expires_at)
    VALUES (p_tenant, v_org, p_actor_type, p_actor_id, COALESCE(p_actor_name, ''), COALESCE(p_key_id, ''), p_reason,
            p_permissions, COALESCE(p_request_id, ''), p_expires_at)
    RETURNING id INTO v_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_id;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_support_open(uuid, text, text, text, text, text, text[], text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_support_open(uuid, text, text, text, text, text, text[], text, timestamptz)
    TO pandokos_admin;

-- 6. Conversion of what v0.4 holds (section 5.9 of the sprint). Idempotent; called by this migration, by the
--    worker on every pass, at the start of the administration listener and by `pandokos upgrade complete`.
--    Before the upgrade is complete the issuers of tenants are mirrored: v0.4 instances keep reading their
--    own rows and what they change or remove is followed. Once it is complete the rows of v0.4 are removed,
--    the platform issuers that can become an organization's do, and the users are split.

-- One platform issuer that lists tenants becomes the issuer of their organization when none of them is being
-- deleted, they have one organization, no identity is mapped in two of them and nothing maps it onto a platform
-- account. The mappings keep their identifiers. Owner only.
CREATE FUNCTION pandokos.platform_issuer_move(p_issuer uuid) RETURNS text
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    pi     pandokos.platform_issuer%ROWTYPE;
    v_orgs uuid[];
    v_name text;
    v_prev text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_rows jsonb := '[]'::jsonb;
    t      record;
BEGIN
    SELECT * INTO pi FROM pandokos.platform_issuer x WHERE x.id = p_issuer FOR UPDATE;
    IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = p_issuer) THEN
        RETURN 'not_legacy';
    END IF;
    IF EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt JOIN pandokos.tenant_closed x ON x.tenant_id = pt.tenant_id
                WHERE pt.issuer_id = p_issuer) THEN
        RETURN 'tenant_closing';
    END IF;
    IF EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt
                WHERE pt.issuer_id = p_issuer
                  AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = pt.tenant_id)) THEN
        RETURN 'tenant_without_organization';
    END IF;
    SELECT pg_catalog.array_agg(DISTINCT l.organization_id) INTO v_orgs
      FROM pandokos.platform_issuer_tenant pt JOIN pandokos.organization_tenant l ON l.tenant_id = pt.tenant_id
     WHERE pt.issuer_id = p_issuer;
    IF pg_catalog.cardinality(v_orgs) <> 1 THEN
        RETURN 'several_organizations';
    END IF;
    IF EXISTS (SELECT 1 FROM pandokos.platform_subject_mapping m WHERE m.issuer_id = p_issuer) THEN
        RETURN 'has_platform_mappings';
    END IF;
    v_name := pi.name;
    IF EXISTS (SELECT 1 FROM pandokos.organization_issuer o WHERE o.organization_id = v_orgs[1] AND o.name = v_name) THEN
        v_name := pg_catalog.left(pi.name, 54) || '-' || pg_catalog.right(pi.id::text, 8);
    END IF;
    -- The mappings are read tenant by tenant; the row of the platform issuer then goes, with its tenant
    -- list, its mappings and its directory row, and the organization's rows take their place. What refers to a
    -- mapping is checked once the identity with its identifier is in place, at the end.
    FOR t IN SELECT pt.tenant_id FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = p_issuer LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
        v_rows := v_rows || COALESCE((SELECT pg_catalog.jsonb_agg(pg_catalog.jsonb_build_object(
                                 'id', m.id, 'subject', m.subject, 'tenant_id', m.tenant_id,
                                 'service_account_id', m.service_account_id, 'description', m.description))
                                        FROM pandokos.subject_mapping m WHERE m.platform_issuer_id = p_issuer), '[]'::jsonb);
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
    IF EXISTS (SELECT 1 FROM pg_catalog.jsonb_array_elements(v_rows) e GROUP BY e ->> 'subject' HAVING pg_catalog.count(*) > 1) THEN
        RETURN 'identity_in_several_tenants';
    END IF;
    -- Callers must not rely on deferred constraints across this call: the pair acts on every deferrable constraint
    -- of the transaction and leaves it in immediate mode (the kernel cannot name the module's constraint).
    SET CONSTRAINTS ALL DEFERRED;
    DELETE FROM pandokos.platform_issuer x WHERE x.id = p_issuer;
    INSERT INTO pandokos.organization_issuer (organization_id, id, name, description, issuer, audience, jwks_uri, algorithms,
                                              subject_claim, required_claims, enabled, require_certificate_binding,
                                              client_certificate_authorities)
    VALUES (v_orgs[1], pi.id, v_name, pi.description, pi.issuer, pi.audience, pi.jwks_uri, pi.algorithms, pi.subject_claim,
            pi.required_claims, pi.enabled, pi.require_certificate_binding, pi.client_certificate_authorities);
    INSERT INTO pandokos.identity_mapping (organization_id, id, issuer_id, subject, tenant_id, service_account_id, description)
    SELECT v_orgs[1], x.id, pi.id, x.subject, x.tenant_id, x.service_account_id, x.description
      FROM pg_catalog.jsonb_to_recordset(v_rows) AS x(id uuid, subject text, tenant_id uuid, service_account_id uuid, description text);
    SET CONSTRAINTS ALL IMMEDIATE;
    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type, resource_id,
                                                   outcome, detail)
    VALUES (v_orgs[1], 'host', 'upgrade', 'organization_issuer.convert', 'token_issuer', pi.id::text, 'success',
            pg_catalog.jsonb_build_object('name', v_name, 'from', 'platform_issuer', 'mappings', pg_catalog.jsonb_array_length(v_rows)));
    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
    VALUES ('host', 'upgrade', 'platform_issuer.convert', 'platform_issuer', pi.id::text, 'success',
            pg_catalog.jsonb_build_object('name', pi.name, 'organization_id', v_orgs[1]::text));
    RETURN 'converted';
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_issuer_move(uuid) FROM PUBLIC;

-- The same for the platform (convertPlatformIssuer): the answer says why an issuer stays as it is.
CREATE FUNCTION pandokos.platform_issuer_convert(p_issuer uuid) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_out      text;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'platform_issuer_convert needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 22) THEN
        RAISE EXCEPTION 'the upgrade is not complete' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'upgrade_pending';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.identity_convert', 0));
    v_out := pandokos.platform_issuer_move(p_issuer);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_out;
END
$$;
REVOKE ALL ON FUNCTION pandokos.platform_issuer_convert(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.platform_issuer_convert(uuid) TO pandokos_admin;

-- 7. People of an organization. A user of an organization is a row of app_user (so memberships, sessions and
--    audit actors are what they are for every user) that organization_user places in one organization; its
--    local account is in organization_local_account, where a username is unique within the organization.

CREATE TABLE pandokos.organization_user (
    organization_id uuid        NOT NULL,
    user_id         uuid        NOT NULL,
    roles           text[]      NOT NULL DEFAULT '{}'::text[],
    split_from      uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_user_pkey PRIMARY KEY (organization_id, user_id),
    CONSTRAINT organization_user_user_key UNIQUE (user_id),
    CONSTRAINT organization_user_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_user_user_fkey FOREIGN KEY (user_id) REFERENCES pandokos.app_user (id),
    CONSTRAINT organization_user_split_key UNIQUE (organization_id, split_from),
    CONSTRAINT organization_user_roles_valid CHECK (
        roles <@ ARRAY['organization-admin', 'organization-auditor', 'organization-billing']::text[])
);
CREATE TABLE pandokos.organization_local_account (
    organization_id     uuid        NOT NULL,
    user_id             uuid        NOT NULL,
    username            text        NOT NULL,
    password_hash       text        NOT NULL,
    must_change         boolean     NOT NULL DEFAULT true,
    password_changed_at timestamptz NOT NULL DEFAULT now(),
    password_expires_at timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_local_account_pkey PRIMARY KEY (user_id),
    CONSTRAINT organization_local_account_user_fkey FOREIGN KEY (organization_id, user_id)
        REFERENCES pandokos.organization_user (organization_id, user_id) ON DELETE CASCADE,
    CONSTRAINT organization_local_account_username_key UNIQUE (organization_id, username),
    CONSTRAINT organization_local_account_username_format CHECK (username ~ '^[a-z0-9][a-z0-9._@+-]{1,62}[a-z0-9]$'),
    CONSTRAINT organization_local_account_password_hash_format CHECK (
        password_hash ~ '^\$argon2id\$v=19\$m=[0-9]{1,8},t=[0-9]{1,3},p=[0-9]{1,3}\$[A-Za-z0-9+/]{22,86}\$[A-Za-z0-9+/]{43,86}$'),
    CONSTRAINT organization_local_account_expiry_only_generated CHECK (must_change OR password_expires_at IS NULL)
);
CREATE FUNCTION pandokos.organization_user_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.created_at := now();
        NEW.updated_at := now();
        RETURN NEW;
    END IF;
    IF NEW.user_id <> OLD.user_id OR NEW.organization_id <> OLD.organization_id THEN
        RAISE EXCEPTION 'user_id and organization_id are immutable' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := OLD.created_at;
    NEW.updated_at := now();
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_user_guard() FROM PUBLIC;
CREATE TRIGGER organization_user_guard BEFORE INSERT OR UPDATE ON pandokos.organization_user
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_user_guard();
CREATE TRIGGER organization_local_account_guard BEFORE INSERT OR UPDATE ON pandokos.organization_local_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.organization_user_guard();

ALTER TABLE pandokos.organization_user ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_user FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_local_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.organization_local_account FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_user_owner ON pandokos.organization_user FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_user
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
-- Sign-in and sessions run in the platform scope, as for every user: they read which organization a user is of.
CREATE POLICY organization_user_platform_select ON pandokos.organization_user
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY organization_local_account_owner ON pandokos.organization_local_account
    FOR ALL TO pandokos_owner USING (true) WITH CHECK (true);
CREATE POLICY organization_isolation ON pandokos.organization_local_account
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));
-- Sign-in verifies and a person changes the own password in the platform scope, as with local_account.
CREATE POLICY organization_local_account_platform ON pandokos.organization_local_account
    FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
GRANT SELECT ON pandokos.organization_user, pandokos.organization_local_account TO pandokos_admin;
GRANT UPDATE (roles) ON pandokos.organization_user TO pandokos_admin;
GRANT INSERT (organization_id, user_id, username, password_hash, must_change, password_expires_at)
    ON pandokos.organization_local_account TO pandokos_admin;
GRANT UPDATE (password_hash, must_change, password_changed_at, password_expires_at)
    ON pandokos.organization_local_account TO pandokos_admin;

-- The owner's functions below write users of organizations, read platform roles, end sessions and clear a
-- lock: tables of v0.4 that have no such policy for the owner.
CREATE POLICY app_user_identity ON pandokos.app_user FOR ALL TO pandokos_owner USING (true) WITH CHECK (tenant_id IS NULL);
CREATE POLICY platform_role_assignment_identity ON pandokos.platform_role_assignment FOR SELECT TO pandokos_owner USING (true);
CREATE POLICY user_session_identity ON pandokos.user_session FOR DELETE TO pandokos_owner USING (true);
CREATE POLICY signin_throttle_identity ON pandokos.signin_throttle FOR DELETE TO pandokos_owner USING (true);
-- A DELETE with a WHERE clause reads the rows, which a policy for SELECT must allow.
CREATE POLICY user_session_identity_select ON pandokos.user_session FOR SELECT TO pandokos_owner USING (true);
CREATE POLICY signin_throttle_identity_select ON pandokos.signin_throttle FOR SELECT TO pandokos_owner USING (true);

-- The organization a function below acts for: the one of an organization session, or p_organization in the
-- platform scope (the first administrator of an organization, ORG-05).
CREATE FUNCTION pandokos.organization_user_scope(p_organization uuid) RETURNS uuid
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF pandokos.organization_scope() AND (p_organization IS NULL OR p_organization = pandokos.current_organization_id()) THEN
        RETURN pandokos.current_organization_id();
    END IF;
    IF pandokos.platform_scope() AND p_organization IS NOT NULL THEN
        RETURN p_organization;
    END IF;
    RAISE EXCEPTION 'the organization scope is required' USING ERRCODE = 'insufficient_privilege';
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_user_scope(uuid) FROM PUBLIC;

CREATE FUNCTION pandokos.organization_user_create(p_organization uuid, p_display_name text, p_email text, p_roles text[])
    RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(p_organization);
    v_user     uuid;
BEGIN
    PERFORM 1 FROM pandokos.organization o WHERE o.id = v_org AND o.state = 'active' FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the organization is not active' USING ERRCODE = 'object_not_in_prerequisite_state',
            CONSTRAINT = 'organization_active';
    END IF;
    INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name, email)
    VALUES ('local', NULL, COALESCE(p_display_name, ''), COALESCE(p_email, '')) RETURNING id INTO v_user;
    INSERT INTO pandokos.organization_user (organization_id, user_id, roles) VALUES (v_org, v_user, COALESCE(p_roles, '{}'));
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_user;
END
$$;

-- Changes what is given (null keeps); disabling ends the sessions of the user. Returns the previous state.
CREATE FUNCTION pandokos.organization_user_update(p_user uuid, p_display_name text, p_email text, p_state text) RETURNS text
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
    v_state    text;
BEGIN
    SELECT u.state INTO v_state FROM pandokos.app_user u JOIN pandokos.organization_user ou ON ou.user_id = u.id
     WHERE u.id = p_user AND ou.organization_id = v_org FOR UPDATE OF u;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the organization has no such user' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_user_unknown';
    END IF;
    UPDATE pandokos.app_user SET display_name = COALESCE(p_display_name, display_name), email = COALESCE(p_email, email),
                                 state = COALESCE(p_state, state)
     WHERE id = p_user;
    IF p_state = 'disabled' THEN
        DELETE FROM pandokos.user_session s WHERE s.user_id = p_user;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_state;
END
$$;

-- Ends the sessions of a user of the organization and, with p_throttle_key, clears its sign-in lock.
CREATE FUNCTION pandokos.organization_user_release(p_user uuid, p_sessions boolean, p_throttle_key bytea) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
    n          integer := 0;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = p_user AND ou.organization_id = v_org) THEN
        RAISE EXCEPTION 'the organization has no such user' USING ERRCODE = 'no_data_found', CONSTRAINT = 'organization_user_unknown';
    END IF;
    IF p_sessions THEN
        DELETE FROM pandokos.user_session s WHERE s.user_id = p_user;
        GET DIAGNOSTICS n = ROW_COUNT;
    END IF;
    IF p_throttle_key IS NOT NULL THEN
        DELETE FROM pandokos.signin_throttle t WHERE t.key = p_throttle_key AND t.kind = 'account';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

-- The users of the organization of the session: metadata, never a password hash.
CREATE FUNCTION pandokos.organization_users(p_user uuid, p_after uuid, p_limit integer)
    RETURNS TABLE (id uuid, display_name text, email text, state text, state_changed_at timestamptz, roles text[],
                   username text, must_change boolean, password_expires_at timestamptz, split boolean,
                   created_at timestamptz, updated_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
BEGIN
    RETURN QUERY
    SELECT u.id, u.display_name, u.email, u.state, u.state_changed_at, ou.roles, a.username, a.must_change,
           a.password_expires_at, ou.split_from IS NOT NULL, u.created_at, GREATEST(u.updated_at, ou.updated_at)
      FROM pandokos.organization_user ou
      JOIN pandokos.app_user u ON u.id = ou.user_id
      LEFT JOIN pandokos.organization_local_account a ON a.user_id = ou.user_id
     WHERE ou.organization_id = v_org AND (p_user IS NULL OR u.id = p_user) AND (p_after IS NULL OR u.id > p_after)
     ORDER BY u.id LIMIT LEAST(GREATEST(COALESCE(p_limit, 50), 1), 200);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

-- The tenants of the organization in which a user of it is a member (identifiers only).
CREATE FUNCTION pandokos.organization_user_tenants(p_user uuid) RETURNS SETOF uuid
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_org      uuid := pandokos.organization_user_scope(NULL);
BEGIN
    RETURN QUERY
    SELECT d.tenant_id FROM pandokos.membership_directory d
      JOIN pandokos.organization_user ou ON ou.user_id = d.user_id
      JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id AND l.organization_id = ou.organization_id
     WHERE d.user_id = p_user AND ou.organization_id = v_org ORDER BY d.tenant_id;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_user_create(uuid, text, text, text[]) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_user_update(uuid, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_user_release(uuid, boolean, bytea) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_users(uuid, uuid, integer) FROM PUBLIC;
REVOKE ALL ON FUNCTION pandokos.organization_user_tenants(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_user_create(uuid, text, text, text[]) TO pandokos_admin;
GRANT EXECUTE ON FUNCTION pandokos.organization_user_update(uuid, text, text, text) TO pandokos_admin;
GRANT EXECUTE ON FUNCTION pandokos.organization_user_release(uuid, boolean, bytea) TO pandokos_admin;
GRANT EXECUTE ON FUNCTION pandokos.organization_users(uuid, uuid, integer) TO pandokos_admin;
GRANT EXECUTE ON FUNCTION pandokos.organization_user_tenants(uuid) TO pandokos_admin;

-- A user of an organization is a member of tenants of that organization only (ORG-15). The body of migration
-- 0016 with that rule added.
CREATE OR REPLACE FUNCTION pandokos.membership_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    home       uuid;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.user_id <> OLD.user_id THEN
            RAISE EXCEPTION 'user_id of a membership is immutable' USING ERRCODE = 'check_violation';
        END IF;
        PERFORM pandokos.definer_settings_restore(v_settings);
        RETURN NEW;
    END IF;
    SELECT u.tenant_id INTO home FROM pandokos.app_user u WHERE u.id = NEW.user_id;
    IF home IS NOT NULL AND home <> NEW.tenant_id THEN
        RAISE EXCEPTION 'a user managed by a tenant is a member of that tenant only' USING ERRCODE = 'check_violation';
    END IF;
    IF EXISTS (SELECT 1 FROM pandokos.organization_user ou
                WHERE ou.user_id = NEW.user_id
                  AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                   WHERE l.tenant_id = NEW.tenant_id AND l.organization_id = ou.organization_id)) THEN
        RAISE EXCEPTION 'a user of an organization is a member of its tenants only' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN NEW;
END
$$;

-- 8. The conversion.

CREATE FUNCTION pandokos.identity_convert() RETURNS jsonb
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_done     boolean;
    t          record;
    i          pandokos.trusted_issuer%ROWTYPE;
    p          record;
    u          record;
    o          record;
    v_name     text;
    v_new      uuid;
    n_issuers  integer := 0;
    n_platform integer := 0;
    n_users    integer := 0;
    n_failed   integer := 0;
    n_saved    integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'identity_convert needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.identity_convert', 0));
    v_done := EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 22);

    -- What a v0.4 instance removed goes first, for every tenant a mirror names (one being deleted or released
    -- included): a mapping without its row of v0.4, an issuer without its row, with another pair or of a tenant
    -- that left the organization, with its mappings. A row made again with the same subject, name or pair then
    -- finds its place free.
    FOR t IN SELECT DISTINCT x.legacy_tenant_id AS tenant_id FROM pandokos.organization_issuer x
              WHERE x.legacy_source = 'tenant' ORDER BY 1 LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
        DELETE FROM pandokos.identity_mapping m
         WHERE m.legacy AND m.tenant_id = t.tenant_id
           AND NOT EXISTS (SELECT 1 FROM pandokos.subject_mapping s WHERE s.id = m.id AND s.trusted_issuer_id = m.issuer_id);
        DELETE FROM pandokos.organization_issuer x
         WHERE x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id
           AND (NOT EXISTS (SELECT 1 FROM pandokos.trusted_issuer s WHERE s.id = x.id AND s.issuer = x.issuer AND s.audience = x.audience)
                OR NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                                WHERE l.tenant_id = t.tenant_id AND l.organization_id = x.organization_id));
    END LOOP;

    -- Tenant issuers: mirrored into the tenant's organization under the same identifiers; then, once the
    -- upgrade is complete, the rows of v0.4 go and the organization's rows stand on their own. A row that
    -- cannot be mirrored is skipped: identity_legacy lists it. Each tenant is converted in a subtransaction: one
    -- that raises is rolled back and counted (failed_tenants), and the others go on.
    FOR t IN SELECT l.tenant_id, l.organization_id FROM pandokos.organization_tenant l
              WHERE NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = l.tenant_id) ORDER BY l.tenant_id LOOP
      n_saved := n_issuers;
      BEGIN
        PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
        IF v_done THEN
            -- The rows of v0.4 are locked as platform_issuer_move locks its issuer, so that a v0.4 instance cannot
            -- change one between the copy of its mappings and its removal.
            PERFORM 1 FROM pandokos.trusted_issuer x WHERE x.tenant_id = t.tenant_id ORDER BY x.id FOR UPDATE;
        END IF;
        FOR i IN SELECT * FROM pandokos.trusted_issuer x WHERE x.tenant_id = t.tenant_id ORDER BY x.id LOOP
            IF NOT EXISTS (SELECT 1 FROM pandokos.organization_issuer x WHERE x.id = i.id) THEN
                v_name := i.name;
                IF EXISTS (SELECT 1 FROM pandokos.organization_issuer x WHERE x.organization_id = t.organization_id AND x.name = v_name) THEN
                    v_name := pg_catalog.left(i.name, 54) || '-' || pg_catalog.right(i.id::text, 8);
                END IF;
                INSERT INTO pandokos.organization_issuer (organization_id, id, name, description, issuer, audience, jwks_uri,
                        algorithms, subject_claim, required_claims, enabled, require_certificate_binding,
                        client_certificate_authorities, legacy_source, legacy_tenant_id)
                VALUES (t.organization_id, i.id, v_name, i.description, i.issuer, i.audience, i.jwks_uri, i.algorithms,
                        i.subject_claim, i.required_claims, i.enabled, i.require_certificate_binding,
                        i.client_certificate_authorities, 'tenant', t.tenant_id)
                ON CONFLICT DO NOTHING;
                IF FOUND THEN
                    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type,
                                                                   resource_id, outcome, detail)
                    VALUES (t.organization_id, 'host', 'upgrade', 'organization_issuer.convert', 'token_issuer', i.id::text, 'success',
                            pg_catalog.jsonb_build_object('name', v_name, 'from', 'tenant_issuer', 'tenant_id', t.tenant_id::text));
                    n_issuers := n_issuers + 1;
                END IF;
            ELSE
                UPDATE pandokos.organization_issuer x
                   SET description = i.description, jwks_uri = i.jwks_uri, algorithms = i.algorithms,
                       subject_claim = i.subject_claim, required_claims = i.required_claims, enabled = i.enabled,
                       require_certificate_binding = i.require_certificate_binding,
                       client_certificate_authorities = i.client_certificate_authorities
                 WHERE x.id = i.id AND x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id
                   AND (x.description, x.jwks_uri, x.algorithms, x.subject_claim, x.required_claims, x.enabled,
                        x.require_certificate_binding, x.client_certificate_authorities)
                       IS DISTINCT FROM (i.description, i.jwks_uri, i.algorithms, i.subject_claim, i.required_claims, i.enabled,
                                         i.require_certificate_binding, i.client_certificate_authorities);
            END IF;
            INSERT INTO pandokos.identity_mapping (organization_id, id, issuer_id, subject, tenant_id, service_account_id,
                                                   description, legacy)
            SELECT t.organization_id, m.id, i.id, m.subject, m.tenant_id, m.service_account_id, m.description, true
              FROM pandokos.subject_mapping m
             WHERE m.trusted_issuer_id = i.id
               AND EXISTS (SELECT 1 FROM pandokos.organization_issuer x
                            WHERE x.id = i.id AND x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id)
            ON CONFLICT DO NOTHING;
        END LOOP;
        IF v_done THEN
            -- An issuer of v0.4 goes once it and each of its mappings are mirrored; the others stay legacy. What
            -- refers to a mapping is checked once its identity is no longer a mirror, at the end.
            -- Callers must not rely on deferred constraints across this call: the pair acts on every deferrable
            -- constraint of the transaction and leaves it in immediate mode (the kernel cannot name the module's constraint).
            SET CONSTRAINTS ALL DEFERRED;
            DELETE FROM pandokos.trusted_issuer x
             WHERE x.tenant_id = t.tenant_id
               AND EXISTS (SELECT 1 FROM pandokos.organization_issuer oi
                            WHERE oi.id = x.id AND oi.legacy_source = 'tenant' AND oi.legacy_tenant_id = t.tenant_id)
               AND NOT EXISTS (SELECT 1 FROM pandokos.subject_mapping sm
                                WHERE sm.trusted_issuer_id = x.id
                                  AND NOT EXISTS (SELECT 1 FROM pandokos.identity_mapping m
                                                   WHERE m.id = sm.id AND m.tenant_id = sm.tenant_id AND m.issuer_id = x.id));
            UPDATE pandokos.identity_mapping m SET legacy = false
             WHERE m.legacy AND m.tenant_id = t.tenant_id
               AND NOT EXISTS (SELECT 1 FROM pandokos.trusted_issuer x WHERE x.id = m.issuer_id);
            SET CONSTRAINTS ALL IMMEDIATE;
            UPDATE pandokos.organization_issuer x SET legacy_source = NULL, legacy_tenant_id = NULL
             WHERE x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id
               AND NOT EXISTS (SELECT 1 FROM pandokos.trusted_issuer s WHERE s.id = x.id);
        END IF;
      EXCEPTION WHEN OTHERS THEN
        -- Rolled back with the subtransaction: the tenant keeps what it had; an issuer that was not mirrored yet
        -- is listed by identity_legacy as mirror_conflict, and the pass counts the tenant.
        SET CONSTRAINTS ALL IMMEDIATE;
        n_issuers := n_saved;
        n_failed := n_failed + 1;
      END;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);

    IF v_done THEN
        -- Platform issuers that can become an organization's.
        FOR p IN SELECT x.id FROM pandokos.platform_issuer x
                  WHERE EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = x.id) ORDER BY x.id LOOP
            IF pandokos.platform_issuer_move(p.id) = 'converted' THEN
                n_platform := n_platform + 1;
            END IF;
        END LOOP;

        -- Users that the platform manages, with a local account and memberships (O-4): one user per
        -- organization with the same username and password hash and the memberships there, in the tenants
        -- that are not being deleted; the memberships of the original go, and it is disabled once it has none
        -- unless it holds a platform role. An organization that holds the username already gets no user
        -- (identity_legacy lists it) and the memberships there stay with the original.
        FOR u IN SELECT au.id, au.display_name, au.email, au.state, a.username, a.password_hash, a.must_change,
                        a.password_changed_at, a.password_expires_at
                   FROM pandokos.app_user au JOIN pandokos.local_account a ON a.user_id = au.id
                  WHERE au.tenant_id IS NULL AND au.sign_in = 'local'
                    AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
                    AND EXISTS (SELECT 1 FROM pandokos.membership_directory d WHERE d.user_id = au.id)
                  ORDER BY au.id LOOP
            FOR o IN SELECT DISTINCT l.organization_id FROM pandokos.membership_directory d
                       JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id
                      WHERE d.user_id = u.id
                        AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id) ORDER BY 1 LOOP
                SELECT ou.user_id INTO v_new FROM pandokos.organization_user ou
                 WHERE ou.organization_id = o.organization_id AND ou.split_from = u.id;
                IF NOT FOUND THEN
                    IF EXISTS (SELECT 1 FROM pandokos.organization_local_account x
                                WHERE x.organization_id = o.organization_id AND x.username = u.username) THEN
                        CONTINUE;
                    END IF;
                    INSERT INTO pandokos.app_user (sign_in, tenant_id, display_name, email, state)
                    VALUES ('local', NULL, u.display_name, u.email, u.state) RETURNING id INTO v_new;
                    INSERT INTO pandokos.organization_user (organization_id, user_id, split_from) VALUES (o.organization_id, v_new, u.id);
                    INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash, must_change,
                                                                    password_changed_at, password_expires_at)
                    VALUES (o.organization_id, v_new, u.username, u.password_hash, u.must_change, u.password_changed_at,
                            u.password_expires_at);
                    INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, actor_name, action, resource_type,
                                                                   resource_id, outcome, detail)
                    VALUES (o.organization_id, 'host', 'upgrade', 'organization_user.split', 'user', v_new::text, 'success',
                            pg_catalog.jsonb_build_object('username', u.username, 'from_user_id', u.id::text));
                    n_users := n_users + 1;
                END IF;
                FOR t IN SELECT d.tenant_id FROM pandokos.membership_directory d
                           JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id
                          WHERE d.user_id = u.id AND l.organization_id = o.organization_id
                            AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id) LOOP
                    PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
                    INSERT INTO pandokos.membership (tenant_id, user_id, source)
                    SELECT m.tenant_id, v_new, m.source FROM pandokos.membership m WHERE m.user_id = u.id
                    ON CONFLICT ON CONSTRAINT membership_user_key DO NOTHING;
                    INSERT INTO pandokos.membership_role (tenant_id, user_id, role, source)
                    SELECT r.tenant_id, v_new, r.role, r.source FROM pandokos.membership_role r WHERE r.user_id = u.id
                    ON CONFLICT ON CONSTRAINT membership_role_key DO NOTHING;
                    DELETE FROM pandokos.membership m WHERE m.user_id = u.id;
                END LOOP;
            END LOOP;
            PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
            IF NOT EXISTS (SELECT 1 FROM pandokos.membership_directory d WHERE d.user_id = u.id)
               AND NOT EXISTS (SELECT 1 FROM pandokos.platform_role_assignment r WHERE r.user_id = u.id) THEN
                -- Only in the pass that removed its last membership: a user that is selected only while it holds
                -- memberships is never disabled later, whatever happens to its platform role.
                UPDATE pandokos.app_user SET state = 'disabled' WHERE id = u.id AND state <> 'disabled';
                IF FOUND THEN
                    INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, resource_id, outcome, detail)
                    VALUES ('host', 'upgrade', 'identity.split_disable', 'user', u.id::text, 'success',
                            pg_catalog.jsonb_build_object('username', u.username));
                END IF;
                DELETE FROM pandokos.user_session s WHERE s.user_id = u.id;
            END IF;
        END LOOP;
    END IF;

    IF n_issuers + n_platform + n_users > 0 THEN
        INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome, detail)
        VALUES ('host', 'upgrade', 'identity.convert', 'identity', 'success',
                pg_catalog.jsonb_build_object('tenant_issuers', n_issuers, 'platform_issuers', n_platform, 'users', n_users));
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN pg_catalog.jsonb_build_object('complete', v_done, 'tenant_issuers', n_issuers, 'platform_issuers', n_platform,
                                         'users', n_users, 'failed_tenants', n_failed);
END
$$;
REVOKE ALL ON FUNCTION pandokos.identity_convert() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.identity_convert() TO pandokos_admin, pandokos_worker;

-- The users that the split has still to move (`pandokos upgrade status`): the selection of identity_convert, which the
-- admin role cannot read through the row-level security of the memberships. Platform scope.
CREATE FUNCTION pandokos.identity_split_pending() RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_n        integer;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'identity_split_pending needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    SELECT pg_catalog.count(*)::integer INTO v_n
      FROM pandokos.app_user au JOIN pandokos.local_account a ON a.user_id = au.id
     WHERE au.tenant_id IS NULL AND au.sign_in = 'local'
       AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
       AND EXISTS (SELECT 1 FROM pandokos.membership_directory d
                     JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id
                    WHERE d.user_id = au.id
                      AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id));
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_n;
END
$$;
REVOKE ALL ON FUNCTION pandokos.identity_split_pending() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.identity_split_pending() TO pandokos_admin;

-- What stays of the model of v0.4, for the operator (ORG-28): platform issuers that still list tenants, with
-- the reason; the identities of such an issuer that are mapped in more than one tenant; and the number of
-- federated users of the platform that are still members of tenants.
CREATE FUNCTION pandokos.identity_legacy()
    RETURNS TABLE (kind text, issuer_id uuid, issuer_name text, subject text, tenants bigint, organizations bigint, reason text)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_done     boolean := EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 22);
    v_rows     jsonb := '[]'::jsonb;
    p          record;
    t          record;
    r          record;
BEGIN
    IF NOT pandokos.platform_scope() THEN
        RAISE EXCEPTION 'identity_legacy needs the platform scope' USING ERRCODE = 'insufficient_privilege';
    END IF;
    FOR p IN SELECT x.id, x.name,
                    (SELECT pg_catalog.count(*) FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = x.id) AS tenants,
                    (SELECT pg_catalog.count(DISTINCT l.organization_id) FROM pandokos.platform_issuer_tenant pt
                       JOIN pandokos.organization_tenant l ON l.tenant_id = pt.tenant_id WHERE pt.issuer_id = x.id) AS orgs
               FROM pandokos.platform_issuer x
              WHERE EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = x.id) ORDER BY x.name LOOP
        kind := 'platform_issuer'; issuer_id := p.id; issuer_name := p.name; subject := ''; tenants := p.tenants;
        organizations := p.orgs;
        reason := CASE WHEN EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt JOIN pandokos.tenant_closed x ON x.tenant_id = pt.tenant_id
                                     WHERE pt.issuer_id = p.id) THEN 'tenant_closing'
                       WHEN EXISTS (SELECT 1 FROM pandokos.platform_issuer_tenant pt
                                     WHERE pt.issuer_id = p.id
                                       AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = pt.tenant_id))
                            THEN 'tenant_without_organization'
                       WHEN p.orgs > 1 THEN 'several_organizations'
                       WHEN EXISTS (SELECT 1 FROM pandokos.platform_subject_mapping m WHERE m.issuer_id = p.id) THEN 'has_platform_mappings'
                       ELSE 'pending' END;
        v_rows := '[]'::jsonb;
        FOR t IN SELECT pt.tenant_id FROM pandokos.platform_issuer_tenant pt WHERE pt.issuer_id = p.id LOOP
            PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
            v_rows := v_rows || COALESCE((SELECT pg_catalog.jsonb_agg(m.subject) FROM pandokos.subject_mapping m
                                           WHERE m.platform_issuer_id = p.id), '[]'::jsonb);
        END LOOP;
        PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
        IF reason = 'pending' AND EXISTS (SELECT 1 FROM pg_catalog.jsonb_array_elements_text(v_rows) e GROUP BY e HAVING pg_catalog.count(*) > 1) THEN
            reason := 'identity_in_several_tenants';
        END IF;
        RETURN NEXT;
        FOR subject, tenants IN SELECT e, pg_catalog.count(*) FROM pg_catalog.jsonb_array_elements_text(v_rows) e
                                 GROUP BY e HAVING pg_catalog.count(*) > 1 ORDER BY e LOOP
            kind := 'identity'; reason := 'several_tenants'; organizations := NULL;
            RETURN NEXT;
        END LOOP;
    END LOOP;

    -- Tenant issuers that stay mirrored: the tenant is being deleted, or an issuer or a mapping of v0.4 found its
    -- place taken (mirror_conflict, also before the completion); once it is complete, the others are pending.
    FOR t IN SELECT l.tenant_id, l.organization_id,
                    EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = l.tenant_id) AS closing
               FROM pandokos.organization_tenant l ORDER BY l.tenant_id LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t.tenant_id::text, true);
        FOR r IN SELECT s.id, s.name,
                        EXISTS (SELECT 1 FROM pandokos.organization_issuer x
                                 WHERE x.id = s.id AND x.legacy_source = 'tenant' AND x.legacy_tenant_id = t.tenant_id) AS mirrored
                   FROM pandokos.trusted_issuer s WHERE s.tenant_id = t.tenant_id ORDER BY s.name LOOP
            kind := 'tenant_issuer'; issuer_id := r.id; issuer_name := r.name; subject := ''; tenants := 1; organizations := 1;
            reason := CASE WHEN t.closing THEN 'tenant_closing'
                           WHEN NOT r.mirrored OR EXISTS (SELECT 1 FROM pandokos.subject_mapping sm
                                                           WHERE sm.trusted_issuer_id = r.id
                                                             AND NOT EXISTS (SELECT 1 FROM pandokos.identity_mapping m
                                                                              WHERE m.id = sm.id AND m.tenant_id = sm.tenant_id))
                                THEN 'mirror_conflict'
                           WHEN v_done THEN 'pending' END;
            IF reason IS NOT NULL THEN
                RETURN NEXT;
            END IF;
            IF r.mirrored AND NOT t.closing THEN
                FOR subject IN SELECT sm.subject FROM pandokos.subject_mapping sm
                                WHERE sm.trusted_issuer_id = r.id
                                  AND NOT EXISTS (SELECT 1 FROM pandokos.identity_mapping m WHERE m.id = sm.id AND m.tenant_id = sm.tenant_id)
                                ORDER BY sm.subject LOOP
                    kind := 'identity'; reason := 'mirror_conflict';
                    RETURN NEXT;
                END LOOP;
            END IF;
        END LOOP;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);

    -- Users of the platform that the split leaves in an organization which holds their username already.
    FOR r IN SELECT a.username, l.organization_id, pg_catalog.count(*) AS n
               FROM pandokos.app_user au
               JOIN pandokos.local_account a ON a.user_id = au.id
               JOIN pandokos.membership_directory d ON d.user_id = au.id
               JOIN pandokos.organization_tenant l ON l.tenant_id = d.tenant_id
              WHERE au.tenant_id IS NULL AND au.sign_in = 'local'
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou
                                 WHERE ou.organization_id = l.organization_id AND ou.split_from = au.id)
                AND EXISTS (SELECT 1 FROM pandokos.organization_local_account x
                             WHERE x.organization_id = l.organization_id AND x.username = a.username)
              GROUP BY a.username, l.organization_id ORDER BY a.username, l.organization_id LOOP
        kind := 'user'; issuer_id := NULL; issuer_name := ''; subject := r.username; tenants := r.n; organizations := 1;
        reason := 'username_taken';
        RETURN NEXT;
    END LOOP;

    kind := 'federated_users'; issuer_id := NULL; issuer_name := ''; subject := ''; organizations := NULL; reason := 'platform_provider';
    tenants := (SELECT pg_catalog.count(DISTINCT d.user_id) FROM pandokos.membership_directory d
                  JOIN pandokos.app_user au ON au.id = d.user_id WHERE au.sign_in = 'oidc');
    IF tenants > 0 THEN
        RETURN NEXT;
    END IF;
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.identity_legacy() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.identity_legacy() TO pandokos_admin, pandokos_worker;

-- 9. Erasure. The identities of an organization go with it; the mappings onto the accounts of a tenant go
--    with its accounts (identity_mapping_service_account_fkey), and the issuers that mirror its issuers of
--    v0.4 with the next pass of identity_convert. tenant_residue is the body of migration 0020 with
--    identity_mapping.

CREATE OR REPLACE FUNCTION pandokos.tenant_residue() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
    tab text;
BEGIN
    FOREACH tab IN ARRAY ARRAY['limit_rule', 'identity_mapping', 'subject_mapping', 'trusted_issuer', 'issuer_directory',
                               'platform_issuer_tenant',
                               'virtual_key', 'virtual_key_directory', 'role_assignment', 'idempotency_key', 'support_action',
                               'membership_role', 'membership', 'membership_directory', 'app_user', 'service_account',
                               'tenant_role', 'outbox_dead_letter', 'event_destination', 'event_destination_directory',
                               'tenant_data_key', 'provider_credential', 'platform_limit_rule',
                               'model_tenant_grant', 'tenant_model_restriction', 'metadata_key_policy', 'tenant_price_rate',
                               'tenant_price_version', 'limit_event', 'usage_rollup', 'usage_rollup_state',
                               'outbox_event', 'outbox_stream'] LOOP
        EXECUTE pg_catalog.format('SELECT pg_catalog.count(*) FROM pandokos.%I x WHERE x.tenant_id = $1', tab) INTO n USING t;
        IF n > 0 THEN
            out := out || pg_catalog.jsonb_build_object(tab, n);
        END IF;
    END LOOP;
    RETURN out;
END
$$;

-- The body of migration 0021 with the identities of the organization: its mappings, issuers, keys, service
-- accounts and users go; the rows of app_user of its users stay disabled, as audit actors.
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

-- 10. What exists is adopted and mirrored now.

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.platform_keys_adopt();
SELECT pandokos.identity_convert();
SELECT pg_catalog.set_config('app.scope', '', true);
```

## Part B0 — Test helpers on the new model (commit: `test: helpers register organization issuers and map identities; the v0.4 model is seeded`)

Before any operation is removed. Files: `test/apitest`, `test/dbtest`, `test/e2e`, `test/topology`,
`test/sdk`, `internal/kernel/admin/*_helpers_test.go`, `internal/kernel/authn/*_helpers*_test.go`.

- `apitest.NewOrganizationIssuer(t, org, opts) Issuer`, `apitest.NewSubjectMapping(t, tenant, issuer, subject,
  serviceAccount)`, `apitest.NewOrganizationServiceAccount(t, org, roles...) (account, key)`,
  `apitest.NewPlatformServiceAccount(t, roles...) (account, key)`, `apitest.NewOrganizationUser(t, org,
  roles...) (user, session)`; `dbtest.SeedLegacyIssuer(t, kind, tenants...)` writes `trusted_issuer`,
  `platform_issuer`, `platform_issuer_tenant` and `subject_mapping` rows as v0.4 does (as the owner, in the
  tenant's session).
- Until C3 the helpers call what exists (`createTokenIssuer`, organization keys with roles); C3 and C5 switch
  their bodies, not their callers. `grep -rn "createTokenIssuer\|CreateTokenIssuer\|putPlatformIssuerTenant\|PutPlatformIssuerTenant\|tenant-claim\|TenantClaim" --include=*_test.go --include=*.py --include=*.ts .`
  must list helpers and the tests of the v0.4 path only.

Done when: `make check` passes with no assertion changed.

## Part B — Tests first (commit: `test: sprint 13.2 tests of identity by level`)

Every test of §9, failing or skipped behind `//go:build sprint132_<part>` until its part; one file per
group, named for what it tests. Database and unit tests T-1470 to T-1487, T-1493 to T-1497 need part A
only and must fail for the right reason before C1. T-1513 extends the generator of T-1453: it reads the
operations under `/v1/organizations/{organization}` from the document and fails for one it does not cover.
T-1525 to T-1527 and T-1529 to T-1531 are written here and run in D.

Done when: `go vet ./...` passes with every tag; the list of T-numbers in the test names equals §9
(`grep -rhoE "T-15[0-3][0-9]|T-14[7-9][0-9]" --include=*_test.go . | sort -u`).

## Part C1 — Permissions and the accounts behind keys ⚠ second review (commit: `feat(authz): service accounts of the platform and of the organization hold the roles`)

Files: `internal/kernel/authz` (the seventeen permissions of §5.2 with ranks, the two removed;
`Principal.ServiceAccountID string`), `internal/modules/llmgateway/perm` (the two module permissions),
`internal/kernel/authn/authn.go`, `internal/kernel/audit` (actor of a program: the account), golden files.

- `platform()` and `organization()` read the key, then the account (`GetPlatformKeyAccount`, the joined
  organization statement); refusals in the order: unknown, wrong secret, revoked, expired, account disabled.
  A platform key without a link: `Roles: []string{row.Role}`, `ServiceAccountID: ""`.
- `audit.ActorOf`: `ID = ServiceAccountID` when set, else as today; the key ID stays where it is recorded.
- The admin listener calls `AdoptPlatformKeys` at start, next to the adoption of tenants.

Done when: T-1488, T-1493, T-1497 pass; `go test ./internal/kernel/authz/... ./internal/kernel/authn/...`.

## Part C2 — Tokens ⚠ second review (commit: `feat(authn): tokens of organization issuers select an account without a tenant claim`)

Files: `internal/kernel/authn/tokens.go`, new `legacy.go`, `reasons.go`, `stats.go`, caches; the gateway's
use of `Authenticator` (`internal/modules/llmgateway/gateway`); telemetry M81.

- `selectRegistration` calls `ResolveIssuers`; `registration` gains `Scope` (`organization`, `platform`),
  `OrganizationID`, `Legacy`; an organization registration is loaded with
  `GetOrganizationIssuerRegistration`, a platform one as today.
- `tokenPrincipal` follows §5.5. The existing body, unchanged, moves to `legacy.go` as
  `legacyPrincipal(ctx, r, v)` and is called only for `r.Scope == "platform" && r.Legacy`; it increments
  M81. `TokenOptions` gains `Listener` (`inference`, `admin`) set by who builds the authenticator.
- New reason `ReasonAccountNotForInference = "account_not_for_inference"`; failures recorded as §5.5.
- The pin of a cell (`a.allows`) applies to the tenant as today and to the organization through
  `WithOrganization`.

Done when: T-1490, T-1491, T-1494, T-1495, T-1496, T-1499 pass.

## Part C3 — The document, generated code, stubs (commits: `feat(adminapi): identity by level in the document`, then none)

The only part that edits `api/openapi/admin.v1.yaml`, `adminapi.gen.go`, the generated clients and
`docs/reference/permissions.md`. Every operation of §5.10 with `x-pandokos-permission` and
`x-pandokos-owner` (`kernel`; `llm-gateway` for the four credential operations); the five removed
operations deleted; handlers added as stubs that return the existing "not implemented" problem, in the
files §4 names, so that C4 to C8 and P1 each fill their own file.

Tags: `platform-service-accounts`, `platform-subject-mappings`, `organization-service-accounts`,
`organization-issuers`, `organization-subject-mappings`, `organization-users`, `organization-support`,
`organization-credentials`. Schemas (fields beyond `id`, `created_at`, `updated_at`):

| Schema | Fields |
|---|---|
| `PlatformServiceAccount`, `OrganizationServiceAccount` | `name`, `description`, `roles[]`, `state` (`active`, `disabled`). Create: `name`, `description`, `roles` (required, at least one). Update: `description`, `roles` |
| `PlatformAPIKey`, `OrganizationAPIKey` (changed) | gain `service_account` `{id, name}`; `OrganizationAPIKey` loses `roles`. Create bodies: `service_account` (name or ID), `description`, `expires_at` |
| `OrganizationIssuer` | the fields of `TokenIssuer` today (`name`, `description`, `issuer`, `audience`, `jwks_uri`, `algorithms`, `subject_claim`, `required_claims`, `enabled`, `require_certificate_binding`, `client_certificate_authorities`), plus `legacy` (read-only), `mappings` (count of its own accounts' mappings) |
| `TokenIssuer` (tenant read) | `id`, `name`, `description`, `issuer`, `audience`, `subject_claim`, `enabled`, `require_certificate_binding` |
| `SubjectMapping` (tenant) | `issuer` `{id, name}`, `subject`, `service_account` `{id, name}`, `description`, `legacy`. Create: `issuer`, `subject`, `service_account`, `description` |
| `OrganizationSubjectMapping`, `PlatformSubjectMapping` | the same, the account being the organization's or the platform's |
| `LegacyIdentityList` | `items[]`: `kind` (`platform_issuer`, `identity`, `federated_users`), `issuer` `{id, name}`, `subject`, `tenants`, `organizations`, `reason` |
| `PlatformIssuerConversion` | `result` (`converted`), `organization` `{id, name}`; else problem `issuer_not_convertible` |
| `OrganizationAdministrator` (body) | `kind` (`service_account` default, `user`); for a service account `name` (default `admin`), `description`, `expires_at`; for a user `username`, `display_name`, `email`. Response of `createOrganization` and `createOrganizationAdministrator`: `administrator_key` `{key_id, key}` or `administrator_user` `{id, username, password}` shown once, the password in the shape `createUser` returns |
| `OrganizationUser` | `username`, `display_name`, `email`, `state`, `roles[]`, `must_change_password`, `split`, `tenants[]` `{id, name}` (on get). Create: `username`, `display_name`, `email`, `roles`; the response adds the generated password once |
| `OrganizationUserMembership` | `tenant` `{id, name}`, `roles[]`. Put body: `roles` (at least one, roles of that tenant) |
| `SupportAction` | unchanged; gains `organization_id` (read-only). Open body: unchanged |
| `SignIn` body, `getAuthMethods` query | optional `organization` (the organization's name) |
| `Me` | gains `organization` `{id, name}`, `service_account` `{id, name}` |

Done when: `make generate generate-check`; `go build ./...`; the operation and permission tests of T-1488
pass; the SDK suites build.

## Part C4 — Platform: accounts, keys, mappings, issuers (commit: `feat(admin): platform service accounts, their keys and the mappings of the platform issuer`)

Files: `internal/kernel/admin/platform_service_accounts.go`, `platform_subject_mappings.go`,
`identity_legacy.go`, `platform_keys.go`, `platform_issuers.go`. `createPlatformKey` without
`service_account` creates the account and the link in the same transaction; with it, `CanGrant` on the
account's roles. `disablePlatformServiceAccount` answers `upgrade_pending` while `IdentityComplete` is
false. `createPlatformSubjectMapping` refuses an issuer that lists tenants (`issuer_legacy`).
`convertPlatformIssuer` maps the function's answers to §5.10. Audit rows of §5.11.

Done when: T-1500 to T-1503 and the platform half of T-1489 pass.

## Part C5 — Organization: accounts, keys, issuers, mappings; the tenant's side ⚠ second review (commit: `feat(admin): an organization registers issuers; its tenants map identities onto their accounts`)

Files: `internal/kernel/admin/organization_service_accounts.go`, `organization_keys.go`,
`organization_issuers.go`, `organization_subject_mappings.go`, `organizations.go` (administrator as a
service account), `token_issuers.go` (read only, through `ListTenantOrganizationIssuers`),
`subject_mappings.go` (on `identity_mapping`, the organization read from the tenant's link row;
legacy platform-issuer mappings listed and deletable), `issuer_fields.go` reused for validation, the JWKS
warm-up and the egress checks that `createTokenIssuer` did.

Done when: T-1492, T-1504 (service account), T-1505 to T-1509, T-1513 (these routes), T-1514 and the
organization half of T-1489 pass.

## Part C6 — Conversion, completion, warnings ⚠ second review with A (commit: `feat(worker): the conversion of issuers, keys and users; what stays is listed`)

Files: `internal/kernel/orgjob` (each pass: `AdoptPlatformKeys`, `ConvertIdentity`, then the gauge M80 from
`ListLegacyIdentities` and one warning line when anything is listed), `cmd/pandokos/upgrade.go`
(`status` prints mirrored issuers, legacy issuers, identities in several tenants, federated members, split
pending; `complete` runs `ConvertIdentity` after the record and prints the result and the list), the admin
listener's start (calls both), telemetry M80.

Done when: T-1523, T-1528 pass; T-1481 to T-1484 pass through the job.

## Part C7 — The administration listener requests a client certificate (commit: `feat(server): bound tokens on the administration listener`)

Files: `internal/config` (`listeners.admin.tls.request_client_certificate` as a key; validation: needs
`cert_file`, `key_file` and `tokens.admin_listener`; the special case of `load.go` goes), `internal/server`
(`tls.RequestClientCert` on the admin listener when set), `internal/kernel/admin` (passes the peer
certificates to `AuthenticateOn`), the chart value and the compose example, `docs/reference` configuration
table (generated).

Done when: T-1498 passes; `go test ./internal/config/... ./internal/server/...`.

## Part C8 — Support actions and credentials of an organization ⚠ second review (commit: `feat(admin): an organization opens support actions and oversees credentials in its tenants`)

Files: `internal/kernel/admin/organization_support.go`, `support.go`, `kit.go`,
`internal/modules/llmgateway/gwadmin/organization_credentials.go`.

```go
// package admin
// InOrganizationTenantPath runs fn in the caller's organization transaction with the tenant bound, after
// the database confirmed that the tenant is the organization's; otherwise the 404 of an unknown tenant.
func (s *Base) InOrganizationTenantPath(ctx context.Context, organizationText, tenantText string,
    fn func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error) error
```

`InTenantPath` (the tenant's own routes) takes this path when the principal is an organization's and
carries a support action; the check of the action (open, not expired, same actor, carried permission) is
the existing one, extended from `KindPlatform` to organization principals.

Done when: T-1510, T-1511, T-1513 (these routes) pass; the support tests of sprint 4.3 pass unchanged.

## Part C9 — CLI, documents, export, move (commit: `feat(cli): identity by level; documents, export and move on the new tables`)

Files: `internal/cli/` and `cmd/pandokos/main.go` (the groups of §5.11 in the dispatch list),
`internal/kernel/declare`, `internal/kernel/tenantexport`, `internal/kernel/tenantmove/inventory.go`
(`trusted_issuer` and `subject_mapping` exports select the v0.4 columns from `organization_issuer` and
`identity_mapping` for the tenant, united with the v0.4 rows; deletes remove the tenant's
`identity_mapping` rows), `internal/kernel/lifecycle` (residue names). A removed command prints the command
that replaces it.

Done when: T-1521, T-1522, T-1524 pass.

## Part P1 — People of an organization ⚠ second review (commit: `feat(account): users of an organization sign in by naming it`)

Files: `internal/kernel/account` (sign-in with an organization: the account statement, the throttle key
`organization id ‖ username`, the audit rows in the organization's log; `ChangePassword` on
`organization_local_account`), `internal/kernel/session` and the admin middleware (the principal of an
organization user), `internal/kernel/admin/organization_users.go`, `auth.go`, `members.go`, `me.go`,
`organizations.go` (administrator as a user).

Done when: T-1504 (user), T-1515 to T-1518, T-1513 (these routes) pass; the people tests of epic 4 pass
unchanged.

## Part P2 — The split and the legacy members (commit: `feat(account): platform-managed users are split by organization at completion`)

The SQL is part A's. Files: `internal/kernel/account/federated.go` (group rules: `tenant:` targets apply to
federated users only and log the deprecation once at start), `cmd/pandokos/upgrade.go` (lists split users
per organization), `internal/config` (the description of `auth.oidc.group_mappings`).

Done when: T-1483, T-1519, T-1520 pass.

## Part D — Suites, rig, scripts (commit: `build: sprint 13.2 the upgrade suite and the provider rig on identity by level`)

- `test/upgrade`: the world of §7 built by the v0.4.1 binary (it has no organization and no account
  commands: use `PlatformCreates` as 13.1 did); T-1525 to T-1527.
- `test/idp`: `keycloak-realm.json.tmpl` and `authentik-blueprint.yaml` lose the `pandokos_org` mappers
  except for the client of the legacy scenario; `idp_test.go`, `binding_test.go` rewritten as T-1529 to
  T-1531; `people_test.go`, `roles_test.go` unchanged (platform provider).
- CI-only suites: `grep -rn "token-issuer\|platform-issuer\|tenant-claim\|platform-key\|administrator-key"`
  over `test/compose`, `test/container`, `test/kind`, `test/drill`, `test/transit`, `test/cells`,
  `test/replicas`, `deploy/compose`, `deploy/helm`, `docs/` and fix every use; steps that run the previous
  image keep its commands.
- `deploy/postgres/recover-lost-kek.sql` and any script that lists tables: the eight new tables.
- `.github/workflows/ci.yml` only if a suite needs a new step; never the release workflows.

Done when: `make test-upgrade test-idp test-sdk` pass locally; the CI-only suites are listed in the report
as run in CI or not run.

## Part E — Documentation and decision records (commit: `docs: sprint 13.2 identity by level; ADR 0091`)

- **ADR 0091 — Identity by level.** Context (§6 of the proposal, M-7, M-10 to M-14); decisions D-3 to D-9,
  D-12 to D-14, D-16, D-23; the mirror and completion; what stays legacy and until when; the changed
  boundaries (owner policies, sign-in per organization, bearer tokens on platform and organization
  accounts); alternatives (two code paths until completion; writing both models; a column on `app_user`;
  one table per kind of mapping). Status `proposed`.
- **Amendments** (a History line and the changed point): ADR 0045 (issuers are the organization's or the
  platform's; no tenant claim; the directory's third scope), 0056 (a user belongs to a level; organization
  users), 0061 (an organization opens support actions in its tenants), 0082 (L-24 counts from the declared
  version: text of D-2), 0087 (point on the administration listener replaced by §5.7). History lines on
  0057, 0060, 0089.
- **Living documents:** `docs/requirements/README.md` (ORG-17 marked as not delivered in 13.2 if O-2 is
  accepted; nothing else changes meaning), glossary, `docs/architecture` (identity, isolation tables),
  `docs/operations/tokens.md` (organization issuers, the risk of bearer tokens, binding on the
  administration listener, the legacy model and how to leave it), `docs/operations` people and upgrade (the
  order: roll out, complete, manage; what `upgrade complete` converts and prints), `docs/reference`
  (permissions generated, configuration, metrics M80 and M81, audit actions, problem codes), the threat
  model review, the draft release notes of v0.5 (removed operations and permissions, changed bodies, the
  conversion, deprecations with their end in v1.0.0).
- **Planning:** `planning/roadmap.md` and the epic file (status of 13.2; 13.2b if split); sprint.md §13 "As
  built" at closing.

Done when: the documentation checks of `make check` pass; every relative link resolves.

## Part F — Verification (no commit unless something is found)

By an agent that wrote none of the parts. Each probe is made, seen to fail the named test, and removed:

1. Drop `UNIQUE (issuer_id, subject)` → T-1476, T-1492.
2. Let the inference listener accept an organization account → T-1491.
3. Read the tenant claim on an organization issuer → T-1490 (a token with a wrong claim must still pass)
   and T-1495.
4. Remove `tenant_id IS NULL` from the organization policy of `identity_mapping` → T-1472, T-1507.
5. Skip the membership rule for organization users → T-1485, T-1517.
6. Let a mirrored issuer be changed before completion → T-1509.
7. Return the administrator role for a key of an auditor account → T-1493, T-1526.
8. Make the sign-in answer differ for an unknown organization → T-1516.
9. Add a route under `/v1/organizations/{organization}` without the negative test → T-1513 fails.
10. Log a generated password → T-1512.

Then: `make check test-upgrade test-idp test-sdk generate-check secrets`; the definition of done of §10,
line by line; `git diff --stat origin/main -- .github/workflows/release*.yml test/upgrade/PREVIOUS
test/fixtures/v0.4` is empty.

## What the implementer does not do

Does not implement the sign-in provider of an organization (§5.12), grants, ceilings, usage or events of
an organization, the pin or the move of an organization; does not drop a table of v0.4; does not change
virtual keys, tenant service accounts or the session format; does not touch the release workflows.
