---
title: Kernel and modules — high-level design and roadmap proposal
status: proposal
date: 2026-12-10
---

# Kernel and modules: high-level design and roadmap proposal

This is a proposal, not a frozen design. It takes an earlier draft of a "secure kernel"
architecture (kept outside the repository, dated 2026-12-04), reconciles it with the code as it
is today and with the accepted [organizations design](organizations-high-level-design.md), keeps
only what serves one goal — **a product that can host more than one vertical module** — and
proposes where the work goes in the roadmap. Sprint designs follow the usual lifecycle once the
proposal is accepted.

## 1. Why

Pandokos is one product today: a multi-tenant proxy for language models. Two more verticals are
expected:

- a **credential broker** for connections: the tenant's programs reach external systems with
  credentials that Pandokos keeps and injects, and never see;
- a **pseudonymization service**: personal data is replaced by tokens that only authorized callers
  can turn back.

Both need what the proxy already has: tenants, organizations, accounts and tokens, permissions,
keys and envelope encryption, an audit log, events, limits on egress, lifecycle (export, deletion,
move). None of that should be written twice. The goal is to draw a line through the code: below it
the **kernel**, which every vertical uses; above it the **modules**, each owning its own domain and
its own data. The language-model proxy becomes the first module.

## 2. What the draft said and what changed

| Draft | Today | This proposal |
|---|---|---|
| A kernel with tenant context, identity, authn, authz, keys, crypto, audit, policy | These exist as separate packages (`tenant`, `authn`, `authz`, `vault`, `audit`, `auditchain`, `outbox`), but nothing names them a kernel or stops the proxy code from reaching into them | Name the kernel, move it under one path, enforce the line with a test (K-1, K-3) |
| Two levels: platform and tenant | Accepted design adds the organization: platform → organization → tenant (v0.5) | The kernel owns all three levels; modules see a tenant inside an organization (K-6) |
| Module identity: each module authenticates to the kernel | One binary, one process per role; module code is compiled in | No authenticated module identity while modules are in-process; the module name is a label for keys, audit and permissions (K-7) |
| Security domains and associated-data binding | Already done for one purpose: the tenant data key derives subkeys with HKDF per purpose, and a sealed credential is bound by AAD to tenant, record and key version (ADR 0033) | Generalize the same scheme: a key domain is (module, purpose); no new key material, no re-encryption (K-8) |
| Crypto mode A (kernel encrypts) and mode B (kernel hands out a data key) | Only mode A exists: `vault` seals and opens; it is the only package allowed to import the AEAD and HKDF packages | Keep mode A only; mode B waits for a module that needs bulk or streaming encryption (K-9) |
| Key hierarchy installation → tenant | v0.5 adds the organization KEK: installation key → organization KEK → tenant data key | Unchanged; key domains sit under the tenant data key (section 7) |
| Monorepo with `internal/kernel` and `internal/modules/llm` | Flat `internal/` with 42 packages | Same layout (K-3), reached by a mechanical move |
| Migration in five phases, up to a standalone kernel process and an external sample module | — | Three steps before organizations, in v0.5; the kernel stays in-process until 1.0 and after (K-2, section 11) |
| Health Data Vault, Document Vault | — | Dropped |
| Post-quantum cryptography | — | Dropped for now; key formats keep their version labels, so a later change stays possible |

## 3. Decisions proposed

| # | Decision |
|---|---|
| K-1 | The **kernel** is the code that every vertical needs: tenancy at three levels, identity and authentication, authorization, keys and envelope encryption, audit, events, egress, lifecycle. Everything else belongs to a module or to the runtime shell |
| K-2 | **Modular monolith**: one binary, one database, modules compiled in. No separate kernel process, no microservices, no plugins loaded at run time, before 1.0 |
| K-3 | Three areas in the source tree: `internal/kernel/…`, `internal/modules/<name>/…`, and the runtime shell (`cmd/`, `internal/server`, `internal/config`, `internal/telemetry`, `internal/cli` and the other plumbing) |
| K-4 | **Import rule**: a module imports the kernel's public packages and its own; never another module and never a kernel internal. The kernel never imports a module. Enforced by a repository test and by the linter |
| K-5 | A module is wired through one small Go **contract**: its name, the permissions it declares, its migrations and tables, its handlers on the listeners, its jobs in the worker, and its hooks for export, deletion and move (section 8) |
| K-6 | Tenancy, organizations, accounts, tokens, issuers, roles and the organization KEK are kernel features. Epic 13 is built inside the kernel, after the boundary exists |
| K-7 | No module identity while modules are in-process: code in the binary is trusted code. An authenticated module identity (workload identity over mutual TLS) is introduced only with the first out-of-process module |
| K-8 | A **key domain** is (module, purpose). The kernel derives the subkey of a domain from the tenant data key with HKDF and binds every ciphertext with AAD to tenant, module, purpose, record and key version. The existing provider-credential labels are kept as the LLM module's domain, so nothing is re-encrypted |
| K-9 | One crypto mode: the kernel seals and opens (mode A). Handing a plaintext data key to a module (mode B) waits for a module that needs it |
| K-10 | **Each table has exactly one owner**, the kernel or one module, recorded in an ownership map checked by a test. A module reads another owner's data only through that owner's Go interface, or through events. One schema and one database role stay until there is a reason to split |
| K-11 | Modules talk to each other through the kernel's events (the outbox) or through ports defined by the consumer — never through each other's tables |
| K-12 | The kernel contract is **internal** (Go `internal/`) until a second module has used it. The 1.0 promise covers the public surfaces, not the kernel contract (section 10) |

