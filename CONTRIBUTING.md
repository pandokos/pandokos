# Contributing to Pandokos

Thank you for your interest. The project is in an early design phase, so the most useful contributions right now are feedback on requirements, architecture and security assumptions.

## Before you start

- For anything beyond a small fix, open an issue first so the approach can be discussed.
- Security problems must **not** be reported in public issues; follow [SECURITY.md](SECURITY.md).

## Architecture decisions

Significant design choices are recorded as short Architecture Decision Records in [`docs/adr/`](docs/adr). To propose a decision, copy [`0000-template.md`](docs/adr/0000-template.md) to the next free number and open a pull request.

## Pull requests

- Keep each pull request focused on a single change.
- Include tests. Any change touching tenant data must include negative tests showing that one tenant cannot read, modify or delete another tenant's data.
- Never include secrets, credentials, prompts or completions in code, tests, logs or fixtures.
- `make secrets` scans the repository and its whole history with gitleaks (default rules plus the Pandokos key format, `.gitleaks.toml`); CI runs it on every pull request. To run it before every push, add `make secrets` to a local `pre-push` hook.
- Tests that need PostgreSQL fail when it is missing. `make db-up` starts a throwaway PostgreSQL and PgBouncer in Docker; `make test` uses them; `make test-nodb` runs the rest.
- Tests of the shared counter store, and the three-process suite `test/replicas`, need a Valkey: `make valkey-up` starts a throwaway one with TLS and an ACL user (the password is generated into the git-ignored `local/testvalkey/`; Valkey 9, the latest; `PANDOKOS_TEST_VALKEY=floor make valkey-up` starts Valkey 8, the floor), `make test` uses it and `make valkey-down` removes it. A test that needs it calls `valkeytest.New`, which gives a client and a key prefix of its own and never flushes the server; like the database it fails when the server is missing, and `PANDOKOS_TEST_NO_VALKEY=1` (set by `make test-nodb`) skips it, an opt-out that CI refuses. `make test-sentinel` starts and destroys its own Valkey with three Sentinels (Docker) and runs the discovery and failover tests of the tag `sentinel`; CI has the job `sentinel`, and the job `test` has a leg on the floor of Valkey, `test (valkey-floor)`. The Compose tests of the replicas reference (`go test -tags compose ./test/compose/`, HAProxy and Traefik) run in CI only.
- Keep the suite fast; it runs four times in CI on every change (the floor and the release Go version, both with `-race` on PostgreSQL 16, the floor, and Valkey 9, the latest; the release Go version on PostgreSQL 19, the latest, the job `test (pg-latest)`; and on Valkey 8, the floor, the job `test (valkey-floor)`), and every night on each supported major of PostgreSQL with each of Valkey (job `suite` of `scheduled.yml`; [ADR 0080](docs/adr/0080-supported-majors-of-postgresql-and-valkey.md)). The tests of `internal/modules/llmgateway/limits` run in jobs of their own on the same legs (`limits` of `ci.yml`, `suite-limits` of `scheduled.yml`), with a timeout of 45 minutes: their property tests on the shared and the split store take from 12 to 30 minutes with `-race`, and next to the other packages they pushed the run past the 30 minutes of `go test`; `make test` runs the two parts one after the other. A pull request that changes the Compose file of a major also runs the suite on that major (job `majors`), so a Dependabot update of PostgreSQL 17 or 18 is tested before the merge. `PANDOKOS_TEST_PG=latest make db-up` starts the database on the latest major, `PANDOKOS_TEST_PG=17` or `18` on an intermediate; each major has its file over `test/db/compose.yaml` (`test/db/latest/`, `test/db/pgN/`), pinned by its exact version tag and digest (`postgres:17.12-alpine@sha256:...`), never by a major tag alone. A test that needs a migrated database calls `dbtest.NewMigrated`, which copies a template database made once per schema (`CREATE DATABASE ... TEMPLATE`) instead of running the migrations again; `dbtest.New` is for tests that need an empty database or that exercise the migrations themselves. A test whose database, ports, files and process are its own calls `t.Parallel()` first (the end-to-end tests all do; listeners bind port 0 and every test has its own database). Only a test that measures the process (goroutine counts, allocations, timing ratios) or changes a global (environment, a package-level hook) stays serial: serial tests run before the parallel ones resume, so they never overlap with them. Do not share a mutable package-level variable between tests; use `sync/atomic` or a per-test value.
- `make test-idp` runs the trusted issuer tests against Keycloak, Ory Hydra and Authentik in Docker (`make db-up` and `make idp-up` first, `make idp-down` after). It needs several more containers (Authentik takes a few minutes to start), so `make check` does not run it; CI has its own job, `idp`.
- `make test-failures` runs the built binary while each thing it depends on is refused, cut, silent or slow (`make db-up` and `make valkey-up` first; about four minutes). `make load-smoke` checks the load harness with a few calls: it compares counts and asserts no time (`make db-up` first). Both are steps of the CI job `sentinel`. A new test of a failure is cited by its row in the [failure reference](docs/reference/failure-behaviour.md). The figures of the [performance guide](docs/operations/performance.md) come from `make load` and `make load-data` on a machine that does nothing else, never from CI ([load harness](test/load/README.md)).
- `make test-upgrade` upgrades the previous release (pinned in `test/upgrade/PREVIOUS`, built by `make previous-binary`) to this tree under traffic (`make db-up` and `make previous-binary` first); CI has the job `upgrade`.
- `make test-drill` runs the restore drill: it starts and destroys its own PostgreSQL servers and key service and executes the backup guide step by step (it needs Docker only); CI has the job `drill`.
- `internal/kernel/adminapi/adminapi.gen.go`, `internal/kernel/store/queries/*.go` and `internal/modules/llmgateway/queries/*.go` are generated (`make generate`: the API generator and `sqlc`). Never edit a generated file; change `api/openapi/admin.v1.yaml` or a query file under `internal/kernel/store/queries/sql/` (the kernel's tables) or `internal/modules/llmgateway/queries/sql/` (the gateway's) and run `make generate`. CI fails when the committed code is not current.
- A new Go package under `internal/` or `cmd/`, and a new table, need an owner in [`docs/architecture/ownership.yaml`](docs/architecture/ownership.yaml): the kernel, a module (`llm-gateway`, `credential-broker`) or (packages only) the runtime shell. An import from the kernel into a module, or from one module into another, fails the tests and the linter ([ADR 0088](docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)). A kernel package lives under `internal/kernel/`, a gateway package under `internal/modules/llmgateway/`; the place and the owner must agree.
- Describe what changed and why.

