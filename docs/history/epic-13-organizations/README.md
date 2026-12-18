# Epic 13 — Organizations: record

Completed 2026-12-18 for v0.5.0, with epic 14 (the [draft notes](../../releases/v0.5.0-draft.md) become the release
page). Epic file as closed: [epic.md](epic.md).

## Outcome

A customer of the platform administers its own tenants and nothing else. The topology is platform, organization,
tenant: the platform creates organizations, each with its first administrator and a maximum of tenants; only an
organization creates, renames, suspends, reactivates and deletes its tenants, and the platform keeps suspension and
deletion as emergency controls ([organizations guide](../../operations/organizations.md)). An installation of v0.4
upgrades by a rolling upgrade with every tenant in an organization of its own and no change of behaviour (limits,
keys, tokens, grants, data keys); `pandokos upgrade complete` ends the mirror window, and the upgrade suite runs a
mixed fleet with the real v0.4.1 binary ([upgrade guide](../../operations/upgrade.md#the-upgrade-to-v05-organizations)).

**The third scope and its key (13.1).** The organization is a third session scope next to the platform's and the
tenant's, under row-level security: a route opens a tenant's session only after the database confirmed the tenant
belongs to the organization, another organization's tenant answers `404`, and definer functions return metadata or
aggregates only; isolation tests cover every new table and a cross-organization test every new route
([ADR 0089](../../adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md)). Roles
`organization-admin`, `organization-auditor` and `organization-billing`, with the rule against escalation at every
level; `tenant:write` is gone. Each organization has its own audit log with its own hash chain, and a key-encryption
key of its own between the installation's key and the tenants' data keys, rotated per organization and erased with
it; the worker rewraps the existing data keys ([ADR 0090](../../adr/0090-a-key-encryption-key-per-organization.md)).
Declarative documents are split by level, the platform's and each organization's.

**Identity by level (13.2).** Programs and people belong to the platform, to an organization or to a tenant: service
accounts of the platform and of the organization with keys and tokens, users per level and sign-in that names the
organization. Issuers belong to organizations, a token selects the account from the mapped identity with no tenant
claim, and one identity maps onto at most one account; tenant issuers and the tenant claim end, platform issuers
serve the platform's own programs, and what cannot be converted is listed, not guessed. The administration listener
can request a client certificate for bound tokens, and an organization opens support actions in its tenants
([ADR 0091](../../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md),
[sign-in guide](../../operations/sign-in.md#3b-people-of-an-organization), [tokens](../../operations/tokens.md)).

**Governance (13.3).** Model grants in cascade, from the platform to the organization and from the organization to its
tenants. Ceilings of the platform on each organization as a whole and of the organization on each tenant, with a
counter per organization in the counter store and refusals that name the level (`X-Pandokos-Limit-Level`); one billing
currency and one time zone per organization
([ADR 0092](../../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)). Usage totals for the
organization per tenant and for the platform per organization, with a report and an export at each level and
transparency towards the tenant ([ADR 0093](../../adr/0093-usage-totals-by-level.md), amending ADR 0054). The
organization's event log, with an export and a signed webhook whose secret is sealed under the organization's key
([ADR 0094](../../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).

**Organizations and cells (13.4).** A cell is pinned to an organization (`tenancy.pinned_organization`;
`tenancy.pinned_tenant` still starts, as the organization of that tenant, with a warning), the bridge routes by
organization, and `pandokos organization-move` moves an organization with all its tenants and its key-encryption key
in one operation, in place of `tenant-move`, which is removed
([ADR 0095](../../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md),
[cells](../../operations/cells.md), [moving an organization](../../operations/organization-move.md)). An organization
registers its own OpenID Connect sign-in provider, with group rules for the organization role and for roles in its
tenants ([ADR 0096](../../adr/0096-the-sign-in-provider-of-an-organization.md),
[sign-in guide](../../operations/sign-in.md#9b-the-provider-of-an-organization)). With the transit provider, an
installation can give each organization a key of its own in the key service
([ADR 0097](../../adr/0097-a-transit-key-per-organization.md),
[external key guide](../../operations/external-key.md#13-a-transit-key-for-each-organization)). The chart gains an
optional autoscaler for the gateway, the cells guide says how a cell scales, and the upgrade guide lists what v0.5
deprecates.

## Sprints

| Sprint | Design and plan | Delivered | Review |
|---|---|---|---|
| 13.1 Organization model and isolation | [sprint](13.1-organization-model-and-isolation/sprint.md), [plan](13.1-organization-model-and-isolation/plan.md) | [#162](https://github.com/pandokos/pandokos/pull/162), merged as 22a59ca | Parts: A 1 round (6 minor, 2 nits); C1 1 round (1 major, 2 minor, 3 nits); C2 and C3 2 rounds (2 major, 5 minor, 2 nits, then none); C4 and C5 1 round (1 major, 2 nits). Sprint review 3 rounds: 1 major and 6 minor, then 1 minor, then none |
| 13.2 Identity | [sprint](13.2-identity/sprint.md), [plan](13.2-identity/plan.md) | [#163](https://github.com/pandokos/pandokos/pull/163), merged as 0312b65 | Parts: A 2 rounds (2 minor, 2 nits in round 2); C1 and C2 3 minor, 6 nits; C5 4 minor, 3 nits; C6 6 minor, 4 nits; C8 2 rounds (1 major, 2 minor, then 2 nits); P1 4 minor, 5 nits. Sprint review 4 rounds: 3 minor and 3 nits, then 2 nits, then 1 nit, then none |
| 13.3 Governance | [sprint](13.3-governance/sprint.md), [plan](13.3-governance/plan.md) | [#164](https://github.com/pandokos/pandokos/pull/164), merged as 4f62246 | Parts: A 2 rounds (1 major, 3 minor, 3 nits, then none); C2 2 rounds (2 major, 3 minor, 1 nit, then none); C4 4 minor, 3 nits; C7 and C8 2 rounds (6 minor, 3 nits, then none). Sprint review 2 rounds: 1 major, 5 minor and 3 nits, then none |
| 13.4 Organizations and cells | [sprint](13.4-organizations-and-cells/sprint.md), [plan](13.4-organizations-and-cells/plan.md) | [#181](https://github.com/pandokos/pandokos/pull/181), merged as e12046d | Migrations 0026 and 0027: second review, 4 findings (2 medium, 2 low), fixed. Sprint review 2 rounds: 2 high, 2 medium and 5 low, then none (3 observations, fixed) |

Each sprint followed the cycle of the earlier epics: a frozen design, tests committed failing before the
implementation, a review against the design repeated until it reported no findings, an independent check by a
reviewer who wrote none of the parts (mutation probes of the tests in 13.1 to 13.3, the epic's exit in 13.4), a pull
request with green CI. Open points raised by each design and the maintainer's decisions on
them are at the end of section 12 of each `sprint.md`; what differs from the design as accepted during the sprint is
its section 13, "As built". Two items of the epic moved between sprints by the maintainer's decision: the sign-in
provider of an organization from 13.2 to 13.4 (2026-12-14), and the transit key per organization from 13.1 to 13.4.

## Decisions recorded

ADR 0089 (the organization scope) and 0090 (a key-encryption key per organization), created in 13.1; 0091 (identity
by level), created in 13.2; 0092 (ceilings by level), 0093 (usage totals by level, amending ADR 0054) and 0094 (the
event log and the webhook of an organization), created in 13.3; 0095 (the pin and the move of an organization), 0096
(the sign-in provider of an organization) and 0097 (a transit key per organization, reversing decision 6 of ADR 0073
for those keys), created in 13.4. Amended or annotated in their History: 0008, 0016, 0033, 0045, 0049, 0051, 0054,
0056, 0057, 0060, 0061, 0065, 0066, 0067, 0068, 0071, 0072, 0073, 0078, 0082, 0083, 0084, 0085, 0087 and 0088, and the
new records of the epic as later sprints built on them. The maintainer accepted ADR 0088 to 0097 on 2026-12-18, for
release v0.5.0. See the [ADR index](../../adr/README.md).

## Carried forward

- **Epic 10 (hardening, v1.0.0).** What v0.5 deprecates keeps working with a warning until v1.0.0 and is removed
  there ([upgrade guide, "Deprecated in v0.5"](../../operations/upgrade.md#deprecated-in-v05)):
  `tenancy.pinned_tenant`; platform issuers that list tenants (`platform_issuer_tenant`, `tenant_claim`,
  `listTenantPlatformIssuers`, the v0.4 path in authentication); identities mapped in several tenants, which the
  operator separates before then; memberships of platform users and the `tenant:` rules of
  `auth.oidc.group_mappings`; `PlatformKey.role`. The first migration that is not rolling drops the tables of v0.4
  that the new model replaces (`trusted_issuer`, `subject_mapping`, `platform_issuer_tenant`,
  `platform_issuer.tenant_claim`, `platform_key.role`, `organization_key.roles`, `platform_limit_rule`,
  `governance_state`, the owner policies of migrations 0022 and 0025, the mirror functions, `upgrade_pending`),
  makes `organization_tenant` a mandatory link and may make tenant names unique per organization.
- **Epic 10 (assessment and tests).** The security assessment covers the mirror window, the owner policies of 0022,
  sign-in enumeration per organization, bearer tokens on platform and organization accounts, the pin by organization,
  the release of a move, sign-in through a customer's provider (enumeration, egress) and the policy of organization
  keys in the key service; the load tests include a cell under the autoscaler; the restore drill includes an
  installation with transit keys per organization. The console's organization pages read totals with
  `complete_until`.
- **Epics 15 and 16 (credential broker, pseudonymization).** A new tenant-scoped table joins the move as a table of
  the module's part; a new organization-scoped table needs the policy `organization_isolation`, its entry in the
  ownership map and in the organization inventory of the move. A new secret of an organization is sealed with a
  purpose of its own and needs its line in `organization_kek_retire`, `organization_erase` and the rewrap pass.
- **Not scheduled.** Events of identity (`organization_issuer.*`, `organization_user.*`) can join the organization's
  event stream by adding types. After 1.0: a key held by the customer (the wrapped form `0x05` is the place), several
  sign-in providers per organization, a control plane above cells that drives `organization-move`.

## Maintainer actions

- None pending for the decision records: the maintainer accepted ADR 0088 to 0097, the amendments, and the decisions
  and deviations of sections 12 and 13 of each sprint on 2026-12-18.
- Remove the tool footer from the descriptions of pull requests #162 and #181.
- Release v0.5.0.
