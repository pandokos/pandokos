# Sprint 14.1 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1 … C4, E, F (there is no part D: no CI change).
- Suggested grouping: A and B one agent; C1 to C4 one agent (they share one small package); E one agent; F one
  agent. The risk class is low; no second reviewer is required beyond the sprint's review.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for (`commit.gpgsign`, SSH): never disable it. No
   co-author line, no attribution line, no tool footer, no link to a session and no mention of an assistant or
   of a model in any commit message, pull request title or description, comment, review, release text or file.
   One commit for A, one for B, one per step of C (message given with the step), one for E, one for F if
   something is found.
2. **No product file changes.** Nothing under `internal/`, `cmd/`, `api/`, `deploy/`, no migration, no change
   to `go.mod`, `go.sum`, the workflows or the Makefile (D-13). If a test seems to need one, stop and ask.
3. **The map is data, not a wish list.** Do not reclassify a package or a table, add an exception or a mixed
   entry, or remove one, beyond the content of A2. If the code at your commit differs from §12 of sprint.md
   (a package or a table appeared, an import changed), stop and report it: the map is changed by decision.
4. **No secret anywhere.** The new files hold package paths, table names and prose only.
5. Probes (plan F3, F4) are made in the working tree, run, and deleted before any commit; `git status` is
   clean of them. Never commit a probe.
6. New tests follow CONTRIBUTING: `t.Parallel()` first where the test has nothing shared; the schema test uses
   `dbtest.NewMigrated`; the identifier is in the comment above each test (`// TestX is T-n: …`).

## Environment

```sh
make db-up          # the test PostgreSQL, for T-1372 only
go test ./test/ownership/ ./test/repo/
go test -run TestOwnershipMapMatchesCatalog ./test/isolation/
make lint           # golangci-lint v2.5.0, the version of ci.yml
make check          # everything a pull request must pass, except the image
```

## Part A — Scaffolding (commit: `chore: sprint 14.1 scaffolding: the ownership map and its helper package`)

No behaviour change; everything compiles; `make test` is green (no test reads the new files yet).

### A1. `test/ownership/ownership.go`

The package of §5.8, with the types, `ModulePath`, the doc comment (`// Package ownership reads the ownership
map of ADR 0088 and computes the imports that break its rule.`), and every function of §5.8 present with its doc
comment and a body that returns `nil` values and `errors.New("not implemented")` where it returns an error
(`Check` returns `[]error{errors.New("not implemented")}`). `Root` is implemented now (it is plumbing): it walks
up from the directory of this file (`runtime.Caller(0)`) to the first `go.mod` whose content has the line
`module github.com/pandokos/pandokos` — the same test as `root` in `test/repo/repo_test.go`.

YAML tags: `modules`, `packages`, `tables`, `mixed`, `exceptions`; `name`, `package`; `package`, `until`,
`holds`; `from`, `to`, `until`, `reason`.

### A2. `docs/architecture/ownership.yaml`

Exactly this content (verified against the tree at the design commit: 53 packages, 59 tables, sorted):

