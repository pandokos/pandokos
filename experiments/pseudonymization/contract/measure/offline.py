"""The recognizer without its model, from the cached probabilities of ../../kinds: a half in a minute instead of a quarter of an hour.

python3 offline.py HALF compare ENGINE   the findings are those that came through HTTP (collect.py): how many texts differ
python3 offline.py HALF save ENGINE      writes them as collect.py does, without the parts of the names
python3 offline.py HALF few ENGINE       the table of tables.md when only the measured kinds are asked
python3 offline.py HALF contest          what the one kind of a finding costs, by how a contest between kinds is decided
"""
import json
import sys
from pathlib import Path

import numpy

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "kinds/address"))
sys.path[:0] = [str(HERE), str(HERE.parent / "recognizer")]
import engines  # noqa: E402
import resolve  # noqa: E402
from collect import OUT, PAIRS  # noqa: E402
from model import COLUMNS, KINDS, LABELS, Reading  # noqa: E402
from modules import NATIONAL, Modules  # noqa: E402
from tables import masks  # noqa: E402
from variants import Address, count  # noqa: E402

MODULES = Modules(HERE.parent / "modules")
FEW = {"person", "address", "place", "email", "phone", "card", "id_code"}
PARTICLES = frozenset(MODULES.names["particles"].split())


class Half:
    def __init__(self, pair, half, engine, few=False):
        self.file, self.country = Address(pair, half), pair[3:]
        self.asked = (FEW if few else set(KINDS)) | {k for k in NATIONAL if self.country in MODULES.countries_of(k)}
        rules = MODULES.rules(self.country, self.asked | set(NATIONAL))
        by_model = self.asked & set(KINDS)
        score = numpy.stack([self.file.c.score(x)[:self.file.n] for x in LABELS], 1)
        self.texts = []
        for t in self.file.c.texts:
            a, b = t["words"]
            words = [(w[1], w[2]) for w in self.file.c.words[a:b]]
            spans = Reading(words, score[a:b]).spans(by_model) if words else []
            found, spans = engine.find(t["text"], rules, self.country, spans) if words else ([], [])
            self.texts.append((t["text"], words, found, spans))

    def findings(self, contest=None):
        out = []
        for text, words, found, spans in self.texts:
            if contest:
                spans = [(a, b, k, contest(a, b, k, sure)) for a, b, k, sure in spans]
            found = resolve.settle(text, words, found, spans, self.asked, self.country)
            out.append([[f["start"], f["end"], f["kind"], bool(f.get("canonical"))] for f in resolve.written(text, words, found, MODULES.no_language, PARTICLES)])
        return out


def main(half, what, name="presidio"):
    engine = engines.build(name, MODULES)
    low = {k: t or .65 for k, (_, t) in KINDS.items()}
    ways = {"longest, then likeliest (chosen)": lambda a, b, k, s: s, "longest, then farthest over its threshold": lambda a, b, k, s: s / low[k],
            "likeliest": None, "farthest over its threshold": None}
    total = {w: numpy.zeros(4) for w in ways}
    length, few = resolve.length, {}
    for pair in PAIRS:
        h = Half(pair, half, engine, what == "few")
        if what == "compare":
            cached = json.loads((OUT / f"findings-{name}-{pair}-{half}.json").read_text())
            mine = h.findings()
            print(pair, "texts", len(mine), "that differ", sum([f[:4] for f in a] != b for a, b in zip(cached, mine)), flush=True)
            continue
        if what == "few":
            c, kinds = count(h.file, masks(h.file, h.findings())), numpy.array([v["kind"] for v in h.file.values])
            mine = numpy.isin(kinds, [*FEW, *NATIONAL])
            for k in (*sorted(FEW - {"id_code"}), *NATIONAL):
                if (kinds == k).any():
                    few.setdefault(k, {})[pair] = c["generic"][kinds == k].mean()
            few.setdefault("covered, all of these", {})[pair] = c["any"][mine].mean()
            few.setdefault("harmless words marked", {})[pair] = c["harmless"]["all"].mean()
            continue
        if what == "save":
            (OUT / f"findings-{name}-{pair}-{half}.json").write_text(json.dumps(h.findings()))
            continue
        for w in ways:
            resolve.length = length if w.startswith("longest") else lambda s: 0
            c = count(h.file, masks(h.file, h.findings(ways[w] or (ways["longest, then farthest over its threshold"] if "farthest" in w else None))))
            total[w] += [c["generic"].sum(), c["any"].sum(), len(c["any"]), 0]
        resolve.length = length
        print(pair, {w: f"{100 * t[0] / t[2]:.2f} {100 * t[1] / t[2]:.2f}" for w, t in total.items()}, flush=True)
    for k, row in few.items():
        print(f"| {k} |", " | ".join(f"{100 * row[p]:.1f}" if p in row else "-" for p in PAIRS), "|")


if __name__ == "__main__":
    main(*sys.argv[1:])
