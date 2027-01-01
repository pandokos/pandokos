# Metrics reference

Every metric Pandokos exports, with its OpenTelemetry name, kind, unit, attributes and Prometheus name, and when it is recorded. How to export and scrape them is in the [telemetry guide](../operations/telemetry.md); the decisions are in [ADR 0062](../adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md).

## Version

The metrics follow the OpenTelemetry semantic conventions **1.41.0**, pinned by the import path `go.opentelemetry.io/otel/semconv/v1.41.0` and by the schema URL of the meter. Version 1.41.0 is the last that the Go semantic-convention packages ship with the GenAI conventions, which are in Development: names, units and attributes of `gen_ai.client.operation.duration`, `gen_ai.client.operation.time_to_first_chunk`, `gen_ai.client.token.usage` and `http.server.request.duration` come from that package. A change of version is a change of the import path and a line in the release notes. The instruments of the `pandokos.` namespace are the product's own.

The set is closed: 113 instruments, no others, and this page is checked against the code by a test. The `Id` column is the number the guide and the dashboards use.

## Instruments

Kinds: `H` histogram, `C` counter, `G` gauge, `OC` counter read at collection, `UD` counter that goes up and down (a gauge for Prometheus). An attribute followed by `?` is present only when it applies. Every value of an attribute comes from the closed lists below or from the platform's catalogue (the provider and model names); no value is a tenant, caller, key, request or trace.

