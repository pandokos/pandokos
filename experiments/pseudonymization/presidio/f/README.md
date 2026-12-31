# Trial F: context words with a small spaCy model beside our model

Run on 2026-12-29: `presidio-analyzer` 2.2.366, spaCy 3.8.21, the `*_sm` models 3.8.0, torch 2.16.0 (CPU),
transformers 5.27.1, Python 3.13, a shared 4-core virtual machine. Model `Horizon-Labs/pii-redactor-base`, local files.

Context words do nothing with the NoOp NLP engine (no tokens, no lemmas). Does a small spaCy model per language make
them work, what does it gain, what does it cost?

## Answer

- **It makes them work, and the gain is small.** No finding is gained or lost at Presidio's default threshold (0):
  context only raises scores. At a threshold of 0.5, context brings back 5-17% of the phone numbers (all are below it
  without), and 4% of the tax codes with a wrong check character.
- **It never touches what our model finds** in the stock set-up: names, addresses and harmless words are identical
  with and without spaCy (7,071 findings, same spans, same scores).
- **The stock context words are mostly English**, in every language. The Italian words for "phone" and "number"
  raise nothing.
- **Cost:** about 30 MB for one language, 475 MB for five (with one shared copy of our model); 3-10 ms at the median (one language, or five with one shared model).
- **Verdict: not worth it as stock.** A gain would need context words of ours per language (not measured).

## Variants

| | NLP engine | Model runs in |
|---|---|---|
| 0 | NoOp (trial A) | `HuggingFaceNerRecognizer` |
| 1 | `SpacyNlpEngine`, `*_sm` of the language, `SpacyRecognizer` listed with `enabled: false` | `HuggingFaceNerRecognizer` |
| 2 | `TransformersNlpEngine`: `*_sm` plus our model in a spaCy component | the engine, read by `TransformersRecognizer` |

In all three the default rule recognizers of each language are added. Trial A's configuration had only the model; its
figures were re-run here first and are identical (they do not change when the rules are added).

Variant 1: spaCy's own NER still **runs** (the stock engine has no switch for it); its findings are never returned.

Variant 2 does **not** need `spacy-huggingface-pipelines`. That package (0.0.4) requires `transformers<5`; Presidio
2.2.366 ships its own component in its place (`nlp_engine/huggingface_token_pipe.py`, whose text says so). Nothing was
downgraded.

## a. Names, addresses, harmless words

`measure` halves of `../../languages`, trial A's scorer. Variant 0 sends every text as `en` (as trial A), 1 and 2 the
language of the text. "2 max" is variant 2 with the aggregation of the package's sample configuration.

Threshold 0.3:

| variant | | it | en | fr | de | es | mean |
|---|---|---|---|---|---|---|---|
| 0 and 1 | names % | 85.2 | 85.2 | 86.8 | 89.0 | 87.2 | 86.7 |
| | addresses % | 82.4 | 87.6 | 69.1 | 78.8 | 66.7 | 76.9 |
| | harmless /100 | 0.5 | 0.7 | 0.6 | 0.7 | 0.6 | 0.6 |
| 2 (`simple`) | names % | 84.8 | 83.8 | 86.6 | 88.4 | 87.0 | 86.1 |
| | addresses % | 82.4 | 87.3 | 69.1 | 78.8 | 66.4 | 76.8 |
| | harmless /100 | 0.5 | 0.7 | 0.6 | 0.7 | 0.6 | 0.6 |
| 2 max | names % | 67.2 | 63.4 | 66.5 | 71.3 | 61.8 | 66.0 |
| | addresses % | 30.3 | 45.5 | 24.5 | 30.0 | 27.9 | 31.6 |
| | harmless /100 | 0.4 | 0.6 | 0.3 | 0.6 | 0.4 | 0.4 |

Threshold 0.5:

| variant | | it | en | fr | de | es | mean |
|---|---|---|---|---|---|---|---|
| 0 and 1 | names % | 83.0 | 82.8 | 85.4 | 88.2 | 85.4 | 85.0 |
| | addresses % | 81.8 | 84.2 | 68.5 | 78.5 | 65.8 | 75.8 |
| | harmless /100 | 0.5 | 0.6 | 0.5 | 0.7 | 0.5 | 0.6 |
| 2 (`simple`) | names % | 82.6 | 81.6 | 84.4 | 87.4 | 85.0 | 84.2 |
| | addresses % | 81.2 | 83.6 | 68.5 | 78.5 | 65.5 | 75.5 |
| | harmless /100 | 0.4 | 0.6 | 0.5 | 0.7 | 0.5 | 0.5 |
| 2 max | names % | 66.0 | 62.2 | 66.3 | 70.7 | 60.8 | 65.2 |
| | addresses % | 30.0 | 43.9 | 24.5 | 30.0 | 27.6 | 31.2 |
| | harmless /100 | 0.4 | 0.5 | 0.3 | 0.6 | 0.3 | 0.4 |

