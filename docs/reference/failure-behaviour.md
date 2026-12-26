# Behaviour on failure

What Pandokos does when each thing it depends on fails (OPS-11): what the caller gets, what is kept or
lost, which log line and instrument show it, how it recovers, and **the test that holds it**. The rule is the
one of the [architecture overview](../architecture/overview.md#9-failure-behaviour): **when Pandokos cannot
verify that a request is allowed, or cannot open the credential, it does not forward it.** Failing closed is
the default; the exceptions are named and configured (`limits.on_store_failure`).

Section 1a is the counter store, section 6a is the inventory of the worker's jobs with several instances and section 5b is what happens when a role is not running ([replicas guide](../operations/replicas.md#11-roles)). A repository test keeps this page true: every dependency and every job of the worker has a row, and
every test, log line, instrument and configuration key a row cites exists.

`make test-failures` runs the suite of `test/failures`: each dependency is refused, cut, silent or slow behind a proxy,
against the built binary, with calls under way. The [performance guide](../operations/performance.md) has what a call costs
when nothing fails, and the restore is drilled ([record](../operations/restore-drill-2026-12c.md)). Log lines are in
the [log reference](logs.md), instruments in the [metrics reference](metrics.md).

## 1. PostgreSQL

Through the pooler for every statement; one direct connection for change notifications
(`database.direct_address`, [database guide](../operations/database.md)).

A database that refuses or cuts its connections is noticed at once. One that accepts and never answers is noticed by a
bound: the reads that decide whether a call is admitted have 5 s in all, those that open its credential 5 s more, and a
data key that has to be loaded a further 5 s, for the administration API too. The bounds are fixed, not settings.

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| PostgreSQL: inference | Calls continue from the caches (principal, credential, data key, catalogue, rules) until they expire, then `503 unavailable` with `Retry-After: 5` (`503 protection_unavailable` for a protected account whose policy cannot be read): at once when the database refuses or cuts. When it is silent, a call that begins meanwhile is refused within 6 s and one that was under way within 12 s; a protected call that has reached the vault of values keeps its 20 s. Nothing is forwarded that could not be verified | Usage records wait in the bounded buffer of the ledger; when it is full new authenticated requests are refused 503 and are the only ones without a record | `ledger write failing`, `readiness check failed` | `pandokos.ledger.admission_refused`, `pandokos.ledger.buffer.usage` | When the database answers: the buffer drains, every admitted request has its row, `/readyz` is 200 again (`ledger write recovered`) | `TestLedgerDatabaseDown`, `TestDatabaseDown`, `TestDatabaseRefused`, `TestDatabaseCut`, `TestDatabaseSilent` |
| PostgreSQL: slow | A call whose reads are cached does not wait for the database. A caller of whom nothing is cached is served later, or gets `503 unavailable` with `Retry-After: 5` when its reads take over 5 s, and is served at a later try, because what the shared loads read is kept: at the fourth at the latest with 200 ms added to every packet. A call that also waits for its data key can take up to 15 s | Nothing | `request`, with the error code | `pandokos.ledger.buffer.usage` | When the database is quick again | `TestDatabaseSlow` |
| PostgreSQL: more first calls than it serves | A call whose reads are cached is served as before. Of the calls that must read, as many as the database serves are answered, each after a wait for its turn of up to about 2.5 s. The others get `503 unavailable` with `Retry-After: 5` at once (in under 100 ms), before they read anything, and are served at a later try. A call that waited for its turn can still be refused later for another reason, such as a counter store that does not answer (section 1a) ([ADR 0110](../adr/0110-a-turn-for-the-calls-that-read-what-is-not-cached.md)) | Nothing | `request`, with the error code | `pandokos.gateway.first_reads.refused` | When fewer such calls arrive | `TestGateRefusesAtOnceACallThatWouldNotMakeIt`, `TestACallReadsInItsTurn`, `TestACallHoldsNoPlaceWhileItWaitsForOthers`; the experiment `three-instances` of the load harness |
| PostgreSQL: brokered calls | `503 unavailable` with `Retry-After: 5`, also when the connection is cached: every call writes its record before the credential is used, and nothing is sent without it | Nothing is sent to the external API; a call already forwarded goes on | `brokered call` | `pandokos.broker.errors` | When the database answers; the caller retries | `TestRecordBeforeForward`, `TestBrokeredCallFails` |
| PostgreSQL: administration | `503 unavailable` for any operation that cannot read or write; a write that did not commit changed nothing. With a silent database an operation has no common bound of time: some are long by design, so the client sets its own | Nothing is half done: every change and its audit row are one transaction | `readiness check failed` | none | When the database answers; the caller retries | `TestReady`, `TestDatabaseRefusedAdministration` |
| PostgreSQL: notification connection | None: it carries invalidations only | The caches are not emptied on a loss: their lifetimes bound the staleness (`cache.principal_ttl`, `cache.credential_ttl`, `cache.data_key_ttl`). The cached keys of an organization (`organization:<id>`) are forgotten by the gateway, the worker and its event relay when notified; a process that runs neither role relies on `cache.data_key_ttl` and on the row of the key, which is read before a cached key is used and is retired when the organization is erased | `cache listener disconnected`, `cache invalidation unavailable` | none | The connection is retried; `cache listener connected` | `TestRevocationBoundWithoutNotifications` |
| PostgreSQL: schema not at the binary's version | `serve` does not start | Nothing | `startup failed` | none | `pandokos migrate`, then start | `TestServeRefusesUnmigratedDatabase` |
| PostgreSQL: limit counters and rules | A counter that cannot be loaded from the ledger: `503 unavailable` by default, or the request is admitted without the limits that could not be verified (`limits.on_store_failure: allow`); a loaded counter keeps counting | Nothing is recorded as spent that was not | `limit rules unavailable`, `limit counters unavailable` | `pandokos.limits.rule_loads` | When the ledger can be read again | `TestStoreFailure`, `TestLimiterFailures` |

## 1a. The counter store

With `limits.store.kind: valkey` the counters of limits are in a store that every instance reaches
([replicas guide](../operations/replicas.md)). PostgreSQL stays the truth; the store can be unreachable, slow, back, or
empty. The loop that keeps an instance's view of the store (`shared.Run`: the heartbeat, the probe at most once a second
while the breaker is open (before the first success each bounded by `connect_timeout`, afterwards by
max(1 s, 10 x timeout, `connect_timeout`)), the sweep of expired reservations and the deferred settles) runs in every instance;
with `limits.on_store_failure: allow` `fallback.Run` wraps it and adds the sweep of the instance's own counters.
Reserve, settle and release wait at most `limits.store.valkey.timeout` (100 ms); a breaker per process opens after
five consecutive failures by timeout or connection, or a failed heartbeat, and closes after three successful probes
and at least two seconds; while it is open no request waits for the store. The readiness check `counter-store`
fails while it is open under `refuse`, and in both behaviours at a clock skew of 60 s or more. With
`limits.store.kind: memory` none of the lines and instruments below exists.

