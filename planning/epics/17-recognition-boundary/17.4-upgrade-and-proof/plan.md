# Sprint 17.4 — Implementation plan

- Design: [sprint.md](sprint.md). "§n", "D-n", "M-n", "T-n" and test IDs refer to it; "17.2 §n" and "17.3 §n" are
  the designs of those sprints. Where this file and sprint.md disagree, sprint.md wins and the disagreement is
  reported.
- Branch: `sprint/recognition-s4`. **Four lanes start now**, on the code as it is (S, C1, Q, D1). Everything else
  starts after 17.3 is merged, the branch is realigned on that `main`, and part 0 has passed. Each part is run by
  an agent that reads sprint.md, this file and the rules below, and nothing of an earlier conversation.
- **Nothing here tags.** No part creates, signs or pushes a tag, creates or edits a release, or runs the release
  workflow. The orchestrator opens the pull request; the tag is the maintainer's (§5.10).

```
now:    S ║ C1 ║ Q ║ D1
then:   0 ──► P1 (tests, failing) ║ M ║ V ║ C2 ──► P2 ──► F ──► R ──► D2 ──► Z
                                                          (R finds: fix, with its test, and R reads again)
```

## What can run side by side, and why

A lane owns its files: no other lane opens them for writing. A lane that must touch a file of another stops and
reports. Paths are under `internal/modules/pseudonymization/` unless they begin with another directory. The four
early lanes add **new files only**, or edit files that 17.2 and 17.3 leave to this sprint, so they do not meet the
work of those sprints.

| Lane | Owns | Needs | Starts |
|---|---|---|---|
| S | `test/upgrade/seedv07_test.go`, `test/upgrade/standin_v1_test.go` (new) | the binary of v0.7 (`make previous-binary`) | **now** |
| C1 | `psupgrade/` (new package: the items, the lines, the exit code), `queries/sql/upgradecheck.sql`, `cmd/pandokos/upgradecheck.go` and its tests (new) | the binary of v0.7, for the database | **now** |
| Q | the method and the limitation of `docs/architecture/threat-model-review-2027-01.md`; the questions and the list of removed paths, in `local/review/`, not committed | sprint.md §5.8 | **now** |
| D1 | `docs/releases/v1.0.0.md`, `docs/operations/upgrade.md`, `docs/reference/stability.md`, ADR 0112, ADR 0114 | sprint.md §5.1, §5.9 | **now** |
| M | `migrations/sql/0057_upgrade_from_v07.sql`, the checksum file, `policy/weaker.go`, the kinds of a policy in `api/openapi/admin.v1.yaml` and the generated code, `test/probe/sql/`, `test/repo/` (T-R281) | part 0 | after 0 |
| V | the function of `psstore` that reads a row of v0.7; `scope/restore.go`; the labels a scope holds, in `scope/scope.go`; where a call asks `policy.Usable`, in `psgateway/` and `psadmin/protect.go`; `test/repo/` (T-R282) | part 0 | after 0 |
| C2 | the files of C1; the dispatch in `cmd/pandokos/upgrade.go` | part 0 | after 0 |
| P | `test/upgrade/` but the files of S (the step of the procedure, T-2813 to T-2819); `test/recognizer/` (T-2820, T-2821) | P1: part 0 and S. P2: M, V, C2 | after 0 |
| F | nothing committed: reports in `local/figures/` | P2, the image of the commit | after P2 |
| R | the findings of the record | the commit after F | after F |
| D2 | the rest of `docs/`, `README.md`, the requirements, ADR 0115, the security model, `docs/history/epic-17-recognition-boundary/`, `planning/` | everything | last |

M and V both add a test to `test/repo/`: each in a file of its own. **A commit builds; the branch is green at Z.**
After every commit `go build ./... && go vet ./...` pass and the tests of the packages the part owns pass. The
tests of P1 fail until P2; nothing is skipped or weakened for it.

## Rules for the implementer

