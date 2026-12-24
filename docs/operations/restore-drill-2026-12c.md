# Restore drill, December 2026, with a vault of personal values

The record of the drill of the procedure in the [backup and restore guide](backup-and-restore.md): what was
run, what it proved, what it found, what cannot be recovered and what must be entered again, and how long it
took. Decisions: [ADR 0076](../adr/0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md),
[ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md),
[ADR 0107](../adr/0107-the-canary-of-personal-values-and-the-vault-in-the-export.md).

This record **replaces the [second record of December 2026](restore-drill-2026-12b.md) as the one in force**, for release
v0.7.0. The installations of that drill held no data of the module `pseudonymization`, which did not exist. The suite has
two more cases, V1 and V2. The earlier records stay as they were written; their cases are run again below, and their
findings still hold and are not repeated.

## What was drilled

- **Tree:** the branch `docs/release-v0.7.0` at `af0fb75`, with nothing uncommitted, run on 2026-12-24. It holds the changes that
  close the findings of the [threat model review](../architecture/threat-model-review-2026-12d.md), the one of
  `deploy/postgres/recover-lost-kek.sql` (F-50) included. The schema is 44. **Command:**
  `PANDOKOS_DRILL_REPORT=<absolute path> make test-drill` with the default sizes
  (`go test -tags drill -count=1 -timeout 30m -parallel 4 ./test/drill/...`), with `GOMAXPROCS=2`.
- **Versions:** the binary of the tree (`dev`, built with Go 1.27.5, the release toolchain); PostgreSQL 16.16 for
  the source and the targets, 19.0 for the later major; OpenBao 2.7.4 with integrated storage for the key service;
  Valkey 9.2.2 for the counter store of case R1. Every image is pinned by digest.
- **How:** as in the earlier records: each case has a Compose project of its own, an installation made as the guides
  say with four tenants, backups, a rotation, a deletion, the loss of the source, and a restore into an empty server by
  the steps of the guide.
- **What each tenant now holds besides:** a vault with several scopes, one of them retired and one erased; policies with
  terms, a default one among them; an account bound to a policy and an exempt one; a declared person; and a
  destination for the text export, with a header. All the values are invented. The recognizer is the fake one of the test suite.
- **After every restore:** the assertions of the earlier records, and for each tenant: the tokens issued before the backup
  restore to their values, the default policy applies to a new call, the bound account still has its policy, and a new
  name takes the next number, so no number is issued twice.
- **Secrets:** as before: found in no output, no server log, no backup in plain text and not in the report.

## The cases

