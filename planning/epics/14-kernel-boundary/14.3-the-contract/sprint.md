---
id: SPRINT-14.3
title: The contract
epic: EPIC-14
release: v0.5
status: in-progress
design: draft 2026-12-11
---

# Sprint 14.3 — The contract

- Epic: [14 — Kernel boundary](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprints: [14.1 — Inventory and rule](../14.1-inventory-and-rule/sprint.md),
  [14.2 — The move](../14.2-the-move/sprint.md)
- Scope: the epic file, section 14.3 and the exit of the epic; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md), sections 5.5, 5.6,
  7, 8, 10, 11.2 and 12; sprint 14.1, §11 ("14.3 The contract") and the maintainer's decisions O-3 and O-4 of
  its §12; sprint 14.2, §11 and the decisions O-1, O-2 and O-7 of its §12. "§5.5 of the proposal" refers to
  the proposal; "§5" alone refers to this document; "14.2 §5.5" refers to the design of sprint 14.2.
- Risk class: **high** (key domains and encryption; the deletion and the move of a tenant; migrations per
  owner; the upgrade from v0.4)
- Decisions implemented: [ADR 0088](../../../../docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md),
  [ADR 0008](../../../../docs/adr/0008-vault-envelope-encryption.md) and
  [ADR 0033](../../../../docs/adr/0033-vault-formats-and-key-identifiers.md) (the envelope and its labels),
  ADR 0017 (the OpenAPI document is the source of truth), ADR 0066 (declarative documents), ADR 0067 (tenant
  deletion), ADR 0069 (tenant export), ADR 0085 (the move between cells), and the proposal's K-5, K-6, K-8,
  K-9, K-10, P-2, P-3.
- Decision records changed by this sprint: **ADR 0088 amended** (decisions 8 to 13: the contract, table
  ownership and migrations per owner, ports, key domains and mode A, the order of declared lists, the shared
  history; the exceptions and the mixed packages are gone; status `accepted` when the maintainer accepts the
  sprint); a history line on ADR 0008, ADR 0033 (key domains) and ADR 0017 (the owner label). No new ADR
  (O-9). Text in [plan.md](plan.md), part E1.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled
silently ([planning/README.md](../../../README.md)). The design was written at commit
`6a6afa3795ba7a787b053436b73b641c0512f3c5` (2026-12-11, the head of sprint 14.2); what was verified by
command, and what was not, is §12. No Go code of this design has been compiled.

| Given by the epic and by 14.1 §11, 14.2 §11 | Designed in |
|---|---|
| The module interface and the composition root (K-10) | §5.1, §5.2, D-1, D-2, D-20 |
| `admin` split; each side registers its routes; one OpenAPI document, each operation labelled with its owner | §5.5, §5.6, D-6, D-7 |
| Declarative export and apply, tenant export, deletion and move driven by the list of modules | §5.7 to §5.10, D-8 to D-11 |
| Encrypt, decrypt, keyed fingerprint per key domain, mode A only; `llm-gateway` keeps today's labels | §5.3, D-12 to D-14 |
| Permissions declared by the module; event types per owner (O-4 of 14.1) | §5.4, D-4, D-5 |
| Ports between modules, optional, with a null implementation (K-6) | §5.11, D-19 |
| Migrations per owner; the ledger of existing installations unchanged; the schema check | §5.12, D-15, D-16 |
| `store/queries` split per owner (O-3 of 14.1); "only the owner writes a table" checked | §5.13, D-17, D-18 |
| No known exception, no mixed package | §5.14, D-22 |
| The key providers and the migrator as kernel-internal (O-2 of 14.2) | D-14, O-4 |
| A cache of opened values in the kernel (O-7 of 14.2) | D-21 |
| The README | plan E3 |

## 1. Outcome

A vertical is plugged into Pandokos through one contract. `llm-gateway` is a value that states its name, its
permissions, its migrations, its tables, its event types, its administration routes, its sections of a
declarative document, its kinds of a tenant export and how its data of a tenant is deleted and moved. The
kernel's mechanisms walk the list of modules that `cmd/pandokos` builds, and none of them names the gateway
any more: `internal/kernel/` imports no module, the list of known exceptions and the list of mixed packages
are empty, and the tests that held them only pass with empty lists.

Each use of a tenant's keys is a key domain with its own derived keys and its own label. The provider
credentials of `llm-gateway` are the first domain and keep the labels of v0.4 byte for byte, so nothing is
encrypted again. A module asks the kernel to seal, open or fingerprint in its domain and never holds a key.

From here on each owner has a directory for its migrations. The 20 migrations that every installation has
applied stay where they are, with their checksums; the ledger keeps its one sequence of versions.

Nothing an installation sees changes: no operation, schema, error code, configuration key, Helm value,
metric, log line, stored byte, bundle format or ledger row. The one edit of the OpenAPI document is a vendor
extension on its tags.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| Fixtures of what v0.4 shows in a fixed order (permission catalogue and roles, a declarative export and plan, a tenant export, a move bundle, the ledger), written before anything changes | D-3, plan A |
| The package `internal/kernel/module`: `Module`, `Kernel`, `Registrar`, `Check`, `Migrations` | §5.1 |
| The package `llmgateway` at `internal/modules/llmgateway/` and the list in `cmd/pandokos/modules.go` | §5.2 |
| Key domains in `internal/kernel/vault`; the sealer and the unsealer bound to a domain; the keyed fingerprint | §5.3 |
| Permissions and event types per owner (`perm`, `events`) | §5.4 |
| `admin` split: the kit, `gwadmin`, the hooks, the port of time zones; the generator and the owner label | §5.5, §5.6 |
| `declare`, `tenantexport`, `lifecycle` (deletion) and `tenantmove` driven by the modules (`gwdeclare`, `gwmove`) | §5.7 to §5.10 |
| The module's migration directory; the merged list; `sqlc` per owner (`llmgateway/queries`) | §5.12, §5.13 |
| The map, the ratchet, the linter and the repository tests with empty lists | §5.14 |
| ADR 0088 amended; the overview, the data model, CONTRIBUTING; the README | plan E |

### Not in scope

| Item | Where it goes |
|---|---|
| A new migration; any edit of migrations 0001 to 0020, of `migrations.sum` of the kernel, of the ledger table | never in this sprint (D-15) |
| Moving the gateway's settings out of kernel tables (`tenant.time_zone*`, `tenant.active_currency*`, `virtual_key.credential_id`, `virtual_key.models`), or splitting the functions of the shared history that touch both owners | not planned; recorded (D-18) |
| The wiring of the inference listener and of the gateway's existing jobs behind `Register` | epic 15 decides, with a second module (D-20) |
| A port between two modules (`Pseudonymizer`) | epic 16; this sprint fixes the mechanism (D-19) |
| A cache of opened values in the kernel | epic 15 (D-21) |
| Mode B; a data key per module; a schema or database role per module | proposal §11.6 |
| Marking the key providers and the migrator internal | not done (D-14, O-4) |
| Organizations | epic 13 |
| `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, released pages under `docs/releases/`, `docs/history/` | never in this sprint |

## 3. Requirements claimed

The meaning is quoted from [docs/requirements](../../../../docs/requirements/README.md), §5.17 and §5.13.

| ID | Meaning | Delivered here | Extent |
|---|---|---|---|
| KRN-03 | "A module imports the kernel's public packages and its own, never another module and never a kernel package marked internal; the kernel never imports a module. A repository test and the linter check the rule on every build; the violations found when the rule is introduced are listed as known exceptions, and none is left at the end of R5" | The four exceptions and the linter's exclusion are removed (T-R137); the import test passes with an empty list | full |
| KRN-04 | "Every table has exactly one owner, the kernel or one module, written in an ownership map that a test checks. Only the owner writes a table or changes its structure; other code asks the owner through its interface or reacts to its events. The organization tables belong to the kernel; the tables of each module to the module" | The module's `Tables()` equal the map (T-R138); statements checked per owner (T-R139); migrations per owner (T-R140) | full for what is written from here on; the shared history keeps what D-18 lists |
| KRN-05 | "A module that needs another never imports it and never reads its tables: it declares a port in its own code, the composition root connects the port to the other module, and the dependency is optional, with an implementation that does nothing when the other module is absent or not configured. Notifications that need no answer are events" | The mechanism and its test (§5.11, T-1384); no port exists yet | the mechanism; the first port is epic 16 |
| KRN-06 | "A module is plugged in through one contract: its name, permissions, migrations, tables, event types, routes and jobs, and how a tenant's data is exported, deleted and moved. The administration routes, the declarative export and apply, the tenant export, the deletion and the move between cells walk the list of modules, so that adding a module changes none of them. The contract is internal and is not covered by the compatibility promise of 1.0" | §5.1; each mechanism proved with a probe module that exists in tests only (T-1383, T-1387, T-1391 to T-1394, T-1396, T-1400) | full; the gateway's own jobs stay wired by the composition root (D-20) |
| KRN-07 | "Each separate use of a tenant's keys is a key domain, named by the module and the purpose, with its own subkey derived from the tenant's data key and its own label in the associated data: a value encrypted in one domain cannot be decrypted in another, even in the same tenant. Destroying the tenant's data key erases every domain of every module. The provider credentials of `llm-gateway` keep today's labels, with no re-encryption" | §5.3; T-1378 to T-1380; T-1373 and T-1374 on the fixture of v0.4 | full; one domain of v0.4 shares a subkey (D-13, O-3) |
| KRN-08 | "The kernel holds the keys and modules hold their data. A module asks the kernel to encrypt, decrypt or compute a keyed fingerprint in one of its key domains, and never receives a key (mode A only); the kernel offers a sealed-value library with a bounded cache for the secrets modules keep in their own tables. Only the kernel uses the encryption libraries" | The three operations per domain; no key reaches a module (T-R143, T-1381) | full |
| KRN-09 | "Migrations 0001 to 0020 stay as the shared history. From the boundary onwards each owner has its own migrations; the kernel's are applied first, then each module's in the order of the composition root. An instance still refuses to start against a schema it does not match (OPS-09)" | §5.12; T-1395 to T-1397, T-R140 | full, with the reading of "applied first" that O-1 puts to the maintainer |
| KRN-10 | "The boundary changes nothing that installations see: no API, configuration key, Helm value, stored data format or migration history. Upgrading from v0.4 is an ordinary minor upgrade (OPS-13)" | The fixtures of part A hold after every part; T-1398 and T-1130 to T-1133 on the upgrade from v0.4.0; plan F2 (the diff of `api/` and `deploy/`) | full |
| OPS-09 | "Schema migrations are versioned and run by an explicit command. An instance refuses to start against a schema it does not match" | The check runs over the merged list of every owner, unchanged in its rule (D-16, T-1396) | kept |
| OPS-13 | "Releases follow semantic versioning with upgrade notes, and upgrading from the previous minor version is supported (…; the path is tested on every pull request)" | T-1398; the suite `test/upgrade` from v0.4.0 | kept |

## 4. Repository layout

After the sprint (new or changed; `…` as in 14.2 §4):

```
cmd/pandokos/modules.go                the list of modules: the one place that names llmgateway.New
internal/kernel/
  module/                              new: the contract (Module, Kernel, Registrar, Check, Migrations)
  admin/                               the kernel's handlers, the hooks, and the kit that module handlers use
  adminapi/                            generated: Operation.Owner, a Server and Routes per owner
  authz/                               the kernel's permissions; Declare
  declare/                             the mechanism and the kernel's sections
  lifecycle/                           the deleter calls the modules
  outbox/schema/                       the kernel's event types only
  store/migrations/                    0001..0020 (shared history) and the kernel's later migrations
  store/queries/                       the statements on kernel tables only
  tenantexport/                        the mechanism and the kernel's kinds
  tenantmove/                          the mechanism and the kernel's tables
  vault/domain.go                      new: key domains
