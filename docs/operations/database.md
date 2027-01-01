# Database guide

Pandokos needs one thing besides itself: PostgreSQL. This guide says what to prepare, how the
schema is created and upgraded, what `pandokos serve` checks when it starts, and how to run
behind a connection pooler.

## 1. Requirements

- PostgreSQL 16 or later, up to the latest major the tests run: 16 to 19
  ([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)). One database.
- Nothing else: no extension, no second service.
- Recommended: one PostgreSQL cluster per Pandokos installation. The four privilege roles below
  are cluster-wide, so two installations in one cluster share their names. If that cannot be
  avoided, give each installation separate login users and keep `CONNECT` revoked from `PUBLIC`
  on each database, as the statements below do.

## 2. Roles and users

Pandokos separates what may change the schema from what runs requests. There are four
**privilege roles** with fixed names. They cannot log in and have no password:

| Privilege role | Used by | What it may do |
|---|---|---|
| `pandokos_owner` | `pandokos migrate` only | Owns every object of schema `pandokos`; creates and changes the schema |
| `pandokos_gateway` | the gateway | Reads; the grants are listed by table in the schema lint |
| `pandokos_admin` | the admin API | Reads and writes tenants and service accounts, within its column grants |
| `pandokos_worker` | background jobs | Reads tenants, in platform scope |

**Database users** are login roles with a password, created by you. Each process role connects as
a user that is a member of exactly one privilege role, and the three runtime users must be
different users:

| Privilege role | Its user is configured in | Membership needed |
|---|---|---|
| `pandokos_owner` | `database.owner.user` | member with the `SET` option (the default of `GRANT`); `migrate` switches to the role for each transaction |
| `pandokos_gateway` | `database.gateway.user` | member with `INHERIT` (the default) |
| `pandokos_admin` | `database.admin.user` | same |
| `pandokos_worker` | `database.worker.user` | same |

The privilege roles are created once per PostgreSQL cluster by this script, as a superuser or as a
role with `CREATEROLE`. It is idempotent (`deploy/postgres/roles.sql` in the repository):

```sql
-- Pandokos privilege roles. Run once per PostgreSQL cluster, as a superuser or as a role
-- with CREATEROLE. Idempotent. The roles cannot log in and have no password: database users
-- are granted membership in them (docs/operations/database.md).
DO $$
DECLARE
    r text;
BEGIN
    FOREACH r IN ARRAY ARRAY['pandokos_owner', 'pandokos_gateway', 'pandokos_admin', 'pandokos_worker'] LOOP
        BEGIN
            EXECUTE format('CREATE ROLE %I NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS', r);
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL;
        END;
    END LOOP;
END
$$;
```

Create the database, owned by the owner role, reachable only by the runtime roles:

```sql
CREATE DATABASE pandokos OWNER pandokos_owner;
REVOKE ALL ON DATABASE pandokos FROM PUBLIC;
GRANT CONNECT ON DATABASE pandokos TO pandokos_gateway, pandokos_admin, pandokos_worker;
```

### Recommended: one login user per role

Four users with their own passwords let you rotate a password or a user without touching the
schema. In `psql`, `\password` prompts for the password, so it never appears in a script or in the
shell history:

```sql
CREATE ROLE acme_owner   LOGIN INHERIT;
CREATE ROLE acme_gateway LOGIN INHERIT;
CREATE ROLE acme_admin   LOGIN INHERIT;
CREATE ROLE acme_worker  LOGIN INHERIT;
\password acme_owner
\password acme_gateway
\password acme_admin
\password acme_worker
GRANT pandokos_owner   TO acme_owner;
GRANT pandokos_gateway TO acme_gateway;
GRANT pandokos_admin   TO acme_admin;
GRANT pandokos_worker  TO acme_worker;
```

Then name them in the configuration: `database.owner.user: acme_owner`,
`database.gateway.user: acme_gateway`, `database.admin.user: acme_admin`,
`database.worker.user: acme_worker`, each with its `password_file`.

### Shortest: the privilege roles are the users

The default user names equal the role names, so the shortest setup gives the four privilege roles
a login and a password and creates no other user. The same checks pass:

```sql
ALTER ROLE pandokos_owner   LOGIN;
ALTER ROLE pandokos_gateway LOGIN;
ALTER ROLE pandokos_admin   LOGIN;
ALTER ROLE pandokos_worker  LOGIN;
\password pandokos_owner
\password pandokos_gateway
\password pandokos_admin
\password pandokos_worker
```

Do not make any of these roles a superuser, give it `BYPASSRLS`, or make one a member of another:
`pandokos migrate` (privilege roles that are superusers or have `BYPASSRLS`) and `pandokos serve`
(database users that are superusers, have `BYPASSRLS`, or belong to the wrong roles) refuse at run
time. The roles must also not have `CREATEROLE`, `CREATEDB` or `REPLICATION`; `roles.sql` creates
them without those attributes, and the schema lint of the test suite checks it, but nothing checks
it at run time.

**Exact grants after migration 0001.** A privilege that is not in this table is not granted.

| Object | `pandokos_owner` | `pandokos_gateway` | `pandokos_admin` | `pandokos_worker` | `PUBLIC` |
|---|---|---|---|---|---|
| schema `pandokos` | owner | `USAGE` | `USAGE` | `USAGE` | none |
| `schema_migration` | owner | `SELECT` | `SELECT` | `SELECT` | none |
| `tenant` | owner, subject to the policies (it has none: it sees no row) | `SELECT` | `SELECT`, `INSERT (name, display_name)`, `UPDATE (name, display_name, state)` | `SELECT` | none |
| `service_account` | owner, subject to the policy | `SELECT` | `SELECT`, `INSERT (tenant_id, name, description, state, valid_from, valid_until)`, `UPDATE (name, description, state, valid_from, valid_until)`, `DELETE` | none | none |
| `uuid_v7()`, `current_tenant_id()`, `platform_scope()` | owner | `EXECUTE` | `EXECUTE` | `EXECUTE` | none |
| `tenant_guard()`, `row_guard()` | owner | none | none | none | none |

No runtime role holds `TRUNCATE`, `REFERENCES` or `TRIGGER` on anything, `CREATE` on the schema or
on the database, or membership in another Pandokos role.

## 3. Configuration

```yaml
database:
  address: db.internal:5432        # PostgreSQL, or the pooler in front of it
  name: pandokos
  tls:
    mode: verify-full              # or: disable
    ca_file: /run/secrets/database_ca.pem
  connect_timeout: 5s
  gateway:
    user: acme_gateway
    password_file: /run/secrets/db_gateway
    max_connections: 10
  admin:
    user: acme_admin
    password_file: /run/secrets/db_admin
    max_connections: 10
  worker:
    user: acme_worker
    password_file: /run/secrets/db_worker
    max_connections: 5
  owner:
    user: acme_owner
    password_file: /run/secrets/db_owner
```

All keys are in the [configuration reference](configuration.md). Which command reads which
password:

| Command | Passwords it reads |
|---|---|
| `pandokos serve` | gateway, admin and worker. Never the owner's: the process that serves requests cannot change the schema |
| `pandokos migrate`, `pandokos migrate status` | the owner's only |

**With several instances** every instance opens its own pools: the server sees *N* times
`max_connections` of each role, so a worker pool of 5 across three instances is 15 connections, and the gateway and
administration pools 30 each. Size `max_connections` of PostgreSQL (or of the pooler) for *N* times the sum of the
three pools, plus what `migrate` and the command line use ([replicas guide](replicas.md)). The reads of the ledger
for period counters use the worker pool of whichever instance loads the tenant.

**A burst of callers of whom nothing is cached** is bounded by the gateway pool. The first call of a
tenant reads its key, its access, its limits, its policy and its credential: about 22 round trips to
the database, one after the other. A connection is held for each of them. So an instance can take

```
cold calls a second = free connections / (22 x round trip to the database)
```

