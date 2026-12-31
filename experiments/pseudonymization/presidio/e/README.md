# Trial E: Presidio with spaCy's own models

Run on 2026-12-29: `presidio-analyzer` 2.2.366, spaCy 3.8.21, thinc 10.0.0, numpy 2.4.6, Python 3.13, the
`*_core_news_lg` / `en_core_web_lg` and `_sm` models 3.8.0, on a shared 4-core virtual machine.

Question: an earlier prototype used Presidio with spaCy's large models for names and addresses and its quality was
poor. Was the spaCy model the cause? Criterion, fixed before the run: **spaCy more than three points below our model
on names means the cause was the model.**

Same texts (`../../languages`, `measure` halves) and same counting (`../../languages/score.py`, through
`../a/report.py`) as trial A.

## Verdict

**The cause was the model**, against both reference rows. Stock Presidio with the large spaCy models finds 72.8% of
names: 20.2 points below our model with our decoding (93.0) and 13.9 below our model in Presidio's stock recognizer
(86.7). The small models find 59.5%. On addresses the large models find 7.5% whole.

The verdict holds on text in its normal case only (85.4 against 98.3 and 96.2) and counting any overlap (75.7 against
94.8 and 89.8).

What it does not show: the earlier prototype's own texts and configuration were not available, so this measures
"stock Presidio + spaCy on our texts", not that prototype.

## Set-up

- `SpacyNlpEngine` with the configuration shipped in the package (`conf/default.yaml`), only the model list changed
  (`engine.py`). Each text goes to the model of its language.
- Default recognizers of the language, `analyze(..., entities=["PERSON", "LOCATION"])`. Of the defaults, only
  `SpacyRecognizer` serves these two, in all five languages. No stock entity of this set-up is a street address:
  spaCy has no such label, only `LOC`, `GPE` and (English) `FAC`, all mapped to `LOCATION`. No postcode entity either.
- `PERSON` counts as a name, `LOCATION` as an address. As in the scorer, a value is found if all its letters and
  digits are covered by a span of either kind, after widening to whole words. spaCy spans score 0.85; the threshold
  applied is 0.3.
- Nothing was tuned; no variant of the configuration was tried.

## Quality

Percent. "ours" = our model with our decoding (the predictions of `../../languages/run.py`, `horizon-base`);
"ours-presidio" = trial A, torch, threshold 0.3. Both rows were recomputed here and give the published figures.

| names | it | en | fr | de | es | mean | worst |
|---|---|---|---|---|---|---|---|
| ours | 91.0 | 94.6 | 91.5 | 93.7 | 94.3 | 93.0 | it 91.0 |
| ours-presidio | 85.2 | 85.2 | 86.8 | 89.0 | 87.2 | 86.7 | it 85.2 |
| spaCy large | 70.4 | 78.6 | 70.5 | 71.5 | 73.0 | 72.8 | it 70.4 |
| spaCy small | 58.0 | 55.0 | 63.2 | 62.4 | 59.1 | 59.5 | en 55.0 |

| addresses (whole) | it | en | fr | de | es | mean | worst |
|---|---|---|---|---|---|---|---|
| ours | 91.5 | 97.0 | 89.4 | 81.2 | 80.0 | 87.8 | es 80.0 |
| ours-presidio | 82.4 | 87.6 | 69.1 | 78.8 | 66.7 | 76.9 | es 66.7 |
| spaCy large | 10.9 | 3.9 | 3.6 | 7.3 | 11.5 | 7.5 | fr 3.6 |
| spaCy small | 8.8 | 0.9 | 2.7 | 7.3 | 8.2 | 5.6 | en 0.9 |

| harmless words marked per 100 | it | en | fr | de | es | all |
|---|---|---|---|---|---|---|
| ours | 1.7 | 1.5 | 0.9 | 1.6 | 1.6 | 1.5 |
| ours-presidio | 0.5 | 0.7 | 0.6 | 0.7 | 0.6 | 0.6 |
| spaCy large | 1.8 | 0.8 | 1.6 | 4.1 | 2.1 | 2.0 |
| spaCy small | 1.9 | 0.6 | 1.1 | 6.1 | 2.6 | 2.4 |

