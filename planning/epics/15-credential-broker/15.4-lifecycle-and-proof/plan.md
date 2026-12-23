# Sprint 15.4 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (SQL, signatures, statements,
  the API document's content, the key) and the order of work; where the two disagree, sprint.md wins and the
  disagreement is reported.
- **One pull request**, on the branch the orchestrator creates from `main` after the second pull request of 15.3
  is merged. Each part is run by an agent that reads sprint.md, this file and the rules below, and nothing of an
  earlier conversation.
- This plan was written on the branch of 15.3's second half while it was being built. **Part A begins by reading
  the merged code** and listing what differs from what this plan assumes (§12 of sprint.md, "What could not be
  verified").

## Rules for the implementer

The orchestrator's rules for every agent apply as they are: commits signed and signed off in the maintainer's
name with no other trailer and no mention of a tool; no push, branch, merge or rebase; the secret scan (values
built at run time, never an allowlist entry); English, generic, no integrator named anywhere and no provider
named in the guides; which tests to run while working and before closing a part; never the tests of
`internal/modules/llmgateway/limits`; never `make db-down` or `make valkey-down`; a clean tree and a short report
with the deviations. For this sprint:

1. **Tests first.** Part B writes every test of §9, confirms each fails for the right reason, and commits them
   alone. Later parts never weaken, skip or delete one; a test that turns out wrong is corrected in a commit of
   its own that says why.
2. **No stop.** Where this plan is silent or wrong: verify in the code, take the most conservative resolution
   that keeps the guarantees of sprint.md (refuse rather than allow; no write rather than a write; no kernel
   change), continue, and declare the deviation.
3. **The kernel is not changed.** A part that finds it needs a non-test file under `internal/kernel`, or any file
   under `internal/modules/llmgateway`, does not make the change: it takes the resolution that avoids it and
   declares it. If none exists, it makes the smallest general change, in a commit of its own, and the report
   says so first: it is evidence for KRN-06 and §5.10 must be corrected.
4. The whole suite, `make test-upgrade` and `make vuln` run once, in part F. While working: targeted tests. Before
   closing a part: `go build ./...`, `go vet ./...`, the linter as in CI (0 issues), the touched packages, and
   always `./test/repo/ ./test/ownership/`. The migration adds `./internal/kernel/store/... ./test/isolation/`;
   an API operation adds `./test/apitest/... ./internal/cli/`. No `-count=1`.
5. After a change of a number or a list, `grep` for the old value under `test/` and in `*_test.go`: tests behind
   a build tag (`container`, `compose`, `kind`, `drill`, `chart`, `transit`, `idp`, `upgrade`) run in CI only.
   `make generate` after a change of a query file, of the API document or of the permissions; the generated
   files are committed with the change.
6. No canary, client secret or token of a test is a literal next to a name that the secret scan reads: build
   them at run time (`testutil` has the helpers the tests of 15.1 to 15.3 use). `make secrets` after each commit.
7. `.github/workflows/release*.yml` is never touched. `ci.yml` is not expected to change (part D).

## Expected values

| What | Before (after 15.3) | After |
|---|---|---|
| Schema version; probe | 34; `0035_probe.sql` | 35; `0036_probe.sql` |
| Kernel migrations | 0029, 0031, 0033 | unchanged |
| Module migrations | 0028, 0030, 0032, 0034 | + `0035_connection_lifecycle.sql` |
| Tables of the module | 8 | 8 |
| Permissions of the module | 7 (ranks 1120 to 1180) | 12 (to 1230) |
| Operations of the administration API | 283 (the fourteen of the broker included; confirmed in part A) | 293 |
| Tags of the module | `connections`, `oauth-applications` | + `tenant-connections`, `organization-connections` |
| Export kinds of the binary | kernel + gateway | + `connection` (170), `connection_call` (180) |
| Sections of the module | tenant `connections` (110) | + organization `oauth_applications` (90) |
| Worker jobs of the module | `Connection hygiene` | + `Connection call retention` |
| Configuration keys | | + `credential-broker.call.record_retention` |
| Definer functions in the isolation spec | | + `organization_oauth_application_connections` |
| Test IDs | to T-1834, T-R169 | T-1835 to T-1864, T-R170 to T-R172 |

Every number above that a test asserts is found with `grep` before it is changed; the table is corrected in the
report where part A reads something else.

## Part A — Reading the base, and scaffolding (no behaviour)

**A0. Read the merged 15.3 and report the differences.** For each, one line in the report, and the conservative
resolution where it differs:

1. The registration of the hygiene job (`module.go:55-58` on the branch read: inside `if db :=
   k.DB[module.RoleWorker]; db != nil`, before the check of the administration role). The retention job goes in
   the same block.
2. **The fence of a return in flight** (§5.5): `call/callback.go` compares the grant with what the take of the consent
   returned (`TestConsentRevokedAfterTheTake`, `TestConsentOvertaken`). C4 adds `stopped_by IS NULL` to
   `StoreConsentGrant`, for the first consent of a connection. Also confirm the statements C4 names
   (`RevokeConnectionGrant`, `DeleteConnectionGrant`, `DeleteConnectionConsent`, `DeleteConnectionCredential`,
   `LockConnectionByName`). 15.3 also ended with: the tenant's id inside the state, no `connection_consent_take`,
   `secret_version` on an application, `lease_until` as the fence of a queued revocation, a definer
   `connection_revocation_take` that goes tenant by tenant.
3. The columns of the eight tables against the two lists of §5.4 (`\d` on a migrated database or the migration
   files). The lists in part C3 are corrected to the catalogue; the catalogue wins.
4. The count of operations, the tags, the last rank, the last test IDs, the organization section orders in use.
5. The names of `13 As built` deviations of 15.3 that touch what this sprint reads (statuses, codes, the fake
   provider of `test/instance`, the helper that plays a consent).
6. What the oversight of provider credentials answers for disable and revoke in a tenant that is being deleted,
   and in each later state (`404` or `409`): T-1864 pins it and C4 answers the same.

**A1. Scaffolding**, one commit, no behaviour and nothing a test of part B needs to fail for the right reason:

- `internal/modules/credentialbroker/export.go`, `movecheck.go`, `retention.go`, `cbadmin/calls.go`,
  `cbadmin/oversight.go`, `cbdeclare/applications.go`: package clause and the doc comment of what the file holds.
- `internal/modules/credentialbroker/queries/sql/lifecycle.sql`: the header comment only.
- `test/probe/sql/0035_probe.sql` is **not** renamed here (part C1 does it with the migration).

Verify: `go build ./... && go vet ./... && go test ./test/repo/ ./test/ownership/`.

## Part B — Tests first (failing, committed alone)

**B0. Read Keycloak before writing the tests that use it.** With `make idp-up` (the stack may be up already: do
not stop one you did not start), on the running server and its `/.well-known/openid-configuration`:

1. the realm members that make a refresh token single-use, and that they are accepted by `--import-realm` of the
   pinned version;
2. the introspection and revocation endpoints, how a confidential client authenticates at them, and what the
   introspection answers for a token of another client of the realm (active, `client_id`, `username`);
3. the administration call that ends a person's sessions (the existing `keycloakAdmin.do` is the transport), and
   that a refresh token of that person is refused afterwards;
4. that a client with `publicClient: false`, `standardFlowEnabled`, the PKCE attribute `S256` and
   `serviceAccountsEnabled` (on the second client) imports and behaves as §7 says; that the realm shows no
   consent page for the first;
5. whether `upstream.tls.ca_file` takes a file with two certificates (read `internal/config` and the transport
   that loads it; if not, the test's API uses a certificate issued by the authority `up.sh` already makes, whose
   path `local/idp/env` gives).

Write what was found as comments of `test/idp/broker_test.go`. A proof that cannot be made on this server is
written against the fake provider of 15.3 in `test/instance` instead, under the same ID, and the report says
which and why. **No assertion about Keycloak is written from memory.**

**B1. The tests**, by file (IDs of §9):

| File | Tests |
|---|---|
| `internal/modules/credentialbroker/migrations/migration0035_db_test.go` (or the file the module's migration tests use) | T-1835 |
| `internal/modules/credentialbroker/cbadmin/calls_db_test.go` | T-1836, T-1837 |
| `internal/modules/credentialbroker/retention_db_test.go` | T-1838 |
| `internal/config/broker_test.go` | T-1839 |
| `internal/modules/credentialbroker/export_test.go`; `internal/apigen` golden | T-1840 |
| `test/apitest/…` (the export through the API, beside the existing export test) | T-1841 |
| `internal/modules/credentialbroker/movecheck_test.go` | T-1842 |
| `internal/modules/credentialbroker/lifecycle_db_test.go` (beside T-1685) | T-1843 |
| `internal/modules/credentialbroker/cbadmin/oversight_db_test.go` | T-1844 to T-1847, T-1864 |
| `internal/modules/credentialbroker/cbadmin/application_connections_db_test.go`; `test/isolation` | T-1848 |
| `internal/modules/credentialbroker/cbdeclare/applications_test.go`, `sections_test.go` | T-1849, T-1850 |
| `internal/cli/connections_test.go` | T-1851 |
| `test/instance/broker_schemes_test.go` | T-1852, T-1853, T-1861, T-1863 (two instances, as the tests of 15.2 that read a change on another instance) |
| `test/idp/broker_test.go` (tag `idp`), `test/idp/keycloak-broker-realm.json.tmpl`, `test/idp/up.sh`, `test/idp/compose.yaml` | T-1854 to T-1858 |
| `test/e2e/deletion_test.go` or a file beside it | T-1859 |
| `test/cells/connections_test.go` | T-1860 |
| `test/upgrade/…` (tag `upgrade`) | T-1862 |
| `test/repo/…` | T-R170, T-R171, T-R172 |

Notes that bind the tests:

- **T-1841 and T-1861, "the stored bytes"**: the test reads, as the owner, every `bytea` value of the module's
  tables for the tenant and searches each output for its hexadecimal form (with and without `\x`) and its
  standard and URL base64 forms, besides the plaintext canaries. One helper, used by both tests and by T-1860.
- **T-1852**: the service is an `httptest` TLS server with a certificate of `test/testcert` that the instance
  trusts; one handler per scheme, which answers `401` with a constant body unless the exact header and value are
  present, and records every `Authorization` and custom header it saw so that the test asserts the Pandokos key
  was never among them.
- **T-1853**: the credentials are a key of a platform service account, a key of an organization service account,
  and a token of each through an issuer and a mapping (the helpers of `test/instance` for tokens of an
  organization). The status and body are whatever the code answers today: the test asserts a refusal (4xx), no
  row of `connection_call` and no request at the service, and pins the status it read.
- **T-1854 to T-1858** start one instance with `PANDOKOS_UPSTREAM_PROXY_URL` at `testutil.ConnectProxy` and the
  authorities file, as the tests of the second half of 15.3 do (read their start function and reuse it; if it
  lives in `test/instance`, export the smallest helper rather than copy it). The test's API introspects each
  bearer token at Keycloak with the realm's third client and answers `200` with the `client_id` and `username`
  it was told, `401` otherwise. Time: `UPDATE pandokos.connection_grant SET access_expires_at = now() - interval
  '1 minute'` as the owner, in the tenant's session setting.
- **T-1856, the replayed token**: the test cannot read the stored refresh token (nothing returns it). It obtains
  the first one by playing the token exchange itself with a second consent of the same person and client, **or**
  asserts the rotation from Keycloak's side only (the admin API's count of the client's sessions and that each
  forced renewal's token is new and active). B0 decides which the server supports; the weaker form is declared.
- **T-1860** follows `TestOrganizationMovesBetweenCells` (`test/cells/organization134_test.go`) step for step
  and adds connections before the export and calls after the release. The external API and the fake provider
  are reachable from both cells (one process, two instances). Before the export, as the owner at the source,
  `access_expires_at` of both OAuth grants is moved back, so the first call at the destination cannot be served
  by a moved access token. The fake provider records every token request with the address it came from and
  compares, itself, the client secret and the refresh token with the values it issued; the test asserts one
  client-credentials and one refresh request from the destination, both accepted, and none from the source after
  the release. The fixture has no private connection.
- **T-1845, the return in flight**: the test takes the consent's row as the return does (the data plane's
  function, through the call package's test seam or by holding the fake provider's token answer), commits the
  revoke, then lets the exchange finish, and asserts no row of `connection_grant`: with an earlier grant for both
  revocations, with none for a stop from outside. If the merged 15.3 has no
  seam to hold the exchange, the fake provider's token endpoint blocks on a channel the test closes.
- **T-R170** reads the catalogue of a migrated database (the helper of T-1657) for `bytea` columns of the tables
  each module's `Tables()` returns, and the module's `Lifecycle().Move` for `Columns`, `Tables` and
  `CheckSecrets`. It must pass for `llm-gateway` unchanged; if it does not, the rule is narrowed to what holds
  for both and the report says how.
- **Changed tests of earlier sprints** (§9) are changed in this part, in the same commit, each to its new
  expectation; `TestTenantExportOfV04` takes its kinds from a fixed list of the files of
  `test/fixtures/v0.4/tenant-export` joined with the binary's kinds by name, so that a kind of v0.4 that
  disappears from the binary still fails it.

Verify: each new test fails for its reason (compile failures are grouped behind the smallest stubs, declared);
`go vet ./...`; the linter; `go test ./test/repo/ ./test/ownership/` fail only on T-R170 to T-R172 and the lists
that part C fills. Commit: tests only.

## Part C — Implementation

### C1. The migration and the statements

`internal/modules/credentialbroker/migrations/sql/0035_connection_lifecycle.sql`; `git mv
test/probe/sql/0035_probe.sql test/probe/sql/0036_probe.sql` (and what names its number); the isolation spec; the
merged-migrations lists.

```sql
-- pandokos:compatible-from 27
-- Records of calls read by time; a stop of a connection from outside the tenant; the connections of the
-- tenants of an organization that use one of its OAuth applications.

CREATE INDEX connection_call_started_idx ON pandokos.connection_call (tenant_id, started_at, id);

ALTER TABLE pandokos.connection
    ADD COLUMN stopped_by text,
    ADD COLUMN stopped_reason text,
    ADD COLUMN stopped_at timestamptz,
    ADD CONSTRAINT connection_stopped CHECK (
        (stopped_by IS NULL) = (stopped_reason IS NULL)
        AND (stopped_by IS NULL) = (stopped_at IS NULL)
        AND (stopped_by IS NULL OR (NOT enabled
                                    AND stopped_by IN ('platform', 'organization')
                                    AND char_length(stopped_reason) BETWEEN 1 AND 500)));
GRANT UPDATE (stopped_by, stopped_reason, stopped_at) ON pandokos.connection TO pandokos_admin;

CREATE FUNCTION pandokos.organization_oauth_application_connections(
        p_application_id uuid, p_after_tenant uuid, p_after_connection uuid, p_limit integer)
    RETURNS TABLE (tenant_id uuid, connection_id uuid, connection_name text, enabled boolean, consented boolean)
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text := pg_catalog.current_setting('app.tenant_id', true);
    v_org      uuid;
    v_version  integer;
    v_left     integer := LEAST(GREATEST(COALESCE(p_limit, 0), 0), 201);
    t          uuid;
    r          record;
BEGIN
    IF (SELECT pandokos.organization_scope()) THEN
        v_org := pandokos.current_organization_id();
        SELECT a.version INTO v_version FROM pandokos.organization_oauth_application a
         WHERE a.id = p_application_id AND a.organization_id = v_org;
    END IF;
    IF v_version IS NOT NULL THEN
        FOR t IN SELECT l.tenant_id FROM pandokos.organization_tenant_links(v_org) l
                  WHERE p_after_tenant IS NULL OR l.tenant_id >= p_after_tenant
                  ORDER BY l.tenant_id LOOP
            EXIT WHEN v_left <= 0;
            PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
            FOR r IN SELECT c.id, c.name, c.enabled,
                            EXISTS (SELECT 1 FROM pandokos.connection_grant g
                                     WHERE g.tenant_id = c.tenant_id AND g.connection_id = c.id
                                       AND g.settings_version = c.settings_version
                                       AND g.application_version = v_version
                                       AND (g.refresh_id IS NOT NULL
                                            OR (g.access_id IS NOT NULL AND g.access_expires_at > pg_catalog.now()))) AS consented
                       FROM pandokos.connection c
                      WHERE c.tenant_id = t AND c.application_id = p_application_id
                        AND (p_after_tenant IS NULL OR t > p_after_tenant
                             OR p_after_connection IS NULL OR c.id > p_after_connection)
                      ORDER BY c.id LIMIT v_left LOOP
                tenant_id := t; connection_id := r.id; connection_name := r.name;
                enabled := r.enabled; consented := r.consented;
                RETURN NEXT;
                v_left := v_left - 1;
            END LOOP;
        END LOOP;
    END IF;
    PERFORM pg_catalog.set_config('app.tenant_id', COALESCE(v_prev, ''), true);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.organization_oauth_application_connections(uuid, uuid, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.organization_oauth_application_connections(uuid, uuid, uuid, integer)
    TO pandokos_admin;
```

What is contract in it, and what the implementer adapts to the merged 0034 and to the lints (L-14, L-18, L-22,
L-24), declaring each adaptation:

- **The binding is explicit, and it is the security of the function.** The owner's policy on
  `organization_oauth_application` is `USING (true)` (`0034…sql:80-81`), so the definer sees every organization's
  applications: the `WHERE a.organization_id = v_org` is what confines it, and the tenants come from the
  organization of the session, never from an argument. Without an organization session, or for an application of
  another organization, no tenant is visited.
- The name and shape of `organization_tenant_links` and of the grant's "current versions" are those of 0034
  (`oauth_application_tenants`, `connection_hygiene`): read them there. The output column names collide with
  table columns in PL/pgSQL: qualify every column, as above, or use `#variable_conflict use_column`.
- The session setting of the tenant is restored on every path; the function has no dynamic SQL.
- The guard trigger of `connection` advances `settings_version` only for the members it lists
  (`0034…sql:145-160`), and the three new columns are not among them: a stop keeps the grant, and T-1844 asserts
  it. The trigger is not replaced.

`test/isolation/spec.go`: the three columns in the admin role's column grants of `connection`; the index; the
function in `SecurityDefiner`; `EXECUTE` for `pandokos_admin` only.

`queries/sql/lifecycle.sql` (names are contract; the text follows the module's existing statements):

| Statement | What it does |
|---|---|
| `ListConnectionCalls :many` | `SELECT` the nine columns of `connection_call` (not `tenant_id`) `WHERE tenant_id = current tenant` and, each when its argument is not null: `started_at >= from`, `started_at < to`, `connection_name = $`, `actor_id = $`, `request_id = $`, `(started_at, id) < (cursor)`; `ORDER BY started_at DESC, id DESC LIMIT $` |
| `DeleteConnectionCallsBefore :execrows` | `DELETE FROM connection_call WHERE (tenant_id, id) IN (SELECT tenant_id, id FROM connection_call WHERE started_at < now() - make_interval(hours => $1) ORDER BY started_at LIMIT $2)` |
| `StopConnection :one` | `UPDATE connection SET enabled = false, stopped_by = $, stopped_reason = $, stopped_at = now() WHERE id = $ AND stopped_by IS NULL RETURNING …`; no row means already stopped from outside |
| `ClearConnectionStop` | Folded into the existing statement that updates a connection: when the new `enabled` is true, the three columns become NULL. The statement returns the previous `stopped_by` (a CTE or `RETURNING` with the old row, as the module's update already does for its audit detail) |
| `ListOrganizationOAuthApplicationConnections :many` | `SELECT * FROM pandokos.organization_oauth_application_connections($1, $2, $3, $4)` |

The reads of a connection (`GetConnection`, `ListConnections`) return the three columns.

Verify: `make generate`; `go test ./internal/kernel/store/... ./test/isolation/ ./internal/modules/credentialbroker/migrations/... ./test/repo/ ./test/ownership/`
(T-1835, T-1655, T-1656, T-1657, T-R154 pass).

### C2. Permissions, the records of calls, the retention

- `perm/perm.go`: the five permissions of §5.8, with their descriptions, scopes, ranks, `InTenant` and named
  roles exactly as the table. `make generate` (the permission reference and the role golden).
- `api/openapi/admin.v1.yaml`: `listConnectionCalls` (§5.2), with `x-pandokos-permission: connection_call:read`,
  the parameters `Limit` and `Cursor` by reference and the five filters inline or as components named
  `ConnectionCallFrom`, `ConnectionCallTo`, `ConnectionCallConnection`, `ConnectionCallServiceAccount`,
  `ConnectionCallRequestID`; the two schemas. The description says: newest first; a cursor is valid only with the
  filters it was issued for; a record says that a call began and nothing of its outcome; the records are removed
  after `credential-broker.call.record_retention`.
- `cbadmin/calls.go`: the handler, on the module's `session`/`inTenant`/`read` helpers and the cursor encoding of
  `listConnections` (a cursor carries `started_at`, `id` and a digest of the filters; a cursor whose digest
  differs is `400`, the way the usage records' cursor is checked: read
  `internal/modules/llmgateway/gwadmin` for the helper and reuse the kernel's if it is in the kit).
- `internal/config/broker.go`: the key in `Broker.Call` (`RecordRetention time.Duration`,
  `yaml:"record_retention"`), default `2160h`, validation "24h to 87600h, whole hours" with the message form of
  `events.retention` (`internal/config/events.go:94-96`), `serveDef` only, the variable; `internal/config/keys.go`
  and the configuration reference in part E.
- `cmd/pandokos/modules.go`: `credentialbroker.Options.CallRecordRetention`.
- `retention.go`:

```go
// callRetention removes the records of calls older than keep, tenant by tenant.
type callRetention struct{ db *store.DB; log *slog.Logger; keep time.Duration }

func (c *callRetention) Run(ctx context.Context)            // at start, then every hour, until ctx ends
func (c *callRetention) pass(ctx context.Context) (removed int64, err error)
```

  Constants: interval one hour, batch 5000, 30 seconds per tenant. The list of tenants is the kernel's
  `ListTenantsForWorker`, read as the gateway's retention reads it. The first error of a pass is returned after
  every tenant was tried; `Run` logs `connection call retention failing` at most once an hour with `error_class`,
  `sqlstate`, `failures`, and `connection call retention applied` with `records` when a pass removed any.
- `module.go`, `Register`: `r.Job(module.RoleWorker, "Connection call retention", …)` in the block of the hygiene
  job (`if db := k.DB[module.RoleWorker]; db != nil`).

Verify: `go test ./internal/modules/credentialbroker/... ./internal/config/ ./test/apitest/... ./internal/cli/ ./test/repo/ ./test/ownership/ ./test/topology/`
(T-1836 to T-1839; the CLI test of every operation fails until C6: allowed, declared).

### C3. The export kinds and the move part

- `export.go`: the slice of §5.1; `module.go`: `ExportKinds()` returns it.
- `make generate` (the export schema). The fake of the writer's tests, `internal/cli/cli_test.go` and
  `test/sdk/tenant_export_test.go` were changed in part B.
- `lifecycle.go`: `movePart()` gains `Columns` and `CheckSecrets` (not `ExportWarnings`: nothing calls it, §5.4). The two column lists are
  package variables beside `movedTables`, in catalogue order (A0.3).
- `movecheck.go`: `checkSecrets` as §5.4, reading with `move.ReadRows(dir, move.TenantTablePath(tenantID, table))`
  as `internal/modules/llmgateway/gwmove/part.go:152-200` does. Field positions are constants derived from the
  column lists (an `indexOf` at package initialisation that panics on a missing name, so that a renamed column
  fails at start and not at a move). A row with fewer fields than the list is an error.

Verify: `go test ./internal/modules/credentialbroker/... ./internal/kernel/tenantexport/... ./internal/kernel/move/... ./internal/apigen/... ./internal/cli/ ./test/sdk/... ./test/repo/ ./test/ownership/`
(T-1840 to T-1843, T-R170, T-1392, T-1684, T-1685).

### C4. Oversight

- `api/openapi/admin.v1.yaml`: the eight operations of §5.5 and the one of §5.6, copied in shape from the
  credentials' oversight (`listTenantCredentials` … `revokeTenantCredential`,
  `listOrganizationTenantCredentials` …): path parameters by the same components, `x-pandokos-permission`,
  `x-pandokos-reason: required` and the body `RequiredReason` on the four changes, the answers `200` with
  `Connection` (or `ConnectionList`), `400`, `401`, `403`, `404`, `500`, `503`. The two tags with
  `x-pandokos-owner: credential-broker`. `Connection` gains

```yaml
stopped:
  type: object
  additionalProperties: false
  required: [by, reason, at]
  description: Present while the connection is disabled by the platform or by the organization. Enabling the connection removes it.
  properties:
    by: {type: string, enum: [platform, organization]}
    reason: {type: string}
    at: {type: string, format: date-time}
```

  and the schema `OAuthApplicationConnection` with its list. The descriptions of disable and revoke say, in the
  words of the credentials' ones: the reason is mandatory and is recorded in the audit log of the tenant and on
  the connection, where the tenant reads it; the tenant can enable the connection again; revoke also destroys the
  stored credential or the consent, tells the external service where the application has a revocation address,
  and cannot be undone.
- `cbadmin/oversight.go`: one type for the side, as `credentialSide` in
  `internal/modules/llmgateway/gwadmin/credentials.go:137-170` (the module does not import the gateway: the
  thirty lines are written again, on `admin.Base`). The read handlers call the module's existing `read`/`view`.
  `stop(ctx, side, tenant, connection, reason, revoke bool)`:
  1. open the tenant's session through the side; `404` as §5.5; read the tenant's state: being deleted or
     beyond answers what A0.6 read, here, before any write;
  2. lock the connection with `LockConnectionByName`; `404` when it is not there;
  3. `StopConnection`; when it returns no row and `revoke` is false, answer the connection as it is;
  4. when `revoke`, by the connection's type: `DeleteConnectionCredential` and `DeleteConnectionGrant` (static,
     client credentials); for a connection of an application, in an active tenant `RevokeConnectionGrant` (its
     answer is `service_revocation`; an empty answer is `nothing_to_revoke`), in a suspended tenant the grant
     view is read first, then `DeleteConnectionGrant` and `DeleteConnectionConsent`, and the answer is `not_sent`
     when the view had a token, `nothing_to_revoke` otherwise. Never the "nothing to revoke" refusal;
  5. the audit row (`audit.RecordTenant`, action and detail of §5.5) unless nothing was written;
  6. commit; answer the view.
- `cbadmin/connections.go` (the tenant's update): the detail `stop_cleared`. `cbadmin/consent.go`
  (`StartConnectionConsent`): the refusal of §5.5 for a connection with `stopped_by`, beside the existing
  refusals (`admin.InvalidState`). The enumeration `ConnectionServiceRevocation` gains `not_sent` and its
  description; the answer of the two oversight revokes is `Connection` with the audit detail carrying it, and
  the body gains nothing else.
- `cbdeclare/sections.go` (the tenant's plan): the conflict of §5.5; the entry of the document has no `stopped`
  member and the export does not write one.
- The list of §5.6: handler in `cbadmin/oversight.go` in the session of the organization (opened the way the
  application handlers of 15.3 open it), `404` for an unknown application name, the cursor a pair of IDs.

Verify: `make generate`; `go test ./internal/modules/credentialbroker/... ./test/apitest/... ./test/isolation/ ./internal/kernel/authz/... ./test/repo/ ./test/ownership/`
(T-1844 to T-1848, T-1850, T-1864, the role matrix and the cross-tenant tests; T-1863 in C7).

### C5. The organization's document

- `cbdeclare/applications.go`: the entry type with the eleven members of §5.7 (YAML and JSON names equal to the
  API's), unknown members refused as in the module's tenant section. The section, with the real members of
  `declare.Section` (`internal/kernel/declare/kernel_sections.go:70-84`): `{Key: "oauth_applications", Kind:
  declare.KindOrganization, Order: 90, New: func() any { return new([]OAuthApplication) }, Validate: …, Read: …,
  Export: …, Steps: []declare.Step{{Order: 90, Plan: …}}}`, no `AnyKind`. `cbdeclare.Sections()` returns both.
- Comparison rules: `scopes` as a set; `authorization_params` as a map; `revocation_url` absent equals empty;
  `enabled` absent means true; `description` absent equals empty; **`client_auth` absent means `basic`**, so a
  document without it against an application with `post` plans an update line to `basic`. The conflict and update texts are those of
  §5.7, constants of the package.
- The update's request is the `PUT` of 15.3 with every member of the document and no `client_secret`.

Verify: `go test ./internal/modules/credentialbroker/cbdeclare/... ./internal/kernel/declare/... ./test/repo/ ./test/ownership/`
(T-1849).

### C6. The CLI

`internal/cli/connections.go` and a file beside it for the two new groups, on the generated client only:

| Command | Operation |
|---|---|
| `pandokos connection calls --tenant T [--connection N] [--service-account ID] [--request-id R] [--from … --to …] [--limit n] [--all]` | `listConnectionCalls` |
| `pandokos tenant-connection list\|get\|disable\|revoke --tenant T [NAME-OR-ID] --reason "…"` | the four of the platform |
| `pandokos organization-connection list\|get\|disable\|revoke --organization O --tenant T [NAME-OR-ID] --reason "…"` | the four of an organization |
| `pandokos organization oauth-application connections --organization O NAME` | the list of §5.6 |

Flags, output and paging follow `tenant-credential` and `organization-credential`
(`internal/cli/credentials.go:279`, `identity.go:900`). `make generate` for the CLI reference if it is generated.

Verify: `go test ./internal/cli/ ./test/apitest/... ./test/repo/` (T-1851, T-219).

### C7. The end-to-end proofs pass

Nothing new is built here: the tests of `test/instance`, `test/e2e` and `test/cells` of part B are run and what
they find is fixed in the module. A failure whose cause is in the kernel follows rule 3.

Verify: `go test ./test/instance/ -run 'Broker' ./test/e2e/ -run 'Deletion|Connection' ./test/cells/ -run 'Connection'`
(T-1852, T-1853, T-1859, T-1860, T-1861, T-1863) and, with the stack of `make idp-up`, `go test -tags idp ./test/idp/
-run 'Broker'` (T-1854 to T-1858).

## Part D — CI, container, chart, upgrade

- `test/idp/up.sh` renders the second realm beside the first with the same `sed` (secrets hexadecimal, generated
  there), `chmod 0644`, and appends to `local/idp/env` the variables the broker's tests read
  (`PANDOKOS_TEST_IDP_BROKER_*`: issuer, the three client identifiers, their secrets, the person). The names
  avoid the words the secret scan reads next to a value; the file is not committed.
- `test/idp/compose.yaml`: one more read-only volume line for Keycloak,
  `../../local/idp/keycloak-broker-realm.json:/opt/keycloak/data/import/pandokos-broker.json:ro`. **No image line
  changes; no digest is written.** `down.sh` removes the rendered file with the others.
- `.github/workflows/ci.yml`: expected unchanged (`make test-idp` runs the package). If the `idp` job lists test
  names or realms, extend the list.
- `deploy/compose/compose.yaml`, `deploy/helm/pandokos/values.yaml` and the chart's schema: the key
  `credential-broker.call.record_retention` where the other keys of the broker are shown, commented at its
  default. `grep` the chart and compose tests (tags `chart`, `compose`, `kind`) for the list of keys.
- The container image: nothing.
- Upgrade: `test/upgrade` expects schema 35 and the probe 0036 (`grep -rn '0035_probe\|\b34\b' test/ Makefile
  docs/operations/upgrade.md` and the tests behind tags).

Verify: `go vet -tags 'idp upgrade chart compose kind container drill transit' ./...`; `go test ./test/repo/`.

## Part E — Documents

1. **`docs/operations/connections.md`** and **`docs/operations/connections-integration.md`** as §5.9, items 1
   and 2. The guide for integrators names no provider and no integrator; its examples use `api.example` hosts.
   The table of codes has the sixteen of `internal/modules/credentialbroker/call/problem.go:17-35`.
2. **ADR 0101 — "Records, export and oversight of connections"**, status `proposed`, in the form of 0098 to 0100.
   Decisions, one paragraph each with the alternative refused: the export kinds and why the tenant's view is the
   line; a permission of its own for the records; the retention, its default and why it is the module's key; the
   check of a bundle and the column lists; the oversight on the model of ADR 0034, the stop on the connection,
   that it is not a lock, what revoke destroys; the read across the tenants of an organization and its binding;
   applications in the organization's document and the two conflicts; the proofs at the identity provider the CI
   already runs; what is not built (§2). It names BRK-09, BRK-03, BRK-07, BRK-08, KRN-06.
3. **Amendments**, each a dated section "Amended by ADR 0101" of two to six lines: 0034 (the oversight extends to
   connections and, for an organization, to its tenants' connections); 0047 (a second realm for the broker's
   proofs); 0066 (the organization's member and its two conflicts); 0067 (the eraser proved through the binary; the
   retention of a module's records); 0069 (two
   kinds; version 1 holds); 0081 (a second job of the module); 0095 (the move part's check and columns; the checklist of what does not travel);
   0098, 0099, 0100 (what each said was 15.4's and is now built). **0088 gains the section "Evidence of the
   second module (KRN-06)"** with the table and the three paragraphs of §5.10, re-derived with `git diff --stat
   v0.5.0..HEAD -- internal/kernel ':!*_test.go' ':!*/testdata/*'`: a file in that list that the table does not
   explain is added to it, not left out.
4. **References and guides**: `configuration.md`, `docs/reference/logs.md`, `docs/reference/failure-behaviour.md`
   (the job in both tables), `audit.md`, `declarative.md`, `tenant-export.md`, `organization-move.md` (the check at `rewrap`; the checklist of §5.4 before an export, since the command prints
   none of it),
   `tenant-deletion.md`, `organizations.md`, `roles.md`, `upgrade.md`, `docs/reference/admin-api.md` if written
   by hand, the generated files, `docs/releases/v0.6.0-draft.md` (new operations, permissions, key and its
   default, the export's two files and the permissions an export now needs, the check at `rewrap`, schema 35),
   `docs/architecture/ownership.yaml` if a test asks, `CONTRIBUTING.md` (the module checklist gains: a table with
   a sealed column is in the move part's `Columns` and opened by `CheckSecrets`).
5. **`README.md`**: only the sentence "calls through a connection are not built yet" is corrected to what is
   built; the rest of the README is the epic closing's.
6. **Planning**: the epic file's 15.4 section gains the operations of the oversight and the corrections of §12;
   `sprint.md` §13 "As built"; the front matter `status`. The requirement texts (BRK-03, BRK-09, BRK-10) are
   **not** edited: the proposals stay in §12 for the maintainer.

Verify: `go test ./test/repo/ ./test/ownership/` (T-R171, T-R172, the lifecycle test that reads the export
guide); `make generate-check`.

## Part F — Verification and the closing run (an agent that wrote none of the parts)

1. `git status` clean; `git log` shows part B's commit before any of C.
2. `make check generate-check secrets`; the linter prints 0 issues.
3. The whole suite once: `go test ./...` (never `internal/modules/llmgateway/limits` alone; the suite's own
   exclusion applies as in earlier sprints).
4. `make test-upgrade` (from v0.5.0, schema 35, rolling); `make vuln`.
5. With `make idp-up`: `make test-idp`. The stack is stopped only if this run started it.
6. `go vet` with every build tag; `grep` under `test/` for `0035_probe`, the old operation count, the old
   permission count, `connections.ndjson` in lists of files.
7. **The guarantees, by hand**:
   - `git diff --stat main -- internal/kernel ':!*_test.go' ':!*/testdata/*'` and the same for
     `internal/modules/llmgateway` print nothing (or what rule 3 declared);
   - no released migration changed: `git diff --stat main -- '*/migrations/sql/00[0-3][0-9]_*.sql'` shows only
     the new 0035;
   - the ten operations each appear in the cross-tenant or cross-organization test and in the role matrix;
   - `grep -rn 'sealed' api/openapi/admin.v1.yaml docs/reference/tenant-export.v1.schema.json` finds no member;
   - `.github/workflows/release*.yml` untouched; no image line of `test/idp/compose.yaml` changed.
8. **The table of R6** (§9): for every test ID it cites, of this sprint and of 15.1 to 15.3, find the test by
   its ID in the code (`grep -rn 'T-17nn'`), confirm it ran in step 3, 4 or 5 and passed. An ID that does not
   exist, was renumbered or is skipped is written in §13 as a gap with what proves the criterion instead, or
   that nothing does.
9. §13 "As built": deviations of every part, what B0 found at Keycloak and which proofs fell back to the fake
   provider, the kernel diff, the final counts of the table of expected values, what the closing of the epic
   inherits (§11).
10. The report: tests added and changed, deviations, the open points O-1 to O-8 as built (each was implemented
    as recommended; say what reverting each would touch), and what is the maintainer's: the review of the
    decisions, the requirement wordings, the status of ADR 0098 to 0101, the closing of the epic.
