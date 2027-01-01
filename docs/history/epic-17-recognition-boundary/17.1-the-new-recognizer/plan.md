# Sprint 17.1 — Implementation plan

- Design: [sprint.md](sprint.md). "§n", "D-n", "O-n", "T-n" refer to it. Where the two disagree, sprint.md wins
  and the disagreement is reported.
- Branch: `sprint/recognition-s1`. Each part is run by an agent that reads sprint.md, this file and the rules
  below, and nothing of an earlier conversation.
- **Order: A, B1, C1, B2, C2 to C7, D, E, F.** C1 is the first verdict on the gate and comes before everything that
  only finishes. If C1 misses a bar, the work stops there and the figures go to the orchestrator.

## Rules for the implementer

1. **Commits.** Signed off in the maintainer's name (`git commit -s`), with the identity and signing of the
   repository's configuration, never changed. A message says what changed and why. No trailer and no line, in a
   commit, a comment or a document, that attributes the work to a tool or an assistant. No push, pull request, tag,
   branch, merge or rebase: the orchestrator does that.
2. **Tests first.** B1 and B2 write the tests of §9, see each fail for the right reason, and commit them alone.
   Later parts make them pass and never weaken, skip or delete one. A wrong test is corrected in a commit of its
   own that says why.
3. **Measure files are only measured.** Never open, print or search a file named `*-measure.jsonl`, `holdout`,
   `final` or anything under `test/recognizer/corpus` but `tuning.jsonl`: a test may read them, a person or an
   agent may not. Whatever is chosen (a shape, a title, the rule of the cells) is chosen on the `choose` halves and
   on `tuning.jsonl`, and written down before the measure is run.
4. **No threshold, list or shape is changed** except where a step says so. The table of §5.3 is copied.
5. **No gap is filled silently.** Where this plan is silent or wrong: verify in the code, take the resolution that
   keeps the guarantees of sprint.md, continue, and declare it in the report of the part. A point marked **M** in
   §12 is never decided by an implementer.
6. **Secrets.** No committed line may be reported by the secret scan. Sums are written in the format of
   `sha256sum`, the sum first. Canary values are built at run time. The generated texts never enter the repository
   or a cache. `make secrets` before closing a part; an entry in `.gitleaks.toml` is not a fix.
7. **Nothing real** in a test or an example: invented people, reserved domains, codes that cannot exist, as in
   `experiments/pseudonymization/README.md`.
8. **Never write a digest, a sum or a version you have not verified in this run.** Those of §12 are repeated before use.
9. **Generic product.** No integrator, customer or other project is named. English, in the style of the files around.
10. **v0.7 is not touched**: `recognizer/`, `test/recognizer/`, `internal/`, `cmd/`, `deploy/`,
    `.github/workflows/release.yml` and the existing jobs of `ci.yml`. `git diff --stat origin/main -- <those>` is
    empty at the end of every part.
11. **Before closing a part:** the commands of the part, `go vet -tags recognizer2 ./test/recognizer2/...`,
    `go test ./test/repo/`, `make secrets`, a clean tree. Then a short report: commits, deviations, what the next
    part must know.

## Environment

- A build that downloads can fail where a proxy stands between the build and the network. Never add a
  certificate, an insecure flag or a proxy variable to a Dockerfile or a script: make the model and the packages
  on the host (`make recognizer2-model recognizer2-deps`) and give them to the build with `--build-context`, and
  say in the report which builds ran that way. CI runs the real build.
- Slow commands in the background, one at a time, on two CPUs (`taskset -c 0,1`) when times are taken. Stop only
  what you started.
- `PANDOKOS_TEST_RECOGNIZER2_IMAGE` names the image under test; `PANDOKOS_TEST_TEXTS` the folder of the generated
  texts, outside the repository; `PANDOKOS_TEST_BUDGET` is `report` (default) or `assert`.
