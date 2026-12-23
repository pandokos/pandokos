---
id: SPRINT-15.1
title: Connections
epic: EPIC-15
release: v0.6
status: done
design: frozen 2026-12-22
---

# Sprint 15.1 — Connections

- Epic: [15 — Credential broker](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 15.1; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md) (§7, §8, §9.1, §11.3;
  decisions K-5, K-8, K-9, K-10, P-1, P-3, P-8); the requirements BRK-01, BRK-02, BRK-08, the permissions of BRK-03 and
  the audit clause of BRK-07; the items for epic 15 of
  [epic 14](../../../../docs/history/epic-14-kernel-boundary/README.md) and
  [epic 13](../../../../docs/history/epic-13-organizations/README.md), "Carried forward". "§n of the proposal" refers
  to the proposal; "§n" alone refers to this document.
- Risk class: **high** (a new store of tenant credentials; base addresses chosen by tenants, some of them inside the
  operator's network; the first module after `llm-gateway` on the contract; a migration in a module's directory)
- Decisions implemented: ADR 0007, 0033, 0034, 0038, 0066, 0075, 0082, 0088
- Decision records changed: **new ADR 0098** (connections of the credential broker: presentation schemes, the
  credential bound to its destination, access, the private mark); **amendment** of ADR 0088 (the list of modules is
  one package of the runtime shell; two additions to the kit; the contract's `Roles()`); **amendment** of ADR 0060
  (roles are declared by their owner; a new built-in name is reserved by a migration that rolls and a custom role
  that already has it is handled when the upgrade is completed, not renamed); **amendment** of the rule L-24 (ADR
  0082); the text of requirement AZ-03. Texts in plan.md, part E.

## 1. Outcome

After this sprint the binary has a second module, `credential-broker`, and a tenant can prepare everything a
brokered call will need. Nothing is called yet: the call listener is sprint 15.2.

- **Connections.** A tenant defines connections to external APIs through the administration API: a name unique in
  the tenant, a base address, how the credential is presented (an API-key header, a bearer token, a user and
  password), whether it is enabled, and which service accounts may use it.
- **Credentials.** The credential of a connection is sealed in the key domain (`credential-broker`,
  `connection-credentials`), bound to its tenant, its record and the key version. It is written, replaced and
  revoked; no operation and no runtime role of the administration returns it. Changing where or how a credential is
  sent discards it: it must be written again.
- **Who may do what.** Five permissions declared by the module (read, write, rotate, delete, use). Using a
  connection needs the permission and the connection's own list of service accounts.
- **Private addresses.** A connection reaches a private address only when it is marked private and the operator
  listed the network in the configuration. The default is none.
- **Operations as code and records.** Connections are a member of a tenant's declarative document, without
  secrets. Every change is in the tenant's audit log.
- **A tenant that leaves.** The deletion of a tenant removes its connections and credentials, and the move of an
  organization carries them, from this sprint on: neither waits for sprint 15.4, which proves and documents them.

## 2. Scope

### In scope

1. The module: `internal/modules/credentialbroker`, its entry in the ownership map, the list of modules, its linter
   rules, its migration and query directories (§5.1, §5.11).
2. Migration `0028_connections.sql` in the module's directory: three tenant-scoped tables with forced row-level
   security, grants per role, the guard that binds a credential to its destination (§5.2).
3. The domain rules: names, base address, presentation schemes, secrets, the private mark, the status (§5.3, §5.4).
4. The credential: sealing, replacement, revocation, the discard on a change of destination (§5.5).
5. Permissions and the access list of a connection (§5.6).
6. Seven operations of the administration API under the tag `connections` (§5.7), their audit (§5.8).
7. The member `connections` of a tenant's declarative document (§5.9).
8. The minimum of the lifecycle: the eraser, the three tables in the move, the gate on the upgrade (§5.10).
9. The configuration key `credential-broker.private_networks` (§5.4).
10. ADR 0098, the amendment of ADR 0088, the operations guide and the references (plan part E).

### Not in scope

- The brokered call, the opening of a credential, the cache of opened values, metrics of calls, the enforcement of
  the private networks on the dialled address (15.2).
- Expiring credentials, OAuth 2.0, the state of a failed renewal, the first event type of the module (15.3).
- The kind of the tenant export, the offline check of sealed credentials in a bundle, the oversight of an
  organization and of the platform over a tenant's connections, the end-to-end proofs and the user documentation
  (15.4).
- Limits per connection; credentials supplied by an organization or the platform; validation of a credential
  against the external API at write time (there is no generic request that proves a credential).
- Any change to `llm-gateway`, to a released migration or to the release pipeline.

## 3. Requirements claimed

The meaning is quoted from [the requirements](../../../../docs/requirements/README.md).

| ID | Meaning | Claimed here |
|---|---|---|
| BRK-01 | "A tenant defines connections to external APIs: a name unique in the tenant, the base address of the API and the presentation scheme of the credential (an API-key header, a bearer token, a user and password). The credentials are the tenant's; …" | In full (§5.2 to §5.4, §5.7) |
| BRK-02 | "The credential of a connection is written, replaced and revoked, never read back (principle 5). It is kept in the module's table, encrypted in the key domain (`credential-broker`, connection credentials), bound to its tenant, record and key version" | In full (§5.5) |
| BRK-03 | "… The call is refused unless its account holds the permission to use that connection. … Service accounts of an organization or of the platform make no brokered call" | The permission and the access list as data and rules (§5.6); the check on a call is 15.2 |
| BRK-07 | "Every change to a connection or its credential is audited (AUD-01), …" | This clause (§5.8); calls, metrics and their canaries are 15.2 |
| BRK-08 | "Connections are managed through the administration API, with permissions declared by the module, and are a declarative kind without their secrets (CAT-10)" | In full (§5.6, §5.7, §5.9) |
| BRK-09 | "A tenant's connections are part of its export (without secrets), its deletion (the credentials erased with the tenant's data key) and the move of its organization between cells" | The deletion and the carrying of the rows, as invariants (§5.10); claimed by 15.4 |
| KRN-06 | "A module is plugged in through one contract … so that adding a module changes none of them. …" | What a second module needed changed is recorded (§5.11); claimed by 15.4 |
| VLT-14 | "Secrets never appear in logs, traces, metrics, error messages, events or diagnostics. Automated tests plant canary secrets and search every output for them" | For every output of this sprint (T-1680) |
| AZ-02, AZ-04, TEN-08 | Distinct permissions; nobody grants what they do not hold; another tenant's resource answers as one that does not exist | For the new operations (§5.6, §6) |

## 4. Repository layout

```text
internal/composition/                     NEW (runtime shell): the list of modules of the binary
internal/modules/credentialbroker/        NEW (module credential-broker)
  doc.go  module.go  lifecycle.go         Name, tables, key domain, New, Register; the eraser and the move tables
  connection/                             the domain rules, no database: schemes, base address, secrets, status
  cbadmin/                                the handlers of the seven operations, over the kit
  cbdeclare/                              the member `connections` of a tenant's document
  perm/                                   the five permissions
  migrations/  sql/0028_connections.sql  migrations.sum  migrations.go  sql/README.md
  queries/     sql/connections.sql  + generated
api/openapi/admin.v1.yaml                 tag `connections` (owner credential-broker), 7 operations, 7 schemas
internal/config/                          the key credential-broker.private_networks; '-' in a key becomes '_' in its variable
internal/kernel/admin/grant.go            Base.GuardGrant (the rule against escalation, for a module)
internal/kernel/store/                    DB.UpgradeCompleted(ctx, version) and its statement
cmd/pandokos/modules.go                   takes the list from internal/composition
test/probe/sql/0028_probe.sql             -> 0029_probe.sql
test/isolation/spec.go, test/apitest/     the three tables; the broker's part, calls and matrix
docs/adr/0098-…md, docs/operations/connections.md, the references and docs/architecture/ownership.yaml
```

## 5. Architecture

### 5.1 The module

`credentialbroker.New(o Options) module.Module` implements the contract of `internal/kernel/module/module.go`
unchanged. `Name()` is `credential-broker`; `Tables()` is `connection`, `connection_credential`,
`connection_service_account`; `Permissions()` is `perm.All()`; `Migrations()` is its embedded directory;
`EventTypes()` and `ExportKinds()` are empty in this sprint; `Sections()` is `cbdeclare.Sections()`;
`Lifecycle()` has `Erase` and `Move` (§5.10) and no `Convert`.

```go
// Options are what the module takes from the process: plain values, never a configuration.
type Options struct {
	// PrivateNetworks are credential-broker.private_networks: the networks a private connection may reach.
	PrivateNetworks []netip.Prefix
}
```

`Register` does nothing without the admin role. With it, it builds a `vault.Sealer` in the module's domain
(`vault.NewDomain("credential-broker", "connection-credentials")`, whose label is
`pandokos/credential-broker/v1/connection-credentials`, `internal/kernel/vault/domain.go:52`) and registers
`cbadmin.New(cbadmin.Options{Base, Sealer, PrivateNetworks}).Part()`. It starts no job and opens no listener. The
module never holds an unsealer in this sprint: nothing of the administration opens a credential.

### 5.2 Data model

Three tables, all tenant-scoped, with `tenant_id` in the primary key, the foreign key to `tenant`, forced
row-level security with the one policy `tenant_isolation`, and the statement trigger `tenant_open` that refuses an
insert for a tenant being deleted. The full SQL is in plan part C2.

| Table | Holds | Notes |
|---|---|---|
| `connection` | `id`, `name` (unique in the tenant, immutable), `description`, `base_url` (canonical), `private`, `scheme`, `header_name`, `username`, `enabled`, `use_all`, timestamps | No secret and no ciphertext: every statement that reads a connection for an export, a list or a document reads this table and cannot leak one |
| `connection_credential` | `id` (the record the sealed value is bound to, new at every write), `connection_id` (unique: one credential per connection, deleted with it), `key_version`, `sealed`, `fingerprint`, `hint`, `created_at` | Never updated: a replacement deletes the row and inserts another, so that an old ciphertext put back does not open under the new record |
| `connection_service_account` | `connection_id`, `service_account_id` | The access list; both foreign keys cascade |

Grants (the matrix of `test/isolation/spec.go`):

| Role | `connection` | `connection_credential` | `connection_service_account` |
|---|---|---|---|
| `pandokos_admin` | select; insert and update of the listed columns; delete | select of every column **but `sealed`**; insert; delete | select, insert, delete |
| `pandokos_gateway` | select | select | select |
| `pandokos_worker` | select, delete (the eraser) | none | none |

The gateway role's grants are given now, so that 15.2 needs no migration for them; no code uses them in this
sprint. The worker never reads a sealed value: the cascade removes the credentials of the connections it deletes.

**Concurrency.** The repository has no version column and no `If-Match` on the administration API: a write locks
the row it changes (`SELECT … FOR UPDATE`) in its transaction, and `PATCH` changes the members that are present.
Connections do the same: every write of a connection, of its credential and of its access list first locks the
`connection` row.

**The guard.** A trigger on `connection` refuses an update of `base_url`, `private`, `scheme`, `header_name` or
`username` while a row of `connection_credential` exists for it (constraint name `connection_credential_bound`), and
any change of `name`. The handler deletes the credential first, in the same transaction (§5.5); the trigger makes
the rule the database's and not a convention of one handler. A second trigger, before the insert on
`connection_credential`, locks the connection (`FOR NO KEY UPDATE`): a change of destination waits for the insert and
then sees the credential, and an insert that waited for such a change is refused (`serialization_failure`). The two
never both commit.

### 5.3 Presentation schemes

The list is closed. A scheme says where the one sealed value goes in the outgoing request (15.2 injects it).

| `scheme.type` | Other members | The sealed value (`secret`) | Presented as (15.2) |
|---|---|---|---|
| `api_key_header` | `header_name` (required) | the whole header value | `<header_name>: <secret>` |
| `bearer` | none | the token | `Authorization: Bearer <secret>` |
| `basic` | `username` (required, not a secret) | the password | `Authorization: Basic base64(username:secret)` |

No scheme puts a credential in the query string or in the body.

- **`header_name`**: `^[a-z0-9][a-z0-9-]{0,63}$` after lower-casing (stored in lower case). Refused: `host`,
  `content-length`, `content-type`, `content-encoding`, `transfer-encoding`, `connection`, `keep-alive`, `te`,
  `trailer`, `upgrade`, `expect`, `cookie`, `set-cookie`, `forwarded`, `via`, and every name that starts with
  `proxy-`, `sec-`, `x-forwarded-` or `x-pandokos-`. `authorization` is allowed: APIs that want
  `Authorization: Token …` or another word than `Bearer` use this scheme with the whole value as the secret.
- **`username`**: 1 to 255 characters, no colon, no control character.
- **`secret`**: 1 to 8192 bytes. For `api_key_header` and `bearer`: bytes `0x20` to `0x7E` only, no space at either
  end (no carriage return or line feed can reach a header). For `basic`: valid UTF-8, no control character.
  A message names the member and the rule, never the value.
- A member that does not belong to the scheme (`username` with `bearer`) is refused, not ignored.

### 5.4 The base address and the private mark

**Canonical form.** `https://host[:port][/path]`: scheme and host in lower case, no trailing slash, at most 2048
characters, printable ASCII only (an internationalized name is given in its ASCII form). Refused: user
information, a query, a fragment, an empty host, a path segment `.` or `..`, a path character outside
`A-Z a-z 0-9 . _ ~ -` and `/` (no percent-encoding: 15.2 appends the caller's path to this prefix and must not
meet an encoded separator). The host is an address literal or a name of labels, none empty (so no trailing dot) or
with a hyphen at either end, whose last label is neither all digits nor starts with `0x`: resolvers read `127.1`,
`0x7f.1`, `2130706433` or `010.0.0.1` as addresses, which the rules of the mark would not see. `http` is accepted only with `private: true`, as for an endpoint of the catalogue
(`internal/modules/llmgateway/catalog/names.go:114-121`). Names are not resolved at write time. An error never
quotes the address.

**The private mark.** For provider endpoints the mark is set by a platform administrator, who is the operator's
delegate (`endpoints.go` writes in platform scope). A connection is written by a tenant, so the mark alone would
let a tenant administrator reach the operator's network. The operator therefore states which networks private
connections may reach:

| Key | Variable | Type | Default | Scope |
|---|---|---|---|---|
| `credential-broker.private_networks` | `PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS` | list of CIDR prefixes | empty | installation |

Rules at write time (`connection.CheckAddress`, on the address literal when the host is one, with the kernel's
table `egress.Classify`):

1. A forbidden address (metadata services, multicast, unspecified: `egress.AddrForbidden`) is always refused.
2. `private: false` with a literal of the private class is refused.
3. `private: true` is refused when the list is empty ("private connections are not enabled in this installation").
4. `private: true` with a literal outside every listed network is refused.
5. A host name is accepted in both cases: the address that is dialled is checked by 15.2.

What 15.2 enforces on the dialled address (recorded here because it fixes the meaning of the mark): a connection
that is not private reaches public addresses only, through the public transport and the operator's proxy; a private
one reaches only addresses inside the listed networks, forbidden addresses never. The list is read at each check,
so that narrowing it takes effect on connections already stored.

### 5.5 The credential

- **Write and replace** (`PUT …/credential`). The handler validates the secret for the connection's scheme, takes
  a new record identifier, seals with `Sealer.Seal(ctx, tx, tenant, recordID, secret)`
  (`internal/kernel/vault/sealer.go:159`; the associated data are the domain's label, the tenant, the record and
  the key version, `envelope.go:47`), deletes the row of the connection if there is one and inserts the new one, in
  one transaction of the tenant. The first sealed value of a tenant creates its data key; that is audited with
  `admin.RecordDataKey`.
- **Never read back.** The administration role has no privilege on the column `sealed`; the API shows the
  fingerprint (the keyed hash of the domain's fingerprint subkey), the hint (the last four characters of a secret
  of sixteen or more) and when it was written.
- **Revoke** (`DELETE …/credential`): the row is deleted. The history is the audit log.
- **A change of destination discards it.** A person who may edit a connection must not be able to send a stored
  credential to an address of their choosing. An update that changes `base_url`, `private` or the scheme (its type,
  `header_name` or `username`), compared in canonical form, deletes the credential in the same transaction; the
  answer shows no credential and the audit record says `credential_discarded: true`. Whoever redirects a connection
  has to supply the credential, which is exactly what they do not have. The scheme's members are part of the rule
  so that it has no case to argue about.
- **Fingerprints** of different schemes are comparable (one subkey per tenant and domain). That shows an auditor
  that two connections hold the same secret, as for provider credentials.

### 5.6 Permissions and access

Declared by `perm` with owner `credential-broker`, scope tenant, ranks 1120 to 1160 (the catalogue ends at 1110):

| Permission | Allows | Built-in roles besides `owner`, `tenant-admin` (all) and `read-only` (reads) |
|---|---|---|
| `connection:read` | Reading and listing connections, with the metadata of their credentials | `credential-manager`, `auditor`, `developer` |
| `connection:write` | Creating and changing a connection; enabling and disabling it | `credential-manager` |
| `connection:rotate` | Writing and replacing the credential of a connection | `credential-manager` |
| `connection:delete` | Revoking the credential of a connection; deleting a connection | `credential-manager` |
| `connection:use` | Calling an external API through a connection that admits the account | `connection-user` |

Read, write, rotate, delete and use are distinct (AZ-02), with the same split as provider credentials. No
organization or platform role holds any of them: `authz.Decide` already denies a tenant permission to an
organization or platform principal (`authz.go`, "An organization holds no permission of a tenant").

**Using a connection takes two things**, both checked by 15.2:

1. the account holds `connection:use` (`authz.Decide`: the kind of principal, the tenant's state, the scopes of the
   key in use all apply, with no code of the module);
2. the connection admits it: `access.all` is true, or the account is one of `access.service_accounts`.

A new connection admits nobody (`all: false`, an empty list): the default is deny. The list names service accounts
only: not roles, not groups, not people. "This account may use this connection" is its name in the list; "every
program of the tenant that holds the permission may use it" is `all: true`.

**The role of use.** A service account is opened in the kernel; what enables it on a module is a role that carries
the permissions to use that module. `inference` uses `llm-gateway`; the broker brings **`connection-user`**, a
built-in tenant role for programs (a person cannot hold it, as `inference`), which holds `connection:use` and
nothing else. `inference` holds what it held in v0.5: the upgrade gives nothing to any existing account. A custom
role may hold `connection:use` too, as any tenant permission.

**Roles are declared by their owner.** The maintainer's principle: the logic of roles and permissions is the
kernel's; the data of a module, permissions and roles, live in the module. Until now the thirteen roles were one
literal list of the kernel (`internal/kernel/authz/roles.go:128-152`) with a table of their scopes
(`authz.go:226-240`). From this sprint:

```go
// RoleDecl is a built-in role as its owner declares it. What the role holds is not written here: it holds the
// permissions that name it (Permission.Roles), those in Also, and identity:read when a person can hold it.
type RoleDecl struct {
	Name        string
	Scope       Scope
	Members     bool     // a person can hold it
	Description string
	Order       int      // position in Roles(); unique in the binary
	Also        []string // permissions of the kernel the role holds besides those that name it
}

// DeclareRoles adds the roles of an owner, "kernel" or the name of a module, from the init function of the
// package that declares its permissions. It panics when the roles were already read, or a name or an order is
// declared twice.
func DeclareRoles(owner string, rs ...RoleDecl)

// RolesOf returns the built-in roles an owner declared, in order.
func RolesOf(owner string) []Role
```

| Owner | Roles (order) |
|---|---|
| kernel | `owner` 10, `tenant-admin` 20, `credential-manager` 30, `auditor` 50, `developer` 60, `read-only` 80, `platform-admin` 90, `platform-auditor` 100, `organization-admin` 110, `organization-auditor` 120, `organization-billing` 130 |
| `llm-gateway` | `usage-viewer` 40 (`Also: event:read`), `inference` 70 |
| `credential-broker` | `connection-user` 140 |

- **Order.** `Roles()` sorts by `Order`. The numbers above are the positions of v0.5, so the list, the golden
  and `listRoles` are byte for byte those of v0.5 with one line more at the end (KRN-10). `Role` gains `Owner`.
- **The logic stays in the kernel**: the roles that derive what they hold from scope and name (`owner`,
  `tenant-admin`, `read-only`, `platform-admin`, `organization-admin`, `organization-auditor`, all the kernel's),
  `identity:read` for a role a person can hold (the rule the golden already follows: every named role with
  `Members` has it, `inference` and `organization-billing` do not), the lookup, the scope of a role (read from
  the declarations, the table of `authz.go` goes), `CanGrant`, the golden.
- **Who may name whom.** A permission names, in `Roles`, a role of the kernel or a role of its own owner. A
  module's role takes a permission of the kernel by listing it in `Also`: `usage-viewer` holds the kernel's
  `event:read` that way, and the kernel's declaration of `event:read` no longer names it. So the kernel's code
  names no role of a module, and a module's role never carries another module's permission. The two roles that
  move hold exactly what they held: `usage-viewer` = `event:read`, `identity:read`, `limit:read`, `model:read`,
  `price_list:read`, `usage:read`; `inference` = `credential:use`, `model:invoke`.
- **The roles that cross owners stay the kernel's.** `credential-manager` (provider credentials of the gateway,
  connections of the broker), `developer` (the kernel's virtual keys, the gateway's models and usage) and `auditor`
  are roles of a person's job over the whole tenant: each module adds its permissions to them by naming them, which
  is the direction the import rule allows. Their descriptions are returned by `listRoles`, so they are visible:
  `developer` keeps "Issues virtual keys and calls models" (true, and a change gains nothing);
  `credential-manager` becomes "Manages the credentials of the tenant", because the text of v0.5 ("the provider
  credentials") would be false by omission once the role manages connections. It is the one visible text that
  changes, and it is in the release notes.
- **When it is checked.** Declarations only record: packages initialize in an order the kernel does not control
  (the kernel's `event:read` is declared before the gateway declares anything), so no reference between a
  permission and a role is checked in `init`. The first read of the catalogue or of the roles (today
  `sync.OnceValue(buildRoles)` and `readDone`) builds both once and panics on: a permission that names a role
  nobody declared, of another scope, derived, or of another module; an `Also` that is not a permission of the
  kernel of the role's scope; a module's role that is not of scope tenant or has a reserved prefix. Nothing reads
  them during `init` (a repository test holds it), and `module.Check`, which every start and every tool runs, reads
  them first.
- **The contract** gains `Roles() []authz.Role`, "what it declared", beside `Permissions()`, and `module.Check`
  holds both directions as it does for permissions: every role a module returns is in `authz.Roles()` under its
  name, and every role of an owner that is not the kernel belongs to a module of the list that returns it.
- Everything that asks `authz.RoleByName` or `authz.Roles` takes the roles with no change: the assignment to a
  service account and its refusal for a member, `CanGrant`, the reserved names of custom roles, `listRoles`, the
  permissions reference, the roles a declarative document may name, the bootstrap configuration. The constants
  `authz.RoleInference` and `authz.RoleUsageViewer` go; `perm.RoleInference`, `perm.RoleUsageViewer` of
  `llmgateway/perm` and `perm.RoleUser` of `credentialbroker/perm` replace them.
- A binary without a module has no role of that module: a kernel test that needs `inference` links the gateway's
  `perm`, as the kernel's tests of the catalogue already do (`internal/kernel/authz/authz_test.go:14-15`).

**A custom role already named `connection-user`.** ADR 0060 asks a new built-in role for a migration that renames
a colliding custom role in each tenant. In a release that rolls, a rename and an update of rows are refused by
L-24 (`test/isolation/lint.go:1027-1034`), rightly: assignments hold the name. So the name is closed to new rows
by the database and an existing row is handled where the rolling window ends:

1. **Kernel migration `0029_role_names.sql`** (`compatible-from 27`; a kernel file above a module's in the same
   release, as 0026 above 0024 and 0025): `tenant_role_name_not_builtin` is replaced, in one statement, by the same
   check with `connection-user` added to its list, `NOT VALID`. From then on no binary creates the role, and a
   process of v0.5 answers the refusal as it answers the names it knows (`admin/roles.go:73` maps the constraint to
   `invalid_request` on `name`, in v0.5 too). `NOT VALID` because a row that exists must not fail the upgrade.
   L-24 gains its third amendment: replacing a check of reserved names `col NOT IN (…)` by one whose list holds
   every old value, `NOT VALID`, in one statement, is allowed for the constraints named in the lint
   (`tenant_role_name_not_builtin`): those whose violation an older binary reports as a client error.
   The probe's migration becomes 0030. The list of the check is data of the shared history and names roles of
   modules since v0.2 (`inference`, `usage-viewer`); it stays a residue (§11).
2. A process of v0.6 also refuses the name in code (`reservedRoleName`, `admin/roles.go:84`).
3. `pandokos upgrade complete` refuses to record the completion while a tenant has a custom role with the name of
   a built-in role, and names each tenant and role; `pandokos upgrade status` lists them. The tenant replaces the
   role (a new one with another name, the assignments moved, the old one deleted: the name of a role never
   changes); until then that row cannot be updated (the check applies to every write), only deleted.
4. While a tenant has such a row, active or not, a process of v0.6 refuses to assign the built-in name to anybody
   in that tenant (`invalid_request` on `roles`, the message says that the custom role must be replaced first), and
   the rule against escalation counts, for an account that already holds the name, the permissions of the active
   custom row and of the built-in role: whoever takes the role away, or issues a key for the account, holds both.
   Until the completion nothing can be done with `connection:use`: no connection exists, because `createConnection`
   waits for the same completion (§5.10). In that window an account that holds the colliding custom role keeps that
   role's permissions (`queries/sql/roles.sql:70-80`) and also reads as holding `connection:use`, which admits to
   nothing.
5. A process of v0.5 that meets the name on a service account ignores it: it is neither a built-in role of its
   list nor a custom role, so it adds no permission and the account works with its other roles. Its
   administration lists the name and refuses a request that assigns it (`grant.go:52`).

**The rule against escalation.** `connection:use` reaches an account only through a role, and assigning a role is
already under `CanGrant`. Admitting an account to a connection extends what it can do, so it is treated as a grant:
a request that changes `access` to something else than "nobody" needs the caller to hold `connection:use`
(`admin.Base.GuardGrant`), otherwise `403 escalation_refused` before anything is written. A `credential-manager`
keeps custody of credentials and cannot decide who uses them; an administrator can.

### 5.7 Administration API

Tag `connections`, `x-pandokos-owner: credential-broker`. `{connection}` is the name.

| Operation | Method and path | Permission | Notes |
|---|---|---|---|
| `listConnections` | `GET /v1/tenants/{tenant}/connections` | `connection:read` | `limit`, `cursor`, `sort` (`NamedSort`), `status` |
| `createConnection` | `POST /v1/tenants/{tenant}/connections` | `connection:write` | `Idempotency-Key`; `201`; never carries a secret |
| `getConnection` | `GET …/connections/{connection}` | `connection:read` | |
| `updateConnection` | `PATCH …/connections/{connection}` | `connection:write` | members present change; `scheme` and `access` are replaced whole |
| `deleteConnection` | `DELETE …/connections/{connection}` | `connection:delete` | `200` with the connection as it was |
| `writeConnectionCredential` | `PUT …/connections/{connection}/credential` | `connection:rotate` | body `{"secret": "…"}`; `200` with the connection |
| `revokeConnectionCredential` | `DELETE …/connections/{connection}/credential` | `connection:delete` | `200` with the connection |

The representation (the schema `Connection`; content in plan part C4): `id`, `name`, `description`, `base_url`,
`private`, `enabled`, `scheme {type, header_name?, username?}`, `access {all, service_accounts[]}` (names, sorted),
`credential {fingerprint, hint, key_version, written_at}` (absent when none), `status`, `created_at`, `updated_at`.

`status` is computed, and is what a consumer reads to know whether a connection is usable: `disabled` when
`enabled` is false, else `no_credential` when none is stored, else `ready`. 15.3 adds values; a client treats an
unknown value as not usable.

Errors, all with existing problem codes:

| Case | Answer |
|---|---|
| A member breaks a rule of §5.3 or §5.4; `access` names an unknown service account, or has `all: true` with names | `400 invalid_request` with the fields |
| The tenant, or the connection, is another tenant's or does not exist | `404 not_found`, the same body |
| The name is taken | `409 conflict` |
| Revoking when no credential is stored | `409 invalid_state` |
| Setting `access` without holding `connection:use` | `403 escalation_refused` |
| Creating a connection before the upgrade to schema 28 is declared complete (§5.10) | `409 upgrade_pending` |
| The key-encryption key cannot be used | `503 unavailable` (`vault.ErrUnavailable`), nothing stored |
| A suspended tenant, a tenant being deleted | as every tenant resource, reads included (`403 tenant_suspended`; the refusal of a closed tenant) |

The role `connection-user` needs no operation and no change of a schema: `listRoles` returns it after the roles of
v0.5, and `createServiceAccount`, `updateServiceAccount` and the roles of a subject mapping accept its name as they
accept any built-in tenant role (role names are strings in the document, not an enumeration).

### 5.8 Audit and events

One row of the tenant's log per change, in the transaction of the change; a request that changes nothing writes
none. Resource type `connection`, resource identifier the connection's ID.

| Action | Detail |
|---|---|
| `connection.create` | name, base_url, private, enabled, scheme (type, header_name, username), access |
| `connection.update` | name; each changed member as old and new (`admin.Change`); `credential_discarded` when true |
| `connection.delete` | name, base_url, whether a credential was stored |
| `connection_credential.write` | name, fingerprint, hint, key_version, `replaced` |
| `connection_credential.revoke` | name, fingerprint |

No detail holds a secret: fingerprint and hint are what the API shows. **No event type** in this sprint: changes of
configuration are in the audit log, as for provider credentials; the first fact a tenant's systems must react to is
a failed renewal (15.3).

### 5.9 Declarative member

`connections` in a tenant document (`declare.KindTenant`), section order 110 and plan step 110, after the kernel's
service accounts, which the access lists name. An entry has the members of `ConnectionCreate`; a secret has no
place in it, and an unknown member is refused as in every section. A member left out leaves what the connection has; a
description stated empty clears it. An entry whose `base_url` is `http` states `private: true`.

- **Export**: every connection, sorted by name; the second result lists, per connection that has one,
  `connection <name>: credential` as left out.
- **Plan**: a missing connection is created; a differing one is updated; one that is not in the document is
  reported (`not in document`) and never deleted, as for service accounts. An update that would discard a stored
  credential is a **conflict** line and makes no call: a plan never proposes an update that discards a stored
  credential. The plan decides on what it read, so a credential written after the plan was read is discarded by the
  update, and the audit record says `credential_discarded`. This is accepted; a precondition checked by the server may
  be considered in 15.3.
- It works through the generated client only, as every section does.

### 5.10 Lifecycle: the minimum now

- **Deletion.** `Lifecycle().Erase` deletes the connections of the tenant of the session (worker pool; the cascade
  removes credentials and access lists) and returns 0. The deleter calls it in every step after the deletion has
  begun (`internal/kernel/lifecycle/deleter.go`, `erase`), so the credentials are gone before the data key is. The
  access rows of a deleted service account go with it by their foreign key, also when the shared history deletes it.
- **Move.** `Lifecycle().Move` has the three tables as records, orders 62, 64 and 66 (after `tenant_data_key` 20
  and `service_account` 30, around `provider_credential` 60). Without them T-1593
  (`internal/kernel/move/inventory134_db_test.go:109`) fails, and classing them "excluded" would lose data in a
  move. The rows travel verbatim; the sealed values open at the destination because the data key travels.
- **The gate.** A worker of v0.5 does not know this eraser: a tenant with connections deleted while such a worker
  runs would keep its rows. So `createConnection`, the only way a row of the module comes to exist, answers
  `409 upgrade_pending` until the operator declared complete an upgrade to schema 28 or later
  (`pandokos upgrade complete`; a schema created from nothing is complete at once,
  `cmd/pandokos/migrate.go:114-123`). The answer true is kept for the life of the process. This is the mechanism
  sprint 13.2 uses for organization users.
- **Rolling.** The migration is additive and declares `compatible-from 27`, the schema of the pinned previous
  release (`test/upgrade/PREVIOUS`, v0.5.0): the upgrade rolls.

### 5.11 What the second module changed in the kernel and the shell

1. **`internal/composition`** (runtime shell): `Modules(Options) []module.Module` and `Declared()` (zero options).
   Today the list is written in `cmd/pandokos/modules.go:25`, `internal/apigen/exportschema.go:27`,
   `internal/permdoc/main.go:170` and about fifteen test files. From now on it is written once; a site that means
   "the list of the binary" asks the package, a site that means "the gateway alone" stays.
2. **`admin.Base.GuardGrant`**: the rule against escalation with its log line and counter, today the unexported
   `guardGrant` of the kernel's server (`internal/kernel/admin/grant.go:55`).
3. **`store.DB.UpgradeCompleted(ctx, version)`**: whether an upgrade to that schema or later was declared complete;
   `IdentityComplete` is the same question for 22.
4. **`config`**: the first key of a module's own section; a hyphen in a key is an underscore in its variable
   (`envName`, `internal/config/keys.go:90`).
5. **`test/probe`**: its migration takes the next number (0029; 0030 once part C7 adds the kernel's 0029), and its lists are built on
   the binary's list.
6. **Roles declared by their owner** (§5.6): `authz.DeclareRoles`, `RolesOf`, `Role.Owner`; the contract's tenth
   method `Roles()` and its rule in `module.Check`; `inference` and `usage-viewer` move to the gateway's `perm`.
7. **A kernel migration, 0029**, for the reserved name, with an amendment of L-24; the check of colliding custom
   roles in `pandokos upgrade` (§5.6).

Nothing else: the contract's other nine methods, the kit, the generator (one server interface per owner already), the
migration merge, the deleter and the move take the module as they are.

## 6. Isolation, permissions, security

- Three tables in the isolation harness, with fixtures and the grant matrix; lint rules L-01 to L-26 without a
  finding.
- Every operation declares a permission and is in the cross-tenant test and the role matrix; an organization key
  and a platform key get nothing from any of them.
- The secret of a request is a `secret.Secret` from the moment the body is decoded; the module calls `Reveal`
  in one function only, the check of a secret's bytes (`connection.CheckSecret`; `secret.Secret` has no other
  accessor, `internal/kernel/secret/secret.go:27`), and a repository test holds it; the idempotency record of `createConnection` holds no secret because the
  operation has none.
- A stored credential cannot be redirected: by the API (§5.5), by the database (§5.2, the guard), or by putting an
  old ciphertext back (a new record at every write).
- The private mark is bounded by the operator's list; with the default nobody reaches a private address.
- Canaries for every scheme on every output of the sprint (T-1680).

## 7. Test infrastructure and CI

- `apitest` composes the broker's part beside the gateway's (`WithBroker`), knows `{connection}` in `Params` and
  the seven operations in `CallFor` and in the matrix.
- `dbtest` makes its default database from the binary's list; the tests that add the probe use
  `probe.List(Options)`.
- No new CI job, no new container, no new dependency. `make test-upgrade` runs v0.5.0 on schema 28.
- `make generate` gains the module's query directory (`sqlc.yaml`, `GENERATED`).

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | The module is `internal/modules/credentialbroker` with the packages of §4; the contract's interface does not change |
| D-2 | The list of modules lives in `internal/composition`; `New` of a module is called by that package only in non-test code (T-R138 amended) |
| D-3 | Three tables; the credential is its own row with its own record identifier, new at every write; `connection` holds no ciphertext |
| D-4 | The administration role cannot read `sealed`; the worker has no privilege on `connection_credential`; the gateway role's read grants are given now |
| D-5 | No version column and no `If-Match`: a write locks the `connection` row, as the repository does |
| D-6 | The closed list of schemes is `api_key_header`, `bearer`, `basic`; one sealed value per connection; `username` and `header_name` are plain members |
| D-7 | The forbidden header names and the byte rule of a secret are those of §5.3; `authorization` is allowed as a header name |
| D-8 | The base address is canonical as §5.4; `https` always, `http` only when private; the broker has its own validator and `llm-gateway` is not touched |
| D-9 | The private mark is set by whoever may write the connection and is bounded by `credential-broker.private_networks`, empty by default; forbidden addresses are never reachable |
| D-10 | A change of `base_url`, `private` or the scheme discards the credential; the database refuses the change while a credential exists |
| D-11 | Five permissions (read, write, rotate, delete, use), ranks 1120 to 1160; roles as §5.6. **Amended 2026-12-22 (O-2):** `connection:use` is held by the new built-in role `connection-user`, not by `inference` |
| D-12 | Using a connection needs `connection:use` **and** the connection's access (`all`, or the account listed); a new connection admits nobody |
| D-13 | Setting `access` needs the caller to hold `connection:use`; the kit exports `GuardGrant` |
| D-14 | Seven operations; a connection is addressed by its name, which is immutable; only `createConnection` takes an idempotency key and it carries no secret |
| D-15 | No new problem code |
| D-16 | Five audit actions; no event type in this sprint |
| D-17 | `connections` is a member of the tenant document, order and step 110; it never deletes, and a plan never proposes an update that discards a stored credential (one written after the plan was read is discarded by the update and audited, §5.9) |
| D-18 | The eraser and the three move tables are in this sprint; the export kind and the offline check of a bundle's secrets are 15.4 |
| D-19 | `createConnection` waits for the completion of the upgrade to schema 28; `store.DB.UpgradeCompleted` |
| D-20 | Migration 0028 in the module's directory, `compatible-from 27`; the probe's migration becomes 0029 (0030 with D-29) |
| D-21 | The configuration section of a module is its name in kebab case (KRN-02) |
| D-22 | No switch that turns the module off: its tables and routes exist in every installation; the call listener's switch is 15.2's |
| D-23 | Roles are declared by their owner with `authz.DeclareRoles` at `init`, with an explicit order that is the position of v0.5; the kernel keeps the logic and declares its eleven; references are checked at the first read, not in `init` |
| D-24 | `connection-user`: the broker's, tenant, not for people, order 140, holds `connection:use` only |
| D-25 | `inference` and `usage-viewer` are declared by `llm-gateway`, unchanged in name, order, content and description; `usage-viewer` takes the kernel's `event:read` through `Also` |
| D-26 | `credential-manager`, `developer` and `auditor` stay the kernel's: they cross owners. The description of `credential-manager` becomes "Manages the credentials of the tenant"; no other visible text changes |
| D-27 | A permission names a role of the kernel or of its own owner; a module's role takes a kernel permission through `Also`; no kernel code names a module's role |
| D-28 | The contract gains `Roles()`; `module.Check` verifies it in both directions |
| D-29 | Kernel migration 0029 adds `connection-user` to the reserved names, `NOT VALID`, with an amendment of L-24; a custom role that already has the name blocks `pandokos upgrade complete` until replaced; no rename by migration |
| D-30 | The access list of a connection names service accounts only, plus `all`; no role and no group (groups in the authorization model are issue 188) |

## 9. Tests

IDs continue after T-1644 and T-R151. "unit" needs nothing; "db" = PostgreSQL; "api" = administration API with
database; "repo" = reads the tree.

### New tests

| ID | Kind | What it proves |
|---|---|---|
| T-1645 | unit | Name and description rules of a connection; the name pattern is the document's `Name` |
| T-1646 | unit | Base address: the table of §5.4 (accepted forms and their canonical form; each refusal); canonical form is idempotent; no error quotes the input |
| T-1647 | unit | `CheckAddress`: the five rules of §5.4 over literals of each class (IPv4, IPv6, mapped, NAT64) and host names, with an empty and a non-empty list |
| T-1648 | unit | Schemes: the closed list; `header_name` pattern, lower-casing and every forbidden name and prefix; `username` rules; a member of another scheme is refused |
| T-1649 | unit | Secrets per scheme: length bounds, control characters, CR and LF, bytes outside `0x20`–`0x7E` for header schemes, UTF-8 for `basic`, spaces at the ends; a message never holds the value (canary) |
| T-1650 | unit | `Status`: `disabled`, `no_credential`, `ready`, in that precedence |
| T-1651 | unit | Fuzz targets `FuzzCanonicalBaseURL` (an accepted input canonicalizes to a fixed point with no user information, query or fragment) and `FuzzHeaderName` (an accepted name is never forbidden in another case); seeds run as tests |
| T-1652 | unit | Configuration: `credential-broker.private_networks` loads from the file and from `PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS`; an entry that is not a prefix is refused naming the key; default empty; scope installation; every existing key keeps its variable name |
| T-1653 | unit | Permissions: five, owner `credential-broker`, scope tenant, ranks; the roles of §5.6 exactly (role golden); `Decide(connection:*)` denies an organization key, a platform key and a platform user |
| T-1654 | unit | `module.Check` accepts the binary's list; `composition.Declared()` is `llm-gateway`, `credential-broker` in this order; the module's declarations (name, tables sorted, no event type, no export kind, one section, eraser and move part with owner) |
| T-1655 | unit | Migrations: the merged list of the binary ends at 28 without a gap, with the probe at 29; `0028` declares `compatible-from 27`; L-24 has no finding; `migrations.sum` is current |
| T-1656 | db | Schema lint (L-01 to L-26) has no finding with the three tables in the spec; their grants are the matrix of §5.2 |
| T-1657 | db | Isolation: for each table and each runtime role, unfiltered statements see and change only the rows of the session's tenant (the harness, by fixture) |
| T-1658 | db | Column privileges: the admin role cannot select `sealed` and cannot update `connection_credential`; the worker cannot read `connection_credential`; the gateway role writes none of the three |
| T-1659 | db | Constraints: name unique per tenant; scheme and its members; `http` only private; base address shape; one credential per connection; the cascades from `connection` and from `service_account` |
| T-1660 | db | The guard: each of the five members cannot change while a credential exists (constraint `connection_credential_bound`) and can without; `name` never; `description`, `enabled`, `use_all` change with a credential |
| T-1661 | db | `tenant_open`: an insert in each table for a closed tenant is refused |
| T-1662 | db | Key domain: the labels are `pandokos/credential-broker/v1/connection-credentials` with `/encryption` and `/fingerprint` (golden); a value sealed in it opens in it and not in `llm-gateway`'s domain nor the kernel's webhook domain, and theirs do not open in it; nor under another tenant, another record, another key version |
| T-1663 | db | `store.DB.UpgradeCompleted`: false before, true after a completion at that version or a later one, for the three roles |
| T-1664 | api | Create, get, list: canonical members in the answer, defaults (`enabled`, `access` nobody, `status: no_credential`), pagination and both sorts, the `status` filter; `409` for a taken name; the same name in two tenants |
| T-1665 | api | Idempotency of `createConnection`: a replay answers the first response; the same key with another body is `422 idempotency_key_reused` |
| T-1666 | api | Every refusal of §5.3 and §5.4 through the API is `400` with its field and writes nothing (table of bodies), for create and update |
| T-1667 | api | Update: `description`, `enabled` and `access` change without touching the credential; an update that changes nothing writes no audit row; `name` is not a member |
| T-1668 | api | Credential: write (fingerprint, hint, `written_at`, `status: ready`), replace (new record, new fingerprint, one row), revoke (`no_credential`), revoke again `409 invalid_state`; no answer of any operation holds the secret |
| T-1669 | api | Discard: for each of `base_url`, `private`, `scheme.type`, `header_name`, `username`, a change removes the credential row and says so in the answer and the audit; the same value in another spelling (case of the host, of the header) removes nothing |
| T-1670 | api | Private mark: refused with an empty list; with a list, a host name is accepted, a literal inside is accepted, a literal outside and a forbidden literal are refused; `http` needs it |
| T-1671 | api | Access: names resolve to service accounts of the tenant; an unknown name, `all: true` with names and a repeated name (`uniqueItems`) are `400`; deleting a service account removes it from the list; another tenant's account name is unknown |
| T-1672 | api | Escalation: a `credential-manager` creates and edits a connection, and is `403 escalation_refused` on any `access` other than nobody, with nothing written and no audit row; an administrator succeeds |
| T-1673 | api | Role matrix: each of the seven operations against every built-in role and against a key limited by scopes |
| T-1674 | api | Cross-tenant: every operation with another tenant in the path, and with the name of another tenant's connection, answers the `404` of a missing one; organization and platform keys reach no connection |
| T-1675 | api | Tenant state: writes are refused for a suspended tenant and for one being deleted; reads of a suspended tenant are refused too (`403 tenant_suspended`), as for every tenant resource |
| T-1676 | api | The gate: `createConnection` is `409 upgrade_pending` and writes nothing until the completion; after it, and after a later one, it works; the other operations answer `404` meanwhile |
| T-1677 | api | Audit: each change writes exactly one row with the action and detail of §5.8, the actor and the request; the first seal of a tenant also writes `data_key.create`; reads and refused requests write none |
| T-1678 | api | A key-encryption key that cannot be used: `503 unavailable`, no row, the log line has the cause |
| T-1679 | api+db | Sealed at rest: the stored bytes open, with an unsealer of the module's domain, to what was written, for each scheme, bound to the record of the row; a replaced credential's old bytes do not open under the new record |
| T-1680 | api | **Canary.** A canary secret per scheme through every operation, successes and failures (invalid secret, seal failure, replay, discard, delete): it is in no response, problem, log line, audit row, idempotency record, outbox row, metric text, nor in the text of any table (`apitest.Snapshot`) |
| T-1681 | api | Concurrency: writes of the credential racing a change of the base address, repeated: a stored credential always belongs to the destination it was written for (it was written after the last change); two concurrent writes leave one row |
| T-1682 | unit | Declarative: a document with `connections` validates with the rules of the API; a secret-like member is an unknown member; `http` without `private: true` is refused with a message that says so; the export has every connection, no secret, and the left-out lines |
| T-1683 | api | Declarative plan and apply: create, update, `not in document`, conflict on a discard (no call made); export then apply is "no changes"; access lists name service accounts created by the same document; a description left out stays and one stated empty is cleared |
| T-1684 | db | Deletion: a tenant with connections, credentials and access lists is deleted by the deleter with the binary's erasers; the three tables hold nothing of it after the first step past the grace period, the other tenant's rows stay, and nothing is erased while the deletion is scheduled |
| T-1685 | db | Move: T-1593 holds with the module's part; the three tables are records with orders 62, 64, 66 and constant statements; their export and import statements carry the rows of one tenant between two databases unchanged, and the carried credential opens |
| T-1686 | db | The module without the admin role registers nothing and opens nothing; with it, the part has the owner `credential-broker` and seven routes |
| T-1687 | unit | `DeclareRoles` (isolated as the tests of `Declare` are): roles come out by `Order` whatever the order of declaration; it panics for a name or an order declared twice and after the first read; `RolesOf` returns an owner's roles |
| T-1688 | unit | The checks of the first read, one case each: a permission that names an undeclared role, a role of another scope, a derived role, a role of another module; an `Also` that is unknown, not the kernel's or of another scope; a module's role of scope platform or with a reserved prefix. A valid set does not panic |
| T-1689 | unit | `module.Check`: a role returned by a module that the catalogue does not have under its name is refused; a role of a non-kernel owner that no module of the list returns is refused; the binary's list passes |
| T-1690 | unit | `connection-user`: owner `credential-broker`, scope tenant, `Members` false, last in `Roles()`, permissions `connection:use` only, no `identity:read` |
| T-1691 | api | A service account is given `connection-user` and its principal holds `connection:use`; a member is refused it (`invalid_request` on `roles`); `listRoles` shows it last, with `members: false`; a custom role named `connection-user` is refused at creation; a custom role may hold `connection:use` |
| T-1692 | db | The collision: with a custom role named `connection-user` in one tenant (a schema brought to 27, the row inserted, then migrated: the migration does not fail), `upgrade status` names the tenant and the role, `upgrade complete` fails, records nothing and names them; the row cannot be updated and can be deleted; after that the completion succeeds. A fresh schema completes as before |
| T-1693 | upgrade | The previous release on the new schema: a service account that holds `inference` and `connection-user` calls a model through the previous binary as before; the previous binary's administration lists the account with both names, and answers `400` on `name` to the creation of a custom role `connection-user` |
| T-1694 | api | Declarative: a tenant document that gives `connection-user` to a service account validates, plans and applies; the exported document names it |
| T-1695 | unit | **Nothing visible moved (KRN-10).** With the binary's modules linked: the first thirteen lines of the role golden are byte for byte those of v0.5 (`testdata/roles.v05.golden`, a copy of the released file) but for the four other permissions of §5.6 on the roles that gain them; names, scopes, `Members` and descriptions of the thirteen are those of v0.5 except the description of `credential-manager`; `usage-viewer` and `inference` have the owner `llm-gateway`, eleven have `kernel` |
| T-1696 | db | Migration 0029: the constraint is replaced and not validated; an insert of a custom role `connection-user`, and of each name of the old list, is refused with the constraint's name by every role that may insert; other names pass; `0029` declares `compatible-from 27` and L-24 as amended has no finding |
| T-1697 | api | Roles of the gateway after the move: an account with `inference` invokes a model, a member with `usage-viewer` reads usage and exports events (`event:read`) and nothing more; `listRoles` of a tenant is the list of v0.5 plus one |
| T-1698 | api | While a tenant has a custom role named `connection-user`, active or not, the built-in role is assigned by nobody there (`invalid_request` on `roles`, naming the custom role); another tenant is not affected; with the row gone it is assigned |
| T-1699 | api | For an account that holds a colliding `connection-user`, taking the role away and issuing a key need the permissions of both the custom row and the built-in role (`escalation_refused` otherwise) |
| T-1700 | db | A change of destination and the insert of a credential in two transactions at once, in both orders, do not both commit |

| ID | Kind | What it proves |
|---|---|---|
| T-R152 | repo | The binary's list and the ownership map agree for two modules (name, package, tables, permission owners); `llmgateway.New` and `credentialbroker.New` are called in non-test files by `internal/composition` only |
| T-R153 | repo | Statements per owner over three query directories and the module's Go literals; the broker's statements name no table but its own; the read list of T-R139 is unchanged |
| T-R154 | repo | Migrations per owner over three directories: one sequence without a gap, 0028 in the broker's; `sqlc.yaml` has three entries with the same schema list |
| T-R155 | repo | The tag `connections` has the owner `credential-broker`; its seven operations name the five permissions as §5.7; the module's server implements exactly them |
| T-R156 | repo | Under `internal/modules/credentialbroker`, `Reveal` is called by one non-test function, `connection.CheckSecret`; no file imports a cryptographic package or names a data key (T-R143 holds the rest) |
| T-R157 | repo | The linter has the module's rules beside `llm-gateway`'s (no import of the other module, in both directions) |
| T-R159 | repo | Roles belong to their owner: `DeclareRoles` is called in non-test files by `internal/kernel/authz` (owner `kernel`) and by the package `perm` of each module (its own name) only; no non-test file under `internal/kernel` holds the string of a role a module declares (read from `authz.Roles()`), and no kernel permission names one; no package calls `authz.Roles`, `RoleByName`, `Catalogue` or `Lookup` from an `init` function or a package-level variable |
| T-R160 | repo | The record: `docs/operations/roles.md`, `docs/reference/permissions.md`, the README and requirement AZ-03 name `connection-user`; ADR 0060 has its amendment and names D-23, D-27 and D-29; ADR 0088 names `Roles()`; `CONTRIBUTING.md`, "Adding a module", has the step of the role |
| T-R158 | repo | The record: ADR 0098 exists, is in the index and names BRK-01, BRK-02, BRK-03, BRK-08, D-9, D-10 and D-12; the permissions reference, the configuration reference and `docs/operations/connections.md` name the five permissions, the key, the five audit actions and the schemes |

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| T-R138 (`TestModuleMatchesTheMap`) | Reads the list from `internal/composition`; the allowed caller of a module's `New` is that package (T-R152 is this test, extended) |
| T-R139, T-R140 | Walk every module's directory instead of naming the gateway's (T-R153, T-R154) |
| T-1593, T-1610 | The parts come from the binary's list |
| The tests that add the probe (`lifecycle/modules_db_test.go`, `module/migrations_test.go`, `module/check_test.go`) | Build their lists with `probe.List`; the probe's file is `0029_probe.sql` |
| The role golden (`authz/testdata/roles.golden`), the role matrix of `apitest`, `docs/reference/permissions.md` | Regenerated: five permissions more. With part C7: the line of `inference` is again that of v0.5 and a fourteenth line, `connection-user`, is the last |
| T-1653 | The roles of §5.6 as amended: `connection:use` is held by `connection-user` (and the derived roles), not by `inference` |
| T-1672 | Unchanged in what it asserts; adds that a `credential-manager` cannot assign `connection-user` to a service account (`escalation_refused`) and an administrator can |
| T-1673 | The matrix has the column `connection-user`: it passes the permission check of no operation of the administration (it holds no permission of them); `inference` likewise |
| The tests that count thirteen roles (`authz/roles_test.go:160`, `authz/issuers_test.go:91`, `permdoc/permdoc_test.go:227`) | Fourteen; the first thirteen lines of the golden are compared with those of v0.5 (T-1695) |
| Tests and helpers that use `authz.RoleInference` or `authz.RoleUsageViewer` (`test/testutil/testutil.go:235` and test files) | Use the constants of `llmgateway/perm`; a kernel test package that needs the roles links that package, as the tests of the catalogue do |
| T-1655, T-R154 and the tests of the merged migrations | The list ends at 29 (the kernel's `0029_role_names.sql`), the probe at 30 |
| The tests of L-24 (`test/isolation/lint_rolling_test.go`) | Gain the cases of the amendment: the allowed replacement, and each way it is refused (another constraint, a value removed, two statements, without `NOT VALID`) |
| `module.Check` tests, `test/probe` | The probe implements `Roles()` (none) |
| Tests that list every problem code, tag, operation or table (`test/repo/api_test.go`, `test/isolation`) | Extended by the new entries, never loosened |

### Requirement coverage

| Requirement | Tests |
|---|---|
| BRK-01 | T-1645 to T-1650, T-1659, T-1664, T-1666, T-1670 |
| BRK-02 | T-1658, T-1660, T-1662, T-1668, T-1669, T-1679, T-1681 |
| BRK-03 (permission and access) | T-1653, T-1671, T-1672, T-1673, T-1690, T-1691 |
| AZ-03 (as amended), KRN-10 | T-1687 to T-1690, T-1692, T-1693, T-1695 to T-1697, T-R159 |
| BRK-07 (audit of changes) | T-1677 |
| BRK-08 | T-1664 to T-1668, T-1682, T-1683, T-R155 |
| VLT-14 | T-1649, T-1680 |
| AZ-02, AZ-04 | T-1653, T-1672, T-1673 |
| TEN-08 | T-1657, T-1674 |
| Lifecycle invariants (BRK-09 is 15.4's) | T-1684, T-1685, T-1676 |

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check generate-check secrets` pass; `make test-upgrade` passes from v0.5.0; the
  CI-only suites are green on the pull request.
- The three tables are in the isolation harness; the seven operations are in the cross-tenant test and the role
  matrix; the role golden and the permissions reference are regenerated and reviewed.
- The canary T-1680 passes; no line that the secret scan reports; no secret in a fixture.
- `llm-gateway` has no changed non-test file but what a list of modules required; no released migration changed.
- ADR 0098 and the amendment of ADR 0088 are merged with status `proposed`; the guide, the references and the
  ownership map are current; the OpenAPI document and the generated code agree.
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **15.2 (the brokered call).** Reads the three tables with the gateway role's grants of this sprint; checks
  `connection:use` with `authz.Decide` and then the access of the connection (§5.6); refuses a connection whose
  `status` is not `ready` with a stable code. Enforces §5.4 on the dialled address: the egress guard gains a
  transport bounded by a list of prefixes; `private: false` uses the public transport. Decides the three questions
  epic 14 left to this epic: whether the kernel offers a cache of opened values, whether the wiring of a data-plane
  listener and of jobs moves behind `Register`, and whether two unsealers of one tenant share one unwrap. It is the
  one place of the module allowed to open a credential (T-R156 gets its exception there) and it owns the call
  listener's switch. Removes inbound credentials, including a caller's header with the connection's `header_name`.
- **15.3 (renewing credentials).** New scheme types extend the check of `scheme` and add columns (token and
  authorization addresses, client identifier, scopes); migrations of this release may change what 0028 created,
  since 0028 is above their `compatible-from`. The client secret is the admin-written credential of the connection
  (`connection_credential`, unchanged); what the broker writes itself (refresh token, access token, expiry, the
  state of renewal) goes in a table of its own that the gateway and worker roles write, so the grants of this sprint
  stay as they are. The guard and the discard rule extend to the new addresses; the token and authorization
  addresses follow §5.4. `status` gains values; the module's first event type arrives.
- **15.4 (lifecycle and proof).** The export kind (`connection`, one list operation; the grants of §5.2 already
  keep ciphertext out of it), `CheckSecrets` and `Columns` for the bundle, the end-to-end deletion and move proofs,
  the oversight of an organization and of the platform (metadata, disabling and revoking with a reason, as ADR 0034
  does for provider credentials; ranks from 1170), the user documentation. It claims BRK-09 and KRN-06.
- **Epic 13's items.** A new tenant-scoped table joins the move as a table of the module's part: done here. The
  module has no organization-scoped table and no secret of an organization.
- **15.2**, also: a program that calls through the broker is given `connection-user` (or a custom role with
  `connection:use`) and is named in the connection; the guide of the call says both.
- **Epic 16 and every later module.** Its role of use is one `DeclareRoles` in its `perm` package, with an order
  above the last, its `Roles()`, a line of the golden, and its name added to the reserved names by a kernel
  migration of the same release (the form of 0029). What the role allows must not be usable before the completion
  of the upgrade that brings it (as `createConnection` here), because a custom role that already has the name is
  only excluded then. A module's role cannot take another module's permission: a role that spans modules is the
  kernel's.
- **Issue 189 (a candidate for epic 10, not scheduled): where the kernel still names data of `llm-gateway`** (verified, not changed here; each needs a
  decision of its own):
  - `PriceDetailActions`, a list of the gateway's audit actions, and `BaseOptions.PriceDetailRead`
    (`internal/kernel/admin/audit_read.go:19-49`, `kit.go:41-43`);
  - problem codes of the gateway in the kernel's table (`admin/problem.go`: `credential_rejected`,
    `validation_unavailable`, `price_source_unavailable`, `price_dataset_invalid`, `model_not_granted`, and the
    text of `issuer_in_use`, "limit rules");
  - the constraint `limit_rule_subject_mapping_fkey` and the audit member `limit_rules_deleted`
    (`admin/organization_issuers.go:246`, `admin/platform_issuers.go:202`);
  - `credential_id` and `models` of a virtual key: columns of the kernel's table, members of its API schema, and
    the kernel's handlers that carry them (`admin/virtual_keys.go:132-155`, `admin/convert.go:61-78`,
    `organization_tenants.go`), checked through a hook;
  - the retention of the gateway's limit events in the kernel's janitor (`outbox/janitor.go:118-119`);
  - the listener name `inference` in the kernel's authentication (`authn/reasons.go`, `token.go`, `tokens.go`,
    `audit/audit.go`) and in the audit functions of the shared history;
  - the description of `developer` ("calls models") and the lists of the shared history that name tables and
    roles of modules: `tenant_role_name_not_builtin`, `tenant_residue` and the erasure functions;
  - the reverse direction is closed already: `moduleMayRead` (T-R139).
- **Epic 10.** The threat model of the broker; one validator for base addresses shared by the catalogue and the
  broker; `info.version` of the API document moves with the release.
- **Epic 16.** Adds its module to `internal/composition` and nowhere else.

## 12. Risks and open points

### What was verified while designing

- The record of a sealed value must be a canonical UUID (`internal/kernel/vault/envelope.go:47-52`): a destination
  cannot be put in the associated data without changing the kernel, hence D-3 and D-10.
- The egress guard has two transports and no list of allowed networks (`internal/kernel/egress/guard.go:150`,
  `classify.go:24-47`); the catalogue checks only literals at write time (`catalog/names.go:123-129`).
- A module's statements may read four kernel tables only (`test/repo/contract_test.go:176`); `service_account` is
  not one. The handlers resolve names with the kernel's own statements, which the kit hands them
  (`admin.Base.InTenantPath`), and the module's statements name its tables only.
- `test/probe/sql/0028_probe.sql` holds the next number; the merged list refuses a gap.
- `tenant_residue` and the erasure functions are a closed list of the shared history
  (`0016_tenant_deletion_kek_rotation.sql:528`): a module's tables are erased by its eraser, which an older worker
  does not call.
- `upgrade_completed` is readable by the three roles (`0021_organizations.sql:1278`); a fresh schema is complete.
- A `K` below the pinned previous release's schema is refused by a repository test (upgrade guide, "A minor
  policy"); `PREVIOUS` is v0.5.0, schema 27.
- T-1593 fails for a table with `tenant_id` that no part classes.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A redirected credential: an editor changes the address and waits for somebody to write the credential again | The discard and the guard make the editor need the secret; the audit record of the change names both addresses; the answer of the write shows the address it is for. Not prevented: a colleague who re-enters a secret without reading. Stated in ADR 0098 |
| R-2 | The private mark opens the operator's network | Empty list by default; forbidden addresses never; literals checked at write; the dialled address checked by 15.2. Until 15.2 nothing is dialled at all |
| R-3 | A scheme leaks a secret into a header an API echoes, or a secret breaks a header | Closed list, forbidden names, the byte rule, canaries; the echo is 15.2's response filter |
| R-4 | The list of modules moves to a new package and many tests change with it | The change is mechanical and comes first (part A), on its own commit, with the suite green before any broker code |
| R-5 | The gate surprises an operator: the broker answers `upgrade_pending` after the upgrade | The guide and the release notes say it; `upgrade status` shows it; fresh installations are not affected |
| R-6 | The eraser deletes all connections of a tenant in one statement | A tenant has few; the cascade is indexed by the unique keys. If 15.4's proofs show otherwise, the eraser takes the batch it is given |
| R-7 | (Closed by O-2 as changed: `inference` gains nothing.) A tenant has a custom role named `connection-user` | Unlikely. The upgrade does not fail (D-29); no effect before the completion, which refuses until the tenant replaced the role; the operator sees it in `upgrade status`. Cost: one tenant can hold back the completion of an installation; the role can be replaced under a support action |
| R-10 | Moving two roles between owners changes something visible | T-1695 compares with the released golden; T-1697 and the upgrade suite exercise both roles; the constants change name at compile time, so a missed use does not build |
| R-11 | A reference error between a permission and a role now shows at the first read, not at `init` | `module.Check` reads them at every start and in every tool; T-1688; T-R159 forbids a read in `init` |
| R-9 | A module's role of use is usable before the completion in a later module that forgets the rule of §11 | The rule is in the amendment of ADR 0060 and in `CONTRIBUTING.md`, "Adding a module" |
| R-8 | The contract was shaped with one module | §5.11 lists the five places it gave way; none is in the interface |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | How is the private mark bounded: a list of networks of the installation, an approval per connection by the platform, or a plain switch? | **The list** (D-9). A switch would let any tenant administrator reach every private address of the cell, loopback included; an approval per connection needs platform routes over a tenant's connections, which is 15.4's oversight and can be added there without changing the data |
| O-2 | Which built-in role lets a program use connections? | **`inference` holds `connection:use`** and the access list of each connection decides (D-11, D-12). Alternatives: no built-in role (every tenant defines a custom role first), or a new built-in role `connection-user` (a change of AZ-03 and of the kernel's role list) |
| O-3 | Gate the creation of connections on the completed upgrade? | **Yes** (D-19): without it a tenant deleted by a v0.5 worker during the rolling window keeps its connection rows (unreadable credentials included). The alternative is to accept that and document it |
| O-4 | May a `credential-manager` decide who uses a connection? | **No** (D-13): it needs `connection:use`, which that role does not hold. Dropping the rule is one line; the default should be the strict one |
| O-5 | Deletion and move in this sprint rather than 15.4? | **Yes, the minimum** (D-18): a tenant-scoped table without them breaks an invariant today. 15.4 keeps the export kind, the bundle check, the proofs and the documentation |
| O-6 | Does changing `username` or `header_name` discard the credential, though the address is the same? | **Yes**: one rule without cases; the cost is writing the credential again after a rare edit |
| O-7 | One call that creates a connection with its credential? | **No**: two calls keep one permission per operation and keep secrets out of idempotency records. A back office makes two requests |

### Maintainer decisions on the open points (2026-12-22)

Taken on the maintainer's mandate to proceed, then reviewed one by one and **validated by the maintainer on
2026-12-22**: O-3 to O-7 as they were, O-1 as provisional and deprecated from the start, O-2 changed. Validated with
them: the new text of the description of `credential-manager`, and that `pandokos upgrade complete` refuses while a
tenant has a custom role named `connection-user`.

| # | Decision |
|---|---|
| O-1 | The list of networks: `credential-broker.private_networks`, empty by default. **Confirmed by the maintainer on 2026-12-22 as provisional and discouraged: the key is deprecated from its first release** (see below) |
| O-2 | **Changed by the maintainer on 2026-12-22**: a built-in role of the module, `connection-user`, holds `connection:use`; `inference` does not (see below). The access list of each connection stays: it names service accounts, and a new connection admits nobody |
| O-3 | The creation of connections waits for the completed upgrade to schema 28 |
| O-4 | No: setting `access` needs the caller to hold `connection:use` |
| O-5 | The eraser and the three move tables are in this sprint; the export kind, the bundle check, the proofs and the user documentation stay in 15.4 |
| O-6 | Yes: a change of any member of the scheme discards the credential |
| O-7 | No: the credential is written with its own call |

**O-2, the maintainer's note (2026-12-22).** A service account is opened at the level of the kernel; what enables it on
a module is a role that carries the permissions to use that module. `inference` is the role that uses `llm-gateway`,
`connection-user` the role that uses `credential-broker`, and each future module brings its own. So a module declares
its role of use as it declares its permissions, and no module's permission of use is added to another module's role.
The upgrade gives nothing to any existing account.

**O-2, how it is designed (same day; extended after the maintainer asked that the data of every module's roles
live in the module).** §5.6 ("The role of use", "Roles are declared by their owner", "A custom role already named
`connection-user`"), D-23 to D-30, tests T-1687 to T-1697, T-R159, T-R160, plan part C7. The name `connection-user`
is confirmed by the maintainer. What the kernel still names of `llm-gateway` after this sprint is listed in §11
for issue 189. Groups in the authorization model are outside this sprint (issue 188).

**O-1, the maintainer's note (2026-12-22).** One rule of the platform for every organization and tenant is a
precarious way to open a private network. The need belongs to one organization or tenant; a rule for all of them
changes what is reachable for those that never asked for it, which nobody would expect. The right shape is a request
that starts from the tenant and goes up, through its organization, to the authorization of the platform. Whether the
need is real is itself open: an internal service of a tenant protected by OAuth 2.0 is unusual, such services are
normally exposed to the outside. Therefore:

- the key exists, is empty by default, and is documented as deprecated, provisional and discouraged from the start;
- setting it gives a deprecation warning at start (`Warning`, as `tenancy.pinned_tenant` does);
- nothing else is built on it, and no removal date is promised: it goes when the request workflow replaces it, or when
  it is established that nobody needs private connections;
- ADR 0098 records the decision with this reasoning and the workflow as the direction to evaluate.

## 13. As built

Built as designed in §5, with the maintainer's two changes of 2026-12-22 (§12) and the differences below.

**Changed during the sprint**

- `connection:use` is held by the module's role `connection-user`; roles are declared by their owner (plan part C7).
  `connection:use` left `inference` inside C7.3, because a permission of the broker that names a role of the gateway is
  refused.
- `credential-broker.private_networks` is deprecated from the start: the description says it and a non-empty list gives
  a warning (`internal/config/broker.go`).

**Differences from the design or the plan**

- The CLI, on which the design was silent: `pandokos connection list|get|create|update|delete|set-credential|revoke-credential`
  (`internal/cli/connections.go`). Every operation of the API needs a command (T-219 and the routing test).
- The generator: an update schema may have object members (`Optional[T]`), and the decoder of an optional object refuses
  unknown members. This strictness is the kernel's (`adminapi/runtime.go`) and holds for every `Optional[T]` of every
  operation, not only for the broker's.
- One query more, `ListConnectionCredentialsOf`; the broker's generated queries import the database driver, as the
  gateway's do.
- A suspended tenant cannot read its connections either (`403 tenant_suspended`), as every tenant resource; §5.7 and
  T-1675 were corrected.
- The rule against escalation runs when a request changes the access, not on every request that names it (§5.6).
- `Role.Owner` is left out of the JSON of a role, which a fixture of v0.4 fixes.
- The probe's migration is `0030` (the kernel's `0029` took the number before it).
- L-24 is amended by `widensReservedNames` (`test/isolation/lint.go`).
- A tenant document's `export` and `apply` read connections whatever the document holds, so the caller needs
  `connection:read`; in the release notes and the upgrade guide.
- In a declarative entry a member left out leaves what the connection has; the conflict on a discard is decided on what
  the plan read, so a credential written between the plan and the apply is discarded by the update and audited (§5.9).
- `organization-move rewrap` carries connection credentials without opening them: the check of a bundle's secrets is
  15.4's.
- `llmgateway.New` stays where the gateway alone is tested; `test/dbtest` keeps its own list of migration directories,
  because importing `internal/composition` would be an import cycle.

**Tests corrected after they were written** (none weakened; each commit lists them): assumptions of the API tests about
the kernel (the invalid name in the base address, no route that deletes a service account, a suspended tenant's reads,
the data key made by provisioning, the idempotency store and the request ID of the test API, the class of a key-provider
error in the log), the closed-tenant inserts run in the tenant's session, assumptions of the tests of deletion, move and
declaration, and counts and lists of earlier sprints extended by the new entries (schema version, operations,
classification of operations, audit, isolation, catalogue of v0.4, upgrade tests that merge the binary's modules).

**Review**

Five findings of the first review round, and how they were closed:

1. A custom role named `connection-user` of an upgraded tenant gave its permissions, through the name, to whoever was
   assigned the built-in role, and the rule against escalation did not count them. The name is not assigned while the
   row exists, and what a holder has counts both (§5.6, T-1698, T-1699).
2. The base address accepted hosts that resolvers read as addresses (`127.1`, `0x7f.1`, `2130706433`) and hosts with
   empty or hyphen-edged labels. They are refused (§5.4, T-1646, T-1647, T-1651).
3. A change of destination and the insert of a credential could both commit. A trigger before the insert locks the
   connection, in `0028` (§5.2, T-1700).
4. T-1671 allowed duplicates of the access list to be one; the API refuses them, and the test and §9 say so.
5. A declarative entry with `http` and no `private` got a message that did not say what to write, and an empty
   description was ignored. Both are fixed (§5.9, T-1682, T-1683).

Review round 2 found no defect in the code and two gaps in the documents, closed: the insert trigger in the database
guide, and the group rule that names a custom role `connection-user`, which stops v0.6 at start (accepted and
documented in the upgrade guide: the name is now the built-in one, for programs only).
