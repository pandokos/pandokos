"""The words of every person as `known` candidates, through the contract: python3 verdicts.py PORT HALF

How many are judged a name, with `person` alone and with every kind: the difference is the words inside a longer
finding of another kind. A word here is a first name or a whole surname, as the texts mark them.
"""
import sys

from client import analyze, batches, every_kind
from collect import PAIRS, rows


def main(port, half):
    print("| | words | kept with `person` alone, % | with every kind, % | inside a longer finding | finding of another kind left on a name |\n|---|---|---|---|---|---|")
    for pair in PAIRS:
        language, country = pair.split("-")
        texts, count = [], [0, 0, 0, 0]
        for row in rows(pair, half):
            words = sorted((p["start"], p["end"]) for e in row["entities"] if e["label"] == "person" for p in e["parts"]
                           if any(c.isalpha() for c in row["text"][p["start"]:p["end"]]))
            if words:
                texts.append({"text": row["text"], "words": [{"start": a, "end": b, "mark": "known"} for a, b in words]})
        for some in batches(texts):
            ways = [analyze(port, [t["text"] for t in some], kinds, language, country, [t["words"] for t in some])
                    for kinds in (["person"], every_kind(port, country))]
            for t, alone, every in zip(some, *ways):
                for w, a, b in zip(t["words"], alone["verdicts"], every["verdicts"]):
                    over = [f for f in every["findings"] if f["start"] < w["end"] and w["start"] < f["end"] and f["kind"] != "person"]
                    count[0] += 1
                    count[1] += a == "name"
                    count[2] += b == "name"
                    count[3] += b == "name" and bool(over)
        n, a, b, left = count
        print(f"| {pair} | {n} | {100 * a / n:.1f} | {100 * b / n:.1f} | {a - b} | {left} |", flush=True)


if __name__ == "__main__":
    main(int(sys.argv[1]), sys.argv[2])
