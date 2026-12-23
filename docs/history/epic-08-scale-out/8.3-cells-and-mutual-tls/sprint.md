---
id: SPRINT-8.3
title: Cells and mutual TLS
epic: EPIC-8
release: v1.0
status: done
design: draft 2026-12-04
---

# Sprint 8.3 — Cells and mutual TLS

- Epic: [8 — Scale-out and deployment](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [8.2 — Kubernetes and split roles](../8.2-kubernetes-and-split-roles/sprint.md)
- Scope: the epic file, section 8.3, its risk ("moving credentials between cells with different keys needs an
  offline step"), what 8.1 and 8.2 handed over (§5.14) and the items the histories of epics 1 and 4 carry to 8.3.
  The maintainer stated no preference before this design: every significant choice is a decision of §8, and the
  trade-offs that are really open are the points of §12 with a recommendation.
- Risk class: **high** (a tool that copies and then removes a tenant's rows with triggers off; a guard on every
  tenant transaction of every installation; a new way to authenticate on the inference listener)
- Decisions implemented: [ADR 0016](../../../../docs/adr/0016-cells-pool-silo-bridge.md) (the pin, the bridge,
  the move), [0005](../../../../docs/adr/0005-data-plane-authentication.md) point 3 (mutual TLS),
  [0019](../../../../docs/adr/0019-configuration.md), [0008](../../../../docs/adr/0008-vault-envelope-encryption.md) and
  [0068](../../../../docs/adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md) (the data key
  is the only thing a key-encryption key wraps), [0065](../../../../docs/adr/0065-the-audit-hash-chain-reading-and-retention.md),
  [0045](../../../../docs/adr/0045-trusted-token-issuers.md) (the model the certificate tables follow),
  [0082](../../../../docs/adr/0082-rolling-minor-upgrades-the-mechanism.md) (migration `0019` is additive).
- Decision records changed by this sprint: new **ADR 0084** (the pin of a silo cell and the bridge; **amends**
  ADR 0016 and ADR 0067 point 6), new **ADR 0085** (the move of a tenant between cells; **amends** ADR 0016
  "documented export and import procedure", ADR 0067 point 5, ADR 0029 and ADR 0069 "not importable"), new
  **ADR 0086** (mutual TLS: certificate scopes and mappings; **refines** ADR 0005 point 3); history lines on
  0005, 0016, 0019, 0029, 0045, 0055, 0062, 0066, 0067, 0069, 0083. Text in [plan.md](plan.md), part E.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled silently
([planning/README.md](../../../../planning/README.md)). The design was written at commit
`de18fe2` (`git rev-parse --short origin/main`, 2026-12-04); what was verified by command is §12.

| Given by the epic and the earlier sprints | Designed in |
|---|---|
| Pinned cell: refuses any tenant but its own at start-up and on every request | §5.1, §5.2, T-1284 to T-1293 |
| Bridge guide: routing tenants to cells at the edge | §5.3, T-1294, T-1295 |
| Procedure and tooling to move a tenant between cells, pool to silo and back | §5.4 to §5.8, T-1296 to T-1314 |
| Credentials across cells with different keys: offline step or re-entry | §5.6, D-12, T-1302, T-1303, T-1307 |
| Audit continuity | §5.7, T-1308 |
| Client-certificate authentication mapped to service accounts, SPIFFE IDs included | §5.9 to §5.12, T-1315 to T-1334 |
| Trust anchors; revocation and rotation; the load balancer | §5.9, §5.13 |
| 8.2: a cell is a release of the chart with its own database and store prefix; certificates through an ingress that passes TLS through | §5.13, T-1335 to T-1337 |
| 8.1: a move moves nothing of the counters | §5.5 |
| Exit: a silo cell rejects a valid credential of another tenant | T-1290, T-1293 |
| Exit: a tenant moved from pool to silo keeps its identifiers, configuration and usage history | T-1312 |

## 1. Outcome

A cell whose configuration names one tenant (`tenancy.pinned_tenant`) is a **silo**: no process of it starts
while its database holds any other tenant, no transaction is opened for another tenant by any code path, a valid
credential of another tenant is refused like an unknown one, and no tenant can be created in it. A cell without
the key is a pool cell, as every installation is today.

An operator moves a tenant between two cells with `pandokos tenant-move`: `export` at the source writes a bundle
of the tenant's rows as they are; `rewrap` moves its data keys from the source's key-encryption key to the
destination's, on a host where both keys are reachable and no database is; `import` at the destination writes
the rows back, identifiers, timestamps, ledger and audit chain included, and proves it by exporting again and
comparing digests; `release` removes the tenant from the source once the import's receipt exists. The tenant's
virtual keys, configuration, usage history and audit log are the same in the new cell, its provider credentials
decrypt there, and the same commands bring it back.

A bridge is a pool cell and silo cells behind an edge that routes each tenant's host name to its cell. The guide
gives the edge's rules, the cut-over step of a move and a reference configuration; the API is the same in every
tier, which a differential test holds.

A workload authenticates to the inference API with a client certificate: the listener verifies it against the
installation's client authorities at the handshake, the platform says which identities (a SPIFFE ID or another
URI, or a DNS name) belong to which tenant, and the tenant maps an identity to a service account. A request that
carries a key or a token is authenticated by it alone; the certificate is the credential only when the request
carries none.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| `tenancy.pinned_tenant`, `tenancy.cell_name`; the pin in `store`, `authn`, the administration API, the start sequence and a periodic check | §5.1, §5.2 |
| The bridge: host routing at the edge, a reference edge configuration, the differential test of the tiers | §5.3 |
| `pandokos tenant-move export`, `rewrap`, `import`, `verify`, `release`; the bundle format; the transfer user | §5.4 to §5.8 |
| Migration `0019`: certificate scopes and mappings, their lookup and audit functions, their erasure, `cell_other_tenants`, `ensure_usage_partitions_range` | §5.11 |
| Mutual TLS on the inference listener: `listeners.inference.tls.client_ca_file`, `client_max_lifetime`; identities; which credential a request is authenticated by | §5.9, §5.10 |
| Ten operations of the administration API, two CLI commands, the declarative document and the tenant export with the two new kinds | §5.12 |
| The chart: `tls.inference.clientCA`, a silo values file | §5.13 |
| Guides: cells (new), tenant move (new), mutual TLS (new); TLS, load balancer, Kubernetes, deployment, configuration, database, backup, vault, tenant deletion, tokens, keys; the references; ADR 0084 to 0086 | plan, part E |

### Not in scope

| Item | Where it belongs |
|---|---|
| Creation, scaling or removal of cells; a fleet API across cells; automatic routing; an operator | not planned (ADR 0016) |
| A client certificate forwarded in a header by a proxy that ends TLS (RFC 9440 `Client-Cert`, `X-Forwarded-Client-Cert`) | not built (D-22, O-7): the gateway never reads such a header |
| Certificate revocation lists and OCSP | not built (D-23); short lifetimes, the mapping, the scope and the authority bundle are the controls |
| Mutual TLS on the administration listener; tokens bound to a certificate (IAM-16) | later (O-12); IAM-16 is "later" in the requirements |
| Trust anchors registered through the API or per tenant | not built (D-18): the bundle is configuration |
| Reload of the authority bundle or of the listener certificate without a restart | epic 10 (8.2 O-7): a rolling restart |
| Limit rules whose subject is a certificate mapping | not built (O-17); a mapped service account has its limits |
| A principal kind `certificate` in the ledger | needs a constraint replaced, which a rolling migration may not do (D-25, O-10) |
| Moving prices, price imports, platform keys, platform roles, sessions, idempotency keys | stay with the cell (§5.5) |
| Moving a tenant between cells at different schema versions | refused; both cells are upgraded first |
| An encrypted bundle | not built (O-13): it holds no clear secret and is handled as a backup |
| Kubernetes authentication to the key service | epic 10 (8.2 O-8) |

## 3. Requirements claimed

| ID | Requirement ([requirements](../../../../docs/requirements/README.md)) | Claimed as | Evidence |
|---|---|---|---|
| OPS-06 | "Isolation tiers: *pool* (shared cell, the default), *silo* (a cell that serves exactly one tenant and refuses any other), *bridge* (a platform with both). The API contract is the same in every tier" (S, R5) | met | T-1284 to T-1295, T-R117 |
| OPS-07 | "Moving a tenant between pool and silo is a documented operator procedure" (C, R5) | met, with tooling | T-1296 to T-1314, T-R118 |
| IAM-15 | "Callers can authenticate with mutual TLS; the certificate identity (including a SPIFFE ID) maps to a service account" (S, R5) | met on the inference listener | T-1315 to T-1334 |
| SEC-02 (touched) | "The replay exposure of each authentication mechanism is documented … sender-constrained options are IAM-15 and IAM-16" | the certificate path is the first sender-constrained one; the security model says so | plan E, T-R120 |
| TEN-02, IAM-07 (touched) | the tenant comes from the credential | a certificate identity selects one tenant through a scope the platform wrote | T-1320, T-1321, T-1326 |
| VLT-14 (touched) | no secret in any output | the bundle, the tool's output, the re-wrap | T-1301, T-1302, T-1314 |
| AUD-03, AUD-01 (touched) | the audit log is complete and verifiable | a moved chain verifies and continues | T-1308 |
| OPS-13 (touched) | upgrade from the previous minor | migration `0019` rolls | T-1318 |

## 4. Repository layout

```
internal/tenant/pin.go            Pin: the tenant a cell is pinned to, or none
internal/store/tx.go              the pin in WithTenant, ActInTenant, InTenant and Provision; ErrTenantNotPinned
internal/config/tenancy.go        tenancy.pinned_tenant, tenancy.cell_name; the client-certificate keys in config.go
internal/authn/certificate.go     identity of a certificate; the certificate path; its caches
internal/authn/pin.go             the pin applied to every principal
internal/server/server.go         ClientCAs and VerifyClientCertIfGiven on the inference listener
internal/gateway/handler.go       which credential a request is authenticated by
internal/admin/certificates.go    ten operations
internal/tenantmove/              inventory.go (the tables and their static statements), bundle.go (manifest,
                                  files, digests), export.go, rewrap.go, import.go, verify.go, release.go
cmd/pandokos/tenantmove.go        the five sub-commands
cmd/pandokos/cellpin.go           the check at start and the job cell-pin-check
internal/store/migrations/sql/0019_cells_mutual_tls.sql
deploy/compose/bridge/            haproxy.cfg: the reference edge of the bridge guide
deploy/helm/pandokos/             tls.inference.clientCA; ci/silo.yaml
test/cells/                       two installations and a test edge (needs PostgreSQL and Valkey; in make test)
test/testcert/                    client certificates with URI and DNS names
docs/operations/cells.md, tenant-move.md, mutual-tls.md
docs/adr/0084-…, 0085-…, 0086-…
```

## 5. Architecture

### 5.1 The pin

| Key | Type, default | Scope | Meaning |
|---|---|---|---|
| `tenancy.pinned_tenant` (`PANDOKOS_TENANCY_PINNED_TENANT`) | tenant ID, empty | installation | The one tenant this cell serves. Empty: a pool cell. Read by `serve`, `config check` and `tenant-move` |
| `tenancy.cell_name` (`PANDOKOS_TENANCY_CELL_NAME`) | `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`, empty | installation | A name for the cell, written in the start line, in a move's manifest and in the audit rows of a move. It appears in no metric and no span |

The pin is the tenant's **ID** (D-1): a name can be changed through the API and an ID cannot, and a moved tenant
keeps its ID. Validation: a value that is not a canonical UUID is a problem of the key; with a pin,
`tokens.admin_listener` and every other key keep their meaning. Both keys are in the settings fingerprint of
the member registry (8.1), so two instances that disagree are reported like any installation setting.

`tenant.Pin` is a value type: the zero value is a pool cell and allows every tenant; `tenant.PinTo(id)` allows
`id` only. `Pin.Allows(id tenant.ID) bool`, `Pin.Pinned() bool`, `Pin.ID() tenant.ID`. It is built once from the
configuration and handed to `store.Open`, `authn.New` and the administration server; nothing reads the
configuration key again.

**The four places it is enforced** (D-2). The first is the guarantee; the other three exist so that a refusal
has the right answer and is seen.

| # | Where | What happens to another tenant | Answer |
|---|---|---|---|
| 1 | `store.DB`: `WithTenant`, `ActInTenant`, `Provision`'s `bind`, and `store.InTenant` (the transaction carries the pin of its pool) | `store.ErrTenantNotPinned` before a connection is taken or a statement is sent | whatever the caller makes of an error it does not expect: `500`, a failed job step, an error line; counted (`guard="store"`) |
| 2 | `authn.Authenticator.Authenticate` and `AuthenticateCertificate`: after any mechanism produced a principal, and in the key path as soon as the directory named the tenant | `*authn.Failure{Reason: "tenant_not_pinned"}` with no tenant: nothing is written in that tenant's audit log | inference: the family's `unauthenticated` error, `401`; administration: `unauthenticated` |
| 3 | The administration server's `decide`: the tenant named by the path of a tenant-scoped operation, for every principal (a session, a platform key, a support action) | `not_found` | `404`, as for a tenant that does not exist |
| 4 | `createTenant` | refused before `Provision` | `409` with the new problem code `cell_pinned` |

Platform principals, platform-scope transactions and the unscoped key lookup are not tenants and pass. A
platform-level token issuer that asserts another tenant is refused at place 2. Place 1 also stops every job:
the worker's loops over tenants (fold, retention, rollup, deletion, re-wrap, relay) call `WithTenant` and get the
error for a tenant that should not be there, log it once per pass and go on with the next.

`store.Options` gains `Pin tenant.Pin`; `store.ErrTenantNotPinned = errors.New("store: the tenant is not the one this cell is pinned to")`.
`authn.Options` gains `Pin tenant.Pin`; `authn.ReasonTenantNotPinned = "tenant_not_pinned"`.

### 5.2 At start and while running

A pinned process, of any role, calls `pandokos.cell_other_tenants(pin)` (migration `0019`, §5.11) after the
schema check and before it opens a listener or registers a job. The function returns the number of rows of
`tenant` whose ID is not the pin, **in any state**: the kept records of a deleted tenant are another tenant's
data at rest, and a cell that holds them is not a silo (D-3).

- More than zero at start: the line `pinned cell holds other tenants` (error, `other_tenants`), exit code 1.
- Zero, with or without the pinned tenant itself: the process starts. A silo whose tenant has not arrived yet
  is an empty cell that can only receive that tenant.
- The job `cell-pin-check` (role: every; 60 s; first run at start) repeats the call. More than zero: the same
  line at each run, the gauge M77, and the readiness check `cell` fails, so `/readyz` answers `503` until the
  count is zero again (D-4, O-4). A database error leaves the last verdict.

**A new tenant in a silo** (D-5). IDs are made by the database, so a tenant cannot be created with a chosen ID.
A silo's tenant arrives by a move, or the cell is started without the pin, the tenant is created, the key is
set to the ID the creation returned and the cell is restarted. The guide gives both; no route takes an ID.

Lines (log reference): `cell tier` (info, at start: `tier` `pool` or `silo`, `cell` the name);
`pinned cell holds other tenants` (error: `other_tenants`); `tenant refused by the cell pin` (warn: `guard`,
`request_id` when there is one). None names a tenant (ADR 0055).

Metrics: **M76** `pandokos.cell.refusals` (counter, `{refusal}`, attribute `pandokos.cell.guard`: `store`,
`authn`, `admin`, `create`): each refusal by the pin. **M77** `pandokos.cell.other_tenants` (gauge, `{tenant}`,
read at collection): the last count of `cell-pin-check`; absent in a pool cell.

### 5.3 The bridge

Product support is the pin and nothing else (D-6). A bridge is made of:

1. **One host name per siloed tenant**, for the inference API and for the administration API, and one for the
   pool: `acme.llm.example.com` and `acme.admin.llm.example.com` to the silo, `llm.example.com` and
   `admin.llm.example.com` to the pool. A tenant's callers and administrators are given the host of their cell;
   a tenant moved to a silo changes host, or the pool's host keeps routing by the rules below.
2. **An edge the platform operates** that maps a host to a cell's load balancer. It can be DNS alone (the host
   resolves to the cell) or a proxy with a host map. The edge decides by host name only: it never reads a
   credential, and a credential cannot be routed on (a virtual key is opaque; a token would have to be trusted
   before it is verified). Routing by a header the caller sets is not offered: an unmodified provider SDK
   cannot send one (ADR 0005).
