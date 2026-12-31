"""Counts of every configuration on one file: python3 measure.py PAIR [HALF]. Settings: decisions.json. Prints no text.

Writes M4_OUT/counts-PAIR-HALF.pkl, for report.py.
"""
import json
import pickle
import sys

import numpy

from halves import HERE, M4, rows
from stack import File, count

D = json.loads((HERE / "decisions.json").read_text())
# name of a configuration -> design, leniency, minimum score
RULES = {"P-a": ("P-a", D["leniency"], D["least_score"]), "P-b": ("P-b", D["leniency"], D["least_score"]),
         "N": ("N", D["leniency"], 0), "P-a any score": ("P-a", D["leniency"], 0),
         "P-b any score": ("P-b", D["leniency"], 0), "P-b leniency 2": ("P-b", 2, D["least_score"]),
         "N leniency 2": ("N", 2, 0), "P-b+module": ("P-b+module", D["leniency"], D["least_score"])}


def main(pair, half="measure"):
    f = File(pair, half)
    texts = rows(pair, half)
    names = json.loads((M4 / f"templates-{pair}-{half}.json").read_text())
    values = []
    for i, row in enumerate(texts):
        values += [{"kind": e["label"], "code": e["code"], "tags": e.get("tags", []), "form": row["form"],
                    "also": e.get("also", []), "template": t, "pair": pair}
                   for e, t in zip(row["entities"], names[i]) if not e.get("optional")]
    assert [v["kind"] for v in values] == [v["kind"] for v in f.values]
    form_of = numpy.array([r["form"] for r in texts] + ["-"])[f.text_of[f.c.harmless]]
    models = {"A": f.reading_a(D["reading_a"]), "B": f.reading_b(D["reading_b"]),
              "B strict": f.reading_b(D["reading_b_strict"])}
    out = {}

    def keep(name, masks):
        got = count(f, masks)
        got["harmless"] = {k: {x: int(h[form_of == x].sum()) for x in set(form_of)} for k, h in got["harmless"].items()}
        runs = f.runs(masks["address"]) if "address" in masks else []
        run_of = numpy.zeros(f.n + 1, int)
        for i, (a, b) in enumerate(runs):
            run_of[a:b] = i + 1
        seen = [set(run_of[v["words"]].tolist()) - {0} for v in f.values if v["kind"] == "address"]
        got["shared address"] = sum(any(r in s for j, s in enumerate(seen) if j != i) for i, x in enumerate(seen) for r in x)
        out[name] = got

    for m, masks in models.items():
        keep(("model", m), masks)
    for name, (way, lenient, least) in RULES.items():
        if name == "P-b+module" and pair != "it-IT":
            continue
        findings = f.findings(way, lenient, least)
        keep((name, "rules"), f.masks(findings))
        for m, masks in models.items():
            keep((name, m), f.together(findings, f.spans(masks)))
    size = {x: int((form_of == x).sum()) for x in set(form_of)}
    with open(M4 / f"counts-{pair}-{half}.pkl", "wb") as file:
        pickle.dump({"values": values, "harmless": size, "ways": out}, file)
    print(pair, half, len(values), "values,", sum(size.values()), "harmless words,", len(out), "configurations")


if __name__ == "__main__":
    main(*sys.argv[1:])
