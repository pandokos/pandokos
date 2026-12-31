"""One address, one span; a town alone, place or address: python3 address.py > address.md   (after thresholds.py)"""
import json
from collections import Counter

from common import FINAL, OUT, PAIRS, Corpus, share, table

C = Corpus()
chosen = json.load(open(OUT / "thresholds.json"))
text_of = [w[0] for w in C.words]
value_at = {w: v for v in C.values for w in v["words"]}
addresses = [v for v in C.values if v["kind"] == "address"]
places = [v for v in C.values if v["kind"] == "place"]


def state(v, marked, run_of):
    got = [marked[w] for w in v["words"]]
    if not any(got):
        return "missed"
    if not all(got):
        return "cut"
    return "one span" if len({run_of[w] for w in v["words"]}) == 1 else "several"


for label, t, place_t in (("chosen thresholds", chosen["address"], chosen["place"]), ("both 0.5", .5, .5)):
    marked, run_of, place = C.spans(t, FINAL, place_t)
    runs = {}
    for w in range(len(C.words)):
        if run_of[w]:
            runs.setdefault(int(run_of[w]), []).append(w)

    def beyond(v):
        inside = set(v["words"])
        return [w for r in {int(run_of[w]) for w in v["words"]} - {0} for w in runs[r] if w not in inside]

    print(f"## {label}: address {t}, place {place_t}\n")
    print("Address values. `extra`: share of the values whose span also takes words outside the value; `of which "
          "another value`: it takes words of another value.\n")
    splits = [("all six", lambda v: True)] + [(p, lambda v, p=p: v["pair"] == p) for p in PAIRS]
    splits += [(c, lambda v, c=c: v["code"] == c) for c in ("full", "street-only")]
    splits += [(x, lambda v, x=x: x in v["tags"]) for x in ("lines", "abbrev", "no-number", "no-city", "no-postcode",
                                                          "bare")]
    splits += [(f, lambda v, f=f: v["form"] == f) for f in ("conversation", "structured", "mixed")]
    lines = []
    for name, keep in splits:
        of = [v for v in addresses if keep(v)]
        if not of:
            continue
        got = Counter(state(v, marked, run_of) for v in of)
        extra = [beyond(v) for v in of]
        lines.append([name, len(of), *(share(got[x], len(of)) for x in ("one span", "several", "cut", "missed")),
                      share(sum(map(bool, extra)), len(of)),
                      share(sum(any(w in value_at for w in e) for e in extra), len(of))])
    print(table(["split", "n", "one span", "several", "cut", "missed", "extra", "of which another value"], lines))

    missing, total = Counter(), Counter()
    for v in addresses:
        if state(v, marked, run_of) in ("cut", "several"):
            for part, words in v["parts"]:
                total[part] += 1
                missing[part] += not all(marked[w] for w in words)
    print("Among values cut or in several spans, the parts not whole: "
          + ", ".join(f"{p} {missing[p]} of {total[p]}" for p in total) + ".\n")
    of_runs = Counter()
    for v in addresses:
        for r in {int(run_of[w]) for w in v["words"]} - {0}:
            of_runs[r] += 1
    together = sum(any(of_runs[int(run_of[w])] > 1 for w in v["words"] if run_of[w]) for v in addresses)
    print(f"Address values that share their span with another address value (two addresses, one tag): {together}.\n")
    over = Counter(value_at[w]["kind"] for v in addresses for w in set(beyond(v)) if w in value_at)
    print("Words taken beyond an address that belong to another value, by kind: "
          + (", ".join(f"{k} {n}" for k, n in over.most_common()) or "none") + ".\n")

    print("Place values. `address`: some word is in an address span (by the joining, or because the model reads it "
          "as street or postcode). `place`: every word is marked place and none address.\n")

    def where(v):
        if any(marked[w] for w in v["words"]):
            return "address"
        if all(place[w] for w in v["words"]):
            return "place"
        return "cut" if any(place[w] for w in v["words"]) else "missed"

    splits = [("all six", lambda v: True)] + [(p, lambda v, p=p: v["pair"] == p) for p in PAIRS]
    splits += [(c, lambda v, c=c: v["code"] == c) for c in ("city", "region", "country")]
    splits += [("bare", lambda v: "bare" in v["tags"])]
    splits += [(f, lambda v, f=f: v["form"] == f) for f in ("conversation", "structured", "mixed")]
    lines = []
    for name, keep in splits:
        of = [v for v in places if keep(v)]
        got = Counter(map(where, of))
        lines.append([name, len(of), *(share(got[x], len(of)) for x in ("place", "address", "cut", "missed"))])
    print(table(["split", "n", "place", "address", "cut", "missed"], lines))

print("## Address at other thresholds, for information\n")
lines = []
for t in (.05, .1, .2, .3, .4, chosen["address"], .7):
    marked, run_of, _ = C.spans(t, FINAL, chosen["place"])
    got = Counter(state(v, marked, run_of) for v in addresses)
    hit = marked[C.harmless]
    lines.append([t, share(got["one span"] + got["several"], len(addresses)), share(got["one span"], len(addresses)),
                  f"{100 * hit.mean():.2f}", f"{100 * hit[C.category == 'not planted'].mean():.2f}",
                  *(share(sum(state(v, marked, run_of) in ("one span", "several") for v in addresses if v["pair"] == p),
                          sum(v["pair"] == p for v in addresses)) for p in PAIRS)])
print(table(["t", "found whole", "one span", "harmless/100", "harmless/100 not planted", *PAIRS], lines))
