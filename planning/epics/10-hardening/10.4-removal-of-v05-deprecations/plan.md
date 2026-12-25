# Sprint 10.4 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the
  disagreement is reported.
- One pull request, on the branch `sprint/hardening-s4` that is checked out. No other branch, no push.
- Each part is by one agent that reads sprint.md, this file and the rules below, and nothing of an earlier
  conversation.
- **The order is the design**: first the fixtures stop assuming a tenant without an organization, then the code
  stops reading the old structures (the schema is still 44 and the suite is green after each part), and only
  the last implementation part drops them.

**The parts and their size.** Lines are written or removed by hand, tests included: an estimate to split the
work.

| Part | What | Size | Needs | Beside |
|---|---|---|---|---|
| A | Reading the base; the expected values; the helpers of the comparison | small: 250 lines | | |
| B | Tests first, failing: T-2107 to T-2109, T-2111, T-R193 to T-R195 | medium: 600 lines | A | |
| C1 | The fixtures: every seeded tenant has an organization (D-10) | medium: 1 helper, about 40 test files | A | B |
| C2 | Authentication without the v0.4 path | medium: removes about 700 lines | C1 | C3, C4 |
| C3 | The administration API, the CLI, declarative documents | large: about 1,500 lines, mostly removed | C1 | C2, C4 |
| C4 | Configuration, the pin, group mappings | small: 300 lines | C1 | C2, C3 |
| C5 | Conversions, gates, the move, the export, the queries | large: about 1,500 lines, mostly removed | C2, C3, C4 | |
| C6 | The two migrations, their tests, isolation, ownership | large: 350 lines of SQL, 1,200 of tests | C5 | |
| D | The pin of the previous release, the upgrade tests, the chart | medium: 500 lines | C6 | E |
| E | Documents, ADR 0108, history lines, the release draft | medium: documents | C6 | D |
| F | Verification, by an agent that wrote none of the parts; writes §16 | medium: reads and runs | all | |

## Rules for the implementer

The rules that the orchestrator gives every agent of this epic are binding and are read first. In short, and
not instead of them: commits are `git commit -s` with the repository's identity and no other trailer, naming no tool; no push,
pull request, tag or branch; tests first; nothing invented (no SHA, digest, version or measurement); no line
that the secret scan reports (`make secrets` before a commit that adds fixtures); plain English, no label of
this design in an identifier. Added for this sprint:

1. **A gap is a question.** Where sprint.md is silent about something a user or an operator can observe, the
   agent stops and asks the agent that started it. It does not choose.
2. **A deleted test is listed.** A part that deletes a test writes, in its report, the test's name and the
   sentence of sprint.md that removes what it tested. A test of something that still holds is moved to the new
   structures, never deleted, skipped or weakened. When unsure, it is a question.
3. **No existing migration file is edited.** `migrations.sum` gains lines and loses none.
4. **The message of the check is a contract.** The texts of §6.1, §6.5 and §6.6 are copied, not rephrased.
5. **The schema is 44 until part C6.** Parts C1 to C5 leave every test of the suite green on schema 44, apart
   from the tests of part B that wait for a later part; each part's report names those that still fail and why.
6. **`make generate` after a change of a query file or of the OpenAPI document**, and the generated files are
   committed with it.

## Environment

```
cd /home/user/pandokos; set -a; . local/testdb/env; . local/testvalkey/env; set +a
```

`dbtest` creates its own databases. The linter is `/root/lint/golangci-lint`. Four cores: run the packages a
part touches, not the whole suite, except where a part says "whole suite" (C1, F). Filter the output of tests.
Temporary files only in the scratchpad the orchestrator names, never in the repository. `docker build` may fail in the sandbox: say so, do not change a
Dockerfile.

## Expected values

