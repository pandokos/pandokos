# 0082. Rolling minor upgrades: the mechanism

- Status: accepted
- Date: 2026-12-02

**Amends** [ADR 0026](0026-schema-migrations.md) (the migration ledger gains a column and a migration a header),
[ADR 0075](0075-upgrade-policy-and-the-tested-upgrade.md) (point 5: the tested upgrade chooses its procedure) and
[ADR 0079](0079-replicas-behind-a-load-balancer.md) (point 8: the rule that a rolling minor upgrade needs now has a
mechanism, and "the next minor" is "a newer schema that declares this one"). Requirement OPS-13; sprint 8.2.

## Context

ADR 0079 wrote the rule that makes a rolling minor upgrade possible (a migration adds and never renames or drops, in the
same minor, and a binary accepts the schema of the next minor) and left the mechanism to the sprint of the chart. The
binary refused any schema newer than its own, nothing recorded which migration allowed which binary, and the traffic
test could only run stop, migrate, start. The design counts schema versions and not release numbers: a binary knows the
number of its migrations, build versions are `dev` or `ci`, and the roadmap's release after v0.4 is v1.0, so "the next
minor" cannot be computed. Only one release (v0.3) exists and it has none of this.

## Decision

1. **A migration declares what it allows.** From `0018` on, the first line of a migration file is
   `-- pandokos:compatible-from <K>`: the lowest schema version a binary may have been built for and still run on a
   database that has the migration. `K` equal to the migration's own version means only binaries that embed it (stop,
   migrate, start); a lower `K` promises that binaries built for schema `K` up to the one before keep working. The loader
   refuses a file without the header from `0018` on and a `K` outside 1 to the version. A repository test holds the
   policy of one minor back: `K` is the migration's own version or at least the schema version of the release pinned in
   `test/upgrade/PREVIOUS`.
2. **Migration `0018`** adds the nullable column `schema_migration.compatible_from` with a range check; rows before it are
   `NULL` and mean "none older" (v0.3 binaries never accept anything, so there is nothing to backfill). No grant changes.
   The ledger is read with `(to_jsonb(m) ->> 'compatible_from')::integer`, which also works on a schema of version 17.
3. **Acceptance.** `Check` and `Ready` accept a database with more migrations than the binary has when the rows up to the
   binary's are its own (name and checksum) and every row beyond has `0 < compatible_from <= n`, `n` being the binary's
   schema version; any other case is `ErrSchemaNewer` with today's message. The process logs `schema ahead of this binary`
   and sets the gauge `pandokos.database.schema.versions_ahead` (a job looks every 5 s and `Ready` at each change of the
   row count), so a running instance stays ready when a compatible migration is applied under it and turns not ready when
   an incompatible one is. **`Apply` stays strict**: a binary never migrates a schema newer than its own.
4. **`pandokos migrate --rolling-only`** applies nothing and exits **3** when the schema exists and any pending migration
   has a `K` above the schema version of the database; it logs `migration refused` naming the first such migration. An
   absent schema is migrated. The chart runs it on upgrade, so a migration that cannot roll stops an upgrade before any
   pod changes.
5. **Lint rule L-24 and a dynamic test.** In a migration whose `K` is below its version the lint rejects a drop of what an
   earlier migration created, a rename, `ALTER COLUMN ... TYPE`, `SET NOT NULL`, `DROP DEFAULT`, `ADD COLUMN ... NOT NULL`
   without a default, a new `CHECK`, `UNIQUE`, `FOREIGN KEY` or trigger on an existing table, `REVOKE`, a function
   replaced with another signature, and `DELETE`, `UPDATE` or `TRUNCATE` of existing rows; an exception is not written
   in the lint, the migration declares its own version. `TestOldBinaryOnNewSchema` runs the older binary as gateway,
   administration and worker on the newer schema across the upgrade suite's world and fails on any error line, failed
   call or `/readyz` 503.
6. **Two pairs of binaries.** Always the synthetic pair: this tree against the next-schema build, which `make
   next-binary` makes from a copy of the tree with one more migration (a probe with the three classes of change,
   `test/upgrade/next/probe.sql`) under the next number with the header written by the target; `make next-binary
   NEXT=incompatible` writes the probe's own version, the pair that must not roll. The real pair, the pinned release
   against this tree, runs by itself once the pin is a release that has the mechanism (v0.4.x) and every migration after
   it declares it.
7. **The traffic test chooses its procedure** from the pin and the headers: stop, migrate, start when the real pair cannot
   roll (today, and for any later migration that declares its own version), the rolling procedure (`migrate
   --rolling-only` while the old processes serve, then each process started new, waited ready and the old one stopped)
   when it can. Its client is the load balancer: it sends to an instance only while its `/readyz` answers 200.
8. **A mixed installation** shares one counter layout (a minor that changes it uses a new layout version, ADR 0079),
   one ledger and one outbox. Going back inside the window is a roll-out of the old image: the old binary accepts the
   schema it already accepted. What going back does not undo: the migrations stay applied, and rows that the new
   version wrote in columns the old one does not read stay unread by it.