| Situation | `refuse` (the default) | `allow` | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Unreachable before reserve | `503 unavailable` with `Retry-After` for a request that has limits, at once once the breaker is open; a request no rule applies to is served; the instance is not ready | Per-instance counters seeded with the last value read from the store; a period limit with no value is not verified; every admission is `unverified`; the instance stays ready | `counter store unreachable`, `counter store heartbeat failed`, `limit counters unavailable` | `pandokos.limits.store.degraded`, `pandokos.limits.store.mode_changes`, `pandokos.limits.store.calls` | Three successful probes: `counter store reachable`. Nothing counted locally is pushed to the store | `TestStoreDownBeforeReserve`, `TestStoreOutageAcrossReplicas` |
| Unreachable between reserve and settle | The settle or release goes to a queue of at most 10,000 entries, kept until the reservation's expiry, and is sent at recovery; settle is idempotent by reservation ID | The same | `counter store reachable` (with `deferred`), `limit settles dropped`, `limit settle failed` | `pandokos.limits.store.deferred` | The slot is free at recovery, not at its expiry; an entry that expired is dropped and counted, and the reservation expires by itself | `TestStoreDownBeforeSettle`, `TestDeferredSettles` |
| Slow or silent | The call ends at the timeout; a reserve whose answer was lost queues a release of its ID; then as unreachable | The same, then degraded | `counter store unreachable` | `pandokos.limits.store.calls` (result `timeout`), `pandokos.limits.store.duration` | As unreachable | `TestStoreSlow`, `TestBreaker`, `TestCounterStoreSilentAndSlow` |
| Restarted empty, or the generation lost | Period counters reload from the ledger at the tenant's next request; rate windows and slots start empty: up to twice the rate in the minute of the loss, up to twice the concurrency until the requests in flight end | The same | `counter store restarted` | `pandokos.limits.store.generation_changes` | The next request of each tenant; windows are right again after 61 s, slots after one reservation lifetime | `TestStoreRestartedEmpty`, `TestSharedGeneration` |
| Back after an outage | Enforces at once: the breaker closes only after a call on the one connection the client uses has succeeded, so no request fails on a connection the outage left stale | Shared again, no double count, every request verified. The shared period counters miss what was admitted during the outage for at most the horizon plus the interval plus up to one minute (the cut is a whole minute): 18 m 30 s with the defaults | `counter store reachable` | `pandokos.limits.store.mode_changes`, `pandokos.limits.cut_lag` | After that bound every counter equals the ledger | `TestStoreRecoveryNoDoubleCount` |
| Flapping | At most one change of mode per two seconds | The same | `counter store unreachable`, `counter store reachable` | `pandokos.limits.store.mode_changes` | When it stays up | `TestStoreFlapping` |
| Sentinel failover | As unreachable for the time of the failover, then as restarted, or nothing lost | The same | `counter store unreachable`, `counter store restarted` | `pandokos.limits.store.degraded`, `pandokos.limits.store.generation_changes` | The client finds the new primary | `TestSentinelFailover`, `TestSentinelFailoverWithLoss` |
| An instance dies with reservations | Its slots expire on their own; a sweeper under a lease gives the estimates of windows and period counters back; the cut is held back for at most one horizon after its last heartbeat, then it is forgotten | The same | `limit reservations expired` | `pandokos.limits.reservations_expired`, `pandokos.limits.cut_lag` | The sweep, within seconds; the cut after one horizon | `TestSharedExpiry`, `TestSharedCutHeldByMember`, `TestReplicaCrash` |
| Instances disagree on an installation setting | Nothing: the warning does not refuse | The same | `installation settings differ` | `pandokos.installation.settings_mismatch` | The settings are made equal | `TestInstallationSettingsCheck` |
| Clock of an instance far from the store's | Warns above 2 s; at 60 s the instance is not ready | The same | `clock differs from the counter store` | `pandokos.limits.store.clock_skew` | The clock is set | `TestSharedServerClock` |

