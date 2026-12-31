"""The names to divide, with their true parts: those of the texts of ../build.py, supplementary ones, and lists.

An item: `text`, `words` [(start, end)], `roles` of each word (given, family, title, suffix, initial), `units` the true parts
as sets of words, `right` the text of each word with its right capitals (None when not known), `case`, `cross` (other
groups it counts in), `style`, `before` (the text that stands before the name).
A part is what the design gives one token: each first name alone, the whole surname with its particles.
"""
import collections
import json
import os
import random
import re
import sys
import unicodedata
import zlib
from importlib import import_module
from pathlib import Path

from faker import Faker

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
DATA = Path(os.environ.get("KINDS_DATA", "/tmp/pandokos-kinds"))
OUT = Path(os.environ.get("NAMES_OUT", "/tmp/pandokos-kinds/names-out"))
LISTS = HERE.parents[1] / "presidio/c/modules/pandokos_modules/it"
PAIRS = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
WORD = re.compile(r"[^\s,]+")
INITIAL = re.compile(r"[^\W\d_]\.?(?:-?[^\W\d_]\.)*")
# Words that never are a surname alone. Used only to judge an answer: a part made of these alone is a "bare particle".
PARTICLES = set("a al d da dal dalla das de degli dei del della delle dello dell den der des di do dos du e el i im la las le les li "
                "lo los mac mc of san sant santa st ten ter und van vom von y zu zum zur".split())
sys.path.insert(0, str(HERE.parents[1] / "languages"))


def plain(s):
    return "".join(c for c in unicodedata.normalize("NFD", s) if not unicodedata.combining(c))


def half_of(word):
    """The half of a word of Faker, as in ../values.py."""
    slug = re.sub(r"[^a-z]", "", plain(word).lower().replace("ß", "ss"))
    return ("choose", "measure")[zlib.crc32(slug.encode()) % 2]


def faker_names(pair, kind):
    """The first or last names that Faker can draw for one country, in its order."""
    p = next(x for x in Faker(pair.replace("-", "_")).get_providers() if hasattr(x, "last_names"))
    keys = ("first_names", "first_names_male", "first_names_female") if kind == "first" else ("last_names",)
    return list(dict.fromkeys(x for k in keys for x in (getattr(p, k, None) or ())))


def build(pieces, case, style="as-written", cross=(), before="", known=True):
    """pieces: [(text, role)], role None for what is between; a given role divides at spaces, a family one does not."""
    text = "".join(t for t, _ in pieces)
    item = {"text": text, "words": [], "roles": [], "units": [], "right": [], "case": case, "style": style,
            "cross": list(cross), "before": before}
    at = 0
    for piece, role in pieces:
        found = [(at + m.start(), at + m.end()) for m in WORD.finditer(piece)]
        at += len(piece)
        if role is None:
            continue
        first = len(item["words"])
        for a, b in found:
            initial = role in ("given", "family") and INITIAL.fullmatch(text[a:b])
            item["roles"].append("initial" if initial else role)
            item["words"].append((a, b))
            item["right"].append(text[a:b].upper() if initial else text[a:b] if known else None)
        names = [i for i in range(first, len(item["words"])) if item["roles"][i] in ("given", "family")]
        if role == "family" and names:
            item["units"].append(names)
        elif role == "given":  # "del Carmen" is one first name
            held = []
            for i in names:
                held.append(i)
                a, b = item["words"][i]
                if text[a:b].lower() not in PARTICLES or i == names[-1]:
                    item["units"].append(held)
                    held = []
    return item


def styled(item, style):
    """The same name in lower case, in capitals or without accents. `ß` in capitals takes two letters and is skipped."""
    f = {"lower": str.lower, "upper": str.upper, "no-accents": plain}[style]
    text = f(item["text"])
    if len(text) != len(item["text"]) or text == item["text"]:
        return None
    right = [plain(r) for r in item["right"]] if style == "no-accents" else item["right"]
    return {**item, "text": text, "style": style, "right": right}


# ---- the texts