3. **Each cell behind the edge as the load-balancer guide already requires** (ADR 0079): no buffering, the
   timeouts, the readiness probe. With mutual TLS the edge passes TLS through to the cell by SNI (§5.13).
4. **A wrong route fails closed.** A credential presented to a cell that does not hold its tenant is unknown
   there: `401`. Nothing tells the caller which cell would have accepted it.

The repository ships `deploy/compose/bridge/haproxy.cfg`: a TLS-terminating frontend with a host map file and a
default backend (the pool), and a second frontend in TCP mode that routes by SNI without ending TLS. It is a
reference to read, not a deployment; T-1295 checks that the pinned HAProxy accepts it.

**The same API in every tier.** `test/cells` runs the script of `test/topology` (administration and inference,
call by call) against a pool cell and against a silo cell, each through a test edge that routes by host, and
compares the two transcripts (T-1294). The only differences allowed are the ones the pin makes: `createTenant`
and another tenant's routes.

### 5.4 Moving a tenant: the shape

```
source cell                      operator's host                    destination cell
-----------                      ---------------                    ----------------
tenant suspend (API)
tenant-move export  ──bundle──▶  tenant-move rewrap  ──bundle──▶    tenant-move import   (tenant arrives suspended)
                                 (both key-encryption keys,         tenant-move verify   (optional, any time)
                                  no database)                      edge: host → destination
                                                                    tenant resume (API)
tenant-move release ◀──────────────── receipt.json ────────────────
```

The move is an **owner-side** operation (D-7): it reads and writes below the API, because the API never returns
a sealed secret, a key's hash or a password hash, cannot set an identifier or a timestamp, and the platform
reads no usage (ADR 0054). The tenant export of ADR 0069 stays what it is, the tenant's own copy; it is not the
move's input.

**The transfer user** (D-8). `export`, `import`, `verify` and `release` connect to `database.direct_address`
as a database user that the operator's database administrator creates for the move and drops after it:

```sql
CREATE ROLE acme_transfer LOGIN INHERIT BYPASSRLS IN ROLE pandokos_owner PASSWORD '…';
GRANT SET ON PARAMETER session_replication_role TO acme_transfer;
-- after the move:
REVOKE SET ON PARAMETER session_replication_role FROM acme_transfer; DROP ROLE acme_transfer;
```

Forced row-level security binds the schema owner too (ADR 0027), and the insert triggers stamp identifiers and
times, seal audit rows with a new place in the chain and emit an event for every usage record: a verbatim copy
needs neither. `BYPASSRLS` lets the tool read the tenant's rows of the global tables; `session_replication_role
= replica`, set with `SET LOCAL` inside the import's and the release's transaction, turns the triggers off for
that transaction alone, with no lock and no effect on any other session. The owner could already do both with
`ALTER TABLE … DISABLE TRIGGER` and `NO FORCE ROW LEVEL SECURITY`, at the price of locks on a live pool; the two
grants add no power the owner lacks, only a way that disturbs nobody. No migration adds a policy or a setting
for the move, and no runtime role gains anything. The user and its password are flags of the command
(`--user`, `--password-file`), never configuration keys. Each command first checks `rolbypassrls` and
`has_parameter_privilege(current_user, 'session_replication_role', 'SET')` and stops with the statement to run
when one is missing.

In replica mode foreign keys are not checked either. The tool makes up for it three ways: the preflight (§5.6),
the unique and check constraints, which stay on, and the verification that ends every import (§5.6).

**Statements are constants** (D-9). Each table of the inventory has one export statement
`COPY (SELECT * FROM pandokos.<t> WHERE <tenant filter> ORDER BY <primary key>) TO STDOUT` and one import
statement `COPY pandokos.<t> FROM STDIN`, both string constants in `internal/tenantmove/inventory.go`. The
tenant filter is `tenant_id = (SELECT pandokos.current_tenant_id())` (or the table's own form of it, §5.5): the
tenant comes from `app.tenant_id`, which the tool sets with a bound parameter, never from text put into a
statement. This is the exception to "queries are sqlc's" that ADR 0085 records: `COPY` cannot be prepared, and
sqlc does not model it. `SELECT *` and a column-less `COPY FROM` are safe because both cells must be at the same
schema: the manifest carries the migration ledger (version, name, checksum of every row) and the import refuses
a ledger that differs in any row.

### 5.5 What moves

`internal/tenantmove.Inventory` is the list below, in this order. A database test (T-1296) fails when a table of
the schema that has a `tenant_id` column, or a foreign key that leads to one, is in none of the classes.

| Class | Tables | Rule |
|---|---|---|
| **record** (moved as they are; must be equal at release) | `tenant` (the row), `tenant_data_key`, `service_account`, `tenant_role`, `role_assignment`, `provider_credential`, `virtual_key`, `trusted_issuer`, `certificate_scope`, `certificate_mapping`, `platform_issuer_tenant`, `subject_mapping`, `limit_rule`, `platform_limit_rule` (the tenant's rows), `model_tenant_grant`, `tenant_model_restriction`, `metadata_key_policy`, `tenant_price_version`, `tenant_price_rate`, `app_user`, `local_account`, `user_identity` (users the tenant manages: `app_user.tenant_id`), `membership`, `membership_role`, `support_action`, `outbox_event`, `usage_record`, `limit_event`, `audit_event`, `audit_chain` | byte-for-byte: every column, identifiers and timestamps included |
| **state** (moved; may change at the source after the export) | `event_destination`, `outbox_stream`, `outbox_dead_letter`, `usage_rollup`, `usage_rollup_state` | as records, but not compared at release: the worker of the source may still deliver an event or roll up a day |
| **dependency** (platform rows the tenant's rows point at) | `provider`, `provider_endpoint`, `model` (every model the tenant can see: availability `all`, or `selected` and granted to it), `platform_issuer` (those that list the tenant) | carried with their identifiers; at import a row is inserted when neither its ID nor its natural key exists, left alone when both match, and a conflict (same name, another ID; same ID, another name) stops the import before anything is written |
| **rebuilt** (derived) | `virtual_key_directory`, `issuer_directory`, `membership_directory`, `event_destination_directory` | not in the bundle; one static `INSERT … SELECT` each from the imported rows |
| **excluded** | `idempotency_key`, `user_session`, `signin_throttle`, `oidc_login`, `platform_role_assignment`, `tenant_deletion`, `tenant_closed`, `price_version`, `price_rate`, `price_import`, `platform_key`, `kek_version`, the platform's chain and outbox | stay with the cell. A tenant with a row in `tenant_deletion` or `tenant_closed` cannot be moved |

Consequences the guide states:

- **Identifiers.** The tenant, its service accounts, keys (the public ID and the hash of the secret: the same
  key authenticates in the new cell), credentials, issuers, mappings, rules, roles, members, destinations and
  every ledger and audit row keep their IDs. Model and provider IDs are kept through the dependencies, so limit
  rules and period counters that name a model still mean it.
- **Counters.** Nothing of the counter store moves (8.1): the destination loads the tenant's period counters
  from the ledger it now holds, at the tenant's first request. Concurrency and rate windows start empty.
- **Prices.** The platform's prices are the cell's. Recorded costs are in the ledger and do not change;
  `price_version_id` of an old record may name a platform price version the new cell does not have. The
  tenant's own price lists move.
- **People.** Users the tenant manages move with their password hashes and identities; they sign in again
  (sessions do not move). A membership of a user the platform manages moves only if a user with the same ID
  exists at the destination; otherwise it is dropped and listed in the import's report.
- **Events.** The event log and each destination's cursor move, so delivery continues where it stopped. An
  event delivered by the source between the export and the cut-over is delivered again by the destination with
  the same event ID (delivery was already at-least-once, ADR 0070).

### 5.6 The bundle and the five commands

The bundle is a directory, written through `DIR.partial` and renamed at the end, every file mode 0600:

```
manifest.json            format "pandokos-tenant-move", version 1; tenant_id, tenant_name; created_at;
                         source {cell_name, pandokos_version, schema: [{version, name, checksum}]};
                         files: [{table, class, file, rows, sha256}]; audit_head {seq, hash, anchor_seq};
                         data_keys {provider, kek_versions: [...], rewrapped_at, rewrapped_for {cell_name, kek_version}};
                         usage {first_month, last_month}
tables/<table>.copy      the COPY text of one table, in inventory order
receipt.json             written by import: manifest_sha256, destination {cell_name, pandokos_version},
                         imported_at, rows by table, audit_head after the import, dropped {memberships, …}
