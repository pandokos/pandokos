# Threat model review, December 2026, release v0.5.0

- Date: 2026-12-18
- Reviewed commit: `e12046db2ef64d2003746363d737a9cd31f80159`
- Closing commit: `e38bea4c27da64620698634141abfe0577733dec`
- Reviewed by: the maintainers, by reading each control of the rows that epic 13 added or changed and opening each test named as its proof, for the review of release v0.5.0; no independent reviewer. The independent assessment is sprint 10.2 and takes this record and the records of [November](threat-model-review-2026-11.md) and [December](threat-model-review-2026-12.md) as its map.
- Risk: high. Epic 13 puts a third scope of isolation between the platform and the tenant, gives each level its own accounts, issuers and tokens, lets a customer's identity provider sign people in, lets a customer configure an address the worker requests, gives the administration a token that creates and destroys keys in the key service, and makes the organization the unit that a cell holds and that moves. Epic 14 moved every package. The reviewers share the blind spots of the authors, and the suites that need containers or a cluster were read, not run, for this record.

This is the release review that the [security model](security-model.md) and the release steps of
[CONTRIBUTING.md](../../CONTRIBUTING.md#releasing) require of v0.5.0. It is the second record of December 2026, hence
the letter in its file name. It covers everything merged after the [review of v0.4.0](threat-model-review-2026-12.md):
epic 14 (the kernel and the module) and epic 13 (sprint 13.1, the organization and its isolation; sprint 13.2,
identity by level; sprint 13.3, governance; sprint 13.4, cells, a key per organization in the key service and the
sign-in provider), which that record described sprint by sprint and left to "the next review". It states the status of
every identifier of the model, the findings F-33 to F-39 with their decisions, the residual exposures, the supply
chain as checked, the restore drill in force and what was not reviewed.

The reviewed commit is sprint 13.4 as merged on `main`. The branch that closes epic 13 adds documents only on top of
it (the statuses of ADR 0088 to 0097, the history of the epic), and this review's changes come after those. The
"Closing commit" is the commit of the last code change of this review (the fix of F-34); the review's own commit comes
after it. The field is updated to the merge commit when the release pull request is merged.

## Method

1. **The range.** The review of v0.4.0 read `444743d`. This review read `444743d..e12046d`: the release of v0.4.0 and
   what followed it on `main` (the chart's single topology, Go 1.27.5, both released in v0.4.1), the three sprints of
   epic 14, the four sprints of epic 13, a new workflow (`dependabot-tidy.yml`) and the dependency updates. The rows
   of the model were compared, one by one, with their text at v0.4.0.
2. **Epic 14 changed where code is, not what it does.** Every `Code` path of the model now names
   `internal/kernel/...` or `internal/modules/llmgateway/...`, and three groups of proofs were renamed with their
   packages (`tenantmove.*` to `move.TestOrganization*`, `vault.TestOpenerCache` to `credentials.TestOpenerCache`,
   the capability tests of the gateway's administration to `gwadmin`). For the rows outside epic 13 nothing else
   changed in the row; their proofs that need no container ran (results below) and were not opened again, except the
   renamed ones, which were.
3. **The rows of sprint 13.4** (TM-88 to TM-92), written with the sprint's design and marked in the previous record
   as new, were read row by row. For each, the code that implements the control was opened and read, not only
   located: the pin (`store/cells.go`, `tenant/pin.go`, the entry points of `store/tx.go`, `authn`, the decision of
   `admin`, `cmd/pandokos/cellpin.go`, migration `0026`), the keys of an organization in the key service
   (`vault/transit_orgkeys.go`, `vault/orgkey_transit.go`, the three policy files of `deploy/transit`), the sign-in
   provider (`vault/orgsignin.go`, `vault/orgsecret.go`, `admin/organization_signin_provider.go`,
   `admin/organization_signin.go`, `admin/auth.go`, `oidc`, `jwks/metadata.go`, migration `0027`) and the move of an
   organization (`move`: bundle, preflight, import, release, options, the head of the re-wrap). ADR 0095 to 0097 were
   read beside them.
4. **The rows of the move and of the silo** (TB-13, TM-74 to TM-79, TM-86), whose unit became the organization,
   were read against the code of sprint 13.4.
5. **The boundaries of sprints 13.1 to 13.3** had prose in the model and no identifier (F-35). Five rows were
   written for them (TM-93 to TM-97) from the code and from tests that exist; every test named in them was opened
   and its assertions read.
6. **Each test named as a proof** of the rows of points 3 to 5 was opened and kept only if it would fail with the
   control removed. Where a row named less than what shows it, the proof that exists was named (F-38).
7. **What an operator does after a loss** was read against the new sealed secret: the recovery of a lost
   key-encryption key (`deploy/postgres/recover-lost-kek.sql`) and the destruction of an organization's key in the key
   service after a move. Both gave a finding (F-33, F-34).
8. **Statuses** have the meanings of the earlier records: **proved**, **proved (wording corrected)**, **test added**,
   **fixed**, and "; residual accepted" when the maintainer has accepted the residual exposure the row states.

What this method does not give: `TestThreatModelTraceability` holds a proof to exist and to be unique, not to assert
the row; opening a test is a reading. The review is not a penetration test, and it is not independent.

Code changed by this review: `deploy/postgres/recover-lost-kek.sql` (F-34), with its test
`vault.TestLostKeyRecovery` extended, run against the script without the change and seen to fail. Documents changed:
the security model, the guides of the move of an organization, of the external key and of backup and restore, and the
naming of a second record in a month (`CONTRIBUTING.md`, the upgrade guide, the link pattern of `repo.TestUpgradePolicy`).

## Findings

Decisions are `fixed`, `test added`, `wording`, `accepted`, `deferred` or `maintainer action`, as before. "Shown by"
is the test or the document that a reader opens to see the decision hold. Findings are numbered after the last of the
previous record. A `deferred` decision below is this review's proposal: the maintainer confirms it, or decides
otherwise, before the release is tagged, and the "Accepted by" column is filled then.

| Finding | Decision | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|
| F-33 | deferred | The paragraphs "Not when the two cells share the key" of the [guide of the move](../operations/organization-move.md#4-the-five-commands) and "One prefix for each installation" of section 13 of the [external key guide](../operations/external-key.md) | sprint 10.2 | the maintainer, 2026-12-18 | With `organization_keys`, the key of an organization in the key service is named by the configured prefix and the organization's identifier, and nothing in the name or in the service says which cell or installation made it. The table that records the key stays with the cell in a move, so a destination cell that uses the same service, mount and prefix finds the key of the source at its own conversion pass and uses it. `organization-move release --destroy-transit-key` at the source, or the deletion in the service that the guide named as the alternative, then destroys the key the destination wraps the organization's keys with: every credential and secret of the organization is lost, with no error at the time. The same holds for two installations on one service and prefix (a restored copy, a staging clone of production) when one of them erases an organization. Read in the code, not reproduced against a key service. Now: both guides say it, and say what to do (a prefix or a mount for each cell and each installation; with a shared one, no destruction at the source). Proposed for sprint 10.2: `release` refuses `--destroy-transit-key` when the destination's receipt shows the same key, or the name of a key carries the cell. Medium: a data loss by a documented command, in a topology that needs a choice the default does not make (two cells of one installation commonly share a key service) |
| F-34 | fixed | `vault.TestLostKeyRecovery` | - | - | `recover-lost-kek.sql` is the documented way out of a lost version of the key-encryption key. It retired the organization keys the lost version wrapped, marked the credentials, issuers and webhooks that died with them, and reported each; it did not know the sign-in provider of an organization (sprint 13.4), whose client secret is sealed under the same organization key. The provider stayed `enabled` with a secret nothing can open: every sign-in of that organization ended in the outage redirect, the report said nothing about it, and an administrator who signs in only through the provider had no way in. The script now disables those providers and reports their number; the guide says how the organization registers the secret again and how an administrator gets in meanwhile. The test seeds a provider for the organization whose key is lost and for one whose key is kept, and failed before the change. Read, not run: until the secret is registered again, each pass that seals the provider again after a rotation fails for that organization and is retried. Low to medium: availability after a loss that is already a recovery |
| F-35 | wording | The rows TM-93 to TM-97 of the security model | - | - | The boundaries of sprints 13.1 to 13.3 (the organization scope, one identity for one account, accounts that administer, the webhook of an organization, the totals by level) were prose sections of the model and paragraphs of the previous record, with tests named in sentences that `TestThreatModelTraceability` does not read: a renamed or deleted test would have left the claim standing. Five rows now hold them, with the code and with proofs that were opened for this record. No control was found missing. Medium (process): the largest change of the release was outside the mechanism that keeps the model honest |
| F-36 | wording | The section "Governance (sprint 13.3)" and the row TM-96 of the security model | - | - | Two statements did not match the code. The model said that the level of a refusal "is in the operator's log and in M10, not in the answer": the answer carries `X-Pandokos-Limit-Level` at every level (ADR 0092, the limits guide, `gateway.TestRefusalOfEachLevel`); what a refusal by the platform's ceiling leaves out is the limit, the remaining amount and the currency, which is what protects the siblings. And the previous record named "the egress cases of the delivery tests (T-1571)" for the webhook of an organization: `outbox.TestOrganizationDelivery` has no egress case and lists its receiver as a private host; the guard at delivery is the one of the deliverer that tenants' destinations use, which the worker hands to the organization's relay (`cmd/pandokos/serve_worker.go`, read) and `outbox.TestDeliver` proves. TM-96 names it. Low |
| F-37 | wording | The rows TB-13, TM-74, TM-77, TM-78, TM-79 and TM-86 of the security model | - | - | Six rows still described the silo and the move of v0.4, whose unit was the tenant: an import "refused for an existing tenant", a cell "pinned to another tenant", a `release` that "destroys a tenant", a start refused when the database "holds another tenant". Since sprint 13.4 the pin names an organization, the bundle is an organization with all its tenants, and the guards check the organization's identifier and name, its tenants against the manifest, and every table with a tenant or an organization column. The controls are there and their proofs assert them; the rows now say what they do. Low |
| F-38 | wording | The rows TM-78 and TM-92 of the security model | - | - | Two rows named less than what shows them. TM-78 promises a canary scan; its proof in v0.4 (`tenantmove.TestRewrap`) scanned the bundle and the report for both key-encryption keys, and its successor `move.TestOrganizationRewrap` does not. The scan exists in `move.TestOrganizationRewrapChecksTheSecrets` (both cells' keys, the bundle and the report, and a refused re-wrap that leaves the bundle as it was) and in `cells.TestMoveCanary`; both are named. TM-92 named `signin.TestEgress` alone: the refusal of a literal private address at registration is `signin.TestPutSigninProvider`, and the one outage redirect for every failure of a start is `signin.TestOrganizationRefusals`; both are named. "Registration contacts nothing" is shown only by a registration of an unreachable listed host that answers 200, not by an assertion of its own. Low |
| F-39 | deferred | The rows TB-13 and TM-86 of the security model; `move.TestBundleFileDigests` | sprint 10.2 | the maintainer, 2026-12-18 | F-30 (the manifest of a move bundle is not authenticated) is still open, and what it exposes grew with the unit of the move: the bundle of an organization carries its service accounts and their key hashes, its users with their password hashes and roles, its issuers and mappings, and its sign-in provider with the rules that give roles. Whoever can write the bundle between `export` and `import` can add an administrator of the organization, or point its sign-in at another provider, and change the digests to match; these are record files, so `release` finds the difference when it compares them with the source's rows, after the import. The receipt that `release` needs is itself a file of the bundle. The custody of the bundle is the operator's, as for a backup that holds the same rows; the guide says so. Stays deferred with F-30, whose acceptance until sprint 10.2 (2026-12-10) was given for the bundle of a tenant. Medium |

Observations that are not findings:

- The rules of a sign-in provider that give roles in tenants are not under the escalation guard of the tenants'
  memberships. Only a holder of the organization's administration writes the provider, and that role may set those
  memberships directly; a membership given by a rule is audited in the tenant's log. This was decided with the
  design of sprint 13.4 and is the residual ADR 0096 states.
- The store remembers that a tenant belongs to the pinned organization and never that it does not; an answer inside a
  transaction that may roll back is not remembered. The cache cannot go stale because a tenant never changes or leaves
  its organization (a trigger of migration `0021`).
- `rewrap` and `import` check the files of a bundle and then read them again; a change between the two is inside the
  custody F-30 already describes.
- The separation of key domains by purpose (`vault.TestKeyDomains`: an organization's secret sealed for one purpose
  does not open for another, nor for another organization or version) is proved and is in no row of its own; TM-90
  rests on it.
- The destruction of an organization's keys in the key service goes by the names recorded for that organization and
  refuses a name outside the prefix; the installation's key cannot be named by it
  (`vault.TestOrganizationTransitErasure`, `transit.TestOrganizationKeysDouble`).
- The new workflow `dependabot-tidy.yml` runs only for pull requests of Dependabot from the repository itself, with
  `contents: read` and actions pinned to commits, and pushes the result of `go mod tidy` in `test/sdk` with a token
  of its own (a Dependabot secret). That token can push to a branch of a pull request: its scope in the repository
  settings was not read.

## Status of every identifier

Every identifier of the [security model](security-model.md) has one row. The status is after this review. A row with
no note was not changed by the range except for the paths of its code (point 2 of the method).

| ID | Status | Note |
|---|---|---|
| TB-1 | proved | a platform or organization account is refused here (TM-95) |
| TB-2 | proved; residual accepted | F-20 (the scraper's key reads more than metrics on this listener) stays deferred to sprint 10.2; the listener now also takes tokens of accounts that administer (TM-95) |
| TB-3 | proved | the store's entry points check the pin of an organization (TM-88) and bind a tenant in an organization's transaction only after the database answered (TM-93) |
| TB-4 | proved; residual accepted | as in December; with a key per organization the token of the administration and the worker also creates and destroys keys under one prefix (TM-89) |
| TB-5 | proved |  |
| TB-6 | proved; residual accepted | as in December; issuers now belong to a level (TM-94) |
| TB-7 | proved; residual accepted | out of scope (issue #33) |
| TB-8 | proved |  |
| TB-9 | proved |  |
| TB-10 | proved |  |
| TB-11 | proved |  |
| TB-12 | proved |  |
| TB-13 | proved (wording corrected); residual accepted | F-37: the unit is the organization; residual F-30, restated by F-39, deferred to sprint 10.2 |
| TS-1 | proved |  |
| TS-2 | proved |  |
| TS-3 | proved; residual accepted | F-18: the Compose reference follows a moving minor tag |
| TM-01 | proved |  |
| TM-02 | proved |  |
| TM-03 | proved |  |
| TM-04 | proved |  |
| TM-05 | proved |  |
| TM-06 | proved |  |
| TM-07 | proved |  |
| TM-08 | proved |  |
| TM-09 | proved; residual accepted | a known username can be locked out |
| TM-10 | proved |  |
| TM-11 | proved |  |
| TM-12 | proved |  |
| TM-13 | proved |  |
| TM-14 | proved |  |
| TM-15 | proved |  |
| TM-16 | proved |  |
| TM-17 | proved |  |
| TM-18 | proved |  |
| TM-19 | proved; residual accepted | documented; the audit log keeps the host only |
| TM-20 | proved |  |
| TM-21 | proved |  |
| TM-22 | proved |  |
| TM-23 | proved |  |
| TM-24 | proved; residual accepted | the token leaks: bounded by the policy and by its short life |
| TM-25 | proved |  |
| TM-26 | proved; residual accepted | a backup older than the rotation |
| TM-27 | proved |  |
| TM-28 | proved |  |
| TM-29 | proved |  |
| TM-30 | proved; residual accepted | the residual path and the pending-password gap, sprint 10.2 |
| TM-31 | proved |  |
| TM-32 | proved |  |
| TM-33 | proved |  |
| TM-34 | proved |  |
| TM-35 | proved |  |
| TM-36 | proved |  |
| TM-37 | proved |  |
| TM-38 | proved |  |
| TM-39 | proved |  |
| TM-40 | proved |  |
| TM-41 | proved |  |
| TM-42 | proved |  |
| TM-43 | proved |  |
| TM-44 | proved |  |
| TM-45 | proved |  |
| TM-46 | proved; residual accepted | as in December (ADR 0078); the ceilings of an organization and of the platform count in the same store (ADR 0092) |
| TM-47 | proved; residual accepted | as TM-46 |
| TM-48 | proved |  |
| TM-49 | proved |  |
| TM-50 | proved; residual accepted | the owner role can rewrite a chain; the chain shows it |
| TM-51 | proved | supply chain below |
| TM-52 | proved |  |
| TM-53 | proved |  |
| TM-54 | proved |  |
| TM-55 | proved |  |
| TM-56 | proved |  |
| TM-57 | proved |  |
| TM-58 | proved |  |
| TM-59 | proved |  |
| TM-60 | proved |  |
| TM-61 | proved; residual accepted | as in December (ADR 0078) |
| TM-62 | proved |  |
| TM-63 | proved |  |
| TM-64 | proved |  |
| TM-65 | proved; residual accepted | as in December (ADR 0078) |
| TM-66 | proved |  |
| TM-67 | proved |  |
| TM-68 | proved |  |
| TM-69 | proved |  |
| TM-70 | proved |  |
| TM-71 | proved |  |
| TM-72 | proved |  |
| TM-73 | proved |  |
| TM-74 | proved (wording corrected) | F-37: organizations and tenants outside the pin; the pin itself is TM-88 |
| TM-75 | proved |  |
| TM-76 | proved | proofs renamed with the package (`move`, `main.TestOrganizationMoveCommand`); opened |
| TM-77 | proved (wording corrected) | F-37: the guards of `release` are the organization's; F-33 is about its `--destroy-transit-key` |
| TM-78 | proved (wording corrected) | F-37, F-38: what the re-wrap opens; the proof that scans for both cells' keys is named |
| TM-79 | proved (wording corrected) | F-37 |
| TM-80 | proved |  |
| TM-81 | proved |  |
| TM-82 | proved |  |
| TM-83 | proved |  |
| TM-84 | proved |  |
| TM-85 | proved |  |
| TM-86 | proved (wording corrected); residual accepted | F-37; F-39: the bundle now carries the organization's accounts and sign-in provider; residual F-30, deferred to sprint 10.2 |
| TM-87 | proved | as in December; residuals rest on ADR 0081 |
| TM-88 | proved | control and proofs opened: the pin is checked below every caller, and only positive answers are remembered, which is sound because a tenant never changes organization (a trigger of migration 0021) |
| TM-89 | proved; residual accepted | control, policy files and proofs opened; F-33: one prefix shared by two cells or installations; the residual (the token can create, configure and delete every key under the prefix) is stated by ADR 0097, accepted on 2026-12-18 |
| TM-90 | fixed | F-34: the recovery of a lost key-encryption key now disables and reports the sign-in provider it can no longer open; the control and `signin.TestSigninCanary` opened |
| TM-91 | proved | control and proof opened |
| TM-92 | proved (wording corrected) | F-38: two proofs that existed are named; no test asserts directly that registration contacts nothing |
| TM-93 | proved | new row: the organization scope (sprint 13.1 and the routes of 13.2 and 13.3); the residual (a `409` can reveal a tenant name) is stated by ADR 0089, accepted on 2026-12-18 |
| TM-94 | proved; residual accepted | new row: one identity, one account (sprint 13.2); legacy platform issuers until v1.0.0: ADR 0091, accepted on 2026-12-18 |
| TM-95 | proved; residual accepted | new row: accounts that administer (sprint 13.2); a stolen token acts until it expires: ADR 0091, accepted on 2026-12-18 |
| TM-96 | proved | new row: the webhook of an organization (sprint 13.3); F-36: the egress at delivery is the shared deliverer's, `outbox.TestDeliver` |
| TM-97 | proved | new row: totals by level and the refusal of the platform's ceiling (sprint 13.3); F-36 |

Of the five identifiers that sprint 13.4 added (TM-88 to TM-92): three were proved as written, one had proofs named
that it lacked (TM-92) and one has a gap of the recovery procedure that is fixed (TM-90). TM-93 to TM-97 are new rows
for sprints 13.1 to 13.3. Of the older rows, TB-13, TM-74, TM-77, TM-78, TM-79 and TM-86 had their wording corrected.

## Residual exposures

The lists of the [November](threat-model-review-2026-11.md#residual-exposures) and
[December](threat-model-review-2026-12.md#residual-exposures) records hold and are not repeated here; one row of
December is restated. The exposures that epic 13 brings are below. Those that an ADR of the epic states are accepted
with it: the maintainer accepted ADR 0088 to 0097 for release v0.5.0 on 2026-12-18 (their status lines, on the branch
that closes the epic). The last two rows are not accepted: they are this review's proposals.

| Exposure | Where | Accepted by the maintainer |
|---|---|---|
| Tenant names are unique in the installation: a `409` on a name can reveal that another organization uses it | TM-93 | 2026-12-18 (ADR 0089) |
| An organization's key in the database is wrapped by the installation's key unless the installation gives each organization a key in the key service: without it one key service token opens every organization's keys | TB-4, TM-89 | 2026-12-18 (ADR 0090, ADR 0097) |
| Legacy platform issuers still read a tenant claim, until v1.0.0 | TM-94 | 2026-12-18 (ADR 0091) |
| A stolen bearer token of an account that administers acts until it expires; no single token is revoked | TM-95 | 2026-12-18 (ADR 0091) |
| The cost of each organization is data of the platform's auditors | TM-97 | 2026-12-18 (ADR 0093) |
| While gateways of v0.4.1 and v0.5 run together, the per-minute and concurrency ceilings of the platform can admit up to twice their value | TM-46, TM-47 | 2026-12-18 (ADR 0092) |
| An event of an organization skipped after its last attempt is not delivered; the export has it | TM-96 | 2026-12-18 (ADR 0094) |
| The address of an organization's webhook is readable by the holders of `organization_event:read` | TM-96 | 2026-12-18 (ADR 0094) |
| An organization's administrator chooses where its people authenticate, and that provider decides who they are, within the roles its rules may give; discovery says that an organization has a provider | TM-90 to TM-92 | 2026-12-18 (ADR 0096) |
| The key service token of the administration and the worker can create, configure and delete every key under the prefix of the organization keys: whoever holds it can destroy the keys of every organization, which only a snapshot of the key service repairs | TM-89 | 2026-12-18 (ADR 0097) |
| A key in the key service that no row uses any more is listed and not destroyed | TM-89 | 2026-12-18 (ADR 0097) |
| The manifest of a move bundle is not authenticated (F-30) | TB-13, TM-86 | 2026-12-10, until sprint 10.2, for the bundle of a tenant; restated by F-39 for the bundle of an organization: 2026-12-18, until sprint 10.2 |
| Two cells or installations that share a key service, mount and prefix share the key of an organization; destroying it at one destroys it for the other (F-33) | TM-89, TM-77 | 2026-12-18, until sprint 10.2 |

Carried forward, not accepted here: forbidding every link-local address for every class (O-3) and a fuzzing service
that reports privately (O-4) are for the assessment of sprint 10.2, as before.

## Supply chain

What the project states about its supply chain, read against the reviewed tree for what the range changed. The files
read are `go.mod`, the `Dockerfile`, the workflows other than the release's, the three policy files of
`deploy/transit` and the differences of the chart and of the Compose references since v0.4.1.

| Stated control | What the tree does | Result |
|---|---|---|
| Few direct dependencies, each justified | No new module, direct or indirect, since the review of v0.4.0. Moved: `go.opentelemetry.io/proto/otlp` 1.11.1 to 1.12.0, `golang.org/x/crypto` 0.59.0 to 0.61.0, `golang.org/x/net` 0.63.0 to 0.64.0, `golang.org/x/sys` 0.50.0 to 0.51.0, `golang.org/x/text` 0.44.0 to 0.45.0 and the two `genproto` modules; `go.sum` changed for those lines only | holds |
| Versions pinned with checksums; updates by reviewed pull requests | Every move above is a pull request of Dependabot; so are the images of the test and reference directories that moved (Valkey, Traefik, Keycloak, the collector, Prometheus, Grafana) and the SDKs of `test/sdk` | holds; `repo.TestDependabotCoverage` and `repo.TestEverythingPinned` pass |
| The build image | `golang:1.27.5-bookworm` by digest (1.27.4 at the review of v0.4.0; released in v0.4.1); the runtime image is unchanged | holds |
| Known vulnerabilities | `make vuln` (govulncheck 1.9.0 with the release toolchain, Go 1.27.5, tests included) on the reviewed tree with this review's changes, for the module and for `test/sdk`: no vulnerabilities found, on 2026-12-18 | holds on that day; the nightly check repeats it |
| Actions pinned to commits, minimal permissions | The one new workflow, `dependabot-tidy.yml`, uses `actions/checkout` and `actions/setup-go` by commit, with `contents: read`; the changed steps of `ci.yml` and `scheduled.yml` (the paths of epic 14, the order of the migrations per owner, the next binary of the upgrade suite) add no action | holds; `repo.TestActionsPinned` passes |
| The key service policies | Three files in `deploy/transit`: the gateway's decrypts only; the two of the organization keys name the paths under the prefix and nothing of the installation's key. `transit.TestOrganizationPolicyFilesAreTheDoublesPaths` holds the files to the paths the test double enforces | holds |
| The chart | Since v0.4.1: an optional `HorizontalPodAutoscaler` for the gateway (split topology only, refused without a target and a resource request) and a value that requests a client certificate at the administration listener. No new image, no Secret rendered | read as a difference; the chart suite was not run here |
| The release pipeline | `release.yml` was not touched in the range; the rows of the earlier records hold | holds; not re-run here |

The repository settings (the rulesets, Dependabot security updates, secret scanning, the scope of the token that
`dependabot-tidy.yml` uses) were not read for this record; the nightly `settings` job checks the rulesets.

## Restore drill in force

The drill in force is still the [record of December 2026](../operations/restore-drill-2026-12.md), run on 2026-12-01
on the tree of sprint 8.1. This release relies on it and did not run the drill again: the procedure has no new step,
and the `drill` job on the release commit is the check of the release. What the record does not cover of this
release: no case restores an installation that keeps a key per organization in the key service (the snapshot of the
key service and the database must then be of the same moment, as the external key guide says), none restores a silo
cell of an organization, and the cases of a lost key (K4, S4) were run before F-34 (the change of the script is exercised by
`vault.TestLostKeyRecovery`, not by a drill).

## Results of the checks

On the reviewed tree with the documents of the epic's close and this review's changes. No container runtime was
available where the review ran: the database was a local PostgreSQL 16.15 server with the repository's roles and TLS,
not the image of `test/db`, and the counter store was a Redis 7.0 server with TLS and the repository's access list in
place of the Valkey of `test/valkey`.

- `go test ./...` (the default build tags): every package passed, 77 with tests, among them `cmd/pandokos`, the
  packages of `internal/kernel` and of `internal/modules/llmgateway`, `test/cells`, `test/e2e`, `test/governance`,
  `test/isolation`, `test/replicas`, `test/signin`, `test/topology`, `test/transit` (against the test double of the
  key service) and `test/repo`. Tests that skip for want of an environment were not counted.
- `vault.TestLostKeyRecovery`: failed against the script without the change of F-34 ("the sign-in provider of the
  organization whose key was lost is still enabled"), passes with it.
- `go vet` on the changed packages and `make secrets`: clean.
- Not run here: `go test -race`, the linter, and every suite behind a build tag (below).

## Not reviewed

- Any independent review: this one is by the maintainers. Sprint 10.2 is the independent assessment.
- The suites behind a build tag that need containers or a cluster were not run for this record: compose, kind and
  the chart, identity providers (`test/idp`, with the sign-in of an organization through Keycloak and authentik), upgrade (from
  v0.4.1, with the conversion of sprint 13.2 and the mixed gateways of sprint 13.3), container, browser (the
  sign-in page), the drill, and the organization keys against a real OpenBao or Vault (`test/transit` ran against
  the double only). CI runs them on the release pull request.
- The counter store's scripts ran against Redis 7.0, not against a supported Valkey.
- F-33 was read in the code and not reproduced: no test moves an organization between two cells that share a key
  service with `organization_keys`.
- Each test was read against its row, not run against a mutant, except `vault.TestLostKeyRecovery`.
- Epic 14 as a refactoring: the review compared the rows and ran the suites; it did not read the moved packages line
  by line for a change of behaviour. The import rule between kernel and module is held by its own tests.
- The conversion of v0.4 registrations (`pandokos upgrade complete`, the mirror of v0.4 issuers, the split of
  users): the previous record names its tests; they were not opened here.
- The console and the sign-in page beyond the handlers: no browser test was read.
- The administration API of the module (`gwadmin`) for the routes of sprint 13.3 beyond the cross-organization
  test and the tests named in TM-97; the counters of an organization in the shared store (the scripts of sprint 13.3)
  beyond `gateway.TestRefusalOfEachLevel`.
- The dependencies' own code, the key services' enforcement of the policy language, and the identity providers.
- Timing side channels, and cryptographic code beyond its tests.
- The repository settings and the Actions settings: not read since November.
