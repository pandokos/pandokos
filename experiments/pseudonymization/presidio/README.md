# Presidio as the frame of the recognizer: a first trial

Two short scripts, run on 2026-12-29 to answer one question each. They prove that the pieces fit; they measure no quality.

| Script | Question | Answer |
|---|---|---|
| `rules.py` | What do the rules of Presidio find, with no language model at all? | phones in every writing, tax code, VAT number, e-mail, IBAN, card; 0.4 ms a text, 131 MB |
| `model.py` | Can Presidio run the model chosen in [`../languages`](../languages/README.md), without spaCy? | yes: no spaCy pipeline, no torch, no transformers; 87 ms a text on a shared machine, 827 MB at the peak |

Needs `presidio-analyzer` 2.2.366, `onnxruntime`, `numpy` and `tokenizers` 0.23.3. `model.py` takes the folder of `../languages` as its argument,
and the variable `MULTI` names the folder that holds the models, as for `run.py` there.

The recognizer in `model.py` is thirty lines written for the trial: it joins neighbouring tokens above 0.5 and does nothing else. It is not the
code of the product, and what it misses says nothing about the model.