```

A file holds no clear secret: virtual keys are hashes of 256-bit secrets, credentials and webhook secrets are
sealed under the data key, the data key is wrapped, passwords are memory-hard hashes. It does hold the tenant's
usage metadata, audit details and people, and, with the key-encryption key, it opens the tenant's credentials:
it is kept and destroyed like a backup of the tenant (ADR 0068), and the guide says to destroy it when the move
is over. The manifest's digest (`sha256` of `manifest.json`) names the bundle in every audit row and in the
receipt.

```
pandokos tenant-move export  --config F --user U --password-file P --tenant ID --out DIR
pandokos tenant-move rewrap  --from-config SRC --config DST --bundle DIR
pandokos tenant-move import  --config F --user U --password-file P --bundle DIR [--without-secrets]
pandokos tenant-move verify  --config F --user U --password-file P --bundle DIR
pandokos tenant-move release --config F --user U --password-file P --bundle DIR --confirm NAME
```

Exit codes: 0 done; 1 failed, nothing changed (every command is all-or-nothing); 2 usage; 3 refused by a
preflight, with each reason on its own line. `-o json` prints the report. No command prints a secret, and none
takes one on the command line.

**`export`** (source). Preflight: the transfer user's two rights; the tenant exists, is `suspended`, has no
deletion row and is not closed. Then one `REPEATABLE READ READ ONLY` transaction (one snapshot for every file
and for the head) copies each table through a SHA-256 writer. After the files, outside that transaction, one row
`tenant.export_for_move` in the platform's audit log (actor `host`, detail: the manifest digest, the row counts,
the tenant's head). Nothing is written in the tenant's own log, so that the bundle is the tenant's last state.

**`rewrap`** (anywhere both key-encryption keys can be reached; no database). `--from-config` is the source
cell's configuration, `--config` the destination's; only the `vault.kek.*` keys of each are read, through the
same `buildKeyProviders` as `serve`. For each row of `tables/tenant_data_key.copy`: unwrap with the source
provider under `vault.DataAAD(tenant, version)`, wrap with the destination provider under the same associated
data, replace `kek_version` and `wrapped_key` in the row. Then every sealed credential and webhook secret of
the bundle is opened in memory with the unwrapped data key and the credential's stored fingerprint is compared:
a bundle whose secrets do not open is not written. The file is rewritten through a temporary name, the
manifest records the new digest and `rewrapped_for`, and the old digest stays in `data_keys.source_sha256`.
Running it again for the same destination changes nothing. The clear data key lives in the process's memory
for the run and is in no output (`vault.DataKey` already redacts itself).

**`import`** (destination). Preflight, each failure a line, nothing written:

| Check | Refusal |
|---|---|
| The ledger of the manifest equals the destination's, row by row | `schema differs: upgrade both cells to the same version` |
| The cell is not pinned, or is pinned to this tenant | `the cell is pinned to another tenant` |
| No `tenant` row with this ID in any state, no `tenant_closed` row; no other tenant with this name | `the tenant exists here`, `the name is taken` |
| Dependencies: no conflict of ID and natural key (§5.5) | one line per row |
| No `certificate_scope` that overlaps one of the bundle's; no `(issuer, audience)` of the bundle already in `issuer_directory`; no user of the bundle whose ID or user name exists | one line per row |
| Every data key's `kek_version` is the destination's active version and unwraps with the destination's provider | `the data keys are wrapped by a key this cell does not hold: run tenant-move rewrap, or import --without-secrets` |

Then: the monthly partitions of `usage.first_month` to `usage.last_month` are created
(`ensure_usage_partitions_range`, its own transaction); one transaction sets `app.tenant_id`, sets
`session_replication_role = replica`, inserts the missing dependencies, copies every file, rebuilds the four
directories, and, still inside it, **exports the tenant again into SHA-256 writers and compares every digest
with the manifest** (the dependency files are compared row by row for the rows the bundle has). A difference
rolls everything back. After the commit, with triggers on: one row `tenant.move_in` in the tenant's own log (it
takes the next place in the chain, §5.7) and one in the platform's, `pg_notify('pandokos_cache', 'tenant:<id>')`,
and `receipt.json`. The tenant arrives in the state it was exported in, `suspended`; the operator resumes it
through the API once the edge points at the destination.

`--without-secrets` is the path of re-entry by the tenant (§5.7, D-12): the data keys, the event destinations
and their dead letters are not imported, and every credential arrives `revoked` with no secret
(`state_changed_by` `platform`, `state_reason` `moved without its secret`). The report lists what was left
behind.

**`verify`** (either cell). The comparison of the import, alone: exports into digests and compares the record
files with the manifest. It answers "is this cell's copy of the tenant the bundle?", which is true at the
destination until the tenant is resumed and at the source until it is released.

**`release`** (source, last). Preflight: `receipt.json` is in the bundle and names this manifest; the tenant is
still `suspended`; `--confirm` is the tenant's name; `verify` passes for every **record** file (a usage record
written after the export, a key created since, a resumed tenant: refused, export again). One table is compared
as a prefix: `audit_event` up to the manifest's head, because a refused credential of the suspended tenant
still writes `auth.failure` rows at the source. Rows after the head are saved as `DIR/tail/audit_event.copy`
and counted in the platform's row; they are the source's last words about the tenant and are not appended at
the destination, whose chain has already continued. `audit_chain` is not compared. Then one transaction in
replica mode deletes the tenant's rows of every moved and rebuilt table, its excluded rows that name it
(`idempotency_key`, sessions of its users), and the `tenant` row, in the reverse of the inventory order, each a
constant `DELETE … WHERE <tenant filter>`; counts every table that has a `tenant_id` column for that tenant
(the list comes from the catalogue; the count must be zero or the transaction rolls back); and writes
`tenant.move_out` in the platform's log with the manifest digest, the receipt's destination and the rows removed
by table. Dependencies and other tenants are never touched. Nothing of the tenant is kept at the source: it
moved, it was not deleted (D-11), and it can be imported there again later.

### 5.7 Credentials across two keys, and the audit chain

**Credentials** (D-12). A key-encryption key wraps one thing, the tenant's data keys (ADR 0008); everything
else is sealed under a data key with associated data that names the tenant, the object and the key version
(`DataAAD`, `credentialAAD`, `namedAAD`) and no cell. So moving a tenant between two key-encryption keys is
re-wrapping a handful of rows, with the `Wrap` and `Unwrap` of the provider interface that the rotation of
ADR 0068 already uses. The alternatives, and why they lost:

| Path | What it costs |
|---|---|
| **Offline re-wrap (`tenant-move rewrap`), chosen as the procedure** | Both keys reachable from one host for the run. With local keys: two files. With a key service: a token for each. The step is checked before the bundle is written (fingerprints) and again by the import |
| The destination holds the source's key as an unwrap-only version and its worker re-wraps (the rotation mechanism) | A silo's runtime would hold the pool's key, which wraps every pool tenant's data keys: the opposite of a silo |
| Re-entry by the tenant (`import --without-secrets`), kept as the fallback | Credentials come back revoked and are created again with new IDs; a virtual key pinned to a credential stays pinned to a revoked one and must be issued again (a pin is fixed at issue); webhook destinations are created again, with new secrets for the receivers |

The epic's risk said re-entry is the path if the offline step proves error-prone. It is the fallback, not the
procedure, because it is the one that loses identifiers.

**The audit chain** (D-13). A row's hash covers `'tenant:' || tenant_id`, the row's own columns and the previous
hash (ADR 0065): nothing of the installation. The tenant's `audit_event` rows and its `audit_chain` head are
copied as they are, so the chain verifies at the destination from the same anchor to the same head, and a
verification made before the move (a head saved by the tenant, an export's manifest) still holds after it. The
first row written at the destination, `tenant.move_in` (actor `host`; detail: manifest digest, source and
destination cell names), is sealed by the ordinary trigger at `seq = head + 1` over the moved head: the move is
itself a link of the chain. The platform's chains are not moved; each records its side: `tenant.export_for_move`
and `tenant.move_out` at the source, `tenant.move_in` at the destination, all with the manifest digest, so the
two cells' logs can be matched.

### 5.8 What a move does not do

It does not route (the edge does), does not suspend or resume (the API does, audited as today), does not copy
the counter store, and does not run while the tenant serves: the tenant is suspended from before the export
until after the import, and the guide gives the order and what to wait for (the longest request and the
ledger's flush, before exporting). The size of the outage is the size of the ledger; 10.1 measures it.

### 5.9 Mutual TLS: the listener and the trust anchors

| Key | Type, default | Scope | Meaning |
|---|---|---|---|
| `listeners.inference.tls.client_ca_file` (`PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_CA_FILE`) | path, empty | instance (a path, like the other files of the listener) | PEM bundle of the certificate authorities whose client certificates the inference listener accepts. Set: mutual TLS is on. Needs `cert_file` and `key_file` of the same listener |
| `listeners.inference.tls.client_max_lifetime` (`…_CLIENT_MAX_LIFETIME`) | duration, `0` | installation | Longest validity (`NotAfter − NotBefore`) a client certificate may have; `0`: no bound; otherwise 1m to 8760h |

The bundle is read when `serve` starts, by a process with the gateway role only. Start refuses a file that
cannot be read, holds no certificate, or holds a certificate that is not an authority (`IsCA`) or is not valid
now; it warns 14 days before the first one expires (`client certificate authority expires soon`) and says
`client certificates accepted` (info: `listener`, `authorities`). A change of the bundle needs a restart,
which a rolling restart gives without a dropped stream (8.2); so does the listener's own certificate.

The inference listener's TLS configuration gains `ClientCAs` and `ClientAuth: tls.VerifyClientCertIfGiven`
(D-17): a caller without a certificate connects as before and uses a key or a token, so one listener serves
both; a caller that presents a certificate must present one that chains to the bundle, with the client-auth
usage, or the **handshake** fails. The administration and health listeners never ask for a certificate.

The trust anchors are configuration, not data (D-18): whoever may write them decides who can authenticate at
all, the handshake happens before any tenant is known, and a wrong anchor is an installation-wide exposure.
Which identities under those anchors belong to which tenant is data, written by the platform (§5.11).

**Revocation and rotation** (D-23). There is no revocation list and no OCSP. What ends a certificate's access:

| Event | Control | Bound |
|---|---|---|
| A workload's certificate is renewed | nothing to do: the mapping names the identity, not the certificate | none |
| A workload must lose access | delete its mapping, or disable its service account | `cache.principal_ttl`, as for a key (notification, then the cache lifetime) |
| A tenant's whole scope must stop | the platform disables the scope (`enabled: false`) | the same |
| A stolen certificate | its remaining lifetime, unless the mapping is deleted; `client_max_lifetime` refuses long-lived certificates at all | the certificate's `NotAfter` |
| A compromised or retired authority | remove it from the bundle, rolling restart | the restart |
| An authority is replaced | add the new one to the bundle, restart, re-issue, remove the old one, restart | none: both are accepted in between |

The validity of the certificate is checked on **every request**, not only at the handshake: a connection kept
open past `NotAfter` stops authenticating (`certificate_expired`).

### 5.10 Identity, and which credential authenticates a request

**The identity of a certificate** (`authn.CertificateIdentity(leaf *x509.Certificate) (kind, identity string, err error)`, D-19):

1. With one or more URI names: exactly one, or `ambiguous_identity` (a SPIFFE X.509 SVID has exactly one). The
   identity is kind `uri`: scheme and host in lower case, the path as it is. A URI with user information, a
   port, a query or a fragment, or longer than 2048 bytes, is `identity_not_acceptable`.
2. Otherwise, with one or more DNS names: exactly one, or `ambiguous_identity`. Kind `dns`, in lower case,
   without a trailing dot; a wildcard name is `identity_not_acceptable`.
3. Otherwise `no_identity`. The subject's common name is never an identity, and neither is a fingerprint: an
   identity must survive the renewal of the certificate.

A SPIFFE ID is a URI identity (`spiffe://trust-domain/path`); nothing is special about the scheme.

**Which credential** (D-20). The request's native credential header is read as today.

| The request carries | A verified client certificate | Authenticated by |
|---|---|---|
| a key or a token | present or not | the key or the token, alone. A wrong one is refused: the certificate is never a fallback |
| no credential header, or the literal `client-certificate` in it | present | the certificate |
| no credential header, or `client-certificate` | absent | refused (`malformed`, as today; `no_certificate` for the literal) |

An explicit credential wins over an ambient one. This keeps a service mesh that puts its own certificate on
every connection from changing who a key holder is, and makes the certificate path something a caller asks
for. The literal exists because provider SDKs refuse an empty key: `api_key="client-certificate"` with an
HTTP client that holds the certificate is the whole client-side change.

**The certificate path** (`Authenticator.AuthenticateCertificate(ctx, leaf)`), when `KindCertificate` is among
the accepted kinds (it is when `client_ca_file` is set):

1. `NotBefore ≤ now < NotAfter`, else `certificate_expired`; `client_max_lifetime`, else `lifetime_too_long`.
2. `CertificateIdentity`; a failure is logged with its reason and nothing else.
3. `certificate_scope_lookup(kind, identity)` in an unscoped transaction: no enabled scope covers it,
   `scope_unknown` (no tenant is known; nothing is audited).
4. The pin (§5.1).
5. In the scope's tenant: the mapping `(scope, identity)` with its service account, roles and tenant state, one
   query shaped like the token principal's. None: `identity_not_mapped`. Then the service-account checks that
   keys and tokens share.
6. Failures from step 5 on are written to the tenant's audit log by `record_certificate_auth_failure` (action
   `auth.failure`, resource `certificate_scope`, detail: reason, listener, identity).

The principal is the service account's, with every role of the account, no scope restriction, no model list
and no pinned credential (as for a token). The scope lookup and the principal are cached for
`cache.principal_ttl` by `(kind, identity)`, in the caches the token path already has, and dropped by the
notifications of the two new tables (`issuers` for scopes, `tenant:<id>` for mappings).

**In the ledger** (D-25). A request authenticated by a certificate is recorded with `principal_kind`
`service_account`, `principal_id` the service account and `key_id` the **certificate mapping's ID**. A virtual
key's ID is not a UUID, so the two cannot be confused; the usage guide says so. A kind of its own would need
the check constraint of `usage_record` replaced, which migration `0019` may not do and still roll (L-24).

