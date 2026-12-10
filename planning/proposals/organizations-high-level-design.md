---
title: Organizations — high-level design and roadmap proposal
status: accepted
date: 2026-12-10
---

# Organizations: high-level design and roadmap proposal

This is a proposal, not a frozen design. It states what an organization is, what changes in the
product, how the roadmap to 1.0 is reorganized, and how the maintainer decided the open points
(section 13). Sprint designs follow the usual lifecycle once the proposal is accepted.

## 1. Why

Today the topology has two levels: the **platform** (one installation, one operator) and the
**tenants** under it. The glossary equates a tenant with a customer organization.

A service provider that runs Pandokos signs a contract with **one customer** that needs **many
tenants**: a SaaS vendor that opens one tenant per customer of its own, or a company that opens one
tenant per department. Today that customer would need platform permissions (`tenant:write`,
`platform_issuer:write`, `platform_limit:*`) and would then see and administer every other
customer's tenants. There is no level at which a customer administers its own tenants and nothing
else.

The organization is that level: **platform → organization → tenant**.

## 2. Decisions taken by the maintainer

| # | Decision |
|---|---|
| M-1 | Epic 9 (Gemini, Azure OpenAI, model aliases, unified endpoint, tenant-supplied endpoints) leaves the plan to 1.0 and is unscheduled, with no target date |
| M-2 | The organization is mandatory: every tenant belongs to exactly one organization. On upgrade every existing tenant gets an organization of its own with the tenant's name. There is no shared default organization |
| M-3 | An organization creates its tenants, provides the token issuers and sets limits on its tenants. The permission list of section 5 is validated |
| M-4 | An organization reads the consumption of its tenants: totals per model of requests, tokens and costs |
| M-5 | Provider credentials at the organization level are out of 1.0 |
| M-6 | Organization permissions are new permissions of their own (`organization_*`), not the platform's reused |
| M-7 | Users belong to a level: platform (administrators only), organization, or tenant. No user is shared between organizations |
| M-8 | Model grants cascade: the platform grants to the organization, the organization to its tenants |
| M-9 | A price list of the organization (to resell to its tenants) is after 1.0 |
| M-10 | Authentication and authorization are separate: a key and a token mapped to the same service account can do exactly the same things. Service accounts exist at the platform, organization and tenant level |
| M-11 | **A service account of an organization only administers.** It never calls a model and never acts as a service account of a tenant |
| M-12 | **There are no tenant issuers.** Token issuers are registered by the organization. The administrators of a tenant create the tenant's service accounts and map identities of the organization's issuers onto them, for what the tenant "buys" from the organization |
| M-13 | **No tenant claim.** A token selects its tenant through its subject mapping; one identity of an issuer is mapped at most once |
| M-14 | The platform issuer is kept, for the platform's own programs: its tokens map to service accounts of the platform. Binding to a client certificate is optional (as for organizations); the documentation states the risk and recommends binding for sensitive production environments, supported today by Keycloak only |
| M-15 | **A tenant never changes organization.** It is created in an organization and stays there until it is deleted |
| M-16 | **One key-encryption key per organization from v0.5.0**, held by the platform: it wraps the data keys of the organization's tenants. A key-encryption key held by the customer in its own key service comes after 1.0 |
| M-17 | The move between cells moves an organization: `tenant-move` becomes `organization-move` |
| M-18 | **The platform reads the totals of each organization** (requests, tokens and costs per model and period), never the detail per tenant: each level reads the totals of the level directly below it, never the detail of the levels further down |
| M-19 | **The platform creates organizations, each with its first administrator; only the organization creates its tenants** |

## 3. The model

- **Organization.** The party the platform has an agreement with. It has an ID, a unique name, a
  display name, a state (`active`, `suspended`, `deleting`), a maximum number of tenants and a billing
  currency (see O-5). It owns tenants, users, service accounts, token issuers, ceilings on its
  tenants, an audit log and an event stream.
- **Tenant.** Unchanged in what it is: the unit of isolation of data, secrets, limits and usage, and
  the only place where models are called. It gains one attribute: its organization. A tenant is created
  in an organization and stays there until it is deleted (M-15).
