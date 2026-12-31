"""Tables of the five-language measure: MULTI=folder python3 score.py [KEY ...] > results.md

Reads MULTI/predictions/KEY.jsonl (written by run.py) and MULTI/costs.jsonl (by cost.py), if there.
RIZZO_IT and LISTS (folder with first.txt, last.txt, towns.txt, vocab.txt) add the Italian comparison of v0.7;
PRODUCT_LISTS is the same with the lists of the product (common.txt in place of vocab.txt).
"""
import importlib.util
import json
import os
import re
import sys
from pathlib import Path

from run import CORPUS, LANGS, MODELS

HERE = Path(__file__).parent
_spec = importlib.util.spec_from_file_location("base_score", HERE.parent / "score.py")
base = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(base)
whole_words = base.whole_words

GRID = [i / 100 for i in range(1, 100)]
BUDGET = .01
# variant: (join the address into one score, count the place labels, sum person and address)
VARIANTS = {"A": (False, False), "A+P": (True, False), "A sum": (False, True), "A+P sum": (True, True)}


def wilson(k, n):
    if not n:
        return 0.0, 0.0
    p, z = k / n, 1.96
    middle, half = p + z * z / (2 * n), z * (p * (1 - p) / n + z * z / (4 * n * n)) ** .5
    return max(0.0, (middle - half) / (1 + z * z / n)), min(1.0, (middle + half) / (1 + z * z / n))


def chars(text, tokens, variant):
    """For each character the score of a variant and the kind of the token that gives it."""
    places, summed = VARIANTS[variant]
    score, kind = [0.0] * len(text), [None] * len(text)
    for start, end, person, street, place in tokens:
        address = street + place if places else street
        value = person + address if summed else max(person, address)
        for i in range(*whole_words(text, start, end)):
            if value > score[i]:
                score[i], kind[i] = value, "person" if person >= address else "address"
    return score, kind


def record(row, score, kind):
    """What a row needs to be counted at any threshold."""
    known, entities = set(), []
    for e in row["entities"]:
        known.update(range(e["start"], e["end"]))
        needed = [i for i in range(e["start"], e["end"]) if row["text"][i].isalnum()]
        entities.append((e["label"], e.get("tags", []), min(score[i] for i in needed),
                         all(kind[i] == e["label"] for i in needed)))
    harmless = [score[m.start()] for m in re.finditer(r"\w+", row["text"]) if not known & set(range(*m.span()))]
    return {"lang": row["lang"], "style": row["style"], "city": "city" in row.get("tags", []),
            "entities": entities, "harmless": harmless}


def false_rate(records, t):
    words = [v for r in records if not r["city"] for v in r["harmless"]]
    return sum(v >= t for v in words), len(words)


def threshold(records):
    """The lowest threshold of the grid that marks at most BUDGET of the harmless words; None if none does."""
    for t in GRID:
        k, n = false_rate(records, t)
        if k <= BUDGET * n:
            return t
    return None


def found(records, label, t, keep=lambda tags, style: True, right=False):
    k = n = 0
    for r in records:
        for kind, tags, value, same in r["entities"]:
            if kind == label and keep(tags, r["style"]):
                n += 1
                k += value >= t and (same or not right)
    return k, n


def by_language(records, label, t, right=False):
    return {lang: found([r for r in records if r["lang"] == lang], label, t, right=right)
            for lang in LANGS if any(r["lang"] == lang for r in records)}


def mean(counts):
    return sum(k / n for k, n in counts.values()) / len(counts)


def choose(candidates):
    """candidates: variant -> (mean of names, mean of addresses) on the half to choose. The higher mean of names;
    within 2 points, the higher mean of addresses."""
    best = max(names for names, _ in candidates.values())
    close = {v: c for v, c in candidates.items() if best - c[0] < .02}
    return max(close, key=lambda v: (close[v][1], close[v][0]))


def pct(k, n=None):
    return f"{100 * k:.1f}" if n is None else f"{100 * k / n:.1f}" if n else "-"


def interval(k, n):
    lo, hi = wilson(k, n)
    return f"{pct(k, n)} [{pct(lo)}-{pct(hi)}]"


def measures(records, t):
    out = {}
    for label in ("person", "address"):
        counts = by_language(records, label, t)
        worst = min(counts, key=lambda x: counts[x][0] / max(counts[x][1], 1))
        total = [sum(c[i] for c in counts.values()) for i in (0, 1)]
        right = [sum(c[i] for c in by_language(records, label, t, right=True).values()) for i in (0, 1)]
        out[label] = (counts, worst, total, right)
    k, n = false_rate(records, t)
    city = [r for r in records if r["city"]]
    out["false"] = (k, n)
    out["city"] = (sum(any(v >= t for v in r["harmless"]) for r in city), len(city))
    out["false_lang"] = {lang: false_rate([r for r in records if r["lang"] == lang], t) for lang in LANGS
                         if any(r["lang"] == lang for r in records)}
    return out


