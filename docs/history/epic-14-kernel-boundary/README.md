# Epic 14 — Kernel boundary: record

Completed 2026-12-11 for v0.5.0 (the [draft notes](../../releases/v0.5.0-draft.md) become the release page together
with epic 13). Epic file as closed: [epic.md](epic.md).

## Outcome

The code of Pandokos is divided into a security kernel, modules and a runtime shell, with a rule that a test and the
linter enforce. The kernel (`internal/kernel/`, 29 packages) holds tenancy, identity and authentication,
authorization, keys and encryption, the audit log, events, the egress guard and the lifecycle of a tenant's data. The
language-model gateway is the first module, `llm-gateway` (Go package `llmgateway`, `internal/modules/llmgateway/`,
23 packages). The runtime shell (11 packages and `cmd/pandokos`) starts the binary, reads configuration, serves and
assembles the rest. Everything stays in one binary and one database. Users and operators see no difference: no API,
configuration key, Helm value, stored data format or migration changes (the administration API document gains only
the `x-pandokos-owner` line of each tag), and the upgrade from v0.4 is an ordinary minor upgrade, tested from v0.4.0
and v0.4.1.

**The rule and the map (14.1).** [ADR 0088](../../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)
records the kernel, the modules and the shell, the modular monolith with no plugins before 1.0, the names, the import
rule and the absence of a module identity while modules run in-process. The [ownership map](../../architecture/ownership.yaml)
gives every package and every one of the 59 tables exactly one owner; tests check it against the tree, the migrations
and the migrated database, and a new violation fails, and so does an exception that no longer occurs.

**The move (14.2).** Packages moved with `git mv` and one scripted substitution of import paths. `vault` was split: the
kernel keeps the key machinery and gains `Unsealer` (sealed bytes in, secret out, with the bounded cache of data keys);
the provider credentials, their cache and the validator moved to `llmgateway/credentials`. `resolver` moved into the
gateway. A fixture of values sealed by the v0.4 code was committed before anything moved and still opens, byte for
byte, after the split. One test assertion changed arithmetic (a data key's lifetime counts from the start of
`Unseal`), by a decision recorded in the sprint.

**The contract (14.3).** `internal/kernel/module` has one `Module` interface of declarations (permissions,
migrations, tables, event types, declarative sections, export kinds, lifecycle parts) and one `Register`; the list of
modules is `cmd/pandokos/modules.go`, and a probe module under `test/probe` proves that a second one composes. A
sealer and an unsealer are bound to one key domain; the two domains of v0.4 keep their subkey and labels, so no
credential is re-encrypted. `admin` is split: the gateway's handlers are in `llmgateway/gwadmin`, and the kernel
reaches the gateway through four hooks and one port. The declarative documents, the tenant export, the deletion and
the move are driven by the list of modules with the order, texts and refusals of v0.4 (fixtures written by the v0.4
code). Migrations and statements are per owner on one ledger and one gapless sequence. The lists of known exceptions
and of mixed packages are empty, and the README names the gateway as the first module on a security kernel.

## Sprints

