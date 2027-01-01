# Performance guide

What Pandokos adds to a call, what each feature costs, how to size an installation, and how to measure your own.

**Read the figures as orders of magnitude, not as a promise.** They were taken on 25 and 26 December 2026, on a virtual
machine of a shared host, with Pandokos, PostgreSQL, the counter store, the provider and the program that makes the calls
all on it. The provider is a mock that answers at once: a real model takes hundreds of milliseconds,
which are not here. The table of protected calls is of 1 January 2027, on another machine. No figure comes from a dedicated machine or from a real provider.

```
Intel(R) Xeon(R) Processor @ 2.10GHz, 4 CPUs, 15.7 GiB, kernel 6.18.44-fc-v5705, virtualised; CPUs pinned; commit b18c7b827550f9f7feb5627ed0ae82c9df801c86
```

Four experiments were run again on the same machine after changes to what they measure: `cold-start` at commit
`f14e49f00f88e3e1f9974998cd3b8ff7e1b3f211`, `event-relay` at `350d1f7a0dd019dfdf0909020da4a459ffad93dd`, `year-of-usage` with 10 million records at
`9ec85d8b764705ca9fb89eef0e709703a66a19d8`, and `three-instances` at `b7451a07ee9767024162388d4d92843556ba9af4`, after
the calls that read what is not cached were given a turn
([ADR 0110](../adr/0110-a-turn-for-the-calls-that-read-what-is-not-cached.md)), with `cold-start` once more at
`67c2b6b9b8efe6c5e949f08c64d376e3edf5ced9`. Of `three-instances`, the rate of 100 calls a second and the memory of the
counter store are of `c9f280c1b0d266ee2102a2ca6f7fa8765d654bc0`. The exact limit over three instances was measured
at `53165c9fbcfe73d3f944cfc669740fb3710cf1d1`, before that change. The figures of `many-tenants`, `far-key-service` and
`counter-load` in section 5 are from before that change.

Pandokos had two CPUs (`GOMAXPROCS=2`), everything else the other two. PostgreSQL 16 committed durably.

## 1. The targets

