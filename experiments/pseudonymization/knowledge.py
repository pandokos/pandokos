"""Builds the lists used by rules.py from open data: python3 knowledge.py folder

Downloads about 15 MB in `folder` and writes folder/lists.json. The data are not in the repository.
Sources: names and surnames of residents, as counts, published by the municipalities of Lecce, Vicenza,
Vittorio Veneto, Reggio Emilia, Firenze, Matera and Barcellona Pozzo di Gotto (CC BY 4.0); names and surnames
from Wikidata (CC0); municipalities from ISTAT (CC BY); sentences from Tatoeba (CC BY 2.0), used only to know
which names are also ordinary words.
"""
import bz2
import collections
import csv
import hashlib
import io
import json
import re
import sys
import urllib.parse
import urllib.request
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

WIKIDATA = "https://query.wikidata.org/sparql?format=json&query="
FIRST = 'SELECT DISTINCT ?l WHERE { VALUES ?t {wd:Q12308941 wd:Q11879590 wd:Q3409032} ?i wdt:P31 ?t ; wdt:P407 wd:Q652 ; rdfs:label ?l . FILTER(lang(?l)="it") }'
LAST = 'SELECT DISTINCT ?l WHERE { ?i wdt:P31 wd:Q101352 ; wdt:P407 wd:Q652 ; rdfs:label ?l . FILTER(lang(?l)="it") }'
# file: address, separator, column
CSV = {
    "first-lecce": ("https://docs.google.com/spreadsheets/d/e/2PACX-1vT4opq0Cz0EjXQMzUwfPU585gqVk7EXbKGxFr9DMouGvwNaMmjZ6FqQYYSUnzWn9QfSagn2z4unp4kq/pub?output=csv", ",", 0),
    "first-vicenza": ("https://dati.veneto.it/SpodCkanApi/api/2/rest/dataset/6733452b-878e-4bf5-9593-42a6bc5d0e53.csv", ";", 1),
    "first-vittorio-veneto": ("https://dati.veneto.it/SpodCkanApi/api/2/rest/dataset/1064235f-8eae-4276-9755-d69fb89d425e.csv", ";", 1),
    "first-reggio-emilia": ("https://opendata.comune.re.it/dataset/035de063-7122-49cf-9182-1ba18a0fb984/resource/f9da4f8e-9ced-448c-a9a0-a6a6cdcc362e/download/diffusionenome2015.csv", ",", 0),
    "last-barcellona": ("https://www.dati.gov.it/sites/default/files/c-a638_cognomi-2023.csv", ",", 1),
    "last-matera": ("https://docs.google.com/spreadsheets/d/e/2PACX-1vSC6XodUDAOGmsl2aRENjOnVdfHxgxICLDUliNtdUNn7Ed14MTQP32fcVZYHjjdOSCnOGE9oVHl0L2W/pub?output=csv", ",", 0),
    "last-lecce": ("https://docs.google.com/spreadsheets/d/e/2PACX-1vSgpbhWVrNXhp43lw3z8tGqFaoWbNAB0b8SPwwJ26qjiHMyG-8KvUhQUg_cPfYZYALpi1vMcyvSKxg9/pub?output=csv", ",", 0),
    "last-reggio-emilia": ("https://opendata.comune.re.it/dataset/eca04442-2b6f-4eca-99ae-935a5930d1a6/resource/81eb21d0-4d23-4d3c-9e8d-a71730740850/download/diffusionecognomi2015.csv", ";", 0),
    "last-firenze": ("https://data.comune.fi.it/datastore/download.php?id=6069&type=1&format=csv", ",", 0),
}
OTHER = {
    "wikidata-first": WIKIDATA + urllib.parse.quote(FIRST),
    "wikidata-last": WIKIDATA + urllib.parse.quote(LAST),
    "towns": "https://www.istat.it/storage/codici-unita-amministrative/Elenco-comuni-italiani.csv",
    "sentences": "https://downloads.tatoeba.org/exports/per_language/ita/ita_sentences.tsv.bz2",
}


def fetch(folder, name, url):
    path = folder / name
    if not path.exists():
        request = urllib.request.Request(url, headers={"User-Agent": "names-check/1.0"})
        with urllib.request.urlopen(request, timeout=60) as answer:
            path.write_bytes(answer.read())
    return path.read_bytes()


def column(data, separator, index, encoding="utf-8"):
    if data[:2] == b"PK":
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            data = z.read(next(n for n in z.namelist() if n.endswith(".csv")))
    rows = list(csv.reader(io.StringIO(data.decode(encoding, "replace")), delimiter=separator))[1:]
    return {r[index].strip().lower() for r in rows if len(r) > index and r[index].strip()}


def labels(data):
    return {b["l"]["value"].strip().lower() for b in json.loads(data)["results"]["bindings"]}


def words(sentences):
    """How often a word is written in lower case. One sentence in four is left out, to test on it."""
    count = collections.Counter()
    for line in bz2.decompress(sentences).decode().splitlines():
        text = line.split("\t")[2]
        if int(hashlib.md5(text.encode()).hexdigest(), 16) % 4:
            count.update(w for w in re.findall(r"[^\W\d_]+", text) if w.islower())
    return {w: n for w, n in count.items() if n >= 2}


if __name__ == "__main__":
    folder = Path(sys.argv[1])
    folder.mkdir(parents=True, exist_ok=True)
    urls = {k: v[0] for k, v in CSV.items()} | OTHER
    with ThreadPoolExecutor(6) as pool:
        data = dict(zip(urls, pool.map(lambda k: fetch(folder, k, urls[k]), urls)))
    first, last = labels(data["wikidata-first"]), labels(data["wikidata-last"])
    for name, (_, separator, index) in CSV.items():
        (first if name.startswith("first") else last).update(column(data[name], separator, index))
    lists = {
        "first": sorted({w for n in first if len(n.split()) < 4 for w in n.split()}),
        "last": sorted(last),
        "comuni": sorted(column(data["towns"], ";", 6, "latin1")),
        "vocab": words(data["sentences"]),
    }
    (folder / "lists.json").write_text(json.dumps(lists, ensure_ascii=False), encoding="utf-8")
    print({k: len(v) for k, v in lists.items()})
