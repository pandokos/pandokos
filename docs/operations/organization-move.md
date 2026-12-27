# Moving an organization between cells

An organization moves, with all its tenants, from one cell to another (from the pool to a silo, from a silo to the
pool, or to another silo) with `pandokos organization-move`, in five steps that an operator runs. The move is a copy
that proves itself, followed by a removal that is guarded exactly. Nothing at run time changes: no runtime role
gains a grant, no route or listener exists for the move, and the organization and its tenants are suspended for its
whole length. A tenant does not move alone: it moves with its organization (the former `tenant-move` is gone; see
[its pointer](tenant-move.md)). The decisions are [ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md),
which keeps the guarantees of [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md) and makes the organization the unit,
and [ADR 0097](../adr/0097-a-transit-key-per-organization.md) for a key of its own in the key service; the cells are in
the [cells guide](cells.md).

## 1. When to move

- An organization needs a silo: a database, a key-encryption key and a load of its own. It moves from the pool to a
  new cell that is pinned to it (`tenancy.pinned_organization`).
- A silo is no longer justified: the organization moves back into the pool.
- A cell is retired or split: organizations move from one cell to another.
- A pool cell has grown to the point where it should be split: [scaling a cell](cells.md#8-scaling-a-cell) says when a
  move is the answer and when more gateways are.

A move is an outage for the organization and its tenants, as long as the ledger is large (they are suspended from
before the export until after the import), and nothing else: other organizations of the source are not touched, not
even in locks. If the organization must not stop, do not move it. It is not a backup (a bundle holds the
organization's data and its wrapped keys, and is handled like one, section 8), not a tenant's
[data export](tenant-export.md) (that is the tenant's own copy, which cannot be imported), and not a
[deletion](tenant-deletion.md) (the source's rows are removed by `release`, and the organization continues
elsewhere).

## 2. What you need

- **Two cells, at the same version and the same schema.** The manifest carries the migration ledger of the source
  and the import refuses a ledger that differs in any row (`schema differs: upgrade both cells to the same version`):
  upgrade the older cell first. A bundle exported by v0.7 is therefore refused by v1.0.0: import it on v0.7, then
  upgrade. Keep both on one version until the release: an earlier version does not read a receipt written by this one
  (`the receipt of the bundle is not valid`). Both cells have completed the upgrade. The cells of a pair also share the catalogue's identifiers (providers, endpoints and models that the
  organization uses have the same IDs in both).
- **Direct access** to both databases: the address of PostgreSQL itself (`database.direct_address` when
  `database.address` is a pooler).
- **Both key-encryption keys reachable from one host** for the length of `rewrap`: with local keys, the two key
  files (or the two configurations that name them); with a key service, a token for each. An organization whose
  keys are wrapped by its own key in the key service needs the source configuration to enable
  `vault.kek.transit.organization_keys`.
- **The same retention, or none, until the release.** Each cell applies its own `retention.usage_months` and
  `retention.audit_months` (24 by default), also to the rows that a move brought. When the destination keeps fewer months than
  the source, its hourly pass removes the older rows, and `verify` then reports `the cell's rows (N) are not the bundle's (M)`
  for `usage_record` and `audit_event`. Give the destination at least the values of the source, or `0` at both until the
  release: a month that begins between the `export` and the `release` also moves the cut, and `release` refuses a source whose
  rows are no longer those of the bundle.
- **The transfer user**, created by the database administrator for the length of the move, never by Pandokos: a role
  that is a member of `pandokos_owner`, has `BYPASSRLS`, and may set `session_replication_role`
  (`GRANT SET ON PARAMETER session_replication_role TO <user>`). Every command checks the three and refuses, with the
  statement that grants what is missing, when one is absent. Its password is read from a file given with
  `--password-file`; there is no flag that takes it, and it appears in no output. Drop the role when the move is over.

  ```sql
  CREATE ROLE acme_transfer LOGIN INHERIT BYPASSRLS IN ROLE pandokos_owner PASSWORD '...';
  GRANT SET ON PARAMETER session_replication_role TO acme_transfer;
  -- after the move
  REVOKE SET ON PARAMETER session_replication_role FROM acme_transfer;
  DROP ROLE acme_transfer;
  ```

  *What to answer a database administrator who asks why.* Forced row-level security binds the schema owner too,
  and the insert triggers stamp identifiers and times, seal audit rows with a new place in the chain and emit an
  event for every usage record: a verbatim copy needs neither. `BYPASSRLS` lets the tool read the organization's
  rows of the global tables, and `session_replication_role = replica`, set with `SET LOCAL` inside the transaction
  of the import and of the release, turns the triggers off for that transaction alone, with no lock and no effect on
  any other session. The owner could already do both, with `ALTER TABLE ... DISABLE TRIGGER` and
  `NO FORCE ROW LEVEL SECURITY`, at the price of locks on a live pool: the two statements add no power the owner
  lacks, only a way that disturbs nobody. The user lives for the length of the move; Pandokos never creates it,
  stores it or runs as it, and no runtime role gains a grant, a policy or a setting for it. In replica mode foreign
  keys are not checked, which the tool makes up for with the preflight, the unique and check constraints (which stay
  on) and the verification that ends every import.
- **The organization and every tenant are suspended** at the source (`pandokos tenant suspend` for each, then
  `pandokos organization suspend`). The export refuses, with every reason at once, an organization that is not
  suspended, a tenant that is active or being deleted, a key version of the organization that is retiring, a data key
  of a tenant still in a form of v0.4 (complete the upgrade first) and an event webhook that a worker holds.
- **A destination** that has run the migrations and completed the upgrade, holds no organization or tenant of those
  IDs or names, and, when it is a silo, is pinned to this organization (`tenancy.pinned_organization`) or is empty
  and will be pinned before it serves.

## 3. The procedure, in order

1. **Prepare**: the destination is migrated and, for a silo, started with `tenancy.pinned_organization` set to the
   organization's ID (an empty cell that accepts that organization only); the transfer user exists on both
   databases; the bundle's directory is on a disk only the operator reads.
2. **Suspend** the tenants and then the organization at the source with the ordinary commands; they are audited as
   always. From now their callers are refused.
3. **Wait** for the requests in flight (the longest request of your providers) and for the usage writer to flush
   its queue: the export is one snapshot, and what is written after it is not in the bundle.
4. **Export** at the source (step 1 of section 4). Write down the digest it prints (`manifest …`), apart from the bundle.
5. **Re-wrap** with both configurations (step 2 of section 4), on a host that holds both key-encryption keys and no
   database connection, giving it the digest of the export. Write down the digest it prints: it is a new one.
6. **Import** at the destination (step 3 of section 4), giving it the digest of the re-wrap. The organization and its tenants arrive suspended.
   Write down the digest of the receipt it prints (`receipt …`), apart from the bundle: the release asks for it.
7. **Verify** (step 4 of section 4), at the destination, as often as you like.
8. **Edge**: point the hosts of the organization's tenants at the destination (the [bridge](cells.md#5-the-bridge):
   the map of the edge, or DNS).
9. **Resume** the organization and its tenants at the destination with the ordinary commands.
10. **Check**: one request through the edge with one key of each tenant, the administration API for the
    organization, the usage report for a period that spans the move, `audit verify` for the organization and each
    tenant.
11. **Release** at the source (step 5 of section 4), giving it the digest of the receipt, once the destination serves the
    organization and you are sure.
12. **Destroy the bundle** (it holds the organization's data and its wrapped keys) and **drop the transfer user** on
    both databases.

## 4. The five commands

1. **Export**, at the source:

   ```
   pandokos organization-move export --config source.yaml --user transfer --password-file ./pw \
       --organization 0194... --out ./bundle
   ```

   One `REPEATABLE READ`, read-only transaction copies the organization's rows and each tenant's into a directory
   (`organization/tables/`, `tenants/<id>/tables/`), with a `manifest.json` that names every file by its SHA-256,
   the heads of the audit chains, the migration ledger and the way the organization's keys are wrapped. The
   directory is written as `bundle.partial` and renamed, with mode 0600 (0700 for the directories).
   `organization.export_for_move` is written in the platform's audit log of the source. `-o json` prints the report
   with `organization` and `tenants` members. The command prints the digest of the manifest (`exported: manifest …`,
   or `manifest_sha256` with `-o json`): the next command asks for it.
2. **Re-wrap**, with both configurations, and no database:

   ```
   pandokos organization-move rewrap --config destination.yaml --from-config source.yaml --bundle ./bundle \
       --manifest-sha256 <the digest that export printed>
   ```

   A bundle whose manifest has another digest is refused (exit 3) before a configuration or a key is read.

   Only the organization's keys are re-wrapped: each live version is opened with the source's provider (the
   installation key, or the organization's own key in the key service) and wrapped with the destination's
   installation key; the data keys of the tenants cross as they are. Every sealed secret of the bundle is opened in
   memory to prove the keys are right, the credentials and tokens of connections included (a credential must also match its
   fingerprint). The vault settings of `--from-config` come from that file alone: the
   environment of the process is the destination's. Running it again for the same destination changes nothing, and
   takes the digest that the first run printed, because the first run rewrote the manifest. The manifest keeps the digest it
   had in `keys.source_sha256`. The command prints the digest of the manifest as it is now: the import asks for it.
3. **Import**, at the destination:

   ```
   pandokos organization-move import --config destination.yaml --user transfer --password-file ./pw --bundle ./bundle \
       --manifest-sha256 <the digest that rewrap printed>
   ```

   A bundle whose manifest has another digest is refused (exit 3) before a configuration, a password, a key or the database
   is read. The bytes that are copied are checked against the manifest too, each file as it is used: one replaced while the
   import runs fails it, and nothing stays.

   A preflight collects every reason the import cannot proceed (the ledger differs, the cell is pinned to another
   organization, an ID or a name exists, a dependency conflicts, a user exists, a key ID or issuer is taken, the keys
   are wrapped by a key this cell does not hold, the bundle holds a vault of pseudonymization and the destination has no
   completed upgrade to schema 41, or policies or bindings and none to schema 43) and exits 3 with one reason per line before anything is written.
   Then, in one transaction with the triggers off for it alone, the missing dependencies are inserted, every file is
   copied, the directories are rebuilt, the link of every tenant to the organization is checked, and every membership must be of
   a user of the tenant or of the organization (a bundle that breaks either is refused with exit 3), and the cell's rows are exported again and compared with the manifest: **a
   difference rolls the whole transaction back**. With the triggers on again, `organization.move_in` and one
   `tenant.move_in` per tenant continue the moved audit chains, and `organization.move_in` is written in the
   platform's log as well; `receipt.json` is written in the bundle, and the command prints its digest (`receipt …`, or `receipt_sha256`
   with `-o json`): the release asks for it. The organization and its tenants are still
   suspended: resume them when you have checked them. There is no import without the secrets: a destination that
   cannot open the organization's keys cannot hold the organization.
4. **Verify**, at either cell, as often as wanted:

   ```
   pandokos organization-move verify --config destination.yaml --user transfer --password-file ./pw --bundle ./bundle
   ```

   The comparison of the import, alone: exit 0 when the cell's copy is the bundle, 1 with a line for each
   difference. It holds at the destination until the organization is resumed, and at the source until it is released.

   If an import committed and the write of `receipt.json` failed (the command exits 1 and says so), run `verify` at
   the destination with the same bundle, before the organization is resumed: when the bundle has no receipt, the
   platform's log holds the `organization.move_in` row of this manifest, the organization's log its own row and the
   comparison passes, `verify` writes the receipt again (marked `"recreated": true`) and prints its digest, which is the one for `release`.

   The same way gives the digest when the output of the import was lost: move `receipt.json` out of the bundle, then run
   `verify` at the destination before the organization is resumed. Do not compute the digest from the bundle.
5. **Release**, at the source, once the destination serves the organization:

   ```
   pandokos organization-move release --config source.yaml --user transfer --password-file ./pw \
       --bundle ./bundle --receipt-sha256 <the digest that import printed> --confirm acme \
       [--discard-platform-events] [--destroy-transit-key]
   ```

   A bundle with no receipt, or whose receipt has another digest, is refused (exit 3) before a configuration, a password, a
   key or the database is read.

   Release is the only command that deletes, and it is guarded exactly: the bundle has the receipt of the import, with the digest you give, and
   it names this manifest; the organization is still suspended and links the tenants of the manifest; `--confirm` is
   the organization's name; and every record file still equals the cell's rows (the audit logs as prefixes). It holds the
   organization and its tenants from before the comparison until it ends: a process that changes them or writes in their audit logs meanwhile
   waits, and gets an error when the release has removed them. A gateway of the source that still has usage records of these tenants, of calls that ended just
   before, sets them aside and goes on writing those of the other organizations
   ([usage guide](usage.md#6-the-writer)); when the release has ended it refuses them with `usage record rejected`, because the
   tenant is no longer there, and when the release changed nothing it writes them. Stop the callers of the organization
   first, and let the buffers drain before the export: records that are set aside keep their slots, so two tenants that are held can
   fill the buffer of a gateway. `ledger records held` in the log of a gateway during the release says that some were left. The
   audit rows written after the manifest's heads are saved in `bundle/tail`. Then, in one transaction, the rows of
   each tenant and then the organization's are deleted table by table in the reverse of the inventories' order by
   constant statements, every table that has a `tenant_id` or an `organization_id` column is counted for the
   organization and for each tenant and must be zero (a table the tool does not know rolls the transaction back), and
   `organization.move_out` is written in the platform's log. Dependencies, prices and every other organization are
   left as they are: no row of the organization stays at the source, not even in state `deleted`, because it exists
   elsewhere.

   The platform's events that name the organization's tenants are removed with them, because their foreign key leaves
   no choice, and the platform's event log is append-only: its sequence numbers keep a hole where they were. The log
   is pulled (`exportEvents`) and the cell cannot know that every consumer has read them, so a release that would
   remove any exits 3 and says how many and which sequence numbers. Read them, then run the release again with
   `--discard-platform-events`: the rows are saved in `bundle/tail/platform_outbox_event.copy` first, and
   `organization.move_out` records how many were discarded.

   **Events written after the export are not saved.** The tail holds audit rows only. An outbox event of a tenant written
   after the export (`outbox_event`) is not saved in `bundle/tail` and is removed with the tenant's rows by the release; the
   same holds for the organization's own events (`organization_outbox_event`: tenant created, suspended and the like). What
   the destination holds is what the export read, so an event that a consumer has not yet pulled at the source, or that was
   written while the organization was suspended, is lost to it. Suspending the organization and its tenants before the export
   makes that window small; the platform's events are the exception above, which the release saves. The comparison of the
   verification and of the release takes the retention of events into account: when the hourly retention of the outbox
   removed the oldest events after the export, the rows that remain are compared with the last rows of the bundle.

   When the source gives each organization its own key in the key service, the report names the organization's key
   (`transit_key`). It is destroyed only with `--destroy-transit-key`; without the flag it stays in the key service, and
   the report says so, so that you delete it there when the bundle is no longer needed to go back.

   **Not when the two cells may share the key.** The key is named `<prefix><organization ID>`, and the organization keeps
   its ID. A destination with the same key service, namespace, mount and prefix wraps the imported organization's key
   with **that same key**. So the receipt says what the destination calls the organization's key, and with
   `--destroy-transit-key` the release changes nothing and exits 3 when

   - the receipt does not say it, as one of an earlier version: `the receipt does not say which key the destination uses`;
   - the name is the one that the source recorded: `the destination names the organization's key the same, so it may be
     using it`.

   Only the names are compared. Two cells with the same prefix are refused also when their key services differ, or when
   the destination has `organization_keys` off. No flag overrides it: release without `--destroy-transit-key`, and
   delete the key in the source's key service by hand only after checking that the destination does not use it. Do
   not change `organization_keys` or its prefix at the destination between `import` and `release`: the receipt holds what was
   configured at the import. Give each cell a prefix (or a mount) of its own before either makes a key
   ([external key guide, section 13](external-key.md#13-a-transit-key-for-each-organization)).

## 5. Exit codes and output

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; what was changed, if anything, is said (a transaction that rolled back changed nothing) |
| 2 | usage: a missing or unknown flag, an organization that is not an ID, a digest that is not 64 hexadecimal digits |
| 3 | refused, by a preflight or because the manifest or the receipt does not have the digest given, with each reason on a line that starts with `refused:` |

`-o json` prints the report as one JSON object, with the members `organization` and `tenants` beside the command's own.
A wrong or missing password file is exit 1. The former `tenant-move` command exits 2 and names `organization-move`.

## 6. What moves

The classes are: `record`, an organization's or a tenant's own rows, copied as they are and compared; `state`, the counters and
queues that belong to a record; `dependency`, platform rows the tenant's rows point at, inserted when neither
the identifier nor the name exists and left alone when both match; `rebuilt`, a directory the cell derives
from the copied rows; `excluded`, what stays with the cell. The order is the order of the import; release
removes in the reverse.

| Table | Class | What the move does |
|---|---|---|
| `tenant` | `record` | the tenant row; the name and the ID are kept; a tenant of state `deleted` travels too |
| `tenant_data_key` | `record` | crosses as it is, wrapped by the organization's key; `rewrap` relabels its `kek_version` |
| `service_account` | `record` | copied as it is |
| `tenant_role` | `record` | copied as it is |
| `role_assignment` | `record` | copied as it is |
| `provider_credential` | `record` | sealed under the data keys; sealed under the data keys, which cross unchanged |
| `connection` | `record` | copied as it is |
| `connection_credential` | `record` | sealed under the data keys, which cross unchanged; `rewrap` opens each one and checks its fingerprint |
| `connection_consent` | `excluded` | a consent that was started stays with the cell: its return arrives at that cell's address |
| `connection_service_account` | `record` | copied as it is |
| `connection_grant` | `record` | the sealed access and refresh tokens, under the data keys, which cross unchanged and which `rewrap` opens; a tenant is suspended for the move, so no renewal changes it |
| `connection_call` | `record` | the records of brokered calls, copied as they are |
| `connection_revocation` | `excluded` | a queued revocation stays with the cell and is told to the service from there, or not at all |
| `virtual_key` | `record` | the hash of a key is copied: a key keeps working |
| `pseudonymization_settings` | `record` | the vault of pseudonymization, copied as it is |
| `pseudonymization_scope` | `record` | copied as it is, erased and retired scopes included |
| `pseudonymization_counter` | `record` | copied as it is: no number is issued twice at the destination |
| `pseudonymization_entry` | `record` | sealed under the data keys, which cross unchanged, so the blind indexes still match; `rewrap` opens each one and compares its token |
| `pseudonymization_person` | `record` | copied as it is |
| `pseudonymization_person_entry` | `record` | copied as it is |
| `pseudonymization_policy` | `record` | the policies of pseudonymization, their content sealed under the data keys; `rewrap` opens each content |
| `pseudonymization_binding` | `record` | which service accounts follow which policy, or none |
| `pseudonymization_exempt_day` | `excluded` | the days of exempt traffic that the source's audit log was told; the destination writes its own, and `release` removes them |
| `limit_rule` | `record` | copied as it is |
| `model_tenant_grant` | `record` | copied as it is |
| `tenant_model_restriction` | `record` | copied as it is |
| `metadata_key_policy` | `record` | copied as it is |
| `tenant_price_version` | `record` | copied as it is |
| `tenant_price_rate` | `record` | copied as it is |
| `app_user` | `record` | the users of the tenant (those of the organization are in its own files, below) |
| `local_account` | `record` | copied as it is |
| `user_identity` | `record` | copied as it is |
| `membership` | `record` | copied as it is |
| `membership_role` | `record` | dropped with its membership |
| `support_action` | `record` | copied as it is |
| `outbox_event` | `record` | copied as it is |
| `usage_record` | `record` | with the partitions of its months, created at the destination first |
| `limit_event` | `record` | copied as it is |
| `audit_event` | `record` | the whole chain, up to the manifest's head; `tenant.move_in` follows it at the destination |
| `audit_chain` | `record` | the head of the chain, equal to the last row |
| `event_destination` | `state` | sealed under the data keys, which cross unchanged |
| `outbox_stream` | `state` | the sequence numbers of the tenant's events |
| `outbox_dead_letter` | `state` | sealed under the data keys, which cross unchanged |
| `usage_rollup` | `state` | copied as it is |
| `usage_rollup_state` | `state` | copied as it is |
| `virtual_key_directory` | `rebuilt` | rebuilt from the copied keys |
| `membership_directory` | `rebuilt` | rebuilt from the copied memberships |
| `event_destination_directory` | `rebuilt` | rebuilt from the copied destinations |
| `idempotency_key` | `excluded` | sessions of work in flight do not move; removed at the source by `release` |
| `user_session` | `excluded` | sessions do not move; removed at the source by `release` |
| `signin_throttle` | `excluded` | the cell's own |
| `oidc_login` | `excluded` | the cell's own |
| `platform_role_assignment` | `excluded` | the platform's own |
| `tenant_deletion` | `record` | the kept record of a deleted tenant travels with its organization (the organization's history) |
| `tenant_closed` | `record` | as `tenant_deletion` |
| `price_version` | `excluded` | the prices of the platform are the cell's own |
| `price_rate` | `excluded` | as `price_version` |
| `price_import` | `excluded` | as `price_version` |
| `platform_key` | `excluded` | the platform's keys are the cell's own |
| `kek_version` | `excluded` | the key-encryption key versions are the cell's own |
| `platform_audit_chain` | `excluded` | each cell has its own platform log; `organization.export_for_move`, `organization.move_in` and `organization.move_out` record the move in it |
| `platform_audit_event` | `excluded` | as `platform_audit_chain` |
| `platform_outbox_stream` | `excluded` | the platform's own |
| `platform_outbox_event` | `excluded` | the platform's events about the organization or its tenants are the source platform's and are not copied; a foreign key forces `release` to remove them, so it refuses until you pass `--discard-platform-events` (section 4), and then saves them in `bundle/tail` |

Rows are copied with their identifiers and times: the audit chain, which names the tenant and not the
installation, still verifies from the same anchor. A dependency with the same name and another identifier is a
conflict that stops the import: the cells of a pair must share the catalogue's identifiers.

### What an organization adds

The table above is the one of each tenant's files (`tenants/<id>/tables/`). The organization's own rows are in
`organization/tables/`, with the same classes; the list is in `internal/kernel/move/inventory.go`.

| Class | Tables |
|---|---|
| `record` | `organization`, `organization_kek`, `organization_tenant`, `organization_service_account`, `organization_key`, `organization_issuer`, `identity_mapping`, `app_user` and `organization_user` (the organization's users), `organization_local_account`, `organization_user_identity`, `organization_signin_provider`, `organization_secret`, `organization_audit_event`, `organization_audit_chain`, `organization_outbox_event`; of the gateway, `model_organization_grant`, `platform_organization_limit`, `organization_limit_setting`, `organization_limit_rule`; of the credential broker, `organization_oauth_application` |
| `state` | `organization_outbox_stream`, `organization_event_webhook` (its cursor and lease move after the export) |
| `dependency` | `provider`, `provider_endpoint` and `model` (what the organization's grants and its tenants' rows point at): inserted when absent, never changed |
| `rebuilt` | the directories, and `issuer_directory` for the organization's issuers |
| `excluded` | `organization_transit_key` (the cell's), `idempotency_key`, `user_session`, `signin_throttle`, `oidc_login`, `upgrade_completed`, the counters |

The OAuth applications of the organization cross with it, each client secret a record of `organization_secret` that the
bundle's check opens and wraps for the destination; they are imported before the connections that name them. A
consent stays valid after the move, but the redirect address is the destination cell's: register
`<public_origin>/-/oauth/callback` of the destination at the provider, once for each application, before the next
consent there. Started consents and queued revocations stay behind and are deleted at release
([connections guide](connections.md#9-after-an-upgrade-deletion-and-moves)).

**Before the export, for connections.** The command prints none of this:

- a consent that was started and not completed stays behind: start it again at the destination;
- a queued revocation not yet told to its service will not be told: end that consent at the provider;
- a connection with a private address works at the destination only if its configuration lists the network in
  `credential-broker.private_networks`;
- the redirect address changes: register the destination's at the provider of each application before the next consent.

A connection that the platform or the organization had stopped stays stopped.

The sign-in provider of the organization, with its client secret sealed under the organization's key, crosses with the
organization like the webhook's secret: the secret is never in clear in the bundle.

## 7. What the move means for the organization and its tenants

- **Identifiers.** The organization, its tenants, their service accounts, keys (the public ID and the hash of the secret: the same key
  authenticates in the new cell), credentials, issuers, mappings, rules, roles, members, destinations and every
  ledger and audit row keep their IDs. Model and provider IDs are kept through the dependencies, so limit rules and
  period counters that name a model still mean it.
- **Provider credentials.** A credential stays for the address it was entered for at the source. An endpoint that exists at the
  destination is not changed by the import, so where the destination's provider has another address, or another `private`, the tenant's
  calls to it are answered `409 no_credential` and nothing is sent until the tenant replaces the credential at the destination
  (`pandokos credential replace`). Compare the default endpoints of the two cells before the move (`pandokos endpoint list
  PROVIDER` at each) and tell the tenants
  ([catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider)).
- **Counters.** Nothing of the counter store moves: the destination loads the tenant's period counters from the
  ledger it now holds, at the tenant's first request. Concurrency and rate windows start empty.
- **Ceilings and grants.** The organization's ceilings and its grants of models move with it; the models, providers and
  endpoints they name are matched by identifier at the destination (section 2).
- **Prices.** The platform's prices are the cell's. Recorded costs are in the ledger and do not change; the
  `price_version_id` of an old record may name a platform price version that the new cell does not have. The
  tenant's own price lists move.
- **People.** The organization's users and its tenants' users move with their password hashes and identities, and the
  organization's federated users with their identities at its [sign-in provider](sign-in.md#9b-the-provider-of-an-organization);
  they sign in again (sessions and sign-in transactions do not move).
- **Events.** The event log and each destination's cursor move, so delivery continues where it stopped. An event
  that the source delivered between the export and the cut-over is delivered again by the destination with the same
  event ID (delivery was already at-least-once).
- **Edge and hosts.** The callers change host, or the platform's edge does it for them: see the
  [cells guide](cells.md#the-cut-over-of-an-organization).

## 8. The keys, and the bundle

The organization's key-encryption key is the unit of the keys: it wraps the organization's keys and nothing else; the tenants' data keys are sealed by the
organization's keys, and every credential and secret under a data key, with associated data that names the
organization, the tenant, the object and the key version, and no cell. So `rewrap` changes the few rows of the
organization's key versions, opens the sealed values of the bundle in memory to prove the new wrapping is right, and
writes nothing in clear. The credentials and tokens of connections are sealed under the data keys, which cross unchanged, and
the step opens each of them as a check; a bundle in which one does not open is refused, and the message says which kind of
value and quotes nothing of it. It runs on a host that has no database and no listener, and reads the two keys from the two
configurations only. The step is checked twice: when it writes the bundle and again by the import. There is no
fallback without the secrets: a destination that cannot open the organization's keys cannot hold the organization.

The bundle holds the organization's rows and its wrapped keys, and, before `rewrap`, keys wrapped by the source's key.
Treat it as a backup of the organization: a directory only the operator can read, encrypted at rest where backups
are, never in a repository, never left after the move. It holds no clear secret, and the tool never prints its
content.

**The digest is what says that the bundle is the one you exported.** The manifest names every file by its SHA-256, and
whoever can write the directory could change a file and the manifest together: a membership, a key's hash, the address a
connection sends its credential to. `rewrap` and `import` therefore take the digest of the manifest from you, with
`--manifest-sha256`, and refuse any other bundle. It protects only as far as you carry it apart from the bundle: copy it
from the output of the command before, into your notes or the ticket of the move, and never compute it from the
bundle (`sha256sum manifest.json`) or keep it in the same directory. The digest of the export is also in the source's
platform audit log (`organization.export_for_move`), if the output was lost. What it does not cover: a host where the
command itself runs under somebody else's control.

`release` takes the digest of the receipt in the same way, with `--receipt-sha256`. The receipt says that the import was done
and what the destination calls the organization's key, and the source cannot check either by itself: the digest says that
the receipt is the one the import wrote. The digest of the receipt is in no audit log. Everything else that `release` reads
in the bundle is compared with the manifest that the receipt names and with the source's own rows.

## 9. The audit rows of both sides

The chains move verbatim: the hash of a row covers the organization or the tenant and the row, not the installation,
so a head you kept before the move still verifies after it. The first row written at the destination in each chain,
`organization.move_in` and `tenant.move_in`, is the next link. Each platform keeps its own log and records its side,
with the manifest's digest and the cell names (`tenancy.cell_name`), so that the two logs can be matched:
`organization.export_for_move` and `organization.move_out` at the source, `organization.move_in` at the destination.
The re-wrap rewrites the manifest, so `manifest_sha256` is not the same in the export row as in the two others;
`source_manifest_sha256` (in `organization.move_in`, `tenant.move_in` and `organization.move_out`) is the digest of the
manifest as exported, equal to the `manifest_sha256` of `organization.export_for_move`: match the logs of the two
cells by it. [Audit guide](audit.md).

When the source gives the organization a key of its own in the key service ([external key guide, section 13](external-key.md#13-a-transit-key-for-each-organization)),
`rewrap` opens each live version with that key and wraps it with the destination's installation key, and a destination
that gives its organizations keys of their own converts the imported key in its next pass of the worker. The source's key
is destroyed only by `release --destroy-transit-key`, which is never to be used when both cells make their keys in the
same key service, namespace and mount under the same prefix: the destination then uses the key of that name
([section 4](#4-the-five-commands), the release).

## 10. Going back, and when something fails

- A refused or failed export, rewrap, import or verify leaves the source as it was; a failed import leaves no row at
  the destination. Run it again after the reason is removed.
- **"The manifest does not have the digest given"**: check that you gave the digest of the command just before (the
  export's for `rewrap`; the re-wrap's for `import` and for another `rewrap`). If you did, the bundle was changed after that
  command: do not import it, destroy it, find out who could write the directory, and export again. The same for a file that
  "does not have the digest the manifest gives it".
- **"The receipt does not have the digest given"**: check that you gave the digest that the import printed, or the one of
  the last `verify` that wrote the receipt again. If you did, the receipt was changed: do not release. Find out who could
  write the directory, check the destination, and take the receipt again with `verify` there, before the organization is resumed.
- **Before the release at the source, to go back**: point the edge back, then take the copy out of the destination, before the
  organization is resumed there, by running `release` **at the destination**, with its configuration, its transfer user, the same
  bundle and the same digest of the receipt:

  ```
  pandokos organization-move release --config destination.yaml --user transfer --password-file ./pw \
      --bundle ./bundle --receipt-sha256 <the digest that import printed> --confirm acme
  ```

  **Never with `--destroy-transit-key` here**: the key may be the one that the source uses. Then resume the organization and its
  tenants at the source. An import at the source is refused, because the organization is there.
  - Do not use the [deletion](tenant-deletion.md) procedure for the copy when the two cells share the key service, namespace,
    mount and prefix of the organizations' keys: erasing the organization at one cell destroys its key, which the other uses
    ([external key guide, section 13](external-key.md#13-a-transit-key-for-each-organization)).
  - Once the organization was resumed at the destination its rows are no longer those of the bundle, and `release` is refused
    there. What it wrote since is only at the destination: finish the move, and move it back as below.
- **After the release** the organization can be exported from the destination and moved back by the same steps; the
  rows saved in `bundle/tail` are the source's last words about it.
- A release that was refused changed nothing. A release that failed rolled back; one whose key could not be destroyed
  in the key service says so after the commit, and the key is deleted there by hand.
