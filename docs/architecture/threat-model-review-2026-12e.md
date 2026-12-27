# Security assessment, December 2026, before release v1.0.0

- Date: 2026-12-27
- Reviewed commit: `d845e53c35ea3ef05eef62a2cdb95c8b7038bfaf`
- Closing commit: the commit that merges sprint 10.2 into `main`
- Reviewed by: an automated reviewer that wrote none of the code, for the maintainers. It worked as several reviewers, each with one area and nothing of the others.
- Risk: high. Identity and sessions, the first area of the plan, was not assessed. The reviewer is of the same kind as those of the earlier records and can share their blind spots.
- Withheld: 56 findings, until the advisory published with v1.0.0

The copy that was assessed was made from the commit of the design before this branch was moved onto a newer `main`; the difference
from the reviewed commit is no code of the product ([Method](#method)).

## Limitation

> This assessment was made by an automated reviewer that wrote none of the code. It is not an independent
> assessment: no person and no firm outside the project has assessed Pandokos. The assessor was given the code and
> what the project promises in public, and not the authors' conclusions. The reviews of the earlier records were
> made with the same kind of tool; this one differs in what the assessor was given and in having written nothing of
> what it read, not in kind. What such a reviewer tends to miss, it missed here too. Read "Not assessed" before you
> rely on this record.

## Outcome

**Fifteen of the sixteen areas were assessed. Area A1, identity and sessions, was not**: a safety filter of the tool stopped
both attempts. See [Not assessed](#not-assessed).

The findings are F-57 to F-127, 71 rows. None is critical. The described ones come first and the withheld ones after
them, each by severity. The withheld ones of one severity are in a random order: their numbers follow no order of area or time.

| Severity | Findings | Withheld | Described here |
|---|---|---|---|
| high | 3 | 2 | F-57 |
| medium | 21 | 17 | F-58, F-59, F-60, F-61 |
| low | 47 | 37 | F-62 to F-71 |

- **Withheld: 56.** They are in v0.7.0, the supported release. Each has a number and a severity here and nothing else,
  and is described when the advisories are published.
  Most are corrected. Which ones stay as limits comes with the advisories.
- **Described: 15 rows.** 10 are fixed, one row holds 22 gaps in the tests that are closed, three are accepted by
  the maintainer (F-57, F-59 and F-60), and one is left until after 1.0 (F-69).
- **F-57, F-59 and F-60 are above low and are not corrected.** The rule of the assessment was to correct everything
  above low. The maintainer accepted these three limits on 2026-12-26, as an exception.
- **Refuted or not shown: ten claims.** A second reader refuted them, or found that the limit was already stated, or no
  proof could be made. Two are public limits: a tenant can learn whether a private host that the operator listed answers
  ([events guide](../operations/events.md)), and what TM-101 leaves to the caller of a connection. Another suspicion,
  handed in without a proof, was shown to be the same as a finding that is counted already.
- **The model: 180 identifiers, each with a status below.** Seven are new, TM-152 to TM-158. For 176 of them a
  control was removed and a test failed. 3 were read and 1 could not be run here.

## Method

**What was read.** The code at commit `d845e53`, sixteen areas with their attackers and their questions, set in the
[design of the sprint](../../planning/epics/10-hardening/10.2-security-assessment/sprint.md). The copies were made from the
commit before the branch was moved onto a newer `main`. They differ from `d845e53` in nine files: three documents, three
tests and three files of the plan. No code of the product is among them.

**What the assessor was given.** The code, the tests, the migrations, the deployment files, the workflows and the public
promises. From the security model it had only what is protected, the boundaries and what Pandokos does not protect
against. The tables of controls and proofs, the review records, the decision records, the plans and the history were
removed from its copy. So was the history of the repository.

**Two passes.** The first was blind. In the second, other readers opened the rows of the security model, removed or inverted
the control of a row in a scratch copy, and ran the test that the row names.

**A finding is a claim with a proof that runs.** Each claim went to a second reader, who tried to refute it, ran the proof and
judged which versions it affects. The severity comes from a table of impact and position, fixed before the work began. Four
corrections were not read again by a separate reader, as far as the notes of the assessment show.

**The corrections were read once more, all together,** before the merge. That reading found F-61, which is in no release.

**The closing commit** is named by words, because a commit cannot hold its own hash. All the corrections of the sprint are in it.

**One area was done twice.** The first report of area A16 was rejected because it claimed runs that had not been made. The
area was done again by another reviewer, and the second report is the one that counts. In A4, A7 and A9 the first report left
questions open, and a second reviewer continued it.

**What "held" means.** Of the 110 questions that held, 27 were answered with a run and the others by reading. A question
that held says that this reviewer did not find a way, not that there is none.

**The rows of the model were run on five states of the sprint's branch**, one after the other, while the corrections were being
merged: TM-01 to TM-05, TM-38 to TM-53, TM-86 to TM-97, TM-122 to TM-133 and TB-1 to TB-11; TM-06 to TM-21 and TM-98 to
TM-109; TM-22 to TM-37 and TM-110 to TM-121; TM-54 to TM-69 and TM-134 to TM-145; TM-70 to TM-85, TM-146 to TM-158 and TB-12
to TB-19. Those states are not published. What the corrections that were merged later changed in the controls was run again.
The words of some rows were corrected during the sprint; the table does not say which until the advisories.
Nor does it say which controls were corrected for a withheld finding: the status is that of the code at the closing commit.

**TS-1 to TS-3 were in the list of no reader of the second pass.** They were read when this record was written, and
their tests were run on the code as it is, but for `compose.TestQuickStart`, which needs the image of Pandokos.

## What was attacked

Totals, for all the areas together: 110 questions held, 10 broken by a finding that is described below, 20 not tried.

Questions left out until the advisories: 38

There is no table by area, because the questions of the design are public and a table with some of them missing would tell
where the withheld findings are. The tables, with each question, its result and how it was tried, come back when the
advisories are published.

The areas that were assessed:

- A2 Federation and mutual TLS
- A3 Authorization and scopes
- A4 Tenant isolation in SQL and in caches
- A5 Vault and key domains
- A6 Egress and header handling
- A7 The two model families
- A8 Streaming
- A9 Limits and funding
- A10 `credential-broker`
- A11 Pseudonymization
- A12 Events and webhooks
- A13 Move, export, deletion, retention
- A14 CLI and migrations
- A15 Deployment and supply chain
- A16 The surface a browser reaches

A1, identity and sessions, was not assessed.

## Findings

"Released" says whether the finding is in v0.7.0.

| Finding | Decision | Severity | Released | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|---|---|
| F-57 | accepted | high | yes | The [container guide](../operations/container.md) and TM-60 | - | accepted by the maintainer on 2026-12-26 | Whoever may push to the repository can write to the package of the images, from a workflow on any branch, so a tag does not prove where an image comes from. The role is declared a trusted position. The digest, verified with the identity of the release workflow at the tag of the release, is the proof. Only those who release may create a version tag, by a rule set on GitHub |
| F-58 | fixed | medium | yes | `repo.TestCheckTagNeedsTheSignedName`, `repo.TestScheduledChecksTheCreationOfTags` | - | - | The release workflow refuses a signed tag that was pushed under another name than the one inside it, and the nightly run checks that a rule restricts who creates version tags |
| F-59 | accepted | medium | yes | The [limits guide](../operations/limits.md) and [ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md) | - | accepted by the maintainer on 2026-12-26 | A cost ceiling set from above is computed on the prices of the tenant, so whoever writes those prices moves it. To bound a tenant whatever its prices, use ceilings on tokens or requests |
| F-60 | accepted | medium | yes | The [limits guide](../operations/limits.md), section 7 | - | accepted by the maintainer on 2026-12-26 | A stream that its caller leaves in the middle counts what was seen of it, which can be less than what the provider charges. Limits on requests and on concurrency do not depend on it |
| F-61 | fixed | medium | no | `gateway.TestWhatACallerCanLeaveIsBounded`, `gateway.TestACallThatIsLeftDoesNotUseUpALimit` | - | - | For a model without `max_output_tokens`, one call that its caller left could settle an output far above any that the model gives, and use up a token limit that others share. The output settled for such a call is now at most `limits.default_output_tokens` for each choice, or what was received when that is more |
| F-62 | fixed | low | no | `gateway.TestToolPlaces` | - | - | The check of sprint 10.5 that refuses a request which names another model did not look at one place where the OpenAI request types take a tool, `configuration_update`. One list of the six places is now walked |
| F-63 | fixed | low | yes | `repo.TestAllowlistsNameOneValue` | - | - | An exception of the scan for secrets that names files allows one value in them, and not every value |
| F-64 | fixed | low | yes | `chart.TestEgressRulesNameTheirDestinations` | - | - | The chart refuses an egress rule that names no destination |
| F-65 | fixed | low | yes | `repo.TestKeyEncryptionKeyPerRole` | - | - | The Kubernetes guide says what a key-encryption key for one role does and that the common one stays where it is set |
| F-66 | fixed | low | yes | `repo.TestLatestNamesTheHighestVersion` | - | - | `latest` follows the highest version. The tags move when an image is pushed, before the last checks; the container guide says so |
| F-67 | fixed | low | yes | `repo.TestBuilderIsPinned`, `repo.TestSBOMsAreMadeWithoutWritePermissions` | - | - | The builder of the images is pinned by digest, and the bills of materials are made by a job with no permission to write |
| F-68 | fixed | low | yes | `repo.TestLatestNamesTheHighestVersion` | - | - | The mark Latest of the release page follows the highest version, also when the release is a patch of an older minor |
| F-69 | deferred | low | yes | The workflow `release.yml`, read | sprint 10.3 | - | A second run of the release workflow of an older patch moves the tag `X.Y` back to it. Only who may run a workflow again can do it. Left until after v1.0. The maintainer was asked and has not answered yet |
| F-70 | test added | low | no | `signin.TestSigninCanary`, `signin.TestOrganizationFromTransaction`, `signin.TestEgress`, `governance.TestOrganizationWebhookCanary`, `governance.TestOrganizationReadsNoDetail`, `repo.TestReplicasCompose`, `call.TestClasses`, `cbadmin.TestStartConsent`, `call.TestLateResultIsNotStored`, `oauth.TestClasses`, `admin.TestDisableEndsSessions`, `browser.TestCrossSite`, `oidc.TestRules`, `repo.TestRecognizerPipeline`, `chart.TestRecognizerSidecar`, `egress.TestNameResolvingToLinkLocal`, `policy.TestWeaker`, `anthropic.TestNoWayToPassUnseen`, `openai.TestNoWayToPassUnseen`, `psgateway.TestEveryRestoredFormIsAudited`, `main.TestGatewayCallsReadInTheirTurn`, `psexport.TestOneSendHasTenSeconds`, `move.TestOrganizationExportPreconditions` | - | - | Twenty-two gaps in the tests. In each of them the control was there and the test did not notice its removal; no weakness of the product. They are in the proofs of TB-9, TM-10, TM-11, TM-13, TM-61, TM-76, TM-90, TM-91, TM-92, TM-96, TM-97, TM-98, TM-107, TM-108, TM-109, TM-115 (two), TM-118, TM-135, TM-139, TM-144, TM-149 and TM-153 |
| F-71 | fixed | low | yes | `chart.TestNetworkPolicies` | - | - | The internet rule of the chart leaves out `100.64.0.0/10`, which some clusters give to pods, as it leaves out the other private ranges. A destination in it is opened by a rule that names it |
| F-72 | withheld | high | - | - | - | - | - |
| F-73 | withheld | high | - | - | - | - | - |
| F-74 | withheld | medium | - | - | - | - | - |
| F-75 | withheld | medium | - | - | - | - | - |
| F-76 | withheld | medium | - | - | - | - | - |
| F-77 | withheld | medium | - | - | - | - | - |
| F-78 | withheld | medium | - | - | - | - | - |
| F-79 | withheld | medium | - | - | - | - | - |
| F-80 | withheld | medium | - | - | - | - | - |
| F-81 | withheld | medium | - | - | - | - | - |
| F-82 | withheld | medium | - | - | - | - | - |
| F-83 | withheld | medium | - | - | - | - | - |
| F-84 | withheld | medium | - | - | - | - | - |
| F-85 | withheld | medium | - | - | - | - | - |
| F-86 | withheld | medium | - | - | - | - | - |
| F-87 | withheld | medium | - | - | - | - | - |
| F-88 | withheld | medium | - | - | - | - | - |
| F-89 | withheld | medium | - | - | - | - | - |
| F-90 | withheld | medium | - | - | - | - | - |
| F-91 | withheld | low | - | - | - | - | - |
| F-92 | withheld | low | - | - | - | - | - |
| F-93 | withheld | low | - | - | - | - | - |
| F-94 | withheld | low | - | - | - | - | - |
| F-95 | withheld | low | - | - | - | - | - |
| F-96 | withheld | low | - | - | - | - | - |
| F-97 | withheld | low | - | - | - | - | - |
| F-98 | withheld | low | - | - | - | - | - |
| F-99 | withheld | low | - | - | - | - | - |
| F-100 | withheld | low | - | - | - | - | - |
| F-101 | withheld | low | - | - | - | - | - |
| F-102 | withheld | low | - | - | - | - | - |
| F-103 | withheld | low | - | - | - | - | - |
| F-104 | withheld | low | - | - | - | - | - |
| F-105 | withheld | low | - | - | - | - | - |
| F-106 | withheld | low | - | - | - | - | - |
| F-107 | withheld | low | - | - | - | - | - |
| F-108 | withheld | low | - | - | - | - | - |
| F-109 | withheld | low | - | - | - | - | - |
| F-110 | withheld | low | - | - | - | - | - |
| F-111 | withheld | low | - | - | - | - | - |
| F-112 | withheld | low | - | - | - | - | - |
| F-113 | withheld | low | - | - | - | - | - |
| F-114 | withheld | low | - | - | - | - | - |
| F-115 | withheld | low | - | - | - | - | - |
| F-116 | withheld | low | - | - | - | - | - |
| F-117 | withheld | low | - | - | - | - | - |
| F-118 | withheld | low | - | - | - | - | - |
| F-119 | withheld | low | - | - | - | - | - |
| F-120 | withheld | low | - | - | - | - | - |
| F-121 | withheld | low | - | - | - | - | - |
| F-122 | withheld | low | - | - | - | - | - |
| F-123 | withheld | low | - | - | - | - | - |
| F-124 | withheld | low | - | - | - | - | - |
| F-125 | withheld | low | - | - | - | - | - |
| F-126 | withheld | low | - | - | - | - | - |
| F-127 | withheld | low | - | - | - | - | - |

## Status of every identifier

"Run without the control" means that a control of the row was removed or inverted in a scratch copy and that a test then
failed by an assertion about it. The note says which controls. A control that a note does not name was read. "Noticed"
means that the test failed.

`; residual accepted` is written only where the table of residual exposures below holds a dated acceptance of the
maintainer. A row of the model can state a residual without it: see "Not in the table". Some rows that had it in an earlier
record do not have it here for that reason.

| ID | Status | Proof checked | Note |
|---|---|---|---|
| TB-1 | proved | run without the control | Noticed: body read before the credential is verified (`gateway.TestPipelineOrder`) |
| TB-2 | proved | run without the control | Noticed: session accepted on a listener in clear text (`admin.TestSignInTransport`), no CSRF check (`admin.TestCSRF`), cookie used beside a key (`admin.TestCredentialPrecedence`), metrics for any role (`server.TestScrapeByRole`). `admin.TestEveryOperationNeedsACredential` and `admin.TestTokensOnAdminListener`: read |
| TB-3 | proved | run without the control | Noticed: a table without forced row-level security (`isolation.TestOwnerIsSubjectToPolicies`), tenant context set for the session and not for the transaction (`store.TestTenantContextDoesNotLeak`, direct and through a pooler). The other tests of the row: read |
| TB-4 | proved; residual accepted | run without the control | Noticed: `http` to an address that is not loopback (`egress.TestKeyServiceTransport`), associated data in clear (`vault.TestTransitAssociatedData`), binding not proved at start (`vault.TestCheckAssociatedDataBound`), exportable key accepted (`vault.TestTransitExportable`). `transit.TestConformance` against a real key service: not runnable here, needs its container |
| TB-5 | proved | run without the control | Noticed: certificates not verified (`egress.TestTLS`). Redirect, proxy and the rule of the one place: read |
| TB-6 | proved; residual accepted | run without the control | Noticed: metadata that names another issuer accepted (`oidc.TestMetadata`). The other tests of the row: read |
| TB-7 | proved; residual accepted | run without the control | A statement of what is not protected; of what reduces it, noticed: an unwrapped key used after its lifetime (`vault.TestUnwrapCache`). The rest: read |
| TB-8 | proved | run without the control | Noticed: an attribute that is not in the closed list (`telemetry.TestAttributesAreClosed`). The exporter (one address, no redirect), `telemetry.TestCollectorNeverBlocks`, `e2e.TestMetricsHoldNoTenantData` and `e2e.TestNoContentAnywhere`: read. `telemetry.TestExport`: not opened |
| TB-9 | test added; residual accepted | run without the control | Noticed: certificate of the store not verified (`main.TestValkeyTLS`). The other tests of the row and the shipped configuration: read. `repo.TestReplicasCompose` now compares the directives of the counter store and the whole ACL of its user |
| TB-10 | proved; residual accepted | run without the control | Noticed: token of the metrics not compared (`server.TestHealthMetricsToken`). The other tests: read |
| TB-11 | proved; residual accepted | run without the control | Noticed: certificate not compared with the one the token names (`authn.TestTokenBinding`), certificate asked for with the key unset (`server.TestClientCertificateRequested`) |
| TB-12 | proved; residual accepted | run without the control | Route by a header of the caller, certificate of a cell not verified, clear HTTP to a cell, a bridge that ends TLS where it should pass it through: each noticed by `compose.TestBridgeEdgeConfig`, with the pinned HAProxy image. A password in the reference: `repo.TestBridgeReference`. The credential in the log of the edge: the tests that the row named still pass, `repo.TestLoadBalancersLogNoQuery` fails; the row names it now. The pin at a silo: `cells.TestSiloRejectsAnotherTenantsCredential`. |
| TB-13 | proved; residual accepted | run without the control | Digest of the manifest, files not checked, a file replaced while the command runs, a file that the manifest does not name, digest of the receipt: each noticed. |
| TB-14 | proved; residual accepted | run without the control | A private address outside the operator's list, the operator's proxy left out for a public address, a token request over the private transport, the caller's credential forwarded: each noticed. The class of a public address is checked twice, before the connection and on the address dialled: `call.TestClasses` fails only when both are removed. Certificates and redirects were read. |
| TB-15 | proved; residual accepted | run without the control | A method other than `GET`, a parameter given twice, a state that is not spent, a state after its time, another verifier in the exchange, no share for an organization, no bound on the reads: each noticed. The code of a consent in a line of the log: the tests that the row named still pass, `instance.TestBrokerConsentCanary` fails; the row names it now. |
| TB-16 | proved; residual accepted | run without the control | `http` to any address, `https` without a client certificate (in the transport and in the configuration), the certificate of the recognizer not verified, an answer of another content type, the worker given the recognizer in the chart: each noticed. The proxy is excluded twice: `egress.TestRecognizerTransport` fails when both are removed. The bound on the size of an answer is noticed by `recognizer.TestClientLimits`, which the row names now. No test notices that a connection is kept between two requests; the pool is still one of its own. The case of a name that resolves outside the networks is skipped here: the name of this machine is one of loopback. `recognizer.TestT1894TLS` and `compose.TestRecognizerOverride` are not runnable here: the image of the recognizer is missing. `server.py` was read. |
| TB-17 | proved | run without the control | Restore and export without their row of the audit log, a role that holds the permission: each noticed. |
| TB-18 | proved; residual accepted | run without the control | A route without a treatment, the original body sent: each noticed by a named test. A failure of the step that lets the call pass: the tests that the row named still pass, `gateway.TestRefusalsInTheFormOfEachFamily` fails; the row names it now. The header of the scope is kept from the provider twice, by its removal and by the allow-list of request headers: `pseudonymization.TestGatewayEveryOperation` fails when both are removed. A port that answers nothing and no error is refused too; no test has that case, and the one implementation of the port never does it. |
| TB-19 | proved; residual accepted | run without the control | With TM-146 to TM-149, whose tests it names. |
| TS-1 | proved | read | `gwadmin.TestCapability`, `gwadmin.TestCapabilityIsolation` and `e2e.TestCapabilityAgreesWithGateway` pass on the code as it is; none was run against a change |
| TS-2 | proved | read | `isolation.TestRecordUnlimitedTraffic` and `isolation.TestRuleForeignKeys` pass on the code as it is; none was run against a change |
| TS-3 | proved; residual accepted | read | `repo.TestComposeReference` passes on the file as it is and was not run against a change. `compose.TestQuickStart` is not runnable here: it needs the image of Pandokos |
| TM-01 | proved | run without the control | Noticed: a tenant header that replaces the tenant of the credential (`isolation.TestCallerCannotNameTheTenant`). `authn.TestTenantComesFromTheKey`: read |
| TM-02 | proved | run without the control | Noticed by `isolation.TestSchemaLint` and `isolation.TestOwnerIsSubjectToPolicies` (a table without forced row-level security). `isolation.TestCrossTenantNegative`: read |
| TM-03 | proved | run without the control | Noticed: check characters of a key not verified (`authn.TestParseRejects`), revoked key accepted (`authn.TestAuthenticate`). The bound of the revocation and the scanner rules: read |
| TM-04 | proved; residual accepted | run without the control | Noticed: expired token accepted, lifetime over the maximum accepted (`authn.TestTokenClaims`). `authn.TestSignatureOnEveryRequest` and `e2e.TestTokenRevocation`: read |
| TM-05 | proved | run without the control | Noticed: a token that matches two registrations accepted (`authn.TestIssuerSelection`). The uniqueness of the pair is held twice, by the registration and by the directory: with one removed the other refuses, with both removed `store.TestIssuerSchema` notices. `isolation.TestIdentityTableMatrix`: read |
| TM-06 | proved | run without the control | Noticed: algorithms outside the list, the list of the registration ignored (`authn.TestTokenAlgorithmAttacks`), size of a key, key ID ignored (`jwks.TestKeySelection`). The comparison of the audience is held by `authn.TestTokenClaims`, which the row names now. `repo.TestJOSEImports` was read |
| TM-07 | proved | run without the control | Noticed: every host through the private transport (`jwks.TestTransportClass`, `e2e.TestTokenSSRF`), `http` accepted (`jwks.TestTransportClass`), size (`jwks.TestLimits`), fetches without an interval (`jwks.TestRefreshAndRefetch`). Redirects are held by `jwks.TestDiscovery`, which the row names now |
| TM-08 | proved | run without the control | Noticed: no share (`resolver.TestFailuresOfOneOrganizationLeaveRoom`, `admin.TestFailureRowsHaveShares`), no rate, repeated rows (`resolver.TestTokenFailureAuditor`), failures that name nobody counted with the others (`admin.TestFailureRowsHaveShares`). `gateway.TestTokenFailureAudit` was read |
| TM-09 | proved; residual accepted | run without the control | Noticed: no delay, no lock (`account.TestThrottle`), the source not counted (`account.TestSourceThrottle`), no computation for an unknown name, an expired password that works (`account.TestSignInUniform`), more computations at once (`password.TestConcurrency`). `e2e.TestLockExit` and `e2e.TestNoDefaultCredentials` were read |
| TM-10 | test added | run without the control | Noticed: the token stored (`session.TestStoreStoresOnlyTheHash`; the table also refuses a value of another length), attributes of the cookie (`session.TestCookie`), number of sessions (`session.TestMaxPerUser`), idle and absolute lifetime (`admin.TestSessionLifetimes`), a disabled user that keeps its access (`admin.TestDisableEndsSessions`). Two controls end the sessions of a disabled user, the deletion and the state read at each request; the test needs one more assertion on the first: done (F-70) |
| TM-11 | test added | run without the control | Noticed: header, origin, `Sec-Fetch-Site`, sign-in (`admin.TestCSRF`), a host that is not loopback (`admin.TestExpectedOrigin`), a CORS header (`browser.TestCrossSite`). The content type of the body is a further control. `browser.TestCrossSite` now attacks a browser that is signed in. `admin.TestSecurityHeaders` was read |
| TM-12 | proved | run without the control | Noticed: state not compared (`oidc.TestCallbackState`, `oidc.TestCompleteQuery`), state used twice, state that expired (`oidc.TestCallbackState`), nonce, `azp` (`oidc.TestIDToken`), `iss` of the return, no PKCE (`oidc.TestCompleteQuery`), starts without a bound (`signin.TestStartsOfOneSource`, `signin.TestStartsOfOneSourceAtThePlatform`). `e2e.TestOidcExit` passes when a state can be used twice; `oidc.TestCallbackState` holds it |
| TM-13 | test added | run without the control | Noticed: a role kept after the group is gone, a manual role removed (`admin.TestGroupReconciliation`), depth of the claim (`oidc.TestGroups`). The exact comparison of a group is in the code; `oidc.TestRules` needs one more case: done (F-70) |
| TM-14 | proved | run without the control | Noticed: each of the two triggers (`store.TestManagingRule`), a member that the platform manages (`admin.TestMembers`) |
| TM-15 | proved | run without the control | Noticed: the principal not in the scope, another body accepted, no mark in the transaction (`idem.TestClaim`), a secret in the stored response (`admin.TestIdempotencyStoresNoSecret`). For the principal the index and the query each hold alone. `admin.TestIdempotencyEveryCreate` passes without the mark; `idem.TestClaim` holds it |
| TM-16 | proved | run without the control | Noticed: redirect followed (`outbox.TestDeliver`, `repo.TestOutboxEgress`), `http` accepted, a private or forbidden literal accepted (`outbox.TestValidateURL`), the private transport for every host, no deadline (`outbox.TestDeliver`). `admin.TestEventDestinationOperations` was read |
| TM-17 | proved | run without the control | Noticed: the destination and the kind not in the associated data (`vault.TestSealNamed`), a previous secret that never ends (`outbox.TestRelaySecretRotation`), the shape not redacted (`telemetry.TestSigningSecretShape`), a secret in an audit row (`admin.TestEventSecretCanary`). With the tenant taken out of the associated data the test passes: a second control holds, each tenant has its own data key. `repo.TestSecretShapesAreScanned` was read |
| TM-18 | proved | run without the control | Noticed: the worker may update `url`, the administration may update the history (`isolation.TestEventDestinationGuards`), the administration reads a secret, the gateway reads events (`isolation.TestOutboxTables`), the timestamp not signed (`outbox.TestSign`) |
| TM-19 | proved; residual accepted | run without the control | Noticed: the whole URL in an audit row (`admin.TestEventDestinationAPI`) |
| TM-20 | proved | run without the control | Noticed: a cookie that scripts read (`session.TestCookie`, `admin.TestSignInEndpoint`), the token in the body of the sign-in (`admin.TestSignInEndpoint`) |
| TM-21 | proved | run without the control | Noticed: the role not asked (`admin.TestRoleMatrix`, `admin.TestMeMatrix`), a refusal let through (`isolation.TestRoutesArePublicOrPermitted`), `/v1/me` that reports more (`admin.TestMeMatrix`) |
| TM-22 | proved | run without the control | The administration served on the inference listener, a cookie named by the gateway, a grant on sessions for the gateway role: each noticed. |
| TM-23 | proved | run without the control | A secret stored as it is, a column of the vault given to another role: noticed by `vault.TestSealOpen` and `isolation.TestVaultColumnPrivileges`. `e2e.TestVault` and `isolation.TestKeyTables` pass on the code as it is and were not run against a change. |
| TM-24 | proved; residual accepted | run without the control | A policy file that grants more, a secret in an error, the login of the AppRole that is not tried again: each noticed. `transit.TestConformance` is not runnable here: the container of the key service is missing. `e2e.TestTransitTokenLifetime` passes on the code as it is and was not run against a change. |
| TM-25 | proved | run without the control | A version registered by another provider: noticed by `vault.TestCheckSeveralProviders`. The refusal to start when a version is not available: noticed by `e2e.TestTransitStartRefusals`, which starts a process; `vault.TestCheckSeveralProviders` still passes. |
| TM-26 | proved; residual accepted | run without the control | A data key that is not wrapped again, an old version that is not retired: noticed by `vault.TestRewrap` and `vault.TestRewrapAcrossProviders`. |
| TM-27 | proved | run without the control | The data key left after its step, an identifier of the ledger not replaced: noticed by `isolation.TestTenantErasureSteps` and `isolation.TestErasurePseudonymizesLedger`. |
| TM-28 | proved | run without the control | The tenant and the record taken out of what the seal is bound to: each noticed by `vault.TestSealOpen`. `vault.TestSealNamed` proves the named seals only and still passes. |
| TM-29 | proved | run without the control | A fingerprint without the key of the tenant, a hint for a short secret: each noticed. |
| TM-30 | proved; residual accepted | run without the control | A first password that stays valid, an audit row that does not name the action, usage read by a session of the platform: each noticed. A permission without the mark of support is refused twice, at the opening and when the permissions are computed: `admin.TestSupportNeverReadsUsage` fails when both are removed, `authz.TestDecideSupport` for the second alone. |
| TM-31 | proved | run without the control | `CanGrant` that lets one missing permission pass, a key issued without the check: each noticed, the second by `admin.TestGrantSurfaceIsClosed`. |
| TM-32 | proved | run without the control | The refusal at the write and the drop at the computation: noticed by `admin.TestRoles` and `authz.TestEffectiveGranted`. |
| TM-33 | proved | run without the control | The notification of a changed role: noticed by `authn.TestCustomRolePrincipal`. `admin.TestRoleChangeBound` passes on the code as it is and was not run against the change. |
| TM-34 | proved | run without the control | The check on what is removed: noticed by `admin.TestNoEscalationAssignments`; `admin.TestSeparationOfDuties` still passes. |
| TM-35 | proved | run without the control | The switch, the permission still held by the actor, the expiry, the visibility for the tenant: each noticed. The constraint of 24 hours in the table: `isolation.TestSupportActionVisibility` still passes and no test was found that names the constraint; a second control holds, the configuration refuses more than 24 h (`config`, the bounds of `support.max_duration`) and an opening more than the configuration (both read). |
| TM-36 | proved | run without the control | Another answer when there is no action: noticed by `admin.TestSupportPrincipal`. `isolation.TestCrossTenantIndistinguishable` still passes, it proves the answers of the database. |
| TM-37 | proved | run without the control | The permissions shown taken from another source: noticed by `admin.TestMeMatchesTheHook`. |
| TM-38 | proved | run without the control | A name taken out of the list of the migration is noticed by `repo.TestBuiltinNamesInMigration`. The two prefixes are refused twice, by the administration and by the table: `admin.TestRoles` fails only when both are removed. |
| TM-39 | proved | run without the control | Dialled address not checked, link-local range, platform address, IPv6 metadata address, proxy of the environment: each noticed by its named test. |
| TM-40 | proved | run without the control | Class of the endpoint ignored, a private range made public, a webhook on a metadata address: each noticed. |
| TM-41 | fixed | run without the control | Two `model` members, a name that differs in case, a list of other models, a tool with a model: each noticed. |
| TM-42 | proved | run without the control | Size of the dataset and redirects: noticed by `genaiprices.TestParse` and `catalog.TestFetch`. The check that the URL is `https`: `catalog.TestFetch` has no case for it and still passes; a second control holds, the public transport of the egress guard refuses `http` (`egress.TestPreflight` fails without it). |
| TM-43 | proved | run without the control | The credential of the caller left beside the provider's, and the credential in another header, the address of the credential not compared (`gateway.TestCredentialOfAnotherAddress`, `e2e.TestCredentialGoesToItsAddressOnly`); the body of an answer not masked, a header that holds the credential kept (`gateway.TestTheAnswerNeverHoldsTheCredential`); the address taken from a statement, or following the catalogue (`migrations.TestMigration0051`): each noticed. |
| TM-44 | proved | run without the control | Request allow-list, header named in `Connection`, response allow-list, trailers: each noticed. |
| TM-45 | proved | run without the control | The body of a call in a line of the log: noticed by `gateway.TestTelemetryCanaries` and `e2e.TestGatewayCanaries`. |
| TM-46 | proved; residual accepted | run without the control | One request more than the limit: noticed by `limits.TestReserveAtomic` and `gateway.TestParallelLoad`. |
| TM-47 | proved; residual accepted | run without the control | A refusal by a budget ignored: noticed by `gateway.TestNoPrice` and `gateway.TestParallelBudget`. |
| TM-48 | proved | run without the control | An unknown path served: noticed by `gateway.TestEndpointNotSupported`. |
| TM-49 | proved | run without the control | Size of the body, duration, a store of limits that fails, size of the headers, no share for a tenant, and a refusal for the share that makes the instance not ready (`gateway.TestSlowCallsOfOneTenant`): each noticed. |
| TM-50 | proved; residual accepted | run without the control | The append-only trigger removed, a deletion granted, a hash over another position: noticed by `isolation.TestAuditIsAppendOnly` and `isolation.TestAuditChainSeal`. The retention that goes past a row to keep is noticed by `reports.TestRetentionStopsAtTheFirstRowToKeep` in the logs of the platform, of a tenant and of a deleted tenant, and by `store.TestOrganizationRetentionStopsAtTheFirstRowToKeep` in that of an organization. |
| TM-51 | proved | run without the control | An action pinned by tag: noticed by `repo.TestActionsPinned`. |
| TM-52 | proved | run without the control | Metadata read before authentication, nine entries, a value that is not ASCII: each noticed. |
| TM-53 | proved | run without the control | A read grant for the gateway, the append-only trigger removed: each noticed. |
| TM-54 | proved | run without the control | Noticed: negative numbers, a 33rd entry, a key outside the alphabet (`family.TestFlattenUsage`; the seeds of `family.FuzzFlattenUsage` notice the first and the last). `isolation.TestUsageRecord`: read |
| TM-55 | proved | run without the control | Noticed: metrics for any principal (`e2e.TestScrapeEndpoint`), the permission in a support session (`authz.TestMetricsPermission`) |
| TM-56 | proved | run without the control | Noticed: redaction by shape (`telemetry.TestRedactingHandler`), by name (`telemetry.TestRedaction`), an attribute that is not in the reference (`repo.TestLogReference`) |
| TM-57 | proved | run without the control | Noticed: a redirect followed (`telemetry.TestExport`), a queue that waits for the collector (`telemetry.TestCollectorNeverBlocks`). Certificates and addresses are the guard's (TM-39): read |
| TM-58 | proved | run without the control | Noticed: an event with no bound (`openai.TestStreamReaderBounded`, `anthropic.TestStreamReaderBounds`), a reader that panics, the value of its panic in the log (`gateway.TestReaderFailsSoft`). The three fuzz targets ran 20 s each with no failure; `anthropic.FuzzAnthropicStreamReader` made 16 executions only |
| TM-59 | proved | run without the control | Noticed: the class of an error (`vault.TestTransitErrorClasses`), the size of a document and of a key set (`jwks.TestLimits`), the size of a token answer and a server error (`oidc.TestCodeExchange`). The three fuzz targets ran 20 s each with no failure |
| TM-60 | fixed; residual accepted | run without the control | Noticed: publishing that does not wait for the verification, a command that names the tag and not the digest, the signature of the tag not checked (`repo.TestReleaseVerifiesWhatItPublishes`), no signing at all (`repo.TestReleaseWorkflowShape`), a digest that the chart ignores (`chart.TestImageByDigest`). With the signing of one of the two images removed no test fails; the job that verifies before the publishing would then stop the release (read) |
| TM-61 | test added; residual accepted | run without the control | Noticed: a certificate that is not verified (`main.TestValkeyTLS`), the warning (`config.TestStoreTLSWarning`), a script that needs a command outside the list (`limits.TestSharedACL`). `repo.TestReplicasCompose` now holds the whole ACL of the reference. `valkey.TestSentinelDiscovery`: not runnable here, needs a Sentinel |
| TM-62 | proved; residual accepted | run without the control | Noticed: a name in a key (`limits.TestSharedCanary`, `limits.TestStoreKeys`), keys that are not one to one (`limits.TestStoreKeys`). `compose.TestReplicasCanary`: not runnable here, needs the images of the reference |
| TM-63 | proved | run without the control | Noticed: a negative amount and an index out of range in a reply (`limits.TestDecodeReplies`; the seeds of `limits.FuzzDecodeStoreReply` do not hold the first), a status that the code does not know (`repo.TestLuaScripts`). The fuzz target ran 20 s with no failure |
| TM-64 | proved | run without the control | Noticed: a window with no lifetime (`limits.TestSharedKeysExpire`), a slot not free at its expiry (`limits.TestSharedExpiry`), a full store taken for one that is away (`limits.TestFallbackStoreFull`), no warning for another eviction policy (`limits.TestSharedWarnsOfEviction`). `repo.TestReplicasCompose`: see TB-9 |
| TM-65 | proved; residual accepted | run without the control | Noticed: a settle of another generation (`limits.TestSharedGeneration`), counters loaded without the ledger (`resolver.TestStoreRestartedEmpty`), a fold that loses what it folds (`limits.TestSharedEqualsLedger`) |
| TM-66 | proved; residual accepted | run without the control | Noticed: a request after its time (`limits.TestLoadServerDrops`), a queue with no bound (`limits.TestLoadQueue`), a request for each caller and not for each tenant (`limits.TestRemoteEnsure`), a secret in the answer of a health listener (`topology.TestSplitCanary`). Four loads at a time and the lock of a tenant: read |
| TM-67 | proved; residual accepted | run without the control | Noticed: more than 64 counters, too many bytes (`limits.TestLoadRequestWire`), an unknown member (`limits.TestLoadServerDrops`). The fuzz target ran 20 s with no failure |
| TM-68 | proved | run without the control | Noticed: any newer schema accepted (`migrate.TestAcceptNewerSchema`, `store.TestReadyOnNewerSchema`, `upgrade.TestIncompatibleNextIsRefused`) |
| TM-69 | proved | run without the control | Noticed: a Secret rendered (`chart.TestRenderedObjects`), the secrets of the other roles mounted (`chart.TestMountsByRole`), more privileges allowed, the token of the service account (`chart.TestSecurityContext`), a key that the chart sets given again (`chart.TestManagedKeys`). On the rendered chart; not in a cluster |
| TM-70 | proved | run without the control | The password mounted in the runtime pods, a job that is tried again: each noticed. An egress rule of the job with neither address nor port: `chart.TestNetworkPolicies` still passes, since it reads the ports that a rule lists; the comparison with the stored render, `chart.TestAutoscalerOffIsTheChartOfBefore`, fails. The row now names `chart.TestAutoscalerOffIsTheChartOfBefore`. |
| TM-71 | proved | run without the control | Authorities of another registration accepted: noticed. |
| TM-72 | proved | run without the control | A header read as a certificate: noticed. |
| TM-73 | proved | run without the control | A certificate alone accepted: noticed. |
| TM-74 | proved | run without the control | The refusal at the start, the readiness of a running cell, the pin of the store and of the authentication together: each noticed. The pins of the administration were read. |
| TM-75 | proved | run without the control | A key of the cell written in the bundle: noticed by `cells.TestMoveCanary`. |
| TM-76 | test added | run without the control | A flag that takes the password, and an export without its audit row (`move.TestOrganizationExport`, which the row names now): each noticed. That the user can bypass row security is checked by every command, now held by `move.TestOrganizationExportPreconditions`. The upgrade that is not complete, and the guide, were read. |
| TM-77 | proved; residual accepted | run without the control | The record files not compared, the name, the key in the key service, the tenants not locked, the digest of the receipt: each noticed. The state and the list of the tenants are held twice, by their own checks and by the comparison of the record files: with both removed the release of an organization that serves succeeds, and so does, in a probe written for this review, one with a tenant added. A receipt of another manifest is refused by the digest too. The count to zero: a step of the deletes left out is refused by it. |
| TM-78 | proved | run without the control | The sealed secrets not opened under the new wrapping: noticed by `move.TestOrganizationRewrapChecksTheSecrets`. The canary scan as TM-75. |
| TM-79 | proved | run without the control | An organization that exists, a tenant that exists, the pin, the ledger: each noticed. |
| TM-80 | proved | run without the control | A certificate past its time accepted: noticed. |
| TM-81 | proved | run without the control | Another certificate, no certificate: each noticed, the first by `e2e.TestCertificateBoundToken` too. |
| TM-82 | proved | run without the control | The flag ignored, a malformed `cnf` ignored: each noticed. |
| TM-83 | proved; residual accepted | not runnable here | `idp.TestKeycloakCertificateBoundToken` needs the image of Keycloak. The control was removed with other tests: a registration with no authority, and a certificate that is not for a client, are noticed by `authn.TestTokenBinding`. |
| TM-84 | proved | run without the control | A registration with no authority accepted: noticed by `authn.TestTokenBinding`, which the row names now. The second check, of a pool that is nil, is behind the first; `authn.TestVerifyClientCertificate` has no case for it. |
| TM-85 | proved; residual accepted | run without the control | The fingerprints left out of the audit row: noticed by `admin.TestIssuerCertificateBinding`. |
| TM-86 | proved; residual accepted | run without the control | Noticed, each control alone: file digest and extra file (`move.TestBundleFileDigests`), manifest digest (`move.TestManifestDigestGiven`, `credentialbroker.TestMoveOfAConsentedConnection`), digest at the read (`move.TestFileReplacedDuringImport`), refusals of the import (`move.TestOrganizationImportPreflight`; for identifiers and names a unique constraint also holds), comparison at the release (`move.TestOrganizationReleaseGuards`) |
| TM-87 | proved; residual accepted | run without the control | Noticed: a configuration that reads the password of another role (`config.TestSecretsByRole`, `topology.TestSplitCredentials`), a process that opens the pools of every role (`main.TestProcessOpensOnlyItsPools`), a pod that mounts the secrets of the other roles (`chart.TestMountsByRole`), a policy with a port or a destination that is not of the role (`chart.TestNetworkPolicies`, on the rendered chart; the enforcement in a cluster was not run) |
| TM-88 | proved | run without the control | Noticed: pin that always allows, and an answer kept from a transaction that was rolled back (`store.TestOrganizationPin`); count of what is outside the pin (`store.TestCellOutside`); pin of authentication (`authn.TestOrganizationPinRefusesOtherOrganization`; the store then refuses as a second control). The refusal of the administration is held by `admin.TestOrganizationPinnedCellAdministration`, which notices and which the row does not name |
| TM-89 | proved; residual accepted | run without the control | Noticed: key marked destroyed without the key service, missing audit row (`vault.TestOrganizationTransitErasure`), each policy file widened (`transit.TestOrganizationPolicyFilesAreTheDoublesPaths`), a key that existed not recorded as adopted (`vault.TestOrganizationTransitKeyAdoption`), a key of another type or exportable accepted (`transit.TestOrganizationKeysDouble`), the keys that organizations' own keys wrap treated as lost, and the operator's word that they are lost too ignored (`transit.TestRecoveryKeepsTheKeysOfOrganizationsDouble`). Against the double of the key service only |
| TM-90 | test added; residual accepted | run without the control | Noticed: client secret in the log, in an audit row (`signin.TestSigninCanary`), reseal that skips the provider (`vault.TestResealOfTheSigninProvider`). A secret sealed for another purpose does not open, and the sign-in fails. `signin.TestSigninCanary` now searches the columns of bytes too |
| TM-91 | test added; residual accepted | run without the control | The control is in the code and was run with additional assertions. The named test needs them too: done (F-70) |
| TM-92 | test added; residual accepted | run without the control | Noticed: key set read from an unlisted private address (`signin.TestEgress`), literal private issuer accepted (`signin.TestPutSigninProvider`), an unknown organization that answers differently (`signin.TestOrganizationRefusals`). The control of the token endpoint is in the code and was run with additional cases; `signin.TestEgress` needs them too: done (F-70) |
| TM-93 | proved; residual accepted | run without the control | Noticed: tenant of another organization bound and path of another organization taken as the caller's own (`admin.TestOrganizationOperationsAreIsolated`, `governance.TestGovernanceRoutesAreIsolated`), policy without the organization (`isolation.TestOrganizationTableMatrix`), policy that opens a tenant table to an organization session (`isolation.TestOrganizationSessionSeesNoTenantRow`), function without its filter (`isolation.TestOrganizationDefinerFunctions`). The refusal of another organization is held twice: with the check of the path removed, the authorization decision still answers as for an unknown resource |
| TM-94 | proved | run without the control | Noticed by both `admin.TestIdentityIsMappedOnce` and `isolation.TestIdentityMappingRules` |
| TM-95 | proved; residual accepted | run without the control | Noticed: account or key of the platform or of an organization let through to inference (`gateway.TestAccountsNotForInference`); token accepted on the administration listener without `tokens.admin_listener`, and token of a disabled account accepted (`authn.TestTokenOnAdminListenerOfAccounts`). |
| TM-96 | test added; residual accepted | run without the control | Noticed: address not validated when written (`governance.TestOrganizationWebhookAPI`), redirect followed, private address reached (`outbox.TestDeliver`), delivery signed with another key (`outbox.TestOrganizationDelivery`), secret in the log (`governance.TestOrganizationWebhookCanary`; the logger also removes the shape of a signing secret, a second control). `governance.TestOrganizationWebhookCanary` now searches the columns of bytes too |
| TM-97 | test added; residual accepted | run without the control | Noticed: report not summed by organization (`governance.TestPlatformUsageReport`), values of a platform limit in the refusal (`gateway.TestRefusalOfEachLevel`), an organization that may read usage detail (`governance.TestOrganizationReadsNoDetail`, by the route of the metadata keys). The routes of the records, the report and the export were refused when asked; `governance.TestOrganizationReadsNoDetail` now asks the routes that exist |
| TM-98 | test added; residual accepted | run without the control | Noticed: the list of networks not compared (`egress.TestWithin`, `call.TestClasses`), the address of a name not checked when dialled, a forbidden address inside a list (`egress.TestWithin`), the class of the connection ignored (`call.TestClasses`, `call.TestProxy`), the class of the token address ignored (`call.TestTokenAddresses`, `call.TestApplicationAddresses`), the refused address told to the caller (`call.TestClasses`), no warning behind a proxy (`config.TestBrokerProxyWarning`). The other written forms of an address are held by `egress.TestClassify`, which the row names now. What the caller is told: `call.TestClasses` needs one more assertion: done (F-70) |
| TM-99 | proved | run without the control | Noticed: dot segments plain and encoded (`call.TestTargetPathSafety`, `call.FuzzTarget`), control bytes, a backslash read as a separator (`call.TestTargetPathSafety`), bytes of the query (`call.TestTargetQueryBytes`), base path (`call.TestTargetJoin`), decoded target, host of the caller, forwarding headers (`call.TestHostAndRequestLine`). |
| TM-100 | proved | run without the control | Noticed: `Authorization`, `Cookie` and proxy headers of the caller let through (`call.TestInboundCredentials`), `_` not read as `-` (`call.TestRequestHeadersUnderscore`), headers that `Connection` names kept (`call.TestRequestHeaders`), the caller's copy of the connection's header kept (`call.TestInjection`), the credential not sent (`call.TestCalendarMethods`) |
| TM-101 | proved; residual accepted | run without the control | Noticed: echo in a header (`call.TestEcho`, `instance.TestBrokerCanary`), encoded echo (`call.TestEchoEncoded`), redirect followed (`call.TestRedirects`), cookies (`call.TestResponseHeaders`), trailers (`call.TestResponseTrailersAndRequestID`). Informational answers are held by `call.TestMethods`, which the row names now. A switch of protocol is refused by a second control, the proxy of the standard library, when the first is removed |
| TM-102 | proved | run without the control | Noticed: the tenant in the line of a call, the path in a span (`call.TestNoTenantData`), a read grant on a sealed column (`credentialbroker.TestColumnPrivileges`), a secret in an audit row (`cbadmin.TestCanary`), a secret or a code in the log (`instance.TestBrokerCanary`, `instance.TestBrokerConsentCanary`, `instance.TestBrokerLifecycleCanary`). The export was read |
| TM-103 | proved; residual accepted | run without the control | Noticed: nothing discarded (`cbadmin.TestChangeOfDestinationDiscards`), the trigger removed (`credentialbroker.TestGuard`), a race that is not seen, a write that takes no lock (`credentialbroker.TestCredentialAndDestinationDoNotRace`; `cbadmin.TestWritesAgainstChangesOfAddress` still passes, because the other triggers refuse), a token stored for old settings (`call.TestSettingsChangedDuringRenewal`, when both the condition and the deletion of the grant are removed: each holds alone). The client secret asked again is held by `cbadmin.TestOAuthApplications`, which the row names now. |
| TM-104 | proved | run without the control | Noticed: permission not asked (`call.TestPermission`), list of the connection not asked, from the database and from memory (`call.TestResolve`), refusals that differ (`call.TestConnectionRefusals`), access given without a grant (`cbadmin.TestAccessIsAGrant`), row policy opened (`isolation.TestBrokerTablesIsolation`, `cbadmin.TestCrossTenant`) |
| TM-105 | proved; residual accepted | run without the control | Noticed: a failure of the record ignored, the record after the call (`call.TestRecordBeforeForward`), the steps in another order (`call.TestOrderOfSteps`), rows missing from the list (`cbadmin.TestListConnectionCalls`) |
| TM-106 | proved; residual accepted | run without the control | Noticed: no bound of the instance, no share (`call.TestTenantShare`; `call.TestCap` still passes without the bound, because the share refuses), mark ignored, mark not sent (`call.TestCallThatComesBack`), size of a body declared and not declared (`call.TestRequestBody`), deadlines of the caller, `max_duration` (`call.TestStalledCaller`), a database connection held (`instance.TestBrokerStarvation`) |
| TM-107 | test added; residual accepted | run without the control | Noticed: versions of the settings and of the application, state used twice, state that expired, no verifier (`call.TestConsentBinding`), no challenge, an earlier start that stays, a longer life, the return address not checked (`cbadmin.TestStartConsent`), an exchange overtaken (`call.TestConsentOvertaken`), a redirect for an unknown state (`call.TestCallbackUnknownState`), a member given twice (`call.FuzzParseReturn`), the starts past their time not deleted (`migrations.TestConnectionHygiene`). The size of the state is in the code; `cbadmin.TestStartConsent` now asserts it. |
| TM-108 | test added; residual accepted | run without the control | Noticed: no lease (`call.TestOneRenewalAtATime`, `call.TestLease`, `instance.TestBrokerTwoInstancesOneRefresh`), a lease that never ends (`call.TestLease`), a stop or a revocation during the exchange (`call.TestConsentOvertakenByOversight`), a refused refresh token kept (`call.TestRefreshLost`). The condition under which a result is stored is in the code; `call.TestLateResultIsNotStored` now has the case. |
| TM-109 | test added | run without the control | Noticed: redirect followed, a compressed answer asked for (`oauth.TestTokenRequests`), a body over the limit accepted, a second object, the alphabet of a token (`oauth.TestParseAnswer`). `error_description` is held by `oauth.TestClasses`, and the alphabet of a refresh token by `oauth.TestParseAnswerRefresh`; both notice and the row names them now. Without the time limit `oauth.TestClasses` does not end, and fails by the limit of the test run. The bound on what is read has its case in `oauth.TestClasses` |
| TM-110 | proved | run without the control | Record and purpose taken out of what the seal is bound to, the function given to other roles, the list of all organizations, the permission to write exchanged: each noticed. Two controls are held twice. The function that gives the sealed secret without its tenant condition: `vault.TestOpenTenantOrganizationSecret` still passes, the organization of the record is compared and its key is one that the other organization does not have; `call.TestTwoTenantsOneApplication` fails. The separation of the two tenants of one application: noticed by the same test. The organization of the path not compared by the handler: the authorization before it answers the same 404; with both removed `cbadmin.TestOAuthApplicationAccess` fails. |
| TM-111 | proved; residual accepted | run without the control | Tenant of another organization, an auditor who revokes (platform and organization), who did it, what a revocation destroys, a consent without expiry, the notification of the other instances: each noticed. The reason that the tenant reads: the four tests that the row names for `cbadmin` still pass, `cbadmin.TestPlatformOversightReadAndDisable` fails; the row names it now. The application of another organization in the list of connections: a second control holds, the list goes only through the tenants of the caller's organization. |
| TM-112 | proved | run without the control | Rows left by a deletion (connections, credentials, consents, revocations), fingerprint and tokens in a bundle, consents that travel, rows left at the source, credentials, grants and applications after a lost key: each noticed. Started consents and queued revocations after a lost key, and the numbers that the script reports: `instance.TestBrokerLostKeyRecovery` still passes, `vault.TestLostKeyRecovery` fails; the row names it now. The number of fields of a row in a bundle: `credentialbroker.TestMoveCheckSecrets` stops with a panic without the check, not with an assertion. |
| TM-113 | proved | run without the control | Creation before the upgrade is complete, assignment of the shadowed name, the constraint on the name and that it is not validated, a missing notification, another `compatible-from`: each noticed. |
| TM-114 | proved | run without the control | A user added after the request, a user of nobody, the deletion of the platform, the lock of the organization at a creation and at a rotation, the erasure beside a writer, a deadlock as 500: each noticed. The lock at a change of the state is noticed by `store.TestOrganizationRowLockLetsTheAuditLogThrough`, which the row names now; the user added later by the test of the package `store` only. |
| TM-115 | test added; residual accepted | run without the control | Plain `http` anywhere, `https` without a certificate, TLS 1.0, another authority, files of the certificate that do not go together, the address of the chart, the sidecar at the worker, a redirect: each noticed. The check of the address dialled and the proxy of the environment are noticed by `egress.TestNameResolvingToLinkLocal`, which the row names now. `egress.TestNameResolvingToLinkLocal` now has the recognizer over `http`, and `chart.TestRecognizerSidecar` the address of the sidecar. `recognizer.TestT1894TLS` and `compose.TestRecognizerOverride` are not runnable here: the images of Pandokos and of the recognizer are missing. |
| TM-116 | proved; residual accepted | run without the control | Order, positions, score, number of results, data after the document, version of the contract, digest of the model, a body in a line of the log or in an error, bytes on an idle connection, a second request: each noticed. |
| TM-117 | proved | run without the control | The variable and the call that turn the telemetry off: noticed by `repo.TestRecognizerTelemetryOff`. The other controls were read; the four tests that prove them are not runnable here, the image of the recognizer is missing. |
| TM-118 | test added | run without the control | Base image without a digest, download without a checksum, packages without hashes or not as wheels, a changed `model.lock`, signature, its verification, the scan, the order of the release jobs, the nightly scan: each noticed. The comparison of the built model and the digest in the label are proved by `recognizer.TestT1893HardeningAndIdentity` alone, not runnable here. The checks of the release job on the recognizer image are now held by `repo.TestRecognizerPipeline`. |
| TM-119 | proved; residual accepted | run without the control | Size of the request, its time, size of the answer, one request for each call, the refusal without a recognizer, the state shown by the probe: each noticed. The limits inside the recognizer were read: `recognizer.TestT1890QueueAndTime` is not runnable here, the image is missing. |
| TM-120 | proved; residual accepted | run without the control | Values not sealed, fingerprint of another value, index without the scope or without a key, name of an erased scope in clear or as a plain hash, a statement that takes a value: each noticed; a value in clear is noticed by `drill.TestBackupsHoldNoPersonalValue` too. The domain exchanged for that of the provider credentials: no test notices, and a second control holds, a value is bound to its row and names its token. |
| TM-121 | proved | run without the control | The token inside the value, the identifier of the row, the check of a move, the line with the cause: each noticed. The tenant taken out of what the seal is bound to is noticed by `vault.TestSealOpen` only; a second control holds, each tenant has its own data key. |
| TM-122 | proved | run without the control | Forced row security and the tenant policy removed, `tenant_open` removed, a cascading key, a sealed column for the worker, the export headers for the administration role, a wider deletion for the gateway: each noticed. The tenant check of the two audit functions, when it alone is removed, is held by a second control: the row policy of the tables they write; with both removed `pseudonymization.TestGatewayRoleIsolation` fails. `TestRestore` and `TestPermissions` still pass with an open policy on the entries: the isolation is held by the other named tests. |
| TM-123 | proved | run without the control | The permission of protect, restore, erase and export exchanged, the role given restore or given to members, the refusal to grant more than one holds removed, the reserved name removed: each noticed. |
| TM-124 | proved; residual accepted | run without the control | A value in the answer of `checkTexts`: noticed by `TestCheck`. The permission of `restoreTexts` exchanged: noticed by `TestPermissions`. A typed token of the scope left as it was written: the three tests that the row named still pass, `scope.TestInvariants` and `scope.TestGoldenTraces` fail ("a token typed by a user came back as a value"); the row names `scope.TestInvariants` now. |
| TM-125 | proved | run without the control | Restore, strict refusal and export without a row, a row written after the values, more than 200 tokens a row, the name of the scope in a row, a third member in a row of the export: each noticed. |
| TM-126 | proved | run without the control | The texts of a call in a line of the log, a member of a request named in a refusal, a stored answer for an `Idempotency-Key`, the name of a scope in the address: each noticed, the line also by `upgrade.TestPersonalCanaryAcrossVersions`, which passes on the code as it is with the binary of the previous release. `compose.TestRecognizerPersonalCanary` is not runnable here: the images of Pandokos and of the recognizer are missing. |
| TM-127 | proved | run without the control | Lock of the scope, second run after a violation, repeated read, order of the locks, retired name, second computation: each noticed. The two unique indexes: `psstore.TestUniqueConstraintIsTheLastDefence` still passes without them, because both writes plan the same token; `pseudonymization.TestSchema` fails for each of them. The trigger on the counters is noticed by `TestSchema` too. The row names `TestSchema` now. |
| TM-128 | proved | run without the control | Characters, entries, people, scopes of a tenant, scopes of a group, depth, entries of token-shaped input, parts of a text, wait for a lock, 30 seconds: each noticed. A refusal that commits its transaction changes nothing, and is not noticed: the call is refused before that transaction starts. |
| TM-129 | proved; residual accepted | run without the control | Erasure of the named scope only, another restore mode in the group, the clear name kept, a used entry removed by retention, an entry deleted meanwhile, a declared name that lost a word: each noticed by a named test (the clear name by `pseudonymization.TestCanary`, which this row does not name). The words taken for an erased word: the named tests still pass, `scope.TestSimilarWords` and `scope.TestGoldenTraces` fail, and a foreign key without cascade is behind them. |
| TM-130 | proved; residual accepted | run without the control | Permission, state of the tenant, row of the piece before its values, the option, the warning, the mode of the files: each noticed. |
| TM-131 | proved; residual accepted | run without the control | The steps for the entries, the policies and the days of exempt traffic removed one by one, the count of what is left, the gate of the upgrade: each noticed; without the step for the entries or for the days, the deletion of the tenant does not complete, which is what the row promises. |
| TM-132 | proved | run without the control | A column, the counters, the opening of an entry and of a policy, the two gates: each noticed by a named test (the counters by `cells.TestOrganizationMoveWithVaults` too). The comparison of an opened value with the token of its row: the named tests still pass, `psstore.TestCheckOfAMove` fails; the row names it now. |
| TM-133 | proved; residual accepted | run without the control | Six steps of the recovery script removed one by one, and a script that removes what a kept key opens: each noticed by one of the three recovery tests. The entries left in place are noticed by `drill.TestRestoreWithAVault` too, and a value in a row of the audit log by `drill.TestBackupsHoldNoPersonalValue`. |
| TM-134 | proved | run without the control | Noticed: the gate of the direct API (`pseudonymization.TestGateOfTheUpgrade`) and of the policies (`pseudonymization.TestPolicyGateOfTheUpgrade`); the reserved role name taken out, and added with validation of the old rows (`pseudonymization.TestReservedRoleNameKeepsAnOldRole`, `migrations.TestUpgrade0039`); stored values that a changed key derivation can no longer open (`upgrade.TestUpgradeToTheVault` from v0.7.0, `upgrade.TestPersonalCanaryAcrossVersions` with the next build); a value written to the standard error (`upgrade.TestPersonalCanaryAcrossVersions`). The gate of the text export is held by `pseudonymization.TestExportWaitsForTheUpgrade`, and now by `pseudonymization.TestGateOfTheUpgrade`, which the row names |
| TM-135 | test added; residual accepted | run without the control | Noticed: an unknown string sent as it is, a member written twice (`anthropic.TestNoWayToPassUnseen`, `openai.TestNoWayToPassUnseen`), a row of text made structure (`anthropic.TestEveryTextRowIsDecided`), an unknown member exported (`openai.TestUnknownMemberIsProtectedAndNotExported`). An unknown type not counted as unreadable, and the case of a member name: held by `anthropic.TestUnreadableAndKept` and `openai.TestRandomBodies`, which the row names now. Bytes that are not UTF-8: now held by `anthropic.TestNoWayToPassUnseen` and `openai.TestNoWayToPassUnseen` |
| TM-136 | proved | run without the control | Noticed: failure or panic of the policy read, the vault or the record of exempt traffic taken as "no protection", a text in the error (`psgateway.TestDependenciesFail`); a recognizer that is away or not configured (`psgateway.TestRecognizerFails`); a body that cannot be written protected (`gateway.TestProtectionThatFails`); a refusal that forwards, or has another form (`gateway.TestRefusalsInTheFormOfEachFamily`); policy and recognizer through the listener (`pseudonymization.TestGatewayDependencyFails`). The bound of time is held by `psgateway.TestBounds`, which the row names now. The gateway also refuses a port that answers nothing or a state it does not know: no test removes this; the only port of the program cannot answer so (read). |
| TM-137 | proved; residual accepted | run without the control | Noticed: unreadable content, embeddings and readable reasoning without a scope, a scope that the policy requires, a searched text, metadata (`psgateway.TestDecision`); a body that cannot be protected, numbers for embeddings (`psgateway.TestUnprotectableAndEmbeddings`); the default of the scope (`pseudonymization.TestGatewayScopeRequiredByDefault`). State kept at the provider is held by `pseudonymization.TestGatewayUsageRecord`, which the row names now. An operation with no row is refused twice, by the gateway and by the module: with the second refusal removed no test of the module fails. |
| TM-138 | proved | run without the control | Noticed: the port told the model of the caller (`gateway.TestWhatThePortIsTold`), an exempt model of another provider or with other models allowed (`psgateway.TestDecision`), no audit row (`psgateway.TestExemptRows`), a row that cannot be written ignored (`pseudonymization.TestGatewayExemptModel`). The two headers of protection are taken off the request and are also outside the list of headers that a family forwards: with the first removed nothing leaves. "Other models may answer" not told to the port: no test fails, and the earlier refusal of TM-41 holds |
| TM-139 | test added | run without the control | Noticed, each alone: kinds, patterns, terms, allow list, ordinary words, unreadable, exempt models, a content that cannot be read (`policy.TestWeaker`), a removed policy and the comparison with none (`policy.TestWeakerAgainstNone`), a new policy with no scope (`policy.TestCreated`); a changed and a deleted policy, a binding, the default moved or taken away, the permission asked for, the fields in the audit row (`pseudonymization.TestWeakeningThroughTheAPI`); the permission in a support session (`pseudonymization.TestPolicyPermissions`). The scope no longer required is held by a test of another name, `pseudonymization.TestScopeRequiredByDefault`. `analyse` and the scope no longer required are now held by `policy.TestWeaker` too. `policy.TestWeakerProperties` passed in all of them |
| TM-140 | proved; residual accepted | run without the control | Noticed: the 256 bytes, the 200 instructions, an unbounded repetition (`policy.TestExpressionBounds`), the 400 instructions together, at the check and at the compiling (`policy.TestSlowShapesAreBounded`), the work of one text and of a call (`detect.TestScanEachBoundsEachText`), the end with the context (`detect.TestScanEachEndsWithTheContext`). The number itself (36,000,000) is held by `detect.TestScanWorkBound` |
| TM-141 | proved | run without the control | Noticed: every token of the scope restored (`psgateway.TestOnlyIssued`), sessions that share what was issued (`psgateway.TestSessionsDoNotShare`), a table of the vault without its rule for each tenant (`pseudonymization.TestGatewayRoleIsolation`) |
| TM-142 | proved | run without the control | Noticed: a word of the caller restored (`psgateway.TestBareOfTheRequest`, `psgateway.TestBareTokenOfTheCaller`), a bare token in a text that says the request again (`psgateway.TestBareOfTheRequest`), bare tokens never restored (`pseudonymization.TestGatewayTokenWithoutBrackets`). A token inside a longer word is held by `psgateway.TestBareInProse`, which the row names now. |
| TM-143 | proved | run without the control | Noticed: documents held without a bound (`psgateway.TestHeldDocuments`), a stream that goes on after its error, an error with no event (`gateway.TestHeldTextOverItsBound`), a whole answer sent though it cannot be restored or recorded (`gateway.TestProtectionThatFails`), an answer of another status restored (`gateway.TestEveryRouteAsksThePortOnce`), arguments not restored or cut (`wire.TestHostileArguments`), an event given in pieces (`wire.TestCutAtEveryByte`). Held by tests of another name: an encoded answer (`gateway.TestEncodedAnswerOfAProtectedCall`), an event over its bound (`wire.TestStreamThatCannotGoOn`), prose (`psgateway.TestProseInPieces`). The 16 MiB of a whole answer: 502 in a run at 17 MiB, 200 at 15 MiB; with the check removed no test fails, and a second control holds, the reading stops at the same size and the cut answer is refused Prose held without its bound is now noticed by `psgateway.TestHeldDocuments`, which the row names. |
| TM-144 | test added; residual accepted | run without the control | Noticed: a restored form with no row, bare tokens not counted, a form recorded as it was written (`psgateway.TestEveryRestoredFormIsAudited`), a whole answer given though its row was not written, a stream that does not say so (`pseudonymization.TestGatewayAuditRowNotWritten`), no row at the end of a stream (`pseudonymization.TestGatewayAuditRows`). Tokens in a document are held by tests of another name (`psgateway.TestCounts`, `psgateway.TestCanonicalForms`). The count of the forms with an escape, and of those in a document, is now held by `psgateway.TestEveryRestoredFormIsAudited` |
| TM-145 | proved | run without the control | Noticed: a scope name in the log, a value in an error body (`gateway.TestCanaryOfTheOutputs`), the text of the request kept (`gateway.TestStateHoldsNoClearText`), a comma or other characters in the header, no header of the state (`gateway.TestProtectionHeaders`), the two bounds of the list (`psgateway.TestNearMissesRememberedHaveABound`), a scope name in the log of the direct API (`pseudonymization.TestCanary`), the counts of the usage record (`pseudonymization.TestGatewayUsageRecord`). Held by tests of another name: the value of a panic (`gateway.TestProtectionThatFails`), metadata of a call that ends early (`gateway.TestMetadataOfACallThatEndsEarly`). A value given to the audit is refused by the database as well. The metadata of a refused call are dropped twice: with the first removed no test fails. The value of a panic and unsearched metadata are now noticed by `gateway.TestCanaryOfTheOutputs`, which the row names. |
| TM-146 | proved; residual accepted | run without the control | The original text copied, the restored answer copied, the copy of an exempt call, the export turned off by the tenant and ignored: each noticed. The check of the state is held twice: an exempt call has no copy to export either, and `gateway.TestExportOnlyOfProtectedCalls` fails when both are removed. What is never read, given to the export: `gateway.TestExportLeavesOutWhatIsNeverRead` still passes, `gateway.TestExportLeavesOutOfTheHistory` fails; the row names it now. |
| TM-147 | proved; residual accepted | run without the control | The scheme, the query, a host that is not ASCII, a numeric host, `localhost`, the check at the write, every host taken as private, the operator's headers set by a tenant: each noticed. `psexport.TestRefusedByTheGuard` builds its own transport and does not notice the class of the host; `destination.TestTransport` and `pseudonymization.TestExportPath` do. |
| TM-148 | proved | run without the control | An address changed without new headers, for the tenant and for the organization, the headers of one tenant sent to another, the whole address in the audit row: each noticed. The grant on the column was read here; part R4 removed it for TM-122. |
| TM-149 | test added; residual accepted | run without the control | The bounds of the queue and of a tenant, the turns, the rest after a failure, the panic of the exporter, a send that holds the queue: each noticed. The value of 10 s for a send is now held by `psexport.TestOneSendHasTenSeconds`. |
| TM-150 | proved; residual accepted | run without the control | First come first served in the place of the turns: noticed by `pseudonymization.TestGatewayFairShares`, and by the test of the turns, `psgateway.TestTurnsInTurn`. One memory for all tenants: the test that the row named still passes, `psgateway.TestMemory` fails; the row names it now. |
| TM-151 | proved | run without the control | An error of the provider parsed and restored, an encoded answer passed on: each noticed. The body of an error in a line of the log: the tests that the row named still pass, `gateway.TestTelemetryCanaries` fails; the row names it now. |
| TM-152 | proved | run without the control | New row. An import from the kernel to a module and between modules, a query on a table of another module from a module and from the kernel, a migration that changes another owner's table, a table without an owner, a rule of the linter with an exception, a key domain of another module, the raw key, one label for all domains, a reserved name: each noticed. |
| TM-153 | test added | run without the control | New row. No bound, a call that waits however long, the newest first, a paused call last, a refused call that reads, a place kept during the body and during the answer, a transaction without a place: each noticed. That the process gives the gate to the gateway is held by `main.TestGatewayCallsReadInTheirTurn`, added since (F-70). |
| TM-154 | proved | run without the control | New row. One round after the other, a round without its share, for tenants and for organizations, more claims than slots, claims out of turn, a request without its deadline: each noticed. |
| TM-155 | proved | run without the control | New row. The clocks not compared, or compared in one direction, the line of the default absent, or not a warning, or not wired in the process, another default, the tenants after a platform that failed, a short value without its warning: each noticed. |
| TM-156 | proved | run without the control | New row. No preflight, the completion not asked, no conversion, no lock, a function that stays, a policy that stays, a mapping lost, a definer function without its search path or open to everybody, a migration that says that the old release may run on it: each noticed. A migration that fails half way leaves nothing behind: `migrate.TestFailedMigrationRollsBack` fails without the transaction. `upgrade.TestGoingBackIsARestore` was not run. |
| TM-157 | proved | run without the control | New row. A certificate past its time or before it, a failure that empties the listener, files never looked at, a link that is changed, a key open to others, no warning: each noticed. A pair that changes while it is read is refused by the check of the pair too, and no test has that case alone. |
| TM-158 | proved | run without the control | New row. The rule off, a file without the check, the login files of the key service, the value not passed by the process, the value and the mode of the chart: each noticed. The commands of a move pass the value on; without it the loading of the configuration still refuses. |

## Residual exposures

Every exposure that the five earlier records accepted, restated once, and the three that this assessment adds. The dates are
those of the acceptance by the maintainer.

Of the 55, 6 were not looked at again. What was found for each comes with the advisories, so every row says the same.

| Exposure | Where | Accepted | This assessment |
|---|---|---|---|
| Whoever holds the token of the key service and reaches the database unwraps every data key while the token lives | TB-4, TM-24 | 2026-11-24 | stated |
| An issuer shared by several tenants separates them by the audience alone | TB-6 | 2026-11-23 | stated |
| One token cannot be revoked before it expires | TB-6, TM-04, TM-95 | 2026-11-23, 2026-12-18 | stated |
| A platform administrator can point a platform-level issuer elsewhere, or loosen its certificate binding, and act as the accounts mapped to it | TB-6, TM-85 | 2026-11-23, 2026-12-10 | stated |
| The data of a tenant is not hidden from whoever runs the hosts, the database or the backups | TB-7 | 2026-11-24 | stated |
| The Pandokos image of the Compose references follows the tag of a minor | TS-3 | 2026-11-24 | stated |
| A known username can be locked out for the lock duration | TM-09 | 2026-11-24 | stated |
| A URL with a token in its path is readable by every holder of `event_destination:read` | TM-19 | 2026-11-24 | stated |
| A backup older than a rotation opens credentials until the version of its key is destroyed | TM-26 | 2026-11-24 | stated |
| Under a support action an administrator can make an identity in the tenant and act as it | TM-30 | 2026-11-24 | stated |
| With `limits.store.kind: memory` limits are counted per instance | TM-46, TM-47 | 2026-11-24 | stated |
| With `limits.on_store_failure: allow`, rate and concurrency can reach *N* times their value while the store is away, and the period counters miss a request of the outage for a bounded time | TM-46, TM-47 | 2026-12-02 | stated |
| Whoever holds the password of the counter store and reaches it can set any counter; rate windows and slots are lost with the store | TB-9, TM-61, TM-65 | 2026-12-02 | stated |
| The owner role of the database can rewrite an audit chain; the chain shows it | TM-50 | 2026-11-24 | stated |
| The bill of materials on the release page is an unsigned copy | TM-60 | 2026-11-24 | stated |
| A crash of a fuzz target shows its trace in a public log before it is fixed | process | 2026-11-24 | stated |
| The counter store shows which tenants are active and how much they spend, to whoever can read it | TM-62 | 2026-12-10 | stated |
| The token of the scraper travels in clear on the health listener, inside the cluster | TB-10 | 2026-12-10 | stated |
| Whoever writes the counter store can make a worker do a bounded read of the ledger | TM-66, TM-67 | 2026-12-10 | stated |
| Every role holds the key-encryption key; gateway and worker share the credential of the store | TM-87 | 2026-12-10 | stated |
| There is no revocation list for client certificates; an identity provider binds a token to any certificate that its trust store accepts | TB-11, TM-83 | 2026-12-10 | stated |
| An edge that ends TLS reads what it carries | TB-12 | 2026-12-10 | stated |
| The digest of a move bundle protects as far as the operator carries it apart from the bundle | TB-13, TM-86 | 2026-12-23 | stated |
| Names of tenants are unique in the installation: a `409` can show that another organization uses one | TM-93 | 2026-12-18 | stated |
| Without a key for each organization in the key service, one token of it opens the keys of every organization | TB-4, TM-89 | 2026-12-18 | stated |
| The cost of each organization is data of the platform's auditors | TM-97 | 2026-12-18 | stated |
| While gateways of v0.4.1 and v0.5 run together, ceilings of the platform per minute and on concurrency can admit twice their value | TM-46, TM-47 | 2026-12-18 | stated |
| An event of an organization skipped after its last attempt is not delivered; the export has it | TM-96 | 2026-12-18 | stated |
| The address of an organization's webhook is readable by the holders of `organization_event:read` | TM-96 | 2026-12-18 | stated |
| An organization chooses where its people sign in, and that provider decides who they are within the roles its rules may give; discovery says that an organization has a provider | TM-90, TM-91, TM-92 | 2026-12-18 | stated |
| Whoever holds the key service token of the administration or the worker can destroy the keys of every organization | TM-89 | 2026-12-18 | stated |
| A key in the key service that no row uses is listed and not destroyed | TM-89 | 2026-12-18 | stated |
| Cells that share a key service, mount and prefix share the key of an organization; destroying it at one destroys it for the other | TM-89, TM-77 | 2026-12-18 | stated |
| A service that writes the credential in the body of an answer gives it to the caller of a connection | TM-101 | 2026-12-23 | stated |
| Behind `upstream.proxy.url` the address reached is the proxy's to refuse, for connections and for the export of text | TB-14, TB-19, TM-98, TM-147 | 2026-12-23, 2026-12-24 | stated |
| A person can enter a secret again without reading the changed address | TM-103 | 2026-12-23 | stated |
| Whoever opens the authorization address decides the account of a connection | TB-15, TM-107 | 2026-12-23 | stated |
| A rotated refresh token lost before the commit costs a new consent; revocation at the provider is best effort | TM-108 | 2026-12-23 | stated |
| A stop from outside is not a lock, and the record of a call has no outcome | TM-105, TM-111 | 2026-12-23 | stated |
| The places for brokered calls have a share for each tenant and none for an organization | TB-14, TM-106 | 2026-12-23 | stated |
| Pseudonymized data is still personal data; a name that neither the recognizer nor a list knows leaves in clear | TB-18, TM-116 | 2026-12-24 | stated |
| On loopback and on the container network the recognizer gets the texts in clear and authenticates nobody | TB-16, TM-115 | 2026-12-24 | stated |
| One recognizer and one memory of answers serve every tenant, and one tenant can fill the memory | TM-119, TM-150 | 2026-12-24 | stated |
| Administration and gateway open the vault; who holds the database and the key-encryption key reads everything | TM-120 | 2026-12-24 | stated |
| A scope is not an access control inside a tenant | TM-124 | 2026-12-24 | stated |
| An account that may protect can confirm a guessed value | TM-124 | 2026-12-24 | stated |
| Erasure deletes rows and is not cryptographic; a restore brings back what was erased after the backup | TM-129, TM-131, TM-133 | 2026-12-24 | stated |
| The files of an export of the vault hold values in clear | TM-130 | 2026-12-24 | stated |
| Definitions of tools, identifiers, words of the protocol, readable reasoning and what is not marked leave in clear | TB-18, TM-135, TM-137 | 2026-12-24 | stated |
| A stream is delivered before its audit row; a process killed in a stream writes none | TM-144 | 2026-12-24 | stated |
| The expressions of a tenant cost the gateway up to about 3 s of one CPU for a call, with no share for each tenant | TM-140 | 2026-12-24 | stated |
| The export of text carries what a policy does not look for; several destinations that hang slow the export of all tenants | TM-146, TM-149 | 2026-12-24 | stated |
| The write role of the repository is a trusted position (F-57) | TM-60 | 2026-12-26 | stated |
| Whoever writes the prices of a tenant moves a cost ceiling set above it (F-59) | TM-47 | 2026-12-26 | stated |
| A stream left in the middle counts what was seen of it (F-60) | TM-47 | 2026-12-26 | stated |

**Closed since those records**, and so not restated: F-16, F-20, F-30, the pending password of TM-30, the link-local addresses
of open point O-3 of [ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md), and the platform issuers of v0.4.

**Not in the table.** The controls of the model state limits that are not here. No acceptance of the maintainer with a date is
recorded for them.

### The limits stated by sprint 10.5

That sprint states nine limits in its design. Each was put to the assessment as a claim, and what was found, for all nine,
comes with the advisories.

## Privacy decisions

Three limits on personal data stay. No code stands behind them beyond retention. They were put before the maintainer in
sprint 10.5 and again with this record. The maintainer accepted them on 2026-12-27.

- **A user that the platform manages is not deleted.** It is disabled, and its display name and e-mail address are cleared by
  hand. The username stays ([sign-in guide](../operations/sign-in.md#4-what-is-stored-about-a-person)).
- **The audit chain of the platform is never rewritten.** Retention is the only control on how long it names a person: 24
  months unless set, and for ever with `0`
  ([audit guide](../operations/audit.md#6-retention-of-the-logs)).
- **The name of a deleted tenant stays**, in its row and in the record of the deletion. Do not put the name of a person in
  the name of a tenant ([deletion guide](../operations/tenant-deletion.md)).

## Fuzzing

Three targets are new, all for `pseudonymization`: `detect.FuzzFind` (what is found lies inside the text and never cuts a
character), `psgateway.FuzzRestoreInPieces` (a text restored in pieces equals the text restored whole, and a token that the
call did not issue is never replaced) and `psgateway.FuzzCutAndJoin` (the parts of a long text and their join). Each was seen
to fail with the property broken on purpose. `make fuzz` now runs 58 targets, for three minutes each at night.

Each new target ran for ten minutes with two workers, with no failure: `detect.FuzzFind` 107,504 executions,
`psgateway.FuzzRestoreInPieces` 551,848 and `psgateway.FuzzCutAndJoin` 1,413,191. Eleven older targets ran for 20 to 60
seconds each during the reading of the model, with no failure; `anthropic.FuzzAnthropicStreamReader` made 16 executions only.
The others were not run for this record. A fourth target, for the members of a presentation scheme of `credential-broker`, was
optional and was not written. The request parsing of the recognizer's own server is not fuzzed.

## Supply chain

| Stated control | What was done | Result |
|---|---|---|
| Every action, base image and downloaded tool is pinned | The four workflows and both Dockerfiles were read, the workflows also by a script | holds, with the builder pinned now (F-67) |
| A pull request from outside has no secret and cannot write | The same script | holds in the files; the settings on GitHub were not read |
| The release signs what it built, and verifies it before the page is made | The workflow was read; most of its checks were removed in turn, and a test noticed (TM-60, TM-118) | holds in the files; **no release was run** |
| A version tag is made only by who releases | A rule of the repository, set by the maintainer on 2026-12-26, and a nightly check that reads it | set; the reviewers did not read the setting |
| The model of the recognizer | Digests, checksums and hashes were read | read; the image was not built, and the hashes were not compared with the package index |
| Known vulnerabilities | No vulnerability database was asked by this assessment. The `vuln` job and the nightly run cover them | **not checked here** |

## Restore drill in force

The [third record of December 2026](../operations/restore-drill-2026-12c.md), made for v0.7.0: 26 cases, all passed. It was not
run again as a whole for this record. Two of its tests, `drill.TestRestoreWithAVault` and
`drill.TestBackupsHoldNoPersonalValue`, were run during the reading of the model.

## Results of the checks

- The machine: Linux, 4 CPUs, 15 GB of memory, shared by several reviewers at once, Go 1.27.5, with PostgreSQL, PgBouncer and
  Valkey in containers.
- The reviewers ran single tests and tests of their own. **No reviewer ran the full suite.** The full suite is that of CI,
  and its result on the commit of the release belongs on the release page.
- `go test ./test/repo/` was run with this record in place. The rules on the form of this record pass.

## Not assessed

**A1, identity and sessions.** Two attempts were made. A safety filter of the tool stopped each one after the reading, before
any experiment. No result is claimed. Everything in the area is open: credentials that are revoked, expired or of the wrong
scope, answers that tell a real account from an unknown one, the end of a session, first passwords and resets, a credential
used on the wrong listener, `/metrics`, certificate-bound tokens at other providers, and the sign-in in a browser.

What covers it in part is the reading of the security model, which is another kind of check: it starts from the controls that
the authors wrote down and shows that a test notices when one is gone. It does not look for what nobody wrote down. The
controls of TM-01 to TM-21 and of TM-98 to TM-109 were run without the control in that reading. Areas A2 and A16 touch a few
of the questions from outside. **A1 is the first area for a human assessor.**

Not tried, or not possible here:

- **Real identity providers** (Keycloak, authentik, Ory Hydra): `test/idp` was not run. TM-83 is the one row that could not be
  run for this reason.
- **A real key service**: `test/transit` and `transit.TestConformance` were not run. Two tests ran on OpenBao; HashiCorp Vault
  was not started.
- **The image of the recognizer** was not built. `test/recognizer`, and `test/compose` with it, were not run, so what TM-115 to
  TM-119 say of the running container was read. The image for arm64 was not run by anybody.
- **`test/compose` with the images of Pandokos, a cluster, a Sentinel and `test/personal`** were not run. The chart was checked
  as it is rendered, not in a cluster.
- **Real providers and external services**: how they read a member in another case, what models do with a token, which services
  repeat a credential.
- **A real forward proxy**, and what it refuses.
- **Load, answers without end, several instances at once and the race detector.**
- **Timing** was not measured.
- **Not read in full**: the start of each process, and the commands of users, issuers and audit. A migration beside a running
  older version, and a link or an old file in the place of an output file, were not tried.
- **`upgrade.TestGoingBackIsARestore`** was not run.
- **The code of the dependencies**, HAProxy's included; the settings of the repository and of the Actions; the figures of the
  recognizer on names.
- **The packages that epic 14 moved, as a change of behaviour.**
- **TS-1 to TS-3** were read, with their tests run as they are. In the other rows, a control that the note does not name was
  read and not removed.
