"""Shared by the scripts of this folder: the comparison of Pandokos, the parts of a name, slips, texts and scores.

KINDS_DATA is the folder of ../build.py, KINDS_OUT and M4_OUT those of the probabilities of ../m3 and ../m4, PUBLIC the
folder of ../../public, KNOWN_OUT where everything of this folder is written, MODEL the 8-bit model.
"""
import importlib.util
import json
import os
import random
import re
import sys
import unicodedata
from pathlib import Path

import numpy

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
BASE = Path("/tmp/pandokos-kinds")
DATA = Path(os.environ.get("KINDS_DATA", BASE))
PROBS = {"choose": Path(os.environ.get("KINDS_OUT", BASE / "m3-out")),
         "measure": Path(os.environ.get("M4_OUT", BASE / "m4-out")) / "probs"}
PUBLIC = Path(os.environ.get("PUBLIC", "/tmp/pandokos-public"))
OUT = Path(os.environ.get("KNOWN_OUT", BASE / "known-out"))
LANGS = ("it", "en", "fr", "de", "es")
PAIRS = {"it": ("it-IT",), "en": ("en-GB", "en-US"), "fr": ("fr-FR",), "de": ("de-DE",), "es": ("es-ES",)}
HALVES = ("choose", "measure")
WORD = re.compile(r"[^\W\d_]+")  # a digit ends a name word, as in detect/known.go
LIST = json.loads((OUT / "pools.json").read_text(encoding="utf-8")) if (OUT / "pools.json").exists() else None

_spec = importlib.util.spec_from_file_location("base_score", HERE.parents[1] / "score.py")
_base = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_base)
whole_words = _base.whole_words


def fold(s):
    """No capitals, no accents: canon.Plain of the product."""
    s = "".join(c for c in unicodedata.normalize("NFD", s.lower()) if not unicodedata.combining(c))
    return unicodedata.normalize("NFC", s)


PARTICLES = set(
    "di de del dell della delle dello dei degli da dal dall dalla dalle dagli lo la li le el al ben bin van von zu vom der den und du des das dos do "
    "y st san santa santo saint mc mac d o l dela".split()
)


def parts(name):
    """The parts of a first name or surname as the vault holds them: its words, a particle with the word after it ("De
    Luca"), a hyphen or an apostrophe not dividing; initials with a dot are left out. Two Spanish surnames are two."""
    out, held = [], []
    for w in name.split():
        if re.fullmatch(r"\w\.", w):
            continue
        held.append(w)
        if fold(w) not in PARTICLES:
            out.append(" ".join(held))
            held = []
    return out + ([" ".join(held)] if held else [])


def key(part):
    """What is compared: letters and digits only."""
    return "".join(WORD.findall(fold(part)))


def division(part):
    return tuple(WORD.findall(fold(part)))


def people(lang, half, pool):
    """The people of a language; for English, one of each country in turn. `residents` are Italian residents by number."""
    if pool == "residents":
        r = random.Random(f"residents-{half}")
        lists = {}
        for kind in ("first", "last"):
            rows = [x.split("\t") for x in product_list(kind)]
            lists[kind] = ([a for a, n in rows if int(n) and len(a) > 1], [int(n) for a, n in rows if int(n) and len(a) > 1])
        return [list(x) for x in zip(r.choices(*lists["first"], k=6000), r.choices(*lists["last"], k=6000))]
    both = [LIST["people"][f"{p}-{half}-{pool}"] for p in PAIRS[lang]]
    return [x for row in zip(*both) for x in row]


def product_list(name):
    path = ROOT / f"internal/modules/pseudonymization/names/data/{name}.txt"
    return [x for x in path.read_text(encoding="utf-8").split("\n") if x]


def product_words(name):
    return {fold(x.split("\t")[0]) for x in product_list(name)}


def one_slip(a, b):
    """scope.oneSlip of the product: one letter changed, added or missing, or two neighbours exchanged."""
    if a == b or abs(len(a) - len(b)) > 1:
        return False
    i = 0
    while i < len(a) and i < len(b) and a[i] == b[i]:
        i += 1
    if len(a) > len(b):
        return a[i + 1:] == b[i:]
    if len(b) > len(a):
        return a[i:] == b[i + 1:]
    if a[i + 1:] == b[i + 1:]:
        return True
    return i + 1 < len(a) and a[i] == b[i + 1] and a[i + 1] == b[i] and a[i + 2:] == b[i + 2:]


def variants(k):
    return {k, *(k[:i] + k[i + 1:] for i in range(len(k)))}


class Slips:
    """scope.slipIndex of the product: the keys one slip from a word."""

    def __init__(self, keys):
        self.words = {}
        for k in keys:
            if len(k) <= 40:
                for v in variants(k):
                    self.words.setdefault(v, []).append(k)

    def near(self, k):
        return {w for v in variants(k) for w in self.words.get(v, ()) if one_slip(k, w)}


ROWS = ("qwertyuiop", "asdfghjkl", "zxcvbnm")


