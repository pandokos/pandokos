"""Token probabilities of a model on the five-language corpus: MULTI=folder python3 run.py KEY

MULTI holds m/KEY (config.json, tokenizer.json, model.onnx) and receives predictions/KEY.jsonl (KEY-fp32 reads
m/KEY/fp32 and runs only the first 300 rows of the choose half). One line for each message:
{"id": ..., "tokens": [[start, end, p_person, p_street, p_place], ...]}, offsets in code points.
RIZZO_IT names the folder of the model of the product. Needs numpy, onnxruntime, tokenizers.
"""
import json
import os
import sys
import time
from pathlib import Path

import numpy
import onnxruntime
from tokenizers import Tokenizer

CORPUS = Path(__file__).parent / "corpus"
LANGS = ("it", "en", "fr", "de", "es")

NYM = (("GIVEN_NAME", "SURNAME"),
       ("STREET_ADDRESS", "STREET_NAME", "BUILDING_NUMBER", "SECONDARY_ADDRESS", "ZIP_CODE"), ("CITY", "STATE"))
HORIZON = (("PERSON",), ("STREET_ADDRESS", "POSTCODE"), ("LOCATION",))
RIZZO = (("FULLNAME",), ("STREET", "BUILDINGNUM", "ZIPCODE"), ("CITY", "PROVINCE"))
# labels of person, street-like and place; tokens of a window (special ones included) and tokens two windows share
MODELS = {
    "nym-base": (NYM, 512, 64),
    "nym-small": (NYM, 512, 64),
    "mozilla": ((("PERSON", "PUBLIC_NAME"), ("STREET_ADDRESS",), ("LOCATION",)), 256, 32),
    "horizon-small": (HORIZON, 512, 64),
    "horizon-base": (HORIZON, 512, 64),
    "newmean": ((("PERSON", "PERSON_L2"), ("ADDRESS",), ()), 256, 64),
    "bardsai": ((("PERSON_NAME", "PERSON_ALIAS", "PROPER_NAME"), ("POSTAL_ADDRESS",), ("LOCATION",)), 512, 64),
    "solstrel": (HORIZON, 384, 128),
    "rizzo-full": (RIZZO, 512, 64),
    "rizzo-it": (RIZZO, 512, 64),
}


def folder(key):
    if key == "rizzo-it":
        return Path(os.environ["RIZZO_IT"])
    base = Path(os.environ["MULTI"]) / "m"
    return base / key[:-5] / "fp32" if key.endswith("-fp32") else base / key


class Model:
    def __init__(self, key, threads=2):
        name = key.removesuffix("-fp32")
        groups, self.window, self.overlap = MODELS[name]
        path = folder(key)
        config = path / "config.json"
        if not config.exists():
            config = path.parent / "config.json"
        labels = json.loads(config.read_text(encoding="utf-8"))["id2label"]
        labels = [labels[str(i)] for i in range(len(labels))]
        kinds = [label.split("-", 1)[1] if label[1:2] == "-" else label for label in labels]
        missing = [x for group in groups for x in group if x not in kinds]
        if missing:
            raise SystemExit(f"{key}: labels not in config.json: {missing}")
        self.columns = [[i for i, k in enumerate(kinds) if k in group] for group in groups]
        tokenizer = path / "tokenizer.json"
        if not tokenizer.exists():
            tokenizer = path.parent / "tokenizer.json"
        self.tokenizer = Tokenizer.from_file(str(tokenizer))
        self.tokenizer.no_truncation()
        self.tokenizer.no_padding()
        empty = self.tokenizer.encode("").ids
        self.first, self.last = empty[:1], empty[1:]
        options = onnxruntime.SessionOptions()
        options.intra_op_num_threads = threads
        options.inter_op_num_threads = 1
        options.log_severity_level = 3
        self.session = onnxruntime.InferenceSession(str(path / "model.onnx"), options, providers=["CPUExecutionProvider"])
        self.inputs = [i.name for i in self.session.get_inputs()]

    def tokens(self, text):
        encoded = self.tokenizer.encode(text, add_special_tokens=False)
        ids, offsets = encoded.ids, encoded.offsets
        size = self.window - len(self.first) - len(self.last)
        best = {}  # position of the token -> (distance from the nearer edge of its window, probabilities)
        start = 0
        while start < len(ids):
            part = ids[start:start + size]
            row = numpy.array([self.first + part + self.last], dtype=numpy.int64)
            feed = {"input_ids": row, "attention_mask": numpy.ones_like(row), "token_type_ids": numpy.zeros_like(row)}
            logits = self.session.run(None, {n: feed[n] for n in self.inputs})[0][0]
            logits = logits[len(self.first):len(self.first) + len(part)].astype(numpy.float64)
            p = numpy.exp(logits - logits.max(-1, keepdims=True))
            p /= p.sum(-1, keepdims=True)
            sums = numpy.stack([p[:, c].sum(-1) for c in self.columns], -1)
            for i, value in enumerate(sums):
                edge = min(i, len(part) - 1 - i)
                if start + i not in best or edge > best[start + i][0]:
                    best[start + i] = (edge, value)
            if start + size >= len(ids):
                break
            start += size - self.overlap
        out = []
        for i, (_, value) in sorted(best.items()):
            a, b = offsets[i]
            while a < b and text[a].isspace():
                a += 1
            if a < b:
                out.append([a, b, *(round(float(v), 6) for v in value)])
        return out


def rows(half):
    for lang in LANGS:
        with open(CORPUS / f"{lang}-{half}.jsonl", encoding="utf-8") as f:
            yield from map(json.loads, f)


def main(key):
    model = Model(key)
    if key.endswith("-fp32"):
        chosen = list(rows("choose"))
        chosen = chosen[::len(chosen) // 300][:300]
    else:
        chosen = [*rows("choose"), *rows("measure")]
        if key == "rizzo-it":
            chosen = [r for r in chosen if r["lang"] == "it"]
    out = Path(os.environ["MULTI"]) / "predictions"
    out.mkdir(parents=True, exist_ok=True)
    began = time.monotonic()
    with open(out / f"{key}.part", "w", encoding="utf-8") as f:
        for row in chosen:
            f.write(json.dumps({"id": row["id"], "tokens": model.tokens(row["text"])}) + "\n")
    os.replace(out / f"{key}.part", out / f"{key}.jsonl")
    print(f"{key}: {len(chosen)} rows in {time.monotonic() - began:.0f} s")


if __name__ == "__main__":
    main(sys.argv[1])
