# Sprint 14.3 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points. "14.2 §n" is the design of sprint 14.2.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1, C2, C3, C4, C5, C6, C7, D, E, F. **Each is one commit** (C4, C5 and C6 may each be two: the files
  that move, then the edits), the tree builds after each, and the commands under "Done when" pass.
- **Risk marks.** Three parts get a second reviewer before the next part starts: **C2** (key domains: the
  labels of stored secrets), **C5** (the deletion and the move of a tenant) and **C6** (migrations and
  statements per owner). C4 is the largest part and is reviewed as "files that moved" and "lines that
  changed".
- Suggested grouping: A and B one agent; C1 with C3; C2 alone; C4 alone; C5 alone; C6 with C7 and D; E one
  agent; F one agent that did none of the others.
- **Open points that block:** O-2 and O-3 before C2; O-5 before C3; O-1 before C6; the others before E. If
  the maintainer decides against a recommendation, stop: the part as written does not apply.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for (`commit.gpgsign`, SSH): never disable it. No
   co-author line, no attribution line, no tool footer, no link to a session and no mention of an assistant or
   of a model in any commit message, pull request title or description, comment, review, release text or file.
2. **No behaviour change (D-23).** No string literal of the product changes: error texts, log messages and
   fields, metric names, configuration keys, audit actions and details, problem codes, plan lines. No file
   under `deploy/`; under `api/` only the 26 tag lines of C4; no `go.mod` or `go.sum` change. If something
   seems to need one, stop and ask.
3. **No migration.** No file is added to, changed in or removed from
   `internal/kernel/store/migrations/sql/`; its `migrations.sum` does not change; nothing touches the table
   `schema_migration`.
4. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/releases/` (but the one
   line E4 names), `docs/history/`, `test/fixtures/vault/v0.4-sealed.json`, and, once part A is committed,
   anything under `test/fixtures/v0.4/`. A fixture that stops matching means the code changed behaviour:
   fix the code. The only way to rewrite a fixture is to check out the commit of part A.
5. **Code moves, it is not rewritten.** In C4, C5 and C6 a function that changes owner keeps its body; the
   edits are the package clause, the qualifiers, the names of the kit and what the part names. Use `git mv`
   so that the history follows. If a body must change to compile and the part does not say how, stop and ask.
6. **Tests change by path only**, except those §9 lists under "Changed tests of earlier sprints", and there
   only as it says. If an assertion seems wrong, stop and ask.
7. **No secret anywhere.** Keys in tests are the published sequence of T-301 or generated in the test;
   plaintexts are canaries that say so. Never paste a key of `local/` into a file, a test or a message.
8. A cross-call between the two halves of `admin`, a seventh function of `tenantmove.Part` or a new kernel
   table in the read list of T-R139 is a question to the maintainer, not a choice (§5.5, §5.10, §5.13).
9. Probes (part F) are made in the working tree, run, and deleted before any commit. `local/` holds old
   copies of the tree and is never edited; rebuild them in part D.
10. New tests follow CONTRIBUTING: `t.Parallel()` first where nothing is shared; the identifier in the
    comment above each test (`// TestX is T-n: …`).

## Environment

```sh
make db-up valkey-up                 # local/testdb/env, local/testvalkey/env
make test-nodb                       # no database: two tests fail on origin/main too (14.2 §12), ignore those two
make test                            # everything of the root module; the limits package on its own
make generate-check                  # apigen, permdoc, the event schemas, sqlc: the generated code is current
make secrets                         # gitleaks, with the fixtures
GOBIN="$PWD/local/tools" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.5.0
PATH="$PWD/local/tools:$PATH" make lint          # the linter built with the Go of the tree
make previous-binary && make test-upgrade        # the upgrade from v0.4.0 (parts D and F)
make test-sdk                                    # the SDK suites against the document (parts C4 and F)
```

If `go install` cannot reach the module proxy, say so in the report of the part: the linter then runs in CI
only. "The short loop" below means `go build ./... && go vet ./... && make test-nodb`.

## Part A — Fixtures of v0.4 and the probe module (commit: `test: sprint 14.3 fixtures of what v0.4 shows in a fixed order, and a probe module's files`)

No product file changes. Everything here is written by a test with `-update`, run on the unchanged code,
never by hand; each test then passes without the flag.

Check first that the tree is the base: `git diff --stat 6a6afa3795ba7a787b053436b73b641c0512f3c5 HEAD -- internal cmd api`
prints nothing (or only what the orchestrator says was merged since). If not, stop and report.