```yaml
# The ownership map of Pandokos (ADR 0088).
#
# Every Go package under internal/ and cmd/ and every table of the schema pandokos has exactly one
# owner: the kernel, a module (by its name in kebab case) or, for packages only, the runtime shell.
# The import rule of ADR 0088 is checked on the owners written here. Lists are sorted.
# Read by test/ownership; checked by T-1369 to T-1372 and T-R125 to T-R130 (sprint 14.1).

modules:
  - name: llm-gateway
    package: llmgateway

packages:
  kernel:
    - internal/account
    - internal/admin
    - internal/adminapi
    - internal/audit
    - internal/auditchain
    - internal/authn
    - internal/authz
    - internal/certbundle
    - internal/declare
    - internal/egress
    - internal/idem
    - internal/jwks
    - internal/lifecycle
    - internal/oidc
    - internal/outbox
    - internal/outbox/schema
    - internal/password
    - internal/secret
    - internal/session
    - internal/store
    - internal/store/migrate
    - internal/store/migrations
    - internal/store/queries
    - internal/tenant
    - internal/tenantexport
    - internal/tenantmove
    - internal/vault
    - internal/vault/transittest
  llm-gateway:
    - internal/catalog
    - internal/family
    - internal/family/anthropic
    - internal/family/openai
    - internal/family/sse
    - internal/gateway
    - internal/ledger
    - internal/limits
    - internal/pricing
    - internal/pricing/genaiprices
    - internal/reports
    - internal/resolver
    - internal/usage
    - internal/valkey/limitsadapter
  shell:
    - cmd/pandokos
    - internal/apigen
    - internal/buildinfo
    - internal/cli
    - internal/config
    - internal/health
    - internal/permdoc
    - internal/requestid
    - internal/server
    - internal/telemetry
    - internal/valkey

tables:
  kernel:
    - app_user
    - audit_chain
    - audit_event
    - event_destination
    - event_destination_directory
    - idempotency_key
    - issuer_directory
    - kek_version
    - local_account
    - membership
    - membership_directory
    - membership_role
    - oidc_login
    - outbox_dead_letter
    - outbox_event
    - outbox_stream
    - platform_audit_chain
    - platform_audit_event
    - platform_issuer
    - platform_issuer_tenant
    - platform_key
    - platform_outbox_event
    - platform_outbox_stream
    - platform_role_assignment
    - role_assignment
    - schema_migration
    - service_account
    - signin_throttle
    - subject_mapping
    - support_action
    - tenant
    - tenant_closed
    - tenant_data_key
    - tenant_deletion
    - tenant_role
    - trusted_issuer
    - user_identity
    - user_session
    - virtual_key
    - virtual_key_directory
  llm-gateway:
    - limit_event
    - limit_rule
    - metadata_key_policy
    - model
    - model_tenant_grant
    - platform_limit_rule
    - price_import
    - price_rate
    - price_version
    - provider
    - provider_credential
    - provider_endpoint
    - tenant_model_restriction
    - tenant_price_rate
    - tenant_price_version
    - usage_record
    - usage_record_default
    - usage_rollup
    - usage_rollup_state

# Packages owned by one side that still hold code of the other, and the sprint in which it leaves.
mixed:
  - package: internal/admin
    until: "14.3"
    holds: the llm-gateway handlers (providers, endpoints, models, model access, prices, tenant price lists, limits, credentials, metadata keys, usage, reports)
  - package: internal/authz
    until: "14.3"
    holds: the llm-gateway permissions of the permission catalogue
  - package: internal/declare
    until: "14.3"
    holds: the llm-gateway kinds of the declarative export and apply
  - package: internal/outbox/schema
    until: "14.3"
    holds: the schemas of the llm-gateway event types (limit.exhausted, limit.threshold_reached, usage.recorded)
  - package: internal/store/queries
    until: "14.3"
    holds: the generated queries on llm-gateway tables
  - package: internal/tenantexport
    until: "14.3"
    holds: the llm-gateway kinds of the tenant export
  - package: internal/tenantmove
    until: "14.3"
    holds: the statements on llm-gateway tables in inventory.go
  - package: internal/vault
    until: "14.2"
    holds: the provider credentials of llm-gateway (provider_credential, the validator against the provider)

# Imports that break the rule of ADR 0088 today. The list only shrinks; 14.3 empties it.
exceptions:
  - from: internal/admin
    to: internal/catalog
    until: "14.3"
    reason: the handlers of the catalogue, credentials, exports, usage and reports call it; they move to llm-gateway when admin is split
  - from: internal/admin
    to: internal/limits
    until: "14.3"
    reason: the handlers of limits, the active currency, the time zone, the capability check and reports use it; they move to llm-gateway when admin is split
  - from: internal/admin
    to: internal/pricing
    until: "14.3"
    reason: the handlers of prices, tenant price lists, budget currencies, platform limits, model access, capability and reports use it; they move to llm-gateway when admin is split
```

