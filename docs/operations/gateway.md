# Gateway guide

The inference listener forwards requests of a provider's own API to that provider, on behalf of a
tenant, with the tenant's stored credential. This page says what a caller sends, what a call needs,
what Pandokos changes in a request, which errors it answers with, and how outbound connections are
controlled. It applies from sprint 3.1; sprint 3.2 adds two operations, streaming details, caller metadata and the usage record; sprint 3.3 adds the `anthropic` family and OpenAI-compatible providers; sprint 4.1 adds tokens of trusted issuers as a second credential; sprint 5.1 adds limits (step 7b); sprint 5.2 adds quotas and budgets to that step; release v0.7 adds the protection of personal data
(section 3a, and [protected model calls](protected-calls.md)).

The same listener also serves, when `credential-broker.call.enabled` is true, the calls through the connections of the
credential broker, under `/-/connections/`: no provider name starts with `-`, and nothing of this page applies to them
([connections guide](connections.md#10-calling-through-a-connection)).

## 1. Base URLs

The first path segment names a provider of the catalogue and the rest is the provider's own path.
The routes are `POST /{provider}/v1/chat/completions`, `/{provider}/v1/responses`,
`/{provider}/v1/embeddings`, `/{provider}/v1/messages` and `/{provider}/v1/messages/count_tokens`.
An SDK needs the base URL its own client appends the native path to:

| SDK | Family | Base URL |
|---|---|---|
| OpenAI Python, TypeScript and Go SDKs, provider `openai` | `openai` | `https://pandokos.example.com/openai/v1` |
| Anthropic Python and TypeScript SDKs, provider `anthropic` | `anthropic` | `https://pandokos.example.com/anthropic` |
| any OpenAI-compatible client, provider `acme` | `openai` | `https://pandokos.example.com/acme/v1` |

The Anthropic SDKs add `/v1/messages` themselves, so their base URL has no `/v1`. The key is a
Pandokos virtual key, sent in the header the SDK uses for the provider's own key:
`Authorization: Bearer <key>` for the `openai` family; for the `anthropic` family either
`Authorization: Bearer <key>` (what the current Anthropic SDKs send) or `X-Api-Key: <key>` (`curl`
examples and older SDKs). When both are present they must carry the same value, otherwise the answer
is `unauthenticated`. Spaces around the value are ignored.

The credential is a virtual key, or a signed token of a trusted issuer ([tokens guide](tokens.md)):
a value that starts with `pdk_` is a key, any other value of the shape of a JWT is a token, and the
two are accepted in whichever of these headers the family reads. An Anthropic SDK that sends its
`api_key` as `X-Api-Key` or its `auth_token` as a bearer works with either.

A provider that speaks the `openai` wire needs no code: see the [providers guide](providers.md).

Supported operations of the `openai` family, each a `POST` to the provider's own path:

| Operation | Path | Streams |
|---|---|---|
| `chat.completions` | `/<provider>/v1/chat/completions` | when the body has `stream: true` |
| `responses` | `/<provider>/v1/responses` | when the body has `stream: true` |
| `embeddings` | `/<provider>/v1/embeddings` | never |

Supported operations of the `anthropic` family:

| Operation | Path | Streams |
|---|---|---|
| `messages` | `/<provider>/v1/messages` | when the last top-level `stream` member is `true` |
| `messages.count_tokens` | `/<provider>/v1/messages/count_tokens` | never |

`messages.count_tokens` consumes no tokens: it is forwarded and recorded without usage and without cost.

A `responses` request that asks for background processing (`"background": true`) is refused with
`invalid_request`: the provider would answer without usage and the result would be fetched from a path
that is not served. A `responses` body must name `model`; a stored prompt that names the model at the
provider is refused for the same reason (the model check needs it).

Anything else answers 404 `endpoint_not_supported`: an unknown, disabled or reserved provider name, a
provider whose API family has no adapter, a path or method that is not on the list. These cases are
indistinguishable on purpose. Which provider names are served can be learned without a key.

## 2. What a call needs

- A virtual key, or a token of a trusted issuer, in the native header of the family. Without one, or
  with a credential that cannot be verified, the answer is `unauthenticated`, the same for every
  cause (and for a token, the same as for an unknown key).
- Both permissions, `model:invoke` and `credential:use`, on the key's own tenant. Both are decided
  before the body is read. A key whose scopes leave only `model:invoke` authenticates and is refused
  with `forbidden`: it cannot call a model and cannot learn which models it would be allowed.
  The built-in roles `inference` and `tenant-admin` hold both.
- A model that the tenant may use, named as in the catalogue (`model_not_allowed` otherwise).
- A credential of the tenant for the provider. If the key is pinned to a credential of this
  provider, that credential is used; otherwise the tenant's default credential for the provider.
  Nothing else is tried. No credential, or one that is disabled or revoked, is `no_credential`. So is one that was
  entered for another address than the provider's endpoint has now: nothing is sent, and the credential has to be
  replaced ([catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider)).

## 3. What Pandokos changes in a request

The outbound request is built from an empty header. Only these headers of the caller are
forwarded for the `openai` family: `Accept`, `Content-Type`, `User-Agent`, `OpenAI-Organization`,
`OpenAI-Project`, `OpenAI-Beta`. A header named in `Connection` is dropped even when listed.

Dropped, and never reaching the provider: `Authorization` (replaced by the tenant's credential),
`Cookie`, `X-Api-Key`, `Proxy-Authorization`, `Forwarded`, `X-Forwarded-*`, `Accept-Encoding`
(compression is not requested, so that usage can be read), `Idempotency-Key` (the outbound request
is never replayed by the transport), `X-Stainless-*`, `Traceparent`, `Tracestate`, and every
hop-by-hop header (`Connection`, `Keep-Alive`, `Proxy-Connection`, `Te`, `Trailer`,
`Transfer-Encoding`, `Upgrade`), and every trailer that the caller sends after the body. `Host` is the endpoint's host; the URL is the endpoint's base URL plus
the native path, without the caller's query.

For the `anthropic` family the forwarded headers are `Accept`, `Content-Type`, `User-Agent`,
`Anthropic-Version` and `Anthropic-Beta`. Both are forwarded as the caller sent them and Pandokos never
adds `Anthropic-Version`: a request without it gets the provider's own 400, unchanged. The caller's
`Authorization` and `X-Api-Key` are never forwarded; the provider receives the tenant's credential as
`X-Api-Key`. `X-Stainless-*` and `Anthropic-Dangerous-Direct-Browser-Access` are dropped.

Changes to the body:

1. For streaming `chat.completions` requests of the `openai` family the option that makes the provider
   send usage in the stream is added ([ADR 0024](../adr/0024-openai-stream-usage-option.md)), unless the
   provider's `stream_usage_option` is `omit` ([ADR 0042](../adr/0042-openai-compatible-providers-and-stream-usage-option.md);
   the stream is then read in observe mode and its usage is estimated when the server reports none).
   Every other byte is forwarded as received. The `anthropic` family needs no option: the provider
   reports usage in every stream. The `responses` and `embeddings` operations need no option: the provider
   always reports usage there.
2. When the model's upstream identifier differs from its public name, the value of `model` is
   replaced by the upstream identifier. The response is not rewritten: the provider's `model` member
   shows the upstream identifier.

The body must be one JSON object with exactly one top-level string member `model`. Duplicates are
refused (`invalid_request`), because parsers disagree on which occurrence counts. So are members that
differ only in case from a member the gateway reads (`Model` beside `model`, `Stream`, `STREAM_OPTIONS`
and the others it reads, in the object where it reads them): a provider that matches names without regard
to case would read the member the gateway did not look at. Case is ignored in three ways at once
(Unicode simple folding, upper casing and lower casing), so letters such as the dotless `ı`, the
dotted `İ`, the long `ſ` and the Kelvin sign `K` count as the ASCII letter they stand for. The refusal is the same `invalid_request`; the
operator's log has `invalid_reason: member_case` and never the name or the value (section 10). The body
is not rewritten to repair it: the caller removes the extra member.

**A request cannot name another model.** The model of `model` is the one that is checked against the tenant's
and the key's access, limited, budgeted and priced, so a body that lets another model answer is refused with
`invalid_request`, before the model check, the limits and the credential. The members, by family:

| Family | Operations | Member | Named in the refusal |
|---|---|---|---|
| `anthropic` | messages and token counting | a tool of `tools` with a member `model` (such as the advisor tool) | `tools[].model` |
| `anthropic` | messages and token counting, when a value of `Anthropic-Beta` starts with `inline-tools-` or `compact-` | a tool with a `model` defined inside `messages` or `system`: what `tool` or `definition` holds, or an element of an array there, in a block of any type and at any depth | `messages[].content[].tool.definition.model`, wherever it was found |
| both | all | top-level `models`, `fallbacks`, `preset`, `context_window_fallbacks`, `context_window_fallback_dict`, `content_policy_fallbacks`, `user_config` | the member |
| both | all | inside an object or a list: `router_settings_override.fallbacks`, `router_settings_override.context_window_fallbacks`, `router_settings_override.content_policy_fallbacks`, `providerOptions.gateway.models`, `plugins[].model`, `plugins[].analysis_models`, `extra_body.model`, `extra_body.models`, `extra_body.fallbacks` | the path |
| `openai` | all three | a tool of `tools[]`, `tool_choice.tools[]` or `tool_choice.allowed_tools.tools[]` whose `type` is not `function` or `custom`, with a `model`, with a `model` or `analysis_models` in its `parameters` (such as `openrouter:advisor`, `openrouter:subagent`, `openrouter:fusion`), or with a `model` in its `svg` (`image_generation`, whose own `model` is accepted); also when it is one of the `tools` of such a tool | the place of the tool, then `.model`, `.parameters.model`, `.parameters.analysis_models` or `.svg.model`, such as `tools[].model` |
| `openai` | responses | the same, for a tool of an item of `input`: `input[].tools[]`, `input[].tools.add[].definition`, `input[].tools.replace[].definition` | the same, such as `input[].tools[].model` |

A member whose value is `null` means "not set" and is forwarded. Every occurrence of a member is checked, and
case is ignored as above. Nothing else is looked at: a member `model` in the schema or the examples of a tool, in what a function or a custom tool holds, in
the input of a tool call, in the tools that a tool server listed or in a `fallback` block of `messages` is content. The message ends with the member, for example
`The member is fallbacks.`; the log has `invalid_reason: other_model`. No setting turns the refusal off: send
the request without the member, and, to fall back to another model, send a second call that names it.

Other members the gateway does not read are not looked at.

The provider sees the tenant's credential, the allow-listed headers and the body. It never sees the
virtual key, the caller's other headers, the caller metadata, the caller's address or the tenant's
identity (PRV-02; see [data flows](../reference/data-flows.md)). The one exception to the rule on
`Traceparent`: with `telemetry.traces.propagate` on, Pandokos sets it itself from its own span, with the
trace ID of the caller when the caller began the trace ([telemetry guide](telemetry.md#5-propagation)). `Tracestate` is
never sent.

Response headers pass through an allow-list per family; status and body pass unchanged, apart from the restored answers of
protected calls (section 3a) and from the tenant's credential, which an answer never gives back.

| Family | Passed response headers |
|---|---|
| `openai` | `Content-Type`, `Content-Length`, `Retry-After`, `X-Request-Id`, `X-Ratelimit-*`, `Openai-*` |
| `anthropic` | `Content-Type`, `Content-Length`, `Retry-After`, `Request-Id`, `X-Should-Retry`, `Anthropic-*` |

**An answer that repeats the credential.** Some providers write the key they were sent in an error. A header of the list
whose name or value holds the credential of the call is dropped, and each occurrence in the body is replaced with as
many asterisks, so that no length changes; this holds for every status, for streams and for both families. A stream is
not delayed: only bytes at the end of a read that may begin the credential wait for the next ones. The credential is
looked for as it was sent. Not recognised are:

- the credential in another encoding, such as base64, percent-encoding or the escapes of JSON;
- the credential inside a compressed answer: Pandokos asks for no compression, so a provider that compresses does so
  unasked;
- the credential in parts, with other bytes between them, such as the text of a model divided between two events of a
  stream.

The provider's request ID (`X-Request-Id` for `openai`, `Request-Id` for `anthropic`) is logged as
`upstream_request_id`.

3. For an account with a pseudonymization policy the personal values in the texts are replaced with tokens
   (section 3a).

## 3a. Protected calls

A service account with a policy of the `pseudonymization` module ([protected model calls](protected-calls.md)) has its
call protected. An account without one is served exactly as above, byte for byte.

**Where the step is.** After the limits and the credential, before the forward. A caller over its limits costs no
detection, and the reservation is taken on the bytes the caller sent; the settlement uses the provider's figures, which
are of the protected body. A refusal forwards nothing, and a call that needs protection and cannot have it is never
forwarded in clear.

| Operation | Request | Answer |
|---|---|---|
| `chat.completions`, `responses`, `messages` | protected | restored, whole or streamed |
| `embeddings` | protected; needs a scope | numbers, passed |
| `messages.count_tokens` | protected | a count, passed |

| Header | Direction | Meaning |
|---|---|---|
| `X-Pandokos-Scope` | request | the scope of the tokens; never forwarded, logged or recorded |
| `X-Pandokos-Marker` | request | the code of the marked parts, for a policy with `analyse: marked`; never forwarded |
| `X-Pandokos-Language`, `X-Pandokos-Country` | request | the [language and country](pseudonymization.md#language-and-country) of the texts; never forwarded |
| `X-Pandokos-Protection` | answer | `protected`, `exempt-model`, `exempt-account`; absent without a policy |
| `X-Pandokos-Tokens-Not-Restored` | answer, not a stream | at most 16 tokens that were left; a stream says it in the member `pandokos` |

**Restored answers** are the only answers whose body changes: a JSON answer with status 200 is read whole (at most
16 MiB) and written with a new `Content-Length`; a stream is restored event by event, changing only the pieces of text,
with events bounded at 16 MiB and the arguments of tools held until complete (at most 1 MiB a call). Prose is held for
one token at most (120 characters). Other answers pass as they came. Reasoning is never restored, and positions that a
provider reports are of the text with tokens. A compressed answer of the provider cannot be restored.

**Bounds of one call:** 20 s to protect it, 1,000,000 analysed characters (names of participants included), 2,000 new values added to a scope (no
bound without one), 10,000 entries in a scope; the first three are the `pseudonymization.gateway.*` keys. The time of new text is the recognizer's: see
[long texts](protected-calls.md#6-long-texts-the-time-limit-and-retries).

## 3b. What the provider does on the caller's word

Pandokos checks, limits and prices the model of `model`, and refuses the members that name another one
(section 3). Nothing else of the body is checked. The following is forwarded as sent, and is the scope of this
release.

| What | Members | What it means for you |
|---|---|---|
| **Another model**: refused | `tools[].model`, `messages[].content[].tool.definition.model` (`anthropic`); `tools[].model`, `tools[].parameters.model`, `tools[].parameters.analysis_models`, `tools[].svg.model` of a tool of `tools[]` that is not a function or a custom one (the `model` of an image tool is accepted), also at `tool_choice.tools[]`, `tool_choice.allowed_tools.tools[]`, `input[].tools[]`, `input[].tools.add[].definition` and `input[].tools.replace[].definition` (`openai`); `models`, `fallbacks`, `preset`, `context_window_fallbacks`, `context_window_fallback_dict`, `content_policy_fallbacks`, `user_config`, `router_settings_override.fallbacks`, `router_settings_override.context_window_fallbacks`, `router_settings_override.content_policy_fallbacks`, `providerOptions.gateway.models`, `plugins[].model`, `plugins[].analysis_models`, `extra_body.model`, `extra_body.models`, `extra_body.fallbacks` (both) | section 3 |
| **Another price for the same model**: forwarded | `speed`, `service_tier`, `inference_geo` (`anthropic`); `service_tier` (`openai`) | the call is priced, and counted by a budget, at the standard rate ([catalogue guide](catalogue.md#9-limits)) |
| **Tools that the provider runs**: forwarded | `anthropic`: web search and fetch, code execution and `container`, computer and browser tools, memory, `mcp_servers` and MCP toolsets. `openai`: web search, file search, code interpreter, image generation (with its own image model, named or not), shell, MCP, computer use, and the tools of a router that name no model | they reach the network from the provider, not through Pandokos. What the provider charges for them (searches, containers, images, tool servers) is in no cost and no budget of Pandokos; `web_search_requests` is kept in `other_units`, unpriced |
| **State that the provider holds**: forwarded | `previous_response_id`, `conversation`, `thread`, a container or a file by identifier | the state belongs to the provider credential: tenants that share a credential share it |

`moderation.model` of the `openai` family names a model that scores and does not answer, and the model of an image tool
(`image_generation`, `openrouter:image_generation`) makes images; both are forwarded. The `svg.model` of an image tool is refused: it names a
language model that writes the file. Without it the provider chooses who writes an SVG, the model of the call or a default of its own, and the
request does not say which. An `svg` inside the `parameters` of a router's image tool is not read. A tool of a router that names no model runs on
what the router chooses: its default, the model of the call or, for `openrouter:advisor`, the one that the answering model asks for.
The request does not say which, so there is nothing to refuse; the control is at the router.

The control for what is forwarded is at the provider (the settings and the spend limit of the workspace or
project) and in who owns the credential.

The members were read on 2026-12-25 in the request references and guides of the providers, and the request references of
the two providers again on 2027-01-01:
[Messages API](https://platform.claude.com/docs/en/api/beta/messages/create),
[server-side fallback](https://platform.claude.com/docs/en/build-with-claude/refusals-and-fallback/server-side-fallback/requests),
[advisor tool](https://platform.claude.com/docs/en/agents-and-tools/tool-use/advisor-tool),
[Responses API](https://developers.openai.com/api/reference/resources/responses/methods/create),
[Chat Completions API](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create),
[model fallbacks of a router](https://openrouter.ai/docs/guides/routing/model-fallbacks).

The members of the routers and proxies that serve the two families, and the places where a tool can be defined inside
`messages`, were read on 2026-12-26:

| Reference | Members |
|---|---|
| [Tools defined in a message](https://platform.claude.com/docs/en/build-with-claude/mid-conversation-system-messages) and the [Messages API](https://platform.claude.com/docs/en/api/beta/messages/create) | `tool.definition` of a `tool_addition` block, in `messages[].content` and in `tool_changes` of a `compaction` block |
| OpenRouter: [model fallbacks](https://openrouter.ai/docs/guides/routing/model-fallbacks), [presets](https://openrouter.ai/docs/guides/features/presets), [API description](https://openrouter.ai/openapi.json) | `models`, `preset`; `models` and `fallbacks` in its Messages API too |
| OpenRouter tools: [advisor](https://openrouter.ai/docs/guides/features/server-tools/advisor), [subagent](https://openrouter.ai/docs/guides/features/server-tools/subagent), [fusion](https://openrouter.ai/docs/guides/features/server-tools/fusion), [fusion router](https://openrouter.ai/docs/guides/routing/routers/fusion-router) | `model` and `analysis_models` in the `parameters` of a tool of `tools` or of `input[].tools`, and in an entry of `plugins`. In its Messages API the advisor is a tool with a `model` |
| LiteLLM: [client-side fallbacks](https://docs.litellm.ai/docs/proxy/client_side_fallbacks), [models of the caller](https://docs.litellm.ai/docs/proxy/clientside_auth), [input parameters](https://docs.litellm.ai/docs/completion/input) | `fallbacks`, `user_config`, `context_window_fallback_dict` |
| LiteLLM: source of the proxy at commit `0525817` ([route_llm_request.py](https://github.com/BerriAI/litellm/blob/052581721e3d2b08cf530c594a4ebdc43927bc77/litellm/proxy/route_llm_request.py), [auth_utils.py](https://github.com/BerriAI/litellm/blob/052581721e3d2b08cf530c594a4ebdc43927bc77/litellm/proxy/auth/auth_utils.py)) | `context_window_fallbacks`, `content_policy_fallbacks`, `router_settings_override`, `extra_body` |
| Vercel AI Gateway: [model fallbacks](https://vercel.com/docs/ai-gateway/models-and-providers/model-fallbacks), [provider options](https://vercel.com/docs/ai-gateway/models-and-providers/provider-options) | `providerOptions.gateway.models`, in its Messages API too |

`provider` and `route` of OpenRouter choose among the providers of the models that are named, so they are forwarded;
so are the other settings of its `plugins`, which act only when `model` names the router. One list serves both families: a member that a
reference gives for one of them only is refused in the other too. Portkey and Requesty take their
fallbacks from a header or from a policy that is named in `model`, not from a member of the body. A policy, a preset or a list of
models that `model` itself names is what the catalogue entry of that model means: price and allow it as such.

## 4. Errors

| Code | Status | Raised when |
|---|---|---|
| `unauthenticated` | 401 | the key or token is missing, malformed, unknown, expired, revoked, wrong, or refused by one of the checks of the [tokens guide](tokens.md) |
| `tenant_suspended` | 403 | the tenant is not active |
| `forbidden` | 403 | the key lacks `model:invoke` or `credential:use`, or the credential cannot be used |
| `model_not_allowed` | 403 | the model is not available to this tenant |
| `endpoint_not_supported` | 404 | the provider or operation is not served |
| `no_credential` | 409 | the tenant has no usable credential for the provider: none, one that is disabled or revoked, or one entered for another address than the provider has now, which the message says |
| `invalid_request` | 400 | the body is not one JSON object with one string member `model`, a `responses` request asks for background processing, the body names another model (section 3), or the scope name of a protected call, or a language or country header, is not allowed |
| `request_timeout` | 408 | the body was not received within `limits.request_body_read_timeout` |
| `request_too_large` | 413 | the body is over `limits.max_request_body_bytes` |
| `upstream_unreachable` | 502 | the provider could not be reached, the egress guard refused the connection, or the provider answered with a redirect |
| `upstream_timeout` | 504 | the provider did not answer headers within `limits.max_request_duration` |
| `unavailable` | 503 | the catalogue, the key or the credential could not be verified, the keys of a token's issuer could not be obtained (the answer carries `Retry-After: 5`, as it does whenever authentication is unavailable, the database included), the limit rules of the tenant could not be read and none are cached (the answer carries `Retry-After: 5`; the log line has `limit rules unavailable`), or the usage ledger buffer is full (the log line has `ledger: full`; no usage record is written for that request) |
| `rate_limited` | 429 | a limit of Pandokos was reached (requests or tokens per minute, or requests in flight); the answer carries `Retry-After` and the `X-Pandokos-Limit*` headers ([limits guide](limits.md)). The usage record has outcome `rejected_limit`. Also, with `Retry-After: 5`, no `X-Pandokos-Limit*` header and no usage record: the requests of the tenant hold its share of the usage ledger buffer (step 3a below; the log line has `ledger: tenant_share`) |
| `quota_exceeded` | 429 | a quota or budget of Pandokos was reached (requests, tokens or cost per day or month); the answer carries `Retry-After`, the `X-Pandokos-Limit*` headers, `X-Pandokos-Limit-Scope` and `X-Pandokos-Limit-Level`, and for a budget `X-Pandokos-Limit-Currency`. The usage record has outcome `rejected_limit` |
| `no_price` | 409 | a budget applies to the call and the model has no price the budget can be measured with (`limits.on_unknown_price` is `refuse`); there is no `Retry-After`, waiting does not help. The usage record has outcome `rejected_limit` |
| `scope_required` | 400 | the account's pseudonymization policy (by default), or the operation, requires a scope and the header `X-Pandokos-Scope` is absent |
| `content_not_protectable` | 422 | a call to be protected holds a part that cannot be read or text that the provider holds, or its marked parts are absent or half marked |
| `protection_limit` | 413 | a call to be protected holds more text, adds more new values or needs a fuller scope than protection allows |
| `protection_unavailable` | 503 | the call cannot be protected now: the policy, the vault, the key service or the recognizer does not answer, the policy cannot be applied, or the time is up (the answer carries `Retry-After: 5`) |
| `restoration_failed` | 502 | the answer cannot be restored, or its restoration cannot be recorded |
| `internal` | 500 | an unexpected failure |

Anthropic error types. On an `anthropic` route the body is `{"type":"error","error":{"type":<type>,"message":"Pandokos: ..."}}`
and `type` is the provider's type for the status:

| Code | Anthropic `error.type` |
|---|---|
| `invalid_request`, `no_credential`, `no_price`, `scope_required`, `content_not_protectable` | `invalid_request_error` |
| `unauthenticated` | `authentication_error` |
| `forbidden`, `tenant_suspended`, `model_not_allowed` | `permission_error` |
| `endpoint_not_supported` | `not_found_error` |
| `request_timeout`, `upstream_timeout` | `timeout_error` |
| `request_too_large`, `protection_limit` | `request_too_large` |
| `internal`, `upstream_unreachable`, `unavailable`, `protection_unavailable`, `restoration_failed` | `api_error` |
| `rate_limited`, `quota_exceeded` | `rate_limit_error` |

Every Pandokos error carries the headers `X-Pandokos-Error` (the code) and `X-Pandokos-Request-Id`,
and a body in the family's shape:

```json
{"error":{"message":"Pandokos: no usable provider credential for this provider.","type":"pandokos_error","param":null,"code":"no_credential"}}
```

A response with `X-Pandokos-Error` comes from Pandokos. A provider's error passes unchanged and never
carries that header. The message of `invalid_request` is:

> Pandokos: the request is not accepted: its body must be a JSON object with one string member "model" and must not ask for background processing or let another model answer, and each header must have a value that is accepted.

A refusal of a member that names another model adds `The member is <member>.`, with the member as section 3
writes it. Messages are constants; none holds a model name, a provider name, an address or
the text of an underlying error.

A request that reaches no family (an unknown, disabled or malformed provider, or a refusal while the
catalogue is away) gets the shape of the first family, in name order, that recognizes it: `anthropic`
recognizes the paths of its operations and any request that carries `Anthropic-Version`, `openai`
recognizes the paths of its operations; otherwise the `openai` shape is used. Only the body shape
depends on this: the status, the code and the message do not, so a caller still cannot tell an
unknown provider from an unsupported path ([ADR 0041](../adr/0041-anthropic-api-family.md)).

SDKs retry 408, 409 and 429 by default. `request_timeout` and `no_credential` can therefore be retried
by the client; the second one will keep failing until a credential exists, or until it is replaced for the address of now. A `rate_limited` answer
is retried after the time in `Retry-After`; a request whose estimate is larger than the limit itself
keeps failing ([limits guide](limits.md)).

## 4a. Streaming

A stream of a call that is not protected is forwarded as the provider sends it (a protected one is
restored, section 3a): each read from the provider is written to the caller
and flushed before the next read, with no timer or buffer of Pandokos's in between. Two modes:

- **Observe**: the caller asked for usage itself, or the operation is `responses`. The caller gets
  exactly the bytes the provider sent, in the same writes. Pandokos reads a copy for usage.
- **Strip**: a `chat.completions` stream whose usage option Pandokos added. Every complete event is
  forwarded as soon as its terminating blank line arrives, except the usage-only event, which is
  removed. In this mode events are forwarded whole, not byte by byte. **The one observable
  difference** ([ADR 0024](../adr/0024-openai-stream-usage-option.md)): the provider also puts
  `"usage":null` in every other chunk when the option is on, and that member is left in place.

- **Anthropic streams** of calls that are not protected are always observed, never changed: the caller gets the provider's bytes in
  the same writes. The reader takes the input side from the `message_start` event and, from each
  `message_delta`, the cumulative output; events are read by the `type` of their data, whatever the
  `event:` line says. A stream that ends after `message_start` is recorded with the provider's input
  and an estimated output, which is why a record can have a different source for each side
  (`usage_output_source`, section 10; [usage guide](usage.md)). An `error` event inside a 200 stream
  changes nothing.

If the usage reader fails (an event over its bound, a malformed answer, an internal error) it is
abandoned: the rest of the stream is forwarded unchanged, the usage of the request is estimated from what
was read before that point, and `usage reader failed` is logged without data. What follows, and a usage that the provider reports
at the end, is not counted, neither in the record nor in the limits. In strip mode the bytes of an incomplete event it held
are lost.

**A caller that goes away** ends the call at the provider. What was used until then is recorded and counts toward the
limits: from the stream what was seen of it, and before the first header of any answer an estimate, which for an answer
that is not streamed holds all of the reserved output, until the provider ends it. A client whose own timeout is shorter than the provider's
answer pays that for each attempt; streaming avoids it. What the provider made of a stream and had not sent, hidden
reasoning among it, or makes after the close, is in no record; the bound for a caller who leaves streams on purpose is
a limit on requests ([limits guide](limits.md#7-how-a-request-ends)).

**`ttfb_ms`** is the time from the start of the request to the first byte of the provider's response
body, for streams and plain answers alike; it is absent when no body byte arrived.

## 4b. Caller metadata and the usage record

Headers named `X-Pandokos-Metadata-<key>` label a request. After authentication, at most eight short
ASCII entries are read and stored in the usage record, never forwarded; entries outside the bounds
are dropped and their number is returned in the response header `X-Pandokos-Metadata-Dropped` when not
zero. The bounds and the warning about personal data are in the [usage guide](usage.md), which also
describes the usage record every authenticated request leaves.

## 5. Limits

| Limit | Key (default) | When exceeded |
|---|---|---|
| Request headers | `listeners.inference.max_header_bytes` (65536), `read_header_timeout` (10 s) | 431 or closed connection |
| Number of header values | 500 (the default of Go 1.27's `net/http`; not configurable) | 431 |
| Request body size | `limits.max_request_body_bytes` (10485760) | 413 `request_too_large` |
| Restored answer of a protected call | fixed, 16 MiB (an answer, or one event of a stream); 1 MiB of held tool arguments | `restoration_failed` |
| Request body time | `limits.request_body_read_timeout` (30 s) | 408 `request_timeout` |
| Connect and TLS handshake | `upstream.connect_timeout` (10 s) | 502 `upstream_unreachable` |
| Whole forwarded request, stream included | `limits.max_request_duration` (10 m) | 504 before the provider's headers; the response is cut after |
| Provider response headers | 262144 bytes | 502 `upstream_unreachable` |

A request with more than 500 header values is answered `431 Request Header Fields Too Large` by
Go's `net/http` before Pandokos sees it (Go 1.27 limits a request to 500 header values by default).
Such an answer has no Pandokos error shape, no `X-Pandokos-Error` header and no usage record.

On shutdown readiness goes down, in-flight requests continue for `shutdown.drain_timeout`, and a
request that has not been forwarded by then is not forwarded. The usage records are then written
under `ledger.shutdown_flush_timeout` ([usage guide](usage.md)).

When the ledger buffer (`ledger.buffer_size`) is full, the instance answers 503 `unavailable` to new
authenticated requests and `/readyz` fails with the check `ledger`, until the slots in use fall to half
of the buffer.

One tenant holds at most nine tenths of the buffer of an instance, 9 000 slots by default: the last tenth is
for the other tenants, so that slow calls of one leave them places. A request of a tenant that holds its share
is answered 429 `rate_limited` with `Retry-After: 5`, before its body is read. The answer is the tenant's
alone: the others are served, the instance stays ready, and a proxy that counts 5xx answers does not take
the instance for a broken one. The share is the same whether the others ask or not, because a slot cannot be taken back from a
request in flight. To let one tenant have more requests in flight, raise `ledger.buffer_size`; to let it have fewer,
give it a limit on `concurrent_requests` ([limits guide](limits.md)).

### Step 7b: limits

After the model check and before the credential is opened, the request is reserved against every
limit that applies to its key, service account and tenant, in one atomic step: the rates, the
concurrency and the quotas and budgets of the day and month in the zone `limits.time_zone`. The
estimate carries the provider, the model and the start time of the request, so rules scoped to a
provider or model apply and the request is counted in the period it started in. A refusal ends the
request there: no credential is opened and no provider is reached. The refusals are 429
`rate_limited`, 429 `quota_exceeded`, 409 `no_price` (a budget applies and the model has no price
it can measure, with `limits.on_unknown_price` `refuse`) and 503 `unavailable` (the rules or the
counters cannot be verified, with `limits.on_store_failure` `refuse`). With no rule for the caller
the step does nothing.

The request **counts** (as a request, with the tokens and cost of its usage record) once its
credential has been opened, the same rule the ledger applies: its usage record carries a credential
ID. When it finishes the reservation is settled with the figures of that record, or released if the
credential was never opened. The estimate, the guarantees, the 429 and the headers are in the
[limits guide](limits.md).

## 6. Outbound connections

Every outbound connection of the server (provider calls, credential validation, price download) is
made by one component, with two classes of endpoint:

- **public** endpoints (`private` false): `https` only, public addresses only;
- **private** endpoints (`private` true): `https` or `http`, public or private addresses. Mark an
  endpoint private when the provider lives on your network, such as a self-hosted server.

The class of the address is checked when connecting, after name resolution, on the address about to
be used, so a name that resolves somewhere else later is refused. Forbidden addresses are refused
for both classes, so a private endpoint, a private webhook host or a private token source cannot be put
on one, and no setting opens them. A service that you run needs a routable or a loopback address.

| Class | Addresses |
|---|---|
| forbidden | `0.0.0.0/8`, `::`, `224.0.0.0/4`, `ff00::/8`, `240.0.0.0/4`; every link-local address, `169.254.0.0/16` and `fe80::/10`, where clouds serve metadata and credentials (`169.254.169.254`, `169.254.170.2` and others); the instance and pod credential addresses outside those ranges: `100.100.100.200` (Alibaba Cloud), `fd00:ec2::254` (Amazon, IPv6), `fd00:ec2::23` (the Amazon EKS Pod Identity agent) and `fd20:ce::254` (Google Compute Engine, IPv6); `168.63.129.16` (the platform address of Microsoft Azure); the deprecated IPv4-compatible `::/96` and IPv4-translated `::ffff:0:0:0/96` ranges (`::1` stays loopback) |
| private | `127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`, `fec0::/10`, `192.0.0.0/24`, `198.18.0.0/15`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`, `2001::/32`, `64:ff9b:1::/48` |
| embedded | `64:ff9b::/96` and `2002::/16` take the class of the IPv4 address they embed; IPv4-mapped addresses are unmapped first. An address of `64:ff9b:1::/48` is forbidden when the IPv4 address in its last 32 bits, or at the `/48` position of RFC 6052, is forbidden; no other position is read |
| public | everything else |

Redirects are never followed and never passed on: a provider that answers with a redirect is
`upstream_unreachable`. Certificates are always verified.

A refusal by the guard logs a warning `egress blocked` with `request_id`, `provider`, `endpoint`,
`reason` (`scheme`, `user_info`, `private_address`, `forbidden_address`, ...) and `address`. The
address is in the operator's log only, never in a response. A `private_address` refusal on a
provider you run yourself means the endpoint should be marked private
(`pandokos endpoint update --private <provider> <endpoint>`). A `forbidden_address` refusal has no such remedy: give the
service another address. A private endpoint with a forbidden address is not refused when it is saved, only when it is called.

## 7. TLS and proxy

- `upstream.tls.ca_file` (`PANDOKOS_UPSTREAM_TLS_CA_FILE`): a PEM file whose certificates are added
  to the system roots for every outbound TLS connection (providers, validation, price download, an
  `https` proxy). It is read at start; restart to reload. There is no way to turn verification off.
- `upstream.proxy.url` (`PANDOKOS_UPSTREAM_PROXY_URL`): an `http` or `https` proxy URL, without user
  information, used with `CONNECT` for public endpoints, validation and the price download.
- The variables `HTTPS_PROXY`, `HTTP_PROXY`, `ALL_PROXY` and `NO_PROXY` are ignored. When one is set
  and `upstream.proxy.url` is not, `serve` logs a configuration warning that names the variable (not
  its value).
- **The proxy must refuse internal destinations.** Through a proxy the connection that is checked is the one
  to the proxy: Pandokos cannot see the address that the proxy connects to. Of a target, only an address written in
  its full form (`192.0.2.1`, `[2001:db8::1]`) is classified before; a name, and any other spelling that a
  resolver can read as an address, is the proxy's to resolve and to refuse. This matters for the
  addresses that tenants and organizations register: event destinations, token issuers and connections. Neither the caller's headers nor a credential is in the `CONNECT` request.
- Private endpoints never use the proxy.

## 8. Authentication failures

Every failure is logged as `authentication failed` (warn) with the reason and the request ID, never the
secret, the key, the tenant, the registration or the subject ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)). A failure
that names a key of a tenant (wrong secret, revoked, expired, service account disabled or not valid)
is also recorded in that tenant's audit log as `auth.failure` (`detail.listener` `inference`). The
record is bounded: at most one per key and reason in ten minutes and 60 a minute per instance. Each tenant has a share
of the 60, and each organization one for the tokens of its issuers: 15 at once and one more every four seconds, always;
beyond it, what the others leave above the last 15 places. The refusals of one do not keep those of another out of its log, unless
four or more have as many at the same time. The log line of a failure that has no row for this has `audited: false`.
Failures that name no tenant (malformed, unknown key, kind not accepted) are logged only. The answer
to the caller is the same whether or not a row was written.

A refused token is logged the same way, with the reason only; the line never holds the token, a
segment of it or a claim. When it names a tenant (a tenant-bound registration, or a subject
that is not mapped or whose account is disabled) it is audited as `auth.failure` with `resource_type`
`token_issuer` and the registration's ID as `resource_id`, at most one row per registration, reason and
subject in ten minutes. The reasons are in the [tokens guide](tokens.md), section 4. Keys that cannot
be obtained are a 503, not an authentication failure: the log line is `issuer keys not fetched`.

## 9. Upgrading from the `skeleton` configuration

The single provider key of the `skeleton` section no longer exists. Before upgrading, remove
`skeleton` from the configuration file: a file that still has it is refused with `unknown key
skeleton`, and the two environment variables are reported as unknown and ignored. After
`pandokos migrate`, if `skeleton.openai.base_url` was not the default, point the endpoint of `openai`
elsewhere with `pandokos endpoint update` (the base URL is now written without `/v1`), and have each
tenant register its own credential with `pandokos credential create --provider openai`.

## 10. Log fields of a request

The `request` line of the [container guide](container.md) also has these fields:

| Field | Present | Meaning |
|---|---|---|
| `trace_id` | the request has a trace | 32 hexadecimal characters |
| `limit_state` | always | whether the limits were evaluated, and their result |
| `limits_unverified` | the request was admitted although its counters could not be verified (`limits.on_store_failure` `allow`) | `true` |
| `invalid_reason` | the body was refused as invalid | the reason: `not_object`, `model_missing`, `model_duplicate`, `model_not_string`, `member_case` (a member that differs only in case from one the gateway reads), `background_not_supported`, `other_model` (the body names another model) |
| `credential_reason` | the credential was not used | `other_address`: it was entered for another address than the endpoint of the provider has ([catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider)) |
| `upstream_error`, `egress_reason` | the provider could not be reached, or the egress guard refused it | the class of the failure |
| `usage_reader` | the reader gave up | `failed` |
| `ledger` | step 3a refused the request | `full` (written `ledger: full` in this guide): the buffer is full; `tenant_share`: the tenant holds its share of it |

**The line is operational and holds nothing of the tenant** ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)).
It names no tenant, service account, key, token registration or subject, no model, credential or
provider request ID, no size, usage source, token count, cost, currency or metadata count, and no
limit rule (subject, metric, scope, level, value, `Retry-After`). All of that is in the tenant's usage
record and limit events, which the tenant reads with its own tools (capability check, usage list,
rules: [limits guide](limits.md), section 15). An operator who troubleshoots a request asks the tenant
for its `X-Pandokos-Request-Id` and finds the line by `request_id`.

`ttfb_ms` now means the first body byte (section 4a).
