---
id: SPRINT-13.1
title: Organization model and isolation
epic: EPIC-13
release: v0.5
status: in-progress
design: draft 2026-12-13
---

# Sprint 13.1 — Organization model and isolation

- Epic: [13 — Organizations](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 13.1; the accepted
  [organizations design](../../../proposals/organizations-high-level-design.md) (decisions M-2, M-15, M-16,
  M-19 and §3, §4, §5, §8, §9, §11); the requirements ORG-01 to ORG-09, ORG-23 and ORG-25. "§n of the
  proposal" refers to the proposal; "§n" alone refers to this document.
- Risk class: **high** (tenant isolation with a third scope; a new authorization scope; a new level of
  key-encryption keys; the conversion of existing data during a rolling upgrade)
- Decisions implemented: ADR 0002, 0008, 0033, 0060, 0065, 0066, 0068, 0073, 0075, 0082, 0088
- Decision records changed: **new ADR 0089** (organizations: the third scope of isolation and
  authorization), **new ADR 0090** (a key-encryption key per organization), **amendment of ADR 0082** (a
  check widened to a superset; the record that an upgrade is complete), history lines on ADR 0008, 0033,
  0060, 0065, 0066, 0068, 0073 and 0088. Texts in plan.md, part E.

## 1. Outcome

After this sprint an installation has organizations. Every tenant belongs to exactly one; the tenants that
exist at the upgrade each get an organization of their own, and so does a tenant that a v0.4 instance
creates while the upgrade rolls. The platform creates, suspends and deletes organizations and no longer
creates tenants. An organization, through an administrator key issued with it, creates, renames, suspends,
reactivates and deletes its tenants up to its maximum, manages its own keys and reads its own audit log. A
third session scope keeps an organization inside its own rows: it reads nothing of any tenant and nothing of
another organization, and another organization's tenant answers as one that does not exist. Each
organization has a key-encryption key, held by the platform, that wraps the data keys of its tenants; it is
created with the organization, rotates on its own and is destroyed with the organization. Everything sealed
by v0.4 opens at every step of the upgrade.

Not delivered, by design: organization users, service accounts and issuers (13.2), grants, ceilings, usage
and events per organization (13.3), cells and the move of an organization (13.4).

## 2. Scope

### In scope

1. Migration `0021_organizations.sql`, rolling (`compatible-from 20`): tables `organization`,
   `organization_tenant`, `organization_audit_event`, `organization_audit_chain`, `organization_key`,
   `organization_kek`, `upgrade_completed`; the organization scope; the functions of §5.2; the adoption of
   existing tenants.
2. `store.WithOrganization` and the confirmed binding of a tenant inside an organization transaction; lint
   rules L-25 and L-26; the organization class of the isolation harness.
3. Authorization: `authz.ScopeOrganization`, fourteen new permissions, three built-in roles, organization
   principals; `tenant:write` removed.
4. Organization keys (`pdk_o…`) as the interim credential of an organization's administrators (D-6).
5. Administration API: platform operations on organizations and on their key versions; organization
   operations on the organization itself, its tenants, its keys and its audit log; `createTenant` and
   `updateTenant` leave the platform.
6. `vault.Keyring`: the organization key-encryption key (creation, rotation, retirement, erasure), the
   organization form of a wrapped data key, the rewrap of existing data keys by the worker; the gate that
   keeps v0.4 working until the upgrade is declared complete.
7. Worker job `organizations`: adoption, organization audit retention, completion of organization deletion.
8. Declarative documents: kind `organization`; section `tenants` moves to it; section `organizations` in
   the platform document.
9. CLI: `pandokos organization …`, `pandokos tenant …` against an organization, `pandokos upgrade
   status|complete`, `pandokos kek` for an organization.
10. Tenant move kept working with organization-wrapped data keys (D-21).
11. Documentation, requirement text and glossary, ADR 0089, ADR 0090, amendment of ADR 0082.

### Not in scope

- Organization service accounts, users, sign-in, issuers, subject mappings, credential metadata and support
  actions of an organization in its tenants (13.2). The permissions for them are declared in 13.2.
- Model grants, ceilings, usage totals, billing behaviour, the organization event stream (13.3). The
  billing currency is stored now and used in 13.3.
- A transit key of its own per organization (O-3), the pin of a cell to an organization, the move of an
  organization, the deprecation warnings of ORG-28 (13.4).
- Making "a tenant has an organization" a database constraint: impossible in a rolling migration (D-2); a
  later, non-rolling migration does it (§11).
- Any change to the data plane: an organization never calls a model, and the gateway reads nothing new.

## 3. Requirements claimed

| ID | Meaning (quoted) | Here |
|---|---|---|
| ORG-01 | "it has an ID, a unique name, a display name, a state (active, suspended, deleting), a maximum number of tenants and a billing currency" | Table `organization`; of what it owns, this sprint gives tenants and the audit log. A fourth, terminal state `deleted` (O-5) |
| ORG-02 | "Every tenant belongs to exactly one organization. There is no shared default organization and no tenant without one" | `organization_tenant`, one row per tenant; adoption (D-3). Held by the functions, not by a constraint, until the non-rolling migration (D-2, R-2) |
| ORG-03 | "On upgrade every existing tenant gets an organization of its own, with the tenant's name and display name. Its data key […] converted with no change of behaviour […] additive first and follows the upgrade policy" | The organization and the data key. Grants, ceilings, issuers, platform keys, cell pin and users are converted by 13.2 to 13.4 |
| ORG-04 | "A tenant never changes organization" | `organization_tenant_guard`: the link is immutable and never deleted |
| ORG-05 | "The platform creates organizations, each with its first administrator […] Only an organization creates, renames, suspends, reactivates and deletes its tenants, up to its maximum. The platform has no permission to create a tenant" | §5.5, §5.6; the first administrator is a key (D-6) |
| ORG-06 | "Isolation has a third scope […] a tenant of another organization answers as a tenant that does not exist […] aggregates or metadata only" | §5.2, §6; T-1405 to T-1408, T-1453 |
| ORG-07 | "permissions of its own, `organization_*`, never the platform's reused […] Every route declares its permission" | The permissions of what this sprint delivers (§5.4); the others are declared with their routes |
| ORG-08 | "`organization-admin` (every permission of the scope), `organization-auditor` (every read) and `organization-billing` […] whoever assigns a role holds every permission of it" | Three roles; `organization-billing` holds nothing until 13.3 |
| ORG-09 (part) | "The platform keeps suspension, deletion […] as emergency controls; a tenant suspended by the platform is not reactivated by its organization" | §5.6. Credentials and support actions: 13.2 |
| ORG-23 | "An organization has an audit log of its own, with its own hash chain, head, verification, export and retention […] what the platform does to an organization is in both logs" | §5.7 |
| ORG-25 (part) | "a key-encryption key of its own, held by the platform, created with the organization and wrapping the data keys of its tenants […] No key opens the data keys of two organizations. Deleting an organization destroys its key. The key rotates per organization" | §5.8. "with the transit provider, a key of its own in the transit service": O-3 |
| TEN-09, AZ-07, VLT-09 (reworked R5) | tenant lifecycle by the organization; organization lifecycle by the platform; data key wrapped by the organization's key | §5.5, §5.6, §5.8 |
| OPS-13 (ADR 0082) | rolling upgrade from the previous minor | D-1, D-4 |

## 4. Repository layout

Everything is owned by `kernel` (ADR 0088); `docs/architecture/ownership.yaml` gains the entries.

```
internal/kernel/organization/            new: ID, State, name rule (mirrors internal/kernel/tenant)
internal/kernel/store/tx.go              WithOrganization, BindOrganizationTenant, errors
internal/kernel/store/migrations/sql/0021_organizations.sql   (+ migrations.sum)
internal/kernel/store/queries/sql/organizations.sql           statements (sqlc), vault.sql extended
internal/kernel/authz/                   ScopeOrganization, permissions, roles, Principal.OrganizationID
internal/kernel/authn/                   key pattern pdk_[tpo], organization key verification
internal/kernel/vault/keyring.go         Keyring; rewrap.go extended; orgkey.go (wrap formats)
internal/kernel/admin/organizations.go, organization_tenants.go, organization_keys.go,
                      organization_audit.go, organization_kek.go
internal/kernel/orgjob/                  new: worker job "organizations" (adopt, retention, erase)
internal/kernel/declare/                 kind organization; sections organizations, tenants
internal/kernel/tenantmove/              organization key rows in the archive, rewrap through them
internal/cli/, cmd/pandokos/upgrade.go   commands
api/openapi/admin.v1.yaml                tags organizations, organization-tenants, organization-keys,
                                         organization-audit (x-pandokos-owner: kernel)
test/isolation/                          Spec.Organization, lint L-25, L-26, amended L-24
test/upgrade/, test/apitest/, test/dbtest/   helpers create an organization, then the tenant
docs/adr/0089-…, 0090-…                  new
```

## 5. Architecture

### 5.1 The upgrade: rolling, with an explicit completion

Migration 0021 declares `-- pandokos:compatible-from 20`: v0.4 instances keep serving on schema 21. This
costs three things, all accepted (D-1, D-2):

- **No change to the table `tenant`.** A column `organization_id` filled for existing rows, a foreign key or
  a trigger on `tenant` are all refused by ADR 0082. The organization of a tenant is a row of the new table
  `organization_tenant` (primary key `tenant_id`).
- **A v0.4 instance still creates tenants** (it holds the old `createTenant`). Such a tenant has no link.
  `organization_adopt_tenants()` gives every tenant without a link an organization of its own; it is called
  by the migration itself, by the worker job `organizations` on every pass, and by the admin listener at
  start. A tenant created by v0.4 is therefore adopted within one worker interval. Until then it works as in
  v0.4 (platform principals and its own principals reach it), no organization principal reaches it, and its
  data key is in the v0.4 form. A tenant imported by a move is adopted the same way.
- **A v0.4 instance cannot open a data key wrapped by an organization key.** So v0.5 writes
  organization-wrapped data keys only after the operator declared the upgrade complete (D-4):
  `pandokos upgrade complete` calls `upgrade_complete(21, …)`, which records a row in `upgrade_completed`.
  Before it, v0.5 wraps new data keys in the v0.4 form and the worker rewraps nothing into the organization
  form; organization keys are not created. After it, the keyring creates the missing organization keys and
  the worker rewraps every data key. `pandokos migrate` records completion itself when it creates the
  schema from nothing (a new installation has no v0.4 instance). After completion a v0.4 binary must not be
  started: going back is a restore (ADR 0075), and the documentation says so.

`pandokos upgrade status` prints the schema version, the completed version, the number of tenants without
an organization and the number of data keys still in the installation form. Metrics M78
`pandokos_upgrade_pending` (1 while the schema is newer than the completed version) and M79
`pandokos_vault_installation_data_keys` (data keys not yet wrapped by an organization key, from the
worker's pass).

Every other organization feature (API, scope, audit log, keys of administrators, tenant lifecycle) works
from the moment the first v0.5 admin instance runs, before completion.

### 5.2 Schema (migration 0021; full text in plan.md, part A)

| Object | Class | Notes |
|---|---|---|
| `organization` | global, explicit policies | platform scope reads and writes (state through functions only); the organization scope reads its own row. Never deleted; name unique among rows not `deleted` |
| `organization_tenant` | organization-scoped | link; immutable; platform reads, organization reads its own, a tenant session reads its own row (all three roles) |
| `organization_audit_event`, `organization_audit_chain` | organization-scoped, append-only | sealed by `audit_seal_organization()`, hash scope `organization:<id>`; the platform scope inserts and reads nothing |
| `organization_key` | organization-scoped | key ID `^o[a-z2-7]{16}$`; roles ⊆ the three built-in ones; platform inserts (first administrator) |
| `organization_kek` | organization-scoped, **no organization policy** | read and written in platform scope by admin and worker; a tenant session gets its own organization's row through `tenant_organization_kek` |
| `upgrade_completed` | global, read-only to runtime roles | written by `upgrade_complete` |
| `idempotency_key.organization_id` | nullable column + policy | rows of an organization's create operations |

Session settings: `app.scope = 'organization'` with `app.organization_id` (`organization_scope()`,
`current_organization_id()`). The scope is one setting, so a transaction is never platform and organization
at once. An organization transaction may additionally set `app.tenant_id`, only after
`organization_owns_tenant(tenant)` answered true (§5.3).

Functions (all `SECURITY DEFINER` ones start with `definer_settings_off()`, L-22):

| Function | Caller | Returns |
|---|---|---|
| `organization_owns_tenant(uuid)` | organization scope | boolean (not definer: reads through the policy) |
| `organization_tenant_create(name, display_name, time_zone, external_reference)` | organization scope, admin | tenant id; refuses over the maximum (`organization_max_tenants`) |
| `organization_tenant_update(tenant, name, display_name, external_reference)` | same | void |
| `organization_tenant_set_state(tenant, to)` | same | previous state; `tenant_suspended_by_platform`, `organization_tenant_state` |
| `organization_tenant_request_deletion(…)`, `organization_tenant_cancel_deletion(tenant)` | same | deletion id; boolean |
| `organization_tenants(tenant, after, limit)` | same | **metadata only**: id, name, display name, state, external reference, time zone, timestamps, `suspended_by`, deletion state |
| `organization_set_state(organization, to)` | platform scope, admin | tenants changed; suspension cascades; `organization_has_tenants` |
| `organization_erase(organization)` | platform scope, worker | `pending` / `erased` |
| `organization_adopt_tenants()` | platform scope, admin and worker | organizations created |
| `organization_key_lookup(key_id)` | admin, no scope | one organization id or NULL |
| `record_organization_auth_failure(key_id, reason, request_id)` | admin, no scope | boolean |
| `tenant_organization_kek(version)` | tenant session, all roles | the row of the tenant's own organization (wrapped key, never plaintext) |
| `organization_kek_hold`, `tenant_data_key_kek_guard` (replaced, same signature) | trigger path | a data key in the organization form names the active key version of the tenant's own organization |
| `organization_kek_usage(organization)`, `organization_kek_retire(organization)` | platform scope | counts per version; versions retired |
| `organization_retention(months)` | organization scope, worker | rows removed |
| `upgrade_complete(schema_version, actor)` | platform scope, admin | `completed` / `unchanged` |

An organization writes the row of a tenant only through these functions: there is no organization policy on
`tenant` or on any tenant-scoped table (L-26).

### 5.3 Store

```go
// package organization
type ID uuid.UUID            // Parse, String, IsZero as tenant.ID
type State string            // StateActive, StateSuspended, StateDeleting, StateDeleted

// package store
func (db *DB) WithOrganization(ctx context.Context, org organization.ID, fn func(pgx.Tx) error) error
// BindOrganizationTenant sets app.tenant_id in an organization transaction after the database confirmed
// that the tenant belongs to the organization of the transaction; otherwise ErrNotInOrganization and the
// transaction is unchanged.
func BindOrganizationTenant(ctx context.Context, tx pgx.Tx, t tenant.ID) error
var ErrNoOrganization, ErrNotInOrganization error
```

`WithOrganization` refuses the zero ID before any statement. In a cell pinned to a tenant (`tenancy.pinned_tenant`)
it refuses every organization but the pinned tenant's (`errCellPinned`, problem `cell_pinned`); the
organization pin is 13.4. No other code sets `app.organization_id` (lint of the Go sources, as for
`app.tenant_id`).

### 5.4 Authorization

`authz.ScopeOrganization`; `Principal.OrganizationID`, `OrganizationName`, `OrganizationState`;
`Target.OrganizationID`. `Decide`: a permission of the organization scope is held only by a principal whose
`OrganizationID` equals the target's, else `DenyNotFound`; an organization principal holds no platform or
tenant permission; a platform principal holds no organization-scope permission. A non-active organization:
reads allowed, anything else `DenyOrganizationState` (problem `organization_suspended`, 403).

| Rank | Permission | Scope | Roles |
|---|---|---|---|
| 680 | `organization:read` | organization | admin, auditor |
| 690 | `organization_tenant:read` | organization | admin, auditor |
| 700 | `organization_tenant:write` | organization | admin |
| 710 | `organization_tenant:suspend` | organization | admin |
| 720 | `organization_tenant:delete` | organization | admin |
| 730 | `organization_key:read` | organization | admin, auditor |
| 740 | `organization_key:write` | organization | admin |
| 750 | `organization_key:revoke` | organization | admin |
| 760 | `organization_audit:read` | organization | admin, auditor |
| 770 | `platform_organization:read` | platform | platform-admin, platform-auditor |
| 780 | `organization:write` | platform | platform-admin |
| 790 | `organization:suspend` | platform | platform-admin |
| 800 | `organization:delete` | platform | platform-admin |
| 810 | `kek:rotate` | platform | platform-admin |

Removed: `tenant:write`. `tenant:read`, `tenant:suspend`, `tenant:delete` stay with the platform. Roles
`organization-admin` (derived: every permission of the organization scope), `organization-auditor` (derived:
every `:read` of the scope), `organization-billing` (listed, empty until 13.3). `CanGrant` applies unchanged:
whoever creates an organization key holds every permission of the roles it gives it.

### 5.5 Administration API

Platform (tag `organizations`):

| Operation | Route | Permission |
|---|---|---|
| `listOrganizations`, `getOrganization` | `GET /v1/organizations`, `GET /v1/organizations/{organization}` | `platform_organization:read` |
| `createOrganization` | `POST /v1/organizations` | `organization:write` |
| `updateOrganization` | `PATCH /v1/organizations/{organization}` (name, display name, max tenants, billing currency) | `organization:write` |
| `suspendOrganization`, `reactivateOrganization` | `POST …/suspend`, `…/reactivate` (reason) | `organization:suspend` |
| `requestOrganizationDeletion` | `POST …/deletion` (`confirm_name`, reason) | `organization:delete` |
| `createOrganizationAdministratorKey` | `POST …/administrator-keys` | `organization:write` |
| `listOrganizationKeyVersions` | `GET …/key-versions` | `kek:read` |
| `rotateOrganizationKey` | `POST …/key-versions` | `kek:rotate` |

Organization (tags `organization-tenants`, `organization-keys`, `organization-audit`):

| Operation | Route | Permission |
|---|---|---|
| `getOwnOrganization` | `GET /v1/organization` (the organization of the caller) | `organization:read` |
| `listOrganizationTenants`, `getOrganizationTenant` | `GET /v1/organizations/{organization}/tenants[/{tenant}]` | `organization_tenant:read` |
| `createOrganizationTenant` | `POST …/tenants` | `organization_tenant:write` |
| `updateOrganizationTenant` | `PATCH …/tenants/{tenant}` | `organization_tenant:write` |
| `suspendOrganizationTenant`, `reactivateOrganizationTenant` | `POST …/tenants/{tenant}/suspend`, `/reactivate` | `organization_tenant:suspend` |
| `requestOrganizationTenantDeletion`, `cancelOrganizationTenantDeletion` | `POST`, `DELETE …/tenants/{tenant}/deletion` | `organization_tenant:delete` |
| `getOrganizationTenantDeletion` | `GET …/tenants/{tenant}/deletion` | `organization_tenant:read` |
| `listOrganizationKeys` | `GET …/keys` | `organization_key:read` |
| `createOrganizationKey` | `POST …/keys` | `organization_key:write` |
| `revokeOrganizationKey` | `POST …/keys/{key}/revoke` | `organization_key:revoke` |
| `listOrganizationAuditEvents`, `getOrganizationAuditHead`, `exportOrganizationAudit` | `GET …/audit/events`, `/audit/head`, `/audit/export` | `organization_audit:read` |

Rules:

- `{organization}` is an ID or a name, as `{tenant}` is. An operation names one permission (the generator's
  rule), so an organization reads itself through `getOwnOrganization`, which takes no identifier.
- An organization principal naming another organization, or a tenant that is not its own, gets `404` with
  the body of an unknown resource (`DenyNotFound`, `ErrNotInOrganization`, `organization_tenant_unknown`).
- `createOrganization` body: `name`, `display_name`, `max_tenants` (required), `billing_currency`,
  `administrator` `{description, expires_at}`. Response 201: the organization and `administrator_key`
  `{key_id, key}` shown once. In one platform transaction: the row, the administrator key (role
  `organization-admin`), the organization key-encryption key version 1 when the upgrade is complete, rows in
  both logs.
- `createOrganizationTenant` does what `createTenant` did (the same `Provision` steps: data key, service
  account `admin` with role `owner`, its key shown once, the tenant's audit rows, state `active`), in an
  organization transaction: `organization_tenant_create`, `BindOrganizationTenant`, the provisioning
  statements in the tenant's session, `organization_tenant_set_state(…, 'active')`. The actor of the tenant's
  rows is the organization principal.
- `updateOrganizationTenant`: name, display name and external reference through `organization_tenant_update`;
  the time zone in the tenant's session after binding (the existing guard lets a tenant session change it).
- Removed operations: `createTenant`, `updateTenant` (`POST /v1/tenants`, `PATCH /v1/tenants/{tenant}`). The
  release notes name the change. `listTenants` and `getTenant` gain `organization_id`; in a tenant's own
  session a tenant reads its `organization_id` (ORG-21, first half).
- `cancelTenantDeletion` (platform) refuses with `409 organization_state` when the tenant's organization is
  `deleting`.
- Idempotency (`Idempotency-Key`) on `createOrganization` (platform row, as today), `createOrganizationTenant`
  and `createOrganizationKey` (rows with `organization_id`).
- New problem codes: `organization_suspended` (403), `tenant_limit_reached` (409), `suspended_by_platform`
  (409), `organization_has_tenants` (409), `organization_state` (409), `upgrade_pending` (409,
  `rotateOrganizationKey` before completion).

### 5.6 Lifecycle

**Tenant, by its organization.** Create (counted against `max_tenants`: tenants not `deleted`), rename,
suspend, reactivate, request and cancel deletion (the existing staged deletion with grace, `requested_by_type
= 'service_account'`). The organization must be `active`. It cancels the deletion it requested only: the
deletion that the platform requested (`requested_by_type = 'platform'`) is refused with
`tenant_suspended_by_platform` (`suspended_by_platform` in the API), and stays.

**Who suspended.** `organization_tenant.organization_suspended_at` is set to `tenant.state_changed_at` when
the organization suspends a tenant. The cascade of the suspension of the organization by the platform does
not set it: it is a suspension of the platform's, the tenants it suspends are restored by the reactivation of
the organization (same `state_changed_at` as the organization's) and by nothing else, and the organization
cannot reactivate them one by one. A suspension is the organization's exactly while the two timestamps are
equal. Any later change of state by anyone else,
including a v0.4 instance that knows nothing of the column, moves `state_changed_at` and makes the
suspension the platform's. `organization_tenant_set_state` reactivates only a suspension of the
organization, else `tenant_suspended_by_platform`. The platform's `suspendTenant` on an already suspended
tenant takes the suspension over (clears the column). The platform reactivates anything.

**Organization, by the platform.** `suspended`: every active tenant is suspended, as a suspension of the platform
(`organization_suspended_at` stays unset; `reactivate` restores exactly those: same timestamp as the organization's `state_changed_at`, no
deletion requested); organization principals read but change nothing. `deleting`: accepted only when every
tenant is `deleting` or `deleted` (else `organization_has_tenants`); the worker calls `organization_erase`
until every tenant is `deleted`, then destroys every key version, deletes the organization's keys, writes
`organization.delete_complete` in both logs and sets `deleted`. A deleted organization keeps its row (name
reusable) and its audit log until retention removes it; no API reads that log in 13.1 (O-7).

### 5.7 Audit

`organization_audit_event` is ADR 0065 applied a third time: sealed by the database, gapless `seq` per
organization, head and anchor in `organization_audit_chain`, verification by the existing verifier with the
scope `organization:<id>`, export in the existing format with kind `organization`, retention by
`organization_retention(retention.audit_months)` from the worker job, an `audit.retention` row after the
anchor.

| In the organization's log | Actor |
|---|---|
| `organization.create`, `.update`, `.suspend`, `.reactivate`, `.delete_request` | platform (also in the platform log) |
| `organization.adopt`, `organization.delete_complete` | host (also in the platform log) |
| `organization_key.create`, `organization_key.revoke` | organization principal, or platform for an administrator key (then also in the platform log) |
| `organization_kek.rotate`, `organization_kek.retire` | platform, host (also in the platform log) |
| `tenant.create`, `.update`, `.suspend`, `.reactivate`, `.delete_request`, `.delete_cancel` | organization principal; platform when it uses an emergency control on a tenant of the organization (the platform log keeps what it writes today) |
| `auth.failure`, `audit.retention` | anonymous, organization principal, platform |

Also in the platform log: `upgrade.complete`. Details name identifiers, names, states, counts and key
version numbers; never key material, never a key's secret or hash.

### 5.8 The organization key-encryption key

```
installation KeyProvider (local key or transit key)        never in the database
  └─ wraps → organization key, 32 random bytes, per organization and version   organization_kek.wrapped_key
       └─ wraps → tenant data key                                              tenant_data_key.wrapped_key
            └─ seals → secrets (unchanged)
```

- **Organization key.** Generated by Pandokos, wrapped by `KeyProvider.Wrap` with the associated data
  `"pandokos/okek/v1" ‖ 0x00 ‖ organization id (16 bytes) ‖ version (uint32 BE)`. The same for the local and
  the transit provider (O-3). Plaintext lives in memory only, in the keyring's cache (TTL
  `cache.data_key_ttl`, dropped on the notification `organization:<id>`), zeroed on eviction.
- **Data key in the organization form.** `0x03 ‖ organization key version (uint32 BE) ‖ nonce (12) ‖
  AES-256-GCM(data key) ‖ tag`, associated data `"pandokos/dek/v2" ‖ 0x00 ‖ organization id ‖ tenant id ‖
  data key version (uint32 BE)`. `tenant_data_key.kek_version` keeps naming an installation version: the
  one that wraps the organization key. So the foreign key, `kek_retire()` and the `kek:read` listing of
  ADR 0068 keep their meaning; `organization_kek.kek_version` has the same foreign key.
- **v0.4 form** (`0x01` local, `0x02` transit, `DataAAD` v1) is read for ever and written before completion.
- **Guard.** The replaced `tenant_data_key_kek_guard` accepts the v0.4 form as before and, for the form
  `0x03`, requires the named version to be the active one of the tenant's own organization, wrapped under the
  labelled installation version (share lock on the row, so a rotation cannot retire it underneath).
- **Rotation of an organization key** (`rotateOrganizationKey`): new active version, the previous becomes
  `retiring`; the worker rewraps the data keys of the organization's tenants (unwrap, wrap, unwrap again and
  compare, update, per tenant transaction, as ADR 0068); `organization_kek_retire` then sets `retired` and
  nulls `wrapped_key`.
- **Rotation of the installation key** (unchanged for the operator): the worker rewraps each organization
  key under the active installation version, relabels the organization's data keys, rewraps data keys still
  in the v0.4 form into the organization form, then `kek_retire()` as today.
- **Erasure.** `organization_erase` retires every version (wrapped keys nulled). Tenants are erased first by
  the existing deletion, which destroys their data keys; the organization key is the second lock.
- **"Held by the platform."** No policy gives the organization scope any access to `organization_kek`; an
  organization reads no key version and rotates nothing in 13.1.

```go
// package vault
type Keyring struct{ /* provider, db, cache */ }
type KeyringOptions struct {
    Provider KeyProvider; DB *store.DB; TTL time.Duration; Now func() time.Time; Logger *slog.Logger
}
func NewKeyring(o KeyringOptions) (*Keyring, error)
func InstallationKeyring(p KeyProvider) *Keyring   // v0.4 form only: offline tools and unit tests
func (k *Keyring) Name() string
func (k *Keyring) Available(ctx context.Context) error
// WrapDataKey runs in the tenant's transaction. Organization form when the upgrade is complete and the
// tenant has an organization; else the v0.4 form.
func (k *Keyring) WrapDataKey(ctx context.Context, tx pgx.Tx, t tenant.ID, version int32, dataKey []byte) (kekVersion string, wrapped []byte, err error)
func (k *Keyring) UnwrapDataKey(ctx context.Context, tx pgx.Tx, t tenant.ID, version int32, kekVersion string, wrapped []byte) ([]byte, error)
// In a platform transaction.
func (k *Keyring) CreateOrganizationKey(ctx context.Context, tx pgx.Tx, org organization.ID) (version int32, err error)
func (k *Keyring) RewrapOrganizationKey(ctx context.Context, tx pgx.Tx, org organization.ID, version int32) error
func (k *Keyring) UpgradeComplete(ctx context.Context) (bool, error)   // cached once true
func (k *Keyring) Invalidate(org organization.ID)
func (k *Keyring) Flush()
```

`NewSealer`, `UnsealerOptions`, `OpenNamed`, `Rewrapper` and `module.Kernel.Keys` take `*Keyring` where they
took `KeyProvider`; a module still cannot unwrap (the check of 14.3 on module sources is extended to the
keyring's methods). No configuration key is added.

### 5.9 Worker

`Rewrapper.Pass` order: installation versions as today; if the upgrade is complete, for every organization
not `deleted`: create the missing active organization key, rewrap organization keys under a non-active
installation version, rewrap or relabel its tenants' data keys, `organization_kek_retire`; then
`kek_retire()`. Job `organizations` (`internal/kernel/orgjob`, every worker interval, safe on several
workers): `organization_adopt_tenants()`; `organization_retention` per organization; `organization_erase`
for organizations `deleting`.

### 5.10 Declarative documents

Kind `organization` (applied and exported by an organization principal, for its own organization): section
`tenants` (the external reference per tenant name; apply never creates a tenant), moved from the platform
kind. The platform document gains `organizations` (display name, maximum of tenants, billing currency per
organization name; apply never creates an organization). A platform document that still holds `tenants` is
refused with a message that names the organization document.

### 5.11 Tenant move

Until 13.4 moves whole organizations: `tenant-move export` adds the `organization_kek` rows of the tenant's
organization to the archive (wrapped; useless without the source's installation key); `rewrap` unwraps the
data keys through them and writes them in the v0.4 form under the destination's key; `import` refuses a data
key in the organization form. The destination adopts the tenant into an organization of its own and its
worker rewraps.

## 6. Isolation, permissions, security

- **Three scopes, one setting each transaction.** Policies of organization-scoped tables are named
  `organization_isolation` and compare `organization_id` with `current_organization_id()` under
  `organization_scope()` (L-25). No policy of a tenant-scoped table mentions the organization scope (L-26):
  an organization reaches tenant rows only by binding the tenant after `organization_owns_tenant`, or
  through the definer functions of §5.2, whose result columns are a fixed list checked by T-1408.
- **Not found, not forbidden**, for anything of another organization, with a body equal to that of an
  unknown identifier (T-1453, generated from the OpenAPI document so that a new route without the negative
  test fails the suite).
- **Tenant names stay unique in the installation** in 13.1 (O-6): `createOrganizationTenant` with a name
  used by another organization answers `409`, which reveals that the name exists. Accepted for one release.
- **The platform scope** reads `organization`, `organization_tenant`, `organization_key` metadata (never the
  secret: only its hash is stored, and the column is not selected by any statement but verification) and
  `organization_kek`; it inserts into an organization's log and reads none of it. It also sees the
  idempotency rows of organizations (the v0.4 policy matches rows without tenant); they hold no secret.
- **Gateway role**: no privilege on any new table except its own link row and `upgrade_completed`; it calls
  `tenant_organization_kek` in a tenant session only. An organization key presented to the gateway listener
  is an invalid key (401).
- **Secrets**: organization key plaintext, data key plaintext and the secret of an organization key never
  reach logs, errors, problem bodies, audit details, metrics or notifications (canary tests T-1434). The
  administrator key is returned once and stored as a hash, as platform and virtual keys are.
- **No escalation**: an organization key is created only with roles whose permissions the creator holds;
  the database refuses roles outside the three built-in ones.
- **Threat model**: ADR 0089 lists the new boundary; the monthly review document gets a section (part E).

## 7. Test infrastructure and CI

- `test/isolation`: `Spec.Organization` (organization-scoped tables with fixtures for two organizations),
  the generated matrix role × scope (none, tenant, platform, organization A, organization B), L-24 amended,
  L-25, L-26.
- `test/dbtest`, `test/apitest`: `NewOrganization(t)` and `NewTenant(t)` that creates the organization first;
  every existing test that called `createTenant` goes through them.
- `test/upgrade`: `PREVIOUS` unchanged (v0.4.1); the v0.4 binary on schema 21; the mixed fleet.
- CI: no new job; `make check`, `make test-upgrade`, `make test-transit` cover the new suites. No release
  workflow is touched.

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | Migration 0021 is rolling (`compatible-from 20`), as the epic asks; v0.5 is not a stop-migrate-start release (O-1) |
| D-2 | The organization of a tenant is a link table, not a column of `tenant`; "every tenant has an organization" is held by functions and adoption until a later non-rolling migration |
| D-3 | Adoption is one idempotent function called by the migration, by the worker on every pass and at admin start; an adopted organization takes the tenant's name (suffix on collision), `max_tenants = 1` (O-8) and the tenant's active currency |
| D-4 | Organization-wrapped data keys are written only after an explicit, audited `upgrade complete`; a fresh installation is complete at `migrate` (O-2) |
| D-5 | Third scope: `app.scope = 'organization'` + `app.organization_id`; a tenant is bound in an organization transaction only after the database confirmed membership; no organization policy on tenant-scoped tables |
| D-6 | The first administrator is an organization key (`pdk_o…`) holding organization roles directly, as platform keys do today; 13.2 turns keys into keys of organization service accounts (O-4) |
| D-7 | The platform can issue a further administrator key for an organization (`organization:write`): the way into adopted organizations and the recovery path |
| D-8 | Permissions of §5.4 are declared now; those of 13.2 and 13.3 are declared with their routes. `tenant:write` is removed, not deprecated |
| D-9 | `organization-billing` exists from 13.1 and holds nothing until 13.3 |
| D-10 | Platform operations on organizations use platform permissions named `organization:write/suspend/delete` and `platform_organization:read` (O-9); the `organization_*` names are the organization scope's |
| D-11 | Organization routes live under `/v1/organizations/{organization}/…`; the platform's tenant routes keep their paths |
| D-12 | An organization writes tenant rows only through definer functions; the platform's guards on `tenant` are unchanged |
| D-13 | Who suspended a tenant is derived from `organization_suspended_at = state_changed_at`, so that a v0.4 instance cannot leave a stale mark |
| D-14 | Suspending an organization suspends its active tenants in the database; the data plane is unchanged |
| D-15 | An organization is deleted only when all its tenants are being deleted or deleted; the worker completes it; the state `deleted` is terminal and frees the name |
| D-16 | The organization key is generated by Pandokos and wrapped by the installation provider, for both providers; a transit key per organization is proposed for 13.4 (O-3) |
| D-17 | The organization form of a data key is `0x03` with associated data v2; `tenant_data_key.kek_version` names the installation version under the organization key |
| D-18 | `vault.Keyring` replaces `KeyProvider` in sealer, unsealer, rewrapper and `module.Kernel.Keys`; no new configuration |
| D-19 | Only the platform rotates an organization key (`kek:rotate`); the organization reads nothing of its key |
| D-20 | The organization audit log is a third pair of tables with the existing seal, verification, export and retention; retention uses `retention.audit_months` |
| D-21 | Tenant move keeps working by carrying organization key rows and rewrapping to the v0.4 form; replaced in 13.4 |
| D-22 | Declarative kind `organization`; `tenants` moves there; platform gains `organizations`; neither creates |
| D-23 | `tenant_deletion.requested_by_type` is widened to a superset by replacing its check; ADR 0082 and L-24 are amended to allow exactly that (O-10) |
| D-24 | In a cell pinned to a tenant only that tenant's organization is reachable and no organization is created |
| D-25 | The time zone of a tenant is changed in the tenant's session after binding; name, display name and external reference through the function |

## 9. Tests

IDs continue from T-1400. `db` needs PostgreSQL, `api` the admin listener of the test harness, `up` the
upgrade suite.

### New tests

**Schema and isolation**

| ID | Kind | Test |
|---|---|---|
| T-1401 | db | 0021 on a schema-20 database with tenants in every state: each tenant not `deleted` has one organization (name, display name, maximum 1, currency), one `organization.adopt` row at `seq` 1 of its log, one platform row with the count; deleted tenants have none |
| T-1402 | db | adoption is idempotent; a name collision gets the suffix; two concurrent calls create one organization per tenant |
| T-1403 | unit | L-24: 0021 passes; a check replaced by a superset passes; narrower, different column or different shape fails |
| T-1404 | up | the v0.4 binary on schema 21 serves, creates, suspends and reactivates a tenant, requests and cancels its deletion, seals and opens a secret; its tenant is adopted on the next worker pass |
| T-1405 | db | matrix per new table: role × scope (none, tenant, platform, organization A, organization B) × SELECT/INSERT/UPDATE/DELETE against the expected table of §5.2 |
| T-1406 | db | generated over every tenant-scoped table of the harness: an organization session without a bound tenant reads and writes no row |
| T-1407 | db | the gateway role holds nothing on the new tables but its link row and `upgrade_completed`, and executes only `tenant_organization_kek` |
| T-1408 | db | every definer function of 0021 is in the harness list, refuses the wrong scope, and returns exactly the columns listed (metadata only for `organization_tenants`) |
| T-1409 | db | `organization_tenant`: identifiers immutable, no delete, no truncate; a tenant never gets a second link |
| T-1410 | db | `organization`: transitions, `deleted` immutable, never deleted, name unique among not deleted, state not updatable by a runtime role |
| T-1411 | db | organization functions on tenants: create up to the maximum then `organization_max_tenants`; another organization's tenant is `organization_tenant_unknown` in every function; update; duplicate name |
| T-1412 | db | suspended by the organization → reactivated by it; suspended by the platform → `tenant_suspended_by_platform`; platform takes over an organization's suspension |
| T-1413 | db | a v0.4-style `UPDATE tenant SET state` on a tenant suspended by its organization makes the suspension the platform's |
| T-1414 | db | organization suspension cascades to active tenants; reactivation restores only those; a tenant with a deletion requested stays suspended |
| T-1415 | db | `deleting` refused with live tenants; `organization_erase` answers `pending`, then `erased`: key versions retired and nulled, keys deleted, rows in both logs; a second call changes nothing |
| T-1416 | db | organization chain: sealed fields cannot be supplied, gapless under concurrency, a row verified under another organization's scope fails, update, delete and truncate refused |
| T-1417 | db | `organization_retention`: anchor moves, verification passes, `audit.retention` row; worker and organization scope only |
| T-1418 | db | the platform scope inserts into an organization's log and selects no row of it |
| T-1419 | db | `organization_kek`: versions in order, one active, transitions, wrapped under the active installation version only, retired has no key, no organization-scope access |
| T-1420 | db | data key guard: v0.4 form as before; organization form needs the active version of the tenant's own organization and the matching label; a tenant without organization is refused the organization form |
| T-1421 | db | `organization_kek_usage` counts per version; `organization_kek_retire` keeps a version in use and retires a free one with a platform row |
| T-1422 | db | `organization_key`: constraints, a revoked key stays revoked, lookup returns one id, a failure is recorded for a known key only |
| T-1423 | db | idempotency rows of an organization are invisible to another organization and to tenant sessions |
| T-1424 | db | `upgrade_complete`: wrong version refused, second call `unchanged`, audited; `migrate` on an empty database records completion, on schema 20 does not |
| T-1425 | unit | L-25 and L-26 on fixtures: an organization table without the policy, a tenant table whose policy names the organization scope |

**Keys**

| ID | Kind | Test |
|---|---|---|
| T-1426 | unit | organization form: bytes, round trip; a changed organization, tenant, data key version or key version fails to open |
| T-1427 | db | before completion new data keys are in the v0.4 form and no organization key exists; after it new ones are in the organization form within the cache TTL |
| T-1428 | db | the v0.4 sealed fixture opens after 0021, after adoption, after completion, during the rewrap (stopped half way), after it, after an organization rotation and after an installation rotation |
| T-1429 | db | no key opens two organizations: the data key row of a tenant of A presented with B's key row fails |
| T-1430 | db | organization rotation: old version retiring then retired and nulled; secrets open throughout on a second instance (cache dropped by the notification) |
| T-1431 | db | installation rotation: organization keys rewrapped, data keys relabelled, the old installation version retired |
| T-1432 | db | the rewrap resumes after a failure between any two steps and is safe with two workers |
| T-1433 | db | erasure: after `organization_erase`, saved copies of the tenants' data key rows cannot be opened although the installation key is available |
| T-1434 | db, api | canaries: organization key bytes, data key bytes and an organization key's secret appear in no log line, error, problem body, audit detail, metric, notification payload or export |
| T-1435 | transit | T-1427, T-1430, T-1431 with the transit provider |
| T-1436 | db | provider credentials of the gateway module sealed in a new tenant use an organization-form data key; a module source that calls an unwrap method of the keyring fails the source check |

**Authorization**

| ID | Kind | Test |
|---|---|---|
| T-1437 | unit | registry: the fourteen permissions with scope and rank, ranks unique, `tenant:write` absent; golden table of the roles |
| T-1438 | unit | `Decide`: organization principal × (own organization, other → not found, tenant permission, platform permission); platform and tenant principals hold no organization-scope permission; non-active organization |
| T-1439 | unit | `CanGrant` for organization roles: an auditor-only principal cannot give `organization-admin` |
| T-1440 | unit | every operation declares a permission; every permission of §5.4 is used by an operation |

**Administration API**

| ID | Kind | Test |
|---|---|---|
| T-1441 | api | `createOrganization`: organization and administrator key once; rows in both logs; key version 1 when complete; replay with the same idempotency key; duplicate name 409; validation |
| T-1442 | api | list, get and update by the platform; lowering the maximum below the current count is accepted and blocks creation |
| T-1443 | api | suspend and reactivate an organization: tenants refused on the data plane as suspended, organization writes `organization_suspended`, reads work; reactivation restores |
| T-1444 | api | organization deletion end to end with the worker; refused with a live tenant; platform cancel of a tenant deletion refused while `deleting` |
| T-1445 | api | administrator key issued by the platform for an adopted organization; both logs |
| T-1446 | api | authentication: valid, wrong secret (401, `auth.failure` in the organization's log), revoked, expired, unknown key ID, an organization key on the gateway listener (401) |
| T-1447 | api | `getOwnOrganization` returns the caller's; an organization key on `getOrganization` and `listOrganizations` is forbidden and learns nothing; another organization's ID or name in an organization route: 404 with the body of an unknown one |
| T-1448 | api | tenants of an organization: create (tenant, first key once, data key, tenant audit rows by the organization principal), list and get (the columns of §5.2 only), update, time zone |
| T-1449 | api | `tenant_limit_reached`; a deleted tenant frees a place |
| T-1450 | api | suspend and reactivate by the organization; `suspended_by_platform` |
| T-1451 | api | deletion request, read and cancel by the organization; the whole deletion of an organization-created tenant completes |
| T-1452 | api | platform emergency controls on a tenant of an organization: suspend, reactivate, request deletion; rows in the platform log and in the organization's |
| T-1453 | api | **cross-organization, generated**: for every operation under `/v1/organizations/{organization}` and every `{tenant}` and `{key}` in it, B's key on A's identifiers answers 404 equal to unknown; the test fails for an operation it does not cover |
| T-1454 | api | the platform creates no tenant: the two removed operations are gone; a platform key on organization tenant routes is forbidden; no permission of the platform roles creates a tenant |
| T-1455 | api | organization keys: list, create, revoke; the secret once; no escalation; an auditor key reads and changes nothing |
| T-1456 | api | organization audit: list with filters, head, export verified by the CLI; the platform reads none of it by API; the organization reads no tenant log and no platform log |
| T-1457 | api | key versions: list (`kek:read`), rotate (`kek:rotate`), both logs; `upgrade_pending` before completion |
| T-1458 | api | idempotency of `createOrganizationTenant` and `createOrganizationKey` |
| T-1459 | api, db | pinned cell: the pinned tenant's organization works; `createOrganizationTenant` and `createOrganization` answer `cell_pinned`; the key of another organization is refused by authentication as `tenant_not_pinned` and `WithOrganization` of another organization is `ErrTenantNotPinned` |
| T-1460 | api | a tenant reads its `organization_id`; `listTenants` of the platform carries it |

**Declarative, CLI, worker, upgrade**

| ID | Kind | Test |
|---|---|---|
| T-1461 | unit | organization document: export and apply of `tenants`; an unknown or foreign tenant name is refused as unknown; nothing is created |
| T-1462 | db | platform document: `organizations`; a document holding `tenants` is refused with the pointer |
| T-1463 | unit | CLI: `organization` commands, `tenant create` against an organization, `upgrade status`, `upgrade complete`, `kek rotate --organization` |
| T-1464 | db | job `organizations`: adopts, runs retention with `retention.audit_months`, completes a deletion; two workers at once |
| T-1465 | up | upgrade of the v0.4.1 database: migrate, start v0.5, what v0.4 showed is unchanged but for the documented differences (`tenant get` without `organization_id`, the head of every tenant's log; the platform's log gains the adoptions; the rest is the traffic suite T-1130 and the documents T-1135), every tenant has an organization |
| T-1466 | up | mixed fleet on schema 21: both versions serve; an organization, a tenant and a credential made by v0.5 open on v0.4; a tenant created by v0.4 is adopted; after v0.4 stops and `upgrade complete`, the worker rewraps everything and every secret opens; a v0.4 started afterwards answers 503 |
| T-1467 | db | tenant move with organization keys: export, rewrap, import, adoption and rewrap at the destination; a v0.4-form tenant moves as before; import refuses the organization form |
| T-1468 | unit | metrics M78 and M79 |
| T-1469 | unit | ownership: the new packages and tables have the owner `kernel`; the map test passes |

### Changed tests of earlier sprints

- Every test that creates a tenant through `createTenant` or the helpers: goes through `NewOrganization` and
  `createOrganizationTenant`; assertions unchanged.
- Tests of `tenant:write` and of `createTenant`/`updateTenant` (permission tables, OpenAPI snapshots, CLI,
  SDK suites): replaced by T-1437, T-1448, T-1454.
- Rewrap and rotation tests of sprint 6.3 and 14.3 (T-1373, T-1374 keep fixture and assertions): the sealer
  and unsealer are built with a keyring; expected wrapped form depends on completion.
- Declarative tests of the platform section `tenants`: moved to the organization kind (T-1461).
- Tenant move tests: T-1467 adds; the existing ones run with `InstallationKeyring`.
- Isolation harness counts (tables, policies, definer functions, lint rules) and the generated permission
  document.

### Requirement coverage

| Requirement | Tests |
|---|---|
| ORG-01 | T-1410, T-1441, T-1442 |
| ORG-02, ORG-03 | T-1401, T-1402, T-1404, T-1465, T-1466 |
| ORG-04 | T-1409 |
| ORG-05 | T-1441, T-1445, T-1448, T-1449, T-1454 |
| ORG-06 | T-1405 to T-1408, T-1423, T-1425, T-1447, T-1453 |
| ORG-07, ORG-08 | T-1437 to T-1440, T-1455 |
| ORG-09 (part), TEN-09 | T-1412 to T-1414, T-1450, T-1452 |
| ORG-23 | T-1416 to T-1418, T-1456, T-1464 |
| ORG-25, VLT-09 | T-1419 to T-1421, T-1426 to T-1436 |
| AZ-07 | T-1441 to T-1444 |
| OPS-13 | T-1403, T-1404, T-1424, T-1465, T-1466 |

## 10. Definition of done for this sprint

1. Every test of §9 exists and passes; `make check`, `make test-upgrade`, `make test-transit`,
   `make test-sdk`, `make generate-check`, `make secrets` (`no leaks found`) pass.
2. The isolation suite covers every new table and function; the harness fails for a table or a definer
   function it does not know.
3. The probes of plan part F were each made, seen to fail and removed.
4. The v0.4 sealed fixture is unchanged in git and opens at every step (T-1428).
5. ADR 0089 and 0090 exist; ADR 0082 is amended; the history lines are written; requirements, glossary,
   architecture, operations and reference documents are updated; the release notes of v0.5 name the removed
   operations, the removed permission and the completion step.
6. `docs/architecture/ownership.yaml` holds every new package and table.
7. No file under `.github/workflows/release*.yml` changed; `test/upgrade/PREVIOUS` unchanged.
8. Section 13 "As built" is added to this file at closing.

## 11. Consequences for later sprints

**13.2 — People, service accounts and issuers.**
- Organization keys become keys of **organization service accounts**: a table `organization_service_account`
  with roles; `organization_key` gains `service_account_id`; a migration creates one service account per
  existing key with that key's roles and drops the meaning of `organization_key.roles` (the column stays
  until the non-rolling migration). `createOrganization` then creates a service account or a user as first
  administrator; the response field `administrator_key` stays. `createOrganizationAdministratorKey` becomes
  the creation of an administrator account.
- `Principal` of an organization gets the service account's or user's ID as actor; audit rows written in
  13.1 carry the key ID only.
- New permissions with their routes: `organization_service_account:*`, `organization_credential:read/revoke`,
  `organization_support:*`, `organization_issuer:*`, `organization_subject_mapping:*`, `organization_user:*`.
  The permissions `organization_key:*` stay.
- `BindOrganizationTenant` is the one way for the new routes into a tenant; each gets its line in T-1453.
- `tenant_deletion.requested_by_type` already accepts `service_account`; `user` is there.
- Sign-in, the platform issuer conversion and the split of platform-managed users are untouched by 13.1.

**13.3 — Grants, ceilings, usage and events.** `organization.billing_currency` and `max_tenants` exist.
`organization-billing` gets its permissions. The organization event stream adds tenant created, suspended
and deleted to what 13.1 writes in the audit log only. Tenant names can become unique per organization once
no platform document names a tenant (O-6). The organization's name for a tenant session (ORG-21) needs a
definer function.

**13.4 — Cells and move.** The pin of a cell to an organization replaces D-24; the organization move
replaces D-21 and carries `organization_kek` rows verbatim; a transit key per organization (O-3) if
accepted; the non-rolling migration that makes the link mandatory can ship with the first release after
v0.5 (`compatible-from` rule of ADR 0082).

**Epic 10 (and any new tenant-scoped table).** A new table of a tenant needs nothing for organizations: an
organization reaches it only through a route that binds the tenant. A new organization-scoped table needs
the policy `organization_isolation`, an entry in `Spec.Organization` and in the ownership map. A module
receives `*vault.Keyring` in `Kernel.Keys`.

**Next release.** `upgrade_completed` is general: a later rolling migration that needs "no older binary
runs" reads it for its own version.

## 12. Risks and open points

### What was verified while designing

- Migrations 0001 to 0020 and the draft 0021 were applied on PostgreSQL 16 with tenants present: adoption
  created the organizations, links and log rows. The functions were then exercised by role and scope:
  tenant creation up to the maximum, refusal for another organization's tenant, suspension by organization
  and by platform (including a v0.4-style update), the cascade, deletion request and cancel, key guard, key
  usage and retirement, erasure, auth failure, retention call, a second adoption with a name collision.
  Not exercised there: the Go code, the lints, `upgrade_complete` against a real `schema_migration` table.
- `tenant_data_key.wrapped_key` accepts 32 to 1024 bytes: the organization form (65 bytes) fits.
- The existing checks of `audit_event.actor_type` and `idempotency_key.principal_kind` already allow
  `service_account`; only `tenant_deletion.requested_by_type` does not (D-23).
- The v0.4 policies on `tenant` let the owner read and update a tenant only under `pandokos.erasure`; 0021
  adds the matching insert policy for `organization_tenant_create`.
- A notification payload that v0.4 does not know (`organization:<id>`) at most flushes a cache there (read
  in the caches' `Invalidate`; confirmed by T-1404).
- L-24 as written rejects the `DROP CONSTRAINT` of D-23 and nothing else in 0021 (by reading the lint; the
  lint was not run on the draft).

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | An organization reads or changes a tenant of another through a route added later | one binding function; no organization policy on tenant tables (L-26); T-1453 generated from the document |
| R-2 | A tenant without organization exists for a while (v0.4 instance, import) | adoption on every worker pass and at admin start; `upgrade status` counts them; the platform still reaches it |
| R-3 | A v0.4 instance is started after completion and cannot open organization-form keys | completion is explicit and audited; documented as point of no return; v0.4 fails closed on the unknown form (T-1466) |
| R-4 | A data key is lost during the rewrap | unwrap-and-compare before update, per-tenant transaction, share lock on the key version, T-1428, T-1432; back up before `upgrade complete` (documented) |
| R-5 | An organization key is destroyed while a data key still needs it | `organization_kek_retire` counts users under lock; `organization_erase` only when every tenant is `deleted` |
| R-6 | The removal of `createTenant` breaks automation of operators | release notes; the CLI keeps `tenant create` with `--organization`; error text of the removed route names the new one |
| R-7 | The sprint is large (schema, scope, keys, API) | parts sized for separate agents; second review on store/authz, keyring, rewrap and organization routes; O-3 already moves the transit key out |
| R-8 | The interim organization key becomes permanent | §11 fixes the conversion; `organization_key` shape already fits a service account reference |
| R-9 | A platform deletion or reactivation races the organization's | functions lock the tenant row; state transitions are checked by the existing guard |

### Open points (raised to the maintainer)

| # | Point | Recommendation |
|---|---|---|
| O-1 | Rolling migration (link table, adoption, gate) or a stop-migrate-start release for v0.5, which would allow a column on `tenant` and no gate | **Rolling**, as the epic and ADR 0082 ask; the cost is D-2 and D-4 |
| O-2 | The completion step: explicit `pandokos upgrade complete` by the operator, or automatic when the worker sees no old instance | **Explicit**: Pandokos has no registry of running instances; a Helm post-upgrade hook can call it later |
| O-3 | ORG-25 "with the transit provider, a key of its own in the transit service" reverses ADR 0073 decision 6 (Pandokos never creates, rotates or deletes transit keys) and needs a provider per organization | **Move to 13.4** (or a sprint of its own): in 13.1 the organization key is wrapped by the installation's transit key; isolation between organizations holds; ORG-25 is claimed in part |
| O-4 | First administrator in 13.1: an organization key with roles (D-6), or delay organization principals to 13.2 and let the platform act for organizations meanwhile | **Organization key**: otherwise 13.1 cannot remove `tenant:write` nor test the scope through the API |
| O-5 | A fourth organization state `deleted` (ORG-01 lists three) | **Add it** and amend ORG-01: the row must outlive the erasure for the audit log and the name must be reusable |
| O-6 | Tenant names unique in the installation (reveals a name across organizations by a 409) or per organization now | **Installation-wide in 13.1**; per organization in 13.3, when platform documents and platform routes stop naming tenants by name alone |
| O-7 | The audit log of a deleted organization: kept until retention, readable by nobody through the API | **Accept for 13.1**; a platform export of a deleted organization's log is a small later addition if asked |
| O-8 | `max_tenants` of an adopted organization: 1 (the installation behaves as before; the platform raises it) or a higher default | **1** |
| O-9 | Name of the platform's read permission on organizations (the proposal names none) | **`platform_organization:read`**, held by `platform-admin` and `platform-auditor` |
| O-10 | Amend ADR 0082 and L-24 to allow replacing `CHECK (col IN (…))` by a superset in a rolling migration | **Amend**. If refused: organization deletion requests are stored with `requested_by_type = 'user'` and the key ID in `requested_by_id` until the non-rolling migration |
| O-11 | Platform keeps `reactivateTenant` (the epic names suspension and deletion only) | **Keep**: it is the undo of the platform's own suspension |

### Maintainer decisions on the open points (2026-12-13)

| # | Decision |
|---|---|
| O-1 | **Rolling**, as recommended (ADR 0082); D-2 and D-4 accepted |
| O-2 | **Explicit** `pandokos upgrade complete`; no chart hook in 13.1 |
| O-3 | **Moved to 13.4**: in 13.1 the organization key is wrapped by the installation provider (D-16), for local and transit alike; ORG-25 is claimed in part and completed in 13.4 |
| O-4 | **Organization key** as first administrator (D-6); 13.2 turns it into a key of an organization service account |
| O-5 | **Add `deleted`** and amend ORG-01 |
| O-6 | **Installation-wide in 13.1**; uniqueness per organization is decided in 13.3 |
| O-7 | **Accepted** for 13.1 |
| O-8 | **1** |
| O-9 | **`platform_organization:read`**, held by `platform-admin` and `platform-auditor` |
| O-10 | **Amend** ADR 0082 and L-24 for a superset `CHECK` |
| O-11 | **Keep** `reactivateTenant` for the platform |

## 13. As built

What differs from the design above, as accepted during the sprint. The design text is kept as written; this section
wins where they differ.

- **Process.** Tests were committed failing before the code (part B); the later parts' tests were build-tagged or
  skipped until their part. Each part had a second review against the design; all findings were fixed and the last round of
  every part had none.
- **Reviews that changed the design.**
  - The organization's suspension cascade is a suspension "of the platform": the SQL was kept and the text corrected (§5.6).
  - Part A: a deadlock in concurrent tenant creation, a data-key hold bypassed by updating `wrapped_key` alone, an organization
    cancelling a platform deletion, and a tenant-move release blocked by the link were fixed.
  - C1: failures of an unknown or deleted organization's `pdk_o` key are audited in the platform log; virtual keys accept only
    tenant and self scopes.
  - C2/C3: the rewrap could create a key for an organization erased mid-pass, and new data keys failed during rotation of the
    installation key (the v0.4 form is then written under the provider until the organization key is under the active version).
    Fixed with `organization_kek_open`, `organization_kek_stale`, a savepoint retry then `kek_unavailable`, invalidation in every
    role that holds a keyring, the M78 callback and the stop on `kek_replaced`.
  - C4/C5: an organization could cancel a deletion requested by a signed-in platform user; it cannot.
- **Names and shapes that differ.** `store` helpers use the repository's `Tx` types, `store.ErrNoOrganizationScope`,
  `store.ErrTenantAlreadyBound`, `store.InSavepoint`; `KindServiceAccount`, `OrganizationTenantWrite` and `Principal.CanGrant`
  are the names in `authz`; organization roles do not hold `identity:read`. The probe migration is
  `test/probe/sql/0022_probe.sql`. L-24 accepts a superset `CHECK` and `CREATE OR REPLACE TRIGGER` of an earlier trigger whose
  events or columns only change (`replacesTrigger`).
- **The keyring (D-18).** `*Keyring` everywhere; `vault.InstallationKeyring` serves tests and offline tools;
  `Rewrapper.StopAfter` is a test hook; `internal/telemetry` redacts `pdk_[top]`; organization keys have no single-flight (a
  note in the code); `.gitleaks.toml` covers `pdk_o`.
- **API.** `createOrganizationTenant` and `updateOrganizationTenant` arrived with part C4. `cancelOrganizationTenantDeletion` is a
  `DELETE` and takes no reason (the generator forbids a required body on `DELETE`); a tenant stays suspended after a cancelled
  deletion. Idempotency of the organization operations is per organization. The first administrator key is created by an explicit
  rule (`organization:write`, role `organization-admin`) rather than by `CanGrant`. `store.DB.Provision` and the sqlc
  `CreateTenant`/`UpdateTenant` remain as test fixtures only. The CLI delegates `kek list|rotate --organization` from `kek`; the
  organization key creation row records `description` on both paths.
- **Upgrade.** `RecordUpgradeComplete` is in `store`, and `pandokos migrate` records completion when it creates the schema from
  nothing. The upgrade world of the suite is built by v0.4.1 through the platform (`PlatformCreates` in fixtures and topology
  when the binary has no `organization` command), and the suite runs a mixed fleet.
- **Declarative (C6).** The platform document has an `organizations` section (Order 65; `max_tenants: 0` means not managed); an
  unknown tenant in an organization document is a plan conflict, since apply never creates; `--organization` on `declare
  export` and `apply`; the v0.4 fixtures are untouched.
- **Tenant move (C7).** The manifest is version 2 only when `organization_kek` is exported (the v0.4 manifest and inventory
  fixtures are unchanged); the preflight refuses a data key in the organization form and names `tenant-move rewrap`.
  **Release deletes the source tenant's `organization_tenant` link** (decision of the orchestrator) and leaves the single-tenant
  organization behind for the platform to delete; 13.4 replaces this with the move of an organization.
- **Documentation.** ADR 0089 and 0090 are written as `proposed`; the amendment of ADR 0082 and the history lines are as in
  plan.md, part E.
- **Also.** `TestImportAtStart` dated a file import 30 days back, which stopped working once the embedded price snapshot was older
  than 30 days; it now uses a fixed date before any snapshot.
- **Not verified locally** (CI only): the image build, `make test-compose`, `make test-container`, `make test-kind`,
  `make test-drill`, and `make test-transit` against a real key service (T-1435 ran against the in-process double).
- **Review of the sprint (corrections to sections 5 and 9).**
  - `getOwnOrganization` counts its tenants through `organization_tenants()` (the tenant table is not visible in the
    organization scope); T-1447 asserts the count.
  - `organizationTenantID` never resolves a name to a `deleted` tenant (names are unique among the others only).
  - `createOrganizationTenant` takes `admin_service_account_name` and `admin_key_expires_at` again, as `createTenant` did
    (CLI `--admin-name`, `--admin-key-expires-at`); `TenantRef` gains `organization_id`, which `getMe` fills for a tenant's own
    key (T-1460).
  - `rotateOrganizationKey` locks the organization row (two rotations at once run in turn), and
    `createOrganizationAdministratorKey` share-locks it, so no key is inserted on an organization being erased.
  - `audit.export` is not recorded in the organization's log: the tenant's export records none, and the organization's does as
    it does (struck from the table of 5.7).
  - T-1461 is a unit test with a fake client, not a db test; T-1459 states what is true of another organization in a pinned
    cell: its key is refused by authentication (`tenant_not_pinned`) and by the store, not answered with `cell_pinned`, which
    the two creating operations answer; T-1465 compares what v0.4 showed for tenants and their log heads and refers the rest to
    T-1130 and T-1135.
  - T-1466 and T-1404 run the real v0.4 binary through the steps they claim; T-1467 completes the upgrade at the destination, runs
    its worker and opens a credential under the destination organization's key.
