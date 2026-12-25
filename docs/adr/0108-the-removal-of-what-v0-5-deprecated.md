# 0108. The removal of what v0.5 deprecated: the first migration that does not roll and its check

- Status: proposed
- Date: 2026-12-25

The design of [sprint 10.4](../../planning/epics/10-hardening/10.4-removal-of-v05-deprecations/sprint.md). The steps for
an operator are in the [upgrade guide](../operations/upgrade.md#before-v100).

## Context

v0.5 introduced organizations and identity by level and published what it deprecated. The old forms kept working,
with a warning, until v0.7:

| What | Its replacement |
|---|---|
| `tenancy.pinned_tenant` | `tenancy.pinned_organization` |
| A platform issuer that lists tenants by a claim, and the v0.4 path of authentication | an issuer of an organization and mappings in its tenants |
| An identity mapped in several tenants | one identity, one account of the organization |
| Memberships of platform users, `tenant:` group rules | users of the organization and of the tenant, the organization's sign-in provider |
| `PlatformKey.role` | the roles of the key's service account |

Some of them are data that a schema holds. Dropping the tables is a migration that an older binary cannot run beside,
and one that loses data if it drops what a caller still uses. The sprint also closes two things v0.5 left to the first
migration that does not roll: the database did not require a tenant to have an organization, and the columns that mark
a mirror of v0.4 stayed.

## Decision

1. **Two migrations, the kernel's first.** `0045` (kernel) removes the identity of v0.4 and `0046` (llm-gateway) the
   old table of platform ceilings. A migration is one transaction and one owner's file, so the check is whole in the
   first; the second refuses nothing. Both declare their own version: the upgrade does not roll. As an exception, not
   a rule, `0046` (a migration of the module) drops the kernel function `organization_time_zones`, because its only
   caller, `governance_convert`, runs there for the last time.
2. **The check is SQL inside the migration's transaction**, under table locks, and there is no separate command. When
   something is left it raises one error with a line for each item, and nothing is changed. `migrate` prints the detail
   and the hint of this and of every database error, and exits 1.
3. **No flag to accept a loss.** Every item has a resolution on v0.7. An operator who wants to drop a v0.4 issuer
   deletes it on v0.7, where the deletion is audited.
4. **Conversions that only add are run once more by the migration** (adoption of platform keys, the identity
   conversion, the conversion of ceilings). A state that needs a decision is refused. A tenant without an organization
   is refused and not adopted: its data key must be rewrapped, which SQL cannot do.
5. **The marks of the mirrors go too** (`legacy_source`, `legacy_tenant_id`, `legacy`, the API member `legacy`, the
   scope `tenant` of the directory). After the removal each is a constant, and a column can only be dropped by a
   migration that does not roll: v1.0.0 is the last cheap moment.
6. **A shared function may be re-created with a subset of its tables.** This amends
   [ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), decision 13, which froze
   the closed list of shared functions.
7. **The upgrade gate stays as a mechanism** (`upgrade_completed`, `409 upgrade_pending`, M78,
   `pandokos upgrade status|complete`). The two gates about what goes are removed. `upgrade complete` converts nothing.
8. **Tenant names stay unique in the installation.**
9. **Every tenant has an organization, held by the database.** The test helper that seeds a tenant creates it in an
   organization of its own, as adoption did.
10. **A removed configuration key is a problem that names its replacement.** The process does not start: starting
    unpinned a cell that was pinned would serve every organization of its database.
11. **What live functions use stays**, although v0.4 or an earlier version introduced it: the owner policies on the
    tables of users, and the grant of models to tenants.

## Consequences

- v1.0.0 has one way to do each thing that had two. A token is accepted through an issuer of an organization or of the
  platform; a member of a tenant is a user of the tenant or of its organization; a cell is pinned to an organization; a
  platform key has the roles of its account.
- An installation upgrades from v0.7, after `upgrade complete`. It stops, migrates and starts; the only way back is a
  restore of the backup taken before.
- An installation that v0.7 has not finished is refused, with what to do, and stays usable on v0.7.
- The API removes operations and members. The tenant export no longer writes the platform issuers.
- A bundle of an organization exported by v0.7 is refused by v1.0.0; it is imported on v0.7 first.
- The owner role of the database loses the read of platform keys and the write of platform issuers that only the
  conversions used.
- The gates of the features of v0.6 and v0.7 are always open after the upgrade; removing them is a later clean-up.

## Alternatives considered

- **A separate command that checks before the migration.** The state can change between the check and the migration,
  and a forgotten check is a loss. Inside the migration the check cannot be skipped.
- **A flag that accepts the loss.** It turns a decision about who can authenticate into an argument on a command line,
  without an audit record. Deleting on v0.7 is the same decision, recorded.
- **One migration.** It would hold statements on the kernel's tables and on the gateway's, against the rule that a
  migration belongs to one owner.
- **Adopting tenants without an organization in SQL.** Their data keys would stay wrapped in the old form, which an
  organization cannot manage: the adoption is half done.
- **Keeping the mirror marks.** Columns that are always false, and an API member that is always `false`, for every
  client of 1.x.
- **Tenant names unique per organization.** A change of behaviour that the removal does not need, and that cannot be
  taken back once two organizations use the same name.

## History

- 2026-12-25: proposed with sprint 10.4.
