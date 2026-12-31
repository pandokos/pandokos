"""What is counted on one name. A name is right in full when every part, every role and every word in clear is right."""
import collections

from cases import PARTICLES
from parts import groups, units

NAME = ("given", "family")
COLUMNS = ("boundaries", "word by word", "roles", "all", "leak", "excess", "bare particle", "mixed")


def word_by_word(item):
    """The other way to cut: each word with the particles before it, also inside a surname ("García", "López")."""
    out = []
    for u in item["units"]:
        held = []
        for i in u:
            held.append(i)
            a, b = item["words"][i]
            if item["text"][a:b].lower().rstrip("'’") not in PARTICLES or i == u[-1]:
                out.append(held)
                held = []
    return out


def judge(item, role, joins):
    """boundaries: every true part is one of the parts found, a surname being one part. word by word: the same when each
    word with its particles is a part; what the library says of the order does not count there. roles: first name or surname right for every word of a name.
    leak: a word of the name stays in clear. excess: a title, suffix or initial gets a token. bare particle: a part made
    of particles alone. mixed: a part with words of the first name and of the surname."""
    true = item["roles"]
    found = units(role, joins)
    sets = [set(g) for _, g in found]
    names = [i for i, r in enumerate(true) if r in NAME]
    low = [item["text"][a:b].lower().rstrip("'’") for a, b in item["words"]]
    out = {
        "boundaries": all(set(u) in sets for u in item["units"]),
        "roles": all(role[i] == true[i] for i in names),
        "leak": any(role[i] not in NAME for i in names),
        "excess": any(role[i] in NAME for i, r in enumerate(true) if r not in NAME),
        "bare particle": any(all(low[i] in PARTICLES for i in g) for g in sets if not any(set(u) == g for u in item["units"])),
        "mixed": any({"given", "family"} <= {true[i] for i in g} for g in sets),
    }
    cut = [set(g) for g in groups(role, joins)]
    out["word by word"] = all(set(u) in cut for u in word_by_word(item))
    out["all"] = out["boundaries"] and out["roles"] and not out["leak"] and not out["excess"]
    return out


class Table:
    """Counts by row and method."""

    def __init__(self):
        self.count, self.total = collections.Counter(), collections.Counter()

    def add(self, row, method, result, weight=1):
        self.total[row, method] += weight
        for k, v in result.items():
            self.count[row, method, k] += weight * bool(v)

    def share(self, row, method, column):
        n = self.total[row, method]
        return f"{100 * self.count[row, method, column] / n:.1f}" if n else "-"

    def dump(self):
        return {"count": [[*k, v] for k, v in self.count.items()], "total": [[*k, v] for k, v in self.total.items()]}


def markdown(header, lines):
    return "\n".join(["| " + " | ".join(header) + " |", "|" + "---|" * len(header)]
                     + ["| " + " | ".join(map(str, x)) + " |" for x in lines]) + "\n"