| What | Before (`5c6c8b1`) | After |
|---|---|---|
| Schema version | 44 | 46 |
| Migration files: kernel, llm-gateway | to 0039; 0024, 0025, 0040 | + 0045; + 0046 |
| Probe | `test/probe/sql/0045_probe.sql` | `0047_probe.sql` |
| Tables, policies, functions of the schema | 109, 253, 218 | 104, 231, 205 |
| Operations of the administration API; `info.version` | 318 | 313; 1.0.0 |
| Shared functions (ADR 0088, decision 13) that exist | 8 | 7 |
| Instruments | M80, M81 exist | gone |
| Configuration keys | `tenancy.pinned_tenant` | gone; `removedKeys` has 1 entry |
| Test identifiers | to T-2097, T-R192 | + T-2098 to T-2113, T-R193 to T-R195 |
| ADR | to 0107 | + 0108 |
| `test/upgrade/PREVIOUS` | v0.6.0 | v0.7 (§6.8, O-1) |

## Part A — Reading the base

1. `git log -1 --format=%H` is `5c6c8b1…` or a descendant. `git fetch origin main` is **not** run; instead
   `git ls-remote origin refs/heads/main refs/tags/v0.7.0` is read. If a tag `v0.7.0` exists, list the
   migration files at that commit (`git ls-remote` gives the commit; `git fetch origin tag v0.7.0 --no-tags`
   fetches it without touching a branch) and compare with this tree: if the release added a migration, **stop
   and report** (R-4).
2. Confirm that nothing uses the numbers: `git grep -n 'T-2098\|T-R193\|0108-'`, and that 0045 and 0046 are free
   in the three migration directories.
3. Read O-1: run `docker buildx imagetools inspect ghcr.io/pandokos/pandokos:0.7.0` and `…:0.7.0-rc.1` and
   write the two answers in the report, verbatim. Do not act on them: part D does.
4. Add to `test/dbtest`:
   - `SeedTenantBare(tb, name)`: today's body of `SeedTenant` (a tenant and nothing else);
   - `SeedConvertedWorld(tb) ConvertedWorld`: the world of §15 through the existing `Seed*` helpers of
     organizations: two organizations, three tenants, an organization issuer with a tenant identity and a rule
     that names it, a platform issuer with a platform mapping, an organization user and a tenant user as
     members, a platform key with its account, an organization key, a virtual key, a platform ceiling on an
     organization;
   - `Observe(tb, w) []string`: the observations of the table of §6.10 as sorted lines, read with the roles
     the product uses (`issuer_resolve`, the principals, the counts).
   Nothing calls them yet.

Verification: `go build ./... && go vet ./test/dbtest/`. Report: the two registry answers, the result of
step 1.

## Part B — Tests first

Write, and see fail for the stated reason:

- **T-2107** in `internal/kernel/admin` and `internal/kernel/adminapi`: §6.4, one case per row of its table,
  and the count of operations. Fails: the operations exist.
- **T-2108** in `internal/config`: §6.5. Fails: a warning, not a problem.
- **T-2109** in `internal/kernel/declare`: §6.6. Fails: `tenant_claim` is accepted.
- **T-2111** in `cmd/pandokos`: the printing of a refusal is tested against a database at 44 on which a
  **test-only** function raises an error with a detail of two lines and a hint (the migration does not exist
  yet); the two `upgrade` cases wait for C5 and C6 and are written with `t.Skip("part C6")` **naming the
  part**, to be removed there (F checks that no such skip is left).
- **T-R193, T-R194, T-R195** in `test/repo`. T-R194 fails with the list of files of §4.2: that list is the
  work of C2 to C6, and its length is written in the report.

Verification: `go vet` of the four packages; each test run once; the report quotes one failing line per test.

## Part C1 — The fixtures

