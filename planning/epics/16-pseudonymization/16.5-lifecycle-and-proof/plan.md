# Sprint 16.5 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the disagreement
  is reported. The design was corrected after a review (§11.1).
- **Two pull requests.** 16.5a, lifecycle: parts A to F, on a branch the orchestrator creates from `main`, which
  holds sprints 16.1 to 16.3. 16.5b, proof: parts G to L, on a branch created from `main` after the pull request
  of 16.4b is merged.
- **The vault on request** (§6.2) is part C2, planned after the maintainer answered O-1 and O-2 on 2026-12-24.
  Parts A to E were written before the answers: where they say that the vault is not in the export, part C2 changes
  their documents.
- Each part is by one agent that reads sprint.md, this file and the rules below, and nothing of an earlier
  conversation.
- **Part M is the maintainer's**: no agent does it.

**The parts and their size.** Lines are written by hand, tests included: an estimate to split the work.

| Part | PR | What | Size | Needs | Beside |
|---|---|---|---|---|---|
| A | a | Reading the base; the identifiers | small: reads | | |
| B2 | a | `test/personal`: the values, the decoding search, the tables, the scenario of the direct API; T-2086, T-R190; the canary in three roles without the gateway (T-2087, first half) | large: 1,100 lines | A | B3, B4, C1, D1, D2 |
| B3 | a | The proofs of deletion and of the move (T-2083, T-2084, first halves) | medium: 600 lines | A | B2, B4, C1, D1, D2 |
| B4 | a | The drill holds a vault (T-2085, T-2091) | medium: 600 lines | A; the search of B2, merged first | B3, C1, D1, D2 |
| C1 | a | The two kinds of the export, tests first (T-2076, T-2077) | small: 250 lines | A | B2, B3, D1, D2 |
| C2 | a | The kind written on request; `exportVaultValues`; the permission; the flag (T-2078 to T-2082, T-R192) | medium: 350 lines | C1 | |
| D1 | a | `make budget` | small: 30 lines | A | all |
| D2 | a | The live measure without the product: the corpus and its digests, the judge, the ledger (T-2096, first half) | medium: 400 lines | A | all |
| E | a | The documents of the first pull request | small: documents | C1, B4 | D1, D2 |
| F | a | Verification, by an agent that wrote none of the parts | medium: reads and runs | all of a | |
| G | b | Reading 16.4 as merged; the table of places against it | small: reads | 16.4b merged | |
| H1 | b | The model `fake-tokens`; the SDK suites on a protected account (T-2093 to T-2095) | large: 800 lines in three languages | G | H2, H4 |
| H2 | b | The scenario of the gateway, Q-1 to Q-13, both modes; the canary completed (T-2087); the failures (T-2089); the second halves of T-2083 and T-2084 | large: 1,000 lines | G | H1, H4 |
| H3 | b | Three replicas and two versions (T-2088, T-2090) | medium: 400 lines | H2 | H5 |
| H4 | b | The built images (T-2092) | small: 250 lines | G | H1, H2 |
| H5 | b | The live measure through the product; `make live` (T-2096 completed) | small: 250 lines | H1, D2 | H3 |
| K | b | The documents: PSN-11, the residual, the guide for applications, ADR 0107, the release draft | medium: documents | H2 | H3, H5 |
| L | b | Verification and the closing run, by an agent that wrote none of the parts | medium: reads and runs, writes §16 | all | |
| M | | **The maintainer** (§6.11) | | L | |

**What can start at once, without touching a file that 16.4 is changing.** 16.4's branch changes
`internal/modules/llmgateway`, `test/wire`, `test/sdk/sdk_test.go`, `test/sdk/bound_token_test.go`,
`test/isolation/api_test.go`, `test/repo/gateway_test.go`, `docs/reference/logs.md` and, later,
`docs/operations/pseudonymization.md` and the list answer of `listPolicies` (two columns, migration 0042).

| Part | Files | Touches a file of 16.4? |
|---|---|---|
| B2 | `test/personal` (new), `test/instance/canaries.go`, `test/topology`, `test/repo` (a new file) | no |
| B3 | `test/e2e`, `test/cells` (new files) | no |
| B4 | `test/drill` | no |
| D1 | `Makefile` (one target) | no |
| D2 | `test/live` (new), `experiments/pseudonymization/models_api.py` | no |
| C1 | the module's `export.go`, `module.go`, the generated export schema, three tests of the export, `tenant-export.md` | **the generated schema only**: it is made again with `make generate` after 16.4a merges |
| E | the guides | **`pseudonymization.md`**: its edits wait for 16.4a, or go to part K |

