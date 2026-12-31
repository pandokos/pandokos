"""Trial 4, the verdict: python3 verdict.py choose|measure > verdict-<half>.md

`choose` also sets the bars and writes them in verdict.json; `measure` reads them. Needs cases.py and infer.py.
known: the highest bar of GRID that keeps 99 of 100 names that are also ordinary words, all languages and writings together
        (the grid went down to 0.001 at first: no bar there does it, so it was extended, on `choose`).
balanced: the bar with the highest sum of names kept and ordinary uses released.
similar: the lowest bar that at most 1 of 100 ordinary words one slip from a name reaches.
"""
import json
import sys
from collections import defaultdict

import numpy

from common import LANGS, LIST, OUT, PERSON, corpus, key, labels, product_words, table

GRID = (.00001, .00002, .00005, .0001, .0002, .0005, .001, .002, .003, .005, .01, .02, .03, .05, .07, .1, .15, .2, .3, .4, .5, .6, .7, .8, .9, .95, .99)
KINDS = ("name", "ordinary", "invented", "rare", "right", "slip", "other", "near")


def load(half):
    out = []
    for lang in LANGS:
        cases = [json.loads(x) for x in open(OUT / f"cases-{lang}-{half}.jsonl", encoding="utf-8")]
        scores = numpy.concatenate([numpy.load(p) for p in sorted(OUT.glob(f"scores-{lang}-{half}-*.npy"))])
        assert len(cases) == len(scores), lang
        for c, s in zip(cases, scores):
            out.append({**c, "lang": lang, "p": float(s[PERSON]), "top": labels()[int(s.argmax())] if s.max() >= .5 else "none"})
    return out


def auc(high, low):
    """How often a case of `high` scores over one of `low`; a tie counts half."""
    high, low = numpy.array(high), numpy.sort(low)
    return ((numpy.searchsorted(low, high, "left") + numpy.searchsorted(low, high, "right")) / 2 / len(low)).mean()


def reached(rows, t):
    return 100 * numpy.mean([x["p"] >= t for x in rows]) if rows else float("nan")


def spread(rows, r, group, t, draws=1000):
    """95% interval of the share that reaches t, drawing whole groups (words, or sentences) and not cases."""
    by = defaultdict(list)
    for x in rows:
        by[x[group]].append(x["p"] >= t)
    k, n = (numpy.array([f(v) for v in by.values()], float) for f in (sum, len))
    at = r.integers(0, len(k), (draws, len(k)))
    low, high = numpy.percentile(100 * k[at].sum(1) / n[at].sum(1), (2.5, 97.5))
    return f"{low:.1f}-{high:.1f}"


