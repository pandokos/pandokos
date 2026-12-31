"""What came through Presidio: python evaluate.py {choose|measure} NAME=BASE[,MORE...] ...   (files of through.py)

The first is the base the others are compared with. BASE,MORE is the union of the findings of two runs. A finding of
another type than PERSON or an address is left out. "found": as in score.py. "right": after the overlap rule of
Pandokos, one address holds the whole address, or names hold every word of the name (Pandokos gives a token a word).
"""
import importlib
import json
import sys

y = importlib.import_module("yield")
KIND = {"PERSON": "person", "ADDRESS": "address", "STREET_ADDRESS": "address", "POSTCODE": "address",
        "LOCATION": "address"}


LONGEST_FIRST = "--longest" in sys.argv


def resolve(text, spans):
    """The rule of internal/modules/pseudonymization/detect/pipeline.go: a piece inside another goes (outermost), the first
    takes its span and the rest is what is left (claim). Added here, because Presidio needs it: pieces of an address that
    overlap or have no word between them are one. --longest: the longest claims first, not the leftmost."""
    spans = sorted(set(spans), key=lambda s: (s[0], -s[1], s[2]))  # of two equal spans, the address first
    kept = [s for s in spans if not any(o[0] <= s[0] and s[1] <= o[1] and o[:2] != s[:2] for o in spans)]
    out, taken = [], [False] * len(text)
    for a, b, k in sorted(kept, key=lambda s: s[0] - s[1]) if LONGEST_FIRST else kept:
        for i in range(a, b):  # what is still free of it, as claim leaves it
            if not taken[i]:
                if i > a and not taken_before and out[-1][1] == i:
                    out[-1][1] = i + 1
                else:
                    out.append([i, i + 1, k])
            taken_before, taken[i] = taken[i], True
    out.sort()
    joined = out[:1]
    for a, b, k in out[1:]:
        if k == joined[-1][2] == "address" and not any(c.isalnum() for c in text[joined[-1][1]:a]):
            joined[-1][1] = b
        else:
            joined.append([a, b, k])
    return joined


def right(row, spans):
    text, out = row["text"], []
    pieces = [(*y.score.whole_words(text, a, b), k) for a, b, k in resolve(text, spans)]
    for e in row["entities"]:
        need = [i for i in range(e["start"], e["end"]) if text[i].isalnum()]
        inside = lambda i, j: any(k == e["label"] and a <= i and j < b for a, b, k in pieces)
        out.append(inside(need[0], need[-1]) if e["label"] == "address" else all(inside(i, i) for i in need))
    return out


def main(half, runs):
    names, got = [], []
    for run in runs:
        name, files = run.split("=", 1)
        found = {}
        for path in files.split(","):
            for p in map(json.loads, open(path, encoding="utf-8")):
                found.setdefault(p["id"], []).extend((s[0], s[1], KIND[s[2]]) for s in p["spans"] if s[2] in KIND
                                                     and s[3] >= (y.STOCK if len(s) == 4 else 0))
        names.append(name)
        got.append(found)
    lines = []
    for lang in y.score.LANGS:
        rows = [json.loads(x) for x in open(y.italian.CORPUS / f"{lang}-{half}.jsonl", encoding="utf-8")]
        rows = [r for r in rows if all(r["id"] in found for found in got)]
        if not rows:
            continue
        base = first = None
        for name, found in zip(names, got):
            rec = [y.record(r, found[r["id"]]) for r in rows]
            whole = [v for r in rows for v in right(r, found[r["id"]])]
            base, first = base or rec, first or whole
            lines.append([lang, name, *y.cells(rec, base), y.score.pct(sum(whole), len(whole)),
                          f"{sum(b > a for a, b in zip(first, whole))}/{sum(a > b for a, b in zip(first, whole))}"])
    print(y.score.table(["texts", "", "names", "addresses", "harmless /100", "found: gained/lost/cut", "right",
                         "right: gained/lost"], lines))


if __name__ == "__main__":
    main(sys.argv[1], [a for a in sys.argv[2:] if a != "--longest"])
