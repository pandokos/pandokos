---
id: SPRINT-13.2
title: Identity
epic: EPIC-13
release: v0.5
status: done
design: draft 2026-12-14
---

# Sprint 13.2 — Identity

- Epic: [13 — Organizations](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 13.2; the accepted
  [organizations design](../../../proposals/organizations-high-level-design.md) (decisions M-7, M-10 to M-14,
  O-2, O-3, O-4, O-7 and §4, §5, §6, §11); the requirements ORG-09 to ORG-17 and ORG-28;
  [sprint 13.1](../13.1-organization-model-and-isolation/sprint.md), §11. "§n of the proposal" refers to the
  proposal; "§n" alone refers to this document.
- Risk class: **high** (authentication and authorization of programs and people at three levels; identity
  mapping; the conversion of existing issuers, keys and users during a rolling upgrade)
- Decisions implemented: ADR 0045, 0046, 0056, 0057, 0060, 0061, 0075, 0082, 0087, 0088, 0089
- Decision records changed: **new ADR 0091** (identity by level: service accounts of the platform and of the
  organization, organization issuers, one identity one account, users of an organization), **amendments** of
  ADR 0045 (who registers an issuer; no tenant claim), 0056 (a user belongs to a level), 0061 (an organization
  opens support actions), 0082 (L-24 counts from the declared version), 0087 (the administration listener
  requests a client certificate), history lines on ADR 0057, 0060 and 0089. Texts in plan.md, part E.

## 1. Outcome

After this sprint every credential belongs to a service account and every person to one level. The platform
and each organization have service accounts with keys and tokens; a key and a token of the same account do
the same things. Token issuers are registered by the organization and are available to all its tenants; a
tenant registers none and maps identities of those issuers onto its accounts; an identity is mapped at most
once in the organization, so a token needs no tenant claim. The platform issuer serves the platform's own
programs. An organization has users of its own, who sign in by naming the organization. An organization
opens support actions and reads and revokes credentials in its tenants. The administration listener can
request a client certificate, so a bound token of a platform or organization program is accepted there.

What v0.4 holds is converted: tenant issuers become issuers of the tenant's organization at once, mirrored
while v0.4 instances still run; platform keys get a service account each; when the operator declares the
upgrade complete, the platform issuers that can become an organization's do, and the platform-managed users
with memberships are split by organization. What cannot be converted keeps working, is listed for the
operator and is refused from v1.0.0.

Not delivered, by recommendation (O-2): the sign-in provider that an organization registers as data
(ORG-17). Not delivered, by design: grants, ceilings, usage and events (13.3); cells and the move (13.4).

## 2. Scope

### In scope

1. Migration `0022_identity.sql`, rolling (`compatible-from 20`), and rule L-24 as amended (D-1, D-2).
2. Service accounts of the platform and of the organization; keys belong to them; `Principal` carries the
   account.
3. Organization issuers; `identity_mapping`; token authentication without a tenant claim; refusal of
   platform and organization accounts on the inference listener; the legacy path of platform issuers that
   still list tenants.
4. The conversion (`identity_convert`), its completion step, the list for the operator and the
   deprecation warnings of ORG-28 for identity.
5. Users of an organization: local accounts, sign-in that names the organization, sessions, memberships in
   the organization's tenants; the split of platform-managed users (O-4).
6. Support actions and credential oversight by an organization in its tenants.
7. The administration listener requests a client certificate for bound tokens.
8. Administration API, CLI, declarative documents, tenant export and tenant move on the new model.
9. The identity-provider rig (Keycloak, authentik, Hydra) and the upgrade suite on the new model.
10. Documentation, requirement text, ADR 0091 and the amendments.

### Not in scope

- The sign-in provider per organization and its group rules (ORG-17; O-2). Outline in §5.12.
- The pin of a cell to an organization, and so the administration host that implies an organization
  (13.4).
- Dropping the tables of v0.4 (`trusted_issuer`, `subject_mapping`, `platform_issuer_tenant`,
  `platform_key.role`): a later non-rolling migration (§11).
- Any change to virtual keys, tenant service accounts, tenant-managed users, passwords, throttling and
  session formats.

## 3. Requirements claimed

| ID | Meaning (quoted) | Here |
|---|---|---|
| ORG-09 (rest) | "it reads credential metadata and disables or revokes a tenant credential with a reason, and opens, reads and closes support actions in its tenants, audited in the tenant […] The platform keeps […] credential and support controls on any tenant" | §5.8 |
| ORG-10 | "Service accounts exist at the platform, organization and tenant level. A key and a token mapped to the same service account can do exactly the same things […] A service account of an organization only administers: it never calls a model and never acts as a service account of a tenant" | §5.3, §5.5; T-1489, T-1490 |
| ORG-11 | "Platform service accounts and their keys can hold any platform role […] The platform issuer is kept for the platform's own programs only […] Existing platform keys become a platform service account holding the administrator role" | §5.3, §5.9 (one account per key, D-3) |
| ORG-12 | "Token issuers are registered by the organization and are available to every tenant of the organization. A tenant registers none […] The pair (issuer, audience) is unique in the installation" | §5.4 |
| ORG-13 | "an identity of an issuer is mapped onto at most one service account in the whole organization […] A token carries no tenant claim […] A claim naming a tenant on a platform issuer is ignored, then removed" | §5.4, §5.5; the claim is read only on a legacy platform issuer (D-9) |
| ORG-14 | "Binding a token to a client certificate (IAM-16) is available on platform and organization issuers and stays optional. The documentation states the risk […] The administration listener requests a client certificate for platform and organization programs that use binding" | §5.7 |
| ORG-15 | "Users belong to one level […] No user is shared between organizations […] A platform user is a member of no tenant […] A platform-managed user with memberships in tenants of several organizations is split on upgrade, one organization user each, with the same credentials" | §5.6, §5.9; federated users stay as they are (O-4, D-14) |
| ORG-16 | "Sign-in names the organization […] without one the person signs in as the platform. A username is unique within an organization. Passwords, throttling and sessions are the same at every level" | §5.6 |
| ORG-17 | "An organization registers a sign-in identity provider of its own, as data" | **Not claimed** (O-2) |
| ORG-28 (identity) | "keeps working with a warning until v1.0.0 […] a platform issuer whose identities map into tenants of different organizations; an identity mapped in several tenants" | §5.9. The pin of a cell: 13.4 |
| IAM-02, IAM-04 | service accounts at three levels; a virtual key belongs to one tenant account | §5.3; virtual keys unchanged |
| IAM-07, IAM-08 | "A trusted issuer is registered by an organization […] or by the platform, for platform programs only"; "an identity is mapped onto at most one service account in the organization" | §5.4 |
| IAM-09, IAM-10 | sign-in through a provider or a local account; "memberships in one or more tenants of its level's organization" | local accounts of an organization (§5.6); the provider of the organization is ORG-17 |
| IAM-15, IAM-16 | certificate authorities per issuer; bound tokens | unchanged; apply to `organization_issuer` (§5.4, §5.7) |
| AZ-06 | "Platform roles […] and from R5 any role a platform service account holds" | §5.3 |
| OPS-13 (ADR 0082) | rolling upgrade from the previous minor | §5.1, §5.9 |

## 4. Repository layout

Everything is owned by `kernel` (ADR 0088) except the credential oversight routes, which the `llm-gateway`
module owns as it owns `tenant_credential:*`.

```
internal/kernel/store/migrations/sql/0022_identity.sql        (+ migrations.sum)
internal/kernel/store/queries/sql/identity.sql, people.sql    statements (sqlc); issuers.sql, users.sql changed
internal/kernel/authz/                   permissions of §5.2; Principal.ServiceAccountID
internal/kernel/authn/                   accounts behind keys; tokens.go on issuer_resolve / identity_lookup;
                                         legacy.go (the v0.4 path of platform issuers that list tenants)
internal/kernel/account/, session/       sign-in in an organization; the principal of an organization user
internal/kernel/admin/platform_service_accounts.go, platform_subject_mappings.go, identity_legacy.go,
                      organization_service_accounts.go, organization_issuers.go,
                      organization_subject_mappings.go, organization_users.go, organization_support.go;
                      token_issuers.go, subject_mappings.go, platform_issuers.go, platform_keys.go,
                      organization_keys.go, organizations.go, members.go, support.go changed
internal/kernel/orgjob/                  the pass calls platform_keys_adopt and identity_convert
internal/kernel/declare/, tenantexport/, tenantmove/, lifecycle/   the new tables
internal/modules/llmgateway/perm, gwadmin/organization_credentials.go
internal/config/, internal/server/       listeners.admin.tls.request_client_certificate
internal/cli/, cmd/pandokos/upgrade.go   commands
api/openapi/admin.v1.yaml                tags of §5.10
test/isolation/                          Spec entries, L-24 amended, definer list
test/idp/, test/upgrade/, test/apitest/, test/dbtest/, test/e2e/   helpers and scenarios on the new model
test/probe/sql/0023_probe.sql            renamed from 0022
docs/adr/0091-…                          new
```

## 5. Architecture

### 5.1 The upgrade: three moments

Migration 0022 declares `-- pandokos:compatible-from 20`. v0.4 instances keep authenticating with the tables
they know, which 0022 does not change. v0.5 reads the new tables only, with one exception (the legacy
platform issuers, §5.9). The conversion is one idempotent function, `identity_convert()`, called by the
migration, by the worker job `organizations` on every pass, at the start of the administration listener and
by `pandokos upgrade complete`.

| Moment | What is converted | What v0.4 instances see |
|---|---|---|
| Migration and every pass **before completion** | Platform keys get an account (`platform_keys_adopt`). Tenant issuers and their mappings are **mirrored** into the tenant's organization under the same identifiers; what v0.4 changes or removes is followed on the next pass | Their own rows, untouched |
| **`pandokos upgrade complete`** (the record of 13.1, schema version ≥ 22) and every pass after | The mirrored rows become the organization's own and the v0.4 rows are deleted; each platform issuer that lists tenants of one organization becomes an issuer of that organization; platform-managed local users with memberships are split | Nothing: none runs |
| Until v1.0.0 | What could not be converted is served as in v0.4 and listed (§5.9) | — |

Before completion, v0.5 refuses to change or delete a mirrored issuer or mapping and to disable a platform
service account (`409 upgrade_pending`): a v0.4 instance would not follow. New issuers, mappings and accounts
are created freely; a v0.4 instance does not accept them (it fails closed) until it is replaced. Users of an
organization wait for the completion: a v0.4 instance would read one as a platform-managed user (§13).
The documentation says: finish the roll-out, complete the upgrade, then manage identities.

### 5.2 Permissions

`authz.Principal` gains `ServiceAccountID` for platform and organization programs (D-5). Ranks continue
after 810.

| Rank | Permission | Scope | Roles |
|---|---|---|---|
| 820 | `platform_service_account:read` | platform | platform-admin, platform-auditor |
| 830 | `platform_service_account:write` | platform | platform-admin |
| 840 | `platform_subject_mapping:read` | platform | platform-admin, platform-auditor |
| 850 | `platform_subject_mapping:write` | platform | platform-admin |
| 860 | `platform_subject_mapping:delete` | platform | platform-admin |
| 870 | `organization_service_account:read` | organization | admin, auditor |
| 880 | `organization_service_account:write` | organization | admin |
| 890 | `organization_issuer:read` | organization | admin, auditor |
| 900 | `organization_issuer:write` | organization | admin |
| 910 | `organization_issuer:delete` | organization | admin |
| 920 | `organization_subject_mapping:read` | organization | admin, auditor |
| 930 | `organization_subject_mapping:write` | organization | admin |
| 940 | `organization_subject_mapping:delete` | organization | admin |
| 950 | `organization_user:read` | organization | admin, auditor |
| 960 | `organization_user:write` | organization | admin |
| 970 | `organization_support:read` | organization | admin, auditor |
| 980 | `organization_support:open` | organization | admin |
| module | `organization_credential:read`, `organization_credential:revoke` | organization | admin, auditor (read); admin |

The two module permissions are declared by `llm-gateway` with the next two free ranks of its block.
**Removed:** `token_issuer:write`, `token_issuer:delete` (M-12). **Changed meaning:** `token_issuer:read`
reads the issuers of the tenant's organization; `subject_mapping:*` map their identities; `platform_key:*`
and `organization_key:*` are keys of service accounts; `platform_issuer:*` is the issuer of the platform's
programs; `user:*` is platform administrators. The organization roles stay derived (every permission of
the scope; every `:read`). `CanGrant` applies unchanged: whoever creates or changes an account or a user
holds every permission of the roles given.

### 5.3 Programs: service accounts and keys

| Level | Table | Roles | Key |
|---|---|---|---|
| Platform | `platform_service_account` (name unique, `roles text[]`, `state`) | any built-in platform role | `platform_key` through `platform_key_account` (D-3) |
| Organization | `organization_service_account` (name unique in the organization) | the three organization roles | `organization_key.service_account_id` (D-4) |
| Tenant | `service_account` (unchanged) | unchanged | virtual keys (unchanged) |

- **Authentication by key.** The key row is read as today, then its account: a disabled account refuses
  (`service_account_disabled`, the reason tenant accounts use). The principal is `KindPlatform` or
  `KindServiceAccount` with `OrganizationID`; `ID` and `ServiceAccountID` are the account's identifier,
  `Name` its name, `KeyID` the key's, `Roles` the account's. A platform key that has no account yet (issued
  by a v0.4 instance and not yet adopted) keeps the role of its row.
- **`platform_key.role`** is what a v0.4 instance reads: a trigger keeps it equal to `platform-admin` when
  the account holds it and to the account's first role otherwise, so a key of an auditor account is an
  auditor's on v0.4 too.
- **The bootstrap key** keeps `bootstrap = true` and its warning; its account is adopted like any other.
- **Audit actor.** `actor_id` is the account's identifier and the key ID stays in its own field; rows
  written by 13.1 carry the key ID as actor (documented difference).
- No account is deleted: it is disabled, as tenant accounts are. A key of a disabled account is refused; its
  token too.

### 5.4 Issuers and mappings

`organization_issuer` has the columns of a tenant issuer of v0.4, binding included (ADR 0087), and is
organization-scoped. `platform_issuer` stays, for platform programs. The pair (issuer, audience) stays
unique in the installation through `issuer_directory`, which gains the scope `organization`.

`identity_mapping` holds every mapping of an organization issuer:

| Column | |
|---|---|
| `organization_id`, `issuer_id`, `subject` | `UNIQUE (issuer_id, subject)`: one identity, one account |
| `tenant_id`, `service_account_id` | set together: an account of a tenant of the organization (checked by trigger) |
| `organization_service_account_id` | set alone: an account of the organization |
| `legacy` | the row mirrors a mapping of v0.4 |

Who reads and writes it:

- **A tenant**, in its own session: the rows of its accounts (`subject_mapping:*`). The duplicate of an
  identity mapped anywhere in the organization is refused by the constraint (`409 identity_already_mapped`,
  which says no more than that).
- **The organization**: the rows of its own accounts only (`organization_subject_mapping:*`). It reads no
  mapping of a tenant.
- **The gateway**: the mapping of the token it serves, in the tenant's session.
- Deleting an issuer deletes its mappings, the tenants' included (the count is in the organization's log).

