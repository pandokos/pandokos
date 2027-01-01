# 0112. What 1.0 keeps stable

- Status: accepted
- Date: 2026-12-27

Amends [ADR 0075](0075-upgrade-policy-and-the-tested-upgrade.md) (points 1 and 3) and point 4 of
[ADR 0080](0080-supported-majors-of-postgresql-and-valkey.md). Requirement OPS-13; sprint 10.3.

## Context

Before 1.0 a minor version could break compatibility and only the latest minor was supported. A version 1.0 says that this ends, and semantic
versioning asks for a public interface to be declared. Pandokos has many: an API, the calls of the models, events, files, a configuration, a chart,
metrics, logs, a command line. Without a list, each reader guesses which of them can be relied on, and a refactoring breaks one of them without
anybody seeing it. The project has one maintainer, so what is promised has a cost that has to be bearable.

## Decision

1. **One page is the promise**: [what 1.x keeps stable](../reference/stability.md). It says for each surface what is stable and what can change in a
   minor version. The other documents link it and repeat nothing.
2. **The rule.** Within 1.x what is listed is not removed, renamed or given another meaning. It can grow. A removal waits for 2.0.
3. **A default that deletes, opens or locks out does not change in a minor version.** Another default changes with a line in "Upgrade notes".
4. **Logs are stable from `warn`**: alerts are written on these lines. Those of `info` and `debug` can change.
5. **The database schema and the Go code are not interfaces.**
6. **Deprecation.** It is announced on a release page and on the page of the promise. What is deprecated keeps working until 2.0 and for at least six
   months, whichever is later.
7. **The correction of a weakness is the exception.** It can break something in a minor or a patch version when there is no other way, and the release
   page says it first.
8. **A minor version of 1.x rolls from the one before it.** When one cannot, the release page of the minor before it says so.
9. **Supported versions.** The newest minor gets every correction. The one before gets corrections of security for 90 days after the newest is released.
   0.7 and earlier end with 1.0.0.
10. **Platforms.** A major version of PostgreSQL or Valkey is not dropped while its own project supports it, and the minor before the one that drops
    it announces it. Kubernetes keeps the rule of [ADR 0083](0083-the-helm-chart-and-the-supported-kubernetes-versions.md): the three newest minors.
11. **A test holds the names.** A list of the names of 1.0 is in the repository, and `TestStableNames` fails when one is gone from the code. The list
    changes before 2.0 only by the names of a new minor.

## Consequences

- A name of 1.0 costs until 2.0. Removing one is a deprecation, not a refactoring.
- The test holds names and not meaning: a member that changes its type or a field that says something else is for the review of the change.
- A migration that does not roll must be known one minor version before.
- For 90 days there are two maintenance branches, and a correction of security is brought to both.
- Kubernetes can drop out of the range before its own project ends the support of a minor version: the cluster tests cover three.

## Alternatives considered

- **Promise the administration API only.** It is what most projects do, and an operator would find out which alert, value or key broke by its silence.
- **Everything is stable, the log lines of `info` too.** Every message would be frozen, for lines that nobody writes an alert on.
- **No support for the minor before.** Operators would have one day to upgrade when a weakness is published.
- **Support for a year.** It is a branch, with its CI, for each minor of that year.
- **A comparison of the API document, member by member.** It holds more than names. It needs a tool to choose and pin; it can be added without
  changing the promise.
- **The same rule for Kubernetes as for PostgreSQL.** It would need a fourth version in the cluster tests for some months of each year.

## History

- 2026-12-27: proposed, for release v1.0.0.
- 2026-12-27: accepted with the merge of sprint 10.3, for release v1.0.0.
- 2027-01-01: before the tag, what 1.x keeps includes version 2 of the recognizer's contract, the names of the kinds of personal data and the
  members of a pseudonymization policy ([ADR 0113](0113-the-recognizer-finds-and-pandokos-replaces.md),
  [ADR 0114](0114-kinds-their-levels-language-and-country.md)).
