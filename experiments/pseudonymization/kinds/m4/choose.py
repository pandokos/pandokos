"""Everything that is chosen, on the `choose` halves only: python3 choose.py > choose.md, then decisions.json by hand.

Prints the curves; the rules of choice are in README.md. Nothing of the `measure` halves is read.
"""
import json

import numpy

from halves import PAIRS, m3_out
from stack import FINDINGS, ONE_EACH, SHARED, File, count

GRID = [*(i / 100 for i in range(1, 100)), .995, .999]
LEAST = (0, .1, .2, .3, .35, .4, .5, .6)
A = json.loads((m3_out() / "thresholds.json").read_text())


def pct(x):
    return f"{100 * x:.1f}"


def main():
    curve, words = {t: numpy.zeros(4) for t in GRID}, 0
    per_kind, tried, phones, unions = {}, {}, {}, {}
    n_values = 0
    for pair in PAIRS:
        f = File(pair, "choose")
        words += len(f.c.harmless)
        n_values += len(f.values)
        for t in GRID:
            got = count(f, f.reading_b(t))
            curve[t] += got["harmless"]["all"].sum(), got["any"].sum(), got["generic"].sum(), 0
        a = count(f, f.reading_a(A))
        curve.setdefault("A", numpy.zeros(4))
        curve["A"] += a["harmless"]["all"].sum(), a["any"].sum(), a["generic"].sum(), 0
        kinds = numpy.array([v["kind"] for v in f.values])
        for way in ("P-a", "P-b", "N"):
            for least in LEAST if way != "N" else (0,):
                got = count(f, f.masks(f.findings(way, 1, least)))
                s = tried.setdefault((way, least), numpy.zeros(3))
                s += got["harmless"]["all"].sum(), got["any"].sum(), got["strict"].sum()
                for k in FINDINGS:
                    r = per_kind.setdefault((way, least, pair, k), [0, 0, 0])
                    r[0] += int(got["harmless"].get(k, numpy.zeros(1)).sum())
                    r[1] += int(got["strict"][kinds == k].sum())
                    r[2] += int((kinds == k).sum())
            for lenient in (1, 2):
                got = count(f, f.masks(f.findings(way, lenient, 0)))
                s = phones.setdefault((way, lenient), numpy.zeros(4))
                other = numpy.array([k != "phone" for k in kinds])
                s += (got["harmless"].get("phone", numpy.zeros(1)).sum(), got["strict"][~other].sum(), (~other).sum(),
                      got["touched"][other][:, FINDINGS.index("phone")].sum())
        f_words = len(f.c.harmless)
        print(pair, "harmless words", f_words, flush=True)
    print("\n## Reading B: one threshold on the sum of all labels (and A for comparison)\n")
    print("| t | harmless/100 | whole under anything | whole, right kind or shared |\n|---|---|---|---|")
    for t, (h, w, g, _) in curve.items():
        print(f"| {t} | {100 * h / words:.2f} | {pct(w / n_values)} | {pct(g / n_values)} |")
    print("\n## Rules alone: minimum score\n\n| design | least | harmless/100 | whole under anything | right kind |\n|---|---|---|---|---|")
    for (way, least), (h, w, g) in tried.items():
        print(f"| {way} | {least} | {100 * h / words:.2f} | {pct(w / n_values)} | {pct(g / n_values)} |")
    print("\n## The same by pair and kind: harmless words marked, right kind %, at each minimum score\n")
    print("| design | pair | kind | " + " | ".join(map(str, LEAST)) + " |\n|" + "---|" * (3 + len(LEAST)))
    for way in ("P-a", "P-b"):
        for pair in PAIRS:
            for k in FINDINGS:
                got = [per_kind[way, x, pair, k] for x in LEAST]
                if any(g[0] or g[1] for g in got):
                    print(f"| {way} | {pair} | {k} | " + " | ".join(f"{h}; {pct(g / max(n, 1))}" for h, g, n in got) + " |")
    print("\n## Phones: leniency\n\n| design | leniency | harmless words | found % | values of other kinds touched |\n|---|---|---|---|---|")
    for (way, x), (h, g, n, o) in phones.items():
        print(f"| {way} | {x} | {int(h)} | {pct(g / n)} | {int(o)} |")


if __name__ == "__main__":
    main()
