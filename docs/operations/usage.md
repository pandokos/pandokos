# Usage guide

Every authenticated request to the inference listener leaves one row in the usage ledger, the table
`usage_record`: who called, what was called, how it ended, how many tokens it used and what that
cost. A row holds no content: no prompt, no completion, no header value and no secret. This page
says when a row is written, what each column means, how tokens and cost are decided, how the writer
behaves and what to look for in the log. It applies from sprint 3.2; decisions:
[ADR 0010](../adr/0010-usage-extraction.md), [ADR 0013](../adr/0013-ledger-and-audit.md) and
[ADR 0039](../adr/0039-usage-record-admission-and-ledger-writer.md); sprint 3.3 adds the `anthropic` family
([ADR 0041](../adr/0041-anthropic-api-family.md)) and the list of records ([ADR 0043](../adr/0043-tenant-capability-check-and-usage-list.md)).

## 1. When a record is written

A request is **admitted** right after it authenticates, by taking a slot of the ledger buffer.
Every admitted request produces exactly one record, whatever its outcome: a refusal by policy, a
provider error, a cancellation by the caller, a timeout, a forced shutdown, an internal failure.
Three cases have no record:

- The request did not authenticate (no key, a key that cannot be verified). Nothing about an
  anonymous caller is stored, parsed or traced; the failure is logged and audited as before
  ([gateway guide](gateway.md), section 8).
- The buffer is full. The request is refused with `503 unavailable` and the log field
  `ledger: full`, before it costs anything.
- The tenant holds its share of the buffer, nine tenths. The request is refused with `429 rate_limited` and the
  log field `ledger: tenant_share`, before it costs anything. These two are the only authenticated requests
  without a record.

A tenant administrator reads its records with `pandokos usage list` (section 9); inspecting rows with SQL is the operator's alternative.

## 2. The columns

All text columns are format-checked by the database, so none can hold a body. Columns are listed by
group; the table is `pandokos.usage_record`.

**Attribution**

| Column | Meaning |
|---|---|
| `tenant_id` | the tenant of the key; part of the primary key and the row-level security policy |
| `id` | the record ID, a UUID version 7 made by the gateway (so that a batch written twice stores each row once) |
| `started_at` | when the request started, UTC; the partition key |
| `recorded_at` | when the row was committed, by the database |
| `request_id` | the value of `X-Pandokos-Request-Id`, 32 hexadecimal characters |
| `trace_id` | the trace ID of the request, 32 hexadecimal characters, empty when it has none |
| `principal_kind`, `principal_id` | who called: `service_account` (a virtual key) or `token` (a token of a trusted issuer), and the ID of the service account in both cases, so a report that groups by `principal_id` sees one service account whichever mechanism it used |
| `key_id` | the ID of the virtual key; for `token`, the ID of the subject mapping that let the subject act as the service account ([tokens guide](tokens.md)) |
| `certificate_bound` | for a request authenticated by a `token`: `true` when the token was bound to the client certificate of its connection and the binding was verified, `false` when it was not bound; empty (absent in the API and the export) for a key ([certificate-bound tokens guide](certificate-bound-tokens.md)). Nothing of the certificate is recorded |
| `credential_id` | the provider credential used; empty until a credential was chosen |
| `metadata` | the caller's metadata entries, section 5 |
| `metadata_dropped` | how many metadata entries were dropped |

**What was called**

| Column | Meaning |
|---|---|
| `provider`, `api_family` | the catalogue provider and its API family |
| `operation` | `chat.completions`, `responses`, `embeddings`, `messages` or `messages.count_tokens` |
| `endpoint` | the endpoint name; empty until it was chosen |
| `model` | the catalogue name of the model; empty until the model resolved |
| `model_id` | the catalogue ID of the model, when it resolved |
| `upstream_model` | the identifier the provider received |
| `stream` | whether a stream was asked for; empty until the body was read |
| `outcome` | how the request ended, section 3 |
| `error_code` | the Pandokos error code, when Pandokos raised one |
| `upstream_status` | the provider's status (100 to 599); empty when it did not answer or answered a status outside that range (the answer is still forwarded) |
| `ttfb_ms` | milliseconds from the start of the request to the first body byte from the provider; empty when no body byte arrived |
| `duration_ms` | milliseconds from the start to the end of the request |
| `request_bytes`, `response_bytes` | body bytes received from the caller and sent to the caller |

The caller's own `model` string is stored only once it has resolved to a catalogue model.

**Measured by the provider** (empty unless the source is `provider`)

| Column | Meaning |
|---|---|
| `input_source`, `output_source` | where each total comes from, section 4 |
| `input_tokens`, `output_tokens` | the provider's totals; input includes cached tokens and output includes reasoning tokens |
| `cache_read_tokens`, `cache_write_tokens`, `reasoning_tokens` | the provider's detail counts, when reported |
| `other_units` | other units the provider bills, as the family reports them (a flat map of numbers) |
| `provider_usage` | the integer members of the provider's `usage` object keyed by their path (`prompt_tokens`, `prompt_tokens_details.cached_tokens`): at most 32 entries, nothing but non-negative integers, so the provider cannot put text into the ledger |

**How limits treated the request**

