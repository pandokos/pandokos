# Models for person names and postal addresses in five languages

Which model finds names and addresses on CPU in Italian, English, French, German and Spanish, and whether one
multilingual model with the Italian rules and lists can take the place of the Italian model of v0.7. The criterion
is section 12 of the earlier draft of the design, `planning/proposals/recognition-boundary-high-level-design.md` in the history of the repository.

## Files

| File | What it does |
|---|---|
| `corpus/<language>-{choose,measure}.jsonl` | invented chat messages: one half to choose thresholds, one only to measure |
| `build.py`, `material_<language>.py` | build the corpus (standard library only); `test_build.py` |
| `run.py KEY` | token probabilities of a model on the corpus; the table of the models and their labels |
| `quantize.py in out` | 8 bits as in `../shrink.py`, without the pruning of the vocabulary |
| `score.py` | thresholds, variants and tables; `test_score.py` |
| `cost.py KEY` | time and peak memory of one model in a process of its own |
| `crossed.py LANG` | the Italian rules on texts of another language |
| `italian.py` | a model with `../rules.py` and the lists of the product, on the Italian sets |

## Models

All from `huggingface.co`. "Ours" is 8 bits made with `quantize.py` from the 32-bit file.

| Key | Model | Revision | File used |
|---|---|---|---|
| nym-base | `Wismut/nym-pii-multilingual` | `0ed0242d67a30ca6a83e5f118506ff1e1daf83ca` | `model.onnx`, ours; `tokenizer.json` |
| nym-small | `Wismut/nym-pii-multilingual-small` | `4348999cd3c2e20c49615e9af7c6bbb45b64cd85` | `int8/model_int8.onnx`, `int8/tokenizer.json` |
| mozilla | `Mozilla/smart-pii-redactor-v1-onnx` | `5febfa13dbaa8771072af90914fee0de8bbcf6b7` | `onnx/model_quantized.onnx` |
| horizon-small | `Horizon-Labs/pii-redactor-small` | `d68e6d89698de9bd91c1dadc49d16479024b7213` | `onnx/model_quantized.onnx` |
| horizon-base | `Horizon-Labs/pii-redactor-base` | `7f191a76e1365a9a54df1b617339835ff7e382d2` | `onnx/model.onnx`, ours |
| newmean | `newmean-ai/pii-large` | `1434be9ffb6f789468acdfedde9faedaae6f297e` | `onnx/model_q4.onnx` |
| bardsai | `bardsai/eu-pii-anonimization-multilang` | `ce15d8ff8bf2161ab0c04f3346ff951f5dae72d4` | `onnx/model_quantized.onnx` |
| solstrel | `Solstrel-Labs/solstrel-pii-redactor-eu-pro` | `d328063c6b4b79c743803d44659106ebc6551bc9` | `onnx/model_quantized.onnx` |
| rizzo-full | `rizzoaiacademy/rizzo-pii-0.3B` | `c21b36ac2784f837737a408be9f5273ea48847e4` | `onnx/model.onnx`, ours, whole vocabulary |
| rizzo-it | the model of the product (`recognizer/model.lock`) | digest `e011d469...` | the same with the vocabulary cut to Italian |

The labels of each model and how they are summed into person, street and place are in `run.py`.

## How to run

Needs `numpy`, `onnxruntime` 1.32 and `tokenizers` 0.23; `quantize.py` also `onnx` and `onnx-ir`. `MULTI` is a folder
outside the repository with `m/<key>/{config.json,model.onnx,tokenizer.json}`; `RIZZO_IT` is the folder of the
model of the product; `PRODUCT_LISTS` is `internal/modules/pseudonymization/names/data`.

```sh
export MULTI=/some/folder RIZZO_IT=/some/model
python3 quantize.py $MULTI/m/nym-base/fp32/model.onnx $MULTI/m/nym-base/model.onnx
python3 run.py nym-base                       # once for each key
python3 cost.py nym-base                      # once for each key, alone on the machine
LISTS=/some/lists PRODUCT_LISTS=/the/product/lists python3 score.py > results.md
python3 italian.py read rizzo-it              # also horizon-base and rizzo-full
python3 italian.py
python3 -m pytest test_build.py test_score.py
```

`LISTS` wants a folder with `first.txt`, `last.txt`, `towns.txt` and `vocab.txt`; without it the Italian table of
`score.py` is left out.

## Limits

- The corpus is invented and one author wrote it; its share of hard cases is not that of real traffic. The figures
  compare models and do not predict the coverage of an installation.
- `holdout.jsonl` and `final.jsonl` are invented too, and the rules and lists were made inside the same project.
- Times come from a shared 4-core virtual machine and vary by about 50% between runs.
- The longest text of the five-language corpus is 109 characters, so the division of long texts was not exercised.
- A model at a threshold chosen on `choose` can mark more than 1% on `measure`: the tables say how much.

## Results: five languages, `measure` halves

Percent; in brackets the 95% Wilson interval. `pooled` is over the entities of the five languages together. For rizzo-it only Italian exists.

### Summary at the calibrated threshold

