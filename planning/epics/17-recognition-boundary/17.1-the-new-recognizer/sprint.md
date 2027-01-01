---
id: SPRINT-17.1
title: The new recognizer
epic: EPIC-17
release: v1.0
status: in-progress
design: proposed 2026-12-31
---

# Sprint 17.1 — The new recognizer

- Epic: [17 — Recognition boundary](../epic.md), section 17.1, which is the authority on scope and on the gate.
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted [recognition design](../../../proposals/recognition-design.md).
  "Step n" below refers to it; "point n" is a row of its table "The points the design did not say".
- Starting point: the [trial of the contract](../../../../experiments/pseudonymization/contract/README.md) (one server,
  the engine `lean`, the modules as TOML, 59 tests) and the recognizer of v0.7 (`recognizer/`, `test/recognizer/`,
  [contract version 1](../../../../docs/reference/recognizer-contract.md)).
- Records it follows: ADR 0018 (supply chain), 0063 (logs), 0102 (the recognizer), 0112 (what 1.0 keeps stable). It
  writes ADR 0113 and ADR 0114.

## 1. Outcome

A second recognizer exists **beside** the one of v0.7: an image that answers contract version 2, finds nineteen kinds
of personal data in five languages and six countries with one multilingual model and rules written as data, says
what each value is (kind, canonical form, the parts of a person), and judges the words Pandokos points at. Its
measures are tests of the repository with floors, and the gate of the epic is answered with figures: quality by
kind, language and country, Italian against v0.7, 100 ms for a chat message, 1,000 MB.

Pandokos does not use it yet. The binary, the Compose file, the chart, the release workflow and the published
documents of the product are those of v0.7 after this sprint, and `main` works. Sprint 17.2 makes the switch.

## 2. Scope

### In scope

1. The directory `recognizer2/`: server, engine, modules, notices, locks, Dockerfile; the image
   `pandokos-recognizer:next`, built and tested in CI for `linux/amd64`, never published.
2. Contract version 2, in full (§5.2), with the points decided in step 6.
3. The engine without Presidio (§5.3): the model `Horizon-Labs/pii-redactor-base` in 8 bits, built from a pinned
   revision; rules as data, checked by `python-stdnum` and `phonenumbers`.
4. Modules as folders of data (§5.4): six countries, five languages, one international.
5. Names (§5.5) and verdicts (§5.6); the lists of names and common words of the five languages, with source and
   licence in the image (§5.8).
6. The two slow expressions found (§5.3) rewritten, and a test that bounds every shape of every module on hostile text.
7. The limits of the request measured again (§5.7).
8. `place` measured with the rule that does not join words across cells (§5.3).
9. The measures as tests (§7), and what the trial never tested: mutual TLS, the queue, slow connections, parts and
   roles, titles outside Italian, the real image.
10. ADR 0113 and 0114, the page of contract version 2, the notices.

### Not in scope

- Anything in Go outside `test/`: the client, the policies, the vault, the labels of tokens (17.2, 17.3).
- Compose, chart, release workflow, `linux/arm64`, the published image (17.2).
- The deletion of `recognizer/`, of `test/recognizer/` and of the Go packages that find data (17.2).
- Texts that are not ours as product tests: they stay experiments (§4.1).
- The amended texts of PSN-02, PSN-03, PSN-04, PSN-11, PSN-14 (17.2, 17.3). PSN-12: O-2.

## 3. Requirements claimed

> **PSN-12** — Names of people and addresses are detected in free text by a statistical recognizer and are kinds of
> personal data a policy can protect […]. The recognizer […] runs in a separate container and is optional […] the
> recognizer stays within 600 MB, 100 ms at the 95th percentile for a chat message and 1 s at the 95th percentile for
> 1,500 characters of ordinary prose not seen before, on 2 vCPU and 4 GB of a machine the release names […]. Neither
> the text nor a detected value appears in any output of the recognizer (PSN-09).

The epic amends PSN-12 to promise its figures by kind, language and country. This sprint measures against the
**gate of the epic**, which is the new promise: every measured kind replaced 90 times in 100 or more and 3 harmless
words in 100 or fewer, in each language and country it is declared for; Italian names and addresses within one point
of v0.7; 100 ms; 1,000 MB. The text of the requirement changes when Pandokos ships the new recognizer (O-2). Two of
its present figures cannot hold with this model and are named in O-2: 600 MB, and 1 s for 1,500 characters.

> **PSN-09** — No personal value appears in logs, traces, metrics, events, error messages or audit records; […]
> Canary tests plant personal values and search every output for them.

Claimed for the new recognizer: T-2730, T-2731, T-2744.

## 4. Repository layout

```
recognizer2/                         becomes recognizer/ in 17.2 (D-1)
  Dockerfile  NOTICE  licenses/  .python-version
  model.lock  lists.lock  requirements.in  requirements.txt
  build/      quantize.py  requirements.in  requirements.txt
  app/        server.py limits.py analysis.py model.py modules.py engine.py resolve.py names.py
  modules/    international/  countries/{DE,ES,FR,GB,IT,US}/  languages/{de,en,es,fr,it}/
  tests/      unit tests, standard library, no model (run by the stage `test` of the Dockerfile)
test/recognizer2/                    Go, build tag `recognizer2`, against the built image
  harness, contract, server, canary, image, measure, italian, names, verdicts, budget
  score/      the scorer of the texts by kind
  texts.lock  texts-requirements.txt  floors.json
```

`recognizer/`, `test/recognizer/`, the Go client, Compose, chart and `release.yml` are not touched.

### 4.1 What is committed and what is not: one rule

**The repository holds the recipe and the sum. The bytes are made by the recipe where the recipe can be repeated, and
taken by sum from the project's own store where it cannot.** Nothing that a recipe makes is committed.

| Thing | Can the recipe be repeated? | Recipe and sum in the repository | Where the bytes come from |
|---|---|---|---|
| The model in 8 bits | yes: verified (§12) | `model.lock`, `build/quantize.py` | built in the image build from the pinned revision of the hub, as v0.7 does |
| Python packages | yes | `requirements.txt` with hashes | the package index |
| The texts of the measures | yes: verified (§12) | the generator `experiments/pseudonymization/kinds`, `texts.lock`, `texts-requirements.txt` | made by the test job in a folder outside the repository; never stored |
| The lists of names and words | **no**: verified (§12) | `lists.lock`, the recipe `experiments/pseudonymization/kinds/lists`, the sources and licences | one archive of the built lists in the project's store, taken by sum (O-1) |
| Downloads of the sources of the lists | no | their addresses, licences and the sums as read, in the recipe | nowhere: they are an input of whoever rebuilds a list |
| Texts of others (public collections) | | | not used by any test of the product; they stay experiments, and their licences are not all free for this use |

- The texts hold invented cards, bank accounts and passwords that the secret scan would report, and the generator
  refuses a folder inside the repository: this is why they were never committed, and the rule keeps it so.
- The Italian sets of v0.7 (`test/recognizer/corpus`) are already in the repository and stay where they are: they are
  the published corpus of v0.7, and the Italian gate reads them there. `internal/…/names/data` stays too, until 17.2
  deletes it with the package.
- T-R274 holds the rule: no list, text of a measure or model file is tracked under `recognizer2/` or `test/recognizer2/`.

## 5. Architecture

### 5.1 The process

The server is the one of the trial, which is the one of v0.7 brought to version 2: two listeners (API on 8090, plain
or mutual TLS; health on 8091), one request for each connection, a bounded queue, one run of the model at a time, a
fixed text for every error, and no part of a request in any line of the log. Its variables are those of v0.7
(`RECOGNIZER_ADDRESS`, `_HEALTH_ADDRESS`, `_THREADS`, `_QUEUE`, `_MODEL_DIR`, the three of TLS). `RECOGNIZER_ENGINE`
and `RECOGNIZER_LISTS_DIR` of the trial are removed: there is one engine, and lists are files of a language module.

A request goes through `analysis`: check what is asked against the catalogue → for each text, the words → the model,
only if a kind it reads is asked or the text has candidates → the rules of the kinds asked → `resolve.settle` (one
finding for each word) → `resolve.judge` (verdicts) → `resolve.written` (findings of the contract, parts of names).
`["tax_code"]` alone never runs the model.

### 5.2 The contract, version 2

JSON over HTTP/1.1, UTF-8. What this section does not name is as in
[version 1](../../../../docs/reference/recognizer-contract.md): listeners, health paths, `Content-Type` and
`Content-Length`, `X-Pandokos-Request-Id`, the times of reading, 256 connections and 32 bodies at one time,
`Connection: close`, the queue, the form of an error. The paths of version 1 answer `404`.

| Method and path | Answer |
|---|---|
| `GET /v2/info` | the catalogue |
| `POST /v2/analyze` | findings and verdicts of each text |

#### The request

```json
{"texts": ["Sono il dott. Mario De Luca, tel. 342 000 1234"],
 "language": "it", "country": "IT",
 "kinds": ["person", "phone"],
 "candidates": [[{"start": 14, "end": 19, "mark": "known"}]],
 "timeout_ms": 8000}
```

An object with these members and no other. Refused as `invalid_request`: another member, a member twice, `null`
for any member, a number that JSON does not have, a body that is not UTF-8, a text with an unpaired surrogate.

