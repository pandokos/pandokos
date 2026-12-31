"""Trial 3 with the verdict: python3 bar_every.py choose|measure > bar-every-<half>.md     needs bar_infer.py sentences and bars.json

The scopes, the names and the texts of every.py. A known word is replaced only where its number reaches the bar of the language.
Public sentences, free words (outside every annotated value). Then the true mentions: every name the texts hold is taken as a known one.
The column of the bar set on any name of Faker was added after the first run on `measure`; the bar itself was frozen before.
"""
import json
import sys
from collections import defaultdict

import numpy

from bars import tokens
from common import LANGS, OUT, WORD, corpus, division, encyclopedia, key, parts, people, table
from every import POOLS, SCOPES, matches, scopes


def public(lang, half):
    for row, (offsets, p) in zip(encyclopedia(lang, half), tokens("sentences", lang, half), strict=True):
        row["person"] = numpy.zeros(len(row["text"]))
        for (a, b), v in zip(offsets, p):
            row["person"][a:b] = numpy.maximum(row["person"][a:b], v)
        yield row


def mentions(rows):
    """(p, style, whether alone) of every part of a person's name in the texts"""
    for row in rows:
        for e in row["entities"]:
            if not (e.get("label") or e["row"]).startswith("person"):
                continue
            pieces = [(x["start"], x["end"]) for x in e["parts"]] if e.get("parts") else [(e["start"], e["end"])]
            whole = [p for a, b in pieces for p in parts(row["text"][a:b]) if key(p)]
            for a, b in pieces:
                at = a
                for p in parts(row["text"][a:b]):
                    s = row["text"].index(p, at)
                    at = s + len(p)
                    if key(p):
                        yield row["person"][s:at].max(), row.get("style", "as-written"), len(whole) == 1


def main(half):
    chosen = json.loads((OUT / "bars.json").read_text())
    lines, lost = [], []
    for lang in LANGS:
        bars = {"none": 0.0, "language": chosen["plain"][lang], "one": chosen["one"], "in use": .00002, "any": chosen["any name"][lang]}
        rows = list(public(lang, half))
        pools = {p: people(lang, half, p) for p in POOLS if p == "faker" or p == "residents" and lang == "it"}
        keys, written = defaultdict(set), defaultdict(set)
        for folk in pools.values():
            for person in folk:
                for name in person:
                    for p in parts(name):
                        keys[key(p)].add(division(p))
        found, words = matches(rows, keys, written)
        number = {k: i for i, k in enumerate(sorted(keys))}
        ids = numpy.array([number[k] for k in found["key"]])
        free, place = found["place"] < 2, found["text"] * 100000 + found["at"]
        for pool, folk in pools.items():
            for n, times in SCOPES.items():
                got = defaultdict(list)
                for scope in scopes(folk, n, times, f"{lang}-{half}-{pool}-{n}"):
                    on = numpy.zeros(len(number), bool)
                    on[[number[k] for k in scope]] = True
                    for name, bar in bars.items():
                        h = on[ids] & free & (found["p"] >= bar)
                        got[name, "texts"].append(100 * len(numpy.unique(found["text"][h])) / len(rows))
                        got[name, "words"].append(1000 * len(numpy.unique(place[h])) / words)
                mean = {k: numpy.mean(v) for k, v in got.items()}
                lines.append([lang, pool, n, *(f"{mean[b, 'texts']:.2f} / {mean[b, 'words']:.2f}" for b in bars),
                              f"{100 * (1 - mean['language', 'words'] / max(mean['none', 'words'], 1e-9)):.0f}"])
        for where, texts in (("corpus", corpus(lang, half)), ("public", rows)):
            by = defaultdict(list)
            for p, style, alone in mentions(texts):
                for k in ("all", style, *(("alone", f"alone, {style}") if alone else ())):
                    by[k].append(p)
            lost.append([lang, where, len(by["all"])] + [
                f"{100 * numpy.mean(numpy.array(by[k]) < bars['language']):.2f} ({len(by[k])})" if by[k] else "-" for k in ("all", "as-written", "lower", "alone", "alone, lower")]
                + [f"{100 * numpy.mean(numpy.array(by['all']) < bars[b]):.2f}" for b in ("one", "in use", "any")])
    print(f"# Trial 3 with the verdict, `{half}`\n\n## Public sentences, free words: texts hit % / wrong replacements in 1,000 words\n")
    print(table(["lang", "names", "people", "every occurrence", "bar of the language", "one bar", "0.00002", "bar set on any name of Faker", "removed by the bar of the language, % of the wrong ones"], lines))
    print("## True mentions left in clear, % (how many)\n")
    print(table(["lang", "texts", "mentions", "all", "as written", "lower", "alone", "alone, lower", "one bar", "0.00002", "bar set on any name of Faker"], lost))


if __name__ == "__main__":
    main(sys.argv[1])
