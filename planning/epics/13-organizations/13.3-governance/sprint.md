---
id: SPRINT-13.3
title: Governance
epic: EPIC-13
release: v0.5
status: in-progress
design: draft 2026-12-15
---

# Sprint 13.3 — Governance

- Epic: [13 — Organizations](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 13.3; the accepted
  [organizations design](../../../proposals/organizations-high-level-design.md) (decisions M-4, M-8, M-18,
  O-5 and §5, §7, §8, §9); the requirements ORG-18 to ORG-22 and ORG-24, LIM-04, USE-06, USE-07, CAT-05,
  AUD-05; [sprint 13.1](../13.1-organization-model-and-isolation/sprint.md) §11 and
  [sprint 13.2](../13.2-identity/sprint.md) §11. "§n of the proposal" refers to the proposal; "§n" alone
  refers to this document.
- Risk class: **high** (admission of requests at three levels on shared counters; who reads which usage;
  a new signed outbound channel with a sealed secret; conversion of grants and ceilings during a rolling
  upgrade)
- Decisions implemented: ADR 0048 to 0051, 0054, 0071, 0072, 0075, 0078, 0081, 0082, 0088, 0089, 0090
- Decision records changed: **new ADR 0092** (hierarchical ceilings and the counters of an organization;
  grants in cascade), **new ADR 0093** (usage totals by level; amends ADR 0054), **new ADR 0094** (the event
  log and the webhook of an organization), **amendments** of ADR 0049 (levels), 0051 and 0078 (a counter
  owner may be an organization), 0054 (who reads totals), 0071 and 0072 (the organization's webhook and
  types), 0088 (kernel functions are the contract of a module's migrations), 0090 (the organization key
  seals the organization's own secrets). Texts in plan.md, part E.

## 1. Outcome

After this sprint the organization governs what its tenants may use and spend, and each level sees the level
below it and nothing further down.

- **Models.** The platform grants a model to an organization; the organization grants it to its tenants,
  and only what it holds. Taking a model back from an organization takes it back from its tenants.
- **Ceilings.** The platform caps an organization as a whole; the organization caps each of its tenants;
  the tenant keeps its own rules. A request is admitted only if every level admits it, is reserved and
  settled at every level, and a refusal names the level. The organization's total lives in counters of the
  organization in the counter store, loaded from its tenants' ledgers.
- **Usage totals.** The organization reads totals per tenant, the platform totals per organization, each
  with a report and an export. The tenant sees which organization it belongs to and that it reads its
  totals.
- **Events.** An organization has an event log and one signed webhook: its tenants' lifecycle and its
  ceilings reached or exhausted.
- **Upgrade.** A binary of v0.4.1 keeps granting and limiting as before while the upgrade rolls. The new
  tables mirror the old ones until the operator declares the upgrade complete; no ceiling changes meaning.

## 2. Scope

### In scope

1. Kernel migration `0023_organization_events.sql`, gateway migration `0025_governance.sql`; the gateway's
   `0023_limit_identity.sql` becomes `0024` (D-1).
2. Grants in cascade (§5.2), ceilings at three levels with the organization's counters (§5.3 to §5.6).
3. Usage totals for the organization and the platform, report and export; transparency (§5.7).
4. The event log of an organization, its webhook, delivery, export (§5.8, §5.9).
5. Permissions, the three organization roles, `platform_usage:read` (§5.10); administration API (§5.11);
   declarative documents, CLI, lifecycle (§5.12).
6. The conversion of v0.4 grants and ceilings and its completion (§5.1).
7. ADR 0092, 0093, 0094 and the amendments; reference documentation.

### Not in scope

- Moving a tenant between organizations, moving an organization between cells, the organization's
  retention and export of everything (13.4). 13.4 carries the tables of this sprint.
- Dead letters, replay and test requests for the organization's webhook; several webhooks; a filter by
  event type (D-13). Events of `organization_issuer.*` and `organization_user.*` in the stream (D-15).
- A sign-in provider of an organization (13.2, O-2); invoices, prices or currency conversion.
- Tenant names unique per organization (O-4): not possible in a rolling migration.
- Removing `platform_limit_rule`: the first migration that is not rolling drops it.

## 3. Requirements claimed

| ID | Meaning (quoted) | Here |
|---|---|---|
| ORG-18 | "Model grants cascade: the platform grants a model to an organization, the organization grants it to its tenants, and nothing beyond what it received" | §5.2; T-1537, T-1559 to T-1561 |
| ORG-19 | "Ceilings are hierarchical. The platform caps each organization as a whole, the total of its tenants; the organization caps each of its tenants; the tenant sets its own rules. A child never exceeds its parent and the sum of the children's ceilings may exceed the parent's. A request is admitted only if every level admits it, reserves and settles at every level, and a refusal names the level. The organization's total is counted in a counter per organization, consistent within a cell. On upgrade no ceiling changes meaning" | §5.1, §5.3 to §5.6; T-1549 to T-1558, T-1580 |
| ORG-20 | "An organization has a billing currency. A cost ceiling or a cost total of an organization counts the tenants whose active currency is that one; tenants in another currency are reported separately and never converted" | §5.4 (D-8), §5.7; T-1550, T-1562, T-1566 |
| ORG-21 | "An organization reads the totals of its own tenants: per tenant, provider, model, currency and period, requests, token sums and cost, with a report and an export. It never reads single usage records, principals, keys, caller metadata, the tenant's own limit events or the tenant's price lists. A tenant reads which organization it belongs to and that the organization reads its totals" | §5.7; T-1539, T-1566, T-1568, T-1569 |
| ORG-22 | "The platform reads the totals of each organization, per provider, model, currency and period, with a report and an export, and never anything per tenant. Each level reads the totals of the level directly below it, never the detail of the levels further down. Operational telemetry still carries no cost or token count per tenant or organization (OBS-07)" | §5.7; T-1539, T-1557, T-1567 |
| ORG-24 | "An organization has an event stream through the outbox to a signed webhook of its own: tenant created, suspended or deleted; an organization ceiling reached or exhausted; the platform's ceiling on the organization reached or exhausted" | §5.8, §5.9; T-1541 to T-1546, T-1570 to T-1574 |
| CAT-05 (reworked) | "The platform admin makes a model available to all organizations or to selected ones […] An organization grants it on to its tenants (ORG-18). A tenant admin can restrict it further" | §5.2 |
| LIM-04 (extended) | "From R5 a level between them is added: the platform caps each organization as a whole, the organization caps each of its tenants (ORG-19)" | §5.3 |
| USE-06 | "From R5 the organization reads totals per tenant and the platform totals per organization (ORG-21, ORG-22)" | §5.7 |
| USE-07 (amended) | "Each level reads only the totals of the level directly below it, never the detail of the levels further down" | §5.7, §6; T-1568 |
| AUD-05 (reworked) | "Tenant roles read their tenant's audit log. Organization roles read the organization's (ORG-23). Platform auditors read platform events" | every write of this sprint is audited at the level that acts and, where it changes what a level below may do, at that level too (§5.11); the reading was delivered in 13.1 |

## 4. Repository layout

```
internal/kernel/store/migrations/sql/0023_organization_events.sql   new (kernel)
internal/kernel/store/queries/sql/organization_events.sql           new: events, webhook, helpers
internal/kernel/outbox/organization.go                              new: OrganizationRelay
internal/kernel/outbox/schema/io.pandokos.organization.*.v1.schema.json   new: eight types
internal/kernel/vault/orgsecret.go                                  new: secrets sealed by the organization key
internal/kernel/admin/organization_events.go                        new: webhook and export handlers
internal/kernel/authz/                                              organization_event:read|write; roles
internal/modules/llmgateway/migrations/sql/0024_limit_identity.sql  renamed from 0023, text unchanged
internal/modules/llmgateway/migrations/sql/0025_governance.sql      new (gateway)
internal/modules/llmgateway/queries/sql/governance.sql              new: grants, ceilings, totals, conversion
internal/modules/llmgateway/limits/hierarchy.go                     new: the organization's rule set, OwnerLedger
internal/modules/llmgateway/limits/{rules,load,events}.go           levels, LoadRules, EventWriter
internal/modules/llmgateway/resolver/limits.go                      two reservations
internal/modules/llmgateway/admin/{grants,platform_limits,organization_limits,usage_totals}.go
internal/modules/llmgateway/governance/                             new: conversion job, purge
internal/modules/llmgateway/perm/perm.go, module.go                 permissions, tables, sections, jobs
api/openapi/admin.v1.yaml                                           §5.11
test/probe/sql/0026_probe.sql                                       renamed from 0024
test/isolation/spec.go, docs/architecture/ownership.yaml            new tables and definer functions
docs/adr/0092-*.md, 0093-*.md, 0094-*.md                            new
```

## 5. Architecture

### 5.1 The upgrade: mirror, then one conversion

The schema stays compatible with a binary of v0.4.1 (ADR 0082). Such a binary knows tenants only: it
writes `model_tenant_grant` and `platform_limit_rule`, and enforces the platform's rule of a tenant on that
tenant's counters. Since 13.1 every tenant of v0.4 has an organization of its own, so "the platform's
ceiling on tenant T" and "the platform's ceiling on T's organization" mean the same thing.

| Moment | New tables | A binary of v0.4.1 | A binary of v0.5 |
|---|---|---|---|
| Migration 0025 | filled by `governance_convert()` from the old ones | unchanged: reads and writes the old tables | reads the new tables; governance **writes** answer `409 upgrade_pending` |
| Until completion | the worker runs `governance_convert()` each pass: the new tables follow every change a v0.4.1 binary makes | may still change platform limits and tenant grants | enforces the mirrored ceilings; reads work |
| `pandokos upgrade complete` (or the next worker pass after it) | last mirror, then `governance_state.converted_at` is set | no longer runs | governance writes open; `platform_limit_rule` is never read again |

What the mirror does (function `governance_convert`, plan part A): an organization holds every model one of
its tenants holds; the platform's rule on a tenant becomes the ceiling on the tenant's organization and keeps
its identifier; the default for every tenant becomes the default for every organization; an organization
counts days and months in the time zone of its first tenant. An organization created by v0.5 during the
roll-out with several tenants that carry the same rule gets the lowest (R-3).

`model_tenant_grant` stays the table the gateway reads: from now on it is the grant of an organization to
its tenant, and both binaries write it. Both binaries therefore see the same grants at once.

Counters during the roll-out: a v0.4.1 gateway counts the platform's ceiling on the tenant's counters, a
v0.5 gateway on the organization's. Day and month counters are rebuilt from the same ledger and agree;
per-minute and concurrency ceilings of the platform are counted by each group of instances for its own
requests until the last v0.4.1 instance stops (R-1, O-1).

### 5.2 Grants in cascade

- New table `model_organization_grant (model_id, organization_id)`: written by the platform.
- `model_tenant_grant`: unchanged shape; written by the organization through `organization_grant_set`,
  which refuses a tenant that is not its own (as unknown) and a model the organization does not hold.
- Invariant: a row of `model_tenant_grant` implies a row of `model_organization_grant` for the tenant's
  organization. v0.5 keeps it at every write; `platform_grant_revoke` removes the organization's grant and
  its tenants' grants in one transaction; the mirror restores it for rows a v0.4.1 binary writes.
- **The gateway's hot path does not change**: `catalog/access.go` still reads `model.availability` and
  `model_tenant_grant` in the tenant's session; the catalogue cache and its notifications are untouched.
- A model of availability `all` reaches every tenant of every organization, as today, without grants; an
  organization cannot withhold it (O-5). The tenant's own restriction (`model:restrict`) is unchanged.

### 5.3 Ceilings: three levels, two counter owners

| Level (name in refusals, events, metrics) | Set by | Table | Counted on | Shown to |
|---|---|---|---|---|
| `platform` | platform, on an organization (or a default for every organization) | `platform_organization_limit` | the **organization's** counters | platform; the organization (read-only) |
| `organization` | organization, on a tenant (or a default for its tenants) | `organization_limit_rule` | the **tenant's** counters | the organization; the tenant (read-only) |
| `tenant` | tenant | `limit_rule` (unchanged) | the tenant's counters | the tenant |

- **The organization's ceiling on a tenant takes the place the platform's rule on a tenant had** in the
  tenant's rule set: `NewScopedRuleSet` already merges an upper rule and the tenant's rule of the same
  scope and metric into one counter with the lower maximum (ADR 0049); the upper rule is now of level
  `organization`. A row for the tenant replaces the organization's default of the same provider, model,
  metric and currency. Nothing changes in the store for this level.
- **The platform's ceiling is a second owner in the same store.** The counter store keys every counter by
  an owner identifier, until now always a tenant (`<prefix>:1:{<owner>}:…`). An organization's identifier
  is a UUID of the same generator and is never a tenant's, so the organization's counters are the same
  structures under `{<organization id>}`: limits with `Limit.Tenant = <organization id>`, subject "tenant"
  (code `t`), level `platform`. **No Lua script, no key layout, no wire message of the load queue and no
  method of `Store` changes** (ADR 0078, amended).
- Rule set: `RuleSet.Parent()` is the organization's set, loaded in the same transaction of the tenant's
  session (`LoadRules`): the platform's defaults and the organization's rows (a row replaces the default of
  the same scope), the organization's time zone (`organization_limit_setting`, UTC without a row). `nil`
  when the organization has no ceiling: such a request does exactly what it does in v0.4 (T-1558).

### 5.4 Admission of one request

`resolver/limits.go` runs the half "rules → unpriced filter → Ensure → Reserve" once per owner:

1. Parent (organization) first, when there is one. Refused → the request is refused with level `platform`;
   nothing was reserved for the tenant.
2. Tenant. Refused, or a store error → the organization's reservation is released, then the refusal (level
   `organization` or `tenant`: the rule that set the maximum of the refusing counter, tie → `organization`).
3. Settlement and release go to both owners with the same amounts.

Properties: never over-admits at any level (a reservation is held at the parent before the child is asked);
a refusal at the child may hold capacity of the parent for the length of one store round trip; one more
round trip only for tenants whose organization has a ceiling. Two owners are two hash slots: there is no
atomic reservation across them, and none is needed for the bound above.

**Currency (D-8).** A cost counter counts usage in the currency of its rule, as today. The API accepts a
cost ceiling of level `platform` or `organization` only in the organization's billing currency, and refuses
one while the organization has none. An organization's cost ceiling on a tenant applies when the tenant's
active currency is that currency; otherwise it is not counted and not refused, and the totals show the
tenant's usage on rows of its own currency (ORG-20). Converted rows keep the currency they had.

**Refusal (ORG-19).** `gateway.LimitRefusal.Level` is `platform`, `organization` or `tenant`. For
`organization` and `tenant` the problem body and the headers are those of today. For `platform` the body
names the level, the metric, the scope (provider, model) and `Retry-After`/reset, and **omits `limit` and
`remaining`**: they are the organization's total, which is the sum of the sibling tenants' usage. The
problem code is the existing one; no new code.

### 5.5 The organization's counters and the ledger

- **Loading.** The gateway has no organization session (13.1): as for a tenant on a cold store, it asks the
  worker through the load queue (`LoadServer`), naming the owner. The worker's ledger is
  `limits.OwnerLedger`: it asks `pandokos.organization_known(id)` once per identifier (cached for the life
  of the process; an identifier never changes kind) and reads either the tenant's ledger, as today, or
  `pandokos.organization_usage_for_limits(from, live_from, to)` in the organization's session: the sum over
  the organization's tenants of what the tenant's query returns, by minute, provider, model and currency,
  without principal and key.
- **Cache loss, generation, fold, rebase, lease, sweeper** (ADR 0051, 0078) apply to an organization owner
  as to a tenant: a flushed store is reloaded from the ledgers before the first reservation; the periodic
  rebase replaces the counter by the ledger's sum.
- **Periods** of day and month ceilings of level `platform` follow the organization's time zone.
- **Deleting a tenant** removes its ledger: at the next rebase the organization's current period loses
  that tenant's usage (R-4).
- **Order of locks and calls**: organization owner, then tenant owner, in every code path; release in the
  reverse order. The store takes no lock across owners.

### 5.6 Limit events

- Threshold reached or exhausted on a counter of a **tenant** → `limit_event` in the tenant's session, as
  today; `rule_level` is `tenant` or `organization` (the check is widened by one value). The kernel's
  trigger writes the tenant's event as before and, for `organization`, the same fact in the organization's
  log.
- On a counter of an **organization** → `pandokos.organization_ceiling_event(...)`: an event in the
  organization's log, written once per rule, period, kind and percent whatever instance sees it first
  (dedup key). Nothing is written in any tenant's log.
- `EventWriter` chooses by the level of the limit. After the conversion no `limit_event` of level
  `platform` is written; old rows stay readable.

### 5.7 Usage totals and transparency

- Source: `usage_rollup` (hourly, UTC, per tenant) only. No definer function reads `usage_record`
  for a report. The answer carries `complete_until`: the lowest rollup watermark among the tenants read.
- `pandokos.organization_usage_report(from, to, period)`, organization session: one row per tenant, period
  start, provider, model and currency with requests, input and output tokens, cost and the number of
  requests without a price. `pandokos.platform_usage_report(from, to, period, organization)`, platform
  scope: the same summed per organization; **the function returns no row and no column of a tenant**.
- Periods: `hour`, `day`, `month` (UTC) or `total`; at most 400 days. Report: JSON page. Export: NDJSON or
  CSV stream of the same rows. Each row says whether its currency is the organization's billing currency
  (`billing_currency: true|false`); nothing is converted or added across currencies.
- Permissions: `organization_usage:read`, `platform_usage:read`.
- What the organization cannot reach: `usage_record`, principals, keys, metadata, the tenant's limit
  events and price lists have no organization policy and no organization route (T-1568).
- **Transparency (ORG-21).** `GET /v1/me` of a tenant principal gains `organization {id, name,
  display_name}` and `usage_totals_read_by: "organization"`, from the definer function
  `pandokos.tenant_organization()`. `getOwnOrganization` gains `usage_totals_read_by: "platform"`. The
  operations guide states the rule once (ADR 0093).

### 5.8 The event log of an organization

- Tables `organization_outbox_event` and `organization_outbox_stream` (kernel). **Writers take no lock that
  another writer waits for**: a row is appended with `seq` NULL in the transaction of the fact;
  `pandokos.organization_outbox_sequence()` numbers the committed rows under the lock of the organization's
  stream row. The relay and the export call it before they read, so "seq > n" never misses a row. This
  avoids a lock order between the stream and the audit chains of three levels (D-12).
- Types (CloudEvents `type`; schemas in `internal/kernel/outbox/schema`):

| Type `io.pandokos.organization.…` | Written by | `data` |
|---|---|---|
| `tenant_created.v1` | trigger on `organization_tenant` (insert) | `tenant_id`, `name`, `external_reference`? |
| `tenant_suspended.v1`, `tenant_reactivated.v1` | `tenant_guard` (active ↔ suspended, whoever does it) | the same |
| `tenant_deletion_requested.v1`, `tenant_deletion_cancelled.v1`, `tenant_deleted.v1` | `tenant_deletion_outbox` | `tenant_id`, `external_reference`?, `requested_at`, `not_before` / `completed_at` |
| `limit_threshold_reached.v1`, `limit_exhausted.v1` | `limit_event_outbox` (`level: organization`, with `tenant_id`, `limit_event_id`) or `organization_ceiling_event` (`level: platform`) | `level`, `rule_id`, `provider`?, `model`?, `metric`, `currency`?, `period {start, end}`, `percent`?, `limit` or `amount`, `observed` |

- `tenant_guard` is not a definer function and runs as whoever changes the tenant; it calls
  `organization_tenant_event`, which refuses any call that does not come from a trigger.
- Retention: `organization_outbox_retention(before)` with `events.retention`, by the worker.
- A tenant that has no organization yet (created by v0.4.1, adopted at the next pass) writes no event
  before its adoption; the adoption writes `tenant_created`.

### 5.9 The webhook of an organization

- **One per organization**: table `organization_event_webhook` (address, enabled, sealed secret, previous
  secret with expiry, cursor, back-off, lease, last outcome, skipped count). It receives every type.
- **Signature**: Standard Webhooks, as tenant destinations (`outbox.Sign`, `outbox.Key`, secret
  `whsec_…`, headers `webhook-id`, `webhook-timestamp`, `webhook-signature`); during a rotation both
  secrets sign. Envelope: `outbox.Render` with `Envelope.OrganizationID` (CloudEvents extension
  `organizationid`) and, for tenant events, `tenantid`.
- **Delivery**: `outbox.OrganizationRelay`, a worker job: `organization_webhooks_due(n)` in platform scope
  gives organization identifiers only; per organization, in its session: sequence, lease, read the events
  after the cursor, `Deliverer.Send` (the egress rules and `events.webhook.private_hosts` of ADR 0071),
  settle. Retries with `outbox.Backoff`; after `events.delivery.max_attempts` the event at the head is
  **skipped**: the cursor moves, `skipped_events` and `last_skipped_seq` are set, a warning is logged. The
  organization recovers what it missed from the export (`…/events/export?after=<seq>`). No dead letters, no
  replay, no test request (D-13). The tenant relay is untouched.
- **Secret**: sealed with the organization's key-encryption key directly
  (`vault.Keyring.SealOrganizationSecret`, form `0x04 | key version | nonce | ciphertext | tag`, AES-256-GCM,
  additional data `pandokos/osec/v1`, the organization, the purpose `event-webhook`, the version). The admin
  role cannot read the sealed columns; the worker opens them to sign. When the organization's key rotates,
  the rewrap pass seals the webhook's secrets again under the active version; `organization_kek_retire`
  does not retire a version that still seals one. The erasure of an organization deletes the webhook and
  the log before its keys.
- No new configuration key: `events.*` of ADR 0071 and 0072 apply.

### 5.10 Permissions and roles

| Permission | Scope | Owner | Rank | Holders besides the level's admin |
|---|---|---|---|---|
| `organization_grant:read` | organization | gateway | 1010 | organization-auditor, organization-billing |
| `organization_grant:write` | organization | gateway | 1020 | |
| `organization_limit:read` | organization | gateway | 1030 | organization-auditor, organization-billing |
| `organization_limit:write` | organization | gateway | 1040 | organization-billing |
| `organization_limit:delete` | organization | gateway | 1050 | organization-billing |
| `organization_usage:read` | organization | gateway | 1060 | organization-auditor, organization-billing |
| `platform_usage:read` | platform | gateway | 1070 | platform-auditor |
| `organization_event:read` | organization | kernel | 1080 | organization-auditor |
| `organization_event:write` | organization | kernel | 1090 | (D-16) |

`platform_limit:*` and `catalog:write` keep their names; their descriptions say "organizations".
`organization-billing` holds exactly `organization_usage:read`, `organization_limit:read|write|delete`,
`organization_grant:read` (proposal §5). No permission of this sprint is usable in a tenant.

### 5.11 Administration API

All under tags with `x-pandokos-owner`. **G** = llm-gateway, **K** = kernel. A write before the conversion
answers `409 upgrade_pending`. Every route under `/v1/organizations/{organization}` answers `404` for an
organization that is not the caller's, as 13.1 defined.

| Operation | Method and path | Permission | Owner |
|---|---|---|---|
| `listModelGrants` (changed: organizations) | GET `/v1/models/{model}/grants` | `catalog:read` | G |
| `grantModel`, `revokeModelGrant` (changed: path names the organization) | PUT, DELETE `/v1/models/{model}/grants/{organization}` | `catalog:write` | G |
| `listOrganizationModelGrants` | GET `/v1/organizations/{organization}/model-grants` | `organization_grant:read` | G |
| `grantOrganizationModel`, `revokeOrganizationModel` | PUT, DELETE `/v1/organizations/{organization}/model-grants/{model}/tenants/{tenant}` | `organization_grant:write` | G |
| `listPlatformLimits`, `createPlatformLimit`, `getPlatformLimit`, `updatePlatformLimit`, `deletePlatformLimit` (changed: member `organization` replaces `tenant`) | `/v1/platform-limits`, `/v1/platform-limits/{rule}` | `platform_limit:*` | G |
| `getOrganizationLimitTimeZone`, `setOrganizationLimitTimeZone` | GET, PUT `/v1/organizations/{organization}/limit-time-zone` | `platform_limit:read`, `platform_limit:write` | G |
| `listOrganizationPlatformLimits` | GET `/v1/organizations/{organization}/platform-limits` | `organization_limit:read` | G |
| `listOrganizationLimits`, `createOrganizationLimit`, `getOrganizationLimit`, `updateOrganizationLimit`, `deleteOrganizationLimit` | `/v1/organizations/{organization}/limits`, `…/limits/{rule}` | `organization_limit:*` | G |
| `listTenantOrganizationLimits` (replaces `listTenantPlatformLimits`, removed) | GET `/v1/tenants/{tenant}/organization-limits` | `limit:read` | G |
| `getOrganizationUsageReport`, `exportOrganizationUsage` | GET `/v1/organizations/{organization}/usage-report`, `…/usage-export` | `organization_usage:read` | G |
| `getPlatformUsageReport`, `exportPlatformUsage` | GET `/v1/platform-usage-report`, `/v1/platform-usage-export` | `platform_usage:read` | G |
| `getOrganizationEventWebhook`, `putOrganizationEventWebhook`, `deleteOrganizationEventWebhook` | GET, PUT, DELETE `/v1/organizations/{organization}/event-webhook` | `organization_event:read` / `:write` | K |
| `rotateOrganizationEventWebhookSecret` | POST `…/event-webhook/rotate-secret` | `organization_event:write` | K |
| `exportOrganizationEvents` | GET `/v1/organizations/{organization}/events/export` | `organization_event:read` | K |
| `getMe`, `getOwnOrganization` (changed: §5.7) | | | K |

Removed at once, everywhere (handler, CLI, SDK suites, documents): `listTenantPlatformLimits`; the member
`tenant` of platform limits; the tenant in the path of model grants. New problem code: `model_not_granted`
(409: the organization does not hold the model). Schemas and parameters: plan part C3.

Audit: a platform write on an organization's grants or ceilings is a row in the platform's log and in the
organization's; an organization's write on a tenant's grants or ceilings is a row in the organization's log
and in the tenant's; the webhook's writes are rows of the organization's log and never carry the secret.
Actions: `model_grant.grant|revoke` (platform, with `tenant_grants_removed`), `organization_grant.grant|revoke`,
`platform_limit.create|update|delete`, `organization_limit_time_zone.set`,
`organization_limit.create|update|delete`, `organization_event_webhook.put|rotate|delete`,
`organization_usage.export`, `platform_usage.export`, `organization_event.export`, `governance.convert`.

### 5.12 Documents, CLI, lifecycle

- **Declarative documents.** Platform document: `model_grants` and `platform_limits` name organizations
  (a member `tenant` is rejected with the path of the member); new section `organization_limit_time_zones`.
  Organization document (13.1): new sections `model_grants` (model → tenants) and `limits`, owned by the
  gateway; `event_webhook` (address and enabled; the secret is never in a document), owned by the kernel.
  Tenant document: unchanged.
- **CLI.** `pandokos organization grants|limits|usage|events|webhook …`, `pandokos platform usage …`;
  `pandokos model grant|revoke` and `pandokos platform-limit …` take `--organization`; `pandokos upgrade
  status` prints `governance: mirrored|converted` and `upgrade complete` prints what was converted.
- **Erasure of a tenant**: the gateway's `Lifecycle.Erase` deletes the tenant's rows of
  `organization_limit_rule`; its grants go as today. **Erasure of an organization**: the kernel deletes
  webhook and log; the gateway's worker job `governance` (convert while pending, then `governance_purge`)
  removes the grants, ceilings and settings of deleted organizations.
- **Move of a tenant between cells** (v0.4 tool): carries `model_tenant_grant` as today; it does not carry
  the organization's ceilings on the tenant and says so in its report. 13.4 moves organizations whole.

## 6. Isolation, permissions, security

- **Scopes.** Every new table with `organization_id` has the policy `organization_isolation` and a place in
  `Spec.Organization` (L-25). Tenant sessions read the ceilings that apply to them through
  `pandokos.tenant_organization_id()`, an invoker function over the existing policy `organization_tenant_self`;
  no policy of a tenant-scoped or global table names the organization scope (L-26). The platform scope reads
  no ceiling an organization sets, no event of an organization and no webhook.
- **Definer functions return aggregates and metadata only** (list in plan part A; all in
  `Spec.SecurityDefiner`, all start by turning the erasure and retention settings off, L-22). The two that
  read usage across tenants return sums with no principal, key or request; the platform's returns no tenant.
- **Kernel boundary (ADR 0088).** A function of a module's migration names no table of the kernel: it calls
  `organization_of_tenant`, `organization_tenant_links`, `organization_state`, `organization_time_zones`,
  `upgrade_is_complete`, `organization_limit_event_append` (D-21). The kernel names the organization's event
  types: the literal `io.pandokos.organization.…` in a module's function would read as the table
  `pandokos.organization` to T-R144.
- **Negative tests.** Per new table: isolation tests of the harness for two organizations and their
  tenants. Per new route: the cross-organization test (T-1575), generated from the document so that a route
  added later without one fails.
- **Secrets.** The webhook's secret is generated by the server, returned once, sealed at rest, never logged,
  never in an audit detail, a problem, a metric, a notification or an export; canary test T-1573. Tests
  generate secrets at run time; no fixture holds one.
- **Egress.** The webhook's address passes the checks of tenant destinations (scheme, resolution, private
  ranges unless listed in `events.webhook.private_hosts`, no redirects) at write and at every delivery.
