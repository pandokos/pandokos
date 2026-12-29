"""python compare.py 0.jsonl OTHER.jsonl : what differs between the model's findings of two runs of quality.py."""
import collections
import json
import sys
from pathlib import Path

CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"
TEXT = {r["id"]: r["text"] for f in CORPUS.glob("*-measure.jsonl") for r in map(json.loads, open(f, encoding="utf-8"))}


def trimmed(text, start, end):
    """Variant 0's spans often start with the space before the word."""
    value = text[start:end]
    return start + len(value) - len(value.lstrip()), end - len(value) + len(value.rstrip())

MODEL = ("HuggingFaceNerRecognizer", "TransformersRecognizer")


def read(path):
    return {r["id"]: {(*trimmed(TEXT[r["id"]], s[0], s[1]), s[2]): s for s in r["spans"] if s[4] in MODEL}
            for r in map(json.loads, open(path, encoding="utf-8"))}


a, b = read(sys.argv[1]), read(sys.argv[2])
c = collections.Counter()
for i, spans in a.items():
    for key, s in spans.items():
        c["model findings, first run"] += 1
        other = b[i].get(key)
        if other is None:
            c["not in the second"] += 1
            continue
        c["same span and type"] += 1
        c["higher score in the second"] += other[3] > s[3] + 1e-6
        c["lower score in the second"] += other[3] < s[3] - 1e-6
        c["second names a context word"] += bool(other[5])
    c["only in the second"] += len(b[i].keys() - spans.keys())
print(dict(c))
rules = collections.Counter()
for r in map(json.loads, open(sys.argv[2], encoding="utf-8")):
    rules.update((s[2], bool(s[5])) for s in r["spans"] if s[4] not in MODEL)
print("rule findings of the second run (type, with a context word):", dict(rules))