So after A: **B2, B3, D1 and D2 at once and with no shared file; C1 at once, with one generated file to make
again; B4 when the search of B2 is merged.** In 16.5b, after G: H1, H2 and H4 at once; H3 after H2; H5 after H1.

**The order is by risk.** The canary can find a defect, and a defect found early is cheap: B2 runs while 16.4 is
open and can correct itself. B3 and B4 can find a defect of 16.2 or 16.3.

## Rules for the implementer

The rules of the plans of 16.2 to 16.4 hold as they are written there (commits signed off with the repository's
identity and no other trailer, naming no tool; tests first; a gap is a question; nothing real; no line that the
secret scan reports; simple English with no label of the design in code; errors that never hold a text; what to
run before closing a part). Six are added:

17. **No provider is called and no key is read by an agent.** `test/live` is written and proved against the fake
    provider. An agent never runs `make live`, also when a key is in its environment.
18. **Only invented data.** The values of the canary and of the corpus are built at run time or by the generator
    of the experiments. `make secrets` after each commit.
19. **A figure of a loaded machine goes nowhere.** §16 says "open: maintainer; not run" until the maintainer ran
    it.
20. **What the canary finds is never silenced.** A value found outside its row is reported first, then corrected
    in a commit of its own with the test that found it. No value, decoder or output is taken out of the search,
    and no row is added to the tables of §6.6: that is the maintainer's.
21. **A proof of earlier work that fails is a finding.** T-2083 to T-2085 test what 16.2 and 16.3 built. When one
    fails, the agent checks that the test is right, reports, and corrects the product in a commit of its own.
22. **A criterion is not edited after a run.** The tables of §6.6, §6.8 and §6.9 are frozen with this plan.

## Environment

As the plan of 16.2: the test database of `local/testdb/env`, two cores, no heavy suite in a part. The drill, the
Compose tests and the tests against the recognizer's image need Docker and run in CI; a part that changes them
runs its own test once where Docker is, and says so in its report when it is not.

## Expected values

| What | Before | After 16.5a | After 16.5b |
|---|---|---|---|
| Schema version; migrations; tables | what `main` has | unchanged | what 16.4b left |
| Permissions; operations; audit actions | | + 1 each (C2) | unchanged |
| Instruments, configuration keys | | unchanged | unchanged |
| Export kinds of the binary | kernel, gateway, broker | + 2 (orders 190, 200), + 3 on request (210 to 230) | the same |
| Non-test files changed under `internal/kernel` | | the export kind and writer; the streamed `POST` (C2) | none |
| Makefile targets | | + `budget` | + `live` |
| Test identifiers | to T-2075, T-R189 (16.4) | T-2076, T-2077, T-2078 to T-2087, T-2091, T-2096, T-R190, T-R192 | + T-2088 to T-2090, T-2092 to T-2095 |
| ADR | to 0106 (16.4) | | + 0107 |

## Part A — Reading the base

1. **The identifiers** of §12 are free on the base and on the branch of 16.4, and are written in the head of
   16.4's plan. No export kind has order 190 or 200; no Makefile target is `budget` or `live`.
2. **The lines of §4**, row by row. A row that is no longer true is reported with what is there now.
3. **Two things the design could not read** (§15): whether the drill can destroy a version of the key-encryption
   key in its key service; whether `test/topology` can set the statement log of its PostgreSQL and read it. Each
   answered with the file and line.
4. The variable that makes every trace sampled, and that every harness can set it with
   `PANDOKOS_LOG_LEVEL=debug` (`test/instance/broker_test.go:159` sets the level for one suite).

## Part B — The proofs of the first pull request

**B2. The canary.** In this order, each a commit, each with its test first:

1. `test/personal/values.go`: the kinds of value of §6.6; `For(tenant, scope)` gives values that are unique for
   the pair and hold an accent, an apostrophe, a space, `+` and `@`, built from parts at run time; `Canonical`.
2. `test/personal/search.go`: `Readings(bytes)` — every decoding of §6.6, again on each result until nothing new
   comes, with a bound of depth that T-2086 states — and `Search(output, values)`. T-2086 first: each decoder
   alone, nested, base64 at the three offsets, gzip around JSON.
3. `test/personal/tables.go`: the places Q and C, the places P, and the outputs, as data; each output with its
   control, its leak and whether the leak is sent or written into the collected bytes. T-R190.
4. `test/personal/scenario.go`: `PlantDirect`, for two tenants and two scopes each. It returns each success
   answer with the values that are its own.
5. `instance.Canaries` takes the search; **every harness that uses it starts its processes at level debug and
   with every trace sampled**.
