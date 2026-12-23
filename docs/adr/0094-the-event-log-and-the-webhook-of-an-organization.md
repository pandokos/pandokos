# 0094. The event log and the webhook of an organization

- Status: accepted
- Date: 2026-12-16

Records decisions D-12 to D-16 of [sprint 13.3](../../planning/epics/13-organizations/13.3-governance/sprint.md) and the
maintainer's answers O-6 and O-7 of that sprint, with §9 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md); requirement ORG-24. Applies
[ADR 0070](0070-the-outbox-as-a-log-relay-by-destination-and-retention.md), [ADR 0071](0071-webhook-destinations-signature-secrets-and-egress.md) and
[ADR 0072](0072-event-types-the-envelope-the-external-reference-and-platform-events.md) to the organization, and amends
[ADR 0071](0071-webhook-destinations-signature-secrets-and-egress.md), [ADR 0072](0072-event-types-the-envelope-the-external-reference-and-platform-events.md) and
[ADR 0090](0090-a-key-encryption-key-per-organization.md) (see their histories).

## Context

A tenant has an event log and webhook destinations; the platform has a log read by pull. An organization has neither, so a
billing or provisioning system of an organization learns that a tenant was created, suspended or deleted, or that a ceiling
was reached, only by polling. The organization's facts are written by triggers of three levels (a tenant's lifecycle, a
tenant's limit event, the gateway's counters of the organization) in transactions that also write audit chains; and the
webhook is a new outbound channel with a secret that the organization must be able to configure and nobody else may read.

## Decision

1. **A log of its own, numbered after commit (D-12).** Tables `organization_outbox_event` and `organization_outbox_stream` (kernel,
   `organization_isolation`). A fact appends a row with `seq` NULL in the transaction that writes it
   (`organization_outbox_append`); `organization_outbox_sequence()` numbers the committed rows under the lock of the
   organization's stream row. The relay and the export call it before they read, so "seq greater than n" never misses a row.
   **A writer takes no lock that another writer waits for**: a row lock on the stream in the writer would order the three levels of
   writers against each other and against the audit chains (a lock order nobody could keep), and a sequencer outside the
   writers has no such order. The rows are append-only for every role, the owner included.