- **Telemetry (OBS-07).** No metric gains an organization or tenant label; no cost or token count per
  organization. The label `level` of the limit metrics gains `organization`. New metric **M82**
  `pandokos_organization_events_total{outcome="delivered|failed|skipped"}`.
- **Log lines** (message; fields): `governance converted` (grants, limits, time_zones, complete);
  `organization webhook delivery failed` (organization_id, status, error, attempt);
  `organization event skipped` (organization_id, seq, type); `organization webhook secret resealed`
  (organization_id, version). No address query string, no secret, no payload.

## 7. Test infrastructure and CI

- Database tests on PostgreSQL 16 (`make db-up`), counter tests on Valkey (`make valkey-up`) and on the
  memory store; the two-owner tests run with `-race`.
- `test/dbtest`: helpers `SeedOrganizationCeiling`, `SeedOrganizationLimit`, `GrantToOrganization`,
  `OrganizationWebhookReceiver` (an `httptest` server that verifies signatures with a secret made in the
  test).
- `test/upgrade`: the world built by the v0.4.1 binary gains tenant grants, a default and a tenant platform
  limit (one per-day rule for a tenant in a non-UTC zone); T-1580.
- `test/compose`: one organization with two tenants and a webhook receiver; T-1581.
- CI: no new job. `make check`, `make test-upgrade`, `make generate-check`, `make secrets` as today.

