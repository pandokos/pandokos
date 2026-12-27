# 0032. Audit log, first version

- Status: accepted
- Date: 2026-11-12

Refines [ADR 0013](0013-ledger-and-audit.md).

## Context

AUD-01 to AUD-04 and AUD-07 ask for an audit record written atomically with each change, append-only, with a request ID shared with logs and responses.

## Decision

Two tables, `audit_event` (tenant-scoped) and `platform_audit_event`, written in the transaction of the change by `internal/audit`; append-only by missing grants and by triggers that bind every role, the owner included; the ID and time of a row are the database's; details never hold a sensitive key and are at most 8192 bytes. Authentication failures of the admin listener are recorded up to 60 a minute per instance. The action table of the sprint design is the vocabulary. No hash chain, no partitions and no read grant yet.

## Consequences

Nothing reads the audit log before sprint 6.2, which adds the read API, the chain and retention; changing these tables later needs care under forced row-level security.

## Alternatives considered

The hash chain now; partitions now; audit rows written by a database trigger (no actor, no request ID).

## History

- 2026-11: sprint 3.1 records authentication failures of the inference listener that name a key of a tenant, in that tenant's log (detail.listener "inference"), at most once per key and reason in ten minutes and within 60 a minute per instance; failures that name no tenant are logged only.
- 2026-11: sprint 4.1 adds ten actions: `token_issuer.create|update|delete`, `subject_mapping.create|delete` (tenant log) and `platform_issuer.create|update|delete|tenant_add|tenant_remove` (platform log). A refused token that names a tenant is recorded as `auth.failure` with `resource_type` `token_issuer`, the registration's ID as `resource_id` and `detail` `reason`, `listener` and `issuer_scope` (and `subject` once the signature verified), at most once per registration, reason and subject in ten minutes ([ADR 0045](0045-trusted-token-issuers.md)). A platform-level deletion records `mappings_deleted` across all tenants, counted by the definer function `platform_issuer_mapping_count` that only the admin role executes.
- 2026-11-18: sprint 5.2 adds six actions: `limit.create|update|delete` (tenant log) and `platform_limit.create|update|delete` (platform log) ([ADR 0052](0052-administration-of-limits.md)).
- 2026-11-18: recorded as accepted by the maintainer.
- 2026-11-18: sprint 5.3: `limit.delete` carries a cause; `limit.unlimited_traffic` (tenant and platform log) and `tenant.time_zone_update` (tenant log) are added; two partial unique indexes on the audit logs ([ADR 0052](0052-administration-of-limits.md)).
- 2026-11-22: sprint 4.2 adds fifteen actions for people (`user.*`, `platform_role.*`, `member.*`, `auth.sign_in`, and `auth.failure` with `resource_type` `user`) and the actor type `host` for the host commands. Sign-in events of a tenant-managed user go to that tenant's log, the others to the platform's; a typed username is never recorded ([ADR 0057](0057-local-accounts-and-sessions-formats-and-numbers.md)).
- 2026-11-22: sprint 4.3 adds eight audit actions (`role.create|update|deactivate|activate|delete`, `support_action.open|close|end`) and the column `audit_event.support_action_id` ([ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- 2026-11-23: sprint 6.2: the chain, the read grants and four actions (`usage.retention`, `audit.retention`, `tenant.metadata_keys_set`, `tenant.metadata_keys_clear`) ([ADR 0065](0065-the-audit-hash-chain-reading-and-retention.md))
- 2026-12-26: the authentication failures of the administration listener have two rates of 60 a minute per instance, one for credentials that name nobody and one for those that name an existing key or account. In the second each tenant, organization, and key, account or issuer of the platform has a share: a quarter, always, and beyond it what the others leave above the last quarter. No table and no setting.
- 2026-12-26: the 60 a minute of the inference listener have the same shares, for each tenant and for each organization with the tokens of its issuers, whatever tenant they are for.
