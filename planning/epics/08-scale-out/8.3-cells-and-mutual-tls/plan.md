# Sprint 8.3 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1 … C12, D1 … D3, E, F.
- Suggested grouping after part B: **G1** = C1 to C4 (the pin); **G2** = C5 to C8 (the move), independent of
  G1 except the pinned-cell check of the import's preflight (one call of `tenant.Pin`, stubbed in A);
  **G3** = C9 to C12 (mutual TLS), independent of G1 except the pin call in the certificate path;
  **G4** = D1 to D3, after G1 and G3. The tests of `test/cells` (T-1293, T-1294, T-1312 to T-1314) turn green
  only when G1, G2 and, for the certificate case of T-1293, G3 are done. A, B, E and F are one agent each.
- Because the risk class is high: **C1 (the guard in `store.DB`), C6 to C8 (import and release, which run with
  triggers off) and C10 (credential selection and the certificate path) are reviewed by an agent that did not
  write them**, with §5.1, §5.4 to §5.7 and §5.10 as checklists; the migration is reviewed against §5.11 line
  by line.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for. No co-author line, no attribution line, no
   tool footer, no link to a session and no mention of an assistant or of a model in any commit message, pull
   request title or description, comment, review, release text or file. One commit for A, one for B, one per
   step of C and of D (message given with the step), one for E, one for F if something is found.
