"""What is chosen, on the `choose` halves only: python3 choose.py > choose.md, then decisions.json by hand.

Thresholds: address of the model alone, whole in one span, mean of the six pairs, among those that mark at most the
budget of the harmless words, six pairs together (as in ../m3). One threshold: the lowest. Two: the most addresses;
within half a point, the fewest harmless words. Then every variant with rules and model together, and what each
expression of shapes.yaml gives.
"""
import numpy

import variants as v
from variants import PAIRS, Address

HIGH = [i / 100 for i in range(5, 100, 5)] + [.54]
LOW = (.01, .02, .03, .05, .1, .2, .3)
files = {p: Address(p, "choose") for p in PAIRS}


def alone(high, low):
    one, hit, n = [], 0, 0
    for f in files.values():
        m = f.reading(high, low)["address"]
        one.append(numpy.mean([m[x["words"]].all() for x in f.values if x["kind"] == "address"]))
        hit, n = hit + m[f.c.harmless].sum(), n + len(f.c.harmless)
    return 100 * numpy.mean(one), 100 * hit / n


def together(way, *variant):
    one, harmless = [], []
    for f in files.values():
        got, names, *_ = f.states(f.together_with(way, *variant))
        one.append(100 * names.count("one span") / len(names))
        harmless.append(100 * got["harmless"]["address"].mean())
    return one, harmless


show = lambda x: " ".join(f"{y:.1f}" for y in x)
if __name__ == "__main__":
    one = {t / 100: alone(t / 100, t / 100) for t in range(1, 100)}
    two = {(h, l): alone(h, l) for h in HIGH for l in LOW if l <= h}
    chosen = {}
    for budget in (1, 2, 3):
        t = min(t for t, (_, h) in one.items() if h <= budget)
        fit = {k: x for k, x in two.items() if x[1] <= budget}
        best = max(x[0] for x in fit.values())
        k = min((k for k, x in fit.items() if x[0] >= best - .5), key=lambda k: fit[k][1])
        chosen[budget] = t, k
        print(f"budget {budget}: one threshold {t}: {one[t][0]:.1f} at {one[t][1]:.2f}; two {k}: "
              f"{two[k][0]:.1f} at {two[k][1]:.2f} (most: {best:.1f})\n")
    high, low = chosen[3][1]
    print("| rules, model, shapes | one span, mean | " + ", ".join(PAIRS) + " | harmless/100 |\n|---|---|---|---|")
    for x in ((.54, .54, False), (chosen[2][0],) * 2 + (False,), (chosen[3][0],) * 2 + (False,), (high, low, False),
              (.54, .54, True), (chosen[3][0],) * 2 + (True,), (high, low, True), (high, low, False, True)):
        got, harmless = together("P-b", *x)
        print(f"| {x} | {numpy.mean(got):.1f} | {show(got)} | {show(harmless)} |", flush=True)
    entry = v.entry
    for i, f in enumerate(files.values()):
        for n, p in enumerate(entry(PAIRS[i])["patterns"]):
            v.entry = lambda pair: {"patterns": [q for q in entry(pair)["patterns"] if pair != PAIRS[i] or q != p]}
            f.shaped = None
            _, names, *_ = f.states(f.together_with("P-b", high, low, True))
            print(f"\nwithout {PAIRS[i]} {p['name']}: {100 * names.count('one span') / len(names):.1f}")
            f.shaped = None
