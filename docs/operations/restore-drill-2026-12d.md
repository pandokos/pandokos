# Restore drill, December 2026, with a transit key for each organization

The record of the drill of the procedure in the [backup and restore guide](backup-and-restore.md): what was
run, what it proved, what it found, what cannot be recovered and what must be entered again, and how long it
took. Decisions: [ADR 0076](../adr/0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md),
[ADR 0073](../adr/0073-the-transit-key-provider.md),
[ADR 0107](../adr/0107-the-canary-of-personal-values-and-the-vault-in-the-export.md).

This record **replaces the [third record of December 2026](restore-drill-2026-12c.md) as the one in force**, for release
v1.0.0. No installation of that drill had a key of the key service for each organization, and the two destinations of the text
export were not asserted. The suite has the cases O1 to O4 and R more, and the guide a script to run before the first start
([step 5.f](backup-and-restore.md#step-5-f)). The earlier records stay as they were written; their cases are run again below, and
their findings still hold and are not repeated.

## What was drilled

- **Tree:** `f33b1db`, with nothing uncommitted, run on 2026-12-27. The schema is 55. **Command:**
  `PANDOKOS_DRILL_REPORT=<absolute path> make test-drill` with the default sizes
  (`go test -tags drill -count=1 -timeout 30m -parallel 4 ./test/drill/...`).
- **Versions:** the binary of the tree (`dev`, built with Go 1.27.5, the release toolchain); PostgreSQL 16.16 for
  the source and the targets, 19.0 for the later major; OpenBao 2.7.4 with integrated storage for the key service;
  Valkey 9.2.2 for the counter store of case R1 and of the cases O. Every image is pinned by digest.
- **How:** as in the earlier records: each case has a Compose project of its own, an installation made as the guides
  say, backups, a rotation, a deletion, the loss of the source, and a restore into an empty server by the steps of the guide.
- **The installation of the cases O:** the two policies of `deploy/transit` as the
  [key guide](external-key.md) says, the administration with the worker as one process and the gateway as another, whose token
  only decrypts. It has two organizations, each with a tenant, and a third one made after a snapshot of the key service and
  before the dump. Before each snapshot, `pandokos.vault.organization_keys_pending` is 0. The four cases use one dump.
- **What each tenant holds:** as in the third record. In the case of the recovery and destinations one tenant exports the text of its protected calls to a
  destination of its own, and another to the destination of its organization, each with a secret header.
- **After every restore:** the assertions of the earlier records.
- **Secrets:** as before: found in no output, no server log, no backup in plain text and not in the report.

## The cases

| Case | Test | Proof |
|---|---|---|
| L1, logical restore | TestRestoreLogical | Steps 4.1 to 4.7 on an empty server; the schema-only dumps equal; `migrate status` exits 0; every assertion above |
| P1, base backup with WAL to the end of the archive | TestRestorePhysical | The archive holds the deletion; roles and the passwords of the login users came with the backup; every assertion above for the two tenants left whole |
| P2, base backup to the restore point of B1 | TestRestorePhysical | The same for the four tenants, with the older key kept; a server of another major refuses the base backup with PostgreSQL's own message |
| R, a restore that cannot be completed | TestRestoreThatCannotGoOn | `pg_restore` of an archive that was cut ends with its own error; with only the last bytes missing, `migrate status` exits 0 on a database without its policies, and `serve` does not start. While the key service does not answer, `serve` waits, opens no listener and changes no data; it starts when the service is back |
| R1, a restore with a counter store that kept its data (logical and physical) | TestRestoreWithCounterStore | Without step 4.4a the counter exceeds the restored ledger; with it, the counter at the first request equals the ledger plus that request |
| K1, the backup and its key | TestKeyCasesFile | Everything works, connections included; nothing entered again. |
| K2, a backup older than a rotation, the old key kept | TestKeyCasesFile | Both readings of the guide; every credential opens, those of connections included |
| K3, the same backup without the old key | TestKeyCasesFile | `serve` refuses naming the version; the script, then the recovery of the [second record](restore-drill-2026-12b.md#findings). |
| K4, the key lost entirely | TestKeyCasesFile | The script for each version and the same recovery |
| S1, the service restored from its snapshot | TestKeyCasesService | Everything works, connections included |
| S2, the old version still in range | TestKeyCasesService | Everything works, connections included; the worker re-wraps |
| S3, the old version trimmed | TestKeyCasesService | As K3, with a `transit-…` identifier |
| S4, the key lost in three forms | TestKeyCasesService | As K4: key deleted, service lost with no snapshot, snapshot older than a rotation with a later database backup |
| O1, a key for each organization, nothing lost | TestRestoreWithOrganizationKeys | Database and key service restored from their backups: calls and brokered calls go out with each tenant's own credential, and nothing is entered again |
| O2, the installation's key lost, the organizations' kept | TestRestoreWithOrganizationKeys | `serve` says that the key does not exist. The script keeps the three organization keys and removes nothing; with a new key of the installation the three tenants are served as before |
| O3, the key service lost with no snapshot | TestRestoreWithOrganizationKeys | The script with `organization_keys_lost=yes` destroys the three organization keys and revokes what they sealed; the audit chains verify; no old credential opens; what is entered again works |
| O4, a snapshot older than the key of one organization | TestRestoreWithOrganizationKeys | `serve` starts. The calls of that organization's tenant get `503 unavailable` and nothing is sent; the other two are served. The steps of the key guide destroy that key alone; its organization enters its secrets again, and the others enter nothing |
| N1, a later major | TestRestoreOnLaterMajor | Dump of B2 restored into PostgreSQL 19.0; the digests of the `jsonb` columns of the audit tables equal; the binary starts, both chains verify, and the calls and the renewals through the connections work |
| CB, connections changed after the backup | TestConnectionsAfterRestore | Step 5.g |
| V1, a vault, its erasures and its keys | TestRestoreWithAVault | As in the [third record](restore-drill-2026-12c.md#the-cases) |
| After a restore | TestAfterRestore | Steps 5.a to 5.e |
| Events after a restore | TestEventsAfterRestore | Step 5.f, with the script |
| Recovery and destinations | TestRecoveryAndDestinations | Destinations come back after the script; a second run and an unknown version change nothing. **The text export:** restored with the key, both destinations are active and deliver with their headers, which the dump does not hold in clear. After the script the tenant's is off, without its headers and with its address, and the organization's is gone; nothing is exported until they are written again, and then both deliver |
| Dumps | TestDump | A dump by a role that row-level security binds fails; the plain text of each dump, the members of the base backup and the WAL archive hold no canary and no byte of a key file; the same search finds a tenant's name |
| V2, no personal value in a backup | TestBackupsHoldNoPersonalValue | As in the [third record](restore-drill-2026-12c.md#the-cases) |
| Canaries | TestDrillCanary | No secret in any output, log or the report |
| Figures and report | TestFiguresAndReport | The figure case and the report |

The report lists 31 cases (R1 in two forms, S4 in three, 5.e on its own); all passed.

## Findings

No defect of the product and none of the recovery script. Three texts of the guides were completed, because the cases O need what they did not say:

| Where | What the guide says now |
|---|---|
| [Key guide, lost organization keys](external-key.md#lost-organization-keys) | What to do when only some of the organizations' keys are lost and the installation's is there: which calls fail, that the start after the first run of the script refuses the version, and that the installation's key is rotated before the second run |
| [Key guide](external-key.md), the service lost with no snapshot | The new service needs the two policies of the organizations' keys too |
| [Backup guide, what to back up](backup-and-restore.md#1-what-to-back-up) | A snapshot of the key service is taken after new organizations too |

## What must be entered again

| Lost | Comes back | Cannot be recovered | The owner (tenant) must | The operator must |
|---|---|---|---|---|
| Nothing but time: backup and its key | everything as of the backup | usage, audit rows, events, records of brokered calls and administration after the backup | redo administration done after the backup, a credential replaced after it included; consent again where the provider replaced the refresh token after it (5.g) | run the script of 5.f before the first start; request again the deletions completed after the backup, and the erasures of pseudonymization, from the list its application keeps; revoke again what was revoked after it |
| The key of an old backup's version (case 3) | everything else | the provider credentials, the signing secrets, and the credentials, tokens and consents of connections sealed under that version; the client secrets of the organizations' applications; the values of the pseudonymization vault, for good | enter each provider credential again; rotate each destination's signing secret and enable it; write each connection's credential again, consent again; write its policies of pseudonymization again, before which its calls are refused, and its text export. The organization sets each application, and its destination of the text export, again | run the recovery script for the version; activate a new key |
| The key entirely (case 4) | tenants, identities, keys, roles, limits, prices, usage, audit, credential metadata, the configuration of destinations, connections and applications, the records of calls | every provider credential, signing secret, credential and token of a connection and client secret of an application, every value of the vault | the same, every tenant and organization | the same, for every version |
| The installation's key, with a key for each organization kept | everything of the organizations whose key is wrapped by their own | what was not yet converted to that form | nothing, or as case 3 for what was not converted | run the recovery script for the version; make a new key |
| The key of one organization | everything else | what that organization and its tenants sealed | as case 3, that organization and its tenants | the steps of the [key guide](external-key.md#lost-organization-keys) |
| One tenant's data key row | everything else | that tenant's credentials and signing secrets, those of its connections included, and its vault | the same, that tenant | nothing |
| The key service's unseal shares, with a snapshot | as case 4 | as case 4 | as case 4 | as case 4, with the organizations' keys lost too |
| The database with no backup | nothing | everything | everything | install again |
| The audit heads kept outside | the chains still verify internally | the proof that the restored chain is the one that existed | nothing | anchor the heads again from now |

The rows of one tenant's data key row, of the unseal shares, of a database with no backup and of the heads are reasoned,
as in the earlier records, and not cases of the suite. So is a key that was not yet converted.

## Figures

These figures are indicative: one virtual machine (4 cores, 15 GB), one node, small data, no pooler, a
local disk, with other programs running.

- The whole suite, all cases, four at a time: **10 min 45 s** (645 s, 31 cases passed).
- Steps of a restore, over all cases but the figure case: the roles 0.3 to 0.7 s, the database and the data 0.7 to 3.1 s, `serve`
  ready 0.2 to 1.2 s.
- The figure case: 100,108 ledger records and 10,199 audit rows; the restore of the data takes 9.5 s, and the backups are
  31 MB together.
- Case R1: step 4.4a 0.2 s.
- Case O1: the key service restored from its snapshot in 17.6 s (step 4.4). Case O4: the recovery of one organization in 54.9 s, the wait for the
  worker included.

## Not drilled

What the [second record](restore-drill-2026-12b.md#not-drilled) lists still holds. Also not covered:

- the audit chain of an organization after a restore: the suite verifies those of the tenants and of the platform;
- the loss of the installation's key while an organization's key is not yet converted;
- a key for each organization with a base backup, with a rotation of an organization's key, with HashiCorp Vault, or with many organizations;
- a vault at scale, a real recognizer, and a move of an organization after a restore;
- a restore with the chart on a cluster.

## Who ran it

The suite, run once by an automated agent working for the maintainers, on 2026-12-27 on the machine above. No person has
walked the steps by hand for this record. In the walk by hand of the [upgrade guide](upgrade.md) of the same day, on the Compose reference, one
installation with one tenant went from the released image of v0.7.0 to the binary of this tree, and back by a dump, [step 4.2](backup-and-restore.md#step-4-2)
and the script of [step 5.f](backup-and-restore.md#step-5-f). The image of the new version was made on that machine, from the one of v0.7.0 with the
binary replaced.
