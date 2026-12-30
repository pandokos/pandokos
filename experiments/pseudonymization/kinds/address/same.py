"""The shapes through Presidio and with the standard library: the same findings? And their time. python3 same.py
Every text of both halves; prints counts only."""
import re
import sys
import time

from variants import HERE, PAIRS, entry, plain, rows

sys.path.insert(0, str(HERE.parents[1] / "presidio" / "g"))


def through_presidio(pair):
    from common_g import engine
    from presidio_analyzer import Pattern, PatternRecognizer, RecognizerRegistry
    e = entry(pair)
    r = PatternRecognizer(supported_entity="address", name=e["name"], supported_language=pair,
                          patterns=[Pattern(p["name"], p["regex"], p["score"]) for p in e["patterns"]])
    r.global_regex_flags = RecognizerRegistry().global_regex_flags
    analyzer = engine([r], [pair])
    return lambda text: [(x.start, x.end) for x in analyzer.analyze(text=text, language=pair, score_threshold=0)]


def outer(found):
    """Without the findings inside another: both designs drop them."""
    return {f for f in found if not any(g != f and g[0] <= f[0] and f[1] <= g[1] for g in found)}


words = lambda text, found: {m.start() for m in re.finditer(r"[^\W_]+", text) for a, b in found if m.start() < b and a < m.end()}
if __name__ == "__main__":
    for pair in PAIRS:
        ways, took, n, differ, marks = (through_presidio(pair), plain(pair)), [0, 0], 0, 0, 0
        texts = [r["text"] for half in ("choose", "measure") for r in rows(pair, half)]
        longest = 0
        for text in texts:
            got = []
            for i, find in enumerate(ways):
                began = time.perf_counter()
                got.append(set(find(text)))
                spent = time.perf_counter() - began
                took[i] += spent
                longest = max(longest, spent) if i else longest
            n += len(outer(got[1]))
            differ += outer(got[0]) != outer(got[1])
            marks += words(text, got[0]) != words(text, got[1])
        print(f"{pair}: {len(texts)} texts, {n} findings; texts with other findings {differ}, with other words {marks}; "
              f"ms a text: Presidio {1000 * took[0] / len(texts):.3f}, plain {1000 * took[1] / len(texts):.3f}, "
              f"plain at most {1000 * longest:.1f}")
