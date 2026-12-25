---
id: SPRINT-10.1
title: Performance and resilience
epic: EPIC-10
release: v1.0
status: in-progress
design: proposed 2026-12-25
---

# Sprint 10.1 — Performance and resilience

- Epic: [10 — Hardening](../epic.md), section 10.1. Decisions of the epic: [decisions.md](../decisions.md).
- Implementation plan: [plan.md](plan.md). "§n" refers to this document.
- Runs **after sprint 10.4**, on its result. Nothing here uses `trusted_issuer`, `subject_mapping`,
  `platform_issuer_tenant`, `platform_limit_rule`, `tenancy.pinned_tenant` or `tenant_claim`. Read at commit `5c6c8b1`,
  before 10.4: file names and lines are checked again by part A of the plan.
- Risk class: **high** for one correction (a bound on the reads of the request path, §9 F-1), **medium** for the ledger
  writer (F-2), **low** for the rest: test code, measures, documents, one script for operators.
- Records: one new decision record, "Performance: what is promised, how it is measured, and on what".
- No migration, API operation, permission, configuration key, instrument or log line is added.

## 1. Outcome

- **`make load` measures one installation in a way others can repeat**: a mock provider, a driver with open-loop arrivals,
  complete histograms, and a JSON report that names the machine. The same program drives an installation on other hosts.
- **GW-17 is answered with figures**: `docs/operations/performance.md` states each target as met, missed or revised, for a named
  machine, with what was not measured.
- **Each dependency of the product fails in a suite**, against the built binary, in every mode that a network has
  (refused, cut, silent, slow), and the answer is the one of the [failure reference](../../../../docs/reference/failure-behaviour.md).
- **What the closed sprints left to this one has an answer**: a figure, a correction, or "not done" with its reason (§4.2).
- **What was found while designing is corrected**: a call that waits without bound when PostgreSQL goes silent (F-1),
  and a ledger writer that writes one tenant at a time (F-2, if X-8 confirms that it is worth it).

## 2. Scope

Priorities: **must** (the sprint is not done without it), **should** (done unless the night ends; if not, it is listed in §18),
**could** (only when every must and should is done).

| Item | Priority |
|---|---|
| The harness and its report (§6), `make load`, its smoke test in CI | must |
| Added latency and streams, plain and with limits (X-1 to X-4); the organization level (X-5) | must |
| The two modules: brokered call (X-6), protected call (X-7) | must |
| Several tenants and the ledger writer (X-8); three replicas and one Valkey (X-9) | must |
| The failure suite for every dependency (§8) and the corrected reference | must |
| F-1; F-2 by the rule of §9 | must |
| Certificate binding (X-10), key service latency (X-11), cold start and misses (X-12), counter loads (X-13) | should |
| Large data: ledger, reports, deletion (X-14); events and relay (X-15, X-16); audit (X-17) | should |
| F-3 (scan of a protected text), F-4 (the script for event sequences after a restore) | should |
| Failures during a restore (§8.3); restore of 10⁶ rows (X-18) | should |
| Refusals under a retry storm (X-19); organization move (X-20); rotation over 10⁴ tenants (X-21) | could |
| Restore of 10⁷ rows; retention over 10⁷ events | could |

**Not in scope, said so that nobody looks for it:**

- **Figures of Kubernetes and of the autoscaler.** The only machine is one sandbox of 4 shared CPUs. A `kind` cluster on it would
  measure the machine. What is documented is what an instance does with a stated number of CPUs, and that the autoscaler's
  signal is the maintainer's to tune. The behaviour of the chart is already tested in `kind`.
- **A reference server.** None exists. Nothing here is called a reference figure.
- **The coverage of the recognizer and its speed**: published with v0.7. `make budget` on a quiet machine stays the maintainer's.
- **A log of events partitioned by day**, claims in several passes at once, a cache of compiled policies, fewer
  round trips for each transaction: proposed with their figures if a figure asks for them (§9), not built.
- **Real providers.** Latency to a provider is not Pandokos's; the mock answers after a fixed time.

## 3. Requirements

> **GW-17** — Performance targets are stated, measured and published: latency added by the proxy, concurrent streams per
> instance, memory. Initial targets, to be validated: added latency p50 ≤ 5 ms and p99 ≤ 20 ms; 5,000 concurrent
> streams per instance.

> **OPS-11** — Behaviour on failure of each dependency is defined. If authorization or the credential cannot be verified
> the request is not forwarded.

> **R8** — Published performance figures meet the targets or the targets are revised, and the load tests and the failure
> injection cover the organization level and the three modules; …

| ID | How it is met |
|---|---|
| GW-17 | X-1 to X-9, the guide of §6.6 |
| OPS-11 | §8; T-R80 already checks that the reference cites what exists, T-R231 that every dependency has every mode |
| R8, first sentence | organization: X-5, FM-4, FM-24; `llm-gateway`: X-2 to X-5; `credential-broker`: X-6, FM-25 to FM-27; `pseudonymization`: X-7, FM-20 to FM-23 |

## 4. What exists

### 4.1 Building blocks

| Piece | State |
|---|---|
| `test/fakeprovider` | Functional. It keeps every request in memory and has no steady rate: **not** usable under load. The mock of §6.1 is a new, small program |
| `test/traffic` | **Closed loop** (a client waits for its answer before the next call): right for the upgrade, wrong for latency |
| `test/instance`, `test/fixture`, `test/dbtest` | Build and start the binary, make tenants, seed: used as they are |
| `test/valkeytest.Proxy` | A TCP proxy with the modes pass, refuse, cut, stall and delay, to any address: used for every dependency |
| `test/replicas` | Three processes and one Valkey: the model of X-9 |
| `test/drill` | Its data set is sized by `PANDOKOS_DRILL_LEDGER_ROWS`: X-18 needs no new code |
| The test database (`test/db`) | `fsync=off`, data in memory, no durable commit: **no figure of a write may come from it** (D-5) |
| `make bench`, `make budget` | Stay. `make load` does not replace them |
| Profiles | The product has no profile endpoint, and gets none (D-8) |

### 4.2 What the closed sprints left here

