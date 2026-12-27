---
id: SPRINT-10.2
title: Security assessment
epic: EPIC-10
release: v1.0
status: done
design: proposed 2026-12-26
---

# Sprint 10.2 — Security assessment

- Epic: [10 — Hardening](../epic.md), sprint 10.2 (the fourth of the five, after 10.4, 10.1 and 10.5). Decisions of the
  epic: [decisions.md](../../../../planning/epics/10-hardening/decisions.md).
- Implementation plan: [plan.md](plan.md). "§n" refers to this document.
- Base: the branch `sprint/hardening-s2`, the tree of the finished sprints 10.4, 10.1 and 10.5, read on
  2026-12-26. The assessed commit is fixed by part P of the plan. Counts of §4.2 were made on that commit with the
  commands of part P; a file can have moved, the names are what counts.
- Risk class: **high**. The sprint looks for weaknesses in a product that people run (v0.7.0), in a public repository,
  and corrects them in authentication, authorization, isolation and the ways out of the process.
- Records: no new ADR; a history line in ADR 0074. One new record, §7.
- One pull request for what is public. What is withheld does not pass through it (§6).

**Fixed by the maintainer (2026-12-25), not reopened here.** The assessment is made by a specialised automated reviewer
that wrote none of the code: no person and no firm outside the project was available. The limitation is declared
prominently in the record, the README, the security model and the release page, and 1.0 is released anyway. The
repository never names a product.

## 1. Outcome

After this sprint:

1. Every part of the code that 1.0 ships was attacked by a reviewer that wrote none of it, was given the code and what
   the product promises in public, and was **not** given what the authors concluded about those promises.
2. Every finding has a proof that runs, a severity that follows from a table, and the verdict of a second reader who
   tried to refute it.
3. Every critical, high and medium finding is corrected with a test. Every low one is corrected, or is a limit that the
   maintainer accepted with a date.
4. A new record says what was assessed, what held, what was found, what is withheld and until when, and what was not
   assessed. The threat model has a status for each of its 173 identifiers and rows for what epics 8 to 16 and the
   sprints of this epic added without one.
5. No document promises an independent assessment that did not happen.

Everything here is a **must** but two fuzz targets (§8).

## 2. Scope

### In scope

The code and the deployment files of the assessed commit: the kernel, `llm-gateway`, `credential-broker`,
`pseudonymization`, the recognizer and its image, the CLI, the migrations, the chart, the Compose files, the two images
and the workflows. The corrections of what is found. The documents of §7 and §10.

### Not in scope, and said so that nobody looks for it

- **An independent assessment.** Not made. §7.2 says so in fixed words; O-6 keeps it wanted after 1.0.
- The code of dependencies, the primitives of cryptography beyond how they are used, and timing side channels beyond a
  comparison that can be read.
- How real providers, identity providers, key services, collectors and external services behave. Only the doubles of
  the tests and what the sandbox can start are exercised.
- A cluster, its admission and its network plugin; the settings of the repository and of its Actions (not readable from
  a checkout); the hosts of an operator.
- The measures of the recognizer (how many names it finds): epic 16 measured them and 10.1 their cost.
- The restore drill and the upgrade test on the candidate: 10.3.
- A fuzzing service that reports in private (O-4 of 12.2): after 1.0, restated in the record.
- New features. A correction closes a weakness and adds nothing else. A correction that would need a feature becomes a
  stated limit, or 1.0 waits (O-7).

### What the earlier records left to this sprint

| Left | Where | Here |
|---|---|---|
| "Any independent review … Sprint 10.2 is the independent assessment" | all five records, "Not reviewed" | §7.2: it is not independent, and the record says in what it differs from the earlier reviews |
| What each record lists as not reviewed | the five lists | the places are given to the run of their area and are read first (§4.4); the record answers each item: read, run, or still not |
| What closed F-40 to F-44, F-52 and F-54 to F-56, and the forwarding of `PROPFIND` and `REPORT`, read by their author only | 2026-12c, 2026-12d | named places of runs 4 and 5 |
| The limits of 10.5 (§11.1 and D-5 of its design) | 10.5 | challenged as residual exposures (§7.4) |

## 3. Requirements claimed

| ID | Meaning (quoted from `docs/requirements/README.md`) | Here |
|---|---|---|
| SEC-09 | "An independent security review takes place before 1.0" | **not met as written, and amended** (§10): the assessment is made by an automated reviewer that wrote none of the code. The row says what was asked, what was done and why |
| SEC-05 | "A threat model is maintained with the architecture and states the trust boundaries, including what an infrastructure operator with access to hosts, database, backups and keys can do" (R1 initial, R3 reviewed) | reviewed again against the code, the two modules and the kernel boundary included (§7.3) |
| SEC-07 | "A vulnerability disclosure policy and a response process exist" | applied to the project's own findings (§6); one sentence added to `SECURITY.md` |
| R8 | "the independent security assessment covers the organization scope, `credential-broker` and `pseudonymization`, and has no open high-severity finding" | reworded (§10); met when no critical, high or medium finding is open |

## 4. Method: what is assessed, by whom, with what

### 4.1 The assessor and what it is given

An assessor is a reviewer that wrote none of the code and took no part in its design or in an earlier review. Each
area is assessed in a context of its own, which holds nothing of another area.

**It is given** a copy of the assessed commit from which the authors' conclusions were removed (D-2):

- the code, the tests, the migrations, the deployment files and the workflows;
- the public promises: `README.md`, `SECURITY.md`, `docs/requirements/README.md`, `docs/operations/`,
  `docs/reference/`, `docs/releases/`, the OpenAPI document, and from the security model only the sections "What is
  protected", "Trust boundaries" (the diagram and the list) and "What Pandokos does not protect against", as one file
  `scope.md`;
- for its area: the attacker, the entry points and the questions of §4.2, and the places that no earlier review read
  (§4.4).

**It is not given**: the tables of controls, code and proofs of the security model; the review records; the decision
records (`docs/adr/`); `planning/`; `docs/history/`; the designs and the reviews of the sprints; the conversation of
any earlier work. These are removed from its copy, not forbidden by a sentence. A test is code and stays: the assessor
is told that a test that passes proves nothing about a path the test does not take.

**Two passes.** The first is blind and ends when the findings and the coverage table are handed in. Only then a second
pass, by another reader (§7.3), opens the rows of the model, their proofs and the accepted exposures of the same area.
The authors' map cannot narrow the search, and it is still checked row by row.

### 4.2 The sixteen areas

Attackers: **T** a member or a credential of another tenant; **O** an administrator of an organization (against other
organizations, the platform, or a tenant beyond what the organization may do); **C** a caller with a valid key or
token and the least permission; **X** a hostile outside party that a tenant or an operator chose (a provider, a
receiver of events, an identity provider, an external service, a collector, the recognizer); **R** an operator with one
role of the platform, one process role or one database role, or whoever holds a move bundle; **N** someone on the
network with no credential. Whoever holds the hosts, the database and the key is outside the model (`scope.md`): a
path that needs all three is not a finding.

