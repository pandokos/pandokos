# Security assessment, a small record for the tests of the form

- Reviewed by: an automated reviewer that wrote none of the code, for the maintainers.
- Withheld: 1 finding, until the advisory published with v1.0.0

## Limitation

> This assessment was made by an automated reviewer that wrote none of the code. It is not an independent
> assessment: no person and no firm outside the project has assessed Pandokos. The assessor was given the code and
> what the project promises in public, and not the authors' conclusions. The reviews of the earlier records were
> made with the same kind of tool; this one differs in what the assessor was given and in having written nothing of
> what it read, not in kind. What such a reviewer tends to miss, it missed here too. Read "Not assessed" before you
> rely on this record.

## Outcome

The findings F-57 to F-59.

## Method

Sixteen areas.

## What was attacked

Totals, for all the areas together: 15 questions held, 1 broken by a finding that is described below, 1 not tried.

Questions left out until the advisories: 1

The areas that were assessed:

- A2 Area
- A3 Area
- A4 Area
- A5 Area
- A6 Area
- A7 Area
- A8 Area
- A9 Area
- A10 Area
- A11 Area
- A12 Area
- A13 Area
- A14 Area
- A15 Area
- A16 Area

A1, the first, was not assessed.

## Findings

| Finding | Decision | Severity | Released | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|---|---|
| F-57 | fixed | low | no | `repo.TestThreatModelReview` | - | - | A small thing |
| F-58 | withheld | high | - | - | - | - | - |
| F-59 | accepted | medium | yes | A sentence | - | accepted by the maintainer on 2026-12-26 | A limit |

## Status of every identifier

| ID | Status | Proof checked | Note |
|---|---|---|---|
| TB-1 | proved | run without the control | - |
| TB-2 | proved | read | - |
| TB-3 | proved | not runnable here | needs a cluster |

## Residual exposures

| Exposure | Where | Accepted | This assessment |
|---|---|---|---|
| One | TB-1 | 2026-11-24 | stated |
| Two | TB-2 | 2026-11-24 | stated |

### The limits stated by sprint 10.5

Three limits, for all of them later.

## Not assessed

- No identity provider here.