def table(header, lines):
    return "\n".join(["| " + " | ".join(header) + " |", "|" + "---|" * len(header)]
                     + ["| " + " | ".join(map(str, line)) + " |" for line in lines]) + "\n"


def read_rows(half):
    return [json.loads(line) for lang in LANGS for line in open(CORPUS / f"{lang}-{half}.jsonl", encoding="utf-8")]


def predictions(key):
    path = Path(os.environ["MULTI"]) / "predictions" / f"{key}.jsonl"
    return {p["id"]: p["tokens"] for p in map(json.loads, open(path, encoding="utf-8"))}


def records_of(rows, tokens, variant):
    return [record(row, *chars(row["text"], tokens[row["id"]], variant)) for row in rows if row["id"] in tokens]


def costs():
    path = Path(os.environ["MULTI"]) / "costs.jsonl"
    runs = {}
    for c in map(json.loads, open(path)) if path.exists() else ():
        runs.setdefault(c["key"], []).append(c)
    # the middle one of the runs, value by value
    return {key: {n: sorted(c[n] for c in got)[len(got) // 2] for n in got[0] if n != "key"} for key, got in runs.items()}


SPLITS = [(tag, lambda tags, style, tag=tag: tag in tags) for tag in (
    "given-only", "surname-only", "full", "surname-first", "common", "word", "foreign", "short", "surname-common",
    "surname-word", "surname-foreign", "surname-particle", "typo")]
SPLITS += [("text " + s, lambda tags, style, s=s: style == s) for s in ("as-written", "lower", "upper")]


def main(keys):
    halves = {h: read_rows(h) for h in ("choose", "measure")}
    cost, results = costs(), {}
    for key in keys:
        tokens = predictions(key)
        r = {}
        for variant in VARIANTS:
            on = {h: records_of(halves[h], tokens, variant) for h in halves}
            t = threshold(on["choose"])
            r[variant] = {"records": on, "t": t,
                          "choose": (mean(by_language(on["choose"], "person", t or .99)),
                                     mean(by_language(on["choose"], "address", t or .99))),
                          "rate": false_rate(on["choose"], t or .99)}
        r["best"] = choose({v: r[v]["choose"] for v in ("A", "A+P")})
        results[key] = r
    five = [k for k in keys if k != "rizzo-it"]

    def summary(at):
        lines = []
        for key in keys:
            variant = results[key]["best"]
            r = results[key][variant]
            t = at or r["t"]
            if t is None:
                lines.append([key, variant, "never reaches 1.0%"])
                continue
            m = measures(r["records"]["measure"], t)
            names, worst, total, right = m["person"]
            c = cost.get(key, {})
            address = m["address"]
            lines.append(
                [key, variant, f"{t:.2f}"]
                + [interval(*names[x]) if x in names else "-" for x in LANGS]
                + [f"{pct(mean(names))} (pooled {interval(*total)})" if len(names) > 1 else "-",
                   f"{worst} {interval(*names[worst])}", pct(*right),
                   pct(mean(address[0])), f"{address[1]} {interval(*address[0][address[1]])}", pct(*address[3]),
                   interval(*m["false"]), interval(*m["city"]),
                   c.get("file_mb", "-"), c.get("peak_mb", "-"),
                   f"{c['p50']}/{c['p95']}" if c else "-"])
        print(table(["model", "variant", "t"] + [f"names {x}" for x in LANGS] + [
            "names mean", "names worst", "right kind", "addr mean", "addr worst", "addr right kind",
            "marked by mistake", "city rows marked", "file MB", "peak MB", "p50/p95 ms"], lines))

    print("# Five languages, `measure` halves\n\nPercent; in brackets the 95% Wilson interval. "
          "`pooled` is over the entities of the five languages together. For rizzo-it only Italian exists.\n")
    print("## Summary at the calibrated threshold\n")
    summary(None)
    print("## Summary at threshold 0.5 (same variant)\n")
    summary(.5)

    print("## Calibration and variant, on `choose`\n")
    print(table(["model", "variant", "t", "names mean", "addr mean", "marked by mistake", "chosen"], [
        [key, v, results[key][v]["t"] or "never", pct(results[key][v]["choose"][0]), pct(results[key][v]["choose"][1]),
         pct(*results[key][v]["rate"]), "*" if results[key]["best"] == v else ""]
        for key in keys for v in VARIANTS]))

    print("## Both variants and their sums on `measure`, each at its own calibrated threshold\n")
    lines = []
    for key in keys:
        for v in VARIANTS:
            r = results[key][v]
            m = measures(r["records"]["measure"], r["t"] or .99)
            lines.append([key, v, r["t"] or "never", pct(mean(m["person"][0])), pct(mean(m["address"][0])),
                          pct(*m["false"])])
    print(table(["model", "variant", "t", "names mean", "addr mean", "marked by mistake"], lines))

    print("## Marked by mistake by language (`measure`, calibrated)\n")
    lines = []
    for key in keys:
        r = results[key][results[key]["best"]]
        m = measures(r["records"]["measure"], r["t"] or .99)
        lines.append([key] + [interval(*m["false_lang"][x]) if x in m["false_lang"] else "-" for x in LANGS])
    print(table(["model", *LANGS], lines))

    ranked = sorted(five, key=lambda k: -mean(by_language(results[k][results[k]["best"]]["records"]["measure"],
                                                          "person", results[k][results[k]["best"]]["t"] or .99)))
    print("## Names by tag and style, five languages together (`measure`, calibrated)\n\nOrdered by names mean.\n")
    lines = []
    for name, keep in SPLITS:
        line = [name]
        for i, key in enumerate(ranked):
            r = results[key][results[key]["best"]]
            k, n = found(r["records"]["measure"], "person", r["t"] or .99, keep)
            if not i:
                line.append(n)
            line.append(pct(k, n))
        lines.append(line)
    if ranked:
        print(table(["split", "n", *ranked], lines))
    if "rizzo-it" in keys and "LISTS" in os.environ:
        italian(halves, results, ranked)


def italian(halves, results, ranked):
    sys.path.insert(0, str(HERE.parent))
    sys.path.insert(0, str(HERE.parents[2] / "recognizer" / "app"))
    sys.dont_write_bytecode = True
    import engine
    import limits
    import rules

    rows = [r for r in halves["measure"] if r["lang"] == "it"]
    model = engine.Engine(os.environ["RIZZO_IT"], 2, limits.PART_CHARS, limits.PART_OVERLAP, limits.PART_TOKENS,
                          limits.FLOOR)
    answers = {r["id"]: model.analyse(r["text"]) for r in rows}

    def lists(folder, common):
        read = lambda f: [line.split("\t") for line in (Path(folder) / f).read_text(encoding="utf-8").split("\n") if line]
        return rules.Lists({"first": [r[0] for r in read("first.txt")], "last": [r[0] for r in read("last.txt")],
                            "comuni": [r[0] for r in read("towns.txt")], "vocab": {w: int(n) for w, n in read(common)}})

    def ruled(text, spans, names):
        """rules.find, keeping for each word whether it is part of an address, as golden.py does."""
        seen = {}

        def watch(frame, event, _):
            if event == "return" and frame.f_code is rules.find.__code__:
                seen.update(zip(frame.f_locals["marks"], frame.f_locals["place"]))

        sys.setprofile(watch)
        out = rules.find(text, spans, names)
        sys.setprofile(None)
        return [(a, b, "address" if seen[a, b] else "person") for a, b, _ in out]

    def records(spans_of):
        out = []
        for row in rows:
            score, kind = [0.0] * len(row["text"]), [None] * len(row["text"])
            for a, b, k in spans_of(row):
                for i in range(*whole_words(row["text"], a, b)):
                    score[i], kind[i] = 1.0, k
            out.append(record(row, score, kind))
        return out

    scored = lambda row: [(s.start, s.end, s.score) for s in answers[row["id"]]]
    ways = {
        "rizzo-it, model alone, person and address spans >= 0.5": lambda row: [
            (s.start, s.end, s.kind) for s in answers[row["id"]] if s.score >= .5 and s.kind in ("person", "address")],
        "rizzo-it, rules without lists": lambda row: ruled(row["text"], scored(row), None),
    }
    for label, variable, common in (("lists of design161", "LISTS", "vocab.txt"),
                                    ("lists of the product", "PRODUCT_LISTS", "common.txt")):
        if variable in os.environ:
            names = lists(os.environ[variable], common)
            ways[f"rizzo-it, rules and {label}"] = lambda row, names=names: ruled(row["text"], scored(row), names)
    everything = {way: records(f) for way, f in ways.items()}
    everything = {way: (r, .5) for way, r in everything.items()}
    for key in ["rizzo-it", *ranked]:
        r = results[key][results[key]["best"]]
        everything[f"{key} {results[key]['best']} at t={r['t']}"] = (
            [x for x in r["records"]["measure"] if x["lang"] == "it"], r["t"] or .99)
    lines = []
    for way, (r, t) in everything.items():
        m = measures(r, t)
        lines.append([way] + [interval(*m[x][2]) for x in ("person", "address")]
                     + [pct(*m[x][3]) for x in ("person", "address")] + [interval(*m["false"]), interval(*m["city"])])
    print("## Italian, `it-measure`\n\nThe first rows are at the thresholds of the product (rules 0.5, weak 0.15, "
          "floor 0.05); the others at their calibrated thresholds, chosen on the five languages.\n")
    print(table(["solution", "names", "addresses", "names right kind", "addr right kind", "marked by mistake",
                 "city rows marked"], lines))


if __name__ == "__main__":
    present = sorted((Path(os.environ["MULTI"]) / "predictions").glob("*.jsonl"))
    known = [k for k in MODELS if any(p.stem == k for p in present)]
    main(sys.argv[1:] or known)
