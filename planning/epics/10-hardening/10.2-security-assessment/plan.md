# Sprint 10.2 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the disagreement is
  reported.
- One branch, `sprint/hardening-s2`, and one pull request for what is public. What §6 withholds never enters them.
- Each part is done by one agent that reads its own part, "Rules for every part" and the epic's rules file, and
  nothing of an earlier conversation. What else it may read is said in the part: for the assessor it is little.
- `$PRIVATE` is the private directory of §6.4, outside the repository; the orchestrator gives its path. `$SCRATCH` is a
  directory of the part's own, outside the repository.

| Part | What | Agent | Needs | At the same time |
|---|---|---|---|---|
| P | Preparation: the assessed commit, the copies, the counts | one | | |
| Runs 1 to 6 | The six assessor runs, blind (§4.3) | one for each run; a fresh context for each area | P | three at a time: runs 2, 4 and 5, then 1, 3 and 6 |
| F | Fuzz targets (§8) | one | P | with the runs |
| B | Refutation: the second reader (§5.3) | one for each run's findings, not its assessor | the findings of a run, as they arrive | with the runs |
| R1 to R6 | The model against the code (§7.3, §7.4), by run | one for each run, not its assessor | the hand-in of that run | with B and C |
| C-nn | One correction for each confirmed finding, tests first (§5.4) | one for each finding | B's verdict | apart where they touch other packages |
| T | The repository tests of the record's form (§14) | one | | with C |
| D | The record and the documents (§7, §9, §10) | one | B, R, C, T | |
| V | Verification, and §18 of sprint.md | one that wrote none of the parts | all | |
| H | Hand-over of `$PRIVATE` to the maintainer | the orchestrator | V | |

## Rules for every part

1. The epic's rules file (commits, secrets scan, language, environment, honesty) binds every part.
2. **Silence about weaknesses.** Nothing that describes a weakness is written in the repository, a commit message, a
   test name, a comment or a hand-back that is kept in the repository, until part B has said that it is unreleased
   (§6.1). The detail goes to `$PRIVATE/findings/F-nn/` and to the orchestrator. This holds for a weakness seen by
   accident in any part.
3. **No name of a product or of a model** of any reviewer in any file of the repository. The words are "an automated
   reviewer that wrote none of the code".
4. A part changes the repository only where its row says. Part P, the runs, B and R change nothing in it.
5. Experiments run in `$SCRATCH`, on a copy. Only the packages of the part's area are run, filtered as the rules file
   says. A part stops only what it started.
6. A silence of the design about anything a caller, an operator or a log can observe is a question to the
   orchestrator, not a choice.
7. Report what was run and what was not, with the output of what fails. "Not tried" is an answer; "held" without what
   was tried is not.

## Part P — Preparation

1. Record the assessed commit (the head of the branch) in `$PRIVATE/index.md`.
2. `git archive HEAD` into `$PRIVATE/tree-full/`. A second copy, `$PRIVATE/tree-blind/`, without: `planning/`,
   `docs/history/`, `docs/adr/`, `docs/architecture/threat-model-review-*.md`, `docs/architecture/security-model.md`,
   `test/repo/threatmodel_test.go`. In it, a file `scope.md` with what §4.1 names of the model: "What is
   protected", the diagram and the numbered list of "Trust boundaries" without its table, and "What Pandokos does not
   protect against", copied as they are.
3. `git archive v0.7.0` into `$PRIVATE/tree-v0.7.0/`, for §6.1.
4. Count again what §4.2 counts and write the numbers and their commands in `$PRIVATE/index.md`: operations
   (`grep -c operationId: api/openapi/admin.v1.yaml`), fuzz targets (`grep -rh '^func Fuzz' --include=*_test.go .`),
   migrations, `create policy`, `create table`, functions and `security definer` in the SQL of the migrations, named
   queries, the takers of a transport of the egress guard, the jobs of the workflows. A number that differs from §4.2
   is reported and used.
5. The list of parsers against fuzz targets, with the command that 10.5 recorded for it.

Verify: the blind copy builds (`go build ./...`) and holds none of the removed paths.

## Runs 1 to 6 — The assessor runs

**The prompt of an area holds**, and nothing else of the project:

- the path of `tree-blind` and of its own `$SCRATCH`; the environment lines of the rules file;
- its row of §4.2 (attacker, entry points, questions) and its places of §4.4, copied into the prompt;
- the definition of a finding and of a suspicion (§5.1), the table of severity (§5.2), and rules 2, 5 and 7;
- the task: read the entry points; for each question write the ways you would break it, then try them; add questions
  of your own; a test that passes proves nothing about a path it does not take; write a proof for what breaks;
