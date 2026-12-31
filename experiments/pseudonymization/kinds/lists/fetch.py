"""Downloads the sources of sources.json into LISTS_SRC, one at a time: python3 -I fetch.py [--sums]

A file already there is not asked again. The counts of Wikidata are live queries and change: the sums of sources.json
are those of the files measured here. --sums only compares. What is downloaded is data: nothing of it is run.
"""
import csv
import hashlib
import io
import json
import os
import random
import sys
import time
import urllib.parse
import urllib.request
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent
SRC = Path(os.environ.get("LISTS_SRC", "/tmp/pandokos-kinds/lists-src"))
SPARQL = "https://query.wikidata.org/sparql"
COUNT = "SELECT ?n (COUNT(*) AS ?c) WHERE { ?p wdt:P27 wd:%s ; wdt:%s ?n . } GROUP BY ?n"
LABEL = ("SELECT ?n ?de ?mul WHERE { VALUES ?n {%s} OPTIONAL { ?n rdfs:label ?de . FILTER(lang(?de)=\"de\") } "
         "OPTIONAL { ?n rdfs:label ?mul . FILTER(lang(?mul)=\"mul\") } }")
COUNTRIES = {"fr": "Q142", "es": "Q29", "gb": "Q145", "us": "Q30", "it": "Q38", "de": "Q183"}
DRAWN = 14000  # people drawn from each country, to measure on; German is taken whole, for the list


def get(address, data=None, accept="*/*"):
    request = urllib.request.Request(address, data, {"User-Agent": "names-lists/1.0", "Accept": accept})
    with urllib.request.urlopen(request, timeout=300) as answer:
        return answer.read()


def ask(query, wanted=None):
    """Rows of a query. The service cuts an answer that takes too long and still says 200: the items are counted."""
    for _ in range(3):
        rows = list(csv.DictReader(io.StringIO(get(SPARQL, urllib.parse.urlencode({"query": query}).encode(), "text/csv").decode())))
        found = {r["n"].rsplit("/", 1)[-1] for r in rows}
        if found == wanted or wanted is None and rows and "/entity/" in rows[-1]["n"]:
            return rows
        time.sleep(20)
    raise SystemExit("the answer is cut")


def labels(path, items):
    """Writes item, count, German label, label of every language; goes on from where it stopped."""
    done = {r[0] for r in csv.reader(path.open(encoding="utf-8", newline=""))} if path.exists() else set()
    left = sorted(set(items) - done)
    with path.open("a", encoding="utf-8", newline="") as f:
        for i in range(0, len(left), 1000):
            ids = left[i:i + 1000]
            for r in ask(LABEL % " ".join("wd:" + x for x in ids), set(ids)):
                q = r["n"].rsplit("/", 1)[-1]
                csv.writer(f).writerow([q, items[q], r["de"], r["mul"]])
            f.flush()
            time.sleep(1)


def wikidata():
    folder = SRC / "wikidata"
    (folder / "drawn").mkdir(parents=True, exist_ok=True)
    for who, country in COUNTRIES.items():
        for kind, prop in (("last", "P734"), ("first", "P735")):
            path = folder / f"{who}-{kind}-count.csv"
            if not path.exists():
                rows = ask(COUNT % (country, prop))
                path.write_text("n,c\n" + "".join(f"{r['n']},{r['c']}\n" for r in rows), encoding="utf-8")
                time.sleep(3)
            with path.open(encoding="utf-8", newline="") as f:
                rows = [(r["n"].rsplit("/", 1)[1], int(r["c"])) for r in csv.DictReader(f) if "/entity/Q" in r["n"]]
            if who == "de":
                labels(folder / f"{who}-{kind}-labels.csv", dict(rows))
            else:
                r = random.Random(f"{who}-{kind}")
                drawn = Counter(r.choices([a for a, _ in rows], [n for _, n in rows], k=DRAWN))
                labels(folder / f"drawn/{who}-{kind}-labels.csv", drawn)
            print(who, kind, len(rows), flush=True)


def main():
    different = 0
    for s in json.loads((HERE / "sources.json").read_text(encoding="utf-8")):
        path = SRC / s["file"]
        if not path.exists() and "--sums" not in sys.argv and s["address"].startswith("https"):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(get(s["address"]))
        if path.exists():
            same = hashlib.sha256(path.read_bytes()).hexdigest() == s["sha256"]
            different += not same
            print(s["file"], "same" if same else "NOT the file measured here", flush=True)
    if "--sums" not in sys.argv:
        wikidata()
    return different


if __name__ == "__main__":
    sys.exit(main())
