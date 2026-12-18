# Threat model review, December 2026

- Date: 2026-12-10
- Reviewed commit: `444743d382eff483de0f73ca4248173e2edaa588`
- Closing commit: `9bbf90db57b9fbd2c25892530dd8ee57e93fa8dd`
- Reviewed by: the maintainers, by reading each control of the rows that epic 8 added or changed and opening each test named as its proof, for the review of release v0.4.0; no independent reviewer. The independent assessment is sprint 10.2 and takes this record and the [November record](threat-model-review-2026-11.md) as its map.
- Risk: high. Epic 8 adds five boundaries to the model (a shared counter store, a health listener, a client certificate at the inference listener, an edge in front of cells, a bundle carried between cells). A flaw in one of them is found by an attacker and not by a test that nobody wrote; the reviewers share the blind spots of the authors; and the suites that need containers or a cluster (compose, kind, identity providers, upgrade, the drill) were read, not run, for this record.

This is the release review that the [security model](security-model.md) and the release steps of
[CONTRIBUTING.md](../../CONTRIBUTING.md#releasing) require of v0.4.0. It covers everything merged after the November
review: epic 8 (sprint 8.1, the shared counter store; sprint 8.2, separate roles and the Helm chart; sprint 8.3, cells,
the pin of a silo, the bridge and the move of a tenant; sprint 8.4, certificate-bound tokens) and the other changes of
the range. It states the status of every identifier of the model, the findings F-22 to F-32 with their decisions, the
residual exposures, the supply chain as checked, the restore drill in force and what was not reviewed.

The "Closing commit" is the commit of the last code change of this review (the fix of the bridge reference, F-31,
made after the maintainer's decisions of 2026-12-10); the review's own commits come before and after it. The field is updated to the merge commit when the
release pull request is merged.

## Method

1. **The range.** The November review read `96cb793c`, which reached `main` squashed as `add3c65`. This review read
   `add3c65..444743d`: the four sprints of epic 8, sprint 12.3 as delivered (the restore drill and the upgrade policy), the support of
   PostgreSQL 18 and 19, the test speed-ups, four fixes (the outcome of an answer delivered completely, a cancelled
   load of a data key that no longer fills the cache, the fuzz finding in `openai.PrepareRequest`, the documents on
   organizations) and the dependency updates. The changed Go files of the range were listed and each was set against
   the rows whose code it is.
2. **The rows of epic 8** (TB-9 to TB-11, TM-61 to TM-85), written with the sprints' designs and marked in November as
   "not reviewed here", were read row by row. For each, the code that implements the control was opened and read, not
   only located: `internal/valkey`, the TLS configuration of the counter store (`cmd/pandokos/counterstore.go`), the
   scripts, keys and wire decoders of `internal/limits`, the fallback and the breaker, the health listener, the role
   checks of `internal/config` and the pools of `cmd/pandokos`, the chart's templates, secrets and network policies, the
   pin (`internal/store`, `internal/authn`, `internal/admin`), `internal/tenantmove` (manifest, import, verify, release,
   re-wrap), the bridge reference, the binding check (`internal/authn/binding.go`, `authorities.go`), the gateway's
   reading of the peer certificates, and the escalation guard of an issuer's update.
3. **Each test named as a proof** of those rows was opened and its assertions read, and kept only if it would fail
   with the control removed. Where none did, a focused test was added in the control's package (below). Each added
   test was run, and the two that a code fix comes with were run against the code without the fix and seen to fail.
4. **Boundaries and threats the model did not name** were added: TB-12 (edge to cell), TB-13 (cell to cell, the move
   bundle), TM-86 (an altered bundle) and TM-87 (one role's process holding another role's credentials).
5. **The rows outside epic 8** (TB-1 to TB-8, TS-1 to TS-3, TM-01 to TM-60) keep the status the November review
   gave them where the range did not touch their control. Where it touched their code (the pipeline of the gateway,
   which now hands the peer certificates to the token check; the store's connections, which now check the pin; the
   vault's providers and the single flight of a data key's load; the listeners of `internal/server`; the issuer's
   members), the change was read against the row. Those of their proofs that need no container or cluster ran in the unit and
   database suite of the reviewed tree with this review's changes (results below); they were not opened again.
6. **Statuses** have the November meanings: **proved**, **proved (wording corrected)**, **test added**, **fixed**, and
   "; residual accepted" when the maintainer has accepted the residual exposure the row states.

What this method does not give: `TestThreatModelTraceability` holds a proof to exist and to be unique, not to assert
the row; opening a test is a reading. The review is not a penetration test, and it is not independent.

Proofs the review changed:

| Row | What the review found | What it did |
|---|---|---|
| TM-64 | `gateway.TestStoreFailure` is about the ledger (sprint 5.1), not the counter store; `limits.TestSharedExpiry` asserts lifetimes on the counters it names, not on every key | Replaced by `limits.TestSharedKeysExpire` (every key after every script), `limits.TestFallbackStoreFull` (a full store) and `limits.TestSharedWarnsOfEviction` (the warning that was already tested and not named) |
| TB-9, TM-61 | No test built the TLS configuration of the counter store: `valkeyTLS` could have verified nothing and every test would have passed (the test store has no TLS) | Added `main.TestValkeyTLS`; the warning of F-26 has `config.TestStoreTLSWarning` |
| TB-10 | Nothing bounded the idle time of the health listener's connections (F-27) | Fixed, with `server.TestHealthListenerLimits` |
| TM-85 | The row did not name the escalation guard, which `admin.TestNoEscalationCredentials` proves | Wording corrected and the test named |
| TM-46, TM-47 | The rows still said "per gateway instance until the shared store of epic 8" | Wording corrected; `limits.TestSharedReserveAtomic`, `limits.TestFallbackAllow` and `limits.TestSharedEqualsLedger` named |
| TM-60 | The chart's choice between a digest and a tag had no test, and the Kubernetes guide did not say to run by digest | `chart.TestImageByDigest` added; the guide says it (F-29) |

Tests added by this review: `limits.TestSharedKeysExpire`, `limits.TestFallbackStoreFull`, a case of
`valkey.TestClientOptions` (an `OOM` error reply is classed `other`, not a failure of the store), `main.TestValkeyTLS`,
`config.TestStoreTLSWarning`, `server.TestHealthListenerLimits`, `chart.TestImageByDigest` and
`tenantmove.TestBundleFileDigests`. Code changed: the warning of F-26 (`internal/config/validate.go`) and the idle timeout
of F-27 (`internal/server/health.go`).

## Findings

Decisions are `fixed`, `test added`, `wording`, `accepted`, `deferred` or `maintainer action`, as in November. "Shown
by" is the test or the document that a reader opens to see the decision hold. Findings are numbered after the last
of the November record. A `deferred` or `maintainer action` decision below is this review's proposal: the maintainer
confirms it, or decides otherwise, before the release is tagged, and the "Accepted by" column is filled then.

| Finding | Decision | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|
| F-22 | wording | The rows TM-46 and TM-47 of the security model | - | - | Both rows still said that limits are counted per gateway instance "until the shared store of epic 8". With `limits.store.kind: valkey` the instances count together and a reserve is atomic across them; with `memory` each counts alone, and a gateway without the worker role is refused `memory`; with `allow` an outage degrades to per-instance counters with the bound ADR 0078 states. Low |
| F-23 | test added | `limits.TestSharedKeysExpire` | - | - | TM-64 said "every key has a lifetime". Two keys of the installation have none: the index of reservations by expiry (`P:exp`) and the index of tenants by period (`P:pt`). Their entries are removed by the scripts (a settle, a release or the sweep; the fold of a tenant whose state is gone), as the designs of sprints 8.1 (section 5.3) and 8.2 (section 5.6) say, so they do not grow without bound; no test showed either. The test runs every script, checks the lifetime of every key of the prefix, and shows both indexes empty. Wording corrected. Low |
| F-24 | test added | `limits.TestFallbackStoreFull`, `valkey.TestClientOptions` | - | - | TM-64 said that a full store makes "the failure policy of `limits.on_store_failure`" apply. It does not: a store at `maxmemory` with `noeviction` answers a write with an `OOM` error reply, which is classed `other`, not a failure of the store, so the breaker stays closed and every request with limits is refused with 503 under `refuse` and under `allow` alike. This fails closed, which is the safe side; an operator who chose `allow` to keep serving through an outage does not get that for a full store. Wording corrected. Low |
| F-25 | test added | `main.TestValkeyTLS` | - | - | The TLS configuration of the counter store (`valkeyTLS`, mode `verify-full`) had no test: the test stores run without TLS. The test shows the chain verified against `ca_file`, a certificate of another authority refused, a certificate that does not name the address dialled refused (the name comes from the address, through `tls.Dialer`, since the configuration sets no `ServerName`), `disable` giving no TLS and another mode an error. Medium: a control of TB-9 that no test held |
| F-26 | fixed | `config.TestStoreTLSWarning` | - | - | The replicas guide calls `limits.store.valkey.tls.mode: disable` "an acknowledged alternative, as for the database", but the database warns when TLS is off towards an address that is not loopback, and the counter store did not. `serve` now warns (`limits.store.valkey.tls.mode`: "the connection to the counter store is not encrypted") when the kind is `valkey`, the process has the gateway or worker role and an address is not loopback; the configuration reference lists it. Low |
| F-27 | fixed | `server.TestHealthListenerLimits` | - | - | The health listener (TB-10) set a header timeout and a header size but no idle timeout, and no read timeout: `net/http` then keeps an idle keep-alive connection open for ever, so whoever can reach the listener could hold connections without limit. It now has the idle timeout of the other listeners' default, 120 s, a constant like its other limits. Low: the listener is bound where the operator says and, in the chart, reachable only by the scraper |
| F-28 | wording | The row TM-85 of the security model | - | - | TM-85 named the audit of an issuer's binding members and not the escalation guard: on a tenant's issuer, clearing `require_certificate_binding` or adding an authority is a grant that needs what the mapped service accounts can do (`escalation_refused`), and removing an authority or requiring the binding is not (`admin.TestNoEscalationCredentials`, subtest "updateTokenIssuer certificate binding"). A platform-level issuer is not guarded, which is the residual of TB-6 accepted on 2026-11-23. Low |
| F-29 | fixed | `chart.TestImageByDigest`, and the paragraph "Run by digest" of section 4 of the Kubernetes guide | - | - | The chart names the image by the tag of its `appVersion` unless `image.digest` is set, and the Kubernetes guide never mentioned the digest, while the container guide says to run by digest in production (TM-60). The guide now says to verify the release's digest and set it; the test shows the digest wins over the tag in every Deployment and in the migration job. Low |
| F-30 | deferred | The rows TB-13 and TM-86 of the security model; `tenantmove.TestBundleFileDigests` | sprint 10.2 | - | The manifest of a move bundle is not authenticated. Every command checks the files against the manifest's digests, but whoever can write the bundle between `export` and `import` can change a file and its digest together; `import` then commits what the bundle says, including platform rows the destination lacks (a provider, an endpoint, a model, a platform-level issuer). `release` finds a changed record file only afterwards, when it compares the record files with the source's rows; a change to a state table (webhook destinations, the outbox's streams and dead letters, the roll-ups) or to a dependency is found by nothing. The digest of the manifest is written in the source's platform log, but `import` takes no expected digest, and the source digest a re-wrapped manifest carries is a field of that manifest. The integrity of the bundle rests on the operator's custody ("treat it as a backup", tenant-move guide section 8). Proposed: `import` requires the digest of the manifest as exported (from the export's output or the source's log), and `rewrap` keeps the exported manifest beside the new one, so that every file but the data keys is checked against what the source wrote; or the export authenticates the manifest with a key the two cells share. Medium |
| F-31 | fixed | The row TB-12 of the security model; `compose.TestBridgeEdgeConfig` | - | - | The bridge reference (`deploy/compose/bridge/haproxy.cfg`) ends TLS in its `https` frontend and sends the requests to the cells in plain HTTP (`server … :8080` without `ssl`), with every key, token and content in them; its comment says that a cell "may serve TLS itself: add ssl verify required ca-file", while the replicas reference re-encrypts by default. Its `-tls` passthrough backends point at the same port 8080, so one of the two halves cannot work against one cell as written. It is a reference to read, not a deployment. Proposed for the maintainer before v0.4.0 is tagged: the `server` lines of the `https` backends re-encrypt with `ssl verify required ca-file … sni`, the `-tls` backends name a port of their own, and the stub backends of `compose.TestBridgeEdgeConfig` serve TLS. **Fixed before v0.4.0 was tagged:** the `server` lines of the `https` backends re-encrypt to the cell's load balancer and verify its certificate with the cells' certificate authority (`/usr/local/etc/haproxy/certs/cells-ca.pem`, mounted, never committed) and the cell's name (`ssl verify required ca-file … verifyhost … sni …`), and the readiness check goes over TLS the same way (`check-ssl check-sni`), as the replicas reference does to its instances; the `-tls` passthrough backends name a port of their own on the cell (9443), a TCP entry that sends the connection untouched to the gateways' inference listener. `compose.TestBridgeEdgeConfig`, run for this record, checks the reference with `haproxy -c` and runs both frontends against stub cells that serve TLS: the `https` hop is verified TLS, a cell with a certificate of another authority is refused, and the `-tls` backends see the caller's client certificate. The bridge README and the cells guide say so. Medium |
| F-32 | maintainer action | The status lines of ADR 0081, 0083, 0084, 0085 and 0087 | - | - | Five decisions of the release are still `proposed` at the reviewed commit: 0081 (separate roles), 0083 (supported Kubernetes versions), 0084 (the pin of a silo cell and the bridge), 0085 (moving a tenant) and 0087 (certificate-bound tokens); ADR 0078 (the counter store) was accepted by the maintainer on 2026-12-02. The residual exposures of TB-10 to TB-13 and TM-66 to TM-87 rest on them. Proposed: the maintainer accepts or amends them before the release, as for ADR 0078. **Done on 2026-12-10:** the maintainer accepted ADRs 0081 to 0085 and 0087 for v0.4.0 (0082, the mechanism of rolling minor upgrades, was proposed too and is accepted with them), and the residual exposures that rest on them are accepted below. Low (process) |

Observations that are not findings:

- The fuzz finding fixed in the range (`openai.PrepareRequest` did not check the case of members) is in a function with
  no caller in production: the gateway parses a body with `ParseOperation`, which refuses a member in another case,
  inside `stream_options` too. It was an assertion of the fuzz target, not a crash, and is not a vulnerability.
- The restore drill in force was run on the tree of sprint 8.1 (see below); the drill suite has since moved its later
  major from PostgreSQL 18 to 19.
- With the warning of F-26, a Compose or chart installation that sets `disable` towards a store on another host now
  prints one warning line at start; nothing is refused.

## Status of every identifier

Every identifier of the [security model](security-model.md) has one row. The status is after this review.

| ID | Status | Note |
|---|---|---|
| TB-1 | proved | the pipeline now hands the peer certificates to the token check, after nothing else is read; unchanged otherwise |
| TB-2 | proved; residual accepted | F-20 (the scraper's key reads more than metrics on this listener) stays deferred to sprint 10.2; `createOrganization` and `createOrganizationTenant` of a silo answer 409 |
| TB-3 | proved | the store's transactions also check the pin of a silo (TM-74) |
| TB-4 | proved; residual accepted | as in November |
| TB-5 | proved |  |
| TB-6 | proved; residual accepted | as in November; the issuer gained two members (TM-82, TM-85) |
| TB-7 | proved; residual accepted | out of scope (issue #33); a data key's load is now a single flight, still under `vault.TestOpenerCache` |
| TB-8 | proved | the new instruments (counter store, cells) carry closed attributes and no tenant |
| TB-9 | test added | F-25: `main.TestValkeyTLS`; F-26: the warning for `disable`; the other proofs opened and kept |
| TB-10 | fixed | F-27: the idle timeout; the residual (the token in clear, on a network the policy limits) rests on ADR 0081, accepted on 2026-12-10 (F-32) |
| TB-11 | proved | proofs opened and kept; the residuals (no revocation list, TM-83) rest on ADR 0087, accepted on 2026-12-10 (F-32) |
| TB-12 | proved | new row: the edge to a cell; residual: the edge reads what it ends; F-31 fixed |
| TB-13 | test added | new row: the move bundle; `tenantmove.TestBundleFileDigests`; residual F-30, deferred to sprint 10.2 |
| TS-1 | proved |  |
| TS-2 | proved |  |
| TS-3 | proved; residual accepted | F-18: the Compose reference follows a moving minor tag |
| TM-01 | proved |  |
| TM-02 | proved |  |
| TM-03 | proved |  |
| TM-04 | proved | the sender-constrained path (sprint 8.4) is now built; TM-81 and TM-82 hold it |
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
| TM-44 | proved | `internal/server` changed (roles, the health listener, the request for a certificate); `server.TestStrictParsing` ran |
| TM-45 | proved |  |
| TM-46 | proved (wording corrected); residual accepted | F-22; accepted on 2026-11-24 as "per instance", which now holds with `kind: memory`; the bound of `allow` during an outage is stated by ADR 0078, accepted on 2026-12-02 |
| TM-47 | proved (wording corrected); residual accepted | F-22; as TM-46 |
| TM-48 | proved |  |
| TM-49 | proved | `server.TestHeaderLimits` ran |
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
| TM-60 | fixed | F-29: the Kubernetes guide runs by digest; `chart.TestImageByDigest` |
| TM-61 | test added; residual accepted | F-25 (the test of TLS), F-26 (the warning for `disable`); whoever holds the password and the network can set any counter: ADR 0078, accepted 2026-12-02 |
| TM-62 | proved | the canary scans opened and kept; the store shows which tenants are active and how much they spend, inside the installation's trust boundary (ADR 0078) |
| TM-63 | proved |  |
| TM-64 | test added | F-23, F-24: wording corrected; three proofs replaced or added |
| TM-65 | proved; residual accepted | rate windows and slots start empty after a loss: ADR 0078, accepted 2026-12-02 |
| TM-66 | proved |  |
| TM-67 | proved | residual (whoever writes the store makes a worker do a bounded read) rests on ADR 0081, accepted on 2026-12-10 (F-32) |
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
| TM-83 | proved | the residual (an identity provider binds to whatever its trust store accepts) rests on ADR 0087, accepted on 2026-12-10 (F-32) |
| TM-84 | proved |  |
| TM-85 | proved (wording corrected) | F-28: the escalation guard named, with its proof |
| TM-86 | test added | new row: an altered bundle; `tenantmove.TestBundleFileDigests`; residual F-30 |
| TM-87 | proved | new row: one role's process and another role's credentials; residuals (the key-encryption key in every role, the counter store's credential shared by gateway and worker) rest on ADR 0081, accepted on 2026-12-10 (F-32) |
| TM-88 | test added | new row (sprint 13.4): the pin of a cell names an organization; `store.TestOrganizationPin`, `store.TestCellOutside`, `authn.TestOrganizationPinRefusesOtherOrganization` |
| TM-89 | test added | new row (sprint 13.4): the key service's token creates and destroys only keys under the prefix of the organization keys; the policy files and the erasure are tested against the double and both services |
| TM-90 | test added | new row (sprint 13.4): the client secret of an organization's sign-in provider is sealed and appears nowhere; `signin.TestSigninCanary` |
| TM-91 | test added | new row (sprint 13.4): the organization of a sign-in is the stored transaction's; `signin.TestOrganizationFromTransaction` |
| TM-92 | test added | new row (sprint 13.4): the addresses of a customer's provider pass the egress guard; `signin.TestEgress` |

Of the 28 identifiers that epic 8 added with the sprints' designs (TB-9 to TB-11, TM-61 to TM-85): 23 were proved as
written, 1 had its wording corrected (TM-85), 3 had a control without a test (TB-9, TM-61, and TM-64, whose wording was
corrected too) and 1 had a gap that is fixed (TB-10). TB-12, TB-13, TM-86 and TM-87 are new rows. Of the rows outside
epic 8, TM-46 and TM-47 had their wording corrected and TM-60 was fixed.

## Residual exposures

The residual exposures of the model, with the date the maintainer accepted each. The November list holds, with two
restatements (limits per instance; the certificate binding of a platform-level issuer); the exposures that epic 8 brings are listed after it, accepted where ADR 0078
(accepted on 2026-12-02) or the ADRs of epic 8 accepted on 2026-12-10 (F-32) state them, and on 2026-12-10 where the
maintainer accepted them with the review.

| Exposure | Where | Accepted by the maintainer |
|---|---|---|
| The scraper's `platform-auditor` key reads more than metrics on the administration listener (F-20); target: sprint 10.2 | TB-2 | 2026-11-24 (O-5, O-8) |
| Whoever holds the key service's token and the database unwraps every data key while the token lives | TB-4, TM-24 | 2026-11-24 (O-8) |
| A shared issuer is separated between tenants by the audience alone | TB-6 | 2026-11-23, restated 2026-11-24 |
| A token cannot be revoked before it expires | TB-6, TM-04 | 2026-11-23, restated 2026-11-24 |
| A platform administrator can repoint a platform-level issuer, or loosen its certificate binding, and act as the service accounts mapped to it | TB-6, TM-85 | 2026-11-23, restated 2026-11-24, restated 2026-12-10 to include the certificate binding |
| Confidentiality of a tenant's data against whoever runs the hosts, the database or the backups (issue #33) | TB-7 | 2026-11-24 (O-8) |
| The Pandokos image of the Compose references follows a moving minor tag (F-18) | TS-3 | 2026-11-24 (O-8) |
| A known username can be locked out for the lock duration | TM-09 | 2026-11-24 (O-8) |
| A URL with a token in its path is readable by every holder of `event_destination:read` | TM-19 | 2026-11-24 (O-8) |
| A backup older than a rotation still opens credentials until its key version is destroyed | TM-26 | 2026-11-24 (O-8) |
| The residual path of a platform administrator, and the pending-password gap; target: sprint 10.2 | TM-30 | 2026-11-24 (O-8) |
| With `limits.store.kind: memory` limits are counted per instance (restated: until v0.4.0 there was no other way) | TM-46, TM-47 | 2026-11-24 (O-8) |
| With `limits.on_store_failure: allow`, rate and concurrency can reach *N* times their value during an outage of the store, and a request of the outage is missing from the shared period counters for a bounded window | TM-46, TM-47 | 2026-12-02 (ADR 0078) |
| Whoever holds the store's password and reaches its network can set any counter; rate windows and slots are not recoverable after a loss | TB-9, TM-61, TM-65 | 2026-12-02 (ADR 0078) |
| The database owner role can rewrite an audit chain; the chain shows it | TM-50 | 2026-11-24 (O-8) |
| The SBOM on the release page is an unsigned copy (F-19) | TM-60 | 2026-11-24 (O-8) |
| A fuzz crash shows its stack trace in a public log before it is fixed (F-21) | process | 2026-11-24 (O-4, O-8) |
| The counter store shows which tenants are active and how much they spend, to whoever can read it | TM-62 | 2026-12-10 |
| The health listener's scrape token travels in clear inside the cluster | TB-10 | 2026-12-10 (ADR 0081) |
| Whoever writes the counter store can make a worker do a bounded read of the ledger | TM-66, TM-67 | 2026-12-10 (ADR 0081) |
| Every role holds the key-encryption key; the gateway and the worker share the store's credential | TM-87 | 2026-12-10 (ADR 0081) |
| No revocation list for client certificates; an identity provider binds a token to whatever certificate its trust store accepts | TB-11, TM-83 | 2026-12-10 (ADR 0087) |
| An edge that ends TLS reads every credential and content it carries | TB-12 | 2026-12-10 (ADR 0084) |
| The manifest of a move bundle is not authenticated; its integrity between `export` and `import` is the operator's custody (F-30) | TB-13, TM-86 | 2026-12-10, until sprint 10.2 (F-30 deferred) |

Carried forward, not accepted here: forbidding every link-local address for every class (O-3) and a fuzzing service
that reports privately (O-4) are for the assessment of sprint 10.2, as in November.

## Supply chain

What the project states about its supply chain, read against the reviewed tree for what the range added: a direct
dependency, the Helm chart, the tools of the chart and cluster suites, and the Valkey, HAProxy and PostgreSQL images of
the new references. The files read are `go.mod`, `.github/dependabot.yml`, the three workflows, `test/kind/tools.lock`,
the chart (`Chart.yaml`, `values.yaml`, `values.schema.json`, the templates), the Compose files of `test/valkey`,
`deploy/compose/replicas` and `deploy/compose/bridge`, and the repository tests that hold them.

| Stated control | What the tree does | Result |
|---|---|---|
| Few direct dependencies, each justified | One new: `github.com/valkey-io/valkey-go` v1.0.80 (ADR 0078); `repo.TestStoreLayering` keeps it in `internal/valkey` alone. OpenTelemetry moved from 1.47.0 to 1.48.0 and indirect modules with it | holds |
| Versions pinned with checksums; updates by reviewed pull requests | `go.sum`; Dependabot entries for both Go modules, the actions, the Dockerfile and every directory that pins images: `test/valkey` and `test/valkey/floor` (Valkey 9.2.1 and 8.1.12, by digest), `deploy/compose/replicas` (Valkey, PostgreSQL 19.0, HAProxy 3.4.9 and Traefik v3.8.0 in its overlay files, by digest), the PostgreSQL majors of `test/db` (ADR 0080) | holds; `repo.TestDependabotCoverage` and `repo.TestEverythingPinned` pass |
| Actions pinned to commits, minimal permissions | the new jobs `chart` and `kind` of `ci.yml` use pinned actions | holds; `repo.TestActionsPinned` passes |
| The chart's tools | `helm` v4.3.2, `helm3` v3.22.1, `kind` v0.33.0, `kubectl` v1.37.3 and `kubeconform` v0.8.0 pinned in `test/kind/tools.lock` with a SHA-256 per architecture, downloaded and verified by `make chart-tools`; the node images by digest. Dependabot does not see this file: a pull request moves it by hand, with the Kubernetes guide (section 11) and ADR 0083. The lock says the node images were not compared with kind's release notes | holds as stated; moved by hand, not by an automated tool |
| The chart | Not published by the release workflow: it is installed from the repository at the signed tag, so its integrity is the tag's. It renders no Secret, pins no third-party image (the one image is Pandokos), and names the image by `image.digest` when it is set, by the tag of `appVersion` (0.4.0) otherwise | holds; F-29: the guide now says to set the digest |
| Images of the references by digest | the Valkey, PostgreSQL, HAProxy and Traefik images of the new references are pinned by digest; the Pandokos image of the Compose references follows the minor tag (`0.3` at the reviewed commit, moved by the release pull request; F-18, accepted) | holds |
| The bridge reference holds no secret | `repo.TestBridgeReference` (no private key, key or password in the files the guide names; no certificate file in the directory) | holds |
| Scans and the release pipeline | unchanged in the range (`release.yml` was not touched); the November rows hold | holds; not re-run here |

The repository settings (the two rulesets, Dependabot security updates, secret scanning) were not read again for this
record; the nightly `settings` job checks the rulesets.

## Restore drill in force

The drill in force is the [record of December 2026](../operations/restore-drill-2026-12.md), which replaced the November
record because the procedure gained step 4.4a (a counter store that kept its data after a restore) and case R1. It was
run on 2026-12-01 on the tree of sprint 8.1 (commit `5804cfd`), with PostgreSQL 16.16 for the source and the targets
and 18.7 for the later major, OpenBao 2.7.3 and Valkey 9.2.1. Since then the drill suite takes its later major from
`test/db/latest` (PostgreSQL 19, ADR 0080); the `drill` job on the release commit is the check of the release. This
review did not run the drill. The restore of a silo cell (a database that holds a pinned tenant) is not one of its cases.

## Results of the checks

On the reviewed tree with this review's changes, with the test database and the test Valkey of the repository:

- `go test ./...` (the default build tags, with the database and the Valkey of `test/db` and `test/valkey`): every
  package passed, 64 with tests, among them `cmd/pandokos`, `internal/admin`, `internal/authn`, `internal/gateway`,
  `internal/limits`, `internal/tenantmove`, `test/cells`, `test/e2e`, `test/isolation`, `test/replicas`,
  `test/topology` and `test/repo`. Tests that skip for want of an environment were not counted.
- `go test -race` on the packages this review changed or added tests to: `internal/config`, `internal/server` and
  `internal/valkey` whole, the new and neighbouring tests of `internal/limits`, `internal/tenantmove` and
  `cmd/pandokos`: passed.
- `go test -tags chart ./test/chart/` with Helm 4 (the tools of `test/kind/tools.lock`): passed; `chart.TestImageByDigest`,
  `chart.TestMountsByRole` and `chart.TestNetworkPolicies` also with Helm 3.
- `go vet ./...`: clean. The linter of the repository on the changed packages: no issue.

## Organizations (sprint 13.1)

Sprint 13.1 adds a boundary after this review's tree: the organization scope ([security model](security-model.md#the-organization-scope)).
It was designed with its tests, not reviewed here as a whole; the identifiers above are unchanged. What it adds, and the
test that holds each point:

- A principal of one organization reads or administers nothing of another organization or of a tenant that is not its own: every
  operation under `/v1/organizations/{organization}` answers as an unknown resource (`admin.TestOrganizationOperationsAreIsolated`).
- An organization session sees no row of any tenant table, and its tables are in the matrix of every role and scope
  (`isolation.TestOrganizationSessionSeesNoTenantRow`, `isolation.TestOrganizationTableMatrix`); the definer functions return metadata
  only (`isolation.TestOrganizationDefinerFunctions`).
- No role other than the platform's holds `kek:rotate`, and the organization form of a data key is written only after completion
  (`vault.TestFormBeforeAndAfterCompletion`, `vault.TestOrganizationForm`); the bytes of an organization key appear in no log
  line (`vault.TestOrganizationKeyCanaries`).
- The permissions are the ones of the registry; `tenant:write` no longer exists: the platform creates and updates no tenant (`authz.TestOrganizationPermissions`).

Residuals: tenant names are unique in the installation (a `409` can reveal a name); the transit key is the installation's for
every organization until sprint 13.4. The next review covers the boundary as a whole.

## Sprint 13.2: identity by level

Sprint 13.2 adds boundaries after this review's tree ([security model](security-model.md#identity-by-level-sprint-132),
[ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)).
It was designed with its tests, not reviewed here as a whole. What it adds, and the test that holds each point:

- One identity maps onto one account: `UNIQUE (issuer_id, subject)` in `identity_mapping`, so a token resolves to one account
  whatever the level, and no tenant claim decides it (`admin.TestIdentityIsMappedOnce`, `authn.TestLegacyPlatformIssuer`).
- Keys and tokens of one account are equal in what they may do (`admin.TestKeyAndTokenOfOneAccountAreEqual`); a platform or
  organization account never reaches the inference listener (`account_not_for_inference`).
- Operations of the identity routes are isolated by level: a principal of one organization reads nothing of another
  (`admin.TestIdentityOperationsAreIsolated`); the new tables are in the matrix of every role
  (`isolation.TestIdentityTableMatrix`, `isolation.TestIdentityNewTablesAreAllCovered`, `isolation.TestIdentityDefinerFunctions`).
- The owner policies of migration 0022 serve definer functions only: no runtime role reads a row through them
  (`isolation.TestIdentityOwnerPoliciesGiveNoRuntimeRoleARow`); the gateway role reaches the organization and platform logs only
  through the failure-audit function (`isolation.TestIdentityGatewayRole`).
- Sign-in names an organization optionally, and an unknown organization answers as an unknown user
  (`account.TestSignInPerOrganization`).
- Bearer tokens on the admin listener map to platform or organization accounts and follow the certificate binding
  (`authn.TestTokenOnAdminListenerOfAccounts`, `authn.TestBoundTokenOnAdminListener`).
- The canaries of the new routes hold: no secret appears in a log line or an audit row (`admin.TestIdentityCanary`,
  `admin.TestIdentityAudit`).
- The conversion of v0.4 registrations is idempotent and refuses what it cannot place, with a reason
  (`upgrade.TestCompletion`, `upgrade.TestMirrorFollowsTheOldTables`, `upgrade.TestUserSplit`).

Residuals: until `pandokos upgrade complete` the mirror of v0.4 tenant issuers is read-only and a v0.4 rename is not followed;
legacy platform issuers (the tenant claim, M81) are accepted until v1.0.0; the tenant move carries identity in the v0.4 form
until sprint 13.4. The next review covers the boundary as a whole.

## Sprint 13.3: governance

Sprint 13.3 adds boundaries after this review's tree ([security model](security-model.md#governance-sprint-133),
[ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md),
[ADR 0093](../adr/0093-usage-totals-by-level.md), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).
It was designed with its tests, and the verification of its plan was made by an agent that wrote none of the parts. What it adds:

- **A new outbound channel.** An organization configures one webhook; the worker requests its address. The address passes the egress
  guard of the destinations of tenants at the write and at every delivery (scheme, resolution, private ranges unless the operator lists the
  host, no redirects), and `localhost` is refused at registration unless listed; a loopback or metadata address cannot be reached by an
  organization (the address checks of T-1570 and the egress cases of the delivery tests T-1571). The address is readable by the holders of `organization_event:read` and appears in
  the audit log by host only.
- **A secret of the organization's own.** The signing secret is generated by the server, shown once, sealed under the organization's key (form
  `0x04`), unreadable by the admin role, and rotated with the key (T-1546, T-1574); no log line, problem, audit detail, metric,
  notification or export holds it (the canary T-1573). An erased organization loses the webhook and the log before its keys.
- **Totals across tenants.** An organization reads sums per tenant and the platform sums per organization, from the hourly rollups through
  definer functions that return no principal, key, request or, for the platform, tenant; no policy of `usage_record` names the organization scope
  (T-1539, T-1567, T-1568). The cost per organization is now data of the platform's auditors (`platform_usage:read`, O-9).
- **Two owners of counters.** An organization's counters sit in the shared store beside the tenants'; an organization identifier is never a tenant's.
  A refusal at level `platform` carries no limit or remaining, so a tenant cannot read the sum of its siblings' usage (T-1553).
- **Isolation of the new routes.** Every route under `/v1/organizations/{organization}` that the sprint adds is generated into the cross-organization
  test (T-1575); every new table is in the harness; a tenant session reads the ceilings that apply to it through `tenant_organization_id()`.
- **A function the kernel runs for every binary** is replaced: `tenant_guard` (same signature, body verbatim plus one call; T-1548).

Residuals: the per-minute and concurrency ceilings of the platform can admit up to twice their value while v0.4.1 and v0.5 gateways run together
(O-1); an event skipped after its last attempt is not delivered and is recovered by export; the report over thousands of tenants takes seconds
(R-6). The next review covers the boundary as a whole.

## Not reviewed

- Any independent review: this one is by the maintainers. Sprint 10.2 is the independent assessment.
- The suites behind a build tag that need containers or a cluster were read, not run, for this record: compose
  (`TestBridgeEdgeConfig`, the replicas references and their canary), kind (the chart installed, its network policies
  and rolling upgrade), identity providers (`TestKeycloakCertificateBoundToken`), upgrade, container, browser and the
  drill. CI runs them on the release pull request.
- Each test was read against its row, not run against a mutant, except the tests this review added: the two that
  come with a fix were run against the code without it and failed.
- The dependencies' own code: `valkey-go` was read only where the TLS name is inferred from the address dialled; Helm,
  HAProxy, Valkey and Kubernetes were not read.
- Identity providers other than Keycloak for certificate-bound tokens: the release notes say Ory Hydra and authentik
  were not verified.
- Kubernetes beyond the chart: the admission of the cluster, the CNI that enforces the network policies, the
  scraper's own configuration.
- The security of the edge itself (HAProxy's configuration beyond the reference's routing and its TLS settings), and
  any edge other than the reference.
- Timing side channels, and cryptographic code beyond its tests (the thumbprint comparison is constant time, read).
- The repository settings and the Actions settings: not read again since November.
- The PostgreSQL 18 and 19 support beyond the migrations' tests: no change of a policy, grant or function was found in
  the range other than migrations `0018` to `0020`, which were read for the rows they serve.
