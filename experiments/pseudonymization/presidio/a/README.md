# Trial A: the model inside Presidio

Run on 2026-12-29 with `presidio-analyzer` 2.2.366, torch 2.16.0 (CPU), Python 3.13, on a shared 4-core virtual machine.
Model `Horizon-Labs/pii-redactor-base`. Presidio runs with the NoOp NLP engine and its `HuggingFaceNerRecognizer`;
no spaCy model. Corpus: the `*-measure.jsonl` halves of `../../languages`, scored with the functions of
`../../languages/score.py`.

## Answer

- **Quality is not confirmed.** Presidio configured finds 86.7% of names and 76.9% of addresses, against 93.0% and
  87.8% of the earlier measure. No threshold and no aggregation strategy recovers it.
- **No engine is within the limits.** All three exceed 1,000 MB, and 100 ms at the 95th percentile on this machine
  (where the earlier baseline also exceeds it). By the criterion, none is chosen.

## Quality

Percent; mean of the five languages. Harmless: words marked per 100.

| | names | names worst | addresses | addresses worst | harmless |
|---|---|---|---|---|---|
| Earlier measure (own code, probabilities added, 0.09) | 93.0 | it 91.0 | 87.8 | es 80.0 | 1.5 |
| Presidio, default `threshold: 0.3` | 86.7 | it 85.2 / en 85.2 | 76.9 | es 66.7 | 0.6 |
| Presidio, `threshold: 0.09` | 86.8 | it 85.2 / en 85.2 | 76.9 | es 66.7 | 0.6 |
| Presidio, `threshold: 0.5` | 85.0 | en 82.8 | 75.8 | es 65.8 | 0.6 |
| Authors' `redact.presidio_recognizer`, 0.3 | 86.7 | | 76.9 | | 0.6 |
| Presidio 0.3, spans not widened to whole words | 84.4 | | 75.7 | | 0.6 |

By language, default threshold (0.3):

| | it | en | fr | de | es |
|---|---|---|---|---|---|
| names, earlier | 91.0 | 94.6 | 91.5 | 93.7 | 94.3 |
| names, Presidio | 85.2 | 85.2 | 86.8 | 89.0 | 87.2 |
| addresses, earlier | 91.5 | 97.0 | 89.4 | 81.2 | 80.0 |
| addresses, Presidio | 82.4 | 87.6 | 69.1 | 78.8 | 66.7 |

As in the earlier measure, a value is found if all its letters and digits are covered by a span of either kind
(`PERSON`, or `STREET_ADDRESS` / `POSTCODE` / `LOCATION`), after widening each span to whole words.

### The setting behind each threshold

`threshold` of the recognizer (default 0.3; `score_thresholds` per type) filters the score of a span. With
`aggregation_strategy: simple` that score is the mean, over the tokens of the span, of the probability of the **top**
label. The earlier 0.09 is a threshold on the **sum** of the probabilities of all labels of a kind, token by token.
No setting of Presidio or of the `transformers` pipeline gives that: a token whose top label is `O` is dropped whatever
the rest says.

### The cause, isolated

Same full-precision weights, no Presidio (`diagnose.py`, `explain.py`):

| Tokens read as | t | names | addresses | harmless |
|---|---|---|---|---|
| probabilities of a kind added | 0.09 | 93.1 | 87.3 | 1.5 |
| probabilities of a kind added | 0.3 | 89.7 | 82.2 | 0.9 |
| top label only | 0.09 | 86.8 | 76.8 | 0.6 |
| top label only | 0.3 | 86.7 | 76.8 | 0.6 |

The first line reproduces the earlier figures (so neither the weights nor the corpus differ); the third reproduces
Presidio. Of 335 values the first finds and Presidio misses, 327 have a token with `O` as top label, 6 a token taken for
another type (`USERNAME`), 2 neither.

| Text | Value | What the model says of the missed token | Presidio returns |
|---|---|---|---|
| `lavoro in piazza del popolo 8 int. 7 ...` | address | `int`: O 0.64, address 0.35 | `piazza del popolo 8`, `7` |
| `home address: cobbler's yard, reading rg5 5nj` | address | `reading`: O 0.45, address 0.49 | `cobbler's yard`, `rg5 5nj` |
| `... depuis rue des Tanneurs, Perpignan` | address | `rue`: O 0.64, address 0.36 | `des Tanneurs`, `Perpignan` |
| `..., südring 84, celle` | address | `celle`: O 0.54, address 0.45 | `südring`, `84` |
| `se passa oskana dategli la busta` | name | three pieces: O 0.66-0.81, person 0.14-0.30 | nothing |
| `vous avez marie avec vous ?` | name | O 0.84, person 0.15 | nothing |
| `der Klempner, ein Herr Engel, ...` | name | `Engel`: O 0.80, person 0.20 | nothing |
| `member: stephen gonzalez` | name | `stephen`: `USERNAME` 0.50, person 0.41 | `USERNAME` stephen, `PERSON` gonzalez |