6. T-2087 in `test/topology`, on the world of `split_canary_test.go:15`: outputs 1 to 8, 11, 12, 14, 17, 18.
   The report gives the time the search takes on the largest output.

**B3. Deletion and the move.** T-2083 on the model of `test/e2e/connection_deletion_test.go:34`; T-2084 on the
model of `test/cells/connections_test.go:147`. Both build their vault through the API. The list of the module's
tables is read from `Tables()`. **Expected to pass**: rule 21.

**B4. The drill.** `test/drill/personal.go` as `broker.go`; `assertPersonal` as the ninth point of
`assertRestored`. T-2085 with the points of §6.5; point 3 as part A found it can be proved, or reported as not
proved. T-2091: for personal values each backup is restored and every column searched; the dump is read through
`pg_restore`; the server of the drill logs every statement with its parameters at full length, and its log and
`pg_stat_statements` are searched. The scope name and the person's identifier are searched apart: found in
their two columns and nowhere else. **Expected to pass**: rule 21.

## Part C1 — The two kinds

Tests first, committed alone: T-2076 and T-2077. Then `internal/modules/pseudonymization/export.go` with the two
kinds of §6.1; `module.go:52` returns a copy of the list; `make generate` writes the schema. The fake of the
writer's tests and the three tests that list the files of an export gain the two. `tenant-export.md` gains the
two rows and the four sentences of §6.10.

## Part C2 — The vault on request

§6.2 is the design. Tests first (T-2078 to T-2082, T-R192; §12), seen red. Then: the kernel member and the
condition of the writer; the permission; the streamed `POST` in the generator and the client; the operation and
its schemas; the store's piece; the handler; the three kinds; the flag; the rows of the canary for the operation
and for the output of the command; the documents.

## Part D — The two commands

**D1. `make budget`**, with its line in `make help`: a recipe that reads the one-minute load of
`/proc/loadavg` and stops over 0.3 unless `BUDGET_FORCE=1`, then runs five times, with
`PANDOKOS_TEST_BUDGET=enforce` and `-v`, the tests of the table of §6.9 that exist on the base (T-1899, T-1961,
T-2011, T-1962), and keeps the output of each run in `local/budget/`. No Go program, no parser, no test of its
own. Part H5 adds the tests of 16.4 for B-7 if part G found that they assert.

**D2. The live measure, without the product.**

- **The corpus.** `models_api.py` gets `--emit DIR`: with a part, `--start` and `--runs` it writes the cases as
  lines of JSON in clear (the messages, the tools, the people to declare, what a right answer holds) and calls
  nobody. `python3 models_api.py --check` still passes. Run with `--start 2000` for 600 cases of prose and 600
  of tools; `test/live/corpus/*.jsonl` and a `README.md` with the commands, the counts and the SHA-256 are
  committed. A test holds the digests. **The corpus is not changed after this commit.**
- **The sentence** of O-3, in Italian and in English, is one file of `test/live`; the guide for applications
  quotes it (part K) and a test compares.
- `test/live` without the tag: `corpus.go`, `judge.go` (altered, as §6.8 defines it, refused included),
  `ledger.go` (the reservation, the cap, and the refusal of a corpus over it, as `wire.py:29-55`), `report.go`.
- **The judge knows nothing of the product**: it finds a token by an expression of its own, with and without
  brackets, as `models_api.py:44-46` does, and never imports `token`.
- T-2096, first half: the judge on answers written by hand; the ledger at its cap, also with calls under way.

## Part E — Documents of the first pull request

The guide of the export (in C1). The guide of the deletion of a tenant: restore your texts before. The guide of
backups: the vault, the key version, the source for "erase again". The draft of the release page: the two
files, the permission a custom export role needs, the vault not in the export. The edits of
`pseudonymization.md` go to part K if 16.4a is not merged.

## Part F — Verification of 16.5a (an agent that wrote none of the parts)

- Every row of §7 of this pull request: the test exists, fails when the guarantee is removed (the agent removes
  it, sees the failure, puts it back), and passes.
- **The canary is seen to see**: three leaks made by a change of the product that is thrown away (a value in a
  debug log line, in a column, in an error body), each named by T-2087 with its output.
- `make check generate-check secrets`; the drill once, where Docker is; `BUDGET_FORCE=1 make budget` to its end.
- No non-test file changed under `internal/kernel`.
- §16 gets what was built and what differs from the design.

## Part G — Reading 16.4 as merged

