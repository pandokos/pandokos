# Sprint 17.2 — Implementation plan

- Design: [sprint.md](sprint.md). "§n", "D-n", "M-n", "T-n" and test IDs refer to it. Where the two disagree,
  sprint.md wins and the disagreement is reported.
- Branch: `sprint/recognition-s2`, realigned on `main` after 17.1 is merged. Each part is run by an agent that
  reads sprint.md, this file and the rules below, and nothing of an earlier conversation.
- **Order.** Part 0 first. Then six lanes side by side, each in a work tree of its own: **R, T, C, M, H, F**. Then
  **G**, the switch, which needs all six. Then **X** (four lanes) and **D** side by side. Then **Z**.

```
0 ──► R ─┐
      T ─┤
      C ─┤
      M ─┼──► G1 ──► G2 ║ G3 ──► G4 ──► G5 ──► X1 ║ X2 ║ X3 ║ X4 ║ D ──► Z
      H ─┤
      F ─┘
```

## What can run side by side, and why

A lane owns its files: no other lane opens them for writing. The orchestrator merges the lanes in the order R, T,
C, M, H, F; by the table below no merge has a conflict. A lane that finds it must touch a file of another stops
and reports.

| Lane | Owns | Needs |
|---|---|---|
| R | `recognizer/`, `recognizer2/`, `test/recognizer/`, `test/recognizer2/`, `Makefile`, `.github/workflows/`, `deploy/`, `docs/reference/recognizer-contract*.md`, `test/repo/{recognizer2,release,supplychain,recognizer_python,chart}_test.go`, `test/compose/` files that name the recognizer's image | nothing |
| T | `internal/modules/pseudonymization/token/` | nothing |
| C | `internal/modules/pseudonymization/recognizer/`: new files only, beside the client of version 1 | nothing |
| M | `…/migrations/`, `…/queries/`, `…/policy/`, `…/psdeclare/`, `…/psstore/policy.go` and what reads or writes a settings row in `…/psstore/`, `…/psadmin/{policies,settings}.go` and a new `kinds.go`, `api/openapi/`, `internal/kernel/adminapi` (generated), the commands of pseudonymization in `cmd/pandokos/client.go`, `test/probe/sql/` | nothing |
| H | `internal/modules/llmgateway/gateway/{protect,ports}.go` and their tests | nothing |
| F | `test/personal/recognizer.go` and its test | nothing |
| G | `…/detect/`, `…/scope/`, `…/canon/`, `…/psgateway/`, `…/psstore/` (after M), `…/psadmin/protect.go`, the root package of the module, `cmd/pandokos/serve_pseudonymization.go`, `internal/config/`, `internal/telemetry/`, the deletions of §4 in `internal/`, `test/repo/kept_out_test.go` | all six |
| X1 to X4 | test directories, one set each (part X) | G |
| D | `docs/` but the contract page, `README.md`, `test/repo/removal_test.go` | the design; finished after G |

Inside G, G2 (the wrapper: `psgateway/{recognize,cut,memory}.go`) and G3 (`detect/`, `scope/`, `canon/`) do not
share a file and run side by side once G1 has fixed the interface between them.

**A commit builds; the branch is green at Z.** After every commit `go build ./... && go vet ./...` pass, and the
tests of the packages the part owns pass. Tests that start the two images together (Compose, the canaries with
the recognizer) fail between R and the end of X, because the image is new and Pandokos is not yet: that is
expected, and nothing is skipped or weakened for it.

## Rules for the implementer

1. **Commits.** Signed off in the maintainer's name (`git commit -s`), with the identity and signing of the
   repository's configuration, never changed. A message says what changed and why. No trailer and no line, in a
   commit, a comment or a document, that attributes the work to a tool or an assistant. No push, pull request,
   tag, branch, merge or rebase: the orchestrator does that.
