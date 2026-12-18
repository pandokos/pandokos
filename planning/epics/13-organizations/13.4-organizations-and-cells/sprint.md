---
id: SPRINT-13.4
title: Organizations and cells
epic: EPIC-13
release: v0.5
status: done
design: draft 2026-12-17
---

# Sprint 13.4 — Organizations and cells

- Epic: [13 — Organizations](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 13.4; the accepted
  [organizations design](../../../proposals/organizations-high-level-design.md) (decisions M-15 to M-17, O-1, O-3 and
  §6.1, §9, §10); the requirements ORG-17, ORG-25 (the transit clause), ORG-26, ORG-27, OPS-06, OPS-07, with ORG-28 and
  IAM-09 for what they touch; [sprint 13.1](../13.1-organization-model-and-isolation/sprint.md) §11 and §13,
  [sprint 13.2](../13.2-identity/sprint.md) §5.12 and §11, [sprint 13.3](../13.3-governance/sprint.md) §11. "§n of the
  proposal" refers to the proposal; "§n" alone refers to this document.
- Risk class: **high** (the pin decides which organization a cell serves; a tool that deletes an organization at the
  source; a browser sign-in through a provider a customer chose, with a sealed client secret; a token that creates
  and destroys keys in the key service)
- Decisions implemented: ADR 0016, 0058, 0060, 0068, 0073, 0075, 0082, 0083, 0084, 0085, 0088 to 0091, 0094
- Decision records changed: **new ADR 0095** (cells belong to organizations: the pin and the move of an
  organization; amends ADR 0016, 0067, 0084 and 0085), **new ADR 0096** (the sign-in provider of an organization;
  extends ADR 0058 and 0091), **new ADR 0097** (a transit key per organization; reverses decision 6 of ADR 0073 for
  those keys only, completes ADR 0090), **amendments** of ADR 0073 (decision 6), 0083 (the autoscaler), 0090 (the form
  `0x05`, the purpose `signin-provider`), 0091 (federated platform users), 0094 (point 7). Texts in plan.md, part E.

## 1. Outcome

After this sprint a cell belongs to whole organizations, and the epic is complete.

- **The pin.** `tenancy.pinned_organization` makes a cell a silo of one organization: it serves that organization and
  its tenants, and refuses any other. `tenancy.pinned_tenant` still starts, is read as "the organization of this
  tenant" and warns.
- **The move.** `pandokos organization-move` moves an organization with all its tenants, its people, programs,
  issuers, ceilings, logs and its key-encryption key between two cells, in one operation, with a suspended source,
  digests, audit chains carried verbatim and a release behind a receipt. `tenant-move` is gone.
- **The key in the key service.** With the transit provider, an installation can give each organization a key of its
  own in the service: no key of the service opens the keys of two organizations, and destroying it erases the
  organization in every backup at once.
- **People through the customer's provider.** An organization registers one OpenID Connect provider as data; its
  people sign in naming the organization, and group rules give them the organization's roles and roles in its
  tenants.
- **Operations.** The bridge guide speaks of organizations; a guide says how a cell scales; the chart can create a
  horizontal autoscaler for the gateway. The documentation lists what v0.5 deprecates and when it goes.

Exit for the epic: the acceptance criteria of R5 pass (§9, "Epic exit"), and an installation of v0.4.1 upgrades with
every tenant in an organization of its own and no change of behaviour, the upgrade test of the previous minor
included.

## 2. Scope

### In scope

1. The pin of a cell to an organization in configuration, store, authentication, administration, start and readiness
   (§5.1); the deprecation of `tenancy.pinned_tenant`.
2. `organization-move`: export, rewrap, import, verify, release (§5.2 to §5.4); the module contract of a move
   gains the organization's tables; the removal of `tenant-move` and of what 13.1 to 13.3 built to keep it working.
3. A transit key per organization, opt-in (§5.5).
4. The sign-in provider of an organization: registration, the sealed client secret, the flow, federated users of an
   organization, group rules, the conversion of federated platform users where it is exact (§5.6 to §5.8).
5. Chart: optional autoscaler values for the gateway; the bridge reference by organization (§5.9).
6. Documentation: cells, the move, scaling, sign-in, the external key, the list of deprecations (§5.10); ADR 0095 to
   0097 and the amendments.
7. The epic's exit: the R5 criteria as tests, the upgrade suite on the whole of v0.5.

### Not in scope

- **Moving a tenant between organizations.** [Sprint 13.3](../13.3-governance/sprint.md) §11 mentions it; ORG-04 and
  M-15 forbid it. Nothing is built, and the sentence is corrected in the history when the epic closes.
- An organization spread over cells, a control plane above cells, a silo of one tenant inside an organization,
  automatic provisioning of cells (after 1.0, §10 of the proposal).
- A key held by the customer in its own key service (after 1.0, ORG-25).
- More than one sign-in provider per organization; SAML; a provider per tenant; provisioning by SCIM; the
  administration host of a pinned cell implying the organization at sign-in (a silo also has platform administrators,
  who sign in without an organization).
- Dropping a table, a column or an operation of v0.4: the upgrade is rolling (ADR 0082) and a v0.4.1 instance runs
  until `pandokos upgrade complete`. §5.10 lists what goes in v1.0.0 and what the first migration that is not rolling
  may drop.
- An autoscaler for the administration or the worker; scaling on custom metrics; a metrics server.
- A retention setting of its own for the organization's event log (O-7).

## 3. Requirements claimed

The meaning is quoted from [the requirements](../../../../docs/requirements/README.md).

| ID | Meaning | Claimed here |
|---|---|---|
| ORG-17 | "An organization registers a sign-in identity provider of its own, as data, for its users, with group rules for the organization role and for roles in its tenants. A sign-in provider is a different object from a token issuer. Without one, organization users are local accounts only." | In full (§5.6 to §5.8) |
| ORG-25 | "… it is wrapped by the installation's key-encryption key or, with the transit provider, a key of its own in the transit service. No key opens the data keys of two organizations. Deleting an organization destroys its key." | The transit clause, opt-in (§5.5); with 13.1 the requirement is complete |
| ORG-26 | "An organization lives in exactly one cell and its tenants follow it. A silo cell is pinned to an organization and refuses any other; a pool cell holds many organizations. A cell belongs to whole organizations and a tenant never leaves its organization's cell: a tenant that needs a cell of its own is created in an organization of its own." | In full (§5.1) |
| ORG-27 | "The move between cells moves an organization with all its tenants and its key-encryption key, in one operation, with suspended source, digests, audit chains carried verbatim and release behind a receipt." | In full (§5.2 to §5.4) |
| OPS-06 | "Isolation tiers: *pool* (shared cell, the default), *silo* (a cell that serves exactly one tenant, from R5 exactly one organization, and refuses any other), *bridge* (a platform with both). The API contract is the same in every tier." | The R5 half (§5.1, §5.9) |
| OPS-07 | "Moving a tenant (from R5, an organization with all its tenants) between pool and silo is a documented operator procedure." | The R5 half (§5.4, §5.10) |
| ORG-28 | "What the model deprecates keeps working with a warning until v1.0.0 and is refused from v1.0.0: the pin of a cell to a tenant, read as the organization of that tenant; …" | The pin's half; the published list (§5.10) |
| IAM-09 | "People sign in … through an external OpenID Connect provider (from R5, the one registered by their organization, ORG-17), with the authorization code flow and PKCE, or with a local account." | The R5 half |

## 4. Repository layout

| Path | Change |
|---|---|
| `internal/kernel/store/migrations/sql/0026_organization_cells.sql` | New, rolling (`compatible-from 20`): the pin's functions, the bookkeeping of transit keys |
| `internal/kernel/store/migrations/sql/0027_organization_signin.sql` | New, rolling: the provider, the identities of organization users, the organization of a sign-in transaction |
| `test/probe/sql/0026_probe.sql` | Renamed `0028_probe.sql` (the probe module's migration is always the last) |
| `internal/kernel/tenant/pin.go`, `internal/config/tenancy.go` | The pin of an organization; the deprecated key |
| `internal/kernel/store/` (`db.go`, `tx.go`, `cells.go`, queries) | The pin check that asks the database, with its cache |
| `internal/kernel/authn/`, `internal/kernel/admin/admin.go`, `cmd/pandokos/cellpin.go` | The guards and the start on the new pin |
| `internal/kernel/tenantmove/` → `internal/kernel/move/` | Renamed; the unit is an organization; organization inventory; manifest; rewrap of organization keys |
| `internal/modules/llmgateway/gwmove/` | The gateway's organization tables join its part; the interim of 13.3 goes |
| `cmd/pandokos/tenantmove.go` → `organizationmove.go` | The command `organization-move`; `tenant-move` answers with a pointer |
| `internal/kernel/vault/` (`transit_orgkeys.go`, `orgkey.go`, `keyring.go`, `rewrap.go`) | Named keys in the transit service; the form `0x05`; conversion by the rewrap pass |
| `internal/config/transit.go`, `internal/config/auth.go` | Four new keys (§5.5, §5.6) |
| `deploy/transit/pandokos-organization-keys-policy.hcl`, `…-gateway-policy.hcl` | New policy files, loaded by the conformance suite |
| `internal/kernel/oidc/`, `internal/kernel/account/federated_organization.go`, `internal/kernel/admin/` (`auth.go`, `organization_signin_provider.go`) | A relying party per organization; federated organization users; the routes |
| `internal/kernel/vault/orgsignin.go` | The purpose `signin-provider`; reseal |
| `internal/kernel/authz/` | `organization_signin_provider:read`, `:write` |
| `api/openapi/admin.v1.yaml` and generated code | §5.7 |
| `internal/kernel/declare/`, `internal/cli/` | The provider in the organization document; CLI words |
| `deploy/helm/pandokos/` (`templates/hpa.yaml`, values, schema), `deploy/compose/bridge/` | §5.9 |
| `test/isolation`, `test/dbtest`, `test/cells`, `test/upgrade`, `test/idp`, `test/transit`, `test/chart`, `test/repo` | §7 |
| `docs/operations/` (`cells.md`, `organization-move.md`, `tenant-move.md`, `sign-in.md`, `external-key.md`, `kubernetes.md`, `upgrade.md`, `organizations.md`), `docs/adr/`, `docs/architecture/`, `docs/reference/`, `docs/releases/v0.5.0-draft.md` | §5.10 |

## 5. Architecture

### 5.1 The pin of a cell

**Configuration.** `tenancy.pinned_organization` (the ID of an organization; empty: a pool cell).
`tenancy.pinned_tenant` is kept, deprecated: both set is a configuration error; set alone it writes, at every start
and in `pandokos config check`, the warning `tenancy.pinned_tenant is deprecated: set tenancy.pinned_organization`
with the organization's ID when the database knows it. It is refused from v1.0.0 (ORG-28).

**The value.** `tenant.Pin` has three kinds: none (pool), organization, tenant (the pin of v0.4). A process builds
it once, before a listener opens: a configured tenant is resolved to its organization by `cell_organization_of`
(one statement, no scope); when the tenant has no organization in this database (it is not there yet), the pin
stays of kind tenant and behaves as [sprint 13.1](../13.1-organization-model-and-isolation/sprint.md) D-24 built it,
until the next start. An organization pin is never widened or changed while the process runs.

**What an organization pin allows.**

| Asked | Answer |
|---|---|
| A tenant | Allowed when the database says the tenant belongs to the pinned organization (`cell_organization_holds`). A positive answer is kept in memory for the life of the process (a tenant never changes organization, ORG-04); a negative one is never kept, so a tenant the organization has just created is served at once |
| An organization | Allowed when it is the pinned one; decided without the database |
| The platform scope | Unchanged: the platform administers the cell. `createOrganization` answers `409 cell_pinned`; the organization of a silo is moved in or created before the pin is set (ADR 0084 point 5 applied to organizations) |
| `createOrganizationTenant` by the pinned organization | Allowed: the cell serves the tenants of that organization |

**Where it is enforced** is unchanged (ADR 0084 point 2): in `store.DB` below every caller, in authentication (`401`,
reason `tenant_not_pinned` in logs and metrics only), in the administration server's decision (`404`) and in the
creating operations (`409 cell_pinned`). The store's check runs before a transaction is opened for a tenant or an
organization; a database that cannot answer the check is an error of the store, never a pass.

**Start and readiness.** A pinned cell counts what is outside its pin with `cell_outside_organization`: tenants that
are not of the organization, in any state, and organizations other than it, in any state (a deleted organization
keeps its row and its audit log: another customer's data at rest, ADR 0084 point 3). More than zero: exit code 1 at
start, the readiness check `cell` fails while running, M77 shows the number (its description changes; its name does
not). The job `cell-pin-check` is unchanged in its interval.

**Rolling upgrade.** A v0.4.1 instance of a silo keeps `tenancy.pinned_tenant` and its own check; a v0.5 instance
with the same key resolves the organization the migration gave that tenant (same name, one tenant): the two serve
the same set. Setting `tenancy.pinned_organization` is done after the roll-out, at any restart.

### 5.2 The move of an organization: what travels

The unit of a move is an organization. The tool is the one of ADR 0085, renamed and widened: an owner-side command
run as a transfer user, one constant `COPY` statement per table and direction, a bundle of text files with a
manifest of digests, an import that is one transaction ending in a comparison, a release behind a receipt.

**The bundle.**

```
DIR/manifest.json                         format "pandokos-organization-move", version 1
DIR/organization/tables/<table>.copy      the organization's own rows, and the dependencies
DIR/tenants/<tenant id>/tables/<table>.copy   one directory per tenant, the inventory of v0.4 as it is
DIR/receipt.json                          written by import
DIR/tail/                                 written by release
```

The manifest names the organization (ID, name), the source (cell name, version, migration ledger), the files of the
organization with rows and digests, the head of its audit chain and of its event log, and, per tenant, what the
manifest of a tenant held (ID, name, state, files, audit head, usage range). `keys` says how the organization keys
are wrapped (`installation` or `transit`), the installation versions named and, after `rewrap`, for which cell and
version, with the digest of the manifest as exported.

**A tenant's rows** are exported by the statements of the existing inventory, once per tenant, with the tenant
setting of the transaction: nothing of them changes, and a new tenant-scoped table of a module needs what it needs
today. Three things change:

- `tenant_deletion` and `tenant_closed` become records: the kept records of a deleted tenant are the organization's
  history and travel with it (O-8). A tenant in state `deleting` refuses the export.
- The identities of a tenant no longer travel in the form of v0.4: `identity_mapping` is an organization file.
  The statements `sqlExportTrustedIssuers` and `sqlExportSubjectMappings` go back to their plain form; rows of the
  v0.4 tables that are still legacy travel as they are and stay legacy at the destination.
- Nothing is dropped for want of the organization: the gateway's rule that dropped a grant the destination's
  organization did not hold, and its warning about ceilings, are removed.

**The organization's rows** (new inventory; the organization reaches a statement through `app.organization_id`, set
with a bound parameter):

| Class | Tables |
|---|---|
| record | `organization`, `organization_kek`, `organization_tenant`, `organization_service_account`, `organization_key`, `organization_issuer`, `identity_mapping`, `app_user` (the users of the organization), `organization_user`, `organization_local_account`, `organization_user_identity`, `organization_signin_provider`, `organization_audit_event`, `organization_audit_chain`, `organization_outbox_event`; gateway: `model_organization_grant`, `platform_organization_limit` (the rows that name the organization), `organization_limit_setting`, `organization_limit_rule` |
| state | `organization_outbox_stream`, `organization_event_webhook` (its cursor and lease move after the export) |
| dependency | `provider`, `provider_endpoint`, `model` (the union of what the organization's grants and its tenants' rows point at), `platform_issuer` (legacy issuers that still list a tenant): inserted when absent, never changed |
| rebuilt | the directories, as today, and `issuer_directory` for the organization's issuers |
| excluded | `organization_transit_key` (the cell's), `idempotency_key`, `user_session`, `signin_throttle`, `oidc_login`, `upgrade_completed`, `governance_state`, counters |

**Keys travel wrapped, and only the organization keys are re-wrapped.** After the completion every data key of the
organization's tenants is in the organization form (`0x03`, ADR 0090), sealed by an organization key with
associated data that names the organization and the tenant and no cell; the organization's own secrets (`0x04`: the
webhook's, the sign-in provider's) likewise. They cross byte for byte. What does not cross is the wrapping of the
organization keys themselves: `rewrap` opens each live version with the source's provider (the installation key, or
the organization's transit key) and wraps it with the destination's installation provider, then relabels
`organization_kek.kek_version` and `tenant_data_key.kek_version` in the bundle to the destination's active version.
A destination that gives organizations transit keys converts the imported key in its worker's next pass (§5.5).
This replaces the offline re-wrap of every data key of ADR 0085 point 6 by the re-wrap of a handful of rows.

**Preconditions of an export** (each a refusal with its reason): the upgrade is complete in the cell; the
organization is `suspended`; no tenant is `active` or `deleting`; no organization key version is `retiring`; no
data key of its tenants is in a form of v0.4; no webhook lease is held. The organization stays suspended from before
the export until after the import, as a tenant did.

### 5.3 The move: import, verify, release

**Import** is one transaction with triggers off for itself, as today. The preflight refuses, with every reason at
once: a ledger that differs; a pin that does not allow the organization; a destination whose upgrade is not
complete; a bundle not re-wrapped for this cell's active version; an organization ID or name, a tenant ID or name,
an issuer and audience pair, a key identifier, a destination or a user that the cell already holds; an organization
key the destination's provider cannot open (every live version is opened, and one data key per tenant and every
organization secret is opened in memory with it). It then copies the organization's files, each tenant's files in
the order of the inventory, inserts the missing dependencies, rebuilds the directories, writes
`organization.move_in` in the organization's chain and `tenant.move_in` in each tenant's chain (both continue the
chains carried verbatim), and exports again inside the transaction to compare digests file by file. Nothing is
adopted: the links come from the bundle. The platform's log records `organization.move_in` with the manifest
digest and the digest as exported.

**Verify** compares a cell's copy with the bundle and writes the receipt again when the import committed and its
receipt was lost, as today.

**Release** removes the organization at the source: guarded by the receipt, the digests of the records, an
organization still suspended, and `--confirm` with the organization's name. It deletes the rows of every tenant in
the reverse order of the inventory, then the organization's, and counts every table with a tenant column or an
organization column to zero. The source keeps nothing but its platform log (`organization.export_for_move`,
`organization.move_out`): the organization exists elsewhere, so no row in state `deleted` remains (ADR 0085 point
5, applied to an organization). Audit rows written after the export are saved in `DIR/tail`. Platform events that
name the organization or its tenants are handled by `--discard-platform-events`, as today. The organization's key
in the source's key service is destroyed only with `--destroy-transit-key`; without it the report names the key
(O-6).

**What does not move**: counters (the destination loads them from the ledger), sessions, sign-in transactions,
idempotency keys, throttling state, the cell's prices. People sign in again.

**No fallback without secrets.** `import --without-secrets` is not offered for an organization (O-4): the keys that
must cross are the organization's few key versions, and a destination that cannot open them cannot hold the
organization.

### 5.4 The command

```
pandokos organization-move export  --config SRC.yaml --organization ID --out DIR
pandokos organization-move rewrap  --from-config SRC.yaml --config DST.yaml --bundle DIR
pandokos organization-move import  --config DST.yaml --bundle DIR
pandokos organization-move verify  --config DST.yaml --bundle DIR
pandokos organization-move release --config SRC.yaml --bundle DIR --confirm NAME
                                   [--discard-platform-events] [--destroy-transit-key]
```

The flags of `tenant-move` are kept (`--user`, `--password-file`, `-o text|json`; `--tenant` becomes
`--organization`, `--without-secrets` goes); exit codes and the JSON report keep their shape, with `organization` and
`tenants` members. `pandokos tenant-move …` exits with code 2 and one line that names `organization-move` (O-3).

### 5.5 A transit key per organization

**Opt-in.** `vault.kek.transit.organization_keys.enabled` (boolean, default `false`; needs `vault.kek.provider:
transit`) and `vault.kek.transit.organization_keys.prefix` (default `pandokos-org-`; letters, digits, `-`, `_`, at
most 40 characters; not changed once a key exists). Off, nothing changes: the organization key is wrapped by the
installation's transit key, as 13.1 built it, and the token needs no new right.

**The hierarchy when it is on.**

```
transit key "<prefix><organization id>", one per organization, never exported     in the key service
  └─ wraps → organization key, 32 random bytes, per version                         organization_kek.wrapped_key (0x05)
       └─ wraps → tenant data key (0x03), organization secrets (0x04)               unchanged
```

`organization_kek.wrapped_key` in the new form is `0x05 ‖ version of the transit key (uint32 BE) ‖ the payload of
the service's ciphertext`, with the associated data of ADR 0090 point 1 sent as the digest of ADR 0073 point 2.
`kek_version` keeps naming the installation's active version (the generation the row was last wrapped in), so its
foreign key, the guard, `kek_retire()` and the listing are unchanged; the first byte says which key opens the row.
No identifier is derived by HMAC for these keys: the name holds the organization's ID, which is never reused, and
the associated data binds organization and version, so a wrong key fails the authenticated decryption.

**What Pandokos does in the service** (ADR 0097 reverses ADR 0073 decision 6 for these names only; the
installation's key stays untouched): it creates the key (`aes256-gcm96`, not exportable, not derived) the first time
an organization key is wrapped; it encrypts and decrypts under it; it destroys it (allow deletion, then delete) once
the organization is erased. It never rotates it: a rotation in the service is the operator's, and the rewrap pass
then wraps under the latest version. Two policy files grant exactly this on `<mount>/…/<prefix>*`: one for the
administration and the worker (create, read, encrypt, decrypt, configure, delete) and one for the gateway (decrypt
only). The chart's `kek.perRole` already gives each role its own token.

**Conversion is the rewrap pass.** `Keyring.RewrapOrganizationKey` opens a row by its first byte and wraps it as the
setting says. The worker's pass treats a row whose form is not the configured one as stale, so turning the setting
on converts every organization key (creating the transit keys), and turning it off converts them back; a key in the
service that no row uses any more is listed by `pandokos kek list --organization` for the operator and is not
destroyed. M83 `pandokos_vault_organization_keys_pending` is the number of live rows not in the configured form.

**Erasure.** `organization_erase` is unchanged (tenants first, then every version retired and its wrapped key
nulled). The worker then destroys the transit key and records it (`organization_transit_key.destroyed_at`, audit
`organization_kek.transit_destroy` in the platform's log); a service that is away is retried every pass. From that
moment no backup of the database opens the organization.

**Failure and start.** The gateway opens an organization key once per lifetime of the cache, as before; an
unavailable service is `503 unavailable` with the existing classes. `pandokos kek check --organization-keys` makes a
key `<prefix>check-<random>`, wraps, unwraps, proves the associated data is bound, destroys it and prints the result;
`serve` does not run it (a gateway's token cannot create).

**Only after the completion**, like organization keys themselves (ADR 0090 point 7).

### 5.6 The sign-in provider of an organization

One provider per organization, a row of `organization_signin_provider`: issuer (`https`), client ID, client
authentication (`basic` or `post`), scopes, accepted algorithms (the set of `auth.oidc.algorithms`), the claims of
name, e-mail and groups, group rules, `auto_provision`, a display name, `enabled`, and the **client secret sealed
under the organization's key** (`vault.Keyring.SealOrganizationSecret`, form `0x04`, purpose `signin-provider`, as
the webhook's secret of ADR 0094). The secret is written only under the active key version; the rewrap pass seals
it again when the organization's key rotates (`organization signin secret resealed`); `organization_kek_retire`
does not retire a version that still seals it; the erasure of an organization deletes the provider before its keys.
The secret is in no response, audit detail, log line, problem, metric, notification, export or declarative
document.

It is a different object from a token issuer (ORG-17): another table, other permissions, and a provider's issuer may
equal an organization issuer's without either knowing.

**Rules.** `organization:<role>=<group>` for `organization-admin`, `organization-auditor`, `organization-billing`;
`tenant:<tenant name>:<role>=<group>` for a tenant of the organization and a built-in or custom role of it; at most
200; `platform:` is refused. Whoever writes a rule that gives an organization role must hold every permission of
that role (ADR 0060); only `organization-admin` holds `organization_signin_provider:write`. A rule for a tenant or a
role that does not exist at sign-in gives nothing and is logged without the group.

**Configuration of the installation.** `auth.organization_oidc.enabled` (boolean, default `true`; `false` refuses
registration and sign-in through organization providers) and `auth.organization_oidc.private_hosts` (list, default
empty: an organization's issuer, its metadata, key set and token endpoint must resolve to public addresses unless
the host is listed, the rule of ADR 0071 for an address a customer supplies). The redirect address is the
platform's: `<auth.public_origin>/v1/auth/oidc/callback`, which the customer registers at its provider.

**Only after the completion** (`409 upgrade_pending` before): the secret needs the organization's key, and a
v0.4.1 instance would read a sign-in transaction of an organization as the platform's.

### 5.7 Administration API

| Operation | Route | Permission |
|---|---|---|
| `getOrganizationSigninProvider` | `GET /v1/organizations/{organization}/signin-provider` | `organization_signin_provider:read` |
| `putOrganizationSigninProvider` | `PUT /v1/organizations/{organization}/signin-provider` | `organization_signin_provider:write` |
| `deleteOrganizationSigninProvider` | `DELETE /v1/organizations/{organization}/signin-provider` | `organization_signin_provider:write` |
| `getAuthMethods` (changed) | `GET /v1/auth/methods?organization=` | none |
| `startOidcSignIn` (changed) | `GET /v1/auth/oidc/start?organization=` | none |
| `completeOidcSignIn` (unchanged route) | `GET /v1/auth/oidc/callback` | none |

- `PUT` creates or replaces. `client_secret` is required at creation and optional afterwards (absent: kept). The
  response is `OrganizationSigninProvider`: every member but the secret, with `client_secret_set_at` and
  `redirect_uri`. Errors: `400 invalid_request` (a rule, an address, a private host), `403 escalation_refused`,
  `409 upgrade_pending`, `409 conflict` (disabled by the installation), `404` for another organization.
- `DELETE` answers the provider as it was. Federated users of the organization stay and cannot sign in until a
  provider with the same issuer exists again.
- `organization-admin` holds both permissions, `organization-auditor` the read. `OrganizationUser` gains `sign_in`
  (`local`, `oidc`); `updateOrganizationUser` refuses a change of roles of a federated user while the provider has
  organization rules (`409 conflict`, O-9).
- `getAuthMethods?organization=NAME` answers `oidc.enabled` with the provider's display name and
  `start_path: /v1/auth/oidc/start?organization=NAME` when the organization has an enabled provider. This tells an
  anonymous caller that an organization of that name signs in through a provider (O-5); it tells nothing about
  local accounts, as before.

Audit actions: `organization_signin_provider.put`, `.delete` (organization log; detail: the issuer's host, client
ID, the count of rules, `enabled`, whether the secret changed), `organization_signin_provider.reseal` (platform and
organization logs), `auth.signin` with method `oidc` and `user.create` with source `idp` (organization log),
`identity.federated_adopt` (both logs), `organization.export_for_move`, `organization.move_in`,
`organization.move_out`, `organization_kek.transit_create`, `organization_kek.transit_destroy` (platform log).
No new problem code.

### 5.8 The flow, and the users it makes

1. **Start.** `startOidcSignIn?organization=NAME` resolves the organization, reads its provider in the
   organization's session, builds a relying party for it (`oidc.New` with the row's values; the metadata and key
   cache is shared and keyed by issuer), and stores the sign-in transaction with the organization
   (`oidc_login.organization_id`). No organization, no provider, a disabled one, a suspended or closing
   organization, a provider that cannot be reached: the one redirect to the sign-in page that an outage of the
   platform's provider gives today (`oidcUnavailable`), whatever the cause. Without `organization` the platform's provider is used, as today.
2. **Callback.** The transaction row says which organization, never the request. The server opens the client
   secret in the organization's session, exchanges the code (PKCE, nonce, `iss` checked, as ADR 0058) and reads the
   identity and the groups.
3. **The user.** `organization_signin_user` finds the identity `(organization, issuer, subject)` in
   `organization_user_identity`. Unknown: created (an `app_user` with `sign_in = 'oidc'`, an `organization_user`, the
   identity) when `auto_provision` is set and the rules give at least one role; otherwise `unmapped_subject`. Known
   and disabled: `user_disabled`. With organization rules configured, the user's organization roles become exactly
   what the rules give; memberships in the organization's tenants of source `idp` follow the tenant rules, as the
   platform provider does for its users (`account.SignInFederated`), each in the tenant's session bound through
   the organization.
4. **The session** is the session of an organization user of 13.2; nothing in it says how the person signed in
   beyond the method.

The same subject of the same issuer in two organizations is two users (ORG-15). `user_identity` (the platform
provider's identities, unique in the installation) is not used for organization users.

**Federated platform users of v0.4** ([sprint 13.2](../13.2-identity/sprint.md), legacy reason `platform_provider`).
When an organization registers a provider whose issuer is the platform provider's, a federated platform user whose
memberships are all in tenants of that organization and who holds no platform role becomes a user of the
organization: same `app_user`, same memberships, the identity moved to `organization_user_identity`, sessions ended
(`organization_signin_adopt_users`, called at registration and by the worker's identity pass; audit
`identity.federated_adopt`). Any other such user stays as it is, listed by `pandokos upgrade status`, until
v1.0.0; the group rule `tenant:<name>:<role>` of `auth.oidc.group_mappings` warns at start from this release.

### 5.9 Chart, bridge

**Autoscaler.** `gateway.autoscaling`: `enabled` (default `false`), `minReplicas` (2), `maxReplicas` (6),
`targetCPUUtilizationPercentage` (70), `targetMemoryUtilizationPercentage` (unset), `behavior` (`{}`). When enabled
in the `split` topology the chart renders one `autoscaling/v2` `HorizontalPodAutoscaler` for the gateway
deployment, omits `replicas` from that deployment, and the disruption budget uses `minReplicas`. Rendering fails
with a clear message for `topology: single` (that process also runs the worker), for `minReplicas` above
`maxReplicas` or below 1, and when the gateway has no CPU request while a CPU target is set. The chart installs no
metrics server.

**Bridge.** `deploy/compose/bridge` keeps routing by host name; its example map gains two organizations (a pool
cell and a silo), one host each for inference and administration, and the comment says the unit is the
organization: every tenant of an organization is reached through the organization's host, and the organization
named at sign-in must be one the cell behind that host holds.

### 5.10 Documentation and the list of deprecations

- `docs/operations/cells.md`: the pin by organization; what a silo of several tenants refuses; how a silo gets its
  organization; the bridge by organization; **scaling a cell** (replicas of the gateway behind the load balancer,
  the autoscaler and what it needs, what bounds a cell: its database and its counter store, when to add a cell and
  when to move an organization to a silo; what is not scaled: one worker with a standby).
- `docs/operations/organization-move.md` replaces `tenant-move.md` (which becomes a short page that points to it).
- `docs/operations/sign-in.md` §9b "The provider of an organization"; `external-key.md` §13 "A key per
  organization"; `kubernetes.md` (autoscaling); `organizations.md` §9.
- `docs/operations/upgrade.md` gains **"Deprecated in v0.5"**, the one list, also linked from the release notes:

| What | Since | Until | Seen through |
|---|---|---|---|
| `tenancy.pinned_tenant` | v0.5.0 | refused in v1.0.0 | start line, `config check` |
| A platform issuer that lists tenants (`platform_issuer_tenant`, `tenant_claim`, `listTenantPlatformIssuers`, the v0.4 path in authentication) | v0.5.0 | v1.0.0 | M80, M81, `upgrade status` |
| An identity mapped in several tenants | v0.5.0 | v1.0.0 | `upgrade status` |
| Memberships of platform users; `tenant:` rules of `auth.oidc.group_mappings` | v0.5.0 | v1.0.0 | start line, `upgrade status` |
| `PlatformKey.role` (the member and the column) | v0.5.0 | v1.0.0 | API reference |
| `tenant-move` | removed in v0.5.0 | — | the command's answer |

  and, apart, **what the first migration that is not rolling drops** (v1.0.0, with epic 10): `trusted_issuer`,
  `subject_mapping`, `platform_issuer_tenant`, `platform_issuer.tenant_claim`, `platform_key.role`,
  `organization_key.roles`, `platform_limit_rule`, `governance_state`, the owner policies of 0022 and 0025 on the
  tables of v0.4, the mirror functions, `upgrade_pending`; `organization_tenant` becomes a mandatory link; tenant
  names may become unique per organization.

**Removed in this sprint** (nothing of it is released in v0.5): `tenant-move` and its interim (manifest version 2,
the re-wrap to the form of v0.4, the adoption at import, the release that left an organization behind, identities
in the form of v0.4, the dropped grants).

## 6. Isolation, permissions, security

- **The pin fails closed.** An organization pin with a database that cannot answer refuses. The memory of allowed
  tenants only ever holds positive answers, which cannot become false (ORG-04; a deleted tenant has no credential
  left to present).
- **New tables.** `organization_signin_provider`, `organization_user_identity` (organization-scoped: policy
  `organization_isolation`, in `Spec.Organization` and the ownership map, isolation tests for two organizations);
  `organization_transit_key` (platform scope only, administration and worker).
- **Cross-organization negative tests** for the three new routes and for a sign-in: a transaction started for
  organization A never completes as B (the organization comes from the stored row); an identity of A's provider is
  unknown in B.
- **The client secret**: sealed, readable only in the organization's session by the administration (to redeem) and
  the worker (to reseal), never returned; a canary test plants a value and searches every output (§9).
- **A provider a customer chose** is reached by the administration process: the egress rule of §5.6, a time limit,
  no redirect, a bounded answer (the client of ADR 0058). Registration does not fetch anything; the first sign-in
  does.
- **Enumeration.** `getAuthMethods` and `startOidcSignIn` disclose that an organization has a provider (O-5); the
  number of live sign-in transactions stays bounded (`maxOidcLogins`).
- **Escalation.** Rules are roles given in advance: writing them is the administrator's, checked by `CanGrant`.
- **The move.** No route, no listener, no grant to a runtime role; the transfer user of ADR 0085. Release is the one
  place that deletes an organization's rows from Go, as constants, guarded as §5.3 says.
- **The key service.** A token that can create and delete keys under one prefix; the gateway's cannot. The guide says
  so, and that the installation's key is outside the prefix.
- **Telemetry** carries no organization, tenant, key name or issuer (ADR 0055): M83 and the transit operations
  `organization_encrypt`, `organization_decrypt`, `key_create`, `key_destroy` have no such attribute.

## 7. Test infrastructure and CI

- `test/dbtest`: `SeedSigninProvider`, `OrganizationWithTenants(n)`, `FakeOrganizationIDP` (the in-process provider of
  `test/fakeidp` with a client secret made in the test).
- `test/isolation`: the two organization-scoped tables in the harness.
- `test/cells`: the pair of cells moves an organization of two tenants (one of them with a deleted sibling's kept
  records), pinned destination; the silo test pins by organization.
- `internal/kernel/vault/transittest`: named keys (create, configure, delete) in the double; `test/transit`: the
  conformance suite gains the organization-key cases and loads the two new policy files, against the double, OpenBao
  and HashiCorp Vault.
- `test/idp`: Keycloak and authentik each get a client for an organization's sign-in and a group; one scenario per
  provider.
- `test/upgrade`: the world built by v0.4.1 gains a silo configuration (`tenancy.pinned_tenant`) and a federated
  platform user with memberships in one organization.
- `test/chart`: render tests of the autoscaler; `kubeconform` validates it.
- CI: no new job; the transit matrix and the IdP job run the new cases.

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | The pin names an organization by ID; `tenant.Pin` has the kinds none, organization and tenant; a configured tenant is resolved to its organization once, at start, and an unresolved one behaves as in v0.4 |
| D-2 | Whether a tenant is of the pinned organization is asked of the database below every caller; positive answers are remembered for the life of the process, negative ones never |
| D-3 | A pinned cell counts, in any state, tenants outside the organization and other organizations; readiness, exit code and M77 as ADR 0084 |
| D-4 | No organization is created in a pinned cell; the pinned organization creates tenants there |
| D-5 | The move's unit is the organization; the tool, the bundle's principles and the guarantees are those of ADR 0085; the package is renamed `internal/kernel/move` |
| D-6 | A tenant's files are produced by the unchanged per-tenant statements, one directory per tenant; the organization's by new constants keyed by the organization setting |
| D-7 | Data keys and organization secrets cross verbatim; only organization key versions are re-wrapped, to the destination's installation provider; the export requires the completion and no key of a v0.4 form |
| D-8 | Kept records of deleted tenants move with the organization; a tenant being deleted refuses the export (O-8) |
| D-9 | Release leaves nothing of the organization at the source but the platform's log |
| D-10 | `tenant-move` is removed in v0.5.0 and answers with a pointer; no `--without-secrets` for an organization (O-3, O-4) |
| D-11 | A transit key per organization is opt-in; Pandokos creates and destroys those keys and never the installation's; new ADR 0097 (O-2) |
| D-12 | The organization key wrapped by its transit key is the form `0x05`; `kek_version` keeps naming the installation's version; no HMAC identifier |
| D-13 | Conversion to and from transit keys is the worker's rewrap pass; a transit key is destroyed by the worker after the erasure, recorded and retried |
| D-14 | Release destroys the source's transit key only when asked (O-6) |
| D-15 | One sign-in provider per organization, as a row; its client secret sealed under the organization's key with the purpose `signin-provider`; new ADR 0096 |
| D-16 | One callback address for the installation; the organization of a sign-in is stored with the transaction |
| D-17 | Federated users of an organization have identities unique per organization in a table of their own; `user_identity` stays the platform provider's |
| D-18 | With organization rules, a federated user's organization roles are what the rules give; tenant roles follow the rules by source `idp` (O-9) |
| D-19 | `getAuthMethods` says that an organization has a provider (O-5) |
| D-20 | New permissions `organization_signin_provider:read` and `:write`; write is the administrator's |
| D-21 | An organization's provider is used only after the completion and can be switched off for the installation; its addresses are public unless listed |
| D-22 | A federated platform user whose memberships are all in one organization becomes its user when that organization registers the platform's issuer; the others stay legacy |
| D-23 | Two migrations, `0026` (cells and keys) and `0027` (sign-in), both rolling from 20; no gateway migration |
| D-24 | The chart autoscales the gateway only, in the split topology, on CPU and optionally memory |
| D-25 | The bridge stays host routing; the reference names organizations |
| D-26 | Nothing of the schema of v0.4 is dropped in v0.5; the list of §5.10 is the published one |
| D-27 | The organization's event log keeps following `events.retention` (O-7) |

## 9. Tests

IDs continue after T-1582 and T-R147. "db" = PostgreSQL; "api" = administration API with database; "cli" = the
binary; "kms" = the transit double and, in CI, the two real services.

| ID | Kind | What it proves |
|---|---|---|
| T-1583 | unit | L-24 has no finding on 0026 and 0027; versions are unique; the probe's file is the last of the kernel's migrations (T-R140 no longer orders the kernel's files before the modules': the kernel's versions have a gap, 23, 26 and 27 being shared with the modules') |
| T-1584 | db | The statements of a v0.4.1 binary (sign-in transaction insert and take, `cell_other_tenants`, tenant and user statements, the erasure of a tenant) succeed on schema 27 |
| T-1585 | unit | Configuration: `pinned_organization` accepts an ID only; both keys set is refused; the tenant key alone loads with a warning; no message quotes a value |
| T-1586 | unit | `tenant.Pin`: the three kinds; zero value is a pool |
| T-1587 | db | `cell_organization_of`, `cell_organization_holds`, `cell_outside_organization`: answers for own, foreign, unlinked, deleted tenants and deleted organizations; executable by the three roles without scope; no row is returned |
| T-1588 | db | Store: an organization pin refuses a tenant of another organization and another organization before a transaction opens, on every entry point (`WithTenant`, `ActInTenant`, `InTenant`, `Provision`, `WithOrganization`, `BindOrganizationTenant`) and counts the refusal; a tenant created after the start is allowed at once; a failing check is an error |
| T-1589 | db | Authentication in a pinned cell: a key and a token of a tenant of another organization, and a `pdk_o` key of another organization, are `401` with `tenant_not_pinned` and write nothing in that organization's or tenant's log |
| T-1590 | api | Administration in a pinned cell: routes of another organization and of its tenants answer `404`; `createOrganization` answers `409 cell_pinned`; the pinned organization creates a tenant, which is served |
| T-1591 | cli | Start: a pinned cell with another organization, or with a tenant outside it, exits 1; one found while running fails readiness `cell` and sets M77; a pool cell says `tier: pool` |
| T-1592 | cli | `tenancy.pinned_tenant`: resolved to its organization, serves a second tenant the organization creates, writes the warning once per start and in `config check`; unresolved (no such tenant) it serves nothing else and says so |
| T-1593 | unit | Inventory: every table with a `tenant_id` or an `organization_id` column, or a foreign key leading to one, is classed (replaces T-1296); orders are unique; every statement is a constant |
| T-1594 | unit | Manifest: round trip, the paths accepted, a manifest of `pandokos-tenant-move` is refused by name |
| T-1595 | db | Export preconditions: active organization, a `deleting` tenant, a `retiring` key version, a data key of a v0.4 form, an upgrade not complete, each refused with its reason, all reasons at once |
| T-1596 | db | Export: one snapshot (a write committed during the export is not in the bundle); the files of two tenants and of the organization; digests; the platform audit row |
| T-1597 | db | Rewrap: organization keys cross from a local key to another local key; versions and states kept; retired versions untouched; `kek_version` relabelled in both tables; a second run changes nothing; the source digest is kept |
| T-1598 | kms | Rewrap from and to the transit provider, and from an organization's own transit key (`0x05`) to an installation key |
| T-1599 | db | Import: the comparison passes; identifiers, key hashes, audit chains (verified end to end), usage, ceilings, grants, issuers and identities, users and their password hashes, the webhook and the provider are equal; `organization.move_in` and one `tenant.move_in` per tenant continue the chains |
| T-1600 | db | Import preflight: each clash (organization ID or name, tenant ID or name, issuer pair, key identifier, username is not one), a pin that does not allow, a foreign ledger, a destination not complete, a bundle not re-wrapped, a key the provider cannot open — refused, all reasons at once, nothing written |
| T-1601 | db | Import is atomic: a failure after any table leaves no row (the hook of each table) |
| T-1602 | db | After import the destination's worker opens a credential of each tenant, signs a webhook delivery, and a person of the organization signs in with the password of the source |
| T-1603 | db | The kept records of a deleted tenant arrive: the tenant row, the closure, the completion record and its audit chain verify |
| T-1604 | db | Verify: equal; a changed row is named; a lost receipt is written again only for a committed import |
| T-1605 | db | Release guards: no receipt, a changed record, an organization not suspended, a wrong name — each refused and nothing deleted |
| T-1606 | db | Release: every table with a tenant or organization column counts zero for them; the tail is saved; platform events as the flag says; the platform log holds `organization.move_out`; another organization of the cell is byte for byte unchanged |
| T-1607 | kms | Release with `--destroy-transit-key` destroys the source's key; without it the report names it and the key exists |
| T-1608 | cli | `organization-move` end to end on two cells, the destination pinned to the organization; `tenant-move` exits 2 with the pointer |
| T-1609 | db | A move does not carry sessions, sign-in transactions, idempotency keys, throttling state or `organization_transit_key` |
| T-1610 | unit | The gateway's part: its four organization tables and the dependencies as a union; a module table with an organization column that is not classed fails T-1593 |
| T-1611 | unit | Form `0x05`: layout, the version, refusal of a short or foreign value; the associated data is the one of the installation form |
| T-1612 | kms | Named keys: create is idempotent; the key meets the requirements of ADR 0073 point 3; encrypt and decrypt bind the associated data (other data is `ErrUnwrap`); destroy, then decrypt fails; destroy of a missing key is success |
| T-1613 | kms | The two policy files grant exactly the requests the provider sends: the gateway's token cannot create, encrypt or delete; neither token touches the installation's key beyond the policy of ADR 0073; neither reaches a name outside the prefix |
| T-1614 | db+kms | With the setting on, a new organization key is `0x05` and `organization_transit_key` has its row; a data key and an organization secret open through it; the gateway's keyring makes one request per organization and lifetime |
| T-1615 | db+kms | Conversion: on converts every live row and M83 reaches zero; off converts back and destroys nothing; a rotation of the installation key relabels `0x05` rows without sending them to the installation key |
| T-1616 | db+kms | Erasure: after `organization_erase` the worker destroys the key, records it and audits it; an unavailable service is retried; a database copy taken before the erasure no longer opens the organization key |
| T-1617 | cli | `kek check --organization-keys` succeeds with the full policy, fails with the gateway's, leaves no key behind |
| T-1618 | unit | Configuration: the two transit keys (needs the transit provider; prefix format) and the two sign-in keys |
| T-1619 | db | `organization_signin_provider`: column grants, guard (the secret's time, reseal leaves it), isolation between two organizations, no platform read |
| T-1620 | db | `organization_user_identity`: unique per organization, the same pair in two organizations, cascade with the user, isolation |
| T-1621 | db | `organization_signin_user`: unknown without and with provisioning, known, disabled, reconciliation of roles, an organization not active, scope refusals |
| T-1622 | db | `organization_kek_retire` waits for the provider's secret; `organization_erase` deletes provider and identities before the keys |
| T-1623 | db | `organization_signin_adopt_users`: a user with memberships in one organization and the same issuer is adopted (memberships kept, identity moved, sessions ended, audited); a user with a platform role, in two organizations, or of another issuer is not |
| T-1624 | unit | Rules: parsing, `platform:` refused, the limit, unknown roles; grants for groups |
| T-1625 | api | `putOrganizationSigninProvider`: create needs the secret; replace keeps it; validation; a private host is refused unless listed; `409 upgrade_pending` before completion; `409 conflict` when disabled by the installation; the response has no secret |
| T-1626 | api | Permissions: administrator writes, auditor reads, billing neither; another organization `404`; a platform principal has no route; a rule for a role the caller cannot grant is `403 escalation_refused`; the role matrix golden |
| T-1627 | api | Canary: a planted client secret is in no response, problem, audit detail, log line, metric, notification, declarative export, tenant export or move report; in the move bundle it is sealed |
| T-1628 | api | `getAuthMethods`: with an enabled provider, without, disabled, unknown organization, no organization (the platform's) |
| T-1629 | api | Sign-in: start redirects to the organization's provider with PKCE and nonce; the callback creates the session of an organization user; audit `auth.signin` in the organization's log |
| T-1630 | api | The organization comes from the stored transaction: a callback of A's transaction with B named in the query, with a code of B's provider, or replayed, is refused |
| T-1631 | api | Provisioning and reconciliation: first sign-in with a group creates the user with the roles; a later one without the group removes them; tenant roles appear and disappear by source `idp`; manual memberships stay; a rule for a missing tenant gives nothing |
| T-1632 | api | The same subject and issuer in two organizations are two users; `user_identity` is untouched |
| T-1633 | api | Refusals: `unmapped_subject`, `user_disabled`, a suspended organization, a deleted provider, a provider that is away (the redirect of an outage), each audited where the organization is known and never revealing which |
| T-1634 | api | `updateOrganizationUser` refuses roles of a federated user under rules; `OrganizationUser.sign_in`; deleting the provider keeps the users |
| T-1635 | db | The worker reseals the provider's secret after a rotation of the organization's key and the old version retires |
| T-1636 | api | Egress: an issuer, a key set or a token endpoint that resolves to a private or forbidden address is refused at sign-in unless the host is listed; no redirect is followed |
| T-1637 | cli | CLI: `organization signin-provider show|set|delete` (the secret from a file); the organization document exports the provider without the secret and applies a change; a provider absent from the cell is a plan conflict |
| T-1638 | idp | Keycloak and authentik: a person signs in through an organization's provider, gets the role of a group, loses it when removed from the group |
| T-1639 | chart | Autoscaler off: the rendered output is byte for byte the one before the sprint |
| T-1640 | chart | Autoscaler on: one `HorizontalPodAutoscaler` for the gateway, no `replicas` on its deployment, the budget from `minReplicas`; `single`, an inverted range and a missing CPU request fail with their messages; the schema refuses unknown members; `kubeconform` accepts |
| T-1641 | upgrade | From v0.4.1: a silo pinned to a tenant upgrades, serves throughout, warns, and runs with `pinned_organization` after a restart |
| T-1642 | upgrade | From v0.4.1, the epic's exit: every tenant has an organization of its name; virtual keys, tokens, ceilings and refusals, grants, data keys (after completion in the organization form) and stored credentials behave as before; a mixed fleet runs until the completion |
| T-1643 | upgrade | From v0.4.1: a federated platform user with memberships keeps signing in through the platform provider; after its organization registers that issuer it signs in naming the organization with the same memberships |
| T-1644 | cells | A pinned cell refuses another organization; an organization moves between cells with its tenants and is served at the destination only (R5) |
| T-R148 | repo | The bridge reference is read by the pinned HAProxy and routes two organizations' hosts |
| T-R149 | repo | The operations guides name no `tenant-move` command except the pointer page; the deprecation table of the upgrade guide and the release notes list the same entries |
| T-R150 | repo | ADR 0095 to 0097 exist with their links; ADR 0073, 0083, 0084, 0085, 0090, 0091 and 0094 carry their history lines |
| T-R151 | repo | No package imports `internal/kernel/tenantmove`; the import rule holds for `internal/kernel/move` |

### Changed tests of earlier sprints

- The suite of `internal/kernel/tenantmove` moves with the package and runs through the organization entry points
  with an organization of one tenant; the tests of the interim (manifest version 2, re-wrap to the form of v0.4,
  identities of v0.4, dropped grants, the release of a link) are deleted with it. The v0.4 manifest fixtures stay
  as fixtures of "refused by name".
- T-1459 (a pinned cell and organizations) and the silo tests of 8.3 gain the organization kind; their tenant-pin
  cases stay for the unresolved pin.
- The conformance suite of 12.1 keeps its cases; the policy test loads three files.
- `getAuthMethods` tests of 13.2 that asserted "local only for any organization" assert it for an organization
  without a provider.

### Requirement coverage

| Requirement | Tests |
|---|---|
| ORG-17, IAM-09 | T-1619 to T-1638, T-1643 |
| ORG-25 (transit) | T-1598, T-1607, T-1611 to T-1617 |
| ORG-26, OPS-06 | T-1585 to T-1592, T-1641, T-1644, T-R148 |
| ORG-27, OPS-07 | T-1593 to T-1610, T-1644, T-R149 |
| ORG-28 | T-1592, T-1641, T-R149 |
| ORG-03, OPS-13 (the epic) | T-1584, T-1642 |

### Epic exit: the criteria of R5

| Criterion | Proven by |
|---|---|
| Upgrade: an organization per tenant, no change of behaviour, data keys re-wrapped | T-1642 (with T-1465, T-1466, T-1580) |
| The platform creates organizations and no tenant; the maximum | 13.1 |
| The negative suite of the organization scope | 13.1 to 13.3, T-1619, T-1620, T-1626 |
| An organization service account is refused on inference; tokens without a tenant claim; an identity mapped twice | 13.2 |
| Sign-in naming the organization, local or through the registered provider | 13.2, T-1629, T-1638 |
| Ceilings by level; usage totals by level; audit log and events | 13.3 |
| The key of an organization rotates and is destroyed | 13.1, T-1616 |
| A cell pinned to an organization refuses another; an organization moves with its tenants | T-1644 |
| The documentation states what is deprecated and when it is removed | T-R149 |
| The import test, one owner per table, the module contract for the move | T-R151, T-1610, the ownership test |

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check test-upgrade generate-check secrets` pass; the CI-only suites (image, compose,
  container, kind, drill, transit on both services, IdP) are green on the pull request.
- Every new table is in the harness; every new route has its negative test; the role matrix golden and the
  permissions reference are regenerated and reviewed.
- A v0.4.1 binary runs against schema 27 in the upgrade suite, before and after the completion.
- ADR 0095 to 0097 and the amendments are merged with status `proposed`; reference, guides and the draft release
  notes of v0.5 are updated; no guide says "until sprint 13.4".
- No line that gitleaks reports; no secret in a fixture; the canary T-1627 passes.
- The table "Epic exit" is checked line by line by an agent that wrote none of the parts (plan part F).
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **Epic 15 and 16 (credential broker, pseudonymization).** A new tenant-scoped table joins the move as a table of
  the module's part, as before (BRK-09, PSN-10); a new organization-scoped table needs its entry in the
  organization inventory of the part, or T-1593 fails. A new secret of an organization is sealed with a purpose of
  its own and needs its line in `organization_kek_retire`, `organization_erase` and the rewrap pass.
- **Epic 10.** The removals of §5.10 and the first migration that is not rolling; the security assessment covers
  the pin by organization, the release of a move, the sign-in through a customer's provider (enumeration, egress)
  and the policy of organization keys; the load tests include a cell under the autoscaler; the restore drill
  includes an installation with transit keys per organization (the service's snapshot holds them).
- **After 1.0.** A key held by the customer changes only where the organization key is wrapped (the form `0x05` is
  the place); several providers per organization need a key in `organization_signin_provider`; a control plane
  above cells can drive `organization-move`.

## 12. Risks and open points

### What was verified while designing

- `tenant.Pin` is a value with a synchronous `Allows(tenant.ID)`; the four guards of ADR 0084 read it; for an
  organization, `store.DB.checkPinnedOrganization` already asks the database on every call (`tx.go`).
- `cell_other_tenants(uuid)` counts tenants in any state and is executable by the three runtime roles (0019).
- The move's inventory holds 39 kernel tables and the gateway's part; every statement is a constant keyed by
  `app.tenant_id`; `tenant_deletion` and `tenant_closed` are excluded today; 13.1 added manifest version 2 and a
  release that deletes the link.
- A data key in the organization form and an organization secret name no cell in their associated data
  (`orgkey.go`, `orgsecret.go`): they can cross verbatim. `organization_kek` requires `kek_version` to be the
  installation's active version and limits `wrapped_key` to 1024 bytes: the form `0x05` fits without a schema
  change.
- The transit policy has six paths and grants no `create`; the chart has `kek.perRole`.
- The relying party is built from options (`oidc.New`), the cache takes the issuer per call, `oidc_login` holds the
  state hash and an expiry only, `user_identity` is unique per installation, `getAuthMethods` answers "local" for
  every organization name, `organization_user_create` writes `sign_in = 'local'`, memberships carry a source and
  `organization_user.roles` does not.
- Migrations: the kernel ends at 0023, the gateway holds 0024 and 0025, the probe 0026; all rolling from 20; the
  previous release is v0.4.1.
- The chart has no autoscaler template; the disruption budget is rendered per component with more than one replica.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The sprint holds six subjects and is the largest of the epic | O-1: two pull requests on one design; the parts are independent after A and B |
| R-2 | Release deletes an organization with many tenants; a mistake loses a customer | The guards of §5.3, the zero count over every table with either column, T-1605, T-1606, a second review of the part |
| R-3 | The inventory misses a table that only names an organization | T-1593 fails for an unclassed table; the classification is reviewed with part A's schema |
| R-4 | A large organization makes the import one long transaction | As a tenant's today; the guide gives the measure of the cells suite and says the outage is the size of the ledgers |
| R-5 | A token able to create and delete keys | Opt-in; a prefix; a separate policy for the gateway; the conformance suite proves the bounds on both services; ADR 0097 states it |
| R-6 | The behaviour of key creation, deletion and path globs differs between OpenBao and HashiCorp Vault | Facts are established by the conformance suite before part C2 is written against them (plan part B); a difference stops the part |
| R-7 | A customer's provider is slow, wrong or hostile | The client of ADR 0058 (deadline, bound, no redirect), the egress rule, the installation switch, no fetch at registration |
| R-8 | Home-realm discovery reveals that an organization exists | O-5; nothing about accounts is revealed |
| R-9 | Roles given by rules surprise an administrator who edited them by hand | The API refuses the edit and says why (O-9) |
| R-10 | An unresolved tenant pin after an organization was moved in keeps refusing the organization's routes until a restart | The warning says to set `pinned_organization`; the move guide pins the destination by organization |
| R-11 | Adoption of federated platform users changes who administers them | Exact condition (one organization, no platform role, same issuer), audited in both logs, listed by `upgrade status` |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | The sprint is too large for one pull request? | **One design, two pull requests**: 13.4a cells and keys (pin, move, transit key, chart, deprecations; migration 0026) and 13.4b the sign-in provider (migration 0027). If something must leave v0.5, cut in this order: the adoption of federated platform users (D-22), the provider in the declarative document, the transit key per organization (ORG-25 would then stay claimed in part). ORG-17 cannot be cut without amending the R5 criterion "or the provider the organization registered" |
| O-2 | Who creates and destroys an organization's transit key? | **Pandokos, opt-in**, under a prefix and a separate policy (D-11). The alternative, the operator creating a key before each organization, makes `createOrganization` depend on a manual step and leaves the destruction to memory |
| O-3 | Remove `tenant-move`, released in v0.4.0, without a deprecation period? | **Remove.** A tenant cannot leave its organization (ORG-04), a bundle is only valid between cells of one ledger, and v0.4.x keeps the command |
| O-4 | Offer `import --without-secrets` for an organization? | **No** (§5.3) |
| O-5 | May `getAuthMethods` say that an organization has a provider? | **Yes**: it is what sends the browser to the right place; the alternative (always answer both methods) fails later and tells the same |
| O-6 | Does release destroy the organization's key in the source's key service? | **Only with `--destroy-transit-key`**: two cells may share a service and a prefix, and the key would then be the destination's |
| O-7 | A retention setting of its own for the organization's event log (ADR 0094 point 7)? | **No**: `events.retention` stays; the ADR is amended to say so |
| O-8 | Do the kept records of deleted tenants move? | **Yes**: they are the organization's history, and leaving them would keep the organization's row at the source |
| O-9 | A federated user's organization roles under rules | **The rules own them**; a manual change is refused while rules exist. Tenant roles keep the two sources of v0.2 |
| O-10 | Autoscaling: gateway only? | **Yes**; the administration is small and the worker is not scaled by load |

### Maintainer decisions on the open points (2026-12-17)

| # | Decision |
|---|---|
| O-1 | **One pull request for the sprint**, as for every sprint of the epic (maintainer's rule: one branch and one pull request per sprint). The parts stay independent after A and B and the commits follow the plan's order (cells and keys first, then the sign-in provider). Nothing is cut; if something must leave v0.5, the cut order is the one recommended (adoption of federated platform users, the provider in the declarative document, the transit key per organization) and it is recorded here |
| O-2 | **Pandokos creates and destroys the key, opt-in**, under a prefix and a separate policy (D-11) |
| O-3 | **`tenant-move` is removed** with no deprecation period; v0.4.x keeps it |
| O-4 | **No** `import --without-secrets` for an organization |
| O-5 | **Accepted**: `getAuthMethods` says that an organization has a provider |
| O-6 | **Only with `--destroy-transit-key`** does release destroy the organization's key in the source's key service |
| O-7 | **No** retention setting of its own; `events.retention` stays and ADR 0094 is amended |
| O-8 | **Yes**: the kept records of deleted tenants move with the organization |
| O-9 | **The rules own** a federated user's organization roles; a manual change is refused while rules exist |
| O-10 | **Gateway only** for the autoscaler |

## 13. As built

Decisions taken while implementing and reviewing the sprint, for the maintainer to validate. The migrations above
0020 are unreleased and were edited in place. The sprint is one pull request (O-1), in the order A1, A2, B, C1 to
C10, D, E, F.

### Delivered

- **The pin to an organization** (`tenancy.pinned_organization`); `tenancy.pinned_tenant` is accepted for this minor
  as "the organization of this tenant", with a warning. A pinned cell counts organizations and tenants outside the
  pin and is not ready while there are any.
- **A transit key for each organization**, created on demand, destroyed only after the erasure committed; the
  rewrap and the `kek` commands know the form; two policy files for the key service.
- **`organization-move`** in place of `tenant-move` (which prints a pointer and exits 2): export, rewrap, import,
  verify and release for the organization with all its tenants and its key-encryption key.
- **The sign-in provider of an organization** as data (API, CLI, declarative section `signin_provider`), its
  client secret sealed under the organization's key, group rules for the organization role and for roles in its
  tenants, and the sign-in flow that names the organization.
- **Bridge guide by organization**, the scaling guide, optional gateway autoscaler values in the chart (the
  render with the autoscaler off is byte-identical to before), and the list of what v0.5 deprecates in the
  upgrade guide. ADR 0095 to 0097 and the amendments, TM-88 to TM-92.

Requirements: ORG-17, ORG-25 (the transit part), ORG-26, ORG-27; OPS-06, OPS-07 (reworked).

### Deviations accepted

- **The pin is asked on the transaction already held.** A nested entry point (`BindOrganizationTenant`,
  `InTenant`, the bind of `Provision`) asks the database on its own transaction: a second pool connection would
  not see a tenant created in the same uncommitted transaction. An answer from there is not remembered, because the
  transaction may roll back; only positive answers outside a transaction are cached (ADR 0095, point 2). A path
  with no transaction yet (`ActInTenant`) asks before it opens one.
- **A secret is required when the issuer changes.** `set_secret` is explicit in the upsert; changing the issuer
  without sending a secret is refused, so a secret sealed for one issuer is never sent to another.
- **The event-log window is compared, not assumed.** `verify` compares the organization's audit rows by prefix up
  to the manifest head and the outbox exactly, instead of requiring equal logs.
- **`ErrOrganizationKeyName` is checked by the worker**: the transit key name is read from the database at
  release and validated there, not trusted from the bundle.
- **The transit policy has a limit.** The key service creates a key with the `update` capability, so the policy
  cannot grant a rotation and refuse a creation under the prefix. Declared in TM-89.
- **The outbox tail gap.** Outbox events written after the export are not saved in the tail of the release, only
  audit rows are; the source keeps them in the saved tail directory.
- **The reseal of the sign-in provider** writes its platform-log row in a separate transaction after the reseal;
  if the process fails between the two, the row is lost (the organization's log row is in the same transaction).
- **`TakeOidcLogin` is `:one`** and returns the organization of the transaction; a callback of an organization on
  a process with the organization sign-in off is an unknown state. The separate `TakeOidcLoginOrganization` was
  dropped.
- **An advisory lock** on (organization, issuer, subject) serializes the first sign-in of a user; the second
  caller finds the first's user.
- **No foreign key on `oidc_login`** to the organization (rule L-24: the table is compatible-from 20).
- **The worker policy** on `organization_audit_event` is limited to its own organization and the action
  `organization_signin_provider.reseal`, with a column grant.
- **`--without-secrets` is removed** from the move: a destination without the secrets is a worse tenant than none,
  and the report no longer has `LeftBehind`.
- **The tenant move is removed**, not kept beside the organization move; the old verbs refuse and point to the new
  guide. A bundle of `tenant-move` is refused by name.
- **One pull request (O-1)**, as the maintainer decided; the migrations 0026 and 0027 were reviewed twice
  (identity_legacy now excludes organization users; the concurrent first sign-in is `ON CONFLICT DO NOTHING` and a
  re-read).

### Verification

`make check`, `make test-upgrade` (also `NEXT=incompatible` and `NEXT=module` builds), the chart tests with Helm 4
and 3, `test/cells`, the bridge test of `test/compose` passed. An enabled
autoscaler with no target fails the render with a message.
