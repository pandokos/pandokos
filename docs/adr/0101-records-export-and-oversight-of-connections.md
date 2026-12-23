# 0101. Records, export and oversight of connections

- Status: accepted
- Date: 2026-12-23

Amends [ADR 0034](0034-credential-model-and-platform-oversight.md), [ADR 0047](0047-identity-providers-in-the-test-suite.md),
[ADR 0066](0066-declarative-export-and-apply.md), [ADR 0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md),
[ADR 0069](0069-tenant-data-export.md),
[ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md),
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md),
[ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md),
[ADR 0098](0098-connections-of-the-credential-broker.md), [ADR 0099](0099-the-brokered-call.md) and
[ADR 0100](0100-credentials-that-renew-themselves.md). Requirements BRK-09, BRK-03, BRK-07, BRK-08 and KRN-06.
Design: [sprint 15.4](../../planning/epics/15-credential-broker/15.4-lifecycle-and-proof/sprint.md). The guides are
[connections](../operations/connections.md) and [for integrators](../operations/connections-integration.md).

## Context

[ADR 0098](0098-connections-of-the-credential-broker.md), [ADR 0099](0099-the-brokered-call.md) and
[ADR 0100](0100-credentials-that-renew-themselves.md) give a tenant connections, calls and credentials that renew.
What was left is the life of that data: the tenant must get it out (BRK-09), it must survive a move of its
organization and disappear with its deletion, the records of the calls must be readable and not grow for ever
(BRK-07), and whoever answers for the installation or the organization must be able to see and stop what a tenant
has, without ever reading a secret.

## Decision

1. **Two export kinds, `connections.ndjson` and `connection_calls.ndjson`** (BRK-09). Both are plain lists of the
   operations a tenant already reads, so a file holds what the tenant sees and nothing else: no secret and no
   ciphertext, which the administration database role cannot select in any case. The format version stays 1, because a
   file added is an addition. An export now needs `connection:read` and `connection_call:read`. *Refused:* a dedicated
   query of the writer, which would be a second definition of what a tenant may see.
2. **A permission of its own for the records**, `connection_call:read`, held by `owner`, `tenant-admin`,
   `credential-manager`, `auditor` and `read-only`. The records say which program called which API, when and with which
   key. *Refused:* `connection:read`, which `developer` holds: every developer would read the traffic of every program.
   The platform and an organization have no operation for the records.
3. **Retention by a job of the module**, `credential-broker.call.record_retention`, 90 days by default, 24 hours to
   ten years, applied hourly by the worker. The table gains a row per call and has no other bound. *Refused:* a
   default that keeps everything (an installation that never sets it grows without limit), and the kernel's
   `retention.usage_months` (accounting would decide for a module's table).
4. **A move checks every sealed value.** The module's part of the move names the columns of its two tables with sealed
   values and opens each credential (with its fingerprint) and each token in memory at `organization-move rewrap`,
   and refuses a bundle in which one does not open. What does not travel (a started consent, a queued revocation) is a
   checklist of the guides, because nothing in the kernel prints a warning of a part.
5. **Oversight on the model of [ADR 0034](0034-credential-model-and-platform-oversight.md)**: the platform and an
   organization read the metadata of a tenant's connections, disable one and revoke what it holds, with a reason,
   four operations each. The stop (who, why, when) is three columns of the connection, where the tenant reads it, and
   the audit row is in the tenant's log. Revoke is disable and, in the same transaction, the destruction of what the
   connection holds; it never refuses for "nothing to revoke". In a suspended tenant nothing is queued, so the answer is
   `not_sent`; in a tenant being deleted a change is refused. No consent starts on a stopped connection, and the return
   of one stores nothing while the stop stands. *Refused:* a stop recorded in the audit log only (the role that manages
   connections does not read it); creating, enabling, changing or writing credentials from outside.
6. **A stop is not a lock.** The tenant enables the connection again, as it does a provider credential the platform
   disabled; its audit row says `stop_cleared`. What it cannot undo is its own suspension. A declarative `apply` never
   enables a stopped connection: that is a conflict, a decision a person takes. *Refused:* a lock that only the level
   that stopped lifts, which adds a state, two operations per level and a different model for one kind of credential.
7. **Which connections use an application is one read across the tenants of an organization**, by a definer function
   of the module bound to the session's organization and to an application of it, with five columns. *Refused:* a
   count on the application (it would not say who), or one list per tenant.
8. **Applications in the organization's document**, without the client secret (BRK-08, CAT-10). An application that
   the cell does not have, and a change that ends every consent (`base_url`, `authorization_url`, `token_url`,
   `revocation_url`, `client_id`, `scopes`), are conflicts; other differences are updates that keep the consents.
   *Refused:* an update line that ends the consents of every tenant when a pipeline applies a merged file.
9. **The proofs use the identity provider the CI already runs** (a second realm of the Keycloak of
   [ADR 0047](0047-identity-providers-in-the-test-suite.md)): both grants, a replaced refresh token, a revoked
   consent and the revocation told to the provider. No image, job or dependency is added. One real server is proved; the
   ways of other providers are proved on the fake provider of the suite.
10. **Service accounts of an organization or of the platform administer and never call** (BRK-03, last sentence;
    ORG-10): no oversight permission gives `connection:use`, and a test calls with them.
11. **Not built:** a read of the records by the platform or an organization; an outcome in a record; limits per
    connection; an instrument for the retention job; a stream of the records; a lock on a stopped connection.

The kernel is unchanged by this decision; what the module needed from the kernel over the whole epic is the section
"Evidence of the second module (KRN-06)" of
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md).

## Consequences

- An export is more complete and needs two more permissions; a tenant with many records exports slowly (the list is
  paged), bounded by the retention.
- The records older than the retention are removed: an operator who wants to keep them longer sets the key before the
  first release that writes them, or the tenant exports.
- A revocation reported `queued` is not a guarantee ([ADR 0100](0100-credentials-that-renew-themselves.md)), and a
  consent started again within the sender's delay cancels the telling of the old token. The provider's own page is
  where a consent is ended for certain.
- A consent whose return was already being exchanged when a revocation from outside committed stores nothing only
  while the stop stands: a tenant that enables the connection in those seconds lets it complete.
- The operations to oversee connections, and the function that crosses tenants, belong to the threat model of the
  broker (epic 10).

## Alternatives considered

- No declarative member of an organization: an organization's export would silently omit what it owns.
- The export's applications in the tenant's export: they are the organization's.
- A small OAuth server image for the proofs: one more image to pin and watch, for what the fake already does in
  process.

## History

- 2026-12-23: proposed with sprint 15.4.
- 2026-12-23: accepted by the maintainer after review, for release v0.6.0.
