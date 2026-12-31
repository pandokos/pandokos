"""What the model calls each kind, what it marks among harmless words, and what each grouping would change.

python3 confusion.py > confusion.md      (after infer.py)
"""
from collections import Counter

import numpy

from common import PAIRS, PROPOSED, Corpus, accepted, share, table

C = Corpus()
LABELS = C.labels
ALL = tuple(LABELS)
POINTS = (.5, .1)


def covered(values, group, t):
    s = C.score(group)
    return sum(bool(v["words"]) and s[v["words"]].min() >= t for v in values)


def group_of(kind):
    return PROPOSED["address"] + PROPOSED["place"] if kind == "address" else PROPOSED[kind]


counted = [v for v in C.values if not v["optional"]]
KINDS = list(PROPOSED)
top = numpy.concatenate([C.probs, 1 - C.probs.sum(1, keepdims=True)], 1).argmax(1)
NAMES = [*LABELS, "none"]


def shares(values, n=4):
    got = Counter(NAMES[top[t]] for v in values for t in v["tokens"])
    total = sum(got.values())
    out = [f"{k} {100 * c / total:.0f}" for k, c in got.most_common(n) if k != "none" and c / total >= .03]
    return ", ".join(out), share(got["none"], total)


def best_label(values, t):
    return max(LABELS, key=lambda x: (covered(values, (x,), t), C.score((x,))[[w for v in values for w in v["words"]]].sum()))


def confusion_line(head, values, kind):
    labels, none = shares(values)
    n = len(values)
    line = [*head, n, labels, none]
    group = group_of(kind)
    for t in POINTS:
        best = best_label(values, t)
        line += [f"{best} {share(covered(values, (best,), t), n)}", share(covered(values, group, t), n),
                 share(covered(values, ALL, t), n)]
    return line


HEAD = ["n", "top label of the tokens, %", "none %"] + [f"{x} @{t}" for t in POINTS
                                                       for x in ("best single", "proposed group", "any label")]

print("# Confusion on the `choose` halves\n\nPercent. `top label`: the most probable of the 29 labels or none, over "
      "the tokens of the values. `whole`: share of values with every letter and digit in a word that reaches the "
      "threshold (0.5 and 0.1, fixed, not chosen). The group of `address` here is STREET_ADDRESS, POSTCODE and "
      "LOCATION. Optional values are left out.\n")
for kind in KINDS:
    print(f"## {kind}\n")
    of = [v for v in counted if v["kind"] == kind]
    lines = [confusion_line([p, "all"], [v for v in of if v["pair"] == p], kind) for p in PAIRS
             if any(v["pair"] == p for v in of)]
    codes = sorted({v["code"] for v in of})
    if len(codes) > 1:
        lines += [confusion_line([p, code], [v for v in of if v["pair"] == p and v["code"] == code], kind)
                  for code in codes for p in PAIRS if any(v["pair"] == p and v["code"] == code for v in of)]
    lines.append(confusion_line(["all six", "all"], of, kind))
    for name, keep in [("bare", lambda v: "bare" in v["tags"]), ("not bare", lambda v: "bare" not in v["tags"]),
                       ("mistyped", lambda v: any(x == "mistyped" for x in v["tags"])),
                       *((f, lambda v, f=f: v["form"] == f) for f in ("conversation", "structured", "mixed"))]:
        got = [v for v in of if keep(v)]
        if got:
            lines.append(confusion_line(["all six", name], got, kind))
    print(table(["pair", "code or split", *HEAD], lines))

print("## Cross marking: values of each kind (rows) wholly covered by each label alone at 0.5, six pairs, %\n")
lines = []
for kind in KINDS:
    of = [v for v in counted if v["kind"] == kind]
    got = sorted(((covered(of, (x,), .5) / len(of), x) for x in LABELS), reverse=True)
    lines.append([kind, len(of), ", ".join(f"{x} {100 * r:.1f}" for r, x in got if r >= .02),
                  share(covered(of, ALL, .5), len(of))])
print(table(["kind", "n", "labels that cover 2% or more", "any"], lines))

print("## What changes when a label enters or leaves a proposed group\n\nShare of values wholly covered at 0.5 "
      "and 0.1. Only changes of 0.5 points or more at either threshold, over the six pairs; per pair in brackets "
      "at 0.5 (it, GB, US, fr, de, es).\n")
lines = []
for kind in KINDS:
    of = [v for v in counted if v["kind"] == kind]
    group = group_of(kind)
    for label in LABELS:
        other = tuple(x for x in group if x != label) if label in group else (*group, label)
        base = [covered(of, group, t) / len(of) for t in POINTS]
        new = [covered(of, other, t) / len(of) for t in POINTS]
        if max(abs(a - b) for a, b in zip(base, new)) < .005:
            continue
        per = []
        for p in PAIRS:
            x = [v for v in of if v["pair"] == p]
            per.append(f"{100 * (covered(x, other, .5) - covered(x, group, .5)) / len(x):+.0f}" if x else "-")
        lines.append([kind, ("minus " if label in group else "plus ") + label,
                      *(f"{100 * a:.1f} -> {100 * b:.1f}" for a, b in zip(base, new)), " ".join(per)])
print(table(["kind", "change", "@0.5", "@0.1", "per pair"], lines))

harmless = C.harmless
N = len(harmless)
categories = sorted(set(C.category))
totals = Counter(C.category)
planted_total = N - totals["not planted"]
print("## Harmless words marked by each label (probability of that label alone >= 0.5), six pairs\n\n"
      f"{N} harmless words, {planted_total} of them inside planted harmless values, "
      f"{int(C.negative.sum())} in texts with no value. Words of each category: "
      + ", ".join(f"{c} {totals[c]}" for c in categories) + ".\n")
lines = []
for label in (*LABELS, "ANY"):
    hit = C.score((label,) if label != "ANY" else ALL)[harmless] >= .5
    by = Counter(C.category[hit])
    lines.append([label, int(hit.sum()), f"{100 * hit.sum() / N:.2f}",
                  *(f"{100 * hit[C.harmless_pair == p].mean():.2f}" for p in range(len(PAIRS))),
                  int(hit[C.negative].sum()),
                  ", ".join(f"{c} {k} ({100 * k / totals[c]:.0f}%)" for c, k in by.most_common(5))])
lines.sort(key=lambda x: -x[1])
print(table(["label", "words", "per 100", *(f"{p} /100" for p in PAIRS), "in texts with no value",
             "top categories: words (share of the category)"], lines))
