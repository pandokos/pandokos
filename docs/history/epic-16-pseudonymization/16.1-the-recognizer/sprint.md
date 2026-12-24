---
id: SPRINT-16.1
title: The recognizer
epic: EPIC-16
release: v0.7
status: done
design: accepted 2026-12-23
---

# Sprint 16.1 — The recognizer

- Epic: [16 — Pseudonymization](../epic.md), section 16.1
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted
  [pseudonymization proposal](../../../../planning/proposals/pseudonymization-high-level-design.md) (S-6, S-7, S-11, S-13,
  section 5, X-1 to X-3). "S-n", "X-n" and "§5.1" below refer to it.
- Prototype whose behaviour the Go code reproduces: [experiments/pseudonymization](../../../../experiments/pseudonymization/README.md)
  (`rules.py`, `knowledge.py`, `shrink.py`, `score.py`).
- Records it follows: ADR 0018 (supply chain), 0019 (configuration), 0038 (egress), 0055 and 0063 (logs), 0062
  (metrics), 0074 (fuzzing), 0088 (modules). It writes ADR 0102.

## 1. Outcome

Pandokos can ask a **recognizer** where the names of people and the addresses are in a text, and correct its answer
with rules and lists of Italian names, in Go. The recognizer is a second container image, optional and off by
default: Rizzo-PII with a reduced vocabulary and 8-bit weights on ONNX Runtime, behind a small versioned HTTP contract.
It holds no database, key or tenant and writes nothing. An installation that does not configure it is byte for byte
the installation of v0.6: same containers, same logs, same readiness.

Nothing uses the result yet: no vault, no policy, no API, no change to `llm-gateway` (16.2 to 16.4). What this sprint
delivers is the part of the epic that can stop it, with its evidence: the coverage measured again on the built image
and on the Go code, the memory and the time measured in its container, and the exit gate answered with figures.

## 2. Scope

### In scope

1. The image `pandokos-recognizer`: its server, its model built from a pinned revision with checked sums, its
   notices; built, scanned, signed and attested like the first image.
2. The HTTP contract, version 1 (§5.2), and its tests against the built image, canary tests included.
3. In Go, in the module `pseudonymization`: the client of the contract (`recognizer`), the lists of names (`names`)
   and the rules that correct the answer (`rules`); the transport of the egress guard for it.
4. Configuration keys, the probe of a configured recognizer, three metrics, four log lines.
5. A Compose override and a Helm value, both off by default.
6. The measurement harness: coverage with the Go code on the holdout, on a new measurement set, on long texts, on
   medicines and diseases, on names in other alphabets; memory and time beside PostgreSQL and Pandokos.
7. ADR 0102, the operations guide, the references.

### Not in scope

- Tokens, scopes, the vault, the register, the direct API (16.2). The other three stages of S-6, policies, refusal
  and its error codes (16.3). The port of the gateway, restoration, the cache of results (16.4).
- First name or surname (`roles.py`, S-5): 16.2. The lists of this sprint already carry the counts it needs (D-9).
- Training or tuning a model; a second engine; the alternative model of S-11, unless the maintainer chooses it after
  the gate.
- Languages other than Italian for the lists and the figures.

## 3. Requirements claimed

> **PSN-12** — Names of people and addresses are detected in free text by a statistical recognizer and are kinds of
> personal data a policy can protect, like the others (PSN-02). The recognizer is chosen by comparative tests, runs in
> a separate container and is optional: without it the other kinds work. At least 95% of names and addresses and 99%
> of the structured kinds are covered, at the lower end of the 95% confidence interval; the recognizer stays within
> 600 MB, 100 ms at the 95th percentile for a chat message and 1 s at the 95th percentile for 1,500 characters of
> ordinary prose not seen before, on 2 vCPU and 4 GB of a machine the release names, with the time for text full of
> codes and numbers stated beside it. The release states the languages it supports and the measured false negatives and false positives. Neither
> the text nor a detected value appears in any output of the recognizer (PSN-09).

Claimed here: the recognizer, separate and optional; the 95% of names and addresses and the hardware budget, as
measured figures and a verdict (§10); no text in any output. Left to 16.3: kinds of a policy, the 99% of structured
kinds. Left to 16.5: what the release states.

> **PSN-09** — No personal value appears in logs, traces, metrics, events, error messages or audit records; […]
> Canary tests plant personal values and search every output for them.

Claimed here for the recognizer and for its client: T-1879, T-1891.

## 4. Repository layout

```text
recognizer/                               not Go; outside internal/, so outside the ownership map
  Dockerfile                              the second image
  requirements.in, requirements.txt       run time: onnxruntime, tokenizers, numpy; hash-locked
  build/requirements.in, requirements.txt model build tools: onnx, onnx-ir, onnxruntime, tokenizers, numpy
  build/shrink.py                         from experiments/, reading vocabulary.txt
  model.lock                              source revision, sums of inputs and outputs, name and digest of the model
  vocabulary.txt                          the entries of the vocabulary that are kept (about 59,000 lines, 0.5 MB)
  app/                                    server.py, engine.py, divide.py, limits.py
  tests/                                  unit tests of divide.py and limits.py (standard library unittest)
  NOTICE, licenses/                       copied to /licenses in the image
internal/modules/pseudonymization/        module `pseudonymization`, empty in this sprint (D-1)
  doc.go, module.go
  recognizer/                             contract types, client, errors
  names/                                  the lists: lookups, data/ (embedded), sources.json, NOTICE.md, fetch.sh
  names/namesgen/                         writes data/ from the downloaded sources
  rules/                                  the correction of the recognizer's answer
internal/kernel/egress/recognizer.go      Guard.Recognizer
internal/config/pseudonymization.go       the keys
cmd/pandokos/serve_pseudonymization.go    client and probe
test/recognizer/                          build tag `recognizer`: tests against the built image; corpus/, recorded/
deploy/compose/recognizer/compose.yaml    the override
deploy/helm/pandokos/                     values `recognizer.*`, the sidecar, ci/recognizer.yaml
docs/adr/0102-…, docs/operations/recognizer.md
```

## 5. Architecture

### 5.1 The recognizer process

| | Decision |
|---|---|
| Language | Python 3.13, because the measured stack is `tokenizers` + ONNX Runtime and the tokenizer of the model exists only there and in Rust (D-2) |
| Packages | three, installed with `--require-hashes --no-deps --only-binary :all:`: `onnxruntime` 1.32.0, `tokenizers` 0.23.3, `numpy` 2.5.5. Inference was run with these three alone (§12) |
| HTTP server | the standard library (`http.server.ThreadingHTTPServer`, `ssl`): no fourth package. Socket timeout 10 s on reading a request; header limits of the library (O-9) |
| Base image | `gcr.io/distroless/python3-debian13:nonroot` (Python 3.13.5, OpenSSL 3.5.10; no shell, no pip); packages installed in a build stage and copied |
| User, file system | 65532:65532, read-only root, no volume, no capability; it creates no file |
| Listeners | `:8090` the API, plain or mutual TLS; `:8091` health only, always plain, so that a kubelet can probe without a client certificate |
| Inference | one ONNX Runtime session; **one run at a time**, with as many threads as the container has CPUs; the lock is taken per part of a text, so a chat message waits for one part of a long text, not for all of it |
| Queue | at most `RECOGNIZER_QUEUE` (16) requests waiting; the next is answered `503 overloaded` at once |
| Memory | bounded by the size of a part, not by the size of a request or the number of callers (measured: §12). The container limit is 600 MB in both reference deployments |
| Telemetry of the library | **off, three times**: `ORT_DISABLE_TELEMETRY=1` in the image, `onnxruntime.disable_telemetry_events()` before the session exists, and a network with no way out (§5.7). The wheels 1.29.0 and 1.32.0 for Linux contain a client that uploads to `mobile.events.data.microsoft.com` (§12) |
| Start | loads the model, runs one warm-up text, checks the sums of the model files against the digest in the image, then answers ready. Measured: 3 s |

Environment of the container (all optional): `RECOGNIZER_ADDRESS` (`0.0.0.0:8090`), `RECOGNIZER_HEALTH_ADDRESS`
(`0.0.0.0:8091`), `RECOGNIZER_THREADS` (CPUs available), `RECOGNIZER_QUEUE` (16, 1 to 256),
`RECOGNIZER_PART_CHARS` and `RECOGNIZER_PART_OVERLAP` (D-7), `RECOGNIZER_TLS_CERT_FILE`, `RECOGNIZER_TLS_KEY_FILE`,
`RECOGNIZER_TLS_CLIENT_CA_FILE` (the three together or none: with them the API requires a client certificate signed by
that authority, TLS 1.2 or later). An invalid value stops the start with a line that names the variable and not its
value.

**Dividing a text.** A text longer than `RECOGNIZER_PART_CHARS` is cut into parts of at most that many characters
that overlap by `RECOGNIZER_PART_OVERLAP`; a cut falls on white space when there is some in the second half of the
part. A token seen in two parts keeps the answer of the part in which it is farther from an edge. Texts are never
joined: two texts of a request share no context.

