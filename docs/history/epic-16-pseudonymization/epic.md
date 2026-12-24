---
id: EPIC-16
title: Pseudonymization
status: done
release: v0.7
depends_on: [EPIC-14, EPIC-13]
---

# Epic 16 — Pseudonymization

## Outcome

The personal data a tenant chooses to protect does not reach a model provider in clear. For a service account the
tenant has protected, the request that goes to the model is **pseudonymized** — e-mail addresses, phones, tax codes,
IBANs, cards, the tenant's own patterns and terms, names of people and addresses become short tokens such as
`<EMAIL_1>` or `<NAME_1> <SURNAME_2>` — and the answer that comes back is **restored**, streaming included. These are
the only two operations; no part of a request has rules of its own. If protection is required and cannot be given, the
call is refused and nothing is forwarded. For every other account nothing changes.

Tokens belong to a **scope** chosen by the caller, for example a contact: inside it a value keeps its token from one
call to the next, and erasing the scope erases the person. A call of a protected account names a scope: without one it
is refused, unless its policy says `scope_required: false`, for callers that want calls that store nothing (tokens then
live for one call). A direct API gives the same two operations to programs that keep or move the data themselves.

What to protect is the responsibility of the caller: Pandokos offers the service and is an intermediary. Pseudonymized
data is still personal data (GDPR, article 4(5)): the module lowers the risk, it does not remove the obligations.

This is the third module on the kernel of epic 14, `pseudonymization` (Go package `pseudonymization`). `llm-gateway`
uses it through a port of its own, `Pseudonymizer`. Names and addresses are found by a **recognizer** that runs in a
second container, optional and without state; everything else is Go code in the binary.

The design is the accepted [pseudonymization proposal](../../../planning/proposals/pseudonymization-high-level-design.md); the
identifiers `S-n` and `X-n` and the section numbers below refer to it. It amends sections 9.2, 9.3 and 11.4 of the
[kernel and modules proposal](../../../planning/proposals/kernel-and-modules-high-level-design.md).

**Amended on 2026-12-23 by the maintainer**, with the acceptance of that proposal: the recognizer moves from the third
sprint to the first, because it can stop the epic; the vault belongs to a scope and no longer to the whole tenant; the
text of protected calls can be exported to the tenant's trace viewer. The first integrator uses the protection inside
the gateway, with markers and similar words from the start, so it needs every sprint up to 16.4.

## Decisions it implements

The ADRs are written by the sprints. Expected records:

| Record | Decisions | Sprint |
|---|---|---|
| The recognizer: a second container, its contract, the model and how it was chosen | S-7, S-11 | 16.1 |
| The token vault: scopes, tokens per word, the register, erasure | S-4, S-5, S-12; amends K-12 and P-9 | 16.2 |
| Detection, policies and refusal | S-2, S-3, S-6, S-13 | 16.3 |
| The `Pseudonymizer` port and the restoration of answers | S-1, S-8, S-9, S-14; K-6, K-11, P-6 | 16.4 |
| The text of protected calls over OTLP; complements [ADR 0015](../../adr/0015-observability.md) and [ADR 0055](../../adr/0055-operational-telemetry-holds-no-tenant-data.md) | S-15 | 16.4 |

From the kernel and modules proposal: P-3 and K-8 (key domains), K-9 (mode A only), K-10 (the module contract), P-1
(after the broker).

## Sprints

### 16.1 The recognizer

The riskiest part, and the only one that adds something to the installation.

- The recognizer: Rizzo-PII with a reduced vocabulary and 8-bit weights, in a second signed image with ONNX Runtime. It
  takes texts and returns positions, kinds and scores. It has no database, no keys and no tenant, and writes nothing.
- The HTTP contract between Pandokos and the recognizer, small and versioned, with the name and digest of the model;
  positions in Unicode characters, emoji among the test cases. The client in Go, with time and size limits.
