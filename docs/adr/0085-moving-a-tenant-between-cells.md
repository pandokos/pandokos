# 0085. Moving a tenant between cells

- Status: accepted
- Date: 2026-12-04

Builds on [ADR 0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md), [ADR 0008](0008-vault-envelope-encryption.md) and
[ADR 0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md). **Amends** [ADR 0016](0016-cells-pool-silo-bridge.md)
("a documented export and import procedure" becomes this tool), [ADR 0067](0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)
point 5 (one named package removes a tenant's rows from Go, as constants, for a tenant that exists elsewhere),
[ADR 0029](0029-static-sql-sqlc.md) (constant `COPY` statements outside sqlc) and
[ADR 0069](0069-tenant-data-export.md) (the tenant export stays non-importable; the move's bundle is a different,
operator-only artefact). Sprint 8.3.

## Context

A tenant that needs a silo, or leaves one, must keep its identifiers, configuration, keys, ledger and audit chain.
ADR 0016 promised a procedure. The API cannot be it: it never returns a sealed secret or a key's hash, cannot set an
identifier or a time, and the platform reads no tenant usage (ADR 0054). The tenant export of ADR 0069 is the tenant's
own copy and is not importable. The epic's risk is that credentials cannot move between two key-encryption keys without
an offline step.

## Decision

1. **The move is an owner-side command, `pandokos tenant-move`, not an API** (export, rewrap, import, verify, release).
   No route and no listener exist for it, and no runtime role gains a grant.
2. **It runs as a transfer user**: a login that is a member of `pandokos_owner`, has `BYPASSRLS` and may set
   `session_replication_role`, created by the database administrator for the length of the move and dropped after it.
   Verbatim rows need policies and triggers out of the way; this does it for one transaction with no lock and no schema
   change. Each command checks the three properties and says the statement to run when one is missing. The user and its
   password are never configuration.
3. **One constant `COPY` statement per table and direction**, in `internal/tenantmove/inventory.go`; both cells are at
   the same migration ledger. `COPY` cannot be prepared or modelled by sqlc, and constants keep the rule that no
   statement is built at run time (amends ADR 0029). The tenant reaches a statement through `app.tenant_id`, never
   through text.
4. **The import is one transaction that ends by exporting again and comparing digests.** Directories are rebuilt, not
   copied; platform rows the tenant needs (providers, models, issuers) are inserted only when absent and never changed.
   With foreign keys off, equality with the bundle is the proof; a derived table that is copied is a table that can
   disagree.
5. **`release` removes every row of the tenant at the source**, guarded by the receipt, the digests, a still-suspended
   tenant and the tenant's name, and counts every table with a tenant column to zero. The tenant moved; kept records at
   the source would be a second copy of its ledger. This is the one named exception to "no Go code deletes a tenant's
   rows" (amends ADR 0067 point 5). The platform's events that name the tenant are removed with it (a foreign key
   forces it) although the platform's event log is append-only and pulled by consumers the cell cannot see: `release`
   refuses while any exists unless `--discard-platform-events` says the operator has read them, saves them in the
   bundle's `tail` and records the count in `tenant.move_out`.
6. **Credentials cross two keys by an offline re-wrap of the data keys.** A key-encryption key wraps only data keys;
   everything else is sealed under a data key with associated data that names no cell. Re-entry
   (`import --without-secrets`) is the fallback, because it loses identifiers.
7. **The tenant's audit chain moves verbatim and continues with `tenant.move_in`; each platform chain records its side**
   with the manifest digest. The hash names the tenant, not the installation. The re-wrap changes the manifest and its
   digest, so `tenant.move_in` and `tenant.move_out` also carry `source_manifest_sha256`, the digest of the manifest as
   exported (the one `tenant.export_for_move` carries): the three rows, and the two cells' logs, are matched by it.
8. **The tenant is suspended from before the export until after the import; the export is one snapshot.** A consistent
   copy without change capture; an outage the size of the ledger is the price.