| Name | Id | Kind | Unit | Attributes | Prometheus name | Recorded |
|---|---|---|---|---|---|---|
| `http.server.request.duration` | M1 | H | `s` | `http.request.method`, `url.scheme`, `http.response.status_code`?, `http.route`?, `error.type`? | `http_server_request_duration_seconds` | Every request of the inference listener except `/healthz` and `/readyz`, when the response ends. `error.type` is the status as text when it is 500 or more, or the outcome when no status was written. |
| `pandokos.gateway.requests` | M2 | C | `{request}` | `pandokos.outcome`, `pandokos.error_code`?, `pandokos.limit_state`, `gen_ai.provider.name`?, `pandokos.api_family`?, `gen_ai.operation.name`?, `gen_ai.request.model`? | `pandokos_gateway_requests_total` | Every request of the inference listener. Provider, API family and operation are set once the route matched; the model once the catalogue resolved it. |
| `gen_ai.client.operation.duration` | M3 | H | `s` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.request.model`, `error.type`? | `gen_ai_client_operation_duration_seconds` | Every call forwarded to a provider, from the call to the end of the response. `error.type` is the status (400 or more), `timeout`, `upstream_unreachable`, `upstream_aborted`, `cancelled` or `_OTHER`. |
| `gen_ai.client.operation.time_to_first_chunk` | M4 | H | `s` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.request.model` | `gen_ai_client_operation_time_to_first_chunk_seconds` | Streams only, from the call to the first chunk received. |
| `gen_ai.client.token.usage` | M5 | H | `{token}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.token.type`, `gen_ai.request.model` | `gen_ai_client_token_usage` | Once for the input and once for the output of a request, when the provider reported the counts. Estimated counts are not here. |
| `pandokos.gen_ai.client.estimated_tokens` | M6 | C | `{token}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.token.type`, `gen_ai.request.model` | `pandokos_gen_ai_client_estimated_tokens_total` | Once for each side of a request whose count was estimated by Pandokos because the provider gave none; the estimate is added. |
| `pandokos.gen_ai.client.cost` | M7 | C | `{cost}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.request.model`, `pandokos.currency` | `pandokos_gen_ai_client_cost_total` | The recorded cost of each request that has a known price, in the currency of the price. |
| `pandokos.gen_ai.client.cost_unknown` | M8 | C | `{request}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.request.model`, `pandokos.cost.reason` | `pandokos_gen_ai_client_cost_unknown_total` | Each request with usage whose cost could not be computed. |
| `pandokos.provider.rate_limited` | M9 | C | `{response}` | `gen_ai.provider.name`, `pandokos.credential.id` | `pandokos_provider_rate_limited_total` | Each answer of 429 from a provider. The one metric that names an identifier: the provider credential ID. |
| `pandokos.limits.refusals` | M10 | C | `{request}` | `pandokos.limit.code`, `pandokos.limit.metric`, `pandokos.limit.level`, `pandokos.limit.subject`, `pandokos.limit.scope` | `pandokos_limits_refusals_total` | Each request refused by a limit. The level is the one that set it: `platform` for a ceiling the platform set on the organization, `organization`, or `tenant`. The subject is its kind (`tenant`, `service_account`, `key`), never an ID. |
| `pandokos.limits.estimate_ratio` | M11 | H | `1` | `pandokos.limit.quantity` | `pandokos_limits_estimate_ratio` | For each request with an estimate: settled divided by reserved, per quantity, when something was reserved. |
| `pandokos.ledger.records` | M12 | OC | `{record}` | `pandokos.result` | `pandokos_ledger_records_total` | Read at collection: usage records written, rejected by the database, and lost at shutdown. |
| `pandokos.ledger.admission_refused` | M13 | OC | `{request}` | none | `pandokos_ledger_admission_refused_total` | Read at collection: requests the ledger refused because its buffer was full or because their tenant held its share of it. |
| `pandokos.ledger.buffer.usage` | M14 | G | `{record}` | `pandokos.ledger.state` | `pandokos_ledger_buffer_usage` | Read at collection: slots of the buffer in use and queued. |
| `pandokos.ledger.buffer.limit` | M15 | G | `{record}` | none | `pandokos_ledger_buffer_limit` | Read at collection: the size of the buffer (`ledger.buffer_size`). |
| `pandokos.egress.blocked` | M16 | OC | `{connection}` | `pandokos.egress.reason` | `pandokos_egress_blocked_total` | Read at collection: connections and URLs the egress guard refused. |
| `pandokos.authn.attempts` | M17 | OC | `{attempt}` | `pandokos.listener`, `pandokos.authn.kind`, `pandokos.authn.result`, `pandokos.authn.reason`?, `pandokos.authn.binding`? | `pandokos_authn_attempts_total` | Read at collection: authentication attempts by listener, credential kind, result and failure reason; an accepted token also carries `pandokos.authn.binding`, whether it was bound to a client certificate (`certificate`) or not (`none`), so that the share of unbound tokens can be read before a registration is made to require binding. Nothing else about a certificate is exported. |
| `pandokos.jwks.fetches` | M18 | OC | `{fetch}` | `pandokos.jwks.document`, `pandokos.result` | `pandokos_jwks_fetches_total` | Read at collection: fetches of the keys and the metadata of token issuers. `ok` or a failure class. |
| `pandokos.jwks.sources` | M19 | G | `{source}` | `pandokos.jwks.state` | `pandokos_jwks_sources` | Read at collection: issuer key sources by state. |
| `pandokos.jwks.staleness` | M20 | G | `s` | none | `pandokos_jwks_staleness_seconds` | Read at collection: the age of the oldest last success among stale sources; 0 when none is stale. |
| `pandokos.signin.attempts` | M21 | OC | `{attempt}` | `pandokos.signin.method`, `pandokos.result` | `pandokos_signin_attempts_total` | Read at collection: sign-in attempts by method and result. |
| `pandokos.account.locks` | M22 | OC | `{lock}` | none | `pandokos_account_locks_total` | Read at collection: accounts locked after failed sign-ins. |
| `pandokos.sessions.open` | M23 | G | `{session}` | none | `pandokos_sessions_open` | The count of open sessions taken by the last purge round; empty until the first round has run. |
| `pandokos.password.hashes` | M24 | G | `{hash}` | `pandokos.password.state` | `pandokos_password_hashes` | Read at collection: password hash computations running and waiting for a slot. |
| `pandokos.idempotency.replays` | M25 | OC | `{request}` | none | `pandokos_idempotency_replays_total` | Read at collection: requests answered from a stored idempotent response. |
| `pandokos.authz.grants_refused` | M26 | OC | `{request}` | none | `pandokos_authz_grants_refused_total` | Read at collection: grants the authorization refused (the line `grant refused`). |
| `pandokos.support_actions.opened` | M27 | OC | `{action}` | none | `pandokos_support_actions_opened_total` | Read at collection: support actions opened. |
| `pandokos.support_actions.ended` | M28 | OC | `{action}` | `pandokos.support.cause` | `pandokos_support_actions_ended_total` | Read at collection: support actions ended, closed by the platform or ended by the tenant. |
| `pandokos.limits.reservations` | M29 | G | `{reservation}` | none | `pandokos_limits_reservations` | Read at collection: reservations outstanding in this instance. With the shared counter store, what this instance holds locally (the settles deferred during an outage and the reservations of its degraded mode), not what the store holds. |
| `pandokos.limits.counters` | M30 | G | `{counter}` | none | `pandokos_limits_counters` | Read at collection: counters held by this instance. With the shared counter store, what this instance holds locally (the counters of its degraded mode), not what the store holds. |
| `pandokos.limits.reservations_expired` | M31 | OC | `{reservation}` | none | `pandokos_limits_reservations_expired_total` | Read at collection: reservations that expired without being settled. With `limits.store.kind: memory` it must stay at zero; with the shared store an expiry is the normal result of a crashed instance, and growth with no instance crashed is the signal. |
| `pandokos.limits.reconciliations` | M32 | OC | `{run}` | `pandokos.result` | `pandokos_limits_reconciliations_total` | Read at collection: reconciliation runs, one per tenant reconciled. |
| `pandokos.limits.reconciliation.last_duration` | M33 | G | `s` | none | `pandokos_limits_reconciliation_last_duration_seconds` | Read at collection: the duration of the last reconciliation tick. |
| `pandokos.limits.cut_lag` | M34 | G | `s` | none | `pandokos_limits_cut_lag_seconds` | Read at collection: the time since the last cut of the reconciler; a value that keeps growing is an alert. With the shared store the cut follows the live instances, so a crashed instance shows here: it can reach twice the horizon before it is forgotten. |
| `pandokos.limits.events` | M35 | OC | `{event}` | `pandokos.result` | `pandokos_limits_events_total` | Read at collection: limit events recorded, dropped (the queue was full) or failed (the insert failed). |
| `pandokos.limits.rule_loads` | M36 | OC | `{load}` | `pandokos.result` | `pandokos_limits_rule_loads_total` | Read at collection: loads of the limit rules. |
| `pandokos.limits.admitted_unpriced` | M37 | OC | `{request}` | none | `pandokos_limits_admitted_unpriced_total` | Read at collection: requests admitted with an unknown estimated cost under `limits.on_unknown_price: allow`. |
| `pandokos.limits.unlimited_traffic` | M38 | OC | `{row}` | `pandokos.result` | `pandokos_limits_unlimited_traffic_total` | Read at collection: rows of the audit of traffic without limits. |
| `pandokos.telemetry.spans` | M39 | OC | `{span}` | `pandokos.telemetry.state` | `pandokos_telemetry_spans_total` | Read at collection: spans ended, exported and failed. Ended minus exported minus failed is what the queue dropped. |
| `pandokos.telemetry.export_failures` | M40 | OC | `{export}` | `pandokos.telemetry.signal`, `error.type` | `pandokos_telemetry_export_failures_total` | Read at collection: exports that failed, by signal and class. |
| `pandokos.log.redactions` | M41 | OC | `{value}` | none | `pandokos_log_redactions_total` | Read at collection: log values rewritten because they had the shape of a secret. Any non-zero value is a bug to report. |
| `pandokos.reports.rollups` | M42 | OC | `{run}` | `pandokos.result` | `pandokos_reports_rollups_total` | Read at collection: passes of the usage rollup, one per tenant, that succeeded or failed. |
| `pandokos.reports.rollup.lag` | M43 | G | `s` | none | `pandokos_reports_rollup_lag_seconds` | Read at collection: the largest time since the watermark among the tenants of the last pass; 0 before the first pass. |
| `pandokos.retention.removed` | M44 | OC | `{item}` | `pandokos.retention.kind` | `pandokos_retention_removed_total` | Read at collection: what retention removed, summed over tenants: usage partitions, usage records, rollup rows, audit events and platform audit events, and the usage records and audit events kept for deleted tenants. |
| `pandokos.retention.runs` | M45 | OC | `{run}` | `pandokos.result` | `pandokos_retention_runs_total` | Read at collection: runs of the retention job that succeeded or failed. |
| `pandokos.exports` | M46 | OC | `{export}` | `pandokos.export.kind`, `pandokos.result` | `pandokos_exports_total` | Read at collection: usage and audit exports, and the export of the log kept for a deleted tenant, that completed or were aborted after their first byte. |
| `pandokos.tenant_deletion.steps` | M47 | OC | `{step}` | `pandokos.deletion.step`, `pandokos.result` | `pandokos_tenant_deletion_steps_total` | Read at collection: steps of tenant deletions that ran or failed, summed over tenants. |
| `pandokos.tenant_deletion.open` | M48 | G | `{deletion}` | `pandokos.deletion.state` | `pandokos_tenant_deletion_open` | Refreshed at each tick of the deletion job: deletions not completed, scheduled or running. |
| `pandokos.vault.rewraps` | M49 | OC | `{key}` | `pandokos.result` | `pandokos_vault_rewraps_total` | Read at collection: data keys the re-wrap job re-wrapped under the active key-encryption key, or failed to. |
| `pandokos.vault.kek.versions` | M50 | G | `{version}` | `pandokos.kek.state` | `pandokos_vault_kek_versions` | Refreshed at each tick of the re-wrap job: key-encryption key versions by state. |
| `pandokos.vault.erasures.pending` | M51 | G | `{deletion}` | none | `pandokos_vault_erasures_pending` | Refreshed at each tick of the re-wrap job: completed deletions whose backups stay readable until a key version is retired. |
| `pandokos.events.deliveries` | M52 | OC | `{delivery}` | `pandokos.delivery.outcome` | `pandokos_events_deliveries_total` | Read at collection: requests sent to event destinations by outcome, replays and test requests included. |
| `pandokos.events.delivery.duration` | M53 | H | `s` | `pandokos.result` | `pandokos_events_delivery_duration_seconds` | Recorded as it happens: the time of one delivery request, ok for a 2xx answer, failed for anything else. |
| `pandokos.events.dead_letters` | M54 | OC | `{event}` | none | `pandokos_events_dead_letters_total` | Read at collection: events parked after too many attempts. |
| `pandokos.events.expired` | M55 | OC | `{event}` | none | `pandokos_events_expired_total` | Read at collection: events removed by retention before an enabled destination passed them. |
| `pandokos.events.destinations` | M56 | G | `{destination}` | `pandokos.destination.state` | `pandokos_events_destinations` | Refreshed once a minute by the relay: destinations by state; failing is a subset of enabled. |
| `pandokos.events.lag` | M57 | G | `s` | none | `pandokos_events_lag_seconds` | Refreshed once a minute by the relay: the age of the oldest event that an enabled destination has not settled; 0 when none. |
| `pandokos.events.relay.passes` | M58 | OC | `{pass}` | `pandokos.result` | `pandokos_events_relay_passes_total` | Read at collection: passes of the event relay that succeeded or failed. A pass is one claim and the rounds it started, counted when the last of them ends. |
| `pandokos.vault.provider.requests` | M59 | OC | `{request}` | `pandokos.kek.operation`, `pandokos.kek.outcome` | `pandokos_vault_provider_requests_total` | Read at collection: requests to the key service by operation and outcome; `refused` ones were not sent. Present only with a transit key provider. |
| `pandokos.vault.provider.request.duration` | M60 | H | `s` | `pandokos.kek.operation` | `pandokos_vault_provider_request_duration_seconds` | The time of one request that was sent to the key service. |
| `pandokos.vault.provider.up` | M61 | G | `{provider}` | none | `pandokos_vault_provider_up` | Read at collection: 1 while requests are sent to the key service, 0 while the refusal is in force. |
| `pandokos.vault.provider.token.ttl` | M62 | G | `s` | none | `pandokos_vault_provider_token_ttl_seconds` | Read at collection: what is left of the lifetime of the token of the key service; absent for a token without a lifetime. |
| `pandokos.limits.store.calls` | M63 | C | `{call}` | `pandokos.store.operation`, `pandokos.result` | `pandokos_limits_store_calls_total` | Recorded as it happens, with `limits.store.kind: valkey` only: each call to the counter store that was sent, by operation and result. A call that the open breaker refused is not sent and not counted. |
| `pandokos.limits.store.duration` | M64 | H | `s` | `pandokos.store.operation` | `pandokos_limits_store_duration_seconds` | Recorded as it happens: the time of each call to the counter store, the answer included, by operation. |
| `pandokos.limits.store.degraded` | M65 | G | `1` | none | `pandokos_limits_store_degraded_ratio` | Read at collection: 1 while the breaker towards the counter store is open and no request waits for it, else 0. |
| `pandokos.limits.store.mode_changes` | M66 | C | `{change}` | `pandokos.store.mode` | `pandokos_limits_store_mode_changes_total` | Recorded as it happens: each change of the mode towards the counter store, by the mode entered. At most one in two seconds. |
| `pandokos.limits.store.generation_changes` | M67 | C | `{change}` | none | `pandokos_limits_store_generation_changes_total` | Recorded as it happens: each time this instance found that the counter store had lost its data (the line `counter store restarted`). |
| `pandokos.limits.store.members` | M68 | G | `{instance}` | none | `pandokos_limits_store_members` | Read at collection: the live instances seen at the last heartbeat, this one included. |
| `pandokos.limits.store.clock_skew` | M69 | G | `s` | none | `pandokos_limits_store_clock_skew_seconds` | Read at collection: this instance's clock minus the counter store's, as the last heartbeat estimated it; the error is at most half that heartbeat's round trip. Above 2 seconds the instance warns; at 60 seconds or more it is not ready. Each of the two decisions changes only when the whole interval, estimate plus or minus half the round trip, is on one side of its threshold; otherwise it stays as it was (on first contact: no warning, ready). |
| `pandokos.limits.store.deferred` | M70 | C | `{settle}` | `pandokos.result` | `pandokos_limits_store_deferred_total` | Recorded as it happens: settles and releases deferred during an outage, sent at recovery or dropped (the queue was full, or the reservation had expired). |
| `pandokos.installation.settings_mismatch` | M71 | G | `{setting}` | none | `pandokos_installation_settings_mismatch` | Read at collection: the installation settings that differ from another live instance of the same counter store; 0 when they agree. |
| `pandokos.limits.load.duration` | M72 | H | `s` | `pandokos.load.result` | `pandokos_limits_load_duration_seconds` | Recorded as it happens, by a gateway without the worker role only: the wait of a request for a worker to load period counters through the counter store, by how it ended. A request that needs no load records nothing. |
| `pandokos.limits.load.served` | M73 | C | `{request}` | `pandokos.load.result` | `pandokos_limits_load_served_total` | Recorded as it happens, by a process with the worker role and `limits.store.kind: valkey`: each request taken from the queue of load requests, by how it ended. |
| `pandokos.limits.workers` | M74 | G | `{worker}` | none | `pandokos_limits_workers` | Read at collection, by every process that uses the counter store: the live workers seen at the last heartbeat, a worker that sees itself included. 0 while no worker is running (the line `no worker is running`). |
| `pandokos.database.schema.versions_ahead` | M75 | G | `{version}` | `pandokos.database.role` | `pandokos_database_schema_versions_ahead` | Read at collection, by every role: the schema versions the database has beyond the binary's, by the role of the connection; 0 when the database is not ahead. |
| `pandokos.cell.refusals` | M76 | C | `{refusal}` | `pandokos.cell.guard` | `pandokos_cell_refusals_total` | Recorded as it happens, by every role: each tenant the pin of a silo cell refused, by the place of the pin that refused it (`store`, `authn`, `admin` or `create`). Always zero in a pool cell. |
| `pandokos.cell.other_tenants` | M77 | G | `{tenant}` | none | `pandokos_cell_other_tenants` | Read at collection, by a process of a silo cell: the tenants and the organizations the database holds outside the pin (the pinned organization and its tenants, or the pinned tenant), in any state, at the last run of the job `cell-pin-check`. Absent in a pool cell and before the first count; above 0 the cell is not ready. |
| `pandokos.upgrade.pending` | M78 | G | `{upgrade}` | none | `pandokos_upgrade_pending` | Recorded at start and by a worker when its pass finds the upgrade complete: 1 while the schema is newer than the upgrade the operator declared complete with `pandokos upgrade complete`, 0 after. |
| `pandokos.vault.installation_data_keys` | M79 | G | `{key}` | none | `pandokos_vault_installation_data_keys` | Recorded by the worker at each pass of the re-wrap job: the data keys not yet wrapped by an organization key; it reaches 0 once the upgrade is complete and every data key is under the key of its organization. Absent before the first pass after completion. |
| `pandokos.organization.events` | M82 | C | `{event}` | `outcome` | `pandokos_organization_events_total` | Recorded as it happens by the worker that delivers the events of an organization to its webhook: `delivered` for an event the receiver accepted, `failed` for an attempt that did not succeed, `skipped` for an event the delivery gave up after the last attempt (`events.delivery.max_attempts`); the organization recovers it from the export. It carries no organization attribute. |
| `pandokos.vault.organization_keys_pending` | M83 | G | `{key}` | none | `pandokos_vault_organization_keys_pending` | Recorded by the worker at each pass of the re-wrap job: the live organization keys that are not in the form the configuration asks for (a transit key of the organization with `vault.kek.transit.organization_keys.enabled`, the installation's key without it). It reaches 0 once the pass has converted them; it is 0 with the setting off and no key left from when it was on. |
| `pandokos.broker.call.duration` | M84 | H | `s` | `http.request.method`, `pandokos.broker.outcome`, `pandokos.broker.status_class` | `pandokos_broker_call_duration_seconds` | Every brokered call, when it ends. The status class is the one of the answer of the external API, `none` when there was none. |
| `pandokos.broker.errors` | M85 | C | `{call}` | `pandokos.error.code` | `pandokos_broker_errors_total` | Each brokered call answered with an error of Pandokos. |
| `pandokos.broker.calls.active` | M86 | UD | `{call}` | none | `pandokos_broker_calls_active` | Brokered calls in flight: those that hold one of the `credential-broker.call.max_concurrent` places, of every tenant. |
| `pandokos.broker.echo_removed` | M87 | C | `{header}` | none | `pandokos_broker_echo_removed_total` | Each header of an answer of an external API removed because it held the credential. |
| `pandokos.broker.token.duration` | M88 | H | `s` | `pandokos.broker.grant`, `pandokos.broker.token.outcome` | `pandokos_broker_token_duration_seconds` | Each token request of a connection whose credential is renewed, when it ends. |
| `pandokos.broker.consents` | M89 | C | `{consent}` | `pandokos.broker.consent.outcome` | `pandokos_broker_consents_total` | Each return of a consent, when it ends; `invalid_request` is one whose state is not known. |
| `pandokos.recognizer.up` | M90 | G | `{recognizer}` | none | `pandokos_recognizer_up` | Read at collection: 1 when the last probe of the recognizer passed. Only a process with the role `gateway` or `admin` and `pseudonymization.recognizer.address` has it; the recognizer is no part of `/readyz`. |
| `pandokos.recognizer.requests` | M91 | C | `{request}` | `pandokos.recognizer.outcome` | `pandokos_recognizer_requests_total` | Each request that asks the recognizer to analyze texts, when it ends; the probes are not counted. |
| `pandokos.recognizer.duration` | M92 | H | `s` | `pandokos.recognizer.outcome` | `pandokos_recognizer_duration_seconds` | The time of each of those requests, a failed one included. |
| `pandokos.pseudonymization.requests` | M93 | C | `{request}` | `pandokos.pseudonymization.operation`, `pandokos.pseudonymization.outcome` | `pandokos_pseudonymization_requests_total` | Each operation of the direct API of pseudonymization (protect, restore, check, register, remove, erase, retire) that reaches the module, when it ends. Scopes and settings management is not counted, and neither is a request the administration API refuses before the module: a body it cannot read, a missing permission. |
| `pandokos.pseudonymization.duration` | M94 | H | `s` | `pandokos.pseudonymization.operation`, `pandokos.pseudonymization.outcome` | `pandokos_pseudonymization_duration_seconds` | The time of each of those operations, the recognizer's included. |
| `pandokos.pseudonymization.values` | M95 | C | `{value}` | `pandokos.pseudonymization.kind`, `pandokos.pseudonymization.value` | `pandokos_pseudonymization_values_total` | For each successful protect, the distinct values its answer holds: those the scope knew and those the call made. |
| `pandokos.pseudonymization.tokens` | M96 | C | `{token}` | `pandokos.pseudonymization.token` | `pandokos_pseudonymization_tokens_total` | For each restore: the tokens put back, each occurrence counted, and the different ones of each list of the answer (unknown, incomplete, near, nested). A refused strict restoration counts those lists and nothing restored. |
| `pandokos.pseudonymization.lock.wait` | M97 | H | `s` | none | `pandokos_pseudonymization_lock_wait_seconds` | Each wait of a request for the lock of a scope, or of the scopes of a group, a wait that failed included. |
| `pandokos.pseudonymization.retention.entries` | M98 | C | `{entry}` | none | `pandokos_pseudonymization_retention_entries_total` | Entries of the vault of pseudonymization removed by their retention: no call had used them for the configured days. |
| `pandokos.pseudonymization.findings` | M99 | C | `{finding}` | `pandokos.pseudonymization.stage` | `pandokos_pseudonymization_findings_total` | For each successful protect, the findings of its answer by stage: values the scope knew, custom patterns, terms and the recognizer; and the values an allow list left in clear. A finding counts for the stage that found it first; what only the search for the values of the call itself found, such as a word learnt in it, counts as known. |
| `pandokos.pseudonymization.mark` | `known`, `similar` |
| `pandokos.pseudonymization.verdict` | `name`, `misspelled`, `not_a_name` |
| `pandokos.pseudonymization.gateway.calls` | M100 | C | `{request}` | `pandokos.pseudonymization.gateway.state` | `pandokos_pseudonymization_gateway_calls_total` | Each call of the gateway that reaches protection, when it ends, by the state of its usage record. |
| `pandokos.pseudonymization.gateway.refusals` | M101 | C | `{request}` | `pandokos.pseudonymization.gateway.code`, `pandokos.pseudonymization.gateway.reason` | `pandokos_pseudonymization_gateway_refusals_total` | Each call that protection refused. |
| `pandokos.pseudonymization.gateway.protect.duration` | M102 | H | `s` | none | `pandokos_pseudonymization_gateway_protect_duration_seconds` | For each call that reaches protection, the time to decide its treatment and, for a protected one, to write its request. |
| `pandokos.pseudonymization.gateway.values` | M103 | C | `{token}` | none | `pandokos_pseudonymization_gateway_values_total` | For each protected call, the tokens written into its request. |
| `pandokos.pseudonymization.gateway.tokens` | M104 | C | `{token}` | `pandokos.pseudonymization.token` | `pandokos_pseudonymization_gateway_tokens_total` | For each protected call, the distinct tokens of its answer that were put back (`restored`) and that were left (`left`). |
| `pandokos.pseudonymization.gateway.restoration_records` | M105 | C | `{row}` | `pandokos.result` | `pandokos_pseudonymization_gateway_restoration_records_total` | Each protected call with a restoration to record, by whether its audit row was written. |
| `pandokos.pseudonymization.gateway.recognizer_cache` | M106 | C | `{text}` | `pandokos.result` | `pandokos_pseudonymization_gateway_recognizer_cache_total` | The texts of protected calls that the recognizer is to read: `hit` when its answer was remembered, `miss` when it is asked. |
| `pandokos.pseudonymization.gateway.held` | M107 | H | `By` | none | `pandokos_pseudonymization_gateway_held_bytes` | For each protected stream, the most bytes of documents it held at once. |
| `pandokos.pseudonymization.gateway.stream_errors` | M108 | C | `{stream}` | none | `pandokos_pseudonymization_gateway_stream_errors_total` | Each protected stream ended by the error event `restoration_failed` after it had begun. |
| `pandokos.pseudonymization.export.calls` | M109 | C | `{request}` | none | `pandokos_pseudonymization_export_calls_total` | Each protected call whose text the export destination of its tenant took. |
| `pandokos.pseudonymization.export.dropped` | M110 | C | `{request}` | `pandokos.pseudonymization.export.reason` | `pandokos_pseudonymization_export_dropped_total` | Each protected call whose text was to be exported and is lost: `full` (the queue was at a bound), `destination` (it did not take it, or had just failed), `settings` (the setting could not be read), `stopped` (the process stopped). |
| `pandokos.gateway.first_reads.refused` | M111 | OC | `{request}` | none | `pandokos_gateway_first_reads_refused_total` | Read at collection: calls answered `503 unavailable` before they read what was not cached of their key or tenant, because more such calls arrived than the database serves, and calls whose time ended while they waited for their turn ([ADR 0110](../adr/0110-a-turn-for-the-calls-that-read-what-is-not-cached.md)). |
| `pandokos.listener.certificate.expiry` | M112 | G | `s` | `pandokos.listener` | `pandokos_listener_certificate_expiry_seconds` | Read at collection: seconds until the certificate that a listener serves expires, negative after its end; absent for a listener in clear text. |
| `pandokos.listener.certificate.reloads` | M113 | OC | `{reload}` | `pandokos.listener`, `pandokos.result` | `pandokos_listener_certificate_reloads_total` | Read at collection: `ok`, the certificate of a listener was replaced by the one its changed files hold; `failed`, a look at changed files, once a minute, found no pair that is valid now, and the listener keeps the certificate it serves. Files that stay wrong are counted at every look. Absent for a listener in clear text. |
| `pandokos.issuers.authorities` | M114 | G | `{issuer}` | `pandokos.issuer.scope`, `pandokos.authority.state` | `pandokos_issuers_authorities` | Read at collection, counted once an hour by each worker: enabled token issuers with at least one authority for client certificates that ends within 30 days (`expiring`), and those with at least one that has ended or whose authorities cannot be read (`expired`). An issuer that has both is in both. Every worker reports the whole installation: take the maximum, not the sum. It names no issuer and no organization. Absent before the first count and in a process without the worker role. |
| `pandokos.pseudonymization.verdicts` | M115 | C | `{verdict}` | `pandokos.pseudonymization.mark`, `pandokos.pseudonymization.verdict` | `pandokos_pseudonymization_verdicts_total` | Each word that the recognizer was asked about, by why it was asked (`known`: a word the scope knows; `similar`: one slip from such a word) and what it was judged (`name`, `misspelled`, `not_a_name`). It names no tenant and no value. |

`target_info` (the resource of the process as labels, value 1) is added by the scrape endpoint and by the OTLP receiver of Prometheus.

The metrics named `gen_ai.*` and `http.server.*` are the conventional ones. Token usage holds only counts the provider reported; the counts Pandokos estimated are in `pandokos.gen_ai.client.estimated_tokens`, so that the sum of both is the whole. The model is the catalogue name of the resolved target, never the model name the caller sent or the one the provider answered with; the response model, the server address and the server port are not attributes of any metric.

## Prometheus names

Both ways out give the same names, so one dashboard serves both. The rule (rule R) is the translation that Prometheus applies to OTLP metrics with `translation_strategy: UnderscoreEscapingWithSuffixes`:

- Characters outside `[a-zA-Z0-9_:]` in a name or an attribute key become `_` (`gen_ai.request.model` is `gen_ai_request_model`).
- The unit `s` adds `_seconds`; a unit in braces (`{token}`, `{request}`) adds nothing, and the unit `1` adds `_ratio` on a gauge and nothing otherwise; the suffix is not added when the name already ends with it.
- Counters end in `_total`.
- Histograms are exposed as `_bucket`, `_sum` and `_count`.

## Buckets

| Set | Instruments | Boundaries |
|---|---|---|
| Durations | `http.server.request.duration`, `gen_ai.client.operation.duration`, `gen_ai.client.operation.time_to_first_chunk`, `pandokos.broker.call.duration`, `pandokos.broker.token.duration`, `pandokos.recognizer.duration`, `pandokos.pseudonymization.duration` | 0.01, 0.02, 0.04, 0.08, 0.16, 0.32, 0.64, 1.28, 2.56, 5.12, 10.24, 20.48, 40.96, 81.92 (seconds) |
| Token counts | `gen_ai.client.token.usage` | 1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864 |
| Counter store durations | `pandokos.limits.store.duration`, `pandokos.pseudonymization.lock.wait` | 0.0005, 0.001, 0.002, 0.004, 0.008, 0.016, 0.032, 0.064, 0.128, 0.256, 0.512, 1.024, 2.048 (seconds) |
| Load waits | `pandokos.limits.load.duration` | 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5 (seconds) |
| Ratios | `pandokos.limits.estimate_ratio` | 0.1, 0.25, 0.5, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 2, 4 |

The duration of the HTTP server uses the boundaries of the GenAI durations, not those of the HTTP conventions, which end at 10 seconds where an inference call can last a minute.

## Closed values

| Attribute | Values |
|---|---|
| `pandokos.outcome` | `ok`, `pandokos_error`, `client_error`, `client_cancelled`, `shutdown_aborted`, `timeout`, `upstream_aborted` |
| `pandokos.error_code` | the error codes of the API ([ADR 0020](../adr/0020-error-contract.md)) |
| `pandokos.limit_state` | `not_evaluated`, `unlimited`, `limited`, `unverified` |
| `pandokos.api_family` | `openai`, `anthropic` |
| `gen_ai.operation.name` | `chat`, `embeddings`, `messages.count_tokens` |
| `gen_ai.provider.name` | the provider name of the catalogue, set once the route matched |
| `gen_ai.request.model` | the model name of the catalogue, set once the model resolved |
| `gen_ai.token.type` | `input` (cached tokens included), `output` (reasoning tokens included) |
| `error.type` of `gen_ai.client.operation.duration` | the provider's status as three digits when 400 or more, `timeout`, `upstream_unreachable`, `upstream_aborted`, `cancelled`, `_OTHER` |
| `error.type` of `http.server.request.duration` | the status as three digits when 500 or more; when no status was written, the outcome |
| `error.type` of `pandokos.telemetry.export_failures` | `timeout`, `status`, `connection`, `other` |
| `pandokos.currency` | the ISO 4217 codes of the recorded costs |
| `pandokos.cost.reason` | `no_price`, `category_unpriced`, `inconsistent_usage` |
| `pandokos.credential.id` | the ID of a provider credential, only on the 429 counter |
| `pandokos.limit.code` | `rate_limited`, `quota_exceeded`, `no_price` |
| `pandokos.limit.metric` | `concurrent_requests`, `requests_per_minute`, `tokens_per_minute`, `requests_per_day`, `requests_per_month`, `tokens_per_day`, `tokens_per_month`, `cost_per_day`, `cost_per_month` |
| `pandokos.limit.level` | `platform`, `organization`, `tenant` |
| `pandokos.limit.subject` | the kind of the subject: `tenant`, `service_account`, `key` |
| `pandokos.limit.scope` | `all`, `provider`, `model` |
| `pandokos.limit.quantity` | `tokens`, `cost` |
| `pandokos.retention.kind` | `usage_partition`, `usage_record`, `usage_rollup`, `audit_event`, `platform_audit_event`, `deleted_tenant_usage_record`, `deleted_tenant_audit_event`, `outbox_event`, `limit_event` |
| `pandokos.delivery.outcome` | `delivered`, `status`, `redirect`, `timeout`, `connection`, `tls`, `blocked` |
| `pandokos.destination.state` | `enabled`, `failing`, `disabled` |
| `pandokos.export.kind` | `usage`, `audit`, `platform_audit`, `deleted_tenant_audit`, `event`, `platform_event`, `organization` |
| `pandokos.deletion.step` | `begin`, `access`, `secrets`, `configuration`, `usage`, `audit`, `complete` |
| `pandokos.deletion.state` | `scheduled`, `running` |
| `pandokos.kek.state` | `active`, `retiring`, `retired` |
| `pandokos.kek.operation` | `wrap`, `unwrap`, `describe`, `identify`, `lookup`, `renew`, `login`, `key_create`, `organization_encrypt`, `organization_decrypt`, `key_destroy` |
| `pandokos.kek.outcome` | `ok`, `unavailable`, `denied`, `not_found`, `rejected`, `refused` |
| `pandokos.result` | `written`, `rejected`, `lost` (ledger); `ok`, `blocked`, `timeout`, `status`, `too_large`, `invalid_document`, `issuer_mismatch`, `no_usable_key`, `network` (issuer fetches); `ok`, `failed`, `locked`, `disabled`, `unavailable`, `refused` (sign-in); `ok`, `failed` (reconciliations and rule loads); `recorded`, `dropped`, `failed` (limit events); `written`, `skipped`, `failed` (unlimited traffic); `ok`, `failed` (usage rollup passes, retention runs, deletion steps and re-wraps); `complete`, `aborted` (exports); `ok`, `timeout`, `unavailable`, `error` (calls to the counter store); `sent`, `dropped` (deferred settles) |
| `pandokos.store.operation` | `reserve`, `settle`, `release`, `load`, `fold`, `rebase`, `heartbeat`, `sweep` |
| `pandokos.store.mode` | `shared`, `unreachable` |
| `pandokos.load.result` | `loaded`, `no_worker`, `timeout`, `queue_full`, `error` (the wait of a gateway, M72); `loaded`, `expired`, `malformed`, `error` (the service of a worker, M73) |
| `pandokos.database.role` | `gateway`, `admin`, `worker` |
| `pandokos.cell.guard` | `store`, `authn`, `admin`, `create` |
| `kind` | `platform_issuer`, `identity`, `tenant_issuer`, `user`, `federated_users` |
| `pandokos.ledger.state` | `in_use`, `queued` |
| `pandokos.egress.reason` | `not_tcp`, `unparsable`, `forbidden_address`, `private_address`, `scheme`, `user_info`, `network_not_allowed` |
| `http.request.method` of `pandokos.broker.call.duration` | `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `PROPFIND`, `REPORT`; `_OTHER` for a method that is not forwarded |
| `pandokos.broker.outcome` | `ok`, `pandokos_error`, `client_cancelled`, `client_error`, `timeout`, `upstream_aborted`, `shutdown_aborted` |
| `pandokos.broker.status_class` | `2xx`, `3xx`, `4xx`, `5xx`, `none` |
| `pandokos.error.code` | `unauthenticated`, `invalid_request`, `not_found`, `tenant_suspended`, `forbidden`, `connection_not_found`, `connection_disabled`, `no_credential`, `request_too_large`, `destination_not_allowed`, `upstream_unreachable`, `upstream_timeout`, `unavailable`, `internal`, `renewal_failed`, `consent_required` |
| `pandokos.broker.grant` | `client_credentials`, `authorization_code`, `refresh_token`, `revocation` |
| `pandokos.broker.token.outcome` | `ok`, `invalid_client`, `refused`, `status`, `unreachable`, `answer`, `egress`, `invalid_grant` |
| `pandokos.broker.consent.outcome` | `connected`, `denied`, `provider_error`, `connection_changed`, `exchange_failed`, `unavailable`, `invalid_request` |
| `pandokos.recognizer.outcome` | `ok`, `too_large`, `timeout`, `unavailable`, `overloaded`, `blocked`, `invalid_response`, `contract_mismatch`, `digest_mismatch`, `refused` |
| `pandokos.pseudonymization.operation` | `protect`, `restore`, `check`, `register`, `remove`, `erase`, `retire` |
| `pandokos.pseudonymization.outcome` | `ok`, `invalid` (`invalid_request`, `json_not_preserved`), `refused` (`not_found`, `invalid_state`, `scope_retired`, `tokens_not_restored`, `upgrade_pending`, `recognizer_not_configured`), `busy` (`scope_busy`), `limit` (`scope_limit_reached`, `tenant_scope_limit_reached`, `recognizer_too_large`), `error` (`unavailable`, `recognizer_unavailable`, `recognizer_timeout`, an internal error) |
| `pandokos.pseudonymization.kind` | `name`, `address`, `place`, `email`, `phone`, `card`, `bank_account`, `tax_code`, `vat`, `identity_document`, `id_code`, `date`, `organization`, `account`, `secret`, `network_address`, `url`, `coordinates`, `vehicle`, `iban`, `text`, `other` |
| `pandokos.pseudonymization.value` | `known`, `new` |
| `pandokos.pseudonymization.token` | `restored`, `unknown`, `incomplete`, `near`, `nested` |
| `pandokos.pseudonymization.stage` | `known`, `custom`, `term`, `recognizer`, `allowed` |
| `pandokos.pseudonymization.gateway.state` | `none`, `protected`, `exempt_account`, `exempt_model`, `refused` |
| `pandokos.pseudonymization.gateway.code` | `scope_required`, `content_not_protectable`, `protection_limit`, `protection_unavailable`, `restoration_failed`, `invalid_request` |
| `pandokos.pseudonymization.gateway.reason` | `policy`, `exempt_record`, `body`, `operation`, `kept_at_provider`, `unreadable`, `scope_name`, `scope_required`, `marker`, `searched`, `identifier`, `document`, `value`, `successor`, `panic`, `timeout`, `vault`, `recognizer`, `scope_full`, `new_values`, `text`, `internal`, `port`, `label_reserved`, `recognizer_not_configured`, `recognizer_unavailable`, `kind_unknown`, `country_required`, `language`, `country` |
| `pandokos.listener` | `inference`, `admin` |
| `pandokos.issuer.scope` | `platform`, `organization` |
| `pandokos.authority.state` | `expiring`, `expired` |
| `pandokos.authn.kind` | `key`, `token`, `unknown` |
| `pandokos.authn.result` | `ok`, `failed`, `unavailable` |
| `pandokos.authn.binding` | `certificate`, `none` |
| `pandokos.authn.reason` | `malformed`, `kind_not_accepted`, `unknown_key`, `wrong_secret`, `revoked`, `expired`, `service_account_disabled`, `service_account_not_valid`, `algorithm_not_allowed`, `unknown_signing_key`, `bad_signature`, `issuer_mismatch`, `wrong_audience`, `not_yet_valid`, `lifetime_too_long`, `issuer_disabled`, `required_claim_missing`, `subject_missing`, `unknown_issuer`, `ambiguous_audience`, `subject_not_mapped`, `tenant_not_pinned`, `certificate_binding_required`, `certificate_missing`, `certificate_mismatch`, `certificate_expired`, `certificate_untrusted`, `account_not_for_inference` |
| `pandokos.jwks.document` | `keys`, `metadata` |
| `pandokos.jwks.state` | `fresh`, `stale`, `missing` |
| `pandokos.signin.method` | `password`, `oidc` |
| `pandokos.password.state` | `active`, `waiting` |
| `pandokos.support.cause` | `closed`, `ended` |
| `pandokos.telemetry.state` | `ended`, `exported`, `failed` |
| `pandokos.telemetry.signal` | `traces`, `metrics` |

## Cardinality

Each instrument holds at most 2000 attribute sets; beyond that, measurements are added to one set marked `otel.metric.overflow=true`, so a bug or an abuse cannot grow the memory of the process. Exemplars are off. A request cannot create a series by its path or its body: the provider and the model are set only after the catalogue resolved them.