- **Platform.** The installation. It owns the catalogue, the prices, the key-encryption key, the
  organizations and the ceilings on organizations. It does not administer tenants in day to day work:
  it does so through the organization, or through a support action.

The glossary changes: a tenant is no longer "a customer organization" but "an isolated workspace of an
organization"; an organization is "a customer of the platform".

### Isolation

Row-level security stays keyed by tenant: nothing in the tenant policy loosens. A third session scope
is added next to the platform scope and the tenant scope:

- **Organization scope**: the session names one organization. It reads and writes the
  organization's own tables (its users, service accounts, issuers, ceilings, audit rows, events) and
  nothing of any tenant.
- An organization principal administers a tenant only through routes that open **that tenant's**
  session, after the database confirmed the tenant belongs to the organization. A tenant of another
  organization answers `404`, as a tenant that does not exist.
- What an organization reads across its tenants (the tenant list, usage totals) comes from definer
  functions that return aggregates or metadata only, the pattern the product already uses for the
  directory of issuers and of memberships.

Every new organization-scoped table gets a policy and isolation tests, and every new route a
cross-organization negative test: the definition of done extends by one level.

## 4. What an organization can and cannot do

Everything below applies to the organization's own tenants only, and never beyond what the platform
granted to the organization. Everything is **administration**: an organization never calls a model.

| Area | Organization | Stays with the platform |
|---|---|---|
| Tenants | Create (up to its maximum; only the organization creates tenants, M-19), rename, suspend, reactivate, request and cancel deletion | Suspension and deletion as emergency controls; a tenant suspended by the platform is not reactivated by the organization |
| Service accounts and keys | Organization service accounts and their keys, for automation | Platform service accounts and platform keys |
| Tenant credentials | Read metadata, disable and revoke with a reason | — |
| Support actions | Open, read and close in its tenants, audited in the tenant | Same, on any tenant |
| Token issuers | The organization's issuers, used by its own service accounts and by its tenants (section 6) | The platform issuer, for the platform's programs only |
| Limits | Ceilings on its tenants | Ceilings on organizations (section 7) |
| Users | The users of the organization | Platform administrators |
| Catalogue | Read what was granted to it; grant those models to its tenants | Providers, endpoints, models, prices |
| Usage | Totals of its tenants (section 8) | Totals of each organization, never per tenant (section 8) |
| Audit | Its own audit log | The platform's audit log |
| Events | Its own events | The platform's events |
| Metrics, key-encryption key | — | Installation only |
| Organizations | — | Create, suspend, delete, set the tenant maximum, pin a cell |

## 5. Permissions and roles

A new permission scope, `organization`, next to `platform`, `tenant` and `self` (M-6).

| New permission | Allows |
|---|---|
| `organization:read` | Reading the organization: its state, tenant maximum, currency, pinned cell |
| `organization_tenant:read` / `:write` / `:suspend` / `:delete` | Listing, creating, renaming, suspending, deleting tenants of the organization |
| `organization_service_account:read` / `:write` | Service accounts of the organization and their organization roles |
| `organization_key:read` / `:write` / `:revoke` | Keys of the organization's service accounts |
| `organization_credential:read` / `:revoke` | Metadata of the credentials of its tenants; disabling and revoking with a reason |
| `organization_support:open` / `:read` | Support actions in its tenants |
| `organization_issuer:read` / `:write` / `:delete` | The organization's token issuers |
| `organization_subject_mapping:read` / `:write` / `:delete` | Mapping identities of its issuers onto its **own** service accounts |
| `organization_limit:read` / `:write` / `:delete` | Ceilings on the organization's tenants |
| `organization_user:read` / `:write` | The users of the organization and their organization roles |
| `organization_grant:read` / `:write` | The models granted to the organization; granting them to its tenants |
| `organization_usage:read` | Usage totals of its tenants |
| `organization_audit:read` | The organization's audit log, its head and its export |
| `organization_event:read` | Exporting the organization's events |

Platform permissions after the change:

- **New:** `organization:write`, `organization:suspend`, `organization:delete` (platform scope);
  `platform_usage:read` (totals per organization, M-18);
  `platform_service_account:read` / `:write`; `platform_subject_mapping:*` (identities of the
  platform issuer onto platform service accounts). `platform_limit:*` now means ceilings on
  organizations.
- **Kept:** `catalog:*` (grants now name an organization), `platform_key:*` (keys now belong to a
  platform service account), `platform_issuer:*` (the issuer of the platform's programs),
  `platform_audit:read`, `platform_event:read`, `metrics:read`, `kek:read`, `user:*` (platform
  administrators only), `tenant:read`, `tenant:suspend`, `tenant:delete`, `tenant_credential:*`,
  `tenant_support:*` (the platform keeps the emergency controls on any tenant).
- **Removed:** `tenant:write`. The platform creates an organization with its first administrator (a
  person or a service account with a key); from there only the organization creates and renames its
  tenants (M-19).

Tenant permissions after the change:

- **Removed:** `token_issuer:write` and `token_issuer:delete` (M-12).
- **Changed:** `token_issuer:read` reads the issuers the organization makes available to the tenant;
  `subject_mapping:*` maps identities of those issuers onto the tenant's service accounts.
- **Unchanged:** everything else, `service_account:*` included.

Built-in roles of the organization scope: `organization-admin` (everything above),
`organization-auditor` (every `:read`), `organization-billing` (`organization_usage:read`,
`organization_limit:*`, `organization_grant:read`). Platform service accounts and their keys can now
hold any platform role, not only `platform-admin`, so that a monitoring program holds
`platform-auditor` and nothing more. The rule against escalation (ADR 0060) applies unchanged at every
level: whoever assigns a role holds every permission of it.

## 6. Identity: people, programs, issuers

Two kinds of subjects, kept apart as today:

- **People** sign in to the administration API and get a session. They never call a model.
- **Programs** present a credential on every request: a key or a token. A token never becomes a
  person.

Two different objects, which must not be confused:

| Object | Serves | What it is | ADR |
|---|---|---|---|
| **Sign-in identity provider** | People | The OpenID Connect provider a person is sent to in the browser to sign in | 0058 |
| **Token issuer** | Programs | A registration saying "tokens of this provider, for this audience, are believed"; each identity in them is mapped onto one service account | 0045 |

### 6.1 People

| Level | Local account | Single sign-on | Notes |
|---|---|---|---|
| **Platform** | Yes | Yes: the provider of the operator's configuration (`auth.oidc`, as today) | Platform administrators only. Group rules keep `platform:<role>`; `tenant:<name>:<role>` disappears, because a platform user is a member of no tenant |
| **Organization** | Yes; the username is unique within the organization | Yes: a sign-in provider **registered by the organization as data** (O-3) | Group rules of the organization: `organization:<role>` and `tenant:<name>:<role>` for its tenants |
| **Tenant** | Yes, as today | No | A tenant administrator keeps managing the people of one tenant (O-7) |

- Sign-in names the organization: Pandokos then knows which local accounts to check and which
  provider to send the browser to (the "home realm discovery" of SaaS products). Without an
  organization the person signs in as the platform. The administration host of a cell pinned to an
  organization can imply it.
- A person who works for two organizations has two accounts. Nothing links them.
- A platform administrator enters a tenant only through a support action (ADR 0061), audited in the
  tenant.
- Passwords, throttling and sessions are the same at every level (ADR 0057).

### 6.2 Programs

| Level | Service account | Credentials | What it does |
|---|---|---|---|
| **Platform** | Platform service account (new; existing platform keys become one with `platform-admin`) | Platform keys; tokens of the **platform issuer** | Administers the platform, with the roles it holds |
| **Organization** | Organization service account (new) | Organization keys; tokens of an **organization issuer** | **Administers only** the organization and its tenants, with its own permissions. Never calls a model; never acts as a tenant's account (M-11) |
| **Tenant** | Tenant service account (as today) | Virtual keys; tokens of an **organization issuer** | Calls models and administers its tenant, with the roles it holds |

A key and a token mapped to the same service account do exactly the same things (M-10): the
permissions belong to the account, not to the credential.

### 6.3 Token issuers

| Issuer | Registered by | Its identities are mapped onto | Mapped by |
|---|---|---|---|
| **Platform issuer** | Platform | Platform service accounts | Platform (`platform_subject_mapping:*`) |
| **Organization issuer** | Organization | Organization service accounts, or service accounts of the organization's tenants | The organization for its own accounts; **the tenant's administrators** for the tenant's accounts (`subject_mapping:*`) |

- **The organization decides which identity providers are trusted; the tenant decides which program
  becomes which of its accounts.** A tenant registers no issuer (M-12). An organization issuer is
  available to every tenant of the organization.
- **One identity, one account.** An identity (subject) of an issuer is mapped onto at most one
  service account in the whole organization: an organization account or an account of one tenant.
  The token therefore needs no tenant claim (M-13): the mapping says which account, and so which
  tenant. This also works with providers that cannot add custom claims to tokens of programs.
- The pair (issuer, audience) stays unique in the installation, so two registrations never compete
  for one token.
- Certificate binding (sprint 8.4) is available on both kinds of issuer and stays optional (M-14),
  with the guard on mapped accounts. The guide states the risk of a bearer token on an account of the
  platform or of an organization and recommends binding for sensitive production environments; among
  the verified providers only Keycloak supports it today. The administration listener refuses bound
  tokens since sprint 8.4; it must learn to request a client certificate for platform and organization
  programs that use binding (sprint 13.2).
- Tokens on the administration listener stay behind `tokens.admin_listener` (off by default).

### 6.4 What happens to the issuers of today

| Today | After the upgrade |
|---|---|
| A tenant issuer (`trusted_issuer`) | An issuer of the tenant's organization (each tenant has its own organization, M-2), with the same mappings onto the same tenant accounts: same behaviour |
| A platform issuer whose identities map into **one** tenant each | An issuer of the organization of that tenant; if they map into tenants of several organizations, see O-2 |
| A platform issuer with an identity mapped in **several** tenants (the tenant chosen by the claim) | Not convertible: it breaks "one identity, one account". The upgrade lists these identities; the operator separates them (one identity per tenant). Warning in v0.5.x, refused in v1.0.0 |
| The tenant claim of platform issuers | Ignored, then removed |

The test rig scenarios that use the tenant claim (Keycloak and authentik, `pandokos_org`) are
rewritten on the new model in sprint 13.2.

## 7. Limits: what each level sets

Today `platform_limit_rule` holds, for each metric, a default ceiling that applies to **each tenant
on its own** and an optional row that replaces it for one tenant. A limit on a sum over tenants
cannot be expressed.

The proposal follows the practice of hierarchical quotas (cloud organization → account quotas,
Kubernetes resource quotas): each level caps the level below, a child never exceeds its parent, and
the sum of the children's caps may exceed the parent's (overcommitment), because the parent's cap is
enforced on the real total.

| Level | Who sets it | What it caps | Default row |
|---|---|---|---|
| **Platform ceiling** | Platform | **The organization as a whole**: the total of all its tenants. This is the contract between the provider and its customer | A default for every organization without a row of its own |
| **Organization ceiling** | Organization | **One tenant** of the organization (what a platform ceiling is today) | A default for every tenant of the organization without a row of its own |
| **Tenant rule** | Tenant | The tenant, a service account or a key, as today | — |

- A request is admitted only if every level admits it; it reserves and settles at every level. The
  refusal names the level (`platform`, `organization` or `tenant`).
- The platform does not set a ceiling on a single tenant any more: its counterparty is the
  organization. It keeps suspension as the emergency control on a tenant.
- **New technical element:** a counter per organization in the counter store, loaded from the
  ledgers of the organization's tenants at start, like the per-tenant counters today. It is consistent
  within a cell, which is one of the reasons an organization lives in one cell (section 10).
- **Upgrade is exact:** with one organization per tenant, "the total of the organization" equals "the
  tenant". A platform row for tenant T becomes the platform row of T's organization; the platform
  default becomes the default for organizations. No ceiling changes meaning on the day of the upgrade.
- **Currencies** (O-5): cost metrics are in the tenant's active currency today. A cost ceiling on a
  whole organization needs one currency. Proposal: the organization has a billing currency; a cost
  ceiling or a cost total counts the tenants whose active currency is that one, and tenants in another
  currency are reported separately and never converted. Request and token ceilings have no such
  problem.

## 8. Usage totals (M-4, M-18)

ADR 0054 says usage is the tenant's and no one else reads it. A new ADR amends it with one rule:
**each level reads the totals of the level directly below it, never the detail of the levels further
down.**

| Reader | Reads | Never reads |
|---|---|---|
| **Organization** | Per tenant of its own, provider, model, currency and period (hour or day): requests, token sums, cost | Single usage records, principals, keys, caller metadata, limit events of the tenant's own rules, tenant price lists |
| **Platform** | Per organization, provider, model, currency and period: requests, token sums, cost. Enough to bill the customer, check its ceilings and plan capacity | Anything per tenant; anything the organization does not read either |

- **Source:** the usage rollup that already exists per tenant, summed by definer functions that return
  aggregates only: for the tenants of the calling organization, or per organization for the platform.
  A report route and an export at each level (`organization_usage:read`, `platform_usage:read`).
- **Transparency:** the tenant reads which organization it belongs to and that the organization reads
  its totals; the organization reads that the platform reads the organization's totals.
- **Costs** are computed at the price the tenant's ledger used (catalogue or the tenant's own list).
  Totals never merge currencies. A price list of the organization is after 1.0 (M-9).