**The bound in tokens** (amended on 2026-12-23 by the review). A bound in characters bounds neither memory nor time:
400 characters are 108 tokens of the model in Italian, about 400 in Cyrillic, about 1,000 in Korean, 1,200 in Chinese
and 1,600 in emoji, and 3,000 Italian characters already peaked at 596 MB. A part of more than 512 tokens, the special
ones included, is divided again on characters, one after the other, with the same overlap or a fifth of the smaller
part where that is less; every character is read and the division is the same each time. The deadline is read between
those parts too. `/v1/info` announces the bound as `parameters.part_tokens`, since it changes results. It was chosen on
the peak of the container with parts of 4,000 characters on 2 CPUs: 341 MiB with 256 tokens, 368 with 512, 414 with
768, 494 with 1,024.

**One request of a connection** (amended by the review). A request, headers and body, is read within 10 s of its
connection, the TLS handshake and the headers within 3 s, so that silent peers do not shut a listener, the health one
included; the headers are at most 32 KiB, so that many peers do not
fill the memory; a listener reads at most 256 connections and 32 bodies, and one more is answered `503 overloaded` unread; the
queue of §5.1 is taken once the body is read; the connection closes after the answer.

**Spans.** For each token the score is one minus the probability of "no personal data"; the kind is the most likely
label, mapped as in §5.2. Adjacent tokens with the same label, with only white space between them and on the same side
of 0.5, are one span whose score is the highest of its tokens. Spans under 0.05 are not returned. Labels for dates,
times and ages are never returned (S-13).

### 5.2 The contract, version 1

JSON over HTTP/1.1, UTF-8. `Content-Type: application/json` is required on `POST`.

| Method and path | Listener | Answer |
|---|---|---|
| `GET /healthz` | health | `200 {"status":"ok"}` while the process runs |
| `GET /readyz` | health | `200 {"status":"ok"}` once the model answers; `503 {"status":"loading"}` before |
| `GET /v1/info` | API | the description below |
| `POST /v1/analyze` | API | the spans of each text |

```json
GET /v1/info →
{"contract": "1.0",
 "engine": {"name": "pandokos-recognizer", "version": "0.7.0"},
 "model": {"name": "rizzo-pii-0.3b-it-q8", "digest": "sha256:<64 hex>"},
 "languages": ["it"],
 "kinds": ["person", "address", "other"],
 "parameters": {"part_chars": 400, "part_overlap": 80, "part_tokens": 512, "floor": 0.05},
 "limits": {"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000, "max_total_chars": 60000}}

POST /v1/analyze  {"texts": ["Sono Maria Bianchi 😀", "ok"], "timeout_ms": 8000}
→ 200
{"model": {"name": "rizzo-pii-0.3b-it-q8", "digest": "sha256:<64 hex>"},
 "results": [{"spans": [{"start": 5, "end": 18, "kind": "person", "score": 0.999}]}, {"spans": []}]}
```

- **Positions count Unicode code points** of the text as decoded from JSON, from 0; `end` is exclusive. Not bytes, not
  UTF-16 units. `0 ≤ start < end ≤ length`. The spans of a text are sorted and do not overlap; two may touch.
- **Results** are as many as the texts, in their order. A text may be empty.
- **`kind`** is one of `person`, `address` (street, number, town, postcode, province), `other` (any other label of
  the engine that marks personal data). **`score`** is between `floor` and 1: low scores are returned, because the
  rules of S-11 use them.
- **`timeout_ms`** is optional, 1 to 120,000: counted from the arrival of the request, queue included; when it
  passes, the recognizer stops between two parts and answers `504 timeout`. Without it the limit is 30 s.
- **The model digest** is the SHA-256 of the lines `<sha256>  <name>\n` of `config.json`, `model.onnx` and
  `tokenizer.json`, in that order: the output of `sha256sum`. It is in every answer, so that a result is never
  attributed to another model.
- **An unknown member of a request is refused** (`invalid_request`); a client ignores unknown members of an answer.
  A text that is not valid Unicode (an unpaired surrogate escape) is refused.

**Errors** are `{"error": {"code": "<code>", "message": "<fixed text>"}}`. No message and no header ever holds a part
of the request.

| Status | Code | When |
|---|---|---|
| 400 | `invalid_request` | not JSON, wrong types, unknown or missing member, invalid text, `timeout_ms` out of range |
| 404, 405 | `not_found`, `method_not_allowed` | |
| 413 | `too_large` | body, number of texts, one text or their total over a limit of `/v1/info`; a body without `Content-Length` |
| 415 | `unsupported_media_type` | |
| 503 | `not_ready` | the model is not loaded |
| 503 | `overloaded` | the queue is full; `Retry-After: 1` |
| 504 | `timeout` | `timeout_ms` passed |
| 500 | `internal` | anything else; the log line holds the class of the exception, never its message |

**Versions.** The path carries the major version; `contract` is `major.minor`. A minor adds members to answers or
optional members to requests that `/v1/info` announces. A client of major 1 refuses a recognizer whose `contract` has
another major. Another engine is another image that passes the tests of §9 marked *contract*.

### 5.3 The client (`internal/modules/pseudonymization/recognizer`)

```go
// Client calls one recognizer. It is safe for concurrent use and keeps no text.
type Client struct{ /* … */ }

type Options struct {
	Transport       http.RoundTripper // from egress.Guard.Recognizer
	Address         *url.URL
	RequestTimeout  time.Duration // one request, connection included
	MaxRequestBytes int           // the JSON body; larger is refused before anything is sent
	ModelDigest     string        // optional pin: "sha256:<64 hex>"
}

func New(o Options) *Client
// Info asks GET /v1/info and checks the contract and, if pinned, the model.
func (c *Client) Info(ctx context.Context) (Info, error)
// Analyze returns one Result for each text, in order. Positions are byte offsets in the text, on rune boundaries.
func (c *Client) Analyze(ctx context.Context, texts []string) (Answer, error)

type Answer struct{ Model Model; Results []Result }
type Result struct{ Spans []Span }
type Span struct{ Start, End int; Kind Kind; Score float64 }   // Kind: Person, Address, Other
```

- **One call, one request.** No retry, no split of a request that is too large: the caller decides (S-3: it refuses).
  `timeout_ms` is sent, equal to the time left minus 200 ms.
- **Every answer is checked** before it is returned: status, content type, size (4 MiB at most), the count of results,
  every span inside its text, sorted, not overlapping, `start < end`, score between 0 and 1, the model digest against
  the pin. Code points are converted to byte offsets in one pass. An unknown `kind` is `Other`.
- **Errors** are values of the package, compared with `errors.Is`, each with a stable outcome used by metrics and
  logs, and later by the refusal codes of 16.3:

| Error | Outcome | When |
|---|---|---|
| `ErrTooLarge` | `too_large` | the body would exceed `MaxRequestBytes`, or the recognizer answered 413 |
| `ErrTimeout` | `timeout` | the deadline of the context or `RequestTimeout`; 504 |
| `ErrUnavailable` | `unavailable` | connection refused or reset, TLS failure, 502, `503 not_ready`, any other 5xx |
| `ErrOverloaded` | `overloaded` | `503 overloaded` |
| `ErrBlocked` | `blocked` | the egress guard refused the address |
| `ErrInvalidResponse` | `invalid_response` | an answer that fails a check above; 400, 404, 405, 415 (the two sides disagree) |
| `ErrContract` | `contract_mismatch` | another major version |
| `ErrModel` | `model_mismatch` | a digest that is not the pinned one |

  **No error holds a byte of a request or of an answer body**: an error is its outcome, the HTTP status and, for a
  network failure, the class of the failure. The body of an error answer is read only up to its `code`.

### 5.4 The lists (`names`)

Four embedded text files, sorted, one entry per line, written by `namesgen` from the sources of `knowledge.py`:

| File | Line | Entries (snapshot of 2026-12-23) | Size |
|---|---|---|---|
| `first.txt` | `name<TAB>holders` | 7,848 | 78 KB |
| `last.txt` | `surname<TAB>holders`; apostrophes written as one space ("d angelo") | 75,410, without the entries of more than three words | 0.90 MB |
| `towns.txt` | `name` | 7,929 | 96 KB |
| `common.txt` | `word<TAB>times seen in lower case` | 37,705 | 0.45 MB |

About 1.5 MB in the repository and in the binary (533 KB compressed), not compressed in git so that a change can be
read. Precedent: the price catalogue embedded by sprint 2.2 (820 KB).

- **Sources**, in `sources.json`: for each, its address, publisher, licence, the text of the attribution, the day it
  was read, the SHA-256 of the file as downloaded and its rows; for each output file, its SHA-256 and entries.
  Names and surnames of residents published by seven municipalities (CC BY 4.0; Vittorio Veneto IODL 2.0); names and surnames from Wikidata
  (CC0); municipalities from Wikidata too (O-13: the instances of "comune italiano" or of a subclass of it, without the
  dissolved and the suppressed ones, labels in Italian or in "mul"); sentences from Tatoeba (CC BY 2.0 FR), used only to count how often a
  word is written in lower case.
