"""The tables, from the counts of measure.py: python3 report.py [HALF] > tables.md. Never prints a text."""
import pickle
import sys

import numpy

from variants import OUT, PAIRS

FORMS = ("conversation", "structured", "mixed")
STATES = ("one span", "several tags", "cut", "missed")
random = numpy.random.default_rng(4)


def interval(hit, template):
    """95%: the sentences drawn again 2000 times, all the values of a sentence together, as in ../m4."""
    groups = {}
    for h, t in zip(hit, template):
        groups.setdefault(t, []).append(h)
    good, size = numpy.array([(sum(g), len(g)) for g in groups.values()]).T
    draw = random.integers(0, len(size), (2000, len(size)))
    return (*numpy.percentile(100 * good[draw].sum(1) / size[draw].sum(1), (2.5, 97.5)), len(size))


def table(header, lines):
    show = lambda x: f"{x:.1f}" if isinstance(x, float) else str(x)
    print("| " + " | ".join(header) + " |\n|" + "---|" * len(header))
    for line in lines:
        print("| " + " | ".join(map(show, line)) + " |")
    print()


def main(half="measure"):
    data = pickle.loads((OUT / f"counts-{half}.pkl").read_bytes())
    keys = list(data[PAIRS[0]]["ways"])
    pick = {p: {k: numpy.array([i for i, v in enumerate(d["values"]) if v["kind"] == k]) for k in
                {v["kind"] for v in d["values"]}} for p, d in data.items()}
    harmless = lambda p, key, kind, forms=FORMS: 100 * sum(data[p]["ways"][key]["harmless"][kind].get(x, 0) for x in forms) \
        / sum(data[p]["size"].get(x, 0) for x in forms)
    print(f"# `{half}`: address, rules and model together\n")
    print("## 1. One span, % [95% by sentences]; harmless words in 100 marked address. Bold: at least 90 and at most 3\n")
    lines = []
    for key in keys:
        line, passed, above, means = [*key], 0, 0, []
        for p in PAIRS:
            v, at = data[p]["values"], pick[p]["address"]
            hit = [s == "one span" for s in data[p]["ways"][key]["state"]]
            r, h = 100 * numpy.mean(hit), harmless(p, key, "address")
            low, high, n = interval(hit, [v[i]["template"] for i in at])
            ok = r >= 90 and h <= 3
            passed, above = passed + ok, above + (ok and low >= 90)
            means.append(r)
            line.append(f"{'**' if ok else ''}{r:.1f}{'**' if ok else ''} [{low:.0f}-{high:.0f}] {h:.2f}")
        lines.append([*line, float(numpy.mean(means)), f"{passed} of 6", above])
    table(["variant", "design", *PAIRS, "mean", "pass", "whole interval at 90 or more"], lines)
    print("Addresses and distinct sentences: " + ", ".join(
        f"{p} {len(pick[p]['address'])} / {len({data[p]['values'][i]['template'] for i in pick[p]['address']})}" for p in PAIRS) + "\n")

    print("## 2. One span / covered with several tags / cut / missed, %; addresses that share a span with another; % whose span goes "
          "on beyond them\n")
    lines = []
    for key in keys:
        line = [*key]
        for p in PAIRS:
            s = data[p]["ways"][key]["state"]
            line.append(" / ".join(f"{100 * s.count(x) / len(s):.1f}" for x in STATES) + f"; {data[p]['ways'][key]['merged']}")
        lines.append([*line, sum(data[p]["ways"][key]["merged"] for p in PAIRS),
                      100 * float(numpy.mean([x for p in PAIRS for x in data[p]["ways"][key]["wide"]]))])
    table(["variant", "design", *PAIRS, "sharing", "wider"], lines)

    print("## 3. All kinds: harmless words in 100, by pair, and by form for address / all\n")
    lines = []
    for key in keys:
        n = {f: sum(data[p]["size"].get(f, 0) for p in PAIRS) for f in FORMS}
        by = lambda kind, f: 100 * sum(data[p]["ways"][key]["harmless"][kind].get(f, 0) for p in PAIRS) / n[f]
        lines.append([*key, *(f"{harmless(p, key, 'all'):.2f}" for p in PAIRS),
                      *(f"{by('address', f):.2f} / {by('all', f):.2f}" for f in FORMS)])
    table(["variant", "design", *PAIRS, *FORMS], lines)

    print("## 4. One span by form, six pairs\n")
    lines = []
    for key in keys:
        line = [*key]
        for form in FORMS:
            hit = [s == "one span" for p in PAIRS for i, s in zip(pick[p]["address"], data[p]["ways"][key]["state"])
                   if data[p]["values"][i]["form"] == form]
            line.append(f"{100 * numpy.mean(hit):.1f} ({len(hit)})")
        for tag in ("no-number", "abbrev", "lines", "bare"):
            hit = [s == "one span" for p in PAIRS for i, s in zip(pick[p]["address"], data[p]["ways"][key]["state"])
                   if tag in data[p]["values"][i]["tags"]]
            line.append(f"{100 * numpy.mean(hit):.1f} ({len(hit)})")
        lines.append(line)
    table(["variant", "design", *FORMS, "no number", "abbreviated", "over lines", "bare"], lines)

    print("## 5. Places: right [95% by sentences]; touched by an address, %; harmless words in 100 marked place\n")
    lines = []
    for key in keys:
        line, passed = [*key], 0
        for p in PAIRS:
            w, at = data[p]["ways"][key], pick[p]["place"]
            r, h = 100 * w["generic"][at].mean(), harmless(p, key, "place")
            low, high, _ = interval(w["generic"][at], [data[p]["values"][i]["template"] for i in at])
            passed += r >= 90 and h <= 3
            line.append(f"{r:.1f} [{low:.0f}-{high:.0f}]; {100 * w['by address'][at].mean():.1f}; {h:.2f}")
        lines.append([*line, f"{passed} of 6"])
    table(["variant", "design", *PAIRS, "pass"], lines)

    print("## 6. The other kinds, six pairs: right / touched by an address, %\n")
    kinds = sorted({k for p in PAIRS for k in pick[p]} - {"address", "place"})
    lines = []
    for key in keys:
        line = [*key]
        for k in kinds:
            both = [(data[p]["ways"][key]["generic"][i], data[p]["ways"][key]["by address"][i]) for p in PAIRS for i in pick[p].get(k, ())]
            line.append(" / ".join(f"{100 * x:.1f}" for x in numpy.mean(both, 0)))
        lines.append(line)
    table(["variant", "design", *kinds], lines)


if __name__ == "__main__":
    main(*sys.argv[1:])
