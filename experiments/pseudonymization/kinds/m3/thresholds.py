"""One threshold for each group, chosen on `choose`: python3 thresholds.py > thresholds.md

As in ../../languages/score.py: the lowest threshold of the grid 0.01, 0.02 ... 0.99 at which the group marks at most
1% of the harmless words, the six pairs together; one budget for every group. A value is found when every letter
and digit is in a marked word. A value that is also of another kind (`also`) counts as found when either kind
marks it. These are numbers of the half used to choose, not results.
"""
import json

import numpy

from common import ANSWERS, FINAL, OUT, PAIRS, PROPOSED, Corpus, accepted, share, table

GRID = [i / 100 for i in range(1, 100)]
BUDGET = .01
C = Corpus()
N = len(C.harmless)
counted = [v for v in C.values if not v["optional"]]


def marks(name, groups, t, chosen):
    """The words that a group marks at threshold t."""
    if name == "address":
        return C.spans(t, groups)[0]
    if name == "place":
        return C.spans(chosen["address"], groups, t)[2]
    return C.score(groups[name]) >= t


def calibrate(groups):
    chosen, marked = {}, {}
    for name in sorted(groups, key=lambda x: x != "address"):
        chosen[name] = None
        if not groups[name]:
            continue
        for t in GRID:
            m = marks(name, groups, t, chosen)
            if m[C.harmless].sum() <= BUDGET * N:
                chosen[name], marked[name] = t, m
                break
    return chosen, marked


def group_of(kind, groups):
    """The group of a grouping that answers for a kind of the data."""
    if groups is FINAL:
        return next(name for name, kinds in ANSWERS.items() if kind in kinds)
    return kind


def found(values, groups, marked):
    k = 0
    for v in values:
        names = {group_of(x, groups) for x in accepted(v)}
        k += bool(v["words"]) and all(any(marked[x][w] for x in names if x in marked) for w in v["words"])
    return share(k, len(values))


def harmless(mask, p=None):
    hit = mask[C.harmless]
    if p is not None:
        hit = hit[C.harmless_pair == p]
    return f"{100 * hit.mean():.2f}"


def split_table(groups, chosen, marked, names):
    lines = []
    for name, group, keep in names:
        of = [v for v in counted if keep(v)]
        if not of:
            continue
        lines.append([name, chosen.get(group) or "-", len(of), found(of, groups, marked),
                      *(found([v for v in of if v["pair"] == p], groups, marked) for p in PAIRS),
                      harmless(marked[group]) if group in marked else "-",
                      *(harmless(marked[group], i) if group in marked else "-" for i in range(len(PAIRS)))])
    return table(["kind", "t", "n", "found all", *(f"found {p}" for p in PAIRS), "harmless/100 all",
                  *(f"h {p}" for p in PAIRS)], lines)


def by_kind(groups, kinds):
    return [(k, group_of(k, groups), lambda v, k=k: v["kind"] == k) for k in kinds]


def everything(marked, label):
    any_ = numpy.zeros(len(C.words) + 1, bool)
    for m in marked.values():
        any_ |= m
    whole = sum(bool(v["words"]) and any_[v["words"]].all() for v in counted)
    print(f"{label}: all groups together mark {harmless(any_)} harmless words in 100 ("
          + ", ".join(f"{p} {harmless(any_, i)}" for i, p in enumerate(PAIRS))
          + f"); {share(whole, len(counted))}% of the values are whole under some group.\n")


