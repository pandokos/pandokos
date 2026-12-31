"""Every table on one half: python3 measure.py choose|measure. Settings: decisions.json. Writes NAMES_OUT/tables-HALF.{json,md}.

Prints no name. `spans.py` must have run for the same half.
"""
import json
import re
import sys

from cases import DATA, OUT, PAIRS, build, corpus, listed, supplement
from judge import COLUMNS, NAME, Table, judge, markdown, word_by_word
from parts import V07_PARTICLES, baseline, capitals, decisions, groups, library, units, with_lists, words_of

D = decisions()
AS_IS, LIB, LIB_LISTS, BASE, BASE_LISTS, V07, INE = (
    "library as it comes", "library chosen", "library + lists", "baseline", "baseline + lists", "v0.7", "library + INE first names")
METHODS = (AS_IS, LIB, LIB_LISTS, BASE, BASE_LISTS, V07, INE)


def answers(text, pair, before=""):
    """{method: (role of each word, joins)}"""
    lang, source = pair[:2], "it" if pair == "it-IT" else pair
    chosen = library(text, D["library"][lang], lang, "tags", "courtesy")[:2]
    base = baseline(text)
    out = {AS_IS: library(text, "pack" if lang == "es" else "default", lang)[:2], LIB: chosen, BASE: base,
           LIB_LISTS: with_lists(text, *chosen, source, before), BASE_LISTS: with_lists(text, *base, source, before)}
    if lang == "it":
        out[V07] = with_lists(text, *baseline(text.replace(",", " "), V07_PARTICLES), source, before, keep_comma=False)
    if lang == "es":
        out[INE] = with_lists(text, *chosen, "es-INE", before)
    return out


def of_items(pair, items, title, t, rows):
    for item, weight in items:
        got = answers(item["text"], pair, item["before"])
        for row in rows(item):
            for m, (role, joins) in got.items():
                t.add((title, pair, row), m, judge(item, role, joins), weight)


def of_capitals(pair, items, title, t):
    for item in items:
        names = [i for i, r in enumerate(item["roles"]) if r in (*NAME, "initial") and item["right"][i]]
        if not names:
            continue
        kind = "one part in capitals" if "LAST" in item["case"] else item["style"]
        for way in D["capitals"]:
            new = capitals(item["text"], D["library"][pair[:2]], pair[:2], way)
            good = all(new[i] == w or isinstance(w, list) and new[i] in w for i in names for w in [item["right"][i]])
            for row in [kind] + [f"{kind}, particle"] * (item["case"].lower().find("particle") >= 0 or "particle" in item["cross"]):
                t.add((title, pair, row), way, {"right": good})


CUT = re.compile(r"[\n\r\t;:|!?\"<>{}\[\]()]+")


