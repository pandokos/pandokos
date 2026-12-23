---
id: SPRINT-8.2
title: Kubernetes and split roles
epic: EPIC-8
release: v0.4
status: done
design: draft 2026-12-02
---

# Sprint 8.2 — Kubernetes and split roles

- Epic: [8 — Scale-out and deployment](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [8.1 — Shared counters](../8.1-shared-counters/sprint.md)
- Scope: the epic file, section 8.2, with what 8.1 handed over (its §5.20 and §11), the items the histories of
  epics 1, 2, 3, 4, 5, 6 and 12 carry to 8.2 (§5.12) and the maintainer's five preferences stated before the
  design (§13).
- Risk class: **high** (the start sequence of every installation is rewritten around roles; the load of period
  counters crosses a process boundary; a binary starts to accept a schema it was not built for; the first
  deployment whose roll-out is driven by a controller and not by an operator)
- Decisions implemented: [ADR 0003](../../../../docs/adr/0003-single-binary-with-roles.md) (`--role`),
  [0027](../../../../docs/adr/0027-database-roles-and-session-context.md) (one database user per role),
  [0026](../../../../docs/adr/0026-schema-migrations.md), [0075](../../../../docs/adr/0075-upgrade-policy-and-the-tested-upgrade.md),
  [0078](../../../../docs/adr/0078-the-shared-counter-store.md), [0079](../../../../docs/adr/0079-replicas-behind-a-load-balancer.md),
  [0080](../../../../docs/adr/0080-supported-majors-of-postgresql-and-valkey.md),
  [0062](../../../../docs/adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md),
  [0077](../../../../docs/adr/0077-an-instance-defined-by-configuration-alone.md).
- Decision records changed by this sprint: new **ADR 0081** (separate roles: what each process opens, the role of
  every job, the health listener, the worker loads the period counters; **amends** ADR 0078 "Consequences" and
  points 5, 10 and 12, ADR 0079 points 1 and 6, ADR 0062 point 7), new **ADR 0082** (the mechanism of a rolling
  minor upgrade; **amends** ADR 0026, ADR 0075 point 5 and ADR 0079 point 8), new **ADR 0083** (the Helm chart
  and the supported Kubernetes versions); history lines on 0003, 0027, 0051, 0055, 0077 and 0080. Text in
  [plan.md](plan.md), part E.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled silently
([planning/README.md](../../../../planning/README.md)). The design was written at commit
`21df3360b6ffd54d2f3a0b22fe2f3cdacac2a9e2` (2026-12-02); what was verified by command is §12.

| Given by the epic, 8.1 and the maintainer | Designed in |
|---|---|
| Gateway, admin and worker as separate processes with their own database credentials | §5.1 to §5.5, §5.7, T-1215 to T-1228, T-1243 to T-1253 |
| Helm chart: configuration, secrets, probes, rolling updates, migration job, network policies | §5.10, T-1266 to T-1283 |
| Upgrade test: rolling from the previous release with traffic | §5.9, T-1263, T-1280, and the changed `TestUpgradeWithTraffic` |
| 8.1: the binary's acceptance of the next schema; the compatibility test of every migration; the traffic test turned into the rolling one | §5.9, T-1254 to T-1264 |
| 8.1: which role loads period counters from the ledger, which folds and sweeps | §5.6, T-1229 to T-1242, T-1245 to T-1247 |
| 8.1: the chart carries `limits.store.*` and `shutdown.readiness_delay`; the load-balancer requirements are the ingress's | §5.10, T-1270, T-1274, T-1276 |
| 8.1: the member information gains the role; the inventory of worker jobs gains the role that runs each | §5.6, §5.5, T-1232, T-R108 |
| Exit: the chart installs a working system on a test cluster | T-1278, T-1279 |
| Exit: a rolling upgrade drops no stream that ends within the drain deadline | T-1263 (processes), T-1280 (cluster) |
| Maintainer preferences 1 to 5 | §13 |

## 1. Outcome

`pandokos serve --role gateway`, `--role admin` and `--role worker` run the three roles of ADR 0003 as three
processes, each with one database user, the listeners of its role and the secrets of its role; `serve` without
the flag is the process of today. A scripted administration and inference scenario produces the same
transcript against one process and against three: the API contract does not depend on the topology.

A gateway process never reads the ledger. When a tenant's period counter is not in the counter store, the
gateway asks through the store and a worker loads it from the ledger; the worker also folds, rebases and sweeps
for every tenant, whichever process served it. With no worker running, limits already loaded stay enforced and a
request that needs a load is refused or admitted unverified at once, as `limits.on_store_failure` says.

The repository ships a Helm chart, `deploy/helm/pandokos`, that installs the three roles on Kubernetes 1.35 to
1.37 with PostgreSQL and Valkey as prerequisites: one ConfigMap, secrets mounted as files from Secrets the
operator created, probes on a health listener, rolling updates that drop no stream that ends within the drain
deadline, a migration job, network policies, disruption budgets, a restricted security context, and separate
Services and Ingresses for inference and administration.

A minor upgrade can roll: every migration records the oldest schema version a binary may have been built for
and still run beside it, a binary accepts a newer schema that says it may, and `migrate --rolling-only` refuses
to apply anything else while instances run. The mechanism is tested now with a build of this tree that carries
one more, additive migration; its first use between two releases is from v0.4 to the release after it.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| `serve --role`, `config check --role`; what each process opens; secrets and validation by role | §5.1, §5.2 |
| The health listener: `listeners.health.address`, `listeners.health.metrics_token_file` | §5.3 |
| Start, readiness and stop of each role; the vault's start by role | §5.4, §5.7 |
| The inventory of jobs with the role that runs each, held by a test | §5.5 |
| Counters with separate roles: the load through the store, the index of tenants to fold, the role in the member registry, no worker running | §5.6 |
| Metrics, log lines and failure reference by role | §5.8 |
| Rolling minor upgrade: migration `0018`, the header of a migration, acceptance of a newer schema, `migrate --rolling-only`, lint rule L-24, the compatibility test, the rolling traffic test, the next-schema test build | §5.9 |
| Helm chart `deploy/helm/pandokos` with its value schema | §5.10 |
| Supported Kubernetes versions; chart tests and the CI job on kind | §5.11, §7 |
| Guides: Kubernetes (new), deployment, upgrade §5, replicas, limits, configuration, container, telemetry, database; failure, log and metric references; ADR 0081 to 0083 | plan, part E |

### Not in scope

| Item | Where it belongs |
|---|---|
| Publishing the chart (OCI registry, any change of `release*.yml`) | the closing of release v0.4 (preference 3) |
| PostgreSQL, Valkey, an ingress controller, cert-manager, a monitoring stack as chart dependencies | the operator's; the guide names what each must provide |
| A horizontal autoscaler, an operator, custom resources | not planned; the gateway Deployment can be scaled by any autoscaler |
| A restricted grant that lets the gateway role read the ledger | rejected (preference 1, D-6) |
| Reload of listener certificates and of `upstream.tls.ca_file` without a restart (carried to 8.2 by epics 1 and 3) | epic 10 (D-27, O-7); a rolling restart replaces it and now drops nothing |
| Kubernetes authentication to the key service | epic 10 (O-8); the chart mounts the token or AppRole files |
| A rolling upgrade from v0.3 to v0.4 | impossible: v0.3 refuses a newer schema and has no counter store (8.1 §5.20) |
| Valkey Cluster; cells; mutual TLS | unchanged from 8.1; 8.3 |
| Scale figures on Kubernetes | 10.1 |
| A route, a permission, an error code, a change of `api/openapi/admin.v1.yaml` | none is needed (D-30) |

## 3. Requirements claimed

| ID | Requirement ([requirements](../../../../docs/requirements/README.md)) | Claimed as | Evidence |
|---|---|---|---|
| OPS-04 | "A supported Kubernetes deployment covers configuration, secrets, probes and rolling updates" (S, R4) | met | T-1266 to T-1283, T-R110 to T-R112 |
| OPS-05 | "Gateway, administration and background work can run in one process or separately. The API contract does not depend on the topology" (M, R1 one process, R4 separate) | met for "separately" (one process was R1) | T-1215 to T-1228, T-1243 to T-1253, T-R116 |
| OPS-13 (touched) | upgrade from the previous minor | a minor upgrade may roll when its migrations say so | T-1254 to T-1264, T-1280, T-1281, T-R114 |
| OPS-14, LIM-10 (touched) | consistent limits across instances | with gateways and workers apart | T-1229 to T-1242, T-1247 |
| OPS-12 (touched) | drain at shutdown | under a roll-out controller | T-1252, T-1263, T-1280 |
| VLT-14 (touched) | no secret in any output | the scrape token, the per-role secrets, rendered manifests | T-1216, T-1221, T-1251, T-1268, T-1283 |

## 4. Repository layout

```
cmd/pandokos/
  roles.go                    the --role flag
  serve.go                    the sequence common to every role: configuration, telemetry, vault, health, stop
  serve_gateway.go, serve_admin.go, serve_worker.go   what one role builds and the jobs it registers
  process.go                  the registry of jobs (role, name, function), checks and flushes of one process
internal/config/roles.go      Roles; secrets and validation by role; keys listeners.health.*
internal/server/              listeners by role; health.go: the health listener
internal/limits/
  remote.go                   Remote: the gateway's Ensure through the store
  loadserver.go               LoadServer: the worker's side
  shared_wire.go              the load request and the inverse of the counter ID (fuzzed)
  lua/loadreq.lua             the tenth script; beat, leave, install, foldbegin change
internal/store/migrate/       the header, acceptance of a newer schema, --rolling-only
internal/store/migrations/sql/0018_schema_compatibility.sql
deploy/helm/pandokos/         Chart.yaml, values.yaml, values.schema.json, templates/, ci/*.yaml
test/traffic/                 the traffic generator, moved out of test/upgrade
test/topology/                three or more processes with roles (needs PostgreSQL and Valkey; in make test)
test/upgrade/next/            probe.sql: the migration of the next-schema test build
test/chart/                   render tests (tag chart, needs helm)
test/kind/                    the cluster suite (tag kind), tools.lock, tools.sh, manifests/, ingress/
docs/operations/kubernetes.md new guide; docs/adr/0081-…, 0082-…, 0083-…
```

## 5. Architecture

### 5.1 Roles

`serve --role <list>`: a comma-separated list of `gateway`, `admin`, `worker`; the flag may be repeated; order
and repetition do not matter. Without the flag the process has the three roles and behaves as before this
sprint. An empty or unknown value is a usage error (exit 2, `unknown role "x": gateway, admin or worker`).
`config check --role <list>` validates as that process would. There is no configuration key and no environment
variable for the roles: a role is the shape of a process, given where the process is started (D-1).

| | gateway | admin | worker |
|---|---|---|---|
| Database pool | `database.gateway.*`, and the notification connection to `database.direct_address` | `database.admin.*` | `database.worker.*` |
| Listener | inference | administration | none |
| Health listener (§5.3) | optional | optional | the only one it has |
| Key-encryption key | unwraps data keys (opener) | wraps and unwraps (sealer), activates a version | re-wraps; opens signing secrets of webhooks |
| Counter store (`kind: valkey`) | reserve, settle, heartbeat, load requests | not connected | heartbeat, loads, fold, rebase, sweep |
| Egress guard | providers, issuer keys, collector | credential validation, OIDC, the price refresh asked through the API, issuer keys if `tokens.admin_listener`, collector | webhooks, price refresh and import, collector |
| Caches | principals, credentials, catalogue, rules | none (its own issuer-key cache if `tokens.admin_listener`) | unwrapped keys of the relay |
| Reads the ledger | never | yes, with the admin role's own grant (limit usage, capability check, reports) | yes |

Facts behind the table, read in the code (§12): every component of `serve.go` already takes one pool; three uses
cross roles today and each is resolved: the reconciler of the gateway reads the ledger through the worker pool
(§5.6), the administration API reads it through the worker pool although `pandokos_admin` holds `SELECT` on
`usage_record` (it moves to the admin pool in every topology, D-4), and `vault.Activate` takes the admin and the
worker pool (§5.7). The key-encryption key is needed by all three roles: separate processes do not make "the
admin plane cannot decrypt" true, because sealing a credential unwraps the tenant's data key (D-28).

### 5.2 Configuration by role

One configuration, file or environment, serves every process of an installation: the keys of a role the process
does not run are parsed and range-checked as today, so a mistake shows in every process, but

- **only the secrets of the process's roles are required and read**: `database.<role>.password_file` of its
  roles; `listeners.inference.tls.*` with gateway; `listeners.admin.tls.*` and the OIDC client secret with
  admin; `limits.store.valkey.password_file` (and the Sentinel one) with gateway or worker; the key-encryption
  key and `telemetry.otlp.headers_file` with any role. A file of another role is not opened and need not exist;
- `config.Source` gains `Roles config.Roles` (zero value: all three); `config.ParseRoles(s string) (Roles, error)`;
  `Roles.Has(Role) bool`; `Roles.String()` gives `gateway,admin,worker` in that order.

New validation, each a row of the configuration reference:

| # | Condition | Result |
|---|---|---|
| V1 | gateway without worker and `limits.store.kind` is not `valkey` | error on `limits.store.kind`: `a gateway without the worker role needs the shared counter store` |
| V2 | worker without gateway and `limits.store.kind: memory` | warning: `this worker reconciles no counters` |
| V3 | neither gateway nor admin and `listeners.health.address` empty | warning on `listeners.health.address`: `this process has no listener and cannot be probed` |
| V4 | `listeners.health.metrics_token_file` set and its content shorter than 32 bytes after trimming | error naming the key, never the content |

New keys (both scope `instance`, both in the reference and in `TestKeyScope`):

| Key | Type | Default | Meaning |
|---|---|---|---|
| `listeners.health.address` | host:port | empty (off) | Listen address of the health listener |
| `listeners.health.metrics_token_file` | path | empty | File with the bearer token of `GET /metrics` on the health listener; without it that path answers 404 |

### 5.3 The health listener

A third listener, plain HTTP, for whoever starts and watches the process (a kubelet, a scraper). It serves
`GET` and `HEAD` on `/healthz` and `/readyz` with the handler the other listeners use, and `GET /metrics` when
`telemetry.metrics.prometheus` is true **and** a token file is set: the request must carry
`Authorization: Bearer <token>`, compared in constant time over SHA-256 of both sides; otherwise `401` with
`WWW-Authenticate: Bearer` and the line `authentication failed` (`listener: "health"`, reason `malformed` or
`unauthenticated`). Every other path or method is `404`. No request body is read; header timeout 10 s, 8 KiB
of headers, constants.

- `/healthz` and `/readyz` stay on the inference and administration listeners, where a load balancer checks
  the listener it sends traffic to (requirement 2 of the load-balancer guide). The health listener is for the
  platform, not for the load balancer.
- It opens with the other listeners, after the vault is ready (the rule "nothing listens before the key service
  answers" holds for it), and closes last: after the drain and the flush, so `/readyz` answers 503 and
  `/healthz` 200 for the whole stop.
- The token is a secret of the instance: read once by `config.Load`, kept as `secret.Secret`, never logged, in
  the canary set. It opens `/metrics` on this listener and nothing else: it is the scraper's credential that
  finding F-20 of the threat model asked for (a `platform-auditor` key reads far more than metrics). The
  administration listener's `/metrics` is unchanged (D-3, O-2).

### 5.4 Start, readiness, stop

**Start**, for any set of roles (the order of today, each step only for the roles it concerns): configuration;
pools of the roles, each checked as today (`store.DB.Check`); egress guard; key providers and the vault's start
(§5.7); the role's components; the counter store's first contact when gateway or worker runs with
`kind: valkey`; `ensurePartitions` and the import at start (worker); listeners; jobs.

**Readiness checks** registered by role: `database-<role>` for each pool; `ledger` (gateway); `counter-store`
(gateway or worker, rule of 8.1 D-23); and one new check:

- **`counter-loader`**, registered only in a process with gateway and without worker, with `kind: valkey` and
  `limits.on_store_failure: refuse`. It fails until a heartbeat answer has reported at least one live worker,
  and never fails again for the life of the process. While it fails the process logs `waiting for a worker`
  every 30 s. With `allow` it is not registered. This is the form the maintainer's "a gateway without the
  worker role is not ready until its counters are loaded" can take: §13 point 1 says why it is a gate at start
  and not a standing condition (D-7, O-1).

**Stop.** Gateway and admin stop as today (readiness 503, `shutdown.readiness_delay`, drain, flush, leave the
store). A worker has no drain: on the signal `/readyz` answers 503, the jobs' context ends, each job returns at
its next step (every step is already a transaction or an idempotent call), the worker leaves the store, the
health listener closes. A worker exits within 10 s or logs `shutdown complete` with `forced: true`.

### 5.5 Jobs and their role

Every goroutine a process starts is registered with `process.run(role, name, fn)`; nothing else starts one in
`cmd/pandokos`. The inventory of the failure reference gains the column **Role**, and T-R108 holds the table
equal to the registrations. A process starts exactly the jobs of its roles (T-1228).

| Job | Role | Note |
|---|---|---|
| Ledger writer; limit-event writer; unlimited-traffic audit; authentication-failure audit | gateway | written with the gateway role's grants, by the process that served the request |
| Notification listener and the four caches | gateway | the only role with caches to invalidate |
| Issuer-key cache refresh | gateway; admin too when `tokens.admin_listener` (its own cache) | |
| In-process counters (`kind: memory`): sweep | gateway | |
| Counter store heartbeat and member registry | gateway, worker | each process that is connected |
| Counter store: deferred settles, per-instance counters when degraded | gateway | the worker reserves nothing |
| Limit reconciler: load | worker, on request (§5.6); a process with both roles loads directly | |
| Limit reconciler: fold and rebase; sweep of expired reservations | worker | for every tenant of the index (§5.6) |
| Partitions; usage rollup; retention; tenant deletion; re-wrap; event relay; event retention; price refresh and import at start | worker | unchanged |
| Purge of sessions, throttle rows, sign-in transactions and idempotency keys; the open-sessions gauge | admin | it deletes with grants only `pandokos_admin` holds |
| Bootstrap-key warning; "no administrator" warning | admin | |
| Activation of a key version | admin | §5.7 |
| Retirement of unused key versions at start | worker | §5.7 |
| Key service token renewal | every role | each process holds its own token |
| Metrics and traces export | every role | each process exports the sources of its roles (§5.8) |

### 5.6 Counters with separate roles

**Rule (D-5, D-6).** Only a process with the worker role reads the ledger for the counters: load, fold, rebase.
A gateway holds no credential that could. Verified first that this is workable (§12): a load is needed when a
tenant's state is absent or of another generation (first use, an hour idle, a store that lost its data) and
when a counter appears in a period that began before the tenant's state (a new rule, or the first request of a
key or service account that has a rule of its own); a counter of a period that starts after the state needs no
load (`Shared.NeedsLoad`). Counters are created at first use and their identifiers include the subject, so
nothing can load them ahead of the request: the load stays lazy and must cross from the gateway to a worker.
The only channel both already have is the counter store.

**The load request.**

1. `reserve` answers "not loaded" as today. In a process without the worker role the resolver's `Ensurer` is
   `limits.Remote` instead of the reconciler.
2. `Remote.Ensure(ctx, tenant, limits)`: `NeedsLoad`; nothing to load: return. No live worker known
   (`Shared.Workers() == 0`): return `ErrNoWorker` at once. Otherwise, one flight per tenant in the process:
   run script **`loadreq`** (push the request on the list `P:lq`), then ask the store again
   (`Shared.Recheck`, which ignores the instance's memo of missing counters) after 5, 10, 20, 40, 80 ms and
   then every 100 ms, pushing the request again every second, until nothing needs a load or 5 s have passed
   (`ensureTimeout`, the bound of today): `ErrLoadTimeout`.
3. A worker runs `limits.LoadServer`: it takes requests from `P:lq` with a blocking pop of 1 s on a connection
   of its own, drops a request past its deadline or malformed (`counter load request dropped`, with the
   reason), and calls `Reconciler.Ensure` (the code of today: per-tenant lock, ledger read up to the tenant's
   cut, `install`). At most four loads at a time, a constant. `install` leaves an existing counter alone
   (8.1, T-1169), so a request served twice, by two workers or after a second push, is harmless.
4. The three errors are store failures for the resolver: with `refuse` the request gets `503 unavailable`
   (existing code and problem document), with `allow` it is admitted `unverified` without the period limits
   that could not be loaded; rate and concurrency limits are enforced in both. The existing sampled warning
   carries `error_class` `no_worker`, `load_timeout` or `load_queue_full`.

The request (`shared_wire.go`), JSON, at most 16 KiB and 64 counters (more counters: more requests):
`{"v":1,"t":"<tenant ID>","d":<deadline, Unix ms on the store's clock>,"c":[{"k":"<counter ID>","e":<period end, Unix s>}]}`.
The worker rebuilds each `Limit` from the counter ID (`parseCounterID`, the inverse of `counterID`: subject kind
and ID, provider and model IDs, metric, currency, period start), which is all `Install` and `limits.Sum` read
(`groupMatches`, `groupAmount`). Unknown fields, another `v`, a tenant that is not a UUID, a counter ID that
`counterID` cannot have produced: the request is dropped. The decoder is the fuzz target
`FuzzDecodeLoadRequest`. The request holds identifiers and two instants, no name, no amount, no secret.

**Scripts** (ten; v0.4.0 is not released, so layout version `1` and its contracts change in place, D-9):

| Script | Change |
|---|---|
| `loadreq` (new) | `KEYS[1]` `P:lq`. `ARGV`: request, maximum length (1024), lifetime of the list in ms (60 000). Pushes at the tail unless the list is full; renews the list's lifetime. Answers `[0, length]` or `[<queue full>, length]` (the next free status code) |
| `beat` | `KEYS[5]` `P:mem:role`; `ARGV[6]` the roles of the caller as letters in the order `g`, `w`. Records them; the answer gains `workers`: the members, the caller included, whose role has `w` and whose heartbeat is at most 15 s old (three heartbeats) |
| `leave` | also removes the member from `P:mem:role` |
| `install` | `KEYS[3]` `P:pt`, `ARGV[5]` the tenant ID (the counters' arguments start at 6). On success adds the tenant to the sorted set `P:pt` with the store's time |
| `foldbegin` | `KEYS` gains `P:pt`, `ARGV` the tenant ID. When the tenant has no state of this generation it removes the tenant from `P:pt` and answers "skip" as today |

**The index of tenants to fold.** `Shared.PeriodTenants` reads `P:pt` (pages of 1000) instead of the tenants
this instance served. Every worker folds every tenant of the index under the per-tenant lease of 8.1; a tenant
whose state expired is removed by the first fold that finds none. In a process with every role this is the
same code: identical replicas each try every tenant and the lease makes one of them work (one round trip per
tenant, worker and interval for the others). `Memory` is unchanged.

**The member registry.** The role lives in `P:mem:role` beside `mem:seen`, `mem:safe` and `mem:info`; the info
string keeps its format. A worker's safe point is `now` minus the horizon (it has no ledger writer); the cut is
still the minimum over live members, so a gateway's pending records hold it back as before. An admin process is
not a member: it has no connection to the store, so the agreement check of 8.1 §5.14 covers gateways and
workers only (stated in the guide). That check now compares, between two members, the keys both publish: a
member of another minor publishes a different set, and a rolling minor upgrade must not raise
`installation settings differ` for keys one side does not know (D-10).

**Sweep, fold, rebase** run only where the worker role is (`Shared.Run` sweeps only then; the reconciler's
loop starts only then). A worker-only process builds no `Fallback`: with the breaker open its loops wait.

**No worker running** (the row "Worker" of the failure reference):

| What | Behaviour |
|---|---|
| Limits whose counters are in the store | Enforced exactly as before: reserve and settle need no worker |
| A request that needs a load | `ErrNoWorker` without waiting once the last heartbeat reports no worker (at most 20 s after the last worker's last heartbeat; until then such a request waits up to 5 s and fails with `load_timeout`): 503, or unverified with `allow` |
| Folds and rebases | Stop. Counters keep counting reservations and settles; they are not corrected against the ledger, and each active counter keeps one more live minute per minute until a worker folds (R-2) |
| Expired reservations of a crashed gateway | Not returned until a worker sweeps: counters too high, the safe direction |
| Readiness of running gateways | Unchanged: a worker outage must not take the inference API away from tenants it does not concern |
| Signals | gauge `pandokos.limits.workers` at 0; the line `no worker is running` once, `worker seen` when one returns |
| Everything else the worker does | Waits: rollups, retention, deletions, re-wraps, deliveries of events, price refresh |

The degraded mode of 8.1 (`allow`, store unreachable) reads no ledger and is unchanged.

### 5.7 The vault by role

`vault.Activate(admin, worker, provider)` becomes three steps, each run by the role that holds the grant:

| Step | Role | Change |
|---|---|---|
| Probe the provider | every role | none |
| Retire versions that wrap no data key (`kek_retire`) | worker | at the worker's start |
| Check that the provider holds every active or retiring version (`checkVersions`), on the process's own pool (`kek_version` is readable by the three roles) | every role | a configured version the database does not know yet is accepted by a process without the admin role: activation is the admin's and may not have happened |
| Activate the configured version (`kek_activate`) | admin | none |

`vault ready` gains `kek_activation` values `not-attempted` (no admin role, version known) and `pending` (no
admin role, version unknown to the database). A replaced version is still a refusal to start in every role:
step 0 of the rotation gives every process the new key before any is restarted, as the vault guide prescribes.
The re-wrapper already stops when its provider's version is not the active one, so a worker started before the
admin activated is harmless (read in `rewrap.go`). `vault.Verify(ctx, db, provider) (version, state string, err error)`
is the new entry point; `Activate` keeps its behaviour for a process with admin and worker.

### 5.8 Telemetry by role

- **Resource.** Every signal carries `pandokos.process.roles` (`gateway,admin,worker` or a subset: seven
  values). A process registers only the metric sources of its roles; a process with every role exports exactly
  the series of today.
- **New instruments** (no tenant attribute; M72 to M75 of the metric reference):

| # | Instrument | Kind | Attributes | Where |
|---|---|---|---|---|
| M72 | `pandokos.limits.load.duration` | histogram, s | `pandokos.load.result`: `loaded`, `no_worker`, `timeout`, `queue_full`, `error` | gateway without worker: the wait of `Remote.Ensure` |
| M73 | `pandokos.limits.load.served` | counter | `pandokos.load.result`: `loaded`, `expired`, `malformed`, `error` | worker |
| M74 | `pandokos.limits.workers` | gauge | none | every member: live workers at the last heartbeat |
| M75 | `pandokos.database.schema.versions_ahead` | gauge | `pandokos.database.role` | every role: schema versions the database has beyond the binary's (§5.9) |

- **Log lines** (each in the log reference):

| Line | Level | Fields | When |
|---|---|---|---|
| `starting` (changed) | info | + `roles` | every start |
| `listening` (changed) | info | `listener: "health"` | the health listener |
| `vault ready` (changed) | info | `kek_activation`: + `not-attempted`, `pending` | §5.7 |
| `waiting for a worker` | warn | `waited_seconds` | §5.4, every 30 s |
| `no worker is running` / `worker seen` | warn / info | `workers` | at each change, on gateways |
| `counter load request dropped` | warn | `reason`: `expired`, `malformed` | worker, sampled once a minute per reason |
| `schema ahead of this binary` | info | `role`, `schema_version`, `binary_schema_version` | at start and when it changes |
| `migration refused` | error | `migration`, `compatible_from`, `schema_version` | `migrate --rolling-only` (exit 3) |

- **Failure reference.** New section "Separate roles": one row per role not running (gateway, admin, worker:
  the table above), and "Worker running, store unreachable". The inventory of jobs gains the column Role.

### 5.9 Rolling minor upgrades: the mechanism

ADR 0079 point 8 gives the rule; this is how the binary and the migrator hold it (ADR 0082).

**What a migration declares.** From `0018` on, the first line of a migration file is
`-- pandokos:compatible-from <K>`: the lowest schema version a binary may have been built for and still run on
a database that has this migration. `K` equal to the migration's own version means "only binaries that embed
it" (stop, migrate, start). A lower `K` is a promise that binaries built for schema `K` to `version − 1` keep
working: the rule "add, never rename or drop". The loader refuses a file without the header from `0018` on and a
`K` outside `1 … version`.

The design counts schema versions, not release numbers: a binary knows the schema version it was built for
(the number of its migrations), needs no notion of "next minor", and a minor without migrations costs nothing.
"The schema of the next minor" of ADR 0079 becomes "any newer schema whose every migration declares this
binary's version or lower" (D-13, O-5). A repository test holds the policy of one minor back: `K` is either the
migration's own version or at least the schema version of the release pinned in `test/upgrade/PREVIOUS`.

**Migration `0018_schema_compatibility.sql`** (the whole file):

```sql
-- pandokos:compatible-from 18
-- Sprint 8.2, ADR 0082: each migration records the oldest schema version a binary may have been built for
-- and still run on a schema that includes it. NULL (every row before this one): only binaries that embed it.
ALTER TABLE pandokos.schema_migration
    ADD COLUMN compatible_from integer,
    ADD CONSTRAINT schema_migration_compatible_from_range
        CHECK (compatible_from IS NULL OR (compatible_from > 0 AND compatible_from <= version));
COMMENT ON COLUMN pandokos.schema_migration.compatible_from IS
    'Lowest schema version of a binary that may run on a schema including this migration; NULL: none older';
```

No grant changes: the three runtime roles hold `SELECT` on the table. The migrator writes the column for
versions 18 and later (the column exists inside the transaction of `0018` itself). The ledger is read with
`(to_jsonb(m) ->> 'compatible_from')::integer`, which also works on a schema of version 17.

**Acceptance** (`internal/store/migrate`):

```go
type Applied struct { …; CompatibleFrom int }      // 0 when NULL
type Status struct { …; Ahead int }                 // versions applied beyond the binary's
func Check(ctx context.Context, q Querier, ms []Migration) (ahead int, err error)
```

With `n` migrations in the binary and `k` rows in the ledger: the rows `1 … min(k, n)` must equal the binary's
(name, checksum: `ErrChecksum` as today); `k < n` is `ErrSchemaOlder` as today; for `k > n`, every row
`n+1 … k` must have `0 < CompatibleFrom <= n`, else `ErrSchemaNewer` with the message of today. `serve` logs
`schema ahead of this binary` and continues. `store.DB.Ready` applies the same rule each time the row count
changes, so a running instance stays ready when a compatible migration is applied under it and turns not ready
(the behaviour of today) when an incompatible one is. **`Apply` is unchanged and strict**: a binary never
migrates a schema newer than its own.

**`pandokos migrate --rolling-only`.** Before applying, with `v` the schema version of the database: if the
schema exists and any pending migration has `K > v`, nothing is applied, the line `migration refused` names the
first such migration, and the command exits **3**. An absent schema is migrated. Without the flag `migrate`
behaves as today. The chart runs it with the flag on upgrade (§5.10), so a migration that cannot roll stops an
upgrade before any pod changes.

**The compatibility test of every migration**, in two layers:

1. *Static*, lint rule **L-24** (`test/isolation/lint.go`, as the other rules): in a migration with `K` lower
   than its version, no `DROP` of a table, column, function, view, policy, type, constraint or index that an
   earlier migration created; no `RENAME`; no `ALTER COLUMN … TYPE`, `SET NOT NULL` or `DROP DEFAULT`; no
   `ADD COLUMN … NOT NULL` without `DEFAULT`; no new `CHECK`, `UNIQUE`, `FOREIGN KEY` or trigger on an existing
   table; no `REVOKE`; no `CREATE OR REPLACE FUNCTION` with another signature; no `DELETE`, `UPDATE` or
   `TRUNCATE` of an existing table's rows. Every other statement passes. An exception is not written in the
   lint: the migration declares its own version and the upgrade does not roll.
2. *Dynamic*, `upgrade.TestOldBinaryOnNewSchema` (T-1262): the older binary, as gateway, admin and worker
   processes with short job intervals, runs the upgrade suite's world (administration scenario, inference
   plain and streamed, a quota reached, every job at least once) on the newer schema; no call fails, no log
   line has level error, `/readyz` never answers 503.

**Two pairs of binaries.** Both layers and the rolling test (T-1263) run on:

- *the synthetic pair*, always: this tree against the **next-schema build**, which `make next-binary` builds
  from a copy of the tree with one more migration, `test/upgrade/next/probe.sql` under the next free number
  with the header `-- pandokos:compatible-from <current version>` written by the target. It is the same Go code
  with a schema one version ahead, which is exactly what the acceptance logic must be tested against while
  only one release has the mechanism. The probe (the whole file; the implementer may adapt names to the schema
  lint, not the three classes of change):

```sql
ALTER TABLE pandokos.usage_record ADD COLUMN next_probe text;
ALTER TABLE pandokos.tenant ADD COLUMN next_probe_flag boolean NOT NULL DEFAULT false;
CREATE TABLE pandokos.next_probe (
    tenant_id uuid NOT NULL,
    id        uuid NOT NULL DEFAULT pandokos.uuid_v7(),
    note      text NOT NULL,
    CONSTRAINT next_probe_pkey PRIMARY KEY (tenant_id, id)
);
ALTER TABLE pandokos.next_probe ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.next_probe FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.next_probe
    USING (tenant_id = pandokos.current_tenant_id()) WITH CHECK (tenant_id = pandokos.current_tenant_id());
GRANT SELECT ON pandokos.next_probe TO pandokos_admin;
```

  A second copy, `make next-binary NEXT=incompatible`, writes the header with the probe's own version: the
  pair that must not roll (T-1264, T-1281).
- *the real pair*, when it exists: the release pinned in `PREVIOUS` against this tree, when the pinned binary
  has the mechanism (it needs schema 18 or later) and every migration of the tree beyond its version declares
  it. Today the pin is v0.3.0 and the real pair does not exist; from the moment the pin is v0.4.x the same
  tests run it without a change (the tests read the pin and the headers).

**The traffic test turned into the rolling one.** `upgrade.TestUpgradeWithTraffic` chooses its procedure from the
pin and the headers: stop, migrate, start when the real pair cannot roll (today, and for any later migration
that declares its own version), the rolling procedure when it can. `upgrade.Procedure` gains the rolling steps:
`MigrateRolling` (the new binary's `migrate --rolling-only` while the old instances serve), then for each
instance `Start(new)`, wait ready, `Stop(old)`. The client of the test is the load balancer: it sends to an
instance only while its `/readyz` answers 200, checked every second, and retries only a refused connection.

**What a mixed installation means meanwhile.** Old and new instances share one counter layout (a minor that
changes it uses a new layout version: ADR 0079 point 8, unchanged), one ledger and one outbox. Going back
within the window is a roll-out of the old image: the old binary accepts the schema it already accepted
(T-1263 ends with it). The upgrade guide says what going back does not undo: rows the new version wrote in
columns the old one does not read.

### 5.10 The chart

`deploy/helm/pandokos`, chart API v2, `kubeVersion: ">=1.35.0-0"`, no dependency, no CRD. It renders, for a
release `R`:

| Object | Name | Notes |
|---|---|---|
| ConfigMap | `R-config` | `config.yaml`: the user's `config` merged with the keys the chart manages |
| Deployment × 3 (`topology: split`, the default) | `R-gateway`, `R-admin`, `R-worker` | `args: [serve, --role, <role>]` |
| Deployment × 1 (`topology: single`) | `R` | `args: [serve]`; the identical replicas of 8.1 |
| Service | `R-inference`, `R-admin` | ClusterIP by default; `sessionAffinity: None`; ports 8080 and 8081; no Service for the worker or for the health port |
| Ingress (each off by default) | `R-inference`, `R-admin` | class, annotations, hosts and TLS from values; never one object for both |
| Job (hook) | `R-migrate` | `pre-install`: `migrate`; `pre-upgrade`: `migrate --rolling-only` unless `migration.rollingOnly: false`; its own copy of the ConfigMap as a hook of lower weight; `backoffLimit: 0`; deleted before the next and on success |
| NetworkPolicy | one per component and one for the job | §"Network policies" |
| PodDisruptionBudget | one per component with more than one replica | `maxUnavailable: 1` |
| ServiceAccount | `R` | no token mounted in any pod |
| ServiceMonitor (off by default) | `R` | scrapes the health port with the scrape token's Secret |

**The chart never renders a Secret** (D-19, O-3). Every secret is a reference to a Secret the operator created,
mounted read-only as a file under `/run/pandokos/secrets/`, and each pod mounts only the secrets of its role
(§5.1): the owner's password exists only in the job's pod.

**Values** (`values.schema.json` holds the types, `additionalProperties: false` at every level but `config`,
resources and scheduling fields):

```yaml
image: {repository: ghcr.io/pandokos/pandokos, tag: "", digest: "", pullPolicy: IfNotPresent}   # digest wins; tag defaults to appVersion
imagePullSecrets: []
topology: split                      # split | single
gateway: {replicas: 2, resources: {}, podAnnotations: {}, podLabels: {}, nodeSelector: {}, tolerations: [], affinity: {}, topologySpreadConstraints: [], extraVolumes: [], extraVolumeMounts: []}
admin:   {replicas: 1}               # same fields
worker:  {replicas: 1}               # same fields
single:  {replicas: 2}               # same fields; used with topology: single
config: {}                           # the Pandokos configuration file, as YAML; validated by Pandokos, not by the chart
database:
  passwords: {gateway: {secret: "", key: password}, admin: {…}, worker: {…}, owner: {…}}   # required
  ca: {secret: "", configMap: "", key: ca.crt}
kek:
  local: {secret: "", key: kek, unwrapKeys: []}                 # unwrapKeys: [{secret, key}]
  transit: {token: {secret: "", key: token}, approle: {roleId: {…}, secretId: {…}}, ca: {…}}
  perRole: {}                        # gateway|admin|worker: the same fields, replacing the common ones for that role
counterStore: {password: {secret: "", key: password}, sentinelPassword: {…}, ca: {…}}
tls: {inference: {secret: ""}, admin: {secret: ""}}             # Secrets of type kubernetes.io/tls
auth: {oidcClientSecret: {secret: "", key: client-secret}}
telemetry: {otlpHeaders: {secret: "", key: headers}, scrapeToken: {secret: "", key: token},
            serviceMonitor: {enabled: false, interval: 30s, labels: {}}}
service: {inference: {type: ClusterIP, port: 8080, annotations: {}}, admin: {type: ClusterIP, port: 8081, annotations: {}}}
ingress:
  inference: {enabled: false, className: "", annotations: {}, hosts: [], tls: []}   # hosts: [{host, paths: [{path, pathType}]}]
  admin:     {enabled: false, className: "", annotations: {}, hosts: [], tls: []}
migration: {enabled: true, rollingOnly: true, activeDeadlineSeconds: 600, resources: {}}
shutdown: {readinessDelay: 10s}
startup: {allowanceSeconds: 150}
networkPolicy:
  enabled: true
  inferenceFrom: []                  # NetworkPolicyPeer list: who may reach port 8080 (the ingress controller)
  adminFrom: []
  metricsFrom: []                    # who may reach the health port for /metrics
  egress: {database: [], counterStore: [], keyService: [], collector: [],             # each: [{to: [peers], ports: [..]}]
           dns: true, internet: {gateway: true, admin: true, worker: true, except: [10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16]},
           extra: {gateway: [], admin: [], worker: []}}
podDisruptionBudget: {enabled: true}
serviceAccount: {create: true, name: "", annotations: {}}
```

**Keys the chart manages** and refuses in `config` (`helm template` fails with `config.<key> is set by the
chart: use <value>`): every `*_file` key it mounts (`database.*.password_file`, `database.tls.ca_file`,
`vault.kek.local.key_file`, `vault.kek.local.unwrap_key_files`, `vault.kek.transit.*_file`,
`limits.store.valkey.password_file`, `limits.store.valkey.sentinel.password_file`, `limits.store.valkey.tls.ca_file`,
`listeners.*.tls.cert_file`, `listeners.*.tls.key_file`, `auth.oidc.client_secret_file`, `telemetry.otlp.headers_file`,
`listeners.health.metrics_token_file`), the three listener addresses (`0.0.0.0:8080`, `0.0.0.0:8081`,
`0.0.0.0:8082`) and `shutdown.readiness_delay`. Everything else, `limits.store.*`, `vault.kek.transit.*`,
`support.*`, `telemetry.metrics.*`, `auth.*`, is the user's `config` unchanged. Two defaults the chart derives
when `config` does not set them: `auth.public_origin` from the first host of the administration Ingress, and
`listeners.admin.allow_plaintext: true` only when `tls.admin.secret` is empty (TLS ends at the ingress; the
guide says what that means). T-1276 gives every rendered configuration to `pandokos config check --role`.

**Pods.** One container. Ports `inference` 8080 (gateway), `admin` 8081 (admin), `health` 8082 (all).
`startupProbe` `GET /healthz` on `health` every 5 s with `failureThreshold = allowanceSeconds / 5` (the wait on
the key service at start: the default covers `vault.kek.transit.start_timeout`); `livenessProbe` `GET /healthz`
every 10 s, three failures; `readinessProbe` `GET /readyz` every 2 s, two failures, one success.
Security context, not configurable to anything weaker (T-1271): `runAsNonRoot`, user and group 65532,
`readOnlyRootFilesystem`, `allowPrivilegeEscalation: false`, all capabilities dropped,
`seccompProfile: RuntimeDefault`, `automountServiceAccountToken: false`. An `emptyDir` is mounted nowhere:
the process writes no file.

**Roll-out.** Gateway and admin: `RollingUpdate`, `maxSurge: 1`, `maxUnavailable: 0`, `minReadySeconds: 5`;
`terminationGracePeriodSeconds` = readiness delay + `shutdown.drain_timeout` + `ledger.shutdown_flush_timeout`
+ 10 s, computed from the values (60 s with the defaults). No `preStop` hook: the image has no shell, and
`shutdown.readiness_delay` is the same wait inside the process. The delay is `10s`, twice the Compose
reference's: there a load balancer notices in two checks of 2 s; here the removal of an endpoint travels from
the kubelet through the API server and the ingress controller's watch, with no bound the chart controls
(D-21). Worker: `maxSurge: 1`, `maxUnavailable: 1`, grace 30 s. A change of the ConfigMap rolls every
Deployment (`checksum/config` annotation); a change of a Secret does not, and the guide says
`kubectl rollout restart`.

**Upgrade.** `helm upgrade` runs the job first. A release whose migrations roll: the job applies them while the
old pods serve (they log `schema ahead of this binary`), then the Deployments roll. A release whose migrations
do not: the job exits 3, the upgrade fails before any pod changes, and the guide gives the other path: scale
the three Deployments to zero, `helm upgrade --set migration.rollingOnly=false`. The release notes of each
minor say which of the two it is (a line the release test checks from the headers).

**Network policies** (on by default; a CNI that enforces them is the operator's):

| Component | Ingress | Egress |
|---|---|---|
| gateway | 8080 from `inferenceFrom`; 8082 from `metricsFrom` | DNS; `database`; `counterStore`; `keyService`; `collector`; the internet on 443 except `internet.except` (providers, issuer keys); `extra.gateway` |
| admin | 8081 from `adminFrom`; 8082 from `metricsFrom` | DNS; `database`; `keyService`; `collector`; the internet on 443 (OIDC, validation, price refresh); `extra.admin` |
| worker | 8082 from `metricsFrom` | DNS; `database`; `counterStore`; `keyService`; `collector`; the internet on 443 (webhooks, prices); `extra.worker` |
| migrate job | none | DNS; `database` |

Empty `…From` lists allow nobody; kubelet probes come from the node and are not subject to pod policies in
the CNIs the guide names (stated, with the exception to check).

**Ingress and the ten requirements.** The guide maps each requirement of the load-balancer guide to what holds
it on Kubernetes: 2 and 6 by the readiness probe, EndpointSlices and `shutdown.readinessDelay`; 8 by the two
Services and Ingresses and `adminFrom`; 9 by `sessionAffinity: None` and no affinity annotation; 1, 3, 4, 5, 7
and 10 by the ingress controller's own configuration, which the chart passes through as annotations and does
not write. One controller is run in CI: Traefik, the image the Compose reference pins, with the settings of
its column of the table (D-23, O-4). The administration Ingress must not buffer either: the exports stream.

**`init` is not a job** (D-24): its output is a key, and a job's output is a pod log. The guide gives
`kubectl exec deploy/R-admin -- /pandokos init [--admin-username …]`, which prints to the operator's terminal
and uses the admin role, as `init` does (read in `init.go`).

### 5.11 Kubernetes versions

Supported: the three newest minors, **1.35, 1.36 and 1.37** on 2026-12-02 (`https://dl.k8s.io/release/stable.txt`
answers `v1.37.3`). CI runs the cluster suite on the oldest and the newest: the node images
`kindest/node:v1.35.8` and `kindest/node:v1.37.0` of kind `v0.33.0`, pinned by digest in `test/kind/tools.lock`.
The matrix moves when a kind release ships a node image of a newer minor: the pull request that moves it
changes the lock, the chart's `kubeVersion`, the guide and ADR 0083's history together, and `TestSupportedKubernetes`
(T-R111) fails until it does. The chart uses only APIs that are `v1` in all three: `apps/v1`, `batch/v1`,
`networking.k8s.io/v1`, `policy/v1`. Tools: Helm 4 (`v4.3.2`) for everything, Helm 3 (`v3.22.1`) for lint and
render as well; kubeconform `v0.8.0`; kubectl of the newest supported minor (D-25, D-26).

### 5.12 Items carried forward, each with its decision

| From | Item | Decision |
|---|---|---|
| 8.1 | Which role loads, folds, sweeps; the role in the member information; the role in the inventory | §5.6, §5.5 |
| 8.1 | The mechanism of rolling minors, the compatibility test, the rolling traffic test | §5.9 |
| 8.1 | The chart carries `limits.store.*`, mounts the store's password, sets the readiness delay, probes `/readyz`; the ingress has the ten requirements | §5.10 |
| 8.1 O-4 | Revisit "warn or refuse" on differing installation settings once a roll-out controller exists | Stays a warning: a controller rolls a changed ConfigMap pod by pod, so instances differ by design during every roll |
| Epic 1 | `serve --role`; a worker without a listener needs a health design (1.3 D-17) | §5.1, §5.3 |
| Epic 1, 3 | Reload of listener certificates and of `upstream.tls.ca_file` | Not built (D-27): a rolling restart |
| Epic 2 | "The admin plane cannot decrypt" as a property of the deployment | Not reachable by separating processes (D-28); what separation gives is stated in the security model |
| Epic 3 | The admin process keeps an egress guard for validation, the worker for the download; the worker runs the partitioner | §5.1, §5.5 |
| Epic 3 | The chart reuses the choices of the Compose reference | §5.10: same timeouts, same Traefik settings, secrets as files |
| Epic 4 | The admin process holds the hasher, the purge and its own key cache; only the gateway invalidates caches | §5.1, §5.5 |
| Epic 4, 12 | `auth.public_origin` from the ingress host; the client secret; `support.*`; `init --admin-username` as a job | §5.10; `init` by `kubectl exec` (D-24) |
| Epic 5 | `limits.time_zone` equal on every instance; a default concurrency rule shipped by the chart | One ConfigMap; no rule shipped: rules are data, applied with the declarative commands |
| Epic 5 | The worker-role ledger reader | §5.6 |
| Epic 6 | Metric sources per process; the admin's scrape endpoint; a `ServiceMonitor`; `unwrap_key_files`; activation by admin or worker | §5.8, §5.10, §5.7 (admin) |
| Epic 12 | `vault.kek.transit.*`, token or AppRole files, a start-up allowance, images by digest, the scraper's credential (F-20) | §5.10 (`kek.transit`, `startup.allowanceSeconds`, `image.digest`), §5.3 |
| Epic 12 | Kubernetes authentication to the key service | Not built (O-8) |

## 6. Isolation, permissions, security

One migration and no tenant-scoped table: `0018` adds a column to the migration ledger, which holds no tenant
data and already has no policy by design. No route, no permission. The cross-tenant suite is unchanged and
runs once more against separate processes inside T-1243.

What separation changes, for the security model: a gateway process holds one database credential, with the
gateway role's grants, and cannot read usage, the audit log or people; an admin process cannot append usage or
call the key lookup; a worker has no listener. In one process these were three pools of one address space
(ADR 0003's stated limit); apart they are three credentials in three pods with three network policies. What it
does not change: every role holds the key-encryption key (D-28), and gateway and worker share the counter
store's credential.

The threat model gains: the health listener as an entry point (TB-10: an unauthenticated health answer, a
bearer token for metrics sent in clear inside the cluster, mitigated by the bind address and the network
policy; the token opens nothing else); the load queue (TM-66: who can write the store can make workers read
the ledger for a tenant, bounded by the queue's length, four loads at a time and the per-tenant lock; nothing
the ledger holds leaves the worker but counter values; TM-67: a forged request names counters that do not
exist, which are created with their true sums and expire); a binary on a newer schema (TM-68: only the schema
owner can write the ledger row that makes an old binary accept it); the chart (TM-69: values hold no secret;
the service account token is not mounted; TM-70: the job's pod is the only holder of the owner's password).

Canaries: the scrape token joins the set; no process logs a secret of a role it does not run because it never
reads it (T-1216); the load queue and `P:pt` hold identifiers only (T-1251 scans them); rendered manifests,
`helm get values` and every pod log of the cluster suite are scanned (T-1268, T-1283).

## 7. Test infrastructure and CI

- **`test/traffic`**: the generator, the outcome classes and `Correlate` move out of `test/upgrade` unchanged
  (no build tag), for the upgrade, topology and cluster suites.
- **`test/topology`** (no tag, in `make test`; needs the test PostgreSQL and Valkey): `topology.World` starts
  any number of processes from `instance.Binary`, each with roles, its own listeners and only the secret files
  of its roles (the others point at paths that do not exist). `instance.Process` gains `Health string` and
  `Ready` waits on the listeners the roles have.
- **The differential test** (T-1243): one script of about sixty calls (bootstrap, tenant, credential, keys,
  rules, inference plain and streamed, 429 by rate and by quota, usage, reports, audit, limit usage, an event
  delivered to a webhook, a member with a session, a revocation) is run against one process and against
  gateway, admin and worker processes, each on its own database and store prefix. The two transcripts (method,
  path, status, the problem's `code`, the JSON shape of the body with identifiers, instants and request IDs
  replaced by their kind) must be equal.
- **`make next-binary`** (as `previous-binary`): copies `cmd`, `internal`, `go.mod`, `go.sum` to `local/next/src`,
  adds the probe with its header, builds `local/next/pandokos`; `NEXT=incompatible` builds
  `local/next-incompatible/pandokos`. `make next-image` builds `pandokos:ci-next` and
  `pandokos:ci-next-incompatible` from the same copies with the repository's Dockerfile. `instance.Next(tb)`
  finds the binary and fails, never skips, when it is missing.
- **Chart tests** (`test/chart`, tag `chart`; `make chart-lint`): run `helm` and `kubeconform` from
  `local/tools`. The static part of the chart (files, schema, no Secret in a template) is in `test/repo`
  without a tool, so `make test` keeps it.
- **The cluster suite** (`test/kind`, tag `kind`; `make test-kind K8S=<oldest|newest>`): owns a cluster
  `pandokos-<random>` it creates and deletes; never uses a kubeconfig from the environment. In the cluster:
  PostgreSQL and Valkey from manifests the test renders with the images already pinned in
  `test/db/latest/compose.yaml` and `test/valkey/compose.yaml` (no second pin), TLS from `test/testcert`,
  Traefik with the image pinned in `deploy/compose/replicas/compose.traefik.yaml`. The fake provider runs in
  the test process and is reached by the pods through the gateway address of the kind network, as the Compose
  tests reach it through the host. Images under test are loaded with `kind load docker-image`.
- **Tools.** `test/kind/tools.lock` names, for `helm`, `helm3`, `kind`, `kubectl` and `kubeconform`, the version
  and the SHA-256 of the linux/amd64 and linux/arm64 downloads, and the two node images by digest;
  `test/kind/tools.sh` downloads into `local/tools`, verifies each checksum and refuses a mismatch. The
  workflow runs the same script: no new GitHub Action. The lock is not under Dependabot (R-7).
- **Local.** `helm`, `kind`, `kubectl` and `kubeconform` are not installed where the implementer works; Docker
  is. `make chart-tools` then `make chart-lint` run there. `make test-kind` is tried once; if the sandbox cannot
  run a kind node, the cluster suite is **CI only**, like the Compose tests of 8.1, and the pull request says so.
- **CI** (`ci.yml`; the release workflow calls it and is not touched): job **`chart`** (tools, `make chart-lint`
  with both Helm versions); job **`kind`** with the matrix `oldest`, `newest` (build `pandokos:ci` and the two
  next images, `make test-kind`, cluster logs as an artefact after a canary scan); the job `upgrade` also runs
  `make next-binary` for both variants; the `test` legs run `test/topology` with the rest. PostgreSQL and
  Valkey in the cluster are the latest majors; ADR 0080's legs are unchanged.
- **Time.** Only T-1247 waits for the reconciliation horizon (about 2 m 30 s, in parallel). The cluster suite
  is one cluster per job and one namespace per test.

## 8. Decisions

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | `serve --role` is a flag, a comma list, absent means all; no key, no variable | ADR 0003's wording; a role is where a process is started, and one configuration serves every process | 0081 |
| D-2 | A process opens the pools, listeners and secrets of its roles only; keys of other roles are still checked | Least privilege as a property of the process; one ConfigMap, mistakes seen everywhere | 0081 |
| D-3 | A dedicated health listener (`/healthz`, `/readyz`, `/metrics`); `/metrics` there needs a token from a file | Preference 2; the image has no shell and an exec probe would start the binary every few seconds; "`/metrics` is never anonymous" (ADR 0062) is kept and F-20 gets its metrics-only credential | 0081, amends 0062 |
| D-4 | The administration API reads the ledger with the admin pool in every topology | `pandokos_admin` already holds the grant; one code path is what "the contract does not depend on the topology" asks | 0081 |
| D-5 | Fold, rebase and sweep are the worker's, for every tenant, from an index in the store | A worker must fold tenants it never served; the lease of 8.1 already makes several workers safe | 0081, amends 0078 |
| D-6 | Only the worker loads period counters; the gateway asks through a list in the counter store and waits | Preference 1; no grant on the ledger for the gateway; the store is the one channel both have; cost measured as one push, one pop and polling in milliseconds | 0081, amends 0078 |
| D-7 | A gateway without worker, under `refuse`, is not ready until it has seen a worker once; afterwards a worker outage does not change readiness | §13 point 1 | 0081 |
| D-8 | With no worker a request that needs a load fails at once (`no_worker`), by `limits.on_store_failure` | Waiting 5 s per request for something that cannot come is the worst answer | 0081 |
| D-9 | The store's scripts and keys change under layout version 1 | v0.4.0 is not released: no installation has layout 1 | 0081 |
| D-10 | The settings check compares the keys both members publish | A rolling minor upgrade must not warn about keys one side does not know | 0081, history on 0077 |
| D-11 | An admin process does not connect to the counter store | It needs nothing there; one credential fewer in the pod with the widest database grants | 0081 |
| D-12 | Activation of a key version is the admin's; retirement the worker's; every role verifies | The grants of migration 0016 already say so | 0081 |
| D-13 | Compatibility is recorded per migration as a schema version (`compatible_from`), declared in the file's first line | The binary knows its schema version and nothing about release numbers; the roadmap's release after v0.4 is v1.0, so "the next minor" cannot be computed | 0082, amends 0026 |
| D-14 | Migration `0018` adds the column; rows before it are NULL and mean "not compatible" | v0.3 binaries never accept anything; nothing to backfill | 0082 |
| D-15 | `Apply` stays strict; only `Check` and `Ready` accept a newer schema | A binary must never migrate a schema it does not know | 0082 |
| D-16 | `migrate --rolling-only` (exit 3) and the chart uses it on upgrade | A migration that cannot roll must stop the upgrade before a pod changes, not after | 0082, 0083 |
| D-17 | Lint L-24 and a dynamic test of the older binary on the newer schema, on a synthetic pair always and on the real pair when it exists | Preference 5: only one release has the mechanism, so the next schema is built from this tree | 0082 |
| D-18 | The traffic test chooses stop–migrate–start or rolling from the pin and the headers | The test of 12.3 keeps covering v0.3 to v0.4 and becomes the rolling one by itself | 0082, amends 0075 |
| D-19 | The chart renders no Secret; secrets are references, mounted as files, by role | No secret in a values file or in a release; the configuration already takes files | 0083 |
| D-20 | `topology: split` by default (gateway 2, admin 1, worker 1), `single` available | What a cluster is for; the single process stays supported (OPS-05 says "or") | 0083 |
| D-21 | Probes on the health port; no `preStop`; `shutdown.readinessDelay` 10 s; grace computed | §5.10 | 0083 |
| D-22 | The chart manages paths, addresses and the delay and refuses them in `config`; everything else is the configuration file as it is | One reference, the product's; the chart cannot drift from keys it does not name | 0083 |
| D-23 | Ingress as generic objects with pass-through annotations; Traefik is the controller run in CI | Each controller has its own annotations; ADR 0079 already tests Traefik's settings | 0083 |
| D-24 | `init` by `kubectl exec`, not a job | A job's output is a pod log | 0083 |
| D-25 | Kubernetes: the three newest minors; CI on the oldest and newest that kind ships | Preference 4, verified | 0083 |
| D-26 | Tools downloaded by a script against a lock with checksums; no new GitHub Action | The same script serves CI and a developer; action pins could not be verified here | 0083 |
| D-27 | No certificate reload in this sprint | Not in the epic's scope; a roll-out now drops nothing; it touches four TLS configurations | none (this table), O-7 |
| D-28 | Separate processes do not remove the key from the admin role | Sealing unwraps the tenant's data key (`sealer.go`); only a different envelope would, which is not this sprint's | 0081 |
| D-29 | The chart is not published and the release pipeline is not touched | Preference 3 | 0083 |
| D-30 | One migration; no route, permission, error code or change of the API document; no new Go dependency; two configuration keys; one flag on `serve`, `config check` and `migrate` | Nothing designed needs more | 0081, 0082 |

## 9. Tests

Levels: **U** unit; **D** needs the test database; **K** the test Valkey; **M** several processes
(`test/topology`, needs both); **V** the upgrade suite; **H** chart render (tag `chart`, needs helm); **N** the
cluster suite (tag `kind`, CI); **R** repository test. IDs continue from T-1214 and T-R109.

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1215 | `config.TestParseRoles` | U | Every subset parses in any order, with repetition; empty and unknown are errors; `String` is canonical | OPS-05 |
| T-1216 | `config.TestSecretsByRole` | U | For each subset: the secret files of its roles are required and read, the others are never opened (their paths are directories, which would fail) | OPS-05, VLT-14 |
| T-1217 | `config.TestRoleValidation` | U | V1 to V3 of §5.2, each with its key and message | OPS-05 |
| T-1218 | `config.TestHealthListenerKeys` | U | Defaults, scope `instance`, V4; the token is a `secret.Secret` and absent from the dump | OPS-05 |
| T-1219 | `main.TestRoleFlag` | U | `serve` and `config check`: list, repetition, exit 2 with the message for a bad value | OPS-05 |
| T-1220 | `server.TestHealthListener` | U | The two paths, `GET` and `HEAD`; 404 for anything else; readiness follows the checks | OPS-04 |
| T-1221 | `server.TestHealthMetricsToken` | U | No token file: 404; none or wrong token: 401 and the line; right token: the handler; the token in no line (canary) | VLT-14 |
| T-1222 | `server.TestServeWithoutTrafficListeners` | U | No inference and no admin listener: `Serve` waits for the signal; `/readyz` 503 at once; the health listener closes last | OPS-05 |
| T-1223 | `server.TestListenersByRole` | U | Gateway only: no admin listener; admin only: no inference listener; the stop sequence of each | OPS-05 |
| T-1224 | `main.TestProcessOpensOnlyItsPools` | D | For each single role: only that database user connects (the others' passwords are wrong and the process starts) | OPS-05 |
| T-1225 | `main.TestVaultStartByRole` | D | Non-admin: verifies, does not activate, `not-attempted` or `pending`; a replaced version refuses in every role; the worker retires; admin activates | OPS-05 |
| T-1226 | `admin.TestLedgerOnAdminPool` | D | Limit usage and the capability check answer with the admin role's grants | OPS-05 |
| T-1227 | `main.TestAdminOwnKeyCache` | D | Admin alone with `tokens.admin_listener`: a token is accepted through its own cache | OPS-05 |
| T-1228 | `main.TestJobsByRole` | U | The registry: every job has one role or "every"; a process starts exactly the jobs of its roles | OPS-05 |
| T-1229 | `limits.TestCounterIDRoundTrip` | U | `parseCounterID(counterID(k)) == k` over random and hostile identifiers; text `counterID` cannot produce is refused | LIM-10 |
| T-1230 | `limits.TestLoadRequestWire` | U | Round trip; strictness; the two caps; a request splits at 64 counters | LIM-10 |
| T-1231 | `limits.FuzzDecodeLoadRequest` | U (fuzz) | Never a panic; what decodes encodes back to the same request | LIM-10 |
| T-1232 | `limits.TestMemberRoles` | K | `beat` records the role and reports `workers` with the 15 s freshness; `leave` removes it; a member without `w` is never counted | OPS-14 |
| T-1233 | `limits.TestLoadQueue` | K | Push, order, full at 1024 with its status, the list's lifetime | LIM-10 |
| T-1234 | `limits.TestRemoteEnsure` | K, D | A gateway store and a worker's `LoadServer`: `Ensure` returns when the counters are installed; they equal `limits.Sum` over the ledger; fifty concurrent requests of one tenant cause one push and one ledger read | LIM-10 |
| T-1235 | `limits.TestRemoteEnsureNoWorker` | K | `ErrNoWorker` in under 50 ms with nothing pushed; with a worker back the next call loads | LIM-10 |
| T-1236 | `limits.TestRemoteEnsureTimeout` | K | A worker that does not serve: `ErrLoadTimeout` at 5 s, the request pushed again each second; an install that comes late is harmless | LIM-10 |
| T-1237 | `limits.TestLoadServerDrops` | K, D | Expired and malformed requests are dropped, counted and logged; the next request is served | LIM-10 |
| T-1238 | `limits.TestLoadServerTwoWorkers` | K, D | Two servers: every request is served; one served twice leaves the counters right; a server killed after its pop is covered by the second push | OPS-14 |
| T-1239 | `limits.TestPeriodTenantIndex` | K, D | `install` adds the tenant; a worker that never served it folds it; three workers fold an interval once; a tenant without state leaves the index | OPS-14 |
| T-1240 | `limits.TestPropertySplit` | K, D | The property schedules of 8.1 with the store pair "gateway with `Remote`, worker with `LoadServer`": the same file, one more factory | LIM-10 |
| T-1241 | `limits.TestSettingsCompareCommonKeys` | K | Two members with different key sets: only common keys are compared; equal common keys: no warning | OPS-14 |
| T-1242 | `resolver.TestLimitsWithoutWorker` | U | `refuse`: the error that becomes 503; `allow`: unverified, period limits left out, rate and concurrency enforced; the sampled warning has the class | LIM-10 |
| T-1243 | `topology.TestContractIsTopologyIndependent` | M | §7: equal transcripts for one process and for three | OPS-05 |
| T-1244 | `topology.TestSplitProcessesServe` | M | Each process logs its roles, has the listeners of §5.1 and a health listener; `/readyz` 200 on all | OPS-05 |
| T-1245 | `topology.TestGatewayWaitsForWorker` | M | `refuse`: a gateway alone is not ready and logs the wait; ready when a worker joins; still ready when it stops; `allow`: ready at once | OPS-05 |
| T-1246 | `topology.TestNoWorkerRunning` | M | Worker stopped: a loaded tenant's quota stays exact; an unloaded tenant with a quota gets 503 in under 200 ms once the gauge is 0 (`refuse`) or an `unverified` record (`allow`); a tenant with rate limits only is served; worker back: loads, and after reconciliation counters equal the ledger | LIM-10 |
| T-1247 | `topology.TestLimitsAsOneInstanceSplit` | M | Two gateways, one admin, two workers: the four assertions of 8.1's "as one instance would", and every period counter equals `limits.Sum` after the workers reconciled | LIM-10, OPS-14 |
| T-1248 | `topology.TestRevocationAcrossProcesses` | M | A key revoked through the admin process is refused by both gateways within the bound of ADR 0030 | OPS-14 |
| T-1249 | `topology.TestJobsRunInTheirProcess` | M | Rollup, partitions, an event delivery and a purge each leave their evidence, and each job's log lines appear only in the process of its role; with the worker stopped an event waits and is delivered when it returns | OPS-05 |
| T-1250 | `topology.TestSplitCredentials` | M | Each process has only its own password file; a gateway given the admin user refuses (the check of 1.2); none is a member of two roles | OPS-05 |
| T-1251 | `topology.TestSplitCanary` | M | No secret in any output of any process or health answer; `P:lq` and `P:pt` hold identifiers only | VLT-14 |
| T-1252 | `topology.TestSplitStop` | M | Gateway: delay, drain, leave; worker: out within 10 s and gone from the registry; admin: a streamed export in flight ends | OPS-12 |
| T-1253 | `topology.TestMetricsByRole` | M | Each process exports the series of its roles only, with the roles attribute; the token scrape on each health listener; the admin listener's scrape unchanged; M72 to M75 | OPS-05 |
| T-1254 | `migrate.TestCompatibleFromHeader` | U | Parsed from the first line; missing from 18 on, zero, above the version or malformed: load error | OPS-13 |
| T-1255 | `migrate.TestAcceptNewerSchema` | U | The table of §5.9: accepted with `Ahead`; one row with NULL or a higher `K`: `ErrSchemaNewer`; own rows still checked; `Apply` on a newer schema refuses | OPS-13 |
| T-1256 | `migrate.TestLedgerRecordsCompatibility` | D | Rows from 18 carry the header's value, earlier rows NULL; the ledger of a schema at 17 is read | OPS-13 |
| T-1257 | `migrate.TestRollingOnly` | D | Applies when every pending migration allows the database's version; else exit 3, the line, nothing applied; an absent schema is migrated | OPS-13 |
| T-1258 | `migrations.TestUpgrade0018` | D | From 17 with data: the column, the constraint, grants unchanged, a second run changes nothing | OPS-13 |
| T-1259 | `store.TestReadyOnNewerSchema` | D | A pool stays ready when a compatible migration is applied under it (line and gauge), and turns not ready on one that is not | OPS-13 |
| T-1260 | `isolation.TestLintRollingMigration` | U | L-24: each forbidden class is found in a migration that declares compatibility and ignored in one that does not; the probe passes | OPS-13 |
| T-1261 | `upgrade.TestNextBinary` | V | Both next builds exist, need the tree's version plus one, and the probe's header is what the target wrote | OPS-13 |
| T-1262 | `upgrade.TestOldBinaryOnNewSchema` | V | §5.9 layer 2, on the synthetic pair and, when it exists, the real one | OPS-13 |
| T-1263 | `upgrade.TestRollingUpgradeWithTraffic` | V | Two gateways, admin, worker, traffic with streams up to 20 s: `migrate --rolling-only` under traffic, then each process replaced; every call is complete or a quota refusal; a quota admits exactly its value across the upgrade; old processes logged the schema ahead; counters equal the ledger; one gateway rolled back serves. Synthetic pair always, real pair when it exists | OPS-13, OPS-12 |
| T-1264 | `upgrade.TestIncompatibleNextIsRefused` | V | `--rolling-only` exits 3 and changes nothing; a plain `migrate` makes the old instances not ready with the message of today | OPS-13 |
| T-1266 | `chart.TestLintAndSchema` | H | `helm lint --strict` with every file of `ci/`, with Helm 4 and Helm 3; the schema refuses a table of wrong values | OPS-04 |
| T-1267 | `chart.TestKubeconform` | H | Every render is valid, strictly, for the oldest and the newest supported version | OPS-04 |
| T-1268 | `chart.TestRenderedObjects` | H | §5.10's table for `split` and `single`; no object of kind Secret; the canary values given as Secret names and keys appear nowhere else; `checksum/config` | OPS-04, VLT-14 |
| T-1269 | `chart.TestMountsByRole` | H | Each pod mounts exactly the secrets of its role; the owner's only in the job | OPS-04, OPS-05 |
| T-1270 | `chart.TestProbesAndRollout` | H | Probes, strategy, `minReadySeconds`, the computed grace period, the delay in the ConfigMap, budgets only above one replica | OPS-04 |
| T-1271 | `chart.TestSecurityContext` | H | Every container of every pod, the job included, has the context of §5.10; the schema refuses a weaker one | OPS-04 |
| T-1272 | `chart.TestNetworkPolicies` | H | The table of §5.10; nothing reaches a port not listed; `enabled: false` renders none | OPS-04 |
| T-1273 | `chart.TestMigrationHook` | H | Hook kinds and weights, the flag on upgrade only, `rollingOnly: false`, `backoffLimit`, delete policy, its ConfigMap | OPS-04 |
| T-1274 | `chart.TestIngress` | H | Two independent objects, off by default, pass-through fields, `auth.public_origin` derived | OPS-04 |
| T-1275 | `chart.TestManagedKeys` | H | Each managed key set in `config` fails the render with its message; each managed key exists in the configuration reference | OPS-04 |
| T-1276 | `chart.TestConfigAccepted` | H | The `config.yaml` of every file of `ci/` passes `pandokos config check --role` for each role, with files at the mounted paths | OPS-04 |
| T-1277 | `chart.TestServiceMonitor` | H | Off by default; on: the health port and the token's Secret | OPS-04 |
| T-1278 | `kind.TestChartInstalls` | N | `helm install --wait` with `topology: split`; `init` by exec; a tenant, a credential, a key; a plain and a streamed call through the ingress; a scrape with the token; a worker job's evidence | OPS-04 |
| T-1279 | `kind.TestChartSingleTopology` | N | The same smoke with `topology: single`, two replicas | OPS-04, OPS-05 |
| T-1280 | `kind.TestChartRollingUpgradeWithTraffic` | N | Traffic through the ingress, streams up to 20 s; `helm upgrade` to the next image: the job migrates under traffic, the Deployments roll; no call is partial, a server error, draining or unanswered; old pods logged the schema ahead; a quota admits exactly its value | OPS-04, OPS-13 |
| T-1281 | `kind.TestChartRefusesNonRollingMigration` | N | `helm upgrade` to the incompatible image fails at the hook; no pod was replaced; traffic saw nothing | OPS-13 |
| T-1282 | `kind.TestChartNetworkPolicy` | N | From another namespace: the admin port and the health port refuse; the inference port answers the ingress's namespace only (run when the cluster's CNI enforces policies, which plan A establishes; else recorded as not run) | OPS-04 |
| T-1283 | `kind.TestChartCanary` | N | No canary in any pod log, event, `helm get values`, `helm get manifest` or job log | VLT-14 |
| T-R110 | `repo.TestChartFiles` | R | `Chart.yaml` (API v2, `kubeVersion`, no dependency); the schema closes every level it should; no template names kind Secret; `ci/` has the listed cases | OPS-04 |
| T-R111 | `repo.TestSupportedKubernetes` | R | ADR 0083, the guide, `kubeVersion`, the CI matrix and the lock name the same minors; the node images are pinned by digest | OPS-04 |
| T-R112 | `repo.TestKindInfra` | R | The lock has a version and checksums for every tool; `tools.sh` verifies; the Makefile targets; `ci.yml` has `chart` and `kind` without `continue-on-error`; no image literal under `test/kind` | OPS-04 |
| T-R113 | `repo.TestReleasePipelineHasNoChart` | R | No release workflow names Helm or the chart's directory | OPS-04 |
| T-R114 | `repo.TestRollingRule` | R | Every migration from 18 has the header; `K` is its own version or at least the pin's schema version; each has its upgrade test; the upgrade guide's section 5 states the mechanism; the draft release notes say whether the upgrade rolls | OPS-13 |
| T-R115 | `repo.TestSplitRoleDocuments` | R | ADR 0081 to 0083; the Kubernetes guide's sections; the deployment guide's fourth configuration; the failure reference's section with tests that exist; requirements, roadmap, epic, threat model rows | OPS-04, OPS-05 |
| T-R116 | `repo.TestRoleWiringImports` | R | `serve_gateway.go` imports no administration package and `serve_admin.go` no gateway package (ADR 0003's import rule, extended to the wiring) | OPS-05 |

T-1265 is not used.

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| T-R108 `repo.TestWorkerInventory` | Reads the registrations of `process.run` in `cmd/pandokos`; the inventory has the column Role |
| T-R105 `repo.TestLuaScripts` | Ten scripts; the changed contracts |
| T-R106 `repo.TestReplicasCompose`, the test Valkey's ACL | The store's user may also `rpush`, `lpop`, `blpop`, `llen` |
| `upgrade.TestUpgradeWithTraffic` | Chooses its procedure (§5.9); uses `test/traffic` |
| `upgrade.TestVersionsDoNotMix` | Unchanged for the v0.3.0 pin; states that it is the case of a binary without the mechanism |
| `limits` tests of `PeriodTenants`, the shared-store property factory | The index; one more factory |
| `migrate` tests of `Check` and `compare`; `e2e.TestServeRefusesUnmigratedDatabase` | The new signature; the refusal for an incompatible newer schema is unchanged |
| `config.TestKeysTable`, T-1147 `config.TestKeyScope`, `repo.TestConfigurationReference` | Two keys |
| Log, metric and fuzz reference tests | The lines and instruments of §5.8; one more target |
| `server` tests | The options by role |
| `repo.TestSupportedMajors`, `repo.TestCIRunsDatabaseSuite` | The new jobs start nothing those tests forbid |
| Every other suite | Unchanged, and must pass unchanged: a process with every role behaves as before |

### Requirement coverage

| Requirement | Tests |
|---|---|
| OPS-04 | T-1220, T-1266 to T-1283, T-R110 to T-R113, T-R115 |
| OPS-05 | T-1215 to T-1228, T-1243 to T-1253, T-1279, T-R108, T-R115, T-R116 |
| OPS-13 (touched) | T-1254 to T-1264, T-1280, T-1281, T-R114 |
| LIM-10, OPS-14 (touched) | T-1229 to T-1242, T-1246 to T-1248 |
| OPS-12 (touched) | T-1252, T-1263, T-1280 |
| VLT-14 (touched) | T-1216, T-1221, T-1251, T-1268, T-1283 |

## 10. Definition of done for this sprint

- [ ] Every test of §9 exists under its name and passes; the tests of levels U, D, K, M, V, H and R failed
      before their implementation (plan part B); the changed tests are changed as listed.
- [ ] **Exit:** T-1278 and T-1279 pass on the oldest and the newest supported Kubernetes.
- [ ] **Exit:** T-1263 passes on the synthetic pair and T-1280 on both Kubernetes versions: no stream that
      ends within the drain deadline is dropped.
- [ ] T-1243 finds no difference between the two transcripts.
- [ ] Every suite that existed before the sprint passes without a change other than those listed: a process
      with every role is the process of before.
- [ ] Every job is registered with its role and is in the inventory (T-R108).
- [ ] One migration, `0018`, with its upgrade test and `migrations.sum`; no change of
      `api/openapi/admin.v1.yaml`; no new Go dependency; no new GitHub Action; `release*.yml` untouched.
- [ ] No secret in any test, fixture, log, key of the store, rendered manifest or CI artefact; the canary
      tests pass; `make secrets` passes.
- [ ] `make check` and `make chart-lint` pass; the jobs `test` (all legs), `upgrade`, `chart` and `kind` (both
      versions) pass; T-1282 passed or is recorded as not run with its reason.
- [ ] ADR 0081 to 0083 and the history lines; the Kubernetes guide; the deployment, upgrade, replicas, limits,
      configuration, container, telemetry, database, vault and backup guides; the failure, log and metric
      references; the security model and the threat model; the requirements page; the roadmap and the epic
      file; the draft release notes.
- [ ] The maintainer has decided the open points of §12.

## 11. Consequences for later sprints

- **Release v0.4.0.** Publishes the chart (preference 3): the OCI push, the chart's version and the image
  digest in `values.yaml` belong to the release pipeline's change. The notes say: separate roles and the flag;
  the two keys; the chart and the supported Kubernetes versions; that the upgrade from v0.3 is stop, migrate,
  start; that from v0.4 on a minor may roll and how to tell. After the release `test/upgrade/PREVIOUS` moves to
  v0.4.0 and the real pair of §5.9 starts to run by itself.
- **Every later migration.** Starts with the header. With a `K` below its version it passes L-24 and T-1262 on
  the real pair; with its own version the release notes say the upgrade does not roll. The probe of the
  synthetic pair needs no care: its number and header are written by the target.
- **Every later job.** Registered with `process.run` and a role; a row in the inventory with a test with two
  instances (8.1) and its role.
- **Every later configuration key.** If it names a secret file, the chart mounts it and manages the key
  (T-1275, T-1276 fail until it does); if a role alone needs the secret, §5.2's table gains it.
- **8.3 (cells, mutual TLS).** A cell is a release of the chart with its own database and store prefix; client
  certificates reach the gateway through an ingress that passes TLS through, which the guide of 8.3 states.
- **9.x (providers).** Nothing: a family adds no role and no job.
- **10.1 (figures).** The cost of a load through the worker (M72) against the direct load; counters without a
  worker for an hour (R-2); requests per second on Kubernetes.
- **10.2 or later.** Certificate reload (O-7); Kubernetes authentication to the key service (O-8); a scrape
  token on the administration listener if F-20 is to be closed there too.

## 12. Risks and open points

### What was verified while designing

At commit `21df3360b6ffd54d2f3a0b22fe2f3cdacac2a9e2`, on 2026-12-02:

| Fact | How |
|---|---|
| `serve` opens three pools unconditionally; the reconciler and the administration API read the ledger through the worker pool; `vault.Activate` takes the admin and the worker pool; the purge of sessions uses the admin pool; the limit-event writer, the unlimited-traffic audit and the notification listener use the gateway's | reading `cmd/pandokos/serve.go`, `people.go`, `vaultstart.go`, `internal/vault/activate.go` |
| `pandokos_admin` and `pandokos_worker` hold `SELECT` on `usage_record`, `pandokos_gateway` only column inserts; `kek_version` is readable by the three; `kek_activate` is the admin's and `kek_retire` the worker's; `limit_event` is inserted by the gateway role | `grep GRANT` over migrations 0003, 0006, 0010, 0011, 0016 |
| A load is not needed for a counter whose period starts at or after the tenant's cut and state; counters are created at first use; `PeriodTenants` of the shared store is the set this instance served; there is no installation-wide index of tenants | `internal/limits/shared_period.go` (`NeedsLoad`), `members.go`, `shared_keys.go` |
| `counterID` joins subject kind and ID, provider and model IDs, metric, currency and period start, escaped; `groupMatches` and `groupAmount` read only those fields of a limit | `shared_keys.go`, `usage.go` |
| Limit events are offered at reserve and settle only, never by a fold | `shared_events.go` |
| `Shared.Run` sends the heartbeat and sweeps; the member info is `1 <version> <digest> <fingerprints>`; the settings check counts keys only one side has | `shared.go`, `lua/beat.lua` |
| The re-wrapper stops a pass when its provider's version is not the active one; the sealer unwraps the tenant's data key to seal | `internal/vault/rewrap.go`, `sealer.go` |
| `init` connects with the admin role | `cmd/pandokos/init.go` |
| The migrator compares the ledger as a strict prefix and refuses a longer one; `store.DB.Ready` compares the count; `schema_migration` has `pandokos_version` and no other description of a row; build versions are `dev`, `ci` or the release number | `internal/store/migrate/compare.go`, `apply.go`, `internal/store/check.go`, migration 0001, `Makefile`, `ci.yml` |
| The pin of the upgrade suite is v0.3.0, built from its commit by `make previous-binary`; the tree has 17 migrations | `test/upgrade/PREVIOUS`, `Makefile`, `internal/store/migrations/sql` |
| `/healthz`, `/readyz` are on both listeners; `/metrics` on the administration listener needs `metrics:read`; an unauthenticated scrape was rejected by ADR 0062; F-20 is open | `internal/server/server.go`, ADR 0062, the threat model review |
| The image is distroless static, user 65532, entry point the binary | `Dockerfile` |
| The release workflow calls `ci.yml` (`workflow_call`), so a job added there gates a release without a change of `release.yml` | `.github/workflows/release.yml` line 56, `ci.yml` line 7 |
| The highest identifiers in use are T-1214, T-R109, L-23, M71, TM-65, TB-9; the next ADR number is 0081 | `grep -rhoE` over `planning`, `docs`, `test`, `internal`; `ls docs/adr` |
| Kubernetes: stable is v1.37.3; 1.36 is at v1.36.7 and 1.35 at v1.35.11 | `curl -sL https://dl.k8s.io/release/stable.txt`, `…/stable-1.36.txt`, `…/stable-1.35.txt` |
| kind: the newest release is v0.33.0 (2026-08-26); node images `v1.37.0`, `v1.36.4`, `v1.35.8` exist, pushed the same day; the binary and its `.sha256sum` are served | `go list -m -json sigs.k8s.io/kind@latest`; the tag list of `kindest/node` on Docker Hub; `curl -sLo /dev/null -w '%{http_code}' https://kind.sigs.k8s.io/dl/v0.33.0/kind-linux-amd64.sha256sum` |
| Helm: the latest is v4.3.2 and the latest of the 3 series v3.22.1; the checksum file is served | `curl -s https://get.helm.sh/helm-latest-version`, `…/helm3-latest-version`, `…/helm-v4.3.2-linux-amd64.tar.gz.sha256sum` |
| kubeconform: v0.8.0 (2026-06-04); its schema repository has 1.35.0 and 1.37.0 in the strict stand-alone form; kubectl v1.37.3 has a `.sha256` | `go list -m -json github.com/yannh/kubeconform@latest`; two `curl` to `raw.githubusercontent.com/yannh/kubernetes-json-schema`; one to `dl.k8s.io` |
| `helm`, `kind`, `kubectl`, `kubeconform` are not installed where the design was written; Docker 29.9.3 is | `which`, `docker info` |

**Not verified**, and where the plan settles each: no digest and no checksum is written in this design (plan
A2: the commands); the release notes of kind v0.33.0, which list the node images' digests, could not be read
(GitHub answered 403 from the design environment); whether the sandbox can run a kind node (A2); whether the
pinned kind's CNI enforces network policies (A2, decides T-1282); how the client library sends a blocking
command beside the pipelined connection (A3; the fallback is a non-blocking pop every 20 ms, declared); the
names of Traefik's options as a Kubernetes ingress controller (D3 reads them in the documentation of the pinned
tag); that the probe passes the schema lint as written (A5); that pods reach the test process through the kind
network's gateway on a CI runner (D3; the fallback is the fake provider as a pod); any line of Go, Lua or
template of this design; the time the new jobs take.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The load through the worker is slower or fails where the direct load did not | One push, one pop, polling from 5 ms; the per-tenant flight; M72 with the result; T-1234 to T-1238; T-1240 runs the property schedules across the pair; a process with both roles keeps the direct load |
| R-2 | With no worker for long, counters keep a live minute per minute and scripts slow down | The gauge at 0 and the line; the guide says a worker is not optional and gives the alert; at most 1440 fields a day per active counter; 10.1 measures an hour |
| R-3 | The rewrite of `serve.go` changes the single process | Every existing suite must pass unchanged (DoD); T-1243 compares the two topologies call by call; C3 is reviewed by an agent that did not write it |
| R-4 | The synthetic pair proves the mechanism and not a real migration | L-24 on every real migration; the real pair runs by itself once the pin is v0.4; the probe touches the ledger table, a small table and a new table |
| R-5 | An old binary runs for weeks on a newer schema unnoticed | M75 and the line; the guide's upgrade ends with "no instance reports a schema ahead"; the next minor's migrations declare a `K` it does not satisfy and it turns not ready |
| R-6 | The cluster suite is slow or flaky on shared runners | One cluster per job, namespaces per test; outcomes and generous ceilings, not durations; two versions, not three; if a test cannot be made reliable it is recorded and raised, never made optional in the workflow |
| R-7 | The tools' lock is outside Dependabot | T-R111 and T-R112 hold it together; the Kubernetes guide's maintenance section gives the three commands; the matrix moves by a decision (ADR 0083) |
| R-8 | The implementer cannot run the cluster suite | Render tests and `config check` on every rendered configuration run locally (T-1266 to T-1277); D3 is ordered early so CI iterates |
| R-9 | The ingress controller's options are written wrong | They are read from the documentation of the pinned tag, the same image 8.1 runs; T-1278 and T-1280 go through it; O-4 offers the NodePort fall-back |
| R-10 | The start gate keeps a restarted gateway out while workers are down | Only under `refuse`, only until the first worker is seen; the line every 30 s; O-1 offers both alternatives |
| R-11 | The scrape token travels in clear inside the cluster | It opens metrics only, which hold no tenant data (ADR 0055); the network policy names who may connect; stated in the guide |
| R-12 | The chart drifts from the configuration keys | It names only paths, addresses and the delay; T-1275 and T-1276 run the product's own check on what it renders |
| R-13 | A failed pre-upgrade hook leaves the release marked failed | The guide gives the two ways on (`helm rollback`, or the stop–migrate–start path); nothing was changed in the cluster |
| R-14 | The queue is filled by a tenant with many new counters | 1024 requests of 64 counters; a full queue is a store failure for that request only; one flight per tenant and process |
| R-15 | Two more CI jobs lengthen every pull request | They run beside the others; the image is built once per job; if `kind` exceeds 20 minutes the second version moves to the nightly run by a recorded decision |

### Open points (raised to the maintainer; none blocks part A; O-1, O-2, O-3 and O-5 block part C)

| # | Question | Recommendation |
|---|---|---|
| O-1 | Readiness of a gateway without the worker role (preference 1, changed in form: §13 point 1) | A gate at start under `refuse` (ready once a worker has been seen), no standing condition. Alternatives: (b) not ready whenever no worker is live, which turns a worker outage into an outage of the whole inference API; (c) no gate at all |
| O-2 | `/metrics` on the health listener (preference 2, extended) | Behind a bearer token from a file; without the file the path does not exist. Alternative: anonymous there, which contradicts ADR 0062 point 7 |
| O-3 | Does the chart create Secrets from values? | No: references only. Alternative: an optional `secrets.create` for trials, with every secret in a values file |
| O-4 | The ingress controller run in CI | Traefik, pinned as in the Compose reference. Fall-back if it proves unreliable on runners: the Service as NodePort, with the Ingress objects tested by render only |
| O-5 | Compatibility counted in schema versions with a column added by migration `0018`, instead of "this minor and the next" (preference 5, the mechanism's unit) | Yes: no release arithmetic in the binary; the roadmap's next release is v1.0.0, not v0.5 |
| O-6 | Helm versions | Helm 4.3 for everything, Helm 3.22 for lint and render too, while the 3 series is maintained |
| O-7 | Certificate reload, carried to 8.2 by epics 1 and 3 | Defer to epic 10; a rolling restart replaces it |
| O-8 | Kubernetes authentication to the key service | Defer; the chart mounts token or AppRole files |
| O-9 | `init` by `kubectl exec` rather than a job | Yes |
| O-10 | Default topology and replicas: split, gateway 2, admin 1, worker 1 | Yes; the guide recommends two workers where background work must not wait for a reschedule |
| O-11 | `shutdown.readinessDelay` 10 s in the chart (5 s in the Compose reference) | Yes |
| O-12 | Going back to the old image inside the rolling window is documented as supported | Yes, with what it does not undo; tested by the last step of T-1263 |
| O-13 | The Kubernetes matrix follows what kind ships (today 1.35.8 and 1.37.0, while 1.37.3 is the newest patch) | Yes |
| O-14 | The whole `test/e2e` suite is not run against separate processes | Correct: the differential test and the topology suite are the evidence; the e2e suite asserts on one process's log |
| O-15 | D-28: separation does not keep the key from the admin role | Record it; a different envelope is a decision for epic 10 if wanted |
| O-16 | The settings agreement check does not see admin processes | Accept; one ConfigMap makes them equal on Kubernetes |

### Maintainer decisions on the open points (2026-12-02)

| Point | Decision |
|---|---|
| O-1 | Start gate under `refuse`, no standing condition. The preference "only the worker loads" holds; its readiness form is changed for the evidence of §13 point 1 (a worker outage must not empty the inference Service) |
| O-2 | `/metrics` on the health listener behind a bearer token from a file (ADR 0062 point 7) |
| O-3 | References only: the chart creates no Secret |
| O-4 | Traefik in CI; NodePort with Ingress tested by render only is the declared fall-back |
| O-5 | Compatibility counted in schema versions (`compatible_from`, migration `0018`) |
| O-6 | Helm 4.3 for everything; Helm 3.22 also for lint and render |
| O-7 | Certificate reload deferred to epic 10 |
| O-8 | Kubernetes authentication to the key service deferred |
| O-9 | `init` by `kubectl exec` |
| O-10 | `split` by default: gateway 2, admin 1, worker 1 |
| O-11 | Readiness delay 10 s in the chart |
| O-12 | Going back inside the rolling window documented as supported, with what it does not undo |
| O-13 | The Kubernetes matrix follows the node images kind ships |
| O-14 | Accepted: the differential test and the topology suite are the evidence |
| O-15 | D-28 recorded as a known limit |
| O-16 | Accepted |

## 13. Validation of the maintainer's preferences

| # | Preference | Result |
|---|---|---|
| 1 | Only the worker loads period counters; no restricted read grant for the gateway; a gateway without the worker role is not ready until its counters are loaded | **Kept** for who loads. **Changed in form** for readiness |
| 2 | A dedicated health-only listener, not an exec probe | **Kept**, with a token for `/metrics` |
| 3 | Chart publishing postponed; the release pipeline untouched | **Kept** |
| 4 | The last three Kubernetes minors; CI on the oldest and the newest | **Kept**, with the versions verified |
| 5 | The mechanism and its test now; first real use after v0.4 | **Kept**; the unit of compatibility is the schema version |

1. **The load.** Checked against the code: it is workable and costs little (§5.6, D-6). The latency a request
   pays is one push and a poll that starts at 5 ms, on top of the ledger read it pays today; it is paid at a
   tenant's first use, after an hour idle, after a loss of the store, and for a counter first seen inside a
   running period, not at each new period. **The readiness part cannot be taken literally**, for two facts:
   with the shared store a gateway has no counters of its own (they are in Valkey, per tenant and subject,
   created at first use and expired an hour after the last), so "its counters are loaded" is never true or
   false of a process; and making readiness follow "a worker is live" would take every gateway out of the
   Service when the workers stop, although limits already loaded, rate and concurrency limits and tenants
   without period rules need no worker. What the sentence protects is kept in two places: a request that needs
   a load and cannot have one is refused under `refuse` (never admitted unchecked), and a gateway under
   `refuse` does not become ready before it has seen a worker, which catches an installation whose gateways
   and workers do not meet (another store, another prefix) at the roll-out, where a controller stops. With
   zero workers: §5.6's table. The degraded mode reads no ledger and is unchanged. O-1.
2. **The health listener.** An exec probe would start the 25 MB binary in the container for every probe and
   needs a subcommand that reaches the process; the image has no shell; HTTP probes are what a kubelet does
   natively, and `/metrics` needs HTTP anyway. Added: `/metrics` on that listener needs a token, because ADR
   0062 rejected an anonymous scrape and a gateway or worker process has no admin pool to authenticate a
   platform key with. O-2.
3. **Publishing.** Nothing in `release*.yml` changes; the new CI jobs are in `ci.yml`, which the release
   workflow already calls, so they gate a release without a change there. T-R113.
4. **Kubernetes.** 1.35, 1.36, 1.37; kind v0.33.0 ships `v1.35.8` and `v1.37.0`. The newest patch of 1.37 is
   v1.37.3, for which no node image exists: CI runs what kind ships. Commands in §12; digests in plan A2.
5. **Rolling.** v0.3 to v0.4 stays stop, migrate, start. The rolling test runs now on a next-schema build of
   this tree with one synthetic additive migration, as suggested, plus a build that must not roll; the real
   pair runs by itself when the pin moves to v0.4. One thing differs from the wording: the roadmap's release
   after v0.4.0 is v1.0.0, so "v0.4 → v0.5" is "v0.4 → the next release line", and the mechanism never
   computes a release number (O-5).

### Deviations of the implementation from the plan

1. **One cluster per test.** The cluster suite (plan B2, section 7) shares one cluster; the implementation makes one
   kind cluster per test (six creations), so the job ceiling is 75 minutes (R-15 assumed 20). The suite had never
   run when this was decided and restructuring it blind is riskier than the cost in time; the ceiling and the
   structure are to be revisited after the first runs.
2. **The way in to the ingress.** Traffic reaches the controller on the node's published port 80 (the node
   container's IPv4 address on the kind network, Traefik's `hostPort`). Where that address cannot be reached from
   the runner the suite falls back to `kubectl port-forward` to the controller's Service and says so in its log;
   the administration Service and `/metrics` are reached by port-forward in any case.
3. **The Valkey of the cluster** runs with the ACL of `test/valkey/up.sh`, whose command list the suite reads from
   that script (no second copy), and not with `+@all`.
4. **The log level of `schema ahead of this binary`** is info, as section 5.8 says: a normal rolling upgrade must
   not make every old pod warn.
5. **A worker's stop.** A process with no traffic listener does not wait for `shutdown.readiness_delay` (section 5.4:
   a worker has no drain); the chart's worker grace period is `ledger.shutdown_flush_timeout` + 21 s (the flush,
   the 10 s its jobs may take, one second to leave the members, 10 s of margin), 31 s with the defaults, where the
   plan said 30 s.
