"""The address on public texts not written here: PUBLIC=folder python3 public.py. See ../../public for the set and the
counting. Aggregates only; nothing was chosen on it.

The model's probabilities are those of ../../public/model.py (under 0.01 left out, so a sum near the low threshold can
fall short of it). Only the address is read: neither the other rules nor the other kinds take part. The set does not
say whether an English text is British or American: both shapes run on it.
"""
import bisect
import json
import os
import re
from collections import defaultdict
from pathlib import Path

from variants import HERE, plain

DATA = Path(os.environ.get("PUBLIC", "/tmp/pandokos-public"))
VARIANTS = json.loads((HERE / "decisions.json").read_text())["variants"]
SHAPES = {k: [plain(p) for p in of] for k, of in {
    "it": ["it-IT"], "en": ["en-GB", "en-US"], "fr": ["fr-FR"], "de": ["de-DE"], "es": ["es-ES"]}.items()}


def runs(on):
    out, start = [], None
    for i, x in enumerate([*on, False]):
        if x and start is None:
            start = i
        elif not x and start is not None:
            out.append((start, i))
            start = None
    return out


def marked(words, text, street, joined, shaped, high, low, shapes, bridge):
    near = [x >= low for x in joined]
    if bridge:
        near = [x or 0 < i < len(near) - 1 and near[i - 1] and near[i + 1] and words[i][1] - words[i][0] <= 2
                and text[slice(*words[i])].isalpha() and text[words[i + 1][0]].isdigit() for i, x in enumerate(near)]
    out = [False] * len(words)
    for a, b in runs(near):
        if max(street[a:b]) >= high:
            out[a:b] = [True] * (b - a)
    return [x or shapes and y for x, y in zip(out, shaped)]


def main():
    n, one, touched, free, hit, wide = (defaultdict(int) for _ in range(6))
    with open(DATA / "texts.jsonl", encoding="utf-8") as f, open(DATA / "out" / "model.jsonl", encoding="utf-8") as g:
        tokens = {r["id"]: r["tokens"] for r in map(json.loads, g)}
        for r in map(json.loads, f):
            if r["set"] == "encyclopedia" or r["id"] not in tokens:
                continue
            text, key = r["text"], (r["set"], r["lang"])
            words = [m.span() for m in re.finditer(r"[^\W_]+", text)]
            starts, ends = [w[0] for w in words], [w[1] for w in words]
            over = lambda s, e: range(bisect.bisect_right(ends, s), bisect.bisect_left(starts, e))
            street, joined, shaped = ([0] * len(words) for _ in range(3))
            for s, e, p in tokens[r["id"]]:
                for i in over(s, e):
                    street[i] = max(street[i], p.get("address", 0))
                    joined[i] = max(joined[i], p.get("address", 0) + p.get("place", 0))
            for find in SHAPES[r["lang"]]:
                for s, e in find(text):
                    for i in over(s, e):
                        shaped[i] = 1
            known = {i for s, e in r["known"] for i in over(s, e)}
            values = [over(e["start"], e["end"]) for e in r["entities"] if e["row"] == "address"]
            n[key] += len(values)
            free[key] += (len(words) - len(known)) * r["random"]
            for name, v in VARIANTS.items():
                m = marked(words, text, street, joined, shaped, *v)
                for w in values:
                    one[key, name] += all(m[i] for i in w)
                    touched[key, name] += any(m[i] for i in w)
                if r["random"]:
                    hit[key, name] += sum(x and i not in known for i, x in enumerate(m))
    print("One span, %; words outside the annotations marked address, in 100 (a ceiling: many addresses are not annotated)\n")
    print("| variant | " + " | ".join(f"{s} {k} ({n[s, k]})" for s, k in n) + " |\n|" + "---|" * (1 + len(n)))
    for name in VARIANTS:
        print(f"| {name} | " + " | ".join(f"{100 * one[k, name] / n[k]:.1f}; {100 * hit[k, name] / max(1, free[k]):.2f}" for k in n) + " |")


main()
