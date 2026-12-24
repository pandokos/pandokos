---
id: SPRINT-16.4
title: Inside the gateway
epic: EPIC-16
release: v0.7
status: done
design: accepted 2026-12-24
---

# Sprint 16.4 — Inside the gateway

> **Migration numbers changed** (during sprint 16.4, so that the files of each module stay together,
> [ADR 0088](../../../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)). What this sprint's documents call `0040_pseudonymization`,
> `0041_pseudonymization_policies`, `0042_pseudonymization_gateway` and `0043_usage_protection` are now
> `0041`, `0042`, `0043` and `0040`, with the same SQL. The migration of 16.4b stays `0044`.

- Epic: [16 — Pseudonymization](../epic.md), section 16.4
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted
  [pseudonymization proposal](../../../../planning/proposals/pseudonymization-high-level-design.md), S-1 to S-15. This sprint
  builds S-1 (the port), S-8 (what is analysed), S-9 (restoring), S-14 (`analyse`), S-15 (the export) and the part
  of S-4 that concerns a call (the scope header, tokens for one call). "S-n" refers to the proposal; "§n" alone to
  this document; "16.2 §n" and "16.3 §n" to the designs of those sprints.
- What exists: sprints 16.1 to 16.3 (the recognizer, the vault, the direct API, detection and policies). The code of
  16.3 was still being reviewed while this was written; §4 counts on commit `f4d83ab`.
- Risk class: **high** (a mistake sends personal data to a provider in clear, or changes the answer of a model for
  every protected caller; new code on the path of every stream).
- Records it follows: ADR 0015 and 0055 (telemetry), 0020 (the error contract), 0039 (the usage record), 0060
  (roles), 0065 (the audit chain), 0088 (modules), 0102 to 0104. It writes **ADR 0105**, "The Pseudonymizer port
  and the restoration of answers", and **ADR 0106**, "The text of protected calls over OTLP".
- **The sprint is delivered in two halves**, each a pull request that can be released alone (§2): **16.4a, the
  pseudonymized call**, and **16.4b, the export of its text**. The epic allows it. 16.4a is about 4,900 lines of Go
  and SQL without tests; one pull request with the export would be too large to review.
- **X-5 passed** (§10): the stream rewriter was tried before this design, on the recorded streams of both
  families, and the design of §6.8 to §6.11 is the one that was tried.
- **Open points** (§13): O-2 to O-38 are decided. **O-1 waits for the maintainer and is not applied**: whether a
  reasoning block that can be read is treated as text.
- The design was reviewed by a reviewer who looked for what is wrong with it. What it asked, what was checked on
  the code and what changed is in §13.1: four blocking points, seven important, eight minor.

## 1. Outcome

A service account that has a policy calls a model through the gateway, as before. The request leaves with tokens
in place of the personal values; the answer comes back with the values in place of the tokens, also when it is a
stream. The caller changes nothing but, if it wants its tokens to last, one header that names the scope.

A call that needs protection and cannot have it is refused with a stable code and nothing is forwarded. An account
without a policy is served exactly as today, byte for byte.

With the second half, a tenant can have the text of its protected calls, with tokens, sent to a trace viewer of
its own.

## 2. Scope

### In scope, first half (16.4a)

- The port `gateway.Pseudonymizer` and its two implementations: the one of the module (`psgateway`) and the one
  that does nothing.
- For each family, where the text of a request and of an answer is (`chat.completions`, `responses`,
  `embeddings`, `messages`, `messages.count_tokens`).
- Protection of the request; the scope header; tokens for one call; `analyse: marked`; `scope_required`; content
  that cannot be read; exempt models and accounts.
- Restoring answers: whole answers and streams.
- Five error codes, in the form of each family, before the first byte and after it.
- The usage record and the audit of a protected call; metrics; logs.
- Migrations 0042 (the module) and 0043 (the usage record).

### In scope, second half (16.4b)

- The export of the text of protected calls over OTLP (§6.17): the setting, its audit, the queue, the spans.
- Migration 0044.

### Not in scope, and said so that nobody looks for it

- **Retries and fallback to another provider.** The gateway has none today (§4). §6.5 fixes the rule that the
  first of them must follow, and a test holds it.
- **A response cache and idempotency keys.** The gateway has neither (§4). §6.5 says what the first of them must
  do.
- **Batches, files, audio, images, moderation, fine-tuning, the assistants and vector store routes.** The gateway
  routes none of them (§4): they answer `endpoint_not_supported` to every caller, protected or not. §6.3 holds the
  table and the test that fails when a route is added without a row.
- **Positions reported by a provider** (citations, annotations, log probabilities) are of the text with tokens
  (S-9): a documented limit.
- **A shared cache of the recognizer's answers** across replicas (O-7).

## 3. Requirements and use cases

| Requirement | What this sprint does for it |
|---|---|
| PSN-06 | the port; one vault read for each request with a scope, none without; without the module, accounts with a policy are refused |
| PSN-07 | streams restored event by event; tool arguments; only the tokens issued for the call; altered tokens left and reported; spaces next to the brackets |
| PSN-09 | no value in logs, traces, metrics, usage, errors, audit; the restoration audited with the tokens; the usage record counts the protected values |
| PSN-13 | five codes; nothing forwarded; no setting that continues in clear |
| PSN-15 | content that cannot be read is refused unless the policy allows it |
| PSN-17 | `analyse: all` and `marked` |
| PSN-18 | the export (16.4b) |
| KRN-05 | the port is declared by the gateway; `cmd/pandokos` connects it; neither module imports the other |

Use case UC-23 is complete with 16.4a.

## 4. What exists, counted on the code

Counted on commit `f4d83ab` and read again by part A1 on the branch of 16.4: the lines of the gateway are
unchanged; those of the module, of which 16.3 went on, are corrected below. Paths are under
`internal/modules/llmgateway` unless they start otherwise.

**The path of a call.** `gateway/handler.go:286` `ServeHTTP` runs: route (`:296`), authentication and authorization
(`:299`), the body (`:305`-`:325`, `st.requestBytes` at `:325`), `ParseRequest` (`:328`, the model and the stream
flag, nothing else), the catalogue (`:338`), the limits (`:355`), the credential (`:360`-`:376`), `Prepare`
(`:382`), the proxy (`:395`). **Protection goes between `:376` and `:382`**: one new step.

**The answer.** `gateway/proxy.go:100` `modifyResponse` chooses a wrapper of the body at `:125`-`:139`:
`streamBody` for an event stream (`gateway/body.go:67`), `teeBody` for JSON (`body.go:142`, it copies at most
4 MiB while it forwards), `countBody` for the rest. `streamBody.Read` (`body.go:88`) already has a mode that
writes what a reader returns instead of what came (`strip`, `:89`-`:118`): **restoring is a third reader in that
mode**. When the reader panics the bytes are forwarded as they came (`body.go:102`-`:105`): right for a reader
that only looks, wrong for one that holds text (§6.11).

**What a family knows.** `family/adapter.go:45` `Request` (model, stream, output bound, `Prepare`), `:57`
`StreamReader` (`Filter`, `Flush`, the usage), `:68` `Adapter`. `family/sse/sse.go` cuts events out of chunks of
any size, at most 1 MiB an event. `family/jsonbody.go` reads the members of an object and replaces one without
touching the others. **No family knows where the text is**: that is new in every family.

**Routes.** `family/openai/route.go:10`-`:16` and `family/anthropic/route.go:10`-`:14`: five operations. Any other
path is `endpoint_not_supported`. `responses` with `background: true` is refused for everybody
(`family/openai/request.go:151`).

**What the gateway does not have.** No retry and no fallback: one `proxy.ServeHTTP` (`handler.go:395`). No
response cache and no idempotency key: `grep -ri idempot internal/modules/llmgateway` finds nothing in the
gateway (`internal/kernel/idem` is of the administration API).

**Headers.** To the provider only the names of `RequestHeaders` pass (`gateway/proxy.go:82`,
`family/openai/route.go:53`): a header `X-Pandokos-*` of the caller is never forwarded, and `Accept-Encoding` is
not passed, so the provider's answer is never compressed when it reaches the wrappers. To the caller only the
allowed names (`proxy.go:115`-`:120`).

**Errors.** `family/family.go:137`-`:152`: sixteen codes, each with a status and a message, written in the form of
the family by `Handler.fail` (`handler.go:256`). After the first byte the gateway writes no error today: it
aborts the connection.

**The usage record.** `usage/record.go:38`: about 30 fields, no content. A column added to it touches `usage/record.go`,
`ledger/rows.go`, `queries/`, `gwadmin/usage.go`, `api/openapi/admin.v1.yaml`, the event schema
`docs/reference/events/usage.recorded.v1.schema.json`, `test/isolation/spec.go` and the documents that describe
the record (counted by following the last column added, `limit_state`: 30 files name it, 13 of them code or
contracts).

**Audit from the gateway role.** The role cannot insert into the audit chain. Two functions with the rights of
their owner exist for it: the failures of authentication (`resolver/failures.go`) and the first unlimited call of a
tenant in a day (`resolver/unlimited.go`). The restoration follows the first, the exempt model the second.

**The module** (`internal/modules/pseudonymization`). What 16.4 calls, all of it existing:
`psstore.AppliedPolicy` (`psstore/policy.go:253`), `policy.Exempts` (`policy/policy.go:134`), `detect.Pipeline`
(`detect/scan.go:70`, `Recognize` at `detect/pipeline.go:73`, `Find` at `:149`), `psstore.Read` (`psstore/read.go:235`),
`scope.State.Protect` (`scope/protect.go:37`), `psstore.Write` (`psstore/write.go:123`), `jsontext`, `token`. The
flow to follow is the one of the direct API, `psadmin/protect.go`. **The gateway role has no privilege on the
tables of the module** (`migrations/sql/0040_pseudonymization.sql:222`, `0041_…:99`): migration 0042 grants them.

**Wiring.** `cmd/pandokos/serve_gateway.go:183` gives the gateway its ports; the port of this sprint is one more
line there, and its adapter is beside `cmd/pandokos/serve_pseudonymization.go:30`. `internal/composition/composition.go:22` lists the modules.

**Impact of 16.4a, by place.** 1 step and 9 fields of `reqState` in `gateway/handler.go`; 1 branch and 1 wrapper
in `gateway/proxy.go` and `gateway/body.go`; 3 methods on `family.Adapter` and their two implementations (about
1,500 lines: the text maps and the stream restorers); 5 codes in `family/family.go`; 5 columns of the usage record
in the 13 places above; 1 new package `psgateway` (about 900 lines); 1 function in `token` (the prefix test);
2 migrations; 1 line of wiring; 9 metrics; `policyGateSchema` (`psadmin/psadmin.go:38`); the preflight and the
columns of the move (`lifecycle.go:74`, `:86`, `psstore/movecheck.go:26`); the new payload in the `Invalidate`
functions that list the payloads of others, seven: `psstore/store.go:116`, `credentials/opener.go:294`,
`credentialbroker/call/resolve.go:283`, `catalog/cache.go:224`, `limits/cache.go:184`, and two in
`internal/kernel/authn/cache.go` (`:130`, `:294`). Without the new payload each empties its cache at every change
of a policy.

## 5. Repository layout

```text
internal/modules/llmgateway/
  gateway/ports.go            + Pseudonymizer, Protection; the implementation that does nothing
  gateway/protect.go          new: the step, the headers, the outcome
  gateway/restore.go          new: restoreBody (whole answers), the restoring mode of streamBody
  family/text.go              new: Text, TextKind, TextRestorer, the walk of a JSON value "all but structure"
  family/openai/text.go       new: request texts and answer texts of chat.completions, responses, embeddings
  family/openai/restore.go    new: the stream restorers of chat.completions and responses
  family/anthropic/text.go    new
  family/anthropic/restore.go new
internal/modules/pseudonymization/
  psgateway/                  new: the port's implementation: policy, markers, protect, the restorer of a text
  token/prefix.go             new: Viable, the test "can still become a token"
  migrations/sql/0042_pseudonymization_gateway.sql
  migrations/sql/0044_pseudonymization_export.sql      (16.4b)
  psexport/                   new (16.4b)
internal/modules/llmgateway/migrations/sql/0043_usage_protection.sql
cmd/pandokos/serve_pseudonymization.go   + the adapter between the port and psgateway
experiments/pseudonymization/x5/   the prototype of §10: a module of its own, not part of the product
```

## 6. Architecture

### 6.1 Who knows what

Two things are kept apart, because each already has its owner.

- **A family knows the wire**: which strings of a body are text, which are structure, how the pieces of a stream
  belong to a text, how to write an event. It knows nothing of tokens.
