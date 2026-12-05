# Sprint 8.4 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1 … C11, D1 … D3, E, F.
- Grouping after part B: **G1** = C1 to C6 (the removal; nothing new is written), **G2** = C7 to C11 (the binding),
  which starts when G1 is merged into the branch; **G3** = D1 to D3 after G2. A, B, E and F are one agent each.
- Because the risk class is high: **C3 (the gateway and the listener lose the certificate path), C8 (the
  listener asks for certificates) and C9 (the binding check) are reviewed by an agent that did not write
  them**, with §5.1, §5.4 and §5.5 as checklists; the migration is compared with §5.2 line by line.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the maintainer's
   name (`git commit -s`; the identity is the repository's git configuration, never changed or overridden) and
   keeps the signature the configuration asks for. No co-author line, no attribution line, no tool footer, no
   link to a session and no mention of an assistant or of a model in any commit message, pull request title or
   description, comment, review, release text or file. One commit for A, one for B, one per step of C and of D
   (message given with the step), one for E, one for F if something is found.
2. **One migration (`0020`, the text of §5.2), no new operation and no new problem code in
   `api/openapi/admin.v1.yaml` (ten operations removed, two schemas and the members of §5.3 and §5.7 added), no
   new permission (six removed), one configuration key (two removed), no new requirement in any `go.mod`
   (`crypto/tls`, `crypto/x509`, `encoding/pem` are enough), no GitHub Action the workflows do not already use,
   no new container image pin.** If something seems to need more, stop and ask.
3. **Do not touch `.github/workflows/release*.yml`.** Migration `0019` is not edited (ADR 0026).
4. **Never invent a version, a digest, a checksum, a commit hash, an option name or an address.** The Keycloak
   options and client attributes of part D are the ones verified in sprint.md §12; if one behaves differently,
   stop and say so. If a command cannot be run, say so in the pull request and leave the value out.
5. **No secret in code, tests, logs, fixtures, values files or rendered manifests.** Client keys and client
   secrets of tests are generated at run time into the test's directory or into the git-ignored `local/`. Every
   suite that starts a process or handles a private key scans its outputs with the canary set
   (`test/instance/canaries.go`), which gains the client private keys and, for T-1357, the thumbprints
   (base64url and hexadecimal), subjects and names of the test certificates.
6. **Nothing of a client certificate in telemetry** (§5.7): no thumbprint, subject, name, serial or authority in
   a log line, metric, span or error text. Do not log an error of `crypto/x509`. The reason word is all a line
   says.
7. **Removal means removal** (§5.1): no alias, no deprecated flag, no commented-out code, no "formerly" in a
   guide. The record of what 8.3 built is `docs/history`, `planning/` and ADR 0086.
8. Tests first: part B is committed failing; a step of C is done when its tests pass and nothing else turned
   red. A test of an earlier sprint is changed only as §9 lists; anything else is a question.
9. A gap or a contradiction in sprint.md is raised as a question, not filled silently; a deviation that the
   code forces is recorded at the end of sprint.md under "Deviations of the implementation from the plan".
10. After any change of migrations: `make migrations-sum`, `make generate`, then `make next-binary` and
    `NEXT=incompatible make next-binary` before `TestRollingOnly` (8.3, deviation 2).

## Environment

Docker, the test PostgreSQL (`make db-up`), the test Valkey (`make valkey-up`) and the IdP rig (`make idp-up`,
`make test-idp`) run where the implementer works. If the Docker daemon is not running, start it before `make
db-up`. kind does not run there and the product image cannot be built there: the chart render tests need
`make chart-tools` (run them if the tools download; otherwise CI), the `kind`, `compose`, transit and SDK
(Python, TypeScript) suites run in CI only, and the pull request says so.

## Part A — Scaffolding (commit: `chore: sprint 8.4 scaffolding: client chains and thumbprints for tests, stubs`)

Nothing in this part changes behaviour.

### A1. Facts to confirm before anything else

Run each; a different result is a question before part B.

| Fact | Command |
|---|---|
| The base has sprint 8.3 and nothing later | `git log --oneline -1 origin/main` (expected `c9551e4` or a descendant without migration `0020`); `ls internal/store/migrations/sql \| tail -1` → `0019_cells_mutual_tls.sql` |
| Highest IDs | `grep -rhoE "T-1[0-9]{3}" --exclude-dir=local --exclude-dir=.git . \| sort -u \| tail -1` → `T-1337` before this sprint's files; the same for `T-R` → `T-R121` |
| The fake authenticators to change | `grep -rn "Authenticate(" --include=*.go internal test cmd \| grep "func "` (expected: `authn.Authenticator`, `testutil.Static`, three in `internal/gateway/*_test.go`, plus the ones in files this sprint deletes) |
| How the specification's subset states an optional member | read `docs/reference/admin-api.md` and `UsageRecord` in `api/openapi/admin.v1.yaml` (no null type: an optional member is left out of `required`) |
| How a platform-level registration is compared at the destination of a move | read `internal/tenantmove/import.go` (dependencies): whole row or named columns (needed in C6) |
| How `issuerPatch.diff` builds the audit detail | `internal/admin/issuer_fields.go` (needed in C7) |
| The Go release toolchain's `crypto/tls` behaves as §5.4 says | T-1339, written in part B, is the check; it must fail only because the key does not exist yet |

### A2. `test/testcert`

- `(*CA).IssueIntermediate() (*CA, error)`: an authority signed by the receiver (`IsCA`, path length 0), for
  the chain cases of T-1342.
- `Thumbprint(certPEM []byte) (string, error)`: unpadded base64url of the SHA-256 of the first certificate's
  DER, the `x5t#S256` value.
- `cmd/testclient`: `-dir`, `-ca NAME` (creates `NAME-ca.pem` and keeps the key in memory only), `-client
  NAME[,NAME…]` (writes `NAME.pem` and `NAME.key`, mode 0600, with the client-authentication usage and the common
  name `NAME`), `-days`. One run per authority. Used by `test/idp/up.sh` (D2). Tests in `testcert_test.go`.
- `IssueClient`, `ClientFiles`, `Bundle` and their options stay as 8.3 left them.

### A3. Stubs so that part B compiles

- `internal/authn`: `binding.go` with `confirmation(claims map[string]json.RawMessage) (thumbprint [32]byte,
  bound, ok bool)` returning `ok` and not bound, `verifyClientCertificate(...) error` returning an error
  "not implemented"; `authorities.go` with `ParseAuthorities` and `CanonicalAuthorities` returning "not
  implemented" and the typed error `AuthorityError{Index int, Rule string}`; `AuthenticateOn(ctx, presented,
  peer)` calling `Authenticate`; the five reason constants of §5.6 as constants only (added to `Reasons` in C9);
  `Attempt.Binding`.
- `internal/authz`: `Principal.CertificateBound bool`.
- `internal/config`: `ListenerTLS.RequestClientCertificate bool` with its yaml tag, accepted and unused.
- The token helpers of `internal/authn` tests and of `test/e2e`: an option that adds a `cnf` member to a minted
  token.
- Nothing is removed in part A: the 8.3 code still compiles and its tests still pass.

Verification: `go build ./... && go vet ./... && go test ./test/testcert/...`; `make test` is as green as on
the base.

## Part B — Tests first (commit: `test: sprint 8.4 tests, failing: the certificate credential is gone, tokens are bound`)

Every test of §9 "New tests" is written with its ID in the doc comment. The tests of §9 "Removed" are **not**
deleted here: each is deleted in the step of C that removes what it tests, so that the suite never has a red
test for removed behaviour and never loses coverage early.

### B1. Where each test lives

| Tests | File |
|---|---|
| T-1338 | `internal/config/request_client_certificate_test.go` |
| T-1339 | `internal/server/request_client_cert_test.go` |
| T-1340, T-1341, T-1342 | `internal/authn/binding_test.go`, `binding_fuzz_test.go` |
| T-1366, T-1367 | `internal/authn/authorities_test.go`, `authorities_fuzz_test.go` |
| T-1343, T-1344, T-1345 | `internal/authn/binding_db_test.go` |
| T-1346, T-1347 | `internal/gateway/peer_certificates_test.go` |
| T-1348 | `internal/ledger/certificate_bound_db_test.go` |
| T-1349 | `internal/store/migrations/upgrade_0020_db_test.go` |
| T-1350, T-1351 | `internal/admin/issuer_binding_db_test.go` |
| T-1352 | `test/isolation/issuer_binding_test.go` |
| T-1353 | `cmd/pandokos/issuer_binding_db_test.go` |
| T-1354 | `internal/declare/issuer_binding_test.go` |
| T-1355 | `internal/tenantexport/issuer_binding_test.go` |
| T-1356, T-1357, T-1358 | `test/e2e/bound_token_test.go` |
| T-1359 | `test/topology/binding_change_test.go` |
| T-1360 | `test/sdk/bound_token_test.go`, `test/sdk/python/test_bound_token.py`, `test/sdk/ts/bound_token.test.mjs` |
| T-1361 | `test/chart/request_client_certificate_test.go` |
| T-1362 | `internal/telemetry/binding_reference_test.go` |
| T-1363, T-1364, T-1365 | `test/idp/binding_test.go` (tag `idp`) |
| T-1368 | `internal/lifecycle/erasure_0020_db_test.go` |
| T-R122, T-R123, T-R124 | `test/repo/bound_tokens_test.go` |

### B2. Notes the test writer needs

- **T-1339** is the scratch test of §12 made permanent: a server built by `internal/server` with the key set;
  a client with `ClientSessionCache` for the resumption case, once with `MaxVersion: tls.VersionTLS12` and once
  with 1.3; the "certificate without its key" case uses a `tls.Certificate` whose `PrivateKey` belongs to
  another certificate. The handler under test records `len(PeerCertificates)`, `len(VerifiedChains)`,
  `DidResume`.
- **T-1342** builds every chain with `test/testcert`. The TM-84 case asserts that `binding` returns
  `certificate_untrusted` for a registration with `authorities == nil` **without** calling
  `verifyClientCertificate` (a seam: the function is a package variable in the test build, or the test checks
  that a leaf signed by nothing reachable is refused and that the pool passed is never nil; choose the seam).
- **T-1343** uses two registrations with one authority each, and a third without. "Expiry at request time":
  the authenticator's `Now` seam moves past `NotAfter` between two calls with the same `peer`.
- **T-1349** follows `upgrade_0019_db_test.go`: `d.MigrateTo(t, 19)`, superuser seeds (a scope and a mapping
  inserted by SQL), digests and grants before, `d.MigrateTo(t, 20)`, the assertions of §9. The canonical test
  bundle for the constraint cases is built from a `testcert` authority.
- **T-1350**: the validation table of §5.3 row by row; a non-authority is a `testcert` leaf; a 1024-bit RSA
  authority is generated in the test; "expired" uses an authority with `NotAfter` in the past.
- **T-1356 to T-1358** start the real binary (`instance`) with TLS on the inference listener
  (`test/testcert.Files`) and, except T-1358, the key set. The issuer is the local key-set issuer the e2e token
  tests already use; tokens are minted with `cnf` from `testcert.Thumbprint`. "Body equal to that of a wrong
  token": compare status, content type and body after removing the request ID.
- **T-1357** scans the process's log buffer, a scrape of the metrics endpoint and the test span exporter for:
  the thumbprint in unpadded and padded base64url and in hexadecimal (both cases), the leaf's common name, its
  URI name, its serial in decimal and hexadecimal, and the authority's SHA-256.
- **T-1360**: the 8.3 SDK tests show the HTTP client option of each SDK for a client certificate; reuse their
  setup, with a bound token as the key. Delete the old files in C3, not here.
- **T-1363 to T-1365** need D2 (the rig). They are written here against the settings D2 will write into
  `local/idp/env` (`PANDOKOS_TEST_IDP_CLIENTS_DIR`, `PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_BOUND`,
  `PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND`, `PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_X509`) and skip with a clear
  message while a setting is absent; D2 removes the reason to skip, and after D2 a missing setting fails
  `TestMain`. The Pandokos process of these tests is a second `start` helper, `startTLS`, that adds
  `cert_file`, `key_file` and the key to the generated configuration and whose `call` uses an HTTP client with
  the rig's CA and an optional client certificate. The token request to Keycloak carries the client certificate
  (`tls.Config.Certificates`).
- **T-R122** greps the names of §9 over `git ls-files`, minus the exceptions the row lists. It is red until C6.

Verification: `go vet ./... && go build ./...`; `go test ./...` fails only in the new tests.

## Part C — Implementation

### C1. Migration and queries — `feat(store): migration 0020 drops certificate scopes and mappings; issuers gain certificate binding`

Files: `internal/store/migrations/sql/0020_certificate_bound_tokens.sql` (the text of §5.2, whole);
`make migrations-sum`; `internal/store/queries/sql/certificates.sql` deleted; the issuer queries
(`GetTrustedIssuerForAuth`, `GetPlatformIssuerForAuth` and the create, update, get, list queries of both tables,
and the tenant's view of a platform issuer) gain the two columns; the usage insert and read queries gain
`certificate_bound`; `make generate`; `test/isolation/spec.go` and `lint_test.go` (two tables and two functions
out, the column grants in); `test/dbtest/lifecycle.go` (no certificate rows); delete
`internal/store/certificate_scope_db_test.go`, `internal/store/queries/certificates_db_test.go`,
`test/isolation/certificates_test.go`, `internal/lifecycle/certificate_db_test.go`.

The Go code that used the deleted queries (`internal/authn/certificate.go`, `internal/admin/certificates.go`)
no longer compiles: in this step it is reduced to what compiles without them (the certificate path answers
`kind_not_accepted`; the ten handlers answer `404`) and is deleted in C2 and C4. Keep the step small: the
purpose is a green build on schema 20.

Verification: T-1349, T-1368, T-1352 (the `Spec` part);
`go test ./internal/store/... ./test/isolation/... ./internal/lifecycle/...`; `make next-binary`,
`NEXT=incompatible make next-binary`, `go test ./test/upgrade/...` (needs `make previous-binary`); the tests
that expect schema 19 are changed to 20 (`grep -rn "version 19" test internal cmd`).

### C2. Authentication loses the certificate path — `refactor(authn): a client certificate is no longer a credential`

Files: delete `internal/authn/certificate.go`, `certificate_identity.go`, `certificate_test.go`,
`certificate_fuzz_test.go`, `certificate_db_test.go`, `certificate_helpers_db_test.go`,
`internal/resolver/failures_certificate_db_test.go`; `internal/authn/authn.go` (`KindCertificate`, the two
caches, `certMaxLifetime`, `Options.CertificateMaxLifetime`, the two `Invalidate` lines); `reasons.go` (the six
removed reasons; `certificate_expired` stays in the list); `pin_db_test.go` (T-1288 without its certificate
case); the fuzz target `FuzzCertificateIdentity` out of the Makefile and of the security model's parser table
(the table is finished in E).

Verification: `go test ./internal/authn/... ./internal/resolver/...`.

### C3. The gateway and the listener — `refactor(gateway): the credential of a request is its key or its token, nothing else`

Files: `internal/gateway/handler.go` (`CertificateAuthenticator`, `certificateAcceptor`, `verifiedLeaf`,
`certificatePlaceholder` and the precedence logic removed; `verify` is: the family's credential or `malformed`,
then `Authenticate`); `internal/server/server.go` (no `ClientCAs`, no `ClientAuth`);
`internal/config` (`ClientCAFile`, `ClientMaxLifetime`, `ClientCAs`, `ClientCANotAfter`, `ClientCACount`, their
validation, the warning, the scope row); `cmd/pandokos/serve_gateway.go` (the three lines);
`internal/telemetry` (the `certificate` kind); delete `internal/gateway/credential_selection_test.go`,
`credential_explicit_test.go`, `internal/server/client_cert_test.go`, `internal/config/client_ca_test.go`,
`test/e2e/mtls_test.go`, `test/sdk/client_certificate_test.go`, `test/sdk/python/test_client_certificate.py`,
`test/sdk/ts/client_certificate.test.mjs`, `test/topology/certificate_revocation_test.go`;
`test/cells/silo_test.go` (T-1293 without its certificate part).

The interface `gateway.Authenticator` is not changed yet (C9).

Verification: T-1346 except its "passes the peer certificates" case; T-1338's "unknown keys" case;
`go test ./internal/gateway/... ./internal/server/... ./internal/config/... ./test/e2e/... ./test/cells/...`.

### C4. Administration, authorization, CLI — `refactor(admin): certificate scopes and mappings are removed from the API, the roles and the CLI`

Files: `api/openapi/admin.v1.yaml` (ten operations, their schemas, parameters and tags), `make generate`;
delete `internal/admin/certificates.go` and its three test files, `internal/cli/certificates.go` and its test,
`cmd/pandokos/certificates_db_test.go`, `test/apitest/certificates.go`; `cmd/pandokos/main.go` and `usage.go`
(the two commands); `internal/authz/authz.go`, `roles.go`, `testdata/roles.golden` and the tests (six
permissions); `internal/admin` tests that list operations or grants (`admin_db_test.go`,
`closed_tenant_db_test.go`, `escalation_db_test.go`, `grant_classification_test.go`);
`internal/adminapi/adminapi_test.go`; `test/apitest/calls.go`; `test/isolation/api_test.go`,
`platform_test.go`, `tenant_open_test.go`, `erasure_test.go`; `docs/reference/permissions.md` and
`docs/reference/admin-api.md` as far as they are generated.

Verification: `make generate-check`;
`go test ./internal/admin/... ./internal/adminapi/... ./internal/authz/... ./internal/cli/... ./cmd/... ./test/isolation/...`.

### C5. Documents and export — `refactor(declare): no certificate kinds in declarative documents and tenant exports`

Files: `internal/declare` (`declare.go`, `parse.go`, `plan.go`, `state.go`: the two kinds), delete
`internal/declare/certificates_test.go`; `internal/tenantexport` (`tenantexport.go`, `writer.go`, the schema
through `internal/apigen/exportschema.go` and `make generate`, `writer_test.go`), delete
`internal/tenantexport/certificates_test.go`; `docs/reference/tenant-export.v1.schema.json` (generated).

Verification: `go test ./internal/declare/... ./internal/tenantexport/...`; `make generate-check`.

### C6. The move and what is left — `refactor(tenantmove): the inventory without certificate tables; nothing of the certificate credential remains`

Files: `internal/tenantmove/inventory.go` and `import.go` (the two tables), `import_db_test.go`;
`test/repo/cells_test.go` (T-R118's table; T-R120 is changed in E with the security model);
`deploy/helm/pandokos` is D1. Then `git grep` for each name of T-R122 and remove what is left in code and tests
(comments included).

Verification: T-1296, T-R118; T-R122 passes for code and tests (its documentation exceptions are closed in E:
until then run it with the `docs/` and `deploy/` paths excluded by hand and note it);
`make test` green except the tests of G2.

### C7. The two members of a registration — `feat(admin): a trusted issuer can require certificate binding and names its client certificate authorities`

Files: `internal/authn/authorities.go` (`ParseAuthorities`, `CanonicalAuthorities`, `AuthorityError`; the rules
of the validation table that concern one certificate or the bundle); `api/openapi/admin.v1.yaml` (§5.3: two
schemas, the members of seven schemas), `make generate`; `internal/admin/issuer_fields.go` (`issuerValues`,
`issuerPatch`, `validate`, `diff`, the create detail: the flag and the fingerprints), `token_issuers.go`,
`platform_issuers.go` (the read form with `client_certificate_authority_info`; the tenant's view with the flag);
`internal/cli/issuers.go` (the four flags; `get` output); `internal/declare` (the two members in both issuer
types, plan and apply with canonical comparison); `internal/tenantexport` (the members);
`internal/tenantmove/import.go` if A1 found that dependencies are compared by named columns.

1. `ParseAuthorities`: split with `pem.Decode` in a loop; refuse a block type other than `CERTIFICATE`, any
   header, any non-white-space rest; then the per-certificate rules in the table's order. Expiry is checked
   against a `now` argument (`ParseAuthoritiesAt` for the API; the gateway's loader does not refuse an expired
   authority: the chain will).
2. The rule "the flag needs an authority" is applied to the row as it will be (current values with the patch),
   inside the transaction that reads the current row.
3. An update whose canonical bundle and flag equal the stored ones is no change (no audit row).

Verification: T-1350, T-1351, T-1353, T-1354, T-1355, T-1366, T-1367, T-1352; `make generate-check`.

### C8. The listener asks — `feat(server): the inference listener can request a client certificate`

Files: `internal/config` (`RequestClientCertificate`: validation of §5.4, the scope row `installation`, the
settings fingerprint); `internal/server/server.go` (`ClientAuth: tls.RequestClientCert` on the inference
listener only, no `ClientCAs`); `cmd/pandokos/serve_gateway.go` (the start line); the configuration and log
references as far as a test compares them.

Verification: T-1338, T-1339; `go test ./internal/server/... ./internal/config/...`.

### C9. The binding check — `feat(authn): a token bound to a client certificate is accepted only with it (RFC 8705)`

Files: `internal/authn/binding.go` (`confirmation`, `binding`, `verifyClientCertificate`), `token.go`
(`verified` gains the thumbprint and `Bound`; `validate` reads `cnf` after the required claims), `tokens.go`
(`registration` gains `RequireBinding` and `authorities`; `loadRegistration` builds the pool; `token` ends with
step 15 and sets `CertificateBound`), `authn.go` (`AuthenticateOn`; `Authenticate` passes nil), `reasons.go` (the
four new reasons in `Reasons`), `stats.go` (`Binding`); `internal/gateway/handler.go` (the three-argument
interface; `r.TLS.PeerCertificates`), `cmd/pandokos/serve_gateway.go` (the adapter), `test/testutil` and the
gateway test fakes.

1. The order in `token`: peek, select, validate (with `cnf`), principal (tenant, pin, mapping, service account),
   then `binding`. A failure of `binding` is a `*Failure` with `IssuerID`, `IssuerScope`, `TenantID` and
   `Subject`, so the existing recorder audits it.
2. `binding` follows the table of §5.5 exactly, in that order. It refuses `authorities == nil` before calling
   `verifyClientCertificate`.
3. `verifyClientCertificate` never logs and never returns its `crypto/x509` error to a caller that logs it:
   `binding` maps any error to `certificate_untrusted`.
4. The comparison of thumbprints is `subtle.ConstantTimeCompare`.

Verification: T-1340 to T-1346; `go test -race ./internal/authn/... ./internal/gateway/...`;
`make fuzz FUZZTIME=30s` for the two new targets (added to the Makefile here).

### C10. Ledger and telemetry — `feat(gateway): the usage record and the authentication metric say whether a token was bound`

Files: `internal/usage/record.go` (`CertificateBound *bool`; valid only with kind `token`),
`internal/gateway/record.go`, `internal/ledger/rows.go`, `internal/admin/usage.go` and the specification's
`UsageRecord`, `internal/tenantexport` (usage rows), `internal/telemetry` (M17's attribute), the metric and log
references, `internal/cli` (the `usage list -o json` output follows the API).

Verification: T-1347, T-1348, T-1362, T-1355; `make generate-check`.

### C11. End to end, across processes, SDKs — `test: bound tokens through the binary, across processes and with provider SDKs`

Files: `test/e2e/bound_token_test.go` helpers, `test/topology` (`World.Start` with the listener's TLS files and
the key), `test/sdk` (Go; the Python and TypeScript tests run in CI).

Verification: T-1356 to T-1360 (Go part); `make test`; `make test-sdk`.

## Part D — Chart, IdP rig, CI

### D1. The chart — `feat(deploy): the chart can ask callers of the inference listener for a client certificate`

Files: `deploy/helm/pandokos/values.yaml` (`tls.inference.requestClientCertificate: false`, with a comment
pointing to the guide; `clientCA` removed), `values.schema.json` (the boolean; `true` needs
`tls.inference.secret`; `clientCA` removed from properties so that it is refused), `templates/_config.tpl`
(the managed key `listeners.inference.tls.request_client_certificate`), `templates/_secrets.tpl` (the
`clientCA` volume removed), `Chart.yaml` (`version: 0.6.0`), `ci/mtls.yaml` renamed `ci/bound-tokens.yaml` with
the boolean in the place of `clientCA`; delete `test/chart/client_ca_test.go`; `TestChartFiles` and `ciFiles`.

Verification: T-1361; `make chart-lint` (needs `make chart-tools`; otherwise CI, said in the pull request).

### D2. The IdP rig — `test(idp): Keycloak asks for client certificates and binds the tokens of two clients`

Files: `test/idp/up.sh`, `compose.yaml`, `keycloak-realm.json.tmpl`, `idp_test.go` (`TestMain`), `doc.go`;
`docs/adr/0047-identity-providers-in-the-test-suite.md` gets a history line in E.

1. `up.sh`, after the server certificate:
   ```sh
   go run ./test/testcert/cmd/testclient -dir "$dir/clients" -ca one -client bound-a,bound-b,workload-x509 -days 30
   go run ./test/testcert/cmd/testclient -dir "$dir/clients" -ca two -client bound-x -days 30
   cat "$dir/clients/one-ca.pem" "$dir/clients/two-ca.pem" > "$dir/clients/client-cas.pem"
   ```
   The directory is created 0700 like `local/idp`; the `.pem` files are made 0644 for the container (they are
   public); the client keys stay 0600 (only the tests read them). A second run keeps existing files (the tool
   does nothing when its outputs exist). A new secret `PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND`, generated and
   kept like the others; the `sed` gains `@SECRET_BOUND@` and `@CA_ONE_SUBJECT@` (the subject of authority
   `one` as Keycloak prints it: take it with `openssl x509 -noout -subject -nameopt RFC2253` and check the
   client authenticates; §12 verified the form `CN=<name>` for an authority whose subject is only a common
   name, so give the test authorities a subject of a common name only). `local/idp/env` gains
   `PANDOKOS_TEST_IDP_CLIENTS_DIR`, `PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_BOUND=workload-bound`,
   `PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND`, `PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_X509=workload-x509`.
2. `compose.yaml`, service `keycloak`: after `--import-realm` the arguments `--https-client-auth=request` and
   `--https-trust-store-file=/clients/client-cas.pem`; the volume `../../local/idp/clients:/clients:ro`. The
   image line is not changed.
3. `keycloak-realm.json.tmpl`: two clients, each with the `audience` mapper of `workload-a`
   (`https://pandokos.test/llm`) and its `organisation` mapper (`org-a`), `serviceAccountsEnabled: true`,
   `standardFlowEnabled`, `implicitFlowEnabled`, `directAccessGrantsEnabled` false, `fullScopeAllowed` false:
   ```json
   {"clientId": "workload-bound", "clientAuthenticatorType": "client-secret", "secret": "@SECRET_BOUND@",
    "attributes": {"tls.client.certificate.bound.access.tokens": "true"}}
   {"clientId": "workload-x509", "clientAuthenticatorType": "client-x509",
    "attributes": {"tls.client.certificate.bound.access.tokens": "true",
                   "x509.subjectdn": "CN=workload-x509", "x509.casubjectdn": "@CA_ONE_SUBJECT@",
                   "x509.allow.regex.pattern.comparison": "false"}}
   ```
