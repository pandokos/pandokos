# 0088. Kernel, modules and runtime shell; the import rule and the ownership map

- Status: proposed
- Date: 2026-12-10

Records decisions K-1 to K-4 and K-7 and the maintainer's answers P-4 and P-7 of the accepted
[kernel and modules proposal](../../planning/proposals/kernel-and-modules-high-level-design.md); requirements KRN-01, KRN-02, KRN-03,
KRN-04 and KRN-11; sprints 14.1 and 14.2. To be amended by sprint 14.3.

## Context

Pandokos is one product today: 53 Go packages in one flat directory under `internal/` and `cmd/`, 59 tables in one
schema. The security packages (tenancy, identity, authorization, keys, audit, events, egress) already do not import the
packages of the gateway, with one exception, the administration handlers. Two more verticals are coming (epics 15 and
16), and the proposal that describes them is accepted. Nothing enforces a boundary yet: a new import from a security
package into the gateway, or from one vertical into another, would pass every check.

## Decision

1. **Kernel, modules, runtime shell (K-1).** The *kernel* holds tenancy, identity and authentication, authorization,
   keys and encryption, the audit log, events, the egress guard and the lifecycle of a tenant's data. A *module* is one
   vertical: `llm-gateway` today, `credential-broker` and `pseudonymization` in epics 15 and 16. The *runtime shell* is
   the rest: starting the binary, configuration, listeners, metrics and logs, the CLI, the generators, and
   `cmd/pandokos`, the composition root.
2. **A modular monolith (K-2).** One binary, one database, every module compiled in. No microservices, and no plugin
   loaded at run time, before 1.0.
3. **Three areas and two spellings (K-3, P-4, P-7).** Since sprint 14.2 the kernel lives under `internal/kernel/...`, a
   module under `internal/modules/<package>/...`, and the shell stays elsewhere under `internal/` and in
   `cmd/pandokos`. A module has a name in kebab case, used wherever a person or a tool sees it, and a Go package, the
   name without its hyphens:

   | Name | Go package | Directory |
   |---|---|---|
   | `llm-gateway` | `llmgateway` | `internal/modules/llmgateway` |
   | `credential-broker` | `credentialbroker` | `internal/modules/credentialbroker` |
   | `pseudonymization` | `pseudonymization` | `internal/modules/pseudonymization` |

   Only `llm-gateway` is in the map today; the epics that create the others add them.

   A package kept its name; only its prefix changed. Older records name the flat paths:

   | Before 14.2 | Since 14.2 |
   |---|---|
   | `internal/<kernel package>` | `internal/kernel/<package>` |
   | `internal/certbundle` | `internal/kernel/internal/certbundle` |
   | `internal/<gateway package>` | `internal/modules/llmgateway/<package>` |
   | `internal/valkey/limitsadapter` | `internal/modules/llmgateway/limitsadapter` |
   | `internal/vault` (the opener, the validator) | `internal/modules/llmgateway/credentials` |
   | `internal/vault` (everything else) | `internal/kernel/vault` |
4. **The ownership map.** [`docs/architecture/ownership.yaml`](../architecture/ownership.yaml) gives every Go package
   under `internal/` and `cmd/`, and every table of the schema `pandokos`, exactly one owner: the kernel, a module or,
   for packages only, the shell. The shell owns no table. A table is a relation of kind table or partitioned table; a
   partition has the owner of its parent; views, functions, sequences and types are not listed, they move with their
   table. A package that holds code of two owners has one owner, the side that keeps its mechanism after the split,
   and a `mixed` entry that says what leaves and in which sprint; `internal/kernel/adminapi` (one OpenAPI document) and
   `internal/kernel/store/migrations` (the shared history) are not mixed, because they stay as they are. The map keeps exact
   paths: a test keeps the tree and the owners equal: a package is under `internal/kernel/` exactly when the kernel
   owns it, under `internal/modules/<package>/` exactly when that module does. `metadata_key_policy`
   is owned by `llm-gateway`, unlike section 5.5 of the proposal: it is the gateway's policy of accepted request
   metadata keys.