## 8. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | New kernel migration is `0023_organization_events`; the gateway's unreleased `0023_limit_identity` is renumbered `0024` (text unchanged), the gateway's new one is `0025_governance`, the probe `0026` | T-R140: among the files of a release the kernel's come first; nothing above 0020 is released (O-2) |
| D-2 | New tables mirror the old ones until completion; v0.5 always reads the new ones; governance writes are closed (`upgrade_pending`) until the conversion | one code path in v0.5; a v0.4.1 binary keeps working; the same moment as 13.1 and 13.2 |
| D-3 | Grants: one new table; `model_tenant_grant` becomes the organization's grant; the hot path is unchanged | KISS; no second lookup per request; both binaries agree on grants at once |
| D-4 | The organization's ceiling on a tenant shares the tenant's counter (the slot of the old platform rule); the platform's ceiling is counted on counters owned by the organization in the same store | no change to scripts, layout or wire; "no ceiling changes meaning" holds by construction for one-tenant organizations |
| D-5 | Two reservations, organization first; the first is released when the second refuses | never over-admits; no cross-slot atomicity needed |
| D-6 | The worker loads an organization's counters from `organization_usage_for_limits`; the kind of an owner is asked once (`organization_known`) | the gateway role has no organization session; the load queue already exists |
| D-7 | A refusal of level `platform` carries no `limit` and no `remaining` | they are the sum of sibling tenants |
| D-8 | Cost ceilings of an organization are accepted only in its billing currency; counters count by the currency of the rule | ORG-20 without a currency lookup on the hot path |
| D-9 | An organization has a time zone for its counters, set by the platform, UTC by default, taken from its first tenant at the conversion (O-3) | exact periods after the upgrade |
| D-10 | Totals are read from hourly rollups through two definer functions; periods in UTC; `complete_until` | no detail can leak; bounded cost; one source |
| D-11 | Transparency is two members on existing answers and one paragraph of documentation | ORG-21 asks that the tenant can read it, not a new resource |
| D-12 | Organization events get their sequence from a sequencer, not from a lock in the writer | the writers are triggers of three levels; a shared row lock would order them against the audit chains |
| D-13 | One webhook per organization, all types, skip after the last attempt, export for recovery | ORG-24 is "S"; the tenant's machinery (dead letters, replay, tests) is not asked (O-6) |
| D-14 | The webhook's secret is sealed directly by the organization's key and resealed at rotation | the brief; no data key table for one secret |
| D-15 | `organization_issuer.*` and `organization_user.*` stay audit rows | not in ORG-24's list; the audit log has them |
| D-16 | New permission `organization_event:write` for the webhook; the proposal lists `:read` only | configuring an outbound channel is not reading (O-7) |
| D-17 | Changed operations change at once; no deprecated twin | as 13.1 and 13.2; v0.5 is one release |
| D-18 | Platform documents name organizations; the organization document gains grants, limits and the webhook's address | documents follow the level that owns the data |
| D-19 | Tenant names stay unique in the installation through v0.5 | the unique index belongs to schema 20; a v0.4.1 binary resolves tenants by name (O-4) |
| D-20 | Rows of deleted organizations are purged by a gateway job; a tenant's ceilings by its erasure | the kernel's erasure cannot name a module's table |
| D-21 | The kernel offers functions to modules' migrations; the kernel names organization event types | ADR 0088 and T-R144 as written |
| D-22 | `availability = all` is not subject to organization grants | CAT-05: "to all organizations or to selected ones" |

