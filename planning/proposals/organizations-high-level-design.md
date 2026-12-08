---
title: Organizations — high-level design and roadmap proposal
status: proposal
date: 2026-12-08
---

# Organizations: high-level design and roadmap proposal

This is a proposal, not a frozen design. It states what an organization is, what changes in the
product, how the roadmap to 1.0 is reorganized, and which points the maintainer still has to decide
(section 13). Sprint designs follow the usual lifecycle once the proposal is accepted.

## 1. Why

Today the topology has two levels: the **platform** (one installation, one operator) and the
**tenants** under it. The glossary equates a tenant with a customer organization.

A service provider that runs Pandokos signs a contract with **one customer** that needs **many
tenants**: a SaaS vendor that opens one tenant per customer of its own. Today that customer would
need platform permissions (`tenant:write`, `platform_issuer:write`, `platform_limit:*`) and would
then see and administer every other customer's tenants. There is no level at which a customer
administers its own tenants and nothing else.

The organization is that level: **platform → organization → tenant**.

## 2. Decisions already taken by the maintainer

| # | Decision |
|---|---|
| M-1 | Epic 9 (Gemini, Azure OpenAI, model aliases, unified endpoint, tenant-supplied endpoints) leaves the plan to 1.0 and is unscheduled, with no target date |
| M-2 | The organization is mandatory: every tenant belongs to exactly one organization. On upgrade every existing tenant gets an organization of its own with the tenant's name. There is no shared default organization |
| M-3 | An organization creates its tenants, manages its token issuers and sets limits on its tenants. The permission list of section 5 is validated |
| M-4 | An organization reads the consumption of its tenants: totals per model of requests, tokens and costs |
| M-5 | Provider credentials at the organization level are out of 1.0 |
| M-6 | Organization permissions are new permissions of their own (`organization_*`), not the platform's reused |
| M-7 | Users belong to an organization. The only users of the platform are its administrators. No user is shared between organizations |
| M-8 | Model grants cascade: the platform grants to the organization, the organization to its tenants |
| M-9 | A price list of the organization (to resell to its tenants) is after 1.0 |

## 3. The model

- **Organization.** The party the platform has an agreement with. It has an ID, a unique name, a
  display name, a state (`active`, `suspended`, `deleting`), a maximum number of tenants and a billing
  currency (see O-5). It owns tenants, users, token issuers, ceilings on its tenants, an audit log and
  an event stream.
- **Tenant.** Unchanged in what it is: the unit of isolation of data, secrets, limits and usage. It
  gains one immutable-by-itself attribute: its organization. Only the platform moves a tenant to
  another organization.
- **Platform.** The installation. It owns the catalogue, the prices, the key-encryption key, the
  organizations and the ceilings on organizations. It no longer administers tenants directly in day to
  day work: it does so through the organization level, or through a support action.

The glossary changes: a tenant is no longer "a customer organization" but "an isolated workspace of an
organization"; an organization is "a customer of the platform".

### Isolation

Row-level security stays keyed by tenant: nothing in the tenant policy loosens. A third session scope
is added next to the platform scope and the tenant scope:

- **Organization scope**: the session names one organization. It reads and writes the
  organization's own tables (its users, issuers, ceilings, audit rows, events) and nothing of any
  tenant.
- An organization principal acts on a tenant only through routes that open **that tenant's**
  session, after the database confirmed the tenant belongs to the organization. A tenant of another
  organization answers `404`, as a tenant that does not exist.
- What an organization reads across its tenants (the tenant list, usage totals) comes from
  definer functions that return aggregates or metadata only, the pattern the product already uses
  for the directory of issuers and of memberships.

Every new organization-scoped table gets a policy and isolation tests, and every new route a
cross-organization negative test: the definition of done extends by one level.

## 4. What an organization can and cannot do

Everything below applies to the organization's own tenants only, and never beyond what the platform
granted to the organization.

| Area | Organization | Stays with the platform |
|---|---|---|
| Tenants | Create (up to its maximum), rename, suspend, reactivate, request and cancel deletion | A tenant suspended by the platform is not reactivated by the organization; moving a tenant to another organization |
| Automation keys | Organization keys | Platform keys |
| Tenant credentials | Read metadata, disable and revoke with a reason | — |
| Support actions | Open, read and close in its tenants, audited in the tenant | Same, on any tenant |
| Token issuers | Organization issuers, valid for a list of its tenants | See section 6: platform issuers are retired |
| Limits | Ceilings on its tenants | Ceilings on organizations (section 7) |
| Users | The users of the organization | Platform administrators |
| Catalogue | Read what was granted to it; grant those models to its tenants | Providers, endpoints, models, prices |
| Usage | Totals of its tenants (section 8) | Nothing, as today (ADR 0054) |
| Audit | Its own audit log | The platform's audit log |
| Events | Its own events | The platform's events |
| Metrics, key-encryption key | — | Installation only |
| Organizations | — | Create, suspend, delete, set the tenant maximum, pin a cell |

