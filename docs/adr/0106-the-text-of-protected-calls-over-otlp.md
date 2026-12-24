# 0106. The text of protected calls over OTLP

- Status: accepted
- Date: 2026-12-24

Records decision S-15 of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md) and the second half of the
[design of sprint 16.4](../../planning/epics/16-pseudonymization/16.4-inside-the-gateway/sprint.md). It follows
[ADR 0105](0105-protection-inside-the-gateway-and-the-restoring-of-answers.md). The guide is
[protected model calls](../operations/protected-calls.md#10-the-export-of-the-text).

## Context

A tenant may want to read what its programs ask the models and what the models answer, in its own tools. The product's
telemetry holds no text ([ADR 0015](0015-metrics-only-dashboards-and-alerts.md),
[ADR 0055](0055-otlp-logs-and-capture-exporters.md)). Where the gateway replaces the personal values of a call with
tokens, the text the provider saw can leave with less risk than the text the caller wrote.

## Decision

- **A setting of the tenant, off by default**: an address of an OTLP collector over HTTP, and headers for it, sealed
  under the tenant's key and never shown. An organization can give its tenants one destination; each tenant still turns
  the export on. Changes are audited.
- **Protected calls only.** A call of an exempt account or model, or of an account with no policy, exports nothing.
- **What the provider saw.** The texts of the request as sent and of the answer before any value is put back, as two
  events of a span that joins the caller's trace. Reasoning (also under the names compatible providers use for it in a
  history, such as `reasoning_content`), images, files and file names, and in the history all that belongs to a tool
  server or to a tool the provider runs (their arguments, results, searches and citations) are left out; they are still
  protected for the provider. So is a `shell` call, which a provider can run, a part of a type that is not known, and a
  member of a request that the gateway does not know. A test names every place of the request tables where a text is
  read, so that a new one is decided. Text that the caller left unmarked, under a policy that protects only what is
  marked, is there in clear, as the provider had it.
- **Never on the path of a call.** The gateway copies the texts into a queue in memory, bounded for the process
  (16 MiB) and for each tenant (2 MiB). One worker sends, a tenant at a time. What cannot be queued or sent is lost and
  counted (`pandokos.pseudonymization.export.dropped`).
- **Not the operator's telemetry.** The exporter is another client, built from the tenant's setting alone: it takes no
  exporter, resource, header or environment variable of the operator's telemetry, and the operator's telemetry gets no
  text. ADR 0015 and 0055 stay as they are.
- **The way out is guarded.** The address is checked when it is written and at every connection by one rule: a public
  address over `https`, or a host that the operator lists in `events.webhook.private_hosts`. Redirects are not
  followed.

## Alternatives rejected

- **The product's own exporter with a filter by tenant**: a mistake of the filter would send one tenant's text to
  another, or to the operator.
- **A durable queue**: it would store the text of calls in the database, which the product does not do.
- **Sending on the path of the call**: a slow collector would slow the calls.

## Consequences and limits

- The export is **best effort**. There is **no retry**: a text that a destination does not take is gone. After a
  failure nothing is tried for that tenant for 30 seconds.
- There is **one worker** in a process. Several destinations that hang slow the export **for all tenants**, and their
  queues may fill.
- A call whose text is **over 2 MiB** is not exported. The answer of a call is kept up to 1 MiB; the rest is cut, and
  the span says so.
- A change of the setting takes effect at once with the database's notification, and **within 30 seconds** without it.
- What is queued in a process that stops is sent while the shutdown allows it, and lost after.
- A collector on a private address is the operator's choice, made for webhooks and the export together.

## History

- 2026-12-24: accepted by the maintainer after review, for release v0.7.0.
