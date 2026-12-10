---
id: SPRINT-14.1
title: Inventory and rule
epic: EPIC-14
release: v0.5
status: in-progress
design: draft 2026-12-10
---

# Sprint 14.1 — Inventory and rule

- Epic: [14 — Kernel boundary](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [8.4 — Certificate-bound tokens](../../08-scale-out/8.4-certificate-bound-tokens/sprint.md)
  (the last one delivered; this is the first sprint of epic 14)
- Scope: the epic file, section 14.1; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md), sections 5, 6,
  8, 11.2 and 12 (decisions K-1 to K-7 and P-4, P-7). Section numbers written "§5.3 of the proposal" refer to
  it; "§5" alone refers to this document.
- Risk class: **low** (no product code changes: a decision record, a data file, repository and schema tests,
  linter rules that match no file yet, and documentation)
- Decisions implemented: [ADR 0003](../../../../docs/adr/0003-single-binary-with-roles.md) (one binary: the
  modules are compiled into it), and the proposal's K-1, K-2, K-3, K-4, K-7, P-4, P-7, recorded here for the
  first time.
- Decision records changed by this sprint: new **ADR 0088** (kernel, modules and runtime shell; the import
  rule; the ownership map), to be amended by sprints 14.2 and 14.3; a history line on ADR 0003. Text in
  [plan.md](plan.md), part E1.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled
silently ([planning/README.md](../../../README.md)). The design was written at commit
`dfd6e6ad86e63c53db140a07c1948d1f760390c6` (2026-12-10, release v0.4.0); what was verified by command is §12.

| Given by the epic and the proposal | Designed in |
|---|---|
| A decision record of K-1, K-2, K-3 with P-4 and P-7, K-7 | §5.1, D-1, ADR 0088 (plan E1), T-R131 |
| The ownership map of packages (§5.3 of the proposal): one owner each; a test fails on a package with no owner | §5.2, §5.3, D-2 to D-5, T-R125, T-R126 |
| The ownership map of the 59 tables (§5.5 of the proposal): one owner each; a test fails on a table with no owner | §5.4, D-6, D-7, T-R127, T-1372 |
| The import test (K-4), with today's violations as known exceptions | §5.5, §5.6, D-8 to D-10, T-1369, T-R128, T-R129 |
| The linter rule (K-4) | §5.7, D-11, T-R130 |
| No change for installations (KRN-10) | D-13, §10 |

## 1. Outcome

A reader of the repository can tell, for every Go package under `internal/` and `cmd/` and for every table of
the schema, who owns it: the kernel, the module `llm-gateway`, or (packages only) the runtime shell. The answer
is one file, `docs/architecture/ownership.yaml`, and a test fails when a package or a table appears that the
file does not name, or when the file names one that no longer exists.

From this sprint on, the import rule of K-4 holds: the kernel never imports a module, a module never imports
another module or a kernel package marked internal, and the runtime shell is not a way around either. Today's
code is not yet moved (that is 14.2), so the rule is evaluated on the owner the map gives each package where it
stands. The three imports that break it today are written in the map as known exceptions; a new violation
fails the build, and so does an exception that no longer occurs, so the list can only shrink. The linter
carries the same rule for the directories that 14.2 creates.

ADR 0088 records the decisions of the proposal that this epic starts from. Nothing an installation sees
changes: no product file is edited.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| ADR 0088 and its row in the index; a history line on ADR 0003 | D-1, plan E1 |
| `docs/architecture/ownership.yaml`: modules, the owner of 53 packages and 59 tables, 8 mixed packages, 3 known exceptions | §5.2 to §5.6, plan A2 |
| `test/ownership`: a helper package (load and check the map, list packages, parse imports, read the tables of the migrations, compute violations) with its unit tests | §5.8, plan A1, C1 to C3 |
| Repository tests in `test/repo/boundary_test.go` | §9 |
| A schema test in `test/isolation/ownership_test.go`: the migrated catalogue against the map | D-12, T-1372 |
| Two depguard rules in `.golangci.yml`, for `internal/kernel/**` and `internal/modules/llmgateway/**` | §5.7, D-11 |
| Documentation: a section of the architecture overview, a paragraph of the data model, a line of CONTRIBUTING | D-14, plan E2 to E4 |

### Not in scope

| Item | Where it goes |
|---|---|
| Moving any package, renaming any import | 14.2 |
| Splitting `vault`, `admin`, `declare`, `store/queries`, `tenantexport`, `tenantmove`, `authz`, `outbox/schema` | 14.2 (`vault`), 14.3 (the rest) |
| Choosing which kernel packages are marked internal | 14.2 (O-5) |
| "Only the owner writes a table" (KRN-04, second sentence): today `store/queries`, the SQL functions of the migrations and `tenantmove/inventory.go` touch tables of both owners | 14.3 |
| Migrations per owner (K-5), ports (K-6), key domains (K-8, K-9), the module contract (K-10) | 14.3 |
| Organization tables and packages | epic 13, on the map from its first migration |

## 3. Requirements claimed

The meaning is quoted from [docs/requirements](../../../../docs/requirements/README.md), §5.17.