### Aggregation strategy, chosen on the `choose` halves (threshold 0.3)

| strategy | names | addresses | harmless |
|---|---|---|---|
| `simple` | 89.6 | 75.9 | 0.4 |
| `first` | 88.0 | 75.1 | 0.4 |
| `average` | 69.1 | 56.5 | 0.3 |
| `max` | 64.9 | 46.9 | 0.3 |

`first`, `average` and `max` warn `Tokenizer does not support real words, using fallback heuristic`.

### Two things the spans show

- They often start with the space before the word (`" piazza del popolo 8"`), and can cut a word (`cha` in `dcha`).
  Presidio does not trim or widen; the authors' `redact.py` trims spaces.
- At 0.3 the YAML run gives the same spans as filtering a run at threshold 0 (495 messages checked), which is how the
  other thresholds were read.

## Engines

One message at a time, 300 messages of 100 to 400 characters (those of `cost.py`), 2 threads, one process, median of
three interleaved runs. Ratios are to baseline 4 measured here (it gave 164 ms p95 in the earlier measure; 251-277
today).

| Engine | p50 ms | p95 ms | p95 runs | p95 / baseline | peak MB | names | addresses | harmless |
|---|---|---|---|---|---|---|---|---|
| 1. torch, full precision | 184 | 271 | 271, 285, 250 | 1.04 | 1,313 (up to 2,021) | 86.7 | 76.9 | 0.6 |
| 2. authors' 8-bit ONNX (641 MB) | 154 | 238 | 256, 238, 222 | 0.91 | 1,570 | 86.8 | 77.1 | 0.6 |
| 3. our 8-bit ONNX (307 MB) | 160 | 242 | 242, 204, 253 | 0.93 | 1,192 | 86.7 | 76.8 | 0.6 |
| 4. earlier baseline (`cost.py`, no Presidio) | 163 | 261 | 251, 277, 261 | 1 | 736 | (93.0) | (87.8) | (1.5) |

Quantization loses nothing measurable (2 and 3 are within 0.2 of 1).

**Verdict under the criterion.** 1: fails time and memory. 2: fails time and memory. 3: fails time and memory. None
is chosen. Time cannot be judged for the reference server from here; memory does not depend much on the machine.

### Five languages in the configuration

| Engine | as configured: models, peak MB | with `share_hook.py`: models, peak MB |
|---|---|---|
| 1. torch | 5, 3,509 | 1, 1,313 |
| 2. authors' ONNX | 5, 4,615 | 1, 1,570 |
| 3. our ONNX | 5, 2,881 | 1, 1,192 |

Configuring one language code and sending it for every text also gives one model, with no code, but then the language
of a request selects nothing.

### Where the memory goes (resident MB, cumulative)

| step | torch | authors' ONNX | our ONNX |
|---|---|---|---|
| Python | 13 | 13 | 13 |
| `import torch` | 249 | 249 | 249 |
| `import transformers` | 366 | 367 | 367 |
| `import presidio_analyzer` | 419 | 415 | 415 |
| a tokenizer alone (256,000 entries) | 736 | 732 | 732 |
| analyzer built | 833 | 1,465 | 1,162 |
| one message | 1,267 | 1,472 | 1,168 |
| more messages (torch: 9,900; ONNX: 990) (1) | 1,608 | 1,472 | 1,169 |
| every token id sent once | 2,021 | - | - |

(1) `memory.py` as kept sends 990 messages; the torch figure comes from a first form of it that sent all 9,900.

The full-precision weights are memory mapped: resident memory **grows with the variety of the text** (the embedding
table is paged in row by row). The 1,313 MB of the table above is what these 300 messages touch, not a ceiling.

The recognizer refuses to start without `torch`, also when the model runs on ONNX Runtime.

## Code of ours

| Engine | Python of ours | Where it hooks in |
|---|---|---|
| 1 | none: `conf/recognizer.yaml` | - |
| 2, 3 | `ort_hook.py`, 11 lines with imports | replaces `hf_pipeline` in the module of the recognizer, before the analyzer is built |
| one model for five languages | `share_hook.py`, 3 lines | `lru_cache` on the same `hf_pipeline` |

Configuration alone cannot load ONNX: the recognizer passes a folder name to `transformers.pipeline`. Both hooks rely on
a module-level name that is not a public API, and in the stock service need to be imported before it starts (trial D:
one gunicorn configuration file). `optimum`'s own pipeline with `session_options` fails (`cannot pickle SessionOptions`),
hence the model is loaded in the hook.

## The dependency trap

