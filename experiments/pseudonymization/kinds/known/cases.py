"""Trial 4, the texts: python3 cases.py   writes KNOWN_OUT/cases-<lang>-<half>.jsonl  (nothing is printed of `measure`)

One case a line: {"id", "kind", "writing", "word", "known", "template", "text", "start", "end"}. The pointed word is
text[start:end]. Kinds:

name      a name that is also an ordinary word, put where a name was in a conversation of the corpus
ordinary  the same words in an ordinary use: free words of the public texts and of the corpus texts with no person
invented  a name that nobody bears, made of syllables, in the place of a name
rare      a name of ../../foreign.txt that Faker does not have in the language, in the place of a name
right     a name of Faker of five letters or more, in the place of a name
slip      the same name in the same place with one slip; `known` is the right one
other     another real name one slip from the known one, in the place of a name
near      an ordinary word one slip from a name of Faker, in its ordinary use

Writings: as (as people write), lower, upper (the whole text), start (cut so that the word, with a capital, begins it),
noun (German only: a noun with its capital inside a sentence).
"""
import json
import random
import re
import zlib
from collections import Counter, defaultdict

from common import HALVES, HERE, LANGS, LIST, OUT, PAIRS, WORD, Slips, corpus, encyclopedia, finance, fold, key, parts, people, slip, spans

NAMES, USES, RARE, SLIPS, OTHERS, NEAR = 400, 450, 150, 500, 300, 500
SYLLABLES = ("zor van tel mir dak lon bre vis kor nal dus fen gri pol sev tam ruk hol jad wen quo bax lim rov zet cra "
             "nup vol gam dir").split()


def in_half(word, half):
    return zlib.crc32(fold(word).encode()) % 2 == (half == "measure")


def free_words(rows):
    """(row, start, end, how) of the words outside every value; how: lower, start (first of a sentence) or inside."""
    for row in rows:
        inside = spans(row)
        for m in WORD.finditer(row["text"]):
            a, b = m.span()
            if any(inside[a:b]) or (a and row["text"][a - 1] in "'\u2019-@/._") or row["text"][b:b + 1] in ("-", "@", "/", "_"):
                continue
            if row["text"][b:b + 1] == "." and row["text"][b + 1:b + 2].isalnum():
                continue  # inside an e-mail address or a host
            how = "lower" if m.group().islower() else "start" if not a or re.search(r"[.!?\n]\s*$", row["text"][:a]) else "inside"
            if row["id"].startswith("finance") and how != "lower":
                continue  # that set leaves some names out of its annotations
            if how == "lower" or m.group()[1:].islower() or len(m.group()) == 1:
                yield row, a, b, how


def put(row, a, b, word, writing):
    text = row["text"]
    before, after = text[:a], text[b:]
    if writing in ("lower", "upper"):
        before, word, after = (getattr(x, writing)() for x in (before, word, after))
    return {"text": before + word + after, "start": len(before), "end": len(before) + len(word)}


