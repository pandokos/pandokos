# 0102. The recognizer: a second container, its contract, the model and how it was chosen

- Status: accepted
- Date: 2026-12-23

Records decisions S-7 and S-11 of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md); requirement PSN-12;
sprint 16.1. Refines [ADR 0018](0018-supply-chain.md), [ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md) and
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md). The guide is the
[recognizer guide](../operations/recognizer.md).

## Context

Names of people and addresses cannot be found by patterns: the module `pseudonymization` needs a statistical model.
The product's image is a static Go binary on a base with no C library. The first integrator runs on 2 vCPU and 4 GB,
with PostgreSQL and often the application beside. The engine is the part of pseudonymization that will be replaced
most often.

## Decision

1. **A separate process in a second image, optional and without state**: no database, key or tenant, and no file
   written. It is not a module and never calls the kernel. Without it everything else works, and an installation that
   does not configure it is unchanged.
2. **A small contract**, version 1: two operations with the version in the
   path, positions in Unicode code points, three kinds (`person`, `address`, `other`), scores down to a floor, the
   model's name and digest in every answer, limits announced by the recognizer, fixed error codes, and no part of a
   request in any error or log. A minor version may add members to answers and announced optional members to
   requests. Another engine is another image that passes the contract's tests.
3. **Pandokos reaches it over `http` only on loopback or on a network the operator lists, and over `https` only with
   a client certificate**, through a transport of the egress guard of its own. It is not a readiness check: only
   protected accounts will depend on it, so its state is a metric and a log line.
4. **The client makes one request per call**, with a time and a size limit, checks every answer and refuses it whole on
   any fault. A digest can be pinned. It never retries or splits, and its errors hold nothing of a request or of an
   answer.
5. **The model** is `rizzoaiacademy/rizzo-pii-0.3B` at revision `c21b36ac2784f837737a408be9f5273ea48847e4`, MIT, with
   two conversions and no training: weights in 8 bits, and a vocabulary cut from 256,000 entries to the 58,771 that
   Italian uses, kept as a committed list (`recognizer/vocabulary.txt`). It is built in the image build from files
   taken by checksum, checked against `recognizer/model.lock` (name `rizzo-pii-0.3b-it-q8`, digest
   `sha256:e011d4690b2ac18b8eb6165eced478f41e335bcb3a1610c58dbdc876b065ca14`) and never committed. A vocabulary
   written from new lists is a new model with a new digest.
6. **The recognizer is Python on a distroless base** with three hash-locked packages (`onnxruntime`, `tokenizers`,
   `numpy`) and the standard library's HTTP server; one inference at a time, a bounded queue, long texts divided in
   parts of 400 characters with 80 of overlap (confirmed at the closing of the sprint on the figures below). A part of more than 512 tokens of the model is divided again, so that the memory and the time of a
   run do not depend on the writing: a character is from a quarter of a token in Italian to four in emoji. One request
   is served on each connection, read within 10 s, with at most 32 in reading at once. The library's telemetry is off three ways: an environment variable of the image, a call before the
   model is loaded, and, in the Compose reference, a network with no way out.