| ID | Meaning | Delivered here | Extent |
|---|---|---|---|
| KRN-01 | "The code is divided into a kernel, modules and a runtime shell. The kernel holds what every module needs: tenancy at three levels, identity and authentication, authorization, keys and encryption, the audit log, events, the egress guard and the export, deletion and move of a tenant's data. Each module is one product (`llm-gateway`, `credential-broker`, `pseudonymization`) and reimplements none of these. Kernel and modules are compiled into one binary with one database; nothing is loaded at run time" | The division recorded (ADR 0088) and applied to every package by the map (§5.3); one binary, no plugins (K-2) | partial: logical division; the physical one is 14.2 |
| KRN-02 | "A module has a name in kebab case, used wherever a person or a tool sees it (configuration keys, Helm values, audit records, metric labels, key-domain labels, permission names, documentation), and a Go package of one lower-case word (`llmgateway`, `credentialbroker`, `pseudonymization`)" | The rule recorded (ADR 0088); the map's `modules` section holds both spellings and a test checks that the package is the name without hyphens (T-1370, T-R125) | full for the rule; the labels that use the name arrive with 14.3 |
| KRN-03 | "A module imports the kernel's public packages and its own, never another module and never a kernel package marked internal; the kernel never imports a module. A repository test and the linter check the rule on every build; the violations found when the rule is introduced are listed as known exceptions, and none is left at the end of R5" | The import test over the map (T-R128), the checker's own tests (T-1369), three known exceptions that can only shrink (T-R129), the depguard rules (T-R130) | **with known exceptions** (3) |
| KRN-04 | "Every table has exactly one owner, the kernel or one module, written in an ownership map that a test checks. Only the owner writes a table or changes its structure; other code asks the owner through its interface or reacts to its events. The organization tables belong to the kernel; the tables of each module to the module" | The map of 59 tables (§5.4), checked against the migrations (T-R127) and against the migrated catalogue (T-1372) | the map: full; "only the owner writes": 14.3 |
| KRN-11 | "While modules run in the same process, a module has no identity of its own towards the kernel: its name is a label in key domains, audit records and permission names, not a credential. A module run in a separate process gets a workload identity, after 1.0" | Recorded (ADR 0088, decision 6); nothing is built, and the map gives a module a name and a package only | full (a decision not to build) |
| KRN-10 | "The boundary changes nothing that installations see: no API, configuration key, Helm value, stored data format or migration history. Upgrading from v0.4 is an ordinary minor upgrade (OPS-13)" | Touched: no file under `internal/`, `cmd/`, `api/`, `deploy/` or `go.mod` changes (D-13, plan F) | touched |

## 4. Repository layout

New: `docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md`,
`docs/architecture/ownership.yaml`, `test/ownership/ownership.go`, `test/ownership/ownership_test.go`,
`test/repo/boundary_test.go`, `test/isolation/ownership_test.go`.

Changed: `.golangci.yml` (two rules), `docs/adr/README.md` (one row), `docs/adr/0003-single-binary-with-roles.md`
(a history line), `docs/architecture/overview.md` (§11), `docs/architecture/data-model.md` (a paragraph),
`CONTRIBUTING.md` (a line); planning files in part E5.

Not changed: anything under `internal/`, `cmd/`, `api/`, `deploy/`, `internal/store/migrations`, `go.mod`,
`go.sum`, the workflows, the Makefile.

## 5. Architecture

### 5.1 The three areas and the names (ADR 0088)

As K-1 and K-3 of the proposal: the **kernel** holds tenancy, identity and authentication, authorization, keys
and encryption, the audit log, events, the egress guard and the lifecycle of a tenant's data; a **module** is
one vertical (`llm-gateway` today; `credential-broker` and `pseudonymization` in epics 15 and 16); the
**runtime shell** is the rest: starting the binary, configuration, listeners, metrics and logs, the CLI, the
generators, and `cmd/pandokos`, the composition root. After 14.2 the kernel lives under `internal/kernel/…`, a
module under `internal/modules/<package>/…`, and the shell stays where it is.

A module has a **name** in kebab case and a **Go package**, the name without its hyphens:

| Name | Go package | Directory after 14.2 |
|---|---|---|
| `llm-gateway` | `llmgateway` | `internal/modules/llmgateway` |
| `credential-broker` (epic 15) | `credentialbroker` | `internal/modules/credentialbroker` |
| `pseudonymization` (epic 16) | `pseudonymization` | `internal/modules/pseudonymization` |

Only `llm-gateway` is in the map today; the other two are added by the epics that create them.

### 5.2 The ownership map: one file

`docs/architecture/ownership.yaml` is the map. It is read by people (it is short, sorted and commented) and by
the tests through `test/ownership` (§5.8). Its complete content for this sprint is in plan A2. Its form:

```yaml
modules:                       # each module: its name and its Go package
  - name: llm-gateway
    package: llmgateway
packages:                      # owner -> repository-relative directories; owners: kernel, shell, a module name
  kernel: [ ... ]
  llm-gateway: [ ... ]
  shell: [ ... ]
tables:                        # owner -> tables of the schema pandokos; owners: kernel, a module name
  kernel: [ ... ]
  llm-gateway: [ ... ]
mixed:                         # packages that still hold code of another owner, and when it leaves
  - package: internal/vault
    until: "14.2"
    holds: <what leaves>
exceptions:                    # today's violations of the import rule
  - from: internal/admin
    to: internal/catalog
    until: "14.3"
    reason: <why, and what removes it>
```

Form rules (checked by `Map.Check`, T-1370, and on the real file by T-R125):

1. Decoding is strict: an unknown member is an error.
2. A module name matches `^[a-z]+(-[a-z]+)*$`; its package is the name with the hyphens removed; names and
   packages are unique.
3. The owners of `packages` are `kernel`, `shell` and module names; the owners of `tables` are `kernel` and
   module names. The shell owns no table.
4. Every list is sorted and has no duplicate; a package or a table appears under one owner only.
5. A package path starts with `internal/` or `cmd/`; a table name matches `^[a-z][a-z0-9_]*$`.
6. Each `mixed` entry and each exception names packages of the map; `until` is `"14.2"` or `"14.3"`; `holds`
   and `reason` are not empty. An exception's `from` has owner `kernel` or a module (the shell has no rule).

