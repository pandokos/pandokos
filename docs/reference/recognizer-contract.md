# The recognizer's contract, version 2

The image `pandokos-recognizer` is built from `recognizer/` and speaks this version
([ADR 0113](../adr/0113-the-recognizer-finds-and-pandokos-replaces.md),
[ADR 0114](../adr/0114-kinds-their-levels-language-and-country.md)). Version 1, which v0.7 speaks, is in the history of
the repository.

The recognizer answers one question: where is there personal data in these texts, and of what kind? It keeps nothing
between two requests. JSON over HTTP/1.1, UTF-8.

## Listeners and paths

| Method and path | Listener | Answer |
|---|---|---|
| `GET /healthz` | health, `:8091`, always plain | `200 {"status":"ok"}` while the process runs |
| `GET /readyz` | health | `200 {"status":"ok"}` once the model answers; `503 {"status":"loading"}` before |
| `GET /v2/info` | API, `:8090`, plain or mutual TLS | the catalogue, below |
| `POST /v2/analyze` | API | findings and verdicts of each text |

The paths of version 1 answer `404`. The API authenticates nobody over `http`; with mutual TLS it requires a client
certificate. A `POST` needs `Content-Type: application/json` and `Content-Length`; a body sent with
`Transfer-Encoding` is refused. A caller may send the ID of its own request in `X-Pandokos-Request-Id`; it is written
to the recognizer's log only if it is 1 to 64 letters, digits, `-` or `_`.

The recognizer serves **one request of each connection** and closes it (`Connection: close`). A request, headers and
body, is read within 10 s of the connection, and the handshake of TLS and the headers within the first 3 s. The
request line and the headers are at most 32 KiB together: over it the answer is `invalid_request`. A listener reads at
most 256 connections and 32 bodies at one time; one more is answered `503 overloaded` without being read. One run of
the model happens at a time, and only a bounded number of requests wait for it.

## `POST /v2/analyze`

```json
{"texts": ["Sono il dott. Mario De Luca, tel. 342 000 1234"],
 "language": "it", "country": "IT",
 "kinds": ["person", "phone"],
 "candidates": [[{"start": 14, "end": 19, "mark": "known"}]],
 "timeout_ms": 8000}
```

```json
{"digest": "sha256:<64 hex>",
 "model": {"name": "pii-redactor-base-q8", "digest": "sha256:<64 hex>"},
 "results": [{
   "findings": [
     {"start": 14, "end": 27, "kind": "person", "parts": [
        {"start": 14, "end": 19, "role": "given"},
        {"start": 20, "end": 27, "role": "family"}]},
     {"start": 34, "end": 46, "kind": "phone", "canonical": "+393420001234"}],
   "verdicts": ["name"]}]}
```

