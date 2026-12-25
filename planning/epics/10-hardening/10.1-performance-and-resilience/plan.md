# Sprint 10.1 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. Where the two disagree, sprint.md wins and the disagreement is reported.
- One branch, `sprint/hardening-s1`, made by the orchestrator from `epic/hardening` **after sprint 10.4 is merged there**.
- Each part is done by one agent that reads sprint.md, this file down to "Environment", its own part and the rules, and nothing
  of an earlier conversation.

**The parts.** Lines are written by hand, tests included: an estimate to split the work.

| Part | What | Priority | Size | Needs | Beside |
|---|---|---|---|---|---|
| A | Reading the base after 10.4; the numbers | must | small: reads | 10.4 merged | |
| B | The harness: `hist`, `mock`, `drive`, `report`, the program, `load-smoke` | must | large: 1,300 lines | A | C, D, E, F |
| C | The failure suite, first half: PostgreSQL; **F-1** | must | large: 900 lines | A | B, E, F |
| D | The failure suite, second half: the other dependencies | must | large: 900 lines | the harness of C, merged first | B, E, F |
| E | F-3, the scan of plain letters | should | small: 200 lines | A | B, C, D, F |
| F | F-4, the script for event sequences; the restore failures | should | medium: 450 lines | A | B, C, D, E |
| G | The installation that is measured, the profile build; the experiments X-1 to X-7 as code | must | medium: 700 lines | B, C | D, E, F |
| H | X-8 to X-13 as code | must for X-8 and X-9, else should | medium: 600 lines | G | I |
| I | The large data: seeds, X-14 to X-17; the coulds | should, could | medium: 700 lines | G | H |
| J | **Run 1**: X-1 to X-13, alone on the machine | must | runs, 1 h 30 min | G, H, and E merged after its "before" (see J) | **nothing** |
| K | F-2, and what the rule of §9 promotes | must be decided | medium: 350 lines, and runs | J | I (code only, no runs) |
| L | **Run 2**: X-14 to X-18, X-2 and X-8 again; the coulds if there is time | should | runs, 2 h | K, I | **nothing** |
| M | The documents and the CI | must | medium: documents | D, F, J, K, L | |
| N | Verification, by an agent that wrote none of the parts | must | reads and runs, writes §18 | all | |

**Order for one night.** A. Then B, C, E and F at once, with no shared file; D when the harness of C is in. G, then H and I at once.
**J alone.** K. **L alone.** M, N. If time is short, the cut is in this order: X-21, X-20, X-19, X-18, X-17, X-13, X-10. Parts B, C, D, G, J, M and N are never cut.

**Measures run alone.** During J, L and the measures of K no other agent compiles, tests or lints, and the test databases
(`make db-up`, `make valkey-up`) are idle. The orchestrator says when the machine is free, and the agent checks `/proc/loadavg`.

## Rules for the implementer

1. **Commits**: `git commit -s` with the identity and signature that the repository has. No other trailer. No tool, model or
   session is named in a commit, a document or a comment. No push, pull request, tag, new branch or checkout of another branch. Never `main`.
2. **Tests first.** A test that shows a defect is committed with its correction, and the report quotes how it failed before.
3. **A gap is a question.** What the design does not say about something that a user sees goes back to the orchestrator, not into the code.
4. **No test is weakened, skipped or deleted** to make it pass.
5. **Secrets.** No line that the secret scan reports, fixtures included, in any commit; values are made at run time. `make secrets` before each
   commit that adds a fixture. An entry in `.gitleaks.toml` is not a correction.
6. Simple English, short sentences. **No label of the design in code**: not `F-1`, `X-8` or `FM-3` in an identifier, a comment or a file name. The
   experiments have names in words (`added-latency`, `streams`), and the table of `test/load/README.md` maps them.
7. **Figures.** Only from a run on a machine that did nothing else. Never estimated, rounded in favour, or copied by hand: `load report`
   prints them. A figure of a loaded machine goes nowhere. A run that failed is reported with its failure.
8. **A criterion is not edited after a run**, also when it looks wrong: it is reported.
9. **A finding is reported before it is corrected.** The rule of §9 decides what may be corrected. A call forwarded without
   verification stops the part, and goes to the orchestrator at once.