| model | variant | t | names it | names en | names fr | names de | names es | names mean | names worst | right kind | addr mean | addr worst | addr right kind | marked by mistake | city rows marked | file MB | peak MB | p50/p95 ms |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| nym-base | A+P | 0.27 | 73.6 [69.6-77.3] | 77.8 [74.0-81.2] | 79.3 [75.6-82.6] | 79.5 [75.8-82.8] | 75.6 [71.7-79.1] | 77.2 (pooled 77.2 [75.5-78.8]) | it 73.6 [69.6-77.3] | 75.2 | 86.2 | de 77.3 [72.5-81.5] | 86.1 | 1.5 [1.4-1.6] | 81.0 [72.2-87.5] | 307 | 736 | 114.0/201.5 |
| nym-small | A+P | 0.29 | 65.8 [61.5-69.8] | 66.2 [61.9-70.2] | 68.1 [63.9-72.0] | 68.3 [64.1-72.2] | 66.9 [62.7-70.9] | 67.1 (pooled 67.1 [65.2-68.9]) | it 65.8 [61.5-69.8] | 65.2 | 71.0 | es 69.7 [64.5-74.4] | 70.7 | 1.2 [1.1-1.4] | 70.0 [60.4-78.1] | 132 | 399 | 36.8/65.1 |
| mozilla | A+P | 0.52 | 86.6 [83.3-89.3] | 87.0 [83.8-89.7] | 82.9 [79.4-85.9] | 83.1 [79.6-86.1] | 82.7 [79.1-85.7] | 84.4 (pooled 84.4 [83.0-85.8]) | es 82.7 [79.1-85.7] | 81.3 | 48.7 | fr 39.1 [34.0-44.5] | 48.0 | 1.3 [1.2-1.5] | 94.0 [87.5-97.2] | 19 | 110 | 22.1/34.2 |
| horizon-small | A | 0.12 | 82.0 [78.4-85.1] | 83.8 [80.3-86.8] | 83.7 [80.2-86.6] | 83.1 [79.6-86.1] | 81.7 [78.1-84.8] | 82.8 (pooled 82.8 [81.3-84.3]) | es 81.7 [78.1-84.8] | 81.3 | 22.4 | es 14.8 [11.4-19.1] | 22.4 | 1.2 [1.1-1.3] | 0.0 [0.0-3.7] | 256 | 548 | 49.9/75.5 |
| horizon-base | A+P | 0.09 | 91.0 [88.2-93.2] | 94.6 [92.3-96.3] | 91.5 [88.8-93.7] | 93.7 [91.2-95.5] | 94.3 [91.9-96.0] | 93.0 (pooled 93.0 [92.0-94.0]) | it 91.0 [88.2-93.2] | 89.3 | 87.8 | es 80.0 [75.4-84.0] | 87.2 | 1.5 [1.3-1.6] | 97.0 [91.5-99.0] | 307 | 736 | 108.9/163.7 |
| newmean | A | 0.95 | 51.4 [47.0-55.8] | 54.8 [50.4-59.1] | 57.3 [52.9-61.5] | 60.8 [56.5-65.0] | 55.3 [51.0-59.6] | 55.9 (pooled 55.9 [54.0-57.9]) | it 51.4 [47.0-55.8] | 55.5 | 61.9 | de 54.2 [48.8-59.5] | 61.5 | 1.2 [1.1-1.3] | 2.0 [0.6-7.0] | 20 | 126 | 14.0/22.6 |
| bardsai | A | 0.02 | 61.2 [56.9-65.4] | 63.6 [59.3-67.7] | 62.8 [58.5-66.9] | 66.7 [62.5-70.7] | 60.4 [56.1-64.6] | 63.0 (pooled 63.0 [61.1-64.8]) | es 60.4 [56.1-64.6] | 62.6 | 3.0 | en 0.6 [0.2-2.2] | 2.3 | 1.0 [0.9-1.2] | 5.0 [2.2-11.2] | 266 | 792 | 21.0/27.1 |
| solstrel | A+P | 0.46 | 50.6 [46.2-55.0] | 60.2 [55.8-64.4] | 54.3 [50.0-58.6] | 46.5 [42.2-50.8] | 48.0 [43.7-52.4] | 51.9 (pooled 51.9 [50.0-53.8]) | de 46.5 [42.2-50.8] | 51.9 | 38.4 | es 28.8 [24.2-33.9] | 35.5 | 1.0 [0.8-1.1] | 32.0 [23.7-41.7] | 83 | 207 | 62.8/93.9 |
| rizzo-full | A+P | 0.22 | 90.8 [87.9-93.0] | 95.6 [93.4-97.1] | 94.3 [91.9-96.0] | 93.1 [90.6-95.0] | 93.9 [91.5-95.7] | 93.5 (pooled 93.5 [92.5-94.4]) | it 90.8 [87.9-93.0] | 89.1 | 74.0 | en 45.2 [39.9-50.5] | 73.9 | 1.5 [1.4-1.7] | 97.0 [91.5-99.0] | 307 | 736 | 103.2/158.0 |
| rizzo-it | A+P | 0.20 | 90.8 [87.9-93.0] | - | - | - | - | - | it 90.8 [87.9-93.0] | 88.8 | 87.6 | it 87.6 [83.6-90.7] | 87.3 | 1.5 [1.2-1.9] | 100.0 [83.9-100.0] | 163 | 354 | 113.4/172.4 |

### Summary at threshold 0.5 (same variant)

| model | variant | t | names it | names en | names fr | names de | names es | names mean | names worst | right kind | addr mean | addr worst | addr right kind | marked by mistake | city rows marked | file MB | peak MB | p50/p95 ms |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| nym-base | A+P | 0.50 | 68.2 [64.0-72.1] | 72.4 [68.3-76.1] | 73.6 [69.6-77.3] | 75.2 [71.3-78.8] | 72.6 [68.6-76.3] | 72.4 (pooled 72.4 [70.6-74.1]) | it 68.2 [64.0-72.1] | 70.9 | 82.7 | de 73.9 [68.9-78.4] | 82.5 | 0.9 [0.8-1.1] | 79.0 [70.0-85.8] | 307 | 736 | 114.0/201.5 |
| nym-small | A+P | 0.50 | 61.0 [56.7-65.2] | 62.2 [57.9-66.3] | 64.6 [60.3-68.6] | 63.0 [58.7-67.1] | 63.8 [59.5-67.8] | 62.9 (pooled 62.9 [61.0-64.8]) | it 61.0 [56.7-65.2] | 61.5 | 66.6 | es 62.1 [56.8-67.2] | 66.5 | 0.8 [0.7-0.9] | 67.0 [57.3-75.4] | 132 | 399 | 36.8/65.1 |
| mozilla | A+P | 0.50 | 87.0 [83.8-89.7] | 87.6 [84.4-90.2] | 83.1 [79.6-86.1] | 83.1 [79.6-86.1] | 83.5 [80.0-86.4] | 84.8 (pooled 84.8 [83.4-86.2]) | fr 83.1 [79.6-86.1] | 81.5 | 49.6 | fr 40.6 [35.4-46.0] | 48.8 | 1.4 [1.3-1.5] | 94.0 [87.5-97.2] | 19 | 110 | 22.1/34.2 |
| horizon-small | A | 0.50 | 69.8 [65.6-73.7] | 67.8 [63.6-71.7] | 71.9 [67.8-75.6] | 66.1 [61.9-70.1] | 69.5 [65.4-73.3] | 69.0 (pooled 69.0 [67.2-70.8]) | de 66.1 [61.9-70.1] | 68.4 | 17.5 | es 9.7 [7.0-13.4] | 17.5 | 0.5 [0.4-0.6] | 0.0 [0.0-3.7] | 256 | 548 | 49.9/75.5 |
| horizon-base | A+P | 0.50 | 84.2 [80.7-87.1] | 83.2 [79.7-86.2] | 86.0 [82.7-88.8] | 87.2 [84.0-89.8] | 87.4 [84.2-90.0] | 85.6 (pooled 85.6 [84.2-86.9]) | en 83.2 [79.7-86.2] | 83.4 | 77.6 | es 67.3 [62.0-72.1] | 77.6 | 0.6 [0.5-0.7] | 93.0 [86.3-96.6] | 307 | 736 | 108.9/163.7 |
| newmean | A | 0.50 | 61.2 [56.9-65.4] | 65.8 [61.5-69.8] | 67.9 [63.7-71.8] | 69.9 [65.8-73.7] | 64.2 [59.9-68.2] | 65.8 (pooled 65.8 [63.9-67.6]) | it 61.2 [56.9-65.4] | 64.8 | 70.5 | de 60.6 [55.2-65.7] | 69.5 | 2.4 [2.2-2.5] | 4.0 [1.6-9.8] | 20 | 126 | 14.0/22.6 |
| bardsai | A | 0.50 | 50.4 [46.0-54.8] | 54.0 [49.6-58.3] | 50.4 [46.1-54.7] | 56.7 [52.3-60.9] | 52.8 [48.4-57.1] | 52.8 (pooled 52.9 [50.9-54.8]) | fr 50.4 [46.1-54.7] | 52.8 | 0.3 | it 0.0 [0.0-1.2] | 0.2 | 0.3 [0.3-0.4] | 0.0 [0.0-3.7] | 266 | 792 | 21.0/27.1 |
| solstrel | A+P | 0.50 | 50.6 [46.2-55.0] | 59.6 [55.2-63.8] | 54.1 [49.8-58.4] | 46.3 [42.0-50.6] | 48.0 [43.7-52.4] | 51.7 (pooled 51.7 [49.8-53.6]) | de 46.3 [42.0-50.6] | 51.7 | 37.4 | es 27.3 [22.7-32.3] | 34.8 | 0.9 [0.8-1.0] | 31.0 [22.8-40.6] | 83 | 207 | 62.8/93.9 |
| rizzo-full | A+P | 0.50 | 83.8 [80.3-86.8] | 91.4 [88.6-93.6] | 88.2 [85.1-90.7] | 87.4 [84.2-90.0] | 88.8 [85.7-91.2] | 87.9 (pooled 87.9 [86.6-89.1]) | it 83.8 [80.3-86.8] | 84.8 | 68.4 | en 41.5 [36.3-46.9] | 68.3 | 1.0 [0.9-1.1] | 94.0 [87.5-97.2] | 307 | 736 | 103.2/158.0 |
| rizzo-it | A+P | 0.50 | 83.6 [80.1-86.6] | - | - | - | - | - | it 83.6 [80.1-86.6] | 82.4 | 86.7 | it 86.7 [82.6-89.9] | 86.4 | 0.8 [0.6-1.1] | 90.0 [69.9-97.2] | 163 | 354 | 113.4/172.4 |

