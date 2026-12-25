# 0092. Ceilings by level and the counters of an organization

- Status: accepted
- Date: 2026-12-16

Records decisions D-2 to D-9 and D-20 to D-22 of [sprint 13.3](../../planning/epics/13-organizations/13.3-governance/sprint.md)
and the maintainer's answers O-1 to O-5 of that sprint, with M-8 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md) (§7); requirements ORG-18 to ORG-20,
LIM-04 and CAT-05. Applies [ADR 0089](0089-organizations-the-third-scope-of-isolation-and-authorization.md) to models and
limits, and amends [ADR 0049](0049-limit-rules.md), [ADR 0051](0051-period-counters-and-the-ledger.md),
[ADR 0078](0078-the-shared-counter-store.md), [ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md) and
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) (see their histories).

## Context

After sprint 13.1 an organization owns tenants, but what a tenant may use and spend is still decided by two parties as in
v0.4: the platform grants a model to a tenant and writes a ceiling on a tenant, and the tenant writes its own rules. An
organization is the party the platform has an agreement with, so the agreement's two halves have no place: the platform
cannot cap an organization as a whole (the sum of its tenants), and the organization cannot decide which of its models
reach which of its tenants nor cap each of them.

Three constraints shape the answer:

- the hot path of the gateway reads the model grants and the rules of one tenant in the tenant's session, and the counters
  of the store are owned by one identifier, always a tenant (ADR 0051, 0078); a ceiling on a total that sums tenants must not
  cost a read of N counters per request, and the store has no atomic operation across two owners (two hash slots in a
  cluster);
- the upgrade rolls (ADR 0082): a binary of v0.4.1 keeps writing `model_tenant_grant` and `platform_limit_rule`, and "no
  ceiling changes meaning" for an installation whose organizations were each adopted from one tenant;
- a refusal must name the level that refused (ORG-19) without telling a tenant what its siblings use.

## Decision

1. **Grants in cascade (D-3, D-22, O-5).** `model_organization_grant (model_id, organization_id)` is written by the
   platform. `model_tenant_grant` keeps its shape and becomes the grant of an organization to its tenant, written through
   `organization_grant_set`, which refuses a tenant that is not the organization's (as an unknown one) and a model the
   organization does not hold (`409 model_not_granted`). The invariant is: a row of `model_tenant_grant` implies a row of
   `model_organization_grant` for the tenant's organization. v0.5 keeps it at every write; `platform_grant_revoke` removes the
   organization's grant and its tenants' in one transaction; the mirror (decision 8) restores it for rows a v0.4.1 binary
   writes. **The hot path does not change**: `catalog/access.go` still reads `model.availability` and `model_tenant_grant` in
   the tenant's session; there is no second lookup per request and the catalogue cache is untouched. A model of availability
   `all` reaches every tenant of every organization without a grant, and an organization cannot withhold it: the platform
   uses `selected` when organizations should choose. The tenant's own restriction (`model:restrict`) is unchanged.
2. **Three levels, two owners of counters (D-4).** A ceiling has a level, named in refusals, events and the metric M10:

   | Level | Set by | Table | Counted on |
   |---|---|---|---|
   | `platform` | the platform, on an organization (or a default for every organization) | `platform_organization_limit` | the **organization's** counters |
   | `organization` | the organization, on a tenant (or a default for its tenants) | `organization_limit_rule` | the **tenant's** counters |
   | `tenant` | the tenant | `limit_rule` (unchanged) | the tenant's counters |

   The organization's ceiling on a tenant takes the place the platform's rule on a tenant had in the tenant's rule set:
   `NewScopedRuleSet` already merges an upper rule and the tenant's rule of the same scope and metric into one counter with the
   lower maximum (ADR 0049), and the upper rule is now of level `organization`; the upper rules of a tenant's set are
   organization level, whatever table they came from. A row for a tenant replaces the organization's default of the same
   provider, model, metric and currency. The platform's ceiling is a **second owner in the same store**: an organization's
   identifier is a UUID of the same generator and never a tenant's, so its counters are the same structures under
   `{<organization id>}` (`Limit.Tenant = <organization id>`, subject `tenant`, level `platform`). **No Lua script, key
   layout, wire message of the load queue or method of `Store` and `PeriodStore` changes** (ADR 0078, amended).
3. **Two reservations, organization first (D-5).** `resolver/limits.go` runs the half "rules, unpriced filter, ensure,
   reserve" once per owner: the organization's set (`RuleSet.Parent()`, loaded in the tenant's transaction by `LoadRules`),
   then the tenant's. A refusal by the parent refuses the request with level `platform` and nothing was reserved for the
   tenant. A refusal or a store error at the tenant releases the organization's reservation first, then the refusal is
   returned (level `organization` or `tenant`: the level of the rule that set the maximum of the refusing counter, a tie
   going to `organization`). Settlement and release go to both owners with the same amounts, in the reverse order; a panic
   releases the parent. The order is the same in every code path and the store takes no lock across owners. A tenant whose
   organization has no ceiling does exactly what it did in v0.4 (`Parent()` is `nil`); otherwise the request costs one more
   store round trip.

   *The bound this gives.* No level is over-admitted: a reservation is held at the parent before the child is asked. A
   refusal at the child may hold capacity of the parent for the length of one store round trip, so under a storm of
   tenant-level refusals the organization's per-minute counter sees short spikes (R-5). There is no atomic reservation
   across the two hash slots, and none is needed for this bound.
