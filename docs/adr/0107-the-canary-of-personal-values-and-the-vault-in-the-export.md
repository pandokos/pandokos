# 0107. The canary of personal values, and the vault in the export

- Status: accepted
- Date: 2026-12-24

The design of [sprint 16.5](../../planning/epics/16-pseudonymization/16.5-lifecycle-and-proof/sprint.md);
requirements PSN-09 and PSN-10. The guide is [pseudonymization](../operations/pseudonymization.md#18-how-no-leak-is-tested).

## Context

Earlier tests showed that single parts of Pandokos write no personal value in logs or records. None looked at the
whole product: the built program in its roles, its files, its backups and its failures. A tenant that leaves also
needs a way to read the texts that hold its tokens.

## Decision

### The canary

Invented values are sent through every path that takes one, then every output is searched. The values hold accents,
apostrophes, spaces, `+` and `@`, so that an encoding changes them. The search does not list the forms a value could
have: it decodes the output again and again (JSON, percent, HTML, base64, hexadecimal, gzip, Unicode forms) and looks
for one canonical form. Each output has a control, something the product writes there, and a planted leak: a search
that misses either fails.

### Where a value may be

The places are written before the first run, as data in `test/personal/tables.go`: what a request holds and what is
expected of each place (token, refused, or clear), the other places where a value may be, and the values that leave in
clear by design. Everywhere else a value is a defect. A new row is a decision of the maintainer.

The export of the text of protected calls ([ADR 0106](0106-the-text-of-protected-calls-over-otlp.md)) is one of the
outputs, read at a collector of the tenant in both modes. It holds tokens, and in the mode of the marked parts the
values left unmarked. No value that leaves in clear by design at another place of a request is in it, and the sealed
headers of its destination are in no export of the tenant.

### The vault in the export

The tenant export holds no token and no value unless it is asked for with `--with vault`. That needs a permission of its
own, `pseudonymization:export`, held by `owner` and `tenant-admin` only. The operation `exportVaultValues` writes its audit
row before the values leave, and does not count as a use of an entry. Without it the export holds the policies without
their content and the bindings.

Rejected: the vault in every export (a copy in clear that no erasure reaches, made without anyone asking); an export
that can be imported (a second form of the vault to protect and to keep compatible).

## Consequences

- A tenant that wants to read its stored texts after it leaves restores them first, or exports the vault.
- An export with the vault is as sensitive as the data it lists, and erasure does not reach it.
- Core files and swap are not proved by the canary; a process killed in the middle of a stream writes no audit row.

## History

- 2026-12-24: accepted by the maintainer after review, for release v0.7.0. A process killed in the middle of a stream writes no audit row: accepted as a known limit.
