"""The tables, from the counts of measure.py: python3 report.py [HALF] > tables.md. Never prints a text."""
import json
import pickle
import sys
from collections import Counter

import numpy

from halves import HERE, M4, PAIRS
from stack import FINDINGS, SHARED

KINDS = ("person", "address", "place", "email", "phone", "card", "bank_account", "tax_code", "vat", "identity_document",
         "birth_date", "date", "organization", "account", "secret", "network_address", "url", "coordinates", "vehicle")
FORMS = ("conversation", "structured", "mixed")
DESIGNS = ("P-a", "P-b", "N")
R = json.loads((HERE / "decisions.json").read_text())["reading"]
random = numpy.random.default_rng(4)


class Pool:
    """One pair, or the six together."""

    def __init__(self, files):
        self.values = [v for f in files for v in f["values"]]
        self.kind = numpy.array([v["kind"] for v in self.values])
        self.files = files

    def pick(self, kind, keep=lambda v: True):
        return numpy.array([i for i in numpy.flatnonzero(self.kind == kind) if keep(self.values[i])], int)

    def hits(self, way, what):
        return numpy.concatenate([f["ways"][way][what] for f in self.files])

    def rate(self, way, what, at):
        return 100 * self.hits(way, what)[at].mean() if len(at) else float("nan")

    def harmless(self, way, name, forms=None):
        n = sum(v for f in self.files for k, v in f["harmless"].items() if not forms or k in forms)
        k = sum(v for f in self.files for x, v in f["ways"][way]["harmless"].get(name, {}).items() if not forms or x in forms)
        return 100 * k / n

    def wrong(self, way, name):
        """Share of the values of other kinds that a word of this finding kind touches."""
        name = name if name in FINDINGS else SHARED[name]
        rows = [i for i, v in enumerate(self.values) if name not in {x for k in (v["kind"], *v["also"])
                                                                    for x in (k, SHARED.get(k, k))}]
        return 100 * self.hits(way, "touched")[rows, FINDINGS.index(name)].mean()


def own(kind):
    """The harmless words of a kind: those of the group it shares, for the kinds the model cannot tell apart."""
    return kind + "+" if kind in SHARED else kind


def interval(pool, way, what, at):
    """95%: sentences drawn again with replacement, all the values of a sentence together. For a share near 0 or 100 the
    draws are all equal, so the bounds are never narrower than Wilson's with one observation for each sentence."""
    hit = pool.hits(way, what)[at]
    groups = {}
    for i, h in zip(at, hit):
        groups.setdefault((pool.values[i]["pair"], pool.values[i]["template"]), []).append(h)
    good, size = numpy.array([(sum(g), len(g)) for g in groups.values()]).T
    draw = random.integers(0, len(size), (2000, len(size)))
    low, high = numpy.percentile(good[draw].sum(1) / size[draw].sum(1), (2.5, 97.5))
    p, n, z = hit.mean(), len(size), 1.96
    middle, half = (p + z * z / (2 * n)) / (1 + z * z / n), z * (p * (1 - p) / n + z * z / (4 * n * n)) ** .5 / (1 + z * z / n)
    return 100 * low, 100 * high, 100 * (middle - half), 100 * min(1, middle + half), n


def table(header, lines):
    show = lambda x: "-" if isinstance(x, float) and numpy.isnan(x) else f"{x:.1f}" if isinstance(x, float) else str(x)
    print("| " + " | ".join(header) + " |\n|" + "---|" * len(header))
    for line in lines:
        print("| " + " | ".join(map(show, line)) + " |")
    print()


