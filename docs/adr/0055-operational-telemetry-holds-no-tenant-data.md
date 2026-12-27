# 0055. Operational telemetry holds no tenant data

- Status: accepted
- Date: 2026-11-20

Refines [ADR 0054](0054-usage-data-is-the-tenants.md), [ADR 0039](0039-usage-record-admission-and-ledger-writer.md),
[ADR 0040](0040-traces.md) and [ADR 0015](0015-observability.md). Requirements OBS-03, OPS-12.

## Context

ADR 0054 took costs, currencies and token counts out of the log and the spans, behind
`telemetry.tenant_usage_details`, and kept the rest: the tenant, the caller and its key, the model,
the credential, the sizes, the usage source, the limit rules. Two code-scanning alerts ("clear-text
logging of sensitive information") on the request line and on the ledger writer led to a review of
2026-11-20. The key ID that the alerts follow is the public part of a virtual key, never its secret,
so the alerts are false positives as to credentials. The review found the real problem elsewhere:

- The request line, taken whole, is a copy of the tenant's usage record in a place the tenant does
  not control. From tenant, model, endpoint, sizes and times an operator rebuilds what a tenant uses
  and, with public prices, an estimate of what it spends, which ADR 0054 says the platform does not
  see.
- The ledger writer logged a record it could not write at shutdown in full, with the stated purpose
  of rebuilding it by hand with an `INSERT`. That makes the log a dead-letter queue of the ledger.
  OPS-12 asks for a graceful shutdown (drain the streams up to a deadline), not for the recovery of
  records. Pandokos is a proxy: when it stops, it stops.
- Spans carried the same identifiers, and the plan of the metrics sprint would have added model and
  token counts under the GenAI conventions.

## Decision

1. **The log and the traces are the operator's operational channel.** They answer whether the
   installation works and why one request failed, not what a tenant did. They are not a copy of the
   ledger.
2. **No line and no span names a tenant.** No tenant, service account, key, token registration,
   subject or credential identifier; no model; no size, usage source, token count, cost, currency or
   metadata count; no limit rule (subject, metric, scope, level, value, `Retry-After`, reservation).
   Principals of the platform stay named in the `admin request` line: their activity is the
   platform's.
3. **The request line** holds `request_id`, `trace_id`, method, route, status, outcome, error code,
   `limit_state`, `limits_unverified`, `invalid_reason`, `credential_reason`, durations, provider, endpoint, `stream`,
   `usage_injected`, the upstream status and error, the egress reason, `ledger` and `usage_reader`.
4. **A failed authentication** is logged with the listener, the request ID, the reason and whether
   it was audited. Key, tenant, registration and subject go to the tenant's audit log only.
5. **The ledger writer logs no row.** A record that cannot be written at shutdown is lost and
   counted (`ledger closed with records lost`); a record refused by the table or by `Validate` is
   logged with its request ID and the failure (SQLSTATE, constraint, column name). There is no
   recovery of lost records.
6. **Lines that repeated the tenant's own tables are removed**: `limit event recorded`,
   `unlimited traffic recorded`, `credential opened`. The remaining error lines of limits, vault and
   resolver keep the request ID and the error class, without the tenant.
7. **Spans carry only the attributes the OpenTelemetry semantic conventions mark Required, nothing
   else.** The server span follows the HTTP server span (`http.request.method`, `url.path`,
   `url.scheme`), the provider span the GenAI inference span (`gen_ai.operation.name`,
   `gen_ai.provider.name`). Conditionally Required, Recommended and Opt-In attributes are optional
   and not emitted; there is no `pandokos.*` attribute. Span names carry no model.
8. **`telemetry.tenant_usage_details` is removed.** No setting brings tenant data back into logs or
   traces.
9. **Correlation goes through the tenant.** The tenant holds the `request_id` (the response header
   `X-Pandokos-Request-Id` and a column of its usage records) and gives it when it reports a
   problem; the operator finds the line by it. A tenant dimension of operational telemetry, with
   pseudonymisation or encryption and a controlled re-identification, is issue #52.
10. **A connection of the credential broker is tenant data**, its name and its address included. No line, span or
    metric names them; the client span of a brokered call has `http.request.method` only, without the
    `server.address` and `url.full` the conventions would ask. The record of the calls is the tenant's, in its own
    table ([ADR 0099](0099-the-brokered-call.md)).

## Consequences

- An operator cannot group lines by tenant until #52. Investigations that start from the tenant go
  through its `request_id`; the figures are in the tenant's tools (capability check, usage list,
  limit events, rules).
- Records lost at shutdown stay lost; the stop grace period of the container guide is what keeps
  them few.
- The two code-scanning alerts no longer have a sink: the key ID reaches no log line.
- The metrics sprint (6.1) applies the GenAI conventions to metrics, aggregated and without a
  tenant label; spans keep the Required attributes only. OBS-03 says so.

## Alternatives considered

**Keep the identifiers and remove only the figures (ADR 0054).** The line stays a usage record
under another name.

**Pseudonymise the tenant ID now.** It needs a key, its rotation and a re-identification procedure;
designed in #52, not improvised here.

**A durable spool of unwritten records instead of the log.** Same problem in another place: a proxy
does not keep a dead-letter queue of what it could not write.

**All the attributes of the GenAI conventions on spans.** Model and token counts per request are the
tenant's usage; the conventions do not require them.

## History

- 2026-11-20: proposed after the maintainer's review of the code-scanning alerts on the request line
  and on the ledger writer.
- 2026-11-22: sprint 4.2 applies the decision to people: logs and traces name no user, username, subject, group or address; a user is named in the `admin request` line only when acting on the platform.
- 2026-11-22: sprint 4.3 (D-17): the request line of a support principal says `support: true` and names no tenant, role, permission, reason or action; the line `grant refused` names the request and the operation only ([ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- 2026-11-23: accepted by the maintainer after review.
- 2026-11-22: sprint 6.1: metrics carry the catalogue model and no tenant data; the provider credential ID on the provider-429 counter is the one identifier on a metric; the log reference enforces §2 and §3 ([ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md), [ADR 0063](0063-the-log-redaction-and-the-log-reference.md)).
- 2026-12-02: the new resource attribute `pandokos.process.roles` and the instruments M72 to M75 hold no tenant data: identifiers of processes and counts only (sprint 8.2, [ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)).
- 2026-12-04: changed by [ADR 0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md) and [ADR 0086](0086-mutual-tls-authorities-and-identity-mapping.md), sprint 8.3: the instruments M76 and M77 and the lines of the pin name no tenant and no cell; a certificate identity is in no log, metric or span.
- 2026-12-05: changed by [ADR 0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md), sprint 8.4: nothing of a client certificate (thumbprint, subject, name, serial number, authority) is in any log line, metric, span or error text; the only new attribute is whether an accepted token was bound.
- 2026-12-22: sprint 15.2 adds point 10 ([ADR 0099](0099-the-brokered-call.md)).
- 2026-12-22: sprint 15.3 adds the line `token request` and the instrument M88, which name no tenant, connection, host or client ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12-23: sprint 15.3 adds the instrument M89 and the log lines of the consent and of the revocations, which name no tenant, organization, connection, application, host, scope or client ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12-26: the request line gains `credential_reason`, a closed word that names no tenant and no address ([ADR 0111](0111-a-provider-credential-belongs-to-an-address.md)).