4. The existing tests of the rig must pass unchanged: Keycloak in `request` mode serves callers without a
   certificate (§12).

Verification: `make idp-down; make idp-up && make test-idp` (T-1363 to T-1365 and every earlier test of the
rig); `curl --cacert local/idp/tls/ca.pem "$PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER/.well-known/openid-configuration"`
shows `tls_client_certificate_bound_access_tokens`.

### D3. CI — no commit expected

The `fuzz` job of `ci.yml` runs `make fuzz FUZZTIME=10s`, and the Makefile lists the targets: the changes of C2
(`FuzzCertificateIdentity` out) and C9 (`FuzzConfirmationClaim`, `FuzzParseAuthorities` in) are all it needs. The
`idp` job runs `make idp-up` and `make test-idp` already. Check `ci.yml` for any step that names a removed test,
file or value (`grep -n "mtls\|client_ca\|certificate" .github/workflows/ci.yml`); if nothing needs changing,
say so in the pull request and make no commit.

## Part E — Documentation and decision records (commit: `docs: sprint 8.4: certificate-bound tokens; ADR 0087; the certificate credential is removed from the documents`)

### E1. Requirements (`docs/requirements/README.md`)

- IAM-15 and IAM-16: the texts of §3, priority S, release by O-3 (R4 unless the maintainer says otherwise).
- SEC-02: the text of §3.
- The exclusions row "DPoP, HTTP message signatures, token exchange": "Sender-constrained tokens are covered by
  certificate-bound tokens (IAM-16); …".