- the hand-in: `$PRIVATE/areas/A-nn.md` with the coverage table (each question: `held` and how it was tried, `broken`
  and the finding, `not tried` and why), and one directory `$PRIVATE/findings/<area>-<n>/` for each finding or
  suspicion with `claim.md`, `proof/` and its output.

**It must not be told**: that controls exist or which; any row, proof or verdict of the model; any earlier finding or
its number; what 10.5 closed; the names of the tests that the authors call proofs; the design of this sprint beyond
its own row; what another area found. The orchestrator answers a question of an assessor with facts about the
environment only.

| Run | Areas, in this order | Notes for the prompt |
|---|---|---|
| 1 | A1, A2, A16 | the identity providers are started only if the sandbox allows (`make idp-up`); else "not tried" |
| 2 | A4, A3 | for A3 the map of operations to permissions is read from the OpenAPI document and the generated router, operation by operation: the table has 313 rows to walk, not to sample. For A4 every table and every function with the owner's rights is listed first, then read |
| 3 | A5, A13, A14 | the double of the key service is `internal/kernel/vault/transittest`; a real one only if it starts. The two migrations that do not roll are read whole |
| 4 | A6, A10, A12 | the fake provider and the fake identity provider of `test/` are the outside parties; the assessor may change them in its copy to make them hostile |
| 5 | A7, A9, A8 | Valkey is up; the scripts of the counter store are read as code |
| 6 | A11, A15 | the image of the recognizer is built only if the sandbox allows; the Python unit tests run without it. For A15 the workflows are read with the question "what can a pull request from a fork do" |

A run ends when every question of its areas has an answer. An area that fills its context before that hands in what it
has and says which questions are open; the orchestrator starts a second context for the rest.

## Part F — Fuzz targets

Reads §8 and the full tree. Files: `internal/modules/pseudonymization/detect/fuzz_test.go`,
`internal/modules/pseudonymization/psgateway/fuzz_test.go` (new), `Makefile` (`fuzz`), the parser table of
`docs/architecture/security-model.md` (its rows only).

1. `detect.FuzzFind`, then `psgateway.FuzzRestoreInPieces`; seeds from the tables of the two packages and from the
   recorded streams of `test/wire`.
2. If small: `psgateway.FuzzCutAndJoin`, then `call.FuzzSchemeMembers`.
3. Each target runs 10 minutes here. **A failure is not fixed and not committed**: the input is minimised and goes to
   `$PRIVATE/findings/` as a finding for part B. The target is committed only when it passes, with the correction if
   there was one.

Verify: `go test ./test/repo -run 'TestNetworkParsersAreFuzzed'`; `make fuzz FUZZTIME=5s`.

## Part B — Refutation

One agent for the findings of each run; never the assessor of that run. It gets `tree-full`, `tree-v0.7.0`, and for
each finding `claim.md` and `proof/` — **not** the assessor's notes or coverage table.

For each finding, the five questions of §5.3, in order, and `refutation.md` with: the verdict; what was run and its
output; the severity by the table, with the row and the column; the class released or unreleased, and how it was
shown; for a stated limit, the sentence that states it and whether it is honest about the size. Then the orchestrator
gives the finding its number (from F-57, refuted claims excluded; *amended on 2026-12-27:* in the order of §7.2, which is random for the
withheld ones) and writes the index.

A suspicion gets the same reading once: `shown` (it becomes a finding), `excluded` (with what excluded it) or
`not shown`.

After a correction (part C), the same agent runs the original proof on the corrected tree and writes the result.

## Parts R1 to R6 — The model against the code

One agent for each run's areas, after that run's hand-in; not its assessor, and it wrote none of the code. It gets
`tree-full` and may read everything.

1. For each identifier of its areas (the orchestrator splits the 173 by the package a row names; a row of two areas
   goes to the first): does the code do what the control says; open the proof; write the status from the closed set
   with a note.
2. **Run the proof without the control** (D-12): for TB-12 to TB-19, TM-86 to TM-151 and the candidates of §7.3, remove
   or invert the control in `$SCRATCH` and run the named test. Then the older rows, as time allows. Write for each row
   `run without the control`, `read` or `not runnable here`. A proof that still passes is a finding for part B.
3. The candidates TM-152 to TM-158 of its areas: the row's text, its code and a proof that was run; or the reason there
   is no row.
4. Each accepted exposure and each limit of 10.5 in its areas (§7.4): try to make it larger; `as stated`, `narrower`
   or `wider` with a proof.