| Column | Meaning |
|---|---|
| `limit_state` | `limited`: at least one rule matched and every matching limit was evaluated, whether the request was reserved against them or refused by one (429, or 409 `no_price`). `unlimited`: no rule of the platform, the tenant, the service account or the key matched the request for its provider and model. `unverified`: a matching limit could not be evaluated: the rules could not be read (503), or counters could not be loaded or reserved, so the request was refused (503) or, with `limits.on_store_failure: allow`, admitted without them. `not_evaluated`: the request ended before the limits were consulted (refused for its body, its model or a policy), or the gateway runs without a limiter. Empty (NULL): the row was written before sprint 5.3 ([limits guide](limits.md), section 15) |
| `protection` | how the personal data of the call were treated: `none` (the account has no policy), `protected`, `exempt_account`, `exempt_model` or `refused` ([protected calls](protected-calls.md)); empty (NULL) for a request that ended before that step and for a record written by an earlier release |
| `values_protected` | tokens written into the request; only of a protected call |
| `tokens_restored`, `tokens_not_restored` | distinct tokens of the answer that were put back and that were left in it; only of a protected call. Past 10,000 distinct tokens put back, each writing of a new one counts |
| `restoration_audited` | `false` when the audit row of a restoration could not be written (a stream already on its way), `true` when it was; empty when nothing was restored |

**Estimated by Pandokos** (empty unless the source is `estimated`)

| Column | Meaning |
|---|---|
| `estimated_input_tokens`, `estimated_output_tokens` | Pandokos's own estimate, section 4 |

Provider values and estimates never share a column; check constraints enforce it.

**Cost**