### Calibration and variant, on `choose`

| model | variant | t | names mean | addr mean | marked by mistake | chosen |
|---|---|---|---|---|---|---|
| nym-base | A | 0.24 | 78.7 | 19.4 | 1.0 |  |
| nym-base | A+P | 0.27 | 78.3 | 83.8 | 1.0 | * |
| nym-base | A sum | 0.25 | 78.7 | 19.4 | 1.0 |  |
| nym-base | A+P sum | 0.29 | 78.3 | 83.6 | 1.0 |  |
| nym-small | A | 0.25 | 68.5 | 17.7 | 1.0 |  |
| nym-small | A+P | 0.29 | 68.5 | 71.6 | 1.0 | * |
| nym-small | A sum | 0.25 | 68.6 | 17.8 | 1.0 |  |
| nym-small | A+P sum | 0.3 | 68.6 | 71.5 | 1.0 |  |
| mozilla | A | 0.43 | 85.2 | 14.9 | 1.0 |  |
| mozilla | A+P | 0.52 | 85.4 | 47.8 | 1.0 | * |
| mozilla | A sum | 0.43 | 85.2 | 15.2 | 1.0 |  |
| mozilla | A+P sum | 0.56 | 86.1 | 47.0 | 1.0 |  |
| horizon-small | A | 0.12 | 84.6 | 23.6 | 1.0 | * |
| horizon-small | A+P | 0.19 | 82.2 | 73.9 | 1.0 |  |
| horizon-small | A sum | 0.12 | 85.1 | 23.8 | 1.0 |  |
| horizon-small | A+P sum | 0.21 | 82.3 | 73.2 | 1.0 |  |
| horizon-base | A | 0.08 | 94.4 | 27.3 | 0.9 |  |
| horizon-base | A+P | 0.09 | 94.8 | 83.2 | 1.0 | * |
| horizon-base | A sum | 0.08 | 94.7 | 27.4 | 1.0 |  |
| horizon-base | A+P sum | 0.1 | 95.1 | 83.2 | 1.0 |  |
| newmean | A | 0.95 | 61.9 | 62.7 | 1.0 | * |
| newmean | A+P | 0.95 | 61.9 | 62.7 | 1.0 |  |
| newmean | A sum | 0.96 | 61.6 | 62.0 | 1.0 |  |
| newmean | A+P sum | 0.96 | 61.6 | 62.0 | 1.0 |  |
| bardsai | A | 0.02 | 65.1 | 3.1 | 0.9 | * |
| bardsai | A+P | 0.1 | 63.0 | 71.0 | 1.0 |  |
| bardsai | A sum | 0.02 | 65.2 | 3.2 | 0.9 |  |
| bardsai | A+P sum | 0.1 | 63.0 | 71.2 | 1.0 |  |
| solstrel | A | 0.45 | 51.3 | 29.5 | 1.0 |  |
| solstrel | A+P | 0.46 | 51.2 | 40.9 | 1.0 | * |
| solstrel | A sum | 0.45 | 51.3 | 31.3 | 1.0 |  |
| solstrel | A+P sum | 0.47 | 51.1 | 41.6 | 1.0 |  |
| rizzo-full | A | 0.16 | 94.8 | 19.2 | 1.0 |  |
| rizzo-full | A+P | 0.22 | 96.0 | 75.0 | 1.0 | * |
| rizzo-full | A sum | 0.17 | 94.9 | 19.2 | 1.0 |  |
| rizzo-full | A+P sum | 0.24 | 96.1 | 74.8 | 1.0 |  |
| rizzo-it | A | 0.16 | 95.5 | 19.1 | 1.0 |  |
| rizzo-it | A+P | 0.2 | 95.7 | 88.2 | 1.0 | * |
| rizzo-it | A sum | 0.17 | 95.3 | 19.1 | 1.0 |  |
| rizzo-it | A+P sum | 0.26 | 95.7 | 87.9 | 0.9 |  |

### Both variants and their sums on `measure`, each at its own calibrated threshold