### 5.3 The packages: 53, with their owners

A package is a directory under `internal/` or `cmd/` with at least one Go file that is not a test, skipping
`testdata` and directories whose name starts with `.` or `_` (the rules of the go command). Each is listed by
its exact path; a subpackage is listed on its own line (no patterns until 14.2, §11).

| Owner | Count | Packages |
|---|---|---|
| kernel | 28 | `account`, `admin`, `adminapi`, `audit`, `auditchain`, `authn`, `authz`, `certbundle`, `declare`, `egress`, `idem`, `jwks`, `lifecycle`, `oidc`, `outbox`, `outbox/schema`, `password`, `secret`, `session`, `store`, `store/migrate`, `store/migrations`, `store/queries`, `tenant`, `tenantexport`, `tenantmove`, `vault`, `vault/transittest` |
| `llm-gateway` | 14 | `catalog`, `family`, `family/anthropic`, `family/openai`, `family/sse`, `gateway`, `ledger`, `limits`, `pricing`, `pricing/genaiprices`, `reports`, `resolver`, `usage`, `valkey/limitsadapter` |
| shell | 11 | `cmd/pandokos`, `apigen`, `buildinfo`, `cli`, `config`, `health`, `permdoc`, `requestid`, `server`, `telemetry`, `valkey` |

(All but `cmd/pandokos` are under `internal/`.) The classification is §5.3 of the proposal, completed for the
packages it does not name: `outbox/schema` and `vault/transittest` go with their parents, `store/migrate` and
`store/migrations` are the kernel's migrator and its shared history (K-5: 0001 to 0020 stay where they are),
`pricing/genaiprices` and `family/*` go with their parents, and `valkey/limitsadapter`, which adapts the
counter store to the interface `limits` declares, belongs to `limits`' owner (14.2 moves it next to `limits`).

### 5.4 The tables: 59, with their owners

The tables are those the migrations leave in the schema `pandokos`: 61 names are created by
`CREATE TABLE pandokos.<name>`, and `0020` drops the two that `0019` created (`certificate_mapping`,
`certificate_scope`, ADR 0087), which leaves **59** — the count of §5.5 of the proposal, and the same set.

| Owner | Count | Tables |
|---|---|---|
| kernel — tenancy and lifecycle | 4 | `schema_migration`, `tenant`, `tenant_closed`, `tenant_deletion` |
| kernel — identity | 22 | `app_user`, `issuer_directory`, `local_account`, `membership`, `membership_directory`, `membership_role`, `oidc_login`, `platform_issuer`, `platform_issuer_tenant`, `platform_key`, `platform_role_assignment`, `role_assignment`, `service_account`, `signin_throttle`, `subject_mapping`, `support_action`, `tenant_role`, `trusted_issuer`, `user_identity`, `user_session`, `virtual_key`, `virtual_key_directory` |
| kernel — keys | 2 | `kek_version`, `tenant_data_key` |
| kernel — audit and events | 12 | `audit_chain`, `audit_event`, `event_destination`, `event_destination_directory`, `idempotency_key`, `outbox_dead_letter`, `outbox_event`, `outbox_stream`, `platform_audit_chain`, `platform_audit_event`, `platform_outbox_event`, `platform_outbox_stream` |
| `llm-gateway` | 19 | `limit_event`, `limit_rule`, `metadata_key_policy`, `model`, `model_tenant_grant`, `platform_limit_rule`, `price_import`, `price_rate`, `price_version`, `provider`, `provider_credential`, `provider_endpoint`, `tenant_model_restriction`, `tenant_price_rate`, `tenant_price_version`, `usage_record`, `usage_record_default`, `usage_rollup`, `usage_rollup_state` |

Kernel 40, `llm-gateway` 19. One difference from §5.5 of the proposal: **`metadata_key_policy` is owned by
`llm-gateway`** (D-7, O-2). Migration `0015` describes it as "the metadata keys a tenant accepts (PRV-03), as
`tenant_model_restriction` does for models … the gateway reads it with the tenant's catalogue view"; it is
loaded by `internal/catalog/load.go` and written by `internal/admin/metadata_keys.go`. It is a gateway policy,
not part of the audit log.

What counts as a table, and what does not (D-6):

- relations of kind `r` (table) and `p` (partitioned table) in the schema `pandokos`;
- a **partition** takes the owner of its parent. `usage_record_default` is in the map because a migration
  creates it by name; the monthly partitions `usage_record_yYYYYmMM`, made at run time by
  `ensure_usage_partitions`, are not, and are accepted as `usage_record`'s;
- views (one: `provider_credential_metadata`, over `provider_credential`), functions, sequences, types and
  triggers are not in the map: each serves a table and moves with it when migrations go per owner (14.3).

### 5.5 The import rule (K-4), on today's tree

The rule is evaluated on the **logical owner** of each package, from the map, on the direct imports of its
non-test files. For a package A with owner *a* and an imported package B with owner *b* (both in this
repository):

| *a* | *b* | Allowed |
|---|---|---|
| kernel | kernel | yes |
| kernel | a module | **no** — the kernel never imports a module |
| a module M | M | yes |
| a module M | another module | **no** — use a port (K-6, 14.3) |
| a module | kernel, B public | yes |
| a module | kernel, B marked internal | **no** |
| kernel or a module | shell | yes, but the shell is not a bypass: the packages reached from B through a chain of shell packages are checked as if A imported them |
| shell | anything | yes (the composition root assembles everything) |

Notes:

