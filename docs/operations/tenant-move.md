# Moving a tenant between cells

A tenant moves from one cell to another (from the pool to a silo, from a silo to the pool, or to another
silo) with `pandokos tenant-move`, in five steps that an operator runs. The move is a copy that proves
itself, followed by a removal that is guarded exactly. Nothing at run time changes: no runtime role gains a
grant, no route or listener exists for the move, and the tenant is suspended for its whole length. The
design is in sprint 8.3 of the plan.

## 1. What you need

- **Two cells** whose databases the operator can reach directly: the address of PostgreSQL itself
  (`database.direct_address` when `database.address` is a pooler).
- **The transfer user**, created by the database administrator for the length of the move, never by
  Pandokos: a role that is a member of `pandokos_owner`, has `BYPASSRLS`, and may set
  `session_replication_role` (`GRANT SET ON PARAMETER session_replication_role TO <user>`). Every command
  checks the three and refuses, with the statement that grants what is missing, when one is absent. Its
  password is read from a file given with `--password-file`; there is no flag that takes it, and it appears
  in no output. Drop the role when the move is over.
- **The tenant is suspended** at the source (`pandokos tenant suspend`), and has no deletion scheduled.
- **A destination** that has run the migrations, holds no tenant of that ID or name, and, when it is a
  silo, is pinned to this tenant (`tenancy.pinned_tenant`) or is empty and will be pinned before it serves.

## 2. The five steps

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
   another tenant, the name or the ID exists, a dependency conflicts, a user exists, a certificate scope
   overlaps, a key ID or issuer is taken, the data keys are wrapped by a key this cell does not hold) and exits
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

## 3. Exit codes and output

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; what was changed, if anything, is said (a transaction that rolled back changed nothing) |
| 2 | usage: a missing or unknown flag, a tenant that is not an ID |
| 3 | refused by a preflight, with each reason on a line that starts with `refused:` |

`-o json` prints the report as one JSON object. A wrong or missing password file is exit 1.

## 4. What moves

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
| `trusted_issuer` | `record` | copied as it is |
| `certificate_scope` | `record` | copied as it is |
| `certificate_mapping` | `record` | copied as it is |
| `platform_issuer_tenant` | `record` | copied as it is |
| `subject_mapping` | `record` | copied as it is |
| `limit_rule` | `record` | copied as it is |
| `platform_limit_rule` | `record` | copied as it is |
| `model_tenant_grant` | `record` | copied as it is |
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
| `platform_issuer` | `dependency` | the platform issuers that list the tenant |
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
| `platform_outbox_event` | `excluded` | the platform's events about the tenant stay with the cell that wrote them; removed at the source by `release` |

Rows are copied with their identifiers and times: the audit chain, which names the tenant and not the
installation, still verifies from the same anchor. A dependency with the same name and another identifier is a
conflict that stops the import: the cells of a pair must share the catalogue's identifiers.

## 5. Going back, and when something fails

- A refused or failed export, rewrap, import or verify leaves the source as it was; a failed import leaves no
  row at the destination. Run it again after the reason is removed.
- After a release the tenant can be exported from the destination and moved back by the same five steps; the
  rows saved in `bundle/tail` are the source's last words about it.
- A release that was refused changed nothing. A release that failed rolled back.
- The bundle holds the tenant's data and the wrapped data keys. Keep it in a directory only the operator can
  read, and delete it when the move is over.
