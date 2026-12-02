# Upgrading

How a Pandokos installation moves to a newer version, what is promised, and what is checked before every
release (OPS-13). Decisions: [ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md), with
[ADR 0026](../adr/0026-schema-migrations.md).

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

A minor upgrade is **stop, migrate, start** (instances of one minor may run together, section 5): there is no window in which two minors run together. The installation
does not serve between the stop and the start. On the machine of the test (one instance, a local database, small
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

## 5. If you forget to stop an instance

An instance of the old version that is still running when `migrate` runs does not break, but it cannot keep up:
its `/readyz` turns `503` with the check `not_ready` and a log line that says the schema changed, `/healthz` stays
`200`, and calls that its caches can still answer are answered (it keeps serving what it already holds, with the
old code, against a schema it does not know). Stop it. Started again it refuses with `the database schema is
newer than this binary`. A new binary started on a schema that is not yet migrated refuses with `run "pandokos
migrate"`. Neither version ever serves a schema it was not built for.

### Versions that may run together

With several instances ([replicas guide](replicas.md), [ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md)):

1. **Instances of one minor may run together**, whatever their patches. A patch release has no migration (section 3)
   and, from v0.4, it does not change the **counter layout** (the layout version in the key prefix of the counter
   store) or the contract of a script of the counter store either. So a restart instance by instance, and a patch
   upgrade instance by instance, are supported with replicas: nothing is dropped but what a load balancer retries
   by its own rule. A test runs a rolling restart with traffic.
2. **A minor upgrade stays stop, migrate, start** in v0.4: the previous release refuses a schema newer than its own,
   and it has no shared counter store, so its instances would count alone beside the new ones. The upgrade to v0.4
   of an installation that will run several instances is: stop the instance, migrate, set the `limits.store.*` keys
   and `shutdown.readiness_delay` identically on every instance, start them all. A test runs that path from the
   pinned previous release and checks that the counters of the new instances equal the ledger of the old one.
3. **The rule a rolling minor upgrade will need.** A migration of minor N+1 must leave the schema usable by the
   binaries of minor N: add, never rename or drop, in the same minor. A binary accepts the schema versions of its
   own minor and of the next. A minor that changes the counter layout uses a new layout version in the prefix, and
   during such an upgrade each version counts in its own keys: limits are approximate by a factor of two at most
   until the old instances are gone, and period counters reload from the ledger. This is the rule, written so that
   later migrations can be judged against it. **The mechanism** (the binary's acceptance of the next schema, a
   compatibility test of every migration, the traffic test turned into a rolling one) is sprint 8.2 of the plan.

## 6. Going back

There are no down migrations: migrations are forward-only. Going back from a minor is a **restore** of the backup
taken before `migrate`, run by the old binary, into an empty database ([backup and restore
guide](backup-and-restore.md)). What was written after the upgrade is lost, as in any restore. The upgrade suite
runs this path: a dump taken before `migrate`, restored into an empty database, is served by the old release with
every credential opening, while the upgraded database is untouched. Going back **within** a minor (a patch) is
putting the previous binary back.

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
- After a minor is released, `test/upgrade/PREVIOUS` moves to it in the first pull request on `main`, and after
  each of its patch releases to that patch ([CONTRIBUTING](../../CONTRIBUTING.md#releasing)).