| # | Area | Attacker | Entry points (paths; counts of the base) | Questions to attack |
|---|---|---|---|---|
| A1 | Identity and sessions | N, C, T | `internal/kernel/authn` (11 files), `session`, `password`, `account` (9), `idem`; `internal/kernel/admin/auth.go`, `origin.go`, `me.go`, `users.go`, `members.go`, `virtual_keys.go`, `platform_keys.go`, `*service_accounts.go`. The 4 operations with no credential (`getAuthMethods`, `signIn`, `startOidcSignIn`, `completeOidcSignIn`), the session operations, `/metrics` on two listeners (`internal/server/server.go`, `health.go`) | Can a credential be accepted that was revoked, expired, disabled, or issued for another scope? Does any answer tell a real account from an unknown one? Does a session outlive what ended it? Can a first password or a reset be used by someone else? Can a credential of administration call a model, or the reverse? |
| A2 | Federation and mutual TLS | X (identity provider), O, N | `internal/kernel/jwks` (5), `oidc` (4), `authn/token.go`, `jwt.go`, `binding.go`, `authorities.go`; `admin/*issuers.go`, `*subject_mappings.go`, `organization_signin*.go`; `internal/kernel/store/cells.go`, `deploy/compose/bridge/haproxy.cfg` | Can a token of one registration be accepted by another, or one identity act as two accounts? What can a hostile issuer make the process fetch, keep or believe? Can a certificate-bound token be used without its key? Can a sign-in started at one organization end in another? Can an edge or a header choose the cell or the tenant? |
| A3 | Authorization and scopes | T, O, C, R | `internal/kernel/authz` (3); the 313 operations of `api/openapi/admin.v1.yaml` and their permission, owner and reason marks, generated into `internal/kernel/adminapi`; `internal/kernel/admin` (50 files), `gwadmin` (31), `cbadmin` (8), `psadmin` (14); `admin/support.go`, `grant.go`, `roles.go` | Is there an operation whose handler reads or writes more than its permission says? Can a principal give itself or another what it does not hold? Does the organization scope reach a tenant's rows that only the tenant may read? Does a support action leave what it was given? Can a custom role take a meaning that a built-in one has? |
| A4 | Tenant isolation in SQL and in caches | T, O, R (one database role) | 48 migrations (33 of the kernel, 15 of the modules): about 107 tables, 195 policies, 226 functions of which those with the owner's rights; `deploy/postgres/roles.sql` (4 roles); 611 named queries; `internal/kernel/store` (`tx.go`, `conn.go`, `identity.go`, `listen.go`); the caches `authn/cache.go`, `vault/unwrapcache.go`, `catalog/cache.go`, `limits/cache.go`, `psgateway/policycache.go`, `lookup/shared.go`, `gate.go` | Is there a table of a tenant without a forced policy, or a policy that a role passes? Does a function with the owner's rights return or change rows of a tenant it was not called for, or trust an argument for the tenant? Can a pooled connection carry the identity of the request before? Can a cache answer for another tenant, or after an invalidation? |
| A5 | Vault and key domains | R, T, O | `internal/kernel/vault` (27 files), `secret`, `internal/kernel/module`; `cmd/pandokos/kek.go`, `vaultstart.go`; `deploy/transit/*.hcl`; `deploy/postgres/recover-lost-kek.sql` | Does a ciphertext open in another tenant, organization, purpose or module than the one it was sealed for? Can a module open what the kernel or another module sealed? Does a clear secret reach a log, an error, a span, an export or an answer? What does a token of the key service allow beyond its policy file? What is left readable after a rotation, a destroyed key or a lost key? |
| A6 | Egress and header handling | T, O, X, C | `internal/kernel/egress` (4): five kinds of transport, taken in about fifteen places (`server.go`, `jwks`, `outbox/deliver.go`, `credentials/validate.go`, `admin/organization_signin.go`, `cmd/pandokos/serve*.go`, `people.go`, `telemetry`); `gateway/proxy.go`, `body.go`, `writer.go`; `call/headers.go` | Can a name, a literal, a redirect, a proxy or a later resolution reach a forbidden or a private address? Is any connection made outside the guard? Which header of a caller reaches a provider, and which header of a provider reaches a caller, that should not? Can a credential of Pandokos leave the process? |
| A7 | The two model families | C, X (provider) | `internal/modules/llmgateway/family` (11), `family/openai` (12), `family/anthropic` (11); 5 paths (`/v1/chat/completions`, `/v1/responses`, `/v1/embeddings`, `/v1/messages`, `/v1/messages/count_tokens`); `gateway/handler.go`, `families.go`, `catalog`, `credentials`, `resolver` | Can a request be served by a model, a provider or a credential other than the one that was checked? Can a body be read one way by Pandokos and another by a provider? Does an error of a provider carry what a caller should not see? Can a caller reach a path of the provider that is not one of the five? |
| A8 | Streaming | C, X | `family/sse`, the stream readers of both families, `gateway/writer.go`, `record.go`, `estimate.go`, `ledger` | Can a stream end without its usage record, or with a smaller one? What does a provider that never ends, never starts or lies about usage cost, and whom? Does a cut by the caller or by the process lose or double a count? |
| A9 | Limits and funding | C, T, O | `internal/modules/llmgateway/limits` (26 files), `internal/valkey`, `limitsadapter`, `pricing`, `reports`, `governance`, `usage`; `gwadmin/limits.go`, `organization_limits.go`, `platform_limits.go`, `prices.go` | Can a caller spend more than a limit at any level, by races, by restarts, by the fallback when the counter store is away, by a model with no price? Can one tenant use up the capacity of another or of the installation? Does a level read more than the totals of the level below? |
| A10 | `credential-broker` | C, T, O, X (external service, authorization server), N (the return of a consent) | `internal/modules/credentialbroker` and its packages `call` (12), `connection`, `oauth`, `cbadmin`, `cbdeclare`, `application`; `/-/connections/…` and `GET /-/oauth/callback`; 7 migrations; `internal/server/server.go` (the route), `cmd/pandokos/serve_broker.go` | Can a caller leave the base address, choose the host, or smuggle or override the credential? Does an answer give the credential back in any form? Can a change of a connection send its stored credential elsewhere? Can a return bind another account, cross tenants or redirect a browser? Can a renewal be raced, replayed or poisoned? |
| A11 | Pseudonymization | C, T, O, X (the recognizer, a model) | `internal/modules/pseudonymization` and its 20 packages, above all `psstore` (14), `scope` (9), `detect` (7), `psgateway` (15), `psadmin` (14), `policy`, `token`, `jsontext`, `recognizer`, `psexport`, `destination`; `gateway/protect.go`, `restore.go`, `export.go`; `recognizer/app/*.py` (856 lines), `recognizer/Dockerfile`; 4 migrations | Can an account that may not restore read a value, by any operation, error, count or order of answers? Does a call restore values that are not its own? Can a failure or a member nobody knows let a text reach a provider in clear while the call is recorded as protected? Can a hostile recognizer or model move a token, a value or the process? Does an erased value come back? |
| A12 | Events and webhooks | T, O, X (a receiver) | `internal/kernel/outbox` (9), `admin/event_destinations.go`, `events.go`, `organization_events.go`; the event schemas of the three modules; `examples/webhook-receiver` | Can a destination, its test request or a redirect reach inside? Is an event delivered to a receiver of another tenant or organization? Can a receiver forge, replay or learn a signature? Can one receiver stop or delay the events of the others? Does an event carry what its reader may not read? |
| A13 | Move, export, deletion, retention | R (a bundle, one role), T, O | `internal/kernel/move` (15), `lifecycle`, `tenantexport`, `orgjob`; `gwmove`; `psstore/lifecycle.go`, `movecheck.go`, `export.go`; `cmd/pandokos/organizationmove.go`; `reports/retention.go`; `admin/tenant_deletion.go`, `exports.go` | What can someone who edits a bundle make the destination hold or believe? Does anything of a tenant stay at the source, or survive its deletion, that the guide says is gone? Can an export be read by who may not read its parts? Can retention or a deletion remove what is evidence, or be started by who should not? |
| A14 | CLI and migrations | R, N (the socket of a host command) | `cmd/pandokos` (29 files), `internal/cli` (23), `internal/kernel/store/migrate`, `internal/kernel/declare`, `gwdeclare`, `psdeclare`, `internal/config` (20) | Does a command print, log or leave on disk a secret? Does a declarative document give more than its author holds? Does the migration that does not roll leave an object that still runs with the owner's rights, or lose what it says it keeps? Does a weak configuration start without a refusal or a warning? |
| A15 | Deployment and supply chain | N, R, X (a dependency, a contributor of a pull request) | `deploy/helm/pandokos` (15 templates), `deploy/compose` (the quick start, `replicas`, `bridge`, `recognizer`, `observability`), `Dockerfile`, `recognizer/Dockerfile`, `recognizer/model.lock`, `.github/workflows` (4 files, 37 jobs), `Makefile`, `.gitleaks.toml`, `go.mod` | What does a default installation expose to its network? Does a pod hold a credential or a route its role does not need? Can a pull request from outside read a secret or write to the repository or a registry? Is anything built or run from a source that is not pinned and checked? Does the release sign what it built and nothing else? |
| A16 | The surface a browser reaches | N (a page of another site), C | `internal/kernel/admin/origin.go`, `admin.go`, the cookies of `session` and `oidc/flow.go`, `call/callback.go`, `internal/server/hsts.go`; `test/browser` | **The repository has no web console.** What is assessed is what a browser can do to a signed-in person: a forged request, a callback that is replayed or mixed, a redirect elsewhere, a header that lets a page be framed or read |