- Filter test output: `go test … 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.

---

## Part A — Scaffolding

### A0. Three facts, before anything is built on them (no commit)

1. The model. Download `config.json`, `onnx/model.onnx` and the tokenizer file of the revision of §12, check them
   against the `SHA256SUMS` of that revision, run `experiments/pseudonymization/languages/quantize.py` with the
   tools of `recognizer/build/requirements.txt`, and compare the output with the sum of §12. If it differs, stop:
   every measure of the design was made on that file.
2. The texts. `python3 experiments/pseudonymization/kinds/build.py <folder outside the repository>` twice, with
   the three packages of §12: the twelve `.jsonl` have the same sums in both.
3. The lists. Ask the orchestrator for the decision on O-1 and for the folder of the built lists; check its files
   against the sums it holds. Without them, C1 runs without lists and C5 waits.

### A1. The directory, as a copy of the trial (commit: `recognizer2: the trial's server, engine and modules, as they are`)

Files: `recognizer2/app/{server,limits,analysis,model,modules,resolve,names,engine}.py`, `recognizer2/modules/**`,
`recognizer2/.python-version`.

- Copy from `experiments/pseudonymization/contract/recognizer/`; `engines/lean.py` becomes `engine.py`; the
  engines `presidio`, `plain`, `v07*`, their switch and the variable `RECOGNIZER_ENGINE` are not copied.
- Copy `modules/` and turn each file into its folder (§5.4): `countries/IT.toml` → `countries/IT/rules.toml`,
  `languages/it.toml` → `languages/it/words.toml`, `international.toml` → `international/rules.toml`,
  `names.toml` → `international/names.toml`. Remove every `stock` key and every comment that points into
  `experiments/`. Lists are read from the language folder; `RECOGNIZER_LISTS_DIR` is removed.
- Nothing else changes in this commit: thresholds, shapes, contests and names are byte for byte those of the trial.

Verify: `python3 -I -c "import sys; sys.path.insert(0, 'recognizer2/app'); import modules; m = modules.Modules('recognizer2/modules'); print(len(m.every), m.countries, sorted(m.languages))"`
prints 38 rules, six countries, five languages (in an environment with the packages of §12).

### A2. Locks, Dockerfile, targets (commit: `recognizer2: locks, Dockerfile and make targets`)

Files: `recognizer2/{Dockerfile,model.lock,lists.lock,requirements.in,requirements.txt}`,
`recognizer2/build/{quantize.py,requirements.in,requirements.txt}`, `test/recognizer2/{texts.lock,texts-requirements.txt}`,
`Makefile`, `.gitignore` if a new pattern is needed.

- `model.lock`: the form of `recognizer/model.lock` (source, revision, name `pii-redactor-base-q8`, `input` and
  `output` lines, `digest`), with the values verified in A0.
- `requirements.txt`: `pip-compile --generate-hashes` of `requirements.in` (the six packages of D-15), as v0.7's
  was made; installed with `--no-deps`, so every package needed is listed. `build/` is a copy of
  `recognizer/build/requirements.*` and of `languages/quantize.py`, which also copies the two unchanged files.
- `Dockerfile`: the stages of `recognizer/Dockerfile` (`tools`, `source`, `model-build`, `model`, `deps-build`,
  `deps`, `test`, final), with the same pinned bases, plus:
  - `lists`: empty until O-1 is decided; then it adds the archive of `lists.lock` by sum, checks the sum of every
    file and holds `<language>/{first,last,common}.txt` and `SOURCES.md`. `--build-context lists=…` replaces it.
  - `texts`: installs `texts-requirements.txt` by hash, runs `kinds/build.py` to `/out`, checks `texts.lock`; its
    last stage is `FROM scratch` with `/out` alone, for `--output type=local`. Never built with a cache export.
  - final: `app/` to `/app/recognizer`, `modules/` to `/app/recognizer/modules`, the lists into
    `modules/languages/<language>/`, `requirements.txt`, the locks, `/licenses`; the labels
    `org.pandokos.recognizer.model.*` from `model.lock`.
- `texts.lock`: the output of `sha256sum *.jsonl` of A0, twelve lines.
- `lists.lock`: the address and sum of the archive (empty until O-1), then the sum of each of the fifteen files.
- Makefile: `recognizer2-model`, `recognizer2-deps` (as their v0.7 twins, into `local/recognizer2/`),
  `recognizer2-image` (stage `test`, then the image `pandokos-recognizer:next`), `recognizer2-texts` (stage
  `texts` to `$(RECOGNIZER2_TEXTS)`, default a folder outside the repository), `test-recognizer2`,
  `recognizer2-measure`, `recognizer2-budget`.

