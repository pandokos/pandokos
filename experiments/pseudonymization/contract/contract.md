# The recognizer's contract, version 2 (trial)

What changes from [version 1](../../../docs/reference/recognizer-contract.md), and the full request, answer, description and errors.
Not named here means unchanged: listeners, health, TLS, the reading of the request and its times, the queue, the log. The paths are
`GET /v2/info` and `POST /v2/analyze`; those of version 1 are gone.

"OPEN" marks what the design does not say and was decided here, with the simplest choice. Each has a number, used in [README.md](README.md).

## `POST /v2/analyze`

```json
{"texts": ["Sono il dott. Mario De Luca, tel. 342 000 1234"],
 "language": "it", "country": "IT",
 "kinds": ["person", "phone"],
 "candidates": [[{"start": 14, "end": 19, "mark": "known"}]],
 "timeout_ms": 8000}
```

```json
{"model": {"name": "horizon-base", "digest": "sha256:<64 hex>"},
 "results": [{
   "findings": [
     {"start": 8, "end": 27, "kind": "person", "parts": [
        {"start": 8, "end": 13, "role": "title"},
        {"start": 14, "end": 19, "role": "given"},
        {"start": 20, "end": 27, "role": "family"}]},
     {"start": 34, "end": 46, "kind": "phone", "canonical": "+393420001234"}],
   "verdicts": ["name"]}]}
```

### The request

An object with these members and no other. A member written twice, a number that JSON does not have, a body that is not UTF-8 and a text
with an unpaired surrogate are refused, as in version 1.

| Member | | |
|---|---|---|
| `texts` | required | an array of strings |
| `kinds` | required | the kinds wanted, each once. **OPEN 1:** the array may be empty: then only verdicts come back |
| `language` | optional | the language the texts are written in, one of `/v2/info` |
| `country` | optional | the country they are about, one of `/v2/info` |
| `candidates` | optional | for each text, the words that the caller found by itself: an array as long as `texts` |
| `timeout_ms` | optional | as in version 1 |

An absent `language` or `country` is not `null`: `null` is refused.

**A candidate** is `{"start", "end", "mark"}`, `mark` being `known` (a word the caller knows) or `similar` (one that is almost a word it
knows). **OPEN 2:** those of a text are in order and do not overlap; each lies in its text and holds a letter; anything else is
`invalid_request`. A candidate may hold several words ("De Luca"). The most in one request is `max_candidates`, all texts together.

**Kinds.** `person`, `address`, `place`, `email`, `phone`, `card`, `bank_account`, `date`, `organization`, `account`, `secret`,
`network_address`, `url`, `coordinates`, `vehicle`, `id_code`, and the national ones `tax_code`, `vat`, `identity_document`. `id_code` is
any code of a person or a firm: the three national kinds, and what only looks like such a code.

- A national kind has a value only where a rule of the country found it. `id_code` also gives what the model alone finds.
- **OPEN 3:** a national kind without a `country` is the error `country_required`; one that the country does not have (`vat` in `US`) is
  `kind_unavailable`. It is the caller that leaves out what a country lacks, reading `/v2/info`: a tenant with texts of several countries needs it.
- **OPEN 4:** `phone` without a `country` finds by rule only numbers with an international prefix; the model finds the others, with no `canonical`.
- **OPEN 5:** the kinds asked are the only ones looked for, so what is found of a kind can depend on the others asked: with `place` alone the town of an
  address is a `place`, with both it is in the `address`; a number that is asked as `phone` can be a `card` when `card` is asked too.

### Findings

- `results` are as many as the texts, in their order; a text may be empty. No text gives context to another.
- Positions count **Unicode code points**, from 0, `end` exclusive, as in version 1. `0 ≤ start < end ≤ length`.
- The findings of a text are sorted and **never overlap**; two may touch. There are no scores: all that is returned is to be replaced.
- `kind` is always one of those asked. **OPEN 6:** a code that a rule verified is given its national kind if that was asked, else `id_code`; one
  that no rule verified is `id_code`, or nothing if `id_code` was not asked. So `["id_code"]` gives `id_code` alone, `["id_code", "tax_code"]` both.
- `canonical` is one way to write the value, the same however it is written in the text. It is there only when a rule verified the value: `phone`
  (E.164), `bank_account`, `card` and the national codes (no signs, capitals), `email` (lower case). **OPEN 7:** `url`, `network_address`, `date` and the
  others never have it; a code with no check digit has it on its form alone (the British National Insurance number); which e-mails have it can
  depend on the engine (README, "Differences").
- **OPEN 8:** a finding with `canonical` covers exactly that value. When more words beside it are to be replaced, they are another finding of the same kind without `canonical`.

**When two things are found in one place** one finding is given:

1. what a rule found wins over what the model says; the words that only the model marked around it take the kind of the rule;
2. between two rules, or two kinds of the model, the longer in words wins. **OPEN 9:** on equal length the verified value, then a fixed order of kinds between rules
   (`bank_account`, `tax_code`, `card`, `vat`, `identity_document`, `phone`, `email`, the rest); the more likely between kinds of the model;
3. the words that the loser had alone stay as a finding of its kind, without `canonical`: nothing found goes back in clear.

**The parts of a `person`**, sorted and not overlapping, inside the finding:

- `role` is `given`, `family`, `name` (not known) or `title`. Each first name and each surname is a part, a particle goes with its word ("De Luca"); two
  surnames are two parts. The caller writes one token for each part but titles.
- **OPEN 10:** parts do not cover the whole finding. What is in none stays in clear: spaces, signs, words with no letter, initials ("M."). A suffix ("Jr") is a `title`. A title is there only
  if the model marked it as part of the person.
