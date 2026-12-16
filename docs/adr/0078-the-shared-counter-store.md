# 0078. The shared counter store

- Status: accepted
- Date: 2026-12-01

**Amends** [ADR 0012](0012-limits-and-budget-reservation.md) ("When the counter store is unreachable": the two behaviours
are point 14 here), [ADR 0051](0051-period-counters-and-the-ledger.md) (points 2, 3 and 5: the cut across instances,
the fold, and the admission without the limits that could not be verified) and
[ADR 0048](0048-reserve-and-settle.md) (point 6: an expiry is a defect in process and the normal result of a crash
with the shared store). Builds on [ADR 0049](0049-limit-rules.md), [ADR 0050](0050-quotas-and-budgets-periods-attribution-currencies.md)
and [ADR 0030](0030-keys-format-storage-lookup.md). Requirements LIM-10 and LIM-11; sprint 8.1.

## Context

ADR 0012 named Valkey as the store of counters when several instances serve a tenant, and left everything else: the
topology, the client, the layout, the scripts, what happens when the store loses its data or cannot be reached.
Until now each instance counted alone in memory, so a limit admitted up to *N* times its value with *N* instances,
and the epic that makes replicas supported (epic 8) needs a tenant's limits to be the tenant's. The worker's
reconciliation (ADR 0051) was written for one instance's clock and one writer's queue, and `Memory` is the reference
that every property test describes.

## Decision

1. **Topologies.** A single primary, or a primary found through Sentinel by the client
   (`limits.store.valkey.sentinel.master_name`; the addresses are then the Sentinels). Only the primary is read or
   written. **Valkey Cluster is not supported.** The reason in the maintainer's decision, that an atomic reserve must
   touch platform-wide and tenant limits in one script, does not hold: there is no platform-wide counter, a platform
   rule is a ceiling applied to each tenant. The decision stands for other reasons: the generation, the member
   registry, the expiry index and the leases are installation-wide keys, a shard of a Cluster fails by itself and
   would need its own generation, and a second topology doubles the failure tests. (D-1)
2. **The client library is `github.com/valkey-io/valkey-go`**, Apache-2.0, maintained by the Valkey project, with
   Sentinel and a script helper, pure Go. It is imported by `internal/valkey` only, which exposes what `limits`
   needs and nothing of the library; `limits` declares the interface it uses and imports neither. Client-side
   caching is off and commands that write are never retried by the library. (D-2)
3. **TLS and authentication.** TLS with chain and name verified by default (`limits.store.valkey.tls.mode: verify-full`;
   `disable` is the acknowledged alternative, as for the database). Authentication is required and the password is
   read from a file and never appears in the configuration dump, a log line or an error. The guide gives the ACL of
   the reference: the key prefix and the commands of the scripts. (D-3)
4. **The layout.** Keys are `<prefix>:1:…` (`1` is the layout version); every key of a tenant carries the tenant as
   hash tag; a counter's identifier is the fields of the counter joined by `|` with escaping, so the mapping is
   injective. Keys and values hold identifiers and numbers only: no name, no content, no secret. One counter per
   `counterKey`, as in `Memory`. (D-4)
5. **Scripts are contracts.** Nine constant, embedded Lua files, each with a header that states its contract; every
   key a script touches is in `KEYS` and every value in `ARGV`; no script text is built from a value; a reply's first
   element is a status. One script for reserve and one for settle, so each is one round trip, and the load of a
   period counter is decided by the script's answer ("not loaded"), not asked before. No PostgreSQL access is added
   to the request path. (D-5, D-7)
6. **Numbers.** Counts are integers below 2^53. A cost is two integers, whole millionths and a remainder in units of
   10^-18, with carry and borrow in the script, so the ledger's `numeric(38,18)` crosses the boundary exactly. The
   decoders of every reply take bytes from the network and are a fuzz target. (D-8)