4. **The organization's counters and ledger (D-6).** The gateway has no organization session, so, as for a tenant on a cold
   store, it asks the worker through the load queue naming the owner. The worker's ledger is `limits.OwnerLedger`: it asks
   `organization_known(id)` once per identifier (cached for the life of the process; an identifier never changes kind) and
   reads either the tenant's ledger, as before, or `organization_usage_for_limits(from, live_from, to)` in the
   organization's session: the sum over the organization's tenants, by minute, provider, model and currency, without
   principal and key. Cache loss, generations, folds, rebases, leases and the sweeper apply to an organization owner as to a
   tenant: a flushed store is reloaded before the first reservation and the periodic rebase replaces the counter by the
   ledger's sum. `organization_usage_for_limits` is also executable by `pandokos_admin`, in an organization session only:
   the capability check (`getCapability`) evaluates the ceilings of the platform on the same sum, so that `budget` says
   `exhausted` for a tenant whose organization has none left.
5. **The refusal of level `platform` (D-7, ORG-19).** `gateway.LimitRefusal.Level` is `platform`, `organization` or `tenant`.
   For the last two the answer is that of today. A refusal at level `platform` keeps the problem code (no new code) and the
   headers `Retry-After`, `X-Pandokos-Limit-Subject`, `-Metric`, `-Scope`, `-Level` and `-Reset`, and **carries no `limit`, `remaining`
   or currency**: they are the organization's total, which is the sum of the sibling tenants' usage. The level (`platform`, `organization` or `tenant`) is in the
   header `X-Pandokos-Limit-Level` of every refusal that carries the limit headers (not `no_price`), in the log line of the
   refusal and in the label `pandokos.limit.level` of M10. Level `platform` is also in no
   tenant's log: its events are the organization's (ADR 0094).
6. **Currency (D-8, ORG-20).** A cost counter counts usage in the currency of its rule, as today. The API accepts a cost
   ceiling of level `platform` or `organization` only in the organization's billing currency and refuses one while the
   organization has none. A ceiling of the platform counts the tenants whose active currency is that currency: the usage of
   the others is neither counted nor refused (their totals appear on rows of their own currency, ADR 0093). A default cost
   ceiling of the platform applies only to the organizations whose billing currency it is, which are those that see it. An
   organization's ceiling on a tenant applies when the tenant's active currency is that currency, as every cost rule does
   (ADR 0049, amendment of sprint 5.4). Converted rules keep the currency they had (R-9).
7. **Time zone (D-9, O-3).** `organization_limit_setting` gives an organization the time zone in which the days and months of
   its ceilings of level `platform` start, set by the platform (`setOrganizationLimitTimeZone`), UTC until then and, at the
   conversion, the zone of the organization's first tenant, so that the day boundary of a converted ceiling does not move. The
   tenant's own periods still follow the tenant's zone.
8. **Mirror, then one conversion (D-2).** The new tables mirror the old ones until completion; v0.5 always reads the new ones
   and its governance writes answer `409 upgrade_pending`; `governance_convert()` runs in the migration and in every pass of
   the worker job `governance` until the operator declares the upgrade complete, after which it runs once more and is final
   (`governance_state.converted_at`, the audit row `governance.convert`). It makes an organization hold every model one of its
   tenants holds, turns the platform's rule on a tenant into the ceiling on the tenant's organization keeping its
   identifier, the default for tenants into the default for organizations, and takes the time zone from the first tenant. An
   organization created by v0.5 during the roll-out with several tenants that carry the same old rule gets the lowest of
   them (R-3); the audit row records the counts of what was converted (grants, limits, time zones), not which rules were
   merged. `platform_limit_rule` is never read again after the conversion. Only `active` and `suspended` organizations and
   tenants are targets of grants, ceilings and the time zone: a deleting or deleted one answers `404`.
9. **Purge and erasure (D-20).** The kernel's erasure cannot name a module's table, so the gateway's worker job `governance`
   removes the grants, ceilings and settings of deleted organizations (`governance_purge`) and the gateway's
   `Lifecycle.Erase` removes a tenant's rows of `organization_limit_rule`. Erasing a tenant lowers its organization's
   counters for the current period at the next rebase (R-4).