The identity appears in the tenant's audit log and in the administration API only: no log line, metric or span
carries it (ADR 0055; T-1333).

**A certificate in a header is never read** (D-22). The gateway takes the certificate from the TLS connection
it terminated and from nowhere else. `Client-Cert`, `Client-Cert-Chain`, `X-Forwarded-Client-Cert`,
`X-SSL-Client-Cert` and the like are ordinary request headers: not read for authentication, and not forwarded
to a provider (the adapters forward an allow-list). Mutual TLS therefore needs the TLS connection to end at
Pandokos (§5.13).

### 5.11 Migration `0019_cells_mutual_tls.sql`

Declared `-- pandokos:compatible-from 18`: it only adds (two tables with their triggers, functions, grants) and
replaces two functions with the same signature. The SQL below was applied to a schema at version 18 on
PostgreSQL 16.16 and exercised (§12). Sections 1, 2, 4 and 5 are complete; section 3 is given as the two lists
to extend.

```sql
-- pandokos:compatible-from 18
-- 0019_cells_mutual_tls: certificate scopes and certificate mappings (ADR 0086), the lookup and the audit
-- function the gateway role may execute, their place in a tenant's erasure, the count a pinned cell asks at
-- start (ADR 0084) and the monthly partitions of a range for the import of a moved tenant (ADR 0085).
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified. Additive: a binary built for
-- schema 18 runs on it.

-- 1. Certificate scopes (global table with explicit policies: it describes tenants). The platform says
--    which certificate identities belong to a tenant: one exact identity, every URI under a prefix that
--    ends in '/', or every DNS name under a suffix that starts with '.'. No two scopes overlap, whatever
--    their tenants, so an identity selects at most one.

-- Whether a scope pattern covers a value (an identity, or another pattern when overlap is asked).
CREATE FUNCTION pandokos.certificate_pattern_covers(p_kind text, p_pattern text, p_value text) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    SET search_path = pg_catalog, pg_temp
    RETURN p_pattern = p_value
        OR (p_kind = 'uri' AND pg_catalog.right(p_pattern, 1) = '/' AND pg_catalog.starts_with(p_value, p_pattern))
        OR (p_kind = 'dns' AND pg_catalog.left(p_pattern, 1) = '.'
            AND pg_catalog.right(p_value, pg_catalog.length(p_pattern)) = p_pattern);

CREATE TABLE pandokos.certificate_scope (
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    tenant_id   uuid        NOT NULL,
    kind        text        NOT NULL,
    pattern     text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    enabled     boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT certificate_scope_pkey PRIMARY KEY (id),
    CONSTRAINT certificate_scope_tenant_key UNIQUE (id, tenant_id),
    CONSTRAINT certificate_scope_pattern_key UNIQUE (kind, pattern),
    CONSTRAINT certificate_scope_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT certificate_scope_kind_valid CHECK (kind IN ('uri', 'dns')),
    CONSTRAINT certificate_scope_pattern_format CHECK (
        octet_length(pattern) <= 2048 AND pattern !~ '[[:space:][:cntrl:]]'
        AND CASE kind
            WHEN 'uri' THEN pattern ~ '^[a-z][a-z0-9+.-]*://[a-z0-9]([a-z0-9.-]{0,253}[a-z0-9])?(/[^?#]*)?$'
            ELSE pattern ~ '^\.?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
                 AND octet_length(pattern) <= 254
        END),
    CONSTRAINT certificate_scope_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX certificate_scope_tenant_idx ON pandokos.certificate_scope (tenant_id);

-- Kind, pattern and tenant never change; a new scope overlaps no other. The advisory lock makes two
-- concurrent inserts see each other. The inserting session is the platform's and sees every row.
CREATE FUNCTION pandokos.certificate_scope_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.kind <> OLD.kind OR NEW.pattern <> OLD.pattern OR NEW.tenant_id <> OLD.tenant_id THEN
            RAISE EXCEPTION 'kind, pattern and tenant of a certificate scope are immutable' USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.certificate_scope', 0));
    IF EXISTS (SELECT 1 FROM pandokos.certificate_scope s
                WHERE s.kind = NEW.kind
                  AND (pandokos.certificate_pattern_covers(s.kind, s.pattern, NEW.pattern)
                       OR pandokos.certificate_pattern_covers(s.kind, NEW.pattern, s.pattern))) THEN
        RAISE EXCEPTION 'the certificate scope overlaps another scope'
            USING ERRCODE = 'unique_violation', CONSTRAINT = 'certificate_scope_overlap';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER certificate_scope_row_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.global_row_guard();
CREATE TRIGGER certificate_scope_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.certificate_scope_guard();
CREATE TRIGGER certificate_scope_tenant_open BEFORE INSERT ON pandokos.certificate_scope
    FOR EACH ROW EXECUTE FUNCTION pandokos.tenant_open_row();
CREATE TRIGGER certificate_scope_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.certificate_scope
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.notify_issuers();

ALTER TABLE pandokos.certificate_scope ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.certificate_scope FORCE ROW LEVEL SECURITY;

CREATE POLICY certificate_scope_self ON pandokos.certificate_scope
    FOR SELECT TO pandokos_gateway, pandokos_admin
    USING (tenant_id = (SELECT pandokos.current_tenant_id()));
CREATE POLICY certificate_scope_platform_select ON pandokos.certificate_scope
    FOR SELECT TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_insert ON pandokos.certificate_scope
    FOR INSERT TO pandokos_admin WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_update ON pandokos.certificate_scope
    FOR UPDATE TO pandokos_admin USING ((SELECT pandokos.platform_scope())) WITH CHECK ((SELECT pandokos.platform_scope()));
CREATE POLICY certificate_scope_platform_delete ON pandokos.certificate_scope
    FOR DELETE TO pandokos_admin USING ((SELECT pandokos.platform_scope()));
-- The lookup function below runs as the owner, which the forced policies would otherwise leave without
-- any row; the erasure removes the scopes of the tenant of its session.
CREATE POLICY certificate_scope_owner ON pandokos.certificate_scope
    FOR SELECT TO pandokos_owner USING (true);
CREATE POLICY certificate_scope_erasure ON pandokos.certificate_scope FOR DELETE TO pandokos_owner
    USING (tenant_id = (SELECT pandokos.current_tenant_id()) AND pg_catalog.current_setting('pandokos.erasure', true) = 'on');

GRANT SELECT ON pandokos.certificate_scope TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, kind, pattern, description, enabled) ON pandokos.certificate_scope TO pandokos_admin;
GRANT UPDATE (description, enabled) ON pandokos.certificate_scope TO pandokos_admin;
GRANT DELETE ON pandokos.certificate_scope TO pandokos_admin;

-- The enabled scope that covers an identity, with its tenant: the one path from a certificate to a
-- tenant. Exact values in, at most one row out (scopes do not overlap); it cannot list.
CREATE FUNCTION pandokos.certificate_scope_lookup(p_kind text, p_identity text)
    RETURNS TABLE (scope_id uuid, tenant_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    RETURN QUERY
    SELECT s.id, s.tenant_id
      FROM pandokos.certificate_scope s
     WHERE s.enabled AND s.kind = p_kind AND p_identity IS NOT NULL
       AND pandokos.certificate_pattern_covers(s.kind, s.pattern, p_identity);
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

REVOKE ALL ON FUNCTION pandokos.certificate_pattern_covers(text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.certificate_pattern_covers(text, text, text) TO pandokos_gateway, pandokos_admin;
REVOKE ALL ON FUNCTION pandokos.certificate_scope_lookup(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.certificate_scope_lookup(text, text) TO pandokos_gateway;

-- 2. Certificate mappings (tenant-scoped table): one identity of one scope of the tenant acts as one
--    service account. A row never changes; it is deleted and created again.

CREATE TABLE pandokos.certificate_mapping (
    tenant_id          uuid        NOT NULL,
    id                 uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    scope_id           uuid        NOT NULL,
    identity           text        NOT NULL,
    service_account_id uuid        NOT NULL,
    description        text        NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT certificate_mapping_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT certificate_mapping_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT certificate_mapping_scope_fkey FOREIGN KEY (scope_id, tenant_id)
        REFERENCES pandokos.certificate_scope (id, tenant_id),
    CONSTRAINT certificate_mapping_service_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id),
    CONSTRAINT certificate_mapping_identity_key UNIQUE (tenant_id, scope_id, identity),
    CONSTRAINT certificate_mapping_identity_format CHECK (octet_length(identity) BETWEEN 1 AND 2048
                                                          AND identity !~ '[[:space:][:cntrl:]]'),
    CONSTRAINT certificate_mapping_description_length CHECK (char_length(description) <= 200)
);
CREATE INDEX certificate_mapping_service_account_idx ON pandokos.certificate_mapping (tenant_id, service_account_id);

-- The identity of a mapping is covered by its scope, which the tenant's session sees.
CREATE FUNCTION pandokos.certificate_mapping_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pandokos.certificate_scope s
                    WHERE s.id = NEW.scope_id AND s.tenant_id = NEW.tenant_id
                      AND pandokos.certificate_pattern_covers(s.kind, s.pattern, NEW.identity)) THEN
        RAISE EXCEPTION 'the identity is not in the certificate scope'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'certificate_mapping_identity_in_scope';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER certificate_mapping_guard BEFORE INSERT OR UPDATE ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.row_guard();
CREATE TRIGGER certificate_mapping_scope_guard BEFORE INSERT ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.certificate_mapping_guard();
CREATE TRIGGER certificate_mapping_tenant_open BEFORE INSERT ON pandokos.certificate_mapping
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();
CREATE TRIGGER certificate_mapping_notify AFTER INSERT OR DELETE ON pandokos.certificate_mapping
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_cache('scoped');

ALTER TABLE pandokos.certificate_mapping ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.certificate_mapping FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON pandokos.certificate_mapping
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT SELECT ON pandokos.certificate_mapping TO pandokos_gateway, pandokos_admin;
GRANT INSERT (tenant_id, scope_id, identity, service_account_id, description) ON pandokos.certificate_mapping TO pandokos_admin;
GRANT DELETE ON pandokos.certificate_mapping TO pandokos_admin;

-- The gateway records a refused certificate in the audit log of the tenant of the session, as
-- record_token_auth_failure does for a token: one kind of row, fixed columns.
CREATE FUNCTION pandokos.record_certificate_auth_failure(p_scope_id uuid, p_reason text, p_identity text,
                                                         p_request_id text) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_scope_id IS NULL OR p_reason IS NULL OR p_reason !~ '^[a-z_]{1,40}$'
       OR p_request_id IS NULL OR p_request_id !~ '^[0-9a-f]{32}$'
       OR p_identity IS NULL OR pg_catalog.octet_length(p_identity) > 2048 OR p_identity ~ '[[:space:][:cntrl:]]' THEN
        RAISE EXCEPTION 'invalid authentication failure record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES ((SELECT pandokos.current_tenant_id()), 'anonymous', 'auth.failure', 'certificate_scope', p_scope_id::text,
            'failure', p_request_id,
            pg_catalog.jsonb_build_object('reason', p_reason, 'listener', 'inference', 'identity', p_identity));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;

REVOKE ALL ON FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text) TO pandokos_gateway;

-- 3. The erasure of a tenant removes its mappings and its scopes with the access:
--    CREATE OR REPLACE FUNCTION pandokos.tenant_residue() and pandokos.tenant_erasure_access(), with the
--    bodies of migration 0017 and
--      in tenant_residue's array, after 'subject_mapping':  'certificate_mapping', 'certificate_scope',
--      in tenant_erasure_access, after the DELETE of subject_mapping, in this order:
--        DELETE FROM pandokos.certificate_mapping;                    (counted as 'certificate_mapping')
--        DELETE FROM pandokos.certificate_scope s WHERE s.tenant_id = t;  (counted as 'certificate_scope')

-- 4. A pinned cell asks, at start and while it runs, how many tenants the database holds besides its
--    own, in any state: a number, never a row. The owner reads the tenant table under the erasure
--    setting only (migration 0016), so the function sets it around its one statement.
CREATE FUNCTION pandokos.cell_other_tenants(p_pinned uuid) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    n          bigint;
BEGIN
    IF p_pinned IS NULL THEN
        RAISE EXCEPTION 'cell_other_tenants needs the pinned tenant' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    SELECT pg_catalog.count(*) INTO n FROM pandokos.tenant t WHERE t.id <> p_pinned;
    PERFORM pg_catalog.set_config('pandokos.erasure', 'off', true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN n;
END
$$;

REVOKE ALL ON FUNCTION pandokos.cell_other_tenants(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.cell_other_tenants(uuid) TO pandokos_gateway, pandokos_admin, pandokos_worker;

-- 5. The monthly partitions (UTC) of the ledger from the month of p_first to the month of p_last, for
--    the import of a moved tenant whose history is older than this database. Same names, same protection
--    and same lock as ensure_usage_partitions; a month whose rows are already in the default partition is
--    skipped. Only the owner executes it.
CREATE FUNCTION pandokos.ensure_usage_partitions_range(p_first date, p_last date) RETURNS integer
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_month date;
    v_name  text;
    v_made  integer := 0;
BEGIN
    IF p_first IS NULL OR p_last IS NULL OR p_last < p_first
       OR p_last > p_first + pg_catalog.make_interval(years => 20) THEN
        RAISE EXCEPTION 'the range must be ordered and at most twenty years long' USING ERRCODE = 'check_violation';
    END IF;
    PERFORM pg_catalog.set_config('lock_timeout', '5s', true);
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('pandokos.usage_record.partitions', 0));
    v_month := pg_catalog.date_trunc('month', p_first::timestamp)::date;
    WHILE v_month <= p_last LOOP
        v_name := 'usage_record_' || pg_catalog.to_char(v_month, '"y"YYYY"m"MM');
        IF pg_catalog.to_regclass('pandokos.' || pg_catalog.quote_ident(v_name)) IS NULL THEN
            BEGIN
                EXECUTE pg_catalog.format(
                    'CREATE TABLE pandokos.%I PARTITION OF pandokos.usage_record FOR VALUES FROM (%L) TO (%L)',
                    v_name,
                    pg_catalog.to_char(v_month, 'YYYY-MM-DD') || ' 00:00:00+00',
                    pg_catalog.to_char((v_month + pg_catalog.make_interval(months => 1))::date, 'YYYY-MM-DD')
                        || ' 00:00:00+00');
                PERFORM pandokos.protect_usage_partition(v_name);
                v_made := v_made + 1;
            EXCEPTION WHEN check_violation THEN
                NULL;
            END;
        END IF;
        v_month := (v_month + pg_catalog.make_interval(months => 1))::date;
    END LOOP;
    RETURN v_made;
END
$$;

REVOKE ALL ON FUNCTION pandokos.ensure_usage_partitions_range(date, date) FROM PUBLIC;
```