"Right kind" (found, and as the right type), mean: names 89.3 / 84.4 / 66.3 / 50.2; addresses 87.2 / 76.9 / 6.4 / 4.4.

### Whole, in part, not at all

Percent, mean of five languages. "Whole" is the scorer's rule. **"Any overlap" is a looser count**: at least one letter
or digit of the value covered.

| | names whole | part | none | any overlap (looser) | addresses whole | part | none | any overlap (looser) |
|---|---|---|---|---|---|---|---|---|
| ours | 93.0 | 1.8 | 5.2 | 94.8 | 87.8 | 12.1 | 0.1 | 99.9 |
| ours-presidio | 86.7 | 3.1 | 10.2 | 89.8 | 76.9 | 22.9 | 0.2 | 99.8 |
| spaCy large | 72.8 | 2.9 | 24.3 | 75.7 | 7.5 | 76.8 | 15.7 | 84.3 |
| spaCy small | 59.5 | 3.6 | 36.9 | 63.1 | 5.6 | 66.7 | 27.8 | 72.2 |

Counts of addresses whole/part/none (of 1,650): ours 1449/200/1; spaCy large 123/1268/259; small 92/1100/458.
A part is typically the town or the bare street name; house number and postcode stay in clear.

### By the case of the text (five languages pooled)

| found | as written | lower case | upper case |
|---|---|---|---|
| names, ours | 98.3 | 85.6 | 90.9 |
| names, ours-presidio | 96.2 | 74.8 | 68.7 |
| names, spaCy large | 85.4 | 59.1 | 28.3 |
| names, spaCy small | 80.1 | 35.1 | 8.1 |

### Diagnostic, not a result: any spaCy label

`any_label.py` counts a value covered by an entity of any label, including the `ORG` and `MISC` that the stock
configuration drops: names 80.8 (large), 68.3 (small); addresses 12.3 and 9.4. So about 8 of the large model's missed
points are names it sees as something else; 19 names in 100 it does not cover whole under any label.

## Examples

`_` marks what was not covered. From `compare.py --examples`.

Found whole by ours, missed or cut by spaCy large (554 names, 1,331 addresses in all):

| lang | text | value | spaCy covers |
|---|---|---|---|
| it | se passa oskana dategli la busta | oskana | nothing |
| it | al corso partecipano daniele e anisa | daniele | nothing |
| it | AGGIUNGETE CLAUDIA ALLA LISTA PER IL PRANZO | CLAUDIA | nothing |
| en | two sign-ups: potter sarah and jen | potter sarah | `sarah` |
| fr | vous avez enregistré le paiement pour Ambre Pichon ? | Ambre Pichon | nothing |
| de | Sehr geehrter Herr Dr. Möller, anbei meine Werte | Möller | nothing |
| es | el señor amrani me prometió las cuentas | amrani | nothing |
| es | ey Máximo ¿me cubres el domingo? | Máximo | nothing |
| it | abbiamo traslocato in via antonio gramsci 22 int. 7, venezia | via antonio gramsci 22 int. 7, venezia | `antonio gramsci`, `venezia` |
| en | just send it over to 14 grange road | 14 grange road | nothing |
| fr | les courses sont à monter au troisième, 30 chemin de la source, 25000 | 30 chemin de la source, 25000 | nothing |
| de | Dach undicht im Haus Lange Reihe 36c 06195 Halle (Saale) | Lange Reihe 36c 06195 Halle (Saale) | nothing |
| es | junta de vecinos a las 19 en Urbanización El Mirador 169, portal 3, 1º A León | the whole address | `Urbanización El Mirador 169`, `León` |

The reverse, found whole by spaCy large and not by ours (43 names, 5 addresses in all):