7. **Clocks.** Windows, slots and expiries use the store's clock, read inside the script; three instances with
   three clocks share one window and time never goes back in one. The minute and the period of a request use the
   instance's clock, because the request's start is what the ledger records. Skew is estimated at every heartbeat,
   within half its round trip; above 2 s it is a warning and at 60 s the instance is not ready, each decided only
   when the whole interval of the estimate is on one side of the threshold (otherwise the previous decision stays).
   (D-9)
8. **Generation and epochs; no dependence on persistence.** A random generation token with a lifetime of 15 s, renewed
   by every instance's heartbeat, names what the store holds; a tenant's period state names the generation it was
   installed in and a period counter names the epoch of its state. A change of generation, from an empty or an old
   restart or a failover that lost more than 15 s, makes every instance reload its period counters from the ledger
   at the tenant's next request. Rate windows and concurrency start empty and are right again after the longest
   window and one reservation lifetime. The bounds after a loss are stated. The counter store is not backed up, and
   after a restore of PostgreSQL the generation is deleted. (§5.7, D-22)
9. **One interface for both stores.** `limits.PeriodStore` is implemented by `Memory` and `Shared`; the reconciler,
   the loader and the property tests are written against it, and a schedule that fails on `Shared` is a defect of
   `Shared`. `Memory`'s behaviour does not change. (D-6)
10. **The cut across instances.** Every instance publishes with its heartbeat a safe point, the minimum of its own
    `now` minus its horizon and the start of the oldest record not yet committed by its ledger writer. The cut is the
    minimum of the folding instance's safe point and of every live member's, truncated to the minute. A member is
    live for one horizon after its last heartbeat; an instance that stops cleanly leaves; the cut never moves back.
    (D-11)
11. **The fold by compare-and-set with a lease.** A fold adds a delta to a counter only if the counter's cut is the
    one the delta was computed from, and moves the cut in the same script, so two folds of one interval can never
    count it twice, whatever happens to locks, clocks and processes. A counter behind the tenant's cut is brought forward from its own cut and never deleted. A lease per tenant avoids the duplicate work. A
    PostgreSQL advisory lock is not used: a session lock does not survive a pooler in transaction mode, a
    transaction lock would hold a connection of the worker pool, and a lock should fail with the thing it protects.
    (D-10)
12. **Expiry and the sweeper.** A concurrency slot carries its expiry and needs nobody. A reservation of a crashed
    instance is returned to windows and period counters by a sweeper under a lease, which settles it in mode
    `expire`, idempotently by reservation ID. An expiry is a normal event with the shared store: the warning
    `limit reservations expired` and the existing counter. (D-20)
13. **Events.** Thresholds and `exhausted` events are decided in the instance from the script's answer and
    deduplicated by the table's unique key; there is no mark state in the store. (D-21)