1. `dbtest.SeedTenant` creates an organization with the tenant's name and `max_tenants` 1, and the link, in
   one statement with the tenant (D-10). `SeedOrganizationTenant` inserts its tenant and link itself.
   `SeedTenants` and every raw `INSERT INTO pandokos.tenant` in Go test code (50 in 20 files; find them with
   `git grep -n 'INSERT INTO pandokos.tenant\b' -- '*.go'`) gain the link, or call a helper. The fixture of
   `tenant` in `test/isolation/spec.go:900` gains it too.
2. The tests of migrations below 45 (`upgrade_00NN_db_test.go`, `MigrateTo` an older version) call
   `SeedTenantBare`.
3. Run the **whole suite**. Expect failures of four kinds (§15: 20 tests in 5 of 9 packages tried):
   a migration test (step 2); a test whose subject is "a tenant without an organization" (it stays, on
   `SeedTenantBare`, until the part that removes its subject deletes it: C5 for adoption, C2 for the pin of
   v0.4); a test that links a seeded tenant itself (use `SeedOrganizationTenant`, or drop its own link); a
   count or a name of organizations (correct the expectation, and say in the report which).
4. A failure of another kind is reported before it is touched.

Verification: whole suite green except part B's tests. Report: the tests changed, by kind, with counts.

## Part C2 — Authentication

Files: §4.2, row "Authentication", and `internal/telemetry` for M81.

- Remove `authn/legacy.go` and its callers: a token resolves through `issuer_resolve` to an organization
  issuer or a platform issuer; a platform issuer maps to a platform service account only. The refusal reasons
  `tenant_claim_missing` and `tenant_not_listed` go; an old token of a platform issuer that names a tenant is
  refused as any unmapped subject (the reason that exists today for that).
- The Go code still reads the column `legacy` of `issuer_resolve` until C6 changes the function: read it and
  ignore it here; C6 removes the column from the query. Say so in a comment that C6 deletes.
- Tests: `legacy_revocation_db_test.go` goes (rule 2); `tokens_db_test.go` and its helpers seed organization
  issuers. The cases "token of a tenant of another organization refused" and "revoked mapping refused" must
  exist afterwards on the new structures.

Verification: `go test ./internal/kernel/authn/... ./internal/kernel/authz/... ./internal/telemetry/...
./internal/modules/llmgateway/gateway/... ./internal/modules/llmgateway/resolver/...`.

## Part C3 — The administration API, the CLI, declarative documents