Functions (all `SECURITY DEFINER` ones follow L-22):

| Function | Caller | Returns |
|---|---|---|
| `issuer_resolve(issuer, audiences)` | gateway, admin, no scope | scope (`organization`, `platform`), organization, issuer id, `legacy` |
| `organization_issuer_registration(issuer_id)` | gateway, admin, no scope | what validates a token: public metadata of the registration |
| `identity_lookup(issuer_id, subject)` | gateway, admin, no scope | organization, tenant (null for an account of the organization), mapping id |
| `tenant_organization_issuers()` | tenant session, admin | metadata of the issuers of the tenant's organization |
| `record_organization_token_failure(issuer_id, reason, subject, listener, request_id)` | gateway, admin | boolean; a row in the organization's log |
| `issuer_lookup` (replaced, same signature) | v0.4 instances | never a row of scope `organization` |

`platform_subject_mapping` (issuer, subject unique, platform service account) is a global table under the
platform policies.

### 5.5 Token authentication

```
peek iss, aud → issuer_resolve → registration → validate (signature, claims, lifetime: unchanged)
organization issuer → identity_lookup(issuer, subject)
    no row                → subject_not_mapped   (organization's log)
    tenant account        → tenant session: mapping, service account, roles     → tenant principal
    organization account  → inference listener: account_not_for_inference (401)
                            administration listener: organization principal
platform issuer
    administration listener → platform_subject_mapping → platform principal
    inference listener      → legacy (lists tenants): the v0.4 path, tenant claim included
                              otherwise: account_not_for_inference (401)
→ binding of the token to the certificate of the connection, last (unchanged)
```

- No tenant claim is read on an organization issuer; `required_claims` stay.
- A tenant principal from a token is what it is today: tokens of tenant accounts on the administration
  listener stay behind `tokens.admin_listener`, and so do tokens of platform and organization accounts.
- A token and a key of one account give principals equal in `Kind`, `ServiceAccountID`, roles and scope;
  they differ in `KeyID`, `IssuerID`, `Subject` and `CertificateBound` only (T-1489).
- Caches: the registration cache is keyed as today; the principal cache by issuer and subject. Both drop on
  the notification `issuers`, which the new tables send.