def writings():
    """Lower case -> the ways it is written, from the names the texts are drawn from."""
    out = collections.defaultdict(set)
    for pair in PAIRS:
        names = faker_names(pair, "first") + faker_names(pair, "last")
        for m in import_module(f"material_{pair[:2]}").M.values():
            names += [n for k in ("common", "word", "foreign", "short", "s_common", "s_word", "s_foreign", "s_particle")
                      for n in m[k].split("|")]
        for n in names:
            out[n.lower()].add(n)
            for w in n.split():
                if " " not in n:
                    out[w.lower()].add(w)
    return out


def corpus(pair, half):
    """The people of the texts, each written form once: what is asked here does not depend on the text around."""
    ways, seen = writings(), {}
    with open(DATA / f"{pair}-{half}.jsonl", encoding="utf-8") as f:
        rows = [json.loads(line) for line in f]
    for n, row in enumerate(rows):
        text = row["text"]
        for e in row["entities"]:
            if e["label"] != "person":
                continue
            pieces, at = [], e["start"]
            for p in e["parts"]:
                pieces += [(text[at:p["start"]], None)] if p["start"] > at else []
                pieces.append((text[p["start"]:p["end"]], p["part"]))
                at = p["end"]
            tags, order = e["tags"], [r for _, r in pieces if r]
            case = ("given alone" if order == ["given"] else "surname alone" if order == ["family"] else
                    "first last" if order[0] == "given" else "last, first" if "comma" in tags else "last first")
            family = next((t for t, r in pieces if r == "family"), "")
            two = "two-surnames" in tags
            cross = [c for c, on in (("two surnames", two), ("particle", not two and " " in family or "'" in family),
                                     ("hyphen", "-" in e["value"]), ("initial", "initial" in tags),
                                     ("two first names", any(r == "given" and " " in t.replace(".", "") and "initial" not in tags for t, r in pieces)),
                                     ("not from Faker", any(t.split("-")[-1] in ("word", "foreign", "short", "particle") for t in tags))) if on]
            item = build(pieces, case, row["style"], cross, text[max(0, e["start"] - 40):e["start"]], known=False)
            for piece, role in pieces:  # capitals: whole name first ("de la Tour"), then word by word
                if role:
                    start = text.index(piece, e["start"]) - e["start"]
                    known = ways.get(piece.lower())
                    known = [k.split() for k in known] if known else None
                    inside = [i for i, (a, b) in enumerate(item["words"]) if start <= a < start + len(piece)]
                    for j, i in enumerate(inside):
                        if item["roles"][i] == "initial":
                            continue
                        a, b = item["words"][i]
                        w = ways.get(item["text"][a:b].lower())
                        item["right"][i] = sorted({k[j] for k in known}) if known else sorted(w) if w else None
            item["at"] = [n, e["start"], e["end"]]
            seen.setdefault((item["text"], case, tuple(item["roles"])), item)
    return list(seen.values())


# ---- supplementary names: common words written for this test, first names and surnames of Faker