10. Nothing of a tenant, key or content in a log, a report or an error.
11. No new dependency in `go.mod`. No migration, configuration key, instrument, log line or API operation.
12. Temporary files in the scratchpad that the orchestrator names, never in the repository; reports of runs in `local/load/`, which is not in git.
13. Stop only the processes and containers that you started, by their identifier or their Compose project.
14. Before a part closes: `make check generate-check secrets`, the tests of the packages touched with `-race`, and the linter
    of the environment. The report says what was run, what was not and why, with the output of what failed.

## Environment

- Databases: `make db-up`, `make valkey-up`; then `set -a; . local/testdb/env; . local/testvalkey/env; set +a` before `go test`. If Docker is not
  running, start `dockerd` in the background.
- Linter: `/root/lint/golangci-lint`, not the one in `PATH`.
- `docker build` of the product may fail here behind the proxy of the sandbox. Do not change the Dockerfile: the binary is enough, and CI builds the image.
- 4 shared CPUs, 15 GB, about 53 GB free, 20,000 descriptors for a process. `free -m` and `df -h` before a seed.
- A command in the foreground is limited to 10 minutes: runs go to the background with a log, and are polled.
- Filter the output of tests: `grep -E '^(---|FAIL|ok|panic)' | head -100`.

---

## Part A — Reading the base (must; small)

No file changes, but for the numbers in sprint.md if they are taken.

1. The numbers T-2300 to T-2349, T-R230 to T-R239 and the next ADR are free. If not: propose the next block, and change it in both documents.
2. What 10.4 did to `internal/kernel/authn` (the reads named in part C), `test/fixture`, `test/replicas`, `test/drill` and the ledger. Give the list of the
   reads of the request path as they are now, with file and line: virtual key, organization key, token (issuer, account, organization), provider credential, data key, connection.