## Modules

**Adding to a module** (`llm-gateway`, `internal/modules/llmgateway`, and `credential-broker`, `internal/modules/credentialbroker`; the examples name the gateway's packages, and the kernel is the same with its own directories):

- A handler of the administration API: give the operation a tag whose `x-pandokos-owner` is the owner in `api/openapi/admin.v1.yaml`, run `make generate`, and write the handler in the owner's package (`internal/kernel/admin` or `internal/modules/llmgateway/gwadmin`).
- A permission: declare it in the owner's permission package (`perm` for a module, `authz` for the kernel) with its rank, and never by position in a list that mixes owners. It names a role of the kernel or of its own module, never another module's.
- A statement: add it to the SQL files of the owner (`internal/kernel/store/queries/sql` or `internal/modules/llmgateway/queries/sql`) and run `make generate`. A module writes only its own tables.
- A migration: add it to the owner's directory (`internal/kernel/store/migrations/sql` or `internal/modules/llmgateway/migrations/sql`) with the next free number of the one sequence (the kernel's first within a release), then run `make migrations-sum`. A new directory goes into both schema lists of `sqlc.yaml`.
- A section of the declarative documents, a kind of the tenant export, a table of the move between cells or an event type: declare it in the module (`gwdeclare`, `export.go`, `gwmove`, `events`) and not in the kernel.
- An entry in the `mixed` or `exceptions` lists of the ownership map needs an amendment of ADR 0088.