The gauges `pandokos.limits.reservations` and `pandokos.limits.counters` report, with the shared store, what this
instance holds locally (the deferred queue and the counters of the degraded mode), not what the store holds.
`pandokos.limits.reservations_expired` must stay at zero only with `kind: memory`: with the shared store an expiry is
the normal result of a crash, and the line `limit reservations expired` is the one to alert on when it grows with no
crash. A change of mode at start-up is the same: `serve` does not exit when the store is unreachable, the breaker
starts open.

## 2. The key file and its versions

This section covers the provider `local`: the key-encryption key is a file read at start ([vault
guide](../operations/vault.md)) and the provider has no other state. The provider `transit`, a key service,
is section 2a.

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Key file: start | `serve` does not start when a version the database still needs (`active` or `retiring`) is missing from the configuration, or when the configured version was replaced; the message names the versions | Nothing | `startup failed` | none | Put the key of the active version in `vault.kek.local.key_file` and the others in `vault.kek.local.unwrap_key_files` | `TestActivateAtStart`, `TestCheck` |
| Key file: opening a credential | A call whose credential cannot be opened is not forwarded: `503 unavailable`; calls with a cached credential or data key continue until `cache.credential_ttl` and `cache.data_key_ttl` | Nothing; the credential is untouched | `credential cannot be opened` | none | Restore the key version; the next call opens it | `TestOpenerDB`, `TestOpenerCache` |
| Key file: sealing a credential | A write of a secret fails with `503 unavailable`; an instance whose key was replaced cannot create a data key (`cause: kek_replaced`) but still opens | Nothing is stored | `credential cannot be sealed` | none | Restart with the key of the active version | `TestFailSealLog`, `TestNoDataKeyForAClosedTenant` |
| Key file: lost | Every credential sealed under the lost version is unreadable, those of connections and the client secrets of applications included; after the script calls through them answer `409 no_credential` | Everything but the credentials | `credential cannot be opened` | `pandokos.vault.kek.versions` | `recover-lost-kek.sql`, a new key, organizations set their applications and tenants enter credentials again ([vault guide](../operations/vault.md#5-what-its-loss-means)) | `TestLostKeyRecovery`, `TestBrokerLostKeyRecovery` |
| Key file: backup older than a rotation | A backup restored with only the current key refuses to start and opens no credential | The backup's credentials, once the old key is destroyed | `startup failed` | none | The old key as an unwrap key, or the recovery script ([backup guide](../operations/backup-and-restore.md)) | `TestBackupBeforeDeletionYieldsNothing` |

## 2a. The key service

With `vault.kek.provider: transit` the key-encryption key is in OpenBao or HashiCorp Vault and every unwrap
that is not cached is a request to it ([guide](../operations/external-key.md)). One attempt is made per call,
with a deadline of `vault.kek.transit.request_timeout` (2 s) and at most `vault.kek.transit.max_concurrent_requests`
requests in flight; after five consecutive unavailable answers every call is refused at once for 5 s, then one
request is let through. The key service is not part of readiness once `serve` has started
(`/readyz` does not depend on it); it shows as `pandokos.vault.provider.up`. The first column says what
happens to which part while the service is away or refuses.

| Situation | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Key service: inference, credential or data key cached | Nothing: calls continue until `cache.credential_ttl` and `cache.data_key_ttl` end; a cached key is never used past its lifetime | Nothing | none | `pandokos.vault.provider.requests` | The service answers again, or the caches run out | `TestTransitOutage` |
| Key service: inference, nothing cached | `503 unavailable` with `Retry-After: 5`, after at most `vault.kek.transit.request_timeout` (at once while the refusal is in force); nothing is forwarded | Nothing; the credential is untouched | `credential cannot be opened` (cause `kek_provider_unavailable`), `key provider unavailable` | `pandokos.vault.provider.up`, `pandokos.vault.provider.requests` | The first request let through after the refusal that succeeds: `key provider recovered` | `TestTransitOutage`, `TestOpenerWithTransit`, `TestKeyServiceSilent`, `TestKeyServiceSealed` |
| Key service: brokered calls | Calls continue while the connection (`cache.credential_ttl`) or the data key (`cache.data_key_ttl`) is cached; otherwise `503 unavailable` with `Retry-After: 5`, and nothing is sent | Nothing; the credential is untouched | `credential cannot be opened`, `brokered call` | `pandokos.broker.errors` | The next call after the service answers | `TestKeyServiceAway` |
| Key service: writing a credential or a signing secret | `503 unavailable`; creating a tenant's first secret needs the service too | Nothing is stored | `credential cannot be sealed`, `key provider unavailable` | `pandokos.vault.provider.requests` | The next write after the service answers | `TestTransitOutage` |
| Key service: every other administration operation | Unaffected: most of the administration API needs no key | Nothing | none | none | Not needed | `TestTransitOutage` |
| Key service: event relay | Nothing: a round whose secret cannot be opened fails without consuming an attempt, and events wait in order; the relay opens signing secrets through a cache of unwrapped keys | Nothing | `event relay failing`, `key provider unavailable` | `pandokos.events.relay.passes` | The next pass; `event relay recovered` | `TestRelayUnwrapCache` |
| Key service: re-wrap | Nothing: every credential keeps opening and the old version stays `retiring` | No data key is half done; the next pass continues | `key rewrap failing` (cause `kek_provider_unavailable`) | `pandokos.vault.rewraps`, `pandokos.vault.kek.versions` | The next pass; `key rotation complete` when none is left | `TestRewrapAcrossProviders` |
| Key service: rotated, and another instance restarted | Nothing for calls: an instance not restarted opens the data keys the restarted one re-wraps under the new version, after one new description of the key (at most once a second); it creates no data key: a tenant's first secret gets `503 unavailable` | Nothing | `credential cannot be sealed` (cause `kek_replaced`) | `pandokos.vault.provider.requests` | Restart the instance; the worker retires the old version (`key rotation complete`) | `TestTransitRotation`, `TestTransitVersionAfterAnotherRestart` |
| Key service: a restart during the outage | `serve` waits and listens on no port, `/healthz` and `/readyz` included, until the service answers; it does not exit unless `vault.kek.transit.start_timeout` is set and has passed | Nothing | `key provider unavailable` (phase `start`, every 30 s at most), `key provider recovered`, `startup failed` when the timeout passes | `pandokos.vault.provider.requests` | The service answers: the start continues by itself and then logs `vault ready` | `TestTransitOutage` |
| Key service: the token expires and cannot be renewed | The requests that follow are refused by the service (class `denied`) and the callers without a cached key get `503 unavailable`; a refused first login stops the start | Nothing | `key provider token expiring`, `key provider authentication failing` | `pandokos.vault.provider.token.ttl`, `pandokos.vault.provider.requests` | New credentials in the files: a token file is read again at the next renewal point or after a refusal, an AppRole logs in again | `TestTransitTokenLifetime` |
| Key service: a version no longer decryptable | `serve` does not start and names the version; while running, the tenants under it get `503 unavailable` | Trimmed: those data keys are lost and the tenants enter their credentials again; raised out of reach: nothing, until it is lowered | `startup failed`, `credential cannot be opened` | `pandokos.vault.kek.versions` | Lower `min_decryption_version` in the service before the version is trimmed; after a trim the lost-key procedure ([vault guide](../operations/vault.md#5-what-its-loss-means)) | `TestTransitStartRefusals` |
| Key service: the key was created exportable | `serve` does not start, ends with 1 within seconds and listens on no port; `pandokos kek check` ends with 1 and names the cause | Nothing | `startup failed` | none | Create a key that is not exportable and move to it ([guide](../operations/external-key.md#3-creating-the-key-the-policy-and-the-credentials)), or set `vault.kek.transit.allow_exportable_key` to accept the key; the cause is not retried, because only a person can repair it | `TestTransitExportableRefused` |

## 3. The identity provider

Token keys of a registered issuer, and the sign-in of people through OpenID Connect.

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Identity provider: token keys | Tokens verify while the keys are cached, up to `tokens.jwks.max_stale` after the last fetch; a new process without keys answers `503 unavailable`, never `401`, and forwards nothing. Virtual keys are unaffected | Nothing | `issuer keys not fetched`, `issuer metadata not fetched` | `pandokos.jwks.fetches`, `pandokos.jwks.staleness` | The next successful fetch, within the refetch interval (`issuer keys fetched`) | `TestTokenIssuerOutage`, `TestOutage`, `TestIdentityProviderSilent` |
| Identity provider: sign-in | Sign-in through the provider is unavailable; open sessions, local accounts and keys are unaffected | The sign-in transaction (minutes) | `sign-in through the identity provider unavailable`, `token endpoint not reached` | `pandokos.signin.attempts` | When the provider answers; people sign in again | `TestOidcExit` |

## 4. The OTLP collector

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Collector: traces and metrics | Nothing: no request waits for the collector | Spans are dropped when the export queue is full; metrics are exported at the next interval | `trace export failing`, `metric export failing` | `pandokos.telemetry.export_failures`, `pandokos.telemetry.spans` | When the collector answers; the series resume | `TestCollectorNeverBlocks`, `TestCollectorAwayNeverBlocks`, `TestCollectorSlow` |

## 5. The provider and the price dataset

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Provider | The provider's own error, unchanged; an unreachable provider, a refusal by the egress guard or a redirect is `502 upstream_unreachable`. One that is silent before the headers of its answer is `504 upstream_timeout` at `limits.max_request_duration` (10 minutes by default). A stream that is cut gives the bytes that came and then a broken end, which a client library reports as an error | The usage record of the request, with its outcome; for a cut stream `upstream_error`, with the usage estimated from what came. Nothing stays reserved | `request`, `egress blocked` | `pandokos.provider.rate_limited`, `pandokos.egress.blocked` | The next request | `TestProviderOutage`, `TestProviderFails` |
| External API of a brokered call: refused | `502 upstream_unreachable` | One record of the call; the credential is in no answer and in no log | `brokered call` | `pandokos.broker.errors` | The next call | `TestBrokeredCallFails` |
| External API of a brokered call: silent or slow | `504 upstream_timeout` at `credential-broker.call.timeout`. Meanwhile the calls hold the share of their tenant (`credential-broker.call.max_concurrent_per_tenant`): a further call of that tenant is `503 unavailable` with `Retry-After: 1`, other tenants are served | One record for each call; the share is free again when the calls end | `brokered call` | `pandokos.broker.errors`, `pandokos.broker.calls.active` | The next call after the API answers | `TestBrokeredCallFails` |
| External API of a brokered call: cut in the middle of a body | The bytes that came, then a broken end | One record of the call | `brokered call` | `pandokos.broker.call.duration` | The next call | `TestBrokeredCallFails` |
| Token endpoint of a connection or of an application | A stored token that is still valid keeps serving; with none, `502 renewal_failed` with `Retry-After`, or `409 consent_required` after `invalid_grant`; no instance asks again for 5 s, doubled to at most 5 minutes | The stored refresh token, but after `invalid_grant`, which deletes it; a failed consent changes nothing | `token request`, `egress blocked` | `pandokos.broker.token.duration` | The next call after the backoff; a person consents again after `invalid_grant` | `TestGrantRevokedAtProvider` |
| Revocation endpoint of an application | The revocation in Pandokos has already succeeded; the caller sees nothing | The queued token, for three attempts and at most fifteen minutes; then it is destroyed | `token request`, `connection hygiene` | `pandokos.broker.token.duration` | Not needed: after the last attempt the provider is not told | `TestRevocationAttempts` |
| Price dataset source | Nothing: the process stays ready and the prices in force are kept; credential validation is separate | The dataset that was not imported | `price import failed` | none | The next refresh (`pricing.refresh.interval`); `pandokos import-prices` by hand | `TestPriceRefresh` |

## 5a. The destination of events

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Event destination | Nothing: no request waits for a destination, and a failing or slow one delays no other destination while a slot of `events.relay.workers` is free. A slow one holds its own slot only, for at most 10 seconds of starts and one `events.delivery.timeout` in a round; with as many slow ones as slots, the others wait for a slot that long, and the one claimed longest ago goes first | Events wait in the log while the receiver is down or silent (nothing is lost within `events.retention`) and are sent from the oldest, up to four at a time: an event can arrive before the three that precede it, so a receiver that needs the order uses the sequence number; an event that failed `events.delivery.max_attempts` times is parked as a dead letter and the next one is tried; beyond the retention an undelivered event is removed and counted | `event deliveries failing` | `pandokos.events.deliveries`, `pandokos.events.dead_letters`, `pandokos.events.expired`, `pandokos.events.lag`, `pandokos.events.destinations` | The receiver answers again: the queue flows at its cursor; dead letters are replayed (`replayEventDeadLetters`), a destination is rewound | `TestEventsReceiverDown`, `TestRelayCrashMidDelivery`, `TestEventReceiverSilent`, `TestRelaySlowReceiverHoldsItsSlotOnly`, `TestRelaySlowReceiversInEverySlot` |

## 5b. Separate roles

With `serve --role` ([replicas guide](../operations/replicas.md#11-roles), [ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md))
each role is a process of its own and can be missing while the others run. A process with every role does not have
these rows: its worker is its own. The rows say what the **other** roles do, in the order of the roles.

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Gateway not running | The inference API is gone; the administration API and the worker are unaffected | Nothing is lost that was acknowledged; a request in flight at a crash is not recorded (section 6, ledger writer) | none from the missing process | `pandokos.limits.workers` is unaffected | A new process; a gateway needs a worker only at start (below) | `TestSplitStop`, `TestSplitProcessesServe` |
| Administration not running | The administration API and the console are gone; the inference API serves with the caches it holds and the keys it already accepted (a key revoked meanwhile is refused from the next notification, which the gateway hears from the database) | Sessions are not purged; the bootstrap-key warning is not logged; no key version is activated | none from the missing process | none | A new process: the purge catches up, an activation happens at its start | `TestJobsRunInTheirProcess`, `TestAdminOwnKeyCache` |
| Worker not running: counters in the store | Exactly as before, the ceilings of the organization and of the platform included: reserve and settle need no worker | Nothing | none | `pandokos.limits.workers` at 0 | A worker joins | `TestNoWorkerRunning`, `TestNoWorkerWithOrganizationCeilings` |
| Worker not running: a request that needs a load | `refuse`: 503 `unavailable` at once (in under 200 ms) once the last heartbeat has reported no live worker, after up to 5 s while one still seems to run; `allow`: admitted `unverified` without the period limits that could not be loaded, rate and concurrency enforced | Nothing: the request is not forwarded under `refuse`; under `allow` it is in the ledger | `no worker is running` (once), `limit counters unavailable` (the class of the failure is no_worker or load_timeout) | `pandokos.limits.workers`, `pandokos.limits.load.duration` | A worker joins: `worker seen`; the next request loads | `TestNoWorkerRunning`, `TestRemoteEnsureNoWorker`, `TestRemoteEnsureTimeout`, `TestLimitsWithoutWorker` |
| Worker not running: folds, rebases, sweeps | Nothing | Counters keep counting reservations and settles and are not corrected against the ledger; expired reservations of a crashed gateway are not returned (counters too high, the safe direction); every active counter keeps one more live minute per minute | none | none | The first worker that runs folds every tenant of the index | `TestNoWorkerRunning`, `TestPeriodTenantIndex` |
| Worker not running: its other jobs | Nothing: rollups, retention, deletions, re-wraps, event deliveries and the price refresh wait | Events stay in the log and are delivered when a worker returns | as in section 6 | as in section 6 | A worker returns | `TestJobsRunInTheirProcess` |
| No worker at the start of a gateway under `refuse` | The gateway is not ready: `/readyz` answers 503 with the check `counter-loader` and the process logs `waiting for a worker` every 30 s; with `allow` it is ready at once. Once a worker has been seen the gate never closes again | Nothing | `waiting for a worker` | none | A worker joins | `TestGatewayWaitsForWorker` |
| Another tenant in the database of a pinned cell | At start the process exits with code 1 before it listens; while it runs `/readyz` answers 503 with the check `cell`, and a request or a job step for the other tenant is refused by the pin (`401` at the gateway, `404` for its routes in administration, a failed step in a job) | Nothing of the other tenant is read or written | `pinned cell holds other tenants`, `tenant refused by the cell pin` | `pandokos.cell.other_tenants`, `pandokos.cell.refusals` | The other tenant is removed from the database (the count is zero at the next run of `cell-pin-check`, within 60 seconds) | `TestPinCheckWhileRunning`, `TestWorkerSkipsForeignTenant` |
| Worker running, counter store unreachable | The rows of section 1a apply; a worker waits (it has no fallback) and loads nothing until the store answers | Nothing | as in section 1a | as in section 1a | The store answers | `TestFallbackAllow` |
| Load queue full | `refuse`: 503 `unavailable`; `allow`: unverified (the request is not pushed) | Nothing | `limit counters unavailable` (the class of the failure is load_queue_full) | `pandokos.limits.load.duration` (`queue_full`) | The workers drain the queue | `TestLoadQueue` |
| A schema ahead of the binary | Nothing: a process whose binary the migrations allow stays ready | Nothing | `schema ahead of this binary` | `pandokos.database.schema.versions_ahead` | The process is replaced by the new binary; a migration that does not allow the binary makes its `/readyz` answer 503 | `TestRollingUpgradeWithTraffic`, `TestAcceptNewerSchema`, `TestIncompatibleNextIsRefused` |

Tests that need processes of their own (T-1243 to T-1253 for the roles, T-1262 to T-1264 for the schema) run in
`test/topology` and `test/upgrade`; a Kubernetes cluster runs the chart's rolling upgrade and its refusal of an upgrade
that cannot roll (T-1280, T-1281). The log lines are in the [log reference](logs.md), the instruments in the
[metrics reference](metrics.md).

## 5c. The recognizer of personal data

The recognizer is optional. **Without `pseudonymization.recognizer.address`** there is no client, probe, instrument or
line, and nothing of this page changes. With it ([recognizer guide](../operations/recognizer.md)):

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Recognizer: down, unreachable or of another model or contract | A call that needs it is refused (`protection_unavailable` at the gateway, `recognizer_unavailable` at the direct API); the others are served. No part of `/readyz` | What it answered before stays in the memory of the process | `recognizer unavailable` | `pandokos.recognizer.up` | The next probe, within 30 s: `recognizer available` | `TestRecognizerProbe`, `TestRecognizerStopped` |
| Recognizer: slow or silent | A call that needs it is refused with `503 protection_unavailable` and `Retry-After: 5` within 20 s, the wait for its turn included; the others are served and are not slower | Nothing | the request line, with the error code | `pandokos.recognizer.up` | The next call after it answers | `TestRecognizerSlowAndSilent` |
| Recognizer sidecar of the chart: killed | The pod is not ready while the container is stopped, so it leaves the Service until the restart; the other pods serve | Nothing | `recognizer unavailable` | `pandokos.recognizer.up` | Kubernetes restarts the container; its liveness probe is `/healthz` on 8091, and it has no readiness probe | none: the cluster suite does not run the sidecar |
| Protected model call: the policy, the vault or the key service does not answer, or 20 s are over | `503 protection_unavailable`, `Retry-After: 5`; nothing is forwarded. An account without a policy is served | What the recognizer answered stays in memory | the request line, with the error code | none | The retry | `TestGatewayDependencyFails` |
| Protected model call: the answer cannot be restored | A whole answer: `502 restoration_failed`. A stream: an error event, then the end | A stream: what was delivered stays | `restoration failed` | none | The retry | `TestProtectionThatFails` |
| Protected model call: the audit row of the restored values cannot be written | A whole answer: `502 restoration_failed`, and no value is delivered. A stream has already delivered its values: it goes on to its normal end | A stream: no audit row; the usage record says `restoration_audited: false` | `restoration not audited` | none | The next call after the database answers | `TestGatewayAuditRowNotWritten`, `TestDatabaseCutDuringProtectedStream` |
| Export of the text of protected calls: the destination is down, refused by the egress guard or answers an error | The call is answered as before | The spans of that send are lost: no retry; the tenant rests 30 s | `export of the text of calls failed` | `pandokos.pseudonymization.export.calls`, `.dropped` | The next call after the rest | `TestDestinationThatFails` |

## 6. The jobs of the worker

Each job runs in the worker role, per tenant in the tenant's own session; a failing tenant does not stop the
others; each is tried again at its next tick.

| Part | The caller gets | Kept or lost | Log line | Instrument | Recovers | Test |
|---|---|---|---|---|---|---|
| Ledger writer | No change for the caller while the buffer has room; then 503 (section 1) | A record is lost only at a forced shutdown, and counted | `ledger write failing`, `usage record not written`, `ledger closed with records lost` | `pandokos.ledger.records` | The writer retries; `ledger write recovered` | `TestLedgerAtShutdown`, `TestShutdownRecordsEverything` |
| Partitions | Nothing: a missing partition is a warning, and the default partition takes the rows | Nothing; rows in the default partition stay until retention | `usage partitions not ensured`, `usage records in the default partition` | none | The keeper tries again; `usage partitions created` | `TestServeContinuesWhenPartitionsFail`, `TestPartitioner` |
| Rollup | Nothing wrong: reports and limit counters read the exact way, slower | The rollup lags; it is derived and can be rebuilt | `usage rollup failing` | `pandokos.reports.rollup.lag`, `pandokos.reports.rollups` | The next pass that succeeds (`usage rollup recovered`) | `TestRollupTenantLoop`, `TestRollupAtomicAndConcurrent` |
| Retention | Nothing | Nothing is removed until the job succeeds; with both keys `0` nothing is ever removed | `retention failing` | `pandokos.retention.runs`, `pandokos.retention.removed` | The next run | `TestRetentionJob`, `TestRetentionEndToEnd` |
| Limit reconciler | Counters keep counting; a counter that cannot be rebuilt is refused or admitted by `limits.on_store_failure`; with several instances the fold is one per tenant and interval under a lease, and the cut is the minimum of the live instances' safe points (section 6a) | Reservations that expire are counted | `limit reconciliation failed`, `limit reservation expired` | `pandokos.limits.reconciliations`, `pandokos.limits.cut_lag` | The next tick | `TestReconciler`, `TestSharedFoldOnce` |
| Event writer (limit events) | None | An event is dropped when its queue is full and counted; the limit itself is enforced | `limit event not recorded`, `limit events not recorded` | `pandokos.limits.events` | The next event | `TestEventWriter`, `TestEventWriterStats` |
| Event relay | Nothing | Nothing: events are rows of the log, and a round that failed changed no cursor; a secret that cannot be opened (key file or key service) consumes no attempt | `event relay ready`, `event relay failing`, `event relay recovered` | `pandokos.events.relay.passes` | The next pass | `TestRelayTwoWorkers`, `TestEventsAndDeletion`, `TestRelayUnwrapCache` |
| Worker crash in a delivery | Nothing | The events of the round that the receiver may or may not have received; the lease expires (at least 60 s) and the next claim delivers them again, so the receiver sees a repeat with the same event ID (at least once) and misses none | none | `pandokos.events.deliveries` | The lease expiry; the receiver ignores the repeated ID | `TestRelayCrashMidDelivery`, `TestEventsExactlyOncePerCall` |
| Event retention | Nothing | Nothing is removed until the pass succeeds; events past `events.retention` are removed, delivered or not | `event retention applied`, `event retention failing` | `pandokos.retention.removed`, `pandokos.events.expired` | The next hourly pass | `TestJanitor` |
| Deletion | The tenant stays suspended or `deleting`; nothing is half done | The step that failed changed nothing; the row says where the deletion is | `tenant deletion failing` | `pandokos.tenant_deletion.steps`, `pandokos.tenant_deletion.open` | The step is tried again every `tenant_deletion.interval`; `tenant deletion recovered` | `TestDeleterDatabaseOutage`, `TestDeleterCrashResume` |
| Re-wrap | Nothing: every credential keeps opening, the old version stays `retiring` and its key (the key file, or the version in the key service) is still needed at start | A tenant whose data key does not unwrap keeps its old version; the others go on. After a new installation key is activated and before the pass has wrapped the organization keys again, a data key created meanwhile is written in the v0.4 form under the provider and the pass moves it under the organization key; a pass never creates a key for an organization that is deleting or deleted | `key rewrap failing` | `pandokos.vault.rewraps`, `pandokos.vault.kek.versions` | The next pass; `key rotation complete` when none is left | `TestRewrapFailureAndResume`, `TestRewrapAcrossProviders` |
| Organizations | Nothing: tenants keep working with the organization they have | The step that failed changed nothing; the other organizations go on | `organization job failing` | none | The next pass | `TestJob` |
| Issuer authorities | Nothing: tokens are checked against the authorities at each request, whatever this job says | The numbers stay those of the last reading | `issuer authority check failing` | `pandokos.issuers.authorities` | The next attempt, within a minute | `TestAuthorityWatchFailure` |
| Connection hygiene | Nothing | Consents and queued revocations that nobody can use any more stay until a pass succeeds; no call waits for it | `connection hygiene`, `connection hygiene failed` | none | The next pass, five minutes later | `TestConnectionHygiene` |
| Connection call retention | Nothing | Records of calls older than `credential-broker.call.record_retention` stay until a pass succeeds | `connection call retention applied`, `connection call retention failing` | none | The next hourly pass | `TestCallRetention` |
| Price refresh | Nothing (section 5) | The prices in force are kept | `price import failed`, `price import skipped` | none | The next interval | `TestPriceRefresh` |

## 6a. The jobs of the worker with several instances

Every goroutine `serve` starts is registered with `process.run(role, name, fn)` and is a row here, with the role
that starts it and what makes `N` instances leave the rows one instance leaves. A process starts exactly the jobs of
its roles (`serve --role`); a process without the flag has the three roles and starts them all.

| Job | Role | With several instances | Test |
|---|---|---|---|
| Ledger writer | gateway | One buffer per instance; rows are inserted, never updated; a request has one record, written by the instance that served it | `TestShutdownRecordsEverything`, `TestLimitsAsOneInstance` |
| Partitions | worker | The function takes a transaction advisory lock and creates a partition only if it does not exist | `TestPartitionerTwoInstances` |
| Usage rollup | worker | A state row per tenant is locked for the pass | `TestRollupAtomicAndConcurrent` |
| Retention (usage, audit) | worker | Deletes by range inside definer functions that lock the chain's anchor; a second run finds nothing | `TestRetentionTwoInstances` |
| Tenant deletion | worker | The `tenant_deletion` row is locked for each step; a step is idempotent | `TestDeleterTwoInstances`, `TestDeleterCrashResume` |
| Re-wrap | worker | The data keys are locked `FOR UPDATE` per tenant; a re-wrapped key no longer matches; each instance asks the key service for itself | `TestRewrapTwoInstances`, `TestRewrapAcrossProviders` |
| Event relay | worker | Leases per destination, `SKIP LOCKED`, the cursor moved in the delivery's transaction; each instance opens the signing secrets through its own cache of keys from the key service | `TestRelayTwoWorkers`, `TestRelayCrashMidDelivery`, `TestRelayUnwrapCache` |
| Event retention | worker | Deletes by age; a second run finds nothing | `TestJanitorTwoInstances` |
| Organizations | worker | Adoption and deletion are idempotent database functions that lock the organization; retention deletes by range under the chain's anchor lock; a second worker finds nothing to do | `TestJob` |
| Issuer authorities | worker | Reads only; each worker counts the whole installation, so the gauge of every one has the same numbers | `TestAuthorityWatch` |
| Price refresh | worker | The import takes a transaction advisory lock and, under it, repeats the test that skips a run: at start, an import of the same digest or a newer file or remote import exists; at a refresh, a remote import younger than half the interval exists. The test before the download is only a shortcut | `TestRefreshTwoInstances` |
| Purge of sessions | admin | Deletes by expiry; a second run finds nothing | `TestPurgeTwoInstances` |
| Unlimited-traffic audit | gateway | One row per tenant and day by a unique key | `TestUnlimitedAuditorTwoInstances` |
| Connection revocations | gateway | A row is leased by the statement that takes it, `SKIP LOCKED`; a lease that a dead sender left ends after ninety seconds | `TestRevocationSenders` |
| Connection hygiene | worker | Deletes by age and by the application's version; a second run finds nothing | `TestConnectionHygiene` |
| Connection call retention | worker | Deletes records by age in batches; two passes at once delete each record once and neither fails | `TestCallRetention` |
| Limit events | gateway | One row per rule, period, kind and percent by a unique key | `TestSharedEvents` |
| Limit reconciler | worker | Loading leaves an existing counter alone and never installs behind the tenant's cut; the fold and the rebase are compare-and-set per counter, under a lease per tenant | `TestSharedInstallRace`, `TestSharedFoldOnce`, `TestSharedRebase` |
| Counter load server | worker | Serves the requests of the load queue: a request served twice (two workers, or the gateway's second push) leaves an existing counter alone; an expired or malformed request is dropped | `TestLoadServerTwoWorkers`, `TestLoadServerDrops` |
| Sweep of expired reservations | worker | A lease; settling is idempotent by reservation ID | `TestSharedExpiry` |
| In-process counters (`limits.store.kind: memory`): sweep | gateway | Per instance by design: the counters live in the process that reserved them | `TestExpiry` |
| Counter store: heartbeat and member registry | gateway, worker | Each connected process registers itself; the registry holds one row per instance, expired by age | `TestHeartbeatWait`, `TestMembersAPI` |
| Counter store fallback: deferred settles, per-instance counters when degraded | gateway | Per instance by design: it holds what this instance could not settle | `TestFallbackAllow` |
| Notification listener | gateway | Per instance by design: each hears every notification | `TestRevocationAcrossReplicas`, `TestCacheInvalidationAcrossReplicas` |
| Key service token renewal | every role | Per instance: each holds its own token | none needed (each instance holds its own token) |
| Recognizer probe | every process with the role `gateway` or `admin` (with `pseudonymization.recognizer.address`) | Per instance: each asks its recognizer every 30 seconds and reports what it sees; no readiness check depends on it | `TestRecognizerProbe` |
| Schema watch | every role | Per instance: each looks at the ledger by itself, every 5 seconds | `TestRollingUpgradeWithTraffic` |
| cell-pin-check | every role | Per instance: each counts the tenants of the database by itself, every 60 seconds, and a pinned cell turns not ready while it finds another tenant | `TestPinCheckWhileRunning` |
| Bootstrap-key warning | admin | Read-only; each instance logs | none needed (stated) |
