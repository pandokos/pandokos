# 0095. Cells belong to organizations: the pin and the move of an organization

- Status: accepted
- Date: 2026-12-17

Records decisions D-1 to D-10 and D-25 of [sprint 13.4](../../planning/epics/13-organizations/13.4-organizations-and-cells/sprint.md) and
the maintainer's answers O-3, O-4 and O-8 of that sprint, with §10 of the accepted
[organizations design](../../planning/proposals/organizations-high-level-design.md); requirements ORG-26, ORG-27, OPS-06 and OPS-07.
Amends [ADR 0016](0016-cells-pool-silo-bridge.md) (the unit of a silo), [ADR 0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)
point 6 (the kept records count for the pin, and move with their organization), [ADR 0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md)
(points 1, 3 and 5) and [ADR 0085](0085-moving-a-tenant-between-cells.md) (points 5, 6 and 7, and the unit throughout).

## Context

A cell was a pool of tenants or a silo of one tenant, and a tenant moved between cells alone. With organizations (ADR 0089) the
tenant is no longer the unit of anything a customer buys: an organization owns its tenants, its people, its programs, its
ceilings, its logs and its key-encryption key (ADR 0090). A silo of one tenant cannot hold a second tenant of the same
customer, and a tenant that moves alone leaves behind the organization that its keys, people and history belong to. The
interim of sprint 13.1, which moved a tenant with its organization's key and adopted it at the destination, was written to be
replaced.

## Decision

1. **The pin names an organization (D-1).** `tenancy.pinned_organization` is the ID of the organization the cell serves, with
   all its tenants. `tenant.Pin` has three kinds: none (a pool), organization and tenant (the pin of v0.4). A configured
   `tenancy.pinned_tenant` is resolved once, at start, to its organization; a tenant that is not in the database yet keeps the
   pin of v0.4 until the next start. Both keys set is an error, and `pinned_tenant` alone warns at every start (refused from
   v1.0.0). A silo of v0.4.1 keeps its key through the upgrade.
2. **The four places of ADR 0084 stand, and the store asks the database (D-2).** The pin is enforced in `store.DB`, in
   authentication, in the administration server's decision and in the creating operations. Whether a tenant is of the pinned
   organization is asked of the database below every caller; a positive answer is remembered for the life of the process (a
   tenant never changes organization), a negative one never, so a tenant created a moment ago is served. A database that
   cannot answer is an error of the store, never a pass.
3. **A pinned cell counts what is outside the pin, in any state (D-3).** Tenants that are not of the organization and
   organizations other than it, a deleted one included: their kept records are another customer's data at rest. Exit code 1 at
   start, the readiness check `cell` while running, the metric M77 (its description names both).
4. **No organization is created in a pinned cell; the pinned one creates its tenants (D-4).** `createOrganization` answers
   `409 cell_pinned`; `createOrganizationTenant` by the pinned organization is allowed. A silo gets its organization by a move
   or by being created before the pin is set (amends ADR 0084 point 5).
5. **The unit of a move is the organization (D-5, D-6).** `pandokos organization-move` keeps the guarantees of ADR 0085: an
   owner-side command run as a transfer user, one constant `COPY` statement per table and direction, a bundle of text files with a
   manifest of digests, an import that is one transaction ending in a comparison, a release behind a receipt, both sides recorded
   in the platforms' logs. `rewrap` and `import` take the digest of the manifest that the command before printed and refuse
   another. A tenant's files are produced by the statements of v0.4 once for each tenant; the organization's rows
   are new files. The package is `internal/kernel/move`.
6. **Keys cross wrapped, and only the organization keys are re-wrapped (D-7).** After the completion every data key and every
   secret of the organization is sealed by an organization key with associated data that names no cell, so they cross byte for
   byte. `rewrap` opens each live version of the organization's key with the source's provider and wraps it with the
   destination's installation provider: a handful of rows, instead of every data key as in ADR 0085 point 6. The export needs the
   completion and no data key in a form of v0.4.
7. **Kept records move; release leaves nothing but the platform's log (D-8, D-9).** The kept records of a deleted tenant
   (`tenant_deletion`, `tenant_closed`) are the organization's history and travel with it; a tenant being deleted refuses the
   export. Release removes the organization and every tenant at the source and counts every table with a tenant or an
   organization column to zero: the organization exists elsewhere, so no row in state `deleted` stays (ADR 0085 point 5, for an
   organization). The source's transit key of the organization is destroyed only when the operator asks
   ([ADR 0097](0097-a-transit-key-per-organization.md)).
8. **`tenant-move` is removed, and nothing imports without secrets (D-10).** The tool was released in v0.4 only: from v0.5 it
   answers with exit code 2 and names `organization-move`, and a bundle of its format is refused by name. `import
   --without-secrets` is not offered: a destination that cannot open the organization's few key versions cannot hold the
   organization.
9. **The bridge stays host routing, by organization (D-25).** The unit an edge routes is the organization: an inference host and
   an administration host for each organization that has a cell of its own. The reference edge shows two organizations, one in a
   pool and one in a silo.

## Consequences

- A silo can hold several tenants of one customer, and a customer can be moved to its own cell without being taken apart.
- A move is still an outage for the organization and its tenants, for as long as the ledger is large.
- The kept records of deleted tenants are now moved and then released: a customer's history leaves the source with it, which is
  what ORG-26 asks and what a deletion request must remember (the platform's log keeps the facts of the move).
- Tenant names stay unique in the installation, so an organization cannot move into a cell where a tenant has its name.
- The documentation lists what v0.5 deprecates in one table ([upgrade guide](../operations/upgrade.md#deprecated-in-v05)).

## Alternatives considered

- **A pin by a list of tenants.** It would give a silo no organization to resolve a new tenant against, and the creation of a
  tenant would have to edit the pin.
- **Asking the database on every request without memory.** A query for each request on the data plane to answer a question whose
  positive answer never changes.
- **Moving tenants one by one inside an organization.** The organization's key, people, ceilings and logs belong to no tenant;
  moving the tenants apart would split them between two cells.
- **Re-wrapping every data key, as v0.4 did.** Needed only while data keys were wrapped by the installation's key; with
  organization keys it is a copy of thousands of rows for no reason.

## History

- 2026-12-17: proposed with sprint 13.4.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-23: amended by [ADR 0101](0101-records-export-and-oversight-of-connections.md) (sprint 15.4): the module's part of the move lists the columns of its sealed tables and checks, at `rewrap`, every credential and token it carries. A started consent and a queued revocation stay with the cell; the guides list what to check before an export.
- 2026-12-23: amended by decision of the maintainer, before v0.6.0 ([ADR 0085](0085-moving-a-tenant-between-cells.md), its last amendment; finding F-42 of the [threat model review](../architecture/threat-model-review-2026-12c.md)): `rewrap` and `import` require `--manifest-sha256` (point 5).
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): the pin to a tenant is removed: a configuration that sets it is refused with the name of the key to use.
