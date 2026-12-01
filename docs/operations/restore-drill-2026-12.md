# Restore drill, December 2026

The record of the drill of the procedure in the [backup and restore guide](backup-and-restore.md): what was
run, what it proved, what it found, what cannot be recovered and what must be entered again, and how long it
took. Decisions: [ADR 0076](../adr/0076-the-restore-drill-its-record-and-recovery-after-a-lost-key.md),
[ADR 0078](../adr/0078-the-shared-counter-store.md).

This record **replaces the [record of November 2026](restore-drill-2026-11.md) as the one in force**, because the
procedure changed: with a shared counter store the guide has one more step, [4.4a](backup-and-restore.md#step-4-4a),
and the suite one more case, R1. The earlier record stays as it was written; everything it proved is run again below.

## What was drilled

- **Tree:** the suite of the branch of sprint 8.1 at commit `5804cfd` (`test/drill`), run on 2026-12-01.
  **Command:** `PANDOKOS_DRILL_REPORT=<absolute path> make test-drill` with the default sizes
  (`go test -tags drill -count=1 -timeout 30m -parallel 4 ./test/drill/...`).
- **Versions:** the binary of the tree (`dev`); PostgreSQL 16.16 (`postgres:16-alpine`, pinned by digest) for the
  source and the targets, 18.7 (`postgres:18-alpine`, pinned by digest) for the later major; OpenBao 2.7.3 with
  integrated storage, pinned by digest, for the key service; Valkey 9.2.1 (`valkey/valkey:9-alpine`, pinned by
  digest) for the counter store of case R1.
- **How:** each case starts a Compose project of its own, installs Pandokos on a PostgreSQL server as the
  guides say (roles, login users, `migrate`, `init`, `serve`, then the command line), makes four tenants with
  provider credentials that are canary values, inference keys, daily quotas and signed destinations, takes
  backups, rotates the key, deletes a tenant, destroys the source, and restores into an empty server by the
  steps of the guide, whose identifiers the suite uses. Everything is removed at the end of the case. A case
  with the profile `counters` also starts a Valkey, which every instance of that case keeps its counters in.
- **After every restore:** `vault ready` names the expected version; both chains verify against the heads kept
  at the backup (step 4.6); a call with each tenant's key reaches the provider **with that tenant's own
  credential**; `kek-version list` shows the versions of the backup; the quota refuses at the count the
  restored ledger gives; a destination receives a new event signed with the secret issued before the backup;
  nothing was rotated before these passed.
- **Secrets:** credentials, signing secrets, key files, database passwords, unseal shares and tokens are
  generated at run time, registered as canaries, and found in no output, no server log and not in the report.
  No backup, base backup, WAL file or snapshot is uploaded from CI.

## The cases

| Case | Test | Proof |
|---|---|---|
| L1, logical restore | TestRestoreLogical | Steps 4.1 to 4.7 on an empty server; the schema-only dumps equal (findings G-9, G-10); `migrate status` exits 0 |
| P1, base backup with WAL to the end of the archive | TestRestorePhysical | The archive holds the deletion; roles and the passwords of the login users came with the backup; every assertion above |
| R1, a restore with a counter store that kept its data (logical and physical) | TestRestoreWithCounterStore | The source admits requests after the backup, so that the store counts what the restored ledger lost. Without step 4.4a the counter exceeds the restored ledger until the hourly rebase (observed and recorded, finding G-11); with the step, the deletion of `<prefix>:1:gen` between 4.4 and 4.5, run by the suite before the instance starts (`RestoreSpec.CounterStep`), the counter at the first request equals the restored ledger plus that request, and the quota refuses at the count the ledger gives |
| P2, base backup to the restore point of B1 | TestRestorePhysical | The same, with the older key kept; a server of another major refuses the base backup with PostgreSQL's own message |
| K1, the backup and its key | TestKeyCasesFile | Everything works, nothing entered again |
| K2, a backup older than a rotation, the old key kept | TestKeyCasesFile | Both readings of the guide executed (finding G-5); every credential opens |
| K3, the same backup without the old key | TestKeyCasesFile | `serve` refuses naming the version; the recovery script, a new key; the tenants enter their credentials again and are served |
| K4, the key lost entirely | TestKeyCasesFile | The script for each version; every tenant enters its credentials again; nothing else is lost |
| S1, the service restored from its snapshot | TestKeyCasesService | Snapshot restored into an empty server, unsealed with the original share, the original tokens work |
| S2, the old version still in range | TestKeyCasesService | Everything works; the worker re-wraps |
| S3, the old version trimmed | TestKeyCasesService | The policy of Pandokos cannot trim (403); the recovery with a `transit-…` identifier |
| S4, the key lost in three forms | TestKeyCasesService | Key deleted, service lost with no snapshot, snapshot older than a rotation with a database backup taken after the re-wrap: recovery for each version |
| N1, a later major | TestRestoreOnLaterMajor | Dump of B2 restored into PostgreSQL 18.7; the digests of the text of every `jsonb` column of both audit tables equal; the binary starts and both chains verify (decision O-1: nothing to open as an issue) |
| After a restore | TestAfterRestore | Steps 5.a to 5.e: a deleted tenant is back and its credential opens; the deletion requested again completes; the platform's events name the same tenants; the head kept after the backup does not verify, the head kept at the backup does; a revoked key answers 200 again; a deletion that was running completes without a new request |
| Events after a restore | TestEventsAfterRestore | Step 5.f (finding G-7) |
| Recovery and destinations | TestRecoveryAndDestinations | Finding F-1 |
| Dumps | TestDump | A dump by a role that row-level security binds fails; the plain text of each dump (`pg_restore -f -`: the custom format compresses its data), the members of the base backup and the files of the WAL archive hold no canary, no signing secret and no byte of a key file, and the same search finds a tenant's name (a value that is no secret) in each kind of artefact, so it is known to read the data |
| Canaries | TestDrillCanary | No secret in any output, log or the report |
| Figures and report | TestFiguresAndReport | The figure case and the report |

Twenty-three cases ran (the report lists each; R1 in two forms, and a few more of the suite's own); all passed.

## Findings

Each finding says what was observed; the guide carries the corrected procedure and the suite executes it.

- **G-1: the check of the heads.** The guide said `audit verify --expect-head <hash kept outside>` on the whole
  log, on the premise that `serve` writes rows at its first start. Observed: with `kek_activation: unchanged`
  `serve` writes no audit row, and the whole-log form passes against the head kept at the backup; when `serve`
  activates a key (a backup older than a rotation with the current key) it writes `kek.activate` and
  `kek.retire` to the platform's chain (head 8 became 10) and the whole-log form fails on an intact restore.
  Decision: step 4.6 is the audit guide's procedure for an older head, `audit export --to-seq N` then
  `audit verify --file … --expect-head H`, for every chain, with the `seq` kept beside each hash. The drill
  asserts the whole-log form fails exactly when rows follow the kept head. Tests: TestRestoreLogical and every
  restore.
- **G-2: commands.** The guide named the tools and gave no command. It now carries the command the suite runs under
  each step.
- **G-3: roles.** Confirmed: a physical backup carries the roles and the passwords of the login users; step 4.1
  is for a dump.
- **G-4, F-1: the recovery script and destinations.** Observed on the script as it was: after it a destination
  stays enabled, the relay logs once `event relay failing` with `cause secret` and delivers nothing, the
  destination reads "delivering" with no failure and no error, the cursor stops while the log grows, and entering
  a credential again (a new data key with other bytes) does not repair it. Nothing is ever signed with a wrong
  key. Decision (D-8): the script disables a destination whose current secret was sealed under the lost version,
  keeps its cursor, drops an affected previous secret, and prints three counts; the owner rotates the secret
  (this works for a tenant that has no data key yet: it creates one), gives the receiver the new secret and
  enables the destination, and the events the log still holds arrive signed with it. Tests: TestLostKeyRecovery,
  TestRecoveryAndDestinations. That a tenant or a destination under a version that is kept is not touched, and that a
  second run or an unknown version changes nothing, is proved by `TestLostKeyRecovery` (`internal/vault/sealer_db_test.go`):
  a backup older than a rotation holds no data key under a version the case keeps, so the drill's world has none.
- **G-5: a backup older than a rotation.** The two sentences of the guide could be read as opposites. Observed:
  `serve` activates the version of the key that wraps. With the current key as `key_file` and the old one in
  `unwrap_key_files` it starts with `kek_activation: activated`, names the current version, and the worker
  re-wraps; with the old key as `key_file` it starts `unchanged`; the refusal naming both versions is for a
  backup **newer** than the key held as `key_file`. The guide says that.
- **G-6: a key service and a rotation.** The rule and its two orders are in section 3 of the guide and in the
  external key guide. Observed: a snapshot older than the rotation with a database backup taken after the
  re-wrap is unrecoverable (`serve` refuses: the configured version was replaced); a trimmed version is the
  lost-key case. A restored snapshot needs the original unseal share and answers to the original root token and
  Pandokos's token, not to the new server's own; trimming needs `min_encryption_version` as well as
  `min_decryption_version`; deleting the key needs `deletion_allowed` first.
- **G-7: events after a restore (O-3).** Observed with the backup taken while a destination was behind: the log
  of a tenant was at 8 when the installation was lost and at 5 after the restore, and the next event took
  sequence 6, so sequences are issued again with new identifiers; five deliveries of an identifier the receiver
  had already seen were made (at-least-once, from the backup's cursor); `event export --after 18` past the
  restored head answers `200` with no events. Decision: stated in the guide (step 5.f), with the instruction to
  reset a puller's cursor; a script that moves the sequences past a value kept outside is not built and is an
  issue for the scale work of epic 10 (decision O-3).
- **G-8: the database of a dump.** `createdb` leaves `CONNECT` granted to everyone and a dump does not carry the
  grants on the database; step 4.2 creates the database with the database guide's statements.
- **G-9: `\restrict`.** The `pg_dump` of PostgreSQL 16.15 writes a random token in the `\restrict` and
  `\unrestrict` lines of a plain dump, so two dumps of the same schema differ; the comparison drops those lines.
- **G-10: parentheses of a CHECK.** A constraint written with `BETWEEN` inside an `AND` is stored nested, dumped
  with its parentheses and read back flat: the constraint is the same and the text differs by parentheses only.
  The comparison removes them in those lines; the schema, the owners, the grants (the database's too), the
  policies and the triggers are otherwise equal.
- **G-11: the counter store after a restore (R1).** The counters of a Valkey that kept its data describe a ledger
  that the restore replaced. Observed, in both forms: the source counted 11 requests, the restored ledger holds 4,
  and at the first request of the restored installation the counter holds 12, more than the ledger and that request
  by 7, until the hourly rebase corrects it. Too high is the safe direction (a quota refuses early), but it is wrong
  for an hour. Decision (ADR 0078): the counter store is not backed up, and step 4.4a deletes the generation key
  before `serve`, which makes every instance reload from the restored ledger at its first request. Observed with the
  step, run between 4.4 and 4.5 so that the instance never starts on the old generation: the counter equals the restored ledger plus the request made since the restore, in both forms. The step is a
  single `valkey-cli ... DEL <prefix>:1:gen` with the password in `VALKEYCLI_AUTH`, and takes about 0.1 s. Tests:
  TestRestoreWithCounterStore.
- **A later major.** PostgreSQL 18.7 refuses a base backup of major 16 (`database files are incompatible with
  server`: the data directory was initialized by version 16, which is not compatible with 18.7). A dump restores
  into it, the text of the `jsonb` columns of the audit tables is equal, the binary starts, and both chains
  verify. Nothing was found that needs a change in this release.

## What must be entered again

| Lost | Comes back | Cannot be recovered | The owner (tenant) must | The operator must |
|---|---|---|---|---|
| Nothing but time: backup and its key | everything as of the backup | usage, audit rows, events and administration after the backup | redo administration done after the backup | request again the deletions completed after the backup; revoke again what was revoked after it (a key revoked later answers 200 again); reset pull cursors (5.f) |
| The key of an old backup's version (case 3) | everything else | the provider credentials and signing secrets sealed under that version | enter each provider credential again; rotate each destination's signing secret and enable it | run the recovery script for the version; activate a new key |
| The key entirely (case 4) | tenants, identities, keys, roles, limits, prices, usage, audit, credential metadata, destinations' configuration | every provider credential, every signing secret | the same, every tenant | the same, for every version |
| One tenant's data key row | everything else | that tenant's credentials and signing secrets | the same, that tenant | nothing |
| The key service's unseal shares, with a snapshot | as case 4 | as case 4 | as case 4 | as case 4 |
| The database with no backup | nothing | everything | everything | install again |
| The audit heads kept outside | the chains still verify internally | the proof that the restored chain is the one that existed | nothing | anchor the heads again from now |

Inference keys, platform keys, passwords and sessions are stored as hashes and need no key: they come back with
the database and are never entered again. Secrets that are files of the configuration (database passwords, the
OIDC client secret, the key service's token) are the operator's and are in no backup of Pandokos.

## Figures

These figures are indicative: one machine (4 cores, 15 GB), Docker 29.9, one node, small data, no pooler, a local disk. The scale of a
real installation is for the work of epic 10.

- The whole suite, all cases, four at a time: **7 min 34 s** of wall time (454 s, 23 cases passed), on a machine that was
  also running other test suites at the time; the run before the correction of step 4.4a took 4 min 37 s on an
  idle one.
- A case: installing the world about 5 s, a rotation about 1 s, a deletion about 15 s (the settling wait of the
  worker is ended by the test, the grace period is not touched), a dump of the small world about 0.5 s, its
  restore about 1 s, `serve` ready about 0.5 s.
- The figure case: four tenants, 100,108 ledger records (100,000 written by SQL in this case only) and 10,042 audit
  rows (made through the product, so the chains are real). The backup steps took 2.0 to 4.9 s, the restore 7.2 s,
  the verification of the first chain of that size 0.6 s, the dump is about 29 MB.
- Case R1: the step 4.4a about 0.2 s; a whole case (two restores, one without the step and one with it) about 30 s.
- The key service cases take 60 to 95 s each, dominated by the deletion and the second server.

## Not drilled

A counter store behind Sentinel or one that persists (the case uses the reference's shape: one primary, no persistence
asked for; the step is the same `DEL` on the primary), the counters of a restore that has more than one instance
(the instances reload independently, at their first request, which the suite of the replicas covers for a store that
lost its data), HashiCorp Vault (its transit API is covered by the conformance suite; its snapshot is its own procedure), a backup
store's own encryption, a pooler in front of the target, a ledger at scale (epic 10), a restore by someone who
did not write the guide, a physical restore across a later major (refused by PostgreSQL), a cluster of key
service nodes (the drill proves the dependency on versions, unseal shares and order, not the service's
operations), and anything on the host that is not Docker.

## Who ran it

The suite, run by the implementer of sprint 8.1 on 2026-12-01 on the machine above. The manual walk of the previous
record (the maintainer, 2026-11-26, a logical restore and a lost key on the Compose reference with a real provider)
was made on the procedure as it was before step 4.4a and is not repeated here; the step is the only change to the
procedure, and it is carried out by the suite in both forms. A restore by someone who did not write the guide stays in "Not drilled".
