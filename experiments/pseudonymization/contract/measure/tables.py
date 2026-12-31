"""The answers of collect.py counted as ../../kinds/m4 counts: python3 tables.py HALF [ENGINE...] > tables.md

For each engine two rows: `before`, the rules and the reading of the same design counted with no contract, from the
cached probabilities and findings of ../../kinds (rules, thresholds, address and union chosen there), and `contract`,
what came through HTTP. Needs the environment of ../../kinds/address.
"""
import json
import sys
from collections import Counter
from pathlib import Path

import numpy

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "kinds/address"))
sys.path.insert(0, str(HERE))
from collect import OUT, PAIRS  # noqa: E402
from variants import Address, count  # noqa: E402
from stack import FINDINGS as FIND  # noqa: E402,I001 -- on the path only after the line above

BEFORE = {"presidio": "P-b", "plain": "N"}
SHAPED = ("it-IT", "fr-FR", "de-DE", "es-ES")
ALL = ("person", "address", "place", "email", "phone", "card", "bank_account", "tax_code", "vat", "identity_document", "birth_date", "date",
       "organization", "account", "secret", "network_address", "url", "coordinates", "vehicle")


def masks(file, found):
    """kind -> the words that a finding of that kind touches, in the names of ../../kinds/m4."""
    out = {}
    for text, findings in zip(file.c.texts, found):
        a, b = text["words"]
        for start, end, kind, *_ in findings:
            m = out.setdefault("code" if kind == "id_code" else kind, numpy.zeros(file.n + 1, bool))
            for w in range(a, b):
                if file.c.words[w][1] < end and start < file.c.words[w][2]:
                    m[w] = True
    return out


def main(half, *engines):
    engines = engines or ("presidio", "plain", "lean")
    right, total, lost = {}, {}, Counter()
    for pair in PAIRS:
        file = Address(pair, half)
        kinds = numpy.array([v["kind"] for v in file.values])
        got = {}
        for e in engines:
            if e in BEFORE:
                got[e, "before"] = count(file, file.together_with(BEFORE[e], .65, .01, pair in SHAPED))
            path = OUT / f"findings-{e}-{pair}-{half}.json"
            if path.exists():
                got[e, "contract"] = count(file, masks(file, json.loads(path.read_text())))
        for way, c in got.items():
            for k in ALL:
                if (kinds == k).any():
                    right[(*way, k, pair)] = 100 * c["generic"][kinds == k].mean()
            total.setdefault(way, []).append((c["generic"].sum(), c["any"].sum(), len(kinds), c["harmless"]["all"].sum(), len(file.c.harmless)))
        for e in engines:
            a, b = got.get((e, "before")), got.get((e, "contract"))
            if a and b:
                for i in numpy.flatnonzero(a["generic"] != b["generic"]):
                    now = [k for k, t in zip(FIND, b["touched"][i]) if t]
                    lost[e, "lost" if a["generic"][i] else "gained", kinds[i], "+".join(now) or "nothing"] += 1
    print("## Whole and of the right kind, %\n\n| kind | way |", " | ".join(PAIRS), "|\n|---|---|" + "---|" * len(PAIRS))
    for k in ALL:
        for way in total:
            print(f"| {k} | {way[0]}, {way[1]} |", " | ".join(f"{right[(*way, k, p)]:.1f}" if (*way, k, p) in right else "-" for p in PAIRS), "|")
    print("\n## All kinds and pairs\n\n| way | right kind | covered by something | harmless words marked |\n|---|---|---|---|")
    for way, rows in total.items():
        r, a, n, h, m = numpy.array(rows).sum(0)
        print(f"| {way[0]}, {way[1]} | {100 * r / n:.2f} | {100 * a / n:.2f} | {100 * h / m:.2f} |")
    print("\n## Values whose answer changes with the contract: engine, what, kind of the value, kinds of the findings on it\n")
    for (e, what, kind, now), n in lost.most_common(40):
        print(f"- {e}: {what} {n}, {kind} -> {now}")


if __name__ == "__main__":
    main(*sys.argv[1:])
