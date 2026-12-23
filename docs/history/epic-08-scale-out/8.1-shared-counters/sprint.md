---
id: SPRINT-8.1
title: Shared counters
epic: EPIC-8
release: v0.4
status: done
design: draft 2026-11-30
---

# Sprint 8.1 — Shared counters

- Epic: [8 — Scale-out and deployment](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [12.3 — Restore drill and upgrade policy](../../epic-12-operability/12.3-restore-drill-and-upgrade-policy/sprint.md)
- Scope: the epic file, section 8.1, with the items handed to 8.1 and to epic 8 by the histories of
  epics 3, 5, 6 and 12 (§5.22) and the maintainer's decisions taken before the design (§13).
- Risk class: **high** (a second data store on the request path; limits, quotas and budgets decided
  by scripts that run outside the process; behaviour on failure of that store; the first supported
  deployment with more than one instance)
- Decisions implemented: [ADR 0012](../../../../docs/adr/0012-limits-and-budget-reservation.md)
  (Valkey counters, the failing store), [0003](../../../../docs/adr/0003-single-binary-with-roles.md)
  (one binary, all roles), [0030](../../../../docs/adr/0030-keys-format-storage-lookup.md) (the bound
  on revocation), [0048](../../../../docs/adr/0048-reserve-and-settle.md) to
  [0051](../../../../docs/adr/0051-period-counters-and-the-ledger.md),
  [0055](../../../../docs/adr/0055-operational-telemetry-holds-no-tenant-data.md),
  [0062](../../../../docs/adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md),
  [0075](../../../../docs/adr/0075-upgrade-policy-and-the-tested-upgrade.md),
  [0077](../../../../docs/adr/0077-an-instance-defined-by-configuration-alone.md).
- Decision records changed by this sprint: new **ADR 0078** (the shared counter store: topology,
  layout, scripts, generation, the cut across instances, the store that fails; **amends** ADR 0012
  "When the counter store is unreachable" and ADR 0051 points 2, 3 and 5, and ADR 0048 point 6),
  new **ADR 0079** (replicas behind a load balancer: what a load balancer must do, the worker jobs
  with several instances, the agreement on installation settings, versions running together;
  **amends** ADR 0075 point 5 and ADR 0026 "Consequences"); history lines on 0003, 0012, 0018, 0030,
  0048, 0051, 0062, 0075 and 0077. Text in [plan.md](plan.md), part E.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not
filled silently ([planning/README.md](../../../../planning/README.md)). The design was written at commit
`3e49cae0f2fa82c6b09cf379c663918ae8aef6af` (2026-11-30); what was verified by command is §12.

| Given by the epic, the histories and the maintainer | Designed in |
|---|---|
| Valkey counter store with atomic reserve and settle scripts | §5.2 to §5.8, T-1161 to T-1172 |
| Compose reference with replicas behind a load balancer (HAProxy and Traefik) | §5.16, T-1207 to T-1213, T-R106 |
| Multi-instance tests: limits, revocation and cache invalidation across replicas | §5.17, §7, T-1184 to T-1194 |
| Failure tests for the counter store, in both configured behaviours | §5.12, T-1178 to T-1183, T-1189, T-1205, T-1206 |
| Exit: three replicas under load enforce one tenant's limits as one instance would | §9 "As one instance would", T-1184, T-1173, T-1209 |
| Exit: a revocation reaches all replicas within the bound | T-1185, T-1212 |
| Epic 5: same keys, `Reservation.Expires` as lifetime, same attribution, same cut over every instance, property tests unchanged | §5.3, §5.4, §5.9, T-1161, T-1162 |
| Epic 6: store latency and failures in the metrics catalogue; workers that already share jobs | §5.19, §5.15 |
| Epic 12: rolling upgrades and the compatibility window; the agreement on `installation` settings; step 0 of the rotation with replicas; the drill gains the counter store; decoding of counter values fuzzed | §5.20, §5.14, T-1192, §5.21, T-1151 |
| Maintainer decisions 1 to 6 | §13, and the sections each names |

## 1. Outcome

An operator can run three identical instances of Pandokos behind a load balancer, against one
PostgreSQL and one Valkey, and a tenant's limits are the tenant's: a request-rate limit of 60 a
minute admits 60 requests a minute whichever instances take them, a concurrency limit of 4 holds 4
requests in flight across the installation, a daily quota or a monthly budget is one counter, and
after reconciliation every period counter equals what the ledger holds. Reserve is one round trip
to Valkey and settle is one; no PostgreSQL access is added to the request path.

PostgreSQL stays the source of truth. Valkey can lose everything at any moment: the instances
notice (a generation that changed), rebuild what the ledger can rebuild, and what cannot be rebuilt
(rate windows, slots) starts empty and is right again within a minute or one reservation lifetime.
When Valkey cannot be reached, `limits.on_store_failure` decides, as it does today for the ledger:
refuse with `503 unavailable` (the default), or continue with per-instance counters, stated bounds
and a log line and a metric at every change of mode.

The repository ships a Compose reference with three replicas behind HAProxy or behind Traefik, both
tested in CI: balancing by connections, active health checks on `/readyz`, streams that are not
buffered, timeouts derived from the product's, a drain that drops nothing, the administration API
on its own entry point. No session is sticky and a test shows that none needs to be. Every job of
the worker is declared safe with several instances, each with a test. A key revoked through one
replica is refused by all of them within the bound of ADR 0030.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| `limits.store.kind: valkey`: the shared store, single primary or Sentinel, TLS and authentication | §5.2 |
| Key layout, nine scripts and their contracts, numbers and time in the scripts | §5.3 to §5.6 |
| Generation, epochs, loss of the store; no dependence on Valkey's persistence | §5.7 |
| `limits` on an interface: the reconciler, the loader and the property tests serve both stores | §5.8 |
| The cut across instances; one fold per tenant and interval; the sweeper of expired reservations | §5.9 to §5.11 |
| The failing store in both behaviours: timeout, breaker, deferred settles, per-instance counters | §5.12 |
| Readiness, start and stop with the store; `shutdown.readiness_delay` | §5.13 |
| The check that instances agree on `installation` settings (warning and metric) | §5.14 |
| Inventory of the worker's jobs with several instances, a test for each not yet covered | §5.15 |
| Compose reference `deploy/compose/replicas` with HAProxy and with Traefik; the requirements on any load balancer | §5.16 |
| Multi-instance suite `test/replicas` (three processes), Sentinel suite, Compose tests | §5.17, §7 |
| Configuration keys, metrics, log lines, rows of the failure reference | §5.18, §5.19 |
| Upgrade policy point 5: versions of one minor may run together; rolling restart tested | §5.20 |
| The drill with the counter store; the fuzz target | §5.21 |
| Guides: replicas, load balancer, limits, configuration, upgrade, backup; ADR 0078, 0079 | plan, part E |

### Not in scope

| Item | Where it belongs |
|---|---|
| Valkey Cluster | not in v0.4 (maintainer decision 1; §13 corrects the reason; O-11) |
| Gateway, admin and worker as separate processes; `serve --role`; per-role database credentials | 8.2 |
| Helm chart, Kubernetes probes, network policies | 8.2 |
| A rolling upgrade across a minor (two schema versions at once), its mechanism and its traffic test | 8.2 (§5.20 gives the rule it must implement) |
| Pushing what a degraded instance counted back into Valkey | never (maintainer decision 2) |
| A Valkey deployment guide (replication, Sentinel operation, sizing beyond a rule of thumb) | Valkey's documentation; the guide links it |
| Client-side caching, read replicas, pub/sub of Valkey | not needed |
| Cache invalidation through Valkey | not needed: PostgreSQL notifications already reach every instance (ADR 0030) |
| Scale figures (requests per second with replicas, Valkey memory at scale) | 10.1; this sprint gives a benchmark and a formula |
| A migration, a route, a permission, a change of the API document | none is needed (D-27) |

## 3. Requirements claimed

| ID | Requirement ([requirements](../../../../docs/requirements/README.md)) | Claimed as | Evidence |
|---|---|---|---|
| LIM-10 | "Limits stay consistent when several instances serve the same tenant" (M, R4) | met | T-1161 to T-1177, T-1184, T-1209 |
| OPS-03 | "A supported Docker Compose setup runs several replicas behind a load balancer" (S, R4) | met, with two load balancers | T-1207 to T-1213, T-R106 |
| OPS-14 | "Several instances scale horizontally with consistent authentication, limits, usage and revocation" (M, R4) | met for identical instances; separate roles are 8.2 | T-1184 to T-1194 |
| LIM-11 (touched) | behaviour when counters cannot be verified | extended to a store that is unreachable | T-1178 to T-1183, T-1189 |
| OPS-12 (touched) | drain at shutdown | with a load balancer in front | T-1159, T-1188, T-1210 |
| OPS-13 (touched) | upgrade policy | point 5 reopened for one minor | T-1188, T-1195, T-R107 |
| OPS-10 (touched) | tested restore | the counter store after a restore | T-1214 |
| VLT-14 (touched) | no secret in any output | the store's password | T-1158, T-1172, T-1194, T-1213 |

## 4. Repository layout

```
internal/valkey/                 the only package that imports the client library: options, TLS,
                                 password file, Sentinel, Run(script), error classes
internal/limits/
  store.go                       PeriodStore, Scripter, StoreClock: what the reconciler and Shared need
  shared.go, shared_period.go    Shared: the Store over Valkey
  shared_keys.go, shared_wire.go key layout; encoding of amounts; decoding of replies (fuzzed)
  members.go                     heartbeat, generation, safe point, the cut across instances
  sweep.go                       expired reservations
  breaker.go, fallback.go        the store that fails: breaker, deferred settles, per-instance counters
  lua/*.lua                      nine scripts, embedded
  memory.go, periods.go, reconcile.go   changed: the reconciler takes a PeriodStore; Memory gains Seed
internal/config/                 keys limits.store.*, shutdown.readiness_delay; Fingerprint
internal/resolver/limits.go      limit state of a degraded admission; fail fast
internal/server/                 readiness delay; check "counter-store"
internal/telemetry/              store instruments
cmd/pandokos/serve.go            wiring by limits.store.kind
deploy/compose/replicas/         compose.yaml, compose.haproxy.yaml, compose.traefik.yaml,
                                 haproxy/haproxy.cfg, traefik/*.yaml, valkey/valkey.conf, setup.sh
test/valkey/                     compose.yaml (test server), compose.valkey8.yaml, compose.sentinel.yaml,
                                 up.sh, down.sh; package sentinel (tag sentinel)
test/valkeytest/                 gate, a key prefix per test, the fault proxy
test/replicas/                   three processes on one PostgreSQL and one Valkey
test/compose/replicas_test.go    the reference with each load balancer (tag compose, CI only)
test/drill/, test/upgrade/       one case each
docs/operations/replicas.md, load-balancer.md   new guides
docs/adr/0078-…, 0079-…
```

## 5. Architecture

### 5.1 The request path, as changed

Nothing changes before the reservation. `resolver.Limits.Reserve` still reads the tenant's rules
from the rule cache (PostgreSQL only on a miss, as today) and calls `limits.Store.Reserve`. With
`limits.store.kind: memory` (the default) everything is as in v0.3. With `valkey`:

| Step | Round trips to Valkey | PostgreSQL |
|---|---|---|
| Reserve, counters known to this instance | 1 (`reserve`) | none |
| Reserve, a period counter this instance has not seen in this generation | 1 (`reserve` answers "not loaded") + the load (ledger aggregate on the worker pool, as today's first use) + 1 (`install`) + 1 (`reserve`) | the load only |
| Settle or release | 1 (`settle`) | none |
| A request no rule applies to | 0 | none |

`Reconciler.Ensure` asks the store which counters need a load before every reservation with period
limits; for the shared store that question is answered from a local set of counters known loaded in
the current generation, so it costs no round trip, and the script is the authority: it answers
"not loaded" when the set was wrong and the existing retry path loads and reserves again (D-7).
T-1170 counts the commands.

### 5.2 Topology, client, connection

- **Topologies** (maintainer decision 1). A single primary, or a primary found through Sentinel by
  the client (`limits.store.valkey.sentinel.master_name` set: `addresses` are then the Sentinels).
  Valkey Cluster is not supported in v0.4. Only the primary is ever read or written. The client keeps
  one pipelined connection (`PipelineMultiplex -1`), see the revision of 2026-12-01 in §13.
- **Server.** Valkey 8.0 or later; the tests and the reference run 9 (pinned by digest), one CI leg
  runs 8 (O-2). The scripts use only commands that Redis 6.2 has, so that "any server speaking the
  Redis protocol" (ADR 0012) stays plausible, but only Valkey is tested and supported.
- **Server settings the store relies on**, stated in the guide and checked where the store can read
  them (`INFO`): `maxmemory-policy noeviction` (anything else is the warning `counter store may
  evict keys`); persistence is the operator's choice and correctness never depends on it (§5.7).
- **Client library: `github.com/valkey-io/valkey-go`** (D-2, O-1): Apache-2.0, maintained by the
  Valkey project, Sentinel in the client, a script helper that sends `EVALSHA` and falls back to
  `EVAL`, pure Go (the image is built with `CGO_ENABLED=0`), `go 1.26.0` like the product. It is
  imported by `internal/valkey` only (T-R104). Client-side caching is disabled; commands that write
  are never retried by the library.
- **`internal/valkey`** exposes what `limits` needs and nothing of the library:

  ```go
  type Options struct {
      Addresses []string; SentinelMaster string
      Username string; Password, SentinelPassword config.Secret // read from files by config
      TLS *tls.Config        // nil only with tls.mode disable
      Timeout, ConnectTimeout time.Duration
      Logger *slog.Logger
  }
  func New(o Options) (*Client, error)             // dials lazily; never logs a password
  func (c *Client) Run(ctx context.Context, s *Script, keys, args []string) (Reply, error)
  func (c *Client) Do(ctx context.Context, cmd ...string) (Reply, error) // the few plain reads
  func (c *Client) Close()
  func NewScript(name, body string) *Script
  func Class(err error) string // "timeout", "unavailable", "auth", "script", "other"
  ```

  `Reply` is a tree of integers, strings and arrays copied out of the library's type. `limits`
  declares the interface it uses (`Scripter`: `Run`, `Do`) and never imports `internal/valkey`
  (T-R40 keeps its allow-list); `cmd/pandokos` passes the client.
- **Security** (D-3). TLS with verification of chain and name by default
  (`limits.store.valkey.tls.mode: verify-full`, `disable` is the acknowledged alternative, as for
  the database). Authentication is required: `limits.store.valkey.password_file` (and an optional
  `username` for an ACL user); `serve` refuses `kind: valkey` without it. The password is a
  `config.Secret`: never in the configuration dump, a log line or an error text. The guide gives
  the ACL of the reference (key pattern `<prefix>:*`, the commands of §5.4) and T-1171 runs the
  store as that user. No value of a caller ever becomes script text: scripts are constant, embedded
  files; identifiers travel as `KEYS` and `ARGV` (T-R105).
- **What Valkey holds** (ADR 0055 is about logs and traces and does not apply; the rule applied here
  is the one of the package: numbers and identifiers only). Keys contain tenant, service account,
  key or mapping, provider and model **identifiers**, a metric, a currency code and a period start;
  values are counts, token counts, costs and times. No name, no model name, no content, no
  credential, no key material, no request body. A reservation record holds the request ID. Valkey is
  therefore inside the installation's trust boundary like PostgreSQL: who can write it can lift or
  exhaust a tenant's limits; who can read it sees which tenants are active and how much they spend.
  The security model gains these rows (plan E).

### 5.3 Keys

`P` is `<limits.store.valkey.key_prefix>:1` (default `pandokos:1`; `1` is the layout version, §5.20).
`{t}` is the tenant's ID in braces: every key of one tenant shares the hash tag, although Cluster
is not supported (D-4). `<c>` is the counter ID: the fields of `counterKey` (memory.go) joined by
`|` — subject kind (`t`, `s`, `k`), subject ID, provider ID, model ID, metric (two letters), currency,
and for a period counter the period start in Unix seconds. A field is an identifier of the product;
the encoder escapes `|`, `{`, `}` and `%` so that the mapping is injective (T-1148).

| Key | Type | Holds | Lifetime |
|---|---|---|---|
| `P:gen` | string | the generation: 22 random characters | 15 s, renewed by every heartbeat |
| `P:mem:seen` | sorted set | instance ID → server time of its last heartbeat (ms) | removed by `beat` after the member lifetime |
| `P:mem:safe` | sorted set | instance ID → its safe point (Unix s, §5.9) | with `seen` |
| `P:mem:info` | hash | instance ID → `1 <version> <digest> <key=fingerprint,…>` (§5.14) | with `seen` |
| `P:exp` | sorted set | `<tenant>/<reservation ID>` → expiry (server ms) | entry removed by settle or sweep |
| `P:lk:sweep` | string | the instance that sweeps | 10 s |
| `P:{t}:m` | hash | the tenant's period state: `g` generation, `e` epoch, `c` cut (Unix s, a whole minute), `s` since (server s) | 1 h, renewed by every reserve with a period limit, install and fold |
| `P:{t}:ix` | set | the counter IDs of the tenant's period counters | as `m` |
| `P:{t}:lk` | string | the instance that folds the tenant | 60 s |
| `P:{t}:r:<id>` | hash | a reservation: `x` expiry, `a` admission second, `m` start minute, `q` request ID, `d` digest of its limits, `k` tokens, `L` its limits (for the sweeper) | until its expiry + 1 h; deleted by settle or sweep |
| `P:{t}:g:<c>` | sorted set | a concurrency counter: reservation ID → expiry (ms) | until the latest expiry |
| `P:{t}:w:<c>` | hash | a rate window: `n` newest second; `<second>` → amount | 62 s after the last write |
| `P:{t}:p:<c>` | hash | a period counter: `e` epoch, `c` cut, `b` base, `l:<minute>` live, `r:<minute>` reserved, `o` reservations outstanding, `ps`, `pe` period | until period end + horizon + 1 h |

These are "the same keys" of the epic 5 history: one counter per `counterKey`, as in `Memory`.
Memory for one active tenant is a few hundred bytes per counter plus about 40 fields per period
counter (the minutes between the cut and now); the guide gives the formula and the benchmark its
measure.

### 5.4 Scripts

Nine scripts in `internal/limits/lua`, each with a header that states this contract; T-R105 holds
header, Go constants and this table together. Common rules:

- Every key a script touches is in `KEYS`; `KEYS[1]` is always `P:gen`. No key name is built in a
  script.
- `ARGV[1]` is the clock override in milliseconds, empty in production: the script then reads
  `TIME` (§5.6). Only test files of package `limits` can set it (T-R105).
- A reply is an array whose first element is a status: `0` done, `1` refused, `2` not loaded,
  `3` not outstanding, `4` stale (a compare-and-set did not match), `5` before the cut, `6` lease
  held by another. A violated contract (unknown kind, digest mismatch, duplicate reservation ID, a
  number out of range) is an error reply `PKERR <word>`: a defect, logged with its class, never
  retried.
- A script that answers anything but `0` has changed nothing, except that `reserve` and `settle`
  drop entries of a concurrency set that have expired and seconds of a window that have left, and that `settle`
  of a record of another generation (answer `[3]`) frees that record's concurrency slots and the record itself
  (windows and period counters are left alone).
- Amounts are integers below 2^53; a cost is two integers (§5.5).

| Script | `KEYS` after `gen` | Does | Answers |
|---|---|---|---|
| `reserve` | `exp`, `m`, the record, one key per limit in request order | The semantics of `Memory.Reserve`, line by line (below) | `[0, at_ms, expires_ms, counted…]` · `[1, at_ms, first, remaining, retry_ms, reset_ms, over, n, index…]` · `[2, n, index…]` · `[5]` |
| `settle` | `exp`, `m`, the record, one key per limit | Mode `s` settle, `r` release, `x` expire. Deletes the record; if it was absent: `[3]`. Then `Memory.finish` | `[0, at_ms, used…]` (what each period counter counts minus what is reserved, for the thresholds) · `[3]` |
| `install` | `m`, `ix`, the period counters to create | Creates the tenant's state when it is absent or of another generation (new epoch, the cut given, `s` = now); creates each counter that is absent or of another epoch with the base, the cut and the live minutes given; leaves an existing one alone. A cut given behind an existing state's cut creates nothing (a counter behind the tenant's cut would be dropped by the next fold with its live minutes): the caller reads the ledger again up to the cut in force | `[0, cut_in_force, epoch, created…]` · `[4, cut_in_force, epoch]` |
| `foldbegin` | `m`, `lk` | Takes the fold lease for the caller (60 s) unless another holds it | `[0, cut, epoch]` · `[6]` · `[2]` |
| `foldapply` | `m`, `lk`, up to 64 period counters | Needs the caller's lease and the epoch given. Per counter, only if its cut equals the cut expected: `b` += delta, the fields `l:` and `r:` of minutes before the new cut are deleted, `c` = the new cut | `[0, status…]` per counter `0`, `4` or `2` · `[6]` |
| `foldend` | `m`, `lk` | `m.c` = max(`m.c`, the new cut); gives the lease back if the caller holds it | `[0, cut]` |
| `rebase` | `m`, `lk`, up to 64 period counters | Needs the lease. Per counter, only if its cut equals the cut expected: `b` = the value given | `[0, status…]` |
| `beat` | `mem:seen`, `mem:safe`, `mem:info` | Renews or creates the generation (15 s); records the caller's heartbeat, safe point and info; removes members silent for longer than the member lifetime | `[0, generation, created, server_ms, members, min_safe, digests]` (`digests`: how many different settings digests the members have) |
| `leave` | `mem:seen`, `mem:safe`, `mem:info` | Removes the caller | `[0]` |

**`reserve`, precisely.** Arguments: the reservation ID, the request ID, the lifetime in ms, the
request's start in Unix seconds (the instance's clock: it is the instant the ledger will record),
the digest of the limits, the estimated tokens, and per limit: kind (`g` concurrency, `w` window,
`p` period), maximum, amount (for a cost: maximum in millionths and the amount as two integers),
period start and end.

1. `now` = `TIME`, never before the newest second any window of the request has seen.
2. Period preconditions, before anything is looked at: with a period limit, the tenant's state must
   exist with the current generation, else `[2]` naming every period limit. A period counter exists
   when its key exists **and** its epoch is the state's. A period limit without a counter whose
   period started before the state's cut: `[2]` naming those limits. A request start before the cut
   of a counter it would touch: `[5]`.
3. Every limit is examined, in order; the first without room is the refusal and the longest wait
   over all without room is `retry_ms`:
   - *concurrency*: entries with score ≤ `now` are removed; room when the cardinality is below the
     maximum; `retry_ms` 1000, `reset_ms` 0.
   - *window* (ADR 0048 point 3: 61 buckets of one second): seconds ≤ `now_s − 61` are removed; the
     count is the sum of the rest; room when count + amount ≤ maximum. Without room: `remaining`,
     `over` when the amount alone exceeds the maximum (then `retry_ms` 60000), else `retry_ms` is
     the time until enough of the oldest seconds have left, between 1 s and 61 s, and `reset_ms` the
     time until the newest counted second leaves: `window.leaves` and `window.reset`.
   - *period* (ADR 0051): counted = `b` + the sum of `l:`; a maximum of 0 never refuses; room when
     counted + amount ≤ maximum, for a cost with the two-integer comparison; without room
     `remaining` is the maximum minus counted, floored to millionths and never negative, `over` when
     the amount alone exceeds the maximum, `retry_ms` = `reset_ms` = the time to the period's end
     as the caller gave it, at least 1 s.
4. With any refusal: `[1, …]` with the indexes of the period limits without room (the caller offers
   the `exhausted` event, §5.8); nothing is written.
5. Otherwise, atomically: the record is written with its expiry; `exp` gains the reservation;
   each concurrency set gains the reservation with its expiry; each window adds the amount to the
   second `now_s` (a request counts 1, a token window the estimate); each period counter is created
   if absent (epoch of the state, cut = the state's cut, base 0), adds the amount to `l:<minute>`
   and to `r:<minute>` of the request's start minute and increments `o`; lifetimes are set as in
   §5.3; the state and the index are renewed for an hour. The answer carries what every period
   counter now counts (the instance keeps it for §5.12).

**`settle`.** The estimate comes from the record, not from the caller; the caller's limits must
match the record's digest. Concurrency: the entry is removed. Request window: unchanged on settle,
minus 1 at the admission second on release if that second is still counted. Token window: the
admission second is corrected by actual minus estimate (release: minus the estimate) while it is
counted. Period: if the start minute is not before the counter's cut and the counter is of the
state's epoch, `l:<minute>` += actual − estimate (release: − estimate); `r:<minute>` −= estimate;
`o` −= 1; otherwise nothing (the ledger has it). Mode `x` is a release that the sweeper asks for.

`ErrNotOutstanding` is status `3`; `ErrNotLoaded` is status `2`.

### 5.5 Numbers

Valkey's scripts compute in doubles, exact for integers below 2^53.

- Requests, tokens, limits: integers. A limit is at most 10^12 (10^15 millionths for a cost) by the
  constraint of migration 0010, a counter is refused beyond 2^53 − 1 (`PKERR range`); neither is
  reachable in practice and T-1149 tests the edge.
- **Cost**: the ledger keeps 18 fraction digits (`numeric(38,18)`). A cost crosses the boundary as
  two non-negative integers, `micro` (whole millionths of the currency unit) and `rem` (the rest,
  in units of 10^-18, below 10^12): value = micro·10^-6 + rem·10^-18. The script adds, subtracts
  and compares pairs with carry and borrow; a maximum is `(max, 0)`. The encoder refuses a decimal
  with more than 18 fraction digits or a `micro` of 2^53 or more: the request is then one whose
  limits could not be verified (it never happens with prices of at most 12 fraction digits per
  million tokens; T-1149 asserts it for the largest scale the price tables accept).
- `shared_wire.go` holds the encoder and the decoders of every reply and of the member info; they
  take bytes that came over the network and are a fuzz target (`FuzzDecodeStoreReply`, T-1151).
- T-1167 compares the script's arithmetic with `pricing.Decimal` on random amounts and at the
  boundary: equal to the limit admits, 10^-18 above refuses.

### 5.6 Time

- **Windows, slots and expiries use Valkey's clock** (`TIME` inside the script; maintainer
  decision 1): three instances with three clocks share one window. Time never goes back in a window
  (the newest second is kept, as in `window.advance`), which also covers a failover to a server
  whose clock is behind.
- **The minute and the period of a request use the instance's clock**: the request's start is what
  the usage record carries, and the counter must agree with the ledger (ADR 0050). This is the one
  place where the instances' clocks matter; the two minutes of margin in the horizon are the
  tolerance.
- **Skew is measured, not assumed.** Every heartbeat estimates the instance's clock minus the
  server's (the server's time taken at the middle of the round trip), with an error of at most half the
  round trip: the gauge `pandokos.limits.store.clock_skew` shows the estimate; above 2 s the warning
  `clock differs from the counter store` (at most once a minute); at 60 s or more, half the margin, the
  readiness check `counter-store` fails with the store reachable, so the load balancer stops using an
  instance that would put requests in the wrong minute (D-9, O-9). Each decision changes only when the
  whole interval, estimate plus or minus half the round trip, is on one side of its threshold (beyond:
  warn / not ready; within: clear); an interval that straddles it keeps the previous decision, and on
  first contact, with none, counts as within.
- The clock override of the scripts exists for the property tests, which need a clock they move.

### 5.7 Generation, epochs, a store that lost its data

Correctness must not depend on what Valkey kept (maintainer decision 1). Three mechanisms, each
lazy: nothing scans.

1. **The generation** is a random token under `P:gen` with a lifetime of 15 s, renewed by the
   heartbeat of every instance (every 5 s). It is created by the first heartbeat that finds none.
   It disappears, and a new one appears, when the server restarted empty, when it restarted from a
   snapshot older than 15 s (expiry times are absolute, so a key that expired while the server was
   down is dropped at load), when a replica promoted by a failover had fallen more than 15 s behind,
   and when nothing renewed it for 15 s (every instance was down or cut off: nobody counted). A
   restart from a file less than 15 s old, or a failover that lost less, keeps the generation: what
   was lost is at most those seconds of reservations and settlements, bounded below.
2. **A tenant's period state names the generation it was installed in.** `reserve` treats a state of
   another generation as absent: status `2`, the instance loads from the ledger and installs. So a
   change of generation reloads `base` from the ledger for every tenant, at its next request.
3. **A period counter names the epoch of its tenant's state.** A new state has a new epoch;
   counters of an older epoch are never read and are overwritten by `install` or left to expire. A
   state also expires after an hour without use, like `Memory` drops an idle tenant: the next use
   loads again.

What a change of generation costs, stated in the guide:

| Kind | After a loss | Bound |
|---|---|---|
| Rate windows | Start empty | A tenant can be admitted up to twice its rate in the minute of the loss |
| Concurrency | Starts empty; requests in flight are not counted | Up to twice the limit until those requests end |
| Period counters | Reloaded: `base` from the ledger before the new cut, live minutes from the ledger after it | Requests in flight at the loss are missing until the cut passes them: at most horizon + interval + 1 minute (18 m 30 s with the defaults; the cut is rounded down to the minute, §13), then exact |
| Reservations in flight | Their settle answers "not outstanding", frees the slots and the record of a finished request, and leaves windows and period counters alone (deferred settles free them at recovery) | No double count: the ledger adds them at the fold |

A generation change is the warning `counter store restarted` and the counter
`pandokos.limits.store.generation_changes`, once per instance and change. The instance also forgets
its set of counters known loaded.

Eviction, or a single key lost, is covered by the same rules: a missing period counter whose period
began before the cut is loaded; one that began after is born empty with the tenant's cut and
receives the ledger's figures at the next folds; a missing window or slot set starts empty.

### 5.8 The Go side

**One interface for both stores** (D-6). `reconcile.go` takes it instead of `*Memory`:

```go
// PeriodStore is a Store whose period counters follow the ledger.
type PeriodStore interface {
    Store
    Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error)
    NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error)
    Missing(ls []Limit) []Limit // from what the last Reserve or NeedsLoad said; no I/O
    Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error
    Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (done bool, err error)
    Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error
    PeriodTenants(ctx context.Context) ([]tenant.ID, error)
    Periods(ctx context.Context, t tenant.ID) ([]Period, error)
    CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error) // cuts of counters that differ from the tenant's
    Counted(ctx context.Context, l Limit) (Amount, bool, error)
    Outstanding(ctx context.Context) (int, error)
    Sweep(ctx context.Context, now time.Time) (int, error)
}
```

`Memory` keeps its methods and its behaviour; `limits.Local(m *Memory) PeriodStore` adapts it (no
error, `CutPoints` empty). `Shared` implements it over a `Scripter`. `PeriodTenants` of `Shared` is
the set of tenants this instance reserved a period limit for in the last hour: an instance folds
what it serves, and a tenant nobody serves needs no fold.

**`Shared`.**

```go
type SharedOptions struct {
    Conn     Scripter         // required
    Prefix   string           // "pandokos:1"
    Instance string           // the process's service.instance.id
    Logger   *slog.Logger     // required
    Events   EventSink
    Horizon  time.Duration
    Timeout  time.Duration    // of reserve, settle, release; background calls get max(1 s, 10 × Timeout)
    ConnectTimeout time.Duration // the whole first contact; a heartbeat after a failure waits max(background, this) (§13)
    Info     string           // version and settings fingerprint, published with the heartbeat
    Pending  func() (time.Time, bool) // the ledger writer's oldest pending start
}
func NewShared(o SharedOptions) (*Shared, error)
func (s *Shared) Run(ctx context.Context)            // heartbeat every 5 s, sweep every 5 s
func (s *Shared) Leave(ctx context.Context) error    // at shutdown, after the ledger is flushed
func (s *Shared) MinSafe() (time.Time, bool)         // of the other live members, from the last beat
func (s *Shared) Stats() SharedStats                 // calls and durations by operation, members, skew, generation changes, expired
```

- A reservation ID is `<request ID>#<instance>#<sequence>`: unique across instances without a
  round trip. `Reservation.At` is the server's time, `Expires` the server's expiry.
- **Fold.** `Fold(t, pieces, cut)` takes the lease (`foldbegin`; held by another: `done` true,
  nothing to do), computes each counter's delta from the pieces with `amtOfSum`, exactly as
  `Memory.Fold`, sends `foldapply` in chunks, then `foldend`. It answers `done` false, changing
  nothing more, when a counter has a period boundary, a cut strictly inside a piece, or a cut before the
  first piece (the reconciler reads again from the earliest counter cut): the
  reconciler reads again with those points (`cutPoints` now adds `CutPoints`). The existing retry
  loop (`foldAttempts`) is unchanged.
- **Events** (thresholds, exhausted). The store holds no mark. After a settle the instance compares
  each period counter's `used` with the marks of the limit and offers the event to the `EventSink`;
  after a refusal it offers `exhausted`. It remembers what it offered (rule, period, percent) so as
  not to offer it at every request; `limit_event` has the unique key `(tenant, rule, period_start,
  kind, percent)` and the insert is `ON CONFLICT DO NOTHING`, so three instances record one event
  (T-1177).
- **The property tests** (`property_test.go`, `property_periods_test.go`,
  `currency_property_test.go`, `zone_property_test.go`) run "unchanged" in this sense: the
  schedules, the reference model, the seeds and every assertion are the same code; the field that
  held a `*Memory` holds a `PeriodStore` built by a factory, and each test function gains a twin
  that passes the `Shared` factory (T-1161). No assertion may branch on the store (T-R105 reads the
  files for it). T-1162 adds a differential run: the same random operations on both stores with one
  clock give the same decisions, refusals, counts and expiries.

### 5.9 The cut across instances

ADR 0051 point 2 defines the cut by one instance's clock and one writer's queue. With several
(maintainer decision 4):

- Every instance publishes with its heartbeat a **safe point**: `min(now − horizon, the start of
  the oldest record handed to its ledger writer and not yet committed)`, on its own clock, with its
  own horizon (the two keys the horizon is computed from are `instance` settings). It says: every
  request this instance started before this instant has ended and its record is committed, rejected
  or lost.
- **The cut is the minimum of the folding instance's own safe point and the safe points of every
  live member**, truncated to the minute. `Reconciler.cut` takes `Shared.MinSafe` as one more
  bound; the reconciler refreshes it with a `beat` just before a pass.
- A member is live until it has been silent for the **member lifetime, which is the horizon** of the
  instance that runs `beat` (D-11): a crashed instance holds the cut back for at most one horizon
  after its last heartbeat, which `pandokos.limits.cut_lag` shows (it can reach twice the horizon),
  then it is forgotten. Its records still in memory died with it: "lost", in the terms of ADR 0051.
- An instance that stops cleanly calls `leave` after its ledger is flushed, and holds nothing back.
- The cut never moves back: `foldend` takes the maximum, every counter's cut only grows by
  compare-and-set.
- An instance cut off from Valkey but still serving (`allow`, §5.12) is forgotten after the member
  lifetime while its records keep arriving in the ledger. They are still folded correctly as long
  as each is committed before the cut passes its start, which the horizon guarantees for a writer
  that is not stuck; a record committed later than that is added by the hourly rebase. The guide
  states it.

### 5.10 One fold per tenant and interval

Two instances that fold the same interval into the same counter would count it twice (maintainer
decision 3). The design makes that impossible by construction and avoids the wasted work by a lock:

- **Correctness: compare-and-set in the script.** `foldapply` adds a delta to a counter only if the
  counter's cut is the one the delta was computed from, and moves the cut in the same script. A
  second fold of the same interval finds another cut and changes nothing. `rebase` has the same
  guard. This holds whatever happens to locks, clocks and processes. A counter that is behind the tenant's
  cut (created by an install or a reserve while a fold ran) is brought forward from its own cut, never deleted, and
  the reconciler reads the ledger from the earliest of the tenant's cut and the cuts of its counters.
- **Economy: a lease in Valkey, per tenant** (`P:{t}:lk`, 60 s, taken by `foldbegin`, returned by
  `foldend`, expiring by itself after a crash). An instance that does not get it skips the tenant.
- **Why not a PostgreSQL advisory lock** (the alternative of decision 3): a session lock does not
  survive a pooler in transaction mode, which `database.address` may be; a transaction lock would
  hold a connection of the worker pool (5 by default) for the whole fold; and a lock should fail
  with the thing it protects: when Valkey is unreachable there is nothing to fold. With the
  compare-and-set the lock is not what makes the fold safe, so it can be the cheap one (D-10).
- A fold interrupted half-way leaves some counters at the new cut and some at the old: each is
  consistent by itself (a counter holds live minutes from its own cut on). The next pass reads the
  pieces again with the counters' cuts as cut points and completes it (T-1174).

### 5.11 Expired reservations

A reservation of a crashed instance is never settled. It expires on its own (maintainer decision 1):

- **Concurrency** needs nobody: a slot is an entry with its expiry, and entries past it are not
  counted.
- **Windows and period counters** get the estimate back from the **sweeper**: every instance tries
  every 5 s to take `P:lk:sweep` (10 s); the holder reads up to 256 expired entries of `P:exp`, reads
  each record and runs `settle` in mode `x`, which is idempotent by reservation ID. Late sweeping
  only keeps an estimate counted for longer: the safe direction.
- An expiry is now a normal event after a crash, not a defect (ADR 0048 point 6 said "in process an
  expiry is a defect"; that stays true for `kind: memory`). With the shared store it is the warning
  `limit reservations expired` with a count, per sweep, and the existing counter
  `pandokos.limits.reservations_expired`; the guide says to alert on growth without a crash.

### 5.12 The store that fails

`limits.on_store_failure` keeps its two values and its meaning (maintainer decision 2). What is new
is a store that can be unreachable, slow, or back.

The client holds a single pipelined connection to the primary, so a failed connection is replaced once and
every call that follows enforces at once; no timeout is set on the client, §13 says who bounds what.

**Timeout and breaker** (D-12). Reserve, settle and release wait at most
`limits.store.valkey.timeout` (default 100 ms). A breaker per process keeps the mode from changing
per request: it **opens** after 5 consecutive calls that failed by timeout or connection (not by a
refusal or a script status), or when a heartbeat fails; while open no request waits for Valkey;
a probe (`beat`) runs at most once a second (until a heartbeat has ever succeeded it waits `connect_timeout`, afterwards
max(1 s, 10 x timeout, `connect_timeout`), since it may have to dial again: so against a store that accepts but does not
answer each probe takes that long and the probes are slower); it **closes** after 3 consecutive probes that succeeded and at
least 2 s open. Each change is one log line (`counter store unreachable`, error;
`counter store reachable`, info, with the length of the outage) and one increment of
`pandokos.limits.store.mode_changes`; `pandokos.limits.store.degraded` is 1 while open.

**`refuse`** (the default), breaker open or call failed: a request that has limits is refused with
`503 unavailable` and `Retry-After`, as a counter that cannot be loaded is today; nothing is
forwarded. A request no rule applies to is served: it never touched the store. The readiness check
`counter-store` fails while the breaker is open, so a load balancer moves traffic to instances that
still reach Valkey (§5.13).

**`allow`**: the instance degrades to its own counters (`limits.Fallback`, which wraps `Shared` and
a `Memory` created at the moment of opening):

- Rate windows and concurrency start empty in the instance. With N instances a tenant can be
  admitted up to N times its rate and N times its concurrency while the outage lasts.
- A period counter starts from **the last value this instance read from Valkey for it** (every
  `reserve` answer carries what the counters count; the instance keeps the last per counter, at
  most 100 000 counters, least recently used dropped), seeded with `Memory.Seed`, and counts on
  from there alone.
- A period limit this instance has no value for (a tenant or a limit it has not served in this
  generation) is **not verified**: the request is admitted without it (ADR 0051 point 5), through
  the existing path (`Missing`, `limit counters unavailable`).
- Every admission in this mode has `limit_state: unverified` in its usage record and in the request
  line, and counts in the existing metric of unverified admissions.
- **Limit rules** still come from PostgreSQL through the rule cache and **always refuse** when they
  cannot be read; this mode changes nothing there.
- **On recovery nothing is pushed.** The local counters are dropped once their reservations have
  ended (a reservation settles in the store that took it). What the instance admitted during the
  outage is in the ledger and reaches `base` when the cut passes it. **The undercount window**: for
  at most horizon + interval + 1 minute (the cut is rounded down to the minute, so the bound is up to one minute longer than the horizon and the interval: 18 m 30 s with the defaults; §13) after a request of the outage started the
  shared period counters do not contain it, so a quota or budget can be exceeded by at most what
  was admitted during the outage and not yet folded. Rate windows and slots are right again 61 s
  and one reservation lifetime after recovery.

This reconciles ADR 0012 ("continue with per-instance counters") with ADR 0051 point 5 ("admit
without the limits that could not be verified"): per-instance counters where the instance has a
basis, unverified where it has none. ADR 0078 amends both texts.

**Between reserve and settle** (both behaviours). A settle or release that fails because the store
cannot be reached is not lost: it goes to a queue in the instance (at most 10 000, each kept until
its reservation's expiry) and is sent when the breaker closes. It is safe to send late and to send
twice: settle is idempotent by reservation ID, corrects a window only while its second is counted
and a period counter only while its minute is live. Without this, a blip of a second would leave
every slot in flight taken for the whole reservation lifetime. A `reserve` whose answer was lost
(timeout) queues a release of its ID for the same reason. An entry dropped (queue full, expired) is
counted (`pandokos.limits.store.deferred` with `result`) and, once per recovery, the warning
`limit settles dropped`; the reservation then expires by itself. This is not the pushing of local
counts that decision 2 excludes: nothing counted locally is sent, only the end of reservations the
shared store itself holds (O-6).

| Failure | `refuse` | `allow` | Test |
|---|---|---|---|
| Unreachable before reserve | 503 for requests with limits, fail fast once open; not ready | Per-instance counters, `unverified` | T-1178, T-1189 |
| Unreachable between reserve and settle | Settle deferred, applied once at recovery | The same | T-1179 |
| Slow | The call ends at the timeout; then as unreachable | The same, then degraded | T-1180 |
| Restarted empty, or the generation lost | Counters reload from the ledger; windows and slots empty (§5.7) | The same | T-1168, T-1181 |
| Back after an outage | Enforces at once | Shared again; no double count; undercount bounded as above | T-1182 |
| Flapping | At most one mode change per 2 s | The same | T-1183 |
| Sentinel failover | As unreachable for the time of the failover, then as "restarted" or nothing lost | The same | T-1205, T-1206 |

### 5.13 Readiness, start, stop

- **Readiness check `counter-store`** (registered only with `kind: valkey`). It fails while the
  breaker is open **and** the behaviour is `refuse`; with `allow` it passes (the instance serves by
  design) and the gauge and the log tell. It fails in both behaviours at a clock skew of 60 s or
  more (§5.6). O-5.
- **Start.** `serve` does not exit when Valkey is unreachable at start: the breaker starts open
  after one attempt bounded by `connect_timeout`, and the rules above apply. The attempt is the whole
  first contact under one deadline: the heartbeat script and the reads that follow it (INFO memory,
  the members' settings). With the store reachable, the first heartbeat registers the instance
  before the listeners accept, and the line `counter store ready` gives topology, TLS and the number
  of members; a read that the deadline cut is sent again with the next heartbeat (its warning comes
  then).
- **Stop.** Today a signal turns readiness to 503 and closes the listener at once; a load balancer
  that has not yet seen the failed check sends new connections to a closed port. New key
  **`shutdown.readiness_delay`** (duration, default `0s`, at most `60s`, scope `instance`): after
  the signal `/readyz` answers 503 and the listener keeps accepting for this long, then closes and
  the drain starts as today. The Compose reference sets `5s`, above the load balancers' time to
  notice (2 checks at 2 s). With `0s` nothing changes for a single instance (D-14, O-3). After the
  drain and the ledger flush the instance calls `leave`.
- The stop grace of the reference becomes 50 s (5 s delay + 30 s drain + ledger flush).

### 5.14 Agreement on `installation` settings

ADR 0077 gave every key a scope and left enforcement to this sprint (maintainer decision 6: include
if cheap). It is cheap with the member registry:

- `config.Fingerprint(c *Config) map[string]string`: for every key of scope `installation`, the
  16 hexadecimal characters of the 64-bit FNV-1a hash (`hash/fnv`, not cryptographic: an equality
  check, not the protection of a secret) over the key name, a NUL byte and its effective value (§13).
  Only keys of scope `installation` are read, decided on the name before the value is read; values of
  secrets are never read (their keys are file paths, and paths of secrets are `instance`). The
  member info holds one digest of the whole map and the map itself (a few kilobytes).
- At start, and at any heartbeat whose answer shows that the members do not all have one digest, the
  instance reads `P:mem:info`, compares the other members' per-key fingerprints with its own and
  logs, once per difference set, the warning `installation settings differ` with the **names** of
  the keys (never a value) and the number of members that differ; the gauge
  `pandokos.installation.settings_mismatch` is the number of keys.
- **It warns; it does not refuse** (D-15, O-4). A rolling change of an installation setting (the
  step 0 of a key rotation changes `vault.kek.*` instance by instance) makes instances differ for
  minutes by design; refusing to start would forbid the procedure the guides prescribe.
- The limit of the check, stated: it sees only instances that reach the same Valkey with the same
  prefix. An instance left on `kind: memory` is invisible to it; the reference gives every replica
  one environment block for that reason.

### 5.15 The worker's jobs with several instances

Identical replicas each run every role (maintainer decision 3; there is no roles key today and
8.2 splits them). Every goroutine `serve` starts is in this table; T-R108 holds the table equal to
`serve.go`, and the failure reference gains the column "With several instances".

| Job | Why N instances are safe | Test |
|---|---|---|
| Ledger writer | One buffer per instance; rows are inserted, never updated; a request has one record, written by the instance that served it | T-1184 (every request has exactly one record), existing `TestShutdownRecordsEverything` |
| Partitions | The function takes a transaction advisory lock and `CREATE … IF NOT EXISTS` | T-1200 |
| Usage rollup | A state row per tenant locked for the pass (`LockUsageRollup`) | existing `TestRollupAtomicAndConcurrent` |
| Retention (usage, audit) | Deletes by range inside definer functions that lock the chain's anchor; a second run finds nothing | T-1196 |
| Tenant deletion | The `tenant_deletion` row is locked for each step; a step is idempotent | T-1197, existing `TestDeleterCrashResume` |
| Re-wrap after a key rotation | Data keys locked `FOR UPDATE` per tenant; a re-wrapped key no longer matches | T-1198 |
| Event relay | Leases per destination, `SKIP LOCKED`, cursor moved in the delivery's transaction | existing `TestRelayTwoWorkers`, `TestRelayCrashMidDelivery` |
| Event retention (janitor) | Deletes by age; a second run finds nothing | T-1199 |
| Price refresh, import at start | A transaction advisory lock; a dataset not newer than the one in force is skipped | T-1201 |
| Purge of sessions and idempotency keys | Deletes by expiry | T-1202 |
| Unlimited-traffic audit | One row per tenant and day by a unique key | T-1203 |
| Limit events | One row per rule, period, kind and percent by a unique key | T-1177 |
| Limit reconciler: load | `install` leaves an existing counter alone; two loads of one tenant are both consistent | T-1169 |
| Limit reconciler: fold and rebase | Compare-and-set per counter; a lease per tenant (§5.10) | T-1174, T-1176 |
| Sweep of expired reservations | A lease; `settle` idempotent by reservation ID (§5.11) | T-1166 |
| Notification listener; caches | Per instance by design: each hears every notification (§5.17) | T-1185, T-1186 |
| Key service token renewal | Per instance: each holds its own token | existing transit suite |
| Bootstrap-key warning; "no administrator" warning | Read-only; each instance logs | none needed (stated) |

The mechanisms in the second column were read in the code and the migrations (§12); a job whose
new test fails is a finding: it is fixed in this sprint and listed in the plan's step C8.

### 5.16 The Compose reference and the load balancers

`deploy/compose/replicas/` is a second reference beside the single-instance one (which stays the
quick-start): PostgreSQL 18, Valkey 9, `migrate`, three services `pandokos-1` to `pandokos-3` from
one YAML anchor (identical image, environment and secrets), and one of two overlays for the load
balancer. `./setup.sh` generates secrets as today plus the Valkey password and ACL file.

```
docker compose -f compose.yaml -f compose.haproxy.yaml up -d --wait
docker compose -f compose.yaml -f compose.traefik.yaml up -d --wait
```

- **Valkey in the reference**: one primary, TLS, an ACL user for Pandokos, `maxmemory-policy
  noeviction`, no persistence (`save ""`, `appendonly no`: nothing is lost that the ledger does not
  rebuild, and a restart with an old file is the case §5.7 handles anyway), on an internal network
  the load balancer is not attached to. Sentinel is documented and tested (§7) but not shipped as a
  Compose file (O-12).
- **Networks**: `edge` (the load balancer's published inference port), `management` (internal: the
  load balancer's administration entry point), `backend` (internal: load balancer to replicas),
  `database` and `counters` (internal), `egress` (replicas to providers). Published ports are on
  the host's loopback, as in the existing reference.
- TLS ends at the load balancer for clients and starts again to the replicas, which keep their
  listener certificates; the load balancer verifies them with the installation's CA.
  `listeners.admin.trusted_proxies` names the `backend` network.

**What any load balancer must do** (the guide's contract; both configurations implement it, T-R106
reads them and T-1207 to T-1213 run them):

| # | Requirement | HAProxy (3.4 LTS) | Traefik (v3.8) |
|---|---|---|---|
| 1 | Send a new request to the replica with the fewest in flight: streams last minutes, round robin piles them up | `balance leastconn` | **No least-connections strategy exists.** `strategy: p2c` (power of two choices: two servers at random, the one with fewer active connections) is the closest; with three servers it never picks the busiest of the pair. `leasttime` weighs time to first byte, which with models is the model's speed, not the replica's load, and is not used |
| 2 | Active health check on `GET /readyz` over TLS, 2 s interval, out after 2 failures, in after 2 successes | `option httpchk`, `check inter 2s fall 2 rise 2` | `healthCheck` path, interval, timeout |
| 3 | No response buffering: server-sent events reach the client as they are written | the default; `option http-buffer-request` absent; no compression | streaming responses are flushed at once; `responseForwarding.flushInterval` set to flush every write for anything else |
| 4 | Timeouts derived from the product's: request read ≥ `listeners.inference.read_header_timeout` + `limits.request_body_read_timeout` (40 s); response and inactivity ≥ `limits.max_request_duration` + 30 s (10 m 30 s); never shorter, or the load balancer cuts what Pandokos would have finished | `timeout http-request 40s`, `timeout server 630s`, `timeout client 630s`, `timeout connect 5s` | entry point `respondingTimeouts` (`readTimeout`, `writeTimeout`), servers transport `forwardingTimeouts` (`responseHeaderTimeout`, `dialTimeout`) |
| 5 | Retry on another replica only when the connection could not be opened; never resend a request that reached a replica | `retries 2`, `option redispatch`, `retry-on conn-failure` | the `retry` middleware, which reissues only when the backend could not be contacted |
| 6 | Drain: a replica that fails its check gets no new request; its requests in flight are left to finish | default behaviour of a server marked down | the same |
| 7 | The load balancer's own stop lets requests finish for the drain time | `hard-stop-after`, soft stop signal | `lifeCycle.graceTimeOut`, `requestAcceptGraceTimeout` |
| 8 | The administration API on a separate front end and port, attached to the internal network only, with its own backend to port 8081 | a second `frontend`/`backend` | a second entry point and router |
| 9 | No session affinity of any kind | no `cookie`, no `stick-table` | no `sticky`, not `hrw` |
| 10 | Pass `X-Forwarded-For`; the client's `Authorization` and body untouched; no access log of headers or bodies | defaults; `option forwardfor` | defaults |

The exact option names above were read in the vendors' documentation for the versions named; the
load-balancing strategies of Traefik were verified in its v3.8 reference (§12). The implementer
confirms each option against the pinned image by running it (plan D2): a configuration the image
rejects fails T-1207.

### 5.17 Caches and revocation across replicas

Nothing is added: every instance has its own listener connection and its own caches, and the
lifetimes are the guarantee (ADR 0030, 0033 point 6, 0035 point 5, 0049 point 4). The sprint proves
it with three processes (T-1185, T-1186), in two regimes:

- **Notifications arrive** (lifetimes set to 60 s so that only a notification can explain the
  result): a key revoked, a service account disabled, a tenant suspended, a credential replaced or
  disabled, a model's access removed, a limit rule changed, each through replica 1's administration
  API, is in force on replicas 1, 2 and 3 within 2 s (the documented "normally under one second",
  with margin for a loaded runner).
- **One replica cannot hear** (replica 3 reaches PostgreSQL through the pooler with no direct
  address, the configuration `TestRevocationBound` already uses): on replica 3 each change is in
  force within the lifetime of its cache (`cache.principal_ttl`, `credential_ttl`, `catalog_ttl`,
  `limits_ttl`, set to 3 s) plus 1 s, and on the others as above.

### 5.18 Configuration keys

| Key | Type, default | Scope | Meaning |
|---|---|---|---|
| `limits.store.kind` | `memory`, `valkey`; `memory` | installation | Where counters live. `memory`: this process, as before. `valkey`: shared |
| `limits.store.valkey.addresses` | list of `host:port`; none | installation | The primary; with `sentinel.master_name`, the Sentinels. Required with `kind: valkey` |
| `limits.store.valkey.sentinel.master_name` | name; empty | installation | Turns on discovery through Sentinel |
| `limits.store.valkey.sentinel.password_file` | path; empty | instance | Password of the Sentinels, when they have one |
| `limits.store.valkey.username` | name; empty | installation | ACL user; empty is the default user |
| `limits.store.valkey.password_file` | path; none | instance | Required with `kind: valkey` |
| `limits.store.valkey.tls.mode` | `verify-full`, `disable`; `verify-full` | instance | As `database.tls.mode` |
| `limits.store.valkey.tls.ca_file` | path; empty (system roots) | instance | |
| `limits.store.valkey.key_prefix` | `[a-z][a-z0-9-]{0,31}`; `pandokos` | installation | Two installations on one Valkey need two prefixes |
| `limits.store.valkey.timeout` | duration; `100ms`; 10 ms to 5 s | instance | One reserve, settle or release |
| `limits.store.valkey.connect_timeout` | duration; `2s`; 100 ms to 30 s | instance | |
| `shutdown.readiness_delay` | duration; `0s`; up to 60 s | instance | §5.13 |

`scopes` gains the exceptions above under the prefix `limits.` (installation). `validate` refuses
`kind: valkey` without an address or a password file, a `master_name` with fewer than one address,
and any `limits.store.valkey.*` key set with `kind: memory` is a warning, not an error. The warning
of `limits.on_store_failure: allow` is reworded to name both causes (ledger, counter store). The
heartbeat, the generation lifetime, the member lifetime, the breaker's numbers, the sweep and the
queue sizes are constants, documented, not keys (D-13, O-10).

`limits.max_request_duration` and `limits.request_body_read_timeout` stay `instance`: each
instance publishes a safe point computed with its own horizon (§5.9), so they need not agree.

### 5.19 Metrics, log lines, failure reference

**Instruments** (ADR 0062: a closed catalogue, attribute values from closed lists, no tenant; read
from snapshots at collection):

| Instrument | Kind | Attributes | Meaning |
|---|---|---|---|
| `pandokos.limits.store.calls` | counter | `operation` (reserve, settle, release, load, fold, rebase, heartbeat, sweep), `result` (ok, timeout, unavailable, error) | Calls to the counter store |
| `pandokos.limits.store.duration` | histogram, s | `operation` | Their duration, the answer included |
| `pandokos.limits.store.degraded` | gauge | none | 1 while the breaker is open |
| `pandokos.limits.store.mode_changes` | counter | `to` (shared, unreachable) | Changes of mode |
| `pandokos.limits.store.generation_changes` | counter | none | The store lost its data (§5.7) |
| `pandokos.limits.store.members` | gauge | none | Live instances seen at the last heartbeat |
| `pandokos.limits.store.clock_skew` | gauge, s | none | This instance's clock minus the store's, as the last heartbeat estimated it (within half its round trip) |
| `pandokos.limits.store.deferred` | counter | `result` (sent, dropped) | Settles and releases deferred during an outage |
| `pandokos.installation.settings_mismatch` | gauge | none | Installation settings that differ from another live instance |

Changed meaning: `pandokos.limits.cut_lag` follows the cut across instances (a crashed instance
shows here); `pandokos.limits.reservations_expired` "must stay at zero" only for `kind: memory`;
`pandokos.limits.counters` and `pandokos.limits.reservations` report, with the shared store, what
this instance holds locally (the degraded counters and the deferred queue), not the store's
contents. With `kind: memory` none of the new instruments has a series.

**Log lines** (each with its row in the log reference; no line names a tenant, a key of the store
or a value of a setting):

| Message | Level | Fields | When |
|---|---|---|---|
| `counter store ready` | info | `topology`, `tls`, `members` | The first contact |
| `counter store unreachable` | error | `error_class`, `on_store_failure` | The breaker opened |
| `counter store reachable` | info | `outage_ms`, `deferred` | It closed |
| `counter store restarted` | warn | none | The generation changed |
| `counter store may evict keys` | warn | `policy` | At first contact (or the first heartbeat after it that INFO memory answers), a policy other than `noeviction` |
| `clock differs from the counter store` | warn | `skew_ms` (last heartbeat's estimate, error within half its round trip) | While the warning is on by the interval rule (on if \|e\|−u > 2 s, off if \|e\|+u ≤ 2 s, else unchanged; so `skew_ms` can be below 2000 and, with heartbeats persistently over 4 s, the warning cannot clear), at most once a minute; not on a first contact that straddles |
| `limit reservations expired` | warn | `count` | A sweep released reservations |
| `limit settles dropped` | warn | `count` | Deferred settles were dropped |
| `installation settings differ` | warn | `keys` (names), `members` | §5.14 |

`limits ready` gains `store` (`memory` or `valkey`). `limit settle failed` keeps its meaning for
failures that are not unavailability.

**Failure reference**: a new section "1a. The counter store" with the rows of the table of §5.12
and of §5.7, each naming its log line, instrument, recovery and test; §6 gains the column and the
rows of §5.15; the row "Limit reconciler" names the lease and the cut across instances.

### 5.20 Versions running together, and what stays in 8.2

ADR 0075 point 5 says "no two versions at once" and defers rolling upgrades to epic 8. Decided here
(D-16, ADR 0079, O-8):

1. **Instances of one minor may run together**, whatever their patches: a patch release has no
   migration and one schema (ADR 0075 point 3), and from this sprint **a patch release does not
   change the counter layout or a script's contract** either (the layout version in the key prefix
   and the status codes are frozen within a minor). So a restart instance by instance, and a patch
   upgrade instance by instance, are supported with replicas. T-1188 tests the rolling restart with
   traffic and with the readiness delay; nothing is dropped but what a load balancer retries by
   rule 5.
2. **A minor upgrade stays stop, migrate, start** in v0.4. Two reasons, both facts: the previous
   release (v0.3.0) refuses a schema newer than its own, so nothing can roll from it whatever this
   sprint builds; and v0.3.0 has no shared store, so its instances would count alone beside the new
   ones. The upgrade to v0.4 with replicas is therefore: stop the instance, migrate, start N
   instances with the store. T-1195 tests it from the pinned previous release and checks that the
   counters of the new instances equal the ledger of the old one.
3. **The rule a rolling minor upgrade will need** is written now so that later migrations can be
   judged against it: a migration of minor N+1 must leave the schema usable by the binaries of
   minor N (add, never rename or drop, in the same minor); a binary accepts the schema versions of
   its own minor and of the next; a minor that changes the counter layout uses a new layout version
   in the prefix, and during such an upgrade each version counts in its own keys (limits are
   approximate by a factor of two at most until the old instances are gone, and period counters
   reload from the ledger). **The mechanism** (the binary's acceptance of the next schema, the
   compatibility test of every migration, the traffic test turned into a rolling one) **is 8.2**,
   where the epic already places "Upgrade test: rolling from the previous release with traffic":
   it needs v0.4.0 as the previous release, a rollout controller, and a migration to exist.
4. **Step 0 of the key rotation with replicas** (12.1): the procedure of the vault guide is run by
   T-1192 on three instances restarted one by one under traffic: at no moment does a credential
   fail to open.

### 5.21 Restore, drill, fuzzing

- **The counter store is not backed up.** After a restore of PostgreSQL the counters in Valkey
  describe a ledger that no longer exists: they count requests the restored ledger has lost. Left
  alone they are too high (the safe direction) until the hourly rebase. The backup guide gains one
  step after a restore, before the instances start: delete the generation
  (`valkey-cli … DEL <prefix>:1:gen`), which makes every instance reload from the restored ledger at
  its first request. No CLI command is added for one `DEL`.
- **The drill** gains the case R1 (T-1214): a restore with a Valkey that kept its data; without the
  step the counters exceed the restored ledger until the rebase (observed and recorded); with the
  step they equal it at the first request. The drill record is issued again, dated, with the case
  and the step (12.3 D-9: a new record when the procedure changes); T-R100 binds the new step.
- **Fuzzing**: `FuzzDecodeStoreReply` (the decoders of §5.5) joins `make fuzz`, the CI job and the
  table of the threat model (T-R107).

### 5.22 Items carried forward, each with its decision

| From | Item | Decision |
|---|---|---|
| Epic 5 | A Valkey `Store` over the same keys, `Reservation.Expires` as lifetime, same attribution of periods | §5.3, §5.4: the request's start decides minute and period; expiry in the record, the slot and `P:exp` |
| Epic 5 | The worker reconciles with the same cut, reading the oldest pending record of every instance | §5.9 |
| Epic 5 | A gateway without the worker role cannot load from the ledger and needs the shared store | Unchanged in 8.1 (every replica has every role and loads); 8.2 decides who loads. The degraded mode already does not read the ledger, so it will not change in 8.2 |
| Epic 5 | `limits.on_store_failure` covers a store that is really unreachable | §5.12 |
| Epic 5 | The property tests run against it unchanged | §5.8, T-1161 |
| Epic 5 | `pricing.default_currency` and `limits.time_zone` equal on every instance | §5.14: both are `installation`; a difference is a warning naming the key |
| Epic 5 | The cost of the budget path on the hot path, "here or in epic 8" | Measured with the shared store (`BenchmarkSharedReserveSettle`); reduction is not in scope; the figure goes to the guide and to 10.1 |
| Epic 3 | Each instance has its own ledger buffer; `service.instance.id` tells them apart | §5.15; the instance ID is also the member ID |
| Epic 3 | The one-transaction-per-tenant flush (3.2 O-12) "measured and revisited" | Not here: no evidence of a problem; left to 10.1 with the scale figures |
| Epic 6 | Store latency and failures in the catalogue | §5.19 |
| Epic 6 | Several workers already share rollup, retention, deletion, re-wrap and relay | §5.15, with a test for each not covered |
| Epic 12 | Rolling upgrades and a compatibility window; the traffic test becomes the rolling one | §5.20: the rule now, the mechanism and the rolling test in 8.2 |
| Epic 12 | A start-time check that instances agree on `installation` settings | §5.14 |
| Epic 12 | Step 0 of the 12.1 rotation for replicas | T-1192 |
| Epic 12 | The drill gains the counter store | §5.21 |
| Epic 12 | Our decoding of counter values joins the fuzz targets | §5.21 |
| Epic 2, 4 | Items for 8.2 (separate processes) | Not touched |

## 6. Isolation, permissions, security

No table, policy, grant, route or permission is added or changed; the cross-tenant suite is
unchanged. The isolation that matters here is in the key space: every counter key carries its
tenant, a request's limits all belong to one tenant (`validate`), and T-1148 shows that no two
tenants, subjects or scopes can produce the same key. Every multi-instance test uses at least two
tenants and asserts that the second is untouched by what exhausts the first.

The threat model gains the counter store as a component inside the trust boundary, with rows for:
an attacker on the internal network (TLS, authentication, an ACL limited to the prefix, a network
the load balancer and the outside cannot reach); what the store reveals (identifiers and amounts,
no content, no secret); script injection (constant scripts, values as arguments); a store that
fills (`noeviction`, bounded keys per tenant, lifetimes on everything); a store used to lift limits
(the ledger and the hourly rebase restore the period counters; rate and concurrency are not
recoverable and are stated so). Canary tests: the store's password, the database passwords, the
key-encryption key, credentials and inference keys in no output of any suite (T-1158, T-1172,
T-1194, T-1213), and no canary value in any key or value of the store (T-1172 scans the key space).

## 7. Test infrastructure and CI

- **A test Valkey like the test PostgreSQL.** `test/valkey/compose.yaml` (project
  `pandokos-testvalkey`): Valkey 9 pinned by digest, TLS with a certificate from `test/testcert`,
  an ACL user, port on loopback. `make valkey-up` (`test/valkey/up.sh`) generates the password
  into the git-ignored `local/testvalkey/` and writes `local/testvalkey/env`
  (`PANDOKOS_TEST_VALKEY_ADDR`, `_CA_FILE`, `_USER`, `_PASSWORD_FILE`); `make valkey-down`.
  `PANDOKOS_TEST_VALKEY=8` selects `compose.valkey8.yaml`. `make test` loads both env files.
- **The gate** (`test/valkeytest`, as `dbtest`): a test that needs Valkey fails when the variable is
  missing, skips when `PANDOKOS_TEST_NO_VALKEY=1`, and that opt-out is refused in CI.
  `make test-nodb` sets it.
- **Isolation between parallel tests**: `valkeytest.New(t)` gives a client and a random key prefix
  and deletes the prefix's keys at cleanup. No test flushes the server. "Restarted empty" is the
  deletion of every key of the test's prefix, generation included; a real restart and a failover
  are the Sentinel suite's.
- **Fault injection without Docker**: `valkeytest.Proxy`, a TCP forwarder in the test process
  between the store and the server, with the modes pass, refuse (closed port), cut (close open
  connections), stall (accept and hold) and delay. T-1178 to T-1183 and the multi-instance failure
  tests use it; each replica of `test/replicas` can have its own proxy (one partitioned replica).
- **Three instances, three ways**:
  1. *In one test process* (`internal/limits`, `internal/resolver`): three `Shared` stores, three
     reconcilers and three ledger writers on one Valkey prefix and one database, clocks moved by
     the test. Exact assertions on counters against `limits.Sum` over the ledger.
  2. *Three processes* (`test/replicas`, the harness of `test/instance`): the built binary three
     times, with one configuration but for the listener ports, on the test PostgreSQL and the test
     Valkey; the test sends each request to the replica it chooses. No build tag: it runs in
     `make test`.
  3. *Three containers behind each load balancer* (`test/compose/replicas_test.go`, tag `compose`):
     the reference as shipped. Compose and container tests run **only in CI**; the implementer
     cannot run them in the sandbox and relies on the CI run (as in earlier sprints).
- **Sentinel suite** (`test/valkey`, package `sentinel`, tag `sentinel`; `make test-sentinel`): owns
  a Compose project it starts and destroys (primary, one replica, three Sentinels, quorum 2), named
  `pandokos-sentinel-<random>`; it never takes an address from the environment. CI job `sentinel`.
- **CI** (`ci.yml`, so the release workflow runs them too): the `test` legs, `sdk`, `upgrade` and
  `browser` start the test Valkey after the database; one more `test` leg `valkey8`; the job
  `sentinel`; the `image` job runs the two load-balancer cases after the quick-start; `drill`
  gains the case. `make vuln` covers the client library (root module). Dependabot: `docker-compose`
  entries for `/test/valkey` and `/deploy/compose/replicas` (T-R93, T-R94 find them).
- **Pins.** The Valkey, HAProxy and Traefik images are pinned by digest; the client library by
  version in `go.mod`. No digest and no version is written in this design as a value to copy
  except where §12 says how it was read; plan A gives the commands the implementer runs.
- **Time.** The reconciliation tests in processes need the cut to pass a request: with
  `limits.request_body_read_timeout: 1s`, `limits.max_request_duration: 2s` and
  `limits.reconcile_interval: 10s` the horizon is 2 m 3 s. Only T-1184's last step and T-1190 wait
  for it (about 2 m 30 s each, in parallel with the rest); everything else about the cut is tested
  in process with a moved clock.

## 8. Decisions

Recorded in the ADR named in the last column.

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | Single primary and Sentinel; no Cluster in v0.4 | Maintainer decision 1; §13 for the reason | 0078 |
| D-2 | Client library `valkey-go`, imported by `internal/valkey` only | Apache-2.0, the Valkey project's, Sentinel and scripts built in, pure Go, few dependencies; `go-redis` (BSD-2-Clause) is the alternative and brings three more modules; GLIDE needs cgo | 0078 |
| D-3 | TLS verified by default and authentication required; the password from a file | The store decides limits on other people's money; same rule as the database | 0078 |
| D-4 | Every key of a tenant carries the tenant as hash tag | Free today; a later Cluster would not need a new layout | 0078 |
| D-5 | Scripts are constant files, every key in `KEYS`, values in `ARGV`, a status code first | No injection; a contract a test can hold | 0078 |
| D-6 | `limits.PeriodStore`: one interface for `Memory` and `Shared`; the reconciler, the loader and the property tests are written against it | One reconciliation, proven on both | 0078 |
| D-7 | One script for reserve, one for settle; the load decided by the script's answer, not asked before | The hot path: no PostgreSQL, one round trip each | 0078 |
| D-8 | Costs as two integers with 18 fraction digits; counts below 2^53 | The ledger's precision in a runtime that has doubles | 0078 |
| D-9 | Valkey's clock for windows, slots and expiries; the instance's for minute and period; skew measured, warned at 2 s, not ready at 60 s | Decision 1; the counter must agree with the ledger's instant | 0078, amends 0048 |
| D-10 | The fold is safe by compare-and-set on each counter's cut; a lease in Valkey per tenant avoids the duplicate work; no PostgreSQL advisory lock | §5.10 | 0078, amends 0051 |
| D-11 | The cut is the minimum of the safe points of the live members; a member lives one horizon after its last heartbeat | Decision 4 | 0078, amends 0051 |
| D-12 | A timeout per call and a breaker with hysteresis; `refuse` unchanged; `allow` degrades to per-instance counters seeded with the last value read, unverified where there is none; nothing pushed back | Decision 2 | 0078, amends 0012 and 0051 |
| D-13 | Deferred settles; constants, not keys, for the intervals and sizes | A blip must not hold slots for a reservation lifetime; fewer keys to get wrong | 0078 |
| D-14 | `shutdown.readiness_delay`, default 0 | A load balancer needs time to see the failed check before the port closes | 0079 |
| D-15 | The agreement on `installation` settings is checked through the member registry and warns | Decision 6; a refusal would forbid rolling changes of a setting | 0079, history on 0077 |
| D-16 | Instances of one minor may run together; a patch never changes layout or script contract; a minor upgrade stays stop–migrate–start in v0.4; the rule for rolling minors is written, its mechanism is 8.2 | §5.20 | 0079, amends 0075 and 0026 |
| D-17 | Identical replicas, each with every role; every job is in the inventory with a test | Decision 3 | 0079, history on 0003 |
| D-18 | The reference supports HAProxy and Traefik, each tested; Traefik balances by `p2c` and the guide says it is not least-connections | Decision 5 | 0079 |
| D-19 | No session affinity; tests show the replicas hold no state a second request needs | Decision 5 | 0079 |
| D-20 | An expired reservation is normal with the shared store; a sweeper under a lease returns its estimate | Decision 1; the property tests need the same expiry semantics | 0078, amends 0048 |
| D-21 | Thresholds and exhausted events: decided in the instance from the script's answer, deduplicated by the table's unique key | No mark state in the store | 0078 |
| D-22 | The counter store is not backed up; after a restore the generation is deleted | PostgreSQL is the truth | 0078, history on 0076 |
| D-23 | The readiness check fails on an unreachable store only with `refuse` | With `allow` the instance serves by design | 0079 |
| D-24 | Valkey 8 or later supported; tests on 9, one CI leg on 8 | The floor and the current major, as for PostgreSQL | 0078 |
| D-25 | The reference's Valkey has no persistence and `noeviction` | Nothing is lost that is not rebuilt; eviction would silently reset a counter | 0079 |
| D-26 | Three levels of multi-instance test: in process with a moved clock, three processes, three containers behind each load balancer | Exactness, realism, the shipped files | none (this table) |
| D-27 | No migration, no change of the API document, no permission, no error code; one new direct dependency; twelve configuration keys | Nothing designed needs more | 0078, 0079 |

## 9. Tests

Levels: **U** unit; **D** needs the test database; **K** needs the test Valkey; **M** three
processes (`test/replicas`, needs both); **V** the upgrade suite; **S** the Sentinel suite (tag
`sentinel`, Docker); **C** Compose, CI only; **X** the drill; **R** repository test. IDs continue
from T-1147 and T-R103.

### "As one instance would", measurably

| Limit | Assertion across three replicas |
|---|---|
| Request rate | With a limit of R a minute and K > R requests sent to the three replicas in any order within 30 s, exactly R are admitted and K − R get 429 with the metric's header; the same sequence against one instance gives the same count |
| Concurrency | With a limit of C, C streams held open on any replicas; the next request to each replica is refused; when one ends, exactly one more is admitted |
| Tokens | ADR 0048 point 5: in every 60 s interval the tokens of the requests admitted are at most the limit plus, for those in flight at the last admission, what each used above its reservation; with a provider that reports at most the estimate, at most the limit |
| Quota, budget | Strict with respect to reservations at every moment (a quota of Q requests admits exactly Q across replicas); and after reconciliation every period counter equals `limits.Sum` over the ledger, to the last digit of the cost |

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1148 | `limits.TestStoreKeys` | U | The layout of §5.3: prefix, version, hash tag; the counter ID is injective over random and hostile identifiers; no name, only identifiers; a request's keys all carry one tenant | LIM-10 |
| T-1149 | `limits.TestCostEncoding` | U | Decimal to two integers and back; 18 digits exact; more than 18, or 2^53 millionths, is an error; the largest price scale times the largest token count encodes | LIM-10 |
| T-1150 | `limits.TestDecodeReplies` | U | Every status of every script decodes to the Go result of §5.4; a malformed reply is an error, never a panic or a silent zero | LIM-10 |
| T-1151 | `limits.FuzzDecodeStoreReply` | U | The decoders never panic and never return a negative amount or an index out of range | LIM-10 |
| T-1152 | `limits.TestBreaker` | U | Opens after 5 consecutive failures or a failed heartbeat; fails fast; probes each second; closes after 3 successes and 2 s; one callback per change; a refusal or status is not a failure | LIM-11 |
| T-1153 | `limits.TestFallbackAllow` | U | §5.12 `allow` with a failing fake: windows and slots start empty; a period counter starts from the last value read; a limit with no value is `Missing`; a reservation settles where it was taken; on recovery the local store is dropped and nothing is written to the shared one | LIM-11 |
| T-1154 | `limits.TestDeferredSettles` | U | Bounded; sent in order at recovery; dropped at the reservation's expiry and counted; "not outstanding" ignored; a reserve with a lost answer queues a release | LIM-11 |
| T-1155 | `limits.TestCutAcrossMembers` | U | The cut is the minimum of own safe point and the members'; truncated to the minute; a safe point uses the instance's own horizon | LIM-10 |
| T-1156 | `config.TestStoreKeys` | U | The keys of §5.18 parse and validate as stated, with their scopes; the warning texts | OPS-14 |
| T-1157 | `config.TestInstallationFingerprint` | U | Covers exactly the `installation` keys; changes with each; not with an `instance` key; holds no value; reads no secret file | OPS-14 |
| T-1158 | `valkey.TestClientOptions` | U | TLS configuration by mode; the password read from the file and in no error or log (canary); Sentinel selected by the master name; error classes | VLT-14 |
| T-1159 | `server.TestReadinessDelay` | U | With a delay: after the signal `/readyz` is 503 while new connections are served, then the listener closes and the drain runs; with 0 the behaviour of today | OPS-12 |
| T-1160 | `resolver.TestLimitsStoreStates` | U | A degraded admission is `unverified`; `refuse` returns the error at once when the breaker is open; a request without rules never calls the store | LIM-11 |
| T-1161 | `limits.TestSharedProperties` (the twins of the property tests) | K | Every property schedule of `Memory`, same seeds and assertions, against `Shared` | LIM-10 |
| T-1162 | `limits.TestSharedMatchesMemory` | K | Random operations on both stores with one clock: equal decisions, refusals (limit, remaining, retry, reset, over), counts, outstanding, expiries | LIM-10 |
| T-1163 | `limits.TestSharedServerClock` | K | Without the override: two stores whose clocks differ by ±30 s share one window and decide alike; a server second that goes back is treated as the newest | LIM-10 |
| T-1164 | `limits.TestSharedReserveAtomic` | K | A refused reserve leaves every key as it was; 3 stores × 32 goroutines against a limit of R admit exactly R; all limits or none | LIM-10 |
| T-1165 | `limits.TestSharedSettleIdempotent` | K | Settle twice, release after settle, settle after expiry: `ErrNotOutstanding` and no change; a digest that differs is an error | LIM-10 |
| T-1166 | `limits.TestSharedExpiry` | K | A slot is free at its expiry with no sweeper; the sweeper returns tokens and period estimates; one sweeper under the lease, two contenders; the count | LIM-10 |
| T-1167 | `limits.TestSharedCostArithmetic` | K | The script's add, subtract and compare against `pricing.Decimal` on 10 000 random amounts; the boundary of §5.5 | LIM-10 |
| T-1168 | `limits.TestSharedGeneration` | K | Keys deleted with the generation: "not loaded", then installed from the ledger; the generation alone deleted with stale counters left: they are never read; an in-flight settle is "not outstanding"; heartbeats renew it, silence loses it | LIM-10 |
| T-1169 | `limits.TestSharedInstallRace` | D K | Two stores load one tenant at once with different cuts: every counter is consistent and counts the ledger plus the live minutes | LIM-10 |
| T-1170 | `limits.TestSharedRoundTrips` | D K | One command for a reserve and one for a settle in steady state; no database query on either; the first use is the sequence of §5.1 | LIM-10 |
| T-1171 | `limits.TestSharedACL` | K | Every script and read runs as the ACL user of the guide; a key outside the prefix is denied | OPS-14 |
| T-1172 | `limits.TestSharedCanary` | D K | After a mixed run: no secret canary in any key or value of the prefix, none in the log; keys hold identifiers only | VLT-14 |
| T-1173 | `limits.TestSharedEqualsLedger` | D K | **Exit (quotas, budgets).** Three stores, reconcilers and writers; random traffic over a day boundary, two currencies, two zones; once the cut has passed, every counter equals `limits.Sum` over the ledger exactly; before, counted ≥ ledger | LIM-10 |
| T-1174 | `limits.TestSharedFoldOnce` | D K | Three reconcilers ticking together for 100 rounds: no interval is added twice; the lease holder skips the others; a fold killed half-way is completed by the next pass | LIM-10 |
| T-1175 | `limits.TestSharedCutHeldByMember` | D K | A member with an old pending record holds the cut; a silent member holds it for one horizon and is then forgotten; `leave` frees it at once; the cut never moves back | LIM-10 |
| T-1176 | `limits.TestSharedRebase` | D K | A base made wrong by hand is right after the hourly rebase; a rebase with a stale cut changes nothing | LIM-10 |
| T-1177 | `limits.TestSharedEvents` | D K | With three stores a threshold and an exhausted limit are one row each per period, with the observed value | LIM-05 |
| T-1178 | `resolver.TestStoreDownBeforeReserve` | D K | §5.12 row 1 in both behaviours; a tenant without rules is served in both | LIM-11 |
| T-1179 | `resolver.TestStoreDownBeforeSettle` | D K | Row 2: the slot is free at recovery, not at expiry; settled once; an outage longer than the lifetime ends in expiry without double count | LIM-11 |
| T-1180 | `resolver.TestStoreSlow` | K | Row 3: the call returns within the timeout plus 50 ms; the breaker opens; the reserve whose answer was lost is released | LIM-11 |
| T-1181 | `resolver.TestStoreRestartedEmpty` | D K | Row 4 in both behaviours, with the bounds of §5.7 | LIM-11 |
| T-1182 | `resolver.TestStoreRecoveryNoDoubleCount` | D K | Row 5: traffic on three stores through an outage with `allow`; after recovery, horizon and interval every counter equals the ledger; meanwhile the undercount is at most what the outage admitted; the key space shows no write of a local count | LIM-11 |
| T-1183 | `resolver.TestStoreFlapping` | K | Row 6: a proxy toggling every 200 ms for 20 s causes at most 10 mode changes and one log line each | LIM-11 |
| T-1184 | `replicas.TestLimitsAsOneInstance` | M | **Exit.** The four rows of "as one instance would" on three processes; every request has exactly one usage record; a second tenant is untouched; last step: after the cut, the counters, read from the store by the test, equal the ledger | LIM-10, OPS-14 |
| T-1185 | `replicas.TestRevocationAcrossReplicas` | M | **Exit.** §5.17 for a key, a service account, a tenant: both regimes | OPS-14 |
| T-1186 | `replicas.TestCacheInvalidationAcrossReplicas` | M | §5.17 for a credential, the catalogue and a limit rule: both regimes | OPS-14 |
| T-1187 | `replicas.TestReplicasAreStateless` | M | A key made on replica 1 works on 2 and 3; a session from 1 is valid on 2; an idempotent create replayed on 3 answers as on 1; stopping 2 leaves a stream on 1 whole; a window started on 1 continues on 2 after 1 restarts | OPS-14 |
| T-1188 | `replicas.TestRollingRestartWithTraffic` | M | Three replicas restarted one by one with the readiness delay under closed-loop traffic that follows `/readyz`: no request fails; streams in flight end within the drain; the rate limit holds throughout | OPS-12, OPS-13 |
| T-1189 | `replicas.TestStoreOutageAcrossReplicas` | M | Proxies cut for all: `refuse` gives 503 and not ready on all, `allow` serves with `unverified` records; one replica cut: it is not ready (`refuse`) and the others enforce; recovery | LIM-11 |
| T-1190 | `replicas.TestReplicaCrash` | M | A replica killed with C slots held: the slots are free at the reservations' expiry; the cut is held for at most one horizon, visible in `cut_lag`; `limit reservations expired` appears on a survivor | LIM-10 |
| T-1191 | `replicas.TestInstallationSettingsCheck` | M | A replica with another `limits.time_zone` makes every replica log the key's name and show the gauge; an `instance` key that differs does not; no value is logged | OPS-14 |
| T-1192 | `replicas.TestKeyRotationStepZero` | M | The rotation of the vault guide, step 0 included, on three replicas restarted one by one under traffic: no credential fails to open | VLT-12 |
| T-1193 | `replicas.TestWorkerJobsWithThreeReplicas` | M | With three replicas running: the rollup equals the ledger, an event reaches a destination once, a tenant deletion completes, both audit chains verify | OPS-14 |
| T-1194 | `replicas.TestReplicasCanary` | M | Over the suite: no password, key, credential or inference key in any output; every log message is in the reference; no tenant identifier in a line | VLT-14 |
| T-1195 | `upgrade.TestUpgradeToReplicas` | V K | The previous release, stopped, migrated, started as three replicas with the store: the traffic outcome of the upgrade guide; the first reserve of a tenant with a quota counts what the old instance recorded | OPS-13 |
| T-1196 | `reports.TestRetentionTwoInstances` | D | Two retention jobs on one database, 20 concurrent passes: the result of one, both chains verify, no error | OPS-14 |
| T-1197 | `lifecycle.TestDeleterTwoInstances` | D | Two deleters: every step runs once, the tenant is gone, no error but the documented skip | OPS-14 |
| T-1198 | `vault.TestRewrapTwoInstances` | D | Two re-wrappers: every data key re-wrapped once, every credential opens | OPS-14 |
| T-1199 | `outbox.TestJanitorTwoInstances` | D | Two janitors: the rows of one pass removed, cursors intact | OPS-14 |
| T-1200 | `ledger.TestPartitionerTwoInstances` | D | Two partitioners at once: the partitions of one, no error | OPS-14 |
| T-1201 | `catalog.TestRefreshTwoInstances` | D | Two refreshes and two imports at start: one dataset in force, no duplicate version | OPS-14 |
| T-1202 | `main.TestPurgeTwoInstances` | D | Two purges at once: expired sessions and idempotency keys gone, live ones kept | OPS-14 |
| T-1203 | `resolver.TestUnlimitedAuditorTwoInstances` | D | Two recorders: one row per tenant and day | OPS-14 |
| T-1204 | `sentinel.TestSentinelDiscovery` | S | The store finds the primary through the Sentinels with TLS and passwords; reserve and settle work | LIM-10 |
| T-1205 | `sentinel.TestSentinelFailover` | S | The primary killed under traffic on three stores: with `refuse` errors only until the client follows the new primary (asserted under 30 s), then exact enforcement; with `allow` degraded and back; after reconciliation counters equal the ledger | LIM-11 |
| T-1206 | `sentinel.TestSentinelFailoverWithLoss` | S | The replica paused for longer than the generation's lifetime, the primary killed, the replica promoted: the generation changes and the counters reload; if the scenario cannot be produced reliably on a runner it is recorded as not run with its reason (O-7) | LIM-11 |
| T-1207 | `compose.TestReplicasReference` | C | For each load balancer: `setup.sh`, up, three replicas healthy, a call through the load balancer; containers hardened; Valkey with TLS and the ACL user; only loopback ports | OPS-03 |
| T-1208 | `compose.TestReplicasStreaming` | C | For each: the chunks of a stream arrive with the provider's gaps (the first long before the last); a silent gap of 45 s survives; a client that leaves cancels the provider's request | OPS-03 |
| T-1209 | `compose.TestReplicasLimits` | C | For each: request rate and concurrency exact through the load balancer; all three replicas served requests (their request lines); consecutive requests on one client connection reach more than one replica | LIM-10, OPS-03 |
| T-1210 | `compose.TestReplicasHealthAndDrain` | C | For each: a replica killed gets no request after 2 failed checks and only its requests in flight fail; a replica stopped gracefully fails none; started again it serves | OPS-03, OPS-12 |
| T-1211 | `compose.TestReplicasAdminFrontend` | C | For each: the administration API answers on its entry point only; that entry point is on the internal network only; sign-in works through the load balancer (no audit row stores an address: the client's address is only the throttle source, see the revision of 2026-12-01 in section 13) | OPS-03 |
| T-1212 | `compose.TestReplicasRevocation` | C | For each: a key revoked through the administration entry point is refused through the inference one by every replica within 2 s | OPS-14 |
| T-1213 | `compose.TestReplicasCanary` | C | For each: no secret in the output of any container, the load balancer's included | VLT-14 |
| T-1214 | `drill.TestRestoreWithCounterStore` | X | §5.21 case R1, in both forms | OPS-10 |
| T-R104 | `repo.TestStoreLayering` | R | Only `internal/valkey` imports the client library; `internal/limits` imports neither it nor `internal/valkey`; `go.mod` has exactly one more direct requirement | LIM-10 |
| T-R105 | `repo.TestLuaScripts` | R | Nine scripts; each header states the contract of §5.4 and the status codes equal the Go constants; no key literal and no key built in a script; no script text built in Go; the clock override is set in test files only; the property-test files have no branch on the store | LIM-10 |
| T-R106 | `repo.TestReplicasCompose` | R | Both overlays parse; images pinned by digest and covered by Dependabot; the three replicas come from one anchor; the ten requirements of §5.16 as far as a file can show them (strategy, check path and intervals, timeouts at least the values derived from the keys' defaults, no affinity directive, the administration entry point's network); the stop grace; Valkey's settings | OPS-03 |
| T-R107 | `repo.TestReplicaDocuments` | R | The two new guides exist with the sections of plan E; the limits guide no longer says each instance counts alone; the failure reference has section 1a with tests that exist; the upgrade guide states §5.20; the requirements page marks the three requirements; the threat model has the store's rows and the fuzz row; the draft release notes have the upgrade note | OPS-03, OPS-14 |
| T-R108 | `repo.TestWorkerInventory` | R | Every goroutine started by `serve.go` is a row of the inventory in the failure reference, with the column "With several instances" filled and a test that exists | OPS-14 |
| T-R109 | `repo.TestValkeyTestInfra` | R | `test/valkey` pins its images; the Makefile has `valkey-up`, `valkey-down`, `test-sentinel`; `ci.yml` starts Valkey where §7 says, has the leg `valkey8` and the job `sentinel` without `continue-on-error`; the gate refuses the opt-out in CI | LIM-10 |

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| The property tests of `internal/limits` (four files), `helpers_test.go` | The store is a `PeriodStore` from a factory; nothing else |
| `limits.TestReconciler*`, `reconcile_db_test.go`, `test/limitstest` | The reconciler takes `limits.Local(mem)`; `limitstest.Real` gains an option for the shared store |
| `repo.TestDependencies` | One more direct requirement in the list |
| T-R40 `repo.TestLimitsImports` | Unchanged in rule; `embed` is standard library; the list of who may name `Memory` is unchanged |
| `config.TestKeysTable`, T-1147 `config.TestKeyScope`, `repo.TestConfigurationReference`, T-R99 | Twelve keys, their scopes, the reference |
| The log reference and metric reference tests (`e2e/logref_test.go`, `e2e/metrics_test.go`, `repo/telemetry_test.go`) | The lines and instruments of §5.19 |
| `repo.TestFuzzRunsInCI`, `repo.TestNetworkParsersAreFuzzed` | One target more |
| T-R93, T-R94, `repo.TestDependabotCoverage` | The new Compose directories |
| T-R100, T-R101 (the drill follows the guide; the record) | The step of §5.21; the new dated record |
| T-R102 `repo.TestUpgradePolicy` | Section 5 of the upgrade guide as §5.20 |
| T-1127 `e2e.TestTwoInstancesSideBySide` | Two installations on one Valkey with two prefixes do not see each other's counters or members |
| `server` shutdown tests | Unchanged with a delay of 0; one case with a delay |
| `repo.TestCIRunsDatabaseSuite` | The jobs also start Valkey |

### Requirement coverage

| Requirement | Tests |
|---|---|
| LIM-10 | T-1148 to T-1151, T-1155, T-1161 to T-1177, T-1184, T-1190, T-1204, T-1209, T-R104, T-R105, T-R109 |
| OPS-03 | T-1207 to T-1211, T-R106, T-R107 |
| OPS-14 | T-1156, T-1157, T-1171, T-1184 to T-1187, T-1191, T-1193, T-1196 to T-1203, T-1212, T-R107, T-R108 |
| LIM-11 (extended) | T-1152 to T-1154, T-1160, T-1178 to T-1183, T-1189, T-1205, T-1206 |
| OPS-12, OPS-13 (touched) | T-1159, T-1188, T-1195, T-1210 |
| OPS-10 (touched) | T-1214 |
| VLT-14, VLT-12, LIM-05 (touched) | T-1158, T-1172, T-1194, T-1213; T-1192; T-1177 |

## 10. Definition of done for this sprint

- [ ] Every test of §9 exists under its name and passes; the tests of levels U, D, K and M and the
      repository tests failed before their implementation (plan part B); the changed tests are
      changed as listed.
- [ ] **Exit:** T-1184 passes on three processes and T-1209 through each load balancer; T-1173
      shows every period counter equal to the ledger after reconciliation.
- [ ] **Exit:** T-1185 passes in both regimes, and T-1212 through each load balancer.
- [ ] The property tests of the counters pass against both stores from the same code (T-1161), and
      T-1162 finds no difference.
- [ ] Both behaviours of `limits.on_store_failure` have every row of §5.12 tested; the Sentinel
      suite passes, or T-1206 is recorded as not run with its reason and the maintainer's decision
      on O-7.
- [ ] A reserve is one command and a settle is one, with no database query (T-1170); the benchmark
      figure is in the limits guide.
- [ ] Every job of the worker is in the inventory with a test that exists (T-R108); any job found
      unsafe was fixed and is named in the pull request.
- [ ] Both Compose overlays pass their seven tests in CI; the guide's ten requirements are the ones
      the files implement (T-R106).
- [ ] With `limits.store.kind: memory` an installation behaves as before: no new series, no new
      line, no connection to anything.
- [ ] No secret in any test, fixture, log, key of the store or CI artefact; the canary tests pass;
      `make secrets` passes.
- [ ] No migration, no change of `api/openapi/admin.v1.yaml`; one new direct dependency, pinned,
      with `make vuln` clean; every new image pinned by digest with its Dependabot entry;
      `make check` passes; the jobs `test` (all legs), `sentinel`, `image`, `upgrade` and `drill`
      pass.
- [ ] ADR 0078 and 0079 and the history lines; the replicas and load-balancer guides; the limits,
      configuration, upgrade, backup, Compose, telemetry and database guides; the failure, log and
      metric references; the security model and the threat model's fuzz table; the requirements
      page; the roadmap and the epic file; the draft release notes; the new drill record.
- [ ] The maintainer has decided the open points of §12.

## 11. Consequences for later sprints

- **8.2 (Kubernetes, split roles).** The chart carries `limits.store.*`, mounts the store's
  password, sets `shutdown.readiness_delay` (or a pre-stop hook) and the readiness probe on
  `/readyz`; the load-balancer requirements of §5.16 are the ingress's. It decides which role loads
  period counters from the ledger (the gateway has no worker credentials there: ADR 0051's
  consequence), which role folds and sweeps (the worker), and whether the gateway process needs the
  ledger at all on the first use of a tenant; the degraded mode needs no change. It implements the
  mechanism of §5.20 point 3 and turns the traffic test into the rolling one, with v0.4.0 as the
  previous release. The member registry already tells instances apart; with roles the member info
  gains the role.
- **8.3 (cells).** A cell has its own Valkey or its own prefix; moving a tenant between cells moves
  nothing of the counters: they reload from the ledger the tenant brings.
- **9.x (providers).** Nothing: a family adds no counter kind.
- **10.1 (figures, failure injection).** Requests per second with three replicas and one Valkey;
  Valkey memory per active tenant against the guide's formula; the fault proxy and the Sentinel
  suite are the harness for longer failure runs; the one-transaction-per-tenant flush with several
  writers.
- **Every later sprint.** A new counter kind needs its script branch, its row in §5.4's contract and
  its place in the property schedules of both stores. A new background job needs a row in the
  inventory and a test with two instances (T-R108). A new key under `limits.store.` needs a scope.
  A patch release may not change the counter layout or a script's contract.
- **Release v0.4.0.** The notes say: replicas are supported with a shared counter store; how to
  move from one instance to three; the two load balancers; the new keys; that `kind: memory` with
  more than one instance still counts per instance; the bounds of the degraded mode; the step after
  a restore. The threat model review of the release covers the store.

## 12. Risks and open points

### What was verified while designing

At commit `3e49cae0f2fa82c6b09cf379c663918ae8aef6af`, on 2026-11-30:

| Fact | How |
|---|---|
| Every counter of `Memory` is keyed by tenant (`counterKey`), a request's limits must all belong to one tenant (`validate`), and a platform rule is a per-tenant ceiling, not an installation-wide counter | reading `internal/limits/memory.go`, `limits.go` and ADR 0049 point 1 and 2 |
| The reconciler, `Ensure` and the property tests are written against `*Memory` and use `Cut`, `SetCut`, `NeedsLoad`, `Missing`, `Load`, `Install`, `Fold`, `Rebase`, `PeriodTenants`, `Periods`, `Counted`, `Outstanding`, `Counters`, `Sweep`; the property file says it was written to run on another store | reading `reconcile.go`, `periods.go`, `property_test.go`, `property_periods_test.go` |
| `internal/limits` may import only the standard library, `tenant`, `pricing`, `store` and the generated queries; the product's direct requirements are an exact list | `test/repo/limits_test.go` (T-R40), `test/repo/repo_test.go` (`TestDependencies`) |
| `limit_event` has the unique key `(tenant_id, rule_id, period_start, kind, percent)` and the insert is `ON CONFLICT DO NOTHING` | migration `0010`, `queries/sql/limits.sql` |
| A limit value is at most 10^12 (10^15 millionths for a cost); the ledger's cost is `numeric(38,18)`; a rate has at most 12 fraction digits | migrations `0010` and `0006`, `internal/pricing/price.go` |
| The horizon is body read timeout + maximum duration + 2 min; a reservation lives maximum duration + 1 min; those two keys have scope `instance`; every `limits.*` key otherwise `installation` | `cmd/pandokos/serve.go`, `internal/config/scope.go` |
| `serve` starts the goroutines listed in §5.15 and no other | reading `cmd/pandokos/serve.go` (lines 500 to 545) |
| The mechanisms of §5.15: advisory locks in the partition function and the price import, `LockUsageRollup`, `LockDataKeysForRewrap`, `FOR UPDATE` on `tenant_deletion`, leases and `SKIP LOCKED` in the relay, the unique row of the unlimited-traffic audit | `grep` for `advisory`, `FOR UPDATE`, `SKIP LOCKED` over migrations, queries and the jobs' packages; the tests `TestRollupAtomicAndConcurrent`, `TestRelayTwoWorkers` exist. The mechanisms of retention, the janitor and the purge were inferred from their shape (deletes by range), not read line by line |
| `/readyz` exists on both listeners; on a signal readiness turns 503 and the listener closes at once; `shutdown.drain_timeout` is 30 s | `internal/server/server.go`, `docs/operations/container.md` |
| A listener that cannot hear is produced by reaching PostgreSQL through the pooler without a direct address; the tests of the bound exist per cache | `internal/vault/opener_db_test.go` (`TestRevocationBound`), `internal/authn/authn_db_test.go` |
| `valkey-go` v1.0.80 (2026-11-16): Apache-2.0, `go 1.26.0`, requires `golang.org/x/sys` and, for its own tests, `gomega`; has `ClientOption.Sentinel.MasterSet`, `NewLuaScript` and `(*Lua).Exec`. `go-redis` v9.24.1 (2026-11-27): BSD-2-Clause, `go 1.26.0`, requires `xxhash`, `xxh3`, `go.uber.org/atomic`. `valkey-glide/go/v2` v2.6.1 uses cgo | `go list -m -versions`, `go mod download -json`, reading each module's `go.mod`, `LICENSE` and sources in the module cache |
| The images exist: `valkey/valkey:9-alpine` (9.2.1 at the time), `valkey/valkey:8-alpine`, `haproxy:lts-alpine` (3.4 is the newest even series), `traefik:v3` (v3.8.0). Their digests were printed and are **not** copied here | `docker buildx imagetools inspect <image>`; the tag lists of Docker Hub |
| Traefik v3.8 offers the strategies `wrr` (default), `p2c`, `hrw` and `leasttime`, and no least-connections; `p2c` picks of two random servers the one with fewer active connections; streaming responses are flushed immediately; the entry point has `respondingTimeouts` and `lifeCycle` | the files `reference/routing-configuration/http/load-balancing/service.md` and `reference/install-configuration/entrypoints.md` of the tag `v3.8` of the Traefik repository |
| The previous release pinned for the upgrade test is v0.3.0; the tree has the same 17 migrations | `test/upgrade/PREVIOUS`, `internal/store/migrations/sql` |
| The highest identifiers in use are T-1147 and T-R103; the next ADR number is 0078 | `grep -rhoE 'T-R?[0-9]+'` over `planning`, `docs`, `test`, `internal`; `ls docs/adr` |
| Docker and the module proxy are reachable where the design was written | `docker version`, `go list -m` |

Not verified: any line of Lua or Go of this design; the performance of the scripts (the benchmark
is part of the work); that HAProxy's and Traefik's option names in §5.16 are accepted as written by
the pinned images (the strategies of Traefik are verified, the rest was read, and plan D2 runs
them); that `INFO` is enough to read `maxmemory-policy` under the reference's ACL; that
`valkey-go` surfaces a Sentinel failover within the 30 s T-1205 asserts; that the scenario of
T-1206 can be produced on a CI runner; that no cost ever has more than 18 fraction digits (T-1149
asserts it); the line-by-line safety of retention, janitor and purge with two instances (T-1196,
T-1199, T-1202 decide); the time the new CI jobs take.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The scripts differ from `Memory` in a corner the tests do not visit | The same property schedules on both stores (T-1161) and a differential run (T-1162); the script's rules are written as "the semantics of `Memory.Reserve`, line by line", and C3 and C4 are reviewed by an agent that did not write them with §5.4 as the checklist |
| R-2 | A fold counts an interval twice | Compare-and-set on the counter's cut inside the script (§5.10); T-1174 with three reconcilers and a killed fold; the hourly rebase would correct even a defect here |
| R-3 | Clock skew between instances puts requests in the wrong minute or holds the cut wrongly | Windows use the server's clock; the cut uses per-instance safe points; skew is measured, warned and, at half the margin, takes the instance out (§5.6) |
| R-4 | The degraded mode is taken for enforcement | Every admission is `unverified` in the record and the line; a log line and a metric at each change; `allow` is a start-up warning; the guide states the factor N and the undercount window |
| R-5 | The store becomes a single point of failure of the installation | That is ADR 0012's stated consequence with `refuse`; Sentinel is supported and tested; the timeout and the breaker bound what an outage costs each request; tenants without rules are not affected |
| R-6 | A blocked Valkey (a long script) stalls every instance | Scripts are bounded: at most 61 fields per window, the live minutes of one counter, 64 counters per fold chunk, 256 entries per sweep; the benchmark measures the largest |
| R-7 | Valkey's memory grows without bound | Every key has a lifetime; `noeviction` makes exhaustion an error (the failure policy applies) rather than silent resets; the guide's formula |
| R-8 | The compose tests cannot be run by the implementer | They are written against the files T-R106 checks statically; the CI run is the proof; the plan orders D2 early enough to iterate |
| R-9 | Two load balancers double the surface to keep working | One requirement table, one test file run twice; each image pinned and under Dependabot |
| R-10 | Traefik's `p2c` balances worse than least connections under long streams | Stated in the guide; T-1209 asserts only that every replica serves; the concurrency limits do not depend on the balance |
| R-11 | The warning-only settings check is ignored | A gauge to alert on; the reference uses one environment block; O-4 offers the strict variant |
| R-12 | A new direct dependency on the request path | One package imports it; pinned; `govulncheck` in CI and nightly; the interface in `limits` would let another client replace it |
| R-13 | The Sentinel suite is flaky on shared runners | It asserts outcomes and generous ceilings, not durations; if it cannot be made reliable it moves to the nightly run (O-7) and stays in the release run |
| R-14 | Deferred settles hide a store that never comes back | Bounded queue, entries dropped at their expiry, counted and logged |
| R-15 | The reference's Valkey without persistence surprises an operator | The guide says why, and that turning persistence on is harmless; D-25 |
| R-16 | `test/replicas` makes `make test` slower | Parallel tests; only two wait for the horizon; if the suite exceeds five minutes on a runner it gets its own job and target (plan F) |

### Open points (raised to the maintainer; none blocks the start, O-1 and O-2 block part A)

| # | Question | Recommendation |
|---|---|---|
| O-1 | The client library: `valkey-go` or `go-redis`? | **`valkey-go`**: the Valkey project's own, Apache-2.0, fewer modules, Sentinel and scripts built in. `go-redis` is equally maintained and would also work behind `internal/valkey` |
| O-2 | Which Valkey versions are supported? | 8.0 and later; the tests and the reference on 9, one CI leg on 8. Redis and other compatible servers: "expected to work, not tested" |
| O-3 | Add `shutdown.readiness_delay` (default 0) in this sprint? | Yes: without it a drain behind any load balancer depends on connection retries alone; 8.2 needs it too |
| O-4 | The agreement on `installation` settings: warn, or refuse to become ready? | Warn and expose the gauge; a refusal forbids the rolling changes the guides prescribe. Revisit once 8.2 has a rollout controller |
| O-5 | With `refuse` and the store unreachable: not ready (the load balancer answers), or ready and 503 from the product? | Not ready: one cut-off replica is routed around; when all are cut off the result for callers with limits is a 503 either way |
| O-6 | Deferred settles (§5.12): inside "nothing is pushed on recovery"? | Yes: they end reservations the shared store holds and carry no local count; without them a one-second blip holds slots for the reservation lifetime |
| O-7 | The Sentinel suite on every pull request, and T-1206 if it cannot be made reliable? | Every pull request while under 10 minutes, else nightly and in the release run; T-1206 may be recorded as not run, since T-1168 covers the same logic without a real failover |
| O-8 | Rolling upgrades: the rule and same-minor coexistence now, the mechanism and the rolling traffic test in 8.2 (§5.20)? | Yes: nothing can roll from v0.3.0, and the epic already places the rolling test in 8.2 |
| O-9 | The skew thresholds: warn at 2 s, not ready at 60 s? | Yes; both constants |
| O-10 | Heartbeat 5 s, generation 15 s, member lifetime one horizon, breaker 5/3/2 s, sweep 5 s, queue 10 000: constants or keys? | Constants in v0.4, documented; a key when someone shows a need |
| O-11 | Cluster later? | Keep the tenant hash tag now; open an issue for after 1.0. What would remain is a generation and a member registry per shard, not the reserve script |
| O-12 | Ship a Sentinel Compose file as part of the reference? | No: the reference shows Pandokos behind a load balancer; a highly available Valkey is the operator's and is documented with the keys and tested in the suite |
| O-13 | A new dated drill record for the added step? | Yes (12.3 D-9) |
| O-14 | The replica reference as its own directory `deploy/compose/replicas`, the quick-start untouched? | Yes: the quick-start stays one file and one command |
| O-15 | HAProxy 3.4 (the current LTS series) and Traefik v3.8, pinned by digest? | Yes; Dependabot proposes the next ones |

### Maintainer decisions on the open points (2026-11-30)

| Point | Decision |
|---|---|
| O-1 | Accepted: `valkey-go`, imported only by `internal/valkey` |
| O-2 | Accepted: Valkey 8.0 and later; tests and reference on 9, one CI leg on 8; other servers speaking the protocol "expected to work, not tested" |
| O-3 | Accepted: `shutdown.readiness_delay` (default 0) in this sprint |
| O-4 | Accepted: warn and expose the gauge; no refusal to become ready |
| O-5 | Accepted: not ready while the store is unreachable under `refuse` |
| O-6 | Accepted: deferred settles are not "pushing local deltas"; they stay, bounded and idempotent by reservation ID |
| O-7 | Accepted: on every pull request while the suite stays under 10 minutes, else nightly and in the release run; T-1206 may be recorded as not run if it cannot be made reliable, with the reason |
| O-8 | Accepted: the rule and same-minor coexistence now; the mechanism across minors and the rolling traffic test in 8.2 |
| O-9 | Accepted: warn at 2 s, not ready at 60 s, constants |
| O-10 | Accepted: constants in v0.4, documented |
| O-11 | Accepted: the tenant hash tag stays; an issue for Cluster after 1.0 |
| O-12 | Accepted: no Sentinel Compose file in the reference; documented and tested in the suite |
| O-13 | Accepted: a new dated drill record |
| O-14 | Accepted: `deploy/compose/replicas`, quick-start untouched |
| O-15 | Accepted: HAProxy 3.4 and Traefik v3.8 pinned by digest, after checking the tags exist; if one does not, the latest existing release of the same series line is used and declared |

The three readings of section 13 are confirmed: Cluster stays unsupported for the installation-wide keys (not for a platform-wide counter, which does not exist); a sweeper returns the estimates of reservations a crashed instance left; deferred settles are kept.

## 13. Revisions of the maintainer's decisions

**None of the six decisions is revised.** Three points are recorded here because the design reads a
decision in a particular way, or corrects the reason given for it, and the maintainer should see it
before the design is frozen:

1. **Decision 1, the reason for not supporting Cluster.** The reason given was that an atomic
   reserve must touch platform-wide limits and tenant limits in one script, which cannot cross
   slots. Verified in the code: there is no platform-wide counter. A platform rule is a ceiling
   applied to each tenant (ADR 0049 points 1 and 2), every counter key carries its tenant, and
   `validate` refuses a request whose limits belong to two tenants. With the tenant as hash tag
   (D-4) a reserve would stay in one slot. **The decision stands for other reasons**: the
   generation, the member registry, the expiry index and the leases are installation-wide keys, a
   shard of a Cluster fails by itself and would need its own generation, and a second topology
   doubles the failure tests. The keys are laid out so that Cluster remains possible (O-11).
2. **Decision 1, "reservations expire on their own".** True for the caller and for concurrency
   (a slot carries its expiry). For windows and period counters something must give the estimate
   back, as `Memory.Sweep` does, or the property tests could not run unchanged: a sweeper under a
   lease in a surviving instance (§5.11). It needs no action of the crashed instance.
3. **Decision 2, "no pushing of local deltas back to Valkey on recovery".** Kept exactly for what
   an instance counted while degraded. The design adds deferred settles (§5.12), which complete
   reservations the shared store already holds; they are idempotent by reservation ID and cannot
   double count. If the maintainer reads the decision as excluding these too, they are removed
   and slots held through a blip wait for their expiry (O-6).

Decision 4 is implemented with the safe point (each instance's `min(now − horizon, oldest pending)`
on its own clock) instead of a bare watermark plus a global `now − horizon`: the result is the
minimum the decision names, and it also holds when two instances have different timeouts.
Decision 5 for Traefik is `p2c`, with the statement that it is not least-connections (§5.16).
Decision 6 is included (§5.14).

**Revision, 2026-12-01: the undercount window is one minute longer than §5.7 and §5.12 first said.** The design bounded
the time a request of an outage (or of a loss of the store) is missing from the shared period counters by the horizon
plus the interval, 17 m 30 s with the defaults. The reconciler's cut is truncated to the minute
(`Reconciler.cut`, §5.9), so a request is passed by the cut at the first fold after `start + horizon`, rounded up
to the next whole minute: the real bound is the horizon plus the interval **plus up to one minute**, 18 m 30 s
with the defaults. The wording of §5.7 and §5.12 is corrected above, the guides
([replicas](../../../../docs/operations/replicas.md), [limits](../../../../docs/operations/limits.md),
[failure reference](../../../../docs/reference/failure-behaviour.md)) and ADR 0078 state the corrected bound, and the
tests wait for the corrected bound (T-1182 waits two minutes after recovery). No decision of the maintainer is
changed.

**Revision, 2026-12-01: the Shared twins of T-1161 run fewer schedules than Memory on a pull request.** T-1161 reads
"every property schedule of `Memory`". Each operation of a schedule on `Shared` is a round trip to Valkey (and one
script), so the twins take 60 schedules (10 with `-short`) against Memory's 2000 (200), and the race test 40
operations a worker against 300, from the same seeds: sixty schedules take about five minutes on the test machine,
2000 would take close to three hours, too long for the job that runs on every change. The full counts run in the
scheduled workflow (`shared-schedules`, nightly, one leg for each property so that each finishes within the job's
limit) with `PANDOKOS_TEST_FULL_SCHEDULES=1`; the variable is also the way to run them locally. The assertions are
the same in both. No decision of the maintainer is changed.

**Revision, 2026-12-01: review fixes to the fold and to the settle of another generation.** (1) A fold brings a counter that
is behind the tenant's cut forward from its own cut instead of deleting it, and the reconciler reads ledger pieces from
the earliest of the tenant's cut and the cuts of its counters (§5.10). (2) `settle` of a record of another generation
answers `[3]` and now also frees that record's concurrency slots and the record itself; windows and period counters are
untouched (§5.4, §5.12). The exception to "a script that answers anything but 0 has changed nothing" is stated in §5.4.

**Revision, 2026-12-01: one pipelined connection, and who bounds what.** The client keeps a single pipelined connection
to the primary (`PipelineMultiplex -1`) instead of a pool: after an outage or a restart of the store it reconnects once and
no stale connection fails on first use. The client carries no request timeout of its own (it would cap every call at
`limits.store.valkey.timeout`); each call is bounded by `Shared`: the request path (reserve, settle, release) by
`limits.store.valkey.timeout` (100 ms by default); the background calls (the sweep, loads, folds) by
max(1 s, 10 x timeout), the background wait. The heartbeat (and the probe, which is a heartbeat) is bounded by this
rule, which supersedes the earlier wordings of the same day: (1) the first contact, until a heartbeat has succeeded
once, is one attempt under one deadline of `limits.store.valkey.connect_timeout` (2 s by default), the beat script and
the reads that follow it (INFO memory, the members' settings) together, so that §5.13's one attempt is strictly
bounded; a read cut by that deadline after the beat succeeded is not a failure and is sent again with the next
heartbeat; (2) after a success, a heartbeat that follows a failed one or runs while the breaker is open, which may
have to dial again, waits max(background wait, `connect_timeout`); (3) a heartbeat whose predecessor succeeded waits
the background wait, so the breaker opens as fast as before. Shared owns every one of these deadlines, so the
expiry of a beat is a heartbeat failure (a log, a metric, the breaker open). Against a store that accepts but does
not answer, each probe takes up to max(background wait, `connect_timeout`), so the probes are at most one a second
and slower then. No decision of the maintainer is changed.

**Revision, 2026-12-01: the settings fingerprint is a non-cryptographic hash, and reads only installation keys.** §5.14 first
said SHA-256. The fingerprint is an equality check between instances; installation values are not secret (they are
published in the store), so a cryptographic hash protects nothing and made static analysis report configuration values
(through the whole configuration walked by reflection, the password file paths among them) as sensitive data reaching a
weak hash. `Fingerprint` and `FingerprintDigest` now use FNV-1a 64 (`hash/fnv`), keeping 16 hexadecimal characters, the
key name, NUL and value input and the length-prefixed digest input; and the walk decides on the key name before it reads
a value, so a key that is not of scope `installation`, a `password_file` key and a secret are never read. No decision of
the maintainer is changed.

**Revision, 2026-12-01: the skew is an interval.** The server reads its time somewhere within the heartbeat's call (a heartbeat that had to dial, near the end), so the estimate, taken at the middle of the round trip, is within half the round trip of the true skew. Every successful heartbeat sets the gauge to the estimate. Each threshold (the warning at 2 s, not ready at 60 s) is decided on the interval: wholly beyond it, warn / not ready; wholly within it, clear; straddling it, the previous decision stays, and on first contact, with none, straddling counts as within (no warning, ready). A slow heartbeat is not skipped: against a store that always answers in seconds an instance minutes off is still taken out, and brought back once its clock is fixed. No decision of the maintainer is changed.

**Revision, 2026-12-01: T-1211 and the client's address.** T-1211 said that the audit row of a sign-in carries the
client's address. No audit row stores an address (data-model.md); the address taken from `X-Forwarded-For` through the
trusted proxies is only the source of the sign-in throttle. The case keeps its other checks; that the throttle sees the
client's address through the load balancer is not tested in Compose (it would need a second client in a container) and
rests on the unit tests of the trusted-proxies parsing. No decision of the maintainer is changed.