3. For each "exists" of the matrix (§8.2): open the test and confirm that it holds the expected behaviour of its row. Say which do not: they
   become new cases of C or D. Look closely at FM-7, FM-14, FM-19 and FM-24 (does it hold an organization's ceiling?).
4. The marks of this sprint in the documents: `grep -rnE "10\.1" docs planning README.md`. Give the list to part M.

**Closes when** the report has the four answers. About 30 minutes.

## Part B — The harness (must; large)

Files: `test/load/hist/`, `test/load/mock/`, `test/load/drive/`, `test/load/report/`, `test/load/cmd/load/main.go`, `test/load/smoke_test.go`
(build tag `loadsmoke`), `test/load/README.md` (short: what each command does, and the table of names), `Makefile` (`load-smoke`), `.gitignore` only if `local/` does not cover `local/load/`.

1. **`hist`** (T-2300). Log-linear: buckets of 1% from 1 µs to 10 min, fixed array of `int64`, `Record`, `Merge`, `Quantile`, `Count`, `Max`; JSON as the pairs of
   index and count that are not zero. `Record` allocates nothing and is used by one goroutine; each worker of the driver has its own.
2. **`mock`** (T-2302). `POST /v1/chat/completions` and `POST /v1/messages`, whole and streamed. The behaviour is in flags of the program, never in the request: time
   before the answer, time before the first event, period, number of events, size. An answer has its normal members, with the usage, and carries in its **text**
   `kept=<nanoseconds>` for a whole answer and `at=<monotonic nanoseconds>` for an event (padded to the size). The clock is `CLOCK_MONOTONIC` through
   `syscall`, so that two processes of one host share it. The schedule of a stream is absolute from the first event. It counts requests, streams open
   and events, on `GET /stats`; it stores nothing.
   Also a plain `POST /api` that answers JSON after the same time (the external API of a brokered call), and `GET /healthz`.
3. **`drive`** (T-2301). Arrivals: exponential gaps from `math/rand/v2` with a fixed seed, all drawn before the start. Start: sleep until 1 ms before, then `runtime.Gosched` in a
   loop. A slot for each call is not needed: a goroutine for each. Transport: no proxy, HTTP/1.1, no limit of connections, idle connections kept as many as the peak,
   no compression. Times as §6.2. Streams are read event by event with a reusable buffer. Modes: `calls` (rate, duration, warm-up, whole answers)
   and `streams` (number, ramp, plateau). Targets are a file of URL, headers and body for each caller, read once and never printed. Failures by kind: status, code of the error, connection, cut, timeout, late start (over 1 ms).
4. **`report`** (T-2304). §6.5. `machine` reads `/proc/cpuinfo`, `/proc/loadavg`, `/proc/stat` (steal), `/proc/meminfo`; process CPU and memory from `/proc/<pid>/stat` and `status`.
   `load report <files>` prints Markdown tables and merges runs of one experiment. Exit 1 when a run had failures that the experiment does not expect.
5. **The smoke test** (T-2303): build the binary with `test/instance`, a tenant with `test/fixture`, an account on the mock (`providers` with a private host, as the end-to-end tests do), direct and through. The counts:
   driver = mock = rows of the ledger. No assertion of time. The canaries are not in the report.

Verify: `go test -race ./test/load/...`; `make load-smoke` twice; `go vet -tags loadsmoke ./test/load/...`. Time of `make load-smoke` under 60 s without the build.
Then one direct run of 500 a second for 10 s, given in the report as a check of the tool and not as a figure: p99 of the waiting should be near 2 ms on a quiet machine.

## Part C — PostgreSQL fails, and the bound of the reads (must; large)

Files: `test/failures/world.go` and `postgres_test.go` (tag `failures`), `Makefile` (`test-failures`: `go test -tags failures -count=1 -timeout 15m ./test/failures/...`);
`internal/kernel/authn/authn.go`, `authn/tokens.go`, `internal/modules/llmgateway/credentials/opener.go`, `internal/kernel/vault` (the data key read), the credential read of `internal/modules/credentialbroker`, each only where part A named a read.

1. **The world**: a database (`test/dbtest`), the proxy of `test/valkeytest` in front, the built binary (`test/instance`) with short cache lifetimes, a tenant, a second one, an organization with its key, a provider that counts and
   checks what it received (`test/fakeprovider` is right here: few calls). A caller that works in a loop and keeps status, code, `Retry-After` and duration of each call, **with a client timeout of 30 s, whose expiry is a failure of the test**.
   A function that runs the five steps of §8.1 and the six assertions, so that a row is a table entry.
2. **T-2311 first.** 20 callers, principal and credential lifetime 1 s, then `Stall`. It must fail before the correction: quote it.
3. **F-1, as amended in sprint.md ("Amendments after the reading of the base", A-1 to A-5), which wins over this step.** One constant of 5 s, in one place that the packages can import without a cycle (`internal/kernel/store` is the natural one, as `store.LookupTimeout`), and one helper that gives the context and the cancel. It wraps **the whole
   read** (the wait for a connection included), at the callers named by part A. Not in `store.run`, not in the counter loads, not in the catalogue or rule loads, which have their bounds.
   - A deadline of the helper is "unavailable" (`store.IsUnavailable` holds for `context.DeadlineExceeded` already: check that the wrapped error reaches it) and becomes `503 unavailable` with `Retry-After`.
   - The caller's own cancellation stays what it is today: check the parent context, as the code does now.
   - A read that is shared by several calls (if part A found one) must not take the deadline of one of them.
   - A protected call has 20 s of its own: its reads keep that bound.
4. **T-2320** with a store that never answers (a pool with one connection held; a listener that accepts and says nothing), for each read. **T-2321** with a row locked by another session.
5. **T-2310, T-2312.** For the administration: a write refused in the middle leaves no row and `pandokos audit verify` passes.
6. FM-28 with the binary is in part D.

Verify: `make test-failures` ten times in a row; the suites of `authn`, `credentials`, `vault`, `gateway` with `-race`; `test/isolation`. **Security review**: the diff of F-1 is read by the orchestrator's reviewer before it is merged.

## Part D — The other dependencies fail (must; large)

Files: `test/failures/{counters,keyservice,issuer,collector,provider,recognizer,brokered}_test.go`; nothing of the product, unless the rule of §9 holds.

T-2313 to T-2319, as the rows of §8.2 say, on the world of part C. What helps:

- Valkey: `test/valkeytest`, silent and slow (`Delay` over the timeout and under it).
- Key service: `internal/kernel/vault/transittest` (or the fake that `test/e2e/transit_test.go` uses), behind the proxy.
- Identity provider: `test/fakeidp`, behind the proxy, `tokens.jwks.max_stale` short; a process started while it is silent answers `503`, never `401`.
- Collector: `test/otlptest` behind `Delay`; the queue of spans small, 100 calls a second for 5 s; every call `200`, spans dropped and counted.
- Provider: the proxy in front of `test/fakeprovider`; `limits.max_request_duration` of 3 s for the silent case; the cut after the third event of a stream, and the row of the ledger with what the reference says.
- Recognizer: the fake of `test/pseudonymization`, behind the proxy; stopped, silent, slow. For the slow case: calls of an account without a policy go on, and the calls after the end are served.
- External API: the mock server of the package `call`'s tests, or `httptest`, behind the proxy; `credential-broker.call.timeout` 2 s, `max_concurrent_per_tenant` 2: two calls hang, a third of the tenant is refused as documented, one of another tenant passes, and after the timeouts the first tenant's share is free.

**When what happens is not the "expected"**: stop the row, write what you saw, go on with the others, report. Then the orchestrator decides between code and text.

Verify: `make test-failures` ten times in a row, its duration (with part C at most 4 minutes); `make check`.

## Part E — The scan of plain letters (should; small)

Files: `internal/modules/pseudonymization/canon/` and `detect/` (the file of `alphabet` and the file of `fold`), their tests.

1. Keep the old functions in the test files as the reference. T-2324: every character below U+3000, and 10⁵ random texts of ASCII, accented letters, combining marks, full-width digits, homoglyphs, percent and escape sequences: the same output, positions included.
2. A short way at the head of each function for a character under U+0080, from a table of 128 entries made once at `init` **by the old function**, so that it cannot differ. Not in the search of values: the work must not depend on whether something matched.
3. A benchmark before and after, `-count=6`, for texts of 200 and 20,000 characters with six kinds, and with 20 expressions and 2,000 terms. The design's probe saw 2.6 to 0.8 ms and 4.7 to 3.2 ms. Under 20% on both: the change is dropped, and said.
4. **Do not merge before the "before" run of X-7 in part J**, or keep the commit apart so that J can build the tree without it.

Verify: `go test -race ./internal/modules/pseudonymization/...`; the fuzz targets of the two packages 60 s each; the canary of `test/personal`.

## Part F — After and during a restore (should; medium)

Files: `deploy/postgres/advance-event-sequences.sql`, `docs/operations/backup-and-restore.md` (step 5.f and the list of the scripts), `test/drill/` (T-2326), a database test beside the other scripts' tests (T-2325), the place where the scripts of `deploy/postgres` are listed or packed (`grep -rn recover-lost-kek`).

1. **The script**, in the style of `recover-lost-kek.sql`: `psql -v advance=<n> -f …`, 1,000,000,000 when not given; refuses less than 1. One transaction; raises `last_seq` of `outbox_stream`, `platform_outbox_stream`, `organization_outbox_stream`, all three
   and only them; prints how many rows of each. A tenant without a row of stream had no event that a puller could have: check how the first event makes the row, and make the row when that is not so.
   Before writing, look for what assumes that numbers have no hole: the relay (`outbox_relay_claim`, its cursor), `event export --after`, the count of what a destination lacks, retention, the export and the move of a tenant. **If one does, stop and report.**
2. **Step 5.f**: the script is run before `serve`, after the checks; what a puller sees (a hole, then the new events); what stays (events of the time between are lost, a destination gets again what it had, with other identifiers). The advice to reset cursors stays for who does not run it.
3. **The drill**: in case S2, a cursor kept outside before the "loss", the script, a new event: `event export --after <cursor>` gives it. The existing test of events after a restore, which shows the reissue without the script, stays.
4. **R2 and R3** (§8.3) as two cases. For R3, the guide's own command and its check, on an archive cut at 60%.

Verify: `make test-drill` once here (Docker is needed; about 10 to 20 minutes), its duration before and after: at most 2 minutes more.

## Part G — The installation that is measured, and the first experiments (must; medium)

Files: `test/load/compose.yaml`, `up.sh`, `down.sh` (as `test/db`: the images by the same digests, the passwords made at run time in `local/load/`), `test/load/experiments_test.go` and one file for each group (tag `load`), `cmd/pandokos/profile.go` (tag `profile`), `Makefile` (`load-up`, `load-down`, `load`), `test/repo` (T-R232).

1. **The services** of §6.4, with their own Compose project and ports. PostgreSQL in a named volume, never in memory, with `fsync=on`, `synchronous_commit=on`, `full_page_writes=on`: `up.sh` reads the three settings back and stops if one is off. `down.sh` removes the volume.
   `test/dbtest` takes its address from the environment: point it to this database (`local/load/env`), so that the fixtures work unchanged.
2. **The runner**: starts mock, Pandokos and driver, each with `taskset` when it is there (Pandokos 0,1; the rest, and the containers by `cpuset`, 2,3), warms up, runs direct then through, three times, writes the reports. `X=` chooses. It refuses over a load of 0.5, unless `FORCE=1`.
3. **The profile build**: with the tag, `SIGUSR2` starts a CPU profile of 20 s and then writes the heap, in the directory of an environment variable; without the variable it does nothing. T-R232.
4. **X-1 to X-7** as §7.1. Names: `harness`, `added-latency`, `limits`, `streams`, `organization`, `brokered-call`, `protected-call`. For X-3 "the nine limits of the guide" are those of `docs/operations/limits.md` §17. For X-7 the policy and the texts are those of `test/pseudonymization/budget_db_test.go`,
   and the recognizer is a server with a fixed time of 40 ms.
5. Prove each experiment with a short form (`SHORT=1`: 5 s, one run, 200 streams), which says "short: not a figure" on its report.

Verify: `make load-up`, `make load SHORT=1`, `make load-down`, nothing left in `docker ps -a` and `docker volume ls`.

## Part H — Many tenants and several instances (must X-8, X-9; should X-10 to X-13; medium)

Files: `test/load/` (one file for each experiment), a helper that makes tenants in SQL.

- **Tenants in SQL**: 1,000 to 10,000, with one key each, made by the functions of the product that make a key and its hash (called from Go, inserted with `COPY`), an account of the mock's provider and its credential. The credential is sealed for the tenant: call the product's own function for each, or let one organization own the
  account and assign it, if that is a supported shape: read `test/fixture` first. The keys live in memory and in the driver's file under `local/load/`, removed after the run.
- **X-8**: also behind the proxy of `test/valkeytest` with a delay of 1 ms, and measure what one packet costs with it: write the measured round trip, not the nominal one. It reads `pandokos_ledger_*` before and after, and the age of the oldest record every second.
- **X-9**: three processes, PgBouncer, one Valkey. The rule of a tenant with a known limit, for the sum of admitted calls. The memory: `INFO memory` and `used_memory` with 0, 1,000 and 10,000 active tenants.
- **X-10** with `test/fakeidp` and the certificates of `test/sdk/bound_token_test.go`; **X-11** with the `transit` fake behind `Delay`; **X-12** counts the lookups from `pg_stat_statements` or from the count of transactions, before and after; **X-13** with split roles.

Verify: each in its short form.

## Part I — The large data (should, coulds; medium)

Files: `test/load/seed/*.sql`, `test/load/data_test.go` (tag `load`), `Makefile` (`load-data`).

- **The seed**: `INSERT … SELECT generate_series` in chunks of 10⁵, `session_replication_role = replica` when the events are not measured, spread over 12 months of partitions (made first by the product's function), then `ANALYZE`. 10⁷ rows were 41 s for each 10⁶ in a probe, and 6 GB. `test/drill` has a working statement to start from.
- **The limit of time** of each experiment (§7.3) is a context: over it, the experiment stops, records "more than n minutes", cleans and goes on.
- **X-14**: rollup by the product's worker, not by calling SQL; the reports by the API, 20 times each, with `EXPLAIN (ANALYZE, BUFFERS)` of the slowest kept in `local/load/`; the deletion by the API with the worker running, and the driver on another tenant at 100 a second beside it.
- **X-16b**: 49 fast receivers and one of 5 s; 20 events a second for each tenant for 3 minutes; the age of the oldest event not delivered, for each tenant.
- **X-17**: administration calls that write one audit row each. The re-seal is the function used after a change of the chain: find it and its caller first; if a re-seal is now only a migration, measure the function on 10⁵ rows in a transaction rolled back.
- **X-19 to X-21** (could): only if the shoulds are done; each is a file of its own.

Verify: every experiment with 10⁵ rows, here and now, beside no measure.

## Part J — Run 1 (must; alone on the machine)

No code, but for a defect of the harness, in its own commit. The orchestrator stops the other agents first.

1. `make load-up`; load under 0.5 for a minute; the commit and a clean tree written down.
2. X-1. If its criterion fails, the highest rate at which it holds is the limit of what follows, and that is reported.
3. X-2 to X-6, X-7 **without F-3**, X-8 to X-13, in this order. After each: failures, spread of the three p99, stolen time. A spread over 2: one more set, and both are kept.
4. Profiles (the tag `profile`), in separate runs whose times are not published: X-2 at 1,000 a second, X-4 at 5,000 and 20 events, X-7 with the large policy, X-8.
5. Merge E, X-7 again.
6. `make load-down`.

**The report**: the tables as `load report` prints them; for each criterion met or missed; the first ten entries of each profile; what the rule of §9 suggests, each with its figure. No interpretation beyond what the figure shows.

## Part K — What the figures ask for (must be decided; medium)

1. **F-2**, in `internal/modules/llmgateway/ledger/writer.go`. T-2322 first, with a fake sink: a model that says, for random batches and random answers of the sink, which records are settled, rejected or still queued.
   - The groups of a batch are given to at most four goroutines; `flush` waits for all of them. Then the results are applied by the loop's own goroutine, in the order of the groups: `settled`, counts, `reject`, `succeeded` and the wait stay in one goroutine, without a lock.
   - A group that finds no database: no new group is started, those that run end, what they wrote is settled. The search of the record that the database refuses is inside the group's goroutine.
   - The closing (`Close`, its context) and the retry with the same identifiers keep their tests unchanged.
   - Four is a constant. The pool of the role `gateway` has 10. With one group, no goroutine is started.
   - T-2323; then X-8 in both setups and X-2, before and after, **alone on the machine**. Keep or drop as §9 says. When dropped: the figures and the text of the proposal, no code.
2. **What else the rule promotes**, at most two, chosen by the orchestrator from J's report: each in its own commit, with its test and the two figures. The three proposals of §9 are not to be built.
3. The texts of the proposals of issues: title, the figure, what it would change, what it would risk. For §18.

Verify: `go test -race ./internal/modules/llmgateway/...`, `test/replicas`, `test/upgrade` if it runs here.

## Part L — Run 2 (should; alone on the machine)

1. If K changed the product: X-2, X-4 at 5,000, X-8 again on the final tree. **The published figures of these are the ones of the final tree.**
2. X-14 to X-17 (`make load-data`), `df -h` before each seed, the volume dropped after.
3. X-18: `PANDOKOS_DRILL_LEDGER_ROWS=1000000 PANDOKOS_DRILL_REPORT=… go test -tags drill -run TestRestoreLogical ./test/drill/`.
4. The coulds, in the order X-19, X-20, X-21, while there is time.

The report as in J. An experiment not run is named with the reason.

## Part M — The documents and the CI (must; medium)

1. `docs/operations/performance.md` (§6.6), linked from the index of the guides. The first paragraph says what the machine is. T-R230.
2. The decision record (the number of part A): D-1 to D-4, D-6 and D-8 in one page, with what was refused.
3. `docs/requirements/README.md`: the row GW-17 with the rates of D-2 and D-3, and a revised value if a target was missed, with the reason beside it. Its mark in the coverage table.
4. `docs/reference/failure-behaviour.md`: the new and corrected rows of §8.2 (FM-3, FM-5, FM-17, FM-18, FM-21, FM-25 to FM-27), the tests cited; the sentence that names this sprint. T-R80 and T-R231 pass.
5. The list of part A: `limits.md`, `replicas.md`, `events.md`, `backup-and-restore.md`, `pseudonymization.md`: a figure with its experiment, or "not measured" with the reason. The two notes of §11 in the draft of the release notes, if the repository has one for 1.0.
6. `.github/workflows/ci.yml`: in the job `sentinel`, after its test: start Valkey as the other jobs do, `make load-smoke`, `make test-failures`; the timeout of the job from 15 to 22 minutes. **No new job, and the name stays.** T-R233. CONTRIBUTING: the two targets in its list.
7. `make check generate-check secrets`; every relative link opens.

## Part N — Verification (must)

By an agent that wrote none of the parts. It reads sprint.md, the diff of the branch, and:

1. Checks each row of §4.2, §8.2, §14 and §15 against what is there; every test of §14 exists, and fails when what it proves is taken out (try F-1, F-2 if kept, F-4).
2. Takes three figures of `performance.md` at random back to their report in `local/load/`, and runs X-2 at 500 a second again, alone: within a factor of 2, or it reports.
3. Looks for what must not be there: a profile endpoint, a new key, a label of the design in code, a secret in a file, the name of a tool in a commit (`git log epic/hardening..`).
4. `make check generate-check secrets test`, `make test-failures`, `make load-smoke`, `make test-drill`.
5. Writes §18 of sprint.md: the runs, the corrections with their figures, the proposals, what was not done; sets `status: done`; proposes the lines for `decisions.md` and the changes to the sprints that follow (§16).

Findings go back to the author of the part, until there are none.