## Consequences

- The upgrade from v0.3 to v0.4 is stop, migrate, start; from v0.4 on a release says, from the headers, whether its
  upgrade rolls (a line the release test reads), and after v0.4.0 is released `PREVIOUS` moves and the real pair starts
  to run.
- Every later migration starts with the header and passes L-24 and the dynamic test when it declares a `K` below its
  version.
- No change of the administration API, no permission and no error code; one migration.

## Alternatives considered

- **Release numbers in the binary:** a binary built as `dev` or `ci` has none, and "the next minor" is not computable.
- **`pandokos_version` of the ledger:** the same, and it names builds, not compatibility.
- **Accepting any newer schema:** a binary would serve a schema that may have dropped what it reads.
- **A build tag for the test migration:** the synthetic pair then tests a different binary; copying the tree with one
  more migration tests the same Go code on a schema one version ahead, which is what acceptance must be tested against.

## History

- 2026-12-02: proposed with sprint 8.2.
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-14: amended by sprint 13.1:
  - **L-24 allows a wider list.** In a migration whose `K` is below its version, `DROP CONSTRAINT` followed by `ADD
    CONSTRAINT` of a `CHECK (col IN (…))` on the same column is accepted in one statement when the new list is a
    superset of the old one, and `CREATE OR REPLACE TRIGGER` of an earlier trigger is accepted when only its events or
    columns change. The reason: an older binary writes only the values it knows, so a list that grows breaks nothing it
    does, while a narrower or different one could. Anything else about a check stays refused.
  - **`upgrade_completed` and `pandokos upgrade complete`.** A rolling migration cannot change what an older binary must
    still read. What it must not do until the older binaries are gone (writing a new form of stored data) waits for an
    explicit record: the operator runs `pandokos upgrade complete` once no binary of the previous release runs, the
    function `upgrade_complete(schema_version, actor)` writes one row in `upgrade_completed` and an audit event, and
    `pandokos upgrade status` shows the state. It is a point of no return for the previous binary: it must not be started
    afterwards, and going back is a restore ([ADR 0075](0075-upgrade-policy-and-the-tested-upgrade.md)). `pandokos
    migrate` records it when it creates the schema from nothing, since a new installation has no older instance. The
    first use is [ADR 0090](0090-a-key-encryption-key-per-organization.md).
- 2026-12-14: amended by sprint 13.2 ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)):
  - **L-24 counts from the declared version.** A rolling migration with `compatible-from K` may change, replace or drop what a migration above `K` created, because no binary the migration promises to roll with has it: the objects created by the migrations at or below `K` are the only ones judged as "existing" (the first use is migration 0022 changing `organization_key`, created by 0021 and held by no release). A function, trigger or constraint created above `K` may be replaced with another signature; one released at or below `K` may not.
  - **A foreign key may give way to constraint triggers of its name.** The replacement of a foreign key by constraint triggers that raise the same error (the SQLSTATE, the constraint name and the message of the key) is accepted, so that a referenced table can have two owners of rows during the roll-out; the first use is `limit_rule_subject_mapping_fkey` in the gateway's migration `0024_limit_identity.sql` ([ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)). The triggers assume `READ COMMITTED` writers.
  - The identity migration also shows the rule of the rolling window: what v0.4 cannot follow is refused by v0.5 until `pandokos upgrade complete` (`upgrade_pending`) instead of being written in both models.
- 2026-12-16: sprint 13.3 ([ADR 0092](0092-ceilings-by-level-and-the-counters-of-an-organization.md)): the files of the release are the kernel's `0021` to `0023` and the gateway's `0024_limit_identity` (renumbered from `0023`, text unchanged, nothing above 0020 having been released), `0025_governance` and the probe's `0026`; all are compatible from 20.
- 2026-12-22: amended by sprint 15.1 ([ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)):
  **L-24 allows a longer list of reserved names.** A check `col NOT IN (…)` may be replaced, in one statement, by one
  whose list holds every old value, `NOT VALID`, for the constraints named in the lint (today
  `tenant_role_name_not_builtin`): those whose violation an older binary reports as a client error, so it survives the
  refusal of a name it does not know. `NOT VALID` keeps a row that already has the name from failing the upgrade.
- 2026-12-22: amended by sprint 15.3 ([ADR 0100](0100-credentials-that-renew-themselves.md)), the fourth amendment of L-24:
  **L-24 allows the closed list of the event types of a destination to give way to a check of form.** The two actions
  `DROP CONSTRAINT event_destination_event_types_valid`, `ADD CONSTRAINT` of the same name, of one statement, where
  the new check keeps the bound of 16 names and holds no list. A binary of the earlier schema writes only names it
  knows, which have the form of a type; its administration refuses to update a destination that already names a type
  it does not know.
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): migrations `0045` and `0046` are the removals that the rule of rolling minors left for a migration that does not roll; each declares its own version.