## 5. Permissions and roles

A new permission scope, `organization`, next to `platform`, `tenant` and `self`. New permissions
(M-6); the platform permissions that become organization work are narrowed or removed.

| New permission | Allows |
|---|---|
| `organization:read` | Reading the organization: its state, tenant maximum, currency, pinned cell |
| `organization_tenant:read` / `:write` / `:suspend` / `:delete` | Listing, creating, renaming, suspending, deleting tenants of the organization |
| `organization_key:read` / `:write` / `:revoke` | Organization keys, for automation |
| `organization_credential:read` / `:revoke` | Metadata of the credentials of its tenants; disabling and revoking with a reason |
| `organization_support:open` / `:read` | Support actions in its tenants |
| `organization_issuer:read` / `:write` / `:delete` | Organization issuers and their tenant lists |
| `organization_limit:read` / `:write` / `:delete` | Ceilings on the organization's tenants |
| `organization_user:read` / `:write` | The users of the organization and their organization roles |
| `organization_grant:read` / `:write` | The models granted to the organization; granting them to its tenants |
| `organization_usage:read` | Usage totals of its tenants |
| `organization_audit:read` | The organization's audit log, its head and its export |
| `organization_event:read` | Exporting the organization's events |

Platform permissions after the change:

- **New:** `organization:write`, `organization:suspend`, `organization:delete` (platform scope), and
  `platform_limit:*` now meaning ceilings on organizations.
- **Kept:** `catalog:*` (grants now name an organization), `platform_key:*`, `platform_audit:read`,
  `platform_event:read`, `metrics:read`, `kek:read`, `user:*` (platform administrators only),
  `tenant:read`, `tenant:suspend`, `tenant:delete`, `tenant_credential:*`, `tenant_support:*` (the
  platform keeps the emergency controls on any tenant).
- **Changed:** `tenant:write` no longer creates a tenant by itself: a tenant is created in an
  organization. The platform creates the organization, with its first administrator, and may create
  tenants in it.
- **Retired:** `platform_issuer:*`, at the end of the transition of section 6.

Built-in roles of the organization scope: `organization-admin` (everything above),
`organization-auditor` (every `:read`), `organization-billing` (`organization_usage:read`,
`organization_limit:*`, `organization_grant:read`). The rule against escalation (ADR 0060) applies
unchanged: whoever assigns a role holds every permission of it.

## 6. Identity

### Users (M-7)

Today a user is global and managed by the platform or by one tenant (ADR 0056); a
platform-managed user can be a member of several tenants. The new rule:

| Managing side | Can hold | Managed by |
|---|---|---|
| Platform | Platform roles only. No membership in any tenant | Platform administrators |
| Organization | Organization roles, and memberships in tenants **of that organization** | Organization administrators |
| Tenant (as today) | Membership in that one tenant | That tenant's administrators |

- A username is unique within its managing side, no longer in the installation. Sign-in therefore
  names the organization (a field of the sign-in request; the administration host of a pinned cell
  can imply it). Platform administrators sign in without one.
- A person who works for two organizations has two accounts, as with any product that scopes
  identities to the customer (managed users). Nothing links them.
- A platform administrator enters a tenant only through a support action, which already exists and
  is audited in the tenant.

**Sign-in through an identity provider.** Today one OpenID Connect provider is configured by the
operator and its users are platform-managed (ADR 0058). With users per organization, that provider
serves platform administrators only, and an organization that wants single sign-on needs a provider
of its own, registered as data of the organization. This brings forward, at the organization level,
the item "identity providers configured per tenant for interactive sign-in" that was after 1.0. It
is proposed in sprint 13.2 and is the first candidate to cut if the sprint is too large (O-3).

### Token issuers: does a platform issuer still make sense?

**Evaluation: no.** A platform issuer is one identity provider, registered by the platform, whose
tokens can assert several tenants through a claim. That is exactly what one customer with many
tenants needs — and that customer is now an organization. Kept at the platform level, it would be
the one object through which a single registration reaches tenants of different customers: the
cross-organization trust the new level exists to remove.

- **Organization issuer**: the same object, owned by an organization. Its tenant list can only name
  tenants of the organization; the tenant still comes from the claim. Certificate binding and the
  client certificate authorities of sprint 8.4 carry over unchanged, and so does the guard on mapped
  accounts.