Why two tables (D-21). Every authority of the bundle is trusted by the whole installation, and a certificate,
unlike a token, names no audience: it is shown to whoever asks. If a tenant could map any identity, tenant A
could map the identity of tenant B's workload before B did, and B's workload would act as A's service account.
So the binding of an identity to a **tenant** is the platform's act (a scope), and the binding to a **service
account** is the tenant's (a mapping), exactly as a platform-level token issuer lists its tenants and each
tenant maps its subjects (ADR 0045). In a silo the platform grants its one tenant a prefix once. A scope with
mappings cannot be deleted (the foreign key); the platform's instant control is `enabled`.

### 5.12 The administration API, the CLI, the documents

Ten operations, in `api/openapi/admin.v1.yaml`:

| Operation | Route | Permission (scope) | Notes |
|---|---|---|---|
| `listCertificateScopes`, `createCertificateScope` | `GET`, `POST /v1/certificate-scopes` | `certificate_scope:read`, `:write` (platform) | filter `tenant`; create: `tenant_id`, `kind`, `pattern`, `description`, `enabled`; an overlap is `409 conflict`; `Idempotency-Key` |
| `getCertificateScope`, `updateCertificateScope`, `deleteCertificateScope` | `GET`, `PATCH`, `DELETE /v1/certificate-scopes/{scope}` | `:read`, `:write`, `certificate_scope:delete` (platform) | update: `description`, `enabled` only; delete with mappings is `409 conflict` |
| `listTenantCertificateScopes` | `GET /v1/tenants/{tenant}/certificate-scopes` | `certificate_mapping:read` (tenant) | the tenant's scopes, read-only |
| `listCertificateMappings`, `createCertificateMapping` | `GET`, `POST /v1/tenants/{tenant}/certificate-mappings` | `certificate_mapping:read`, `:write` (tenant) | filters `scope`, `service_account`, `identity`; create: `scope_id`, `identity`, `service_account_id`, `description`; an identity outside the scope is `400 invalid_request`; a scope of another tenant is `404`; the escalation rule of subject mappings applies |
| `getCertificateMapping`, `deleteCertificateMapping` | `GET`, `DELETE /v1/tenants/{tenant}/certificate-mappings/{mapping}` | `:read`, `certificate_mapping:delete` (tenant) | |

Schemas `CertificateScope` (`id`, `tenant_id`, `kind`, `pattern`, `description`, `enabled`, `created_at`,
`updated_at`) and `CertificateMapping` (`id`, `scope_id`, `identity`, `service_account_id`, `description`,
`created_at`, `updated_at`). `ProblemCode` gains `cell_pinned`. The six permissions go to the built-in roles
that hold the matching `platform_issuer:*` and `subject_mapping:*` permissions, one for one (a test holds the
parity). Audit: `certificate_scope.create`, `.update`, `.delete` in the platform's log and
`certificate_mapping.create`, `.delete` in the tenant's.

CLI: `pandokos certificate-scope list|create|get|update|delete` and `pandokos certificate-mapping
list|create|get|delete`, API clients like `platform-issuer` and `subject-mapping`. The declarative document
(ADR 0066) gains `certificate_scopes` in the platform document and `certificate_mappings` in the tenant's,
matched by `(kind, pattern)` and `(scope pattern, identity)`. The tenant export (ADR 0069) gains
`certificate_scopes.ndjson` and `certificate_mappings.ndjson`; its `version` stays 1 (members are added).

### 5.13 The load balancer, the ingress and the chart

**TLS must end at Pandokos** for a client certificate to count (D-22). What is supported:

| In front of the gateway | Keys and tokens | Client certificates |
|---|---|---|
| Nothing, or a layer-4 balancer (TCP), or a proxy in TLS passthrough that routes by SNI | yes | **yes**: the handshake is with the gateway; `listeners.inference.tls.cert_file`, `key_file`, `client_ca_file` |
| A proxy that ends TLS and opens its own connection (the references of 8.1 and 8.2 as shipped) | yes | no. If the proxy presents its own certificate to the gateway, that certificate is the proxy's identity and nothing else; a mapping for it would make every caller the proxy. The guide says not to map it |

The ten requirements of the load-balancer guide hold for a passthrough balancer too; two are restated: the
health check uses the health listener (no certificate is needed there), and idle and stream timeouts are the
TCP layer's. A platform that wants both an L7 ingress for keys and mutual TLS runs two entry points onto the
same gateways: the ingress, and a passthrough entry on a second host (the reference edge of §5.3 has both
frontends).

**The chart** (version of the chart raised; no new object kind):

| Value | Effect |
|---|---|
| `tls.inference.clientCA.secret` or `.configMap`, `.key` (default `ca.crt`) | Mounted in gateway pods (and `single`), sets `listeners.inference.tls.client_ca_file`. The value schema refuses it without `tls.inference.secret`. The key joins the keys the chart manages (refused inside `config`) |
| `config.tenancy.pinned_tenant`, `config.tenancy.cell_name` | Passed through like any key; `ci/silo.yaml` is the example: one release per cell, each with its own database, `limits.store.valkey.key_prefix` and key-encryption key |

The chart's `Ingress` objects stay L7. A passthrough route is controller-specific (an annotation, an
`IngressRouteTCP`, a `TLSRoute`) or a `Service` of type `LoadBalancer`; the Kubernetes guide gives the Service
form, which needs nothing but `service.inference.type`.

### 5.14 Items carried forward, each with its decision

| From | Item | Decision |
|---|---|---|
| 8.2 | A cell is a release of the chart with its own database and store prefix | §5.13: `ci/silo.yaml`, T-1336, T-1337 |
| 8.2 | Client certificates reach the gateway through an ingress that passes TLS through | §5.13, D-22 |
| 8.2 O-7 | Certificate reload | Still a rolling restart; it now also covers the authority bundle |
| 8.1 | A move moves nothing of the counters; a cell has its own Valkey or prefix | §5.5 |
| Epic 1 (1.2) | A tenant moved between cells keeps its ID, which needs an owner-side import path | §5.4: the transfer user |
| Epic 1 (1.2 R-4) | Privilege roles are cluster-wide: two cells in one PostgreSQL cluster share them | The cells guide repeats it: a silo has its own cluster, or the separation is the database's only |
| Epic 1 (1.3), epic 4 | Mutual TLS as a third path behind the same principal | §5.10 |
| Epic 4 (4.1 O-4) | Subject rules by exact match; patterns are the usual source of over-broad trust | Mappings are exact; only the platform's scopes are prefixes, and they cannot overlap |
| 12.2 F-6 | The security model says mutual TLS is not built | Rewritten (plan E): TM-04 gains the sender-constrained path |

## 6. Isolation, permissions, security

Two new tables, both with forced row-level security. `certificate_mapping` is tenant-scoped with the standard
policy; `certificate_scope` is a global table that describes tenants, with the explicit policies of
`platform_issuer_tenant` (the tenant reads its own rows; the platform writes). Both join the `Spec` of
`test/isolation` (grants matrix, fixtures, the two `SECURITY DEFINER` functions the gateway may execute and
`cell_other_tenants`) and the cross-tenant suite: tenant A never lists, reads, maps into or deletes a scope or a
mapping of tenant B, and the ten routes each have a permission and a negative test (T-1319, T-1326, T-1327).

Permissions: `certificate_scope:read|write|delete` (platform scope) and `certificate_mapping:read|write|delete`
(tenant scope), held by the built-in roles that hold the `platform_issuer:*` and `subject_mapping:*`
equivalents. Creating a mapping is subject to the escalation rule of subject mappings: the caller must itself
hold every permission of the service account it maps to.

**What the pin adds to isolation.** In a pool, isolation is row-level security under a tenant the credential
selected. A silo adds a second, independent statement: this cell opens transactions for one tenant ID, whatever
a credential, a token issuer, a platform administrator or a bug says. The guard sits in `store.DB`, below every
caller, and is tested there against every entry point of the type (T-1286).

**What the move adds to the attack surface.** Nothing at run time: no runtime role gains a grant, no policy or
setting is added, no listener or route exists for it. The power is the transfer user's, which is the owner's
power plus two attributes, exists for the length of a move and is created by the database administrator, not by
Pandokos. The rule "no Go code issues `DELETE` or `UPDATE` on a tenant's rows" (ADR 0067 point 5) gains one
named exception, `internal/tenantmove` (release), held by T-R119.

Threat model, new rows (security model, plan E):

| ID | Threat | Mitigation | Proof |
|---|---|---|---|
| TB-11 | Entry point: a client certificate at the inference listener | Verified at the handshake against configured authorities; an unknown authority never reaches a handler | T-1323 |
| TM-71 | A tenant claims the certificate identity of another tenant's workload | Identities belong to tenants through scopes only the platform writes; scopes cannot overlap; a mapping must lie in a scope of its own tenant | T-1320, T-1327 |
| TM-72 | A caller forges a forwarded-certificate header | No header is read as a certificate, with or without a proxy | T-1322 |
| TM-73 | An ambient certificate (a mesh) plus a wrong or stolen key changes who the caller is | An explicit credential is the only one evaluated; no fallback | T-1322 |
| TM-74 | A valid credential of another tenant reaches a silo (wrong import, restored backup, token issuer that asserts another tenant) | The pin at four places; start refused; not ready while it lasts | T-1290, T-1291, T-1293 |
| TM-75 | A bundle is stolen | No clear secret in it; credentials need a key-encryption key; handled as a backup; the tool never prints its content | T-1301, T-1314 |
| TM-76 | The transfer user is misused or left behind | Not a Pandokos role; no stored password; the guide's last step drops it; every command writes an audit row in the platform's log | T-1299, T-1311 |
| TM-77 | `release` destroys a tenant that did not arrive | Needs the import's receipt for this manifest, a still-suspended tenant, unchanged record files and the tenant's name | T-1309 |
| TM-78 | The re-wrap host sees two key-encryption keys and clear data keys | Offline step with no database and no network listener; keys read from the two configurations only; nothing clear is written; canary | T-1302 |
| TM-79 | An old bundle is imported again, or into the wrong cell | The tenant ID or name already exists: refused; a cell pinned to another tenant: refused | T-1304 |
| TM-80 | A certificate outlives its workload | Checked at every request; mapping, service account and scope are instant controls; optional maximum lifetime | T-1321, T-1332 |

Canaries: the bundle and every output of the five commands are scanned for a provider secret, a virtual key's
secret, a webhook secret, a password, both key-encryption keys and the clear data key (T-1301, T-1302, T-1314);
the private keys of the test certificates and the certificate identities are scanned for in logs, metrics and
spans (T-1324, T-1333).

## 7. Test infrastructure and CI

- **`test/cells`** (no tag, in `make test`; needs the test PostgreSQL and Valkey): `cells.Pair(tb)` builds two
  `topology.World`s, `Pool` and `Silo`, each with its own database, key-encryption key file and store prefix,
  and `cells.Edge`, an `httptest` reverse proxy that routes by `Host` to the right world (the bridge in one
  process). `cells.Move(tb, from, to, tenant, opts)` runs the five commands with the real binary
  (`instance.Binary`), and returns the bundle directory and every output for the canary scan. The silo's pin is
  an environment variable of `World.Start`.
- **The transfer user in tests.** `dbtest` gains `TransferUser(tb, db) (user, passwordFile string)`: created by
  the test cluster's superuser with the two statements of §5.4, dropped at cleanup (with the `REVOKE`). The
  password is random per test and is in the canary set.
