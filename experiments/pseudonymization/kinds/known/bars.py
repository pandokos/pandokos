"""One bar for each language: python3 bars.py choose|measure > bars-<half>.md      needs bar_cases.py and bar_infer.py bar

`choose` sets everything and writes it in bars.json; `measure` only reads it. A name is kept when its number reaches the bar, an ordinary
use is released when it does not. The bar of a language is the highest of GRID whose 95% interval of the names kept lies wholly at
99% or over, both when whole sentences and when whole words are drawn again (the lower end of each interval; the cases of one
sentence, or one word, are not independent). `no margin` is the highest that keeps 99% of the cases themselves.

Variants, all bound to the same rule:
  case      one bar for an occurrence that begins with a capital, one for lower case: the pair that releases most ordinary uses as
            the public texts have them; `case, all` the pair that releases most in all the writings, a third of them made upper case
  window    the highest number among the word before, the word and the word after
  beside    a name, whatever the number, when a word beside it is a known name part, or a title before it (Italian only: the
            product has no others); else the bar. The other part of the same name counts as known; around ordinary uses, scopes
            of 100 people are drawn
  list      released only when the word is also in a list of ordinary words: Italian, the product's; the others, a stand-in: the
            lower-case words found in two texts or more of the public sentences of `choose`, the text of the use left out
A variant earns its place if, on `choose`, it releases 5 points more than the plain bars of the uses as the public texts have
them, mean of the languages. (Set after a first run on `choose` had shown that all the writings together reward only the made ones.)
"""
import json
import re
import sys
from collections import Counter, defaultdict

import numpy

from common import LANGS, LIST, OUT, WORD, encyclopedia, finance, fold, key, parts, people, product_words, table
from cases import free_words

GRID = numpy.round(10 ** numpy.arange(-7, -.29, .05), 10)
COARSE = GRID[GRID <= .01]  # for the pairs of `case`
DRAWS, GOAL = 2000, .99
FOUND = ("lower-case word", "first of a sentence", "noun")  # as the public texts have them; the other writings are made
TITLE = re.compile(r"(?:^|[\W\d_])(?:sig\.?(?:ra|na)?|signor[ae]?|signorina|dott\.?(?:ssa)?|dottor(?:e|essa)?|dr\.?(?:ssa)?|"
                   r"prof\.?(?:ssa)?|professor(?:e|essa)?|avv\.?|avvocato|ing\.?|ingegnere?|geom\.?|geometra|arch\.?|architetto|rag\.?)[ \t]+$", re.I)  # scope/protect.go


def tokens(what, lang, half, build="own"):
    data = [numpy.load(p) for p in sorted(OUT.glob(f"{what}-{build}-{lang}-{half}-*.npz"))]
    counts, offsets, p = (numpy.concatenate([d[k] for d in data]) for k in ("counts", "offsets", "p"))
    ends = numpy.cumsum(counts)
    return [(offsets[e - n:e], p[e - n:e]) for e, n in zip(ends, counts)]


def highest(token, a, b):
    offsets, p = token
    on = (offsets[:, 0] < b) & (offsets[:, 1] > a)
    return float(p[on].max()) if on.any() else 0.0


def load(lang, half, build="own", step=1):
    with open(OUT / f"bar-{lang}-{half}.jsonl", encoding="utf-8") as f:
        cases = [json.loads(x) for x in f][::step]
    read = tokens("bar", lang, half, build)
    assert len(cases) == len(read), (lang, half, build)
    for c, t in zip(cases, read):
        words = [m.span() for m in WORD.finditer(c["text"])]
        before = next((w for w in reversed(words) if w[1] <= c["start"]), None)
        after = next((w for w in words if w[0] >= c["end"]), None)
        c["p"] = highest(t, c["start"], c["end"])
        c["near"] = max([c["p"], *(highest(t, *w) for w in (before, after) if w)])
        c["by"] = [key(c["text"][a:b]) for a, b in (w for w in (before, after) if w)]
        c["capital"] = c["text"][c["start"]].isupper()
        c["title"] = lang == "it" and bool(TITLE.search(c["text"][:c["start"]]))
        c["lang"] = lang
    return cases


def ordinary_list(lang):
    """word -> how many texts of `choose` have it in lower case, and in which (to leave the text of a use out)"""
    if lang == "it":
        return {w: (99, set()) for w in product_words("common")}
    texts = defaultdict(set)
    for row, a, b, how in free_words([*encyclopedia(lang, "choose"), *finance(lang, "choose")]):
        if how == "lower" or lang == "de" and how == "inside":
            texts[fold(row["text"][a:b])].add(row["id"])
    return {w: (len(v), v) for w, v in texts.items()}