where the free connections are `database.gateway.max_connections` less those that write the ledger
(up to four, and no more than half of the pool). It is an upper limit: the time that the database works on each statement comes on
top. With the default of 10, six are free: with a round trip of 2 ms that is 6 / (22 x 0.002), about
136 cold calls a second. Such calls read in their turn, as many at once as the pool has connections,
and the oldest first. Calls above that rate wait for their turn; one that would wait for more than
about 2.5 seconds gets a `503` at once, before it reads anything, and can be tried again
(`pandokos.gateway.first_reads.refused` counts them). So above the rate that the database serves, the
calls that succeed stay near that rate ([performance guide](performance.md#5-many-tenants-first-calls-and-the-distance-of-the-database)).
A call whose reads take more than 5 seconds, the wait included, also gets a `503`: each try leaves
something in the cache. A call of a caller already in the cache does not read the database before it is
forwarded, and waits for no turn. Calls that need the same thing at the same moment, such as the first calls of one key after
a start, share one read of it, so a burst counts by the callers in it and not by their calls. The same holds for tokens of an
external issuer: the calls that need one issuer, or one identity, share its read.

To take a larger burst, raise `database.gateway.max_connections`, with the room for it in PostgreSQL
or in the pooler (whose own pool is then the limit), or put the database nearer: the limit moves in
proportion to both.

TLS towards the database is on by default and verified: the certificate chain and the host name
(`verify-full`). `database.tls.ca_file` names the authorities to trust, else the system roots are
used. There is no mode that encrypts without verifying. `disable` is for a database on the same
host or on a private container network; it warns when the host is not a loopback address.

## 4. Creating and upgrading the schema

The schema is created by SQL files embedded in the binary, applied by an explicit command.

```
pandokos migrate [--config FILE] [--rolling-only]
pandokos migrate status [--config FILE]
```

`pandokos migrate` connects as the owner user and applies every pending migration in order, each in
its own transaction. It prints `applied <NNNN>_<name>` for each migration it applied, then
`schema is at version <N>`; when the schema is current it prints only the last line. It exits 0 on
success and 1 on a configuration error, a connection failure, a failed preflight (the server is
older than PostgreSQL 16, a privilege role is missing or privileged, or the user cannot act as
`pandokos_owner`), a failed migration or a ledger that does not match the binary.

`pandokos migrate status` changes nothing. It prints one line per migration, `<NNNN>_<name>  applied
<time>` or `<NNNN>_<name>  pending`, then `schema is at version <N>; this binary needs version
<M>`. It exits 0 when the schema matches the binary and 1 otherwise.

`pandokos migrate --rolling-only` is the form an upgrade that keeps the old instances serving uses. When the
schema exists and a pending migration declares that it needs a binary of its own schema version (see below), it
applies nothing, logs `migration refused` naming that migration, and exits **3**; otherwise it behaves as
`migrate`. An absent schema is migrated.

Rules to know:

- Upgrades are **stop, migrate, start** (the [upgrade guide](upgrade.md) has the procedure, the supported upgrades and the way back). A binary refuses a schema that is older or newer than the
  one it was built for, so there is no window in which two versions run together.
- A migration file declares, on its first line (from `0018` on), `-- pandokos:compatible-from <K>`: the lowest
  schema version a binary may have been built for and still run on a database that has the migration. `K` equal
  to the migration's own version means only binaries that embed it (stop, migrate, start); a lower `K` is a
  promise that binaries from schema `K` on keep working, and the schema lint (rule L-24) holds the migration to
  it: no drop, rename, type change, `SET NOT NULL`, new `CHECK`, `UNIQUE`, `FOREIGN KEY` or trigger on an
  existing table, no `REVOKE`, no change of a function's signature, no `DELETE`, `UPDATE` or `TRUNCATE` of
  existing rows. The ledger records the value in `schema_migration.compatible_from`.
- Migrations are forward-only. There are no down migrations: a mistake is corrected by a new
  release, or by a restore. A migration that has been released is never edited, and a ledger row
  that differs from the binary stops both `migrate` and `serve`.
- Every object is owned by `pandokos_owner`, whichever user runs `migrate`.
- Concurrent `migrate` runs are safe: they wait for each other.
- The owner's password is needed only here. Prefer a direct connection to PostgreSQL for
  `migrate`; it also works through a pooler.

With the container image:

```
docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$PWD/secrets:/run/secrets:ro" \
  -e PANDOKOS_DATABASE_ADDRESS=db.internal:5432 \
  -e PANDOKOS_DATABASE_OWNER_USER=acme_owner \
  -e PANDOKOS_DATABASE_OWNER_PASSWORD_FILE=/run/secrets/db_owner \
  ghcr.io/pandokos/pandokos:<version> migrate
```

## 5. What `serve` checks at start

Before it listens, `pandokos serve` opens the three pools and checks each database user and the
schema. The first failure is logged as `startup failed`, with the text below in `error`, and the
process exits with code 1. There is no retry: let your orchestrator restart it. Every message is
prefixed `database (<role>): `, where `<role>` is `gateway`, `admin` or `worker`.

| Message | Remedy |
|---|---|
| `cannot connect: <driver error>` | Check the address, the user, the password file and `database.tls.*`. The driver's text names the user, the database and the address, never the password |
| `user "<u>" is a superuser; a runtime role must not be` | Use a plain login role |
| `user "<u>" has BYPASSRLS; a runtime role must not` | `ALTER ROLE <u> NOBYPASSRLS` |
| `user "<u>" is not a member of pandokos_<role>` | `GRANT pandokos_<role> TO <u>` |
| `user "<u>" is a member of pandokos_owner; a runtime role must not own the schema` | `REVOKE pandokos_owner FROM <u>` |
| `user "<u>" is also a member of pandokos_<other>; each role needs its own database user` | Give each process role its own user |
| `user "<u>" owns objects in schema pandokos; a runtime role must own nothing` | Objects must belong to `pandokos_owner`; run `migrate` as the owner |
| `the database has no Pandokos schema; run "pandokos migrate"` | Run `pandokos migrate` |
| `the database schema is older than this binary: schema version <k>, this binary needs version <n>; run "pandokos migrate"` | Run `pandokos migrate` |
| `the database schema is newer than this binary: schema version <k>, this binary knows version <n>; upgrade Pandokos` | A migration beyond the binary's does not declare that this binary may run on it: run the binary that matches the schema. When every one does, the process starts, logs `schema ahead of this binary` and is not refused |
| `a migration recorded in the database differs from this binary: <NNNN>_<name>` | The database was migrated by a different build; restore, or run the matching release |
| `the migration ledger is inconsistent: <detail>` | The ledger table was edited; restore it |
| `vault: the database holds data keys wrapped by key-encryption key version <v> which this configuration does not provide; see docs/operations/vault.md` | The key file is not the one that wrapped the data keys; mount the right file, or follow the loss procedure in the [vault guide](vault.md) |

**Readiness.** `/readyz` has one check per role (`database-gateway`, `database-admin`,
`database-worker`). Each reads the migration ledger and fails when the database does not answer
or when the schema no longer matches the binary; a schema newer than the binary's still matches when every migration beyond it declares that this binary may run on it, and the check is made again when the ledger grows. An instance whose database goes away, or is
migrated under it, turns not-ready and recovers on its own when the database is back and matching.
`/healthz` does not depend on the database.

## 6. Connection poolers

Pandokos keeps **no session state** on a database connection, so it behaves the same with and
without a transaction-mode pooler such as PgBouncer. There is no configuration switch.

| Session feature | What Pandokos does |
|---|---|
| Tenant and scope settings | Set inside the transaction and gone at commit or rollback; never at session level |
| Prepared statements | None: parameters travel in the extended protocol with the unnamed statement, in one round trip |
| A transaction of one statement | The gateway sends the setting of the tenant and the statement in one write that ends with one `Sync` message, with no `BEGIN` and no `COMMIT`. PostgreSQL runs them as one transaction and commits it at the `Sync`; when the setting fails, it skips the statement |
| Role switching and lock timeout in `migrate` | `SET LOCAL`, inside the migration's transaction |
| Advisory locks | Transaction-level only |
| `search_path` | Not used: every name is schema-qualified |
| Connection start parameters | Only `application_name` |
| Statements outside a transaction | Only in the start-up check and readiness: single read-only statements on global objects |
| Temporary tables, cursors `WITH HOLD`, session advisory locks | Not used; forbidden by this design |
| `LISTEN` / `NOTIFY` | One dedicated connection of the gateway user, outside the pool, to `database.direct_address` when set (else `database.address`): the principal cache listens for revocations. It proves itself with probes sent from a second connection; behind a transaction pooler without a direct address the probe fails, the caches are emptied (the safe side: a listener that cannot prove itself is not trusted, and the next connection empties them anyway) and the cache lifetime is the bound (`cache invalidation unavailable`). When the connection is lost the caches are **not** emptied: calls continue from them while the database is stopped, and they are emptied when the listener connects again, because notifications may have been missed. The bound on a revocation or a disable stays the cache lifetimes (`cache.principal_ttl` and `cache.credential_ttl`, at most 60 s; `cache.catalog_ttl`) |

What you must provide when a pooler is in front of PostgreSQL:

1. **Transaction or session pooling.** Statement pooling is not supported: it would split a
   transaction.
2. **Each of the three users authenticates as itself.** A shared server user would collapse the
   roles. With PgBouncer, `auth_query` (or a user list) with `auth_type = scram-sha-256` does it.
3. **TLS** between Pandokos and the pooler follows `database.tls.*`.
4. **A pooler that keeps one server connection until the `Sync`** of a group of messages, and closes
   it when the client goes away in the middle. PgBouncer does. It is the only pooler that the tests
   run, in transaction mode; the isolation of tenants behind another one is not tested.

<a id="how-large-the-pooler-must-be"></a>
**How large the pooler must be.** A pooler in transaction mode keeps a set of server connections for each database and
user. Each process opens the pools of the roles it runs, so for each user the pooler needs:

| User | Server connections it can use at once | With the defaults |
|---|---|---|
| gateway | processes with the gateway role × `database.gateway.max_connections` | 10 for each |
| admin | processes with the admin role × `database.admin.max_connections` | 10 for each |
| worker | processes with the worker role × `database.worker.max_connections` | 5 for each |

Three identical instances with every role need 30, 30 and 15. With PgBouncer, `default_pool_size` (20 if it is not
set) is the limit for one user of one database, so it must be at least the largest of the three; `max_client_conn` must
be at least the sum of them all. `max_connections` of PostgreSQL must be above the sum of what the pooler can open. Outside the
pooler each process with the gateway role keeps one connection to `database.direct_address` for notifications, and opens
a second one for a moment to test it. The commands of the CLI that work on the database use up to two connections of
the admin user; `migrate` connects as the owner.

A pooler can have fewer when the pools are never all in use: a call holds a connection only while a statement runs. But
**one that is too small shows as `503 unavailable`**: calls wait for a server connection, and are refused after 5
seconds. The database itself then looks idle. In PgBouncer, `SHOW POOLS` has clients in `cl_waiting` and a growing `maxwait`.

A minimal PgBouncer excerpt:

```ini
[databases]
pandokos = host=db.internal port=5432 dbname=pandokos

[pgbouncer]
pool_mode = transaction
default_pool_size = 30   ; three instances with a gateway pool of 10
max_client_conn = 200
auth_type = scram-sha-256
auth_user = pgbouncer_auth
auth_query = SELECT usename, passwd FROM pg_catalog.pg_shadow WHERE usename = $1
```

Point `database.address` at the pooler. `pandokos migrate` also works through it, but a direct
connection is recommended.

## 7. Inspecting data

Row-level security is **forced** on every tenant table: it applies to the owner too. Most tables show
the owner no row, so finding one empty when connected as `pandokos_owner` is expected. Some show it the
rows of every tenant, through a policy that the functions which run as the owner need (the
accounts of people, the identity mappings and the grants of models are examples). Hold the password of the owner as you
hold the data. To inspect data, use a superuser, and treat that access as the infrastructure
operator's, outside the security boundary the product enforces.

## 8. Unsupported

- libpq environment variables (`PGHOST`, `PGUSER`, `PGPASSWORD`, `PGSSLMODE`, `PGOPTIONS`, ...) are
  not a configuration interface. Pandokos gives every setting that the driver reads from them an
  explicit value, so none of them changes how it connects. Two cannot be neutralised: if
  `PGSERVICE` or `PGSERVICEFILE` is set, `serve` and `migrate` refuse to connect with
  `store: environment variable PGSERVICE is set; Pandokos does not use libpq service files, unset
  it`. Unset the variable.
- Statement-mode pooling.
- PostgreSQL older than 16.

## 9. Grants of migration 0002

Migration `0002_identity_audit` adds role assignments, virtual keys, platform keys and two audit
tables. The gateway reads `role_assignment` and `virtual_key` and can call the key lookup function;
it holds no privilege on `platform_key`, the directory of key IDs or the audit tables. The admin
role writes them with column-level grants (a key can only be revoked, once; audit rows can only be
inserted, and their ID and time are the database's). No runtime role can change or remove an audit
row, and triggers refuse it to the owner as well. For the owner they stop a mistake, not a person: the retention of
the log and the erasure of a tenant run as the owner and pass them, and whoever holds that role can do the same, or drop
a trigger. This holds wherever this guide says that a trigger binds the owner. What detects such a change is an
anchor of the chain kept elsewhere ([audit guide](audit.md#8-what-the-chain-proves-and-what-not)). `DELETE` on `service_account` is revoked: service accounts are disabled, never deleted.
If `database.address` is a pooler in transaction mode, set `database.direct_address` (see
[keys](keys.md)).

## 10. Grants of migration 0003

Migration `0003_vault` adds the vault: `kek_version`, `tenant_data_key` and `provider_credential`, a
view `provider_credential_metadata`, and the pin `virtual_key.credential_id`.

- `kek_version` is global: all three runtime roles read it, the admin role registers a version.
- `tenant_data_key` is read by the gateway and admin roles; the admin role inserts a wrapped data key,
  and nobody updates or deletes one (the worker will re-wrap them in a later sprint).
- `provider_credential` holds the sealed secret in the column `secret`. Only the gateway role can read
  it, in the tenant's session. The admin role has `SELECT` on every column except `secret`, inserts and
  updates the secret and the metadata with column-level grants, and deletes rows; it can never read the
  sealed secret, in any session.
- `provider_credential_metadata` is a view with the metadata columns, created with
  `security_invoker`: it runs with the caller's rights and so under the tenant policy. Lint rule L-19
  requires this of every view.
- Vault tables carry the canonical tenant policy and nothing else: a transaction in platform scope
  sees none of their rows. A trigger enforces the credential lifecycle (revocation is final and
  destroys the secret) and notifies `vault:<tenant>` on the notification channel.
- The admin role may set `virtual_key.credential_id` when a key is created; deleting a credential
  clears the pins that point to it.

## 11. Grants of migration 0004

Migration `0004_catalogue` adds the catalogue ([catalogue guide](catalogue.md)): `provider`,
`provider_endpoint`, `model`, `model_tenant_grant`, `price_import`, `price_version`, `price_rate` and
`tenant_model_restriction`, plus the column `virtual_key.models`, and seeds the providers `openai` and
`anthropic` with their endpoints and 17 models. No price is seeded.

- The seven catalogue tables are global with forced row-level security. A `SELECT` policy lets the
  roles that read them see every row in any session, a tenant session included. `INSERT`, `UPDATE` and
  `DELETE` policies for the admin role (and for the worker, where listed) require platform scope: an
  administration transaction in a tenant's session, or with no scope, cannot change the catalogue,
  whatever a handler does. If a catalogue write fails with a row-level security error, the transaction
  was not in platform scope; do not add a policy or a grant.
- `provider`, `provider_endpoint` and `model`: all three runtime roles read `provider` and `model`; the
  gateway and the admin role read `provider_endpoint`; the admin role inserts, updates (never the
  name, the family or the owning provider) and deletes. Triggers refuse a change of an immutable
  column.
- `model_tenant_grant` is the `model_grant` of the data model, made a platform table. It describes tenants, so a
  tenant's session sees only its own rows; in platform scope the admin role sees all of them and is
  the only role that inserts or deletes.
- `price_version` and `price_rate`: all roles read; the admin role and the worker insert in platform
  scope; the admin role deletes, and a trigger allows it only for a version that has not started. A
  version never changes. `price_import` is append-only: admin and worker read and insert in platform
  scope; nobody updates or deletes a row, the owner included.
- `tenant_model_restriction` carries the canonical tenant policy: the gateway reads it; the admin role
  reads, inserts, updates the list `models` and deletes.
- `virtual_key.models` is set at insert by the admin role and cannot change.
- The worker gains `INSERT` on `price_import`, `price_version` and `price_rate`, and on
  `platform_audit_event` with a policy that requires platform scope: the price refresh job writes its
  audit rows there. It still reads no tenant data.
- `provider_credential.provider` has a foreign key to `provider (name)`; a provider that credentials
  name cannot be deleted.
- Notifications: a change to the catalogue sends `catalog` on the notification channel and a change to
  a grant or a restriction sends `catalog:<tenant>`; the gateway empties its cache on them.

## 12. Grants of migration 0006

Migration `0006_usage_ledger` adds the usage ledger ([usage guide](usage.md)): the table
`usage_record`, partitioned by month, and the function that creates its partitions.

- `usage_record` carries the canonical tenant policy, forced, and nothing else. `pandokos_gateway`
  holds `INSERT` on the listed columns and **nothing else**: it cannot read a row, not even one it
  wrote, and holds no `UPDATE`, `DELETE` or `TRUNCATE`. `pandokos_admin` and `pandokos_worker` hold
  `SELECT`, under the policy (the tenant's rows in a tenant session, none without one). The columns
  `recorded_at` (the database's clock) and the defaults are not insertable by the gateway. Triggers
  refuse `UPDATE`, `DELETE` and `TRUNCATE` for everyone, the owner included.
- The insert ends in `ON CONFLICT DO NOTHING` without a target, which is why the gateway needs no
  `SELECT`: a batch that is sent twice stores each row once (the primary key is `tenant_id`,
  `started_at`, `id`). If a gateway permission error appears, do not widen the grant.
- The only foreign key is `tenant_id`: a row outlives the key, the credential, the model and the
  price it names.
- Rows are written in the tenant's session, one transaction per tenant and batch.
- The ledger is read in the tenant's session only: by the worker for the usage rollup and the
  reconciliation of the limit counters, and by the administration API for `usage list`, the export of
  usage records and the part of a report that the rollup has not reached yet ([usage.md](usage.md#10-who-reads-usage),
  [section 20](#20-grants-of-migration-0015))..

### Usage partitions

`usage_record` is a partitioned table with one partition per calendar month (UTC), named
`usage_record_yYYYYmMM`, and a default partition `usage_record_default` that takes any row whose month
has no partition (it is expected to stay empty).

- The function `pandokos.ensure_usage_partitions(p_ahead integer)` creates the partitions from the
  month before the current one to `p_ahead` months after it (1 to 12), skipping a month whose rows are
  already in the default partition. It reports how many partitions it created and whether the default
  partition has ever held a row. It is `SECURITY DEFINER` (it runs with the owner's rights, because
  runtime roles own nothing and cannot create tables), executable by `pandokos_worker` only, takes no
  name or date from its caller, and runs under an advisory lock with a 5 s lock timeout, so it is safe
  to call in parallel and repeatedly.
- `serve` calls it with 3 months ahead at start and then every hour; see the
  [usage guide](usage.md), section 7, for the log lines and the warning about the default partition.
- No runtime role holds any privilege on a partition: rows are reached through `usage_record`. Each
  partition has forced row-level security with the same policy and its own `BEFORE TRUNCATE` trigger,
  set by the owner-only function `protect_usage_partition`. The schema lint (rule L-20) checks all of
  this for every partition.
- The worker drops the partitions that end at or before the cut of `retention.usage_months`, through
  `platform_retention` (section 20): by default those older than 24 months; with `0` none is ever dropped.

## 13. Grants of migration 0008

Migration `0008` adds the registrations of trusted token issuers
([tokens guide](tokens.md)): the registrations and subject mappings of a tenant (canonical tenant
policy), `platform_issuer` with the list of the tenants of each platform issuer (global, explicit policies), and
`issuer_directory`. Migration 0045 removed the tenants' tables and the list, with their functions and triggers
(section 37); what follows describes migration 0008 as it was. It also widens the check constraint on `usage_record.principal_kind` to accept
`token`.

- The gateway role reads the four registration tables and writes none of them. The admin role reads
  them and holds column-level `INSERT`, `UPDATE` (not on `subject_mapping`: a mapping is deleted and
  created again) and `DELETE`. The worker role holds nothing on them.
- `platform_issuer` is readable by the gateway and admin roles; writes need the platform scope.
  The list of tenants shows a tenant's session its own rows only; the platform scope sees and
  changes all of them. A mapping belongs to a tenant, so the platform session sees none: deleting a
  platform-level registration deletes the tenants' mappings by cascade, and the audit row's
  `mappings_deleted` counts them through the definer function `platform_issuer_mapping_count` (below).
- `issuer_directory` holds one row per registration, maintained by triggers, and its primary key
  (`issuer`, `audience`) makes the pair unique across the installation and across both kinds. **No
  runtime role has any privilege on it.**
- The gateway role executes three `SECURITY DEFINER` functions, each taking single values and unable
  to list: `issuer_lookup(issuer, audiences)` (the registrations that an issuer and up to 16 audiences
  select, exact matches only), a lookup of the tenant of a platform issuer by claim value (one tenant ID or
  NULL) and `record_token_auth_failure(...)` (writes one `auth.failure` row in the session's tenant;
  the gateway role still holds nothing on the audit tables). A fourth function, `issuer_directory_sync`,
  is the trigger that maintains the directory and is not executable by any runtime role. One more
  definer function is executable by the **admin role only**: `platform_issuer_mapping_count(issuer_id,
  tenant_ids)` returns one number, the mappings of a platform-level registration in the named
  tenants, for the audit row of its deletion. The policy of `subject_mapping` is forced on the
  function's owner too and no tenant policy names the owner, so the function counts tenant by
  tenant, as that tenant's session, and restores the caller's tenant setting; the caller passes all
  tenants, which its platform session lists.
- Notifications: a change to a tenant's registration or mapping sends `tenant:<id>`; a change to
  `platform_issuer` or to its list of tenants sends `issuers` (for the issuers of an organization see
  [section 40](#40-migration-0049-whom-a-changed-issuer-or-identity-is-told-to)). The gateway empties its registration
  and token-principal caches on them; the vault and catalogue caches ignore `issuers`.
- `required_claims` is limited to 4096 bytes of stored size by a check constraint.

## 14. Grants of migration 0009

Migration `0009_limit_rules` adds the two tables of the limit rules ([limits guide](limits.md),
[ADR 0049](../adr/0049-limit-rules.md)) and one trigger function.

- `limit_rule` is tenant-scoped (canonical `tenant_isolation` policy). A row names a subject: the
  tenant (`subject_kind` `tenant`, empty `subject_id`), a service account by its ID, or a key by its
  key ID (a virtual key) or by the ID of its subject mapping (a caller with a token), a metric
  (`requests_per_minute`, `tokens_per_minute` or `concurrent_requests`) and a `limit_value` from 1 to
  1,000,000,000,000. The combination of tenant, subject and metric is unique. Migration 0009 had no
  foreign key to the subject; migration 0011 replaced the names by identifiers with foreign keys
  (section 16).
- The table of the platform's ceilings (replaced by the ceilings by level of migration 0025 and removed by migration 0046) was global: a row without a tenant is the default ceiling of every tenant,
  a row with a tenant replaces the default of that metric for it (unique per tenant and metric, nulls
  not distinct). A tenant's session sees the defaults and its own rows; writes need the platform scope.
- Who reads and writes. **The gateway role reads both and writes neither**; it reads a tenant's rules
  with two queries inside that tenant's session. The admin role reads both and holds column-level
  `INSERT` and `DELETE`, and `UPDATE` on `limit_value` only (a rule changes its value, never its
  subject or metric). The worker role holds nothing. Rules are written through the administration API
  and the CLI (migration 0010 and [limits guide](limits.md)); nothing is seeded.
- Notifications on `pandokos_cache`: a change to `limit_rule`, or to a platform ceiling row that has a tenant, sends `limits:<tenant id>`; a change to a platform default (a row without a
  tenant) sends `limits` (for an organization's see [section 43](#43-migration-0052-whom-a-changed-ceiling-is-told-to)). The gateway's rule cache drops that tenant on `limits:<id>` and on
  `tenant:<id>`, and every tenant on `limits`; the other caches ignore both payloads. The cache
  lifetime is `cache.limits_ttl`, the bound on how long a change takes when no notification arrives.

## 15. Grants of migration 0010

Migration `0010_quotas_budgets` adds quotas and budgets to the limit rules ([limits guide](limits.md),
[ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md),
[ADR 0052](../adr/0052-administration-of-limits.md)). It runs in one transaction as the owner role.

- `limit_rule` and the table of platform ceilings gain `provider`, `model`, `currency`, `enforce` and
  `thresholds`, all with defaults (empty, empty, empty, true, no thresholds), and the unique key,
  the metric check and the value range are replaced by ones that know the nine metrics and the scope.
  The admin role gets `INSERT` on the new columns and `UPDATE` on `enforce` and `thresholds` besides
  `limit_value`; a rule's subject, scope, metric and currency still never change.
- The table `limit_event` is new: tenant-scoped (`tenant_isolation`), append-only for every role
  (update, delete and truncate are refused by triggers), with a unique key per tenant, rule, period
  start, kind and percentage. The gateway role holds `INSERT` on the listed columns, the admin role
  `SELECT`, the worker role nothing. Notifications are unchanged.
- `model` gains `default_output_tokens` (null by default); the admin role holds `INSERT` and `UPDATE`
  on it.
- Nothing is rewritten: only columns with defaults are added, so a table that already holds rows does
  not need a rewrite, `usage_record` is not touched, and the migration is quick. **It is safe to apply
  before the new binary starts**, and an old binary keeps working on the new schema: it reads rules
  with the three metrics it knows and ignores rules of metrics it does not know (it logs how many in
  one debug line), so rules written for quotas and budgets are not enforced until the new binary runs.
- The usage ledger reads for the counters (`AggregateUsageForLimits`) run on the worker role in the
  tenant's session; the gateway role still reads no usage record.

## 16. Grants of migration 0011

Migration `0011_limit_integrity` makes the limit rules reference their subject and their scope by
identifier, adds a time zone to the tenant and a state to the usage record, and adds two functions that
cross the tenant boundary ([limits guide](limits.md),
[ADR 0049](../adr/0049-limit-rules.md), [ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md),
[ADR 0052](../adr/0052-administration-of-limits.md)). It runs in one transaction as the owner role.

**What changes.**

- `limit_rule` loses `subject_id`, `provider` and `model` and gains `service_account_id`,
  `virtual_key_id`, `subject_mapping_id`, `provider_id` and `model_id` (all `uuid`, nullable);
  the table of platform ceilings gains `provider_id` and `model_id`. Composite foreign keys
  `(tenant_id, x_id)` reference the service account, the virtual key and the subject mapping of the
  rule's own tenant; `provider_id` references `provider`, and `(provider_id, model_id)` references
  `model`, which gains the unique key `model_provider_id_key`. All are `ON DELETE RESTRICT`: nothing
  cascades, because deletions are audited by the application. Checks tie the subject columns to
  `subject_kind` (`tenant`: none; `service_account`: the account; `key`: exactly one of the virtual
  key and the subject mapping) and a model to its provider. The unique key is over the typed columns and
  the metric. The admin role gets `INSERT` on the new columns and still no `UPDATE` on subject, scope,
  metric or currency. `limit_event` is unchanged and has no foreign key: it is history.
- Two triggers hold "a revoked key has no rule", since a key is never deleted and its foreign key
  never fires: `limit_rule_key_guard` refuses a rule for a revoked key, and the deferred constraint
  trigger `virtual_key_revoke_guard` fails the commit of a transaction that revokes a key and leaves a
  rule of it. The first takes a share lock of the key row before it looks at `revoked_at`, so the pair
  is race-free for every role and caller, with or without the advisory lock of the handlers: a
  revocation waits for a transaction that inserts a rule, and an insert that waited for a revocation
  sees it and is refused.
- `tenant` gains `time_zone`, `time_zone_previous` and `time_zone_effective_from`. The trigger
  `tenant_time_zone_guard` checks the shape of every change: the zone in force changes only through a
  pending change whose instant is in the future and at most 32 days away, a pending change that is
  replaced keeps its instant, and a tenant session changes nothing of its row but the zone. The policy
  `tenant_self_update` lets a tenant's own session update its row (the guard leaves it the zone);
  `tenant_time_zone_notify` sends `limits:<tenant id>` on a change. The admin role holds `INSERT` on
  `time_zone` and `UPDATE` on the three columns.
- `usage_record` gains the nullable column `limit_state` and the check
  `usage_record_limit_state_valid`, created `NOT VALID`: new rows are checked, existing rows hold NULL,
  and no partition is rewritten or scanned. The gateway role holds `INSERT` on the column.
- Two partial unique indexes, `audit_event_unlimited_traffic_key` on `(tenant_id, detail ->> 'day')`
  and `platform_audit_event_unlimited_traffic_key` on `(resource_id, detail ->> 'day')`, both for the
  action `limit.unlimited_traffic`, make that row once per tenant and day in each log.
- Five policies: `tenant_self_update`, `provider_owner_read` and `model_owner_read` (the owner role,
  for the first function below) and `platform_audit_event_unlimited_traffic_insert` and
  `..._select` (the owner role, limited to the one action, for the second).

**The two functions, and why each crosses the boundary.** Both are `SECURITY DEFINER` with a fixed
`search_path`, `REVOKE`d from `PUBLIC` and executable by one role.

- `delete_platform_issuer_limit_rules(issuer, tenants, actor ID, actor name, key ID, request ID)`,
  executable by the admin role (dropped by migration 0045, section 37). Deleting a platform-level issuer cascaded to the subject mappings of
  its tenants, and a mapping that a rule names cannot go. The platform session sees neither the
  tenants' rules nor their audit logs, so the function refuses a session outside the platform scope,
  goes tenant by tenant in a fixed order as that tenant's session, skips a tenant that has no mapping
  of the issuer (no lock, nothing touched, so the caller may name every tenant), takes the lock of the
  others' rules,
  deletes the rules of that issuer's mappings, writes one `limit.delete` audit row for each in the
  log of the tenant (`cause` `platform_issuer_deleted`, actor type `platform`), restores the caller's
  tenant setting and returns the number. It can delete nothing but rules of mappings of the issuer it
  is given.
- `record_unlimited_traffic(day, time zone, provider, model, request ID)`, executable by the gateway
  role, which holds no privilege on either audit log. It writes the row `limit.unlimited_traffic` in
  the tenant's log (the tenant of the session) and in the platform's, `ON CONFLICT DO NOTHING` on the
  two indexes above, with fixed columns (actor type `platform`, actor name `gateway`), after checking
  every argument; the day must lie within two days of the database's date.

**Locks and duration.** The migration takes `ACCESS EXCLUSIVE` locks on the two rule tables,
`service_account`, `virtual_key`, `subject_mapping`, `provider`, `model` and the two audit logs, and on
`tenant` and `usage_record`, for the length of the transaction. The rule tables are small (at most 5,000
rules per tenant); the two audit indexes scan the audit logs once, which is the only step that grows
with the installation. To read and write the rows of every tenant, the data migration lifts forced
row-level security on the nine tables it touches and puts it back before the transaction ends; the
row triggers of the two rule tables are off meanwhile, so `updated_at` keeps its value. A failure
rolls everything back to the schema of 0010.

**What happens to existing rules.** Names become identifiers by what they designate now, which is what
the rule matched until now. A rule whose subject is gone, whose key is revoked, or whose provider or
model names nothing matched no request: it is deleted, and one audit row keeps every field. Tenant rules
write `limit.delete` in the tenant's log, ceilings write `platform_limit.delete` in the platform log; the
actor name is `migration 0011` and `detail.cause` is `migration_subject_missing`,
`migration_key_revoked` or `migration_scope_missing`. To list what the migration deleted of a tenant:

```sql
SELECT occurred_at, resource_id, detail FROM pandokos.audit_event
 WHERE action = 'limit.delete' AND actor_name = 'migration 0011';   -- in a tenant session
```

(ceilings: the same on `pandokos.platform_audit_event` with `action = 'platform_limit.delete'`, in the
platform scope). No rule is lost silently and none makes the migration fail.

**Upgrade: stop, migrate, start.** The migration is **not compatible with the binary of sprint 5.2**.
Stop every instance, run `pandokos migrate`, start the new binary. An old binary that is still running
turns not ready, because the ledger of migrations no longer matches, and a request it still takes is
refused with 503: its rule query names columns that are gone, so it fails closed and enforces nothing
wrongly. A new binary against the schema of 0010 does not start. The migration changes nothing that was
enforced. There is no down migration; to go back, restore the database from a backup taken before.

## 17. Grants of migration 0012

Migration `0012_tenant_price_lists` adds the price lists of a tenant and its active currency, makes the
limit rules one per currency, and records the source of a price in the usage ledger
([catalogue guide](catalogue.md), section 7, [limits guide](limits.md), section 5,
[ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md),
[ADR 0054](../adr/0054-usage-data-is-the-tenants.md)). It runs in one transaction as the owner role, and
changes no existing row and lifts no row-level security.

**What changes.**

- Two tenant-scoped tables, `tenant_price_version` (a version of one model in one currency: `kind`
  `price` or `end`, `valid_from`, `note`) and `tenant_price_rate` (its rates per category and
  threshold). Both have forced row-level security with the one policy `tenant_isolation`. **No policy
  shows a row of either to the platform scope**, and the platform's operations never open a tenant's
  session to read them: only the tenant reads and writes its prices. The gateway and the admin role
  read both tables; the admin role inserts versions and rates (by column) and deletes versions; nobody
  updates; **the worker holds nothing on them**, because counters are rebuilt from recorded costs, not
  from prices.
- Triggers: `tenant_price_version_guard` holds for every role, the owner included: a version never
  starts before `now()`, is never updated, and is deleted only before it starts; the deferred
  constraint triggers `tenant_price_version_shape` and `tenant_price_rate_shape` check at commit that a
  `price` has a base rate for every category it prices and an `end` has none; rates are immutable and
  no table can be truncated; a version inserted or deleted sends `catalog:<tenant id>`.
  `tenant_price_version_model_fkey` references `model` with `ON DELETE RESTRICT`: a model that a tenant
  priced cannot be deleted (409 `invalid_state`, field `tenant_prices`, which says only that some
  tenant priced it); retire it instead.
- `tenant` gains `active_currency`, `active_currency_previous` (`''` or three capital letters) and
  `active_currency_effective_from`, with the same shape as the time zone columns. The trigger
  `tenant_active_currency_guard` holds for every role: **only a session of the tenant itself changes
  them**, the currency in force changes only through a pending change whose instant is in the future
  and at most 32 days away, and a pending change that is replaced keeps its instant. `''` is the
  default of the installation, `pricing.default_currency`. `tenant_active_currency_notify` sends
  `catalog:<tenant id>` and `limits:<tenant id>`. The admin role holds `UPDATE` on the three columns
  (the policy `tenant_self_update` of migration 0011 limits it to the tenant's own row).
- `limit_rule` and the table of platform ceilings: the unique key gains `currency` (`''` for count metrics, so
  nothing changes for them): one rule per subject, scope, metric and currency. The indexes are rebuilt.
- `usage_record` gains the nullable `price_source` (`catalogue` or `tenant`) and the check
  `usage_record_price_source_valid`, created `NOT VALID`: new rows are checked, existing rows hold
  NULL, and no partition is rewritten or scanned. The gateway role holds `INSERT` on the column. The
  ledger has no foreign key to a version.
- Four trigger functions are added (`tenant_active_currency_guard`, `notify_tenant_currency`,
  `tenant_price_version_guard` and `tenant_price_shape`); none is `SECURITY DEFINER`, they run with the
  rights of the session that writes and read nothing of another tenant: nothing that crosses the tenant
  boundary is new.

**Locks and duration.** `ACCESS EXCLUSIVE` on `tenant`, the two rule tables and `usage_record` for
the length of the transaction. Three columns with a constant default are added to `tenant` (no
rewrite); the rule tables are small (at most 5,000 rules per tenant); no partition is touched. A
failure rolls everything back to the schema of 0011.

**Upgrade: stop, migrate, start.** The schema holds nothing that the binary of sprint 5.3 would
misread (every tenant has the default currency), but that binary no longer serves: it turns not ready
because the ledger of migrations is not its own. A new binary against the schema of 0011 does not
start. There is no down migration; to go back, restore a backup taken before.

**What changes in behaviour for an installation at the upgrade.**

1. **Cost budgets and platform cost ceilings apply only in the tenant's active currency**, which is
   `pricing.default_currency` (`USD` unless you set it) for every tenant at the upgrade. An
   installation whose prices and budgets are in another currency sets the key **before** starting the
   new binary; otherwise its budgets are inactive until each tenant changes its currency (which takes
   effect at the start of the next month of the tenant's zone, [limits guide](limits.md), section 5).
2. **A catalogue price in another currency than the tenant's active currency no longer prices the
   tenant's requests**, and a budget in another currency no longer refuses with `no_price`: it is
   inactive. A model whose only catalogue price is an override in another currency has an unknown
   cost for a tenant in the default currency, and `no_price` for a tenant with an active budget
   (`limits.on_unknown_price`).
3. **The request log and the spans lose every field of the tenant**: identifiers of the tenant and
   the caller, model, credential, sizes, usage, cost, currency and limit rules; the spans keep only
   the attributes the OpenTelemetry conventions make Required, and the ledger writer no longer logs
   rows ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md),
   [telemetry guide](telemetry.md)). No setting brings them back. The troubleshooting of
   `no_price` therefore moves from the operator's log to the tenant's tools (the capability check,
   `active` in `limit list`, `listTenantModels`, [limits guide](limits.md), section 15).

## 18. Grants of migration 0013

Migration `0013_users_sessions` adds people, sessions and idempotency keys
([sign-in guide](sign-in.md), [data model](../architecture/data-model.md),
[ADR 0056](../adr/0056-users-memberships-and-sessions-as-principals.md),
[ADR 0057](../adr/0057-local-accounts-and-sessions-formats-and-numbers.md),
[ADR 0059](../adr/0059-idempotency-keys.md)). It runs in one transaction as the owner role, changes no
existing row and lifts no row-level security. **The gateway and worker roles receive no privilege on any
table or function of this migration**, in any session (IAM-22 as a property of the database).

**What changes.**

- Nine global tables with forced row-level security and explicit policies, all granted to the admin role
  only, by column where a column never changes: `app_user` (the platform scope sees and writes every
  user; a tenant's session sees the users it manages and its members and writes the former),
  `local_account`, `user_identity`, `user_session`, `platform_role_assignment`, `signin_throttle`,
  `oidc_login` and `idempotency_key` (platform scope, or the scope that a row names), and
  `membership_directory` with no grant to any runtime role (read through `user_tenants`).
- Two tenant-scoped tables, `membership` and `membership_role`, with the one policy `tenant_isolation`;
  the admin role reads, inserts and deletes them (and updates the `source` of a membership); nothing
  else touches them.
- Four definer functions: `user_tenants` (the tenants of one user, platform scope only) and three trigger
  functions that keep the managing rule, the directory and the role rules
  (`membership_guard`, `membership_directory_sync`, `platform_role_assignment_guard`).
- The admin role may `EXECUTE` `issuer_lookup` and the tenant lookup of a platform issuer (both dropped by
  migration 0045) for tokens on the administration listener.
- The check constraint of the audit tables accepts the actor type `host`.

**Locks and duration.** New tables and constraints only; the audit constraint is the one statement that
touches an existing table, on tables of the audit log that are small relative to the ledger. A failure rolls
everything back to the schema of 0012.

**Upgrade: stop, migrate, start.** An earlier binary does not start against the new schema, and a new
binary does not start against the schema of 0012. There is no down migration; to go back, restore a backup
taken before. After the upgrade `serve` warns while local accounts are on and no active user holds a
platform role: run `pandokos init --admin-username NAME` (an existing installation keeps its keys) or link
a person through the identity provider.

**What the administration role does at run time.** It purges expired sessions, throttle rows, sign-in
transactions and idempotency keys every five minutes. The worker is not involved.

## 19. Grants of migration 0014

Migration `0014_roles_support` adds custom roles, support actions and the role `owner`
([roles guide](roles.md), [data model](../architecture/data-model.md),
[ADR 0060](../adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md),
[ADR 0061](../adr/0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)). It runs in
one transaction as the owner role. **The worker role receives no privilege on anything of this
migration**, and no function of it is `SECURITY DEFINER`.

**What changes.**

- `tenant_role`, a tenant-scoped table with the one policy `tenant_isolation`: the name, description,
  sorted permissions and state of a tenant's custom role. The admin role reads, inserts (name,
  description, permissions), updates (description, permissions, state) and deletes; the **gateway role
  receives `SELECT` and nothing else**, because it reads the permissions of the custom roles of a key's
  service account in the statement that already reads its roles. Checks refuse the name of a built-in
  role and the prefixes `platform-` and `pandokos-`; a trigger refuses to rename a role or delete one
  that a service account or a member holds; another sends the tenant's cache notification on every
  change (ADR 0030).
- `support_action`, a global table with three policies (the platform scope sees and writes every row; a
  tenant's session reads the rows of its tenant and may end them). One open action per actor and tenant
  (a unique index); a row changes once, when it is closed; it is never deleted before tenant deletion.
  Granted to the admin role only.
- `audit_event` gains the nullable column `support_action_id` (no row is rewritten; the admin role may
  insert it). The audit log is still append-only.
- Two indexes on `role_assignment` and `membership_role` by (tenant, role), for the check that a role is
  unused.

**The owner step.** Until this migration `tenant-admin` held every tenant permission. The migration adds
the role `owner` to every service account and every member that holds `tenant-admin` by an
administrator's hand (they keep `tenant-admin`), so that every tenant has an owner and nobody holds
less. Rows that group rules wrote (source `idp`) are left to the rules. To do it the migration lifts
`FORCE ROW LEVEL SECURITY` on `role_assignment` and `membership_role`, as migration 0011 does, and forces
it again before it ends.

**Locks and duration.** New tables, two indexes and one nullable column; the inserts of the owner step
are proportional to the number of administrators. A failure rolls everything back to the schema of 0013.

**Upgrade: stop, migrate, start.** An earlier binary does not start against the new schema and a new
binary does not start against the schema of 0013. There is no down migration; restore a backup taken
before to go back. **Contract changes of v0.2 that the upgrade brings** (also in the release notes of
v0.2.0 and in the [roles guide](roles.md#10-what-changes-for-an-installation-of-v01)): a required reason
on `suspendTenant` and `reactivateTenant`; the time zone and the active currency are set with
`tenant_setting:write`, so keys scoped to `limit:write` or `price_list:write` lose the two settings; the
first service account of a tenant is `owner`.

## 20. Grants of migration 0015

Migration `0015_reports_audit` adds the hash chain of the two audit logs, the usage rollup, retention and
the metadata keys a tenant accepts ([audit guide](audit.md), [usage guide](usage.md),
[ADR 0064](../adr/0064-usage-rollup-reports-and-exports.md),
[ADR 0065](../adr/0065-the-audit-hash-chain-reading-and-retention.md)). It runs in one transaction as the
owner role. It adds no role. Its file is immutable once released; a fix is a later migration.

**What changes.**

- **The chain.** `audit_event` and `platform_audit_event` gain `seq`, `prev_hash` and `hash`; two heads,
  `audit_chain` (tenant-scoped, forced row-level security, one row per tenant) and `platform_audit_chain`
  (one row), are read by the admin role and written only by the sealing triggers. A `BEFORE INSERT`
  trigger on each log (`audit_seal_tenant`, `audit_seal_platform`, `SECURITY DEFINER`, replacing
  `audit_stamp`) numbers and hashes every row under a lock of the head. Three functions define the hash,
  `audit_field`, `audit_canonical` and `audit_row_hash`, and exist in this migration only.
  **Every existing audit row is sealed once**, chain by chain in the order of its time and ID: the
  migration lifts forced row-level security and the append-only triggers on the audit tables for that
  step and restores them before it ends. The function `record_unlimited_traffic` (the gateway's) is
  replaced: it inserts in a subtransaction and treats a unique violation as "already written", same
  signature and same answer.
- **Reading.** The admin role holds `SELECT` on `audit_event` (under the tenant's policy) and on
  `platform_audit_event` (under the platform scope).
- **Retention.** `append_only` lets a `DELETE` through when the setting `pandokos.retention` is `on`.
  Two functions are the only code that sets it, around their own `DELETE`:
  `tenant_retention(usage_months, audit_months)` (in a tenant's session) and
  `platform_retention(usage_months, audit_months)` (in platform scope), both `SECURITY DEFINER`, both
  granted `EXECUTE` to the **worker role** and to no other. They take no name and no date from the
  caller, check their arguments (0, or 2 to 120 months of usage, or 1 to 1200 months of audit), drop or
  delete only what lies before the cut, move the anchor, and write `usage.retention` and
  `audit.retention` in the log they touch. No runtime role holds `DELETE` on an append-only table, so for
  them the setting changes nothing; `UPDATE` and `TRUNCATE` stay refused for everybody. `grep -rn
  pandokos.retention internal/kernel/store/migrations/sql/` finds this migration only.
- **The rollup.** `usage_rollup` and `usage_rollup_state`, tenant-scoped with forced row-level security
  and the canonical policy. The worker may read, insert, update and delete the rollup and read, insert
  (`tenant_id`, `watermark`) and update (`watermark`, `updated_at`) its state; the admin role reads both.
  They are derived and can be rebuilt, so they are not append-only. The gateway has no grant on them.
- **The index.** `usage_record_recorded_idx` on `(tenant_id, recorded_at)`, on the partitioned ledger.
- **Metadata keys.** `metadata_key_policy`, tenant-scoped with the canonical policy, a unique row per
  tenant; the gateway and admin roles read it, the admin role inserts the keys, updates them and deletes
  the row. A change notifies the gateways' catalogue cache.

**Locks and duration.** The sealing of existing rows reads and updates every audit row once: it is
proportional to the audit log, which is small next to the ledger. The statement that builds the index
takes a lock that blocks writes to the ledger for as long as it runs; on a large ledger read the next
section first. A failure rolls everything back to the schema of 0014. There is no down migration; to go
back restore a backup taken before.

**Upgrade: stop, migrate, start.** An earlier binary does not start against the new schema, and a new
binary does not start against the schema of 0014.

### The index of migration 0015 on a large ledger

`CREATE INDEX` on a partitioned table builds one index per partition inside the migration's transaction,
and every build blocks writes to its partition. On a ledger of tens of millions of records that can last
minutes during which the gateway cannot record usage. To avoid the pause, **build the indexes beforehand**
without blocking writes, while the old binary still runs, as the **database owner role**, one statement
per partition (outside a transaction block, one at a time):

```sql
-- once for each partition that exists: the monthly ones and the default partition
CREATE INDEX CONCURRENTLY usage_record_y2026m10_tenant_id_recorded_at_idx
    ON pandokos.usage_record_y2026m10 (tenant_id, recorded_at);
CREATE INDEX CONCURRENTLY usage_record_y2026m11_tenant_id_recorded_at_idx
    ON pandokos.usage_record_y2026m11 (tenant_id, recorded_at);
-- ... every month up to the newest partition, then
CREATE INDEX CONCURRENTLY usage_record_default_tenant_id_recorded_at_idx
    ON pandokos.usage_record_default (tenant_id, recorded_at);
```

(the name of a partition is `usage_record_yYYYYmMM`; list them with `\d+ pandokos.usage_record`).
Then run `pandokos migrate`: when it creates the index of the parent table, PostgreSQL **attaches** the
existing index of each partition that has the same definition instead of building it, so the statement
is fast. A failed `CONCURRENTLY` build leaves an invalid index: drop it (`DROP INDEX`) and build it again.
Partitions that the worker creates later get their index from the parent. The index serves the rollup; the
reports and the limit counters are correct without it, only slower.

**Manual inserts into the ledger are not supported.** The rollup counts a record when its `recorded_at`
passes the watermark; a record put in by hand with a `recorded_at` behind it is not counted by the rollup.

## 21. Grants of migration 0016

Migration `0016_tenant_deletion_kek_rotation` adds the states of the key-encryption key versions, the
deletion of tenants and the retention of the records a deletion keeps ([deletion guide](tenant-deletion.md),
[vault guide](vault.md), [ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md),
[ADR 0068](../adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)). It runs in one
transaction as the owner role and adds no role. Its file is immutable once released; a fix is a later
migration.

**What changes.**

- **Key versions.** `kek_version` gains `state` (`active`, `retiring`, `retired`), `activated_at` and
  `retired_at`, and a unique index that allows one `active` row. The version registered last becomes
  `active` and any other `retiring`. The admin role **loses `INSERT`** on `kek_version`: a version is
  registered by `kek_activate(version, provider)`, which only the admin role may execute, in platform
  scope, and which writes `kek.activate` in the platform log. `kek_retire()` (the worker role only)
  retires every `retiring` version that no data key is wrapped by, and writes `kek.retire`. They are the
  only code that writes `kek_version`. A trigger on `tenant_data_key` refuses a data key, and a re-wrap,
  under any version but the active one. The worker role gains `SELECT` on `tenant_data_key` and `UPDATE
  (kek_version, wrapped_key)`, in the session of the tenant only.
- **A closed tenant takes no row.** `tenant_closed` (global, forced row-level security; identifiers
  only) holds the tenants whose deletion started. The 21 tenant-scoped tables and `idempotency_key` carry
  a statement trigger `<table>_tenant_open`, and the five global tables that name a tenant in a row
  written in platform scope (`app_user`, `model_tenant_grant`, `support_action`, and two tables that 0045 and 0046 removed) a row trigger of the same name. A row passes only when the
  statement runs as the owner under `pandokos.erasure = on`, that is, inside a function of this
  migration; the refusal is `restrict_violation` with the constraint name `tenant_open`. The cost on the
  ledger's insert path is one primary-key lookup per statement, one per batch of the writer.
- **The deletion.** `tenant_deletion` (global, forced row-level security, one row per tenant). The admin
  role reads every column but the salt of the pseudonyms and the cursor of the ledger, inserts the
  request columns (only as `scheduled`, only for a suspended tenant) and deletes a `scheduled` row; the
  worker role reads seven columns (`tenant_id`, `state`, `step`, `request_id`, `not_before`,
  `started_at`, `kek_versions`) in platform scope. A trigger on `tenant` (`tenant_deletion_holds`)
  refuses to reactivate a tenant whose deletion is requested.
- **The erasure functions.** `tenant_erasure_step(batch)` is `SECURITY DEFINER`, executable by the
  **worker role** only, and works for the tenant of the session and only when a deletion was requested.
  It calls `tenant_erasure_state`, `tenant_erasure_access`, `tenant_erasure_secrets`,
  `tenant_erasure_configuration`, `tenant_erasure_usage`, `tenant_erasure_audit`, `tenant_residue`,
  `pseudonym` and `jsonb_counts_add`, which only the owner may call. For the global tables of the list
  the owner has one policy each, limited to the rows of the tenant of the session under
  `pandokos.erasure`; the owner still sees no tenant outside those functions.
  `deleted_tenant_retention(usage_months, audit_months)` (worker role, session of a deleted tenant)
  applies the retention of the installation to the records a deletion keeps.
- **One mechanism for the append-only tables.** `append_only` admits a `DELETE` under
  `pandokos.retention = on` (0015) and now an `UPDATE` under `pandokos.erasure = on`; the guard on a
  started price version lets a version go under `pandokos.retention`. Only functions of migrations
  0015 and 0016 set the two settings (`grep -rn pandokos.erasure internal/kernel/store/migrations/sql/` finds
  0016 only); no runtime role holds `UPDATE` or `DELETE` on an append-only table. `TRUNCATE` stays
  refused for everybody.

**Locks and duration.** The migration creates two small tables, adds columns to `kek_version` and
creates the triggers; it does not read the ledger. The triggers take effect for every insert at once.

**The two rules for a database administrator.** Do not hold a transaction open against a tenant for
longer than the bounds of the product allow: a transaction that began before a tenant was closed and
commits after its deletion completed leaves a row behind (the completion waits two minutes and counts what
is left, [deletion guide](tenant-deletion.md)). And never insert a row for a closed tenant by hand: the
guards exist to refuse it.

**Upgrade: stop, migrate, start. Migration 0016 is not compatible with earlier binaries**, like 0011 to
0015. A binary of release 0.1 or of sprint 6.2 refuses the schema, and one that did start could not
create a first data key, since the admin role no longer holds `INSERT` on `kek_version`. The new binary
registers the key it starts with as the active version (`kek_activation: activated` in `vault ready` on a
database that had none, `unchanged` on one whose last registered version it holds).

## 22. Migration 0019: cells

Migration `0019` (sprint 8.3) declares `compatible-from 18`. It adds:

- **Functions.** `cell_other_tenants(pin)` (the count a pinned cell asked at start and every minute before the pin to
  an organization; dropped by migration 0045) and `ensure_usage_partitions_range` (the import of a moved tenant creates the monthly partitions
  its rows need).
- Two tables and the functions around them for client certificates used as a credential. Sprint 8.4 removed that
  feature ([ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)) and migration
  `0020` drops them (section 23). No release was built for schema 19.

No runtime role gains a grant, a policy or a setting for the move of a tenant, and none for the pin. The **transfer
user** of [`pandokos organization-move`](organization-move.md) is created by you, not by a migration: a login that is a member of
`pandokos_owner` with `BYPASSRLS`, and `GRANT SET ON PARAMETER session_replication_role` to it, for the length of a move.
Privilege roles are cluster-wide: a role created for a move in one cell's cluster exists for every database of the
cluster, so create it with a name of its own and drop it (the `REVOKE` first) when the move is over. Two cells in one
PostgreSQL cluster also share `pandokos_gateway`, `pandokos_admin`, `pandokos_worker` and `pandokos_owner`
([cells guide](cells.md#4-how-a-silo-gets-its-organization)).

## 23. Migration 0020: certificate-bound tokens

Migration `0020` (sprint 8.4) declares `compatible-from 20`: it is **not additive**, because it drops what `0019` created,
so only binaries that embed it run on it. That costs nothing: no released binary was built for schema 18 or 19 (v0.3.0
cannot roll onto any newer schema, so no upgrade path loses anything), and the tables it drops were empty in every
installation that never ran a development build. It:

- **Drops** the two tables of client certificates used as a credential and the five functions around them, and replaces
  the two functions of the erasure of a tenant (`tenant_residue`, `tenant_erasure_access`) with the bodies they had
  before, so that the erasure no longer names the tables.
- **Adds to the registrations of tenants' issuers (removed by 0045) and to `platform_issuer`** the two members of certificate-bound tokens:
  `require_certificate_binding` (boolean, default false) and `client_certificate_authorities` (text, the PEM bundle of
  the certificate authorities whose client certificates a token's certificate must chain to, empty by default). Table
  constraints hold that the bundle is at most 65536 bytes and made of certificate blocks only, and that a registration
  that requires binding has at least one authority. The admin role gets `INSERT` and `UPDATE` on the two columns; the
  gateway role reads them with the rest of the row. No new table, policy, trigger or setting.
- **Adds to `usage_record`** the nullable boolean `certificate_bound` (`true` or `false` for a request authenticated by a
  token, `NULL` otherwise); the gateway role may insert it. Rollups and reports do not read it.

See the [certificate-bound tokens guide](certificate-bound-tokens.md).

## 24. Migration 0021: organizations

Migration `0021` (sprint 13.1) declares `compatible-from 20`: binaries built for schema 20 (v0.4) keep working on it, so
the upgrade rolls ([upgrade guide](upgrade.md#the-upgrade-to-v05-organizations)). It touches no existing table but
`idempotency_key` (a nullable `organization_id` and a policy). It adds:

- the scope: `organization_scope()` and `current_organization_id()` (the setting `app.scope = 'organization'` with
  `app.organization_id`), a transaction being never platform and organization at once;
- the tables `organization` (never deleted; the name is unique among rows not `deleted`), `organization_tenant` (the link
  of a tenant to its organization, immutable and never deleted), `organization_audit_event` and `organization_audit_chain`
  (append-only, sealed by the database), `organization_key` (administrator and other keys, `^o[a-z2-7]{16}$`),
  `organization_kek` (the wrapped key-encryption keys of organizations, with no organization policy: read and written by
  the administration and worker roles only) and `upgrade_completed`;
- the functions through which an organization writes the row of a tenant (there is no organization policy on `tenant`
  or on any tenant table), those through which the platform changes the state of an organization and erases it, the
  adoption function, `upgrade_complete`, and the replaced guard of `tenant_data_key`, which for the organization form
  requires the active version of the tenant's own organization.

The migration adopts every existing tenant (an organization with its name, `max_tenants = 1`). It widens the check on
`tenant_deletion.requested_by_type` to a superset (replacing it in one statement, allowed by ADR 0082 as amended). The
gateway role gets read access to the link and to the tenant's own organization key row (through a function), the
administration and worker roles the grants on the new tables as listed in the migration, and no runtime role may write
`upgrade_completed` except through its function. `pandokos migrate` records the upgrade as complete when it creates the
schema from nothing.

## 25. Migrations 0023 to 0025: governance

Sprint 13.3 adds one migration to the kernel and two to the gateway, all `compatible-from 20`: binaries built for schema 20 keep
working and the upgrade rolls ([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md),
[ADR 0093](../adr/0093-usage-totals-by-level.md), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)). The gateway's constraint-trigger
migration of sprint 13.2 is `0024_limit_identity` (it was `0023` before the release; nothing above 0020 was released), and the probe module's is `0026`.

**`0023_organization_events` (kernel).**

- Tables `organization_outbox_stream`, `organization_outbox_event` (append-only for every role, the owner included, and no
  truncate) and `organization_event_webhook`, all under the policy `organization_isolation`. The admin role cannot read the sealed
  secret columns of the webhook; a guard keeps the replaced secret as the previous one.
- Writers of the log: `organization_outbox_append` (a row with `seq` NULL, in the writer's transaction), `organization_tenant_outbox`
  (trigger on the link of a tenant to its organization), `organization_tenant_event` (called by `tenant_guard`, which is replaced:
  same signature, body verbatim plus one call; it refuses a call that does not come from a trigger), `tenant_deletion_outbox` and
  `limit_event_outbox` (replaced to write the organization's events) and `organization_limit_event_append` (the one function the
  gateway's migration calls to record a ceiling of level `platform`).
- The sequencer `organization_outbox_sequence()`, the retention `organization_outbox_retention(before)` and `organization_webhooks_due(n)`
  (platform scope; returns organization identifiers only).
- **The functions a module may call** instead of naming a table of the kernel: `organization_of_tenant`, `organization_tenant_links`,
  `organization_state`, `upgrade_is_complete`, `tenant_is_closed`, `tenant_organization_id` (invoker, over
  the policy `organization_tenant_self`), `tenant_organization()` (definer: the tenant reads its organization's id, names and billing
  currency, and nothing else), `organization_known` and `organization_session_kek`. `organization_erase` and `organization_kek_retire` are
  replaced: the erasure deletes the webhook and the log before the keys, and a key version that still seals a webhook secret is not retired.

**`0024_limit_identity` (gateway)** is the migration of sprint 13.2, renumbered.

**`0025_governance` (gateway).**

- Tables: the state of the conversion (one row, removed by 0046), `model_organization_grant`,
  `platform_organization_limit`, `organization_limit_setting` (the time zone of the organization's counters) and `organization_limit_rule`.
  Each organization-scoped table has `organization_isolation`; no policy of a tenant-scoped or global table names the organization
  scope, and the tenant reads the ceilings that apply to it through `tenant_organization_id()`. `model_tenant_grant` remains the table the gateway reads for a tenant's grants; the
  old table of platform ceilings stayed for v0.4.1 binaries until migration 0046.
- The conversion (dropped by 0046): `governance_wanted`, `governance_convert()` (the mirror before completion, the last mirror at completion; idempotent) and
  `governance_purge()` (the rows of deleted organizations), with triggers that keep the invariant "a tenant grant implies an
  organization grant".
- Writes of an organization on its tenants and of the platform on organizations go through definer functions that start by turning the
  erasure and retention settings off, have a fixed search path, are executable by no one but the roles that need them and check that the
  organization owns the tenant: `organization_grant_set`, `platform_grant_revoke`, `organization_tenant_grants`,
  `organization_limit_rule_guard` (a trigger that refuses a row whose tenant is not the organization's).
- **Totals and counters.** `tenant_usage_totals`, `organization_usage_report` and `platform_usage_report` return sums from `usage_rollup` only: no
  principal, key or request, and the platform's function returns no tenant row or column (decision 2 of ADR 0093). The ledger of an
  organization's counters is `organization_usage_for_limits(from, live_from, to)`, the sum over the organization's tenants by minute,
  provider, model and currency; it needs an organization session and is executable by the **worker** (to load counters) and by the
  **admin role** (so that `getCapability` evaluates the platform's ceilings against the organization's sum). `tenant_usage_for_limits`
  is the tenant's own. `organization_ceiling_event` writes the event of a ceiling of level `platform` once for each rule, period, kind and percent.
- The check on `limit_event.rule_level` gains `organization` (a superset).

A repository test (T-R144) keeps every function of a module's migration from naming a table of the kernel, and (T-R146) the owners of the
eight tables.

## 26. Migrations 0028 to 0030: connections, a reserved role name and the record of calls

All declare `compatible-from 27`. **`0028_connections` (`credential-broker`)** adds three tenant-scoped tables with
forced row-level security ([ADR 0098](../adr/0098-connections-of-the-credential-broker.md)):

| Role | `connection` | `connection_credential` | `connection_service_account` |
|---|---|---|---|
| `pandokos_admin` | `SELECT`; `INSERT` and `UPDATE` of the listed columns; `DELETE` | `SELECT` of every column **but `sealed`**; `INSERT`; `DELETE` | `SELECT`, `INSERT`, `DELETE` |
| `pandokos_gateway` | `SELECT` | `SELECT` | `SELECT` |
| `pandokos_worker` | `SELECT`, `DELETE` (the deletion of a tenant) | none | none |

A trigger refuses a change of `base_url`, `private`, `scheme`, `header_name` or `username` while a credential exists
(`connection_credential_bound`), and any change of `name`.
The insert of a credential locks its connection, and is refused with a serialization failure (`40001`) when the
destination changed while it waited; the administration API locks first and never meets it. The import of a move
does not fire these triggers.

**`0029_role_names` (kernel)** adds `connection-user` to the names a custom role may not have
(`tenant_role_name_not_builtin`), `NOT VALID`: a row that already has the name stays until `pandokos upgrade complete`
refuses it ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)).

**`0030_connection_calls` (`credential-broker`)** adds the table `connection_call`, one row for each brokered call,
written before the credential is used ([ADR 0099](../adr/0099-the-brokered-call.md)): `tenant_id`, `id`,
`started_at`, `request_id`, `connection_id`, `connection_name`, `actor_id`, `actor_name`, `key_id`, `method`. It has
forced row-level security, an index on `(tenant_id, request_id)` and no foreign key to the connection, which its rows
outlive. `pandokos_gateway` may `INSERT` its own columns and nothing else, not even read; `pandokos_admin` has
`SELECT`; `pandokos_worker` has `SELECT` and `DELETE` (the deletion of a tenant); nobody updates. It grows by one row
per call and has no retention yet.

The same migration puts the existing trigger function `pandokos.notify_vault()` on `connection`,
`connection_credential` and `connection_service_account`: a change sends `vault:<tenant>` on the channel
`pandokos_cache`, and every instance forgets what it cached of that tenant.

## 27. Migrations 0031 and 0032: event types and renewing credentials

Both declare `compatible-from 27`; the schema is 32.

**`0031_event_types` (kernel)** replaces the check of `event_destination.event_types`, which listed three names, by a
check of their form (`io.pandokos.<name>.<name>.v<n>`) and of their number (at most 16). Which types exist is checked
by the administration against the declarations of the modules.

**`0032_renewing_credentials` (`credential-broker`)** ([ADR 0100](../adr/0100-credentials-that-renew-themselves.md)):

- `connection` gains `token_url`, `client_id`, `client_auth`, `scopes` and `settings_version`, and the scheme
  `oauth2_client_credentials`. `settings_version` grows, in the trigger that guards the row, at every change of what a
  token is obtained for; no role writes it. The guard of the client secret now covers the token address and the client.
- `connection_grant`, tenant-scoped with forced row-level security, one row per connection: the sealed access token,
  its times and scopes, the record of a failure and the lease of a renewal. `pandokos_gateway` has `SELECT`, `INSERT`,
  `UPDATE` and `DELETE`; `pandokos_admin` has `SELECT` of every column **but `access_sealed`**, `UPDATE` of the failure
  columns and `DELETE`; `pandokos_worker` has nothing (the rows go with their connection).
- A change of `settings_version` deletes the grant; a deleted grant sends `vault:<tenant>`.
- The definer function `connection_grant_event` writes the event `renewal_failed` in the tenant's log.

## 28. Migrations 0033 and 0034: secrets of organizations, OAuth applications and consents

Both declare `compatible-from 27`; the schema is 34.

**`0033_organization_secrets` (kernel)** ([ADR 0100](../adr/0100-credentials-that-renew-themselves.md)) adds
`organization_secret` (`organization_id`, `id`, `purpose`, the sealed value and its key version), organization-scoped
with forced row-level security: `pandokos_admin` writes it and cannot select `sealed`; `pandokos_worker` seals it
again; `pandokos_gateway` has nothing on the table and reads one record of its tenant's organization through the
definer function `tenant_organization_secret`. `organization_kek_retire` and `organization_erase` are replaced to name
it.

**`0034_oauth_applications` (`credential-broker`)**:

- `organization_oauth_application`, organization-scoped; its `version` grows, in the trigger that guards the row, at
  every change of the addresses, the client identifier or the scopes, and no role writes it. It is deleted with its
  record of `organization_secret`; the foreign key of `connection` refuses that while a connection names it.
- `connection` gains `application_id` and the scheme `oauth2_authorization_code`; `base_url` is null for it, and only for
  it. A connection can name an application of its tenant's organization only.
- `connection_grant` gains `application_version`, `refresh_id`, `refresh_sealed` (not selectable by `pandokos_admin`)
  and `consented_at`, and the failures `invalid_grant` and `expired`.
- `connection_consent` (one started consent per connection, the state hashed, the verifier sealed and not selectable by
  `pandokos_admin`) and `connection_revocation` (revoked tokens still to be told to the service), tenant-scoped with
  forced row-level security. A tenant session reads applications only through `tenant_oauth_applications` and
  `tenant_oauth_application`. The gateway role selects and deletes a started consent in its tenant's session.
- `organization_oauth_application.secret_version` grows with each write of the client secret; what a request made with an
  earlier secret learned is not recorded.
- Definer functions: `connection_consent_record`, `connection_grant_revoke`,
  `connection_revocation_take`, `connection_revocation_finish`, `oauth_application_client`, `connection_hygiene`.

## 29. Migration 0035: stops from outside, the records of calls by time and the connections of an application

`0035_connection_lifecycle` (`credential-broker`) declares `compatible-from 27`; the schema is 35
([ADR 0101](../adr/0101-records-export-and-oversight-of-connections.md)).

- `connection_call` gains an index on `(tenant_id, started_at, id)`, by which the records are read and removed.
- `connection` gains `stopped_by` (`platform` or `organization`), `stopped_reason` and `stopped_at`, all set or all
  null; a stopped connection is not enabled. `pandokos_admin` writes them.
- The definer function `organization_oauth_application_connections` lists, for the organization of the session only,
  the connections of its tenants that name one of its applications; `pandokos_admin` executes it.

## 30. Migration 0036: the functions by which an organization administers its tenants

`0036_organization_tenants` (kernel) declares `compatible-from 27`; the schema is 36. It replaces the bodies of four
functions and changes no table, no grant and no row.

- `organization_tenant_cancel_deletion` also cancels a deletion that a user of the organization requested. The request
  of a user of the platform is recorded with the same `requested_by_type` (`user`): a request is the organization's when
  `requested_by_id` is in `organization_user` for that organization, since before the request. The deletions that were
  scheduled before the migration follow the same rule.
- `organization_tenant_create` and `organization_set_state` lock the row of the organization `FOR NO KEY UPDATE` instead
  of `FOR UPDATE`, and so does the rotation of an organization's key. A writer of the organization's audit log holds the
  head of the chain and then needs `FOR KEY SHARE` on that row, by the foreign key: `FOR UPDATE` deadlocked with it.
  **A transaction that locks the row of an organization and writes its audit log uses `FOR NO KEY UPDATE`.**
- `organization_erase` is the exception: it keeps `FOR UPDATE`, to wait for whoever is adding an account or a secret to the
  organization, and never waits for the head of the chain. When another transaction holds it, the function removes nothing
  and answers `pending`; the worker tries again at its next pass.

## 31. Migration 0037: a consent whose token has no expiry

`0037_application_connections` (`credential-broker`) declares `compatible-from 27`; the schema is 37. It replaces the body of
one function, `organization_oauth_application_connections`, and changes no table, no grant and no row: a consent whose access
token has no expiry and that has no refresh token now counts as given (`consented: true`), as it does for the tenant. A
`v0.5` instance that still runs does not call it.

## 32. Migration 0038: two more methods in the record of a call

`0038_connection_call_methods` (`credential-broker`) declares `compatible-from 27`; the schema is 38. It replaces the
constraint `connection_call_method_valid` of `connection_call` with one that also admits `PROPFIND` and `REPORT`
([ADR 0099](../adr/0099-the-brokered-call.md)), and changes no row and no grant. The constraint only widens, so what an
earlier binary writes still passes. PostgreSQL checks the existing records while it holds the lock of the table; an upgrade
from `v0.5` finds the table empty.

## 33. Migrations 0039 and 0041: the vault of pseudonymization

Both declare `compatible-from 38`; after `0041` the schema is 41. They are additive: a binary of the previous release ignores the
new tables.

**`0039_role_names` (kernel)** reserves the name of the built-in role `pseudonymization-user`.

**`0041_pseudonymization` (`pseudonymization`)** adds six tables with forced row-level security
([data model](../architecture/data-model.md#the-vault-of-pseudonymization-sprint-162),
[guide](pseudonymization.md)). `pandokos_gateway` has no privilege on any of them.

- `pandokos_admin` reads and writes them, by column where a row must not change: an entry is updated only in its role,
  its alias and its date of last use; a counter only upwards, which a trigger enforces; no settings row and no counter
  is deleted by it.
- `pandokos_worker` deletes rows of all six, for the retention of unused values and the deletion of a tenant. It selects
  every column of an entry **but the sealed value**, and can update only what it needs to lock rows and to change them
  at a deletion.

**Sizes.** An entry is about 190 bytes with a short value and about 350 with its indexes. A tenant with 100,000 scopes
of 30 entries holds 3 million rows, about 1 GB. A scope row is about 170 bytes and stays after its erasure.

**Retention.** For a tenant that set `unused_retention_days`, the worker job `Pseudonymization retention` runs every
hour and deletes, scope by scope under the lock of the scope, the entries that no call used for that period: in batches
of 1,000 for a scope until fewer are due or 30 seconds of the tenant have passed. A busy scope waits for the next pass. Without the setting nothing is deleted. Only the date of last use is
written by a call that reads a value, at most once a day for each entry.

The logging settings to use with the vault are in the [guide](pseudonymization.md#13-logs-and-the-database).

## 34. Migration 0042: the policies of pseudonymization

`0042_pseudonymization_policies` (`pseudonymization`) declares `compatible-from 38`; the schema is 42. It adds two
tables with forced row-level security, one for policies and one for the bindings of service accounts
([data model](../architecture/data-model.md#the-policies-of-pseudonymization-sprint-163),
[guide](pseudonymization.md#14-policies)). `pandokos_gateway` has no privilege on either. `pandokos_worker` reads and
deletes them, for the deletion of a tenant, and cannot select the sealed content of a policy. A policy without content
is about 300 bytes; a content of 2,000 terms about 60 KB; a tenant has at most 50 policies.

## 35. Migrations 0040 and 0043: pseudonymization inside the gateway

`0040_usage_protection` (`llmgateway`) and `0043_pseudonymization_gateway` (`pseudonymization`) declare
`compatible-from 38`; the schema is 43. They only add:

- two columns of `pseudonymization_policy` with defaults (`analyse`, `scope_required`), and triggers on policies and
  bindings that notify `pandokos_cache`;
- the table `pseudonymization_exempt_day`, with forced row-level security;
- grants to `pandokos_gateway` on the policies, the bindings and the vault, with `DELETE` only of the vault's entries of kind `text`;
- two functions with the rights of their owner, executed by `pandokos_gateway` only, that write one row of the audit
  chain of the tenant of the session;
- five nullable columns of `usage_record`, which `pandokos_gateway` may insert
  ([data model](../architecture/data-model.md#pseudonymization-inside-the-gateway-sprint-164)).

Writes of policies and bindings, and the import of an organization that carries any, wait for the declared upgrade to
schema 43.

## 36. Migration 0044: the export of the text of protected calls

`0044_pseudonymization_export` (`pseudonymization`) declares `compatible-from 38`; the schema is 44. It adds four
columns to `pseudonymization_settings` (the export off by default), the table
`pseudonymization_organization_export` with forced row-level security (one destination for each organization; its
headers are a secret of the organization), and triggers that notify `pandokos_cache`. `pandokos_admin` loses the
right to select the sealed headers of a tenant, and so does `pandokos_worker`, which selects only the defaults and the
retention of the settings; `pandokos_gateway` reads them. The writes wait for the declared
upgrade to schema 44.

## 37. Migrations 0045 and 0046: the removal of what v0.5 deprecated

v1.0.0 adds migration `0045` (kernel, `0045_removal_of_v04_identity`) and migration `0046` (llm-gateway), and the
schema goes from 44 to 46 ([ADR 0108](../adr/0108-the-removal-of-what-v0-5-deprecated.md),
[upgrade guide](upgrade.md#the-upgrade-to-v100)). Each declares its own version, so the upgrade **does not roll**:
`migrate --rolling-only` exits 3.

**The check.** `0045` first locks the tables it reads against writes (it gives up after 10 s), runs the conversions that
only add (an account for each platform key that has none and, when the completion of v0.7 is recorded or the
installation is empty, the identity conversion), and then collects what is left. If anything is left it raises the error
`this installation is not ready for v1.0.0: N item(s) of v0.4 are left` (SQLSTATE `55000`, constraint name
`removal_preflight`), with one line for each item as the detail, and the whole transaction rolls back, the conversions
included. `migrate` prints the detail lines and the hint, and exits 1 ([the lines](upgrade.md#before-v100)).

**What `0045` removes.** The tables of the tenants' issuers and subject mappings and the list of tenants of a platform
issuer; the columns for the tenant claim of a platform issuer, the role of a platform key and the marks of the mirrors
of v0.4; the functions of the identity conversion, of the adoption and of the old lookups, the one that deleted the limit
rules of a platform issuer among them; the two functions of the pin to a tenant (`cell_other_tenants`,
`cell_organization_of`); and the policies of the schema owner that only they used. The owner reads no
platform key and writes no platform issuer outside its functions, and adds to the platform's log only authentication
failures. Every tenant has an organization, held by a deferred constraint trigger (`tenant_organization`) and by the
membership guard. The directory of issuers holds the platform and organization scopes only.

**What `0046` removes.** The old table of platform ceilings and the state of the conversion, after running the
conversion when it never ran. It refuses nothing. Both migrations re-create the erasure functions
(`tenant_erasure_access`, `tenant_erasure_configuration`) without the removed tables.

**Failures.** A failure of `0045` leaves the schema at 44. A failure of `0046` leaves it at 45, where no binary starts:
run `migrate` again. There is no down migration; to go back, restore a backup taken before.

## 38. Migration 0047: the claim of the event relay in turn

v1.0.0 also adds `0047_relay_claim_in_turn` (kernel). The file declares `compatible-from 46`, so by
itself it rolls. An upgrade from v0.7 applies it in the same `migrate` as `0045` and `0046`, which do not.

It adds the column `claimed_at` to `event_destination_directory`: when the destination was last claimed, null for one that never was.
Only the claim writes it. It replaces the function `outbox_relay_claim`, with the same signature and the same rights: the
destination claimed longest ago comes first, over all the tenants, so one that always has work behind a slow receiver does not
come back before those that wait ([events guide](events.md#3-delivery-retries-dead-letters-replay-and-rewind)). No runtime role gets a new right,
and no row is converted. A failure leaves the schema at 46: run `migrate` again.

## 39. Migration 0048: the authorities of the issuers, for the worker

v1.0.0 also adds `0048_issuer_authority_bundles` (kernel). The file declares `compatible-from 47`, so by
itself it rolls. An upgrade from v0.7 applies it in the same `migrate` as the others.

It adds the function `issuer_authority_bundles()`, which the worker calls in platform scope and no other runtime role may call. For each
enabled issuer of the platform or of an organization that names certificate authorities it returns the scope and the bundle of
certificates, which are public: no identifier, name or address of an issuer or of an organization. The worker counts from it how many
issuers have an authority near its end (`pandokos.issuers.authorities` in the [metrics reference](../reference/metrics.md)); it still
cannot read the tables of the issuers. Nothing that existed is changed and no row is converted. A failure leaves the schema at 47: run
`migrate` again.

## 40. Migration 0049: whom a changed issuer or identity is told to

v1.0.0 also adds `0049_identity_notifications` (kernel). The file declares `compatible-from 48`, as all those after it do, so by itself
it rolls: a binary of schema 48 works on the schema of v1.0.0. An upgrade from v0.7 applies them in the same `migrate` as the others.

It replaces the body of the trigger function `notify_issuers`. A change of an issuer of an organization, or of an identity that it
maps, sends `tenant:<id>` or `organization:<id>` on `pandokos_cache`, by the session that makes it, where it sent `issuers`. A
change of the platform's issuers or of their mappings, and one made in no session of a tenant or an organization, stays `issuers`
([ADR 0030](../adr/0030-keys-format-storage-lookup.md)). A gateway of schema 48 does not know `organization:<id>` and empties
its caches of principals and issuers when it receives it, so it sees the change at once too. A failure leaves the schema at 48: run `migrate` again.

## 41. Migration 0050: the retention of the logs in the order of the chain

v1.0.0 also adds `0050_audit_retention_in_order` (kernel). It replaces the functions `platform_retention`, `tenant_retention`,
`deleted_tenant_retention` and `organization_retention`, with the same signatures and the same rights: each removes the rows of a log
before the first one that is not old, and nothing after it ([audit guide](audit.md#6-retention-of-the-logs)). No table is
changed. A failure leaves the schema at 49: run `migrate` again.

## 42. Migration 0051: the address of a provider credential

v1.0.0 also adds `0051_credential_address` (llm-gateway). The file declares
`compatible-from 48`, so by itself it rolls. An upgrade from v0.7 applies it in the same `migrate` as the others.

It adds `base_url` and `private` to `provider_credential`: the address the credential is for
([ADR 0111](../adr/0111-a-provider-credential-belongs-to-an-address.md)). The credentials that exist take the address of the
default endpoint their provider has at that moment; one whose provider has no endpoint takes none and is not usable until
its secret is replaced. The rows are written once, in one statement: the table is locked meanwhile, for a time that depends on the
number of credentials. `updated_at` does not change.

From then on the trigger `provider_credential_guard` writes the two columns when a credential is created or its secret is replaced,
also for a process of schema 48, and keeps them otherwise. What a statement gives for them is not taken, and no runtime role has the
right to write them. The admin role may read them, and the view `provider_credential_metadata` shows them. A failure leaves the
schema at 50: run `migrate` again.

To list the providers whose credentials are for another address than the one of now, as the database superuser:

```sql
SELECT c.provider, count(*) FROM pandokos.provider_credential c
  JOIN pandokos.provider p ON p.name = c.provider
  LEFT JOIN pandokos.provider_endpoint e ON e.provider_id = p.id AND e.is_default
 WHERE c.state <> 'revoked' AND (c.base_url, c.private) IS DISTINCT FROM (e.base_url, e.private)
 GROUP BY c.provider;
```

## 43. Migration 0052: whom a changed ceiling is told to

v1.0.0 also adds `0052_limit_notifications` (llm-gateway). It replaces the trigger function `notify_limits`: a change of the ceilings
or of the time zone of an organization sends `limits:<tenant id>` for each of its tenants, and a change of what holds for every
organization `limits`. An organization with many tenants sends as many notifications in one transaction. The function
runs with the rights of its owner, to read the tenants of the organization, and only the triggers call it. A failure leaves
the schema at 51: run `migrate` again.

## 44. Migration 0053: the queued revocations by organization

v1.0.0 also adds `0053_revocations_by_organization` (credential-broker). The file declares
`compatible-from 48`, so by itself it rolls. An upgrade from v0.7 applies it in the same `migrate` as the others.

It replaces the function `connection_revocation_take`, with the same signature and the same rights: it gives no row of an
organization that has two revocations on their way, and visits the organizations in random order
([connections guide](connections.md#revoking-a-consent)). No runtime role gets a new right, and no table is changed. A failure leaves
the schema at 52: run `migrate` again.

## 45. Migration 0054: the started consents past their time

v1.0.0 also adds `0054_expired_consents` (credential-broker). It replaces the function `connection_hygiene`, with the same signature and
the same rights: the worker's job, which runs every five minutes, also deletes the rows of `connection_consent` whose ten minutes
have passed. It does not count them in its answer. A failure leaves the schema at 53: run `migrate` again.

## 46. Migration 0055: the check of the restored tokens

v1.0.0 also adds `0055_restoration_tokens` (pseudonymization), and brings the schema to 55. It replaces the function
`pseudonymization_record_gateway_restoration`, with the same signature and the same rights: it accepts and refuses the same tokens
and checks them with one match for the whole list. A failure leaves the schema at 54: run `migrate` again.

## 47. Migration 0056: the kinds of the new recognizer, language and country

v1.0.0 also adds `0056_recognition_kinds` (pseudonymization). It adds the columns `language`
and `country` to `pseudonymization_settings`, which the administration role reads and writes, and widens three checks:
the kinds of a policy, the kind of an entry and the series of a counter. **It rewrites no row**: what version 0.7 stored
stays valid. It does not roll (`compatible-from 56`), since an earlier binary cannot read a value of a new kind: stop
every instance, migrate, start. A failure leaves the schema at 55: run `migrate` again.

## 48. Migration 0057: no pseudonymization data of 0.x

v1.0.0 also adds `0057_no_data_of_0x` (pseudonymization), and its schema ends at 57. It does not roll (`compatible-from 57`):
stop every instance, migrate, start.

- **The stop.** While the database holds a pseudonymization policy or a stored value of any tenant, the file changes nothing
  and `migrate` exits 1 with the tenants and two counts. The migrations before it are applied, so the way back is a restore
  ([upgrade guide](upgrade.md#pseudonymization-data-of-0x)). It never converts and never deletes.
- **The counters.** In each scope with a counter of the series `iban` or of a tenant's own label (`other:...`), every series
  goes on from the highest number the scope ever issued, so that no token of 0.x is issued again for another value. Numbers
  jump in those scopes. The other scopes keep theirs.
- **The drops.** It drops the two columns of `pseudonymization_policy` for ordinary words and labels, and narrows the checks of
  the kinds of a policy and of a stored value: `name` and `iban` are no kinds of a policy, `iban` none of a value.
- **Locks.** It takes an exclusive lock on the tables of the policies, of the entries and of the counters until it commits.
  Its time grows with the number of counters that it moves.

A failure leaves the schema at 56: run `migrate` again. With the chart, the migration job has `migration.activeDeadlineSeconds`
(600): a job that is killed at it rolls `0057` back, and you run it again with a longer one.
