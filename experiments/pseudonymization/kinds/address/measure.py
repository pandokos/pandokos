"""Counts of every frozen variant on one half: python3 measure.py [HALF]. Prints and writes no text.

On `measure` it refuses to run if decisions.json, shapes.yaml or variants.py differ from the frozen ones
(ADDRESS_OUT/frozen.json, written by freeze.py). Writes ADDRESS_OUT/counts-HALF.pkl, for report.py.
"""
import json
import pickle
import sys

import numpy

from freeze import same
from halves import M4
from variants import HERE, OUT, PAIRS, Address, rows

VARIANTS = json.loads((HERE / "decisions.json").read_text())["variants"]


def one(pair, half):
    f, texts = Address(pair, half), rows(pair, half)
    names = json.loads((M4 / f"templates-{pair}-{half}.json").read_text())
    values = [{"kind": e["label"], "tags": e.get("tags", []), "form": row["form"], "template": t}
              for row, of in zip(texts, names) for e, t in zip(row["entities"], of) if not e.get("optional")]
    assert [v["kind"] for v in values] == [v["kind"] for v in f.values]
    form_of = numpy.array([r["form"] for r in texts] + ["-"])[f.text_of[f.c.harmless]]
    out = {}
    for name, (high, low, shapes, bridge) in VARIANTS.items():
        for way in ("P-b", "N"):
            masks = f.together_with(way, high, low, shapes, bridge)
            got, state, merged, wide = f.states(masks)
            out[name, way] = {
                "state": state, "merged": merged, "wide": wide, "generic": got["generic"], "by address": got["state"][:, 0] > 0,
                "harmless": {k: {x: int(got["harmless"][k][form_of == x].sum()) for x in set(form_of)} for k in ("address", "place", "all")}}
    size = {x: int((form_of == x).sum()) for x in set(form_of)}
    print(pair, half, len(values), "values,", sum(size.values()), "harmless words", flush=True)
    return {"values": values, "size": size, "ways": out}


if __name__ == "__main__":
    half = sys.argv[1] if sys.argv[1:] else "measure"
    if half == "measure" and not same():
        sys.exit("not the frozen files")
    with open(OUT / f"counts-{half}.pkl", "wb") as file:
        pickle.dump({p: one(p, half) for p in PAIRS}, file)
