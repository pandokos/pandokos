"""The variants of the address, on top of ../m4: everything but the address (rules, thresholds, union) is as there.

A variant is (high, low, shapes): a run of adjacent words that reach `low` as street, postcode or place is an address
when one of its words reaches `high` as street or postcode; high = low is one threshold. shapes: whether the findings of
shapes.yaml join the rules. ADDRESS_OUT is the folder of the results.
"""
import json
import os
import re
import sys
from pathlib import Path

import numpy

HERE = Path(__file__).resolve().parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE.parent / "m4"))
from halves import PAIRS, rows  # noqa: E402,F401
from stack import SHARED, File, count  # noqa: E402,F401

OUT = Path(os.environ.get("ADDRESS_OUT", "/tmp/pandokos-kinds/address-out"))
D = json.loads((HERE.parent / "m4" / "decisions.json").read_text())
A = D["reading_a"]
FLAGS = re.DOTALL | re.MULTILINE | re.IGNORECASE  # those of Presidio


def entry(pair):
    import yaml
    return next(e for e in yaml.safe_load((HERE / "shapes.yaml").read_text("utf-8")) if pair in e["supported_languages"])


def plain(pair):
    """The shapes with the standard library: text -> [(start, end)]."""
    every = [re.compile(p["regex"], FLAGS) for p in entry(pair)["patterns"]]
    return lambda text: [m.span() for p in every for m in p.finditer(text)]


class Address(File):
    def __init__(self, pair, half):
        super().__init__(pair, half)
        final = self.m3.FINAL
        self.street, self.place = self.c.score(final["address"]), self.c.score(final["place"])
        self.joined = self.c.score(final["address"] + final["place"])
        self.others = {k: self.c.score(g) >= A[k] for k, g in final.items() if k not in ("address", "place")}
        self.shaped = None

    def reading(self, high, low, bridge=False):
        """Masks of every kind of the model, with the address read at two thresholds. bridge: one word of one or two
        letters between a word that reaches `low` and a number that does is taken too ("n", "nº", "in")."""
        address, near = numpy.zeros(self.n + 1, bool), self.joined >= low
        if bridge:
            near |= self.between(near)
        for a, b in self.runs(near):
            if self.street[a:b].max() >= high:
                address[a:b] = True
        return self.others | {"address": address, "place": (self.place >= A["place"]) & ~address}

    def between(self, near):
        out = numpy.zeros(self.n + 1, bool)
        for w in numpy.flatnonzero(near[:self.n - 2] & ~near[1:self.n - 1] & near[2:self.n]) + 1:
            (i, a, b), (j, c, _) = self.c.words[w], self.c.words[w + 1]
            text = self.c.texts[i]["text"]
            out[w] = i == j == self.c.words[w - 1][0] and b - a <= 2 and text[a:b].isalpha() and text[c].isdigit()
        return out

    def together_with(self, way, high, low, shapes, bridge=False):
        """Rules of design `way`, model and, if asked, the shapes, united as in ../m4."""
        if shapes and self.shaped is None:
            find = plain(self.pair)
            self.rules["shapes"] = [[(a, b, "address", 1.0, "shapes") for a, b in find(t["text"])] for t in self.c.texts]
            self.shaped = True
        import stack
        names = stack.WAYS[way]
        stack.WAYS[way] = (*names, "shapes") if shapes else names
        found = self.findings(way, D["leniency"], D["least_score"] if way[0] == "P" else 0)
        stack.WAYS[way] = names
        return self.together(found, self.spans(self.reading(high, low, bridge)))

    def states(self, masks):
        """For each address value: one span, several tags, cut, missed; how many share a span with another; and whether
        its span goes on beyond it."""
        got = count(self, masks)
        state = got["state"][[v["kind"] == "address" for v in self.values]]
        names = ["one span" if x == n else "several tags" if e == n else "cut" if e else "missed" for x, _, e, n in state]
        run_of = numpy.zeros(self.n + 1, int)
        for i, (a, b) in enumerate(self.runs(masks["address"])):
            run_of[a:b] = i + 1
        seen = [set(run_of[v["words"]].tolist()) - {0} for v in self.values if v["kind"] == "address"]
        merged = sum(any(r in s for j, s in enumerate(seen) if j != i) for i, x in enumerate(seen) for r in x)
        size = numpy.bincount(run_of)
        wide = [sum(size[r] for r in s) > sum(run_of[v["words"]] > 0)
                for s, v in zip(seen, (v for v in self.values if v["kind"] == "address"))]
        return got, names, merged, wide