Verify: `make recognizer2-image` builds; `docker run --rm -d -p 127.0.0.1:18090:8090 -p 127.0.0.1:18091:8091 --read-only --memory 1000m --memory-swap 1000m pandokos-recognizer:next`,
then `curl -s 127.0.0.1:18091/readyz` is `200` and `curl -s 127.0.0.1:18090/v2/info` names the digest of `model.lock`;
`make recognizer2-texts` ends with every sum `OK`.

---

## Part B — Tests (written first, failing, committed alone)

### B1. The harness and the measures (commit: `recognizer2 tests: harness, scorer, the measures and the budget`)

Files: `test/recognizer2/{harness_test.go,measure_test.go,italian_test.go,budget_test.go}`, `test/recognizer2/score/`.

- `harness_test.go`: a copy of `test/recognizer/harness_test.go` under the tag `recognizer2`: it starts the image
  read-only **with `--memory 1000m --memory-swap 1000m`**, reads its log, calls it. `analyze` takes kinds, language,
  country and candidates.
- `score/`: reads a line of the generated texts (format: `experiments/pseudonymization/kinds/README.md`) and counts,
  by kind, replaced, right label and harmless words as §7 defines them. Unit tests of the scorer on six lines written by hand.
- T-2733: prints the table and writes it to `local/recognizer2/report.{md,json}`; asserts the bar on the pairs of
  every `measured.toml`; asserts `floors.json` when it exists.
- T-2734: the four counts of §7, with `test/recognizer/coverage` (import it: it is a package, not a copy).
- T-2741, T-2742: from `test/recognizer/budget_test.go`: the same 85-character message; the loads of §7; the peak
  of the control group.

They fail for want of `measured.toml` and of the folder layout only where they should; T-2734 and T-2741 give
their first figures as soon as the image answers.

### B2. The rest (commit: `recognizer2 tests: unit, contract, server, canary and image`) — after C1

Files: `recognizer2/tests/test_*.py` (T-2714 to T-2725), `test/recognizer2/{contract,server,canary,image,names,verdicts}_test.go`
(T-2726 to T-2732, T-2735 to T-2740, T-2743, T-2744), `test/repo/` (T-R274 to T-R276).

- T-2726 to T-2729 are the 59 tests of `experiments/pseudonymization/contract/tests/test_contract.py`, one Go test
  for each, with the changes of §5.2: `kind_unavailable` is gone and `vat` in `US` answers with no finding;
  `digest` is in the answer and in `/v2/info`; no engine is named. Examples use reserved domains.
- T-2730 to T-2732, T-2735, T-2736 are T-1891, T-1889's canary, T-1892 to T-1894 and T-1890 of `test/recognizer`,
  adapted to version 2.
- The unit tests use the standard library and a fake reading or a fake engine where the table says so; the stage
  `test` runs `python -I -m unittest discover -s /tests`.

Verify: each new test fails, and the report lists the reason of each.

---

## Part C — Implementation

### C1. The first verdict on the gate (no commit but the report)

The four Italian counts were measured early (sprint.md §12, "The gate measured early"). The first step of C1 is
therefore a commit: the fuller street shapes in `modules/countries/IT/rules.toml` (`recognizer2: more ways to write
an Italian street`), taken from the orchestrator's file. The second is the bar of
`person`, 0.005 in place of 0.01 (`recognizer2: a person from 0.005`). The table by kind is still to equal the trial's,
but for `person` and what those shapes find.

