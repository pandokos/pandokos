"""Findings of each way on every input, written to G_OUT/findings.json. Prints aggregate counts only."""
import json

from common_g import ENTITY, OUT, analyze, engine, go, six
from inputs import sets
from p1 import build
from v07 import find

engines = {"P0": engine(six(), ["it"]), "P1": engine(build(), ["it"]), "P1v": engine(build(True), ["it"])}
data = sets()
out, seen = {}, {}
for name, rows in data.items():
    missing = list({t for _, t, _, _ in rows} - seen.keys())
    v07 = go([(str(n), t) for n, t in enumerate(missing)])
    for n, t in enumerate(missing):
        seen[t] = {w: [[x.start, x.end, ENTITY[x.entity_type]] for x in analyze(a, t)] for w, a in engines.items()}
        seen[t]["N-go"] = [[x["start"], x["end"], x["kind"]] for x in v07[str(n)]["all"]]
        seen[t]["N-py"] = [list(m) for m in find(t)]
    out[name] = [seen[t] for _, t, _, _ in rows]
    print(name, len(rows), "texts;", sum(f["N-go"] != f["N-py"] for f in out[name]), "where the port differs from Go",
          flush=True)
json.dump(out, open(OUT / "findings.json", "w"))