- Operational telemetry is unchanged: metrics, logs and traces still carry no cost or token count per
  tenant or per organization (ADR 0054 point 3, ADR 0055).

## 9. Audit, events and encryption

- **Audit.** An organization audit log with its own hash chain, head, verification, export and
  retention (ADR 0065 applied a third time). It records what organization principals do at the
  organization level. What they do inside a tenant is in the tenant's log, as support actions are
  today; what the platform does to the organization is in both logs. Permission
  `organization_audit:read`.
- **Events.** An organization event stream through the outbox to a signed webhook of the
  organization: tenant created, suspended, deleted; an organization ceiling reached or exhausted; the
  platform ceiling on the organization reached or exhausted. Permission `organization_event:read`.
- **Encryption: one key-encryption key per organization (M-16).** Today the hierarchy is one
  key-encryption key per installation (local file or external transit service) wrapping one data key
  per tenant. From v0.5.0 it has three levels, all held by the platform:

  | Level | Key | Held where |
  |---|---|---|
  | Installation | The key-encryption key of today (`vault.kek.*`) | Local file or transit service, as today |
  | Organization | **Organization key-encryption key**, created with the organization | With the transit provider: a key of its own in the transit service, one per organization. With the local provider: random bytes stored in the database, wrapped by the installation key |
  | Tenant | Data key, as today | In the database, now wrapped by the key of the tenant's organization |

  - **Cryptographic separation between customers** inside one cell: no key opens the data keys of two
    organizations.
  - **Cryptographic erasure of a whole organization.** Deleting an organization destroys its key: the
    data keys of all its tenants become unreadable at once in the database, and in backups once the
    key is destroyed in the transit service (or, with the local provider, once the installation key
    version that wrapped it is retired, as ADR 0068 already does for tenants).
  - **Rotation per organization**, with the re-wrap of its tenants' data keys, next to the rotation of
    the installation key, which re-wraps the organization keys only.
  - **Cost:** the gateway opens the organization key once and caches it like the data keys; key
    versions, the rewrap job, the restore drill and the move gain one level.
  - **Customer-managed keys** (the organization points to its own key service and can withdraw the
    key) come after 1.0. The three-level hierarchy is what makes them possible: only the place where
    the organization key is held changes.

