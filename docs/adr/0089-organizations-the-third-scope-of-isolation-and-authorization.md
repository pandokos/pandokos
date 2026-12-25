# 0089. Organizations: the third scope of isolation and authorization

- Status: accepted
- Date: 2026-12-14

Records decisions D-1 to D-15, D-20 and D-22 to D-25 of [sprint 13.1](../../planning/epics/13-organizations/13.1-organization-model-and-isolation/sprint.md)
and the maintainer's answers O-1, O-4 to O-11 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md); requirements ORG-01 to ORG-09
and ORG-23. Extends [ADR 0004](0004-postgresql-and-rls.md) and
[ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md). The key-encryption key of an
organization is [ADR 0090](0090-a-key-encryption-key-per-organization.md).

## Context

A tenant is the unit of isolation. A company that runs several tenants (a business unit each, a stage each) has no
object of its own: the platform creates and suspends every tenant, and the platform administrator is the only
principal that sees more than one. The accepted design adds the *organization*: a group of tenants with its own
administrators, audit log and key, that creates and administers its tenants, up to a maximum the platform sets. This
needs a third scope next to the platform's and the tenant's, a third family of permissions, and a way to get there
from v0.4 without stopping the installation ([ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md)).

## Decision

1. **A link table, not a column (D-1, D-2).** The organization of a tenant is a row of `organization_tenant`
   (primary key `tenant_id`), written once and never changed or deleted (ORG-04). The table `tenant` is not touched: a
   column filled for existing rows, a foreign key or a trigger on it are refused by ADR 0082, and migration 0021
   declares `compatible-from 20`, so v0.4 instances keep serving. The price is that "every tenant has an
   organization" (ORG-02) is held by functions and not by a constraint, until a later, non-rolling migration.
2. **Adoption (D-3).** A v0.4 instance still creates tenants, without a link. `organization_adopt_tenants()` gives
   every tenant without one an organization of its own: the tenant's name and display name (a suffix on a name
   collision), `max_tenants = 1`, the tenant's active currency. The migration, the worker on every pass and the admin
   listener at start call it, so a tenant created by v0.4, or imported by a move, is adopted within one worker
   interval. An adopted organization has no administrator: the platform issues one key with
   `createOrganizationAdministratorKey` (the way in, and the recovery path).
3. **A third scope, set once (D-5).** `app.scope = 'organization'` with `app.organization_id`. The scope is one
   setting, so a transaction is never platform and organization at once. An organization transaction sets
   `app.tenant_id` only through `BindOrganizationTenant`, after the database answered that the tenant belongs to the
   organization (`organization_owns_tenant`); otherwise `ErrNotInOrganization` and nothing changes. No other code sets
   `app.organization_id` (a lint of the Go sources, as for `app.tenant_id`).
4. **No organization policy on a tenant table; definer functions return metadata only (D-12).** An organization
   writes the row of a tenant only through `SECURITY DEFINER` functions (create, update, set state, request and cancel
   deletion), and reads tenants through `organization_tenants`, which returns identifiers, names, states, timestamps
   and counts, never a column of data. The guards of the platform on `tenant` are unchanged. Lint L-25 (a policy on an
   organization table names the organization) and L-26 (no organization policy on a tenant-scoped table) hold this,
   and a generated negative test reads every organization-visible table as every scope.
5. **Another organization is not found.** An organization principal that names another organization, or a tenant that
   is not its own, gets `404` with the body of an unknown resource (`DenyNotFound`, `ErrNotInOrganization`), as a
   tenant of another tenant does. A generated test walks every operation under `/v1/organizations/{organization}`.
6. **Permissions, ranks and roles (D-8 to D-11).** Nine permissions of the organization scope (`organization:read`,
   `organization_tenant:read|write|suspend|delete`, `organization_key:read|write|revoke`, `organization_audit:read`)
   and five of the platform (`platform_organization:read`, `organization:write|suspend|delete`, `kek:rotate`), ranks
   680 to 810; the platform's permissions are never reused for the organization. Roles `organization-admin` (every
   permission of the scope), `organization-auditor` (every read) and `organization-billing` (listed, empty until 13.3; from 13.3 it holds usage totals, ceilings and the read of grants, [ADR 0092](0092-ceilings-by-level-and-the-counters-of-an-organization.md)).
   `Decide` gives a permission of the organization scope only to a principal of that organization and a platform
   principal none of them. `tenant:write` is removed, not deprecated: the platform has no permission to create a
   tenant, and `createTenant` and `updateTenant` are removed from the API (replaced by `createOrganizationTenant` and
   `updateOrganizationTenant`). The rule of ADR 0060, that whoever assigns a role holds every permission of it, applies
   unchanged. Routes live under `/v1/organizations/{organization}/…`; the platform's tenant routes keep their paths.
