"""What do the Italian rules and lists do to texts in another language?

    MULTI=folder python3 crossed.py LANG...   # reads the model horizon-base on LANG-measure and prints a table

The model alone is at its calibrated threshold (0.09); with the rules its scores are moved as italian.py chose (0.75).
In the third line the module may only add: an address that the model finds, at the same moved scores, stays an address.
Nothing is tuned here.
"""
import os
import sys
from pathlib import Path

import italian as it
import score

ALONE, SHIFT, KINDS = .09, .75, ("person", "address", "other")


def adding(rows, tokens, lists):
    """The Italian module, with the addresses of the model kept."""
    out = []
    for row, ruled in zip(rows, it.records(rows, tokens, SHIFT, lists, KINDS)):
        text, kept = row["text"], [0.0] * len(row["text"])
        moved = [(a, b, label, it.moved(v, SHIFT)) for a, b, label, v in tokens[row["id"]]]
        for s in it.build_spans(text, moved, it.limits.FLOOR):
            if s.kind == "address" and s.score >= .5:
                for i in range(*score.whole_words(text, s.start, s.end)):
                    kept[i] = 1.0
        model = score.record(row, kept, ["address"] * len(text))
        ruled["harmless"] = [max(a, b) for a, b in zip(ruled["harmless"], model["harmless"])]
        ruled["entities"] = [(k, tags, max(a, b), same or b >= .5) for (k, tags, a, same), (_, _, b, _)
                             in zip(ruled["entities"], model["entities"])]
        out.append(ruled)
    return out


def main(langs):
    build = it.engine.spans
    it.engine.spans = lambda text, tokens, floor: tokens
    model = it.engine.Engine(str(Path(os.environ["MULTI"]) / "m" / "horizon-base"), 2, it.limits.PART_CHARS,
                             it.limits.PART_OVERLAP, it.limits.PART_TOKENS, it.limits.FLOOR)
    lists, lines = it.product_lists(), []
    it.engine.kind = lambda label: it.HORIZON.get(label, "other")
    for lang in langs:
        rows = [it.json.loads(line) for line in open(it.CORPUS / f"{lang}-measure.jsonl", encoding="utf-8")]
        predicted = score.predictions("horizon-base")
        alone = [score.record(r, *score.chars(r["text"], predicted[r["id"]], "A+P")) for r in rows]
        tokens = {r["id"]: model.analyse(r["text"]) for r in rows}
        for name, rec, t in (("model alone", alone, ALONE),
                             ("with the Italian module", it.records(rows, tokens, SHIFT, lists, KINDS), .5),
                             ("with a module that only adds", adding(rows, tokens, lists), .5)):
            lines.append([lang, name, it.cell(*score.found(rec, "person", t)), it.cell(*score.found(rec, "address", t)),
                          it.cell(*score.false_rate(rec, t))])
    it.engine.spans = build
    print(score.table(["text", "", "names", "addresses", "marked by mistake"], lines))


if __name__ == "__main__":
    main(sys.argv[1:])