## 10. Deployment: organizations and cells

### Practice this follows

- **Silo, pool, bridge** (SaaS tenant-isolation models): pooled customers share a stack, siloed
  customers get one each, a bridge routes to both behind one API.
- **Cell-based architecture**: a cell is a complete, independent copy of the stack; a thin router in
  front; every customer is placed in exactly one cell; a cell has a maximum size and the installation
  grows by adding cells; moving a customer between cells is a controlled, rare operation.

Pandokos already has cells, the pin, the bridge and the move (sprints 8.2 and 8.3). What changes is the
**unit of placement**.

### The rules

1. **An organization lives in exactly one cell, and its tenants follow it.** Its ceilings on a total,
   its usage totals, its users, its issuers and its audit log need one database and one counter store.
   Spreading an organization over cells needs a control plane above the cells, which is after 1.0.
2. **A silo is pinned to an organization.** `tenancy.pinned_organization` replaces
   `tenancy.pinned_tenant`: the cell serves the tenants of that organization and no other, pooled among
   themselves and separated by row-level security. A cell pinned to a tenant today becomes a cell
   pinned to that tenant's organization (which holds that one tenant): same guarantee (O-1).
3. **A pool cell holds many organizations.**
4. **A cell belongs to whole organizations; no silos inside silos.** A tenant never leaves its
   organization (M-15), so it never leaves its organization's cell. A customer that wants one tenant
   isolated in a cell of its own opens a separate organization, which the platform pins, and creates
   the tenant there.
