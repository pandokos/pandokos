---
id: EPIC-13
title: Organizations
status: in-progress
release: v0.5
depends_on: [EPIC-8, EPIC-14]
---

# Epic 13 — Organizations

## Outcome

A customer of the platform administers its own tenants and nothing else. The topology becomes platform,
organization, tenant: the platform creates organizations, an organization creates its tenants, registers
the token issuers they use, sets ceilings on them, reads the totals of their usage and audits its own
work, and has a key-encryption key of its own. Every existing tenant gets an organization of its own on
upgrade, with no change of behaviour.

The design is the accepted
[organizations proposal](../../proposals/organizations-high-level-design.md); section numbers below refer
to it.

The epic is built inside the kernel boundary of [epic 14](../14-kernel-boundary/epic.md), which comes
first in the same release ([kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md),
section 11.2). Its content does not change, but where it goes does: the organization level, its tables,
its scope in authorization, its identities, its key-encryption key, its audit log and its events are
kernel features from the start; model grants in cascade, ceilings and the per-organization counter, and
usage totals per organization are `llm-gateway` features that use them. Its migrations follow the
owners of epic 14.

## Decisions it implements

None yet: the ADRs are written by the sprints. The decisions taken by the maintainer on 2026-12-10 are
in sections 2 and 13 of the proposal (M-1 to M-19, O-1 to O-8). Expected records: the organization scope
of isolation and authorization; identity by level and the end of tenant issuers; hierarchical ceilings;
the amendment of ADR 0054 for usage totals; the key-encryption key per organization; the unit of
placement of cells and `organization-move`.

## Sprints

### 13.1 Organization model and isolation

- The organization entity (section 3) and the upgrade that gives every tenant one, with the tenant's
  name; a tenant never changes organization (section 11, M-2, M-15).
- The platform creates organizations, each with its first administrator; only organizations create tenants,
  up to their maximum; the platform has no `tenant:write` (M-19, section 5).
- Declarative documents split by level: the platform's and each organization's.
- The organization scope in the database and in authorization: a third session scope, organization-scoped
  tables under row-level security, routes that open a tenant's session only after the database confirmed
  the tenant belongs to the organization, definer functions that return aggregates or metadata only;
  isolation tests for every new table and a cross-organization negative test for every new route
  (section 3).
- The `organization_*` permissions and the roles `organization-admin`, `organization-auditor` and
  `organization-billing`; the rule against escalation at every level (section 5).
- The organization's audit log with its own hash chain, head, verification, export and retention
  (section 9).
- The key-encryption key of the organization, held by the platform: creation, rotation, cryptographic
  erasure when the organization is deleted, and the rewrap of the existing data keys by the worker's job
  (M-16, section 9).
- An organization creates, renames, suspends, reactivates and deletes its tenants; the platform keeps
  suspension and deletion as emergency controls (section 4).

Requirements: ORG-01 to ORG-09, ORG-23, ORG-25; TEN-09 (reworked), VLT-09 (reworked), AZ-07 (reworked).

### 13.2 Identity

- Users per level (platform, organization, tenant) and sign-in that names the organization; the
  split of platform-managed users with memberships in several organizations (section 6.1, M-7, O-4).
- The sign-in provider registered by the organization (O-3, ORG-17) was the first item to cut: it moved to 13.4
  (maintainer, 2026-12-14); organization users are local accounts until then.
- Service accounts of the platform and of the organization, with keys and tokens; organization service
  accounts only administer (M-10, M-11); platform service accounts hold any platform role; existing
  platform keys become a platform service account (section 6.2).
- Organization issuers, the end of tenant issuers and of the tenant claim, one identity mapped onto at
  most one account in the organization, the platform issuer for platform programs only; the conversion
  of today's issuers and the list for the operator of those that cannot be converted (sections 6.3 and
  6.4, M-12 to M-14, O-2).
- The administration listener requests a client certificate for platform and organization programs that
  use bound tokens; the guide states the risk of a bearer token on such accounts (section 6.3).
- Support actions and tenant credentials at the organization scope (section 4).
- The test rig scenarios of Keycloak and authentik rewritten on the new model.

Requirements: ORG-10 to ORG-16, ORG-28; IAM-02, IAM-04, IAM-07, IAM-08, IAM-09, IAM-10 (reworked),
AZ-06 (reworked). IAM-15 and IAM-16 are unchanged and apply to the new issuers (ORG-14).

