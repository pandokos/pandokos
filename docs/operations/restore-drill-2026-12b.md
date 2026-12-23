# Restore drill, December 2026, with connections

The record of the drill of the procedure in the [backup and restore guide](backup-and-restore.md): what was
run, what it proved, what it found, what cannot be recovered and what must be entered again, and how long it
took. Decisions: [ADR 0076](../adr/0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md),
[ADR 0078](../adr/0078-the-shared-counter-store.md),
[ADR 0100](../adr/0100-credentials-that-renew-themselves.md).

This record **replaces the [first record of December 2026](restore-drill-2026-12.md) as the one in force**, for release
v0.6.0. The installations of that drill held no data of the module `credential-broker` (finding F-41 of the
[threat model review](../architecture/threat-model-review-2026-12c.md)), and the recovery after a lost key did not know
it (F-40). The procedure changed with both: step 6.3 brings connections back, step
[5.g](backup-and-restore.md#step-5-g) is new, and the suite has one more case, CB. The earlier records,
[November](restore-drill-2026-11.md) included, stay as they were written; their cases are run again below, and their
findings G-1 to G-11 and F-1 still hold and are not repeated.

## What was drilled

- **Tree:** the branch `docs/release-v0.6.0` on commit `cdaf2c5` with the changes that close F-40 and F-41 not committed
  yet (`test/drill`, `deploy/postgres/recover-lost-kek.sql`), run on 2026-12-23. The code of the binary is that of
  `cdaf2c5`, at schema 36. **What came after it, on the same day, is not in this run:** the migration `0037`, which replaces
  one function that lists connections and changes no table and no row, the share of brokered calls for each tenant and the
  digest that `organization-move` asks for (F-44, F-43 and F-42 of the review). The drill was not run again for them; the
  `drill` job of the CI runs it on the release commit. **Command:** `PANDOKOS_DRILL_REPORT=<absolute path> make test-drill` with the default sizes
  (`go test -tags drill -count=1 -timeout 30m -parallel 4 ./test/drill/...`), with `GOMAXPROCS=2`.
- **Versions:** the binary of the tree (`dev`, built with Go 1.26.0, not the release toolchain); PostgreSQL 16.16 for
  the source and the targets, 19.0 for the later major; OpenBao 2.7.3 with integrated storage for the key service;
  Valkey 9.2.2 for the counter store of case R1. Every image is pinned by digest.
- **How:** as in the earlier records: each case has a Compose project of its own, an installation made as the guides
  say with four tenants, backups, a rotation, a deletion, the loss of the source, and a restore into an empty server by
  the steps of the guide.
- **What each tenant now holds besides:** a program with the role `connection-user`, and three connections: `static` (a
  bearer credential, a canary of the tenant), `machine` (client credentials: the client secret and the access token) and
  `person` (an OAuth application of the tenant's organization, whose client secret is sealed under the organization's
  key; a consent, with its access and refresh token). A call through each is made before the first backup, so every
  backup holds the tokens and the records of the calls. The authorization server and the external API are those of the
  test suite.
- **After every restore:** the assertions of the earlier records, and for each tenant: the records of brokered calls are
  as many as in the backup; a call through each connection reaches the external API **with that tenant's own
  credential**, the access tokens of the backup included; and, once the stored token is due, a call through `machine` and
  through `person` arrives with a **new** token, so the restored client secret, the application's secret and the refresh
  token open and are accepted.
- **Secrets:** as before, and the credentials of connections, the client secret and every access and refresh token
  issued are canaries too: found in no output, no server log, no backup in plain text and not in the report.

## The cases

| Case | Test | Proof |
|---|---|---|
| L1, logical restore | TestRestoreLogical | Steps 4.1 to 4.7 on an empty server; the schema-only dumps equal; `migrate status` exits 0; every assertion above |
| P1, base backup with WAL to the end of the archive | TestRestorePhysical | The archive holds the deletion; roles and the passwords of the login users came with the backup; every assertion above for the two tenants left whole |
| P2, base backup to the restore point of B1 | TestRestorePhysical | The same for the four tenants, with the older key kept; a server of another major refuses the base backup with PostgreSQL's own message |
| R1, a restore with a counter store that kept its data (logical and physical) | TestRestoreWithCounterStore | Without step 4.4a the counter exceeds the restored ledger; with it, the counter at the first request equals the ledger plus that request |
| K1, the backup and its key | TestKeyCasesFile | Everything works, connections included; nothing entered again |
| K2, a backup older than a rotation, the old key kept | TestKeyCasesFile | Both readings of the guide; every credential opens, those of connections included |
| K3, the same backup without the old key | TestKeyCasesFile | `serve` refuses naming the version; the script counts, for the four tenants, 8 connection credentials and 8 connection tokens removed and 4 applications disabled; every connection answers `409 no_credential` and shows that status; then the recovery of F-40, below |
| K4, the key lost entirely | TestKeyCasesFile | The script for each version, the same counts and the same recovery |
| S1, the service restored from its snapshot | TestKeyCasesService | Everything works, connections included |
| S2, the old version still in range | TestKeyCasesService | Everything works, connections included; the worker re-wraps |
| S3, the old version trimmed | TestKeyCasesService | As K3, with a `transit-…` identifier |
| S4, the key lost in three forms | TestKeyCasesService | As K4: key deleted, service lost with no snapshot, snapshot older than a rotation with a later database backup |
| N1, a later major | TestRestoreOnLaterMajor | Dump of B2 restored into PostgreSQL 19.0; the digests of the `jsonb` columns of the audit tables equal; the binary starts, both chains verify, and the calls and the renewals through the connections work |
| CB, connections changed after the backup | TestConnectionsAfterRestore | Step 5.g, finding G-12 |
| After a restore | TestAfterRestore | Steps 5.a to 5.e |
| Events after a restore | TestEventsAfterRestore | Step 5.f |
| Recovery and destinations | TestRecoveryAndDestinations | Destinations come back after the script; a second run and an unknown version change nothing |
| Dumps | TestDump | A dump by a role that row-level security binds fails; the plain text of each dump, the members of the base backup and the WAL archive hold no canary (those of connections included) and no byte of a key file; the same search finds a tenant's name |
| Canaries | TestDrillCanary | No secret in any output, log or the report |
| Figures and report | TestFiguresAndReport | The figure case and the report |

The report lists 24 cases (R1 in two forms, S4 in three, 5.e on its own); all passed.

## Findings

- **F-40: the recovery script and connections.** Observed on the script as it was, by `TestBrokerLostKeyRecovery`
  (`test/instance`) before the change: every connection still read `ready` and answered `503 unavailable`, and the one
  with client credentials went on answering it **after its client secret was written again**, because its stored access
  token could not be opened and was not due. With the change the script removes what the lost key sealed and disables
  the applications whose secret is lost. Observed in K3, K4, S3 and S4, for every tenant: writing the credential again,
  and nothing else, brings back `static` and `machine` (which gets a new token); setting the application again with its
  secret turns `person` from `no_credential` to `consent_required`, and a new consent brings it back. That a tenant and an
  organization under a version that is kept are not touched, that started consents and queued revocations go too, and
  that a second run or an unknown version changes nothing, is proved by `TestLostKeyRecovery`
  (`internal/kernel/vault/sealer_db_test.go`).
- **G-12: connections after a restore (step 5.g).** Observed in CB. A credential replaced after the backup is the old one
  again. With a provider that replaces refresh tokens, a renewal made after the backup spends the one the backup
  holds: after the restore the stored access token still works, and once it is due the call answers
  `409 consent_required`, the status says so, and a new consent is enough. The connection of another tenant, not
  renewed after the backup, goes on by itself with the same provider. No change of the product: the guide states it.
- **A later major.** The later major is now 19.0 (18.7 in the first record of December); nothing was found that needs a
  change.

## What must be entered again

| Lost | Comes back | Cannot be recovered | The owner (tenant) must | The operator must |
|---|---|---|---|---|
| Nothing but time: backup and its key | everything as of the backup | usage, audit rows, events, records of brokered calls and administration after the backup | redo administration done after the backup, a credential replaced after it included; consent again where the provider replaced the refresh token after it (5.g) | request again the deletions completed after the backup; revoke again what was revoked after it; reset pull cursors (5.f) |
| The key of an old backup's version (case 3) | everything else | the provider credentials, the signing secrets, and the credentials, tokens and consents of connections sealed under that version; the client secrets of the organizations' applications | enter each provider credential again; rotate each destination's signing secret and enable it; write each connection's credential again, consent again. The organization sets each application again with its secret | run the recovery script for the version; activate a new key |
| The key entirely (case 4) | tenants, identities, keys, roles, limits, prices, usage, audit, credential metadata, the configuration of destinations, connections and applications, the records of calls | every provider credential, signing secret, credential and token of a connection and client secret of an application | the same, every tenant and organization | the same, for every version |
| One tenant's data key row | everything else | that tenant's credentials and signing secrets, those of its connections included | the same, that tenant | nothing |
| The key service's unseal shares, with a snapshot | as case 4 | as case 4 | as case 4 | as case 4 |
| The database with no backup | nothing | everything | everything | install again |
| The audit heads kept outside | the chains still verify internally | the proof that the restored chain is the one that existed | nothing | anchor the heads again from now |

The rows of one tenant's data key row, of the unseal shares, of a database with no backup and of the heads are reasoned,
as in the earlier records, and not cases of the suite.

## Figures

These figures are indicative: one laptop (4 cores, 8 threads, 7 GB), Docker 29.5, one node, small data, no pooler, a local
disk, with other programs running.

- The whole suite, all cases, four at a time: **6 min 28 s** (388 s, 24 cases passed).
- Steps of a restore of the small world: the roles 0.2 to 0.5 s, the database and the data 1.1 to 2.8 s from a dump and
  0.5 to 0.7 s from a base backup, `serve` ready 0.4 to 0.9 s. A dump of the small world takes 0.4 to 0.9 s.
- The recovery script takes 0.1 to 0.2 s for a version of the four tenants.
- The figure case: 100,108 ledger records and 10,125 audit rows; the two dumps with their preparation are timed together
  with it at 2.6 to 5.7 s, the restore of the data takes 11.9 s, and the backups are 30 MB together.
- Case R1: step 4.4a 0.1 s.

## Not drilled

What the first record of December lists still holds: a counter store behind Sentinel or one that persists, the
counters of a restore with more than one instance, HashiCorp Vault, a backup store's own encryption, a pooler in front of
the target, a ledger at scale, a restore by someone who did not write the guide, a physical restore across a later
major, a cluster of key service nodes, and anything on the host that is not Docker. For connections: a real OAuth
provider (the authorization server is the one of the test suite), the schemes `header` and `basic`, a restore of a
started consent or of a queued revocation, and the move of an organization after a lost key. No tenant or organization of
the drill has a sign-in provider or an organization webhook: that the script handles them is proved by
`TestLostKeyRecovery` only. A silo cell is not drilled.

## Who ran it

The suite, run once by a Claude agent working for the maintainers, who also wrote the changes it exercises, on 2026-12-23 on
the machine above. The manual walk of the [November record](restore-drill-2026-11.md#who-ran-it) is not repeated: no
person has walked step 5.g or the recovery of connections by hand.