2. **Tests first.** Each part writes the tests that sprint.md gives it, sees each fail for the right reason, and
   commits them alone. Later commits make them pass and never weaken, skip or delete one. A wrong test is
   corrected in a commit of its own that says why. A test of v0.7 that tested deleted behaviour is deleted in the
   commit that deletes the behaviour, and the message lists it.
3. **Measure files are only measured.** Never open, print or search a file named `*-measure.jsonl`, `holdout`,
   `final`, or anything under `test/recognizer/corpus` but `tuning.jsonl`, under
   `experiments/pseudonymization/corpus`, or under a `testdata` of `detect`.
4. **No rule comes back.** No list of words, no expression for a kind of personal data, no checksum, no title and
   no particle is written in Go, in a test helper or in the fake of part F. If a test seems to need one, the
   recognizer is told what to find instead (D-13). The check characters of `test/personal/values.go` are allowed: they
   make the invented values ones that the recognizer verifies when it runs from its image, and nothing of the product
   reads them.
5. **No gap is filled silently.** Every `file:line` of sprint.md is checked before it is built on. Where the plan
   is silent or wrong: verify in the code, take the resolution that keeps the guarantees of sprint.md §6, continue,
   and declare it in the report of the part. A point marked **M** is never decided by an implementer.
6. **Fail closed.** Where a choice is between refusing a call and sending something unsearched, refuse, and report.
7. **Secrets and values.** No committed line may be reported by the secret scan: `make secrets` before closing a
   part; an entry in `.gitleaks.toml` is not a fix. Canary values are built at run time. No personal value, no
   canonical form and no part of a name is written to a log, a metric, a trace, an error or a record.
8. **Nothing real** in a test or an example: invented people, reserved domains, codes that cannot exist.
9. **Never write a digest, a sum, a version or a figure you have not verified in this run.**
10. **Generic product.** No integrator, customer or other project is named. English, in the style of the files
    around. A comment says what the code does, not which sprint or decision asked for it.
11. **Before closing a part:** the commands of the part, `go build ./... && go vet ./...`, `go test ./test/repo/`,
    `make secrets`, a clean tree. Then a short report: commits, lines added and deleted (`git diff --shortstat`
    against the start of the part), deviations, what the next part must know.

## Environment

- `make db-up` before any test that needs PostgreSQL; `make generate` after a change of the OpenAPI document or
  of a query, and `make generate-check` before closing; `make migrations-sum` after a change of a migration.
- A build that downloads can fail where a proxy stands between the build and the network. Never add a
  certificate, an insecure flag or a proxy variable to a Dockerfile or a script: make the model and the packages
  on the host (`make recognizer-model recognizer-deps` after part R) and give them to the build with
  `--build-context`, and say in the report which builds ran that way. CI runs the real build.
- Slow commands in the background, one at a time. Stop only what you started, and remove only the containers you
  started.