2. **One migration (`0019`, the text of §5.11), ten operations and one problem code in
   `api/openapi/admin.v1.yaml`, six permissions, four configuration keys, no new requirement in any `go.mod`
   of the product (`crypto/tls`, `crypto/x509` and pgx's `PgConn.CopyTo`/`CopyFrom` are enough), no GitHub
   Action the workflows do not already use, no new container image pin.** If something seems to need more,
   stop and ask.
3. **Do not touch `.github/workflows/release*.yml`.**
4. **Never invent a version, a digest, a checksum, a commit hash, an option name or an address.** The HAProxy
   image of T-1295 is the one already pinned in `deploy/compose/replicas/compose.haproxy.yaml`
   (`grep -n 'image:' deploy/compose/replicas/compose.haproxy.yaml`); HAProxy directive names come from its
   documentation at that version. If a command cannot be run, say so in the pull request and leave the value
   out.
5. **No secret in code, tests, logs, fixtures, bundles kept in the repository, values files or rendered
   manifests.** Keys, passwords and private keys of tests are generated at run time into the test's directory.
   Every suite that runs `tenant-move`, starts a process or handles a private key scans its outputs with the
   canary set (`test/instance/canaries.go`), which gains: both key-encryption keys of a pair of cells, the
   clear data key of the fixture tenant, the transfer user's password, the client private keys. No bundle is
   committed as a fixture: tests make their own.
6. Every SQL statement of `internal/tenantmove` is a string constant in `inventory.go`. No statement is built
   from a table name, a column name or a value at run time; the tenant reaches a statement through
   `app.tenant_id` or a bound parameter. T-R119 holds this.
7. A pool cell (no `tenancy.pinned_tenant`, no `client_ca_file`) must behave as before this sprint: no
   existing test is changed except those the design lists under "Changed tests". A test that fails and is not
   in that list is a finding: stop and ask.
8. A gap in sprint.md is a question to the orchestrator, not a choice. The plan is written for the
   recommendations of the open points; O-2 must be decided before C8, O-4 before C4, O-7 and O-8 before C10.
9. Text in English, in the style of the existing guides: what, why, how to check.

## Environment

- Go and Docker are available. `make db-up` and `make valkey-up` start the test PostgreSQL and Valkey;
  `make test` needs both. The test cluster's superuser (the one `dbtest` already uses to create databases)
  creates the transfer user of A3.
- Runs locally: levels U, D, K, M, C, V, H and R, and S if `make test-sdk` runs today. **CI only**: level X
  (`make test-compose`), level N (`make test-kind`), the transit suite (`make test-transit`) unless
  `make transit-up` works here. The product image cannot be built here. Say in the pull request what ran where.
- Privilege roles are cluster-wide: tests that create roles (the transfer user) use a random suffix and drop
  them at cleanup, with the `REVOKE SET ON PARAMETER` first (a role holding a parameter privilege cannot be
  dropped).

## Part A — Scaffolding (commit: `chore: sprint 8.3 scaffolding: the cells harness, client certificates and the transfer user for tests, stubs`)

Nothing in part A changes behaviour. After it: `make check` passes, every existing test passes.

### A1. Facts to confirm before anything else

Run each; a different answer is a question to the orchestrator.

| Fact | Command |
|---|---|
| Next free numbers | `ls docs/adr | tail -3` (0083 is the last); `ls internal/store/migrations/sql | tail -1` (0018); `grep -rhoE 'T-1[0-9]{3}' planning docs test internal | sort -u | tail -1` (T-1283); the same for `T-R`, `M[0-9]+` in `docs/reference/metrics.md`, `TM-`, `TB-`, `L-` |
| pgx has `CopyTo` and `CopyFrom` on `PgConn` | `go doc github.com/jackc/pgx/v5/pgconn.PgConn.CopyTo` |
| The transfer user works on the test database | the two statements of §5.4 as the superuser, then as that user `BEGIN; SET LOCAL session_replication_role = replica; ROLLBACK;` |
| What `InboundCredential` returns for an absent, an empty and a malformed header, per family | read `internal/family/*/` adapters and `internal/gateway/handler.go` (`authenticate`); write the answer in the commit message of B |
| Where the last bodies of `tenant_residue` and `tenant_erasure_access` are | `grep -n 'FUNCTION pandokos.tenant_residue\|FUNCTION pandokos.tenant_erasure_access' internal/store/migrations/sql/*.sql` (0017 is the last) |
| The counter keys of a tenant expire by themselves | read the key lifetimes in `internal/limits` (Valkey store); the answer goes into the move guide's last step (E2) |
| The usage ledger's `key_id` column accepts a UUID string, and `principal_kind`'s check | `grep -n 'key_id\|principal_kind' internal/store/migrations/sql/*.sql` |

### A2. `test/testcert`

`func (c *CA) IssueClient(uris []string, dns []string, opts ...ClientOption) (certPEM, keyPEM []byte, err error)`
with `WithValidity(notBefore, notAfter)`, `WithoutClientAuth()`, `WithCommonName(string)`;
`func (c *CA) Bundle(others ...*CA) []byte`; `func ClientFiles(tb, ca, uris, dns, opts...) (certFile, keyFile string)`
(mode 0600, under `tb.TempDir()`). Extended key usage `ClientAuth` unless the option says otherwise. Unit tests
next to the existing ones.

### A3. `test/dbtest`: the transfer user

`func TransferUser(tb testing.TB, db *Database) (user, passwordFile string)`: `CREATE ROLE <pandokos_transfer_<rand>>
LOGIN INHERIT BYPASSRLS IN ROLE pandokos_owner PASSWORD …` and the `GRANT SET ON PARAMETER`, by the superuser;
cleanup revokes and drops. `PlainOwnerMember(tb, db)` gives a member of the owner without the two rights, for
T-1299. The password is registered with the canary set.

### A4. `test/cells`

`cells.Pair(tb) *Pair` with `Pool`, `Silo *topology.World` (two databases, two key-encryption key files, two
store prefixes, one fake provider shared) and `Edge *httptest.Server` (routes by `Host`: `pool.test`,
`silo.test`; a `SetRoute(host, world)` for the cut-over); `(*Pair).StartSilo(pinned tenant.ID)`;
`cells.Move(tb, from, to *topology.World, tenantID string, opts ...MoveOption) *MoveResult` (runs export,
rewrap, import, and, with `WithRelease(name)`, release, each as `instance.Binary` with the world's
configuration file; `MoveResult{Bundle string; Outputs [][]byte}`); `WithoutSecrets()`. `topology.World` gains
what this needs and no more: the configuration file path, the direct database address, `Env(extra ...string)`.
A `main_test.go` like `test/topology`'s (services required, never skipped in CI).

### A5. Stubs so that part B compiles

Types and functions with the signatures of §5 and bodies that return `errors.New("not implemented")` or the
zero value: `internal/tenant/pin.go` (complete: it is ten lines); `store.Options.Pin`, `store.ErrTenantNotPinned`;
`authn.Options.Pin`, the reason constants of C9, `authn.KindCertificate`, `CertificateIdentity`,
`AuthenticateCertificate`; `internal/tenantmove` (`Inventory`, `Manifest`, `ReadManifest`, `WriteManifest`,
`Export`, `Rewrap`, `Import`, `Verify`, `Release`, their option and report structs); the `tenant-move`,
`certificate-scope` and `certificate-mapping` commands registered and answering exit 1; the configuration keys
parsed and ignored. No migration yet.

Verification of A: `make check && make db-up valkey-up && make test`.

## Part B — Tests first (commit: `test: sprint 8.3 tests, failing: the pin, the move of a tenant, client certificates`)

Every test of §9 is written and fails for the right reason (not a compile error, not a missing service). The
commit message lists the failing tests. Tests that need migration `0019` use a helper that fails with "schema
18" until C9 adds the file.

### B1. Where each test lives

| Tests | File |
|---|---|
| T-1284, T-1315 | `internal/config/tenancy_test.go`, `client_ca_test.go` |
| T-1285 | `internal/tenant/pin_test.go` |
| T-1286, T-1287, T-1320 | `internal/store/pin_db_test.go`, `certificate_scope_db_test.go` |
| T-1288, T-1316, T-1317, T-1321 | `internal/authn/pin_db_test.go`, `certificate_test.go`, `certificate_fuzz_test.go`, `certificate_db_test.go` |
| T-1289, T-1326, T-1327 | `internal/admin/pin_db_test.go`, `certificate_scopes_db_test.go`, `certificate_mappings_db_test.go` |
| T-1290 to T-1292, T-1311, T-1328 | `cmd/pandokos/cellpin_db_test.go`, `tenantmove_db_test.go`, `certificates_db_test.go` |
| T-1293, T-1294, T-1312 to T-1314 | `test/cells/silo_test.go`, `contract_test.go`, `move_test.go`, `canary_test.go` |
| T-1295 | `test/compose/bridge_test.go` (tag `compose`) |
| T-1296 to T-1302, T-1304 to T-1310 | `internal/tenantmove/*_test.go`, `*_db_test.go` |
| T-1303 | `test/transit/tenantmove_test.go` (its tag) |
| T-1318 | `internal/store/migrations/upgrade_0019_db_test.go`; the lint case in `test/isolation/lint_rolling_test.go` |
| T-1319, T-1331 | `test/isolation/certificates_test.go`, `spec.go`; `test/isolation/erasure_test.go` |
| T-1322, T-1323 | `internal/gateway/credential_selection_test.go`, `internal/server/client_cert_test.go` |
| T-1324, T-1333 | `test/e2e/mtls_test.go` |
| T-1325 | `test/sdk/…/client_certificate_test.go` (each language the module has) |
| T-1329, T-1330 | `internal/declare/…_test.go`, `internal/tenantexport/…_test.go` |
| T-1332 | `test/topology/certificate_revocation_test.go` |
| T-1334 | `internal/telemetry/…_test.go` |
| T-1335, T-1336, T-1337 | `test/chart/…_test.go`, `test/kind/install_test.go` (sub-step) |
| T-R117 to T-R121 | `test/repo/cells_test.go`; TB-11 and TM rows in `test/repo/threatmodel_test.go` |

### B2. Notes the test writer needs

- **The fixture tenant of the move** (`internal/tenantmove/fixture_test.go`, reused by `test/cells` through an
  exported helper in `test/fixture`): built through the store API and the administration handlers, never by
  raw inserts, so that it is what a real tenant is. It has a row in every moved table of §5.5: two service
  accounts, a custom role and assignments, two provider credentials (one revoked), three virtual keys (one
  pinned to a credential, one revoked), a tenant issuer and a subject mapping, a platform issuer that lists
  it, a certificate scope and a mapping, limit rules of each kind and a platform limit rule, a model grant
  and a restriction, a metadata key policy, a tenant price list, a managed user with a local account and an
  identity, a membership of a platform-managed user, a support action, an event destination with a delivered
  and a dead-lettered event, usage records in three months (one before the destination's oldest partition),
  rollups, limit events, forty audit rows. A **second tenant** with the same shape and its own canaries is
  always present at the source and at the destination.
- **Equality** in T-1305 and T-1312 is by `SELECT *` ordered by primary key through the superuser, compared
  as text, table by table; not by the tool's own digests.
- **T-1293** builds the "valid credential of another tenant in a silo" honestly: tenant B is exported from the
  pool and imported into the silo's database with a configuration that has no pin, while the silo runs pinned
  to A. The test then presents B's key (and B's token and certificate) to the silo's gateway directly and
  expects `401`; it also expects `/readyz` to turn `503` within the check's interval (set to 1 s by the
  test-only environment variable the job reads, as other intervals are in `test/topology`).
