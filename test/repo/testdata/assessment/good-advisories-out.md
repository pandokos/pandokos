# Security assessment, a small record for the tests of the form

- Reviewed by: an automated reviewer that wrote none of the code, for the maintainers.
- Withheld: 0 findings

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

### A1 First

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | tried with a request |
| Can two? | broken | F-57 |

### A2 Second

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | not tried | no identity provider here |

### A3 Third

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A4 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A5 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A6 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A7 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A8 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A9 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A10 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A11 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A12 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A13 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A14 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A15 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

### A16 Area

| Question | Result | How, finding or reason |
|---|---|---|
| Can one? | held | read |

## Findings

| Finding | Decision | Severity | Released | Shown by | Deferred to | Accepted by | What was found |
|---|---|---|---|---|---|---|---|
| F-57 | fixed | low | no | `repo.TestThreatModelReview` | - | - | A small thing |
| F-58 | fixed | high | yes | `repo.TestThreatModelReview` | - | - | A thing |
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
| One | TB-1 | 2026-11-24 | as stated, read |
| Two | TB-2 | 2026-11-24 | as stated, run |

### The limits stated by sprint 10.5

| Limit | This assessment |
|---|---|
| Three | as stated |

## Not assessed

- A2: no identity provider here.
