# Tenant data export

A tenant can export its own data in a documented format: a directory of newline-delimited JSON files
with a manifest, described by a published JSON Schema (TEN-12). The export is the tenant's evidence and
its way out before a deletion ([deletion guide](tenant-deletion.md)). Decision:
[ADR 0069](../adr/0069-tenant-data-export.md).

**What it is not.** This is the tenant's own copy of what it may read: it holds no secret, no key's hash and no
password hash, and it cannot be imported into another installation. It is not the **move** of a tenant between cells,
which keeps the identifiers, the keys and the audit chain and is an operator's tool
([move guide](organization-move.md), [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md)).

## 1. Who runs it

The tenant runs it, with a key or a session that holds **every read permission** of the tenant (the
`owner` role does), `connection:read`, `connection_call:read` and `pseudonymization_policy:read` among them, even when
the tenant has no connection or no policy. Of the built-in roles, `owner` and `tenant-admin` hold every read of an
export. `auditor` holds the read of the two files of pseudonymization, but cannot make an export by itself: it holds
neither `usage:read` nor `price_list:read`. It reads the administration API only, so it holds what the tenant may read and nothing
else: no secret of a credential (VLT-04), no secret of a key, no password hash, no session token, nothing of
another tenant. The platform cannot make the export for a tenant, because the platform reads no usage
([ADR 0054](../adr/0054-usage-data-is-the-tenants.md)), and a suspended tenant reads nothing (TEN-10): **take
the export before a deletion is requested**. A tenant that was suspended for another reason is reactivated
for the export.

```
pandokos tenant-export --tenant 8a1f0c2e-… --out ./acme-export [--usage-from 2026-01-01T00:00:00Z]
```