- Filter test output: `go test … 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.

---

## Part 0 — Facts, before anything is built on them (no commit)

1. `git log --oneline -1 origin/main` holds the merge of 17.1; the branch is on it.
2. `gh release view recognizer-lists-1 --json assets` shows the archive of the lists; its sum is the one of
   `recognizer2/lists.lock`.
3. `make recognizer2-image` builds, and `make test-recognizer2` passes, before anything is renamed.
4. `ls internal/modules/pseudonymization/migrations/sql | tail -1` is `0055_restoration_tokens.sql`, and
   `ls test/probe/sql` shows the probe that `make next-binary` adds: note its number.
5. `git grep -n '2\.0\.0' -- recognizer2 test/recognizer2 docs/reference docs/adr` lists every place that names
   the version of the engine.
6. The counts of §4: `for p in recognizer internal/modules/pseudonymization/{names,pattern,rules,role}; do
   git ls-files $p | xargs cat | wc -l; done`. Write them in the report; they are the base of the as-built count.

If 2 or 3 fails, stop: the orchestrator decides.

---

## Part R — The new image takes the place of the old

Verification of the whole part: `make recognizer-image recognizer-texts test-recognizer`,
`go test ./test/repo/`, `make chart-lint`, `git grep -n -i 'recognizer2' -- . ':!planning' ':!docs/history'` empty.

### R1. Delete and rename (commit: `recognizer: the new one takes the place of the old`)

1. `git rm -r recognizer` and, in `test/recognizer`, everything but `corpus/` and `coverage/`. If `coverage` needs
   a file of `gen/` or `recorded/` to build, keep that file and say so.
2. `git mv recognizer2 recognizer`; `git mv test/recognizer2/* test/recognizer/`.
3. In the moved files: the build tag `recognizer2` becomes `recognizer`; `PANDOKOS_TEST_RECOGNIZER2_IMAGE` becomes
   `PANDOKOS_TEST_RECOGNIZER_IMAGE`; the container name prefix `pdk-recognizer2` becomes `pdk-recognizer`; paths
   and import paths follow. Test IDs and test names keep their numbers.
4. `test/repo/recognizer2_test.go` becomes `recognizer_lists_test.go` (T-R274 to T-R276, new paths);
   `recognizer_python_test.go` reads the new Dockerfile.
5. The deleted tests of `test/recognizer` imported `internal/…/{rules,names,recognizer}`: nothing else of this
   part touches `internal/`.

### R2. The version of the engine (commit: `recognizer: the engine reports the version of the release`)

`ENGINE` in `recognizer/app/server.py` is the version of the newest page of `docs/releases/`, in the exact form
T-R266 wants (`test/repo/release_test.go:281`). `git mv docs/reference/recognizer-contract-v2.md
docs/reference/recognizer-contract.md` (the page of version 1 is deleted by the move), with the line of T-R266
(`:282`) in it and every link to either page corrected across `docs/` and `planning/epics/17-recognition-boundary`
(links only; part D owns the rest of `docs/`). The tests of 17.1 that read the version follow. T-R266 passes.

### R3. Makefile and CI (commit: `ci: one recognizer`)

1. Makefile: the targets of v0.7 (`recognizer-model` to `recognizer-measure`, `names-raw`, `names`) are deleted;
   the `recognizer2-*` targets and variables lose the `2` (`RECOGNIZER_IMAGE ?= pandokos-recognizer:local`,
   `local/recognizer`); the fuzz line of the old client (`:236`) names the target part C keeps (`FuzzDecode`, same
   package); the target `budget` (`:352-364`) runs the budget test of the new directory (T-2741) in place of
   `TestT1899Budget`.
2. `ci.yml`: delete the job `recognizer` (`:706-827`); the job `recognizer2` takes its name, cache scope
   (`scope=recognizer`), image tag (`pandokos-recognizer:ci`) and artifact names (`sbom-recognizer-ci.spdx.json`);
   its group `image` also builds `linux/arm64` (no load, cache only) and runs the contract tests (T-2726 to T-2728)
   on that platform under emulation if they end within the time of the job, else builds only and says so; it runs
   the Compose tests of the recognizer that the old job ran (`:797-802`). The comment at `:674` stays true.
3. `test/repo/supplychain_test.go`: the list of targets both workflows run (`:133`) follows the Makefile. No
   assertion is removed.

### R4. Compose, chart, release (commit: `deploy: the recognizer needs 1,000 MB`)

1. `deploy/compose/recognizer/compose.yaml`: `mem_limit: 1000m`.
2. `deploy/helm/pandokos/values.yaml:36-44`: memory `1000Mi`, request and limit; the comment names
   `RECOGNIZER_THREADS` and `RECOGNIZER_QUEUE` and not the two variables of the old server. `values.schema.json`,
   `README.md` of the chart (`:31`) and `ci/recognizer.yaml` follow. `_config.tpl`: the key `digest` in place of
   `model_digest` where the chart lists the keys of the recognizer.
3. `release.yml`: the step "Verify the model of the recognizer" (`:346-362`) reads the digest of the model the new
   image reports and compares it with `digest` of `recognizer/model.lock`; the release notes step (`:483-489`)
   reads the same file. The jobs, their order and their rights do not change: `supplychain_test.go:422-626` passes
   unchanged.
4. T-R278, written first.

---

## Part T — Labels

Files: `internal/modules/pseudonymization/token/`. Verification: `go test ./internal/modules/pseudonymization/token/`.

1. Tests first: T-2756. The list of v0.7 tokens is written from the table of v0.7 (`token.go:60-81`) before the
   table is changed.
2. `Language` takes `en`, `it`, `fr`, `de`, `es`; `reserved` is the table of §5.7 plus `IBAN` (kind `iban`),
   `TEXT`, `TESTO`. The kinds of the table are those of the vault (§5.5): `name` for the given and family rows.
   `Label(kind, family, l)` and `Person(l)` keep their signatures; an unknown language writes English.
3. Add `func Languages() []Language` and `func Kinds() []string` (sorted), for T-R279 and for `policy`.
4. `prefix.go` reads a streamed token from the same table: its tests get a token of each new language.

Commit: `token: labels for nineteen kinds in five languages`.

---

## Part C — The client of contract version 2

Files: new files in `internal/modules/pseudonymization/recognizer/` (`question.go`, `ask.go`, `catalogue.go` and
their tests). The client of version 1 is not touched: G deletes it. Verification:
`go test ./internal/modules/pseudonymization/recognizer/` and
`go test ./internal/modules/pseudonymization/recognizer/ -run '^$' -fuzz '^FuzzDecode$' -fuzztime 60s`.

1. Tests first: T-2745 to T-2749, against an `httptest` server written from the page of the contract, not from the
   Go types.
2. The types and the three methods of §5.1. `Ask` and `Info` share `do` and `statusError` with version 1
   (`client.go:295`, `:338`) until G removes the old paths: same transport, no redirect, same limits.
3. Decoding is strict: unknown members of an answer are ignored (the contract may grow in 2.x), every known
   member is checked as §5.1 says. `FuzzDecode` covers the new decoder.
4. Errors: add `ErrRefused`; `ErrModel` is reused for the pin and its outcome word becomes `digest_mismatch`
   (G renames the identifier when the old client goes). The error type holds the class and the status, as today,
   and never the `value` or `message` of the recognizer.
5. `Catalogue()` is safe for concurrent use; `Ask` stores the digest it saw and marks the catalogue stale when it
   differs.

Commit: `recognizer client: contract version 2 beside version 1`.

---

## Part M — Schema, policies, settings, API

Verification: `make db-up generate-check migrations-sum`, `go test ./internal/modules/pseudonymization/{policy,psdeclare,migrations,psstore,psadmin}/...`,
`go test ./test/pseudonymization/ -run 'Policy|Settings|Schema'`, `go test ./test/repo/`.

Additive until G: this part removes `ordinary_words` and `labels` from the API, the documents and the queries,
and **leaves the Go members** `policy.Policy.OrdinaryWords`, `.Labels` and `Compiled.Names`, `.Address`,
`.OrdinaryAlways`, `.Labels` at their defaults, because `detect` and `psadmin/protect.go` still read them. G
deletes them.

### M1. Migration (commit: `pseudonymization: the kinds of contract version 2, language and country of a tenant`)

1. Tests first: T-2765, in the form of `migrations/upgrade_0043_db_test.go`.
2. `0056_recognition_kinds.sql`, the text of §5.9. Before writing the two lists, read the checks as built in
   `0041` (`:88-89`) and `0042` (`:30-31`) and keep every value they have.
3. If `test/probe/sql` holds a file numbered 0056, renumber it and whatever `make next-binary` reads to find it.
4. `make migrations-sum`. The lint of migrations passes with the header as written; if it objects to the header
   itself, stop and report.

### M2. Policy (commit: `policy: kinds are required and named as the recognizer names them`)

1. Tests first: T-2753, T-2754, T-2755.
2. `policy`: the kinds are strings checked against `token.Kinds()` less `name`, `iban`, `text`, `other`, plus
   `person`; `AllKinds` goes. `Normalize` refuses a missing list. `validate.go`: `address` needs nothing; a custom
   label that `token.Reserved` knows is refused (it is, today: confirm with the seventy new words).
3. ```go
   // Installation is what is known of the recognizer when a policy is checked.
   type Installation struct {
   	Configured, Held bool
   	Kinds            map[string]bool // the kinds of the catalogue held; true for a national one
   }
   func Usable(p *Compiled, in Installation, country string) (reason string)
   var Renamed = map[string]string{"name": "person", "iban": "bank_account"}
   ```
   `Usable` does not import `recognizer`: G builds an `Installation` from the catalogue. `Compiled` keeps the
   kinds as written, old names included, so that `Usable` can refuse them. `Baseline()` has no kinds.
   `Weaker` as §5.4.
4. `queries/sql/policy.sql`, `settings.sql`: no statement names `ordinary_words` or `labels`; `GetSettings`,
   `LockSettings` and `AppliedPolicy` return `language` and `country`; `UpdateSettings` writes them
   (`sqlc.narg`). `psstore`: `Applied` gets `Language`, `Country`.

### M3. API, documents, command (commit: `admin API: kinds, language and country`)

1. Tests first: T-2766, T-2767, T-2768, and the part of T-2769 that does not need the switch (`language`,
   `country` accepted and validated).
2. `api/openapi/admin.v1.yaml` as §5.10, **but** the member `detect` and the schema `PseudonymizationDetect`,
   which G removes with the code that reads them. `make generate`.
3. `psadmin/policies.go`: the refusals of §5.4 when written, from `policy.Usable` and the catalogue the server is
   given (an interface `Catalogue() (recognizer.Catalogue, bool)`; until G wires the new client the server is
   built with none, which reads as "no recognizer configured", and the tests give it a fake). `usable` and
   `unusable_reason` when read.
4. `psadmin/settings.go`: the two members; `psadmin/kinds.go`: the operation.
5. `psdeclare`: `kinds` required; the two removed keys refused; language and country as §5.10 says.
6. `cmd/pandokos/client.go`: `pseudonymization kinds`, in the form of the commands beside it.
7. `docs/reference/admin-api.md` and the permissions page are generated where they are; nothing else of `docs/`.

---

## Part H — Headers of a model call

Files: `internal/modules/llmgateway/gateway/{protect,ports}.go`, their tests. Verification:
`go test ./internal/modules/llmgateway/...`.

1. Tests first: the gateway half of T-2770, with the fake port of the package.
2. `headerLanguage = "X-Pandokos-Language"`, `headerCountry = "X-Pandokos-Country"`; `ProtectedCall` gets
   `Language`, `Country`, joined as `Scope` is (`protect.go:62`); both are deleted from the request where the two
   others are (`:62-63`), and so also when no policy applies: confirm where that path leaves the function.
3. The values are not checked here: the port refuses them (`invalid_request`, which `refusalCode` already lets
   through, `:131-138`), and names the header as the member.

Commit: `gateway: language and country of a call, by header`.

---

## Part F — One fake recognizer for the tests

Files: `test/personal/recognizer.go` and a test of it. Verification: `go test ./test/personal/`.

1. The fake speaks contract version 2 over HTTP, and is written from the page of the contract: `/v2/info` with a
   catalogue a test can change (kinds, languages, countries, digest), `/v2/analyze` that validates the request as
   the contract says and answers with what the test registered.
2. ```go
   func (r *Recognizer) Value(kind, text string)                  // every occurrence is a finding of the kind, when it is asked
   func (r *Recognizer) Canonical(kind, text, canonical string)
   func (r *Recognizer) Person(text string, parts ...Part)        // Part{Text, Role}
   func (r *Recognizer) NotAName(word string)                     // the verdict on a candidate; every other is name
   func (r *Recognizer) Catalogue(c Catalogue)
   func (r *Recognizer) Down(bool)                                // answer 503 not_ready
   func (r *Recognizer) Asked() []Asked                           // kinds, language, country, number of texts and candidates: never a text
   ```
   `Person(text)` and `Address(text)` of today keep working.
3. It finds nothing it was not told (rule 4). Findings that overlap are resolved longest first, so that the
   answer is one the contract allows.
4. Its own test sends it the requests of T-2727 that need no model and checks the answers against the page.

Commit: `tests: the fake recognizer speaks contract version 2`.

---

## Part G — The switch

Needs R, T, C, M, H, F merged. Verification of the whole part:
`go build ./... && go vet ./...`, `go test ./internal/modules/pseudonymization/... ./cmd/... ./internal/config/... ./internal/telemetry/...`,
`go test ./test/repo/`, `make generate-check`.

### G1. The interface, and the tests (commits: `pseudonymization: tests of the switch`, failing)

1. `detect.Analyzer` (`pipeline.go:62`) becomes
   `Ask(ctx context.Context, q recognizer.Question) (recognizer.Answer, error)`; `detect.Spans` becomes the
   answers by text. Nothing else changes in this commit but what makes it build.
2. Tests T-2750 to T-2752 (G2), T-2757 to T-2764 (G3, G4), with `psgateway/pure_fakes_test.go` speaking the new
   interface. The tests of v0.7 for the deleted behaviour (second sign, checked patterns, roles from the lists,
   titles, the three readings of a text with backslashes **by the recognizer**) are listed in the report and
   deleted in the commits that delete the behaviour.

   The three readings (`pipeline.go:79-121`, ADR 0104 D-30) are kept: a text is asked as written and decoded, and
   what either reading finds is replaced. Only their tie to `rules` goes.

### G2. The wrapper (commit: `gateway: the memory and the cuts hold questions`) — side by side with G3

Files: `psgateway/{recognize,cut,memory}.go`. §5.2, and only that: the constants, the turns and the stop before a
batch that cannot end stay as they are. The memory: key and sealing as §5.2; `memory.use` takes the digest of the
recognizer. A question's candidates are cut with its text: a candidate goes to every part that holds it whole.

### G3. Findings, names, verdicts (commits: `detect: findings of the recognizer`, `scope: parts, roles and labels from the recognizer`) — side by side with G2

Files: `detect/`, `scope/`, `canon/`.

1. `canon`: the kinds of §5.5 as constants (`Place`, `BankAccount`, … ); `Key` of a new kind is the text without
   regard to capitals and runs of white space, and of `bank_account` what it is for `iban`; `Words` loses the
   particle list (§5.6); the import of `names` goes.
2. `detect`: `Recognize` asks one question for each group of language and country; `Find` merges in the order of
   §5.5; `checked`, `signed`, `secondSign`, the stages `pattern` and `ordinary_left`, and `allowKeys` go; the
   candidates of a text are the known name words `known.go:158` finds.
3. `scope`: `Found.Canonical`; `Found` carries the role of a name word; `State.Lists`, `role`, `title`,
   `AfterTitle` go; `Options.Labels` is the language of the call; `kindOrder` (`scope.go:293`) gets the new kinds
   after `vat`, in the order of the table of §5.7; `similarTo` links no new word (§5.6) and its stored links are
   read as before; `declaredName` as §5.6.
4. The second question of §5.6 is in `detect`, once, with `Kinds` empty.
5. `psstore` (files of this part after M): `Options.Lists` and `lists` go (`store.go:65`, `:76`, `read.go:139`);
   the role of a stored word is read and written without the package `role` (`read.go:218-228`, `export.go:104`);
   the kinds of §5.5 pass through `rowToken` unchanged (`values.go:31-56`): the kind of a row is bound into its
   sealed value and its index, which is why no stored row is renamed.

### G4. Calls (commits: `gateway: language, country and a policy that can be used`, `gateway: what cannot be replaced`, `direct API: known values without a policy`)

Files: `psgateway/{gateway,protect,marked}.go`, `psadmin/protect.go`, the root package, the OpenAPI document
(`detect` alone).

1. `psgateway.Call` gets `Language`, `Country`; they are checked (§5.3) where the scope name is
   (`gateway.go:128`). The policy's `Usable` runs in `Begin` before `protect`, and its reason is the `Reason` of
   the refusal.
2. `marked.go`: the grammar of §5.3; a segment carries its pair. T-2757.
3. `protect.go`: groups by pair; `Recognize` is asked whenever the policy has a kind or a text has a candidate
   (`:90-97` asked only for names and addresses); `identifiers()` (`:410-433`) is deleted and nothing takes its
   place; kept parts and metadata values join the texts of the question, and a finding with `Canonical` there
   refuses the call (§5.8); `firstValue` keeps its meaning with what is left of the stages. This is its own commit,
   so that M-5 can be decided the other way in one place.
   *Corrected on 2027-01-01, while building: M-5 is withdrawn, and the names of participants join the kept parts
   (`sprint.md` §5.8).*
4. `psadmin/protect.go`: `language`, `country`; `detect` removed from the document and the code; no policy is
   `Baseline()`; the statuses of §5.4; the counts (`:214`) in the order of the kinds of the vault.
5. T-2769, T-2770 pass with the fake of part F.

### G5. Configuration, start, telemetry, deletion (commits: `config: the pin is on the recognizer`, `pseudonymization: nothing finds data in the binary`)

1. `internal/config/pseudonymization.go`: `digest` for `model_digest` (`:42`, `:126`, `:152`, `:223`);
   `internal/config/removed.go` refuses the old key and names the new one.
2. `cmd/pandokos/serve_pseudonymization.go`: the new client; the probe calls `Info` and logs the three lines of
   §5.1; `psadmin` and `psgateway` are given `Catalogue`.
3. `internal/telemetry`: outcomes and stages of §5.10; `docs/reference/metrics.md` and `logs.md` are D's.
4. Delete `names/`, `pattern/`, `rules/`, `role/`, the client of version 1 and its tests, `detect/testdata` and
   `rules/testdata`, and what only they used in `experiments/` if it no longer builds. Delete the Go members that
   M left (`OrdinaryWords`, `Labels`, `Names`, `Address`, `OrdinaryAlways`, `NeedsRecognizer`). `go mod tidy`.
5. T-R277 in `test/repo/kept_out_test.go`, written before the deletion and seen to fail on each of its clauses.
   T-R279.

---

## Part X — The tests that planted values for the Go patterns

Needs G. Four lanes by directory; a lane changes only its directories. In every one the work is the same: where a
test expects a value to be found, it tells the fake what to find (`Value`, `Canonical`, `Person`), writes its
policy with `kinds` and the new names, and expects the labels of §5.7. A test that asserted what only the deleted
code did is deleted, and listed. **No assertion on what reaches a provider, a log or a record is weakened.**

| Lane | Directories | Verification |
|---|---|---|
| X1 | `test/pseudonymization/` | `go test ./test/pseudonymization/` with `make db-up` |
| X2 | `test/personal/` but the fake, `test/replicas/`, `test/topology/`, `test/compose/` | `go test ./test/personal/`; the Compose and replicas targets of the Makefile |
| X3 | `test/sdk/`, `test/apitest/`, `test/load/`, `test/failures/`, `test/live/`, `test/isolation/`, `test/vaultseed/`, the SDKs if a fixture names a removed member | `make test-sdk test-failures load-smoke` |
| X4 | `test/upgrade/`, and the new tests against the images: T-2773, T-2774, T-2775, T-2776 | `make previous-binary test-upgrade`, `make test-recognizer` |

X4, `test/upgrade/vault_test.go:31-46`: the policy the binary of v0.7 writes (`kinds: [email]`,
`ordinary_words: always`) is valid for v0.7 and stays stored. After the upgrade the test asserts what is true now:
the stored tokens are restored and the known people are found; a call under that policy with no recognizer is
refused with `recognizer_not_configured`; the policy written again with `kinds: []` works for known values. The
translation of policies is 17.4.

T-2775 has no floor: it writes its figures in the report of the measures (`local/recognizer`), beside those of
17.1, with the sets of sprint.md §11 generated at run time from the same kinds of values.

---

## Part D — Documents

Files: `docs/` but the page of the contract, `README.md`, `test/repo/removal_test.go`. Started on the design,
finished when G is merged; every sentence is checked against the code as built.

1. `docs/requirements/README.md`: PSN-02, PSN-03, PSN-11 and PSN-12 with the texts of §3, each marked "amended on"
   with the date of the commit; the paragraph of history at the end of the file. The texts are M-4.
2. ADR 0115, "What the module does alone, and who decides on a known word" (the epic's row): what Pandokos
   replaces by itself; verdicts without exception; the check of a policy when written and when used; labels by
   language; identifiers asked apart; what stays of v0.7 in the vault. It amends 0103 and 0104 (D-8, D-16, D-18,
   D-23, D-26, S-6 for the six checked kinds), each of which gets its line of history. 17.3 adds to it.
3. ADR 0114: points 5 and 6 lose "(17.2)" and say what was built; ADR 0102 gets a line of history that the engine
   and the contract are those of 0113.
4. `docs/operations/recognizer.md` and `pseudonymization.md`: the table "without a recognizer / with one" (every
   kind needs it now), 1,000 MB, the variables, `digest`, the catalogue, language and country, the refusals of
   §5.4 and §5.8 with what to do, how to check a set of tools, the time of long texts. `docs/operations/upgrade.md`,
   section "Removed in v1.0.0": `ordinary_words`, `labels`, `detect`, `model_digest`, the missing `kinds`.
5. `docs/reference/`: `failure-behaviour.md`, `metrics.md`, `logs.md`, `data-flows.md`, `notices.md` (the lists
   and the patterns left the binary; the notices of the image are those of `recognizer/NOTICE`), and
   `docs/architecture/security-model.md` where it names `/v1/analyze` or the model digest.
6. `test/repo/removal_test.go`: `ordinary_words` and `model_digest` join `removedNames`, with
   `internal/config/removed.go` among the kept refusals for the second. `detect` and `labels` are common words and
   are not added.
7. `docs/releases/v1.0.0.md`: what changed for who uses v0.7, from the table of step 7, as far as this sprint
   built it.

Commits: one for the requirements, one for the records of decision, one for the guides and references.

---

## Part Z — Verification and close

1. Everything, once: `make check`, `make image recognizer-image recognizer-texts test-recognizer test-compose`,
   `make test-upgrade`, `make chart-lint`, the canaries. Every failure is fixed where it belongs, by the rules.
2. `git grep -n -i 'recognizer2\|/v1/analyze\|model_digest\|ordinary_words' -- . ':!planning' ':!docs/history' ':!docs/adr' ':!docs/releases' ':!*/migrations/sql/*'`
   shows only the kept refusals and the section "Removed in v1.0.0".
3. The count: `git diff --shortstat <start of the sprint>..HEAD`, and by path for the rows of §4.
4. sprint.md gets its section 12, "As built": the count, the figures of T-2775 and T-2776 with the machine they
   were taken on, deviations, what is open, what was not run (the release workflow; `arm64` beyond its build),
   and the definition of done, line by line. `status` in its front matter and the board follow the rules of
   `planning/`.

Commit: `sprint 17.2: as built`.
