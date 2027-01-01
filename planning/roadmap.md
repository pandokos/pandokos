# Roadmap

- Baseline: 2026-12-10, with the organizations plan and, from the same day, the kernel and modules plan
  (previous baselines 2026-11-16 and, the first, 2026-11-11)
- Requirements: [docs/requirements](../docs/requirements/README.md) · Architecture:
  [docs/architecture](../docs/architecture/overview.md)

Fifteen epics, fifty-four sprints, eight releases; epic 9 is not scheduled. Epic numbers are
identifiers, not an order, and numbers 7 and 11 are not used. Sprints are ordered; an epic can start
when the epics it depends on are done, unless noted. The organization level (epic 13) comes from the
accepted [organizations proposal](proposals/organizations-high-level-design.md); the kernel boundary
(epic 14), the two new modules `credential-broker` (epic 15) and `pseudonymization` (epic 16), and the
order of the releases to 1.0 come from the accepted
[kernel and modules proposal](proposals/kernel-and-modules-high-level-design.md) (section 11). The
2026-12-10 baseline includes both.

Amended on 2026-12-21 by the maintainer: two items that the kernel and modules proposal left for after
1.0 enter the plan, because the first integrator needs them. Credentials that renew themselves are
sprint 15.3 of the credential broker, and the statistical detection of names and addresses is sprint
16.3 of pseudonymization. Epics 15 and 16 are designed together with that integrator. The order of
the releases does not change.

Amended on 2026-12-23 by the maintainer, with the acceptance of the
[pseudonymization proposal](proposals/pseudonymization-high-level-design.md): in epic 16 the recognizer of names and
addresses is now the first sprint, 16.1, and runs in a second, optional container. The number of sprints does not change.

Amended on 2026-12-28 by the maintainer: v1.0.0 waits for a new epic, 17, which moves what depends on a language out of Pandokos and
gives the recognizer an international default. It has to come first
because 1.0 makes stable the names and the contract that it changes.

Amended on 2026-12-31 by the maintainer: the design of epic 17 was rebuilt around one rule, "the recognizer finds, Pandokos replaces"
([recognition design](proposals/recognition-design.md)), and the epic has four sprints instead of five.

## Releases

A release is the tag `vMAJOR.MINOR.PATCH` on the commit of `main` that met its acceptance criteria
([requirements §7](../docs/requirements/README.md)).

| Tag | Theme | Epics | Sprints | Status |
|---|---|---|---|---|
| **v0.1.0** | Core BYOK | 1, 2, 3 and sprint 4.1 | 9 | 9 done |
| **v0.2.0** | Governance | 5, rest of 4, and 6 without sprint 6.4 | 9 | 9 done |
| **v0.3.0** | Ready to operate | sprint 6.4, 12 | 4 | 4 done |
| **v0.4.0** | Scale-out | 8 | 4 | 4 done |
| **v0.5.0** | Kernel and organizations | 14, then 13 | 7 | 7 done |
| **v0.6.0** | Credential broker | 15 | 4 | 4 done |
| **v0.7.0** | Pseudonymization | 16 | 5 | 5 done |
| **v1.0.0** | Hardening | 10, extended to the three modules, and 17 | 9 | 9 done |
| Unscheduled | More providers | 9 | 2 | no target date |

```mermaid
flowchart LR
    E1[1 Foundations] --> E2[2 Vault and catalogue]
    E2 --> E3[3 Gateway]
    E1 --> E4[4 Identity and RBAC]
    E3 --> V01((v0.1.0))
    E4 -. sprint 4.1 .-> V01
    V01 --> E5[5 Limits and budgets]
    V01 --> E6[6 Observability, reports, lifecycle]
    E4 --> V02((v0.2.0))
    E5 --> V02
    E6 --> V02
    V02 --> S64[6.4 Events]
    V02 --> E12[12 Operability]
    S64 --> V03((v0.3.0))
    E12 --> V03
    V03 --> E8[8 Scale-out]
    E8 --> V04((v0.4.0))
    V04 --> E14[14 Kernel boundary]
    E14 --> E13[13 Organizations]
    E13 --> V05((v0.5.0))
    V05 --> E15[15 Credential broker]
    E15 --> V06((v0.6.0))
    V06 --> E16[16 Pseudonymization]
    E16 --> V07((v0.7.0))
    V07 --> E10[10 Hardening]
    E10 --> E17[17 Recognition boundary]
    E17 --> V10((v1.0.0))
```