| Fixture under `test/fixtures/v0.4/` | Written by (test, in its final package, with today's API) | Content |
|---|---|---|
| `catalogue.json` | T-1385, placed for now in `internal/kernel/authz` (moved in C3) | `authz.Catalogue()` and `authz.Roles()` as JSON arrays, in order, every field |
| `event-types.txt` | T-1386, for now in `internal/kernel/outbox/schema` | the nine names, sorted |
| `declare/platform.yaml`, `tenant.yaml`, `plan-{empty,equal,differing,conflicting}-{platform,tenant}.txt` | T-1390 in `internal/kernel/declare` | the export of the fake of `fake_test.go` filled with at least one item of every member (extend the fake's seed in the test, not the fake); the lines of `Plan.Preview()` for the four targets |
| `tenant-export/manifest.json` and the files | T-1392 in `internal/kernel/tenantexport` | over the fake of `writer_test.go`, clock fixed; `created_at` replaced by a constant before comparing |
| `move/inventory.txt`, `move/manifest.json` | T-1394 in `internal/kernel/tenantmove` | `name class` per line in the order of `Inventory`; the manifest of the fixture tenant of `fixture_db_test.go` with its times, digests and cell names replaced by constants (the file lists, classes and row counts stay) |
| `migrations.sum` | by command, not by test: `git show v0.4.0:internal/store/migrations/migrations.sum > test/fixtures/v0.4/migrations.sum`; then `diff` it with `internal/kernel/store/migrations/migrations.sum` (must be empty). The tag's commit is in `test/upgrade/PREVIOUS`; if the tag is absent locally use that commit | T-1397 |
| `erasure-statements.txt` | T-1393, block "with no eraser", in `internal/kernel/lifecycle` | the statements a whole deletion sends, as the recording proxy of the existing tests sees them, with identifiers and literals normalized as those tests do |

Also in this part:

- `test/fixtures/v0.4/README.md`: what each file is, the commit it was written at, and that it is never
  rewritten.
- `test/probe/sql/0021_probe.sql`: a copy of `test/upgrade/next/probe.sql` reduced to the table (named
  `probe_item`, columns `tenant_id`, `id`, `note`, `sealed bytea`, `key_version integer`), its row-level
  security, the trigger `tenant_open`, grants to the three runtime roles (`SELECT, INSERT, DELETE`), and the
  header `-- pandokos:compatible-from 20`. No Go file yet (the contract does not exist).

**Done when:** `make test` is green; each fixture test passes without `-update`; `make secrets` passes;
`git status` shows only new files under `test/` and the new `_test.go` files.

## Part B — Tests first (commit: `test: sprint 14.3 tests of the contract, key domains, owners and migrations`)

Write every test of §9 "New tests" that can be written against names that do not exist yet behind a build
tag `contract` (one tag for the sprint), so that the tree builds; each part C removes the tag from the tests
it makes pass. Tests that compare with a fixture (T-1385, T-1386, T-1390, T-1392, T-1394, T-1397, and the
"no eraser" block of T-1393) are already active from part A and stay green throughout.

The repository tests T-R137 to T-R145 go to `test/repo/contract_test.go`, each skipped with
`t.Skip("sprint 14.3 part Cn")` until its part; a skipped test names the part that removes the skip.

Which part activates what:

| Part | Tests made green |
|---|---|
| C1 | T-1383, T-1384, T-1395, T-1400, T-R138 (the list and the callers of `llmgateway.New`; the tables) |
| C2 | T-1378, T-1379, T-1381, T-1382, T-R143 |
| C3 | T-1385 (the owners and `Declare`), T-1386 (per owner) |
| C4 | T-1387, T-1388, T-1389, T-R141, T-R142 |
| C5 | T-1380, T-1391, T-1393, the probe blocks of T-1390, T-1392, T-1394 |
| C6 | T-1396, T-1399, T-R139, T-R140, T-R144 |
| C7 | T-R137 |
| D | T-1398 |
| E | T-R145 |

**Done when:** the short loop passes; `go vet -tags contract ./...` fails only for names this sprint creates
(list them in the report); `go test ./test/repo/ -run 'Contract|NoException|ModuleMatches|StatementsPerOwner|MigrationsPerOwner|OperationOwners|AdminSplit|KeysStay|SharedHistory' -v`
shows nine skips.

## Part C1 — The contract and the composition root (commit: `feat(kernel): the module contract and the list of modules`)

1. `internal/kernel/module/` (`doc.go`, `module.go`, `check.go`, `migrations.go`): the types of §5.1. In this
   part the mechanism types the contract names may not exist yet; declare each **where it will live**, as
   the smallest thing that compiles, and let its part fill it:
   - `declare.Section`, `declare.Step` (§5.7), `tenantexport.Kind` with its new fields (§5.8),
     `tenantmove.Part` (§5.10), `lifecycle.Eraser`, `outbox.EventType` (§5.4), `admin.Part`, `admin.Hooks`,
     `admin.Zones`, `admin.Base` with `NewBase` (§5.5; `Base` may hold only the logger, the pool and the
     clock for now), `adminapi.Routes` as an empty struct written by hand in `runtime.go` (C4 generates it).
   - `authz.Permission.Owner` is added now with the value `kernel` for every permission (C3 does the rest),
     so that `Check` can be written whole.
2. `Check`: the refusals of §5.1, each an error that starts with `module: ` and names the module and the
   item; T-1383 fixes the texts (write them in the test first, then here).
3. `Migrations(ms)`: `migrations.Load()` for the kernel; for each module with a non-nil `Migrations()`,
   `migrate.Load(fsys, ".")`; then the checks of §5.12. `migrate.Load` and `migrate.Migration` do not change.
   Add to `Migration` nothing; the owner of a file is known to the caller that needs it (T-R140 reads the
   directories).
4. `internal/modules/llmgateway/` (`doc.go`, `module.go`): package `llmgateway`; `Options` (empty for now);
   `New(Options) module.Module`. `Name()` is `llm-gateway`; `Tables()` is a sorted literal equal to the map's
   19 names; the other declarations return nil or zero until their parts; `Register` returns nil.
5. `cmd/pandokos/modules.go` with `modules(o)`; `serve`, `migrate`, `init`, `user`, `import-prices` and
   `openPools` take `module.Migrations(modules(…))` in place of `migrations.Load()`; `serve` runs
   `module.Check` right after the configuration is read and fails as a start error. The registrar is a small
   type in `cmd/pandokos` whose `Job` calls `process.run` with the role mapped to `jobGateway`, `jobAdmin`,
   `jobWorker`, and whose `Admin` appends to a slice (unused until C4). `Register` is called for each module
   after the pools are open and before the administration handler is built.
6. `test/probe/probe.go`: package `probe`, a `module.Module` with name `probe`, the migration of part A
   (embedded), the table `probe_item`, and options to switch each declaration on (a permission is **not**
   declared at `init`: T-1385's child process does that; the probe's `Permissions()` is nil unless the test
   asks). `test/dbtest` gets `WithModules(ms ...module.Module)`; its default list is
   `[]module.Module{llmgateway.New(llmgateway.Options{})}` and its template is built from
   `module.Migrations` of the list (a list with the probe gets its own template, keyed by the list's names).
7. The map: `internal/kernel/module` under `kernel`, `internal/modules/llmgateway` under `llm-gateway`.

**Done when:** the short loop and `make test` pass; `go test ./internal/kernel/module/... ./cmd/pandokos/ -run 'Check|OptionalPort|MergedMigrations|ModuleJob'`
passes; `go run ./cmd/pandokos migrate -status` against the test database prints what it printed before
(compare with the output on `origin/main`); T-R126 and T-R132 pass with the two new packages.

## Part C2 — Key domains ⚠ second review (commit: `feat(vault): key domains; the sealer and the unsealer are bound to one`)

Read 14.2 §5.5 and §5.9 first. O-2 and O-3 must be decided.

1. **Before any edit**, record what must not move:
   `go test ./internal/kernel/vault/ ./internal/modules/llmgateway/credentials/ -run 'TestV04|TestFormats' -v`
   passes; keep the output for the report.
2. `internal/kernel/vault/domain.go`: `Domain`, `NewDomain`, `String`, the table of the two domains of v0.4
   (§5.3) and an unexported `kernelWebhookDomain`. The three literals `pandokos/vault/v1/credential-encryption`,
   `pandokos/vault/v1/credential-fingerprint`, `pandokos/credential/v1` move here from `envelope.go`;
   `KindWebhookSecret` stays in `named.go` with its value, and the table refers to it.
3. `envelope.go`: `hkdfInfoEncryption`, `hkdfInfoFingerprint` and `labelCredAAD` are deleted; `DataKey` gets a
   field `domain`; `NewDataKey(raw, d, id, version)` derives with `d`'s infos (no fingerprint key when the
   domain has none; `Fingerprint` then returns an error: its signature becomes `(string, error)`; the two
   callers are the sealer and `tenantmove`); `credentialAAD` becomes a method that uses `d`'s label. **The
   order and width of the fields of the associated data, the HKDF call, the cipher, the format byte, the
   nonce and the tag do not change by one token.** `labelDataAAD` and `DataAAD` are not touched.
4. `named.go`: `namedAAD` is not touched. `SealNamed`, `OpenNamed` and `OpenSecret` build or receive a
   `DataKey` of the kernel's webhook domain; `OpenSecret` on a key of another domain is `ErrUndecryptable`.
5. `sealer.go`: `NewSealer(p, d)`; `Seal` builds the key with the sealer's domain. `EnsureDataKey` unchanged.
   A sealer of the kernel's webhook domain is what `SealNamed` needs.
6. `unsealer.go`: `UnsealerOptions.Domain` (required); the derived key is made with it; `Fingerprint`
   (§5.3) goes through `dataKey` exactly as `Unseal` does (same cache, same flight, same causes and
   `*UnsealError`).
7. `move.go` (`UnwrapDataKey`, `RewrapDataKey`): take a `Domain` for the key they return. `tenantmove`
   passes `llm-gateway/provider-credentials` for now (C5 moves that call into the gateway's part).
8. Callers, one line each: `credentials.NewOpener` (the domain is a package-level value of `credentials`,
   built once with `NewDomain`; a failure is a panic at `init`, the two arguments are literals);
   `cmd/pandokos/serve_admin.go` (`NewSealer`: until C4 the one sealer of `admin` is used for credentials
   and for `SealNamed`; give it the gateway's domain and let `SealNamed` take its own domain inside, as
   step 4 says, so that `admin` needs no second sealer yet); `cmd/pandokos/serve_worker.go` and `outbox`
   (`OpenNamed`: unchanged signature); `test/vaulttest`, `test/apitest`.
9. Tests of earlier sprints: only the construction lines (§9). In `golden_test.go` (T-1373) these are the
   calls of `NewDataKey` and `NewUnsealer`; in `credentials` (T-1374, T-305) none, if `newOpener` builds the
   unsealer. List every changed line of the two golden tests in the report of the part.
10. Remove the tag `contract` from T-1378, T-1379, T-1381, T-1382; remove the skip of T-R143 and make it
    pass (in `credentials`, tests are exempt; non-test code names none of the selectors today).

**Done when:** the command of step 1 passes with the same subtests; `git diff --stat` shows
`test/fixtures/vault/v0.4-sealed.json` untouched; `go test -race ./internal/kernel/vault/... ./internal/modules/llmgateway/credentials/...`
and `make test` pass; `grep -rn 'pandokos/vault/v1/\|pandokos/credential/v1' --include='*.go' internal cmd | grep -v _test`
prints lines of `domain.go` only. **Stop for the second review.** The reviewer reads the diff of
`envelope.go`, `named.go` and `domain.go` token by token against v0.4 and runs F5.

## Part C3 — Permissions and event types per owner (commit: `refactor: llm-gateway declares its permissions and its event types`)

O-5 must be decided.

1. `authz`: `Permission` gets `Rank` and `Roles`; `Declare` (§5.4); the catalogue becomes what was declared,
   sorted by rank when first read (`byName`, `builtin` stay `sync.OnceValue`; the first read sets a flag
   that `Declare` checks). The kernel's 43 permissions are declared in `authz`'s own `init` with ranks
   `10 × (position in v0.4, from 1)`. `buildRoles` keeps the four derived roles as they are; for the other
   six the explicit list is "every permission whose `Roles` names the role", sorted as today
   (`withIdentity`, `sorted`).
2. `internal/modules/llmgateway/perm/` (`doc.go`, `perm.go`): the 24 constants (same names without the
   package: `perm.CredentialUse`), their `Permission` values with the ranks of their v0.4 positions and the
   roles that hold them in v0.4 (read them off `buildRoles` before editing it:
   `credential-manager`, `usage-viewer`, `auditor`, `developer`, `inference`, `platform-auditor`), `init`
   calling `authz.Declare("llm-gateway", …)`, and `All() []authz.Permission`. The kernel's permissions that
   those six roles hold get their `Roles` in `authz`.
3. Replace `authz.<Name>` by `perm.<Name>` for the 24 constants everywhere (compiler-driven). A kernel
   non-test file must not need one: if one does, it is a cross-call of §5.5 that C4 resolves; leave it
   compiling through a local string constant marked `// C4` and list it in the report. Kernel test files
   import `perm` where they need the gateway's permissions in the catalogue.
4. `llmgateway.Module.Permissions()` returns `perm.All()`. `internal/permdoc` imports the list of modules
   (so `perm` is linked); `docs/reference/permissions.md` must not change.
5. Event types: `outbox.EventType`; `internal/modules/llmgateway/events/` with the three schema files
   (`git mv` from `internal/kernel/outbox/schema/`), `Types() []outbox.EventType`; the kernel's `schema`
   keeps six and returns `[]outbox.EventType` too; `outbox.Types(all)`, `outbox.Schema(all, name)` replace
   `SchemaTypes` and `Schema` (their two callers: `outbox` itself and `internal/cli/events.go`, which gets
   the list from the modules through the `cli` options). The literal list of tenant event types in
   `outbox/schema.go` (`io.pandokos.limit.exhausted.v1`, …) is the gateway's: it becomes what the modules
   declare. `make generate` copies the schemas of both directories to `docs/reference/events/`.
6. Move T-1385 to `internal/modules/llmgateway/perm` (package `perm_test`) and T-1386 to `events`; add the
   owner assertions and the `Declare` subtest (a child process: `exec` of the test binary with an
   environment variable, as the existing process tests of `cmd/pandokos` do).
7. The map: the two packages; the linter rules `perm-is-a-leaf` and `events-is-a-leaf` are written in C7.

**Done when:** `make test` and `make generate-check` pass with no change under `docs/reference/`; the three
schema files are renames at 100 % (`git diff -M --stat`); T-1385 and T-1386 pass without the tag;
`grep -rn '"credential:\|"catalog:\|"limit:\|"price_list:\|"model:\|"usage:read\|"tenant_setting:' --include='*.go' internal/kernel | grep -v _test`
prints nothing but what step 3 listed.

## Part C4 — `admin` split and the owner of each operation (commits: `refactor(admin): the gateway's handlers move to llmgateway/gwadmin`, then `feat(adminapi): an owner per operation; routes per owner`)

The largest part. Do it in this order; the tree builds after each numbered step.

1. **The label and the generator.** Add `x-pandokos-owner` to the 26 tags of `api/openapi/admin.v1.yaml`
   (§5.6 gives the owner of each). In `internal/apigen`: read it (`Tags` is already `[]map[string]string`),
   the refusals of §5.6, `Operation.Owner`, the interfaces per owner with `Server` as their union, `Routes`,
   `KernelRoutes`, `LlmGatewayRoutes`, `NewRouter`, and `NewHandler` written over them. The body of each
   `case` of the generated `serve` becomes the body of that operation's route function, with `h.server.X`
   replaced by the owner's server; nothing else in a body changes. Check with
   `git diff --stat internal/kernel/adminapi/adminapi.gen.go` and by reading that the types, the client,
   `Operations` and the validation code differ only by the `Owner` field and the moved bodies. Run the
   existing tests of `adminapi`, `apigen` and `cli`: green with no edit but the fakes' construction.
2. **The kit.** In `internal/kernel/admin`: `kit.go` with `Base`, `BaseOptions`, `NewBase` and the exported
   names of §5.5; `server` embeds `*Base`. Export by renaming (`inTenantPath` → `InTenantPath`, `errNotFound`
   → `ErrNotFound`, …) only what step 4 will need: start from the inventory of §12, and let the compiler of
   step 4 add or drop. Request state is reached through `RequestID(ctx)` and `PrincipalOf(ctx)`; `reqState`
   stays unexported. Tests of `admin` green.
3. **Hooks and the port.** `hooks.go`: `Part`, `Hooks`, `SubjectRemoval`, `Zones`. Rewrite the five points
   of §5.5 in the kernel's files to call the hooks of every part (in order; the first error wins; the detail
   maps are merged in order) and `Zones`. For now the gateway's side of each hook is a function in the same
   package, registered by `New` itself, so that behaviour is unchanged and the tests are green before
   anything moves. `time_zone.go` is cut in two: `zoneInForce`, `zoneName`, `tenantTimeZoneOut`,
   `setTimeZone`, `checkZone` stay (over `Zones`; `limits.NextChange(cal, now)` becomes
   `Zones.NextChange(inForce, now)`), and the two operations will move. Add the adapter
   `limits.Zones` → `admin.Zones` in the gateway (`gwadmin/zones.go`, created in step 4; until then in
   `cmd/pandokos`).
4. **The move.** `git mv` to `internal/modules/llmgateway/gwadmin/` the files whose operations are the
   gateway's: `active_currency.go`, `budget_currency.go`, `capability.go`, `convert_catalog.go`,
   `credentials.go`, `endpoints.go`, `limit_fields.go`, `limit_subjects.go`, `limit_usage.go`, `limits.go`,
   `metadata_keys.go`, `model_access.go`, `model_grants.go`, `models.go`, `platform_limits.go`,
   `price_imports.go`, `prices.go`, `providers.go`, `reports.go`, `tenant_credentials.go`,
   `tenant_prices.go`, `usage.go`, the two operations of `time_zone.go`, `ExportUsageRecords` of
   `exports.go` with what only it uses, and the gateway's half of `convert.go` (`credRow`, `credentialOut`,
   the active currency of the gateway's resources). Helpers that sit in a moved file but are generic
   (`inPlatform`, `platformEvent`, `refusal`, `bound`, `recordDataKey`, `has`, `empty`, `identity`,
   `fieldsError`) go to the kernel's `helpers.go` first, and into the kit if the gateway uses them.
   In `gwadmin`: `type server struct { *admin.Base; … }` with the fields `admin.Options` loses (validator,
   snapshot, refresh, `OnUnknownPrice`, ledger, zones) and a sealer of the gateway's domain; `New(Options)
   (*Handlers, error)`; `(*Handlers).Part() admin.Part` returning `adminapi.LlmGatewayRoutes(s)` and the
   three hooks (the functions step 3 left in `admin` move here). The gateway's error cases of
   `server.fail` (`catalog.FetchError`, `catalog.ErrDatasetInvalid`, `errCredentialRejected`,
   `errValidationUnavailable`) become, in `gwadmin`, a wrapper applied to every route's error that turns
   them into `*adminapi.RequestError` with today's code; check in `fail` that a `RequestError` takes the
   same path for status, headers and log as the case it replaces (the `Retry-After` cases are the kernel's
   and stay).
5. **Wiring.** `admin.Options`: `Base *Base`, `Parts []Part`; `New` builds the router with
   `adminapi.NewRouter` and refuses a document that is not fully served (catch the panic of `NewRouter`
   into the error T-1388 expects). `llmgateway.Options` gets the gateway's fields; `llmgateway.Register`
   builds `gwadmin` when `k.Admin != nil` and calls `r.Admin(part)`. `cmd/pandokos/serve_admin.go`: build
   the base, the kernel's sealer (domain `kernel/webhook-secret`), collect the parts, then `admin.New`.
   `admin.Handler.Stats()` keeps its content: the export counters are in the base, so the gateway's export
   counts where it did.
6. **Tests.** Move with their handlers (package clause `gwadmin_test`, path only):
   `active_currency_db_test.go`, `budget_currency_db_test.go`, `capability_db_test.go`,
   `catalogue_*_test.go`, `credentials*_db_test.go`, `limit_*_db_test.go`, `limits*_db_test.go`,
   `metadata_keys_db_test.go`, `prices_db_test.go`, `providers_db_test.go`, `reports_db_test.go`,
   `tenant_price*_test.go`, `tenant_prices*_test.go`, `time_zone_db_test.go`, `usage*_db_test.go`. A test
   file that spans both owners (the role matrix, the canary, the fuzz, `resources_db_test.go`,
   `update_bodies_db_test.go`, `reasons_db_test.go`) stays in `admin` and reaches the composed handler
   through `test/apitest`. Helpers used by both sides go to `test/apitest`; `export_test.go` seams follow
   their code (`afterRuleDeletion` to `gwadmin`). `test/apitest` composes as `cmd/pandokos` does.
7. Remove the tag from T-1387, T-1388, T-1389; remove the skips of T-R141 and T-R142. T-R35's subtest and
   T-R116 run on both packages. The map: `gwadmin` under `llm-gateway`; **do not** remove the exceptions
   yet (C7), though `admin` no longer needs them: check with
   `go list -f '{{join .Imports "\n"}}' ./internal/kernel/admin | grep modules` (prints nothing).

**Done when:** `make test`, `make generate-check` and `make test-sdk` pass; `git diff origin/main -- api/`
is 26 added lines; `git diff -M --stat origin/main -- internal/kernel/admin internal/modules/llmgateway/gwadmin`
shows the moved files as renames above 80 % (report those below, with the reason); the e2e suite
(`go test ./test/e2e/...`) passes; the log lines and problem codes asserted by the existing tests did not
need an edit.

## Part C5 — Declarative documents, tenant export, deletion and move by the modules ⚠ second review (commits: `refactor: declare, tenantexport and tenantmove take their lists from the modules`, then `feat(lifecycle): the deleter calls the modules`)

The four fixtures of part A are the acceptance of this part: run their tests after every step.

1. **`declare`.** `Section`, `Step`, `State`, `Planner`, `Document` as §5.7. Order of work: (a) turn
   `Document` into the keyed form with `Get` and its YAML methods, sections still all in `declare`, the
   kernel's and the gateway's as two slices: fixtures and tests green; (b) cut `planner.platform` and
   `planner.tenant` into the steps of the sections, in today's order of blocks (platform: providers,
   endpoints, models, grants, price overrides, ceilings, tenants, platform issuers; tenant: settings first
   half, roles, service accounts, model restriction, limits, price lists, token issuers, subject mappings,
   event destinations, settings second half), each block moved whole; `readPlatform` and `readTenant` are
   cut the same way into the `Read` functions, called in today's order; (c) `git mv` the gateway's sections
   to `internal/modules/llmgateway/gwdeclare/`. `Validate` is cut by member; a check that spans two members
   (a limit names a service account of the document) belongs to the section that owns the referring member
   and reads the other through `Document`. Orders: document order 10, 20, … in the order of the members of
   v0.4's `Document` struct per kind; step order 10, 20, … in the order of (b). `internal/cli/declare.go`
   builds `declare.New(sections)` from the list of modules. The error text for an unknown member: take it
   from a failing run of today's code and make it a literal of T-1391.
2. **`tenantexport`.** `Kind` as §5.8; `Kinds` becomes the kernel's nine; `writeKind`'s special cases
   (`settings`, `usage_record`, `audit_event`) become `Write` functions of their kinds; the gateway's seven
   kinds go to `llmgateway` (`export.go` in the root package: they are data and two small functions).
   `Options.Kinds`; `internal/cli/tenant_export.go` and `internal/apigen/exportschema.go` take the list.
   `File`, `Window` and what a `Write` function needs are exported.
3. **`tenantmove`.** `Part` as §5.10; `Inventory(parts)`; each entry point takes `Parts`. Move to
   `internal/modules/llmgateway/gwmove/` the 18 table entries with `modelsOfTenant` and `providersOfTenant`
   and the code of the table of §5.10. Table orders: 10, 20, … in today's order of the 57. The filters
   `byTenant` and `byTenantID` are exported constants of `tenantmove` (string constants: no statement is
   built at run time, as the comment of `Table` requires; keep that comment true). `CheckSecrets`: the
   kernel builds the callback over `vault.UnwrapDataKey` with the domain the part asks for.
   `cmd/pandokos/tenantmove.go` fills `Parts`. After this step
   `grep -n 'pandokos\.\(provider\|model\|limit_\|usage_\|price_\|tenant_price\|platform_limit\|metadata_key\)' internal/kernel/tenantmove/*.go | grep -v _test`
   prints nothing.
4. **Deletion.** `lifecycle.Eraser`; `Deleter.Erasers`; the table of §5.9 inside the `WithTenant` closure of
   `Deleter.tenant`, after `TenantErasureStep` returned. The class `module_residue` is added to
   `errorClass`; the metric and the log line of a failed step are the existing ones. `cmd/pandokos` fills
   `Erasers` from the modules, in reverse order of the list. `llmgateway.Lifecycle()` has a nil `Erase` and
   `gwmove.Part()`.
5. **The probe.** `test/probe` gets its section, export kind, eraser (`DELETE FROM pandokos.probe_item`
   limited to the batch, in the tenant's session) and move part; remove the tag from T-1380, T-1391,
   T-1393 and the probe blocks of T-1390, T-1392, T-1394.
6. The map: `gwdeclare`, `gwmove`.

**Done when:** the fixture tests of `declare`, `tenantexport`, `tenantmove` and the "no eraser" block of
T-1393 pass with the fixtures of part A unchanged (`git status test/fixtures` is clean);
`go test ./internal/kernel/declare/... ./internal/kernel/tenantexport/... ./internal/kernel/tenantmove/... ./internal/kernel/lifecycle/... ./internal/modules/llmgateway/... ./internal/cli/...`
and `make test` pass; `go list -f '{{join .Imports "\n"}}' ./internal/kernel/declare ./internal/kernel/tenantexport ./internal/kernel/tenantmove ./internal/kernel/lifecycle | grep modules`
prints nothing. **Stop for the second review.** The reviewer checks the table of §5.9 against the code line
by line, runs T-1393 and T-1380 with `-count=5 -race`, and reads the diff of `import.go`, `release.go` and
`verify.go` as moves.

## Part C6 — Migrations and statements per owner ⚠ second review (commits: `refactor(store): the gateway's statements are generated in llmgateway/queries`, then `feat(store): a migration directory per owner`)

O-1 must be decided.

1. **`sqlc` first, on a copy.** In a scratch copy of the tree (`git worktree add` to the scratchpad, removed
   afterwards): split the SQL as step 2 says, write `sqlc.yaml` as step 3, run
   `CGO_ENABLED=0 go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate` (the version is the
   Makefile's `SQLC`; read it there) and `go build ./...`. If a Go file names a model struct that
   `omit_unused_structs` removed from its package, the statement that returns it is in the wrong directory
   or the code builds the struct by hand: report which, and stop if moving the statement breaks rule 1 or 2
   of §5.13.
2. **The split.** `git mv` to `internal/modules/llmgateway/queries/sql/` the files `catalog.sql`,
   `credentials.sql`, `limits.sql`, `prices.sql`, `reports.sql`, `tenant_prices.sql`, `usage.sql`. Move back
   to kernel files the statements that name kernel tables only: `GetTenantTimeZone`, `LockTenantTimeZone`,
   `SetTenantTimeZone`, `ResolveLimitSubject`, `DeletePlatformIssuerLimitRules` (to `tenants.sql`,
   `issuers.sql`), `GetTenantActiveCurrency`, `LockTenantActiveCurrency`, `SetTenantActiveCurrency` (to
   `tenants.sql`), `CountUsablePins` (to `virtual_keys.sql`), `ListTenantsForWorker` (to `tenants.sql`).
   Statements that call a function only (`RecordUnlimitedTraffic`, `TenantRetention`, `PlatformRetention`,
   `EnsureUsagePartitions`, the advisory locks, `ClockTimestamp`, `NewCredentialID`) and those on the view
   `provider_credential_metadata` stay with the gateway. Recompute the classification with the script idea
   of §12 (statement by statement: the `pandokos.<table>` names after `FROM`, `JOIN`, `INTO`, `UPDATE`) and
   put the final list by name in the report; a statement that writes a kernel table from a gateway file, or
   names a gateway table from a kernel file, is a stop.
3. `sqlc.yaml`: two `sql` entries, same `schema` list (the kernel's migration directory; the gateway's is
   added by the sprint that puts its first file there: `sqlc` is not given an empty directory), same
   options and overrides, plus `omit_unused_structs: true`. Makefile: `GENERATED`, the text of `generate`.
4. Callers: `queries.X` of a moved statement becomes the gateway's package. In a file that uses both
   packages the kernel's is imported as `kqueries`. A variable `q` that served both becomes two. No call
   moves across a transaction boundary. Tests of moved statements move to the new package (T-1399).
5. **The directory.** `internal/modules/llmgateway/migrations/` (`migrations.go`: `//go:embed sql` and
   `FS() fs.FS` returning the sub file system; `sql/README.md` with the rules of §5.12 in ten lines).
   `llmgateway.Migrations()` returns it. `module.Migrations` ignores files that are not `*.sql` (as
   `migrate.Load` does). No `migrations.sum` while the directory has no SQL.
6. `test/ownership.MigrationTables(root)` reads the kernel's directory and
   `internal/modules/*/migrations/sql`; add `MigrationFiles(root) map[owner][]file` for T-R140. Makefile:
   `migrations-sum` loops over the directories that hold SQL; `next-binary` gets `NEXT=module`: as
   `compatible`, but the synthetic file goes to the gateway's directory (with its `migrations.sum`), into
   `local/next-module`.
7. Remove the tag from T-1396 and T-1399; remove the skips of T-R139, T-R140 and T-R144. T-R144's two
   literals are written from a run of the test's own derivation and compared by hand with §5.13; a
   difference from the eight functions or the four column groups is reported, not silently adopted.
8. The map: `queries` and `migrations` of the gateway. (`internal/kernel/store/queries` leaves `mixed` in C7.)

**Done when:** `make generate-check` and `make test` pass; `git diff --stat origin/main -- internal/kernel/store/migrations`
is empty; `go run ./cmd/pandokos migrate -status` on a fresh database and on the test database prints
what `origin/main` prints; `make next-binary NEXT=module && ls local/next-module/pandokos`;
`go test ./test/isolation/...` passes. **Stop for the second review.** The reviewer runs F6 (the upgrade
suite) on this commit before C7 starts.

## Part C7 — Empty the lists (commit: `refactor: no known exception and no mixed package left`)

1. `docs/architecture/ownership.yaml`: `mixed: []`, `exceptions: []` with the comment of §5.14; the header
   names T-R137 to T-R145; recount the packages (expected: kernel 29, `llm-gateway` 23, shell 11) and fix
   §4 of sprint.md if the count differs, saying why.
2. `test/repo/boundary_test.go`: the two literals of T-R129 empty, with the comment of §5.14;
   `test/ownership`: `validUntil` returns false; its tests adjusted (§9).
3. `.golangci.yml`: remove `"!**/internal/kernel/admin/**"` from `kernel-never-imports-a-module`. Add:
   - `gwadmin-never-opens` on `**/internal/modules/llmgateway/gwadmin/**`: the content and texts of
     `admin-never-opens`.
   - `perm-is-a-leaf` on `**/internal/modules/llmgateway/perm/**`: allow the standard library and
     `internal/kernel/authz`; desc "the permissions of the gateway are declared to the kernel's catalogue
     and know nothing else".
   - `events-is-a-leaf` on `**/internal/modules/llmgateway/events/**`: allow the standard library and
     `internal/kernel/outbox`; desc "the event types of the gateway are data: the schemas and their names".
   - `module-contract-is-kernel` on `**/internal/modules/**`: deny `internal/kernel/store/migrate`; desc "a
     module gives its migration files to the kernel and never runs the migrator".
   - the rules that deny `internal/kernel/admin` to a gateway package (`credentials-is-below-the-planes` and
     the like) deny `internal/modules/llmgateway/gwadmin` as well.
   T-R130 and T-R134 must pass on the result.
4. Remove the skip of T-R137. Remove the build tag `contract` wherever it is left; `grep -rn 'contract' --include='*_test.go' . | grep '//go:build'`
   prints nothing.

**Done when:** `go test ./test/repo/ ./test/ownership/` passes with no skip of this sprint (T-R145 is still
skipped until E); `make lint` passes; `make check` passes.

## Part D — Build, generators, CI files, upgrade (commit: `build: generators and the upgrade suite take the list of modules`, only for what is not already done)

1. `make generate-check`, `make secrets`, `make image` and the container suite pass.
2. `.github/workflows/ci.yml` and `scheduled.yml`: the upgrade job builds `make next-binary NEXT=module` and
   its image beside the two others (one line each where the others are); no new job. `release*.yml` is not
   touched: `git diff origin/main -- .github/workflows/release*.yml` is empty.
3. `test/upgrade`: T-1398 (`TestUpgradeKeepsTheLedger`, in `schema_test.go`): read every column of
   `schema_migration` before the upgrade and after it; rows 1 to 20 equal, count equal. One rolling test
   (the smallest of `rolling_test.go`) also runs with the module variant of the next binary: the synthetic
   migration is applied as row 21 from the gateway's directory, and the previous binary accepts or refuses
   it by its header exactly as with the kernel variant.
4. `make previous-binary && make next-binary && make next-binary NEXT=incompatible && make next-binary NEXT=module && make test-upgrade`.
5. `.gitattributes` and `.gitleaks.toml`: add the new generated directory and the fixtures if the existing
   entries are by path.

**Done when:** step 4 passes; the report gives its duration and the count of tests run.

## Part E — Documentation and decision records (commit: `docs: sprint 14.3 the contract: modules, key domains, migrations per owner; ADR 0088 amended`)

### E1. ADR 0088

Amend in place; keep decisions 1 to 7 but for the sentences that say work remains.

- Header: "Records decisions K-1 to K-10 … requirements KRN-01 to KRN-11; sprints 14.1, 14.2 and 14.3."
  Status stays `proposed` until the maintainer accepts the sprint; T-R131 accepts both values.
- Decision 4: `adminapi` is "one OpenAPI document, each tag labelled with its owner"; no package is mixed.
- Decision 5: the lists are empty since sprint 14.3; an entry needs an amendment of this record. No further
  package is marked internal, and why (D-14); T-R143 is named as what protects the keys and the migrator.
- Decision 7: one sentence added: the sealer and the unsealer are bound to a key domain (decision 10).
- New decisions, each three to eight lines, from sprint.md:
  8. **The module contract (K-10; KRN-06).** §5.1, §5.2; internal, not promised by 1.0 (P-2); what stays
     wired by the composition root (D-20).
  9. **Table ownership, statements and migrations per owner (K-5; KRN-04, KRN-09).** §5.12, §5.13: one
     ledger and one sequence; the rule on the numbers; the three rules on statements with the read list.
  10. **Key domains and mode A (K-8, K-9, P-3; KRN-07, KRN-08).** §5.3 with the table of the two domains of
      v0.4, said plainly: they share one encryption subkey and differ by their label.
  11. **Ports (K-6; KRN-05).** §5.11.
  12. **The order of declared lists.** D-3.
  13. **The shared history.** D-18 with the two closed lists.
- Consequences: replace the bullet about four exceptions and seven mixed packages by: none is left; what the
  shared history keeps; the contract has one user and is expected to change in epics 15 and 16.
- Alternatives considered, added: a ledger per owner; a zero domain for the gateway; one label per operation
  instead of per tag; an instance of the catalogue passed to every caller instead of `Declare`; rewriting
  the erasure in Go; marking the key providers internal.
- History: `- 2026-12-…: amended by sprint 14.3: the module contract, key domains, migrations and statements
  per owner, ports; no exception and no mixed package left.`

ADR 0008 and ADR 0033: one history line each ("key domains: the labels of this record are those of the
domains `llm-gateway/provider-credentials` and `kernel/webhook-secret`; new domains derive their labels by
the rule of ADR 0088, decision 10"). ADR 0017: one history line (the extension `x-pandokos-owner` on tags).
Run T-R131 and T-R136 after the edit: both must still pass.

### E2. Living documents

- `docs/architecture/overview.md` §11: the layout block gains the directories of §4; one paragraph on the
  contract with a link to ADR 0088.
- `docs/architecture/data-model.md`: where it lists tables or migrations, one paragraph: owners are in the
  map; migrations per owner from 0021; the two closed lists of D-18.
- `docs/architecture/security-model.md`: key domains in the section on the vault (the table of §5.3, the
  sentence on deletion); test names it cites that moved package (`threatmodel_test.go` checks them).
- `docs/reference/admin-api.md`: `x-pandokos-owner` beside the other extensions.
- `CONTRIBUTING.md`: "adding to a module": where a handler, a permission, a statement, a migration, a
  section go; "adding a module": the checklist of §11 (epic 15) in eight lines.
- `docs/operations/upgrade.md`: no change expected; if it describes the migration directory by path, the
  path of the module's directory is added.

### E3. README

One short paragraph after the opening, and nothing else (the presentation is epic 10):

> Pandokos is built as a security kernel (tenancy, identity, authorization, keys, audit, events, the
> lifecycle of a tenant's data) with products on top of it. The language-model gateway described here is the
> first module; the design is in
> [kernel and modules](planning/proposals/kernel-and-modules-high-level-design.md).

Check the link target exists from the README's directory; adjust the wording to the README's voice if the
first paragraph changed since.

### E4. Planning files

`planning/roadmap.md` and the epic file: the status of 14.3 as the orchestrator says; `docs/releases/v0.5.0-draft.md`:
one line under internal changes ("the gateway is the first module on a security kernel; nothing changes for
installations"). `sprint.md` front matter and §10 are updated by the orchestrator, not by this part.

Remove the skip of T-R145.

**Done when:** `go test ./test/repo/` passes with no skip of this sprint; the documentation link check of
the repository tests passes; `make check` passes.

## Part F — Verification (no commit unless something is found)

Done by an agent that wrote none of the parts. Report each step with its command and result.

- **F1. Everything.** `make check`; `go test ./test/isolation/... ./test/e2e/...`; `make test-sdk`;
  `make image` and the container suite; `-race` on `vault`, `credentials`, `lifecycle`, `admin`, `gwadmin`.
- **F2. Nothing an installation sees.** `git diff origin/main --stat -- api/ deploy/` (26 lines of the
  document); `git diff origin/main -- internal/kernel/store/migrations/` (empty);
  `git diff origin/main --stat -- docs/reference/` (only `admin-api.md`); `git status test/fixtures` after
  the whole suite (clean); `git log --oneline -- test/fixtures/vault/v0.4-sealed.json` (one commit);
  the configuration reference and the Helm values are untouched. Grep the diff for changed string literals
  in non-test Go files outside moved lines:
  `git diff -M origin/main -- '*.go' ':!*_test.go' | grep '^[-+].*"' | grep -v '^[-+]\s*"github.com' `
  and account for every pair that is not a moved line (expected: import paths, the new error texts of
  `module.Check`, `NewDomain`, `Declare`, `NewRouter`, the class `module_residue`).
- **F3. The tests bite** (each probe is made, seen to fail, and removed):
  1. an import of `internal/modules/llmgateway/catalog` in a kernel file → T-R128, T-R137 and the linter;
  2. an `UPDATE pandokos.tenant` in a gateway SQL file, and a `SELECT … FROM pandokos.model` in a kernel one
     → T-R139;
  3. a module file that calls `Unwrap` on its `KeyProvider`, and one that writes `pandokos/credential/v1`
     → T-R143;
  4. a tag without owner, and an operation of tag `credentials` given the permission `tenant:read`
     → `make generate` fails; T-R141;
  5. a changed rank of one permission → T-1385; a swapped `Order` of two sections → T-1390; of two export
     kinds → T-1392; of two move tables → T-1394;
  6. one byte changed in the HKDF info of the gateway's domain → T-1373, T-1374, T-1379 and T-301 (if only
     some fail, report which did not);
  7. an eraser called when the answer is `scheduled` → T-1393;
  8. a file `0020_x.sql` and a file `0021_x.sql` twice in two directories → T-1395, T-R140; a kernel file
     `0021` that names `pandokos.provider` → T-R140;
  9. a new entry in `mixed` → T-R129.
- **F4. The linter**, built with the Go of the tree: `make lint` clean; the probes 1 and 3 of F3 are also
  refused by a depguard rule (name the rule).
- **F5. Stored secrets (the review of C2, repeated on the final tree).** The command of C2 step 1; then, with
  the test database: a credential and an event destination created through the API by the **v0.4.0 binary**
  (`local/previous/pandokos`) are read by this tree: a model call uses the credential, a test event is
  signed (the upgrade suite's T-1130 to T-1133 do the first; say which test does the second, or do it by
  hand and describe it).
- **F6. The upgrade.** Part D step 4 on the final tree; T-1398; the way back (`back_test.go`) passes: the
  v0.4.0 binary runs on the schema this tree leaves, because the schema is the same.
- **F7. The move across versions.** A bundle exported by `local/previous/pandokos tenant-move export` from
  a v0.4.0 cell is verified and imported by this tree, and the reverse, if the suite `test/cells` has such a
  case; if it has none, do it once by hand with the fixture tenant and describe the result. A refusal for a
  reason other than the ledger (which is equal) is a finding.
- **F8. Counts.** The map: packages per owner, 59 tables, empty lists. `adminapi.Operations`: 107 and 72.
  The catalogue: 43 and 24. Statements: the gateway's package holds what C6 reported.
- **F9. Size.** `wc -l` of `internal/kernel/admin` and `gwadmin` (non-test) against the 13,222 lines before:
  the sum grows by the kit and the hooks only; report the three numbers.

## What the implementer does not do

- No migration, no change of a stored format, no new configuration key, metric or log line.
- No edit of the erasure functions, of the retention functions or of any function of the shared history.
- No move of the inference listener or of the gateway's existing jobs behind `Register`.
- No port between modules, no cache of opened values in the kernel, no mode B.
- No renaming of a package, type or function that this plan does not name.
- No rewrite of a fixture, no weakening of an assertion, no skipped test left behind.
- No commit that mentions a tool, an assistant or a model; no push, pull request or merge: the orchestrator
  does those.
