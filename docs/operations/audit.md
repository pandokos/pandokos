# Audit log guide

Every administrative or security event is one row of an append-only log, in the same transaction as the
change ([ADR 0032](../adr/0032-audit-log-first-version.md)). Since migration 0015 every row is sealed
in a **hash chain** and both logs can be read, filtered, exported and verified
([ADR 0065](../adr/0065-the-audit-hash-chain-reading-and-retention.md)). This guide says who reads
which log, how the chain works, how to check it and what that proves.

## 1. Who reads which log

There are three logs: each tenant's, each organization's, and the platform's.

| Log | Permission | Roles that hold it |
|---|---|---|
| a tenant's | `audit:read` (tenant scope) | `owner`, `tenant-admin`, `auditor`; not `read-only`; no custom role unless it is given the permission |
| an organization's | `organization_audit:read` (organization scope) | `organization-admin`, `organization-auditor` |
| the platform's | `platform_audit:read` (platform scope) | `platform-admin`, `platform-auditor` |

- **`audit:read` is not available under a support action.** The log records price rates and budget
  amounts, which ADR 0061 keeps out of support actions. A platform administrator who acted inside a
  tenant reads what it did in the platform's own log: interventions (`support_action.open` and the rest)
  are written to both logs.
- The tenant's log does not show platform rows about the tenant, such as model grants: the tenant sees
  their effect in its model list.