Not an area of its own: telemetry. Each area asks its own question about logs, metrics and traces, and A5 holds the
packages `internal/telemetry/redact.go` and `log.go`.

### 4.3 The six runs

A run is a group of areas that one agent assesses one after the other, each area in a fresh context. No run needs the
result of another.

| Run | Areas | Why together | Needs |
|---|---|---|---|
| 1 Identity | A1, A2, A16 | who a request is | PostgreSQL; the identity providers for a few experiments, if the sandbox starts them |
| 2 Authorization and isolation | A3, A4 | what a known principal may reach | PostgreSQL |
| 3 Keys, the life of data, operations | A5, A13, A14 | what an operator or a bundle can do | PostgreSQL; the double of the key service |
| 4 Ways out | A6, A10, A12 | where the process connects for a tenant | PostgreSQL; the fake provider |
| 5 Model calls | A7, A8, A9 | one call from the body to the ledger | PostgreSQL, Valkey |
| 6 Personal data and what is shipped | A11, A15 | the newest module and its image, with the other images and the workflows | PostgreSQL; the recognizer image only if it builds |

**At once.** Reading costs nothing; experiments share 4 CPUs, 15 GB and one test database. At most three runs at a
time: runs 2, 4 and 5 first (the largest), then 1, 3 and 6. Any three may run together. Each run has its own copy of
the tree and its own directory of experiments, and runs only the packages of its areas.

### 4.4 What each run reads first

Places that the five records name as not read, not run or read by their author only. They are places, not verdicts.

| Run | Places |
|---|---|
| 1 | certificate-bound tokens at providers other than Keycloak; the sign-in flow in a browser (`test/browser`); whether an unknown and a known account answer in the same time |
| 2 | the routes of governance in `gwadmin` beyond the cross-organization test; the counters of an organization; the packages that epic 14 moved, as a change of behaviour |
| 3 | a move between two cells that share a key service; a move after a lost key; `deploy/postgres/recover-lost-kek.sql`; `test/transit` against a real service; `internal/composition`; the plans of `cbdeclare` and `psdeclare`; the CLI of connections |
| 4 | what closed F-40 to F-44; `PROPFIND` and `REPORT` and migration `0038`; a service that repeats a credential in a body or in another encoding; `test/fakeidp/grants.go` |
| 5 | the scripts of the counter store on a supported Valkey; member names that differ in case at a provider; the framing of event streams (`family/sse`) |
| 6 | `detect/pipeline.go` and `known.go`; `jsontext`; the shapes and the splitting of `pattern`; the handlers of scopes, people and erasure in `psadmin`; what closed F-52 and F-54 to F-56; the image of the recognizer, never built by a review; the suites behind a build tag (Compose, chart, kind, container); the edge of the bridge reference; the workflows' permissions |

## 5. Findings

### 5.1 What a finding is

A finding is a claim and a proof.

- **The claim**: who (one of the attackers of §4.2), from where (an entry point), does what, and gets what that a
  public promise or `scope.md` says they cannot.
- **The proof**: a test that fails, or an experiment that runs and shows the result, with the command, its output and
  the commit. It lives in the private directory (§6.4), never in the repository, and it runs on a clean copy of the
  assessed commit.

A claim without a proof is a **suspicion**. The assessor has one more attempt at it. A suspicion that was neither shown
nor excluded is counted in the record, with its area, as "suspected, not shown".

A text that says more than the code does, with no path to use it, is a low finding with the decision `wording`.

### 5.2 Severity

Severity follows from the impact and from the position the attacker needs. The row is the worst impact shown by the
proof, not the worst imaginable.

| Impact | N or C (no credential, or the least one) | T or O (an administrator of a tenant or an organization) | X (a hostile party someone chose) | R (one role of the operator, or a bundle) |
|---|---|---|---|---|
| **I4**: the data, a credential or a value of another tenant or organization; any clear provider, connection or vault secret to who may not have it; authentication bypassed; code run in the process; a log rewritten unseen | critical | critical | high | high |
| **I3**: inside one's own tenant or organization, more than was given: a permission gained, a restoration without the right, another's budget spent, a protected text sent in clear, an inside address reached with its answer read | high | high | medium | medium |
| **I2**: bounded: the others slowed or stopped, a limit passed inside one's own scope, an answer that tells whether something exists, an inside address reached blind, evidence of one's own acts lost | medium | medium | low | low |
| **I1**: a defence in depth that is missing, with no path shown; a text that says more than the code | low | low | low | low |

Two corrections, each written in the finding: one step down (never below low) when the proof needs a setting that is
neither the default nor what a guide tells to set; one step up when the weakness is in the default installation of the
chart and the proof needs nothing else.

### 5.3 The second reader

