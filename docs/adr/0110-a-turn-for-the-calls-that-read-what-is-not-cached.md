# 0110. A turn for the calls that read what is not cached

- Status: accepted
- Date: 2026-12-26

It adds to [ADR 0109](0109-load-targets-and-what-was-changed-for-them.md), which bounded what a call waits for its reads.
The figures are in the [performance guide](../operations/performance.md#5-many-tenants-first-calls-and-the-distance-of-the-database).

## Context

A call of a key or a tenant of which a process has nothing cached reads the key, the access, the limit rules, the
credential and the policy: about 22 round trips in about 10 transactions. Each transaction waited for a connection of the
gateway pool, first come first served, and the reads of a stage had 5 s in all (ADR 0109).

The experiment `three-instances` sent such calls of 10,000 tenants to three processes with a pool of 10 each. The database
of the bench served about 100 to 130 of them a second. Above that the calls that succeeded did not stay there: 35 to 130 a
second at 200 offered, 20 to 29 at 400, 6 to 14 at 1,000. One process at 400 offered showed why:

- the wait for a connection grew from nothing to 2.5 s **for each transaction** in eight seconds. Hundreds of calls went
  forward together, each one transaction at a time, and each reached the end of its 5 s after two or three of its ten
  transactions. What it had read was lost, and it had kept others waiting;
- from then on about 100 waits for a connection a second ended unserved in each process, and the reads that were
  cancelled in flight closed their connections: each process opened 12 to 38 new ones a second, and its pool fell to 5;
- the database had 2 to 4 sessions of the gateway at work, where it had had 10 to 18. It was not the limit any more: the
  processes were busy opening connections and starting calls that could not end.

So a process at its limit must end the calls it has begun, and refuse the others before they cost anything.

## Decision

1. **A call reads in its turn.** A process gives places to the calls of the inference listener that read from the database
   (`lookup.Gate`). A call takes a place before its first read, or its first wait for a read that others share, and keeps
   it until all it needs is read. A call that finds everything cached never asks for a place, and waits behind nobody.
2. **As many places as the gateway pool has connections** (`database.gateway.max_connections`). A call reads one thing at
   a time, so the calls that hold a place ask for no more connections than the pool has. The same pool also serves,
   without a place, the reads that calls share, the writer of the ledger, the loads of counters and the protection of
   texts: a call with a place can still wait for a connection behind those, for a short time. There is no setting.
3. **The wait for a place is part of the stage**, and the queue is bounded by time. A call joins the queue when the calls
   before it are likely to give it a place within half of what its stage has left: their number, times how long the last
   calls held their places (smoothed), divided by the places. Otherwise it is refused at once, before any read, with the
   `503 unavailable` and `Retry-After: 5` of a database that cannot answer. The other half of the stage is for its reads.
4. **Oldest first.** The queue is served in the order of arrival. A burst that the database can serve within the bound
   is served whole, as before.
5. **A place is held only while a call reads what admits it.** A call gives it back while its caller sends the body,
   while a key service opens its data key, while the keys of its token's issuer are fetched, while its counters are
   loaded and reserved, and for good before its texts are protected and it is forwarded: a slow recognizer, a stream or
   a long answer holds none. What a protected call reads and writes for its texts takes no turn, as before. A call that
   gave its place back and reads again has a place before the calls that wait for their first: what it has read is not
   lost.
   The load of the period counters of a tenant waits for a worker, for the load that another call started or for the
   lock of the tenant, and reads the ledger under that lock. It is made without a place and asks for none. So a call
   never waits for a lock or a worker while it holds a place, nor for a read that itself needs a place, and never asks
   for a place while it holds a lock that calls with a place wait for. It may wait with its place for a read that
   calls share (point 6): that read needs none.
   What a call writes takes no turn either: the record of an authentication failure is written without a place, also
   when every place is held, and the other records of a call (its usage, a day without limits, the events of its limits) are queued and written
   apart from it.
6. **A read that calls share needs no place.** Each caller takes its own before the read is started for it or before it
   joins, and the read runs without. So a read never waits for a place that one of its callers holds, and no call needs
   two places at once. The catalogue, which is one for all tenants and which every call waits for when it is reloaded,
   needs no place either.
7. **Nothing else changes.** The administration, the workers, the retention, the ledger and the brokered calls enter no
   gate. The checks of a call, their order and the isolation of tenants are as before: the gate decides when a call
   reads, never what it reads.
8. **One counter**, `pandokos.gateway.first_reads.refused` (M111): the calls refused at once and those whose stage ended
   in the queue. The refused call has the request line and the status of any `503 unavailable`.

## Consequences

- Above what the database serves, the calls that succeed stay near that figure instead of falling to nothing, and a
  refusal of the turn takes under 100 ms. Under such a load a call that succeeds has waited for its turn: up to about
  2.5 s. In the experiment, 123 to 141 a second succeeded at 200 offered and 94 to 133 at 400, and at 100 offered none
  failed, as before.
- With 1,000 tenants, whose data is cached most of the time and read again every 30 seconds, the same experiment
  changed little. Up to 500 calls a second every refusal was one of the turn, at once. At 1,000 the machine of the
  bench is full and most refusals are not of the turn: the counter store did not answer within its 100 ms, the process
  left it for some seconds, and under `limits.on_store_failure: refuse` 12,200 to 14,900 calls of a run were refused at
  the limits, some after they had waited for their turn; 5,500 to 8,100 were refused by the turn. The turn does not
  bound that case and this decision does not change it.
- No reads are cancelled in flight because of the queue, so the pool keeps its connections.
- **Fairness is the order of arrival, and no more.** A tenant with many keys or many callers of which nothing is cached
  takes the share of the places that its share of such calls is, as it took that share of the pool before. It cannot
  keep a place while it sends a body slowly or while its provider, its key service or its issuer is slow. A limit of
  first calls for each tenant is not part of this decision.
- A tenant whose calls are all served from the cache is touched once in each cache lifetime, and only while other
  tenants send more first calls than the database serves: when its entries expire, its calls wait for their turn with
  the others, or are refused, until one of them has reloaded the entries.
- The lifetime of what is cached stays the upper bound of the time a revocation takes without a notification.
- A database that is slow for every call makes the places slow too. The gate then refuses sooner what would have been
  refused after 5 s.

## Alternatives considered

- **A smaller number of transactions in a first call.** It raises what the database serves and is worth doing (ADR 0109
  left it for after 1.0). It does not change what happens above that figure.
- **A larger pool, or a longer bound.** Both move the point where the calls fall, and the fall is the same.
- **Newest first.** It serves the calls that still have their whole time, and is good when callers give up. It starves
  the oldest in a burst that would have been served whole, and a first call after a start is such a burst.
- **Dropping from the queue the calls that waited longest.** The refusal comes after the wait. Refusing at the entry what
  will not make it is the same choice made sooner.
- **A place for each read instead of each call.** It is a smaller pool: the calls still go forward together.
- **A place for the shared read itself.** A call that holds a place and waits for a read that waits for a place is a
  deadlock until the stage ends.
- **A setting for the places and for the share of the stage.** Each would be a promise for a detail. The pool size is the
  setting.
- **Lifetimes of cache entries shortened by a random part**, so that what was loaded in one burst does not expire in one
  burst. It does not help when every call finds nothing cached, which is the case measured, and tests of the caches hold
  the lifetime to the instant. Left as a proposal, with the maps that are emptied when they hold 10,000 tenants.

## History

- 2026-12-26: proposed.
- 2026-12-26: accepted with the merge of sprint 10.1, for release v1.0.0.