| model | variant | t | names mean | addr mean | marked by mistake |
|---|---|---|---|---|---|
| nym-base | A | 0.24 | 77.3 | 20.6 | 1.5 |
| nym-base | A+P | 0.27 | 77.2 | 86.2 | 1.5 |
| nym-base | A sum | 0.25 | 77.2 | 20.6 | 1.5 |
| nym-base | A+P sum | 0.29 | 77.0 | 86.0 | 1.5 |
| nym-small | A | 0.25 | 67.5 | 17.8 | 1.2 |
| nym-small | A+P | 0.29 | 67.1 | 71.0 | 1.2 |
| nym-small | A sum | 0.25 | 67.8 | 17.8 | 1.3 |
| nym-small | A+P sum | 0.3 | 67.3 | 70.9 | 1.3 |
| mozilla | A | 0.43 | 83.7 | 13.9 | 1.4 |
| mozilla | A+P | 0.52 | 84.4 | 48.7 | 1.3 |
| mozilla | A sum | 0.43 | 83.7 | 14.3 | 1.4 |
| mozilla | A+P sum | 0.56 | 84.9 | 47.9 | 1.3 |
| horizon-small | A | 0.12 | 82.8 | 22.4 | 1.2 |
| horizon-small | A+P | 0.19 | 80.9 | 72.7 | 1.2 |
| horizon-small | A sum | 0.12 | 83.3 | 22.5 | 1.3 |
| horizon-small | A+P sum | 0.21 | 81.1 | 72.1 | 1.2 |
| horizon-base | A | 0.08 | 92.3 | 29.2 | 1.4 |
| horizon-base | A+P | 0.09 | 93.0 | 87.8 | 1.5 |
| horizon-base | A sum | 0.08 | 92.5 | 29.6 | 1.5 |
| horizon-base | A+P sum | 0.1 | 93.0 | 87.8 | 1.5 |
| newmean | A | 0.95 | 55.9 | 61.9 | 1.2 |
| newmean | A+P | 0.95 | 55.9 | 61.9 | 1.2 |
| newmean | A sum | 0.96 | 55.5 | 61.5 | 1.1 |
| newmean | A+P sum | 0.96 | 55.5 | 61.5 | 1.1 |
| bardsai | A | 0.02 | 63.0 | 3.0 | 1.0 |
| bardsai | A+P | 0.1 | 61.9 | 69.1 | 1.1 |
| bardsai | A sum | 0.02 | 63.0 | 3.0 | 1.0 |
| bardsai | A+P sum | 0.1 | 62.2 | 69.3 | 1.2 |
| solstrel | A | 0.45 | 52.0 | 27.6 | 1.0 |
| solstrel | A+P | 0.46 | 51.9 | 38.4 | 1.0 |
| solstrel | A sum | 0.45 | 52.0 | 28.5 | 1.0 |
| solstrel | A+P sum | 0.47 | 52.0 | 39.0 | 1.0 |
| rizzo-full | A | 0.16 | 93.3 | 19.0 | 1.4 |
| rizzo-full | A+P | 0.22 | 93.5 | 74.0 | 1.5 |
| rizzo-full | A sum | 0.17 | 93.5 | 19.0 | 1.4 |
| rizzo-full | A+P sum | 0.24 | 93.8 | 73.6 | 1.6 |
| rizzo-it | A | 0.16 | 91.6 | 19.7 | 1.4 |
| rizzo-it | A+P | 0.2 | 90.8 | 87.6 | 1.5 |
| rizzo-it | A sum | 0.17 | 91.8 | 19.7 | 1.4 |
| rizzo-it | A+P sum | 0.26 | 90.4 | 87.6 | 1.4 |

### Marked by mistake by language (`measure`, calibrated)

| model | it | en | fr | de | es |
|---|---|---|---|---|---|
| nym-base | 2.1 [1.8-2.5] | 0.7 [0.5-1.0] | 0.8 [0.6-1.1] | 2.1 [1.7-2.5] | 1.9 [1.6-2.3] |
| nym-small | 1.1 [0.8-1.4] | 0.8 [0.6-1.1] | 0.6 [0.4-0.8] | 2.0 [1.6-2.4] | 1.8 [1.5-2.2] |
| mozilla | 2.0 [1.6-2.4] | 1.0 [0.7-1.3] | 1.4 [1.2-1.8] | 1.2 [0.9-1.5] | 1.1 [0.8-1.4] |
| horizon-small | 2.2 [1.8-2.6] | 0.9 [0.7-1.2] | 0.5 [0.4-0.7] | 1.5 [1.2-1.9] | 1.0 [0.7-1.3] |
| horizon-base | 1.7 [1.4-2.1] | 1.5 [1.2-1.9] | 0.9 [0.7-1.2] | 1.6 [1.3-2.0] | 1.6 [1.3-2.0] |
| newmean | 1.3 [1.0-1.6] | 0.6 [0.5-0.9] | 1.1 [0.9-1.4] | 2.0 [1.7-2.4] | 1.0 [0.8-1.3] |
| bardsai | 1.3 [1.0-1.6] | 0.9 [0.7-1.2] | 1.2 [0.9-1.5] | 1.3 [1.1-1.7] | 0.5 [0.4-0.7] |
| solstrel | 0.9 [0.7-1.2] | 0.9 [0.7-1.2] | 0.7 [0.5-0.9] | 1.9 [1.5-2.3] | 0.6 [0.4-0.8] |
| rizzo-full | 1.4 [1.1-1.7] | 1.1 [0.9-1.5] | 1.0 [0.8-1.3] | 2.3 [2.0-2.8] | 1.9 [1.5-2.3] |
| rizzo-it | 1.5 [1.2-1.9] | - | - | - | - |

### Names by tag and style, five languages together (`measure`, calibrated)

Ordered by names mean.