Every finding goes to a second reader: another reviewer that wrote none of the code and did not make the finding. It
gets the claim and the proof, not the assessor's reasoning, and the full tree with the security model and the records.
It tries to refute:

1. **Does the proof run** on a clean copy, and does it show the claim and not a mistake of the test?
2. **Is the position real?** Can the named attacker reach the entry point in an installation set up as the guides say?
3. **Is it already stated?** A limit that the security model, a release page or a guide states is not a finding. Then
   the question becomes whether the statement is honest about the size: if not, a finding of `wording`.
4. **Is the severity the table's?**
5. **Which versions does it affect?** The proof, or a reading where it cannot run, against an export of the tag
   `v0.7.0` (§6.1).

Verdicts: `confirmed`, `confirmed, other severity`, `stated limit`, `refuted` (with the reason and what was run). A
refuted claim is counted in the record. When the two disagree, the maintainer decides; until then the higher severity
and the class "released" hold.

### 5.4 What is corrected before 1.0

| Severity | Rule |
|---|---|
| critical, high, medium | corrected, with a test that fails without the correction. No acceptance, no deferral. If one cannot be corrected in time, 1.0 waits (O-7) |
| low | corrected, or a limit: a sentence in the security model and on the release page, accepted by the maintainer with a date |

A correction starts from its proof: the proof becomes the test, is seen to fail, then the code changes. The second
reader of the finding runs the original proof again on the corrected tree. Then the assessor of the area looks once
for the same mistake elsewhere ("one more path"); what it finds is a new finding.

*Amended on 2026-12-26, decision of the maintainer:* some limits above low are accepted, as an explicit exception to
the table. The record writes such a finding as `accepted`, with "accepted by the maintainer on" and the date in
"Accepted by". `deferred` stays for low only.

## 6. Public and private

The repository is public and v0.7.0 is in use. A weakness of a released version that is described before a corrected
release exists is a gift to whoever reads faster than operators upgrade.

### 6.1 Two classes

| Class | Meaning | How decided |
|---|---|---|
| **released** | the weakness is in `v0.7.0`, the supported release | the second reader runs the proof against an export of the tag (`git archive v0.7.0`, in a scratch directory); where the proof cannot run there, by reading. In doubt: released |
| **unreleased** | it is only in what was merged after `v0.7.0` (10.4, 10.1, 10.5) | the same |

An unreleased finding is public from the start: described in the record, corrected in an ordinary commit.

### 6.2 The rule for a released finding

Until its advisory is published, nothing in the repository describes it:

| Where | Rule |
|---|---|
| The record | one row: its number, its severity, the decision `withheld`. No area, no description, no test name. The header says how many rows are withheld and until what: "until the advisory published with v1.0.0". The count is never hidden |
| A commit | **critical or high: no commit on any public branch.** The correction is a series of patches in the private directory; the maintainer applies it in the private fork of the advisory and merges it at the release. **Medium or low:** the correction may be on the sprint's branch. Its title and body say what the product does from now on, as any change of behaviour does. No finding number, no severity, no "was", no word about what an earlier version allowed |
| A test | the regression test is named for the behaviour it holds. No comment tells the earlier behaviour. The proof itself stays private |
| A branch, a pull request | none of its own. The sprint has one branch and one pull request, and their names and texts are about the assessment |
| The release page | before the release: the counts by severity, and the changes of behaviour an operator must know, written as changes of behaviour. At the release: the list of the advisories, added by the maintainer |
| An issue, a comment, a design, a plan, a decision line | nothing. This document and its plan hold no weakness, by rule |

After the advisory is published, the first commit fills in the withheld rows (decision, test, description), and the
record says in its header that this was done and when.

*Amended on 2026-12-26, decision of the maintainer:* the two high findings that are withheld are corrected on the normal branch,
in neutral words, and their advisories are published with 1.0. The rest of this section holds for them.

### 6.3 Why two tracks (D-9)

A commit is public even when its words are neutral: the diff shows what changed. For a medium or low finding the
window is short, and the correction is tested by the CI with everything else. For a critical or high one the diff is
the exploit. The private track has a cost: the CI does not run on it (R-3), so the verification runs the whole suite on
the patched tree by hand.

### 6.4 The private detail

One directory outside the repository, named by the epic's rules file and not here. For each finding: the claim, the
proof and its output, the verdict, the versions affected, the draft of the advisory (title, affected versions,
conditions, impact, how an operator finds past use, what to do before upgrading), and for the private track the
patches for the candidate and for `v0.7.0`. An index lists every finding with its state.

The directory is handed to the maintainer, who opens the advisories, applies the private patches, decides the patch
release of 0.7 (O-2) and publishes. Nobody else publishes anything. A weakness seen during any other part of the work,
the design included, goes to the same directory and to the second reader, never into a document.

## 7. The record and the documents

### 7.1 The file

`docs/architecture/threat-model-review-2026-12e.md`, titled "Security assessment before 1.0, December 2026" (D-11). It
keeps the name of the family: the status line of the model, the repository tests that hold a record's form, the test of
the release pages and the release steps of `CONTRIBUTING.md` all find the newest record by that name. If the assessment
closes in January the file is `threat-model-review-2027-01.md`.

### 7.2 Its form

Header: `Date`, `Reviewed commit` (the assessed commit), `Closing commit` (the last public commit of the corrections;
*amended on 2026-12-27:* or, in these words, "the commit that merges sprint 10.2 into `main`", whose hash the record cannot hold),
`Reviewed by`, `Risk`, and a new line `Withheld`.

Sections, in this order:

1. **Limitation.** Before anything else, in these words:

   > This assessment was made by an automated reviewer that wrote none of the code. It is not an independent
   > assessment: no person and no firm outside the project has assessed Pandokos. The assessor was given the code and
   > what the project promises in public, and not the authors' conclusions. The reviews of the earlier records were
   > made with the same kind of tool; this one differs in what the assessor was given and in having written nothing of
   > what it read, not in kind. What such a reviewer tends to miss, it missed here too. Read "Not assessed" before you
   > rely on this record.

2. **Outcome.** Counts by severity and decision; how many refuted, suspected and not shown, and withheld.
3. **Method.** The areas, the runs, what the assessor was and was not given, the proof, the table of severity, the
   second reader.
4. **What was attacked.** One table for each area: each question of §4.2 and the ones the assessor added, with
   `held` (how it was tried), `broken` (the finding) or `not tried` (why). This is the part a reader can check.
   *Amended on 2026-12-26, decision of the maintainer:* a question whose only honest answer is a withheld finding has
   no row. The section says once, for all areas together and naming none, "Questions left out until the advisories: N".
   The line is there exactly when a finding is withheld. The rows come back when the advisories are out.
   *Amended on 2026-12-27:* while a finding is withheld there is no table by area. The section has the totals over all the
   areas (held, broken by a described finding, not tried, left out), the areas that were assessed with no figures for each,
   and the reason: the questions of §4.2 are public, and a row that is missing would tell where to look. The tables are
   required again when no finding is withheld.
