# Upgrading

How a Pandokos installation moves to a newer version, what is promised, and what is checked before every
release (OPS-13). Decisions: [ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md), with
[ADR 0026](../adr/0026-schema-migrations.md), and [ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md) for the rolling upgrade.

## 1. Versions

Pandokos follows semantic versioning. Before 1.0 a minor version may break compatibility, and only the latest
minor is supported ([SECURITY.md](../../SECURITY.md)). Every release page has "Breaking changes", each with what
to do, and "Upgrade notes": read the page of the version you go to before you start.

## 2. The supported upgrade

The supported upgrade is from **any patch of the previous minor** to the new minor: v0.2.x to v0.3.y. It is
tested on every pull request, from the newest patch of the previous minor, whose version, commit and image are
pinned in `test/upgrade/PREVIOUS`: a binary built from that commit is upgraded under traffic, and the released
image runs once through the same path.

The suite takes the schema versions from the binaries and the migration files, not from a fixed pair of
releases: it asserts the migrations the upgrade crosses, and when there is none (the same schema, as for a patch)
that `migrate` applies nothing and that the previous and the new binary both run on the schema.

From an older minor, upgrade through each minor in turn, running the newest patch of each. The migrations would
apply in one run, but the breaking changes and the start checks of the versions in between are not tested
together, so it is not supported.

## 3. A patch release

A patch release (v0.3.0 to v0.3.1) contains no migration, removes or renames no configuration key, changes no
default in a way that changes behaviour, and has no breaking change. It is installed by replacing the binary
and undone by putting the previous patch back. Every patch of a minor therefore has the same schema, which is
what makes "any patch" in section 2 true.

## 4. The procedure of a minor upgrade

A minor upgrade is **stop, migrate, start** unless the release says it rolls (the rolling procedure follows this one;
the upgrade from v0.3 to v0.4 is stop, migrate, start; instances of one minor may run together, section 5): there is no window in which two minors run together, and
the installation does not serve between the stop and the start. On the machine of the test (one instance, a local database, small
data) the interval from the signal to the old instance to the readiness of the new one, with the migration of
v0.2.0 to v0.3.0 in between, was **1.0 s** (stop 0.6 s, `migrate` 0.1 s, start 0.4 s): labelled indicative, it
grows with the number of migrations and with the size of what they rewrite.

1. **Read** the release page: breaking changes, upgrade notes.
2. **Back up** the database, the key file of every `active` or `retiring` version (or, with a key service, its
   snapshot) and the configuration, and keep the heads of the audit chains with their `seq`
   ([backup and restore guide](backup-and-restore.md)). The backup is also how you go back (section 6).
3. **Check the configuration with the new binary**: `pandokos config check` run with the **new** binary against
   the **current** configuration must exit 0. A removed or renamed key is named here, before anything stops.
4. **Stop every instance.** They drain: streams in flight complete and the process exits 0.
5. **Migrate** with the new binary: `pandokos migrate` prints `applied <NNNN>_<name>` for each migration and
   `schema is at version <N>`. With the container image:

   ```sh
   docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
     -v "$PWD/secrets:/run/secrets:ro" \
     -e PANDOKOS_DATABASE_ADDRESS=db.internal:5432 \
     -e PANDOKOS_DATABASE_OWNER_USER=acme_owner \
     -e PANDOKOS_DATABASE_OWNER_PASSWORD_FILE=/run/secrets/db_owner \
     ghcr.io/pandokos/pandokos:<version> migrate
   ```

6. **Start** the new version with the same configuration.
7. **Check:** `pandokos migrate status` exits 0; `/readyz` answers 200 on both listeners; `vault ready` in the log
   names the same `kek_version` with `kek_activation: unchanged` (an upgrade re-wraps no data key); a call with a
   tenant's key reaches the provider; both audit chains verify, and the export up to a kept `seq` verifies
   against the head you kept.

A Compose installation does the same with `docker compose stop`, a one-off `migrate` container and
`docker compose up -d` ([container guide](container.md)).

### The rolling procedure