**Variant 2 decodes the top label only, like variant 0**: the component calls the `transformers` pipeline with an
`aggregation_strategy` (source). Its `simple` scores are the same as variant 0's on the same span. It differs because
it widens each span to spaCy's tokens (`contra` becomes `contrada`) and drops a prediction that then overlaps the one
before: 15 names and 3 addresses found by 0 are missed by 2, 2 addresses the other way round. Like the recognizer, the
component answers a failing model with no findings and a warning (source, not exercised).

## b. What context changes

`context.py` runs the rules on trial B's inputs with NoOp and with spaCy and compares finding by finding. "Six": trial
B's six recognizers (phone region IT, language it). "Default": the default recognizers of the language. All findings
are the same in both engines; only scores differ.

The default threshold of `AnalyzerEngine` and of the shipped configuration is **0**; the model's recognizer has its own,
0.3. The enhancer adds 0.35 and lifts to at least 0.4, capped at 1. It looks at the lemmas of **5 words before** the
value, none after, and matches by **substring**.

### Scores raised

| Input | Kind | Findings | Raised | From → to | Words |
|---|---|---|---|---|---|
| structured-measure (six) | phone | 2,138 | 117 | 0.4 → 0.75 | cell 92, mobile 14, number 11 |
| conversations (six) | phone | 504 | 84 | 0.4 → 0.75 | cell 84 |
| | IBAN | 498 | 64 | 0.5 → 0.85 | iban 64 |
| mistyped, tax codes redrawn (six) | tax code | 1,417 | 73 | 0.3 → 0.65 | cf 73 |
| the strings of `phones.py`, `protect.py` (six) | tax code | 8 | 3 | 0.3 → 0.65 | cf 3 |
| structured-negative (six, default), five languages (default), other Italian texts, structured-mistyped as it is | all | | 0 | | |
| structured-measure and redrawn: other kinds | | | 0 | | |

"Redrawn" is `../b/causes.py`'s: the town code of the corpus is one Presidio refuses. Findings scored 1.0 (e-mail,
card, VAT, a right IBAN or tax code) cannot rise.

### Found % and harmless findings

Found: a finding of the kind holds the whole value. Harmless: overlaps no labelled value. Without → with context.

| Input, kind | Values | Found, t=0 | Found, t=0.5 | Harmless, t=0 | Harmless, t=0.5 |
|---|---|---|---|---|---|
| structured-measure, phone | 2,000 | 95.80 → 95.80 | **0.00 → 5.30** | 0 → 0 | 0 → 0 |
| conversations, phone | 504 | 100 → 100 | **0.00 → 16.67** | 0 → 0 | 0 → 0 |
| conversations, IBAN | 498 | 100 → 100 | 100 → 100 | 0 → 0 | 0 → 0 |
| mistyped redrawn, tax code | 2,000 | 70.85 → 70.85 | **0.00 → 3.65** | 0 → 0 | 0 → 0 |
| structured-measure, e-mail / IBAN / card / VAT | 2,000 each | unchanged | 100 / 88.70 / 61.55 / 83.00, unchanged | 0 → 0 | 0 → 0 |
| conversations, e-mail | 500 | 74.00 → 74.00 | 74.00 → 74.00 | 0 → 0 | 0 → 0 |
| structured-negative (six), phone / VAT | - | | | 118 / 4, unchanged | 0 / 4, unchanged |
| structured-negative (default), date / phone / VAT / UUID | - | | | 246 / 139 / 4 / 3, unchanged | 227 / 0 / 4 / 3, unchanged |

One thing the "harmless" count does not show: in structured-measure, **11 VAT numbers taken as phones** (the JSON key
`vat_number` holds `number`) rise above 0.5. A wrong kind on a real value.

Trial B said a threshold that removes the phone's false positives removes all phones. With context it keeps 5-17% of
the phones: the conclusion stands.

### Which stock recognizers have context words