5. **The import rule (K-4).** The kernel never imports a module. A module never imports another module (it uses a
   port, K-6). A module imports a kernel package only if it is not marked internal, where "marked internal" is a Go
   `internal` directory below the kernel. The shell may import anything, but it is no bypass: the packages reached
   from a kernel or module package through a chain of shell packages are checked as if imported directly. Test files
   are outside the rule. The rule is checked on the owners of the map by a repository test, and by depguard rules on
   the moved tree (`internal/kernel/**`, `internal/modules/<package>/**`) that match the moved tree since sprint 14.2;
   the kernel rule excludes `internal/kernel/admin` while its exceptions last. Imports
   that break the rule today are listed in the map as known exceptions, each with the sprint that removes it; a test
   fails on a violation that is not listed and on an exception that no longer occurs, and holds the lists so that they
   can only shrink. Sprint 14.3 empties them. **Marked internal.** A
   kernel package is marked when nothing outside the kernel needs it. The compiler lets only code under
   `internal/kernel/` import it, which excludes the composition root, the shell and the test helpers; so today one
   package is marked, `internal/kernel/internal/certbundle`, and the packages the composition root constructs (key
   providers, migrator, handlers) are marked in sprint 14.3, when it calls a kernel constructor instead.
6. **No module identity in the process (K-7).** A module's name is a label (key domains, audit, permissions), never a
   credential. Workload identity comes with the first module run in a separate process, after 1.0.
7. **Keys in the kernel, credentials in the module (P-8; KRN-08, KRN-10).** `internal/kernel/vault` holds the
   key-encryption key providers and versions, the wrapped data keys, the envelope, the self-test, and the sealed-value
   library: `Sealer` seals a value under the data key of a tenant, `Unsealer` opens one and keeps the data keys in a
   bounded cache. It is the only package that imports `crypto/aes`, `crypto/cipher` and `crypto/hkdf` (ADR 0033; the
   linter rule moved with it). The provider credentials (the table `provider_credential`, the choice and the cache of
   the credential of a call, the validator against the provider) are `internal/modules/llmgateway/credentials`, which
   receives secrets and never a key. Formats, labels and associated data did not change; a fixture sealed by v0.4
   opens (sprint 14.2, T-1373, T-1374). Key domains are sprint 14.3.

## Consequences

- A new package or table needs an owner in the same pull request; a package or table without one, or listed twice,
  fails the tests. The map is a second place to edit when adding a package, which is cheap and checked.
- A cross-owner import fails the build: through the repository test and, since the move, through the linter.
- Four exceptions, all of `internal/kernel/admin` (towards `catalog`, `limits`, `pricing` and, since the split of
  `vault`, `credentials`: the credential handlers call the validator) and seven mixed packages (`admin`, `authz`,
  `declare`, `outbox/schema`, `store/queries`, `tenantexport`, `tenantmove`) are the remaining work of sprint 14.3.
  The fourth exception was a dependency inside the mixed package `vault`; it is the one addition the list has had,
  taken by decision in sprint 14.2.
- The boundary is against mistakes, not against malicious code inside the binary (K-7).

## Alternatives considered

**Microservices or plugins now.** K-2: they add deployment, versioning and identity problems that nothing asks for
before 1.0.

**A Go map in test code instead of a file.** Hidden from the people who add packages.

**A Markdown table parsed by the test.** Fragile: the format is for readers, not for a parser.

**A "mixed" owner.** It breaks "exactly one owner" and says nothing about the target of the split.

**Depguard rules over today's flat paths.** The 28 kernel packages against the 14 module packages would be a second,
hand-kept copy of the map.

**Introducing the rule only after the move.** The code would be unprotected during the largest change of the epic.

**Path rules in the map instead of exact paths.** A second form to parse and test; the mixed entries and the
exceptions need exact paths anyway.

**A validator interface declared in `admin`**, to avoid the fourth exception: code written for one sprint, deleted by
the split of `admin`.

**The whole opener in the kernel**, or **in the module with the data keys**: the first puts the gateway's choice of
credential in the kernel, the second puts keys in a module.

**A separate PostgreSQL schema and role per module.** Section 5.5 of the proposal: kept for a module run in a
separate process.

## History

- 2026-12-10: proposed with sprint 14.1.
- 2026-12-11: amended by sprint 14.2: the move, the package marked internal, the split of vault (decision 7), the fourth known exception.