- **`test/testcert`** gains `CA.IssueClient(uris []string, dns []string, opts…)` (options: validity, not-before,
  no client-auth usage, a common name) and `CA.Bundle()`; a second `CA` gives the unknown-authority cases. Keys
  are generated per test; none is in the repository.
- **Database tests** of `internal/tenantmove` run export, import and release in-process against two `dbtest`
  databases; the fixture tenant is built through the store API so that every inventory table has at least one
  row (T-1296 fails if one is empty in the fixture).
- **Compose** (`test/compose`, tag `compose`, CI): T-1295 runs `haproxy -c -f` on the bridge reference with the
  HAProxy image already pinned in `deploy/compose/replicas/compose.haproxy.yaml` (no second pin).
- **Chart and cluster.** T-1335 and T-1336 are renders (`make chart-lint`). The cluster suite gains one
  sub-step in the existing install test, not a new cluster: a second release from `ci/silo.yaml` in its own
  namespace and database, pinned to a tenant created there, which must turn ready and answer one request
  (T-1337, CI only). The exit criteria are proven at process level (T-1290, T-1293, T-1312).
- **SDK** (`test/sdk`, nested module): one test per family with the SDK's own HTTP client option carrying the
  client certificate and `client-certificate` as the key (T-1325).
- **CI** (`ci.yml`; the release workflows are not touched): no new job. `test/cells` and the `tenantmove`
  database tests run in the `test` legs; the fuzz targets join the short fuzz step.

## 8. Decisions

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | The pin is the tenant's ID, in `tenancy.pinned_tenant` | The ID never changes and survives a move; ADR 0016 already names the key | 0084 |
| D-2 | The pin is enforced in `store.DB` (the guarantee) and in authentication, the administration decision and `createTenant` (the right answers) | One guard below every caller cannot be forgotten by a new code path; the three others make the refusal a `401`, a `404` and a `409` instead of a `500` | 0084 |
| D-3 | A pinned cell counts other tenants in any state, kept records of deleted tenants included | They are another tenant's data at rest; a restored pool backup must not start as a silo | 0084 (amends 0067 pt 6) |
| D-4 | A running pinned cell that finds another tenant turns not ready and keeps saying so | Fail closed: the pin already refuses that tenant; unreadiness makes the breach of the cell's contract visible to the platform (O-4) | 0084 |
| D-5 | No route creates a tenant with a chosen ID; a silo's tenant is moved in, or created before the pin is set | IDs are the database's; a chosen ID is an import, and there is one import path | 0084 |
| D-6 | The bridge is an edge that routes by host name; the product's support is the pin and an identical API | A credential cannot be routed on safely; a routing header breaks unmodified SDKs; a product-side router would hold every cell's trust | 0084 |
| D-7 | The move is an owner-side command, not an API | The API cannot return sealed secrets and hashes or set identifiers and times, and the platform reads no usage | 0085 |
| D-8 | The move runs as a transfer user: member of the owner, `BYPASSRLS`, may set `session_replication_role` | Verbatim rows need policies and triggers out of the way; this does it for one transaction with no lock and no schema change (O-1) | 0085 |
| D-9 | One constant `COPY` statement per table and direction; both cells at the same migration ledger | `COPY` cannot be prepared or modelled by sqlc; constants keep "no built SQL"; an equal ledger makes `SELECT *` exact | 0085 (amends 0029) |
| D-10 | The import is one transaction that ends by exporting again and comparing digests; directories are rebuilt; platform rows the tenant needs are inserted only when absent and never changed | With foreign keys off, equality with the bundle is the proof; a derived table copied is a derived table that can disagree; the destination's catalogue is the destination's (O-14, O-16) | 0085 |
| D-11 | `release` removes every row of the tenant at the source, guarded by the receipt, the digests and the name | The tenant moved; kept records at the source would be a second copy of its ledger and would stop the way back (O-2) | 0085 (amends 0067 pt 5) |
| D-12 | Credentials cross two keys by an offline re-wrap of the data keys; re-entry (`--without-secrets`) is the fallback | Only data keys depend on the key-encryption key; the step is a few rows with existing code and is verified twice; re-entry loses identifiers (O-3) | 0085 |
| D-13 | The tenant's audit chain moves verbatim and continues with `tenant.move_in`; each platform chain records its side with the manifest digest | The hash names the tenant, not the installation: the chain stays verifiable from the same anchor | 0085 |
| D-14 | The tenant is suspended from before the export until after the import; the export is one snapshot | A consistent copy without change capture; an outage the size of the ledger is the price | 0085 |
| D-15 | The bundle is a directory of `COPY` text with a manifest of digests, not encrypted by the tool | Inspectable, diffable, streamed; encryption at rest is the operator's, as for backups (O-13) | 0085 |
| D-16 | Counters, sessions, idempotency keys and platform prices do not move | Derived, short-lived or the cell's own (8.1; ADR 0054) | 0085 |
| D-17 | Client certificates are optional on the inference listener (`VerifyClientCertIfGiven`) | One listener for keys, tokens and certificates; a presented certificate is still verified at the handshake | 0086 |
| D-18 | Trust anchors are a file named by configuration, read at start | They decide who can authenticate at all, before any tenant is known: platform configuration, changed by a rolling restart (O-6) | 0086 |
| D-19 | The identity is the single URI name, else the single DNS name; never the common name or a fingerprint | SPIFFE's rule generalised; an identity must survive renewal; ambiguity is refused (O-9) | 0086 |
| D-20 | An explicit credential always wins; the certificate authenticates only a request with no credential or with the literal `client-certificate` | An ambient certificate must not change who a key holder is; SDKs need a non-empty key (O-8) | 0086 |
| D-21 | Two levels: the platform binds identities to a tenant (non-overlapping scopes), the tenant binds an identity to a service account (exact mappings) | A certificate names no audience; without the first level a tenant could claim another's workload (O-5) | 0086 |
| D-22 | The certificate comes from the TLS connection Pandokos ended; no header is read as one | A header is safe only if the gateway can prove who set it; passthrough needs no such proof (O-7) | 0086 |
| D-23 | No revocation list and no OCSP; short lifetimes, instant controls on mappings, an optional maximum lifetime | Workload certificates are short-lived by design; a fetch at the handshake is a new dependency and a new failure mode (O-11) | 0086 |
| D-24 | No client certificates on the administration listener; no limits or model lists per mapping | IAM-15 is about callers; the service account already carries limits and roles (O-12, O-17) | 0086 |
| D-25 | The ledger records a certificate request as `service_account` with the mapping's ID in `key_id` | A new principal kind needs a check constraint replaced, which cannot roll (O-10) | 0086 |
| D-26 | `tenancy.cell_name` names a cell in the manifest and the move's audit rows only | Two cells' logs must be matched by something an operator chose; never in telemetry (O-15) | 0084 |
| D-27 | Migration `0019` is additive and declares `compatible-from 18` | A v1.0 binary rolls over the previous minor (ADR 0082) | — |
| D-28 | The exit criteria are proven by process-level tests in `test/cells`; the cluster suite gains one sub-step | The cluster cannot run where the implementer works; nothing in the criteria needs Kubernetes | — |

## 9. Tests

Levels: **U** unit; **D** needs the test database; **K** the test Valkey; **M** several processes
(`test/topology`); **C** two cells (`test/cells`, needs both services); **X** tag `compose` (CI); **S** the SDK
module; **H** chart render; **N** the cluster suite (CI); **R** repository test. IDs continue from T-1283 and
T-R116.

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1284 | `config.TestTenancyKeys` | U | Defaults; a non-UUID pin and a bad cell name are problems of their keys; both in the settings fingerprint | OPS-06 |
| T-1285 | `tenant.TestPin` | U | Zero value allows all; `PinTo` allows one; `Pinned`, `ID` | OPS-06 |
| T-1286 | `store.TestPinnedTransactions` | D | `WithTenant`, `ActInTenant`, `Provision` and `InTenant` return `ErrTenantNotPinned` for another tenant without a statement sent; pass for the pinned one; `Platform` and `Unscoped` pass | OPS-06 |
| T-1287 | `store.TestCellOtherTenants` | D | Counts active, suspended, deleting and closed tenants but the pinned one; each runtime role may call it and reads no row; the erasure setting is as before the call | OPS-06 |
| T-1288 | `authn.TestPinRefusesOtherTenant` | D | Key, token (tenant issuer and platform issuer) and certificate of another tenant: `tenant_not_pinned`, no audit row in that tenant, M76; the pinned tenant's pass | OPS-06 |
| T-1289 | `admin.TestPinnedCellAdministration` | D | Another tenant's routes are `404` for a platform administrator and a support action; `createTenant` is `409 cell_pinned`; the pinned tenant's routes work | OPS-06 |
| T-1290 | `main.TestPinnedStartRefusesOtherTenants` | D | Every role: exit 1 and the line when the database holds another tenant in any state; starts when it holds none or only the pinned one (**exit**) | OPS-06 |
| T-1291 | `main.TestPinCheckWhileRunning` | D | A tenant imported under a running silo: `/readyz` 503, the line, M77; removed: ready again | OPS-06 |
| T-1292 | `main.TestWorkerSkipsForeignTenant` | D | With a foreign tenant present, no job writes or reads its rows; one line per pass | OPS-06 |
| T-1293 | `cells.TestSiloRejectsAnotherTenantsCredential` | C | Tenant B is brought into the silo's database by an import run without the pin; the silo, started pinned to A before it, refuses B's valid key, token and certificate with `401`; nothing in B's audit log, no usage record (**exit**) | OPS-06 |
| T-1294 | `cells.TestSameContractInEveryTier` | C | The topology script through the edge against pool and silo: equal transcripts but for `createTenant` | OPS-06 |
| T-1295 | `compose.TestBridgeEdgeConfig` | X | `haproxy -c` accepts the reference; a host in the map goes to its backend, others to the pool | OPS-06 |
| T-1296 | `tenantmove.TestInventoryCoversSchema` | D | Every table with `tenant_id` or a foreign key path to one is in exactly one class; the fixture has a row in every moved table | OPS-07 |
| T-1297 | `tenantmove.TestManifest` | U | Round trip; unknown format, version or field refused; digests and paths validated (no path leaves the bundle) | OPS-07 |
| T-1298 | `tenantmove.FuzzReadManifest` | U (fuzz) | Never a panic; what parses writes back equal | OPS-07 |
| T-1299 | `tenantmove.TestExportRefusals` | D | Missing right of the user (each, with the statement to run); active, deleting, closed or unknown tenant; existing output directory | OPS-07 |
| T-1300 | `tenantmove.TestExportIsOneSnapshot` | D | A write committed during the export is in no file; files, counts and head agree | OPS-07 |
| T-1301 | `tenantmove.TestExportHoldsOnlyTheTenant` | D | No row, identifier or canary of a second tenant in any file; no clear secret of the first; file modes 0600; the platform's audit row | OPS-07, VLT-14 |
| T-1302 | `tenantmove.TestRewrap` | U | Two local keys: every data key unwraps under the second and every secret opens; wrong source key, wrong fingerprint: bundle untouched; idempotent; canary on outputs | OPS-07, VLT-14 |
| T-1303 | `tenantmove.TestRewrapAcrossKeyServices` | transit suite | Local to transit and transit to transit (two mounts) | OPS-07 |
| T-1304 | `tenantmove.TestImportPreflight` | D | Each refusal of §5.6 with its line and nothing written; a cell pinned to another tenant | OPS-07 |
| T-1305 | `tenantmove.TestImportIsVerbatim` | D | Every moved row equal column by column, identifiers and times included; no outbox event and no audit row made by the copy; directories equal to the source's; partitions of old months exist and are protected | OPS-07 |
| T-1306 | `tenantmove.TestImportIsAtomic` | D | A failure injected after each table, and a digest mismatch: no row of the tenant remains | OPS-07 |
| T-1307 | `tenantmove.TestImportWithoutSecrets` | D | No data key, destination or dead letter; credentials revoked without secret; the report lists them; keys still authenticate | OPS-07 |
| T-1308 | `tenantmove.TestAuditContinuity` | D | The moved chain verifies from the anchor; `tenant.move_in` is `head + 1` over the moved head; the three platform rows carry one digest; a head saved before the move still verifies | OPS-07, AUD-03 |
| T-1309 | `tenantmove.TestRelease` | D | Refused without receipt, with another manifest's receipt, a resumed tenant, a changed record, a wrong name; audit rows after the head are saved as the tail; after it no row names the tenant, other tenants and dependencies are untouched; the tenant can be imported there again | OPS-07 |
| T-1310 | `tenantmove.TestImportDependencies` | D | Absent rows inserted with their IDs; equal rows left; each conflict refused; a platform-managed user absent: membership dropped and reported | OPS-07 |
| T-1311 | `main.TestTenantMoveCommand` | D | Flags, exit codes 0, 1, 2, 3, `-o json`; the password only from a file; no secret in output | OPS-07 |
| T-1312 | `cells.TestMovePoolToSilo` | C | A tenant with keys, credentials, rules, members, a destination, usage over three months and an audit log moves to a silo with another key-encryption key: the same virtual key answers through the edge, the provider is called with the same credential, usage reports, budgets and the audit verification equal the ones taken before, an event is delivered from the moved cursor (**exit**) | OPS-07 |
| T-1313 | `cells.TestMoveBackToPool` | C | The same tenant returns to the pool it was released from, with the usage made in the silo | OPS-07 |
| T-1314 | `cells.TestMoveCanary` | C | Bundle, receipts, every output and both cells' logs hold no canary | VLT-14 |
| T-1315 | `config.TestClientCAKeys` | U | Needs the listener's certificate; unreadable, empty, non-authority, expired bundle refused; the expiry warning; lifetime bounds | IAM-15 |
| T-1316 | `authn.TestCertificateIdentity` | U | The table of §5.10: SPIFFE and other URIs, normalisation, each refusal, DNS fallback, the common name ignored | IAM-15 |
| T-1317 | `authn.FuzzCertificateIdentity` | U (fuzz) | Never a panic; an accepted identity satisfies the table's check constraint | IAM-15 |
| T-1318 | `migrations.TestUpgrade0019` | D, V | Applies to 18 with data; the previous binary runs on 19; `compatible_from` 18; L-24 passes | OPS-13 |
| T-1319 | `isolation.TestCertificateTables` | D | The `Spec`: policies, grants, guards, definer functions; cross-tenant negatives on both tables; the lookup returns at most one row and cannot list | TEN-02 |
| T-1320 | `store.TestCertificateScopeOverlap` | D | Equal, prefix-of, suffix-of in both orders and across tenants refused, concurrently too; `spiffe://a/b` does not cover `spiffe://a/bc`; a bare domain is not under its own suffix | IAM-15 |
| T-1321 | `authn.TestCertificateAuthentication` | D | The path of §5.10 step by step with each reason; disabled scope, deleted mapping, disabled account, suspended tenant; expiry at request time; maximum lifetime; the audit row; the caches and their invalidation | IAM-15 |
| T-1322 | `gateway.TestCredentialSelection` | U | The table of §5.10 for every family's header; forwarded-certificate headers ignored and not sent to the provider | IAM-15 |
| T-1323 | `server.TestClientCertificateHandshake` | U | No certificate: connects; unknown authority, no client-auth usage, expired: handshake fails; the admin and health listeners never request one | IAM-15 |
| T-1324 | `e2e.TestMutualTLS` | D | A SPIFFE certificate through the real binary: chat and stream; usage recorded with the mapping's ID; canary on the private key | IAM-15 |
| T-1325 | `sdk.TestClientCertificate` | S | Each provider SDK with a certificate and the literal key | IAM-15 |
| T-1326 | `admin.TestCertificateScopes` | D | The six operations: permissions, validation, overlap `409`, delete with mappings `409`, audit, idempotency, a tenant reads only its own | IAM-15 |
| T-1327 | `admin.TestCertificateMappings` | D | The four operations: permissions, another tenant's scope `404`, identity outside the scope `400`, escalation rule, audit, cross-tenant negatives | IAM-15 |
| T-1328 | `main.TestCertificateCommands` | D | The two CLI commands against a running instance | IAM-15 |
| T-1329 | `declare.TestCertificateKinds` | D | Plan and apply of both kinds; idempotent; a mapping follows its scope | IAM-15 |
| T-1330 | `tenantexport.TestCertificateKinds` | D | The two members, the schema, version 1 | IAM-15 |
| T-1331 | `lifecycle.TestErasureRemovesCertificateRows` | D | A deleted tenant leaves no scope and no mapping; the residue check counts both | TEN-02 |
| T-1332 | `topology.TestCertificateRevocationAcrossProcesses` | M | Mapping deleted or scope disabled through the admin process: every gateway refuses within the bound | IAM-15 |
| T-1333 | `e2e.TestNoIdentityInTelemetry` | D | No log line, metric or span carries a certificate identity | IAM-15 |
| T-1334 | `telemetry.TestCellAndCertificateInstruments` | U | M76, M77 and the `certificate` value of the authentication instruments are in the reference | OPS-06 |
| T-1335 | `chart.TestClientCAMount` | H | Secret or ConfigMap mounted in gateway pods only; refused without the listener's secret; the key refused in `config` | IAM-15 |
| T-1336 | `chart.TestSiloValues` | H | `ci/silo.yaml` renders, passes the schema and sets the pin | OPS-06 |
| T-1337 | `kind.TestInstall` (sub-step) | N | A second release from `ci/silo.yaml` turns ready and serves its tenant | OPS-06 |
| T-R117 | `repo.TestCellsGuide` | R | The guide names the keys, the four refusals, the lines and the metrics the code has | OPS-06 |
| T-R118 | `repo.TestMoveGuideInventory` | R | The guide's table of what moves equals `tenantmove.Inventory` | OPS-07 |
| T-R119 | `repo.TestRowRemovalOnlyInTenantMove` | R | Outside sqlc's generated code, a Go string that holds `DELETE FROM pandokos.`, `COPY ` or `session_replication_role` is a constant of `internal/tenantmove/inventory.go`; the package imports no HTTP server package and is imported by `cmd/pandokos` only | OPS-07 |
| T-R120 | `repo.TestThreatModelRows` | R | TB-11 and TM-71 to TM-80 each name code and a test that exist | SEC-02 |
| T-R121 | `repo.TestBridgeReference` | R | The files the bridge guide names exist and hold no secret | OPS-06 |