5. **Findings.** `| Finding | Decision | Severity | Released | Shown by | Deferred to | Accepted by | What was found |`,
   numbered from F-57 with no hole, withheld rows included. Decisions: the six of the earlier records and `withheld`.
   *Amended on 2026-12-27:* the described findings come first and the withheld ones after them, each by severity; the
   withheld ones of one severity are in a random order, so a number says nothing of the area or the time.
   Then one line for each refuted claim and each stated limit that names no weakness of a released version.
   *Amended on 2026-12-26, decision of the maintainer:* a finding above low is `accepted` only with "accepted by the
   maintainer on" and the date in "Accepted by" (§5.4).
6. **Status of every identifier.** One row for each of the 173 identifiers and each new row, with how the proof was
   checked: `run without the control`, `read`, `not runnable here` (§7.3).
7. **Residual exposures.** Every exposure the earlier records accepted, restated, each with what the challenge found:
   as stated, narrower, or wider (then a finding).
   *Amended on 2026-12-27:* while a finding is withheld every exposure has the same word, and the limits of 10.5 have no
   table: their number, and one sentence for all. What was found for each comes with the advisories.
8. **Privacy decisions** (§9). **Fuzzing** (§8). **Supply chain.** **Restore drill in force.** **Results of the
   checks**, with the machine.
9. **Not assessed.** The list of §2, what a run could not start in the sandbox, every "not tried", every row whose
   proof was only read, and each item of the earlier lists that is still not read.

### 7.3 The threat model against the code

By a reader that is not the assessor of the area and wrote none of the code, after the blind pass of that area:

- **A status for each identifier**: TB-1 to TB-19, TS-1 to TS-3, TM-01 to TM-151. For each row: does the code named do
  what the control says, and would the proof fail if the control went?
- **Proofs run without the control** (D-12). The reader removes or inverts the control in a scratch copy and runs the
  proof. Must: TB-12 to TB-19, TM-86 to TM-151 (what epics 8 to 16 added) and the new rows. Should: the rest. A proof
  that still passes is a finding of decision `test added`.
- **The rows of the two modules exist** (TB-14, TB-15, TM-98 to TM-114 for `credential-broker`; TB-16 to TB-19, TM-115
  to TM-151 for `pseudonymization`). They were written by the authors and are read here as claims.
- **New rows**, each only with its code and a proof that the reader has run. Candidates, from what has no row today:

| Row | Threat | Code to look at |
|---|---|---|
| TM-152 | A module reads or changes what belongs to the kernel or to another module, or opens a secret sealed for another purpose (the kernel boundary) | `internal/kernel/module`, `internal/kernel/vault/domain.go`, `test/repo/boundary_test.go` |
| TM-153 | A caller makes calls of which nothing is cached, and the others wait or are refused | `internal/kernel/lookup/gate.go` |
| TM-154 | A slow or hostile receiver holds the relay, and the events of the others are late | `internal/kernel/outbox/slots.go`, `relay.go` |
| TM-155 | Retention removes rows that are evidence: a wrong clock, a default nobody chose | `internal/modules/llmgateway/reports/retention.go`, `cmd/pandokos/serve_worker.go` |
| TM-156 | The upgrade to 1.0 loses what was not converted, or leaves an object of the old model that runs with the owner's rights | `internal/kernel/store/migrate`, `test/repo/sql_functions_test.go` |
| TM-157 | A certificate pair replaced on disk is served, or a bad pair stops a listener | `internal/server/certreload.go` |
| TM-158 | Another user of the host reads a secret file | `internal/config/secretfiles.go` |

  The assessment may add rows for what it finds. The README's count of threats follows.

### 7.4 Residual exposures and the limits of 10.5

Each accepted exposure of the five records, and each limit of 10.5 (its §11.1 and D-5), is attacked as a claim: "the
exposure is this large and no larger". The second reader of the area tries to make it larger. The record restates the
list once, whole, so that a reader needs no earlier record for it.

### 7.5 Which documents change

| Document | Change |
|---|---|
| `docs/architecture/security-model.md` | the status line (§10); the new rows; the rows whose wording the assessment corrects; the parser table for the new targets; one paragraph "Personal data that stays" (§9); the section "Reviews": the new record and the last paragraph reworded; the limits accepted for low findings |
| `README.md`, `docs/requirements/README.md` | §10 |
| `docs/adr/0074-…md` | a history line: how the assessment before 1.0 was made, and the rule of §6 |
| `SECURITY.md` | one sentence: a weakness that the project's own assessment finds in a released version is handled as a report under the process, and is described only with its advisory |
| `docs/releases/v1.0.0-draft.md` | a section at the top, "The security assessment and its limits", with the paragraph of §7.2 and the counts; the record in force becomes the new one; the changes of behaviour of the corrections |
| `test/repo/threatmodel_test.go` | the reviewed commit; the form of §7.2 (§14) |
| `planning/epics/10-hardening/epic.md`, `decisions.md` | the heading and the anchor of 10.2 lose "independent"; the decisions of §12 worth a review |
| the earlier records, the release pages of v0.1 to v0.7, `docs/history/` | **not edited**: they are dated |

## 8. Fuzzing

The epic names targets for the brokered call (requests and presentation schemes) and for pseudonymization (detection,
the restoration of tokens split across stream events). `make fuzz` runs 55 targets on the base, each listed in the
parser table of the model.

| Named by the epic | Exists | Missing |
|---|---|---|
| Brokered call: requests | `call.FuzzTarget` (the path and the query against the base address), `call.FuzzHeaderFilter` (both directions; 10.5), `call.FuzzParseReturn`, `connection.FuzzCanonicalBaseURL` | nothing |
| Brokered call: presentation schemes | `connection.FuzzHeaderName`, `connection.FuzzEndpointURL`, `oauth.FuzzTokenAnswer`, `oauth.FuzzParseState` (10.5); `FuzzHeaderFilter` writes the credential of each kind of scheme, with a fixed header name and username | **could**: the members of a scheme (`Scheme.Canonical`: header name, username, client identifier) fuzzed together with the write of the header |
| Pseudonymization: detection | `rules.FuzzFind`, `pattern.FuzzFind`, `policy.FuzzExpression`, `recognizer.FuzzDecode`, `jsontext.FuzzDocument` | **must**: `detect` has no target. The pipeline joins the findings of the rules, the patterns, a tenant's expressions, the known values and the recognizer, whose answer is input of another process |
| Pseudonymization: restoration across stream events | `token.FuzzScan`; `wire.FuzzStreamRestorers`, which holds that no input panics and that JSON events stay JSON; tables that cut recorded streams at every byte | **must**: no target holds that a text restored in pieces equals the text restored whole, or that nothing is written for a token the call did not issue |
| — | | **should**: the cut of a long text into parts for the recognizer and the join of its spans (`psgateway/cut.go`) |

The new targets (D-14):

1. `detect.FuzzFind` — over a text, a set of known values and an answer of the recognizer with any offsets: every
   piece lies inside the text, on character boundaries, in order, and no two overlap; a known value written as it was
   registered is found; nothing panics.
2. `psgateway.FuzzRestoreInPieces` — over a text with tokens (issued, not issued, cut, without brackets) and a list of
   cut points: `Feed` in pieces then `End` writes the bytes that `Whole` writes; a token the session did not issue is
   never replaced; what is written never grows beyond the bound of a held piece.