Every default rule recognizer has some. In it, en, fr, de, es they are **the same English words**: phone (`phone`,
`number`, `telephone`, `cell`, `cellphone`, `mobile`, `call`), e-mail (`email`), IBAN (`iban`, `bank`, `transaction`),
URL, IP, MAC, date (`date`, `birthday`), crypto, medical licence, UUID; card (in en, es, it only; es adds `tarjeta`,
`credito`). The English-only defaults (US, UK) have English words. Not on by default: the Italian ones (`codice
fiscale`, `cf`; `piva`, `partita iva`, `pi`; licence, identity card, passport in Italian), the German ones (German
words), the Spanish DNI/NIE. `SpacyRecognizer`, `TransformersRecognizer` and `HuggingFaceNerRecognizer` have none.

The everyday word before `342 000 1234` (0.40 alone, 0.75 when a context word is seen):

| lang | raises | does not |
|---|---|---|
| it | cellulare | telefono, numero, chiamami al |
| en | phone, my number is, mobile | call me on |
| fr | téléphone | portable, mon numéro, appelez le |
| de | - | Telefon, Handy, meine Nummer, Mobil |
| es | - | teléfono, móvil, mi número, llámame al |

How the matching behaves (`probes.py`):

- A context word of two words (`partita iva`, `codice fiscale`) is compared with one lemma at a time: **never matches**
  text.
- Substring: `cancellato` fires `cell`; `spiegare` fires `pi`.
- A word after the value is ignored.

### Does context change a model finding?

Not as stock: `HuggingFaceNerRecognizer` has no context words, so the enhancer skips it, also when the request sends
`context`. It **does** take part if given words: with `context = ["nome"]` set on the recognizer (not stock, set from
Python), its phone finding went from 0.90 to 1.00. The same holds for `TransformersRecognizer` by the source (not
exercised).

## c. Cost

In-process `analyze`, rules and model, 2 threads, trial A's 300 messages, median of three interleaved runs. Time of the
language `en`; every configured language is warmed up. "Shared" is one loaded model for all languages (an `lru_cache`,
not stock).

| Set-up | Variant | Model copies | p50 ms | p95 ms (runs) | peak RSS MB |
|---|---|---|---|---|---|
| one language | 0 | 1 | 157 | 201 (220, 186, 201) | 1,386 |
| | 1 | 1 | 160 | 205 (206, 202, 205) | 1,417 |
| | 2 | 1 | 154 | 196 (196, 195, 202) | 1,417 |
| five, shared | 0 | 1 | 145 | 189 (189, 184, 191) | 1,386 |
| | 1 | 1 | 155 | 198 (208, 193, 198) | 1,861 |
| | 2 | 1 | 147 | 187 (197, 185, 187) | 1,642 |
| five, as configured | 0 | 5 | 151 | 195 (181, 195, 250) | 3,614 |
| | 1 | 5 | 165 | 240 (196, 295, 240) | 4,014 |
| | 2 | 5 | 158 | 261 (204, 302, 261) | 3,982 |

Stock, **each of the three variants loads five copies of our model** for five languages (variant 2 one per spaCy
pipeline). The p95 of the five-copy runs varies too much to compare. The five small spaCy models take about 95 MB on
disk. Resident memory of the model grows with the variety of the text (trial A).

## d. Languages

spaCy 3.8 ships a trained pipeline **with a lemmatizer** for 22 languages (from `compatibility.json` and the `meta`
files of the `_sm` packages): ca, da, de, el, en, es, fi, fr, hr, it, ko, lt, mk, nb, nl, pl, pt, ro, ru, sl, sv, uk.
Japanese and Chinese have pipelines without a lemmatizer component (whether the Japanese tokenizer gives lemmas by
itself was not checked); `xx` has only NER or sentence splitting.

**The languages the model card declares: not known here.** The local model folder has no card, and the earlier trials
do not list them. The comparison was not made.

A language with no spaCy model:

- Not configured: the request fails, `No matching recognizers were found to serve the request.`
- A blank pipeline (`spacy.blank("pt")`, `"it"`, `"xx"`, saved to a folder), with the `spacy` or the `slim` engine:
  loads, but every lemma is empty and **context from the text never fires**. The `context` of a request still works
  (as with NoOp).
- By the source, a model name that is neither installed nor a folder is **downloaded** at start-up.

## e. Ten outcomes changed by context