- **Marked internal** means a Go `internal` directory below the kernel: a kernel package whose path, after its
  leading `internal/`, has an element `internal` (`internal/kernel/internal/x`, `internal/kernel/vault/internal/kek`).
  The Go toolchain already refuses such an import from `internal/modules/…` and from `cmd/` (checked with a
  probe, §12); the test checks it too, so that the whole rule reads in one place. No package is marked
  today; 14.2 chooses which (O-5). Consequence for 14.2: the composition root cannot import a package marked
  internal, so what it constructs stays public.
- **Through the shell.** A kernel package importing `config` is allowed; if `config` ever imported `gateway`,
  the kernel package would be reported as `A -> internal/gateway (through internal/config)`. Today no shell
  package that the kernel or the module imports reaches a module.
- **Test files** (`_test.go`) and everything under `test/` are outside the rule, as in the depguard rules that
  exclude `$test`: a test may wire any packages together.
- **Build constraints** are ignored by the parser: a file is counted whatever its `//go:build` line, which can
  only report more. Today no non-test file under `internal/` or `cmd/` has one (§12).

### 5.6 Today's violations: three known exceptions, eight mixed packages

Computed on the commit of this design (§12) with the owners of §5.3, directly and through the shell:

| From | To | Until | Reason |
|---|---|---|---|
| `internal/admin` | `internal/catalog` | 14.3 | the handlers of providers, endpoints, models, model access, credentials, price imports, exports, usage and reports call the catalogue; they move to `llm-gateway` when `admin` is split |
| `internal/admin` | `internal/limits` | 14.3 | the handlers of limits, the active currency, the time zone, the capability check and reports use the limits package; they move with the split of `admin` |
| `internal/admin` | `internal/pricing` | 14.3 | the handlers of prices, tenant price lists, budget currencies, platform limits, model access, capability and reports use exact decimals and price versions; they move with the split of `admin` |

No module imports another (there is one), no module imports a package marked internal (there is none), and no
kernel package reaches a module through the shell.

**Mixed packages.** A package that holds code of two owners has **one owner in the map, the side that keeps
the package's mechanism after the split** — today always the kernel — and a `mixed` entry that says what leaves
and when (D-5). Mixed is not a violation of the import rule (the imports are checked on its owner as for any
package); it is the inventory of what 14.2 and 14.3 must take out.

| Package | Until | What leaves |
|---|---|---|
| `internal/vault` | 14.2 | the provider credentials of `llm-gateway`: the use of `provider_credential`, the validator against the provider; the key machinery and the sealed-value library stay in the kernel |
| `internal/admin` | 14.3 | the handlers of providers, endpoints, models, model access, prices, tenant price lists, limits, credentials, metadata keys, usage and reports |
| `internal/authz` | 14.3 | the permissions of `llm-gateway` in the permission catalogue (`provider:write` and the like), declared by the module (K-10) |
| `internal/declare` | 14.3 | the declarative kinds of `llm-gateway`, declared by the module to the kernel mechanism |
| `internal/outbox/schema` | 14.3 | the schemas of the module's event types (`limit.exhausted`, `limit.threshold_reached`, `usage.recorded`) |
| `internal/store/queries` | 14.3 | the generated queries on `llm-gateway` tables, generated into the module with its migrations (O-3) |
| `internal/tenantexport` | 14.3 | the export kinds of `llm-gateway` (limits, limit events, price lists, usage records and the others) |
| `internal/tenantmove` | 14.3 | the statements on `llm-gateway` tables in `inventory.go`; the move asks each module |

Two packages that hold both kinds of names are **not** mixed, by decision:

- `internal/adminapi` — generated from one OpenAPI document, which stays one document (§5.3 of the proposal);
  in 14.3 each operation is labelled with its owner, the package is not split. It is kernel and public: module
  handlers use its types.
- `internal/store/migrations` — the shared history 0001 to 0020 (K-5), owned by the kernel's migrator; later
  migrations go per owner in 14.3 and do not land here.

### 5.7 The linter half (depguard)

Two rules are added to `.golangci.yml` now, for the directories 14.2 creates. They match no file today and
start to bite on the commit that moves the first package, with no edit:

```yaml
        kernel-never-imports-a-module:
          list-mode: lax
          files:
            - "**/internal/kernel/**"
            - "!$test"
          deny:
            - pkg: github.com/pandokos/pandokos/internal/modules
              desc: the kernel never imports a module (ADR 0088)
        llm-gateway-imports-no-other-module:
          list-mode: lax
          files:
            - "**/internal/modules/llmgateway/**"
            - "!$test"
          allow:
            - github.com/pandokos/pandokos/internal/modules/llmgateway
          deny:
            - pkg: github.com/pandokos/pandokos/internal/modules
              desc: a module never imports another module; declare a port (ADR 0088)
```

- In a `lax` rule with both lists, the longer match wins: the module's own packages are allowed, every other
  module denied. Verified with golangci-lint v2.5.0, the version CI pins (§12).
- One rule per module, named `<name>-imports-no-other-module`; epics 15 and 16 add theirs (T-R130 requires one
  per module of the map).
- A package marked internal needs no rule: the compiler refuses the import (§5.5).
- When a known exception still exists after the move, the rule whose files contain its `from` package gets one
  exclusion line `"!**/<from path>/**"` (for example `"!**/internal/kernel/admin/**"` in 14.2). T-R130 accepts
  exactly the exclusions that correspond to exceptions of the map, so the two shrink together.
- Today's flat tree is not given depguard rules: the 28 kernel packages × 14 module packages would be a second
  copy of the map, kept by hand. The repository test is the check until 14.2 (D-11).

### 5.8 `test/ownership`: one helper package

