# Sprint 10.3 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the disagreement is reported.
- One branch, `sprint/hardening-s3`, and one pull request into `main`.
- Each part is done by one agent that reads sprint.md, its own part, the rules below and the epic's rules file. **Tests first**: written, seen to fail for
  the right reason, then the change.
- Part V is by someone who wrote none of the others. **Part C also has a reviewer of its own**, before it is merged with the rest.

| Part | What | Size | Needs | Beside |
|---|---|---|---|---|
| A | The drill with a key for each organization (§5) | medium | | B, C, D, E |
| B | The upgrade with connections and organization keys (§6.1, §6.2) | medium | | A, C, D, E |
| C | The release workflow: chart, tags (§7) | medium, trusted path | | A, B, D, E |
| D | Completeness of the reference, stable names (§8 "What holds it", §10) | medium | | A, B, C, E |
| E | The stability promise and the checklist (§6.3, §8, §12) | medium: documents | | A, B, C, D |
| F | Release page, README, index, versions (§9, §11, T-R266) | medium: documents | A to E | G |
| G | Short record, dependencies (§11, §13) | small | C | F |
| V | Verification, the drill record, the walk by hand | runs and reads | F, G | |
| H | Closing of the epic (§18), and "As built" | small | V | |

**Order when time is short:** A and C first: they can find a defect, or need the most care. Then B, D, E. T-2713 is cut first.

## Who owns which file

A file has one owner. Another part that needs a change there hands over the **text**, ready to paste, in its hand-back.

| Files | Owner |
|---|---|
| `test/drill/**`; `docs/operations/backup-and-restore.md`, `external-key.md`; `deploy/postgres/recover-lost-kek.sql` if a case finds a defect | A |
| `test/upgrade/**`, `test/kind/**` | B |
| `.github/**`; `test/repo/release_steps_test.go`, `supplychain_test.go`, `repo_test.go`, `chart_test.go`; `test/chart/**`; `deploy/helm/pandokos/Chart.yaml`, its `README.md` and templates; `docs/operations/container.md`, `kubernetes.md`; ADR 0083 | C |
| `test/repo/reference_test.go`, `stable_test.go`, `testdata/stable-1.0.txt` (all new); `docs/reference/admin-api.md`; `cmd/pandokos/usage.go`; `deploy/helm/pandokos/values.yaml`; the guides that miss a command, but those of another owner | D |
| `docs/reference/stability.md`, ADR 0112 and `docs/adr/README.md`, ADR 0075; `docs/operations/upgrade.md`; `CONTRIBUTING.md`; `SECURITY.md`; `test/repo/upgrade_checklist_test.go` (new: T-R268, T-R270) | E |
| `docs/releases/**`; `README.md`, `_config.yml`; `docs/requirements/README.md`; `docs/operations/deployment.md`, `compose.md`, `replicas.md`, `performance.md`; `deploy/compose/**`; `recognizer/app/server.py`, `docs/reference/recognizer-contract.md`; `test/repo/release_test.go`, `operability_test.go`, `reports_test.go` | F |
| `docs/architecture/**`; `test/repo/threatmodel_test.go` and its test data; pins of versions | G |
| `docs/operations/restore-drill-*.md` (new record) | V |
| `docs/history/**`, `planning/**` | H |

## Rules for every part

1. The epic's rules file binds: who is named in a commit, the scan for secrets, language, honesty about what was run.
2. **The withheld rule.** No text of the repository, commit, branch or pull request says what an earlier version allowed, which change answers a finding, or anything on the withheld
   findings that the assessment's record does not say. A document says what 1.0 does and what an operator must do. When a sentence seems to need more, leave it
   out and ask.
3. No change of what the product does. A test that fails because the product is wrong is a finding for the orchestrator, with the test. It is not worked around in the guide.
4. A silence of the design on what an operator can observe is a question, not a choice.
5. Never write a digest, a commit, a version or a figure that a command did not print. The command is in the part or in the hand-back.
6. No tag, no push to `main`, no push to a public registry, no run of `release.yml`, by anyone but the maintainer.
7. No design label in code or in a guide. A test that changes is listed in the hand-back with the old and the new expectation.
8. Stop only processes and containers that you started. Remove the images and volumes you made.
9. One commit for each part, on the branch that is checked out.

## Environment