- **The committed files are the source of truth**, not the addresses: three sources are published spreadsheets and two
  are live queries, which change. `namesgen` is deterministic on the downloaded files; a new snapshot is a reviewed
  pull request that changes `sources.json` and the data together. The downloads (15 MB) are not committed.
- **`holders`** is the number of residents with that name in the sources that publish counts, 0 otherwise. The rules
  of this sprint do not read it; 16.2 does (first name or surname), and must not need a second snapshot.
- **Ambiguity** is `common.txt`: a name that is also there is an ordinary word ("rosa", "porta": 3,298 of the names
  and surnames, 437 of the first names) and needs a second sign, as in `rules.py`.
- **Loaded on first use**, once; a process that never calls the rules never builds the maps (T-1883).
- **Attribution**: `names/NOTICE.md` beside the data, the same text in `docs/reference/notices.md`, and both images
  carry `/licenses` (O-3).

API of the package: `Load() *Lists` and the predicates of `rules.py`: `Known`, `SureFirst`, `SureLast`, `Pair`,
`Town`, `Common`, `LastWithApostrophe`.

### 5.5 The rules (`rules`)

```go
// Find corrects the answer of a recognizer for one text and returns what is to be replaced: whole words, sorted,
// not overlapping, as byte offsets on rune boundaries. spans may be nil: the rules and the lists then work alone.
func Find(text string, spans []recognizer.Span, lists *names.Lists) []Finding

type Finding struct{ Start, End int; Kind Kind }   // Kind: Name, Address
```

**The behaviour is that of `rules.find` with `threshold=0.5` and `weak=0.15`, word for word**, and the sprint proves
it by comparison (T-1868), not by reading: particles and apostrophes of surnames; titles and labels that announce a
name; streets with their number, staircase, postcode and town; the four ways a list makes a word a name; name and
surname side by side; a word with a digit is no name. `Kind` is `Address` where the prototype marks a place and `Name`
elsewhere. The kind of the recognizer's span is not used to decide (the prototype decides a street from the text); it
is kept for 16.3.

Go's regular expressions have no look-around and their `\w` and `\b` are ASCII: the patterns of `rules.py` cannot be
copied. The words of a text are found with `unicode.IsLetter`, `IsDigit` and `_`, as Python's `\w+` does, and each
pattern becomes an expression on runes with its boundaries checked by code. The differences between Python's
`str.isupper`, `istitle`, `isalpha`, `isalnum`, `lower` and Go's are settled by the comparison, on a set made for it.

### 5.6 Configuration, probe, metrics, logs

Keys of `serve`, installation scope, prefix `pseudonymization.recognizer.` (environment
`PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_…`):

| Key | Type | Default | Rule |
|---|---|---|---|
| `address` | URL | empty: no recognizer | `http` or `https`, a host, no user information, path, query or fragment |
| `local_networks` | list of CIDR | empty | the networks, on the same host, on which `http` is accepted besides loopback |
| `tls.ca_file` | path | empty | the only authorities trusted for the recognizer; `https` only |
| `tls.client_cert_file`, `tls.client_key_file` | path | empty | both required with `https`, refused with `http` |
| `request_timeout` | duration | `10s` | 100ms to 120s |
| `max_request_bytes` | integer | `262144` | 1024 to 1048576 |
| `model_digest` | string | empty | `sha256:` and 64 hexadecimal digits |

Any key set without `address` is an error, as for the key service. No message quotes an address or a file.
`pandokos config check` applies the same rules; **there is no `pandokos doctor`** in the product (verified) and none
is added (O-12).

**Address rules (ADR 0038).** `Guard.Recognizer` is a transport of its own: its pool, no proxy, no redirect, TLS 1.2
or later, the forbidden class always refused, the check on the address dialled.

| Scheme | Accepted when | Why |
|---|---|---|
| `http` | every address dialled is loopback or inside `local_networks` | S-7: "the loopback address or a private container network". A container network cannot be told from another host by its address, so the operator names it |
| `https` | the certificate verifies against `tls.ca_file` (or the roots of the guard) **and** a client certificate is configured | S-7: "mutual TLS when it is on another host". Private addresses are accepted: the address is the operator's |

**Unasked bytes** (added while building). Go's HTTP transport writes to the process log the first bytes a server sends
outside an answer, so a faulty recognizer could put text there (PSN-09). This transport keeps no idle connection, reads
nothing before its request is being written and speaks HTTP/1.1 only: one connection per request.

**Probe.** A `serve` process with the gateway or the admin role and an `address` builds the client and asks
`/v1/info` at start and every 30 s, in the background. **It is not a readiness check**: an account without protection
must not feel a recognizer that is down (S-3), and a process out of rotation would be felt by all. The state is a
metric and a log line at each change. Without `address` there is no client, no goroutine, no instrument, no line.

| Instrument | ID | Kind | Attributes |
|---|---|---|---|
| `pandokos.recognizer.up` | M90 | gauge, read at collection | none; 1 when the last probe passed |
| `pandokos.recognizer.requests` | M91 | counter | `pandokos.recognizer.outcome`: `ok` and the eight outcomes of §5.3 |
| `pandokos.recognizer.duration` | M92 | histogram, seconds | the same |

| Log line | Level | Fields |
|---|---|---|
| `recognizer available` | info | `model`, `model_digest`, `contract` |
| `recognizer unavailable` | warn | `outcome` |
| `recognizer model changed` | warn | `model`, `model_digest` |
| `recognizer request failed` | warn | `request_id`, `outcome`, `status` |

The recognizer writes JSON lines to standard output: `recognizer started` (model, digest, threads, parameters),
`request` (the request ID sent by Pandokos in `X-Pandokos-Request-Id` if it is 1 to 64 letters, digits, `-` or `_`;
path, status, error code, `duration_ms`, `queue_ms`) and `recognizer stopping`. **No size, no count of texts or of
spans, no text, no exception message.** It exposes no metrics endpoint.

### 5.7 Compose, Helm, CI, release

**Compose.** `deploy/compose/recognizer/compose.yaml`, an override like `observability/` and `bridge/`:

- service `recognizer`: `${PANDOKOS_RECOGNIZER_IMAGE:-ghcr.io/pandokos/pandokos-recognizer:0.7}`, `read_only`,
  `cap_drop: [ALL]`, `no-new-privileges`, `mem_limit: 600m`, health check on `:8091/readyz` made by the image's own
  interpreter, no published port;
- a network `recognizer` that is `internal: true`, with a fixed small subnet (`${PANDOKOS_RECOGNIZER_SUBNET:-172.31.254.0/29}`),
  joined by `pandokos` and `recognizer` only: **the recognizer has no route to anything else**;
- on `pandokos`: `PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS: http://recognizer:8090` and
  `…_LOCAL_NETWORKS` equal to the subnet.

Without the override nothing of the above exists. The quick start does not use it.

**Helm.** `recognizer.enabled: false`. When true, a **sidecar** in the pods that run the gateway role (`gateway`,
`single`): address `http://127.0.0.1:8090`, so no certificate and no network rule; a liveness probe on 8091 and **no readiness probe** (a recognizer that is down must not take the gateway out of
service, S-3; amended on 2026-12-23); requests and limits
(memory 600Mi; CPU request 1, no CPU limit by default); the security context of the main container;
`recognizer.image.{repository,tag,digest}`; `recognizer.env` for the variables of §5.1. A recognizer elsewhere is
`config` keys with `https` and the client certificate from a secret (documented, not templated).

**CI**, a new job `recognizer` in `ci.yml` (so the release runs it too): build both platforms without emulation (the
model on the build platform, the packages with `pip --platform`), load amd64, the unit tests of `recognizer/tests`
as a build target, `go test -tags recognizer ./test/recognizer/` (contract, canary, hardening, coverage with its
floors, memory without the time assertions), SBOM and scan with the thresholds of the first image. Expected 8 to 12
minutes with a cold cache: 1.2 GB downloaded once per cache, 30 s to reduce the model, about 4 minutes of coverage at
25 messages a second on 2 threads; not measured on a hosted runner (§12). The ordinary `test` job gains only the unit
tests of the three Go packages on recorded answers: seconds.

**Release.** `release.yml` builds, pushes, signs, attests (SBOM, provenance) and verifies
`ghcr.io/pandokos/pandokos-recognizer` by digest, exactly as the first image; `publish` needs both verifications; the
release page prints both digests and the model's name and digest. `scheduled.yml` scans the newest released
recognizer image every night. The SBOM lists the Debian and Python packages; the model is described by the labels
`org.pandokos.recognizer.model.{name,digest,source,revision}` and by `/licenses`.

### 5.8 The model: where it is built and how it is pinned