The command is a client of the API like the others: `PANDOKOS_CLI_SERVER`, `PANDOKOS_CLI_KEY_FILE` and
`PANDOKOS_CLI_CA_FILE` ([configuration](configuration.md#variables-of-the-api-commands)); `--tenant` is the
tenant's ID. `--out` is a directory that **does not exist**: the files are written into `DIR.partial` and the
directory is renamed at the end, so `DIR` exists only when the export is complete. A `403` on any read stops
the export with the missing permission named and writes no manifest; an interrupted export leaves
`DIR.partial` without a manifest, which you remove before trying again. `--with vault` adds the values of
pseudonymization to the export ([below](#the-vault-on-request)). On success it prints
`export of ID written to DIR: N files, M records, audit head seq S` (or the manifest with `-o json`).

**Time.** The command has no total time. A file that the server streams (the audit log, the usage ledger, the values
of the vault) may take as long as the server sends it, up to the server's 15 minutes for one request; the command gives
up when it receives nothing for 90 seconds, two minutes for the values of the vault. A request that is not streamed has
70 seconds. Once a file holds something, a failure of any kind (a stream that stalls or is cut, a request refused or
not answered) ends the command with exit 1 and `error: the export is incomplete: CAUSE; DIR.partial holds a part of it
and has no manifest`. `CAUSE` is what failed: for a stream, `the server sent nothing for 1m30s`, `the server closed the
stream before its end`, or what the connection reported.

## 2. The files

Each line is the JSON object that the API returns, compacted, in the API's order. Files are created with
mode 0600.

| File | Content | Read with |
|---|---|---|
| `manifest.json` | one object: `format` (`pandokos-tenant-export`), `version` (`1`), `tenant_id`, `created_at`, `pandokos_version`, `files` (name, kind, `records`, `sha256`), `audit_head` (`seq`, `hash`, `anchor_seq`), `usage_from`, `usage_to`. Written last | none |
| `settings.json` | one object: time zone (in force and pending), active currency (in force and pending), metadata keys, model restriction | `getTenantTimeZone`, `getActiveCurrency`, `getMetadataKeys`, `getModelRestriction` |
| `service_accounts.ndjson` | service accounts with their roles | `listServiceAccounts` |
| `virtual_keys.ndjson` | keys, metadata only | `listVirtualKeys` |
| `credentials.ndjson` | provider credentials, metadata only (fingerprint, hint, the address the credential is for; never the secret) | `listCredentials` |
| `token_issuers.ndjson`, `subject_mappings.ndjson` | the registrations of the tenant's organization that the tenant maps identities of (with `require_certificate_binding` and the certificate authorities, which are public certificates) and the tenant's mappings | `listTokenIssuers`, `listSubjectMappings` |
| `limits.ndjson`, `platform_limits.ndjson`, `limit_events.ndjson` | rules, the ceilings of the organization that apply (the file keeps its name `platform_limits.ndjson`), limit events | `listLimits`, `listTenantOrganizationLimits`, `listLimitEvents` |
| `price_list_versions.ndjson` | every version of every price list with its rates | `listPriceListVersions` |
| `members.ndjson`, `roles.ndjson`, `support_actions.ndjson` | members with their roles, custom roles, support actions | `listMembers`, `listRoles`, `listSupportActions` |
| `connections.ndjson` | the connections of the credential broker with their access lists, and the metadata of the credential and of the grant: never a secret or a ciphertext | `listConnections` |
| `connection_calls.ndjson` | every record of a brokered call that the retention kept, newest first | `listConnectionCalls` |
| `pseudonymization_policies.ndjson` | the policies of pseudonymization without their content: name, kinds, settings, exempt models, the counts of patterns, terms and allowed values, version, the number of bound accounts | `listPolicies` |
| `pseudonymization_bindings.ndjson` | the service accounts that are bound to a policy or exempt | `listPolicyBindings` |
| `usage_records.ndjson` | the ledger, oldest first (`certificate_bound` is absent for a request that was not authenticated by a token) | `exportUsageRecords`, in windows of 31 days from `--usage-from` (default 60 months ago) to the time of the export |
| `audit_events.ndjson` | the audit log from its anchor to the head named in the manifest | `getAuditHead`, `exportAuditEvents` |

The manifest's `files[].sha256` is the SHA-256 of the file as written and `records` its number of lines,
so a copy can be checked with `sha256sum`. The usage file holds the caller metadata of the records and
their costs, and the audit file the actors and details of the log: **neither is protected once saved**.
Keep the export where you keep the tenant's other records. The head in the manifest lets you verify the
log later: `pandokos audit verify --file audit_events.ndjson --expect-head <hash>` ([audit guide](audit.md)).

**Pseudonymization.** Without `--with vault` the export holds no token and no value of the vault: texts that hold
tokens can then be read only while the tenant exists. The content of a policy (its patterns, terms and allow list) is
not in the export: it can hold personal data, and it leaves with the declarative export, `pandokos export`, run by a
caller that may write policies ([declarative guide](declarative.md)). Use the command of the server's version: the
command of v0.7 against a server of v0.6 fails, because `listPolicies` answers `404` and an export is whole or is not
made.

The audit log in `audit_events.ndjson` names tokens: the row of a declaration names the people declared by their tokens
(`PERSON_1`), the row of a restoration the tokens restored, and the row of an export of the vault the tokens exported.
It never holds a value. Without `--with vault` no other file of the export holds a token.

### The vault, on request

```
pandokos tenant-export --tenant 8a1f0c2e-… --out ./acme-export --with vault
```

The export then holds **the personal data of the vault in clear**. The command says so on the error output, with the
names of the files. Keep them as you keep a backup of the database, or better: nothing seals them. They are created
with mode 0600, in a directory of mode 0700.

| File | Content | Read with | Needs |
|---|---|---|---|
| `pseudonymization_settings.json` | the settings of pseudonymization, one object; of the export of the text its address and whether headers are stored, never the headers | `getPseudonymizationSettings` | `pseudonymization:manage` |
| `pseudonymization_scopes.ndjson` | every scope, retired and erased ones included | `listScopes` | `pseudonymization:manage` |
| `pseudonymization_values.ndjson` | one token of one scope with its value | `exportVaultValues` | `pseudonymization:export` |

`pseudonymization:export` is a permission of its own, which of the built-in roles only `owner` and `tenant-admin`
hold; a support action never gives it. The other permissions of §1 are needed as well. Without it the operation
answers `403` before the first byte of a value, and the command fails: it names the permission and leaves
`DIR.partial` without a manifest. An export without `--with vault` needs no permission that it did not need before.

A line of the values holds `scope_id`, `scope`, `token` (with its brackets, the label in English), `kind`, `value`,
`people` (the declared people that hold the value: `id`, `number`, `active`), `created_at` and `last_used_on`. The
token of a person is its words, a line each. A value is what `restoreTexts` gives for that token alone. Exporting is
not a use: it does not delay the removal of unused entries.

**Audit.** Before the values of a piece of at most 200 tokens of a scope leave the server, a row
`pseudonymization.export` with the tokens and their count, never a value, is committed in the tenant's log: no value
leaves that the log does not hold ([audit guide](audit.md)). The reverse can happen: when a transfer is cut, the log
may name tokens whose values did not arrive. The `audit_events.ndjson` of the same export does **not**
hold these rows: it is written before the values are read. They are in the tenant's log on the server, and in a later
export.

**A large vault.** The command reads the list of scopes and asks for the values of at most 100 of them with each
request. It cost about 8 ms for each scope on a test machine, mostly its row of audit: 100,000 scopes take about a quarter of
an hour, and the command itself has no limit of time. The two files of scopes and values are read one after the other: a scope made
while the command runs may be in one and not in the other, and a scope erased meanwhile has no lines. If a scope that never gave a token is erased whole just before its values
are asked for, the command fails with `not_found` and makes no export: run it again. The server ends
each request after 15 minutes: scopes of so many values that 100 of them take longer are exported by the API, with
`POST /v1/tenants/{tenant}/pseudonymization/values/export` and fewer names in `scopes`.

**A key that is revoked**, or a permission that is taken away, is refused at the next request: the request that is
running ends first, so what still leaves is at most the values of its 100 scopes.

**When it stops.** A request that fails is cut, the command fails and leaves `DIR.partial` without a manifest: that is
what says that the export is not complete. `DIR.partial` then holds values in clear: remove it. The command also gives
up when it receives nothing for two minutes. A tenant that is suspended or being deleted is refused, and one that stops
being active while a request runs ends it with an error. A busy audit log is tried again a few times before the export
is ended.

## 3. The schema

The format is described by `docs/reference/tenant-export.v1.schema.json`, a JSON Schema (draft 2020-12,
`$id` `urn:pandokos:schema:tenant-export:v1`). The manifest is the root of the schema, and there is one
entry of `$defs` per kind of file (`settings`, `service_account`, `virtual_key`, and so on), each the schema
of the corresponding API object. The binary embeds it:

```
pandokos tenant-export schema > tenant-export.v1.schema.json
```

(it needs no server and no key). A line of a file of kind `k` validates against `#/$defs/k`, and the
manifest's `files[].kind` names the kind. Any validator of JSON Schema 2020-12 can do it; the test suite
uses a third-party validator on a real export (`github.com/santhosh-tekuri/jsonschema/v6`, in the nested
test module of ADR 0023).

The schema is **generated** from `api/openapi/admin.v1.yaml` (OpenAPI 3.1 schemas are JSON Schema 2020-12)
by `internal/apigen -export-schema`, committed, and checked for drift by `make generate-check`. It
describes the shape, not every rule the API enforces; the format is versioned for that reason.

**The version rule.** `version` in the manifest changes when a member is removed from the format or changes
meaning; a member that is added does not change it. A reader of version 1 ignores members it does not know.

Since v1.0.0 an export holds no `platform_issuers.ndjson` and no records of the kind `platform_issuer`: a platform issuer
serves no tenant. This removes a file and keeps `version` `1`. An export made by v0.7 stays readable, because the
manifest names the files that it holds.

## 4. Limits

- The export is **made by the tenant**, through the API, and needs every read permission it contains. A key
  without one fails with the permission named, with no manifest.
- It does not cover what the platform keeps about the tenant in its own log, nor the credentials' secrets.
- It is not importable: `pandokos apply` covers configuration ([declarative guide](declarative.md)); there
  is no import of a tenant export into another installation.
- A tenant exports **before** the request of its deletion: after it the tenant is suspended and reads nothing,
  and after the deletion nobody can read its ledger.