- **The module knows what to do with a text**: find the values, give tokens, and turn tokens back. It knows
  nothing of a provider.

The port is the line between them:

```go
// gateway/ports.go
type Pseudonymizer interface {
    // Begin decides how a call is treated and, when it is protected, protects its texts. An error is a refusal:
    // it carries one of the five codes and never a text.
    Begin(ctx context.Context, c ProtectedCall) (Protection, error)
}

type ProtectedCall struct {
    Principal       authz.Principal
    RequestID       string
    Provider, Model string        // what the call resolved to in the catalogue, never what the caller wrote
    Operation       string
    Scope, Marker   string        // the two headers; "" when absent
    Texts           []family.Text // the texts of the request, in the order of the body
    Unreadable      int           // parts that cannot be read (images, audio, files)
    KeptAtProvider  bool          // previous_response_id, conversation or item_reference
    Reasoning       bool          // the request holds a reasoning block of any kind
    Searched        []string      // texts never changed but searched: readable reasoning, metadata headers (§6.4)
    Stream          bool
}

type Protection interface {
    State() ProtectionState                  // none, protected, exempt_account, exempt_model
    Texts() []string                         // the request texts to send, same number and order; nil when not protected
    NewText(kind family.TextKind, echo bool) family.TextRestorer // nil when not protected
    Report() ProtectionReport                // what has been protected and restored so far
    End(ctx context.Context, delivered bool) error // writes the audit row; called once
}

type ProtectionReport struct {
    ValuesProtected, TokensRestored, TokensNotRestored int
    NotRestored []string                     // at most 16 distinct tokens left
}

type ProtectionRefusal struct { Code family.ErrorCode; Reason string } // the error of Begin

// family/text.go
type TextRestorer interface {
    Feed(piece string) (string, error) // what can be written now; an error when too much is held (§6.8)
    End() string                       // what was held
}
```

As built by A1, three things differ from the first writing of the port. `Report` is apart from `End`, because a
whole answer needs the tokens left for its header, and a stream for its member, before the row is written; `End`
returns the error of the row alone. `echo` marks a text of the request that an answer repeats (the
`instructions` of `responses`): it is restored and neither counted nor audited (§6.13), which the port could not
say. A refusal is a `*ProtectionRefusal`; besides the five codes it can be `invalid_request`, for a bad scope
name (§6.6). **`End` for a whole answer** is called by `restoreBody`, before the first byte (§6.13), and
`Handler.finish` calls it only when it was not called.

**Neither module imports the other** (KRN-05). `psgateway` has types of its own for a call and a text, made of
strings; the adapter between them and the port is about 80 lines in `cmd/pandokos`, where the credential
broker's is.

`family.Text` is one string of the body with its kind (`prose`, or `document` for the arguments of a tool and
the input of a tool written as an object) and its place, so that the family can write the protected text back.
The implementation that does nothing answers `none` to every call: it is what a build without the module, and a
test of the gateway alone, use.

### 6.2 The decision for a call

`Begin` reads the policy of the account (`psstore.AppliedPolicy`) and answers in this order. The first row that
matches wins.

| # | Condition | Result |
|---|---|---|
| 1 | the account has no policy and the tenant no default | `none`: the call is as today |
| 2 | the account is exempt | `exempt_account`: as today, recorded (§6.14) |
| 3 | the policy exempts the model: `policy.Exempts(Provider, Model)` on **what the catalogue resolved**, and the request names no `fallbacks` | `exempt_model`: as today, recorded and audited (§6.14) |
| 4 | the operation has no row in the table of §6.3 | refused, `content_not_protectable` |
| 5 | `KeptAtProvider` | refused, `content_not_protectable` |
| 6 | `Unreadable > 0` and the policy says `unreadable: refuse` | refused, `content_not_protectable` |
| 7 | `scope_required` (the default of a policy) and no scope header; `embeddings` and no scope header; **any reasoning block in the request and no scope header** (§6.6) | refused, `scope_required` |
| 8 | `analyse: marked`, and no marker header or no marked part | refused, `content_not_protectable` |
| 9 | a reasoning block that can be read holds a known value or a checked pattern (§6.4); a metadata header does (§6.4) | refused, `content_not_protectable` |
| 10 | otherwise | `protected` |

Rows 2 and 3 come before the refusals on purpose: an exempt call is not looked at, so it cannot be refused for
what it holds. Row 3 compares the provider and the name of the model the call was resolved to, never the string
the caller wrote: an alias cannot reach an exempt model's treatment, and a caller cannot claim it.

**How the policy is known.** The answer for an account is kept in the process and is used while it is younger
than `cache.principal_ttl` (30 s by default, `internal/config/keys.go:213`), the bound the gateway already has
for a revoked key. So an account without a policy costs **one query for each account in each such period**, and
none between. Migration 0042 adds triggers on `pseudonymization_policy` and `pseudonymization_binding` that
notify the existing channel `pandokos_cache` with `pseudonymization:<tenant>`; the gateway forgets the answers
of that tenant, and all of them when its listener starts again (`cmd/pandokos/serve_gateway.go:106`). The age is
what holds when the notification does not arrive, as behind a transaction pooler: **a binding protects the next
call when the listener works, and within the period when it does not** (T-2063). Nothing is keyed by the
version of a policy.

**The port is never missing by accident.** `cmd/pandokos` refuses to start a gateway whose `Pseudonymizer` is
nil. `NoPseudonymizer` exists for the tests of the gateway alone and is named in them. A store that cannot be
read, the tables of the module missing included, is a refusal (`protection_unavailable`), never `none` (§8).

### 6.3 Every route that carries text

| Operation | Text in the request | Text in the answer | Treatment under a policy |
|---|---|---|---|
| `chat.completions` | messages, tool results, tool arguments in the history | content, refusal, tool arguments | protected and restored |
| `responses` | `instructions`, `input` (text, function outputs, arguments in the history) | output text, arguments; each in up to four places | protected and restored; `previous_response_id`, `conversation` and `background` refused |
| `embeddings` | `input`: a string or an array of strings | none (numbers) | protected with a scope; refused without (S-8). **An `input` of numbers (tokens already counted) cannot be read: refused** |
| `messages` | `system`, messages, tool results, tool inputs in the history | text blocks, tool inputs | protected and restored |
| `messages.count_tokens` | as `messages` | none (a number) | protected: the count is of what would be sent |
| any other path | | | not routed: `endpoint_not_supported` for every caller |

The table is data in `gateway/protect.go` (`treatments`). **A test walks `gateway.Routes()` and fails when an
operation has no row** (T-2031): a route added later cannot pass in clear by being forgotten. A row can say
`refuse`; it cannot say "as today".

### 6.4 What is text in a request

S-8 decides: **every string of the body is text unless it is known to be structure.** The walk of
`family/text.go` visits the whole JSON value. What is structure is a **closed table for each operation, by
path** from the root (`messages[].role`, `messages[].content[].type`, `tools`, …), never a member name at any
depth: `name` is structure in `messages[].name` and text in the input of a tool
(`messages[].content[].input.name`); what the name of a participant is, see "Identifiers" below. A path the table does not hold is text when its value is a string, and the
strings below it are text.

**Structure**, for the operation and at the path the table gives:

- `model`, `role`, `type`, and the identifiers (`tool_call_id`, `tool_use_id`, `call_id`, `id` of an item or a
  block, `previous_response_id`);
- the definitions of tools and their schemas (`tools`, `functions`, `tool_choice`, `response_format`,
  `text.format`): documented as not analysed (S-8);
- **`mcp_servers` and the connectors of a tool, whole**: they hold addresses and credentials
  (`authorization_token`, `headers`). They are never given to the module, so never to the recognizer, and never
  to the export of §6.17;
- the keys of a document (S-13).

**Decided explicitly, because a name would have misled:**

- `user` (OpenAI) and `metadata.user_id` (Anthropic) are **text**: an application may put an e-mail address
  there;
- the values of the body's `metadata` are text; its keys are structure.

**Where a text is expected, only a string or an array of strings is read.** Anything else in that place, such
as the arrays of integers that `embeddings` accepts as `input`, counts in `Unreadable`. The same holds in every
place where a provider accepts tokens already counted.

**The item types that exist today each have a row**, so that an ordinary conversation is not refused when its
second turn sends back what the first answered: `function_call`, `function_call_output`, `custom_tool_call`
and its output (the input of a custom tool is text), `web_search_call`, `file_search_call`, `mcp_call`,
`mcp_list_tools`, `code_interpreter_call`, `computer_call`, `compaction` (encrypted: passes as reasoning does);
`tool_use`, `server_tool_use`, `mcp_tool_use`, `tool_result` and the results of the server's tools
(`web_search_tool_result` and the others). In each, the queries, inputs, outputs and results are text or
documents; identifiers and status are structure. Part A1 lists them against the providers' references of the
day and reports a type without a row.

**Participants' names: searched, never replaced.** A provider takes no token (`<`, `>`, spaces) in the name of a
participant, which can be a person's name:

| Member | Where |
|---|---|
| `messages[].name` (`chat.completions`, `messages`), `input[].name` of a message (`responses`) | the name of a participant. In a message of the role `tool` or `function` it names a tool: structure, as the name of a tool or function everywhere |

`user`, `metadata.user_id`, `safety_identifier` and `prompt_cache_key` accept any string: they are text and are
replaced. A participant's name is sent as written and searched with the rules of the
policy, the known values and the lists of names, without the recognizer: found, the call is refused,
`content_not_protectable`, and the message says which member. **How the member is known:** the family gives these
apart from `Searched`, as `RequestTexts.Identifiers`, each a `Value` and a `Member`; `Member` is written by the
table (`messages[].name`, `input[].name`), never by the caller, so
C5b searches them one at a time and can put it in the reason and, after the fixed message of §6.15, in the
refusal. Limit: a name that no list and no known value holds leaves in clear there.

**What the tables refuse or leave** (decided with part C3):

- A member given twice, a body that is not UTF-8, and a member name the table does not choose that is not of
  `a-z`, `0-9` and `_` (at most 64): the body cannot be protected. Keys of `metadata`, of documents and of
  definitions are keys as S-13 has them. A name of that form that the table does not hold is forwarded as
  written, also when it is a value used as a key: accepted limit.
- Such a body is told to `Begin` (`ProtectedCall.Unprotectable`) and never refused before it, so that an account
  without a policy is served as before. `Begin` refuses it, `content_not_protectable`, after the exempt rows,
  whatever `unreadable` says.
- `embeddings` with anything unreadable is refused whatever `unreadable` says: tokens already counted never pass.
- A single number in a member without a row passes; an array of numbers there is unreadable.
- `ProtectedCall.Fallbacks` also follows `models` and `fallbacks` of the OpenAI family. A `thread` of type `new`
  is read as the request is; of any other type than `new` and `continue` it is unreadable.

**Cannot be read**, counted in `Unreadable`: `image_url`, `input_image`, `image`, `input_audio`, `audio`, `file`,
`input_file`, `document` with a source that is not text, `item_reference` (the text is at the provider:
`KeptAtProvider`, as `previous_response_id`), and **a part or an item of a type the table does not hold**.

**Reasoning** (S-8: never changed, in either direction), by what the block holds:

| Block | Treatment |
|---|---|
| `thinking` with a signature that is not empty; `redacted_thinking` with data; `reasoning` with `encrypted_content`, or with an `id` and nothing else | passes unchanged, not looked at |
| a block with text that can be read and none of these (a `reasoning` item with an `id` and a `summary`, what a caller holds by default; a `thinking` with no signature) | **never changed, but searched**: for the values the scope and this call know and for the checked patterns, without the recognizer. Found: the call is refused, `content_not_protectable`. Not found: it passes |

The limit that remains: a name the scope does not know yet, written in such a block, leaves in clear. Whether
these blocks are treated as text is O-1.

**The metadata headers** (`X-Pandokos-Metadata-*`, `gateway/handler.go:533`) reach the usage record. Under a
policy their values are searched in the same way; a known value or a checked pattern refuses the call.

#### Types found by A1 without a row (O-9: accepted)

Read on 2026-12-24 in the public references of the providers (OpenAI: create a response, a chat completion,
embeddings; Anthropic: create a message, stable and beta). No provider was called. A type that neither table holds is
**unreadable**, so refused under `unreadable: refuse`.