- **Never committed.** `*.onnx`, `*.onnx_data`, `*.safetensors` are refused by a repository test.
- **`recognizer/model.lock`** names the source (`huggingface.co/rizzoaiacademy/rizzo-pii-0.3B`), its revision (a
  commit, 40 hexadecimal digits), the SHA-256 and size of the four files read, the SHA-256 of the three files
  produced, and the model's name and digest.
- **Built in the image build**, in stages that run on the build platform: `ADD --checksum=sha256:…` of each file at
  `resolve/<revision>/…` (the build fails on another byte); `shrink.py` with hash-locked tools and
  `vocabulary.txt`; then the sums of the result compared with `model.lock`. So no download is unverified, and the
  image holds exactly the model that the lock names.
- **`vocabulary.txt` is committed** because the vocabulary that `shrink.py` keeps is computed from the Tatoeba
  sentences and the lists, which are not reproducible downloads. It is derived once, from the snapshot of §5.4.
- **`make recognizer-model`** does the same on the host into `local/recognizer/model`, for the measurements and for
  machines whose Docker builds cannot reach the network; `--build-context model=…` gives it to the build.
- Two runs of `shrink.py` on one machine gave the same bytes (§12). **Across machines and architectures this is not
  verified**: it is the first step of the plan (A0), and if it fails the model becomes a published, signed artefact
  that the build takes by digest (O-11).

## 6. Security

- **A new place where clear personal text goes.** It leaves the Pandokos process only towards the configured
  recognizer, on loopback, on a network the operator named, or over mutual TLS. `docs/reference/data-flows.md` and
  the security model gain the flow.
- **The recognizer authenticates nobody** on loopback and on the container network: who reaches the port can have a
  text analysed, and learns nothing that it did not send. It holds nothing to steal and writes nothing.
- **It cannot call out** in the Compose reference (internal network). In a pod it shares the network of Pandokos:
  there the three switches of the library's telemetry and the test T-1892 are the defence, and the guide says so.
- **Denial of service**: limits on body, texts, characters, queue and time; the client has its own smaller ones.
- **Supply chain**: every `FROM` by digest, every download by checksum, every package by hash, no package built from
  source; Dependabot on `/recognizer` (docker, pip) and `/recognizer/build` (pip); the image scanned in CI, at
  release and nightly.
- **The log**: the request ID is the only value of a request that is written, after a check of its alphabet.

## 7. Measurement harness

`test/recognizer` holds the corpus it needs (copies of `holdout.jsonl` and `tuning.jsonl`, the new sets, all with
the header "everything is invented") and never reads `experiments/`. Coverage is that of `score.py`: a value counts
only if every letter and digit of it is covered; the lower end is Wilson's at 95%.

| Set | Made by | Size | Use |
|---|---|---|---|
| holdout | exists | 2,767 messages, 1,282 names, 999 addresses | the figure of the proposal, repeated on the image and the Go code |
| tuning | exists | 2,773 | parity with the prototype; the only set on which a rule may be written |
| **final** | the sprint, in a context that has not read the rules (§7.1) | at least 1,000 names and 1,000 addresses | the gate |
| long | generator of the sprint, from the person's long texts when they exist | 60 texts of 1,500, 6,000 and 15,000 characters | does dividing lose names; time and memory |
| medical | generator of the sprint | 300 sentences with medicines and diseases, no names | harmless words marked |
| alphabets | generator of the sprint | 200 messages with names in Cyrillic, Greek, Arabic and Chinese writing | reported; positions |

**Recorded answers.** The answers of the built image for tuning and holdout are committed, compressed, under
`test/recognizer/recorded/<model digest>/`: positions, kinds and scores, no text. The ordinary suite runs the Go rules
on them (parity, coverage) without any image. The job with the image compares live answers with the recorded ones and
reports the drift; it asserts floors, not equality, because scores may differ in the third decimal between CPUs.

**Budget.** One Compose project with PostgreSQL, Pandokos and the recognizer, all three confined to the same two
CPUs and 4 GB in all, the recognizer to 600 MB. Loads: one message; histories of 1, 10 and 50 messages in one
request; 1, 4 and 8 callers; 1,500 new characters, as prose and as messages full of codes; 15,000 characters. The
test asserts that the recognizer is never killed for memory. Times are written to the report and asserted only with
`PANDOKOS_TEST_BUDGET=enforce`, on the reference machine: a hosted runner is not one.

**Report.** `make recognizer-measure` writes `local/recognizer/report.md` and `.json`: every table of §12 again, with
the machine it ran on. Its content goes to §13 at closing and to the guide.

### 7.1 The final set and the check of the corpus

The epic asked for a person other than the author of the rules. Nobody is available: the maintainer decided on 2026-12-23
that the sprint does both tasks itself and that its result is the accepted outcome. What is kept is the **separation**:
both tasks are done in a context that has not read `rules.py`, `words.py`, `holdout.py`, the Go rules, the lists or the
tuning and holdout files (the check reads only its sample). The guide and ADR 0102 say plainly that the final set was
prepared inside the project and that no person checked it.

1. **Check a sample.** `test/recognizer/review/sample.tsv`: 300 messages, 100 from each of tuning, test and holdout, with
   the values marked in each. For each line a `verdict` — `ok`, `unnatural` (nobody would write this), `wrong` (a value
   is marked badly or missed) — and a note. A `wrong` line is reported in §13 with its effect on the figures.
2. **Write the material of the final set**, `test/recognizer/final/material.json`, in the shape of `holdout.py`,
   everything invented, written as people type in a chat:
   - 40 first names (among them 8 that are ordinary Italian words, 8 foreign, 6 short forms) and 25 surnames (5 with
     a particle or an apostrophe, 5 foreign);
   - 15 streets and 8 towns;
   - 60 sentences with a place for a person (`{P}` full name, `{G}` first name, `{S}` surname), 25 with a place for an
     address (`{A}`), 30 with no personal data, 10 of them with a medicine or a disease;
   - 6 long texts of about 1,500 characters (an e-mail, a report of a call, a result of a tool), with the same places.

   The generator of the sprint combines them into at least 1,000 names and 1,000 addresses, in the styles of the
   holdout (as written, lower case, upper case, typing errors). The material is committed before it is measured and is
   not changed after.

## 8. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | **The module `pseudonymization` enters the ownership map and the composition now, empty**: a name, no table, permission, route or migration. The epic gives the registration to 16.2 | `TestModuleMatchesTheMap` requires the modules of the map and of `composition.Modules` to be the same list, and every package under `internal/` needs an owner. Sprint 15.1 did the same (A2) |
| D-2 | **The recognizer is Python on distroless, with three packages and the standard library** | It is the stack that was measured. Go with cgo needs the ONNX Runtime library all the same, plus the model's tokenizer rewritten in Go or bound from Rust: a second implementation of what decides coverage, in a sprint whose risk is coverage. Pure Go was 45 times slower (§5.2 of the proposal). The contract keeps the choice replaceable |
| D-3 | **No web framework**: the standard library serves two paths | Three packages to patch instead of six; the exposure is one caller on loopback, a named network or mutual TLS |
| D-4 | **One inference at a time, a bounded queue, the lock per part; a part bounded in characters and in tokens** (the second bound amended by the review) | Memory does not grow with callers (316 to 329 MB with 1 to 8) nor with the writing of a text (512 tokens a run); a short message is not held behind a long text |
| D-5 | **Positions are Unicode code points; the client converts to byte offsets and checks every span** | S-7. A wrong offset would replace the wrong characters: an answer that fails a check is an error, never a best effort |
| D-6 | **Three kinds in the contract** (`person`, `address`, `other`) and not the 22 labels of the model | Another engine must be able to pass the same tests. Dates, times and ages are not returned at all (S-13) |
| D-7 | **Parts of 400 characters with 80 of overlap, as S-11 says.** Decided at closing: part F measured 400, 800 and 1,500 and keeps 400 (§13) | Measured while designing: parts of 400 lose names that the whole text keeps, and 1,500 fits the memory (§12, O-8). The default is one line of the image; the maintainer chooses it with the figures |
| D-8 | **The model is built in the image build from a pinned revision with checked sums, and checked again against `model.lock`** | No artefact to publish and keep, nothing unverified. The fallback is O-11 |
| D-9 | **The lists are committed as sorted text and embedded; the snapshot is the truth; counts of holders are kept** | Sources change; 1.4 MB; one snapshot must serve 16.2 too |
| D-10 | **Surnames of more than three words are left out of `last.txt`** | No rule can match them (`rules.py` joins at most three words), and some are the full name of one resident (O-4) |
| D-11 | **Parity with the prototype is a test on recorded answers, exact** | The port cannot reuse the regular expressions; the corpus is the specification |
| D-12 | **`http` only to loopback or to networks the operator lists; `https` only with a client certificate** | The two sentences of S-7, as rules a configuration can check |
| D-13 | **The recognizer is not a readiness check, and absent means nothing is built** | S-3: only protected accounts depend on it |
| D-14 | **No retry and no splitting in the client** | S-3 refuses; the cache and the handling of histories are 16.4 |
| D-15 | **The gate is a recorded verdict, not a CI assertion**; CI asserts floors set from the measured counts | A gate that is missed is the maintainer's decision, not a red build for ever |
| D-16 | **A new rule may be written only on the tuning half**, and is measured once on the holdout and the final set | The holdout has been read; this keeps what is left of its independence |
| D-17 | **The library's telemetry is switched off in three independent ways and tested** | It was found in the wheel (§12) |
| D-18 | **Helm installs a sidecar** | Loopback: no certificate, no pod network to name. The price is one model per pod (O-10) |

