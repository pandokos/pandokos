"""The time of the rules alone, in process, and on hostile texts: python3 rules.py ENGINE, with the python of the engine"""
import random
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "recognizer")]
import engines  # noqa: E402
from collect import PAIRS, rows  # noqa: E402
from modules import Modules  # noqa: E402

HOSTILE = {"digits": "1" * 20000, "digits and spaces": "12 " * 6666, "one word": "a" * 20000, "words with dots": "ab." * 6666, "ats": "a@" * 10000,
           "dots after an at": "x@" + "a." * 9999, "colons": "a:" * 10000, "capitals": "Ab " * 6666, "street words": "via Rossi " * 2000, "zeros": "0" * 19999 + "x",
           "slashes": "www." + "a/" * 9990, "apostrophes": "d'" * 10000}


def main(name):
    began = time.perf_counter()
    modules = Modules(HERE.parent / "modules")
    engine = engines.build(name, modules)
    print(f"{name}: engine built in {time.perf_counter() - began:.2f} s (imports included)")
    kinds, r, out = {x.kind for x in modules.every}, random.Random("rules"), []

    def run(text, country):
        began = time.perf_counter()
        try:
            engine.find(text, modules.rules(country, kinds), country, [])
        except Exception as error:  # noqa: BLE001
            return f"{type(error).__name__} after {time.perf_counter() - began:.1f} s"
        return 1000 * (time.perf_counter() - began)
    texts = [(t["text"], p[3:]) for p in PAIRS for t in r.sample(rows(p, "choose"), 200)]
    out = sorted(run(*t) for t in texts)
    print(f"{len(out)} texts: p50 {out[len(out) // 2]:.2f} ms, p95 {out[int(len(out) * .95)]:.2f} ms")
    long = "\n".join(t for t, _ in texts)[:20000]
    print(f"20,000 characters of texts: {run(long, 'IT'):.0f} ms")
    for what, text in HOSTILE.items():
        worst = [run(text, c) for c in ("IT", "GB", "US", "FR", "DE", "ES")]
        print(f"- {what}: " + (max(worst, key=str) if any(isinstance(w, str) for w in worst) else f"{max(worst):.0f} ms"), flush=True)


if __name__ == "__main__":
    main(sys.argv[1])