### Changed tests of earlier sprints

- The configuration, log and metric references and the permission page (generated or compared): four keys,
  five lines, M76 and M77, six permissions.
- The OpenAPI drift test and the route-permission inventory: ten operations, `cell_pinned`.
- `test/isolation`: the `Spec` and the lint gain the two tables and three functions (T-1319).
- The job inventory (T-R108): `cell-pin-check`, role every.
- `repo.TestErasureOnlyInTheDatabase` (T-R77): migration `0019` joins `0015` to `0017` as a file that may name
  the erasure setting (the scope's erasure policy, `cell_other_tenants`, the two replaced functions).
- The tenant-export schema test and the declarative schema test: two kinds each.
- The authentication reason inventory and the e2e log-reference test: the new reasons.
- The differential test of 8.2 (T-1243) is not changed; `test/cells` reuses its script.

### Requirement coverage

| Requirement | Tests |
|---|---|
| OPS-06 | T-1284 to T-1295, T-1334, T-1336, T-1337, T-R117, T-R121 |
| OPS-07 | T-1296 to T-1314, T-R118, T-R119 |
| IAM-15 | T-1315 to T-1317, T-1320 to T-1330, T-1332, T-1333, T-1335 |
| Touched: TEN-02, VLT-14, AUD-03, OPS-13, SEC-02 | T-1319, T-1331; T-1301, T-1302, T-1314; T-1308; T-1318; T-R120 |

## 10. Definition of done for this sprint

- [ ] OPS-06, OPS-07 and IAM-15 are met and each test of §9 exists and passes; both exit criteria pass at
      process level (T-1290, T-1293, T-1312).
- [ ] Migration `0019` is the SQL of §5.11, declares `compatible-from 18`, passes L-24 and the schema lint;
      the previous binary runs on it (T-1318).
- [ ] Both new tables have policies, isolation tests and their place in the erasure; the ten routes each
      declare a permission and have a cross-tenant negative test.
- [ ] No Go code outside `internal/tenantmove` deletes or updates a tenant's rows; every statement of the
      package is a constant.
- [ ] The canary tests pass, with the bundle, the tool's outputs, both key-encryption keys, the transfer
      user's password and the client private keys in the set.
- [ ] No log line, metric or span carries a tenant, a certificate identity or a cell name.
- [ ] ADRs 0084, 0085 and 0086 are written; the amendments and history lines of the header are made.
- [ ] Guides `cells.md`, `tenant-move.md`, `mutual-tls.md`; the configuration, log, metric, permission, CLI
      and API references; the security model (TB-11, TM-71 to TM-80, the sender-constrained path); the
      load-balancer, Kubernetes, TLS, tenant-export, usage and upgrade pages.
- [ ] The OpenAPI specification is current; the chart's version is raised and `make chart-lint` passes.
- [ ] `make lint`, `make vuln` and `make test` pass here; the `compose`, `kind`, transit and SDK suites pass
      in CI, and the pull request says which ran only there.
- [ ] Release workflows untouched; no pin, digest or version added that was not verified by its command.

## 11. Consequences for later sprints

- **10.1 (performance and capacity)**: measures a move (rows per second of export, import and release; the
  outage for a ledger of a given size) and the cost of the certificate path per request.
- **10.2 (hardening)**: the transfer user, the bundle and the re-wrap host are review subjects; the fuzz
  targets T-1298 and T-1317 join the long runs.
- **Release v1.0**: the release notes say that mutual TLS needs TLS to end at Pandokos, that a certificate
  request is a `service_account` in the ledger, and that a silo is a configuration key on a cell that holds
  one tenant.
- **Later, not planned**: a move with the tenant in service (change capture); a `certificate` principal kind
  in the ledger with a non-rolling migration; a forwarded client certificate from an authenticated forwarder
  (O-7); reload of certificates and authorities without a restart; revocation lists.

## 12. Risks and open points

### What was verified while designing

| Fact | How |
|---|---|
| The design's base | `git rev-parse --short origin/main` → `de18fe2`; highest IDs by `grep` over `planning/` and `docs/`: T-1283, T-R116, L-24, M75, TM-70, TB-10, ADR 0083, migration 0018 |
| A `LOGIN INHERIT BYPASSRLS IN ROLE pandokos_owner` user reads every tenant's rows; a plain member of the owner reads none | PostgreSQL 16.16 (the test image), schema at 18: `SELECT count(*) FROM pandokos.tenant` as each |
| `GRANT SET ON PARAMETER session_replication_role` lets that user `SET LOCAL … = replica`; without it: `permission denied to set parameter` | the same database |
| In replica mode an `audit_event` row is inserted with its `seq`, `occurred_at` and hash unchanged and no outbox event is made; a row of an append-only table can be deleted; without replica mode the delete is refused (`audit_event is append-only`) | the same |
| `COPY (SELECT … WHERE tenant_id = (SELECT pandokos.current_tenant_id())) TO STDOUT` works with `app.tenant_id` set | the same; pgx v5.13.0 (`go.mod`) has `PgConn.CopyTo` and `CopyFrom` |
| Migration `0019` (§5.11, sections 1, 2, 4, 5) applies as `pandokos_owner` on schema 18 | the same |
| Scope overlap is refused in both orders and across tenants; the lookup matches prefix and suffix, not `…/alpha` against `…/alphabet`, not a bare domain against its suffix | the same |
| `cell_other_tenants` called by the gateway role returns the count and leaves `pandokos.erasure` as it was | the same |
| `ensure_usage_partitions_range` creates the missing months with forced row-level security, is idempotent and is not executable by the gateway role | the same |
| The audit hash covers `'tenant:' || tenant_id` and nothing of the installation | migration `0015`, `audit_row_hash` |
| Credential, named and data-key associated data carry no cell | `internal/vault` (`DataAAD`, `credentialAAD`, `namedAAD`) |
| `GRANT SET ON PARAMETER` exists from PostgreSQL 15; the floor is 16 | PostgreSQL documentation; `docs/operations` support matrix |

### Not verified

- That managed PostgreSQL services let an administrator create a `BYPASSRLS` role and grant
  `SET ON PARAMETER session_replication_role` (R-2). Check: the two statements of §5.4 on the service.
- The SQL on PostgreSQL 17 and later: only 16.16 was used. Check: `make test` with the matrix's other images.
- Section 3 of the migration (the two replaced functions) was not run; that the schema lint (L-12 grants,
  L-21, L-22 for `cell_other_tenants`, which sets the erasure setting) accepts `0019` as written. Check:
  `go test ./test/isolation/... ./internal/store/migrations/...` after part C.
- Go's behaviour with client certificates under TLS session resumption (the leaf is expected in
  `ConnectionState().PeerCertificates` on a resumed session). Check: T-1323 has a resumption case.
- The HAProxy reference configuration (not written or run here). Check: T-1295 in CI.
- The exact result of `adapter.InboundCredential` for an absent header against a malformed one in every
  family. Check: read the four adapters in step C9 before writing T-1322.
- That the counter keys of a released tenant expire by themselves at the source. Check: the key lifetimes in
  `internal/limits`; if not, the guide's last step names the sweep.
- No Go of this design was compiled; the time the new suites add to `make test` is unknown (R-6).

### Risks

- **R-1 (high impact, low likelihood): `release` removes rows with triggers off.** A wrong filter would remove
  another tenant's rows. Mitigation: constants only; the tenant from a session setting; T-1309 and T-1301
  with a second tenant in every table; the catalogue-driven zero count; the receipt and digest guards.
- **R-2: the transfer user cannot be created on a managed service.** Then the move does not run there. The
  fallback is O-1's alternative (a later migration); the guide names the requirement up front.
- **R-3: the inventory rots.** A table added later and not classified would be left behind or left at the
  source. Mitigation: T-1296 fails the build; the catalogue count in `release`; the guide's table is tested.
