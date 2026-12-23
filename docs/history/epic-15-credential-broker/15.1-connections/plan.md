# Sprint 15.1 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, API content)
  and the order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/credential-s1`. Parts run in order, each by an agent that reads sprint.md, this file and the
  rules below, and nothing of an earlier conversation.

## Rules for the implementer

1. **Commits.** Every commit is signed off (`git commit -s`) with the identity of the repository's git
   configuration, never changed or overridden, and keeps the signature the configuration asks for: never disable
   it. A commit message says what changed and why, in the style of `git log`; it names no tool and no assistant, and
   has no trailer but `Signed-off-by`. No push, pull request, tag, new branch, merge or rebase: the orchestrator
   does that. Never touch `.github/workflows/release*.yml`.
2. **Tests first.** Part B writes every test of §9, confirms each fails for the right reason, and commits them
   alone. Later parts make them pass and never weaken, skip or delete one. A test that turns out wrong is
   corrected in a commit of its own that says why.
3. **No stop.** Where this plan is silent or wrong: verify in the code, take the most conservative resolution that
   keeps the guarantees of sprint.md, continue, and declare it as a deviation in the final report of the part.
4. **Secrets.** No committed line may be reported by the secret scan: no high-entropy literal next to a name
   containing key, secret, token, auth, api, credential or password; build such values at run time
   (`strings.Repeat`, concatenation). An entry in `.gitleaks.toml` is not a fix. Canary values are built at run time.
5. **The product is generic.** Name no integrator, customer or other project anywhere. English, the style of the
   files around. KISS.
6. **Before closing a part:** `go build ./...`, `go vet ./...`, the tests of the touched packages with the
   database, `golangci-lint run` on them, `go test ./test/repo/ ./test/ownership/`, a clean tree, everything
   committed. Then a short report: commits, deviations, what the next part must know.
7. `CONTRIBUTING.md`, section "Modules", is the checklist of a new module: part F walks it.

## Environment

- The test database and Valkey are running: do not run `make db-down` or `make valkey-down`; stop only what you
  started.
- Filter test output: `go test ... 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.
- Do not run the tests of `internal/modules/llmgateway/limits` (20 minutes and more): this sprint does not change
  that package. If a part does change it, that is a deviation to report.
- `make generate` after a change of the API document, of a query file or of the permissions; `make
  migrations-sum` after a change of a migration.

---

## Part A — Scaffolding (no behaviour of the broker)

Two commits. After each, the whole suite is as green as before.

### A1. The list of modules in one package

- New `internal/composition/composition.go` (runtime shell; add it to `packages` of `shell` in
  `docs/architecture/ownership.yaml`):

  ```go
  // Options are the options of every module of the binary.
  type Options struct{ Gateway llmgateway.Options }
  // Modules returns the modules of the binary, in the order of their names in the ownership map.
  func Modules(o Options) []module.Module
  // Declared returns the modules with no options: what a tool or a test reads declarations from.
  func Declared() []module.Module
  ```

  In A1 it returns the gateway only.
- `cmd/pandokos/modules.go`: `modules`, `moveParts`, `erasers`, `loadMigrations`, `moduleOptions`,
  `registerModules` take the list from `composition`; behaviour unchanged.
- Replace by `composition.Declared()` (or `Modules`) every non-test and test site that builds "the list of the
  binary" with `llmgateway.New`: `internal/apigen/exportschema.go:27`, `internal/permdoc/main.go:170`,
  `test/dbtest/dbtest.go:232`, `test/repo/contract_modules_test.go:23`, `test/repo/cells_test.go:123`,
  `test/isolation/lint_rolling_test.go:153`, `test/transit/release134_test.go:21`, `test/sdk/kinds_test.go:12`,
  `internal/cli/cli_test.go:313`, `internal/kernel/tenantexport/{kinds_test,probe_test}.go`,
  `internal/kernel/module/{check_test,migrations_test,governance_migrations_test}.go`,
  `internal/kernel/move/{parts_test.go:15,inventory134_db_test.go}`, `internal/kernel/lifecycle/modules_db_test.go`.
  Find the rest with `grep -rn 'llmgateway\.New(' --include=*.go .`. A site that needs the gateway alone keeps its
  call and gets a comment saying so. If a kernel test package cannot import `internal/composition` because of an
  import cycle or the import rule, it keeps a local list and T-R152 allows that file by name: report it.
- `test/probe`: add `func List(o Options) []module.Module` = `append(composition.Declared(), New(o))`, and use it
  where a test appends the probe.
- `test/repo/contract_test.go` (T-R138): the allowed non-test caller of a module's `New` is
  `internal/composition`; T-R139 and T-R140 walk `internal/modules/*/queries/sql` and
  `internal/modules/*/migrations/sql` instead of naming the gateway's; `test/repo/lifecycle_test.go` likewise.
- Commit: `composition: one package lists the modules of the binary`.

### A2. The empty module

- `docs/architecture/ownership.yaml`: module `{name: credential-broker, package: credentialbroker}`; its packages
  (§4); its tables.
