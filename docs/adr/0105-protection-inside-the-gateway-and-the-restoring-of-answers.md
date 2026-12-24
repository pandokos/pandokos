# 0105. Protection inside the gateway and the restoring of answers

- Status: accepted
- Date: 2026-12-24

Records decisions S-1, S-7, S-8, S-9 and S-14 of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md) as they apply to model
calls, and the decisions of the
[design of sprint 16.4](../../planning/epics/16-pseudonymization/16.4-inside-the-gateway/sprint.md) for its first half;
requirements PSN-06, PSN-07, PSN-09, PSN-13, PSN-15, PSN-17 and KRN-05. Refines
[ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) and
[ADR 0104](0104-detection-policies-and-refusal.md). The guide is
[protected model calls](../operations/protected-calls.md).

## Context

The direct API protects and restores texts that a program sends it. A program that calls a model through the gateway
has to make both calls itself, and can forget one. The gateway reads a request and an answer of two API families,
streams included, and forwards them unchanged apart from the model name. Protection must not let a protected call
pass in clear on any path, and must not buffer a stream.

## Decision

### A port on texts

The gateway declares the port `Pseudonymizer`. A family knows the wire: which strings of a body are text, how the
pieces of a stream make a text, how to write an event. The module knows what to do with a text. The port carries
texts, not bodies, so a family knows nothing of tokens and the module knows nothing of a provider. Neither module
imports the other; `cmd/pandokos` joins them. A gateway without a port does not start.

### One step, one body

Protection is one step, after the limits and the credential and before the forward. The protected body is made once
and is the only body the call has from there on. A refusal forwards nothing. Every failure is a refusal: there is no
setting that continues in clear. Every operation of the gateway has a row that says how it is treated, and a test
fails for an operation without one.

### In process, and what it costs

The gateway calls the module in its own process and opens the vault itself (S-1). This widens what a compromise of
the gateway reaches, from the provider credentials to the vault of every tenant. The gateway role gets the least
grants on the vault that work, under the row security of each tenant.

The time of a call is the time of its new text at the recognizer: about 1,300 characters a second of prose and 1,000
of JSON on two CPUs, for all tenants together. Texts are cut and sent in small batches, taken tenant by tenant, and
what the recognizer answered is kept in the memory of the process, by a keyed hash of the text. A call that runs out
of time is refused and a retry goes on from there.

### A scope unless the policy says otherwise

A protected call names a scope. A policy turns that off with `scope_required: false`, for callers whose calls must
store nothing; turning it off, also in a new policy, needs `weaken` and is audited. Decided by the maintainer on
2026-12-24, amending S-4, under which a call without a scope was the ordinary case. `embeddings` and requests with
reasoning blocks need a scope whatever the policy says.

### Restoring from the tokens of the call

Only the tokens that the gateway wrote into a request are restored in its answer. The call keeps the table token to
value, so the answer needs no second read of the vault. A token the caller wrote itself comes back as written.
Reasoning is never changed, in either direction.

Models drop the brackets of a token now and then. A word such as `COGNOME_3` alone is restored too, when it was issued
for the call and no text of the request holds it in that form: there it is the caller's own, a placeholder or a name in
a program, and the answer may be repeating it.

In a stream, state is per text. Prose is held for one token at most, 120 characters. A document, such as the
arguments of a tool, is held until it is complete and then restored as JSON, up to 1 MiB for a call: arguments are
never delivered half restored, because a caller would execute them.

### Where a stream reports

A whole answer says in the header `X-Pandokos-Tokens-Not-Restored` which tokens were left. A stream has sent its
headers before the text, so the member `pandokos` is added to one event that every client reads, only when there is
something to say: `message_delta`, `response.completed` (or `incomplete`, `failed`), and for `chat.completions` one
added chunk without choices before `[DONE]`. Rejected: a trailer, an event of a new name, a comment line.

### The audit row and its ceiling

A call that restored at least one token writes one row to the tenant's audit log (one for each 200 distinct tokens),
with tokens, never values. A whole answer is not delivered without its row. A stream writes it at its end; if it
cannot, the values were already delivered, and the usage record says `restoration_audited: false`. The rows of one
tenant are written one after the other: measured, a tenant can end about 300 to 500 restored calls a second, 230 in
the worst run. Protecting writes no row. A call to an exempt model writes one row for each tenant, account and model
in a day, and is refused if it cannot.

## Consequences

- A binary that does not know the port must not serve a bound account. Writing policies and bindings waits for the
  declared upgrade, and after the first binding a rollback to an older binary is not supported
  ([upgrade guide](../operations/upgrade.md)).
- Positions that a provider reports (citations, annotations, log probabilities) are of the text with tokens.
- Conversations that the provider holds (`previous_response_id` and the like) cannot be protected and are refused.
- A conversation costs its new text only while the process remembers the rest: each replica pays the history once.
- A retry to another provider, a response cache or idempotency keys, when the gateway gets one, must use the
  protected body.
- The export of the text of protected calls is the second half of the sprint and has its own record.

## History

- 2026-12-24: accepted by the maintainer after review, for release v0.7.0. A readable reasoning block is searched for what is known and is not treated as text: accepted as a known limit.
