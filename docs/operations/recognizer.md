# The recognizer of personal data

Names of people and addresses cannot be found by patterns. The recognizer is a second container that says where
they are in a text: a small statistical model behind a versioned HTTP [contract](../reference/recognizer-contract.md),
published as `ghcr.io/pandokos/pandokos-recognizer` from release v0.7
([ADR 0102](../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md)). It is
optional and off by default. The image is published for amd64 and arm64; **the arm64 image has not been run by us**: it
is built, and nothing of it was tested.

## What it is and is not

- A process that takes a list of texts and returns positions, kinds and scores. It has no database, no key and no
  tenant, and writes no file. It is not part of Pandokos's binary and never calls it.
- A model for **Italian**. Coverage is not complete: see the [figures](#coverage-and-resources). A name it misses
  stays in clear.
- **The direct API and protected model calls use it.** Pandokos asks the recognizer for its description
  (`GET /v1/info`) at start and every 30 s, and sends it the texts of `protect` calls of the
  [pseudonymization guide](pseudonymization.md) and of [protected model calls](protected-calls.md). Under a
  [policy](pseudonymization.md#14-policies) it is asked only if the policy protects names; a policy without names does
  not need it.
- Without `pseudonymization.recognizer.address` there is no client, no probe, no metric and no log line, and the
  installation is as it was.
- It is **not part of readiness**: a recognizer that is down does not stop Pandokos or take it out of service.

## With and without it

| | Without a recognizer | With one |
|---|---|---|
| `protect` with `detect: all`, the default | `409 recognizer_not_configured` | finds names and addresses |
| `protect` with `detect: known` | known and declared values only; **an undeclared name stays in clear** | the same |
| Writing a policy that lists `name` | `409 recognizer_not_configured` | accepted |
| A policy without `name` and `address` | works | works, and does not ask it |
| A recognizer that is down, for a model call under a policy with `name` | | `503 protection_unavailable`: nothing is sent |

## Installing it with Compose

`deploy/compose/recognizer/compose.yaml` is an override of the [Compose reference](compose.md). From
`deploy/compose`:

```sh
./setup.sh
docker compose -f compose.yaml -f recognizer/compose.yaml up -d --wait
```

It adds the service `recognizer`, read-only, with no capabilities, no published port and `mem_limit: 600m`, on a
network marked `internal` that only `pandokos` joins, and sets on `pandokos`
`PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=http://recognizer:8090` and `..._LOCAL_NETWORKS` to the network's
subnet. `PANDOKOS_RECOGNIZER_SUBNET` (default `172.31.254.0/29`) moves the network if it collides with another;
`PANDOKOS_RECOGNIZER_IMAGE` chooses the image (`make recognizer-image` builds `pandokos-recognizer:local`).
Pandokos does not wait for the recognizer to start. `pandokos` logs `recognizer available` when it answers.

## Installing it with the chart

```yaml
recognizer:
  enabled: true
```

The chart adds a **sidecar** to the pods that serve the gateway or the administration API (`gateway` and `admin` with
topology `split`, or `single`; never the `worker`), listening on `127.0.0.1:8090`, and sets
`pseudonymization.recognizer.address` on the container beside it: no
certificate and no network rule. Values: `recognizer.image.{repository,tag,digest,pullPolicy}`,
`recognizer.resources` (by default a request of 1 CPU and 600 MiB, a memory limit of 600 MiB, no CPU limit) and
`recognizer.env`, which takes `RECOGNIZER_THREADS`, `RECOGNIZER_QUEUE`, `RECOGNIZER_PART_CHARS` and
`RECOGNIZER_PART_OVERLAP`. Each pod with the sidecar loads the model once. With no CPU limit the threads default to every CPU
of the node that the pod may use: set `RECOGNIZER_THREADS` to what you give it.

- `config.pseudonymization.recognizer.address` is refused with `recognizer.enabled`: the chart sets it.
- With topology `split`, `config.pseudonymization.recognizer.model_digest` and `.request_timeout` become environment
  variables of the gateway and administration containers and are left out of the file that every role reads. The chart
  refuses the other keys of the section there: the worker has no address and would not start with them.
- The `admin` pods of `split` have the sidecar because the direct API of
  [pseudonymization](pseudonymization.md#3-setting-it-up) runs there. The price is 600 MiB more memory and, by default,
  a request of 1 CPU more in each of them.
- The sidecar has a liveness probe on `:8091` and **no readiness probe**, on purpose: a recognizer that loads or is
  slow must not take its pod out of service. A pod is still not ready while one of its containers is stopped, so
  a recognizer that is killed, for example for memory, takes its pod out of the Service until it has restarted.
- In a pod the recognizer shares the network of Pandokos, and the network policies of the gateway and the
  administration pods let it reach the internet on 443: see [no way out](#no-way-out).

## A recognizer on another host

Over another host the connection is `https` with **mutual TLS**, and a plain `http` address is refused unless it is
loopback or inside `pseudonymization.recognizer.local_networks`.

On the recognizer's host, three files (all three or none), readable by user 65532:

| Variable | File |
|---|---|
| `RECOGNIZER_TLS_CERT_FILE` | the server's certificate, with the name or address that Pandokos uses |
| `RECOGNIZER_TLS_KEY_FILE` | its key |
| `RECOGNIZER_TLS_CLIENT_CA_FILE` | the authority that signed Pandokos's client certificate |

```sh
docker run -d --read-only --cap-drop ALL --security-opt no-new-privileges --memory 600m \
  -p 8090:8090 -v "$PWD/tls:/tls:ro" \
  -e RECOGNIZER_TLS_CERT_FILE=/tls/server.crt \
  -e RECOGNIZER_TLS_KEY_FILE=/tls/server.key \
  -e RECOGNIZER_TLS_CLIENT_CA_FILE=/tls/client-ca.crt \
  ghcr.io/pandokos/pandokos-recognizer:<version>
```

The API then requires a client certificate signed by that authority, TLS 1.2 or later; the health listener `:8091`
stays plain and serves only the two health paths.

On Pandokos, three files too:

```yaml
pseudonymization:
  recognizer:
    address: https://recognizer.internal:8090
    tls:
      ca_file: /etc/pandokos/recognizer/ca.crt
      client_cert_file: /etc/pandokos/recognizer/client.crt
      client_key_file: /etc/pandokos/recognizer/client.key
```

The client certificate and key are required with `https`; `ca_file`, when set, is the only authority trusted for the
recognizer, and without it the roots of outbound connections. The files are read at start, on both sides. The
connection goes through the egress guard with a transport of its own: no proxy, no redirect, the forbidden addresses
refused, and the check made on the address dialled. In the chart, mount the files with `extraVolumes` and allow the
destination in `networkPolicy.egress.extra`. Keep the recognizer's host [without a way out](#no-way-out).

## Variables of the recognizer

All optional. An invalid value stops the start with a line that names the variable and not its value.

| Variable | Default | Accepted |
|---|---|---|
| `RECOGNIZER_ADDRESS` | `0.0.0.0:8090` | host and port of the API |
| `RECOGNIZER_HEALTH_ADDRESS` | `0.0.0.0:8091` | host and port of the health listener |
| `RECOGNIZER_THREADS` | the CPUs the container may use, a quota included | 1 to 1024 |
| `RECOGNIZER_QUEUE` | 16 | requests that may wait, 1 to 256 |
| `RECOGNIZER_PART_CHARS` | 400 | characters of a part of a long text, 50 to 4000 |
| `RECOGNIZER_PART_OVERLAP` | 80 | characters two parts share, 0 to 4000 and less than half of a part |
| `RECOGNIZER_TLS_CERT_FILE`, `RECOGNIZER_TLS_KEY_FILE`, `RECOGNIZER_TLS_CLIENT_CA_FILE` | none | together: mutual TLS |

The image also sets `ORT_DISABLE_TELEMETRY=1`.

## Keys of Pandokos

Installation settings of `serve`, checked by `pandokos config check`
([configuration reference](configuration.md)). Any of them set without the address is an error; no message quotes an
address or a file.

| Key | Default | Meaning |
|---|---|---|
| `pseudonymization.recognizer.address` | none | `http` or `https`, a host and an optional port; empty: no recognizer. For the roles `gateway` and `admin` |
| `pseudonymization.recognizer.local_networks` | none | networks, on the same host, on which `http` is accepted besides loopback |
| `pseudonymization.recognizer.tls.ca_file` | none | the only authorities trusted for the recognizer; `https` only |
| `pseudonymization.recognizer.tls.client_cert_file`, `.tls.client_key_file` | none | required with `https`, refused with `http` |
| `pseudonymization.recognizer.request_timeout` | `10s` | one request, connection included, 100ms to 120s |
| `pseudonymization.recognizer.max_request_bytes` | 262144 | a larger body is refused before anything is sent, 1024 to 1048576 |
| `pseudonymization.recognizer.model_digest` | none | when set, the only model accepted |

## What the logs and the metrics say

Pandokos writes four lines ([log reference](../reference/logs.md)): `recognizer available` (model, digest, contract),
`recognizer unavailable` (the outcome, once for each change), `recognizer model changed` (with no digest pinned) and
`recognizer request failed` (request ID, outcome, status). Three instruments
([metrics reference](../reference/metrics.md)): `pandokos.recognizer.up` (M90, 1 when the last probe passed),
`pandokos.recognizer.requests` (M91) and `pandokos.recognizer.duration` (M92), by outcome. M91 and M92 count the
requests that analyze texts, those of `protect`; the probes are not counted.

The recognizer writes JSON lines to standard output: `recognizer started` (model, digest, threads, queue and
parts), `request` for each request of the API (the request ID, the path, the status, the error code, `duration_ms`
and `queue_ms`; a probe of Pandokos writes one every 30 s), `recognizer stopping`, and at level error
`recognizer did not start`, `request failed` and `connection failed`, with the class of the exception and never its
message. No line holds a text, a size or a count. It has no metrics endpoint.

## Limits, and what the caller sees

| Limit | Value | Beyond it |
|---|---|---|
| Body | 1 MiB (Pandokos's own: `max_request_bytes`, 256 KiB) | `413 too_large`; in Pandokos `too_large`, nothing sent |
| Texts of a request | 256 | `413 too_large` |
| Characters of one text, of all texts | 20,000 and 60,000 | `413 too_large` |
| Requests waiting | `RECOGNIZER_QUEUE` (16), besides the one served | `503 overloaded`, `Retry-After: 1` |
| Time of a request | `timeout_ms`, 30 s without it | `504 timeout` |
| Reading a request | 10 s from the connection, of which 3 s for the TLS handshake and the headers | the connection is closed |
| Request line and headers | 32 KiB together | `400 invalid_request` |
| In reading at one time, on each listener | 256 connections and 32 bodies | `503 overloaded` without reading, `Retry-After: 1`; far over it, the connection is closed with no answer |
| Requests of a connection | 1 | the answer says `Connection: close` |
| Tokens of one run of the model | 512, special tokens included | the part is divided again: nothing is refused |

The client does not retry or split a request. One text is analysed at a time, part by part: a short message waits for
one part of a long text, not for all of it. A part is bounded in characters and in tokens: a character of Italian is
about a quarter of a token, one of Chinese about three and an emoji about four, so without the second bound the memory
of a run would depend on the writing. Text of many tokens is slower, in proportion.

## No way out

The inference library of the recognizer (ONNX Runtime) ships a **telemetry client** that uploads to a service of its
maker. It is switched off twice in the image (`ORT_DISABLE_TELEMETRY=1`, and a call of the library before the model is
loaded), and the third measure is the network: the recognizer needs no outbound connection at all, so give it none.
The Compose override does it with an internal network, and a test against the image (T-1892) checks that no
connection leaves. In a pod the recognizer shares Pandokos's network, which reaches providers: there the two switches
and that test are the defence. On another host, block its outbound traffic.

## Another engine

Anything that answers the [contract](../reference/recognizer-contract.md) can be the recognizer: point
`pseudonymization.recognizer.address` at it. See what the contract asks and which tests it must pass.

## Verifying the image

The release page states the image's digest and the name and digest of its model. Verify signature, SBOM attestation
and provenance as for the first image ([verifying a release](container.md#verifying-a-release)) and run it by digest.
The image carries the labels `org.pandokos.recognizer.model.{name,digest,source,revision}`, and the model's digest
there, in `/v1/info` and in `recognizer/model.lock` is the same. `/licenses` holds the notices
([notices](../reference/notices.md)). Pin the model in Pandokos with `pseudonymization.recognizer.model_digest`.

The image is about 225 MB compressed (224.6 MB, gzipped) and ready in about 2 s. It runs as user 65532 on a
distroless base with no shell, accepts a read-only root file system and needs no volume.

## Coverage and resources

**Coverage**, of the prototype's rules on the answers of the built image, on the holdout (2,767 invented messages;
the Go rules are held to the prototype's by a parity test). A value counts only if fully covered; "at least" is the
lower end of the 95% confidence interval.

| Model `rizzo-pii-0.3b-it-q8` | Found | At least |
|---|---|---|
| Names of people | 1,228 of 1,282 (95.8%) | 94.5% |
| Addresses | 986 of 999 (98.7%) | 97.8% |
| Harmless words marked | 132 | |

The target is 95% at the lower end. The maintainer accepted the measured figure as long as the lower end stays above
90%. The holdout was written by the same person as the rules, with most of the names in the lists, so it compares
solutions and does not predict the coverage of an installation.

**The final set** was prepared inside the project, apart from the rules, and **no person checked it**. The
sample of the corpus was judged by an automated process, and by no person: of 300 messages, 289 were judged right, 10 unnatural and 1
wrong (one person marked as two), whose effect on the figures is at most one or two names.

<!-- figures measured at the closing of the sprint: begin -->
### Figures measured at the closing of the sprint

Measured on 2026-12-23 on one machine: a KVM virtual machine, Intel Xeon at 2.10 GHz (4 cores, AVX-512), 15 GB. The
speed measures ran PostgreSQL, Pandokos and the recognizer on the same 2 CPUs (4 GB in all, the recognizer limited to
600 MB), with the client on the other two and nothing else heavy running. The times of another machine differ; on
this one they differed by up to a third between runs.

**Coverage**, live answers of the image corrected by the Go rules. "At least" is the lower end of the 95% interval.

| Set | Names | Addresses | Harmless words marked |
|---|---|---|---|
| Final set, 2,172 messages | 1,032 of 1,090 (94.7%), at least 93.2% | 1,065 of 1,100 (96.8%), at least 95.6% | 277 |
| Holdout, 2,767 messages | 1,228 of 1,282 (95.8%), at least 94.5% | 986 of 999 (98.7%), at least 97.8% | 132 |
| 60 long texts of 1,500 to 16,000 characters | 1,720 of 1,749 (98.3%), at least 97.6% | 150 of 150, at least 97.5% | 541 |
| 300 sentences with medicines and diseases, no names | | | 76 |
| 200 names in Cyrillic, Greek, Arabic, Chinese writing | **56 of 200 (28%)**, at least 22.2% | | 0 |

- On the final set the weakest classes of names are lower-case messages (389 of 431), lower-case surnames (51 of 58),
  typing errors (41 of 49) and short forms (136 of 157).
- **Names in other alphabets are mostly missed**: Arabic 5 of 50, Greek 15, Chinese 15, Cyrillic 21.
- The long set repeats six texts with other people in them, and was not read undivided: it compares sizes of parts, and
  does not say how long texts of an installation are read. A name set at each offset around two cuts was always found.

**Size of the parts: 400 characters with 80 of overlap**, the default. Parts of 800 and 1,500 were measured too: on the
long set 1,718 and 1,717 names against 1,720, 149 of 150 addresses, 465 and 454 harmless words against 541; memory
376 MiB against 347; times within the variation between runs. The names are equal within the interval, so the size
with less memory is kept. Larger parts mark fewer harmless words in long texts.

**Memory**, limit 600 MB: 321 MiB once ready; peak 347 to 376 MiB under the loads below; 375 MiB with five callers at
once sending 60,000 characters of emoji, Chinese, Korean, Cyrillic and codes each. The container was never killed.

**Time**, 95th percentile, with parts of 400 characters (two runs):

| Load | p95 |
|---|---|
| A chat message of 85 characters, one after another | 72 and 85 ms |
| The same at 1, 2 and 5 a second | 86 ms, 125 ms, 129 ms |
| The same from 4 and from 8 callers at once | 289 to 365 ms, 501 to 568 ms |
| A request with 1, 10, 50 such messages | 74 to 132 ms, 0.5 to 0.8 s, 2.3 to 3.3 s |
| 1,500 characters of prose | 0.69 to 0.81 s |
| 1,500 characters of codes | 2.2 to 2.8 s |
| 15,000 characters of prose | 5.5 to 6.7 s |

**Largest useful load** for a chat message under 100 ms at the 95th percentile: **1 a second**. From 2 a second it was
over 100 ms (104 to 134 ms in the runs), although no request failed.

**Text of many tokens is much slower.** On 2 CPUs about 130 characters of emoji or Chinese are read in a second: a
single text of 20,000 such characters did not end within 60 s (`504`), and cannot end within the largest
`timeout_ms`, 120 s. With Pandokos's default `request_timeout` of 10 s, about 1,200 of them can be analysed; text of
Italian is read some twenty times faster.

**Image**: 224.6 MB gzipped, ready in 1.8 to 1.9 s on 2 CPUs.
<!-- figures measured at the closing of the sprint: end -->