- `internal/modules/credentialbroker/`: `doc.go`, `module.go` (the contract with empty declarations but `Name`,
  `Tables` and `Migrations`), `migrations/migrations.go` (as the gateway's), `migrations/sql/README.md` (the rules
  of the gateway's README, shortened), `perm/perm.go` with an empty list.
- `composition.Modules` returns both; `Options` gains `Broker credentialbroker.Options`.
- `.golangci.yml`: `depguard` rules so that `internal/modules/credentialbroker/**` does not import
  `internal/modules/llmgateway/**` and the reverse; the exclusions the gateway's `queries` and `gwmove` have, for
  `credentialbroker/queries` and the file holding the move statements.
- `test/probe/sql/0028_probe.sql` → `0029_probe.sql` (`git mv`; its header and every reference, among them
  `internal/kernel/module/migrations_test.go:161`). The module's directory has no SQL yet, so until C2 the tests
  that merge the probe have a gap at 28: this rename is committed **with C2**, not here, if they fail. Decide by
  running them.
- Commit: `credential-broker: the module, empty, in the map and in the binary`.

**Done when:** `go build ./... && go vet ./...`; `go test ./test/repo/ ./test/ownership/ ./internal/kernel/module/
./internal/kernel/move/ ./internal/kernel/lifecycle/ ./internal/kernel/tenantexport/ ./cmd/... ./internal/cli/`
pass; `make generate-check` is clean.

---

## Part B — Tests (written first, failing, committed alone)

Every test of §9, with its ID in the comment above the function, as the repository does. Where a test needs a
symbol that does not exist, part B adds the minimal declaration that compiles and fails (a function returning an
error `not implemented`, an empty table list), never the behaviour.

| Tests | File |
|---|---|
| T-1645 to T-1651 | `internal/modules/credentialbroker/connection/*_test.go` (fuzz targets in `fuzz_test.go`, seeds in `testdata/fuzz`) |
| T-1652 | `internal/config/broker_test.go` |
| T-1653 | `internal/modules/credentialbroker/perm/perm_test.go`; `internal/kernel/authz/testdata/roles.golden` changes in C1 |
| T-1654, T-1655, T-1686 | `internal/modules/credentialbroker/module_test.go`, `migrations/migrations_test.go` |
| T-1656 to T-1661 | `test/isolation` (spec, fixtures) and `internal/modules/credentialbroker/schema_db_test.go` |
| T-1662, T-1679 | `internal/modules/credentialbroker/domain_db_test.go`, `cbadmin/sealed_db_test.go` |
| T-1663 | `internal/kernel/store/upgrade_completed_db_test.go` |
| T-1664 to T-1678, T-1680, T-1681 | `internal/modules/credentialbroker/cbadmin/*_db_test.go` over `test/apitest` |
| T-1682, T-1683 | `internal/modules/credentialbroker/cbdeclare/*_test.go` |
| T-1684, T-1685 | `internal/modules/credentialbroker/lifecycle_db_test.go` |
| T-R152 to T-R158 | `test/repo/broker_test.go`, and the amended T-R138 to T-R140 |

Notes for the writer:

- `test/apitest`: `WithBroker(credentialbroker.Options)` (default: an empty list of networks), the broker's part in
  `build.compose`, `Params.Connection`, the seven operations in `CallFor` and the matrix. Tests of the API call
  `api.DB.CompleteUpgrade(t)` first, except T-1676.
- T-1680 follows the canaries of provider credentials (find them with `grep -rn 'Canary\|canary'
  internal/modules/llmgateway/gwadmin/*_test.go test/apitest`): one value per scheme built at run time, searched in
  the HTTP bodies, the captured log, `apitest.Snapshot` of every table, the idempotency rows and the metrics text.
- T-1681: N goroutines write the credential while M change `base_url` between two values; at the end, and at
  every observation inside a transaction that locks the row, a credential row is newer than the last change of the
  address (`created_at >= connection.updated_at` at the time of the write) or absent. Run with `-race`, 50 rounds.
- T-1684 uses the deleter as `internal/kernel/lifecycle/modules_db_test.go` does, with
  `composition.Declared()`'s erasers.

Commit: `credential-broker: the tests of sprint 15.1, failing`. **Done when:** everything compiles; each new test
fails (list them in the report with the reason of one line); no earlier test fails that passed after part A.

---

## Part C — Implementation

### C1. Kernel and shell additions, permissions

1. `internal/kernel/admin/grant.go`: `func (b *Base) GuardGrant(ctx context.Context, p authz.Principal, sets
   ...[]string) error`, with the body of `guardGrant` (the counter, the log line, the same error value so that the
   problem is `403 escalation_refused`); the kernel's `guardGrant` calls it.
2. `internal/kernel/store`: statement `UpgradeCompleted :one` — `SELECT EXISTS (SELECT 1 FROM
   pandokos.upgrade_completed c WHERE c.schema_version >= sqlc.arg(version)::integer)::boolean AS complete;` — and
   `func (db *DB) UpgradeCompleted(ctx context.Context, version int) (bool, error)` beside `IdentityComplete`
   (`identity.go:48`), which may call it.
3. `internal/config`: `envName` also maps `-` to `_`. `Config.CredentialBroker.PrivateNetworks []netip.Prefix`;
   `serveDef("credential-broker.private_networks", "list", "", "CIDR prefixes, separated by commas in the
   environment, of the networks that connections marked private may reach; empty means none", …)`; each entry
   parsed with `netip.ParsePrefix` and masked, an error naming the key and not the value's neighbours. Scope
   installation, with the keys of `serve`. `cmd/pandokos` passes it in `composition.Options.Broker`.
   `docs/operations/configuration.md` and the configuration reference in part E.
4. `perm/perm.go`: the five permissions of §5.6 (constants `Read`, `Write`, `Rotate`, `Delete`, `Use`; ranks
   1120, 1130, 1140, 1150, 1160; `Roles` as the table; `InTenant: true`; `Support` as `credential:*` of the gateway
   have it), `init` declaring them, `All()`. Import the package from `module.go`. Regenerate the role golden and
   `docs/reference/permissions.md` (`make generate`) and review the diff: five lines per affected role, nothing
   else.

Commit: `kernel: GuardGrant and UpgradeCompleted for modules; the broker's permissions and configuration key`.
**Done when:** T-1652, T-1653, T-1663 pass; the role matrix tests of the kernel pass with the regenerated golden.

### C2. Migration 0028

`internal/modules/credentialbroker/migrations/sql/0028_connections.sql` (and the probe's rename if A2 left it).
`make migrations-sum`. `sqlc.yaml`: the directory in both schema lists, and a third entry (package `queries`, out
`internal/modules/credentialbroker/queries`, the same overrides). `Makefile`: `GENERATED` and the help text of
`generate`. `test/isolation/spec.go`: `Grants` and `Fixtures` of the three tables.

```sql
-- pandokos:compatible-from 27
-- Connections of the credential broker (sprint 15.1): the definition of a connection to an external API, its
-- sealed credential and the service accounts it admits. Additive: a binary of the previous release ignores them.

CREATE TABLE pandokos.connection (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    base_url    text        NOT NULL,
    private     boolean     NOT NULL DEFAULT false,
    scheme      text        NOT NULL,
    header_name text,
    username    text,
    enabled     boolean     NOT NULL DEFAULT true,
    use_all     boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_name_key UNIQUE (tenant_id, name),
    CONSTRAINT connection_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT connection_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT connection_base_url_format CHECK (char_length(base_url) <= 2048
        AND base_url ~ '^https?://[a-z0-9._:\[\]-]+(/[A-Za-z0-9._~-]+)*$'),
    CONSTRAINT connection_plain_http_private CHECK (base_url LIKE 'https://%' OR private),
    CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic')),
    CONSTRAINT connection_scheme_members CHECK ((header_name IS NOT NULL) = (scheme = 'api_key_header')
        AND (username IS NOT NULL) = (scheme = 'basic')),
    CONSTRAINT connection_header_name_format CHECK (header_name IS NULL OR header_name ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    CONSTRAINT connection_username_format CHECK (username IS NULL
        OR (char_length(username) BETWEEN 1 AND 255 AND username !~ '[:[:cntrl:]]'))
);

CREATE TABLE pandokos.connection_credential (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL,
    connection_id uuid        NOT NULL,
    key_version   integer     NOT NULL,
    sealed        bytea       NOT NULL,
    fingerprint   text        NOT NULL,
    hint          text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_credential_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_credential_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_credential_connection_key UNIQUE (tenant_id, connection_id),
    CONSTRAINT connection_credential_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_credential_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT connection_credential_sealed_length CHECK (octet_length(sealed) BETWEEN 30 AND 8221),
    CONSTRAINT connection_credential_fingerprint_format CHECK (fingerprint ~ '^[0-9a-f]{32}$'),
    CONSTRAINT connection_credential_hint_length CHECK (char_length(hint) <= 4)
);

CREATE TABLE pandokos.connection_service_account (
    tenant_id          uuid        NOT NULL,
    connection_id      uuid        NOT NULL,
    service_account_id uuid        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connection_service_account_pkey PRIMARY KEY (tenant_id, connection_id, service_account_id),
    CONSTRAINT connection_service_account_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_service_account_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_service_account_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX connection_service_account_account_idx
    ON pandokos.connection_service_account (tenant_id, service_account_id);

-- A stored credential belongs to the destination and the presentation it was written for: neither changes
-- while it exists. The name of a connection never changes.
CREATE FUNCTION pandokos.connection_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.name <> OLD.name THEN
        RAISE EXCEPTION 'the name of a connection is immutable' USING ERRCODE = 'check_violation';
    END IF;
    IF (NEW.base_url <> OLD.base_url OR NEW.private <> OLD.private OR NEW.scheme <> OLD.scheme
        OR NEW.header_name IS DISTINCT FROM OLD.header_name OR NEW.username IS DISTINCT FROM OLD.username)
       AND EXISTS (SELECT 1 FROM pandokos.connection_credential c
                   WHERE c.tenant_id = OLD.tenant_id AND c.connection_id = OLD.id) THEN
        RAISE EXCEPTION 'the destination of a connection cannot change while its credential is stored'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_credential_bound';
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION pandokos.connection_guard() FROM PUBLIC;

CREATE TRIGGER connection_guard BEFORE INSERT OR UPDATE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.row_guard();
CREATE TRIGGER connection_destination BEFORE UPDATE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.connection_guard();
CREATE TRIGGER connection_tenant_open BEFORE INSERT ON pandokos.connection
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER connection_credential_tenant_open BEFORE INSERT ON pandokos.connection_credential
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER connection_service_account_tenant_open BEFORE INSERT ON pandokos.connection_service_account
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

-- for each of the three tables:
ALTER TABLE pandokos.<t> ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.<t> FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.<t>
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT ON pandokos.connection TO pandokos_gateway, pandokos_admin, pandokos_worker;
GRANT INSERT (tenant_id, name, description, base_url, private, scheme, header_name, username, enabled, use_all)
    ON pandokos.connection TO pandokos_admin;
GRANT UPDATE (description, base_url, private, scheme, header_name, username, enabled, use_all)
    ON pandokos.connection TO pandokos_admin;
GRANT DELETE ON pandokos.connection TO pandokos_admin, pandokos_worker;

GRANT SELECT ON pandokos.connection_credential TO pandokos_gateway;
GRANT SELECT (tenant_id, id, connection_id, key_version, fingerprint, hint, created_at)
    ON pandokos.connection_credential TO pandokos_admin;
GRANT INSERT (tenant_id, id, connection_id, key_version, sealed, fingerprint, hint)
    ON pandokos.connection_credential TO pandokos_admin;
GRANT DELETE ON pandokos.connection_credential TO pandokos_admin;

GRANT SELECT ON pandokos.connection_service_account TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, connection_id, service_account_id) ON pandokos.connection_service_account TO pandokos_admin;
GRANT DELETE ON pandokos.connection_service_account TO pandokos_admin;
```

Points to verify while writing it, each with a test of part B behind it:

- The lint rules may want more than the text above (a comment per object, an index per foreign key, the form of a
  trigger name): follow the linter and the gateway's `0024`, and say what was added.
- The cascade from `connection` must work for the worker, which has no privilege on the children, and under forced
  row-level security (T-1684). If it does not, grant the worker `DELETE` on the two child tables and make the
  eraser delete children first; never grant it `SELECT` on `connection_credential`.
- `connection_guard` runs as the caller: the admin role reads `tenant_id` and `connection_id` of
  `connection_credential`, which its column grant allows.
- The canonical base address of §5.4 always matches `connection_base_url_format`; the check is a backstop, the Go
  validator is the rule (T-1646 holds the agreement on its table).

Commit: `credential-broker: migration 0028, connections and their credentials`. **Done when:** T-1655 to T-1661
pass; `make generate-check` is clean; `go test ./test/isolation/ ./internal/kernel/module/` pass; `make
test-upgrade` passes if it can run locally (otherwise say so: CI runs it).

### C3. The domain package

`internal/modules/credentialbroker/connection`, no import of the store or the kit:

```go
type SchemeType string // SchemeAPIKeyHeader "api_key_header", SchemeBearer "bearer", SchemeBasic "basic"
type Scheme struct{ Type SchemeType; HeaderName, Username string }

func CheckName(name string) error
func CheckDescription(d string) error
func CanonicalBaseURL(raw string, private bool) (string, error)          // §5.4, canonical form
func CheckAddress(canonical string, private bool, nets []netip.Prefix) error // §5.4, rules 1 to 5
func (s Scheme) Canonical() (Scheme, error)                              // §5.3; lower-cases HeaderName
func (s Scheme) CheckSecret(v secret.Secret) error                       // §5.3; never quotes the value
func Status(enabled, hasCredential bool) string                          // "disabled" | "no_credential" | "ready"
```

An error is a `*connection.Error{Field, Message}`; `cbadmin` turns it into `admin.Invalid(field, message)`. Field
names are those of the API (`base_url`, `private`, `scheme.type`, `scheme.header_name`, `scheme.username`,
`secret`). `CheckSecret` is the one function of the module that calls `Reveal` (`secret.Secret` has no other
accessor); it keeps the value in a local variable, returns only an error built from constants, and is the single
entry of T-R156's allow-list.

Commit: `credential-broker: the rules of a connection`. **Done when:** T-1645 to T-1651 pass; `go test -run Fuzz`
runs the seeds.

### C4. The API document and the queries

`api/openapi/admin.v1.yaml`:

- Tag `connections`: `description: Connections of a tenant to external APIs and their credentials.`,
  `x-pandokos-owner: credential-broker`.
- Parameter `Connection`: path `connection`, required, schema `Name`, description `Connection name.`
- Schemas (every object `additionalProperties: false`):

  | Schema | Members |
  |---|---|
  | `ConnectionSchemeType` | string enum `api_key_header`, `bearer`, `basic` |
  | `ConnectionScheme` | `type` (required), `header_name` (string, max 64), `username` (string, 1 to 255) |
  | `ConnectionAccess` | `all` (boolean, required), `service_accounts` (array of `Name`, unique, max 200, required) |
  | `ConnectionCredential` | `fingerprint`, `hint`, `key_version` (integer), `written_at` (date-time); all required |
  | `ConnectionStatus` | string enum `ready`, `no_credential`, `disabled` |
  | `Connection` | `id`, `name`, `description`, `base_url`, `private`, `enabled`, `scheme`, `access`, `status`, `created_at`, `updated_at` required; `credential` optional |
  | `ConnectionCreate` | `name`, `base_url`, `scheme` required; `description` (max 500), `private` (default false), `enabled` (default true), `access` |
  | `ConnectionUpdate` | `description`, `base_url`, `private`, `enabled`, `scheme`, `access`; at least one |
  | `ConnectionSecret` | `secret` (string, 1 to 8192, `writeOnly`, the format the document uses for a provider credential's secret) |
  | `ConnectionList` | as the other lists (`items`, `next_cursor`) |

- The seven operations of §5.7 with `x-pandokos-permission`, the `Tenant` parameter, the standard responses
  (`InvalidRequest`, `Unauthenticated`, `Forbidden`, `NotFound`, `Conflict` where §5.7 has a 409,
  `Unavailable` on `writeConnectionCredential`, `Internal`), `IdempotencyKey` on `createConnection` only, and
  `limit`, `cursor`, `NamedSort` and `status` on `listConnections`. Descriptions say that a secret is never
  returned and that a change of destination discards the credential.

`queries/sql/connections.sql` (sqlc; the module's tables only): `CreateConnection`, `GetConnectionByName`,
`LockConnectionByName` (`FOR UPDATE`), `ListConnections` (keyset by `created_at, id` or `name`, both directions,
optional status as `enabled` and `EXISTS` credential), `UpdateConnection`, `DeleteConnection`,
`GetConnectionCredential` (metadata columns by name, never `sealed`), `InsertConnectionCredential`,
`DeleteConnectionCredential` (returning metadata), `ListConnectionAccess` (ids of one connection),
`ListConnectionAccessOf` (for a page of connections), `DeleteConnectionAccess`, `InsertConnectionAccess`
(`unnest` of ids), `EraseTenantConnections` (`DELETE FROM pandokos.connection`, no filter: the session's tenant).

`make generate`. Commit: `credential-broker: the connections API and its statements`. **Done when:**
`make generate-check` is clean; `go build ./...` (the generated `CredentialBrokerServer` interface is not yet
implemented by anything: nothing registers it); T-R155's document half passes.

### C5. The handlers

`internal/modules/credentialbroker/cbadmin`:

```go
type Options struct {
	Base            *admin.Base
	Sealer          *vault.Sealer
	PrivateNetworks []netip.Prefix
}
func New(o Options) *Server       // implements adminapi.CredentialBrokerServer
func (s *Server) Part() admin.Part // Owner "credential-broker"; Routes with MapErrors
```

Follow `gwadmin/credentials.go` and `gwadmin/server.go` for the shape (tenant transaction through the kit, audit
row in the transaction, `admin.FieldsError`, cursors). Per operation:

- **create**: the gate (`s.complete`, an `atomic.Bool` set once `Base`'s admin `store.DB.UpgradeCompleted(ctx, 28)`
  answers true; false is asked again at the next request) → validate (C3) → `GuardGrant(connection:use)` when
  `access` is not nobody → resolve the service-account names to ids with the kernel's statements on the
  transaction's `*kqueries.Queries` (unknown name: `400` on `access.service_accounts[i]`) → insert → access rows →
  audit `connection.create`. A unique violation of `connection_name_key` is `admin.ErrConflict`.
- **update**: lock by name → compute the new canonical values → if nothing differs, answer the row and write no
  audit → `GuardGrant` when `access` is present and differs and is not nobody → if a member of the destination
  differs: delete the credential (remember that one existed) → update → replace the access rows when given →
  audit `connection.update` with the changes and `credential_discarded`.
- **delete**: lock → read metadata → delete → audit `connection.delete`.
- **write credential**: lock → `Scheme.CheckSecret` → new record id (`gen_random` through the statement the
  gateway uses, `NewCredentialID`, is the gateway's: add `NewConnectionCredentialID :one` — `SELECT
  pandokos.uuid_v7()::uuid` — to the module's statements) → `Sealer.Seal` → delete the old row → insert → audit
  `connection_credential.write` (`replaced`) and `admin.RecordDataKey` when `Sealed.DataKeyCreated`. A
  `*vault.SealError` maps as the gateway maps it (`503 unavailable`).
- **revoke credential**: lock → delete returning; none → `admin.ErrInvalidState` → audit.
- **get / list**: the row, the credential metadata, the access names (ids → names with the kernel's statements),
  the status.
- Not found for a tenant or a name is `admin.ErrNotFound`: the kit already answers a tenant the caller cannot
  reach as a missing one.

`module.go`: `Register` as §5.1; `Sections`, `Lifecycle` still empty. `test/apitest`: the part and the calls, if
part B left stubs.

Commit: `credential-broker: the administration of connections`. **Done when:** T-1662, T-1664 to T-1681, T-1686
and T-R155, T-R156 pass, T-1681 with `-race -count=20`; the cross-tenant and role matrix suites of `test/apitest`
pass.

### C6. Lifecycle minimum and the declarative member

- `lifecycle.go`: `Erase` runs `EraseTenantConnections` and returns 0; `Move` is `move.Part{Owner:
  "credential-broker", Tables: …}` with the three tables as `move.ClassRecord`, orders 62, 64, 66, statements as
  constants in the form of `gwmove/tables.go:37-42` (`ORDER BY tenant_id, id` for the first two;
  `tenant_id, connection_id, service_account_id` for the third). No `CheckSecrets`, no `Columns` (15.4). If
  `move.Check` or T-1593 requires an order to be unique across owners and 62 to 66 collide, take the nearest free
  numbers that keep `connection` after `service_account` and before its children, and report them.
- `cbdeclare/sections.go`: one `declare.Section{Key: "connections", Kind: declare.KindTenant, Order: 110, …}` with
  one step at 110, following `gwdeclare/sections.go` and the kernel's `planServiceAccounts`
  (`internal/kernel/declare/kernel_sections.go:521`): `p.Create`, `p.Update(resource, detail)`,
  `p.Conflict(resource, "changing base_url discards the stored credential: revoke it first")`,
  `p.NotInDocument`. Resource text `connection <name>`. Validation calls the C3 functions with `nets` unknown:
  the client cannot know the operator's list, so `CheckAddress` is the server's; the section validates shape only.
- The schema of the declarative document and the SDK kinds list change with `make generate` (`test/sdk`).

Commit: `credential-broker: deletion, move and the declarative member of connections`. **Done when:** T-1654,
T-1682 to T-1685 pass; `go test ./internal/kernel/move/ ./internal/kernel/lifecycle/ ./internal/kernel/declare/
./test/sdk/` pass.

### C7. Roles declared by their owner; `connection-user` (added 2026-12-22, after the maintainer changed O-2)

Design: §5.6 ("The role of use", "Roles are declared by their owner", "A custom role already named
`connection-user`"), D-23 to D-30. Runs after C6. Four commits, in this order; each leaves the tree green but the
tests of the steps to come.

**C7.1 Tests first.** T-1687 to T-1697, T-R159, T-R160 and the rows of §9 "Changed tests" that name C7 or
D-29. Files:

| Tests | File |
|---|---|
| T-1687, T-1688, T-1695 | `internal/kernel/authz/declare_roles_test.go`; `testdata/roles.v05.golden` is `git show v0.5.0:internal/kernel/authz/testdata/roles.golden`, byte for byte (if the path differs at that tag, find it with `git ls-tree -r v0.5.0 \| grep roles.golden`) |
| T-1689 | `internal/kernel/module/check_test.go` |
| T-1690 | `internal/modules/credentialbroker/perm/perm_test.go` |
| T-1691, T-1697 | `internal/modules/credentialbroker/cbadmin/role_db_test.go`; `internal/modules/llmgateway/gwadmin/roles_moved_db_test.go` |
| T-1692 | `cmd/pandokos/upgrade_db_test.go` |
| T-1693 | `test/upgrade/` (the harness of `mix_test.go` or `rolling_test.go`) |
| T-1694 | `internal/modules/credentialbroker/cbdeclare/` |
| T-1696, the cases of L-24 | `internal/kernel/store/migrations/` beside the tests of the last kernel migration; `test/isolation/lint_rolling_test.go` |
| T-R159, T-R160 | `test/repo/roles_test.go` |

T-1687 and T-1688 need a catalogue of their own: use what the tests of `Declare` use to isolate it (a child
process, or an unexported constructor of a registry exported to tests in `export_test.go`); if neither exists,
make the registry a small unexported type with one package-level instance and test the type. Stubs that only
compile are allowed. Confirm each test fails for its reason; commit: `tests: roles declared by their owner,
failing`.

**C7.2 The kernel's mechanism** (`internal/kernel/authz`, `internal/kernel/module`, `test/probe`):

- `RoleDecl`, `DeclareRoles`, `RolesOf` as §5.6; `Role` gains `Owner string`.
- The kernel declares its roles in the `init` that declares its permissions. In this commit it still declares
  all thirteen, with the orders of §5.6, so that nothing else changes yet: `usage-viewer` and `inference` under
  the owner `kernel`, `event:read` still naming `usage-viewer`.
- `buildRoles` becomes: sort the declarations by `Order`; for the six derived names compute as today; for every
  other role `heldBy(name)` plus `Also`, plus `identity:read` when `Members`. Check against the golden that this
  rule gives every line unchanged (`organization-billing` and `inference` have no `identity:read`; if a line
  differs, the rule is wrong, not the golden: stop at the rule that reproduces the golden and report it).
- `roleScopes` (`authz.go:226-240`) is removed: the scope of a role is its declaration's. `Declare` no longer
  checks roles; the checks of §5.6 "When it is checked" run once at the first read, in the function that sets
  `readDone`, and panic with messages that name the owner, the permission and the role. `DeclareRoles` and
  `Declare` both panic after the first read.
- `module.Module` gains `Roles() []authz.Role`; `module.Check` gains the two rules of D-28 (messages in the form of
  the permission's, `check.go:95-99`). `test/probe`, `llmgateway` and `credentialbroker` implement it with
  `authz.RolesOf(name)`.
- The comment of `Roles()` (`roles.go:94`) no longer says thirteen.

Commit: `authz: built-in roles are declared by their owner`. **Done when:** T-1687 to T-1689 pass; every golden is
untouched; `go test ./internal/kernel/... ./internal/permdoc/ ./test/repo/` (without the tests C7.3 and C7.4 make
pass).

**C7.3 The gateway's roles move.**

- `internal/modules/llmgateway/perm`: `const RoleInference = "inference"`, `RoleUsageViewer = "usage-viewer"`;
  `authz.DeclareRoles(Owner, RoleDecl{RoleUsageViewer, tenant, Members: true, Order: 40, Also:
  []string{authz.EventRead}, Description: <the text of v0.5>}, RoleDecl{RoleInference, tenant, Members: false,
  Order: 70, Description: <the text of v0.5>})` (with field names); `Roles()` on the module.
- `internal/kernel/authz`: remove the two constants, their declarations, and `RoleUsageViewer` from the `Roles` of
  `event:read`. `grep -rn 'RoleInference\|RoleUsageViewer\|"inference"\|"usage-viewer"' internal/kernel
  --include=*.go | grep -v _test` must show only the listener name `inference` of `authn` and `audit` (a listener,
  not a role; §11).
- Every use of the two constants: the gateway's `perm.go`, `test/testutil/testutil.go:235`, test files. A test
  package of the kernel that now lacks the roles imports the gateway's `perm` (blank import if it uses no name).
  The import rule reads non-test files only (`test/ownership/ownership.go:279-286`); if `test/testutil` is counted
  as kernel code, pass the role name in from its callers instead of importing a module there, and say so.
- No golden, no reference document and no API answer changes in this commit: `git status` after `make generate`
  shows no generated file changed.

Commit: `llm-gateway: inference and usage-viewer are declared by the module`. **Done when:** T-1695 (but its last
line) and T-1697 pass; `make generate-check` is clean; the gateway's and the kernel's admin tests pass (not
`limits`).

**C7.4 `connection-user`, the reserved name, the completion.**

- `internal/modules/credentialbroker/perm`: `const RoleUser = "connection-user"`; `DeclareRoles(Owner,
  RoleDecl{Name: RoleUser, Scope: authz.ScopeTenant, Members: false, Order: 140, Description: "Calls external APIs
  through the connections that admit the account"})`; the `Roles` of `connection:use` is `{RoleUser}`.
- `internal/kernel/authz`: the description of `credential-manager` is "Manages the credentials of the tenant".
- `internal/kernel/store/migrations/sql/0029_role_names.sql`; `git mv` the probe to `0030_probe.sql` with its
  references; `make migrations-sum`. `createConnection` keeps `UpgradeCompleted(ctx, 28)`.

  ```sql
  -- pandokos:compatible-from 27
  -- The name of the built-in role connection-user (sprint 15.1) joins the names a custom role may not have. NOT
  -- VALID: a row that already has the name does not fail the upgrade; pandokos upgrade complete refuses until
  -- the tenant replaced it. A binary of the previous release reports the refusal as it reports the other names.
  ALTER TABLE pandokos.tenant_role
      DROP CONSTRAINT tenant_role_name_not_builtin,
      ADD CONSTRAINT tenant_role_name_not_builtin CHECK (
          name NOT IN ('owner', 'tenant-admin', 'credential-manager', 'usage-viewer', 'auditor', 'developer',
                       'inference', 'read-only', 'platform-admin', 'platform-auditor', 'connection-user')
          AND name !~ '^(platform|pandokos)-') NOT VALID;
  ```

- `test/isolation/lint.go`, L-24: beside `widensCheck`, a function for this one replacement — two actions of one
  statement, `DROP CONSTRAINT c` and `ADD CONSTRAINT c CHECK (col NOT IN (…) AND <the rest unchanged>) NOT VALID`,
  `c` in a small set declared in the lint (`tenant_role_name_not_builtin`), the last earlier definition of `c` has
  the same column and rest, and the new list holds every old value. Update the comment of
  `LintRollingMigration` ("as amended by sprint 15.1"). If another lint (the schema lint on a constraint that is
  not validated, the upgrade suite's schema comparison) objects to `NOT VALID`, keep `NOT VALID` and teach that
  check the one constraint by name; report it.
- `cmd/pandokos/upgrade.go`: `collidingRoles(ctx, db)` — the tenants in platform scope with the statement the
  command already has or `ListTenants`, and for each, in its session (`db.WithTenant`), its custom roles whose name
  `authz.RoleByName` knows (`ListTenantRoles`, or a new `ListTenantRoleNames :many` in `roles.sql` if the existing
  one is paged). `status` prints `custom roles with the name of a built-in role: N` and `  tenant <name>: <role>`
  per row; `complete` runs it first and, when not empty, prints the rows and `error: replace these roles (create a
  role with another name, move the assignments, delete the old one) before completing the upgrade`, exits 1 and
  records nothing. A tenant whose session cannot be opened because it is deleted is skipped.
- Regenerate and review: the role golden gains its last line and the line of `inference` equals that of v0.5;
  `docs/reference/permissions.md`; the role matrix of `test/apitest`; the counts of roles in tests.

Commit: `credential-broker: the role connection-user; its name is reserved and a custom role that has it holds
the completion of the upgrade`. **Done when:** every test of C7.1 passes with T-1653, T-1672, T-1673; `make
generate-check` is clean; `go test ./cmd/... ./internal/cli/ ./test/repo/ ./test/ownership/ ./test/isolation/
./internal/kernel/... ./internal/modules/credentialbroker/... ./test/sdk/` pass; `make test-upgrade` if it runs
locally (CI otherwise: say so).

---

## Part D — CI, container, upgrade

- No workflow changes. Check that the jobs pick the new packages up by pattern (`./...`) and that the fuzz job's
  list of targets, if it is explicit, gains the two targets of T-1651.
- `make check generate-check secrets`; `make test-upgrade` (v0.5.0 on schema 28; it needs `make previous-binary`).
- The Helm chart passes `config` through: add `credential-broker.private_networks` to the commented example of
  `values.yaml` if the other list keys are there; `make chart-lint`.
- Both secret scans of the rules (the repository's configuration and that of the latest tag) print `no leaks
  found` over `origin/main..HEAD`.

Commit (if anything changed): `credential-broker: fuzz targets and chart example`.

## Part E — Documents

1. **`docs/adr/0098-connections-of-the-credential-broker.md`**, status `proposed`, in the form of ADR 0034.
   Context: BRK-01, BRK-02, BRK-03, BRK-08; a tenant chooses where its credential is sent. Decision: D-3, D-6 to
   D-13 of §8 in prose — the closed list of schemes and why no query-string scheme; one sealed value per connection
   bound to a record that changes at every write; the credential discarded when the destination or the presentation
   changes, enforced by the database; use = permission and access list, deny by default; setting access is a grant;
   the private mark bounded by the operator's networks and what the call path must enforce. Consequences: R-1 as an
   accepted residual; what 15.2 and 15.3 inherit (§11). Alternatives considered: the destination in the associated
   data of the seal (needs a change of the kernel's format, ADR 0033); a version column with `If-Match`; a
   permission per connection as a resource-scoped grant (the authorization model has no resource scope, ADR 0007).
   Add it to the index of `docs/adr/README.md`.
2. **Amendment of ADR 0088**, a dated section at its end: the list of modules is `internal/composition`; the kit
   gains `GuardGrant`; the store gains `UpgradeCompleted`; a module's configuration section is its name; what
   stayed unchanged in the contract (§5.11).
   Also: the contract gains `Roles()`; a module declares its roles in its `perm` package as its permissions;
   `module.Check` verifies both directions; the list of what the kernel still names of `llm-gateway` (§11), as
   known exceptions, issue 189.
2a. **Amendment of ADR 0060**, a dated section at its end (D-23 to D-30):
   - the principle: the logic of roles and permissions is the kernel's, the data of a module are the module's;
     roles are declared by their owner with an explicit order; `inference` and `usage-viewer` are the gateway's,
     `connection-user` the broker's; a role that crosses owners is the kernel's, and why; who may name whom, and
     `Also`; references are checked at the first read;
   - the consequence "a new built-in role needs a migration that renames a colliding custom role" is replaced for
     a release that rolls: the name is added to the reserved names by a migration that rolls (`NOT VALID`), the
     rename is not possible while old binaries run, `pandokos upgrade complete` refuses while a tenant holds a
     custom role with a built-in name, and what a new role allows must not be usable before that completion;
   - alternatives recorded: a name with the reserved prefix `pandokos-` (no collision at all; rejected for the
     name's sake, by the maintainer); a `Roles` list kept in the kernel with only the new role declared outside
     (rejected: the maintainer's principle); role rows in the database (rejected already by this ADR).
2b. **ADR 0082**, a dated line in its amendments: L-24 allows the replacement of a check of reserved names by a
   wider list, `NOT VALID`, for the named constraints, and why an older binary survives it.
2c. **`docs/requirements/README.md`, AZ-03**: "Pandokos ships immutable built-in tenant roles: owner, admin,
   credential manager, auditor, developer, read-only, and the roles each module declares (usage viewer and
   inference for the LLM gateway, connection user for the credential broker) (the organization roles are in
   ORG-08)"; R6 added to its release column for the new role. KRN-03 or the requirement that lists what a module
   declares gains "roles" if it enumerates them. Nothing else of the requirements changes.
3. **`docs/operations/connections.md`**: what a connection is, the schemes with one example each (placeholders,
   never a value that looks real), the status, the access list, the private mark and its key, the discard rule,
   the five audit actions, the gate after an upgrade. It says that calls arrive with a later release of the
   module and does not name a sprint.
4. References: `docs/operations/configuration.md` (the key), `docs/operations/audit.md` (the actions),
   `docs/operations/roles.md` (the roles' new permissions; the row `connection-user`, a workload role as
   `inference`, the sentence "a person can hold every role but `inference`" corrected to both; which module
   declares which role; the two-part rule of use; that `inference` does not hold `connection:use`; the new
   description of `credential-manager`), `README.md:41` ("fourteen built-in roles"),
   `docs/operations/declarative.md` only if it lists role names, the upgrade guide (the check of
   `upgrade complete` on custom roles, beside the gate), `CONTRIBUTING.md` "Adding a module" (the role of use:
   `DeclareRoles`, `Roles()`, the reserved name, the rule of the completion), the draft release notes of v0.6, the upgrade guide (the
   gate), `docs/architecture/` where the modules are listed, `CONTRIBUTING.md` "Modules" (step: add the module to
   `internal/composition`), the draft release notes of v0.6 if the file exists.
5. `planning/`: the epic's line "Decisions it implements" and the board's status are the orchestrator's; do not
   edit `sprint.md` except §13 at closing.

Commit: `docs: ADR 0098, connections of the credential broker`. **Done when:** T-R158 and
`TestReferenceDocuments` pass; no document names a sprint outside `planning/` and the ADRs.

## Part F — Verification (an agent that wrote none of the parts)

1. Read sprint.md; for each row of §9 find the test by its ID, read it, and judge whether it proves the row. A
   test that asserts less than its row is a finding.
2. Walk §8: each decision has code and a test.
3. Walk `CONTRIBUTING.md`, "Adding a module", step by step.
4. Run: `go build ./... && go vet ./...`; `golangci-lint run`; `go test ./... ` **without**
   `internal/modules/llmgateway/limits` (`go list ./... | grep -v llmgateway/limits`), filtered; `go test -race
   ./internal/modules/credentialbroker/...`; `make generate-check secrets`; `make test-upgrade`.
5. Roles: the first thirteen lines of the role golden against `git show v0.5.0:` of the same file differ only by
   the four `connection:*` permissions of §5.6; `listRoles` of a tenant in a test prints the v0.5 names in the
   v0.5 order plus one; `git diff origin/main --stat -- '*/migrations/sql/'` shows the broker's 0028, the kernel's
   0029 and the probe only; no file under `local/` changed.
5a. Search: `grep -rn 'Reveal(' internal/modules/credentialbroker --include=*.go | grep -v _test`; `git diff
   origin/main --stat -- internal/modules/llmgateway .github/workflows` (expected: the linter-forced lines only,
   no workflow); `git diff origin/main --name-only -- '*/migrations/sql/00[0-2][0-7]*'` (expected: empty).
6. Signatures and sign-off: `git -c gpg.ssh.program=ssh-keygen -c
   gpg.ssh.allowedSignersFile=.github/allowed_signers log --format='%h %G? %s' origin/main..HEAD` shows `G` on
   every line; `git log --format='%B' origin/main..HEAD | grep -ci 'co-authored\|generated with'` is 0.
7. Report: findings by severity with file and line; the deviations each part declared, with a judgement; what §13
   "As built" must say. Fix nothing: the orchestrator assigns the fixes.