| Where | Type or member | Treatment |
|---|---|---|
| `responses` input | an item with no `type` and a `role` (the easy form of a message, the common one) | a message. **Without this row an ordinary call is refused** |
| | an item with no `type` or a null one and an `id` alone | as `item_reference`: `KeptAtProvider` |
| | `shell_call`, `shell_call_output`, `apply_patch_call`, `apply_patch_call_output`, `program`, `program_output` | commands, paths, diffs, code and outputs are text |
| | `tool_search_call`, `mcp_approval_request` | `arguments` is a document |
| | `mcp_approval_response`, `reasoning_deadline`, `current_time_reminder`, `clock_call`, `clock_call_output` | their free strings are text |
| | `tool_search_output`, `additional_tools` | `tools` are definitions: structure |
| | `configuration_update`, `compaction_trigger` | structure |
| | `image_generation_call` | `revised_prompt` text; a `result` is an image: unreadable |
| | `video_read_call`, `video_metadata_call` and their outputs; the part `input_video_reference` | calls text; media unreadable |
| `responses` body | `prompt` (a template held by the provider, deprecated) | `KeptAtProvider` |
| `chat.completions` | `messages[].audio` (`{id}` of an earlier audio answer) | unreadable |
| `messages` blocks | `search_result`, `browser_state` | title, source, address and content are text |
| | `mcp_tool_use`, `mcp_tool_result`, `advisor_tool_result` | inputs documents, results text |
| | `tool_reference`, `mcp_tool_reference`, `mcp_toolset_reference`, `mcp_tool_listing`, `tool_addition`, `tool_removal`, `tool_definition` | names and definitions of tools: structure |
| | `fallback` | structure |
| | `container_upload` | unreadable |
| | `compaction` (beta): a `content` that can be read, with `signature` and `encrypted_content` | **as a reasoning block**: passes when signed or encrypted and is never restored in an answer, since a changed byte is refused by the provider; readable without both, searched |
| `messages` body | `thread` of type `continue` | `KeptAtProvider` |

**Opaque members are structure in every type**, and the rows of the tables of C3 must say it: `signature`,
`encrypted_content` (reasoning, compaction, and the results of a web search), `encrypted_index` of a citation,
`encrypted_stdout`, `data` of `redacted_thinking`, `resumption.token`, `file_id`, `container_id`. A token written
into one of them breaks the next turn. So are the members that hold one of a list of words (`reasoning.effort`,
`service_tier`, `verbosity`, `truncation`, `include[]`, `modalities[]`, `speed`, `inference_geo`, `voice`): a scope
that knows a name `Max` must not rewrite `"effort":"max"`.

A string that is the arguments of a tool and an `input` written as an object are of kind `document`: `jsontext`
protects the strings inside them, keys excluded, and keeps the document valid (16.2).

The protected text is written back with `<` and `>` as they are (`family.EncodeString` must not escape them:
T-2023).

**`analyse: marked`** (S-14). The marker header carries the code. In each text the parts between
`<<pandokos:CODE:protect>>` and `<<pandokos:CODE:end>>` are the texts given to the module; the rest is not looked
at. The markers are removed from what is sent. A marker with another code, or with none, is ordinary text. A
`protect` without its `end`, or the reverse, refuses the call (`content_not_protectable`). Parts that cannot be
read and reasoning blocks are not refused in `marked`: what is not marked is the caller's (S-14).

### 6.5 The protected body, made once

`Begin` returns the texts; the family writes them into the body; `Prepare` then does what it does today. **The
protected body is made once for a call and is the only body the call has from there on**: in `ServeHTTP` the
variables `body` and `parsed` are assigned again to the protected ones (`handler.go:325`, `:328`), and nothing
of `reqState` holds the clear body. `Prepare` can be called only on the protected `parsed`: a second `Prepare`
from the clear body cannot be written (T-2036). So:

- a retry, or a fallback to another provider, when the gateway gets one, sends these same bytes; an exempt model
  as the second target does not turn the body back to clear;
- a response cache, when the gateway gets one, must key on the protected body and store the answer before it is
  restored;
- an idempotency key, when the gateway gets one, is of the request as the caller sent it and must not be stored
  with the body.

**Limits and price, said plainly.** The reservation is taken before protection (S-8: protection comes after the
limits, so a caller over its limits costs no detection), on the bytes the caller sent. A token can be longer than
its value, so the protected body can be larger than what was reserved for. `Reservation` has `Settle` and
`Release` and no way to raise (`gateway/ports.go:168`): the reservation is **not** adjusted, and the settlement
corrects it, as for every estimate. The settlement and the price are of the figures the provider reports, which
are of the protected body. When the provider reports none, the estimate is of the bytes **sent**
(`reqState.sentBytes`, new). The usage record's `request_bytes` stays what the caller sent. `count_tokens`
answers the count of the protected body.

### 6.6 The scope of a call

The header `X-Pandokos-Scope` names the scope (16.2: 1 to 128 characters of the scope's alphabet; a bad name is
`invalid_request`). It is not forwarded (§4), not logged, not in the usage record, not in a span.

- **With a scope**: one read of the vault (`psstore.Read`), detection, then one write if there are new values
  (`psstore.Write`, with the lock of 16.2). A scope that was retired is followed to its successor by the gateway
  itself, as 16.2 allows it to (`psstore.Meta.Successor`, `psstore.RetiredError`): the direct API does not, it
  answers `scope_retired`. A request whose scope was followed to a successor and that holds any reasoning block is
  refused, `content_not_protectable` (O-11).
- **Without**, which a policy allows only with `scope_required: false` (the default is `true`, decision of the
  maintainer of 2026-12-24, §13): a state in memory, empty at the start of the call and dropped at its end (16.2 §11). No vault
  query (PSN-06). Numbers follow the order of appearance.

**Without a scope, a request that holds any reasoning block is refused, `scope_required`.** Numbers by position
are right only while every text of the history is read again at each call. A reasoning block is not read and
keeps the tokens of the call that made it: if the history changed, `<NAME_2>` in the block and `<NAME_2>` of
this call can be two people, and the answer would be restored with the wrong one. With a scope a number is of
one value for the life of the scope.

**Only the tokens issued for the call are restored** (PSN-07): `Begin` keeps the table token → value of the
tokens it wrote into this request. The answer needs no second query.

**A token the caller wrote itself** is text like any other: protection gives it an entry of the kind `text`,
as 16.2 does for any text that has the form of a token, and the answer restores it **as the caller wrote it**.
So a caller that sends tokens gets its tokens back, and a model cannot be made to turn a token the caller typed
into a value.

**Stable tokens and the provider's prompt cache.** A provider reuses its cache when the beginning of a request is
byte for byte the beginning of an earlier one. With a scope the same value has the same token for the life of the
scope. Without, numbers follow the order of appearance, so a history that only grows gives the same numbers to
what was there. Detection is a function of the text, the policy and the known values, so the same text gives the
same tokens. One exception is accepted by S-8: a name found only at the fifth message is from then on replaced in
the first four too, and the cache is lost once. Reasoning blocks are never touched, so their signatures hold.
**Argued and tested without a provider (T-2038); not measured against one.** Part F measures it when a key is
available.

### 6.7 How long, how much

**The time of a call is the time of its new text.** Measured by A0 (§18) on cold prompts, with the recognizer of
16.1 limited to 2 CPUs: **prose 1,300 to 1,450 new characters a second, JSON of tool results about 1,000**, and as
low as 600 to 700 on a machine busy with other work. **That is the throughput of new text of a recognizer, for all
the tenants it serves together**: a pod with one recognizer protects about 1,300 new characters a second, whoever
sends them. A cold prompt of 50,000 characters takes 35 s of prose and 48 s of JSON; one of 200,000 about
155 s and 205 s. A chat message alone costs 30 ms at the median and 46 ms at the 95th percentile. The design
and the guide say this figure in these words.

**How the recognizer is asked.** It takes at most 256 texts, 20,000 characters a text and 60,000 a request
(`recognizer.Limits`, `recognizer/client.go:60`), and `detect.Pipeline.Recognize` asks once
(`detect/pipeline.go:66`). A call of the gateway does not fit. So `psgateway`:

- **cuts a text over 3,000 characters** at white space into parts that overlap by 200 characters, and keeps of
  each part the spans that do not touch a cut unless the next part holds them whole: no name of up to 200
  characters is lost at a cut (T-2064);
- **asks in batches** within the three limits, one after the other (**a batch holds at most 3,000 characters, O-33**: A0 found
  that a batch of 60,000 characters takes 35 to 75 s, over `request_timeout` and over the bound of a call);
- **keeps each answer in memory by text** (64 MiB, `pseudonymization.gateway.recognizer_cache`): key, a keyed
  hash of the text with the digest of the recognizer's model and its parameters, made with a key drawn at start;
  value, the positions and labels, never a character. **The policy is not in the key**: what the recognizer finds
  does not depend on it, and two policies of a tenant share the answers;
- **keeps what it has when a call runs out of time**: the batches that were answered stay in memory, the call is
  refused, and the caller's retry goes on from there. A cold conversation of 100,000 characters passes after a
  number of retries that the test bounds (T-2065);
- **does not ask at all when the policy protects no kind that the recognizer finds.**

**As 16.3 built it** (A1), in two points:

- `detect.Pipeline.Recognize` asks **up to three times**: the decoded texts, the plain texts with an escape before
  a letter as they are written, and the decoded ones that still have such an escape, once more decoded. Its result
  (`detect.Spans`) has private members, so `psgateway` cannot build it. The batches and the memory therefore go
  **below** it: `detect.Pipeline.Recognizer` becomes an interface with `recognizer.Client`'s `Analyze`, and
  `psgateway` gives it one that cuts, batches, remembers and waits its turn. All three readings pass through it,
  and `Recognize` is unchanged.
- **A batch is bounded by the time of one request, not only by the three limits.** A request is ended at
  `pseudonymization.recognizer.request_timeout` (10 s), and 16.3 saw 60,000 characters pass it on one core. A batch
  that never ends leaves nothing in memory, and a retry would never go on. The size of a batch is a figure of A0.2:
  small enough to be answered well within the timeout, and within `max_request_bytes` once encoded.

