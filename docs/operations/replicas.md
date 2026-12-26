# Running several instances

This page is for an operator who runs more than one instance of Pandokos behind a load balancer: what the
instances share and what each keeps, the counter store (Valkey) they share for limits, how to configure it,
what limits then guarantee, what happens when the store fails or loses its data, clocks, restarts, and how to
move from one instance to several. It applies from sprint 8.1 ([ADR 0078](../adr/0078-the-shared-counter-store.md),
[ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md)). The load balancer is the
[next page](load-balancer.md); the Compose reference that puts both together is in
`deploy/compose/replicas` ([Compose guide](compose.md#three-replicas-behind-a-load-balancer)).

Instances are **identical** or **separate by role**. Without `--role` a process runs every role (inference,
administration and the worker's jobs); `serve --role gateway`, `--role admin` and `--role worker` run one role each,
from the same image and the same configuration ([section 11](#11-roles), [Kubernetes guide](kubernetes.md)). Valkey
Cluster is not supported.

## 1. What several instances share, and what each keeps

| | Shared | Kept by each instance |
|---|---|---|
| **PostgreSQL** | Everything that is the installation's: tenants, keys, rules, credentials (sealed), the usage ledger, the audit logs, the events, the migrations. It is the source of truth; every guide says so | Its connections (the pools of [database guide](database.md): with *N* instances the server sees *N* times the pools) |
| **Valkey** (the counter store) | The counters of limits: the rate windows, the concurrency slots, the period counters of days and months, the reservations in flight, the list of live instances | What it last read from Valkey, while the store is away and `limits.on_store_failure` is `allow` (section 5); the queue of settles to send when it is back |
| **Caches** | Nothing: the caches of keys, principals, credentials, data keys, the catalogue and limit rules are per instance. Every instance hears every PostgreSQL notification, and the lifetimes of the caches bound the staleness, so a key revoked through one instance is refused by all of them within the bound of [ADR 0030](../adr/0030-keys-format-storage-lookup.md) (`cache.principal_ttl`, at most 60 s; normally under one second) | Its caches |
| **The ledger buffer** | The ledger table | The buffer of usage records: a request has one record, written by the instance that served it; rows are inserted and never updated |
| **The listeners** | The address the load balancer sends to | The inference and administration listeners, with the certificate each presents |
| **The worker's jobs** | Each job is safe with *N* instances, by a lock, a lease, a unique key or an idempotent step; the inventory is [section 6a of the failure reference](../reference/failure-behaviour.md#6a-the-jobs-of-the-worker-with-several-instances), and a test holds it equal to the code | Each job runs in every instance |

No request needs a second request to reach the same instance: sessions are not sticky and a test shows none needs
to be ([load balancer guide](load-balancer.md#the-ten-requirements)).

## 2. The counter store

**The version.** Several instances with a shared store need v0.4 or later. v0.3 ignores the `PANDOKOS_LIMITS_STORE_*`
variables (it only warns of unknown ones) and counts per instance. The Compose reference in `deploy/compose/replicas/`
runs the image `ghcr.io/pandokos/pandokos:0.7` by default.

Counters live in **Valkey**, which every instance reaches. PostgreSQL stays the truth: Valkey can lose all it
holds at any moment (section 6) and the instances notice, rebuild what the ledger can rebuild, and start empty
what it cannot. Reserve is one round trip to Valkey and settle is one; the request path gains no access to
PostgreSQL.

**Topologies.** A single primary, or a primary found through Sentinel: with
`limits.store.valkey.sentinel.master_name` set, `limits.store.valkey.addresses` are the Sentinels. Only the primary
is read or written. Valkey Cluster is not supported in v0.4; the keys of a tenant share a hash tag, so a later
Cluster would not need a new layout, but the installation-wide keys (the generation, the member registry, the
expiry index, the leases) are not laid out for shards. With a single primary, the store is a single point of
failure of every request that has limits (section 5); Sentinel is documented here and tested in CI, and the
reference does not ship it.

**Versions.** Valkey 8.0 to 9: every major from the floor, 8, to the latest stable that the tests run
([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)). CI runs the suites on 9 (the reference pins 9)
and one leg on 8 on every change, every major every night, and a major in each pull request that updates it. The scripts use
only commands that Redis 6.2 has, so a server that speaks the protocol is expected to work, but only Valkey is
tested and supported.

**The reference runs the latest.** `deploy/compose/replicas` runs PostgreSQL 19 and Valkey 9 (9.2.1), the latest majors
the tests run, as the single-instance reference does. A replicas installation started from `main` before v0.4.0 may
still run PostgreSQL 18: move its database with the
[procedure of the Compose guide](compose.md#moving-an-installation-from-postgresql-18-to-19) before you pull the new
file (it applies to this reference too, with the file names of its section).

**Moving the counter store from Valkey 8 to 9.** The counters are not the truth (section 1): what Valkey loses is
rebuilt from the ledger, and the cost is the one of section 6. So the simplest move is to replace the image and start
it again, which is what the reference's Valkey needs (it keeps no data). Valkey 8 was never the reference's, so this
is for an installation that runs its own Valkey 8.

1. Choose a quiet moment. Instances that keep running see the store go away, which is section 5: with
   `on_store_failure: refuse` (the default) a request that has limits is refused with `503` and the readiness check
   `counter-store` fails until the new server answers; with `allow` the instances count alone and mark their
   admissions `unverified` for the outage, which is short for a restart. Stopping the instances first
   (`docker compose stop pandokos-1 pandokos-2 pandokos-3`) avoids both; with a load balancer in front, the callers
   then get its error instead.
2. Replace the image (in the reference, the `valkey` line of `compose.yaml`) and start the store:
   `docker compose -f compose.yaml -f compose.haproxy.yaml up -d valkey`, then the instances (`up -d --wait`).
3. What happens next is section 6: a store that started empty has no generation, so each instance logs `counter
   store restarted` once and `pandokos.limits.store.generation_changes` rises by one per instance. Rate windows and
   concurrency start empty (a tenant can be admitted up to twice its rate in that minute); the period counters are
   reloaded from the ledger at each tenant's next request, and a request in flight at the stop is missing from them
   for at most 18 m 30 s with the defaults, then they are exact.

**To keep the data**, when your Valkey persists (RDB or AOF): Valkey 9 loads the files a Valkey 8 wrote (checked
with 8.1.12 and 9.2.1: the 9 server read the 8 server's AOF and RDB on the same volume and returned the key). Stop
Valkey 8 so that it saves, start 9 on the same volume and the instances find their counters; the generation survives
when the file is less than 15 s old, as at any restart (section 6). For a primary with replicas, or with Sentinel,
follow Valkey's own upgrade procedure (replicas first, then a failover) and read the failover rows of section 6. Valkey does
not promise that 8 reads files that 9 wrote, so keep a copy of the files before the move if you want a way back.

**Settings the store relies on.**

- `maxmemory-policy noeviction`. A store that evicts keys resets a counter in silence; with `noeviction` a full
  store refuses the write instead, and `limits.on_store_failure` decides what the request gets. Any other policy
  is the warning `counter store may evict keys` at first contact (or at the next heartbeat, if the store was too slow
  to answer within `connect_timeout`).
- Persistence is your choice, and **correctness never depends on it**. The reference runs with no persistence
  (`save ""`, `appendonly no`): nothing is lost that the ledger does not rebuild, and a restart from an old file
  is a case the product handles (section 6). Turning persistence on is harmless.
- The store is on a network that only the instances reach. It holds identifiers and numbers (below) and, whoever can write to it, can lift or exhaust a tenant's limits.

**What Valkey holds.** Keys carry tenant, service account, key or mapping, provider and model *identifiers*, a
metric, a currency code and a period start; values are counts, token counts, costs and times. No name, no model
name, no content, no credential, no key material and no request body. A reservation record holds the request ID.
Whoever can read the store sees which tenants are active and how much they spend: it is inside the installation's
trust boundary like PostgreSQL ([security model](../architecture/security-model.md)).

**TLS and authentication.** TLS is on and verified by default (`limits.store.valkey.tls.mode: verify-full`:
certificate chain and name; `disable` is an acknowledged alternative, as for the database). The certificate of the
store must name the host each address in `limits.store.valkey.addresses` gives; `limits.store.valkey.tls.ca_file`
holds the authorities to trust. Authentication is required: `serve` refuses `kind: valkey` without
`limits.store.valkey.password_file`. The password is read from a file and is never in the configuration dump, a log
line or an error.

**The ACL.** Give Pandokos an ACL user that can touch the keys of its prefix and only the commands the scripts use.
The reference's `setup.sh` writes this user (the password's SHA-256 in the ACL file, never the password):

```
ACL SETUSER pandokos on '#<sha256 of the password>' '~pandokos:*' resetchannels -@all +evalsha +eval +script|load +time +info +ping +hello +auth +client|setinfo +client|setname +get +exists +ttl +pttl +set +del +unlink +expire +pexpire +pexpireat +hget +hmget +hgetall +hset +hdel +hlen +hincrby +zadd +zrem +zcard +zrange +zrangebyscore +zremrangebyscore +zscore +sadd +srem +scard +smembers +sismember +rpush +lpop +blpop +llen
```

`~pandokos:*` is the key pattern of the default `limits.store.valkey.key_prefix`; change both together. The default
user is turned off (`user default off`). **With Sentinel add `+role`**: the client asks the primary for its role
during the handshake that follows a failover, and a user without `+role` is refused there. The Sentinels
themselves are given a password with `limits.store.valkey.sentinel.password_file`, when they have one.

**Two installations on one Valkey** need two prefixes (`limits.store.valkey.key_prefix`). Never share a prefix
between installations: their counters would be added together.

**Sizing.** Every key has a lifetime and a tenant's state expires an hour after its last use, so memory follows
the tenants that are active, not the tenants that exist. Measured with `MEMORY USAGE` on Valkey 9.2.1, a rule of
thumb for one active tenant:

```
bytes ≈ 500 + 130 × (rate windows) + 800 × (period counters) + 660 × (reservations in flight)
```

A period counter holds the minutes between the cut and now, up to about 20 with the defaults, two fields each, about
800 bytes; a window about 130 bytes; a concurrency set 70 bytes a slot; a reservation in flight about 660 bytes (its
record, its slot and its entry in the expiry index). A tenant with a concurrency limit, two rate windows and six
period counters (the nine limits of the benchmark) and 20 requests in flight held 18.7 KB; with 5 requests in flight
it is about 9 KB, so 10,000 active tenants need about 90 MB. Set `maxmemory` with headroom, watch `used_memory`, and
remember that `noeviction` turns exhaustion into errors, which `limits.on_store_failure` then decides. The cost of a
call, and the empty `SLOWLOG` of the benchmark, are in the [limits guide](limits.md#17-the-cost-of-the-shared-store).
What a limit costs a call is in the [performance guide](performance.md#3-what-a-call-costs). With three instances and
10,000 active tenants of nine limits each, with no call in flight, the store took 2,200 to 2,400 bytes of `used_memory`
for each tenant, under half of the rule of thumb, and 0.08 to 0.31 of a CPU
([performance guide](performance.md#5-many-tenants-first-calls-and-the-distance-of-the-database), which also has the calls a
second of three instances).

## 3. Configuration

The keys are in the [configuration reference](configuration.md#keys); the three that decide whether an
installation has a shared store are:

| Key | Meaning |
|---|---|
| `limits.store.kind` | `memory` (the default: this process, as before) or `valkey` (shared). With several instances, **only `valkey` counts as one**; with `memory` each instance counts alone (section 4) |
| `limits.store.valkey.addresses` and `limits.store.valkey.password_file` | Required with `kind: valkey`; `serve` refuses to start without them |
| `shutdown.readiness_delay` | After a signal `/readyz` answers 503 for this long before the listeners stop, so that a load balancer stops sending new requests first (section 8). The reference sets `5s`; the default `0s` changes nothing for one instance |

**Instance and installation settings.** Every key has a scope ([ADR 0077](../adr/0077-an-instance-defined-by-configuration-alone.md)):
`installation` keys must be equal on every instance, `instance` keys may differ. `limits.store.kind`,
`limits.store.valkey.addresses`, `limits.store.valkey.username`, `limits.store.valkey.sentinel.master_name`,
`limits.store.valkey.key_prefix` and the rest of the `limits.*` keys that shape counters are `installation`; the
password file, the TLS files and the timeouts are `instance`. Give every replica one environment block, as the
reference does.

**The settings check.** Instances publish with their heartbeat a fingerprint of their `installation` settings
(a short non-cryptographic hash per key, never a value). At start and whenever the members do not all agree, an instance compares the
others' fingerprints with its own and logs once per set of differences the warning `installation settings differ`
with the **names** of the keys and the number of instances that differ; the gauge
`pandokos.installation.settings_mismatch` is the number of keys. It **warns and does not refuse**: a rolling change
of an installation setting, such as the step 0 of a key rotation, makes instances differ for minutes by design.
Alert on the gauge staying above zero. The check sees only instances that reach the same Valkey with the same
prefix: an instance left on `kind: memory` is invisible to it.

A key under `limits.store.valkey.` set with `kind: memory` is a warning at start, not an error. The warning of
`limits.on_store_failure: allow` names both causes, the ledger and the counter store.

## 4. What limits guarantee with several instances

With `limits.store.kind: valkey` a tenant's limits are the tenant's, **as one instance would** enforce them,
whichever instances take the requests:

| Limit | With replicas and a reachable store |
|---|---|
| Requests per minute | A limit of 60 admits 60 requests in a minute across the instances, in any order; the same sequence against one instance admits the same count |
| Concurrent requests | A limit of 4 holds 4 requests in flight across the installation; when one ends, one more is admitted |
| Tokens per minute | As [ADR 0048](../adr/0048-reserve-and-settle.md): strict on reserved amounts, bounded on actual ones |
| Requests per day or month, quotas | Strict with respect to reservations at every moment: a quota of *Q* requests admits exactly *Q* |
| Tokens and cost per day or month, budgets | Strict on reserved amounts; after reconciliation every period counter equals what the ledger holds, to the last digit of the cost |
| Thresholds and events | One row per rule, period, kind and percentage, whichever instance noticed |
| Tenants | Isolated: every key carries its tenant, and what exhausts one tenant leaves another untouched |

**How instances agree on the ledger.** The worker's reconciliation of period counters (the *fold*) moves the cut,
up to which the ledger and the counter agree, forward. With several instances the cut is the minimum of the safe
points that every live instance publishes with its heartbeat, so a record that an instance has not yet committed is
never passed. A fold adds an interval to a counter only if the counter is still at the cut the interval was computed
from (compare-and-set in the script), so two instances can never count the same interval twice, and a lease per
tenant avoids the duplicate work. The bound of [section 10 of the limits guide](limits.md#10-what-is-strict-bounded-and-best-effort)
is therefore the same as for one instance, and is proven with three instances.

**With `limits.store.kind: memory`** (the default) each instance counts alone, in its own memory: with *N* instances
a limit admits up to *N* times its value, and the period counters of one instance see the others' usage only
through the ledger, the horizon plus the interval late. That is not a supported configuration for several
instances. Run `kind: valkey`.

## 5. When the store fails

`limits.on_store_failure` keeps its two values and its meaning ([limits guide, section 12](limits.md#12-when-counters-cannot-be-verified)).
What is new is a store that can be unreachable, slow or back.

**Timeout and breaker.** Reserve, settle and release wait at most `limits.store.valkey.timeout` (default 100 ms).
A breaker per process keeps the mode from changing per request: it **opens** after 5 consecutive calls that failed
by timeout or connection (not by a refusal or a script status), or when a heartbeat fails; while open no request
waits for Valkey. A probe runs at most once a second. Until a heartbeat has ever succeeded it waits at most
`limits.store.valkey.connect_timeout`; afterwards a probe, which may have to connect again, waits at most
max(1 s, 10 x timeout, `connect_timeout`), while a heartbeat that follows a successful one waits max(1 s, 10 x timeout).
Against a store that accepts but does not answer each probe takes that long, so the probes are slower than one a
second. The breaker **closes** after 3 consecutive successful probes and at
least 2 s open. Each change is one log line (`counter store unreachable`, `counter store reachable` with the length
of the outage) and one increment of `pandokos.limits.store.mode_changes`; `pandokos.limits.store.degraded` is 1
while the breaker is open. `serve` does not exit when Valkey is unreachable at start: it makes one attempt, the
first heartbeat and the reads that follow it under one deadline of `connect_timeout`, then the breaker starts open
and the rules below apply.

**`refuse`** (the default). A request that has limits is refused with `503 unavailable` and `Retry-After`; nothing is
forwarded. A request no rule applies to is served: it never touched the store. The readiness check `counter-store`
fails while the breaker is open, so the load balancer moves traffic to instances that still reach Valkey; when
every instance is cut off, callers with limits get the 503 from the product.

**`allow`.** The instance degrades to its own counters:

- Rate windows and concurrency start empty in the instance. With *N* instances a tenant can be admitted up to *N*
  times its rate and *N* times its concurrency while the outage lasts (**the factor N**).
- A period counter starts from the last value this instance read from Valkey for it (at most 100,000 counters, the
  least recently used dropped), and counts on from there alone.
- A period limit for which this instance has no value (a tenant or a limit it has not served in this generation) is
  **not verified**: the request is admitted without it ([ADR 0051](../adr/0051-period-counters-and-the-ledger.md)
  point 5), with the line `limit counters unavailable`.
- Every admission in this mode has `limit_state: unverified` in its usage record and in the request line, and
  counts in the metric of unverified admissions.
- The instance stays ready: it serves by design, and the gauge and the log tell. Limit **rules** still come from
  PostgreSQL and always refuse when they cannot be read.
- **On recovery nothing is pushed**: the local counters are dropped once their reservations have ended. What the
  instance admitted during the outage is in the ledger and reaches the shared counters when the cut passes it.

**The undercount window.** After an outage under `allow`, the shared period counters do not contain what was
admitted during the outage until the cut passes it. The cut is the safe point, rounded down to the minute, and a
fold runs every `limits.reconcile_interval`, so a request that started during the outage is missing from the shared
counters for at most **the horizon, plus the interval, plus up to one minute for the rounding**: 18 m 30 s with the
defaults (the horizon is `limits.request_body_read_timeout` + `limits.max_request_duration` + 2 minutes, 12 m 30 s;
the interval 5 minutes). In that time a quota or a budget can be exceeded by at most what the instances admitted
during the outage and had not yet folded. Rate windows and slots are right again 61 s, and one reservation
lifetime, after recovery.

**Between reserve and settle** (both behaviours). A settle or release that fails because the store cannot be
reached is not lost: it goes to a queue in the instance (at most 10,000, each kept until its reservation's expiry)
and is sent when the breaker closes; settle is idempotent by reservation ID, so sending late or twice is safe.
Without it a blip of a second would leave every slot in flight taken for the whole reservation lifetime. An entry
dropped is counted (`pandokos.limits.store.deferred`) and, once per recovery, logged (`limit settles dropped`).

**What to expect after the store comes back.** The client keeps one connection to the store. After an outage or a
restart of Valkey the breaker closes only when a call on that connection has succeeded, so the instance enforces at
once: no request is spent finding out that a connection went stale.

**What to alert on.**

| Signal | Meaning |
|---|---|
| `pandokos.limits.store.degraded` at 1 | An instance cannot reach the store; with `allow` its admissions are `unverified` |
| `pandokos.limits.store.mode_changes` growing | The store flaps |
| `pandokos.limits.store.calls` with `result` other than `ok` | The store is slow or failing |
| `pandokos.limits.store.generation_changes` | The store lost its data (section 6) |
| `pandokos.limits.store.clock_skew` | A clock differs from the store's (section 7) |
| `pandokos.limits.reservations_expired` growing with no instance crashed | Reservations are expiring unsettled |
| `pandokos.installation.settings_mismatch` above 0 | Instances disagree on an `installation` setting |
| `pandokos.limits.cut_lag` growing | The reconciler is held back, by a crashed instance or a stuck writer |

The rows of each failure, with the test that holds each, are in [section 1a of the failure reference](../reference/failure-behaviour.md#1a-the-counter-store).

## 6. When the store loses its data

Correctness must not depend on what Valkey kept. A **generation** (a random token with a lifetime of 15 s that every
instance renews every 5 s) tells the instances: it disappears, and a new one appears, when the server restarted
empty, when it restarted from a snapshot older than 15 s, when a replica promoted by a failover had fallen more than
15 s behind, and when nothing renewed it for 15 s. A restart from a file less than 15 s old, or a failover that lost
less, keeps the generation. A change is the warning `counter store restarted` and one increment of
`pandokos.limits.store.generation_changes` per instance.

| Kind | After a loss | Bound |
|---|---|---|
| Rate windows | Start empty | A tenant can be admitted up to twice its rate in the minute of the loss |
| Concurrency | Starts empty; requests in flight are not counted | Up to twice the limit until those requests end |
| Period counters | Reloaded from the ledger at the tenant's next request | Requests in flight at the loss are missing until the cut passes them: at most the horizon plus the interval plus the minute of rounding (18 m 30 s with the defaults), then exact |
| Reservations in flight | Their settle answers "not outstanding"; the slot and the record of a finished request are freed at that settle (deferred settles free them at recovery), windows and period counters are left alone | No double count: the ledger adds them at the fold |

Eviction, or a single key lost, is covered by the same rules: a missing period counter whose period began before the
cut is loaded; one that began after is born empty and receives the ledger's figures at the next folds; a missing
window or slot set starts empty.

**After a restore of PostgreSQL** the counters in Valkey describe a ledger that no longer exists. Delete the
generation before the instances start ([backup guide, step 4.4a](backup-and-restore.md#step-4-4a)): every instance
then reloads from the restored ledger at its first request. The counter store is not backed up.

## 7. Clocks

- **Windows, slots and expiries use Valkey's clock**: three instances with three clocks share one window, and time
  never goes back in a window.
- **The minute and the period of a request use the instance's clock**: the request's start is what the usage record
  carries, and the counter must agree with the ledger. This is the one place where the instances' clocks matter; the
  two minutes of margin in the horizon are the tolerance.
- **Skew is measured**: every heartbeat estimates the instance's clock minus the store's, and
  `pandokos.limits.store.clock_skew` shows the estimate; its error is at most half the heartbeat's round trip (the
  store reads its time somewhere within the call). Above 2 s the warning `clock differs from the counter store` (at
  most once a minute). At 60 s or more, half the margin, the readiness check `counter-store` fails whatever
  `limits.on_store_failure` says, so that the load balancer stops using an instance that would put requests in the
  wrong minute. Each decision changes only when the whole interval, the estimate plus or minus half the round trip,
  is on one side of its threshold; a heartbeat whose interval straddles it keeps the previous decision (on first
  contact: no warning, ready). So a slow store still takes out an instance minutes off, and brings it back once its
  clock is fixed. Run NTP on every instance and on the store.

## 8. Restarting, stopping, a crashed instance

- **Stop.** On a termination signal `/readyz` answers 503 and, for `shutdown.readiness_delay`, the listener keeps
  accepting, so that a load balancer that has not yet seen the failed check does not send a new connection to a
  closed port; then the listener closes and the drain starts (`shutdown.drain_timeout`, 30 s), the ledger is flushed
  and the instance leaves the member registry (`leave`) holding nothing back. Set the delay above the load balancer's
  time to notice (two checks of 2 s: the reference sets `5s`). The stop grace of a container is the sum: 50 s in the
  reference.
- **Restart one instance at a time.** Instances of one minor may run together (section 9), so a restart or a patch
  upgrade instance by instance is supported; nothing is dropped but what a load balancer retries by its own rule
  (requests whose connection could not be opened).
- **A crashed instance.** Its reservations are never settled. A slot of concurrency expires on its own. For windows
  and period counters a **sweeper**, run by whichever instance holds a lease, gives the estimates back every few
  seconds, logging `limit reservations expired` with a count; late sweeping only keeps an estimate counted for
  longer, the safe direction. Alert on that line growing with no instance crashed. The crashed instance holds the
  cut back for at most one horizon after its last heartbeat (`pandokos.limits.cut_lag` shows it and can reach
  twice the horizon), then is forgotten; the records still in its memory died with it.
- **An instance cut off but serving** (`allow`) is forgotten after the same time, while its records keep arriving in
  the ledger. They are folded correctly as long as each is committed before the cut passes its start, which the
  horizon guarantees for a writer that is not stuck; a record committed later is added by the hourly rebase.

## 9. Moving from one instance to several

Instances of **one minor** may run together, whatever their patches: a patch release has no migration and does not
change the counter layout or a script's contract. A **minor upgrade stays stop, migrate, start**
([upgrade guide, section 5](upgrade.md#versions-that-may-run-together)).

To move an existing installation with one instance to several:

1. Take a backup ([backup guide](backup-and-restore.md)); stop the instance; run `pandokos migrate`.
2. Provide the counter store: a Valkey with the settings of section 2, an ACL user and a password file.
3. Set, identically on every instance, `limits.store.kind: valkey`, `limits.store.valkey.addresses`, the username
   and `limits.store.valkey.password_file` (and the TLS file), and on each `shutdown.readiness_delay` above the
   load balancer's time to notice.
4. Start the instances, put the load balancer in front ([load balancer guide](load-balancer.md)).

The counters reload from the ledger at each tenant's first request; nothing is carried over from memory. Rate
windows and concurrency start empty, as after any restart.

## 10. What is not supported

- **Valkey Cluster.** A single primary, or a primary behind Sentinel.
- **Instances of different minors at once**, unless the newer schema declares that the older binary may run on it
  ([upgrade guide](upgrade.md#versions-that-may-run-together)): from v0.4 on a release says whether its upgrade
  rolls, and the migrator refuses a rolling upgrade that cannot (`migrate --rolling-only`, exit 3).
- **`kind: memory` with several instances** counts per instance (section 4).
- **A gateway without a worker, with `limits.store.kind: memory`**: a gateway that does not run the worker role needs
  the shared store (`a gateway without the worker role needs the shared counter store`).
- **A load balancer that buffers, pins clients to an instance or resends a request that reached a replica**
  ([load balancer guide](load-balancer.md)).
- **Pushing what a degraded instance counted back into Valkey**: never; it is in the ledger.
- **A Valkey deployment guide** (replication, Sentinel operation): Valkey's documentation.

## 11. Roles

`serve --role LIST` (a comma-separated list of `gateway`, `admin` and `worker`; the flag may be repeated; without it
the process has all three, and behaves as in the sections above) gives a process one role or several
([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)).
There is no key for it: a role is the shape of a process, given where the process is started, and **one
configuration serves every process** of an installation. A process opens only what its roles need: the database pool
and password of each of its roles, the listeners of its roles, and the secret files of its roles (the table in the
[configuration reference](configuration.md#purposes)); the keys of the other roles are still range-checked, so a mistake
shows in every process.

| | gateway | admin | worker |
|---|---|---|---|
| Listener | inference | administration | none (the health listener only) |
| Counter store | reserve, settle, heartbeat, load requests | not connected | heartbeat, loads, fold, rebase, sweep |
| Reads the ledger | never | for the administration API (limit usage, capability check, reports), with its own grant | for the counters, and its jobs |

**Who loads, folds and sweeps.** Only a process with the worker role reads the ledger for period counters. A
gateway that has the worker role (a process with every role) loads them itself, as before. A gateway without it
puts a request on a list in the counter store (`P:lq` under the installation's prefix; `P:lo` for the counters of an
organization, which a v0.4 worker does not read) and asks again every few
milliseconds until a worker has loaded the counters or **5 s** have passed; the request names a tenant, counter
identifiers and period ends, no amount and no secret. A worker takes requests with a blocking pop, serves at most
four at a time, and installs what the ledger says; a request served twice is harmless. The fold, the rebase and the
sweep of expired reservations run in every worker, for **every owner of the indexes the store keeps** (`P:pt` for
tenants, `P:po` for organizations; not only the owners that worker served), under the lease of each tenant, so several workers share the work. With one process
holding every role the index and the lease are the same code, and the other replicas find the lease taken. The
ACL of the store's user gains four commands for this (`rpush`, `lpop`, `blpop`, `llen`: [section 2](#2-the-counter-store)).

**When there is no worker.** Limits whose counters are in the store are enforced as before: reserve and settle need
no worker. A request that needs a load fails at once once the last heartbeat has reported no live worker (a member
with the worker role that beat in the last 15 s), and up to 20 s after the last worker's last heartbeat it waits the 5
s and fails: with `refuse`, `503 unavailable`; with `allow`, it is admitted `unverified` without the period limits that
could not be loaded (rate and concurrency are enforced either way). Folds and rebases stop, so counters are not
corrected against the ledger until a worker returns, and expired reservations of a crashed gateway are not returned
(counters too high, the safe direction). Running gateways stay ready. The gauge `pandokos_limits_workers` is 0, and the
log line `no worker is running` is written once. Rows and tests: [failure reference](../reference/failure-behaviour.md#5b-separate-roles).

**Start.** A gateway without the worker role, under `limits.on_store_failure: refuse`, is not ready until it has seen a
worker once (the check `counter-loader`, logged as `waiting for a worker` every 30 s); after that a worker's outage
does not take the gateway out of readiness, because it would empty the inference Service for tenants it does not
concern. With `allow` the gateway is ready at once.

**The settings check** sees gateways and workers, the processes that connect to the counter store. An administration
process does not connect to it, so it is not a member and does not appear in the check or in the registry. The check
compares only the keys both members publish, so a rolling upgrade between two minors raises no warning for a setting
one side does not know.

**Sizes.** Run at least one worker. Two or more share the folds; they are not needed for capacity of the loads, which are
bounded to four at a time per worker.
