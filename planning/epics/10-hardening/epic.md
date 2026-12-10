---
id: EPIC-10
title: Hardening
status: todo
release: v1.0
depends_on: [EPIC-8, EPIC-13]
---

# Epic 10 — Hardening

## Outcome

Version 1.0: measured, reviewed, recoverable, with a stable upgrade policy. Hardening comes after the
organizations of epic 13 on purpose: the load tests, the failure injection and the independent security
assessment cover the organization level (the organization scope, the per-organization counters, the
key-encryption key of each organization), and the release removes what epic 13 deprecated.

## Sprints

### 10.1 Performance and resilience

- Load-test harness with a mock provider that streams at realistic rates.
- Measurement against the targets of GW-17: added latency, concurrent streams, memory. Profiling
  and fixes; revision of the targets where the evidence says so.
- Failure injection for PostgreSQL, Valkey, the key provider, the identity provider, the collector
  and the provider; behaviour checked against the documented table.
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
- Optional check of authentication-strength claims on sensitive operations.
- Carried forward from sprint 4.3: a membership or role gained while a platform-issued password
  (`resetUserPassword` or `createUser`) is still pending, until changed or expired, is not checked.
  Close it, for example by refusing or invalidating a pending platform-issued password when a
  membership or role is added.

Requirements: SEC-09, IAM-17.

### 10.3 Documentation and 1.0

- The restore drill and the upgrade test of sprint 12.3, repeated on the release candidate.
- Complete documentation: installation, operations, security, API reference, integration guide.
- Removal of what v0.5 deprecated (`tenancy.pinned_tenant`, platform issuers that map into several
  organizations, identities mapped in several tenants), with the upgrade notes.
- Release 1.0.

Requirements: OPS-10 (tested, repeated), OPS-13 (in force), ORG-28 (removal).

Exit for the epic: the acceptance criteria of R6 in the requirements.

## Risks

- An independent assessment depends on money or volunteers. If neither is available, the
  release is made with the limitation stated prominently.
