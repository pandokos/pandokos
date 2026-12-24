# Epic 16 — Pseudonymization: record

Completed 2026-12-24 for v0.7.0, which is **built and not released**: there is no tag and no release page yet (the
[draft](../../releases/v0.7.0-draft.md) is current). Epic file as closed: [epic.md](epic.md). The designs and plans of
the five sprints stay under [planning/epics/16-pseudonymization](../../../planning/epics/16-pseudonymization/epic.md).

## Outcome

The personal data a tenant chooses to protect does not reach a model provider in clear, within the limits below. This
is the third module on the security kernel, `pseudonymization`. The [guide](../../operations/pseudonymization.md) is
for operators and administrators, [protected model calls](../../operations/protected-calls.md) says what the gateway
does, the [integration guide](../../operations/pseudonymization-integration.md) is for the authors of applications, and
the [recognizer guide](../../operations/recognizer.md) covers the second container.

**What a tenant does.** It writes a policy (kinds, its own expressions and terms, values never to replace) and binds
service accounts to it, or makes it the default. The model calls of those accounts name a scope; the gateway replaces
personal values with tokens before the request leaves and restores the answer, streams included. A program that keeps or
moves the data itself uses the direct API. The tenant erases a person, a value or a scope, exports its policies and, on
request, the values of its vault, and may have the text of protected calls, with tokens, sent to a collector of its own.
Accounts without a policy are served as before.

**What an operator does.** Runs the second image, the recognizer, when names and addresses must be found: it is
optional, off by default, and has no database, key or tenant.

## Sprints

