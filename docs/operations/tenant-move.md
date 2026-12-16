# Moving a tenant between cells

A tenant moves from one cell to another (from the pool to a silo, from a silo to the pool, or to another
silo) with `pandokos tenant-move`, in five steps that an operator runs. The move is a copy that proves
itself, followed by a removal that is guarded exactly. Nothing at run time changes: no runtime role gains a
grant, no route or listener exists for the move, and the tenant is suspended for its whole length. The
decision is [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md); the cells are in the
[cells guide](cells.md).

## 1. When to move

- A tenant needs a silo: a database, a key-encryption key and a load of its own. It moves from the pool to a new
  cell that is pinned to it.
- A silo is no longer justified: the tenant moves back into the pool.
- A cell is retired or split: tenants move from one cell to another.

A move is an outage for that tenant, as long as the ledger is large (the tenant is suspended from before the
export until after the import), and nothing else: other tenants of the source are not touched, not even in
locks. If the tenant must not stop, do not move it. It is not a backup (a bundle holds the tenant's data and
the wrapped data keys, and is handled like one, section 8), not the tenant's [data export](tenant-export.md) (that
is the tenant's own copy, which cannot be imported), and not a [deletion](tenant-deletion.md) (the source's rows
are removed by `release`, and the tenant continues elsewhere).

## 2. What you need

- **Two cells, at the same version and the same schema.** The manifest carries the migration ledger of the source
  and the import refuses a ledger that differs in any row: upgrade the older cell first. The cells of a pair
  also share the catalogue's identifiers (providers, endpoints and models that the tenant uses have the same IDs
  in both): two installations whose catalogues were each seeded on their own cannot exchange tenants, because the
  import refuses a dependency with the same name under another ID.
- **Direct access** to both databases: the address of PostgreSQL itself (`database.direct_address` when
  `database.address` is a pooler).
- **Both key-encryption keys reachable from one host** for the length of `rewrap`: with local keys, the two key
  files (or the two configurations that name them); with a key service, a token for each.
- **The transfer user**, created by the database administrator for the length of the move, never by
  Pandokos: a role that is a member of `pandokos_owner`, has `BYPASSRLS`, and may set
  `session_replication_role` (`GRANT SET ON PARAMETER session_replication_role TO <user>`). Every command
  checks the three and refuses, with the statement that grants what is missing, when one is absent. Its
  password is read from a file given with `--password-file`; there is no flag that takes it, and it appears
  in no output. Drop the role when the move is over.

  ```sql
  CREATE ROLE acme_transfer LOGIN INHERIT BYPASSRLS IN ROLE pandokos_owner PASSWORD '...';
  GRANT SET ON PARAMETER session_replication_role TO acme_transfer;
  -- after the move
  REVOKE SET ON PARAMETER session_replication_role FROM acme_transfer;
  DROP ROLE acme_transfer;
  ```

  *What to answer a database administrator who asks why.* Forced row-level security binds the schema owner too,
  and the insert triggers stamp identifiers and times, seal audit rows with a new place in the chain and emit an
  event for every usage record: a verbatim copy needs neither. `BYPASSRLS` lets the tool read the tenant's rows of
  the global tables, and `session_replication_role = replica`, set with `SET LOCAL` inside the transaction of the
  import and of the release, turns the triggers off for that transaction alone, with no lock and no effect on any
  other session. The owner could already do both, with `ALTER TABLE ... DISABLE TRIGGER` and
  `NO FORCE ROW LEVEL SECURITY`, at the price of locks on a live pool: the two statements add no power the owner
  lacks, only a way that disturbs nobody. The user lives for the length of the move; Pandokos never creates it,
  stores it or runs as it, and no runtime role gains a grant, a policy or a setting for it. Privilege roles are
  cluster-wide, which is another reason to create and drop it around the move. In replica mode foreign keys are
  not checked, which the tool makes up for with the preflight, the unique and check constraints (which stay on) and
  the verification that ends every import.
- **The tenant is suspended** at the source (`pandokos tenant suspend`), and has no deletion scheduled.
- **A destination** that has run the migrations, holds no tenant of that ID or name, and, when it is a
  silo, is pinned to this tenant (`tenancy.pinned_tenant`) or is empty and will be pinned before it serves.

## 3. The procedure, in order

1. **Prepare**: the destination is migrated and, for a silo, started with `tenancy.pinned_tenant` set to the
   tenant's ID (an empty cell that accepts that tenant only); the transfer user exists on both databases; the
   bundle's directory is on a disk only the operator reads.