- The release table and the acceptance paragraphs: R5 loses "dedicate a cell to a tenant, authenticate callers
  with mutual TLS" and "a silo cell refuses every tenant but its own; a caller authenticates with a client
  certificate"; R4 gains "dedicate a cell to a tenant, bind tokens to client certificates" and "a silo cell
  refuses every tenant but its own; a certificate-bound token is refused without its certificate" (with O-3).
  OPS-06, OPS-07 and UC-14 follow.
- §10 Standards: "mutual TLS client authentication and certificate-bound access tokens (RFC 8705)".

### E2. The guide `docs/operations/certificate-bound-tokens.md` (new) and the removal of `mutual-tls.md`

Sections, in this order:

1. **What it is and what it is not.** A token bound to a certificate; the certificate is never a credential;
   keys are not bound. One paragraph on the threat it answers (a stolen token).
2. **Before you start.** TLS must end at Pandokos (the table of fronts, from 8.3 §5.13); the identity provider
   must bind tokens (the table of point 7); the workloads have certificates from a private authority.
3. **Turn it on.** The configuration key (and the chart value); the registration's two members by CLI, API and
   declarative document; the validation rules; "an empty bundle trusts nothing; no public authority is ever
   implied".
4. **What is checked on each request**: the table of §5.5 in words.
5. **Reference configuration: Keycloak and a private authority.** Keycloak: `https-client-auth=request`, a
   trust store with the private authority only; the client with "OAuth 2.0 Mutual TLS Certificate Bound Access
   Tokens Enabled" (attribute `tls.client.certificate.bound.access.tokens`) and the authenticator "X509
   Certificate" (`tls_client_auth`) with the subject and the authority's subject; the alternative with a client
   secret and why it is weaker (TM-83). The authority: one example with cert-manager (a `ClusterIssuer` of kind
   CA and a `Certificate` with the usage `client auth`) and one with step-ca, each as a short fragment with no
   key material; SPIRE and Vault PKI named as equivalent. The workload: obtain the token over mutual TLS, call
   Pandokos with the same certificate; one `curl` pair and one SDK fragment per family. What was run is said
   plainly: Keycloak 26.8.2 in the test rig; the cert-manager and step-ca fragments are configuration examples
   and were not run by the project.