10. **Kernel functions are the contract of a module's migrations (D-21).** A function or policy of the gateway's migration
    `0025` names no table of the kernel (test T-R144): it calls
    `organization_of_tenant`, `organization_tenant_links`, `organization_state`, `organization_time_zones`,
    `upgrade_is_complete`, `tenant_organization_id` and `organization_limit_event_append`, which migration `0023` of the kernel
    defines (ADR 0088, amended). The kernel names the organization's event types: the literal `io.pandokos.organization.…`
    in a module's function would read as the table `pandokos.organization`.
    Migration `0046` (a migration of the module) drops the kernel function `organization_time_zones` because its only
    caller, `governance_convert`, ran there for the last time; this is an exception, not a rule.
11. **Migrations and numbers (D-1, O-2).** The kernel's new migration is `0023_organization_events`; the gateway's
    unreleased `0023_limit_identity` is renumbered `0024_limit_identity` (text unchanged, nothing above 0020 was released),
    the gateway's new one is `0025_governance` and the probe module's is `0026` (T-R140: among the files of a release the
    kernel's come first).
12. **The rolling window (O-1).** During the roll-out a v0.4.1 gateway counts the platform's ceiling on the tenant's counters and
    a v0.5 gateway on the organization's. Day and month counters are rebuilt from the same ledger and agree; per-minute and
    concurrency ceilings of the platform are counted separately by each group of instances for its own requests until the last
    v0.4.1 instance stops, so up to twice the ceiling is admitted for the length of the roll-out (R-1). The maintainer accepted
    this rather than a second rule path in v0.5 that the same release would throw away; the upgrade guide states it.
    **A worker of v0.4.1 never touches the counters of an organization.** It would read the ledger of a tenant for the
    organization's identifier (the tenant session does not check that the tenant exists), find nothing and put nothing in
    place of the organization's usage at every load, fold and rebase. So the owners that are organizations have their own
    load queue (`P:lo`) and their own index of owners to fold (`P:po`), keys v0.4.1 does not read: a v0.5 gateway puts the
    load request of an organization's counters on `P:lo`, an install of them adds the owner to `P:po`, and only a v0.5
    worker (whose ledger reads an organization's tenants, summed) pops `P:lo` and folds and rebases what `P:po` lists. The
    counters themselves, and the scripts, are those of a tenant under the organization's identifier. The consequence: until a
    worker of v0.5 runs, a v0.5 gateway without the worker role cannot load an organization's day and month counters
    (`limits.on_store_failure` applies after the wait of a load), so the guide rolls a worker out first. The alternative, v0.5
    counting the platform's ceilings on the tenant's counters until the upgrade is complete, was rejected: organizations of
    several tenants exist before completion (R-3), and their ceilings would be counted per tenant, not on the sum.

## Consequences

- One request refused by the parent reserves nothing at the tenant; one refused by the tenant leaves the parent's count
  where it was after one round trip. The tests run both orders and a refusal at each level, with `-race`, on the memory store
  and Valkey (T-1551 to T-1553).
- The organization's per-minute and concurrency ceilings are as exact as a tenant's; the day and month ones are exact
  after any outage because they are rebuilt from the ledger. Erasing a tenant removes its usage from the organization's
  current period at the next rebase; keeping totals of erased tenants would contradict erasure.
- A converted cost ceiling in a currency other than the organization's billing currency keeps working and cannot be created
  again through the API; `pandokos upgrade status` counts them (R-9).
- A tenant sees the ceilings its organization set for it (`listTenantOrganizationLimits`) and never the platform's on the
  organization; the organization sees the platform's on itself (`listOrganizationPlatformLimits`).
- The move of a tenant between cells (v0.4 tool) carries `model_tenant_grant` and does not carry the organization's ceilings on
  the tenant, and says so in its report; sprint 13.4 moves organizations whole. At a destination whose governance is converted
  the import drops the grants of models the tenant's organization there does not hold (the tenant has none yet), so that
  decision 1 holds, and reports them as it reports the ceilings not carried.
- The first migration that is not rolling drops `platform_limit_rule` and `governance_state` and may make tenant names unique
  per organization; until then tenant names stay unique in the installation (O-4).

## Alternatives considered

- **One atomic script over both owners.** The two owners are two hash slots, which a cluster cannot touch in one script, and
  the bound of decision 3 does not need it.
- **A ceiling enforced as the sum of the tenants' counters.** A read of N counters per request, and the sum would race with
  the reservations it is meant to bound.
- **Two rule paths until completion** (v0.5 enforcing the old rules on tenant counters while the upgrade is pending). A second
  path and its tests for the length of a roll-out; refused by the maintainer (O-1).
- **A grant lookup at two levels per request.** The invariant of decision 1 lets the gateway read one table; the cost moves to
  the writes, which are rare.
- **Time zone UTC only.** It would move the day boundary of every converted ceiling for a tenant in another zone (O-3).

## History

- 2026-12-16: proposed with sprint 13.3.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): the old table of platform ceilings and the state of the conversion are dropped by migration `0046`.
