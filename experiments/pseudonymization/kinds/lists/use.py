"""Shared by similar.py and roles.py: the lists of build.py, their cuts by size, the people to draw. Settings: decisions.json."""
import csv
import json
import os
import random
import sys
from collections import Counter
from functools import lru_cache
from pathlib import Path

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
BASE = Path("/tmp/pandokos-kinds")
SRC = Path(os.environ.get("LISTS_SRC", BASE / "lists-src"))
OUT = Path(os.environ.get("LISTS_OUT", BASE / "lists-out"))
PRODUCT = HERE.parents[3] / "internal/modules/pseudonymization/names/data"
LANGS = ("it", "en", "fr", "de", "es")
WHO = {"it": ("it",), "en": ("gb", "us"), "fr": ("fr",), "de": ("de",), "es": ("es",)}
SIZES = (1000, 3000, 10000, 30000, 100000)


@lru_cache
def counts(lang, name):
    path = (PRODUCT if lang == "it" else OUT / lang) / f"{name}.txt"
    rows = (x.split("\t") for x in path.read_text(encoding="utf-8").splitlines())
    return Counter({a: int(n) for a, n in rows})


def top(lang, name, size=None):
    c = counts(lang, name)
    return list(c) if size is None else [a for a, _ in sorted(c.items(), key=lambda x: (-x[1], x[0]))[:size]]


def draws(rows, k, r):
    return r.choices([a for a, _ in rows], [n for _, n in rows], k=k)


def people(lang, half, pool, k=6000):
    """official: first names and surnames by the counts of the lists themselves. wikidata: by the citizens of the country
    in Wikidata, which no list but the German one has seen; for German, the people `de-held` was built without."""
    out = []
    for who in WHO[lang]:
        both = []
        for kind in ("first", "last"):
            r = random.Random(f"{pool}-{who}-{kind}")
            if pool == "official":
                src = {"gb": "en-GB", "us": "en-US", "de": "de-CH"}.get(who, who)
                rows = [(a, n) for a, n in counts(src, kind).items() if n and len(a) > 1]
            elif lang == "de":
                rows = json.loads((OUT / "de-held/pool.json").read_text(encoding="utf-8"))[kind]
            else:
                with open(SRC / f"wikidata/drawn/{who}-{kind}-labels.csv", encoding="utf-8", newline="") as f:
                    rows = sorted((de or mul, int(n)) for _, n, de, mul in csv.reader(f) if de or mul)
            got = draws([x for x in rows if any(c.isalpha() for c in x[0])], 2 * k, r)
            both.append(got[k:] if half == "measure" else got[:k])
        out.append([list(x) for x in zip(*both)])
    return [x for row in zip(*out) for x in row]
