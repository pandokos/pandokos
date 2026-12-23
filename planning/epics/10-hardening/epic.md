---
id: EPIC-10
title: Hardening
status: todo
release: v1.0
depends_on: [EPIC-8, EPIC-13, EPIC-15, EPIC-16]
---

# Epic 10 — Hardening

## Outcome

Version 1.0: measured, reviewed, recoverable, with a stable upgrade policy. Hardening comes after the
organizations of epic 13 on purpose: the load tests, the failure injection and the independent security
assessment cover the organization level (the organization scope, the per-organization counters, the
key-encryption key of each organization), and the release removes what epic 13 deprecated. It also
comes after the two modules of epics 15 and 16 on purpose: the independent security assessment, the
threat model, the fuzzing targets, the restore drill and the upgrade test cover `credential-broker` and
`pseudonymization` as well as `llm-gateway` and the kernel
([kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md), section 11.5).

The sprints below were planned before the two modules. Their number is re-estimated when epic 16 is
designed; the content listed here is the minimum.

## Sprints

### 10.1 Performance and resilience

- Load-test harness with a mock provider that streams at realistic rates.
- Measurement against the targets of GW-17: added latency, concurrent streams, memory. Profiling
  and fixes; revision of the targets where the evidence says so.
- Failure injection for PostgreSQL, Valkey, the key provider, the identity provider, the collector
  and the provider, and for the external API of a brokered call; behaviour checked against the
  documented table.
- The cost of pseudonymization in a model call (one vault query per request, the recognizer, the
  restoration of streamed answers) measured with the rest; the recognizer stopped or slow among the injected failures.
- Published benchmark method and figures.

Requirements: GW-17, OPS-11 (tested), both at the organization level too.

### 10.2 Independent security assessment

- Independent security assessment, on top of the review of sprint 12.2; fixes for its findings. The input
  is the review record, [docs/architecture/threat-model-review-2026-11.md](../../../docs/architecture/threat-model-review-2026-11.md):
  identifiers, code and proof of every row, the residual exposures with their dates and the list of what the
  review did not verify. It is a new record when the assessment is done.
- Carried forward from sprint 12.2 (F-20, O-3 and O-2): the scraper's `platform-auditor` key reads tenants,
  users, keys, issuers and support actions, not only metrics (a role that holds `metrics:read` alone is the
  smaller change; at the latest before sprint 8.2 ships a `ServiceMonitor`); whether every link-local address is
  forbidden for every class of endpoint, instead of listing metadata addresses one by one; the signature of the
  release tag, if the workflow does not verify it by then; and, with the pending-password gap below, the open
  items of the record.
- Closed in v0.6.0, no longer carried: the manifest of a move bundle (F-30 of the
  [review of December 2026](../../../docs/architecture/threat-model-review-2026-12.md), F-39 and F-42). `rewrap` and `import`
  require the digest that the command before printed ([ADR 0085](../../../docs/adr/0085-moving-a-tenant-between-cells.md),
  last amendment). The assessment reads it with the rest. Also closed there: the share of brokered calls for each tenant
  (F-43) and the list of an application's connections (F-44). A share for an organization is not built.
- Carried forward from the review of release v0.5.0 (F-33, [record](../../../docs/architecture/threat-model-review-2026-12b.md)):
  two cells or installations that share a key service, mount and prefix share the key of an organization, and
  `organization-move release --destroy-transit-key` at the source destroys the key the destination uses. `release`
  refuses the destruction when the destination's receipt shows the same key, or the name of a key carries the cell.
- The scope of the assessment includes `credential-broker` (connections, presentation schemes, the egress
  of tenant-chosen addresses) and `pseudonymization` (the token vault, the restore permission, detection,
  the recognizer and its image, restoration of streamed answers, the export of the text of protected calls), and the kernel boundary itself (the import rule, key domains).
- The threat model extended to the two modules and reviewed against the code; fuzzing targets for the
  brokered call (requests and presentation schemes) and for pseudonymization (detection, the restoration
  of tokens split across stream events).
- Optional check of authentication-strength claims on sensitive operations.
- Carried forward from sprint 4.3: a membership or role gained while a platform-issued password
  (`resetUserPassword` or `createUser`) is still pending, until changed or expired, is not checked.
  Close it, for example by refusing or invalidating a pending platform-issued password when a
  membership or role is added.

Requirements: SEC-09, IAM-17; SEC-05 (reviewed again, the two modules included).

### 10.3 Documentation and 1.0

- The restore drill and the upgrade test of sprint 12.3, repeated on the release candidate, with the data
  of `credential-broker` and `pseudonymization` (connections and their credentials, the token vault)
  restored and upgraded.
- Complete documentation: installation, operations, security, API reference, integration guide.
- The presentation of Pandokos in the README and the documentation index is rewritten for 1.0: the
  security boundary, the kernel and its three modules (proposal §3.1). A first draft, to be reviewed, is
  [attached to this epic](readme-presentation-draft.md).
- Removal of what v0.5 deprecated (`tenancy.pinned_tenant`, platform issuers that map into several
  organizations, identities mapped in several tenants), with the upgrade notes.
- Release 1.0.

Requirements: OPS-10 (tested, repeated), OPS-13 (in force), ORG-28 (removal).

Exit for the epic: the acceptance criteria of R8 in the requirements.

## Open points carried from epic 8

Left open by [epic 8](../08-scale-out/epic.md) and assigned here by the maintainer on 2026-12-23; they are
taken up when this epic is designed, which also places each in a sprint. The decisions they come from are in
the [record of epic 8](../../../docs/history/epic-08-scale-out/README.md).

- Publication of the Helm chart in a registry (8.2).
- Reload of the listener certificate without a restart (8.2, O-7).
- Kubernetes authentication to the key service (8.2, O-8).
- Valkey Cluster (8.1, O-11): decided for after 1.0, with an issue that does not exist yet.
- A warning before a certificate authority of a trusted issuer expires (8.4, O-5).
- `certificate_bound` in the usage events and reports (8.4, O-4).
- A move of a tenant's cell with the tenant in service, and certificate revocation lists (8.3, section 11).

## Risks

- An independent assessment depends on money or volunteers. If neither is available, the
  release is made with the limitation stated prominently.