**Adding a module** (the checklist for the next ones; the contract is in `internal/kernel/module`):

1. Add the module to [`ownership.yaml`](docs/architecture/ownership.yaml): its packages and tables.
2. Create its package under `internal/modules/<package>` with a `module.go` that implements `module.Module`, and add the module to `internal/composition`, the one list of the modules of the binary.
3. Declare its permissions, event types, sections, export kinds, move part and, if a table is not erased by the shared history, its eraser.
4. Give it a migration directory, numbered after the kernel's, and a query directory; add both to `sqlc.yaml`.
5. Add a tag with its owner for each of its operations.
6. Seal its secrets in its own key domain; it never receives a key. A table with a sealed column is named in the `Columns` of its move part and opened by `CheckSecrets` (or left out of the bundle), so that `organization-move rewrap` checks it.
7. Add its linter rules beside those of `llm-gateway` in `.golangci.yml`.
8. Declare the role that lets a service account use the module: one `authz.DeclareRoles` in its `perm` package, with an order above the last one, `Members` false, and return it from `Roles()`. Add its line to the role golden file and its name to the reserved names of custom roles with a kernel migration of the same release, in the form of `0029_role_names.sql` (a check `NOT VALID`, named in the lint of rolling migrations). What the role allows must not be usable before `pandokos upgrade complete` of that release, because a custom role that already has the name is excluded only then. A module's role cannot hold another module's permission: a role that spans modules is the kernel's ([ADR 0060](docs/adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)).
9. Run `go test ./test/repo/ ./test/ownership/`; `test/probe` shows the contract with a module that exists in tests only.

## Branches and releases