## 9. Tests

IDs continue after T-1531 and T-R145. "db" = PostgreSQL; "store" = memory and Valkey; "api" = administration
API with database; "gw" = gateway with fake provider.

| ID | Kind | What it proves |
|---|---|---|
| T-1532 | unit | L-24 has no finding on 0023 and 0025; versions are unique and the kernel's file precedes the gateway's (T-R140 holds after the renumbering) |
| T-1533 | db | Harness: the seven organization-scoped tables and `governance_state` pass the isolation and grant matrix for two organizations |
| T-1534 | db | A tenant session reads the platform defaults and its organization's ceilings, its organization's defaults and its own rows; nothing of a sibling, of another organization, or without a session |
| T-1535 | db | `organization_limit_rule`: a foreign tenant is refused; the tenant is immutable; at most 200; organization B neither reads nor changes A's rows |
| T-1536 | db | The platform scope reads no organization rule, event or webhook |
| T-1537 | db | `organization_grant_set` (held, not held, foreign tenant, twice), `platform_grant_revoke` (cascade, NULL when none), `organization_tenant_grants` (own tenants only) |
| T-1538 | db | `governance_convert`: mirror of a seeded v0.4 database; a second run rewrites nothing and notifies nothing; inserts, updates and deletes of the old tables are followed; several tenants → lowest; after completion final, later changes ignored; scope and role refusals |
| T-1539 | db | Totals: organization rows per own tenant; platform rows per organization with two tenants summed into one; filter; periods; `complete_until`; scope refusals; the tenant setting is restored; inner functions are not executable |
| T-1540 | db | `organization_usage_for_limits` equals the sum of its tenants' ledger query across the rollup watermark; worker only |
| T-1541 | db | Lifecycle events: created, suspended, reactivated (by platform, by organization, by a v0.4.1-shaped statement), deletion requested, cancelled, deleted; none for a tenant without organization; `organization_tenant_event` refuses a direct call |
| T-1542 | db | Sequencer: order of recording; two writers in open transactions do not wait for each other; a row committed after a call gets a higher number; a reader after a call misses none; idempotent; needs the organization session |
| T-1543 | db | The log is append-only for every runtime role with and without the retention setting; the owner cannot renumber; retention removes; TRUNCATE refused |
| T-1544 | db | `limit_event` of level `organization` → both logs, without the subject in the organization's; other levels → the tenant's only |
| T-1545 | db | `organization_ceiling_event`: once per rule, period, kind, percent; a rule of another organization writes nothing; the admin role cannot execute |
| T-1546 | db | Webhook: column grants; guard (cursor at the head, rotation keeps the previous secret, reseal leaves the columns); isolation; `organization_webhooks_due`; `organization_session_kek` |
| T-1547 | db | `organization_kek_retire` waits for the webhook's secrets; `organization_erase` removes webhook, log and stream; `governance_purge`; a tenant's erasure removes its ceilings |
| T-1548 | db | The statements of a v0.4.1 binary (tenant create and suspend, platform limit and grant writes, limit event of level `platform`) succeed on schema 25 |
| T-1549 | unit | Rule set: the organization's ceiling shares the counter with the tenant's rule (lower wins, tie → organization); a tenant row replaces the default; the parent set (default, own, zone, level `platform`, owner = organization) |
| T-1550 | unit | Currency: an organization ceiling in another currency than the tenant's is not applied; the platform's counts by its currency |
| T-1551 | store | Order and compensation: organization then tenant; a tenant refusal or store error releases the organization's reservation; an organization refusal reserves nothing; settle and release reach both |
| T-1552 | store, race | Two tenants of one organization under concurrency: the admitted sum never exceeds the platform's ceiling, though the tenants' ceilings sum above it |
| T-1553 | gw | Refusals: golden bodies and headers for the three levels; level `platform` has no `limit`, no `remaining` and nothing of another tenant |
| T-1554 | store, db | Cold and flushed store: the organization's counters are loaded through the worker from the tenants' ledgers; fold, rebase and generation work for an organization owner; `OwnerLedger` asks the kind once |
| T-1555 | gw | Notifications: each change of §5.3's tables reaches the gateways it concerns within the cache TTL |
| T-1556 | gw, db | Events: organization level → `limit_event` and both logs; platform level → one organization event across two gateway instances, none in a tenant's log |
| T-1557 | unit | Metrics: `level` takes the three values; no metric has an organization or tenant label; M82 |
| T-1558 | store | A tenant whose organization has no ceiling makes exactly the store calls of v0.4 |
| T-1559 | api | Platform grants to organizations: list, grant, revoke with cascade and audit in both logs; unknown organization 404 |
| T-1560 | api | Organization grants to tenants: list, grant, revoke; `model_not_granted`; foreign tenant 404; audit in organization and tenant |
| T-1561 | gw | A selected model is callable only with both grants; the platform's revoke cuts it for every tenant of the organization |
| T-1562 | api | Platform limits on organizations: CRUD, default, cost only in the billing currency, `tenant` member rejected; the organization's time zone |
| T-1563 | api | Organization limits: CRUD, validation, currency, the cap of 200, unknown tenant 404, audit |
| T-1564 | api | Read views: the organization reads the platform's ceilings on it; the tenant reads its organization's ceilings on it; `listTenantPlatformLimits` is gone |
| T-1565 | api | Before the conversion every governance write answers `409 upgrade_pending` and every read works; after `upgrade complete` writes work |
| T-1566 | api | Organization usage report and export (NDJSON, CSV): rows per tenant, `billing_currency` flag, `complete_until`, validation |
| T-1567 | api | Platform usage report and export: rows per organization, no tenant in any row, filter |
| T-1568 | api | ORG-21 negatives: no organization role reaches a usage record, a principal, a key, metadata, a tenant's limit event or price list; the report schema has no such member |
| T-1569 | api | Transparency: `getMe` of a tenant principal, `getOwnOrganization` |
| T-1570 | api | Webhook: put (secret once), get (never), rotate (previous valid until), delete; address checks; audit without the secret |
| T-1571 | api, db | Delivery: signature verifies; both signatures during rotation; envelope; order; retry and back-off; skip after the last attempt; disabled; two workers deliver once |
| T-1572 | api | Export of events: `after`, `limit`, includes skipped events, sequences first |
| T-1573 | api | Canary: the webhook's secret appears in no log, problem, audit detail, metric, notification or export, and not in clear in the database |
| T-1574 | db | Rotation of the organization's key: the secret is resealed, the old version retires, deliveries verify |
| T-1575 | api | Every route under `/v1/organizations/{organization}` added here refuses another organization's principal as not found; platform routes refuse organization principals |
| T-1576 | unit | Role matrix golden; no-escalation; `organization-billing` holds exactly its five permissions |
| T-1577 | api | Documents: platform and organization sections apply, plan and are idempotent; `tenant` in a platform section is rejected; the webhook section never carries a secret |
| T-1578 | cli | The commands of §5.12 |
| T-1579 | unit | Every organization event type has a schema, is registered, and the payloads of T-1541, T-1544, T-1545 validate |
| T-1580 | upgrade | v0.4.1 world → roll → mixed fleet enforces the same ceilings → v0.4.1 writes are followed → complete → converted; day periods and rule identifiers unchanged |
| T-1581 | compose | Two tenants exhaust their organization's platform ceiling; the receiver gets the signed events |
| T-1582 | db | A tenant move reports the organization ceilings it does not carry |
| T-R146 | repo | Ownership: the new tables have owners; no function of a module's migration names a kernel table or the literal `io.pandokos.organization` |
| T-R147 | repo | The reference lists every organization event type, M82 and the audit actions of §5.11 |

