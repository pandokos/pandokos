# 0081. Separate roles: what each process opens, the role of every job, the worker loads the counters

- Status: accepted
- Date: 2026-12-02

**Amends** [ADR 0078](0078-the-shared-counter-store.md) (points 5, 10 and 12 and "Consequences": who loads, folds and
sweeps; ten scripts; the index of tenants and the queue), [ADR 0079](0079-replicas-behind-a-load-balancer.md) (points 1
and 6: the inventory of jobs has a role) and [ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md)
(point 7: a second scrape endpoint with its own credential). Implements [ADR 0003](0003-single-binary-with-roles.md)
(`--role`) and [ADR 0027](0027-database-roles-and-session-context.md) (one database user per role). Requirements OPS-05
and OPS-14; sprint 8.2.

## Context

ADR 0003 said one binary can run any combination of three roles, and every guide until sprint 8.1 said there is no
flag: a process always had the three pools, the two listeners and the worker's jobs. With a cluster the point of the
roles is that each process holds the credentials, the listeners and the secret files of its role and nothing else, and
that the data plane scales without the rest. Reading the code for this sprint found three uses that cross roles
today: the limit reconciler of a gateway reads the ledger through the worker pool, the administration API reads the
ledger through the worker pool although the administration role holds `SELECT` on `usage_record`, and
`vault.Activate` takes the administration and the worker pool. The key-encryption key is needed by every role, because
sealing a credential unwraps the tenant's data key.

## Decision

1. **`serve --role <list>` is a flag** (also on `config check`): a comma-separated list of `gateway`, `admin` and
   `worker`, repeatable, order and repetition irrelevant. Without it a process has the three roles and behaves as before
   this sprint. An empty or unknown value is a usage error (exit 2). There is no configuration key and no environment
   variable for the roles: a role is the shape of a process, given where it is started, and one configuration serves
   every process of an installation.
2. **A process opens the pools, listeners and secrets of its roles only.** The keys of the other roles are still parsed
   and range-checked, so a mistake shows in every process, but their secret files are not required and not opened. A
   gateway without the worker role needs `limits.store.kind: valkey` (a configuration error otherwise); a worker
   without a gateway on `memory` and a process with no listener and no health address get a warning.
   With `credential-broker.call.enabled` the gateway role also serves brokered calls on the inference listener and
   inserts their records into `connection_call` ([ADR 0099](0099-the-brokered-call.md)).
3. **A health listener** (`listeners.health.address`, plain HTTP): `GET` and `HEAD` on `/healthz` and `/readyz`, and
   `GET /metrics` only when `telemetry.metrics.prometheus` is true and `listeners.health.metrics_token_file` is set, with
   `Authorization: Bearer <token>` compared in constant time (404 without a token file, 401 otherwise). The token (at
   least 32 bytes, a `secret.Secret`, in the canary set) opens `/metrics` and nothing else: the scraper's credential that
   finding F-20 of the threat model asked for. The administration listener's `/metrics` is unchanged. The health
   listener opens after the vault is ready and closes last, so `/readyz` is 503 and `/healthz` 200 for the whole stop.
   `/healthz` and `/readyz` stay on the other listeners, where a load balancer checks the listener it uses.
4. **Every goroutine a process starts is registered with a role** (`process.run(role, name, fn)`), and a process starts
   exactly the jobs of its roles. The inventory of the failure reference has a Role column and a test holds it equal to
   the registrations. Ledger and limit-event writers, the caches and their notification listener, the in-memory sweep
   and the counters' deferred settles are the gateway's; partitions, rollup, retention, deletion, re-wrap, the event
   relay, the price refresh and the retirement of unused key versions, the worker's; the purge of sessions and the
   administration warnings, the administration's; the heartbeat, the key-service token renewal and the export of
   telemetry belong to every role that has the thing they serve.
5. **The administration API reads the ledger with the administration role's own grant**, in every topology: limit usage,
   the capability check and the reports. One code path is what "the API contract does not depend on the topology" asks.
6. **Only a process with the worker role reads the ledger for counters** (load, fold, rebase). A gateway without it
   asks through the counter store: it pushes a request on a list (`P:lq`) and polls the store for the counters for up to
   5 s; a worker takes requests with a blocking pop, serves at most four at a time and installs what the ledger says
   (an existing counter is left alone, so a request served twice is harmless). The request is JSON of at most 16 KiB and
   64 counters, with the tenant, a deadline on the store's clock and the counter identifiers and period ends, no name,
   amount or secret; its decoder is strict and fuzzed. Three failure classes are store failures of the resolver:
   `no_worker` (no live worker reported by the last heartbeat; fails at once), `load_timeout` and `load_queue_full`
   (1024 requests): `refuse` answers `503 unavailable`, `allow` admits `unverified` without the period limits that could
   not be loaded, rate and concurrency enforced either way.
