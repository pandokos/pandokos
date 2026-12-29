"""Score predictions with the functions of ../../languages/score.py: python report.py NAME=file ... [--t 0.09,0.3,0.5]

A span of type PERSON counts as a name; STREET_ADDRESS, POSTCODE and LOCATION count as an address. As in the
earlier measure, a value is found if all its letters and digits are covered by either kind, after each span is
widened to whole words. --raw leaves the spans as the analyzer returns them.
"""
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
LANGUAGES = Path(__file__).resolve().parent.parent.parent / "languages"
sys.path.insert(0, str(LANGUAGES))
import score  # noqa: E402

ADDRESS = ("STREET_ADDRESS", "POSTCODE", "LOCATION")


def records(rows, predictions, raw):
    if raw:
        score.whole_words = lambda text, start, end: (start, end)
    out = []
    for row in rows:
        if row["id"] not in predictions:
            continue
        tokens = [[a, b, s * (k == "PERSON"), s * (k in ADDRESS), 0]
                  for a, b, k, s in predictions[row["id"]] if k == "PERSON" or k in ADDRESS]
        out.append(score.record(row, *score.chars(row["text"], tokens, "A+P")))
    return out


def main(args):
    thresholds, raw, half = [0.09, 0.3, 0.5], False, "measure"
    files = []
    while args:
        a = args.pop(0)
        if a == "--t":
            thresholds = [float(x) for x in args.pop(0).split(",")]
        elif a == "--raw":
            raw = True
        elif a == "--half":
            half = args.pop(0)
        else:
            files.append(a.split("=", 1))
    rows = score.read_rows(half)
    header = ["run", "t"] + [f"names {x}" for x in score.LANGS] + ["names mean", "right kind"] \
        + [f"addr {x}" for x in score.LANGS] + ["addr mean", "right kind", "harmless /100"]
    lines = []
    for name, path in files:
        predictions = {p["id"]: p["spans"] for p in map(json.loads, open(path, encoding="utf-8"))}
        got = records(rows, predictions, raw)
        for t in thresholds:
            line = [name, t]
            for label in ("person", "address"):
                counts = score.by_language(got, label, t)
                right = score.by_language(got, label, t, right=True)
                line += [score.pct(*counts[x]) for x in score.LANGS] + [score.pct(score.mean(counts)),
                                                                        score.pct(score.mean(right))]
            line.append(score.pct(*score.false_rate(got, t)))
            lines.append(line)
    print(score.table(header, lines))


if __name__ == "__main__":
    main(sys.argv[1:])