| Sprint | Design and plan | Delivered | Pull requests |
|---|---|---|---|
| 16.1 The recognizer | [sprint](../../../planning/epics/16-pseudonymization/16.1-the-recognizer/sprint.md), [plan](../../../planning/epics/16-pseudonymization/16.1-the-recognizer/plan.md) | The second image and its contract, the Go client, the rules and lists of names, Compose and chart, the measurements of coverage, memory and time | [#206](https://github.com/pandokos/pandokos/pull/206), merged as 29732ad |
| 16.2 The vault and the direct API | [sprint](../../../planning/epics/16-pseudonymization/16.2-the-vault-and-the-direct-api/sprint.md), [plan](../../../planning/epics/16-pseudonymization/16.2-the-vault-and-the-direct-api/plan.md) | The module, the vault by scope, the register of people, similar words, the operations of the direct API, retention, erasure, audit of restorations | [#229](https://github.com/pandokos/pandokos/pull/229), merged as 91429df |
| 16.3 Detection and policies | [sprint](../../../planning/epics/16-pseudonymization/16.3-detection-and-policies/sprint.md), [plan](../../../planning/epics/16-pseudonymization/16.3-detection-and-policies/plan.md) | Checked patterns of six kinds, the tenant's expressions and terms, policies and bindings with a permission to weaken, refusal | [#230](https://github.com/pandokos/pandokos/pull/230), merged as 86fbb3a |
| 16.4 Inside the gateway | [sprint](../../../planning/epics/16-pseudonymization/16.4-inside-the-gateway/sprint.md), [plan](../../../planning/epics/16-pseudonymization/16.4-inside-the-gateway/plan.md) | The `Pseudonymizer` port, the pseudonymized call with streams restored for both families; then the export of its text over OTLP | [#234](https://github.com/pandokos/pandokos/pull/234), merged as 0c04004; [#235](https://github.com/pandokos/pandokos/pull/235), merged as 87b6684 |
| 16.5 Lifecycle and proof | [sprint](../../../planning/epics/16-pseudonymization/16.5-lifecycle-and-proof/sprint.md), [plan](../../../planning/epics/16-pseudonymization/16.5-lifecycle-and-proof/plan.md) | Export, deletion, move and restore proved; the vault in the tenant export on request; the canary of personal values; SDK tests; the live measure; the guides | [#232](https://github.com/pandokos/pandokos/pull/232), merged as 10a4953; [#233](https://github.com/pandokos/pandokos/pull/233), merged as 95e4529; [#236](https://github.com/pandokos/pandokos/pull/236) |

What differs from a design is the "As built" section of its
`sprint.md`.

## Decisions of the maintainer

| Date | Decision |
|---|---|
| 2026-12-21 | The statistical detection of names and addresses enters the plan before 1.0 |
| 2026-12-22 | No vault without a scope |
| 2026-12-23 | The recognizer is the first sprint, since it can stop the epic, and runs in a second, optional container |
| 2026-12-23 | A vault belongs to a scope, not to the whole tenant; the text of protected calls may be exported to the tenant's trace viewer; people, first names and surnames share one counter |
| 2026-12-23 | Coverage is accepted when the lower end stays above 90%, stated as measured beside the target of 95%; no second person checks the corpus |
| 2026-12-24 | **A scope is required by default** through the gateway, and is turned off only explicitly (`scope_required: false`), which is a weakening |
| 2026-12-24 | **Near misses are protected**: an Italian tax code or Italian IBAN with one wrong character is replaced too |
| 2026-12-24 | **The values of the vault are in the tenant export only on request**, with a permission of its own, `pseudonymization:export`, held by `owner` and `tenant-admin` only |
| 2026-12-24 | **The sentence that tells the model how to write the tokens** is approved; the application sends it ([integration guide](../../operations/pseudonymization-integration.md)) |

## What was measured

Every text was invented, and no person outside the project checked a corpus.

**Coverage** (model digest and method in [16.1](../../../planning/epics/16-pseudonymization/16.1-the-recognizer/sprint.md),
section 13, and [16.3](../../../planning/epics/16-pseudonymization/16.3-detection-and-policies/sprint.md), section 18):

| What | Result | Target |
|---|---|---|
| Names of people | 1,032 of 1,090 (94.7%), at least 93.2% | at least 95% at the lower end: **missed**, accepted |
| Addresses | 1,065 of 1,100 (96.8%), at least 95.6% | met |
| Names in other alphabets | 56 of 200 (28%) | none set: **not covered** |
| E-mail, phone, tax code, IBAN, card, VAT number | 2,000 of 2,000 each, on a second draw after the first one failed for four kinds | at least 99%: met |
| Mistyped Italian tax codes and IBANs | 2,000 of 2,000 each | met |
| Texts with no value that hold a phone | 78 of 3,000, order numbers and wrong VAT numbers | at most 90: met |

**Latency and memory.** None of this is on a reference server.

| What | Result |
|---|---|
| Memory of the recognizer | at most 376 MiB of 600: met |
| 1,500 characters of prose within 1 s | met; codes take 2.2 to 3.0 s |
| A chat message within 100 ms at the 95th percentile | **met only one at a time and at 1 a second**; 104 to 134 ms from 2 to 5 a second |
| Time added by a policy to a chat message, without the recognizer | **over** its budgets (3.4 ms against 1, 10 ms against 3), on a shared machine |
| Calls of the direct API on a vault of 100 entries | **over** their budgets (protect 18 to 36 ms against 10), on a loaded machine |
| The audit row of a restoration, at 100 restorations a second | 8.5 to 9.5 ms at p95 against 25 on a machine that was not busy; **missed** with 8 callers without a pause (35 to 56 ms) |
| A protected turn of a conversation through the gateway | 620 to 750 ms; a recognizer of two CPUs reads about 1,300 new characters of prose a second |
| A cold prompt of 50,000 characters | **refused** with `503` until retries have done it |

**Altered tokens with real models.** `make live` counts them with one model of each family, through the product.
Three arms of four pass (at most 2 altered); prose with `gpt-6-luna` fails with 5.

| Arm | Model | Run 1: sentence 1, corpus 1 | Run 2: sentence 2, corpus 2 | At most 2 |
|---|---|---|---|---|
| prose | `claude-haiku-5-5` | 5 of 602 (0.83%) | 0 of 602 (at most 0.63%) | passes |
| prose | `gpt-6-luna` | 31 of 602 (5.15%) | 5 of 602 (0.83%; 0.36% to 1.93%) | **fails** |
| tools | `claude-haiku-5-5` | 49 of 600 (8.17%) | 0 of 600 (at most 0.64%) | passes |
| tools | `gpt-6-luna` | 1 of 289, not complete | 0 of 600 (at most 0.64%) | passes |

The five are a surname without its signs (`COGNOME_3`). What changed between the runs is in the sprint 16.5, section 16.

**Budgets of 16.5** (`make budget`, on a quiet machine): **not run**.

## Decisions recorded

[ADR 0102](../../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md) (the
recognizer), [0103](../../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) (the vault),
[0104](../../adr/0104-detection-policies-and-refusal.md) (detection, policies and refusal),
[0105](../../adr/0105-protection-inside-the-gateway-and-the-restoring-of-answers.md) (protection inside the gateway),
[0106](../../adr/0106-the-text-of-protected-calls-over-otlp.md) (the export of the text) and
[0107](../../adr/0107-the-canary-of-personal-values-and-the-vault-in-the-export.md) (the canary, and the vault in the
export). **All six are proposed**: the maintainer accepts them at the final review.

## Known limits

- Pseudonymized data is still personal data. Detection is not perfect: a name that neither the recognizer nor a list
  knows leaves in clear, and so do dates of birth and most names in other alphabets.
- Places of a request that leave in clear by design: participants' names that only the recognizer would know, reasoning
  blocks, definitions of tools and schemas, connectors, keys of `metadata`, identifiers and names of tools, and names in
  metadata headers ([guide, section 16](../../operations/pseudonymization.md#16-what-the-provider-sees)).
- A token that the model writes in prose without its signs (`COGNOME_3`) is neither restored nor reported to the caller.
- A readable reasoning block is searched for what is known and is not treated as text (open point O-1 of 16.4).
- Under `analyse: marked`, what is not marked leaves in clear, to the provider and to the export of the text.
- A process killed in the middle of a stream has given restored values and written no audit row.
- Core files and swap are not proved. Erasure deletes rows and is not cryptographic: a backup opens them until it
  expires.
- A scope is not an access control: an account with the permission can name any scope of its tenant.
- The vault is opened by the administration and gateway processes; whoever controls one reads it.
- The threat model has no rows yet for the recognizer, the vault and protected calls.

## Left out

Training a model; reading images, audio and files; realistic invented values instead of tokens; deciding by itself who
is who; lists and figures for other languages than Italian; conversations kept at the provider and batch answers, which
are refused for protected accounts; restoring reasoning; router mode, after 1.0, which reuses the port and the module.
Not tried: the Go SDK of Anthropic, the arm64 image of the recognizer, its release workflow.

## Maintainer actions

- Decide on the arm of the live measure that fails (prose with `gpt-6-luna`, 5 of 602: accept it, or restore
  or list such a token, or change the sentence, and measure again); run `make budget` on a quiet machine.
- Amend the wording of PSN-12 and of the acceptance criteria of R7, or say in the release page that the requirement is
  met in part; close the wording of PSN-10.
- Accept ADR 0102 to 0107.
- Name the reference server; make a release candidate; make the package `pandokos-recognizer` public after its first
  push.
- Write the review record of the threat model for v0.7; decide O-1 of 16.4 and the limit on audit.
- Before the upgrade of an installation with custom roles that export a tenant, add `pseudonymization_policy:read`
  ([upgrade notes](../../releases/v0.7.0-draft.md)).
- Tag v0.7.0 and move `test/upgrade/PREVIOUS`.