7. **An index of tenants to fold** (`P:pt`, a sorted set the load adds the tenant to) replaces "the tenants this instance
   served": every worker folds every tenant of the index under the per-tenant lease of sprint 8.1, and the first fold
   that finds no state removes the tenant. Fold, rebase and the sweep of expired reservations run only where the worker
   role is.
8. **The member registry records the role** (`P:mem:role`), and the answer to the heartbeat reports `workers`: the
   members with the worker role whose heartbeat is at most 15 s old. A gateway without the worker role, under `refuse`,
   is not ready until it has seen a worker once (the check `counter-loader`, a start gate), and a worker outage after
   that does not change its readiness: it would empty the inference Service for tenants it does not concern, and the
   rest of the API works without a worker. With `allow` the check is not registered.
9. **The vault starts by role.** Every role probes its provider and checks that it holds every active or retiring
   version (a version the database does not know yet is accepted by a process without the administration role); the
   administration role activates the configured version; the worker retires versions that wrap no data key. `vault
   ready` gains `kek_activation` values `not-attempted` and `pending`. A replaced version is still a refusal to start in
   every role, so step 0 of a rotation stays.
10. **An administration process is not a member of the counter store**: it needs nothing there, and the pod with the
    widest database grants holds one credential fewer. The agreement check of sprint 8.1 therefore covers gateways and
    workers.
11. **The settings check compares the keys both members publish**, so that a rolling minor upgrade does not warn about
    keys one side does not know. It stays a warning: a controller rolls a changed ConfigMap pod by pod, so instances
    differ by design during every roll.
12. **What separation does not give: the key.** Every role holds the key-encryption key (point 9), so "the administration
    plane cannot decrypt" is not a property of the deployment; the gateway and the worker share the counter store's
    credential. What separation gives is a database credential, a set of listeners and a set of secret files per process
    and, with the chart, a network policy per process.
13. The store's scripts and keys change under layout version 1: version 0.4.0 is not released, so no installation has
    layout 1 (`loadreq` is new; `beat`, `leave`, `install` and `foldbegin` change).

The configuration gains two keys (`listeners.health.address`, `listeners.health.metrics_token_file`, scope `instance`),
the member registry and four instruments (M72 to M75) and eight log lines or fields; there is no new route, permission,
error code or migration (the migration of sprint 8.2 is ADR 0082's).

## Consequences

- A process with every role behaves as before; the existing suites run unchanged, and a topology suite runs the contract
  of the API against one process and against three with the same transcripts.
- A gateway without a worker degrades in three named ways when no worker runs (counters loaded keep being enforced; a
  request that needs a load fails at once; folds stop and counters, uncorrected, keep counting). The user of the counter
  store needs four more commands in its ACL (`rpush`, `lpop`, `blpop`, `llen`).
- Every later job is registered with a role and has a row and a test with two instances; every later key that names a
  secret file is mounted by the chart and managed by it.
- The cost of a load through a worker (one push, one pop and polling in milliseconds) is measured by the figures work
  of epic 10 (M72).
- Certificate reload and Kubernetes authentication to the key service are not built; a roll-out restarts.

## Alternatives considered

- **A definer function or a column grant that lets the gateway read sums of the ledger:** it gives the gateway a
  credential that reads usage, which the role split exists to prevent.
- **An RPC between gateway and worker:** a new listener, a new credential and a new failure mode; the counter store is
  the one channel both already have.
- **Preloading every counter:** counters are created at first use with the subject in their identifier, so nothing can
  be loaded ahead of the request.
- **A queue in PostgreSQL:** the gateway would need a write grant there and the wait would be measured in polling
  intervals of a table.
- **An exec probe:** the image has no shell, and every probe would start the binary.
- **An anonymous scrape:** `/metrics` is never anonymous (ADR 0062), and the platform key that the administration
  listener asks for reads far more than metrics.
- **A standing readiness condition on the workers:** a worker outage would remove every gateway from the Service.

## History

- 2026-12-02: proposed with sprint 8.2.
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-22: sprint 15.2 adds to point 2 what the gateway role serves and writes for the credential broker ([ADR 0099](0099-the-brokered-call.md)).
- 2026-12-22: sprint 15.3 adds to point 2 what the gateway role does for a renewing connection: it asks the token endpoint, seals the access token with the tenant's data key and writes `connection_grant` ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12-23: sprint 15.3 adds to point 2 that the gateway role opens a secret of its tenant's organization through `tenant_organization_secret`, serves the return of a consent and sends revocations, and that the worker runs the hygiene of consents ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12-23: amended by [ADR 0101](0101-records-export-and-oversight-of-connections.md) (sprint 15.4): the worker runs a second job of the credential broker, the retention of the records of calls.