| Sprint | Design and plan | Delivered | Review |
|---|---|---|---|
| 14.1 Inventory and rule | [sprint](14.1-inventory-and-rule/sprint.md), [plan](14.1-inventory-and-rule/plan.md) | [#154](https://github.com/pandokos/pandokos/pull/154), merged as 4074aa7 | 2 rounds: round 1, 1 major and 2 nits; round 2, none |
| 14.2 The move | [sprint](14.2-the-move/sprint.md), [plan](14.2-the-move/plan.md) | [#158](https://github.com/pandokos/pandokos/pull/158), merged as fdeebeb | The `vault` split had a round of its own, none; the sprint review had 2 rounds: round 1, 1 minor and 3 nits; round 2, none |
| 14.3 The contract | [sprint](14.3-the-contract/sprint.md), [plan](14.3-the-contract/plan.md) | [#160](https://github.com/pandokos/pandokos/pull/160), merged as 7b735c1 | Key domains 2 rounds (1 major, then none); declarative, export, deletion and move 3 rounds (6 findings, 1, none); migrations and statements 2 rounds (1 major and 1 minor, then none); sprint review 2 rounds (2 major and 4 minor, then none) |

Each sprint followed the cycle of the earlier epics: a frozen design, tests committed failing before the
implementation, a review against the design repeated until it reported no findings, a pull request with green CI.
Open points raised by each design and the maintainer's decisions on them are at the end of section 12 of each
`sprint.md`; what differs from the design as accepted during 14.3 is its section 13, "As built".

One incident belongs to the record: gitleaks flagged the v0.4 fixture of 14.2 (a field of the sealed values), so the
field was renamed `wrapped_dek` and `main` was rewritten once, with the maintainer's approval; the squash commit of
14.2 is fdeebeb, and the first one, 9dcf881, no longer exists.

## Decisions recorded

ADR 0088 (kernel, modules and runtime shell; the import rule and the ownership map), created in 14.1, amended in 14.2
(the layout, the split of `vault`, the internal package, the fourth known exception) and in 14.3 (the module contract,
key domains, migrations and statements per owner, ports; decisions 8 to 13; no exception and no mixed package left) —
`proposed`, for the maintainer's review. History lines were added to ADR 0003 (14.1), 0008 and 0033 (14.2 and 14.3)
and 0017 (14.3). See the [ADR index](../../adr/README.md).

## Carried forward

- **Every later sprint.** A new operation gets a tag with an owner; a new permission is declared by its owner with a
  rank; a new statement goes to its owner's query directory; a new migration goes to its owner's directory with the
  next free number of the one sequence, kernel first within a release. A list that mixes owners is extended with a
  number, never by position. A new package or table needs an owner in the ownership map, and an exception needs an
  amendment of ADR 0088.
- **Epic 13 (organizations).** Everything is the kernel's: migrations in the kernel's directory from 0021, handlers in
  `admin`, statements in the kernel's `queries`, sections and export kinds in the kernel's lists. The organization
  key-encryption key sits between the installation's key and the tenant's data key; key domains are below the data key
  and do not change. Limits and usage totals per organization are `llm-gateway`'s and use its migration directory for
  the first time; the sprint that creates a gateway table decides between a kernel migration that extends
  `tenant_residue` and the erasure functions and an eraser.
- **Epic 15 (credential-broker).** Adds its entry to the map and to `modules.go`, its linter rule, tag owners,
  permissions, key domain, migration directory, eraser and move part. It is the second user of the contract and may
  change it; it decides whether the kernel offers a cache of opened values, whether the wiring of a data-plane
  listener and of jobs moves behind `Register`, and whether two unsealers of one tenant share one unwrap.
- **Epic 16 (pseudonymization).** The first port (`Pseudonymizer`). Its token vault and its blind index are one key
  domain; if the index needs the whole 32 bytes of the keyed hash, `Unsealer` gains a second method.
- **Epic 10 (hardening).** The full presentation of the kernel and the modules in the README; the threat model per
  module; the two residues recorded by 14.3: the subkey that the two domains of v0.4 share and the closed lists of the
  shared history. Giving the webhook secrets their own subkey would be a rotation job, not a migration.
- **The next upgrade pin.** When `test/upgrade/PREVIOUS` moves to v0.5.0, the migration order check reads the previous
  release's migrations through its own tree layout.
- **Not run in the sandboxes.** `make image` and `make test-transit` (the registry or the proxy refused); CI runs
  them. The usage tables are the gateway's and no eraser removes them: their rows are pseudonymized and kept by
  design, as in v0.4.

## Maintainer actions

- Review and accept ADR 0088.
- Re-enable the branch-protection rulesets that were disabled for the rewrite of `main`.
- Delete the stale remote branch `deps-go-1.27.5` if it is still present.
- Re-run the release jobs of v0.4.1 if that has not been done.
