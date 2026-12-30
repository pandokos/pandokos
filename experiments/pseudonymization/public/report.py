"""The tables: PUBLIC=folder python3 report.py > results.md      (standard library only)

Also writes PUBLIC/out/misses.jsonl (values no way finds whole) and PUBLIC/out/marked.jsonl (words marked outside the
annotations by the reading of names and addresses).
"""
import collections
import json
import re

from common_p import DATA, LANGS, NAMES, OUT, THRESHOLD, read, words, write

WAYS = ["P0", "P", "N"]
LEAST = 30


def whole_words(text, start, end):
    while start < end and not text[start].isalnum():
        start += 1
    if start == end:
        return start, end
    while start and text[start - 1].isalnum():
        start -= 1
    while end < len(text) and text[end].isalnum():
        end += 1
    return start, end


def names_only(p):
    person, address = p.get("person", 0), p.get("address", 0) + p.get("place", 0)
    return max(("person", person), ("address", address), key=lambda x: x[1])


def every_kind(p):
    return max(p.items(), key=lambda x: x[1])


def chars(text, tokens, reading):
    """The kind of each marked character."""
    score, kind = [0.0] * len(text), [None] * len(text)
    for a, b, p in tokens:
        k, value = reading(p)
        if value >= THRESHOLD:
            for i in range(*whole_words(text, a, b)):
                if value > score[i]:
                    score[i], kind[i] = value, k
    return kind


def with_places(text, kind):
    """A place next to an address, with only spaces and punctuation between, is a part of it."""
    runs = [[m.start(), m.end()] for m in words(text)]
    for order in (runs, runs[::-1]):
        last = None
        for a, b in order:
            if kind[a] == "place" and last == "address":
                kind[a:b] = ["address"] * (b - a)
            last = kind[a]
    return kind


def pct(k, n):
    return f"{100 * k / n:.1f}" if n >= LEAST else f"({k} of {n})" if n else "-"


def table(header, lines):
    print("| " + " | ".join(header) + " |\n|" + "---|" * len(header))
    for line in lines:
        print("| " + " | ".join(map(str, line)) + " |")
    print()