One line each in the report: the tables 16.4 added and whether the eraser and the move part hold them; the five
codes and the headers as built; **the table of places of 16.4 §6.4 against Q-1 to Q-14 and C-1 to C-7**; what
the text export holds of the places C; whether a test asserts B-7 under `enforce`; where the audit row of a
stream is written. **A place without a row, or a row whose outcome differs, stops the part**: the corrected row
is proposed to the coordinator, and to the maintainer when it is a new place in clear, before H2 starts.

## Part H — The proof

**H1. The SDKs.** `test/fakeprovider`: the model `fake-tokens` for the three protocols, with its own test first.
Then the helpers of `test/sdk` build the gateway with the real port over the module and the fake recognizer, and
one protected account; T-2093, T-2094, T-2095. **Every assertion of today stays.** The cut at every position is
a loop over the positions of one token.

**H2. The canary, completed.** `PlantGateway`: for each row Q-1 to Q-13 and each operation where the place
exists, a K value and an N value, **with the outcome of the row asserted for each**: a token at the provider, a
refusal with nothing forwarded, or the value found in the places its row names and in no other. Both modes.
T-2087 gets outputs 9 and 10. T-2089: F-1 to F-7, each made from outside the product; `SIGQUIT` to a process in
the middle of a protected stream, and its dump searched; a replica killed in the middle of a stream, with what
§6.6 states asserted as it is. The second halves of T-2083 and T-2084.

**H3. Replicas and versions.** T-2088 in `test/replicas` on the world of `replicas_canary_test.go:16`; T-2090 in
`test/upgrade` on the scenario of `canary_test.go:15`.

**H4. The built images.** T-2092 in `test/compose` beside `recognizer_test.go`, in the group `image` of the job
`recognizer`.

**H5. The live measure through the product.** `test/live/live_test.go`, tag `live`: it starts the product, makes
a tenant with the two credentials from the environment, a policy and a protected account; declares the people of
each case; calls; keeps each answer with the product's report; judges at the end. `make live`. With
`PANDOKOS_LIVE_PROVIDER=fake` it runs against `fake-tokens` and is T-2096's second half.

## Part K — Documents of the second pull request

§6.10, item by item: "What is measured", "What the provider sees" with C-1 to C-7, the limit on audit, core
files and swap, the table of the recognizer, the guide for applications, ADR 0107, the tables of the canary from
`test/personal/tables.go`, the release draft with its section "Open: maintainer". The epic file: the row of the
open point on the export says "decided: on request (16.5, §6.2)", and nothing else changes.

**Written by part E for `pseudonymization.md`**, which 16.4 was changing. Add to section 9, "What erasure does, and
does not", as it is here:

> - **The vault is in the tenant export only on request.** Without `--with vault`, texts that hold tokens can be read
>   only while the tenant exists: restore them with `restoreTexts` before a deletion, or take the export with the vault
>   ([export guide](tenant-export.md#the-vault-on-request)). An export with the vault is a copy in clear that no erasure
>   reaches.
> - **A restored backup undoes the erasures made after it.** Erase again, from the list that your application keeps of
>   the erasures it asked for: the audit rows say when and in which scope, not who or what
>   ([backup and restore guide](backup-and-restore.md#5-after-a-restore)).
> - The key-encryption key version protects the values as it protects the credentials: a backup opens no value of the
>   vault once the version that wrapped its data key is destroyed.

**Written by part C2 for `pseudonymization.md`**, for the same reason. Add where the operations and the permissions
are listed, as it is here:

> - `exportVaultValues` (`POST .../pseudonymization/values/export`, permission `pseudonymization:export`, `owner` and
>   `tenant-admin` only) returns every token of the chosen scopes, or of all, with its value in clear, for the export of
>   a tenant ([export guide](tenant-export.md#the-vault-on-request)). It is audited before the values leave
>   (`pseudonymization.export`, tokens and counts), is not a use of an entry, and has no command of its own.

Also: the counts "twelve operations" and "three permissions" of that document become thirteen and four.

## Part L — Verification and the closing run (an agent that wrote none of the parts)

- The table of R7 (§12), row by row: each test exists under its identifier and passes; each "open: maintainer"
  is in §16 and in the release draft.
- The canary in every suite; one leak made in the product and thrown away in each of the suites of H2, H3, H4.
- PSN-11 against the guide, sentence by sentence, by reading.
- The whole suite; the jobs of CI named in §13. **Not `make live`.**
- §16: what was built, what differs. `status: done`; the epic stays `in-progress`.

## Part M — The maintainer

§6.11. The two commands:

```
ANTHROPIC_API_KEY=… OPENAI_API_KEY=… make live PRICE_ANTHROPIC="IN OUT" PRICE_OPENAI="IN OUT"
make db-up && make image && make recognizer-image && make budget      # on the reference server
```