**The expressions of a policy, and the bound of D-34** (A1; O-13). 16.3 refuses a call whose instructions times
characters of every reading pass 36,000,000 (`detect.MaxWork`). Its two promises ("a policy of at most 200
instructions is never refused") hold for the 60,000 characters of the direct API only: a conversation of 200,000
characters under 201 instructions would pass it, and be refused for its history. So **the gateway applies the
bound to each text on its own** (a batch of one text, for the expressions), never to their sum: `detect` gets an
entry that builds the lists of the policy once, scans the views one by one under the bound, and reads the context
between two, so that `protect_timeout` ends it. The batches of the recognizer are not concerned: `Scan` sends
nothing. A text that passed once passes at every later turn. What is refused, the first time it appears
(`protection_limit`, reason `text`), is one text over `36,000,000 / instructions` characters of all its readings:
180,000 at 200 instructions, 90,000 at 400, and a third of that for a text that has backslashes and is read three
times. The direct API is unchanged.

**The history is not free under a policy.** The memory holds the answers of the recognizer only. The checked and
custom patterns, the terms and the known values run over the whole history at each call (16.3: 125 to 155 ms for
the six kinds on the worst 60,000 characters; about 14 ns for an instruction and a character), and `Find` runs a
second time under the lock of the scope when there are new values. §11 is measured with a policy that has them.

**One limit for the process towards the recognizer, with a fair share for each tenant.** At most
`pseudonymization.gateway.recognizer_concurrency` batches are at the recognizer at once (default 2, the cores
16.1 measured it on). The batches that wait are taken tenant by tenant in turn, so a tenant with a cold document
of 200,000 characters delays a chat message of another tenant by one batch at most (T-2066). A batch is long:
with both places held by two cold calls a chat message waited 67 to 81 s with batches of 60,000 characters, and 7
to 12 s with batches of 6,000 (A0, O-33).

**The bounds of a call.** Each is a refusal, never a call in clear.

| Bound | Default | Over it |
|---|---|---|
| time of `Begin`, the wait for the recognizer and for the scope's lock included (`…protect_timeout`, 1 s to 120 s) | **20 s** | `protection_unavailable`, reason `timeout`; what was recognized stays in memory |
| analysed characters of one call (`…max_characters`) | **1,000,000** | `protection_limit`, reason `text` |
| new values that one call adds to a scope (`…max_new_values`) | **2,000** | `protection_limit`, reason `new_values`; nothing is written |

**No conversation that passed is refused later for its history.** The time of the recognizer is bounded by the new
text of a call, because its answers for the history are in memory (the rest of the detection is not, see above); so the bound on characters is far over what a model accepts and is there
for the memory of the process, and the bound on new values is over what a first long document holds. A scope
that is full (10,000 entries, 16.2) refuses with `protection_limit`, reason `scope_full`; the remedy is to retire
it into a successor. The cap on new values closes R-11 of 16.3. A scope at its limits adds about 105 ms (16.2);
one of hostile shape, seconds: it is refused at the time bound.

### 6.8 Restoring a text

One type restores a text in pieces, whatever the family (`psgateway`, tried in X-5 as `block`):

- **Prose.** Each piece is searched for tokens. What is written at once is everything up to the last `<` that
  can still become a token (`token.Viable`, new: the prefix form of the reading that `token.Scan` does). **At
  most one token is held: 120 characters**, and one escape. When the text ends, what is held is written as it is.
- **A document** (tool arguments; the input of a custom tool is prose; an answer declared as JSON; any text that
  starts as an object or an array, S-13): held whole while it can still be JSON, and restored when it ends with
  `jsontext`, so a value with a quote or a new line is written as JSON and the arguments stay valid. From the
  byte that rules JSON out, the text is prose and what was held is written.
- **What is held of documents is bounded: 1 MiB for a call.** Over it the call ends with an error (§6.11) and
  the arguments are not delivered with tokens in them, because a caller would execute them. The bound is of held
  documents only. An event that says a text again (§6.10) is not held: it is restored and written, and its bound
  is the one of a whole answer (§6.9).
- **Inside the arguments of a tool only**, a token without its brackets is accepted (`token.ScanBare`), when the
  word was issued for this call and stands alone. The proposal measured one model that dropped the brackets of
  0.8% of the tokens in arguments, and none lost with this rule. In prose and in an answer that is JSON the
  brackets are required. *Changed by O-57: in every text.*
- **A token is replaced when every word of it was issued for this call.** `<PERSON_n>` alone names nobody and is
  never restored; an unknown or altered token stays as it is. Both are reported (§6.12).
- **A text is restored once**: a value that looks like a token is not read again (16.2).
- **The same result as the direct API.** For a whole text the restorer gives what `scope.Restore` gives, the
  tokens written with JSON escapes inside the text included (`jsontext` reads them once, 16.2). The escapes of
  the wire are the family's: it decodes a piece before the restorer and encodes what comes back.
- **Reasoning is never restored** (S-8): the caller sees tokens in the thinking of a model. Documented.

### 6.9 Whole answers

For an answer that is JSON and status 200, `restoreBody` (new, in place of `teeBody` when the call is protected)
reads the whole body, at most 16 MiB, restores each text with the family's map of the answer and writes it with a
new `Content-Length`. The usage is read from the same bytes. The audit row is written before the first byte
(§6.13), and the header of §6.12 is set. A body over the bound, or that is not JSON, is `restoration_failed`.

An answer that is not 200, or not JSON and not a stream, passes as it came (`countBody`): a provider's error may
quote the request, and what it quotes are tokens.

### 6.10 Streams

`streamBody` gets a third mode, `restore`: it writes what the family's restorer returns. The restorer (X-5:
`messages`, `chat`, `responses`) works on whole events, which `sse.Framing` gives it from chunks cut anywhere, and
changes **only the string that carries a piece of text**; every other byte of an event is written as it came,
and an event with no text is not touched.

- **State is per text** (S-9): by block index (`messages`); by choice, and by tool call within a choice (`chat`);
  by item and content index (`responses`). Texts that arrive interleaved do not mix.
- **The end of a text** is `content_block_stop`; a chunk with a `finish_reason` for its choice, or `[DONE]`; the
  `.done` event of the text, or `response.completed`. What is still held is written **before** that event: in the
  same chunk when it carries the last piece, otherwise in one added event of the same shape as a piece. In
  `responses` the events that follow an added one are renumbered (`sequence_number`).
- **`responses` says a text again in up to four places** (`output_text.done`, `content_part.done`,
  `output_item.done`, `response.completed`): each is restored whole. `response.created`, `in_progress` and
  `completed` also repeat the `instructions` of the request, with tokens: restored too, **and not counted**: the
  counts and the audit row are of the distinct tokens of what the model wrote, each once however many places say
  it. Such an event can be larger than 1 MiB, the bound of an event today: for a protected stream the bound of
  an event is the one of a whole answer, 16 MiB.
- **Nothing waits for the end of the stream** but a document (§6.8). A piece of a held document is forwarded as
  an event with an empty piece, so the caller keeps receiving events.
- **A stream that stops** without its last events (the provider goes away, the output limit): what is held is
  written, in added events, then the stream ends as it ended.

### 6.11 Errors after the first byte

Three things can fail once bytes were written: held text over its bound; an event over 16 MiB; a panic of the
restorer. The gateway cannot forward the rest as it came, because text is held. It writes one error event in the
form of the family (`Adapter.StreamError`, new) and closes:

| Family | The event |
|---|---|
| `messages` | `event: error` with `{"type":"error","error":{"type":"api_error","message":…}}` |
| `chat.completions` | `data: {"error":{"message":…,"type":"server_error","code":"restoration_failed"}}`, and no `[DONE]` |
| `responses` | `event: error` with `{"type":"error","code":"restoration_failed","message":…,"sequence_number":n}` |

What was already written stays written; it holds only restored text of the caller's own values. The usage record
has the outcome and the code. Before the first byte every refusal goes through `Handler.fail`, as today.

### 6.12 What the caller is told

| Where | What | When |
|---|---|---|
| header `X-Pandokos-Protection` | `protected`, `exempt-model` or `exempt-account` | every call of an account with a policy; absent for the others |
| header `X-Pandokos-Tokens-Not-Restored` | `<NAME_7>, <PERSON_2>`: at most 16 distinct tokens, as written (a token is 120 ASCII characters at most) | an answer that is not a stream, when at least one token was left |
| a member of the stream | `"pandokos": {"tokens_not_restored": ["<NAME_7>", "<PERSON_2>"]}` | a stream, when at least one token was left |

One form for whole answers and one for streams; the counts are in the usage record and the metrics, where they
have a reader.

**A stream cannot say it in a header**, which leaves before the text. Decided here (the epic left it to this
design): the member is added to one event that every client reads, **only when there is something to say**.

- `messages`: in `message_delta`.
- `responses`: in `response.completed`, `response.incomplete` or `response.failed`, at the top of the event.
- `chat.completions`: in **one added chunk with `"choices": []`, written just before `[DONE]`**. Not in the
  chunk that carries the usage: when the caller did not ask for the usage, the gateway asked for it and removes
  that chunk (`family/openai/stream.go:54`-`:61`, the mode `strip`). Not in a chunk with a `finish_reason`:
  with `n` over 1 each choice has its own and none is the last of the call. The usage reader runs first and
  removes its chunk; the restorer runs on what is left and adds its own, which has no usage and is not removed.
  One report for the call, whatever `n`. **The added chunk carries the `id`, `object`, `created` and `model` of
  the provider's chunks** (A0, §18): the accumulator of the Go SDK refuses a chunk whose `id` is not the one of
  the chunks before it.

Rejected: a trailer (few clients read one); an event of a new name (strict clients of `messages` and `responses`
fail on an unknown event); a comment line (no SDK shows it).

**Tried before it is built.** Part A0 serves the recorded streams, with the member and the added chunk, to the
official SDKs of `test/sdk` from a local server, before part C4. **If an SDK refuses the member in a protocol,
the member is dropped from the streams of that protocol**: such a stream then reports only in the usage record
and the metric, and the guide says so.

### 6.13 The audit of a restoration, counted

PSN-09: a restoration is audited with the tokens, never the values.

**A protected call writes exactly this to the audit chain:**

| Call | Rows |
|---|---|
| not protected, or protected and no token restored | **0** |
| protected, 1 to 200 distinct tokens restored | **1** |
| more | one for each 200: `ceil(n / 200)` |

A row holds the request identifier, the account, the scope's identifier (none for tokens of one call), the
operation, and the tokens restored: the distinct tokens of what the model wrote (§6.10). It is written by
`Protection.End` through a function of the module with the rights of its owner
(`pseudonymization_record_gateway_restoration`, migration 0042), as the failures of authentication are. Its action
is `pseudonymization.restore_gateway`, its resource type `pseudonymization_scope`, its actor the service account.
The function checks that the tenant given is that of the session and nothing else about the tenant. The store
starts a further row when the tokens of one pass 6,000 bytes, so that the detail stays within the 8,192 of the
log: a call with long tokens can write more rows than `ceil(n / 200)`. `End`
runs with a context that the end of the request does not cancel, and its own bound of 5 s: a caller that goes
away does not take the row with it.

- **An answer that is not a stream**: the row is written before the first byte. If it cannot be written the
  answer is not delivered: `restoration_failed`.
- **A stream**: the row is written when the stream ends, by the goroutine of the request, before the usage
  record. The values were already delivered: if the row cannot be written, the call is logged, counted (M105) and
  marked in its usage record (`restoration_audited: false`), which the audit of a period can list (O-2, decided).

**What it costs** (A0, §18: the function called by the gateway role, a database with `fsync` on). For one
tenant: one caller 379 rows a second, 2.5 ms median and 3 ms at the 95th percentile; eight callers 427 a second,
15 and 47 ms; thirty-two, 331 a second and 307 ms at the 95th; sixty-four, 449 ms. So:

- a whole answer is delayed by 3 to 5 ms when the tenant is quiet, 15 to 50 ms with eight answers ending at once;
- a stream is not delayed in what the caller reads: the row is written after the last event;
- **a tenant can end about 300 to 500 restored calls a second** (230 in the worst run), and that budget is shared
  with every other audited operation of the tenant. Over it, the answers that are not streams queue: the wait is
  bounded at 2 s, then `restoration_failed`. Eight tenants together wrote 750 a second with eight callers.

Protecting writes no audit row: it reveals nothing to anybody. The write of new values is in the usage record's
count (§6.14) and in the vault's own columns.

### 6.14 Usage, exempt calls, metrics, logs

The usage record gets five columns (migration 0043), none with content:

| Column | Content |
|---|---|
| `protection` | `none`, `protected`, `exempt_account`, `exempt_model`, `refused`; null for records of before |
| `values_protected` | tokens written into the request (PSN-09: usage counts the protected values) |
| `tokens_restored`, `tokens_not_restored` | of the answer |
| `restoration_audited` | false only in the case of §6.13 |

**An exempt model** (16.3 R-12). Every such call has `protection: exempt_model` in its usage record, next to the
provider and the model it resolved to, which the record already holds. And the audit chain gets one row for each
tenant, account and model in a day, the first time (`pseudonymization_record_exempt_traffic`, in the manner of
`record_unlimited_traffic`; action `pseudonymization.exempt_traffic`, resource type `service_account`): "this
account sent unprotected text to this model today". One row a day and not one a
call, for the cost of §6.13. Once written, the process remembers it for the day and asks the database no more.
**If the row cannot be written the call is refused** (`protection_unavailable`): text does not leave in clear
without its record.

**Metrics** (M100 to M108; labels are closed lists, never a tenant or a scope): calls by protection state;
refusals by code and reason; time of `Begin`; values protected; tokens restored and left; recognizer cache hits
and misses; audit rows of restorations and their failures; bytes held at the end of a stream; stream errors after
the first byte.

**Logs and traces.** The request log gets `protection` and the three counts. No text, no token, no scope name, no
marker code. The client span gets `pandokos.protection`. The canary test (T-2050) plants values in a request and
an answer and searches every output of a call for them.

### 6.15 Errors

Five codes join the sixteen of `family/family.go`, each written in the form of the family as the others are.

| Code | Status | When |
|---|---|---|
| `scope_required` | 400 | the policy requires a scope, or the operation does, and the header is absent |
| `content_not_protectable` | 422 | a part that cannot be read; text kept at the provider; `marked` with no mark or half a mark |
| `protection_limit` | 413 | more text, more new values, or a full scope (§6.7) |
| `protection_unavailable` | 503, `Retry-After` | the policy store, the vault, the key service or the recognizer cannot answer; the time bound; the audit row of an exempt call |
| `restoration_failed` | 502 | the answer cannot be restored or its audit row written (§6.9, §6.13); in a stream, §6.11 |

The message of each is fixed text. The reason is a label of the metric and a field of the log, never a value.

As written by A1 (O-15), with the header `Retry-After: 5` set by the family for `protection_unavailable`:

| Code | Message |
|---|---|
| `scope_required` | `Pandokos: this call needs a scope: send it again with the header X-Pandokos-Scope, an identifier of your own, without personal data, for the conversation or the person it is about.` |
| `content_not_protectable` | `Pandokos: the request holds content that cannot be protected.` |
| `protection_limit` | `Pandokos: the request is over a limit of the protection of personal data.` |
| `protection_unavailable` | `Pandokos: the request cannot be protected right now; retry later.` |
| `restoration_failed` | `Pandokos: the answer of the provider cannot be restored.` |