def main():
    texts = read(DATA / "texts.jsonl")
    rules = {r["id"]: r for r in read(OUT / "rules.jsonl")}
    model = {r["id"]: r["tokens"] for r in read(OUT / "model.jsonl")}
    absent = sum(t["id"] not in model for t in texts)
    if absent:
        print(f"**{absent} texts not read by the model yet: left out.**\n")
    n, hit = collections.Counter(), collections.Counter()   # (set, lang, row[, column])
    free, marked, by_kind = collections.Counter(), collections.Counter(), collections.Counter()
    values = collections.defaultdict(lambda: collections.defaultdict(list))
    misses, outside = [], []
    for t in texts:
        if t["id"] not in model:
            continue
        text, found, tokens = t["text"], rules[t["id"]], model[t["id"]]
        names = chars(text, tokens, names_only)
        every = with_places(text, chars(text, tokens, every_kind))
        for e in t["entities"]:
            a, b, kinds = e["start"], e["end"], set(e["kinds"])
            key = (t["set"], t["lang"], e["row"])
            need = [i for i in range(a, b) if text[i].isalnum()]
            got = {"names": all(names[i] for i in need), "all": all(every[i] for i in need),
                   "all, right kind": all(every[i] in kinds for i in need),
                   "names, right kind": all(names[i] in kinds for i in need),
                   "all, overlap": any(every[i] for i in need), "names, overlap": any(names[i] for i in need)}
            got["as annotated"] = all(names[i] for i in range(a, e.get("as_annotated", b)) if text[i].isalnum())
            for w in WAYS:
                r = got[w] = any(k in kinds and x <= a and y >= b for x, y, k, *_ in found[w])
                got[w + ", overlap"] = any(k in kinds and x < b and a < y for x, y, k, *_ in found[w])
                covered = {i for x, y, *_ in found[w] for i in range(x, y)}
                got[w + ", any kind"] = all(i in covered for i in need)
                got[w + "+names"], got[w + "+all"] = r or got["names"], r or got["all"]
                got[w + "+all, right kind"] = r or got["all, right kind"]
                got[w + "+all, overlap"] = got[w + ", overlap"] or got["all, overlap"]
            n[key] += 1
            for c, yes in got.items():
                hit[(*key, c)] += yes
            values[key][text[a:b]].append(got["names"])
            if not got["N+all"] or not got["P+all"] or e["row"] in ("person", "address", "person, one word") and not got["names"]:
                misses.append({"id": t["id"], "row": e["row"], "value": text[a:b], "ways": [c for c in got if got[c]],
                               "around": text[max(0, a - 60):b + 40],
                               "left": [m.group() for m in words(text[a:b]) if not every[a + m.start()]]})
        if not t["random"]:
            continue
        known = {i for a, b in t["known"] for i in range(a, b)}
        spots = {w: {i for x, y, *_ in found[w] for i in range(x, y)} for w in WAYS}
        for m in words(text):
            place = range(*m.span())
            if known & set(place):
                continue
            key = (t["set"], t["lang"])
            free[key] += 1
            a, b = bool(names[m.start()]), bool(every[m.start()])
            marked[(*key, "names")] += a
            marked[(*key, "all")] += b
            if b:
                by_kind[t["set"], every[m.start()]] += 1
            if a:
                outside.append({"id": t["id"], "word": m.group(), "kind": names[m.start()],
                                "around": text[max(0, m.start() - 50):m.end() + 40]})
            for w in WAYS:
                r = any(i in spots[w] for i in place)
                marked[(*key, w)] += r
                marked[(*key, w + "+names")] += r or a
                marked[(*key, w + "+all")] += r or b
            for w in WAYS:
                for kind in {k for x, y, k, *_ in found[w] if x < m.end() and m.start() < y}:
                    by_kind[t["set"], w, kind] += 1
    write(OUT / "misses.jsonl", misses)
    write(OUT / "marked.jsonl", outside)

    SETS = [("finance", LANGS), ("encyclopedia", LANGS), ("templates", ["en"])]


    def add(s, langs, row, column=None):
        keys = [(s, x, row) for x in langs]
        return sum(n[k] if column is None else hit[(*k, column)] for k in keys)


    print("## Names, addresses and places: the model alone (no rule looks for them)\n")
    print("n; found whole by the reading of names and addresses; by the reading of every kind; the same with the right kind; "
          "any overlap (names and addresses)\n")
    lines = []
    for s, langs in SETS:
        for row in ("person", "person, one word", "address", "address, a part alone", "postcode alone", "place"):
            for x in [[l] for l in langs] + ([langs] if len(langs) > 1 else []):
                k = add(s, x, row)
                if k:
                    lines.append([s, row, x[0] if len(x) == 1 else "all", k] + [pct(add(s, x, row, c), k) for c in (
                        "names", "as annotated", "all", "all, right kind", "names, overlap")])
    table(["set", "value", "language", "n", "names+addresses", "the same, country included", "all kinds", "right kind", "overlap"], lines)

    print("## The other kinds: rules alone, model alone (every kind), together\n")
    head = ["value", "language", "n", *WAYS, "model", *(w + "+model" for w in WAYS), "model, right kind", "P+model, right kind",
            "N+model, right kind", "N+model, overlap"]
    columns = [*WAYS, "all", *(w + "+all" for w in WAYS), "all, right kind", "P+all, right kind", "N+all, right kind", "N+all, overlap"]
    for s, langs in SETS:
        rows = sorted({k[2] for k in n if k[0] == s} - {"person", "person, one word", "address", "address, a part alone", "postcode alone",
                                                       "place"})
        if not rows:
            continue
        print(f"### {s}\n")
        lines = []
        for row in rows:
            for x in [[l] for l in langs] + ([langs] if len(langs) > 1 else []):
                k = add(s, x, row)
                if k >= (LEAST if len(x) == 1 and len(langs) > 1 else 1):
                    lines.append([row, x[0] if len(x) == 1 else "all", k] + [pct(add(s, x, row, c), k) for c in columns])
        table(head, lines)

    print("## A finding of the rules of another kind covers the value too (%, languages together)\n")
    lines = []
    for s, langs in SETS:
        for row in sorted({k[2] for k in n if k[0] == s}):
            k = add(s, langs, row)
            c = [add(s, langs, row, w + ", any kind") for w in WAYS]
            if k >= LEAST and any(c):
                lines.append([s, row, k] + [f"{pct(add(s, langs, row, w), k)} / {pct(y, k)}" for w, y in zip(WAYS, c)])
    table(["set", "value", "n"] + [f"{w}: right kind / any" for w in WAYS], lines)

    print("## Words outside every annotation, marked per 100\n")
    lines = []
    for s, langs in SETS:
        for x in [[l] for l in langs] + ([langs] if len(langs) > 1 else []):
            k = sum(free[s, l] for l in x) or 1
            lines.append([s, x[0] if len(x) == 1 else "all", k] + [f"{100 * sum(marked[s, l, c] for l in x) / k:.2f}" for c in (
                *WAYS, "names", "all", "P0+names", "P+names", "N+names", "P0+all", "P+all", "N+all")])
    table(["set", "language", "words", *WAYS, "model, names+addresses", "model, all", *(w + "+names" for w in WAYS),
           *(w + "+all" for w in WAYS)], lines)
    print("By kind, words for each 100 (all languages of the set):\n")
    lines = []
    for s, langs in SETS:
        k = sum(free[s, l] for l in langs) or 1
        lines.append([s, "model"] + [f"{100 * by_kind[s, c] / k:.2f}" for c in (*NAMES, "vat")])
        for w in WAYS:
            lines.append([s, w] + [f"{100 * by_kind[s, w, c] / k:.2f}" for c in (*NAMES, "vat")])
    table(["set", "way", *NAMES, "vat"], lines)

    print("## Repeated values\n\nEvery different value counted once, by the share of its occurrences found (names and addresses reading).\n")
    lines = []
    for s, langs in SETS:
        for row in ("person", "address"):
            for x in langs:
                v = values[s, x, row]
                if len(v) >= LEAST:
                    lines.append([s, row, x, len(v), f"{100 * sum(sum(h) / len(h) for h in v.values()) / len(v):.1f}"])
    table(["set", "value", "language", "different values", "found"], lines)


if __name__ == "__main__":
    main()