The map is read by repository tests (`test/repo`) and by a schema test (`test/isolation`); both use one small
non-test package under `test/`, like `test/testutil`. It imports the standard library, `go/parser` and
`go.yaml.in/yaml/v3` only (all allowed by the `all` depguard rule). Its contract:

```go
package ownership // import "github.com/pandokos/pandokos/test/ownership"

const ModulePath = "github.com/pandokos/pandokos"

type Map struct {
	Modules    []Module            `yaml:"modules"`
	Packages   map[string][]string `yaml:"packages"`
	Tables     map[string][]string `yaml:"tables"`
	Mixed      []Mixed             `yaml:"mixed"`
	Exceptions []Exception         `yaml:"exceptions"`
}
type Module struct{ Name, Package string }               // yaml: name, package
type Mixed struct{ Package, Until, Holds string }        // yaml: package, until, holds
type Exception struct{ From, To, Until, Reason string }  // yaml: from, to, until, reason

// Violation is an import that breaks the rule of ADR 0088. Via is the shell package through which
// From reaches To, empty when From imports To directly.
type Violation struct{ From, To, Via, Rule string }

func Root() (string, error)                         // the directory of the go.mod of ModulePath, found upwards from this file
func Load(root string) (*Map, error)                // docs/architecture/ownership.yaml, strict decoding
func (m *Map) Check() []error                       // the form rules of §5.2
func (m *Map) PackageOwners() map[string]string     // path -> owner
func (m *Map) TableOwners() map[string]string       // table -> owner
func GoPackages(root string) ([]string, error)      // §5.3: sorted repository-relative directories
func Imports(root string, pkgs []string) (map[string][]string, error) // in-repository imports of non-test files, as directories
func MigrationTables(root string) ([]string, error)  // §5.4: created minus dropped, over every migration directory
func Violations(owners map[string]string, imports map[string][]string) []Violation // §5.5, sorted by From, To
```

- `MigrationTables` reads every `*.sql` under `internal/store/migrations/sql` in file-name order, removes
  `--` comments, collects `CREATE TABLE pandokos.<name>` (with optional `IF NOT EXISTS`; case-insensitive)
  and removes `DROP TABLE [IF EXISTS] pandokos.<name>`. A name built with `%I` is not a literal and is ignored
  (the monthly partitions). In 14.3, when owners get migration directories of their own, the function reads
  them too (§11).
- `Violations` knows nothing of exceptions; the test compares its result with the map's exceptions by the pair
  `(From, To)`. `Rule` is one of `kernel imports a module`, `module imports another module`,
  `module imports a kernel package marked internal`. A package with no owner is skipped (T-R126 reports it).

## 6. Isolation, permissions, security

Nothing changes in the product: no table, policy, role, route, permission, error code or log line. No secret is
read or written by any new test; the map holds names only. The boundary is a property of the source, not a
runtime security control (K-7, KRN-11): code inside the binary has the privileges of the binary, and the
rule protects against mistakes, not against malicious code.

## 7. Test infrastructure and CI

No new job, tag or Make target. The repository tests and the unit tests of `test/ownership` run in `make test`
and in `make test-nodb` (they need no database); T-1372 runs where the isolation suite runs (it needs
`dbtest.NewMigrated`). The linter rules run in the existing `lint` job.

## 8. Decisions

Recorded in ADR 0088 unless the last column says otherwise.

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | One new record, ADR 0088, holds K-1, K-2, K-3 with P-4 and P-7, K-4, K-7 and the ownership map; it is amended by 14.2 (the move, packages marked internal) and 14.3 (contract, migrations per owner, ports, key domains); ADR 0003 gets a history line | The epic asks for one first record amended as the epic proceeds; ADR 0003 is the record of the one binary the modules are compiled into | 0088; history on 0003 |
| D-2 | Owners: `kernel`, `shell` and one per module, by its kebab name; a table is owned by the kernel or a module, never by the shell | K-1 and K-5; the shell assembles, it keeps no data | 0088 |
| D-3 | The map is one YAML file, `docs/architecture/ownership.yaml`, with sorted lists, read through `test/ownership` | Readable by people next to the architecture documents and by the tests; YAML is already parsed by the repository tests; a Go map would hide it in test code | 0088 |
| D-4 | Packages are listed by exact path, one line each, subpackages included | Today's tree is flat and small (53); path rules become natural only after the move | 0088 |
| D-5 | A mixed package has one owner, the side that keeps its mechanism after the split, and a `mixed` entry with what leaves and the sprint; `adminapi` and `store/migrations` are not mixed | "Exactly one owner" stays literally true and the split is still visible; one API document (§5.3 of the proposal) and the shared migration history (K-5) are permanent, not debts | 0088 |
| D-6 | The tables of the map are the relations of kind `r` and `p` in `pandokos`; a partition has its parent's owner; views, functions, sequences and types are not listed | Partitions are made at run time; a view or a function serves one table and moves with its migrations in 14.3 | 0088 |
| D-7 | `metadata_key_policy` is owned by `llm-gateway`, not the kernel as §5.5 of the proposal says | It is the gateway's policy of accepted request metadata keys (PRV-03), read by the catalogue and the gateway (O-2) | 0088 |
| D-8 | The import rule is checked on the owner each package has in the map, over the direct imports of non-test files parsed with `go/parser`, with the shell transparent (§5.5) | The code is not moved yet; the parser is what the repository tests already use and needs no `go` command at test time; without the transparency, a shell package could launder a forbidden import | 0088 |
| D-9 | "Marked internal" is a Go `internal` directory below `internal/kernel/`; the compiler enforces it and the test checks it too; none exists until 14.2 | The language already has the mechanism; a second marking (a list in the map) could disagree with it | 0088 |
| D-10 | Today's violations are written in the map as exceptions (from, to, until, reason); the test fails on a violation not listed and on an exception that no longer occurs; a ratchet in the test holds the exceptions and mixed entries of 14.1, so both lists can only shrink; 14.3 empties them | K-4 "protects the code from the first day"; a list that may grow or go stale protects nothing | 0088 |
| D-11 | The depguard rules are written now for `internal/kernel/**` and `internal/modules/<package>/**`, matching no file until 14.2; no rules over today's flat paths | They need no edit when 14.2 moves the code and are verified by a probe now; rules over flat paths would duplicate the map by hand | 0088 |
| D-12 | The tables are checked twice: statically against the migrations (repository test) and against the migrated catalogue (schema test) | The static test is fast and runs without a database; the catalogue is the truth a regular expression can miss | none (this table) |
| D-13 | No product file changes: nothing under `internal/`, `cmd/`, `api/`, `deploy/`, no migration, no `go.mod` change | KRN-10; this sprint describes, 14.2 moves | none |
| D-14 | No new documentation page: a section in the architecture overview, a paragraph in the data model, a line in CONTRIBUTING; the map file is the reference | Lean; the overview's layout section is rewritten by 14.2 anyway | none |