3. `psgateway.FuzzCutAndJoin` (should) — the joined spans lie inside the text and on character boundaries, and a span
   inside one part is at the same place after the join.
4. `call.FuzzSchemeMembers` (could).

Each is added to `make fuzz` and to the parser table; `TestNetworkParsersAreFuzzed` holds both. A failure that a target
finds is a finding (§5): its input stays private while §6 says so, and the target is merged with the correction. Not
fuzzed, and stated: the request parsing of the recognizer's own server (Python, bounded by `recognizer/app/limits.py`).

## 9. The privacy decisions of epic 6

O-6 of 10.5 decided three limits and wrote them in the guides. This sprint states them in the record and in the
security model, and puts them before the maintainer once more (O-5).

In the security model, one paragraph, "Personal data that stays":

> **A user that the platform manages is not deleted.** It is disabled, and its display name and e-mail address are
> cleared by hand; the username stays in its record, and the rows of the platform's log that name it stay until audit
> retention removes them. **The platform's audit chain is never rewritten.** Retention is the only control on how long
> it names a person: 24 months by default, and for ever when `retention.audit_months` is `0`. An operator with a duty
> to erase chooses the value before it sets `0`. **The name of a deleted tenant stays** in its row and in the record of
> its deletion. Do not put the name of a person in the name of a tenant.

The record repeats the three, says where each guide states it (`sign-in.md` section 4, `audit.md` sections 6 and 9,
`tenant-deletion.md` section 3), that none has code behind it beyond retention, and the date of the maintainer's
acceptance. Area A13 attacks each sentence: does anything else of a person stay that the three do not name?

## 10. The words that replace "independent"

The fixed phrase is **"an automated reviewer that wrote none of the code"**, and each place links the limitation of
the record.

| Place | Becomes |
|---|---|
| `README.md`, the warning ("No independent security assessment has been made: it is the work of v1.0") | "No independent security assessment has been made. Before v1.0 the code is assessed by an automated reviewer that wrote none of the code; no person and no firm outside the project has assessed Pandokos ([what that covers](docs/architecture/threat-model-review-2026-12e.md#limitation))." The words "not for production" stay until 10.3 decides (O-4) |
| `README.md`, under the table of proofs ("The review is ours, not independent, …") | "The reviews are ours. The assessment before 1.0 was made by an automated reviewer that wrote none of the code, not by an independent party ([record](…#limitation)), and the known limits are written on every release page." |
| `README.md`, the roadmap row of v1.0.0 | "Hardening: a security assessment by an automated reviewer that wrote none of the code, measured performance, stricter defaults" |
| Requirements, the row of R8 | "Rely on a security assessment and measured performance, organization level and the three modules included. The assessment is by an automated reviewer that wrote none of the code, not by an independent party" |
| Requirements, SEC-09 | "A security assessment takes place before 1.0, by a reviewer that wrote none of the code. *Amended on 2026-12-25: the row asked for an independent review. No person and no firm outside the project was available; the assessment was made by an automated reviewer that wrote none of the code, and 1.0 states the limitation. An independent assessment stays wanted.*" |
| Requirements, the criteria of R8 | "the security assessment, made by an automated reviewer that wrote none of the code, covers the organization scope, `credential-broker` and `pseudonymization`, and has no open finding of critical, high or medium severity" |
| Requirements, the amendments and a new "Delivered (sprint 10.2)" | one sentence each, dated, with the link. "Delivered (sprint 12.2)" keeps its text |
| Security model, the status line ("… and independently before 1.0") | "Reviewed at every release. Before 1.0 it was assessed by an automated reviewer that wrote none of the code, not by an independent party (SEC-05, SEC-09)." |
| Security model, the last paragraph of "Reviews" | "… and before 1.0 by an automated reviewer that wrote none of the code; an assessment by an independent party has not been made" |

Unchanged: ADR 0074 but for its history line, the release pages of v0.1.0 to v0.7.0, the five records, `docs/history/`,
the closed sprints.

## 11. Repository layout

```
docs/architecture/threat-model-review-2026-12e.md                  new: the record (§7)
docs/architecture/security-model.md                                §7.5
internal/modules/pseudonymization/detect/fuzz_test.go              new (§8)
internal/modules/pseudonymization/psgateway/fuzz_test.go           new (§8)
test/repo/threatmodel_test.go                                      the form of the record (§14)
README.md, SECURITY.md, docs/requirements/README.md, docs/adr/0074-…md, docs/releases/v1.0.0-draft.md
Makefile                                                           the new targets in `fuzz`
(the corrections: wherever the findings are; not known at design time)
```

No migration is planned. A correction that needs one takes `0049`, additive, and says so in the notes.

## 12. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | Sixteen areas in six runs; one area in one fresh context | an area is what a reviewer can hold in mind; a run is what is independent of the others |
| D-2 | The authors' conclusions are removed from the assessor's copy, not forbidden; a second pass opens them | a rule that depends on not reading is not a rule; and the map must still be checked row by row |
| D-3 | A finding is a claim with a proof that runs; without one it is a suspicion, counted | a reviewer of this kind writes plausible claims easily; a proof is what separates them |
| D-4 | Severity from a table of impact and position, with two written corrections | the same finding gets the same severity whoever judges it |
| D-5 | A second reader tries to refute every finding and decides the versions affected; on disagreement the higher severity holds until the maintainer decides | a false finding costs a correction in the riskiest code; a missed one costs more |
| D-6 | Critical, high and medium are corrected before 1.0; low is corrected or an accepted limit | R8 asked for no open high finding; after 1.0 a correction that changes behaviour is a breaking change |
| D-7 | "Released" means present in `v0.7.0`, shown on an export of the tag; in doubt, released | the supported release is what people run |
| D-8 | A withheld row holds a number, a severity and the decision, and nothing else: no area | the count keeps the record honest; an area would tell where to look |
| D-9 | Critical and high released findings are corrected in private patches; medium and low on the branch, in neutral words | §6.3 |
| D-10 | One private directory outside the repository; only the maintainer publishes | one place, one hand |
| D-11 | The record keeps the family name `threat-model-review-…` and is the one record of the assessment | every test and step that looks for the newest record finds it; a second kind of document would split the status of the model |
| D-12 | Proofs are run without their control for the rows of epics 8 to 16 and the new ones; the rest when time allows | five records say "read, not run against a mutant"; the newest code is where a proof is least tried |
| D-13 | Rows TM-152 to TM-158 are candidates; a row enters only with code and a proof that was run | the rule of the model |
| D-14 | Two new fuzz targets are a must, one a should, one a could | §8 |
| D-15 | The three privacy limits are stated, with no code | O-6 of 10.5; each has a procedure or a retention |
| D-16 | "Independent" leaves every living promise; dated texts keep it | a promise that was not kept is corrected where it is made, not in history |
| D-17 | No new ADR; a history line in ADR 0074 and a sentence in `SECURITY.md` | the method of a review is that record's subject |
| D-18 | There is no web console to assess; A16 is the surface a browser reaches | read in the tree: no page is served by the product |

## 13. Open points

