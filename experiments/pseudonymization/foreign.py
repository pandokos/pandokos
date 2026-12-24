"""Builds foreign.txt, first names and surnames of the languages of foreign residents: python3 foreign.py folder

Source: Wikidata (CC0 1.0), through its query service. For each language, the name items that carry that
language, and those borne by people with the citizenship of a country where it is spoken. Only name items are
asked for and kept: no person. The labels in mul, en, it and fr give the common Latin spellings. At most CAP
words of a kind for each language, chosen by their hash, so that no language fills the file. The answers are
kept in `folder`; a second run reads them there. Standard library only.
"""
import hashlib
import json
import sys
import time
import unicodedata
import urllib.parse
import urllib.request
from pathlib import Path

CAP = 1500
# code: (languages of the name item, citizenships)
LANGUAGES = {
    "ro": ("Q7913", "Q218"),
    "sq": ("Q8748", "Q222 Q1246"),
    "ar": ("Q13955", "Q1028 Q79 Q948"),
    "uk": ("Q8798", "Q212"),
    "ru": ("Q7737", "Q159"),
    "zh": ("Q7850 Q727694 Q9192", "Q148"),
    "hi": ("Q1568", "Q668"),
    "bn": ("Q9610", "Q902"),
    "es": ("Q1321", "Q419 Q736"),
    "tl": ("Q34057 Q33298", "Q928"),
}
# kind: (classes of a name item, property of a person)
KINDS = {"first": ("Q202444 Q12308941 Q11879590 Q3409032", "P735"), "last": ("Q101352", "P734")}
LABELS = 'OPTIONAL { ?n rdfs:label ?l . FILTER(lang(?l) IN ("mul", "en", "it", "fr")) }'


def values(ids):
    return " ".join("wd:" + i for i in ids.split())


def ask(folder, name, query):
    path = folder / f"{name}.json"
    if not path.exists():
        address = "https://query.wikidata.org/sparql?format=json&query=" + urllib.parse.quote(query)
        for attempt in range(3):
            try:
                request = urllib.request.Request(address, headers={"User-Agent": "names-check/1.0"})
                with urllib.request.urlopen(request, timeout=70) as answer:
                    data = answer.read()
                json.loads(data)  # a query that times out answers with a cut document
                break
            except (OSError, ValueError) as error:
                print(name, "attempt", attempt + 1, type(error).__name__)
                time.sleep(20)
        else:
            return None
        path.write_bytes(data)
    return [b["l"]["value"] for b in json.loads(path.read_bytes())["results"]["bindings"] if "l" in b]


def words(label):
    """The words of a label as the vault keys them: lower case, NFC, a particle joined to the word after it."""
    text = unicodedata.normalize("NFC", label).lower().replace("\u2019", "'").split("(")[0]
    out, held = [], []
    for part in text.replace("-", " ").split():
        if not all(c == "'" or c.isalpha() and unicodedata.name(c, "").startswith("LATIN") for c in part):
            return []
        if part in PARTICLES or part.endswith("'"):
            held.append(part)
            continue
        out.append(" ".join(held + [part]))
        held = []
    return [w for w in out if len(w) > 1]


PARTICLES = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa".split())


def main(folder):
    folder.mkdir(parents=True, exist_ok=True)
    lines, missing = [], []
    for code, (languages, countries) in LANGUAGES.items():
        for kind, (classes, held) in KINDS.items():
            found = set()
            queries = {f"{kind}-{code}-language": f"SELECT DISTINCT ?l WHERE {{ VALUES ?t {{{values(classes)}}} "
                       f"VALUES ?g {{{values(languages)}}} ?n wdt:P31 ?t ; wdt:P407 ?g . {LABELS} }}"}
            for country in countries.split():
                queries[f"{kind}-{code}-{country}"] = (
                    f"SELECT DISTINCT ?l WHERE {{ {{ SELECT DISTINCT ?n WHERE {{ ?p wdt:P27 wd:{country} ; "
                    f"wdt:{held} ?n . }} }} {LABELS} }}")
            for name, query in queries.items():
                labels = ask(folder, name, query)
                if labels is None:
                    missing.append(name)
                    continue
                found.update(w for label in labels for w in words(label))
            chosen = sorted(found, key=lambda w: hashlib.sha256(w.encode()).digest())[:CAP]
            lines += [f"{kind}\t{code}\t{w}\n" for w in sorted(chosen)]
            print(f"{kind:5} {code}: {len(found)} words, {len(chosen)} kept")
    (Path(__file__).parent / "foreign.txt").write_text("".join(lines), encoding="utf-8")
    for kind in KINDS:
        print(kind, len({l.split("\t")[2] for l in lines if l.startswith(kind + "\t")}), "different words")
    print("queries without an answer:", missing)


if __name__ == "__main__":
    main(Path(sys.argv[1]))
