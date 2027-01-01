# Protected model calls

This page is for whoever writes a program that calls a model through the gateway with an account that has a
pseudonymization policy. From release v0.7. The order of the work is in the
[integration guide](pseudonymization-integration.md).

The gateway replaces personal values in the request with tokens such as `<NAME_1>`, sends that to the provider, and
puts the values back in the answer, streams included. Your program keeps calling the same URL with the same body. The
provider sees the tokens. **Pseudonymized data is still personal data**, and the gateway does not find everything: see
[what it does not protect from](pseudonymization.md#1-what-it-does-and-what-it-does-not-protect-from).

**Send a scope with every call:** the header `X-Pandokos-Scope`, an identifier of your own for the conversation or the
person it is about. A call of a protected account without it is refused with 400 `scope_required`, unless the policy
says `scope_required: false` ([section 2](#2-the-one-header-the-scope)).

## 1. Turn it on

The tenant's administrator writes a [policy](pseudonymization.md#14-policies) and binds your program's service account
to it, or makes it the default:

```sh
pandokos pseudonymization policy apply --tenant acme --file standard.yaml
pandokos pseudonymization account bind --tenant acme --policy standard intake-agent
```

An account without a policy, in a tenant without a default one, is served as before, byte for byte. Nothing in a
request turns protection on or off, apart from what the policy says below.

## 2. The one header: the scope

`X-Pandokos-Scope: contact-2041` names a [scope](pseudonymization.md#2-scopes). Inside a scope a value keeps its token
from call to call, which keeps a conversation consistent and the provider's prompt cache useful. It is 1 to 128
letters, digits, `.`, `_`, `:` and `-`, starting with a letter or a digit, and holds **no personal data**.

Two optional headers say the [language and the country](pseudonymization.md#language-and-country) of the texts of a
call: `X-Pandokos-Language: it` and `X-Pandokos-Country: IT`. Without them the tenant's settings apply. Pandokos reads
and removes them; they never reach the provider, also without a policy.

The header is **required**. A request without it is refused before anything is stored or sent. A policy turns the
requirement off with `scope_required: false`, for programs whose calls must store nothing: the tokens then live for one
call, and numbers follow the order in which values appear. Turning it off needs
[`weaken`](pseudonymization.md#14-policies). Even then `embeddings`, and any request that holds a reasoning block (a
`thinking` block or a `reasoning` item sent back), need a scope. An exempt account or model needs none.

## 3. One example for each protocol

The tokens below illustrate; the numbers depend on your text and your scope. All data is invented.

### `chat.completions`

```sh
curl -i https://pandokos.example.com/openai/v1/chat/completions \
  -H "Authorization: Bearer $PANDOKOS_KEY" -H "Content-Type: application/json" \
  -H "X-Pandokos-Scope: contact-2041" \
  -d '{"model": "MODEL", "messages": [{"role": "user",
       "content": "Sono Anna. Scrivetemi a anna@example.com."}]}'
```

The provider receives `"content": "Sono <NAME_1>. Scrivetemi a <EMAIL_1>."` and answers with tokens. You receive:

```text
HTTP/1.1 200 OK
X-Pandokos-Protection: protected

{... "choices": [{"message": {"role": "assistant",
  "content": "Certo Anna, scriveremo a anna@example.com."}}] ...}
```

In a stream the pieces arrive as usual, with values in them. A piece that ends in the middle of a token is held until
the token is complete, so a text can arrive a few characters later.

The same with the OpenAI Python SDK:

```python
client = OpenAI(base_url="https://pandokos.example.com/openai/v1", api_key=key, max_retries=6)
answer = client.chat.completions.create(
    model="MODEL",
    messages=[{"role": "user", "content": "Sono Anna. Scrivetemi a anna@example.com."}],
    extra_headers={"X-Pandokos-Scope": "contact-2041"},
)
```

`max_retries` is for [section 6](#6-long-texts-the-time-limit-and-retries).

### `responses`

```sh
curl https://pandokos.example.com/openai/v1/responses \
  -H "Authorization: Bearer $PANDOKOS_KEY" -H "Content-Type: application/json" \
  -H "X-Pandokos-Scope: contact-2041" \
  -d '{"model": "MODEL", "store": false,
       "instructions": "Rispondi a nome dello studio.",
       "input": "Richiamate Anna al 395 123 4567."}'
```

The provider receives `Richiamate <NAME_1> al <PHONE_1>.`; `output_text` comes back with the values. **Send the whole
conversation in `input` each time**: `previous_response_id` and `conversation` are refused, because the text would be
at the provider, where it cannot be protected. A `reasoning` item that you send back needs the scope header.

### `messages` (Anthropic)

```sh
curl https://pandokos.example.com/anthropic/v1/messages \
  -H "X-Api-Key: $PANDOKOS_KEY" -H "Anthropic-Version: 2023-06-01" -H "Content-Type: application/json" \
  -H "X-Pandokos-Scope: contact-2041" \
  -d '{"model": "MODEL", "max_tokens": 300,
       "messages": [{"role": "user", "content": "Prenota per Anna, telefono 395 123 4567."}]}'
```

The provider receives `Prenota per <NAME_1>, telefono <PHONE_1>.`. If the model calls a tool, you receive the values in
the arguments:

```json
{"type": "tool_use", "name": "book", "input": {"who": "Anna", "phone": "+39 395 123 4567"}}
```

A value comes back in the form the scope holds it: a phone can be normalised, as
[restoring](pseudonymization.md#5-restoring-normalized-or-exact) says. Without a scope it is restored as `normalized`,
with similar words off. A value found at one place of a request is replaced in every analysed text of it. In a stream the arguments of a tool arrive when
they are complete: until then you receive events with empty pieces.

### `embeddings` and `messages.count_tokens`

`embeddings` needs the scope header and an `input` of text. An `input` of token numbers is refused. The vectors are of
the text with tokens, so **embed queries and documents in the same scope**, or the same person will have two different
tokens. `count_tokens` counts what would be sent, tokens included.

## 4. What the gateway tells you

| Where | What |
|---|---|
| header `X-Pandokos-Protection` | `protected`, `exempt-model` or `exempt-account`; absent without a policy |
| header `X-Pandokos-Tokens-Not-Restored` | a whole answer with tokens that were left: `<NAME_7>, <PERSON_2>`, at most 16 |
| member `pandokos` in a stream | `"pandokos": {"tokens_not_restored": ["<NAME_7>"]}`, only when some were left |

The tenant's usage records say the same of each call: `protection` (`none`, `protected`, `exempt_account`,
`exempt_model`, `refused`), the counts `values_protected`, `tokens_restored` and `tokens_not_restored`, and
`restoration_audited` ([usage guide](usage.md)). The operator's [metrics](../reference/metrics.md) M100 to M108 count
the calls without naming a tenant.

A token is left when the model changed it or invented it, or wrote one of several words that names nobody. A changed
one is named also when it no longer has the shape of a token (`<name_5>`, `<NAME 5>`, `<NAME_2 PHONE_1>`), with what
the model wrote between its brackets, when that is at most 120 bytes with the brackets; a longer one is not seen as a
token. Both lists name each once, at most 16; past the first 256 distinct changed ones of a call, the count takes each
writing of a new one. The header leaves out, and still counts, one that holds anything but
printable ASCII or a comma; the stream member names it. What is between the brackets is text of the model: it goes to you and is
not logged, measured or stored. In a stream
the member is in `message_delta`, in `response.completed` (or `incomplete`, `failed`), and for `chat.completions` in an
added chunk with `"choices": []` just before `[DONE]`. The official SDKs of Python, TypeScript and Go read such
streams; the Python helper `responses.stream()` does not show the member (read the events). The Anthropic Go SDK was
not tried.

Name words that a model writes in one pair of brackets without their person (`<NAME_2 SURNAME_3>`) are restored too,
when the call issued every one of them ([the forms that are read](pseudonymization.md#restore)).

**A token without its brackets** (`SURNAME_3`) is restored too, in prose and in the arguments of a tool, when the call
issued it and it stands alone: not inside a longer word or number, nor in a token that the model altered
(`<NAME_2 PHONE_1>`), which
is left whole; after a `<` that starts such a token and is not closed, the words within 120 bytes are left too. If a
text of your request already holds `SURNAME_3` written so, as a placeholder of a form or a name in a program, that word
is yours and is left where the answer says it, with no report. Definitions of tools and schemas are not looked at for
this: do not name a field there as a token is written.

A value is written as JSON, with its escapes, where the whole text is a JSON document or the arguments of a tool. JSON
that stands inside prose, such as a fenced block, is restored as prose, so a value with a quote or a backslash can
break it: ask for a JSON answer or a tool call when you parse the result.

**Not restored, by design:**

- **reasoning** (`thinking`, `reasoning` items): you see tokens in it. It is sent back to the provider as it is;
- **positions** (citations, annotations, log probabilities): they are positions in the text with tokens;
- an error answer of the provider, which passes as it came and may quote tokens;
- a token without its brackets that a text of your request holds in the same form (see above).

## 5. Errors

Each is in the form of the API you call, with `X-Pandokos-Error`. Nothing was sent to the provider, except for
`restoration_failed`.

| Code | Status | Meaning | What to do |
|---|---|---|---|
| `scope_required` | 400 | the call has no scope: the policy asks for one unless it says `scope_required: false`; `embeddings` and reasoning blocks always | send it again with `X-Pandokos-Scope` |
| `invalid_request` | 400 | the scope name is not allowed, a language or country header is wrong or is not one the recognizer lists, or a header of these is given twice | fix the header |
| `content_not_protectable` | 422 | something cannot be protected ([section 7](#7-what-does-not-work)); a message may end `The member is messages[].name.` | change the request; retrying does not help |
| `protection_limit` | 413 | too much text, too many new values, or a full scope | [section 6](#6-long-texts-the-time-limit-and-retries); retrying does not help |
| `protection_unavailable` | 503, `Retry-After: 5` | the call cannot be protected now: time is up, the policy, the vault, the key service or the recognizer does not answer, or the policy [cannot be applied](pseudonymization.md#refusals-and-limits) | retry; if it repeats, the administrator reads the policy, which says why |
| `restoration_failed` | 502 | the answer cannot be restored or its audit row cannot be written; the provider was called and bills it | retry; if it repeats, tell the operator |

An error after a stream started arrives as an event of the API (`event: error`, or a `data:` object with `error`, and
then no `[DONE]`). What you already received is correct; the rest of the answer is lost.

## 6. Long texts, the time limit and retries

The figures of this section are the defaults; the operator can change them with the
`pseudonymization.gateway.*` keys of the [configuration](configuration.md).

**The time of a call is mostly the time of the text the gateway has not seen before**, spent by the recognizer. With
the measured kinds and a recognizer on 2 CPUs, a chat message of 85 characters took 34 to 56 ms, 1,500 characters of
prose 0.3 to 0.5 s, and 20,000 characters of prose 5 to 8.5 s, on the reference machine of 1.0; with every kind, 16 to 28.5 s on another machine. Text full of codes is
several times slower ([figures](recognizer.md#coverage-and-resources)).

- **The previous answer is new text.** It comes back to you with values, and you send it again in the history.
- **The history is remembered**, so a long conversation does not cost its length each turn. It is remembered by one
  process, for one hour at most: with `r` gateway replicas, a conversation pays its history once on each replica it
  reaches. A restart forgets it, and so does another recognizer.
- **One call has 20 seconds** to be protected. A longer first document is refused with `503 protection_unavailable`,
  **but what was done is kept: the retry goes on from there**, on the same replica. The OpenAI and Anthropic SDKs retry
  twice by default: raise `max_retries`, or send long documents in parts over several turns.

**`413 protection_limit`** means: more than 1,000,000 characters in one call, the names of participants included; more than 2,000 new values added to a
scope by one call (send a long document in parts; a call without a scope has no such bound); one very large text under a policy with many expressions (at 200
compiled instructions, about 180,000 characters; less with backslashes); or a scope that holds 10,000 entries, which
the administrator [retires](pseudonymization.md#8-retired-scopes) into a new one. A conversation that passed once is
never refused later for its history.

**How much to size.** Count the **new** characters that all your programs send in a second at the peak, with the
kinds your policies list, and measure with your own texts: the figures above are of one machine. More recognizers serve
more calls at once; they do not make one call faster.

## 7. What does not work

With a policy that refuses what it cannot read (`unreadable: refuse`, the default), these calls are refused:

| Client or request | Answer |
|---|---|
| `previous_response_id`, `conversation`, `item_reference`, an item with an `id` alone, a stored `prompt`, a thread continued at the provider | 422: the text is at the provider |
| `background: true` | 400, with or without a policy |
| images, audio, files, documents that are not text, a part or an item of a type the gateway does not know | 422; with `unreadable: allow` they pass **unprotected** |
| a reasoning block with no scope header, an encrypted one included | 400 `scope_required` |
| a reasoning block in a scope that was retired into another | 422 |
| a reasoning block with readable text that holds a known value, what an expression or a term finds, or a value a rule of the recognizer verified | 422 |
| `embeddings` without a scope, or with token numbers (whatever `unreadable` says) | 400, 422 |
| the `name` of a participant that holds a known value or name word, what an expression or a term finds, a verified value or, under a policy with `person`, a person ([what cannot be replaced](pseudonymization.md#participant-names-metadata-and-parts-that-are-never-changed)) | 422: a provider takes no token there |
| a whole JSON number, in a member that the gateway does not know, that holds a known value, what an expression or a term finds, or a verified value | 422: no token can stand in its place ([numbers](#numbers)) |
| `X-Pandokos-Metadata-*` with a known value, what an expression or a term finds, or a verified value | 422 |
| a JSON object with a member given twice, a body that is not UTF-8, or member names that are not lower-case letters, digits and `_` where the gateway does not know them | 422 |
| batches, files, audio, images, moderation, fine-tuning, assistants | not routed for anyone: 404 |

**Sent in clear, so write nothing personal there:** the definitions of tools and their schemas; `mcp_servers` and the
settings of connectors; the keys of `metadata` and of the definitions; the names of tools, of functions and of their members, in the definitions and in the history (they are not read, and a
term does not help); ids such as `tool_call_id`, `call_id`, `id`; the members that hold a word of the protocol, among them `country` and
`timezone` of a location; the `name` of a message of a tool or a function; the readable summary
of a reasoning item that also carries `encrypted_content`; **the name of a participant that the recognizer does not find**;
and a name not known yet inside a readable reasoning block.

### Numbers

A value written as a JSON number (`3951234567`, without quotes) is treated by where it stands:

| Where | What happens |
|---|---|
| the arguments, the input or the result of a tool | replaced, as a text is ([texts with JSON inside](pseudonymization.md#10-texts-with-json-inside)) |
| a member that the gateway does not know, also inside its arrays and objects: `chat_template_kwargs`, a member of your own in a message, an attribute of a file search result | searched and never changed: a known value, what an expression or a term finds, or a verified value refuses the call; any other number passes as you wrote it |
| a member that takes a text, such as `prompt_cache_key` | in `prompt_cache_key`, searched in the same way; in `user`, `metadata`, a message and the other places where a text is expected, refused as unreadable (searched, with `unreadable: allow`) |
| a parameter that the provider reads as a number: `max_tokens`, `temperature`, `seed`, an index, a score, a coordinate | **not searched** |
| a definition of a tool or a schema | **not searched** |

A whole number is searched by its digits, however it is written: `3951234567`, `-3951234567`, `3951234567.0` and
`3.951234567e9` are the same. A number with a fraction, such as `0.82312` or `3951234567.5`, is **not searched**, and
neither is one that an exponent makes longer than any identifier (more than 64 zeros added). A number that only looks
like a value refuses the call too: ten digits that start with 3, or `800000`, can look like a phone. Send it as a
string, which gets a token. An array of numbers in a member that the gateway does not know cannot be read: it is refused
under `unreadable: refuse`, and its numbers are searched under `allow`. Under `analyse: marked` these numbers are not
searched: like what you do not mark, they leave in clear.

**In the operator's traces:** a `tracestate` header that you send is exported with the spans of the call as you wrote
it, for every account. Put no personal data in it.

**The metadata of a call that ends early.** For an account with a policy, the usage record of a call that ends before
the gateway has protected it (no usable credential, a limit, a caller that leaves, a protection that fails or refuses)
keeps no `X-Pandokos-Metadata-*` entry: nobody has searched their values. `metadata_dropped` counts them; the response
header of the same name does not, when the answer was already on its way.

## 8. Protecting only what you mark

A policy with `analyse: marked` looks only at the parts you mark. Send a code of your own, chosen at random for each
call, in `X-Pandokos-Marker`, and write it around the parts:

```text
X-Pandokos-Scope: contact-4711
X-Pandokos-Marker: k7f3q9
"content": "Riassumi: <<pandokos:k7f3q9:protect>>Anna, anna@example.com<<pandokos:k7f3q9:end>>"
```

**Write the signs of a marker as they are, `<` and `>`, also inside the arguments, the input or the result of a tool.** Some
encoders of JSON write them as `\u003c` and `\u003e`. In a plain message that changes nothing; in a JSON document that a
call carries they stay so, and a marker is not read there. When a part that is not marked holds the start of a marker of
your code (`<<pandokos:k7f3q9:`) once its escapes are read, at any depth, the call is refused
(422 `content_not_protectable`) and nothing is sent.

**A marker works only in a text that a policy protects.** In a part that is searched and never changed it refuses the call in the
same way: readable reasoning, the name of a participant, a metadata header. In the description or the schema of a tool, and in
an identifier such as `tool_call_id`, it has no effect and is sent as it is: write nothing personal there, marked or not.
With a national kind in the policy, the values of the metadata headers need a country from `X-Pandokos-Country` or from
the tenant, also when every marker gives one.

| Language | How to write the JSON of a tool |
|---|---|
| Go | `json.Marshal` escapes the signs: use an encoder with `SetEscapeHTML(false)`, for the document of the tool and for the body that holds it |
| Python, JavaScript | nothing to do: `json.dumps` and `JSON.stringify` leave the signs as they are |

```go
var document bytes.Buffer
encoder := json.NewEncoder(&document)
encoder.SetEscapeHTML(false)
err := encoder.Encode(arguments)
```

A marker can also say the language and the country of its part, in `language` and `country` attributes after
`protect`: none, one or both, each once, in any order, each after exactly one space. Anything else is a malformed marker.

```text
<<pandokos:k7f3q9:protect language=it country=IT>>Anna, anna@example.com<<pandokos:k7f3q9:end>>
```

The part is read with them; the labels of its tokens stay those of the language of the call.

The markers are removed before the provider sees the text. **What you do not mark leaves in clear**, images and files
included, and its texts go in clear to the [export of the text](#10-the-export-of-the-text) too, when it is on. No marked part, no header, or a marker without its other one is refused (422).
A value that you marked in one place and not in another leaves in clear where it is not marked. Metadata headers and
names of participants are searched all the same, reasoning is neither searched nor refused, and it still needs a scope. A marker with another code is
ordinary text, so a user cannot write one into your prompt.

## 9. Exempt accounts and models

An administrator can exempt an account, or a model of a policy (`provider/name`, such as a model on your own server).
The call passes as without a policy and says `exempt-account` or `exempt-model`. A request that names another
model (`fallbacks`, `models`, a tool with a `model`) is refused for everybody, with or without a policy
([gateway guide](gateway.md#3-what-pandokos-changes-in-a-request)).

## 10. The export of the text

A tenant can have the text of its protected calls sent to a collector of its own, over OTLP/HTTP
([ADR 0106](../adr/0106-the-text-of-protected-calls-over-otlp.md)). It is off until turned on, in the settings of the
module ([how to set it](pseudonymization.md)).

**What the collector gets**, one span for each protected call that reached the provider:

- the span is named after the operation and the model; if you send `traceparent`, it joins your trace;
- the event `pandokos.request` holds, in `gen_ai.input.messages`, the texts as the provider got them, with their roles;
- the event `pandokos.response` holds, in `gen_ai.output.messages`, the texts as the model wrote them, with tokens,
  before any value is put back. `embeddings` has no answer text;
- the attribute `pandokos.export.truncated` says that the answer was over 1 MiB and is cut.

Never sent:

- reasoning, also as `reasoning`, `reasoning_content`, `reasoning_details` or `thinking_blocks` of an earlier answer;
- images, files and file names, and the title of a `document` block;
- in the history, what belongs to tool servers and to the provider's own tools: `mcp_*` blocks and items,
  `server_tool_use` and the results of server tools, the search, file search, code interpreter, image generation, tool
  search, program, video and `shell` items, `browser_state`, and citations and annotations;
- a part of a type, and a member of a request, that the gateway does not know.

The calls and results of the tools you run (`function`, `custom`, `tool_use` and `tool_result`, `computer`,
`apply_patch`) are sent. Tokens are not personal values, but the export is not free of them: what a
policy does not protect, and what you left unmarked, is there in clear, as the provider had it.

**What you can rely on.** The export never delays or fails a call. It is best effort: there is no retry, and a text
that cannot be queued or sent is lost and counted. A call with more than 2 MiB of text is not exported. One process
sends for all tenants, one at a time, so several collectors that do not answer slow the export for everybody. A change
of the settings holds within 30 seconds. The operator sees the count of calls exported and lost
(`pandokos.pseudonymization.export.calls` and `.dropped`) and the line `export of the text of calls failed`, with no
tenant, address or text.