## Sprints

| # | Sprint | Outcome | Status |
|---|---|---|---|
| | **v0.1.0 — Core BYOK** | | |
| **1** | **[Foundations](epics/01-foundations/epic.md)** | | done |
| 1.1 | Walking skeleton | A signed container forwards a streaming OpenAI call with a key from configuration and logs the usage it read. CI, scans and release pipeline exist | done |
| 1.2 | Persistence and tenant isolation | Tenants in PostgreSQL under forced row-level security, three runtime roles, the isolation test harness and schema lint | done |
| 1.3 | Service accounts, virtual keys, authorization core, audit | A virtual key authenticates a call and yields a tenant-bound principal; the admin API and CLI manage tenants and keys; changes are audited | done |
| **2** | **[Vault and catalogue](epics/02-vault-and-catalogue/epic.md)** | | done |
| 2.1 | Vault | BYOK credentials stored under per-tenant keys, write-only, with validation and canary tests | done |
| 2.2 | Catalogue and prices | Providers, endpoints, models, grants to tenants, versioned prices imported from the open dataset | done |
| **3** | **[Gateway](epics/03-gateway/epic.md)** | | done |
| 3.1 | Authenticated passthrough | The full pipeline for non-streaming OpenAI calls: principal, model check, credential from the vault, egress guard, error contract | done |
| 3.2 | Streaming, usage and ledger | Streaming with usage extraction; one usage record with cost per call; cancellation; a span per provider call | done |
| 3.3 | Anthropic and OpenAI-compatible providers | The Anthropic family; any OpenAI-compatible endpoint by configuration; SDK compatibility suite; Compose reference | done |
| **4** | **[Identity federation and RBAC](epics/04-identity-and-rbac/epic.md)** | | done |
| 4.1 | Trusted token issuers | JWTs from registered issuers authenticate calls; the tenant comes from the registration or from a claim | done |
| | **v0.2.0 — Governance** | | |
| **5** | **[Limits and budgets](epics/05-limits-and-budgets/epic.md)** | | done |
| 5.1 | Reserve and settle | The limiter interface with in-process counters; request and token rate limits; concurrency; the 429 contract | done |
| 5.2 | Quotas and budgets | Periodic quotas and monetary budgets with reservation; scopes; soft thresholds; reconciliation from the ledger | done |
| 5.3 | Integrity of limit rules | Rules tied to their subjects and scopes by foreign keys, cleaned up with audit on deletion; unlimited traffic traced in the ledger and the audit log | done |
| 5.4 | Tenant price lists | Price versions per tenant in its own currency, taking precedence over the catalogue price for that tenant; budgets in the tenant currency | done |
| **4** | **Identity federation and RBAC** (continued) | | done |
| 4.2 | Users, local accounts and sessions | People sign in to the administration API with a local account or through an external OIDC provider and obtain a session; memberships in several tenants; local disable | done |
| 4.3 | Roles | All built-in roles, custom roles, platform roles, support actions with reason; the API reports a user's effective permissions | done |
| **6** | **[Observability, reports and lifecycle](epics/06-observability-reports-lifecycle/epic.md)** | Sprints 6.1 to 6.3 are in v0.2.0; sprint 6.4 belongs to v0.3.0 | done |
| 6.1 | Metrics and conventions | OTLP metrics, GenAI attributes at a pinned version, Prometheus endpoint, cardinality policy | done |
| 6.2 | Reports and audit reading | Usage rollups and report API; audit reading with hash chain and verification; retention; exports | done |
| 6.3 | Tenant deletion and key rotation | Staged deletion with cryptographic erasure; tenant export; rotation of the key-encryption key; backup and restore guide | done |
| | **v0.3.0 — Ready to operate** | | |
| 6.4 | Events for external systems | Usage events and limit notifications through the outbox to a signed webhook; retries, dead letters, replay; export | done |
| **12** | **[Operability](epics/12-operability/epic.md)** | | done |
| 12.1 | External key-encryption key | The key-encryption key held by an external service over a transit API; none on the Pandokos hosts | done |
| 12.2 | Threat model review and fuzzing | The threat model checked against the code as built; fuzzing of the network parsers in CI | done |
| 12.3 | Restore drill and upgrade policy | A restore from backups, including loss of the key-encryption key; upgrade policy and tested upgrade; an instance defined by configuration alone; [drill record](../docs/operations/restore-drill-2026-11.md) | done |
| | **v0.4.0 — Scale-out** | | |
| **8** | **[Scale-out and deployment](epics/08-scale-out/epic.md)** | | done |
| 8.1 | Shared counters | Valkey counter store; replicas behind a load balancer in Compose (HAProxy and Traefik); consistency tests; [replicas guide](../docs/operations/replicas.md) | done |
| 8.2 | Kubernetes and split roles | Helm chart; gateway, admin and worker as separate deployments; the mechanism of rolling minor upgrades and the rolling traffic test; which role loads period counters from the ledger and which folds and sweeps; [Kubernetes guide](../docs/operations/kubernetes.md) | done |
| 8.3 | Cells and mutual TLS | Pinned silo cell; bridge routing guide; tenant move procedure; [cells guide](../docs/operations/cells.md), [move guide](../docs/operations/tenant-move.md) | done |
| 8.4 | Certificate-bound tokens | Tokens of trusted issuers bound to the caller's client certificate (RFC 8705), with certificate authorities per issuer; the certificate credential of 8.3 removed; [guide](../docs/operations/certificate-bound-tokens.md) | done |
| | **v0.5.0 — Kernel and organizations** | | |
| **14** | **[Kernel boundary](epics/14-kernel-boundary/epic.md)** | | done |
| 14.1 | Inventory and rule | The decision record of the kernel and modules design; the ownership map of packages and tables; the import test and the linter rule, with today's violations listed as known exceptions | done |
| 14.2 | The move | Packages moved to `internal/kernel/…` and `internal/modules/llmgateway/…`; `vault` split into the kernel's keys and sealed-value library and the provider credentials of `llm-gateway`; `resolver` moved into `llm-gateway`; no behaviour change; fewer mixed packages | done |
| 14.3 | The contract | The module interface and the composition root; `admin` split into kernel and `llm-gateway` handlers; declarative export, tenant export, deletion and move driven by the list of modules; encrypt, decrypt and keyed fingerprint per key domain; permissions declared by the module; migrations per owner; no known exceptions left; the README names the gateway as the first module on a security kernel | done |
| **13** | **[Organizations](epics/13-organizations/epic.md)** | | done |
| 13.1 | Organization model and isolation | The organization entity and the upgrade that gives every tenant one; the platform creates organizations with their first administrator and only organizations create tenants; declarative documents split by level; the organization scope in the database and in authorization, with isolation tests; organization roles; the organization's audit log; the organization's key-encryption key, with rotation, erasure and the rewrap of existing data keys; an organization creates, suspends and deletes its tenants within its maximum | done |
| 13.2 | Identity | Users per level and sign-in that names the organization; service accounts of the platform and of the organization, with keys and tokens; organization issuers, the end of tenant issuers and of the tenant claim, the platform issuer for platform programs; the administration listener requests a client certificate for bound tokens; support actions and tenant credentials at the organization scope; the identity provider rig on the new model | done |
| 13.3 | Governance | Model grants in cascade; ceilings of the platform on organizations and of organizations on tenants, with the per-organization counter; usage totals for the organization and for the platform, and the decision record that amends ADR 0054; organization events | done |
| 13.4 | Organizations and cells | The pin of a cell to an organization; `organization-move`; the sign-in provider per organization and a transit key per organization (moved from 13.2 and 13.1); the bridge guide by organization; optional autoscaler values in the chart; the list of what 13.1 to 13.3 deprecated and what v1.0.0 removes | done |
| | **v0.6.0 — Credential broker** | | |
| **15** | **[Credential broker](epics/15-credential-broker/epic.md)** | | done |
| 15.1 | Connections | The `credential-broker` module and its tables; connections (address, presentation scheme) and their credentials sealed in the broker's key domain; administration API, permissions, declarative kinds, audit | done |
| 15.2 | The brokered call | On the data-plane listener: authenticate, authorize the connection, inject the credential, send through the egress guard, answer; errors and timeouts; metrics without secrets | done |
| 15.3 | Renewing credentials | Connections to APIs that issue expiring tokens (OAuth 2.0, with a person's consent or with the client's own credentials): Pandokos keeps the refresh token sealed and renews the access token itself, one renewal at a time across replicas; a connection whose renewal fails has a readable state and raises an event | done |
| 15.4 | Lifecycle and proof | Export, deletion and move of a tenant's connections; organization and cell behaviour; end-to-end tests against real HTTP services and an OAuth 2.0 authorization server; operator and user documentation | done |
| | **v0.7.0 — Pseudonymization** | | |
| **16** | **[Pseudonymization](epics/16-pseudonymization/epic.md)** | Closed on 2026-12-24 ([record](../docs/history/epic-16-pseudonymization/README.md)) | done |
| 16.1 | The recognizer | A second container, optional and without state, finds names of people and addresses in free text; its contract with Pandokos, the rules and lists of names around it; coverage, memory and time measured on the reference server | done |
| 16.2 | The token vault and the direct API | The `pseudonymization` module and its vault by scope: a token for each word of a name, the register of known people, similar words; protect, restore, check, register, remove, erase and retire; JSON stays valid; retention and erasure; audit without personal values | done |
| 16.3 | Detection and policies | Known values, checked patterns, the tenant's terms and the recognizer in order; policies bound to service accounts, with a tenant default and exemptions; a call that cannot be protected is refused | done |
| 16.4 | Inside the gateway | The `Pseudonymizer` port of `llm-gateway` and its adapter; the request pseudonymized, whole or where marked, and the answer restored, streaming included, for every provider family; the text of protected calls exported over OTLP | done |
| 16.5 | Lifecycle and proof | Export, deletion and move; tests with provider SDKs and with streaming; documentation of what detection does and does not catch; a guide for applications that mark their texts | done |
| | **v1.0.0 — Hardening** | | |
| **10** | **[Hardening](epics/10-hardening/epic.md)** | Extended to `credential-broker` and `pseudonymization`; re-estimated on 2026-12-25. The sprints are listed in the order they run; the numbers are identifiers. Closed on 2026-12-27 ([record](../docs/history/epic-10-hardening/README.md)) | done |
| 10.4 | Removal of what v0.5 deprecated | The deprecated keys, issuers, memberships and members of the API refused; the first migration that does not roll drops the tables of v0.4, after a check that nothing unconverted is lost; the upgrade from v0.7 tested | done |
| 10.1 | Performance and resilience | Load tests against the targets, the organization level included; failure injection for every dependency; published figures | done |
| 10.5 | Known security gaps | What the reviews left open is closed: pending passwords, a role for metrics only, link-local addresses, the transit key of a move, strict key files, reload of certificates, the model a request names, a default retention | done |
| 10.2 | Security assessment | An assessment by a reviewer that wrote none of the code, with its limitation stated, covering the organization scope and the two new modules, and fixes | done |
| 10.3 | Documentation and 1.0 | The restore drill and the upgrade test repeated, the two new modules included; complete documentation; the presentation of Pandokos rewritten for 1.0; what 1.0 promises; release | done |
| **17** | **[Recognition boundary](epics/17-recognition-boundary/epic.md)** | The recognizer finds every kind of data, in five languages and six countries; Pandokos replaces, and alone replaces only what a scope already knows. Closed on 2027-01-01 ([record](../docs/history/epic-17-recognition-boundary/README.md)) | done |
| 17.1 | The new recognizer | Contract version 2 with final answers, rules as data for six countries and five languages, lists of names; kinds, time and memory measured, Italian within one point of v0.7 | done |
| 17.2 | Pandokos uses it | The new contract, language and country, policies that list their kinds, and everything that finds data out of the binary | done |
| 17.3 | Pandokos alone | Known and declared values without a recognizer, similar words, the tenant's terms | done |
| 17.4 | Upgrade, proof and 1.0 | The upgrade from v0.7 stops on pseudonymization data of 0.x; the figures and the load repeated, the changed parts reviewed, the documents of 1.0 aligned | done |