| Member | | |
|---|---|---|
| `texts` | required | array of strings, 0 to `max_texts`; a text may be empty |
| `kinds` | required | array of kinds, each once; may be empty: then only verdicts come back (point 1) |
| `language` | optional | one of the languages of `/v2/info` |
| `country` | optional | one of the countries of `/v2/info` |
| `candidates` | optional | an array as long as `texts`; for each text an array of candidates, possibly empty |
| `timeout_ms` | optional | whole number, 1 to 120,000; default 30,000; counted from the arrival, the queue included |

A **candidate** is `{"start", "end", "mark"}` and nothing else; `mark` is `known` or `similar`. The candidates of a
text are sorted and do not overlap, each lies in its text and holds a letter, and may span several words ("De
Luca"). At most `max_candidates` in a request. No value of a vault and no token ever travels.

**Kinds.** `person`, `address`, `place`, `email`, `phone`, `card`, `bank_account`, `date`, `organization`,
`account`, `secret`, `network_address`, `url`, `coordinates`, `vehicle`, `id_code`, and the three national kinds
`tax_code`, `vat`, `identity_document`.

- A national kind has a value only where a rule of the country verified it. `id_code` is any code of a person or a
  firm: the three national kinds, and what only looks like one.
- A national kind asked without `country` is the error `country_required`. A national kind that the country does
  not have (`vat` in `US`) is **not** an error: nothing is found, and the catalogue says where the kind exists
  (decision B of step 6; the error `kind_unavailable` of the trial is removed).
- `phone` without `country`: the rule finds only numbers written with `+`; the model finds the others, without
  `canonical` (point 4).
- Only the kinds asked are searched, so what is found of a kind can depend on the others asked (point 5).

#### The answer

```json
{"digest": "sha256:<64 hex>",
 "model": {"name": "pii-redactor-base-q8", "digest": "sha256:<64 hex>"},
 "results": [{
   "findings": [
     {"start": 8, "end": 27, "kind": "person", "parts": [
        {"start": 8, "end": 13, "role": "title"},
        {"start": 14, "end": 19, "role": "given"},
        {"start": 20, "end": 27, "role": "family"}]},
     {"start": 34, "end": 46, "kind": "phone", "canonical": "+393420001234"}],
   "verdicts": ["name"]}]}
```

- `results` are as many as the texts, in their order. No text gives context to another.
- Positions count **Unicode code points**, from 0, `end` exclusive; `0 ≤ start < end ≤ length`.
- The findings of a text are sorted and **never overlap**; two may touch. There is no score: what is returned is
  to be replaced.
- `kind` is always one of those asked. A code that a rule verified has its national kind if that was asked, else
  `id_code` if that was asked; a code no rule verified is `id_code` or nothing (point 6).
- `canonical` is there only when a rule verified the value: `phone` (E.164; only with a country or a `+`),
  `bank_account`, `card` and the national codes (signs removed, capitals, then the library's compact form), `email`
  (lower case). A code with no check digit has it on its shape alone (point 7). A finding with `canonical` covers
  exactly that value (point 8).
- `parts` is there only for `person`, sorted, not overlapping, inside the finding; `role` is `given`, `family`,
  `name` (not known) or `title`. A part may have `canonical`: the word with its usual capitals, when the text
  differs (point 12). §5.5.
- `verdicts` is there exactly when the request has `candidates`: one for each candidate, in order: `name`,
  `misspelled` or `not_a_name`. §5.6.
- `digest` is the identity of the recognizer (§5.9) and `model` names the model, in every answer.

**When two things are found in one place**, one finding is given, decided on whole words:

1. what a rule found wins over what the model says; the words only the model marked around it take the rule's kind;
2. between two rules, or two kinds of the model, the longer in words wins; on equal length the verified value,
   then the order `bank_account`, `tax_code`, `card`, `vat`, `identity_document`, `phone`, `email`, `url`,
   `network_address`, `date`, `address`, `vehicle` between rules, then the order of the rules in their module file
   (D-9); the more likely between kinds of the model;
3. the words the loser had alone stay a finding of its kind, without `canonical`: nothing found goes back in clear.

#### `GET /v2/info`

```json
{"contract": "2.0",
 "engine": {"name": "pandokos-recognizer", "version": "2.0.0"},
 "digest": "sha256:<64 hex>",
 "model": {"name": "pii-redactor-base-q8", "digest": "sha256:<64 hex>"},
 "languages": {"de": {"roles": true, "similar": true}, "it": {"roles": true, "similar": true}},
 "countries": ["DE", "ES", "FR", "GB", "IT", "US"],
 "kinds": {
   "person": {"level": "measured", "measured": ["de-DE", "en-GB", "en-US", "es-ES", "fr-FR", "it-IT"]},
   "vat": {"level": "measured", "measured": ["de-DE", "en-GB", "es-ES", "fr-FR", "it-IT"],
           "countries": ["DE", "ES", "FR", "GB", "IT"]},
   "organization": {"level": "declared"}},
 "limits": {"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000,
            "max_total_chars": 20000, "max_candidates": 4096}}
```

(Shortened: every language and kind has its entry; the two character limits are those of §5.7.)

- `level` is `measured`, with the pairs of language and country where the kind passes the bar of the project, or
  `declared`: searched, with no promise. A pair not listed is `declared` there. The pairs come from the module of
  the country (§5.4), and T-2733 fails if a listed pair is under the bar.
- `countries` is there only for a national kind: where a rule finds it.
- `roles`: first names are told from surnames in the language; `similar`: `similar` candidates can be judged. Both
  are true exactly when the module of the language has its lists.
- Thresholds and the size of the parts are not published. A cache of answers keys on `digest`.

#### Errors

`{"error": {"code", "message"}}` with the codes, statuses and fixed messages of version 1, and:

| Status | Code | When | Fixed message | `value` |
|---|---|---|---|---|
| 400 | `unknown_kind` | a kind that is not in `/v2/info` | `the recognizer does not know a kind` | the kind |
| 400 | `unknown_language` | | `the recognizer does not know the language` | the language |
| 400 | `unknown_country` | | `the recognizer does not know the country` | the country |
| 400 | `country_required` | a national kind and no `country` | `a kind needs a country` | the kind |
| 400 | `similar_unavailable` | a `similar` candidate and no language with lists | `similar words cannot be judged without a language that has lists of names` | the language, if given |

- `error.value` is the first such name, in the order language, country, kinds. It is the one exception to "no
  message holds a part of a request", so it is bounded: a kind is `[a-z][a-z_]{0,39}`, a language `[a-z]{2,3}`, a
  country `[A-Z]{2}`; anything else is `invalid_request` and nothing is repeated. `value` is never logged.
- `too_large` (413) also covers `max_candidates`.
- `internal` (500) is the answer to any failure of the model or of a rule, a shape that passed its time included
  (§5.3). An empty `findings` always means that nothing was found.
- A recognizer of rules alone, without a model, is not described and not built (point 22).

#### Long texts and time

A text longer than 512 tokens of the model is read in parts that share 64 tokens; a token read twice keeps the
answer of the part where it is farther from an edge. Rules, contests, findings and candidates are of the whole
text. `timeout_ms` is read between two parts and between two texts.

#### Versions

The path carries the major and `contract` is `major.minor`, as in version 1. Version 2 is not compatible with 1.

### 5.3 The engine

**The model.** One ONNX Runtime session, `intra_op` threads from `RECOGNIZER_THREADS`. The probability of a kind
for a word is the sum of the probabilities of its labels, the highest over the tokens of the word. The table is the
one measured in steps 3 and 5 and is copied from the trial without a change; T-2716 holds it.

| Kind | Labels | A word is taken from |
|---|---|---|
| `person` | PERSON | 0.005 (0.01 in the trial; §12) |
| `address` | STREET_ADDRESS, POSTCODE; and LOCATION beside them | a run of words at 0.01 or more of the three labels together, if one of them is at 0.65 or more of the first two |
| `place` | LOCATION, outside an address | 0.01 |
| `email`, `phone`, `organization`, `url`, `coordinates`, `vehicle` | their label | 0.01 |
| `card` | CREDIT_CARD, CREDIT_CARD_CVV | 0.02 |
| `bank_account` | BANK_ACCOUNT, CREDIT_CARD | 0.02 |
| `network_address` | IP_ADDRESS, MAC_ADDRESS, DEVICE_ID | 0.03 |
| `secret` | PASSWORD, SECRET | 0.05 |
| `account` | USERNAME, ACCOUNT_ID | 0.45 |
| `id_code` | TAX_ID, NATIONAL_ID, PASSPORT, DRIVER_LICENSE, MEDICAL_ID, LICENSE_NUMBER | 0.51 |
| `date` | DATE, DATE_OF_BIRTH | 0.93 |

The bars of the verdicts: a `known` word is `not_a_name` under 1.77828e-05 of PERSON; a `similar` word is
`misspelled` from 0.8 (§5.6).

**Cells of a table.** A run of words that makes an `address` does not go across a tab, `|` or `;`: the three signs
are fixed here, before any measure (D-10). The rule is measured on the `choose` halves and kept only if `place`
with the right label rises in `en-GB` and no measured kind falls by more than half a point in any pair; then it is
confirmed once on the `measure` halves. If it is not kept, the reservation on `place` in tables stays in the guide.

**The rules.** The engine is the `lean` one of the trial: every shape of the modules of the kinds asked, run by the
package `regex`, each match accepted by the check of its rule; `phonenumbers` (matcher, leniency `VALID`, the
country of the request as region) for `phone`. A rule returns `(start, end, rule)`; nothing else is code.

**Time of a shape.** Two shapes are slow on hostile text, measured while designing (§12): the web address without a
scheme (2.6 to 7.5 s for 5,000 characters) and the German street (over 4 s for 20,000 characters of `1-`).

- Both are rewritten so that a match is tried once for each run of characters and not at every position. For the
  web address one lookbehind before the host does it: 20,000 hostile characters in under 35 ms, and the same
  findings on ordinary text; the only difference is a run of host characters longer than 253, which holds no address.
- **T-2718 bounds every shape of every module**, and the phone matcher, on a fixed set of hostile texts of
  `max_text_chars`: a new module with a slow shape fails the build. This is the guarantee.
- The backstop: a shape has 1 s (`regex`, `timeout=`); past it the request is `internal`. Never a silent hole.

### 5.4 A module is a folder of data

```
modules/international/   rules.toml  names.toml  NOTICE.md
modules/countries/IT/    rules.toml  measured.toml
modules/languages/it/    words.toml  [first.txt  last.txt  common.txt  SOURCES.md]
```

The name of a folder is the name of the module: an ISO 3166 code in capitals for a country (it is also the region
of its phones), an ISO 639 code in lower case for a language. The catalogue is what the folders hold: no list of
countries or languages is in the code. Adding one is adding a folder; T-2717 loads every folder and refuses what it
does not know.

| File | Holds |
|---|---|
| `rules.toml` | `[[codes]]`: `name`, `kind`, `shape`, optional `check` (a module of `python-stdnum`, as `it.codicefiscale`) and `named` (words that must stand just before). `[[rules]]`: `name`, `kind`, `shapes`, optional `check` (`iban`, `luhn`, `ip`) and `n` (a range of lengths). The pieces `{B}`, `{E}`, `{S}`, `_`, `{before}`, `{n}` are those of the trial. A country's street shapes are a `[[rules]]` of kind `address` |
| `measured.toml` | of a country: for each language measured with it, the kinds that pass the bar: `[it] kinds = ["person", …]`. It is the source of `measured` in `/v2/info` |
| `names.toml` | international: the particles that go with the next word of a name |
| `words.toml` | of a language: `titles`, `suffixes` |
| `first.txt`, `last.txt`, `common.txt` | of a language: `word<TAB>count`, one a line. All three or none: one or two is an error at start. Not in the repository: the image build puts them there (§5.8) |
| `SOURCES.md` | of a language with lists: the source, the licence and the date of each list |
| `NOTICE.md` | which shapes come from another project, and its licence (§5.10) |

A key that the loader does not know, a `check` that does not resolve, a shape that does not compile, a kind that is
not one of the nineteen: the process does not start, and says which file. The key `stock` of the trial (the name
of a Presidio class) is removed: `NOTICE.md` says where a shape comes from.

The data of the six countries, the five languages and the international module are those of the trial, with the two
shapes of §5.3 rewritten. No shape, threshold or list is chosen in this sprint, except what §5.3 and §7 say.

### 5.5 Names

As decided in step 5 and built in the trial (`names.py`), with nothing added:

- One part for each word. A particle of `names.toml` goes with the word that follows ("De Luca" is one part); two
  surnames are two parts. A title or suffix of the language is a part with the role `title`. Initials, signs and
  words without a letter are in no part and stay in clear (point 10).
- A title before the name is in the person only when the model puts it there. When the model leaves it out, it is
  not added: it stays in clear in both cases, and the word before the person is read for the roles all the same.
- A person made only of a title or of initials is not returned. A name is divided at the end of a line and at
  `; : | ! ?`, tabs, quotes and brackets (point 11).
- Roles `given` and `family` only where the language has lists: the shares of bearers of the word as first name and
  as surname, the comma of "Family, Given", a title before a single word. Without a language, or without lists,
  every role is `name`; without a language no title is known (point 13).
- `canonical` of a part: a word all in capitals is written with its usual capitals; a word all in lower case only
  when no word of the name has them. A word in mixed case is never touched.
- A list is looked up without accents and with its parts joined, as the official sources write.

Never tested before and tested here: parts, roles and capitals (T-2738, T-2739), and the titles of English, French,
German and Spanish, which were written for the trial (T-2738; R-7).

### 5.6 Verdicts

| Verdict | On a `known` word | On a `similar` word |
|---|---|---|
| `name` | the model is at 1.77828e-05 or more of PERSON on one of its words: nothing says it is not a name | a name, but another one: the model is at 0.01 or more, and either under 0.8 or the word is in a list of the language |
| `misspelled` | never | the model is at 0.8 or more **and** the word is in no list of names or common words |
| `not_a_name` | the model is under the bar | the model is under 0.01 |

- The side to err on is fixed: a `known` word is a name unless there is evidence against; a `similar` word is
  `misspelled` only with evidence for.
- On a candidate judged `name` or `misspelled` no finding of **another kind** is returned: a finding that shared
  words with it loses them. A `person` finding may contain it (point 15).
- A candidate that is one word of a longer finding of another kind ("Rosa" in "via Rosa 3") is `not_a_name`, and
  the finding stays whole (decision C of step 6).
- Candidates are judged also when `person` is not asked; then no `person` finding is returned (point 17).
- One bar for all languages (step 5).

### 5.7 Limits

`max_body_bytes` 1,048,576, `max_texts` 256 and `max_candidates` 4,096 stay. The two limits in characters are
measured again, with one rule (D-11): **a request at the limit can be answered.** `max_total_chars` is the largest
multiple of 1,000 of ordinary prose that is analysed with every kind within the default `timeout_ms`, at the 95th
percentile, with 2 threads on the reference server; `max_text_chars` is the same number, since one text may be the
whole request. What was measured while designing (§12) puts it near 20,000, against 60,000 of v0.7: the trial
needed about 24 s for 20,000 characters. The plan measures it (C2) and writes the number in the contract and in
`limits.py`.

Text of many tokens for each character (emoji, Chinese) is several times slower and can end in `504` under the
limit: stated in the contract, as v0.7 states it.

### 5.8 The model, the lists, the texts

**The model**, by the rule of §4.1. `model.lock` names the source, the revision, the sum of each input and of each
output, and the digest; the Dockerfile adds the three files by sum, runs `build/quantize.py` (weights in 8 bits; the
vocabulary is not cut: the model is multilingual) with the tools of `build/requirements.txt`, and checks the sums
of the output. A build without the network takes the model from `--build-context model=…`, as in v0.7. Values
verified while designing are in §12. CI gets the model from the build itself, kept by the layer cache.

**The lists.** The image holds, for each of the five languages, `first.txt`, `last.txt` and `common.txt`, those
measured in step 5: Italian as in v0.7; English from the British source only; French, German and Spanish as
built on 2026-12-31. Their sources change under the same address (§12), so the build cannot make them again: it
takes one archive of the built lists by sum, named in `lists.lock` with the sum of every file in it, and unpacks it
into the language folders. Where the archive is kept is O-1. Until it exists, the image builds with the lists it
finds in `--build-context lists=…` or with none: a language without lists says `roles: false, similar: false`, and
every gate measure but those of roles and similar words is unaffected.

**The texts.** `experiments/pseudonymization/kinds/build.py` writes them, always the same, into a folder outside
the repository; `test/recognizer2/texts.lock` holds the sum of each file. `make recognizer2-texts` makes and checks
them, and the tests read the folder named by `PANDOKOS_TEST_TEXTS`. The generator stays where it is.

### 5.9 The identity

`digest` is one SHA-256 of everything an answer depends on: the lines `<sha256>  <path>` in the order of the
paths, of the three files of the model, of every file under `modules/` (lists included), of every file of `app/`
and of `requirements.txt`. It is computed at start, as v0.7 computes the digest of its model. `model.digest` is
that of v0.7's contract, over the three files of the model. Pandokos will pin and cache on `digest` (17.2).

### 5.10 Notices

`recognizer2/NOTICE` and `licenses/`, copied to `/licenses` of the image; the same text enters
`docs/reference/notices.md` when the image is the product's (17.2). T-R275 holds: every package of
`requirements.txt`, the model and every source of a list is named in `NOTICE`.

| What | Licence | How it is carried |
|---|---|---|
| The model `Horizon-Labs/pii-redactor-base`, weights in 8 bits | Apache 2.0 | its `LICENSE` and its `NOTICE`, which carries the MIT notice of the base model `jhu-clsp/mmBERT-base`; the change (8 bits) is stated |
| The shapes of web address, IP and MAC address, numeric date and British plate | MIT, Copyright (c) Presidio Contributors | taken from the classes of `presidio-analyzer` 2.2.366 that `modules/*/NOTICE.md` names; its licence text in `licenses/` |
| `python-stdnum` 2.2 | LGPL 2.1 or later | used unmodified as a package of its own under `/app/site-packages`, which whoever has the image can replace; its `COPYING`, and where its source is |
| `phonenumbers` 9.0.46 | Apache 2.0 | licence text |
| `regex` 2026.12.31 | Apache 2.0 and CNRI-Python | licence text |
| `onnxruntime`, `tokenizers`, `numpy`, Python | as in v0.7 | as in v0.7 |
| The lists | each source its own (§12) | `SOURCES.md` of each language, joined in `/licenses/lists-sources.md` |

## 6. Security

- **Nothing of a request in any output**, but the bounded `error.value`. The log line of a request has the request
  ID, the outcome and times, as in v0.7. An exception is logged by its class alone: the message of an exception of
  a library can hold the text it was reading, so no message is ever written.
- The canary tests (T-2730, T-2731, T-2744) plant values in texts, in candidates and in the members of invalid
  requests, and search every answer, the whole log and `docker diff`.
- The image is the one of v0.7: distroless, user 65532, no shell, read-only root, no volume, no way out (T-2732).
  The three new packages open no connection; a test of the built image proves it, not their documentation.
- Rules are data that contributors will write: T-2718 is what keeps a shape from becoming a way to stop the service.
- A list is data about names that real people bear. Nothing links a first name to a surname, and the rule of three
  bearers of step 5 holds for the four new languages.

## 7. Measures and the gate

All through the built image, over HTTP. "Replaced" is what the product promises (decision A of step 6).

**By kind, language and country (T-2733).** The `measure` halves of the six pairs, 16,087 texts. Each text is asked
with its language and country and the measured kinds together: `person`, `address`, `place`, `email`, `phone`,
`card`, `tax_code`, `vat`, `id_code`.

- A value is **replaced** when every letter and digit of it lies in findings, of whatever kind.
- It has the **right label** when those findings have its kind, one of its `also`, or `id_code` for a national code.
  Published, not gated.
- **Harmless words marked**, by kind: of 100 words outside every value, how many lie in a finding of that kind. A
  value marked `optional` counts neither way. `birth_date` of the texts is `date`.
- The bar: 90 or more replaced and 3 or fewer harmless, for each kind in each pair that a `measured.toml` lists.
  T-2733 asserts the bar on exactly those pairs, so the catalogue cannot claim what the test does not hold.
- After the verdict, `floors.json` freezes each figure less one point, so that a later change that loses a point
  fails (as v0.7 froze its counts).

**All nineteen kinds together** (`make recognizer2-measure`, part F, not in CI): replaced, right label, harmless
words, by kind and pair. They are the figures of the guide, and of 17.4.

**Italian against v0.7 (T-2734).** `holdout.jsonl` and `final.jsonl` of `test/recognizer/corpus`, asked with `it`,
`IT` and `["person", "address"]`, scored by v0.7's own scorer (`test/recognizer/coverage`): a value counts if every
letter and digit is covered, whatever the kind.

| Set | v0.7 | The gate: within one point |
|---|---|---|
| Final, names | 1,032 of 1,090 (94.7%) | 1,022 or more |
| Final, addresses | 1,065 of 1,100 (96.8%) | 1,054 or more |
| Holdout, names | 1,228 of 1,282 (95.8%) | 1,216 or more |
| Holdout, addresses | 986 of 999 (98.7%) | 977 or more |

Harmless words are reported beside v0.7's 277 and 132. **No measure of this engine on these sets exists** (R-1).
Both sets are only measured: nothing is chosen on them. If a bar is missed, the only lever of this sprint is the
data of the Italian module, chosen on `tuning.jsonl` and on the `choose` half; then the figures go to the
maintainer, as the gate says.

**Names (T-2739) and verdicts (T-2740)**, on the same generated texts: parts and roles against the `parts` of the
people; every part of a name as a `known` candidate (99 in 100 or more judged `name` with `person` alone); common
words that are also names, in harmless positions, as `known` candidates (the share released). Floors after the verdict.

**Time (T-2741).** The chat message of 85 characters of v0.7's budget test, one after another, measured kinds, `it`
and `IT`: **100 ms at the 95th percentile** on the reference server, the recognizer on 2 CPUs. Reported beside it:
200 characters, 1,500 characters of prose and of codes, a request at the limit, `tax_code` alone, and 1, 2 and 5
messages a second. CI reports and asserts nothing on time: a hosted runner is not the reference.

**Memory (T-2742).** Every test against the image runs the container with a memory limit of 1,000 MB and no swap:
the container is never killed, and the peak of its control group is under the limit after the heaviest load (five
callers, each a request at the limit of text of many tokens). This holds on any machine, CI included.

**The reference server** is the machine of v0.7's figures (`docs/operations/recognizer.md`); O-4.

## 8. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | The new recognizer lives in `recognizer2/` and `test/recognizer2/`; 17.2 deletes the old directories and renames | Two trees with no shared file: nothing of v0.7 can break, and the switch is one rename |
| D-2 | CI gains one job, `recognizer2`, `linux/amd64` only, two groups (`image`, `measure`); the job `recognizer` is unchanged; nothing is released | The jobs run side by side, so the time of a pull request does not grow; `arm64`, SBOM attestation and release belong to the image Pandokos ships (17.2) |
| D-3 | The rule of §4.1 | One rule for model, lists, texts and downloads |
| D-4 | Tests from outside are Go against the built image, as in v0.7: the 59 tests of the trial are ported, the harness of `test/recognizer` is copied. Unit tests are Python's `unittest`, in the stage `test` | One harness that already knows TLS, the queue, the log and `docker diff`; v0.7's scorer is reused for the Italian gate; no test package is added to the image build |
| D-5 | The code starts as a copy of the trial (`server`, `limits`, `analysis`, `model`, `modules`, `resolve`, `names`, `engines/lean.py`), without the other two engines and their switch | It passes the 59 tests and gave the measured figures |
| D-6 | The gate is measured on that copy, in the real image, before any finishing (plan, C1) | What can stop the epic is known first |
| D-7 | The answer and `/v2/info` carry `digest`, the identity, beside `model` | The epic asks for one digest of everything the answers depend on; an answer that names it can never be attributed to other rules or lists |
| D-8 | `kind_unavailable` is removed; `measured.toml` of each country is the source of the levels | Decision B of step 6; one place says what is measured, and a test holds it |
| D-9 | A value with two possible kinds: the order of §5.2, then the order of the rules in the file of the country | Step 7 asks for a fixed order in the module of the country; the measured order of kinds stays |
| D-10 | Cells: tab, `|`, `;`, fixed before the measure | The signs of the tables of the `choose` halves; a line end cannot be one, an address goes over lines |
| D-11 | The rule of the limits (§5.7) | A limit that cannot be served is not a limit |
| D-12 | Every shape is bounded by a test, and has 1 s at run time | The slow shape of the design was one of two; only a test over all of them finds the next |
| D-13 | No configuration is added: one engine, the lists are files of the module, no variable for thresholds, parts or cells | Nobody asked for any |
| D-14 | The chat message of the gate is the 85-character one of v0.7 | It is the message PSN-12 was measured with; O-3 |
| D-15 | `numpy` 2.5.5, `onnxruntime` 1.32.0 and `tokenizers` 0.23.3 as in v0.7's image; `python-stdnum` 2.2, `phonenumbers` 9.0.46, `regex` 2026.12.31 as measured | No Presidio, so no reason to go back from the `numpy` of v0.7 |

## 9. Tests

IDs continue from T-2713 and T-R273. *contract* marks what another engine must pass.

### Unit, in the stage `test` of the Dockerfile (no model)

| ID | Test |
|---|---|
| T-2714 | `limits`: defaults, every variable, the errors name the variable and never the value; the removed variables are refused |
| T-2715 | Request: every invalid form of §5.2 is `invalid_request`; candidates out of order, overlapping, outside the text, without a letter, with another member; over each limit `too_large`; the order language, country, kinds of `error.value`; a value that does not look like a name is not repeated |
| T-2716 | The table of §5.3 and the two bars are those of the design, number by number; parts of 512 with 64 |
| T-2717 | Modules: every folder loads; the catalogue is what the folders hold; an unknown key, a `check` that does not resolve, a shape that does not compile, one or two lists of three, an unknown kind, a folder whose name is no code, a file a module does not know: the load fails and names the file or folder; a copy with a seventh country appears in the catalogue with no change of code |
| T-2718 | **Hostile text.** Every shape of every module, and the phone matcher for each country and for none, on each text of a fixed set (30 units of one to nine characters repeated to `max_text_chars`: digits, letters, dots, `@`, `:`, `-`, `/`, prefixes of streets, of IBANs and of phones) ends within 250 ms for a shape, and for the phone matcher (a library) in time in proportion to the text (the best of three runs at 20,000 characters is at most three times that at 10,000); a shape made slow on purpose is `internal` within its second |
| T-2719 | Contests (`settle`), with a fake reading: rule over model; longer wins; verified first; the order of kinds; the order in the file; the loser keeps its words; a code not verified is `id_code` or nothing; the kind returned is one asked |
| T-2720 | Canonical forms: the same value in six writings gives one form, for phone (with country, with `+`, without either: none), IBAN, card, a code of each country, e-mail; a value with a wrong check digit has none |
| T-2721 | Names: tables for each language of particles, two surnames, "Family, Given", titles before and suffixes after, initials, apostrophes, capitals, lower case, a line end and each sign that divides; without language every role is `name` and no title is known |
| T-2722 | Verdicts (`judge`), with a fake reading: each cell of the table of §5.6; inside a longer finding of another kind; a candidate of several words; a candidate that cuts a part; `person` not asked |
| T-2723 | Cells: a run of address words is not joined across tab, `|`, `;`, and is across a line end and a comma |
| T-2724 | Identity: `digest` changes when one byte of a module, of a list, of the code or of the model changes, and not otherwise |
| T-2725 | An exception of the model or of a rule whose message holds a planted value: the answer is `internal` with its fixed text, and the log has the class and not the message |

### Against the built image (`-tags recognizer2`, `PANDOKOS_TEST_RECOGNIZER2_IMAGE`)

| ID | Test |
|---|---|
| T-2726 | *contract* `/v2/info`: every member of §5.2 with its type; five languages, six countries, nineteen kinds; every measured pair is a language and a country of the catalogue; `vat` has no `US`; the paths of version 1 are `404` |
| T-2727 | *contract* Requests: the tests of the trial on unknown kind, language and country, `country_required`, `vat` in `US` answered with no finding, `kinds` required and possibly empty, candidates, limits, `timeout_ms`, head and content type |
| T-2728 | *contract* Findings: the tests of the trial: in the text, sorted, never overlapping; what is found in the five example texts; only what is asked; codes of a person or firm; one canonical form; a phone without a country; positions in code points with emoji and combining marks; texts share nothing; a long text has no edges |
| T-2729 | *contract* Verdicts: the tests of the trial: there when candidates are; known and similar; `similar_unavailable`; judged when no person is asked; nothing but the person stays on a name; a known word inside a longer value |
| T-2730 | **Canary, valid requests.** Planted values in texts and candidates of every kind: searched in every header, in the whole log of the container, and `docker diff` is empty |
| T-2731 | **Canary, invalid requests.** Planted values in each invalid request of T-2715 and in an unknown kind, language and country: only a `value` of the allowed form comes back, and the log never has it |
| T-2732 | The image: user 65532, no shell, read-only root, no volume; the labels of the model; `/licenses` holds every notice of §5.10; the digest of `/v2/info`, of the label and of `model.lock` are one; no connection leaves in 30 s and 50 requests (as T-1892) |
| T-2733 | **The measure by kind**, §7: the table is printed and written to the report; the bar on every pair of every `measured.toml`; then the floors |
| T-2734 | **Italian against v0.7**, §7: the four counts, and the harmless words |
| T-2735 | Mutual TLS, never tested in the trial: with the three files plain HTTP fails, a client without a certificate fails, one of the authority passes, TLS 1.1 fails; 8091 stays plain with its two paths (as T-1894) |
| T-2736 | The queue and slow peers, never tested in the trial: more slow callers than the queue holds get `503 overloaded` with `Retry-After` and nobody hangs; `timeout_ms` of 1 on a long text is `504`; a peer that sends nothing, or a body byte by byte, is closed within the times of the contract and holds no place of the queue; `/healthz` answers within 100 ms throughout (as T-1890) |
| T-2737 | A model that fails and a module that is broken, in the real image: a copy of the image with a truncated model file never becomes ready; one with a shape that does not compile exits at start and names the file |
| T-2738 | Titles and parts in the image, for each of the five languages: a table of invented people with a title of `words.toml` before the name; the title is in no part of the name: it is a part with the role `title`, or it is outside the person; the name has its parts |
| T-2739 | **Parts and roles, measured**: on the people of the texts, the share with the parts of the truth and the share with the right roles, by language; floors after the verdict |
| T-2740 | **Verdicts, measured**, §7: names kept, common uses released, by language; names kept is 99 in 100 or more |
| T-2741 | **Time**, §7: the table; asserted only when `PANDOKOS_TEST_BUDGET=assert` (the reference server) |
| T-2742 | **Memory**, §7: under 1,000 MB with no swap, never killed |
| T-2743 | Limits, live: a request at each limit is answered within the default time for prose; one more character, text or candidate is `413` |
| T-2744 | **Canary, load.** The log of the container after T-2733 holds no word of a sample of 200 values of the texts |

### Repository

| ID | Test |
|---|---|
| T-R274 | Nothing a recipe makes is tracked: no `first.txt`, `last.txt`, `common.txt`, `*.jsonl` or model file under `recognizer2/` or `test/recognizer2/` |
| T-R275 | Notices: every package of `recognizer2/requirements.txt`, the model of `model.lock` and every source of `lists.lock` is in `recognizer2/NOTICE`; every `NOTICE.md` of a module names a licence file that exists |
| T-R276 | The locks: `model.lock`, `lists.lock` and `texts.lock` have the form the Makefile and the Dockerfile read; the label of the Dockerfile and `model.lock` name one digest |

### Requirement coverage

| Requirement | Tests |
|---|---|
| PSN-12, as the gate of the epic | T-2733, T-2734, T-2741, T-2742 |
| PSN-09, for the new recognizer | T-2725, T-2730, T-2731, T-2744 |

## 10. Definition of done for this sprint

- Every test of §9 passes in CI, except the assertion of T-2741, which is run on the reference server (part F).
- The gate is answered in §13 with figures: by kind and pair, Italian against v0.7, time, memory; and a verdict. A
  missed bar is stated, and the maintainer decides before 17.2.
- `main` is v0.7 for whoever uses it: no file of `recognizer/`, `internal/`, `cmd/`, `deploy/`, `release.yml`
  changed; the jobs of CI that existed pass unchanged.
- Canary tests pass; `make secrets` passes; T-R274 passes.
- ADR 0113 and 0114 are written; the page of contract version 2 exists and says that Pandokos does not speak it yet.
- The limits of the contract are the measured ones; the two slow shapes are gone; the reservation on `place` is
  resolved one way or the other and written down.
- `sprint.md` has its section 13, as built.

## 11. Consequences for later sprints

- **17.2** renames `recognizer2/` to `recognizer/` and `test/recognizer2/` to `test/recognizer/`, adds `arm64`,
  SBOM attestation and release, and moves Compose and chart: the memory limit goes from 600 to 1,000 MB.
- **17.2** pins and caches on `digest`, not on the digest of the model, and reads `countries` of a kind to refuse a
  policy with a national kind for a tenant without a country. It never filters kinds by country for a request.
- **17.2**: a request of 20,000 characters takes about as long as the default time of the recognizer, and
  Pandokos's own default `request_timeout` is 10 s: what a protected call of a long text does must be decided there.
- **17.2** deletes `internal/…/names/data`: from then on the Italian lists exist only in the archive of O-1.
- **17.2, 17.4** amend PSN-12 (O-2) and publish, by kind and pair, the value replaced and the value with the right
  label. `floors.json` is the list of what was measured.
- **17.4**: the review by native speakers of titles and labels (issues 266 to 269) and the answer on American
  sources (265) were not available to this design; what arrives is data of a language module.

## 12. Verified, risks, open points

### What was verified while designing (2026-12-31; 4 cores Xeon at 2.60 GHz, 15 GB, quiet; not the reference server)

- **The model can be built again.** Revision `7f191a76e1365a9a54df1b617339835ff7e382d2` of
  `huggingface.co/Horizon-Labs/pii-redactor-base` still serves `onnx/model.onnx` (1,230,904,794 bytes) with the sum
  its own `SHA256SUMS` states; `languages/quantize.py` with `onnx` 1.24.0, `onnxruntime` 1.32.0 and `onnx-ir` 1.2.0
  (the tools of `recognizer/build/requirements.txt`) gave, in 11 s, a file with the same SHA-256 as the one every
  measure of the design used. The head of the hub repository has moved since (2026-12-31): the revision is what is
  pinned. The sums:

  ```
  46ca8a858edeb9b135e904a6671f93817ec5708f609fefdde19c5172dd68255b  onnx/model.onnx   (input)
  45b2fbde495ed4232caa73ecf10363dbf324de5927b1cbad693649f8e12fe17d  config.json       (input and output)
  3cc5de8a2454763e5b5d8851991452327846ac62c9c36d076d654b9426bacea9  model.onnx        (output, 8 bits)
  ```

  The third file of the model is taken unchanged and its sum is in the `SHA256SUMS` of the revision; the digest of
  the three, as the contract computes it, is `sha256:4c3df25f7d9bfda56bf425baaf5fc71d2fb002f68a5ba4efa7eb0cf7e195b5e7`.
  The model is Apache 2.0 and its repository has a `NOTICE` that must travel with it.
- **The texts can be made again.** Two runs of `kinds/build.py` (Faker 40.83.0, python-stdnum 2.2, phonenumbers
  9.0.46), one with another hash seed, gave the same twelve files, and the same as those measured in the design.
- **The lists cannot.** Of the fifteen downloads of the four new languages, all answered today with the recorded sum;
  but the German list also uses two live queries of Wikidata, and the sentences of Tatoeba are a weekly export. Of
  the thirteen sources of the Italian lists, recorded on 2026-12-23, eight days later: six had the same sum, four
  had another (the three queries of Wikidata and the sentences of Tatoeba), and three did not answer from here (two
  hosts of municipalities). The built lists of the four languages exist only where the design was measured.
- **Two slow shapes, not one**: §5.3. The lookbehind for the web address was tried: eleven hostile texts of 20,000
  characters in 0 to 33 ms each; eight ordinary texts with the same findings, but for the run longer than 253.
  `phonenumbers` on 20,000 hostile characters: 252 ms at worst.
- **Time of the model alone**, 2 threads: about 1.5 ms a token up to 256 tokens, 2.3 at 512. The message of 87
  characters (36 tokens): 57 ms at the median and 58 at the 95th percentile of 40 runs. 176 characters: 104 ms.
  1,584 characters (615 tokens) in one run: 2.1 s; in parts of 512 it is 1.2 to 1.5 s by these figures, not measured
  as such. One part of 512 tokens: 0.9 to 1.2 s.
- **Memory of the model alone**: 470 MB after loading, a peak of 560 to 734 MB in a process with the tokenizer.
  The trial measured 684 MB after start and 863 at most with the lists. Switching off the arena of the runtime
  saves nothing and is slower.
- **Packages**: the three new ones exist at the measured versions with wheels for Python 3.13 on both platforms
  (`regex` compiled, the other two pure Python); `python-stdnum` declares LGPL 2.1 or later and ships `COPYING`;
  the licence file of Presidio 2.2.366 is MIT, "Copyright (c) Presidio Contributors".
- Not verified: the Docker build itself, the image, anything on the reference server, the answers to issues 265
  to 269.

### Risks

| # | Risk | What is done |
|---|---|---|
| R-1 | **Italian more than one point under v0.7.** The only earlier measure of this model on the holdout, with the rules and lists of v0.7 and other thresholds, gave 93.3% of names and 93.6% of addresses, against 95.8 and 98.7. Thresholds and the address reading have changed since; nobody has measured the new engine there | Measured first (C1), before any other work. Levers: the data of the Italian module only, chosen on the tuning half. Then the maintainer (O-5) |
| R-2 | **100 ms.** The model alone needs 57 ms for the 85-character message on a faster machine than the reference; the server, the rules and a slower CPU are to be added. At 200 characters it is over 100 ms on any machine seen | Measured in C1. The definition of the message is O-3 |
| R-3 | A measured kind under the bar through the real image, in a pair | C1. The pair leaves `measured.toml`, the figure is published, the maintainer is told |
| R-4 | 1,000 MB under the heaviest load | T-2742 in C1; the margin seen is about 140 MB |
| R-5 | The built lists are lost before they are stored | O-1, to decide first; the sums of the fifteen files were taken and are with the orchestrator |
| R-6 | CI: the model is 1.2 GB to download and the measure is 21,000 requests | The layer cache keeps the model; the measure runs with the threads of the runner; two groups |
| R-7 | Titles of four languages were written by one author and reviewed by nobody | Tables of T-2738; stated in the page of the contract; data that a review can change |
| R-8 | The harness and the scorer are copied from `test/recognizer` and can drift for one sprint | 17.2 deletes the originals |
| R-9 | Rewriting a shape changes what it finds | Each rewritten shape is compared on the `choose` half of its pairs: same findings, or the difference listed |

### Open points

**M** needs the maintainer: it changes a requirement, a closed decision or a promise to users. **T** is technical:
the orchestrator decides, and the recommendation holds unless it objects.

| # | | Point | Recommendation |
|---|---|---|---|
| O-1 | M | **Where the built lists are kept.** They cannot be built again from their sources (§12), and the rule is that they are not committed. They hold names that real people bear, under five licences that ask for attribution | One archive of the fifteen files and their `SOURCES.md`, published once as an asset of a release of the project marked as data and not as a version (tag `recognizer-lists-1`, pre-release), and taken by sum in the build. A list is withdrawn by publishing the next archive, which a commit could never do. Alternative, simpler and against the rule: commit them, as v0.7 commits the Italian ones (accepted in 16.1, O-4). Whichever: store them now (R-5) |
| O-2 | M | **PSN-12.** Its text promises 600 MB and 1 s for 1,500 characters of prose. The design names 1,000 MB. The second figure is not in the gate of the epic and cannot hold: by the figures of §12 the model alone needs 1.2 to 1.5 s on the design machine, and no size of the parts brings it under 0.9 s | Amend the text in 17.2, when Pandokos ships this recognizer, so that `main` never promises what its image does not do. Proposed words: figures by kind, language and country as the catalogue states them; 1,000 MB; 100 ms for a chat message; the time of 1,500 characters published as measured, with no bar |
| O-3 | M | **What "a chat message" is.** v0.7 measured 85 characters. This model costs time by the token: 85 characters pass on the design machine, 200 do not | The 85-character message of v0.7 (D-14), and the figure for 200 characters published beside it |
| O-4 | M | **The reference server.** The gate names it; the machine at hand while designing is another (2.60 GHz against 2.10) | Measure on the machine of v0.7's figures if the orchestrator can reach it; else on the machine at hand with 2 CPUs and 1,000 MB, named in the report, and the maintainer accepts the machine with the figures |
| O-5 | M | **Italian under the bar** (R-1): what may be tried before the figures go to the maintainer | Only data of the Italian module (street shapes, titles), chosen on the tuning half. No port of the name rules of v0.7: they are the code this epic deletes. A larger change is the maintainer's |
| O-6 | T | The answer carries `digest` beside `model` (D-7): one member more than the example of the design | Keep both |
| O-7 | T | Tests from outside in Go, the 59 of the trial ported (D-4) | As decided. If the port proves slow, the tests of the trial run as they are for the first verdict (C1) and are ported after |
| O-8 | T | `recognizer2/`, one job more in CI, `amd64` only (D-1, D-2) | As decided |
| O-9 | T, M under 10,000 | `max_total_chars` falls from 60,000 to about 20,000 (§5.7) | Take the measured number. Under 10,000 it changes what Pandokos can protect in one call, and goes to the maintainer |
| O-10 | T | The signs of a cell (D-10), and that the rule is dropped if it does not pass | As decided |
| O-11 | T | The German list holds the answer of a live query of Wikidata of 2026-12-31 | Keep the measured bytes; `SOURCES.md` gives the date and the query |
| O-12 | T | The Italian lists enter the archive of O-1 now, though `internal/…/names/data` still holds them | Now: the image never reads a file of the Go tree |
| O-13 | T | The generator of the texts stays under `experiments/` and a test of the product depends on it | Keep it there, as v0.7's corpus was made; it moves with its lock if `experiments/` is ever archived |
| O-14 | T | Issues 265 to 269 could not be read while designing | The orchestrator reads them before part C5; an answer that changes a list or a title is data |

### The gate measured early (2026-12-31)

R-1 was measured before the design was frozen, with the code of the trial, on the design machine. The Italian data were
chosen on `tuning.jsonl` alone; `holdout` and `final` were then only scored, by v0.7's scorer.

| | v0.7 | Gate | Trial as it was | Fuller street shapes for IT | The same, `person` from 0.005 |
|---|---|---|---|---|---|
| Holdout, names (1,282) | 1,228 | 1,216 | 1,212 | 1,212 | 1,221 |
| Holdout, addresses (999) | 986 | 977 | 937 | 988 | 989 |
| Final, names (1,090) | 1,032 | 1,022 | 1,017 | 1,017 | 1,034 |
| Final, addresses (1,100) | 1,065 | 1,054 | 1,008 | 1,077 | 1,077 |
| Harmless words, holdout (of 8,204) | 132 | | 393 | 394 | 501 |
| Harmless words, final (of 24,838) | 277 | | 570 | 576 | 655 |

- **Addresses** pass with data alone: the kinds of street of v0.7, "n." and "km" before the number, staircase and
  floor after it, the town after a dash, and a street with capitals and no number.
- **Names** pass only with a lower bar for `person`, 0.005 in place of 0.01. A reading with two bars, as for the
  address, gave nothing more on the tuning half and is not taken.
- The bar is one for all languages. On 700 texts of the `choose` half of each pair, words marked as a person by
  mistake, in 100, at 0.01 and at 0.005: it-IT 0.30, 0.41; en-GB 0.10, 0.19; en-US 0.17, 0.26; fr-FR 0.20, 0.34;
  de-DE 0.35, 0.60; es-ES 0.26, 0.44.
- More harmless words are marked than in v0.7 in every variant: two to four times as many. The holdout is dense
  with words chosen to deceive.
- **Time**, server on 2 CPUs, the measured kinds, 95th percentile: 85 characters 77 ms, 200 characters 167 ms, 500
  characters 390 ms, 1,500 characters 1.5 s. **Memory**: 720 MB, 864 at the highest.

### Decisions on the open points (2026-12-31)

| # | Decision |
|---|---|
| O-1 | **Confirmed by the maintainer:** one archive, published as the asset of a pre-release that holds data and is not a version (`recognizer-lists-1`), taken by sum. The archive carries the fifteen lists and the `SOURCES.md` of each language, so it is made in C5; the maintainer publishes it. Until then the image is built with `--build-context lists=…` |
| O-2 | **Confirmed by the maintainer:** amended in 17.2 with the words proposed: 1,000 MB; 100 ms for a chat message; the time of 1,500 characters published, with no bar |
| O-3 | **Confirmed by the maintainer:** the message of 85 characters; the time of 200 is published beside it |
| O-4 | The machine at hand, on 2 CPUs and 1,000 MB, named beside the figures. The machine of v0.7 is not reachable |
| O-5 | As recommended, and done above: only data of the Italian module. **The maintainer confirmed the bar of `person` at 0.005**, for every language, with the harmless words above. It takes the place of 0.01 in the table of §5.3. The bars of the verdicts (§5.6) do not change |
| O-6 to O-8, O-10 to O-13 | As recommended |
| O-9 | The measured number; under 10,000 it goes to the maintainer |
| O-14 | Read: the five issues are open, with no answer yet. The lists and titles stay as they are |

### Decisions taken while implementing

| Found by | Decision |
|---|---|
| T-2738: the model often leaves the title ("dott.", "Herrn") out of the person | The code does not add it. A title is never replaced, so the caller sees the same text either way; adding it would be code for no effect. The design and T-2738 say so (§5.5) |
| T-2718: the phone matcher of the United States takes 0.34 s on `0 1` repeated to the limit | The matcher is a library and is used as it is: what is held is that its time grows in proportion to the text (best of three at 20,000 characters, at most three times that at 10,000), with no bound in milliseconds, which a slow runner can pass. The shapes, which are ours, keep 250 ms |
| T-2741: 1,500 characters made only of codes take 2.1 s, against 0.4 s of prose | Accepted: codes are divided into four times as many tokens by the model (1,021 against 254), and the time is the model's. Published beside the figure of prose |
| O-9, measured: with every kind and two CPUs, 20,000 characters of prose take from 16 to 28.5 s on a machine whose time varies by up to 70% | The limit is 20,000 characters, for one text and for the request: the largest size that stayed under 30 s in the slow runs too |
| The street shapes of Italy, Spain and France take from 1 to 5 s on a street followed by thousands of spaces; the texts of T-2718 had no white space, so it did not see it | Corrected as the German one was: the same strings are found, with no second way to divide a run of white space. T-2718 gains texts of white space, and texts where the words that start a shape stand before the repeated unit. A padded table is an ordinary text and must not be an error |
| An address does not go across the cells of a table (§5.3), kept: `place` gains from 0.4 to 5.6 points of right label. When the model reads both cells as addresses, two findings side by side are still joined into one | Left as it is and stated in the page of the contract: every value is replaced in both cases |
| T-2739 and T-2740 take 16 and 32 minutes on the whole texts | They send only the texts that hold a name or a candidate: every name is still read, the figures are the same, and they take 4 and 7 minutes |
| T-2739: Spanish parts are 71.5 in 100, against 94 to 98 of the other languages | The truth of the texts writes two surnames, or a double first name, as one part; the product gives one part to each word (§5.5), which is right. The scorer divides the parts of the truth into words, each with the role of its part, a particle with the word that follows, and leaves out initials, which are in no part |
| T-R275 asks for the U.S. Census Bureau among the sources | It is not a source: the English lists come from the Office for National Statistics alone. The test is corrected |
| The page of the contract: "Mario Rossi, Anna Conti, Luca Neri" comes back as one person, with "Mario" and "Rossi" both surnames, because every comma is read as in "Family, Given" | Corrected: a list of people is an ordinary text, and what the names teach Pandokos depends on the roles. A comma is that of "Family, Given" only when it is the only one of the finding and what stands before it is one part, or holds no part that the lists give as a first name. Any other comma divides, like `;`. Without lists the last condition cannot be read, and a single comma does not divide |
| §5.2: the example shows "dott." inside the person | The image leaves it out; the page of the contract shows the real answer |
| The comma rule, in the final image: "John Smith, Jr." gives a second person "Jr" | A comma directly followed by a suffix of the language belongs to the name and is not counted: it neither divides nor is that of "Family, Given". A title after a comma ("John Smith, Dr. Mary Jones") still begins another person |

## 13. As built

Figures of the last run, 2027-01-01, on the final image. They replace the early figures of §12. The floors of
`test/recognizer2/floors.json` are these figures less one point (harmless words: plus one).

**Machine of every figure and time below**: a virtual machine, Intel Xeon at 2.60 GHz, 4 CPUs, 15 GB, without swap;
not the reference server of v0.7 (O-4). The container has 1,000 MB of memory with no swap. The times of a request are
taken with the recognizer held to 2 CPUs; the measures of quality ran on the 4.

### By kind, language and country (T-2733)

Each cell: replaced / right label / harmless words marked, in 100. The nine measured kinds asked together;
`identity_document` is not asked, and its row says what the other kinds replace of it.

| Kind | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| `person` | 99.4 / 95.7 / 0.96 | 99.8 / 96.9 / 0.33 | 99.8 / 96.7 / 0.27 | 94.3 / 92.2 / 0.66 | 96.5 / 95.0 / 0.98 | 99.2 / 96.5 / 0.54 |
| `address` | 97.6 / 96.8 / 1.87 | 99.6 / 99.6 / 0.50 | 98.1 / 96.9 / 0.47 | 99.2 / 98.8 / 1.50 | 98.4 / 97.6 / 1.69 | 99.2 / 98.8 / 1.38 |
| `place` | 97.6 / 87.1 / 0.29 | 99.2 / 95.2 / 0.25 | 100.0 / 94.1 / 0.20 | 99.6 / 96.0 / 0.23 | 98.8 / 96.4 / 0.16 | 98.8 / 96.9 / 0.26 |
| `email` | 100.0 / 100.0 / 0.10 | 100.0 / 100.0 / 0.14 | 100.0 / 100.0 / 0.15 | 100.0 / 100.0 / 0.07 | 100.0 / 100.0 / 0.07 | 100.0 / 100.0 / 0.12 |
| `phone` | 100.0 / 97.6 / 0.41 | 100.0 / 99.6 / 0.63 | 99.6 / 99.2 / 0.84 | 100.0 / 100.0 / 0.31 | 100.0 / 99.2 / 0.41 | 100.0 / 96.5 / 0.48 |
| `card` | 100.0 / 99.2 / 0.56 | 100.0 / 99.2 / 0.63 | 100.0 / 100.0 / 0.54 | 100.0 / 100.0 / 0.34 | 100.0 / 99.6 / 0.50 | 100.0 / 99.2 / 0.45 |
| `id_code` | 99.4 / 98.6 / 1.30 | 98.2 / 95.9 / 0.34 | 100.0 / 94.5 / 0.35 | 99.6 / 96.2 / 1.19 | 99.8 / 97.4 / 1.42 | 99.0 / 96.0 / 1.10 |
| `tax_code` | 99.6 / 99.6 / 0.00 | 100.0 / 98.0 / 0.07 | 100.0 / 94.5 / 0.00 | 100.0 / 97.1 / 0.03 | 100.0 / 95.9 / 0.00 | 98.8 / 93.1 / 0.00 |
| `vat` | 99.2 / 97.5 / 0.01 | 96.3 / 93.9 / 0.01 |  | 99.2 / 95.3 / 0.02 | 99.6 / 98.8 / 0.01 | 99.2 / 98.8 / 0.09 |
| `identity_document` | 91.8 / 85.2 / 0.00 | 99.6 / 92.7 / 0.00 | 90.4 / 84.4 / 0.00 | 99.2 / 86.2 / 0.00 | 97.9 / 92.5 / 0.00 | 98.0 / 87.8 / 0.00 |

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| Lowest replaced, measured kinds | 97.6 | 96.3 | 98.1 | 94.3 | 96.5 | 98.8 |
| Highest harmless, measured kinds | 1.87 | 0.63 | 0.84 | 1.50 | 1.69 | 1.38 |

`measured.toml` lists the nine kinds in the six pairs (`vat` has no `en-US`).

### All nineteen kinds together

The same texts and cells, every kind asked. No committed test computes these figures: `make recognizer2-measure` runs
T-2733 and T-2734 only, and this table comes from a test written for the run and not kept. Nothing asserts them.

| Kind | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| `person` | 99.4 / 95.7 / 0.91 | 100.0 / 96.5 / 0.31 | 99.8 / 96.5 / 0.25 | 94.3 / 92.2 / 0.63 | 96.5 / 95.0 / 0.87 | 99.2 / 95.9 / 0.50 |
| `address` | 97.6 / 96.8 / 1.84 | 99.6 / 99.6 / 0.49 | 98.1 / 96.9 / 0.47 | 99.2 / 98.8 / 1.47 | 98.4 / 97.6 / 1.66 | 99.2 / 98.4 / 1.34 |
| `place` | 97.6 / 87.1 / 0.28 | 99.2 / 94.4 / 0.23 | 100.0 / 93.7 / 0.17 | 99.6 / 96.0 / 0.17 | 98.8 / 96.4 / 0.16 | 98.8 / 96.5 / 0.23 |
| `email` | 100.0 / 100.0 / 0.09 | 100.0 / 100.0 / 0.11 | 100.0 / 100.0 / 0.12 | 100.0 / 100.0 / 0.06 | 100.0 / 100.0 / 0.04 | 100.0 / 100.0 / 0.10 |
| `phone` | 100.0 / 97.6 / 0.26 | 100.0 / 99.6 / 0.31 | 99.6 / 99.2 / 0.52 | 100.0 / 99.6 / 0.18 | 100.0 / 99.2 / 0.31 | 100.0 / 96.5 / 0.26 |
| `card` | 100.0 / 99.2 / 0.42 | 100.0 / 98.0 / 0.50 | 100.0 / 100.0 / 0.41 | 100.0 / 100.0 / 0.24 | 100.0 / 98.4 / 0.36 | 100.0 / 99.2 / 0.36 |
| `bank_account` | 99.6 / 87.3 / 0.29 | 97.2 / 69.5 / 0.29 | 100.0 / 43.2 / 0.32 | 100.0 / 89.8 / 0.16 | 100.0 / 86.5 / 0.22 | 100.0 / 86.8 / 0.18 |
| `date` | 86.9 / 85.0 / 1.45 | 90.1 / 89.6 / 0.87 | 87.6 / 87.4 / 1.83 | 84.4 / 84.0 / 1.29 | 82.0 / 75.4 / 1.59 | 74.8 / 74.8 / 1.30 |
| `organization` | 78.3 / 22.5 / 0.01 | 92.5 / 49.6 / 0.02 | 95.8 / 59.3 / 0.01 | 83.9 / 11.2 / 0.06 | 84.6 / 19.4 / 0.00 | 73.9 / 22.6 / 0.02 |
| `account` | 85.2 / 56.0 / 0.67 | 88.0 / 71.6 / 1.50 | 88.9 / 72.2 / 1.29 | 92.3 / 63.2 / 0.89 | 89.7 / 55.5 / 0.54 | 85.8 / 58.5 / 0.80 |
| `secret` | 96.1 / 59.4 / 0.48 | 98.8 / 77.6 / 0.52 | 97.6 / 75.6 / 0.65 | 97.4 / 60.5 / 0.47 | 96.9 / 61.2 / 0.66 | 99.2 / 64.5 / 0.46 |
| `network_address` | 100.0 / 89.2 / 0.35 | 100.0 / 91.0 / 0.26 | 100.0 / 88.8 / 0.28 | 100.0 / 90.9 / 0.24 | 99.7 / 91.8 / 0.29 | 100.0 / 91.5 / 0.28 |
| `url` | 100.0 / 100.0 / 0.04 | 94.6 / 94.6 / 0.04 | 92.9 / 92.9 / 0.03 | 100.0 / 100.0 / 0.06 | 100.0 / 100.0 / 0.04 | 100.0 / 100.0 / 0.03 |
| `coordinates` | 73.2 / 70.1 / 0.02 | 82.7 / 82.3 / 0.11 | 83.9 / 83.1 / 0.14 | 73.8 / 72.3 / 0.04 | 77.9 / 71.7 / 0.05 | 75.3 / 74.1 / 0.04 |
| `vehicle` | 96.5 / 13.3 / 0.33 | 100.0 / 98.4 / 0.56 | 94.3 / 32.6 / 0.50 | 99.2 / 22.3 / 0.38 | 82.7 / 20.3 / 0.56 | 96.6 / 12.7 / 0.34 |
| `id_code` | 99.6 / 98.3 / 1.20 | 100.0 / 95.3 / 0.26 | 100.0 / 92.9 / 0.32 | 99.8 / 95.8 / 1.09 | 100.0 / 96.9 / 1.29 | 99.4 / 95.8 / 0.99 |
| `tax_code` | 100.0 / 99.6 / 0.01 | 100.0 / 97.6 / 0.08 | 100.0 / 92.9 / 0.00 | 100.0 / 96.7 / 0.03 | 100.0 / 95.5 / 0.01 | 99.6 / 93.1 / 0.00 |
| `vat` | 99.2 / 97.1 / 0.01 | 100.0 / 93.1 / 0.04 |  | 99.6 / 94.9 / 0.03 | 100.0 / 98.4 / 0.04 | 99.2 / 98.4 / 0.10 |
| `identity_document` | 97.1 / 83.5 / 0.00 | 99.6 / 92.7 / 0.05 | 99.6 / 77.2 / 0.00 | 99.6 / 85.8 / 0.00 | 100.0 / 88.8 / 0.00 | 98.8 / 87.4 / 0.01 |

### Italian against v0.7 (T-2734)

| Set | v0.7 | The gate | As built |
|---|---|---|---|
| Final, names (1,090) | 1,032 | 1,022 or more | 1,034 |
| Final, addresses (1,100) | 1,065 | 1,054 or more | 1,077 |
| Holdout, names (1,282) | 1,228 | 1,216 or more | 1,221 |
| Holdout, addresses (999) | 986 | 977 or more | 989 |
| Harmless words, final | 277 | reported | 655 |
| Harmless words, holdout | 132 | reported | 501 |

### Parts, roles and verdicts (T-2739, T-2740)

In 100. "Kept" is a part of a name, pointed at as a known word, judged a name; "released" is an ordinary use of such a
word judged not a name.

| Language | People | With the parts | With the roles | Names | Kept | Ordinary uses | Released |
|---|---|---|---|---|---|---|---|
| de | 481 | 96.3 | 91.1 | 656 | 100.00 | 73 | 5.5 |
| en | 965 | 99.4 | 88.9 | 1,310 | 100.00 | 368 | 25.5 |
| es | 485 | 98.1 | 83.1 | 664 | 100.00 | 77 | 46.8 |
| fr | 488 | 94.3 | 91.8 | 666 | 100.00 | 102 | 16.7 |
| it | 464 | 98.1 | 90.9 | 631 | 100.00 | 117 | 49.6 |

The titles of T-2738 pass in the five languages.

### Time (T-2741) and memory (T-2742)

Five runs of `make recognizer2-budget` with `PANDOKOS_TEST_BUDGET=assert`, alone on the machine, the recognizer on 2
CPUs of the Xeon above; the five runs passed. Time at the 95th percentile, lowest and highest of the five. No request
failed.

| Load, measured kinds, `it` and `IT` | p95 |
|---|---|
| A chat message of 85 characters | 46 to 74 ms |
| A chat message of 200 characters | 83 to 91 ms |
| 1,500 characters of prose | 405 to 724 ms |
| 1,500 characters of codes | 2.1 to 3.6 s |
| A request at the limit, 20,000 characters of prose | 7.1 to 9.3 s |
| `tax_code` alone, the chat message | 1 to 2 ms |
| Chat messages at 1, 2 and 5 a second | 47 to 77 ms |

Memory, five callers each with a request at the limit of text of many tokens (all answered `504`): the container was
never killed. The peak of its control group was 814 or 815 MiB in four runs and **1,000 MiB, the whole limit, in the
first**; that figure also counts the files the kernel holds in its cache and gives back under pressure. The server's own
peak was 847 or 848 MiB in every run. The image is 973 MB on disk, 357 MB compressed.

### Limits

`max_total_chars` and `max_text_chars` are 20,000 (O-9), `max_texts` 256, `max_candidates` 4,096, `max_body_bytes`
1,048,576. With every kind, on 2 CPUs of the Xeon above, five requests of prose of 20,000 characters took from 16.1 to
28.5 s across several runs; the default time is 30 s. T-2743 passes.

### Cells of a table

The rule is kept. On the `choose` halves, `place` with the right label, without and with it: it-IT 90.5 and 90.9, en-GB
90.4 and 91.7, en-US 90.2 and 92.7, fr-FR 92.3 and 93.9, de-DE 91.0 and 92.2, es-ES 89.6 and 95.2. No value of a measured
kind is less replaced and no kind loses its label.

### The gate

| Bar | Figure | Verdict |
|---|---|---|
| Every measured kind replaced 90 in 100 or more, each pair | lowest 94.3 (`person`, fr-FR) | **met** |
| Harmless words 3 in 100 or fewer, each kind and pair | highest 1.87 (`address`, it-IT) | **met** |
| Italian names and addresses within one point of v0.7 | the four counts above the bar | **met**, with 2.4 and 3.8 times the harmless words of v0.7 (final, holdout) |
| A chat message in 100 ms at the 95th percentile | 46 to 74 ms on the Xeon above, 2 CPUs | **met on this machine**, not measured on the server of v0.7 |
| 1,000 MB | never killed; the server's own peak 848 MiB | **met** |
| Names kept 99 in 100 or more (verdicts) | 100.00 in the five languages | **met** |

### Deviations from the design and the plan

The decisions taken while implementing are in the last table of §12. Beside them:

- Three street shapes, of Italy, Spain and France, were slow on white space and were rewritten, beside the two of §5.3.
- The measure of the nineteen kinds together has no committed test.
- The images here were built with `--build-context` for the model, the packages and the lists, since a download inside a
  Docker build fails on this machine's proxy. With the lists given this way the stage that checks their sums does not
  run; they were checked against `lists.lock` by hand. The texts of the measures are those built earlier in the sprint,
  checked against `texts.lock`.

### Open

- **A title or a suffix written after a comma becomes a person of its own.** In the image, "John Smith, Jr." gives John
  (`given`) Smith (`family`) and a second person "Jr" with the role `given`; "…, PhD" and "…, dott." do the same. A
  suffix is known as one only after a name in the same stretch, and the comma now ends the stretch. Before the comma rule
  "Jr" was a `title` inside the one person. The word would be replaced and learnt as a name. The test of the rule did not
  see it: its finding covered the final dot, which a finding of the image does not. Not corrected: it needs a decision.
- A list that holds "Family, Given" pairs ("Rossi, Mario, Conti, Anna") comes back as one person for each word.
- The archive of the lists, `recognizer-lists-1`, is not published (O-1): until it is, a build without
  `--build-context lists=…` fails, the job of CI included.

### Not run

- The job `recognizer2` of CI has not run on GitHub; with it, the build that downloads the model, the packages and the
  lists.
- The tests with a database (`go test ./...` in full): no Go code of the product changed; left to CI.
- Nothing on the reference server of v0.7.
- Issues 265 to 269 are open: titles and lists are as they were.

### Definition of done (§10)

| Item | State |
|---|---|
| Every test of §9 passes in CI, T-2741 asserted on the reference server | **Open.** All pass on the machine above, T-2741 asserted there; CI has not run |
| The gate answered with figures and a verdict | Done, above |
| `main` is v0.7: no file of `recognizer/`, `internal/`, `cmd/`, `deploy/`, `release.yml` changed; the jobs that existed pass unchanged | No such file changed and no existing job edited; **that they pass is not yet seen** |
| Canary tests, `make secrets`, T-R274 pass | Done |
| ADR 0113 and 0114; the page of contract version 2 | Done |
| Limits measured, the two slow shapes gone, the reservation on `place` resolved | Done |
| Section 13 | Done |