## 4. Today's code seen as kernel and modules

### 4.1 Packages

The import graph today is already layered; the proxy code depends on the security code and not the
other way round. What is missing is a name, a path and a rule.

| Area | Packages (lines of Go, without tests) |
|---|---|
| **Kernel** | `tenant` (119), `authn` (1778), `authz` (592), `jwks` (797), `oidc` (522), `certbundle` (67), `account` (1258), `password` (293), `session` (229), `secret` (85), `audit` (194), `auditchain` (302), `idem` (341), `outbox` (1266), `egress` (389), `lifecycle` (316), `tenantmove` (3245), `tenantexport` (364), `store` core (1026), the key part of `vault` |
| **LLM module** | `gateway` (2048), `family/*` (512), `pricing` (606), `catalog` (1532), `usage` (395), `ledger` (814), `limits` (7475), `reports` (433), `resolver` (778), the provider-credential part of `vault` |
| **Runtime shell** | `cmd/pandokos`, `server` (619), `config` (3599), `cli` (6472), `telemetry` (2602), `health`, `buildinfo`, `requestid`, `valkey`, `apigen`, `permdoc` |
| **Mixed, to split** | `admin` (13220), `adminapi` (17076, generated), `vault` (4257), `declare` (2748), `store/queries` and the migrations |

The gateway already follows ports and adapters: it defines its own interfaces (`Authenticator`,
`Credentials`, `Catalogue`, `Limits`, `Recorder`, `FailureRecorder`, `Metrics`) and `resolver`
implements them over the vault, the catalogue and the store. That is the pattern every module
follows (section 6).

### 4.2 The four mixed packages

- **`vault`** holds two things: the key machinery (key provider, transit provider, KEK versions,
  wrapped data keys, envelope, self-test) and the provider credentials of the proxy (sealer,
  opener with its caches, validator that calls the provider). The first goes to the kernel as
  `kernel/keys`; the second goes to the LLM module. The rule that only one package may import the
  AEAD and HKDF packages moves with the key machinery.
- **`admin`** holds every administration handler. Tenants, organizations, accounts, roles, issuers,
  keys, audit, events and lifecycle are kernel handlers; providers, models, prices, limits,
  credentials and usage reports are LLM handlers. Each side registers its own routes on the
  administration listener.
- **`adminapi`** is generated from one OpenAPI document. It stays **one document** (one API for
  the operator), with each operation tagged by its owner; the generator and the tests use the tag.
  Splitting the document is not needed for the boundary.
- **`declare`** (declarative export and apply) reads and writes kinds of both sides. Each owner
  declares its kinds; `declare` becomes a kernel mechanism that walks the registered kinds.

### 4.3 Tables

Fifty-nine tables in one schema. By owner:

| Owner | Tables |
|---|---|
| Kernel — tenancy and lifecycle | `tenant`, `tenant_closed`, `tenant_deletion`, `schema_migration` |
| Kernel — identity | `service_account`, `virtual_key`, `virtual_key_directory`, `platform_key`, `trusted_issuer`, `issuer_directory`, `platform_issuer`, `platform_issuer_tenant`, `subject_mapping`, `app_user`, `local_account`, `user_identity`, `user_session`, `oidc_login`, `signin_throttle`, `membership`, `membership_directory`, `membership_role`, `role_assignment`, `platform_role_assignment`, `tenant_role`, `support_action` |
| Kernel — keys | `kek_version`, `tenant_data_key` |
| Kernel — audit and events | `audit_event`, `audit_chain`, `platform_audit_event`, `platform_audit_chain`, `outbox_event`, `outbox_stream`, `outbox_dead_letter`, `platform_outbox_event`, `platform_outbox_stream`, `event_destination`, `event_destination_directory`, `idempotency_key`, `metadata_key_policy` |
| LLM module | `provider`, `provider_endpoint`, `provider_credential`, `model`, `model_tenant_grant`, `tenant_model_restriction`, `price_import`, `price_version`, `price_rate`, `tenant_price_version`, `tenant_price_rate`, `usage_record`, `usage_record_default`, `usage_rollup`, `usage_rollup_state`, `limit_rule`, `platform_limit_rule`, `limit_event` |

