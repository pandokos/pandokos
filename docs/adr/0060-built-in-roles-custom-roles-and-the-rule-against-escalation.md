# 0060. Built-in roles, custom roles and the rule against escalation

- Status: accepted
- Date: 2026-11-22

Refines [ADR 0007](0007-authorization-rbac.md), [ADR 0031](0031-authorization-core-and-provisioning.md)
and [ADR 0056](0056-users-memberships-and-sessions-as-principals.md).
Requirements AZ-03 to AZ-06, AZ-10, AZ-11.

## Context

ADR 0007 names roles, custom roles and "no escalation" without giving them contents. Sprint 4.2 left
two roles for people and a stub (`authz.Assignable`) that checked a whole role set against the caller's
own. A tenant needs to give each person and each workload the role it needs, to write roles of its own,
and to be sure that nobody can hand out more than they hold.

## Decision

1. **Eight permissions, and the setting split.** `role:read|write|delete`, `support_action:read|end`,
   `tenant_setting:write`, `tenant_support:open|read`. `tenant_setting:write` takes the tenant's time zone
   and its active currency from `limit:write` and `price_list:write`, so that a principal that writes
   limit rules or prices does not also decide when budgets reset and in which currency they are counted.
   The split is made before the first custom role exists, so that no tenant's role changes meaning.
2. **Ten built-in roles**, defined in code and pinned by the golden file
   `internal/authz/testdata/roles.golden`: `owner`, `tenant-admin`, `credential-manager`, `usage-viewer`,
   `auditor`, `developer`, `inference`, `read-only`, `platform-admin` and `platform-auditor`.
3. **`owner` is every tenant permission by construction**; `tenant-admin` is a reviewed list that differs
   from it by the permissions kept for owners (today `support_action:end`); `read-only` is every `read`
   by construction. `createTenant` gives the first service account the role `owner`, and migration 0014
   adds `owner` to every identity that held `tenant-admin` by an administrator's hand.
4. **Custom roles are rows of a tenant-scoped table** (`tenant_role`) referenced by name from the two
   assignment tables, with tenant permissions only. They are not for the platform. The gateway role reads
   them (`SELECT` and nothing else), so a key's permissions include those of its active custom roles. A
   role is deactivated by state, which gives its holders nothing, and deleted only when nobody holds it,
   checked under a row lock with a trigger as backstop. The names of built-in roles and the prefixes
   `platform-` and `pandokos-` are reserved.
5. **`CanGrant` and a closed table of operations.** A principal gives, or takes over, only permissions it
   holds. The operations that confer power are classified in a test that fails when an operation is
   missing from it. Removal is covered (taking a role needs the permissions of giving it); containment
   (disabling, revoking, ending sessions, deleting a mapping) is free; only the difference between the
   current and the new role set is checked. A refusal is `403 escalation_refused`. A subject mapping is a
   guarded grant and there are no scopes per mapping (this closes open point 5 of sprint 4.1). A new
   password is a grant too: `resetUserPassword` checks the platform roles of the user and its
   effective permissions in every tenant it is a member of, so the platform cannot obtain through the
   API the sign-in of a user that is a member when the password is issued; the host command
   `pandokos user reset-password` remains the recovery. A membership or role gained while a
   platform-issued password (`resetUserPassword` or `createUser`) is still pending, until it is
   changed or expires, is not checked: a known gap, to be closed in sprint 10.2.
   Changing what a tenant's trusted issuer accepts (issuer, audience, key set, algorithms, subject or
   required claims) or enabling it again needs what the service accounts mapped under it can do.
6. **One function builds a member's principal**, for the request hook and for `GET /v1/me`, so that what
   the API reports and what it enforces cannot differ.
7. **The permission reference is generated** by `internal/permdoc` from the catalogue, the roles and the
   API document, and `make generate-check` fails when it is not current.
8. A platform key may hold `platform-auditor`; `createPlatformKey` takes a platform role.

## Consequences

- A new permission must be placed in the golden file on purpose; a new built-in role needs a migration
  that handles a colliding custom role (rename it in each tenant) and a line of the golden file.
- An administrator cannot act on an owner beyond containment: it cannot make one, take the role from one,
  reset an owner's password or issue a key for an owner's account.
- Keys scoped to `limit:write` or `price_list:write` lose the two settings; this and the first owner are
  changes of the v0.1 contract, stated in the release notes of v0.2.
