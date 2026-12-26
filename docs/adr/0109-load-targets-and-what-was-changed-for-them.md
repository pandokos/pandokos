# 0109. Load targets, how they are judged, and what was changed for them

- Status: accepted
- Date: 2026-12-26

The design of [sprint 10.1](../../planning/epics/10-hardening/10.1-performance-and-resilience/sprint.md). The figures and
the advice for operators are in the [performance guide](../operations/performance.md).

## Context

Requirement GW-17 asked for an added latency of 5 ms at the median and 20 ms at p99, and for 5,000 concurrent streams on an
instance, "to be validated". It named no load, and a latency without a load cannot be met or missed. Nothing in the
repository measured either: the test database does not commit durably, the traffic of the upgrade test waits for each answer
before the next call, and the benchmarks time parts. The reference of failures was proved for some dependencies and some
ways of failing, and most often inside a package.

## Decision

1. **The load is part of the target.** Latency is judged at 500 calls a second on an instance with two CPUs; streams at 5
   events a second in each, with none lost and a p99 of 20 ms for the delay of an event. Higher loads are figures.
2. **Nothing is subtracted.** The target holds for what the caller waits through Pandokos, without the time of the provider.
   The same calls sent direct are published beside it, as the cost of the tool. A difference of two p99 is never published.
3. **Calls arrive when they are due**, whether or not the earlier ones ended, and their time counts from then. The whole
   histograms of three runs are merged; percentiles are not averaged.
4. **A database of its own that commits durably**, CPUs pinned apart for Pandokos and for the rest, and the machine written on every figure,
   with what is wrong with it: shared, virtual, everything on one host.
5. **A target that is missed** is first corrected in the code when a profile shows a cause that a small change removes; then it is
   revised, with the reason, to a value that the figures hold. The experiment is never changed to pass.
   One was revised: nine limits in the shared store had a p99 of 33.10 ms at 500 calls a second, with runs of 22 to 42. The
   target of that case is 50 ms.
6. **No profile endpoint.** CPU and heap profiles come from a build with the tag `profile`. The released binary has no such code.
7. **Failures are injected against the built binary**, with the real services behind a TCP proxy that refuses, cuts,
   holds or delays. A silent socket is what a stand-in does not show.
8. **CI runs the failure suite and a smoke test of the harness**, which asserts counts and no time. No figure is
   made in CI: a figure of a shared runner is worth nothing.

What the measures and the failure suite changed in the code:

| Found | Changed |
|---|---|
| A database that accepts and never answers held a call for as long as its caller waited | The reads that admit a call have 5 s in all, those that open its credential 5 s more. The bound is a constant |
| The ledger wrote one tenant after the other, in four round trips each. With 1,000 tenants calling, the buffer filled at 500 calls a second with the database near, and at 200 with 2.5 ms between them | A batch writes up to four tenants at once, on no more than half of the pool, and each in one round trip |
| The first call of a tenant made 39 round trips to the database | The reads of one statement are one round trip each, setting of the tenant included: 22 in all |
| Calls that need the same thing not yet cached each read it | They share one read. A read that an invalidation overtook is neither kept nor given to a call that comes after it, so a key that is revoked stops as soon as the notification arrives |
| One slow receiver of events held back those of every tenant: 179 s in a run of 180 | It occupies its own slot only, for at most 10 s of starts and one delivery timeout in a round, and the destination claimed longest ago goes first (migration `0047`): 1.3 s ([ADR 0070](0070-the-outbox-as-a-log-relay-by-destination-and-retention.md)) |
| The usage report read the whole ledger of the tenant for the part that the rollup does not have | It reads only its period |
| PostgreSQL compiled the queries of the reports for longer than it ran them | The just-in-time compilation is off in the transactions of the reports, the counters and the rollup |
| The search of a protected text took the long way for every letter | Plain letters take a short one |
| After a restore, a system that pulls events could miss new ones | A script moves the sequences forward before the first start |

## Consequences

- An operator can repeat every figure with `make load` and `make load-data`, and compare machines.
- The figures are of one small shared machine. They do not promise anything for another, and the guide says so first.
- The number of round trips to the database, not the CPU, limits an installation whose calls come from many tenants. The guide sizes for
  the distance of the database.
- A database that is slow, not silent, can make a caller of whom nothing is cached wait up to about 15 s, or be refused
  and come back. Waiting without a bound was worse.
- One cost stays, and is documented: each worker passes over every tenant once a minute even without traffic.
- As many slow receivers of events as there are slots still make the others wait for a slot. The settings
  `events.relay.workers` and `events.delivery.timeout` say for how long.
- The job `sentinel` of the CI takes about six minutes more. No job is added and the names of the jobs do not change.

## Alternatives considered

- **`wrk`, `k6` or `vegeta`.** Each does part of it. None knows how long the provider kept a call, or when it sent an event, so the cost of
  the provider would be in every figure.
- **A target without the direct run beside it.** At 2,000 calls a second half of the p99 is the tool, and nobody would see it.
- **Lowering the rate until the shared store meets 20 ms.** It would hide the case that costs most.
- **A setting for the 5 seconds and for the four tenants at once.** Each would be a promise of 1.0 for a detail.
- **More threads for the ledger instead of fewer round trips.** They take connections from the calls. Both together
  gave the most.
- **Folding the reads of the access and of the limits of a tenant into one statement each**, for fewer round trips still.
  Left for after 1.0: it rewrites the reads that decide what a tenant may do, and the measured gain was enough without it.
- **A cache of compiled policies with the terms of a tenant.** Personal terms would stay in memory for longer than a
  call needs. Left as a proposal.
- **A bound for every read of the administration API.** Some operations are long by design.

## History

- 2026-12-26: proposed with sprint 10.1.
- 2026-12-26: more first calls than the database serves made the calls that succeed fall towards zero, because every call
  went forward together under the bound of 5 s. [ADR 0110](0110-a-turn-for-the-calls-that-read-what-is-not-cached.md)
  gives such calls a turn.
- 2026-12-26: accepted with the merge of sprint 10.1, for release v1.0.0. The maintainer confirmed the target of 50 ms of point 5.