The title "dott." is in no finding here: see [names](#names-and-their-parts).

### The request

An object with these members and no other. Refused as `invalid_request`: another member, a member written twice,
`null` for any member, a number that JSON does not have (`NaN`, `Infinity`), a body that is not UTF-8, a text with an
unpaired surrogate.

| Member | | |
|---|---|---|
| `texts` | required | an array of strings, at most `max_texts`; it may be empty, and so may a text |
| `kinds` | required | an array of kinds, each once; it may be empty, and then only verdicts come back |
| `language` | optional | one of the languages of `/v2/info`: the language the text is written in |
| `country` | optional | one of the countries of `/v2/info`: the country whose codes, phone numbers and addresses are meant |
| `candidates` | optional | an array as long as `texts`; for each text an array of candidates, possibly empty |
| `timeout_ms` | optional | a whole number from 1 to 120,000; 30,000 when not given |

A **candidate** is a word the caller points at and asks about: `{"start", "end", "mark"}` and nothing else, where
`mark` is `known` (the caller knows this word as part of a name) or `similar` (it looks like one the caller knows). The
candidates of a text are sorted and do not overlap, each lies inside its text and holds a letter, and one may span
several words ("De Luca"). A request holds at most `max_candidates`.

`timeout_ms` counts from the arrival of the request, the wait in the queue included. It is read between two parts of a
long text and between two texts; when it has passed the answer is `504 timeout`. A caller that goes away does not end
its request: it keeps its place in the queue until it is served or its own time has passed.

### Kinds

| Kind | What it is | Level today |
|---|---|---|
| `person` | the name of a person | measured |
| `address` | a street address, with what goes with it | measured |
| `place` | a place named outside an address | measured |
| `email`, `phone`, `card` | e-mail address, phone number, payment card | measured |
| `tax_code`, `vat`, `identity_document` | national codes, only where a rule of the country verified the form | `tax_code` and `vat` measured, `identity_document` declared |
| `id_code` | any code of a person or a firm: the three above, and what only looks like one | measured |
| `bank_account`, `date`, `organization`, `account`, `secret`, `network_address`, `url`, `coordinates`, `vehicle` | | declared |

**Measured** means that on invented texts written by this project at least 90 values in 100 were replaced, with at most
3 harmless words in 100 marked, for the pairs of language and country that `/v2/info` lists: `it-IT`, `en-GB`,
`en-US`, `fr-FR`, `de-DE`, `es-ES` (`vat` has no `en-US`). **Declared** means that the recognizer searches for the kind
and promises no figure.

- A national kind asked without `country` is the error `country_required`.
- A national kind that the country does not have (`vat` in `US`, `identity_document` in `IT`) is **not** an error:
  nothing is found, and `countries` in the catalogue says where the kind exists. There is no `kind_unavailable` error.
- `phone` without `country`: the rule finds only numbers written with `+`. The model finds others, without
  `canonical`.
- Only the kinds asked are searched, so what is found of a kind can depend on the others asked.
- A request that asks only for national kinds, without candidates, does not run the model.

### The answer

- `results` are as many as the texts, in their order. No text gives context to another.
- Positions count **Unicode code points** of the text as decoded from JSON, from 0; `end` is exclusive. Not bytes and
  not UTF-16 units. `0 ≤ start < end ≤ length`.
- The findings of a text are sorted and **never overlap**; two may touch. There is no score: what is returned is meant
  to be replaced.
- `kind` is always one of those asked. A code that a rule verified has its national kind if that was asked, else
  `id_code` if that was asked. A code that no rule verified is `id_code` or nothing.
- `canonical` is one way to write a value, there only when a rule verified it: `phone` in E.164 form (with a `country`
  or a `+`), `email` in lower case, `bank_account`, `card` and the national codes without signs, in capitals and in
  the compact form of their check. A code that has no check digit is verified by its form alone. A finding with
  `canonical` covers exactly that value. A phone with an extension has none, since the form has no place for the
  extension: the same number with two extensions is two values, each as it is written.
- `parts` is there only for `person`: see below.
- `verdicts` is there exactly when the request has `candidates`: for each text one verdict for each of its candidates,
  in order.
- `digest` identifies the recognizer and `model` names the model, in every answer.

**One finding for each word.** What a rule finds that starts or ends inside a run of Latin letters and digits is not a
value of that rule: `giulia.romano` is no web address ending in `.ro`, and the model decides on it. A letter of another
alphabet ends the run, since many languages write values without a space around them: a word that changes alphabet in its
middle can be found in part. An escape such as `%20` ends the run too: a value can start right after it. An e-mail address is found whole with at most 128
characters before the `@`. Only the kinds asked for are looked for: with `url` and without `email`, of an e-mail address
the domain alone is found. When two things are found in one place, it is decided on whole words:

1. What a rule found wins over what the model says. Words that only the model marked around it take the rule's kind.
2. Between two rules, or two readings of the model, the longer in words wins. Between two rules of equal length, the
   verified value wins, then the order `bank_account`, `tax_code`, `card`, `vat`, `identity_document`, `phone`,
   `email`, `url`, `network_address`, `date`, `address`, `vehicle`. Between two readings of the model of equal length,
   the more likely wins.
3. The words that the loser had alone stay a finding of its kind, without `canonical`, so none of them goes back in
   clear. What a name leaves out is said [below](#names-and-their-parts).

**Two values side by side may come back as one.** Findings of the same kind that follow each other with no other word
between them, and that have no `canonical`, are one finding, with the signs between them inside. So two addresses in
neighbouring cells of a table may be returned as one, with the tab or the `|` in it. Both are replaced in either case.

### Names and their parts

A `person` finding has `parts`, sorted, not overlapping and inside the finding. A part has `role`: `given` (a first
name), `family` (a surname), `name` (which of the two is not known) or `title`.

- There is one part for each word. A particle goes with the word that follows ("De Luca" is one part). Two surnames
  are two parts.
- **A title is in the person only when the model puts it there**, and then it is a part with the role `title`. When the
  model leaves it out, it is not added. **It stays in clear in both cases.**
- Initials, signs and words without a letter are in no part. A person made only of a title or of initials is not
  returned. An initial is one letter that has capitals, with or without a period, or several with one each ("J.-P.").
  A letter that has no capitals, as in Chinese, Arabic or Hebrew, is a word of the name: "王 伟" has two parts.
- A name is divided at the end of a line and at `; : | ! ?`, tabs, quotes and brackets.
- A comma divides a name too, but for two. A comma directly followed by a suffix of the language belongs to the name
  and is not counted: "John Smith, Jr." is one person, with "Jr." a `title` part. The comma of "Family, Given" is the
  only one counted in the name, and what stands before it is one part, or holds no part that the lists give as a first
  name. So "Rossi, Mario" is one person and "Mario Rossi, Anna Conti" are two. In a `language` without lists, or
  without a `language`, a single comma never divides, and two or more do.
- `given` and `family` exist only for a `language` that has lists of names (`roles` in the catalogue). Without one,
  every role is `name`, and without a `language` no title is known.
- A part may have `canonical`: the word with its usual capitals, when the text differs. A word all in capitals gets
  them; a word all in lower case only when no word of the name has them; a word in mixed case is never changed.
  Pandokos refuses the answer when it is anything but the same word in other capitals, since a token restores to it.

What the lists and the titles are:

- The titles of English, French, German and Spanish were **not reviewed by native speakers**.
- The English lists come from England and Wales alone, and count the **births** from 1996 to 2025, not the residents.
  An American name that is rare there is less known to them. The French lists count births too.

### Verdicts

| Verdict | On a `known` word | On a `similar` word |
|---|---|---|
| `name` | the model sees nothing that says it is not a name | it is a name, but another one than the caller's |
| `misspelled` | never | the model is sure that it is a name, and the word is in no list of names or common words: it is the caller's word written wrong |
| `not_a_name` | the model is sure that it is not one | the model does not read it as a name |

- A `known` word is a name unless there is evidence against. A `similar` word is `misspelled` only with evidence for.
- On a candidate judged `name` or `misspelled` no finding of **another kind** is returned: a finding that shared words
  with it loses them. A `person` finding may contain it.
- A candidate that is one word of a longer finding of another kind ("Rosa" in "via Rosa 3", when `address` is asked) is
  `not_a_name`, and the finding stays whole.
- Candidates are judged also when `person` is not asked; then no `person` finding is returned.
- A `similar` candidate needs a `language` that has lists, else `similar_unavailable`.

## `GET /v2/info`

```json
{"contract": "2.0",
 "engine": {"name": "pandokos-recognizer", "version": "1.0.0"},
 "digest": "sha256:<64 hex>",
 "model": {"name": "pii-redactor-base-q8", "digest": "sha256:<64 hex>"},
 "languages": {"it": {"roles": true, "similar": true}},
 "countries": ["DE", "ES", "FR", "GB", "IT", "US"],
 "kinds": {
   "person": {"level": "measured", "measured": ["de-DE", "en-GB", "en-US", "es-ES", "fr-FR", "it-IT"]},
   "vat": {"level": "measured", "measured": ["de-DE", "en-GB", "es-ES", "fr-FR", "it-IT"],
           "countries": ["DE", "ES", "FR", "GB", "IT"]},
   "organization": {"level": "declared"}},
 "limits": {"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000,
            "max_total_chars": 20000, "max_candidates": 4096}}
```

The example is shortened: the answer has every language (`de`, `en`, `es`, `fr`, `it`) and every kind.

- `engine` holds `name`, `pandokos-recognizer`, and `version`, the version of the engine: `1.0.0` in this build.
- `level` is `measured`, with the pairs of language and country where the kind meets the bar, or `declared`. A pair
  that is not listed is `declared` there.
- `countries` is there only for a national kind: where a rule finds it.
- `roles`: first names are told from surnames in the language. `similar`: `similar` candidates can be judged. Both are
  true exactly when the language has its lists.
- `digest` is one SHA-256 of everything an answer depends on: the lines `<sha256>  <path>`, in the order of the paths,
  of the three files of the model, of every file of the modules (the lists included), of every file of the code and of
  the list of packages. A cache of answers keys on it. Thresholds and the size of the parts are not published.
- `model.digest` is the SHA-256 of the lines `<sha256>  <name>` of `config.json`, `model.onnx` and `tokenizer.json`,
  in that order.

## Limits and time

A request holds at most 20,000 characters, in one text or in all of them together. The other limits are in
`/v2/info`.

**A request at the limit can take up to about 30 s.** With every kind, 20,000 characters of ordinary prose of the
generated texts took from 16 to 28.5 s with the recognizer on 2 CPUs of an Intel Xeon at 2.60 GHz, on a machine whose
times varied by as much as 70%. The default `timeout_ms` is 30,000: a caller sets its own time accordingly, and one
that waits less sends less text.

Text of many tokens for each character (emoji, Chinese) is several times slower and can end in `504` under the limit.

A text longer than 512 tokens of the model is read in parts that share 64 tokens; a token read twice keeps the answer
of the part where it is farther from an edge. Rules, findings and candidates are of the whole text.

## Errors

An error is `{"error": {"code": "<code>", "message": "<fixed text>"}}`, and for the first five codes below it may also
hold `"value"`. No message, header or log line holds a part of a request, with that one exception.

| Status | Code | When | Fixed message |
|---|---|---|---|
| 400 | `unknown_kind` | a kind that is not in `/v2/info`; `value` is the kind | `the recognizer does not know a kind` |
| 400 | `unknown_language` | `value` is the language | `the recognizer does not know the language` |
| 400 | `unknown_country` | `value` is the country | `the recognizer does not know the country` |
| 400 | `country_required` | a national kind and no `country`; `value` is the kind | `a kind needs a country` |
| 400 | `similar_unavailable` | a `similar` candidate and no language with lists; `value` is the language, if one was given | `similar words cannot be judged without a language that has lists of names` |
| 400 | `invalid_request` | the request is not the one above | `the request is not valid` |
| 404 | `not_found` | another path, or a path of the other listener | `no such path` |
| 405 | `method_not_allowed` | another method; the answer has `Allow` | `the method is not allowed` |
| 413 | `too_large` | the body, the number of texts, one text, their total or the candidates over a limit; a body without `Content-Length` or with `Transfer-Encoding` | `the request is over a limit, or its length is not declared` |
| 415 | `unsupported_media_type` | another content type | `the content type is not application/json` |
| 503 | `not_ready` | the model is not loaded | `the model is not loaded` |
| 503 | `overloaded` | the queue is full; `Retry-After: 1` | `too many requests are waiting` |
| 504 | `timeout` | `timeout_ms` passed | `the time of the request passed` |
| 500 | `internal` | anything else, a rule that passed its time of 1 s included | `the recognizer failed` |

`value` repeats a name that the caller wrote, so it is bounded: a kind is 1 to 40 lower-case letters and `_`, starting
with a letter, a language 2 or 3 lower-case letters, a country 2 capitals. A member that does not have this form is
`invalid_request`, and nothing of it is repeated. When several names are unknown, the first in the order language,
country, kinds is given. `value` is never logged.

An empty `findings` always means that nothing was found: a failure of the model or of a rule is an error.

A request line or headers that the HTTP server cannot read are answered with the status the server chooses and the
code `invalid_request`. A request line with no version (HTTP/0.9) is answered with the body of `invalid_request`
alone.

## Versions

The path carries the major version and `contract` is `major.minor`. A minor version may add members to answers, and
optional members to requests that `/v2/info` announces. Version 2 is not compatible with version 1.

## Another engine

Another engine is another image that answers this contract and passes its tests against the image, those of
`contract_test.go` in `test/recognizer/` (build tag `recognizer`, the image named by
`PANDOKOS_TEST_RECOGNIZER_IMAGE`). The tests also expect the catalogue and the limits of this engine; an engine that
differs in them changes the tests with it.
