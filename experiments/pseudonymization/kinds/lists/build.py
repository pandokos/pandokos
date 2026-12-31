"""Builds the lists of names from the downloaded sources: python3 -I build.py [language...]   (needs openpyxl and xlrd)

LISTS_SRC is the folder fetch.py fills, LISTS_OUT where the lists go: <language>/first.txt, last.txt, common.txt, in the
format of internal/modules/pseudonymization/names/data: lower case, one entry a line, sorted, a tab and the count.
Beside each, first-bearers.txt and last-bearers.txt: the count in the unit of the sources (births, residents, people of
Wikidata), added up and not weighed; the minimum of bearers is asked of these. English is the ONS alone.
`en-US` and `en-both`, with the US census, are only to compare with, and are built when named.
`de-held` is German with half of the Wikidata people left out; those people are written as a pool, to measure on.
"""
import bz2
import csv
import hashlib
import io
import json
import os
import random
import re
import sys
import unicodedata
import zipfile
from collections import Counter
from pathlib import Path

import openpyxl
import xlrd

BASE = Path("/tmp/pandokos-kinds")
SRC = Path(os.environ.get("LISTS_SRC", BASE / "lists-src"))
OUT = Path(os.environ.get("LISTS_OUT", BASE / "lists-out"))
WORDS = 3  # a longer surname is the whole surname of one person: the limit of namesgen
TATOEBA = {"en": "eng", "fr": "fra", "de": "deu", "es": "spa"}


def normal(s):
    s = unicodedata.normalize("NFC", s).lower().replace("’", "'").replace("'", " ")
    return " ".join(s.split())


def good(s):
    return s and all(c.isalpha() or c in " -.·" for c in s) and any(c.isalpha() for c in s)


class Lists:
    """The rules of namesgen: a first name is divided into its words, a surname is kept whole, three words at most."""

    def __init__(self):
        self.first, self.last = Counter(), Counter()
        self.bearers = {"first": Counter(), "last": Counter()}

    def add_first(self, name, n, bearers=None):
        words = normal(name).split()
        if len(words) <= WORDS:
            for w in words:
                if good(w):
                    self.first[w] += n
                    self.bearers["first"][w] += n if bearers is None else bearers

    def add_last(self, name, n, bearers=None):
        name = normal(name)
        if good(name) and len(name.split()) <= WORDS:
            self.last[name] += n
            self.bearers["last"][name] += n if bearers is None else bearers


def number(x):
    return int(x) if isinstance(x, (int, float)) else int(x) if str(x).isdigit() else 0


def sheet(name, title=None):
    book = openpyxl.load_workbook(SRC / name, read_only=True)
    yield from (book[title] if title else book.worksheets[0]).iter_rows(values_only=True)


def table(name, delimiter):
    with zipfile.ZipFile(SRC / name) as z:
        text = z.read(z.namelist()[0]).decode("utf-8")
    return csv.DictReader(io.StringIO(text), delimiter=delimiter, quoting=csv.QUOTE_NONE)


def english_us(x):
    for add, file in ((x.add_first, "census2020/first.xlsx"), (x.add_last, "census2020/last.xlsx")):
        for row in sheet(file):
            if isinstance(row[1], (int, float)) and row[0] and not str(row[0]).startswith("ALL OTHER"):
                add(str(row[0]), number(row[2]))


def english_uk(x):
    for title in ("Table_1", "Table_2"):
        for i, row in enumerate(sheet("ons/first.xlsx", title)):
            if i == 4:
                counts = [j for j, h in enumerate(row) if h and "Count" in str(h)]
            elif i > 4 and row[0]:
                x.add_first(str(row[0]), sum(number(row[j]) for j in counts))
    for row in sheet("ons/surnames.xlsx", "Table 1"):
        for j in range(0, len(row) - 2, 4):
            if isinstance(row[j], int) and row[j + 1]:
                x.add_last(str(row[j + 1]), number(row[j + 2]))


def french(x):
    """Births since 1941 give the count, as a stand-in for people alive; older names are kept, with what they have. The
    bearers are all the births of the source."""
    for r in table("insee/prenoms.zip", ";"):
        if not r["prenom"].startswith("_"):
            x.add_first(r["prenom"], number(r["valeur"]) if r["periode"] >= "1941" else 0, number(r["valeur"]))
    for r in table("insee/noms.zip", "\t"):
        if r["NOM"] == "AUTRES NOMS":
            continue
        n = sum(number(v) for k, v in r.items() if k != "NOM" and k >= "_1941")
        every = sum(number(v) for k, v in r.items() if k != "NOM")
        for name in re.split("--", r["NOM"]):  # two dashes: two surnames
            x.add_last(name, n, every)


