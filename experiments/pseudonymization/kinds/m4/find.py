"""Findings of every rule source on one file, kept with their scores: python3 find.py PAIR HALF. Prints counts only."""
import json
import sys
import time
from collections import Counter

from halves import M4, rows
from rules import sources

pair, half = sys.argv[1:]
every, seen, took = sources(pair), Counter(), Counter()
out = {name: [] for name in every}
for row in rows(pair, half):
    for name, find in every.items():
        began = time.perf_counter()
        got = find(row["text"])
        took[name] += time.perf_counter() - began
        out[name].append(got)
        seen[name] += len(got)
(M4 / f"rules-{pair}-{half}.json").write_text(json.dumps(out))
print(pair, half, {n: f"{seen[n]} findings, {1000 * took[n] / len(out[n]):.2f} ms a text" for n in every})
