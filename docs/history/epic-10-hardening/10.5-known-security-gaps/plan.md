# Sprint 10.5 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the disagreement
  is reported.
- One branch, `sprint/hardening-s5`, and **one pull request into `main`**, after sprint 10.1 is merged there.
- Each part is done by one agent that reads sprint.md, its own part, "Rules for the implementer" and the
  epic's rules file, and nothing of an earlier conversation. **Tests first**: the part writes its tests, sees
  them fail for the right reason, then writes the code.
- Part V is by an agent that wrote none of the others.

**The parts and their size.** Lines are written by hand, tests included: an estimate to split the work. There is no part N
to R: IAM-17 moves after 1.0 (§11, O-1).

| Part | What | Class | Size | State | Needs | Beside (separate worktrees) |
|---|---|---|---|---|---|---|
| A | Reading the base | | small | done, §16 | | |
| B | Pending passwords (§6.1) | must | medium: 550 | built | | |
| C | Link-local addresses (§6.4) | must | medium: 350 | built | | |
| D | The transit key of a move (§6.3) | must | medium: 400 | built | | |
| S | The model of a call (§6.12) | must | medium: 450 | built, with its documents | | |
| T | The bounds of the CLI (§6.13) | should | small: 300 | built, with its documents | | |
| E | Fuzz targets (§6.7) | must | small: 250 | to do | | all |
| F | The role `platform-metrics` (§6.2) | should | small: 150 | to do | | all |
| G | Strict secret files (§6.5) and HSTS (§6.6) | should | medium: 400 | to do | | all but U |
| U | Default retention (§6.14) | must | medium: 350 | to do | G | all but G |
| W | The caches of the token path (§6.15) | must | small: 250 | to do | | all |
| X | The reader of SQL functions (§6.16) | should | small: 200 | to do | | all |
| Y | The username in a member list (§6.17) | should | small: 250 | to do | | all |
| J | Reload of listener certificates (§6.9) | should | medium: 450 | to do | G | all but K |
| K | Expiry of an issuer's authority (§6.10) | could | small: 250 | to do | J | all but J |
| L | Common passwords (§6.11) | could | small: 250 and one data file | to do | | all |
| H | Documents of B, C, D, E, F and G | | medium: documents | to do | those | M |
| M | Documents of J, K, L, U, W and Y | | medium: documents | to do | those, H | |
| V | Verification and the closing run; writes §16 | | reads and runs | to do | all | |

**The shared files, and who owns them:**

| Shared file | Owner | The others |
|---|---|---|
| `internal/config/keys.go`, `validate.go`, `load.go` | G, then U | J reads what G built |
| `docs/operations/configuration.md` | G, then U, each its own rows | |
| `deploy/helm/pandokos/values.yaml` | G (the key), then U (comments) | |
| `internal/server/server.go` | G (the header), then J (the certificate) | |
| `internal/telemetry` and the count of the instruments (109, then 112) | J, then K | |
| `docs/reference/logs.md` | each part adds the entries of its own lines, because a test compares them with the code | |
| `api/openapi/admin.v1.yaml` and what `make generate` writes | Y | F regenerates `docs/reference/permissions.md` only |
| `internal/kernel/authz/testdata/roles.golden` | F | |
| `Makefile` | E (`fuzz`), then L (`common-passwords`) | |
| the guides under `docs/`, `docs/releases/v1.0.0-draft.md` | H, then M | every part leaves its paragraph in its hand-back |

**The order is by class.** E, U and W first, with G before U; then the "should", then the "could". If time runs out, L and
K are cut first, with a line in [decisions.md](../../../../planning/epics/10-hardening/decisions.md). **The release notes and the upgrade guide of part U are
written even if everything else is late**: the default must not be merged without them.

## Rules for the implementer

1. The epic's rules file (commits, secrets scan, language, environment, honesty) binds every part.
2. A silence of the design about anything a caller, an operator or a log can observe is a question to the
   orchestrator, not a choice. Write it in the hand-back; do not fill it in.
3. No design label in code: no "§6.1", "D-3", "F-33", "gap", "10.5" in an identifier or a comment. Name things for
   what they are. **The repository is public:** a commit, a comment, a test name and a document say what the product
   does from now on and which test holds it, and nothing about earlier versions beyond what an operator must do.
4. Every refusal added to authentication or authorization has a negative test in the same commit. No existing
   test is weakened; a test that changes because behaviour changed (§12, "Changed tests") is listed in the hand-back
   with the old and the new expectation.
5. One commit for each part, `git commit -s`, on the branch that is checked out. The orchestrator merges worktrees.
6. Before the hand-back: `gofmt`, `go vet` on the touched packages, `/root/lint/golangci-lint run` on them, the
   part's verification commands. Report what was run and what was not.