**Next.** Epics 10 and 17 are closed. v1.0.0 waits for the maintainer's actions, its tag among them
([maintainer actions](../docs/releases/v1.0.0.md#maintainer-actions-outside-the-repository)). What comes after 1.0 is
[below](#after-10), with no date.

## Unscheduled

**[Epic 9, More providers](epics/09-more-providers/epic.md)** was taken out of the plan to 1.0 on
2026-12-10 by the maintainer and has no target date. It keeps its description and can be scheduled
again when an adopter needs it.

| # | Sprint | Outcome |
|---|---|---|
| 9.1 | Gemini | The Gemini family and the unified OpenAI-compatible endpoint |
| 9.2 | Azure OpenAI | The Azure variant and tenant-supplied endpoints under host patterns |

**The time and resources of continuous integration** were noted by the maintainer on 2026-12-10, to be
planned before the CI grows further with epics 14 to 16. Measured at the release of v0.4.0: a pull request
runs 34 checks; the tests of `internal/limits` alone take about 10 minutes on the release toolchain and
about 20 on the floor one, under the race detector, and run on four legs; the `scheduled` workflow keeps
some twenty runners busy for about two hours (fuzzing and the property tests of the shared counter store
are the longest), and the daily run of 2026-12-10 started some fifteen hours after its cron time. The work
starts from the duration of each job and test, then decides what runs on every pull request, what runs
only when its files change, what moves to the nightly run, and where the race detector is needed.

## After 1.0

Not planned in detail: Bedrock, Vertex AI and Cohere; batch and file endpoints; a Kubernetes operator
for cells; sealing credentials with public keys; limit rules scoped to a pinned provider credential
(issue #32); time-boxed budget exceptions (issue #31); limits and usage per end user from a verified
token claim (issue #36). From the organizations proposal: the key-encryption key of an organization
held by the customer in its own key service; a price list of the organization, to resell to its
tenants; provider credentials of the organization; a control plane above cells (an organization
across cells, a unified view); silos of single tenants inside an organization; a tenant issuer
delegated by the organization. From the kernel and modules proposal (section 11.6), only when a
concrete need appears: counters, limits and credentials of the organization or the platform for the
credential broker; a public, versioned kernel API and workload
identity, for the first module run out of process; data-key generation (mode B) for a module that
encrypts large data; a database schema and role per module, if a module is run or audited
separately.

From the [router mode proposal](proposals/router-mode-high-level-design.md) (2026-12-20; the
maintainer's decision of 2026-12-21): a second mode of `llm-gateway`, beside the transparent proxy,
in which a service account carries the configuration of its models and the caller states only
business constraints, with an inference contract of Pandokos, translators per provider family,
fallback and routing. Its five steps are the content of a roadmap to be opened after 1.0; nothing
of it is scheduled, and the plan to 1.0 above is unchanged.

## What can change this plan

- **Sprint 1.1 was a deliberate test of the riskiest assumptions**: that the Go standard proxy
  handles provider streams, cancellation and usage extraction as designed. It held.
- **Sprint 1.2 tested the isolation model** with connection pooling and three roles. It held.
- The first integrator needs v0.1.0 plus a spend cap. Epic 5 therefore opens v0.2.0; if the need
  becomes urgent it can be released on its own before the rest of the release.
- **The kernel boundary comes before organizations on purpose**: epic 13 changes precisely the
  packages that epic 14 reorganizes (authentication, authorization, administration, keys, limits,
  usage), so organizations are written once, in the right place. After each sprint of epic 14 the
  product works and could be released, and installations see no difference: no API, configuration
  key, Helm value, stored data format or migration history changes.
- **The credential broker comes before pseudonymization** (the maintainer's decision P-1). Its base
  function is credential injection with credentials owned by the tenant, their renewal included, and
  nothing more: the smallest second module that proves the module contract. Pseudonymization is the
  riskier epic: `llm-gateway` uses it through a port, and its design must settle streaming answers,
  tokens altered by the model, the limits of detection and where the recognizer of names and addresses
  runs before 16.1 starts. Settled on 2026-12-23: it runs in a second container, and is built first because
  it can stop the epic.
- **Two items entered the plan on 2026-12-21** and make both releases larger: renewing credentials
  (15.3) turns the broker from a store that admins write into one that writes its own state, and the
  statistical detection of names and addresses (16.1 since 2026-12-23) brings the first component that is not Go
  code in the binary. Both are designed with the first integrator, whose connections and conversations
  are the cases they must serve. If either proves too large for its release, it is split into a
  release of its own rather than dropped.
- **Organizations come before hardening on purpose**: the load tests, the failure injection and the
  security assessment of epic 10 must cover the organization level. Every sprint of epic 13
  is high risk (authorization, isolation, migration of existing data), and isolation is first so that a
  wrong model surfaces in 13.1. Sprint 13.2 is the largest and may be split in two (people; programs and
  issuers); its sign-in provider per organization is the first item to cut. The same holds for the two
  new modules: the assessment, the threat model, the fuzzing, the restore drill and the upgrade test of
  epic 10 cover them, which is why its sprint count is re-estimated when epic 16 is designed.
- Whoever runs Pandokos for others holds their provider keys. That is why the external
  key-encryption key, the threat model review and the restore drill come before scale-out.