- In Go, in the package of the module: the rules and the lists of names that correct the answer of the recognizer
  (S-11). They come now and not with the other stages because the coverage is reached only with them. The notices of
  the model and of the lists go with what is published.
- What is left of X-1, X-2 and X-3: long texts, medicines and diseases, names in other alphabets; the coverage repeated on
  the built image and the Go code; memory and time in its container beside PostgreSQL and Pandokos, with long histories
  and simultaneous calls.
- Installation of the second container in Compose and in the Helm chart, off by default. No text and no detected value
  in any of its outputs; canary tests.

**Exit gate.** On 2 vCPU and 4 GB: names and addresses covered at 95% or more at the lower end of the interval, within
600 MB, 100 ms for a chat message and 1 s for 1,500 new characters. Names were at 94.5% in the experiments. If the gate is missed, the
maintainer decides before 16.2 is designed: more rules, the alternative model, or a stated lower figure.

**No second person** (maintainer, 2026-12-23): nobody other than the project can check a sample of the corpus and write the
messages of the last measurement. The sprint does both, apart from the rules, and its result is the accepted outcome.

Requirements: PSN-12; PSN-09 (the recognizer).

### 16.2 The token vault and the direct API

- The module registered in the composition root, with its tables under row-level security, its migrations, its key domain
  and its permissions: protect, restore, manage.
- The vault by scope (S-4, S-5): a token for each word of a name, with its label; one for the whole value of the other
  kinds; numbers never reused. The options `restore` (`normalized` or `exact`) and `similar_words` (off by default). Creation
  under a lock on the scope, a unique constraint as last defence.
- The optional register of known people (S-12) and the form `<PERSON_3:NAME_1 SURNAME_2>`:
  people, first names and surnames share one counter (S-5).
- The direct API (S-10): protect, restore, check, register, remove, erase, retire. A scope is required. Here protect finds
  the values known to the scope and, through 16.1, names and addresses; patterns, terms and policies come with 16.3.
- Texts with JSON inside (S-13): a valid document stays valid after protection and after restoration.
- In the kernel library, sealing and opening several values with one use of the data key.
- Unused entries deleted by the worker after the period the tenant sets; none by default.
- Audit of restorations with the tokens, never the values; its load is measured before the rule is confirmed. Canary
  tests with planted personal values.
- The rules of the executable model (section 4.2) as property tests of the product, with concurrency, retired scopes
  and texts already protected added.
- X-6 completed on foreign names before `similar_words` is built. X-4 on the shape of the tokens is done (S-5).

Requirements: PSN-01, PSN-04, PSN-05, PSN-08, PSN-09, PSN-14, PSN-16.

### 16.3 Detection and policies

- The four stages in order (S-6): known values, checked patterns with their checksums, terms of the tenant, recognizer;
  overlaps, whole words, the allow list, known words that are also ordinary words.
- The tenant's policies (S-2): kinds, custom patterns, terms, allow list, and what to do with content that cannot be read. One default for the
  tenant; a service account bound to another policy or exempted; models exempted.
- Policies in the administration API, the command line and the declarative documents, with audit. Weakening or removing a
  protection has a permission of its own.
- Refusal (S-3), with stable error codes, only for protected accounts: a policy that needs the recognizer is refused when none is configured.
- Coverage of the structured kinds measured: 99% or more.

Requirements: PSN-02, PSN-03, PSN-12 (as kinds of a policy), PSN-13 (the direct API).

### 16.4 Inside the gateway

The largest sprint. It is built in two parts, each reviewed on its own: the pseudonymized call, then the export of its text.

*The pseudonymized call*

- X-5 first: a prototype on recorded streams of both families, cut at every byte. The sprint design is frozen on its result.
- The `Pseudonymizer` port of `llm-gateway` (S-1), its adapter in the composition root and the null implementation, which
  refuses the calls of accounts that have a policy.
