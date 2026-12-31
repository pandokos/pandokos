"""Trial 3, "replace every occurrence": python3 every.py choose|measure > every-<half>.md

People are drawn into scopes and every part of their names is looked for in texts where they do not appear: the texts of
the corpus with no person, and the public sentences. Every occurrence found there is a wrong replacement.
"""
import random
import sys
import unicodedata
from collections import Counter, defaultdict

import numpy

from common import LANGS, WORD, corpus, division, encyclopedia, fold, key, parts, people, spans, table

SCOPES = {5: 400, 20: 200, 100: 100, 500: 30}
POOLS = {"faker": "names as Faker draws them", "corpus": "names of the corpus (one in eight is an ordinary word)",
         "residents": "Italian residents, by how many bear the name"}
CLASSES = ("lower", "capital", "value", "person")
GUARDS = {
    "none": lambda m: m["length"] > 0,
    "2 letters": lambda m: m["length"] >= 2, "3 letters": lambda m: m["length"] >= 3,
    "4 letters": lambda m: m["length"] >= 4, "5 letters": lambda m: m["length"] >= 5,
    "capital": lambda m: m["capital"],
    "3 letters, capital": lambda m: m["capital"] & (m["length"] >= 3),
    "4 letters, capital": lambda m: m["capital"] & (m["length"] >= 4),
    "5 letters, capital": lambda m: m["capital"] & (m["length"] >= 5),
    "model 0.01": lambda m: m["p"] >= .01, "model 0.5": lambda m: m["p"] >= .5,
}


def matches(rows, keys, written):
    """Every run of whole words that, joined, is a key: spaces and punctuation do not count, digits end a run."""
    out = defaultdict(list)
    words = 0
    for t, row in enumerate(rows):
        text, inside = row["text"], spans(row)
        runs = [(m.start(), m.end(), fold(m.group())) for m in WORD.finditer(text)]
        words += len(runs)
        for i, (a, _, _) in enumerate(runs):
            made = ""
            for j in range(i, min(i + 5, len(runs))):
                if j > i and any(c.isdigit() for c in text[runs[j - 1][1]:runs[j][0]]):
                    break
                made += runs[j][2]
                if made not in keys:
                    continue
                b = runs[j][1]
                same = tuple(x[2] for x in runs[i:j + 1]) in keys[made]
                accents = "".join(WORD.findall(unicodedata.normalize("NFC", text[a:b].lower())))
                place = "person" if "person" in inside[a:b] else "value" if "value" in inside[a:b] else \
                    "capital" if text[a].isupper() else "lower"
                for name, value in (("key", made), ("text", t), ("at", a), ("place", CLASSES.index(place)), ("glued", not same), ("accents", accents not in written[made]),
                                    ("length", len(made)), ("capital", text[a].isupper()), ("p", row["person"][a:b].max())):
                    out[name].append(value)
    return {k: v if k == "key" else numpy.array(v) for k, v in out.items()}, words


def scopes(folk, n, times, seed):
    r = random.Random(seed)
    for _ in range(times):
        yield {key(p) for person in r.sample(folk, n) for name in person for p in parts(name)}