def main(half="measure"):
    files = {p: pickle.load(open(M4 / f"counts-{p}-{half}.pkl", "rb")) for p in PAIRS}
    pools = {p: Pool([f]) for p, f in files.items()} | {"all": Pool(list(files.values()))}
    whole = pools["all"]
    exists = lambda p, k: len(pools[p].pick(k)) > 0
    print(f"# Tables on `{half}`\n\nReading of the model: {R}. Right kind: that kind or the shared group (`code`, `date`).\n")

    print("## 1. Whole and of the right kind, with rules and model together; [95% by sentences; lower bound if one "
          "observation a sentence]; harmless words per 100 of its own findings\n")
    verdict = {}
    for d in DESIGNS:
        lines = []
        for k in KINDS:
            line = [k]
            for p in PAIRS:
                if not exists(p, k):
                    line.append("-")
                    continue
                at = pools[p].pick(k)
                r, h = pools[p].rate((d, R), "generic", at), pools[p].harmless((d, R), own(k))
                low, high, w, _, n = interval(pools[p], (d, R), "generic", at)
                ok = r >= 90 and h <= 3
                verdict[d, k, p] = ok, low, w, h, r
                line.append(f"{'**' if ok else ''}{r:.1f}{'**' if ok else ''} [{low:.0f}-{high:.0f}; {w:.0f}] {h:.1f}")
            lines.append(line)
        print(f"### {d}\n")
        table(["kind", *PAIRS], lines)
    print("## 2. Verdict: at least 90 whole of the right kind and at most 3 harmless words, by number of pairs\n")
    lines = []
    for k in KINDS:
        for d in DESIGNS:
            got = {p: verdict[d, k, p] for p in PAIRS if (d, k, p) in verdict}
            lines.append([k, d, f"{sum(v[0] for v in got.values())} of {len(got)}",
                          ", ".join(p for p, v in got.items() if not v[0]) or "none",
                          "yes" if all(v[0] for v in got.values()) else "no",
                          sum(v[1] >= 90 for v in got.values())])
    table(["kind", "design", "pairs passed", "failed", "passes in all", "pairs whose interval is all above 90"], lines)

    print("## 3. Rules alone, model alone, together\n")
    print("covered: whole under anything; strict: under that kind; right: that kind or the shared group; h: harmless words "
          "per 100 of its own findings (shared group included); o: share of values of other kinds touched by findings of that "
          "very kind (birth_date: the group date).\n")
    heads = ["kind", "pair", "n"]
    ways = [("model", ("model", R))] + [(f"{d} {c}", (d, "rules" if c == "rules" else R)) for d in DESIGNS
                                        for c in ("rules", "together")]
    lines = []
    for k in KINDS:
        for p in ("all", *PAIRS):
            if not exists(p, k):
                continue
            at = pools[p].pick(k)
            line = [k, p, len(at)]
            for _, w in ways:
                line.append(" / ".join(f"{x:.1f}" for x in (
                    pools[p].rate(w, "any", at), pools[p].rate(w, "strict", at), pools[p].rate(w, "generic", at),
                    pools[p].harmless(w, own(k)), pools[p].wrong(w, k))))
            lines.append(line)
    table(heads + [f"{n}: covered / strict / right / h / o" for n, _ in ways], lines)

    print("## 4. All kinds together\n")
    every = numpy.arange(len(whole.values))
    lines = []
    for w in whole.files[0]["ways"]:
        if "module" in w[0]:
            continue
        kinds = whole.hits(w, "touched")
        right = whole.hits(w, "generic")
        other = numpy.array([[f not in {x for y in (v["kind"], *v["also"]) for x in (y, SHARED.get(y, y))} for f in FINDINGS]
                             for v in whole.values])
        lines.append([*w, whole.rate(w, "any", every), whole.rate(w, "strict", every), 100 * right.mean(),
                      100 * (right & (kinds & other).any(1)).mean(), *(f"{pools[p].harmless(w, 'all'):.2f}" for p in ("all", *PAIRS))])
    table(["design", "column", "covered", "strict", "right", "right and also marked as another kind", "harmless/100",
           *PAIRS], lines)
    print("### The shared groups of the model\n")
    lines = [[*w, g, f"{whole.harmless(w, g):.2f}", whole.wrong(w, g)] for w in [("model", R), *((d, R) for d in DESIGNS)]
             for g in ("code", "date")]
    table(["design", "column", "group", "harmless/100", "values of other kinds touched"], lines)

    print("## 5. bare, mistyped, text forms (six pairs; right kind, together)\n")
    keeps = [("bare", lambda v: "bare" in v["tags"]), ("not bare", lambda v: "bare" not in v["tags"]),
             ("mistyped", lambda v: "mistyped" in v["tags"]),
             *((f, lambda v, f=f: v["form"] == f) for f in FORMS)]
    for what, title in (("generic", "right kind"), ("any", "covered by anything")):
        for name, w in (("model alone", ("model", R)), *((f"{d} {c}", (d, c)) for d in ("P-b", "N") for c in ("rules", R))):
            print(f"### {name}, {title}\n")
            lines = []
            for k in KINDS:
                line = [k]
                for _, keep in keeps:
                    at = whole.pick(k, keep)
                    line.append(f"{whole.rate(w, what, at):.1f} ({len(at)})" if len(at) else "-")
                line += [f"{whole.harmless(w, own(k), (f,)):.1f}" for f in FORMS]
                lines.append(line)
            table(["kind", *(n for n, _ in keeps), *(f"harmless, {f}" for f in FORMS)], lines)
    print("### Harmless words by form, all kinds\n")
    table(["design", "column", *FORMS], [[*w, *(f"{whole.harmless(w, 'all', (f,)):.1f}" for f in FORMS)]
                                       for w in [("model", R), *((d, c) for d in DESIGNS for c in ("rules", R))]])

    print("## 6. National codes: Presidio's own classes against the table (rules alone, right kind strict; then together)\n")
    lines = []
    for p in PAIRS:
        for code in sorted({(v["kind"], v["code"]) for v in pools[p].values
                            if v["kind"] in ("tax_code", "vat", "identity_document", "vehicle", "bank_account")}):
            at = pools[p].pick(code[0], lambda v: v["code"] == code[1])
            good = pools[p].pick(code[0], lambda v: v["code"] == code[1] and "mistyped" not in v["tags"])
            lines.append([p, *code, len(at), *(pools[p].rate((d, "rules"), "strict", at) for d in
                                                ("P-a any score", "P-a", "P-b", "N")),
                          *(pools[p].rate((d, "rules"), "strict", good) for d in ("P-a any score", "P-a", "P-b", "N")),
                          pools[p].rate(("model", R), "generic", at),
                          *(pools[p].rate((d, R), "generic", at) for d in ("P-a", "P-b", "N"))])
    table(["pair", "kind", "code", "n", "P-a any score", "P-a", "P-b", "N", "well typed: P-a any score", "P-a", "P-b", "N",
           "model, right or shared", "P-a together", "P-b together", "N together"], lines)
    print("### Harmless words per 100 and other kinds touched, rules alone\n")
    lines = []
    for p in PAIRS:
        for k in ("tax_code", "vat", "identity_document", "vehicle", "bank_account"):
            lines.append([p, k, *(f"{pools[p].harmless((d, 'rules'), k):.2f}; {pools[p].wrong((d, 'rules'), k):.1f}"
                                  for d in ("P-a any score", "P-a", "P-b", "N"))])
    table(["pair", "kind", "P-a any score", "P-a", "P-b", "N"], lines)
    print("### Minimum score and leniency (six pairs)\n")
    lines = []
    for w in ("P-a", "P-a any score", "P-b", "P-b any score", "P-b leniency 2", "N", "N leniency 2"):
        for c in ("rules", R):
            at = whole.pick("phone")
            lines.append([w, c, whole.rate((w, c), "any", every), whole.rate((w, c), "strict", every),
                          whole.rate((w, c), "generic", every), f"{whole.harmless((w, c), 'all'):.2f}",
                          whole.rate((w, c), "generic", at), f"{whole.harmless((w, c), 'phone'):.2f}", whole.wrong((w, c), "phone")])
    table(["design", "column", "covered", "strict", "right", "harmless/100", "phone: right", "phone: harmless",
           "phone: other kinds touched"], lines)

    print("## 7. Reading A against reading B (six pairs; right kind; harmless)\n")
    lines = []
    for k in KINDS:
        at = whole.pick(k)
        line = [k]
        for d in ("model", "P-b", "N"):
            line += [f"{whole.rate((d, m), 'any', at):.1f} / {whole.rate((d, m), 'generic', at):.1f} / "
                     f"{whole.harmless((d, m), own(k)):.1f}" for m in ("A", "B", "B strict")]
        lines.append(line)
    table(["kind", *(f"{d} {m}: covered / right / h" for d in ("model", "P-b", "N") for m in ("A", "B", "B strict"))], lines)

    print("## 8. Addresses and places, together\n")
    lines, places = [], []
    for w in [("model", R), *((d, R) for d in DESIGNS), ("P-b+module", R)]:
        for p in ("all", *PAIRS):
            if "module" in w[0] and p != "it-IT":
                continue
            state = pools[p].hits(w, "state")
            a = state[pools[p].pick("address")]
            got = Counter("one span" if x == n else "covered, more than one tag" if e == n else "cut" if e else "missed"
                          for x, _, e, n in a)
            lines.append([w[0], p, len(a), *(100 * got[x] / len(a) for x in
                                             ("one span", "covered, more than one tag", "cut", "missed")),
                          sum(f["ways"][w]["shared address"] for f in pools[p].files)])
            a = state[pools[p].pick("place")]
            got = Counter("address" if x else "place" if y == n else "cut" if y else "other kind" if e else "missed"
                          for x, y, e, n in a)
            places.append([w[0], p, len(a), *(100 * got[x] / len(a) for x in ("place", "address", "cut", "other kind", "missed"))])
    table(["design", "pair", "addresses", "one span", "covered, more than one tag", "cut", "missed",
           "addresses sharing a span with another"], lines)
    table(["design", "pair", "places", "place", "address", "cut", "only another kind", "missed"], places)

    print("## 9. The Italian module, it-IT\n")
    lines = []
    p = pools["it-IT"]
    for k in ("person", "address", "place", "organization", "vat"):
        at = p.pick(k)
        for w in (("P-b+module", "rules"), ("model", R), ("P-b", R), ("P-b+module", R)):
            lines.append([k, *w, p.rate(w, "any", at), p.rate(w, "generic", at), f"{p.harmless(w, own(k)):.2f}", p.wrong(w, k),
                          f"{p.harmless(w, 'all'):.2f}"])
    table(["kind", "design", "column", "covered", "right", "harmless/100", "other kinds touched", "harmless, all kinds"], lines)

    print("## 10. Who carries each kind (six pairs, right kind)\n")
    lines = []
    for k in KINDS:
        at = whole.pick(k)
        m = whole.hits(("model", R), "generic")[at]
        line = [k, 100 * m.mean()]
        for d in ("P-b", "N"):
            r, t = whole.hits((d, "rules"), "generic")[at], whole.hits((d, R), "generic")[at]
            line += [100 * r.mean(), 100 * (r & ~m).mean(), 100 * (m & ~r).mean(), 100 * (m & ~t).mean(), 100 * t.mean()]
        lines.append(line)
    table(["kind", "model", *(f"{d}: {x}" for d in ("P-b", "N") for x in (
        "rules", "rules only", "model only", "right by the model and lost in the union", "together"))], lines)
    print("## 11. What each kind of finding touches among other kinds, % of their values (6 pairs, together, 5% or more)\n")
    lines = []
    for d in ("P-b", "N"):
        seen = whole.hits((d, R), "touched")
        for i, name in enumerate(FINDINGS):
            got = []
            for k in KINDS:
                at = [j for j in whole.pick(k) if name not in {x for y in (k, *whole.values[j]["also"]) for x in (y, SHARED.get(y, y))}]
                share = 100 * seen[at, i].mean() if at else 0
                if share >= 5:
                    got.append((share, k))
            lines.append([d, name, ", ".join(f"{k} {s:.0f}" for s, k in sorted(got, reverse=True)) or "-"])
    table(["design", "finding", "other kinds touched"], lines)
    print("## 12. Sentences and values of each kind\n")
    table(["kind", *PAIRS], [[k, *(f"{len({pools[p].values[i]['template'] for i in pools[p].pick(k)})} / {len(pools[p].pick(k))}"
                                  for p in PAIRS)] for k in KINDS])


if __name__ == "__main__":
    main(*sys.argv[1:])