If the maintainer decides O-2 or O-4 otherwise, only the line of `metadata_key_policy` or the two mixed entries
change, with the counts of §5.4, §10 and T-R129.

**Verification:** `go build ./test/ownership/ && go vet ./test/ownership/`;
`python3 -c 'import yaml,sys; yaml.safe_load(open("docs/architecture/ownership.yaml"))'` or any YAML check;
`make test-nodb` green.

## Part B — Tests first (commit: `test: sprint 14.1 tests: the ownership map, the import rule, the linter rules`)

Write every test of §9 under its name, with its identifier in the comment above it. They compile and fail
(T-R131 fails because ADR 0088 does not exist; T-R130 because the rules are not in `.golangci.yml`; the others
because the helper returns "not implemented" or nil).

| File | Tests |
|---|---|
| `test/ownership/ownership_test.go` (package `ownership`) | T-1369, T-1370, T-1371 |
| `test/repo/boundary_test.go` | T-R125 to T-R131 |
| `test/isolation/ownership_test.go` | T-1372 |

Notes for the writer:

- T-1369 builds its owners and imports by hand, for example owners
  `{k: kernel, k2: kernel, ki: kernel (path internal/kernel/internal/x), kv: internal/kernel/vault/internal/kek,
  kp: internal/kernel/vault, m: llm-gateway, m2: llm-gateway, o: credential-broker, s1: shell, s2: shell}` with
  paths chosen to make each case of §5.5 appear once, and asserts the exact `[]Violation`, `Via` and `Rule`
  included (the three `Rule` texts of §5.8). Through two shell packages: `k → s1 → s2 → m` gives one violation
  `{From: k, To: m, Via: s1}` (the first shell package on the path; one violation per `(From, To)`).
- T-1370 starts from a minimal valid map built in Go and mutates one field per subtest; every error must name
  the offending entry (assert with `strings.Contains`). Decoding strictness is tested through `Load` on a
  temporary root holding `docs/architecture/ownership.yaml` with an unknown member.
- T-1371 writes files `0001_a.sql`, `0002_b.sql` in a temporary root under `internal/store/migrations/sql`;
  cases as §9.
- T-R125 to T-R130 get the root with `ownership.Root()` (or `root(t)`), load the map once per test, and report
  every difference, not only the first: `t.Errorf` per name, sorted.