### 6.16 The client that goes away

The context of the request ends `Begin` (the recognizer call and the vault transaction are cancelled; a write
that committed stays: its tokens are valid for the next call). In a stream, the proxy stops reading the provider
as today; `Protection.End` is called with `delivered: false` and writes the audit row for the tokens that were
restored into bytes already written. What was held and never written is dropped with the call.

### 6.17 The export of the text (16.4b)

S-15 decides what and when; this section says how.

- **Setting.** Per tenant, in the settings of the module (migration 0044): `export.enabled`, `export.endpoint`
  (OTLP over HTTP), `export.headers` (sealed, as a secret of the tenant). An organization can set the destination
  for its tenants. Changing it needs the permission to manage the module and writes an audit row. Off by default.
- **Condition.** Only a call whose state is `protected`. An exempt call exports nothing (S-15).
- **What.** Two span events on a span that joins the caller's trace (`traceparent`): the request texts as sent
  and the answer texts **before** restoring, with their roles. Reasoning, images and files are left out. In
  `marked`, what the caller left unmarked is there in clear, as the provider saw it (S-15).
- **Path.** The texts are copied into a queue in memory, bounded per process (16 MiB) and per tenant (2 MiB); a
  worker sends them. A full queue or a failing destination drops the text and counts it (M110). Nothing of this
  is on the path of the call: the call copies and returns.
- **Destination.** Checked by `egress.Guard`, as every outgoing call. It is never the telemetry of the operator:
  the exporter is another client, built from the tenant's setting alone (T-2071 holds that the two share nothing).
- **Streams.** The answer text is collected as it passes, bounded at 1 MiB a call; over it the export is cut and
  says so.

## 7. Security and privacy

| Guarantee | Held by | The test that fails without it |
|---|---|---|
| A protected call never leaves in clear | one step, one body (§6.5); every failure is a refusal (§8) | T-2036, T-2044 |
| A route cannot pass by being forgotten | the table of §6.3 | T-2031 |
| A part the family does not know is not read as structure | §6.4 | T-2024 |
| What is not a string never passes as protected | §6.4 | T-2062 |
| A binding protects the next call, or the one within the period | §6.2 | T-2063 |
| No old binary serves a bound account | §9 | T-2068 |
| A readable reasoning block carries no known value out | §6.4 | T-2067 |
| A value of another person is never restored | §6.6 | T-2067 |
| A credential of a tool server reaches neither the recognizer nor the export | §6.4 | T-2024, T-2070 |
| The port cannot be missing | §6.2 | T-2069 |
| An exempt model is the one the call reached | §6.2 row 3 | T-2029 |
| Only the tokens of this call are restored | §6.6 | T-2040 |
| A value never breaks tool arguments | §6.8 | T-2019, T-2046 |
| Tool arguments are never delivered half restored | §6.8, §6.11 | T-2047 |
| The restored stream equals the restored whole answer at every cut | §6.10 | T-2041 to T-2045 |
| The stream is not buffered | §6.8: 120 characters of prose | T-2043 |
| No value in logs, traces, metrics, usage, errors, audit | §6.14 | T-2050 |
| The scope name and the marker code are in no output | §6.6 | T-2050 |
| A restoration is audited with its tokens | §6.13 | T-2052 |
| The gateway role reads the vault of its tenant only | row security of 16.2, grants of 0042 | T-2055 |
| The text export never reaches operational telemetry | §6.17 | T-2071 |
| An account without a policy is served byte for byte as before | §6.2 row 1 | T-2028 |

The gateway process now opens sealed values: it gets an `Unsealer` of the vault's domain (16.2 §11). This widens
what a compromise of the gateway reaches, from the provider credentials to the vault of every tenant. It is the
cost of S-1 (in process), accepted with the proposal, and is written in ADR 0105.

## 8. Failure modes

| What fails | The call |
|---|---|
| the policy cannot be read (database) | `protection_unavailable`. Never `none`: not knowing is not "no policy" |
| the vault cannot be read or written; the scope's lock is not had in time | `protection_unavailable` |
| the key service cannot open the data key | `protection_unavailable` |
| the recognizer is away or slow, and the policy protects a kind it finds | `protection_unavailable`; what it answered before stays in memory. A policy with no such kind does not call it |
| the tables of the module are missing | `protection_unavailable`, never `none` |
| the audit row of an exempt model cannot be written | `protection_unavailable` (§6.14) |
| the notification of a new binding does not arrive | the binding holds within `cache.principal_ttl` (§6.2) |
| the recognizer cache is lost (restart) | slower calls; nothing else |
| the audit row of a restoration cannot be written | §6.13 |
| the provider answers an error | passed as today; the usage record says `protected` |
| the provider's stream stops | §6.10; the outcome as today |
| the export destination is down | the text is lost and counted (§6.17) |
| a replica of the previous release is still running (rolling upgrade) | it does not know the port, and no policy can exist yet: every write of the module waits for `pandokos upgrade complete` (§9) |

## 9. Upgrade

Migrations 0040, 0043 and 0044 only add (grants, triggers, two columns of the policy with defaults `all` and `true`,
two functions, five nullable columns of the usage record, the export settings). The previous release reads and
writes the same rows.

**The gate.** 16.3 built two (`psadmin/psadmin.go`): the operations on the vault wait for the declared upgrade to
schema 41 (`gateSchema`, `:33`), and **the writes of policies and bindings** for schema 42 (`policyGateSchema`,
`:38`); reading a policy waits for nothing. This sprint **raises `policyGateSchema` to 43**, the schema of 16.4a.
So while a gateway that does not know the port can still run, no account can be bound, and no call can be served in
clear by an old replica. `gateSchema` stays: the direct API writes no policy. The constant changes in the commit that
adds migrations 0040 and 0043 (C1): before them no upgrade to 43 can be declared, and every write would be refused.

**The import of an organization** is the other way a binding can arrive. The module's part of the move
(`lifecycle.go:86`) gets a preflight: when the bundle holds policies or bindings, the destination must have a
completed upgrade at schema 43 or later, or the import is refused. `analyse` and `scope_required` join
`psstore.PolicyColumns` (`psstore/movecheck.go:26`) and so `movedColumns` (`lifecycle.go:74`); the export
settings of 16.4b join them with 0044. The table of the days of exempt traffic is not moved: the destination
writes its row again, once.

**A door that opens one way.** After the first binding, a binary older than 16.4a must not serve traffic for
that deployment: it would forward a bound account in clear. A rollback after `upgrade complete` is not
supported, as for every gated schema. §9 says it here; the upgrade guide and the release note of v0.7 say it in
the same words.

## 10. X-5: can streams be rewritten?

Run before this design, as the epic asks. The prototype is `experiments/pseudonymization/x5` (Go, standard
library, a module of its own; `go run . -streams ../streams`). It is the design of §6.8, §6.10: the three
restorers, the text in pieces, the document held.

**Pass criterion**: what a client reads of the restored stream equals the same answer restored whole, at every
cut. The whole answer is restored by code written apart (an expression for the token, no pieces).

| Check | Cases | Cuts | Result |
|---|---|---|---|
| the 38 recorded streams: 958,516 bytes, 3,005 events, 47 texts and arguments, 276 tokens (16 `messages`, 11 `chat`, 11 `responses`) | 38 | | pass |
| the same, cut in two at every byte, and one byte at a time | 38 | 958,516 | pass |
| written with `\u003c`, with every character as `\uXXXX`, with CRLF; cut at every byte | 114 | 2,532,687 | pass |
| each of the 35 different texts cut in two at every character, in each protocol; then one character a piece | 34,491 | 1,441,851 | pass |
| each text ended at every character, with the last events of the stream and without | 51,264 | | pass |
| four texts at once (two choices, a text and two tool calls; four blocks; four items), pieces as recorded, 400 orders | 2,400 | 783,275 | pass |
| the brackets of the tokens written as escapes inside the text, cut at every character | 33,072 | | pass |
| values with a quote, a backslash, a new line, and values written as tokens | 25,632 | | pass |
| random texts made of the parts of tokens, escapes and JSON, in random pieces, against the whole | 2,000,000 | | pass |
| what is held; a megabyte of the worst texts | 44 | | pass |

A cut at every byte is run so: the stream is restored event by event, and for every byte of every event a copy of
the rewriter as it was before the event takes the event in two chunks; it must write the same bytes and be left
in the same state as with the event whole. One cut in 257 is also run from the first byte to the last. Two
cores, about six minutes.

What it showed, and what the design took from it:

- **Prose holds little.** 27 bytes at most on the recordings, 42 on the random texts. §6.8 states the bound, one
  token.
- **Arguments are short** (S-9 left the choice to this design): the longest recorded is 228 bytes. Holding them
  whole costs nothing and is the only way to write a value as JSON without knowing where in a string a piece
  ends. Hence D-5.
- **The end of a text needs an event of its own** in 18 of 38 streams: the provider's last piece has left when
  the event that closes the text arrives. Hence the added event of §6.10, and the renumbering in `responses`.
- **1,948 of 3,005 events change**: a piece of text, or in `responses` the number. An event with no text is byte
  for byte.
- **A chunk that carries the last piece and the end of its choice** exists in the protocol `chat` though not in
  the recordings: the made-up streams have it, and the restorer puts the held end in the same chunk.
- **The prototype reads the held end again at every piece**: a megabyte of the worst text (a bracket and 118
  spaces, again and again, a byte at a time) takes 9 to 10 s; a megabyte of plain text, 0.17 s. The product keeps the
  state of the reading between pieces (`token.Viable` as a small machine); T-2043 measures it.

**Result: pass.** Zero failures in 2,147,093 cases and 5,716,329 cuts. The first run found two mistakes, both
of the check and not of the rewriter (it compared an empty slice with a missing one, and did not expect the
renumbering).

Not covered by X-5: the bare token of §6.8 (the recorded streams hold none); documents nested in strings and
numbers written back as numbers (`jsontext` of 16.2 does them and has its own tests); the member of §6.12; a
provider's stream that is not valid SSE.

## 11. Performance

| What | Budget | Measured where |
|---|---|---|
| a call of an account without a policy | one query for each account in each `cache.principal_ttl`, none between | T-2028, T-2063 |
| `Begin`, one chat message, scope known | 150 ms at the 95th percentile (recognizer 46 ms alone in A0; vault read and write) | A0, F |
| `Begin`, history in the cache, one new message | the history costs a hash at the recognizer, and the patterns, terms and known values over all of it (§6.7); but **the answer of the turn before comes back restored and is new text**: a turn of 300 characters and an answer of 800 cost 620 to 750 ms at the median in A0 (§18) | A0, F |
| restoring a stream | under 5% more time to the last byte; X-5: a megabyte of plain text in 0.17 s at the worst piece size | C, F |
| the audit row | §6.13 | A0 |

## 12. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | The port works on texts, not on bodies | the family already owns the wire; the module must not learn three protocols |
| D-2 | Exempt account and exempt model are decided before any refusal | an exempt call is not looked at |
| D-3 | Reservation on the caller's bytes, settlement and price on the protected body | S-8 puts protection after the limits; a refused caller must cost no detection |
| D-4 | Only the tokens issued for the call are restored, from memory | PSN-07; no second vault query |
| D-5 | Documents are held whole; prose never more than a token | S-13; X-5 |
| D-6 | A bare token is accepted inside the arguments of a tool only | the measured loss of brackets is there; in prose a bare word is too likely to be text. *Changed by O-57* |
| D-7 | Held text over 1 MiB ends the call with an error | arguments with tokens would be executed by the caller |
| D-8 | Un-restored tokens of a stream are reported in a member of one event that every client reads, after the SDKs were tried | §6.12 |
| D-9 | One audit row a call, at its end | PSN-09 asks for the tokens, known only at the end |
| D-10 | An exempt model writes one audit row a day for each account and model, and every call in usage | the cost of §6.13 |
| D-11 | The answers of the recognizer are cached in the process by text, by a keyed hash, not by policy; partial results stay | the time of a call is the time of its new text |
| D-12 | 20 s, 1,000,000 characters, 2,000 new values; one limit towards the recognizer, shared fairly | §6.7 |
| D-16 | Without a scope, a request with a reasoning block is refused | §6.6: a wrong person could be restored |
| D-17 | The policy of an account is known for `cache.principal_ttl` at most; triggers shorten it | §6.2 |
| D-18 | `policyGateSchema` 43; imports ask for it | §9 |
| D-13 | Protecting writes no audit row | it reveals nothing |
| D-14 | A provider's error body is not restored | it holds tokens at most |
| D-15 | Two halves | the size; the export touches nothing of the call's path but one copy |