def of_spans(pair, half, t):
    """The same with the spans of the model. A part is right when it has exactly the words of a true part."""
    spans = json.loads((OUT / f"spans-{pair}-{half}.json").read_text())
    with open(DATA / f"{pair}-{half}.jsonl", encoding="utf-8") as f:
        rows = [json.loads(line) for line in f]
    bare = lambda s: re.sub(r"^\W+|\W+$", "", s)
    for row, found in zip(rows, spans):
        text = row["text"]
        for e in row["entities"]:
            if e["label"] != "person":
                continue
            item = build([x for p in e["parts"] for x in ((text[p["start"]:p["end"]], p["part"]), (" ", None))], "")
            cuts = word_by_word(item)
            true = []  # words of the name with their places in the text
            for p in e["parts"]:
                true += [(p["start"] + a, p["start"] + b) for a, b in words_of(text[p["start"]:p["end"]])]
            near = [(a, b) for a, b in found if a < e["end"] and e["start"] < b]
            covered = [any(a < y and x < b for a, b in near) for x, y in true]
            names = [i for i, r in enumerate(item["roles"]) if r in NAME]
            if not near:
                how = "missed"
            elif not all(covered[i] for i in names):
                how = "words missing"
            elif len(near) > 1:
                how = "in two or more spans"
            elif near[0][0] < e["start"] or near[0][1] > e["end"]:
                other = any(o is not e and o["label"] == "person" and near[0][0] < o["end"] and o["start"] < near[0][1] for o in row["entities"])
                how = "with another person" if other else "with other words"
            else:
                how = "exact"
            for cut in (False, True):
                pieces = []
                for a, b in near:
                    at = a
                    for m in [*CUT.finditer(text, a, b), None]:
                        end = m.start() if m else b
                        if cut or not m:
                            pieces += [(at, end)] if text[at:end].strip() else []
                            at = m.end() if m else b
                results = {}
                for a, b in pieces:
                    here = words_of(text[a:b])
                    for m, (role, joins) in answers(text[a:b], pair, text[max(0, a - 40):a]).items():
                        r = results.setdefault(m, {"units": [], "groups": [], "role": {}, "clear": set(), "other": False})
                        same = [next((i for i, (x, y) in enumerate(true) if a + p < y and x < a + q
                                      and bare(text[a + p:a + q]) == bare(text[x:y])), None) for p, q in here]
                        r["units"] += [{same[i] for i in g} for _, g in units(role, joins)]
                        r["groups"] += [{same[i] for i in g} for g in groups(role, joins)]
                        r["other"] |= any(s is None and role[i] in NAME for i, s in enumerate(same))
                        for i, s in enumerate(same):
                            if s is not None:
                                r["role"][s] = role[i]
                                r["clear"] |= {s} if role[i] not in NAME else set()
                for m in METHODS:
                    if pieces and m not in results or m == V07 and pair != "it-IT" or m == INE and pair != "es-ES":
                        continue
                    r = results.get(m, {"units": [], "groups": [], "role": {}, "clear": set(), "other": False})
                    good = all(set(u) in r["units"] for u in item["units"])
                    roles = all(r["role"].get(i) == item["roles"][i] for i in names)
                    got = {"boundaries": good, "word by word": all(set(u) in r["groups"] for u in cuts), "roles": roles, "all": good and roles, "leak": any(i in r["clear"] for i in names), "excess": r["other"]}
                    for line in ("all", how):
                        t.add((("spans", "spans cut")[cut], pair, line), m, got)


def main(half):
    t, c = Table(), Table()
    for pair in PAIRS:
        items = corpus(pair, half)
        of_items(pair, [(i, 1) for i in items], "texts", t, lambda i: ["all", i["case"], *i["cross"], f"written {i['style']}"])
        of_capitals(pair, items, "texts", c)
        items = supplement(pair, half)
        of_items(pair, [(i, 1) for i in items], "supplementary", t, lambda i: ["all", i["case"], f"written {i['style']}"])
        of_capitals(pair, items, "supplementary", c)
        items = listed(pair, half)
        of_items(pair, [(i, 1) for i, _ in items], "lists, distinct", t, lambda i: ["all", i["case"], *i["cross"]])
        if pair == "it-IT":
            of_items(pair, items, "lists, by holders", t, lambda i: ["all", i["case"], *i["cross"]])
        of_spans(pair, half, t)
        print(pair, half, "done", flush=True)
    (OUT / f"tables-{half}.json").write_text(json.dumps({"parts": t.dump(), "capitals": c.dump()}))
    with open(OUT / f"tables-{half}.md", "w", encoding="utf-8") as f:
        titles = list(dict.fromkeys(k[0][0] for k in t.total))
        for title in titles:
            rows = list(dict.fromkeys(k[0][2] for k in t.total if k[0][0] == title))
            for column in COLUMNS:
                if title.startswith("spans") and column in ("bare particle", "mixed"):
                    continue
                f.write(f"\n## {title}: {column}\n\n")
                lines = [[row, m] + [t.share((title, p, row), m, column) for p in PAIRS] for row in rows for m in METHODS
                         if any(t.total[(title, p, row), m] for p in PAIRS)]
                f.write(markdown(["", "", *PAIRS], lines))
            f.write(f"\n## {title}: names counted\n\n")
            f.write(markdown(["", *PAIRS], [[row] + [t.total[(title, p, row), BASE] for p in PAIRS] for row in rows]))
        for title in ("texts", "supplementary"):
            rows = list(dict.fromkeys(k[0][2] for k in c.total if k[0][0] == title))
            f.write(f"\n## capitals, {title}\n\n")
            f.write(markdown(["", "", *PAIRS], [[row, w] + [c.share((title, p, row), w, "right") for p in PAIRS] for row in rows for w in D["capitals"]]
                             + [[row, "names"] + [c.total[(title, p, row), D["capitals"][0]] for p in PAIRS] for row in rows]))


if __name__ == "__main__":
    main(sys.argv[1])