| lang | text | value | ours covers |
|---|---|---|---|
| it | il rider ha chiesto di un certo Pane | Pane | nothing |
| it | le analisi di ferretti betta sono pronte? | ferretti betta | nothing |
| en | the plumber, a mr whitehead, didn't show | whitehead | nothing |
| en | holmes violet present | holmes violet | `holmes` |
| fr | Désiré désolé, j'arrive dans dix minutes | Désiré | nothing |
| de | richtet horst aus, nicht zu warten | horst | nothing |
| es | los rivas de arriba han dejado las bicis en el rellano | rivas | nothing |
| es | os reenvío el dni de estrella pascual | estrella pascual | nothing |
| fr | sur la porte il y a Pichon, rue de l'Église, Metz | rue de l'Église, Metz | all but `rue` |
| de | seit zwei stunden kein wasser, talstraße, celle | talstraße, celle | `talstraße` |

## Cost

In-process `AnalyzerEngine.analyze`, one message at a time, the 300 messages of trial A (`../a/messages.py`, mean 277
characters, mostly Italian and English, fed to every model alike), 2 threads, median of three runs.

| set-up | p50 ms | p95 ms | peak RSS MB | load s |
|---|---|---|---|---|
| large, one language (it / en / fr / de / es) | 9 / 10 / 12 / 10 / 9 | 13 / 14 / 19 / 14 / 13 | 929 / 773 / 1,059 / 1,001 / 932 | 2-4 |
| large, five languages | 10 | 13 | 4,067 | 10 |
| small, one language (it / en / fr / de / es) | 9 / 10 / 11 / 11 / 9 | 13 / 14 / 19 / 15 / 12 | 185 / 176 / 327 / 279 / 184 | 1-3 |
| small, five languages | 9 | 12 | 556 | 5 |

For scale, trial A on the same machine at another time: torch 184 / 271 ms and 1,313 MB (one model for five languages).

## Not done, not verified

- The earlier prototype itself: its model versions, configuration and texts.
- The `md` and transformer (`trf`) spaCy models; any tuning, context words, extra or custom recognizers (in
  particular, stock Presidio has no street-address recognizer to add).
- Long texts, concurrent requests, the HTTP service, the reference server.
- The texts are the synthetic ones of `../../languages`, built for this project, with a share in all lower or all
  upper case; figures on real traffic may differ.
- Examples were picked from a systematic sample of each list, not drawn at random.

## Files and how to run

| File | What it does |
|---|---|
| `engine.py` | the stock analyzer for a language and a size |
| `analyze.py` | runs it over the corpus |
| `compare.py` | the tables and the example lists |
| `any_label.py` | the diagnostic on dropped labels |
| `latency.py` | time and peak memory |

```sh
# from this folder; W holds venvs and outputs
W=/tmp/presidio-e; mkdir -p $W; export PYTHONDONTWRITEBYTECODE=1
python3.13 -m venv $W/ve && $W/ve/bin/pip --no-cache-dir install presidio-analyzer==2.2.366 spacy==3.8.21
for m in it_core_news en_core_web fr_core_news de_core_news es_core_news; do for s in lg sm; do
  $W/ve/bin/python -m spacy download ${m}_$s --no-cache-dir; done; done      # about 3 GB
for s in lg sm; do $W/ve/bin/python analyze.py $s $W/$s.jsonl; $W/ve/bin/python any_label.py $s; done
# compare.py needs what ../../languages/run.py imports (numpy, onnxruntime, tokenizers: the venv vb of ../a)
# OURS: predictions/horizon-base.jsonl of ../../languages/run.py; A: the torch.jsonl of ../a/analyze.py
$VB/bin/python compare.py lg=$W/lg.jsonl sm=$W/sm.jsonl --ours $OURS --trial-a $A --examples ours:lg --examples lg:ours
# cost, alone on the machine; messages.json from ../a/messages.py
for s in lg sm; do for l in it en fr de es "it en fr de es"; do $W/ve/bin/python latency.py $s $W/messages.json $l; done; done
```