14. **The failing store.** Reserve, settle and release wait at most `limits.store.valkey.timeout` (100 ms). A breaker
    per process opens after five consecutive failures by timeout or connection or a failed heartbeat, probes at most
    once a second, and closes after three successes and at least two seconds. The first contact (the first
    heartbeat and its reads) is one attempt bounded by `limits.store.valkey.connect_timeout`; afterwards a probe,
    which may have to connect again, waits max(1 s, 10 x timeout, `connect_timeout`), and a heartbeat that follows
    a successful one max(1 s, 10 x timeout). `limits.on_store_failure: refuse` (the
    default) answers `503 unavailable` to a request that has limits, and the instance is not ready. `allow`
    degrades to per-instance counters (`limits.Fallback`) seeded with the last value the instance read for each
    counter; a period limit with no value is not verified, and every admission is `unverified`; rate and
    concurrency can reach *N* times their value during the outage. **Nothing counted while degraded is pushed back**
    to the store; it is in the ledger and reaches the counters when the cut passes it. **The undercount window**: a
    request that started during an outage is missing from the shared period counters for at most the horizon plus
    the interval plus up to one minute, because the cut is rounded down to the minute (18 m 30 s with the defaults;
    the design first said the horizon plus the interval, 17 m 30 s). Settles and releases that failed for
    unavailability are queued (at most 10,000, each until its reservation's expiry) and sent when the breaker
    closes, safe late and twice; they carry no local count and are not the pushing that is excluded. The
    client keeps one pipelined connection: after an outage or a restart of the store it reconnects once and
    enforces at once, with no stale connection that fails on first use. This reconciles ADR 0012 (per-instance counters) with ADR 0051 point 5 (admission without the limits
    that could not be verified): per-instance counters where the instance has a basis, unverified where it has none.
    (D-12, D-13)
15. **Versions.** Valkey 8.0 or later is supported; the tests and the reference run 9, one CI leg runs 8. The scripts
    use only commands that Redis 6.2 has, but only Valkey is tested and supported. (D-24)

## Consequences

- With `limits.store.kind: valkey` a tenant's limits are enforced as one instance would enforce them, across any
  number of instances; with `memory` (the default) nothing changes and no connection to Valkey is opened.
- The store is a single point of failure of every request that has limits under `refuse`; Sentinel is supported and
  tested, the timeout and the breaker bound what an outage costs each request, and tenants without rules are not
  affected.
- The store is inside the trust boundary like PostgreSQL: who can write it can lift or exhaust limits; the security
  model gains the component and five rows (TB-9, TM-61 to TM-65).
- A new counter kind needs its script branch, its row in the contract and its place in the property schedules of both
  stores. A patch release may not change the layout version or a script's contract.
- One new direct dependency, a new package that imports it, and a new class of failure to document; the metrics
  catalogue gains nine instruments and the log reference nine lines.
- Which role loads period counters from the ledger and which folds and sweeps is decided with the separate roles of
  sprint 8.2; the degraded mode reads no ledger, so it does not change.

## Alternatives considered

- **`go-redis`:** equally maintained and BSD-2-Clause; it would also work behind `internal/valkey` and brings three
  more modules.
- **Valkey GLIDE:** needs cgo; the image is built with `CGO_ENABLED=0`.
- **Valkey Cluster:** see point 1.
- **Counters in PostgreSQL:** a database round trip per request on the hot path, which ADR 0012 rejected.
- **A PostgreSQL advisory lock for the fold:** see point 11.
- **Loading from the ledger in degraded mode:** a gateway without the worker role in 8.2 cannot read the ledger, and
  the mode exists because something is wrong with the dependencies; it starts from what the instance last read.
- **One hash per tenant:** a long script and a large key for the tenant with the most counters; one counter per key
  keeps each script bounded.
- **Reservations with only a lifetime and no sweeper:** the property tests need windows and period counters to get
  the estimate back, as `Memory.Sweep` does.

## History

- 2026-12-01: proposed with sprint 8.1.
- 2026-12-01: point 15 follows [ADR 0080](0080-supported-majors-of-postgresql-and-valkey.md): Valkey 8 (the floor) to 9 (the latest) is supported; the leg on 8 is `test (valkey-floor)`.
- 2026-12-02: accepted by the maintainer after review.
- 2026-12-02: amended by sprint 8.2 ([ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)): the worker role loads the period counters, folds and sweeps; the scripts are ten (`loadreq` is new), the member registry holds the role, an index of tenants replaces the tenants an instance served, and a gateway without the worker role asks through a queue in the store.
- 2026-12-16: amended by sprint 13.3 ([ADR 0092](0092-ceilings-by-level-and-the-counters-of-an-organization.md)): the identifier that owns a counter (`{<owner>}` in the key) is a tenant's or an organization's; the two never collide. The ten scripts, the key layout, the wire message of the load queue and the methods of `Store` and `PeriodStore` do not change; a request reserves at the organization's owner first and at the tenant's second, with no atomicity across the two slots, and `OwnerLedger` tells the worker which kind of owner a load names.