## Environment

```
cd <worktree>; set -a; . /home/user/pandokos/local/testdb/env; . /home/user/pandokos/local/testvalkey/env; set +a
go test <packages> 2>&1 | grep -E '^(---|FAIL|ok|panic)' | head -100
```

## Part A — Reading the base (done)

The result is §16 "Base". Read again by any part that finds a line moved: names of files and functions are what counts.

## Parts B, C, D, S and T (built)

Built as §6.1, §6.4, §6.3, §6.12 and §6.13 say, with the tests that §12 names. What their documents still need is in part H.
Nothing of them is changed by the parts below, but `internal/kernel/admin/members.go`, where part Y adds to what B built.

## Part E — Fuzz targets (§6.7)

Files: `internal/modules/credentialbroker/call/fuzz_headers_test.go`, `…/oauth/fuzz_state_test.go` (new),
`Makefile` (two lines in `fuzz`), the nightly workflow's list if it names targets one by one.

1. `FuzzHeaderFilter` with the three invariants of §6.7; seeds from the tables of `headers_test.go`.
2. `FuzzParseState`.
3. A finding is **not fixed in this part and not committed**: minimise it and hand the input back as a question. Its seed
   is committed with the correction.

Verify: each target for 60 s; `make fuzz FUZZTIME=5s`.

## Part F — The role `platform-metrics` (§6.2)

Files: `internal/kernel/authz/roles.go`, `authz.go`, `testdata/roles.golden`; `docs/reference/permissions.md`
by `make generate`; tests in `internal/kernel/admin` and `internal/server` (the `/metrics` handler).

1. T-2410, T-2411, T-R241 first.
2. The constant, the declaration (order 105, `Members: false`), the role in `MetricsRead`.
3. No migration. Confirm with a test that a tenant's custom role cannot take the name (the constraint of 0014).

Hand back: the paragraph of `telemetry.md` (the scrape key), the chart's note, the row TB-2, the history line of
ADR 0060.

Verify: `go test ./internal/kernel/authz/ ./internal/kernel/admin/ ./internal/server/ ./test/repo/`; `make generate-check`.

## Part G — Strict secret files and HSTS (§6.5, §6.6)

Files: `internal/config/secretfiles.go` (new), `validate.go`, `transit.go`, `keys.go`, `scope.go`,
`load.go`; `internal/server/server.go` (one middleware on the administration listener);
`deploy/helm/pandokos/values.yaml`, `values.schema.json`, `templates/_config.tpl`; the generated configuration
reference.

1. T-2440 to T-2443, T-2450, T-2451 first.
2. One list of secret-file keys with their paths; the strict check reads the mode from the descriptor each loader
   already opens. Where a loader uses `os.ReadFile`, change it to open, stat, read. The two warnings stay.
3. `security.strict_secret_files` and `listeners.admin.tls.hsts_max_age`, with scope and reference text.
4. The header: only when the listener has a certificate; skipped for the hosts of §6.6.
5. Chart: the key on by default, the rendered test (T-2443).

Hand back: the paragraphs for `configuration.md` (if not generated), `compose.md` (why it stays off), `sign-in.md`
§8, the notes of 1.0.

Verify: `go test ./internal/config/ ./internal/server/ ./cmd/pandokos/`; `make chart-lint`; `make generate-check`.

## Part U — Default retention (§6.14)

Files: `internal/config/reports.go`, `config.go` (`Retention.Unset`, `Defaults`), `load.go`;
`internal/modules/llmgateway/reports/retention.go`; `cmd/pandokos/serve_worker.go`; `docs/reference/logs.md`;
`docs/operations/configuration.md`; the comments of `deploy/helm/pandokos/values.yaml` and `deploy/compose/compose.yaml`;
tests beside them, `test/e2e/reports_test.go`, `test/repo/reports_test.go` (T-R244).

1. T-2550 to T-2555 and T-R244 first. T-972 changes its two defaults: list it in the hand-back.
2. `Defaults()` and the two `serveDef` say 24. The description keeps "0 keeps everything". Bounds and warning unchanged.
3. Presence: `loadFile` decodes the same bytes a second time into a small struct with two pointers and records which are
   there; `Load` adds what the environment sets, read with the same rule as the other keys. `Unset` is sorted. An
   error of the second decoding is ignored: the strict one has reported it.
4. `reports.Retention.Unset`, set in `serve_worker.go`; the line in `Run`, after `retention ready` and before the return for `0`
   and `0`. The text of `hint` is built from the names only.