The first six are corpus or trial B strings; the others are probes written for this trial. All data is invented.

| # | Text | Value | Score | Word | For |
|---|---|---|---|---|---|
| 1 | `Riepilogo / Mobile 3984014612 / Grazie` | phone | 0.4 → 0.75 | mobile | better |
| 2 | `\| cellulare \|3950267051\| nuovo \|` | phone | 0.4 → 0.75 | cell | better |
| 3 | `iban it06r9999934338025847511628` | IBAN | 0.5 → 0.85 | iban | better, above a threshold over 0.5 |
| 4 | `cfIntestatario=LMBVNT37T04M999G&...` | tax code, wrong check | 0.3 → 0.65 | cf | better |
| 5 | `CF: VRDGNN92T10M999U` | tax code, wrong check | 0.3 → 0.65 | cf | better |
| 6 | `{"osservazioni": ..., "vat_number": 37244730455}` | VAT number as phone | 0.4 → 0.75 | number | **worse** |
| 7 | `ha cancellato l'ordine 342 000 1234` | order number as phone | 0.4 → 0.75 | cell | **worse** |
| 8 | `téléphone 342 000 1234` (fr) | phone | 0.4 → 0.75 | phone | better |
| 9 | `342 000 1234`, request `context: ["cellulare"]` | phone | 0.4 → 0.75 | cell | better; needs no spaCy |
| 10 | `il mio nome: ..., telefono 342 000 1234`, recognizer given `nome` | the model's phone | 0.90 → 1.00 | nome | not stock |

## Not done, not verified

- `it-choose.jsonl`, part of trial B's "other Italian texts", was left out.
- Languages of the model card (above).
- Context words of ours, in the users' languages; any other enhancer setting (window, `whole_word`, factor).
- The model alone on trial B's inputs (only the five-language corpus): its recognizer takes no part anyway.
- The HTTP service, concurrent requests, long texts, the reference server, ONNX in variant 1.
- Variant 2 was not measured with spaCy's NER or parser changed, nor with `stride` or `alignment_mode` changed.
- Variant 1 with spaCy's NER and parser disabled (would cost less; needs code of ours).

## Files and how to run

| File | What it does |
|---|---|
| `engine.py` | the three variants, from `../a/conf/recognizer.yaml` |
| `quality.py`, `tables.py`, `compare.py` | part a, and the model's findings compared |
| `context.py`, `effect.py` | part b on the rules |
| `probes.py` | single cases: words, the model, blank pipelines |
| `latency.py` | part c |

```sh
# from the root of the repository. W/models holds pii-redactor-base; messages.json is trial A's (../a/messages.py)
W=/tmp/presidio-f; F=experiments/pseudonymization/presidio/f
export F_OUT=$W F_MODELS=$W/models HF_HUB_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1 OMP_NUM_THREADS=2
python3.13 -m venv $W/vf && $W/vf/bin/pip --no-cache-dir install torch==2.16.0 --index-url https://download.pytorch.org/whl/cpu
$W/vf/bin/pip --no-cache-dir install presidio-analyzer==2.2.366 spacy==3.8.21 transformers==5.27.1
for m in it_core_news en_core_web fr_core_news de_core_news es_core_news; do $W/vf/bin/pip --no-cache-dir install --no-deps \
  https://github.com/explosion/spacy-models/releases/download/${m}_sm-3.8.0/${m}_sm-3.8.0-py3-none-any.whl; done

for v in 0 1 2; do for l in it en fr de es; do $W/vf/bin/python $F/quality.py $v $W/q-$v.jsonl --lang $l; done; done
# "2 max": quality.py 2 ... --aggregation max; trial A's own set-up: quality.py 0 ... --no-rules
# tables.py needs what ../../languages/run.py imports (numpy, onnxruntime, tokenizers: the venv vb of ../a)
$VB/bin/python $F/tables.py 0=$W/q-0.jsonl 1=$W/q-1.jsonl 2=$W/q-2.jsonl
$W/vf/bin/python $F/compare.py $W/q-0.jsonl $W/q-1.jsonl
$W/vf/bin/python $F/context.py && $W/vf/bin/python $F/effect.py
$W/vf/bin/python $F/probes.py
# alone on the machine, the three variants in turn, three times: one language, five with --share, five without
$W/vf/bin/python $F/latency.py 0 $W/messages.json en
$W/vf/bin/python $F/latency.py 1 $W/messages.json it en fr de es --share
```