## 9. Tests

IDs continue from T-1864 and T-R172. *contract* marks the tests another engine must pass.

### Go, ordinary suite

| ID | Test |
|---|---|
| T-1865 | `names`: each data file has the SHA-256 and the entries of `sources.json`; sorted, lower case, no duplicate, no empty line, no surname of more than three words |
| T-1866 | `names`: `Known`, `SureFirst`, `SureLast`, `Pair`, `Town`, `Common`, apostrophes and particles, on a table taken from `rules.Lists`; `Load` builds once under concurrent calls |
| T-1867 | `names`: every attribution of `sources.json` is in `NOTICE.md` and in `docs/reference/notices.md`; every source has a licence |
| T-1868 | `rules`: **parity**. On the recorded answers of tuning and holdout, on the 400 structured documents and on the edge set (apostrophes `'` and `’`, emoji, combining accents, capitals, CRLF, tabs, 2,000 lines), `Find` returns exactly the spans of `rules.find`, from golden files written by the prototype |
| T-1869 | `rules`: one table per family: particles; apostrophes; titles and labels; streets with number, staircase, postcode, town; a word with a digit; a text all in capitals; an ambiguous word with and without a second sign; dates and times |
| T-1870 | `rules`: offsets are on rune boundaries and whole words with emoji, joined emoji, combining marks, astral letters |
| T-1871 | `rules`: 100,000 characters in under 1 s (the job `recognizer` runs it without the race detector; 15 s with it); `FuzzFind` never panics and returns sorted, non-overlapping spans inside the text |
| T-1872 | `rules`: with no span (no recognizer) the counts on the holdout are those of the golden file made the same way |
| T-1873 | Coverage on the recorded holdout: the counts of names and addresses and of harmless words equal the golden ones; the table with the lower ends is printed |
| T-1874 | `recognizer`: against a fake server: order of results, decoding, code points to bytes (emoji before, inside and after a name), `timeout_ms` sent, the request ID sent |
| T-1875 | `recognizer`: limits: a body over `MaxRequestBytes` is refused and nothing is sent; a server that sends no header, no body or a slow body ends in `ErrTimeout` within the deadline; an answer over 4 MiB is `ErrInvalidResponse` |
| T-1876 | `recognizer`: every status and code of §5.2 gives the error and the outcome of §5.3; nothing is retried (the fake counts one request) |
| T-1877 | `recognizer`: invalid answers: wrong count, span outside the text, overlapping, unsorted, `start ≥ end`, score outside 0 to 1 or not a number, wrong content type, not JSON, data after the document; each is `ErrInvalidResponse`, none panics; an unknown kind is `Other` |
| T-1878 | `recognizer`: `contract` "2.0" is `ErrContract`; a pinned digest that differs is `ErrModel`, in `Info` and in `Analyze`; a digest that changes between two answers is reported once |
| T-1879 | **Canary, client.** Texts with planted values; the fake server puts them back in error bodies, in headers, in a broken document and in a redirect. Searched: every error (`Error()`, `%+v`), the captured log, the metrics text, the span attributes. None holds a canary or any byte of a body |
| T-1880 | `egress`: `Recognizer`: `http` to loopback passes; to a private address outside `local_networks` it is refused with `network_not_allowed`, inside it passes; `https` without a client certificate does not build; a server certificate of another authority fails; a redirect is not followed; no proxy is used; a forbidden address is refused; the check is on the address dialled |
| T-1881 | `FuzzDecode`: the decoder of answers, with seeds from T-1877 |
| T-1882 | `config`: defaults; each rule of §5.6 with the message it gives; the environment names; no message holds the address or a path |
| T-1883 | **Absent changes nothing.** Without `address`: no client, no goroutine of the probe, none of M90 to M92 in the metrics text, none of the four lines, the lists not loaded, the readiness checks those of v0.6 |
| T-1884 | Probe: recognizer down at start: the process starts and is ready; `recognizer unavailable` once, M90 0; it comes up: `recognizer available` with model and digest, M90 1; another major: `contract_mismatch`; a pinned digest that differs: `model_mismatch` |
| T-1885 | M90 to M92 and the four lines are in the metrics and logs references with their closed values (the existing tests of the references, extended) |
| T-1886 | The module: its name, no table, permission, route, job or migration; it is in the map; neither module imports the other |

### Against the built image (`-tags recognizer`, `PANDOKOS_TEST_RECOGNIZER_IMAGE`)

| ID | Test |
|---|---|
| T-1887 | *contract* `/v1/info` has every member of §5.2 with the right types; `/v1/analyze` answers one result per text in order, for 0, 1 and 256 texts and for an empty text; the digest is the same in both |
| T-1888 | *contract* Positions: for 30 texts with emoji, joined emoji, flags, combining accents, astral letters, CRLF and tabs around a name, the code points `start` to `end` are the expected name |
| T-1889 | *contract* Each error of §5.2 is produced and has its status, code and fixed message: broken JSON, wrong types, an unknown member, an unpaired surrogate, bytes that are not UTF-8, a body over the limit with and without `Content-Length`, 257 texts, a text of 20,001 characters, a total over the limit, wrong method, path and content type |
| T-1890 | Queue and time: with more slow callers than the queue holds, the surplus gets `503 overloaded` with `Retry-After` and nobody hangs; `timeout_ms` of 1 gives 504 on a long text; `/healthz` answers in 100 ms throughout; silent or slow peers shut neither listener; a short message sent during a 15,000-character text is answered before it |
| T-1891 | **Canary, image.** Planted values in valid requests and in each invalid request of T-1889. Searched: every answer, body and headers; the whole log of the container; `docker diff` is empty. The container runs read-only with no volume |
| T-1892 | No way out: on an internal network where another container answers for `mobile.events.data.microsoft.com` and for any other name, on 80 and 443, no connection arrives in the 30 s after start and 50 requests |
| T-1893 | Hardening and identity: user 65532, no shell, read-only root accepted; the labels of the model; `/licenses` holds the notices; the digest of `/v1/info`, of the label and of `model.lock` are one |
| T-1894 | TLS: with the three files, plain HTTP on 8090 fails, a client without a certificate fails the handshake, one with a certificate of the authority passes, TLS 1.1 fails; 8091 stays plain and serves only the two health paths |
| T-1895 | Coverage, holdout, live answers and Go rules: names, addresses and harmless words within the floors; the table; the drift from the recorded answers |
| T-1896 | Coverage, final set: the table and the verdict of the gate, printed and written to the report; floors only after the verdict |
| T-1897 | Long texts: every character is in a part and the same text gives the same answer twice; a name placed at each offset around a cut is found at every one; the coverage for parts of 400, 800 and 1,500 |
| T-1898 | Medical and alphabets: harmless words marked on the medical set, under its floor; names in four other writings: positions right, counts reported |
| T-1899 | Budget, beside PostgreSQL and Pandokos on two CPUs: the loads of §7; the recognizer is never killed and its peak is in the report; times asserted only with `PANDOKOS_TEST_BUDGET=enforce` |
| T-1900 | Compose (`-tags compose`): with the override the project comes up, Pandokos logs `recognizer available`, the recognizer publishes no port and cannot resolve or reach an outside name; without it `docker compose config` is what it was |
| T-1901 | Helm (render): by default no recognizer container and no key; enabled, the sidecar with its liveness probe and no readiness probe, limits, security context and the address on loopback, in `single` and `split`; the schema refuses an unknown value |
| T-1903 | Within 600 MB and 2 CPUs, texts of emoji, Chinese, Korean, Cyrillic and codes at 20,000 characters and at the total limit of a request, from several callers: the container is never killed and its peak is reported (added by the review) |
| T-1902 | `recognizer/tests`, run by the build target `test`: parts cover the text, cut on white space, overlap as set, a text shorter than a part is one part; merging of tokens; the mapping of the 22 labels; parsing of the limits and of each environment variable |

### Repository