| Left by | What | Answer |
|---|---|---|
| 1.3 R-5 | Misses of the key lookup without single-flight | measured, X-12; corrected only by the rule of §9 |
| 3.2 O-12, 8.1 | The ledger writes one transaction for each tenant | measured, X-8; corrected by F-2 if X-8 shows the gain |
| 5.2, 6.1 | 105 allocations of the budget path, 204 to 409 with the shared store; allocations of the metrics | measured as time and CPU of a request, X-3; not reduced: 2 ms of target are not made of it (§4.3) |
| 6.2 | The seal trigger under concurrent administration; `rejected_limit` rows in a retry storm; rollup and reports on a year of data | X-17; X-19 (could); X-14 |
| 6.3 | The statement trigger on the insert path; deletion of a tenant with 10⁷ rows; a re-seal of 10⁵ rows; rotation over 10⁴ tenants | X-8 (the trigger is in every insert) and X-15; X-14; X-17; X-21 (could) |
| 6.4 | Concurrent writers of one tenant; 10⁷ events with retention; the claim over 10⁴ destinations; a receiver slower than the traffic | X-15, X-16 |
| 8.1 | Requests per second with three replicas; memory of Valkey against the formula | X-9 |
| 8.2 | A counter load through the worker; counters without a worker for an hour; requests per second on Kubernetes | X-13; not done: an hour of one state, whose growth (1,440 fields a day for each counter) is known by construction; not done, §2 |
| 8.3 | The cost of a move for each size of ledger | X-20 (could) |
| 8.4 | The cost of the certificate binding | X-10 |
| 12.1 | Latency of a remote key service | X-11 |
| 12.3 | Restore figures at scale; failures during a restore; a script for the event sequences (O-3) | X-18; §8.3; F-4 |
| 16.x | The policy over its budget (3.4 and 10 ms against 1 and 3); direct protect 18 to 36 ms against 10 | X-7; F-3 |
| failure reference | No row for the external API of a brokered call; none for a slow recognizer; none for a silent database | §8, FM-25 to FM-27, FM-21, FM-3 |

### 4.3 Probes made while designing

**These are probes, not figures to publish.** One run each, on 2026-12-25, in the sandbox (4 shared CPUs of an Intel Xeon at 2.30 GHz,
15 GB), driver, mock, database and Pandokos on the same host, another agent working on it, the test database with
`fsync=off`, no CPU reserved. "Waiting" is the time from the moment a call was due to the last byte, less the time the mock kept it.

| Probe | Direct to the mock | Through Pandokos |
|---|---|---|
| 100 calls a second, one tenant, 2 KB of request, no limit | p50 1.02 ms, p99 1.76 ms | p50 1.61, p99 3.39 |
| 500 a second | 0.89 / 1.58 | 1.17 / 3.52 |
| 1,000 a second | 0.72 / 1.53 | 1.08 / 5.28 |
| 2,000 a second | 0.69 / 1.56 | 1.18 / 12.63, on 1.0 CPU |
| 500 a second, 20 tenants with two rate limits in memory | 0.87 / 1.54 | 1.17 / 3.86 |
| 5,000 streams, 5 events a second each (25,000 a second), delay of an event | 0.09 / 0.64 | 0.34 / 2.94, on 0.71 CPU, 494 MB |
| 1,000 streams, 20 events a second each (20,000 a second) | 0.16 / 1.72 | 1.11 / 5.31, on 0.47 CPU |
| 5,000 streams, 20 events a second each (100,000 a second) | 0.18 / 17.6 | **40.9 / 263**, on 1.4 CPU, 547 MB |

What they say:

- **The latency target looks met with room.** No call failed. The direct run already costs about a millisecond at the start of a
  call: the timer of the driver wakes late (§6.2).
- **5,000 streams are held**, none lost, at about 100 KB each. The rate of events is what costs: 100,000 events a second
  needed the whole machine, of which the driver and the mock took more than Pandokos. So the target needs a rate beside it (D-3).
- **A silent database blocks calls (F-1).** Behind a proxy that accepts and never answers: an idle instance answers `503` after 5 s,
  as it should; with 20 callers at work, 16 had **no answer after 40 s** and the others got `503` after 25 to 40 s. The reads of the
  key and of the credential have no deadline of their own (`internal/kernel/authn/authn.go`, `authn/tokens.go`,
  `llmgateway/credentials/opener.go`): they end with the caller's connection. Refused and cut connections
  answered `503` in 2 to 3 ms and came back within 50 ms.
- **The ledger writes tenants one after the other (F-2).** Read in `ledger/writer.go`, `flush`: one goroutine, one transaction for
  each tenant of a batch, of at least four round trips and a commit. 1,000 tenants with a few records each were written at 427
  records a second on a quiet moment of the machine, and at **61** with a delay of about 1 ms put in the way of each packet. A trial with
  four groups at once gave 129 with the delay (and 212 with eight). Without the delay it gave 430, **no gain**, on a run where another
  job took the CPUs; in a second pair, both under load, 151 against 490. So the gain is sure where the database is on a network and
  **not established** where it is on the same host: X-8 decides (§9 F-2). Commits alone are not the limit here: a PostgreSQL with `fsync` on
  made 2,800 small transactions a second on one connection and 7,900 on four; a flush took 56 µs, which is a virtual
  disk that acknowledges early or a very fast one, so a write on other machines costs more.
- **What a policy costs is not the search.** Six kinds in a message of 200 characters take 27 µs of CPU. With 20 expressions and 2,000
  terms: 0.63 ms to compile and 4.7 ms to scan, of which nearly all is folding the 2,000 terms again at every call; 6,000
  allocations. The rest of the added time is the reading of the policy: a transaction of its own. Two shortcuts for
  plain ASCII letters (`canon.alphabet`, `detect.fold`), tried and thrown away, took a scan of 20,000 characters from
  2.6 to 0.8 ms and the scan with terms from 4.7 to 3.2 ms.
- **Large data are possible.** 10⁶ records of one tenant were made in SQL in 41 s and took 578 MB with their indexes; the first pass
  of the rollup took them all in 16 s. 10⁷ is then about 6 GB, 7 minutes to make and 3 to roll up.

## 5. Repository layout

| Path | What |
|---|---|
| `test/load/` | Packages `mock`, `drive`, `hist`, `report`; `cmd/load` (the program: `mock`, `drive`, `machine`); the experiments, build tag `load` |
| `test/load/compose.yaml`, `up.sh`, `down.sh` | PostgreSQL that commits durably, PgBouncer, Valkey |
| `test/load/seed/` | The large data sets, in SQL |
| `test/failures/` | The failure suite, build tag `failures` |
| `deploy/postgres/advance-event-sequences.sql` | F-4 |
| `docs/operations/performance.md` | The method, the figures, the sizing, the limits |
| `local/load/` | Reports and profiles; not in git |

`Makefile`: `load-up`, `load-down`, `load` (all of the measured experiments, or `X=X-2,X-4`), `load-data` (the experiments with
large data), `load-smoke`, `test-failures`.

## 6. The harness

### 6.1 Three processes

```
driver  ──HTTP/1.1──▶  Pandokos (the built binary)  ──HTTP/1.1──▶  mock provider
   └──────────────────── direct run, same request ────────────────────▶┘
```