## 9. Tests

Levels: **U** unit (no database); **D** needs the test database; **R** repository test. IDs continue from
T-1368 and T-R124.

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1369 | `ownership.TestViolations` | U | On synthetic owners and imports: kernel → module is reported; module → another module is reported; module → `internal/kernel/internal/x` and → `internal/kernel/vault/internal/kek` are reported, module → `internal/kernel/vault` is not; kernel → shell → module is reported with `Via` set to the shell package, and through two shell packages too; module → its own package, module → kernel, kernel → shell, shell → module are not reported; a package with no owner is skipped; the result is sorted | KRN-03 |
| T-1370 | `ownership.TestCheck` | U | Each form rule of §5.2 on a minimal valid map (no error) and one invalid variant per rule (one error that names the offending entry): unknown member, bad module name, package not the name without hyphens, duplicate module, unknown owner of a package, shell owning a table, unsorted list, duplicate in a list, a package under two owners, a table under two owners, a path outside `internal/` and `cmd/`, a bad table name, a mixed entry or exception naming an unknown package, `until` other than 14.2 and 14.3, an empty reason, an exception from a shell package | KRN-02, KRN-04 |
| T-1371 | `ownership.TestMigrationTables` | U | On a temporary directory of migration files: tables created in order, `IF NOT EXISTS` and upper or lower case accepted, a table created then dropped is absent, `DROP TABLE IF EXISTS` handled, a `CREATE TABLE pandokos.%I` is ignored, a commented-out statement is ignored, a `PARTITION OF` table created by name is present | KRN-04 |
| T-1372 | `isolation.TestOwnershipMapMatchesCatalog` | D | On a migrated database: every relation of kind `r` or `p` in `pandokos` that is not a partition is in the map; every partition named in the map has the owner of its parent; every table of the map exists; after `SELECT pandokos.ensure_usage_partitions(1)` as the superuser, the monthly partitions it created are accepted as `usage_record`'s and are not required in the map | KRN-04 |
| T-R125 | `TestOwnershipMap` | R | `docs/architecture/ownership.yaml` loads and `Check` returns no error; its modules include `llm-gateway` with the package `llmgateway` | KRN-02, KRN-04 |
| T-R126 | `TestEveryPackageHasOneOwner` | R | The packages found under `internal/` and `cmd/` (§5.3) are exactly the packages of the map: one with no owner fails, naming it; one in the map that does not exist fails, naming it | KRN-01, KRN-04 |
| T-R127 | `TestEveryTableHasOneOwner` | R | The tables of `MigrationTables` are exactly the tables of the map (a missing owner and a stale entry both fail, by name); today 59 | KRN-04 |
| T-R128 | `TestImportRule` | R | `Violations` over the real tree, compared with the map's exceptions by `(from, to)`: a violation not listed fails with its rule and its `via`; an exception that no longer occurs fails with "remove it from the map" | KRN-03 |
| T-R129 | `TestKnownExceptionsOnlyShrink` | R | The map's exceptions are a subset of the three of §5.6 and its mixed entries a subset of the eight of §5.6, by package and `until`: an addition fails ("a new exception needs a decision, not an entry") | KRN-03 |
| T-R130 | `TestBoundaryLinterRules` | R | `.golangci.yml` has `kernel-never-imports-a-module` and, for each module of the map, `<name>-imports-no-other-module`, with the content of §5.7; the only extra `files` entries allowed are `"!**/<from>/**"` for exceptions whose `from` is under the rule's directory | KRN-03 |
| T-R131 | `TestKernelBoundaryRecord` | R | ADR 0088 exists, is in the index, and names K-1, K-2, K-3, K-4, K-7, P-4, P-7, the three names in both spellings, `ownership.yaml`, the proposal, KRN-01, KRN-02, KRN-03, KRN-04, KRN-11; ADR 0003's history names ADR 0088; the overview, the data model and CONTRIBUTING name `ownership.yaml`; the overview names `internal/kernel/` and `internal/modules/` | KRN-01, KRN-02, KRN-11 |

### Changed tests of earlier sprints

None.

### Requirement coverage

| Requirement | Tests |
|---|---|
| KRN-01 (partial) | T-R126, T-R131 |
| KRN-02 | T-1370, T-R125, T-R131 |
| KRN-03 (with known exceptions) | T-1369, T-R128, T-R129, T-R130 |
| KRN-04 (the map) | T-1370, T-1371, T-1372, T-R125, T-R126, T-R127 |
| KRN-11 | T-R131 (a decision not to build) |
| KRN-10 (touched) | plan F2 (the diff) |