def main():
    foreign = sorted({x.split("\t")[2] for x in (HERE.parents[1] / "foreign.txt").read_text(encoding="utf-8").split("\n") if x})
    for lang in LANGS:
        listed = {p for pair in PAIRS[lang] for kind in ("first", "last") for n in LIST[kind][pair] for p in parts(n)}
        keys = {key(p) for p in listed}
        sentences = {h: [*encyclopedia(lang, h), *finance(lang, h)] for h in HALVES}
        seen = Counter()  # over both halves: how often a word is used as an ordinary one
        for h in HALVES:
            for row, a, b, how in free_words(sentences[h]):
                if how == "lower" or lang == "de" and how == "inside":
                    seen[fold(row["text"][a:b])] += 1
        both = {w for w, n in seen.items() if n >= 3 and w in keys}
        for half in HALVES:
            r = random.Random(f"cases-{lang}-{half}")
            talk = [x for x in corpus(lang, half) if x["form"] == "conversation" and len(x["text"]) < 400]
            rows = [x for x in talk if x["style"] == "as-written"]
            places = [(x, q["start"], q["end"], q["part"]) for x in rows for e in x["entities"] if e["label"] == "person"
                      for q in e["parts"]]
            calm = [x for x in talk if not any(e["label"] == "person" for e in x["entities"])]
            words = {fold(w): w for w in LIST["words"][f"{lang}-{half}"]}
            words.update({key(p): p for p in sorted(listed) if key(p) in both and in_half(p, half) and " " not in p})
            out = []

            def add(kind, writings, row, a, b, word, known=None):
                for w in writings:
                    if w == "start":
                        text = row["text"][a:]
                        case = {"text": text[:1].upper() + text[1:], "start": 0, "end": b - a}
                    else:
                        case = put(row, a, b, word, w)
                    out.append({"id": f"{lang}-{half}-{len(out)}", "kind": kind, "writing": w, "word": key(word), "known": known,
                                "template": row["id"], **case})

            def place():
                return r.choice(places)[:3]

            for i in range(NAMES):
                w = r.choice(sorted(words))
                add("name", ("as", "lower", "upper"), *place(), words[w])
            uses = defaultdict(list)
            for row, a, b, how in free_words(sentences[half] + calm):
                w = fold(row["text"][a:b])
                if w in words:
                    uses[w].append((row, a, b, how))
            few = [x for w in sorted(uses) for x in r.sample(uses[w], min(12, len(uses[w])))]
            for row, a, b, how in r.sample(few, min(USES, len(few))):
                word = row["text"][a:b]
                if how == "lower":
                    add("ordinary", ("lower-case word", "upper", "start"), row, a, b, word)
                elif how == "start":
                    add("ordinary", ("first of a sentence",), row, a, b, word)
                elif lang == "de":
                    add("ordinary", ("noun", "lower"), row, a, b, word)
            made = set()
            while len(made) < RARE:
                w = "".join(r.choice(SYLLABLES) for _ in range(r.choice((2, 2, 3))))
                if w not in seen and w not in keys:
                    made.add(w)
            for w in sorted(made):
                add("invented", ("as", "lower"), *place(), w.capitalize())
            for w in r.sample([w for w in foreign if w.isalpha() and key(w) not in keys and seen[key(w)] == 0 and len(w) > 2], RARE):
                add("rare", ("as", "lower"), *place(), w.capitalize())
            pool = [p for person in people(lang, half, "faker") for n in person for p in parts(n) if p.isalpha() and len(p) > 4]
            for _ in range(SLIPS):
                w, where = r.choice(pool), place()
                add("right", ("as", "lower"), *where, w)
                add("slip", ("as", "lower"), *where, slip(w, r)[1], key(w))
            index = Slips({key(p) for p in listed if in_half(p, half)})
            pairs = sorted((key(p), n, p) for p in listed if p.isalpha() and len(p) > 4 and in_half(p, half) for n in index.near(key(p)))
            for w, known, written in r.choices(pairs, k=OTHERS):
                add("other", ("as", "lower"), *place(), written, known)
            near = defaultdict(list)
            for row, a, b, how in free_words(sentences[half] + calm):
                w = fold(row["text"][a:b])
                if len(w) > 4 and w not in keys and (how == "lower" or lang == "de" and how == "inside"):
                    near[w].append((row, a, b, how))
            few = [(x, k) for w in sorted(near) for k in sorted(index.near(w))[:1] for x in r.sample(near[w], min(3, len(near[w])))]
            for (row, a, b, how), known in r.sample(few, min(NEAR, len(few))):
                add("near", ("lower-case word" if how == "lower" else "noun", "start", "upper"), row, a, b, row["text"][a:b], known)
            for x in out:
                assert key(x["text"][x["start"]:x["end"]]) == x["word"] or x["writing"] == "upper", x["id"]
            with open(OUT / f"cases-{lang}-{half}.jsonl", "w", encoding="utf-8") as f:
                f.writelines(json.dumps(x, ensure_ascii=False) + "\n" for x in out)
            print(lang, half, dict(Counter(f"{x['kind']}/{x['writing']}" for x in out)), "words", len(words), "one-slip pairs", len(pairs))


if __name__ == "__main__":
    main()