| # | Point | Recommendation |
|---|---|---|
| O-1 | D-9 needs the maintainer to open a private fork for each critical or high released finding and to merge it at the release | As D-9. The other choice, everything on the branch in neutral words, is simpler; it shows the diff to everyone before operators can upgrade |
| O-2 | A patch release of 0.7 for released findings. The upgrade to 1.0 does not roll, so "upgrade to 1.0" is not a quick fix | `v0.7.1` on the same day as 1.0 for critical and high; for medium and low the advisory says to upgrade and what to do until then |
| O-3 | The private directory is in a scratch place that a restart can clear | The maintainer names a durable place outside the repository before the runs start; the orchestrator copies there after every part |
| O-4 | Does the README of 1.0 still say "not for production"? A repository test requires the words today | For 10.3 and the maintainer. Recommended: the words go only together with a sentence that says who assessed the code |
| O-5 | The three privacy limits of §9 | Confirm them as limits of 1.0 |
| O-6 | An independent assessment after 1.0 | Keep it wanted in SEC-09, open an issue, and say on the release page that one is sought. No date is promised |
| O-7 | A critical or high finding that cannot be corrected in time | 1.0 waits. The decision that 1.0 goes out anyway is about the limitation of the assessor, not about an open finding |
| O-8 | The count of withheld findings is public before the release, with severities | Yes: it is what keeps the record honest. No area, no description |
| O-9 | The record reads the tree before 10.3 changes it | 10.3 writes a short record of the release for the range after the closing commit, as the release steps ask |
| O-10 | A finding in a dependency | Reported to its project in private by the maintainer; here a line "reported upstream", withheld like the rest |

### Decisions on the open points (2026-12-26)

Decided during the work, under the mandate in [decisions.md](../../../../planning/epics/10-hardening/decisions.md). O-1, O-2, O-4 and O-5 are put before the
maintainer again.

| Point | Decision |
|---|---|
| O-1 | As recommended. A critical or high finding of a released version is corrected in private patches. When the first one is confirmed, the maintainer is told at once and chooses the way; until then nothing of it leaves the private directory |
| O-2 | No patch release is prepared unless a critical or high finding is confirmed. Then the patches for v0.7.0 are ready and the maintainer decides |
| O-3 | The private directory stays outside the repository. Its content is handed to the maintainer as an archive after the runs, after the refutation and at the end, so that a restart loses one step at most |
| O-4 | For 10.3 |
| O-5 | Stated as limits of 1.0 |
| O-6 to O-10 | As recommended |

## 14. Tests

Negative tests are marked **(−)**. The tests of the corrections take identifiers from T-2650 when the findings are
known; for a withheld finding the pairing of finding and test is in the private index only.

| ID | What |
|---|---|
| T-2600 | `detect.FuzzFind`: the three invariants of §8 |
| T-2601 | `psgateway.FuzzRestoreInPieces`: pieces equal the whole; (−) a token that was not issued is never replaced |
| T-2602 | `psgateway.FuzzCutAndJoin` (should) |
| T-2603 | `call.FuzzSchemeMembers` (could) |
| T-R250 | the newest record has a section "Limitation" before its outcome, with the fixed phrase; `Reviewed by` holds it too |
| T-R251 | (−) a row with the decision `withheld` has a severity and nothing in "Shown by" and "What was found"; the header line `Withheld` counts the rows and names what ends the wait |
| T-R252 | every finding has a severity of the closed set; (−) no critical, high or medium finding is `deferred`, or `accepted` without "accepted by the maintainer on" and a date |
| T-R253 | the status table has the column of how the proof was checked, from its closed set |
| T-R254 | README, the requirements, the security model and the draft of the release page hold the fixed phrase and a link to the record's limitation |
| T-R255 | the record has a section "Not assessed" (the existing check of "Not reviewed" accepts either name) and a section "What was attacked": with one table for each of the sixteen areas when no finding is withheld; (−) with no such table, and with the totals, while one is (amended on 2026-12-27) |
| existing | `TestThreatModelTraceability`, `TestThreatModelReview` (with the new reviewed commit), `TestNetworkParsersAreFuzzed`, the test of the release pages: unchanged in what they ask |

**Changed tests.** `test/repo/threatmodel_test.go`: the reviewed commit, the decision set, the sections. Every other
test that a correction changes is listed in §18 with its old and new expectation.

## 15. Definition of done

- Each of the sixteen areas has its coverage table; every question is `held`, `broken` or `not tried` with a reason.
- Every finding has a proof, a verdict and a severity. No critical, high or medium finding is open; every low one is
  corrected or accepted with a date.
- Every correction has a test that failed before it. Every correction in authentication or authorization has a
  negative test. No existing test was weakened.
- The record exists in the form of §7.2 and the repository tests hold it. The 173 identifiers and the new rows have a
  status; the must rows of D-12 had their proof run without the control, or say why not.
- No living document promises an independent assessment. The limitation is in the record, the README, the security
  model and the draft of the release page.
- Nothing in the branch, its commit messages or the pull request describes a withheld finding. The private directory
  holds every proof, verdict, advisory draft and private patch, and was handed to the maintainer.
- No file of the repository names a product or a model of any assessor.
- `make generate-check`, `make secrets`, the pinned linter, `go test ./...` with the databases and
  `make fuzz FUZZTIME=30s` pass on the public tree, and on the tree with the private patches applied. The CI of the pull
  request is green.

## 16. Consequences for later work

- **10.3.** The candidate is the public branch **plus the private patches**: the drill and the upgrade test run on
  both. The release page takes the section of §7.5 and the list of advisories. The release steps gain: "the withheld
  rows of the newest record are filled in by the first commit after the advisories are published". A short record of
  the release covers the range after the closing commit (O-9). The README of 1.0 keeps the limitation in the rewritten
  presentation (O-4).
- **After 1.0.** An independent assessment (O-6); the private fuzzing service; the should rows of D-12 that were only
  read.

## 17. Risks

### Not verified at design time

- How many findings there will be: the size of the corrections is unknown.
- That the sandbox can start what runs 1, 3 and 6 want (identity providers, a real key service, the image of the
  recognizer, a cluster). What cannot start is "not assessed", not "held".
- That the CI does not run in the private fork of an advisory, as the hosting service documents: to confirm when the
  first one is opened.

### Risks

- **R-1. The assessor shares the blind spots of the authors' tools.** By the maintainer's decision. What reduces it:
  the blind pass, proofs that run, a second reader, proofs run without their control. What does not: nothing here
  replaces a person. The limitation says so in every place.
- **R-2. Plausible findings that are false** send corrections into the riskiest code. D-3 and D-5.
- **R-3. A private correction is not tested by the CI** and can conflict with later commits. The verification runs the
  whole suite on the patched tree; the patches are rebased by their author when the branch moves; 10.3 tests the
  candidate with them.
- **R-4. A correction breaks callers** on the eve of 1.0. Each change of behaviour is in the notes; a correction that
  refuses something says how many calls it would have refused, where a counter exists.
- **R-5. The public count of withheld findings invites a search.** Accepted (O-8): an honest record is worth more, and
  the count has no area.
