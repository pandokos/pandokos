"""Trial 5, similar words without the lists: python3 similar.py choose|measure > similar-<half>.md
python3 similar.py equal     that `taken` below gives what the product gives (needs go)

`taken` is scope.similarTo of the product written again: five letters or more, one candidate only, not itself a word of
the scope; with the lists of the product, also in neither. Needs cases.py, infer.py and verdict.json of verdict.py.
"""
import json
import random
import subprocess
import sys
from collections import Counter, defaultdict

import numpy

from common import HERE, LANGS, OUT, PERSON, WORD, Slips, corpus, encyclopedia, fold, key, parts, people, product_list, \
    product_words, slip, spans, table, wilson

BARS = (.01, .09, .5, .8)  # to see what the bar does; the one of the tables is that of verdict.json
SCOPES = {5: 400, 20: 200, 100: 100, 500: 30}


def taken(word, scope, near, listed=()):
    """The word of the scope whose token a new word takes, or None. near: the names one slip from it, in any scope."""
    if len(word) < 5 or len(word) >= 40 or word in scope or word in listed:
        return None
    found = [k for k in near if k in scope]
    return found[0] if len(found) == 1 else None


def equal():
    r = random.Random("equal")
    particles = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa".split())
    first = {x.split("\t")[0] for x in product_list("first")}
    listed = {w for w in first if w not in particles and len(w) > 1}
    for name in ("last", "common"):
        listed |= {x.split("\t")[0] for x in product_list(name)}
    cases = []
    for lang in LANGS:
        pool = sorted({p.lower() for person in people(lang, "choose", "corpus") for n in person for p in parts(n) if p.isalpha()})
        words = sorted({m.group().lower() for row in encyclopedia(lang, "choose") for m in WORD.finditer(row["text"])})
        index = Slips(pool)
        close = [w for w in words if len(w) > 3 and index.near(w)]
        for i in range(800):
            scope = r.sample(pool, r.choice((5, 40, 200)))
            word = (r.choice(words), r.choice(close), slip(r.choice(scope), r)[1].lower(), r.choice(pool))[i % 4]
            if i % 4 == 1 and r.random() < .7:
                scope = sorted({*scope, *index.near(word)} - ({word} if r.random() < .5 else set()))
            cases.append({"scope": scope, "word": word, "lists": r.random() < .5})
    done = subprocess.run(["go", "run", str(HERE / "equal.go")], input="".join(json.dumps(c) + "\n" for c in cases), text=True,
                          capture_output=True, check=True, cwd=HERE)
    theirs = [json.loads(x) for x in done.stdout.splitlines()]
    ours = [taken(c["word"], set(c["scope"]), Slips(c["scope"]).near(c["word"]), listed if c["lists"] else ()) or "" for c in cases]
    different = sum(a != b for a, b in zip(ours, theirs))
    print(f"{len(cases)} cases, {sum(map(bool, theirs))} taken by the product, {different} different")
    return different


