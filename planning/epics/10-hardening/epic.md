---
id: EPIC-10
title: Hardening
status: done
release: v1.0
depends_on: [EPIC-8, EPIC-13, EPIC-15, EPIC-16]
---

# Epic 10 — Hardening

## Outcome

Version 1.0: measured, reviewed, recoverable, with a stable upgrade policy. Hardening comes after the
organizations of epic 13 on purpose: the load tests, the failure injection and the security
assessment cover the organization level (the organization scope, the per-organization counters, the
key-encryption key of each organization), and the release removes what epic 13 deprecated. It also
comes after the two modules of epics 15 and 16 on purpose: the security assessment, the
threat model, the fuzzing targets, the restore drill and the upgrade test cover `credential-broker` and
`pseudonymization` as well as `llm-gateway` and the kernel
([kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md), section 11.5).

The plan was re-estimated on 2026-12-25, after epic 16, on an inventory of everything the closed epics
left to this one and on a count of the code that the removal touches. The three sprints became five. The
numbers of the first three did not change, because the decision records, the reviews and the guides name
them; **numbers are identifiers, and the sprints run in the order of this table**.

| Order | Sprint | Why here | Branch |
|---|---|---|---|
| 1 | [10.4 Removal of what v0.5 deprecated](#104-removal-of-what-v05-deprecated) | The riskiest: the first migration that drops tables, in authentication, authorization and limits. Nothing should be measured or assessed that is about to go | `sprint/hardening-s4` |
| 2 | [10.1 Performance and resilience](#101-performance-and-resilience) | Can force changes of the code, so it comes before the assessment | `sprint/hardening-s1` |
| 3 | [10.5 Known security gaps](#105-known-security-gaps) | What the reviews already know is closed before the assessor reads the code | `sprint/hardening-s5` |
| 4 | [10.2 Security assessment](#102-security-assessment) | Reads the code that will be released | `sprint/hardening-s2` |
| 5 | [10.3 Documentation and 1.0](#103-documentation-and-10) | Drill, upgrade test and documents on the candidate | `sprint/hardening-s3` |

The work went by a branch and a pull request for each sprint into `main`: 10.4
[#242](https://github.com/pandokos/pandokos/pull/242), 10.1 [#243](https://github.com/pandokos/pandokos/pull/243), 10.5
[#249](https://github.com/pandokos/pandokos/pull/249), 10.2 [#260](https://github.com/pandokos/pandokos/pull/260), and 10.3 with the
pull request that closes this epic. The decisions taken on the way are in [decisions.md](decisions.md), and the record of the epic is in
[docs/history](../../../docs/history/epic-10-hardening/README.md).

## Sprints

### 10.1 Performance and resilience

Status: done. Design: [10.1](10.1-performance-and-resilience/sprint.md).

- Load-test harness with a mock provider that streams at realistic rates.
- Measurement against the targets of GW-17: added latency, concurrent streams, memory. Profiling
  and fixes; revision of the targets where the evidence says so.
- Failure injection for PostgreSQL, Valkey, the key provider, the identity provider, the collector
  and the provider, and for the external API of a brokered call; behaviour checked against the
  documented table.
- The cost of pseudonymization in a model call (one vault query per request, the recognizer, the
  restoration of streamed answers) measured with the rest; the recognizer stopped or slow among the injected failures.
- Published benchmark method and figures.

As built, beyond the plan: migration `0047` for the claim of the event relay, a turn for the calls that read what is
not cached, and fewer round trips to the database ([section 18](10.1-performance-and-resilience/sprint.md#18-as-built)).
The schema is at version 47: the next migration is `0048`, and the next decision record 0111.

Requirements: GW-17, OPS-11 (tested), both at the organization level too.

### 10.2 Security assessment

Status: done. Design: [10.2](10.2-security-assessment/sprint.md).

- Security assessment, on top of the review of sprint 12.2; fixes for its findings. The input
  is the review record, [docs/architecture/threat-model-review-2026-11.md](../../../docs/architecture/threat-model-review-2026-11.md):
  identifiers, code and proof of every row, the residual exposures with their dates and the list of what the
  review did not verify. It is a new record when the assessment is done.
- Closed in v0.6.0, no longer carried: the manifest of a move bundle (F-30 of the
  [review of December 2026](../../../docs/architecture/threat-model-review-2026-12.md), F-39 and F-42). `rewrap` and `import`
  require the digest that the command before printed ([ADR 0085](../../../docs/adr/0085-moving-a-tenant-between-cells.md),
  last amendment). The assessment reads it with the rest. Also closed there: the share of brokered calls for each tenant
  (F-43) and the list of an application's connections (F-44). A share for an organization is not built.
- The scope of the assessment includes `credential-broker` (connections, presentation schemes, the egress
  of tenant-chosen addresses) and `pseudonymization` (the token vault, the restore permission, detection,
  the recognizer and its image, restoration of streamed answers, the export of the text of protected calls), and the kernel boundary itself (the import rule, key domains).
- The threat model extended to the two modules and reviewed against the code; fuzzing targets for the
  brokered call (requests and presentation schemes) and for pseudonymization (detection, the restoration
  of tokens split across stream events).
- The assessor is an automated reviewer that wrote none of the code, given the code and not the authors'
  conclusions: no person or firm outside the project was available. The limitation is stated prominently in
  the record, the README, the security model and the release page (maintainer, 2026-12-25; see Risks).
- What the earlier records list as not reviewed is read first.
- The privacy decisions that epic 6 left open (users the platform manages, the platform's chain, the name of a
  deleted tenant) are stated.

As built: fifteen of the sixteen areas were assessed. Area A1, identity and sessions, was not completed, and 1.0 states it
(maintainer, 2026-12-26). The [record](../../../docs/architecture/threat-model-review-2026-12e.md) has the findings F-57 to F-127.

Requirements: SEC-09 (with the limitation above); SEC-05 (reviewed again, the two modules included).

### 10.3 Documentation and 1.0

Status: done. Design: [10.3](10.3-documentation-and-1.0/sprint.md).

- The restore drill and the upgrade test of sprint 12.3, repeated on the release candidate, with the data
  of `credential-broker` and `pseudonymization` (connections and their credentials, the token vault)
  restored and upgraded.
- Complete documentation: installation, operations, security, API reference, integration guide.
- The presentation of Pandokos in the README and the documentation index is rewritten for 1.0: the
  security boundary, the kernel and its three modules (proposal §3.1). A first draft, to be reviewed, is
  [attached to this epic](readme-presentation-draft.md).
- What 1.0 promises to keep stable and what it does not (APIs, events, declarative documents, configuration
  keys, Helm values), in the upgrade guide, CONTRIBUTING and SECURITY.
- The drill also covers an installation with a transit key for each organization.
- The Helm chart published in a registry by the release workflow (from 8.2).
- The release page, with the limits of the assessment stated prominently. The tag is the maintainer's.
- A second run of the release workflow of an older patch moves the tag `X.Y` back to that patch (F-69). It is left until after
  1.0. The maintainer decides here whether the limit is accepted.

As built: F-69 is corrected. The chart is published by the release workflow, which only a release candidate can try.
[What 1.x keeps stable](../../../docs/reference/stability.md) is in force with 1.0. The tags are still the maintainer's.

Requirements: OPS-10 (tested, repeated), OPS-13 (in force).

### 10.4 Removal of what v0.5 deprecated

Status: done. Design: [10.4](10.4-removal-of-v05-deprecations/sprint.md).

The list of the [upgrade guide](../../../docs/operations/upgrade.md#deprecated-in-v05), whole:

- `tenancy.pinned_tenant` refused; platform issuers that list tenants (the API, the claim, the v0.4 path in
  authentication); an identity mapped in several tenants; memberships of platform users and the `tenant:` rules
  of `auth.oidc.group_mappings`; `PlatformKey.role`.
- The first migration that does not roll: the tables, columns, owner policies and mirror functions of v0.4 that
  the new model replaced, and `organization_tenant` as a mandatory link.
- A check before the migration that names what the operator must convert first, and refuses to lose data.
- The upgrade procedure from v0.7 (stop, migrate, start), tested from the previous release, with its notes.

Requirements: ORG-28 (removal), OPS-13.

### 10.5 Known security gaps

Status: done. Design: [10.5](10.5-known-security-gaps/sprint.md).

- The pending password of 4.3: a tenant's own account that gains a role or a permission loses it. For users of the platform
  and of an organization a test holds that one role alone issues their passwords and holds every permission of the scope.
- A role that reads metrics only (F-20). The destruction of a transit key that the destination of a move uses (F-33).
- Every link-local address, and the platform address of Azure, forbidden for every class of endpoint (O-3 of 12.2).
- A strict switch for a key file readable by others (O-2 of 2.1). HSTS when a listener serves TLS itself (4.2).
- The fuzz target of the header filter of the brokered call.
- A request that names another model than the one checked is refused. How long the CLI waits for an export.
- A default retention of 24 months for usage and audit logs (issue #196). The caches of the token path keep nothing that an
  invalidation overtook.
- Reload of the listener certificates without a restart (O-7 of 8.2). A warning before a certificate authority of a
  trusted issuer expires (O-5 of 8.4).

Requirements: SEC-05; GW-06 and BRK-05 reworded. IAM-17, the check of authentication strength and freshness, moves after 1.0
(maintainer, 2026-12-26).

Exit for the epic: the acceptance criteria of R8 in the requirements. The
[release page](../../../docs/releases/v1.0.0.md#acceptance-of-r8) goes through them: criterion 3 is met in part.

## Open points carried from epic 8

| Point | Placed |
|---|---|
| Publication of the Helm chart in a registry (8.2) | 10.3 |
| Reload of the listener certificate without a restart (8.2, O-7) | 10.5 |
| A warning before a certificate authority of a trusted issuer expires (8.4, O-5) | 10.5 |
| Kubernetes authentication to the key service (8.2, O-8) | after 1.0: an agent that writes `auth.token_file` works today |
| Valkey Cluster (8.1, O-11) | after 1.0, as decided |
| `certificate_bound` in the usage events and as a dimension of reports (8.4, O-4) | after 1.0: an addition; the usage record and its export have it |
| A move with the tenant in service, and certificate revocation lists (8.3, section 11) | after 1.0 |

## Risks

- An independent assessment depends on money or volunteers. If neither is available, the
  release is made with the limitation stated prominently. **It happened**: decided by the maintainer on
  2026-12-25, 10.2 is done by an automated reviewer.
- The upgrade to 1.0 does not roll, and its migration drops data of v0.4 that an operator may not have converted:
  the check before the migration is part of 10.4, not of the notes.
- The figures come from a shared machine, not from a reference server: they are published with the machine named.