2. **Types, and who names them (D-12, D-21).** Eight CloudEvents types `io.pandokos.organization.…`: `tenant_created`,
   `tenant_suspended`, `tenant_reactivated`, `tenant_deletion_requested`, `tenant_deletion_cancelled`, `tenant_deleted`,
   `limit_threshold_reached` and `limit_exhausted`, version 1, with schemas published beside the others
   ([event reference](../reference/events.md#2a-the-types-of-an-organization)). The envelope gains the extension `organizationid`;
   tenant events also carry `tenantid` and `tenantref`. The kernel writes them: a trigger on `organization_tenant` (insert),
   `tenant_guard` (active and suspended, whoever changes it, calling `organization_tenant_event`, which refuses any call that does
   not come from a trigger), `tenant_deletion_outbox`, `limit_event_outbox` (a limit event of level `organization` also leaves the
   same fact in the organization's log) and `organization_limit_event_append`, which the gateway calls through
   `organization_ceiling_event` for a ceiling of level `platform` (ADR 0092), once for each rule, period, kind and percent
   whatever instance sees it first. A tenant created by v0.4.1 and not yet adopted writes no event before its adoption, and the
   adoption writes `tenant_created`. Identity changes (`organization_issuer.*`, `organization_user.*`) stay audit rows and can join
   the stream by adding a type and a call of the append function (D-15).
3. **One webhook, skip, export (D-13, O-6).** One webhook per organization (`organization_event_webhook`: address, enabled, sealed
   secret, the previous secret and its expiry, cursor, back-off, lease, last outcome, skipped count) that receives every type.
   `OrganizationRelay`, a worker job, asks `organization_webhooks_due(n)` in platform scope, which returns organization
   identifiers only; per organization, in its session: sequence, lease, read the events after the cursor, `Deliverer.Send` (the
   egress rules and `events.webhook.private_hosts` of ADR 0071), settle. Retries follow `outbox.Backoff`; after
   `events.delivery.max_attempts` the event at the head is **skipped**: the cursor moves, `skipped_events` and `last_skipped_seq` are
   set, the warning `organization event skipped` is logged and M82 counts `skipped`. A skip is counted after the last attempt has
   settled, so a failure that is not the receiver's does not make one. **Recovery is the export**
   (`exportOrganizationEvents`, `after=<seq>`). There are no dead letters, no replay, no rewind, no test request and no filter by
   type: ORG-24 is "should", and the machinery of tenants is added when somebody asks. The tenant relay is untouched. No
   configuration key is added: `events.*` applies, retention included.
4. **Permissions (D-16, O-7).** `organization_event:read` (`organization-admin`, `organization-auditor`) and the new
   `organization_event:write`, held by `organization-admin` only: configuring an outbound channel is not reading. A write needs
   the organization's key, so it answers `409 upgrade_pending` until the upgrade is complete.
5. **Signature and secret (D-14).** Standard Webhooks as for destinations (`outbox.Sign`, `outbox.Key`, secret `whsec_…`, headers
   `webhook-id`, `webhook-timestamp`, `webhook-signature`); during a rotation both secrets sign (`previous_valid_for_seconds`, 86400 by
   default, at most 604800). The server generates the secret and shows it once, at the first `PUT` or at a rotation; it is
   sealed **directly under the organization's key-encryption key** with `vault.Keyring.SealOrganizationSecret`: form
   `0x04 ‖ key version (uint32 BE) ‖ nonce (12) ‖ AES-256-GCM ‖ tag`, associated data `"pandokos/osec/v1"` ‖ the organization ‖ the
   purpose `event-webhook` ‖ the version. There is no data key table for one secret. The admin role cannot read the sealed
   columns; the worker opens them to sign. A secret is written only under the active version; the rewrap pass seals the
   webhook's secrets again under the active version when the organization's key rotates (log line `organization webhook secret
   resealed`), `organization_kek_retire` does not retire a version that still seals one, and the erasure of an organization deletes
   the webhook and the log before its keys. A secret the worker cannot open (version unavailable, key service down) backs the
   webhook off for a minute, writes `organization webhook secret cannot be opened`, signs nothing and does not count towards a
   skip. The secret is in no response but the two that show it, no audit detail (the row names the host of the address and the
   state), log line, problem, metric, notification or export (T-1573).
6. **The address.** The same checks as a tenant's destination at write and at every delivery (https, resolution, no private range
   unless listed in `events.webhook.private_hosts`, no redirects); in addition `localhost` and `*.localhost` are refused at
   registration unless listed there, because an organization's address is never a place of the installation itself.
7. **Retention and erasure.** `organization_outbox_retention(before)` applies `events.retention`, run by the janitor (log line
   `organization event retention applied`). Moving an organization's retention to its own setting waits for sprint 13.4.

## Consequences

- A new outbound channel exists, with a secret in the database and a receiver chosen by a customer. The threat model review of
  December 2026 records it ([review](../architecture/threat-model-review-2026-12.md)); the egress checks are the ones
  of ADR 0071, and the guide says what an organization can and cannot cause the worker to request.
- An organization that was down receives nothing it missed unless it exports: an event skipped after its last attempt is not
  delivered, and the webhook says so (`skipped_events`, `last_skipped_seq`).
- `tenant_guard` is replaced (schema 1, a function every binary runs): same signature, body verbatim plus one call, exercised with
  a v0.4-shaped update (T-1548). v0.4.1 writes tenant states and deletions without knowing the log; the triggers write it for it.
- The numbering by a sequencer means a reader sees an event only after the next call of the sequencer: the delay is one relay
  interval, and the export numbers before it reads.
- Moving an organization between cells (13.4) carries the log, the webhook and the secret sealed with the organization's key.

## Alternatives considered

- **Reuse `outbox_event` with a pseudo-tenant.** It would put an organization's rows in a tenant-scoped table under a policy that
  names no organization, and the tenant's relay would deliver them to the tenant's destinations.
- **A secret held by the platform** (one key for all organizations' webhooks). A compromise of it would sign for every
  organization, and a deleted organization would leave a secret behind; the organization's key already has the lifecycle the secret needs.
- **Dead letters, replay and a test request now.** Not required by ORG-24 and a second surface to secure; the export recovers a
  skipped event.
- **`organization_event:read` for the webhook's writes.** It would let an auditor change where events go.

## Amendment (sprint 13.4)

Point 7 is decided: the organization's event log keeps following `events.retention`, and no setting of its own is added.
The log, the webhook and its secret travel with the organization when it moves ([ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)).

## History

- 2026-12-16: proposed with sprint 13.3.
- 2026-12-17: amended by sprint 13.4: point 7 decided, the log keeps `events.retention`; the log moves with its organization.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-23: sprint 15.3 adds a kind of secret of an organization beside the webhook's: the rows of `organization_secret` ([ADR 0100](0100-credentials-that-renew-themselves.md)). No event type of the organization is added.