- **Tenant issuers** (`trusted_issuer`) are unchanged.
- The pair (issuer, audience) stays unique in the installation: two registrations never compete
  for one token.
- **Transition** (O-2): on upgrade every tenant gets an organization of its own (M-2), so an
  existing platform issuer that lists several tenants spans several organizations and cannot be
  converted automatically. Proposal: platform issuers keep working through v0.5.x, marked deprecated
  and refused for new registrations; the operator moves the tenants that share an issuer into one
  organization and converts the issuer with one command; v1.0.0 removes the table.

## 7. Limits: what each level sets

Today `platform_limit_rule` holds, for each metric, a default ceiling that applies to **each tenant
on its own** and an optional row that replaces it for one tenant. A limit on a sum over tenants
cannot be expressed.

The proposal follows the practice of hierarchical quotas (cloud organization → account quotas,
Kubernetes resource quotas): each level caps the level below, a child never exceeds its parent, and
the sum of the children's caps may exceed the parent's (overcommitment), because the parent's cap
is enforced on the real total.

| Level | Who sets it | What it caps | Default row |
|---|---|---|---|
| **Platform ceiling** | Platform | **The organization as a whole**: the total of all its tenants. This is the contract between the provider and its customer | A default for every organization without a row of its own |
| **Organization ceiling** | Organization | **One tenant** of the organization (what a platform ceiling is today) | A default for every tenant of the organization without a row of its own |
| **Tenant rule** | Tenant | The tenant, a service account or a key, as today | — |

- A request is admitted only if every level admits it; it reserves and settles at every level.
  The refusal names the level, as it does today (`platform` or `tenant`, plus `organization`).
- The platform does not set a ceiling on a single tenant any more: its counterparty is the
  organization. It keeps suspension as the emergency control on a tenant.
- **New technical element:** a counter per organization in the counter store, loaded from the
  ledgers of the organization's tenants at start, like the per-tenant counters today. It is
  consistent within a cell, which is one of the reasons an organization lives in one cell
  (section 10).
- **Upgrade is exact:** with one organization per tenant, "the total of the organization" equals
  "the tenant". A platform row for tenant T becomes the platform row of T's organization; the
  platform default becomes the default for organizations. No ceiling changes meaning on the day of
  the upgrade.
- **Currencies** (O-5): cost metrics are in the tenant's active currency today. A cost ceiling on
  a whole organization needs one currency. Proposal: the organization has a billing currency; a cost
  ceiling of the platform or a cost total counts the tenants whose active currency is that one, and
  tenants in another currency are reported separately and never converted, as rollups never merge
  currencies today. Request and token ceilings have no such problem.

## 8. Usage totals for the organization (M-4)

ADR 0054 says usage is the tenant's and no one else reads it. A new ADR amends it for one reader:
**the organization reads totals of its tenants; the platform still reads nothing.**

- **What:** per tenant, provider, model, currency and period (hour or day): request count, the
  token sums and the cost. Source: the usage rollup that already exists per tenant.
- **What not:** single usage records, principals, keys, caller metadata, limit events of the
  tenant's own rules, tenant price lists. The detail stays the tenant's.
- **How:** a definer function that returns aggregates only, for tenants of the calling
  organization; a report route and an export. Tenants are told: the tenant reads which organization
  it belongs to and that the organization reads totals.
- **Costs** are computed at the price the tenant's ledger used (catalogue or the tenant's own
  list). A price list of the organization is after 1.0 (M-9).

## 9. Audit, events and encryption

- **Audit.** An organization audit log with its own hash chain, head, verification, export and
  retention (ADR 0065 applied a third time). It records what organization principals do at the
  organization level. What they do inside a tenant is in the tenant's log, as support actions are
  today; what the platform does to the organization is in both the platform's and the
  organization's log. Permission `organization_audit:read`.
- **Events.** An organization event stream through the outbox to a signed webhook of the
  organization: tenant created, suspended, deleted; an organization ceiling reached or exhausted;
  the platform ceiling on the organization reached or exhausted. Permission
  `organization_event:read`.
- **Encryption: is an organization key-encryption key worth it?** Today the hierarchy is one
  key-encryption key per installation (local file or external transit service) wrapping one data key
  per tenant. A key per organization would buy two things:
  1. cryptographic separation between customers inside one cell;
  2. a key the customer holds in its own key service and can withdraw (customer-managed keys), a
     common request of regulated customers.

  It costs: key selection per organization on the hot path, rotation and retirement per
  organization, an availability dependency on each customer's key service, and a re-wrap whenever a
  tenant changes organization or cell.

  **Proposal: not in 1.0.** The first benefit is already available: an organization that needs
  cryptographic separation gets a dedicated cell, with its own key-encryption key (section 10).
  The second is added to "after 1.0" as "customer-managed key-encryption key per organization". The
  1.0 data model keeps it possible: the data key row already names the key version that wrapped it,
  and nothing in this proposal ties that version to the installation.

