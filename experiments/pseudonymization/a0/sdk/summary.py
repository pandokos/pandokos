"""Counts the readings of trial A0: for each SDK, protocol, variant and mode, what was read.

    python3 summary.py FILE.jsonl ...
"""
import collections
import json
import sys

counts = collections.Counter()
bad = []
for path in sys.argv[1:]:
    for line in open(path):
        r = json.loads(line)
        key = (r["sdk"], r["protocol"], r["variant"], r["mode"])
        ok = r["text"] == "ok"
        counts[key + ("ok" if ok else "NOT", "member " + r["member"])] += 1
        if not ok:
            bad.append((r["sdk"], r["mode"], r["name"], r["text"]))
for key, n in sorted(counts.items()):
    print(*key, n, sep="\t")
print("not ok:", len(bad))
for b in bad:
    print(*b, sep=" | ")