5. **The move moves an organization (M-17).** `tenant-move` becomes `organization-move`: the
   organization with all its tenants and its key-encryption key, in one operation, with the same
   guarantees: suspended source, digests, audit chains carried verbatim, release behind a receipt.
   `tenant-move` stays the name in v0.4.0, where it is released.

### Scaling

- **Within a cell: more instances.** A cell is a full installation with any number of gateway replicas
  behind its load balancer; the gateway is stateless and the counters are shared (sprints 8.1 and 8.2).
  An organization's silo scales by adding replicas, like any cell.
- **Automatic scaling is the orchestrator's job, configured by the platform operator.** On Kubernetes
  that is a horizontal autoscaler on the gateway deployment; optional autoscaler values in the chart
  are a small item of sprint 13.4. The organization does not configure scaling: it is capacity of the
  platform.
- **The ceiling of a cell is its database and its counter store.** When a pool cell approaches its size
  limit, the platform adds a cell and places new organizations there; an organization that outgrows a
  pool cell is moved to a silo.
- **Automatic provisioning of cells** stays out of scope, as the requirements already say. The
  "Kubernetes operator for cells" remains after 1.0.

## 11. Upgrade of an existing installation

| What exists | What the upgrade does |
|---|---|
| A tenant | An organization with the tenant's name and display name is created and the tenant is linked to it (M-2) |
| A tenant's data key | Re-wrapped by the key-encryption key of the tenant's new organization, created by the upgrade (M-16); done by the worker's rewrap job, as a rotation is |
| A model grant to a tenant | A grant to the tenant's organization and a grant from the organization to the tenant (M-8) |
| A platform ceiling for a tenant; the platform default | The platform ceiling of the tenant's organization; the default for organizations (section 7) |
| A tenant issuer | An issuer of the tenant's organization, same mappings (section 6.4) |
| A platform issuer | Converted where possible; otherwise listed for the operator (section 6.4, O-2) |
| A platform key | A platform service account with `platform-admin` holding that key |
| A platform-managed user with memberships | See O-4 |
| A tenant-managed user | Unchanged |
| A cell pinned to a tenant | Pinned to the tenant's organization (O-1) |
| Catalogue, prices, key versions, platform audit | Unchanged |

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

v0.4.0 loses epic 9 and its theme becomes "Scale-out"; all its sprints are done, so it can be released
as soon as its acceptance criteria are re-read without the provider items. Hardening comes after
organizations on purpose: the load tests, the failure injection and the independent security
assessment must cover the organization level.

### Epic 13 — Organizations