class Kept:
    """Share kept of `names` at every bar, and its lower end, sentences and words drawn again."""

    def __init__(self, names, seed=1):
        self.n = len(names)
        self.draw = []
        for group in ("template", "word"):
            ids = {g: i for i, g in enumerate(sorted({x[group] for x in names}))}
            at = numpy.array([ids[x[group]] for x in names])
            r = numpy.random.default_rng(seed)
            weights = r.multinomial(len(ids), numpy.full(len(ids), 1 / len(ids)), DRAWS).astype(float)
            self.draw.append((at, weights, weights @ numpy.bincount(at, minlength=len(ids))))

    def interval(self, on):
        """on: cases x bars of 0/1 -> share, lower and upper end for each bar"""
        on = numpy.asarray(on, float).reshape(self.n, -1)
        low, high = [], []
        for at, weights, size in self.draw:
            sums = numpy.zeros((weights.shape[1], on.shape[1]))
            numpy.add.at(sums, at, on)
            share = weights @ sums / size[:, None]
            a, b = numpy.percentile(share, (2.5, 97.5), axis=0)
            low.append(a)
            high.append(b)
        return on.mean(0), numpy.minimum(*low), numpy.maximum(*high)


def reach(rows, bars, field="p"):
    return numpy.array([x[field] for x in rows])[:, None] >= numpy.asarray(bars)[None, :]


def choose_bar(names, field="p", always=None, margin=True):
    on = reach(names, GRID, field)
    if always is not None:
        on = on | numpy.asarray(always)[:, None]
    share, low, _ = Kept(names).interval(on)
    good = numpy.flatnonzero((low if margin else share) >= GOAL)
    return float(GRID[good.max()]) if len(good) else 0.0


def percent(v):
    return f"{100 * v:.1f}"


def cell(rows, bar, field="p", released=False):
    if not rows:
        return "-"
    on = reach(rows, [bar], field)
    share, low, high = Kept(rows).interval(~on if released else on)
    return f"{percent(share[0])} ({percent(low[0])}-{percent(high[0])})"


def known_beside(rows, lang, half):
    """Of each ordinary use, how often a word beside it is a known name part, in scopes of 100 people."""
    r = numpy.random.default_rng(7)
    folk = [{key(p) for name in person for p in parts(name)} for person in people(lang, half, "faker")]
    scopes = [set().union(*(folk[i] for i in r.choice(len(folk), 100, replace=False))) for _ in range(50)]
    return numpy.array([1.0 if x["title"] else numpy.mean([any(w in s for w in x["by"]) for s in scopes]) for x in rows])


def pick(rows, *kinds):
    return [x for x in rows if x["kind"] in kinds]