| ID | Test |
|---|---|
| T-R173 | `recognizer/`: every `FROM` by digest, every `ADD` of an address with `--checksum`, every `pip install` with `--require-hashes --no-deps --only-binary :all:`, both `requirements.txt` hashed; `model.lock` complete; no model file is tracked |
| T-R174 | `ci.yml` has the job `recognizer` with build of both platforms, the image tests, SBOM and scan at the thresholds of `image`; `release.yml` signs, attests and verifies the second image by digest and `publish` needs it; `scheduled.yml` scans it |
| T-R175 | The telemetry of the library: the variable in the Dockerfile and the call before the session in `engine.py` |
| T-R176 | No Go file outside `experiments/` reads it; every corpus file under `test/recognizer` is invented by declaration and holds no line of the secret scan |
| T-R177 | ADR 0102 exists, is linked from ADR 0018, 0038 and 0088 and from the index; the keys are in the configuration reference; `docs/operations/recognizer.md` documents each variable of §5.1 |

### Changed tests of earlier sprints

- T-R93: the two variables `PANDOKOS_RECOGNIZER_IMAGE` (default `ghcr.io/pandokos/pandokos-recognizer:<major.minor>`)
  and `PANDOKOS_TEST_RECOGNIZER_IMAGE` join the accepted image variables.
- T-R94: needs the three Dependabot entries; no change of the test.
- T-R95: the commands of the second image name `${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}`; the guide gains its
  verification.
- `TestFuzzRunsInCI`: `FuzzFind` and `FuzzDecode` join the list. `TestModuleMatchesTheMap` and the depguard rules: a
  third module. The scheduled-checks test: one more scan.

### Requirement coverage

| Requirement | Tests |
|---|---|
| PSN-12, separate and optional | T-1883, T-1884, T-1886, T-1887, T-1900, T-1901 |
| PSN-12, coverage | T-1868, T-1873, T-1895, T-1896, T-1897, T-1898 |
| PSN-12, budget | T-1890, T-1899 |
| PSN-12 and PSN-09, no text in any output | T-1879, T-1891, T-1892 |
| S-7, the contract and positions | T-1874 to T-1878, T-1887 to T-1889 |
| SEC-06, ADR 0018 | T-R173, T-R174, T-1893 |
| GW-05, ADR 0038 | T-1880 |

## 10. Definition of done for this sprint

- Every test of §9 passes, the full suite in CI; `make generate-check secrets` pass; the job `recognizer` is green on the pull
  request; the release workflow is changed and reviewed by the maintainer (O-2).
- **The gate is answered in §13 with figures**, each with its lower end and the machine: names and addresses on the
  holdout and on the final set (who prepared it is said plainly), the peak of memory, the 95th percentile of a chat
  message, the time for 1,500 new characters, the largest useful load. Passed, or missed with the maintainer's
  decision recorded before 16.2 is designed.
- What is left of X-1, X-2 and X-3 has an answer in §13: long texts, medicines and diseases, other alphabets, the
  check of the sample, beside PostgreSQL and Pandokos, histories and callers, dividing.
- Without `address` nothing differs from v0.6 (T-1883, T-1900, T-1901).
- No text in any output: T-1879, T-1891, T-1892. No committed line that the secret scan reports. No model file in
  the repository. Nothing real in any corpus.
- ADR 0102 is merged with status `proposed`; the guide, the references, the ownership map and the notices are
  current.
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **16.2.** The module exists, empty: it gains its tables, permissions and options. `names` has the counts for "first
  name or surname". `rules.Find` returns whole words, which become one token each. The recognizer answers per text
  and knows no scope. The audit and usage of 16.2 never see a span's text: the packages of this sprint return offsets
  only.
- **16.3.** Stage 4 of S-6 is `Client.Analyze` then `rules.Find`; the errors of §5.3 map one to one to refusal codes.
  A policy that needs the recognizer is refused when `pseudonymization.recognizer.address` is empty. A town alone is
  a `Name` finding today, as in the prototype: 16.3 decides what a policy calls it. The structured values of a text
  still pass through the recognizer, and cost time (§12): stage 2 could blank them first; that is a decision of 16.3,
  with a measurement.
- **16.4.** The cache key of a result is the keyed hash of the text with the model digest and the `parameters` of
  `/v1/info`. A history is sent text by text; 60,000 characters is the most one request holds; at about 1,000 to
  2,000 characters a second on 2 vCPU, a first call with a long history exceeds a chat's patience: analyse each
  message when it arrives, as the epic says.
- **16.5.** The figures of §13, by model digest, are what the documentation states.
- **Epic 10.** The recognizer in the threat model; the fuzz targets in continuous fuzzing; a separate Deployment
  with its own network policy, if asked.

## 12. Risks and open points

### What was verified while designing (2026-12-23, sandbox: 4 CPUs Xeon 2.1 GHz with AVX-512, 15 GB)

| Fact | How |
|---|---|
| Revision `c21b36ac2784f837737a408be9f5273ea48847e4` of the model; `onnx/model.onnx` `9d0fcfa8…effe`, `onnx/model.onnx_data` `dc7dbe40…8b24` (1,230,259,200 bytes), `tokenizer.json` `a0ab5772…118a`: the sums of the downloaded files equal those the hub declares. No `LICENSE` file in that repository; the card says MIT | `curl -s https://huggingface.co/api/models/rizzoaiacademy/rizzo-pii-0.3B/tree/main?recursive=1`; `sha256sum` |
| `shrink.py` fails with `tokenizers` 1.0.0, published on 2026-12-15 (`encode_batch` is gone); it works with 0.23.3, `onnx` 1.24.0, `onnx-ir` 1.2.0, `onnxruntime` 1.32.0, `numpy` 2.5.5 | run |
| It takes 29 s, cuts 256,000 entries to 58,881 and writes 171 MB; **two runs give the same bytes** | `sha256sum` of both outputs |
| The lists regenerate to 7,848 names, 76,311 surnames, 37,705 words: the README's counts. `www.istat.it` did not answer from the sandbox: the towns came from a mirror (7,898) | `knowledge.py` |
| **Coverage reproduced** with a recognizer written from §5.1: holdout, names 1,228 of 1,282 (95.8%, at least 94.5%), addresses 986 of 999 (98.7%, at least 97.8%), 132 harmless words. Alone: 87.4% and 53.3%; with rules: 88.1% and 97.5% | `rules.py`, `score.py` |
| Weakest classes of names: text in capitals 35 of 43, typing errors 33 of 39, ordinary words 203 of 222, short forms 205 of 223, lower case 500 of 538 | `score.py` |
| **Dividing loses names.** The 2,767 messages joined into 74 texts of 1,500 characters: whole 1,218 names (95.0%); parts of 400 with overlap 80: 1,198 (93.4%); without overlap 1,195; parts made of whole lines 1,195. Joined into 19 texts of 6,000: parts of 400, 1,189 (92.7%); parts of 1,500, 1,206 (94.1%). Addresses 99.1% to 99.8% in every case | prototype |
| **Memory**, container limited to 2 CPUs and 600 MB: 312 MB after start, 316 MB after 1,800 chat messages from 1, 4 and 8 callers, 329 MB with four callers of 1,500 characters. Peak by size of a part on 6,000 characters: 400 → 327 MB, 800 → 343 MB, 1,500 → 400 MB, 3,000 → 596 MB | `memory.max_usage_in_bytes` of the container |
| **Time**, same container: a chat message (39 characters on average) 39 ms median, **63 ms at the 95th percentile**; 202 ms with 4 callers, 384 ms with 8. **1,500 characters of prose: 0.75 s median, 0.88 s at the 95th; 1,500 characters of messages full of codes: 1.24 s and 1.46 s.** 10 messages in one request 0.35 s; 50 messages 1.9 s; 6,000 characters 5.1 s | a client on the other two CPUs |
| The image: 174 MB of model and 146 MB of packages on the distroless base; about 225 MB compressed. Ready 3 s after start | `docker history`; `docker save \| gzip -1 \| wc -c` |
| Inference runs with `onnxruntime`, `tokenizers` and `numpy` installed `--no-deps`; the three have wheels for Python 3.13 on amd64 and arm64 | run; `pypi.org/pypi/<name>/<version>/json` |
| `onnxruntime` 1.29.0 and 1.32.0 contain `telemetry_1ds.cc` and the address `https://mobile.events.data.microsoft.com/OneCollector/1.0/`; at start 1.32.0 logs that it could not store a device identifier; `ORT_DISABLE_TELEMETRY=1` or `disable_telemetry_events()` remove the line | `strings libonnxruntime.so.1.32.0`; run |
| Positions are code points with emoji, joined emoji and a combining accent before and inside a name | run |
| The base images: `gcr.io/distroless/python3-debian13:nonroot@sha256:ea9e345788506e3b546f48ac256f461ab4c98bd08360878ae27fb1ec500304f0`, `python:3.13-slim-trixie@sha256:608ead88b4be5e5f73e861b3fc7cc07076c9565a907051140a252e4d7be36534` | `docker pull`, `docker image ls --digests`; to repeat with `docker buildx imagetools inspect` |
| The licence of the model's code repository: MIT, "Copyright (c) 2026 Simone Rizzo — Rizzo AI Academy" | `curl https://raw.githubusercontent.com/Rizzo-AI-Academy/rizzo-pii/main/LICENSE` |
| Licences as the catalogues declare them: Vicenza, Reggio Emilia, Barcellona Pozzo di Gotto, Matera, Lecce and Florence CC BY 4.0; **Vittorio Veneto IODL 2.0**, not CC BY 4.0 as `knowledge.py` says (reuse allowed, attribution required); Tatoeba CC BY 2.0 FR, some sentences CC0. **The licence of ISTAT was not read**: C1 and C3 read it | the CKAN APIs of `dati.veneto.it`, `opendata.comune.re.it` and `dati.gov.it`; `tatoeba.org/en/downloads` |
| `shrink.py` gives the same three files, byte for byte, on the host and in `python:3.13-slim-trixie` with one thread and no network: the first half of step A0 | `sha256sum` of both outputs |
| No `pandokos doctor` exists; `TestModuleMatchesTheMap`, T-R93, T-R94 and T-R95 constrain this sprint as §8 and §9 say | the code |