internal/modules/llmgateway/
  module.go, doc.go                    new: package llmgateway, the module
  perm/                                new: the permissions of the gateway
  events/                              new: its three event types and their schemas
  queries/                             new: generated, the statements on its tables (sql/ beside it)
  migrations/                          new: its migration directory (sql/README.md only, for now)
  gwadmin/                             new: its administration handlers (moved from kernel/admin)
  gwdeclare/                           new: its sections of a declarative document
  gwmove/                              new: its part of the move between cells
test/fixtures/v0.4/                    new: what v0.4 shows in a fixed order (plan A)
test/probe/                            new: a module that exists in tests only
test/repo/contract_test.go             new: T-R137 to T-R145
```

Changed by hand elsewhere: `api/openapi/admin.v1.yaml` (26 tag lines), `internal/apigen`, `internal/permdoc`,
`internal/cli` (takes the list of modules), `sqlc.yaml`, `Makefile` (`generate`, `GENERATED`,
`migrations-sum`, `next-binary`), `.golangci.yml`, `docs/architecture/ownership.yaml`, `test/ownership`,
`test/apitest`, `test/dbtest`, `test/vaulttest`, the documents of plan E.

Not changed: anything under `deploy/`; under `api/` anything but the tag lines; the content of migrations
0001 to 0020 and `internal/kernel/store/migrations/migrations.sum`; the event schema files (renamed for
three, not edited); `go.mod` and `go.sum`; `Dockerfile`; `.github/workflows/release*.yml`;
`test/upgrade/PREVIOUS`; `test/fixtures/vault/v0.4-sealed.json`.

After the sprint the map names 63 packages (kernel 29, `llm-gateway` 23, shell 11) and 59 tables; plan C7
recounts them.

## 5. Architecture

### 5.1 The contract: `internal/kernel/module`

One interface, static declarations first, one method that wires (D-1). A module value is cheap to build and
does no I/O until `Register`: the command line, the generators and the tests build the list to read the
declarations and never call `Register`.

```go
// Module is one vertical compiled into the binary. The contract is internal (P-2).
type Module interface {
	Name() string                        // "llm-gateway": a label, never a credential (KRN-11)
	Permissions() []authz.Permission     // what it declared to the catalogue (§5.4)
	Migrations() fs.FS                   // its migration files at the root of the file system; nil when it has none
	Tables() []string                    // the tables it owns, sorted
	EventTypes() []outbox.EventType      // the types it publishes, with their schemas
	Sections() []declare.Section         // its members of a declarative document (§5.7)
	ExportKinds() []tenantexport.Kind    // its kinds of a tenant export (§5.8)
	Lifecycle() Lifecycle                // deletion and move of a tenant's data (§5.9, §5.10)
	Register(k Kernel, r Registrar) error // its administration routes, its hooks, its jobs
}

// Lifecycle is how a module's data of one tenant is deleted and moved. The export is ExportKinds.
type Lifecycle struct {
	// Erase removes rows of the tenant of the session from the module's tables that the erasure of the
	// shared history does not know, at most batch rows a call; it returns how many are left. Nil when
	// every table of the module is erased by the shared history (llm-gateway, today).
	Erase func(ctx context.Context, tx store.Tx, batch int) (left int64, err error)
	// Move is the module's part of the move between cells; the zero value moves nothing.
	Move tenantmove.Part
}

// Kernel is what a module receives. Everything else of the kernel is a package function that takes a
// context or a transaction (authz, audit, tenant), and needs no field.
type Kernel struct {
	Logger *slog.Logger
	Now    func() time.Time
	Roles  []Role                 // the roles of this process: gateway, admin, worker
	DB     map[Role]*store.DB     // the pool of each role the process has
	Keys   vault.KeyProvider      // passed on to vault.NewSealer and vault.NewUnsealer, never called (T-R143)
	Egress *egress.Guard
	Admin  *admin.Base            // the kit of the administration API (§5.5); nil without the admin role
}

// Registrar is what a module registers with.
type Registrar interface {
	Admin(p admin.Part)                                   // its operations and its hooks
	Job(role Role, name string, run func(context.Context)) // a background job of a role
}

type Role string // RoleGateway, RoleAdmin, RoleWorker

// Check refuses a list that cannot be composed (the texts are in plan C1): an empty or repeated name, a
// name that is not kebab case, a table named twice or not sorted, a permission that the catalogue does
// not hold under the module's name, an owner of the catalogue that is not in the list, an event type, a
// section key, an export kind or a table of the move declared twice, an Order used twice in one list.
func Check(ms []Module) error

// Migrations returns the kernel's migrations and each module's as one list by version (§5.12).
func Migrations(ms []Module) ([]migrate.Migration, error)
```

`module` imports `admin`, `authz`, `declare`, `egress`, `outbox`, `store`, `store/migrate`,
`store/migrations`, `tenantexport`, `tenantmove` and `vault`; none of them imports `module`: each mechanism
takes a plain list (`[]declare.Section`, `[]tenantexport.Kind`, `[]tenantmove.Part`, `[]admin.Part`), which
the caller fills from the modules.

**The order of declared lists (D-3).** Four lists are seen by installations in a fixed order that mixes
owners today: the permission catalogue, the members of a declarative document and the lines of a plan, the
files of a tenant export, the tables of a move bundle. An item of such a list carries an integer (`Rank`,
`Order`), unique in its list across owners; the mechanism sorts by it. The numbers of the kernel and of
`llm-gateway` reproduce the order of v0.4 (steps of 10); a new item takes a number where its owner wants it
to appear. The fixtures of plan A hold the order of v0.4 and the tests compare with them.

### 5.2 The composition root

`cmd/pandokos/modules.go` holds the list, and is the only non-test file outside `internal/modules/` that
calls `llmgateway.New` (T-R138):

```go
// modules returns the modules of the binary, in the order that fixes the order of their migrations.
func modules(o llmgateway.Options) []module.Module { return []module.Module{llmgateway.New(o)} }
```

- `serve` builds the list with the options it reads from the configuration (what `admin.Options` took for the
  gateway's handlers until now: the validator, the price snapshot and its refresh, the zones, the ledger, the
  setting `limits.on_unknown_price`), runs `module.Check`, builds `admin.Base`, calls `Register` on each
  module with a registrar that collects the `admin.Part`s and starts jobs through `process.run`, then builds
  the handler with `admin.New`.
- `migrate`, `init`, `user`, `import-prices` and the schema check of `serve` take `module.Migrations(list)`
  where they called `migrations.Load()`.
- The client commands (`export`, `apply`, `tenant-export`, `event schema`) and `tenant-move` receive the
  sections, kinds, event types and parts of the list built with zero options.
- `internal/apigen` and `internal/permdoc` (shell) build the same list with zero options; so do `test/apitest`
  and `test/dbtest`. A test helper names `llmgateway.New` itself: `cmd/pandokos` is not importable, and one
  line repeated is cheaper than a shell package that exists for it.

`llmgateway.Options` holds plain values and the gateway's own components, never a `config.Config`; its fields
are those `admin.Options` loses (plan C4 lists them).

### 5.3 Key domains (`internal/kernel/vault/domain.go`)

```go
// Domain is one use of a tenant's keys: a module and a purpose. Its zero value is not usable.
type Domain struct{ /* module, purpose, the three labels: unexported */ }

// NewDomain returns the domain of a module and a purpose, both in kebab case. The label is
// "pandokos/<module>/v1/<purpose>": the encryption subkey is derived with the label followed by
// "/encryption", the fingerprint subkey with "/fingerprint", and the associated data of a value are the
// label, 0x00, the tenant (16 bytes), the record (16 bytes) and the data key version (4 bytes, big endian).
// The domains that existed before key domains keep the labels of the table below.
func NewDomain(module, purpose string) (Domain, error)
func (d Domain) String() string // "<module>/<purpose>": for logs and errors; a label is not a secret
```

The table of the domains of v0.4, a literal of `domain.go` and the only place where these strings are
written (T-R143):

| Domain | Encryption subkey (HKDF info) | Fingerprint subkey | Label of the associated data |
|---|---|---|---|
| `llm-gateway` / `provider-credentials` | `pandokos/vault/v1/credential-encryption` | `pandokos/vault/v1/credential-fingerprint` | `pandokos/credential/v1` |
| `kernel` / `webhook-secret` | `pandokos/vault/v1/credential-encryption` | none | `pandokos/webhook-secret/v1` |

- `NewDomain` refuses a module or a purpose that is not `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, and the module names
  `vault`, `credential`, `webhook-secret` and `dek`, so that no new label can equal one of v0.4. Labels end
  before a 0x00 in the associated data, so no label is a prefix of another value's data.
- The sealer and the unsealer are **bound to a domain** when they are built, and their methods keep the
  signatures of 14.2 (D-12):

  ```go
  func NewSealer(p KeyProvider, d Domain) (*Sealer, error)          // was NewSealer(p)
  type UnsealerOptions struct { Domain Domain; /* the six fields of 14.2 */ }
  func (s *Sealer) Seal(ctx, tx, id tenant.ID, recordID string, plaintext secret.Secret) (Sealed, error)
  func (u *Unsealer) Unseal(ctx, id tenant.ID, recordID string, keyVersion int32, sealed []byte) (secret.Secret, error)
  // Fingerprint is the keyed fingerprint of value in the domain: the first 16 bytes of HMAC-SHA-256 under
  // the fingerprint subkey, as 32 hexadecimal characters: what Sealed.Fingerprint holds for the same value.
  func (u *Unsealer) Fingerprint(ctx, id tenant.ID, keyVersion int32, value secret.Secret) (string, error)
  ```

  A zero domain is refused by both constructors. `Fingerprint` in a domain without a fingerprint subkey is
  an error. `Sealer.EnsureDataKey` does not depend on the domain.
- `DataKey` is derived for one domain: `NewDataKey(raw, d, id, version)`. The unsealer's cache holds derived
  keys by tenant and version as today; one unsealer serves one domain, so two domains of a tenant unwrap the
  data key once each per lifetime (O-6). `Invalidate` and `Flush` are unchanged.
- `SealNamed`, `OpenNamed` and `DataKey.OpenSecret` keep their signatures and `KindWebhookSecret`; inside,
  the kind selects the kernel's domain of the table. No line of the envelope's arithmetic changes: the labels
  become fields of the domain where they were constants.
