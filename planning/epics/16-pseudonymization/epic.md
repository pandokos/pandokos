---
id: EPIC-16
title: Pseudonymization
status: todo
release: v0.7
depends_on: [EPIC-14, EPIC-13]
---

# Epic 16 — Pseudonymization

## Outcome

The personal data a tenant chooses to protect does not leave its perimeter in clear. Before a request
reaches a model provider, the values the tenant's rules recognise (e-mail, phone, IBAN, tax code, card
number, custom patterns and term lists) are replaced with short tokens such as `[EMAIL_K7Q2]`; when the
answer comes back, streaming included, the tokens are replaced with the original values. The same value
gets the same token in every call of the tenant, so conversations that span several calls, compacted
histories and multi-agent work keep working, and the provider's prompt cache stays effective. A direct
API serves any other use: a program protects a value or a text and an authorized program restores it,
even much later. A person's entries can be erased on request.

This is the third module on the kernel of epic 14, `pseudonymization` (Go package `pseudonymization`).
It keeps the link between tokens and values in its own **token vault**: random tokens, a blind index to
find a value already known, and the values encrypted in the module's key domain. `llm-gateway` uses it
through a port of its own, `Pseudonymizer`, connected in the composition root; without the module, or
for a tenant without rules, the gateway works as before. Pseudonymized data is still personal data
(GDPR, article 4(5)): the module lowers the risk, it does not remove the obligations.

The design is the accepted
[kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md); section numbers
below refer to it (sections 9.2, 9.3, 9.4 and 11.4 above all).

## Decisions it implements

None yet: the ADRs are written by the sprints. The decisions are in the proposal: K-11 and P-6 (a separate
module, an optional dependency of `llm-gateway` through a port, section 9.4); K-12 and P-9 (the token
vault, section 9.3); P-3 and K-8 (key domains for the values and for the blind index); K-9 (mode A
only); P-1 (pseudonymization in v0.7, after the broker). Expected records: the token vault, its token
format, retention and erasure; detection and the tenant's rules; the `Pseudonymizer` port and the
restoration of streamed answers.

## Sprints

### 16.1 The token vault

- The `pseudonymization` module, registered in the composition root, with its own tables and migrations.
- The token vault, one table under row-level security (section 9.3): a token random and short, unique
  within the tenant and not computed from the value; the kind of personal data; the blind index, the
  keyed fingerprint of the value in the domain (`pseudonymization`, index); the value encrypted in the
  domain (`pseudonymization`, values), bound by associated data to tenant, token and key version; key
  version, creation and last use.
- The direct protect and restore API; the restore permission; restoration gives only values of the
  caller's tenant, and every restoration is audited with the token, never the value.
- Retention and erasure: a person's entries deleted on request; unused entries deleted by the worker
  after a period the tenant admin sets; a tenant's values erased with its data key.
- No personal value in logs, traces, metrics, events or audit records; canary tests with planted
  personal values.

Requirements: PSN-01, PSN-04, PSN-05, PSN-08, PSN-09.

### 16.2 Detection and rules

- The tenant's rules: the kinds of personal data protected, custom patterns and term lists, and the
  scope, by service account and by model (section 9.2).
- Detection in free text, with patterns for well-formed data (e-mail, phone, IBAN, tax code, card
  numbers, with checksums where the format has one) and term lists; statistical detection of names and
  addresses is not in this epic.
- Rules as a declarative kind and in the administration API, with permissions and audit.

Requirements: PSN-02, PSN-03.

### 16.3 Inside the gateway

- The `Pseudonymizer` port of `llm-gateway`, owned by the gateway, with its adapter in the composition
  root and a null implementation when the module is absent or the tenant has no rules (K-6, K-11).
- Requests protected and answers restored through the vault with one query per request: detect, compute
  the blind indexes, find the known tokens and create the new ones, protect, restore with the list just
  read (section 9.3).
- Streaming answers restored event by event, holding back only the characters that may be the start of
  a token; unknown or altered tokens left untouched; a token format easy for a model to copy exactly.
- Every provider family of `llm-gateway`; counts of protected values per tenant in the usage, never the
  values.

Requirements: PSN-06, PSN-07; KRN-05 (the first port between modules).

### 16.4 Lifecycle and proof

- Export, deletion and move of the tenant's rules and token vault through the module contract.
- Tests with the provider SDKs, streaming and non-streaming, with tokens split across stream events.
- Documentation of what detection does and does not catch, of what the provider sees (the same token
  for the same person), of retention and erasure, and of the status of pseudonymized data under the GDPR.

Requirements: PSN-10, PSN-11.

Exit for the epic: the acceptance criteria of R7 in the requirements.

## Risks

- **Streaming answers.** Models send the answer in small pieces, and a token can be split between two of
  them. Restoration must hold back the last few characters of each piece until it knows they are not the
  start of a token, without buffering the whole answer (GW-03) and without adding visible latency.
- **What the model does with tokens.** A model may change a token's format (spacing, case) or invent a
  token that was never issued. The token format must be easy for a model to copy exactly, and restoration
  must leave unknown tokens untouched rather than guess; the provider SDK tests measure it.
- **Detection is not perfect.** Data that the rules do not recognise reaches the provider (a false
  negative), and harmless text can be replaced (a false positive). The documentation must say so
  plainly: pseudonymization lowers the risk, it does not guarantee the absence of personal data.
- **Personal data held by Pandokos.** The token vault keeps personal values. They are encrypted in the
  module's key domain, erased with the tenant's data key, deleted per person and after the tenant's
  retention period, and never written to any output; a mistake here makes Pandokos the leak it is
  meant to prevent, which is why the vault and its canary tests come first.
- **The cost per call.** One vault query per request adds a few milliseconds against the seconds of a
  model call; the load tests of epic 10 measure it.
- **The dependency between modules.** It is the first port between two modules (K-6); a design that
  leaks the module's types into `llm-gateway` would defeat the boundary of epic 14.
