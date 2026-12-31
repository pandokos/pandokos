"""What the lists hold: python3 sizes.py > sizes.md. Needs ../known/pools.py and the public sentences, as similar.py does."""
import gzip
import sys
from collections import Counter

from use import HERE, LANGS, SIZES, counts, people, top

sys.path.insert(0, str(HERE.parent / "known"))
import common as k  # noqa: E402


def keys(lang, kind, size=None):
    return {k.key(x) for x in top(lang, kind, size)} - {""}


def main():
    rows = []
    for lang in LANGS:
        first, last = keys(lang, "first"), keys(lang, "last")
        zipped = sum(len(gzip.compress("".join(f"{a}\t{n}\n" for a, n in sorted(counts(lang, x).items())).encode(), 9)) for x in ("first", "last"))
        seen = Counter(k.fold(m.group()) for row in k.encyclopedia(lang, "choose") for m in k.WORD.finditer(row["text"]) if m.group().islower())
        often = [w for w, _ in seen.most_common(1000)]
        word = {k.fold(x) for x in counts(lang, "common" if lang == "it" else "common-any")}
        share = lambda a, b: f"{100 * len(a & b) / len(a):.1f}"
        rows.append([lang, len(counts(lang, "first")), len(counts(lang, "last")), f"{zipped / 1e6:.2f}", share(first, last), share(last, first),
                     *(f"{sum(w in s for w in often) / 10:.1f}" for s in (first, last, first | last)), share(first, word), share(last, word)])
    print("Distinct names once accents and spaces are gone, %. Frequent words: the 1,000 most frequent lower-case words of the public sentences of `choose`.\n")
    print(k.table(["", "first names", "surnames", "MB gzipped", "first names also surnames", "surnames also first names", "frequent words that are first names",
                   "surnames", "either", "first names that are words", "surnames that are words"], rows))
    print("\nPeople of Wikidata (draws of `choose`) and names of Faker (distinct) whose name is in the list, %\n")
    rows = []
    for lang in LANGS:
        own = "de-held" if lang == "de" else lang
        folk = people(lang, "choose", "wikidata")
        for i, kind in enumerate(("first", "last")):
            drawn = [[k.key(p) for p in k.parts(x[i])] for x in folk]
            drawn = [x for x in drawn if any(x)]
            faker = {k.key(p) for pair in k.PAIRS[lang] for n in k.LIST[kind][pair] for p in k.parts(n)} - {""}
            for size in (*SIZES, None):
                have = keys(own, kind, size)
                rows.append([lang, kind, size or "all", f"{100 * sum(all(p in have for p in x) for x in drawn) / len(drawn):.1f}",
                             f"{100 * len(faker & keys(lang, kind, size)) / len(faker):.1f}"])
    print(k.table(["", "", "entries", "people of Wikidata", "names of Faker"], rows))


if __name__ == "__main__":
    main()