def main(half):
    rows = {lang: load(lang, half) for lang in LANGS}
    names = {lang: pick(rows[lang], "name") for lang in LANGS}
    uses = {lang: pick(rows[lang], "ordinary") for lang in LANGS}
    lists = {lang: ordinary_list(lang) for lang in LANGS}
    for lang in LANGS:
        for x in rows[lang]:
            n, where = lists[lang].get(x["word"], (0, set()))
            x["listed"] = n - (x.get("source") in where) >= 2
    all_names = [x for lang in LANGS for x in names[lang]]
    every = [x for lang in LANGS for x in uses[lang]]
    groups = {**names, "en-GB": [x for x in names["en"] if x["country"] == "en-GB"], "en-US": [x for x in names["en"] if x["country"] == "en-US"]}

    if half == "choose":
        chosen = {"plain": {g: choose_bar(v) for g, v in groups.items()}, "no margin": {g: choose_bar(v, margin=False) for g, v in groups.items()}}
        chosen["one"] = choose_bar(all_names)
        chosen["one no margin"] = choose_bar(all_names, margin=False)
        chosen["any name"] = {lang: choose_bar(pick(rows[lang], "right")) for lang in LANGS}
        chosen["window"] = {lang: choose_bar(names[lang], "near") for lang in LANGS}
        chosen["beside"] = {lang: choose_bar(names[lang], always=[x["beside"] or x["title"] for x in names[lang]]) for lang in LANGS}
        chosen["list"] = {lang: choose_bar(names[lang], always=[not x["listed"] for x in names[lang]]) for lang in LANGS}
        chosen["case"], chosen["case, all"] = {}, {}
        for lang in LANGS:
            kept = Kept(names[lang])
            upper = numpy.array([x["capital"] for x in names[lang]])[:, None]
            on = reach(names[lang], COARSE)
            use_upper = numpy.array([x["capital"] for x in uses[lang]])[:, None]
            free = ~reach(uses[lang], COARSE)
            real = numpy.array([x["writing"] in FOUND for x in uses[lang]])[:, None]
            count = [((free & use_upper & w).sum(0), (free & ~use_upper & w).sum(0)) for w in (real, True)]
            best = [(-1, -1, 0.0, 0.0)] * 2
            for i, bar in enumerate(COARSE):  # a fixed bar for capitals, every bar for lower case
                _, least, _ = kept.interval(numpy.where(upper, on[:, i:i + 1], on))
                for j in numpy.flatnonzero(least >= GOAL):
                    asfound, whole = (int(up[i] + low[j]) for up, low in count)
                    for k, score in enumerate(((asfound, whole), (whole, asfound))):
                        best[k] = max(best[k], (*score, float(bar), float(COARSE[j])))
            chosen["case"][lang], chosen["case, all"][lang] = best[0][2:], best[1][2:]
        (OUT / "bars.json").write_text(json.dumps(chosen, indent=1) + "\n")
    chosen = json.loads((OUT / "bars.json").read_text())
    plain = chosen["plain"]

    print(f"# One bar for each language, `{half}`\n\n## Cases\n")
    print(table(["lang", "names", "name words", "sentences", "ordinary uses", "words", "of them as found", "names beside their other part %"],
                [[g, len(names[g]), len({x["word"] for x in names[g]}), len({x["template"] for x in names[g]}), len(uses[g]), len({x["word"] for x in uses[g]}),
                  sum(x["writing"] in FOUND for x in uses[g]), percent(numpy.mean([x["beside"] for x in names[g]]))] for g in LANGS]))
    print("## The bars\n")
    print(table(["lang", "bar", "no margin", "one for all", "one, no margin", "case: capital, lower", "case, all", "window", "beside", "list", "from any name of Faker"],
                [[g, f"{plain[g]:.2g}", f"{chosen['no margin'][g]:.2g}", f"{chosen['one']:.2g}", f"{chosen['one no margin']:.2g}",
                  *(", ".join(f"{x:.2g}" for x in chosen[k].get(g, ())) for k in ("case", "case, all")), *(f"{chosen[k][g]:.2g}" if g in chosen[k] else "" for k in ("window", "beside", "list", "any name"))]
                 for g in groups]))
    for title, bar in (("the bar of the language", lambda g: plain[g]), ("no margin", lambda g: chosen["no margin"][g]), ("one bar for all", lambda g: chosen["one"]),
                       ("one bar for all, no margin", lambda g: chosen["one no margin"]), ("the bar in use, 0.00002", lambda g: .00002)):
        print(f"## Names kept, {title}, % (95%)\n")
        print(table(["lang", "bar", "all", "as written", "lower", "upper", "alone", "alone, lower", "beside the other part", "any name of Faker, as written / lower", "rare", "invented"],
                    [[g, f"{bar(g):.2g}", cell(v, bar(g)), *(cell([x for x in v if x["writing"] == w], bar(g)) for w in ("as", "lower", "upper")),
                      cell([x for x in v if not x["beside"]], bar(g)), cell([x for x in v if not x["beside"] and x["writing"] == "lower"], bar(g)),
                      cell([x for x in v if x["beside"]], bar(g)),
                      *(["", "", ""] if g not in rows else [" / ".join(percent(reach([x for x in pick(rows[g], "right") if x["writing"] == w], [bar(g)]).mean()) for w in ("as", "lower")),
                                                            *(percent(reach(pick(rows[g], k), [bar(g)]).mean()) for k in ("rare", "invented"))])] for g, v in groups.items()]))
        print(f"## Ordinary uses released, {title}, % (95%)\n")
        lines = []
        for g in groups:
            v = uses[g[:2]]
            lines.append([g, f"{bar(g):.2g}", cell(v, bar(g), released=True), cell([x for x in v if x["writing"] in FOUND], bar(g), released=True),
                          *(cell([x for x in v if x["writing"] in w], bar(g), released=True) for w in (("lower-case word", "lower"), ("start", "first of a sentence"), ("noun",), ("upper",)))])
        lines.append(["mean", "", *(percent(numpy.mean([1 - reach([x for x in uses[g] if w is None or x["writing"] in w], [bar(g)]).mean() for g in LANGS]))
                                    for w in (None, FOUND, ("lower-case word", "lower"), ("start", "first of a sentence"))), "", ""])
        print(table(["lang", "bar", "all", "as found in the texts", "lower case", "begins a text or a sentence", "German noun", "upper"], lines))

    print("## What each tenth of a point buys: the highest bar that keeps this share here, and what it releases, %\n")
    lines = []
    keeps = {g: reach(names[g], GRID).mean(0) for g in LANGS}
    frees = {g: 1 - reach(uses[g], GRID).mean(0) for g in LANGS}
    found = {g: 1 - reach([x for x in uses[g] if x["writing"] in FOUND], GRID).mean(0) for g in LANGS}
    together = numpy.mean([keeps[g] for g in LANGS], 0)
    for goal in (.999, .998, .997, .996, .995, .994, .993, .992, .991, .99, .985, .98, .97, .95, .9):
        at = {g: numpy.flatnonzero(keeps[g] >= goal).max(initial=0) for g in LANGS}
        i = numpy.flatnonzero(together >= goal).max(initial=0)
        lines.append([percent(goal), f"{GRID[i]:.2g}", percent(numpy.mean([frees[g][i] for g in LANGS])), percent(numpy.mean([found[g][i] for g in LANGS])),
                      percent(numpy.mean([frees[g][at[g]] for g in LANGS])), percent(numpy.mean([found[g][at[g]] for g in LANGS])),
                      *(f"{GRID[at[g]]:.1g}: {percent(frees[g][at[g]])} / {percent(found[g][at[g]])}" for g in LANGS)])
    print(table(["kept", "one bar", "released", "as found", "a bar each: released", "as found", *(f"{g}: bar, released / as found" for g in LANGS)], lines))
    print("## The grid: kept / released / released as found, %\n")
    print(table(["bar", *LANGS], [[f"{GRID[i]:.2g}", *(f"{percent(keeps[g][i])} / {percent(frees[g][i])} / {percent(found[g][i])}" for g in LANGS)]
                                  for i in range(20, len(GRID), 4)]))

    print("## Variants: names kept, their lower end / ordinary uses released / as found, %\n")
    lines, total = [], defaultdict(list)
    for g in LANGS:
        n, u = names[g], uses[g]
        listed, here = (numpy.array([x["listed"] for x in v]) for v in (n, u))
        near = known_beside(u, g, half)
        cap = [numpy.array([x["capital"] for x in v]) for v in (n, u)]
        flat = lambda v, bar, field="p": reach(v, [bar], field)[:, 0]
        on = {"plain": (flat(n, plain[g]), flat(u, plain[g])),
              **{k: tuple(numpy.where(c, flat(v, chosen[k][g][0]), flat(v, chosen[k][g][1])) for c, v in zip(cap, (n, u))) for k in ("case", "case, all")},
              "window": (flat(n, chosen["window"][g], "near"), flat(u, chosen["window"][g], "near")),
              "beside": (flat(n, chosen["beside"][g]) | numpy.array([x["beside"] or x["title"] for x in n]),
                         1 - (1 - flat(u, chosen["beside"][g])) * (1 - near)),
              "beside at the plain bar": (flat(n, plain[g]) | numpy.array([x["beside"] or x["title"] for x in n]), 1 - (1 - flat(u, plain[g])) * (1 - near)),
              "list": (flat(n, chosen["list"][g]) | ~listed, flat(u, chosen["list"][g]) | ~here),
              "list at the plain bar": (flat(n, plain[g]) | ~listed, flat(u, plain[g]) | ~here)}
        natural = numpy.array([x["writing"] in FOUND for x in u])
        line = [g]
        for k, (a, b) in on.items():
            share, least, _ = Kept(n).interval(a)
            got = share[0], 1 - numpy.mean(b), 1 - numpy.mean(numpy.asarray(b, float)[natural])
            total[k].append(got)
            line.append(f"{percent(got[0])}, {percent(least[0])} / {percent(got[1])} / {percent(got[2])}")
        right = pick(rows[g], "right")
        line += [f"{percent(numpy.mean(listed))} / {percent(numpy.mean(here))} / {percent(numpy.mean([x['listed'] for x in right]))}", f"{100 * near.mean():.2f}",
                 f"{percent(flat(right, chosen['list'][g]).mean())} -> {percent((flat(right, chosen['list'][g]) | ~numpy.array([x['listed'] for x in right])).mean())}"]
        lines.append(line)
    lines.append(["mean", *(" / ".join(percent(numpy.mean([x[i] for x in v])) for i in range(3)) for v in total.values()), "", "", ""])
    print(table(["lang", *total, "in the list: names / ordinary uses / any name of Faker", "ordinary uses with a known word beside %", "any name kept: bar of `list` alone -> with the list"], lines))
    print(f"Titles before a name in the cases, Italian: {sum(x['title'] for x in names['it'])} of {len(names['it'])}\n")
    print("## Lost names, by word (share of the names lost at the bar of the language)\n")
    for g in LANGS:
        lost = Counter(x["word"] for x in names[g] if x["p"] < plain[g])
        n = sum(lost.values())
        print(f"- {g}: {n} lost, {len(lost)} words; the first carries {100 * max(lost.values(), default=0) / max(n, 1):.0f}%")


if __name__ == "__main__":
    main(sys.argv[1])