When the release page says that the upgrade rolls (every migration it adds declares that the previous minor's binary
keeps working, section 5), the installation keeps serving throughout. It needs several instances and a load balancer
that stops sending to an instance whose `/readyz` fails ([load balancer guide](load-balancer.md)), or a cluster
([Kubernetes guide](kubernetes.md#9-upgrading)).

1. Steps 1 to 3 above: read, back up, check the configuration with the new binary.
2. **Migrate while the old instances serve**, with the new binary and the flag that makes the command safe for that:
   `pandokos migrate --rolling-only`. It applies the pending migrations only if every one of them allows the schema
   the database has now. Otherwise it applies nothing, logs `migration refused` naming the migration, and exits
   **3**: this upgrade does not roll, and you stop the instances as in the procedure above. The old instances log
   `schema ahead of this binary` and stay ready.
3. **Replace the instances one at a time**: start a new one, wait until its `/readyz` answers 200, stop an old one
   (it drains). On Kubernetes the Deployments' rolling update does this.
4. Step 7 above.

The counter layout is shared by the two versions during the roll-out (a minor that changes it says so, section 5), so
limits hold across it; a test holds that a quota admits exactly its value while the processes are replaced.

### The upgrade to v0.5 (organizations)

v0.5 adds organizations ([organizations guide](organizations.md)). Its migration `0021` rolls (section 5), but the new
form of a data key (wrapped by the key of an organization) cannot be opened by a v0.4 instance. So the upgrade has one
step more, which you take when no v0.4 instance runs any more:

1. Steps 1 to 3 of the procedure above, then `pandokos migrate --rolling-only` and the replacement of the instances one
   at a time. While v0.4 and v0.5 run together, v0.5 writes data keys in the v0.4 form, creates no organization key, and
   everything else of organizations works. A tenant that a v0.4 instance creates meanwhile has no organization, and works
   as before; it is **adopted** (given an organization of its own) within one worker interval.
2. `pandokos upgrade status` shows where it stands: the schema version, the upgrade completed (`none` until step 4), the
   tenants without an organization and the data keys still in the installation form. The gauge
   `pandokos_upgrade_pending` (M78) is 1 until step 4.
3. **Back up** again (step 2 above): after the next step there is no way back but a restore.
4. **When the last v0.4 instance is stopped, run `pandokos upgrade complete`.** It records the completion and an audit
   event (`upgrade.complete`, in the platform's log); run twice it changes nothing. Pandokos keeps no list of running
   instances: the command trusts you. **It is a point of no return for the v0.4 binary**: from now on v0.5 wraps new data
   keys under the key of the tenant's organization, creates the missing organization keys, and the worker wraps every
   existing data key; a v0.4 instance cannot open such a key and must never be started again. Going back is a
   restore of a backup taken before completion ([ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md)).
   While the upgrade is not complete the worker keeps a mirror of the issuers of tenants as issuers of their organization.
   The mirror follows a change of a v0.4 instance within one worker pass (a new issuer, a changed registration, a
   deleted one), with one exception: **a v0.4 rename of an issuer is not followed by its mirror**. The mirror keeps its
   name and the mirrored issuer is not renamed; rename it on the organization after the completion if you need to.
   A tenant whose conversion raises is rolled back alone: the others go on, the worker logs `identity conversion skipped
   tenants`, and its not yet mirrored issuers show as `mirror_conflict` in `pandokos upgrade status`.
   After step 4 the same pass removes the v0.4 rows of each tenant and converts the platform issuers that can move.
   **A platform issuer that still lists tenants and holds platform mappings (reason `has_platform_mappings`) is not
   converted: it stays on the v0.4 path and is served on both listeners until you convert it** (delete or remap its
   platform mappings, then `convertPlatformIssuer`).
   The split of platform users that are managed by a tenant disables the original only in the pass that removes its
   last membership, and writes an audit event (`identity.split_disable`) for it; a user that loses its platform role
   later is not disabled by a later pass. `users to split` in `pandokos upgrade status` counts users with memberships
   that no organization holds yet. If `upgrade complete` prints that a worker already converted identity, nothing is
   left for the command to do.
5. Wait until `pandokos_vault_installation_data_keys` (M79) reaches 0, and `upgrade status` shows no data key in the
   installation form and no tenant without an organization.

`pandokos migrate` on an empty database records the completion itself: a new installation has no older instance. Before
this release a Helm hook does not run the step; you do. The upgrade to v0.5 is also the one that removes `createTenant`,
`updateTenant` and the permission `tenant:write`; see the [release notes](../releases/v0.5.0-draft.md).

## 5. If you forget to stop an instance

An instance of the old version that is still running when `migrate` runs does not break, but what it does depends
on what the migration declares (below). When the migration does **not** allow the old binary, the instance cannot
keep up: its `/readyz` turns `503` with the check `not_ready` and a log line that says the schema changed,
`/healthz` stays `200`, and calls that its caches can still answer are answered (it keeps serving what it already
holds, with the old code, against a schema it does not know). Stop it. Started again it refuses with `the database
schema is newer than this binary`. A new binary started on a schema that is not yet migrated refuses with `run
"pandokos migrate"`. No binary ever migrates a schema newer than its own, and none serves a schema its own
migrations do not allow.

### Versions that may run together

With several instances ([replicas guide](replicas.md), [ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md),
[ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md)):

1. **Instances of one minor may run together**, whatever their patches. A patch release has no migration (section 3)
   and, from v0.4, it does not change the **counter layout** (the layout version in the key prefix of the counter
   store) or the contract of a script of the counter store either. So a restart instance by instance, and a patch
   upgrade instance by instance, are supported with replicas: nothing is dropped but what a load balancer retries
   by its own rule. A test runs a rolling restart with traffic.
2. **The upgrade from v0.3 to v0.4 is stop, migrate, start**: v0.3 refuses a schema newer than its own, and it has no
   shared counter store, so its instances would count alone beside the new ones. The upgrade to v0.4 of an
   installation that will run several instances is: stop the instance, migrate, set the `limits.store.*` keys and
   `shutdown.readiness_delay` identically on every instance, start them all. A test runs that path from the pinned
   previous release and checks that the counters of the new instances equal the ledger of the old one.
3. **From v0.4 on, a minor may roll, and the migrations say so.** The rule: a migration that a minor adds must leave
   the schema usable by the binaries of the previous minor: add, never rename or drop, in the same minor. The
   mechanism holds it:
   - **The header.** From migration `0018` on, the first line of a migration file is
     `-- pandokos:compatible-from <K>`: the lowest schema version a binary may have been built for and still run
     on a database that has this migration. `K` equal to the migration's own version means only binaries that
     embed it run on it: that upgrade does not roll. A lower `K` promises that binaries built for schema `K` up to
     the one before keep working. The migrator records it in the ledger (`schema_migration.compatible_from`, added
     by migration `0018`; earlier rows are `NULL` and mean "none older"). A migration without the header, or with a
     `K` outside 1 to its version, fails to load.
   - **Acceptance.** A binary that finds the database schema newer than its own continues, logs `schema ahead of
     this binary` (with its own schema version and the database's) and sets the gauge
     `pandokos_database_schema_versions_ahead`, when every migration beyond its own declares `K` at most its own
     schema version. One that does not declare it is refused as before (`the database schema is newer than this
     binary`). `/readyz` applies the same rule each time the ledger grows: an instance stays ready when a
     compatible migration is applied under it and turns not ready when an incompatible one is. `migrate` itself is
     strict: a binary never migrates a schema newer than its own.
   - **`migrate --rolling-only`.** It applies nothing and exits **3** (`migration refused`) when the schema exists
     and any pending migration has a `K` above the schema version the database has now. The Helm chart runs it on
     `helm upgrade`, so an upgrade that cannot roll stops before any pod changes.
   - **How a release says whether it rolls.** Its page has a line for it (the release test reads the headers): an
     upgrade rolls when every migration it adds declares a `K` below its own version, and does not when one
     declares its own.
   - **How a migration is held to its header.** Lint rule L-24 rejects, in a migration with a `K` below its version,
     the statements an older binary cannot survive (a drop or rename of what an earlier migration created, a type
     change, `SET NOT NULL`, a new constraint or trigger on an existing table, a `REVOKE`, a changed function
     signature, a `DELETE`, `UPDATE` or `TRUNCATE` of existing rows), and a test runs the older binary as gateway,
     administration and worker on the newer schema with traffic and fails on any error. Until the pinned previous
     release has the mechanism (v0.3 does not), the tests run on a pair built from this tree: the binary against a
     copy of the tree with one more migration, one that declares the current version and one that declares its own.
   - **A minor policy.** A repository test holds that a `K` is either the migration's own version or at least the
     schema version of the release pinned in `test/upgrade/PREVIOUS`: a minor promises one release back.

4. **Migrations `0019` and `0020` (sprints 8.3 and 8.4) do not roll.** `0020` drops what `0019` created and declares
   `compatible-from 20`, so only binaries that embed it run on that schema; v0.3.0 is stopped, the schema is migrated
   and v0.4.0 is started ([database guide](database.md#23-migration-0020-certificate-bound-tokens)). A cell pinned to a
   tenant and a listener that asks for client certificates are settings of the new binary: set them on every instance
   of a cell at once (`tenancy.*` and `listeners.inference.tls.request_client_certificate` are installation settings).

   A minor that changes the counter layout uses a new layout version in the prefix, and during such an upgrade each
   version counts in its own keys: limits are approximate by a factor of two at most until the old instances are
   gone, and period counters reload from the ledger.

## 6. Going back

There are no down migrations: migrations are forward-only. Going back from a minor is a **restore** of the backup
taken before `migrate`, run by the old binary, into an empty database ([backup and restore
guide](backup-and-restore.md)). What was written after the upgrade is lost, as in any restore. The upgrade suite
runs this path: a dump taken before `migrate`, restored into an empty database, is served by the old release with
every credential opening, while the upgraded database is untouched. Going back **within** a minor (a patch) is
putting the previous binary back.

Going back **inside a rolling window** is a roll-out of the old image, with no restore: the old binary accepts the
schema it already accepted (`schema ahead of this binary`), and the test of the rolling upgrade ends with it. Two
things do not come back. The migrations stay applied: the schema is not rolled back, and a later `migrate --rolling-only`
finds nothing to do. And rows that the new version wrote into columns or tables the old version does not read stay
where they are, unread by the old version until the new one returns. A change that the old version must not meet
is not a rolling one: restore, as above. On Kubernetes, `helm rollback` runs no migration job for the old revision
and rolls the Deployments back ([Kubernetes guide](kubernetes.md#9-upgrading)). A `helm upgrade` to the old image
(a GitOps revert) does run the job, with the old binary, whose `migrate` is strict: it exits 1 on the longer ledger and
the upgrade fails at the hook; pass `--set migration.enabled=false` for that upgrade.

## 7. Formats that leave the installation

These are versioned by themselves and grow by addition within their version: the declarative document
(`pandokos: v1`), the tenant export (`v1`), the events (`.v1` types), the audit encoding (`pandokos-audit-v1`)
and the administration API (`/v1`). A document written by the previous minor is accepted by the new one.

## 8. PostgreSQL

The minimum is PostgreSQL 16, and every major from 16 to the latest stable, 19, is supported
([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)): CI runs the whole suite on 16 and on 19 on
every change, and on 17 and 18 every night and in each pull request that updates them. A move to a later major is the database's own procedure; the audit
chains stay verifiable across it (the drill restores a dump of 16 into the latest major and verifies both; the
[drill record](restore-drill-2026-12.md) names the majors it ran on). The Compose reference deployment runs
PostgreSQL 19 from v0.4.0 (18 in v0.3, 16 before). **An installation made with an earlier reference must move its
database before `docker compose up` with the new files**: from 18, the
[procedure of the Compose guide](compose.md#moving-an-installation-from-postgresql-18-to-19); from 16, the
[procedure from 16](compose.md#moving-an-installation-from-postgresql-16-to-18), which goes straight to 19. The
reference moves to a new major by a decision, at a minor release and with such a guide.

## 9. What is checked at every release

- The `upgrade` and `drill` jobs are green on the commit of the release, and the last nightly `suite` is green on
  every supported major of PostgreSQL and Valkey (or a major is excluded by a decision,
  [ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)).
- The threat model was reviewed and a record file exists for the release
  (`docs/architecture/threat-model-review-YYYY-MM.md`, short when nothing changed).
- The release page links that record and the drill record in force, and says when the drill record is the
  previous one.
- The upgrade tests are green: `TestUpgradeWithTraffic` (stop, migrate, start from the pinned release, or the rolling
  procedure when the pinned release has the mechanism), `TestOldBinaryOnNewSchema`, `TestRollingUpgradeWithTraffic` and
  `TestIncompatibleNextIsRefused` on the pair built from the tree (and on the real pair when it exists), and, on a
  cluster, the rolling upgrade of the chart under traffic and its refusal of an upgrade that cannot roll
  ([Kubernetes guide](kubernetes.md#9-upgrading)).
- After a minor is released, `test/upgrade/PREVIOUS` moves to it in the first pull request on `main`, and after
  each of its patch releases to that patch ([CONTRIBUTING](../../CONTRIBUTING.md#releasing)).