`optimum-onnx` 0.1.0 requires `transformers` below 4.58 and installing it downgrades 5.27.1 to 4.57.6. Under 4.57.6 the
**torch** model loads without any warning and answers differently (names 87.1, addresses 73.8; Spanish addresses 57.3
against 66.7): the model's `config.json` sets `rope_theta` 160000 for the sliding layers in a form that 4.57 ignores,
using 10000. The ONNX engines are not affected (the value is inside the graph). The version of `transformers` has to be
pinned and checked with a quality test.

## Not done, not verified

- Long texts: the corpus stops at 109 characters. The tokenizer chunker resolves to 8,190 tokens per part; chunking,
  and time and memory on long messages, were not exercised.
- Time on the reference server; the product image; Python 3.12; concurrent requests; the HTTP service around the
  analyzer (times are `AnalyzerEngine.analyze` in process).
- Memory of the ONNX engines on long messages; ONNX Runtime options that might lower it.
- A lighter stack (no torch, the `tokenizers` library alone) inside Presidio: it would need a recognizer of ours.
- The text says that no setting recovers the sum of probabilities: the four aggregation strategies were measured; the
  absence of any other setting is read from the source.

## Files and how to run

| File | What it does |
|---|---|
| `conf/recognizer.yaml`, `conf/recognizer-5-languages.yaml` | the whole configuration of Presidio |
| `analyze.py` | runs the analyzer (or the authors' recognizer) over the corpus |
| `report.py` | the quality tables |
| `diagnose.py`, `explain.py` | token probabilities without Presidio; the cause of the difference |
| `ort_hook.py`, `share_hook.py` | ONNX instead of torch; one model for all languages |
| `messages.py`, `latency.py`, `memory.py` | time, peak memory, memory by step |

```sh
# from this folder. MODEL: the downloaded model (with onnx/model_quantized.onnx); OURS: folder with our model.onnx;
# MODEL_REPO: folder with the redact.py of the model's repository
A=$PWD; W=/tmp/a; mkdir -p $W/models $W/multi/m/horizon-base
uv venv $W/vd && uv pip install --torch-backend=cpu --python $W/vd/bin/python presidio-analyzer==2.2.366 torch transformers==5.27.1
uv venv $W/va && uv pip install --torch-backend=cpu --python $W/va/bin/python presidio-analyzer==2.2.366 torch optimum-onnx==0.1.0 onnxruntime==1.32.0
uv venv $W/vb && uv pip install --python $W/vb/bin/python numpy onnxruntime==1.32.0 tokenizers==0.23.3
cd $W/models; ln -s $MODEL pii-redactor-base
for k in authors-onnx ours-onnx; do mkdir $k
  for f in config.json tokenizer.json tokenizer_config.json special_tokens_map.json; do ln -s $MODEL/$f $k/$f; done; done
ln -s $MODEL/onnx/model_quantized.onnx authors-onnx/model.onnx; ln -s $OURS/model.onnx ours-onnx/model.onnx
cp $OURS/{model.onnx,config.json,tokenizer.json} $W/multi/m/horizon-base/
export HF_HUB_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1 OMP_NUM_THREADS=2

# quality (threshold 0 keeps every span; report.py applies the threshold)
sed 's/threshold: 0.3 .*/threshold: 0.0/' $A/conf/recognizer.yaml > $W/torch.yaml
$W/vd/bin/python $A/analyze.py $W/torch.yaml $W/torch.jsonl measure
for k in authors-onnx ours-onnx; do sed "s/model_name: pii-redactor-base/model_name: $k/" $W/torch.yaml > $W/$k.yaml
  $W/va/bin/python $A/analyze.py $W/$k.yaml $W/$k.jsonl measure --ort; done
$W/vd/bin/python $A/analyze.py - $W/authors.jsonl measure --authors $MODEL_REPO/redact.py
$W/va/bin/python $A/report.py torch=$W/torch.jsonl authors-onnx=$W/authors-onnx.jsonl ours-onnx=$W/ours-onnx.jsonl redact=$W/authors.jsonl
# choosing the strategy: the same with --half choose, after replacing aggregation_strategy and running `choose`
$W/vd/bin/python $A/diagnose.py $W/diagnose.jsonl
$W/va/bin/python $A/explain.py $W/diagnose.jsonl $W/torch.jsonl

# time and memory, alone on the machine
$W/va/bin/python $A/messages.py $W/messages.json
MULTI=$W/multi $W/vb/bin/python $A/../../languages/cost.py horizon-base
$W/vd/bin/python $A/latency.py $A/conf/recognizer.yaml $W/messages.json
for k in authors-onnx ours-onnx; do sed "s/model_name: pii-redactor-base/model_name: $k/" $A/conf/recognizer.yaml > $W/$k-lat.yaml
  $W/va/bin/python $A/latency.py $W/$k-lat.yaml $W/messages.json --ort; done
# five languages: conf/recognizer-5-languages.yaml in the same way, without and with --share
$W/vd/bin/python $A/memory.py $A/conf/recognizer.yaml
$W/va/bin/python $A/memory.py $W/ours-onnx-lat.yaml --ort
```