- **T-1290** has one sub-test per tenant state (`active`, `suspended`, `deleting`, closed with kept records)
  and per role.
- **T-1306** injects failures with a `tenantmove.Hooks` struct (unexported fields set through
  `export_test.go`), not with build tags.
- **T-1322** is table-driven over the families' credential headers and the rows of §5.10; the request's TLS
  state is set on `http.Request.TLS` directly.
- **T-1323** includes a resumed session (a client with a session cache connecting twice): the second request
  authenticates as the first.
- **T-R119** parses Go files with `go/parser` and looks at string literals and constants, as the existing
  repository tests of statements do.
- Canary scans use the existing helper; a suite that handles a bundle walks every file of it.

Verification of B: `go vet ./... && go test ./... 2>&1 | tee local/8.3-b.txt`; the failures are the new tests
and only them.

## Part C — Implementation

### C1. The pin in the store — `feat(store): a cell pinned to one tenant opens transactions for that tenant only`

Files: `internal/tenant/pin.go`, `internal/store/tx.go`, `internal/store/db.go`, `internal/store/errors.go`,
`internal/config/tenancy.go`, `internal/config/keys.go`, `scope.go`.

1. The two keys of §5.1 with their validation, scope `installation`, in the settings fingerprint and the
   configuration reference.