2. **Suspend** the tenant at the source with the ordinary command (`pandokos tenant suspend`); it is audited as
   always. From now the tenant's callers are refused.
3. **Wait** for the requests in flight (the longest request of your providers) and for the usage writer to flush
   its queue: the export is one snapshot, and what is written after it is not in the bundle.
4. **Export** at the source (step 1 of section 4).
5. **Re-wrap** with both configurations (step 2 of section 4), on a host that holds both key-encryption keys and no database
   connection.
6. **Import** at the destination (step 3 of section 4). The tenant arrives suspended.
7. **Verify** (step 4 of section 4), at the destination, as often as you like.
8. **Edge**: point the tenant's host at the destination (the [bridge](cells.md#5-the-bridge): the map of the
   edge, or DNS).
9. **Resume** the tenant at the destination with the ordinary command.
10. **Check**: one request through the edge with one of the tenant's own keys, the administration API for the
    tenant, the usage report for a period that spans the move, `audit verify` for the tenant.
11. **Release** at the source (step 5 of section 4), once the destination serves the tenant and you are sure.
12. **Destroy the bundle** (it holds the tenant's data and the wrapped data keys) and **drop the transfer user** on
    both databases.

## 4. The five commands

1. **Export**, at the source:

   ```
   pandokos tenant-move export --config source.yaml --user transfer --password-file ./pw \
       --tenant 0194... --out ./bundle
   ```

   One `REPEATABLE READ`, read-only transaction copies the tenant's rows into a directory, with a
   `manifest.json` that names every file by its SHA-256, the head of the audit chain, the migration ledger
   and the key-encryption key versions of the data keys. The directory is written as `bundle.partial` and
   renamed, with mode 0600 (0700 for the directories). `tenant.export_for_move` is written in the platform's
   audit log of the source.
2. **Re-wrap**, with both configurations, and no database:

   ```
   pandokos tenant-move rewrap --config destination.yaml --from-config source.yaml --bundle ./bundle
   ```

   The data keys of the tenant are unwrapped with the source's key-encryption key and wrapped with the
   destination's, and every sealed credential and webhook secret of the bundle is opened in memory to prove
   that the new wrapping is the right one. The vault settings of `--from-config` come from that file alone:
   the environment of the process is the destination's. Running it again for the same destination changes
   nothing. The manifest keeps the digest it had in `data_keys.source_sha256`.
3. **Import**, at the destination:

   ```
   pandokos tenant-move import --config destination.yaml --user transfer --password-file ./pw --bundle ./bundle
   ```

   A preflight collects every reason the import cannot proceed (the ledger differs, the cell is pinned to
   another tenant, the name or the ID exists, a dependency conflicts, a user exists, a key ID or issuer is taken, the data keys are wrapped by a key this cell does not hold) and exits
   3 with one reason per line before anything is written. Then, in one transaction with the triggers off for
   it alone, the missing dependencies are inserted, every file is copied, the four directories are rebuilt,
   and the cell's rows are exported again and compared with the manifest: **a difference rolls the whole
   transaction back**. With the triggers on again, `tenant.move_in` is the next row of the moved audit chain
   and is written in the platform's log as well; `receipt.json` is written in the bundle. The tenant is still
   suspended: resume it at the destination with the ordinary command when you have checked it.
   `--without-secrets` imports without the data keys, the destinations and the dead letters; every credential
   arrives revoked, without its secret, and the report lists what was left behind.
4. **Verify**, at either cell, as often as wanted:

   ```
   pandokos tenant-move verify --config destination.yaml --user transfer --password-file ./pw --bundle ./bundle
   ```

   The comparison of the import, alone: exit 0 when the cell's copy is the bundle, 1 with a line for each
   difference. It holds at the destination until the tenant is resumed, and at the source until it is released.

   If an import committed and the write of `receipt.json` failed (the command exits 1 and says so), run `verify` at the
   destination with the same bundle, before the tenant is resumed: when the bundle has no receipt, the cell holds the
   `tenant.move_in` row of this manifest and the comparison passes, `verify` writes the receipt again (marked
   `"recreated": true`; its row counts are the manifest's and its version is that of the binary that wrote it), and
   `release` works. It writes nothing at the source, nor when the cell's copy differs from the bundle.
5. **Release**, at the source, once the destination serves the tenant:

   ```
   pandokos tenant-move release --config source.yaml --user transfer --password-file ./pw \
       --bundle ./bundle --confirm acme
   ```

   Release is the only command that deletes, and it is guarded exactly: the bundle has the receipt of the
   import and it names this manifest; the tenant is still suspended, has no deletion and is not closed;
   `--confirm` is the tenant's name; and every record file still equals the cell's rows (the audit log as a
   prefix). The audit rows written after the manifest's head are saved in `bundle/tail`. Then, in one
   transaction, the tenant's rows are deleted table by table in the reverse of the inventory's order by
   constant statements filtered by the tenant, every table that has a `tenant_id` column is counted for the
   tenant and must be zero (a table the tool does not know rolls the transaction back), and
   `tenant.move_out` is written in the platform's log. Dependencies, prices and every other tenant are left
   as they are.

   The platform's events that name the tenant (`tenant.deletion_requested`, `tenant.deletion_cancelled`, a key
   activation) are removed with it, because their foreign key leaves no choice, and the platform's event log is
   append-only: its sequence numbers keep a hole where they were. The log is pulled (`exportEvents`) and the cell
   cannot know that every consumer has read them, so a release that would remove any exits 3 and says how many
   and which sequence numbers. Read them, then run the release again with `--discard-platform-events`: the rows are
   saved in `bundle/tail/platform_outbox_event.copy` first, and `tenant.move_out` records how many were discarded.
   A tenant that never had a deletion requested or a key activated has none.

## 5. Exit codes and output

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; what was changed, if anything, is said (a transaction that rolled back changed nothing) |
| 2 | usage: a missing or unknown flag, a tenant that is not an ID |
| 3 | refused by a preflight, with each reason on a line that starts with `refused:` |

`-o json` prints the report as one JSON object. A wrong or missing password file is exit 1.

## 6. What moves

The classes are: `record`, a tenant's own rows, copied as they are and compared; `state`, the counters and
queues that belong to a record; `dependency`, platform rows the tenant's rows point at, inserted when neither
the identifier nor the name exists and left alone when both match; `rebuilt`, a directory the cell derives
from the copied rows; `excluded`, what stays with the cell. The order is the order of the import; release
removes in the reverse.

| Table | Class | What the move does |
|---|---|---|
| `tenant` | `record` | the tenant row; the name and the ID are kept |
| `tenant_data_key` | `record` | wrapped again under the destination's key by `rewrap`; the one table whose bytes change |
| `service_account` | `record` | copied as it is |
| `tenant_role` | `record` | copied as it is |
| `role_assignment` | `record` | copied as it is |
| `provider_credential` | `record` | sealed under the data keys; with `--without-secrets` it arrives revoked, without its secret |
| `virtual_key` | `record` | the hash of a key is copied: a key keeps working |
| `trusted_issuer` | `record` | copied as it is, with its flag and authorities |
| `platform_issuer_tenant` | `record` | copied as it is |
| `subject_mapping` | `record` | copied as it is |
| `limit_rule` | `record` | copied as it is |
| `platform_limit_rule` | `record` | copied as it is |
| `model_tenant_grant` | `record` | copied as it is, except at a converted destination (section 6) |
| `tenant_model_restriction` | `record` | copied as it is |
| `metadata_key_policy` | `record` | copied as it is |
| `tenant_price_version` | `record` | copied as it is |
| `tenant_price_rate` | `record` | copied as it is |
| `app_user` | `record` | users of the tenant; a user the platform manages is not in this table |
| `local_account` | `record` | copied as it is |
| `user_identity` | `record` | copied as it is |
| `membership` | `record` | a membership of a platform-managed user that does not exist at the destination is dropped, and the report counts it |
| `membership_role` | `record` | dropped with its membership |
| `support_action` | `record` | copied as it is |
| `outbox_event` | `record` | copied as it is |
| `usage_record` | `record` | with the partitions of its months, created at the destination first |
| `limit_event` | `record` | copied as it is |
| `audit_event` | `record` | the whole chain, up to the manifest's head; `tenant.move_in` follows it at the destination |
| `audit_chain` | `record` | the head of the chain, equal to the last row |
| `event_destination` | `state` | sealed under the data keys; not imported with `--without-secrets` |
| `outbox_stream` | `state` | the sequence numbers of the tenant's events |
| `outbox_dead_letter` | `state` | sealed; not imported with `--without-secrets` |
| `usage_rollup` | `state` | copied as it is |
| `usage_rollup_state` | `state` | copied as it is |
| `provider` | `dependency` | inserted when absent; an identifier or a name that exists with another meaning refuses the import |
| `provider_endpoint` | `dependency` | as `provider` |
| `model` | `dependency` | every model the tenant can see, so that limit rules and the ledger keep their meaning |
| `platform_issuer` | `dependency` | the platform issuers that list the tenant; one that exists at the destination must agree with the bundle, including its flag and authorities |
| `virtual_key_directory` | `rebuilt` | rebuilt from the copied keys |
| `issuer_directory` | `rebuilt` | rebuilt from the copied issuers |
| `membership_directory` | `rebuilt` | rebuilt from the copied memberships |
| `event_destination_directory` | `rebuilt` | rebuilt from the copied destinations |
| `idempotency_key` | `excluded` | sessions of work in flight do not move; removed at the source by `release` |
| `user_session` | `excluded` | sessions do not move; removed at the source by `release` |
| `signin_throttle` | `excluded` | the cell's own |
| `oidc_login` | `excluded` | the cell's own |
| `platform_role_assignment` | `excluded` | the platform's own |
| `tenant_deletion` | `excluded` | a tenant being deleted is not moved |
| `tenant_closed` | `excluded` | a closed tenant is not moved |
| `price_version` | `excluded` | the prices of the platform are the cell's own |
| `price_rate` | `excluded` | as `price_version` |
| `price_import` | `excluded` | as `price_version` |
| `platform_key` | `excluded` | the platform's keys are the cell's own |
| `kek_version` | `excluded` | the key-encryption key versions are the cell's own |
| `platform_audit_chain` | `excluded` | each cell has its own platform log; `tenant.export_for_move`, `tenant.move_in` and `tenant.move_out` record the move in it |
| `platform_audit_event` | `excluded` | as `platform_audit_chain` |
| `platform_outbox_stream` | `excluded` | the platform's own |
| `platform_outbox_event` | `excluded` | the platform's events about the tenant are the source platform's and are not copied; a foreign key forces `release` to remove them, so it refuses until you pass `--discard-platform-events` (section 4), and then saves them in `bundle/tail` |

Rows are copied with their identifiers and times: the audit chain, which names the tenant and not the
installation, still verifies from the same anchor. A dependency with the same name and another identifier is a
conflict that stops the import: the cells of a pair must share the catalogue's identifiers.

### Organizations

A tenant belongs to an organization, and the organization key wraps its data key. The move carries that so far as
needed until sprint 13.4 moves whole organizations ([ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md)):

- `export` adds the rows of the key of the tenant's organization (`organization_kek`, wrapped: useless without the
  source's key-encryption key) to the archive, whose manifest is then version 2. An archive of v0.4 stays version 1.
- `rewrap` opens each data key through them and writes it again in the v0.4 form under the destination's key; the
  preflight refuses a data key in the organization form and names `tenant-move rewrap`. `import` refuses such a data key.
- The destination has no organization for the tenant: it **adopts** it into one of its own, and its worker wraps the
  data key under that organization's key once the upgrade is complete there. The organization of the source is not
  moved; the tenant keeps no link to it.
- **Identity travels in the form of v0.4** (sprint 13.2, until 13.4): the archive keeps its format. The tenant's identities
  of its organization's issuers are written as `subject_mapping` rows, and the issuers they use as `trusted_issuer` rows
  (an issuer whose name the tenant already holds is written under a name made of its identifier); a mirror of v0.4 is not
  repeated. The destination's conversion places them in the organization the tenant is adopted into, with the identifiers
  they had. Organization service accounts, organization users and the organization's own mappings do not travel.
- **Grants and ceilings** (sprint 13.3, [ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)): the tenant's rows of
  `model_tenant_grant` travel as they are, and the organization's ceilings on the tenant (`organization_limit_rule`) do **not**: the
  organization keeps them, `release` removes those that name the tenant, and the report says `organization ceilings are not carried: N`.
  The destination's organization has its own ceilings; sprint 13.4 moves organizations whole. At a destination whose governance is
  converted, a tenant holds only the models its organization holds, and at the import the tenant has no organization there yet:
  `import` drops its grants of models the tenant's organization does not hold, and its report lists them under `left behind:`
  (`model_tenant_grant: N rows dropped: ...`); `verify` expects them dropped. The platform grants those models to the organization the
  tenant is adopted into, then the organization to the tenant. At a destination not yet converted the grants are copied, and the
  conversion mirrors them to the organization.
- `release` deletes the tenant's identities (`identity_mapping`) and the issuers that mirror its issuers of v0.4, and the tenant's row and, with it, the link to its organization on the source (the one case where a link
  is removed). The organization stays behind, usually with no tenant left and `max_tenants` unchanged; the platform
  deletes it with `organization delete` when it is no longer wanted.

## 7. What the move means for the tenant

- **Identifiers.** The tenant, its service accounts, keys (the public ID and the hash of the secret: the same key
  authenticates in the new cell), credentials, issuers, mappings, rules, roles, members, destinations and every
  ledger and audit row keep their IDs. Model and provider IDs are kept through the dependencies, so limit rules and
  period counters that name a model still mean it.
- **Counters.** Nothing of the counter store moves: the destination loads the tenant's period counters from the
  ledger it now holds, at the tenant's first request. Concurrency and rate windows start empty.
- **Prices.** The platform's prices are the cell's. Recorded costs are in the ledger and do not change; the
  `price_version_id` of an old record may name a platform price version that the new cell does not have. The
  tenant's own price lists move.
- **People.** Users the tenant manages move with their password hashes and identities; they sign in again (sessions
  do not move). A membership of a user the platform manages moves only if a user with the same ID exists at the
  destination; otherwise it is dropped and listed in the import's report.
- **Events.** The event log and each destination's cursor move, so delivery continues where it stopped. An event
  that the source delivered between the export and the cut-over is delivered again by the destination with the same
  event ID (delivery was already at-least-once).
- **Edge and hosts.** The callers change host, or the platform's edge does it for them: see the
  [cells guide](cells.md#the-cut-over-of-a-tenant).

## 8. The credentials, and the fallback

A key-encryption key wraps one thing, the tenant's data keys; every credential and secret is sealed under a data key
with associated data that names the tenant, the object and the key version, and no cell. So `rewrap` changes a few
rows with the code of the key rotation, opens every sealed value of the bundle in memory to prove the new wrapping
is right, and writes nothing in clear. It runs on a host that has no database and no listener, and reads the two
keys from the two configurations only. The step is checked twice: when it writes the bundle and again by the import.

The alternative is **re-entry**: `import --without-secrets`. Every credential arrives revoked and without its
secret, and the tenant creates them again, with new IDs; a virtual key pinned to a credential stays pinned to a
revoked one and must be issued again; webhook destinations are created again with new secrets for the receivers. It
is the fallback if the offline step cannot be done (the two keys cannot be reached from one host), because it is the
path that loses identifiers.

The bundle holds the tenant's rows and the wrapped data keys, and, before `rewrap`, data keys wrapped by the source's
key. Treat it as a backup of the tenant: a directory only the operator can read, encrypted at rest where backups are,
never in a repository, never left after the move. It holds no clear secret, and the tool never prints its content.

## 9. The audit rows of both sides

The tenant's own chain moves verbatim: its hash covers the tenant and the row, not the installation, so a head you
kept before the move still verifies after it. The first row written at the destination, `tenant.move_in`, is the
next link of the chain. Each platform keeps its own log and records its side, with the manifest's digest and the
cell names (`tenancy.cell_name`), so that the two logs can be matched: `tenant.export_for_move` and
`tenant.move_out` at the source, `tenant.move_in` at the destination. The re-wrap of the data keys rewrites the
manifest, so `manifest_sha256` is not the same in the export row as in the two others; `source_manifest_sha256`
(in `tenant.move_in` and `tenant.move_out`) is the digest of the manifest as exported, equal to the
`manifest_sha256` of `tenant.export_for_move`: match the logs of the two cells by it. [Audit guide](audit.md).

## 10. Going back, and when something fails

- A refused or failed export, rewrap, import or verify leaves the source as it was; a failed import leaves no row at
  the destination. Run it again after the reason is removed.
- **Before the release**, to go back: resume the tenant at the source, point the edge back, and remove nothing; the
  destination's copy can be released the same way (a move in the other direction) or left for the operator to
  delete with the [deletion](tenant-deletion.md) procedure.
- **After the release** the tenant can be exported from the destination and moved back by the same steps; the rows
  saved in `bundle/tail` are the source's last words about it.
- A release that was refused changed nothing. A release that failed rolled back.
