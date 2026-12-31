"""Time, memory and size of the library: python3 cost.py. On an idle machine; every step in a process of its own."""
import statistics
import subprocess
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
RSS = "import resource as _r; _m = lambda: int(open('/proc/self/statm').read().split()[1]) * 4096 / 1e6; _a = _m(); import time; _t = time.perf_counter()\n"
STEPS = {
    "import": "import nameparser",
    "import and first parser": "import nameparser; nameparser.parse('Mario Rossi')",
    "import and Spanish pack": "import nameparser; from nameparser import locales; nameparser.parser_for(locales.ES).parse('Mario Rossi')",
    "Italian lists of v0.7": "import parts; _a = _m(); _t = time.perf_counter(); parts.lists('it'); parts.totals('it')",
}


def main():
    for name, code in STEPS.items():
        runs = [subprocess.run([sys.executable, "-B", "-c", RSS + code + "\nprint((time.perf_counter() - _t) * 1000, _m() - _a)"],
                               capture_output=True, text=True, cwd=HERE, check=True).stdout.split() for _ in range(7)]
        print(f"| {name} | {statistics.median(float(r[0]) for r in runs):.0f} ms | {statistics.median(float(r[1]) for r in runs):.0f} MB |")
    from cases import supplement
    from parts import baseline, capitals, library, with_lists
    names = [i["text"] for i in supplement("it-IT", "choose")]
    ways = {"library, a name": lambda t: library(t, "default+particles", "it", "tags", "courtesy"),
            "library and capitals": lambda t: capitals(t, "default", "it", "library/word"), "baseline": baseline,
            "the rule with lists alone": lambda t: with_lists(t, *baseline(t), "it")}
    for name, way in ways.items():
        way(names[0])
        times = []
        for t in names:
            a = time.perf_counter()
            way(t)
            times.append((time.perf_counter() - a) * 1e6)
        times.sort()
        print(f"| {name} | median {statistics.median(times):.0f} us, p95 {times[int(.95 * len(times))]:.0f} us | |")
    import nameparser
    folder = Path(nameparser.__file__).parent
    print(f"| installed | {sum(f.stat().st_size for f in folder.rglob('*') if f.is_file() and f.suffix != '.pyc') / 1e6:.1f} MB | |")


if __name__ == "__main__":
    main()