def main(half):
    rows = load(half)
    of = defaultdict(list)
    for x in rows:
        of[x["kind"]].append(x)
        of[x["kind"], x["writing"]].append(x)
        of[x["kind"], x["lang"]].append(x)
        of[x["kind"], x["writing"], x["lang"]].append(x)
    if half == "choose":
        bars = {"known": max((t for t in GRID if reached(of["name"], t) >= 99), default=GRID[0]),
                "balanced": max(GRID, key=lambda t: reached(of["name"], t) - reached(of["ordinary"], t)),
                "similar": min((t for t in GRID if reached(of["near"], t) <= 1), default=GRID[-1])}
        (OUT / "verdict.json").write_text(json.dumps(bars) + "\n")
    bars = json.loads((OUT / "verdict.json").read_text())
    known, balanced, similar = bars["known"], bars["balanced"], bars["similar"]
    print(f"# Trial 4, `{half}`; bars: known {known}, balanced {balanced}, similar {similar}\n\n## The person probability at the pointed word\n")
    writings = {k: list(dict.fromkeys(x["writing"] for x in of[k])) for k in KINDS}
    lines = []
    for k in KINDS:
        for w in writings[k]:
            rs = of[k, w]
            p = [x["p"] for x in rs]
            lines.append([k, w, len(rs), len({x["word"] for x in rs}), *(f"{v:.3f}" for v in numpy.percentile(p, (1, 5, 25, 50, 75, 95, 99))),
                          *(f"{reached(rs, t):.1f}" for t in (.01, .09, .5))])
    print(table(["kind", "writing", "cases", "words", "p1", "p5", "p25", "median", "p75", "p95", "p99", "% at 0.01", "% at 0.09", "% at 0.5"], lines))
    print("## Every bar, %: names kept, ordinary uses released; slips confirmed, ordinary words taken for a slip\n")
    print(table(["bar", "names kept", "names kept, lower", "ordinary released", "ordinary released, lower-case word", "invented and rare kept", "slips confirmed", "slips confirmed, lower",
                 "near words taken"],
                [[t, *(f"{v:.1f}" for v in (reached(of["name"], t), reached(of["name", "lower"], t), 100 - reached(of["ordinary"], t), 100 - reached(of["ordinary", "lower-case word"], t),
                                              reached(of["invented"] + of["rare"], t), reached(of["slip"], t), reached(of["slip", "lower"], t),
                                              reached(of["near"], t)))] for t in GRID]))
    print(f"separation (how often one scores over the other): name over ordinary {auc([x['p'] for x in of['name']], [x['p'] for x in of['ordinary']]):.4f}, "
          f"slip over near {auc([x['p'] for x in of['slip']], [x['p'] for x in of['near']]):.4f}, "
          f"slip over other name {auc([x['p'] for x in of['slip']], [x['p'] for x in of['other']]):.4f}\n")
    r = numpy.random.default_rng(4)
    print("## At the frozen bars, by language\n\nIntervals: 95%, drawing whole words.\n")
    lines = []
    for lang in (*LANGS, "all"):
        get = lambda k: of[k] if lang == "all" else of[k, lang]
        lines.append([lang] + [f"{reached(get(k), t):.1f} ({spread(get(k), r, 'word', t)})" for k, t in
                               (("name", known), ("invented", known), ("rare", known))]
                     + [f"{100 - reached(get('ordinary'), known):.1f}"]
                     + [f"{reached(get(k), similar):.1f} ({spread(get(k), r, 'word', similar)})" for k in ("right", "slip", "other", "near")])
    print(table(["lang", "name kept", "invented kept by the bar alone", "rare kept by the bar alone", "ordinary use released", "right name seen",
                 "slip confirmed", "other name seen", "near word taken"], lines))
    print("By writing, % that reaches the bar\n")
    print(table(["kind", "writing", "bar", *LANGS, "all"], [
        [k, w, t, *(f"{reached(of[k, w, x], t):.1f}" for x in LANGS), f"{reached(of[k, w], t):.1f}"] for k in KINDS for w in writings[k]
        for t in ((known, balanced) if k in ("name", "ordinary", "invented", "rare") else (similar,))]))
    lost = [x for x in of["name"] if x["p"] < known]
    print(f"names lost: {len(lost)} of {len(of['name'])}, from {len({x['template'] for x in lost})} of {len({x['template'] for x in of['name']})} sentences and "
          f"{len({x['word'] for x in lost})} of {len({x['word'] for x in of['name']})} words; interval by sentence, kept {spread(of['name'], r, 'template', known)}")
    tops = defaultdict(int)
    for x in lost:
        tops[x["top"]] += 1
    print(f"what the model reads there instead: {dict(tops)}\n")
    # which words are ordinary: the oracle (the cases), or a list that somebody would really have
    print("## The rule of the contract: a name unless the word is in a list of ordinary words and under the bar\n\n"
          "Every word of these cases listed: only the columns of invented and rare change, they are all kept.\n")
    common = product_words("common")
    lines = []
    for bar in (known, balanced):
        for name, has, langs in (("no list: the bar alone", lambda x: True, LANGS), ("Italian list of v0.7", lambda x: x["word"] in common, ("it",))):
            for lang in langs:
                left = lambda k: 100 * numpy.mean([has(x) and x["p"] < bar for x in of[k, lang]])
                lines.append([bar, name, lang, f"{100 - left('name'):.1f}", f"{left('ordinary'):.1f}", f"{100 - left('right'):.1f}",
                              f"{100 - left('invented'):.1f}", f"{100 - left('rare'):.1f}"])
    print(table(["bar", "list", "lang", "names kept", "ordinary uses released", "names of Faker kept", "invented kept", "rare kept"], lines))

    single = set()  # the places of a first name or surname alone; elsewhere the other part stands beside
    for lang in LANGS:
        for row in corpus(lang, half):
            single.update((row["id"], q["start"]) for e in row["entities"] if e["label"] == "person" and len(e["parts"]) == 1 for q in e["parts"])
    marked = {(lang, key(w)) for lang in LANGS for w in LIST["words"][f"{lang}-{half}"]}
    print("## What makes a name hard: alone or beside its other part, a name somebody would call ordinary or a frequent word that Faker has as a name\n")
    lines = []
    for w in writings["name"]:
        for title, hard in (("alone", True), ("beside its other part", False)):
            for name, own in (("chosen by hand", True), ("Faker and frequent", False)):
                rs = [x for x in of["name", w] if ((x["template"], x["start"]) in single) == hard and ((x["lang"], x["word"]) in marked) == own]
                lines.append([w, title, name, len(rs), *(f"{reached(rs, t):.1f}" for t in (known, balanced))])
    print(table(["writing", "place", "word", "names", f"kept at {known}", f"kept at {balanced}"], lines))
    # the values of the corpus that whoever wrote it marked as ordinary words: every form of text, nothing inserted
    print("## The same bars on the persons of the corpus tagged as ordinary words, % kept (names)\n")
    lines = []
    for lang in LANGS:
        p = defaultdict(list)
        for row in corpus(lang, half):
            for e in row["entities"]:
                for q in e.get("parts", []) if e["label"] == "person" else []:
                    if ("word" if q["part"] == "given" else "surname-word") in e["tags"]:
                        p[row["style"]].append(row["person"][q["start"]:q["end"]].max())
        every = [x for v in p.values() for x in v]
        lines.append([lang, len(every)] + [f"{100 * numpy.mean([x >= t for x in v]):.1f}" for t in (known, balanced)
                                              for v in (every, p["as-written"], p["lower"])])
    print(table(["lang", "names", *(f"{w}, {t}" for t in (known, balanced) for w in ("all", "as written", "lower"))], lines))


if __name__ == "__main__":
    main(sys.argv[1])