| split | n | rizzo-full | horizon-base | mozilla | horizon-small | nym-base | nym-small | bardsai | newmean | solstrel |
|---|---|---|---|---|---|---|---|---|---|---|
| given-only | 1000 | 95.3 | 93.8 | 85.1 | 85.9 | 76.7 | 66.6 | 60.1 | 43.5 | 50.8 |
| surname-only | 554 | 87.4 | 88.4 | 72.2 | 77.3 | 72.2 | 59.7 | 51.4 | 49.6 | 47.1 |
| full | 686 | 96.9 | 97.2 | 93.9 | 85.9 | 85.6 | 74.8 | 76.8 | 74.3 | 60.2 |
| surname-first | 284 | 91.2 | 89.1 | 83.1 | 75.7 | 68.3 | 64.4 | 62.0 | 67.6 | 45.1 |
| common | 880 | 96.2 | 97.5 | 92.0 | 87.7 | 86.4 | 78.0 | 73.9 | 63.0 | 59.2 |
| word | 403 | 90.3 | 86.8 | 80.6 | 72.0 | 70.0 | 58.8 | 54.3 | 46.4 | 48.4 |
| foreign | 355 | 96.9 | 95.2 | 88.7 | 90.1 | 75.8 | 66.8 | 67.9 | 62.3 | 47.0 |
| short | 332 | 97.0 | 94.0 | 84.6 | 84.6 | 71.4 | 60.8 | 58.4 | 52.7 | 50.0 |
| surname-common | 793 | 94.7 | 94.6 | 87.3 | 83.9 | 82.8 | 69.6 | 68.2 | 67.5 | 54.5 |
| surname-word | 268 | 87.7 | 86.2 | 79.5 | 73.5 | 72.8 | 66.0 | 60.8 | 61.9 | 55.6 |
| surname-foreign | 266 | 97.7 | 97.7 | 91.0 | 90.2 | 76.3 | 67.3 | 68.0 | 68.8 | 56.0 |
| surname-particle | 197 | 82.2 | 85.8 | 67.5 | 66.0 | 64.0 | 60.4 | 52.3 | 47.2 | 36.5 |
| typo | 90 | 94.4 | 94.4 | 82.2 | 88.9 | 72.2 | 61.1 | 63.3 | 60.0 | 40.0 |
| text as-written | 1429 | 95.5 | 98.3 | 88.8 | 97.7 | 95.5 | 92.5 | 86.8 | 76.8 | 84.2 |
| text lower | 996 | 90.9 | 85.6 | 78.7 | 61.6 | 52.1 | 35.0 | 31.9 | 26.6 | 5.8 |
| text upper | 99 | 92.9 | 90.9 | 78.8 | 81.8 | 65.7 | 22.2 | 31.3 | 50.5 | 49.5 |

### Italian, `it-measure`

The first rows are at the thresholds of the product (rules 0.5, weak 0.15, floor 0.05); the others at their calibrated thresholds, chosen on the five languages.

| solution | names | addresses | names right kind | addr right kind | marked by mistake | city rows marked |
|---|---|---|---|---|---|---|
| rizzo-it, model alone, person and address spans >= 0.5 | 86.6 [83.3-89.3] | 86.7 [82.6-89.9] | 84.6 | 86.4 | 0.9 [0.7-1.2] | 90.0 [69.9-97.2] |
| rizzo-it, rules without lists | 87.2 [84.0-89.8] | 97.6 [95.3-98.8] | 87.2 | 52.1 | 1.3 [1.0-1.6] | 95.0 [76.4-99.1] |
| rizzo-it, rules and lists | 95.2 [93.0-96.8] | 97.9 [95.7-99.0] | 95.2 | 52.1 | 2.0 [1.6-2.4] | 100.0 [83.9-100.0] |
| rizzo-it A+P at t=0.2 | 90.8 [87.9-93.0] | 87.6 [83.6-90.7] | 88.8 | 87.3 | 1.5 [1.2-1.9] | 100.0 [83.9-100.0] |
| rizzo-full A+P at t=0.22 | 90.8 [87.9-93.0] | 88.2 [84.3-91.2] | 88.6 | 87.9 | 1.4 [1.1-1.7] | 100.0 [83.9-100.0] |
| horizon-base A+P at t=0.09 | 91.0 [88.2-93.2] | 91.5 [88.0-94.1] | 86.2 | 90.9 | 1.7 [1.4-2.1] | 90.0 [69.9-97.2] |
| mozilla A+P at t=0.52 | 86.6 [83.3-89.3] | 54.5 [49.2-59.8] | 83.6 | 52.1 | 2.0 [1.6-2.4] | 95.0 [76.4-99.1] |
| horizon-small A at t=0.12 | 82.0 [78.4-85.1] | 19.7 [15.8-24.3] | 80.8 | 19.7 | 2.2 [1.8-2.6] | 0.0 [0.0-16.1] |
| nym-base A+P at t=0.27 | 73.6 [69.6-77.3] | 88.8 [84.9-91.8] | 71.2 | 88.8 | 2.1 [1.8-2.5] | 80.0 [58.4-91.9] |
| nym-small A+P at t=0.29 | 65.8 [61.5-69.8] | 70.3 [65.2-75.0] | 62.4 | 69.4 | 1.1 [0.8-1.4] | 70.0 [48.1-85.5] |
| bardsai A at t=0.02 | 61.2 [56.9-65.4] | 3.3 [1.9-5.9] | 61.0 | 2.4 | 1.3 [1.0-1.6] | 10.0 [2.8-30.1] |
| newmean A at t=0.95 | 51.4 [47.0-55.8] | 59.1 [53.7-64.3] | 51.4 | 58.5 | 1.3 [1.0-1.6] | 5.0 [0.9-23.6] |
| solstrel A+P at t=0.46 | 50.6 [46.2-55.0] | 35.8 [30.8-41.1] | 50.4 | 29.4 | 0.9 [0.7-1.2] | 40.0 [21.9-61.3] |


### 8-bit against 32-bit, 300 rows of the `choose` halves, at the threshold of the 8-bit model (variant A+P)

| model | weights | names | addresses | marked by mistake |
|---|---|---|---|---|
| nym-base | fp32 | 117/160 = 73.1 | 64/81 = 79.0 | 0.52 |
| nym-base | 8 bit (ours) | 119/160 = 74.4 | 64/81 = 79.0 | 0.52 |
| horizon-base | fp32 | 149/160 = 93.1 | 66/81 = 81.5 | 1.09 |
| horizon-base | 8 bit (ours) | 148/160 = 92.5 | 66/81 = 81.5 | 1.09 |
| rizzo-full | fp32 | 155/160 = 96.9 | 57/81 = 70.4 | 0.74 |
| rizzo-full | 8 bit (ours) | 154/160 = 96.2 | 57/81 = 70.4 | 0.74 |

Published files, checked because of low figures (same 300 rows):

| model | weights | t | names | addresses | marked by mistake |
|---|---|---|---|---|---|
| bardsai (A) | onnx/model.onnx fp32 | 0.02 | 72.5 | 1.2 | 2.12 |
| bardsai (A) | published int8 | 0.02 | 61.3 | 2.5 | 1.20 |
| bardsai (A+P) | onnx/model.onnx fp32 | 0.10 | 73.1 | 70.4 | 2.18 |
| bardsai (A+P) | published int8 | 0.10 | 60.0 | 63.0 | 1.09 |
| bardsai (A), own 1% threshold on the 300 rows | fp32 | 0.89 | 60.0 | | <= 1 |
| bardsai (A), own 1% threshold on the 300 rows | int8 | 0.05 | 59.4 | | <= 1 |
| solstrel (A+P) | root model.onnx (also int8 inside: DynamicQuantizeLinear) | 0.46 | 47.5 | 40.7 | 4.98 |
| solstrel (A+P) | onnx/model_quantized.onnx (used) | 0.46 | 46.9 | 32.1 | 1.37 |

