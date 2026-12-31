# The recognizer's contract, version 2, built with and without Presidio

A trial, not product code. One server and one contract ([contract.md](contract.md)), three engines behind it:

| Engine | What it is |
|---|---|
| P, `presidio` | Presidio's analyzer 2.2.366 as a library: the configuration P-b measured in [../kinds/m4](../kinds/m4), with the address of [../kinds/address](../kinds/address) |
| N, `plain` | no Presidio, as measured there: the patterns of v0.7 ported to Python, `phonenumbers` outside Italy, the table of national codes |
| N short, `lean` | no Presidio: the same shapes as P, run by the `regex` package. **Added by this trial**: the 639 lines of the v0.7 port are not the price of leaving Presidio, and without this engine the comparison would say so |

Everything else is shared: the server of v0.7 with the new request and answer, the reading of the model, the modules (TOML: one file a country, one a language, one
for all), the parts of names, the contests between findings, the verdicts. No threshold, shape or rule was chosen here.

## Results

Measure halves of [../kinds](../kinds): six pairs, 16,087 texts. 8-bit model, 2 threads of a shared machine of 4 CPUs, load 0.7 to 1.9 when times were taken.

| | P | N as measured | N short |
|---|---|---|---|
| Tests of the contract passed | 59 of 59 | 59 of 59 | 59 of 59 |
| Right kind, 19 kinds asked, % | 82.7 | 80.9 | 82.7 |
| Covered by something, % | 95.4 | 94.0 | 95.4 |
| Harmless words marked, % | 7.5 | 7.3 | 7.5 |
| Lines of the engine | 80 | 657 | 18 |
| Lines of data it needs that P takes from Presidio | 0 | 0 (it does without) | about 85 |
| Packages installed by pip / in memory | 60 / 42 | 23 / 6 | 23 / 6 |
| Their size, MB, installed / in memory | 305 / 278 | 197 / 172 | 197 / 172 |
| Memory after start, now / highest, MB | 752 / 931 | 683 / 862 | 684 / 863 |
| Ready in, s | 6.3 | 5.9 | 6.3 |
| Short text (up to 200 characters), every kind, p50 / p95 ms | 49 / 137 | 46 / 123 | 52 / 148 |
| Short text, `tax_code` alone, p50 / p95 ms | 1.1 / 1.5 | 1.1 / 1.7 | 1.0 / 1.3 |
| 20,000 characters, every kind, p50 s | 23.7 | 21.1 | 23.9 |
| Rules alone, in process, p50 / p95 ms a text | 0.8 / 3.0 | 0.2 / 1.4 | 0.4 / 2.1 |

- Shared: 1,051 lines of Python (server and limits 525, the rest 526), 293 of data, 314 of tests, counted by `measure/lines.py` for all alike.
- Times between engines differ less than two runs of the same one: the model takes all of it. About 90 MB and 3 s of the start are the lists of names.
- "In memory" is what an image built like that of v0.7 (`--no-deps`) needs. So P adds about 105 MB to an image that already holds a model of 357 MB. No image was built.
- Direct licences: presidio-analyzer and onnxruntime MIT, numpy BSD, tokenizers and phonenumbers Apache 2.0, regex Apache 2.0 and CNRI, python-stdnum **LGPL 2.1 or later** in all three.
- presidio-analyzer 2.2.366 asks for `numpy < 2.5`; the image of v0.7 has 2.5.5, which P would have to go back from. It also brings spaCy, whose classes it imports although no
  spaCy model is used, and pins `preshed` for its sake. The `transformers` conflict seen in an earlier trial does not arise: it is an optional extra.

### Equal to what was measured?

**What is found is equal; the kind it is given is not, and that comes from the contract, not from an engine.**

| | Right kind, % | Covered, % | Harmless, % |
|---|---|---|---|
| P, counted as before / through the contract | 88.2 / **82.7** | 95.44 / 95.42 | 7.48 / 7.47 |
| N, counted as before / through the contract | 86.9 / **80.9** | 94.02 / 94.00 | 7.29 / 7.28 |

Before, a word could have several kinds, and a value was right if one of them was its own. The contract gives each word one finding. Almost nothing goes back in clear (5 values: plates that the model called a person, whose digits or lone letters are no part of a name), but
the label is more often wrong. With all 19 kinds asked, right kind for P, before → contract, lowest pair:
`person` 94.3 → 92.2, `address` 96.4 → 96.4, `place` 89.2 → 85.5, `phone` 98.0 → 96.5, `card` 99.2 → 98.0, `tax_code` 93.1 → 92.9, `identity_document` 84.4 → 76.8, `bank_account` 83.2 → 42.8 (US), `secret` 78.9 → 59.8,
`organization` 41.6 → 15.3, `vehicle` 44.0 → 12.7. Most losses: an organization called a person, a plate or an account number called `id_code`, a password called an account.