- **An organization's log** is a third chain, with its own head, gapless sequence, verification, export (kind
  `organization`) and retention (`retention.audit_months`): `pandokos organization audit list|head|export`,
  `pandokos audit verify --organization ID` (the default with an organization's key). It records what the organization's
  principals do at the organization level (its tenants' lifecycle, its keys), what the platform does to the organization
  (also in the platform's log) and the completion of its deletion. What happens inside a tenant is in the tenant's log.
  The platform reads nothing of it, and nothing reads the log of a deleted organization before retention removes it.
  `upgrade.complete` is in the platform's log only.
- **Grants, ceilings and the organization's webhook** (sprint 13.3) are rows of the level that wrote and of the level it
  wrote about. A platform write on an organization (`model_grant.grant|revoke`, `platform_limit.create|update|delete`,
  `organization_limit_time_zone.set`) is in the platform's log and in the organization's; an organization's write on a
  tenant (`organization_grant.grant|revoke`, `organization_limit.create|update|delete`) is in the organization's log and
  in the tenant's, so the tenant sees which of its ceilings and grants changed and why. `organization_event_webhook.put|rotate|delete`
  and `organization_event.export` are in the organization's log (the detail holds the host of the address and its state,
  never the address or the secret), `organization_usage.export` in the organization's and `platform_usage.export` in the
  platform's. `governance.convert` is in the platform's log only, written once when the conversion of the upgrade completes,
  with the counts of grants, ceilings and time zones it converted. Reading a report is not audited; an export is.
- **Connections of the credential broker** ([connections guide](connections.md#7-audit)) are rows of the tenant's log,
  one per change, with resource type `connection`: `connection.create`, `connection.update`, `connection.delete`,
  `connection_credential.write` and `connection_credential.revoke`. No detail holds a secret. A change that discards the
  access token of a connection with client credentials says `grant_discarded`; a renewal of a token is not audited.
  A consent adds `connection_consent.start`, `.complete` (actor `anonymous`: whoever came back with the state),
  `.revoke` and `.revoke_service` (actor `host`), with no address but the host of the return and no secret.
  A stop by the platform or by the organization adds `connection.disable` and `connection.revoke`, rows of the tenant's
  log with the reason and the outside principal as actor (a row an organization writes names it); a request that finds
  nothing left to do writes none. The tenant's `connection.update` that enables a stopped connection says
  `stop_cleared` with who had stopped it.
- **OAuth applications of an organization** are rows of the **organization's** log:
  `organization_oauth_application.create`, `.update` (with `secret_changed` and `consents_voided`) and `.delete`;
  `organization_secret.reseal` is written when the worker seals a client secret again after a rotation.
- **Pseudonymization** ([guide](pseudonymization.md#11-what-is-audited)) writes rows of the tenant's log, with resource
  type `pseudonymization_scope` and the identifier of the scope: `pseudonymization.restore` (several rows above 200
  different tokens), `pseudonymization.export` (one row for each 200 tokens of a scope, committed before their values
  leave, with the tokens and their count), `pseudonymization.register`, `.remove`, `.erase` (one row for each scope of the group that lost
  something), `.retire`, `pseudonymization.similar_word` and `pseudonymization_scope.configure`; and, with resource type
  `pseudonymization_settings`, `pseudonymization_settings.update`. A refused strict restoration is a row with the
  outcome `failure`. A detail holds numbers and counts, never a value, a name of a scope or an identifier of yours, and
  no row has a reason. A change of the text export writes `export_enabled`, the host of the address and that headers were
  written or removed, never a path or a header; the destination of an organization is a row of the organization's log,
  `organization_pseudonymization_export.update` or `.delete`. Protecting is counted and not audited, apart from a similar word; a restoration of a scope that
  does not exist writes no row.
- **Policies of pseudonymization** ([guide](pseudonymization.md#14-policies)) write `pseudonymization_policy.create`,
  `.update` and `.delete` (resource type `pseudonymization_policy`), and `pseudonymization_binding.set` and `.clear`
  (resource type `service_account`). A detail holds names of policies, fixed words, labels and counts; `weakened` says
  in what a change protects less. Never a term, an allow value or an expression.
- Reading is not audited.

## 2. Reading and filtering

| Operation | Path | CLI |
|---|---|---|
| `listAuditEvents` | `GET /v1/tenants/{tenant}/audit-events` | `pandokos audit list --tenant T` |
| `getAuditHead` | `GET /v1/tenants/{tenant}/audit-head` | `pandokos audit head --tenant T` |
| `exportAuditEvents` | `GET /v1/tenants/{tenant}/audit-events/export` | `pandokos audit export --tenant T` |
| `listPlatformAuditEvents` | `GET /v1/platform-audit-events` | `pandokos platform-audit list` |
| `getPlatformAuditHead` | `GET /v1/platform-audit-head` | `pandokos platform-audit head` |
| `exportPlatformAuditEvents` | `GET /v1/platform-audit-events/export` | `pandokos platform-audit export` |

A list returns the newest rows first, by sequence number. Filters: `from` and `to` (RFC 3339, on
`occurred_at`, `to` excluded), `action` (exact, or a prefix that ends in a dot such as `member.`),
`resource_type`, `resource_id`, `actor_type`, `actor_id`, `outcome` (`success` or `failure`),
`request_id` and, for a tenant, `support_action_id` (the rows written under one support action). The
cursor of a page carries its filters: a following page must repeat exactly the filters of the first,
otherwise `400 invalid_request`. An event has every column of the row, `seq`, `prev_hash` and `hash` in
lower-case hexadecimal, `detail` as a JSON object and `detail_withheld` (section 5). Rows of failed
authentication (`auth.failure`) are returned as written, with `detail.listener` `inference` or `admin`.

## 3. The chain

Each tenant has one chain and the platform has one. A trigger of the database seals every row as it is
inserted, whoever inserts it (the administration and worker roles, the three functions of the gateway,
a migration), and takes the head of the chain under a lock until the transaction ends: rows of one
chain get consecutive numbers in commit order, and a row that is not inserted leaves the head as it was.

- **What is hashed.** Version 1 of the encoding (`pandokos-audit-v1`): the previous hash, the scope
  (`tenant:<tenant ID>` or `platform`), the sequence number, the row's ID, its time (UTC, microseconds),
  the actor type, ID and name, the key ID, the action, the resource type and ID, the outcome, the request
  ID, the reason, the support action ID, and the SHA-256 digest of the detail in a canonical form: every
  field is length-prefixed UTF-8, objects are sorted by key, numbers keep the text the database stores.
  The same definition is written in SQL (`audit_row_hash`) and in Go (`internal/kernel/auditchain`) and the two
  are tested against each other; nothing else computes it.
- **Hash of the detail, not its text.** The chain commits to the digest of the detail, which is what lets
  a reader verify a row whose detail it may not read (section 5).
- **The head and the anchor.** The head is the last sequence number and hash of the chain
  (`audit head` returns `seq` and `hash`). The anchor is the first row still kept (`anchor_seq`, 1 before
  any removal) and the hash of the row before it (`anchor_hash`, the hash of the last row retention
  removed, section 6; 32 zero bytes before any removal). The first row's previous hash is the anchor's.
- **Rows that existed before migration 0015** were sealed once by the migration, chain by chain, in the
  order of their time and ID. A chain therefore starts at the upgrade as far as proof goes: it shows
  nothing about whether those rows were intact before.

**How long an export may take.** The CLI sets no total time on an export, nor on the export that `audit verify`
reads: the server's limit of 15 minutes is the bound, and you can interrupt the command. It gives up when the server
sends nothing for 90 seconds (there is no flag; connecting and the TLS handshake have 10 seconds each). An export
that stalls or is cut ends with exit 1 and one of these messages:

| The export goes to | Standard error | What is left |
|---|---|---|
| `--out FILE` | `error: the export is incomplete: CAUSE; FILE was not written` | nothing: `FILE.partial` is removed, and a file cannot be resumed |
| standard output | `error: the export is incomplete: CAUSE; standard output holds a part of it` | the part already written: discard it |

`CAUSE` is `the server sent nothing for 1m30s`, `the server closed the stream before its end` (its 15 minutes are
over, for example), or what the connection reported. An export that the server cannot finish in 15 minutes is taken
in ranges, with `--from-seq` and `--to-seq`. The same holds for `pandokos organization audit export`.

## 4. `audit verify`

```sh
pandokos audit verify --tenant T [--expect-head HEX] [--from-seq N] [--file FILE]
pandokos platform-audit verify [--expect-head HEX] [--from-seq N] [--file FILE]
```

Without `--file` the command reads the head, then the export up to that head, through the API; with
`--file` it verifies an NDJSON export offline, with no server (`--tenant` then names the tenant's ID,
because the scope is part of every hash). The checks, row by row:

- the first row is the one asked for (`--from-seq` when it is given, the anchor otherwise) and the
  sequence numbers are contiguous from it, so a deleted oldest row is a break (`seq_gap`);
- each row's `prev_hash` equals the previous row's `hash`, and the first row's equals the anchor's when
  the export starts at the anchor (a `--from-seq` above the anchor, or an offline file without a head,
  says the link to the rows before it is not verified);
- each `hash` equals the recomputation (with `detail_digest` in place of the detail for a withheld row);
- the last row equals the head, and `--expect-head` when it is given.

The export stops at the head that was read first. **The verifier also reads the rows past that head**
from the list (rows written since the head was read, or put there by hand) and verifies them as the
continuation of the chain, so a row appended after the head without sealing is reported.

Output: `verified <n> rows, seq <a>..<b>, head <hash>` and exit 0; or one line per break,
`break at seq <n>: <reason>`, and exit 1:

| Reason | Meaning |
|---|---|
| `hash_mismatch` | the row's hash is not that of its content: the row was changed |
| `prev_mismatch` | the row does not point at the hash of the one before |
| `seq_gap` | rows are missing, or a number repeats |
| `anchor_mismatch` | the first row does not continue from the anchor |
| `head_mismatch` | the log ends before the head, or goes past it with rows that do not continue it |
| `expected_head_mismatch` | the last row is not the head given with `--expect-head` |

A malformed or truncated input is exit 1 with `invalid export: <what>`; a usage error is exit 2. When the export
read from the server stalls or is cut (section 3), the command prints the breaks found in the rows that arrived, then
`error: the export is incomplete: CAUSE`, and exits 1: the end of the log was not reached, so it says nothing of the
head and never says `verified`. A chain that the server cannot send in 15 minutes is verified in ranges: take each
with `audit export --from-seq N --to-seq M --out FILE` and check it with `audit verify --file FILE`.

## 5. Withheld details

The detail of a price action (`tenant_price.create`, `tenant_price.delete`,
`tenant.active_currency_update`: the actions whose detail holds a rate, an amount of a price list or the
active currency) is returned to a principal **without** `price_list:read` as `detail: {}`,
`detail_withheld: true` and `detail_digest`, the hex of the digest that the chain uses. An `owner` or
`tenant-admin` sees the detail; an `auditor` sees that a price changed, when and by whom, not the rate.
The verifier uses the digest, so a chain verifies from the export of a reader that cannot read the
detail. The export has the same rule.

## 6. Retention of the logs

`retention.audit_months` (default `24`; `0` keeps everything; 1 to 1200, a value below 12 is a start-up
warning) keeps the audit rows written since the start of the current UTC month minus that many months.
The worker runs the job at start and then every hour. For each tenant it removes the rows of the chain
**from its start** up to the first one that is not before the cut, which stays with all those after it, moves the anchor to the last removed row and writes
`audit.retention` in the same chain; the platform's log is treated the same way and writes
`audit.retention` too. The audit tables are not partitioned (a partitioned table could not keep the
unique keys of the unlimited-traffic rows, and the chain needs an anchor in any case), so retention
deletes rows through a function of the database that alone sets the switch `append_only` looks for
([database guide](database.md#20-grants-of-migration-0015)). Removal is for good: export and keep the
log first when it must be kept. The setting is installation-wide, not per tenant. A worker that runs with a value that nobody set
writes the warning `retention default in force` once at its start.

**The clock.** What is old is decided by the clock of the database: check it. While it differs from the clock of the worker by more
than a day, nothing is removed by months, in the usage records, the limit events and the logs, and the worker writes `retention failing` with
`error_class` `clock`. A wrong clock that both share, as on one machine, cannot be seen this way.

**A row out of order.** The rows of a chain are in the order in which they were written, and their times come from the clock of the
database. A row written while that clock was wrong stops the removal of its log: nothing that is to be kept goes with it, and
old rows can stay longer. One with a time years ago stays, with those after it, until every row before it is old. One with a time years ahead
stays, with those after it, until that time is old too. No command removes them earlier. To see it, ask for the rows before the cut, which is the start of
the current UTC month minus `retention.audit_months`: after a pass there are none in a log without such a row.

```sh
pandokos audit list --tenant acme --to 2024-12-01T00:00:00Z      # one tenant's log
pandokos organization audit list --to 2024-12-01T00:00:00Z       # an organization's, with its key
pandokos platform-audit list --to 2024-12-01T00:00:00Z           # the platform's
```

The row that stops the removal is the first one that an `export` of the log gives; compare its `occurred_at` with that of the next rows.

**People in the platform's log.** The platform's chain is never rewritten, so a name in it stays until retention removes its row. If
you have a duty to remove personal data, choose the value for it, above all before you set `0`.

## 6b. An organization that moved between cells

When an organization is [moved](organization-move.md) its chain and each tenant's are copied as they are: the hash covers the
organization or the tenant and the row, not the installation, so a head you kept before the move still verifies after it, from the
same anchor. The first row written at the destination in each chain is `organization.move_in` and `tenant.move_in`, the next link.
Each platform log is its own and is not moved; it records its side with the manifest digest and the cell names:
`organization.export_for_move` and `organization.move_out` at the source, `organization.move_in` at the destination. The re-wrap of the
organization's keys rewrites the manifest and so changes its digest, so the rows of the two moves carry both: `manifest_sha256`, the
manifest they read, and `source_manifest_sha256`, the manifest as it was exported, which is the `manifest_sha256` of
`organization.export_for_move`. Match the logs of the two cells by `source_manifest_sha256` (`organization.move_in` and `tenant.move_in` write
it in the organization's and the tenants' own logs too). After the release the source holds no row of the organization's or the tenants' logs; the
rows it wrote after the export are in the bundle's `tail`. The failures of a certificate-bound token (`auth.failure` on `token_issuer`, with the
reason, the listener and the subject, never anything of the certificate) are in the tenant's log, and a change of the
flag or of the authorities of an issuer is in the log of its owner: `token_issuer.update` with the member names and the
SHA-256 fingerprints of the authorities ([certificate-bound tokens guide](certificate-bound-tokens.md)).

## 7. Anchoring the head elsewhere

The chain is held in the database it protects. Whoever can write the tables can recompute every hash and
the head. What they cannot do is change the head you wrote down earlier, so keep heads **off the
installation**:

```sh
# daily, from a host that is not the installation, appending to a store that only appends
pandokos audit head --tenant T -o json >> /archive/audit-heads-T.jsonl
pandokos organization audit head -o json >> /archive/audit-heads-ORG.jsonl     # with a key of the organization
pandokos platform-audit head -o json >> /archive/audit-heads-platform.jsonl

# at the audit: the chain from the start must pass through the head you kept
pandokos audit verify --tenant T --expect-head <hash of a kept head>
```

`--expect-head` takes the hash of the *last* row the verification reads; to check an older kept head
verify an export that ends at its `seq` (`audit export --to-seq N`, then `verify --file`). A head kept
before a retention run stays valid for the rows after its `seq`: continue from the anchor.

## 8. What the chain proves, and what not

- **Proves**: a row that was changed, removed, inserted or moved by someone who did not recompute the
  rest of the chain is detected (`hash_mismatch`, `prev_mismatch`, `seq_gap`), as is a log cut short of
  the head.
- **Does not prove**: that rows were intact before the upgrade of migration 0015; that a row is true (it
  records what the product wrote); that nothing was removed from the end by someone who also moved the
  head, unless a head kept elsewhere is given; and it does not stop anyone, it makes alteration visible.
- **The residual risk**: a person who can write the tables of the database (the owner role, a superuser)
  can rewrite a whole chain and its head. Only an anchor kept elsewhere detects it
  ([security model](../architecture/security-model.md)).
- Audit writes of one tenant, and every write of the platform's log, are serialized by the lock of the
  head; this is the cost of consecutive numbers. On a small machine one tenant's log took about 330 changes a second, whatever
  the number of callers ([performance guide](performance.md#6-large-data)).
- **A row that can be missing.** The reseal of the client secret of an organization's sign-in provider (action
  `organization_signin_provider.reseal`) writes its row in the organization's log in the transaction of the reseal, and its
  row in the platform's log in a separate transaction after it. A crash between the two commits leaves the first and not the
  second; the organization's log is the complete record of the reseal. The chain of the platform's log stays valid.

## 9. The log of a deleted tenant

A tenant's log is **kept** when the tenant is deleted ([deletion guide](tenant-deletion.md),
[ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)), and sealed again:

- a closing row, `tenant.delete`, is appended;
- in every row, `actor_id`, `key_id` and `resource_id` become pseudonyms (a `resource_id` equal to the
  tenant's ID stays), and `actor_name`, `reason` and `detail` are emptied, because they hold sign-in
  names, addresses, labels and free text;
- `prev_hash` and `hash` are computed again, from the anchor, with the encoding of version 1; `seq`,
  `id`, `occurred_at`, `actor_type`, `action`, `resource_type`, `outcome`, `request_id` and
  `support_action_id` stay.

The result is an ordinary chain: `audit verify` and `platform-audit verify` check it with no change, and
nothing in a row says that it was rewritten. What says so is the platform's log, which is never
rewritten: the record `tenant.delete_complete` holds `anchor_seq`, `last_seq`, the number of rows, the
head before the rewrite (`original_head`) and the head after it (`resealed_head`). A tenant that exported
its log before the deletion holds rows that end before `original_head`; its export is its own evidence,
anchored by the head it read then.

**Reading it.** Two operations under `platform_audit:read`, for a tenant that is `deleted` only
(`409 invalid_state` before): `pandokos tenant deletion audit-head TENANT` and
`pandokos tenant deletion audit-export TENANT [--out FILE]`. `pandokos tenant deletion verify TENANT`
reads the deletion, the completion record and the kept log and checks them against both chains. Keep the
heads of the platform's log off the installation as section 7 says: a restore takes the platform's log
back with it.

**Retention** applies to the kept log like to any log (`retention.audit_months`): the oldest rows go, the
anchor moves, and the removal is recorded in the **platform's** log as `tenant.records_retention` (the
closed chain takes no row). A log that retention has emptied verifies as empty when the anchor is
`last_seq + 1`.

**What a rewritten log does not hold:** the platform's own chain is not rewritten, so it still names the
people who acted on the tenant (a user the platform manages is never deleted by a tenant's deletion);
audit retention bounds how long, 24 months by default. Such a user is disabled, not deleted
([sign-in guide](sign-in.md#4-what-is-stored-about-a-person)).