p50/p95 are the middle of three runs of cost.py on a shared 4-core VM (2.3 GHz Xeon); runs differ by up to about 50%.

### Italian: a multilingual model with the rules and lists of v0.7

The reference figures of v0.7 are two different measures. 95.7% of names and 98.4% of addresses (210 harmless words)
were measured on `holdout.jsonl` with the lists of the experiment; with the lists of the product the holdout gives
95.8% and 98.7% (132). On `final.jsonl` the product's tests expect 1032 of 1090 names (94.7%), 1065 of 1100
addresses (96.8%) and 277 harmless words. Both are reproduced here exactly by rizzo-it with every kind of span.
The score is that of `../score.py`: a value counts only if every letter and digit is covered, whatever the kind.

#### Spans of every kind the engine returns, as the product does

Budget on it-choose (rizzo-it + rules + lists): 1.66% of the harmless words.

Shift of the logit, on it-choose only (names found, percent marked by mistake):

| model | shift | names | marked by mistake |  |
|---|---|---|---|---|
| horizon-base | 0.00 | 91.9 | 1.54 |  |
| horizon-base | 0.25 | 92.3 | 1.55 |  |
| horizon-base | 0.50 | 92.5 | 1.55 |  |
| horizon-base | 0.75 | 92.9 | 1.66 | chosen |
| horizon-base | 1.00 | 93.1 | 1.71 |  |
| horizon-base | 1.25 | 93.3 | 1.78 |  |
| horizon-base | 1.50 | 93.9 | 1.86 |  |
| horizon-base | 1.75 | 94.1 | 1.90 |  |
| horizon-base | 2.00 | 94.3 | 1.93 |  |
| horizon-base | 2.25 | 94.3 | 2.12 |  |
| horizon-base | 2.50 | 94.5 | 2.20 |  |
| horizon-base | 2.75 | 94.9 | 2.36 |  |
| horizon-base | 3.00 | 94.9 | 2.48 |  |
| horizon-base | 3.25 | 95.5 | 2.61 |  |
| horizon-base | 3.50 | 95.9 | 2.83 |  |
| horizon-base | 3.75 | 96.7 | 3.09 |  |
| horizon-base | 4.00 | 97.0 | 3.38 |  |
| rizzo-full | 0.00 | 97.6 | 1.64 | chosen |
| rizzo-full | 0.25 | 97.6 | 1.74 |  |
| rizzo-full | 0.50 | 97.6 | 1.79 |  |
| rizzo-full | 0.75 | 97.6 | 1.86 |  |
| rizzo-full | 1.00 | 97.6 | 2.01 |  |
| rizzo-full | 1.25 | 97.8 | 2.13 |  |
| rizzo-full | 1.50 | 98.0 | 2.19 |  |
| rizzo-full | 1.75 | 98.0 | 2.25 |  |
| rizzo-full | 2.00 | 98.2 | 2.41 |  |
| rizzo-full | 2.25 | 98.2 | 2.48 |  |
| rizzo-full | 2.50 | 98.6 | 2.66 |  |
| rizzo-full | 2.75 | 98.8 | 2.85 |  |
| rizzo-full | 3.00 | 98.8 | 3.02 |  |
| rizzo-full | 3.25 | 98.8 | 3.11 |  |
| rizzo-full | 3.50 | 99.0 | 3.24 |  |
| rizzo-full | 3.75 | 99.0 | 3.55 |  |
| rizzo-full | 4.00 | 99.0 | 3.72 |  |

##### it-measure

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 95.2 [93.0-96.8] (476/500) | 97.9 [95.7-99.0] (323/330) | 2.0 [1.6-2.4] (106/5427) | 100.0 |
| horizon-base | 0.75 | 94.0 [91.6-95.8] (470/500) | 99.1 [97.4-99.7] (327/330) | 2.1 [1.8-2.5] (115/5427) | 90.0 |
| rizzo-full | 0.00 | 95.2 [93.0-96.8] (476/500) | 97.9 [95.7-99.0] (323/330) | 2.0 [1.6-2.4] (106/5427) | 100.0 |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 170 | 98.8 | 98.2 | 98.8 |
| foreign | 87 | 100.0 | 100.0 | 100.0 |
| full | 132 | 99.2 | 99.2 | 99.2 |
| given-only | 200 | 95.0 | 95.0 | 95.0 |
| short | 64 | 93.8 | 93.8 | 93.8 |
| surname-common | 157 | 96.2 | 93.6 | 96.2 |
| surname-first | 62 | 96.8 | 96.8 | 96.8 |
| surname-foreign | 54 | 98.1 | 98.1 | 98.1 |
| surname-only | 106 | 89.6 | 84.0 | 89.6 |
| surname-particle | 34 | 88.2 | 88.2 | 88.2 |
| surname-word | 55 | 94.5 | 90.9 | 94.5 |
| typo | 16 | 100.0 | 87.5 | 100.0 |
| word | 73 | 90.4 | 91.8 | 90.4 |
| text as-written | 285 | 98.2 | 99.3 | 98.2 |
| text lower | 202 | 90.6 | 87.1 | 90.6 |
| text upper | 13 | 100.0 | 84.6 | 100.0 |

##### holdout

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 95.8 [94.5-96.8] (1228/1282) | 98.7 [97.8-99.2] (986/999) | 1.6 [1.4-1.9] (132/8204) | - |
| horizon-base | 0.75 | 93.3 [91.8-94.5] (1196/1282) | 93.6 [91.9-95.0] (935/999) | 2.0 [1.7-2.3] (165/8204) | - |
| rizzo-full | 0.00 | 95.9 [94.6-96.8] (1229/1282) | 98.7 [97.8-99.2] (986/999) | 1.2 [1.0-1.5] (100/8204) | - |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 507 | 99.2 | 98.2 | 99.4 |
| first | 620 | 94.2 | 92.9 | 94.2 |
| foreign | 197 | 97.5 | 95.9 | 97.5 |
| full | 387 | 99.2 | 95.9 | 99.2 |
| short | 223 | 91.9 | 89.2 | 91.9 |
| surname | 133 | 94.0 | 85.0 | 94.0 |
| surname-first | 142 | 95.1 | 95.8 | 95.8 |
| surname-lower | 38 | 97.4 | 97.4 | 100.0 |
| typo | 39 | 84.6 | 94.9 | 87.2 |
| word | 222 | 91.4 | 88.7 | 91.4 |
| text as-written | 701 | 98.9 | 99.6 | 99.0 |
| text lower | 538 | 92.9 | 86.1 | 92.9 |
| text upper | 43 | 81.4 | 81.4 | 81.4 |