5. Each item of the earlier "Not reviewed" lists in its areas: `read`, `run` or `still not`, from the assessor's
   coverage table and its own reading.

Hand-in: `$PRIVATE/model/R-n.md`. The text for the record is written so that it can be public as it is; anything that
describes a weakness is kept apart in the same directory.

## Parts C-nn — Corrections

One part for each confirmed finding; critical first, then high, medium, low. The agent gets the finding's directory,
the verdict and the branch.

1. The proof becomes a test in the package it belongs to. It fails for the reason of the finding. For authentication
   and authorization it is a negative test.
2. The smallest change that makes it pass and closes the claim as stated, not only the proof's path. No feature.
3. One more path: the same mistake elsewhere in the area. What is found is a new finding for part B, not a silent fix.
4. The change of behaviour, in the words of the release notes, in the hand-back.

**The track, from B's class and severity:**

| Class | Track |
|---|---|
| unreleased | an ordinary commit on the branch, described as it is |
| released, medium or low | a commit on the branch: the title and the body say what the product does from now on; no finding number, no severity, nothing about earlier versions; the test is named for the behaviour |
| released, critical or high | **no commit on the branch.** The work is done in `$SCRATCH` on a copy; `git format-patch` into `$PRIVATE/findings/F-nn/patches/candidate/`, and a second series against `tree-v0.7.0` in `patches/v0.7/`, each with the output of its tests. The draft of the advisory is completed |

Every finding gets `advisory-draft.md` when it is released, whatever its severity: title, affected versions,
conditions, impact, how an operator finds past use, what to do before the upgrade, the correction.

Verify: the package's tests, the pinned linter on it, the original proof (by part B).

## Part T — The form of the record

`test/repo/threatmodel_test.go`, tests first, with a small record in `testdata` for the negative cases: T-R250 to
T-R255 of §14; the decision `withheld`; the section "Not assessed"; the reviewed commit is set by part D.

## Part D — The record and the documents

Reads sprint.md, `$PRIVATE/index.md`, the areas' coverage tables, the verdicts and the hand-ins of R. **It gets the
index of the withheld findings with number and severity only.**

1. `docs/architecture/threat-model-review-2026-12e.md` in the form of §7.2, the limitation in its fixed words.
2. `security-model.md`, `README.md`, `docs/requirements/README.md`, `docs/adr/0074-…md`, `SECURITY.md`,
   `docs/releases/v1.0.0-draft.md`, `epic.md`, `decisions.md`: as §7.5, §9 and §10 say. The count of threats in the
   README follows the new rows.
3. Search for what else promises it: `grep -rn -i independent --include=*.md .`, without `docs/history`, the closed
   sprints, the release pages of v0.1 to v0.7 and the five earlier records. Each hit is changed or reported.

Verify: `go test ./test/repo/...`; the links of the documents.

## Part V — Verification

By an agent that wrote none of the parts. It has the repository and `$PRIVATE`.

- `go build ./...`, the pinned linter, `make generate-check`, `make secrets`, `go test ./...` with the databases (split
  by top-level directory), `make fuzz FUZZTIME=30s`: on the branch, and again on a copy with every private patch
  applied. The patches for v0.7 are applied to `tree-v0.7.0` and the tests of their packages run.
- Every finding of the index has a proof, a verdict, a severity by the table and a state. None that is critical, high
  or medium is open. Every correction's test fails without the correction (checked by reverting it in a copy).
- **The public text.** For each withheld finding, read the diff of the branch, every commit message, every new test
  name and comment, the record, the draft of the release page and the two files of this design against its `claim.md`: nothing
  says what an earlier version allowed. The withheld rows hold a number and a severity only, and the header's count is
  the number of rows.
- No file of the repository and no commit message names a product or a model of a reviewer (the list of names is in
  the rules file, not in the repository).
- The coverage tables: a sample of ten `held` answers is tried again from their description.
- The record against §7.2; the documents against §10; no living document promises an independent assessment.
- Findings go back to the part's author; the loop ends with none. Then §18 of sprint.md: what was assessed and what
  was not, the counts, every changed test of earlier sprints, the answers to the open points that were decided,
  `status: done`.

## Part H — Hand-over

The orchestrator gives the maintainer: the path of `$PRIVATE` and its index; for each released finding the advisory
draft and, on the private track, the two series of patches with how to apply them; the list of low findings to accept
as limits, each with its sentence; the open points of §13 with what was done meanwhile. Nothing is published, pushed
or tagged by an agent.
