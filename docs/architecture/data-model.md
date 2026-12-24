# Data model and isolation

- Status: high-level design, 2026-11-11
- Decisions: [ADR 0004](../adr/0004-postgresql-and-rls.md), [ADR 0013](../adr/0013-ledger-and-audit.md)

Table and column names here are indicative. The exact schema is written with the sprint that
introduces each table; the rules on this page are binding.

Each table has one owner, the kernel or the module `llm-gateway`, written in [`ownership.yaml`](ownership.yaml) and
checked against the migrations and the schema ([ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)).
A new table is added there in the same change as its migration.

Migrations 0001 to 0020 are the shared history, in the kernel's directory. Each owner has its own directory from
0021 (the kernel's, and `internal/modules/llmgateway/migrations/sql` for the gateway), but there is one ledger,
`schema_migration`, and one sequence of versions: the number in a file name is the schema version, whichever
directory holds the file. The shared history keeps what it always held, as two closed lists that no later migration
may extend: the gateway's columns on kernel tables (`tenant.time_zone*`, `tenant.active_currency*`,
`virtual_key.credential_id`, `virtual_key.models`) and eight functions that name tables of both owners (ADR 0088,
decision 13).

## Entities

```mermaid
erDiagram
    TENANT ||--o{ SERVICE_ACCOUNT : owns
    TENANT ||--o{ MEMBERSHIP : has
    USER ||--o{ MEMBERSHIP : holds
    MEMBERSHIP ||--|{ MEMBERSHIP_ROLE : roles
    USER ||--o| LOCAL_ACCOUNT : signs_in_with
    USER ||--o| USER_IDENTITY : signs_in_with
    USER ||--o{ USER_SESSION : opens
    USER ||--o{ PLATFORM_ROLE_ASSIGNMENT : holds
    SERVICE_ACCOUNT ||--o{ VIRTUAL_KEY : has
    TENANT ||--o{ TENANT_ROLE : defines
    TENANT_ROLE ||--o{ ROLE_ASSIGNMENT : named_by
    TENANT_ROLE ||--o{ MEMBERSHIP_ROLE : named_by
    TENANT ||--o{ SUPPORT_ACTION : receives
    SUPPORT_ACTION ||--o{ AUDIT_EVENT : named_by
    ORGANIZATION ||--|{ ORGANIZATION_TENANT : links
    TENANT ||--o| ORGANIZATION_TENANT : belongs_to
    ORGANIZATION ||--o{ ORGANIZATION_KEY : has
    ORGANIZATION ||--o{ ORGANIZATION_KEK : wraps_with
    ORGANIZATION ||--o{ ORGANIZATION_AUDIT_EVENT : records
    TENANT ||--|| TENANT_DATA_KEY : has
    TENANT ||--o{ PROVIDER_CREDENTIAL : owns
    PROVIDER ||--o{ ENDPOINT : exposes
    PROVIDER ||--o{ MODEL : offers
    MODEL ||--o{ PRICE_VERSION : priced
    TENANT ||--o{ TENANT_PRICE_VERSION : prices
    MODEL ||--o{ TENANT_PRICE_VERSION : priced_by_tenant
    TENANT_PRICE_VERSION ||--|{ TENANT_PRICE_RATE : has
    TENANT ||--o{ MODEL_TENANT_GRANT : granted
    TENANT ||--o| TENANT_MODEL_RESTRICTION : restricts
    TENANT ||--o{ LIMIT_RULE : constrained
    TENANT ||--o{ USAGE_RECORD : produces
    TENANT ||--o{ AUDIT_EVENT : records
    TENANT ||--o{ TRUSTED_ISSUER : registers
    TRUSTED_ISSUER ||--o{ SUBJECT_MAPPING : maps
    SERVICE_ACCOUNT ||--o{ SUBJECT_MAPPING : acts_as
```

