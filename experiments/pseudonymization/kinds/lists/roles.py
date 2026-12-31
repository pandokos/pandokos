"""First name or surname, by the rule of v0.7 with these lists: python3 roles.py choose|measure > roles-<half>.md

The division into words is the `baseline` of ../names, the rule is its `decide`; only the lists and how a word is
looked up change: without accents and with its words joined. Needs what ../names/measure.py needs.
"""
import math
import sys
import unicodedata
from collections import Counter
from functools import lru_cache

from use import HERE, SIZES, counts, people, top

sys.path.insert(0, str(HERE.parent / "names"))
sys.path.insert(1, str(HERE.parent / "known"))
import parts  # noqa: E402
from cases import PAIRS, corpus, supplement  # noqa: E402
from judge import NAME, Table, judge, markdown  # noqa: E402

faker_lean = parts.lean
CUTS = {f"top {s}": s for s in SIZES}


def key(s):
    s = "".join(c for c in unicodedata.normalize("NFD", s.lower()) if not unicodedata.combining(c))
    return unicodedata.normalize("NFC", "".join(c for c in s if c.isalpha()))


@lru_cache
def tables(lang, size=None, minimum=0, uncounted=False):
    """Counts by comparison key, with the particles taken out of the first names as the product does."""
    out = []
    for kind in ("first", "last"):
        c, keep = Counter(), set(top(lang, kind, size, minimum, uncounted))
        for a, n in counts(lang, kind).items():
            if a in keep and not (kind == "first" and (a in parts.V07_PARTICLES or len(a) < 2)):
                c[key(a)] += n
        out.append((c, sum(c.values())))
    return out


def lean(word, source):
    """parts.lean, on the lists of `source` = (language, size, minimum...); the numbers are those of v0.7."""
    if not isinstance(source, tuple):
        return faker_lean(word, source)
    share = [(c[key(word)] / total) + 1e-6 if key(word) in c else 1e-7 for c, total in tables(*source)]
    return math.log(share[0] / (share[1] + (1e-5 if " " in word or "'" in word else 0)))


def main(half):
    parts.lean = lean
    t, coverage = Table(), []
    for pair in PAIRS:
        lang = pair[:2]
        old = "it" if lang == "it" else pair
        sources = {"position only": None, "lists of ../names": old, "names": (lang, None), **{k: (lang, s) for k, s in CUTS.items()}}
        if lang == "de":
            sources["Swiss only"] = ("de-CH", None)
        if lang == "en":
            sources["with the US census"] = ("en-both", None)
        for title, items in (("texts", corpus(pair, half)), ("supplementary", supplement(pair, half))):
            words = Counter()
            for item in items:
                role, joins = parts.baseline(item["text"])
                for m, s in sources.items():
                    got = role if s is None else parts.with_lists(item["text"], role, joins, s, item["before"])[0]
                    r = {"roles": judge(item, got, joins)["roles"]}
                    for row in ("all", *(["all, no title"] if "title" not in item["case"] else []), item["case"]):
                        t.add((title, pair, row), m, r)
                if item["style"] == "as-written":
                    for (a, b), role_of in zip(item["words"], item["roles"]):
                        if role_of in NAME and item["text"][a:b].lower() not in parts.SHORT:
                            words[role_of, "all"] += 1
                            words[role_of, "in"] += key(item["text"][a:b]) in tables(lang, None)[role_of == "family"][0]
            coverage.append([pair, title] + [f"{100 * words[r, 'in'] / words[r, 'all']:.1f}" for r in NAME])
        if pair != "en-US":  # the people of Wikidata, as many as there are bearers
            if lang == "de":  # never the list that has seen these people
                sources |= {m: ("de-held", x[1]) for m, x in sources.items() if m != "Swiss only" and isinstance(x, tuple)}
            for i, (first, last) in enumerate(people(lang, half, "wikidata", 4000)):
                for shape, words, true in (("first name alone", [first], ["given"]), ("surname alone", [last], ["family"]),
                                           ("first last", [first, last], ["given", "family"]), ("last first", [last, first], ["family", "given"])):
                    words = [w.lower().replace("’", "'") for w in words]
                    for m, s in sources.items():
                        if s is None:
                            got = ["given", "family"][:len(words)]
                        else:
                            got = parts.decide(words, False, s)
                        for column in (lang, *([("gb", "us")[i % 2]] if lang == "en" else [])):  # they alternate
                            t.add(("people of Wikidata", column, shape), m, {"roles": got == true})
    print("# Roles right, % of names\n")
    for title, columns in (("texts", PAIRS), ("supplementary", PAIRS), ("people of Wikidata", ("it", "en", "gb", "us", "fr", "de", "es"))):
        rows = list(dict.fromkeys(x[0][2] for x in t.total if x[0][0] == title))
        methods = list(dict.fromkeys(x[1] for x in t.total))
        print(f"\n## {title}\n")
        print(markdown(["", "", *columns], [[row, m] + [t.share((title, p, row), m, "roles") for p in columns] for row in rows for m in methods]))
        print("names:", ", ".join(f"{p} {t.total[(title, p, rows[0]), 'names']}" for p in columns))
    print("\n## Words of the names that are in the list of their role, %\n")
    print(markdown(["", "", "first names", "surnames"], coverage))


if __name__ == "__main__":
    main(sys.argv[1])