- Failures are recorded where the identity belongs: the tenant's log when the mapping names a tenant, the
  organization's otherwise, the platform's for a platform issuer on the administration listener.

### 5.6 People

A user of an organization is a row of `app_user` (`tenant_id` null) that `organization_user` places in one
organization, with its organization roles. Its local account is in `organization_local_account`, where
`(organization_id, username)` is unique. Memberships, sessions, password rules, throttling and the audit
actor are the existing ones (D-12).

- **The organization writes users through functions** (`organization_user_create`, `_update`, `_release`)
  and reads them through `organization_users` (metadata, never a password hash) and
  `organization_user_tenants`: no policy of `app_user` names the organization scope (L-26).
- **Sign-in.** `signIn` takes an optional `organization` (its name). With it, the account is looked up in
  that organization; an unknown organization answers exactly as an unknown user, and the throttle key
  includes the organization. Without it, the installation's accounts are checked as today: platform
  administrators and tenant-managed users (D-13). `getAuthMethods?organization=` answers `local` for any
  name.
- **Session principal.** A user of an organization is `KindUser` with `OrganizationID` and its
  organization roles; its active tenant is validated against its memberships, which the database keeps
  inside the organization (`membership_guard`).
- **Memberships** of an organization user are set by the organization (`organization_user:write`), in the
  tenant's session after `BindOrganizationTenant`, with the roles of that tenant (no escalation: the
  organization administrator acts in the tenant as its owner does; see D-12). A tenant administrator reads
  them among the members and may remove one; it adds only users the tenant manages.
- **Platform users.** `createMember` and the group rules `tenant:<name>:<role>` no longer add a
  platform-managed **local** user to a tenant (`422`). Federated platform users keep their memberships
  through the platform provider, with a warning at start (O-4).

### 5.7 The administration listener and bound tokens

`listeners.admin.tls.request_client_certificate` (boolean, default `false`) becomes a configuration key: it
needs TLS on the listener and `tokens.admin_listener`. The certificate is requested, never required, and is
not a credential: it proves possession for a bound token (ADR 0087), verified against the authorities of the
token's issuer, as on the inference listener. Without the key a bound token is refused on the
administration listener as today. The guide states the risk of a bearer token on a platform or organization
account, recommends `require_certificate_binding` for them and names Keycloak as the verified provider.

### 5.8 An organization in its tenants: support actions and credentials

- **Support actions** (ADR 0061 applied to the organization). `openOrganizationSupportAction` calls
  `organization_support_open`, which writes a `support_action` row naming the organization; the row carries
  permissions with the attribute `Support`, a reason and a lifetime as today. The organization principal
  then calls the tenant's routes with the header of the action; the route opens the organization's
  transaction and binds the tenant (`BindOrganizationTenant`); what it does is audited in the tenant with
  the action's identifier. The tenant reads and ends it with its existing permissions; the organization
  closes it (`closed_by = 'organization'`). The platform reads all actions of a tenant as today.
- **Credentials** (`llm-gateway`). List, read, disable and revoke with a reason, in the tenant's session
  after binding; the same bodies and audit rows as the platform's `tenant-credentials` routes, with the
  organization principal as actor. Secrets are never read.

### 5.9 Conversion, legacy and warnings

| v0.4 | Result | When |
|---|---|---|
| Platform key | A platform service account `key-<key id>` with the key's role | migration, every pass |
| Organization key of 13.1 | An organization service account with the key's identifier and roles | migration |
| Tenant issuer and its mappings | Issuer of the tenant's organization (same identifier; a name taken gets a suffix) and `identity_mapping` rows (same identifiers) | mirrored at once, the organization's own at completion |
| Platform issuer listing tenants of **one** organization, no identity in two tenants, no platform mapping | Issuer of that organization with its mappings; the platform issuer is deleted | completion and every pass after; `convertPlatformIssuer` |
| Platform issuer listing tenants of **several** organizations, or an identity mapped in several tenants | **Legacy**: served by the v0.4 path, tenant claim included; listed; refused in v1.0.0 | — |
| Platform issuer listing no tenant | Unchanged: the platform's own | — |
| Platform-managed **local** user with memberships | One organization user per organization (same username, same password hash, its memberships and roles there); the original loses its memberships and is disabled unless it holds a platform role | completion |
| Platform-managed **federated** user with memberships | Unchanged and counted (legacy) | — |
| Tenant-managed user | Unchanged | — |

With one organization per tenant after the upgrade, a platform issuer converts by itself only when it lists
one tenant. For the others the operator removes tenants from the list (`deletePlatformIssuerTenant`) or
registers one issuer per organization with its own audience; adding a tenant to a list is no longer possible
(D-10).

The operator sees what remains with `pandokos upgrade status` (counts), `pandokos platform-issuer legacy`
(`GET /v1/identity/legacy`: issuers with the reason, identities mapped in several tenants, the number of
federated members), the gauge M80 `pandokos_identity_legacy{kind}`, the counter M81
`pandokos_authn_legacy_tokens_total` and a warning in the log at start and when `identity_convert` leaves
something. `pandokos upgrade complete` prints the result of the conversion and the list.

### 5.10 Administration API

`{organization}`, `{service_account}`, `{issuer}`, `{user}` are an ID or a name (a username for a user);
`{mapping}` and `{action}` are IDs. Lists use the existing cursor parameters. Bodies and response schemas in
plan.md, part C3.

Platform:

| Operation | Route | Permission |
|---|---|---|
| `listPlatformServiceAccounts`, `getPlatformServiceAccount` | `GET /v1/platform-service-accounts[/{service_account}]` | `platform_service_account:read` |
| `createPlatformServiceAccount`, `updatePlatformServiceAccount` | `POST /v1/platform-service-accounts`, `PATCH …/{service_account}` | `platform_service_account:write` |
| `disablePlatformServiceAccount`, `enablePlatformServiceAccount` | `POST …/{service_account}/disable`, `/enable` | `platform_service_account:write` |
| `createPlatformKey` (changed) | `POST /v1/platform-keys`: optional `service_account`; without it an account `key-<key id>` with `platform-admin` is created, as v0.4 clients expect | `platform_key:write` |
| `listPlatformSubjectMappings`, `getPlatformSubjectMapping` | `GET /v1/platform-subject-mappings[/{mapping}]` | `platform_subject_mapping:read` |
| `createPlatformSubjectMapping` | `POST /v1/platform-subject-mappings` | `platform_subject_mapping:write` |
| `deletePlatformSubjectMapping` | `DELETE /v1/platform-subject-mappings/{mapping}` | `platform_subject_mapping:delete` |
| `createPlatformIssuer`, `updatePlatformIssuer` (changed) | `tenant_claim` optional and deprecated | `platform_issuer:write` |
| `convertPlatformIssuer` | `POST /v1/platform-issuers/{issuer}/convert` | `platform_issuer:write` |
| `listLegacyIdentities` | `GET /v1/identity/legacy` | `platform_issuer:read` |
| `createOrganization` (changed), `createOrganizationAdministrator` | `administrator` is a service account with a key (default) or a user; `POST /v1/organizations/{organization}/administrators` | `organization:write` |

Organization:

| Operation | Route (under `/v1/organizations/{organization}`) | Permission |
|---|---|---|
| `listOrganizationServiceAccounts`, `getOrganizationServiceAccount` | `GET /service-accounts[/{service_account}]` | `organization_service_account:read` |
| `createOrganizationServiceAccount`, `updateOrganizationServiceAccount`, `disableOrganizationServiceAccount`, `enableOrganizationServiceAccount` | `POST /service-accounts`, `PATCH`, `POST …/disable`, `/enable` | `organization_service_account:write` |
| `createOrganizationKey` (changed) | `POST /keys`: `service_account` required, `roles` removed | `organization_key:write` |
| `listOrganizationIssuers`, `getOrganizationIssuer` | `GET /token-issuers[/{issuer}]` | `organization_issuer:read` |
| `createOrganizationIssuer`, `updateOrganizationIssuer` | `POST /token-issuers`, `PATCH /token-issuers/{issuer}` | `organization_issuer:write` |
| `deleteOrganizationIssuer` | `DELETE /token-issuers/{issuer}` | `organization_issuer:delete` |
| `listOrganizationSubjectMappings`, `getOrganizationSubjectMapping` | `GET /subject-mappings[/{mapping}]` | `organization_subject_mapping:read` |
| `createOrganizationSubjectMapping` | `POST /subject-mappings` | `organization_subject_mapping:write` |
| `deleteOrganizationSubjectMapping` | `DELETE /subject-mappings/{mapping}` | `organization_subject_mapping:delete` |
| `listOrganizationUsers`, `getOrganizationUser`, `getOrganizationUserMembership` | `GET /users[/{user}]`, `GET /users/{user}/tenants/{tenant}` | `organization_user:read` |
| `createOrganizationUser`, `updateOrganizationUser`, `disableOrganizationUser`, `enableOrganizationUser`, `unlockOrganizationUser`, `resetOrganizationUserPassword`, `revokeOrganizationUserSessions` | `POST /users`, `PATCH /users/{user}`, `POST /users/{user}/disable`, `/enable`, `/unlock`, `/reset-password`, `/revoke-sessions` | `organization_user:write` |
| `putOrganizationUserMembership`, `deleteOrganizationUserMembership` | `PUT`, `DELETE /users/{user}/tenants/{tenant}` | `organization_user:write` |
| `listOrganizationSupportActions`, `getOrganizationSupportAction` | `GET /tenants/{tenant}/support-actions[/{action}]` | `organization_support:read` |
| `openOrganizationSupportAction`, `closeOrganizationSupportAction` | `POST /tenants/{tenant}/support-actions`, `POST …/{action}/close` | `organization_support:open` |
| `listOrganizationTenantCredentials`, `getOrganizationTenantCredential` | `GET /tenants/{tenant}/credentials[/{credential}]` | `organization_credential:read` |
| `disableOrganizationTenantCredential`, `revokeOrganizationTenantCredential` | `POST /tenants/{tenant}/credentials/{credential}/disable`, `/revoke` | `organization_credential:revoke` |