5. Look for tests and fixtures that start a worker without the keys and hold rows older than 24 months, and for tests that
   count the lines or the statements of an idle worker: `test/e2e`, `test/drill`, `test/upgrade`, `test/topology`, `test/load`.
   A test that needs old rows sets `0` and says why. No assertion is weakened.
6. Measure one pass over 10,000 tenants with nothing to remove, on the durable database with nothing else running: the time
   and the statements. If a pass takes longer than a few minutes, stop and hand it back as a question.
7. The commented examples of the chart and of Compose, with `24` as the default and `0` as what keeps everything. The rendered
   chart sets neither key.

Not changed: SQL, `orgjob.Job`, `outbox.Janitor` (they take the values), `credential-broker.call.record_retention`,
`events.retention`.

Hand back: the paragraphs of §6.14 "Documents", the entry of the notes and the point of the upgrade guide as §6.14 writes
them, the figure of point 6.

Verify: `go test ./internal/config/ ./internal/modules/llmgateway/reports/ ./internal/kernel/orgjob/ ./internal/kernel/outbox/ ./cmd/pandokos/ ./test/e2e/ ./test/repo/`; `make chart-lint`; `make generate-check`.

## Part W — The caches of the token path (§6.15)

Files: `internal/kernel/authn/cache.go`, `tokens.go`; tests in `internal/kernel/authn/tokens_invalidation_db_test.go` (new) and
`cache_test.go`.

1. T-2560 to T-2563 first. `shared_read_db_test.go` shows how the test of the keys holds a read in the middle: use the same means.
2. The epoch in `lookupCache`, read by `epochNow` (nil-safe, as every method of it). `putAt` and `putNegativeAt` take it.
3. `selectRegistration` and `tokenPrincipal` read it before their first read. No other change of the path: no shared read, no
   new failure, the same reasons and the same order of checks.

Hand back: the sentences for `tokens.md`, `overview.md` and the notes, the history line of ADR 0030.

Verify: `go test -race ./internal/kernel/authn/`; `go test ./internal/server/ ./test/isolation/ ./test/replicas/...`.

## Part X — The reader of SQL functions (§6.16)

Files: `test/repo/sql_functions_test.go` (new: the reader and T-R245), `contract_test.go`, `governance_test.go`.

1. T-R245 first, on texts; then on the migrations: as many functions as headers.
2. Replace `reFunction` wherever it is used and delete it. The comment in `TestModulesDropTheirOwnFunctions` that explains why
   it does not use it goes too, and the test uses the reader if that makes it shorter.
3. **What appears is reported, not silenced.** The design measured that nothing does. If a function appears that names a
   table of another owner, stop: list the function, the tables and who calls it.

Verify: `go test ./test/repo/`, with `make previous-binary` run before if `local/previous` is absent.

## Part Y — The username in a member list (§6.17)

Files: `internal/kernel/store/queries/sql/people.sql`, `users.sql` (and `make generate`); `internal/kernel/admin/members.go`,
`convert.go`; `api/openapi/admin.v1.yaml` (the description of the filter of `listMembers`); `internal/cli/users.go`
(`resolveMember`); tests in `internal/kernel/admin/member_username_db_test.go` (new), `internal/cli/people_test.go`,
`test/isolation/members_api_test.go`.

1. T-2570 to T-2573 first. T-2570 confirms what the design read in the code: if a username is there already, stop and say so.
2. `OrganizationUsersAmong` with the username. A query in the platform scope that takes the tenant and a username and gives the
   user of the tenant's organization that has it.
3. The filter of `ListMembers`, on both.
4. The CLI refuses two.

Not changed: the policies, `GetMember`'s columns, `locked_until` and `must_change_password`.

Verify: `go test ./internal/kernel/admin/ ./internal/kernel/store/queries/ ./internal/cli/ ./test/isolation/ ./test/repo/`; `make generate-check`.

## Part J — Reload of listener certificates (§6.9)

Files: `internal/server/certreload.go` (new), `server.go`, `internal/telemetry/instruments.go` and `sources.go`
(the gauge and the counter), `docs/reference` metric list if generated.

1. T-2490 to T-2493 first, with `test/testcert` and a temporary directory; the tick is a parameter of the holder
   so that tests use 20 ms.
2. The holder: an atomic pointer to the certificate, `GetCertificate`, the loop, stopped with the server.
3. `TLSConfig.GetCertificate` in place of `Certificates` on both listeners; the first pair is the one
   `config.Load` validated.
4. With strict secret files on, the new key passes the check of part G.

Verify: `go test ./internal/server/ ./internal/telemetry/ -race`.

## Part K — Expiry of an issuer's authority (§6.10)