def main(half):
    lines, guards, blame, glue = [], [], {}, []
    for lang in LANGS:
        pools = {p: people(lang, half, p) for p in POOLS if p != "residents" or lang == "it"}
        keys, written = defaultdict(set), defaultdict(set)
        for folk in pools.values():
            for person in folk:
                for name in person:
                    for p in parts(name):
                        keys[key(p)].add(division(p))
                        written[key(p)].add("".join(WORD.findall(unicodedata.normalize("NFC", p.lower()))))
        for where, rows in (("corpus", [r for r in corpus(lang, half) if not any(e["label"] == "person" for e in r["entities"])]),
                            ("public", list(encyclopedia(lang, half)))):
            found, words = matches(rows, keys, written)
            number = {k: i for i, k in enumerate(sorted(keys))}
            ids = numpy.array([number[k] for k in found["key"]])
            place = numpy.arange(len(ids)), found["text"] * 100000 + found["at"]
            allowed = {g: f(found) for g, f in GUARDS.items()}
            for pool, folk in pools.items():
                chance = Counter()
                for n, times in SCOPES.items():
                    got = defaultdict(list)
                    for scope in scopes(folk, n, times, f"{lang}-{half}-{pool}-{n}"):
                        on = numpy.zeros(len(number), bool)
                        on[[number[k] for k in scope]] = True
                        if n == 100:
                            chance.update(scope)
                        hit = on[ids]
                        got["words"].append(len(scope))
                        for g, ok in allowed.items():
                            h = hit & ok
                            _, first = numpy.unique(place[1][h], return_index=True)
                            got[g, "texts"].append(len(numpy.unique(found["text"][h])) / len(rows))
                            for name, c in (("texts outside", 3), ("texts free", 2)):
                                got[g, name].append(len(numpy.unique(found["text"][h & (found["place"] < c)])) / len(rows))
                            for c in range(4):
                                got[g, c].append(1000 * (found["place"][h][first] == c).sum() / words)
                            got[g, "all"].append(1000 * len(first) / words)
                            for name in ("glued", "accents"):
                                got[g, name].append(1000 * (h & (found["place"] < 2) & found[name]).sum() / words)
                    mean = {k: float(numpy.mean(v)) for k, v in got.items()}
                    lines.append([lang, where, pool, n, f"{mean['words']:.0f}", f"{100 * mean['none', 'texts']:.1f}",
                                  f"{100 * mean['none', 'texts outside']:.1f}",
                                  f"{100 * mean['none', 'texts free']:.2f}",
                                  f"{100 * numpy.percentile(got['none', 'texts free'], 90):.1f}", f"{mean['none', 'all']:.2f}"]
                                 + [f"{mean['none', c]:.2f}" for c in range(4)] + [f"{mean['none', 'glued']:.2f}", f"{mean['none', 'accents']:.2f}"])
                    guards.append([lang, where, pool, n] + [
                        f"{100 * mean[g, 'texts free']:.2f} / {mean[g, 0] + mean[g, 1]:.2f}" for g in GUARDS])
                count = defaultdict(Counter)
                for k, c in zip(found["key"], found["place"]):
                    count[k][int(c)] += 1
                weight = {k: chance[k] / SCOPES[100] * sum(v for c, v in count[k].items() if c < 2) for k in count}
                total = sum(weight.values())
                top = sorted((k for k in weight if weight[k]), key=lambda k: -weight[k])[:20]
                blame[lang, where, pool] = (total, sum(weight[k] for k in top), sum(v for k, v in weight.items() if len(k) <= 3),
                                            [f"{k} {100 * weight[k] / total:.0f}% ({count[k][0]}/{count[k][1]}/{count[k][2]})" for k in top])
    print(f"# Trial 3, `{half}`\n\n## Wrong replacements, no guard\n\nlower, capital: words outside every value, by their first letter; "
          "value: in a place, address, firm...; other person: in the name of somebody else. Outside: without the last. "
          "Free words: lower and capital only; p90, of these: nine scopes in ten are at or under it. glued, accents: free words found only because spaces, or accents, do not count. Rates for 1,000 words.\n")
    print(table(["lang", "texts", "names", "people", "words of the scope", "texts hit %", "outside other people %", "free words %", "p90", "all", "lower", "capital", "value",
                 "other person", "glued", "accents"], lines))
    print("## With guards: texts hit % / wrong replacements for 1,000 words, both of free words (outside every value)\n")
    print(table(["lang", "texts", "names", "people", *GUARDS], guards))
    print("## Words responsible, scopes of 100 (share of the wrong replacements of free words; seen lower/capital, then in a value)\n")
    for (lang, where, pool), (total, first, short, top) in blame.items():
        if total:
            print(f"- **{lang}, {where}, {pool}**: the 20 make {100 * first / total:.0f}%, names of 3 letters or fewer {100 * short / total:.0f}%. " + ", ".join(top))
    mentions(half)


def mentions(half):
    """The other side: every name written in the texts is taken as a later mention of somebody the scope knows."""
    lines = []
    for lang in LANGS:
        for where, rows in (("corpus", list(corpus(lang, half))), ("public", list(encyclopedia(lang, half)))):
            by = defaultdict(lambda: defaultdict(list))
            for row in rows:
                for e in row["entities"]:
                    if (e.get("label") or e["row"]).startswith("person"):
                        pieces = [(x["start"], x["end"]) for x in e["parts"]] if e.get("parts") else [(e["start"], e["end"])]
                        for a, b in pieces:
                            at = a
                            for p in parts(row["text"][a:b]):
                                s = row["text"].index(p, at)
                                at = s + len(p)
                                if not key(p):
                                    continue
                                for style in (row.get("style", "as-written"), "all"):
                                    m = by[style]
                                    m["length"].append(len(key(p)))
                                    m["capital"].append(p[:1].isupper() or any(c.isupper() for c in p.split()[-1][:1]))
                                    m["p"].append(row["person"][s:at].max())
            for style in ("all", "as-written", "lower"):
                if style in by and not (where == "public" and style != "all"):
                    m = {k: numpy.array(v) for k, v in by[style].items()}
                    lines.append([lang, where, style, len(m["p"])] + [f"{100 * (~f(m)).mean():.1f}" for f in GUARDS.values()])
    print("\n## What each guard leaves in clear: % of the written names, each taken as a known one\n")
    print(table(["lang", "texts", "style", "names", *GUARDS], lines))


if __name__ == "__main__":
    main(sys.argv[1])
