# Restore drill, January 2027, on schema 57

The record of the drill of the procedure in the [backup and restore guide](backup-and-restore.md): what was run, what it proved and how long it
took. Decisions: [ADR 0076](../adr/0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md) and
[ADR 0107](../adr/0107-the-canary-of-personal-values-and-the-vault-in-the-export.md).

This record **replaces the [fourth record of December 2026](restore-drill-2026-12d.md) as the one in force**, for release v1.0.0. After that drill the
way personal data is recognized changed, with two migrations (`0056` and `0057`). The cases are the same and were run again, all of them. What they
prove, what must be entered again after each loss and what was not drilled are in that record: they still hold and are not repeated here.

## What was drilled

- **Tree:** `860aa3c5`, with nothing uncommitted, a commit of the branch of sprint 17.4, which reached `main` as one commit. After it the branch changed
  documents, and one rule of the recognizer, which takes no part in the drill. Run on 2027-01-01. The schema is 57. **Command:** `PANDOKOS_DRILL_REPORT=<absolute path> make test-drill` with the default sizes.
- **Versions:** the binary of the tree (`dev`, built with Go 1.27.5); PostgreSQL 16.16 for the source and the targets, 19.0 for the later major;
  OpenBao 2.7.4 for the key service. Every image is pinned by digest.
- **How:** as in the fourth record. Each case makes an installation, its backups, a rotation and a deletion, loses the source, and restores into an empty
  server by the steps of the guide.

## What is different from the fourth record

| What | Before | Now |
|---|---|---|
| The policy of the tenant with a vault | It named no kinds | It asks for `person`: a policy names the kinds it looks for |
| The values the vault holds | Found by the detectors inside Pandokos, or declared | Found by the recognizer, or declared. The address, the tax code, the bank account, the card and the VAT number are declared for a person |
| The recognizer | A stand-in that the drill starts | The same. **No real recognizer takes part in a restore**: it keeps no data, so there is nothing of it to back up |

## The result

The report lists 31 cases; all passed. Those of pseudonymization, and the restore beside a counter store:

| Case | Test | Proof |
|---|---|---|
| V1, a vault, its erasures and its keys | TestRestoreWithAVault | A backup brings back what it held: a person erased after the backup is there again and is to be erased again. Once the key version of a deleted tenant is destroyed, its values cannot be read from the backup |
| V2, no personal value in a backup | TestBackupsHoldNoPersonalValue | No value of the vault is found in the backups |
| R1, a restore with a counter store that kept its data (logical and physical) | TestRestoreWithCounterStore | Without step 4.4a the counter exceeds the restored ledger; with it, the two are equal |

The other cases are those of the [table of the fourth record](restore-drill-2026-12d.md#the-cases), by the same tests.

## Findings

None: no defect of the product, of the recovery script or of the guides.

**A backup of 0.x with pseudonymization data.** This drill restores backups made by the same version. A dump of v0.7 that holds policies or stored values
does not go to schema 57: the upgrade stops. The [upgrade guide](upgrade.md) says what to do before, and `upgrade.TestUpgradeOfAVault` proves the stop.

## Figures

Indicative: one virtual machine (4 cores, 15 GB), small data, a local disk, with other programs running.

- The whole suite, four cases at a time: **9 min 58 s** (598 s).
- The figure case: 100,108 ledger records and 10,199 audit rows; the restore of the data takes 8.7 s, and the backups are 30 MB together.
- Case O4, the recovery of one organization: 56.1 s, the wait for the worker included.

## Who ran it

The suite, run once by an automated agent working for the maintainers, on 2027-01-01 on the machine above. No person has walked the steps by hand for
this record, and the walk by hand of the upgrade that the fourth record tells was not repeated.