Tenant and sign-in:

| Operation | Change |
|---|---|
| `listTokenIssuers`, `getTokenIssuer` | read the issuers of the tenant's organization (metadata) |
| `listSubjectMappings`, `createSubjectMapping`, `getSubjectMapping`, `deleteSubjectMapping` | same paths; `issuer` names an issuer of the organization; mappings of a legacy platform issuer are listed with `legacy: true` and can be deleted, not created |
| `listTenantPlatformIssuers` | kept, deprecated: the legacy platform issuers that list the tenant |
| `signIn`, `getAuthMethods` | optional `organization` |
| `getMe` | `organization` (id, name) for organization principals and for members of its tenants; `service_account` for programs |

**Removed operations:** `createTokenIssuer`, `updateTokenIssuer`, `deleteTokenIssuer`,
`putPlatformIssuerTenant`, `createOrganizationAdministratorKey`. The release notes name them.

Rules:

- A mirrored issuer or mapping (before completion) is read with `legacy: true`; changing it answers
  `409 upgrade_pending`.
- Idempotency keys on every `create…` of an organization (rows with `organization_id`, as 13.1) and of the
  platform.
- New problem codes: `identity_already_mapped` (409), `issuer_legacy` (409: a change that the legacy model
  no longer allows), `issuer_not_convertible` (409, with `reason`: `several_organizations`,
  `identity_in_several_tenants`, `has_platform_mappings`, `tenant_without_organization`). A duplicate pair
  keeps the code a duplicate issuer has today. New authentication reason: `account_not_for_inference`.
- Every operation under `/v1/organizations/{organization}` gets its line in the generated cross-organization
  test (T-1453).

### 5.11 Audit, declarative documents, export, move, CLI

**Audit actions.** Platform log: `platform_service_account.create|update|disable|enable|adopt`,
`platform_subject_mapping.create|delete`, `platform_issuer.convert`, `identity.convert`,
`organization.administrator_create` (also in the organization's). Organization log:
`organization_service_account.create|update|disable|enable`, `organization_issuer.create|update|delete|convert`,
`organization_subject_mapping.create|delete`, `organization_user.create|update|disable|enable|unlock|password_reset|sessions_revoke|split|membership_set|membership_remove`,
`auth.sign_in`, `auth.failure`. Tenant log: what the tenant's routes write today, with the organization
principal as actor (`subject_mapping.*`, `support_action.*`, credential rows, member rows). Details name
identifiers, names, roles and counts; never a secret, a hash or a token.

**Declarative.** Organization document: sections `service_accounts`, `token_issuers`, `subject_mappings` (its
own). Tenant document: `token_issuers` is refused with a message that names the organization document;
`subject_mappings` name an issuer of the organization. Platform document: `service_accounts`,
`subject_mappings`; `platform_issuers` without a tenant list. Apply never creates a key.

**Tenant export** writes the tenant's mappings with the public registration of their issuers. **Tenant
move** (until 13.4) writes them in the v0.4 form (`trusted_issuer`, `subject_mapping` rows), so the archive
format does not change and the destination's conversion places them in the tenant's new organization.

**CLI** (two words, as today): `platform-service-account list|create|get|update|disable|enable`;
`platform-subject-mapping list|create|get|delete`; `platform-issuer convert|legacy` (`add-tenant` removed);
`organization administrator` (replaces `administrator-key`); `organization-service-account …`,
`organization-issuer list|create|get|update|delete`, `organization-subject-mapping list|create|get|delete`,
`organization-user list|create|get|update|disable|enable|unlock|reset-password|revoke-sessions|set-membership|remove-membership`,
`organization-support list|open|get|close`, `organization-credential list|get|disable|revoke`;
`token-issuer create|update|delete` removed; `--organization` on sign-in; `upgrade status|complete` print
the identity lines.

### 5.12 The sign-in provider of an organization (outline, not in this sprint)

One row per organization (`organization_signin_provider`: issuer, client ID, scopes, groups claim, rules
`organization:<role>` and `tenant:<name>:<role>`, enabled) and the client secret sealed under the
organization's key-encryption key by a new method of the keyring (so it exists only after completion);
`startOidcSignIn?organization=`; users with `sign_in = 'oidc'` and an identity unique in the organization.
It needs: a sealed value outside a tenant, a relying party per organization in `internal/kernel/oidc`, the
egress guard on issuer URLs that customers supply, and the rig. It is a sprint of its own size.

## 6. Isolation, permissions, security

- **No new way into a tenant.** An organization reaches tenant rows by `BindOrganizationTenant` only
  (support actions, credentials, memberships) or through the functions of §5.4, §5.6 and §5.8. No policy of
  a tenant-scoped or global table names the organization scope (L-26). `identity_mapping` and
  `organization_issuer` are organization-scoped tables; the tenant policy of `identity_mapping` is the
  tenant-isolation expression on `tenant_id`.
- **An organization account never becomes a tenant account**: its mapping has no tenant, the inference
  listener refuses it, and `Decide` gives an organization principal no tenant permission (13.1). In a tenant
  it acts only through a support action.
- **One identity, one account** is a unique constraint, so it holds against concurrent writers of different
  tenants; the refusal reveals that the identity is mapped somewhere in the organization and nothing else.
- **Not found, not forbidden** for another organization's account, issuer, mapping, user and tenant (T-1453,
  generated).
- **Owner policies.** 0022 adds policies for `pandokos_owner` on `platform_key`, `platform_issuer`,
  `app_user`, `platform_role_assignment`, `user_session`, `signin_throttle`, `support_action` and
  `platform_audit_event`: they serve its definer functions only; no runtime role gains anything (T-1474).
- **The gateway role** gains `SELECT` on `identity_mapping` under the tenant policy and `EXECUTE` on four
  functions; nothing on any other new table.
- **Sign-in** does not reveal whether an organization or a username exists; a password hash is copied by the
  split inside the database and never leaves it.
- **Secrets**: key secrets, passwords, generated passwords, password hashes and tokens never reach logs,
  errors, problem bodies, audit details, metrics or notifications (canary tests T-1512).
- **The rolling window**: revocations made through v0.5 are not followed by v0.4 instances for what v0.4
  cannot see; §5.1 refuses the cases that would matter and documents the rest (R-2).
- **Threat model**: ADR 0091 lists the changed boundaries; the review document gets a section (part E).

## 7. Test infrastructure and CI

- `test/isolation`: Spec entries for the eight new tables (organization-scoped: `organization_service_account`,
  `organization_issuer`, `identity_mapping`, `organization_user`, `organization_local_account`; global:
  `platform_service_account`, `platform_key_account`, `platform_subject_mapping`), the definer list, L-24
  amended.
- **Helpers move first** (plan part B0): `test/apitest`, `test/dbtest`, `test/e2e`, `test/topology` and the
  SDK suites get `NewOrganizationIssuer`, `NewSubjectMapping`, `NewPlatformServiceAccount`,
  `NewOrganizationUser`; every existing test that called `createTokenIssuer`, `putPlatformIssuerTenant` or
  built a platform issuer with a tenant claim goes through them. Tests of the v0.4 path seed the legacy
  tables through `test/dbtest` (`SeedLegacyIssuer`), since no API writes them any more.
- `test/upgrade`: the v0.4.1 world gains a tenant issuer with mappings, a platform issuer listing one
  tenant, one listing two, a second platform key and a platform-managed local user with memberships in two
  tenants; all created by the v0.4.1 binary. `PREVIOUS` unchanged.
