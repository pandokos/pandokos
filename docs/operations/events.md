# Events for external systems

How Pandokos tells other systems what happened: a usage record was written, a limit was reached, a tenant was
deleted. A billing system, a data warehouse or an alerting tool receives the events by **webhook**, or reads them
by **pull**, in one open format (EVT-01 to EVT-04, LIM-13). This page is for the operator who runs the worker and
for the tenant administrator who registers destinations. The types and their schemas are in the
[event reference](../reference/events.md); the decisions are
[ADR 0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md),
[ADR 0071](../adr/0071-webhook-destinations-signature-secrets-and-egress.md) and
[ADR 0072](../adr/0072-event-types-the-envelope-the-external-reference-and-platform-events.md); an organization has
a log and a webhook of its own ([below](#the-webhook-of-an-organization), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).

## 1. What an event is, and when it is written

An event is a row of an append-only log, one log for each tenant and one for the platform. **The database writes
it, in the transaction of the fact it announces**; no Go code inserts one:

| Fact | Event |
|---|---|
| A usage record is written by the ledger writer | `io.pandokos.usage.recorded.v1`, one for each record actually written |
| A limit crosses a threshold, or is exhausted | `io.pandokos.limit.threshold_reached.v1`, `io.pandokos.limit.exhausted.v1` |
| The token of a [connection](connections.md#2a-client-credentials-a-token-that-expires) cannot be renewed: the provider refuses the client or the request, or a person must consent again | `io.pandokos.connection.renewal_failed.v1` |
| A tenant deletion is requested, cancelled or completed | `io.pandokos.tenant.deletion_requested.v1`, `…deletion_cancelled.v1`, `…deleted.v1` (platform log) |
| A key version is activated or retired | `io.pandokos.kek.version_activated.v1`, `…version_retired.v1` (platform log) |

So a usage record cannot be written without its event, and no event exists for a fact that did not commit. The
call of a caller never waits for an event or a destination: events are written with the ledger's own batch, and
delivery is the worker's job. Events are written **for every tenant**, whether it has a destination or not, from
the moment migration 0017 is applied: **nothing is produced for the past**. A destination created later receives
what is recorded after it; a consumer that needs the past reads the usage export ([usage guide](usage.md)).

The sequence number (`sequence`) of a tenant's log follows the order of commits: when a reader has seen
sequence `n`, it has seen every smaller number. A transaction that rolls back leaves no gap: its reservation of
numbers rolls back with it. Do not assume the numbers a consumer sees are gapless all the same: a destination
with a type filter skips the events of other types, and retention removes old events.

What is **not** an event: audit rows (read them with the [audit guide](audit.md)), a request that was refused, a
change of the active currency, unlimited traffic. A usage event holds no content: no prompt and no completion.

## 2. Destinations

A tenant registers up to **8** destinations: a name (unique in the tenant), an `https` URL, the types it wants
(none given: every type of the tenant's log) and whether it is enabled. A destination starts at the head of the
log: it receives the events recorded after it was created.

```
pandokos event-destination create billing --tenant acme \
    --url https://billing.example.com/pandokos/events \
    --event-type io.pandokos.usage.recorded.v1
```

The command prints the signing secret **once**, as `whsec_<base64>`, and says so. The server generates it; a
caller cannot supply one, and it is never shown again.

- **The URL** is `https`, at most 2048 characters, with no user information and no fragment. `http` is accepted
  only for a host the operator lists in `events.webhook.private_hosts`, and only those hosts may resolve to
  private addresses ([section 5](#5-the-request-and-how-to-verify-it)). **The URL is configuration, not a secret:**
  every holder of `event_destination:read` reads it. Put no token in it; the signature is what authenticates a
  delivery. The audit log keeps the host, never the path or query.
- **Permissions.** `event_destination:read` (owners, tenant administrators, auditors, read-only; a support action
  may carry this one), `event_destination:write` and `event_destination:delete` (owners and tenant
  administrators), `event:read` for the pull export. See [permissions](../reference/permissions.md).
- **State.** `pandokos event-destination get` shows `delivery`: `state` (`idle`, `delivering`, `failing`,
  `disabled`), the `cursor` (every event up to it is settled for the destination) and the `head` of the log, the
  consecutive `failures`, `next_attempt_at`, the last success and failure, `last_error`, `last_status`, the number
  of `dead_letters` and of `expired_events`, and `test`, the last test request.
- **Change.** `update` changes the name, description, URL, types or `enabled`. Enabling a disabled destination
  clears its failure state; it resumes at its cursor. Disabling stops delivery; the log keeps growing and the
  destination catches up when it is enabled again, within the retention.
- **List.** `pandokos event-destination list --tenant acme` shows the destinations of the tenant.
- **Delete** removes the destination with its dead letters (`pandokos event-destination delete billing --tenant acme`).
  The events stay in the log.
- **Rewind.** `pandokos event-destination rewind billing --tenant acme --after 1000` delivers again every event after
  a sequence number; `--since TIME` (RFC 3339) takes a time in its place. Events that retention removed are not
  delivered again.
- **Test.** `pandokos event-destination test billing --wait` asks the worker to send one signed event of type
  `io.pandokos.destination.test.v1`, to a disabled destination too. The administration only records the request
  (it answers `202`); the **worker** makes the request, within a relay interval, and the outcome appears as
  `test` of the destination (the command polls every 500 ms for up to two minutes). A test event is not written to
  the log and moves no cursor or failure state. A test request made while another test is in flight stays
  pending: the outcome of the first is not recorded for it, and the next round sends a new test event.
- **Audit.** Every change is a row of the tenant's audit log: `event_destination.create`, `.update`,
  `.rotate_secret`, `.rewind`, `.replay`, `.delete`, with the name and the host of the URL, never a secret.

Destinations are part of `pandokos export` and `apply` (`event_destinations`, without their secrets; `apply`
creates one only with `--secrets-out`, [declarative guide](declarative.md)) and not of the tenant data export.

## 3. Delivery: retries, dead letters, replay and rewind

The relay of the worker role works destination by destination, not event by event. A destination is **claimed**
with a lease (the longer of 60 s and six delivery timeouts), so that one worker holds it at a time even when
several workers run; its events after the cursor are read, sent with up to four requests at a time, and the cursor
is moved past what was settled. A worker delivers to `events.relay.workers` destinations at once, each in a slot of
its own: it claims a destination when a slot is free, the one that was claimed longest ago first over all the tenants,
and a slow receiver occupies its own slot only. A round starts requests for 10 seconds and then ends, so with the
requests in flight it keeps the slot for 10 seconds and one delivery timeout (a test request adds one); what it did
not send stays for the next claim, in order. A delivery succeeds on a `2xx` answer. Every other outcome fails:

| Outcome (`pandokos.delivery.outcome`) | When |
|---|---|
| `delivered` | status 200 to 299 |
| `status` | any other status; the code is kept as `last_status` |
| `redirect` | a `3xx`: redirects are never followed |
| `timeout` | no complete answer within `events.delivery.timeout` |
| `connection`, `tls` | the connection or the handshake failed |
| `blocked` | the egress guard refused the address or the scheme |

**Backoff.** When the event at the head of a destination's queue fails, the destination waits
`min(5 s × 2^(failures − 1), events.delivery.backoff_max)` less a random part of up to 20 %, and the next round
sends that event alone. When it succeeds the counter is cleared and the queue flows again.

**Dead letters.** After `events.delivery.max_attempts` attempts (10 by default: about 51 minutes of backoff with
the defaults) the event is **parked** as a dead letter, the cursor moves past it and the next event is tried at
once. One event that a receiver cannot accept therefore delays the others for a bounded time and never blocks
them. A receiver that is **down** keeps its whole queue, in order, in the log; the few events that reached the
attempt limit during the outage are dead letters.

```
pandokos event-destination dead-letters billing --tenant acme
pandokos event-destination replay billing --tenant acme            # every dead letter
pandokos event-destination replay billing --tenant acme --seq 1204 # chosen ones
```

A replay sends each chosen dead letter once, out of order by nature; a success removes the row, a failure parks it
again with one more attempt.

**Rewind** sets the cursor of a destination back, to a sequence number (`--after`) or to the last event recorded
before a time (`--since`): everything after it that the log still holds is delivered again. The cursor never
moves forward by a rewind, and events that retention removed are not delivered again. A rewind clears the failure
state; a round in flight settles nothing.

**At least once, no order guaranteed.** A worker that stops between the receiver's answer and the settlement
leaves its lease to expire, and the next claim delivers the same events again. A receiver must therefore treat the
event `id` as its idempotency key. Events of a destination are sent in order in the normal case, but a batch is
sent in parallel and a replay is out of order.

**A failure that is not the destination's** (the database, or a signing secret that cannot be opened because the
key-encryption key is unavailable, the key file or the key service) consumes no attempt: the round is abandoned, the lease expires and the line
`event relay failing` says so. Tenants that are `suspended` still have their pending events delivered; a tenant
that is being deleted has them removed (section 8).

## 4. The pull export

A system that prefers to pull reads the log directly, with no destination:

```
pandokos event export --tenant acme --after 0 --limit 1000 --out events.ndjson
pandokos platform-event export --type io.pandokos.tenant.deleted.v1
```

`GET /v1/tenants/{tenant}/events/export?after=<seq>&limit=<n>&type=<type>` (`event:read`) answers
`application/x-ndjson`: the events with `sequence` greater than `after`, oldest first, one CloudEvents document
per line, at most `limit` (1 to 10000, default 1000). Keep the `sequence` of the last line and ask again with it:
nothing is missed and, unlike a webhook, each event is seen once. An `after` older than what retention kept starts
at the oldest event. `GET /v1/platform-events/export` (`platform_event:read`) is the same over the platform's log.

The export commands of the CLI (`event export`, `platform-event export`, `organization events export`) have no total
time at the client, and give up when the server sends nothing for 90 seconds (the server's own limit is 15 minutes).
An export that stalls or is cut exits 1 with `error: the export is incomplete: CAUSE; FILE was not written`
(`FILE.partial` is removed) or, to standard output, `…; standard output holds a part of it`: discard that part and
ask again from the same `--after`. `CAUSE` is `the server sent nothing for 1m30s`, `the server closed the stream
before its end`, or what the connection reported.

## 5. The request and how to verify it

```
POST <url>
Content-Type: application/cloudevents+json; charset=utf-8
User-Agent: pandokos/<version>
webhook-id: <event id>
webhook-timestamp: <seconds since the epoch, when the attempt is made>
webhook-signature: v1,<base64 of HMAC-SHA256(key, "<webhook-id>.<webhook-timestamp>.<body>")>
```

The headers and the signed text are those of the [Standard Webhooks](https://www.standardwebhooks.com/)
specification, so an existing library of a receiver's language can verify them. The key is the 32 random bytes
inside `whsec_<base64>`. A receiver **must**:

1. Verify the signature over the body **exactly as received**, in constant time.
2. Refuse a `webhook-timestamp` more than five minutes from its clock, which limits the replay of a captured
   request.
3. Use `webhook-id` (the event `id`) to ignore a delivery it has already handled.
4. Answer `2xx` quickly. Any other answer, or none within `events.delivery.timeout`, is a failed attempt.

[`examples/webhook-receiver`](../../examples/webhook-receiver) is a small receiver in Go,
standard library only: it checks the three headers, accepts the two secrets of a rotation, keeps the IDs it has
seen in a file and answers `204` to a repeat. Its signature check is written independently of the sender's, and
the two agreeing is a test of the repository.

**Rotating the secret.** `pandokos event-destination rotate-secret billing --previous-valid-for 24h` prints a new
secret once. The previous one keeps signing, beside the new one, for the time given (24 h by default, at most
7 days, `0s` stops it at once), and `webhook-signature` carries two signatures separated by a space. Configure the
receiver with both, then drop the old one. Rotating twice within the window drops the first secret.

**Where a request goes.** Requests leave from the **worker** only, through the egress guard
([ADR 0038](../adr/0038-egress-guard-upstream-tls-and-proxy.md)): `https`, public addresses checked on the address
dialled, TLS 1.2 or later with verification, the outbound proxy when one is configured, **no redirect followed**,
one deadline, and a response body read up to 64 KiB and discarded; nothing of the answer but the status is kept.
**With `upstream.proxy.url` set, the proxy must refuse internal destinations:** the address that Pandokos checks is then
the proxy's, and it cannot see the one that the proxy connects to ([gateway guide](gateway.md#7-tls-and-proxy)).
A host listed in `events.webhook.private_hosts` may be `http` and may resolve to private addresses (a receiver
inside your network, a test). List only hosts you control: a tenant administrator can point a destination at any
listed host.

## 6. Retention, and the bound of EVT-03

Events are kept for `events.retention` (168 h by default, 24 h to 2160 h, whole hours), **delivered or not**; the
rule is time alone, and it bounds how far back a destination can be rewound. An event that an enabled destination
had not passed when it expired is removed, the destination's cursor is moved past it, and it is counted: in
`expired_events` of the destination and in `pandokos.events.expired`. This is the bound of EVT-03, "no event is
lost": **nothing is lost within the retention**; after it, the ledger still holds the usage, and the usage export
reads it. Dead letters go with their event.

Limit events are usage data and live as long as usage (`retention.usage_months`), not as long as events. The
platform's events are kept. The janitor of the worker role runs hourly. Disabling a destination does not stop
the clock: a destination disabled for longer than the retention loses events.

## 7. The platform's events

Five types announce deletions and key versions to the operator's own systems. They have **no webhook** (the vault
seals signing secrets under tenants' data keys, and the platform has none) and are pulled with
`pandokos platform-event export` (`platform_event:read`, held by `platform-admin` and `platform-auditor`). They
name no person and hold no usage. The deletion events carry the tenant's **external reference**, the name the
operator's other systems know the tenant by: the organization of the tenant sets it with `tenant create --organization <organization>
--external-reference` (`organization_tenant:write`; up to 255 characters; not unique), and every tenant event carries it as
`tenantref`. The completed deletions are listed by `tenant.deleted` events: keep that list outside the database
([backup guide](backup-and-restore.md#5-after-a-restore)).

## 8. What a deletion does

- From the request to the start (the grace period, the tenant `suspended`) the relay keeps delivering what is
  pending.
- When the deletion starts, its step `access` removes the destinations and their dead letters, because a webhook
  is a way out for the tenant's data and its secret is about to become unreadable. The step `configuration`
  removes the tenant's events.
- **Events not delivered when the deletion begins are removed, not delivered.** The receiver had the grace period,
  and the platform learns of the deletion by `tenant.deleted`. A round in flight for a closed tenant settles
  nothing. See the [deletion guide](tenant-deletion.md).
- Destroying the tenant's data key makes the signing secrets unreadable for good.
- With a key service the relay opens signing secrets through a cache of unwrapped data keys: one request to
  the service per destination and `cache.data_key_ttl` instead of one per round and secret. During an outage
  of the service a round fails without consuming an attempt and events wait in order
  ([external key guide](external-key.md#9-when-the-service-is-slow-or-away)).

## 9. Keys

All keys are read by `serve` only; see the [configuration reference](configuration.md) for the full table.

| Key | Default | Meaning |
|---|---|---|
| `events.source` | `urn:pandokos` | The `source` of every event: one value for the installation |
| `events.retention` | `168h` | How long events are kept, and how far back a destination can be rewound |
| `events.relay.interval` | `1s` | Time between two claims of the relay when nothing is due; while there is more to send it claims as soon as a slot is free |
| `events.relay.workers` | `4` | Destinations this process delivers to at once |
| `events.relay.batch_size` | `100` | Events read for one destination in one round |
| `events.delivery.timeout` | `10s` | Time allowed to one request |
| `events.delivery.max_attempts` | `10` | Attempts before an event is parked |
| `events.delivery.backoff_max` | `15m` | Longest wait between two attempts |
| `events.webhook.private_hosts` | none | Hosts whose URLs may be `http` and resolve to private addresses |

Eight destinations for each tenant and four requests at a time within a destination are fixed numbers.

## 10. What to watch

The seven instruments of [metrics](../reference/metrics.md) carry no tenant, destination or URL. Alert on:

| Instrument | Alert when | It means |
|---|---|---|
| `pandokos.events.lag` | above your tolerance (minutes) for a sustained time | An enabled destination has not settled the oldest event: a receiver is down or slower than the traffic. The age of the oldest unsettled event, 0 when none |
| `pandokos.events.dead_letters` | any increase | Events were parked: a receiver refused them ten times |
| `pandokos.events.expired` | any increase | Events were removed before an enabled destination received them: raise `events.retention`, fix the receiver, or pull |
| `pandokos.events.relay.passes` with `pandokos.result=failed` | a run of failures | The database, or the key file or key service, is unavailable to the worker. A pass is one claim and the rounds it started, counted when the last of them ends; passes overlap, and under load there are more of them, each with fewer rounds |
| `pandokos.events.destinations` with `pandokos.destination.state=failing` | not zero for long | Receivers that fail |

`pandokos.events.deliveries` by outcome and `pandokos.events.delivery.duration` show what failures are made of.
The log lines are `event relay ready`, `event relay failing`, `event relay recovered`, `event deliveries failing`,
`event retention applied` and `event retention failing` ([log reference](../reference/logs.md#events)); none names
a tenant, a destination or a URL. What happens when the receiver or a worker fails is in the
[failure reference](../reference/failure-behaviour.md).

A tenant sees its own side in `event-destination get` (`failures`, `last_error`, `dead_letters`,
`expired_events`); it cannot see another tenant's, and the operator cannot read a tenant's events.

## 11. The cost on the ledger

The event doubles the rows of a ledger batch and adds one row lock per batch. The sprint measured it with the
test of the repository (`TestOutboxWriteCost`, T-1050): batches of 500 records written through the statement of
the ledger writer on a development machine, the median of the runs.

| | Median of a batch of 500 records |
|---|---|
| Without the trigger | 108.7 ms |
| With the trigger | 145.5 ms |
| Ratio | 1.34 |

The test fails above three times the cost without the trigger. `make bench` runs `BenchmarkLedgerBatchOutbox`
(it needs `make db-up`); the figures depend on the machine, so run it on yours before relying on them. The lock is
held for the one statement of the batch and is per tenant. Writers of one tenant take turns on it: in batches of 500
records one writer stored 5,200 a second, four 10,200 and eight 10,600; with a destination 4,900, 8,000 and 8,500
([performance guide](performance.md#6-large-data), experiment `one-tenant-writers`). The retention of a log of one million
events removed half of it in 3.1 s; a log of ten million was not measured.

## 12. Limits of this version

- No platform webhook, no destination kind other than a webhook, no batching of events in one request, no
  automatic disabling of a failing destination.
- Slow receivers share the slots with the others: with as many of them as `events.relay.workers`, over all the workers,
  every destination waits for its turn, a round of up to 10 seconds and one delivery timeout for each slow one before
  it, divided by the slots. Raise `events.relay.workers` or run more workers when `pandokos.events.lag` grows.
- A claim gives the destination claimed longest ago first, and passes over those that have nothing to receive until it
  has found enough. It reads the destinations of one tenant after the other, so when few have events its cost grows with the
  number of tenants that have a destination: with none to deliver to among 10,000 destinations it took 0.62 s of the CPU of
  the database when each was of another tenant, and 0.10 s when they were of 1,250 tenants
  ([performance guide](performance.md#6-large-data)). While nothing is due each worker makes one claim in each
  `events.relay.interval` (1 s by default): with thousands of such tenants raise it, up to 1 minute, which
  a new event may then wait, and run no more workers than you need.
- A destination's signing secret is in no document: `apply` writes it once to a file with `--secrets-out`.

## The webhook of an organization

An organization has an event log of its own and **one** webhook (sprint 13.3, [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).
It receives the eight `io.pandokos.organization.*` types ([reference](../reference/events.md#2a-the-types-of-an-organization)): the
lifecycle of the organization's tenants (created, suspended, reactivated, deletion requested, cancelled and completed) and the
ceilings reached or exhausted, both those the organization set on its tenants and those the platform set on the organization. A
tenant's own events (usage, its limits) are not in it, and a tenant sees none of the organization's.

```
pandokos organization webhook set --organization acme-corp --url https://billing.example.com/pandokos --secret-out whsec.txt
pandokos organization webhook show --organization acme-corp
pandokos organization webhook rotate-secret --organization acme-corp --previous-valid-for 86400 --secret-out whsec.new
pandokos organization webhook delete --organization acme-corp
pandokos organization events export --organization acme-corp --after 0 --limit 500 --out events.ndjson
```

- **Permissions.** Reading the webhook and the export is `organization_event:read` (`organization-admin`, `organization-auditor`);
  changing the webhook is `organization_event:write`, held by `organization-admin` only. The platform reads nothing of an
  organization's log or webhook. Writes are `409 upgrade_pending` until `pandokos upgrade complete`, because the secret is sealed
  under the organization's key.
- **The address** passes the checks of section 5 at registration and at every delivery. `localhost` and `*.localhost` are refused at
  registration unless the operator lists them in `events.webhook.private_hosts`. It is readable by every holder of
  `organization_event:read` and appears in the audit log by host only: put no secret in it.
- **The secret** (`whsec_…`) is generated by Pandokos and **shown once**, by the first `set` and by each `rotate-secret`. It is
  sealed under the organization's key, never returned again and never in the audit log, the logs, a metric or an export;
  save it from the answer (`--secret-out` writes it to a new file of mode 0600). Verification and rotation are as in section 5:
  the previous secret keeps signing, beside the new one, for `--previous-valid-for` (24 h by default, at most 7 days). When
  the organization's key rotates, the worker seals the secret again under the new version, and a key version is not retired
  while it still seals one.
- **Delivery.** The worker delivers the events in order of their sequence number, one at a time, with the same request and the same
  retries as a destination (section 3). The envelope has `organizationid` and, for a tenant's event, `tenantid` and `tenantref`;
  `sequence` is the position in the organization's log. After `events.delivery.max_attempts` failed attempts the event at the head is
  **skipped**: delivery moves on to the next one, the webhook's `skipped_events` and `last_skipped_seq` grow, the worker logs
  `organization event skipped` and M82 (`pandokos_organization_events_total{outcome="skipped"}`) counts it. **A skipped event is not
  delivered again.** There are no dead letters, no replay, no rewind, no test request and no filter by type.
- **A slow webhook** occupies its own slot only, as a tenant's destination does (section 3): the same number of slots, apart from
  theirs, one request at a time, and requests for 10 seconds in a round.
- **Recovery is the export.** `organization events export --after <last_skipped_seq - 1>` (or `GET …/events/export?after=N`) returns
  the events the log still holds with a greater sequence, oldest first, one CloudEvents document per line (at most 1000 per call;
  ask again with the `sequence` of the last line). A receiver that was down for longer than `events.retention` has lost what the
  retention removed; check `show` after an outage: `failures`, `failing_since`, `next_attempt_at`, `last_error`, `last_status`,
  `skipped_events`. The export is audited (`organization_event.export`).
- **A secret the worker cannot open** (a key version this process does not hold, the key service not answering) is retried after a
  minute and signs nothing; it does not count towards a skip. Look for `organization webhook secret cannot be opened` and restore the
  key, or rotate the secret ([logs](../reference/logs.md#organization-webhook-secret-cannot-be-opened)).
- **What to watch.** M82 by outcome (`delivered`, `failed`, `skipped`; no organization label), and the log lines
  `organization webhook delivery failed`, `organization event skipped` and `organization event relay failing`
  ([logs](../reference/logs.md)). Events are kept for `events.retention`, as a tenant's. No configuration key is specific to the
  organization's webhook.

## After a restore, and after a lost key

A restore ([backup and restore guide](backup-and-restore.md), step 5.f) takes a tenant's log back to the backup:
the events recorded after it are gone. Before `serve` starts, run `deploy/postgres/advance-event-sequences.sql`:
it adds a large number to the last sequence of every stream, so that new events have numbers that were never
issued. A system that pulls with `event export --after N` and kept a cursor past the restored head then sees a
jump in the numbers and the new events. A destination's cursor is the backup's and is not moved, so the events
between the cursor and the backup are delivered again with identifiers the receiver has already seen: keep each
identifier once, as the example receiver does. Without the script new events take sequence numbers that were
already issued, with new identifiers, and such a puller is answered `200` with no events: reset its cursor to the
restored head.

When the key-encryption key is lost, the signing secrets sealed under it cannot be opened. The recovery script
(`deploy/postgres/recover-lost-kek.sql`) **disables** such a destination, keeping its URL, types and cursor, and
prints how many it disabled. To bring one back, its owner runs `pandokos event-destination rotate-secret`, gives
the receiver the new secret and enables it with `pandokos event-destination update --enabled`: the events the
log still holds ([retention](configuration.md)) are then delivered, signed with the new secret. Without the
script a destination in that state stays enabled and delivers nothing, and the relay logs `event relay failing`
with `cause: secret` at most once a minute.