```
cd <worktree>; set -a; . /home/user/pandokos/local/testdb/env; . /home/user/pandokos/local/testvalkey/env; set +a
make previous-binary && make test-upgrade     # B, V
make test-drill                               # A, V: needs Docker
make chart-tools chart-lint                   # C, D
go test ./test/repo/                          # every part
```

## Part A — The drill with a key for each organization (§5)

1. Read `service.go`, `keys.go` and `external-key.md` §13 and "lost organization keys". The setup gains an option: organization keys on, the two policies of `deploy/transit` written as
   the guide says, one token for administration and worker and one for the gateway. The cases that exist keep their setup.
2. T-2700 to T-2703 as four cases of one test with one installation and one backup, to save time. Wait for `organization_keys_pending` = 0 on the metric, not with a sleep.
3. O4 needs an organization that is created **after** the snapshot of the service and **before** the dump of the database: the order that a real backup can have.
4. T-2704 in the test of the restored event destinations.
5. The report (`PANDOKOS_DRILL_REPORT`) lists the new cases with the names O1 to O4. **Do not write the record.**

Hand back: what of the guide did not work as written; the time the job gained.

Verify: the new test three times; `make test-drill` once; `TestDrillFollowsTheGuide`, `TestDrillRecord`.

## Part B — The upgrade (§6.1, §6.2)

1. First a trial, and report it before the rest: v0.7.0 of `make previous-binary` starts with the double of the key service and organization keys on.
2. T-2710, T-2711, T-2712 in `test/upgrade/connections_test.go`. The world is made with the commands and the API of v0.7.0, never with SQL, as `world_test.go` says. The doubles
   are those of the drill (`broker.go`): move what both need to a helper package under `test/`, without a build tag, and leave the drill's behaviour as it is. **`test/drill/broker.go` is then changed
   by B**: part A does not touch that file and hands over what it needs there.
3. T-2713 (should): in `test/kind`, with the image of `PREVIOUS` pulled by digest. Follow the guide's commands literally. Measure the time; over eight minutes it goes to `scheduled`, which is
   part C's file: hand over the job.

Verify: `make test-upgrade`, the new tests three times; `make test-kind` if a cluster can run, otherwise say that it was not run.

## Part C — The release workflow (§7)

The most careful part. Read the whole of `release.yml` with its comments and `supplychain_test.go` before a change.

1. `.github/scripts/release-tags.sh` with T-R260 and T-R261. Input: `GITHUB_REPOSITORY`, `TAG`, and `gh` in the path. Output: one line for each tag. POSIX `sh`, `set -eu`; the answer of `gh` goes into a variable
   first, so that a failure ends the script (a pipe would hide it). The versions are compared as numbers.
2. The two image jobs and `publish` use it; the outputs `prerelease` and `latest` of `check-tag` stay only if something still reads them. The concurrency group. T-R262.
3. `Chart.yaml` to `1.0.0`, both. The comparison with the chart of before 13.4 takes the version label out on both sides and nothing else.
4. The jobs `chart` and `verify-chart`, `publish`. T-R263 to T-R265. Values from outside reach a script through `env`, never by `${{ }}` in its text.
5. `ci.yml`, job `chart`: §7.3. The registry's image pinned by digest: find it with `docker buildx imagetools inspect registry:3`. It listens on the loopback only.
6. The documents of §7.4. Every command in them is tried on the local registry, or is marked in the hand-back as "only on the candidate".

Hand back: for E, the paragraph of "Releasing" on the chart and on not repeating a published run; for F, the lines of the page; for G, the row of the security model.

Verify: `go test ./test/repo/ ./test/chart/`; `actionlint` if it is on the machine; the job's steps run by hand against the local registry.

**Reviewer of part C** (wrote nothing of it): tries to make the script print a moving tag it should not (order of versions, an empty list, two pages of releases, a draft, a tag with a suffix); looks for a path
where something is signed that was not built in the same run; compares the permissions of each job before and after; looks for text from outside that reaches a shell.

## Part D — Completeness and stable names (§8, §10)

1. `reference_test.go` with T-R271, red, with the counts of §10. A count that differs is reported, not adjusted. The list of commands comes from the tables of `internal/cli`, the codes from the
   OpenAPI document and the two families, the values from `values.schema.json`.