| Case | Test | Proof |
|---|---|---|
| L1, logical restore | TestRestoreLogical | Steps 4.1 to 4.7 on an empty server; the schema-only dumps equal; `migrate status` exits 0; every assertion above |
| P1, base backup with WAL to the end of the archive | TestRestorePhysical | The archive holds the deletion; roles and the passwords of the login users came with the backup; every assertion above for the two tenants left whole |
| P2, base backup to the restore point of B1 | TestRestorePhysical | The same for the four tenants, with the older key kept; a server of another major refuses the base backup with PostgreSQL's own message |
| R1, a restore with a counter store that kept its data (logical and physical) | TestRestoreWithCounterStore | Without step 4.4a the counter exceeds the restored ledger; with it, the counter at the first request equals the ledger plus that request |
| K1, the backup and its key | TestKeyCasesFile | Everything works, connections included; nothing entered again |
| K2, a backup older than a rotation, the old key kept | TestKeyCasesFile | Both readings of the guide; every credential opens, those of connections included |
| K3, the same backup without the old key | TestKeyCasesFile | `serve` refuses naming the version; the script counts, for the four tenants, 8 connection credentials and 8 connection tokens removed and 4 applications disabled; every connection answers `409 no_credential` and shows that status; then the recovery of F-40 ([second record](restore-drill-2026-12b.md#findings)) |
| K4, the key lost entirely | TestKeyCasesFile | The script for each version, the same counts and the same recovery |
| S1, the service restored from its snapshot | TestKeyCasesService | Everything works, connections included |
| S2, the old version still in range | TestKeyCasesService | Everything works, connections included; the worker re-wraps |
| S3, the old version trimmed | TestKeyCasesService | As K3, with a `transit-…` identifier |
| S4, the key lost in three forms | TestKeyCasesService | As K4: key deleted, service lost with no snapshot, snapshot older than a rotation with a later database backup |
| K3, K4, S3 and S4, what is new | TestKeyCasesFile, TestKeyCasesService | The content of a policy sealed under the lost key is gone, so a call under it answers 503 and nothing reaches the provider; after the policy is written again the call goes through |
| N1, a later major | TestRestoreOnLaterMajor | Dump of B2 restored into PostgreSQL 19.0; the digests of the `jsonb` columns of the audit tables equal; the binary starts, both chains verify, and the calls and the renewals through the connections work |
| CB, connections changed after the backup | TestConnectionsAfterRestore | Step 5.g, finding G-12 of the second record |
| V1, a vault, its erasures and its keys | TestRestoreWithAVault | A person erased after the backup is restored with it, and the restored audit log does not say that there was an erasure. A tenant deleted after the backup opens from it while the key version of that time exists; once the version is destroyed `serve` refuses the backup, and after the recovery script the same request restores nothing. From a backup that holds keys of both versions, the script removes the entries under the lost one and a tenant whose version survives still restores |
| After a restore | TestAfterRestore | Steps 5.a to 5.e |
| Events after a restore | TestEventsAfterRestore | Step 5.f |
| Recovery and destinations | TestRecoveryAndDestinations | Destinations come back after the script; a second run and an unknown version change nothing |
| Dumps | TestDump | A dump by a role that row-level security binds fails; the plain text of each dump, the members of the base backup and the WAL archive hold no canary (those of connections included) and no byte of a key file; the same search finds a tenant's name |
| V2, no personal value in a backup | TestBackupsHoldNoPersonalValue | The dump, every column restored from the dump and from the base backup with its WAL, the server's log with every statement and its parameters, and `pg_stat_statements` hold no value of a vault in clear. The name of a scope and the identifier of a person, which the product keeps in clear, are each in one column and in no other. The same search finds a value written in clear on purpose |
| Canaries | TestDrillCanary | No secret in any output, log or the report |
| Figures and report | TestFiguresAndReport | The figure case and the report |

The report lists 26 cases (R1 in two forms, S4 in three, 5.e on its own); all passed.

## Findings

None. What V1 shows of erasures is not a defect: a backup brings back what it held, and the guide says to erase again
([step 5](backup-and-restore.md)).

## What must be entered again

| Lost | Comes back | Cannot be recovered | The owner (tenant) must | The operator must |
|---|---|---|---|---|
| Nothing but time: backup and its key | everything as of the backup | usage, audit rows, events, records of brokered calls and administration after the backup | redo administration done after the backup, a credential replaced after it included; consent again where the provider replaced the refresh token after it (5.g) | request again the deletions completed after the backup, and the erasures of pseudonymization, from the list its application keeps; revoke again what was revoked after it; reset pull cursors (5.f) |
| The key of an old backup's version (case 3) | everything else | the provider credentials, the signing secrets, and the credentials, tokens and consents of connections sealed under that version; the client secrets of the organizations' applications; **the values of the pseudonymization vault, for good: their tokens never open again** | enter each provider credential again; rotate each destination's signing secret and enable it; write each connection's credential again, consent again; write its policies of pseudonymization again, before which its calls are refused, and the headers of its text export. The organization sets each application again with its secret | run the recovery script for the version; activate a new key |
| The key entirely (case 4) | tenants, identities, keys, roles, limits, prices, usage, audit, credential metadata, the configuration of destinations, connections and applications, the records of calls | every provider credential, signing secret, credential and token of a connection and client secret of an application, every value of the vault | the same, every tenant and organization | the same, for every version |
| One tenant's data key row | everything else | that tenant's credentials and signing secrets, those of its connections included, and its vault | the same, that tenant | nothing |
| The key service's unseal shares, with a snapshot | as case 4 | as case 4 | as case 4 | as case 4 |
| The database with no backup | nothing | everything | everything | install again |
| The audit heads kept outside | the chains still verify internally | the proof that the restored chain is the one that existed | nothing | anchor the heads again from now |

The rows of one tenant's data key row, of the unseal shares, of a database with no backup and of the heads are reasoned,
as in the earlier records, and not cases of the suite.

## Figures

These figures are indicative: one virtual machine (4 cores, 15 GB), Docker 29.10, one node, small data, no pooler, a
local disk, with other programs running.

- The whole suite, all cases, four at a time: **8 min 50 s** (530 s, 26 cases passed).
- Steps of a restore of the small world: the roles 0.3 to 0.9 s, the database and the data 0.8 to 3.1 s, `serve` ready 0.2
  to 1.2 s.
- The figure case: 100,108 ledger records and 10,201 audit rows; the restore of the data takes 9.7 s, and the backups are
  31 MB together.
- Case R1: step 4.4a 0.2 s.

## Not drilled

What the [second record](restore-drill-2026-12b.md#not-drilled) lists still holds. For pseudonymization: a vault at scale,
the text export and the export destination of an organization after a restore or a lost key (each tenant has a stored
destination, and no case asserts it or sends to it; the recovery script for them is proved by
`TestRecoveryOfTheExportFromALostKey` of `test/pseudonymization` only), a real recognizer, and a move of an organization after a restore.

## Who ran it

The suite, run once by an automated agent working for the maintainers, on 2026-12-24 on the machine above. No person has
walked the steps by hand for this record.