## 10. Deployment: organizations and cells

### Practice this follows

- **Silo, pool, bridge** (SaaS tenant-isolation models): pooled customers share a stack, siloed
  customers get one each, a bridge routes to both behind one API.
- **Cell-based architecture**: a cell is a complete, independent copy of the stack; a thin router
  in front; every customer is placed in exactly one cell; a cell has a maximum size and the
  installation grows by adding cells, not by growing one without bound; moving a customer between
  cells is a controlled, rare operation.

Pandokos already has cells, the pin, the bridge and the move (sprints 8.2 and 8.3). What changes is
the **unit of placement**.

### The rules

1. **An organization lives in exactly one cell, and its tenants follow it.** Tenants are not free.
   Reason: the organization's ceilings on a total, its usage totals, its users, its issuers and its
   audit log need one database and one counter store. Spreading an organization over cells would
   need a control plane above the cells, which is after 1.0.
2. **A silo is pinned to an organization.** `tenancy.pinned_organization` replaces
   `tenancy.pinned_tenant`: the cell serves the tenants of that organization and no other. Inside
   it the tenants are pooled among themselves, separated by row-level security as in any pool cell.
   A cell pinned to a tenant today becomes, on upgrade, a cell pinned to that tenant's organization
   (which holds that one tenant): same guarantee. `pinned_tenant` has not been released yet (v0.4.0
   is not tagged); see O-1.
3. **A pool cell holds many organizations.**
4. **No silos inside silos.** A tenant that needs a cell of its own, apart from the rest of its
   organization, is moved to an organization of its own, which the platform pins. The original
   organization no longer governs it. A single organization governing tenants in several cells is
   the control plane of point 1.
5. **The move moves an organization.** `tenant-move` becomes the move of an organization with all
   its tenants in one operation (the organization's rows plus each tenant's bundle), with the same
   guarantees: suspended source, digests, audit chains carried verbatim, release behind a receipt.
   Moving one tenant between organizations of the same cell is an ordinary platform operation of
   the administration API, not a move.

### Scaling

- **Within a cell: more instances.** A cell is a full installation with any number of gateway
  replicas behind its load balancer; the gateway is stateless and the counters are shared
  (sprints 8.1 and 8.2). An organization's silo scales by adding replicas, like any cell.
- **Automatic scaling is the orchestrator's job, configured by the platform operator.** On
  Kubernetes that is a horizontal autoscaler on the gateway deployment. The chart does not ship one
  today; adding optional autoscaler values for the gateway is a small item of sprint 13.4. The
  product's part is to behave well under it (no local state, graceful shutdown, readiness), which
  the rolling upgrade tests already exercise. The organization does not configure scaling: it is
  capacity of the platform.
- **The ceiling of a cell is its database and its counter store.** When a pool cell approaches its
  size limit, the platform adds a cell and places new organizations there; an organization that
  outgrows a pool cell is moved to a silo.
- **Automatic provisioning of cells** (a new silo created when an organization is created) stays
  out of scope, as the requirements already say: it needs an orchestrator-specific controller. The
  "Kubernetes operator for cells" remains after 1.0.

## 11. Upgrade of an existing installation

| What exists | What the upgrade does |
|---|---|
| A tenant | An organization with the tenant's name and display name is created and the tenant is linked to it (M-2) |
| A model grant to a tenant | A grant to the tenant's organization and a grant from the organization to the tenant (M-8): the tenant sees the same models |
| A platform ceiling for a tenant; the platform default | The platform ceiling of the tenant's organization; the default for organizations (section 7): same effect |
| A platform issuer | Kept and deprecated; converted by the operator (section 6, O-2) |
| A platform-managed user with memberships | See O-4 |
| A tenant-managed user | Unchanged |
| A cell pinned to a tenant | Pinned to the tenant's organization (O-1) |
| Platform keys, catalogue, prices, key versions, platform audit | Unchanged |

The migration follows the upgrade policy (ADR 0075, 0082): additive first, with the previous minor
still running during a rolling upgrade.

## 12. Roadmap proposal

### Releases

