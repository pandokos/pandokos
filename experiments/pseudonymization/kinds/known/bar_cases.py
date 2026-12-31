"""One bar for each language, the texts: python3 bar_cases.py   writes KNOWN_OUT/bar-<lang>-<half>.jsonl

New draws of the kinds `name`, `ordinary`, `invented`, `rare` and `right` of cases.py, more of them. A word is taken when Faker has it
as a name and people use it twice or more as an ordinary one (cases.py: three times), or when it was listed by hand. Each case also says
whether the other part of the name stands beside (`beside`) and the country of the sentence. `sentences` is every public sentence
as it is, for bar_every.py. For `ordinary`, `source` is the text of the use, so that a list can leave that text out.
"""
import json
import random
from collections import Counter, defaultdict

from cases import free_words, in_half, put
from common import HALVES, HERE, LANGS, LIST, OUT, PAIRS, corpus, encyclopedia, finance, fold, key, parts, people

NAMES, RARE, RIGHT, EACH = 1000, 150, 300, 20


def main():
    foreign = sorted({x.split("\t")[2] for x in (HERE.parents[1] / "foreign.txt").read_text(encoding="utf-8").split("\n") if x})
    old = {}
    for lang in LANGS:
        for half in HALVES:
            with open(OUT / f"cases-{lang}-{half}.jsonl", encoding="utf-8") as f:
                old[lang, half] = [x for x in map(json.loads, f) if x["kind"] == "invented" and x["writing"] == "as"]
        listed = {p for pair in PAIRS[lang] for kind in ("first", "last") for n in LIST[kind][pair] for p in parts(n)}
        keys = {key(p) for p in listed}
        sentences = {h: [*encyclopedia(lang, h), *finance(lang, h)] for h in HALVES}
        seen = Counter()
        for h in HALVES:
            for row, a, b, how in free_words(sentences[h]):
                if how == "lower" or lang == "de" and how == "inside":
                    seen[fold(row["text"][a:b])] += 1
        for half in HALVES:
            r = random.Random(f"bars-{lang}-{half}")
            talk = [x for x in corpus(lang, half) if x["form"] == "conversation" and len(x["text"]) < 400]
            places = [(x, q["start"], q["end"], len(e["parts"]) > 1) for x in talk if x["style"] == "as-written"
                      for e in x["entities"] if e["label"] == "person" for q in e["parts"]]
            calm = [x for x in talk if not any(e["label"] == "person" for e in x["entities"])]
            words = {fold(w): w for w in LIST["words"][f"{lang}-{half}"]}
            words.update({key(p): p for p in sorted(listed) if seen[key(p)] > 1 and in_half(p, half) and " " not in p})
            out = []

            def add(kind, w, case, **more):
                out.append({"id": f"{lang}-{half}-{len(out)}", "kind": kind, "writing": w, **case, **more})

            def place(kind, word, writings):
                row, a, b, beside = r.choice(places)
                for w in writings:
                    add(kind, w, put(row, a, b, word, w), word=key(word), template=row["id"], beside=beside, country=row["id"][:5])

            for _ in range(NAMES):
                place("name", words[r.choice(sorted(words))], ("as", "lower", "upper"))
            uses = defaultdict(list)
            for row, a, b, how in free_words(sentences[half] + calm):
                if fold(row["text"][a:b]) in words:
                    uses[fold(row["text"][a:b])].append((row, a, b, how))
            for w in sorted(uses):
                for row, a, b, how in r.sample(uses[w], min(EACH, len(uses[w]))):
                    word, more = row["text"][a:b], {"word": w, "template": row["id"], "source": row["id"]}
                    if how == "lower":
                        add("ordinary", "lower-case word", put(row, a, b, word, "as"), **more)
                        add("ordinary", "upper", put(row, a, b, word, "upper"), **more)
                        add("ordinary", "start", {"text": word[:1].upper() + row["text"][a + 1:], "start": 0, "end": b - a}, **more)
                    elif how == "start":
                        add("ordinary", "first of a sentence", put(row, a, b, word, "as"), **more)
                    elif lang == "de":
                        add("ordinary", "noun", put(row, a, b, word, "as"), **more)
                        add("ordinary", "lower", put(row, a, b, word, "lower"), **more)
            for x in old[lang, half]:
                place("invented", x["word"].capitalize(), ("lower",))
            for w in r.sample([w for w in foreign if w.isalpha() and key(w) not in keys and seen[key(w)] == 0 and len(w) > 2], RARE):
                place("rare", w.capitalize(), ("lower",))
            pool = [p for person in people(lang, half, "faker") for n in person for p in parts(n) if p.isalpha()]
            for _ in range(RIGHT):
                place("right", r.choice(pool), ("as", "lower"))
            with open(OUT / f"bar-{lang}-{half}.jsonl", "w", encoding="utf-8") as f:
                f.writelines(json.dumps(x, ensure_ascii=False) + "\n" for x in out)
            with open(OUT / f"sentences-{lang}-{half}.jsonl", "w", encoding="utf-8") as f:
                f.writelines(json.dumps({"text": x["text"]}, ensure_ascii=False) + "\n" for x in encyclopedia(lang, half))
            print(lang, half, len(out), "cases,", len(words), "words,", dict(Counter(x["writing"] for x in out if x["kind"] == "ordinary")),
                  "words used", len(uses), "sentences", len({x["template"] for x in out if x["kind"] == "name"}))


if __name__ == "__main__":
    main()
