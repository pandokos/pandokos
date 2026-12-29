"""Could the model alone buy the same by lowering its threshold? MULTI=... STOCK=... python budget.py

The threshold of the model alone is lowered, on it-choose, until it marks as many harmless words as the model with the
module; then both are measured once on it-measure. "Street patterns" and "lists" are as in families.py.
"""
import importlib
import json

y = importlib.import_module("yield")
STREET = frozenset({"street, number", "street, capitals"})
WAYS = {"street patterns": STREET, "lists": frozenset(y.families.LISTS), "everything": frozenset(y.families.ADD)}


def main():
    lists = y.italian.product_lists()
    rows, sums = {}, {}
    for half in ("choose", "measure"):
        got = y.load(half)["sum"][1]
        rows[half] = [json.loads(x) for x in open(y.italian.CORPUS / f"it-{half}.jsonl", encoding="utf-8")]
        sums[half] = {r["id"]: got[r["id"]] for r in rows[half]}

    def alone(half):
        return [y.score.record(r, *y.score.chars(r["text"], sums[half][r["id"]], "A+P")) for r in rows[half]]

    def with_module(half, on):
        out = []
        for r in rows[half]:
            spans = y.of_sums(r["text"], sums[half][r["id"]])
            out.append(y.record(r, [(a, b, k) for a, b, s, k in spans if s >= .5],
                                y.families.find(r["text"], spans, lists, on | frozenset(y.families.REMOVE))))
        return out

    def line(name, t, rec):
        k, n = y.score.false_rate(rec, t)
        return [name, t, *(y.score.pct(*y.score.found(rec, x, t)) for x in ("person", "address")), f"{100 * k / n:.2f}"]

    lines, choose, measure = [], alone("choose"), alone("measure")
    lines.append(line("the model alone", .09, measure))
    for name, on in WAYS.items():
        k, n = y.score.false_rate(with_module("choose", on), .5)
        t = next(i / 1000 for i in range(1, 91) if y.score.false_rate(choose, i / 1000)[0] <= k)
        lines.append(line(f"the model + {name}", .5, with_module("measure", on)))
        lines.append(line(f"the model alone, threshold {t} (same harmless words on it-choose, {100 * k / n:.2f})", t, measure))
    print(y.score.table(["it-measure", "t", "names", "addresses", "harmless /100"], lines))


if __name__ == "__main__":
    main()