6. **Rotation and revocation.** Renewing a workload certificate (fetch a new token); replacing an authority
   (add, re-issue, remove); ending access (the subject mapping, the service account, the authority, the flag);
   no revocation list; watch `not_after` of the authorities.
7. **Identity providers** (evidence of 2026-12-05, from the test rig):

   | Provider | Version | Binds tokens | Evidence |
   |---|---|---|---|
   | Keycloak | 26.8.2 | yes | discovery: `tls_client_certificate_bound_access_tokens: true`, `tls_client_auth`; verified end to end (`test/idp`) |
   | Ory Hydra | v26.2.0 | no | discovery does not advertise it; mutual TLS requests closed as not planned upstream. Supported without binding |
   | authentik | 2026.8.7 | no | discovery does not advertise it; feature request goauthentik/authentik#22370 is open. Supported without binding |

   Any other provider that issues JWT access tokens with `cnf.x5t#S256` works without a change in Pandokos; it
   is not tested by the project.
8. **Troubleshooting**: the five reasons of §5.6 with what to do; where to read them (the log line, the
   tenant's audit log); the metric attribute to watch before setting the flag.
9. **What is not there**: bound keys, DPoP, forwarded certificates, the administration listener, revocation
   lists, introspection.

`docs/operations/mutual-tls.md` is deleted; every link to it goes to the new guide or is removed
(`grep -rn "mutual-tls" docs README.md deploy`).

### E3. Changed pages

`grep -rniE "certificate.scope|certificate.mapping|client-certificate|client_ca|clientCA|client_max_lifetime|mutual TLS|mutual-tls" docs README.md deploy`
and treat every hit outside `docs/history`, ADR 0086 and the release notes:

- `docs/operations/tokens.md`: §4 gains step 15 and the `cnf` claim; §8 the listener key; §10 the reasons and
  the ledger member; §11 "what is not there" loses nothing and names the guide; a short section "binding a
  token to a certificate" that links to the guide. `keys.md`: a key is a bearer credential and is never bound.
- `tls.md`, `load-balancer.md`, `kubernetes.md`, `deployment.md`, `container.md`, `compose.md`: "client
  certificates" becomes "certificate-bound tokens need TLS to end at Pandokos"; the chart value.
- `configuration.md`: one key in, two out (generated or compared by a test). `usage.md`: `certificate_bound`;
  the sentence about `service_account` with a mapping ID is removed. `audit.md`: the `certificate_*` actions
  out; the issuer detail. `roles.md` and `docs/reference/permissions.md`: six permissions out.
  `tenant-export.md`, `declarative.md`, `database.md`, `cells.md`, `tenant-move.md` (the inventory table).
- `docs/reference`: `admin-api.md`, `logs.md` (two lines and the field `authorities` out, `client certificates
  requested` in, the reasons), `metrics.md` (kinds, reasons, `pandokos.authn.binding`), `data-flows.md`.
- `docs/architecture`: `security-model.md` (TB-11, TM-71 to TM-73 and TM-80 rewritten, TM-81 to TM-85 added,
  with code and test names as §6; TM-04 and the SEC-02 paragraph: virtual keys and unbound tokens are bearer,
  the bound token is the sender-constrained mechanism; the parser table: two fuzz targets in, one out),
  `threat-model-review-2026-11.md` (the 8.3 rows marked superseded by this sprint, new rows "test added"),
  `data-model.md` (two tables out, three columns in), `overview.md`. Then `test/repo/cells_test.go` (T-R120).
- `README.md`: the feature list.

### E4. Decision records (status `proposed`, date of the commit; index in `docs/adr/README.md`)

**ADR 0087 — Certificate-bound tokens and certificate authorities per issuer.** Supersedes 0086; refines 0005
point 3 and 0045. Context: what 8.3 built and why it was wrong (a certificate as a credential replaces the
credential system with a PKI and needed scopes, mappings, a literal and a precedence rule). Decision, numbered:
D-1, D-3 to D-17 of §8 in prose, with the table of §5.5. Consequences: TLS must end at Pandokos; one identity
provider verified; migration `0020` is not additive and why that costs nothing (D-2); the ledger column.
Alternatives considered: keeping the certificate credential beside bound tokens; one installation-wide authority
bundle; verifying the chain at the handshake with the union of all issuers' authorities (mixes issuers and leaks
which authorities exist); DPoP; a forwarded certificate; binding keys.

