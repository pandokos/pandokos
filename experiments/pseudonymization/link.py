"""Which written forms are the same person? Compares strategies on corpus/dialogues.jsonl.

The mentions are given, so this measures linking alone, not recognition. Standard library only; the
strategy of the current service also needs nameparser 1.1.3 and is skipped without it. With the lists.json of
knowledge.py as argument it also tries to correct typing errors.
"""
import json
import re
import sys
import unicodedata
from itertools import combinations
from pathlib import Path


def plain(text):
    text = unicodedata.normalize("NFD", text.casefold())
    return "".join(c for c in text if not unicodedata.combining(c))


def words_of(text):
    return frozenset(re.findall(r"[^\W\d_]+", plain(text)))


class EachForm:
    """No identity at all: one token for each written form."""
    def add(self, text):
        return plain(text)


class SameWords:
    """Only the order may change: "Rossi Mario" is "Mario Rossi", "Mario" is somebody else."""
    def add(self, text):
        return words_of(text)


class Contained:
    """A form belongs to a person if its words contain, or are contained in, those of that person, and
    of nobody else in the scope. Otherwise it is a new person."""
    both_ways = True

    def __init__(self):
        self.people = []

    def add(self, text):
        new = words_of(text)
        for i, known in enumerate(self.people):
            if new == known:
                return i
        near = [i for i, known in enumerate(self.people) if new <= known or (self.both_ways and known <= new)]
        if len(near) == 1:
            self.people[near[0]] |= new
            return near[0]
        self.people.append(new)
        return len(self.people) - 1


class Shorter(Contained):
    """"Word inclusion" of Lee et al. 2013, one way only: later mentions are usually shorter, so "Mario"
    after "Mario Rossi" is he, while "Mario Rossi" after "Mario" is not joined."""
    both_ways = False


def one_slip(a, b):
    """One letter changed, added, missing, or two neighbours exchanged."""
    if abs(len(a) - len(b)) > 1 or a == b:
        return False
    i = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))
    return a[i + 1:] == b[i + 1:] or a[i:] == b[i + 1:] or a[i + 1:] == b[i:] or a[i:i + 2] == b[i:i + 2][::-1] and a[i + 2:] == b[i + 2:]


class Slips(Shorter):
    """The same, reading a word that is no known name as the only similar word already in the scope."""
    names = frozenset()

    def add(self, text):
        fixed = []
        for w in words_of(text):
            near = {k for known in self.people for k in known if len(w) > 4 and one_slip(w, k)}
            fixed.append(near.pop() if w not in self.names and len(near) == 1 else w)
        return super().add(" ".join(fixed))


class SlipsRegistered(Slips):
    wants_people = True


class Declared(SameWords):
    """Only what is certain: the same words, or a form that the caller declared for one single person. The
    caller declares first name and surname apart, so each is a form too."""
    wants_people = True
    people = ()

    def add(self, text):
        new = words_of(text)
        near = [i for i, known in enumerate(self.people) if new <= known]
        return near[0] if len(near) == 1 else new


class Registered(Shorter):
    """The same, when the caller has declared the full names of the people of the scope."""
    wants_people = True


class FirstName:
    """The current service: the key is what nameparser calls the first name; the parts of a person are
    overwritten by each new mention, and a value is restored from those parts."""
    def __init__(self):
        self.parts = {}

    def add(self, text):
        from nameparser import HumanName
        name = HumanName(text)
        name.capitalize()
        name = HumanName(str(name))
        parts = {k: v for k, v in name.as_dict().items() if v}
        self.parts.setdefault(name.first, {}).update(parts)
        self.last = (name.first, list(parts))
        return name.first

    def restore(self, key, used):
        return " ".join(self.parts[key][p] for p in used)


def run(rows, make):
    result = {}
    for row in rows:
        linker, ids, tokens = make(), [], []
        if getattr(linker, "wants_people", False):
            longest = {}
            for m in row["mentions"]:
                longest[m["person"]] = max(longest.get(m["person"], ""), m["text"], key=lambda t: len(words_of(t)))
            linker.people = [words_of(t) for t in longest.values()]
        for m in row["mentions"]:
            ids.append(linker.add(m["text"]))
            tokens.append(getattr(linker, "last", None))
        r = result.setdefault(row["case"], [0, 0, 0, 0])
        r[0] += 1
        pairs = [(a["person"] == b["person"], x == y) for (a, x), (b, y) in combinations(zip(row["mentions"], ids), 2)]
        r[1] += any(same and not joined for same, joined in pairs)
        r[2] += any(joined and not same for same, joined in pairs)
        if hasattr(linker, "restore"):
            r[3] += any(words_of(linker.restore(*t)) != words_of(m["text"]) for t, m in zip(tokens, row["mentions"]))
    return result


if __name__ == "__main__":
    rows = [json.loads(line) for line in open(Path(__file__).parent / "corpus" / "dialogues.jsonl", encoding="utf-8")]
    # The same people in the other order: the full name first, then somebody else called by first name only.
    rows += [dict(r, case="another-by-first-name", mentions=r["mentions"][::-1]) for r in rows if r["case"] == "bare-first-name-is-another"]
    strategies = [("one token per form", EachForm), ("same words, any order", SameWords), ("same words, or declared by the caller", Declared), ("contained in one person, both ways", Contained),
                  ("contained in one person, longer first", Shorter), ("the same, people declared by the caller", Registered)]
    if len(sys.argv) > 1:
        lists = json.load(open(sys.argv[1], encoding="utf-8"))
        Slips.names = frozenset(w for n in lists["first"] + lists["last"] for w in words_of(n))
        strategies += [("longer first, typing errors", Slips), ("declared people, typing errors", SlipsRegistered)]
    try:
        import nameparser  # noqa: F401
        strategies.insert(0, ("current service", FirstName))
    except ImportError:
        print("nameparser is missing: the current service is skipped")
    print("dialogues with at least one: person split / two people joined / wrong value restored")
    for name, make in strategies:
        result = run(rows, make)
        print(f"\n{name}")
        for case, (n, split, joined, wrong) in result.items():
            print(f"  {case:28} {n:3}  {split:3} / {joined:3} / {wrong:3}")
        print(f"  {'TOTAL':28} {sum(r[0] for r in result.values()):3}  " + " / ".join(f"{sum(r[i] for r in result.values()):3}" for i in (1, 2, 3)))