| Tag | Theme | Epics | Sprints | Status |
|---|---|---|---|---|
| v0.1.0 – v0.3.0 | as today | | 22 | done |
| **v0.4.0** | Scale-out | 8 | 4 | 4 done: ready to tag |
| **v0.5.0** | Organizations | 13 (new) | 4 | |
| **v1.0.0** | Hardening | 10 | 3 | |
| Unscheduled | More providers | 9 | 2 | no target |

v0.4.0 loses epic 9 and its theme becomes "Scale-out"; all its sprints are done, so it can be
released as soon as its acceptance criteria are re-read without the provider items. Hardening comes
after organizations on purpose: the load tests, the failure injection and the independent security
assessment must cover the organization level, which adds a scope of authorization and isolation.

### Epic 13 — Organizations

| # | Sprint | Outcome |
|---|---|---|
| 13.1 | Organization model and isolation | The organization entity and the upgrade that gives every tenant one; the organization scope in the database and in authorization, with isolation tests; organization roles and keys; the organization's audit log; the platform manages organizations; an organization creates, suspends and deletes its tenants within its maximum |
| 13.2 | Organization identity | Users per organization and sign-in that names the organization; organization issuers and the deprecation of platform issuers; an identity provider per organization for sign-in (first to cut); support actions and tenant credentials at the organization scope |
| 13.3 | Organization governance | Model grants in cascade; ceilings of the platform on organizations and of organizations on tenants, with the per-organization counter; usage totals for the organization and the ADR that amends ADR 0054; organization events |
| 13.4 | Organizations and cells | The pin of a cell to an organization; the move of an organization; the bridge guide by organization; optional autoscaler values in the chart; removal of what 13.1–13.3 deprecated |

The riskiest sprint is first, as the planning rules ask: a wrong isolation model would surface in
13.1. Each sprint is high risk in the sense of the sprint process (authorization, isolation or
migration of existing data).

### Epic 10 — Hardening (unchanged in content)

10.1 Performance and resilience; 10.2 Independent security assessment; 10.3 Documentation and 1.0.
Their scope now includes the organization level.

### Epic 9 — unscheduled

Gemini, Azure OpenAI, model aliases (CAT-07), the unified endpoint (GW-15) and tenant-supplied
endpoints (CAT-03) keep their descriptions and move out of the release table. Their requirements
lose the release they were assigned to.

### After 1.0 (additions)

Customer-managed key-encryption key per organization; price list of the organization; provider
credentials of the organization; a control plane above cells (an organization across cells, a
unified view); tenant-level silos inside an organization.

### Documents that change when this is accepted

`planning/roadmap.md`; a new `planning/epics/13-organizations/epic.md`; the epic 9 file (status and
release); the requirements (a new family `ORG-nn`, the glossary, the release of CAT-02 tier 2,
CAT-03, CAT-07, GW-15, the out-of-scope table, the acceptance criteria of v0.4.0, v0.5.0 and
v1.0.0); the draft release notes. Decision records are written by the sprints.

## 13. Open points for the maintainer

| # | Question | Proposal |
|---|---|---|
| O-1 | `tenancy.pinned_tenant` is merged but not released. Release v0.4.0 with it and replace it in v0.5.0, or hold it back? | Release v0.4.0 as it is. v0.5.0 introduces `pinned_organization` and accepts `pinned_tenant` for that one minor, read as "the organization of this tenant", with a warning; v1.0.0 removes it |
| O-2 | Platform issuers that list several tenants cannot be converted automatically, because each tenant gets its own organization | Keep them working and deprecated in v0.5.x; a command converts one once its tenants are in one organization; removed in v1.0.0 |
| O-3 | Identity provider per organization for sign-in: in 1.0? | Yes, in 13.2, first item to cut. Without it, organization users are local accounts only and existing federated users lose their tenant memberships at 1.0 |
| O-4 | A platform-managed user that today is a member of tenants: after the upgrade those tenants are in different organizations | The user is split: one organization user per organization it had memberships in, with the same credentials at the time of the upgrade and its memberships there; a platform account remains only if it holds a platform role. Federated users keep working through the platform provider until their organization registers its own (O-3) |
| O-5 | The currency of cost ceilings and cost totals of an organization | One billing currency per organization; other currencies reported separately, never converted |
| O-6 | Does the platform read the usage of an organization, now that it sets ceilings on it? | No: ADR 0054 stays as it is for the platform, which knows the ceilings it set and their refusals in its events, not the totals |
| O-7 | Tenant-managed users (managed by one tenant) stay next to organization users? | Yes, unchanged: a tenant administrator keeps managing the people of one tenant without organization rights |
| O-8 | May the platform still create a tenant in an organization and set its first administrator, or only the organization? | Both: the platform needs it to bootstrap a customer and for declarative installations |