The targets are those of requirement [GW-17](../requirements/README.md#56-gateway-inference-data-plane). They are judged
on the calls through Pandokos, with nothing subtracted.

| Target | Load | Measured | Verdict |
|---|---|---|---|
| p50 at most 5 ms, p99 at most 20 ms | 500 plain calls a second (`added-latency`) | 0.69 and 4.70 ms | met |
| The same | 500 a second, nine limits counted in the process (`limits`) | 1.05 and 6.41 ms | met |
| The same | 500 a second, limits of the platform, the organization and the tenant in the shared store (`organization`) | 2.37 and 16.68 ms | met |
| The same, as it was first written | 500 a second, nine limits in the shared store (`limits`) | 3.56 and 33.10 ms | p99 **missed**; the target for this case is now 50 ms, and met |
| 5,000 streams on one instance, none lost, p99 of the delay of an event at most 20 ms | 5 events a second in each stream (`streams`) | none of 15,000 lost, 14.84 ms | met; one run of three alone had 33.95 ms |

The nine limits are those of the [limits guide](limits.md#17-the-cost-of-the-shared-store), more than most callers have.
The three runs of that case had a p99 of 41.81, 22.22 and 30.74 ms.

## 2. The method

- Calls arrive at a rate, whether or not the earlier ones have ended, and the time of a call counts from the moment it was
  due. A slow answer cannot hide the calls behind it.
- The mock says how long it kept each call, and that time is taken out. What is left is **waiting**: Pandokos, the network
  of the host and the program that measures.
- Each case runs three times, 30 to 60 seconds each, next to the same calls sent **direct** to the mock. The three runs are
  read as one set.
- **The direct column is the cost of the tool, not of Pandokos.** It stays beside the other so that you can see how much
  of a figure is the tool's. The difference of two medians is a fair idea of what Pandokos adds. The difference of two
  p99 is not a figure: the slowest calls of the two runs are not the same calls. None is given here.

Two limits of the tool. Direct, its own p99 is 1.4 ms at 100 calls a second and 9 ms at 2,000, so on this machine a p99
above 500 a second is in good part the tool. And at 1,000 calls a second and more, and in the cases with limits, 2 to 6%
of the calls left more than 1 ms late; their delay is inside the figures.

## 3. What a call costs

Milliseconds of waiting, p50 / p99. No call failed in the cases of this section.

**A plain call**, one tenant, 2 KB, no limit (`added-latency`):

| Calls a second | Direct | Through Pandokos | CPU seconds for 1,000 calls |
|---|---|---|---|
| 100 | 0.31 / 1.41 | 0.81 / 2.63 | 0.84 |
| 500 | 0.23 / 2.63 | 0.69 / 4.70 | 0.63 |
| 1,000 | 0.23 / 4.21 | 0.83 / 7.26 | 0.53 |
| 2,000 | 0.45 / 8.95 | 2.66 / 19.46 | 0.42 |

At the median Pandokos adds about half a millisecond up to 1,000 calls a second. At 2,000 the two CPUs are nearly full: one
run of the three had a p99 of 43.65 ms.

**With limits**, 500 calls a second (`limits`, `organization`):

| Case | Waiting | CPU seconds for 1,000 calls |
|---|---|---|
| Direct | 0.32 / 3.09 | |
| Rates, in the process | 1.12 / 6.93 | 0.82 |
| Nine limits, in the process | 1.05 / 6.41 | 0.80 |
| Nine limits, in the shared store | 3.56 / 33.10 | 1.05 |
| Limits of three levels, in the shared store, 100 tenants of 10 organizations | 2.37 / 16.68 | 0.92 |

In the last case 5 administration calls a second ran beside the traffic and took 12.62 / 31.26.

**A brokered call** writes its record before it is sent, so a durable commit is in the figure (`brokered-call`):

| Calls a second | Direct | Through Pandokos | CPU seconds for 1,000 calls |
|---|---|---|---|
| 100 | 0.29 / 1.40 | 2.22 / 7.52 | 0.89 |
| 300 | 0.24 / 1.95 | 2.11 / 7.65 | 0.69 |

**A protected call**, 20 a second, answered whole, by the policy of its account (`protected-call`):

| Policy | Prompt of 200 characters | CPU seconds for 1,000 calls | Prompt of 6,000 characters | CPU seconds for 1,000 calls |
|---|---|---|---|---|
| Direct, without Pandokos | 0.46 / 2.17 | | 0.56 / 2.91 | |
| None | 1.05 / 3.61 | 1.3 | 1.36 / 4.67 | 1.6 |
| Known people, no kinds, with a stand-in recognizer that takes 40 ms | 49.15 / 115.08 | 4.3 | 53.61 / 121.90 | 7.4 |
| Kinds, with the same stand-in | 50.20 / 118.23 | 4.7 | 53.08 / 123.47 | 7.5 |
| Kinds, 20 expressions, 2,000 terms, with the same stand-in | 53.61 / 123.47 | 8.6 | 60.42 / 143.13 | 13.5 |

This table was measured on 2027-01-01 at commit `32ce8148c2abc45a3646e73fb82e62a2728967eb`, later than the others of this section, on a virtual machine of the same size (Intel Xeon
at 2.30 GHz, 4 CPUs). The stand-in answers each request 40 ms after it, and that time is in the figures: it shows what Pandokos adds around a
recognizer, and the [guide of the recognizer](recognizer.md#coverage-and-resources) says what the real one takes.

- At the median a policy with kinds adds about 10 ms to the 40 of the recognizer, and 20 expressions with 2,000 terms 3 to 7 ms more. Thirty
  times the text adds 3 ms to the first, so most of the cost is not the search: the call also reads its policy and reads and writes its values in the
  database.
- A scope whose people are known asks the recognizer also with no kinds in the policy: where a known word stands, the recognizer says
  whether it is a name.
- In a streamed answer the events after the first are not later: their p99 is 0.94 ms or less with any policy, against 0.83 or less
  without one.

**A token bound to a client certificate** over TLS, 200 calls a second (`certificate-binding`; there is no direct run,
because the mock has no TLS):

| Connections | Token not bound | Token bound |
|---|---|---|
| Kept open | 0.97 / 3.81 | 1.14 / 4.34 |
| A new one for each call | 2.63 / 9.08 | 2.97 / 10.45 |

Keeping connections open saves far more than leaving the binding out.

## 4. Streams

One instance, two CPUs. The delay of an event is the time from when the mock sent it to when the client had it, p50 / p99 in
milliseconds (`streams`):

| Streams | Events a second in each | Direct | Through Pandokos | Memory of Pandokos | For each stream |
|---|---|---|---|---|---|
| 1,000 | 5 | 0.10 / 0.56 | 0.21 / 1.38 | 236 MiB | 134 KiB |
| 2,500 | 5 | 0.17 / 3.25 | 0.25 / 4.15 | 463 MiB | 147 KiB |
| 5,000 | 5 | 0.31 / 7.23 | 0.40 / 14.84 | 978 MiB | 179 KiB |
| 1,000 | 20 | 0.24 / 4.02 | 0.32 / 5.55 | 262 MiB | 161 KiB |
| 5,000 | 20 | 2.01 / 15.50 | 2.01 / 26.28 | 1,594 MiB | 305 KiB |

No stream was lost and no call failed. The last row is over what the machine can do: the direct run was slow too, and its
first events came up to more than a second late.

## 5. Many tenants, first calls and the distance of the database

A call of a caller whose data is cached reads nothing from the database. The first call of a tenant makes about 22 round
trips, one after the other, and most of its data is cached for 30 seconds
([configuration](configuration.md): `cache.principal_ttl`, `cache.credential_ttl`, `cache.data_key_ttl`). So **the
distance of the database** and **how many tenants call** decide more than the rate does.

1,000 tenants called in turn, with the pool of 10 connections of the default (`many-tenants`). A round trip to
the near database took 0.09 ms, to the far one 2.5 ms:

| Calls a second | Near: refused with `503` | Near: records written a second | Far: refused with `503` | Far: records written a second |
|---|---|---|---|---|
| 200 | none | 199 | none | 203 |
| 500 | none | 500 | 7% | 339 |
| 1,000 | 9% | 604 | 49% | 269 |
| 2,000 | 62% | 448 | 77% | 209 |

- The refusals come from the full buffer of the ledger and from calls that waited 5 seconds for a connection. They are the
  protection working: nothing is forwarded without its record.
- Where the records written a second are fewer than the calls, the buffer fills. At 500 calls a second on the far database
  it was empty again 16 seconds after the load ended.
- The median of the waiting stayed under 5 ms near the database up to 2,000 a second. The p99 did not: 0.3 s at 200 a second
  near and 5 s far, because it is made of the calls that had to read.

**With a key service** the first call of a tenant also asks it to open the key, 32 requests at a time by default.
200 tenants (`far-key-service`), milliseconds at the median, and none refused:

| The service answers after | First call, one at a time | First call, 200 tenants at once | Cached | At once, after `cache.data_key_ttl` |
|---|---|---|---|---|
| 0 ms | 37 | 942 | 39 | 119 |
| 5 ms | 39 | 845 | 65 | 111 |
| 50 ms | 85 | 916 | 42 | 465 |
| 200 ms | 234 | 1,506 | 34 | 2,076 |

**A tenant with a budget** has its counter loaded from the ledger at its first call (`counter-load`, 200 records in the
month): 52 ms at the median one at a time, 2.4 s for 450 tenants at once (the slowest 3.3 s), 23 ms once it is loaded. With
the gateway and the worker in processes of their own: 58 ms, 2.6 s (3.5 s) and 23 ms.

**A limit is exact over several instances.** With three instances and one shared store, a rule of 200 calls a day and one of
200 a minute admitted exactly 200 calls in each of six runs, with about 500 sent (`three-instances`).

**More first calls than the database serves** (`three-instances`). Three processes with a pool of 10 connections each,
a PgBouncer of 20 server connections and PostgreSQL on two CPUs. With 10,000 tenants every call finds nothing cached in
its process and reads everything. Three runs of 30 seconds at each rate:

| Calls a second offered | Succeeded a second, in each run | p50 and p99 of those | Refused with `503` |
|---|---|---|---|
| 100 | 101, 99, 101 | 95 ms, 833 ms | none |
| 200 | 131, 141, 123 | 2.6 s, 3.5 s | 34% |
| 400 | 133, 94, 121 | 2.8 s, 3.9 s | 71% |

This database serves 100 to 140 such calls a second, and above that rate the calls that succeed stay there. They read in
their turn, as many at once as the pool has connections, and each has waited for its turn: up to about 2.5 s. The others
are refused at once, in under 100 ms, with `503 unavailable` and `Retry-After: 5`, before they read anything, and
`pandokos.gateway.first_reads.refused` counts them. In the request log of these runs, all but 3 of the 31,500 refused
calls took under 100 ms. Before the calls had a turn, 35 to 130 a second succeeded at 200 offered and 20 to 29 at 400:
all of them went forward together, and almost none ended within its 5 seconds.

With 1,000 tenants a tenant comes back to a process while its data is cached, and reads again when the 30 seconds end.
The calls that succeeded had a median of 303, 5 and 54 ms and a p99 of 4.0 to 4.7 s:

| Calls a second offered | Succeeded a second, in each run | Refused at once, before any read | Refused after a wait | Refused at the limits |
|---|---|---|---|---|
| 200 | 190, 162, 193 | 332, 1,012, 193 | none | none |
| 500 | 379, 363, 384 | 3,753, 4,005, 3,332 | none | none |
| 1,000 | 322, 213, 341 | 7,783, 8,111, 5,536 | 514, 562, 104 | 12,208, 14,926, 14,009 |

Up to 500 calls a second every refusal is one of the turn, at once. At 1,000 most are not. This machine, with the
driver, three processes, the database and Valkey on four CPUs, is full there: calls to the counter store get no answer
within `limits.store.valkey.timeout` (100 ms), the process stops asking the store for some seconds, and with
`limits.on_store_failure: refuse` every call with a limit gets `503 unavailable` meanwhile
([replicas guide](replicas.md#2-the-counter-store)). Such a call has read what admits it, and may have waited for its
turn first: 2.2 to 2.6 s in the calls that were looked at. It is not a refusal of the turn and the counter of the turn
does not count it: `pandokos.limits.store.mode_changes` and the line `counter store unreachable` show it. Before the
calls had a turn the same rates gave 179 to 202, 280 to 350 and 210 to 264 calls a second.

The counters of the shared store took 2,200 to 2,400 bytes of `used_memory` for each of 10,000 active tenants with nine
limits and no call in flight, and 2,600 to 4,100 for each of 1,000, where the
[rule of thumb](replicas.md#2-the-counter-store) gives 5,560. Valkey used 0.08 to 0.31 of a CPU.

**After a start** nothing is cached (`cold-start`, three runs each, no call failed):

| Calls at once | p50 | p99 |
|---|---|---|
| 200, all with one key | 122 ms | 169 ms |
| 500, each of another tenant | 2.1 s | 3.5 s |

Calls that need the same thing at once share one read of it, so 200 calls with one key looked it up once. Calls of different
tenants share nothing, and read in their turn, ten at a time: the first are answered early and the last late. Before
the calls had a turn they all ended together, with a p50 of 2.5 s and a p99 of 2.6 s.

## 6. Large data

**Disk.** A record of usage takes about 690 bytes with its indexes: 659 MiB for 1 million records, 6.4 GiB for 10 million
(`year-of-usage`). The events of the calls and the write-ahead log come on top.

**Reports** over a tenant with 10 million records in a year (`year-of-usage`):

| Report | p50 | p95 |
|---|---|---|
| A month, by model | 32 ms | 35 ms |
| A month, by caller | 38 ms | 39 ms |
| The year, by model | 309 ms | 316 ms |
| The year, by caller | 360 ms | 372 ms |

**The counter of a month** at the first call after a start: 0.23 s with 690,000 records in the month, and 21 ms at the call
after it.

**Deleting a tenant** (`year-of-usage`), beside 100 calls a second of another tenant, none of which failed:

| Records | Time | Database before and after | Write-ahead log |
|---|---|---|---|
| 1 million | 2 min 26 s | 763 to 1,212 MiB | 1.4 GiB |
| 10 million | 18 min 49 s | 6.5 to 9.5 GiB | 14.5 GiB |
| 10 million, a second run | more than 20 min: the experiment stops there | not known | not known |

The database **grows** during a deletion: the ledger is pseudonymized and stays until retention removes it, and
PostgreSQL uses the space of the old rows again only after a vacuum. Have 0.7 times the size of the tenant's ledger free,
and more than twice its size for the write-ahead log if an archive or a replica holds it back. With 10 million
records the p99 of the other tenant went from 2.5 to 4.5 ms in the first run, and from 2.0 to 4.2 ms in the second.

**A restore** of 1 million records, with the steps of the [backup guide](backup-and-restore.md): 55 s for the data and under half a second for
each other step. A dump took 16 to 20 s. This was run on 2026-12-26 at `1be0d23` with other cases of the restore drill at the same
time, so it is indicative, unlike the other figures of this page.

**Records of one tenant**, in batches of 500 (`one-tenant-writers`): 5,200 a second with one writer, 10,200 with four, 10,600
with eight. With an event destination 4,900, 8,000 and 8,500. The writers of one tenant take turns on its event log, so
more than four gain nothing.

**The audit log** (`audit-chain`): administration calls that each write a row.

| Calls at once | On one tenant | p95 | On 32 tenants | p95 |
|---|---|---|---|---|
| 1 | 169 a second | 7 ms | 178 a second | 7 ms |
| 8 | 334 a second | 56 ms | 500 a second | 24 ms |
| 32 | 326 a second | 148 ms | 490 a second | 86 ms |

The rows of one log are written one after the other, so one tenant stops at about 330 a second here. The deletion of a
tenant seals its log again in one transaction: 59 s for 100,000 rows, with no call of another tenant over 57 ms.

**Events** (`event-relay`), 50 tenants with 20 events a second each and 4 deliveries at once (the default):

| Case | Oldest event that waited, of a tenant whose receiver is fast |
|---|---|
| Every receiver fast | 1.1 s |
| One receiver takes 5 s to answer | 1.2 s |

**A slow receiver holds back its own events, not those of the others.** It receives fewer than are written: its oldest event had
waited 172 s at the end of a run of 180 s. As many slow receivers as there are slots do make the others wait, which was not
measured; the next section says what to do. The retention of events removed 500,000 of a million in 3.1 s.

**Finding the destinations that have something to send**, a claim of four among 10,000 destinations:

| State of the destinations | 10,000 tenants with one each | 1,250 tenants with eight each |
|---|---|---|
| All have events | 14 ms | 10 ms |
| None has a new event | 0.62 s | 0.10 s |
| Ten have events and were claimed last | 0.62 s | 0.10 s |

These are medians of the time of one claim, nearly all of it CPU of the database. The cost grows with the tenants that have a destination, and hardly
with the destinations of each. While few of many tenants have events, each claim costs about as much as one that finds
nothing, and a worker makes one whenever slots are free and there may be work left ([events
guide](events.md#12-limits-of-this-version)).

## 7. Sizing

These start from the figures above. Leave a margin, then measure your own.

| What | How much |
|---|---|
| CPU of a gateway | 0.5 to 1 CPU for each 1,000 calls a second; up to 1.1 with many limits in the shared store. A protected call takes 4 to 12 ms of CPU: 100 a second of them are half a CPU to more than one |
| CPU for streams | about a third of a CPU for each 10,000 events a second at 5 events a second in a stream |
| Memory | 200 MiB for a process, and 135 to 180 KiB for each open stream; 300 KiB when the events are frequent |
| File descriptors | two for each call or stream in flight (10,015 sockets with 5,000 streams), and some hundreds |
| Distance of the database | under 1 ms for a round trip. A pool takes `free connections / (22 x round trip)` first calls a second ([database guide](database.md#3-configuration)) |
| Gateway pool | `database.gateway.max_connections`: 10 by default. Raise it when many tenants call: more first calls at once, and more records written, up to four tenants at a time and half of the pool. It is also how many calls of a process read at once what is not cached; the others wait for their turn or are refused (section 5) |
| Counter store | Valkey used 0.08 to 0.31 of a CPU here, and what stopped its answers was a host with no CPU left, not its own work. Give it CPU that the processes of Pandokos and the database do not take. `limits.store.valkey.timeout` (100 ms, 10 ms to 5 s) is how long a call waits for it: raise it only when the store is known to answer late, as every call then may wait that long. Watch `pandokos.limits.store.mode_changes` and `pandokos.limits.store.duration` |
| Pooler | the sum of the pools of all processes, for each role ([database guide](database.md#how-large-the-pooler-must-be)). Too small, it shows as `503 unavailable` |
| Buffer of the ledger | `ledger.buffer_size`: 10,000 by default, of which one tenant holds at most nine tenths. It rides out peaks; it does not help when more records come than can be written |
| Disk | 7 GB for each 10 million records, the events and the write-ahead log on top; free space for the deletion of the largest tenant (section 6) |

**What the worker costs without traffic.** Each minute the usage rollup passes over every tenant, and another job over
every organization, **in every process that has the worker role**. With 10,000 tenants and three processes that had every
role, the four CPUs of the machine had 2.3 to 2.4 at work with no call arriving, most of it in PostgreSQL. So with thousands of
tenants:

- run the roles apart ([replicas guide](replicas.md#11-roles)) with **one worker, or two** for availability. More make the
  database work more and nothing faster;
- raise `reports.rollup_interval` (1 minute by default, up to 1 hour). Reports and limits stay exact: they read from the
  ledger what the rollup does not have yet, and take longer. The interval of the organization job is fixed.

Once an hour each worker also visits every tenant for retention, one short transaction each, whether or not a row is old. A pass
over 10,000 tenants with nothing to remove took 19 to 42 seconds (three passes), on a development machine of four CPUs that other
work was loading: it is not the figure of a quiet machine. With `retention.usage_months` and `retention.audit_months` both at
`0` there is no pass.

**Slow receivers of events.** Each occupies one slot of `events.relay.workers` (4 by default, up to 64), for at most 10 seconds
of starts and one `events.delivery.timeout` (10 s by default, down to 1 s) in a round. With as many slow receivers as slots,
over all the workers, the other destinations wait that long for a slot: raise the first setting above the number of slow
receivers you expect, and lower the second ([events guide](events.md#12-limits-of-this-version)). Watch `pandokos.events.lag`. A receiver
should store the event, answer, and work afterwards.

## 8. Measure your own

On a host of four CPUs or more that does nothing else, with Docker and Go:

```sh
make load-up                      # PostgreSQL that commits durably, PgBouncer, a counter store
make load X=added-latency,limits  # some experiments; without X all of them, more than two hours
make load-data X=year-of-usage    # the experiments on large data
make load-down
```

The names in brackets on this page are the names of the experiments. The tables are written in `local/load/`, with the
machine on top. A machine at work is refused. The mock and the program that makes the calls can also run on hosts of their
own, against an installation of yours: the [load harness](../../test/load/README.md) says how. `make load-smoke` proves in
a few seconds that the harness works, and gives no figure.

What Pandokos does when something **fails** is in the [failure reference](../reference/failure-behaviour.md).

## 9. What was not measured

| Not measured | What to know |
|---|---|
| A dedicated machine, a host for each part, a real network | Every figure above has everything on one host |
| A real provider | Its own time is not Pandokos's, and is much larger |
| Three instances with a CPU each and the database on a host of its own | The figures of section 5 have three processes on two CPUs and the database beside them. They show what happens above the limit, not where the limit of your installation is |
| The time of the rollup from nothing | A new worker catches up by itself; how long it takes is not known |
| More than 5,000 streams, or 5,000 at 20 events a second within the target | The machine was the limit |
| Autoscaling and calls a second on Kubernetes | The chart is tested, its speed is not |
| The restore of more than a million records, the move of a large organization, the rotation of the key over 10,000 tenants | Rehearse them with your data |
| Ten million events in the log | One million were |
| As many slow receivers of events as slots | A test proves that the others get their turn; how long they wait depends on the settings (section 7) |
| Many callers that retry a refused call at once | Clients should wait for `Retry-After` |