With the image of A2 (the trial's code as it is) and the texts of A2:

1. `go test -tags recognizer2 -run 'TestT2733|TestT2734' -v -timeout 90m ./test/recognizer2/` — the table by kind
   and pair, and the four Italian counts.
2. `PANDOKOS_TEST_BUDGET=report go test -tags recognizer2 -run 'TestT2741|TestT2742' -v ./test/recognizer2/` on two
   CPUs, alone on the machine — time and memory.

Report to the orchestrator: each bar of the gate, met or missed, with the figure; the machine. **Stop here if one
is missed.** The table by kind is expected to equal the trial's (README of the trial, "Equal to what was
measured?") in what is replaced: a difference of more than a few values in a pair is a defect of the port, to find
before going on.

If the Italian counts are under the bar (R-1) and the orchestrator says to try: only data of
`modules/countries/IT/` and `modules/languages/it/`, chosen on `tuning.jsonl` and `it-IT-choose.jsonl`, one commit
for each change with the figures of the tuning half before and after; then the measure once.

### C2. The contract finished (commits: one for each item)

Files: `recognizer2/app/{server,analysis,limits,modules}.py`, `recognizer2/modules/countries/*/measured.toml`.

1. Decision B: `kind_unavailable` removed; a national kind the country lacks finds nothing.
2. `measured.toml` for each country, from the table of C1: a kind is listed for a pair only if it met the bar.
   `/v2/info` reads them; `MEASURED` leaves the code.
3. `digest` (§5.9) in `/v2/info` and in every answer; engine version `2.0.0`; model name from `model.lock`.
4. The loader refuses what §5.4 says it refuses, naming the file.
5. An exception is logged by its class alone (§6).
6. Limits (§5.7): measure, on two CPUs, prose of 5,000, 10,000, 20,000, 30,000 and 60,000 characters from the
   `long` texts of the `choose` halves, every kind, five requests each; take the rule; write the number in
   `limits.py`. Under 10,000 it goes to the orchestrator (O-9).

Verify: T-2714, T-2715, T-2717, T-2724, T-2725 in the stage `test`; T-2726, T-2727, T-2743 against the image.

### C3. Shapes (commits: one for each shape, then the bound)

Files: `recognizer2/modules/international/rules.toml`, `recognizer2/modules/countries/DE/rules.toml`,
`recognizer2/app/engine.py`.

1. The web address without a scheme: a lookbehind for a host character before the host (§5.3, §12).
2. The German street: no part of the shape may be tried at every position of a run of letters, digits and
   hyphens; start it at the border of such a run and bound what repeats.
3. For each: the findings on the `choose` half of every pair, before and after, through
   `engine.find` — the same, or every difference listed in the commit (R-9).
4. The time of a shape is 1 s, and its passing is `internal`.

Verify: T-2718 in the stage `test`, and that it fails on the two shapes as they were.

### C4. Cells (commit: `recognizer2: an address does not go across the cells of a table`, or none)

File: `recognizer2/app/model.py` (`Reading.spans`).

A run of address words ends where a tab, `|` or `;` stands between two words. Measure on the `choose` halves with
and without (`PANDOKOS_TEST_TEXTS` and a switch of the test, not of the product): `place` and `address`, replaced
and right label, by pair. Keep the rule only under the condition of §5.3; then T-2733 once. If it is dropped,
T-2723 is removed in a commit that says why, with the figures.

### C5. Names and lists (commits: `recognizer2: the lists by sum`, then one for each correction) — needs O-1

Files: `recognizer2/Dockerfile` (stage `lists`), `recognizer2/lists.lock`, `recognizer2/modules/languages/*/words.toml`,
`recognizer2/app/names.py`.

1. The stage `lists` as O-1 decides; `SOURCES.md` for each language from `experiments/pseudonymization/kinds/lists/sources.json`
   and `internal/modules/pseudonymization/names/NOTICE.md`: source, licence, date, what was changed.
2. T-2721 and T-2738: correct `names.py` only where a table of §5.5 fails; each correction a commit with its case.
3. T-2739: the first figures of parts and roles by language, then their floors.
4. The answers to issues 265 to 269, if the orchestrator has any (O-14): data of `words.toml` or of the archive.

Verify: T-2721, T-2738, T-2739; `/v2/info` says `roles` and `similar` true for the five languages.

### C6. Verdicts (commit only if a test fails)

T-2722, T-2729, T-2740. The bars are not changed. If names kept are under 99 in 100 in a language, report: it is
the bar of step 5.

### C7. What was never tested (commit for each defect found)

T-2730 to T-2732, T-2735 to T-2737, T-2744 against the image. The server is v0.7's, so a failure here is most
likely a difference the trial introduced: find it by comparing with `recognizer/app/server.py`.

---

## Part D — CI and the image

### D1. The job (commit: `ci: build, test and scan the new recognizer beside the old`)

File: `.github/workflows/ci.yml`, one new job `recognizer2`; no other job changes.

- `ubuntu-24.04`, `linux/amd64` only, the pinned actions the job `recognizer` uses, cache scope `recognizer2`.
- Steps: the stage `test`; the image, loaded as `pandokos-recognizer:next-ci`; the stage `texts` to
  `$RUNNER_TEMP` with no cache export; `go test -tags recognizer2`; the report to the step summary; SBOM and scan
  of the image, as for the old one.
- Two groups: `measure` runs T-2733, T-2734, T-2739, T-2740, T-2744 with the threads of the runner; `image` runs
  whatever `measure` does not name. No Pandokos image is built: nothing here needs it.
- No `arm64`, no Compose, no chart, no entry in `scheduled.yml` or `release.yml`.

Verify: `actionlint` if installed; the job is read line by line against the job `recognizer`; the first run on
the pull request is the proof, and its two times go in the report.

### D2. Notices (commit: `recognizer2: notices and licences`)

Files: `recognizer2/NOTICE`, `recognizer2/licenses/*`, `recognizer2/modules/international/NOTICE.md`,
`recognizer2/modules/countries/GB/NOTICE.md`.

The table of §5.10. Each licence text is downloaded from its project at the version used and its sum noted in the
commit message: the `LICENSE` and `NOTICE` of the model at the pinned revision; `LICENSE` of Presidio at tag
`2.2.366`; `COPYING` of `python-stdnum` 2.2; the licences of `phonenumbers` and `regex` from their wheels. The
`NOTICE.md` of a module lists the rules whose shapes come from Presidio, by name, and the class each came from
(the `stock` keys of the trial say which).

Verify: T-R275; T-2732.

---

## Part E — Documents

One commit: `docs: contract version 2 of the recognizer, ADR 0113 and 0114`.

| File | Content |
|---|---|
| `docs/reference/recognizer-contract-v2.md` | §5.2 in full, in the form of the page of version 1; first lines: the image `pandokos-recognizer` of v0.7 and Pandokos speak version 1; this is the contract of the next version. What stays of version 1 is written out, not referred to |
| `docs/adr/0113-…` | The recognizer finds and Pandokos replaces; contract version 2; the engine without Presidio; modules as data; the rule of §4.1. Amends 0102. Context: the six gaps of step 6 and the comparison of the three engines. Alternatives: Presidio as a library, Presidio's service, the port of v0.7's rules |
| `docs/adr/0114-…` | Kinds and their levels; what language and country choose; the bar and what "replaced" counts; `id_code`. The part that Pandokos builds (where the two values are said) is marked as of 17.2 |
| `docs/adr/README.md` | the two rows |

Not changed in this sprint, and why: `docs/operations/recognizer.md`, `docs/reference/recognizer-contract.md`,
`notices.md`, `stability.md`, `docs/requirements/README.md` describe what `main` ships, which is v0.7.

Verify: `go test ./test/repo/` (links and indexes).

---

## Part F — Verification and the gate

### F1. Everything, once (no commit)

`make recognizer2-image recognizer2-texts test-recognizer2`; the stage `test`; `go test ./test/repo/`;
`make secrets`; rule 10.

### F2. The figures (commit: `recognizer2: floors of the measures`)

1. `make recognizer2-measure`: T-2733 and T-2734 again, and the nineteen kinds together, on the final image.
2. `make recognizer2-budget` with `PANDOKOS_TEST_BUDGET=assert`, on the machine O-4 names, the recognizer on two
   CPUs, alone: five runs.
3. `test/recognizer2/floors.json` from the figures of 1, each less one point.

### F3. Close (commit: `sprint 17.1: as built`)

Section 13 of sprint.md, "As built": the table by kind and pair (replaced, right label, harmless); the four
Italian counts beside v0.7's; time and memory with the machine; the limits; the rule of the cells, kept or not;
parts, roles and verdicts by language; **the verdict on each bar of the gate**; deviations from the design and the
plan; what was not run. Then the checklist of §10, item by item.