##### final

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 94.7 [93.2-95.9] (1032/1090) | 96.8 [95.6-97.7] (1065/1100) | 1.1 [1.0-1.3] (277/24838) | - |
| horizon-base | 0.75 | 94.0 [92.5-95.3] (1025/1090) | 94.7 [93.2-95.9] (1042/1100) | 1.2 [1.1-1.3] (298/24838) | - |
| rizzo-full | 0.00 | 94.5 [93.0-95.7] (1030/1090) | 96.7 [95.5-97.6] (1064/1100) | 1.2 [1.0-1.3] (287/24838) | - |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 387 | 98.2 | 98.2 | 98.2 |
| first | 380 | 94.7 | 93.9 | 94.7 |
| foreign | 145 | 99.3 | 98.6 | 97.9 |
| full | 315 | 96.2 | 95.9 | 95.9 |
| short | 157 | 86.6 | 92.4 | 86.6 |
| surname | 242 | 93.4 | 90.5 | 93.4 |
| surname-first | 153 | 93.5 | 96.1 | 92.8 |
| surname-foreign | 147 | 98.6 | 99.3 | 98.6 |
| surname-lower | 58 | 87.9 | 94.8 | 87.9 |
| surname-particle | 134 | 91.8 | 88.1 | 91.8 |
| typo | 49 | 83.7 | 93.9 | 81.6 |
| word | 159 | 91.8 | 86.8 | 91.8 |
| text as-written | 614 | 98.2 | 99.7 | 98.4 |
| text lower | 431 | 90.3 | 85.8 | 89.6 |
| text upper | 45 | 88.9 | 95.6 | 88.9 |

##### Names, paired with rizzo-it (exact McNemar)

| set | model | found only by it | found only by rizzo-it | p |
|---|---|---|---|---|
| it-measure | horizon-base | 11 | 17 | 0.34 |
| it-measure | rizzo-full | 0 | 0 | 1 |
| holdout | horizon-base | 23 | 55 | 0.00038 |
| holdout | rizzo-full | 1 | 0 | 1 |
| final | horizon-base | 26 | 33 | 0.43 |
| final | rizzo-full | 1 | 3 | 0.62 |

#### Spans of person and address only

Budget on it-choose (rizzo-it + rules + lists): 1.66% of the harmless words.

Shift of the logit, on it-choose only (names found, percent marked by mistake):

| model | shift | names | marked by mistake |  |
|---|---|---|---|---|
| horizon-base | 0.00 | 91.9 | 1.54 |  |
| horizon-base | 0.25 | 92.3 | 1.55 |  |
| horizon-base | 0.50 | 92.5 | 1.55 |  |
| horizon-base | 0.75 | 92.9 | 1.66 | chosen |
| horizon-base | 1.00 | 93.1 | 1.69 |  |
| horizon-base | 1.25 | 93.3 | 1.76 |  |
| horizon-base | 1.50 | 93.9 | 1.84 |  |
| horizon-base | 1.75 | 94.1 | 1.88 |  |
| horizon-base | 2.00 | 94.3 | 1.91 |  |
| horizon-base | 2.25 | 94.3 | 2.10 |  |
| horizon-base | 2.50 | 94.5 | 2.19 |  |
| horizon-base | 2.75 | 94.9 | 2.34 |  |
| horizon-base | 3.00 | 94.9 | 2.44 |  |
| horizon-base | 3.25 | 95.5 | 2.58 |  |
| horizon-base | 3.50 | 95.9 | 2.80 |  |
| horizon-base | 3.75 | 96.7 | 3.04 |  |
| horizon-base | 4.00 | 97.0 | 3.31 |  |
| rizzo-full | 0.00 | 97.6 | 1.64 | chosen |
| rizzo-full | 0.25 | 97.6 | 1.74 |  |
| rizzo-full | 0.50 | 97.6 | 1.79 |  |
| rizzo-full | 0.75 | 97.6 | 1.84 |  |
| rizzo-full | 1.00 | 97.6 | 1.98 |  |
| rizzo-full | 1.25 | 97.8 | 2.07 |  |
| rizzo-full | 1.50 | 98.0 | 2.12 |  |
| rizzo-full | 1.75 | 98.0 | 2.19 |  |
| rizzo-full | 2.00 | 98.2 | 2.34 |  |
| rizzo-full | 2.25 | 98.2 | 2.41 |  |
| rizzo-full | 2.50 | 98.6 | 2.60 |  |
| rizzo-full | 2.75 | 98.8 | 2.78 |  |
| rizzo-full | 3.00 | 98.8 | 2.95 |  |
| rizzo-full | 3.25 | 98.8 | 3.04 |  |
| rizzo-full | 3.50 | 99.0 | 3.18 |  |
| rizzo-full | 3.75 | 99.0 | 3.48 |  |
| rizzo-full | 4.00 | 99.0 | 3.65 |  |

##### it-measure

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 95.2 [93.0-96.8] (476/500) | 97.9 [95.7-99.0] (323/330) | 1.9 [1.5-2.3] (101/5427) | 95.0 |
| horizon-base | 0.75 | 94.0 [91.6-95.8] (470/500) | 99.1 [97.4-99.7] (327/330) | 2.1 [1.8-2.5] (115/5427) | 90.0 |
| rizzo-full | 0.00 | 95.2 [93.0-96.8] (476/500) | 97.9 [95.7-99.0] (323/330) | 1.9 [1.5-2.3] (101/5427) | 95.0 |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 170 | 98.8 | 98.2 | 98.8 |
| foreign | 87 | 100.0 | 100.0 | 100.0 |
| full | 132 | 99.2 | 99.2 | 99.2 |
| given-only | 200 | 95.0 | 95.0 | 95.0 |
| short | 64 | 93.8 | 93.8 | 93.8 |
| surname-common | 157 | 96.2 | 93.6 | 96.2 |
| surname-first | 62 | 96.8 | 96.8 | 96.8 |
| surname-foreign | 54 | 98.1 | 98.1 | 98.1 |
| surname-only | 106 | 89.6 | 84.0 | 89.6 |
| surname-particle | 34 | 88.2 | 88.2 | 88.2 |
| surname-word | 55 | 94.5 | 90.9 | 94.5 |
| typo | 16 | 100.0 | 87.5 | 100.0 |
| word | 73 | 90.4 | 91.8 | 90.4 |
| text as-written | 285 | 98.2 | 99.3 | 98.2 |
| text lower | 202 | 90.6 | 87.1 | 90.6 |
| text upper | 13 | 100.0 | 84.6 | 100.0 |