Files: the migration `0048_issuer_authority_bundles.sql` of the kernel (the function, its grant, `migrations.sum` by `make migrations-sum`, the probe renamed),
the query, the worker's hourly pass (`internal/kernel/orgjob` or where the worker's kernel jobs are after 10.4),
`internal/telemetry`.

1. T-2500, T-2501 first; the isolation specification (`test/isolation`) gains the function.
2. The function returns scope and bundle only.
3. The pass, the gauge, the log line.

Verify: `go test ./internal/kernel/store/... ./test/isolation/ ./internal/telemetry/ ./test/upgrade/`.

## Part L — Common passwords (§6.11)

1. **First, the condition of D-20.** Fetch the licence file and the list at one commit of the source; record the
   URL, the commit, the SHA-256, the licence's first line. Not MIT, a notice on the list that forbids
   redistribution, or no network: **stop**, add nothing, hand back "not built" with what was seen.
2. T-2510 to T-2512 first.
3. `make common-passwords SRC=<file>` (a small Go program under `internal/kernel/password/internal/commongen` or
   the directory the repository uses for generators); `common.bin`, `common.source`; `go:embed`; the last case of
   `Check`.
4. `make secrets` on the commit that adds the data file.

Verify: `go test ./internal/kernel/password/ ./internal/kernel/account/ ./internal/kernel/admin/`; the size of
`common.bin` in the hand-back.

## Part H — Documents of B to G

From the hand-backs. Files: `docs/operations/roles.md`, `sign-in.md`, `telemetry.md`, `gateway.md` (the address table),
`organization-move.md`, `external-key.md`, `compose.md`, `docs/architecture/security-model.md` (TB-2, TM-30, TM-39, TM-77, TM-89,
the residuals of people), `docs/requirements/README.md` (GW-06, BRK-05), `docs/releases/v1.0.0-draft.md`, the history lines
of ADR 0022, 0038, 0060, 0074, 0085.

- The review records are **not** edited.
- `git grep -n 'sprint 10.2\|10\.2' docs/operations docs/architecture/security-model.md` shows no gap that this sprint closed.
- "A password is a grant" in `roles.md`, and the residuals of people, state the rule of §6.1 and its accepted limit (§11.1,
  first row), with the advice to a grantor, in place of what they say now.
- The notes list what to look at before the upgrade for §6.4, with commands that were **run** to check their names and flags,
  and say for §6.3 that both cells of a move are on one version.

Verify: `go test ./test/repo/`.

## Part M — Documents of J, K, L, U, W and Y

- **U, first:** the first entry of the breaking changes in `docs/releases/v1.0.0-draft.md` and the first point of "The upgrade to
  v1.0.0" in `docs/operations/upgrade.md`, with the lines of §6.14; `audit.md` §6, `usage.md`, `tenant-deletion.md`, `database.md`,
  `compose.md`, the chart's README, `docs/architecture/data-model.md`, TM-50, ADR 0065, the figure in `performance.md`. The
  sentences of O-6 (b) in `audit.md`.
- **J, K:** the guide that describes certificates (which files are re-read, which are not), `telemetry.md` (three instruments,
  one alert rule each), the issuer guide, ADR 0062, `docs/reference/metrics.md` (the number in its introduction). The
  documents that say schema 47 for v1.0.0 say 48.
- **L:** `sign-in.md` §13 and the ASVS row, or the reason why the row stays unmet; ADR 0022.
- **W:** `tokens.md`, `overview.md`, ADR 0030, one sentence in the notes. **Y:** the guide where members are listed, "Fixed" in
  the notes.
- O-6 (a) and (c) in `tenant-deletion.md` and `sign-in.md`; O-9 in the release checklist.

Verify: `go test ./test/repo/`.

## Part V — Verification and the closing run

By an agent that wrote none of the parts. Reads sprint.md and the diff. Runs: `go build ./...`, the pinned linter,
`make generate-check`, `make secrets`, `go test ./...` with the databases (split by top-level directory, in parallel),
`make fuzz FUZZTIME=30s`, the upgrade test from v0.7 with migration 0048, and by hand a certificate replaced under a running
`pandokos serve`.

- Each test identifier of §12 exists and tests what its row says; each (−) row really refuses.
- One more path for §6.1 that the design did not list, one more address form for §6.4, one more way to set or not to set a key
  of retention for §6.14.
- The diff, the messages of the commits and the documents keep the rule of public text (rule 3).
- Findings go back to the part's author; the loop ends with none.
- Then `make check` as far as the sandbox allows (the image build may fail on the proxy: say so), and §16 of sprint.md: what was
  built, what moved with its line in [decisions.md](../../../../planning/epics/10-hardening/decisions.md), every changed test of earlier sprints, the answer to
  O-7, and what 10.2 must read first. `status: done`.