### Changed tests of earlier sprints

- Tests of `listTenantPlatformLimits`, of platform limits and model grants that name a tenant, and their
  SDK suites: rewritten on organizations (same assertions on the organization of the tenant).
- Goldens: role matrix (13.1: "organization-billing holds no permission"), permissions reference, limit
  refusal bodies (a `platform` refusal loses `limit` and `remaining`), declarative fixtures.
- `upgrade_0023_db_test.go` → `upgrade_0024_db_test.go`; the tests that name `0024_probe.sql` → `0026`.
- Limit tests that expect level `platform` on a tenant's counter: the level is `organization` when the
  rule comes from the organization; fixtures seed through the new helpers.

### Requirement coverage

| Requirement | Tests |
|---|---|
| ORG-18, CAT-05 | T-1537, T-1538, T-1559 to T-1561, T-1577 |
| ORG-19, LIM-04 | T-1534, T-1535, T-1538, T-1549, T-1551 to T-1558, T-1562 to T-1565, T-1580 |
| ORG-20 | T-1550, T-1562, T-1563, T-1566 |
| ORG-21, USE-06, USE-07 | T-1539, T-1566, T-1568, T-1569 |
| ORG-22 | T-1539, T-1557, T-1567 |
| ORG-24 | T-1541 to T-1547, T-1570 to T-1574, T-1579, T-1581 |
| AUD-05 | T-1559, T-1560, T-1562, T-1563, T-1570 |
| Isolation of the sprint | T-1533, T-1536, T-1573, T-1575, T-1576, T-R146 |

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check test-upgrade generate-check secrets` pass; the CI-only suites are
  green on the pull request.
- Every new table is in the harness; every new route has its negative test; the role matrix golden and the
  permissions reference are regenerated and reviewed.
- A v0.4.1 binary runs against schema 25 in the upgrade suite before and after `governance_convert`.
- ADR 0092 to 0094 and the amendments are merged with status `proposed`; the reference (API, permissions,
  events, metrics, audit actions, problem codes, configuration) and the operations guides (limits, usage,
  events, upgrade) describe the three levels; the draft release notes of v0.5 list the changed operations.
- No line that gitleaks reports; no secret in a fixture; canary T-1573 passes.
- The verification of plan part F was done by an agent that wrote none of the parts.
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **13.4** moves a tenant between organizations: `organization_limit_rule` rows of the tenant are dropped or
  re-created by the target; the tenant's grants must be held by the target organization; the source's and
  the target's counters are rebased (the ledger moves with the tenant); the event log gets "tenant left"
  and "tenant joined" types. Moving an organization between cells carries the seven tables of this sprint;
  the webhook's secret travels sealed with the organization's key. The organization's retention includes
  its event log (`events.retention` applies until then).
- **Events of identity** (`organization_issuer.*`, `organization_user.*`) can join the stream by adding
  types and one call of `organization_outbox_append` each; nothing else changes.
- **The first migration that is not rolling** drops `platform_limit_rule`, `governance_state`, the owner
  policies of 0025 on the old tables, and may make tenant names unique per organization (O-4).
- **Epic 10 (console)**: the organization's pages read §5.11; totals come with `complete_until`.
- **A sign-in provider of an organization** (13.2 O-2) is unaffected.

## 12. Risks and open points

### What was verified while designing

On PostgreSQL 16.16 of the test rig (`local/testdb`), 2026-12-15, with drafts of both migrations that are
the text of plan part A:

- **Empty schema**: migrations 0001 to 0022, the draft `0023_organization_events`, the gateway's
  `limit_identity` as 0024 and the draft `0025_governance` apply in order as `pandokos_owner`, each in one
  transaction.
- **A database as v0.4 leaves it** (0001 to 0020, then two tenants, one with a time zone and a currency, a
  provider, two models, one tenant grant, a default and two tenant platform limits, rollup rows; then 0021
  to 0025): the conversion gives each organization its tenant's grant and ceilings with the old
  identifiers, the default, and the time zone.
- **Exercised by role and scope** (`SET ROLE` to the runtime roles): the mirror follows a v0.4-shaped
  insert and delete and is final after `upgrade_complete`; tenant sessions read only the ceilings that
  apply to them; an organization cannot name a foreign tenant or another organization's row; the platform
  scope reads no organization rule, event or webhook; grants (held, not held, foreign tenant, cascade);
  both usage reports and the usage for counters, with their scope refusals; lifecycle events from a
  v0.4-shaped `UPDATE` of a tenant's state, from `organization_tenant_create` and from a deletion request
  and its cancellation; the sequencer; the append-only guard for every role and for the owner; the limit
  event of level `organization` in both logs; the ceiling event written once; the webhook's column grants,
  guard, due list and the organization key function; `organization_kek_retire` waiting for a reseal;
  retention; that every definer function starts with the settings off, has the search path, and none is
  executable by PUBLIC.
- **L-24** (`LintRollingMigration`, run through a build overlay, no file added to the repository): no
  finding on 0023, 0024, 0025 with `compatible-from 20`.
- **T-R144 by script**: no function of either draft names tables of both owners (this found the event type
  literal of D-21 before it was moved to the kernel).

**Not verified**: any Go code; the isolation harness (`Spec`) on the new tables; the new body of
`organization_erase`, `governance_purge` with a deleted organization, the completed-deletion event and the
tenant-erasure policy (applied, not exercised); the sequencer under concurrent writers; the two-owner
reservation on Valkey; a real v0.4.1 binary against schema 25 (its statements were imitated by hand);
`sqlc` on the new statements; the OpenAPI text. The scratch databases and roles were removed.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | During the roll-out a per-minute or concurrency ceiling of the platform is counted separately by v0.4.1 and v0.5 gateways: up to twice the ceiling for the length of the roll-out | stated in the upgrade guide; day and month ceilings are exact; O-1 |
| R-2 | The largest sprint of the epic: two migrations, the admission path, a new outbound channel | parts are independent after C3; second reviews on A, C2, C4, C8; split offered in O-8 |
| R-3 | An organization created during the roll-out with several tenants carrying the same old rule gets the lowest as its ceiling: tighter than before | only possible between migration and completion; the conversion's audit row records counts only (grants, limits, time zones), not which rules were merged: list the organizations of several tenants before completion; runbook: create multi-tenant organizations after completion |
| R-4 | Erasing a tenant lowers its organization's counters for the current period at the next rebase | documented; the alternative (keeping totals of erased tenants) contradicts erasure |
| R-5 | A tenant refusal after an organization reservation holds organization capacity for one round trip; under a storm of tenant-level refusals the organization's per-minute counter sees short spikes | release is immediate; windows count settled and reserved; T-1551 bounds it |
| R-6 | `platform_usage_report` over thousands of tenants calls one function per tenant | rollups only, 400 days at most, export streamed; measured in C6 with 2 000 tenants, a finding if above 5 s |
| R-7 | An event skipped after the last attempt is not delivered | counted, logged, visible on the webhook, recoverable from the export (D-13) |
| R-8 | Replacing `tenant_guard` (schema 1) changes a function every binary runs | same signature; body verbatim plus one call; a v0.4-shaped update was exercised; T-1548 |
| R-9 | Converted cost ceilings whose currency is not the organization's billing currency keep working but cannot be re-created through the API | listed by `upgrade status`; documented |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | Rolling window: accept R-1, or make v0.5 gateways enforce the old rules on tenant counters until completion (a second rule path and its tests) | **Accept R-1.** The window is the roll-out; the second path would be thrown away in the same release |
| O-2 | Renumber the gateway's unreleased 0023 to 0024 so the kernel's new file precedes it, or relax T-R140 to allow a kernel file after a module's | **Renumber.** Nothing above 0020 is released; the rule stays simple |
| O-3 | Time zone of an organization's day and month counters: a setting per organization (UTC default, first tenant's zone at conversion), or UTC only | **Setting per organization.** UTC only would move the day boundary of converted ceilings |
| O-4 | Tenant names unique per organization now (13.1 O-6) | **No: installation-wide through v0.5.** The index is part of schema 20 and a v0.4.1 binary finds tenants by name; decide with the first non-rolling migration |
| O-5 | May an organization withhold a model of availability `all` from a tenant | **No.** `all` means every tenant; the platform uses `selected` when organizations should choose |
| O-6 | Webhook: skip after the last attempt with recovery by export, or dead letters and replay as for tenants | **Skip and export.** Add the rest when someone asks |
| O-7 | A separate permission `organization_event:write`, or the webhook under `organization_event:read`'s holder set plus `organization:write` | **Separate permission**, held by `organization-admin` only |
| O-8 | One sprint, or split | **One sprint.** If split: 13.3a = grants, ceilings, totals and the event log; 13.3b = plan parts C7 and C8 (the webhook and its delivery); the kernel migration stays whole in 13.3a, because the ceilings write events |
| O-9 | `platform_usage:read` for `platform-auditor` | **Yes**: it already reads limits and the catalogue; cost totals per organization are the platform's own data (ADR 0093) |

### Maintainer decisions on the open points (2026-12-15)

| # | Decision |
|---|---|
| O-1 | **Accept R-1**: during the roll-out platform per-minute and concurrency ceilings may be counted separately by v0.4.1 and v0.5 gateways; stated in the upgrade guide |
| O-2 | **Renumber** the gateway's unreleased `0023_limit_identity.sql` to `0024`; T-R140 unchanged |
| O-3 | **A time zone per organization** (UTC default, the first tenant's zone at conversion) |
| O-4 | **Tenant names stay unique in the installation through v0.5**; per organization is decided with the first non-rolling migration |
| O-5 | **No**: a model of availability `all` reaches every tenant |
| O-6 | **Skip after the last attempt, recovery by export**; no dead letters or replay for the organization webhook |
| O-7 | **Separate permission `organization_event:write`**, held by `organization-admin` only |
| O-8 | **One sprint** |
| O-9 | **Yes**: `platform-auditor` holds `platform_usage:read` |

## 13. As built

Decisions taken while implementing and reviewing the sprint, for the maintainer to validate. The migrations above
0020 are unreleased and were edited in place.

### Part A and its review

- **The conversion waits for every tenant to have an organization.** `governance_convert()` does not set
  `converted_at` while a tenant-scoped row of `platform_limit_rule` or `model_tenant_grant` names a tenant with no
  organization (a tenant a v0.4.1 instance created after the last adoption). `pandokos upgrade complete` and the
  worker's job adopt the tenants first, then convert; the command repeats the pair up to five times and fails with
  a clear error if the conversion is still open.
- **`organization_ceiling_event`** writes only for an organization that is `active` or `suspended`, and, in a
  tenant session, only for the tenant's own organization.
- **`tenant_is_closed()`** (new) answers only in platform scope, for a tenant the organization owns, or for the
  session's own tenant; any other tenant reads as open, like an unknown one. The order of the checks in the ceiling
  guard is unchanged, because the platform scope must still see `tenant_open`.
- **A new webhook starts at the head of the log**: the guard numbers the log before it takes the cursor. A reseal
  drops a previous secret that has expired.
- **The foreign key from `organization_outbox_event.tenant_id` to `tenant` is dropped**: the release of a moved
  tenant removes its row and the organization's log keeps what it recorded.
- `PutOrganizationEventWebhook` tells a creation by `created_at = updated_at` (the admin role cannot select `xmax`).
- The two new rule tables keep the UPDATE grants of the design; the row guards set `updated_at`.

### Implementation

- **The upgrade-pending gate** is `governance.Gate`, which delegates to `governance.Converted` and caches only
  `true` (the state is final).
- **A model of availability `all`** can be granted (the grant matters if it becomes `selected`) and cannot be
  withheld (O-5).
- **Write targets.** Grants, ceilings and the time zone are written only on an `active` or `suspended`
  organization; `deleting` and `deleted` answer 404, by identifier as by name.
- **Read views.** A row of the tenant or of the organization hides the default of the same provider, model, metric
  and currency; the organization's view of the platform's defaults lists cost defaults only in its billing
  currency.
- **Currencies.** A cost ceiling of an organization is in its billing currency (400 otherwise, and for an
  organization with none). A cost ceiling of the platform counts only the tenants whose active currency is its
  currency; other tenants are neither counted nor refused. The loader keeps a platform cost default only in the
  organization's billing currency.
- **Refusals name the level** in a new header, `X-Pandokos-Limit-Level` (`platform`, `organization`, `tenant`), on
  every limit refusal that carries the limit headers. It is additive: the upgrade test asserts that a refusal after
  the upgrade equals the one before plus that header. A refusal of level `platform` carries no limit, remaining or
  currency.
- **The capability check** evaluates the organization's ceilings against the organization's sum:
  `organization_usage_for_limits` is also executable by `pandokos_admin`, in organization scope only, through a
  required `OrganizationLedger` option. The answer stays `available`/`exhausted` with no figures.
- **The organization's counters are out of reach of a v0.4.1 worker** (sprint review, finding 1): organization
  owners have their own load queue and period index in the counter store, which v0.4.1 workers never read. The
  roll-out guide requires one v0.5 worker before the first v0.5 gateway; without one, a load of an organization's
  counters times out and `limits.on_store_failure` applies. Counting the platform's ceilings on the tenants'
  counters until completion was rejected: organizations with several tenants can exist before completion.
- **The mirror follows revokes**: before the conversion, an organization grant that no tenant of the organization
  holds is removed.
- **Tenant move.** At import, the grants of the tenant that the destination organization does not hold are dropped
  and listed in the report, like the organization ceilings that are not carried.
- **The organization's key** is created on demand (`Keyring.EnsureOrganizationKey`) by the first webhook put or
  rotation, after the upgrade is complete; a write of the sealed secret happens only while its key version is
  active.
- **Webhook.** `localhost` and `*.localhost` are refused at registration unless listed in
  `events.webhook.private_hosts` (stricter than tenant destinations; delivery uses the same egress guard). A secret
  that cannot be opened backs off one minute and does not count towards the skip. A skip, the failure line and
  M82 are emitted only once the settle is recorded. The export counts under the existing `event` export kind and
  takes `tenantref` from the event's data.
- **The recovery script of a lost key** disables an organization's webhook (its secret is lost with the key) and
  reports two new counts.
- **Removed:** the internal `not_implemented` answer used while parts were stubbed, the statements of the v0.4
  tables that v0.5 no longer calls (the SQL mirror follows a v0.4.1 instance), and the `PANDOKOS_STRICT_13_3` gate
  of the API tests.
- **R-6 accepted.** The platform's usage report took about 5.5 s for 2 000 tenants with 30 days of hourly rollups
  (1.44 M rows), dominated by aggregation, not by the number of tenants. The usage guide advises a narrower range
  or the organization filter; a daily rollup is the path if installations need more.
- **R-3.** The conversion's audit row records counts only; the upgrade guide says so.

### Reviews

- Part A: 1 major, 3 minor, 3 nits; round 2 none.
- C7 and C8: 6 minor, 3 nits; round 2 none.
- C4: 4 minor, 3 nits (fixed with the integration).
- C2: 2 major (a tenant in another currency refused on every request; the capability check blind to the
  platform's ceilings), 3 minor, 1 nit; round 2 none.
- Sprint: 1 major (finding 1 above), 5 minor, 3 nits; round 2 none.
- Part F: 12 probes, all caught; two were caught only below the API, and tests were added at the API (the
  platform's usage report per organization; the canary of the webhook secret in the handler's log).