ADR 0086: status `superseded by 0087`, a history line, nothing else changed. History lines: 0005 (point 3 is
realised as bound tokens), 0019 (one key in, two out), 0045 (two members), 0047 (the rig), 0055 (nothing of a
certificate in telemetry), 0066 and 0069 (kinds removed, members added), 0083 (the chart value). 0082 is not
changed.

### E5. Planning files

- `planning/roadmap.md`: "thirty-one sprints"; the release table: v0.4.0 "8, 9", 6 sprints; v1.0.0 "10", 3
  sprints; the diagram loses the edge `V04 -. sprint 8.3 .-> V10`; the sprint table: 8.3 moves under epic 8 in
  v0.4.0 with its outcome reworded without client certificates and without the mutual TLS guide link, and a row
  `8.4 | Certificate-bound tokens | Tokens of trusted issuers bound to the caller's client certificate (RFC
  8705), with certificate authorities per issuer; the certificate credential of 8.3 removed;
  [guide](../docs/operations/certificate-bound-tokens.md)`; "After 1.0" loses "certificate-bound tokens".
- `planning/epics/08-scale-out/epic.md`: front matter `release: v0.4`; "Decisions it implements" gains 0087;
  the heading of 8.3 loses "— part of v1.0", its fourth bullet and the IAM-15 claim go, and its "Delivered by"
  paragraph ends the mutual TLS clause with "(removed by sprint 8.4)"; section 8.4 gets its "Delivered by"
  paragraph at close.