9. **The bundle is a directory of `COPY` text with a manifest of digests, not encrypted by the tool.** It is inspectable,
   diffable and streamed; encryption at rest is the operator's, as for backups. The tenant export of ADR 0069 stays
   non-importable.
10. **Counters, sessions, idempotency keys and platform prices do not move**: derived, short-lived or the cell's own.

## Consequences

- A move keeps IDs, keys, history and the audit chain, and has a verification that the cell's copy is the bundle.
- A bundle is as sensitive as a backup; the tool prints none of it and the guide says to destroy it.
- The destination loads counters from its own ledger; windows start empty.
- A new table with a tenant column must be classed in the inventory or the tests fail.
- Risks: a mistake in `release` loses a tenant (hence the receipt, the digests and the count of every table); the
  transfer user is a powerful login and must not be left behind (hence the last step of the guide).

## Alternatives considered

**Other policies for the moves** (a long period of replication, live copy): an outage the size of the ledger is simpler
and provable; change capture is a larger surface.

**Logical replication.** A second mechanism that needs a publication on the source and moves rows the tool would still
have to prove equal.

**Dump and restore of a whole database.** It moves every tenant, not one.

**The destination holding the source's key.** A silo's runtime would hold the pool's key, which wraps every pool tenant's
data keys: the opposite of a silo.

**Re-entry as the procedure.** It loses identifiers and every virtual key pinned to a credential; it stays the fallback.

## Amendment (sprint 13.4)

[ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md) widens the unit of the move to the organization and
replaces `pandokos tenant-move` by `pandokos organization-move`. Point 5 applies to the organization (and removes no row in state `deleted`),
point 6 becomes the re-wrap of the organization's key versions only (the data keys cross as they are), point 7 names the organization's chain
and each tenant's, and `import --without-secrets` is no longer offered. Points 1 to 4 and 8 to 10 stand.

## Amendment (v0.6.0, the digest given to the commands)

Point 9 left the manifest unauthenticated: whoever could write the bundle between two commands could change a file and its
digest together (findings F-30, F-39 and F-42 of the threat model reviews). `rewrap` and `import` now require
`--manifest-sha256`, the digest that the command before printed (`export` for `rewrap`, `rewrap` for `import` and for a
repeated `rewrap`), and refuse any other manifest before a configuration, a key or the database is opened. The bytes that
are used are held to the manifest when they are read, so a file replaced while a command runs is refused too. The
operator carries the digest apart from the bundle; no key is shared between the cells, and a signature, which would need
one, was not chosen. `verify` takes no digest: it compares the bundle with the rows of the cell.
`release` compares too, and takes the digest of the receipt (below).

## Amendment (v1.0.0, the digest of the receipt)

`import` prints the digest of `receipt.json`, as does `verify` when it writes a lost receipt again, and `release` requires it
with `--receipt-sha256`. The receipt says that the import was done and what the destination calls the organization's key; the source
cannot check either by itself. A receipt with another digest is refused before a configuration, a password, a key or the database
is read. A `release` that reads the destination's log itself was not chosen: the host of the source would need the
destination's database and a transfer user on it.

## History

- 2026-12-04: proposed with sprint 8.3.
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-17: amended by sprint 13.4 ([ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)): the unit is the organization, `tenant-move` is removed, points 5 to 7.
- 2026-12-23: amended by decision of the maintainer, before v0.6.0 (finding F-42 of the [threat model review](../architecture/threat-model-review-2026-12c.md)): point 9, the digest of the manifest is required by `rewrap` and `import`.
- 2026-12-26: amended (finding F-33 of the [threat model review](../architecture/threat-model-review-2026-12b.md)): the receipt names the transit key of the destination, and `release --destroy-transit-key` is refused when the receipt does not name it or names the source's.
- 2026-12-26: amended for release v1.0.0: `release` requires `--receipt-sha256`, the digest of the receipt that `import` printed.