Exit for the epic's riskiest identity change: a token of an organization issuer authenticates a tenant's
service account with no tenant claim, an identity mapped twice is refused, and an organization service
account is refused on the inference API.

### 13.3 Governance

- Model grants in cascade: the platform to the organization, the organization to its tenants (M-8).
- Hierarchical ceilings: the platform on each organization as a whole, the organization on each tenant,
  the tenant's own rules; a counter per organization in the counter store, loaded from the tenants'
  ledgers; refusals name the level; one billing currency per organization (section 7, O-5).
- Usage totals for the organization (per tenant) and for the platform (per organization), with a report
  and an export at each level, transparency towards the tenant, and the decision record that amends
  ADR 0054 (section 8, M-4, M-18).
- The organization's event stream to a signed webhook (section 9).
- Decided by the maintainer (2026-12-15, [sprint 13.3](13.3-governance/sprint.md) O-1 to O-9): the double count of the platform's
  per-minute and concurrency ceilings during the roll-out is accepted; a time zone per organization; tenant names stay unique in the
  installation through v0.5; a model of availability `all` cannot be withheld; the webhook skips after its last attempt and recovers by
  export; `organization_event:write` is the organization administrator's alone; `platform-auditor` reads totals per organization. Records:
  [ADR 0092](../../../docs/adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md),
  [0093](../../../docs/adr/0093-usage-totals-by-level.md), [0094](../../../docs/adr/0094-the-event-log-and-the-webhook-of-an-organization.md).

Requirements: ORG-18 to ORG-22, ORG-24; LIM-04, USE-06, USE-07, CAT-05, AUD-05 (reworked).

### 13.4 Organizations and cells

- The pin of a cell to an organization, `tenancy.pinned_organization`; `tenancy.pinned_tenant` accepted
  for this minor as "the organization of this tenant", with a warning (section 10, O-1).
- `organization-move` in place of `tenant-move`: the organization with all its tenants and its
  key-encryption key, in one operation (M-17).
- The bridge guide by organization; the guide on scaling a cell, and optional autoscaler values in the
  chart (section 10).
- Removal of what 13.1 to 13.3 deprecated where it is not due in v1.0.0, and the list of what is.
- Moved here from 13.2 (maintainer, 2026-12-14): the sign-in provider registered by an organization as
  data, with group rules for the organization role and for roles in its tenants (O-3, ORG-17).
- Moved here from 13.1 (decision O-3 of 13.1): with the transit provider, a key of its own in the transit
  service for each organization (the rest of ORG-25).

Requirements: ORG-17, ORG-25 (the transit part), ORG-26, ORG-27; OPS-06, OPS-07 (reworked).

Status: implemented and in review; the sprint's record is [13.4](13.4-organizations-and-cells/sprint.md), the decisions are ADR 0095 to 0097, and
the list of what v0.5 deprecates is in the [upgrade guide](../../../docs/operations/upgrade.md#deprecated-in-v05).

Exit for the epic: the acceptance criteria of R5 in the requirements; an installation of v0.4 upgrades
with every tenant in an organization of its own and no change of behaviour (limits, keys, tokens, grants,
data keys), the upgrade test of the previous minor included.

## Risks

- **The isolation model.** A third scope next to the platform's and the tenant's. A wrong model would
  surface late and be expensive, which is why isolation is the first sprint and every sprint is high risk
  in the sense of the sprint process (authorization, isolation or migration of existing data).
- **Migration of existing data.** Organizations, the rewrap of every data key under the key of its new
  organization, converted grants, ceilings, issuers, keys, users and pins, with the previous minor still
  running during a rolling upgrade (ADR 0075, 0082). The rewrap is a rotation done by the worker, so it
  can be repeated; the identities and users that cannot be converted are listed, not guessed.
- **The size of 13.2.** The largest sprint. It may be split in two (people; programs and issuers), and the
  sign-in provider per organization is the first thing to cut: without it organization users are local
  accounts only.
- **Deprecations.** `tenancy.pinned_tenant` (O-1) and the platform issuers that cannot become one
  organization issuer (O-2) keep working with a warning in v0.5.x to v0.7.x and are refused in v1.0.0; an identity
  mapped in several tenants breaks "one identity, one account" and must be separated by the operator
  before then. The removal is part of epic 10's release, so that it is not forgotten.