- `credentials.NewOpener` builds its unsealer with `vault.NewDomain("llm-gateway", "provider-credentials")`;
  `gwadmin` builds its sealer the same way; the kernel's `admin` builds a sealer in `kernel/webhook-secret`
  for the data key of a new tenant and for event destinations.
- **Mode A only (K-9).** No function returns a key or a `DataKey` to a module. `DataKey`, `NewDataKey`,
  `UnwrapDataKey`, `RewrapDataKey` and `DataAAD` stay exported for `tenantmove` and the tests; module code
  that is not a test may not name them, nor call a method of `KeyProvider` (T-R143, D-14).
- **Deletion.** Every domain derives from the tenant's one data key. The step `secrets` of the erasure
  deletes the rows of `tenant_data_key`; from then on no domain of any module opens (T-1380). Nothing in a
  module takes part.
- **What the test of v0.4 proves.** `test/fixtures/vault/v0.4-sealed.json` is byte-identical. T-1373 and
  T-1374 keep every assertion; the only edits are the domain where a sealer, an unsealer or a `DataKey` is
  built (the compiler asks for them; plan C2 lists the lines). O-2 puts this reading of "untouched" to the
  maintainer.

### 5.4 Permissions and event types per owner

**Permissions (D-4).** `authz.Permission` gains three fields:

```go
type Permission struct {
	Name, Description string; Scope Scope; InTenant, Support bool  // as today
	Owner string   // "kernel" or the module's name; set by Declare
	Rank  int      // its place in the catalogue (D-3)
	Roles []string // the built-in roles that hold it, besides those that derive their permissions
}

// Declare adds the permissions of an owner to the catalogue. It is called from the init function of the
// package that defines them, and panics when the catalogue was already read, a name or a rank is declared
// twice, a role is not a built-in role, or a role's scope is not the permission's.
func Declare(owner string, ps ...Permission)
```

- The kernel declares its 43 permissions in `authz`; `internal/modules/llmgateway/perm` declares the 24 of the
  gateway (`model:invoke`, the seven `credential` and `tenant_credential`, the three `catalog`, `model:read`,
  `model:restrict`, `usage:read`, the six `limit` and `platform_limit`, the three `price_list`,
  `tenant_setting:write`) and holds their constants (`perm.ModelInvoke`, …), which leave `authz`.
- Registration at `init` is the `database/sql` pattern for something compiled in (K-2): every binary that
  links a gateway package has the gateway's permissions, tests included, with no set-up. `Module.Permissions()`
  returns the same values, and `module.Check` compares them with the catalogue. A kernel test that needs a
  gateway permission imports `perm` in a test file (test files are outside the import rule).
- The ten built-in roles stay the kernel's, with their names, order and descriptions. `owner`,
  `tenant-admin`, `read-only` and `platform-admin` derive their permissions from scope and name as today, so
  they take a module's permissions without being told; for the other six a permission names the roles that
  hold it (`Roles`), so `roles.go` names no permission of a module.
- `Catalogue()` and `Roles()` return exactly what v0.4 returns (T-1385 against the fixture); the generated
  `docs/reference/permissions.md` does not change (`make generate-check`).

**Event types (D-5).** `outbox.EventType{Name string; Schema []byte}`. `internal/kernel/outbox/schema` keeps
the six types of the kernel (`destination.test`, `kek.*`, `tenant.*`);
`internal/modules/llmgateway/events` holds `limit.exhausted`, `limit.threshold_reached` and `usage.recorded`
(the three files are moved, not edited). `schema.Types()` and `schema.Get` become
`schema.Types(extra ...outbox.EventType)`-free functions of a list: `outbox.Types(all []EventType)` and
`outbox.Schema(all, name)`; the command `event schema` and `make generate` (the copy to
`docs/reference/events/`) take the list from the modules. The enum `EventType` of the OpenAPI document and
the constraint of migration 0017 are not touched: a module that adds a type adds it to the document, as it
adds its operations.

### 5.5 `admin` split

The line is the owner of the operation (§5.6): 107 operations stay in `internal/kernel/admin`, 72 move to
`internal/modules/llmgateway/gwadmin` with their files and tests. Three things make the cut possible.

**The kit.** What a handler of either side needs is exported by `admin` (D-6):

```go
// Base is what the handlers of the administration API share. The kernel's server and a module's embed it.
type Base struct{ /* db, logger, clock, pin, default currency, zones, parts: unexported */ }
func NewBase(o BaseOptions) (*Base, error)
```

with, as exported methods and functions, exactly what the moved files use today: the transaction helpers
(`InTenantPath`, `InPlatform`), the request state (`RequestID(ctx)`, `PrincipalOf(ctx)`), the audit builders
(`TenantEvent`, `PlatformEvent`), the cursor, the errors (`ErrNotFound`, `ErrConflict`, `ErrInvalidState`,
`Invalid(field, message)`, `InvalidState(…)`), the export stream helper with its counter, and the small pure
helpers. The starting inventory is the table of §12; the final list is the doc comment of `admin/kit.go`. A
helper that only the gateway's files use moves with them; one that only the kernel's use stays unexported.

**Errors.** A module's handler returns a kit error or an `*adminapi.RequestError` with the problem code; the
kernel's error hook no longer names `catalog.FetchError`, `catalog.ErrDatasetInvalid`, the rejected
credential or the unavailable validation: `gwadmin` maps them before it returns. The code, the status, the
headers and the log lines of every case stay what they are (the existing suites assert them). The case of
`vault.ErrUnavailable` and its line "credential cannot be sealed" stay in the kernel: the error is the
kernel's.

**Hooks and one port.** The kernel's own operations call the gateway at five points today. Each becomes a
function a module registers in its `admin.Part`; the kernel calls those of every part in the order of the
list, and nil means nothing to do:

```go
type Part struct {
	Owner  string
	Routes adminapi.Routes
	Hooks  Hooks
}

type Hooks struct {
	// CheckVirtualKey runs in the transaction that issues a virtual key: what the key says about the
	// module's resources (the pinned credential, the models) is valid, or a kit error.
	CheckVirtualKey func(ctx context.Context, tx store.Tx, id tenant.ID, credentialID string, models []string) error
	// VirtualKeyDetail adds to the detail of the audit record of a new key what the module knows about it.
	VirtualKeyDetail func(ctx context.Context, tx store.Tx, detail map[string]any, models []string) error
	// SubjectRemoving runs first in the transaction that revokes a virtual key or deletes a subject mapping or
	// a token issuer, before anything else is read or written: the gateway takes the lock of its limit rules
	// there, so the lock order is that of v0.4.
	SubjectRemoving func(ctx context.Context, tx store.Tx) error
	// SubjectRemoved runs in the transaction that revokes a virtual key or deletes a subject mapping or a
	// token issuer; what it returns is merged into the detail of the audit record of the removal.
	SubjectRemoved func(ctx context.Context, tx store.Tx, r SubjectRemoval) (detail map[string]any, err error)
}

// Zones is the calendar the kernel needs for the time zone of a tenant: a port the kernel declares.
type Zones interface {
	Canonical(zone string) (string, error)                        // the zone's name, or an error
	NextChange(inForce string, now time.Time) (time.Time, error)  // when a change of zone takes effect
}
```

