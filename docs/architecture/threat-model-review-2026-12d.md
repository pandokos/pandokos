# Threat model review, December 2026, release v0.7.0

- Date: 2026-12-24
- Reviewed commit: `29707fd52c6c36a4793198438700e0b12b95b56a`
- Closing commit: `29707fd52c6c36a4793198438700e0b12b95b56a`
- Reviewed by: two automated reviewers working for the maintainers, with no independent reviewer. They read the code of epic 16 and of the smaller changes after the last review, opened the tests named as proofs and reproduced what they suspected with throwaway tests. The independent assessment is sprint 10.2 and takes this record and the records of [November](threat-model-review-2026-11.md), [December](threat-model-review-2026-12.md), [December, v0.5.0](threat-model-review-2026-12b.md) and [December, v0.6.0](threat-model-review-2026-12c.md) as its map.
- Risk: high. Epic 16 makes Pandokos hold personal values: it receives texts in clear, sends them to a second container, seals values in a vault that two roles open, changes the body of model calls and of their answers, returns values to callers, and opens a new way out to an address that a tenant chooses. The reviewers share the blind spots of the authors, and the suites that need a container, a cluster or two releases were read, not run, for this record.

This is the release review that the [security model](security-model.md) and the release steps of
[CONTRIBUTING.md](../../CONTRIBUTING.md#releasing) require of v0.7.0, the fourth record of December 2026. It covers
everything merged after the [review of v0.6.0](threat-model-review-2026-12c.md): the module `pseudonymization`
([epic 16](../history/epic-16-pseudonymization/README.md), ADR
[0102](../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md) to
[0107](../adr/0107-the-canary-of-personal-values-and-the-vault-in-the-export.md)), the recognizer and its image, the
protection of model calls inside the gateway, the export of their text, and the smaller changes of the range, the last
of which restores a token that a model writes without its brackets
([#237](https://github.com/pandokos/pandokos/pull/237)). It states the status of every identifier of the model, the
findings F-46 to F-56, the residual exposures, the supply chain, the restore drill in force and what was not reviewed.

The review read the branch of the release at `f73c296`, which differs from the reviewed commit `29707fd` of `main` only
by documents. The review changed no code of the product, so the closing commit is the reviewed one. The release pull
request also holds what closes F-47 to F-50 and F-56, made after the review on the same day: a change of migration
`0044`, which was not released, the preflight of an organization move, the script `deploy/postgres/recover-lost-kek.sql`,
and cases added to tests. **Those changes were made after the review, by separate work.** The reviewer of the first part
then read them once: F-47 to F-51 are closed with no new defect, and one sentence of the guide on F-46 was corrected. The
sentences that close F-52, F-54 and F-55, and the test of F-56, were not read again by a reviewer.

**Outcome.** No finding is high or medium. No path was found by which a tenant reaches the vault of another, a stored
value is returned to an account that may not restore, or a protected call reaches a provider in clear after a failure.
Eleven findings are low: five are fixed or have a test added (F-47 to F-50, F-56), four are
texts that said more or less than the code (F-51, F-53, F-54, F-55), and two are residuals accepted for the release, to be
confirmed by the maintainer at the tag (F-46, F-52).

## Method

1. **The range.** `cdaf2c5..29707fd`: sprints 16.1 to 16.5, the close of epic 16 and #237. The rows of the model were
   compared with it: only those named in the status table with a note are touched by it.
2. **Two parts.** One reviewer took the recognizer (container, contract, client, Compose, chart, supply chain of image
   and model), the vault by scope, the direct API and its permissions, the audit of restorations, the export of values,
   tenant deletion, organization move, backup, restore and the lost-key script, migrations `0039` to `0044`, the two
   releases side by side, row-level security and grants, and the changed dependencies. The other took detection and
   policies (tenant expressions and their cost, bindings, the permission to weaken), protection inside the gateway
   (the tables of the two families, the port, failures, headers, restoring of whole answers and streams, tokens
   without brackets), reports, usage records, logs, metrics and traces, and the export of text over OTLP.
3. **What is decided is not a finding.** The epic's record, ADR 0102 to 0107 and the "As built" sections of the sprints
   were read first. A known limit or a decision written there is not a finding unless the text is false. All six ADR
   and the decisions listed there were accepted by the maintainer on 2026-12-24.
4. **From the threat to the control to the test.** The model had prose about the recognizer, the vault and protected
   calls and no identifier. For each threat the control was located in the code first, then the test that shows it.
   Each of the proofs named in TB-16 to TB-19 and TM-115 to TM-151 was opened: the function, its cases and what it
   asserts. All were kept; none was dropped or replaced.
5. **Looking for defects**, by subject: isolation of tenants; what leaves in clear without being documented; a refusal
   on every failure (recognizer, vault, policy, key service, panic, time); unknown members and new types; headers and
   beta features; other models answering; restoring across calls, accounts and tenants; text that makes a model repeat
   tokens; values in logs, metrics, traces, usage and audit; server-side request forgery, redirects and names that
   change their answer in the export; sealed headers; one tenant slowing others; erasure, retention, deletion, move,
   restore and the loss of a key; the upgrade beside v0.6.
6. **What was suspected was reproduced** when that was quick, by throwaway tests in separate working trees that were
   removed afterwards, against the test database, with Go 1.27.5 and two CPUs: F-46, F-47, F-49 (that the control holds),
   F-50, F-52 and F-55. F-48, F-51, F-53 and F-54 were read, not reproduced. One e-mail address was sent through the
   protection of the gateway in 25 written forms (plain, in JSON to four levels, escaped, as a key, in broken JSON): all
   were protected but the percent-encoded one, which the guide states.
7. **Statuses** have the meanings of the earlier records.

What this method does not give: `TestThreatModelTraceability` holds a proof to exist and to be unique, not to assert the
row; opening a test is a reading, not a run against a mutant. It is not a penetration test, and it is not independent.

## Findings

Decisions are `fixed`, `test added`, `wording`, `accepted`, `deferred` or `maintainer action`, as before. Separate work
after the review, on the same day, closed F-47 to F-51 and F-53 to F-56 in the code, the tests and the guides. The
reviewer of the first part read what closes F-47 to F-51 and found it right; the rest was not read again. The rows of
the model are the reviewers' own. The maintainer accepted the decisions of the epic on 2026-12-24; the two residuals
that this review states for the first time (F-46, F-52) are accepted for the release and wait for the maintainer's
confirmation at the tag.

| Finding | Decision | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|
| F-46 | accepted | The row TM-124 of the security model, the guide of [pseudonymization](../operations/pseudonymization.md) and the description of the role `pseudonymization-user`, which now say it | - | accepted for the release on 2026-12-24, to be confirmed by the maintainer at the tag | An account that may only protect can confirm guessed values, in silence. The same value has the same token in a scope, so such an account sends guesses and reads from the tokens and from the count `known` which ones the scope holds. With `detect: known` nothing is created and no audit row is written. Reproduced: a service account with the role `pseudonymization-user` confirmed two of five guessed names, with no audit row and no new entry; its `restoreTexts` was refused. No stored value is returned. It follows from the decision that a value keeps its token (ADR 0103); the role was described as one that "reads no value back", which a reader takes for more. Low |
| F-47 | fixed | `pseudonymization.TestExportSettings`, `isolation.TestSchemaLint` | - | - | The worker role could select the sealed headers of a tenant's export destination. Migration `0041` grants the worker `SELECT` on the whole table of settings; `0044` added the sealed column and took it from the administration role only. The worker has no use for the headers and also reads the data keys, so the column grant was the only thing between that role and the credentials of a monitoring service. Reproduced with `has_column_privilege`. `0044` was not released: it now gives the worker the columns without the headers. Low |
| F-48 | fixed | `pseudonymization.TestGatewayGateOfTheImport` | - | - | An organization move brought a vault into a cell whose upgrade to schema 41 was not declared complete. The preflight counted only policies and bindings. A worker of v0.6 that may still run there cannot delete such a tenant: the deletion fails at the tenant's row and is tried again until the worker is upgraded. No value leaks; the deletion stalls and the import did not say why. Read, not reproduced. The preflight now counts the tables of the vault too. Low |
| F-49 | test added | `pseudonymization.TestRestore` | - | - | No test held that a restoration of the direct API returns nothing when its audit row cannot be written. The control holds: reproduced with a trigger that refuses the row, `restoreTexts` and `exportVaultValues` answered 500 with no value and `eraseValues` deleted nothing. A later change that recorded after the transaction would have passed every test. Low |
| F-50 | fixed | `pseudonymization.TestRecoveryKeepsWhatIsNotLost` | - | - | The lost-key script could link one entry twice to a person, where the product never does: a person with two declared names that share a word, whose other words were sealed under the lost key. Reproduced. Describe, protect, register and erase of the person all worked afterwards and the tokens were right, so the state was untidy, not harmful. The script now moves one link for each entry. Low |
| F-51 | wording | `docs/operations/database.md` (the schema after migrations `0039` and `0041` is 41) and the comments of `internal/kernel/admin/role_matrix_db_test.go` | - | - | Two sentences were not true. The guide of the database said that the schema after the two migrations is 40. The comments of the role matrix said that `pseudonymization-user` holds no permission that an operation of the administration API needs; it holds `pseudonymization:protect`. Low |
| F-52 | accepted | The row TM-140 of the security model; ADR 0104 (D-34) and the table of limits of the [guide](../operations/pseudonymization.md), which now say "for each text of a protected call" | - | accepted for the release on 2026-12-24, to be confirmed by the maintainer at the tag | The cost of a tenant's expressions is bounded for each text of a protected call, not for the call, and nothing shares it among tenants. Reproduced: under a policy of 322 compiled instructions one call of eight texts, 894,000 characters in all, passed every bound and held one CPU of the gateway for 2.4 s; a single text took 0.3 s. Texts with backslashes are read up to three times. The bound for each text was a decision of sprint 16.4 (O-13); ADR 0104 and the guide still said "in a call", and nobody had stated the cost. The rate limits of the tenant and `protect_timeout` are the bounds. A bound on the sum, or a turn for each tenant as the recognizer has, is left to later work. Low |
| F-53 | wording | The row TM-135 of the security model and the list "Sent in clear" of [protected calls](../operations/protected-calls.md) | - | - | Members that hold a word of the protocol are forwarded as written and are not read: `service_tier`, `truncation` and, of a location, `country` and `timezone`, while `city` and `region` are protected. The list of what is sent in clear did not name them. Read. Low |
| F-54 | wording | The section "Protected model calls" and the row TM-141 of the security model | - | - | The model said "a token the caller typed comes back as typed". The code restores every token that the call issued, also where the caller typed the same token; only a token that the call did not issue comes back as written. Read; `psgateway.TestOnlyIssued` and `psgateway.TestSessionsDoNotShare` hold the half that was true. Low |
| F-55 | wording | The row TM-143 of the security model and [protected calls](../operations/protected-calls.md) | - | - | A value restored into JSON that stands inside prose (a fenced block, or after words) is not escaped: a value with a quote breaks that JSON, and one with `","k":"v` adds a member for a caller that parses the block. Reproduced. An answer that is only a document, and the arguments of a tool, are restored as JSON. It is the design of sprint 16.4 and the value is the caller's own, so no boundary is crossed; no operator's document said it. Low |
| F-56 | test added | `gateway.TestEncodedAnswerOfAProtectedCall` | - | - | No test held that an encoded answer (`Content-Encoding`) of a provider on a protected call is refused with `restoration_failed` and not passed on unrestored or half read. The control was found by reading `internal/modules/llmgateway/gateway/restore.go`. Low |

Observations that are not findings:

- **The proofs were all kept.** Seventy of the tests named in the new rows were opened again one by one for this
  record, among them all those that had first been kept from their name and their header comment only. None had to be
  dropped or replaced.
- **Prompt injection gains nothing from restoring.** A model can only say tokens that the call issued, whose values
  the caller sent in the same request. Tools that the provider runs see tokens.
- **A provider's error body passes as it came**, with tokens and never with values. It is not parsed, logged or
  exported.
- **The gateway has no retry to another provider and no failover.** The transport sends the same protected body again
  at most. A call that lets other models answer (`fallbacks`, `models`) is never exempt.
- **The declared documents of policies** (`psdeclare`) go through the same operations of the API, so the permission to
  weaken is asked there too.
- **The labels of the module's metrics** are words of closed lists: operation, outcome, kind, stage, state, code,
  reason. No label holds a token, a scope or a name that a tenant chose.
- **The memory of the recognizer's answers** is one of 64 MiB for all tenants, under keys of each tenant. A tenant with
  many new texts pushes out the entries of others, whose long histories are then asked again. It is written in TM-150.

## Status of every identifier

Every identifier of the [security model](security-model.md) has one row. A row with no note was not changed by the range
and was not opened again.

| ID | Status | Note |
|---|---|---|
| TB-1 | proved |  |
| TB-2 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-3 | proved |  |
| TB-4 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-5 | proved | the guard gained the transport of the recognizer (TB-16) and carries the export of text (TB-19); the provider path is unchanged but for the protected body (TB-18) |
| TB-6 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-7 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-8 | proved |  |
| TB-9 | proved |  |
| TB-10 | proved |  |
| TB-11 | proved |  |
| TB-12 | proved |  |
| TB-13 | proved; residual accepted | the bundle now carries the vault and the policies: TM-132; not opened again otherwise; as in the record of v0.6.0 |
| TB-14 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-15 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TB-16 | proved; residual accepted | new row; plain `http` on loopback and on the container network with no authentication is the decision of ADR 0102, accepted on 2026-12-24 |
| TB-17 | test added; residual accepted | new row; F-49: the case of an audit row that cannot be written, added after the review; values in clear on the listener are protected by TLS alone (ADR 0103) |
| TB-18 | proved; residual accepted | new row; what leaves in clear by design is listed in the guide (ADR 0105); F-53 added the words of the protocol to that list |
| TB-19 | proved; residual accepted | new row; behind an operator's proxy the guard does not see the final address, as for TB-14 (ADR 0106) |
| TS-1 | proved |  |
| TS-2 | proved |  |
| TS-3 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-01 | proved |  |
| TM-02 | proved |  |
| TM-03 | proved |  |
| TM-04 | proved |  |
| TM-05 | proved |  |
| TM-06 | proved |  |
| TM-07 | proved |  |
| TM-08 | proved |  |
| TM-09 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-10 | proved |  |
| TM-11 | proved |  |
| TM-12 | proved |  |
| TM-13 | proved |  |
| TM-14 | proved |  |
| TM-15 | proved |  |
| TM-16 | proved | `events.webhook.private_hosts` now opens its hosts to the export of text too: TM-147 |
| TM-17 | proved |  |
| TM-18 | proved |  |
| TM-19 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-20 | proved |  |
| TM-21 | proved |  |
| TM-22 | proved |  |
| TM-23 | proved |  |
| TM-24 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-25 | proved |  |
| TM-26 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-27 | proved |  |
| TM-28 | proved |  |
| TM-29 | proved |  |
| TM-30 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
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
| TM-46 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-47 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-48 | proved |  |
| TM-49 | proved |  |
| TM-50 | proved; residual accepted | not changed by the range; as in the record of v0.6.0. The module adds audit rows of restorations: TM-125, TM-144 |
| TM-51 | proved | the range adds a second image with a model: TM-118; the Go dependencies that changed are in "Supply chain" |
| TM-52 | proved |  |
| TM-53 | proved |  |
| TM-54 | proved |  |
| TM-55 | proved |  |
| TM-56 | proved |  |
| TM-57 | proved |  |
| TM-58 | proved |  |
| TM-59 | proved |  |
| TM-60 | proved |  |
| TM-61 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-62 | proved |  |
| TM-63 | proved |  |
| TM-64 | proved |  |
| TM-65 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-66 | proved |  |
| TM-67 | proved |  |
| TM-68 | proved |  |
| TM-69 | proved |  |
| TM-70 | proved |  |
| TM-71 | proved |  |
| TM-72 | proved |  |
| TM-73 | proved |  |
| TM-74 | proved |  |
| TM-75 | proved |  |
| TM-76 | proved |  |
| TM-77 | proved |  |
| TM-78 | proved |  |
| TM-79 | proved |  |
| TM-80 | proved |  |
| TM-81 | proved |  |
| TM-82 | proved |  |
| TM-83 | proved |  |
| TM-84 | proved |  |
| TM-85 | proved |  |
| TM-86 | proved; residual accepted | as TB-13; for the vault see TM-132 |
| TM-87 | proved |  |
| TM-88 | proved |  |
| TM-89 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-90 | proved | for the vault and the policies after a lost key see TM-133 |
| TM-91 | proved |  |
| TM-92 | proved |  |
| TM-93 | proved |  |
| TM-94 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-95 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-96 | proved |  |
| TM-97 | proved |  |
| TM-98 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-99 | proved |  |
| TM-100 | proved |  |
| TM-101 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-102 | proved |  |
| TM-103 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-104 | proved |  |
| TM-105 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-106 | proved |  |
| TM-107 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-108 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-109 | proved |  |
| TM-110 | proved |  |
| TM-111 | proved; residual accepted | not changed by the range; as in the record of v0.6.0 |
| TM-112 | proved | as closed in the record of v0.6.0; not changed by the range |
| TM-113 | proved |  |
| TM-114 | proved |  |
| TM-115 | proved; residual accepted | new row; the residual is stated by ADR 0102 |
| TM-116 | proved; residual accepted | new row; the residual is stated by ADR 0102 |
| TM-117 | proved | new row; the container tests were read, not run here |
| TM-118 | proved | new row; the arm64 image and a real run of the release job were not tried, and the row says so |
| TM-119 | proved; residual accepted | new row; one recognizer for every tenant (ADR 0102) |
| TM-120 | proved; residual accepted | new row; the residual is stated by ADR 0103 |
| TM-121 | proved | new row |
| TM-122 | fixed | new row; F-47: the worker could select the sealed headers of the export; fixed after the review |
| TM-123 | proved | new row; a comment of the role matrix said less than the role holds: F-51 |
| TM-124 | proved; residual accepted | new row; F-46: an account that may protect can confirm a guessed value; accepted for the release |
| TM-125 | test added; residual accepted | new row; F-49; the residual is the row written for values nobody received |
| TM-126 | proved | new row |
| TM-127 | proved | new row |
| TM-128 | proved; residual accepted | new row; a caller can fill a scope of its own tenant (ADR 0103) |
| TM-129 | proved; residual accepted | new row; erasure is not cryptographic (ADR 0103) |
| TM-130 | proved; residual accepted | new row; the files of an export hold values in clear (ADR 0107) |
| TM-131 | proved; residual accepted | new row; backups made before a deletion (ADR 0103) |
| TM-132 | fixed | new row; F-48: a bundle with a vault passed into a cell whose upgrade to schema 41 was not declared complete; fixed after the review |
| TM-133 | fixed; residual accepted | new row; F-50: the lost-key script could link one entry twice to a person; fixed after the review. A restore brings back what was erased after the backup (stated in the guides) |
| TM-134 | proved | new row; `upgrade.TestUpgradeToTheVault` and `upgrade.TestPersonalCanaryAcrossVersions` were read, and run in CI (`upgrade`) |
| TM-135 | proved (wording corrected); residual accepted | new row; F-53: the words of the protocol leave as written, now stated |
| TM-136 | proved | new row |
| TM-137 | proved | new row |
| TM-138 | proved; residual accepted | new row; an exemption trusts what the table knows of a provider's other models (ADR 0105) |
| TM-139 | proved | new row |
| TM-140 | proved (wording corrected); residual accepted | new row; F-52: the bound is of each text in a protected call and has no share for each tenant; accepted for the release |
| TM-141 | proved (wording corrected) | new row; F-54 |
| TM-142 | proved | new row; the newest change of the range (#237) |
| TM-143 | proved (wording corrected); residual accepted | new row; F-55: JSON inside prose is restored as prose |
| TM-144 | proved; residual accepted | new row; a stream is delivered before its audit row, and a process killed in a stream writes none (ADR 0105) |
| TM-145 | proved | new row |
| TM-146 | proved; residual accepted | new row; what a policy does not look for is in the export as the provider had it (ADR 0106) |
| TM-147 | proved; residual accepted | new row; as TB-19 |
| TM-148 | proved | new row; `psexport.TestEachTenantToItsOwn` holds the headers of each tenant to its own destination |
| TM-149 | proved; residual accepted | new row; several destinations that hang slow the export of all tenants (ADR 0106) |
| TM-150 | proved | new row; one memory of the recognizer's answers serves all tenants: a residual stated by this review, in the row, and not accepted separately |
| TM-151 | test added | new row; F-56: no test held the refusal of an encoded answer on a protected call |

## Residual exposures

The lists of the four earlier records hold and are not repeated. The exposures below come with epic 16; those that an
ADR states are accepted with it: the maintainer accepted ADR 0102 to 0107 on 2026-12-24.

| Exposure | Where | Accepted by the maintainer |
|---|---|---|
| Pseudonymized data is still personal data; a name that neither the recognizer nor a list knows leaves in clear | TB-18, TM-116 | 2026-12-24 (ADR 0102, ADR 0104) |
| On loopback and on the container network the texts reach the recognizer in clear and it authenticates nobody | TB-16, TM-115 | 2026-12-24 (ADR 0102) |
| One recognizer serves every tenant | TM-119, TM-150 | 2026-12-24 (ADR 0102) |
| The administration and gateway processes open the vault; who holds the database and the key-encryption key reads everything | TM-120 | 2026-12-24 (ADR 0103) |
| A scope is not an access control inside a tenant | TM-124 | 2026-12-24 (ADR 0103) |
| An account that may protect can confirm a guessed value (F-46) | TM-124 | accepted for the release on 2026-12-24, to be confirmed by the maintainer at the tag |
| Erasure deletes rows and is not cryptographic; a restore brings back what was erased after the backup | TM-129, TM-131, TM-133 | 2026-12-24 (ADR 0103) |
| The files of an export of the vault hold values in clear | TM-130 | 2026-12-24 (ADR 0107) |
| Definitions of tools, identifiers, words of the protocol, readable reasoning and what is not marked leave in clear | TB-18, TM-135, TM-137 | 2026-12-24 (ADR 0105) |
| A stream is delivered before its audit row; a process killed in a stream writes none | TM-144 | 2026-12-24 (ADR 0105) |
| The expressions of a tenant cost the gateway up to about 3 s of one CPU for a call, with no share for each tenant (F-52) | TM-140 | accepted for the release on 2026-12-24, to be confirmed by the maintainer at the tag |
| The export of text carries what a policy does not look for; several destinations that hang slow the export of all tenants | TM-146, TM-149 | 2026-12-24 (ADR 0106) |
| Behind `upstream.proxy.url` the address of a collector is the proxy's to refuse | TB-19, TM-147 | 2026-12-24 (ADR 0106) |

## Supply chain

| Stated control | What the tree does | Result |
|---|---|---|
| Few direct dependencies, each justified | `go.mod` in the range: `valkey-go` 1.0.80 to 1.0.81, `golang.org/x/crypto` 0.61.0 to 0.62.0, `golang.org/x/net` 0.64.0 to 0.65.0 (indirect), and `golang.org/x/text` 0.45.0 becomes a direct dependency at the same version. No new module | holds |
| Known vulnerabilities | No vulnerability database was asked by this review about the changed modules or the new base images. The `vuln` job and the nightly run cover them | **not checked here** |
| The image of the recognizer and its model | Every base image by digest, every model file with its checksum, every Python package by hash and as a wheel; the built model is compared with `recognizer/model.lock`; no model file is in the repository (TM-118). The hashes of `recognizer/requirements.txt` were not compared with the package index | read; holds as far as read |
| The release pipeline | A job builds, signs and attests the second image and verifies signature, attestations, scan, platforms and the model digest before it publishes. It was read, never run; the arm64 image is built by CI and nobody has run it | read; **not run** |
| The Compose reference and the chart | The recognizer is an override of the Compose reference with no published port, and a sidecar of the chart bound to loopback, off by default | read; the suites were not run here |

## Restore drill in force

The [third record of December 2026](../operations/restore-drill-2026-12c.md), to be written after its run on the tree of
the release. The drill now holds a vault, policies and the settings of the export in every tenant of every case
(`drill.TestRestoreWithAVault`, `drill.TestBackupsHoldNoPersonalValue`). Until that record exists, the
[second record](../operations/restore-drill-2026-12b.md) of 2026-12-23 is the last run, and it holds nothing of the
vault.

## Results of the checks

- **The full suite is that of CI.** Its result on the commit of the release is on the
  [release page](../releases/v0.7.0.md), not read again here.
- The reviewers ran no full suite. They ran throwaway tests of their own, each once, against PostgreSQL and Valkey of
  the test setup, with Go 1.27.5 and two CPUs, with the results the findings give.
- `go test ./test/repo/` with this record, the test of F-56 and the drill record in place: everything passed, the
  traceability of the model and the rules of this record included.
- The tests of what closes F-47 to F-51 were run by the work that made it and again by the reviewer who read it.

## Not reviewed

- Any independent review. Sprint 10.2 is the independent assessment.
- **What closes F-52 and F-54 to F-56** (sentences of the guides and one test): written after the review, by separate
  work, and not read again by the reviewers.
- The suites that need a container, a cluster or the previous release were read, not run: `test/recognizer`,
  `test/compose`, `test/chart`, `test/drill`, `test/e2e`, `test/cells`, `test/upgrade`. The image of the recognizer was
  not built. No fuzz target was run. `test/wire` and `test/personal` were not run. `make budget` was not run.
- The measure and holdout files of the corpus of names, and so the coverage figures of the recognizer.
- No test was run against a mutant.
- F-48, F-51, F-53 and F-54 were read, not reproduced.
- Read briefly, after the findings were written, and with no defect found: the package `pattern` (the checks of tax
  code and IBAN), the allow list and the handling of addresses inside `detect`, the handlers of policies and bindings of
  `psadmin`, the plan of `psdeclare`, and the labels of the metrics. Not read: the rest of `detect` (`pipeline.go`,
  `known.go`), `jsontext`, the shapes and the splitting of `pattern`, the framing of event streams (`family/sse`), and
  the handlers of scopes, people and erasure of `psadmin` beyond what the first part read.
- How real models behave: which ones drop or change the brackets of a token, repeat tokens they were not given, or
  answer with JSON inside prose. Only recorded streams and the fake provider of the tests are exercised; the live
  measures are the epic's, not this review's.
- What a proxy of the operator refuses, for the collector of the export.
- Timing side channels, among them whether a known value and a new one take the same time in `protectTexts`; the
  dependencies' own code; the settings of the repository and of the Actions.
- The rows of the model with no note were not opened again.