With only the measured kinds asked, the two engines are nearly the same, and `place` stays under 90 in it-IT and en-GB. The design calls it measured in it-IT: `/v2/info` still says so, and that has to be decided again:

| P / N as measured | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| person | 94.4 / 94.4 | 96.9 / 96.9 | 96.7 / 96.7 | 92.2 / 92.2 | 94.2 / 94.2 | 96.1 / 96.1 |
| address | 96.4 / 96.4 | 96.9 / 96.9 | 96.9 / 96.9 | 98.8 / 98.8 | 97.6 / 97.6 | 99.2 / 99.2 |
| place | 85.5 / 85.5 | 87.6 / 87.6 | 91.4 / 91.4 | 94.4 / 94.4 | 94.4 / 94.4 | 95.7 / 95.7 |
| email | 100 / 100 | 100 / 100 | 100 / 100 | 100 / 100 | 100 / 100 | 100 / 100 |
| phone | 97.6 / 97.2 | 99.6 / 99.6 | 99.2 / 99.2 | 100 / 100 | 99.2 / 99.2 | 96.5 / 97.3 |
| card | 99.2 / 98.8 | 99.2 / 99.2 | 100 / 100 | 100 / 100 | 99.6 / 99.6 | 99.2 / 99.2 |
| tax_code | 99.6 / 100 | 98.0 / 98.0 | 94.5 / 94.5 | 97.1 / 98.4 | 95.9 / 95.9 | 93.1 / 93.1 |
| vat | 97.5 / 97.9 | 93.5 / 93.5 | - | 95.3 / 95.3 | 98.8 / 98.8 | 98.8 / 98.8 |
| covered, all of these | 98.3 / 98.4 | 99.5 / 99.5 | 98.7 / 98.7 | 98.6 / 98.6 | 98.6 / 98.6 | 99.2 / 99.2 |
| harmless words marked | 5.3 / 5.3 | 2.9 / 2.9 | 2.7 / 2.7 | 4.2 / 4.2 | 5.0 / 5.0 | 4.3 / 4.3 |

"Longest, then likeliest" is the rule of the design for a contest, with a tie decided here. Of four ways tried it loses least (82.7; the others 81.2 to 82.2), so the loss is the price of one kind a word and not of this choice.

### Differences between the engines

- **P and N short: 78 texts of 16,087 (0.5%)**, 76 addresses of the web and 2 bank accounts with other borders. Same number of findings, same figures in every kind and pair to the decimal.
- **P and N as measured: 1,409 texts (8.8%).** Nearly all from what N has no rule for: addresses of the web, network addresses, numeric dates, the British plate. It is lower there
  (url 85 to 92 against 100, dates 45 to 74 against 64 to 81) and better on `account` (69 to 85 against 56 to 72). In 78 cards one engine verifies the value and the other does not.
- Presidio's e-mail class drops an address whose ending is not public (`.local`, `.example`): the model still finds it, without `canonical`.

### Verdicts

Every first name and surname of the texts as a `known` candidate (3,927 words): **all are kept with `person` alone; 96.2 to 98.6% when every kind is asked.** The others are inside a longer finding of another kind, mostly an address, then a place, and are replaced
with it (OPEN 16). The bar of 99% set for known words therefore holds for the judgement and not for the answer. No finding of another kind was left on a word judged a name.
Not measured here: common words judged a name, and similar words; they are those of [../kinds/known](../kinds/known), whose bars are used as they are.

## What Presidio does here

| Feature | Used? |
|---|---|
| Registry and choice of the recognizers by entity | yes: an entity is a rule of the modules. A dictionary does it in N |
| `PatternRecognizer`: expressions, then a check | yes: a few lines of N |
| Classes for e-mail, IBAN, card | yes, with our shapes in place of theirs |
| Classes for url, IP, MAC, date, British plate | yes, as they are: the only recognition that comes from upstream |
| Phone class | yes; it calls `phonenumbers`, as N does |
| Threshold | yes: under it the weak shapes of the stock classes disappear |
| Removal of duplicates | worked around: within an entity it drops a finding inside another, so the model's entities have names of their own; the contests are ours |
| Language | bypassed: one fixed label |
| NLP engine, context words, spaCy | bypassed: the empty engine, which still imports spaCy |
| Configuration in YAML, HTTP service, anonymizer, decision log | not used |

P is all adapter: N short does the same in 18 lines, and the other 62 make rules, model and errors go in and out of Presidio. Four things have to be known and covered, and each has a line here:

- by default the first e-mail makes Presidio ask two hosts for a list of domains; switched off by a variable;
- a pattern that takes more than its limit (60 s by default) is skipped with a warning, and an entity it does not know is ignored with another: a silent hole. `Silent` turns both into an error;
- one message of the IBAN class would write the value in the log (read in the source, not provoked); its log is cut off;
- a finding of the model inside a rule's, or the reverse, is lost if both have the same entity.

An exception in a recognizer does come out of Presidio and becomes `internal`: tested.

**Lost by dropping it.** Upstream's recognizers for other countries: 81 classes for 18 countries, 46 with a check, 17 with no check and only scores that the threshold drops. Of those for our six countries
[../kinds/m4](../kinds/m4) found our table equal or better but for the German VAT number (99.2 against 98.8) and the identity documents of Germany (93.4 against 90.9) and Spain (93.9 against 88.6). Also lost: corrections by others, and a name that contributors know.
What they know of it, though, is mostly what is bypassed here.
**Kept without it.** python-stdnum has 213 modules for 90 countries, and it is the check behind every code of the table.

### Growing

Tried on a copy, the same for all three engines, with no line of code:

- **A country** (Portugal: tax code, VAT number, phone): one new file, `modules/countries/PT.toml`, 9 lines. The phone region is the name of the file; the check is `pt.nif` of python-stdnum; `/v2/info` shows it at once.
- **A kind found by an expression**: 4 lines in the file of the country or in `international.toml`. It is `declared`.
- An upstream class of Presidio needs a line with `stock` in P. N needs its shapes copied. In P a class with a constructor of its own needs code.

A country also needs texts to be measured: that is the real work and it does not depend on the engine.

### Upgrades and risk

- Presidio, from its index and its changelog: 6 releases in the ten months to October 2026, two of them two days apart. 2.2.365 announces that an entity not known will raise an error in a future version; P never asks
  for one. The last change marked as breaking (2.2.361) was in the anonymizer. A change in a stock class changes what is found without a change here: the measure has to be run again at each upgrade.
- **The stock expression for addresses of the web is slow on hostile texts**, in P and in N short, which copies it: 2.7 s for 5,000 characters of `ab.ab.ab.`; at 20,000 it passes the limit of 5 s and the request fails. N as measured has no such expression: its worst
  of twelve hostile texts is 1.4 s. The expression has to be rewritten or bounded before use, whichever engine is taken.
- P loads about 36 more packages, among them an HTTP client, a YAML reader and a template engine. No YAML is read here.

## Limits

- 20,000 characters take about 24 s with this model and 2 threads, and the default time is 30 s: a request at the limit of 60,000 cannot be answered in it. The limits of the contract are those of v0.7 and its model.
- P was measured over HTTP on all six pairs. N as measured was on it-IT and en-GB, N short on it-IT and de-DE; the others come from `measure/offline.py`, whose findings were identical to those over HTTP in all 26,921 texts where both exist.
- The tests and the server ran on a host, with plain HTTP. TLS is as copied. The queue and the slow connections of v0.7 have no test here.
- "Covered" counts the whole finding. Of a person only the parts become tokens: initials and signs stay in clear, as the design wants, and are counted as covered.
- Titles for English, French, German and Spanish were written for the trial and not measured. The figures count whole names, not parts, roles or capitals.
- Texts are made up and of one author's shapes: see [../kinds](../kinds).

## How to run

The texts and the lists of names are made by [../kinds](../kinds) and are not here, nor is the model (`config.json`, `model.onnx`, `tokenizer.json` in one folder).

```sh
python3 -m venv p && p/bin/pip install -r requirements-p.txt     # engine P
python3 -m venv n && n/bin/pip install -r requirements-n.txt     # engine N, both
export MODEL=... KINDS_DATA=/tmp/pandokos-kinds CONTRACT_OUT=/tmp/pandokos-kinds/contract-out NAMES=/tmp/pandokos-kinds/names
python3 measure/lists.py /tmp/pandokos-kinds/lists-out $NAMES

PY=p/bin/python measure/serve.sh presidio 8190 /tmp/recognizer.log       # or: PY=n/bin/python ... plain | lean; prints the process
python3 measure/collect.py 8190 presidio measure                         # the texts through the contract
python3 measure/verdicts.py 8190 measure
PY=p/bin/python python3 measure/cost.py presidio 8290                    # starts and stops its own server
p/bin/python measure/rules.py presidio; p/bin/python measure/packages.py presidio; python3 measure/lines.py
RECOGNIZER_ENGINE=presidio p/bin/python -m pytest tests                  # needs pytest; starts its own servers. RECOGNIZER_PORT: one already running
```

With the environment of `../kinds/address` (it reads the cached probabilities): `measure/tables.py measure`, `measure/differ.py measure`, `measure/offline.py measure compare|save|few|contest [ENGINE]`.
