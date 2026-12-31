"""What each family of the Italian rules yields, on two readings of the model.

    MULTI=folder STOCK=folder python yield.py {choose|measure} [LANG ...]      # default: it, then the others

MULTI/predictions/horizon-base.jsonl is written by ../../languages/run.py; STOCK/{choose,measure}.jsonl by
../a/analyze.py. Two bases: "sum" adds the probabilities of a kind (threshold 0.09), "stock" is what
HuggingFaceNerRecognizer returns at its default threshold (0.3). Only counts are printed.

"adding": what the model found stays, and the rules only add to it. "replacing": the output of the rules is the answer,
as in v0.7.
"""
import json
import math
import os
import sys
from pathlib import Path

sys.dont_write_bytecode = True
sys.path[:0] = [str(Path(__file__).resolve().parents[2] / "languages")]
import italian  # noqa: E402  (adds the folders of rules.py and engine.py to the path)
import score  # noqa: E402

import families  # noqa: E402

italian.engine.kind = lambda label: label
ADDRESS = ("STREET_ADDRESS", "POSTCODE", "LOCATION")
SUM, STOCK = .09, .3


def of_sums(text, tokens):
    """(start, end, score, kind); a score of one half or more means that the model found it. Under it the score is
    moved as italian.py chose for this model, for the rule that reads uncertain words."""
    scored = []
    for a, b, person, street, place in tokens:
        value = max(person, street + place)
        scored.append((a, b, "person" if person >= street + place else "address",
                       .5 + value / 2 if value >= SUM else min(italian.moved(value, .75), .49)))
    return [(s.start, s.end, s.score, s.kind) for s in italian.build_spans(text, scored, .05)]


def of_stock(text, spans):
    return [(a, b, 1. if s >= STOCK else min(s, .49), "person" if k == "PERSON" else "address")
            for a, b, k, s in sorted(spans) if k == "PERSON" or k in ADDRESS]


def load(half):
    read = lambda path, key: {p["id"]: p[key] for p in map(json.loads, open(path, encoding="utf-8"))}
    return {"sum": (of_sums, read(Path(os.environ["MULTI"]) / "predictions/horizon-base.jsonl", "tokens")),
            "stock": (of_stock, read(Path(os.environ["STOCK"]) / f"{half}.jsonl", "spans"))}


def record(row, spans, extra=()):
    """The row as score.py counts it, and how many letters of its values are covered. Spans come before extra."""
    text = row["text"]
    covered, kind = [0.0] * len(text), [None] * len(text)
    for a, b, k in (*spans, *extra):
        for i in range(*score.whole_words(text, a, b)):
            if not covered[i]:
                covered[i], kind[i] = 1.0, k
    out = score.record(row, covered, kind)
    out["letters"] = [sum(covered[i] > 0 for i in range(e["start"], e["end"]) if text[i].isalnum())
                      for e in row["entities"]]
    return out


def compare(before, after):
    """Values gained, lost, and covered less than before."""
    gained = lost = cut = 0
    for x, y in zip(before, after):
        for a, b, m, n in zip(x["entities"], y["entities"], x["letters"], y["letters"]):
            gained += b[2] > a[2]
            lost += a[2] > b[2]
            cut += n < m
    return gained, lost, cut


def cells(rec, base=None):
    out = [score.pct(*score.found(rec, k, .5)) for k in ("person", "address")]
    out.append(f"{100 * score.false_rate(rec, .5)[0] / score.false_rate(rec, .5)[1]:.2f}")
    return out + (["/".join(map(str, compare(base, rec)))] if base else ["-"])


def main(half, langs):
    lists, bases = italian.product_lists(), load(half)
    remove, every = frozenset(families.REMOVE), families.ALL
    head = ["", "names", "addresses", "harmless /100", "values gained/lost/cut"]
    for lang in langs:
        rows = [json.loads(x) for x in open(italian.CORPUS / f"{lang}-{half}.jsonl", encoding="utf-8")]
        for name, (reading, got) in bases.items():
            given = [(row, reading(row["text"], got[row["id"]])) for row in rows]
            differ = sum(not families.same_as_the_rules(row["text"], spans, lists) for row, spans in given)
            assert not differ, f"{differ} texts differ from rules.find"
            model = [[(a, b, k) for a, b, s, k in spans if s >= .5] for _, spans in given]
            base = [record(row, m) for (row, _), m in zip(given, model)]

            def adding(on):
                return [record(row, m, families.find(row["text"], spans, lists, on | remove))
                        for (row, spans), m in zip(given, model)]

            def replacing(on):
                return [record(row, families.find(row["text"], spans, lists, on)) for row, spans in given]

            lines = [["the model alone", *cells(base)]]
            for f in families.ADD:
                lines.append([f"+ {f}", *cells(adding(frozenset([f])), base)])
            lines.append(["+ all lists", *cells(adding(frozenset(families.LISTS)), base)])
            lines.append(["+ all", *cells(adding(every), base)])
            for f in families.ADD:
                lines.append([f"+ all, without {f}", *cells(adding(every - {f}), base)])
            lines.append(["+ all, without the lists", *cells(adding(every - set(families.LISTS)), base)])
            lines.append(["replacing, all (as v0.7)", *cells(replacing(every), base)])
            for f in families.REMOVE:
                lines.append([f"replacing, only: {f}", *cells(replacing(frozenset([f])), base)])
                lines.append([f"replacing, all without: {f}", *cells(replacing(every - {f}), base)])
            lines.append(["replacing, all without either", *cells(replacing(every - remove), base)])
            print(f"### {lang}-{half}, base: {name}\n\n{score.table(head, lines)}")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2:] or ["it", "en", "fr", "de", "es"])