7. **The answer is corrected in Go, in the module**, by rules and lists of Italian names that stay when the engine
   changes. The rules reproduce those of the [prototype](../../experiments/pseudonymization/README.md): particles and
   apostrophes of surnames, titles and labels that announce a name, streets with number, staircase, postcode and
   town, names taken from the lists (a name that is also an ordinary word needs a second sign). The lists are first
   names (7,848), surnames (75,410), municipalities (7,929) and ordinary words (37,705), from the open data of seven
   Italian municipalities (CC BY 4.0; Vittorio Veneto IODL 2.0), Wikidata (CC0) and Tatoeba sentences (CC BY 2.0 FR),
   recorded with their checksums in `sources.json` ([notices](../reference/notices.md)). **The committed snapshot is
   the truth**: sources change, and several are published spreadsheets or live queries. Left out: surnames of more than three words (no rule
   joins them, and some are one resident's full name), entries damaged by the encoding of a source, and ISTAT, whose
   site did not answer and whose licence could not be read, so that the municipalities come from Wikidata.
8. **The second image is built for both platforms, scanned, signed and attested as the first**, is scanned every
   night, and is verified by digest.
9. **Figures**, below. The gate on names asks for 95% at the lower end of the 95% interval; the maintainer accepted
   the measured figure as long as that end stays above 90%, and the target stays stated beside it.

### Figures

Measured on the built image, with the prototype's rules; the Go rules are held to them by a parity test. Holdout:
2,767 invented messages, written by the same person as the rules.

| Kind | Found | Lower end (95%) |
|---|---|---|
| Names of people | 1,228 of 1,282 (95.8%) | 94.5% |
| Addresses | 986 of 999 (98.7%) | 97.8% |
| Harmless words marked | 132 | |

**The verdict of the gate on the holdout**: names are under the target of 95% at the lower end and above the 90% the
maintainer accepts; addresses meet the target. The image is 224.6 MB gzipped and ready in about 2 s.

**The final set** was prepared inside the project, apart from the rules, and **no person checked it**.

<!-- figures measured at the closing of the sprint: begin -->
**Figures measured at the closing of the sprint**, on the image as built, with the Go rules.

| Figure | Value |
|---|---|
| Final set | names 1,032 of 1,090, at least 93.2%; addresses 1,065 of 1,100, at least 95.6%; 277 harmless words. **Verdict of the gate: names under the target of 95%, over the 90% accepted**; addresses meet the target |
| Long texts | names 1,720 of 1,749, at least 97.6%; addresses 150 of 150 |
| Medicines and diseases, other alphabets | 76 harmless words in 300 sentences; 56 of 200 names in other alphabets |
| Size and overlap of the parts, chosen | 400 and 80 characters; 800 and 1,500 found as many names within the interval and took more memory (376 MiB against 347) |
| Memory beside PostgreSQL and Pandokos, limit 600 MB | 321 MiB ready, 347 to 376 MiB at peak, never killed |
| Time at the 95th percentile | chat message 72 and 85 ms one at a time, over 100 ms from 2 a second (**largest useful load 1 a second**), 289 to 365 ms with 4 callers; 1,500 characters of prose 0.69 to 0.81 s, of codes 2.2 to 2.8 s |
| Text of many tokens | about 130 characters of emoji or Chinese a second: 20,000 of them do not fit in one request |
| Machine | KVM virtual machine, Intel Xeon 2.10 GHz, the three services on 2 CPUs and 4 GB, 2026-12-23 |
<!-- figures measured at the closing of the sprint: end -->

### How the model was chosen

The proposal compared recognizers on the same holdout, with rules and lists (section 5.2): the chosen model, 95.7% of
names and 98.4% of addresses in 352 MB; `osiria/deberta-base-italian-uncased-ner`, 90.7% and 100% in 597 MB;
`DeepMount00/Italian_NER_XXL_v2`, 87.4% and 98.9% in 263 MB; an `OpenMed` model for Italian personal data, 87.7% and
87.6%. Models trained for Italian personal data lose names written in lower case; this one loses fewer. The figures
above are this sprint's, on the image as built, with the rules as changed since (a word with a digit is no name; the
labels for dates, times and ages do not count).

## Consequences

- A second artefact to patch, with components that are not Go. The dependency rules of ADR 0018 apply to it: hashes,
  digests and checksums, no package built from source, Dependabot and the scans.
- Clear text crosses a process boundary on the host, and, over mutual TLS, a network
  ([security model](../architecture/security-model.md), [data flows](../reference/data-flows.md)). In this release
  nothing sends text to the recognizer: the client asks only for its description.
- With the chart one model is loaded in each gateway pod, and it competes for the CPU that the autoscaler reads.
- Limits stay: names in lower case are lost more often, long texts divided in parts lose some names, and names in
  other alphabets are not the model's job. The measured values are in the figures.
- Sprint 16.2 is the first to send text to it, from the direct API
  ([ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)).
- Under a policy of a tenant it is asked only if the policy protects names
  ([ADR 0104](0104-detection-policies-and-refusal.md)).
- Sprints 16.2 to 16.4 build on it: the module gains its vault and policies; the client and the rules become the last
  stage of detection; the errors of the client become refusal codes; results are cached by the model digest.

## Alternatives considered

- **Inside the binary, with cgo and a native library.** Today's image is static and minimal; the tokenizer of the
  model would have to be bound from Rust or written again.
- **Pure Go.** About 45 times slower than ONNX Runtime.
- **Go with cgo in the second container.** It needs the same library, plus a second implementation of the tokenizer,
  which decides coverage.
- **A web framework.** More packages to patch for two paths and one caller.
- **The model as a published artefact** of our own. Something to keep and sign; the build takes it by checksum
  instead. It returns if the model cannot be built to the same bytes elsewhere.
- **A model per language.** Only Italian is measured.
- **The DeBERTa named in S-11 as the alternative.** Fewer names and more memory on the holdout.
- **Committing the model.** About 170 MB of binary in the repository.
- **One label per kind of the engine in the contract.** It would tie the contract to one model.
- **The recognizer as a readiness check.** An account without protection would feel a recognizer that is down.

## Open at acceptance

No point of section 12 of the sprint design is unanswered. The size of the parts (O-8) was chosen on the figures of
the closing of the sprint: 400 characters with 80 of overlap.

## History

- 2027-01-01: the engine and the contract of the recognizer are those of [ADR 0113](0113-the-recognizer-finds-and-pandokos-replaces.md); what Pandokos does with its answers is in [ADR 0115](0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md).
- 2026-12-24: accepted by the maintainer after review, for release v0.7.0.