Files: §4.2, rows "Administration API" (except `organizations.go`, `organization_users.go`,
`platform_service_accounts.go`, which are C5's gates), "CLI", "Declarative", and `api/openapi/admin.v1.yaml`.

- The OpenAPI document first (§6.4), then `make generate`, then the handlers.
- `members.go` `checkAddable`: a platform user is refused always, with the text of §6.4.
- Declarative: §6.6, texts copied.
- T-2107 and T-2109 pass. The role golden files change by the permissions of the removed operations only; the
  diff is quoted in the report.

Verification: `go test ./internal/kernel/admin/... ./internal/kernel/adminapi/... ./internal/kernel/declare/...
./internal/cli/... ./internal/apigen/... ./test/repo/ -run 'API|OpenAPI|Route'`, and `make generate` leaves
no diff.

## Part C4 — Configuration, the pin, group mappings

Files: §4.2, row "Configuration, pin"; `account/federated.go`; `admin/auth.go:249-315`; `cmd/pandokos/cellpin.go`.

- `internal/config/removed.go` and the two problems of §6.5. The documentation table of keys
  (`docs/operations/configuration.md:186`) loses its row here, because a test of `internal/config` compares it.
- `tenant.PinTenant` and the resolution of a tenant pin go; a cell is pinned to an organization or not at all.
- A federated sign-in reconciles platform roles only: `TenantRoles` and `reconcileTenants` go.
- T-2108 passes.

Verification: `go test ./internal/config/... ./internal/kernel/tenant/... ./internal/kernel/oidc/...
./internal/kernel/account/... ./cmd/pandokos/ -run 'Config|Pin|Cell'`.

## Part C5 — Conversions, gates, the move, the export, the queries

Files: §4.2, rows "Conversions and gates", "Queries", "Export and move", "Telemetry" (M80), "llm-gateway".

- Remove the conversions and their callers (`serve_admin.go:85-95`, `orgjob`, `upgrade.go`), `Lifecycle.Convert`,
  the two gates of D-7 and their 15 call sites. The purge of the gateway's job stays.
- `pandokos upgrade status|complete` as §6.4.
- The move inventory and the tenant export as §6.7.
- **The queries.** Remove from the query files every statement that names an old table, column or function
  that C6 drops (§6.2 step 4, §6.3). After this part `git grep -n 'trusted_issuer\|subject_mapping\b\|platform_issuer_tenant\|platform_limit_rule\|governance_state\|tenant_claim' -- 'internal/**/queries/sql'`
  finds only `limit_rule.subject_mapping_id`. `ResolveIssuer` keeps selecting `legacy` until C6.
- Test support: the `SeedLegacy*`, `SeedTrustedIssuer`, `SeedSubjectMapping`, `SeedPlatformIssuer` with
  tenants and `SeedPlatformLimit` helpers lose their callers here; those that tests of migrations below 45 still
  call move next to those tests (unexported), the others are deleted.
- The remaining two cases of T-2111 (`upgrade status`, `upgrade complete`) and part of T-2110 pass.

Verification: `go build ./... && go vet ./...`; `go test` of every package named in §4.2 for this part, both
query packages (`TestEveryStatement`), `./test/isolation/` and `./test/repo/`. `make generate` leaves no diff.

## Part C6 — The two migrations

1. Tests first: T-2098 to T-2104 beside the two SQL directories, on `SeedConvertedWorld` and `Observe` of part
   A and on old rows written as the tests of 0022 write them. They fail: the files do not exist.
2. Write the two files from §6.2 and §6.3. For a function "re-created without …":

   ```
   psql … -Atc "select pg_get_functiondef('pandokos.tenant_erasure_access()'::regprocedure)"
   ```

   on a database at 44 gives the body; remove exactly the lines the table of §6.2 names; keep language,
   `SECURITY DEFINER` or its absence, `search_path` and grants; write it in the style of the file that defined
   it. Rename the probe; `make migrations-sum`.
3. `ResolveIssuer` and its callers lose `legacy` (the comment of C2 goes). `make generate`.
4. `test/isolation/spec.go`, `lint.go:790`, the fixtures; `docs/architecture/ownership.yaml`;
   `test/repo/contract_test.go` (`sharedShrunk`, `moduleMayRead`): §6.3 and §6.10. T-2105, T-2106, T-R193 pass.
5. `cmd/pandokos/migrate.go` prints the detail and the hint (§6.1); the test function of part B is replaced by
   the real refusal in T-2111, and its skips are removed.
6. `TestRollingRule` (T-R114) passes with the two new test files. **It reads the pin**: until part D moves the
   pin it compares against v0.6.0 and still passes (a header equal to the file's own version is always
   accepted).

Verification: `go test ./internal/kernel/store/... ./internal/modules/llmgateway/migrations/...
./test/isolation/ ./test/repo/ ./test/ownership/... ./cmd/pandokos/`, then the whole suite once.
`make test-upgrade` is **expected to fail** from this part until part D: the pin is still v0.6.0, whose
installation the check refuses, correctly. It is not run here, and the report says so.
Report: the catalog counts of "Expected values", read from a migrated database; any difference is a finding.

**If T-2098 finds a row of a live tenant that the check let through, stop and report**: the last guard of §6.1
is wrong and the design changes before the code does.

## Part D — The pin, the upgrade tests, the chart

1. **The pin (O-1).** Run the two commands of part A again. If `0.7.0` answers with a digest and the tag
   `v0.7.0` exists: `version=v0.7.0`, the commit the tag points at, that digest. Else if `0.7.0-rc.1` answers:
   the three lines of §6.8 with its digest. **Else: write the version and the commit of §6.8, leave the
   `image=` line of v0.6.0 untouched, do not commit `PREVIOUS`, and report that the merge waits for the
   image.** The other steps of this part are done against the uncommitted file. Never type a digest that a
   command did not print.
2. T-R102 as §6.8 (order of versions; the `-rc` rule only if the pin has the suffix).
3. `make previous-binary`, then T-2112 (new), T-1130 and T-2090 (changed as §6.8), and every test of
   `test/upgrade` and of `test/instance` that seeds an old table through SQL: it builds its world through the
   previous binary's API instead.
4. Chart: §6.5 (`values.schema.json`, `_config.tpl`, `ci/silo.yaml`), `test/chart/silo_test.go`,
   `test/kind/chart_silo_release_test.go:52`; `test/chart/testdata/before-13.4/*` is a rendering of an old
   chart and stays. T-2113.
5. `.github/workflows/ci.yml`: no change is expected; if one is needed, say why.

Verification: `make test-upgrade` (needs `make previous-binary` and the three `make next-binary`); `go test
./test/chart/... ./test/repo/ -run 'Upgrade|Previous|Rolling'`. The tests that need a cluster or Docker are
named in the report with "not run here" when they were not.

## Part E — Documents

- **ADR 0108**: context (the table of v0.5), the decision D-1 to D-12 in prose, the alternatives refused (a
  separate check command; a flag to accept a loss; one migration; adopting tenants in SQL; keeping the mirror
  marks), consequences. History lines, one each, in ADR 0045, 0056, 0075, 0082, 0088 (decision 13 as amended),
  0089, 0091, 0092, 0095.
- `docs/operations/upgrade.md`: "Before v1.0.0" (§6.1 table, §9), "Removed in v1.0.0" in place of "Deprecated
  in v0.5"; the anchors that other documents link are kept or the links are changed (run the link test).
- `configuration.md`, `tokens.md`, `sign-in.md`, `organizations.md`, `limits.md`, `cells.md`,
  `tenant-export.md`, `organization-move.md`, `telemetry.md`, `kubernetes.md`, `tenant-deletion.md`, `docs/architecture/data-model.md`, `security-model.md` (§7).
  The rule: these documents describe the system as it is. A sentence that says "until the non-rolling
  migration", "deprecated", "legacy" or "mirror" about what went is rewritten as a fact or removed.
- `docs/releases/v1.0.0-draft.md`: the breaking changes, each with what to use: §6.4 (API, CLI, metrics),
  §6.5, §6.6, §6.7, and the procedure of §9.
- T-R194 and T-R195 pass.

Verification: `go test ./test/repo/`; `make check` for the documents' linters.

## Part F — Verification (an agent that wrote none of the parts)

1. `make check`; the whole suite; `make test-upgrade`; `make secrets`.
2. **By hand, with two binaries**: build this tree and the pinned release (`make previous-binary`); on a new
   database, with the previous binary: `migrate`, `init`, an organization with two tenants, an issuer, a
   mapping, a key, a ceiling, through its CLI; `upgrade complete`. Stop it. This tree's `migrate`: schema 46.
   Start it; the same token and key are served. Then a second database with a platform issuer that lists a
   tenant, written by SQL as v0.4 wrote it: `migrate` refuses, prints the line, exit 1, and
   `migrate status` of the previous binary still says 44. Quote the outputs.
3. The list of deleted tests of every part, each against its sentence of sprint.md (rule 2). A deleted test
   without one is a finding.
4. No `t.Skip("part` is left; T-R194 is green without an entry added to its allowed list beyond §12.
5. The expected values of this plan, read again.
6. Write §16 "As built" in sprint.md: what differs from the design and why, what was not run and where it
   runs, the state of O-1.
