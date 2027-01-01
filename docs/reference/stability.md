# What 1.x keeps stable

What you can build on when you run Pandokos 1.x or write a program for it, what can change in a minor version, how
something is removed, and how long a version gets corrections. The decision is
[ADR 0112](../adr/0112-what-1-0-keeps-stable.md).

**The rule.** Within 1.x, what this page lists as stable is not removed, not renamed and not given another meaning. It
can grow. A removal waits for 2.0.

## What is stable, and what is not

### Interfaces for programs

| Surface | Stable | Can change in a minor version |
|---|---|---|
| **Administration API** `/v1` ([reference](admin-api.md)) | The paths, the operation IDs, the members and their meaning, the error codes and the status of each, the names of the [permissions](permissions.md), the built-in roles and what each may do today | New operations, optional members of a request, members of an answer, codes, values of a list, permissions and roles. The text of a message. **Your client ignores a member, a code and a value that it does not know** |
| **Model calls** ([gateway guide](../operations/gateway.md)), **brokered calls** ([connections guide](../operations/connections.md#10-calling-through-a-connection)) and **pseudonymization** ([guide](../operations/pseudonymization.md)) | The paths, the headers that start with `X-Pandokos-`, the error codes of Pandokos, and how a caller is authenticated. Of a model call, Pandokos changes only what the [gateway guide](../operations/gateway.md#3-what-pandokos-changes-in-a-request) lists; everything else that is forwarded is forwarded as it is | What a provider or an external API changes. Which headers are forwarded, in addition to those of today. Which members of a request are refused because they get around a limit or the protection. The text of a message |
| **Events** ([reference](events.md)) | The types that end in `.v1` and their members, the envelope, the signature, and the delivery: at least once, with an `id` that stays the same, while the receiver accepts the event within the attempts and the retention that you configure. After the last attempt a tenant's event becomes a dead letter that can be replayed, and an event of an organization's webhook is skipped ([events guide](../operations/events.md#3-delivery-retries-dead-letters-replay-and-rewind)) | New types, and new members in `data` and in the envelope. The published schema of a `.v1` type gets the new members too: do not refuse an event because an older copy of the schema does not have a member. A new meaning is a new type, `.v2`, sent beside `.v1` |

### Files

| Surface | Stable | Can change in a minor version |
|---|---|---|
| **Declarative document** `pandokos: v1` ([guide](../operations/declarative.md)) | A document written by, or for, an earlier 1.x is read by a later one | New members. An earlier version refuses a member that it does not know, so a document of a later version may not work there |
| **Tenant export**, version `1` ([guide](../operations/tenant-export.md)) | The files, their members and the meaning of these: a program that reads an export of an earlier 1.x reads one of a later one | New files and new members, also in the published schema: a reader ignores what it does not know |
| **Audit export**, encoding `pandokos-audit-v1` ([guide](../operations/audit.md#3-the-chain)) | How a row is hashed. `pandokos audit verify --file` of a later 1.x verifies an export of an earlier one | New actions, and new members in the detail of a row |

The **bundle of an organization's move** is not a file to keep. Both cells must have the same schema, or the import refuses it:
move between cells that run the same version ([move guide](../operations/organization-move.md#2-what-you-need)).

### Running it

| Surface | Stable | Can change in a minor version |
|---|---|---|
| **Configuration** ([reference](../operations/configuration.md)) | The keys, the environment variables, their meaning and their format. **A default that deletes, opens or locks out does not change**: `security.strict_secret_files` stays off in the program, and the 24 months of `retention.usage_months` and `retention.audit_months` do not get shorter | New keys. Another default changes only with a line in "Upgrade notes" of the release page |
| **Helm chart** ([guide](../operations/kubernetes.md)) | The names and the meaning of the values, the names of the objects that the chart creates, and the selectors | New values, other templates and labels. The versions of Kubernetes, as [below](#platforms) |
| **Command line** | The commands, the flags, the exit codes and the output of `-o json` | The text for people. New commands, flags and members of the JSON output |
| **Metrics** ([reference](metrics.md)) | The names, the units, the kinds, and the names and the listed values of the attributes. This includes the names that come from the OpenTelemetry conventions | New instruments, attributes and values. The buckets of a histogram |
| **Logs** ([reference](logs.md)) | The message and the names of the fields of every line that can have the level `warn` or `error` | Lines that have only the levels `info` and `debug`. New lines and new fields |
| **Recognizer** ([contract](recognizer-contract.md)) | Version 2 of the contract | Which text is found. A new model changes it, and the release page says so. New optional members, kinds, languages and countries |

### Personal data

- **The names of the kinds** and **the members of a pseudonymization policy** are stable, as the rest of the administration API.
- **A token that was written is still restored.** The words of the labels, in each language, are not changed or given to another kind.
- **A kind or a language added later reserves new words.** You may already use one of them as a label of your own. Your old tokens stay readable: in
  a scope that holds values under that label, the word goes on naming your values, and that kind is refused there until you erase them. A policy that
  writes such a label is refused until you rename it. The release page names the new words.

### The exit codes of `pandokos upgrade check`

| Code | Meaning |
|---|---|
| 0 | nothing is refused and nothing is protected less |
| 1 | the check could not be made |
| 2 | wrong usage |
| 3 | at least one item to read |

A new reason of an item can be added in a minor version. A program reads the code and the members it knows
([upgrade guide](../operations/upgrade.md#the-check-before-the-upgrade)).

### Upgrades

- You can upgrade from any patch of the previous minor version, without loss of data ([upgrade guide](../operations/upgrade.md)).
- From 1.0 on, a minor version **rolls** from the one before it: the installation serves during the upgrade. If one cannot roll, the
  release page of the minor version **before it** says so, and the page of the new one says it first.
- A new built-in role can have the name of a custom role of a tenant. The upgrade then asks to replace the custom role
  before it is complete, as [the one to v0.6](../operations/upgrade.md#the-upgrade-to-v06-connections) did.

### Not an interface

- **The database schema.** Only Pandokos writes it. The scripts of `deploy/postgres` belong to the version they come with. A query of your
  own, or one that a guide shows to look at a table, can stop working with any minor version.
- **The Go code.** No package is made to be imported, also where the compiler allows it: what is outside of `internal` is commands, examples,
  experiments and tests.
- `credential-broker.private_networks`. It is deprecated from its first release, and a minor version can replace it
  ([configuration](../operations/configuration.md)).

## Platforms

| Platform | Which versions | When one is dropped |
|---|---|---|
| PostgreSQL, Valkey | Every major version from the oldest to the newest that the tests run, today PostgreSQL 16 to 19 and Valkey 8 to 9 ([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)) | Not while its own project supports it. After that, in a minor version, and the release page of the minor version before it says so |
| Kubernetes | The three newest minor versions that the cluster tests can run ([Kubernetes guide](../operations/kubernetes.md#2-supported-versions-and-how-they-move)) | In a minor version of Pandokos, when it is no longer one of the three. This can be before Kubernetes ends its own support. The release page says so in "Upgrade notes" |

A new major version of PostgreSQL or Valkey is supported when the tests run it, not before.

## How something is removed

1. **It is announced** on a release page and in the table below, with what to use in its place.
2. **It keeps working** until 2.0, and for at least six months after the announcement, whichever is later. Where it is possible, a
   warning in the log or in the answer says that it is used.
3. **It is removed** in 2.0 or later.

| Deprecated | Since | Use |
|---|---|---|
| Nothing that this page lists as stable | | |

**The exception.** The correction of a weakness can break something in a minor or in a patch version, when there is no other way. The release
page then says first what stops working and what to do.

## Supported versions

| Version | What it gets |
|---|---|
| The newest minor version of 1.x | Every correction, in patch versions |
| The minor version before it | Corrections of security only, for 90 days after the newest one is released |
| Older minor versions of 1.x | Nothing: upgrade, through each minor version in turn |
| 0.7 and earlier | Nothing. Their support ends with the release of 1.0.0 |

Which versions these are today is in [SECURITY.md](../../SECURITY.md#supported-versions).

## What holds this promise

A test of the repository, `TestStableNames`, has a list of the names of 1.0: operations and their paths, error codes, permissions, configuration keys
and variables, metrics with their units, log messages from `warn`, commands, chart values and event types. It fails when one of them is gone from the
code. **It holds names, not meaning**, and not every name: the built-in roles, the paths and headers of model and brokered calls,
the members of the administration API, of events and of files, the flags and exit codes, the kinds and attributes of metrics, the
fields of log lines and the names of the objects of the chart are not in it. These, and that a name still means the
same, are for the review of each change.