2. The 14 rows of the code table: code, status, when. The status from the code, not from the guide.
3. `usage.go`: the 24 commands, in the style of the lines beside them.
4. `values.yaml`: the 35 values as comments with their default. The render of the chart must not change: compare it before and after for every file of `ci/`.
5. The 14 commands of the guides: read each. If it is there in another form, the reader of the test learns the form.
6. `stable_test.go` with T-R269 and the file. Kinds and sources as §8 says; a flag of the test writes the file; the file is sorted and starts with a comment on what it is.
7. The link of `admin-api.md` to the draft page becomes `v1.0.0.md`: agree with F, because the link test is red until both are there.

Verify: `go test ./test/repo/ ./cmd/pandokos/ ./internal/cli/ ./test/chart/`; `make generate-check`.

## Part E — The promise and the checklist (§6.3, §8, §12)

1. `stability.md` and ADR 0112 from §8, with the answers to O-2, O-3 and O-9 if they are there; otherwise the recommendations, marked in the hand-back. **Check each cell against the code or a test before
   writing it**; a cell that is not true today is a question.
2. `upgrade.md`: §6.3. Start from the table of every bullet of the draft page; hand it back. Keep the anchors `before-v100`, `the-upgrade-to-v100`, `removed-in-v100` and `deprecated-in-v05`, and the title "Before v1.0.0" that the
   migration's hint names. Section 1, 2 and 7 for 1.x.
3. `CONTRIBUTING.md`: the first paragraph, the three modules, the versions (a link), "Releasing" from §12 with the texts of C. `TestUpgradePolicy` names words that must stay in it.
4. `SECURITY.md`: supported versions from §8.
5. T-R268 and T-R270.

Verify: `go test ./test/repo/`; every link opened; the checklist read against `migrate`'s refusals.

## Part F — The release page, the README, the versions (§9, §11)

The only owner of the page, the README and the index. Starts when A to E are merged.

1. T-R266 first, red. Then every place that names the version. `git grep -nE '\bv?0\.7(\.0)?\b'` outside the history, the plans and the dated records, and each line judged: what speaks of v0.7 as the past stays.
2. `git mv` of the draft and the order of §11. For each section that is cut, the guide that holds its content is named in the hand-back: **nothing that an operator must do is lost**. The table of part E is the check.
3. R8, criterion by criterion, from the requirements. What was not met is said with that word.
4. The README: the warning first (T-R267), then the rest of §9. T-R273.
5. `deployment.md` and the other guides of the table.
6. Follow the quick start on a clean directory with an image built from the tree, and the first page of each integration guide. Correct or list.

Verify: `go test ./test/repo/`; `make test-compose` with the local image; the page read once by someone else for the withheld rule.

## Part G — The short record and the dependencies (§11, §13)

1. T-R272, with small records in the test data as the assessment's form has. The check of a full record is run on the assessment's record, not only on the newest.
2. The record, by a reviewer that did not write part C. The commit it read: the head of the branch when A to E are merged. "Closing commit: the commit that merges sprint 10.3 into `main`". The next free finding number is F-128.
3. The security model: the status line, the list of reviews, the row of the tags with the chart.
4. `make vuln`, the scan of both images, the table of pins against the newest patches, each with the command that found it. Patches only.

Verify: `go test ./test/repo/`; the scans.

## Part V — Verification

By someone who wrote none of the parts, on the final tree.

1. Everything of §17, each suite once from clean. The drill's report becomes the new record, with the tree, the schema, the cases and the times that this run printed. The page and the guide then link it (F's files: hand
   over the two lines).
2. **By hand, from v0.7.0:** an installation made with the released image and the Compose reference; a tenant, a credential, a connection; then the checklist of the guide, line by line, up to v1.0.0. Every line that is unclear, late or
   missing is a finding.
3. The chart: packaged, pushed to a local registry and installed or rendered from there with the commands of the guide.
4. A control taken out for each new test of §16 marked **(−)**: the test fails. Put back.
5. The promise: ten cells of §8 chosen by V, against the code.
6. **The whole diff read for the withheld rule** and for names that the rules file excludes, commits included. `make secrets` over the history.
7. The README's warning, the page's first half screen and the limits read as an operator who has five minutes. Does it say what was not assessed before it says what is good?

Findings go to the owner of the file. V runs again what the correction touched.

## Part H — Closing the epic (§18)

1. "As built" of sprint.md: what differs from the design, the changed tests, what was not run, the answers to the open points.
2. The history record, the index, the roadmap, `epic.md`, `decisions.md`, status lines.
3. A list for the maintainer, in the hand-back and not in the repository: the release day of §12 with the commit filled in, and the pointer to the steps of the advisories.

Verify: `go test ./test/repo/`; `make secrets`; the links.