7. **Organization keys are interim principals (D-6, D-7, O-4).** The first administrator of an organization is a key
   `pdk_o…` that holds organization roles directly, as platform keys do. It is shown once, with the organization.
   Sprint 13.2 turns these keys into keys of organization service accounts; until then the audit log names the key.
8. **Who suspended, cascade, deletion (D-13 to D-15, O-5, O-11).** A tenant suspension is the organization's exactly
   while `organization_tenant.organization_suspended_at` equals `tenant.state_changed_at`; any later change by anyone
   else, including a v0.4 instance that knows nothing of the column, moves the second and makes the suspension the
   platform's. An organization reactivates only its own suspension, and cancels only the deletion it requested; what the
   platform did, the platform undoes (`reactivateTenant` stays). Suspending an organization suspends its active
   tenants as a suspension of the platform's. An organization is deleted only when every tenant is `deleting` or
   `deleted`; the worker completes it and sets the terminal state `deleted` (a fourth state: ORG-01 is amended), which
   keeps the row for the audit log and frees the name.
9. **A third audit chain (D-20).** `organization_audit_event` and `organization_audit_chain` apply
   [ADR 0065](0065-the-audit-hash-chain-reading-and-retention.md) a third time: sealed by the database, gapless `seq`
   per organization, hash scope `organization:<id>`, verification and export by the existing code (kind
   `organization`), retention by the worker with `retention.audit_months`. What the platform does to an organization is
   in both logs (ORG-23). The platform scope inserts and reads nothing of it.
10. **Declarative documents (D-22).** A new kind `organization` carries the section `tenants`, moved from the
    platform kind; the platform document gains `organizations`. Neither applies a creation, and a platform document
    with `tenants` is refused with a message that names the organization document.
11. **Cells (D-24).** In a cell pinned to a tenant only that tenant's organization is reachable and no organization
    is created (`cell_pinned`); the organization pin is sprint 13.4.

## Consequences

- Tenant names stay unique in the installation: a `409` on a name reveals a name across organizations. Per
  organization is decided in 13.3, when platform documents and routes stop naming a tenant by name alone (O-6).
- Until the non-rolling migration, ORG-02 depends on adoption: a tenant created by v0.4 works as in v0.4 and no
  organization principal reaches it until it is adopted.
- The audit log of a deleted organization is kept until retention and read by nobody through the API (O-7).
- Every future table of an organization needs a policy that names the organization, and every future operation under
  an organization route a line in the generated negative test; both fail the build otherwise.
- The upgrade has one operator step, `pandokos upgrade complete` (ADR 0090, ADR 0082 as amended).

## Alternatives considered

- **A column `organization_id` on `tenant`, in a stop-migrate-start release.** Simpler to read and to constrain, but
  v0.5 would not roll, against the epic and ADR 0082; refused (O-1).
- **An organization policy on every tenant table.** Every tenant table would then answer two scopes, and a mistake in
  one policy would leak data; the definer functions return metadata only and the data plane stays tenant-scoped.
- **Reusing the platform's permissions for the organization.** The platform's permissions name no organization, so the
  scope check would be a second rule beside `Decide`; refused (ORG-07).
- **The platform acts for organizations until 13.2.** Then `tenant:write` could not be removed and the scope could not
  be tested through the API; refused (O-4).

## History

- 2026-12-14: proposed with sprint 13.1.
- 2026-12-14: sprint 13.2 ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)): decision 7 is carried out: the organization keys of 13.1 become keys of organization service accounts (`organization_key.service_account_id`; `roles` leaves the key), `createOrganizationAdministratorKey` is replaced by `createOrganizationAdministrator` (a service account with a key, or a user), and the organization gains users, issuers, mappings and support actions in its tenants. The principle of decision 4 holds: no organization policy on a tenant-scoped table, the new organization tables follow L-25 and L-26, and `identity_mapping`, which holds rows of a tenant and of an organization, follows the tenant-isolation expression for the tenant and `tenant_id IS NULL` for the organization.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): every tenant has an organization, and the database refuses one that has none.
