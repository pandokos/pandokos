"""The tables of the trial, with the counting of ../../languages/score.py:

    python compare.py lg=OUT sm=OUT [--ours horizon-base.jsonl] [--trial-a measure-torch.jsonl] [--examples ours:lg]

lg, sm: files of analyze.py. --ours: the token predictions of ../../languages/run.py (our decoding, A+P at 0.09).
--trial-a: the file of ../a/analyze.py (threshold 0.3). --examples A:B lists values found by A and not found by B.
"""
import argparse
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "a"))
import report as trial_a  # noqa: E402  (its mapping of analyzer results to the scorer)

score = trial_a.score


def spans_of(path, key):
    return {p["id"]: p[key] for p in map(json.loads, open(path, encoding="utf-8"))}


def coverage(row, entity, marked):
    """whole, part or none of the letters and digits of a value"""
    needed = [i for i in range(entity["start"], entity["end"]) if row["text"][i].isalnum()]
    hit = sum(marked[i] for i in needed)
    return "whole" if hit == len(needed) else "part" if hit else "none"


def main():
    p = argparse.ArgumentParser()
    p.add_argument("runs", nargs="+")
    p.add_argument("--ours")
    p.add_argument("--trial-a")
    p.add_argument("--examples", action="append", default=[])
    p.add_argument("--count", type=int, default=40)
    a = p.parse_args()
    rows = score.read_rows("measure")

    runs = {}  # name -> (threshold, records, marked characters by id)

    def add(name, t, predictions, records, tokens):
        missing = [r["id"] for r in rows if r["id"] not in predictions]
        assert not missing, (name, len(missing))
        marked = {r["id"]: [v >= t for v in score.chars(r["text"], tokens(r["id"]), "A+P")[0]] for r in rows}
        runs[name] = (t, records, marked)

    if a.ours:
        got = spans_of(a.ours, "tokens")
        add("ours", .09, got, score.records_of(rows, got, "A+P"), got.__getitem__)
    files = ([("ours-presidio", a.trial_a)] if a.trial_a else []) + [x.split("=", 1) for x in a.runs]
    for name, path in files:
        got = spans_of(path, "spans")
        add(name, .3, got, trial_a.records(rows, got, False),
            lambda i, got=got: [[s, e, v * (k == "PERSON"), v * (k in trial_a.ADDRESS), 0]
                                for s, e, k, v in got[i] if k == "PERSON" or k in trial_a.ADDRESS])

    header = ["run", "kind"] + list(score.LANGS) + ["mean", "worst", "right kind"]
    for label in ("person", "address"):
        lines = []
        for name, (t, records, _) in runs.items():
            counts = score.by_language(records, label, t)
            worst = min(counts, key=lambda x: counts[x][0] / counts[x][1])
            lines.append([name, label] + [score.pct(*counts[x]) for x in score.LANGS]
                         + [score.pct(score.mean(counts)), f"{worst} {score.pct(*counts[worst])}",
                            score.pct(score.mean(score.by_language(records, label, t, right=True)))])
        print(score.table(header, lines))

    lines = []
    for name, (t, records, _) in runs.items():
        by_lang = [score.pct(*score.false_rate([r for r in records if r["lang"] == x], t)) for x in score.LANGS]
        lines.append([name] + by_lang + [score.pct(*score.false_rate(records, t))])
    print(score.table(["harmless /100"] + list(score.LANGS) + ["all"], lines))

    for label in ("person", "address"):
        print(f"{label}: whole / in part / not at all (percent, mean of languages); "
              "any overlap = whole + part, a LOOSER count than the scorer's")
        lines = []
        for name, (t, _, marked) in runs.items():
            got = {x: {"whole": 0, "part": 0, "none": 0} for x in score.LANGS}
            for row in rows:
                for e in row["entities"]:
                    if e["label"] == label:
                        got[row["lang"]][coverage(row, e, marked[row["id"]])] += 1
            share = lambda c, keys: sum(c[k] for k in keys) / sum(c.values())
            mean = lambda keys: score.pct(sum(share(c, keys) for c in got.values()) / len(got))
            total = {k: sum(c[k] for c in got.values()) for k in ("whole", "part", "none")}
            lines.append([name, mean(["whole"]), mean(["part"]), mean(["none"]), mean(["whole", "part"])]
                         + [score.pct(share(got[x], ["whole", "part"])) for x in score.LANGS]
                         + [f"{total['whole']}/{total['part']}/{total['none']}"])
        print(score.table(["run", "whole", "part", "none", "any overlap (looser)"]
                          + [f"overlap {x}" for x in score.LANGS] + ["counts w/p/n"], lines))

    lines = []
    styles = ("as-written", "lower", "upper")
    for label in ("person", "address"):
        for name, (t, records, _) in runs.items():
            lines.append([name, label] + [score.pct(*score.found(records, label, t, lambda tags, st, s=s: st == s))
                                          for s in styles])
    print("by the case of the text (percent, five languages pooled)")
    print(score.table(["run", "kind", *styles], lines))

    for pair in a.examples:
        first, second = pair.split(":")
        for label in ("person", "address"):
            got = []
            for row in rows:
                for e in row["entities"]:
                    if e["label"] != label:
                        continue
                    one = coverage(row, e, runs[first][2][row["id"]])
                    two = coverage(row, e, runs[second][2][row["id"]])
                    if one == "whole" and two != "whole":
                        got.append((row, e, two))
            print(f"## {label}: whole in {first}, not in {second}: {len(got)}")
            for lang in score.LANGS:
                mine = [g for g in got if g[0]["lang"] == lang]
                for row, e, how in mine[:: max(1, len(mine) // (a.count // 5))][: a.count // 5]:
                    mark = runs[second][2][row["id"]]
                    covered = "".join(c if mark[i] else "_" for i, c in enumerate(row["text"]))[e["start"]:e["end"]]
                    print(f"{lang} [{how}] {row['text']!r} -> {row['text'][e['start']:e['end']]!r} seen {covered!r}")


if __name__ == "__main__":
    main()