- **The mock** answers the chat operation of the `openai` family and of the `anthropic` family. An answer that is not streamed comes
  after a fixed time (20 ms). A stream sends its first event after 300 ms, then one event at each period, on a schedule fixed at the
  start (a late event does not delay the next). It keeps nothing of a request. **The body of its answer says how long it
  kept the call, and each event when it was sent.** Pandokos passes both unchanged.
- **The driver** makes calls at a rate and measures. It is another process, so that its garbage collection is not in Pandokos's.
- **Pandokos** is the binary of `make build`, with its default configuration but for what the experiment names.

One program holds the first two (`go run ./test/load/cmd/load mock|drive`), so that a person with three hosts runs the parts on
three hosts.

### 6.2 What "added latency" is

- **Open loop.** Arrivals are drawn before the run (exponential gaps, fixed seed). A call is sent when it is due, whether earlier ones
  have ended or not, and **its time counts from when it was due**, not from when it was sent. A slow server cannot
  hide its queue by slowing its own load (coordinated omission).
- For a whole answer: `waiting = (last byte received − due) − (time the mock kept the call)`. Two clocks are never compared, so it holds across hosts.
- For a stream: `first event`, the same way; and `delay of an event = received − sent`, with the monotonic clock of the host. That one needs
  the driver and the mock on **one** host; across hosts it is left out of the report, not estimated.
- **The direct run** sends the same calls to the mock without Pandokos, before each run through it, and shows the cost of the harness.
- **How a target is judged.** The run through Pandokos is compared with the target **without subtracting the direct run**. It contains
  the harness, the kernel and one hop more than a client has: if it passes, the target passes with less. The difference of the two
  medians is published as an indication; a difference of two 99th percentiles is not the 99th percentile of the
  difference, and is not published.
- The driver sleeps until 1 ms before a call is due and then yields in a loop: the timer of the system alone cost most of a millisecond in the probes.
- **Histograms are complete**: log-linear buckets of 1% (`hist`, about 100 lines, no new dependency), every call counted, runs
  merged by adding buckets, never by averaging percentiles. Printed: count, p50, p90, p99, p99.9, maximum, and the
  number of failures **by kind**. A failed call is never left out: it is counted, and a run with failures says so on its first line.

### 6.3 5,000 streams on one host

- **Descriptors.** A stream takes one in the driver, two in Pandokos, one in the mock: 10,000 in Pandokos. The hard limit of the sandbox
  is 20,000. The program checks `RLIMIT_NOFILE` first, and stops with the number it needs.
- **Ports.** 28,000 for each pair of address and port; the two hops have different destinations, so 5,000 streams use 5,000 on each.
- **HTTP/1.1** on both hops: one connection for each stream, which is the worst case for memory. A provider that speaks HTTP/2 needs fewer.
- **Ramp** of 10 s, plateau of 60 s, and the end. Percentiles are of the plateau. The arrivals of a ramp are not bursts of 5,000.
- **Rates.** 5 and 20 events a second. 20 events a second for 5,000 streams is 100,000 events a second: on this machine it is a test of
  the machine, and is published as such.
- Memory: `VmRSS` and `VmHWM` of the process, and `Rss` less the idle process, divided by the streams.

### 6.4 The installation that is measured

| | |
|---|---|
| CPUs | Pandokos on two CPUs (`taskset -c 0,1`, `GOMAXPROCS=2`), all the rest on the other two. The figures are "of an instance with 2 CPUs" of a **shared** machine. Without `taskset` the report says that nothing was pinned |
| PostgreSQL | 16, `fsync` and `synchronous_commit` on, data on the disk, `shared_buffers=1GB`, `max_wal_size=8GB`; the shape a guide would advise. PgBouncer in front, in transaction mode, for X-9 only |
| Counters | in memory, and Valkey for the runs that say so |
| Warm-up | 10 s at a tenth of the rate; not counted |
| Repetition | three runs, histograms merged, **and the three p99 printed**: a spread of more than 2 is a result by itself |
| Noise | The program reads the load of the machine and the CPU time stolen before and during a run. Over 0.5 at the start it refuses, unless `FORCE=1`, which is written on the report. **Measures run alone** |

### 6.5 The report

One JSON file for each run in `local/load/`, with no address, name of a tenant or secret: experiment, commit, whether the tree was
clean, machine (CPU model and count, memory, kernel, virtualised or not), pinned or not, versions of the services, configuration that
is not the default, load and stolen time, durations, histograms, failures, CPU seconds and memory of each process, open
connections. `load report` prints the table of the guide from the files, so that no figure is copied by hand.

### 6.6 What others can repeat