##### holdout

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 94.9 [93.5-95.9] (1216/1282) | 98.5 [97.5-99.1] (984/999) | 1.5 [1.3-1.8] (124/8204) | - |
| horizon-base | 0.75 | 93.1 [91.6-94.4] (1194/1282) | 93.6 [91.9-95.0] (935/999) | 2.0 [1.7-2.3] (165/8204) | - |
| rizzo-full | 0.00 | 94.9 [93.6-96.0] (1217/1282) | 98.5 [97.5-99.1] (984/999) | 1.1 [0.9-1.4] (92/8204) | - |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 507 | 99.2 | 98.0 | 99.4 |
| first | 620 | 94.2 | 92.7 | 94.2 |
| foreign | 197 | 97.5 | 95.9 | 97.5 |
| full | 387 | 99.2 | 95.9 | 99.2 |
| short | 223 | 91.9 | 89.2 | 91.9 |
| surname | 133 | 85.7 | 85.0 | 85.7 |
| surname-first | 142 | 94.4 | 95.1 | 95.1 |
| surname-lower | 38 | 97.4 | 97.4 | 100.0 |
| typo | 39 | 82.1 | 92.3 | 84.6 |
| word | 222 | 91.0 | 88.3 | 91.0 |
| text as-written | 701 | 98.6 | 99.6 | 98.7 |
| text lower | 538 | 91.3 | 85.7 | 91.3 |
| text upper | 43 | 79.1 | 81.4 | 79.1 |

##### final

| model | shift | names | addresses | marked by mistake | city rows marked |
|---|---|---|---|---|---|
| rizzo-it | 0.00 | 94.1 [92.6-95.4] (1026/1090) | 96.8 [95.6-97.7] (1065/1100) | 1.1 [1.0-1.2] (276/24838) | - |
| horizon-base | 0.75 | 93.9 [92.4-95.2] (1024/1090) | 94.7 [93.2-95.9] (1042/1100) | 1.2 [1.1-1.3] (298/24838) | - |
| rizzo-full | 0.00 | 93.9 [92.4-95.2] (1024/1090) | 96.7 [95.5-97.6] (1064/1100) | 1.2 [1.0-1.3] (286/24838) | - |

| names | n | rizzo-it | horizon-base | rizzo-full |
|---|---|---|---|---|
| common | 387 | 98.2 | 98.2 | 98.2 |
| first | 380 | 94.7 | 93.7 | 94.7 |
| foreign | 145 | 99.3 | 97.9 | 97.9 |
| full | 315 | 96.2 | 95.9 | 95.9 |
| short | 157 | 86.6 | 92.4 | 86.6 |
| surname | 242 | 90.9 | 90.5 | 90.9 |
| surname-first | 153 | 93.5 | 96.1 | 92.8 |
| surname-foreign | 147 | 97.3 | 99.3 | 97.3 |
| surname-lower | 58 | 87.9 | 94.8 | 87.9 |
| surname-particle | 134 | 91.8 | 88.1 | 91.8 |
| typo | 49 | 81.6 | 93.9 | 79.6 |
| word | 159 | 91.8 | 86.8 | 91.8 |
| text as-written | 614 | 98.0 | 99.7 | 98.2 |
| text lower | 431 | 89.1 | 85.6 | 88.4 |
| text upper | 45 | 88.9 | 95.6 | 88.9 |

##### Names, paired with rizzo-it (exact McNemar)

| set | model | found only by it | found only by rizzo-it | p |
|---|---|---|---|---|
| it-measure | horizon-base | 11 | 17 | 0.34 |
| it-measure | rizzo-full | 0 | 0 | 1 |
| holdout | horizon-base | 33 | 55 | 0.025 |
| holdout | rizzo-full | 1 | 0 | 1 |
| final | horizon-base | 31 | 33 | 0.9 |
| final | rizzo-full | 1 | 3 | 0.62 |

## The Italian module on texts of the other languages

`MULTI=folder python3 crossed.py en` (also `fr`, `de`, `es`, `it`), model `horizon-base`, `measure` halves; percent. "Only adds": the
addresses that the model finds at the moved scores are kept.

| Texts | | names | addresses | marked by mistake |
|---|---|---|---|---|
| it | model alone | 91.0 | 91.5 | 1.7 |
| | Italian module | 94.0 | 99.1 | 2.1 |
| | only adds | 94.0 | 99.1 | 2.4 |
| en | model alone | 94.6 | 97.0 | 1.5 |
| | Italian module | 93.6 | 6.1 | 3.7 |
| | only adds | 93.6 | 94.5 | 4.2 |
| fr | model alone | 91.5 | 89.4 | 0.9 |
| | Italian module | 91.7 | 7.9 | 1.0 |
| | only adds | 91.7 | 76.7 | 1.2 |
| de | model alone | 93.7 | 81.2 | 1.6 |
| | Italian module | 93.1 | 10.3 | 2.5 |
| | only adds | 93.1 | 80.3 | 2.8 |
| es | model alone | 94.3 | 80.0 | 1.6 |
| | Italian module | 94.1 | 29.1 | 2.5 |
| | only adds | 94.1 | 75.8 | 2.7 |

## What the model marks beyond names and addresses

Model `horizon-base` alone on `test/recognizer/corpus/holdout.jsonl` (Italian, only measured), from the tokens that `italian.py read` keeps.
A value counts as marked when every letter and digit of it is in a token with a label other than `O`, at 0.5. The second column is the label
that most of the value has.

| Value | Marked | Label |
|---|---|---|
| phone | 252 of 252 | `PHONE` 212, `TAX_ID` 19, `DRIVER_LICENSE` 11, `NATIONAL_ID` 10 |
| tax code | 249 of 249 | `DRIVER_LICENSE` 93, `ACCOUNT_ID` 53, `VEHICLE_ID` 53, `NATIONAL_ID` 42, others |
| e-mail | 244 of 250 | `EMAIL` 244 |
| IBAN | 220 of 249 | `CREDIT_CARD` 151, `BANK_ACCOUNT` 22, `DEVICE_ID` 14, `SECRET` 10, others |

Of the 8,204 harmless words, the ones marked have the labels `PERSON` (60), `LOCATION` (39), `AGE` (29), `DATE` (7) and `STREET_ADDRESS` (3):
none has the label of a code. Not measured: the other four languages, and texts written to look like codes (order numbers, amounts).
