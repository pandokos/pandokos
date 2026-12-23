# Threat model review, December 2026, release v0.6.0

- Date: 2026-12-23
- Reviewed commit: `cdaf2c58d8c5f080ceb2fff66580c9890a980c4d`
- Closing commit: `cdaf2c58d8c5f080ceb2fff66580c9890a980c4d`
- Reviewed by: a Claude agent working for the maintainers, by reading the code of epic 15 and of the correction #202 and opening the tests named as proofs, for the review of release v0.6.0; no independent reviewer. The independent assessment is sprint 10.2 and takes this record and the records of [November](threat-model-review-2026-11.md), [December](threat-model-review-2026-12.md) and [December, v0.5.0](threat-model-review-2026-12b.md) as its map.
- Risk: high. Epic 15 stores credentials of external services, sends them to addresses that a tenant chooses, opens an entry that a browser reaches without a Pandokos credential, renews tokens on its own, and lets two levels above the tenant stop and destroy what a tenant holds. The reviewer shares the blind spots of the authors, and the suites that need a cluster, a real identity provider or two releases were read, not run, for this record.

This is the release review that the [security model](security-model.md) and the release steps of
[CONTRIBUTING.md](../../CONTRIBUTING.md#releasing) require of v0.6.0, the third record of December 2026. It covers
everything merged after the [review of v0.5.0](threat-model-review-2026-12b.md): the module `credential-broker`
([epic 15](../history/epic-15-credential-broker/README.md), ADR [0098](../adr/0098-connections-of-the-credential-broker.md)
to [0101](../adr/0101-records-export-and-oversight-of-connections.md)) and the two corrections for organizations of
[#202](https://github.com/pandokos/pandokos/pull/202). It states the status of every identifier of the model, the
findings F-40 to F-45, the residual exposures, the supply chain, the restore drill in force and what was not reviewed.

The review changed no code of the product, so the closing commit is the reviewed one. The release pull request also
holds what closes F-40 to F-44, made after the review on the same day. For F-40 and F-41: the script
`deploy/postgres/recover-lost-kek.sql`, the restore drill and their tests; and a change of the fake identity provider of
the tests (`test/fakeidp/grants.go`); none of that is in the binary. For F-42, F-43 and F-44, **code of the binary and a
migration**, `0037`, which the reviewed commit does not have: `internal/kernel/move`, the command `organization-move`,
the handler of brokered calls, one configuration key and the function that lists the connections of an application.

**Outcome.** No control of the module was found missing or bypassed. Two gaps had to be closed before the tag, by the
maintainer's decision of 2026-12-23, and are: the recovery after a lost key did not know connections (F-40, fixed), and
no restore drill held their data (F-41, test added). Three more findings, which this review
proposed to defer, were closed before the tag too, by the maintainer's decision of the same day (F-42, F-43, F-44, fixed).

**Added after the review:** the broker also forwards `PROPFIND` and `REPORT`. The reviewed commit does not have it, and no
independent reviewer read it: see [below](#after-the-review-propfind-and-report).

## Method

1. **The range.** `e12046d..cdaf2c5`: the release of v0.5.0 (with the fix of F-34, already reviewed), the start of
   v0.6, sprints 15.1 to 15.4, the close of epic 15 and #202. The rows of the model were compared with it: only those
   named in the status table with a note are touched by it.
2. **The module, file by file.** Read in full: the pipeline of a brokered call and its target, headers, record,
   resolver, renewal, return of a consent and revocations (`call`); the OAuth client (`oauth`); the forms of
   connections and applications; the administration, access, consent and oversight operations (`cbadmin`); erasure,
   retention, the check of a bundle and the export; the queries and the migrations `0028` to `0036`. In the kernel: the
   guard and its classes of address, the record of an organization's secret, the changes to roles, to the grant check,
   to the deleter and to the move.
3. **From the threat to the control to the test.** The model had prose about the broker and no identifier (F-45). For
   each threat the control was located in the code first, then the test that shows it; each test named in TB-14, TB-15
   and TM-98 to TM-114 was opened, and kept if it would fail with the control removed.
4. **Looking for defects**, by subject: isolation of tenants and organizations; server-side request forgery, directly
   and through a proxy; the credential in answers, headers, logs, metrics, spans, audit and export; the OAuth state,
   forged returns, code injection and redirects; races of renewal, revocation and change of settings; who may call each
   new operation; v0.5 and v0.6 side by side; the fuzzing of what is read from the network; the dependencies; the loss
   of a key, the restore and the move.
5. **What was suspected was reproduced** when that was possible without a cluster: F-40, F-43 and F-44 by throwaway
   tests outside the repository, against PostgreSQL 16 and with the release toolchain. F-42 was read, not reproduced.
6. **Statuses** have the meanings of the earlier records.

What this method does not give: `TestThreatModelTraceability` holds a proof to exist and to be unique, not to assert the
row; opening a test is a reading, not a run against a mutant. It is not a penetration test, and it is not independent.

## Findings

Decisions are `fixed`, `test added`, `wording`, `accepted`, `deferred` or `maintainer action`, as before. This review
proposed to defer F-42, F-43 and F-44 to sprint 10.2; the maintainer decided on 2026-12-23 that they, F-40 and F-41 are
fixed before v0.6.0. Separate work after the review did it on the same day and updated these rows. **That work was not
reviewed again by the reviewer.**

| Finding | Decision | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|
| F-40 | fixed | `vault.TestLostKeyRecovery`, `instance.TestBrokerLostKeyRecovery` | - | - | The documented way out of a lost key-encryption key did not know the credential broker (the same kind of gap as F-34). It destroyed the data keys and left every `connection_credential`, `connection_grant`, `connection_consent` and `connection_revocation` sealed under them, and every `organization_secret` of an OAuth application, and its report did not count them. Reproduced: after the script a connection still showed `ready` and each call answered `503 unavailable`, and **writing the client secret again was not enough**, because the stored access token could not be opened, was not due, and was never asked for again. Now `deploy/postgres/recover-lost-kek.sql` removes the credentials, tokens, started consents and queued revocations sealed under the lost keys, disables the applications whose client secret is lost, and prints each number; connections read `no_credential`, then `consent_required`, and writing the credential, the application's secret and a consent again is enough. Both tests failed with the script as it was. `repo.TestVaultGuide` ties the script to every table with a `key_version`, so the next module cannot be forgotten in the same way. The [vault guide](../operations/vault.md#5-what-its-loss-means) and the [backup guide](../operations/backup-and-restore.md#step-6-3) say what to write again and in which order. No product code and no migration changed. Medium: availability, and a wrong status, after a loss that is already a recovery; no secret was exposed |
| F-41 | test added | `drill.TestRestoreLogical`, `drill.TestKeyCasesFile`, `drill.TestKeyCasesService`, `drill.TestConnectionsAfterRestore` | - | - | The installations of the drill held no connection, credential, grant, consent, application or record of a call, so nothing proved that a restored installation opens them, that a call and a renewal work after it, or what happens after the loss of a key. Now every tenant of every case has a static connection, one with client credentials and one that a person consented to; after every restore a call goes through each with the tenant's own credential and both kinds of token are renewed, and after every lost key the recovery of F-40 is carried out. A refresh token that the provider replaced after the backup needs a new consent, which the backup guide says (step 5.g). The run is in the [new drill record](../operations/restore-drill-2026-12b.md). Medium (proof, not a defect) |
| F-42 | fixed | `move.TestManifestDigestGiven`, `move.TestFileReplacedDuringImport`, `credentialbroker.TestMoveOfAConsentedConnection`, `main.TestOrganizationMoveCommand` | - | - | A move bundle whose manifest was not authenticated (F-30, F-39) carries connections since epic 15. The seal of a credential is bound to its record, not to the address it is for (ADR 0098 considered it and refused it), and the re-wrap checks that each value opens, not where it goes. Whoever could write the bundle between `export` and `import` could change `base_url` or `token_url`, or the addresses of an application, with the digest of the file, and the destination cell sent the credential in clear to the new address at the first call. In the product a change of address discards the credential (TM-103); here it did not. `release` found the difference when it compared the records with the source, after the import. Read by the review, not reproduced; the first two tests failed before the fix. Now `organization-move rewrap` and `import` require `--manifest-sha256`, the digest that the command before printed: exit 2 without it, exit 3 when the manifest has another, before a configuration, a key or the database is opened. The bytes used are held to the manifest as they are read, so a file replaced while the import runs is refused and nothing stays (before, a wrapped key replaced then was committed). It closes F-30 and F-39 too. Residual: the operator carries the digest apart from the bundle ([move guide](../operations/organization-move.md#8-the-keys-and-the-bundle), [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md)). Medium: high impact, and an attacker who already holds the operator's files |
| F-43 | fixed | `call.TestTenantShare`, `call.TestShareAboveTheInstance`, `call.TestCallThatComesBack`, `instance.TestBrokerTenantShare` | - | - | The places for brokered calls (`credential-broker.call.max_concurrent`, 128 for each instance) were shared by all tenants with no share for each. Reproduced: with every place held by one tenant's calls to a slow service, another tenant's call answered `503 unavailable`. A call may hold a place for `max_duration` (5 minutes by default), so a tenant with 128 slow calls for each instance stopped the brokered calls of the others. One request could do it for a moment: a connection whose address is Pandokos's own public origin and that same connection, with a virtual key of the tenant as its credential, called itself until no place was left (reproduced: one request, 16 records, 16 places of 16), because `Via` is dropped and no loop was recognised. Inference was not affected. Now a tenant has a share of the places of an instance, `credential-broker.call.max_concurrent_per_tenant` (32 by default, never above the bound of the instance), over which its calls get the same `503`; every forwarded call carries `X-Pandokos-Hop`, and a call that arrives with it is refused with `403 destination_not_allowed` before it takes a place. The tests of the share and of the loop failed before the fix. Not built: a share for an organization; and with the defaults four tenants at their share fill an instance ([connections guide](../operations/connections.md#limits-and-timeouts), [ADR 0099](../adr/0099-the-brokered-call.md)). Medium: availability between tenants, for a feature that is off by default |
| F-44 | fixed | `cbadmin.TestApplicationConnections`, `migrations.TestMigration0037` | - | - | The list of the connections that use an application showed an organization `consented: false` for a consent whose access token has no expiry and that has no refresh token, while the tenant read the same connection as `ready` and its calls work (reproduced). The function `organization_oauth_application_connections` (migration `0035`) compared `access_expires_at` with the present and did not treat an absent expiry as valid, as the queries of the tenant do. An organization that read the list to learn who can still act through the application missed that connection; its disable, and the oversight, still acted on it. Now migration `0037` (`compatible-from 27`) replaces the function with the predicate of the tenant's view, the API document says what `consented` means, and the test has the missing case, which failed before. Low |
| F-45 | wording | The rows TB-14, TB-15 and TM-98 to TM-114, and boundary 1, of the security model | - | - | As in F-35, the largest change of the release was in the model as prose, with no identifier, code or test, so a deleted test would have left the claims standing. Two boundaries and seventeen threats now hold them. Boundary 1 also still said that a silo cell opens transactions "for one tenant only": it is one organization and its tenants since v0.5. Low (process) |

Observations that are not findings:

- **A person's consent can be obtained by deceit.** The authorization address is a capability: a holder of
  `connection:rotate` can give it to somebody outside the tenant and gain what that person grants. Pandokos cannot see
  it, ADR 0100 states it, and the guide gives the caller three steps. The start and the outcome are in the tenant's audit
  log.
- **Fuzzing.** The six parsers of the broker have fuzz targets in `make fuzz`. Epic 10.2 also asks for the
  presentation schemes: the filter of the headers of a call, and what it reads from `Connection`, has tables of cases and
  no target. It stays with sprint 10.2.
- **The role `inference` gained nothing**, and no custom role gains a permission by the upgrade; the golden file of the
  roles shows the whole change.
- `call.TestLoad` fails with Go 1.26.0 (33 of 2000 requests of the test's client reuse a connection that the server had
  closed and never reach the broker; no place is lost) and passes with 1.26.11 and with 1.27.5, the two that CI uses.
  `go.mod` names 1.26.0 as its minimum.
- The comments of the script of F-40 had been changed in this epic to say that the secrets of modules are not touched: the
  gap was known to the text and not to the guide.

## After the review: PROPFIND and REPORT

By the maintainer's decision of 2026-12-23, after the review and after the merge of #203, v0.6.0 also forwards the methods
`PROPFIND` and `REPORT`, so that a program can read an external CalDAV calendar ([ADR 0099](../adr/0099-the-brokered-call.md),
point 1). It changes the list of methods in `call/handler.go`, the closed list of the metric M84 and, by migration `0038`
(`compatible-from 27`), the check of the method in `connection_call`. **This section was written by the Claude agent that made the
change. Neither the reviewer of this record nor an independent reviewer read the change or this section.**

| Subject | Assessment | Shown by |
|---|---|---|
| Who may call | Unchanged: the same permission, access list, order of checks, record before the forward and places. The two methods read; `PUT`, `POST` and `DELETE` were forwarded already, so no new power to write is given | `call.TestOrderOfSteps`, `call.TestCalendarMethods` |
| The other methods of WebDAV | `PROPPATCH`, `MKCALENDAR`, `MKCOL`, `COPY`, `MOVE`, `LOCK` and `UNLOCK` stay `405` and do not reach the service | `call.TestMethods` |
| The XML body of a request | Forwarded unread, within `max_request_body_bytes`. Pandokos has no XML parser, so entity expansion and external entities are not a threat to it; the external service has to defend its own | `call.TestCalendarMethods`, `instance.TestBrokerCalendarMethods` |
| A `207` whose `href` names another address | Returned unread. Pandokos asks for none of them and sends the credential to the connection's address only. Residual: a program that follows one directly with its Pandokos key gives the key to that host, as with a `Location` | `call.TestCalendarMethods`; the residual is stated, not tested |
| `Depth` | Forwarded as sent. `infinity` can cost the service much work and give a large answer: `max_duration` and the share of the tenant bound it, and an answer has no bound of size, as before (TM-106) | `call.TestCalendarMethods` for the header; the cost was not measured |
| Retries and redirects | Neither method is sent twice after a connection that closes, with or without a body; no redirect is followed | `call.TestCalendarMethodsNoRetry`, `call.TestCalendarMethodsRedirects` |
| What is recorded | The record, the line, the spans and M84 name the method and nothing more of the call | `call.TestCalendarMethods`, `instance.TestBrokerCalendarMethods`, `migrations.TestMigration0038` |

No finding was opened. The two residuals are of the kind of TM-101 and TM-106; the maintainer has not accepted them
separately. No real CalDAV service was called.

## What the plan left to later, and what this review covers

Epic 15 and [epic 10](../../planning/epics/10-hardening/epic.md) list what the threat model of the broker owes.

| Left to later | Here |
|---|---|
| The entry of the brokered call | covered: TB-14, TM-99 to TM-101, TM-104 to TM-106 |
| The return of a consent | covered: TB-15, TM-107 |
| The addresses Pandokos dials; the proxy and the names a tenant chooses | covered: TM-98; the residual behind a proxy stays |
| What a tenant can do with its organization's application | covered: TM-110, and the first observation |
| The oversight: who may stop and destroy, and that it is not a lock | covered: TM-111 |
| The function that reads across the tenants of an organization | covered: TM-111; F-44, fixed |
| The check of a bundle, and the export | covered: TM-102, TM-112; F-42, fixed |
| The fuzz targets of the broker in the continuous fuzzing | the six run; the header filter is **not covered** |
| One validator for base addresses shared with the catalogue | **not done**: two validators, each with its tests; not a defect found |
| The restore drill with the data of the broker (10.3) | covered: F-41, brought forward to v0.6.0 |
| The upgrade test on the release candidate (10.3), the independent assessment (10.2) | **not covered** |

## Status of every identifier

Every identifier of the [security model](security-model.md) has one row. A row with no note was not changed by the range
and was not opened again.

| ID | Status | Note |
|---|---|---|
| TB-1 | proved | brokered calls enter on the same listener and authenticate first (TM-104); the text of boundary 1 now says that a silo cell opens transactions for one organization and its tenants (F-45) |
| TB-2 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TB-3 | proved |  |
| TB-4 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TB-5 | proved | the guard gained a third transport for the private networks of connections (TM-98); the provider path is unchanged |
| TB-6 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TB-7 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TB-8 | proved |  |
| TB-9 | proved |  |
| TB-10 | proved |  |
| TB-11 | proved |  |
| TB-12 | proved |  |
| TB-13 | proved; residual accepted | the bundle now carries connections and applications too: F-42, fixed after the review, and F-30 and F-39 with it; the residual is now the custody of the digest |
| TB-14 | proved; residual accepted | new row; the residuals are those of ADR 0099, accepted on 2026-12-23; the places without a share per tenant were F-43, fixed after the review |
| TB-15 | proved; residual accepted | new row; ADR 0100, accepted on 2026-12-23 |
| TS-1 | proved |  |
| TS-2 | proved |  |
| TS-3 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-01 | proved |  |
| TM-02 | proved |  |
| TM-03 | proved |  |
| TM-04 | proved |  |
| TM-05 | proved |  |
| TM-06 | proved |  |
| TM-07 | proved |  |
| TM-08 | proved |  |
| TM-09 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-10 | proved |  |
| TM-11 | proved |  |
| TM-12 | proved |  |
| TM-13 | proved |  |
| TM-14 | proved |  |
| TM-15 | proved |  |
| TM-16 | proved |  |
| TM-17 | proved |  |
| TM-18 | proved |  |
| TM-19 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-20 | proved |  |
| TM-21 | proved |  |
| TM-22 | proved |  |
| TM-23 | proved |  |
| TM-24 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-25 | proved |  |
| TM-26 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-27 | proved |  |
| TM-28 | proved |  |
| TM-29 | proved |  |
| TM-30 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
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
| TM-46 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-47 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-48 | proved |  |
| TM-49 | proved |  |
| TM-50 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-51 | proved |  |
| TM-52 | proved |  |
| TM-53 | proved |  |
| TM-54 | proved |  |
| TM-55 | proved |  |
| TM-56 | proved |  |
| TM-57 | proved |  |
| TM-58 | proved |  |
| TM-59 | proved |  |
| TM-60 | proved |  |
| TM-61 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-62 | proved |  |
| TM-63 | proved |  |
| TM-64 | proved |  |
| TM-65 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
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
| TM-86 | proved; residual accepted | as TB-13; F-42 was the new consequence for connections |
| TM-87 | proved |  |
| TM-88 | proved |  |
| TM-89 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-90 | proved | the recovery after F-34 holds for the sign-in provider; for connections and applications see TM-112 |
| TM-91 | proved |  |
| TM-92 | proved |  |
| TM-93 | proved |  |
| TM-94 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-95 | proved; residual accepted | not changed by the range; as in the record of v0.5.0 |
| TM-96 | proved |  |
| TM-97 | proved |  |
| TM-98 | proved; residual accepted | new row; the residual is stated by ADR 0099 |
| TM-99 | proved | new row |
| TM-100 | proved | new row; the header filter has no fuzz target of its own (observations); a proof added for `PROPFIND` and `REPORT`, after the review |
| TM-101 | proved; residual accepted | new row; the residual is stated by ADR 0099 |
| TM-102 | proved | new row |
| TM-103 | proved; residual accepted | new row; the residual is stated by ADR 0098 |
| TM-104 | proved | new row |
| TM-105 | proved; residual accepted | new row; the residual is stated by ADR 0101 |
| TM-106 | proved | new row; F-43, fixed after the review: a share for each tenant and the refusal of a call that comes back |
| TM-107 | proved; residual accepted | new row; the residual is stated by ADR 0100 |
| TM-108 | proved; residual accepted | new row; the residual is stated by ADR 0100 |
| TM-109 | proved | new row |
| TM-110 | proved | new row |
| TM-111 | proved; residual accepted | new row; the residual is stated by ADR 0101; F-44, fixed after the review: the list under-reported one kind of consent |
| TM-112 | fixed | new row; F-40: the recovery after a lost key now covers connections and applications. The addresses in a bundle are not bound to the values; the digest of the manifest holds them: TM-86, F-42 |
| TM-113 | proved | new row; `upgrade.TestPreviousReleaseAndConnections` was read, and runs in CI (`upgrade`) |
| TM-114 | proved | new row; the correction of #202 |

## Residual exposures

The lists of the three earlier records hold and are not repeated. The exposures below come with epic 15; those that an
ADR states are accepted with it: the maintainer accepted ADR 0098 to 0101 on 2026-12-23.

| Exposure | Where | Accepted by the maintainer |
|---|---|---|
| A service that writes the credential in the body of an answer gives it to the caller | TM-101 | 2026-12-23 (ADR 0099) |
| Behind `upstream.proxy.url` the address reached is the proxy's to refuse | TB-14, TM-98 | 2026-12-23 (ADR 0099) |
| A person enters a secret again without reading the changed address | TM-103 | 2026-12-23 (ADR 0098) |
| Whoever opens the authorization address decides the account of a connection | TB-15, TM-107 | 2026-12-23 (ADR 0100) |
| A rotated refresh token lost before the commit costs a new consent; revocation at the provider is best effort | TM-108 | 2026-12-23 (ADR 0100) |
| A stop from outside is not a lock; the record of a call has no outcome | TM-105, TM-111 | 2026-12-23 (ADR 0101) |
| The digest of a move bundle protects as far as the operator carries it apart from the bundle (after F-42) | TB-13, TM-86 | 2026-12-23 (ADR 0085, amended) |
| The places for brokered calls have a share for each tenant and none for an organization (after F-43) | TB-14, TM-106 | 2026-12-23 (ADR 0099, amended) |

## Supply chain

| Stated control | What the tree does | Result |
|---|---|---|
| Few direct dependencies, each justified | `go.mod`, `go.sum` and the module of `test/sdk` are those of v0.5.0: the OAuth client is written on the standard library | holds |
| Known vulnerabilities | govulncheck 1.9.0 with Go 1.27.5, tests included, on the main module: none, on 2026-12-23. `test/sdk` was not checked here | holds on that day; the `vuln` job covers both |
| The build image, the workflows, the release pipeline | not changed in the range | holds; not re-run |
| The Compose reference and the chart | comments with the keys of the broker; the default image follows the minor version | read as a difference; the chart suite was not run |

## Restore drill in force

The [second record of December 2026](../operations/restore-drill-2026-12b.md), run on 2026-12-23 on the reviewed commit
with the changes that close F-40 and F-41, before those that close F-42 to F-44 (migration `0037` included), and not run
again after them. It holds connections, their credentials, tokens and consents, the
applications of organizations and the records of calls; it holds no sign-in provider and no webhook of an
organization. It replaces the [first record](../operations/restore-drill-2026-12.md), made on 2026-12-01 on the tree of
sprint 8.1, which the review found in force and which had none of this.

## Results of the checks

- **The full suite is that of CI on the reviewed commit `cdaf2c5`**, reported green, the race detector and the jobs for
  the upgrade, the drill, the identity providers, the fuzz targets and the chart included. Its result was taken from the
  [release page](../releases/v0.6.0.md) and the coordinator of the release, not read again here.
- Run once here with Go 1.27.5, against PostgreSQL 16.16 and Valkey 9.2.2, without the race detector: every package of
  `internal/modules/credentialbroker`; `authz`, `egress`, `lifecycle`, `module`, `move`, `store`, `tenantexport` and
  `vault` of the kernel; `config`, `server`, `telemetry`; `test/isolation`, `test/cells`, `test/apitest`; and, by name,
  the tests of organizations in `admin`, of the broker in `test/instance` and of connections in `test/e2e`. All passed.
- The reproductions of F-40, F-43 and F-44, outside the repository, each run once with the result the finding gives.
- For F-40 and F-41, after the review, with Go 1.26.0: `vault.TestLostKeyRecovery` and
  `instance.TestBrokerLostKeyRecovery` failed with the script as it was and pass with the new one; `make test-drill`
  passed, 24 cases, once in full.
- For F-42, F-43 and F-44, after the review, with Go 1.27.5, each once: the tests the rows name, which failed before the
  fix (but `call.TestShareAboveTheInstance`, which guards the new code, `migrations.TestMigration0037`, and the case of an
  address in `credentialbroker.TestMoveOfAConsentedConnection`, written with the fix) and pass after it; the packages `move`, `module` and
  `config`, the broker's own, `call`, with the race detector, and `migrations`; and, by name, tests of `cmd/pandokos`,
  `test/cells`, `test/instance`, `test/e2e`, `test/isolation` and `test/transit` that the changes touch. The upgrade, the
  container, the cluster and the drill are left to the CI of the pull request.
- `go test ./test/repo/` after the changes of this review: everything passed, the traceability of the model and the rules of this
  record included, but `TestNoKeyMaterialInTheRepository`, which refuses
  `docs/history/epic-08-scale-out/8.4-certificate-bound-tokens/sprint.md`: a file of other work in the same working
  tree, not committed yet, that this review did not write.

## Not reviewed

- Any independent review. Sprint 10.2 is the independent assessment.
- The suites that need a cluster, a real identity provider, a key service or the previous release were not run here:
  kind, the chart, `test/idp` (both grants at Keycloak), `test/transit`, `test/upgrade`, the browser and the
  container; the drill was run after it, for F-41. No fuzz target was run for this record.
- **What closes F-40 to F-44**: written after the review, by separate work, and not read by the reviewer.
- **`PROPFIND` and `REPORT`** and migration `0038`: written after the review and assessed by their author only.
- F-42 was not reproduced by the review, nor the move of an organization after a lost key, whose re-wrap refuses a secret that does not
  open.
- No test was run against a mutant.
- The CLI commands of connections, the document of an organization and of a tenant (`cbdeclare`) and the wiring in
  `internal/composition`: not read, beyond the tests that pass through them.
- The rows of the model with no note were not opened again.
- How real services behave: which ones repeat a credential in a body, encode it otherwise, or replace refresh tokens in
  their own way. Only the fake provider of the tests and, in CI, Keycloak are exercised.
- What a proxy of the operator refuses.
- The change of `test/fakeidp/grants.go` and whether CodeQL closes the alerts 27 to 31.
- Timing side channels, among them whether an unknown connection and a refused account take the same time; the
  dependencies' own code; the settings of the repository and of the Actions.
