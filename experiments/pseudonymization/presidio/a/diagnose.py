"""Why the figures differ: the probabilities of every token, from the same full-precision model, without Presidio.

    cd MODELS && python diagnose.py OUT.jsonl

One line per message of the measure halves: {"id": ..., "tokens": [[start, end, p_person, p_street, p_place,
top label, probability of the top label], ...]}. The earlier measure adds the probabilities of the labels of a
kind; a transformers pipeline keeps only the top label of each token.
"""
import json
import sys
from pathlib import Path

import torch
from transformers import AutoModelForTokenClassification, AutoTokenizer

CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"
GROUPS = (("PERSON",), ("STREET_ADDRESS", "POSTCODE"), ("LOCATION",))

torch.set_num_threads(4)
tokenizer = AutoTokenizer.from_pretrained("pii-redactor-base")
model = AutoModelForTokenClassification.from_pretrained("pii-redactor-base").eval()
labels = [model.config.id2label[i] for i in range(model.config.num_labels)]
columns = [[i for i, x in enumerate(labels) if x[2:] in group] for group in GROUPS]
with open(sys.argv[1], "w", encoding="utf-8") as out, torch.inference_mode():
    for lang in ("it", "en", "fr", "de", "es"):
        for row in map(json.loads, open(CORPUS / f"{lang}-measure.jsonl", encoding="utf-8")):
            encoded = tokenizer(row["text"], return_tensors="pt", return_offsets_mapping=True,
                                return_special_tokens_mask=True)
            offsets = encoded.pop("offset_mapping")[0].tolist()
            special = encoded.pop("special_tokens_mask")[0].tolist()
            p = model(**encoded).logits[0].double().softmax(-1)
            tokens = []
            for (a, b), skip, q in zip(offsets, special, p):
                while a < b and row["text"][a].isspace():
                    a += 1
                if skip or a >= b:
                    continue
                best = int(q.argmax())
                tokens.append([a, b, *(round(float(q[c].sum()), 6) for c in columns), labels[best],
                               round(float(q[best]), 6)])
            out.write(json.dumps({"id": row["id"], "tokens": tokens}) + "\n")