`docs/operations/performance.md` has: the targets and their verdicts; the machine; the method of §6.2; the commands (`make load-up`,
`make load`, the program on several hosts); the figures; **how to size** (CPU for each 1,000 calls a second and for each 10,000
events a second, memory for each stream, the pool of connections, the ledger's buffer, descriptors); what was not measured; the
date and the commit. The guide says first, in one paragraph, that the machine is a shared sandbox with everything on one host, so that a
figure is an order of magnitude and not a promise.

### 6.7 In CI

- `load-smoke`: 20 calls a second for 10 s, and 50 streams for 5 s, through and direct. It asserts that every call succeeded, that the
  counts of the driver, the mock and the ledger agree, and that the report has its members. **It asserts no time.**
- The failure suite.
- Both are steps of the job `sentinel`, which already starts PostgreSQL and Docker and is one leg, not four. The name of the job
  does not change (CONTRIBUTING and the rules of the repository name it). Bound: 6 minutes more on that job, none on any other.
- Nothing of `make load` or `make load-data` runs in CI, also not at night: a figure of a shared runner is worth nothing.

## 7. Experiments

Through and direct where it applies. "Figure" means that nothing passes or fails: the number is published. Times are of one
experiment, the three runs included.

### 7.1 The path of a request

| # | Question | Setup | Metric | Criterion | Time |
|---|---|---|---|---|---|
| X-1 | What does the harness cost? | Direct only, 100 to 4,000 a second | waiting, late starts | p99 ≤ 2 ms at the highest rate used elsewhere; a rate at which more than 1% of the calls start over 1 ms late is not used | 4 min |
| X-2 | **Added latency of a plain call** | One tenant, 2 KB, no limit; 100, 500, 1,000, 2,000 a second, 30 s each | waiting; CPU for each 1,000 calls | **p50 ≤ 5 ms, p99 ≤ 20 ms at 500 a second** (D-2); the other rates are figures, and the first that fails is named | 14 min |
| X-3 | What do limits add? | 500 a second, 20 tenants: rates in memory; the nine limits of the guide in memory; the same in Valkey | as X-2 | the same targets | 9 min |
| X-4 | **5,000 streams** | 1,000, 2,500, 5,000 at 5 events a second; 1,000 and 5,000 at 20 | held, lost; delay of an event; first event; memory for each stream; CPU | **5,000 at 5 a second for 60 s with none lost, and p99 of the delay ≤ 20 ms**; 20 a second: figure | 20 min |
| X-5 | The organization level | 500 a second over 100 tenants of 10 organizations: a ceiling of the platform on each organization, one of the organization on each tenant, a rule of the tenant; Valkey | as X-2; also calls of the organization's administration at 5 a second beside it | the same targets | 5 min |
| X-6 | A brokered call | One connection with a bearer credential, `max_concurrent_per_tenant` 128, 100 and 300 a second; the mock as the API | as X-2 | figure, beside the targets of GW-17; each call writes a row **before** it is sent, so a durable commit is in it | 6 min |
| X-7 | A protected call | Account with a policy: six kinds; the same with 20 expressions and 2,000 terms; names, with a recognizer that answers in 40 ms; a prompt of 200 and of 6,000 characters; scopes of 100 entries; 20 a second; whole and streamed | as X-2; delay of an event | figure, beside the budgets of 16.3 (1 and 3 ms added to the same call without the policy). A profile before and after F-3 | 12 min |

The recognizer of X-7 is a stand-in with a fixed time: its own speed is published with v0.7, and it would take the CPUs that are measured.

### 7.2 Many tenants and several instances

| # | Question | Setup | Metric | Criterion | Time |
|---|---|---|---|---|---|
| X-8 | How many calls a second can the ledger record when they are of many tenants? | 1,000 tenants in SQL (the keys made by the product's own format), 200 to 2,000 a second, evenly spread; the database near, and behind a delay of 1 ms; before and after F-2 | records written a second, age of the oldest record, slots of the buffer, `503` | no `503` and a buffer that does not grow at 500 a second for 60 s, on the same host; the highest rate that holds, there and with 1 ms to the database, is a figure | 10 min |
| X-9 | Three instances and one Valkey | Three processes, a driver that goes round them, PgBouncer; 1,000 a second; then 1,000 and 10,000 active tenants with nine limits | calls a second in total, waiting, CPU of Valkey; `used_memory` for each active tenant against `500 + 130 w + 800 p + 660 r` | limits hold exactly (the sum of admitted calls equals the rule); the formula within 30%, or it is corrected in the [replicas guide](../../../../docs/operations/replicas.md) | 10 min |
| X-10 | The certificate binding | Token with `cnf`, client certificate, TLS at Pandokos; against the same token without; 200 a second, connections kept, and one connection for each call | waiting, CPU for each call | figure | 5 min |
| X-11 | A key service far away | `transit` behind a delay of 5, 50 and 200 ms; caches cold and warm; the end of `cache.data_key_ttl` for 200 tenants at once | time of the first call of a tenant; calls refused | warm: no difference; cold: the delay and not a multiple of it | 5 min |
| X-12 | Cold start, and a burst for one key | A start with 500 tenants calling at once; 200 calls together on one key not in the cache | lookups made for one key; p99 of the first second; pool waits | figure; over 20 lookups for one key **and** p99 over 100 ms, the rule of §9 is applied | 4 min |
| X-13 | Loading a counter through the worker | Roles separate; 500 tenants with a monthly budget and 10⁵ records each month | time of the first call of a tenant, against the direct load | figure | 6 min |

### 7.3 Large data

Data in SQL by sets, with the triggers off (`session_replication_role = replica`) where the row they write is not what is measured. One
data set serves several experiments, in the order that destroys it last. Each has a limit of time: **an experiment that passes it is
stopped, and "more than n minutes" is its figure.**

| # | Question | Setup | Metric | Criterion | Limit |
|---|---|---|---|---|---|
| X-14 | A tenant with 10⁷ records of a year | rollup from nothing; reports of a month and of a year, by model and by account; a new month's counters; then the deletion of the tenant | rows a second of the rollup; p50 and p95 of 20 reports; plans; time, size on disk and write-ahead log of the deletion, and p99 of the calls of another tenant at 100 a second beside it | reports of a month p95 ≤ 1 s after the rollup; the rest figure | 20 min, and 20 for the deletion |
| X-15 | Writers of one tenant at once | 1, 4 and 8 sessions, batches of 500, with and without a destination | rows a second, waits for the lock of the stream | figure | 5 min |
| X-16 | Events and the relay | (a) 10⁴ destinations, all due and none due: time of a claim. (b) 50 tenants, one receiver that takes 5 s for each request: age of the oldest event of the **others**. (c) 10⁶ events, retention of half of them (10⁷: could) | as named | figure; (b) decides whether the claim that waits for the slowest round is proposed for change | 15 min |
| X-17 | The audit chain | 1, 8 and 32 administration calls at once in one tenant and in 32; the re-seal of 10⁵ rows in one transaction | calls a second, p95; time of the re-seal and what waits for it | figure | 8 min |
| X-18 | A restore | `PANDOKOS_DRILL_LEDGER_ROWS=1000000`, one case (10⁷: could) | time of each step, size of the backup | figure | 15 min |
| X-19 | A retry storm (could) | One tenant over its limit, 1,000 a second for 60 s | rows written, size, effect on another tenant | figure | 3 min |
| X-20 | A move (could) | An organization with 10⁵ and 10⁶ records, `export`, `rewrap`, `import` | rows a second, time out of service | figure | 10 min |
| X-21 | A rotation (could) | 10⁴ tenants with a data key, local key | time of the pass, calls beside it | figure | 5 min |

Total: about 2 h for §7.1 and §7.2, 1 h 30 min for §7.3 without the coulds.

**A rule for all of them.** A criterion is not changed after a run. A target that is missed is published as missed, and D-4 says what follows.

## 8. The failure suite

### 8.1 Shape

`test/failures`, build tag `failures`: the built binary, each dependency behind `valkeytest.Proxy` (a real service, a real client, a
network that misbehaves), the scenario the same for every row: **calls at work before, the failure, calls while it lasts, the end, calls after.**
Assertions, for every row:

1. **Nothing is forwarded that could not be verified**: the mock counts what it received, against the calls that got an answer other than the refusal.
2. **Every call ends**, with the status, the code and the `Retry-After` of the reference, within the bound of the row. A call that waits for its client is a failure of the test.
3. What the reference says is kept, is kept: ledger rows equal to the calls served.
4. The log line of the row appears, and the instrument moved.
5. Recovery without a restart, within the time of the row.
6. The canaries of `test/instance` are in no output.

Existing tests stay where they are. A row of the matrix with an existing test that already runs the binary gets no second one.

### 8.2 The matrix

Row = the row of the [failure reference](../../../../docs/reference/failure-behaviour.md) (section, first words). "new row" = the reference lacks it and gains it.

| # | Dependency × mode | Expected | Row of the reference | Test |
|---|---|---|---|---|
| FM-1 | PostgreSQL refused | cached calls served; after the caches, `503`, `Retry-After: 5`, at once; `/readyz` 503; records wait in the buffer and are written after | §1 inference | new, T-2310 |
| FM-2 | PostgreSQL cut while calls run | as FM-1; the calls in flight end; no record twice | §1 inference | new, T-2310 |
| FM-3 | PostgreSQL **silent, with traffic** | as FM-1, but the refusal within 5 s and at most 6 | §1 inference, **corrected**: "silent" and its bound | new, T-2311; fails before F-1 |
| FM-4 | PostgreSQL refused: administration, of a tenant and of an organization | `503`; after it, no half of a change and an audit chain that verifies | §1 administration | new, T-2312 |
| FM-5 | PostgreSQL slow, 200 ms for each packet | cached calls unaffected; others slower and served, or `503` and served at a later try (A-10) | **new row** | new, T-2310 |
| FM-6 | Notification connection cut alone | revocation takes at most the lifetime of the cache | §1 notification | exists: `TestRevocationBoundWithoutNotifications` |
| FM-7 | Counters cannot be loaded | `503` or admitted, by `limits.on_store_failure` | §1 limit counters | exists: `TestStoreFailure`, `TestLimiterFailures` |
| FM-8 | Valkey refused, cut | `503` for a call with limits, others served; or degraded with `allow` | §1a, all | exists: `TestStoreOutageAcrossReplicas` |
| FM-9 | Valkey silent, slow | the call ends at `limits.store.valkey.timeout` | §1a slow | exists: `TestStoreSlow` (package); new with the binary, T-2313 |
| FM-10 | Valkey failover, restart empty | §1a | §1a | exists: `TestSentinelFailover`, `TestStoreRestartedEmpty` |
| FM-11 | Key service refused, sealed, silent | cached calls served; else `503` within `vault.kek.transit.request_timeout` | §2a | exists: `TestTransitOutage`; silent: new, T-2314 |
| FM-12 | Key service away at the start | `serve` waits | §2a start | exists: `TestTransitStartRefusals` |
| FM-13 | Identity provider refused, silent: token keys | tokens verify until `tokens.jwks.max_stale`; a process without keys `503`, never `401`; virtual keys unaffected | §3 token keys | exists: `TestTokenIssuerOutage`; silent: new, T-2315 |
| FM-14 | Identity provider away: sign-in | sign-in unavailable, the rest served | §3 sign-in | exists: `TestOidcExit` |
| FM-15 | Collector refused, silent, slow | no call waits | §4 | exists for a collector that is away (`TestCollectorNeverBlocks`, `TestCollectorAwayNeverBlocks`); slow with the binary under 100 calls a second: new, T-2316 |
| FM-16 | Provider refused | `502 upstream_unreachable`; one record | §5 provider | new with the binary, T-2317 |
| FM-17 | Provider silent before the headers | `504 upstream_timeout` at `limits.max_request_duration` (10 min by default, set short in the test); one record, the reservation is settled | §5 provider, **corrected**: the guide of the gateway says it, the row does not | new, T-2317 |
| FM-18 | Provider cut in the middle of a stream | the bytes that came, an end that a client sees as broken; a record with what was used | §5 provider, **corrected** | new, T-2317 |
| FM-19 | Event destination away, slow | no call waits; events wait in order | §5a | exists: `TestRelayHeadOfLine`, `TestEventsExactlyOncePerCall`; slow: X-16 |
| FM-20 | Recognizer stopped | a call that needs it `503 protection_unavailable`, others served; `/readyz` unaffected | §5c | exists: `TestGatewayDependencyFails` (answers 500); stopped, with the binary: new, T-2318 |
| FM-21 | Recognizer slow, silent | `503 protection_unavailable` within 20 s; calls without a policy are not slower; the queue frees | §5c, **corrected**: slow | new, T-2318 |
| FM-22 | Policy or vault not readable | `503 protection_unavailable`; nothing forwarded | §5c protected call | exists: `TestGatewayDependencyFails` |
| FM-23 | Database cut during the answer of a protected stream | an error event, then the end; no token left as a value in clear without its audit row | §5c restored | exists: `TestProtectionThatFails` (package); with the binary: new, T-2318 |
| FM-24 | Worker stopped, with an organization's ceilings in Valkey | calls served, ceilings enforced | §5b worker | exists: `TestNoWorkerRunning`; part A checks that it holds an organization's ceiling, or adds it |
| FM-25 | External API of a brokered call refused | `502 upstream_unreachable`; one record; the credential in no output | **new row** | new, T-2319 |
| FM-26 | External API silent, slow | `504 upstream_timeout` at `credential-broker.call.timeout`; the share of the tenant is freed; another tenant is served meanwhile | **new row** | new, T-2319 |
| FM-27 | External API cut in the middle of a body | the bytes that came, a broken end; one record | **new row** | new, T-2319 |
| FM-28 | Database refused: brokered calls | `503`; nothing sent | §1 brokered calls | exists in the package (`TestRecordBeforeForward`); with the binary: new, T-2319 |

If a run shows something else than the "expected" of a row, the reference is right until the opposite is decided: the implementer reports, and
the rule of §9 says whether the code or the text changes. **A call forwarded without verification is always the code.**

### 8.3 During a restore

In `test/drill`, with its harness, two cases (should):

- **R2**, the key service is away while `serve` starts on the restored database: it waits, opens no port, and starts when the service is back. Nothing of the data changed.
- **R3**, an archive cut at 60% of its length: `pg_restore` ends with an error and the guide's check before `serve` finds it. If it does not, that is a finding on the guide, corrected with a check that does.

## 9. Corrections

**The rule.** A correction is made in this sprint when all of these hold:

1. a failing test or a profile shows it;
2. it is local: at most three packages and about 150 lines of product code;
3. no API, configuration key, schema, instrument, log line, permission or audit row changes, and **no secret or content is held longer
   or in one more place**;
4. the same result is proved: a property test against the old code for a faster one, a failing test for a defect;
5. measured before and after with the same experiment: at least 20% better in the metric that matters, or back within its target.

Otherwise it is written in §18 as a **proposal of an issue** with its figure. A defect against OPS-11 is corrected here also over the size of point 2, after telling the orchestrator.

| # | What | Kind | Priority |
|---|---|---|---|
| **F-1** | **A bound on the reads of the request path.** The reads that authenticate a caller and open a credential (virtual key, organization key, token, provider credential, data key, connection) end after **5 s**, the wait for a connection of the pool included, and the caller gets the `503 unavailable` of the reference. A constant, not a key. The caller's own cancellation keeps its meaning (no `503` is counted for a client that left). It is put where these reads are made and **not** on every transaction: a load of counters over a large ledger may need more, and has its own bound | defect | must |
| **F-2** | **The ledger writes up to four tenants at once.** The groups of a batch are written by at most four goroutines, from the pool of the gateway (10 connections). The records of a tenant stay in one transaction and in order; a batch still ends before the next begins, so the queue, `OldestPendingStart`, the retry and the closing keep their meaning. One group that the database cannot take does not mark the others as written. **Kept only if X-8 shows at least 20% more** in one of its two setups and no loss over 5% in the other; else the part ends with the figure and a proposal | cost | must be decided |
| **F-3** | **Plain letters take a short way in the scan of a protected text**: `canon.alphabet` and `detect.fold` answer for ASCII without the tables. Same results, by a property test on the old functions with random text, marks and percent escapes. The property that a call does the same work for a text with and without a value is not touched: the short way depends on the letter, not on a match | cost | should |
| **F-4** | **`advance-event-sequences.sql`**, run after a restore and before `serve`: adds a number (1,000,000,000 by default) to the last sequence of every stream of tenants, organizations and the platform. New events then have numbers never issued, and a puller that kept a cursor past the restored head misses nothing, with no value to keep outside. Cursors of destinations are not moved: what they had not received is still delivered. Step 5.f of the [backup guide](../../../../docs/operations/backup-and-restore.md) changes | gap | should |

Candidates that a figure may promote, with what is expected of them: one lookup at a time for a key (X-12); 256 idle connections to a provider
kept by `internal/kernel/egress/guard.go`, over which a burst makes new handshakes (X-2 counts the connections); a claim that does not
wait for the slowest round (X-16b: **expected to be a proposal**, it changes the lease of a round).

Three are proposals already, whatever the figure:

- **A cache of compiled policies.** It would remove most of the 5 ms of a large policy, but it holds the terms of a tenant in memory between
  calls. Today the module keeps no value there (the recognizer's cache holds positions under a keyed hash). It fails point 3.
- **One round trip less for each transaction** (`begin` and the tenant's setting together, `store/tx.go`): it is the wall between
  tenants, and is changed only with a review of its own.
- **Partitions for the event log.**

## 10. Security and privacy

- No profile endpoint, debug listener or test hook in the released binary (D-8, T-R232).
- The report holds no name, address, key or content; T-2303 searches it for the canaries of the installation.
- Keys of tenants made in SQL (X-8, X-9) are generated at run time and never written in a file of the repository.
- F-1 makes a refusal come sooner and never an admission: a deadline is an error of the read, and an error of the read refuses.
- F-2 keeps each tenant in a transaction with its own setting: no transaction holds rows of two tenants.
- The script of F-4 changes three numbers and reads no event.

## 11. Upgrade

Nothing: no migration, no key. Notes for the release page: a call answers `503` within 5 s when the database is silent, where it waited; the
gateway may use up to four connections of its pool for the ledger, where it used one (if F-2 is kept).

## 12. Decisions

| # | Decision | Why; what else was possible |
|---|---|---|
| D-1 | Open-loop arrivals, times from when a call was due, whole histograms, the direct run beside | Closed loops and averaged percentiles hide the queue, which is what is asked. `wrk`, `k6` or `vegeta` do part of it and none reads the time the mock kept a call |
| D-2 | The latency target is judged at **500 calls a second on an instance with 2 CPUs**, and the run is compared without subtracting the direct run | GW-17 has no rate, and a latency without a rate says nothing. 500 calls a second of 2 s are 1,000 in flight, a large installation for one instance |
| D-3 | The target of streams is judged at **5 events a second for each stream**, with a bound on the delay of an event; 20 a second is a figure | Providers group several tokens in an event. At 20 the machine was full of its own harness (§4.3) |
| D-4 | A target missed: first the rule of §9; then the requirement is revised to a value the figures hold, with the reason, in the pull request; never by changing the experiment | GW-17 calls them "to be validated" |
| D-5 | A database of its own that commits durably | The test database has `fsync=off` and its data in memory |
| D-6 | The machine is named in every figure, with "shared", "everything on one host" and the stolen time | The only machine there is. A figure without them would be read as a promise |
| D-7 | CPUs are pinned: two for Pandokos, two for the rest | Otherwise the driver takes from what it measures |
| D-8 | Profiles come from a build with the tag `profile` (`cmd/pandokos/profile.go`: CPU and heap written to a directory on a signal). The released binary does not have it | An endpoint of profiles in production is a surface for nothing |
| D-9 | The failure suite uses the real services behind a TCP proxy, not doubles | The defect of F-1 is in how a real client waits on a silent socket: no double shows it |
| D-10 | CI: a smoke and the failure suite in the job `sentinel`; no figure asserted; nothing at night | The maintainer's remark on the time of CI ([roadmap](../../../roadmap.md)) |
| D-11 | 5 s for F-1, a constant | It is the bound already used by the ledger, the broker and the wait of a connection, and what an idle instance already does |
| D-12 | Four writers for F-2, a constant, for the gateway's pool of 10 | Six connections stay for the calls. A key would be a promise of 1.0 for a detail |
| D-13 | F-4 adds a fixed number, instead of asking for a value kept outside | An operator after a disaster does not have it |

## 13. Open points

| # | Point | Recommendation |
|---|---|---|
| O-1 | Rates of D-2 and D-3: do they become part of the text of GW-17? | **Yes**: a target without a load cannot be met or missed. The row is amended in the pull request, with the note of the change |
| O-2 | A cache of compiled policies, with the terms of a tenant in memory for the life of a cache | **Not now.** Issue, with the figure of X-7 after F-3. If it is wanted: bound to the version of the policy, sized, emptied with the tenant's data key |
| O-3 | The claim of the relay that waits for the slowest round | **After 1.0**, unless X-16b shows other tenants more than a minute late with one slow receiver. Until then the guide advises `events.relay.workers` and a short `events.delivery.timeout` |
| O-4 | The figures on a machine that is not shared | The maintainer runs `make load` on one when there is one; the guide has the place for a second column. **1.0 does not wait for it** |
| O-5 | The budgets of pseudonymization (1 and 3 ms) that no change of this sprint will reach with 2,000 terms | Revise the second to what X-7 shows after F-3, in the guide; the first is met by the search and is spent by the reading of the policy: say so |
| O-6 | F-1 also for the administration API, whose operations have no common bound | **No**: some are long by design. The bound of a silent database there is noted in the reference |

### Maintainer decisions on the open points (2026-12-25)

Taken by the orchestrator on the maintainer's mandate; each can be reversed ([decisions.md](../decisions.md)).

| Point | Decision |
|---|---|
| O-1 | Yes: the rates are written in GW-17 (500 calls a second on 2 CPUs; 5 events a second for a stream) |
| O-2 | No cache of compiled policies in 1.0. An issue is proposed, with the figure of X-7 |
| O-3 | The relay is redesigned after 1.0, unless X-16 shows other tenants more than one minute late |
| O-4 | The maintainer runs `make load` on a dedicated machine; 1.0 does not wait for it |
| O-5 | The 3 ms budget becomes what is measured after F-3; the 1 ms budget stays, with the explanation of what spends it |
| O-6 | No common bound on the database reads of the administration API; the reference says what a silent database does there |
| F-1 | Must, and reviewed as high risk: it touches the reads of authentication |
| F-4 | Before it, part F verifies that nothing depends on event sequence numbers without gaps |

### Amendments after the reading of the base (2026-12-25, before any code)

Part A read the code as sprint 10.4 left it. Where this section and the text above disagree, this section holds.

| # | What the reading found | What changes |
|---|---|---|
| A-1 | The path of a request has other waits on a silent database, over the 6 s of FM-3: the snapshot of the catalogue (read before authentication), the access of the tenant and the rules of limits, 15 s each; the applied policy, 20 s, read for **every** service account, also one without a policy. A bound for each read also adds up over a sequence of reads | **F-1 is two deadlines, not one for each read.** (1) One of 5 s over everything that is read before the call is admitted: the pin, the catalogue, authentication, access, rules, the applied policy. (2) One of 5 s over the reads that open the credential. Each bounds **the caller's wait**; a load that other callers share goes on under its own bound, so that one caller does not end it, and the next call finds it done. The recognizer and the vault of a protected call keep their 20 s, and the unwrapping by the key service its own timeout. The counters keep theirs |
| A-2 | | **FM-3 and T-2311**: a call that begins while the database is silent ends within 6 s; one that was under way when it went silent, within 12 s. The test shortens the lifetimes of all the caches of the path (principal, credential, catalogue, limits, policy), else it passes without proving anything, and has a warm and a cold process, and an account with and one without a policy |
| A-3 | The data key and the organization key behind it are read in a load that callers share | The bound is on those two reads, in the shared load, and never the deadline of one caller. That load has 5 s of its own, which add to the 5 s of the rows that open the credential: on a database that is slow and not silent, one call can wait up to about 15 s for the database in all, against 12 s on a silent one, where the first read that is cut ends the call |
| A-4 | `authn` answers `authz.ErrUnavailable` and does not wrap the cause | T-2320 asserts that class for `authn` |
| A-5 | Organization keys and platform keys authenticate on the administration API only | They are out of F-1 (O-6) |
| A-6 | FM-23 is wrong for a stream: when the audit row cannot be written, the stream is delivered with its values and the record says `restoration_audited: false` (decided in sprint 16.4, T-2053). `failure-behaviour.md` says otherwise | The expected result of FM-23 is that decision; the text is corrected, not the code |
| A-7 | Compiled policies **are** kept in memory, for each account, for `cache.principal_ttl` (`psgateway/policycache.go`). What repeats at each call is the folding of the terms | The proposal of §9 becomes "keep the folded terms beside the compiled policy", still an issue and not a correction. X-7 shows what spends the 1 ms budget; O-5 is written from that figure |
| A-8 | Rows that "exist" in the matrix and do not hold what they say: FM-12 (the test is `TestTransitOutage`), FM-19 (nothing shows that no call waits), FM-23 (no database in the test), FM-24 (no ceiling of an organization); in part: FM-11, FM-13, FM-14, FM-20 | New cases, from T-2327 on. FM-11 sealed and FM-13 (virtual keys unaffected) in part D; FM-19 a silent receiver, every call answered at the first try; FM-24 with the ceiling of the platform and of the organization, no worker; FM-20 checks the other accounts and `/readyz` |
| A-9 | Nothing depends on event numbers without gaps, but a stream without a row would still lose events for a puller | F-4 also makes the missing rows. The sentence of `data-model.md` about a gap after a rollback is corrected |
| A-10 | On a database that is slow by 200 ms for each packet, a caller of whom nothing is cached makes enough round trips to pass the 5 s | **FM-5 and T-2310**: cached calls are unaffected; a caller of whom nothing is cached is served, or refused with `503` and `Retry-After` and served within four tries, because each try leaves something cached. Waiting without a bound is what F-1 removes, and a round trip of 200 ms is not a database that a call can depend on. The guide says so |
| A-11 | The gateway may not import the store | The constant and the helper are in a package of their own, `internal/kernel/lookup`. The 5 s count the reads alone: the body of the request, read between two of them, is not charged. The question asked at the end of a call, whether its metadata may be protected, has a bound of its own |
| A-12 | The relay sends the events of a destination up to four at a time, and the guide of the events promises no order | **FM-19**: every event arrives at least once after the recovery, none four or more places late. "In order" was more than the product says |
| A-13 | The measurement with many tenants showed that round trips to the database, and not the processor, are what limits an installation whose calls come from many tenants. The writer of the ledger made four round trips for the record of each tenant, so with a database that is not near it fell behind, its buffer filled and calls were refused. A tenant of whom nothing is cached made seven reads one after the other, three to eight round trips each, so a burst of new tenants waited for the pool of the gateway and a part of it passed the 5 s | The proposal of §9 about one round trip less is done, with the review of its own that it asked for: a transaction of **one** statement sends the setting of the tenant and the statement together, with no `BEGIN`. The writer of the ledger, the reads that authenticate, the applied policy, the credential and the data key use it. Tenant access and the rules of limits are five statements each and stay as they are. A transaction still has one tenant. The database guide says what a burst of new callers can take, and which key moves it. The writer of the ledger takes up to four connections and no more than half of the pool, so that a small pool still serves calls. T-2332 to T-2340 and T-R234 hold it |

## 14. Tests

Sprint 10.4 takes the numbers before **T-2300** and **T-R230**. This sprint holds T-2300 to T-2349 and T-R230 to T-R239.

| ID | Kind | What it proves |
|---|---|---|
| T-2300 | unit | `hist`: a percentile is within 1% of the exact one for random sets; a merge equals one histogram of all; the count is never short |
| T-2301 | unit | The driver counts from when a call was due: against a server that stops for 1 s, p99 shows the second, and a closed loop would not; arrivals are the same for the same seed |
| T-2302 | unit | The mock: its schedule does not slip when a reader is slow; the time it says it kept a call is right within 1 ms; it keeps no request |
| T-2303 | smoke | `load-smoke` (§6.7); the report has every member, and none of the canaries |
| T-2304 | unit | A run with failures says so and exits with 1; a machine at work is refused without `FORCE=1` |
| T-2310 | failures | FM-1, FM-2, FM-5 |
| T-2311 | failures | FM-3: 20 callers at work and a silent database: every call ends within 6 s; nothing forwarded unverified; recovery (**F-1**: written first, fails) |
| T-2312 | failures | FM-4, for a tenant and an organization |
| T-2313 | failures | FM-9 with the binary |
| T-2314 | failures | FM-11, silent |
| T-2315 | failures | FM-13, silent |
| T-2316 | failures | FM-15, slow, with 100 calls a second and no call later than without a collector (counts, not times: no call fails, and spans are dropped) |
| T-2317 | failures | FM-16 to FM-18 |
| T-2318 | failures | FM-20, FM-21, FM-23 |
| T-2319 | failures | FM-25 to FM-28 |
| T-2320 | unit | F-1: each read of the path ends at the deadline with the class "unavailable"; the cancellation of a caller stays a cancellation; the wait for the pool is in the bound |
| T-2321 | db | The same on a database with a lock held on the row that is read |
| T-2322 | unit | F-2: at most four at once; one transaction for each tenant and its records in order; a group rejected, a group that finds no database and the others written: as before, for random batches against a model; `OldestPendingStart` never passes a record not written |
| T-2323 | db | F-2: 200 tenants, 5,000 records, a database that goes away in the middle: every record once |
| T-2324 | unit | F-3: `alphabet` and `fold` equal to the old ones on every character below U+3000 and on random texts; the fuzz seeds of the package pass |
| T-2325 | db | F-4: after the script, a new event of a tenant, of an organization and of the platform has a number never issued; a destination receives what it lacked, then the new ones; `event export --after` an old cursor past the head gives the new events; a second run is harmless; `-v advance=0` and a negative number are refused |
| T-2326 | drill | R2 and R3 (§8.3); F-4 inside case S2 of the drill |
| T-2327 | failures | FM-11, sealed |
| T-2328 | failures | FM-13: virtual keys are served while the identity provider is silent |
| T-2329 | failures | FM-19: a silent receiver; every call answered at the first try; the events arrive after |
| T-2330 | failures | FM-24: the ceiling of the platform and of the organization with no worker |
| T-2331 | failures | FM-20: the other accounts and `/readyz` |
| T-2332 | db | The two facts under a transaction of one statement, with the driver alone, direct and through PgBouncer: a setting that fails skips the statement; the implicit transaction and the setting end at the `Sync` |
| T-2333 | db | Each scope reads what its transaction reads and nothing of another tenant; many statements of two tenants on few connections never see an empty or foreign setting; a statement whose setting fails does not run |
| T-2334 | db | The traffic stops at each end of a message, at random bytes, and before and inside the answer, and the call is cancelled there: an error for the caller, no row or a row in the right tenant, and the next statements of other tenants see only theirs. An answer that is lost is "unavailable", with the row written |
| T-2335 | db | A failed statement, a failure at the commit, a second statement, a connection in a transaction, rows not read, a panic: the right error, and a connection that is idle with no setting or closed |
| T-2336 | db | Random sequences of statements give the same rows, errors and tables through the transaction and through the transaction of one statement |
| T-2337 | db | One round trip in each scope, also when the statement fails; the checks of the pin, the role and the support action come first |
| T-2338 | db | The ledger: when the answers of committed records are lost, each record and each event is there once after the retry |
| T-2339 | failures | The round trips of the first call of a tenant, counted between the gateway and the database |
| T-2340 | db | With a pool of 1, 2, 4 and 10 the ledger writes 1, 1, 2 and 4 tenants at once; a reader gets a connection while the writer is stuck, when the pool has at least 2 |
| T-R230 | repo | `performance.md`: every target of GW-17 with a verdict, the machine, the date, the commit; every figure's experiment exists; the commands it names are targets of the Makefile |
| T-R231 | repo | The failure reference has a row for each dependency, the external API and the recognizer included, and each cites a test; every FM of a new test is cited by it (extends T-R80) |
| T-R232 | repo | The files of the tag `profile` are built only with it; `go list -deps ./cmd/pandokos` does not hold `net/http/pprof`, and no file of the product without the tag imports `runtime/pprof` (a dependency links that one already) |
| T-R233 | repo | `ci.yml` runs `load-smoke` and `test-failures` once each, in one job |
| T-R234 | repo | The function given to a transaction of one statement, and each helper that takes one, uses it exactly once and not in a loop |

Figures have no test: a table of `performance.md` cites its experiment and the report it came from.

## 15. Definition of done

- Every must of §2 is done; each should is done or in §18 with the reason.
- The tests of §14 pass; `make check generate-check secrets` pass; the job `sentinel` is at most 6 minutes longer.
- `performance.md` is published with a verdict for each target; GW-17 has its rates (O-1); the marks "sprint 10.1" of
  `failure-behaviour.md`, `limits.md` (§16, §17), `replicas.md` (§2), `events.md` (§11, §12) are replaced by a figure or by "not measured".
- Every figure came from the durable database, on a machine that ran nothing else, or says that it did not.
- §18 lists the runs, the corrections with their figures before and after, and the proposals of issues with their text.
- `status: done` here; the epic and `decisions.md` have the decisions worth a review: D-2, D-3, F-1, F-2 and O-2.

## 16. Consequences

- **10.5**: T-2320 is the pattern for a bound on a new read of the path. **10.2**: the assessor gets the failure suite; F-1 and F-2 touch
  authentication and the ledger, and are named to it.
- **10.3**: `performance.md` in the index; the notes of §11; the drill on the candidate has two cases more. The figures
  are taken again on the candidate only if the path changed.
- **Every later sprint** that adds a dependency adds its modes to `test/failures` (T-R231), and one that adds a read on the path gives it a bound.
- **After 1.0**: the proposals of §9.

## 17. Risks

| # | Risk | What is done |
|---|---|---|
| R-1 | The harness is measured instead of Pandokos | The direct run, X-1 and its criterion, pinned CPUs, CPU time of each process in the report |
| R-2 | The machine is shared: figures vary | Three runs, their spread, the stolen time. A figure with a spread over 2 is published with it |
| R-3 | F-1 refuses calls that a slow database would have served | 5 s is ten times what a slow lookup takes; FM-5 holds the slow case |
| R-4 | F-2 loads a database that is already full, and takes connections from the calls under load | Four of ten; X-2 and X-8 are run again after it; if p99 of X-2 gets worse by over 20%, two |
| R-5 | F-3 changes what is found | The property against the old code; the corpora of `test/recognizer/corpus` and the canary of 16.5 pass |
| R-6 | The large data fill the disk (about 55 GB free) | One data set at a time, sizes checked before a seed; the volume is dropped after |
| R-7 | The night ends before the coulds | They are coulds; the order of the plan is that of §2 |
| R-8 | The failure suite is flaky on a runner | Bounds are those of the product and not of the machine; no sleep where a condition can be waited for; 20 runs in a row before the part closes |
| R-9 | 10.4 changes the authentication under F-1 | F-1 is planned on its result: part A reads it first |

## 18. As built

Written at the end: the runs, the corrections, the proposals of issues, what was not done.