| # | Sprint | Outcome |
|---|---|---|
| 13.1 | Organization model and isolation | The organization entity and the upgrade that gives every tenant one; the platform creates organizations with their first administrator and only organizations create tenants; declarative documents split by level (the platform's, each organization's); the organization scope in the database and in authorization, with isolation tests; organization roles; the organization's audit log; the organization's key-encryption key, with rotation, erasure and the rewrap of existing data keys; the platform manages organizations; an organization creates, suspends and deletes its tenants within its maximum |
| 13.2 | Identity | Users per level and sign-in that names the organization; a sign-in provider per organization (first to cut); service accounts of the platform and of the organization, with keys and tokens; organization issuers, the end of tenant issuers and of the tenant claim, the platform issuer for platform programs; the administration listener requests a client certificate for bound tokens; support actions and tenant credentials at the organization scope; the IdP rig on the new model |
| 13.3 | Governance | Model grants in cascade; ceilings of the platform on organizations and of organizations on tenants, with the per-organization counter; usage totals for the organization and for the platform, and the ADR that amends ADR 0054; organization events |
| 13.4 | Organizations and cells | The pin of a cell to an organization; `organization-move`; the bridge guide by organization; optional autoscaler values in the chart; removal of what 13.1–13.3 deprecated |

The riskiest sprint is first: a wrong isolation model would surface in 13.1. Every sprint is high risk
in the sense of the sprint process (authorization, isolation or migration of existing data). 13.2 is
the largest and may be split in two (people; programs and issuers).

### Epic 10 — Hardening (unchanged in content)

10.1 Performance and resilience; 10.2 Independent security assessment; 10.3 Documentation and 1.0.
Their scope now includes the organization level.

### Epic 9 — unscheduled

Gemini, Azure OpenAI, model aliases (CAT-07), the unified endpoint (GW-15) and tenant-supplied
endpoints (CAT-03) keep their descriptions and move out of the release table.

### After 1.0 (additions)

Key-encryption key of the organization held by the customer in its own key service; price list of the organization; provider
credentials of the organization; a control plane above cells (an organization across cells, a unified
view); tenant-level silos inside an organization.

### Documents that change when this is accepted

`planning/roadmap.md`; a new `planning/epics/13-organizations/epic.md`; the epic 9 file (status and
release); the requirements (a new family `ORG-nn`, the glossary, IAM requirements on issuers and
service accounts, the release of CAT-02 tier 2, CAT-03, CAT-07, GW-15, the out-of-scope table, the
acceptance criteria of v0.4.0, v0.5.0 and v1.0.0); the draft release notes. Decision records are
written by the sprints.

## 13. Decisions on the open points (2026-12-10)

| # | Question | Decision |
|---|---|---|
| O-1 | `tenancy.pinned_tenant` is merged but not released | **Accepted.** Release v0.4.0 as it is. v0.5.0 introduces `pinned_organization` and accepts `pinned_tenant` for that one minor, read as "the organization of this tenant", with a warning; v1.0.0 removes it |
| O-2 | A platform issuer of today whose identities map into tenants that, after the upgrade, are in different organizations cannot become one organization issuer, because the pair (issuer, audience) is unique | **Accepted.** Kept working and deprecated in v0.5.x; a command converts it once its tenants are in one organization, or the operator gives each organization its own audience; refused in v1.0.0 |
| O-3 | Sign-in provider per organization: in 1.0? | **Accepted.** Yes, in 13.2, first item to cut. Without it, organization users are local accounts only |
| O-4 | A platform-managed user that today is a member of tenants that, after the upgrade, are in different organizations | **Accepted.** The user is split: one organization user per organization it had memberships in, with the same credentials at the time of the upgrade and its memberships there; a platform account remains only if it holds a platform role. Federated users keep working through the platform provider until their organization registers its own (O-3) |
| O-5 | The currency of cost ceilings and cost totals of an organization | **Accepted.** One billing currency per organization; other currencies reported separately, never converted |
| O-6 | Does the platform read the usage of an organization? | **Changed: yes, the totals per organization, never per tenant** (M-18, section 8) |
| O-7 | Tenant-managed users stay next to organization users? | **Accepted.** Yes, unchanged: a tenant administrator keeps managing the people of one tenant without organization rights |
| O-8 | May the platform create a tenant in an organization? | **Changed: no.** The platform creates organizations with their first administrator; only the organization creates its tenants (M-19). A single-customer installation creates its one organization first. The upgrade is not affected: the organizations of existing tenants are created by the migration |