- **R-6. The findings are many or deep, and 1.0 slips.** By O-7 it slips rather than ships with an open critical or
  high finding.
- **R-7. A rule of silence that depends on every agent.** The verification compares the public diff, the messages and
  the documents with the private index, by a reader that has both.

## 18. As built

Written on 2026-12-27. The result is the [record](../../../architecture/threat-model-review-2026-12e.md); this section says
what was done against the design. The assessed commit is `d845e53`.

While findings are withheld, §18.1, §18.3 and §18.4 are not complete: what would point to a correction of a withheld finding is left
out. It comes with the advisories.

### 18.1 What was built

- **The assessment.** Fifteen of the sixteen areas, each blind, with a second reader for the claims. 71 findings, F-57 to F-127: 3 high,
  21 medium, 47 low, none critical. 15 are described in the record and 56 are withheld.
- **The threat model.** Seven new rows, TM-152 to TM-158, and a status for each of the 180 identifiers. For 176 a control was removed and
  a test failed; 3 were read, and 1 could not be run here. The rows that D-12 calls a must were all run.
- **Three fuzz targets**: `detect.FuzzFind`, `psgateway.FuzzRestoreInPieces` and `psgateway.FuzzCutAndJoin`. `make fuzz` has 58 targets, were 55.
- **The form of the record**, held by `repo.TestAssessmentRecord` and `repo.TestAssessmentLinks` (T-R250 to T-R255).
- **The documents** of §7.5, §9 and §10. No living document promises an independent assessment.
- **The corrections.** Those of the described findings are in the record, each with its test. What an operator notices is on the release page.

### 18.2 What moved

| What | Where |
|---|---|
| Area A1, identity and sessions | after 1.0, by a person first ([decisions.md](../../../../planning/epics/10-hardening/decisions.md)) |
| An independent assessment (O-6) | after 1.0; it stays wanted, with no date |
| F-69, the tag `X.Y` moved by a second run of an older release | the correction after 1.0; in 10.3 the maintainer decides whether the limit is accepted |
| `call.FuzzSchemeMembers` (could) | not written, not planned |
| The withheld rows, the tables by area and the table of the limits of 10.5 | the first commit after the advisories |
| The record of the range after the closing commit (O-9) | 10.3 |

### 18.3 Changed tests of earlier sprints

| Test | What changed |
|---|---|
| `test/repo/threatmodel_test.go` | the newest record and its reviewed commit; the decision `withheld`; the sections of §7.2 |
| `repo` and `openai`, the tests of a request that names another model | they walk the one list of the places where a tool can stand (F-62) |
| `test/repo/move_test.go` | `.gitleaks.toml` is among the files that may name an old path, because the scan reads the history (F-63) |
| `chart.TestNetworkPolicies` | every private range is looked for by name, `100.64.0.0/10` included; the number of ranges was counted (F-71) |
| `test/chart/autoscaling134_test.go` | the line of that range is taken out before the comparison with the chart of before, and must be there (F-71) |
| The tests that F-70 names in the record | they notice a control that is removed; twenty-two gaps |

**This list is not complete until the advisories.** The other tests that changed, most of them because a behaviour, a
signature or a count changed, are not named here.

### 18.4 Deviations

- **A1 was not assessed.** Two attempts were made. A safety filter of the tool stopped each one after the reading, before any
  experiment. No result is claimed.
- **Three findings above low are accepted and not corrected**, F-57, F-59 and F-60, by the maintainer on 2026-12-26 (§5.4, amended).
- **D-9 was not followed**: there are no private patches (§6.2, amended). So nothing was run "on the tree with the private patches".
- **The record has totals and no tables by area** until the advisories (§7.2, amended).
- **A16 was done twice**: the first report claimed runs that had not been made and was rejected. In A4, A7 and A9 a second
  reviewer finished what the first left open.
- **Four corrections were not read again by a separate reader**, as far as the notes show. The review of all the corrections
  together came after them.
- **The identifiers T-2600 to T-2602 are in no comment of the code.** The targets have the names of §8.
- **The plan wants the verification and this section from somebody who wrote none of the parts.** The verification was made by who
  merged the parts, and this section was written by who wrote the record. The review was made by a separate reader.
- **Two steps of part V were made after the others**, by a reader that wrote none of the parts. Ten answers "held", drawn at
  random, were tried again: all ten hold. Each correction with a product part was taken away, or the log of an earlier run without
  it was read, and its test failed; for some the test only reads a document or a template. One test did not notice four of its
  places (F-62): it walked the product's own list. The list is now written in the test, and each of the four, taken away, makes
  it fail.

### 18.5 The review

Five rounds, by a reader that wrote none of the corrections. The first found two defects in the corrections; both are corrected. The
others found only words, in the record and in the documents.

### 18.6 What was run, and what was not

On the whole tree, `main` included, on a machine of 4 CPUs that other work shared:

- the full suite with the databases and the pooler: one failure, a test that holds a list of migrations and had not been
  brought up to date. It is corrected and passes. `limits` was run by itself and passes;
- build, vet, format, `tidy`, `generate-check`, `test/repo`, the suite of the official Go SDKs and `govulncheck`: ok;
- the pinned linter, golangci-lint v2.5.0: 0 issues;
- the race detector on `ledger`, `gateway`, `store`, `admin`, `move`, the broker, `audit`, `egress` and `authn`: no race and no failure;
- every one of the 58 fuzz targets for 30 seconds: no failure.

Not run here: the containers, a cluster, Compose, and the workflows. The CI of the pull request runs them, and it has not run on this
commit. What the assessors themselves did not run is in "Not assessed" of the record.

### 18.7 The definition of done

| §15 | Result |
|---|---|
| Every area has its coverage table; every question has an answer | **Not met for A1.** Met for the other fifteen; the tables are private until the advisories |
| Every finding has a proof, a verdict and a severity | Met, but that some limits and gaps of words or of tests were shown by reading |
| No critical, high or medium finding is open | **Met only with the exception of §5.4**: F-57, F-59 and F-60 are accepted and not corrected |
| Every low finding is corrected or accepted with a date | **Not met.** F-69 is left until after 1.0, and the maintainer was asked and has not answered yet. Most of the withheld ones are corrected; which ones stay as limits comes with the advisories |
| Every correction has a test that failed before it | **Not met as written.** Some corrections change only words, and not all of these have a test. See the last point of §18.4 |
| No existing test was weakened | Met as far as the review saw. Expectations changed where the behaviour did |
| The record in its form; a status for each identifier; the must rows of D-12 run | Met |
| No living document promises an independent assessment; the limitation is in the four places | Met, held by a test |
| Nothing public describes a withheld finding | Read in each round of the review; what it found was corrected |
| The private directory holds everything and was handed to the maintainer | **Not finished** when this was written: every withheld finding above low has the draft of its advisory, and the last hand-over comes after the merge |
| No file names a product or a model of an assessor | Met |
| The checks pass; the CI of the pull request is green | §18.6; **the CI has not run yet** |

Of the open points, two wait for the maintainer in 10.3: the three privacy limits (O-5), on which the maintainer was asked and has not answered yet, and the words
"not for production" of the README (O-4).