| Column | Meaning |
|---|---|
| `cost_status` | `known`, `unknown` or `none`, section 4 |
| `cost_reason` | when the status is `unknown`: `no_price`, `category_unpriced` or `inconsistent_usage` (also when the amount would not fit the column) |
| `cost` | the amount, exact (`numeric(38,18)`), in the currency of the price |
| `currency` | the three-letter code of the price version: the tenant's active currency when the request started (section 4) |
| `price_version_id` | the price version in force when the request started |
| `price_source` | which list `price_version_id` belongs to: `tenant` (a version of the tenant's own price list, table `tenant_price_version`) or `catalogue` (`price_version`); empty (NULL) when no price was used and in records written before sprint 5.4 |
| `cost_fallbacks` | the usage categories that were priced at a fallback rate |

No column except `tenant_id` is a foreign key: a record outlives the key, the credential, the model
and the price it names.

## 3. Outcomes

`outcome` takes the first value that applies:

| Outcome | When |
|---|---|
| `rejected_limit` | Pandokos refused the request because a limit was reached or a budget could not be applied: `error_code` `rate_limited`, `quota_exceeded` or `no_price`. Such a row carries no usage and no cost (cost status `none`), no credential, and counts as no consumption ([limits guide](limits.md)) |
| `rejected_policy` | Pandokos refused the request: `tenant_suspended`, `forbidden`, `model_not_allowed`, `endpoint_not_supported`, `no_credential`, `invalid_request`, `request_too_large` |
| `timeout` | `request_timeout`, `upstream_timeout`, or `limits.max_request_duration` passed after the provider's headers |
| `upstream_error` | `upstream_unreachable`, the provider cut its answer, or the provider answered 4xx or 5xx (`upstream_status` says which) |
| `internal_error` | `unavailable` while resolving the model, the limit rules or the credential, or `internal` |
| `cancelled` | the caller went away before it was sent the whole answer, or the server was forced down at shutdown before then; a caller that goes away after the answer was written completely does not change the outcome |
| `ok` | everything else |

A `rejected_limit` row is written for every request refused in step 7b, since sprint 5.1; it holds the
model fields (the model check had passed) and no usage and no cost. Its `error_code` is `rate_limited`
(requests, tokens, concurrency), `quota_exceeded` (a quota or budget of a day or month) or `no_price`
(sprint 5.2).

**Which records the limits count.** A quota or budget counts the records that carry a credential ID, that
is the requests whose credential was opened, with the input plus output tokens of the record
(provider figures, else the estimate) and its cost when known. A `rejected_limit` or `rejected_policy`
row has no credential ID and counts nothing; a request that the provider answered with an error counts
as one request without tokens. The limiter and the ledger use the same definition, so a total over
`started_at` in a period equals the counter ([limits guide](limits.md), section 11). The
request log line keeps its own, finer vocabulary (`client_cancelled`, `shutdown_aborted`, ...); the
ledger's `cancelled` covers both.

## 4. Sources, estimates and cost

Each of the two totals has a source:

| Source | Meaning |
|---|---|
| `provider` | the provider's own figure, read from its answer |
| `estimated` | Pandokos's estimate |
| `none` | no figure |

What was recorded depends on what happened:

| What happened | Input | Output |
|---|---|---|
| Not forwarded (refused before the provider was called, or cancelled before the whole request was sent) | `none` | `none` |
| The whole request was sent, and the caller went away before the provider answered | `estimated` | `estimated`: the output reserved for the request, with a cap when the model has no `max_output_tokens`, or 0 when the answer would be streamed |
| Forwarded and no answer (connection error, refusal by the egress guard, timeout before the headers), a redirect, or a status that is not 2xx | `none` | `none` |
| 2xx and usage was read | `provider` | `provider` |
| 2xx, and the caller went away before the end of an answer that is not streamed | `estimated` | `estimated`: the same, or the size of what was received when that is more |
| 2xx and no usage was read: the provider sent none, the stream was cut, cancelled or timed out, or the reader gave up | `estimated` | `estimated` |

The cap is `limits.default_output_tokens` for each choice. Set `max_output_tokens` on every model, so that the output recorded for a
call that its caller left is the one that was reserved ([limits guide](limits.md#7-how-a-request-ends)).

The record of a stream that its caller left in the middle holds what was seen of it. What the provider made and had not
sent, hidden reasoning among it, or made after Pandokos closed the request, is in no record, and the provider's invoice can
be higher by it. Many `cancelled` streams with little output for one key are worth a look; a limit on requests bounds them
([limits guide](limits.md#7-how-a-request-ends)).

The two sides can have different sources. When an `anthropic` stream ends after `message_start` (cut, cancelled or failed) the record keeps the provider's input figures (`input_source` is `provider`) and an estimated output (`output_source` is `estimated`); the cost is then computed from the provider's input side and the estimated output. The log line has `usage_output_source` only when the two sources differ, and the provider span has `pandokos.usage.output_source` always. An operation without usage, `messages.count_tokens`, is recorded with both sources `none` and `cost_status` `none`: counting tokens consumes nothing.

A status that is not 2xx is recorded without usage: a refused request generated nothing Pandokos
observed, and a provider does not bill it. Failed provider calls therefore show no consumption.

A caller whose own timeout is shorter than the provider's answer leaves such a `cancelled` record with estimated figures
for each attempt, those of an SDK's retries included ([limits guide](limits.md#7-how-a-request-ends)). The records have no
`upstream_status` and no `ttfb_ms`, unless the provider sends its header early: many of them for one provider say that it answers slower than its callers wait.

**Anthropic normalization.** Totals are inclusive: `input_tokens` is the provider's `input_tokens` plus `cache_creation_input_tokens` plus `cache_read_input_tokens`; the cache read and write figures are kept apart; `output_tokens` includes thinking, as the provider counts it; the 1-hour cache write (`cache_creation.ephemeral_1h_input_tokens`) is priced as `cache_write_1h`; `server_tool_use.web_search_requests` is kept in `other_units` and is not priced. In a stream `message_start` reports the input side and each `message_delta` replaces the members it carries (cumulative counts). A negative or non-integer count makes the usage unusable and the request is estimated. `usage.iterations` is not read: a request that would be served by another model
is refused (see [What the provider does on the caller's word](gateway.md#3b-what-the-provider-does-on-the-callers-word)).

**The estimates are coarse by design** (no tokenizer; ADR 0010). For the `openai` and `anthropic` families: input is
the request body size in bytes divided by four, rounded up; output is, for a stream, the larger of the number of its
content events and the bytes of their text divided by four, and, for a plain answer, the response body size divided by
four (0 for `embeddings`). The text is what the model wrote: content, refusal, reasoning and the arguments of tools. The estimates are stored in their own columns and marked `estimated`. Use them to see that
something was used and roughly how much, never to bill.

**Cost** is computed when the request ends, from the price version in force when it started and the
provider's usage (or the estimate, when that is all there is):

| `cost_status` | When |
|---|---|
| `known` | the price covers the usage |
| `unknown` | usage exists and could not be priced; `cost_reason` is `no_price` (no price for the model in the tenant's active currency), `category_unpriced` or `inconsistent_usage` |
| `none` | both sources are `none` |

Amounts are exact, in the currency of the price version, and never converted. The price is chosen by the tenant's active currency: the model's version in force in the tenant's own list in that currency, else the catalogue's version in force when it is in that currency, else none ([catalogue guide](catalogue.md), section 7). **Under BYOK the cost
is informational**: the tenant pays the provider with its own credential, and the figure is what the
catalogue's prices say the call would cost.

**Reproducing a cost.** A record names the price it used: `price_version_id` and `price_source`. For `catalogue`, `pandokos price list MODEL` shows the version and its rates (a platform administrator); for `tenant`, `pandokos price-list get --tenant T ID` shows it (a tenant administrator), replaced versions included. The cost is the sum, over the usage categories of the record, of units times rate divided by a million, with the tiers and fallbacks of the [catalogue guide](catalogue.md), section 4. A request is priced with one version and one currency from its estimate to its settlement.

## 5. Caller metadata

A caller attaches labels to a request with headers named `X-Pandokos-Metadata-<key>`, read after
authentication and stored in `metadata`:

| Rule | Value |
|---|---|
| Key | the rest of the header name, lower-cased; `[a-z0-9][a-z0-9_-]{0,31}`, up to 32 characters |
| Value | one value per key; 1 to 128 bytes of printable ASCII, surrounding spaces trimmed |
| Count | at most 8 entries, taken in ascending key order |

An entry that breaks a rule (a bad key, an empty or bad value, two values for one key, a ninth key)
is dropped and counted; the request proceeds. The count is stored in `metadata_dropped` and, when
not zero, returned in the response header `X-Pandokos-Metadata-Dropped` and logged as
`metadata_dropped`; the count stops at 1000. Metadata is never forwarded to a provider, never logged, never put on a span,
and no decision reads it.

For an account with a policy of pseudonymization, a call that ends before it is protected records no metadata and
counts it as dropped ([protected model calls](protected-calls.md#7-what-does-not-work)).

**Metadata is stored exactly as sent.** It is the caller's to keep free of personal data and of
content. Use opaque identifiers (an order number, a team code), not names, addresses or text.

## 6. The writer

One goroutine batches records and writes them to the database with the gateway role, which holds
`INSERT` on the table and nothing else.

- **Batching.** A record waits at most `ledger.flush_interval` (default 50 ms) for company, or until
  `ledger.batch_size` (500) records wait. Records are grouped by tenant and each group is inserted
  in one transaction of that tenant, in one round trip (two on a connection that was idle for more
  than a second, which is checked before it is used). The insert ignores conflicts: a batch that is sent twice (a
  commit whose answer was lost) stores each row once.
- **Tenants at once.** The groups of a batch are written by up to four at the same time, and by no
  more than half of the gateway pool (`database.gateway.max_connections`, default 10), so that calls
  find a connection while the writer waits: two at a time with a pool of 4, one with a pool of 2 or
  3. A pool of 1 leaves nothing: calls and writer take turns. A batch ends before the next begins. When one
  group cannot reach the database no other group of the batch is started; those under way end,
  and what they committed is not sent again.
- **A locked tenant.** An insert waits at most half a second for a lock. When another transaction holds the row of the tenant
  for longer, the records of that tenant are set aside in their order, those that arrive meanwhile behind them, and tried again
  after 100 ms, then at growing waits of up to 5 s; the other tenants are written as before. The database is not
  taken for unavailable. The slots of these records stay taken, so a tenant that is locked for long reaches its share and gets
  `429 rate_limited`, and the others go on. Each record is written once when the lock ends, or is refused with
  `usage record rejected` when the tenant is no longer there. The release of an [organization's move](organization-move.md) holds
  its tenants in this way; so does any long transaction of an operator on the row of a tenant or of its event stream.
- **The buffer.** `ledger.buffer_size` (default 10 000) counts slots. A slot is taken at admission
  and freed when the row is committed, so the records of admitted requests always fit and memory
  is bounded. **It is also the number of requests an instance admits at once**: size it above the
  concurrency you expect (streams last as long as the generation) and above the writes that can
  pile up while the database is briefly away. At the default each instance admits 10 000
  simultaneous requests.
- **The share of a tenant.** One tenant holds at most nine tenths of the slots of an instance (9 000 at the default), in
  flight and waiting to be written together; the last tenth is always for the others. The share is of a tenant and not of an
  organization: two tenants of one organization can fill the buffer together. An installation with one tenant
  therefore admits nine tenths of `ledger.buffer_size`: set the key a ninth higher than the requests in flight you want.
- **The four keys.** `ledger.flush_interval`, `ledger.batch_size`, `ledger.buffer_size` and
  `ledger.shutdown_flush_timeout` (default 10 s); see the [configuration reference](configuration.md).
- **The loss window.** Records are in memory until written. A process that is killed (SIGKILL, power
  loss, a second signal at shutdown) loses the records in memory: at most `ledger.buffer_size`,
  normally those of the last `ledger.flush_interval`. A clean stop writes them first (section 8).
- **Database away.** Writes that fail because the database is unavailable stay queued in order and
  are retried with a growing wait (100 ms up to 5 s). Requests continue while slots are free; when
  they are all taken, step 3a refuses new requests and readiness fails.

**Readiness.** The health check `ledger` fails with `ledger: buffer full` from the moment a request
is refused for lack of a slot until the slots in use fall to half of the buffer. While it fails,
`/readyz` answers 503: the instance has stopped serving calls it cannot record, and a load balancer
should send traffic elsewhere. A refusal of a tenant that holds its share does not make it fail: the instance serves the
others. Where one tenant has all the traffic, this check therefore does not take a saturated instance out of the balance; look at
`pandokos_ledger_admission_refused_total` and `pandokos_ledger_buffer_usage`. With the database away the checks `database-*` fail.

**Log lines of the writer**

| Message | Level | Meaning and what to do |
|---|---|---|
| `ledger write failing` | warn | the database refused or could not be reached; logged when the state begins and once a minute; records stay queued. Look at the `database-*` readiness checks and the database |
| `ledger write recovered` | info | writing works again |
| `ledger records held` | warn | a tenant has been locked by another transaction for 5 seconds or more; once a minute while it lasts, with the number of tenants and of records that wait. The others are written. Look for the transaction in `pg_locks` and `pg_stat_activity` |
| `ledger records released` | info | no tenant waits for a lock any more |
| `usage record rejected` | error | one record was refused and dropped; the others are not held up. Either the table refused it (fields: `request_id`, SQLSTATE and constraint name), or the check in Go (`Validate`) refused it before it was sent (fields: `error` naming the column, and `request_id` unless that is the column that failed). The line holds nothing else of the record ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)). The gateway saturates what the caller or the provider can make too large, so this should not happen: it means a bug, or the checks in Go and the table disagree. Report it with the line. States of a busy database (serialization failure, deadlock, read-only transaction) and a wait for a lock that ends are not rejections: the records stay queued and the writer retries |
| `usage partitions not ensured` | warn | creating the monthly partitions failed (at start, which carries on, or in the hourly job); fields `error_class` and `sqlstate`. Rows still go to the default partition; look at the worker role and the database |
| `usage record not written` | error | a record that arrived after the writer had closed; the line holds nothing of it. It is lost, like the records counted by `ledger closed with records lost` |
| `ledger closed with records lost` | error | the writer's shutdown deadline ended with records still in memory: `unwritten` gives their number, `missing` the requests admitted that never recorded. Those records are lost: Pandokos does not rebuild them ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)). Give the container the stop grace period of section 8 |
| `usage record without admission` | error | a handler recorded without having been admitted; once per start; report it |

## 7. Partitions

`usage_record` is partitioned by calendar month (UTC) on `started_at`. Partitions are named
`usage_record_yYYYYmMM` (for example `usage_record_y2026m11`), plus `usage_record_default`.

- `serve` creates the partitions of the month before the current one and the three months after it
  when it starts, and again every hour, with the worker role through the function
  `ensure_usage_partitions`; the log line is `usage partitions created` with the count, when not
  zero. A failure at start is a warning, not fatal.
- A row whose month has no partition lands in the **default partition** instead of being refused. It
  is expected to stay empty. When it is not, `serve` warns once per start with `usage records in
  the default partition`: the hourly job is not running or fell behind. Rows in the default
  partition stay readable and counted like any other (the rollup and the reports read them) and are
  removed by retention with their month.
- **Retention.** The worker keeps the current UTC month and the `retention.usage_months` full months before
  it: 24 by default, 2 to 120. With `0` no partition is ever dropped and no record is removed. It runs at start, after the partitions are ensured, and then every hour, and
  drops each monthly partition that ends at or before the cut (`DROP TABLE`, under the advisory lock of
  `ensure_usage_partitions`), removes the rollup rows and the default-partition rows of each tenant
  before the cut (the partitions first: when that fails the tenants' pass is skipped and tried again at
  the next run, so the rollup of a month never goes before its ledger), and records `usage.retention` in the platform's log and in each tenant's log. It is
  one installation-wide setting, not per tenant. The limit events of the same months are removed by another job of the worker. Only the two retention functions of migration 0015
  delete from the ledger ([database guide](database.md#20-grants-of-migration-0015)); a removal cannot
  be undone, take a backup or an export first. Check the clock of the database, which decides what is old: while it differs
  from the worker's by more than a day nothing is removed ([audit guide](audit.md#6-retention-of-the-logs)). Log lines: `retention ready`, `retention applied`,
  `retention failing` ([log reference](../reference/logs.md)).
- Partitions carry forced row-level security and no grants of their own: reach rows through
  `pandokos.usage_record`.

## 8. Shutdown

After the drain (`shutdown.drain_timeout`), requests still running are cancelled and `serve` waits
up to 5 s for them to record; the writer then stops admitting, writes every queued record
and the late records of the requests just cancelled, under its own deadline
`ledger.shutdown_flush_timeout`. Records it cannot write by then are lost, and one last line,
`ledger closed with records lost`, gives their count. Give the container at least
`shutdown.drain_timeout + 5 s + ledger.shutdown_flush_timeout` plus a few seconds to stop; see the
[container guide](container.md).

## 9. Inspecting rows

A tenant administrator lists the tenant's records, newest first, through the administration API
(`listUsageRecords`, permission `usage:read`, held by `tenant-admin`) or the CLI:

```sh
pandokos usage list --tenant demo [--from 2026-11-19T00:00:00Z] [--to 2026-11-20T00:00:00Z] [--provider anthropic] \
    [--limit-state limited|unlimited|unverified|not_evaluated]
```

`to` defaults to now and `from` to 24 hours before `to`; the window is at most 31 days and `from`
must be before `to` (otherwise `invalid_request` on `from`). The records are those with
`from` <= `started_at` < `to`. Pages hold 1 to 200 records (default 50); the cursor carries the
resolved window and the filter (so a list without `to` pages over the window of its first page),
and a cursor used with an explicit `from`, `to` or `provider` that differs from them is
`invalid_request` on `cursor`. `limit_state` filters on one of the four values (the cursor carries it too); a
record written before sprint 5.3 has none and shows an empty string. The
list is read as the admin role under the tenant's row-level security policy and is not audited. In
the answer `other_units` and `provider_usage` are arrays of `{name, value}` sorted by name, `metadata` is an
array of `{key, value}` (the caller's own labels), a token figure is 0 when its source is not
`provider`, an estimate is 0 when its source is not `estimated`, `cost` is `null` unless
`cost_status` is `known`, and a text column that is absent is the empty string. A record never holds
content, so the list returns none.

The operator can also read the table with SQL. Row-level security is forced, so even the
owner sees no row without a tenant. As the database owner, set the tenant in a transaction:

```sql
BEGIN;
SELECT set_config('app.tenant_id', '<tenant uuid>', true);
SELECT started_at, operation, model, outcome, input_source, input_tokens, estimated_input_tokens,
       output_tokens, estimated_output_tokens, cost_status, cost, currency
  FROM pandokos.usage_record
 ORDER BY started_at DESC
 LIMIT 20;
COMMIT;
```

A superuser sees every row and bypasses the policy; that access belongs to the infrastructure
operator, outside the boundary the product enforces. The admin and worker roles hold `SELECT` under
the same policy; the gateway role cannot read a row it wrote.

To follow one request, search the log for its `request_id` (the tenant has it: it is the response
header `X-Pandokos-Request-Id` and a column of its usage records), and the ledger by
`(tenant_id, request_id)`, which is indexed.

## 10. Who reads usage

The usage records, the limit events and the price lists of a tenant are **the tenant's**
([ADR 0054](../adr/0054-usage-data-is-the-tenants.md)):

- Through the product only the tenant reads them: `usage:read` (`pandokos usage list`), `limit:read`
  (`limit events`) and `price_list:read`, all tenant-scoped permissions of `tenant-admin`. No platform
  role reads usage, limit events or prices of a tenant, no platform operation returns them and no
  platform role is a usage viewer ([permissions](../reference/permissions.md)). In the database the
  platform scope, the organization scope and a session without a scope see no row of these tables.
- **From v0.5 each level above reads the totals of the level directly below it, and nothing further down**
  ([section 17](#17-totals-by-level), [ADR 0093](../adr/0093-usage-totals-by-level.md)): an organization reads, per tenant,
  provider, model, currency and period, the requests, the token sums and the cost of its tenants; the platform reads the same per
  organization and nothing per tenant. **For an organization with one tenant the totals are that tenant's.** A tenant reads which organization it belongs to and that the organization reads its
  totals (`pandokos whoami`, `GET /v1/me`).
- What the platform sees besides are operational indicators of the installation (requests, errors, latency,
  saturation) with no tenant and no cost, and the ceilings it set, not what was counted against them.
- **What the operator's logs and traces carry.** Nothing of the tenant
  ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)): no tenant, caller, key,
  model, credential, size, usage source, token count, cost, currency, metadata count or limit rule.
  The log is not a copy of the ledger: no line of the ledger writer holds a row, and a record that
  cannot be written is counted, not logged. The request line and the spans hold what the operator
  needs to run the installation (route, status, outcome, error code, provider, endpoint, durations,
  trace ID); the operator reaches one request by the `request_id` the tenant gives. No setting brings
  tenant data back into logs or traces.
- **The limit.** Row-level security separates tenants from each other and from the platform roles of
  the product. It does not protect a tenant's data from whoever administers the database, the hosts or
  the backups: the owner role, a superuser or a backup reads every table (issue #33, [security
  model](../architecture/security-model.md)).

## 11. Reports

A tenant's usage viewer reads aggregates of the ledger, not rows, with `getUsageReport` (permission
`usage:read`) or the CLI ([administration API](../reference/admin-api.md)):

```sh
pandokos usage report --tenant demo --month 2026-10 --group-by provider,model
pandokos usage report --tenant demo --from 2026-11-01 --to 2026-11-15 --period day --group-by caller
```

- **Window.** `from` and `to` are a civil date (the start of that day in the tenant's calendar) or an
  RFC 3339 instant; by default the start of the current month of the tenant up to now. At most 400
  days, `from` before `to`. `--month YYYY-MM` sets both.
- **Periods** (`period`: `day`, `month` (default) or `total`) are the tenant's days and months in the
  zone in force at each instant, a pending change of zone included; the first and last group are
  clipped to the window, and each row says its `period_start` and `period_end`.
- **Grouping** (`group_by`, a subset of `provider`, `model`, `caller`, `key`; default `model`).
  `caller` is the principal (kind and ID), `key` the virtual key ID. `provider` and `model` also
  filter, on the names as recorded.
- **Currencies and price sources are never added.** Every row is split by `currency` and
  `price_source` (`catalogue` or `tenant`); its `cost` is a decimal string, `null` when no record of
  the row has a known cost, and `cost_unknown` counts the records without one. Nothing is converted.
  Token sums keep the provider's figures and Pandokos's estimates apart.
- **`rejected_limit` is apart.** `requests` counts every request but those refused by a limit;
  `requests_ok` those that succeeded; `rejected_limit` the refusals, which have no usage and no cost.
- **At most 10 000 rows.** A larger report is `400 invalid_request` on `group_by`: narrow the window,
  the period or the grouping.
- The report is read in the tenant's session on the administration role and is not audited. **The
  platform reads no report of a tenant** (section 10).

**Usage against a limit rule.** `getLimitUsage` (`pandokos limit usage --tenant demo RULE`, permission
`usage:read`) answers for a daily or monthly rule of the tenant how much of the current period is
used: `used` (requests or tokens) or `used_amount` (cost in the rule's currency), the period's start
and end and `as_of`. It reads the ledger through the same code as the limit counters
(`limits.Sum`) and does **not** count requests still in flight, because the reservations are per
gateway instance ([ADR 0051](../adr/0051-period-counters-and-the-ledger.md)). A per-minute rule is
`409 invalid_state`: its window is shorter than any report.

## 12. Export

`exportUsageRecords` (`pandokos usage export --tenant demo --from T --to T --format ndjson|csv --out FILE`,
permission `usage:read`) streams the tenant's records of a window, oldest first by `(started_at, id)`.

- **Formats.** `ndjson` (default, `application/x-ndjson`): one JSON object per line with the schema of
  `listUsageRecords`, never altered. `csv` (`text/csv; charset=utf-8`): a header line, then one line per
  record; the columns are the members of the record in schema order, arrays and objects as their JSON
  text in one cell, costs as decimal strings. The response carries `Content-Disposition: attachment`.
- **The CSV guard.** A text cell whose first character is `=`, `+`, `-`, `@`, a tab or a carriage return
  is written with a leading `'` so that a spreadsheet does not read it as a formula (OWASP's advice).
  Numbers are not changed. Use NDJSON when the exact text matters.
- **The 31-day split.** A request covers at most 31 days (as the list). `pandokos usage export`
  splits a longer window into consecutive requests; with `--out` it writes `FILE.partial` and renames it
  when the last request ends, so an interrupted export leaves no file that looks complete.
- **Pages.** The server reads pages of 1000 records by key, each in its own transaction, and writes them
  as it reads; a record committed during the export behind the position it has passed is not in it, and
  none appears twice. Each page extends the write deadline by 60 s; an export is bounded to 15 minutes.
- **Aborted transfers.** An error before the first byte is the usual problem answer. After it the
  server aborts the connection, so a client sees an incomplete chunked transfer, never a truncated file
  that looks complete (`curl` reports an incomplete transfer), and logs `export aborted`
  ([log reference](../reference/logs.md)); `pandokos_exports_total{result="aborted"}` counts it
  ([metrics reference](../reference/metrics.md)). Retry the window.

- **The CLI's bounds.** `usage export`, `organization usage export` and `platform usage export` have no total time
  at the client. They give up when the server sends nothing for 90 seconds, and exit 1 with `error: the export is
  incomplete: CAUSE; FILE was not written` (`FILE.partial` is removed) or `…; standard output holds a part of it`.
  `CAUSE` is `the server sent nothing for 1m30s`, `the server closed the stream before its end`, or what the
  connection reported. When `usage export` has already written a part and a later window of the split is refused or
  cannot be asked for, it says the same, with that failure as `CAUSE`. A window that the server cannot send in 15 minutes is taken in narrower ones (`--from`,
  `--to`).

## 13. Rollup

Reports and the limit counters do not sum raw rows; the worker keeps a rollup per tenant
([ADR 0064](../adr/0064-usage-rollup-reports-and-exports.md)).

- **What it holds.** One row per UTC hour of the start and per caller, key, provider, model, model ID,
  currency, price source, outcome and whether a credential was opened, with the request count, the token
  sums as recorded and the sum and counts of costs. It holds no content, and it is derived: it can be
  rebuilt from the ledger.
- **The watermark.** One per tenant: every record whose `recorded_at` (the database's time at insert) is
  before it is in the rollup, none at or after it. The job runs every `reports.rollup_interval`
  (default 1 minute, 10 s to 1 h), in the tenant's session, and moves the watermark to one minute
  before the clock, at most seven days per transaction and at most 30 s per tenant per pass.
- **The one-minute delay.** The insert of a record ends within the writer's 5 s deadline, so a record
  recorded before `now - 1 minute` is committed when the window is read: none is lost. A backlog written
  after an outage is added to its old hour when its window comes.
- **What happens when it stops.** Reads get slower, never wrong: the exact reader takes the rollup for
  whole hours that no period boundary cuts, **plus** the records of those hours recorded since the
  watermark, and the ledger for everything else, in one statement. The limit counters and the capability
  check read through the same reader. The log says `usage rollup failing` (at most once a minute) and,
  after the first pass that succeeds, `usage rollup recovered`; the gauge `pandokos.reports.rollup.lag`
  shows how far behind the slowest tenant is.
- **No just-in-time compilation.** The reports, the load of the limit counters and the rollup turn the
  `jit` of PostgreSQL off for their own transactions: over a year of partitions it takes far longer
  than the sums. The setting of the server is not touched.
- **Large ledgers.** Migration 0015 builds an index of the ledger by `(tenant_id, recorded_at)`;
  [build it beforehand](database.md#the-index-of-migration-0015-on-a-large-ledger) on a ledger of tens of
  millions of rows. Manual inserts into the ledger are not supported: a record written with an old
  `recorded_at` behind the watermark would not be in the rollup.

## 14. Metadata keys

By default a tenant accepts every caller metadata key of the format of section 5. A tenant can restrict
them to a list (0 to 64 keys, each of the key format): `pandokos metadata-keys set --tenant demo project team`
(permission `tenant_setting:write`), `get` (`usage:read`) and `clear` (back to every key); each call is
audited (`tenant.metadata_keys_set`, `tenant.metadata_keys_clear`), also one that sets the list it
already has. The gateway applies the list with
the tenant's catalogue view once the model is resolved: keys outside it count as dropped and appear in
`X-Pandokos-Metadata-Dropped` and `metadata_dropped`, and are not stored or forwarded. A request that ends
before the model is resolved records no metadata and counts every entry it had kept as dropped, because
the tenant's list is not known yet and storing a key the tenant may refuse is what the restriction
forbids ([PRV-03](../requirements/README.md)). A change reaches the gateways through
the tenant's catalogue notification (ADR 0030).

## 15. The ledger of a deleted tenant

When a tenant is deleted ([deletion guide](tenant-deletion.md)) its usage records are **kept**, not
removed, until the installation's retention removes them (`retention.usage_months`, 24 months by default; with `0`, never). A
batch step of the deletion replaces `principal_id` and `key_id` by pseudonyms (a UUID-shaped value made
with a salt that is destroyed at the end, equal for equal identifiers inside the tenant and not
recomputable) and `metadata` by `{}`. Every other column stays: times, provider, model, outcome, tokens,
cost, currency, `request_id`, `trace_id`, `credential_id` and `price_version_id`.

- **Nobody reads the kept ledger through the product.** The tenant has no identity left, and the platform
  reads no usage ([ADR 0054](../adr/0054-usage-data-is-the-tenants.md)); there is no operation, report or
  export for it. The rows are the operator's evidence at the database.
- **A tenant that wants its records exports them before the request** (`pandokos tenant-export`, the
  file `usage_records.ndjson`, [export guide](tenant-export.md)): a suspended tenant reads nothing.
- **Retention.** The monthly partitions of the ledger leave when `platform_retention` drops them; the
  third pass of the retention job (`deleted_tenant_retention`) removes a deleted tenant's rows of the
  default partition that are older than the cut. The removal is recorded in the platform's log
  (`tenant.records_retention`) with no usage figure.
- **The platform's records of a deletion hold no usage figure**: the completion record has no count of
  ledger records, limit events or rollup rows. The rollup and the retention of living tenants do not run
  for a tenant that is being deleted or deleted.
- **A closed tenant takes no new record.** From the start of the deletion the ledger refuses an insert for
  the tenant (`usage record rejected` with `constraint: tenant_open`); a request still in flight at that
  moment ends without a record. With the default grace period no request exists then, because the tenant
  has been suspended for days; with `tenant_deletion.grace_period` of `0` it can.

## 16. Events of usage

Every usage record the ledger writer inserts is also an event, `io.pandokos.usage.recorded.v1`, written by a
trigger of the table in the same statement: no record exists without its event, and none is produced for a
record the writer skipped as a duplicate. The event holds the record's quantities by token category, the
estimated cost with its status and currency, the price version, the principal and key IDs, the request and trace
IDs, `limit_state` and the caller's metadata, and **no content**. The event does not carry the protection columns. Tenants receive them by webhook or pull them
([events guide](events.md), [event reference](../reference/events.md)); events are kept for `events.retention`,
the ledger for `retention.usage_months`, so the ledger and its export stay the record. The event doubles the rows
of a ledger batch: the cost is measured and written in the [events guide](events.md#11-the-cost-on-the-ledger).

## 17. Totals by level

An organization and the platform read **totals**, never records ([ADR 0093](../adr/0093-usage-totals-by-level.md)):

| Level | Operation (CLI) | Permission | Rows |
|---|---|---|---|
| organization | `getOrganizationUsageReport`, `exportOrganizationUsage` (`organization usage report\|export`) | `organization_usage:read` | per tenant, period, provider, model, currency |
| platform | `getPlatformUsageReport`, `exportPlatformUsage` (`platform usage report\|export`) | `platform_usage:read` | per organization, period, provider, model, currency; **never a tenant**, but for an organization with one tenant the totals are that tenant's |

```sh
pandokos organization usage report --organization acme-corp --from 2026-12-01T00:00:00Z --to 2026-12-16T00:00:00Z --period day
pandokos platform usage export --from 2026-12-01T00:00:00Z --to 2026-12-16T00:00:00Z --period month --format csv --out totals.csv
```

- **Window and periods.** `from` and `to` are RFC 3339 instants on a whole hour, at most 400 days apart; the periods are `hour`, `day`
  (the default), `month` (all in UTC) or `total`. The tenants' own reports use the tenant's zone (section 11); totals by level do not.
- **Rows.** `period_start`, `provider`, `model`, `currency`, `billing_currency` (`true` when the currency is the organization's
  billing currency), `requests`, `input_tokens`, `output_tokens`, `cost` (a decimal string in `currency`) and `unpriced_requests`,
  with the tenant or the organization. **Nothing is converted or added across currencies**: a tenant whose active currency
  is not the billing currency appears on rows of its own currency with `billing_currency: false`.
- **`complete_until`.** The totals come from the hourly rollups, which the worker writes after the ledger. The report says up to
  when the totals are complete (the lowest watermark among the tenants read); totals after it may still change. Ask for a window that
  ends before it for a closing figure.
- **What they are not.** Not a record of the ledger, a principal, a key, a caller's metadata, a limit event or a price list of a
  tenant: the organization has no policy and no route for them (section 10). They are not metrics: operational telemetry carries no
  cost or token count per tenant or organization ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)).
- **Exports** are NDJSON (default) or CSV with the guard of section 12, streamed; each export is audited
  (`organization_usage.export` in the organization's log, `platform_usage.export` in the platform's), a report is not.
- **Cost of the platform's report.** The report sums the rollups of every tenant in the window and is dominated by that aggregation.
  Measured on the test rig with 2 000 tenants and 30 days of hourly rollups (1.44 million rows) it took about 5.5 s. For an
  installation of that size ask for a narrower window, a coarser `period` or one organization (`--organization`); the export
  streams. If an installation needs the whole at once, a daily rollup is the path, and it is not built yet.
- **Platform auditors read totals.** `platform-auditor` holds `platform_usage:read`, as it holds the read permissions of limits and the
  catalogue: cost totals per organization are the platform's own data. An organization's auditors and billing role read its totals
  (`organization_usage:read`).