- T-R128's message for a new violation: `<from> imports <to>[ through <via>]: <rule>; not a known exception
  (ADR 0088, docs/architecture/ownership.yaml)`; for a stale one: `known exception <from> -> <to> no longer
  occurs: remove it from docs/architecture/ownership.yaml`.
- T-R129 holds the 14.1 sets as literals in the test, with a comment: "the exceptions and mixed packages of
  sprint 14.1; a later sprint may only remove entries (ADR 0088, D-10)". Comparison by `(from, to, until)` and
  by `(package, until)`.
- T-R130 decodes `.golangci.yml` with `go.yaml.in/yaml/v3` into `map[string]any` and walks
  `linters.settings.depguard.rules`; it compares `list-mode`, `files`, `allow` and the `pkg` of `deny` exactly,
  and requires `ADR 0088` in each `desc`. Allowed extra `files` entries: `"!**/" + e.From + "/**"` for each
  exception whose `From` is under the rule's directory (`internal/kernel/` or `internal/modules/<package>/`);
  none today.
- T-R131 uses `mentionsAll` of `test/repo/docs_test.go`; the ADR is found with
  `filepath.Glob("docs/adr/0088-*.md")` (exactly one file) and must be in `docs/adr/README.md`. The status
  line is `- Status: proposed` or `- Status: accepted`.
- T-1372 uses `dbtest.NewMigrated(t)` and `d.Super(t)` as `TestSchemaLint` does; it loads the map with
  `ownership.Load(ownership.Root())`. Query: `relname`, `relispartition` and the parent's `relname`
  (`pg_inherits`) for `relkind IN ('r','p')` in `pandokos`; call `SELECT * FROM pandokos.ensure_usage_partitions(1)`
  first, then read the catalogue.

**Verification:** `go vet ./test/...`; `go test ./test/ownership/ ./test/repo/ 2>&1 | grep -E '^(--- FAIL|ok|FAIL)'`
shows the new tests failing and no other test failing.

## Part C — Implementation

### C1. Load and check the map — `feat(test): the ownership map: load, form rules, owners`

Files: `test/ownership/ownership.go`.

- `Load`: read `docs/architecture/ownership.yaml` under root; `yaml.NewDecoder` with `KnownFields(true)`.
- `Check`: the six rules of §5.2, one error per offence, deterministic order. Valid `until`: `"14.2"`,
  `"14.3"`. Module name pattern `^[a-z]+(-[a-z]+)*$`; package `strings.ReplaceAll(name, "-", "")`. Table
  pattern `^[a-z][a-z0-9_]*$`. Sortedness with `sort.StringsAreSorted`.
- `PackageOwners`, `TableOwners`: invert the lists (the first owner wins if `Check` was not called; callers
  call `Check` first).

**Verification:** `go test -run 'TestCheck' ./test/ownership/`; `go test -run 'TestOwnershipMap$' ./test/repo/`.

### C2. Packages and tables — `feat(test): the packages of the tree and the tables of the migrations`

Files: `test/ownership/ownership.go`.

- `GoPackages`: `filepath.WalkDir` over `internal` and `cmd`; skip directories named `testdata` or starting
  with `.` or `_`; a directory is a package when it holds a file ending in `.go` and not in `_test.go`; return
  slash-separated relative paths, sorted.
- `MigrationTables`: as §5.8. Regular expressions (case-insensitive), applied after removing `--` to end of
  line: `CREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?pandokos\.([a-z_][a-z0-9_]*)` and
  `DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?pandokos\.([a-z_][a-z0-9_]*)`; process statements of each file in textual
  order, files in name order. `%I` does not match the name class and is skipped by construction.

**Verification:** `go test -run 'TestMigrationTables' ./test/ownership/`;
`go test -run 'TestEvery(Package|Table)HasOneOwner' ./test/repo/` (59 tables, 53 packages);
`make db-up && go test -run TestOwnershipMapMatchesCatalog ./test/isolation/`.

### C3. Imports and the rule — `feat(test): the import rule of ADR 0088 and its known exceptions`

Files: `test/ownership/ownership.go`.

- `Imports`: for each package, parse its non-test `.go` files with `parser.ImportsOnly`; keep paths with prefix
  `ModulePath + "/"` whose rest starts with `internal/` or `cmd/`; strip the prefix; deduplicate; sort.
- `Violations`: for each package A whose owner is `kernel` or a module, a depth-first walk from A's imports
  that expands a package only when its owner is `shell`, remembering the first shell package on the path as
  `Via`; for each reached package B whose owner is not `shell`, apply the table of §5.5. "Marked internal":
  owner `kernel` and `"/"+strings.TrimPrefix(B, "internal/")+"/"` contains `"/internal/"`. A module is any owner
  that is neither `kernel` nor `shell`. One violation per `(From, To)` (the direct one wins over one through the
  shell). Sorted by `From`, then `To`.

**Verification:** `go test ./test/ownership/`; `go test -run 'TestImportRule|TestKnownExceptionsOnlyShrink' ./test/repo/`
(three violations, all listed; nothing stale).

### C4. The linter rules — `build(lint): the import rule of ADR 0088 for the kernel and the llm-gateway module`

Files: `.golangci.yml`: the two rules of §5.7, verbatim, inserted after `adminapi-is-standard-library-only`
(any position inside `depguard.rules` is valid; keep the file's two-space indentation).

**Verification:** `go test -run TestBoundaryLinterRules ./test/repo/`; `make lint` (no new finding: the rules
match no file).

## Part E — Documentation and decision records (commit: `docs: sprint 14.1 kernel, modules and runtime shell; the import rule and the ownership map; ADR 0088`)

### E1. Decision records

**ADR 0088 — Kernel, modules and runtime shell; the import rule and the ownership map**, file
`docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md`, in the template's
form (Status `proposed`, Date 2026-12-10, a line under the title: "Records decisions K-1 to K-4 and K-7 and the
maintainer's answers P-4 and P-7 of the accepted [kernel and modules proposal](../../planning/proposals/kernel-and-modules-high-level-design.md);
requirements KRN-01 to KRN-04 and KRN-11; sprint 14.1. To be amended by sprints 14.2 and 14.3.").

- **Context.** One product today, 53 packages in one flat directory; the security packages already do not
  import the gateway's, except the administration handlers; two more verticals are coming (epics 15, 16); the
  proposal is accepted; nothing enforces a boundary.
- **Decision** (numbered):
  1. *Kernel, modules, runtime shell* (K-1): what each holds, as §5.1.
  2. *A modular monolith* (K-2): one binary, one database, every module compiled in; no microservices and no
     plugins loaded at run time before 1.0.
  3. *Three areas and two spellings* (K-3, P-4, P-7): `internal/kernel/…`, `internal/modules/<package>/…`, the
     shell elsewhere under `internal/` and `cmd/pandokos` as the composition root; the table of names of §5.1;
     the name in kebab case wherever a person or a tool sees it, the Go package is the name without hyphens.
  4. *The ownership map* (D-2 to D-7): `docs/architecture/ownership.yaml`; one owner per package and per table;
     the shell owns no table; what counts as a table (D-6); mixed packages (D-5) with the two that are not
     mixed and why; `metadata_key_policy` is `llm-gateway`'s, unlike §5.5 of the proposal.
  5. *The import rule* (K-4, D-8 to D-11): the table of §5.5; the shell is no bypass; tests are outside;
     "marked internal" is a Go `internal` directory below the kernel; checked by a repository test on the
     map's owners and by depguard on the moved tree; known exceptions in the map, a list that only shrinks and
     is empty at the end of epic 14.
  6. *No module identity in-process* (K-7): the module's name is a label (key domains, audit, permissions),
     never a credential; workload identity comes with the first module run in a separate process, after 1.0.
- **Consequences.** A new package or table needs an owner in the same pull request; cross-owner imports fail
  the build; the three exceptions and eight mixed packages are the remaining work of 14.2 and 14.3; the map is
  a second place to edit when adding a package (cheap, checked); the boundary is against mistakes, not against
  malicious code inside the binary (K-7).
- **Alternatives considered.** Microservices or plugins now (K-2's reasons); a Go map in test code instead of a
  file (hidden from people); a Markdown table parsed by the test (fragile); a "mixed" owner (breaks "exactly
  one owner" and says nothing about the target); depguard rules over today's flat paths (a second, hand-kept
  copy of the map); introducing the rule only after the move (the code is unprotected during the largest
  change of the epic); a separate PostgreSQL schema and role per module (§5.5 of the proposal: kept for a
  module run separately).
- **History.** `- 2026-12-10: proposed with sprint 14.1.`

`docs/adr/README.md`: the row `| [0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) | Kernel, modules and runtime shell; the import rule and the ownership map | proposed |`.

`docs/adr/0003-single-binary-with-roles.md`, History: `- 2026-12-10: the one binary holds a security kernel,
modules and a runtime shell, with an import rule checked by a test and the linter ([ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), sprint 14.1).`

### E2. `docs/architecture/overview.md`, §11

After the layout block and before "Everything under `internal/` is private", a paragraph headed
**Kernel, modules and runtime shell.** of about ten lines: the three areas (§5.1), that today the packages
still sit in the flat tree and move to `internal/kernel/` and `internal/modules/llmgateway/` in sprint 14.2,
that every package and table has one owner in [`ownership.yaml`](ownership.yaml), the import rule in one
sentence, that the known exceptions are listed in the same file, and a link to ADR 0088. Do not rewrite the
layout block (14.2 does).

### E3. `docs/architecture/data-model.md`

At the end of the introduction (before "## Entities"), two sentences: each table has one owner, the kernel or
the module `llm-gateway`, written in [`ownership.yaml`](ownership.yaml) and checked against the migrations and
the schema ([ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md));
a new table is added there in the same change as its migration.

### E4. `CONTRIBUTING.md`

Under "Pull requests", after the line on generated files: "A new Go package under `internal/` or `cmd/`, and a
new table, need an owner in [`docs/architecture/ownership.yaml`](docs/architecture/ownership.yaml): the kernel,
the module `llm-gateway` or (packages only) the runtime shell. An import from the kernel into a module, or
from one module into another, fails the tests and the linter ([ADR 0088](docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md))."

### E5. Planning files

- If the maintainer accepts O-1: in `planning/epics/14-kernel-boundary/epic.md`, sprint 14.2, the last bullet
  becomes "No behaviour change: the existing suites pass unchanged; `vault` leaves the mixed packages." and its
  requirement line `KRN-03 (fewer exceptions)` becomes `KRN-03 (the moved tree under the linter)`; in
  `planning/roadmap.md`, row 14.2, "fewer known exceptions" becomes "fewer mixed packages".
- The front matter of this sprint and the epic's status are changed by the orchestrator, not by the
  implementer.

**Verification:** `go test -run TestKernelBoundaryRecord ./test/repo/`; `go test ./test/repo/`.

## Part F — Verification (no commit unless something is found)

1. **The parser agrees with the go command.** Compare `ownership.Imports` with
   `go list -f '{{.ImportPath}}:{{join .Imports " "}}' ./internal/... ./cmd/...` filtered to the module's
   packages (a throwaway test or script, not committed): the same edges.
2. **Nothing of the product changed.**
   `git diff --name-only origin/main...HEAD -- internal cmd api deploy go.mod go.sum .github Makefile` is empty;
   `git diff --name-only origin/main...HEAD` lists only the files of sprint.md §4 and the planning files.
3. **The import test bites.** Add a probe file `internal/egress/zz_probe.go` importing
   `github.com/pandokos/pandokos/internal/family/sse` (a leaf: no import cycle; use one of its names): T-R128
   fails naming `internal/egress imports internal/family/sse: kernel imports a module`. Remove the probe. Remove the `pricing`
   exception from the map: T-R128 fails naming `internal/admin imports internal/pricing`. Restore it. Add an
   exception `internal/audit -> internal/usage`: T-R129 fails, and T-R128 reports it as stale. Restore the map.
4. **The linter bites.** Add `internal/kernel/probe/probe.go` importing
   `internal/modules/llmgateway/probe` (a probe package with one exported constant), and
   `internal/modules/llmgateway/probe/probe.go` importing `internal/modules/llmgateway/own` and
   `internal/modules/credentialbroker/probe`: `make lint` reports exactly the two depguard findings of §12
   (the kernel's import and the other module's), not the module's own import. Delete every probe directory;
   `git status` shows none.
5. `make check`; `make db-up` and the isolation suite (`go test ./test/isolation/`) with T-1372.
6. The open points of §12 are decided; if O-2 or O-4 went the other way, A2's content and the counts were
   changed accordingly.

## What the implementer does not do

- Does not move, rename or edit any package under `internal/` or `cmd/` (14.2).
- Does not add depguard rules over today's flat paths, or `//nolint` comments anywhere.
- Does not add, reclassify or remove an owner, a mixed entry or an exception beyond A2.
- Does not edit the proposal, the requirements page, a migration, the OpenAPI document or a released page.
- Does not commit a probe.