- **OPEN 11:** a person made of a title or initials alone is not returned. A name does not go across the end of a line, `; : | ! ?`, quotes or brackets: it is divided there.
- **OPEN 12:** a part has `canonical`, the word with its usual capitals, when that differs from the text ("ROSSI" → "Rossi"). It is no verified value.
- **OPEN 13:** without `language`, or with one that has no lists (`roles` in `/v2/info`), every role is `name`; without `language` no title is known.

### Verdicts

`verdicts` is there when `candidates` is: one for each candidate, in the same order.

| Verdict | `known` | `similar` | What the caller does |
|---|---|---|---|
| `name` | nothing says that it is not a name | a name, but **another** one: the word exists by itself, or the model is not sure | `known`: writes the token it has. `similar`: does not; the finding there, if any, is a new value |
| `misspelled` | never | the model is sure of a person **and** the word is in no list of names or common words | writes the token of the word it is similar to |
| `not_a_name` | the model is sure that it is no name | the model sees no person | does not apply what it knows; the findings there hold |

The side on which to err is fixed: a `known` word is a name unless there is evidence against it; a `similar` one is `misspelled` only with evidence for it.
**OPEN 14** is the first row for `similar`: the design's table gives one effect to `name`, "writes the token that the scope has", which would merge Giovanna with Giovanni.

- On a candidate judged `name` or `misspelled` no finding of another kind is returned: a finding that shared words with it has lost them. **OPEN 15:**
  a `person` finding may cover it (the design's own example does), and it is the verdict that decides which token those words get. A candidate that cuts a part ("Luca" in "De Luca") is judged and the
  part is not changed: the caller must not point at half a name.
- **OPEN 16:** a candidate that is one word of a longer finding of another kind ("Rosa" in "via Rosa 3", in "rosa.conti@gmail.com") is `not_a_name`, and the finding stays whole. Taking the words out would leave
  the rest of the address in clear or in pieces.
- **OPEN 17:** candidates are judged also when `person` is not among the `kinds`; no `person` finding is then returned. A candidate of several words is judged by the likeliest of them.
- **OPEN 18:** a `similar` candidate needs a `language` that has lists (`similar` in `/v2/info`): else the error is `similar_unavailable`.

### Long texts

**OPEN 19:** a text longer than 512 tokens of the model is read in parts that share 64 tokens; a token read twice keeps the answer of the part where it is farther from an edge. Rules, contests, findings
and candidates are of the whole text, after the parts are put together: no finding ends at an edge and a candidate can fall anywhere. `timeout_ms` is read between
two parts and between two texts, not inside a rule.

The model runs only if a kind that it reads is asked or a text has candidates: `["tax_code"]` uses rules alone.

## `GET /v2/info`

```json
{"contract": "2.0",
 "engine": {"name": "pandokos-recognizer", "version": "2.0.0"},
 "model": {"name": "horizon-base", "digest": "sha256:<64 hex>"},
 "languages": {"it": {"similar": true, "roles": true}, "en": {"similar": true, "roles": true}},
 "countries": ["DE", "ES", "FR", "GB", "IT", "US"],
 "kinds": {
   "person": {"level": "measured", "measured": ["it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES"]},
   "place": {"level": "measured", "measured": ["it-IT", "en-US", "fr-FR", "de-DE", "es-ES"]},
   "vat": {"level": "measured", "measured": ["it-IT", "en-GB", "fr-FR", "de-DE", "es-ES"], "countries": ["DE", "ES", "FR", "GB", "IT"]},
   "organization": {"level": "declared"}},
 "limits": {"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000, "max_total_chars": 60000, "max_candidates": 4096}}
```

(Shortened: every language and kind has its entry.) **OPEN 20:** the shape of the catalogue.

- `level` is `measured`, with the pairs of language and country where the kind reached the threshold of the project, or `declared`: found, with no promise. A
  pair that is not listed is `declared` there.
- `countries` is there only for a national kind: where it can be asked.
- `similar`: whether similar words can be judged in the language; `roles`: whether first names are told from surnames.
- The thresholds of the model and the size of its parts are not published: they are of the recognizer. A cache of results keys on `engine.version` and the model's digest.

## Errors

The form is that of version 1, `{"error": {"code", "message"}}`, with its codes. New:

| Status | Code | When | Fixed message | `value` |
|---|---|---|---|---|
| 400 | `unknown_kind` | a kind that is not in `/v2/info` | `the recognizer does not know a kind` | the kind |
| 400 | `unknown_language` | | `the recognizer does not know the language` | the language |
| 400 | `unknown_country` | | `the recognizer does not know the country` | the country |
| 400 | `country_required` | a national kind and no `country` | `a kind needs a country` | the kind |
| 400 | `kind_unavailable` | a national kind that the country does not have | `a kind does not exist in the country` | the kind |
| 400 | `similar_unavailable` | OPEN 18 | `similar words cannot be judged without a language that has lists of names` | the language, if given |

**OPEN 21:** `error.value` is the first unknown name, in the order language, country, kinds. It is an exception to "no message holds a part of a request", so it is bounded: a kind is `[a-z][a-z_]{0,39}`, a
language `[a-z]{2,3}`, a country `[A-Z]{2}`; what does not look like that is `invalid_request`, and nothing is repeated. `value` is never in the log.

`too_large` also covers `max_candidates`. `internal` is the answer to **any** failure of the model or of the engine, a rule skipped because it took too long included: an empty `findings` always
means that nothing was found.

**OPEN 22:** a recognizer with no model (rules alone) is not described: what `model` would hold, which kinds it would list and whether it could take candidates. It was not built.
