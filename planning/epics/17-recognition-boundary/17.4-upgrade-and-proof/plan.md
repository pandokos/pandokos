# Sprint 17.4 — Implementation plan

- Design: [sprint.md](sprint.md). "§n", "D-n", "M-n" and test IDs refer to it. Where this file and sprint.md
  disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/recognition-s4`. Part A starts now. Everything else starts after 17.3 is merged **with its part
  R**, the branch is realigned on that `main`, and part 0 has passed. Each part is run by an agent that reads
  sprint.md, this file and the rules below, and nothing of an earlier conversation.
- **Nothing here tags.** No part creates, signs or pushes a tag, creates or edits a release, or runs the release
  workflow. The orchestrator opens the pull request; the tag is the maintainer's (§5.7).

```
now:    A
then:   0 ──► M ──► P ──► F ──► R ──► D ──► Z
                          (R finds: fix, with its test, and R reads again)
```

One lane at a time: the sprint is small, and M owns almost every file of code. Q (the questions of the review) can
be prepared beside M; it commits nothing.

## Rules for the implementer

The eleven rules of the [plan of 17.2](../17.2-pandokos-uses-it/plan.md#rules-for-the-implementer) and rules 12 to
15 of the [plan of 17.3](../17.3-pandokos-alone/plan.md#rules-for-the-implementer) hold here. Four more:

16. **The upgrade never converts and never deletes.** Migration 0057 writes no row but counters, which it moves on
    (noted 2027-01-01, after the review: no number of 0.x is issued again), and no code of
    1.0 reads a row, a kind or a token in a form of 0.x. A part that needs either stops.
17. **A figure has a run behind it.** No number is written in a document unless a command of this sprint printed
    it, with the digest the image answered, the commit, the machine and the date. A cell with no run says "not
    measured", or "not measured on the reference server" with who runs it.
18. **Measured and generated texts are never committed**, nor a dump, nor a report. They live under `local/` or
    outside the repository.
19. **No tag, no release, no paid run.** No `git tag`, no `gh release`, no push of a tag, no `make live`, no call to
    a real provider.

## Environment

As the plans of 17.2 and 17.3: the test database before a test that needs PostgreSQL; `make generate` after a
change of the OpenAPI document or of a query, and `make generate-check` before closing; `make migrations-sum`
after a migration; slow commands in the background, one at a time; only the containers you started are stopped;
test output filtered. `make previous-binary` builds the pinned v0.7 into `local/previous`.

---

## Part A — The early lanes go

The first design started four lanes on this branch. All of it is removed, in **one commit**, before the branch is
realigned (so that the realignment meets nothing of them). Nothing is rewritten in the history.

Commits whose work goes (all after `ec8c6389`, the first design): `8364183c`, `9ce58ef6` (pages); `5c4d95c0`,
`23a79367`, `912e7057`, `6da9cf1d` (`psupgrade`); `cef9c609`, `f68b84de`, `74d0f0db` (the command); `ebf459da` (the
seed); and the three merges `e3b92b34`, `4dc3af23`, `866bec5a`.

Deleted (`git rm`):

- `cmd/pandokos/upgradecheck.go`
- `cmd/pandokos/upgradecheck_db_test.go`
- `cmd/pandokos/upgradecheck_upgrade_test.go`
- `internal/modules/pseudonymization/psupgrade/psupgrade.go`
- `internal/modules/pseudonymization/psupgrade/psupgrade_test.go`
- `internal/modules/pseudonymization/queries/sql/upgradecheck.sql`
- `internal/modules/pseudonymization/queries/upgradecheck.sql.go`
- `test/upgrade/seedv07_test.go`

Put back as they were at `ec8c6389` (`git checkout ec8c6389 -- <path>`): the pages are written once, in part D, from
the merged code.

- `docs/operations/upgrade.md`
- `docs/releases/v1.0.0.md`
- `docs/reference/stability.md`
- `docs/adr/0112-what-1-0-keeps-stable.md`
- `docs/adr/0114-kinds-their-levels-language-and-country.md`
- `docs/architecture/ownership.yaml` (the line of `psupgrade`)

Then `git diff --stat ec8c6389 HEAD` shows `sprint.md` and `plan.md` alone. `go build ./... && go vet ./...` and
`go test ./cmd/pandokos/ ./test/repo/` pass. Commit: `sprint 17.4: the lanes of the first design are removed`, with
the list of the deleted tests in the message (2,112 lines go).

Outside the repository, the files of the prepared review (the orchestrator's notes name the folder) are kept but
`questions-upgrade.md`, which is written again from §5.4, question 6.

## Part 0 — Facts, before anything is built on them (no commit)

1. `main` holds the merge of 17.3 and its part R; the branch is on it. `go build ./...` and
   `go test ./internal/modules/pseudonymization/... ./test/repo/` pass.
2. Part R is whole: `git grep -n -E "KindIBAN|writtenByV07|plainKeyed|policy\.Renamed|insertV07"` finds nothing. If
   it finds something, stop: this sprint does not remove code of 17.3.
3. Every `file:line` of sprint.md §4, §5.1 and §5.2, found again in the merged code: a table of old place and new.
4. The last migration is 0056 and it is as §5.1 reads it (the two checks, the grant of `:13`).
5. Every place that names `ordinary_words` or `labels` of a policy: the three of §5.2, or the list that is true.
6. The import of a move refuses a bundle whose ledger differs (§5.2): the place in the code, and its test.
7. On the binary of v0.7, by hand, on a tenant with a policy, a bound account, a person and a protected text: the
   commands of §5.5, step 4, with their exact flags; that `erase` with `all` leaves no entry, also of a retired
   scope of the group; that the default policy is deleted once nothing is bound; what is possible for a tenant
   whose deletion is in its grace period. What cannot be done is reported before part M.
8. Every test that migrates a database holding a pseudonymization policy or value past 56
   (`test/failures/world.go`, `upgrade_0043_db_test.go`, `test/upgrade/`): the list, and what each needs.

## Part M — The migration, and what the columns touch

Tests first, one commit, seen to fail: T-2822, T-2823, T-2825, and the half of T-R285 on the kinds.

1. `migrations/sql/0057_no_data_of_0x.sql`, as §5.1 to the letter. `make migrations-sum`. The probe of
   `test/probe/sql/` takes the next number; the places that count the migrations or list their names follow
   (`test/e2e/e2e_test.go:894-907`, `test/pseudonymization/schema_db_test.go:84`).
2. `lifecycle.go`, `psstore/movecheck.go`: the two columns leave the `COPY` and `PolicyColumns`. `make generate`.
3. `api/openapi/admin.v1.yaml`: `kinds` of `PseudonymizationPolicy` is an array of `PseudonymizationPolicyKind`,
   and its sentence on release 1.0 goes. `make generate`.
4. The three tests of §4 that store `name` by SQL: the refusal of a stored policy that cannot be applied is kept
   with a kind the catalogue of the fake recognizer does not list; `policy_schema_db_test.go:182` lists kinds of
   1.0. Each change of a test is named in the commit message with its reason (the schema refuses the row).
5. `test/repo/kinds_test.go`: reads the two checks from 0057, with no exception.
6. On the database: `SELECT version FROM pandokos.schema_migration ORDER BY 1 DESC LIMIT 1` is 57, and
   `\d pandokos.pseudonymization_policy` has neither column.

Commit: `pseudonymization: the upgrade stops on data of 0.x, and the schema loses what only 0.x used`.

## Part P — The stop on a vault of v0.7

In `test/upgrade/vault_test.go`, T-2824, tests first. 17.3 left there the part of `TestUpgradeToTheVault` on the
name of the built-in role; it stays. The new test makes its vault with the binary of v0.7 as the old test did
(`:70-127` before part R), and follows the six steps of §5.5 to the letter: if a step of the page cannot be done as
written, the page is wrong and part D is told. The procedure of the suite (`test/upgrade/upgrade.go`) gains nothing:
the test calls `migrate` and `Restore` itself.

`make previous-binary && make test-upgrade`: all of it passes. Commit: `upgrade: a vault of v0.7 stops the upgrade,
and passes once removed`.

## Part F — The figures

On the commit P left, with the image built from it; the digest is read from `/v2/info` and written in every report.

| Step | Command | Where |
|---|---|---|
| F1 | `make recognizer-texts`, then `make recognizer-measure` (both lines) | CI, or here one at a time |
| F2 | the reports of T-2734, T-2775, T-2803 | the same run |
| F3 | `make recognizer-budget`, `make budget`, `make load X=protected-call`, T-2776, T-2804 | **not run here**: the maintainer, on the reference server (§5.7, step 2) |

F writes `local/figures/<commit>.md`: the tables, each with digest, commit, machine and date, and the cells F3
leaves open. It commits nothing.

## Part R — The review

1. The copy: `git archive` of the commit into a directory outside the repository, with the authors' conclusions
   deleted from it (ADRs, `planning/`, `docs/history/`, the review records, the tables of the security model).
   Three reviewers, each with one file of questions and the copy, and nothing else. None wrote or designed the code.
2. First pass, blind: findings as claim and proof, and for each question what was tried and what was **not**.
3. Second reader for each finding, with the whole tree: `confirmed`, `confirmed, other severity`, `stated limit`,
   `refuted`.
4. A confirmed finding above low: corrected on this branch with its test first, or left for the maintainer, named,
   with the conservative state in force meanwhile. The reviewer of that context reads the correction.
5. The record `docs/architecture/threat-model-review-2027-01.md`: limitation first, method, coverage by question,
   the findings, what is withheld and why (only what also holds in the released v0.7). A review that a tool stopped
   is recorded as not made, by question.

### What epic 10 proved (sprint.md §5.8)

| Step | What | Proof |
|---|---|---|
| R-E1 | Read again each row and finding of 10.2 on this module | The table in the record of the review |
| R-E2 | `make test-drill`, alone on the machine, tree clean | A new record of the drill, in force; links moved |
| R-E3 | One run of the load suite without protected calls, alone on the machine | The figures beside those of 10.1, in the sprint's "As built" |

## Part D — Documents, and the epic closed

1. Every row of §5.5, each sentence read against the code as merged. The section "Pseudonymization data of 0.x" is
   written from the commands part 0 ran and T-2824 runs. The figures of `local/figures/<commit>.md` into the
   release page, the recognizer's guide and the performance guide.
2. The rest of T-R285, and T-R286, written first, then made to pass. `TestStableNames` loses the removed names,
   each named in the release page.
3. The record of the review linked from the release page, the security model and `SECURITY.md`.
4. **The epic** (§5.6): `git mv planning/epics/17-recognition-boundary docs/history/epic-17-recognition-boundary`;
   its `README.md`; the design in `planning/proposals/` marked as built, with its departures; `planning/README.md`,
   the roadmap and every link.

## Part Z — Verification and close

1. `go build ./... && go vet ./... && go test ./...`; `make generate-check`; `make secrets`; `go test ./test/repo/`.
2. `make previous-binary && make test-upgrade`; `make test-recognizer`; both canaries.
3. The grep of §9 finds only what §9 allows.
4. `git tag --points-at HEAD` is empty.
5. Section 12 of sprint.md, as built: what each part built, the deviations, the lines added and deleted, the facts of
   part 0, what was run and what was not, the cells left to the maintainer.
6. The report to the orchestrator ends with the checklist of §5.7 as it stands: what is ready, what waits for the
   maintainer, and that no tag exists.
