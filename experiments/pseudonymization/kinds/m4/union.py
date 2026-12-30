"""Choices that only show with rules and model together, on the `choose` halves: python3 union.py T_B > union.md"""
import json
import sys

import numpy

from choose import A
from halves import PAIRS
from stack import FINDINGS, File, count

T = float(sys.argv[1])
out, over, words, n = {}, {}, 0, 0
for pair in PAIRS:
    f = File(pair, "choose")
    words, n = words + len(f.c.harmless), n + len(f.values)
    kinds = numpy.array([v["kind"] for v in f.values])
    for reading, spans in (("A", f.spans(f.reading_a(A))), (f"B {T}", f.spans(f.reading_b(T)))):
        settings = [(w, 1, s, False) for w in ("P-a", "P-b") for s in (0, .1, .2, .35, .4)]
        settings += [(w, 2, .35, False) for w in ("P-a", "P-b")] + [("P-b", 1, .35, True)]
        settings += [("N", 1, 0, False), ("N", 2, 0, False), ("N", 1, 0, True)]
        for way, lenient, least, keep in settings:
            got = count(f, f.together(f.findings(way, lenient, least), spans, keep))
            key = reading, way, lenient, least, "keep" if keep else "union"
            s = out.setdefault(key, numpy.zeros(5))
            s += (got["harmless"]["all"].sum(), got["any"].sum(), got["generic"].sum(), got["strict"].sum(),
                  got["touched"].sum())
            share = {k: h.mean() for k, h in got["harmless"].items() if k != "all"}
            over.setdefault(key, []).extend(f"{pair} {k} {100 * x:.1f}" for k, x in share.items() if x > .03)
print("| reading | design | leniency | least score | overlap | harmless/100 | whole under anything | right or shared kind "
      "| right kind | kinds touching a value | kinds over 3 harmless in 100 |\n|" + "---|" * 11)
for key, (h, w, g, s, t) in out.items():
    print("| " + " | ".join(map(str, key)) + f" | {100 * h / words:.2f} | {100 * w / n:.1f} | {100 * g / n:.1f} | "
          f"{100 * s / n:.1f} | {t / n:.2f} | {', '.join(over[key]) or 'none'} |")