def main(half):
    bar = json.loads((OUT / "verdict.json").read_text())["similar"]
    lines, worst, single, sweep = [], {}, [], []
    italian = product_words("first") | product_words("last") | product_words("common")
    for lang in LANGS:
        cases = [json.loads(x) for x in open(OUT / f"cases-{lang}-{half}.jsonl", encoding="utf-8")]
        scores = numpy.concatenate([numpy.load(p) for p in sorted(OUT.glob(f"scores-{lang}-{half}-*.npy"))])[:, PERSON]
        slipped = [(c["word"], c["known"], p, c["writing"]) for c, p in zip(cases, scores) if c["kind"] == "slip"]
        passing = numpy.mean([p >= bar for c, p in zip(cases, scores) if c["kind"] in ("right", "other") and c["writing"] == "as"])
        texts = {}
        for where, rows in (("corpus", (r for r in corpus(lang, half) if not any(e["label"] == "person" for e in r["entities"]))),
                            ("public", encyclopedia(lang, half))):
            count, high, total = Counter(), Counter(), 0
            for row in rows:
                inside = spans(row)
                for m in WORD.finditer(row["text"]):
                    a, b = m.span()
                    total += 1
                    if not any(inside[a:b]) and b - a > 4:
                        w = fold(m.group())
                        count[w] += 1
                        high[w] += row["person"][a:b].max() >= bar
                        for t in BARS:
                            high[w, t] += row["person"][a:b].max() >= t
            texts[where] = count, high, total
        for pool in ("faker", "corpus") + (("residents",) if lang == "it" else ()):
            folk = [[key(p) for n in person for p in parts(n)] for person in people(lang, half, pool)]
            words = sorted({k for person in folk for k in person})
            index = Slips(words)
            near = {}

            def close(w):
                if w not in near:
                    near[w] = index.near(w)
                return near[w]

            seen = {where: [w for w in t[0] if close(w)] for where, t in texts.items()}
            for listed_name, listed in (("none", ()),) + ((("Italian", italian),) if lang == "it" else ()):
                for n, times in SCOPES.items():
                    r = random.Random(f"{lang}-{half}-{pool}-{n}")
                    c, blame = Counter(), Counter()
                    for _ in range(times):
                        scope = {k for person in r.sample(folk, n) for k in person}
                        order = sorted(scope)
                        for _ in range(100):
                            known = r.choice(order)
                            if known.isalpha():
                                w = fold(slip(known, r)[1])
                                got = taken(w, scope, close(w), listed)
                                c["any length"] += 1
                                c["any length right"] += got == known
                                if len(known) > 4:
                                    c["slip"] += 1
                                    c["slip right"] += got == known
                                    c["slip wrong"] += got not in (None, known)
                            w = r.choice(r.choice(folk))
                            if w not in scope:
                                c["other"] += 1
                                c["other taken"] += taken(w, scope, close(w), listed) is not None
                        if pool == "faker":
                            for w, known, p, writing in r.sample(slipped, 100):
                                with_known = scope | {known}
                                got = taken(w, with_known, close(w), listed) == known
                                c["read", writing] += 1
                                c["read right", writing] += got
                                c["read passed", writing] += got and p >= bar
                        for where, (count, high, total) in texts.items():
                            for w in seen[where]:
                                if taken(w, scope, near[w], listed):
                                    c[where] += count[w]
                                    c[where, "high"] += high[w]
                                    for t in BARS:
                                        c[where, t] += high[w, t]
                                    blame[w] += count[w]
                    rate = lambda a, b, d=1: f"{100 * c[a] / c[b]:.{d}f}" if c[b] else "-"
                    per = lambda where, high: f"{1000 * (c[where, 'high'] if high else c[where]) / times / texts[where][2]:.2f}"
                    row = [lang, pool, listed_name, n, rate("any length right", "any length"), rate("slip right", "slip"), rate("slip wrong", "slip", 2)]
                    for writing in ("as", "lower"):
                        row.append(rate(("read passed", writing), ("read right", writing)))
                    low, up = wilson(c["other taken"], c["other"])
                    row += [f"{rate('other taken', 'other', 2)}", f"{100 * passing * c['other taken'] / c['other']:.2f}",
                            per("corpus", 0), per("corpus", 1), per("public", 0), per("public", 1)]
                    lines.append(row)
                    if n == 100 and listed_name == "none" and pool == "faker":
                        share = lambda kinds, w, t: 100 * numpy.mean([p >= t for x, p in zip(cases, scores) if x["kind"] in kinds and x["writing"] == w])
                        for t in BARS:
                            sweep.append([lang, t, *(f"{share(k, w, t):.1f}" for k in (("slip",), ("right", "other")) for w in ("as", "lower")),
                                          *(f"{1000 * c[where, t] / times / texts[where][2]:.3f}" for where in texts)])
                    if n == 100 and listed_name == "none":
                        total = sum(blame.values())
                        worst[lang, pool] = ", ".join(f"{w} {100 * k / total:.0f}% ({'/'.join(sorted(close(w))[:3])})" for w, k in blame.most_common(12))
        single.append([lang, f"{100 * passing:.1f}"])
    print(f"# Trial 5, `{half}`; the reading says a person at {bar}\n")
    print("read: of the slips the comparison recovers, the share the reading then passes, as people write and in lower case. Other: another "
          "person's name, one of the scope is not. Words: free words for 1,000 words of text.\n")
    print(table(["lang", "names", "lists", "people", "slips recovered %, any length", "5 letters or more %", "given to a wrong name %", "read, as written %",
                 "read, lower %", "other taken %", "with the reading", "words, corpus", "with the reading", "words, public", "with the reading"], lines))
    print("Names in a name's place that the reading passes, as written, % (used for `other ... with the reading`): " + ", ".join(f"{a} {b}" for a, b in single))
    print("\n## What the bar does, names of Faker, scopes of 100, no lists\n\n% of slipped and of right names in a name's place that reach it; "
          "words taken for 1,000 words of text\n")
    print(table(["lang", "bar", "slip, as written", "slip, lower", "right name, as written", "right name, lower", "words, corpus", "words, public"], sweep))
    print("## Words taken, scopes of 100, no lists (name)\n")
    for (lang, pool), text in worst.items():
        print(f"- {lang}, {pool}: {text}")


if __name__ == "__main__":
    sys.exit(equal()) if sys.argv[1] == "equal" else main(sys.argv[1])
