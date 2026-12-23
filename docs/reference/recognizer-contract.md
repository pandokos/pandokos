# The recognizer's contract, version 1

What Pandokos asks of a [recognizer of personal data](../operations/recognizer.md) and what it expects back
([ADR 0102](../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md)). JSON over
HTTP/1.1, UTF-8. The product's image `pandokos-recognizer` implements it; another engine is another image that
implements the same.

## Listeners and paths

| Method and path | Listener | Answer |
|---|---|---|
| `GET /healthz` | health, `:8091`, always plain | `200 {"status":"ok"}` while the process runs |
| `GET /readyz` | health | `200 {"status":"ok"}` once the model answers; `503 {"status":"loading"}` before |
| `GET /v1/info` | API, `:8090`, plain or mutual TLS | the description below |
| `POST /v1/analyze` | API | the spans of each text |

The API authenticates nobody over `http`; with mutual TLS it requires a client certificate. A `POST` needs
`Content-Type: application/json` and `Content-Length`; a body sent with `Transfer-Encoding` is refused. Pandokos
sends the ID of its own request in `X-Pandokos-Request-Id`; it is written to the recognizer's log only if it is 1 to
64 letters, digits, `-` or `_`.

## `GET /v1/info`

```json
{"contract": "1.0",
 "engine": {"name": "pandokos-recognizer", "version": "0.7.0"},
 "model": {"name": "rizzo-pii-0.3b-it-q8", "digest": "sha256:<64 hex>"},
 "languages": ["it"],
 "kinds": ["person", "address", "other"],
 "parameters": {"part_chars": 400, "part_overlap": 80, "part_tokens": 512, "floor": 0.05},
 "limits": {"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000, "max_total_chars": 60000}}
```

## `POST /v1/analyze`

```json
{"texts": ["Sono Maria Bianchi 😀", "ok"], "timeout_ms": 8000}
```

```json
{"model": {"name": "rizzo-pii-0.3b-it-q8", "digest": "sha256:<64 hex>"},
 "results": [{"spans": [{"start": 5, "end": 18, "kind": "person", "score": 0.999}]}, {"spans": []}]}
```

**The request.** An object with `texts`, an array of strings, and optionally `timeout_ms`, a whole number from 1 to
120,000. Refused: any other member, a member written twice, a number that JSON does not have (`NaN`, `Infinity`), a
body that is not UTF-8, a text with an unpaired surrogate. `timeout_ms` counts from the arrival of the request, the
wait in the queue included; when it passes, the recognizer stops between two parts of a text and answers
`504 timeout`. Without it the limit is 30 s. Pandokos sends the time it has left less 200 ms.

**The answer.**

- `results` are as many as the texts, in their order. A text may be empty.
- Positions count **Unicode code points** of the text as decoded from JSON, from 0; `end` is exclusive. Not bytes and
  not UTF-16 units. `0 ≤ start < end ≤ length`. The spans of one text are sorted and do not overlap; two may touch.
- `kind` is `person`, `address` (street, number, town, postcode, province) or `other` (any other label of the engine
  that marks personal data). Dates, times and ages are never returned.
- `score` is from `floor` to 1, with three decimals. Low scores are returned on purpose: the rules of Pandokos use
  them.
- `model` is in every answer, so that a result is never attributed to another model. The digest is the SHA-256 of
  the lines `<sha256>  <name>\n` of `config.json`, `model.onnx` and `tokenizer.json`, in that order: the output of
  `sha256sum`.
- A text longer than `part_chars` characters is read in parts that share `part_overlap` characters; a token seen in
  two parts keeps the answer of the part where it is farther from an edge. Texts are never joined: two texts of a
  request share no context.
- A part of more than `part_tokens` tokens of the model, its special ones included, is divided again on characters,
  with the same overlap, or a fifth of a part where that is less, so that the memory and the time of one run are bounded
  whatever the writing. `timeout_ms` is read between those smaller parts too. These parameters change results: a
  cache of results keys on them beside the model's digest.

## Errors

An error is `{"error": {"code": "<code>", "message": "<fixed text>"}}`. No message, header or log line holds a part
of a request.

| Status | Code | When | Fixed message |
|---|---|---|---|
| 400 | `invalid_request` | the request is not the one above | `the request is not valid` |
| 404 | `not_found` | another path, or a path of the other listener | `no such path` |
| 405 | `method_not_allowed` | another method; the answer has `Allow` | `the method is not allowed` |
| 413 | `too_large` | the body, the number of texts, one text or their total over a limit of `/v1/info`; a body without `Content-Length` or with `Transfer-Encoding` | `the request is over a limit, or its length is not declared` |
| 415 | `unsupported_media_type` | another content type | `the content type is not application/json` |
| 503 | `not_ready` | the model is not loaded | `the model is not loaded` |
| 503 | `overloaded` | the queue is full; `Retry-After: 1` | `too many requests are waiting` |
| 504 | `timeout` | `timeout_ms` passed | `the time of the request passed` |
| 500 | `internal` | anything else | `the recognizer failed` |

The recognizer serves **one request of each connection** and closes it (`Connection: close`). A request, headers and
body, is read within 10 s of the connection, and the handshake of TLS and the headers within the first 3 s. The
request line and the headers are at most 32 KiB together: over it the answer is `invalid_request`. A listener
reads at most 256 connections and 32 bodies at one time; one more is answered `503 overloaded` without being read. A request line with no version
(HTTP/0.9) is answered with the body of `invalid_request` alone.

A request line or headers that the HTTP server cannot read are answered with the status the server chooses and the
code `invalid_request`.

## What the client accepts

Pandokos checks every answer and refuses it whole on any fault: the status, the content type, at most 4 MiB, one
document with nothing after it, one result for each text, every span inside its text, sorted, not overlapping, with
`start`, `end`, `kind` and a `score` from 0 to 1. A kind it does not know is `other`; members it does not know are
ignored. Because they end in log lines, the model's name must be 1 to 128 letters, digits, `.`, `_` or `-`, the
digest `sha256:` and 64 lower-case hexadecimal digits, and `contract` two numbers, `major.minor`.

One call is one request: no retry and no split. An error of the recognizer becomes one outcome, the value of the
metrics and of the log ([metrics](metrics.md), [logs](logs.md)):

| Outcome | When |
|---|---|
| `too_large` | the body would exceed `pseudonymization.recognizer.max_request_bytes` (nothing is sent), or `413` |
| `timeout` | `pseudonymization.recognizer.request_timeout` or the time of the call passed, or `504`. A call that its caller abandons (a cancelled context) is reported as `timeout` too |
| `unavailable` | the connection is refused, reset or fails TLS; `502`, `503 not_ready` or another `5xx` |
| `overloaded` | `503 overloaded` |
| `blocked` | the egress guard refused the address |
| `invalid_response` | an answer that fails a check, or any other status (`400`, `404`, `405`, `415` included) |
| `contract_mismatch` | another major version |
| `model_mismatch` | a digest other than `pseudonymization.recognizer.model_digest` |

## Versions

The path carries the major version and `contract` is `major.minor`. A minor version may add members to answers, and
optional members to requests that `/v1/info` announces. A client of major 1 refuses a recognizer whose `contract`
has another major.

## Another engine

Another engine is another image that answers this contract and passes its tests against the image
(`go test -tags recognizer ./test/recognizer/`, those of `contract_test.go`: T-1887 to T-1889). The tests also
expect the values of this release's recognizer (its engine name, the language `it`, the floor 0.05 and the limits
above); an engine that differs in them changes the tests with it. Coverage is then measured again, and the rules and
lists of Pandokos stay as they are.