**Not verified**: a Docker build that downloads (the sandbox's proxy authority is not trusted inside a build: an
environment limit, never to be "fixed" in a Dockerfile); the same bytes from `shrink.py` on another processor or on
arm64; anything on arm64; the times of a hosted runner; `--build-context` replacing a stage; the memory of the lists
in the Go process; the telemetry of the library actually sending (only that the client is there and starts).

### Risks

- **R-1. The gate is missed on names.** The lower end is 94.5% with 1,228 of 1,282; 95% needs 1,234. On a new set of
  1,000 names it needs 964. D-16 leaves one honest way to add rules; the classes above say where. The decision is the
  maintainer's (O-6).
- **R-2. The time for 1,500 characters depends on what they are and on the machine.** Prose passes with little
  margin, text full of codes does not, on this sandbox. "2 vCPU" is not a machine (O-7).
- **R-3. Long texts lose names when divided**, and nobody has measured real long texts. The long set and the three
  sizes of T-1897 answer; larger parts cost memory that the budget has (O-8).
- **R-4. The port of the rules differs from the prototype** where Go and Python disagree about letters and capitals.
  Parity is exact and on 8,000 texts; what the corpus does not contain is not proved.
- **R-5. The model cannot be rebuilt to the same bytes elsewhere.** Step A0 finds out before anything is built on it.
- **R-6. The source of the model disappears or changes.** A revision and four sums make a change fail the build; a
  removal stops it. O-11 is the answer if it happens.
- **R-7. Python packages with compiled code are a larger surface than the Go binary**, and the library has a
  telemetry client. Three packages, hashes, scans, no way out, no secret to lose.
- **R-8. A sidecar per pod** multiplies 330 MB and competes for the CPU that the autoscaler reads.
- **R-9. The lists favour Italian names**: 43 of the 50 first names of the holdout are in them. The final set, by
  another hand, is the first check.
- **R-10. CI time and cache**: 1.2 GB per cold build.

### Open points

**M** needs the maintainer; **T** is technical and follows the recommendation unless the maintainer objects.

| # | | Point | Recommendation |
|---|---|---|---|
| O-1 | M | A second published image, `ghcr.io/pandokos/pandokos-recognizer`, in Python, with `onnxruntime`, `tokenizers` and `numpy` as run-time dependencies of a published artefact | Accept: D-2. The Go binary gains no dependency |
| O-2 | M | The release workflow changes (a second image built, signed, attested, verified; the release page). Implementers are normally forbidden to touch it | Authorise step D4 of the plan, as one commit that the maintainer reviews line by line |
| O-3 | M | Notices. The model: MIT with the copyright line of its code repository (the hub repository has no licence file), and the base model `jhu-clsp/mmBERT-base`. The lists: six municipalities (CC BY 4.0) and Vittorio Veneto (IODL 2.0), ISTAT (CC BY), Tatoeba (CC BY 2.0 FR), Wikidata (CC0). Where they are shown | `/licenses` in both images, `names/NOTICE.md`, `docs/reference/notices.md`. The licence of each source is read and recorded in `sources.json` by the plan (C1); a source whose licence is not what `knowledge.py` says is left out and reported |
| O-4 | M | The lists of surnames are open data about real residents; some entries are the whole compound surname of one person. The project admits only invented personal data | Commit them: a surname alone identifies nobody, and they are published for reuse. Leave out the entries of more than three words (D-10). Stricter alternative: leave out surnames with one holder where a count exists, and measure the loss |
| O-5 | M | Who, other than the author of the rules, checks the sample and writes the final set (§7.1) | Decided: nobody is available; the sprint does it, in a separate context |
| O-6 | M | The gate on names: 94.5% reproduced, 95% asked | Let the sprint try rules on the tuning half only (D-16), measure once, and decide at closing between that figure, the alternative model and a stated lower figure |
| O-7 | M | What "1 s for 1,500 new characters on 2 vCPU" is measured on | State it in PSN-12 as: text of ordinary prose, the 95th percentile, on a named machine (the sprint proposes the class of the hosted runner and one small cloud server), with the figure for dense text reported beside it |
| O-8 | M | The size of a part. S-11 says "about 400 characters"; 400 loses 1.6 points of names against the whole text, 1,500 costs 400 MB of the 600 | Decide on the figures of T-1897 on the long set; if they confirm, 1,500 with 100 of overlap |
| O-9 | T | The HTTP server of the standard library, which its documentation does not recommend for hostile networks | Keep it: one caller, loopback or mutual TLS, strict limits and timeouts. If refused: `uvicorn` and `h11`, two more packages |
| O-10 | T | Helm: a sidecar, or a Deployment of its own with a network policy and certificates | Sidecar now (D-18); the Deployment when someone needs to scale it apart |
| O-11 | T, M if the fallback is taken | The model built in every image build from the hub, or built once and published by us as a signed artefact taken by digest | In the build (D-8). The fallback, a published artefact, needs the maintainer |
| O-12 | T | No `pandokos doctor` exists | Add none: `config check`, the two log lines and M90 say what a doctor would |
| O-13 | T | `www.istat.it` did not answer from the sandbox | The generator stops when a source does not answer; nobody substitutes a source silently |
| O-14 | T | The kind tests on a cluster are not extended; the chart is tested by rendering | Accept for 16.1; the kind suite takes 75 minutes already |

### Technical decisions on the open points (2026-12-23)

| # | Decision |
|---|---|
| O-9 | The server of the standard library, as recommended |
| O-10 | A sidecar, as recommended |
| O-11 | The model is built in the image build. The check of A0 passed between two environments on one machine; CI is the proof on another one. If it differs there, the fallback goes to the maintainer |
| O-12 | No `doctor` |
| O-13 | The generator stops when a source does not answer. `www.istat.it` refuses connections from the build environment and its licence could not be read, so the municipalities come from Wikidata (CC0), 7,929 names on 2026-12-23: the items that are an instance of Q747074 or of a subclass of it (a sparse municipality is one), with a label in Italian or in "mul", not dissolved, and not marked as a suppressed municipality (Q3685476) unless they are an instance of Q747074 with no end. The query is the `towns` address of `sources.json`. One source and one licence less to carry |
| O-14 | The chart is tested by rendering |

### Maintainer decisions on the open points (2026-12-23)

| # | Decision |
|---|---|
| O-1 | Accepted: the second published image, in Python, with the three packages; ADR 0102 with the content of the plan |
| O-2 | Authorised: step D4, one commit of its own |
| O-3 | Accepted: the lists and their notices, Vittorio Veneto under IODL 2.0 included. The licence of ISTAT is read in C3; if it does not allow this use, the source is left out and reported |
| O-4 | Accepted: the surnames are committed without the entries of more than three words |
| O-5 | No second person: the sprint checks the sample and writes the final set, and its result is the accepted outcome (§7.1) |
| O-6 | The figure measured is accepted if the lower end stays above 90%; the documentation states it as measured, beside the target of 95%. Under 90% the maintainer decides |
| O-7 | Accepted: PSN-12 is measured on ordinary prose, at the 95th percentile, on a named machine, with the figure for dense text beside it. The requirement is amended |
| O-8 | Chosen by the sprint on the figures of part F: the size that finds most names within the budget of memory and time. The maintainer is told which |

At closing: **O-6**, the lower end of the names is 93.2% on the final set and 94.5% on the holdout, so the figure is
accepted and no rule was added; **O-8**, 400 characters with 80 of overlap (§13).

## 13. As built

