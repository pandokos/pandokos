"""Do the engines give the same findings? python3 differ.py HALF, after collect.py. Counts only; the texts are not shown.

A text differs when its findings do; each difference is a finding of one engine that the other does not have exactly,
by what the other has on the same characters.
"""
import json
import sys
from collections import Counter
from itertools import combinations

from collect import OUT, PAIRS


def main(half):
    for a, b in combinations(("presidio", "plain", "lean"), 2):
        texts = differ = 0
        kinds, total = Counter(), Counter()
        for pair in PAIRS:
            one, two = (json.loads((OUT / f"findings-{e}-{pair}-{half}.json").read_text()) for e in (a, b))
            one, two = ([[f[:4] for f in text] for text in x] for x in (one, two))
            for x, y in zip(one, two):
                texts += 1
                differ += x != y
                for name, mine, other in ((a, x, y), (b, y, x)):
                    total[name] += len(mine)
                    for f in mine:
                        if f in other:
                            continue
                        over = [g for g in other if g[0] < f[1] and f[0] < g[1]]
                        same = [g for g in over if g[:2] == f[:2]]
                        how = ("only the canonical form" if same and same[0][2] == f[2] else f"called {same[0][2]}" if same
                               else "other borders, same kind" if any(g[2] == f[2] for g in over) else "other borders and kind" if over else "nothing there")
                        kinds[f"{f[2]} of {name}: {how}"] += 1
        print(f"\n### {a} and {b}\n\n{differ} of {texts} texts differ ({100 * differ / texts:.1f}%); findings {dict(total)}\n")
        for what, n in kinds.most_common(22):
            print(f"- {n} {what}")


if __name__ == "__main__":
    main(sys.argv[1])
