"""Similar words with the lists as a guard: python3 similar.py choose|measure [language...] > similar-<half>.md

The rule, the slips, the texts and the draws are those of ../known/similar.py, taken from there and not changed; only
what is `listed` changes. Every list is asked about the same draws. Needs what ../known/similar.py needs.
"""
import importlib.util
import json
import random
import sys
from collections import Counter

from use import HERE, LANGS, OUT, SIZES, counts, people, top

sys.path.insert(0, str(HERE.parent / "known"))
import common as k  # noqa: E402

_spec = importlib.util.spec_from_file_location("known_similar", HERE.parent / "known/similar.py")
known = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(known)
SCOPES = known.SCOPES


def names(lang, size=None, minimum=0, uncounted=False):
    """What the guard holds: each entry without accents, and also with its words joined, as the scope holds "De Luca"."""
    entries = top(lang, "first", size, minimum, uncounted) + top(lang, "last", size, minimum, uncounted)
    return {k.fold(x) for x in entries} | {k.key(x) for x in entries}


def frequent(lang):
    """The stand-in for a list of ordinary words: written in lower case twice or more in the public sentences of `choose`."""
    c = Counter(m.group() for row in k.encyclopedia(lang, "choose") for m in k.WORD.finditer(row["text"]) if m.group().islower())
    return {k.fold(w) for w, n in c.items() if n > 1}


def guards(lang, pool):
    own = "de-held" if (lang, pool) == ("de", "wikidata") else lang
    plain = names(own)
    out = {"none": set(), "names": plain, "names + stand-in words": plain | frequent(lang)}
    if lang == "it":
        out = {"none": set(), "v0.7": k.product_words("first") | k.product_words("last") | k.product_words("common"), **out}
        out["names + common"] = plain | k.product_words("common")
    else:
        for name in ("common", "common-any"):
            out[f"names + {name}"] = plain | {k.fold(w) for w in counts(lang, name)}
    out |= {f"top {s}": names(own, s) for s in SIZES}
    words = k.product_words("common") if lang == "it" else {k.fold(w) for w in counts(lang, "common-any")}
    out |= {f"top {s} + common-any": names(own, s) | words for s in (10000, 30000)}
    if lang == "de":
        out["Swiss only"] = names("de-CH")
    if lang == "en":
        out["England, Wales and the US + common-any"] = names("en-both") | words
    out["names of five languages"] = plain | set().union(*(names(x) for x in LANGS if x != lang))
    return out


def main(half, langs, guards=guards, name="similar"):
    lines, blame = [], {}
    for lang in langs:
        slips = sum(json.loads(x)["kind"] == "slip" for x in open(k.OUT / f"cases-{lang}-{half}.jsonl", encoding="utf-8"))
        texts = {}
        for where, rows in (("corpus", (r for r in k.corpus(lang, half) if not any(e["label"] == "person" for e in r["entities"]))),
                            ("public", k.encyclopedia(lang, half))):
            count, total = Counter(), 0
            for row in rows:
                inside = k.spans(row)
                for m in k.WORD.finditer(row["text"]):
                    a, b = m.span()
                    total += 1
                    if not any(inside[a:b]) and b - a > 4:
                        count[k.fold(m.group())] += 1
            texts[where] = count, total
        for pool in ("faker", "official", "wikidata"):
            folk = k.people(lang, half, "faker") if pool == "faker" else people(lang, half, pool)
            folk = [[x for x in (k.key(p) for n in person for p in k.parts(n)) if x] for person in folk]
            folk = [x for x in folk if x]
            index, near, guard = k.Slips(sorted({x for person in folk for x in person})), {}, guards(lang, pool)

            def close(w):
                if w not in near:
                    near[w] = index.near(w)
                return near[w]

            seen = {where: [w for w in t[0] if close(w)] for where, t in texts.items()}
            for n, times in SCOPES.items():
                r = random.Random(f"{lang}-{half}-{pool}-{n}")
                c = {g: Counter() for g in guard}
                for _ in range(times):
                    scope = {x for person in r.sample(folk, n) for x in person}
                    order = sorted(scope)
                    for _ in range(100):
                        word = r.choice(order)
                        if word.isalpha():
                            w = k.fold(k.slip(word, r)[1])
                            free = known.taken(w, scope, close(w))
                            for g, listed in guard.items():
                                got = None if w in listed else free
                                c[g]["any"] += 1
                                c[g]["any right"] += got == word
                                if len(word) > 4:
                                    c[g]["long"] += 1
                                    c[g]["long right"] += got == word
                        w = r.choice(r.choice(folk))
                        if w not in scope:
                            free = known.taken(w, scope, close(w))
                            for g, listed in guard.items():
                                c[g]["other"] += 1
                                c[g]["other taken"] += free is not None and w not in listed
                                if g == "names" and free and w not in listed:
                                    blame.setdefault((lang, pool), Counter())[f"{w}>{free}"] += 1
                    if pool == "faker":
                        r.sample(range(slips), 100)  # ../known/similar.py draws here: the same scopes follow
                    for where, (count, total) in texts.items():
                        for w in seen[where]:
                            if known.taken(w, scope, near[w]):
                                for g, listed in guard.items():
                                    if w not in listed:
                                        c[g][where] += count[w]
                                        if g in ("names", "names + common-any"):
                                            blame.setdefault((lang, pool, g), Counter())[w] += count[w]
                for g in guard:
                    x = c[g]
                    lines.append([lang, pool, g, len(guard[g]), n, 100 * x["any right"] / x["any"], 100 * x["long right"] / x["long"],
                                  100 * x["other taken"] / x["other"], x["other taken"], x["other"],
                                  *(1000 * x[w] / times / texts[w][1] for w in ("corpus", "public"))])
        print(lang, "done", file=sys.stderr, flush=True)
    OUT.joinpath(f"{name}-{half}-{langs[0]}.json").write_text(json.dumps(lines), encoding="utf-8")
    print(k.table(["lang", "people drawn from", "guard", "entries", "people", "slips recovered, any length %", "5 letters or more %",
                   "another person taken %", "n", "of", "words taken in 1,000, corpus", "public"],
                  [[*x[:5], f"{x[5]:.1f}", f"{x[6]:.1f}", f"{x[7]:.3f}", *x[8:10], f"{x[10]:.3f}", f"{x[11]:.3f}"] for x in lines]))
    for key, c in blame.items():
        print("-", *key, sum(c.values()), "; ".join(f"{a} {n}" for a, n in c.most_common(15)))


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2:] or LANGS)