- This sprint's `sprint.md`: `status` is left to the orchestrator.

### E6. The draft notes `docs/releases/v0.4.0-draft.md`

- The first paragraph: epic 8 with sprints 8.3 and 8.4, and epic 9.
- The section "Carried to the notes of v1.0 (sprint 8.3)" is removed. Its four sentences: the first (mutual
  TLS needs TLS to end at Pandokos) is rewritten for bound tokens and moves under "Added"; the second (the
  ledger's `service_account` with a mapping ID) is deleted; the third (a silo is a configuration key; the move
  command) and the fourth (cells must share the catalogue's identifiers) move under "Added" and "Known limits".
- "Added": certificate-bound tokens (the key, the two members, Keycloak verified, Hydra and authentik without
  binding, the guide). "Upgrade": migrations `0018` to `0020`; stop, migrate, start from v0.3.0 (already said;
  check the count of migrations it names).
- T-R102 allows one draft page: keep one.

Verification of part E: T-R120, T-R122 (now with no exception by hand), T-R123, T-R124;
`go test ./test/repo/...`; the documentation link test of the repository.

## Part F — Verification (no commit unless something is found)

1. `make lint && make vuln && make generate-check && make test` (with `make db-up`, `make valkey-up`).
2. `make test-sdk`; `make idp-up && make test-idp`; `make fuzz FUZZTIME=30s` for the two targets.
3. `make previous-binary next-binary && NEXT=incompatible make next-binary && make test-upgrade`.
4. `make chart-lint` if the tools are there.
5. `git grep -nE "certificate_scope|certificate_mapping|client-certificate|client_ca_file|client_max_lifetime"`:
   every hit is in `docs/history`, `planning/`, ADR 0086, migration `0019` or `0020`, or the removal sentences
   of this sprint's documents.
6. Canary: `go test ./test/e2e/... -run 'BoundToken|NoCertificateData'` and read the scan's report.
7. `git diff --stat origin/main -- .github/workflows/release*.yml` is empty; no line of the diff adds an image
   pin, a digest or a version.
8. Read §10 line by line against the tree; fill "Deviations of the implementation from the plan" in sprint.md.
9. The pull request says which suites ran only in CI (kind, compose, transit, the Python and TypeScript SDK
   suites, the chart render if the tools were not available).

## What the implementer does not do

- Edit migration `0019`, or any migration but `0020`.
- Keep any part of the certificate credential "for compatibility".
- Add a permission, an operation, a problem code, a table, a trigger or a function.
- Read a certificate from a header, or verify a chain against anything but the authorities of the token's own
  registration.
- Log or export anything of a client certificate.
- Add client certificates to the administration listener, DPoP, introspection, a revocation check or a cache of
  verified chains.
- Change the release workflows, an image pin, or the status fields of the planning files.