- Removing a departed owner needs another owner or a support action
  ([ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- The gateway's cache must be flushed when a role changes: `tenant_role` sends the tenant's notification.

## Alternatives considered

**`owner` and `tenant-admin` with the same permissions.** The requirement would be met by name only.

**Role rows for built-in roles in the database.** Two sources of truth for what a role holds, and a
migration for every change.

**A foreign key from assignments to a roles table.** Built-in roles would have to be rows in every
tenant.

**Checking the whole role set on assignment instead of the difference.** An administrator could not edit a
member that also holds a role it lacks.

**Scopes per subject mapping.** A second place where a principal's power is defined; a custom role on a
dedicated service account does the same.

**A guard on containment operations.** A holder of `virtual_key:revoke` could not revoke a stronger key in
an incident.

## History

- 2026-11-22: proposed with sprint 4.3. Maintainer decisions of 2026-11-22: `owner` and `tenant-admin` as
  designed (O-1); role contents confirmed (O-6); the split of the two settings (O-5); reserved names (O-9);
  removal covered and containment free (O-10); platform keys may hold `platform-auditor` (O-11); no scopes
  per mapping (O-13).
- 2026-11-23: accepted by the maintainer after review.
- 2026-11-22: sprint 6.1: the platform permission `metrics:read`, held by `platform-admin` and `platform-auditor` ([ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md)).
- 2026-12-14: sprint 13.1: the organization roles and permissions follow the same rule against escalation; `tenant:write` is removed ([ADR 0089](0089-organizations-the-third-scope-of-isolation-and-authorization.md)).
- 2026-12-14: sprint 13.2 ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)): the rule against escalation applies to service accounts of the platform and of the organization, to organization users and to issuers and mappings of an organization; whoever creates or changes one holds every permission of the roles given. `token_issuer:write` and `token_issuer:delete` are removed; the organization's new permissions take ranks 820 to 980.
- 2026-12-26: the role `platform-metrics`, of a program, holds `metrics:read` alone, for the key of a scraper; the prefix `platform-` already reserved its name. A gain of a role or a permission ends the pending password of an account that a tenant manages. That closes the known gap of point 5.

## Amendment (2026-12-22): roles are declared by their owner, and `connection-user`

The second module ([ADR 0098](0098-connections-of-the-credential-broker.md)) brings a role of its own. Decisions D-23
to D-30 of [sprint 15.1](../../planning/epics/15-credential-broker/15.1-connections/sprint.md) change points 2 and the
first consequence of this record.

- **The principle.** The logic of roles and permissions is the kernel's; the data of a module, permissions and roles,
  live in the module. A module's role of use is what enables a service account on that module, and no module's
  permission of use is added to another module's role (D-23, D-24).
- **Declarations.** An owner declares its built-in roles with `authz.DeclareRoles` in the package that declares its
  permissions, each with an explicit order. What a role holds is the permissions that name it, those of the kernel it
  lists in `Also`, and `identity:read` when a person can hold it. The kernel keeps the logic (the derived roles, the
  scope of a role, `CanGrant`, the golden file, now `internal/kernel/authz/testdata/roles.golden`) and declares eleven
  roles; `usage-viewer` and `inference` are declared by `llm-gateway`, unchanged in name, position, content and
  description; `connection-user` (tenant, not for people, `connection:use` only) is declared by `credential-broker`.
  The orders are the positions of v0.5, so the list of v0.5 is followed by one role more (D-25).
- **Roles that cross owners stay the kernel's** (`credential-manager`, `developer`, `auditor`): they are a person's job
  over the whole tenant, and each module adds its permissions by naming them. The description of `credential-manager`
  becomes "Manages the credentials of the tenant" (D-26).
- **Who may name whom** (D-27). A permission names a role of the kernel or a role of its own owner; a module's role
  takes a permission of the kernel only through `Also`; a module's role is of scope tenant and has no reserved prefix.
  No code of the kernel names a role of a module. These references are checked at the first read of the catalogue or
  of the roles, not in `init`, because packages initialize in an order the kernel does not control.
- **A new built-in name while releases roll** (D-29). The consequence "a new built-in role needs a migration that
  renames a colliding custom role in each tenant" no longer applies to a release that rolls: a rename is not possible
  while old binaries run. A migration that rolls adds the name to the reserved names, `NOT VALID`
  (`0029_role_names`, with an amendment of L-24, [ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md)), a process
  of the new release refuses it in code, `pandokos upgrade status` lists the custom roles that have a built-in name and
  `pandokos upgrade complete` refuses while there is one. What the new role allows must not be usable before that
  completion (here, no connection can be created before it). Until then an account that holds the colliding custom role
  keeps its permissions and also reads as holding the built-in role's. While the row exists, active or not, the built-in
  name is not assigned in that tenant, and the rule against escalation counts both sets of permissions for an account
  that holds the name.

Alternatives recorded: a name with the reserved prefix `pandokos-`, which cannot collide (rejected by the maintainer
for the sake of the name); the list of roles kept in the kernel with only the new one declared outside (rejected: the
principle above); role rows in the database (rejected already by this record).
- 2026-12-27: a change of the issuer of an organization is not held to the rule against escalation, unlike its mappings. It needs `organization_issuer:write` and is recorded in the organization's audit log, not in a tenant's ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md), decision 5).
