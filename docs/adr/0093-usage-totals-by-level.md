# 0093. Usage totals by level

- Status: accepted
- Date: 2026-12-16

Records decisions D-10 and D-11 of [sprint 13.3](../../planning/epics/13-organizations/13.3-governance/sprint.md), M-4 and M-18 of
the accepted [organizations design](../../planning/proposals/organizations-high-level-design.md) and the maintainer's answer
O-9 of the sprint; requirements ORG-21, ORG-22, USE-06 and USE-07. **Amends [ADR 0054](0054-usage-data-is-the-tenants.md)**
(who reads usage) and applies [ADR 0055](0055-operational-telemetry-holds-no-tenant-data.md) and
[ADR 0064](0064-usage-rollup-reports-and-exports.md) to two new readers.

## Context

ADR 0054 made usage the tenant's alone: records, limit events and price lists are read by the tenant, and the platform sees
operational indicators with no cost. An organization is the party that is billed for its tenants and the platform is the party
that bills it, so each needs a figure the rule does not give: the organization needs the usage of each of its tenants and the
platform the usage of each organization (ORG-21, ORG-22). Neither needs a request, a caller, a key or a prompt, and giving
either of them a reader of `usage_record` would open to a level above the tenant everything the tenant's own policy closes.

## Decision

1. **The rule.** From v0.5 each level above a tenant reads the **totals of the level directly below it and nothing further
   down**. An organization reads, per tenant, provider, model, currency and period, the number of requests, the token sums and the
   cost of its tenants. The platform reads the same per organization and nothing per tenant. Usage records, principals,
   keys, caller metadata, the tenant's limit events and its price lists have no organization policy and no organization route
   (test T-1568), and the platform's report has no tenant row and no tenant column (T-1539, T-1567).
2. **Source and functions (D-10).** Totals come from the hourly rollups (`usage_rollup`, UTC, per tenant) through two definer
   functions that return sums only: `organization_usage_report(from, to, period)` in the organization's session, one row per
   tenant, period start, provider, model and currency; and `platform_usage_report(from, to, period, organization)` in platform
   scope, the same summed per organization. No definer function reads `usage_record` for a report. Both start by turning the
   erasure and retention settings off and name no table of the kernel (they ask the kernel for the organization's tenants).
3. **Periods, currencies, completeness.** Periods are `hour`, `day`, `month` (UTC) or `total`, over a window of whole hours of at
   most 400 days. Each row says whether its currency is the organization's billing currency (`billing_currency: true|false`);
   nothing is converted or added across currencies, and requests without a price are counted apart (`unpriced_requests`).
   Because the rollup is written after the ledger, the answer carries `complete_until`, the lowest rollup watermark among the
   tenants read: totals before it are complete.
4. **Report and export.** A report is a JSON page; an export is the same rows as NDJSON or CSV, streamed (the CSV guard of
   ADR 0064 applies). Permissions `organization_usage:read` (held by `organization-admin`, `organization-auditor`,
   `organization-billing`) and `platform_usage:read` (held by `platform-admin` and, by O-9, `platform-auditor`: it already
   reads limits and the catalogue, and cost totals per organization are the platform's own data). Exports are audited
   (`organization_usage.export`, `platform_usage.export`); reading a report is not.
5. **Transparency (D-11, ORG-21).** `getMe` of a tenant principal gains `organization {id, name, display_name}` and
   `usage_totals_read_by: "organization"`, from the definer function `tenant_organization()`; `getOwnOrganization` gains
   `usage_totals_read_by: "platform"`. The operations guide states the rule once. No new resource.
6. **Telemetry is unchanged.** Operational telemetry still carries no cost and no token count per tenant or organization
   (OBS-07, ADR 0055): no metric gains an organization or tenant label, and no log line a figure of usage.

## The text of ADR 0054 that this replaces

Its point on who reads usage becomes: "Usage data is the tenant's. Its records, principals, keys, metadata, limit events and
price lists are read by roles of the tenant only. From v0.5 each level above reads the totals of the level directly below it
and nothing further down: an organization reads, per tenant, provider, model, currency and period, the number of requests, the
token sums and the cost of its tenants; the platform reads the same per organization and nothing per tenant. Totals come from
the hourly rollups through functions of the database that return sums only. The tenant can read which organization it belongs
to and that the organization reads its totals; the organization can read that the platform reads its totals. Operational
telemetry still carries no cost and no token count per tenant or organization."

## Consequences

- The tenant knows who reads its totals (decision 5) and what the reader cannot reach (decision 1); the operations guide says
  both once, in [usage](../operations/usage.md#17-totals-by-level).
- A figure of an organization's report is as old as the rollups: an export of the current hour is incomplete, and
  `complete_until` says so. A tenant erased later disappears from the totals that are read afterwards, as from its ledger.
- **Cost of the platform's report (R-6).** The report calls the tenant function once per tenant of the window and is dominated
  by aggregation. Measured on the test rig with 2 000 tenants and 30 days of hourly rollups (1.44 million rows), a report takes
  about 5.5 s, above the 5 s the design set as a finding. It is not changed in this sprint: the guide advises a narrower
  window or the `organization` filter, the export streams, and a **daily rollup** is the path if an installation needs
  more.
- Cost totals per organization are visible to the platform administrators and auditors: that is a new use of the cost, in line
  with the agreement the organization has with the platform, and it is the reason the totals are not an operational
  indicator.

## Alternatives considered

- **A view per level.** A view cannot cross the tenant's row-level policy without owning the rows, and an owner's view is a
  reader of the detail.
- **Totals pushed by the tenant.** The tenant would then state its own bill: a matter of trust, and a second source of
  truth.
- **Reading records and summing in Go.** The detail would leave the tenant's scope to be summed; the aggregate must be
  made where the rows are.
- **Totals from the ledger of each tenant on demand.** The same cost as the report, without the rollup's bound.

## History

- 2026-12-16: proposed with sprint 13.3.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