def slip(word, r):
    """(kind, word with one slip): a letter changed for a neighbour on the keyboard, left out, added (doubled or a
    neighbour), or exchanged with the next; the first letter keeps its capital. The four kinds are as likely."""
    low = word.lower()
    while True:
        kind, i = r.choice(("substitution", "deletion", "insertion", "transposition")), r.randrange(len(low))
        row = next((k for k in ROWS if fold(low[i]) in k), None)
        beside = low[i]
        if row:
            j = row.index(fold(low[i]))
            beside = r.choice([row[x] for x in (j - 1, j + 1) if 0 <= x < len(row)])
        if kind == "substitution":
            new = low[:i] + beside + low[i + 1:]
        elif kind == "deletion":
            new = low[:i] + low[i + 1:]
        elif kind == "insertion":
            new = low[:i + 1] + r.choice((low[i], beside)) + low[i + 1:]
        else:
            i = min(i, len(low) - 2)
            new = low[:i] + low[i + 1] + low[i] + low[i + 2:]
        if fold(new) != fold(low) and new.isalpha():
            return kind, new[:1].upper() + new[1:]


def corpus(lang, half):
    """The texts of a half, each with `score(start, end)`-ready person probabilities by character."""
    for pair in PAIRS[lang]:
        with open(DATA / f"{pair}-{half}.jsonl", encoding="utf-8") as f:
            rows = [json.loads(x) for x in f]
        data = [numpy.load(p) for p in sorted(PROBS[half].glob(f"{pair}-*.npz"))]
        counts = numpy.concatenate([d["counts"] for d in data])
        offsets = numpy.concatenate([d["offsets"] for d in data])
        probs = numpy.concatenate([d["probs"][:, PERSON] for d in data])
        assert len(counts) == len(rows)
        a = 0
        for row, n in zip(rows, counts):
            row["person"] = by_character(row["text"], zip(offsets[a:a + n], probs[a:a + n]))
            a += n
            yield row


def by_character(text, tokens):
    out = numpy.zeros(len(text))
    for (s, e), p in tokens:
        s, e = whole_words(text, int(s), int(e))
        out[s:e] = numpy.maximum(out[s:e], p)
    return out


def labels():
    config = json.loads((Path(os.environ["MODEL"]) / "config.json").read_text(encoding="utf-8"))["id2label"]
    return sorted({v.split("-", 1)[1] for v in config.values() if v != "O"})


PERSON = labels().index("PERSON") if "MODEL" in os.environ else None


def encyclopedia(lang, half):
    """The public sentences written by people; every second one is `choose`. Scores under 0.01 were not kept."""
    scores = {}
    with open(PUBLIC / "out/model.jsonl", encoding="utf-8") as f:
        for x in f:
            if f'"encyclopedia-{lang}-' in x[:60]:
                x = json.loads(x)
                scores[x["id"]] = x["tokens"]
    with open(PUBLIC / "texts.jsonl", encoding="utf-8") as f:
        rows = [json.loads(x) for x in f if f'"encyclopedia-{lang}-' in x[:60]]
    for row in rows[HALVES.index(half)::2]:
        row["person"] = by_character(row["text"], [((a, b), p.get("person", 0)) for a, b, p in scores[row["id"]]])
        yield row


def spans(row):
    """Of each character, whether it is in a person ("person"), in another value ("value") or free (None)."""
    out = [None] * len(row["text"])
    for a, b in row.get("known", []):
        out[a:b] = ["value"] * (b - a)
    for e in row["entities"]:
        label = "person" if (e.get("label") or e.get("row", "")).startswith("person") else "value"
        out[e["start"]:e["end"]] = [label] * (e["end"] - e["start"])
    return out


def wilson(k, n):
    if not n:
        return 0.0, 0.0
    p, z = k / n, 1.96
    middle, half = p + z * z / (2 * n), z * (p * (1 - p) / n + z * z / (4 * n * n)) ** .5
    return max(0.0, (middle - half) / (1 + z * z / n)), min(1.0, (middle + half) / (1 + z * z / n))


def table(header, lines):
    return "\n".join(["| " + " | ".join(map(str, header)) + " |", "|" + "---|" * len(header)]
                     + ["| " + " | ".join(map(str, x)) + " |" for x in lines]) + "\n"


def finance(lang, half):
    """The lines of the public financial documents, as texts: only to find words in an ordinary use. No score."""
    with open(PUBLIC / "texts.jsonl", encoding="utf-8") as f:
        rows = [json.loads(x) for x in f if f'"finance-{lang}-' in x[:60]]
    for row in rows[HALVES.index(half)::2]:
        inside = spans(row)
        for m in re.finditer(r"[^\n]+", row["text"]):
            a, b = m.span()
            if 20 < b - a < 400:
                known, i = [], a
                while i < b:  # the annotated stretches of this line
                    j = i
                    while j < b and inside[j]:
                        j += 1
                    if j > i:
                        known.append([i - a, j - a])
                    i = j + 1
                yield {"id": f"{row['id']}-{a}", "text": m.group(), "entities": [], "known": known}