## 10. Definition of done for this sprint

- [ ] Every test of §9 exists under its name and passes; each failed before its implementation (part B).
- [ ] `docs/architecture/ownership.yaml` names 53 packages (kernel 28, `llm-gateway` 14, shell 11), 59 tables
      (kernel 40, `llm-gateway` 19), 8 mixed packages and exactly 3 known exceptions, those of §5.6.
- [ ] A new import from a kernel package to a module package, added as a probe, fails T-R128; removing an
      exception from the map fails T-R128; adding one fails T-R129 (plan F3).
- [ ] A probe under `internal/kernel/` importing `internal/modules/llmgateway/…` fails `golangci-lint`; a probe
      under `internal/modules/llmgateway/` importing its own subpackage passes it (plan F4). The probes are
      not committed.
- [ ] No file under `internal/`, `cmd/`, `api/`, `deploy/`, and neither `go.mod` nor `go.sum`, changed (plan F2).
- [ ] `make check` passes; the isolation suite passes with T-1372.
- [ ] ADR 0088 and its index row; the history line on ADR 0003; the overview, the data model and CONTRIBUTING.
- [ ] The maintainer has decided the open points of §12.

## 11. Consequences for later sprints

- **Every later sprint.** A new package under `internal/` or `cmd/` and a new table need an owner in the map in
  the same pull request (T-R126, T-R127, T-1372). An import across owners fails T-R128 unless it removes an
  exception. A new exception or mixed entry needs the ratchet of T-R129 changed, that is, a recorded decision.
- **14.2 The move.**
  - Moves the packages to `internal/kernel/…` and `internal/modules/llmgateway/…` and edits the paths in the
    map in the same commit; it may replace the exact paths by two path rules (`internal/kernel/**` → kernel,
    `internal/modules/<package>/**` → the module) if that stays as readable, amending D-4.
  - The depguard rules start to bite: while the three exceptions of `admin` remain, the kernel rule gets
    `"!**/internal/kernel/admin/**"` (T-R130 accepts it because the exceptions name `admin`).
  - Splits `vault`: its `mixed` entry goes (T-R129 allows removal). Moves `resolver` and
    `valkey/limitsadapter` under the module. None of the three exceptions goes away in 14.2: they are all
    `admin`'s, which 14.3 splits (O-1).
  - Chooses the kernel packages marked internal (O-5), remembering that the composition root cannot import
    them; amends ADR 0088.
  - Rewrites the layout of the overview (§11), which still lists directories that do not exist
    (`identity/`, `worker/`).
  - Notes: `tenantmove` imports `config` (a kernel package importing the shell); allowed by the rule, worth a
    look when it moves.
- **14.3 The contract.** Empties `exceptions` and `mixed` and the ratchet of T-R129; `Module.Tables()` of
  `llm-gateway` equals the map's `llm-gateway` tables (or the map's module tables are generated from it, which
  the sprint decides); `MigrationTables` reads the per-owner migration directories; the queries of
  `store/queries` move with their owner's migrations (O-3); the permission catalogue and the event schemas go
  per owner (O-4); "only the owner writes a table" gets its own check; ADR 0088 amended for K-5, K-6, K-8 to
  K-10.
- **Epic 13 (organizations).** Organization tables are added to the map under `kernel` by the sprint whose
  migration creates them; organization code lives in kernel packages; limits and usage per organization are
  `llm-gateway`'s.
- **Epics 15 and 16.** A new module adds its `modules` entry, its depguard rule (T-R130 requires it), its
  packages and its tables; it never appears in `exceptions`.

## 12. Risks and open points

### What was verified while designing

At commit `dfd6e6ad86e63c53db140a07c1948d1f760390c6`, on 2026-12-10:

| Fact | How |
|---|---|
| 53 packages under `internal/` and `cmd/`, each a directory with a non-test Go file; no directory with only test files; no `testdata` package | `go list ./internal/... ./cmd/...`; `find internal cmd -name '*.go' -not -name '*_test.go' \| xargs -n1 dirname \| sort -u` |
| No non-test Go file under `internal/` or `cmd/` has a `//go:build` line | `grep -rln '^//go:build' --include=*.go internal cmd \| grep -v _test.go` (empty) |
| The direct in-repository imports of every package, and with the owners of §5.3 exactly three violations, all from `internal/admin` (to `catalog`, `limits`, `pricing`), none through the shell | `go list -f '{{.ImportPath}}:{{join .Imports " "}}' ./internal/... ./cmd/...`, then the rule of §5.5 applied by a throwaway script |
| The files of `admin` that import the three: `catalog` in 11 files, `limits` in 6, `pricing` in 9 | `grep -l '"github.com/pandokos/pandokos/internal/<pkg>"' internal/admin/*.go \| grep -v _test` |
| 61 table names created by `CREATE TABLE pandokos.<name>` in `0001` to `0020`, two of them (`certificate_mapping`, `certificate_scope`) dropped by `0020`; the remaining 59 are the 59 names of §5.5 of the proposal (an empty `diff`) | `grep -hoiE 'CREATE( UNLOGGED)? TABLE( IF NOT EXISTS)? pandokos\.[a-z_]+' internal/store/migrations/sql/*.sql`; `grep -n 'DROP TABLE' …` |
| The other `CREATE TABLE` statements are dynamic (`pandokos.%I`, the monthly partitions of `usage_record`); `usage_record_default` is a partition created by name; the only view is `provider_credential_metadata` | reading `0006`, `0015`, `0016`, `0019` around the matches; `grep -niE 'CREATE (MATERIALIZED )?VIEW'` |
| `metadata_key_policy` is the gateway's (PRV-03), used by `catalog/load.go`, `admin/metadata_keys.go`, `tenantmove/inventory.go` and `store/queries` | `0015_reports_audit.sql` section 9; `grep -rln metadata_key_policy internal --include=*.go` |
| Of the kernel packages, only `tenantmove` names `llm-gateway` tables in SQL in Go code | a `grep` of the 19 names after `pandokos.`, `FROM`, `INTO`, `UPDATE`, `JOIN` over the kernel packages' non-test files |
| `outbox/schema` holds `limit.exhausted`, `limit.threshold_reached`, `usage.recorded`; `authz` holds the permission catalogue | `ls internal/outbox/schema`; `internal/authz/authz.go` |
| With golangci-lint v2.5.0 (the version of `ci.yml`), on a scratch copy outside the repository: the two rules of §5.7 report a file under `internal/kernel/` importing `internal/modules/llmgateway/…` and a file under `internal/modules/llmgateway/` importing `internal/modules/credentialbroker/…`, and accept the module's import of its own subpackage; an import of `internal/kernel/vault/internal/kek` from `internal/modules/llmgateway/…` is refused by the compiler ("use of internal package … not allowed") | probe packages and the rules in a copy of `go.mod`, `.golangci.yml`, `internal/tenant`; `golangci-lint run --enable-only depguard` |
| The highest identifiers in use are T-1368 and T-R124; the next ADR number is 0088 | `grep -rhoE 'T-R?[0-9]+' planning docs test internal`; `ls docs/adr` |
| Closed sprints carry `status: done`; the vocabulary of `planning/README.md` is `todo`, `in-progress`, `done` | `grep -h '^status:' planning/epics/*/*/sprint.md`; `planning/README.md` "Status" |

Not verified: the catalogue of a migrated database (the test database could not be started where the design was
written: the registry refused the image pull with "429 Too Many Requests"); T-1372 checks it. No Go code of this
design has been compiled.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A package or a table is given to the wrong side, and 14.2 or 14.3 moves code along the wrong line (the epic's risk "the mixed packages") | The map follows §5.3 and §5.5 of the proposal and states each deviation and each completion (§5.3, D-7); the mixed list names what leaves; the maintainer confirms O-2 to O-4 |
| R-2 | The parsed import graph differs from the compiler's | No product file has build constraints today; a constrained file would be counted anyway (more reports, never fewer); plan F1 compares with `go list` once |
| R-3 | The regular expression over the migrations misses or invents a table | T-1372 compares the map with the migrated catalogue; T-1371 covers comments, dynamic names and drops |
| R-4 | The exceptions become an escape hatch | The ratchet of T-R129; a stale exception fails T-R128 |
| R-5 | Rules that match no file are wrong and nobody notices until 14.2 | T-R130 holds their text; plan F4 runs the probe again; 14.2 runs the linter on the moved tree |
| R-6 | The map conflicts with parallel work | Sorted lists, one line per entry; epic 13 starts after this epic |

### Open points (raised to the maintainer; none blocks the start)

| # | Question | Recommendation |
|---|---|---|
| O-1 | The epic says 14.2 leaves "fewer known exceptions". With the owners of §5.3, all three exceptions are `admin`'s and go in 14.3; 14.2 removes a mixed entry (`vault`) and no exception. Change the epic, or count differently? | Change the text of 14.2 in the epic and the roadmap to "fewer mixed packages (`vault`)"; keep the exceptions as computed (plan E5) |
| O-2 | `metadata_key_policy`: the kernel (§5.5 of the proposal) or `llm-gateway`? | `llm-gateway` (D-7): it is the gateway's policy of request metadata keys, read by the catalogue |
| O-3 | `store/queries` (generated by sqlc for every table): split per owner in 14.3, or a shared kernel package for good? | Split in 14.3 with the migrations per owner: a shared package of queries on module tables makes "only the owner writes a table" uncheckable |
| O-4 | `authz` (the permission catalogue) and `outbox/schema` (event schemas) hold `llm-gateway` entries but are not among the epic's mixed packages. List them as mixed? | Yes, until 14.3, where the module declares its permissions and event types (K-10) |
| O-5 | Which kernel packages are marked internal? | Decided in 14.2 with the move, by one criterion: a package a module has no reason to call (for example the key-encryption key providers and the migrator); none in 14.1 |
| O-6 | The depguard rules now, matching nothing until 14.2, or in 14.2? | Now (D-11): verified by a probe, and 14.2 needs no edit to have them |
| O-7 | Where does the map live, and in which format? | `docs/architecture/ownership.yaml` (D-3), beside the architecture it describes |

### Maintainer decisions on the open points (2026-12-10)

| # | Decision |
|---|---|
| O-1 | Confirmed: the 14.2 entry of the epic and of the roadmap says "fewer mixed packages (`vault`)"; the three known exceptions all leave in 14.3 |
| O-2 | Confirmed: `metadata_key_policy` is owned by `llm-gateway` (D-7), a deliberate difference from §5.5 of the proposal |
| O-3 | Confirmed: `store/queries` is split per owner in 14.3, together with the migrations per owner |
| O-4 | Confirmed: `authz` and `outbox/schema` are listed as mixed until 14.3 |
| O-5 | Confirmed: the kernel packages marked internal are decided in 14.2 by the stated criterion; none in 14.1 |
| O-6 | Confirmed: the depguard rules are added now (D-11) |
| O-7 | Confirmed: the map is `docs/architecture/ownership.yaml` (D-3) |
