---
id: EPIC-14
title: Kernel boundary
status: in-progress
release: v0.5
depends_on: [EPIC-8]
---

# Epic 14 — Kernel boundary

## Outcome

The code of Pandokos is divided into a security kernel, modules and a runtime shell, with a rule that a
test enforces. The kernel holds what every vertical needs: tenancy at three levels, identity and
authentication, authorization, keys and encryption, the audit log, events, the egress guard and the
lifecycle of a tenant's data (export, deletion, move). Today's product becomes the first module,
`llm-gateway` (Go package `llmgateway`). Each table has one owner; a module is plugged in through one
contract; each module encrypts in a key domain of its own. Everything stays in one binary and one
database.

Users and operators see no difference: no API, configuration key, Helm value, stored data format or
migration history changes, and upgrading from v0.4 to a build after this epic is an ordinary minor
upgrade. After each sprint the product works and could be released. The epic comes before epic 13 so
that organizations are written once, in the right place, and it prepares the two modules of epics 15
and 16.

The design is the accepted
[kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md); section numbers
below refer to it (sections 5, 7, 8 and 11.2 above all).

## Decisions it implements

None yet: the ADRs are written by the sprints. The decisions are in the proposal: K-1 to K-10 (sections
5 to 8) and the maintainer's answers P-2 to P-8 (section 12). Expected records: the kernel, the modules
and the import rule (K-1 to K-4, K-7); table ownership and migrations per owner (K-5); dependencies
between modules through ports (K-6); key domains and mode A only (K-8, K-9); the module contract
(K-10). The first record is written in 14.1 and amended as the later sprints settle the details.

## Sprints

### 14.1 Inventory and rule

- A decision record that records the decisions of the proposal: kernel, modules and runtime shell
  (K-1); a modular monolith, no microservices and no plugins before 1.0 (K-2); the three areas of the
  source tree and the names, `llm-gateway`, `credential-broker`, `pseudonymization` in kebab case for
  people and tools and `llmgateway`, `credentialbroker`, `pseudonymization` as Go packages (K-3, P-4,
  P-7); no module identity while modules are in-process (K-7).
- The ownership map of packages (section 5.3) and of the 59 tables (section 5.5): each has exactly one
  owner, kernel or `llm-gateway`; a test fails on a table or package with no owner.
- The import test and the linter rule (K-4): a module imports the kernel's public packages and its own,
  never another module and never a kernel package marked internal; the kernel never imports a module.
  Today's violations are written in a list of known exceptions, so that the rule protects the code from
  the first day.

Requirements: KRN-01, KRN-02, KRN-03 (with known exceptions), KRN-04 (the map), KRN-11.

### 14.2 The move

- Packages moved to `internal/kernel/…` and `internal/modules/llmgateway/…` (section 5.3); the move is
  mechanical, the Go tooling rewrites the imports.
- `vault` split in two: the key machinery (key-encryption key providers and versions, wrapped data
  keys, the envelope format, the self-test) and a sealed-value library with its bounded cache go to the
  kernel; the provider credentials (their table, the validator against the provider) stay in
  `llm-gateway`. The rule that only one package uses the encryption libraries moves with the key
  machinery (section 5.3, P-8).
- `resolver`, the adapter of the gateway's ports, moved into `llm-gateway`.
- No behaviour change: the existing suites pass unchanged; `vault` leaves the mixed packages.

Requirements: KRN-01, KRN-03 (the moved tree under the linter), KRN-08 (the library), KRN-10.

### 14.3 The contract

- The module interface and the composition root in `cmd/pandokos` (K-10, section 8): a module states its
  name, permissions, migrations, tables, event types, routes and jobs, and how a tenant's data is
  exported, deleted and moved; in return it receives the kernel's services.
- `admin` split into kernel handlers and `llm-gateway` handlers, each side registering its own routes;
  the administration API stays one OpenAPI document, each operation labelled with its owner.
- The declarative export and apply, the tenant export, the deletion and the move between cells driven by
  the list of modules, so that a new module changes none of them.
- Encrypt, decrypt and keyed fingerprint per key domain, in mode A only (K-8, K-9): the `llm-gateway`
  domain keeps today's labels, so no credential is re-encrypted and no migration is needed.
- Permissions declared by the module; ports between modules declared by the consumer and connected in
  the composition root, optional with a null implementation (K-6).
- Migrations per owner from here on: 0001 to 0020 stay as the shared history; the kernel's are applied
  first, then each module's in the order of the composition root (K-5).
- No known exceptions left: the import test and the ownership map hold with an empty list.
- The README states that the language-model gateway is the first module on a security kernel, and links
  the proposal; the full presentation is rewritten in epic 10.

Requirements: KRN-03 (no exceptions), KRN-04, KRN-05, KRN-06, KRN-07, KRN-08, KRN-09, KRN-10.

Exit for the epic: the import test passes with no known exception and every table has one owner; the
upgrade test from v0.4 passes with no change of behaviour, the stored provider credentials decrypt as
before and the migration history is unchanged; epic 13 can start on the new layout.

## Risks

- **A large mechanical change next to large feature work.** The move touches almost every package. It
  is done in its own sprint with no behaviour change, and epic 13 starts only after this epic, so that
  the two do not collide.
- **The mixed packages.** `admin` (13,220 lines), `vault`, `declare` and the generated `adminapi` hold
  both kernel and `llm-gateway` code. A split along the wrong line would leak gateway concepts into the
  kernel; the ownership map of 14.1 is the reference, and the known exceptions show what is left.
- **Freezing the contract too early.** When this epic ends the contract has one user. It stays under
  `internal/` and is not covered by the compatibility promise of 1.0 (section 10, P-2); epics 15 and 16
  are expected to change it.
- **Stored data.** Key domains must not change the labels of the existing provider credentials;
  a test decrypts credentials written by v0.4.
