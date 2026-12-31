"""How many bearers must a name have to be in a list?

    python3 -B minimum.py guard choose|measure [language...]    similar words, with each minimum (as similar.py)
    python3 -B minimum.py roles choose|measure                  first names and surnames alone, people of Wikidata
    python3 -B minimum.py lists                                 sizes, and entries that are also frequent words
    python3 -B minimum.py sample                                40 entries just below each minimum, to read

The minimum is asked of the sum of the sources of a language, each in its own unit (use.bearers). `all`: no minimum.
Names of Wikidata have no count in Italian, and in German a count of people of Wikidata: `m` treats these as bearers,
`m+` asks the minimum of residents and births alone and keeps the names known from Wikidata only. `guard` needs what similar.py needs,
`roles` what roles.py needs.
"""
import random
import sys

from use import LANGS, bearers, counts, people, top

CUTS = (1, 2, 3, 5, 10, 20, 50, 100)
FREQUENT = 5000  # the words most often in lower case: what an entry must be among to be suspect


def minima(lang):
    """[(name, minimum, keep those without a count)]: only the minima that leave something out."""
    out = [("all", 0, True)]
    for m in CUTS:
        for more in ((False, True) if lang in ("it", "de") else (False,)):
            if any(set(top(lang, kind, None, m, more)) != set(top(lang, kind)) for kind in ("first", "last")):
                out.append((f"{m}{'+' * more}", m, more))
    return out


def guard(half, langs):
    import similar

    def guards(lang, pool):
        own = "de-held" if (lang, pool) == ("de", "wikidata") else lang
        words = similar.k.product_words("common") if lang == "it" else {similar.k.fold(w) for w in counts(lang, "common-any")}
        return {name: similar.names(own, None, m, more) | words for name, m, more in minima(lang)}

    similar.main(half, langs, guards, "minimum")


def roles(half):
    import roles as rule

    rule.parts.lean = rule.lean
    print("| lang | minimum | first name alone % | surname alone % | names |\n|---|---|---|---|---|")
    for lang in LANGS:
        folk = people(lang, half, "wikidata", 4000)
        for name, m, more in minima(lang):
            source = ("de-held" if lang == "de" else lang, None, m, more)
            good = [sum(rule.parts.decide([x[i].lower().replace("’", "'")], False, source) == [role] for x in folk)
                    for i, role in enumerate(("given", "family"))]
            print(f"| {lang} | {name} | {100 * good[0] / len(folk):.1f} | {100 * good[1] / len(folk):.1f} | {len(folk)} |")
    print("\n| texts | minimum | texts, all roles % | supplementary, all roles % | supplementary, surname alone % |\n|---|---|---|---|---|")
    for pair in rule.PAIRS:
        for name, m, more in minima(pair[:2]):
            t = rule.Table()
            for title, items in (("texts", rule.corpus(pair, half)), ("more", rule.supplement(pair, half))):
                for item in items:
                    role, joins = rule.parts.baseline(item["text"])
                    got = rule.parts.with_lists(item["text"], role, joins, (pair[:2], None, m, more), item["before"])[0]
                    for row in (title, f"{title} {item['case']}"):
                        t.add(row, name, {"roles": rule.judge(item, got, joins)["roles"]})
            alone = next((x for x in t.total if x[0].startswith("more") and "surname" in x[0] and "alone" in x[0]), (None,))[0]
            print(f"| {pair} | {name} |", " | ".join(t.share(row, name, "roles") if row else "" for row in ("texts", "more", alone)), "|")


def lists():
    print("| lang | minimum | first names | surnames | first names also frequent words | surnames also | % | of those left out by it % |")
    print("|---|---|---|---|---|---|---|---|")
    for lang in LANGS:
        words, before = set(top(lang, "common", FREQUENT)), None
        for name, m, more in minima(lang):
            has = [set(top(lang, kind, None, m, more)) for kind in ("first", "last")]
            hit = [len(x & words) for x in has]
            size = sum(map(len, has))
            out = "" if before is None else [a - b for a, b in zip(before, has)]
            print(f"| {lang} | {name} | {len(has[0])} | {len(has[1])} | {hit[0]} | {hit[1]} | {100 * sum(hit) / size:.2f} |",
                  f"{100 * sum(len(x & words) for x in out) / sum(map(len, out)):.2f} |" if out else "|")
            before = before or has


def sample():
    for lang in LANGS:
        bands = [(m, CUTS[i - 1]) for i, m in enumerate(CUTS) if i]
        for m, low in [(1, 0), *bands]:
            for kind in ("first", "last"):
                rows = sorted(a for a, n in bearers(lang, kind).items() if low <= n < m)
                if rows:
                    got = random.Random(f"{lang}-{kind}-{m}").sample(rows, min(20, len(rows)))
                    print(f"{lang} {kind} {low}-{m - 1} of {len(rows)}:", "; ".join(f"{i} {a}" for i, a in enumerate(got, 1)))


if __name__ == "__main__":
    what, *rest = sys.argv[1:]
    {"guard": lambda: guard(rest[0], rest[1:] or LANGS), "roles": lambda: roles(rest[0]), "lists": lists, "sample": sample}[what]()
