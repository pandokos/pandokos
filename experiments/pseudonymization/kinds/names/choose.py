"""Every configuration on the `choose` halves only: python3 choose.py > choose.md. What was taken is in decisions.json."""
import collections

from cases import PAIRS, corpus, listed, supplement
from parts import baseline, capitals, library, with_lists
from judge import Table, judge, markdown

CONFIGS = [f"{base}{more}/{join}/all" for base in ("default", "choice", "strict", "pack") for more in ("", "+particles")
           for join in ("fields", "tags")] + [f"{c}/tags/courtesy" for c in ("default", "default+particles", "pack")]
LISTED = ("default", "default+particles", "pack")
WAYS = ("library/name", "library/always", "library/word", "simple/word", "v0.7/always")
H = "choose"


def main():
    wrong = collections.defaultdict(list)
    for title, source in (("Texts", corpus), ("Supplementary", supplement), ("Whole lists, distinct names", listed)):
        t, best = Table(), collections.Counter()
        for pair in PAIRS:
            lang = pair[:2]
            items = source(pair, H)
            if source is listed:  # a quarter of the longest list is enough to choose; each name is there twice
                items = [i for n, (i, _) in enumerate(items) if len(items) < 20000 or n // 2 % 4 == 0]
            for item in items:
                for c in CONFIGS:
                    if c.startswith("pack") and lang != "es":
                        continue
                    config, join, titles = c.split("/")
                    r = judge(item, *library(item["text"], config, lang, join, titles)[:2])
                    t.add(pair, c, r)
                    if r["leak"]:
                        wrong[pair, title, c].append(item["text"])
                t.add(pair, "baseline", judge(item, *baseline(item["text"])))
        for column in ("boundaries", "word by word", "all", "leak", "excess", "bare particle"):
            print(f"\n## {title}: {column}\n")
            rows = [[c] + [t.share(p, c, column) for p in PAIRS] for c in [*CONFIGS, "baseline"]]
            print(markdown(["", *PAIRS], rows))
    print("\n## Names left in clear, examples\n")
    for (pair, title, c), names in wrong.items():
        if c.startswith(("default/", "pack/")):
            print(f"- {pair}, {title}, {c}: {len(names)}: {'; '.join(dict.fromkeys(names[::max(1, len(names) // 12)]))}")
    print("\n## With lists: the order after a comma, by the library or by the lists\n")
    t = Table()
    for pair in PAIRS:
        for title, source in (("texts", corpus), ("supplementary", supplement)):
            for item in source(pair, H):
                for config in LISTED:
                    for keep in (True, False):
                        role, joins = library(item["text"], config, pair[:2], "tags", "courtesy")[:2]
                        t.add((title, pair), (config, keep), judge(item, *with_lists(
                            item["text"], role, joins, "it" if pair == "it-IT" else pair, item["before"], keep)))
    for title in ("texts", "supplementary"):
        for column in ("boundaries", "all"):
            print(f"\n{title}, {column}\n")
            print(markdown(["", *PAIRS], [[f"{c}, comma {'kept' if k else 'asked again'}"] + [t.share((title, p), (c, k), column) for p in PAIRS]
                                          for c in LISTED for k in (True, False)]))
    print("\n## Capitals: words with the right ones, supplementary and texts\n")
    t = Table()
    for pair in PAIRS:
        for title, source in (("texts", corpus), ("supplementary", supplement)):
            for item in source(pair, H):
                for way in WAYS:
                    got = capitals(item["text"], "default", pair[:2], way)
                    names = [i for i, r in enumerate(item["roles"]) if r in ("given", "family", "initial") and item["right"][i]]
                    good = all(got[i] == w or isinstance(w, list) and got[i] in w for i in names for w in [item["right"][i]])
                    if names:
                        kind = "mixed" if "LAST" in item["case"] else item["style"]
                        t.add((pair, kind), way, {"right": good})
                        if not good and way in ("library/word", "simple/word"):
                            wrong["caps", pair, kind, way].append(item["text"] + " -> " + " ".join(got))
    for kind in ("as-written", "lower", "upper", "no-accents", "mixed"):
        print(f"\n{kind}\n")
        print(markdown(["", *PAIRS], [[w] + [t.share((p, kind), w, "right") for p in PAIRS] for w in WAYS]))
    for k, names in wrong.items():
        if k[0] == "caps":
            print("-", *k[1:], len(names), "; ".join(names[::max(1, len(names) // 8)]))


if __name__ == "__main__":
    main()
