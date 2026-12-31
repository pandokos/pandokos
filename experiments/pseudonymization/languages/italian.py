"""Can a multilingual model with the Italian rules and lists take the place of the Italian model of the product?

    MULTI=folder RIZZO_IT=folder python3 italian.py read KEY   # the tokens of a model on the four Italian sets
    MULTI=folder python3 italian.py                            # the tables, on standard output

The spans are built by recognizer/app/engine.py and go through ../rules.py with the lists of the product, as in
v0.7. A model other than the product's has its scores moved by a constant added to their logit, chosen on
it-choose only: the most names found among the shifts that mark no more harmless words there than the product's
model. holdout.jsonl and final.jsonl of test/recognizer/corpus are only measured: nothing of a row is printed.
"""
import json
import math
import os
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
sys.path[:0] = [str(HERE), str(HERE.parent), str(ROOT / "recognizer" / "app")]
sys.dont_write_bytecode = True

import engine  # noqa: E402
import limits  # noqa: E402
import rules  # noqa: E402
import score  # noqa: E402
from run import CORPUS  # noqa: E402

KEYS = ("rizzo-it", "horizon-base", "rizzo-full")
SHIFTS = [i / 4 for i in range(17)]
SETS = {"it-choose": CORPUS / "it-choose.jsonl", "it-measure": CORPUS / "it-measure.jsonl",
        "holdout": ROOT / "test/recognizer/corpus/holdout.jsonl", "final": ROOT / "test/recognizer/corpus/final.jsonl"}
# What each label of horizon-base is for the contract; the labels of Rizzo are those engine.py knows.
HORIZON = {"PERSON": "person", "STREET_ADDRESS": "address", "POSTCODE": "address", "LOCATION": "address",
           "AGE": None, "DATE": None}
build_spans = engine.spans


def corpus(name):
    with open(SETS[name], encoding="utf-8", newline="\n") as f:
        return [json.loads(line) for line in f]


def tokens_path(key):
    return Path(os.environ["MULTI"]) / "predictions" / f"italian-{key}.json"


def read(key):
    """Keeps (start, end, label, score) of every token, as engine.py has them before it builds the spans."""
    folder = os.environ["RIZZO_IT"] if key == "rizzo-it" else str(Path(os.environ["MULTI"]) / "m" / key)
    engine.spans = lambda text, tokens, floor: tokens
    model = engine.Engine(folder, 2, limits.PART_CHARS, limits.PART_OVERLAP, limits.PART_TOKENS, limits.FLOOR)
    out = {name: {row["id"]: model.analyse(row["text"]) for row in corpus(name)} for name in SETS}
    tokens_path(key).write_text(json.dumps(out), encoding="utf-8")


def moved(value, shift):
    value = min(max(value, 1e-12), 1 - 1e-12)
    return 1 / (1 + math.exp(-(math.log(value / (1 - value)) + shift)))


def product_lists():
    folder = ROOT / "internal/modules/pseudonymization/names/data"
    table = lambda f: [line.split("\t") for line in (folder / f).read_text(encoding="utf-8").split("\n")[:-1]]
    return rules.Lists({"first": [r[0] for r in table("first.txt")], "last": [r[0] for r in table("last.txt")],
                        "comuni": [r[0] for r in table("towns.txt")],
                        "vocab": {w: int(n) for w, n in table("common.txt")}})


def ruled(text, spans, lists):
    """rules.find, keeping for each word whether it is part of an address, as golden.py does."""
    seen = {}

    def watch(frame, event, _):
        if event == "return" and frame.f_code is rules.find.__code__:
            seen.update(zip(frame.f_locals["marks"], frame.f_locals["place"]))

    sys.setprofile(watch)
    out = rules.find(text, spans, lists)
    sys.setprofile(None)
    return [(a, b, "address" if seen[a, b] else "person") for a, b, _ in out]


def records(rows, tokens, shift, lists, kinds):
    """The rows as score.py counts them, after the rules; kinds are those of the spans given to the rules."""
    out = []
    for row in rows:
        text = row["text"]
        moved_tokens = [(a, b, label, moved(v, shift) if shift else v) for a, b, label, v in tokens[row["id"]]]
        spans = [(s.start, s.end, s.score) for s in build_spans(text, moved_tokens, limits.FLOOR) if s.kind in kinds]
        covered, kind = [0.0] * len(text), [None] * len(text)
        for a, b, k in ruled(text, spans, lists):
            for i in range(*score.whole_words(text, a, b)):
                covered[i], kind[i] = 1.0, k
        out.append(score.record(dict(row, lang="it"), covered, kind))
    return out