- **Development happens on `main`.** Every change, including each sprint of the plan, is a short-lived branch created from `main` (`feat/...`, `fix/...`, `docs/...`) and merged back with a pull request, normally squashed. Nobody pushes to `main` directly.
- **A release is a tag, not a branch.** When `main` meets the acceptance criteria of a release, the commit that was verified gets a signed, annotated tag `vMAJOR.MINOR.PATCH` (for example `v0.1.0`), following [Semantic Versioning](https://semver.org/). Release candidates are tagged `v0.1.0-rc.1` on `main` and the final tag goes on the same commit that passed. Tags are never moved or deleted; a bad release is replaced by a new version. Before 1.0, minor versions may break compatibility, and only the latest minor version is supported.
- **Maintenance branches.** When a minor version is released, `release/0.1` (and so on) is created from its `v0.1.0` tag. A fix for a released version is merged into `main` first, then cherry-picked onto the maintenance branch through a pull request, and tagged `v0.1.1`.
- **Protection.** `main`, `release/*` and `v*` tags cannot be pushed to, force-pushed or deleted; changes enter only through pull requests. Only the people who release create a `v*` tag. These are settings of the repository, which the maintainer makes on GitHub (Settings, Rules, Rulesets): two rulesets hold `v*`, because a bypass list holds for a whole ruleset. `Protect version tags` has the rules **Restrict updates**, **Restrict deletions** and **Block force pushes** and an empty bypass list, so that nobody moves or deletes a tag. `Restrict the creation of version tags` has the rule **Restrict creations** (`creation`) alone, with only the people who release in its bypass list; a token used by automation belongs to an account that is not in that list. The job `settings` of `scheduled.yml` reads the rulesets every night. A run that is red only in its step `The creation of version tags is restricted` asks for that setting: it does not hold back a pull request, and a release waits for it (step 4 of Releasing).

### Releasing

The documents are aligned with a release **before** its tag exists, because a tag is never moved and
the tagged commit is the one the release workflow builds and the readers clone. The same steps serve a
minor release (from `main`) and a patch release (from the maintenance branch, after the fix is on
`main`):

1. **The fix or the content is on the branch to tag**: `main` for a new minor version, `release/X.Y`
   for a patch, reached through a pull request (a fix is merged into `main` first and cherry-picked,
   `git cherry-pick -x -s`, without anything else from `main`).
2. **Write the release page `docs/releases/vX.Y.Z.md`**: what is in, what was verified and where, the
   known limits, the upgrade notes and the maintainer actions. It is the text of the release.
3. **Align the documents in the same pull request**: the README (the status paragraph and the quick
   start, which clones the tag `vX.Y.Z` and names the image), `docs/operations/compose.md`,
   `SECURITY.md` (supported versions), `info.version` of `api/openapi/admin.v1.yaml` (the version of
   the release; the file is attached to it) and, for a new minor version, the Compose default image
   (`ghcr.io/pandokos/pandokos:X.Y`, the moving tag of the minor version, so that a patch release
   reaches an installation without a change of the files). `TestLatestReleaseIsPinned`
   (`test/repo/release_test.go`) compares them with the newest page of `docs/releases` and fails
   when one still names another version (`info.version` may be ahead of the newest page while the
   next release is in development, never behind it). Open the same change against `main`, so that it does not
   lose the page.
4. **Merge, then tag immediately.** Check that the CI and the code scanning of the branch are green,
   that the last run of the `scheduled` workflow is green (the suite on every supported major of PostgreSQL and Valkey, fuzzing, the vulnerability checks of the
   repository and of the released image, the repository's rulesets), that the `upgrade`, `drill` and `sentinel` jobs
   are green on the commit, that a review record of the
   threat model exists for the release (`docs/architecture/threat-model-review-YYYY-MM.md`, with a letter after the month for a second one
   in a month, a short one when nothing changed; see [Reviews](docs/architecture/security-model.md#reviews) in the security model)
   and that the page links it and the drill record in force (`docs/operations/restore-drill-YYYY-MM.md`; a
   page that relies on the previous record says so), that, for a minor release, the request references of the two
   provider families were read again for a member that names another model (the lists are in
   `internal/modules/llmgateway/family/anthropic/other_models.go` and `internal/modules/llmgateway/family/openai/request.go`,
   and the places of a tool in `other_models.go` beside the latter),
   then, on the commit that holds the page: `git tag -s -a vX.Y.Z -m "vX.Y.Z"` (signed with a key of
   `.github/allowed_signers`: the release workflow verifies the signature, compares the name inside the signed tag with
   the name it was pushed as, and refuses any other) and
   `git push origin vX.Y.Z`. Between the merge and the push the quick start names a tag that does not
   exist yet, so the two are done together.
5. **The release workflow does the rest** (`release.yml`): it checks the tag and runs the CI, then
   builds and signs the image, attaches the SBOM and the provenance, verifies them, and creates the
   GitHub release with the SBOM and the administration API description. Verify the image by its digest
   with the commands of [docs/operations/container.md](docs/operations/container.md#verifying-a-release) and
   paste or link the release page as the release text.
6. **Move the pin of the upgrade test**: in the first pull request on `main` after a release, and after each
   patch release of the minor before the one in development, `test/upgrade/PREVIOUS` moves to that release
   (`version`, `commit` the tag points to, and `image` by digest: `git ls-remote --tags origin`,
   `docker buildx imagetools inspect ghcr.io/pandokos/pandokos:X.Y.Z`); run `make previous-binary` and
   `make test-upgrade` ([upgrade guide](docs/operations/upgrade.md)).
7. **A release that fails is not retried with the same tag**: fix forward with the next patch
   (`v0.1.2`), or the next candidate (`v0.2.0-rc.2`).

## Sign-off

By contributing you agree that your contribution is licensed under the [Apache License 2.0](LICENSE). Please sign off your commits (`git commit -s`) to certify the [Developer Certificate of Origin](https://developercertificate.org/).
