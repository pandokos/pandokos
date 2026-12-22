"""Coverage of a recognizer: python3 score.py predictions.jsonl [threshold] [test|holdout|tuning]

One line for each message: {"id": ..., "spans": [[start, end, score], ...]}. A value counts only if all its
letters and digits are covered, whatever the kind given by the recognizer.
"""
import json
import math
import re
import sys
from pathlib import Path


def low(k, n):
    """Lower end of the 95% Wilson interval."""
    if not n:
        return 0.0
    p, z = k / n, 1.96
    return (p + z * z / (2 * n) - z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n))) / (1 + z * z / n)


def whole_words(text, start, end):
    while start < end and not text[start].isalnum():
        start += 1
    if start == end:
        return start, end
    while start and text[start - 1].isalnum():
        start -= 1
    while end < len(text) and text[end].isalnum():
        end += 1
    return start, end


def score(rows, predictions, threshold):
    hit, false, clean = {}, 0, 0
    for row in rows:
        text, covered, known = row["text"], set(), set()
        for start, end, value in predictions.get(row["id"], []):
            if value >= threshold:
                covered.update(range(*whole_words(text, start, end)))
        for e in row["entities"]:
            place = range(e["start"], e["end"])
            known.update(place)
            ok = all(i in covered for i in place if text[i].isalnum())
            keys = [e["label"]]
            if e["label"] == "person":
                keys += ["person: " + t for t in e["tags"]] + ["person: text " + row["style"]]
            for key in keys:
                a, b = hit.get(key, (0, 0))
                hit[key] = (a + ok, b + 1)
        wrong = sum(1 for m in re.finditer(r"\w+", text) if m.start() in covered and not known & set(range(*m.span())))
        false += wrong
        clean += bool(wrong)
    return hit, false, clean


if __name__ == "__main__":
    split = Path(__file__).parent / "corpus" / f"{sys.argv[3] if len(sys.argv) > 3 else 'test'}.jsonl"
    rows = [json.loads(line) for line in open(split, encoding="utf-8")]
    predictions = {p["id"]: p["spans"] for p in map(json.loads, open(sys.argv[1], encoding="utf-8"))}
    hit, false, clean = score(rows, predictions, float(sys.argv[2]) if len(sys.argv) > 2 else .5)
    for key, (k, n) in sorted(hit.items()):
        print(f"{key:26} {k:5}/{n:<5} {k / n:6.1%}  at least {low(k, n):6.1%}")
    print(f"harmless words marked: {false}, in {clean} messages of {len(rows)}")