print("# Thresholds on `choose` (not results)\n")
for label, groups in (("Proposed grouping", PROPOSED), ("Grouping of the measure", FINAL)):
    chosen, marked = calibrate(groups)
    print(f"## {label}\n")
    everything(marked, label)
    print(split_table(groups, chosen, marked, by_kind(groups, PROPOSED)))
    if groups is not FINAL:
        continue
    json.dump(chosen, open(OUT / "thresholds.json", "w"), indent=1)
    print("## By code\n")
    codes = sorted({(v["kind"], v["code"]) for v in counted})
    print(split_table(groups, chosen, marked, [(f"{k}: {c}", group_of(k, groups),
                                                lambda v, k=k, c=c: v["kind"] == k and v["code"] == c)
                                               for k, c in codes]))
    print("## Bare, mistyped and text forms\n")
    keeps = [("bare", lambda v: "bare" in v["tags"]), ("not bare", lambda v: "bare" not in v["tags"]),
             ("mistyped", lambda v: "mistyped" in v["tags"]),
             *((f, lambda v, f=f: v["form"] == f) for f in ("conversation", "structured", "mixed"))]
    lines = []
    for kind in PROPOSED:
        of = [v for v in counted if v["kind"] == kind]
        lines.append([kind] + [f"{found([v for v in of if keep(v)], groups, marked)} "
                               f"({sum(map(keep, of))})" for _, keep in keeps])
    print(table(["kind", *(n for n, _ in keeps)], lines))
    print("## What each group marks among the values of other kinds, % of those values with a marked word\n")
    lines = []
    for name in groups:
        if name not in marked:
            continue
        got = []
        for kind in PROPOSED:
            of = [v for v in counted if kind not in ANSWERS[name] and v["kind"] == kind
                  and not set(v["also"]) & set(ANSWERS[name])]
            if of:
                r = sum(bool(v["words"]) and marked[name][v["words"]].any() for v in of) / len(of)
                if r >= .05:
                    got.append((r, kind))
        lines.append([name, chosen[name], ", ".join(f"{k} {100 * r:.0f}" for r, k in sorted(got, reverse=True))])
    print(table(["group", "t", "other kinds touched (5% or more)"], lines))
    print("## Planted harmless words marked, per 100 of the category\n")
    cats = sorted(set(C.category) - {"not planted"})
    lines = [[name, *(f"{100 * marked[name][C.harmless][C.category == c].mean():.1f}" for c in cats),
              f"{100 * marked[name][C.harmless][C.negative].mean():.2f}"]
             for name in groups if name in marked]
    print(table(["group", *cats, "texts with no value"], lines))

chosen, marked = calibrate(FINAL)
any_ = numpy.zeros(len(C.words) + 1, bool)
for m in marked.values():
    any_ |= m
print("## For information: each kind at 0.5, and under any group at the chosen thresholds\n")
lines = []
at_half = {}
for name, group in FINAL.items():
    at_half[name] = marks(name, FINAL, .5, {"address": .5})
for kind in PROPOSED:
    of = [v for v in counted if v["kind"] == kind]
    name = group_of(kind, FINAL)
    whole = sum(bool(v["words"]) and any_[v["words"]].all() for v in of)
    lines.append([kind, name, found(of, FINAL, at_half), harmless(at_half[name]), share(whole, len(of))])
print(table(["kind", "group", "found @0.5", "harmless/100 @0.5", "whole under any group at chosen t"], lines))
everything(at_half, "All groups at 0.5")

print("## Groupings tried and not taken, each with its own threshold at the same budget\n")
TRIED = {
    "card and bank_account as one": (("CREDIT_CARD", "CREDIT_CARD_CVV", "BANK_ACCOUNT"), ("card", "bank_account")),
    "bank_account without CREDIT_CARD": (("BANK_ACCOUNT",), ("bank_account",)),
    "date without DATE_OF_BIRTH": (("DATE",), ("date", "birth_date")),
    "birth_date without AGE": (("DATE_OF_BIRTH",), ("birth_date",)),
    "code and VEHICLE_ID": ((*FINAL["code"], "VEHICLE_ID"), ("tax_code", "vat", "identity_document", "vehicle")),
    "vehicle reading DRIVER_LICENSE too": (("VEHICLE_ID", "DRIVER_LICENSE"), ("vehicle",)),
    "code without MEDICAL_ID and LICENSE_NUMBER": (("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE"),
                                                    ("tax_code", "vat", "identity_document")),
    "account and secret as one": (("USERNAME", "ACCOUNT_ID", "PASSWORD", "SECRET"), ("account", "secret")),
    "network_address without DEVICE_ID": (("IP_ADDRESS", "MAC_ADDRESS"), ("network_address",)),
}
lines = []
for name, (group, kinds) in TRIED.items():
    for t in GRID:
        m = C.score(group) >= t
        if m[C.harmless].sum() <= BUDGET * N:
            break
    for kind in kinds:
        of = [v for v in counted if v["kind"] == kind]
        each = [share(sum(bool(v["words"]) and m[v["words"]].all() for v in x), len(x)) for x in
                [of, *([v for v in of if v["pair"] == p] for p in PAIRS)]]
        lines.append([name, t, kind, *each, harmless(m)])
print(table(["tried", "t", "kind", "found all", *(f"found {p}" for p in PAIRS), "harmless/100"], lines))
