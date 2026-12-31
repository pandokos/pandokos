"""Does a bar near zero survive another build: python3 bar_builds.py > bar-builds.md      needs bar_infer.py bar with the other builds

The same cases, a sample of both halves, read by each build; nothing is chosen. A flip is a verdict that differs from the own
build's at the frozen bar of the language.
"""
import json

import numpy

from bar_infer import STEP
from bars import FOUND, load
from common import HALVES, LANGS, OUT, table


def main():
    bars = json.loads((OUT / "bars.json").read_text())["plain"]
    lines, detail = [], []
    for build in STEP:
        if build == "own" or not list(OUT.glob(f"bar-{build}-*.npz")):
            continue
        total = {}
        for lang in LANGS:
            pairs = [(x, y) for half in HALVES for x, y in zip(load(lang, half)[::STEP[build]], load(lang, half, build, STEP[build]), strict=True)]
            for kind, some in (("name", [p for p in pairs if p[0]["kind"] == "name"]), ("ordinary", [p for p in pairs if p[0]["kind"] == "ordinary"]),
                               ("as found", [p for p in pairs if p[0]["writing"] in FOUND])):
                a, b = (numpy.array([p[i]["p"] for p in some]) for i in (0, 1))
                up, down, was, now = ((a < bars[lang]) & (b >= bars[lang])).sum(), ((a >= bars[lang]) & (b < bars[lang])).sum(), (a >= bars[lang]).mean(), (b >= bars[lang]).mean()
                ratio = numpy.abs(numpy.log10(numpy.maximum(b, 1e-12) / numpy.maximum(a, 1e-12)))
                total.setdefault(kind, []).append((a, b, up, down, was, now, ratio))
                detail.append([build, lang, kind, len(some), up, down, f"{100 * was:.1f}", f"{100 * now:.1f}"])
        for kind, rows in total.items():
            n = sum(len(r[0]) for r in rows)
            ratio = 10 ** numpy.concatenate([r[6] for r in rows])
            up, down = sum(r[2] for r in rows), sum(r[3] for r in rows)
            lines.append([build, kind, n, up, down, f"{100 * (up + down) / n:.2f}", f"{100 * numpy.mean([r[4] for r in rows]):.1f}", f"{100 * numpy.mean([r[5] for r in rows]):.1f}",
                          *(f"{v:.3g}" for v in numpy.percentile(ratio, (50, 95, 100)))])
    print("# The same cases on other builds of the model\n")
    print(table(["build", "cases", "how many", "turned to a name", "turned to an ordinary word", "flips %", "a name, own build % (mean of the languages)", "a name, this build %",
                 "times apart: median", "95 in 100", "most"], lines))
    print(table(["build", "lang", "cases", "how many", "turned to a name", "turned to an ordinary word", "a name, own %", "a name, this build %"], detail))


if __name__ == "__main__":
    main()