| Group | Tables | Scope |
|---|---|---|
| Platform | `tenant`, `platform_key`, `virtual_key_directory` (no grant to any runtime role), `platform_role_assignment`, `provider`, `provider_endpoint`, `model`, `model_tenant_grant`, `price_version`, `price_rate`, `price_import`, `platform_issuer`, `platform_issuer_tenant` (a tenant's session sees its own rows), `platform_limit_rule` (a tenant's session sees the defaults and its own rows), `issuer_directory` (no grant to any runtime role), `kek_version` | global |
| Organizations | `organization` (global, explicit policies; never deleted), `organization_tenant` (the link, one row per tenant, immutable), `organization_key`, `organization_audit_event`, `organization_audit_chain`, `idempotency_key.organization_id` | organization (see below) |
| Identity by level | `platform_service_account` (name unique, roles), `platform_key_account` (the link of a key to its account), `platform_subject_mapping` (issuer, subject unique) | global |
| | `organization_service_account`, `organization_issuer`, `identity_mapping` (rows of a tenant's account and of an organization account), `organization_user`, `organization_local_account` | organization (see below) |
| Organization keys | `organization_kek` (no organization policy: read and written in platform scope by the administration and worker roles; a tenant's session reads its own organization's row through `tenant_organization_kek`), `upgrade_completed` (read-only to runtime roles) | global |
| Cells and keys (migration `0026`) | `organization_transit_key` (the name of an organization's key in the key service and when it was destroyed: one row per organization that was given one, never deleted, platform scope only; the key itself is never in the database) | global |
| Sign-in provider (migration `0027`) | `organization_signin_provider` (one row per organization: issuer, client, claims, group rules, the client secret sealed under the organization's key with its key version, enabled), `organization_user_identity` (the identity of a federated user, unique by organization, issuer and subject); `oidc_login` gains the nullable `organization_id` of a sign-in that started at an organization's provider | organization (see below) |
| Identity | `service_account`, `virtual_key`, `trusted_issuer` and `subject_mapping` (of v0.4; mirrored and, at completion, deleted), `identity_mapping` (the tenant's rows), `tenant_role` (custom roles), `role_assignment` (service accounts), `membership`, `membership_role` | tenant |
| Support | `support_action` (global, three policies, a grant to the admin role only) | platform scope and the tenant of the row |
| People | `app_user`, `local_account`, `user_identity`, `user_session`, `signin_throttle`, `oidc_login`, `idempotency_key` (global, with explicit policies and a grant to the admin role only), `membership_directory` (global, no grant to any runtime role) | global; the gateway and worker roles hold nothing on them |
| Vault | `tenant_data_key`, `provider_credential` | tenant |
| Connections (`credential-broker`, migration `0028`) | `connection` (no secret and no ciphertext), `connection_credential` (one per connection, never updated; the admin role cannot read `sealed`, the worker nothing), `connection_service_account` (the access list), `connection_call` (migration `0030`: one row per brokered call, without path, query or outcome; removed after the retention time; migration `0035` adds its index by time and, to `connection`, who stopped it from outside, why and when), `connection_grant` (migration `0032`: the sealed access token of a renewing connection, its failure and lease; migration `0034` adds the sealed refresh token and the application's version; the admin role cannot read the sealed columns), `connection_consent` and `connection_revocation` (migration `0034`: a started consent, its verifier sealed, and a revoked token still to be told to the service) | tenant |
| OAuth applications (`credential-broker`, migration `0034`; secrets in the kernel's `organization_secret`, migration `0033`) | `organization_oauth_application` (no secret; `version` voids consents), `organization_secret` (sealed under the organization's key, form `0x04`, the record in the associated data; the admin role cannot read `sealed`, the gateway role reads one record through a definer function) | organization |
| Policy | `tenant_model_restriction`, `limit_rule` | tenant |
| Tenant prices | `tenant_price_version`, `tenant_price_rate` | tenant; no policy shows them to the platform scope |
| Records | `usage_record`, `audit_event`, `platform_audit_event` | tenant, except the platform audit |
| Events | `outbox_event`, `outbox_stream`, `event_destination`, `outbox_dead_letter` | tenant |
| Events, global | `event_destination_directory` (identifiers only, no grant to a runtime role), `platform_outbox_stream`, `platform_outbox_event` (restricted: the admin role reads it in platform scope) | global |

## Organizations (sprint 13.1)

The topology is platform, organization, tenant ([ADR 0089](../adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md)).

- **The link, not a column.** A tenant's organization is a row of `organization_tenant` (primary key `tenant_id`),
  never updated or deleted by a runtime role; the table `tenant` is unchanged, so migration 0021 rolls (ADR 0082).
  "Every tenant has one" is held by functions and by adoption (`organization_adopt_tenants()`), not by a constraint, until a later
  non-rolling migration. The one place a link goes is the release of a moved tenant (the row of the tenant is deleted).
- **Three scopes.** A transaction has `app.scope` equal to `platform`, `organization` (with `app.organization_id`) or none
  (a tenant's session, with `app.tenant_id`). The scope is one setting, so a transaction is never platform and
  organization at once. An organization transaction may also set `app.tenant_id`, only after `organization_owns_tenant`
  answered true (`store.BindOrganizationTenant`).
- **Policies.** Every organization table has a policy that names `organization_id`; there is **no** organization policy on
  `tenant` or on any tenant table. An organization writes a tenant's row only through definer functions
  (`organization_tenant_create`, `_update`, `_set_state`, `_request_deletion`, `_cancel_deletion`) and reads tenants through
  `organization_tenants`, which returns metadata only. The platform scope inserts and reads nothing of the organization's
  audit log.
- **States.** `organization.state` is `active`, `suspended`, `deleting` or `deleted` (terminal: the row stays, the name
  is free again). Who suspended a tenant is derived: the organization's suspension is the one whose
  `organization_tenant.organization_suspended_at` equals `tenant.state_changed_at`.
- **Key hierarchy.** See the [security model](security-model.md#key-hierarchy): `organization_kek` holds, per organization
  and version, a key wrapped by the installation's key-encryption key; `tenant_data_key.wrapped_key` is in the v0.4 form
  or the organization form (`0x03`); `tenant_data_key.kek_version` still names an installation version.
- **Audit.** `organization_audit_event` and `organization_audit_chain` are the third chain, hash scope `organization:<id>`.

## Identity by level (sprint 13.2)

Programs and people at three levels ([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md);
migration `0022_identity.sql`, rolling, compatible from 20).

- **Service accounts.** `platform_service_account` and `organization_service_account` (name unique in its level) hold the
  roles of their level; a tenant's `service_account` is unchanged. A platform key reaches its account through
  `platform_key_account` (`platform_key` is a table of v0.4 and gains nothing); a trigger keeps `platform_key.role` equal
  to what a v0.4 instance reads. `organization_key` gains `service_account_id` and loses `roles`. Accounts are disabled,
  never deleted.
- **Issuers.** `organization_issuer` has the columns of a tenant issuer, binding included; `issuer_directory` gains the
  scope `organization`, so the pair (issuer, audience) stays unique in the installation. `legacy_source` and
  `legacy_tenant_id` mark a row that **mirrors** a tenant issuer of v0.4 until completion; the mirror keeps the identifier.
- **One identity, one account.** `identity_mapping` holds every mapping of an organization issuer, with
  `UNIQUE (issuer_id, subject)`: `tenant_id` and `service_account_id` together (an account of a tenant of the organization,
  checked by trigger) or `organization_service_account_id` alone. `legacy` marks a mirror. Its policies: a tenant's session
  sees the rows of its accounts (the tenant-isolation expression on `tenant_id`), an organization's session the rows with
  `tenant_id IS NULL` only (L-25, L-26), the gateway reads the one row of the token it serves. `platform_subject_mapping`
  holds the platform's own, a global table. A foreign key of the gateway's `limit_rule` to the mapping is replaced by
  constraint triggers of the same name on `subject_mapping` and `identity_mapping` ([ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), amended).
- **People.** An organization user is an `app_user` row (`tenant_id` null) placed by `organization_user`
  (`organization_id`, roles, `split_from` for a user that was split); its local account is
  `organization_local_account`, unique by `(organization_id, username)`. No policy of `app_user` names the organization
  scope (L-26): the organization reads and writes through definer functions (`organization_user_create`, `_update`,
  `_release`, `organization_users`, `organization_user_tenants`) that return metadata, never a hash.
  `membership_guard` keeps a membership of such a user inside the organization.
- **Definer functions** (L-22): `issuer_resolve`, `organization_issuer_registration`, `identity_lookup`,
  `tenant_organization_issuers`, `record_organization_token_failure` (the gateway and the administration role),
  `platform_keys_adopt`, `identity_convert`, `identity_legacy`, `platform_issuer_move`, `organization_support_open`
  and the user functions. `issuer_lookup` is replaced with the same signature and never returns a row of scope `organization`.
- **Owner policies.** 0022 adds policies for `pandokos_owner` on `platform_key`, `platform_issuer`, `app_user`,
  `platform_role_assignment`, `user_session`, `signin_throttle`, `support_action` and `platform_audit_event`: they serve its
  definer functions only, and no runtime role gains anything. The gateway role gains `SELECT` on `identity_mapping` under
  the tenant policy and `EXECUTE` on four functions.
- **The conversion** is `identity_convert()`, one idempotent function called by the migration, every worker pass, the
  administration process at start and `pandokos upgrade complete`; `identity_legacy()` lists what it leaves.
- **Erasure.** An erased organization loses its mappings, issuers, keys, accounts and local accounts; the `app_user` rows
  of its users stay, disabled and emptied, as audit actors. A tenant's identities cascade with its accounts.

## Governance (sprint 13.3)

Migrations 0023 (kernel) and 0025 (gateway); [ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md),
[ADR 0093](../adr/0093-usage-totals-by-level.md), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md), the
[database guide](../operations/database.md#25-migrations-0023-to-0025-governance).

| Table | Owner | Scope | Holds |
|---|---|---|---|
| `model_organization_grant` | llm-gateway | organization | the models the platform granted to an organization (`model_tenant_grant` is, from now on, the organization's grant to its tenant; a row there implies a row here) |
| `platform_organization_limit` | llm-gateway | organization | the platform's ceilings on an organization, or the default for every organization (level `platform`) |
| `organization_limit_rule` | llm-gateway | organization | the organization's ceilings on a tenant, or the default for its tenants (level `organization`) |
| `organization_limit_setting` | llm-gateway | organization | the time zone of the organization's counters |
| `governance_state` | llm-gateway | global | whether the conversion of the upgrade is final |
| `organization_outbox_event`, `organization_outbox_stream` | kernel | organization | the organization's event log (`seq` assigned after commit) and its sequencer |
| `organization_event_webhook` | kernel | organization | the one webhook: address, sealed secret (form `0x04`), cursor, back-off, lease, outcome |

`platform_limit_rule` and `model_tenant_grant` stay and are mirrored until the upgrade is complete. The counters of an organization are
not tables: they are in the counter store, owned by the organization's identifier, and loaded from the sum of its tenants' ledgers
(`organization_usage_for_limits`). Totals are read from `usage_rollup` by `organization_usage_report` and `platform_usage_report`.

## The catalogue (sprint 2.2)

The catalogue tables of the platform group (`provider`, `provider_endpoint`, `model`,
`model_tenant_grant`, `price_version`, `price_rate`, `price_import`) are **restricted global tables**:
row-level security is forced, every runtime role that needs a table reads all its rows in any session
(a tenant's session included), and only the admin role in platform scope writes them; the worker
inserts prices, price rates and imports, also in platform scope. A handler that forgot the scope could
not change the catalogue. Two tables are not plain catalogue tables:

- `model_tenant_grant` (the `model_grant` of the first design, moved from the policy group to the
  platform group) grants a model of availability `selected` to a tenant. It describes tenants, so a
  tenant's session sees only its own rows; in platform scope the admin role sees all.
- `tenant_model_restriction` is in the policy group with the canonical tenant policy: at most one row
  per tenant, listing the model references the tenant narrows itself to.

A virtual key gains `models` (a list of `provider/name` references, or NULL for no list), fixed when
the key is issued. A price version belongs to a model and never changes; its rates, one per category
and tier, are `numeric(24,12)` per million units. `price_import` is append-only and keeps the report
of each run. Details: [database guide](../operations/database.md), [catalogue guide](../operations/catalogue.md),
[ADR 0035](../adr/0035-catalogue-and-model-access.md) and [ADR 0036](../adr/0036-prices-costs-and-importer.md).

## Rules

1. **Every tenant-scoped table has a non-null `tenant_id`**, part of its primary key or of a
   unique index, and of every foreign key to another tenant-scoped table. A row cannot reference a
   row of another tenant even by mistake.
2. **Row-level security is enabled and forced** on every tenant-scoped table.
3. **The tenant comes from the session, not from the query.** Each transaction sets
   `app.tenant_id` with `set_config(..., true)`, which lasts until the transaction ends and so is
   safe behind a transaction-mode connection pooler. When the setting is absent the policy
   compares with `NULL` and no row is visible: the failure mode is an empty result, never a leak.
   This protects against a missing application filter, not against arbitrary SQL on a runtime
   connection: the application names the tenant, so SQL injected into a statement could name
   another. Product queries are therefore static SQL, never built from strings.
4. **Runtime roles own nothing and cannot bypass policies.** Only the migration role owns tables.
5. **Identifiers are random** (UUIDv7), so they cannot be enumerated or guessed across tenants.
6. **Money is decimal**, never floating point. Token counts are 64-bit integers.
7. **Global tables are listed, and those that describe tenants have explicit policies.** A
   transaction acts for a tenant, or in platform scope, or sees nothing, or, while a tenant is
   being created, both (`store.Provision`).

```sql
ALTER TABLE pandokos.service_account ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.service_account FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON pandokos.service_account
    USING      (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));
```

The policy reads the tenant through `pandokos.current_tenant_id()` and not through
`current_setting('app.tenant_id', true)::uuid`: after a transaction that set the value, a reused
connection reports the setting as the empty string, not as absent, and an empty string is not a
UUID. The function returns `NULL` for an empty setting and fails on a malformed one. The scalar
sub-select makes PostgreSQL evaluate the function once per statement. A second transaction-local
setting, `app.scope = 'platform'`, read through `pandokos.platform_scope()`, marks a platform
session; the policies of the `tenant` table are written in terms of it
([ADR 0027](../adr/0027-database-roles-and-session-context.md)).

## Database roles

The four names below are **privilege roles**: they cannot log in and have no password. The
database users that Pandokos connects as are members of exactly one of them, and the privileges
are granted to the role, so users and passwords can change without a migration. The
[database guide](../operations/database.md) shows how to create them.

| Role | Used by | Can | Cannot |
|---|---|---|---|
| `pandokos_owner` | `migrate` only | Own and alter the schema | Be used at run time |
| `pandokos_gateway` | gateway | Read identities, catalogue, policy and credentials of the session tenant (not platform keys); call the key lookup function, which crosses the policy for one fact only: the tenant of a key ID; insert usage rows (the triggers write their events); execute `record_auth_failure`, which writes one `auth.failure` audit row in the session tenant | Write identities, catalogue or credentials; hold any privilege on the audit tables (it can only call that function); update or delete usage |
| `pandokos_admin` | admin API | Read and write the session tenant's configuration; write platform tables when acting as platform; insert audit rows (it cannot read them yet); read usage; read and write the tables of people and sessions (sprint 4.2), and execute the five definer functions of migration 0013 and the two issuer lookups that tokens on the administration listener need | Read the sealed secret of a credential, in any session (it holds no `SELECT` on that column); update or delete usage or audit |
| `pandokos_worker` | worker | List tenants (in platform scope); run one job for one tenant inside that tenant's session; claim event destinations, deliver, settle and write dead letters; import prices in platform scope (prices, rates, imports and the platform audit rows of the refresh job) | Run a statement over several tenants' data at once |

Three details make this hold:

- **Finding a key before the tenant is known.** Forced row-level security binds the owner too, so
  a definer function cannot read `virtual_key` before a tenant is known. A `SECURITY DEFINER`
  function therefore reads a directory that holds nothing but (key ID, tenant ID), which no runtime
  role can read or write directly, and returns only the tenant of a key ID. Everything else about
  the key (hash, scopes, expiry, service account, roles) is then read in that tenant's session,
  under the ordinary policy. The function takes one key ID and returns at most one tenant ID: it
  cannot list, and a key ID is 80 random bits.
- **Platform administrators and tenant secrets.** The admin role holds no `SELECT` on the sealed
  secret of a credential in any session, so the rule "the platform admin cannot read tenant secrets"
  (AZ-08) rests on the database and not on handler code ([ADR 0034](../adr/0034-credential-model-and-platform-oversight.md)).
  A platform administrator names a tenant: the operation runs in that tenant's session, reads
  metadata through the view `provider_credential_metadata` (which runs with the caller's rights) and
  writes its audit row in the tenant's log. Vault tables carry the canonical tenant policy only, so a
  transaction in platform scope sees none of their rows; the price is that a platform administrator
  cannot search all tenants by fingerprint or hint. If incident response needs it, it will come later
  as one audited `SECURITY DEFINER` function (maintainer decision on open point O-1, sprint 2.1).
  `kek_version` stays in the platform group: it is global and readable by every runtime role.
- **Pinning a key to a credential.** `virtual_key.credential_id` is set when a key is created, can
  only be cleared afterwards (deleting the credential clears it), and is read with the key into the
  principal; a pinned key uses that credential for its provider and the default for any other.
- **Append-only records.** `usage_record` and `audit_event` are append-only: no runtime role holds
  `UPDATE`, `DELETE` or `TRUNCATE` on them, and triggers stop the owner too. The gateway role holds
  `INSERT` on `usage_record` and no `SELECT`; the admin and worker roles read it. Retention is carried out by the
  worker dropping whole expired partitions through a dedicated, audited function.

## People and sessions

Migration 0013 ([ADR 0056](../adr/0056-users-memberships-and-sessions-as-principals.md),
[ADR 0057](../adr/0057-local-accounts-and-sessions-formats-and-numbers.md)) holds eleven tables for
people, sessions and idempotency, five definer functions and two `EXECUTE` grants for tokens. The
columns of each are exactly what the sign-in guide says is stored: no address, no user agent, no token.

**A person.** `app_user` is global, because a person can belong to several tenants: display name,
e-mail address, `state` (`active`, `disabled`), `sign_in` (`local` or `oidc`, exactly one, immutable) and
`tenant_id`, the tenant that manages the account (null: the platform; immutable). A `local_account` (a
lower-case username unique in the installation, the Argon2id PHC hash with its parameters, a must-change
flag, the expiry of a generated password) or a `user_identity` (issuer and subject) hangs on the user; a
composite foreign key on (`id`, `sign_in`) makes the two exclusive without a trigger. **The managing
rule**, two triggers: a user that a tenant manages is a member of that tenant only and holds no platform
role; a federated user is always managed by the platform.

**Roles of people, in tables of their own.** The earlier text of this page kept the roles of members in
`role_assignment` with a user column; sprint 4.2 departs from it (decision D-2): `membership` (tenant,
user, `source`) and `membership_role` are tenant-scoped tables with forced row-level security and the one
policy `tenant_isolation`, and `platform_role_assignment` holds the platform roles of users. The source of
a row is `manual` (an administrator) or `idp` (kept by the group rules at sign-in). `role_assignment`
stays the table of service accounts, which the gateway reads; keeping people out of it means the gateway
never sees a role row about a person, and the isolation harness, which allows one policy per tenant table,
needs no policy that hides a column. `membership_directory` (user, tenant), kept by a trigger, is read
only through `user_tenants`, a definer function that answers in the platform scope: the one path from a
user to its tenants across the tenant policy. `platform_user_lookup` is its counterpart: it finds one
platform-managed user by ID or username for a tenant's session. The roles themselves are read in each
tenant's session, under the ordinary policy.

**Sessions and sign-in state.** `user_session` has one row per open session: the SHA-256 of the token, the
user, the method, the times (creation, last use, absolute expiry); the token exists only in the browser's
cookie, and a session ends by deleting the row. `signin_throttle` has one row per digest of a typed
username and one per digest of a source prefix (failures, window, lock). `oidc_login` holds the SHA-256 of
the `state` of a sign-in in progress for ten minutes. `idempotency_key` holds the scope, the operation, a
salted hash of the request, the commit mark and the stored response of a create operation, without the
members shown once ([ADR 0059](../adr/0059-idempotency-keys.md)). The admin role purges the expired rows
of the last four tables, and of sessions, every five minutes.

**Visibility.** The platform scope sees every user (sign-in happens there, before any tenant is known).
A tenant's session sees the users it manages and its members, and writes only the former. An unscoped
session sees nothing. Sessions, identities, throttle rows and platform roles are visible in the platform
scope only. The gateway and worker roles have no privilege on any of these tables or functions in any
session, which is what makes "a session never authenticates inference" a property of the database and not
only of the code. The audit constraint accepts the actor type `host`, for the commands run on the host.

## Custom roles and support actions (sprint 4.3)

Migration 0014 ([ADR 0060](../adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md),
[ADR 0061](../adr/0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)) adds two
tables and one column. No function of it is `SECURITY DEFINER`.

**Custom roles.** The catalogue and the built-in roles are in code. `tenant_role` is a tenant-scoped table
with the one policy `tenant_isolation`: `name` (unique in the tenant, immutable, never the name of a
built-in role or starting with `platform-` or `pandokos-`), `description`, `permissions` (1 to 64 names,
sorted, checked by format), `state` (`active` or `inactive`). `role_assignment.role` and
`membership_role.role` hold the name of a built-in role or of a row of this table, as they always held
a name; **there is no foreign key**, because built-in roles are not rows. This departs from the plan of
sprint 4.2 that three tables would reference the roles: `platform_role_assignment` holds built-in platform
roles only, since custom roles are the tenant's. A trigger refuses to rename a role and to delete one that
is assigned (the handler checks first, under a row lock); another sends the tenant's cache notification on
every change, because the **gateway role reads `tenant_role`** (`SELECT` and nothing else) in the statement
that already reads the roles of a service account. The worker has no privilege on it. A name without a
row gives nothing: the default is deny.

**Support actions.** `support_action` is global: the actor (a platform key or a user, with the key's ID
and the actor's name as they were), the tenant, the reason, the permissions, the request ID, the times of
opening and expiry (at most 24 hours after opening, by constraint) and, once, of closing, with who closed
it (`platform`, `tenant` or `expiry`) and why. One open action per actor and tenant (a unique index). A
trigger lets a row change once, when it is closed. Three policies: the platform scope sees and writes
every row; a tenant's session reads its tenant's rows and may close them as the tenant. A row is never
deleted before tenant deletion (sprint 6.3), which removes the tenant's rows.

**Audit.** `audit_event` gains the nullable column `support_action_id`, filled for what a support
principal changes in a tenant. Opening and closing write one event in the tenant's chain and one in the
platform's, in the same transaction as the action's row.

## Trusted issuers, the directory and subject mappings (sprint 4.1)

*Since sprint 13.2 an issuer is the organization's or the platform's and a token names no tenant: read [Identity by level](#identity-by-level-sprint-132) first. This section describes the model of v0.4 that the mirror, the legacy path and the conversion still use.*

A registration of a token issuer is a row of `trusted_issuer` (tenant-scoped, canonical policy) or of
`platform_issuer` (global, with a list of tenants in `platform_issuer_tenant`). A **subject mapping**
(`subject_mapping`, tenant-scoped) names one registration of either kind, one subject and one service
account of the tenant; it never changes and is deleted with its registration (cascade).
[ADR 0045](../adr/0045-trusted-token-issuers.md) gives the reasons.

- **Why two tables.** A tenant's registration is tenant data; a platform-level one describes tenants and
  belongs to no one. Keeping them apart lets forced row-level security hold for the first without an
  exception, and keeps the second writable in platform scope only. `platform_issuer_tenant` maps the
  claim value that designates a tenant to that tenant; the value defaults to the tenant's ID and is
  unique in the registration; there is no wildcard row.
- **The directory.** `issuer_directory` has one row per registration, kept by triggers, with the
  primary key (`issuer`, `audience`): the pair is unique in the whole installation, over both kinds, and
  a token selects its registration by that pair. No runtime role can read or write it; the gateway
  reaches it only through `issuer_lookup`, a definer function that takes an issuer and up to 16 exact
  audiences and returns the matching rows. This is the one path from a token to a tenant-bound
  registration that crosses the tenant policy, and it returns only what the pair names.
- **After the lookup** every read of a tenant's registration, mapping and service account happens in
  that tenant's session. The tenant of a platform-level token is found with
  `platform_issuer_tenant_lookup`, which takes one registration and one claim value and returns one
  tenant ID or nothing.
- **The usage ledger** accepts `principal_kind` `token`: `principal_id` is the service account and
  `key_id` the mapping.
- **Mappings count of a platform-level deletion.** The platform session cannot see mappings, so the
  admin role executes the definer function `platform_issuer_mapping_count`, which returns only the
  number of mappings of the registration across the tenants named by the caller; the audit row of
  the deletion records it as `mappings_deleted`.

## Limit rules (sprint 5.1)

Two tables hold the rules that the gateway enforces ([limits guide](../operations/limits.md),
[ADR 0049](../adr/0049-limit-rules.md)). `limit_rule` is tenant-scoped: a rule names a subject (the
tenant, a service account, or a key: a virtual key by its key ID, a caller with a token by its subject
mapping), a metric and a value. `platform_limit_rule` is global: a row without a tenant is the
default ceiling of every tenant, a row with a tenant replaces it for that tenant, and only the
platform scope writes it. The gateway role only reads them; both tables notify `pandokos_cache`.
*Sprint 5.3 replaced the subject by typed identifiers with foreign keys: see "Integrity of limit rules".*

## Quotas, budgets and limit events (sprint 5.2)

Migration 0010 gives both rule tables the same new columns ([database guide](../operations/database.md),
[ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md),
[ADR 0052](../adr/0052-administration-of-limits.md)): `provider` and `model` (the scope: names of the
catalogue, empty meaning all; replaced by `provider_id` and `model_id` in sprint 5.3),
`currency` (three capital letters for a cost metric, empty otherwise), `enforce` (false: the rule never
refuses and only records its thresholds) and `thresholds` (up to four percentages). The metrics
include six per period, and `limit_value` of a cost metric is in **millionths** of the currency. The
key is tenant, subject, scope and metric: one rule per metric and scope.

`limit_event` is tenant-scoped (policy `tenant_isolation`) and append-only for every role. A row records
that a threshold was reached (`threshold_reached`, with its percentage) or that an enforced limit
refused for the first time in a period (`exhausted`): rule and level, subject, scope, metric, currency,
period, the value of the rule and the value observed. It names no request, caller or content and has no
foreign key to the rule, so an event outlives it. One row exists per tenant, rule, period start, kind
and percentage (a unique key), which makes recording idempotent. The gateway role inserts the listed
columns, the admin role reads, the worker role has no grant. `model.default_output_tokens` (1 to
1,000,000, null by default) is the per-model default output reservation. No column was added to
`usage_record`: the limiter counts what the ledger already holds.

## Provider stream usage option (sprint 3.3)

`provider.stream_usage_option` is `add` (default) or `omit` ([ADR 0042](../adr/0042-openai-compatible-providers-and-stream-usage-option.md)):
whether the gateway adds the usage option to chat streams of a provider of the `openai` family. It is
read with the catalogue snapshot. The administration API now also reads `usage_record`, as the admin
role in a tenant session, to list a tenant's records ([ADR 0043](../adr/0043-tenant-capability-check-and-usage-list.md)).

## Usage ledger

`usage_record` is partitioned by calendar month (UTC) on the request start `started_at`, with a
default partition; the gateway's writer creates no table, the worker's hourly job creates the
partitions ahead of time through a definer function ([usage guide](../operations/usage.md),
[ADR 0039](../adr/0039-usage-record-admission-and-ledger-writer.md)). There is **one row for every
admitted, that is authenticated, request** (USE-01), whatever its outcome. The one authenticated
request without a row is the one refused because the writer's buffer is full. The primary key is
`(tenant_id, started_at, id)`; the gateway makes the ID (a UUID version 7) and a repeated insert
stores the row once. No column holds content, and every text column is format-checked. Columns fall
into five groups, with provider values and Pandokos's estimates kept apart (USE-04):

- **attribution**: tenant, record ID, start and commit time, request ID, trace ID, principal kind
  and ID, virtual key ID, credential ID, caller metadata and the count of dropped
  entries;
- **what was called**: provider, API family, operation, endpoint, model as named in the catalogue
  (`model`), the catalogue model ID, `upstream_model` (the identifier the provider received; the
  provider's own reply is not recorded), streaming flag, outcome, error code, upstream status, time
  to first body byte, duration, request and response bytes;
- **measured by the provider**: the source of each of the two totals (`provider`, `estimated` or
  `none`), input and output tokens, cache and reasoning counts, other billed units, and the
  provider's own integer counters; empty unless the source is `provider`;
- **estimated by Pandokos**: estimated input and output tokens; empty unless the source is
  `estimated`;
- **cost**: status (`known`, `unknown` with a reason, `none`), the exact amount, currency, the price
  version in force when the request started, the list it belongs to (`price_source`: `catalogue` or `tenant`; NULL when no price was used or before sprint 5.4), and the categories priced by fallback. The cost is
  informational: the provider's invoice is the authority.

Check constraints enforce the sources: a provider column is null unless its source is `provider`, an
estimate column unless it is `estimated`. The only foreign key is `tenant_id`; a record outlives the
key, the credential, the model and the price it names.

Outcomes: `ok`, `upstream_error`, `cancelled`, `timeout`, `rejected_limit`, `rejected_policy`,
`internal_error`. (`rejected_limit` is written for a request refused by a limit, with no usage and no cost.)

## The usage rollup and reports (sprint 6.2)

Migration 0015 ([database guide](../operations/database.md#20-grants-of-migration-0015),
[ADR 0064](../adr/0064-usage-rollup-reports-and-exports.md)).

- **`usage_rollup`** (tenant-scoped, forced row-level security, canonical policy) has one row per UTC hour
  of the request start and per principal, key, provider, model, model ID, currency, price source, outcome
  and whether a credential was opened, with the request count, the seven token sums as recorded, the sum
  of the known costs and the counts of known and unknown costs. Currencies and price sources are never
  merged. It is derived from the ledger and rebuildable, so it is not append-only.
- **`usage_rollup_state`** holds one `watermark` per tenant: every record recorded before it is in the
  rollup, none at or after it. The worker moves it in the tenant's session, one minute behind the clock.
- **The exact reader** (`AggregateUsageForLimits`, `UsageReport`) takes the rollup for whole hours that no
  period boundary cuts plus the ledger records of those hours recorded since the watermark, and the
  ledger for everything else, in one statement. A stopped rollup makes it slower, never wrong. The limit
  counters and the capability check read through it.
- **`usage_record_recorded_idx`** on `(tenant_id, recorded_at)` serves the rollup.
- **`metadata_key_policy`** is a tenant's list of the caller metadata keys it accepts (no row: every key
  of the format); the gateway reads it with the tenant's catalogue view.
- **Retention** (`usage_months`, `audit_months`, both off by default): usage by dropping monthly
  partitions and removing a tenant's rollup and default-partition rows; audit by removing the oldest rows of
  a chain and moving its anchor. Two audited functions of the database do it, run by the worker; see the
  audit section.

## Audit log

`audit_event` holds one row per administrative or security event (AUD-02) and is written in the
same transaction as the change (AUD-03). Each row stores the hash of the previous row of the same
tenant, forming a chain that makes removal or alteration detectable (AUD-04). Platform-level
events have their own table and chain.

**The chain as built (sprint 6.2, [ADR 0065](../adr/0065-the-audit-hash-chain-reading-and-retention.md)).**
A `BEFORE INSERT` trigger that runs as the owner seals every row: it gives it its ID, time, a `seq`
per chain, the previous hash and its own hash, under a lock of the chain's head row (`audit_chain` per
tenant, `platform_audit_chain`: last `seq` and `hash`, and the anchor). A row that is not inserted leaves
the head as it was, so numbers are consecutive in commit order. The hash is SHA-256 over a length-prefixed
canonical encoding of the row (version 1) and the digest of its detail; it is defined in SQL and in Go
(`internal/kernel/auditchain`) and verified client-side by `pandokos audit verify`. Rows that existed before
migration 0015 were sealed once by it. The admin role reads the logs (`audit:read`,
`platform_audit:read`); the details of price actions are withheld, with their digest, from a reader
without `price_list:read`.

**Retention as built.** The audit tables are not partitioned. `append_only` lets a `DELETE` through only
under the setting `pandokos.retention`, which two definer functions alone set (`tenant_retention`,
`platform_retention`, executable by the worker role): they remove the oldest rows of a chain as a prefix,
move its anchor to the hash of the last removed row and write `audit.retention` in the chain, and the
second also drops usage partitions and writes `usage.retention`. Sprint 6.3 reuses the switch for tenant
deletion.

## Outbox

Events are rows of an append-only log, one log for each tenant and one for the platform; the database writes them
in the transaction of the fact ([ADR 0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md),
[events guide](../operations/events.md)). Six tables, plus one directory:

| Table | Scope | Holds |
|---|---|---|
| `outbox_event` | tenant | One row for each event: `seq`, `id`, `type`, `subject`, `occurred_at`, `recorded_at`, `data`. Append-only like the ledger (`append_only`: a `DELETE` only under `pandokos.retention`). No runtime role may `INSERT`, `UPDATE` or `DELETE` it; admin and worker `SELECT` it, the gateway not at all |
| `outbox_stream` | tenant | One row for each tenant: the last `seq`. The first event of a transaction locks it (`INSERT … ON CONFLICT DO UPDATE`) until the transaction ends, so `seq` follows the order of commits and a reader that sees `n` sees everything before it. A rolled-back transaction leaves a gap |
| `event_destination` | tenant | A webhook: name, URL, types, `enabled`, the signing secret sealed under the tenant's data key and, during a rotation, the previous one with its expiry; the cursor `cursor_seq`, the failure state, the lease and the test request. At most 8 for each tenant (a trigger under an advisory lock) |
| `outbox_dead_letter` | tenant | An event parked by a destination after its attempts: destination, `seq`, event ID, type, attempts, last outcome and status, state `dead` or `replay` |
| `platform_outbox_event` | global, restricted | The platform's log, written only by `platform_outbox_append`; read by the admin role in platform scope |
| `platform_outbox_stream` | global | The platform's last `seq` |
| `event_destination_directory` | global | Which tenants have destinations (identifiers only): what the claim walks |

`outbox_delivery`, a row for each delivery, never existed: the log is the queue and each destination has a
**cursor** in it; a delivery that succeeds writes no row and an outage writes nothing.

**Writers.** `usage_record_outbox` (an `AFTER INSERT … FOR EACH STATEMENT` trigger with a transition table on
`usage_record`: one event for each record actually inserted, one reservation of sequence numbers for the
statement) and `limit_event_outbox` (a row trigger on `limit_event`) are `SECURITY DEFINER` functions that write
under the policy of the tenant of the rows. `tenant_deletion_outbox` and `kek_version_outbox` write the platform's
log through `platform_outbox_append`, which locks the head of the platform's audit chain before the stream row, so
that every transaction takes the two in one order; a transaction that writes a tenant's audit chain and its log
must do the same (lock the chain first). Isolation lint L-23 keeps the two ledger triggers present and enabled.

**Readers and rights.** The worker claims destinations with `outbox_relay_claim` (a definer function in platform
scope that answers identifiers, `FOR UPDATE SKIP LOCKED`, a lease) and reads installation-wide counts with
`outbox_relay_state`; retention is `tenant_outbox_retention`, executable by the worker in the tenant's session. The
worker holds no `UPDATE` on a destination's `url`, `event_types`, `enabled` or secret, so it cannot redirect a
tenant's events; the admin role holds no `SELECT` on the two sealed secret columns and no `UPDATE` on the delivery
history, so it cannot read a secret or forge a history.

**Erasure groups.** Group A, removed by the step `access`: `outbox_dead_letter`, `event_destination` and the
tenant's rows of `event_destination_directory`. Group C, removed by the step `configuration`: `outbox_event` and
`outbox_stream`. Kept: `platform_outbox_event`. `tenant_residue` counts these five tables.

An event's ID is stable and is the receiver's idempotency key.

## Tenant deletion

Design: [ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md); procedure:
[deletion guide](../operations/tenant-deletion.md).

**Two global tables.** `tenant_deletion` (one row per tenant: state `scheduled`, `running` or
`completed`, the step, the reason and who requested it, `not_before`, `started_at`, `settle_at`, the
counts removed so far, `passes`, the key versions that wrapped the tenant's data keys, the salt of the
pseudonyms and the cursor of the ledger, `completion_seq`) and `tenant_closed` (identifiers only: the
tenants that take no new row). Both have forced row-level security; no runtime role reads the salt or the
cursor.

**The request** suspends the tenant and inserts the row, scheduled after `tenant_deletion.grace_period`;
while it is scheduled the tenant cannot be reactivated, and the request can be cancelled.

**The steps.** The worker calls one function, `tenant_erasure_step`, in the tenant's session until it
answers `done`; each call is one transaction and one step (or one batch of 5000 ledger records), recorded
in the row and safe to repeat. The tables of a module that the function does not know are erased by the
module's eraser, a batch in the transaction of each step and, at the last step, batch after committed batch
until none is left; a deletion does not complete before
([ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), amended).

1. `begin`: the tenant becomes `deleting` and enters `tenant_closed`; from then on every tenant-scoped
   table and five global tables refuse an insert for it (the trigger `tenant_open`).
2. `access`: limit rules, subject mappings, trusted issuers and their directory, the tenant's entries of
   platform issuers, virtual keys, role assignments, idempotency keys, support actions, memberships,
   the sessions, accounts and identities of the users the tenant manages and those users, service
   accounts, custom roles.
3. `secrets`: the key-encryption key versions that wrap the tenant's data keys are noted; then the data
   keys, then the provider credentials: the secrets are cryptographically erased.
4. `configuration`: the tenant's platform limit rules and model grants, restrictions, metadata key
   policy, price versions (started ones too, with their rates), limit events, rollup and its state.
5. `usage`: batches of the ledger: `principal_id` and `key_id` become pseudonyms, `metadata` becomes `{}`.
6. `audit`: a closing row `tenant.delete`, then the pseudonymization of the log and the new sealing of its
   chain from the anchor.
7. `complete`: at least two minutes after the start, the rows left in the tables of steps 2 to 4 are
   counted; if any, a second pass runs; else the completion record is written in the platform's log, the
   tenant becomes `deleted`, the salt is destroyed and the row `completed`.

**What is kept.** The `tenant` row (the name can be reused), `tenant_deletion`, `tenant_closed`; the ledger
and the audit log, pseudonymized, until the installation's retention removes them; the platform's own log
and the rest of the global tables. A user the platform manages is not deleted: it loses the membership.
Every table with a tenant column is in exactly one of these groups, and a test reads the catalogue to
prove it: a new table must be placed in a step.

**Append-only tables.** `append_only` admits a `DELETE` only under `pandokos.retention` and an `UPDATE`
only under `pandokos.erasure`; only functions of migrations 0015 and 0016 set them.

**Key versions.** `kek_version` has a `state` (`active`, `retiring`, `retired`), `activated_at` and
`retired_at`; one row at most is active; a data key is created and re-wrapped under the active version
only; versions are written by `kek_activate` and `kek_retire` only ([vault guide](../operations/vault.md)).
No table or column was added for a key service.

**Formats of `tenant_data_key.wrapped_key`.** The first byte names the format: `0x01` is the local provider's
(`0x01 ‖ nonce(12) ‖ ciphertext ‖ tag(16)`, sealed by the process under a key file), `0x02` is the transit
provider's (`0x02 ‖ payload`, where the payload is the base64-decoded third field of the service's ciphertext:
60 bytes for a 32-byte data key; the check of the table allows 32 to 1024 bytes). The version of the service's
key is not stored twice: it is in `kek_version`.

**Identifier forms of `kek_version.id`.** `local-` and 16 hexadecimal characters of a SHA-256 of the key file's
key, or `transit-`, 16 hexadecimal characters of an HMAC-SHA-256 that the key service computes under that key
version, `-v` and the version's number (`transit-5b2fee9a2463f150-v1`). Both satisfy the same check and name
their provider, which is how a version is routed to the provider that owns it
([ADR 0033](../adr/0033-vault-formats-and-key-identifiers.md),
[ADR 0073](../adr/0073-the-transit-key-provider.md)).

## The vault of pseudonymization (sprint 16.2)

Six tables of the module `pseudonymization`, from migration `0041`
([ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)). Each has `tenant_id` first
in its primary key, a foreign key to `tenant`, forced row-level security and the trigger `tenant_open`. Until migration
`0043` the gateway role has no privilege on them ([database guide](../operations/database.md#33-migrations-0039-and-0041-the-vault-of-pseudonymization)).

| Table | Holds |
|---|---|
| `pseudonymization_settings` | One row a tenant: the defaults of a new scope, the period after which unused values are deleted, the number of scopes |
| `pseudonymization_scope` | A scope: its clear name, or the keyed fingerprint of it once erased whole; how it restores; the scope it was retired into; a `version` that every write raises. The row is locked to write |
| `pseudonymization_counter` | For each series of numbers that was used in a scope, the last number. It only grows |
| `pseudonymization_entry` | A value: kind, label, number, the keyed fingerprint it is found by, the value sealed |
| `pseudonymization_person` | A declared person: the caller's identifier and its number |
| `pseudonymization_person_entry` | Which entries are the words of each name and the values of a person |

- **No foreign key cascades.** The code deletes in a fixed order: links of people, entries, people, counters, scopes,
  settings.
- **A scope that issued a number keeps its row** while the tenant lives, so that a number is never used twice.
- **Deletion of a tenant** empties the six tables before its data key is destroyed, and **a move of an organization**
  carries them; rows move as they are, since the data key moves too.

## The policies of pseudonymization (sprint 16.3)

Two tables of the module, from migration `0042`
([ADR 0104](../adr/0104-detection-policies-and-refusal.md)), with `tenant_id` first in the primary key, forced
row-level security and the trigger `tenant_open`. Until migration `0043` the gateway role has no privilege on them.

| Table | Holds |
|---|---|
| `pseudonymization_policy` | A policy: name, description, whether it is the default, kinds, settings, exempt models; the counts of its expressions, term values and allow values; their content sealed as one value, or the mark that it was lost; a `version` |
| `pseudonymization_binding` | For a service account that does not follow the default: the policy it is bound to, or that it is exempt |

A unique index allows one default a tenant. A binding goes with its account (cascade); a policy with a binding cannot
be deleted. A deletion of a tenant and a move of an organization take both tables.

## Pseudonymization inside the gateway (sprint 16.4)

Migration `0043` of the module adds to `pseudonymization_policy` the columns `analyse` (`all` or `marked`; a reserved
word of PostgreSQL, quoted in every statement) and `scope_required`, a notification on `pandokos_cache` at every change
of a policy or a binding, and one table with `tenant_id` first in its primary key, forced row-level security and the
trigger `tenant_open`:

| Table | Holds |
|---|---|
| `pseudonymization_exempt_day` | One row for each account, provider, model and day on which unprotected text went to an exempt model: whether the audit row of the day is written |

A deletion of a tenant empties it; a move of an organization does not carry it, and the release of the source removes
its rows. The gateway role reads policies and bindings, reads and writes the vault of its tenant, deletes from it only the
entries of kind `text` (those of input shaped like a token, which give way past their bound), and writes its audit rows
only through two functions of the module. A write of a policy or of a binding makes the tenant's data key where it is
missing, because the gateway role cannot.

Migration `0040` adds to `usage_record` five nullable columns, none with content: `protection`, `values_protected`,
`tokens_restored`, `tokens_not_restored` and `restoration_audited`.

Migration `0044` adds to `pseudonymization_settings` the export of the text of protected calls (`export_enabled`,
`export_endpoint`, the headers sealed; the administration role writes the headers and cannot select them) and the table
`pseudonymization_organization_export`, one row an organization that sets a destination for its tenants, with its
headers among the organization's secrets.

## Cells and certificate-bound tokens (sprints 8.3 and 8.4)

A registration of a token issuer, in either table, carries two members of certificate-bound tokens (migration `0020`):
`require_certificate_binding` (boolean) and `client_certificate_authorities` (the PEM bundle of the authorities its
tokens' client certificates must chain to, empty by default; a registration that requires binding has at least one).
They are columns of `trusted_issuer` and `platform_issuer`, so the tables keep their policies and no table is added.
`usage_record.certificate_bound` is a nullable boolean: whether the token that authenticated the request was bound.
Client certificates are not stored anywhere ([ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)).
A pinned cell asks the database for `cell_organization_holds` (whether a tenant is of the pinned organization, a positive answer
remembered by the process) and counts what is outside its pin with `cell_outside_organization` (tenants not of the organization and
organizations other than it, in any state); a move of an organization copies the inventory of `internal/kernel/move` (records,
state, dependencies; the directories are rebuilt and the cell's own tables stay), see the [move guide](../operations/organization-move.md)
and [ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md).

`organization_kek.wrapped_key` has a third form, `0x05` (the organization key wrapped by the organization's own transit key, followed by the
version of that key and the service's ciphertext), beside the installation's form; `kek_version` keeps naming the installation's version
([ADR 0097](../adr/0097-a-transit-key-per-organization.md)). The client secret of `organization_signin_provider` is sealed in the form `0x04` with the
purpose `signin-provider`, as the webhook's secret ([ADR 0096](../adr/0096-the-sign-in-provider-of-an-organization.md)); an erased organization loses its provider
and identities before its keys, and keeps its transit key row.

## Testing isolation

The isolation suite (TEN-07) runs against a real PostgreSQL in CI and has three layers:

1. **Schema lint** ([`test/isolation`](../../test/isolation)). Every table is either on the list of
   global tables or has `tenant_id`, forced row-level security and a policy. A new table that is
   neither fails the build, and so does a tenant table without an entry in the isolation tests.
2. **SQL-level tests.** For each tenant table, taken from the catalogue, and each runtime role:
   with tenant A's session, select, insert, update and delete against tenant B's rows must see
   nothing and change nothing; with no session, the same. They run directly and through a
   transaction-mode pooler.
3. **API-level tests.** For each route: a principal of tenant A addressing a resource of tenant B
   by ID receives the same response as for a resource that does not exist.

The organization scope adds to each layer: the lint (L-25, a policy of an organization table names the organization;
L-26, no organization policy on a tenant-scoped table), a matrix of every organization table against every runtime role and
scope (`isolation.TestOrganizationTableMatrix`), a check that an organization session sees no row of any tenant table
(`isolation.TestOrganizationSessionSeesNoTenantRow`), and a generated test that walks every operation under
`/v1/organizations/{organization}` as a principal of another organization (`admin.TestOrganizationOperationsAreIsolated`).
An organization operation without a line in that table fails the build.

## Integrity of limit rules (sprint 5.3)

Migration 0011 ([database guide](../operations/database.md), section 16;
[ADR 0049](../adr/0049-limit-rules.md), [ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md),
[ADR 0052](../adr/0052-administration-of-limits.md), each with an amendment of this sprint).

- **A rule references its subject and scope.** `limit_rule` holds `service_account_id`, `virtual_key_id`
  and `subject_mapping_id` (a `key` rule has exactly one of the last two; `subject_kind` is unchanged)
  with composite foreign keys `(tenant_id, id)`, so a subject of another tenant cannot be named, and
  `provider_id` and `model_id`; `platform_limit_rule` holds the last two. Every key is `ON DELETE
  RESTRICT`: the deletions are audited by the application, so nothing cascades, and a subject, provider
  or model that a rule names cannot be deleted by any role. A revoked key has no rule (two triggers,
  since keys are never deleted). Subject, scope, metric and currency never change. `limit_event` keeps
  its names and has no foreign key: it is history.
- **Matching is by identifier** in the gateway and the counters; names are for display. A model created
  later with the name of a deleted one is another model.
- **A time zone per tenant.** `tenant.time_zone`, `time_zone_previous` and `time_zone_effective_from`;
  the zone in force changes only through a pending change that takes effect at the start of the next month
  in the zone in force. A tenant's own session may update its row (policy `tenant_self_update`); a guard
  trigger leaves it the three columns.
- **`usage_record.limit_state`** (`limited`, `unlimited`, `unverified`, `not_evaluated`; NULL before this
  sprint), added without rewriting a partition; the check is `NOT VALID`.
- **Two functions cross the tenant boundary** (see the security model): one for the rules of a
  platform-level issuer's mappings, one for the audit row of unlimited traffic. Two partial unique indexes
  on the audit logs make that row once per tenant and day.

## Tenant price lists and the active currency (sprint 5.4)

Migration 0012 ([database guide](../operations/database.md), section 17;
[ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md),
[ADR 0054](../adr/0054-usage-data-is-the-tenants.md)).

- **`tenant_price_version` and `tenant_price_rate`** are tenant-scoped tables with forced row-level
  security and the canonical policy only. A version belongs to a tenant and a model and has a currency,
  a start, a kind (`price` or `end`) and a note; the versions of one tenant and currency are its list in
  that currency. Its rates, one per category and tier, are `numeric(24,12)` per million units. The same
  rules as the catalogue's versions hold for every role, the owner included: never updated, never
  started in the past, deleted only before they start; the shape (a base rate for every category priced,
  none for an end) is checked at commit. `tenant_price_version_model_fkey` references `model` with `ON
  DELETE RESTRICT`. The gateway and the admin role read them, the admin role writes them, the worker holds
  nothing, and the platform scope sees no row.
- **`tenant.active_currency`**, `active_currency_previous` and `active_currency_effective_from` (`''` is
  the default of the installation, `pricing.default_currency`); the currency in force changes only through
  a pending change that takes effect at the start of the next month in the tenant's zone, and only from
  the tenant's own session (guard trigger).
- **One rule per subject, scope, metric and currency**: the unique keys of `limit_rule` and
  `platform_limit_rule` gain `currency`.
- **`usage_record.price_source`** names the table `price_version_id` refers to; there is still no
  foreign key from the ledger.
- No function is added and none crosses the tenant boundary: a tenant's usage, limit events and prices
  are read by the tenant only through the product.