def rate(rec):
    k, n = score.false_rate(rec, .5)
    return k / n


def mcnemar(a, b):
    """Two-sided exact p-value of a values found only by one and b only by the other."""
    n = a + b
    return 1.0 if not n else min(1.0, 2 * sum(math.comb(n, i) for i in range(min(a, b) + 1)) / 2 ** n)


def cell(k, n):
    return f"{score.interval(k, n)} ({k}/{n})"


def report(title, kinds, lists, rows, tokens):
    print(f"### {title}\n")
    original = engine.kind
    shifts, results, grid = {"rizzo-it": 0.0}, {}, []
    for key in KEYS:
        engine.kind = (lambda label: HORIZON.get(label, "other")) if key == "horizon-base" else original
        if key == "rizzo-it":
            budget = rate(records(rows["it-choose"], tokens[key]["it-choose"], 0, lists, kinds))
        else:
            tried = []
            for shift in SHIFTS:
                rec = records(rows["it-choose"], tokens[key]["it-choose"], shift, lists, kinds)
                tried.append((shift, score.found(rec, "person", .5), rate(rec)))
            within = [t for t in tried if t[2] <= budget]
            best = max(within, key=lambda t: (t[1][0], -t[0])) if within else tried[0]
            shifts[key] = best[0]
            grid += [[key, f"{s:.2f}", score.pct(*names), f"{100 * r:.2f}", "chosen" if s == best[0] else ""]
                     for s, names, r in tried]
            if not within:
                print(f"No shift of the grid keeps {key} within the budget; shift 0 is shown.\n")
        for name in SETS:
            results[key, name] = records(rows[name], tokens[key][name], shifts[key], lists, kinds)
    engine.kind = original
    print(f"Budget on it-choose (rizzo-it + rules + lists): {100 * budget:.2f}% of the harmless words.\n")
    print("Shift of the logit, on it-choose only (names found, percent marked by mistake):\n")
    print(score.table(["model", "shift", "names", "marked by mistake", ""], grid))

    for name in list(SETS)[1:]:
        print(f"#### {name}\n")
        lines = []
        for key in KEYS:
            rec = results[key, name]
            false = score.false_rate(rec, .5)
            city = [r for r in rec if r["city"]]
            lines.append([key, f"{shifts[key]:.2f}", cell(*score.found(rec, "person", .5)),
                          cell(*score.found(rec, "address", .5)), cell(*false),
                          score.pct(sum(1 in r["harmless"] for r in city), len(city))])
        print(score.table(["model", "shift", "names", "addresses", "marked by mistake", "city rows marked"], lines))
        tags = sorted({t for r in results["rizzo-it", name] for k, ts, _, _ in r["entities"] if k == "person" for t in ts})
        styles = sorted({r["style"] for r in results["rizzo-it", name]})
        splits = [(t, lambda ts, style, t=t: t in ts) for t in tags]
        splits += [("text " + s, lambda ts, style, s=s: style == s) for s in styles]
        lines = []
        for label, keep in splits:
            got = [score.found(results[key, name], "person", .5, keep) for key in KEYS]
            lines.append([label, got[0][1]] + [score.pct(*g) for g in got])
        print(score.table(["names", "n", *KEYS], lines))

    print("#### Names, paired with rizzo-it (exact McNemar)\n")
    lines = []
    for name in list(SETS)[1:]:
        flags = {key: [v >= .5 for r in results[key, name] for k, _, v, _ in r["entities"] if k == "person"]
                 for key in KEYS}
        for key in KEYS[1:]:
            only_new = sum(x and not y for x, y in zip(flags[key], flags["rizzo-it"]))
            only_it = sum(y and not x for x, y in zip(flags[key], flags["rizzo-it"]))
            lines.append([name, key, only_new, only_it, f"{mcnemar(only_new, only_it):.2g}"])
    print(score.table(["set", "model", "found only by it", "found only by rizzo-it", "p"], lines))


def main():
    rows = {name: corpus(name) for name in SETS}
    tokens = {key: json.loads(tokens_path(key).read_text(encoding="utf-8")) for key in KEYS}
    lists = product_lists()
    print("## Italian: a multilingual model with the rules and lists of v0.7\n")
    report("Spans of every kind the engine returns, as the product does", ("person", "address", "other"), lists, rows, tokens)
    report("Spans of person and address only", ("person", "address"), lists, rows, tokens)


if __name__ == "__main__":
    if sys.argv[1:2] == ["read"]:
        read(sys.argv[2])
    else:
        main()