Epic 13 adds its tables (organizations, organization audit and events, organization KEK) on the
kernel side.

## 5. What is not in scope

- A separate kernel process, a network API between kernel and modules, or microservices, before 1.0.
- Modules loaded at run time (Go plugins, WebAssembly, scripts).
- A database or schema per module, and a database role per module, before there is a reason.
- An authenticated identity for in-process modules.
- Mode B encryption (plaintext data keys outside the kernel).
- Health Data Vault, Document Vault and any other vertical not named in section 1.
- Post-quantum cryptography.
- A module marketplace or third-party modules.

## 6. Patterns, evaluated

| Pattern | What it means here | Verdict |
|---|---|---|
| **Modular monolith** | Modules with hard boundaries inside one deployable; extraction later, only where it pays | Adopted (K-2). The usual path: draw the boundaries where change is cheap, before paying for a network between them |
| **Ports and adapters** (hexagonal) | A module defines the interfaces it needs; adapters implement them over the kernel | Adopted; the gateway already does it. Each module has its own `resolver`-like adapter layer, which is also its anti-corruption layer towards the kernel |
| **Branch by abstraction / strangler fig** | Put the interface in front, move the implementation behind it, step by step, with the product working at every commit | Adopted for the migration (section 11). Every step ships; no long-lived branch |
| **Architecture fitness function** | A test that fails when the structure is violated | Adopted (K-4): the repository already checks imports this way (`test/repo/imports_test.go`) and the linter mirrors it. The new test starts with today's exceptions listed and must end with none |
| **Explicit composition root** | The binary lists the modules it contains; no registration by side effect of an import | Adopted. `cmd/pandokos` builds the kernel, then passes it to each module in a fixed list |
| **Data ownership per module** | Each table has one owner; no shared writes; other modules go through the owner | Adopted as a rule with a test (K-10). Separate schemas and roles per module are the stronger form, kept for extraction |
| **Envelope encryption with encryption context** (as in cloud key management services) | Data key wrapped by a master key; every ciphertext bound to a context that must match on decryption | Already in place for credentials; generalized to key domains (K-8) |
| **Encryption as a service** (mode A) versus **data key generation** (mode B) | Mode A: the kernel encrypts and decrypts, keys never leave it. Mode B: the kernel returns a plaintext data key and its wrapped copy, the module encrypts | Mode A only (K-9). Mode B is the right tool for large or streamed data; no module planned needs it |
| **Workload identity** (mutual TLS or signed workload tokens between services) | A module process proves who it is to the kernel | Deferred (K-7). It belongs with the first out-of-process module; the cell work (ADR 0086) already has the mutual TLS pieces |
| **Integration through events** | Modules learn about each other through published events, not shared tables | Adopted (K-11). The outbox (ADR 0070, 0072) is already the event log; each module declares its event types |
| **Shared kernel** (domain-driven design) | A small, stable model that several bounded contexts share | The name fits but the meaning is narrower here: the kernel is a set of services with an interface, not a shared domain model that modules edit |

## 7. Keys

```text
installation key (local or transit provider)
  └─ organization KEK            (v0.5, epic 13; held by the platform)
       └─ tenant data key        (wrapped by the organization KEK, AAD = tenant + version)
            └─ subkey per key domain = HKDF(data key, "pandokos/<module>/v1/<purpose>")
                 └─ ciphertext, AAD = (domain label, tenant, record, key version)
```

- A module asks the kernel to **seal** or **open** a value for a key domain it declared, with the
  record it belongs to. It never sees a key.
- The LLM module's provider credentials keep today's labels
  (`pandokos/vault/v1/credential-encryption`, `pandokos/credential/v1`) as their domain: the stored
  data does not change.
- Erasing a tenant still destroys one wrapped data key and with it every domain of every module
  (crypto-shredding, ADR 0067 and 0068). Erasing an organization destroys its KEK.
- A customer-held KEK per organization stays after 1.0, as decided for organizations.

## 8. The module contract

A sketch, to be fixed by the sprint design:

```go
// Module is one vertical compiled into the binary.
type Module interface {
	Name() string                        // "llm"; also the key-domain and audit label
	Permissions() []authz.Permission     // declared, checked by the kernel's authorization
	Migrations() fs.FS                   // the module's own migrations, applied after the kernel's
	Tables() []string                    // the tables it owns (ownership map, K-10)
	EventTypes() []events.Type           // the events it publishes through the outbox
	Register(k Kernel, r Registrar) error // routes on the listeners, jobs in the worker
	Lifecycle() Lifecycle                // export, deletion and move of a tenant's data
}
```

