# 0084. The pin of a silo cell, and the bridge

- Status: accepted
- Date: 2026-12-04

Builds on [ADR 0016](0016-cells-pool-silo-bridge.md). **Amends** ADR 0016 (what "refuses" means: four places; the bridge
is host routing at an edge the platform runs) and [ADR 0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)
point 6 (the kept records of a deleted tenant count as another tenant for a pin). Requirements TEN-10 and OPS-06;
sprint 8.3.

## Context

ADR 0016 named the key, `tenancy.pinned_tenant`, and said a pinned cell "refuses to create or serve any other tenant, at
start-up and on every request". It did not say what a refusal is, where it is made, what a caller sees, or what happens
to a cell that already holds other tenants. It also named the bridge, an edge that routes a tenant's host to its cell,
without saying what the product contributes to it.

## Decision

1. **The pin is the tenant's ID** (`tenancy.pinned_tenant`), with an optional name for the cell (`tenancy.cell_name`).
   A name can be changed through the API and an ID cannot, and a moved tenant keeps its ID.
2. **It is enforced in four places.** In `store.DB`, below every caller (the guarantee: a transaction for another tenant
   is not opened, and every code path, a job included, is covered by one place that a new code path cannot forget); in
   authentication (a `401`, as for an unknown key, with the reason `tenant_not_pinned` only in the logs and metrics);
   in the administration server's decision (`404`, as for a tenant that does not exist); and in `createTenant` (`409`,
   problem code `cell_pinned`). The last three exist so that a refusal is the right answer and is seen instead of a
   `500`.
3. **A pinned cell counts other tenants in any state**, the kept records of a deleted tenant included. They are another
   tenant's data at rest, and a restored pool backup must not start as a silo. This amends ADR 0067 point 6: those kept
   records are another tenant for the pin.
4. **A cell that finds another tenant while running turns not ready and keeps saying so.** At start it exits with code
   1; while running, the job `cell-pin-check` (every 60 seconds) fails the readiness check `cell` and sets a gauge, so
   the platform takes it out of rotation and the breach of the cell's contract is visible. The pin keeps refusing the
   other tenant meanwhile.
5. **No route creates a tenant with a chosen ID.** A silo's tenant is moved in ([ADR 0085](0085-moving-a-tenant-between-cells.md))
   or created before the pin is set; IDs are the database's, and a chosen ID is an import with its own path.
6. **The bridge is an edge that routes by host name**; the product's support is the pin and an identical API in every
   tier. A credential cannot be routed on safely (a virtual key is opaque, a token would have to be trusted before it
   is verified), a routing header breaks unmodified SDKs, and a router inside the product would hold every cell's trust.
   A wrong route fails closed: the credential is unknown at the cell that does not hold its tenant. The repository ships
   a reference edge (`deploy/compose/bridge`), which a test reads with the pinned HAProxy.
7. **`tenancy.cell_name` names a cell in the manifest and the audit rows of a move and in the start line only**, so that
   two cells' logs can be matched by something an operator chose. It is never in a metric or a span (ADR 0055).

## Consequences

- A silo is the same product with one more key. A pool cell behaves as before.
- A refusal by the pin is counted (`pandokos.cell.refusals` by place) and logged without a tenant.
- A platform with silos needs its own automation to start cells and to keep the edge's map true; the product gives the
  guarantee and the reference.
- Privilege roles are cluster-wide: two cells in one PostgreSQL cluster share them. The guide says a silo has its own
  cluster, or that the separation is the database's walls only.
- Risks: a cell started without its pin serves a tenant that arrives later without a pin; the start check catches the
  other direction (another tenant present) and the readiness check keeps catching it.

## Alternatives considered

**A guard in authentication only.** A job, a new route or a bug would still open another tenant's transaction.

**Routing by a header or by the credential.** An unmodified SDK cannot send a header; routing on a credential reads
a secret at a router that cannot verify it.

**A router inside the product.** It would hold the trust of every cell, which is the opposite of a silo.

**Counting only live tenants.** A restored pool backup would start as a silo with other tenants' kept records in it.

## Amendment (sprint 13.4)

[ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md) changes points 1, 3 and 5. The pin is an organization's ID
(`tenancy.pinned_organization`; `tenancy.pinned_tenant` is deprecated and read as the organization of that tenant); a pinned cell counts
tenants outside the organization and organizations other than it, in any state; `createOrganization` is refused and the pinned
organization creates its tenants. Points 2, 4, 6 and 7 stand, with the bridge routing by the hosts of an organization.

## History

- 2026-12-04: proposed with sprint 8.3.
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-17: amended by sprint 13.4 ([ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)): the pin names an organization, points 1, 3 and 5.