- `test/idp`: scenarios rewritten (§9); the claim `pandokos_org` leaves the realm and the blueprint except
  in the one legacy scenario.
- CI-only suites adapted in the same sprint (plan part D): `test-compose`, `test-container`, `test-kind`,
  `test-drill`, `test-transit`, `test-sdk`. No release workflow is touched.

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | One migration, `0022_identity.sql`, rolling (`compatible-from 20`); the probe migration becomes 0023 |
| D-2 | L-24 treats what a migration after the declared version created as not existing for an older binary: 0022 changes `organization_key` in place. ADR 0082 is amended (O-3) |
| D-3 | A platform key belongs to a platform service account through the link table `platform_key_account`; each existing key gets an account of its own; `platform_key.role` follows the account for v0.4 |
| D-4 | `organization_key` gains `service_account_id` and loses `roles`; the account of a 13.1 key takes the key's identifier and roles |
| D-5 | The principal of a platform or organization program carries the account (`ServiceAccountID`, roles); a key and a token of one account differ only in how they were presented |
| D-6 | `organization_issuer`, and one table `identity_mapping` for every mapping of an organization issuer, with `UNIQUE (issuer_id, subject)`; the organization writes and reads the mappings of its own accounts only |
| D-7 | Token authentication resolves the registration, then the identity; no tenant claim; a platform or organization account on the inference listener is refused with 401 `account_not_for_inference` |
| D-8 | Tenant issuers are mirrored (same identifiers) until completion and are read-only meanwhile; at completion the v0.4 rows are deleted |
| D-9 | A platform issuer that lists tenants is legacy: converted at or after completion when its tenants are one organization's, else served by the v0.4 path with its tenant claim, listed and warned about |
| D-10 | No tenant is added to a platform issuer's list (`putPlatformIssuerTenant` removed); `tenant_claim` is optional and deprecated |
| D-11 | Tenants lose `createTokenIssuer`, `updateTokenIssuer`, `deleteTokenIssuer` and the two permissions, at once; the subject-mapping operations keep their IDs and paths |
| D-12 | A user of an organization is an `app_user` row placed by `organization_user`, with its local account in `organization_local_account`; the organization writes it through functions. Setting a membership is covered by `organization_user:write` alone (O-6) |
| D-13 | Sign-in names the organization for organization users; platform administrators and tenant-managed users sign in without it, in the installation's namespace as today |
| D-14 | Platform-managed local users are split at completion, not before; federated ones keep their memberships through the platform provider, deprecated |
| D-15 | The sign-in provider of an organization is not in this sprint (O-2) |
| D-16 | An organization's support action is a `support_action` row naming the organization, opened by a function, used with the existing header through `BindOrganizationTenant` |
| D-17 | Credential oversight by an organization is the `llm-gateway` module's: its routes, its two permissions, a kernel helper to bind the tenant |
| D-18 | `listeners.admin.tls.request_client_certificate` becomes a key; a bound token is accepted on the administration listener with proof |
| D-19 | The first administrator of an organization is a service account with a key (default) or a user; `createOrganizationAdministrator` replaces `createOrganizationAdministratorKey` |
| D-20 | Before completion v0.5 refuses to change mirrored rows and to disable a platform service account |
| D-21 | Tenant move carries mappings in the v0.4 form; the destination converts |
| D-22 | The list of what stays legacy is one function (`identity_legacy`), read by the CLI, one route and one gauge |
| D-23 | Accounts are disabled, never deleted; an erased organization loses its mappings, issuers, keys, accounts and local accounts, and the `app_user` rows of its users stay, disabled and emptied, as audit actors |

## 9. Tests

IDs continue from T-1469. `db` needs PostgreSQL, `api` the admin listener of the harness, `gw` the inference
listener, `up` the upgrade suite, `idp` the provider rig.

**Schema, isolation, conversion**

| ID | Kind | Test |
|---|---|---|
| T-1470 | unit | L-24 amended: a change to a table created after the declared version passes; the same change to a table of the declared version fails; 0022 passes |
| T-1471 | db | 0022 on a schema-21 database seeded as v0.4 (tenant issuer with mappings, three platform issuers, platform key, organization key of 13.1, users): accounts adopted, issuer and mappings mirrored with the same identifiers, `issuer_directory` unchanged, nothing else converted |
| T-1472 | db | matrix per new table: role × scope (none, tenant, platform, organization A, organization B) × SELECT/INSERT/UPDATE/DELETE against §5.3 to §5.6 |
| T-1473 | db | every definer function of 0022 is in the harness list, follows L-22, refuses the wrong scope and returns exactly its columns (`organization_users` never a hash; `tenant_organization_issuers` and `organization_issuer_registration` metadata only) |
| T-1474 | db | the owner policies of 0022 give no runtime role a row: before and after, each runtime role reads and writes the same rows of the eight tables |
| T-1475 | db | the gateway role: `SELECT` on `identity_mapping` of the session's tenant only; `EXECUTE` on the four functions; nothing else new |
| T-1476 | db | `identity_mapping`: one identity twice in one tenant, in two tenants, in a tenant and the organization → unique violation each; a tenant of another organization refused; immutable but for the description; the organization scope sees and writes rows without tenant only |
| T-1477 | db | the pair (issuer, audience): organization against organization, platform, tenant issuer of v0.4, in both orders; a mirrored issuer does not take a second directory row |
| T-1478 | db | `issuer_lookup` (v0.4) never returns scope `organization`; `issuer_resolve` returns the organization issuer for a mirrored pair, `legacy` for a platform issuer that lists tenants |
| T-1479 | db | `platform_keys_adopt`: idempotent, concurrent calls, a key inserted as v0.4 does is adopted on the next call; `platform_key.role` follows the account's roles |
| T-1480 | db | mirror: a mapping and an issuer removed or changed in the v0.4 tables are removed or changed on the next call; a mirrored row is refused changes by the organization and the tenant policies |
| T-1481 | db | completion: v0.4 issuer rows deleted, rows no longer legacy, directory rows of scope `organization`, a second call changes nothing; a tenant issuer inserted afterwards (a moved tenant) is converted and deleted in one call |
| T-1482 | db | platform issuers at completion: one tenant → converted with its mappings; two organizations → kept, reason; one identity in two tenants of one organization → kept, reason; platform mappings → kept; `platform_issuer_convert` before completion → `upgrade_pending` |
| T-1483 | db | user split: one user per organization with the same username and hash, memberships and roles copied, original without memberships, disabled unless it holds a platform role, federated and tenant-managed users untouched; idempotent |
| T-1484 | db | `identity_legacy` rows and counts for the world of T-1482 and T-1483 |
| T-1485 | db | `membership_guard`: an organization user into a tenant of another organization is refused; into its own accepted |
| T-1486 | db | erasure: a tenant's erasure removes its `identity_mapping` rows and leaves no residue; `organization_erase` removes mappings, issuers, keys, accounts and local accounts and disables the users |
| T-1487 | db | `organization_support_open`: own tenant only, row names the organization, read and closed in the tenant's session; `record_organization_token_failure` writes one row in the right log |

**Authentication and authorization**

| ID | Kind | Test |
|---|---|---|
| T-1488 | unit | registry: the seventeen permissions with scope and rank, ranks unique, `token_issuer:write` and `:delete` absent; golden table of roles; every operation declares a permission and every permission is used |
| T-1489 | api | **a key and a token of one account are equal**: for a platform account and an organization account, the principals differ only in the presentation fields and every operation answers the same |
| T-1490 | gw | **exit**: a token of an organization issuer with no tenant claim authenticates a tenant's service account and calls a model; the same token after the mapping is deleted is refused |
| T-1491 | gw | **exit**: an organization service account is refused on the inference listener by key (401) and by token (`account_not_for_inference`), and a platform account too; the failure is in the organization's or the platform's log |
| T-1492 | api | **exit**: an identity mapped in tenant A is refused in tenant B of the same organization and on an organization account (`409 identity_already_mapped`), and accepted in another organization under that organization's issuer |
| T-1493 | db | authentication by key: disabled account, revoked, expired, wrong secret, key without account (v0.4) → the row's role; platform auditor account holds the auditor's permissions only |
| T-1494 | db | token on the administration listener: organization account → organization principal; platform issuer → platform principal; unmapped; disabled account; `tokens.admin_listener` off → not accepted |
| T-1495 | db | legacy platform issuer: served as v0.4 with the tenant claim, counted by M81; after conversion the same token authenticates without the claim being read |
| T-1496 | db | caches: a mapping created, deleted, an account disabled and an issuer disabled take effect on a second instance within the notification |
| T-1497 | unit | `Decide` and `CanGrant` for accounts: an organization auditor creates no account with `organization-admin`; a platform auditor none with `platform-admin`; a user of an organization with no role holds no organization permission |
| T-1498 | api, db | bound tokens on the administration listener: with the key and the certificate accepted; without certificate refused; issuer requiring binding refuses a bearer token; without the key refused as today; configuration validation |
| T-1499 | fuzz | the token path with organization and platform registrations (existing fuzz targets extended) |

