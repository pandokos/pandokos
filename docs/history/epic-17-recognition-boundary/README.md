# Epic 17 — Recognition boundary: record

Closed 2027-01-01, for v1.0.0 ([release page](../../releases/v1.0.0.md)). The release is complete with its tag, which the maintainer
pushes. Epic file as closed: [epic.md](epic.md). The designs and plans of the four sprints are kept beside this file; the design of the
whole epic is the [recognition design](../../../planning/proposals/recognition-design.md), marked with what was built otherwise.

## Outcome

**The recognizer finds. Pandokos replaces.**

- The recognizer finds every kind of data, for five languages and six countries, and says what each value is
  ([contract version 2](../../reference/recognizer-contract.md)). It is built without Presidio, and its rules and lists are data.
- Pandokos holds no list, rule or format that finds personal data, and a test of the repository fails if one comes back. Without a
  recognizer it replaces the values a scope already knows. Without a policy, `protect` replaces known values only and looks for
  nothing else.
- **1.0 is a breaking change for pseudonymization.** The upgrade stops on a database that holds a policy or a stored value of 0.x,
  which are [removed with v0.7 first](../../operations/upgrade.md#pseudonymization-data-of-0x). Nothing of 0.x is converted or read.
- A [review](../../architecture/threat-model-review-2027-01.md) by an automated reviewer that wrote none of the code read the changed
  parts. **It is not an independent assessment, and identity and sessions stay not assessed.**

## Sprints

| Sprint | Design and plan | Delivered | Pull request |
|---|---|---|---|
| 17.1 The new recognizer | [sprint](17.1-the-new-recognizer/sprint.md), [plan](17.1-the-new-recognizer/plan.md) | Contract version 2, the engine without Presidio, modules as data, the measures | [#275](https://github.com/pandokos/pandokos/pull/275), merged as 52ec07fc |
| 17.2 Pandokos uses it | [sprint](17.2-pandokos-uses-it/sprint.md), [plan](17.2-pandokos-uses-it/plan.md) | The new contract, language and country, policies that list their kinds; everything that finds data out of the binary | [#281](https://github.com/pandokos/pandokos/pull/281), merged as be0a3da0 |
| 17.3 Pandokos alone | [sprint](17.3-pandokos-alone/sprint.md), [plan](17.3-pandokos-alone/plan.md) | Known and declared values without a recognizer, similar words, the tenant's terms; the code that read data of 0.x removed | [#282](https://github.com/pandokos/pandokos/pull/282), merged as e6e50d2b |
| 17.4 Upgrade, proof and 1.0 | [sprint](17.4-upgrade-and-proof/sprint.md), [plan](17.4-upgrade-and-proof/plan.md) | The stop of the upgrade, the review and its corrections, the documents of 1.0 | the pull request that closes this epic |

The design of the epic was merged with [#273](https://github.com/pandokos/pandokos/pull/273), as fe4363cb. What differs from a design
is the "As built" section of its `sprint.md`.

**Review rounds.** 17.3 had three: 4 findings, then 2, then none. 17.4 had three blind reviewers and a second reader, with
[their record](../../architecture/threat-model-review-2027-01.md).

## Decisions of the maintainer

In the order they were taken.

| Date | Decision |
|---|---|
| 2026-12-31 | The whole design of the boundary: the recognizer finds, Pandokos replaces |
| 2027-01-01 | A name declared as one text is looked for whole only |
| 2027-01-01 | The recognizer judges every known name; without one, all are replaced |
| 2027-01-01 | Without a policy, `protect` replaces known values only and looks for nothing else |
| 2027-01-01 | **1.0 is a breaking change: no compatibility with the pseudonymization data of 0.x, and the upgrade stops on it.** It closed 17.2 M-2, what 17.3 said of the rows of v0.7, and M-1 to M-7 of the first design of 17.4 |
| 2027-01-01 | The words of the labels are reserved in five languages |
| 2027-01-01 | The labels in French, German and Spanish ship without a review by a native speaker, and the pages say so |
| 2027-01-01 | The requirements PSN-02, 03, 04, 11, 12 and 14 as amended |
| 2027-01-01 | The 100 ms of PSN-12 are measured by the maintainer before the tag |
| 2027-01-01 | ADR 0115 is accepted; addresses and values of `others` are compared with their signs |
| 2027-01-01 | Epic 10 is not reopened; three things are proved again in 17.4 |
| 2027-01-01 | Identity and sessions stay not assessed |

<a id="decisions-to-confirm"></a>

## Decisions confirmed on 2027-01-02

Taken during the sprints without the maintainer, who confirmed all of them as they are on 2027-01-02, after `v1.0.0-rc.1`.

| From | Decision |
|---|---|
| 17.4, M-1 | The stop stays in migration `0057`, so a stop costs the restore of the backup |
| 17.4, M-2 | Nothing is built for a word that a later release reserves |
| 17.4, M-3 | A tenant that is being deleted also stops the upgrade |
| 17.4, T-1 | `IBAN` is no longer a reserved label |
| 17.4, review | `0057` moves the numbers of the scopes whose labels changed meaning |
| 17.4, review | The limits that the review records as low |
| 17.4, review | Two of those limits are in v0.7 too (F-135, F-136); they are described in the record, not through an advisory |
| 17.3, T-3 | A declared name is restored as declared, with no capitals added |
| 17.3, T-5 | `others` is the reading taken of "words that are not one person" |
| 17.2, T-5 | The recognizer beside Pandokos asks for 1 CPU; the figures of PSN-12 are for 2 |

Also accepted as limits of 17.3: a phone learnt without a prefix and then written with one stays in clear when the recognizer finds
nothing; and a token that lost a bracket. 17.3 was meant to delete more product code than it adds: **not met** (1,325 lines added,
917 deleted).

ADRs 0113, 0114 and 0115 are accepted.

## What was measured

| What | Where |
|---|---|
| The new recognizer by kind, language and country, Italian against v0.7, time and memory, on a virtual machine that is not the reference server | [17.1, section 13](17.1-the-new-recognizer/sprint.md#13-as-built). The harmless words marked in the Italian sets are 2.4 and 3.8 times those of v0.7 |
| Protected calls, names of tools and identifiers, on a loaded machine | [17.2, section 12](17.2-pandokos-uses-it/sprint.md#12-as-built) |
| The restore drill on schema 57, the load of ordinary calls, and the figures of the release | [17.4, section 12](17.4-upgrade-and-proof/sprint.md#12-as-built) |
| The review: fifteen findings, none critical, 1 high, 4 medium, 10 low; the five above low corrected | [record](../../architecture/threat-model-review-2027-01.md) |

After the sprints the maintainer chose the reference machine of 1.0, a virtual machine in the cloud (Intel Xeon at 2.30 GHz, 4 CPUs), and the figures of time, memory and load that the
sprints left as not measured were taken there on 2027-01-01. They are on the [release page](../../releases/v1.0.0.md#recognition): the time and the memory of PSN-12 are met.

## Decisions recorded

[ADR 0113](../../adr/0113-the-recognizer-finds-and-pandokos-replaces.md) (the boundary, contract version 2, the engine),
[0114](../../adr/0114-kinds-their-levels-language-and-country.md) (kinds and levels, language and country) and
[0115](../../adr/0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md) (the module alone, and who decides on a known word).

## Known limits

- What the recognizer misses leaves in clear, and a recognizer that leaves values out cannot be noticed
  ([residual exposures](../../architecture/threat-model-review-2027-01.md#residual-exposures)).
- No independent assessment. Identity and sessions were not assessed.
- The texts that measure the recognizer are invented and written inside the project; no native speaker reviewed the labels in French,
  German and Spanish.
- Between the removal of the policies on v0.7 and the new ones on 1.0, nothing is protected.
- Tokens with the new labels were not tried with real models.
- The others are on the [release page](../../releases/v1.0.0.md#known-limits).

## Carried forward

- Issues [266](https://github.com/pandokos/pandokos/issues/266) to [269](https://github.com/pandokos/pandokos/issues/269): labels and
  titles read by native speakers.
- `tokenizers` 1.0, the update that dependabot proposes.
- `make live`.

## Maintainer actions

Those of the release are on its
[page](../../releases/v1.0.0.md#maintainer-actions-outside-the-repository).