| Point today (kernel file → gateway code) | After |
|---|---|
| `virtual_keys.go` → `GetCredential`, `checkVisibleRefs` | `Hooks.CheckVirtualKey` |
| `virtual_keys.go` → `addRefs` | `Hooks.VirtualKeyDetail` |
| `virtual_keys.go`, `subject_mappings.go`, `token_issuers.go` → `LockLimitRules` | `Hooks.SubjectRemoving` (added during the build, see "As built") |
| `virtual_keys.go`, `subject_mappings.go`, `token_issuers.go` → `deleteSubjectRules` | `Hooks.SubjectRemoved`; the gateway returns `{"limit_rules_deleted": n}` and writes its `limit.delete` records |
| `tenants.go`, `convert.go` → `checkZone`, `setTimeZone`, `tenantTimeZoneOut` (through `limits.Zones`) | the logic stays in the kernel (the columns are the tenant's) over `admin.Zones`; `limits.Zones` implements it; `Base.SetTimeZone` is in the kit for the gateway's two time-zone operations |
| `platform_issuers.go` → the function `delete_platform_issuer_limit_rules` | unchanged: a function of the shared history, called by the kernel's statement (D-18) |

`admin.Zones` is required by `NewBase` (as `Options.Limits.Zones` is today). The test seam
`afterRuleDeletion` (T-714) moves to `gwadmin` with the code that calls it. A cross-call that the compiler
finds and this table does not hold is resolved by the kit, by moving a helper to the side that uses it, or is
raised; a fifth hook is a question to the maintainer, not an implementer's choice.

`admin.New(o)` builds the kernel's server over `o.Base` and the handler with
`adminapi.NewRouter(hooks, adminapi.KernelRoutes(s), parts[0].Routes, …)`. It refuses to start when an
operation of the document has no route or two: the API is one document, and a binary serves all of it.
`admin.Options` loses `Validator`, `Snapshot`, `Refresh`, `Limits.OnUnknownPrice` and `Limits.Ledger`.

The rule that the administration plane never opens a credential holds on both packages: neither names
`credentials.Opener` (T-R142, the subtest of T-R35).

### 5.6 One OpenAPI document, an owner per operation

The label is on the **tag** (D-7): every operation has exactly one tag (verified, §12), and a tag is a group
of operations of one owner.

```yaml
tags:
  - name: tenants
    x-pandokos-owner: kernel
  - name: credentials
    x-pandokos-owner: llm-gateway
```

- 26 lines are added to `api/openapi/admin.v1.yaml`; nothing else in the document changes. A specification
  extension on a Tag Object is valid OpenAPI 3.1 and is ignored by client generators, as
  `x-pandokos-permission` is.
- Owners: `llm-gateway` for `credentials`, `tenant-credentials`, `catalog`, `prices`, `tenant-prices`,
  `model-access`, `usage`, `limits`, `platform-limits` (72 operations); `kernel` for the other 17 tags (107).
- `internal/apigen` refuses a tag without the extension, an owner that is not `kernel` or kebab case, and an
  operation with no tag or more than one. It emits `Operation.Owner`; one interface per owner
  (`KernelServer`, `LlmGatewayServer`: the owner's name in Pascal case) with `Server` as their union; and

  ```go
  type Routes struct{ /* owner, and one function per operation: unexported */ }
  func KernelRoutes(s KernelServer) Routes
  func LlmGatewayRoutes(s LlmGatewayServer) Routes
  // NewRouter serves the routes given; it panics when an operation has none or two.
  func NewRouter(h Hooks, routes ...Routes) http.Handler
  // NewHandler is NewRouter with every owner's routes over one Server: for the tests and the fakes.
  func NewHandler(s Server, h Hooks) http.Handler
  ```

  The generated decoding and validation of each operation move from one `switch` into the function of its
  route, unchanged. The client, the types, `Operations` (same order) and `Match` do not change.
- An operation's permission belongs to the operation's owner (T-R141): the label and the catalogue cannot
  disagree.
- `docs/reference/admin-api.md` names the extension beside the others. The SDK suites (`make test-sdk`) run
  against the document and must pass unchanged.

### 5.7 Declarative export and apply

`declare` stays a client of the administration API. The document keeps its format: same members, same order,
same texts of every error. It stops being one struct:

```go
// Section is one top-level member of a document of a kind.
type Section struct {
	Key   string      // "providers"
	Kind  string      // KindPlatform or KindTenant
	Order int         // its place among the members of an exported document (D-3)
	New   func() any  // a pointer to the empty value the member decodes into, with known fields only
	Validate func(d *Document, v any) error
	Read     func(ctx context.Context, c *adminapi.Client, st *State) error // the current state it needs
	Steps    []Step                                                          // what it adds to a plan
	Export   func(st *State) (v any, leftOut []string)                       // nil: the member is omitted
}
type Step struct {
	Order int // its place among the steps of a plan (D-3)
	Plan  func(p *Planner, st *State, v any) error
}
```

- `Document` holds `Pandokos`, `Kind`, `LeftOut` and the decoded members by key; `declare.Get[T](d, key)`
  reads one. Its YAML decoding offers each key to the section of that key and kind, and refuses any other
  with the text the decoder gives today for an unknown field; its encoding writes the members by `Order`.
- `Planner` exports what the steps use (`Create`, `Update`, `Conflict`, `NotInDocument`, the references by
  name that a later step needs from an earlier one, the options); `State` is a store of what the sections
  read, by key, so that a section of the gateway reads the service accounts the kernel's section read.
- `Parse`, `Diff`, `Apply`, `Export` take the sections: `declare.New(sections []Section)` returns the value
  whose methods they become; `internal/cli` builds it from the list of modules.
- Owners: the kernel keeps `tenants`, `platform_issuers`, `roles`, `service_accounts`, `token_issuers`,
  `subject_mappings`, `event_destinations`; `gwdeclare` gets `providers`, `models`, `model_grants`,
  `price_overrides`, `platform_limits`, `settings`, `model_restriction`, `limits`, `price_lists`. `settings`
  has two steps, as today: the time zone and the metadata keys first, the active currency last.
- The proof is byte equality with v0.4: the exported YAML of both kinds and the lines of four plans, from the
  fake of the existing tests (fixtures of plan A, T-1390), and the existing tests with their assertions.

### 5.8 Tenant export

`tenantexport.Kind` gains `Order` and how it is read:

```go
type Kind struct {
	Name, File, Def string
	Order int
	List  string // the list operation whose pages are the file; or
	Write func(ctx context.Context, c *adminapi.Client, tenant string, w *File, m *Manifest, win Window) error
}
```

The kernel keeps `service_account`, `virtual_key`, `token_issuer`, `subject_mapping`, `platform_issuer`,
`member`, `role`, `support_action`, `audit_event`; the module's `ExportKinds()` are `settings`, `credential`,
`limit`, `platform_limit`, `limit_event`, `price_list_version`, `usage_record`. `Write` takes
`Options.Kinds`. The manifest, the files, their order and the schema `tenant-export.v1.schema.json` are byte
for byte those of v0.4 (T-1392); `apigen` takes the kinds from the list to write the schema.

### 5.9 Deletion

The erasure of a tenant is a state machine in the database: `tenant_erasure_step` and the functions it calls,
written by migrations 0016, 0019 and 0020. It removes the rows of every table of the shared history, of both
owners, and it is not changed: changing it needs a migration, and no table is outside it today (D-10).

What the contract adds is for a table created after the boundary. `lifecycle.Deleter` gets
`Erasers []Eraser` (`Owner`, `Erase`), filled from `Lifecycle.Erase` of the modules in reverse order of the
list. In `Deleter.tenant`, inside the transaction of each call of the step function and after it answered:

| Answer of the step function | The deleter then |
|---|---|
| `scheduled` | calls no eraser: the deletion has not begun, and the grace period protects the data |
| any step name, `settling` | calls every eraser with `Batch`; the result is not looked at |
| `done` | calls every eraser; if one reports rows left, the transaction is rolled back with an error of class `module_residue`: the deletion stays at `complete` and the next pass tries again |

So a module's rows are removed in the transactions of the erasure, rows written late are removed at the
last step, and a deletion is never `completed` in a transaction after which a module still holds rows of
the tenant. With no eraser (today) the deleter issues the same statements as before (T-1393 compares them
through the recording proxy of the existing tests). The comment of `Deleter` ("it holds no statement that
writes a tenant's rows") stays true: the statements are the modules'.

`module.Check` cannot see the database; a database test holds the rule that makes a nil `Erase` safe: every
table of a module that has a `tenant_id` column is named by `tenant_residue()` or the module has an eraser
(T-1393, last block).

### 5.10 Move between cells

`tenantmove` keeps the mechanism (bundle, manifest, copy, compare, release) and the kernel's 39 tables. What
is the gateway's becomes its part:

```go
// Part is what one owner brings to the move.
type Part struct {
	Owner   string
	Tables  []Table             // Table gains Order: its place in the import order (D-3)
	Columns map[string][]string // tables whose columns the move reads by position, with what it expects
	Manifest     func(ctx context.Context, tx pgx.Tx, m *Manifest) error                 // at export
	BeforeImport func(ctx context.Context, conn *pgx.Conn, m *Manifest) error            // e.g. partitions
	Preflight    func(ctx context.Context, p *Preflight) error                           // refusals before the import
	AfterImport  func(ctx context.Context, tx pgx.Tx, o ImportOptions, rep *ImportReport) error
	CheckSecrets func(dir string, open func(d vault.Domain, keyVersion string) (*vault.DataKey, error)) (int, error)
	Masked       func(table string, withoutSecrets bool) []string                        // columns not compared
}
```

| In `tenantmove` today | Goes to `gwmove` as |
|---|---|
| 18 entries of `Inventory`; `modelsOfTenant`, `providersOfTenant` | `Part.Tables` |
| `columnsCredential` | `Part.Columns` |
| `sqlUsageRange` and the member `usage` of the manifest | `Part.Manifest` (the member stays in the kernel's struct: it is the format of the bundle, which the kernel carries and does not read) |
| `ensurePartitions` | `Part.BeforeImport` |
| the clashes of `provider`, `provider_endpoint`, `model`; `dependenciesThere` | `Part.Preflight`, `Part.AfterImport` |
| `sqlRevokeCredentials` and its line of `LeftBehind` | `Part.AfterImport` |
| `checkSecrets` (opens each sealed credential of the bundle and compares its fingerprint) | `Part.CheckSecrets` |
| the mask of `provider_credential` in `compareBundle` | `Part.Masked` |

- `Inventory` becomes `tenantmove.Inventory(parts []Part) []Table`: the kernel's tables and the parts',
  sorted by `Order`. Every entry point (`Export`, `Import`, `Verify`, `Release`, `Rewrap`) takes
  `Parts` in its options; `cmd/pandokos/tenantmove.go` fills them from the list of modules.
- `CheckSecrets` is the one place where module code touches a `*vault.DataKey`: the move runs offline on the
  text of a bundle, with the key provider of the operator, where there is no database for an unsealer. The
  callback is given by the kernel, opens only in the domain asked, and is the exception T-R143 names (D-11).
- The manifest and the files of a bundle are byte for byte those of v0.4 for the same tenant (T-1394), so a
  bundle written before this sprint is imported after it and the other way round.
- `tenantmove` still imports `config` (kernel → shell, allowed; 14.1 §11): not changed.

### 5.11 Ports between modules

No port exists yet: there is one module. The mechanism is fixed now so that epic 16 does not invent it (D-19):

1. The consumer declares the interface in its own package, in its own words, and a null implementation
   beside it.
2. The consumer's `Options` has a field of that interface; nil means the null implementation.
3. The provider module offers a constructor of the adapter (`pseudonymization.ForLLMGateway()`), in its own
   package; it imports the kernel and nothing of the consumer: the interface is satisfied structurally.
4. `cmd/pandokos/modules.go` connects them, and is the only place that names both.

T-1384 holds the four points with two modules that exist in the test; the import rule (T-R128) already
refuses a module that imports another.

### 5.12 Migrations per owner

**The directories.** `internal/kernel/store/migrations/sql/` holds 0001 to 0020, the shared history, and the
kernel's later migrations. A module has `internal/modules/<package>/migrations/sql/` with a package
`migrations` that embeds it and a `migrations.sum` of its own files. `llm-gateway` gets the directory now,
with a `README.md` that states the rules below and no SQL file: its next migration has a place, and the
build that the upgrade suite makes can put a synthetic one there.

**One ledger, one sequence (D-15).** The table `schema_migration`, its key (`version`), its rows and their
checksums do not change, and no migration is added. The rule of rolling upgrades (the header
`pandokos:compatible-from K`, sprint 8.2) counts in schema versions, so the version stays one sequence
across owners: the number in a file name is the schema version, whichever directory the file is in.
`module.Migrations` reads each directory with `migrate.Read`, concatenates and sorts by version, and
refuses: a version used twice (it names both files), a gap, a module file numbered 0020 or lower. The kernel's
directory is read the same way, so a kernel file may follow a module's (the kernel's directory alone then has a
gap); the checks are on the merged list.

**"The kernel's first, then each module's in the order of the composition root" (K-5).** With one sequence
the order of application is the order of the numbers, so the rule is a rule on the numbers: among the
migrations added since the previous release (`test/upgrade/PREVIOUS`), the kernel's have the lowest numbers,
then each module's in the order of the list. So every upgrade applies the kernel's first, and a fresh
installation applies the same sequence that every upgraded installation went through. A repository test
holds it (T-R140), with two more: after 0020 a file of the kernel names no table of a module, and a file of
a module creates, alters or drops only tables that the map gives to that module (it may reference a kernel
table in a foreign key). O-1 puts this reading to the maintainer, with the alternative of a ledger per
owner.

**The schema check (OPS-09, D-16).** `store.Check`, the readiness check and `migrate.ReadStatus` take the
merged list and are otherwise unchanged: an instance refuses a ledger that is not the list of its binary,
with the tolerance for a newer compatible schema of sprint 8.2. A binary built without a module whose
migrations a database holds sees a newer schema and applies that rule; nothing new is decided here.

**The proof.** T-1397: the ledger of a fresh database of this tree is, row for row (version, name,
checksum), the `migrations.sum` of v0.4.0 (a fixture taken with `git show`, plan A). T-1396: a probe module
with one migration is applied after the kernel's, gets row 21, and the check passes with it and refuses
without it as sprint 8.2 says. T-1398 (upgrade suite): after the upgrade from v0.4.0 the ledger has the same
20 rows with the `applied_at` and `pandokos_version` they had before, and the credentials open (T-1130 to
T-1133). `make next-binary NEXT=module` builds this tree with the synthetic migration in the module's
directory, and the rolling tests run with it once (plan D).

### 5.13 Statements per owner

- `sqlc.yaml` has two entries with the same `schema` (the migration directories that hold a file) and
  `omit_unused_structs: true`: the kernel's (`internal/kernel/store/queries`) and the module's
  (`internal/modules/llmgateway/queries`, package `queries`, its SQL in `sql/` beside it). 109 statements move
  (the files `catalog`, `credentials`, `limits`, `prices`, `reports`, `tenant_prices`, `usage`, less the 10
  that are the kernel's by the rule below, which go to kernel files; plan C6 has the list by name).
- The rule, checked on the SQL of the two directories and on the SQL string literals of non-test Go files
  (T-R139), and never on migrations 0001 to 0020:
  1. The kernel names no table of a module.
  2. A module writes (`INSERT`, `UPDATE`, `DELETE`, `COPY … FROM`) only its own tables.
  3. A module may read, in its own statements, the kernel tables its rows point at: today `tenant`,
     `virtual_key` and `subject_mapping` (§12). The list is a literal of the test; adding to it is a
     decision.
  4. A statement that only calls a function belongs to the owner of the package that calls it.
- A statement on a kernel table that carries a setting of the gateway (`SetTenantTimeZone`,
  `SetTenantActiveCurrency`, `CountUsablePins`, …) is the kernel's; the gateway calls it through the kernel's
  package `queries`: "other code asks the owner through its interface" (KRN-04).
- **What the shared history keeps (D-18).** Recorded in ADR 0088 and held by T-R144 as closed lists that no
  later migration may extend: four groups of columns of the gateway on kernel tables
  (`tenant.time_zone*`, `tenant.active_currency*`, `virtual_key.credential_id`, `virtual_key.models`), and
  the functions of 0001 to 0020 whose body names tables of both owners (eight by the script of §12:
  `delete_platform_issuer_limit_rules`, `deleted_tenant_retention`, `platform_retention`,
  `tenant_erasure_access`, `tenant_erasure_configuration`, `tenant_erasure_secrets`,
  `tenant_outbox_retention`, `tenant_retention`). They are not exceptions to the import rule and not mixed
  packages; they are why "only the owner writes a table" is claimed for what is written from here on.

### 5.14 The map, the ratchet and the linter with empty lists

- `docs/architecture/ownership.yaml`: `mixed: []` and `exceptions: []`, with a comment that the keys stay so
  that a later entry is visible as a change of the file; the new packages of §4; the header names this
  sprint's tests.
- T-R129: both literals are empty maps; the comment says that an entry now needs an amendment of ADR 0088.
  `validUntil` of `test/ownership` accepts no sprint.
- `.golangci.yml`: the line `"!**/internal/kernel/admin/**"` leaves the kernel rule (T-R130 requires it once
  the exceptions are gone). New rules, with texts in plan C7: `gwadmin-never-opens` (as `admin-never-opens`),
  `perm-is-a-leaf` and `events-is-a-leaf` (they import the kernel's `authz` or `outbox` and nothing else of
  the product), `module-contract-is-kernel` (nothing under `internal/modules/**` imports
  `internal/kernel/store/migrate`). The rules that deny `credentials` to a package keep their content.
- `test/ownership.MigrationTables` reads the kernel's directory and each module's; T-1371 then also holds
  that a table created in a module's directory is the module's in the map.

## 6. Isolation, permissions, security

- **No key leaves the kernel.** §5.3; T-R143 on the selectors, T-1381 on what is printed. The labels of
  v0.4 are written once, in `domain.go`.
- **Domain separation.** A value sealed in one domain does not open in another for the same tenant, record
  and key version: the associated data differ, and, for domains made by `NewDomain`, the key differs too
  (T-1378). The two domains of v0.4 share the encryption subkey and are separated by the label alone, as
  they have been since v0.2 (D-13).
- **Tenant isolation.** No statement changes; the moved statements run in the same sessions with the same
  database roles. The isolation suite (`test/isolation`) passes unchanged but for import paths.
- **Authorization.** `authz.Decide` and the catalogue's content do not change (T-1385; the role matrix
  tests). A permission declared after the catalogue was read is a panic at start, not a silent hole.
- **The administration plane** opens no credential on either side (T-R142).
- **Deletion.** An eraser never runs before the deletion began (T-1393); a module cannot make a deletion
  complete early, only hold it back.
- **Secrets in output.** No new log line or error text carries a value. `Domain.String()` is a label. The
  hooks receive identifiers, never secrets. Canary tests: T-1381 (vault), and the existing canary suites of
  `admin` and `tenantmove`, which move with their code.
- **Fixtures.** Those of plan A hold synthetic names and canaries, no key; `make secrets` passes.
- **The probe module** (`test/probe`) is imported by test files only (T-R138); its table exists only in the
  databases of the tests that build it.

## 7. Test infrastructure and CI

- `test/probe`: a module with one permission, one migration (a table with `tenant_id`, row-level security and
  the trigger `tenant_open`, like `test/upgrade/next/probe.sql`), one event type, one section, one export
  kind, an eraser and a move part. `dbtest` gets an option to build a database with it.
- `make generate` runs `sqlc` over both entries and copies the event schemas of both owners; `GENERATED`
  gains `internal/modules/llmgateway/queries`. `make migrations-sum` writes one file per directory that holds
  SQL. `make next-binary` accepts `NEXT=module`.
- No new CI job. The upgrade job builds the third next binary; the workflow file gets its one line (plan D).
- The linter needs the binary built with the Go of the tree, as in 14.2 (plan "Environment").

## 8. Decisions

Recorded in ADR 0088 (amendment of plan E1) unless the last column says otherwise.

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | The contract is `internal/kernel/module`: one interface of declarations and one `Register`; `Kernel` holds only what is not a package function. Sections, export kinds and the lifecycle are part of it, beyond the sketch of §8 of the proposal | The four mechanisms the epic names need them; a module value that is cheap and static serves the command line, the generators and the tests | 0088 |
| D-2 | The list is built in `cmd/pandokos/modules.go`; generators and test helpers build their own one-line list | `cmd/pandokos` cannot be imported; a shell package that exists to hold one line is more than the line | 0088 |
| D-3 | A list that installations see in a fixed order keeps the order of v0.4: its items carry a number, unique across owners; fixtures written from the v0.4 code hold the order | The four lists mix owners today; "kernel first, then modules" would change the catalogue, the documents, the export and the bundle (KRN-10). One integer per item is the whole mechanism | 0088 |
| D-4 | Permissions are declared at `init` by the package that defines them (`authz.Declare`); a permission names the built-in roles that hold it; the ten roles stay the kernel's | `authz` is consulted by package functions in twenty packages; a catalogue built at `init` needs no set-up in any binary or test, and is checked against the contract at start | 0088 |
| D-5 | Event types are values (`outbox.EventType`) held by their owner; the kernel's functions take the list | The command line prints schemas without a database; the list comes from the modules | 0088 |
| D-6 | `admin` is split by the owner of the operation; the kernel's package exports a kit; the kernel's own operations reach the gateway through four hooks and one port (`Zones`), all declared by the kernel; a module maps its own errors | The smallest surface that removes the four imports; hooks are named after what happens in the kernel, not after the gateway | 0088 |
| D-7 | The owner of an operation is the `x-pandokos-owner` of its one tag; the generator emits a server interface and routes per owner; `NewHandler` stays for tests | 26 lines instead of 179; a new operation cannot be left without an owner; clients ignore the extension | 0088; history on 0017 |
| D-8 | A declarative document is a list of sections; format, order and texts are those of v0.4 | §5.3 of the proposal; byte equality is the acceptance test | 0088 |
| D-9 | A kind of the tenant export says how it is read; the list comes from the modules | as D-8 | 0088 |
| D-10 | The erasure of the shared history is not changed. A module with a table outside it gives an eraser, called in the transactions of the erasure once the deletion has begun; a deletion does not complete while an eraser reports rows | No migration; the grace period is never at risk; `llm-gateway` needs no eraser | 0088 |
| D-11 | The move takes parts: tables with their place in the import order, and seven functions for what only the owner knows. `CheckSecrets` receives a callback that opens in one domain: the one place where module code holds a `DataKey`, offline | The bundle is text on a disk and the operator's key provider: there is no unsealer to ask | 0088 |
| D-12 | A sealer or an unsealer is bound to one domain when built; the method signatures of 14.2 stay. `Fingerprint` is on the unsealer | The caller cannot pass the wrong domain per call; the diff of the callers is one line each; T-1373 and T-1374 keep their assertions | 0088; history on 0008, 0033 |
| D-13 | The labels of v0.4 are a table in `domain.go`. The kernel's webhook secrets share the encryption subkey of the provider credentials and are separated by the label of the associated data alone; that is the format of v0.2 to v0.4 and is kept | Changing it is a re-encryption, which KRN-07 and KRN-10 forbid; the separation that matters (a value of one domain does not open in the other) holds and is tested | 0088; history on 0033 |
| D-14 | No further kernel package is marked internal. A repository test forbids module code the names that would give it a key or the migrator | The composition root builds the key providers from the configuration and the test helpers build them and the migrator; a Go `internal` directory shuts both out, and a kernel constructor that hides them is a refactoring of `cmd/pandokos` with no user. The test protects what the directory would | 0088 |
| D-15 | One ledger and one sequence of versions; a directory per owner; no migration in this sprint | KRN-10; the rolling rule of sprint 8.2 counts schema versions; a ledger per owner needs a migration of the ledger and a second dimension in that rule | 0088 |
| D-16 | The schema check is unchanged and runs over the merged list | OPS-09 says "the schema it does not match"; the list of the binary is the schema | 0088 |
| D-17 | Statements are generated per owner; the rule of §5.13 is checked on SQL text; a module reads the kernel tables its rows point at and writes none | "Only the owner writes" is checkable; a join to the referenced row is how a foreign key is used, and wrapping each in a kernel call would change statements that are tested and tuned | 0088 |
| D-18 | The shared history is not split: four groups of gateway columns on kernel tables and eight functions over both owners' tables are recorded as closed lists | They cannot change without a migration of structure and data, which nothing asks for | 0088 |
| D-19 | A port is an interface and a null implementation in the consumer, an option of the consumer, an adapter built by the provider, connected in `modules.go` | K-6; fixed before the first port so that epic 16 does not choose | 0088 |
| D-20 | `Registrar.Job` exists and is proved with the probe module. The gateway's existing jobs and its inference listener stay wired by the composition root | They are built from the shell's configuration beside the listener, the counter stores and the telemetry sources; moving them is a refactoring of start and shutdown with no second user yet | 0088 |
| D-21 | No cache of opened values in the kernel; `credentials.Opener` keeps its own | O-7 of 14.2: the broker of epic 15 is the second user that can show what is common | none |
| D-22 | The keys `mixed` and `exceptions` stay in the map, empty; the ratchet holds two empty lists | A later entry shows as a change of the file and of the test | 0088 |
| D-23 | No string changes: error texts and their prefixes, log messages and fields, metric names, configuration keys, audit actions and details, plan lines | KRN-10 | none |
| D-24 | The work is cut into parts that are separate commits; the tree builds and the suites named in the plan pass after each; C2, C5 and C6 get a second review | A change of this size is reviewable only part by part; the three parts touch keys, deletion and migrations | none |

## 9. Tests

Levels: **U** unit (no database); **D** needs the test database; **R** repository test; **X** upgrade suite.
IDs continue from T-1377 and T-R136 (verified free, §12).

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1378 | `TestKeyDomains` (`vault`, `domain_test.go`) | U | `NewDomain` gives the labels of §5.3 for a new domain and the table's for the two of v0.4, compared with literals written in the test; it refuses the bad and the reserved names. With one data key, tenant, record and version: a value sealed in domain A opens in A and, in B, fails with `ErrUndecryptable` (through `Unsealer`: cause `authentication`), for A and B new, and for each pair with a domain of v0.4; the fingerprints of one value in A and B differ; `Fingerprint` in a domain without one is an error; a zero domain is refused by `NewSealer`, `NewUnsealer` and `NewDataKey` | KRN-07 |
| T-1379 | `TestV04LabelsThroughTheDomain` (`vault`) | U | From `v0.4-sealed.json`: every credential opens through an `Unsealer` of `llm-gateway/provider-credentials` and `Fingerprint` gives the fixture's fingerprint; the webhook secret opens through `OpenSecret`; no credential opens through an unsealer of any other domain, and the webhook secret does not open as a credential | KRN-07, KRN-10 |
| T-1380 | `TestDestroyedDataKeyErasesEveryDomain` (`lifecycle`, DB) | D | Values sealed for one tenant in three domains (two new, one of v0.4), in rows of the probe table and of `provider_credential`; the deletion runs to `done`; after it `tenant_data_key` has no row of the tenant and every `Unseal` of a value kept by the test fails with cause `data_key_missing`, with a fresh unsealer and with one that held the key and was invalidated | KRN-07 |
| T-1381 | `TestDomainsPrintNothing` (`vault_test`) | U | As T-1377, per domain: a canary sealed, unsealed and fingerprinted with a debug logger; failures of each cause. No log, error text or formatting of the sealer, the unsealer, the domain or an error holds the canary or a byte form of a key; `Domain` formats as its label | KRN-08 |
| T-1382 | `TestUnsealerPerDomain` (`vault`) | U | Two unsealers of two domains over one counting provider: each unwraps once per tenant and lifetime; `Invalidate` of one does not empty the other; the contract of T-1375 holds for a new domain (the subtests are run for both) | KRN-08 |
| T-1383 | `TestCheck` (`module`) | U | Each refusal of `module.Check` with its text, over small fake modules; the real list of one module passes; `Kernel` and `Registrar` are used by a fake `Register` that registers a part and a job | KRN-06 |
| T-1384 | `TestOptionalPort` (`module_test`) | U | The four points of §5.11 with two modules of the test: connected, the consumer calls the provider's adapter; not connected, the null implementation runs and the consumer's result is what it is without the provider; neither package imports the other | KRN-05 |
| T-1385 | `TestCatalogueOfV04` (`perm_test`) | U | `authz.Catalogue()` (names, scopes, descriptions, flags, in order) and `authz.Roles()` (names, scopes, members, descriptions, permissions, in order) equal `test/fixtures/v0.4/catalogue.json`; every permission has an owner, 43 `kernel` and 24 `llm-gateway`; ranks are unique. In a subtest that runs in a child process: `Declare` panics after the catalogue was read, for a name or rank declared twice, for an unknown role and for a role of the other scope | KRN-06, KRN-10 |
| T-1386 | `TestEventTypesPerOwner` (`events_test`) | U | The names of the kernel's and the gateway's types together are the nine of v0.4 (`test/fixtures/v0.4/event-types.txt`); each schema is valid JSON whose `$id` or type constant names its type; `outbox.Schema` finds each and refuses a path | KRN-06 |
| T-1387 | `TestRoutesPerOwner` (`adminapi_test`) | U | Every operation has an owner; `KernelRoutes` and `LlmGatewayRoutes` together hold every operation once; `NewRouter` panics for a missing and for a doubled operation and names it; a request for each operation reaches the server that owns it and no other; the responses of `NewRouter` over two servers and of `NewHandler` over their union are equal for the cases of the existing table | KRN-06 |
| T-1388 | `TestComposedHandler` (`test/apitest`) | D | The handler built as `cmd/pandokos` builds it answers every operation of the document with something other than the problem `not_found` of an unknown route; `admin.New` with the gateway's part missing fails with an error that names the first operation without a route; with the probe's part and operation added to a copy of the routes it serves both | KRN-06 |
| T-1389 | `TestAdminHooks` (`admin_test`) | D | With recording hooks in a second part: `CheckVirtualKey` and `VirtualKeyDetail` run in the transaction of `createVirtualKey` (an error rolls the key back and is the response); `SubjectRemoving` runs first in each of the three removals; `SubjectRemoved` runs for a revoked key, a deleted mapping and a deleted token issuer with the identifiers and cause of §5.5, its detail is in the audit record, its error leaves the subject in place; with no hooks the three operations succeed. `Zones`: an unknown zone is refused with today's field error | KRN-06 |
| T-1390 | `TestDeclareOfV04` (`declare_test`) | U | Over the fake of the existing tests, filled as plan A fills it: the exported YAML of a platform and of a tenant, and the lines of four plans (empty target, equal target, differing target, conflicting target) equal the files of `test/fixtures/v0.4/declare/`, byte for byte | KRN-10 |
| T-1391 | `TestSections` (`declare_test`) | U | An unknown member is refused with the text of v0.4 (a literal); a key or an order declared twice is refused when the sections are assembled; with the probe's section added, its member is parsed, planned at its order, applied and exported, and no file of `declare` names it | KRN-06 |
| T-1392 | `TestTenantExportOfV04` (`tenantexport_test`) | U | Over the fake of the existing tests with a fixed clock: the manifest (but `created_at`) and every file equal `test/fixtures/v0.4/tenant-export/`; the schema file is unchanged; with the probe's kind, its file is written at its order and listed | KRN-06, KRN-10 |
| T-1393 | `TestDeleterCallsTheModules` (`lifecycle_test`) | D | With the probe module and its eraser: during the grace period the eraser is never called and the rows stay; after the start it is called in the transaction of each step (seen through the recording proxy) and the rows go; an eraser that reports rows at `done` holds the deletion at `complete`, counted as failed with class `module_residue`, and the next pass completes it; rows written by a transaction that began before the deletion are gone at `done`; an eraser's error rolls the step back. With no eraser the statements of a whole deletion are those of the list in the test (written from the unchanged code in part A). Last block: every table with a `tenant_id` column whose owner is a module is named in `tenant_residue()` or the module has an eraser | KRN-06 |
| T-1394 | `TestMoveOfV04` (`tenantmove_test`) | D | The fixture tenant of the existing tests exported with a fixed clock: `Inventory(parts)` has the 57 names of `test/fixtures/v0.4/move/inventory.txt` in order with their classes; the manifest's files, classes and row counts equal the fixture's; a bundle exported by this tree imports, verifies and releases (the existing tests); with the probe's part its table travels at its order, and `--without-secrets`, the preflight and the secret check call the part's functions | KRN-06, KRN-10 |
| T-1395 | `TestMergedMigrations` (`module`) | U | `Migrations` over in-memory file systems: sorted by version across owners; refuses a doubled version naming both files, a gap, a module file at 0020 or lower; a nil file system is no migration; the real list is the kernel's 20 | KRN-09 |
| T-1396 | `TestModuleMigration` (`module_test`, DB) | D | A database migrated with the probe module: its migration is applied after the kernel's and is row 21 of the ledger with its checksum; `store.Check` passes with the list that holds it; a binary's list without it sees a newer schema and follows the rule of sprint 8.2 (refused without the header's permission, accepted with it); a changed checksum is `ErrChecksum`; applying twice applies nothing | KRN-09, OPS-09 |
| T-1397 | `TestLedgerOfV04` (`migrations`) | U | The 20 files of the kernel's directory have the names and checksums of `test/fixtures/v0.4/migrations.sum`, and `migrations.sum` equals it for those lines; the gateway's directory holds no SQL file | KRN-09, KRN-10 |
| T-1398 | `TestUpgradeKeepsTheLedger` (`test/upgrade`) | X | After the upgrade from the previous release: the ledger rows 1 to 20 are identical in every column to what they were before the upgrade, and no row was added; the schema check of every role passes | KRN-10, OPS-13 |
| T-1399 | `TestStatementsMoved` (`llmgateway/queries`, DB) | D | The existing tests of the moved statements (`catalog_db_test.go`, `limits_db_test.go`, `reports_db_test.go`, `tenant_prices_db_test.go` and the gateway's parts of the others) pass in the new package with path changes only; listed here so that the move has an ID | KRN-04 |
| T-1400 | `TestModuleJob` (`cmd/pandokos`) | U | A job a module registers for a role runs when the process has the role and not otherwise, is named in the list of jobs, and stops at shutdown with the others | KRN-06 |
| T-R137 | `TestNoExceptionLeft` | R | The map's `exceptions` and `mixed` are present and empty; `.golangci.yml` has no exclusion in `kernel-never-imports-a-module`; no non-test file under `internal/kernel/` imports a path under `internal/modules/` (read from the files, not from the map) | KRN-03 |
| T-R138 | `TestModuleMatchesTheMap` | R | For the list of one module: `Name()` and the Go package are the map's; `Tables()` equal the map's tables of the module; its permissions carry its name as owner. `llmgateway.New` is called in non-test files by `cmd/pandokos/modules.go`, `internal/apigen` and `internal/permdoc` only; `test/probe` is imported by test files only | KRN-04, KRN-06 |
| T-R139 | `TestStatementsPerOwner` | R | The four rules of §5.13 on the SQL files of both query directories and on the SQL string literals of non-test Go files of each owner; the read list is the literal of three tables; `sqlc.yaml` has one entry per owner with the same schema list, which names every migration directory that holds a file; the generated models of the kernel hold no struct of a module's table | KRN-04 |
| T-R140 | `TestMigrationsPerOwner` | R | One directory per owner; versions unique and without gap across them; a module's files are above 0020; among the files above the highest version of the previous release (read from `local/previous/src` when present, else skipped with a message) the kernel's come first, then each module's in the order of the list; above 0020 a kernel file names no module table and a module file creates, alters and drops only its own; each directory with SQL has a `migrations.sum` that matches | KRN-09 |
| T-R141 | `TestOperationOwners` | R | In the document: every tag has `x-pandokos-owner`, `kernel` or a module of the map; every operation has one tag; the owner of an operation's permission is the operation's owner; `adminapi.Operations` carry the same owners; 107 and 72. The extension is documented in `docs/reference/admin-api.md` | KRN-06 |
| T-R142 | `TestAdminSplit` | R | The kernel's server type has a method for every operation of owner `kernel` and for no other; `gwadmin`'s for every `llm-gateway` one and no other; neither package names `Opener`, `NewOpener` or `OpenerOptions`; `gwadmin` imports of the kernel only public packages; `admin.Hooks` has the four fields of §5.5 and `admin.Zones` the two methods (a fifth is a failing test, to be changed with a decision) | KRN-03, KRN-06 |
| T-R143 | `TestKeysStayInTheKernel` | R | Non-test files under `internal/modules/`: no selector `Wrap`, `Unwrap`, `NewDataKey`, `UnwrapDataKey`, `RewrapDataKey`, `DataAAD`, `GetDataKey`, `CreateDataKey` on the kernel's packages, no method call on a `vault.KeyProvider` value, no type `vault.DataKey` except in the signature and body of the `CheckSecrets` function of `gwmove`; no import of `store/migrate`. The strings `pandokos/vault/v1/`, `pandokos/credential/v1` and `pandokos/webhook-secret/v1` occur, in non-test Go files, in `internal/kernel/vault/domain.go` and `named.go` only | KRN-08 |
| T-R144 | `TestSharedHistory` | R | The functions that migrations 0001 to 0020 leave and whose body names `pandokos.<table>` of both owners are the eight of §5.13; the gateway's columns on kernel tables are the four groups; no migration above 0020 creates or replaces a function that names tables of two owners, or adds to a kernel table a column from a module's directory | KRN-04 |
| T-R145 | `TestTheContractRecord` | R | ADR 0088 names sprint 14.3, K-5, K-6, K-8, K-9, K-10, KRN-04 to KRN-09, `internal/kernel/module`, key domains with the two domains of v0.4, the one sequence of versions, the closed lists of D-18, has no sentence that says exceptions or mixed packages remain, and a history line of this sprint; ADR 0008, 0033 and 0017 have their history line; the README names the security kernel and `llm-gateway` as the first module and links the proposal; the layout block of the overview (§11) names the directories of §4 | KRN-06 |

### Changed tests of earlier sprints

"Path only" means import paths, package qualifiers and path literals change; no assertion does.

| Test | Change |
|---|---|
| T-1373, T-1374 | The fixture is untouched and every assertion stays. Edits: the domain where a `DataKey`, a sealer or an unsealer is built (plan C2 names the lines) |
| T-1375 to T-1377, T-301, T-304, T-305 and the database tests of `vault` and `credentials` | The domain at construction; nothing else |
| T-R135 `TestVaultSplit` | The allowed imports of `credentials` gain `internal/modules/llmgateway/perm` and `internal/modules/llmgateway/queries` and lose `internal/kernel/store/queries` if no kernel statement is left in it; the forbidden selectors are those of T-R143 |
| T-R129 `TestKnownExceptionsOnlyShrink` | Both literals empty |
| T-R128, T-R130, T-R132, T-R134 | Unchanged in code; pass on the new map and linter file. T-R132: the list of packages marked internal is still the one |
| T-R131 `TestKernelBoundaryRecord`, T-R136 `TestTheMoveRecord` | Unchanged; must still pass after the amendment (the amendment adds, and rewrites only the sentences about remaining work; plan E1 checks both tests) |
| T-1369 to T-1372, `TestCheck` of `test/ownership` | `validUntil`; `MigrationTables` over several directories with its own cases |
| The tests of the 72 moved operations in `internal/kernel/admin` (plan C4 lists the files) | Move to `gwadmin` with their helpers; path only. The helpers both sides use go to `test/apitest` |
| T-R35 and the other tests that name `internal/kernel/admin` by path (`imports_test.go`, T-R116) | The subtests that guard the handlers run on both packages |
| The role and permission tests that name `authz.CredentialUse` and the other 23 constants | Qualifier `perm.`; assertions unchanged |
| The tests of `declare`, `tenantexport`, `tenantmove` | The typed members of a document are read with `declare.Get`; the gateway's cases move to `gwdeclare` and `gwmove` or stay where the test spans both owners (a test file may import a module); assertions unchanged |
| `internal/kernel/store/queries/*_db_test.go` | The tests of moved statements move (T-1399) |
| `permdoc_test.go`, `apigen_test.go`, `adminapi_test.go`, `cli_test.go` | The list of modules where they need it; the fakes keep implementing `Server` |
| `cmd/pandokos` role wiring tests (T-R116) | The names and roles of the jobs are unchanged; the test must pass as it is |
| `test/upgrade/*`, `test/repo/rolling_rule_test.go` | The migrations of this tree are read through `module.Migrations`; those of `local/previous/src` as before |

### Requirement coverage

| Requirement | Tests |
|---|---|
| KRN-03 | T-R137, T-R142; T-R128 to T-R130 with empty lists |
| KRN-04 | T-R138, T-R139, T-R140, T-R144, T-1399; T-1371, T-1372 |
| KRN-05 | T-1384; T-R128 |
| KRN-06 | T-1383, T-1385 to T-1394, T-1400, T-R138, T-R141, T-R142, T-R145 |
| KRN-07 | T-1378, T-1379, T-1380; T-1373, T-1374 |
| KRN-08 | T-1381, T-1382, T-R143; T-R21, T-R78, T-R88 |
| KRN-09 | T-1395, T-1396, T-1397, T-R140 |
| KRN-10 | T-1385, T-1390, T-1392, T-1394, T-1397, T-1398; T-1130 to T-1133; plan F2 |
| OPS-09, OPS-13 | T-1396, T-1398; the suite `test/upgrade` |

## 10. Definition of done for this sprint

- [ ] Every test of §9 exists under its name and passes; each failed before its implementation (part B),
      except those that compare with a fixture of v0.4, which passed on the unchanged code (part A).
- [ ] The fixtures under `test/fixtures/v0.4/` were committed before any product file changed and have not
      changed since; `test/fixtures/vault/v0.4-sealed.json` has one commit in its history.
- [ ] The map has empty `exceptions` and `mixed`; T-R129 holds two empty lists; the kernel rule of the linter
      has no exclusion; no file under `internal/kernel/` imports a module.
- [ ] `git diff origin/main -- api/` is the 26 tag lines; `git diff origin/main -- deploy/` is empty; the
      SQL files of 0001 to 0020 and the kernel's `migrations.sum` are byte-identical; the three moved event
      schemas are renames at 100 %.
- [ ] `make generate-check` passes; `docs/reference/permissions.md`, `docs/reference/events/` and
      `docs/reference/tenant-export.v1.schema.json` did not change.
- [ ] The probes of plan F3 fail where they must and are not committed.
- [ ] `make check` passes; the isolation suite passes; `make test-upgrade` from v0.4.0 passes, with the
      module variant of the next binary; `make test-sdk` passes; the image builds and the container suite
      passes.
- [ ] Parts C2, C5 and C6 were each reviewed by a second reviewer before the next part started.
- [ ] ADR 0088 amended with its history line; history on ADR 0008, 0033, 0017; the overview, the data model,
      CONTRIBUTING and the README.
- [ ] `.github/workflows/release*.yml` and `test/upgrade/PREVIOUS` are byte-identical to `origin/main`.
- [ ] The maintainer has decided the open points of §12: O-1 before part C6, O-2 and O-3 before C2, O-5
      before C3, the others before part E.

## 11. Consequences for later sprints

- **Every later sprint.** A new operation gets a tag with an owner; a new permission is declared by its
  owner with a rank; a new statement goes to its owner's query directory; a new migration goes to its
  owner's directory with the next free number of the one sequence, kernel first within a release (T-R140).
  A list that mixes owners is extended with a number, never by position.
- **Epic 13 (organizations).** Everything is the kernel's: migrations in the kernel's directory from 0021,
  handlers in `admin`, statements in the kernel's `queries`, sections and export kinds in the kernel's
  lists. The organization key-encryption key sits between the installation's key and the tenant's data key
  (`DataKeySource`); key domains are below the data key and do not change. Limits and usage totals per
  organization are `llm-gateway`'s and use its migration directory for the first time; the move's parts and
  the erasure then need the organization's tables in the kernel's lists and, for the gateway's new tables,
  either a kernel migration that extends `tenant_residue` and the erasure functions or an eraser (§5.9): the
  sprint that creates the table decides.
- **Epic 15 (credential-broker).** Adds its entry to the map and to `modules.go`, its linter rule, its tag
  owners, its `perm`, its domain `credential-broker/connection-credentials`, its migration directory, its
  eraser and its move part. It is the second user of the contract and may change it (P-2). It decides
  whether the kernel offers a cache of opened values (D-21), whether the wiring of a data-plane listener
  and of jobs moves behind `Register` (D-20), and whether two unsealers of one tenant should share one
  unwrap (O-6).
- **Epic 16 (pseudonymization).** The first port (`Pseudonymizer`, D-19). Its token vault and its blind
  index are one domain: the encryption subkey for the values, the fingerprint subkey for the index. If the
  index needs the whole 32 bytes of the HMAC, `Unsealer` gains a second method; `Fingerprint` keeps its 16.
- **Epic 10 (hardening).** The README's full presentation of the kernel and the modules; the threat model
  per module; a look at the two residues this sprint records: the shared subkey of the two domains of v0.4
  (D-13) and the closed lists of the shared history (D-18). A re-encryption that gives the webhook secrets
  their own subkey would be a rotation job, not a migration.
- **The next upgrade pin.** When `test/upgrade/PREVIOUS` moves to v0.5.0, T-R140 reads the previous
  release's migrations through its own tree layout.

## 12. Risks and open points

### What was verified while designing

At commit `6a6afa3795ba7a787b053436b73b641c0512f3c5`, on 2026-12-11:

| Fact | How |
|---|---|
| The document has 179 operations; each has exactly one tag; 26 tags; grouping tags by the owner of the operations' permissions gives 107 kernel and 72 gateway with no tag that mixes owners | a script over `api/openapi/admin.v1.yaml` with the 24 gateway permissions as input |
| The catalogue has 67 permissions, 24 of them the gateway's; in its order the owners alternate in seven runs | reading `internal/kernel/authz/authz.go` |
| The ledger is one table keyed by `version`, checked as a gapless prefix; the rolling rule compares schema versions | `0001_init.sql`, `store/migrate/compare.go`, `load.go` |
| The labels of v0.4: two HKDF infos, the labels of the associated data of a credential, of a data key and of a webhook secret; the webhook secret is sealed with the encryption subkey of the credentials | `vault/envelope.go`, `named.go` |
| The erasure of a tenant is the function `tenant_erasure_step` and its helpers; `tenant_residue()` lists tables of both owners; the deleter holds one statement | migrations 0016, 0019, 0020; `lifecycle/deleter.go` |
| Of the 301 statements of `store/queries/sql`, classified by the tables they name, the gateway's seven files hold 119, of which 10 name kernel tables only; 10 gateway statements join a kernel table (`tenant`, `virtual_key`, `subject_mapping`); outside `admin`, kernel packages call no gateway statement | a script over the SQL files and the map; `grep` of the callers by package |
| Eight functions left by migrations 0001 to 0020 name `pandokos.<table>` of both owners | a script over the migrations: the last definition of each function, comments removed |
| `declare` and `tenantexport` are clients of the administration API, used by `internal/cli` only; a plan handles `settings` in two places | `grep` of importers; `declare/plan.go` |
| The inventory of the move has 57 tables, 18 of the gateway, mixed in import order; the gateway-specific code outside the inventory is in the eight places of §5.10 | a script over `inventory.go` and the map; `grep` in the other files |
| The cross-calls inside `admin` between the files of the two owners: the five points of §5.5; the kit's starting inventory (about 40 helpers of the kernel's files used by the gateway's) | a script that maps each identifier to its defining file |
| `certbundle` aside, the key providers, the sealer and the migrator are named by `cmd/pandokos` and by `test/dbtest`, `test/vaulttest` | `grep` of `vault.` and of the `migrate` imports outside the kernel |
| The highest identifiers in use are T-1377 and T-R136 | `grep -rhoE 'T-R?[0-9]+' planning docs test internal cmd \| sort -u` |

The kit's starting inventory (kernel-file helpers that the gateway's files use): `inTenantPath`,
`principalOf`, `tenantID`, `stateOf`, `tenantEvent`, `platformEvent`, `inPlatform`, `invalid`, `invalidState`,
`invalidError`, `errNotFound`, `errConflict`, `errInvalidState`, `cursor`, `encodeCursor`, `decodeCursor`,
`encodeFullCursor`, `decodeFullCursor`, `afterID`, `limitOf`, `isNoRowsErr`, `nilIfEmpty`, `utcPtr`,
`fmtTime`, `sameStrings`, `sameTime`, `change`, `nonNil`, `refusal`, `bound`, `recordDataKey`, the export
stream helper and its counter.

Not verified:

- **No code of this design was compiled.** The signatures of §5 were written by reading.
- **`sqlc` with two entries and `omit_unused_structs`.** Not run: plan C6 starts with the run on a copy, and
  stops if a Go file needs a struct the option removes.
- **The generator change** (routes per owner) was designed from the shape of the generated `serve` switch,
  not prototyped.
- **Whether the fake of the `declare` tests fixes the order of read calls.** If it does, the sections must
  read in today's order; the fixtures of part A will show it.
- **The exact list of hooks.** Five points were found by a script on identifiers; the compiler may find
  more (§5.5 says what to do then).
- **The linter**, for the reason of 14.2 §12.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A label, an HKDF info or the layout of the associated data changes while the constants become fields: stored credentials and webhook secrets stop opening | The fixture of v0.4 with T-1373, T-1374, T-1379; T-301 (vectors computed outside the code); T-1378 compares with literals in the test; the upgrade suite opens credentials written by the v0.4.0 binary; C2 is reviewed twice |
| R-2 | The eraser runs before a deletion began, or a deletion completes with module rows left | The table of §5.9 keyed on the answer of the step function inside its transaction; T-1393, the grace-period block first; with no eraser the statements are compared with those of the unchanged code |
| R-3 | The merged list changes what an installation applies or accepts: a ledger mismatch at start after the upgrade | No migration, no checksum change (T-1397, T-R140); `module.Migrations` of one module with no file is the kernel's list, compared in T-1395; T-1398 and the whole upgrade suite |
| R-4 | A list changes order (catalogue, document, export, bundle) and an installation's tooling or a bundle in transit breaks | D-3; the fixtures are written from the unchanged code first and compared after every part |
| R-5 | The split of `admin` changes a response: a code, a header, the order of checks, an audit record | The handlers move, they are not rewritten; the existing database tests of all 179 operations pass with path changes only; hooks run in the same transaction at the same point; T-1389 |
| R-6 | `declare` rewritten around sections plans differently in a case no fixture has | The existing 2,200 lines of tests keep their assertions; four plan fixtures; the gateway's planning code moves as blocks into steps, it is not rewritten |
| R-7 | The contract grows to fit one user and is wrong for the second | It is internal and expected to change (P-2); every mechanism is exercised by a probe module that is not the gateway; what has no second user yet is left out (D-20, D-21) |
| R-8 | Registration at `init` hides a missing permission in a binary that does not link the gateway | `module.Check` at start; `permdoc` output is checked by `make generate-check`; T-1385 |
| R-9 | The size: a part breaks the tree for the next agent | Each part ends with the commands of the plan green; parts are commits; C7 is the only one that removes the safety lists, and comes last |
| R-10 | Hooks become the back door through which the kernel learns the gateway's concepts | Four hooks named after kernel events, one port; T-R142 fixes the set; a fifth needs a decision |
| R-11 | The move's offline secret check gives module code a `DataKey` | One function, one callback bound to a domain, named in T-R143; the alternative is a kernel that knows the gateway's table |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | **Blocks part C6.** KRN-09 says "the kernel's are applied first, then each module's in the order of the composition root". The ledger is one sequence and the rolling rule counts schema versions. Read the sentence as a rule on the numbers of the migrations a release adds (D-15), or give each owner its own sequence? | The rule on the numbers. A sequence per owner needs a migration of the ledger (a key of owner and version), a second dimension in `compatible-from`, in the readiness check and in the output of `migrate status`, and makes a fresh installation apply an old module migration against the newest kernel schema, which no upgraded installation ever did |
| O-2 | **Blocks part C2.** 14.2 §11 says T-1373 and T-1374 "must still pass, untouched". With a domain, the lines that build a `DataKey`, a sealer or an unsealer in those tests must name it. Accept "the fixture and every assertion untouched; the construction lines name the domain"? | Yes. The alternative is a zero domain that means "the gateway's credentials" inside the kernel, which hides the one thing the sprint makes explicit |
| O-3 | **Blocks part C2.** In v0.4 the webhook secrets (kernel) are sealed with the same derived key as the provider credentials and separated by the label of the associated data. KRN-07 says "its own subkey". Keep the stored format and record the pair as the domains of v0.4 (D-13)? | Yes: anything else re-encrypts stored secrets. Every domain created from now on has its own subkey; epic 10 may schedule a rotation job for the webhook secrets |
| O-4 | O-2 of 14.2: mark the key providers and the migrator internal? | No (D-14): the composition root and the test helpers build them; T-R143 forbids module code the names. Reconsider when a kernel constructor has a second reason to exist |
| O-5 | **Blocks part C3.** The catalogue's order is kept with a rank on each permission (D-3). Without it the order becomes "kernel, then gateway": simpler by one field, and `GET /v1/permissions` and the generated reference change order | Keep the rank: KRN-10, and the same mechanism is needed anyway for the documents, the export and the bundle |
| O-6 | One unsealer per domain means one unwrap of a tenant's data key per domain and lifetime (a call to the key service for the transit provider). Accept until a module has two domains on a hot path? | Yes; the gateway has one. Epic 15 or 16 shares the unwrapped key between unsealers if a measure asks for it |
| O-7 | The gateway's jobs and inference listener stay wired by the composition root; the contract's jobs are proved with the probe module (D-20). Accept? | Yes: moving them is a refactoring of start and shutdown that no kernel mechanism needs |
| O-8 | The shared history keeps gateway columns on kernel tables and eight functions over both owners, recorded as closed lists (D-18). Accept, with KRN-04 claimed for what is written from here on? | Yes. Moving the columns is a migration of structure and data for no behaviour |
| O-9 | One amended ADR 0088 for K-5, K-6, K-8, K-9 and K-10, or new records (the epic expected several)? | Amend 0088: the decisions are short, depend on each other and are read together; key domains also get their history line on ADR 0008 and 0033, where a reader of the formats looks |
| O-10 | The module's packages `gwadmin`, `gwdeclare`, `gwmove` carry a prefix so that a file that imports the kernel's package of the same role needs no alias. Accept the names? | Yes; `perm`, `events` and `queries` need none |

### Maintainer decisions on the open points (2026-12-11)

| # | Decision |
|---|---|
| O-1 | Confirmed: one ledger and one gapless sequence, with a directory of migrations per owner; the history of existing installations does not change (KRN-10) |
| O-2 | Confirmed: T-1373 and T-1374 keep the fixture and their assertions; only the lines that build the sealer and unsealer change |
| O-3 | Confirmed: the two legacy domains (`llm-gateway/provider-credentials`, `kernel/webhook-secret`) keep the v0.4 subkey and labels, separated by the associated data only; every new domain gets its own subkey. ADR 0088 states it; nothing is re-encrypted |
| O-4 | Confirmed: no further package is marked internal |
| O-5 | Confirmed: explicit ranks on permissions reproduce the catalogue and role order of v0.4 |
| O-6 | Confirmed: one unsealer per domain; the extra unwrap per domain and tenant is accepted |
| O-7 | Confirmed: the inference listener and the existing jobs stay wired by the composition root; only new jobs use `Registrar.Job` |
| O-8 | Confirmed: the two closed lists of the shared history, guarded by T-R144 |
| O-9 | Confirmed: ADR 0088 is amended; no new ADR |
| O-10 | Confirmed: the package names `gwadmin`, `gwdeclare`, `gwmove`, `perm`, `events`, `queries` |

Rule added by the maintainer on the same day: no committed file, fixture included, may hold a line that the gitleaks rules of the latest release tag report, and no allowlist entry is added for a fixture; `make secrets` and a scan with the configuration of the latest tag run before every push.

## 13. As built

What differs from the design above, as accepted during the sprint. The design text is kept as written; this
section wins where they differ.

- **Four admin hooks, not three (C6).** `Hooks.SubjectRemoving(ctx, tx)` runs first in key revoke, subject-mapping
  delete and token-issuer delete, where `LockLimitRules` was called; the gateway takes the lock of its limit rules
  there, so the lock order is that of v0.4. Without it the kernel would have named a statement of the gateway.
  T-R142 pins four fields; ADR 0088 decision 13 says four.
- **Two query directories and a migration directory per owner (C6).** Kernel statements are in
  `internal/kernel/store/queries`, the gateway's in `internal/modules/llmgateway/queries` (301 statement texts
  byte-identical: 192 and 109). Migrations 0001 to 0020 stay in the kernel's directory with an unchanged
  `migrations.sum`; future gateway migrations go in `internal/modules/llmgateway/migrations/sql`, after
  `make migrations-sum` and with the directory added to both schema lists of `sqlc.yaml`. `gwmove` and `gwdeclare`
  keep literal SQL, which T-R139 scans.
- **The lists of the map are empty (C7).** `mixed: []` and `exceptions: []`; a new entry needs an amendment of
  ADR 0088. 63 packages (kernel 29, `llm-gateway` 23, shell 11).
- **New linter rules (C7):** `gwadmin-never-opens`, `perm-is-a-leaf`, `events-is-a-leaf`,
  `module-contract-is-kernel`; the gateway's rules that deny `kernel/admin` deny `gwadmin` too.
- **`docs/reference/events.md`** names the second directory the schemas are copied from.
- **The upgrade suite (D).** There is no module image: nothing uses one. T-R140's order check reads
  `local/previous/schema-version`, written by `make previous-binary`, because the v0.4.0 source paths differ from
  this tree and the checked-out source is deleted after the build. `make image` could not be run in the build
  sandbox (TLS to the registry); the container suite passed with a scratch-built image.
- **The usage tables.** `usage_record` and its partitions are gateway tables with `tenant_id` that no eraser
  removes: their rows are pseudonymized and kept by design, as in v0.4.
- **Weaker tests of part B, declared there:** T-1384 checks the "imports no module" rule on the kernel packages;
  T-1388 omits the probe's part and operation added to a copy of the routes (operations are global); T-1394's probe
  block is unit-level for the inventory order.
- **T-R145 and `docs/history/`.** The test asked for a record of 14.3 under `docs/history/`, which this sprint
  never touches: that record is written when the epic is closed, so the test checks the other records only.