**Administration API**

| ID | Kind | Test |
|---|---|---|
| T-1500 | api | platform service accounts: create, list, get, update roles, disable, enable; no escalation; both audit rows; disable before completion `upgrade_pending` |
| T-1501 | api | platform keys: with `service_account`; without it (v0.4 body) an administrator account is created; the key of a disabled account is refused |
| T-1502 | api | platform subject mappings: create, list, get, delete; duplicate identity 409; a mapping on a legacy issuer 409 `issuer_legacy` |
| T-1503 | api | platform issuers: created without `tenant_claim`; `putPlatformIssuerTenant` gone; `convertPlatformIssuer` each reason; `listLegacyIdentities` |
| T-1504 | api | `createOrganization` with a service account (key once) and with a user (password once, must change); `createOrganizationAdministrator` for an adopted organization; both logs |
| T-1505 | api | organization service accounts and keys: accounts as T-1500; a key needs an account; the list names it; revoke |
| T-1506 | api | organization issuers: create, list, get, update, disable, delete with the count of mappings; duplicate pair 409; binding fields validated as ADR 0087 |
| T-1507 | api | organization subject mappings onto its own accounts; a tenant's account cannot be named; the list holds no tenant mapping |
| T-1508 | api | tenant: reads the organization's issuers; the three removed operations are gone and no tenant role holds their permissions; creates, lists and deletes mappings naming an organization issuer; another organization's issuer is unknown |
| T-1509 | api | mirrored rows before completion are read with `legacy: true` and refuse changes with `upgrade_pending`; after completion they change |
| T-1510 | api | organization support actions: open, list, get, close; the organization principal acts in the tenant with the header and only with the carried permissions; rows in the tenant's log; the tenant ends it; the platform reads it |
| T-1511 | api | organization credential oversight: list, get, disable, revoke with a reason; no secret in any answer; audit rows in the tenant |
| T-1512 | db, api | canaries: a key's secret, a password, a generated password, a password hash and a token appear in no log line, error, problem body, audit detail, metric, notification or export |
| T-1513 | api | **cross-organization, generated** (T-1453 extended): every new operation under `/v1/organizations/{organization}` with B's credentials on A's identifiers answers 404 equal to unknown; the test fails for an operation it does not cover |
| T-1514 | api | idempotency of the new create operations |

**People**

| ID | Kind | Test |
|---|---|---|
| T-1515 | api | organization users: create (generated password once), list, get, update, disable (sessions end), enable, unlock, reset password, revoke sessions; no escalation of organization roles |
| T-1516 | api | sign-in: with the organization; the same username in two organizations and at the platform are three accounts; unknown organization equals unknown user (body, status, timing class); throttling per organization; must-change flow |
| T-1517 | api | the session of an organization user: organization permissions by role; memberships set by the organization give tenant roles in its tenants only; active tenant validated; another organization's tenant 404 |
| T-1518 | api | members seen by the tenant: an organization user appears, can be removed, cannot be added by the tenant; a platform-managed local user can no longer be added (422) |
| T-1519 | api | after the split: the person signs in with the organization and the old password and holds the old tenant roles; the platform account without a platform role is disabled |
| T-1520 | db | federated platform users keep memberships through the group rules; the warning is logged once at start and M80 counts them |

**Declarative, CLI, worker, upgrade, rig**

| ID | Kind | Test |
|---|---|---|
| T-1521 | unit, db | documents: the organization sections, the tenant's `subject_mappings` on organization issuers, the platform sections; a tenant document with `token_issuers` and a platform issuer with tenants are refused with the pointer; v0.4 fixtures listed as documented differences |
| T-1522 | unit | CLI: every command of §5.11, the removed ones absent, `upgrade status` and `complete` identity lines |
| T-1523 | db | job `organizations`: adopts keys, mirrors, converts after completion, logs the warning; two workers at once |
| T-1524 | db | tenant export and tenant move with mappings: the archive holds the v0.4 form; after import and a pass the tenant's tokens authenticate at the destination; the source's organization keeps its issuer |
| T-1525 | up | the v0.4 binary on schema 22: tokens of its tenant issuer and of both platform issuers authenticate, it creates and deletes an issuer and a mapping, issues a platform key, a user signs in; v0.5 follows each change within a pass |
| T-1526 | up | mixed fleet: the same token authenticates on both versions; an issuer made by v0.5 is refused by v0.4 and accepted by v0.5; a platform key of an auditor account made by v0.5 is an auditor on v0.4 |
| T-1527 | up | after `upgrade complete`: the conversion of the world (§7) is exact; the token of the tenant issuer and of the one-tenant platform issuer authenticate with no tenant claim; the two-tenant issuer still works by claim and is listed; the split user signs in; a v0.4 started afterwards answers 503 |
| T-1528 | unit | metrics M80 and M81; ownership map of the new packages and tables |
| T-1529 | idp | Keycloak: an organization issuer, a client-credentials token with no custom claim authenticates a tenant account; a second mapping of the client is refused; a bound token on the inference listener and on the administration listener for an organization account |
| T-1530 | idp | authentik and Hydra: an organization issuer and a tenant account, no scope mapping for a tenant claim |
| T-1531 | idp | Keycloak: the platform issuer and a platform service account on the administration listener; one legacy scenario with `pandokos_org` seeded as v0.4 |

### Changed tests of earlier sprints

- Every test that registered a tenant issuer or listed a tenant on a platform issuer through the API: the
  helpers of §7; assertions unchanged. Tests of the tenant claim keep their assertions on seeded legacy rows.
- Permission tables, OpenAPI snapshots, CLI and SDK suites of the removed operations and permissions:
  replaced by T-1488, T-1503, T-1508.
- 13.1: T-1441, T-1445, T-1455 (keys name an account; `administrators`), T-1446 (the actor is the account),
  T-1453 (extended by T-1513), T-1415 (what erasure removes), T-1437 (the registry counts).
- Sprint 4.x and 8.4 tests of support actions, sessions and binding: unchanged assertions; the
  administration-listener refusal of a bound token is now conditional on the key (T-1498).
- Isolation harness counts and the generated permission document.

### Requirement coverage

| Requirement | Tests |
|---|---|
| ORG-09 | T-1487, T-1510, T-1511 |
| ORG-10, IAM-02, IAM-04 | T-1489, T-1491, T-1493, T-1500, T-1505 |
| ORG-11, AZ-06 | T-1479, T-1493, T-1494, T-1500 to T-1503, T-1531 |
| ORG-12, IAM-07 | T-1477, T-1506, T-1508, T-1529, T-1530 |
| ORG-13, IAM-08 | T-1476, T-1490, T-1492, T-1495 |
| ORG-14, IAM-15, IAM-16 | T-1498, T-1529 |
| ORG-15, IAM-10 | T-1483, T-1485, T-1517 to T-1520 |
| ORG-16, IAM-09 | T-1515, T-1516 |
| ORG-28 | T-1482, T-1484, T-1495, T-1503, T-1520, T-1527 |
| ORG-06 (new tables and routes) | T-1472 to T-1475, T-1513 |
| OPS-13 | T-1470, T-1471, T-1480, T-1481, T-1525 to T-1527 |

## 10. Definition of done for this sprint

1. Every test of §9 exists and passes; `make check`, `make test-upgrade`, `make test-idp`, `make test-sdk`,
   `make generate-check`, `make secrets` (`no leaks found`) pass; the CI-only suites pass in CI.
2. The three exit tests of the epic pass: T-1490, T-1491, T-1492.
3. The isolation suite covers every new table and function and fails for one it does not know.
4. The probes of plan part F were each made, seen to fail and removed.
5. ADR 0091 exists; ADR 0045, 0056, 0061, 0082 and 0087 are amended; requirements, glossary, architecture,
   operations (tokens, people, upgrade) and reference documents are updated; the release notes of v0.5 name
   the removed operations and permissions, the conversion, the completion step and the deprecations.
6. `docs/architecture/ownership.yaml` holds every new package and table.
7. No file under `.github/workflows/release*.yml` changed; `test/upgrade/PREVIOUS` unchanged; no v0.4
   fixture changed.
8. Section 13 "As built" is added to this file at closing.

## 11. Consequences for later sprints

**13.2b or later — the sign-in provider of an organization (ORG-17).** §5.12. `organization_user` already
fits a federated user (`app_user.sign_in = 'oidc'`); the identity needs a table unique per organization.
When it exists, the federated platform users with memberships can be converted and the group rule
`tenant:<name>:<role>` of the platform provider removed.

