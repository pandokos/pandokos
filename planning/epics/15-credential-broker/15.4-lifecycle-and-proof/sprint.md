---
id: SPRINT-15.4
title: Lifecycle and proof
epic: EPIC-15
release: v0.6
status: done
design: frozen 2026-12-23
---

# Sprint 15.4 — Lifecycle and proof

- Epic: [15 — Credential broker](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 15.4; the requirements BRK-09 and KRN-06, the last sentence of BRK-03, the acceptance
  criteria of R6; "Consequences for later sprints" of [15.1](../15.1-connections/sprint.md) (§11),
  [15.2](../15.2-the-brokered-call/sprint.md) (§11) and [15.3](../15.3-renewing-credentials/sprint.md) (§11). "§n of
  15.x" refers to those documents; "§n" alone refers to this one.
- Base: `main` after the second pull request of 15.3 (schema 34, probe 35). This design was written while that pull
  request was being built; what it relies on is what the frozen design of 15.3 says and what the branch already holds
  (migrations 0033 and 0034, the handlers of applications and consents). §12 lists what must be read again on the
  merged code.
- Risk class: **high** (the export of a store of credentials; a check that opens every sealed value of a bundle;
  operations by which the platform and an organization stop and destroy a tenant's credential; a job that deletes
  records; a function that reads across the tenants of an organization)
- Decisions implemented: ADR 0034, 0047, 0061, 0066, 0067, 0069, 0081, 0088, 0095, 0098, 0099, 0100
- Decision records changed: **new ADR 0101** (records, export and oversight of connections); **amendments** of ADR
  0034, 0047, 0066, 0067, 0069, 0081, 0088, 0095, 0098, 0099 and 0100. Texts in plan.md, part E.

## 1. Outcome

After this sprint the credential broker is complete for v0.6, and the epic can be closed.

- **A tenant's export holds its connections and the records of its calls** (§5.1): two more files, no secret and
  no ciphertext in either.
- **The records of calls can be read**, by time, connection, account and request, and **are removed after a
  configured time** by the worker (§5.2, §5.3).
- **A bundle of a move is checked to the last sealed value**: `rewrap` opens, in memory, every credential and
  every token the module carries, as it does for provider credentials (§5.4).
- **The platform and an organization oversee connections** as they oversee provider credentials: they read the
  metadata, stop a connection and revoke its credential, each with a reason that the tenant reads on the
  connection. An organization sees which connections of which tenants use one of its applications (§5.5, §5.6).
- **The OAuth applications are in the organization's declarative document**, without their secret (§5.7).
- **The epic's promises are proved end to end**: every presentation scheme against a service that enforces it,
  both grants against a real authorization server (the Keycloak the CI already runs), a replaced refresh token, a
  revoked consent, a revocation the provider confirms, the deletion of a tenant, and the move of an organization
  whose connections work at the destination with no write (§7, §9).
- **The guide is finished and a guide for integrators exists** (§5.9). The evidence for KRN-06 and the table of
  the R6 criteria are written (§5.10, §9).

The kernel is not changed: no non-test file under `internal/kernel` (§5.10).

## 2. Scope

### In scope

1. Module migration `0035_connection_lifecycle.sql`: one index, three columns of `connection`, one function. The
   probe becomes `0036_probe.sql`.
2. Two kinds of the tenant export; `CheckSecrets` and `Columns` of the move part.
3. `listConnectionCalls` and its permission; the retention job of the worker and its configuration key.
4. The oversight: four operations of the platform, four of an organization, one list of the connections that use
   an application; four permissions.
5. The member `oauth_applications` of an organization document.
6. The CLI commands of the ten operations.
7. The end-to-end proofs of §9, among them a second realm of the Keycloak of the `idp` job.
8. The documents: the guide completed, the guide for integrators, ADR 0101, the amendments, the references, the
   release notes, the evidence of KRN-06, the table of R6.

### Not in scope

- A read of the records of calls by the platform or by an organization. They are the tenant's attribution; the
  operator has the line `brokered call` by request ID, and an organization that needs them acts in the tenant
  through a support action (ADR 0061).
- The outcome of a call in its record; counters or limits per connection; a report over the records.
- A lock that keeps a tenant from enabling again a connection stopped from outside (§12, O-4).
- An oversight that creates, changes, enables, writes a credential or starts a consent: no such operation exists.
- An instrument for the retention job; an operation that streams the records.
- A new container image, CI job or Go dependency.
- The threat model of the broker (epic 10). The request workflow for private networks (after 1.0).
- Closing the epic: the record under `docs/history`, the roadmap and the README are the closing's, after the
  maintainer reviewed the decisions of the four sprints (§11).

## 3. Requirements claimed

| ID | Meaning (from [the requirements](../../../../docs/requirements/README.md)) | Claimed here |
|---|---|---|
| BRK-09 | "A tenant's connections are part of its export (without secrets), its deletion (the credentials erased with the tenant's data key) and the move of its organization between cells" | In full. The eraser and the move tables exist since 15.1 to 15.3; this sprint adds the export, the check of a bundle and the proofs through the built binary |
| KRN-06 | "A module is plugged in through one contract […] so that adding a module changes none of them. The contract is internal" | The evidence of the second module (§5.10): what the epic changed in the kernel, each change general and none naming the module; this sprint changes nothing |
| BRK-03, last sentence; ORG-10 | "Service accounts of an organization or of the platform make no brokered call" | T-1853. No earlier test asserted it by name (§12) |
| BRK-07 | "every brokered call is attributable to request, tenant, caller and connection" | The read of the records (the write is 15.2's) |
| BRK-08, CAT-10 | "a declarative kind without their secrets" | For the applications of an organization |
| AZ-08, as ADR 0034 reads it | A platform administrator sees metadata and can disable or revoke, never read or replace | Extended to connections, and to an organization for its tenants |
| TEN-08, ORG-06 | Another tenant's or organization's resource answers as one that does not exist | The ten operations |
| R6, acceptance criteria | Section 7 of the requirements | The table of §9, criterion by criterion |

## 4. Repository layout

In the module: migration 0035; `queries/sql/lifecycle.sql` (new); `export.go` (new: the two kinds); `lifecycle.go`
(the move part gains three members) and `movecheck.go` (new: `CheckSecrets`); `retention.go` (new: the job);
`cbadmin/calls.go` and `cbadmin/oversight.go` (new); `cbdeclare/applications.go` (new); `perm/perm.go`. In the
shell: `internal/config/broker.go` (one key), `cmd/pandokos/modules.go` (one option), `internal/cli/connections.go`.
Tests: `test/idp/broker_test.go` with `test/idp/keycloak-broker-realm.json.tmpl`; `test/instance`, `test/e2e`,
`test/cells`. No new package: the ownership map gains nothing but what a repository test reads from the code.

## 5. Architecture

### 5.1 The two kinds of the tenant export

```go
// internal/modules/credentialbroker/export.go
var exportKinds = []tenantexport.Kind{
    {Name: "connection", File: "connections.ndjson", Def: "connection", Order: 170, List: "listConnections"},
    {Name: "connection_call", File: "connection_calls.ndjson", Def: "connection_call", Order: 180, List: "listConnectionCalls"},
}
```

- **Both are plain list kinds**: the writer pages the operation with its cursor
  (`internal/kernel/tenantexport/writer.go:167-196`) and the generator takes the schema of a line from the
  `items` of the operation's answer (`internal/apigen/exportschema.go:28-33`). Nothing is written for them but the
  two lines above. The orders follow the kernel's last, 160 (`tenantexport.go:51`).
- **`connection`** is the representation a tenant reads (`Connection`, `api/openapi/admin.v1.yaml:7871`): the
  definition, the access list by account name, `credential` (fingerprint, hint, key version, time: the metadata
  of 15.1), `grant` (`consented_at`, granted scopes, `renewable`, `renewed_at`, `access_token_expires_at`, the
  last failure: §5.8 of 15.3) and `status`. The grant's metadata therefore costs nothing: it is in the view
  already. A connection that names an application shows the application's name and base address and nothing
  else of it: the application is the organization's and is in the organization's document (§5.7).
- **Never a secret, never a ciphertext.** The administration role holds no `SELECT` on `connection_credential.sealed`
  (`0028_connections.sql:153-154`), on the sealed columns of `connection_grant` (`0032…sql:120-122`,
  `0034…sql:177`) or on `connection_consent.verifier_sealed` and `connection_revocation.token_sealed`
  (`0034…sql:285-293`): the export goes through the administration API, so the database refuses what a mistake in
  a handler would return. T-1840 walks the two schemas for a member that could hold one; T-1841 searches the files
  for the canaries and for the stored bytes of every sealed column.
- **`connection_call`** has every record the retention kept (§5.3), newest first, in pages of the default size.
  A tenant with a million records is read in twenty thousand requests; the retention is what bounds it (R-4).
- **The format version stays 1**: an added file is an addition (ADR 0069, decision 4). `manifest.files` gains two
  entries.
- **What changes outside the module**, tests only: `TestTenantExportOfV04` compares the files of the binary's
  kinds with those of v0.4 and fails for any added file (`internal/kernel/tenantexport/v04_test.go:71-75`); it
  must compare the kinds of v0.4, the kernel's and the gateway's. The fake of the writer's tests answers the two
  new operations with an empty page. Reading a tenant for its export now needs `connection:read` and
  `connection_call:read`: the guide and the release notes say so.

### 5.2 Reading the records of calls

`GET /v1/tenants/{tenant}/connection-calls` — `listConnectionCalls`, tag `connections`, permission
**`connection_call:read`** (§5.8, O-1). Newest first, always; no `sort`.

| Parameter | Form | Meaning |
|---|---|---|
| `limit` | 1 to 200, default 50 | As everywhere |
| `cursor` | the `next_cursor` of the previous page | Valid only with the same filters, as for usage records |
| `from`, `to` | RFC 3339, each optional | `started_at` in [`from`, `to`). Without them, everything that is kept. No largest window: the export reads the whole table through this operation |
| `connection` | a connection name | Records whose `connection_name` is this. By name, because a record outlives its connection |
| `service_account` | an ID | Records whose `actor_id` is this |
| `request_id` | 32 hexadecimal digits | The record of one request (index `connection_call_request_idx`) |

```yaml
ConnectionCall:
  type: object
  additionalProperties: false
  required: [id, started_at, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method]
  properties:
    id: {$ref: '#/components/schemas/ID'}
    started_at: {type: string, format: date-time}
    request_id: {type: string, pattern: '^[0-9a-f]{32}$'}
    connection_id: {$ref: '#/components/schemas/ID'}
    connection_name: {$ref: '#/components/schemas/Name'}
    actor_id: {type: string, description: The service account that called.}
    actor_name: {type: string}
    key_id: {type: string, description: 'The key, or the subject mapping of a token.'}
    method: {type: string}
ConnectionCallList:
  type: object
  additionalProperties: false
  required: [items]
  properties:
    items: {type: array, items: {$ref: '#/components/schemas/ConnectionCall'}}
    next_cursor: {type: string}
```

- Answers: `200`, `400` (a filter that does not parse, `from` not before `to`, a cursor of other filters), `401`,
  `403`, `404`, `500`, `503`. The members are the columns of the table of 15.2 (§5.9 of 15.2), no more: a record
  says that an account began a call through a connection; it has no path, query or outcome.
- The statement is the one of usage records (`internal/modules/llmgateway/queries/sql/usage.sql:39-57`): the
  window, the optional filters, the keyset `(started_at, id) <` the cursor's pair, `ORDER BY started_at DESC, id
  DESC`. It needs an index the table does not have: migration 0035 adds `(tenant_id, started_at, id)`. A filter by
  connection or account walks that index and discards; no index per filter is added (R-4).
- A suspended tenant is refused as on every tenant route. A platform or organization principal is refused: the
  permission is of the tenant scope.

### 5.3 Retention of the records

| Key | Variable | Type | Default | Bounds |
|---|---|---|---|---|
| `credential-broker.call.record_retention` | `PANDOKOS_CREDENTIAL_BROKER_CALL_RECORD_RETENTION` | duration | `2160h` (90 days) | 24 h to 87600 h (ten years), whole hours |

Scope installation, read by `serve`, used by the worker role. The form is that of `events.retention`
(`internal/config/events.go:50,94-96`).

- **A job of the module in the worker**, `Connection call retention`, registered with `Registrar.Job` beside the
  hygiene job of 15.3: at start and then every hour. For each tenant that is active or suspended (the kernel's
  statement `ListTenantsForWorker`, which the gateway's retention uses the same way,
  `internal/modules/llmgateway/reports/retention.go:111`), in the tenant's session, it deletes the records whose
  `started_at` is older than the retention, 5000 at a time, until a batch is not full or the tenant took 30
  seconds. A tenant that fails does not stop the others. This is the kernel's janitor of events, shape for shape
  (`internal/kernel/outbox/janitor.go:68-154`), in the module because the table is the module's.
- **No migration is needed for it**: the worker role already holds `SELECT` and `DELETE` on the table
  (`0030_connection_calls.sql:36-37`), and the index of §5.2 makes the delete a range scan. The cut-off is
  computed by the database (`now() - make_interval(hours => $1)`).
- **Two log lines**, in the log reference: `connection call retention applied` (info; `records`), written when a
  pass removed something, and `connection call retention failing` (warning; `error_class`, `sqlstate`,
  `failures`), at most once an hour. No instrument (D-9).
- The records of a tenant being deleted are the eraser's (15.2). Nothing of a deleted tenant is kept.

### 5.4 The move: the check of a bundle

`organization-move rewrap` opens, in memory, every data key of a bundle and every sealed secret, and refuses a
bundle in which one does not open (`internal/kernel/move/rewrap.go:315-357`); a module's secrets are opened by
its `CheckSecrets`, which the kernel calls with a function that gives the data key of a key version **in a domain
of that module only** (`rewrap.go:333-338`). The broker's part has none today (`lifecycle.go:91-94`): its
credentials cross without the check (15.1, "As built"). The part gains two members:

```go
move.Part{Owner: Name, Tables: …, OrganizationTables: …,
    Columns:        map[string][]string{"connection_credential": columnsCredential, "connection_grant": columnsGrant},
    CheckSecrets:   checkSecrets}

func checkSecrets(dir, tenantID string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error)
```

- **`columnsCredential`**: `tenant_id, id, connection_id, key_version, sealed, fingerprint, hint, created_at`
  (`0028…sql:38-46`). **`columnsGrant`**: `tenant_id, connection_id, settings_version, key_version, access_id,
  access_sealed, access_obtained_at, access_expires_at, scope, failure, failed_at, failures, retry_at, lease_token,
  lease_until, updated_at, application_version, refresh_id, refresh_sealed, consented_at` (`0032…sql:79-94`, then
  the four columns `0034…sql:167-168` adds at the end). The export and the import compare the lists with the
  catalogue (`internal/kernel/move/conn.go:163-172`), so a later migration that changes one of the two tables
  cannot pass the offline step unnoticed.
- **`checkSecrets`**, for one tenant of the bundle, on the model of the gateway's
  (`internal/modules/llmgateway/gwmove/part.go:152-200`):
  - each row of `connection_credential`: the sealed value opens under the record `id` with the data key of
    `key_version` in the domain `connection.CredentialDomain()`, and its fingerprint equals the stored one;
  - each row of `connection_grant`: `access_sealed` opens under `access_id` and `refresh_sealed` under
    `refresh_id`, each when present, with the data key of the row's `key_version`. A grant has no fingerprint:
    the authenticated opening is the check. A row with neither token is skipped;
  - every plaintext is cleared as soon as it was checked; the count of opened values is returned; an error says
    which kind of value failed ("a sealed credential of a connection", "a sealed token of a connection") and
    never quotes a value, a name or an identifier.
- **The tables it does not read**, and why: `connection`, `connection_service_account` and `connection_call`
  hold no sealed value; `connection_consent` and `connection_revocation` are not in a bundle (class excluded,
  §5.11 of 15.3); the secret of an application is a row of the kernel's `organization_secret`, which the kernel
  opens and wraps itself (§5.2 of 15.3). T-R170 keeps this true: a `bytea` column of a table of a module is
  either named in the part's `Columns` or belongs to a table the part excludes.
- **What a bundle does not carry is said in the documents, not by the command.** `move.Part` has a member
  `ExportWarnings` (`internal/kernel/move/inventory.go:67-68`), but nothing in the kernel or the shell calls it: a
  function given there would never run. This sprint does not use it and does not make the kernel call it (that
  would be a kernel change for one module's convenience). The move guide and the connections guide say, as a
  checklist before an export: a consent started and not completed must be started again at the destination; a
  revocation not yet told to its service will not be told; a private connection needs its network in the
  destination's `credential-broker.private_networks`; the destination's redirect address must be registered at
  the provider of each application before the next consent there. The unused member is an item for issue 189
  (§11).

### 5.5 Oversight by the platform and by an organization

The model is ADR 0034's, as it is built for provider credentials
(`internal/modules/llmgateway/gwadmin/tenant_credentials.go`, `organization_credentials.go`,
`credentials.go:137-170`): metadata, disable and revoke with a reason, each in the session of the tenant named
by the path, the audit row in the tenant's log with the outside principal as actor. One implementation with a
side (the tenant itself, the platform, an organization) serves both levels.

| Operation | Path | Permission |
|---|---|---|
| `listTenantConnections` | `GET /v1/tenant-connections/{tenant}` | `tenant_connection:read` |
| `getTenantConnection` | `GET /v1/tenant-connections/{tenant}/{connection}` | `tenant_connection:read` |
| `disableTenantConnection` | `POST /v1/tenant-connections/{tenant}/{connection}/disable` | `tenant_connection:revoke` |
| `revokeTenantConnection` | `POST /v1/tenant-connections/{tenant}/{connection}/revoke` | `tenant_connection:revoke` |
| `listOrganizationTenantConnections` | `GET /v1/organizations/{organization}/tenants/{tenant}/connections` | `organization_connection:read` |
| `getOrganizationTenantConnection` | `GET …/connections/{connection}` | `organization_connection:read` |
| `disableOrganizationTenantConnection` | `POST …/connections/{connection}/disable` | `organization_connection:revoke` |
| `revokeOrganizationTenantConnection` | `POST …/connections/{connection}/revoke` | `organization_connection:revoke` |

- **The paths and their shape** are those of the credentials' oversight (`admin.v1.yaml:1932-2030`,
  `2546-2640`), with the same parameters, the same list parameters as `listConnections` (`limit`, `cursor`,
  `sort`, `status`), the body `RequiredReason` and `x-pandokos-reason: required` on the four changes. Tags
  `tenant-connections` and `organization-connections`, owner `credential-broker`. Every operation answers the
  representation `Connection`, the one the tenant reads (§5.1): that is the metadata. No operation accepts a
  secret, and none returns one.
- **Where it runs.** The platform's: `store.DB.WithTenant` after the tenant was read to exist, else `404`. The
  organization's: `admin.Base.InOrganizationTenantPath` (`internal/kernel/admin/kit.go:112-130`), which answers
  the same `404` for a tenant that does not exist, is another organization's or is not an ID.
- **Disable.** The connection is locked; `enabled` becomes false and the stop is written on it: who (`platform`
  or `organization`), the reason, the time. A connection the tenant had disabled itself gains the stop. A
  connection already stopped from outside is answered as it is, with no write and no audit row.
- **Revoke** is disable and, in the same transaction, the destruction of what the connection holds: the stored
  credential of a static or client-credentials connection with its grant (what `revokeConnectionCredential`
  does); the grant and a started consent of a connection of an application, through `connection_grant_revoke`,
  which hands the token to the queue that tells the service (§5.5 of 15.3). Where the tenant's own revocation
  answers `409` when there is nothing to revoke, this one still stops the connection and says what it found.
- **Revoke uses the paths of the tenant's own revocation**, statement for statement (`DeleteConnectionCredential`,
  `RevokeConnectionGrant`, which calls `connection_grant_revoke`): what 15.3 guarantees for one holds for the
  other. In particular **a return in flight**: a consent whose row the return has already taken when the
  revocation commits must store nothing afterwards. 15.3 compares the grant with
  what the return saw when it took the consent (T-1845 proves it for both revocations). That leaves one case: with no
  earlier grant there is nothing to compare, and the first consent of a connection completes. For a stop from
  outside it must not: `StoreConsentGrant` also requires `stopped_by IS NULL`, and the return ends as
  `connection_changed`.
- **No consent is started on a connection stopped from outside**: `startConnectionConsent` answers `409
  invalid_state` ("the connection was disabled by the platform" or "by its organization"; "enable it first").
  Otherwise a person could be sent to consent for a connection that an operator has just stopped.
- **The tenant's state.** In a **suspended** tenant the oversight works (that is when it is most wanted), but
  the sender skips a suspended tenant's queue (`connection_revocation_take`) and the hygiene job deletes the row
  after fifteen minutes, so "queued" would be untrue. There the handler does not call `connection_grant_revoke`:
  it deletes the grant and the started consent with the statements the administration role already has
  (`DeleteConnectionGrant`, `DeleteConnectionConsent`), queues nothing, and answers and audits
  `service_revocation: not_sent` when a token was held (`nothing_to_revoke` otherwise). The enumeration
  `ConnectionServiceRevocation` gains `not_sent`: "the tenant is not active, so the service was not told: revoke
  at the provider". In a tenant that is **being deleted or beyond**, a write is refused by the database
  (`tenant_open`): disable and revoke read the tenant's state first and answer, before any write, what the
  oversight of provider credentials answers for such a tenant (`404` or `409`; part A reads which and the tests
  pin it), never `500`. The reads keep working as theirs do.
- **A residual, documented**: starting a consent deletes the queued revocations of the application for that
  tenant (`cbadmin/consent.go:136`, so that a new grant is not revoked by an old telling). A consent started
  again within the sender's delay after a revocation therefore cancels the telling of the old token. The guide
  says so, and that the provider's own page is where a consent is ended for certain.
- **The stop is on the connection, where the tenant reads it** (O-3):

```sql
ALTER TABLE pandokos.connection                                   -- module migration 0035
    ADD COLUMN stopped_by text, ADD COLUMN stopped_reason text, ADD COLUMN stopped_at timestamptz,
    ADD CONSTRAINT connection_stopped CHECK (
        (stopped_by IS NULL) = (stopped_reason IS NULL) AND (stopped_by IS NULL) = (stopped_at IS NULL)
        AND (stopped_by IS NULL OR (NOT enabled AND stopped_by IN ('platform', 'organization')
                                    AND char_length(stopped_reason) BETWEEN 1 AND 500)));
GRANT UPDATE (stopped_by, stopped_reason, stopped_at) ON pandokos.connection TO pandokos_admin;
```

  The representation gains the optional member `stopped: {by, reason, at}`. The check says that an enabled
  connection has no stop: the statement that enables one clears the three columns, and one that forgot would be
  refused by the database.
- **The tenant can enable the connection again** (`updateConnection`, `connection:write`), as it can enable a
  provider credential the platform disabled ("The tenant can enable the credential again",
  `admin.v1.yaml:1984`). Its audit row then has `stop_cleared` with who had stopped it. After a revocation it
  must also write the credential or consent again. What cannot be undone by the tenant is its suspension (O-4).
- **A declarative plan never enables a connection stopped from outside**: an entry with `enabled: true` (or
  without the member) for such a connection is a conflict line that quotes who stopped it, and makes no call.
  Undoing a stop of the platform is a decision a person takes with `connection update`, not a side effect of an
  apply.
- **What a call sees.** Nothing new: `enabled` false is `409 connection_disabled` (§5.6 of 15.2), and the change
  reaches every instance by the notification of the row (`0030…sql:42-43`), `cache.credential_ttl` being the
  bound. No code, metric or log line is added.
- **Audit**, in the tenant's log, resource type `connection`:

| Action | Reason | Detail |
|---|---|---|
| `connection.disable` | the request's | `name`, `by` |
| `connection.revoke` | the request's | `name`, `by`, `credential_discarded`, `grant_discarded` when true; `service_revocation` (`queued`, `not_configured`, `not_sent`, `nothing_to_revoke`) for a connection of an application |
| `connection.update` (the tenant's) | | gains `stop_cleared: "platform"` or `"organization"` when it enables a stopped connection |

  A row an organization writes names the organization (`internal/kernel/audit/audit.go:126-133`).
- **Service accounts of the platform and of an organization administer and never call.** `connection:use` is a
  permission of the tenant scope, a platform or organization principal has no tenant, and no oversight permission
  gives it. T-1853 proves it at the listener, with a key and with a token of each level.

### 5.6 Which connections use an application

`GET /v1/organizations/{organization}/oauth-applications/{name}/connections` —
`listOrganizationOAuthApplicationConnections`, tag `connections`, permission
`organization_connection:read`. It answers pages of

```yaml
OAuthApplicationConnection:
  type: object
  additionalProperties: false
  required: [tenant_id, connection, enabled, consented]
  properties:
    tenant_id: {$ref: '#/components/schemas/ID'}
    connection: {$ref: '#/components/schemas/Name'}
    enabled: {type: boolean}
    consented: {type: boolean, description: A consent given through the current version of the application is stored and usable (a refresh token, or an access token not yet expired).}
```

ordered by tenant and connection, with `limit` and `cursor`. It is what an organization reads before it disables
an application, changes a member that ends every consent, or asks why a deletion was refused (the `409` of §5.3
of 15.3 names no tenant). With the tenant's ID it goes on with the operations of §5.5.

A session of an organization reads no table of a tenant, and the tables of a tenant have one policy. So the read
is one definer function, as the module's hygiene job and the gateway's totals of an organization are
(`0034…sql:597-626`; `internal/modules/llmgateway/migrations/sql/0025_governance.sql:267-331`):

```sql
CREATE FUNCTION pandokos.organization_oauth_application_connections(
        p_application_id uuid, p_after_tenant uuid, p_after_connection uuid, p_limit integer)
    RETURNS TABLE (tenant_id uuid, connection_id uuid, connection_name text, enabled boolean, consented boolean)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp;
-- EXECUTE: pandokos_admin only
```

- It returns nothing unless the session is an organization's (`pandokos.organization_scope()`) and the
  application is a row of **that** organization. It then visits the tenants of the organization
  (`pandokos.organization_tenant_links(organization_id)`, as `oauth_application_tenants` does), in the order of their IDs from `p_after_tenant`, each in its own session
  setting as `connection_hygiene` does, and returns the connections whose `application_id` is the argument, after
  the cursor's pair, at most `p_limit` (1 to 201). `consented` uses the predicate of the view a tenant reads (`GetConnectionGrantView`,
  `queries/sql/grants.sql:153-161`): a row of `connection_grant` at the connection's `settings_version` and the
  application's version, with a refresh token, or with an access token that has not expired. It restores the caller's settings.
- It reads five columns and no other, takes typed arguments, and is in the list of definer functions of the
  schema lint (L-14, L-22). What it gives an organization is the names and the state of its own tenants'
  connections, which `organization_connection:read` gives it one tenant at a time anyway.

### 5.7 The applications in an organization's document

The member `oauth_applications` of a document of kind `organization` (`declare.KindOrganization`), section order
90 and plan step 90: after the kernel's last members of that kind, 70 and 80
(`internal/kernel/declare/kernel_sections.go:28-29,48-49`). An entry:

```yaml
oauth_applications:
  - name: crm
    description: The CRM of the group
    base_url: https://api.crm.example
    authorization_url: https://login.crm.example/oauth/authorize
    token_url: https://login.crm.example/oauth/token
    revocation_url: https://login.crm.example/oauth/revoke      # optional
    client_id: 3f1c…
    client_auth: basic
    scopes: [contacts.read]
    authorization_params: {access_type: offline}
    enabled: true
```

The client secret has no place in it; an unknown member is refused, as in every section. The model is the
sign-in provider of an organization, whose secret a document cannot carry either
(`kernel_sections.go:1089-1103`).

- **Export**: every application, sorted by name; the second result lists `oauth_application <name>: client secret`
  as left out.
- **Plan**, on what was read:

| The document and the cell | Line |
|---|---|
| An application the cell does not have | **Conflict**: "register it with its client secret first (organization oauth-application set)" |
| A difference in `base_url`, `authorization_url`, `token_url`, `revocation_url`, `client_id` or the set of `scopes` | **Conflict**: "the change ends every consent given through the application" and, for the three members the secret is sent with, "and needs the client secret again"; "make it with organization oauth-application set" |
| A difference in `description`, `client_auth`, `authorization_params` or `enabled` only | **Update**: one `PUT` with every member and no `client_secret`, which keeps the stored secret and the consents (§5.3 of 15.3) |
| An application of the cell that the document does not name | Reported (`not in document`), never deleted |

- **Absent members.** `client_auth` absent means `basic`, the API's default: a document without it, read
  against a cell whose application has `post`, plans an update line to `basic` (shown, never silent).
  `enabled` absent means true; `description` and `revocation_url` absent mean empty; `scopes` compare as a set.
- **Why the second line is a conflict and not an update.** Such a change voids the consents of every tenant at
  once (decision 16 of 15.3). Through the API a person makes it knowingly and reads `consents_voided` in the
  answer. An apply is run on a whole document, often by a pipeline; ending every tenant's consent because a line
  of a file changed is the silent effect the tenant's plan already refuses for a credential (§5.9 of 15.1).
- It works through the generated client only. Reading an organization for `export` or `apply` now reads its
  applications: the caller needs `organization_oauth_application:read`, whatever the document holds.

### 5.8 Permissions

Declared in the module's `perm`, after the last rank in use, 1180 (`perm/perm.go:35-36`):

| Permission | Scope | Rank | Built-in roles named | Description |
|---|---|---|---|---|
| `connection_call:read` | tenant | 1190 | `auditor`, `credential-manager` | Reading and listing the records of the calls made through the tenant's connections |
| `tenant_connection:read` | platform, `InTenant` | 1200 | `platform-auditor` | Reading and listing the connections of a tenant (metadata) |
| `tenant_connection:revoke` | platform, `InTenant` | 1210 | | Disabling a connection of a tenant or revoking its credential, with a reason |
| `organization_connection:read` | organization | 1220 | | Reading and listing the connections of the tenants of the organization (metadata), and the connections that use an application |
| `organization_connection:revoke` | organization | 1230 | | Disabling a connection of a tenant of the organization or revoking its credential, with a reason |

The roles that hold every permission of their scope, or every read of it, take them as they take any other
(`internal/kernel/authz/authz.go:241`): `owner`, `tenant-admin` and `read-only` the first; `platform-admin` the
two of the platform; `organization-admin` the two of the organization and `organization-auditor` its read.
`developer` and `connection-user` do not read the records. The module has twelve permissions. The role golden
and the generated reference change; no kernel file does.

### 5.9 The documents

1. **`docs/operations/connections.md`** is completed, not rewritten: "The record of every call" gains the read,
   the export and the retention; a new section "Oversight" (what the platform and an organization can do, what
   the tenant reads on the connection, how it enables again); "Configuration as a document" gains the
   organization's member; "After an upgrade, deletion and moves" says what the export holds, that `rewrap` now
   opens the module's values, what does not travel (the checklist of §5.4) and what to do at the destination;
   "What it does not do" gains: the records have no outcome, path or query; the platform and an organization do
   not read them; nothing is retried or replayed; a stop from outside is not a lock.
2. **`docs/operations/connections-integration.md`**, new: a guide for whoever builds a back office or a program
   on the broker, in the order of the work.
   - What Pandokos holds and what the integrator still holds (its Pandokos key; the binding of a browser to a
     person, §5.5 of 15.3).
   - Once per organization: the applications, the redirect address, what a change of an application ends.
   - Once per tenant: the service account, the role `connection-user`, the key or token, the connection, the
     access list; the client secret or the consent with its three steps.
   - Calling: the base address `…/-/connections/<name>/`, the one header, what is removed in both directions,
     redirects turned off in the client and why, timeouts, no retry by Pandokos.
   - **The error contract as a table an integrator codes against**: for each of the sixteen codes of a call, who
     answered (`X-Pandokos-Error`), the status, whether to try again and when, and who repairs it (the program,
     the tenant's administrator, the organization, the operator). The list is compared with the code's by T-R171.
   - Watching the state: `status`, the event, `stopped`, the mark of a refused client on the application.
   - Ending: revoking before deleting; the export; the deletion; a move and the redirect address.
   - What the broker does not do, as a list an architect reads before choosing it.
3. **References**: `configuration.md` (the key), `logs.md` (two lines), `audit.md` (two actions, one detail),
   `declarative.md` (the member), `tenant-export.md` (two files; the permissions an export needs),
   `docs/reference/permissions.md` and `tenant-export.v1.schema.json` (generated), the CLI reference,
   `organization-move.md` (the check and the checklist of §5.4), `tenant-deletion.md`, `roles.md`, `upgrade.md` (schema 35),
   `docs/releases/v0.6.0-draft.md`.
4. **ADR 0101** and the amendments (plan part E). **The evidence of KRN-06** is a dated section of ADR 0088,
   which is where the contract is decided (§5.10). **The table of R6** is §9 of this document, and the closing
   of the epic copies it into the record.

### 5.10 KRN-06: what the second module changed in the kernel

Read from `git diff v0.5.0..` on the branch of 15.3 (non-test files under `internal/kernel`), by cause:

| What the kernel gained | Why the broker needed it | Sprint | Names the module? |
|---|---|---|---|
| The contract's tenth method, `Roles()`, with `authz.DeclareRoles`, `RolesOf`, `Role.Owner` (`module/module.go`, `module/check.go`, `authz/authz.go`, `authz/roles.go`) | A role of use is the module's data; `inference` moved to the gateway the same way | 15.1 | No |
| Kernel migration 0029 and `store.DB.UpgradeCompleted` | A new built-in role name must be reserved by a migration that rolls; what the role allows waits for the completed upgrade | 15.1 | No (a role name in a list of reserved names) |
| `admin.Base.GuardGrant` exported (`admin/grant.go`) | The rule against escalation for an access list | 15.1 | No |
| The decoder of an optional object refuses unknown members (`adminapi/runtime.go`) | An update with an object member | 15.1 | No |
| A transport bounded by a list of networks in the egress guard (`egress/guard.go`) | Connections marked private | 15.2 | No |
| The deleter runs the erasers alone, in committed rounds, when the last step leaves rows (`lifecycle/deleter.go`) | A tenant with many records of calls could not be deleted (review of 15.2) | 15.2 | No |
| Kernel migration 0031: the list of event types of a destination becomes a check of form | A second module's event type would have needed a kernel migration | 15.3 | No |
| Kernel migration 0033, `organization_secret`, with its code in the vault, the rotation and the move (`vault/orgrecord.go`, `orgsecret.go`, `rewrap.go`, `move/conn.go`, `inventory.go`, `rewrap.go`) | The first secret of an organization that a module owns | 15.3 | No (a purpose that is data) |
| **Nothing** | Two export kinds, a check of a bundle, a section of an organization's document, five permissions of three scopes, ten operations, two worker jobs | 15.4 | — |

- **What it shows.** The contract had been shaped with one module. Eight changes were needed; each is a general
  mechanism that the next module uses as it is, and T-R167 keeps the kernel from naming the broker or its
  tables. The three questions epic 14 left were answered "no" (§5.12 of 15.2). A whole sprint of lifecycle and
  administration then needed no kernel change, which is what KRN-06 asks: the export, the move, the declarative
  documents and the administration routes walked the list and found the module.
- **What it does not show**, said plainly: the shell is still edited for a module's data plane
  (`cmd/pandokos/serve_broker.go`, `internal/server/server.go`, `internal/config/broker.go`,
  `internal/telemetry/broker.go`), by the decision of 15.2 not to move that wiring behind `Register`; tests of the
  kernel that enumerate the binary's modules had to be adjusted in every sprint (this one: §5.1); and issue 189
  still lists where the kernel names data of `llm-gateway`.
- Epic 16 is the third test, with a port (`Pseudonymizer`) that this epic did not exercise.

## 6. Isolation, permissions, security

- No new table. The isolation harness gains the three columns of `connection` in the matrix of the
  administration role, the function of §5.6 in the list of definer functions, and the cases of T-1848.
- Every one of the ten operations is in the cross-tenant or cross-organization test and in the role matrix.
- **Where a secret is in clear in this sprint**: only inside `checkSecrets`, in the offline step of a move, for
  the time of one comparison, where provider credentials already are. The data key comes from the kernel's
  callback, which refuses a domain of another owner.
- **What the oversight can and cannot do.** It can stop a connection and destroy its credential; it cannot make
  a connection usable, point it elsewhere, or learn a secret. A revocation by an organization tells the external
  service, as the tenant's own does, and may end there what §5.5 of 15.3 describes.
- **Canaries** (T-1861): every credential of every type, in every new output: the two export files, the answers
  of the ten operations, the organization's exported document, the bundle of a move (as text), the lines of the
  retention job, the audit rows of the oversight.

## 7. Test infrastructure and CI

- **A real authorization server: the Keycloak of the `idp` job** (`test/idp/compose.yaml`, pinned by digest; ADR
  0047). No image is added and none is changed. It serves a **second realm, `pandokos-broker`**, from a second
  import file rendered by `up.sh` (`test/idp/keycloak-broker-realm.json.tmpl`, mounted beside the first): the
  realm of the sign-in tests is not touched, and the broker's realm can replace refresh tokens on use and issue
  short tokens without changing what those tests see. The realm has a confidential client with the standard
  flow, PKCE `S256` required and the redirect address of the test origin; a confidential client with a service
  account, for the client-credentials grant; a client that may introspect tokens, for the test's API; one person
  with a generated password; no consent page. Every secret is generated by `up.sh` and written to
  `local/idp/env`, as today.
- **The browser** is `kcLogin` (`test/idp/people_test.go:63-98`), which already plays a person at Keycloak's
  login form and returns the redirect. **The provider's administration** is `keycloakAdmin`
  (`people_test.go:405-470`): ending a person's sessions is how a consent is revoked at the provider.
- **A real HTTP service that enforces its credential**: a TLS server of the test that answers `401` unless the
  credential is where its scheme puts it. For the static schemes it compares the header with the value it was
  given; for the OAuth schemes it asks Keycloak's introspection endpoint whether the bearer token is active and
  whose it is. Its certificate is made by `test/testcert`; `upstream.tls.ca_file` is a file with both
  authorities.
- **Reaching them.** Keycloak listens on loopback, and an application's addresses are of the public class. The
  tests use what the second half of 15.3 uses: `testutil.ConnectProxy` as `upstream.proxy.url`, under the name
  `localhost` (§7 of 15.3). No switch is added for tests.
- **Time** is moved by rewriting timestamps as the owner (§7 of 15.3); a token that Keycloak still accepts is
  thereby renewed early, which is what must be shown. Nothing waits for a real expiry longer than a few seconds.
- **Where each proof runs.** `test/idp` (tag `idp`, job `idp`): the two grants, the replaced refresh token, the
  revoked consent, the revocation. `test/instance` (the suite): the static schemes, the levels that may not
  call, the canaries. `test/e2e` (the suite): the deletion. `test/cells` (the suite): the move, with the fake
  provider of 15.3. `test/upgrade` (tag `upgrade`): schema 35 from v0.5.0, rolling.
- **If an image were ever proposed** (it is not): its digest is the one `docker buildx imagetools inspect
  <image>:<tag>` prints for the multi-architecture index, compared with the registry's page, and written into the
  compose file by the person who ran the command. A digest is never written from memory or from a document.

## 8. Decisions

| # | Decision | § |
|---|---|---|
| D-1 | Two plain list kinds, `connection` (170) and `connection_call` (180); the grant's metadata is the view's; the format version stays 1 | 5.1 |
| D-2 | The export cannot hold a ciphertext because the administration role cannot select one; the test also searches for the stored bytes | 5.1 |
| D-3 | `listConnectionCalls` is the one read of the records, for a person and for the export: no largest window, newest first, five filters | 5.2 |
| D-4 | A permission of its own for the records, `connection_call:read`, held by `auditor` and `credential-manager` | 5.8, O-1 |
| D-5 | An index `(tenant_id, started_at, id)`; none per filter | 5.2 |
| D-6 | Retention by a job of the module in the worker, on the pattern of the kernel's janitor, with the grants of 15.2; one key, 90 days by default, no "keep for ever" | 5.3, O-2 |
| D-7 | `CheckSecrets` opens credentials (with the fingerprint) and both tokens of a grant; `Columns` names the two tables; what does not travel is a checklist of the guides (the kernel's `ExportWarnings` is called by nobody) | 5.4 |
| D-8 | Oversight on the model of ADR 0034, one implementation for both levels; the representation is the tenant's | 5.5 |
| D-9 | No instrument, no code of a call and no event is added in this sprint | 5.3, 5.5 |
| D-10 | A stop from outside is three columns of the connection, which the tenant reads; enabling clears them; a declarative plan never enables a stopped connection | 5.5, O-3 |
| D-11 | Revoke is disable plus destruction, in one transaction, on the statements of the tenant's own revocation, and never `409` for "nothing to revoke"; in a suspended tenant nothing is queued and the answer is `not_sent`; in a deleting tenant it is refused before any write; no consent starts on a stopped connection | 5.5, O-4 |
| D-12 | The connections that use an application are read across tenants by one definer function bound to the session's organization | 5.6, O-5 |
| D-13 | An organization's document holds its applications without the secret; a missing application and a change that ends consents are conflicts | 5.7, O-6 |
| D-14 | Five permissions, ranks 1190 to 1230; none gives `connection:use` | 5.8 |
| D-15 | The real authorization server is the Keycloak already in CI, in a second realm; the API of the tests enforces its credential; no image, job or dependency | 7, O-7 |
| D-16 | One module migration, 0035, `compatible-from 27`; the probe is 0036; no kernel migration | 2 |
| D-17 | The evidence of KRN-06 is a section of ADR 0088; the table of R6 is §9 | 5.10 |
| D-18 | The records of calls are read by the tenant only | 2, O-8 |

## 9. Tests

IDs continue after T-1834 and T-R169, to T-1864 and T-R172. Kinds as in 15.3: "unit", "db", "api", "inst" (a whole instance), and
"kc" = the build tag `idp` with Keycloak, "cells" = two cells and the move commands, "up" = the tag `upgrade`.

### New tests

| ID | Kind | What it proves |
|---|---|---|
| T-1835 | db | Migration 0035: the index; the three columns and each case of `connection_stopped` (a stop on an enabled connection, one column without the others, a value of `stopped_by` outside the two, an empty or too long reason are refused); the grant of the administration role and of no other; the function in the list of definer functions; the lint of rolling migrations is clean |
| T-1836 | api | `listConnectionCalls`: newest first; pages of 1, 2 and 200 give every record once; each filter alone and all together; a record of a deleted connection is listed by its name; `from` not before `to`, a filter that does not parse and a cursor of other filters are `400`; `additionalProperties` of the answer |
| T-1837 | api | Who reads the records: the role matrix (`auditor`, `credential-manager`, `owner`, `tenant-admin`, `read-only` yes; `developer`, `connection-user`, `usage-viewer` no); another tenant's records are never in a page; a platform and an organization principal are refused; a suspended tenant is `403` |
| T-1838 | db | Retention: records older than the time are removed, younger ones stay, for an active and a suspended tenant; batches (more than one batch in a pass); a tenant whose session fails does not stop the next; two passes at once remove each record once and neither fails; the cut-off is the database's clock; the worker role only |
| T-1839 | unit | The key: default, bounds, whole hours, the variable; `serve` reads it and no other command |
| T-1840 | unit | The two kinds: names, files, orders unique in the binary; the generated schema has both definitions; no member of either, at any depth, is named like a secret, a sealed value or a token but the documented metadata (`access_token_expires_at`) |
| T-1841 | api | The export of a populated tenant: `connections.ndjson` has every connection with `credential` or `grant` as its type has; `connection_calls.ndjson` has every record; the manifest counts them; **no file holds a canary of any credential of any type, nor the hexadecimal or base64 form of any stored sealed column**; a caller without `connection_call:read` is refused and no directory is left |
| T-1842 | unit | `checkSecrets` on a written bundle: counts credentials and tokens; a changed byte of each of the three sealed columns, a fingerprint that does not match, a key version the bundle lacks, a row with too few fields are refused, each with a message that quotes nothing of the row; a grant without tokens is skipped; plaintexts are cleared |
| T-1843 | db | The move with the module: `rewrap` counts the module's values among those it opened and refuses a bundle with a tampered grant; `Columns` refuses an export and an import when a column list differs from the catalogue |
| T-1844 | api | Platform oversight, read and disable: the list and the read equal what the tenant reads; disable needs a reason (`400` without), writes the stop and the audit row with the reason and the platform actor, and is repeated without a second row; the tenant enables again, the stop is cleared and its row says `stop_cleared`; an unknown tenant is `404`; a disable keeps the stored grant (`settings_version` unchanged) |
| T-1845 | api | Revoke, by type: a static and a client-credentials connection lose the credential and the grant; a connection of an application loses the grant and the started consent and has a queued revocation (`service_revocation` in the answer and the row); with nothing stored the connection is still stopped; a second revoke writes nothing. **A return in flight**: a consent whose row was taken by the return before the revoke stores nothing when its exchange completes after it (the fence of 15.3), for the tenant's own revoke and for the oversight's, and the connection has no grant afterwards. `startConnectionConsent` on a connection stopped from outside is `409 invalid_state` and writes nothing |
| T-1846 | api | Organization oversight: the four operations in a tenant of the organization; a tenant of another organization, an unknown tenant and a text that is no ID answer the same `404`; a platform principal on the organization's routes and an organization principal on the platform's are refused; the tenant's audit row names the organization |
| T-1847 | api | What the oversight is not: the role matrix of the four permissions; none of the eight operations has a body member but `reason`; with only oversight permissions every operation of `connections` that writes is `403`; `connection:use` is in no platform or organization role |
| T-1848 | api, db | `listOrganizationOAuthApplicationConnections`: the connections of every tenant of the organization that name the application, in order, paged across tenants with `limit` 1; `consented` true only with a token at the current versions; none of another organization; an application of another organization is `404`. The function: no row without an organization session, in a tenant's session, or for a foreign application; its settings are restored |
| T-1849 | api | The organization's document: validation of an entry; the export has every application, no secret, and the left-out line; each line of the table of §5.7; an update keeps `secret_set_at` and the tenants' consents; export then apply changes nothing; a caller without the read permission is refused |
| T-1850 | api | The tenant's document: a connection stopped from outside with `enabled: true`, or with no `enabled`, is a conflict line that says who stopped it, and the apply makes no call for it |
| T-1851 | unit | The CLI: a command for each of the ten operations (T-219 holds); the flags map to the parameters; `--reason` is required where the operation requires it |
| T-1852 | inst | **Every static scheme against a service that enforces it**: for `api_key_header`, `bearer` and `basic`, the service answers `200` through the connection and `401` to the same request sent with the caller's Pandokos key in place of the credential; the Pandokos key never reaches the service; the answer and its headers come back unchanged |
| T-1853 | inst | **The levels that may not call**: a key and a token of a service account of the platform and of an organization, on `/-/connections/<name>/` of an existing connection, are refused; no record of a call is written; nothing reaches the service |
| T-1854 | kc | **Client credentials at Keycloak**: the first call obtains a token that the service finds active and issued to the connection's client; with the stored expiry moved back the next call arrives with another token, and the program saw nothing but `200`; a wrong client secret is `502 renewal_failed`, `status` `renewal_failing` with `invalid_client`, and the event; the right secret written again repairs it without any other step |
| T-1855 | kc | **Authorization code at Keycloak**: an application with Keycloak's addresses; a consent started through the API; the person signs in (`kcLogin`); the return at `/-/oauth/callback` answers `connected`; a call arrives with a token that the service finds active and the person's; Keycloak requires PKCE of this client, so the exchange proves the verifier |
| T-1856 | kc | **A replaced refresh token**: the realm replaces a refresh token on use; three forced renewals in a row and eight calls at once all answer `200`; the refresh token of the first consent, replayed by the test at Keycloak, is refused, so what Pandokos holds is the new one |
| T-1857 | kc | **A revoked consent**: the person's sessions are ended through Keycloak's administration; the next renewal is refused; calls answer `409 consent_required`; `status` is `consent_required`; the event `renewal_failed` with `consent_required` true is in the tenant's export of events; a new consent restores the calls |
| T-1858 | kc | **The revocation told to the provider**: `revokeConnectionConsent` answers `queued`; the audit log gains `connection_consent.revoke_service` with `revoked`; Keycloak's introspection then says the token is not active. The same for the deletion of a connection and for `revokeOrganizationTenantConnection` |
| T-1859 | e2e | **Deletion**: a tenant with a connection of every type, a grant, a started consent, a queued revocation and more records of calls than one batch is deleted through its stages by the binary; no table of the module holds a row of it; a sealed value copied before the deletion does not open afterwards, the data key being gone; the completion record exists; another tenant of the same organization still calls through its connections, and the application is unchanged |
| T-1860 | cells | **The move**: an organization with two tenants, a static connection, a client-credentials one and one of an application with a consent, moved between two cells with `organization-move`; **before the export the stored expiry of both OAuth connections is moved back at the source, so that the first call at the destination must renew**; `rewrap` reports the module's values among those opened; at the destination, **with no write to any connection**, a call through each answers `200`, and the fake provider received, from the destination, exactly one client-credentials request carrying the connection's client secret and exactly one refresh request carrying the refresh token it had issued at the source and the application's client secret (it compares the values it issued; none is in the test's output); the records of calls are there, equal in number; the started consent and the queued revocation are not; the source holds nothing and refuses the calls; the bundle as text holds no canary |
| T-1861 | inst | The canaries of §6 in every output this sprint adds |
| T-1862 | up | The upgrade from v0.5.0 to schema 35 rolls: the previous release serves on the new schema while the new one serves beside it; the probe is 0036 |
| T-1863 | inst | **A stop and a revoke reach the other instance**: two instances; through the first, the platform disables a connection, and a call at the second answers `409 connection_disabled` within the notification, not the cache's time; the tenant enables it and the call answers `200`; the platform revokes, and at the second instance the call is `409 connection_disabled`, then, enabled again by the tenant, `409 no_credential` (static) or `409 consent_required` (application), never `200` with a cached credential |
| T-1864 | api | **Oversight in a tenant that is not active**: suspended, both levels: read, disable and revoke work; revoking a connection of an application with a token destroys the grant and the started consent, leaves **no row** in `connection_revocation`, and answers and audits `service_revocation: not_sent`; with no token `nothing_to_revoke`. Deleting and every later state: disable and revoke answer what the oversight of provider credentials answers there (`404` or `409`, pinned from the code), before any write, never `500`; no audit row, no change |

| ID | Kind | What it proves |
|---|---|---|
| T-R170 | repo | For every module of the binary: a `bytea` column of one of its tables is named in `Columns` of its move part, or its table is excluded from the bundle; a part with a sealed column has `CheckSecrets` |
| T-R171 | repo | The documents: the guide has the sections of §5.9; the guide for integrators exists, is linked from the guide and from the list of documents of the README, and its table of codes is the code's list, name for name; ADR 0101 exists, is in the index and names BRK-09; ADR 0088 has the section of KRN-06 with the eight changes; the amended ADRs name 0101; the references have the key, the two log lines, the two audit actions, the member, the two files and the permissions; the epic file has the corrections of §12 |
| T-R172 | repo | The module's jobs of the worker are named in the two tables of jobs of the reference of behaviour on failure and in the log reference; the module's export kinds, sections and operations are those its documents name |

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| `TestTenantExportOfV04` (T-1392) | Compares the kinds of v0.4 (the kernel's and the gateway's), not every kind of the binary; the fixtures are not touched |
| The fake of the writer's tests, `internal/cli/cli_test.go`, `test/sdk/tenant_export_test.go` | Answer and expect the two new kinds; the populated tenant of the SDK test has a connection and a record, validated against the schema |
| T-1653, the role golden, the permission reference | Twelve permissions of the module; the roles that gain them |
| T-1654, T-R152, T-R153 | The query file `lifecycle.sql`; the count of operations and tags of the module |
| T-1655, T-R154, the tests of merged migrations | The list ends at 35; the probe is 36 |
| T-1656, T-1657 | The spec has the columns, the index, the function |
| T-1664 to T-1668, T-1682, T-1683 | The representation has `stopped`; enabling clears it; the plan's conflict |
| T-1684, T-1685, T-1593 and T-1610's like for the broker | Hold with the part's new members; the populated tenant of `test/dbtest` has a stopped connection |
| T-1677, the lists of audit actions | Two actions, one detail member |
| `test/topology/jobs_run_in_their_process_test.go`, the tests that list jobs, log lines, configuration keys, operations, export kinds and sections | Extended by the new entries, never loosened |

### Requirement coverage

| Requirement | Tests |
|---|---|
| BRK-09: the export | T-1840, T-1841 |
| BRK-09: the deletion | T-1684 (15.1), T-1859 |
| BRK-09: the move | T-1685 (15.1), T-1842, T-1843, T-1860, T-R170 |
| BRK-07: attribution can be read | T-1836, T-1837, T-1838 |
| BRK-03 last sentence, ORG-10 | T-1853, T-1847 |
| BRK-08: the organization's declarative member | T-1849, T-1850 |
| AZ-08 as ADR 0034 reads it; TEN-08; ORG-06 | T-1844 to T-1848, T-1863, T-1864 |
| VLT-14 | T-1841, T-1861 |
| KRN-06 | T-R167 (15.3), T-R170, T-R171, T-1392 |
| Rolling upgrade | T-1835, T-1862 |

### The acceptance criteria of R6

The criteria are the sentences of section 7 of the requirements. "Earlier" tests are cited from the coverage
tables of their sprints.

| # | Criterion | Proof | Gap, said plainly |
|---|---|---|---|
| 1 | "A tenant admin defines a connection and stores its credential, which no API returns" | 15.1: T-1664 to T-1668 (the API and the document), T-1658, T-1662, T-1679, T-1681 (never read back); T-1738 (the binary). Here: T-1841, T-1844 (the new reads return none) | None |
| 2 | "A program of the tenant calls the external API through the connection with its own key or token, and the call reaches the API with the credential injected; the program never sees it, including in errors" | 15.2: T-1705 to T-1708, T-1716, T-1730 to T-1732, T-1738, T-1743. Here: T-1852, per scheme against a service that enforces it | The body of an answer is not searched for the credential (decision O-7 of 15.2): an API that echoes it in a body gives it to the caller. Stated in the guide |
| 3 | "A program without the permission, a connection of another tenant and an address other than the connection's are refused" | 15.2: T-1711 to T-1714, T-1730, T-1741 (who); T-1701 to T-1704, T-1717, T-1718, T-1725, T-1726, T-1729 (where). 15.1: T-1674. Here: T-1853 | Behind the operator's proxy the address dialled is the proxy's to refuse (D-16 of 15.2) |
| 4 | "The credential is in no log, metric, trace or audit record" | 15.1: T-1649, T-1680. 15.2: T-1727, T-1734, T-1735, T-1743 to T-1746. 15.3: T-1765, T-1774, T-1804, T-1805. Here: T-1861 | None known |
| 5 | "A tenant's connections are exported without secrets, erased with the tenant and moved with its organization" | Here: T-1840, T-1841 (export); T-1859 with T-1684 (deletion); T-1860 with T-1685, T-1842, T-1843 (move) | A private connection works at the destination only if that cell lists its network; a started consent and a queued revocation do not travel. The command says none of this: the move guide lists it as a checklist (§5.4) |
| 6 | "A connection to an API that issues expiring tokens keeps working across the expiry of its token without the program or an admin doing anything" | 15.3: T-1777, T-1779 to T-1782, T-1784, T-1801, T-1802. Here: T-1854, T-1855, T-1856 at a real server | A call the API answers `401` with a token it stopped accepting early is returned as it is and the token is renewed for the calls that follow (D-24 of 15.3); a process that stops between the provider's answer and the commit can lose a replaced refresh token (§5.7 of 15.3). One real server is proved; the ways of other providers are proved on the fake |
| 7 | "when the consent is revoked, its calls are refused with the documented code and the tenant is told" | 15.3: T-1783, T-1787, T-1789, T-1826, T-1801. Here: T-1857, T-1858 | The tenant is told by an event of its own log; an organization is told only by the mark on its application (decision 14 of 15.3) |

Two things stand beside the table. The tests of the second half of 15.3 cited above were being built when this
was written: the table is confirmed, test by test, by the closing run (plan part F). And BRK-10 still says the
authorization address is "reached through the egress guard": Pandokos never dials it (§12 of 15.3); the wording
is the maintainer's to change.

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check generate-check secrets` pass; `make test-upgrade` passes from v0.5.0; the
  `idp` job is green with the second realm; the other CI-only suites are green.
- The ten operations are in the cross-tenant or cross-organization test and in the role matrix; the canary
  T-1861 passes.
- **No non-test file under `internal/kernel` and none under `internal/modules/llmgateway` changed**; no released
  migration changed; the only new migration is 0035.
- ADR 0101 and the amendments are merged with status `proposed`; the two guides, the references, the release
  notes and the ownership map are current; the OpenAPI document and the generated code agree.
- The table of R6 was walked by the closing run: every cited test exists under its ID and passes, or the gap is
  written in §13.
- §13 "As built" is written. The epic file has `status` unchanged: closing it waits for the maintainer.

## 11. Consequences for later sprints

- **The closing of epic 15**, after the maintainer's review of the decisions: the record under
  `docs/history/epic-15-credential-broker` with the four designs as they stand, the table of R6 from §9, the
  evidence of KRN-06, "Carried forward" (below) and the maintainer's actions; the roadmap, the README and the
  release page; ADR 0098 to 0101 from `proposed` to the maintainer's decision; the wording of BRK-03, BRK-09 and
  BRK-10 he accepts (§12).
- **Epic 16.** Its export kinds, its part of the move with `CheckSecrets` and `Columns` from the first sprint
  that seals a value (T-R170 fails otherwise), its jobs through `Registrar.Job`, its role of use: nothing of the
  kernel changes. A read across the tenants of an organization is a definer function of the module, as §5.6.
- **Epic 10.** The threat model of the broker gains the oversight (who may stop and destroy, and that it is not
  a lock), the function of §5.6, the check of a bundle, the export. Issue 189 gains one item, found here: `move.Part.ExportWarnings` is declared and called by nobody; it is either
  called by the export or removed, a decision of the kernel's, not of a module.
- **After 1.0, only on a need:** the outcome of a call in its record; a read of the records by an organization;
  a lock on a stopped connection; a stream of the records for large exports; an instrument for the retention.

## 12. Risks and open points

### What was verified in the code

- The writer and the generator take a list kind with nothing else (`writer.go:167-196`, `exportschema.go:28-33`);
  `Connection` already carries `credential` and `grant` (`admin.v1.yaml:7871-7888`).
- The administration role cannot select any sealed column of the module (the grants cited in §5.1).
- The worker holds `SELECT` and `DELETE` on `connection_call` (`0030…sql:36-37`); a module's job reads the
  kernel's list of tenants (`reports/retention.go:111`); `Registrar.Job` takes a role, a name and a function
  (`cmd/pandokos/registrar.go:33`).
- The kernel's callback of `CheckSecrets` gives keys of the owner's domains only (`rewrap.go:333-338`); the
  broker seals credentials and tokens in one domain, each under its own record
  (`cbadmin/credential.go:30-33`, `call/renew.go:435`); `DataKey.Open` and `Fingerprint` are what the gateway's
  check uses.
- Migration 0035 rolls: every object it changes was created above `compatible-from` 27, which the lint treats as
  created here (`test/isolation/lint.go:1035-1037`).
- `InOrganizationTenantPath` is on the kit (`kit.go:112`); a row an organization writes in a tenant names it
  (`audit.go:126-133`); the roles that hold every permission or every read of a scope are derived
  (`authz.go:241`); a module already declares platform permissions with `InTenant` and permissions of the
  organization scope (the gateway's `perm`, ranks 200, 210, 990, 1000; the broker's 1170, 1180).
- A module already owns sections of the kind `organization` (the gateway's, orders 50 and 60); the next free
  order and step of that kind are 90.
- The `idp` job runs Keycloak with a realm rendered by `up.sh`, a played login form and an administration client
  (`test/idp/compose.yaml`, `people_test.go:63-98,405-470`).
- Read again on the branch of 15.3's second half when it was almost complete: the hygiene job is registered
  before the check of the administration role (`module.go:55-58`); the API document has 283 operations, the
  fourteen of the broker among them; the statements and the function this design names exist under these names
  (`RevokeConnectionGrant`, `DeleteConnectionGrant`, `DeleteConnectionConsent`, `DeleteConnectionCredential`,
  `GetConnectionGrantView`, `StoreConsentGrant`, `connection_grant_revoke` with its three answers); the
  administration role holds `DELETE` on `connection_grant`, `connection_consent` and `connection_revocation`.
- The last test IDs in use are T-1834 and T-R169; the last rank is 1180; the last migration is 0034 and the probe
  0035.

### What could not be verified, and must be before part B freezes its tests

- **Keycloak's own contract**, read from memory and not from the running server: the names of the realm
  settings that replace a refresh token on use, the paths of its introspection and revocation endpoints, the
  administration call that ends a person's sessions, and whether a client-credentials token is introspected as
  active for another client. Part B reads each on the Keycloak of `make idp-up` and writes what it found; if one
  of the five proofs cannot be made on it, the proof stays on the fake provider and §13 says so. No assertion is
  written from memory.
- Whether `upstream.tls.ca_file` accepts a file with two authorities.
- What the oversight of provider credentials answers in a tenant that is being deleted (`404` or `409`): T-1864
  pins what part A reads.
- The exact status of a platform or organization credential on the inference listener (T-1853 asserts the
  refusal and that nothing was recorded or sent, and takes the status from the code).
- The code of the second half of 15.3 after its review, where it differs from the branch read here.

### In the epic file and in earlier sprints

- The epic says, for 15.4, "service accounts of the organization or of the platform administer and make no
  brokered call" under "Organization and cell behaviour": the oversight is what "administer" means; part E adds
  the operations to that line.
- 15.2 (§11) planned the permission of the records "from rank 1170" and 15.1 the oversight "from 1170": 15.3
  took 1170 and 1180, so the five are 1190 to 1230.
- No test of 15.2 named the platform's and an organization's accounts on the brokered path, though its coverage
  table cites ORG-10. T-1853 closes it.
- 15.3 (§5.11) says an organization's document has no member for applications "yet": part E corrects the guide.
- Proposed to the maintainer, not edited by the implementer (accepted on 2026-12-23): BRK-09, add "the records of its calls are in the
  export and are removed after a configured time"; BRK-03, add "they oversee the connections of the tenants below
  them: metadata, disabling and revoking, with a reason".

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The check of a bundle refuses a bundle that would have worked, and a move stops at `rewrap` | The source is untouched until the release; the message says which kind of value; T-1842 and T-1843 cover each refusal |
| R-9 | A revocation is reported as told to the service when it is not (a tenant that is not active; a consent started again at once) | `not_sent` for a tenant that is not active, T-1864; the residual of the restarted consent is documented |
| R-2 | An oversight operation destroys a credential the tenant cannot rebuild at once (a consent needs a person) | A reason is required and audited in the tenant's log; disable exists for the case where stopping is enough; the guide says which to use |
| R-3 | The function that reads across tenants returns a row of another organization | It is bound to the session's organization and to an application of it; T-1848 tries a tenant's session, no session and a foreign application; it is in the definer lint |
| R-4 | The records grow faster than they are read or removed: slow exports, a filter that walks many rows | The retention of 90 days; the index; pages of 200 for a person; stated in the guide. A stream is left for a need |
| R-5 | The proofs at Keycloak are flaky or bind the suite to one provider's ways | They run in the job that already depends on it; time is moved in the database, never waited for; each also exists on the fake provider in the suite |
| R-6 | The retention removes records an operator wanted to keep | The key and its default are in the release notes and the guide before the first release that writes the table; ten years is the upper bound |
| R-7 | A declarative apply undoes a stop, or ends consents | Both are conflicts (§5.5, §5.7); T-1849, T-1850 |
| R-8 | 15.3's second half changes after this design | Part A reads the merged code first and lists the differences before any test is written |

### Open points

Each is a choice the design took so that the work can proceed, with what else could be chosen. They are for the
maintainer's review.

**O-1. Who may read the records of calls: a permission of its own, or `connection:read`?**
A record says which account called through which connection, when, with which key.
- *A (recommended): `connection_call:read`, held by `auditor` and `credential-manager`.* It is how usage and the
  audit log are separate from the definitions they describe (`usage:read`, `audit:read`).
- *B: reuse `connection:read`.* One permission less; but `developer` holds `connection:read`, so every developer
  of a tenant would read the traffic of every program of it.
- Example: a tenant gives a contractor the role `developer` so that it can see which connections exist and write
  its integration. With B the contractor also sees that the billing program called the bank's API 400 times last
  night, with which key. With A it does not, unless the tenant says so.

**O-2. How long are the records kept, and which key says it?**
- *A (recommended): a key of the module, `credential-broker.call.record_retention`, 90 days by default.* The
  table gains a row per call and has no other bound; the events log, the other record that grows with traffic,
  also has a finite default (7 days).
- *B: the same key with a default that keeps everything*, as `retention.usage_months` and
  `retention.audit_months` do. Nothing is ever removed unless the operator decides; an installation that never
  sets it grows without limit.
- *C: no key: reuse `retention.usage_months`.* Nothing new to configure; but an operator who keeps the ledger
  for years because it is the accounting would keep every record of every call as long, and the kernel's key
  would decide for a module's table.
- Example: a program polls an API every ten seconds through a connection. That is 8640 records a day, three
  million a year, for one program of one tenant. With A the table holds 780 thousand of them at most.

**O-3. Where does a tenant read that its connection was stopped from outside, and why?**
- *A (recommended): on the connection* (`stopped: {by, reason, at}`), three columns. It is what provider
  credentials do ("recorded … on the credential, where the tenant reads it").
- *B: in the audit log only.* No column; but `credential-manager`, the role that manages connections, does not
  hold `audit:read`.
- Example: the operator receives a complaint that a tenant's connection floods an external API and disables it
  with the reason "abuse report 4711, contact support". With B the tenant's credential manager sees `enabled:
  false`, assumes a colleague's mistake, and sets it back to true within the minute. With A the reason is in
  front of it.

**O-4. Can a tenant enable again a connection that the platform or its organization stopped?**
- *A (recommended): yes*, as for provider credentials; the audit log records it, and what the tenant cannot
  undo is its own suspension. A revoke also destroys the credential, so enabling alone does not restore the
  calls.
- *B: no: a lock that only the level that stopped it lifts.* A real stop for one connection; but a new state,
  two more operations per level (`enable`), a new answer for the tenant's update, and a difference from the
  model in use that would then be asked of provider credentials too.
- Example: the organization stops a tenant's connection during an incident. With A a tenant administrator who
  disagrees can start it again, and the organization, seeing the audit row, suspends the tenant if it must. With
  B the tenant waits for the organization.

**O-5. How does an organization learn which connections use one of its applications?**
- *A (recommended): one operation that lists them across its tenants*, read by a definer function bound to the
  organization.
- *B: a count on the application* (`connections: 12, tenants: 5`). The organization knows that somebody is
  affected, not who.
- *C: nothing new*: it lists the connections of each tenant with the oversight and filters.
- Example: an organization with 300 tenants wants to change the scopes of its application "crm", which ends every
  consent. With A one call says that 14 connections of 9 tenants use it and which have a consent, and it warns
  those nine. With C it makes 300 calls to find them.

**O-6. May an apply change an application in a way that ends every consent?**
- *A (recommended): no: a conflict line*, and the person makes the change with the command, reading
  `consents_voided`.
- *B: yes, as an update line that says "ends every consent".* The document is then the whole truth of an
  application; but a pipeline that applies a merged change ends every tenant's consent with nobody reading the
  plan.
- Example: somebody tidies the organization's file and reorders nothing but replaces `contacts.read` by
  `contacts.readonly`. With B the nightly apply voids the consents of all tenants, and their calls answer `409`
  in the morning until a person of each consents again.

**O-7. Which authorization server proves the grants end to end?**
- *A (recommended): the Keycloak the `idp` job already runs, in a second realm.* No image, job or dependency.
- *B: a small OAuth server image added to the suite.* Faster and in every run; but one more image to pin, watch
  and trust, for what the fake provider of 15.3 already does in process.
- *C: the fake provider only.* Nothing new; but it was written by the same hands as the client, so it proves
  that the two agree, not that either follows the protocol.
- Example: the fake accepts a token request whose client identifier is not form-encoded before the `Basic`
  header because nobody thought of it; a real server refuses it. Only A or B would show it.

**O-8. Planned items that this design proposes not to build.**
- *A read of the records by the platform or an organization.* The epic lists the oversight of connections, not of
  their traffic; the records are the tenant's, as usage records are. Example: an operator who must know whether a
  request left through a connection has the line `brokered call` by its request ID; who called is the tenant's
  to say. **Recommendation: drop.**
- *An instrument for the retention job.* Two log lines tell an operator that it runs and when it fails; a metric
  would be a catalogue entry for a job that removes rows once an hour. **Recommendation: drop.**
- *A stream of the records for the export.* The list operation serves the export as it serves limit events.
  **Recommendation: drop, until a tenant's export is measured to be too slow.**
- *The declarative member of an organization for applications* is kept, though three of its four cases are
  conflicts: without it an organization's export would silently omit a resource it owns. Said here because it is
  the item with the least use for its cost.

### Decisions on the open points (2026-12-23)

Taken so that the work could proceed; the maintainer reviewed and confirmed all of them on 2026-12-23.

| # | Decision |
|---|---|
| O-1 | `connection_call:read`, a permission of its own |
| O-2 | A key of the module, 90 days by default |
| O-3 | On the connection: who, why, when |
| O-4 | The tenant can enable again |
| O-5 | One operation lists the connections that use an application |
| O-6 | A conflict line; the API still ends the consents at once (decision 16 of 15.3) |
| O-7 | The Keycloak the `idp` job already runs |
| O-8 | The three drops as proposed; the declarative member is kept |

## 13. As built

Parts A to E, the fixes of the review and the closing run (part F, at the end of this section).

**The kernel is unchanged** since the base (`main` after 15.3): no non-test file under `internal/kernel` but the two
generated from the API document (`adminapi.gen.go`, `tenant-export.v1.schema.json`), and none under
`internal/modules/llmgateway`.

**At Keycloak** (26.8.3 of `make idp-up`, everything read on the running server). Refresh tokens replaced on use are
`revokeRefreshToken: true` with `refreshTokenMaxReuse: 0`; a replayed token is refused and Keycloak then drops the
whole session, so the replay is the last step of T-1856. Introspection answers `active: false` unless the
introspecting client is in the token's audience, so the two clients have an audience mapper. Ending a person's
sessions and revoking a refresh token both end the session. All five proofs (T-1854 to T-1858) are made at Keycloak;
none fell back to the fake provider. T-1856 keeps the refresh tokens through a recorder that forwards to the token
endpoint. The tests are named `TestKeycloak*`: `-run Broker` of the plan matches nothing, `make test-idp` runs them.

**Deviations, and why.**

| Where | Deviation |
|---|---|
| §5.6, plan | There is no tag `oauth-applications`: the module's operations on applications are tagged `connections`, the list of the connections of an application too. The module gains two tags only |
| §5.5, plan C4 | The answer of a revocation has the optional member `service_revocation` (the plan said the body gains nothing else; §5.5 says it answers it) |
| §5.5 | The audit detail `stop_cleared` holds who had stopped the connection, not a boolean |
| §5.5 | The return of a consent reads the stop again after it stored the tokens and fails if one committed meanwhile (`IsConnectionStopped`): `StoreConsentGrant`'s `stopped_by IS NULL` alone does not see a stop that committed while the statement waited for the connection's row |
| §5.5 | No statement `ClearConnectionStop`: the update of a connection clears the three columns when it enables it |
| §5.6, plan | The CLI is `organization oauth-application connections ORG NAME`, the organization positional as in its sibling commands (the plan had `--organization`) |
| §5.4 | The check is in `movecheck.go`, which the repository rule about data keys now names beside the gateway's. The move accepts a column appended after the listed ones, so §5.4 overstates what `Columns` refuses: T-1843 renames a listed column |
| §5.3 | The job does nothing with a retention under an hour (the configuration refuses less than 24 h): a cut-off of "now" would remove every record |
| §5.9, §5.10 | The evidence of KRN-06 says one worker job for this sprint, not two: the hygiene job is 15.3's |
| §9 | Tests of part B that were too weak were strengthened by part C (stored sealed bytes in T-1861, a copied sealed value in T-1859, rows counted in T-1845, each ending looked for in its own audit row in T-1858); counts and lists that part B had missed were corrected in commits of their own; `TestConsentOvertakenWhileStoring` is new; the tests of the kernel's admin audit, the isolation API test and two repository tests also walk the broker's handlers |

**What a reader should know that the design does not say.**

- A consent whose return was already being exchanged when a revocation from outside committed stores nothing only
  while the stop stands: a tenant that enables the connection in those seconds lets it complete.
- A stop writes no event: the tenant learns of it from `stopped` on the connection and from its audit log.
- A second stop of an already stopped connection keeps the first author and reason; a revocation by the other level
  that destroys something writes its own audit row and leaves `stopped` as it was.

**Review, round 1** (no major finding, every deviation above accepted). Four tests were short of their criterion
and were completed: T-1841 exports a tenant of an organization that also holds a consented connection of an
application, a started consent and a queued revocation, searches a canary of every type of credential and the stored
bytes of the sealed columns of all four tables; T-1849 keeps the application's version and a tenant's consent through
an update that ends nothing; T-1838 has two passes at once over the same records with the log captured (neither fails,
each record is removed once); `TestJobsRunInTheirProcess` also observes the retention in the worker alone. Smaller:
the oversight of a tenant that is not active decides `not_sent` or `nothing_to_revoke` from the row its own deletion
returns (statement `DiscardConnectionGrant`), not from a view read before; the audit reference says that
`credential_discarded` is always there on `connection.revoke`; the guide states the residual of a consent in flight;
the function across tenants is also tried in a session with no organization.

**Inherited by the closing of the epic** (§11), besides: the guide for integrators was checked by running its `curl`
commands against a built instance (the addresses of the external API replaced by a local one).

### Closing run (part F), 2026-12-23

**Expected values** (plan), as built, all as the table says: schema 35 (`compatible-from 27`), probe `0036_probe.sql`,
no kernel migration, module migration 0035; 8 tables of the module; 12 permissions, ranks 1120 to 1230; 293
operations (24 of the broker), the two new tags; export kinds `connection` (170) and `connection_call` (180); the
organization section `oauth_applications`; the worker job `Connection call retention`; the key
`credential-broker.call.record_retention`; the definer function in the isolation spec; test IDs to T-1864 and T-R172.

**The guarantees.** Against the base (`main` after 15.3): under `internal/kernel` only the two generated files differ
besides tests, nothing under `internal/modules/llmgateway`, no released migration, no workflow; `test/idp/compose.yaml`
gains one volume (the second realm) and no image line changes; `sealed` appears in the API document and in the export
schema only in descriptions, never as a member.

**Found by the run and fixed.** Three tests of the generated handler and client (`internal/kernel/adminapi`) failed:
their tables of calls, of fake methods and of operations that require a reason did not have the ten new operations,
which no part had run. They were extended; no production code changed.

**Results**, on 4 cores: the whole suite with the race detector, `-count=1`, without `internal/modules/llmgateway/limits`
(not changed), green in 18 min; the six fuzz targets of the broker, 10 s each, no finding; `generate-check`,
`fmt-check`, `tidy`, `go vet` with every build tag, golangci-lint v2.5.0 (0 issues), `make vuln` (none), `make secrets`
and gitleaks with the rules of v0.5.0 (no leaks); `make test-sdk`; `make test-upgrade` from v0.5.0 (T-1862 ran, not
skipped); the chart tests with Helm 4 and Helm 3; the `idp` suite whole on Keycloak, Hydra and Authentik (T-1854 to
T-1858 passed).

**The table of R6** (§9), test by test: every ID it cites, of this sprint and of 15.1 to 15.3, is in the code under
that number, ran in the run above and passed; none is skipped or renumbered, and the second half of 15.3 is as cited.
One citation is imprecise: criterion 1 lists T-1681 among the tests of "never read back", but T-1681 proves that
writes of a credential racing a change of address leave it with the destination it was written for (and T-1662 the
separation of the sealing domains). That the credential is never returned is proved by T-1679, T-1680 (the canaries
on every answer), T-1738 and T-1841; the criterion holds with no gap beyond those the table states.

The containers, compose, kind, drill, transit, sentinel and browser suites were not part of this run: the sprint
changes none of what they prove, and CI runs them.