Closed on 2026-12-23 with [pull request 206](https://github.com/pandokos/pandokos/pull/206), after four rounds of
review. The image is that of model `sha256:e011d4690b2ac18b8eb6165eced478f41e335bcb3a1610c58dbdc876b065ca14`.

### Figures

Machine: a KVM virtual machine, Intel Xeon at 2.10 GHz (4 cores, AVX-512 and AMX), 15 GB, cgroup version 1. Times and
memory beside PostgreSQL and Pandokos: the three containers on CPUs 0 and 1 (4 GB in all, the recognizer 600 MB), the
client on CPUs 2 and 3, nothing else heavy running.

| Set | Names | Addresses | Harmless words |
|---|---|---|---|
| Final, 2,172 messages (1,090 names, 1,100 addresses) | 1,032 (94.7%), at least 93.2% | 1,065 (96.8%), at least 95.6% | 277 |
| Holdout, rules | 1,228 of 1,282 (95.8%), at least 94.5% | 986 of 999 (98.7%), at least 97.8% | 132 |
| Holdout, recognizer alone | 1,120 (87.4%), at least 85.4% | 532 (53.3%), at least 50.2% | 160 |
| Medical, 300 sentences | | | 76 |
| Alphabets, 200 messages | 56 (28.0%), at least 22.2% | | 0 |

Live answers of the holdout differ from the recorded ones in 0 of 2,767 texts.

By class, names on the final set: common first names 380 of 387, ordinary words 146 of 159, foreign 144 of 145, short
forms 136 of 157; first name alone 360 of 380, surname alone 226 of 242, both 303 of 315, surname first 143 of 153;
surname with a particle 123 of 134, foreign surname 145 of 147, lower-case surname 51 of 58, typing error 41 of 49;
messages as written 603 of 614, lower case 389 of 431, capitals 40 of 45. On the holdout: common 503 of 507, word 203
of 222, foreign 192 of 197, short 205 of 223, first 584 of 620, surname 125 of 133, both 384 of 387, surname first 135
of 142, lower-case surname 37 of 38, typing error 33 of 39, as written 693 of 701, lower case 500 of 538, capitals 35 of
43. Alphabets: Cyrillic 21 of 50, Greek 15, Chinese 15, Arabic 5.

| Long set, by parts | 400/80 | 800/100 | 1,500/100 |
|---|---|---|---|
| All 60 texts: names of 1,749; addresses of 150; harmless words | 1,720; 150; 541 | 1,718; 149; 465 | 1,717; 149; 454 |
| 20 of about 1,500: names of 117 | 115 | 116 | 115 |
| 20 of about 6,000: names of 466 | 457 | 459 | 458 |
| 20 of about 15,000: names of 1,166 | 1,148 | 1,143 | 1,144 |
| Name at each offset around two cuts | found at every one | found at every one | found at every one |

| Budget, p95 | 400/80 | 400/80, again | 800/100 | 1,500/100 |
|---|---|---|---|---|
| Memory peak | 347 MiB | 349 MiB | 376 MiB | 376 MiB |
| A chat message (85 characters), one after another | 85 ms | 72 ms | 87 ms | 86 ms |
| 4 callers; 8 callers | 365; 568 ms | 289; 501 ms | 269; 584 ms | 418; 621 ms |
| History of 1; 10; 50 messages | 132; 833; 3,282 ms | 74; 530; 2,299 ms | 83; 699; 3,002 ms | 126; 786; 4,248 ms |
| 1,500 characters of prose; of codes | 806; 2,820 ms | 687; 2,155 ms | 617; 2,949 ms | 730; 3,040 ms |
| 15,000 characters | 6,749 ms | 5,456 ms | 6,118 ms | 4,972 ms |
| Chat messages at 1, 2 a second | not tried | 86; 125 ms | not tried | not tried |
| Chat messages at 5 a second | 129 ms | not reached | 134 ms | 104 ms |

No request failed and the recognizer was never killed. At start it holds 321 MiB. Dense texts (T-1903, 2 CPUs,
600 MB): one text of 20,000 characters of emoji, Chinese or Korean ended `504` after 60 s, of Cyrillic 200 after 43 s,
of codes 200 after 36 s; five callers of 60,000 characters all `504`; peak 375 MiB.

The image is 224.6 MB gzipped and ready in 1.8 to 1.9 s.

### Verdict

**The gate on names (O-6): accepted, under the target.** The lower end is 93.2% on the final set and 94.5% on the
holdout: over the 90% the maintainer accepts, under the 95% of PSN-12. Addresses meet 95% on both. F3 was skipped: no
rule was added. The final set was prepared inside the project, apart from the rules, and no person checked it
or the sample.

**The size of the parts (O-8): 400 characters with 80 of overlap**, the default as it was. The three sizes find as many
names within the interval (1,720, 1,718, 1,717 of 1,749), and 400 takes less memory.

**Budget (PSN-12).** Memory: met, 376 MiB at most of 600 MB. 1,500 characters of prose within 1 s: met. A chat message
within 100 ms at the 95th percentile: **met only one at a time** (72 to 87 ms) and at 1 a second (86 ms); **missed from 2
a second** (104 to 134 ms at 2 to 5 a second) and with 4 or more callers. The largest useful load is 1 chat message a
second. Text full of codes: 2.2 to 3.0 s for 1,500 characters. Emoji and Chinese: about 130 characters a second, so
long texts of them end in `504` or in `timeout`.

### What was left of X-1 to X-3

- **X-1, a corpus like real messages.** Long texts: 1,720 of 1,749 names on the long set, which repeats six invented
  texts. Medicines and diseases: 76 harmless words in 300 sentences. Other alphabets: 56 of 200
  names, so they are **not covered**. The sample of 300 messages, judged apart from the rules by an automated process
  and by no person: 289 `ok`, 10 `unnatural`, 1 `wrong` (`holdout-0719`, one person marked as two; its effect on the figures
  is at most one or two names).
- **X-2, 95% at the lower end on messages written apart from the rules.** Not reached for names (93.2%).
- **X-3, the small server.** Memory fits beside PostgreSQL and Pandokos; histories and callers are in the table;
  a name at each offset around two cuts is found and the three sizes of part give equal
  names on the long set, which was not read undivided; the largest useful load is 1 chat message a second within 100 ms.

### Changed by the review

A part was bounded in characters only, and the image of before was killed for memory on long texts of emoji, Chinese or
Korean: a part of more than 512 tokens is now divided again, announced as `part_tokens` (§5.1, T-1903). A connection
carries one request, read within 10 s, with at most 256 connections and 32 bodies in reading; a request line with no version is refused instead of
failing in the handler. T-R176 covers every data file under `test/recognizer`. The chart takes `model_digest` and
`request_timeout` with the sidecar in topology `split`. The figures above are of the image after these changes; its
recorded answers for the four sets are those of before, byte for byte.

### Deviations from the design and the plan

- **Lists** (§5.4): the municipalities come from Wikidata, not ISTAT, which did not answer and whose licence was not
  read; the query takes subclasses and the label language `mul`; entries damaged by a source's encoding are left out.
  The lists changed once after the model was built, so the vocabulary (58,771 entries) and the digest changed with them.
- **Vocabulary**: the command that wrote it is in the commit message, not in ADR 0102.
- **Locks**: both `requirements.txt` are written by `uv pip compile`, not by the tool of the SDK's file.
- **Rules** (§5.5): the expressions run on a copy of the text with one byte a character; hand-written texts on which
  the two languages could differ close the edge set.
- **Client** (§5.3): a cancelled context is `timeout`; its connections carry one request, are not read before it is
  written and speak HTTP/1.1 alone, so that bytes a server sends unasked reach no log (added while building).
- **Server** (§5.1, §5.2): one request of a connection, the bound on reading and the bound in tokens (review).
- **Chart** (§5.7): no readiness probe on the sidecar; its API listens on loopback; its address is a variable of the
  gateway container; in topology `split` the other keys of the recognizer are refused, but for the two of the review.
- **Images and CI**: the product's image carries `/licenses/NOTICE.md` of the lists; the recognizer's image holds
  `model.lock`; the job `recognizer` is its own job and the override's test runs only there; on a hosted
  runner the tests against the image take more than 50 minutes in a row, so they run in three groups side by side, of 60
  minutes at most each, where the plan set 30 for one job.
- **Tests**: T-R's and earlier tests adjusted for 92 instruments, the chart's `ci` cases, the probe test's roles and
  the scan of formatted bodies (each in its own commit). `gen` has no `sample` command: the sample is committed and
  frozen, and a test holds its shape. The long set keeps its capitals and has 20 texts of each length. The numbers and
  postcodes of the final set's addresses are the generator's own; the material's `common` first names are the ordinary
  words. T-1897 asks each long text once. The budget takes the size of the parts from the environment and tries rates
  under 5. T-1903 is added, and accepts `504`.

### Not run, and not verified

- A Docker build that downloads, on the machine of the measures: the recognizer's image was built there with the model and the packages made on the host (`--build-context`); the product's image for T-1899 and
  T-1900 with a binary built on the host and a throwaway Dockerfile outside the repository. CI runs the real builds: on a hosted runner the build that
  downloads gives a model with the digest of `model.lock`.
- arm64: CI builds the image and nobody has run it; the model's bytes made on another processor are not verified.
- The release workflow for the second image, which runs only at a release.
- The figures of time and memory after the last two changes of the review (connections, bodies and headers in
  reading), which do not touch the analysis.
- The full test suite: CI runs it on the pull request.