**13.3 — Governance.** `organization-billing` gets its permissions; the events `organization_issuer.*` and
`organization_user.*` are audit rows only until the organization's event stream exists. Usage totals read
nothing of this sprint.

**13.4 — Cells and move.** The pin of a cell to an organization lets the administration host imply the
organization at sign-in (§6.1 of the proposal). `organization-move` carries `organization_service_account`,
`organization_key`, `organization_issuer`, `identity_mapping`, `organization_user`,
`organization_local_account` and the `app_user` rows of its users verbatim, and replaces D-21. The
non-rolling migration drops `trusted_issuer`, the `subject_mapping` rows of tenant issuers and
`platform_key.role`, and can turn `platform_key_account` into a column. The list of what is removed in
v1.0.0 gains: `platform_issuer_tenant`, `platform_issuer.tenant_claim`, `subject_mapping`,
`listTenantPlatformIssuers`, the legacy path in `authn`, memberships of platform users.

**Epic 10.** The security assessment covers: the mirror window, the owner policies of 0022, sign-in
enumeration per organization, bearer tokens on platform and organization accounts. The removal of the
legacy path is part of the 1.0 release (ORG-28). A new organization-scoped table needs what 13.1 lists; a
new table with rows of a tenant and of an organization follows `identity_mapping`.

## 12. Risks and open points

### What was verified while designing

- The draft of `0022_identity.sql` (plan.md, part A) was applied on PostgreSQL 16 after migrations 0001 to
  0021, on an empty schema and on a database seeded as v0.4 leaves it (two tenants adopted by 0021, a tenant
  issuer with mappings, three platform issuers, a platform key, an organization key of 13.1, two
  platform-managed users). Exercised by role and scope: adoption of keys, the mirror and its follow-up of a
  removed mapping and a disabled issuer, completion, the conversion of the one-tenant platform issuer, the
  refusals of the two-tenant one, the split, the legacy list, the unique identity, the unique pair, the
  tenant and organization policies of `identity_mapping`, the functions for users and support actions,
  `membership_guard`, the role of a platform key following its account.
- Not exercised: the replaced erasure functions, `organization_user_release`, the Go code, the lints (L-22
  was checked by a script on the text; L-24, L-25 and L-26 by reading), a v0.4 binary on schema 22.
- `support_action`, `issuer_directory`: the checks 0022 widens are of the shape L-24 already allows.
- Read in the code, not run: the token path (`authn/tokens.go`), the key path, the listener configuration
  of sprint 8.4, the CLI words, the operation list of the OpenAPI document.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A token authenticates as the wrong account after conversion | identifiers are kept; `UNIQUE (issuer_id, subject)`; T-1471, T-1481, T-1527 compare account by account with the real v0.4 binary |
| R-2 | During the roll-out a revocation is not followed by the other version | v0.4 → v0.5 within a pass (T-1480); v0.5 → v0.4 refused where v0.4 cannot see (D-20); documented order: roll out, complete, then manage |
| R-3 | The conversion at completion fails half way | one function, one transaction, idempotent, per-issuer reasons instead of errors; `upgrade complete` prints the result; back up before completion (as 13.1) |
| R-4 | An organization reaches a tenant through a new route | one binding function; T-1513 generated; second review on the support and membership routes |
| R-5 | The owner policies of 0022 widen what a runtime role reads | they name `pandokos_owner` only; T-1474 |
| R-6 | Removed operations break operators' automation | release notes; the CLI answers a removed command with the new one; v0.4 body of `createPlatformKey` kept |
| R-7 | The legacy path becomes permanent | M80, M81, the list, the warning; removal is in epic 10's release (ORG-28) |
| R-8 | The sprint is too large for one review | O-1; parts sized for separate agents; the risky parts with a second review |
| R-9 | The split leaves a person with two usernames to remember (platform and organization) or locks one out | only the organization is new at sign-in; `upgrade complete` lists the split users per organization; the original stays when it holds a platform role |
| R-10 | Many existing tests use the removed operations | helpers first (part B0), before any removal |

### Open points (raised to the maintainer)

| # | Point | Recommendation |
|---|---|---|
| O-1 | One sprint or two. The full scope is about 48 new operations, 8 tables, three conversions and the rig: about twice 13.1 | **Split**: 13.2 = programs, issuers, conversion, support and credentials, the administration listener, the rig (parts A to C9, D, E, F); **13.2b = people** (parts P1, P2 and section 7 of the migration as `0023`, with T-1483, T-1485, T-1515 to T-1520). The plan runs as one PR too: the people parts are last and touch no file of the others |
| O-2 | The sign-in provider per organization (O-3 of the proposal: first to cut) | **Cut from 13.2**; a sprint of its own after people (§5.12), or after 1.0 if v0.5 must close. ORG-17 not claimed |
| O-3 | Amend L-24 and ADR 0082 so that a rolling migration may change what a migration after its declared version created | **Amend**. If refused: `organization_key` keeps `roles` (written, never read) and gets a link table as platform keys do |
| O-4 | One platform service account per existing key, or one for all | **One per key**: audit actors and revocation stay separate; the operator merges by issuing new keys |
| O-5 | A legacy platform issuer converts by itself at completion when it can (the organization then owns it), or only by command | **By itself**, as §6.4 of the proposal says; the command exists for the ones that become convertible later |
| O-6 | An organization administrator sets memberships and tenant roles of its users without holding those tenant roles (the escalation rule compares within one scope) | **Accept**: `organization-admin` creates tenants and their owners already; `organization_user:write` is the permission |
| O-7 | Tenant-managed users keep installation-wide usernames and sign in without naming an organization | **Keep** (O-7 of the proposal: unchanged); a username per organization for them would break v0.4 sign-in |
| O-8 | Before completion v0.5 refuses changes to mirrored issuers and mappings, instead of writing both models | **Refuse**: the window is the roll-out; writing both needs triggers on v0.4 tables, which ADR 0082 forbids |
| O-9 | `account_not_for_inference` answers 401 (as an organization key on the gateway does) or 403 | **401** |
| O-10 | Removed at once: the three tenant issuer operations, `putPlatformIssuerTenant`, two permissions | **Remove**, as 13.1 did with `createTenant`; M-12 leaves no meaning for them |

### Maintainer decisions on the open points (2026-12-14)

| # | Decision |
|---|---|
| O-1 | **One sprint, one pull request**, with the full designed scope (programs, issuers, conversion, support and credentials, administration listener, rig, and people P1/P2): the design already runs as one PR, and a second cycle would add a whole review and CI round for no gain in safety |
| O-2 | **Cut**: no sign-in provider per organization in 13.2; organization users are local accounts only; ORG-17 is not claimed and moves to sprint 13.4 (maintainer, 2026-12-14), so that it stays in v0.5 as O-3 of the proposal decided |
| O-3 | **Amend** L-24 and ADR 0082 |
| O-4 | **One platform service account per existing key** |
| O-5 | **Yes**: legacy platform issuers convert by themselves at completion when they can, with a command for later ones |
| O-6 | **Accepted** |
| O-7 | **Keep** installation-wide usernames for tenant-managed users |
| O-8 | **Refuse** changes to mirrored rows before completion |
| O-9 | **401** `account_not_for_inference` |
| O-10 | **Remove** the three tenant issuer operations, `putPlatformIssuerTenant` and the two permissions at once |

## 13. As built

Decisions taken while fixing the review of part A (migration 0022 is unreleased and was edited in place).

- **A limit rule names an identity through the gateway's own migration.** The kernel's functions name no table of
  the gateway (ADR 0088): `identity_convert`, `identity_legacy` and `platform_issuer_move` no longer read
  `limit_rule`, and the reason `has_limit_rules` is gone. The gateway's first migration,
  `internal/modules/llmgateway/migrations/sql/0023_limit_identity.sql` (compatible from 20), replaces the foreign
  key `limit_rule_subject_mapping_fkey` by constraint triggers of the same name on `limit_rule`, `subject_mapping`
  and `identity_mapping`, as a foreign key puts its own triggers on the table it references. A rule names a mapping
  of v0.4 or an identity of the tenant that is no longer a mirror; a mapping goes while a rule names it only when
  the identity that took its identifier is in place, and such an identity goes only while the mapping stays. A
  v0.4 instance keeps the behaviour of the key during the roll-out: a rule on a fresh mapping is accepted, and a
  mapping a rule names cannot be deleted. The conversion defers the check to the end of the step that deletes the
  rows of v0.4 and turns the mirrors into the organization's rows, so a rule keeps its identifier and names the
  identity after the completion. The error keeps the SQLSTATE, the constraint name and the message of the key, so
  the gateway's mapping of it is unchanged. The helper functions name only kernel tables and the trigger function
  only `limit_rule`: no function above 0020 names tables of two owners. The probe module's migration becomes 0024.
