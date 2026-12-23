"""Which word of a name is the first name and which the surname? Position, as nameparser does, or position and lists?

python3 roles.py FOLDER      FOLDER is the one of knowledge.py; needs nameparser 1.1.3 (pip install nameparser)

The people of the holdout are used: their true roles are known because they were composed. A single word counts too.
"""
import collections, csv, io, json, math, random, sys, zipfile
from pathlib import Path

from nameparser import HumanName

import holdout

COUNTED = {"first": [("first-lecce", ",", 0), ("first-reggio-emilia", ",", 0)], "last": [("last-firenze", ",", 0), ("last-lecce", ",", 0), ("last-reggio-emilia", ";", 0)]}


def table(folder):
    """word -> how many people have it as first name and as surname, each as a share of its lists."""
    share = {}
    for role, files in COUNTED.items():
        count = collections.Counter()
        for name, separator, _ in files:
            data = (folder / name).read_bytes()
            if data[:2] == b"PK":
                with zipfile.ZipFile(io.BytesIO(data)) as z:
                    data = z.read(next(n for n in z.namelist() if n.endswith(".csv")))
            for row in list(csv.reader(io.StringIO(data.decode("utf-8", "replace")), delimiter=separator))[1:]:
                numbers = [int(c) for c in row[1:] if c.strip().isdigit()]
                if row and numbers:
                    words = row[0].strip().lower()
                    for w in words.split() if role == "first" else [words]:
                        count[w] += numbers[-1]
        total = sum(count.values())
        share[role] = {w: n / total for w, n in count.items()}
    lists = json.loads((folder / "lists.json").read_text(encoding="utf-8"))
    return share, {k: set(lists[k]) for k in ("first", "last")}


def lean(word, known):
    """Above zero: rather a first name. Below: rather a surname. Zero: nothing known."""
    share, lists = known
    w = word.lower()
    a, b = (share[r].get(w, 0) + (1e-6 if w in lists[r] else 1e-7) for r in ("first", "last"))
    if " " in w or "'" in w:
        b += 1e-5  # De Luca, D'Angelo
    return math.log(a / b)


def position(words, known=None):
    """nameparser alone: the last word is the surname, a word alone is a first name."""
    p = HumanName(" ".join(words))
    family = p.last.lower().split()
    out = []
    for w in words:
        parts = w.lower().split()
        out.append("S" if family and all(x in family for x in parts) else "N")
    return out


def both(words, known, usual=1.5):
    """Position decides unless the lists say clearly otherwise: every split into two blocks, in both orders."""
    leans = [lean(w, known) for w in words]
    if len(words) == 1:
        return ["N" if leans[0] >= 0 else "S"]
    best = None
    for cut in range(1, len(words)):
        for order, bonus in (("NS", usual), ("SN", 0)):
            roles = [order[0]] * cut + [order[1]] * (len(words) - cut)
            value = bonus + sum(x if r == "N" else -x for x, r in zip(leans, roles)) - .5 * abs(len([r for r in roles if r == "S"]) - 1)
            if best is None or value > best[0]:
                best = (value, roles)
    return best[1]


def people():
    """Every first name with every surname of the holdout, in both orders, and each alone. A particle belongs to its word (S-5)."""
    for kind, names in holdout.FIRST.items():
        for f in names:
            yield f"first name alone, {kind}", [f], ["N"]
            for s in holdout.LAST:
                yield f"first name first, {kind}", [f, s], ["N", "S"]
                yield f"surname first, {kind}", [s, f], ["S", "N"]
    for s in holdout.LAST:
        yield "surname alone", [s], ["S"]
        for f, g in [("Anna", "Maria"), ("Gian", "Marco"), ("Maria", "Grazia"), ("Luca", "Antonio")]:
            yield "two first names", [f, g, s], ["N", "N", "S"]
        for t in ("Ferrari", "De Santis"):
            yield "two surnames", ["Laura", s, t], ["N", "S", "S"]


def elsewhere(folder, size=6000):
    """People of other towns, as frequent as they are there: first names of Vicenza, surnames of Matera."""
    r = random.Random(7)
    def rows(name, separator, value, count):
        text = (folder / name).read_text(encoding="utf-8", errors="replace")
        rows = [x for x in list(csv.reader(io.StringIO(text), delimiter=separator))[1:] if len(x) > count and x[count].strip().isdigit() and "total" not in x[value].lower()]
        rows = [(x[value].strip().title(), int(x[count])) for x in rows if x[value].strip()]
        return r.choices([v for v, _ in rows], [n for _, n in rows], k=size)
    for f, s in zip(rows("first-vicenza", ";", 1, 3), rows("last-matera", ",", 0, 1)):
        if " " not in f:
            yield "Vicenza and Matera, first name first", [f, s], ["N", "S"]
            yield "Vicenza and Matera, surname first", [s, f], ["S", "N"]
            yield "Vicenza, first name alone", [f], ["N"]
            yield "Matera, surname alone", [s], ["S"]


if __name__ == "__main__":
    known = table(Path(sys.argv[1]))
    right, total, wrong = collections.Counter(), collections.Counter(), collections.defaultdict(list)
    blind = known[0], {"first": set(), "last": set()}  # the lists of these towns must not help
    folder = Path(sys.argv[1])
    for kind, words, roles, lists in [(*x, known) for x in people()] + [(*x, known) for x in elsewhere(folder)] + [("no lists of theirs: " + x[0], *x[1:], blind) for x in elsewhere(folder)]:
        for lower in (False, True):
            ws = [w.lower() for w in words] if lower else words
            total[kind] += 1
            for name, rule in (("position", position), ("both", both)):
                ok = rule(ws, lists) == roles
                right[kind, name] += ok
                if not ok and name == "both" and not lower:
                    wrong[kind].append(" ".join(ws))
    print(f"{'':57}{'nameparser':>12}{'with lists':>12}")
    for kind, n in total.items():
        print(f"{kind:57}{100 * right[kind, 'position'] / n:11.1f}%{100 * right[kind, 'both'] / n:11.1f}%   of {n:5}  wrong: {', '.join(list(dict.fromkeys(wrong[kind]))[:7])}")