## 13. Open points

**One point waits for the maintainer and is not applied. Those raised by parts A1 and B1 are decided.**

| # | Point | State |
|---|---|---|
| O-1 | **A reasoning block that can be read.** S-8 says reasoning is never changed. §6.4 keeps that and searches such a block for what is already known, refusing the call when something is found. What remains: a name not known yet leaves in clear inside it. Treating such a block as text would close that, and changes S-8 | **open.** Recommendation: treat a reasoning block with no signature and no encrypted content as text |

Decided:

| # | Point | Decision |
|---|---|---|
| O-2 | The audit row of a stream comes after the values (§6.13) | accepted as designed (2026-12-24): the caller receives only values it sent in the same call |
| O-3 | Whether a row a call is needed at all | the row stays for v0.7; looked at again with the figures of A0 |
| O-4 | Policies of 16.3 and replicas of the old release | no change of 16.3: the gate of §9 |
| O-5 | Where a stream reports the tokens it did not restore | §6.12 |
| O-6 | A caller that writes tokens itself in a request | they are text and come back as written (§6.6) |
| O-7 | A cache of the recognizer's answers shared by the replicas | not in 16.4: in process only. With r replicas a conversation pays its history once on each. A0 measures it with two |
| O-8 | `Retry-After` of `protection_unavailable` | 5 s |
| O-9 | Item and part types of the providers with no row | the table of §6.4 is accepted; opaque members and enumerated words are structure; an unknown type is unreadable |
| O-10 | Refusals of the module that §6.15 does not map | `protection_unavailable` for a policy that cannot be used, a busy scope, a stored value that does not open; `protection_limit`, reason `scope_full`, for a tenant at its number of scopes; `content_not_protectable` for a value too long and a document that cannot be kept |
| O-11 | A retired scope followed to its successor, with reasoning blocks | a request whose scope was followed to a successor and that holds any reasoning block is `content_not_protectable`; the guide of the gateway says so |
| O-12 | `fallbacks` of `messages` beta | a request with `fallbacks` is never exempt for its model. That such a request reaches models the catalogue did not resolve is outside this sprint: recorded for the maintainer |
| O-13 | The bound of D-34 for each text | accepted, and stated (§6.7) |
| O-14 | What readable reasoning and metadata headers are searched with | the rules of the policy, without the recognizer |
| O-15 | The messages of the five codes | as written |
| O-16 | The names inside `psgateway` | those of the tests of B1: `Store`, `Options`, `New`, `Call` with its `Input`, `Session`, `Text`, `Report`, `Refusal`; `Session.NewText(document, echo)` |
| O-17 | How a stream restorer tells that a text restorer refused to hold more | a method `Err() error` on `StreamRestorer` |
| O-18 | How the port is told that other models may answer | a member `Fallbacks` in `family.RequestTexts` and in `ProtectedCall` |
| O-19 | A request with `fallbacks` of an exempt account | the account stays `exempt_account` |
| O-20 | Where the tests read the recorded streams from (T-R176 keeps Go code out of `experiments`) | copies in `test/wire/testdata/streams`, as long as the secret scan stays clean |
| O-21 | T-2036 and `reqState` | part C6 gives the test a way to search it |
| O-22 | Restoring would not keep a document (two keys become one) | it is written with its tokens, counted as unknown |
| O-23 | Tokens without brackets in arguments that are cut or broken | read only when the arguments end as a JSON document |
| O-24 | What the counts of a report count | distinct tokens (§6.13), never one for each place that says them |
| O-25 | A body that cannot be read for protection (§6.4) | told to `Begin`, refused after the exempt rows, whatever `unreadable` says |
| O-26 | `embeddings` with anything unreadable | refused, whatever `unreadable` says |
| O-27 | A single number, and a lowercase member name, that the tables do not hold | forwarded as written: accepted limits (§6.4) |
| O-28 | `models` and `fallbacks` of the OpenAI family; a `thread` of another type than `new` and `continue` | they set `Fallbacks`; unreadable |
| O-29 | The name of a participant | searched, never replaced, and the refusal names the member (§6.4). Members that accept any string are replaced |
| O-30 | When a call is exported (16.4b) | protected, and the provider answered or the call timed out; `embeddings` and `count_tokens` export the request only; the answer is taken before restoring, up to 1 MiB |
| O-31 | The shape of the export | a span `<operation> <model>` with `gen_ai.*` attributes, events `pandokos.request` and `pandokos.response` whose texts are in the message shape of the GenAI conventions; protobuf over HTTP |
| O-32 | The settings in the API | flat members `export_enabled`, `export_endpoint`, `export_headers`, `export_headers_set`, `organization_export_endpoint`; the declarative document holds `enabled` and `endpoint` only, left out means unchanged; no declarative member for the organization; the tenant export holds no header |
| O-33 | The destination of an organization | its own resource, permission `organization_pseudonymization:manage`; a tenant with no address of its own uses it, with its headers; each tenant turns the export on |
| O-34 | Headers and addresses | a stored header never follows a changed address; the address is a base, `/v1/traces` appended unless it ends with it; no user info, query or fragment |
| O-35 | Private addresses | the hosts of `events.webhook.private_hosts`, at the write and at every connection, by one rule (`pseudonymization/destination`); `localhost` only if listed |
| O-36 | The bounds of the exporter | queue 16 MiB a process and 2 MiB a tenant, one worker, 10 s for one export, 30 s of rest after a failure, no retry, redirects not followed |
| O-37 | What of a history is not exported (decided the careful side, after the review) | reasoning under any of its names, file names and document titles, everything of tool servers and of the provider's own tools, `shell` items, `browser_state`, citations and annotations, parts of an unknown type; all still protected. Held by `family.NotExported` in the tables and by a test that names every place where a text is read |
| O-30 | How a stream restorer is told the tokens left, and how the gateway numbers the error event | `Report` takes a function, asked when the event is written (a count given before a chunk misses what the chunk restores); `Sequence()` on `StreamRestorer` |
| O-31 | A `responses` stream that ends with `response.incomplete` or `response.failed` | carries the member of §6.12 as `response.completed` does |
| O-32 | The bound of an event of a restored stream (§6.10 and §6.11 differed) | 16 MiB |
| O-33 | The size of a batch towards the recognizer (§6.7), after A0 | at most 3,000 characters, which also cut a longer text: at 60,000 no batch of a long prompt ended within the bound of a call, so no retry went on |
| O-34 | The metadata of a call that protection refuses | the usage record of a refused call keeps no metadata |
| O-35 | How the message of a refusal names a member (§6.4) | the fixed message of §6.15 followed by `The member is messages[].name.` |
| O-36 | The outcome of the usage record for the five codes | `scope_required`, `content_not_protectable` and `protection_limit` are `rejected_policy`; `protection_unavailable` and `restoration_failed` are `internal_error` |
| O-37 | The figures of a protected call's answer in the usage record | `response_bytes` is what the caller got; an estimate of usage reads the bytes of the provider |
| O-38 | A scope or marker header given twice | the values are joined with a comma: a doubled scope is then a bad name, `invalid_request` |
| O-39 | The size at which a text is cut | the size of a batch, 3,000 characters with 200 shared, not the 20,000 of §6.7 |
| O-40 | How long an answer of the recognizer is remembered | 1 hour at most; the guide says it |
| O-41 | The order of the turns at the recognizer | the waiting tenant served longest ago, one never served first |
| O-42 | What the key of a remembered answer holds | tenant, model digest and text: other settings of the same model answer from memory until the age of O-40 |
| O-43 | `…recognizer.max_request_bytes` under what a batch needs | its minimum is raised to what a batch needs (part C7) |
| O-44 | `marked` and reasoning | reasoning is neither searched nor refused; metadata and identifiers are still searched, and reasoning still needs a scope |
| O-45 | Identifiers with signs between names | read also with the signs as spaces: a name written so is refused |
| O-46 | A value found at one place of a request | replaced in every text of the call, and known to the texts that are searched |
| O-47 | Restoring without a scope | `normalized`, similar words off: the vault is not read (§6.6) |
| O-48 | The bound on new values without a scope | none: a long history without a scope is not refused |
| O-49 | The A0 program that requires the OpenAI SDK outside `test/sdk` (T-R176's neighbour, `TestDependencies`) | the rule admits `experiments/pseudonymization/a0/sdk/go` by its exact path, not the whole of `experiments` |
| O-50 | A call with a scope seals with the tenant's data key, which the gateway role cannot make | a write of a policy or a binding makes it where it is missing, in its transaction, once also when two write at once. Every tenant has one from the transaction that created it (so a binding of before the upgrade has one too), and there is no policy of an organization: it can miss only after the recovery from a lost key-encryption key, and the next write makes it |
| O-51 | The entries of token-shaped input give way past their bound, which is a deletion | the gateway role may `DELETE` entries of kind `text` of its tenant, by a restrictive row policy; no other row |
| O-52 | No `CHECK` on `usage_record.protection`: a new one would not roll (L-24) | none, and L-24 stays: the writer of the usage record holds the words to the list, with a test (part C7) |
| O-53 | Whether a protected account needs a scope (decision of the maintainer, 2026-12-24; amends S-4) | required by default: a policy says `scope_required: true` unless it is written with `false`, which is a weakening, also when the policy is made. The direct API names a scope in every call already |
| O-54 | A call that ends before `Begin` and carries metadata: the gateway cannot know alone whether a policy applies | the port has `MayProtect`, a read of the cached policy with no text; an error counts as "may apply", and the record then holds no metadata |
| O-55 | The caller's `tracestate` header is in the spans of every account, before any policy is read, as before this epic | unchanged, and said in the guide: it is not text of the call, and a caller must not put personal data in it |
| O-56 | A bracketed token may hold two or more name words (first name or surname, both languages) without a person, up to 8 words and 120 characters. It is restored only when every word was issued for the call; otherwise it stays and is reported as unknown. A name word with another kind is no token but a near miss. The product never writes the form. The gateway reports near misses, of at most 120 bytes, in the header and the stream member and counts them with the unknown tokens, as §6.8 says of altered tokens; in a stream they are found in the text as it is written, and no more is held. Their text goes to the caller only. | The measure with live models found it: models see `<PERSONA_1:NOME_5 COGNOME_6>` and at times write `<NOME_5 COGNOME_6>` (in the arguments of tools for 49 of 600 answers of one model, and in prose). The reader of the experiments that gave the accepted figures (0.8% and 0.2% of tokens lost) accepts it, so the product was stricter than what was measured. |
| O-57 | **D-6 changed by the maintainer, 2026-12-24**, after the live measure of 16.5: `gpt-6-luna` wrote five surnames of 602 answers of prose without their brackets. A word `LABEL_n` without brackets is restored in every text of the answer, when it was issued for the call, stands alone (`COGNOME_3`, not `COGNOME_31` nor `MIO_COGNOME_3`), is in capitals, and is not part of a token altered between its brackets. | A word that a text of the request holds in the same form is the caller's own (a placeholder of a form, a name in a program) and is left, in the arguments of a tool too. The direct API still wants the brackets, and `check` lists such words |

The gate of §9 in part C1, the port of §6.1 as built and the analyser below `detect.Pipeline` (§6.7) are confirmed.

### 13.1 The review of the design (2026-12-24)

A reviewer looked for what is wrong with the design. For each point: what was asked, what was checked on commit
`f4d83ab`, and why the answer holds.

| # | Asked | Checked | Changed, and why it holds |
|---|---|---|---|
| B1 | `embeddings` accepts arrays of integers as `input`: they would leave in clear in a call marked protected | the walk of the first design read strings only and skipped numbers | §6.3, §6.4: where a text is expected, anything but a string or an array of strings is unreadable. T-2062 |
| B2 | "the notification 16.3 already sends" does not exist | true: no `pg_notify` in the module's migrations; the channel `pandokos_cache` and its listener exist (`0002_identity_audit.sql:88`, `serve_gateway.go:106`); `psstore.Store.Invalidate` (`store.go:114`) flushes the data keys on a payload it does not know | §6.2: triggers in 0042, a flush when the listener starts again, and an age of `cache.principal_ttl`. "No query" and "by version" are gone: one query an account a period. The new payload joins the lists of the `Invalidate` functions that ignore others' payloads. T-2063 |
| B3 | the limits of the recognizer do not fit a call | true: `recognizer.Limits` (`client.go:60`), one `Analyze` in `Recognize` (`pipeline.go:66`) | §6.7 rewritten: batches, cuts with overlap, the cache by text and not by policy, partial results kept, one limit for the process with fair shares, no call without a name kind, the throughput said plainly. T-2064 to T-2066; A0 measures cold prompts |
| B4 | the gate | `gateSchema = 40` at `psadmin.go:30`; every operation passes `gate` (`:109`); the move part has no preflight (`lifecycle.go:86`) | §9: the constant to 43, the preflight, the one-way door, the moved columns. O-4 is closed without touching 16.3. T-2068 |
| I1 | reasoning by type | the first design skipped every block of a reasoning type, readable or not | §6.4: the table by what a block holds; readable blocks searched without the recognizer; `item_reference` as `previous_response_id`. The limit is stated; O-1 stays open. T-2067 |
| I2 | without a scope, numbers by position against reasoning blocks that keep old ones | true by construction (§6.6) | §6.2 row 7: refused, `scope_required`. It narrows "without a scope" of S-4 for these requests by refusing, never by passing: reported to the maintainer with O-1. T-2067. **Closed on 2026-12-24** by O-53: a scope is required by default |
| I3 | structure by name at any depth is wrong | true: `name` is an identifier in a message and text in a tool's input | §6.4: a closed table by operation and path; `user` and `metadata` decided; rows for today's item types; `mcp_servers` whole as structure. T-2024 is a canary with one value in each leaf of a maximal body and the expected list written by hand |
| I4 | where the member goes with the stripped usage chunk and with `n` over 1; do the SDKs accept it | the gateway removes the usage chunk it asked for (`openai/stream.go:54`) | §6.12: an added chunk before `[DONE]`; the usage reader first, the restorer after; tried on the SDKs in A0, dropped where refused. T-2051 |
| I5 | bounds that refuse a conversation that passed before | the first bounds (400,000 and 500) could; the 1 MiB was written for all held text | §6.7: 1,000,000 and 2,000. §6.8, §6.10: 1 MiB is of held tool documents; repeated texts have the bound of a response. T-2033 |
| I6 | a nil port | the first design fell back to the implementation that does nothing | §6.2: an error at start; `NoPseudonymizer` only named in tests; missing tables refuse. T-2069 |
| I7 | a second `Prepare` from the clear body | `body` and `parsed` are locals of `ServeHTTP` (`handler.go:325`, `:328`) | §6.5: both are assigned again. T-2036 |
| M1 | a token written by the caller | 16.2 gives the kind `text` to a text with the form of a token | §6.6, O-6: restored as written. T-2040 |
| M2 | the echo of the instructions inflates the counts | true for `responses` (three events repeat them) | §6.10, §6.13: distinct tokens of the model's output. T-2052 |
| M3 | `End` after the caller left | the request's context is cancelled then | §6.13: a detached context, 5 s. T-2058 |
| M4 | the reservation and a larger protected body | `Reservation` has no way to raise (`ports.go:168`) | §6.5: said plainly; not adjusted, settled |
| M5 | the exempt row | | §6.14: remembered in the process; a call is refused when it cannot be written. T-2056 |
| M6 | the input of custom tools | | §6.4, §6.8: text, restored as prose |
| M7 | metadata headers reach the usage record | `handler.go:533`, `:351` | §6.4, §6.2 row 9: searched, refused. T-2075 |
| M8 | forms with no consumer | | §6.12: one header, one member, no counts. §6.8: bare tokens in tool arguments only (since O-57 in every text) |

None of these changes an accepted decision of the proposal but I2, which refuses a case S-4 allowed. S-4 was then
amended (O-53).

## 14. Tests

Identifiers from T-2016 and T-R189; part A1 of the plan checks they are free. Tests that need the database are in
`_db_test.go`; none calls a provider: the provider is the recorded streams and a fake.

### Pure packages

| # | Test |
|---|---|
| T-2016 | `token.Viable`: for every prefix of every token of the table of `token`'s tests, true; for 2 million random texts, never false when a continuation makes `Scan` find a token at that `<` |
| T-2017 | prose in pieces: for the texts of the recorded streams cut at every character, the pieces joined equal the text restored whole; at most 120 characters held |
| T-2018 | a held text that stops being JSON is written at once and continues as prose |
| T-2019 | a document: values with a quote, a backslash, a new line; the result is valid JSON and decodes to the values |
| T-2020 | a bare token is restored, when issued and alone; never a word that was not issued, nor one that the request holds in that form (O-57) |
| T-2021 | `<PERSON_n>` alone, an unknown token, a token with one unknown word: left, and counted each in its count |
| T-2022 | a text is restored once: a value that is written as a token stays |
| T-2023 | the protected body holds `<` and `>` as such, in both families |
| T-2024 | **canary of the request**: for each operation a maximal body, with every part and item type of §6.4 and one planted value in each leaf; the list of the leaves that must be protected and of those that must not is **written by hand in the test, not read from the table**; what is structure is byte for byte; `tool_use.input.name` is protected and `messages[].name` is not; `user` and `metadata` values are protected; nothing of `mcp_servers` reaches the fake recognizer; a part and an item of an unknown type count as unreadable; an ordinary conversation with each item type passes at its second turn; the input of a custom tool is protected and restored |
| T-2025 | a body with a member repeated, with escapes, with nesting at the bound: the walk reads what `encoding/json` reads |
| T-2026 | markers: only marked parts are given; markers removed; another code is text; half a mark refuses; no mark refuses |
| T-2027 | the decision table of §6.2, row by row and in its order |
| T-2028 | no policy: the bytes sent and the bytes answered are those of the gateway without the port, for the recorded streams and whole answers |
| T-2029 | the exempt model is compared with what the catalogue resolved: an alias of an exempt model is exempt, a caller's string that names one is not |
| T-2030 | the five codes in the form of each family, with their status and headers |
| T-2031 | every operation of `gateway.Routes()` has a row in `treatments`; no row says "as today" |
| T-2032 | `embeddings` without a scope, `previous_response_id`, `conversation`: refused |
| T-2033 | the three bounds of §6.7, at their defaults and configured; a conversation that passed is not refused when it grows by one message; held tool documents over 1 MiB end the call, an event of 2 MiB that repeats a text does not |
| T-2034 | the recognizer cache: a text is sent once; two policies share the answer; another model digest or parameter is a miss; the cache holds no character of a text (its memory is searched) |
| T-2035 | `count_tokens` sends the protected body |
| T-2036 | in `ServeHTTP` after the step, `body` and `parsed` are the protected ones and nothing of `reqState` holds the clear body (the test searches the state for a planted value); the bytes the fake provider receives hold no planted value; a second `Prepare` and a second send give the same bytes |
| T-2037 | the estimate at settlement reads the bytes sent; `request_bytes` is what the caller sent |
| T-2038 | stable prefix: a conversation of ten turns protected turn by turn, with and without a scope: the body of turn n is a prefix of the body of turn n+1 up to the end of its messages; the accepted exception (a name found late) changes it once |
| T-2039 | a scope retired into a successor: the call writes to the successor and restores |
| T-2040 | a token of the scope that the request did not hold is not restored; a token the caller wrote comes back as written, also when the scope holds it, and is not counted as left |

### Streams (the tests X-5 becomes)

| # | Test |
|---|---|
| T-2041 | the 38 recorded streams, restored: what a client reads equals the whole answer restored; events without text are byte for byte |
| T-2042 | each cut in two at every byte, and fed one byte at a time: the same bytes |
| T-2043 | no restorer holds more than one token of prose; the bytes held are measured at every event |
| T-2044 | written with `\u003c`, with every character escaped, with CRLF: the same texts |
| T-2045 | interleaved texts (two choices, text and two tool calls, four blocks, four items), pieces as recorded, 400 orders |
| T-2046 | tool arguments with hostile values stay valid JSON at every cut |
| T-2047 | held text over the bound: the error event of the family, then the end; no argument with a token was written |
| T-2048 | a stream that stops at every character, with and without its last events: what was held is written |
| T-2049 | `responses`: the four places and the `instructions` of the three events; `sequence_number` stays consecutive |
| T-2050 | **canary**: planted values in a request and an answer; a protected call, whole and stream, refused and served; the log, the spans, the metrics, the usage record, the audit rows, the error bodies and the headers are searched for the values, the scope name and the marker code |
| T-2051 | the header of a whole answer; the member of §6.12 in each family, only when a token was left: `chat.completions` with the usage chunk asked by the caller, with it removed by the gateway, and with `n` of 3: one added chunk before `[DONE]` |
| T-R189 | fuzz: random chunks of random events through each restorer: no panic, and valid events in give valid events out |

### Database and the whole path (`_db_test.go`)

| # | Test |
|---|---|
| T-2052 | the audit rows of §6.13: 0, 1, and 2 for 201 tokens; the row holds tokens and no value; the `instructions` that `responses` repeats are restored and add nothing to the row or the counts; a token said in four places counts once |
| T-2053 | the audit row cannot be written: a whole answer is `restoration_failed` and no byte of it was sent; a stream is delivered and its usage record says `restoration_audited: false` |
| T-2054 | the usage record of each protection state; `values_protected` and the two counts |
| T-2055 | isolation: the gateway role reads and writes the scopes of its tenant only; the two functions refuse another tenant |
| T-2056 | exempt model: one audit row for an account and a model in a day, however many calls, and one statement for the day in a process; every call in usage; the row cannot be written: the call is refused and the fake provider received nothing |
| T-2057 | each row of §8: the store, the vault, the key service, the recognizer made to fail: the code, and the fake provider received nothing |
| T-2058 | a client that goes away during `Begin` and during a stream: no goroutine left; the audit row of what was written is there, written with a context of its own; a database that does not answer ends `End` within 5 s |
| T-2059 | new values over the cap: refused and the scope is unchanged; a full scope |
| T-2060 | a protected call end to end for each operation, whole and stream, with a scope and without: one vault read with, no query without (the statements are counted) |
| T-2062 | `embeddings` with an `input` of integers and of arrays of integers: refused, the fake provider received nothing; the same for every place of §6.4 where a text is expected and something else is given |
| T-2061 | upgrade: the previous release reads and writes the usage record and the policies after 0042 and 0043 |
| T-2063 | an account is bound: the next call is protected; with the listener stopped, a call within `cache.principal_ttl` at the latest is; the listener starts again: every answer is forgotten; an account without a policy costs one query a period |
| T-2064 | the recognizer is asked in batches within its three limits; a text of 50,000 characters is cut at white space; a name placed at each offset around each cut is found once; a policy with no kind of the recognizer makes no call |
| T-2065 | a cold conversation of 100,000 characters with a fake recognizer of 2,000 characters a second and a bound of 20 s: refused with `protection_unavailable`, and it passes at the third call at the latest; each retry asks only for what is missing |
| T-2066 | fair shares: while one tenant protects 200,000 cold characters, a chat message of another waits for one batch at most; no more than `recognizer_concurrency` batches are out at once |
| T-2067 | reasoning: each row of the table of §6.4 for both families; a readable block with a value of the scope, of this call, and a checked pattern is refused; without them it passes byte for byte and the fake recognizer never saw it; `item_reference` is refused; without a scope any reasoning block is `scope_required` |
| T-2068 | the gate: before `upgrade complete` at schema 43 every write of a policy and a binding is refused; an import whose bundle has a policy or a binding is refused on a destination without it and passes without them; `analyse` and `scope_required` arrive with a move |
| T-2069 | a gateway with a nil port does not start; with the tables of the module missing, a call is `protection_unavailable` |
| T-2075 | a metadata header with a value of the scope or a checked pattern refuses the call of a protected account; the usage record of no call holds one |

### The export (16.4b)

| # | Test |
|---|---|
| T-2070 | only `protected` calls export; the text is the one sent and the answer before restoring; reasoning, images and everything of `mcp_servers` are not there |
| T-2071 | the exporter and the operator's telemetry share no client, no resource and no setting; a planted value in a marked call reaches neither |
| T-2072 | a destination that is down, slow or refused by the egress guard: the call's time does not change; the drop is counted |
| T-2073 | the setting is audited; the headers are sealed; the gateway role reads the setting of its tenant only |
| T-2074 | the span joins the caller's trace |

### Requirement coverage

PSN-06: T-2027, T-2028, T-2060, T-2063, T-2069. PSN-07: T-2017 to T-2022, T-2040 to T-2049, T-2051. PSN-09: T-2050, T-2052,
T-2054. PSN-13: T-2030, T-2057, T-2065. PSN-15: T-2024, T-2032, T-2062, T-2067. PSN-17: T-2026. PSN-18: T-2070 to T-2074. KRN-05: T-2028
and the import guard of the repository tests, which gets the new packages.

## 15. Definition of done for this sprint

- Every test of §14 of the half passes; `make check` and `make secrets` pass.
- The figures of A0 are in §18 and, where they differ from §6.13 and §11, the text is corrected.
- The guide of the gateway says: the header, the codes, what the caller is told, what is not restored
  (reasoning, positions), the bounds.
- ADR 0105 (first half) and ADR 0106 (second half) are written.
- O-1 is answered by the maintainer, or still listed as open in the release note.
- The upgrade guide and the release note say the one-way door of §9 in its words; the guide says the throughput
  of new text of §6.7.

## 16. Consequences for later sprints

- The first retry, fallback, response cache or idempotency key of the gateway follows §6.5.
- A new route is a row of §6.3.
- 16.5 (the epic's last sprint) gets the metrics of §6.14 for its dashboards and the figures of A0 for its limits.

## 17. Risks, and what was verified

### Verified while designing (2026-12-24)

- X-5 was run (§10): the figures are of this machine, two cores.
- The lines of §4 were read on commit `f4d83ab`. The worktree of 16.3 that was still moving was at the same
  commit when read.
- The shape of the events of the three protocols is the one of the 38 recorded streams.

### Not verified

- **No provider was called.** The prompt cache (§6.6) is argued and tested without one. That strict clients
  accept the member of §6.12 is from the SDKs' documented tolerance of unknown members, not from a run.
- No test of the product was run and nothing of the product was built: this sprint's branch holds documents and
  the experiment.
- The audit figures of §6.13 are those of 16.2 on the direct API; the gateway path is measured by A0.
- The item types of §6.4 were checked by A1 against the public references of 2026-12-24; what has no row is in
  §6.4 and O-9. The beta `responses` and provider-compatible dialects were not read.
- No SDK was run against a modified stream: A0 does it before C4.
- The overlap of 200 characters at a cut is reasoned from the length of names and addresses, not measured.
- The sizes of §4 are estimates from the prototype (2,600 lines with its checks) and from the direct API's handler.
- 16.3 was not closed: §6.20 of its design is what this design relies on; part A1 checks it again.

### Risks

| # | Risk | What is done |
|---|---|---|
| R-1 | A provider adds a part type that carries text | it counts as unreadable and is refused (§6.4), not passed; M101 shows it |
| R-2 | A provider changes the shape of its stream | an event the restorer does not know is forwarded as it came; a text it does not see is not restored: tokens reach the caller, never values the provider |
| R-3 | A client that fails on the added event at the end of a text | the event has the shape of a piece, which every client reads; A0 tries the official SDKs against recorded streams |
| R-4 | Long new documents make calls slow (§6.7) | the bound and the cache; the guide says it; M102 |
| R-5 | The gateway process opens the vault (§7) | ADR 0105; the role's grants are the least that works (T-2055) |
| R-6 | The audit chain of a busy tenant (§6.13) | A0; O-3 |
| R-8 | A cold long prompt needs retries (§6.7) | said in the guide with the figure; the error says to retry; O-7 |
| R-9 | An SDK refuses the member of a stream | A0 tries before C4; dropped where refused (§6.12) |
| R-10 | A provider adds an item type and the second turn of a conversation is refused | refused, not passed; M101 by reason shows it; a row is a small change |
| R-7 | A JSON answer that is not declared is held whole (§6.8) | bounded at 1 MiB; a model that answers a long JSON array as prose is held until its end: documented |

## 18. As built

Parts A1 to G4 are not built. The figures and results of part A0 follow.

### A0.1 The audit row on the gateway path (2026-12-24): pass

`experiments/pseudonymization/a0/audit` (build tag `a0`): a function with the rights of its owner, a copy of the
one of the failures of authentication, appends one row with 20 tokens in its detail to the chain of a tenant;
the gateway role calls it in a transaction of the tenant. A connection for each caller (the gateway's pool is 10
by default: with more callers than connections they also wait for one, not measured). PostgreSQL 16.16 in Docker
with `fsync`, `synchronous_commit` and `full_page_writes` on, client on the same machine, 4 cores, without TLS.
30 s a case, three runs. Median of the runs with the lowest and the highest; ms. The load is the one of the last
minute before each run of the case (runs 1, 2, 3): the trial waited 20 minutes in all for a load under 2.5 and
then measured on a machine that other agents were using.

| Tenants | Callers | Rows/s | p50 | p95 | p99 | Load |
|---|---|---|---|---|---|---|
| 1 | 1 | 379 (319–398) | 2.5 (2.4–2.5) | 3.2 (3.1–6.8) | 4.9 (4.6–8.2) | 2.2, 15.8, 12.8 |
| 1 | 8 | 427 (407–449) | 15 (14–16) | 47 (42–48) | 68 (62–70) | 2.2, 13.4, 9.2 |
| 1 | 32 | 331 (230–525) | 60 (38–88) | 307 (198–448) | 487 (315–700) | 2.4, 11.1, 8.2 |
| 1 | 64 | 442 (283–463) | 92 (92–141) | 449 (424–727) | 775 (655–1150) | 2.3, 11.3, 9.1 |
| 8 | 1 | 371 (343–387) | 2.4 (2.3–2.8) | 3.9 (3.8–4.9) | 5.3 (4.6–7.6) | 5.1, 9.4, 9.1 |
| 8 | 8 | 752 (631–1017) | 9.9 (7.1–11) | 19 (15–24) | 26 (22–35) | 7.6, 6.5, 7.8 |
| 8 | 32 | 782 (524–825) | 31 (28–48) | 105 (105–153) | 188 (183–258) | 9.3, 7.4, 9.8 |
| 8 | 64 | 655 (537–658) | 56 (55–68) | 331 (319–403) | 670 (630–779) | 12.4, 11.0, 13.8 |

Against the criterion (stop under 200 rows a second for one tenant, or over 100 ms at the 95th percentile with 8
callers): **not hit** in any run. The lowest for one tenant was 230 rows a second; the highest p95 with 8 callers
48 ms. §6.13 stands; its figures are these. **Not measured**: a run on the test database (`fsync` off) was
started and stopped, its figures say less than these.

### A0.2 Cold prompts at the recognizer (2026-12-24): figures; the batches of §6.7 do not work

`experiments/pseudonymization/a0/cold.py` against the image built by 16.1 (its `app` is that of this branch),
`--cpus 2 --memory 600m`, hardened, on the 4 cores that other agents were using. Every text is made from the
invented corpus. Texts over 20,000 characters cut at white space with 400 of overlap, batches sent one after the
other, two places towards the recognizer given to the tenants in turn; a second tenant sends one chat message a
second meanwhile. `timeout_ms` 120,000, the most of the contract: **with the default `request_timeout` of 10 s
every batch of these prompts would have timed out**. Three runs; median with lowest and highest; the load before
each run of the case. The recognizer was never killed.

**A chat message with nothing else:** 30 ms median, 46 ms at the 95th percentile (100 messages, load 2.5).

**Batches of 60,000 characters (§6.7 as designed):**

| Prompt | Time, s | Chars/s | Batches, s each | Retries at 20 s | Chat meanwhile, p95 ms | Load |
|---|---|---|---|---|---|---|
| prose 50,000 | 34.6 (34.4–37.1) | 1,444 (1,349–1,453) | 1, 34–37 | **never ends** | 245 (238–317) | 2.3, 2.3, 4.3 |
| JSON 50,000 | 47.8 (47.8–53.4) | 1,046 (936–1,046) | 1, 48–53 | **never ends** | 323 (319–371) | 2.3, 2.3, 4.7 |
| prose 200,000 | 155 (140–159) | 1,288 (1,257–1,429) | 4, 35–43 | **never ends** | 305 (260–308) | 2.3, 2.2, 4.8 |
| JSON 200,000 | 206 (195–280) | 970 (714–1,026) | 4, 29–76 | **never ends** | 360 (352–702) | 2.5, 2.9, 6.4 |

The retries are not run: they follow from the times of the batches (each attempt keeps the batches that ended and
asks the one in flight again). A batch longer than the bound is asked for ever.

**Batches of 6,000 characters** (not the design: measured to see what a smaller batch gives):

| Prompt | Time, s | Chars/s | Batches, s each | Retries at 20 s | Chat meanwhile, p95 ms | Load |
|---|---|---|---|---|---|---|
| prose 50,000 | 52.9 (50.8–53.1) | 945 (942–984) | 10, 2–9 | 2 (2–3) | 467 (414–515) | 2.5, 6.1, 9.0 |
| JSON 50,000 | 82.4 (47.3–85.1) | 607 (588–1,057) | 12, 2–13 | 4 (2–5) | 543 (315–660) | 3.9, 7.7, 7.8 |
| prose 200,000 | 213 (151–226) | 941 (884–1,322) | 40, 2–10 | 11 (8–13) | 485 (277–512) | 3.3, 10.9, 7.8 |
| JSON 200,000 | 300 (210–325) | 668 (615–953) | 50, 2–18 | 17 (12–21) | 764 (376–801) | 5.4, 8.5, 14.7 |

The times are higher than in the first table because the machine was busier (the first run of each case, at loads
of 2.5 to 5, gives the figures of the first table). Under load a batch of 6,000 characters of JSON still passed
10 s (18 s at most).

**Two cold calls of one tenant holding both places** (50,000 of prose each), what a chat message of another tenant
waits: with batches of 60,000 characters 67 to 81 s (one message in each of three runs, load 2.3 to 2.4); with
batches of 6,000 a p95 of 8.9 to 11.7 s (ten messages a run, load 0.4 to 2.4). With one cold call the second place
is free and the recognizer itself takes the parts in turn, hence the few hundred ms above.

**A conversation of 30 turns** (a system prompt of 4,000 characters; each turn 300 of the user and 800 of the
answer, both sent again with the history; loads 2.2 to 2.5):

| | 30 turns, s | Turn, median ms | Turn, p95 ms | Turn 30, ms | Characters asked |
|---|---|---|---|---|---|
| one process, cache | 21.3 (20.7–24.4) | 647 (620–744) | 747 (743–1,082) | 650 (601–964) | 36,200 |
| two in turn, cache | 40.9 (40.8–50.0) | 1,281 (1,247–1,562) | 2,542 (2,413–2,709) | 1,323 (1,240–1,710) | 71,300 |
| no cache | 394 (376–397) | 14,698 (13,846–15,383) | 23,085 (20,449–23,089) | 23,581 (20,595–23,581) | 607,500 |

So (O-7): without the cache turn 30 is already over the bound of 20 s; with two replicas taken in turn each pays
the history, twice the characters and twice the time of a turn.

**Not measured**: the vault and the rest of `Begin`; the cache of the product (here a set of hashes); two
recognizers; batches of other sizes than 60,000 and 6,000.

### A0.3 The SDKs on modified streams (2026-12-24): pass

The programs are `experiments/pseudonymization/a0/sdk` (their streams come from the restorers of X-5,
`x5/emit.go`). A local server answered the 38 recorded streams and streams made from them by hand, restored as
the design says (renumbering in `responses`), each as recorded (the control), restored, and restored with the
member of §6.12. Made by hand: the chat completions three times over (`n` of 3), without the usage chunk, and a
text of each protocol that ends on a `<`, so that the end of a text leaves in an added event. No provider was
called. SDKs, the pinned ones: Python `openai` 3.68.0 and `anthropic` 2.20.0; TypeScript `openai` 7.74.0 and
`@anthropic-ai/sdk` 1.20.0; Go `openai-go` 3.111.0. Each read every stream in two ways: event by event, and
with the helper that puts the whole answer together. 1,260 readings.

| SDK | Protocol | Text, restored and with the member | Member |
|---|---|---|---|
| Python | `messages` | right, 17 streams, both ways | read on the events, both ways |
| Python | `chat.completions` | right, 35 streams, both ways | read on the chunks, both ways |
| Python | `responses` | right, 12 streams, both ways | read event by event; **not seen through `responses.stream()`**, which builds the last event again: ignored |
| TypeScript | all three | right, both ways | read, both ways |
| Go | `chat.completions`, `responses` | right, both ways | read, both ways (`JSON.ExtraFields`) |

- **No SDK fails on the member, on the added events or on the renumbering**: the member stays in all three
  protocols; T-2051 stands.
- **The added chunk needs the envelope of the provider's chunks.** A variant with `choices` and the member alone
  made the accumulator of the Go SDK refuse it (the `id` differs) in all of its 35 streams, and the Python chat
  helper did not show the member. With `id`, `object`, `created` and `model` all is right (§6.12, corrected).
- **Not tried**: `messages` with the Go SDK of Anthropic, which `test/sdk` does not have.