- **A module may read `identity_mapping`.** It joins `subject_mapping`, `tenant` and `virtual_key` in the list of
  kernel tables a module reads (`moduleMayRead` of `test/repo`); `docs/architecture/ownership.yaml` is unchanged
  (the table stays the kernel's). The amendment of ADR 0088 is written with the documentation of the sprint.
- **L-24 accepts the replacement of a foreign key by constraint triggers of its name**, and judges the names of a
  rolling migration against the migrations at or below its declared version only (a function created after it may
  be replaced or dropped; one released before it may not).
- **Mirrors are read-only and short-lived.** A mirrored issuer takes no new mapping of v0.5 before the completion
  (constraint `identity_mapping_issuer_mirrored`, for part C to map); no runtime role deletes a mirrored issuer or
  identity (restrictive policies on delete). Each pass of the conversion first removes the mirrors whose row of v0.4
  is gone or was recreated with another pair, and inserts without conflict: a v0.4 delete-and-recreate never stops
  it. A conflict that remains is reported, never raised.
- **New reasons of `identity_legacy`.** `tenant_closing` (a tenant being deleted: nothing of it is converted or
  split, and a platform issuer one of whose tenants is closing waits), `mirror_conflict` (an issuer or a mapping of
  v0.4 that could not be mirrored; after the completion the issuer of v0.4 stays), `username_taken` (kind `user`:
  the organization already has a local account with the username; the user is not split there) and `pending`.
- **The tenant's identities follow its accounts.** `identity_mapping` cascades with the service account; the
  redefinition of `tenant_erasure_access` in 0022 is dropped (the body of 0020 applies), and the mirrors of an
  erased tenant go at the next pass. The release of a moved tenant deletes the issuers that mirror its issuers.
- **Counts across tenants go through a definer.** `CountIdentityMappingsOfIssuer` calls
  `organization_issuer_mapping_count`, which returns a count only; the gateway reads a principal through
  `organization_issuer_registration`, which it already executes (no new grant).
- **For part C1:** the transitional principal still carries the key ID as `ID` and `ReasonRevoked` for a disabled
  account.

Decisions taken while implementing parts C to E, and while fixing their reviews.

- **Tokens.** A row that mirrors v0.4 authenticates only while its rows of v0.4 exist and the issuer of v0.4 is
  enabled: a revocation on a v0.4 instance takes effect at once, not at the next pass. The administration listener
  writes a platform audit row for a failed token by the gateway's rule (`authz.FailureAuditable`): no row for a
  token whose signature was not verified. `issuer_scope` is `organization` for an organization issuer in every
  row. The gateway's role writes the platform's log of token failures through a definer, as it did. M81 counts a
  token of the v0.4 path once its binding succeeded.
- **The document.** The tenant's `deleteSubjectMapping` and `deleteMember` keep answering `200` with a body, as
  in v0.4; the new deletes of the organization and of the platform answer `204`. `PlatformKey` keeps `role`,
  marked superseded. `ErrIdentityMapped` answers `409 identity_already_mapped`. The problem `not_implemented`,
  used by the stubs while the parts landed, is removed before the release.
- **Platform issuers and accounts (C4).** `tenant_claim` is optional: an issuer created without it stores `-` in
  the column of v0.4, which is `NOT NULL`, and a v0.4 instance never matches that claim. The function that
  converts a platform issuer writes its audit rows with the actor `host/upgrade`, as the passes of the conversion
  do; `convertPlatformIssuer` adds the platform row `platform_issuer.convert` with the caller and the request.
  `tenant_claim` refuses `-`, and a PATCH with `""` clears it, except on an issuer that still lists tenants
  (`409 issuer_legacy`). An unknown role answers `400 invalid_request`, as other validation errors do.
  `createPlatformSubjectMapping` is refused with `409 issuer_legacy` on an issuer that still lists tenants. The key
  of a platform account carries, as `role`, the value the trigger of 0022 keeps (`platform-admin` when the
  account holds it, else its first role).
- **Organization issuers (C5).** Deleting an organization issuer while a tenant holds limit rules on its
  identities answers `409 issuer_in_use` and deletes nothing: v0.4 deleted the rules of the tenant, an
  organization cannot reach into a tenant's rules. `updateOrganizationIssuer` confers no right beyond the issuer's
  own fields and is held by the organization's administrators only. The pass of a limit rule accepts an identity of
  `identity_mapping`. There was no warm-up of key sets to extend.
- **Conversion (C6).** M80 has five kinds: `platform_issuer`, `tenant_issuer`, `identity`, `user`,
  `federated_users`. Each tenant is converted in a subtransaction of its own: a failure is reported as
  `mirror_conflict` with the tenant in `failed_tenants`, and the other tenants go on; a mirrored registration can
  be one pass stale. An original user is disabled only in the pass that removes its last membership, with an audit
  row `identity.split_disable`. The warning is written at the first pass and when its counts change. A rename on
  a v0.4 instance is not followed by its mirror until the next pass; an issuer with platform mappings keeps the
  v0.4 path on the administration listener (no new such mapping is accepted).
- **The administration listener (C7).** The table of the configuration reference was written by hand. The
  end-to-end half of T-1498 was not found in the suites; the unit half passes.
- **Support actions of an organization (C8).** An organization's principal opens one only with the header
  `X-Pandokos-Support-Action`, never by default. Tenant work bound to such an action runs in the organization's
  transaction (`store.WithTenant` binds the tenant to the organization and re-reads the open action `FOR SHARE`):
  an action closed, expired or of another organization answers `403` or `404`. The idempotency claim is finished
  in a plain tenant session, so an action closed during the request does not lose the answer. The actor type is
  `organization`, `state_changed_by` stays `platform` (documented), the rows of the tenant name the organization,
  and the platform's statements filter `organization_id IS NULL`. The tenant's statements of `identity_mapping`
  by ID also filter the tenant.
- **CLI (C9).** A removed command prints what replaces it and exits 2. `--tenant-claim` of `platform-issuer
  create` is optional, as in the API. `upgrade complete` prints the users split per organization.
- **People (P1, P2).** Users of an organization are not in the platform's user operations. A failed sign-in of an
  unknown user or organization is written to the platform's log, in one statement, with no timing difference. A
  user of another organization is `404` to a tenant; a tenant cannot change the roles of an organization user's
  membership (`409`), and may remove it. `managed_by` gains `organization`. The organization name is lower-cased
  at sign-in. An organization's service account reads `/v1/me`, and `getMe` lists only the tenants of its
  organization. Adding a platform user to a tenant is refused with `400 invalid_request` after the completion only.
  Before the completion an organization user cannot be created (`409 upgrade_pending`, as for an administrator
  of kind `user`, at the creation of the organization or later): a v0.4 instance would read it as a platform-managed user.
  When an organization has no user administrator left, the platform recovers with `createOrganizationAdministrator`.
  `auth.oidc.group_mappings` with `tenant:` targets gives a configuration warning.
- **Self-administration.** The guard that stops an account changing its own rights compares permissions, not role
  names.
- **Suites (D).** `TestAuthentikPlatformIssuer` is gone with the tenant claim; T-607 is carried by the Authentik
  organization issuer test. The previous platform document that lists tenants under a platform issuer is refused
  (T-1521). The CI-only suites were adapted and checked by reading; they run in CI only.
- **Moved to sprint 13.4.** ORG-17 and the transit key of each organization.
- **Across the upgrade.** A support action opened with a platform key before the upgrade, or on a v0.4 instance,
  is not seen by v0.5 for that key, whose actor becomes its service account: it is opened again (documented). A
  request retried with the same `Idempotency-Key` across the upgrade is not replayed.
- **Reviews.** The parts' reviews are in the commits of their fixes. The whole-sprint review, round 1: no major
  finding; three minor (organization users before the completion, the actor of support actions across the upgrade,
  the caller of `convertPlatformIssuer`) and three nits (the `-` claim, the role of a platform key, the provider
  rig's coverage of the v0.4 path, which the fake issuer of `internal/kernel/authn` keeps), decided above.
  Round 2: two nits (the new `upgrade_pending` answers in the document's descriptions; clearing the claim of an
  issuer that lists tenants, now `409 issuer_legacy`), fixed. Round 3: one nit (the same exception in the
  description of `tenant_claim`), fixed. Round 4: no findings.
- **Part F.** The ten probes were made and each failed at least one named test. Two named tests stayed green
  because another layer answers first: T-1507 under the loosened policy of `identity_mapping` (the organization's
  statements join its accounts; T-1472 catches it) and T-1517 without the membership rule (the API answers `404`
  first; T-1485 catches it). Both are kept as they are.
