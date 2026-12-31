"""The people as the model returns them, from the outputs of ../m4: python3 spans.py choose|measure

Design P-b with reading A of ../m4 (rules and model together). Needs what ../m4 needs. Writes NAMES_OUT/spans-PAIR-HALF.json:
for each text the offsets of the runs of words marked as a person. No text is written.
"""
import json
import os
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUT = Path(os.environ.get("NAMES_OUT", "/tmp/pandokos-kinds/names-out"))
sys.path.insert(0, str(HERE.parent / "m4"))
from halves import PAIRS  # noqa: E402
from stack import File  # noqa: E402

D = json.loads((HERE.parent / "m4/decisions.json").read_text())


def main(half):
    for pair in PAIRS:
        f = File(pair, half)
        mask = f.together(f.findings("P-b", D["leniency"], D["least_score"]), f.spans(f.reading_a(D["reading_a"])))["person"]
        out = [[] for _ in f.c.texts]
        for a, b in f.runs(mask):
            text, start, _ = f.c.words[a]
            end = f.c.words[b - 1][2]
            out[text].append([start, end])
        (OUT / f"spans-{pair}-{half}.json").write_text(json.dumps(out))
        print(pair, half, sum(map(len, out)), "spans")


if __name__ == "__main__":
    main(sys.argv[1])
