# The recognizer of personal data

The recognizer is a second container that says where the personal data is in a text: names, addresses, e-mail
addresses, phone numbers, cards, national codes and more. **Pandokos finds nothing by itself**: it replaces what the
recognizer finds, what a scope already knows and what a tenant's own expressions and terms describe. It is a small
statistical model and rules written as data, behind a versioned HTTP [contract](../reference/recognizer-contract.md),
published as `ghcr.io/pandokos/pandokos-recognizer`
([ADR 0113](../adr/0113-the-recognizer-finds-and-pandokos-replaces.md)). It is optional and off by default. The image
is published for amd64 and arm64; **no figure on this page is of arm64**.

## What it is and is not

- A process that takes texts and returns positions and kinds. It has no database, no key and no tenant, and writes no
  file. It is not part of Pandokos's binary and never calls it.
- It finds nineteen [kinds](pseudonymization.md#the-kinds) in five languages (de, en, es, fr, it) and six countries
  (DE, ES, FR, GB, IT, US). Coverage is not complete: see the [figures](#coverage-and-resources). A value it misses
  stays in clear.
- **A card or a bank account is found in full as it is usually written**: with nothing, or one space, point, hyphen or
  line end, between its characters. With two separators between the groups, a slash, zero-width or full-width
  characters it may be found in part or not at all.
- **The direct API and protected model calls use it.** Pandokos reads its catalogue (`GET /v2/info`) at start and every
  30 s, and sends it the texts of `protect` calls of the [pseudonymization guide](pseudonymization.md) and of
  [protected model calls](protected-calls.md), with the kinds of the [policy](pseudonymization.md#14-policies), the
  [language and country](pseudonymization.md#language-and-country), and the places of the name words the scope knows,
  which it judges. A policy with no kinds asks it only about those words.
- Without `pseudonymization.recognizer.address` there is no client, no probe, no metric and no log line, and nothing
  new is found.
- It is **not part of readiness**: a recognizer that is down does not stop Pandokos or take it out of service.
- It must be the recognizer of the same release as Pandokos. One that speaks another version of the contract is not
  used: calls that need it are refused and the log says `contract_mismatch`. Upgrade both images together.

## With and without it

| | Without a recognizer | With one |
|---|---|---|
| Values the scope knows or you declared; your expressions and terms | replaced | replaced |
| A value nobody declared, of any kind (an e-mail address and a card number too) | **stays in clear** | replaced, if the policy lists its kind |
| A known name word that is also an ordinary word ("Rosa") | always replaced | the recognizer says which it is |
| Writing a policy that lists a kind | `409 recognizer_not_configured` | accepted, if the recognizer lists the kind |
| A policy with `kinds: []` | works | works, and asks it only about known name words |
| A call under a policy that lists a kind | refused: `409 recognizer_not_configured`, or `503 protection_unavailable` for a model call | |
| A recognizer that is down, for a call that needs it | | refused: `503`, nothing is sent |

## Installing it with Compose

`deploy/compose/recognizer/compose.yaml` is an override of the [Compose reference](compose.md). From
`deploy/compose`:

```sh
./setup.sh
docker compose -f compose.yaml -f recognizer/compose.yaml up -d --wait
```

It adds the service `recognizer`, read-only, with no capabilities, no published port and `mem_limit: 1000m`, on a
network marked `internal` that only `pandokos` joins, and sets on `pandokos`
`PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=http://recognizer:8090` and `..._LOCAL_NETWORKS` to the network's
subnet. `PANDOKOS_RECOGNIZER_SUBNET` (default `172.31.254.0/29`) moves the network if it collides with another;
`PANDOKOS_RECOGNIZER_IMAGE` chooses the image (`make recognizer-image` builds `pandokos-recognizer:local`).
Pandokos does not wait for the recognizer to start. `pandokos` logs `recognizer available` when it answers.

Give the container its 1,000 MB: one with less can be killed for memory, and every call that needs it is then refused
until it is back.

## Installing it with the chart

```yaml
recognizer:
  enabled: true
```

The chart adds a **sidecar** to the pods that serve the gateway or the administration API (`gateway` and `admin` with
topology `split`, or `single`; never the `worker`), listening on `127.0.0.1:8090`, and sets
`pseudonymization.recognizer.address` on the container beside it: no
certificate and no network rule. Values: `recognizer.image.{repository,tag,digest,pullPolicy}`,
`recognizer.resources` (by default a request of 1 CPU and 1,000 MiB, a memory limit of 1,000 MiB, no CPU limit) and
`recognizer.env`, which takes `RECOGNIZER_THREADS` and `RECOGNIZER_QUEUE`. Each pod with the sidecar loads the model once. With no CPU limit the threads default to every CPU
of the node that the pod may use: set `RECOGNIZER_THREADS` to what you give it.

- `config.pseudonymization.recognizer.address` is refused with `recognizer.enabled`: the chart sets it.
- With topology `split`, `config.pseudonymization.recognizer.digest` and `.request_timeout` become environment
  variables of the gateway and administration containers and are left out of the file that every role reads. The chart
  refuses the other keys of the section there: the worker has no address and would not start with them.
- The `admin` pods of `split` have the sidecar because the direct API of
  [pseudonymization](pseudonymization.md#3-setting-it-up) runs there. The price is 1,000 MiB more memory and, by default,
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
docker run -d --read-only --cap-drop ALL --security-opt no-new-privileges --memory 1000m \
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
| `RECOGNIZER_TLS_CERT_FILE`, `RECOGNIZER_TLS_KEY_FILE`, `RECOGNIZER_TLS_CLIENT_CA_FILE` | none | together: mutual TLS |

The image also sets `ORT_DISABLE_TELEMETRY=1`. The variables `RECOGNIZER_PART_CHARS` and `RECOGNIZER_PART_OVERLAP` of
version 0.7 are not read: the size of the parts of a long text is fixed.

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
| `pseudonymization.recognizer.digest` | none | when set, the only recognizer accepted: `sha256:` and 64 hexadecimal digits |

## What the logs and the metrics say

Pandokos writes four lines ([log reference](../reference/logs.md)): `recognizer available`, `recognizer unavailable`
(the outcome, once for each change), `recognizer changed` (with the two digests) and `recognizer request failed`
(request ID, outcome, status). Three instruments ([metrics reference](../reference/metrics.md)):
`pandokos.recognizer.up` (M90, 1 when the last probe passed), `pandokos.recognizer.requests` (M91) and
`pandokos.recognizer.duration` (M92), by outcome. M91 and M92 count the requests that analyze texts, those of
the direct API and those of protected model calls; the probes are not counted.

The recognizer writes JSON lines to standard output: `recognizer started` (digest, model, threads and queue),
`request` for each request of the API (the request ID, the path, the status, the error code, `duration_ms` and
`queue_ms`; a probe of Pandokos writes one every 30 s), `recognizer stopping`, and at level error
`recognizer did not start`, `request failed` and `connection failed`, with the class of the exception and never its
message. No line holds a text, a size or a count. It has no metrics endpoint.

## The digest: pinning the recognizer

The catalogue and every answer carry a **digest**: one SHA-256 of everything an answer depends on (the model, the rules,
the lists, the code and the packages). Set `pseudonymization.recognizer.digest` to accept only that recognizer. With
another digest nothing of an answer is used, and calls that need the recognizer are refused with the outcome
`digest_mismatch`. Without a pin, another digest is accepted, logged as `recognizer changed`, and what Pandokos
remembered of the answers is forgotten. Read the digest from `GET /v2/info`, or from
`pandokos pseudonymization kinds`. A new release of the recognizer has another digest: change the pin with the image.
**This digest is what the recognizer says of itself**: the pin stops a mix-up, such as the image of another release, and
not a hostile image, which can say any digest. Against that one run the image by its own digest
([verifying the image](#verifying-the-image)).
The key of version 0.7 that pinned the model is gone ([upgrade guide](upgrade.md#removed-in-v100)).

## Limits, and what the caller sees

| Limit | Value | Beyond it |
|---|---|---|
| Body | 1 MiB (Pandokos's own: `max_request_bytes`, 256 KiB) | `413 too_large`; in Pandokos `too_large`, nothing sent |
| Texts of a request | 256 | `413 too_large` |
| Characters of one text, and of all the texts of a request | 20,000 | `413 too_large` |
| Places asked about in a request | 4,096 | `413 too_large` |
| Requests waiting | `RECOGNIZER_QUEUE` (16), besides the one served | `503 overloaded`, `Retry-After: 1` |
| Time of a request | `timeout_ms`, 30 s without it | `504 timeout` |
| Reading a request | 10 s from the connection, of which 3 s for the TLS handshake and the headers | the connection is closed |
| Request line and headers | 32 KiB together | `400 invalid_request` |
| In reading at one time, on each listener | 256 connections and 32 bodies | `503 overloaded` without reading, `Retry-After: 1`; far over it, the connection is closed with no answer |
| Requests of a connection | 1 | the answer says `Connection: close` |

Pandokos asks about a text twice at most: what it holds of the kinds of the policy, and then, with no kind, whether the
name words that a scope knows are names where the first answer found nothing. Pandokos cuts long texts into parts of at most 3,000 characters that share 200, and asks them in batches, so a call of
the direct API or of a model can be larger than one request of the recognizer. **In a text over 3,000 characters, a single value longer than 200
characters, a long address or a secret of several lines for example, can stand where the text is cut: then the recognizer reads it in pieces only, and
may not find it.** It does not retry. What was answered is
remembered for one hour, encrypted, in the memory of the process: a call of a protected model that ends for lack of
time gets further when it is made again. A text of many tokens for each character (emoji, Chinese) is several times
slower than prose, and the slowest are digits or signs that stand each apart. A part that cannot be read in the time of
a request (`request_timeout`) refuses the call, and making the call again does not help: nothing of that part is kept.

A request whose caller went away keeps its place in the queue until it is served or its own time has passed, so the
queue can be full of requests that nobody waits for.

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
there, in `/v2/info` (`model.digest`) and in `recognizer/model.lock` is the same. `/licenses` holds the notices
([notices](../reference/notices.md)). To pin what Pandokos accepts, use the [digest](#the-digest-pinning-the-recognizer)
of the catalogue, which is not the model's.

The image is 973 MB on disk and 357 MB compressed. It runs as user 65532 on a distroless base with no shell, accepts a
read-only root file system and needs no volume.

## Coverage and resources

**The measured kinds and the two Italian sets** were measured by CI on 2027-01-01, on the image that it built from the pull request at commit `68665f0f`, merged with `main`,
`sha256:5cd418dce1877647452bb04d829b76009b4fe4764c0005632cf636832be70320`.

**The declared kinds, the times and the memory** were measured on the same day on the reference machine of release 1.0, a virtual machine in the cloud (Intel Xeon at 2.30 GHz,
4 CPUs, 16 GB, no swap), with the container held to 2 CPUs and 1,000 MB, on the image `sha256:d99c80ab784e4e443422a7f8e7ca4cde23f6deb437a0494f3a50effe2960e19b`, which has the same files of the recognizer. With `numpy` 2.6.0, which came
after both images, CI gave the same figures of the measured kinds, and two of the runs of the times and one of the memory are with it.

**The texts are invented and written inside the project**, 16,087 of them, and no native speaker reviewed them: the figures compare solutions
and do not predict what an installation will see.

**Measured kinds**, asked together. Each cell is the share of values replaced, then the share of harmless words marked,
both in 100. A value is replaced when every letter and digit of it lies in findings.

| Kind | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| `person` | 99.4 / 0.96 | 99.8 / 0.33 | 99.8 / 0.27 | 94.3 / 0.66 | 96.5 / 0.98 | 99.2 / 0.54 |
| `address` | 97.6 / 1.87 | 99.6 / 0.50 | 98.1 / 0.47 | 99.2 / 1.50 | 98.4 / 1.69 | 99.2 / 1.38 |
| `place` | 97.6 / 0.29 | 99.2 / 0.25 | 100.0 / 0.20 | 99.6 / 0.23 | 98.8 / 0.16 | 98.8 / 0.26 |
| `email` | 100.0 / 0.10 | 100.0 / 0.14 | 100.0 / 0.15 | 100.0 / 0.07 | 100.0 / 0.07 | 100.0 / 0.12 |
| `phone` | 100.0 / 0.41 | 100.0 / 0.63 | 99.6 / 0.84 | 100.0 / 0.31 | 100.0 / 0.41 | 100.0 / 0.48 |
| `card` | 100.0 / 0.56 | 100.0 / 0.63 | 100.0 / 0.54 | 100.0 / 0.34 | 100.0 / 0.50 | 100.0 / 0.45 |
| `id_code` | 99.4 / 1.30 | 98.2 / 0.34 | 100.0 / 0.35 | 99.6 / 1.19 | 99.8 / 1.42 | 99.0 / 1.10 |
| `tax_code` | 99.6 / 0.00 | 100.0 / 0.07 | 100.0 / 0.00 | 100.0 / 0.03 | 100.0 / 0.00 | 98.8 / 0.00 |
| `vat` | 99.2 / 0.01 | 96.3 / 0.01 | | 99.2 / 0.02 | 99.6 / 0.01 | 99.2 / 0.09 |

**The other kinds are declared.** On the same texts, with all nineteen kinds asked, the share replaced was, from the
worst language to the best: `date` 74.8 to 90.1, `organization` 78.3 to 95.8, `account` 98.4 to 100.0, `coordinates`
73.2 to 83.9, `vehicle` 82.7 to 100.0, `bank_account` 97.2 to 100.0, `secret` 96.9 to 99.6, `network_address` and `url` 100.0,
`identity_document` 97.1 to 100.0. The share with the right label is much lower for some,
for example 11.2 to 59.3 for `organization`. Nothing is promised of them.

**On the two Italian sets of version 0.7**, asked for names and addresses:

| Set | Names | Addresses | Harmless words marked |
|---|---|---|---|
| Holdout | 1,221 of 1,282 (0.7: 1,228) | 989 of 999 (0.7: 986) | 501 (0.7: 132) |
| Final | 1,034 of 1,090 (0.7: 1,032) | 1,077 of 1,100 (0.7: 1,065) | 655 (0.7: 277) |

Names and addresses are as in version 0.7. **Two to four times as many harmless words are marked**: a harmless word
replaced by a token costs the model some meaning and is restored in the answer.

**Time**, at the 95th percentile on 2 vCPU of the machine above, measured kinds, `it` and `IT`, over nine runs, one request after another:

| Load | p95 |
|---|---|
| A chat message of 85 characters | 34 to 56 ms |
| A chat message of 200 characters | 64 to 99 ms |
| 1,500 characters of prose | 297 to 510 ms |
| 1,500 characters of codes | 1.5 to 2.6 s |
| 20,000 characters of prose | 5.1 to 8.4 s |
| Chat messages of 85 characters, at 1, 2 or 5 a second | 38 to 65 ms |

**These times depend on the machine.** On the one of CI (AMD EPYC 7763, 2 CPUs for the recognizer), with the image that CI built, the
first five loads took 101 ms, 204 ms, 1.1 s, 4.9 s and 16.6 s, in the order of the table. Measure on yours: `make recognizer-budget`.

With every kind, 20,000 characters of prose took from 16 to 28.5 s, with an earlier build on an Intel Xeon at 2.60 GHz: send less text where the time matters.

**Memory**, limit 1,000 MB: the container was never killed. With five callers each sending a request at the limit, of text of many tokens, the peak of the server
itself was at most 852 MiB and that of the whole container 976 MiB; the five requests were refused for lack of time.