EXTRA = {  # titles, surnames with a particle, two first names, hyphens; choose / measure
    "it": {"title": ("dott.|sig.ra|Sig.|prof.|ing.|Avv.|dott.ssa|Signora|geom.|Gent.ma Sig.ra", "dott.|sig.|sig.ra|prof.ssa|arch.|rag.|Dottoressa|Signor|dr.|on.|Egr. Ing.|Don"),
           "particle": ("De Luca|Di Stefano|D'Angelo|Lo Presti|La Rosa|Dell'Acqua|Della Valle|Li Volsi|Dal Pozzo|De Santis",
                        "De Rosa|Di Marco|D'Amico|Lo Bianco|La Torre|Dell'Orto|Dalla Costa|Lo Giudice|Del Vecchio|Degli Esposti|De Angelis"),
           "double": ("Anna Maria|Gian Marco|Maria Grazia|Pier Paolo", "Maria Teresa|Gian Luca|Rosa Maria|Pier Luigi")},
    "en": {"title": ("Mr|Mrs|Dr|Ms|Mr.|Prof|Sir|Rev Dr", "Mr|Mrs.|Miss|Dr.|Professor|Rev.|Dame|Lady|Captain|Mx"),
           "particle": ("O'Neill|McAllister|Van Dyke|de Souza|MacLeod|St John|FitzGerald|Van der Merwe", "O'Connor|McDonald|MacKenzie|Van Buren|De la Cruz|O'Brien|St Clair|McCarthy|Van den Berg"),
           "double": ("Mary Ann|John Paul|Sarah Jane|Lee James", "Mary Lou|Billy Joe|Emma Louise|Peter John"),
           "suffix": ("Jr.|III|PhD|MD", "Jr|II|Sr.|Esq.|CBE")},
    "fr": {"title": ("M.|Mme|Mlle|Dr|Pr|Maître|Monsieur|M. le Dr", "M.|Mme|Madame|Docteur|Me|Mgr|Mademoiselle|Professeur|Mr"),
           "particle": ("de la Tour|Le Goff|Le Gall|du Bellay|d'Aubigny|de Carvalho|La Fontaine|de Villiers", "Le Roux|de la Roche|du Pont|d'Arc|Le Bihan|de Montfort|La Porte|des Forges|L'Hermite"),
           "double": ("Jean Pierre|Marie Claire|Anne Sophie", "Jean Paul|Marie Christine|Anne Laure")},
    "de": {"title": ("Herr|Frau|Dr.|Herr Dr.|Frau Prof.|Dipl.-Ing.|Hr.", "Herr|Frau|Prof. Dr.|Frau Dr.|Herr Prof. Dr.|Dr. med.|Fr.|Herrn"),
           "particle": ("von Berg|zu Hohenfeld|von der Heyde|van den Broek|vom Bruch|von Hagen", "von Stein|zu Waldeck|von der Heide|van der Velden|vom Hofe|von Arnsberg|von und zu Adelsheim|zur Mühlen"),
           "double": ("Anna Lena|Hans Peter|Karl Heinz", "Eva Maria|Hans Jürgen|Ernst August")},
    "es": {"title": ("Sr.|Sra.|D.|Dña.|Dr.|Don|Srta.", "Sr.|Sra.|D.|Doña|Dra.|Señor|Señora|Prof.|Lic.|D.ª"),
           "particle": ("de la Fuente|del Río|de León|San José|De la Rosa|de Haro", "de la Cruz|del Valle|de los Ríos|San Martín|De la Torre|de Castro|de las Heras"),
           "double": ("José Luis|Ana María|María del Carmen|Juan Carlos", "José Antonio|María José|María del Pilar|Miguel Ángel")},
}
STYLES = ("as-written", "lower", "upper", "no-accents")