2. `store.Options.Pin`; `DB` keeps it; `WithTenant`, `ActInTenant` and the `bind` of `Provision` check
   `Pin.Allows(id)` first and return `ErrTenantNotPinned`; `store.Tx` carries the pin and `InTenant` checks
   it. Each refusal calls the `OnPinRefusal func(guard string)` of the options (the metric and the line are
   wired in C4).
3. Every place that builds a `store.DB` (`serve`, `kek`, `usage`, the people commands, tests' helpers) passes
   the pin from the configuration. `migrate` does not open a `store.DB` and is not concerned.

Verification: `go test ./internal/tenant/ ./internal/config/ ./internal/store/ -run 'Pin|Tenancy'` (T-1284 to
T-1286).

### C2. The pin in authentication — `feat(authn): a principal of another tenant is refused by a pinned cell`

Files: `internal/authn/pin.go`, `authn.go`, `reasons.go`, `internal/admin/authfail.go` if it lists reasons.

After each mechanism produced a principal (key, token; certificate in C10), and in the key path right after
the directory lookup named the tenant (before the tenant-scoped read that C1 would refuse with a `500`):
`Failure{Reason: ReasonTenantNotPinned}` with no tenant, so that the existing failure recorder writes nothing
in a tenant's log. The reason joins the documented list and the reason inventory test.

Verification: T-1288 (key and token cases).

### C3. The pin in administration — `feat(admin): a pinned cell answers 404 for another tenant and refuses to create one`

Files: `internal/admin/admin.go` (`decide`), `tenants.go` (`createTenant`), `problem.go`,
`api/openapi/admin.v1.yaml` (`ProblemCode` gains `cell_pinned`; `createTenant` documents `409`), regenerate
(`make generate`).

`decide`: for an operation whose scope is a tenant, a path tenant the pin does not allow is `not_found` before
any lookup, for every kind of principal. `createTenant`: `409 cell_pinned`, detail "this cell serves one tenant".
`listTenants` needs nothing (the database holds one). Support actions go through `ActInTenant` and are already
refused; `decide` gives them the `404`.

Verification: T-1289; the OpenAPI drift test.

### C4. Start, the check job, telemetry — `feat(serve): a pinned cell refuses to start with another tenant and turns not ready if one appears`

Files: `cmd/pandokos/cellpin.go`, `serve.go`, `process.go` (job registry), `internal/store/queries/sql/cells.sql`
(the one call of `cell_other_tenants`, through sqlc) — **needs migration `0019`; if C9 has not landed, add the
migration file here with the full text of §5.11 and let C9 build on it**; `internal/telemetry` (M76, M77),
`internal/health` (the check `cell`), the log reference.

Sequence in `serve`, for every role: schema check, then `cell tier`, then, pinned, the count; more than zero:
the line and exit 1. `process.run("every", "cell-pin-check", …)` every 60 s (interval overridable for tests by
the mechanism other jobs use). The readiness check fails while the last count is above zero. `OnPinRefusal`
increments M76 and writes `tenant refused by the cell pin` (rate-limited as other repeated lines are).
`config check` reports the tier.

Verification: T-1287, T-1290 to T-1292, T-1334; T-R108 (the job inventory) after adding the job to its list.

### C5. The inventory, the bundle, export — `feat(tenantmove): the inventory of a tenant's rows; the bundle; export`

Files: `internal/tenantmove/inventory.go`, `bundle.go`, `conn.go`, `export.go`.

1. `inventory.go`: `type Table struct{ Name string; Class Class; Export, Import, Delete, Count string }` and
   `var Inventory = []Table{…}` in the order of §5.5, each statement a constant. Tenant filters: `tenant_id =
   (SELECT pandokos.current_tenant_id())` for tables with the column; for `tenant` its `id`; for
   `local_account`, `user_identity`, `membership_role`, `tenant_price_rate`, `outbox_dead_letter` and the
   like, the join that leads to the tenant (read each table's keys in the migrations; T-1296 tells what was
   missed). Dependencies: `provider`, `provider_endpoint`, `model` (visible to the tenant: read the predicate
   from the resolver's query, do not restate it differently), `platform_issuer`. The four directory rebuilds
   are `INSERT … SELECT` constants copied in meaning from the triggers that maintain them.
2. `conn.go`: connect to `database.direct_address` with `--user` and the password file, TLS settings of the
   configuration; `checkRights` (the two rights, each with the statement to run); `setTenant` (`SELECT
   set_config('app.tenant_id', $1, true)`).
3. `bundle.go`: the manifest of §5.6 (strict decoding, version 1, relative file names matching
   `^tables/[a-z_]+\.copy$`), `DIR.partial` then rename, modes 0600 and 0700, SHA-256 while writing.
4. `export.go`: preflight; one `REPEATABLE READ READ ONLY` transaction; `PgConn.CopyTo` per table into the
   file and the hash; the head from `audit_chain`; the ledger from the migration table; after commit, the
   platform audit row (through the existing audit function for host actions, in a platform-scope
   transaction with triggers on).

Verification: T-1296 to T-1301.

### C6. Re-wrap — `feat(tenantmove): the data keys of a bundle move from one key-encryption key to another`

Files: `internal/tenantmove/rewrap.go`, `copytext.go` (reader and writer of `COPY` text rows: tab-separated,
backslash escapes, `\N`; bytea as `\\x…`), `cmd/pandokos/vaultstart.go` (export `buildKeyProviders` for two
configurations without starting anything else).

The steps of §5.6 `rewrap`. Only `tenant_data_key.copy` is rewritten; the credential and destination files are
read to verify. The destination's `kek_version` is the version name its configuration marks active. The clear
data key is a `vault.DataKey`, zeroed at the end. `copytext` has its own round-trip test and fuzz target if the
reader is hand-written (add it to `make fuzz`).

Verification: T-1302; T-1303 where the transit suite runs.

### C7. Import and verify — `feat(tenantmove): import a bundle as it is, in one transaction that proves itself; verify`

Files: `internal/tenantmove/import.go`, `verify.go`.

1. Preflight exactly as the table of §5.6; every refusal collected, exit 3.
2. `ensure_usage_partitions_range(first, last)` in its own transaction (the transfer user is a member of the
   owner and may execute it).
3. One transaction: `setTenant`; `SET LOCAL session_replication_role = replica`; dependencies (insert when
   absent, by constants with `ON CONFLICT DO NOTHING` after the preflight proved there is no conflict);
   `CopyFrom` per file in inventory order; the four rebuilds; the re-export into hashes and the comparison;
   commit. `--without-secrets`: skip the files named in §5.6 and run the constant `UPDATE` that revokes the
   credentials (it is in `inventory.go`; the constraint `(state = 'revoked') = (secret IS NULL)` must hold).
4. After commit, triggers on: `tenant.move_in` in the tenant's log and in the platform's; the cache
   notification; `receipt.json`.
5. `verify.go`: the comparison alone, `REPEATABLE READ READ ONLY`, with the prefix rule for `audit_event`
   (rows up to the manifest's head `seq`).

Verification: T-1304 to T-1308, T-1310.

### C8. Release and the command — `feat(tenantmove): release a moved tenant at the source; the tenant-move command`

Files: `internal/tenantmove/release.go`, `cmd/pandokos/tenantmove.go`, `main.go`, the CLI reference.

`release` as §5.6: preflight (receipt, state, name, verify); the tail of the audit log saved; one transaction
in replica mode with the constant deletes in reverse order; the catalogue-driven zero count (the list of
tables with a `tenant_id` column from `information_schema`, counted through a constant `SELECT count(*) FROM
pandokos.<t>`-per-table map in `inventory.go`: a table the catalogue has and the map lacks rolls back); the
platform audit row inside the same transaction, written **before** `SET LOCAL session_replication_role` or
after `RESET` so that it is sealed by its trigger. The command: flags and exit codes of §5.6; the password
only from `--password-file`; `-o json`.

Verification: T-1309, T-1311, T-R119; then `go test ./test/cells/ -run 'Move|Silo'` (T-1293 key and token
cases, T-1312 to T-1314).

### C9. Migration, queries, identity — `feat(store): certificate scopes and mappings (migration 0019); the identity of a certificate`

Files: `internal/store/migrations/sql/0019_cells_mutual_tls.sql` (the text of §5.11; section 3 written out:
copy the two function bodies from migration `0017` unchanged, add `'certificate_mapping', 'certificate_scope'`
to the array of `tenant_residue` and the two `DELETE` lines with their counts to `tenant_erasure_access`,
before the service accounts are removed), `make migrations-sum`, `internal/store/queries/sql/certificates.sql`
(`CertificateScopeLookup`, `CertificatePrincipal`, `RecordCertificateAuthFailure`, and the CRUD of both tables
for C11), `make generate`; `internal/authn/certificate.go` (`CertificateIdentity` only);
`test/isolation/spec.go` and `lint*.go` (the two tables, the three functions; T-R77's list of migrations).

`CertificateIdentity` uses `leaf.URIs` and `leaf.DNSNames`; normalisation as §5.10; the result must satisfy the
table's check constraint (T-1317 compares against the same regular expressions, kept in one Go file with a
comment naming the constraint).

Verification: T-1316 to T-1320, T-1331; `go test ./test/isolation/... ./internal/store/migrations/...`.

### C10. The listener and the certificate path — `feat(gateway): client certificates on the inference listener, mapped to service accounts`

Files: `internal/config/config.go` (`ListenerTLS.ClientCAFile`, `ClientMaxLifetime`; validation of §5.9; the
keys only on `listeners.inference`), `internal/server/server.go`, `internal/authn/certificate.go`,
`internal/gateway/handler.go`, `cmd/pandokos/serve_gateway.go`, `internal/telemetry`, the log reference.

1. Server: `ClientCAs` from the bundle, `ClientAuth: tls.VerifyClientCertIfGiven` on the inference listener
   when the key is set; nothing on the others. The two lines of §5.9.
2. `AuthenticateCertificate` as the six steps of §5.10, with the pin (C2) at step 4; the caches keyed by
   `(kind, identity)`; invalidation on the `issuers` and `tenant:<id>` payloads the listener already handles.
3. Handler: the selection table of §5.10. The leaf is `r.TLS.PeerCertificates[0]` when `r.TLS != nil` and
   `len(VerifiedChains) > 0`; nothing else is a certificate. The literal is the constant
   `authn.CertificatePlaceholder = "client-certificate"`, compared after the family's own extraction of the
   credential.
4. Usage: the principal carries the mapping's ID where a key principal carries the key's ID, so the ledger's
   `key_id` holds it (D-25). No new column.
5. The authentication metric's mechanism attribute gains `certificate`; no attribute carries the identity.

Verification: T-1315, T-1321 to T-1324, T-1333, T-1288 (certificate case), T-1293 (certificate case).

### C11. Administration, CLI, documents — `feat(admin): certificate scopes and certificate mappings: API, CLI, declarative documents, tenant export`

Files: `api/openapi/admin.v1.yaml` and `make generate`; `internal/admin/certificates.go`; `internal/authz`
(six permissions and the built-in roles, as §5.12; the permission page is regenerated); `cmd/pandokos/client.go`
and a `certificates.go`; `internal/declare` (two kinds); `internal/tenantexport` and
`docs/reference/tenant-export.v1.schema.json` (two members).

Model each handler on its issuer counterpart (`platform_issuers.go`, `subject_mappings.go`): validation
messages, idempotency, audit, pagination, the escalation check. Map the constraint names
`certificate_scope_overlap` and `certificate_scope_pattern_key` to `409 conflict`,
`certificate_mapping_identity_in_scope` to `400 invalid_request`, the scope's foreign key on delete to
`409 conflict`.

Verification: T-1326 to T-1330; the OpenAPI drift test, the route-permission inventory, the role matrix test.

### C12. Across processes and SDKs — `test: certificate revocation across processes; provider SDKs with a client certificate`

Files: `test/topology`, `test/sdk`. Make T-1325 and T-1332 pass; fix what they find in C10.

Verification: `go test ./test/topology/ -run Certificate`; `make test-sdk`.

## Part D — Chart, Compose reference, CI

### D1. The chart — `feat(deploy): the chart mounts client certificate authorities; values of a silo cell`

Files: `deploy/helm/pandokos/values.yaml`, `values.schema.json`, `templates/` (the gateway and `single`
deployments, the helper that lists managed keys), `Chart.yaml` (version raised by one minor; `appVersion` as
the release process sets it, not here), `ci/silo.yaml`, `ci/mtls.yaml`.

`tls.inference.clientCA` as §5.13: exactly one of `secret` and `configMap`; schema `dependencies` on
`tls.inference.secret`; mounted read-only next to the listener's certificate. `ci/silo.yaml` sets
`config.tenancy.pinned_tenant` to a placeholder UUID and its own database and store prefix.

Verification: `make chart-tools chart-lint` (T-1335, T-1336); the static chart tests in `test/repo`.

### D2. The bridge reference — `docs(deploy): a reference edge for a bridge: hosts to cells, with and without TLS passthrough`

Files: `deploy/compose/bridge/haproxy.cfg`, `hosts.map`, `README.md`; `test/compose/bridge_test.go`.

Two frontends as §5.3. No certificate or key in the directory (the configuration names paths). T-1295 mounts
the directory into the pinned image and runs `haproxy -c -f`; the routing case starts two stub backends.

Verification: `make test-compose` in CI; T-R121 locally.

### D3. Cluster sub-step and CI — `test(kind): a silo release of the chart; ci: the cells suite and the new fuzz targets`

Files: `test/kind/install_test.go` (the sub-step of §7), `.github/workflows/ci.yml` (only if the `test` legs
do not already run every package: they do, so the change is the fuzz list), `Makefile` (`fuzz`: 
`FuzzReadManifest`, `FuzzCertificateIdentity`, the `copytext` target if C6 added one).

Verification: the `kind` and `compose` jobs of the pull request.

## Part E — Documentation and decision records (commit: `docs: sprint 8.3: cells, the move of a tenant, mutual TLS; ADR 0084 to 0086`)

### E1. New guides

- **`docs/operations/cells.md`**: pool, silo, bridge; the two keys; the four refusals and what a caller sees;
  start and the running check, with the lines and metrics; how a silo gets its tenant (D-5); the bridge: the
  rules of §5.3, DNS-only and proxy forms, the reference, the cut-over; that privilege roles are cluster-wide
  (a silo has its own PostgreSQL cluster, or shares one knowingly); one Valkey or prefix and one
  key-encryption key per cell.
- **`docs/operations/tenant-move.md`**: when to move; prerequisites (same version and schema in both cells,
  the transfer user with its two statements and what to answer a database administrator who asks why, where
  both keys are reachable); the procedure as a numbered list (suspend, wait, export, re-wrap, import, verify,
  edge, resume, check, release, destroy the bundle, drop the user); the table of what moves (the inventory;
  T-R118 compares); the consequences of §5.5; the fallback of re-entry and what it loses; how to go back
  before the release (resume at the source, remove nothing) and after it (a move in the other direction);
  the audit rows of both sides; exit codes.
- **`docs/operations/mutual-tls.md`**: the two keys; passthrough or direct only, with the table of §5.13 and
  the warning of R-8; identities and their normalisation; scopes and mappings with a SPIFFE example
  (`spiffe://example.org/ns/payments/sa/batch`); which credential wins, the literal, an SDK example per
  family; the reasons; revocation and rotation (the table of §5.9); what is recorded where.

### E2. Changed pages

`docs/operations/configuration.md`, `tls.md` (the authority bundle; restart to change), `load-balancer.md`
(passthrough), `kubernetes.md` (the values; a cell is a release; the Service form of passthrough),
`deployment.md`, `roles.md` (the transfer user is not a runtime role), `database.md`, `backup-and-restore.md`
(a restored pool backup does not start as a silo; a bundle is not a backup), `tenant-export.md` and
`tenant-deletion.md` (what they are not: a move), `usage.md` (`key_id` of a certificate request),
`audit.md` (the move's actions; a moved chain), `tokens.md` (a third mechanism), `upgrade.md` (`0019` rolls);
`docs/reference/` logs, metrics, permissions, admin-api, failure-behaviour, data-flows; the security model in
`docs/architecture` (TB-11, TM-71 to TM-80; TM-04 and the replay table: mutual TLS is built and is
sender-constrained); the architecture pages on tenancy and authentication; `README.md` links.

### E3. Decision records (status `proposed`, date of the commit; index in `docs/adr/README.md`)

- **0084 — The pin of a silo cell, and the bridge.** Context: ADR 0016 named the key and the tiers. Decision:
  D-1 to D-6, D-26. **Amends** ADR 0016 (what "refuses" means: four places; the bridge is host routing at an
  edge the platform runs) and ADR 0067 point 6 (kept records of a deleted tenant count as another tenant for
  a pin). Alternatives recorded: a guard in authentication only; routing by header or by credential; a
  router inside the product.
- **0085 — Moving a tenant between cells.** Decision: D-7 to D-16. **Amends** ADR 0016 ("a documented export
  and import procedure" becomes this tool), ADR 0067 point 5 (one named package removes a tenant's rows from
  Go, as constants, for a tenant that exists elsewhere), ADR 0029 (constant `COPY` statements outside sqlc)
  and ADR 0069 (the tenant export stays non-importable; the move's bundle is a different, operator-only
  artefact). Alternatives recorded: O-1's policies, logical replication, dump and restore of a whole
  database, the destination holding the source's key, re-entry as the procedure.
- **0086 — Mutual TLS: authorities, certificate scopes and mappings.** Decision: D-17 to D-25. **Refines**
  ADR 0005 point 3. Alternatives recorded: tenant self-service identities, authorities as data, a forwarded
  certificate header, fingerprint pinning, revocation lists, a principal kind of its own.
- History lines ("changed by ADR 008x, sprint 8.3") on 0005, 0016, 0019, 0029, 0045, 0055, 0062, 0066, 0067,
  0069, 0083, each one sentence.

### E4. Planning files

`planning/roadmap.md` and `epic.md` (the "Delivered by" paragraph of 8.3, the epic's risk answered: the
offline step is checked twice and re-entry stays the fallback); the draft of the v1.0 release notes
(the three sentences of §11); `sprint.md` front matter `status`.

Verification of E: `go test ./test/repo/...` (the document tests, T-R117, T-R118, T-R120, T-R121, the ADR
index test).

## Part F — Verification (no commit unless something is found)

1. `make check` (format, vet, lint, generate-check, secrets, vuln).
2. `make db-up valkey-up && make test`; `make test-sdk`; `make previous-binary && make test-upgrade`;
   `make fuzz FUZZTIME=30s` for the new targets.
3. `make chart-tools chart-lint`.
4. CI: the `compose`, `kind`, transit and SDK jobs.
5. The exit criteria, run alone, output kept for the pull request:
   `go test ./cmd/pandokos/ -run TestPinnedStartRefusesOtherTenants -v`;
   `go test ./test/cells/ -run 'TestSiloRejectsAnotherTenantsCredential|TestMovePoolToSilo' -v`.
6. The definition of done of §10, line by line, with the evidence in the pull request: the tests that failed
   after B; the exit tests' runs; the time `test/cells` and `internal/tenantmove` add to `make test`; what
   ran in CI only; the answers to the facts of A1.
7. A fresh reading of `git diff --stat` against the rules: one migration; the API document changed by ten
   operations and one code; no `go.mod` of the product changed; `release*.yml` untouched; no new action or
   image pin; `git grep -n "DELETE FROM pandokos\." -- '*.go' ':!internal/store/queries'` names only
   `internal/tenantmove/inventory.go`.
8. Canary: `make secrets`; no bundle, key or certificate file in `git status --ignored` outside `local/`.
9. Leftovers in the test cluster: `SELECT rolname FROM pg_roles WHERE rolname LIKE 'pandokos_transfer_%'`
   returns nothing after the suites.

## What the implementer does not do

- Give a runtime role a grant, a policy or a setting for the move; store the transfer user or its password in
  configuration; create or drop that user from the product.
- Build a move with the tenant in service, a resumable import, an encrypted bundle, or a route that creates a
  tenant with a chosen ID.
- Read any header as a client certificate; add client certificates to the administration or health listener;
  add revocation lists, OCSP, certificate reload or fingerprint pinning.
- Replace a check constraint, drop or rename anything, or add a trigger to an existing table in migration
  `0019`.
- Put a tenant, a certificate identity or a cell name in a log line, a metric or a span.
- Commit a bundle, a key, a certificate or a password; tag anything; change the release workflows or
  `test/upgrade/PREVIOUS`.
- Write a version, digest, checksum or option name that no command or document it read produced.