- The scope in a header that is not forwarded, logged or recorded; without it, tokens for one call. A policy can require it.
- The request of a protected account pseudonymized (S-8), whole or only where marked, as its policy says (S-14):
  `<<pandokos:CODE:protect>> … <<pandokos:CODE:end>>`. What is not marked passes unchanged and unchecked. Content that cannot
  be read is refused, unless the policy allows it.
- The answer restored (S-9), streamed or not, arguments of tools included, for the OpenAI and the Anthropic families.
  Tokens altered or invented by the model stay as they are and are reported to the caller; the design settles where a
  stream reports them.
- The cache of the recognizer's results, in memory, positions only. Counts of protected values per tenant in the usage.

*The export of its text (S-15)*

- The request as sent and the answer before it is restored, over OTLP, to a destination of the tenant or its
  organization. Off by default, audited, only for calls that were protected, never slowing or stopping one.

Requirements: PSN-06, PSN-07, PSN-13, PSN-15, PSN-17, PSN-18; KRN-05 (the first port between modules).

### 16.5 Lifecycle and proof

- Export, deletion and move of policies, scopes and vault through the module contract. The sprint design settles in what
  form the export carries the values of the vault (PSN-10).
- Tests with the provider SDKs, streamed or not, with tokens split across events, tools and long histories; the last
  count of altered tokens of X-4, on the product.
- Documentation: what detection catches, with the measured figures, and what it does not; what the provider sees; dates of birth, which
  stay in clear; retention, erasure and backups; the installation with and without the recognizer; a guide for the
  application that marks its texts.

Requirements: PSN-10, PSN-11.

Exit for the epic: the acceptance criteria of R7 in the requirements.

## Out of scope

- Training or tuning a model of our own.
- Reading images, audio and files.
- Replacing values with realistic invented ones.
- Deciding by itself who is who: people are declared by the caller.
- Languages other than Italian for the lists and the measured figures; patterns and terms work in any language.
- Router mode, after 1.0, which reuses the port and the module.

## Open points

| Point | Settled by |
|---|---|
| Dates of birth stay in clear. The first integrator tests sending the age instead; a pattern after words such as "nato il" is possible | answered by 16.3: no kind; the guide gives the expression with its measured figures (O-4). To be looked at again after that test |
| Whether every restoration is audited, given the lock on the tenant's audit log | a measurement in 16.2 |
| Where a stream reports the tokens it did not restore | decided in the design of 16.4, §6.12: a member of the last event, only when there is something to say |
| In what form the tenant's export carries the vault's values | decided: on request (16.5, §6.2) |

## Risks

- **The recognizer misses the target on real messages.** Its place in 16.1, before anything else is built, exists for
  this. Values already known to a scope do not depend on it.
- **It does not fit a small server.** The memory and the time of the model alone are measured; those beside PostgreSQL and
  Pandokos are not. About 8 s are extrapolated for 15,000 new characters: too much for a chat, unless each message is
  analysed when it arrives.
- **A second image** to build, sign, scan and update, with components that are not Go. It is optional, and stages 1 to 3
  work without it: an installation of one container and PostgreSQL stays complete.
- **Rewriting streams.** The gateway today only reads them. It is new work in every provider family and the largest part
  of the code; X-5 tests it before the design of 16.4.
- **16.4 is large.** The export is the part that can be split off into a sprint of its own, still in v0.7. If more has to
  move, tokens for one call can wait; markers and similar words cannot, because the first integrator needs them.
- **A forgotten marker sends its text in clear.** This follows from the responsibility of the caller, and the guide says so.
- **A wrong name in an answer**, through a similar word: at most 0.06% in the experiments, off by default, always
  reported and recorded.
- **The vault is a collection of personal data.** Encryption, scopes, erasure and canary tests answer it. A mistake here
  makes Pandokos the leak it is meant to prevent.
- **The dependency between modules.** It is the first port between two modules (K-6): a design that leaks the module's
  types into `llm-gateway` would defeat the boundary of epic 14.