def supplement(pair, half, size=40):
    r = random.Random(f"names-{pair}-{half}")
    e = {k: v[half == "measure"].split("|") for k, v in EXTRA[pair[:2]].items()}
    one = lambda kind: [n for n in faker_names(pair, kind) if half_of(n) == half and re.fullmatch(r"[^\W\d_]{2,}", n)]
    first, last = one("first"), one("last")
    G, F = (lambda: (r.choice(first), "given")), (lambda: (r.choice(last), "family"))
    T, P = (lambda: (r.choice(e["title"]), "title")), (lambda: (r.choice(e["particle"]), "family"))
    D, S, C = (lambda: (r.choice(e["double"]), "given")), (" ", None), (", ", None)
    I = lambda: (r.choice("ABCDEFGLMNPRSTV") + ".", "given")
    H = lambda f: ("-".join((f()[0], f()[0])), f()[1])
    up = lambda p: (p[0].upper(), p[1])
    two = lambda: (F()[0] + " " + F()[0], "family")
    shapes = {
        "first last": lambda: [G(), S, F()], "last first": lambda: [F(), S, G()], "last, first": lambda: [F(), C, G()],
        "surname alone": lambda: [F()], "given alone": lambda: [G()],
        "title last": lambda: [T(), S, F()], "title first last": lambda: [T(), S, G(), S, F()],
        "title particle-last": lambda: [T(), S, P()], "title first particle-last": lambda: [T(), S, G(), S, P()],
        "particle-last alone": lambda: [P()], "first particle-last": lambda: [G(), S, P()],
        "particle-last first": lambda: [P(), S, G()], "particle-last, first": lambda: [P(), C, G()],
        "two first names, last": lambda: [D(), S, F()], "last, two first names (no comma)": lambda: [F(), S, D()],
        "first-first last": lambda: [H(G), S, F()], "first last-last": lambda: [G(), S, H(F)],
        "I. last": lambda: [I(), S, F()], "last I.": lambda: [F(), S, I()], "first I. last": lambda: [G(), S, I(), S, F()],
        "I.I. last": lambda: [(I()[0] + I()[0], "given"), S, F()],
        "first last last": lambda: [G(), S, two()], "two first names, last last": lambda: [D(), S, two()],
        "last last first": lambda: [two(), S, G()], "LAST First": lambda: [up(F()), S, G()],
        "First LAST": lambda: [G(), S, up(F())], "PARTICLE-LAST First": lambda: [up(P()), S, G()],
    }
    if "suffix" in e:
        X = lambda: (r.choice(e["suffix"]), "suffix")
        shapes |= {"first last suffix": lambda: [G(), S, F(), S, X()], "first last, suffix": lambda: [G(), S, F(), C, X()]}
    out = []
    for case, shape in shapes.items():
        for _ in range(size):
            pieces = shape()
            item = build(pieces, case)
            if "LAST" in case or "PARTICLE" in case:
                # right capitals are those before the change; no other writing of the same name
                item["right"] = None
            out.append(item)
            if item["right"]:
                out += [x for x in (styled(item, s) for s in STYLES[1:]) if x]
    # capitals of the two cases above, from the same names written normally
    normal = {n.upper(): n for n in last + e["particle"]}
    for item in out:
        if item["right"] is None:
            family = next(u for u in item["units"] if item["roles"][u[0]] == "family")
            text = item["text"][item["words"][family[0]][0]:item["words"][family[-1]][1]]
            words = dict(zip(family, normal[text].split()))
            item["right"] = [words.get(i, item["text"][a:b]) for i, (a, b) in enumerate(item["words"])]
    return out


# ---- whole lists of surnames and first names, only to see what a library does to rare ones

def listed(pair, half):
    """[(item, holders)]: every surname alone and after a first name, every first name alone and before a surname.

    Italian: the open lists of v0.7, which do not come from Faker. Others: the lists of Faker.
    """
    if pair == "it-IT":
        read = lambda f: [(n, int(c)) for n, _, c in (x.partition("\t") for x in (LISTS / f).read_text("utf-8").splitlines()) if int(c) > 0]
        fix = lambda n: re.sub(r"^(d|dell|dall|dall|degl|sant|l) (?=\w)", r"\1'", n)
        caps = lambda n: re.sub(r"(^|[ '-])(\w)", lambda m: m[1] + m[2].upper(), n)
        last = [(caps(fix(n)), c) for n, c in read("last.txt")]
        first = [(caps(n), c) for n, c in read("first.txt") if n not in PARTICLES]
        g, s = "Maria", "Rossi"
    else:
        # Faker's German list has a few names that are none ("Dussen van", "Koch II"): of those with a space only the
        # ones that begin with a particle are kept.
        last, first = ([(n, 1) for n in faker_names(pair, k) if " " not in n or n.split()[0].lower() in PARTICLES]
                       for k in ("last", "first"))
        g, s = {"en": ("Mary", "Smith"), "fr": ("Marie", "Martin"), "de": ("Anna", "Schmidt"), "es": ("María", "García")}[pair[:2]]
    good = lambda n: half_of(n) == half and re.fullmatch(r"[^\W\d_][^\W\d_'’ -]*(?:[ '’-][^\W\d_]+)*", n) and len(n) > 1
    out = []
    for n, c in last:
        if good(n):
            cross = ["particle"] if " " in n and n.split()[0].lower() in PARTICLES or "'" in n else []
            out += [(build([(n, "family")], "surname alone", cross=cross), c),
                    (build([(g, "given"), (" ", None), (n, "family")], "first last", cross=cross), c)]
    for n, c in first:
        if good(n):
            out += [(build([(n, "given")], "given alone"), c),
                    (build([(n, "given"), (" ", None), (s, "family")], "first last"), c)]
    return out