- **R-4: replica mode skips foreign keys.** A bundle edited by hand could import dangling rows. Mitigation:
  digests of every file in the manifest, the re-export comparison, unique and check constraints.
- **R-5: a wide scope.** A platform that grants `spiffe://prod/` to one tenant gives it every identity of the
  trust domain. The API cannot know; the guide says to grant the narrowest prefix, and scopes cannot overlap,
  so a wide one blocks the others loudly instead of shadowing them.
- **R-6: size.** Three subjects in one sprint; the plan's parts C1 to C4 (pin), C5 to C8 (move) and C9 to C12
  (mutual TLS) are independent after part A and can be reviewed apart.
- **R-7: a large ledger makes a long import in one transaction** (bloat, a long-held snapshot at the
  destination). Accepted for v1.0; O-14 is the alternative; 10.1 measures.
- **R-8: an operator maps the certificate of a TLS-terminating proxy.** Every caller becomes one service
  account. The guide warns; nothing in the product can tell a proxy from a workload.

### Open points (raised to the maintainer; none blocks parts A and B)

| # | Question | Recommendation |
|---|---|---|
| O-1 | The move's power: a transfer user with `BYPASSRLS` and replica mode, or policies and trigger exceptions under a new owner-only setting added by migration? | The transfer user: no standing schema surface, verified here. The alternative touches every trigger and cannot be an additive migration |
| O-2 | Does `release` remove everything at the source, or run the standard deletion and keep its records? | Remove everything: the tenant still exists, elsewhere; the platform's audit rows are the trace. Blocks C8 |
| O-3 | Offline re-wrap as the procedure, re-entry as the fallback? | Yes (D-12) |
| O-4 | A running silo that finds another tenant: not ready (traffic stops for its own tenant too), or alarm only? | Not ready: a silo that is not one should not serve. Alarm-only is one line of difference in C4 |
| O-5 | Scopes written by the platform, or self-service by tenants with first-come ownership? | The platform: first-come is the attack |
| O-6 | Trust anchors in configuration, or as data with an API? | Configuration for v1.0 |
| O-7 | A forwarded client certificate (RFC 9440 `Client-Cert`) from an L7 proxy? | Not in v1.0. Later, only from a forwarder that itself authenticates to the gateway with a client certificate named in configuration |
| O-8 | An explicit credential wins, and the literal `client-certificate` asks for the certificate? | Yes (D-20) |
| O-9 | Identity kinds: URI and DNS names only? | Yes; e-mail names, the subject and fingerprints stay out |
| O-10 | The ledger kind of a certificate request: `service_account` with the mapping's ID, or a new kind by a non-rolling migration in a later minor? | The first for v1.0 |
| O-11 | No revocation list, `client_max_lifetime` off by default? | Yes; a default bound would refuse existing public-key infrastructures |
| O-12 | Mutual TLS on the administration listener? | No: not asked by IAM-15; people sign in with the identity provider |
| O-13 | Should the tool encrypt the bundle? | No: it would need a third key and its handling; the guide treats the bundle as a backup |
| O-14 | Import in one transaction, or resumable in batches? | One transaction for v1.0 (R-7) |
| O-15 | `tenancy.cell_name` as a key? | Yes, optional |
| O-16 | Carry the visible catalogue as dependencies and leave platform prices behind? | Yes: rules and ledger rows keep their meaning; prices are the cell's commercial setting |
| O-17 | Limits or model lists per certificate mapping? | No: one service account per workload gives both |
| O-18 | The pin by ID, and a new silo tenant created before the pin is set? | Yes (D-1, D-5) |

### Maintainer decisions on the open points (2026-12-04)

| Point | Decision |
|---|---|
| O-1 | The transfer user (`BYPASSRLS`, `SET ON PARAMETER session_replication_role`), created for the move and dropped after it; no schema surface |
| O-2 | `release` removes every row of the tenant at the source, under the guards of D-11; the platform audit chains of both cells are the trace |
| O-3 | Offline re-wrap of the data keys is the procedure; re-entry (`import --without-secrets`) is the documented fallback |
| O-4 | A running pinned cell that finds another tenant turns not ready |
| O-5 | Certificate scopes are written by the platform only |
| O-6 | Trust anchors in configuration (`listeners.inference.tls.client_ca_file`), read at start |
| O-7 | No forwarded client certificate in v1.0; only certificates from a TLS connection Pandokos terminated |
| O-8 | An explicit credential wins; the literal `client-certificate` asks for the certificate |
| O-9 | Identity kinds: the single URI SAN (SPIFFE included), else the single DNS SAN |
| O-10 | Ledger kind `service_account` with the mapping's ID in `key_id` |
| O-11 | No revocation list; `client_max_lifetime` off by default |
| O-12 | No mutual TLS on the administration listener |
| O-13 | The bundle is not encrypted by the tool; the guide treats it as a backup |
| O-14 | Import in one transaction for v1.0 |
| O-15 | `tenancy.cell_name` as an optional key |
| O-16 | The visible catalogue moves as dependencies; platform prices stay behind |
| O-17 | No limits or model lists per certificate mapping |
| O-18 | The pin by tenant ID; a new silo tenant is created before the pin is set |

### Deviations of the implementation from the plan

1. **Part A.** The configuration keys are real from the scaffolding (`tenancy.*`, `listeners.inference.tls.client_*`);
   the config tests and two guides said "accepted and not used yet" until part E rewrote them. `cells.NewPair(tb)` is
   the name of the pair constructor (not `Pair`); it starts the pool with its catalogue for every role and
   `StartSilo(pinned, extra...)` starts an unpinned silo for a zero ID. `Move` of `test/cells` does not suspend, resume or
   route: the caller does, with `tenant suspend` and `tenant reactivate` (the cell's API through the CLI), once a process
   of the cell runs; the one exception is T-1293, where the imported tenant is made active by SQL because the pinned
   silo's administration refuses another tenant's routes, and that is the point of the test. `World.ConfigFile()` writes the generated YAML. `dbtest.Passwords()` includes
   the move users. The new authentication reasons were constants only in part A and were added to `Reasons` by the
   certificate steps.
2. **Migration `0019` in C4, not C9.** The full text of section 5.11, including section 3 (the erasure functions) and the
   certificate tables, was added with the pin (C4) together with its sqlc output and `migrations.sum`; C9 built on it.
   Lint rule L-24 accepts a `REVOKE` on an object the same migration creates. After any new migration `make next-binary`
   and `NEXT=incompatible make next-binary` must be regenerated before `TestRollingOnly`.
3. **The pin in administration.** The check is in `beforeKey` and `beforeSession` for any path with a `{tenant}`
   parameter (not only in `decide`), so that the `404` precedes every tenant-scoped handler; a debug line
   `cell pin check failed` was added to the log reference for a count that could not be made.
4. **`internal/tenantmove` and the repository rules.** The `depguard` configuration allows pgx there; the rule "no SQL
   outside the store" and the events test skip the package and `inventory.go`; `T-R10` allows it (ADR 0085). The package
   adds `vault.BuildProviders(ProviderSettings)`, `UnwrapDataKey`, `RewrapDataKey`, `DataKey.OpenSecret`,
   `store.ConnectDirect` and `test/cells` `Pair.ShareCatalogue`. The dependency set of a move is every model and provider
   the tenant sees, and a same-name, different-ID row refuses the import. `FuzzReadManifest` and `FuzzCopyText` are in
   the Makefile and the parser table of the security model besides `FuzzCertificateIdentity`.
5. **Tests changed minimally.** `TestCertificateScopeOverlap`: the case "longer then suffix" expected `.api.sfr.example`
   to overlap the exact `api.sfr.example`, which contradicts the rule that a bare domain is not under its own suffix; the
   case follows the design. The e2e tests expect schema 19. `TestChartFiles` lists the two new values files of `ci/`
   (`mtls.yaml`, `silo.yaml`), and `ciFiles` of the chart tests gained `mtls.yaml`. The bridge test (T-1295) mounts files
   with mode 0644 (the HAProxy image runs as an unprivileged user that cannot read a 0600 file of the test's directory) and
   runs `haproxy -c -V`, because HAProxy 3.4 prints "Configuration file is valid" only with `-V`.
6. **Certificate commands** are in `internal/cli/certificates.go`; `certificate-mapping scopes` lists the tenant's own
   scopes (a tenant reads them through `listTenantCertificateScopes`).
7. **The chart.** The value schema closes `config.tenancy` (two keys, with a pattern for the ID and for the name), which the
   plan did not say but T-1336 needs ("an unknown tenancy key" must fail); a future key of `tenancy` must be added to the
   schema. The chart is version 0.5.0 and its `appVersion` is not changed (the release process sets it).
8. **D3 changed nothing.** The cluster sub-step (T-1337) was written with the tests in part B and the fuzz targets were
   added to the Makefile in the steps that created them; the compose and kind legs of `ci.yml` already run the new
   tests, so the workflow is untouched.
9. **The L-15 flake.** The role lint of `test/isolation` reported the transient `pandokos_transfer_<random>` logins that
   the move suites make members of `pandokos_owner` while other packages ran on the same cluster. L-15 now skips a member
   of `pandokos_owner` named `pandokos_transfer_%`; a runtime role, or a member of any other role, is still a finding. No
   new lint case was added: a membership is cluster-wide, so a test that creates one would disturb the packages running
   beside it.
10. **The `Tenancy` struct** moved from `internal/config/tenancy.go` to `config.go`, because `TestCellsGuide` reads
    `config.go` for the yaml tags of the keys it names.
11. **Documents.** The review record of the threat model has rows for TB-11 and TM-71 to TM-80 as "test added", as 8.2 did
    for its rows (the release review covers them). The four sentences for the v1.0 release notes are kept at the end of `docs/releases/v0.4.0-draft.md`, because a test allows one draft page. The ADRs are `proposed`; the
    sprint's status is left to the orchestrator.
12. **Part F: three test faults found by the full run under load** (no product change). The M77 instrument test changed
    the flag its source reads while the metrics reader called the source from its own goroutine (a data race under
    `-race`; the flag is atomic now). `test/replicas` ran with the default 100 ms wait for the counter store, so on a host
    loaded by the other suites a reservation was refused with 503 (`TestRollingRestartWithTraffic`, which fails the same
    way on the design baseline 712e7d9, and `TestLimitsAsOneInstance`); the common environment of the package sets
    `limits.store.valkey.timeout` to 1 s, and the store-outage tests still set their own. The restarted-store test of
    `internal/resolver` seeded its ledger rows "five minutes ago", which is the day before in the first minutes after
    midnight UTC; the rows are now inside the current day.
13. **Review round 1: the rows of the move carry the digest as exported.** The re-wrap rewrites the manifest, so
    `tenant.export_for_move` carried the digest before it and `tenant.move_in` / `tenant.move_out` the digest after it.
    The two moves' rows (the tenant's `move_in` too) now carry `source_manifest_sha256`, the digest of the manifest as
    exported (`data_keys.source_sha256` after a re-wrap, the manifest's own digest otherwise), and T-1308 asserts it
    equals the export row's. ADR 0085, `audit.md` and `tenant-move.md` say so.
14. **Review round 1: release and the platform's events.** A foreign key forces `release` to delete the
    `platform_outbox_event` rows that name the tenant, which leaves holes in an append-only log. The platform has no
    consumer cursors (its events are pulled with `exportEvents`), so the planned refusal "while a destination's cursor is
    behind" cannot be written; the conservative form is used instead: `release` exits 3 with the count and the sequence
    range while any such row exists, unless `--discard-platform-events` is given; the rows are saved in
    `bundle/tail/platform_outbox_event.copy` and `tenant.move_out` records the count. Declared in ADR 0085 and
    `tenant-move.md` (the contradictory sentence of the inventory table is corrected). Tested in T-1309.
15. **Review round 1: a lost receipt.** `verify` writes `receipt.json` again (`"recreated": true`) when the bundle has none,
    the cell holds the `tenant.move_in` row of the manifest's digest and the comparison passes; the row counts are the
    manifest's, the version is that of the binary that wrote it. The import's error names the command. Documented in
    `tenant-move.md`; tested by `TestVerifyWritesALostReceipt`.
16. **Review round 1: notices.** Import and release also send `pandokos_cache` `issuers` (always, not only when the bundle
    holds issuers or certificate scopes: it only drops a cache), so that a source gateway stops serving a released
    tenant's scope at once. Tested by `TestMoveNotifiesTheCaches`.
17. **Review round 1: tests.** T-1293 now has a client authority, a TLS inference listener and a token issuer on both cells
    of the pair (`Pair.UseInferenceTLS`; the edge speaks https to such a cell and never presents a certificate); it shows
    that the pool serves B's key, token and certificate, requires `401` for all three at the silo, `401` for B's
    administrator key, `503` on every listener within the check interval, and `200` for A's key. T-1312 reactivates with
    the API, releases at the pool and takes the delivery count after the move. T-1332 uses caches of 60 s and a bound of
    5 s (the refusal comes in milliseconds, so only the notification explains it). `NewSchemeClient` moved from a test
    file of `test/topology` to a file of the package.