`Kernel` is what a module receives: the tenant context of a request (platform, organization,
tenant), authentication, authorization, seal and open per key domain, audit, events, egress, the
transaction helper with tenant scope. A module that needs something else asks for a new kernel
service; it does not import a kernel internal.

**Migrations.** Migrations 0001–0020 are applied history and stay where they are as the kernel's
baseline, LLM tables included; changing their order or location would break the history check of
existing installations. From the boundary on, each owner adds its own migrations in its own
directory, kernel first, then modules in the order of the composition root.

## 9. The verticals after 1.0

### 9.1 Credential broker (proposed first)

The tenant's programs call an external system through Pandokos; Pandokos adds the credential to
the outbound request (credential injection), so the program never holds the secret. It is the
proxy's provider-credential flow made general: sealed credentials, an opener with a cache, egress
rules, a validator. Most of the code exists; making it a module removes the risk that a second
module copies the credential logic before it is shared.

### 9.2 Pseudonymization (proposed second)

A tenant sends personal data and receives tokens; authorized callers can turn tokens back. It needs
deterministic tokens (the same value gives the same token within a tenant, keyed by a key domain),
a mapping store for reversible tokens, and strict permissions on reversal. It uses mode A only; the
values are small. It could later plug into the proxy, so that prompts reach a provider with
personal data replaced.

The order is a proposal (P-1). Either vertical validates the contract; the broker reuses more and
changes less.

## 10. The promise of 1.0

Proposed (P-2): from 1.0 on, compatibility within the major version is promised for

- the inference API (the provider-compatible endpoints) and the administration API, organizations
  included;
- the event envelope and the published event types;
- the declarative document format;
- the configuration keys and the Helm chart values;

and **not** for the kernel contract. It stays under `internal/` until a second module has used it:
an interface with one implementation is a guess, and freezing it at 1.0 would freeze the guess.
When an out-of-process module arrives, the contract it uses becomes a public, versioned API.

## 11. Roadmap proposal

### 11.1 A new epic before organizations

**Epic 14 — Kernel boundary**, in **v0.5**, before epic 13. Three sprints, each shipping a working
product:

| Sprint | Content |
|---|---|
| 14.1 Inventory and rule | ADR "kernel and modules"; the ownership map of packages and tables; the import test and linter rules, with today's exceptions listed explicitly |
| 14.2 The move | Mechanical moves to `internal/kernel/…` and `internal/modules/llm/…`; `vault` split into kernel keys and LLM credentials; `resolver` into the LLM module; no behaviour change; the exception list shrinks |
| 14.3 The contract | The module contract and the composition root; `admin` split into kernel and LLM handlers; `declare`, export, deletion and move driven by registered owners; seal and open per key domain; permissions declared by the module; migrations per owner from here on; the exception list is empty |

Then **epic 13 — Organizations** (13.1–13.4) as already planned, built inside the kernel: the
organization scope, the organization KEK and the organization audit and events are kernel
features from the start, and the LLM limits and usage totals per organization are LLM-module
features that use them.

Why before and not after: epic 13 touches the same packages (authn, authz, admin, vault, limits,
usage). Drawing the line first means organizations are written once in the right place, instead of
being written and then moved.

Cost: v0.5 grows from four sprints to seven.

### 11.2 Releases

| Release | Theme | Epics |
|---|---|---|
| v0.4.0 | Scale-out | 8 (done), ready to tag |
| v0.5.0 | Kernel and organizations | **14**, then 13 |
| v1.0.0 | Hardening | 10 |
| after 1.0 | Second module | credential broker (first), then pseudonymization |
| unscheduled | More providers | 9 |

### 11.3 After 1.0, only when needed

- A public, versioned kernel API and workload identity for an out-of-process module.
- Mode B encryption for a module that needs it.
- A schema and a database role per module, if a module is extracted or audited separately.
- A customer-held KEK per organization.

## 12. Upgrade

The boundary is internal. Epic 14 changes no API, no configuration key, no Helm value, no stored
format and no migration history. An installation upgrades from v0.4 to a build after epic 14 like
any minor upgrade.

## 13. Open points for the maintainer

| # | Question | Proposal |
|---|---|---|
| P-1 | Which vertical first after 1.0? | Credential broker, then pseudonymization (section 9) |
| P-2 | What does 1.0 promise? | Public surfaces only; the kernel contract stays internal (section 10) |
| P-3 | Key domains: a subkey derived per (module, purpose), or a separate wrapped data key per module? | Derived subkey: one key per tenant to erase, no new stored keys, the scheme already in use |
| P-4 | Move the packages (14.2), or only enforce the rule on today's paths? | Move: the path tells the reader where the line is, and the linter rules become one pattern per area |
| P-5 | Epic 14 in v0.5 before epic 13 (already agreed in principle), or a v0.5 split into v0.5 (kernel) and v0.6 (organizations)? | One v0.5: a release without a user-visible feature has little value for adopters |
