# Epic 10 — Hardening: record

Closed 2026-12-27, for v1.0.0 ([release page](../../releases/v1.0.0.md)). The release is complete with its tag, which the maintainer
pushes. Epic file as closed: [epic.md](epic.md). The designs and plans of the five sprints are kept beside this file.

## Outcome

Version 1.0: measured, assessed, restored and upgraded in tests, with a stated promise of what stays stable.

- What v0.5 deprecated is removed. The upgrade from v0.7 does not roll, checks before it drops anything, and has
  [one checklist](../../operations/upgrade.md#the-upgrade-to-v100-step-by-step).
- Load and failure were measured, and the product was corrected where the figures asked for it
  ([performance guide](../../operations/performance.md), [failure behaviour](../../reference/failure-behaviour.md)).
- An automated reviewer that wrote none of the code assessed the code. **No person and no firm outside the project did, and identity
  and sessions were not assessed at all** ([record](../../architecture/threat-model-review-2026-12e.md#limitation)).
- [What 1.x keeps stable](../../reference/stability.md) is one page, and a test holds its names.
- The release workflow publishes the two images and the Helm chart, signed.

Of the criteria of R8, the third is **met in part** ([release page](../../releases/v1.0.0.md#acceptance-of-r8)).

## Sprints

In the order they ran; the numbers are identifiers.

| Sprint | Design and plan | Delivered | Pull request |
|---|---|---|---|
| 10.4 Removal of what v0.5 deprecated | [sprint](10.4-removal-of-v05-deprecations/sprint.md), [plan](10.4-removal-of-v05-deprecations/plan.md) | The removal, the first migrations that do not roll, the check before them, the upgrade from v0.7 | [#242](https://github.com/pandokos/pandokos/pull/242), merged as dc7fcdf |
| 10.1 Performance and resilience | [sprint](10.1-performance-and-resilience/sprint.md), [plan](10.1-performance-and-resilience/plan.md) | The load harness, the failure suite, the corrections that the figures asked for, the published figures | [#243](https://github.com/pandokos/pandokos/pull/243), merged as 5880ac7 |
| 10.5 Known security gaps | [sprint](10.5-known-security-gaps/sprint.md), [plan](10.5-known-security-gaps/plan.md) | What the earlier reviews left open, the default retention of 24 months | [#249](https://github.com/pandokos/pandokos/pull/249), merged as f2f943f |
| 10.2 Security assessment | [sprint](10.2-security-assessment/sprint.md), [plan](10.2-security-assessment/plan.md) | The assessment of fifteen of sixteen areas, its record, the corrections, three fuzz targets | [#260](https://github.com/pandokos/pandokos/pull/260), merged as 1d502ff |
| 10.3 Documentation and 1.0 | [sprint](10.3-documentation-and-1.0/sprint.md), [plan](10.3-documentation-and-1.0/plan.md) | The drill and the upgrade repeated, the promise of 1.x, the chart in a registry, the release page | the pull request that closes this epic |

What differs from a design is the "As built" section of its `sprint.md`.

## Decisions of the maintainer

| Date | Decision |
|---|---|
| 2026-12-25 | SEC-09 and R8 amended: the assessment before 1.0 is made by an automated reviewer, with its limitation stated |
| 2026-12-26 | IAM-17 moves after 1.0 |
| 2026-12-26 | Usage and audit rows are kept for 24 months by default; `0` keeps everything |
| 2026-12-26 | The missed target of GW-17 is revised to what was measured |
| 2026-12-26 | Three findings above low are accepted: F-57, F-59 and F-60 |
| 2026-12-26 | 1.0 goes out with identity and sessions not assessed, and declared so |
| 2026-12-26 | The two high findings that are withheld are corrected on the normal branch, and their advisories are published with 1.0 |
| 2026-12-27 | The three limits on personal data are accepted |
| 2026-12-27 | The decisions taken without the maintainer are confirmed: the words of the README, what 1.x keeps stable and the periods of support, the decision records 0108 to 0112, the changed requirements |

All of them, with those taken without the maintainer, are in [decisions.md](../../../planning/epics/10-hardening/decisions.md).

## What was measured

| What | Where |
|---|---|
| Latency, streams, memory, limits, many tenants, on one shared machine with a mock provider | [performance guide](../../operations/performance.md) |
| Behaviour when a dependency fails or is slow | [failure behaviour](../../reference/failure-behaviour.md) |
| The restore drill on schema 55: 31 cases passed, 645 s | [drill record](../../operations/restore-drill-2026-12d.md) |
| The assessment: 71 findings, none critical, 3 high, 21 medium, 47 low | [record](../../architecture/threat-model-review-2026-12e.md) |
| The changes after the assessment: no new finding | [short record](../../architecture/threat-model-review-2026-12f.md) |

## Decisions recorded

[ADR 0108](../../adr/0108-the-removal-of-what-v0-5-deprecated.md) (the removal),
[0109](../../adr/0109-load-targets-and-what-was-changed-for-them.md) (load targets),
[0110](../../adr/0110-a-turn-for-the-calls-that-read-what-is-not-cached.md) (a turn for the reads),
[0111](../../adr/0111-a-provider-credential-belongs-to-an-address.md) (a credential belongs to an address) and
[0112](../../adr/0112-what-1-0-keeps-stable.md) (what 1.0 keeps stable). ADR 0112 is accepted with the merge of sprint 10.3.

## Known limits

- No independent assessment. Identity and sessions were not assessed. The three accepted limits and the counts of the withheld
  findings are on the [release page](../../releases/v1.0.0.md#the-security-assessment-and-its-limits).
- Three limits on personal data, accepted by the maintainer on 2026-12-27 ([release page](../../releases/v1.0.0.md#known-limits)).
- The release workflow has not run with the chart; only a release candidate shows it.
- The tests call no real provider. Speed was not measured on Kubernetes, on a dedicated machine or on a real network.
- The stability test holds names, not their meaning.
- The restore drill verifies no audit chain of an organization.

## Carried forward

- An assessment from outside the project, **identity and sessions first**.
- IAM-17, the check of how strongly a person signed in.
- The proposals of [10.1, section 18.4](10.1-performance-and-resilience/sprint.md#184-proposals-for-after-10), and what 10.5 moved after
  1.0 ([section 16.2](10.5-known-security-gaps/sprint.md#162-what-moved)).
- A comparison of the OpenAPI documents (O-6), and moving `X.Y` and `latest` after the verification (O-7).
- `tokenizers` 1.0 ([#248](https://github.com/pandokos/pandokos/pull/248)).
- For 1.1: a nightly scan of the older supported minor version; the comparison of OpenAPI documents; `X.Y` after the verification; a
  drill case for the audit chain of an organization.

## Maintainer actions

The steps are in [CONTRIBUTING.md](../../../CONTRIBUTING.md#releasing), and those of this release on its
[page](../../releases/v1.0.0.md#maintainer-actions-outside-the-repository): the release candidate, the public package of the chart, the
tag, the advisories once the corrected images are public, the commit that then completes the record of the assessment, and the branch
`release/1.0`.