def spanish(x):
    book = xlrd.open_workbook(SRC / "ine/nombres.xls")
    for s in book.sheets():
        for i in range(7, s.nrows):
            x.add_first(str(s.cell_value(i, 1)), number(s.cell_value(i, 2)))
    book = xlrd.open_workbook(SRC / "ine/apellidos.xls")
    for s in book.sheets():
        for i in range(5, s.nrows):
            x.add_last(str(s.cell_value(i, 1)), number(s.cell_value(i, 2)))


def swiss(x):
    """The population of Switzerland; surnames of the German-speaking region only, first names of the whole country."""
    for sex in "mf":
        with open(SRC / f"bfs/first-{sex}.csv", encoding="utf-8-sig", newline="") as f:
            for r in csv.DictReader(f):
                x.add_first(r["firstname"], number(r["VALUE"]))
    with open(SRC / "bfs/last-region.csv", encoding="utf-8-sig", newline="") as f:
        for r in csv.DictReader(f):
            if r["Sprachregion"] == "1":
                x.add_last(r["LASTNAME"], number(r["VALUE"]))


def wikidata(kind, folder="wikidata", who="de"):
    """[(name, people of that country in Wikidata)]"""
    with open(SRC / f"{folder}/{who}-{kind}-labels.csv", encoding="utf-8", newline="") as f:
        return sorted((de or mul, int(n)) for _, n, de, mul in csv.reader(f) if de or mul)


def german(x, held=False):
    """Swiss residents plus the German citizens of Wikidata, the latter counted so that both weigh the same."""
    r, pools = random.Random("held"), {}
    swiss(x)
    for kind, add, have in (("first", x.add_first, x.first), ("last", x.add_last, x.last)):
        rows, out = wikidata(kind), []
        if held:
            split = [(name, n, sum(r.random() < .5 for _ in range(n))) for name, n in rows]
            rows, out = [(a, k) for a, _, k in split if k], [(a, n - k) for a, n, k in split if n > k]
        scale = sum(have.values()) / sum(n for _, n in rows)
        for name, n in rows:
            add(name, round(n * scale), n)
        pools[kind] = out
    return pools


def common(lang):
    """How often a word is written in lower case in the sentences of Tatoeba, by the rule of namesgen: a quarter left out,
    words seen once left out. `common-any.txt` counts every writing: German writes its nouns with a capital."""
    lower, every = Counter(), Counter()
    with bz2.open(SRC / f"tatoeba/{TATOEBA[lang]}.bz2", "rt", encoding="utf-8") as f:
        for line in f:
            text = line.rstrip("\n").split("\t")[2]
            if hashlib.md5(text.encode()).digest()[-1] % 4:
                for w in re.findall(r"[^\W\d_]+", text):
                    every[w.lower()] += 1
                    lower[w] += w.islower()
    return [Counter({w: n for w, n in c.items() if n > 1}) for c in (lower, every)]


def write(path, entries):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("".join(f"{k}\t{n}\n" for k, n in sorted(entries.items())), encoding="utf-8")
    print(f"{path.parent.name}/{path.name}: {len(entries)} entries, {path.stat().st_size / 1e6:.2f} MB, {sum(entries.values())} counted")


def main():
    for lang, sources in (("en", (english_uk,)), ("en-US", (english_us,)), ("en-both", (english_us, english_uk)), ("fr", (french,)),
                          ("es", (spanish,)), ("de", (german,)), ("de-CH", (swiss,)), ("de-held", (lambda x: german(x, True),))):
        if lang not in sys.argv[1:] and (len(sys.argv) > 1 or lang in ("en-US", "en-both")):
            continue
        x = Lists()
        for s in sources:
            pools = s(x)
        write(OUT / lang / "first.txt", x.first)
        write(OUT / lang / "last.txt", x.last)
        for kind, c in x.bearers.items():
            write(OUT / lang / f"{kind}-bearers.txt", c)
        if lang == "de-held":
            (OUT / lang / "pool.json").write_text(json.dumps(pools, ensure_ascii=False), encoding="utf-8")
        if lang in TATOEBA:
            for name, words in zip(("common", "common-any"), common(lang)):
                write(OUT / lang / f"{name}.txt", words)


if __name__ == "__main__":
    sys.exit(main())