The eleven rules of the [plan of 17.2](../17.2-pandokos-uses-it/plan.md#rules-for-the-implementer) and rules 12 to
15 of the [plan of 17.3](../17.3-pandokos-alone/plan.md#rules-for-the-implementer) hold here as they are written.
Six more:

16. **The upgrade never refuses and never guesses.** No statement of migration 0057 depends on what a tenant
    stored; the command exits 1 rather than assume a catalogue. A part that needs either stops.
17. **Nothing of the vault is rewritten** (17.3 rule 14, here too): no statement of this sprint updates `kind`,
    `label`, `lookup` or `sealed` of an entry. T-2816 compares the bytes.
18. **A figure has a run behind it.** No number is written in a document unless a command of this sprint printed
    it, with the digest the image answered, the commit, the machine and the date. A figure from a design, from
    17.1's section on what was verified, or from memory is not copied. A cell with no run says "not measured", or
    "not measured on the reference server" with who runs it.
19. **Measured and generated texts are never committed**, nor a dump, nor a report. They live under `local/` or
    outside the repository. The seed of v0.7 is code that makes values at run time.
20. **No tag, no release, no paid run.** No `git tag`, no `gh release`, no push of a tag, no `make live`, no call to
    a real provider.
21. **The vault of the proof is v0.7's.** No row of the seed is written by SQL or by the current binary; if v0.7
    cannot be made to write a shape the design lists, the part reports it and the shape is named as not proved.

## Environment

As the plans of 17.2 and 17.3: `make db-up` before a test that needs PostgreSQL; `make generate` after a change of
the OpenAPI document and `make generate-check` before closing; `make migrations-sum` after a migration; slow
commands in the background, one at a time; only the containers you started are stopped; test output filtered. The
machine is shared: the images are built once by the orchestrator (`make image`, `make recognizer-image`), the
measures of part F run in CI or one at a time, and nothing of `make load` or `make budget` runs on it (§5.7).
`make previous-binary` fetches the pinned commit and builds it into `local/previous` (`Makefile:103-110`).

---

## The lanes that start now

### S — The vault of v0.7

The seed of §5.6, on the binary of v0.7 alone. It passes today and stays as the control.

1. `test/upgrade/standin_v1_test.go`: a recognizer of contract version 1 that answers the spans a test gave it, and
   nothing by rule. If `test/personal/recognizer.go` still speaks version 1 at this commit, use it and write
   nothing; part 0 says whether 17.2 kept it.
2. `test/upgrade/seedv07_test.go`: `seedV07(t, w) *seedV07Result`, on a world started with the binary of v0.7
   (`newWorldOf`, `world_test.go:115`; `instance.Previous`, `test/instance/instance.go:88-90`). It makes everything
   the list of §5.6 names, through the commands and the administration API of v0.7 (`vault_test.go:21-60` is the
   model), and keeps in memory: every pair of scope, token and value that v0.7 answered; every text with its
   protected form; the policies with their members; which shapes v0.7 refused to write.
3. `TestSeedV07OnV07`: on v0.7 itself, every pair restores, every text protects to the same form twice, and the
   counts of rows by kind are those the seed expects. **This is the test seen to pass before anything of 1.0
   touches the database.**

Values: invented, made at run time (`personal` has the generators). No file of the seed holds a personal value, a
dump or a protected text. Verification: `make previous-binary && make db-up`, then
`go test -tags upgrade -count=1 -run 'TestSeedV07' ./test/upgrade/`.

### C1 — The command, as far as it does not need 17.2

**First, with no commit: the facts §11 could not verify**, on a database the binary of v0.7 made
(`topology.NewMigratedBy`, `personal_canary_test.go:72-73`):

- what `store.Open` and `Check` refuse on schema 44 (`internal/kernel/store/check.go:26-31`), and the narrowest way
  to open with the administration's user without it;
- that `Platform` and `WithTenant` (`internal/kernel/store/tx.go:170`, `:103`) work there, and a `READ ONLY`
  transaction can be asked of them;
- that the vault of this binary starts on that database and opens the sealed content of a policy v0.7 wrote (as
  `cmd/pandokos/kek.go` starts it);
- that sqlc accepts `pg_catalog.to_jsonb(p) ->> 'ordinary_words'`; if not, the three statements go through the
  transaction directly, in one file, and the report says so.

If the vault does not start there: the reason `unread` is what policies with content get (§5.3), and the
orchestrator is told before C2.

Then, tests first:

1. `psupgrade/`: pure, no database. Input: the schema version; whether a recognizer is configured; a catalogue or
   none; for each policy its tenant, name, kinds, the two old members or null, its labels or "unread"; for each
   tenant the labels its values are stored under, with counts; a function from a word to the kind it names.
   Output: the items, the notes, the text, the JSON, the exit code. The catalogue and the word function are
   **parameters**: C2 gives it those of 17.2. T-2808.
2. `queries/sql/upgradecheck.sql`: the policies of a tenant (with the two members through `to_jsonb`), the labels
   of stored values with the number of scopes and values (`kind = 'other'`, grouped by label), whether a settings
   row has a language. Only columns that exist from schema 44 to 57.
3. `cmd/pandokos/upgradecheck.go`: configuration loaded as `config check` loads it, the database, tenant by tenant
   (`cmd/pandokos/upgrade.go:151-189` is the model, with tenants that a pin does not serve skipped the same way),
   read only, no audit row. The schema half of T-2812, and its canary, with `instance.Canaries`.

Verification: `go test ./internal/modules/pseudonymization/psupgrade/ ./cmd/pandokos/ -run 'UpgradeCheck'`, with
`make db-up` and `make previous-binary`.

### Q — The review, prepared

1. `local/review/removed.txt`: the paths taken out of the reviewer's copy (§5.8; the list of 10.2 §4.1, with
   `planning/` and the three sprint designs). `local/review/scope.md`: the three sections of the security model a
   reviewer gets. `local/review/questions-{module,recognizer,upgrade}.md`: the seven questions of §5.8, each with
   the attacker, the entry points and the places to read first, and **no conclusion of the authors**: a question
   says where to look, never what was decided there.
2. The record `docs/architecture/threat-model-review-2027-01.md`, with its limitation (the fixed phrase of 10.2
   §10), its method and an empty table of coverage by question. No finding is written before part R.

Nothing of `local/review/` is committed.

### D1 — The pages that are ours alone

In the four files of the lane, the text that does not wait for code: the row of the recognizer and the exit codes
in the stability page; the dated lines of ADR 0112 and ADR 0114; in the upgrade guide, line A0, the rows of phase
C for policy files and labels, E3 with schema 57, the rows of phase F; in the release page, "Read this first", the
section "Recognition" with the table of §5.1 in the reader's words, "Database", the short steps, the maintainer's
actions of §5.10. **Every figure is a cell that says "not measured"** until part F fills it. Sentences that
describe behaviour of 17.2 or 17.3 are written from their designs and marked in the report of the lane: D2 reads
each against the code.

Verification: `go test ./test/repo/` (the tests of the release and of the links).

---

## Part 0 — Facts, before anything is built on them (no commit)

1. `git log --oneline -1 origin/main` holds the merge of 17.3, and the branch is on it. `go build ./...`,
   `go test ./internal/modules/pseudonymization/... ./test/repo/` pass. The four early lanes are rebased and still
   pass.
2. **The fourteen claims of §12**, one by one, each with the `file:line` that proves or disproves it, and what the
   third column then asks. Claims 1, 3, 5 and 9 not being so stop the sprint until the orchestrator decides.
3. Every `file:line` of sprint.md §4 and §5, found again in the merged code: a table of old place and new place.
4. The sections "as built" of 17.2 and 17.3, read whole: every deviation they declare is compared with §5 here.
5. Where a token is read to what it names, and whether the scope's own labels reach that place (§5.4, point 1);
   where a call asks `Usable`, and whether the scope is open at that moment (§5.4, point 2).
6. How two known values at one place are ordered after 17.3, and what `erase` of a value asks the state.
7. In the commit pinned in `test/upgrade/PREVIOUS`: the path of the measure of v0.7's six kinds, found with
   `git ls-tree` on the names alone. **The files are not opened** (rule 3); T-2821 reads them when it runs.
8. The report of C1's facts.

The report of part 0 goes to every later part.

---

## Part P1 — The proof, written first (commit: `upgrade: the proof on a vault of v0.7`, failing)

In `test/upgrade/`:

1. `Procedure` gains one step, `UpgradeCheck`, after `Check` and before `Prepare` (`upgrade.go:116-153`): the new
   binary, the configuration in force, the database at schema 44, the old process serving. It returns the exit
   code, the text and the JSON. `quietUpgrade` (`back_test.go:18`) calls it and accepts 0 or 3.
2. T-2813 to T-2819, on `seedV07`. Each assertion of §5.6 is one sub-test with its ID in the name. Two worlds: no
   recognizer in the configuration; the fake of 17.2 told what to find. T-2816 keeps `id`, `lookup`, `key_version`
   and `sealed` of every entry as the superuser reads them before `migrate`, and compares at the end.
3. T-2818 restores the dump into an empty database and starts the binary of v0.7 on it (`Restore`,
   `upgrade.go:231-248`).

In `test/recognizer/`: T-2820 and T-2821, with the tag `recognizer`. T-2821 reads v0.7's files with
`git show <commit>:<path>` at run time, into memory; it prints shares by class and no value.

Each test is run once and seen to fail for its reason (no step, no migration, a token that does not restore).

## Part M — The migration (side by side with V, C2)

Tests first (one commit): T-2809, T-2810, T-2811, T-R281. The rows "as v0.7 wrote them" of T-2810 are inserted by
the superuser into a database migrated to 56, with the members v0.7 had.

1. `0057_upgrade_from_v07.sql`, as §5.2 to the letter, with the order of the kinds copied from the code (part 0,
   claim 1). The `GRANT SELECT (language, country)` only if claim 2 was not so. `make migrations-sum`.
2. `test/probe/sql/`: the probe takes the next number.
3. `policy/weaker.go`: no reading of an old name. The API: `kinds` of a stored policy is the enum. `make generate`.
4. On the database: `docker exec` of `psql`, `SELECT version FROM pandokos.schema_migration ORDER BY 1 DESC LIMIT
   1` is 57, and `\d pandokos.pseudonymization_policy` has neither column.

Commit: `pseudonymization: the upgrade from v0.7 translates the policies and writes language and country`.

## Part V — The vault of v0.7 under the rules of 1.0 (side by side with M, C2)

Tests first (one commit): T-2805, T-2806, T-2807, T-R282. Rule 13 of 17.3 holds: each change is reported by name.

1. **A word and its series** (§5.4). The state of a scope knows the custom labels it holds values under. Reading a
   token asks it before the table of `token`. `policy.Usable`, or the place part 0 found, gets the kinds those
   labels block, and answers `label_reserved`. Commit: `scope: a word names one series in a scope`.
2. **Old phones** (§5.5). In the function that reads a row of v0.7, and only for `phone` in the first two forms:
   the keys `n`, `39n`, `0039n`. The comment says what v0.7 did and that nothing new reaches the lines. Commit:
   `vault: a phone of v0.7 is found with and without its prefix`.
3. **`iban`** (§5.5). In the same function: the row answers as `bank_account`, by the pair of `policy.Renamed`.
   Commit: `vault: an account of v0.7 is the bank account of 1.0`.

If the state of 17.3 cannot let one row answer for a second key (claim 9), stop.

## Part C2 — The command, joined

1. The catalogue read with the client of 17.2, once; `contract_mismatch` is exit 1 with the sentence of §5.3. The
   word function is `token`'s. The translation is `policy.Renamed`.
2. `cmd/pandokos/upgrade.go`: `check` beside `status` and `complete`, and the usage (`:23-24`, `:30`).
3. The rest of T-2812 (schemas 56 and 57, no key in the run).

Commit: `upgrade: the check to run before the upgrade`.

## Part P2 — The proof passes

M, V and C2 merged in that order. `make previous-binary && make test-upgrade`; then, with the images,
T-2820 and T-2821 of `make test-recognizer`. A test of P1 that fails is a defect of M, V or C2, or a wrong test:
never weakened, and a wrong one is corrected in its own commit with the reason. **If T-2815 fails for any pair,
nothing goes on until it is understood.** The report gives, from T-2821, the share by class: it is what M-2 is
decided on.

## Part F — The figures

On the commit P2 left, with the image built from it; the digest is read from `/v2/info` and written in every
report.

| Step | Command | Where |
|---|---|---|
| F1 | `make recognizer-texts`, then `make recognizer-measure` (both lines) | CI, or here one at a time |
| F2 | the reports of T-2775, T-2803, T-2821 | the same run |
| F3 | `make recognizer-budget`, `make budget`, `make load X=protected-call`, T-2776, T-2804 | **not run here**: the maintainer, on the reference server (§5.10, step 2) |

F writes `local/figures/<commit>.md`: the tables, each with digest, commit, machine and date, and a list of the
cells F3 leaves open. It checks the rows of the load experiment (§5.7) by reading `test/load/protected_test.go`,
and reports what they are. It commits nothing.

## Part R — The review

1. The copy: `git archive` of the commit into a directory outside the repository, the paths of
   `local/review/removed.txt` deleted from it. Three reviewers, each in a context of its own with one file of
   questions and the copy, and nothing else. None wrote or designed any of the code.
2. First pass, blind: findings as claim and proof (10.2 §5.1), and for each question what was tried and what was
   **not**. Question 1 first, in every context.
3. Second reader for each finding, with the whole tree (10.2 §5.3): `confirmed`, `confirmed, other severity`,
   `stated limit`, `refuted`.
4. A confirmed finding above low: corrected on this branch, by the lane that owns the file, with its test first;
   or left for the maintainer, named, with the conservative state in force meanwhile. The reviewer of that context
   reads the correction.
5. The record is completed: counts by severity, the findings described, what is withheld and why (only what also
   holds in the released v0.7), the coverage table. A review that a tool stopped is recorded as not made, by
   question.

## Part D2 — Documents, and the epic closed

1. Every row of §5.9 not done by D1, each sentence read against the code as merged. The figures of
   `local/figures/<commit>.md` into the release page, the recognizer's guide and the performance guide; the open
   cells say "not measured on the reference server", with the figure of this machine beside them named as such.
2. T-R283 and T-R284 written first, then made to pass. `TestStableNames` loses the removed names, each named in
   the page.
3. The record of the review linked from the page, the security model and `SECURITY.md`.
4. **The epic.** `git mv planning/epics/17-recognition-boundary docs/history/epic-17-recognition-boundary`; its
   `README.md` in the sections of epic 16's; in "Decisions of the maintainer", every delegated point of 17.2, 17.3
   and 17.4 with what was taken, what it costs and how to change it. The design in `planning/proposals/` gets its
   line "built by epic 17" and the three lists of departures. `planning/README.md`, the roadmap, and every link.

## Part Z — Verification and close

1. `go build ./... && go vet ./... && go test ./...`; `make generate-check`; `make secrets`; `go test ./test/repo/`.
2. `make previous-binary && make test-upgrade`; `make test-recognizer`; both canaries.
3. `git grep -n -E "ordinary_words|recognizer-contract-v2" -- docs README.md api deploy` finds only history and
   the release page's list of what was removed.
4. `git tag --points-at HEAD` is empty, and `git log --format=%D` of the branch names no tag this sprint made.
5. Section 13 of sprint.md, as built: what each part built, the deviations, the lines added and deleted, every claim
   of §12 with what it was, what was run and what was not, the cells left to the maintainer.
6. The report to the orchestrator ends with the checklist of §5.10 as it stands: what is ready, what waits for the
   maintainer, and that no tag exists.
